package sidebar

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func setupSidebarInlineTest(t *testing.T) (*State, string, string, string, *[]string, *[]string, *ui.Tester) {
	t.Helper()

	tmpDir := t.TempDir()
	readmePath := filepath.Join(tmpDir, "README.md")
	planPath := filepath.Join(tmpDir, "backend_replication_plan.md")
	if err := os.WriteFile(readmePath, []byte("# README\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	if err := os.WriteFile(planPath, []byte("# Plan\n"), 0o644); err != nil {
		t.Fatalf("write backend_replication_plan.md: %v", err)
	}

	st := New()
	if err := st.LoadFolder(tmpDir); err != nil {
		t.Fatalf("LoadFolder: %v", err)
	}

	var renamedCalls []string
	var createdFiles []string
	props := Props{
		ActiveTab:      config.SidebarFiles,
		WorkspaceRoots: []string{tmpDir},
		FileViewMode:   config.FileViewDocs,
		OnRenamePath: func(oldPath, newName string) {
			renamedCalls = append(renamedCalls, oldPath+"->"+newName)
		},
		OnCreateFile: func(dir, name string) {
			createdFiles = append(createdFiles, dir+"->"+name)
		},
	}

	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, props)
	}, 320, 520)
	tester.Frame()

	return st, tmpDir, readmePath, planPath, &renamedCalls, &createdFiles, tester
}

func TestInlineRenameCancelOnOutsideClick(t *testing.T) {
	st, _, _, planPath, renamedCalls, _, tester := setupSidebarInlineTest(t)

	planRect, ok := tester.Find("backend_replication_plan.md")
	if !ok {
		t.Fatalf("expected backend_replication_plan.md in sidebar, got texts=%v", tester.Texts())
	}

	// 1. BeginRename activates inline rename row.
	st.BeginRename(planPath)
	tester.Frame()
	if st.InlineMode != InlineRename {
		t.Fatalf("expected InlineMode=InlineRename, got %v", st.InlineMode)
	}

	// 2. Clicking inside the inline input row keeps rename active.
	tester.ClickAt(planRect.X+40, planRect.Y+planRect.H*0.5)
	tester.Frame()
	if st.InlineMode != InlineRename {
		t.Fatalf("expected clicking inside inline row to keep InlineRename active, got %v", st.InlineMode)
	}

	// 3. Clicking blank area outside the inline row cancels rename without committing.
	tester.ClickAt(160, 480)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected clicking blank area outside inline row to cancel rename, got %v", st.InlineMode)
	}
	if len(*renamedCalls) != 0 {
		t.Fatalf("expected no OnRenamePath call on outside click, got %v", *renamedCalls)
	}
	if !tester.HasText("backend_replication_plan.md") {
		t.Fatalf("expected original file name restored in tree, got texts=%v", tester.Texts())
	}
}

func TestInlineNewFileCancelOnOutsideClick(t *testing.T) {
	st, tmpDir, _, _, _, createdFiles, tester := setupSidebarInlineTest(t)

	st.BeginNewFile(tmpDir)
	tester.Frame()
	if st.InlineMode != InlineNewFile {
		t.Fatalf("expected InlineMode=InlineNewFile, got %v", st.InlineMode)
	}

	// Clicking blank area outside the inline creation row cancels without creating a file.
	tester.ClickAt(160, 480)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected clicking blank area to cancel InlineNewFile, got %v", st.InlineMode)
	}
	if len(*createdFiles) != 0 {
		t.Fatalf("expected no OnCreateFile call on outside click, got %v", *createdFiles)
	}
}

func TestInlineRenameCancelButtonEscAndSubmit(t *testing.T) {
	st, _, _, planPath, renamedCalls, _, tester := setupSidebarInlineTest(t)

	// 1. Clicking the cancel (×) button cancels rename.
	st.BeginRename(planPath)
	tester.Frame()
	info, ok := tester.Access("取消 (Esc)")
	if !ok {
		info, ok = tester.Access("Cancel (Esc)")
	}
	if !ok {
		t.Fatalf("expected inline cancel button in accessibility tree")
	}
	tester.ClickAt(info.Bounds.X+info.Bounds.W*0.5, info.Bounds.Y+info.Bounds.H*0.5)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected clicking cancel button to cancel rename, got %v", st.InlineMode)
	}
	if len(*renamedCalls) != 0 {
		t.Fatalf("expected no OnRenamePath call on cancel button click, got %v", *renamedCalls)
	}

	// 2. Pressing Esc cancels rename.
	st.BeginRename(planPath)
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected pressing Escape to cancel rename, got %v", st.InlineMode)
	}
	if len(*renamedCalls) != 0 {
		t.Fatalf("expected no OnRenamePath call on Escape, got %v", *renamedCalls)
	}

	// 3. Pressing Enter commits rename with edited draft.
	st.BeginRename(planPath)
	st.InlineDraft = "renamed_plan.md"
	tester.Frame()
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if st.InlineMode != InlineNone {
		t.Fatalf("expected InlineMode=InlineNone after Enter commit, got %v", st.InlineMode)
	}
	want := planPath + "->renamed_plan.md"
	if len(*renamedCalls) != 1 || (*renamedCalls)[0] != want {
		t.Fatalf("expected OnRenamePath %q, got %v", want, *renamedCalls)
	}
}

