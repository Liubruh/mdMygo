package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/annotstore"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/sidebar"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo/ui"
)

var appTestExternalRoot string

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "mdmygo-app-test-*")
	if err == nil {
		appTestExternalRoot = tmp
		annotstore.SetExternalRoot(tmp)
	}
	code := m.Run()
	annotstore.SetExternalRoot("")
	annotstore.SetLibraryRoot("")
	if tmp != "" {
		_ = os.RemoveAll(tmp)
	}
	os.Exit(code)
}

func TestMultiProjectWorkspaceReadmeViewReadingShelfAndQuickFinder(t *testing.T) {
	ctrl, store, _ := newTestController(t)

	wsBase := t.TempDir()
	proj1 := filepath.Join(wsBase, "rust-ledger")
	proj2 := filepath.Join(wsBase, "ml-notes")

	mustWrite := func(base, rel, content string) string {
		full := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return full
	}

	p1RootRM := mustWrite(proj1, "README.md", "# Rust Ledger\n\n纯文本复式记账工具。\n\n## 安装\n\ncargo install\n")
	p1CoreRM := mustWrite(proj1, "crates/core/README.md", "# Ledger Core Engine\n\n账户模型与分录校验。\n"+strings.Repeat("\n普通段落正文。\n", 40))
	mustWrite(proj1, "main.rs", "fn main() {}\n")
	p2RootRM := mustWrite(proj2, "README.md", "# ML Notes\n\n机器学习笔记总览。\n")
	p2TransRM := mustWrite(proj2, "transformer/README.md", "# Transformer Architecture\n\nAttention 与位置编码推导。\n")

	// 1. 多项目工作区：依次挂载两个项目文件夹
	ctrl.AddProjectFolder(proj1)
	ctrl.AddProjectFolder(proj2)
	cfg1 := store.Get()
	if roots := cfg1.ActiveWorkspaceRoots(); len(roots) != 2 {
		t.Fatalf("expected 2 active workspace roots, got %v", roots)
	}

	tester := ui.NewTester(ctrl.View, 1200, 780)
	tester.Frame()

	// 2. 统一文件树视图：同时展示多个项目目录及其内部 README 与子文件夹
	ctrl.SetSidebarTab(config.SidebarFiles)
	tester.Frame()
	if !tester.HasText("rust-ledger") || !tester.HasText("ml-notes") {
		t.Fatalf("expected both project headers visible in multi-root sidebar")
	}
	if !tester.HasText("README.md") || !tester.HasText("crates") || !tester.HasText("transformer") {
		t.Fatalf("expected unified multi-root file tree with README.md and subfolders, got texts=%v", tester.Texts())
	}

	// 3. 阅读架：加入在读/参考分组、拖拽移动、自动续读
	ctrl.ToggleReadingShelf(p1CoreRM, "")
	ctrl.AddToReadingShelf(p2TransRM, "", config.ShelfGroupRef)
	ctrl.updateConfig(func(c *config.Config) {
		c.UpdateReadingProgress(p1CoreRM, "Ledger Core Engine", 260, 42, time.Now().Unix()-3600)
	})
	tester.Frame()
	if tester.HasText("在读 · 1") || tester.HasText("参考 · 1") {
		t.Fatalf("expected reading shelf section removed from left sidebar, texts=%v", tester.Texts())
	}
	if _, ok := tester.Access("阅读架"); ok {
		t.Fatalf("expected no 阅读架 section node in left sidebar, texts=%v", tester.Texts())
	}

	// 打开旧版阅读架中的文档应直接续读，且不冲掉多项目工作区
	if err := ctrl.OpenFileInPlace(p1CoreRM); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if len(ctrl.Sidebar.ProjectRoots()) != 2 {
		t.Fatalf("expected multi-root workspace preserved after opening shelf doc, got %v", ctrl.Sidebar.ProjectRoots())
	}
	tester.Frame()
	tester.Frame()
	tester.Frame()
	if tester.HasText("上次读到 42%") || tester.HasText("继续阅读") {
		t.Fatal("automatic resume should not require a confirmation banner")
	}
	if ctrl.Editor.ScrollY() < 250 || ctrl.Editor.ScrollY() > 270 {
		t.Fatalf("expected ScrollY restored near saved offset, got %v", ctrl.Editor.ScrollY())
	}

	// 5. Ctrl+P 跨项目快速查找：支持 @项目名、Tab 仅 README 与 Ctrl+D 一键加入阅读架
	ctrl.OpenQuickOpenPalette()
	tester.Frame()
	if !ctrl.QuickFinderOpen || !tester.HasText("★ 阅读架") {
		t.Fatalf("expected QuickFinderOpen with reading shelf section")
	}

	// 输入 @ml transformer 过滤出 ml-notes 下的 Transformer README
	ctrl.qfQuery = "@ml transformer"
	tester.Frame()
	_, flat, projPrefix := ctrl.buildQuickFinderGroups(store.Get())
	if projPrefix != "ml" || len(flat) != 1 || !strings.EqualFold(filepath.Clean(flat[0].Path), filepath.Clean(p2TransRM)) {
		t.Fatalf("expected @ml transformer to match transformer/README.md, got prefix=%q flat=%+v", projPrefix, flat)
	}

	// 输入 @rust rust 并按 Ctrl+D 将 rust-ledger 根 README 加入阅读架（不关闭浮层）
	ctrl.qfQuery = "@rust 复式记账"
	tester.Frame()
	tester.Key(ui.Ctrl, ui.KeyD)
	tester.Frame()
	if !ctrl.QuickFinderOpen {
		t.Fatalf("expected Ctrl+D inside QuickFinder to keep overlay open")
	}
	cfgAfterD := store.Get()
	if _, item := cfgAfterD.FindReadingShelfItem(p1RootRM); item == nil {
		t.Fatalf("expected Ctrl+D in QuickFinder to add %s to reading shelf", p1RootRM)
	}

	// 验证清空按钮可清空筛选词并恢复完整分组视图，且液态玻璃模式渲染稳定
	if clearBtn, ok := tester.AccessByRole(ui.RoleButton, "清空搜索"); !ok {
		t.Fatalf("expected clear search button visible inside QuickFinder when query is non-empty")
	} else {
		tester.ClickAt(clearBtn.Bounds.X+clearBtn.Bounds.W/2, clearBtn.Bounds.Y+clearBtn.Bounds.H/2)
		tester.Frame()
	}
	if ctrl.qfQuery != "" || !tester.HasText("★ 阅读架") {
		t.Fatalf("expected QuickFinder clear button to reset query and restore shelf section, got query=%q", ctrl.qfQuery)
	}
	ctrl.updateConfig(func(c *config.Config) { c.GlassEffect = true })
	tester.Frame()
	if !tester.HasText("★ 阅读架") {
		t.Fatalf("expected QuickFinder to render cleanly with GlassEffect=true")
	}
	ctrl.CloseQuickFinder()
	tester.Frame()

	// 6. 多项目跨仓库全文搜索：同时命中两个项目并带项目名前缀
	ctrl.SetWorkspaceSearchQuery("README")
	if len(ctrl.wsSearchResults) == 0 {
		// 搜索中文正文关键词验证两个项目同时命中
		ctrl.SetWorkspaceSearchQuery("工具")
	}
	ctrl.SetWorkspaceSearchQuery("与")
	hasP1, hasP2 := false, false
	for _, m := range ctrl.wsSearchResults {
		if strings.HasPrefix(m.RelPath, "rust-ledger/") {
			hasP1 = true
		}
		if strings.HasPrefix(m.RelPath, "ml-notes/") {
			hasP2 = true
		}
	}
	if !hasP1 || !hasP2 {
		t.Fatalf("expected multi-root workspace search hits from both projects, got %+v", ctrl.wsSearchResults)
	}
	_ = p2RootRM
}

