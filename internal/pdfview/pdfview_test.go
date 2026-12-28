package pdfview

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/pdfengine"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestRestorePositionBeforeAsyncPDFLoad(t *testing.T) {
	const path = "/tmp/reading.pdf"
	ts := NewTabState(path, nil, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()
	ts.RestorePosition(1, .35)
	tester := ui.NewTester(func(c *ui.Context) {
		ts.View(c, RenderConfig{UIFontSize: 12}, nil)
	}, 900, 620)
	tester.Frame()
	if page, off, ok := ts.SnapshotPosition(); !ok || page != 1 || math.Abs(off-.35) > .001 {
		t.Fatalf("lost pending page before document load: %d %v", page, off)
	}
	ts.AttachDocument(pdfengine.NewMockDocument(path), nil, nil)
	for range 4 {
		tester.Frame()
	}
	if page, off, _, ok := ts.ReadPosition(); !ok || page != 1 || math.Abs(off-.35) > .001 || ts.Scroll.Scrolling() {
		t.Fatalf("did not resume immediately after async load: page=%d offset=%v", page, off)
	}
}

func TestRestorePositionCancelsActiveSmoothScrollGlide(t *testing.T) {
	const path = "/tmp/glide.pdf"
	ts := NewTabState(path, pdfengine.NewMockDocument(path), pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()
	tester := ui.NewTester(func(c *ui.Context) {
		ts.View(c, RenderConfig{UIFontSize: 12}, nil)
	}, 900, 620)
	tester.Frame()
	tester.Frame()
	ts.JumpToPage(1)
	if !ts.Scroll.Scrolling() {
		t.Fatal("expected JumpToPage to start smooth scroll glide")
	}
	tester.Advance(16 * time.Millisecond)
	tester.Frame()
	ts.RestorePosition(0, 0)
	for range 10 {
		tester.Advance(32 * time.Millisecond)
		tester.Frame()
	}
	if ts.Scroll.Scrolling() {
		t.Fatal("expected RestorePosition to cancel active smooth scroll glide")
	}
	if page, off, _, ok := ts.ReadPosition(); !ok || page != 0 || math.Abs(off) > .001 {
		t.Fatalf("expected restored to page 0 offset 0 after glide cancel, got page=%d off=%v ok=%v", page, off, ok)
	}
}

func TestApplyPaperFilterModes(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	draw.Draw(src, src.Bounds(), &image.Uniform{C: color.RGBA{255, 255, 255, 255}}, image.Point{}, draw.Src)

	if got := ApplyPaperFilter(src, pdfannot.PaperOriginal); got != src {
		t.Fatalf("expected original filter to return source zero-copy")
	}
	sepia := ApplyPaperFilter(src, pdfannot.PaperSepia)
	c := sepia.RGBAAt(0, 0)
	if c.R != 246 || c.G != 242 || c.B != 232 {
		t.Fatalf("unexpected sepia pixel: %+v", c)
	}
	dark := ApplyPaperFilter(src, pdfannot.PaperDarkPaper)
	dc := dark.RGBAAt(0, 0)
	if dc.R > 40 || dc.G > 40 || dc.B > 45 {
		t.Fatalf("expected dark-paper white background inverted to dark slate, got %+v", dc)
	}
}

func TestTabStateAnnotationsInkErasePageOpsAndUndo(t *testing.T) {
	doc := pdfengine.NewMockDocument("/tmp/demo.pdf")
	ts := NewTabState("/tmp/demo.pdf", doc, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()

	if ts.PageCount() != 3 {
		t.Fatalf("expected 3 initial pages, got %d", ts.PageCount())
	}

	// Highlight + Area + Pin
	uid0 := ts.PageUIDAt(0)
	hl := ts.AddHighlight(uid0, pdfannot.ColorYellow, pdfannot.StyleHighlight, "Attention", []pdfannot.NormRect{{X: 0.1, Y: 0.1, W: 0.3, H: 0.02}})
	if hl == nil || len(ts.Annot.Items) != 1 {
		t.Fatalf("expected 1 highlight item")
	}
	ts.SetAnnotationStyle(hl.ID, pdfannot.StyleUnderline)
	if ts.Annot.Items[0].Style != pdfannot.StyleUnderline {
		t.Fatalf("expected style updated to underline")
	}

	// Ink + Eraser
	ink := ts.AddInk(uid0, pdfannot.PenFountain, "#E5484D", 3, 0.92, []pdfannot.InkPoint{
		{X: 0.5, Y: 0.5, W: 3},
		{X: 0.6, Y: 0.5, W: 3},
	})
	if ink == nil || len(ts.Annot.Items) != 2 {
		t.Fatalf("expected ink added")
	}
	if !ts.EraseAt(uid0, 0.55, 0.5) || len(ts.Annot.Items) != 1 {
		t.Fatalf("expected EraseAt to remove ink stroke")
	}

	// Undo EraseAt
	if !ts.Undo() || len(ts.Annot.Items) != 2 {
		t.Fatalf("expected Undo to restore erased stroke")
	}

	// FreeText commit empty removes, non-empty keeps
	ts.BeginFreeText(uid0, 0.2, 0.3)
	ts.CommitFreeText()
	if len(ts.Annot.Items) != 2 {
		t.Fatalf("expected empty FreeText to be auto-removed on commit")
	}

	// Rotate & Insert & Delete note page
	ts.RotatePage(0)
	if ts.Annot.PageEdits[0].Rotation != 90 {
		t.Fatalf("expected page 0 rotated to 90, got %d", ts.Annot.PageEdits[0].Rotation)
	}
	insIdx := ts.InsertNotePageAfter(0)
	if insIdx != 1 || ts.PageCount() != 4 {
		t.Fatalf("expected inserted note page at index 1, total 4, got insIdx=%d total=%d", insIdx, ts.PageCount())
	}
	if ts.DeleteNotePage(0) {
		t.Fatalf("must not delete original PDF page")
	}
	if !ts.DeleteNotePage(1) || ts.PageCount() != 3 {
		t.Fatalf("expected inserted note page deleted cleanly")
	}
}

func TestPageCacheAsyncFetchAndEviction(t *testing.T) {
	readyCh := make(chan struct{}, 4)
	pc := NewPageCache(4*4*4+16, func() {
		select {
		case readyCh <- struct{}{}:
		default:
		}
	})
	defer pc.Close()

	k1 := CacheKey{PageUID: "p1", Width: 4, Height: 4, Filter: pdfannot.PaperOriginal}
	if _, ok := pc.GetOrRequest(k1, func() (*image.RGBA, error) {
		return image.NewRGBA(image.Rect(0, 0, 4, 4)), nil
	}); ok {
		t.Fatalf("expected cold cache miss")
	}
	select {
	case <-readyCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for async page cache render")
	}
	if bmp, ok := pc.GetOrRequest(k1, nil); !ok || bmp == nil {
		t.Fatalf("expected warm cache hit after worker completion")
	}
}

func TestRotationMappingZoomScrollAndPendingJump(t *testing.T) {
	// Rotation round-trip across 0/90/180/270
	for _, rot := range []int{0, 90, 180, 270} {
		vx, vy := normToVisualPt(0.23, 0.71, rot)
		nx, ny := visualToNormPt(vx, vy, rot)
		if math.Abs(float64(nx-0.23)) > 1e-5 || math.Abs(float64(ny-0.71)) > 1e-5 {
			t.Fatalf("rotation %d round-trip failed: got (%v,%v)", rot, nx, ny)
		}
	}

	// SetZoom scroll center preservation
	ts := NewTabState("/tmp/x.pdf", nil, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()
	ts.lastViewportH = 800
	ts.Scroll.Y = 600 // midY = 1000
	ts.SetZoom(2.0)   // expected midY = 2000 -> Scroll.Y = 1600
	if math.Abs(float64(ts.Scroll.Y-1600)) > 1 {
		t.Fatalf("expected proportional scroll center 1600, got %v", ts.Scroll.Y)
	}

	// PendingJumpPage preserved across async AttachDocument
	ts.JumpToPage(2)
	if ts.PendingJumpPage != 2 {
		t.Fatalf("expected PendingJumpPage=2 before doc attaches, got %d", ts.PendingJumpPage)
	}
	doc := pdfengine.NewMockDocument("/tmp/x.pdf")
	ts.AttachDocument(doc, nil, nil)
	if ts.PageCount() != 3 || ts.PendingJumpPage != 2 {
		t.Fatalf("expected doc attached with PendingJumpPage preserved for layout, got count=%d jump=%d", ts.PageCount(), ts.PendingJumpPage)
	}

	// Shape border hit-testing ignores empty interior
	ts.AddShape(ts.PageUIDAt(0), pdfannot.ShapeRect, "#3B82F6", 2.5, [4]float32{0.1, 0.1, 0.6, 0.6})
	if ts.EraseAt(ts.PageUIDAt(0), 0.35, 0.35) {
		t.Fatalf("eraser inside empty center of large rectangle must NOT erase the rectangle")
	}
	if !ts.EraseAt(ts.PageUIDAt(0), 0.1, 0.35) {
		t.Fatalf("eraser on rectangle border should erase rectangle")
	}
	ts.CommitEraser()

	// Concurrent GetOrRequest + Close must not panic
	pc := NewPageCache(1024, nil)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				pc.GetOrRequest(CacheKey{PageUID: "p0", Width: id + 1, Height: j + 1}, func() (*image.RGBA, error) {
					return image.NewRGBA(image.Rect(0, 0, 2, 2)), nil
				})
			}
		}(g)
	}
	time.Sleep(5 * time.Millisecond)
	pc.Close()
	wg.Wait()
}