func TestSidebarTabAndFileViewTransitions(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "README.md"), []byte("# Title\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := New()
	if err := st.LoadFolder(tmpDir); err != nil {
		t.Fatal(err)
	}

	activeTab := config.SidebarOutline
	viewMode := config.FileViewDocs

	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, Props{
			ActiveTab:      activeTab,
			WorkspaceRoots: []string{tmpDir},
			FileViewMode:   viewMode,
			OutlineOn:      true,
			OnChangeTab: func(tab config.SidebarTab) {
				activeTab = tab
			},
			OnChangeFileViewMode: func(m config.FileViewMode) {
				viewMode = m
			},
		})
	}, 320, 560)
	tester.Frame()

	// Outline -> Files
	if err := tester.Click("文件"); err != nil {
		t.Fatalf("click 文件 tab failed: %v", err)
	}
	tester.Frame()
	if activeTab != config.SidebarFiles || st.tabDir != 1 {
		t.Fatalf("expected Outline->Files with tabDir=1, got tab=%v dir=%v", activeTab, st.tabDir)
	}
	if !tester.HasText("README.md") {
		t.Fatalf("expected file tree rendered after switching to Files")
	}

	// Search tab must be removed from left sidebar
	if _, ok := tester.AccessByRole(ui.RoleTab, "搜索"); ok {
		t.Fatalf("expected 搜索 tab removed from left sidebar")
	}

	// Files -> Outline (reverse direction)
	if err := tester.Click("大纲"); err != nil {
		t.Fatalf("click 大纲 tab failed: %v", err)
	}
	tester.Frame()
	if activeTab != config.SidebarOutline || st.tabDir != -1 {
		t.Fatalf("expected Files->Outline with tabDir=-1, got tab=%v dir=%v", activeTab, st.tabDir)
	}
}

func TestSidebarActiveTabLabelVisibleOverPill(t *testing.T) {
	st := New()
	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, Props{
			ActiveTab: config.SidebarOutline,
			OutlineOn: true,
		})
	}, 320, 400)
	tester.Frame()

	rect, ok := tester.Find("大纲")
	if !ok || rect.W <= 0 || rect.H <= 0 {
		t.Fatalf("expected 大纲 label bounds, ok=%v rect=%+v", ok, rect)
	}

	img := tester.Image()
	bg := img.RGBAAt(int(rect.X)-1, int(rect.Y))
	darkInkPixels := 0
	for y := int(rect.Y); y < int(rect.Y+rect.H); y++ {
		for x := int(rect.X); x < int(rect.X+rect.W); x++ {
			px := img.RGBAAt(x, y)
			// Count pixels noticeably darker than the white pill background (text glyphs).
			if px != bg && int(px.R)+int(px.G)+int(px.B) < int(bg.R)+int(bg.G)+int(bg.B)-60 {
				darkInkPixels++
			}
		}
	}
	if darkInkPixels < 8 {
		t.Fatalf("expected visible 大纲 text glyphs over active pill background, got only %d dark pixels (bg=%v)", darkInkPixels, bg)
	}
}

