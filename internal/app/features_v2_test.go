package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/search"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestHotExitDraftBackupAndRestore(t *testing.T) {
	backupDir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, _ := config.LoadStore(cfgPath)

	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = backupDir

	// 模拟用户在未命名文档中输入重要内容但未按 Ctrl+S 即退出/崩溃
	draftText := "# 灵感草稿\n\n这段内容尚未另存为文件。"
	ctrl.Editor.Buffer.Edit(editor.Edit{Start: 0, End: ctrl.Editor.Buffer.Len(), Text: draftText})
	ctrl.syncBufferToHost()
	ctrl.FlushDraftBackupsSync()

	// 模拟下一次重新启动编辑器（全新空控制器）
	mgr2 := docstore.New(WelcomeMarkdown, "Untitled.md")
	ctrl2 := NewWindowController(mgr2, store, safeguard.New())
	ctrl2.BackupDir = backupDir

	restored := ctrl2.RestoreDraftBackups()
	if restored != 1 {
		t.Fatalf("expected 1 restored draft, got %d", restored)
	}
	if ctrl2.Editor.Buffer.String() != draftText {
		t.Fatalf("restored text mismatch: got %q", ctrl2.Editor.Buffer.String())
	}
}

func TestWorkspaceSearchAndWikiLinkFlow(t *testing.T) {
	ws := t.TempDir()
	noteA := filepath.Join(ws, "Alpha.md")
	noteB := filepath.Join(ws, "Beta.md")
	if err := os.WriteFile(noteA, []byte("# Alpha\n\nKeyword: quantum_flux\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noteB, []byte("# Beta\n\nBack to [[Alpha]]\n\n## 目标章节\nDetails here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, _ := config.LoadStore(cfgPath)
	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Sidebar.SetPendingRoot(ws)

	// 1. 测试工作区全局全文搜索（Ctrl+Shift+F）并跳转到命中行
	ctrl.OpenWorkspaceSearch()
	ctrl.SetWorkspaceSearchQuery("quantum_flux")
	if len(ctrl.wsSearchResults) != 1 {
		t.Fatalf("expected 1 workspace search hit, got %d", len(ctrl.wsSearchResults))
	}
	ctrl.jumpToWorkspaceMatch(ctrl.wsSearchResults[0])
	if !strings.EqualFold(filepath.Clean(ctrl.Host.State().Path), filepath.Clean(noteA)) {
		t.Fatalf("expected jump to open Alpha.md, got %q", ctrl.Host.State().Path)
	}

	// 2. 测试反向链接检测（Beta.md 引用了 Alpha.md）
	ctrl.refreshBacklinksIfNeeded(ctrl.currentConfig(), ctrl.activeTab())
	if len(ctrl.backlinks) != 1 || !strings.Contains(ctrl.backlinks[0].RelPath, "Beta.md") {
		t.Fatalf("expected 1 backlink from Beta.md, got %+v", ctrl.backlinks)
	}

	// 3. 测试 [[WikiLink]] 自动补全
	ctrl.Editor.Buffer.Edit(editor.Edit{Start: ctrl.Editor.Buffer.Len(), End: ctrl.Editor.Buffer.Len(), Text: "\n参考 [[Be"})
	ctrl.Editor.Select(ctrl.Editor.Buffer.Len(), ctrl.Editor.Buffer.Len())
	trig, ok := detectActiveWikiLinkQuery(ctrl.activeTab())
	if !ok || trig.query != "Be" {
		t.Fatalf("expected active WikiLink trigger 'Be', got ok=%v trig=%+v", ok, trig)
	}
	cands := ctrl.filterWikiLinkCandidates(trig.query)
	if len(cands) != 1 || cands[0].Name != "Beta" {
		t.Fatalf("expected Beta candidate, got %+v", cands)
	}
	ctrl.executeWikiLinkCompletion(ctrl.activeTab(), trig, cands[0])
	if !strings.Contains(ctrl.Editor.Buffer.String(), "[[Beta]]") {
		t.Fatalf("expected [[Beta]] inserted, got %q", ctrl.Editor.Buffer.String())
	}

	// 4. 测试点击 [[Beta#目标章节]] 跳转打开 Beta.md
	ctrl.OpenMarkdownLink("wikilink:Beta#目标章节")
	if !strings.EqualFold(filepath.Clean(ctrl.Host.State().Path), filepath.Clean(noteB)) {
		t.Fatalf("expected wikilink navigation to open Beta.md, got %q", ctrl.Host.State().Path)
	}
}

func TestWorkspaceSearchGroupedOverlayAndControls(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	interleaved := []search.WorkspaceMatch{
		{RelPath: "a.md", Line: 2},
		{RelPath: "b.md", Line: 5},
		{RelPath: "a.md", Line: 9},
	}
	groups, flat := groupWorkspaceMatches(interleaved)
	if len(groups) != 2 || groups[0].RelPath != "a.md" || len(groups[0].Items) != 2 || groups[1].RelPath != "b.md" {
		t.Fatalf("expected grouped matches by RelPath in first-seen order, got %+v", groups)
	}
	if len(flat) != 3 || flat[1].RelPath != "a.md" || flat[1].Line != 9 {
		t.Fatalf("expected flat order to match grouped visual order, got %+v", flat)
	}

	dupRel := []search.WorkspaceMatch{
		{FilePath: "/work/team-a/docs/README.md", RelPath: "docs/README.md", Line: 1},
		{FilePath: "/work/team-b/docs/README.md", RelPath: "docs/README.md", Line: 2},
	}
	dupGroups, _ := groupWorkspaceMatches(dupRel)
	if len(dupGroups) != 2 || dupGroups[0].RelPath == dupGroups[1].RelPath || len(dupGroups[0].Items) != 1 || len(dupGroups[1].Items) != 1 {
		t.Fatalf("expected distinct FilePaths with identical RelPath to produce 2 disambiguated groups, got %+v", dupGroups)
	}

	ws := t.TempDir()
	noteA := filepath.Join(ws, "Alpha.md")
	noteB := filepath.Join(ws, "Beta.md")
	if err := os.WriteFile(noteA, []byte("# Alpha\n\nAlphaToken one\nAlphaToken two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noteB, []byte("# Beta\n\nalphatoken lower\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Sidebar.SetPendingRoot(ws)

	tester := ui.NewTester(ctrl.View, 1100, 760)
	ctrl.OpenWorkspaceSearch()
	ctrl.SetWorkspaceSearchQuery("AlphaToken")
	tester.Frame()

	if !tester.HasText("Alpha.md") || !tester.HasText("Beta.md") || !tester.HasText("L3") {
		t.Fatalf("expected grouped file headers and L3 badge in workspace search overlay, texts=%v", tester.Texts())
	}

	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if ctrl.wsSearchSelected != 1 {
		t.Fatalf("expected KeyDown to move wsSearchSelected to 1, got %d", ctrl.wsSearchSelected)
	}

	if err := tester.Click("Aa"); err != nil {
		t.Fatalf("click Aa case-sensitivity chip failed: %v", err)
	}
	tester.Frame()
	if !ctrl.wsSearchCase || len(ctrl.wsSearchResults) != 2 || tester.HasText("Beta.md") {
		t.Fatalf("expected Aa toggle to narrow matches to Alpha.md only, case=%v results=%+v", ctrl.wsSearchCase, ctrl.wsSearchResults)
	}

	clearBtn, ok := tester.AccessByRole(ui.RoleButton, "清空搜索")
	if !ok {
		t.Fatalf("expected clear search button in workspace search overlay")
	}
	tester.ClickAt(clearBtn.Bounds.X+clearBtn.Bounds.W/2, clearBtn.Bounds.Y+clearBtn.Bounds.H/2)
	tester.Frame()
	if ctrl.wsSearchQuery != "" || len(ctrl.wsSearchResults) != 0 {
		t.Fatalf("expected clear button to reset workspace search query and results, got query=%q results=%d", ctrl.wsSearchQuery, len(ctrl.wsSearchResults))
	}

	ctrl.updateConfig(func(c *config.Config) { c.GlassEffect = true })
	ctrl.SetWorkspaceSearchQuery("AlphaToken")
	tester.Frame()
	if !tester.HasText("Alpha.md") {
		t.Fatalf("expected workspace search overlay to render cleanly with GlassEffect=true")
	}

	ctrl.wsSearchBusy = true
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !ctrl.WorkspaceSearchOpen {
		t.Fatalf("expected busy workspace search to block stale navigation on Enter")
	}
	ctrl.wsSearchBusy = false
	tester.Frame()

	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ctrl.WorkspaceSearchOpen || !strings.EqualFold(filepath.Clean(ctrl.Host.State().Path), filepath.Clean(noteA)) {
		t.Fatalf("expected KeyEnter to close workspace search and open Alpha.md, open=%v path=%q", ctrl.WorkspaceSearchOpen, ctrl.Host.State().Path)
	}
	if pos := ctrl.Editor.CursorPos(); pos.Line != 3 {
		t.Fatalf("expected KeyDown + KeyEnter to jump to line 4 (index 3) in Alpha.md, got %+v", pos)
	}
}

func TestSlashAndWikiLinkBoardUIInlineMenus(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	prevFast := liquidglass.IsHeadlessFastFill()
	liquidglass.SetHeadlessFastFill(true)
	defer liquidglass.SetHeadlessFastFill(prevFast)

	ws := t.TempDir()
	noteA := filepath.Join(ws, "Alpha.md")
	noteB := filepath.Join(ws, "Beta.md")
	if err := os.WriteFile(noteA, []byte("# Alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noteB, []byte("# Beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Sidebar.SetPendingRoot(ws)

	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 1. "/" menu renders grouped headers, syntax keycaps, and glass mode cleanly
	ctrl.replaceEditorContent("/", "slash_ui.md")
	ctrl.Editor.Select(1, 1)
	tester.Frame()
	for _, want := range []string{"常用", "文本与标题", "列表与引用", "插入组件", "行内格式", "$", "#", "| |"} {
		if !tester.HasText(want) {
			t.Fatalf("expected %q in BoardUI slash menu, texts=%v", want, tester.Texts())
		}
	}

	ctrl.updateConfig(func(c *config.Config) { c.GlassEffect = true })
	tester.Frame()
	if !tester.HasText("常用") || !tester.HasText("Notion 可视化表格") {
		t.Fatalf("expected slash menu to render cleanly in glass mode")
	}
	ctrl.updateConfig(func(c *config.Config) { c.GlassEffect = false })
	tester.Frame()

	// 2. Reordering switches to flat custom mode with Reset button; clicking Reset restores grouped sections
	ctrl.ReorderSlashCommand("table", "inline-math", false)
	tester.Frame()
	if tester.HasText("文本与标题") || !tester.HasText("重置") {
		t.Fatalf("expected custom slash order to switch to flat layout with Reset button, texts=%v", tester.Texts())
	}
	if err := tester.Click("重置"); err != nil {
		t.Fatalf("click slash Reset button failed: %v", err)
	}
	tester.Frame()
	if len(store.Get().SlashCommandOrder) != 0 || !tester.HasText("文本与标题") {
		t.Fatalf("expected Reset to clear SlashCommandOrder and restore grouped headers, order=%v", store.Get().SlashCommandOrder)
	}

	// 3. "[[" WikiLink menu shows header/badges, works in glass mode, and inserts [[Beta]] on Tab
	ctrl.replaceEditorContent("参考 [[Be", "wikilink_ui.md")
	ctrl.Editor.Select(len("参考 [[Be"), len("参考 [[Be"))
	tester.Frame()
	for _, want := range []string{"双向链接", "Beta", "Beta.md", "Tab"} {
		if !tester.HasText(want) {
			t.Fatalf("expected %q in BoardUI wikilink menu, texts=%v", want, tester.Texts())
		}
	}

	ctrl.updateConfig(func(c *config.Config) { c.GlassEffect = true })
	tester.Frame()
	if !tester.HasText("双向链接") || !tester.HasText("Beta") {
		t.Fatalf("expected wikilink menu to render cleanly in glass mode")
	}

	tester.Key(0, ui.KeyTab)
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "[[Beta]]") {
		t.Fatalf("expected Tab in wikilink menu to insert [[Beta]], got %q", ctrl.Editor.Buffer.String())
	}

	ctrl.replaceEditorContent("参考 [[Al", "wikilink_esc.md")
	ctrl.Editor.Select(len("参考 [[Al"), len("参考 [[Al"))
	tester.Frame()
	if !tester.HasText("Alpha") {
		t.Fatalf("expected Alpha candidate before Escape")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if tester.HasText("双向链接") {
		t.Fatalf("expected Escape to dismiss wikilink menu")
	}

	// 4. Visual-order KeyDown + KeyEnter in default grouped mode and backslash trigger
	ctrl.replaceEditorContent("/", "slash_nav.md")
	ctrl.Editor.Select(1, 1)
	tester.Frame()
	tester.Key(0, ui.KeyDown) // paragraph
	tester.Key(0, ui.KeyDown) // h1
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !strings.HasPrefix(ctrl.Editor.Buffer.String(), "# ") {
		t.Fatalf("expected 2x KeyDown + KeyEnter in grouped slash menu to apply Heading 1 (# ), got %q", ctrl.Editor.Buffer.String())
	}

	ctrl.replaceEditorContent("\\", "slash_backslash.md")
	ctrl.Editor.Select(1, 1)
	tester.Frame()
	if !tester.HasText("常用") || !tester.HasText("\\") {
		t.Fatalf("expected backslash trigger to render BoardUI slash menu")
	}

	// 5. Clicking slash or wikilink rows keeps editor focus for immediate typing
	ctrl.replaceEditorContent("/表格", "slash_click_focus.md")
	ctrl.Editor.Select(len("/表格"), len("/表格"))
	tester.Frame()
	if err := tester.Click("Notion 可视化表格"); err != nil {
		t.Fatalf("click filtered slash item failed: %v", err)
	}
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "| 列 1 | 列 2 | 列 3 |") {
		t.Fatalf("expected clicking filtered slash item to insert 3x3 table, got %q", ctrl.Editor.Buffer.String())
	}
	tester.Type("Z")
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "Z") {
		t.Fatalf("expected editor to retain focus after clicking slash row, buffer=%q", ctrl.Editor.Buffer.String())
	}

	ctrl.replaceEditorContent("参考 [[Be", "wikilink_click_focus.md")
	ctrl.Editor.Select(len("参考 [[Be"), len("参考 [[Be"))
	tester.Frame()
	if err := tester.Click("Beta"); err != nil {
		t.Fatalf("click wikilink item failed: %v", err)
	}
	tester.Frame()
	tester.Type(" next")
	tester.Frame()
	if ctrl.Editor.Buffer.String() != "参考 [[Beta]] next" {
		t.Fatalf("expected editor to retain focus after clicking wikilink row, got %q", ctrl.Editor.Buffer.String())
	}

	// 6. QuickFinderOpen suppresses both inline menus
	ctrl.QuickFinderOpen = true
	ctrl.replaceEditorContent("/", "slash_suppressed.md")
	ctrl.Editor.Select(1, 1)
	tester.Frame()
	if tester.HasText("插入组件 · 拖动调序") || tester.HasText("文本与标题") {
		t.Fatalf("expected QuickFinderOpen to suppress slash inline menu")
	}
	ctrl.replaceEditorContent("[[Be", "wikilink_suppressed.md")
	ctrl.Editor.Select(len("[[Be"), len("[[Be"))
	tester.Frame()
	if tester.HasText("双向链接") {
		t.Fatalf("expected QuickFinderOpen to suppress wikilink inline menu")
	}
	ctrl.QuickFinderOpen = false
}