func TestFreeTextFitContentAndPopoverNoteEditing(t *testing.T) {
	doc := pdfengine.NewMockDocument("/tmp/notes.pdf")
	ts := NewTabState("/tmp/notes.pdf", doc, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()

	uid0 := ts.PageUIDAt(0)
	ft := ts.BeginFreeText(uid0, 0.25, 0.35)
	if ft == nil || ts.FreeTextEditor == nil {
		t.Fatalf("expected active FreeText editor")
	}
	if !ts.FreeTextEditor.FitContent || !ts.FreeTextEditor.NoScrollbars {
		t.Fatalf("expected FreeTextEditor to have FitContent=true and NoScrollbars=true so box never collapses")
	}
	if !ts.IsEditingText() {
		t.Fatalf("expected IsEditingText() true while FreeText editor active")
	}
	ts.FreeTextEditor.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "公式推导备忘"})
	ts.CommitFreeText()
	if ts.IsEditingText() || ts.Annot.Items[0].Text != "公式推导备忘" {
		t.Fatalf("expected committed FreeText text, got editing=%v items=%+v", ts.IsEditingText(), ts.Annot.Items)
	}

	hl := ts.AddHighlight(uid0, pdfannot.ColorYellow, pdfannot.StyleHighlight, "Attention", []pdfannot.NormRect{{X: 0.1, Y: 0.2, W: 0.3, H: 0.02}})
	ts.OpenEditPopover(hl.ID, uid0, 0.2, 0.2)
	if ts.EditPopAnn != hl.ID || !ts.EditPop.JustOpened {
		t.Fatalf("expected popover opened for %s", hl.ID)
	}
	ts.StartPopoverNoteEdit(hl.ID)
	if ts.PopNoteEditor == nil || !ts.PopNoteEditor.FitContent || !ts.PopNoteEditor.NoScrollbars || !ts.IsEditingText() {
		t.Fatalf("expected PopNoteEditor with FitContent=true, NoScrollbars=true, and IsEditingText()=true")
	}
	ts.PopNoteEditor.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "核心注意力缩放公式"})
	ts.CloseEditPopover()
	if ts.EditPopAnn != "" || ts.PopNoteEditingID != "" || ts.IsEditingText() {
		t.Fatalf("expected CloseEditPopover to commit & clear popover state")
	}
	var found string
	for _, it := range ts.Annot.Items {
		if it.ID == hl.ID {
			found = it.Body
		}
	}
	if found != "核心注意力缩放公式" {
		t.Fatalf("expected popover note body persisted on highlight, got %q", found)
	}
}