func TestBoardUITreeViewAndMinimalHeader(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	libDir := filepath.Join(t.TempDir(), "mdMygo Library")
	subDir := filepath.Join(libDir, "论文复现")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rootDoc := filepath.Join(libDir, "notes.md")
	childDoc := filepath.Join(subDir, "paper.md")
	if err := os.WriteFile(rootDoc, []byte("# Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(childDoc, []byte("# Paper\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := New()
	if err := st.LoadFolder(libDir); err != nil {
		t.Fatal(err)
	}
	st.TreeOutline.Open.Add(subDir)
	entries, listErr := workspace.ListDir(subDir)
	st.ApplyDirEntries(subDir, entries, listErr)

	activeTab := config.SidebarFiles
	const sbW = float32(280)
	glass := false
	draft := "a"
	needFocus := true
	roots := []string{libDir}
	openedWorkspaces := false
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Box(c).FillWidth().Height(480).Children(func() {
				st.View(c, Props{
					ActiveTab:      activeTab,
					WorkspaceName:  "mdMygo Library",
					WorkspaceRoots: roots,
					GlassMode:      glass,
					OnChangeTab: func(tab config.SidebarTab) {
						activeTab = tab
					},
					OnOpenFolder: func() {},
					OnOpenWorkspaces: func() {
						openedWorkspaces = true
					},
					OnAddProjectFolder: func() {},
					OnImportFiles:      func(string) {},
					OnRefreshDir:       func() {},
				})
			})
			in := ui.TextInput(c.Key("focus-sentinel"), &draft).FillWidth().Height(32)
			if needFocus {
				in.Focus()
				needFocus = false
			}
		})
	}, int(sbW), 560)
	tester.Frame()

	// Compact Claude-Code top tabs: small height & width, not full-width.
	outlineTab, okO := tester.AccessByRole(ui.RoleTab, "大纲")
	filesTab, okF := tester.AccessByRole(ui.RoleTab, "文件")
	if !okO || !okF {
		t.Fatalf("expected compact 大纲 and 文件 RoleTabs")
	}
	if outlineTab.Bounds.H < 24 || outlineTab.Bounds.H > 32 || outlineTab.Bounds.W < 40 || outlineTab.Bounds.W >= 80 {
		t.Fatalf("expected enlarged compact 大纲 tab bounds (24<=H<=32, 40<=W<80), got %+v", outlineTab.Bounds)
	}
	if filesTab.Bounds.H < 24 || filesTab.Bounds.H > 32 || filesTab.Bounds.W < 40 || filesTab.Bounds.W >= 80 {
		t.Fatalf("expected enlarged compact 文件 tab bounds (24<=H<=32, 40<=W<80), got %+v", filesTab.Bounds)
	}

	// Clean Quiet parent header at rest: shows parent folder name, no Reading Shelf or permanent 5-icon toolbar.
	if tester.HasText("阅读架") {
		t.Fatalf("expected 阅读架 removed, got texts=%v", tester.Texts())
	}
	if !tester.HasText("mdMygo Library") {
		t.Fatalf("expected parent folder name 'mdMygo Library' in Quiet header, got texts=%v", tester.Texts())
	}
	for _, hidden := range []string{"新建 Markdown 文件", "新建文件夹", "导入文件到文档库", "刷新文档库", "折叠全部文件夹", "更多操作", "新建"} {
		if _, ok := tester.Access(hidden); ok {
			t.Fatalf("expected %q hidden at rest (Quiet hover-only controls), got access", hidden)
		}
	}

	libInfo, okLib := tester.Access("文档库")
	if !okLib || libInfo.Bounds.H <= 0 || libInfo.Bounds.X+libInfo.Bounds.W > sbW {
		t.Fatalf("expected accessible parent folder button 文档库 within sidebar width, ok=%v info=%+v", okLib, libInfo)
	}

	// Hovering parent folder header reveals ONLY 2 circular buttons: 更多操作 (...) and 新建 (+).
	tester.Move(libInfo.Bounds.X+20, libInfo.Bounds.Y+libInfo.Bounds.H*0.5)
	tester.Frame()
	moreInfo, okM := tester.Access("更多操作")
	newInfo, okN := tester.Access("新建")
	if !okM || !okN || moreInfo.Bounds.H <= 0 || newInfo.Bounds.H <= 0 {
		t.Fatalf("expected 更多操作 and 新建 revealed on hover, more=%v/%+v new=%v/%+v", okM, moreInfo, okN, newInfo)
	}
	if math.Abs(float64((moreInfo.Bounds.Y+moreInfo.Bounds.H*0.5)-(newInfo.Bounds.Y+newInfo.Bounds.H*0.5))) > 3 {
		t.Fatalf("expected hover buttons aligned on header row, more=%+v new=%+v", moreInfo.Bounds, newInfo.Bounds)
	}

	// Clicking 新建 opens BoardUI Dropdown with New + Import sections.
	tester.ClickAt(newInfo.Bounds.X+newInfo.Bounds.W*0.5, newInfo.Bounds.Y+newInfo.Bounds.H*0.5)
	tester.Frame()
	for _, label := range []string{"Markdown 文档", "文件夹", "导入文件…"} {
		if !tester.HasText(label) {
			t.Fatalf("expected BoardUI new/import dropdown item %q, texts=%v", label, tester.Texts())
		}
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	// Clicking parent folder name opens parent-folder switcher BoardUI Dropdown.
	tester.ClickAt(libInfo.Bounds.X+20, libInfo.Bounds.Y+libInfo.Bounds.H*0.5)
	tester.Frame()
	if !tester.HasText("设置 / 切换父文件夹…") {
		t.Fatalf("expected parent folder switcher dropdown item, texts=%v", tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	// BoardUI indentation: nested child row text is indented right of root folder, and root leaf aligns with root folder.
	parentR, okP := tester.Find("论文复现")
	childR, okC := tester.Find("paper.md")
	rootR, okR := tester.Find("notes.md")
	if !okP || !okC || !okR {
		t.Fatalf("expected 论文复现, paper.md, notes.md visible, texts=%v", tester.Texts())
	}
	if childR.X <= parentR.X {
		t.Fatalf("expected child paper.md indented right of 论文复现, parent=%+v child=%+v", parentR, childR)
	}
	if math.Abs(float64(rootR.X-parentR.X)) > 2 {
		t.Fatalf("expected root file aligned with root folder text (single 18px icon slot), root=%+v folder=%+v", rootR, parentR)
	}

	// Hovering a subfolder reveals its own 更多操作 and 新建 buttons.
	tester.Move(parentR.X+20, parentR.Y+parentR.H*0.5)
	tester.Frame()
	if _, ok := tester.Access("新建"); !ok {
		t.Fatalf("expected subfolder hover 新建 button revealed")
	}

	// Glass mode renders cleanly with no out-of-bounds controls.
	glass = true
	tester.Frame()
	if !tester.HasText("paper.md") {
		t.Fatalf("expected paper.md rendered in GlassMode")
	}

	// Clicking compact tab uses KeepFocus and lets typing continue without re-focusing.
	tester.ClickAt(outlineTab.Bounds.X+outlineTab.Bounds.W*0.5, outlineTab.Bounds.Y+outlineTab.Bounds.H*0.5)
	tester.Frame()
	if activeTab != config.SidebarOutline {
		t.Fatalf("expected clicking compact 大纲 tab to switch activeTab, got %v", activeTab)
	}
	tester.Type("b")
	tester.Frame()
	if draft != "ab" {
		t.Fatalf("expected KeepFocus typing to append 'b' into sentinel input, got %q", draft)
	}

	// Empty state still offers switching to saved libraries/workspaces.
	st = New()
	activeTab = config.SidebarFiles
	roots = nil
	tester.Frame()
	tester.Advance(300 * time.Millisecond)
	tester.Frame()
	if err := tester.Click("切换 / 管理文档库…"); err != nil {
		t.Fatalf("expected empty-state workspace switcher button: %v (texts=%v)", err, tester.Texts())
	}
	if !openedWorkspaces {
		t.Fatalf("expected OnOpenWorkspaces called from empty state")
	}
}

func TestProjectsToggleAllCollapseExpandAndPersistence(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	p1 := filepath.Join(t.TempDir(), "alpha")
	p2 := filepath.Join(t.TempDir(), "beta")
	_ = os.MkdirAll(p1, 0o755)
	_ = os.MkdirAll(p2, 0o755)

	st := New()
	var persisted []string
	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, Props{
			ActiveTab:      config.SidebarFiles,
			WorkspaceRoots: []string{p1, p2},
			FileViewMode:   config.FileViewDocs,
			OnCollapsedProjectsChange: func(collapsed []string) {
				persisted = append([]string(nil), collapsed...)
			},
		})
	}, 280, 480)
	tester.Frame()

	// 1. 悬停工作区标题行露出「更多操作」，点击打开 BoardUI Dropdown 后点击「全部折叠项目」
	wsInfo, okWs := tester.Access("工作区")
	if !okWs {
		t.Fatalf("expected 工作区 switcher in multi-project mode, texts=%v", tester.Texts())
	}
	tester.Move(wsInfo.Bounds.X+20, wsInfo.Bounds.Y+wsInfo.Bounds.H*0.5)
	tester.Frame()
	if err := tester.Click("更多操作"); err != nil {
		t.Fatalf("click 更多操作 failed: %v", err)
	}
	tester.Frame()
	if err := tester.Click("全部折叠项目"); err != nil {
		t.Fatalf("click 全部折叠项目 failed: %v", err)
	}
	tester.Frame()
	if !st.AllProjectsCollapsed([]string{p1, p2}) {
		t.Fatalf("expected all projects collapsed after toggle click")
	}
	if len(persisted) != 2 {
		t.Fatalf("expected 2 collapsed project paths persisted, got %+v", persisted)
	}

	// 2. 再次打开「更多操作」下拉菜单，应切换为「全部展开项目」，点击一键展开全部项目
	tester.Move(wsInfo.Bounds.X+20, wsInfo.Bounds.Y+wsInfo.Bounds.H*0.5)
	tester.Frame()
	if err := tester.Click("更多操作"); err != nil {
		t.Fatalf("click 更多操作 (2) failed: %v", err)
	}
	tester.Frame()
	if err := tester.Click("全部展开项目"); err != nil {
		t.Fatalf("click 全部展开项目 failed: %v", err)
	}
	tester.Frame()
	if st.AllProjectsCollapsed([]string{p1, p2}) {
		t.Fatalf("expected all projects expanded after second toggle click")
	}
	if len(persisted) != 0 {
		t.Fatalf("expected empty persisted collapsed list after expand all, got %+v", persisted)
	}

	// 3. 模拟重启恢复：使用 SetCollapsedProjects 恢复上次折叠状态
	st2 := New()
	st2.SetCollapsedProjects([]string{p1})
	if !st2.CollapsedProjects[normRootKey(p1)] || st2.CollapsedProjects[normRootKey(p2)] {
		t.Fatalf("expected SetCollapsedProjects to restore only p1 collapsed, got %+v", st2.CollapsedProjects)
	}
}