func TestSingleLibraryCopyImportExternalAnnotationsAndMovePersistence(t *testing.T) {
	extRoot := t.TempDir()
	annotstore.SetExternalRoot(extRoot)
	t.Cleanup(func() {
		annotstore.SetExternalRoot(appTestExternalRoot)
		annotstore.SetLibraryRoot("")
	})

	ctrl, store, _ := newTestController(t)
	libDir := t.TempDir()
	extDir := t.TempDir()

	// 1. Switch to single-library mode and verify Quiet-style sidebar without multi-project wrapper.
	ctrl.SwitchLibrary(libDir)
	if _, err := os.Stat(filepath.Join(libDir, ".mdmygo", "library.json")); err != nil {
		t.Fatalf("expected .mdmygo/library.json marker created: %v", err)
	}
	tester := ui.NewTester(ctrl.View, 1240, 800)
	tester.Frame()
	libInfo, ok := tester.Access("文档库")
	if !ok || libInfo.Bounds.H <= 0 {
		t.Fatalf("expected accessible Quiet '文档库' parent folder button in sidebar, ok=%v info=%+v", ok, libInfo)
	}
	if tester.HasText("项目") {
		t.Fatalf("expected no '项目' text label in sidebar, texts=%v", tester.Texts())
	}
	tester.Move(libInfo.Bounds.X+20, libInfo.Bounds.Y+libInfo.Bounds.H*0.5)
	tester.Frame()
	if err := tester.Click("新建"); err != nil {
		t.Fatalf("expected hover '新建' button in Quiet library header: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Access("导入文件…"); !ok {
		t.Fatalf("expected '导入文件…' item inside BoardUI New dropdown, texts=%v", tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	// 2. Open external Markdown (with local image) & PDF outside library:
	//    sidebar keeps libDir, no .mdmygo created in extDir, and "收入文档库" button is visible.
	extAssets := filepath.Join(extDir, "assets")
	if err := os.MkdirAll(extAssets, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extAssets, "fig.png"), []byte("png-external-fig"), 0o644); err != nil {
		t.Fatal(err)
	}
	extMD := filepath.Join(extDir, "external-paper.md")
	mdText := "# External Paper\n\nKey insight for external annotation.\n\n![fig](assets/fig.png)\n"
	if err := os.WriteFile(extMD, []byte(mdText), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.OpenFileInPlace(extMD); err != nil {
		t.Fatal(err)
	}
	roots := ctrl.Sidebar.ProjectRoots()
	if len(roots) != 1 || !sameFilePathClean(roots[0], libDir) {
		t.Fatalf("expected opening external file NOT to hijack library sidebar, got %v", roots)
	}
	idx := strings.Index(mdText, "Key insight")
	ctrl.Editor.Select(idx, idx+len("Key insight"))
	note := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, true)
	if note == nil {
		t.Fatalf("expected MD annotation created")
	}
	ctrl.UpdateAnnotationBody(note.ID, "External MD annotation")
	ctrl.commitActiveAnnotationEdit()

	tester.Frame()
	if _, ok := tester.Access("收入文档库"); !ok {
		t.Fatalf("expected '收入文档库' button visible for external MD file")
	}
	if _, err := os.Stat(filepath.Join(extDir, ".mdmygo")); !os.IsNotExist(err) {
		t.Fatalf("expected NO .mdmygo folder in external directory %s, got err=%v", extDir, err)
	}

	extPDF := writeSamplePDF(t, extDir, "external-study.pdf")
	if err := ctrl.OpenFileInPlace(extPDF); err != nil {
		t.Fatal(err)
	}
	pdfTab := ctrl.activeTab()
	if pdfTab == nil || !pdfTab.IsPDF || pdfTab.PDF == nil {
		t.Fatalf("expected active PDF tab")
	}
	uid0 := pdfTab.PDF.PageUIDAt(0)
	hl := pdfTab.PDF.AddHighlight(uid0, pdfannot.ColorBlue, pdfannot.StyleHighlight, "Attention", []pdfannot.NormRect{{X: 0.1, Y: 0.2, W: 0.3, H: 0.02}})
	if hl == nil {
		t.Fatalf("expected PDF highlight added")
	}
	pdfTab.PDF.UpdateAnnotationBody(hl.ID, "External PDF note")
	pdfTab.PDF.RotatePage(0)
	if _, err := os.Stat(filepath.Join(extDir, ".mdmygo")); !os.IsNotExist(err) {
		t.Fatalf("expected NO .mdmygo folder in external PDF directory %s, got err=%v", extDir, err)
	}

	// 3. Move/rename external MD & PDF externally and reopen in fresh controller -> recover all notes & PageEdits.
	movedDir := t.TempDir()
	movedMD := filepath.Join(movedDir, "external-paper-moved.md")
	movedPDF := filepath.Join(movedDir, "external-study-moved.pdf")
	if err := os.MkdirAll(filepath.Join(movedDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movedDir, "assets", "fig.png"), []byte("png-external-fig"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(extMD, movedMD); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(extPDF, movedPDF); err != nil {
		t.Fatal(err)
	}

	ctrl2 := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl2.BackupDir = t.TempDir()
	if err := ctrl2.OpenFileInPlace(movedMD); err != nil {
		t.Fatal(err)
	}
	ctrl2.ensureTabAnnotationsLoaded(ctrl2.activeTab())
	if got := ctrl2.activeTab().Notes; len(got) != 1 || got[0].Body != "External MD annotation" {
		t.Fatalf("expected moved external MD to recover annotations, got %+v", got)
	}
	if err := ctrl2.OpenFileInPlace(movedPDF); err != nil {
		t.Fatal(err)
	}
	reopenedPDF := ctrl2.activeTab()
	if reopenedPDF == nil || !reopenedPDF.IsPDF || len(reopenedPDF.PDF.Annot.Items) != 1 ||
		reopenedPDF.PDF.Annot.Items[0].Body != "External PDF note" ||
		len(reopenedPDF.PDF.Annot.PageEdits) == 0 || reopenedPDF.PDF.Annot.PageEdits[0].Rotation != 90 {
		t.Fatalf("expected moved external PDF to recover highlights + rotation, got %+v", reopenedPDF.PDF.Annot)
	}

	// 4. Click "收入文档库" on movedMD and movedPDF -> copy-import into library while originals & original annotations stay intact.
	tester2 := ui.NewTester(ctrl2.View, 1240, 800)
	if err := ctrl2.OpenFileInPlace(movedMD); err != nil {
		t.Fatal(err)
	}
	tester2.Frame()
	if err := tester2.Click("收入文档库"); err != nil {
		t.Fatalf("click 收入文档库 on MD failed: %v", err)
	}
	tester2.Frame()
	importedMDPath := ctrl2.Host.State().Path
	if !isSubPath(libDir, importedMDPath) {
		t.Fatalf("expected active tab switched into library %s, got %s", libDir, importedMDPath)
	}
	if _, ok := tester2.Access("收入文档库"); ok {
		t.Fatalf("expected '收入文档库' pill hidden once file is inside library")
	}
	if _, err := os.Stat(filepath.Join(libDir, "assets", "fig.png")); err != nil {
		t.Fatalf("expected referenced image copied to library: %v", err)
	}
	ctrl2.ensureTabAnnotationsLoaded(ctrl2.activeTab())
	if len(ctrl2.activeTab().Notes) != 1 || ctrl2.activeTab().Notes[0].Body != "External MD annotation" {
		t.Fatalf("expected imported MD tab to preserve annotations, got %+v", ctrl2.activeTab().Notes)
	}
	if sp := annotations.SidecarPath(importedMDPath); !strings.Contains(filepath.ToSlash(sp), "/.mdmygo/annotations/doc-") {
		t.Fatalf("expected library MD annotation stored in .mdmygo/annotations, got %q", sp)
	}
	if origNotes, err := annotations.Load(movedMD); err != nil || len(origNotes) != 1 {
		t.Fatalf("expected original external MD annotations still intact, err=%v notes=%+v", err, origNotes)
	}

	// Import movedPDF into library as well.
	if err := ctrl2.OpenFileInPlace(movedPDF); err != nil {
		t.Fatal(err)
	}
	tester2.Frame()
	if err := tester2.Click("收入文档库"); err != nil {
		t.Fatalf("click 收入文档库 on PDF failed: %v", err)
	}
	tester2.Frame()
	importedPDFPath := ctrl2.Host.State().Path
	if !isSubPath(libDir, importedPDFPath) || ctrl2.activeTab() == nil || !ctrl2.activeTab().IsPDF {
		t.Fatalf("expected active PDF tab switched into library %s, got %s", libDir, importedPDFPath)
	}
	if st := ctrl2.activeTab().PDF.Annot; len(st.Items) != 1 || st.Items[0].Body != "External PDF note" || st.PageEdits[0].Rotation != 90 {
		t.Fatalf("expected imported PDF tab to preserve annotations + rotation, got %+v", st)
	}
	if sp := pdfannot.SidecarPath(importedPDFPath); !strings.Contains(filepath.ToSlash(sp), "/.mdmygo/annotations/doc-") {
		t.Fatalf("expected library PDF annotation stored in .mdmygo/annotations, got %q", sp)
	}
	if origPDF, err := pdfannot.Load(movedPDF); err != nil || len(origPDF.Items) != 1 || origPDF.PageEdits[0].Rotation != 90 {
		t.Fatalf("expected original external PDF annotations preserved, err=%v st=%+v", err, origPDF)
	}

	// 5. Manual OS copy of an annotated external file into library -> auto-adopted via L2 on open.
	manualSrc := filepath.Join(extDir, "manual-source.md")
	manualContent := "# Manual Copy\n\nUnique paragraph for manual L2 adoption test.\n"
	if err := os.WriteFile(manualSrc, []byte(manualContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := annotations.Save(manualSrc, []annotations.Note{{
		ID:        "n-man",
		Kind:      annotations.TargetText,
		Color:     annotations.ColorGreen,
		Line:      2,
		Quote:     "Unique paragraph",
		Body:      "Adopted from external store",
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}}); err != nil {
		t.Fatal(err)
	}
	manualDst := filepath.Join(libDir, "manual-copy.md")
	if err := os.WriteFile(manualDst, []byte(manualContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ctrl2.OpenFileInPlace(manualDst); err != nil {
		t.Fatal(err)
	}
	ctrl2.ensureTabAnnotationsLoaded(ctrl2.activeTab())
	if got := ctrl2.activeTab().Notes; len(got) != 1 || got[0].Body != "Adopted from external store" {
		t.Fatalf("expected manual copy into library to adopt external annotations via L2, got %+v", got)
	}
	if sp := annotations.SidecarPath(manualDst); !strings.Contains(filepath.ToSlash(sp), "/.mdmygo/annotations/doc-") {
		t.Fatalf("expected adopted annotation written inside library .mdmygo/annotations, got %q", sp)
	}

	// 6. finishActiveFileImport must not overwrite an unrelated active tab if the source tab was closed during import.
	orphanSrc := filepath.Join(extDir, "orphan-src.md")
	if err := os.WriteFile(orphanSrc, []byte("# Orphan Source\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unrelatedPath := filepath.Join(libDir, "unrelated.md")
	if err := os.WriteFile(unrelatedPath, []byte("# Unrelated Active Tab\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ctrl2.OpenFileInPlace(unrelatedPath); err != nil {
		t.Fatal(err)
	}
	orphanMgr := docstore.New("", filepath.Base(orphanSrc))
	_, _ = orphanMgr.OpenFile(orphanSrc)
	closedTab := ctrl2.newEditorTab(orphanMgr, nil, orphanSrc)
	snap, ok := ctrl2.captureActiveFileImport(closedTab)
	if !ok {
		t.Fatalf("expected captureActiveFileImport to succeed for unattached external tab")
	}
	out := ctrl2.executeActiveFileImport(snap)
	if _, err := ctrl2.finishActiveFileImport(snap, out); err != nil {
		t.Fatalf("finishActiveFileImport failed: %v", err)
	}
	if gotPath := ctrl2.Host.State().Path; !sameFilePathClean(gotPath, unrelatedPath) {
		t.Fatalf("expected unrelated active tab %s preserved when source tab was closed, got %s", unrelatedPath, gotPath)
	}

	// 7. ConfigureLaunch with isExplicitFile=false (folder launch containing top-level README.md) must NOT be treated as an external file launch.
	extFolder := t.TempDir()
	extFolderReadme := filepath.Join(extFolder, "README.md")
	if err := os.WriteFile(extFolderReadme, []byte("# Ext Folder\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctrlLaunch := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrlLaunch.ConfigureLaunch(extFolderReadme, extFolder, false)
	if !sameFilePathClean(ctrlLaunch.Sidebar.PendingRoot, extFolder) {
		t.Fatalf("expected folder launch (isExplicitFile=false) to set PendingRoot=%s, got %s", extFolder, ctrlLaunch.Sidebar.PendingRoot)
	}
	// Whereas isExplicitFile=true on an external file MUST keep the active library in the sidebar.
	ctrlFileLaunch := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrlFileLaunch.ConfigureLaunch(extFolderReadme, extFolder, true)
	if !sameFilePathClean(ctrlFileLaunch.Sidebar.RootPath(), libDir) {
		t.Fatalf("expected explicit external file launch to keep library %s, got %s", libDir, ctrlFileLaunch.Sidebar.RootPath())
	}

	// 8. Reading Shelf item imported via ImportActiveFileToLibrary updates path in place without duplicating shelf card.
	shelfExt := filepath.Join(extDir, "shelf-note.md")
	if err := os.WriteFile(shelfExt, []byte("# Shelf Note\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctrl2.AddToReadingShelf(shelfExt, "Shelf Note", config.ShelfGroupReading)
	_ = store.Update(func(c *config.Config) {
		c.UpdateReadingProgress(shelfExt, "Shelf Note", 180, 35, time.Now().Unix())
	})
	beforeShelfCount := len(store.Get().ReadingShelf)
	if err := ctrl2.OpenFileInPlace(shelfExt); err != nil {
		t.Fatal(err)
	}
	dstShelf, err := ctrl2.ImportActiveFileToLibrary()
	if err != nil || !isSubPath(libDir, dstShelf) {
		t.Fatalf("expected shelfExt imported into library, dst=%q err=%v", dstShelf, err)
	}
	cfgAfterShelf := store.Get()
	if len(cfgAfterShelf.ReadingShelf) != beforeShelfCount {
		t.Fatalf("expected shelf count %d unchanged (in-place path update, no duplicate), got %d: %+v", beforeShelfCount, len(cfgAfterShelf.ReadingShelf), cfgAfterShelf.ReadingShelf)
	}
	if _, item := cfgAfterShelf.FindReadingShelfItem(shelfExt); item != nil {
		t.Fatalf("expected old external shelf path replaced")
	}
	if _, item := cfgAfterShelf.FindReadingShelfItem(dstShelf); item == nil || item.Progress != 35 {
		t.Fatalf("expected library shelf item with preserved progress 35, got %+v", item)
	}
}

func TestEnsureInitialLibraryUpgradesLegacyMultiProjectConfig(t *testing.T) {
	extRoot := t.TempDir()
	annotstore.SetExternalRoot(extRoot)
	t.Cleanup(func() {
		annotstore.SetExternalRoot(appTestExternalRoot)
		annotstore.SetLibraryRoot("")
	})

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	p1 := filepath.Join(t.TempDir(), "news_python")
	p2 := filepath.Join(t.TempDir(), "mdMygo")
	_ = os.MkdirAll(p1, 0o755)
	_ = os.MkdirAll(p2, 0o755)
	if err := store.Update(func(c *config.Config) {
		c.AddWorkspaceRoot(p1)
		c.AddWorkspaceRoot(p2)
		c.SidebarTab = config.SidebarFiles
		c.ShowSidebar = true
	}); err != nil {
		t.Fatal(err)
	}

	libDir := filepath.Join(t.TempDir(), "mdMygo Library")
	got := EnsureInitialLibrary(store, libDir)
	if !sameFilePathClean(got, libDir) {
		t.Fatalf("expected EnsureInitialLibrary=%q, got %q", libDir, got)
	}
	if _, err := os.Stat(filepath.Join(libDir, ".mdmygo", "library.json")); err != nil {
		t.Fatalf("expected .mdmygo/library.json created: %v", err)
	}
	cfg := store.Get()
	if !sameFilePathClean(cfg.ActiveLibraryRoot(), libDir) {
		t.Fatalf("expected ActiveLibraryRoot=%q, got %q", libDir, cfg.ActiveLibraryRoot())
	}
	if len(cfg.Workspaces) == 0 || len(cfg.Workspaces[0].Roots) != 2 {
		t.Fatalf("expected legacy Workspaces preserved for compatibility, got %+v", cfg.Workspaces)
	}

	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if roots := ctrl.Sidebar.ProjectRoots(); len(roots) != 1 || !sameFilePathClean(roots[0], libDir) {
		t.Fatalf("expected upgraded controller to show single library %q, got %v", libDir, roots)
	}
	tester := ui.NewTester(ctrl.View, 1200, 760)
	tester.Frame()
	libInfo, ok := tester.Access("文档库")
	if !ok || libInfo.Bounds.H <= 0 {
		t.Fatalf("expected accessible Quiet '文档库' parent folder button in sidebar, ok=%v info=%+v", ok, libInfo)
	}
	if tester.HasText("项目") || !tester.HasText("导入文件…") {
		t.Fatalf("expected single-library UI with empty import card and no '项目' label, texts=%v", tester.Texts())
	}

	// Switching explicitly back to legacy compatibility workspace must not be overridden on next launch.
	ctrl.SwitchWorkspace(cfg.Workspaces[0].ID)
	cfgAfterSwitch := store.Get()
	if cfgAfterSwitch.ActiveLibraryRoot() != "" || len(cfgAfterSwitch.Libraries) == 0 {
		t.Fatalf("expected SwitchWorkspace to clear active LibraryPath while keeping Libraries history")
	}
	if again := EnsureInitialLibrary(store, libDir); again != "" {
		t.Fatalf("expected EnsureInitialLibrary NOT to override user's explicit switch away, got %q", again)
	}
}

func TestMovePathInWorkspaceUpdatesTabsShelfAndAnnotations(t *testing.T) {
	libDir := filepath.Join(t.TempDir(), "Library")
	subA := filepath.Join(libDir, "folderA")
	subNested := filepath.Join(subA, "sub")
	if err := os.MkdirAll(subNested, 0o755); err != nil {
		t.Fatal(err)
	}
	docPath := filepath.Join(libDir, "note.md")
	if err := os.WriteFile(docPath, []byte("# Note\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Update(func(c *config.Config) {
		c.SetActiveLibrary(libDir)
		c.ToggleReadingShelf(docPath, "Note", config.ShelfGroupReading)
		c.AddRecentFile(docPath)
	})

	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}
	tab := ctrl.activeTab()
	if tab == nil || tab.Host == nil {
		t.Fatalf("expected active tab")
	}
	tab.Host.Set("# Unsaved Edit\n")

	// 1. 拖入 folderA：验证磁盘移动、打开标签页路径与未保存内容保留、阅读架与最近文件更新
	if err := ctrl.MovePathInWorkspace(docPath, subA); err != nil {
		t.Fatalf("MovePathInWorkspace into folderA failed: %v", err)
	}
	movedDoc := filepath.Join(subA, "note.md")
	if _, err := os.Stat(docPath); !os.IsNotExist(err) {
		t.Fatalf("expected old doc removed from root")
	}
	if _, err := os.Stat(movedDoc); err != nil {
		t.Fatalf("expected moved doc at %q: %v", movedDoc, err)
	}
	if !sameFilePathClean(tab.Host.State().Path, movedDoc) || !tab.Host.State().Edited || tab.Host.Content() != "# Unsaved Edit\n" {
		t.Fatalf("expected tab updated to %q preserving unsaved edits, got path=%q edited=%v content=%q",
			movedDoc, tab.Host.State().Path, tab.Host.State().Edited, tab.Host.Content())
	}
	cfgAfter := store.Get()
	if len(cfgAfter.ReadingShelf) == 0 || !sameFilePathClean(cfgAfter.ReadingShelf[0].Path, movedDoc) {
		t.Fatalf("expected ReadingShelf path updated to %q, got %+v", movedDoc, cfgAfter.ReadingShelf)
	}
	if len(cfgAfter.RecentFiles) == 0 || !sameFilePathClean(cfgAfter.RecentFiles[0], movedDoc) {
		t.Fatalf("expected RecentFiles path updated to %q, got %+v", movedDoc, cfgAfter.RecentFiles)
	}

	// 2. 禁止将 folderA 拖入自身子目录 subNested
	if err := ctrl.MovePathInWorkspace(subA, subNested); err == nil {
		t.Fatalf("expected cycle move folderA -> folderA/sub to fail")
	}

	// 3. 拖回根目录 libDir
	if err := ctrl.MovePathInWorkspace(movedDoc, libDir); err != nil {
		t.Fatalf("MovePathInWorkspace out to libDir failed: %v", err)
	}
	if _, err := os.Stat(docPath); err != nil {
		t.Fatalf("expected doc moved back to root %q: %v", docPath, err)
	}
	if !sameFilePathClean(tab.Host.State().Path, docPath) {
		t.Fatalf("expected tab path restored to %q, got %q", docPath, tab.Host.State().Path)
	}
}

func TestExternalLaunchInsideLibrarySubfolderPreservesLibraryRoot(t *testing.T) {
	libDir := t.TempDir()
	subDir := filepath.Join(libDir, "papers")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	docPath := filepath.Join(subDir, "note.md")
	if err := os.WriteFile(docPath, []byte("# Paper\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, err := config.LoadStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Update(func(c *config.Config) {
		c.SetActiveLibrary(libDir)
	})
	ctrl := NewWindowController(docstore.New(libDir, "note.md"), store, safeguard.New())
	ctrl.HandleExternalLaunchWithMode(docPath, subDir, true)

	roots := ctrl.Sidebar.ProjectRoots()
	if len(roots) != 1 || !sameFilePathClean(roots[0], libDir) {
		t.Fatalf("expected library root %q preserved on explicit subfolder file launch, got %v", libDir, roots)
	}
}

func TestRenameFolderAndMoveSharedSplitPaneTabs(t *testing.T) {
	libDir := t.TempDir()
	oldDir := filepath.Join(libDir, "drafts")
	targetDir := filepath.Join(libDir, "archive")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	docPath := filepath.Join(oldDir, "paper.md")
	if err := os.WriteFile(docPath, []byte("# Draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, err := config.LoadStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Update(func(c *config.Config) {
		c.SetActiveLibrary(libDir)
		c.ToggleReadingShelf(docPath, "Draft", config.ShelfGroupReading)
	})
	ctrl := NewWindowController(docstore.New(libDir, "paper.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}
	pane0Tab := ctrl.Panes[0].activeTab()
	pane0Tab.Host.Set("# Unsaved Draft\n")

	// Open a sibling tab in Pane 1 sharing the same DocumentHost.
	ctrl.SplitMode = SplitHorizontal
	if ctrl.Panes[1] == nil {
		ctrl.Panes[1] = &EditorPane{ID: 1}
	}
	pane1Tab := ctrl.newEditorTab(pane0Tab.Host, pane0Tab.Editor.Buffer, docPath)
	pane1Tab.NotesLoadedPath = docPath
	ctrl.Panes[1].Tabs = append(ctrl.Panes[1].Tabs, pane1Tab)

	// 1. Rename folder drafts -> final: both tabs keep dirty content and update NotesLoadedPath + ReadingShelf.
	if err := ctrl.RenamePathInWorkspace(oldDir, "final"); err != nil {
		t.Fatalf("RenamePathInWorkspace folder failed: %v", err)
	}
	renamedDoc := filepath.Join(libDir, "final", "paper.md")
	if !sameFilePathClean(pane0Tab.Host.State().Path, renamedDoc) || !pane0Tab.Host.State().Edited || pane0Tab.Host.Content() != "# Unsaved Draft\n" {
		t.Fatalf("expected pane0 host updated to %q preserving dirty content, got path=%q edited=%v content=%q",
			renamedDoc, pane0Tab.Host.State().Path, pane0Tab.Host.State().Edited, pane0Tab.Host.Content())
	}
	if !sameFilePathClean(pane1Tab.NotesLoadedPath, renamedDoc) {
		t.Fatalf("expected shared pane1 tab NotesLoadedPath updated to %q, got %q", renamedDoc, pane1Tab.NotesLoadedPath)
	}
	if len(store.Get().ReadingShelf) == 0 || !sameFilePathClean(store.Get().ReadingShelf[0].Path, renamedDoc) {
		t.Fatalf("expected ReadingShelf updated to %q, got %+v", renamedDoc, store.Get().ReadingShelf)
	}

	// 2. Move renamed file into archive: both shared tabs update cleanly.
	if err := ctrl.MovePathInWorkspace(renamedDoc, targetDir); err != nil {
		t.Fatalf("MovePathInWorkspace failed: %v", err)
	}
	movedDoc := filepath.Join(targetDir, "paper.md")
	if !sameFilePathClean(pane0Tab.NotesLoadedPath, movedDoc) || !sameFilePathClean(pane1Tab.NotesLoadedPath, movedDoc) {
		t.Fatalf("expected both pane tabs updated to %q, got p0=%q p1=%q", movedDoc, pane0Tab.NotesLoadedPath, pane1Tab.NotesLoadedPath)
	}
}

func TestImportEmptyFolderToLibraryShowsSuccessAndAppearsInSidebar(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	libDir := filepath.Join(t.TempDir(), "Library")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	emptyDir := filepath.Join(t.TempDir(), "MyEmptyFolder")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Update(func(c *config.Config) {
		c.SetActiveLibrary(libDir)
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})

	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	ctrl.ImportPathsToLibrary([]string{emptyDir}, "", false)

	dst := filepath.Join(libDir, "MyEmptyFolder")
	if info, err := os.Stat(dst); err != nil || !info.IsDir() {
		t.Fatalf("expected imported empty folder at %q, err=%v", dst, err)
	}
	if ctrl.pendingNotice == nil {
		t.Fatalf("expected success notice after importing empty folder")
	}
	if ctrl.pendingNotice.kind != "success" || ctrl.pendingNotice.title != "已复制导入文档库" || ctrl.pendingNotice.desc != "已导入 1 个文件夹" {
		t.Fatalf("unexpected notice: %+v", ctrl.pendingNotice)
	}

	tester := ui.NewTester(ctrl.View, 1200, 760)
	tester.Frame()
	if !tester.HasText("MyEmptyFolder") {
		t.Fatalf("expected MyEmptyFolder visible in sidebar tree, texts=%v", tester.Texts())
	}

	// Re-importing a folder already inside the library shows the existing info notice.
	ctrl.pendingNotice = nil
	ctrl.ImportPathsToLibrary([]string{dst}, "", false)
	if ctrl.pendingNotice == nil {
		t.Fatalf("expected info notice when importing folder already inside library")
	}
	if ctrl.pendingNotice.kind != "info" || ctrl.pendingNotice.desc != "所选内容已在文档库中或不受支持" {
		t.Fatalf("unexpected notice for in-library folder: %+v", ctrl.pendingNotice)
	}
}

func TestEnsureInitialLibraryRecreatesMissingDefaultButNotCustom(t *testing.T) {
	extRoot := t.TempDir()
	annotstore.SetExternalRoot(extRoot)
	t.Cleanup(func() {
		annotstore.SetExternalRoot(appTestExternalRoot)
		annotstore.SetLibraryRoot("")
	})

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	defaultLib := filepath.Join(t.TempDir(), "mdMygo Library")
	got := EnsureInitialLibrary(store, defaultLib)
	if !sameFilePathClean(got, defaultLib) {
		t.Fatalf("expected initial default library %q, got %q", defaultLib, got)
	}
	if err := os.RemoveAll(defaultLib); err != nil {
		t.Fatal(err)
	}
	got2 := EnsureInitialLibrary(store, defaultLib)
	if !sameFilePathClean(got2, defaultLib) {
		t.Fatalf("expected default library retained %q, got %q", defaultLib, got2)
	}
	if _, err := os.Stat(filepath.Join(defaultLib, ".mdmygo", "library.json")); err != nil {
		t.Fatalf("expected missing default library recreated with marker: %v", err)
	}

	customMissing := filepath.Join(t.TempDir(), "custom-removed-lib")
	if err := store.Update(func(c *config.Config) {
		c.SetActiveLibrary(customMissing)
	}); err != nil {
		t.Fatal(err)
	}
	EnsureInitialLibrary(store, defaultLib)
	if _, err := os.Stat(customMissing); !os.IsNotExist(err) {
		t.Fatalf("expected custom missing library NOT to be silently recreated, stat err=%v", err)
	}

	if runtime.GOOS != "windows" {
		caseVariant := filepath.Join(filepath.Dir(defaultLib), "mdmygo Library")
		if err := store.Update(func(c *config.Config) {
			c.SetActiveLibrary(caseVariant)
		}); err != nil {
			t.Fatal(err)
		}
		EnsureInitialLibrary(store, defaultLib)
		if _, err := os.Stat(caseVariant); !os.IsNotExist(err) {
			t.Fatalf("expected case-variant custom library %q NOT to be recreated on %s, stat err=%v", caseVariant, runtime.GOOS, err)
		}
	}
}

func TestSidebarScanGenInvalidatesStaleScans(t *testing.T) {
	w := &WindowController{Sidebar: sidebar.New()}
	rootA := filepath.Join(t.TempDir(), "projA")
	rootB := filepath.Join(t.TempDir(), "projB")

	docsA1 := w.nextSidebarScanGen("docs", rootA)
	allA1 := w.nextSidebarScanGen("all", rootA)
	readmeA1 := w.nextSidebarScanGen("readme", rootA)
	docsB1 := w.nextSidebarScanGen("docs", rootB)

	if !w.isCurrentSidebarScanGen("docs", rootA, docsA1) ||
		!w.isCurrentSidebarScanGen("all", rootA, allA1) ||
		!w.isCurrentSidebarScanGen("readme", rootA, readmeA1) ||
		!w.isCurrentSidebarScanGen("docs", rootB, docsB1) {
		t.Fatal("expected distinct (kind, root) scan generations to be independently current")
	}

	docsA2 := w.nextSidebarScanGen("docs", rootA)
	if w.isCurrentSidebarScanGen("docs", rootA, docsA1) {
		t.Fatal("expected superseded docs scan generation for rootA to be invalid")
	}
	if !w.isCurrentSidebarScanGen("docs", rootA, docsA2) ||
		!w.isCurrentSidebarScanGen("all", rootA, allA1) ||
		!w.isCurrentSidebarScanGen("readme", rootA, readmeA1) ||
		!w.isCurrentSidebarScanGen("docs", rootB, docsB1) {
		t.Fatal("expected bumping docs gen for rootA not to invalidate other kinds or roots")
	}

	// Non-primary active root completing with current docs generation must apply via ApplyProjectIndex.
	if err := os.MkdirAll(rootA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(rootB, 0o755); err != nil {
		t.Fatal(err)
	}
	idxA, err := workspace.NewShallowIndex(rootA)
	if err != nil {
		t.Fatal(err)
	}
	w.Sidebar.SetProjectRoots([]string{rootB, rootA})
	w.Sidebar.MarkProjectLoading(rootA, false)
	genA := w.nextSidebarScanGen("docs", rootA)
	cacheGen := w.Sidebar.CacheGen
	w.Sidebar.SetProjectRoots([]string{rootB, rootA})
	w.completeWorkspaceRootScan(rootA, cacheGen, genA, idxA, nil)
	keyA := strings.ToLower(filepath.Clean(rootA))
	if w.Sidebar.LoadingRoots[keyA] {
		t.Fatalf("expected LoadingRoots cleared for non-primary rootA, loading=%+v", w.Sidebar.LoadingRoots)
	}
	if w.Sidebar.ProjectTrees[keyA] != idxA {
		t.Fatalf("expected ProjectTrees populated for non-primary rootA, got %v", w.Sidebar.ProjectTrees[keyA])
	}
	if !sameFilePathClean(w.Sidebar.PendingRoot, rootB) {
		t.Fatalf("expected PendingRoot to stay rootB=%q, got %q", rootB, w.Sidebar.PendingRoot)
	}

	prevCacheGen := w.Sidebar.CacheGen
	w.Sidebar.InvalidateCaches()
	if w.Sidebar.CacheGen <= prevCacheGen {
		t.Fatalf("expected InvalidateCaches to bump CacheGen from %d, got %d", prevCacheGen, w.Sidebar.CacheGen)
	}
}