func TestEditPopoverClickDeleteWhileEditingDoesNotPanicAndUndoBodyWorks(t *testing.T) {
	doc := pdfengine.NewMockDocument("/tmp/pop.pdf")
	ts := NewTabState("/tmp/pop.pdf", doc, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()

	uid0 := ts.PageUIDAt(0)
	hl1 := ts.AddHighlight(uid0, pdfannot.ColorYellow, pdfannot.StyleHighlight, "First", []pdfannot.NormRect{{X: 0.1, Y: 0.1, W: 0.2, H: 0.02}})
	_ = ts.AddHighlight(uid0, pdfannot.ColorBlue, pdfannot.StyleHighlight, "Second", []pdfannot.NormRect{{X: 0.1, Y: 0.2, W: 0.2, H: 0.02}})
	ts.UpdateAnnotationBody(hl1.ID, "Note v1")
	ts.UpdateAnnotationBody(hl1.ID, "Note v2")
	if !ts.Undo() || ts.Annot.Items[0].Body != "Note v1" {
		t.Fatalf("expected UpdateAnnotationBody undo to restore 'Note v1', got %+v", ts.Annot.Items[0])
	}

	// Render edit popover while PopNoteEditor is open, click delete, must not panic in same frame
	ts.lastViewportW = 900
	ts.lastViewportH = 700
	ts.pageRects[uid0] = ui.Rect{X: 100, Y: 40, W: 500, H: 700}
	ts.OpenEditPopover(hl1.ID, uid0, 0.2, 0.1)
	ts.StartPopoverNoteEdit(hl1.ID)

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			ts.renderEditPopover(c, 12, true, 900, 700)
		})
	}, 900, 700)
	tt.Frame()
	if err := tt.Click("删除批注"); err != nil {
		t.Fatalf("clicking delete inside popover failed: %v", err)
	}
	tt.Frame()
	if len(ts.Annot.Items) != 1 || ts.EditPopAnn != "" || ts.PopNoteEditor != nil {
		t.Fatalf("expected highlight deleted cleanly without panic, items=%d pop=%q", len(ts.Annot.Items), ts.EditPopAnn)
	}
}