func TestSidebarIconFirstBenchoBars(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "README.md"), []byte("# Title\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := New()
	if err := st.LoadFolder(tmpDir); err != nil {
		t.Fatal(err)
	}

	activeTab := config.SidebarOutline
	viewMode := config.FileViewDocs
	isPDF := false
	refreshed := false
	imported := false

	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, Props{
			ActiveTab:      activeTab,
			WorkspaceRoots: []string{tmpDir},
			FileViewMode:   viewMode,
			OutlineOn:      true,
			IsPDF:          isPDF,
			PDFPageCount:   2,
			PDFCurrentPage: 0,
			PDFThumbs: []PDFThumbInfo{
				{PageIndex: 0, PageNum: 1},
				{PageIndex: 1, PageNum: 2, IsNotePage: true, AnnCount: 3},
			},
			OnChangeTab: func(tab config.SidebarTab) {
				activeTab = tab
			},
			OnChangeFileViewMode: func(m config.FileViewMode) {
				viewMode = m
			},
			OnRefreshDir: func() {
				refreshed = true
			},
			OnImportFiles: func(string) {
				imported = true
			},
		})
	}, 280, 560)
	tester.Frame()

	// 1. Primary tabs expose only Outline and Files RoleTabs with tooltips, and Outline has no filter box.
	for _, label := range []string{"大纲", "文件"} {
		info, ok := tester.AccessByRole(ui.RoleTab, label)
		if !ok || info.Description == "" {
			t.Fatalf("expected RoleTab %q with tooltip description, ok=%v info=%+v", label, ok, info)
		}
	}
	if _, ok := tester.AccessByRole(ui.RoleTab, "搜索"); ok {
		t.Fatalf("expected 搜索 RoleTab removed from sidebar")
	}
	if tester.HasText("筛选…") {
		t.Fatalf("expected Outline filter box removed, got texts=%v", tester.Texts())
	}

	// 2. PDF outline sub-tabs are RoleTabs with tooltips and switch between TOC and Thumbnails.
	isPDF = true
	tester.Frame()
	for _, label := range []string{"目录大纲", "页面缩略图"} {
		info, ok := tester.AccessByRole(ui.RoleTab, label)
		if !ok || info.Description == "" {
			t.Fatalf("expected PDF sub-tab %q with RoleTab and tooltip, ok=%v info=%+v", label, ok, info)
		}
	}
	if !tester.HasText("无书签目录") || tester.HasText("无内嵌书签目录") {
		t.Fatalf("expected concise empty bookmarks status, got texts=%v", tester.Texts())
	}
	if err := tester.Click("页面缩略图"); err != nil {
		t.Fatalf("click 页面缩略图 failed: %v", err)
	}
	tester.Frame()
	if st.pdfOutlineSub != "thumbs" {
		t.Fatalf("expected pdfOutlineSub='thumbs', got %q", st.pdfOutlineSub)
	}
	if !tester.HasText("p.1") || !tester.HasText("p.2") || tester.HasText("第 1 页") || tester.HasText("手写笔记页") {
		t.Fatalf("expected compact p.N thumbnail footers and icon-only note page, got texts=%v", tester.Texts())
	}

	// 3. Files tab is unified (no filter box and no 3-way view mode tabs) while showing tree and header Refresh.
	isPDF = false
	if err := tester.Click("文件"); err != nil {
		t.Fatalf("click 文件 failed: %v", err)
	}
	tester.Frame()
	if tester.HasText("筛选…") {
		t.Fatalf("expected Files filter box removed, got texts=%v", tester.Texts())
	}
	for _, removed := range []string{"全部", "文档", "README"} {
		if _, ok := tester.AccessByRole(ui.RoleTab, removed); ok {
			t.Fatalf("expected 3-way file view tab %q removed, got texts=%v", removed, tester.Texts())
		}
	}
	if !tester.HasText("README.md") {
		t.Fatalf("expected unified file tree to render README.md")
	}
	if tester.HasText("项目") || tester.HasText("阅读架") {
		t.Fatalf("expected no 项目/阅读架 labels in sidebar, got texts=%v", tester.Texts())
	}
	libInfo, ok := tester.Access("文档库")
	if !ok || libInfo.Bounds.H <= 0 {
		t.Fatalf("expected accessible 文档库 parent folder button, ok=%v info=%+v", ok, libInfo)
	}
	tester.Move(libInfo.Bounds.X+20, libInfo.Bounds.Y+libInfo.Bounds.H*0.5)
	tester.Frame()
	if err := tester.Click("新建"); err != nil {
		t.Fatalf("expected hover 新建 button: %v", err)
	}
	tester.Frame()
	if err := tester.Click("导入文件…"); err != nil {
		t.Fatalf("expected 导入文件… inside BoardUI New dropdown: %v", err)
	}
	tester.Frame()
	if !imported {
		t.Fatalf("expected OnImportFiles invoked after clicking 导入文件…")
	}
	tester.Move(libInfo.Bounds.X+20, libInfo.Bounds.Y+libInfo.Bounds.H*0.5)
	tester.Frame()
	if err := tester.Click("更多操作"); err != nil {
		t.Fatalf("expected hover 更多操作 button: %v", err)
	}
	tester.Frame()
	if err := tester.Click("刷新文档库"); err != nil {
		t.Fatalf("expected 刷新文档库 inside BoardUI More dropdown: %v", err)
	}
	tester.Frame()
	if !refreshed {
		t.Fatalf("expected OnRefreshDir invoked after clicking 刷新文档库")
	}
	_ = viewMode
}

