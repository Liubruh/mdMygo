package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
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
	if got := tab.PDF.PopNoteEditor.Buffer.String(); got != "后文点击测试" {
		t.Fatalf("expected trailing paragraph edited in place while math block stays rendered, got %q", got)
	}
	if !strings.Contains(tab.PDF.PopNotePrefix, "x^2") {
		t.Fatalf("expected math block preserved in PopNotePrefix, got %q", tab.PDF.PopNotePrefix)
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