func TestResolveToolbarPaletteDarkPaperInLightTheme(t *testing.T) {
	light := ui.Theme{
		Dark:       false,
		Accent:     ui.Hex("#2563EB"),
		Text:       ui.Hex("#111827"),
		TextMuted:  ui.Hex("#6B7280"),
		Background: ui.Hex("#FFFFFF"),
		Surface:    ui.Hex("#F3F4F6"),
		Border:     ui.Hex("#E5E7EB"),
	}
	pal := resolveToolbarPalette(&light, pdfannot.PaperDarkPaper)
	if !pal.darkSurface {
		t.Fatalf("expected darkSurface=true for PaperDarkPaper even on light theme")
	}
	if pal.idle.R < 190 || pal.fg.R < 220 || pal.line.A < 50 {
		t.Fatalf("expected high-contrast bright toolbar icons/lines on dark paper, got idle=%+v fg=%+v line=%+v", pal.idle, pal.fg, pal.line)
	}
}

func TestClickShowNoteToggle(t *testing.T) {
	doc := pdfengine.NewMockDocument("/tmp/click.pdf")
	ts := NewTabState("/tmp/click.pdf", doc, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()

	uid0 := ts.PageUIDAt(0)
	hl := ts.AddHighlight(uid0, pdfannot.ColorYellow, pdfannot.StyleHighlight, "Attention", []pdfannot.NormRect{{X: 0.1, Y: 0.1, W: 0.3, H: 0.04}})
	clickShow := false
	tt := ui.NewTester(func(c *ui.Context) {
		ts.View(c, RenderConfig{UIFontSize: 12, ShowAnnotations: true, ClickShowNote: clickShow}, nil)
	}, 900, 700)
	tt.Frame()

	rc := ts.pageRects[uid0]
	cx, cy := rc.X+rc.W*0.25, rc.Y+rc.H*0.12
	tt.ClickAt(cx, cy)
	tt.Frame()
	if ts.EditPopAnn != "" {
		t.Fatalf("expected popover NOT opened when ClickShowNote=false, got %q", ts.EditPopAnn)
	}
	if ts.ActiveAnnID != hl.ID {
		t.Fatalf("expected ActiveAnnID=%q when clicking annotated text with ClickShowNote=false, got %q", hl.ID, ts.ActiveAnnID)
	}

	clickShow = true
	tt.Frame()
	tt.ClickAt(cx, cy)
	tt.Frame()
	if ts.EditPopAnn != hl.ID {
		t.Fatalf("expected popover opened for %q when ClickShowNote=true, got %q", hl.ID, ts.EditPopAnn)
	}
}

func TestEditPopoverResizeAndDoubleClickReset(t *testing.T) {
	doc := pdfengine.NewMockDocument("/tmp/resize_pop.pdf")
	ts := NewTabState("/tmp/resize_pop.pdf", doc, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()
	ts.OnQuoteToMD = func(string, int, string, string) {}

	uid0 := ts.PageUIDAt(0)
	hl := ts.AddHighlight(uid0, pdfannot.ColorYellow, pdfannot.StyleHighlight, "ResizeTarget", []pdfannot.NormRect{{X: 0.2, Y: 0.1, W: 0.3, H: 0.02}})
	ts.UpdateAnnotationBody(hl.ID, "第一行内容\n\n第二行内容")
	ts.lastViewportW = 900
	ts.lastViewportH = 700
	ts.pageRects[uid0] = ui.Rect{X: 100, Y: 40, W: 500, H: 700}
	ts.OpenEditPopover(hl.ID, uid0, 0.3, 0.1)

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			ts.renderEditPopover(c, 12, true, 900, 700)
		})
	}, 900, 700)
	tt.Frame()

	for _, lbl := range []string{"高亮", "下划线", "波浪线", "删除线", "引用到笔记", "删除批注"} {
		if _, ok := tt.Access(lbl); !ok {
			t.Fatalf("expected popover icon button %q accessible", lbl)
		}
	}

	info, ok := tt.Access("拖动调整批注框大小")
	if !ok {
		t.Fatalf("expected resize corner handle accessible")
	}
	cx := info.Bounds.X + info.Bounds.W*0.5
	cy := info.Bounds.Y + info.Bounds.H*0.5
	tt.Press(cx, cy)
	tt.Frame()
	tt.Move(cx+90, cy+75)
	tt.Frame()
	tt.Release(cx+90, cy+75)
	tt.Frame()

	if ts.EditPopAnn != hl.ID {
		t.Fatalf("expected popover to stay open after resize drag, got %q", ts.EditPopAnn)
	}
	if ts.EditPop.W <= 360 || ts.EditPop.BodyH <= 100 {
		t.Fatalf("expected popover resized larger, got EditPop.W=%v EditPop.BodyH=%v", ts.EditPop.W, ts.EditPop.BodyH)
	}

	info2, ok := tt.Access("拖动调整批注框大小")
	if !ok {
		t.Fatalf("expected resize corner handle accessible after resize")
	}
	cx2 := info2.Bounds.X + info2.Bounds.W*0.5
	cy2 := info2.Bounds.Y + info2.Bounds.H*0.5
	tt.ClickAt(cx2, cy2)
	tt.Advance(80 * 1e6)
	tt.ClickAt(cx2, cy2)
	tt.Frame()

	if ts.EditPop.W != 0 || ts.EditPop.BodyH != 0 {
		t.Fatalf("expected double-click on resize grip to reset size to default, got EditPop.W=%v EditPop.BodyH=%v", ts.EditPop.W, ts.EditPop.BodyH)
	}
}