func TestLibraryDragDropIntoAndOutOfFolder(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	libRoot := t.TempDir()
	subDir := filepath.Join(libRoot, "论文复现")
	nestedDir := filepath.Join(subDir, "子目录")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rootDoc := filepath.Join(libRoot, "新模型.md")
	insideDoc := filepath.Join(subDir, "MEDi-SOL.md")
	if err := os.WriteFile(rootDoc, []byte("# 新模型\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(insideDoc, []byte("# MEDi-SOL\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. 路径合法性保护
	if !canDropPathInto(rootDoc, subDir) {
		t.Fatalf("expected rootDoc -> subDir drop allowed")
	}
	if canDropPathInto(insideDoc, subDir) {
		t.Fatalf("expected insideDoc -> own parent subDir drop rejected")
	}
	if !canDropPathInto(insideDoc, libRoot) {
		t.Fatalf("expected insideDoc -> libRoot drag-out allowed")
	}
	if canDropPathInto(subDir, subDir) || canDropPathInto(subDir, nestedDir) {
		t.Fatalf("expected folder self/descendant drop rejected")
	}

	st := New()
	if err := st.LoadFolder(libRoot); err != nil {
		t.Fatal(err)
	}
	var moved [][2]string
	props := Props{
		ActiveTab:      config.SidebarFiles,
		OutlineOn:      true,
		UIFontSize:     12,
		WorkspaceRoots: []string{libRoot},
		OnLoadProjectDir: func(root, dir string, allMode bool) {
			entries, _ := os.ReadDir(dir)
			_ = entries
		},
		OnLoadDir: func(dir string) {
			idx, _ := os.ReadDir(dir)
			_ = idx
		},
		OnMovePath: func(src, dstDir string) {
			moved = append(moved, [2]string{src, dstDir})
		},
	}

	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, props)
	}, 260, 620)
	tester.Frame()

	// 拖拽根文件 新模型.md 到 论文复现 文件夹
	srcR, okS := tester.Find("新模型.md")
	dirR, okD := tester.Find("论文复现")
	if !okS || !okD {
		t.Fatalf("expected root doc and folder visible, texts=%v", tester.Texts())
	}
	sx, sy := srcR.X+srcR.W*0.5, srcR.Y+srcR.H*0.5
	dx, dy := dirR.X+dirR.W*0.5, dirR.Y+dirR.H*0.5
	tester.Press(sx, sy)
	tester.Frame()
	tester.Move(sx, sy+12)
	tester.Frame()
	tester.Move(dx, dy)
	tester.Frame()
	tester.Release(dx, dy)
	tester.Frame()

	if len(moved) != 1 || moved[0][0] != rootDoc || moved[0][1] != subDir {
		t.Fatalf("expected drag drop into folder to call OnMovePath(%q, %q), got %+v", rootDoc, subDir, moved)
	}

	// 展开文件夹并实际同步磁盘索引，再拖出文件到 icon-only 文档库 按钮（根目录目标）
	st.TreeOutline.Open.Add(subDir)
	entries, listErr := workspace.ListDir(subDir)
	st.ApplyDirEntries(subDir, entries, listErr)
	tester.Frame()
	tester.Advance(250 * time.Millisecond)
	tester.Frame()
	inR, okIn := tester.Find("MEDi-SOL.md")
	hdrInfo, okH := tester.Access("文档库")
	if !okIn || !okH {
		t.Fatalf("expected expanded child MEDi-SOL.md and 文档库 icon switcher, okIn=%v okH=%v texts=%v", okIn, okH, tester.Texts())
	}
	hdrR := hdrInfo.Bounds
	// 先拖到同文件夹内的文件夹行或子目录体测试（应拖回 libRoot）
	ix, iy := inR.X+inR.W*0.5, inR.Y+inR.H*0.5
	hx, hy := hdrR.X+hdrR.W*0.5, hdrR.Y+hdrR.H*0.5
	tester.Press(ix, iy)
	tester.Frame()
	tester.Move(ix, iy-12)
	tester.Frame()
	tester.Move(hx, hy)
	tester.Frame()
	tester.Release(hx, hy)
	tester.Frame()

	if len(moved) != 2 || moved[1][0] != insideDoc || moved[1][1] != libRoot {
		t.Fatalf("expected drag out to library header to call OnMovePath(%q, %q), got %+v", insideDoc, libRoot, moved)
	}
}

