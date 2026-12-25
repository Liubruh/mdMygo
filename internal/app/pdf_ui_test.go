package app

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func writeSamplePDF(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	pdfBytes := "%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n" +
		"2 0 obj << /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >> endobj\n" +
		"3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R >> endobj\n" +
		"4 0 obj << /Length 44 >> stream\nBT /F1 12 Tf 72 720 Td (Attention Is All You Need) Tj ET\nendstream\nendobj\n" +
		"5 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 6 0 R >> endobj\n" +
		"6 0 obj << /Length 36 >> stream\nBT /F1 12 Tf 72 720 Td (BLEU 28.4 Results) Tj ET\nendstream\nendobj\n%%EOF\n"
	if err := os.WriteFile(p, []byte(pdfBytes), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOpenPDFTabAnnotateQuoteToMarkdownAndJump(t *testing.T) {
	ws := t.TempDir()
	pdfPath := writeSamplePDF(t, ws, "attention.pdf")

	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, _ := config.LoadStore(cfgPath)
	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	if err := ctrl.OpenFileInPlace(pdfPath); err != nil {
		t.Fatalf("OpenFileInPlace(pdf) failed: %v", err)
	}
	tab := ctrl.activeTab()
	if tab == nil || !tab.IsPDF || tab.PDF == nil {
		t.Fatalf("expected active tab to be PDF tab, got %+v", tab)
	}
	if tab.PDF.PageCount() != 2 {
		t.Fatalf("expected 2 PDF pages, got %d", tab.PDF.PageCount())
	}

	// 添加高亮与手写笔迹并验证伴生文件落盘
	uid1 := tab.PDF.PageUIDAt(1)
	hl := tab.PDF.AddHighlight(uid1, pdfannot.ColorGreen, pdfannot.StyleUnderline, "BLEU 28.4 Results", []pdfannot.NormRect{{X: 0.1, Y: 0.1, W: 0.3, H: 0.02}})
	if hl == nil {
		t.Fatalf("expected highlight added")
	}
	tab.PDF.AddInk(uid1, pdfannot.PenFountain, "#E5484D", 3.0, 0.9, []pdfannot.InkPoint{
		{X: 0.2, Y: 0.3, W: 3},
		{X: 0.35, Y: 0.35, W: 3},
	})
	tab.PDF.UpdateAnnotationBody(hl.ID, "SOTA 指标")

	loaded, err := pdfannot.Load(pdfPath)
	if err != nil || len(loaded.Items) != 2 {
		t.Fatalf("expected 2 persisted PDF annotations in sidecar, got err=%v items=%+v", err, loaded.Items)
	}

	// 引用到分屏 Markdown 笔记
	ctrl.QuotePDFToMarkdown(pdfPath, 2, "BLEU 28.4 Results", "SOTA 指标")
	if ctrl.SplitMode != SplitHorizontal || ctrl.Panes[1] == nil {
		t.Fatalf("expected SplitHorizontal opened with Markdown notes pane")
	}
	notesTab := ctrl.Panes[1].activeTab()
	if notesTab == nil || notesTab.IsPDF || notesTab.Editor == nil {
		t.Fatalf("expected Markdown tab in right split pane")
	}
	mdContent := notesTab.Editor.Buffer.String()
	if !strings.Contains(mdContent, "[[attention.pdf#page=2|p.2]]") {
		t.Fatalf("expected page citation link in Markdown notes, got:\n%s", mdContent)
	}

	// 从 Markdown 点击 [[attention.pdf#page=2]] 跳回 PDF 指定页
	ctrl.ActivePane = 1
	ctrl.syncActivePointers()
	ctrl.OpenMarkdownLink("wikilink:attention.pdf#page=2")
	if ctrl.ActivePane != 0 || ctrl.activeTab() != tab || tab.PDF.ActivePageIdx != 1 {
		t.Fatalf("expected OpenMarkdownLink to jump to PDF pane page 2, got pane=%d pageIdx=%d", ctrl.ActivePane, tab.PDF.ActivePageIdx)
	}

	// 验证纸面滤镜切换与持久化
	ctrl.CyclePDFPaperFilter(tab)
	if ctrl.currentConfig().PDFPaperFilter != string(pdfannot.PaperSepia) {
		t.Fatalf("expected paper filter cycled to sepia, got %q", ctrl.currentConfig().PDFPaperFilter)
	}
}

func TestPDFRoutingBypassesAndLifecycle(t *testing.T) {
	ws := t.TempDir()
	pdfPath := writeSamplePDF(t, ws, "1706.03762v7.pdf")
	mdPath := filepath.Join(ws, "notes.md")
	if err := os.WriteFile(mdPath, []byte("# Notes\n\nhello markdown"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. PickFirstMarkdown prefers non-PDF docs even when PDF sorts earlier alphabetically
	picked := PickFirstMarkdown(ws)
	if filepath.Base(picked) != "notes.md" {
		t.Fatalf("expected PickFirstMarkdown to prefer notes.md over PDF, got %q", picked)
	}

	// 2. Folder containing only PDF falls back to PDF
	pdfOnlyDir := t.TempDir()
	onlyPDF := writeSamplePDF(t, pdfOnlyDir, "paper.pdf")
	if got := PickFirstMarkdown(pdfOnlyDir); got != onlyPDF {
		t.Fatalf("expected PDF fallback %q, got %q", onlyPDF, got)
	}

	// 3. NewWindowController initialized with a .pdf host path creates a real PDF tab
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, _ := config.LoadStore(cfgPath)
	host := docstore.New("", "Untitled.md")
	_, _ = host.OpenFile(pdfPath)
	ctrl := NewWindowController(host, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	t0 := ctrl.activeTab()
	if t0 == nil || !t0.IsPDF || t0.PDF == nil {
		t.Fatalf("expected NewWindowController with .pdf host to create PDF tab, got %+v", t0)
	}

	// 4. Switching to an already-open tab that somehow held a .pdf without IsPDF=true repairs it into a PDF tab
	brokenHost := docstore.New("%PDF-1.4 raw", "paper.pdf")
	_, _ = brokenHost.OpenFile(onlyPDF)
	brokenTab := ctrl.newEditorTab(brokenHost, nil, onlyPDF)
	brokenTab.IsPDF = false
	ctrl.Panes[0].Tabs = append(ctrl.Panes[0].Tabs, brokenTab)
	if err := ctrl.OpenFileInPlace(onlyPDF); err != nil {
		t.Fatalf("OpenFileInPlace(onlyPDF) failed: %v", err)
	}
	repaired := ctrl.activeTab()
	if repaired == nil || !repaired.IsPDF || repaired.PDF == nil {
		t.Fatalf("expected broken non-PDF tab for .pdf path to be replaced with PDF tab")
	}

	// 5. EnsureSplit on a PDF tab opens a PDF tab in pane 1
	ctrl.EnsureSplit(SplitHorizontal)
	if ctrl.SplitMode != SplitHorizontal || ctrl.Panes[1] == nil || ctrl.Panes[1].activeTab() == nil || !ctrl.Panes[1].activeTab().IsPDF {
		t.Fatalf("expected EnsureSplit on PDF tab to create PDF tab in pane 1")
	}

	// 6. Replacing a PDF tab with a Markdown file in OpenModeReplace cleanly switches back to Markdown
	_ = store.Update(func(c *config.Config) {
		c.SameFolderOpenMode = config.OpenModeReplace
	})
	ctrl.CloseSplit(1)
	if err := ctrl.OpenFileInPlace(mdPath); err != nil {
		t.Fatalf("OpenFileInPlace(mdPath) failed: %v", err)
	}
	mdTab := ctrl.activeTab()
	if mdTab == nil || mdTab.IsPDF || mdTab.PDF != nil || mdTab.Editor == nil || !strings.Contains(mdTab.Editor.Buffer.String(), "hello markdown") {
		t.Fatalf("expected clean Markdown tab after replacing PDF tab, got %+v", mdTab)
	}

	// 7. RestoreDraftBackups ignores .pdf OrigPath drafts
	backupDir := t.TempDir()
	ctrl.BackupDir = backupDir
	_ = docstore.SaveDrafts(backupDir, []docstore.DraftSnapshot{
		{ID: "pdf-1", OrigPath: pdfPath, Name: filepath.Base(pdfPath), Content: "%PDF-1.4"},
	})
	if restored := ctrl.RestoreDraftBackups(); restored != 0 {
		t.Fatalf("expected 0 drafts restored for .pdf OrigPath, got %d", restored)
	}
}

func TestPDFDrawerNoteEditorFitContentAndCommit(t *testing.T) {
	ws := t.TempDir()
	pdfPath := writeSamplePDF(t, ws, "note_drawer.pdf")
	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	if err := ctrl.OpenFileInPlace(pdfPath); err != nil {
		t.Fatalf("OpenFileInPlace failed: %v", err)
	}
	tab := ctrl.activeTab()
	uid0 := tab.PDF.PageUIDAt(0)
	hl := tab.PDF.AddHighlight(uid0, pdfannot.ColorGreen, pdfannot.StyleHighlight, "Attention", []pdfannot.NormRect{{X: 0.1, Y: 0.1, W: 0.2, H: 0.02}})
	ctrl.startPDFDrawerNoteEdit(hl.ID)
	if ctrl.pdfEditingAnnID != hl.ID || ctrl.pdfNoteEditor == nil {
		t.Fatalf("expected right drawer PDF note editor started for %s", hl.ID)
	}
	if !ctrl.pdfNoteEditor.FitContent || !ctrl.pdfNoteEditor.NoScrollbars {
		t.Fatalf("expected pdfNoteEditor FitContent=true and NoScrollbars=true")
	}
	ctrl.pdfNoteEditor.Buffer.Edit(editor.Edit{Start: 0, End: ctrl.pdfNoteEditor.Buffer.Len(), Text: "这段讨论生存分析基础"})
	ctrl.commitPDFNoteEdit(tab)
	if ctrl.pdfEditingAnnID != "" || ctrl.pdfNoteEditor != nil {
		t.Fatalf("expected commitPDFNoteEdit to clear editing state")
	}
	var savedBody string
	for _, it := range tab.PDF.Annot.Items {
		if it.ID == hl.ID {
			savedBody = it.Body
		}
	}
	if savedBody != "这段讨论生存分析基础" {
		t.Fatalf("expected saved drawer note body, got %q", savedBody)
	}
}

func TestHandleExternalLaunchPDFAndInitialPlaceholder(t *testing.T) {
	ws := t.TempDir()
	pdfPath := writeSamplePDF(t, ws, "right_click.pdf")
	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New(WelcomeMarkdown, "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	ctrl.HandleExternalLaunch(pdfPath, ws)
	tab := ctrl.activeTab()
	if tab == nil || !tab.IsPDF || tab.PDF == nil {
		t.Fatalf("expected HandleExternalLaunch with PDF to open native PDF tab, got %+v", tab)
	}
	if got := filepath.Clean(tab.PDF.Path); got != filepath.Clean(pdfPath) {
		t.Fatalf("expected PDF path %q, got %q", pdfPath, got)
	}
}

func TestPDFPopoverNoteMarkdownClickEntersInPlaceEdit(t *testing.T) {
	ws := t.TempDir()
	pdfPath := writeSamplePDF(t, ws, "popover_md.pdf")
	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	if err := ctrl.OpenFileInPlace(pdfPath); err != nil {
		t.Fatalf("OpenFileInPlace failed: %v", err)
	}
	tab := ctrl.activeTab()
	uid0 := tab.PDF.PageUIDAt(0)
	hl := tab.PDF.AddHighlight(uid0, pdfannot.ColorYellow, pdfannot.StyleHighlight, "Attention", []pdfannot.NormRect{{X: 0.1, Y: 0.1, W: 0.2, H: 0.02}})
	tab.PDF.UpdateAnnotationBody(hl.ID, "第一段 **加粗** $\\alpha$\n\n第二段点击测试")

	tt := ui.NewTester(func(c *ui.Context) {
		cfg := ctrl.currentConfig()
		_, ctrl.themeSpec = ApplyTheme(c, cfg)
		ui.Box(c).Fill().Children(func() {
			ctrl.renderPDFPaneForTab(c, cfg, 0, tab)
		})
	}, 900, 700)
	tt.Frame()

	tab.PDF.OpenEditPopover(hl.ID, uid0, 0.2, 0.1)
	tt.Frame()

	if err := tt.Click("第二段点击测试"); err != nil {
		t.Fatalf("clicking rendered markdown paragraph inside popover failed: %v", err)
	}
	tt.Frame()
	if tab.PDF.PopNoteEditingID != hl.ID || tab.PDF.PopNoteEditor == nil {
		t.Fatalf("expected in-place popover editing started for %q, got %q", hl.ID, tab.PDF.PopNoteEditingID)
	}
	if got := tab.PDF.PopNoteEditor.Buffer.String(); got != "第一段 **加粗** $\\alpha$\n\n第二段点击测试" {
		t.Fatalf("expected multi-paragraph note unified in popover editor without splitting on blank line, got %q", got)
	}
	if _, ok := tt.Access("粘贴截图或插入本地图片 (Ctrl+V)"); ok {
		t.Fatalf("expected footer image button removed")
	}
	if _, ok := tt.Access("插入行内公式 $...$"); ok {
		t.Fatalf("expected footer inline math button removed")
	}
	if _, ok := tt.Access("新增块级公式 $$...$$"); ok {
		t.Fatalf("expected footer block math button removed")
	}

	tab.PDF.CommitPopoverNoteEdit()
	tab.PDF.UpdateAnnotationBody(hl.ID, "前文段落\n\n$$\nx^2\n$$\n\n后文点击测试")
	tt.Frame()
	if err := tt.Click("后文点击测试"); err != nil {
		t.Fatalf("clicking paragraph after math block failed: %v", err)
	}
	tt.Frame()
	if got := tab.PDF.PopNoteEditor.Buffer.String(); got != "前文段落\n\n$$\nx^2\n$$\n\n后文点击测试" {
		t.Fatalf("expected full note body loaded into unified popover editor, got %q", got)
	}
	if tab.PDF.PopNotePrefix != "" || tab.PDF.PopNoteSuffix != "" {
		t.Fatalf("expected PopNotePrefix/PopNoteSuffix empty in unified editing, got %q / %q", tab.PDF.PopNotePrefix, tab.PDF.PopNoteSuffix)
	}
	if len(tab.PDF.PopNoteEditor.Blocks()) == 0 {
		t.Fatalf("expected math block kept rendered inside PopNoteEditor.Blocks()")
	}

	pdfState := tab.PDF
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	ctrl.openImageLightbox(bmp, "note-img", 1, 1)
	ctrl.syncActivePointers()
	if tab.LiveUI == nil || ctrl.LiveUI != tab.LiveUI || !ctrl.LiveUI.LightboxOpen {
		t.Fatalf("expected PDF tab image lightbox to persist across syncActivePointers, tabLiveUI=%v ctrlLiveUI=%v", tab.LiveUI, ctrl.LiveUI)
	}

	// Confirm PopNoteNeedFocus is cleared by note_body.go after focus so outside click dismisses popover while editing.
	tt.Frame()
	if pdfState.PopNoteNeedFocus {
		t.Fatalf("expected note_body.go to clear PopNoteNeedFocus after first edit frame")
	}
	tt.ClickAt(880, 680)
	tt.Frame()
	if pdfState.EditPopAnn != "" {
		t.Fatalf("expected outside click to dismiss PDF popover during note edit, got %q", pdfState.EditPopAnn)
	}
	pdfState.OpenEditPopover(hl.ID, uid0, 0.2, 0.1)
	tt.Frame()
	pdfState.StartPopoverNoteEdit(hl.ID)
	tt.Frame()

	end := pdfState.PopNoteEditor.Buffer.Len()
	pdfState.PopNoteEditor.Buffer.Edit(editor.Edit{Start: end, End: end, Text: "\n已保存内容"})
	pdfState.CommitPopoverNoteEdit()
	if rt := ctrl.pdfPopNoteRTs[pdfState]; rt != nil && rt.liveUI != nil {
		t.Fatalf("expected direct CommitPopoverNoteEdit to clear pdfPopNoteRTs liveUI")
	}

	pdfState.StartPopoverNoteEdit(hl.ID)
	end = pdfState.PopNoteEditor.Buffer.Len()
	pdfState.PopNoteEditor.Buffer.Edit(editor.Edit{Start: end, End: end, Text: "\n关闭提交"})
	ctrl.CloseTab(0, 0)
	var savedBody string
	for _, it := range pdfState.Annot.Items {
		if it.ID == hl.ID {
			savedBody = it.Body
		}
	}
	if !strings.Contains(savedBody, "已保存内容") || !strings.Contains(savedBody, "关闭提交") {
		t.Fatalf("expected both direct commit and CloseTab commit persisted, got %q", savedBody)
	}
	if _, exists := ctrl.pdfPopNoteRTs[pdfState]; exists {
		t.Fatalf("expected CloseTab to clean up pdfPopNoteRTs entry")
	}
}

func TestPDFToolbarScaleAndColorPersistedAcrossReopen(t *testing.T) {
	ws := t.TempDir()
	pdfPath := writeSamplePDF(t, ws, "persist_prefs.pdf")
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	store1, err := config.LoadStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	ctrl1 := NewWindowController(docstore.New("", "Untitled.md"), store1, safeguard.New())
	ctrl1.BackupDir = t.TempDir()
	if err := ctrl1.OpenFileInPlace(pdfPath); err != nil {
		t.Fatal(err)
	}
	tab1 := ctrl1.activeTab()
	if tab1 == nil || tab1.PDF == nil {
		t.Fatalf("expected PDF tab opened")
	}
	tab1.PDF.OnToolbarScaleChange(1.4)
	tab1.PDF.OnMarkupColorChange(pdfannot.ColorPurple)

	// 模拟重启软件：重新 LoadStore 并创建新 WindowController 打开 PDF
	store2, err := config.LoadStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	ctrl2 := NewWindowController(docstore.New("", "Untitled.md"), store2, safeguard.New())
	ctrl2.BackupDir = t.TempDir()
	if err := ctrl2.OpenFileInPlace(pdfPath); err != nil {
		t.Fatal(err)
	}
	tab2 := ctrl2.activeTab()
	if tab2 == nil || tab2.PDF == nil {
		t.Fatalf("expected PDF tab reopened")
	}
	if tab2.PDF.TBScale != 1.4 || tab2.PDF.MarkupColor != pdfannot.ColorPurple {
		t.Fatalf("expected persisted TBScale=1.4 and MarkupColor=purple, got scale=%v color=%q", tab2.PDF.TBScale, tab2.PDF.MarkupColor)
	}
}

func TestRightDrawersIconFirstTabsAndFilters(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ws := t.TempDir()
	mdPath := filepath.Join(ws, "paper-notes.md")
	refPath := filepath.Join(ws, "ref.md")
	pdfPath := writeSamplePDF(t, ws, "attention.pdf")
	if err := os.WriteFile(mdPath, []byte("# Paper\n\nKey paragraph here.\n\n$$\nx^2\n$$\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(refPath, []byte("# Ref\n\nSee [[paper-notes]] and [[attention.pdf]].\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Sidebar.SetPendingRoot(ws)

	// 1. Markdown right drawer: compact Claude-Code-style Notes/Backlinks toggle pill & close button only
	if err := ctrl.OpenFileInPlace(mdPath); err != nil {
		t.Fatal(err)
	}
	n1 := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, false)
	ctrl.UpdateAnnotationBody(n1.ID, "MD 段落笔记")
	n2 := ctrl.AnnotateBlock(ctrl.activeTab(), annotations.TargetMath, 4, "x^2")
	ctrl.UpdateAnnotationBody(n2.ID, "MD 公式笔记")
	ctrl.commitActiveAnnotationEdit()
	ctrl.AnnotationPanelOpen = true
	ctrl.RightDrawerTab = "notes"

	tester := ui.NewTester(ctrl.View, 1240, 760)
	tester.Frame()
	tester.Advance(350 * time.Millisecond)
	tester.Frame()

	for _, label := range []string{"批注", "反向链接"} {
		info, ok := tester.AccessByRole(ui.RoleTab, label)
		if !ok || info.Description == "" || info.Bounds.W < 40 || info.Bounds.W > 96 || info.Bounds.H < 24 || info.Bounds.H > 32 {
			t.Fatalf("expected compact MD drawer RoleTab %q (40<=w<=96, 24<=h<=32) with tooltip, ok=%v info=%+v", label, ok, info)
		}
	}
	if closeInfo, ok := tester.AccessByRole(ui.RoleButton, "收起批注栏"); !ok || closeInfo.Bounds.W < 30 || closeInfo.Bounds.H < 30 {
		t.Fatalf("expected enlarged MD drawer close button (>=30px), ok=%v info=%+v", ok, closeInfo)
	}
	for _, removed := range []string{"一键导出全部批注为 Markdown 读书笔记", "新建批注 (Ctrl+Alt+M)", "一键隐藏全部高亮与批注 (Ctrl+Alt+H)"} {
		if _, ok := tester.Access(removed); ok {
			t.Fatalf("expected clutter button %q removed from MD drawer header", removed)
		}
	}
	for _, removedTab := range []string{"全部", "段落", "公式", "代码"} {
		if _, ok := tester.AccessByRole(ui.RoleTab, removedTab); ok {
			t.Fatalf("expected filter tab %q removed from MD drawer header", removedTab)
		}
	}
	if !tester.HasText("MD 段落笔记") || !tester.HasText("MD 公式笔记") {
		t.Fatalf("expected both MD notes visible in minimalist drawer")
	}
	if err := tester.Click("反向链接"); err != nil {
		t.Fatalf("click 反向链接 tab failed: %v", err)
	}
	tester.Frame()
	if ctrl.RightDrawerTab != "backlinks" || !tester.HasText("ref.md") || tester.HasText("第 3 行") {
		t.Fatalf("expected backlinks tab with compact L3 badge, got tab=%q texts=%v", ctrl.RightDrawerTab, tester.Texts())
	}

	// 2. PDF right drawer: same compact toggle pill & close button only, hiding body-less ink strokes
	ctrl.RightDrawerTab = "notes"
	if err := ctrl.OpenFileInPlace(pdfPath); err != nil {
		t.Fatal(err)
	}
	pdfTab := ctrl.activeTab()
	beforeCount := pdfMeaningfulNoteCount(pdfTab.PDF.Annot.Items)
	uid0 := pdfTab.PDF.PageUIDAt(0)
	hl := pdfTab.PDF.AddHighlight(uid0, pdfannot.ColorGreen, pdfannot.StyleHighlight, "Attention", []pdfannot.NormRect{{X: 0.1, Y: 0.1, W: 0.2, H: 0.02}})
	pdfTab.PDF.UpdateAnnotationBody(hl.ID, "PDF 高亮评注")
	ink := pdfTab.PDF.AddInk(uid0, pdfannot.PenFountain, "#E5484D", 3.0, 0.9, []pdfannot.InkPoint{{X: 0.2, Y: 0.3, W: 3}, {X: 0.3, Y: 0.35, W: 3}})
	pdfTab.PDF.UpdateAnnotationBody(ink.ID, "PDF 手写批注")
	_ = pdfTab.PDF.AddInk(uid0, pdfannot.PenFountain, "#E5484D", 3.0, 0.9, []pdfannot.InkPoint{{X: 0.4, Y: 0.4, W: 3}, {X: 0.5, Y: 0.45, W: 3}})

	tester.Frame()
	tester.Advance(350 * time.Millisecond)
	tester.Frame()

	for _, label := range []string{"批注", "反向链接"} {
		info, ok := tester.AccessByRole(ui.RoleTab, label)
		if !ok || info.Description == "" || info.Bounds.W < 40 || info.Bounds.W > 96 || info.Bounds.H < 24 || info.Bounds.H > 32 {
			t.Fatalf("expected compact PDF drawer RoleTab %q (40<=w<=96, 24<=h<=32) with tooltip, ok=%v info=%+v", label, ok, info)
		}
	}
	if closeInfo, ok := tester.AccessByRole(ui.RoleButton, "收起批注栏"); !ok || closeInfo.Bounds.W < 30 || closeInfo.Bounds.H < 30 {
		t.Fatalf("expected enlarged PDF drawer close button (>=30px), ok=%v info=%+v", ok, closeInfo)
	}
	wantDesc := fmt.Sprintf("批注 (%d)", beforeCount+2)
	if notesTab, ok := tester.AccessByRole(ui.RoleTab, "批注"); !ok || notesTab.Description != wantDesc {
		t.Fatalf("expected PDF notes count to exclude body-less ink stroke (%s), got %+v", wantDesc, notesTab)
	}
	for _, removed := range []string{"导出批注为 Markdown 读书笔记", "一键隐藏全部高亮与批注 (Ctrl+Alt+H)"} {
		if _, ok := tester.Access(removed); ok {
			t.Fatalf("expected clutter button %q removed from PDF drawer header", removed)
		}
	}
	for _, removedTab := range []string{"全部", "标记", "框选/便签", "手写"} {
		if _, ok := tester.AccessByRole(ui.RoleTab, removedTab); ok {
			t.Fatalf("expected filter tab %q removed from PDF drawer header", removedTab)
		}
	}
	if !tester.HasText("PDF 高亮评注") || !tester.HasText("PDF 手写批注") {
		t.Fatalf("expected PDF highlight and commented ink notes visible")
	}
	if err := tester.Click("反向链接"); err != nil {
		t.Fatalf("click PDF 反向链接 tab failed: %v", err)
	}
	tester.Frame()
	if ctrl.RightDrawerTab != "backlinks" || !tester.HasText("ref.md") {
		t.Fatalf("expected PDF backlinks tab to list ref.md, got tab=%q", ctrl.RightDrawerTab)
	}
}

func TestTopLeftHeaderCollapseAndExpand(t *testing.T) {
	ws := t.TempDir()
	aPath := filepath.Join(ws, "alpha_doc.md")
	bPath := filepath.Join(ws, "beta_doc.md")
	if err := os.WriteFile(aPath, []byte("# Alpha\n\nBody A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte("# Beta\n\nBody B\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("# Single\n\nBody", "single_doc.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.JumpToLine(2)

	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()
	tester.Frame()

	// 1. Single-tab floating header: hide filename left and expand back.
	if !tester.HasText("single_doc.md") {
		t.Fatalf("expected single_doc.md visible before collapse")
	}
	if err := tester.Click("向左隐藏文件名"); err != nil {
		t.Fatalf("click 向左隐藏文件名 failed: %v", err)
	}
	tester.Frame()
	if !ctrl.isTopHeaderLeftCollapsed(0) || tester.HasText("single_doc.md") {
		t.Fatalf("expected single_doc.md hidden when collapsed")
	}
	if _, ok := tester.Access("展开文件名与标签"); !ok {
		t.Fatalf("expected expand toggle visible while collapsed")
	}
	if _, ok := tester.Access("文档内查找 (Ctrl+F)"); !ok {
		t.Fatalf("expected right-side controls preserved while collapsed")
	}
	if err := tester.Click("展开文件名与标签"); err != nil {
		t.Fatalf("click 展开文件名与标签 failed: %v", err)
	}
	tester.Frame()
	if ctrl.isTopHeaderLeftCollapsed(0) || !tester.HasText("single_doc.md") {
		t.Fatalf("expected single_doc.md restored after expand")
	}

	// 2. Multi-tab bar: hide tab bar left and expand back (both GlassEffect=true and false).
	if err := ctrl.OpenFileInPlace(aPath); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.OpenFileInPlace(bPath); err != nil {
		t.Fatal(err)
	}
	for _, glass := range []bool{true, false} {
		store.UpdateMemoryOnly(func(c *config.Config) {
			c.GlassEffect = glass
		})
		tester.Frame()
		if !tester.HasText("alpha_doc.md") || !tester.HasText("beta_doc.md") {
			t.Fatalf("expected multi-tab labels visible before collapse (glass=%v)", glass)
		}
		if err := tester.Click("向左隐藏标签栏"); err != nil {
			t.Fatalf("click 向左隐藏标签栏 failed (glass=%v): %v", glass, err)
		}
		tester.Frame()
		if !ctrl.isTopHeaderLeftCollapsed(0) || tester.HasText("alpha_doc.md") || tester.HasText("beta_doc.md") {
			t.Fatalf("expected tab labels hidden when collapsed (glass=%v)", glass)
		}
		if _, ok := tester.Access("水平分屏（左右对照 · Ctrl+\\）"); !ok {
			t.Fatalf("expected right split controls preserved while tab bar collapsed (glass=%v)", glass)
		}
		if err := tester.Click("展开文件名与标签"); err != nil {
			t.Fatalf("click 展开文件名与标签 failed (glass=%v): %v", glass, err)
		}
		tester.Frame()
		if ctrl.isTopHeaderLeftCollapsed(0) || !tester.HasText("alpha_doc.md") || !tester.HasText("beta_doc.md") {
			t.Fatalf("expected multi-tab labels restored after expand (glass=%v)", glass)
		}
	}
}

func TestMultiTabNoSubBreadcrumbFarRightScrollbarAndPDFFindOverlay(t *testing.T) {
	ws := t.TempDir()
	docA := filepath.Join(ws, "alpha_long.md")
	docB := filepath.Join(ws, "beta_short.md")
	pdfPath := writeSamplePDF(t, ws, "paper.pdf")

	var linesA []string
	linesA = append(linesA, "# 第一章 多文件与滚动条验证", "", "## 1.1 长文档测试段落", "")
	for i := 0; i < 90; i++ {
		linesA = append(linesA, "这是一段用于撑开垂直滚动条的正文内容，验证滚动条停靠在视口最右侧而不是紧贴纸面列边缘。")
	}
	if err := os.WriteFile(docA, []byte(strings.Join(linesA, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docB, []byte("# Second File\n\nShort body.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	store.UpdateMemoryOnly(func(c *config.Config) {
		c.ShowSidebar = false
		c.ContentMaxWidth = 680
	})
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docA); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.OpenFileInPlace(docB); err != nil {
		t.Fatal(err)
	}
	ctrl.SwitchTab(0, 0) // 回到长文档 alpha_long.md（多标签模式）

	tester := ui.NewTester(ctrl.View, 1280, 760)
	tester.Frame()
	tester.Frame()

	// 1. 多标签模式下不再显示第二排面包屑/查找条（pane-sub-crumb-*）
	if _, ok := tester.Access("定位当前大纲章节"); ok {
		t.Fatalf("expected second-row sub-breadcrumb hidden when multiple tabs are open, texts=%v", tester.Texts())
	}
	if tester.HasText("§ 第一章") || tester.HasText("§ 1.1") {
		t.Fatalf("expected no sub-breadcrumb section pill under multi-tab bar, texts=%v", tester.Texts())
	}

	// 2. 编辑器原生滚动条已关闭，自定义文档滚动条停靠在编辑器最右侧边缘（远超居中 680px 纸面列右边界）并可点击滚动
	tabA := ctrl.activeTab()
	if !tabA.Editor.NoScrollbars {
		t.Fatalf("expected built-in inner editor scrollbar disabled (NoScrollbars=true)")
	}
	sbInfo, ok := tester.Access("文档滚动条")
	if !ok {
		t.Fatalf("expected far-right 文档滚动条 element in scrollable document")
	}
	if sbInfo.Bounds.X+sbInfo.Bounds.W < 1260 {
		t.Fatalf("expected scrollbar anchored at far right edge of 1280px window (not next to 680px paper), got bounds=%+v", sbInfo.Bounds)
	}
	beforeY := tabA.Editor.ScrollY()
	tester.ClickAt(sbInfo.Bounds.X+sbInfo.Bounds.W*0.5, sbInfo.Bounds.Y+sbInfo.Bounds.H*0.8)
	tester.Frame()
	if tabA.Editor.ScrollY() <= beforeY {
		t.Fatalf("expected clicking far-right scrollbar track to scroll down, before=%v after=%v", beforeY, tabA.Editor.ScrollY())
	}

	// 3. PDF 标签下按 Ctrl+F 弹出右上角悬浮查找框执行检索（而非打开已移除的侧边栏搜索页签）
	if err := ctrl.OpenFileInNewTab(pdfPath); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyF)
	tester.Frame()
	if !ctrl.Finding {
		t.Fatalf("expected Ctrl+F in PDF tab to open floating find overlay")
	}
	if ctrl.Store.Get().ShowSidebar {
		t.Fatalf("expected PDF Ctrl+F NOT to force open sidebar search tab")
	}
	tester.Type("Attention")
	tester.Frame()
	deadline := time.Now().Add(1500 * time.Millisecond)
	var hitsLen int
	for time.Now().Before(deadline) {
		if hitsLen = len(ctrl.activeTab().PDF.CurrentSearchHits()); hitsLen > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if hitsLen == 0 {
		t.Fatalf("expected PDF search for Attention to find hits (Query=%q SearchQuery=%q)", ctrl.Query, ctrl.activeTab().PDF.SearchQuery)
	}
	tester.Frame()
	if !tester.HasText("1/1") && !tester.HasText("1/2") {
		if _, ok := tester.Access("关闭查找 (Esc)"); !ok {
			t.Fatalf("expected floating PDF find close button")
		}
	}
}