func TestPDFToolbarScaleCallbackAndSelectionBarColorMemory(t *testing.T) {
	doc := pdfengine.NewMockDocument("/tmp/selbar.pdf")
	ts := NewTabState("/tmp/selbar.pdf", doc, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, nil)
	defer ts.Close()

	var savedScale float32
	var savedColor string
	ts.OnToolbarScaleChange = func(s float32) { savedScale = s }
	ts.OnMarkupColorChange = func(col string) { savedColor = col }

	uid0 := ts.PageUIDAt(0)
	ts.lastViewportW = 900
	ts.lastViewportH = 700
	ts.pageRects[uid0] = ui.Rect{X: 100, Y: 40, W: 500, H: 700}
	ts.PendingSel = &PendingSelection{
		PageIdx:     0,
		PageUID:     uid0,
		Quote:       "Selected PDF text",
		Rects:       []pdfannot.NormRect{{X: 0.2, Y: 0.2, W: 0.3, H: 0.03}},
		AnchorNormX: 0.35,
		AnchorNormY: 0.2,
	}

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			ts.renderFloatingToolbar(c, 12, true, nil, nil)
			ts.renderSelectionBar(c, 12, true, 900, 700)
		})
	}, 900, 700)
	tt.Frame()

	// 1. 点击工具条缩放按钮触发持久化回调
	if err := tt.Click("工具条大小 100%（点击切换，拖动工具条可移动位置）"); err != nil {
		t.Fatalf("clicking toolbar size button failed: %v", err)
	}
	tt.Frame()
	if ts.TBScale != 1.2 || savedScale != 1.2 {
		t.Fatalf("expected TBScale=1.2 and callback fired, got ts=%v saved=%v", ts.TBScale, savedScale)
	}

	// 2. 所有图标动作按钮应完整可见（包含“引用到笔记”无裁切）
	for _, lbl := range []string{"高亮", "下划线", "波浪线", "删除线", "批注", "复制", "引用到笔记"} {
		info, ok := tt.Access(lbl)
		if !ok || info.Bounds.W <= 0 || info.Bounds.X+info.Bounds.W > 900 {
			t.Fatalf("expected selection bar icon %q fully visible without clipping, got ok=%v bounds=%+v", lbl, ok, info.Bounds)
		}
	}

	// 3. 点击颜色点仅更新与记忆颜色，不立即创建高亮，PendingSel 保持打开
	if err := tt.Click("选择晴空蓝（记忆颜色）"); err != nil {
		t.Fatalf("clicking blue color dot failed: %v", err)
	}
	tt.Frame()
	if len(ts.Annot.Items) != 0 || ts.PendingSel == nil {
		t.Fatalf("expected selecting color not to add highlight immediately, items=%d pending=%v", len(ts.Annot.Items), ts.PendingSel != nil)
	}
	if ts.MarkupColor != pdfannot.ColorBlue || savedColor != pdfannot.ColorBlue {
		t.Fatalf("expected MarkupColor=blue and persisted, got ts=%q saved=%q", ts.MarkupColor, savedColor)
	}

	// 4. 再点击“下划线”图标才使用记忆的蓝色生成下划线批注
	if err := tt.Click("下划线"); err != nil {
		t.Fatalf("clicking Underline icon failed: %v", err)
	}
	tt.Frame()
	if len(ts.Annot.Items) != 1 || ts.Annot.Items[0].Color != pdfannot.ColorBlue || ts.Annot.Items[0].Style != pdfannot.StyleUnderline {
		t.Fatalf("expected 1 blue underline annotation, got %+v", ts.Annot.Items)
	}
}