func TestSidebarHeaderSettingsButtonAndBadges(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	st := New()
	const sbW = float32(244)
	badgeKind := ""
	tip := ""
	settingsOpen := false
	clicks := 0
	draft := "a"
	needFocus := true

	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Box(c).Width(sbW).Height(400).Children(func() {
				st.View(c, Props{
					ActiveTab:         config.SidebarOutline,
					SettingsOpen:      settingsOpen,
					SettingsBadgeKind: badgeKind,
					SettingsTooltip:   tip,
					OnOpenSettings: func() {
						clicks++
					},
				})
			})
			in := ui.TextInput(c.Key("sb-set-focus-sentinel"), &draft).FillWidth().Height(32)
			if needFocus {
				in.Focus()
				needFocus = false
			}
		})
	}, int(sbW), 460)
	tester.Frame()

	btn, ok := tester.AccessByRole(ui.RoleButton, "设置 (Ctrl+,)")
	if !ok {
		t.Fatalf("expected sidebar header settings button, texts=%v", tester.Texts())
	}
	if btn.Bounds.H < 30 || btn.Bounds.W < 30 || btn.Bounds.X+btn.Bounds.W > sbW {
		t.Fatalf("settings button out of expected bounds (>=30px, <=sbW): %+v (sbW=%v)", btn.Bounds, sbW)
	}
	tester.ClickAt(btn.Bounds.X+btn.Bounds.W*0.5, btn.Bounds.Y+btn.Bounds.H*0.5)
	tester.Frame()
	if clicks != 1 {
		t.Fatalf("expected OnOpenSettings click count=1, got %d", clicks)
	}
	tester.Type("b")
	tester.Frame()
	if draft != "ab" {
		t.Fatalf("expected KeepFocus on sb-settings-btn to preserve input typing, got draft=%q", draft)
	}

	badgeKind = "accent"
	tip = "设置 (Ctrl+,) · 发现新版 v2.0.5"
	tester.Frame()
	accentBtn, ok := tester.AccessByRole(ui.RoleButton, tip)
	if !ok || accentBtn.Bounds.H <= 0 {
		t.Fatalf("expected settings button with accent update tooltip, ok=%v bounds=%+v", ok, accentBtn.Bounds)
	}

	badgeKind = "danger"
	tip = "设置 (Ctrl+,) · 1 个模块降级"
	settingsOpen = true
	tester.Frame()
	dangerBtn, ok := tester.AccessByRole(ui.RoleButton, tip)
	if !ok || dangerBtn.Bounds.H <= 0 {
		t.Fatalf("expected settings button with danger health tooltip, ok=%v bounds=%+v", ok, dangerBtn.Bounds)
	}
}

