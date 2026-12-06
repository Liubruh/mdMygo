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
	if ts.EditPopAnn != hl.ID || !ts.editPopJustOpened {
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
			ts.renderEditPopover(c, 12, 900, 700)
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

var _ = ui.Rect{}