func TestApplyPaperFilterInPlaceMatchesCopy(t *testing.T) {
	for _, filter := range []pdfannot.PaperFilter{pdfannot.PaperSepia, pdfannot.PaperDarkPaper} {
		src := image.NewRGBA(image.Rect(0, 0, 4, 4))
		for y := 0; y < 4; y++ {
			for x := 0; x < 4; x++ {
				src.SetRGBA(x, y, color.RGBA{R: uint8(x * 60), G: uint8(y * 70), B: 200, A: 255})
			}
		}
		origPixel := src.RGBAAt(1, 1)
		copied := ApplyPaperFilter(src, filter)
		if src.RGBAAt(1, 1) != origPixel {
			t.Fatalf("ApplyPaperFilter must not mutate source image")
		}
		ApplyPaperFilterInPlace(src, filter)
		for y := 0; y < 4; y++ {
			for x := 0; x < 4; x++ {
				if src.RGBAAt(x, y) != copied.RGBAAt(x, y) {
					t.Fatalf("filter %s mismatch at (%d,%d): inplace=%+v copy=%+v", filter, x, y, src.RGBAAt(x, y), copied.RGBAAt(x, y))
				}
			}
		}
	}
}

func TestPageCacheCancelPendingAndLargePageBudget(t *testing.T) {
	readyCh := make(chan struct{}, 8)
	pc := NewPageCache(64<<20, func() {
		select {
		case readyCh <- struct{}{}:
		default:
		}
	})
	defer pc.Close()

	// 16 MiB (2000x2000) single page must be accepted by 64 MiB cache
	bigKey := CacheKey{PageUID: "p0", Width: 2000, Height: 2000, Filter: pdfannot.PaperOriginal}
	pc.GetOrRequest(bigKey, func() (*image.RGBA, error) {
		return image.NewRGBA(image.Rect(0, 0, 16, 16)), nil
	})
	select {
	case <-readyCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for large-key render")
	}
	if pc.FindAnyForPage("p0", 0, pdfannot.PaperOriginal) == nil {
		t.Fatalf("expected FindAnyForPage to return cached full page")
	}

	// Queue a blocking task, then a second queued task, and CancelPending()
	gate := make(chan struct{})
	pc.GetOrRequest(CacheKey{PageUID: "p1", Width: 100, Height: 100}, func() (*image.RGBA, error) {
		<-gate
		return image.NewRGBA(image.Rect(0, 0, 8, 8)), nil
	})
	time.Sleep(10 * time.Millisecond)
	canceledRan := false
	pc.GetOrRequest(CacheKey{PageUID: "p2", Width: 100, Height: 100}, func() (*image.RGBA, error) {
		canceledRan = true
		return image.NewRGBA(image.Rect(0, 0, 8, 8)), nil
	})
	pc.CancelPending()
	close(gate)
	time.Sleep(30 * time.Millisecond)
	if canceledRan {
		t.Fatalf("expected queued task p2 to be discarded by CancelPending")
	}
	if pc.FindAnyForPage("p0", 0, pdfannot.PaperOriginal) == nil {
		t.Fatalf("expected CancelPending to preserve already cached placeholder p0")
	}
}