func TestSidebarMissingRootShowsRecoveryCardInsteadOfLoading(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	missingDir := filepath.Join(t.TempDir(), "missing-lib")
	validDir := filepath.Join(t.TempDir(), "valid-proj")
	if err := os.MkdirAll(validDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(validDir, "hello.md"), []byte("# Hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := New()
	st.SetProjectRoots([]string{missingDir})
	st.MarkRootLoading(missingDir)
	st.ApplyIndex(nil, os.ErrNotExist)
	if st.FailedRoots[normRootKey(missingDir)] == "" {
		t.Fatalf("expected ApplyIndex to record FailedRoots for %q, got %+v", missingDir, st.FailedRoots)
	}

	roots := []string{missingDir}
	glass := false
	draft := "a"
	needFocus := true
	switched, inited, retried := 0, 0, 0
	removedRoot := ""
	const sbW = float32(280)
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Box(c).FillWidth().Height(480).Children(func() {
				st.View(c, Props{
					ActiveTab:             config.SidebarFiles,
					WorkspaceName:         "我的项目",
					WorkspaceRoots:        roots,
					GlassMode:             glass,
					OnOpenFolder:          func() { switched++ },
					OnInitDefaultLibrary:  func() { inited++ },
					OnRefreshDir:          func() { retried++ },
					OnRemoveProjectFolder: func(root string) { removedRoot = root },
				})
			})
			in := ui.TextInput(c.Key("err-focus-sentinel"), &draft).FillWidth().Height(32)
			if needFocus {
				in.Focus()
				needFocus = false
			}
		})
	}, int(sbW), 560)

	for _, g := range []bool{false, true} {
		glass = g
		tester.Frame()
		if tester.HasText("正在加载目录…") {
			t.Fatalf("glass=%v: must not show stuck loading text on failed root, texts=%v", g, tester.Texts())
		}
		if !tester.HasText("目录不存在或已移动") {
			t.Fatalf("glass=%v: expected missing folder recovery title, texts=%v", g, tester.Texts())
		}
		if tester.HasText("读取失败：") {
			t.Fatalf("glass=%v: expected top 读取失败 banner suppressed when inline card is shown, texts=%v", g, tester.Texts())
		}
		for _, label := range []string{"切换文件夹…", "初始化默认库", "重试"} {
			info, ok := tester.AccessByRole(ui.RoleButton, label)
			if !ok || info.Bounds.H <= 0 || info.Bounds.X < 0 || info.Bounds.X+info.Bounds.W > sbW {
				t.Fatalf("glass=%v: button %q out of bounds or missing, ok=%v bounds=%+v", g, label, ok, info.Bounds)
			}
		}
	}

	glass = false
	tester.Frame()
	for _, tc := range []struct {
		label string
		check func() bool
	}{
		{"切换文件夹…", func() bool { return switched == 1 }},
		{"初始化默认库", func() bool { return inited == 1 }},
		{"重试", func() bool { return retried == 1 }},
	} {
		info, ok := tester.AccessByRole(ui.RoleButton, tc.label)
		if !ok {
			t.Fatalf("missing button %q", tc.label)
		}
		tester.ClickAt(info.Bounds.X+info.Bounds.W*0.5, info.Bounds.Y+info.Bounds.H*0.5)
		tester.Frame()
		if !tc.check() {
			t.Fatalf("expected button %q callback invoked", tc.label)
		}
	}
	tester.Type("b")
	tester.Frame()
	if draft != "ab" {
		t.Fatalf("expected KeepFocus on error card buttons to preserve typing, got draft=%q", draft)
	}

	// Multi-root mode: valid root renders normally while missing root offers removal.
	roots = []string{validDir, missingDir}
	st.SetProjectRoots(roots)
	if err := st.LoadFolder(validDir); err != nil {
		t.Fatal(err)
	}
	st.ApplyProjectIndex(missingDir, nil, false, os.ErrNotExist)
	tester.Frame()
	if tester.HasText("正在加载目录…") {
		t.Fatalf("multi-root: must not show stuck loading text, texts=%v", tester.Texts())
	}
	if !tester.HasText("hello.md") || !tester.HasText("目录不存在或已移动") {
		t.Fatalf("multi-root: expected valid file and missing recovery card, texts=%v", tester.Texts())
	}
	rmInfo, ok := tester.AccessByRole(ui.RoleButton, "从工作区移除")
	if !ok || rmInfo.Bounds.H <= 0 || rmInfo.Bounds.X+rmInfo.Bounds.W > sbW {
		t.Fatalf("multi-root: expected 从工作区移除 button within bounds, ok=%v bounds=%+v", ok, rmInfo.Bounds)
	}
	tester.ClickAt(rmInfo.Bounds.X+rmInfo.Bounds.W*0.5, rmInfo.Bounds.Y+rmInfo.Bounds.H*0.5)
	tester.Frame()
	if !sameFilePath(removedRoot, missingDir) {
		t.Fatalf("expected removedRoot=%q, got %q", missingDir, removedRoot)
	}

	st.SetProjectRoots([]string{validDir})
	if len(st.FailedRoots) != 0 || st.LastError != "" {
		t.Fatalf("expected FailedRoots and LastError cleared after removing missing root, failed=%+v err=%q", st.FailedRoots, st.LastError)
	}

	// Stale async completion for a removed root must not repopulate FailedRoots or LastError.
	st.MarkProjectLoading(missingDir, false)
	st.ApplyProjectIndex(missingDir, nil, false, os.ErrNotExist)
	if len(st.FailedRoots) != 0 || st.LastError != "" || st.LoadingRoots[normRootKey(missingDir)] {
		t.Fatalf("expected stale ApplyProjectIndex ignored after removal, failed=%+v err=%q loading=%+v", st.FailedRoots, st.LastError, st.LoadingRoots)
	}

	// Refreshing an already-loaded root that is subsequently deleted must clear stale s.Tree and show recovery card.
	roots = []string{validDir}
	st.InvalidateCaches()
	if st.Tree != nil || st.LoadingRoot != "" {
		t.Fatalf("expected InvalidateCaches to clear Tree and LoadingRoot, tree=%v loadingRoot=%q", st.Tree, st.LoadingRoot)
	}
	st.ApplyProjectIndex(validDir, nil, false, os.ErrNotExist)
	tester.Frame()
	if tester.HasText("hello.md") || !tester.HasText("目录不存在或已移动") || tester.HasText("读取失败：") {
		t.Fatalf("expected recovery card instead of stale tree or duplicate banner after refresh failure, texts=%v", tester.Texts())
	}

	// SetPendingRoot must prune stale LoadingRoots/FailedRoots/LastError even when s.Tree is nil.
	st.MarkProjectLoading(validDir, false)
	otherDir := filepath.Join(t.TempDir(), "other-proj")
	st.SetPendingRoot(otherDir)
	if len(st.FailedRoots) != 0 || len(st.LoadingRoots) != 0 || st.LastError != "" {
		t.Fatalf("expected SetPendingRoot to prune stale state when s.Tree is nil, failed=%+v loading=%+v err=%q", st.FailedRoots, st.LoadingRoots, st.LastError)
	}

	// Removing a root via SetProjectRoots drops its cached trees and READMEs so re-adding reloads cleanly.
	roots = []string{validDir}
	st.SetProjectRoots(roots)
	if err := st.LoadFolder(validDir); err != nil {
		t.Fatal(err)
	}
	st.ApplyProjectIndex(validDir, st.Tree, true, nil)
	st.ApplyProjectReadmes(validDir, nil)
	st.SetProjectRoots([]string{otherDir})
	vk := normRootKey(validDir)
	if st.ProjectTrees[vk] != nil || st.ProjectAllTrees[vk] != nil {
		t.Fatalf("expected SetProjectRoots to drop removed root tree caches, docs=%v all=%v", st.ProjectTrees[vk], st.ProjectAllTrees[vk])
	}
	if _, exists := st.ProjectReadmes[vk]; exists {
		t.Fatalf("expected SetProjectRoots to drop removed root README cache, readmes=%+v", st.ProjectReadmes)
	}
	st.SetProjectRoots([]string{validDir})
	needTrees, _ := st.NeedsProjectLoads(config.FileViewDocs)
	if len(needTrees) != 1 || !sameFilePath(needTrees[0], validDir) {
		t.Fatalf("expected re-added root to require reload after removal cleared cache, needTrees=%v", needTrees)
	}

	// Failing to load an active cached root must clear ProjectTrees via ApplyIndex without InvalidateCaches.
	if err := st.LoadFolder(validDir); err != nil {
		t.Fatal(err)
	}
	st.MarkRootLoading(validDir)
	st.ApplyIndex(nil, os.ErrNotExist)
	if st.Tree != nil || st.ProjectTrees[vk] != nil {
		t.Fatalf("expected ApplyIndex error to clear Tree and ProjectTrees, tree=%v cached=%v", st.Tree, st.ProjectTrees[vk])
	}
	tester.Frame()
	if tester.HasText("hello.md") || !tester.HasText("目录不存在或已移动") || tester.HasText("读取失败：") {
		t.Fatalf("expected recovery card after ApplyIndex error without InvalidateCaches, texts=%v", tester.Texts())
	}

	// ApplyProjectIndex errors without InvalidateCaches must clear both ProjectTrees and ProjectAllTrees.
	if err := st.LoadFolder(validDir); err != nil {
		t.Fatal(err)
	}
	st.ApplyProjectIndex(validDir, st.Tree, true, nil)
	st.ApplyProjectIndex(validDir, nil, false, os.ErrNotExist)
	st.ApplyProjectIndex(validDir, nil, true, os.ErrNotExist)
	if st.ProjectTrees[normRootKey(validDir)] != nil || st.ProjectAllTrees[normRootKey(validDir)] != nil {
		t.Fatalf("expected ApplyProjectIndex errors to delete cached docs/all trees, docs=%v all=%v", st.ProjectTrees[normRootKey(validDir)], st.ProjectAllTrees[normRootKey(validDir)])
	}
	tester.Frame()
	if tester.HasText("hello.md") || !tester.HasText("目录不存在或已移动") || tester.HasText("读取失败：") {
		t.Fatalf("expected recovery card after ApplyProjectIndex error without InvalidateCaches, texts=%v", tester.Texts())
	}

	// ApplyProjectReadmes ignores removed roots and SetProjectRoots prunes LoadingReadmes.
	st.MarkProjectReadmesLoading(missingDir)
	st.SetProjectRoots([]string{validDir})
	if st.LoadingReadmes[normRootKey(missingDir)] {
		t.Fatalf("expected SetProjectRoots to prune LoadingReadmes for removed root, loadingReadmes=%+v", st.LoadingReadmes)
	}
	st.ApplyProjectReadmes(missingDir, nil)
	if _, exists := st.ProjectReadmes[normRootKey(missingDir)]; exists {
		t.Fatalf("expected ApplyProjectReadmes to ignore removed root, readmes=%+v", st.ProjectReadmes)
	}

	// InvalidateCaches increments CacheGen.
	prevGen := st.CacheGen
	st.InvalidateCaches()
	if st.CacheGen != prevGen+1 {
		t.Fatalf("expected InvalidateCaches to increment CacheGen from %d to %d, got %d", prevGen, prevGen+1, st.CacheGen)
	}
}