func TestTabStateTrimMemoryAndThumbCache(t *testing.T) {
	doc := pdfengine.NewMockDocument("/tmp/trim.pdf")
	readyCh := make(chan struct{}, 8)
	ts := NewTabState("/tmp/trim.pdf", doc, pdfannot.DocumentState{Version: 1}, 1.0, LayoutSingle, pdfannot.PaperOriginal, func() {
		select {
		case readyCh <- struct{}{}:
		default:
		}
	})
	defer ts.Close()

	uid0 := ts.PageUIDAt(0)
	ts.Cache.GetOrRequest(CacheKey{PageUID: uid0, Width: 200, Height: 280, Filter: pdfannot.PaperOriginal}, func() (*image.RGBA, error) {
		return doc.RenderPage(0, 200, 280, 0)
	})
	ts.RenderThumbnailImage(0)

	deadline := time.After(2 * time.Second)
	for ts.Cache.FindAnyForPage(uid0, 0, pdfannot.PaperOriginal) == nil || ts.RenderThumbnailImage(0) == nil {
		select {
		case <-readyCh:
		case <-deadline:
			t.Fatalf("timed out waiting for main + thumb cache population")
		}
	}

	ts.TrimMemory()
	if ts.Cache.FindAnyForPage(uid0, 0, pdfannot.PaperOriginal) != nil {
		t.Fatalf("expected TrimMemory to clear main page cache")
	}
	if ts.RenderThumbnailImage(0) == nil {
		t.Fatalf("expected TrimMemory to preserve ThumbCache")
	}
	if ts.Doc == nil || ts.PageCount() != 3 {
		t.Fatalf("expected TrimMemory to keep document open")
	}
}

var _ = ui.Rect{}
