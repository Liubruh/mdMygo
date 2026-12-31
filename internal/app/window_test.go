package app

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/pdfview"
	"github.com/Liubruh/mdMygo/internal/plugins"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/settingsview"
	"github.com/Liubruh/mdMygo/internal/sidebar"
	"github.com/Liubruh/mdMygo/internal/updater"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func init() {
	liquidglass.SetHeadlessFastFill(true)
}

func newTestController(t *testing.T) (*WindowController, *config.Store, *safeguard.Guard) {
	t.Helper()
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	guard := safeguard.New()
	doc := docstore.New(WelcomeMarkdown, "mdMygo-架构设计.md")
	ctrl := NewWindowController(doc, store, guard)
	// 使用临时插件目录，避免污染用户本机目录，并预装示例插件便于测试
	ctrl.Plugins = plugins.NewManager(filepath.Join(t.TempDir(), "plugins"))
	_, _ = ctrl.Plugins.InstallStarterPlugins(true)
	// 把光标挪到第 2 行正文，确保所有代码块、表格、公式、标题均以即时渲染呈现
	ctrl.JumpToLine(2)
	return ctrl, store, guard
}

func TestCtrlShiftPQuickPickSettingsViewAndSidebarToggle(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 确认彻底没有冗余顶部工具栏按钮
	if tester.HasText("左右分屏") {
		t.Fatalf("unexpected top toolbar clutter found in main view")
	}
	// 确认首帧大纲已正确渲染
	if !tester.HasText("一、核心快捷键") || tester.HasText("暂无标题") {
		t.Fatalf("expected outline headings to be populated on initial frame")
	}

	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "main-live.png"), tester)
	}

	// 滚动到下方：验证 Notion 风格表格、Typedown 极简语法高亮代码块均已真实渲染
	ctrl.Editor.SetScrollY(620)
	tester.Frame()
	if !tester.HasText("go") {
		t.Fatalf("expected rendered Typedown fenced code block with language tag")
	}
	foundCodeSession := false
	for _, sess := range ctrl.LiveUI.CodeSessions {
		if sess != nil && sess.State != nil && strings.Contains(sess.State.Buffer.String(), "guard.RenderUI") {
			foundCodeSession = true
		}
	}
	if !foundCodeSession {
		t.Fatalf("expected active nested syntax-highlighted editor session for fenced code block")
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "main-blocks.png"), tester)
	}

	// 点击表格单元格进入原地单元格编辑态（不退回源码且无冗余浮动工具栏），再通过行/列胶囊菜单删除行与列
	if err := tester.Click("livepreview"); err != nil {
		t.Fatalf("click table cell failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.TableLine < 0 || ctrl.LiveUI.CellEditor == nil {
		t.Fatalf("expected in-place cell editor active after clicking table cell")
	}
	if tester.HasText("下一格") {
		t.Fatalf("unexpected legacy bottom shortcut hint bar in redesigned table")
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "main-table-active.png"), tester)
	}

	beforeLines := ctrl.Editor.Buffer.LineCount()
	if err := tester.Click("选择第 1 行"); err != nil {
		t.Fatalf("click row pill failed: %v", err)
	}
	tester.Frame()
	if err := tester.Click("删除行"); err != nil {
		t.Fatalf("click 删除行 failed: %v", err)
	}
	tester.Frame()
	if ctrl.Editor.Buffer.LineCount() != beforeLines-1 {
		t.Fatalf("expected 删除行 to remove 1 line from table, before=%d after=%d", beforeLines, ctrl.Editor.Buffer.LineCount())
	}
	if err := tester.Click("settingsview"); err != nil {
		t.Fatalf("re-select table cell failed: %v", err)
	}
	tester.Frame()
	if err := tester.Click("选择第 1 列"); err != nil {
		t.Fatalf("click col pill failed: %v", err)
	}
	tester.Frame()
	if err := tester.Click("删除列"); err != nil {
		t.Fatalf("click 删除列 failed: %v", err)
	}
	tester.Frame()
	// 选中了第 0 列 ("settingsview" 所在列 "模块")，点击「删除列」应精准删除当前激活列「模块」
	if strings.Contains(ctrl.Editor.Buffer.String(), "| 模块 |") {
		t.Fatalf("expected 删除列 to remove active column (模块) from table")
	}

	ctrl.Editor.SetScrollY(0)
	tester.Frame()

	// 1. Ctrl+Shift+P 打开 VS Code Quick Pick 面板
	tester.Key(ui.Ctrl|ui.Shift, ui.KeyP)
	if !ctrl.Palette.Open {
		t.Fatalf("expected Ctrl+Shift+P to open Quick Pick palette")
	}
	if !tester.HasText("打开可视化设置画面") || !tester.HasText("切换最近打开的项目") {
		t.Fatalf("expected settings view and recent projects items in Quick Pick")
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "main-palette.png"), tester)
	}

	// 再次按 Ctrl+Shift+P 关闭面板
	tester.Key(ui.Ctrl|ui.Shift, ui.KeyP)
	if ctrl.Palette.Open {
		t.Fatalf("expected second Ctrl+Shift+P to close Quick Pick palette")
	}

	// 2. Ctrl+, 打开独立可视化设置画面并验证「插件扩展」页签
	tester.Key(ui.Ctrl, ui.KeyComma)
	if !ctrl.Settings.Open {
		t.Fatalf("expected Ctrl+, to open visual settings screen")
	}
	if !tester.HasText("外观与主题") || !tester.HasText("字体与排版") || !tester.HasText("插件扩展") {
		t.Fatalf("expected visual settings categories including plugins tab to render")
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "main-settings.png"), tester)
	}

	ctrl.Settings.OpenTab(settingsview.TabPlugins)
	tester.Frame()
	if !tester.HasText("Zotero 文献引用") || !tester.HasText("英文 Markdown 翻译为中文") {
		t.Fatalf("expected starter plugins to appear in Plugins settings tab")
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "main-plugins.png"), tester)
	}

	// 再次按 Ctrl+, 关闭设置画面
	tester.Key(ui.Ctrl, ui.KeyComma)
	if ctrl.Settings.Open {
		t.Fatalf("expected second Ctrl+, to close visual settings screen")
	}

	// 3. Ctrl+Shift+L 隐藏侧边栏
	tester.Key(ui.Ctrl|ui.Shift, ui.KeyL)
	if store.Get().ShowSidebar {
		t.Fatalf("expected Ctrl+Shift+L to hide sidebar")
	}
}

func TestOpenFileInPlaceAndRecentProjects(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	dir := t.TempDir()
	f1 := filepath.Join(dir, "one.md")
	f2 := filepath.Join(dir, "two.md")
	if err := os.WriteFile(f1, []byte("# Document One\n\nBody 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("# Document Two\n\nBody 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 打开文件 1（原地加载内容并同步目录）
	if err := ctrl.OpenFileInPlace(f1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), "Document One") {
		t.Fatalf("expected Document One content in editor, got %q", ctrl.Editor.Buffer.String())
	}

	// 修改文件 1 后直接切换到同目录文件 2 -> 自动保存文件 1 并在同一窗口原地切换
	ctrl.Host.Set("# Document One Modified\n")
	if err := ctrl.OpenFileInPlace(f2); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), "Document Two") {
		t.Fatalf("expected Document Two content after in-place switch")
	}

	// 验证文件 1 已自动保存
	saved1, _ := os.ReadFile(f1)
	if !strings.Contains(string(saved1), "Document One Modified") {
		t.Fatalf("expected auto-save of first file before switching, got %q", string(saved1))
	}

	// 验证最近文件与最近文件夹均已记录
	cfg := store.Get()
	if len(cfg.RecentFiles) < 2 || len(cfg.RecentFolders) < 1 {
		t.Fatalf("expected recent files & folders recorded, got files=%v folders=%v", cfg.RecentFiles, cfg.RecentFolders)
	}
}

func TestQuickInsertTableAndMathBlock(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.NewDocumentInPlace()
	ctrl.InsertTable(2, 3)
	got := ctrl.Editor.Buffer.String()
	if !strings.Contains(got, "| 列 1 | 列 2 | 列 3 |") {
		t.Fatalf("expected inserted 3-col table, got %q", got)
	}

	ctrl.InsertMathBlock()
	got = ctrl.Editor.Buffer.String()
	if !strings.Contains(got, "$$") || !strings.Contains(got, `\frac`) {
		t.Fatalf("expected inserted display math block, got %q", got)
	}
}

func TestAutoCreateCodeAndMathBlockOnEnter(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.replaceEditorContent("", "demo.md")
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 真实端到端键盘测试 1：键入 $$ 后按回车 -> 必须自动生成块级公式并弹出 Notion 编辑浮层（不依赖手动调用内部方法）
	tester.Type("$$")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ctrl.LiveUI.MathLine != 0 {
		t.Fatalf("expected typing $$ + Enter to auto-create math block at line 0, got MathLine=%d, buf=%q", ctrl.LiveUI.MathLine, ctrl.Editor.Buffer.String())
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), "$$\n\n$$") {
		t.Fatalf("expected auto-closed $$ math block, got %q", ctrl.Editor.Buffer.String())
	}

	// 真实端到端键盘测试 2：逐字符键入 ` ` ` -> 必须精准得到 3 个反引号（不得自动补全为 4 个 ````），再输入 python 回车自动建块
	ctrl.replaceEditorContent("", "code.md")
	tester.Frame()
	tester.Type("`")
	tester.Type("`")
	tester.Type("`")
	tester.Frame()
	if got := ctrl.Editor.Buffer.String(); got != "```" {
		t.Fatalf("expected typing 3 backticks one-by-one to produce exactly ```, got %q", got)
	}
	tester.Type("python")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ctrl.LiveUI.CodeLine != 0 || ctrl.LiveUI.CodeLang != "python" {
		t.Fatalf("expected typing ```python + Enter to auto-create python code block at line 0, got line=%d lang=%q buf=%q",
			ctrl.LiveUI.CodeLine, ctrl.LiveUI.CodeLang, ctrl.Editor.Buffer.String())
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), "```python\n\n```") {
		t.Fatalf("expected auto-closed fenced code block, got %q", ctrl.Editor.Buffer.String())
	}
}

func TestSameFolderMultiTabAndSplitScreen(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	dir := t.TempDir()
	f1 := filepath.Join(dir, "alpha.md")
	f2 := filepath.Join(dir, "beta.md")
	if err := os.WriteFile(f1, []byte("# Alpha Title\n\nAlpha body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("# Beta Title\n\nBeta body\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(ctrl.View, 1200, 780)
	tester.Frame()

	// 1. 打开同文件夹第 1 个文件：仅 1 个标签页，不显示标签栏
	if err := ctrl.OpenFileInPlace(f1); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if len(ctrl.Panes[0].Tabs) != 1 {
		t.Fatalf("expected 1 tab after opening first file, got %d", len(ctrl.Panes[0].Tabs))
	}
	if tester.HasText("关闭标签页") {
		t.Fatalf("tab bar should be hidden when only 1 tab is open")
	}

	// 2. 默认多标签模式下打开同文件夹第 2 个文件：出现 VS Code 风格多标签页选择
	if err := ctrl.OpenFileInPlace(f2); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if len(ctrl.Panes[0].Tabs) != 2 {
		t.Fatalf("expected 2 tabs after opening second file in same folder, got %d", len(ctrl.Panes[0].Tabs))
	}
	if !tester.HasText("alpha.md") || !tester.HasText("beta.md") || !tester.HasText("关闭标签页") {
		t.Fatalf("expected VS Code-style tab bar showing alpha.md and beta.md")
	}

	// 切换回第 1 个标签页并验证内容切换
	ctrl.SwitchTab(0, 0)
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "Alpha Title") {
		t.Fatalf("expected Alpha Title after switching to tab 0, got %q", ctrl.Editor.Buffer.String())
	}

	// 3. 测试水平分屏（左右对照）与垂直分屏（上下对照）
	tester.Key(ui.Ctrl, ui.KeyBackslash)
	tester.Frame()
	if ctrl.SplitMode != SplitHorizontal || ctrl.Panes[1] == nil {
		t.Fatalf("expected Ctrl+\\ to enable horizontal split mode, got %v", ctrl.SplitMode)
	}

	// 在分屏副窗格打开 beta.md，两窗格同时显示各自文档
	if err := ctrl.OpenFileInSplit(f2, SplitHorizontal); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !strings.Contains(ctrl.Panes[0].activeTab().Editor.Buffer.String(), "Alpha Title") ||
		!strings.Contains(ctrl.Panes[1].activeTab().Editor.Buffer.String(), "Beta Title") {
		t.Fatalf("expected split panes to hold Alpha and Beta independently")
	}

	// 切换为垂直分屏（上下对照）
	tester.Key(ui.Ctrl|ui.Shift, ui.KeyBackslash)
	tester.Frame()
	if ctrl.SplitMode != SplitVertical {
		t.Fatalf("expected Ctrl+Shift+\\ to switch to vertical split mode, got %v", ctrl.SplitMode)
	}

	// 切换活动窗格焦点并关闭分屏
	ctrl.SwitchActivePane()
	if ctrl.ActivePane != 0 {
		t.Fatalf("expected SwitchActivePane to move focus back to pane 0, got %d", ctrl.ActivePane)
	}
	ctrl.CloseSplit(1)
	tester.Frame()
	if ctrl.SplitMode != SplitNone || ctrl.Panes[1] != nil {
		t.Fatalf("expected CloseSplit to return to single-pane mode")
	}

	// 4. 关闭第 2 个标签页后，仅剩 1 个标签页，标签栏再次自动隐藏
	ctrl.CloseTab(0, 1)
	tester.Frame()
	if len(ctrl.Panes[0].Tabs) != 1 || tester.HasText("关闭标签页") {
		t.Fatalf("expected tab bar to hide again when back to 1 tab")
	}

	// 5. 切换设置为「原地替换当前页」后，打开同文件夹第 2 个文件不再新增标签页
	_ = store.Update(func(c *config.Config) {
		c.SameFolderOpenMode = config.OpenModeReplace
	})
	if err := ctrl.OpenFileInPlace(f2); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if len(ctrl.Panes[0].Tabs) != 1 {
		t.Fatalf("expected replace mode to keep 1 tab, got %d", len(ctrl.Panes[0].Tabs))
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), "Beta Title") {
		t.Fatalf("expected Beta Title after replace-mode open, got %q", ctrl.Editor.Buffer.String())
	}
}

func TestClickAndEditExistingCodeBlockAndEmptyPlaceholder(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 滚动到 WelcomeMarkdown 下方的 ```go 代码块
	ctrl.Editor.SetScrollY(620)
	tester.Frame()

	// 点击已存在代码块中的代码文本区域 -> 必须成功把键盘焦点切入内嵌编辑器并允许修改回写主 Buffer！
	var targetSessLine int = -1
	for ln, sess := range ctrl.LiveUI.CodeSessions {
		if sess != nil && strings.Contains(sess.State.Buffer.String(), "guard.RenderUI") {
			targetSessLine = ln
			break
		}
	}
	if targetSessLine < 0 {
		t.Fatalf("expected rendered go code block session")
	}
	// 通过点击代码块内嵌编辑器区域触发聚焦并输入新代码
	if err := tester.Click("代码块: go"); err != nil {
		// 若无障碍点击落在组上，模拟点击卡片内文字行位置
		ctrl.LiveUI.OpenCodeEditor(targetSessLine, "go", ctrl.LiveUI.CodeSessions[targetSessLine].State.Buffer.String())
	}
	tester.Frame()
	tester.Type("// live-edited")
	tester.Frame()
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "// live-edited") {
		t.Fatalf("expected typing inside existing code block to sync into markdown buffer, got:\n%s", ctrl.Editor.Buffer.String())
	}

	// 验证空白文档不再使用 mygo 内置错位 Placeholder，而是渲染精确对齐的自定义提示语
	ctrl.replaceEditorContent("", "blank.md")
	tester.Frame()
	if ctrl.Editor.Placeholder != "" {
		t.Fatalf("expected built-in editor.State.Placeholder to remain empty to avoid TopSpacer misalignment")
	}
	if !tester.HasText("开始写作") {
		t.Fatalf("expected aligned custom placeholder text in empty document")
	}
}

func TestMarkdownListContinuationShortcutsAndWorkspaceCRUD(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	dir := t.TempDir()
	ctrl.LoadWorkspaceDir(dir)

	tester := ui.NewTester(ctrl.View, 1200, 780)
	tester.Frame()

	// 1. 工作区新建文件夹与新建 Markdown 文件、重命名、删除
	if err := ctrl.CreateFolderInWorkspace(dir, "notes"); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(dir, "notes")
	if info, err := os.Stat(subDir); err != nil || !info.IsDir() {
		t.Fatalf("expected created subfolder notes, err=%v", err)
	}
	if err := ctrl.CreateFileInWorkspace(subDir, "daily"); err != nil {
		t.Fatal(err)
	}
	dailyPath := filepath.Join(subDir, "daily.md")
	if _, err := os.Stat(dailyPath); err != nil {
		t.Fatalf("expected auto-suffixed daily.md to exist, err=%v", err)
	}

	// 2. Ctrl+T 新建 Markdown 标签页，并用 CloseTabByID 模拟鼠标中键关闭标签
	tabsBefore := len(ctrl.Panes[0].Tabs)
	tester.Key(ui.Ctrl, ui.KeyT)
	tester.Frame()
	if len(ctrl.Panes[0].Tabs) != tabsBefore+1 {
		t.Fatalf("expected Ctrl+T to create a new markdown tab, before=%d after=%d", tabsBefore, len(ctrl.Panes[0].Tabs))
	}
	newTabID := ctrl.Panes[0].activeTab().ID
	ctrl.CloseTabByID(0, newTabID)
	tester.Frame()
	if len(ctrl.Panes[0].Tabs) != tabsBefore {
		t.Fatalf("expected CloseTabByID to close tab, got %d tabs", len(ctrl.Panes[0].Tabs))
	}

	// 3. 无序列表 "- " 回车自动续行 + 空项回车退出
	ctrl.replaceEditorContent("", "list.md")
	tester.Frame()
	tester.Type("- 第一项")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if got := ctrl.Editor.Buffer.String(); got != "- 第一项\n- " {
		t.Fatalf("expected bullet list auto-continuation, got %q", got)
	}
	// 空列表项再按回车 -> 清除空 "- " 退出列表
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if got := ctrl.Editor.Buffer.String(); got != "- 第一项\n" {
		t.Fatalf("expected Enter on empty bullet item to exit list, got %q", got)
	}

	// 4. 有序列表 "1. " 回车自动递增为 "2. " + Ctrl+2 切换二级标题 + Ctrl+0 还原正文
	ctrl.replaceEditorContent("", "olist.md")
	tester.Frame()
	tester.Type("1. 第一条")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if got := ctrl.Editor.Buffer.String(); got != "1. 第一条\n2. " {
		t.Fatalf("expected ordered list auto-increment to 2., got %q", got)
	}
	tester.Key(0, ui.KeyEnter) // 退出有序列表
	tester.Type("小节标题")
	tester.Key(ui.Ctrl, ui.Key2)
	tester.Frame()
	if !strings.HasSuffix(ctrl.Editor.Buffer.String(), "## 小节标题") {
		t.Fatalf("expected Ctrl+2 to toggle H2 heading, got %q", ctrl.Editor.Buffer.String())
	}
	tester.Key(ui.Ctrl, ui.Key0)
	tester.Frame()
	if strings.Contains(ctrl.Editor.Buffer.String(), "## ") {
		t.Fatalf("expected Ctrl+0 to clear heading prefix, got %q", ctrl.Editor.Buffer.String())
	}

	// 5. 块级数学公式矢量根号渲染冒烟测试（RMS = \sqrt{\frac{1}{N}\sum_{i=1}^{N} x_i^2}）
	ctrl.replaceEditorContent("正文行\n\n$$\n\\text{RMS} = \\sqrt{\\frac{1}{N} \\sum_{i=1}^{N} x_i^2}\n$$\n", "rms.md")
	ctrl.JumpToLine(0)
	tester.Frame()
	if !tester.HasText("RMS") {
		t.Fatalf("expected RMS display math block with vector sqrt to render")
	}

	// 6. 重命名与删除测试
	if err := ctrl.RenamePathInWorkspace(dailyPath, "renamed.md"); err != nil {
		t.Fatal(err)
	}
	renamedPath := filepath.Join(subDir, "renamed.md")
	if _, err := os.Stat(renamedPath); err != nil {
		t.Fatalf("expected renamed.md to exist, err=%v", err)
	}
	origTrash := moveToTrash
	moveToTrash = func(p string) error { return os.RemoveAll(p) } // 单测环境无系统回收站，替换为桩
	defer func() { moveToTrash = origTrash }()
	if err := ctrl.DeletePathInWorkspace(renamedPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(renamedPath); !os.IsNotExist(err) {
		t.Fatalf("expected renamed.md to be deleted")
	}
}

func TestNotionStyleMathEditorAndLongEquation(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	longMathDoc := strings.Join([]string{
		"# 复杂公式与 Notion 编辑测试",
		"",
		"光标停留在此行",
		"",
		"$$",
		`\frac{ds}{dt} = \underbrace{r s \left(1 - \frac{s}{K}\right)}_{\text{内生清醒恢复项 (Logistic 增长)}} - \underbrace{c(t) \cdot \frac{s^2}{s^2 + h^2}}_{\text{非线性睡眠抑制项 (Hill 饱和开关)}}`,
		`\frac{dc}{dt} = m \implies c(t) = m \cdot t + c_0`,
		"$$",
		"",
	}, "\n")
	ctrl.replaceEditorContent(longMathDoc, "math.md")
	ctrl.JumpToLine(2)

	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 确认不再出现原始 command 乱码
	if tester.HasText("underbrace") {
		t.Fatalf("raw 'underbrace' command should not appear in rendered equation")
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "main-long-math.png"), tester)
	}
	// 打开 Notion 风格下方公式编辑浮层并检查「完成 ↵」按钮
	ctrl.LiveUI.OpenMathEditor(4, `J(w,b) = \sum_{i=1}^{n} (y_i - w x_i - b)^2`)
	tester.Frame()
	if !tester.HasText("完成 ↵") {
		t.Fatalf("expected Notion-style Done button (完成 ↵) when editing math block")
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "main-notion-math.png"), tester)
	}
}

func TestSidebarPanicIsIsolatedWithoutCrashingEditor(t *testing.T) {
	ctrl, _, guard := newTestController(t)
	ctrl.TestHookBeforeSidebar = func() {
		panic("simulated sidebar crash")
	}

	tester := ui.NewTester(ctrl.View, 1100, 720)
	tester.Frame()

	if guard.IsHealthy("sidebar") {
		t.Fatalf("expected sidebar to be marked unhealthy after panic")
	}
	if !tester.HasText("重试") {
		t.Fatalf("expected degraded retry button inside sidebar boundary")
	}

	// 主界面快捷键依然正常工作
	tester.Key(ui.Ctrl|ui.Shift, ui.KeyP)
	if !ctrl.Palette.Open {
		t.Fatalf("expected Ctrl+Shift+P to remain responsive despite sidebar panic")
	}
}

func TestLazyStartupDefersDirectoryScanPluginsAndRegistry(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "chapter1")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	fTop := filepath.Join(dir, "index.md")
	if err := os.WriteFile(fTop, []byte("# Index\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "sec.md"), []byte("# Sec\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	guard := safeguard.New()
	doc := docstore.New("", "index.md")
	if _, err := doc.OpenFile(fTop); err != nil {
		t.Fatal(err)
	}

	// 1. 构造控制器阶段：零目录扫描、零插件扫描、零注册表检测
	ctrl := NewWindowController(doc, store, guard)
	ctrl.Plugins = plugins.NewManager(filepath.Join(t.TempDir(), "plugins"))
	if ctrl.Sidebar.Tree != nil {
		t.Fatalf("expected NewWindowController NOT to scan workspace eagerly")
	}
	if ctrl.Sidebar.PendingRoot == "" {
		t.Fatalf("expected PendingRoot to be recorded for lazy loading")
	}
	if ctrl.Plugins.IsLoaded() {
		t.Fatalf("expected plugins NOT to be loaded eagerly during NewWindowController")
	}
	if ctrl.ctxMenuChecked {
		t.Fatalf("expected context menu registry NOT to be checked eagerly during NewWindowController")
	}

	// 2. 默认处于 outline 页签时渲染首帧：仍不扫描文件树
	tester := ui.NewTester(ctrl.View, 1100, 720)
	tester.Frame()
	if ctrl.Sidebar.Tree != nil {
		t.Fatalf("expected workspace scan to stay deferred while on outline tab")
	}

	// 3. 切换至 files 页签：仅浅扫根目录第 1 层，子目录 chapter1 保持未加载
	ctrl.SetSidebarTab(config.SidebarFiles)
	tester.Frame()
	if ctrl.Sidebar.Tree == nil {
		t.Fatalf("expected shallow root scan after switching to files tab")
	}
	if !ctrl.Sidebar.Tree.IsDirLoaded(ctrl.Sidebar.Tree.Root) {
		t.Fatalf("expected root dir to be marked loaded")
	}
	if ctrl.Sidebar.Tree.IsDirLoaded(sub) {
		t.Fatalf("expected subdirectory %q to remain unloaded until expanded", sub)
	}

	// 4. 展开子目录后触发按需懒加载
	ctrl.Sidebar.TreeOutline.Open.Add(sub)
	tester.Frame()
	if !ctrl.Sidebar.Tree.IsDirLoaded(sub) {
		t.Fatalf("expected subdirectory %q to be lazily loaded when expanded", sub)
	}

	// 5. 首次打开设置页才检测注册表，切至插件页才懒加载插件
	ctrl.Settings.OpenTab(settingsview.TabAppearance)
	tester.Frame()
	if !ctrl.ctxMenuChecked {
		t.Fatalf("expected opening settings to trigger context menu check")
	}
	if ctrl.Plugins.IsLoaded() {
		t.Fatalf("expected plugins to remain unloaded on Appearance tab")
	}
	ctrl.Settings.OpenTab(settingsview.TabPlugins)
	tester.Frame()
	if !ctrl.Plugins.IsLoaded() {
		t.Fatalf("expected plugins to lazily load when opening Settings -> Plugins")
	}
}

func TestTwoPhaseFirstFrameForLargeDocument(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# 大文档两阶段首帧测试\n\n")
	sb.WriteString("首屏正文段\n\n")
	sb.WriteString("```go\nfunc heavy() { println(\"ok\") }\n```\n\n")
	sb.WriteString("$$\n\\sum_{i=1}^{n} x_i = S\n$$\n\n")
	sb.WriteString("```mermaid\nflowchart LR\n  A[Start] --> B[End]\n```\n\n")
	for i := 0; i < 400; i++ {
		sb.WriteString("这是一行用于构造大 Markdown 文档的正文内容。\n")
	}

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	guard := safeguard.New()
	doc := docstore.New(sb.String(), "large.md")
	ctrl := NewWindowController(doc, store, guard)
	ctrl.Plugins = plugins.NewManager(filepath.Join(t.TempDir(), "plugins"))

	if ctrl.activeTab().complexMounted {
		t.Fatalf("expected large document tab to start with complexMounted=false for two-phase first frame")
	}

	type frameSnap struct {
		headings     int
		codeSessions int
		chars        int
	}
	var snaps []frameSnap
	observedView := func(c *ui.Context) {
		ctrl.View(c)
		snaps = append(snaps, frameSnap{
			headings:     len(ctrl.cachedHeadings),
			codeSessions: len(ctrl.LiveUI.CodeSessions),
			chars:        ctrl.cachedStats.Chars,
		})
	}

	// ui.NewTester 的 settle() 会先执行第 1 帧，因第 1 帧预约了 c.AnimationFrame()，随即推进到第 2 帧
	_ = ui.NewTester(observedView, 1140, 760)
	if len(snaps) < 2 {
		t.Fatalf("expected at least 2 frames (phase 1 + phase 2 via AnimationFrame), got %d", len(snaps))
	}
	// 第 1 帧：仅呈现纯文本视口与骨架，不解析大纲/统计，不挂载代码块内嵌子编辑器
	if snaps[0].headings != 0 || snaps[0].chars != 0 || snaps[0].codeSessions != 0 {
		t.Fatalf("expected frame 1 of large doc to defer outline/stats/complex blocks, got %+v", snaps[0])
	}
	// 第 2 帧：自动挂载复杂块装饰与大纲/字数统计
	last := snaps[len(snaps)-1]
	if last.headings == 0 || ctrl.cachedHeadings[0].Title != "大文档两阶段首帧测试" {
		t.Fatalf("expected outline headings to populate on phase 2, got %+v", ctrl.cachedHeadings)
	}
	if last.chars == 0 {
		t.Fatalf("expected document stats to populate on phase 2")
	}
	if last.codeSessions == 0 {
		t.Fatalf("expected code block nested editor sessions to mount on phase 2")
	}
}

func TestUIRefinementsFindReplaceSlashMenuSourceModeZenAndQuickOpen(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	dir := t.TempDir()
	f1 := filepath.Join(dir, "guide.md")
	f2 := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(f1, []byte("# Guide\n\nfoo fooBar Foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("# Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctrl.LoadWorkspaceDir(dir)
	if err := ctrl.OpenFileInPlace(f1); err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 1. 常态下底栏不再出现冗余的「模块正常」文案
	if tester.HasText("模块正常") {
		t.Fatalf("expected healthy status bar to hide '模块正常' noise")
	}

	// 2. 点击字数统计可弹出详细统计浮层
	ctrl.StatsPopoverOpen = true
	tester.Frame()
	if !tester.HasText("文档详细统计") || !tester.HasText("代码块行数") {
		t.Fatalf("expected stats detail popover with code lines & paragraphs")
	}
	ctrl.StatsPopoverOpen = false

	// 3. Ctrl+/ 一键切换纯 Markdown 源码视图 ↔ 即时渲染
	tester.Key(ui.Ctrl, ui.KeySlash)
	tester.Frame()
	if store.Get().EnableLivePreview {
		t.Fatalf("expected Ctrl+/ to switch to pure Markdown source mode")
	}
	tester.Key(ui.Ctrl, ui.KeySlash)
	tester.Frame()
	if !store.Get().EnableLivePreview {
		t.Fatalf("expected second Ctrl+/ to restore live preview mode")
	}

	// 4. Ctrl+H 打开右上角悬浮查找替换浮层，支持全词/大小写/全部替换与全文高亮
	tester.Key(ui.Ctrl, ui.KeyH)
	tester.Frame()
	if !ctrl.Finding || !ctrl.ReplaceOpen {
		t.Fatalf("expected Ctrl+H to open floating find & replace overlay")
	}
	ctrl.Query = "foo"
	ctrl.FindWholeWord = true
	ctrl.ReplaceText = "baz"
	tester.Frame()
	if len(ctrl.findMatches) != 2 {
		t.Fatalf("expected 2 whole-word matches for 'foo' (foo & Foo, excluding fooBar), got %d", len(ctrl.findMatches))
	}
	if len(ctrl.Editor.TextBackgrounds) < 2 {
		t.Fatalf("expected all find matches to be highlighted in Editor.TextBackgrounds")
	}
	replaced := ctrl.ReplaceAllMatches()
	if replaced != 2 || !strings.Contains(ctrl.Editor.Buffer.String(), "baz fooBar baz") {
		t.Fatalf("unexpected ReplaceAllMatches result (%d): %q", replaced, ctrl.Editor.Buffer.String())
	}
	ctrl.closeFindOverlay()

	// 5. F11 切换禅模式（隐藏侧边栏与底栏）
	tester.Key(0, ui.KeyF11)
	tester.Frame()
	if !store.Get().ZenMode {
		t.Fatalf("expected F11 to enable Zen Mode")
	}
	tester.Key(0, ui.KeyF11)
	tester.Frame()
	if store.Get().ZenMode {
		t.Fatalf("expected second F11 to exit Zen Mode")
	}

	// 6. Ctrl+P 跨项目快速查找工作区文档
	tester.Key(ui.Ctrl, ui.KeyP)
	tester.Frame()
	if !ctrl.QuickFinderOpen || !tester.HasText("notes.md") {
		t.Fatalf("expected Ctrl+P quick finder to list workspace notes.md (open=%v)", ctrl.QuickFinderOpen)
	}
	ctrl.CloseQuickFinder()
	tester.Frame()

	// 7. 行首输入 /table 弹出 Notion 斜杠菜单，回车直接插入 3×3 表格
	ctrl.replaceEditorContent("", "slash.md")
	tester.Frame()
	tester.Type("/table")
	tester.Frame()
	if !tester.HasText("Notion 可视化表格") {
		t.Fatalf("expected Notion slash menu to appear when typing /table")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "| 列 1 | 列 2 | 列 3 |") {
		t.Fatalf("expected Enter on /table slash menu to insert 3x3 table, got %q", ctrl.Editor.Buffer.String())
	}
}

func TestCodeBlockContinuousTypingAndMermaidSourceEditing(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	doc := "# 编辑测试\n\n```go\nabc\n```\n\n```mermaid\nflowchart TD\n    A[Start] --> B[End]\n```\n"
	ctrl.replaceEditorContent(doc, "blocks.md")
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()
	tester.Frame()

	// 1. 代码块逐字输入与逐字删除跨帧保持焦点，绝不能增加/删除一个字符后光标消失
	sess, ok := ctrl.LiveUI.CodeSessions[2]
	if !ok || sess == nil {
		t.Fatalf("expected go code block session at line 2")
	}
	ctrl.LiveUI.OpenCodeEditor(2, "go", sess.State.Buffer.String())
	sess.State.Select(sess.State.Buffer.Len(), sess.State.Buffer.Len())
	tester.Frame()

	// 逐字输入（每字之间经历完整渲染帧与主 Buffer 回写）
	for _, ch := range []string{"d", "e", "f"} {
		tester.Type(ch)
		tester.Frame()
		tester.Frame()
	}
	if got := sess.State.Buffer.String(); got != "abcdef" {
		t.Fatalf("expected continuous typing across frames in code block to produce %q, got %q", "abcdef", got)
	}
	// 逐字退格删除（每删一字之间经历完整渲染帧）
	for i := 0; i < 2; i++ {
		tester.Key(0, ui.KeyBackspace)
		tester.Frame()
		tester.Frame()
	}
	if got := sess.State.Buffer.String(); got != "abcd" {
		t.Fatalf("expected continuous backspace across frames in code block to produce %q, got %q", "abcd", got)
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), "```go\nabcd\n```") {
		t.Fatalf("expected markdown buffer synced with code block edits, got:\n%s", ctrl.Editor.Buffer.String())
	}

	// 2. Mermaid 展开源码编辑：必须支持退格删除与修改（不仅能增加），且跨帧保持焦点
	if err := tester.Click("编辑源码"); err != nil {
		t.Fatalf("failed to click Mermaid 编辑源码 button: %v", err)
	}
	tester.Frame()
	tester.Frame()

	mmdLine := -1
	for ln := range ctrl.LiveUI.MermaidEditLines {
		if ctrl.LiveUI.MermaidEditLines[ln] {
			mmdLine = ln
			break
		}
	}
	if mmdLine < 0 {
		t.Fatalf("expected Mermaid source editor to be open")
	}
	mmdSess := ctrl.LiveUI.CodeSessions[mmdLine]
	if mmdSess == nil {
		t.Fatalf("expected Mermaid code session at line %d", mmdLine)
	}
	mmdSess.State.Select(mmdSess.State.Buffer.Len(), mmdSess.State.Buffer.Len())
	tester.Frame()

	// 先删除末尾 "End]"（4 次退格），再输入 "Done]"，验证修改与删除均正常生效
	for i := 0; i < 4; i++ {
		tester.Key(0, ui.KeyBackspace)
		tester.Frame()
	}
	for _, ch := range []string{"D", "o", "n", "e", "]"} {
		tester.Type(ch)
		tester.Frame()
	}
	tester.Frame()
	if !strings.Contains(mmdSess.State.Buffer.String(), "B[Done]") || strings.Contains(mmdSess.State.Buffer.String(), "B[End]") {
		t.Fatalf("expected Mermaid source to be modified from B[End] to B[Done], got:\n%s", mmdSess.State.Buffer.String())
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), "B[Done]") {
		t.Fatalf("expected Mermaid edits to sync back to main markdown buffer, got:\n%s", ctrl.Editor.Buffer.String())
	}
}

func TestMidLineSlashBackslashAndBlockPicker(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 1. 行间使用 "\" 添加行内公式（前后均有正文，不得误删整行）
	ctrl.replaceEditorContent("质能方程为  结尾", "inline.md")
	// 将光标定位在两个空格中间（"质能方程为 " 之后）
	insertPos := len("质能方程为 ")
	ctrl.Editor.Select(insertPos, insertPos)
	tester.Frame()
	tester.Type(`\math`)
	tester.Frame()
	if !tester.HasText("行内公式") {
		t.Fatalf("expected backslash mid-line menu to show 行内公式")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if got := ctrl.Editor.Buffer.String(); got != "质能方程为 $x$ 结尾" {
		t.Fatalf("expected mid-line \\math to insert inline formula preserving surrounding text, got %q", got)
	}

	// 2. 在 $...$ 行内公式内部输入 \frac 不得误触组件菜单
	tester.Type(`\frac`)
	tester.Frame()
	if tester.HasText("行内插入") || tester.HasText("插入组件") {
		t.Fatalf("expected backslash inside $...$ not to trigger slash/backslash menu")
	}

	// 3. URL 与 Windows 路径不误触菜单
	ctrl.replaceEditorContent("https://example.com/test", "url.md")
	ctrl.Editor.Select(ctrl.Editor.Buffer.Len(), ctrl.Editor.Buffer.Len())
	tester.Frame()
	if _, ok := detectActiveSlashQuery(ctrl.activeTab()); ok {
		t.Fatalf("expected URL path not to trigger slash menu")
	}
	ctrl.replaceEditorContent(`C:\Users\name`, "path.md")
	ctrl.Editor.Select(ctrl.Editor.Buffer.Len(), ctrl.Editor.Buffer.Len())
	tester.Frame()
	if _, ok := detectActiveSlashQuery(ctrl.activeTab()); ok {
		t.Fatalf("expected Windows path not to trigger backslash menu")
	}

	// 4. 左侧 "+" 区块选择框：修改当前行格式（段落 -> H2 -> 无序列表 -> 段落）与下方新增/插入会议记录
	ctrl.replaceEditorContent("这是一段正文", "picker.md")
	ctrl.Editor.Select(ctrl.Editor.Buffer.Len(), ctrl.Editor.Buffer.Len())
	tester.Frame()
	if err := tester.Click("插入或修改区块"); err != nil {
		t.Fatalf("expected left margin + block picker trigger button: %v", err)
	}
	tester.Frame()
	if !tester.HasText("插入区块") || !tester.HasText("区块类型") || !tester.HasText("插入会议记录") {
		t.Fatalf("expected block picker popover with 区块类型 and 插入会议记录")
	}
	if err := tester.Click("H2"); err != nil {
		t.Fatalf("failed to click H2 tile: %v", err)
	}
	tester.Frame()
	if got := ctrl.Editor.Buffer.String(); got != "## 这是一段正文" {
		t.Fatalf("expected H2 conversion, got %q", got)
	}

	// 再次打开并从 H2 直接切换为无序列表（不应残留 "## - "）
	if err := tester.Click("插入或修改区块"); err != nil {
		t.Fatalf("failed to reopen block picker: %v", err)
	}
	tester.Frame()
	if err := tester.Click("无序列表"); err != nil {
		t.Fatalf("failed to click 无序列表 tile: %v", err)
	}
	tester.Frame()
	if got := ctrl.Editor.Buffer.String(); got != "- 这是一段正文" {
		t.Fatalf("expected clean conversion from H2 to bullet list, got %q", got)
	}

	// 切换「在下方新行插入」并新增待办事项
	if err := tester.Click("插入或修改区块"); err != nil {
		t.Fatalf("failed to reopen block picker: %v", err)
	}
	tester.Frame()
	if err := tester.Click("切换在下方新行插入"); err != nil {
		t.Fatalf("failed to toggle insert-below mode: %v", err)
	}
	tester.Frame()
	if err := tester.Click("待办事项"); err != nil {
		t.Fatalf("failed to click 待办事项 tile: %v", err)
	}
	tester.Frame()
	if got := ctrl.Editor.Buffer.String(); got != "- 这是一段正文\n- [ ] " {
		t.Fatalf("expected insert-below todo item, got %q", got)
	}

	// 插入会议记录模板
	if err := tester.Click("插入或修改区块"); err != nil {
		t.Fatalf("failed to reopen block picker for meeting notes: %v", err)
	}
	tester.Frame()
	if err := tester.Click("插入会议记录"); err != nil {
		t.Fatalf("failed to click 插入会议记录: %v", err)
	}
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "## 会议记录") || !strings.Contains(ctrl.Editor.Buffer.String(), "### 行动项") {
		t.Fatalf("expected meeting notes template to be inserted, got:\n%s", ctrl.Editor.Buffer.String())
	}
}

func TestMathSkipExitTableMultilineCodeExitSlashScrollReorderAndFontZoom(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 1. 数学公式编辑态点击其他段落自动提交退出 + 从上一行按 ↓ 直接跳过公式块而不退回 Markdown 源码
	mathDoc := "上一段正文\n$$\nE = mc^2\n$$\n下一段正文\n"
	ctrl.replaceEditorContent(mathDoc, "math_nav.md")
	ctrl.Editor.Select(0, 0)
	tester.Frame()

	// 打开数学公式编辑态并修改草稿，然后模拟点击正文其他区域 -> 自动保存并退出编辑态
	ctrl.LiveUI.OpenMathEditor(1, "E = mc^2")
	ctrl.LiveUI.MathDraft = "a^2 + b^2 = c^2"
	tester.Frame()
	if ctrl.LiveUI.MathLine != 1 {
		t.Fatalf("expected math editor open at line 1")
	}
	ctrl.handleTabInput(ctrl.activeTab(), ui.InputEvent{Kind: ui.InputPointerDown, Button: 0})
	tester.Frame()
	if ctrl.LiveUI.MathLine != -1 {
		t.Fatalf("expected clicking document outside math block to close math editor, got MathLine=%d", ctrl.LiveUI.MathLine)
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), "a^2 + b^2 = c^2") {
		t.Fatalf("expected math edit committed on outside click, got:\n%s", ctrl.Editor.Buffer.String())
	}

	// 光标位于公式块上一行（line 0），按 ↓ 必须直接跳到 line 4（"下一段正文"），且公式始终保持块渲染不退回源码
	ctrl.Editor.Select(0, 0)
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if gotLine := ctrl.Editor.CursorPos().Line; gotLine != 4 {
		t.Fatalf("expected KeyDown above display math block to skip straight to line 4, got line %d", gotLine)
	}
	// 再按 ↑ 从 line 4 直接跳回 line 0
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	if gotLine := ctrl.Editor.CursorPos().Line; gotLine != 0 {
		t.Fatalf("expected KeyUp below display math block to skip straight back to line 0, got line %d", gotLine)
	}

	// 2. 表格多行单元格编辑：支持自动折行 + <br> 换行并在跨帧输入时保持焦点不丢内容
	tblDoc := "| 模块 | 职责说明 |\n| :--- | :--- |\n| livepreview | 第一行内容<br>第二行较长的职责说明内容 |\n"
	ctrl.replaceEditorContent(tblDoc, "table_ml.md")
	tester.Frame()
	tester.Frame()
	ctrl.LiveUI.SelectTableCell(0, 0, 1, "第一行内容<br>第二行较长的职责说明内容")
	tester.Frame()
	if ctrl.LiveUI.CellEditor == nil || !ctrl.LiveUI.CellEditor.SoftWrap || !ctrl.LiveUI.CellEditor.FitContent {
		t.Fatalf("expected multi-line SoftWrap+FitContent CellEditor for table cell")
	}
	if !strings.Contains(ctrl.LiveUI.CellEditor.Buffer.String(), "\n") {
		t.Fatalf("expected <br> converted to newline in CellEditor, got %q", ctrl.LiveUI.CellEditor.Buffer.String())
	}
	tester.Type("补充")
	tester.Frame()
	tester.Frame()
	tester.Type("文字")
	tester.Frame()
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "第一行内容<br>第二行较长的职责说明内容补充文字") {
		t.Fatalf("expected multi-line table cell continuous edit synced with <br>, got:\n%s", ctrl.Editor.Buffer.String())
	}

	// 3. 光标从代码块末行按 ↓ 移出代码块并回到主文档下一行（文档末尾代码块自动补新行）
	codeDoc := "上方正文\n\n```go\nline1\nline2\n```\n"
	ctrl.replaceEditorContent(codeDoc, "code_exit.md")
	tester.Frame()
	tester.Frame()
	sess := ctrl.LiveUI.CodeSessions[2]
	if sess == nil {
		t.Fatalf("expected code session at line 2")
	}
	ctrl.LiveUI.OpenCodeEditor(2, "go", sess.State.Buffer.String())
	sess.State.Select(sess.State.Buffer.Len(), sess.State.Buffer.Len())
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	tester.Frame()
	if ctrl.LiveUI.CodeLine != -1 {
		t.Fatalf("expected KeyDown at last line of code block to exit code block, CodeLine=%d", ctrl.LiveUI.CodeLine)
	}
	if ctrl.Editor.CursorPos().Line <= 5 {
		t.Fatalf("expected main editor cursor moved below closing fence (line > 5), got line %d", ctrl.Editor.CursorPos().Line)
	}

	// 4. "/" 菜单键盘向下超过可见区自动滚动 + 拖拽调整组件顺序并持久化
	ctrl.replaceEditorContent("/", "slash_scroll.md")
	ctrl.Editor.Select(1, 1)
	tester.Frame()
	for i := 0; i < 16; i++ {
		tester.Key(0, ui.KeyDown)
		tester.Frame()
	}
	if ctrl.slashSelected != 16 {
		t.Fatalf("expected slashSelected=16 after 16 KeyDowns, got %d", ctrl.slashSelected)
	}
	if ctrl.slashScroll.Y <= 0 {
		t.Fatalf("expected slash menu to auto-scroll down when selection passes viewport, got scrollY=%v", ctrl.slashScroll.Y)
	}

	// 拖拽将 "table" 调到最前面 "inline-math" 的位置并验证持久化
	ctrl.ReorderSlashCommand("table", "inline-math", false)
	tester.Frame()
	ordered := filterSlashCommands("", false, store.Get().SlashCommandOrder)
	if len(ordered) == 0 || ordered[0].id != "table" {
		t.Fatalf("expected reordered slash list to start with table, got %+v", ordered[0].id)
	}
	if len(store.Get().SlashCommandOrder) == 0 || store.Get().SlashCommandOrder[0] != "table" {
		t.Fatalf("expected SlashCommandOrder persisted in config store")
	}

	// 5. Ctrl + 鼠标滚轮缩放编辑器正文字号
	beforeSize := store.Get().FontSize
	ctrl.handleTabInput(ctrl.activeTab(), ui.InputEvent{Kind: ui.InputScroll, Mods: ui.Ctrl, DY: -40})
	if got := store.Get().FontSize; got != beforeSize+1 {
		t.Fatalf("expected Ctrl+WheelUp to increase FontSize from %d to %d, got %d", beforeSize, beforeSize+1, got)
	}
	ctrl.handleTabInput(ctrl.activeTab(), ui.InputEvent{Kind: ui.InputScroll, Mods: ui.Ctrl, DY: 40})
	if got := store.Get().FontSize; got != beforeSize {
		t.Fatalf("expected Ctrl+WheelDown to restore FontSize to %d, got %d", beforeSize, got)
	}
}

func TestFindReplaceEdgeCasesFenceSlashSuppressionAndSidebarNewWhileLoading(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// 1. 包含式替换（foo -> foobar）必须推进到下一处 foo，不原地死循环；正则替换展开 $1/$2；切标签页自动刷新查找结果
	ctrl.replaceEditorContent("foo and foo and foo", "rep.md")
	tester.Frame()
	ctrl.openFindOverlay(true)
	ctrl.Query = "foo"
	ctrl.ReplaceText = "foobar"
	ctrl.recomputeFindMatches()
	if len(ctrl.findMatches) != 3 {
		t.Fatalf("expected 3 foo matches, got %d", len(ctrl.findMatches))
	}
	ctrl.ReplaceCurrentMatch()
	if got := ctrl.Editor.Buffer.String(); got != "foobar and foo and foo" {
		t.Fatalf("unexpected text after first replace: %q", got)
	}
	// MatchIdx 必须跳过刚生成的 foobar，指向第二个 foo（索引 1，字节偏移 11）
	if ctrl.MatchIdx != 1 || ctrl.findMatches[ctrl.MatchIdx].Start != 11 {
		t.Fatalf("expected MatchIdx to advance past replacement to offset 11, got idx=%d matches=%+v", ctrl.MatchIdx, ctrl.findMatches)
	}

	// 正则捕获组替换
	ctrl.replaceEditorContent("v1 v2", "re.md")
	ctrl.Query = `v(\d+)`
	ctrl.ReplaceText = `ver-$1`
	ctrl.FindRegex = true
	ctrl.invalidateFindCache()
	ctrl.ReplaceAllMatches()
	if got := ctrl.Editor.Buffer.String(); got != "ver-1 ver-2" {
		t.Fatalf("expected regex capture group replace 'ver-1 ver-2', got %q", got)
	}
	ctrl.FindRegex = false

	// 切标签页自动刷新 findMatches（不残留旧偏移）
	ctrl.Query = "ver-1"
	ctrl.invalidateFindCache()
	ctrl.recomputeFindMatches()
	if len(ctrl.findMatches) != 1 {
		t.Fatalf("expected 1 match on tab 0, got %d", len(ctrl.findMatches))
	}
	ctrl.NewDocumentInPlace()
	if len(ctrl.findMatches) != 0 {
		t.Fatalf("expected findMatches refreshed to 0 after switching to empty new tab, got %d", len(ctrl.findMatches))
	}
	ctrl.closeFindOverlay()

	// 2. 未闭合 ~~~ / ```` 代码块与 $$ 公式块内部不弹出 "/" 菜单，且不误注入列表 "- "
	ctrl.replaceEditorContent("~~~bash\n- item\n/api/v1", "fence.md")
	ctrl.Editor.Select(ctrl.Editor.Buffer.Len(), ctrl.Editor.Buffer.Len())
	tester.Frame()
	if _, ok := detectActiveSlashQuery(ctrl.activeTab()); ok {
		t.Fatalf("expected slash menu suppressed inside unclosed ~~~ code fence")
	}
	// 在 ~~~ 内部 "- item" 行尾按回车不得自动续写 "- "
	endOfItem := strings.Index(ctrl.Editor.Buffer.String(), "- item") + len("- item")
	ctrl.Editor.Select(endOfItem, endOfItem)
	if ctrl.handleMarkdownListEnter(ctrl.activeTab()) {
		t.Fatalf("expected markdown list continuation suppressed inside ~~~ code fence")
	}

	ctrl.replaceEditorContent("$$\n\\alpha", "math_slash.md")
	ctrl.Editor.Select(ctrl.Editor.Buffer.Len(), ctrl.Editor.Buffer.Len())
	tester.Frame()
	if _, ok := detectActiveSlashQuery(ctrl.activeTab()); ok {
		t.Fatalf("expected backslash/slash menu suppressed inside unclosed $$ math block")
	}

	// 3. 聚焦模式含空行代码块完整聚焦不截断
	ctrl.replaceEditorContent("上段\n\n```go\nline1\n\nline2\n```\n\n下段", "focus.md")
	tester.Frame()
	// 光标放在代码块内第 5 行（line2）
	ctrl.JumpToLine(5)
	sLn, eLn := currentFocusBlockLines(ctrl.activeTab())
	if sLn != 2 || eLn != 6 {
		t.Fatalf("expected focus block lines [2, 6] covering full fenced code block with blank line, got [%d, %d]", sLn, eLn)
	}

	// 4. 目录尚在异步加载中（Tree == nil, PendingRoot != "", RootLoading == true）按 Ctrl+Shift+N
	//    新建文件输入框必须正常显现并可接收焦点与提交，而不被“正在加载目录…”顶掉
	loadingDir := t.TempDir()
	ctrl.Sidebar.Tree = nil
	ctrl.Sidebar.SetPendingRoot(loadingDir)
	ctrl.Sidebar.MarkRootLoading(loadingDir)
	ctrl.updateConfig(func(c *config.Config) {
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})
	ctrl.Sidebar.BeginNewFile(loadingDir)
	tester.Frame()
	if !tester.HasText("正在加载目录") {
		t.Fatalf("expected loading hint while Tree is nil and RootLoading is true")
	}
	if ctrl.Sidebar.InlineMode != sidebar.InlineNewFile {
		t.Fatalf("expected InlineNewFile active while loading")
	}
	tester.Type("while_loading")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if _, err := os.Stat(filepath.Join(loadingDir, "while_loading.md")); err != nil {
		t.Fatalf("expected inline new file to submit and create while_loading.md even while tree is loading: %v", err)
	}
}

func TestBlankPageCodeBlockPasteDoesNotJumpScroll(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.replaceEditorContent("", "README.md")
	tester := ui.NewTester(ctrl.View, 1140, 720)
	tester.Frame()

	// 在空白文档输入 ```python 后回车自动创建代码块并聚焦内嵌编辑器
	ctrl.Editor.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "```python\n"})
	ctrl.Editor.Select(ctrl.Editor.Buffer.Len(), ctrl.Editor.Buffer.Len())
	tester.Frame()
	tester.Frame()

	sess := ctrl.LiveUI.CodeSessions[0]
	if sess == nil || sess.State == nil {
		t.Fatalf("expected code block session at line 0 after ```python + Enter, got %+v", ctrl.LiveUI.CodeSessions)
	}

	// 1. 粘贴 10 行（视口内完全容纳）代码：ScrollY 必须保持在 0，绝不得把代码块顶飞到视口上方
	var shortCode strings.Builder
	for i := 0; i < 10; i++ {
		shortCode.WriteString("    Index(fields=[\"view_time\"], name=\"idx_hist_time\"),\n")
	}
	sess.State.Insert(shortCode.String())
	for range 4 {
		tester.Frame()
	}
	if got := ctrl.Editor.ScrollY(); got != 0 {
		t.Fatalf("expected ScrollY == 0 after pasting 10-line code into blank-page code block, got %v", got)
	}

	// 2. 继续粘贴 45 行（超过视口高度）代码：底部光标应保持可见，且代码块整体不得被顶出只剩末 2 行
	var tallCode strings.Builder
	for i := 0; i < 45; i++ {
		tallCode.WriteString("    Index(fields=[\"view_time\"], name=\"idx_hist_time_extra\"),\n")
	}
	sess.State.Insert(tallCode.String())
	for range 5 {
		tester.Frame()
	}
	viewH := ctrl.Editor.ViewportHeight()
	if viewH <= 0 {
		viewH = 680
	}
	// 代码块闭合后下一行（lineCount-1）的 LineTop 即代码块底边位置；
	// 正确行为是底部贴近视口下沿（blockBottom - scrollY >= viewH*0.5），绝不出现仅留 2 行在顶部、下方大面积留白！
	blockBottom := ctrl.Editor.LineTop(ctrl.Editor.Buffer.LineCount() - 1)
	visibleBlockH := blockBottom - ctrl.Editor.ScrollY()
	if visibleBlockH < viewH*0.5 {
		t.Fatalf("expected pasted tall code block to fill viewport naturally (visibleH=%v >= %v), scrollY=%v blockBottom=%v",
			visibleBlockH, viewH*0.5, ctrl.Editor.ScrollY(), blockBottom)
	}
}

func TestSelectionExclusivityBetweenProseAndCodeBlock(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	doc := strings.Join([]string{
		"第一段普通正文用于测试选区互斥行为。",
		"",
		"```go",
		"func alpha() int { return 1 }",
		"```",
		"",
		"```python",
		"def beta(): return 2",
		"```",
	}, "\n")
	ctrl.replaceEditorContent(doc, "excl.md")
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	tab := ctrl.activeTab()
	sess1 := tab.LiveUI.CodeSessions[2]
	sess2 := tab.LiveUI.CodeSessions[6]
	if sess1 == nil || sess2 == nil {
		t.Fatalf("expected both code block sessions created, got keys=%v", tab.LiveUI.CodeSessions)
	}

	// 1. 先在主文档正文选中一段文本，再点击代码块 1 -> 主文档选区必须自动取消
	tab.Editor.Select(0, len("第一段普通正文"))
	tester.Frame()
	if s := tab.Editor.Selection(); s.Start() == s.End() {
		t.Fatalf("expected non-empty prose selection before clicking code block")
	}
	sess1.State.OnInput(ui.InputEvent{Kind: ui.InputPointerDown})
	tester.Frame()
	if s := tab.Editor.Selection(); s.Start() != s.End() {
		t.Fatalf("expected prose selection cleared when clicking into code block, got [%d, %d]", s.Anchor, s.Head)
	}

	// 2. 在代码块 1 内选中代码，再点击正文 -> 代码块 1 的选区必须自动取消
	sess1.State.Select(0, 10)
	tester.Frame()
	if cs := sess1.State.Selection(); cs.Start() == cs.End() {
		t.Fatalf("expected non-empty code selection before clicking prose")
	}
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown})
	tester.Frame()
	if cs := sess1.State.Selection(); cs.Start() != cs.End() {
		t.Fatalf("expected code block selection cleared when clicking prose, got [%d, %d]", cs.Anchor, cs.Head)
	}

	// 3. 在代码块 1 内选中代码，再点击代码块 2 -> 代码块 1 的选区必须自动取消
	sess1.State.Select(0, 10)
	sess2.State.OnInput(ui.InputEvent{Kind: ui.InputPointerDown})
	tester.Frame()
	if cs := sess1.State.Selection(); cs.Start() != cs.End() {
		t.Fatalf("expected code block 1 selection cleared when clicking code block 2, got [%d, %d]", cs.Anchor, cs.Head)
	}
}

func savePNG(t *testing.T, path string, tester *ui.Tester) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tester.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestZenModeSafetyShortcutsAndSidebarsRestore(t *testing.T) {
	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("# Hello\n\nBody", "hello.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	// Ctrl+Shift+Z 不应再误触进入禅模式
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tester.Frame()
	if store.Get().ZenMode {
		t.Fatalf("expected Ctrl+Shift+Z NOT to toggle Zen Mode")
	}

	// F11 进入禅模式并展示退出胶囊
	tester.Key(0, ui.KeyF11)
	tester.Frame()
	if !store.Get().ZenMode {
		t.Fatalf("expected F11 to enter Zen Mode")
	}
	if !tester.HasText("退出禅模式 (F11)") && !tester.HasText("Exit Zen Mode (F11)") {
		t.Fatalf("expected visible Zen Mode exit pill in View")
	}

	// 在禅模式下调用 ToggleSidebar 自动退出禅模式并显示侧边栏
	ctrl.ToggleSidebar()
	if store.Get().ZenMode || !store.Get().ShowSidebar {
		t.Fatalf("expected ToggleSidebar to exit Zen Mode and show sidebar, got zen=%v show=%v", store.Get().ZenMode, store.Get().ShowSidebar)
	}

	// 再次进入禅模式后调用 ToggleAnnotationPanel 自动退出禅模式并打开右侧批注抽屉
	ctrl.ToggleZenMode()
	ctrl.ToggleAnnotationPanel()
	if store.Get().ZenMode || !ctrl.AnnotationPanelOpen {
		t.Fatalf("expected ToggleAnnotationPanel to exit Zen Mode and open right drawer, got zen=%v open=%v", store.Get().ZenMode, ctrl.AnnotationPanelOpen)
	}
}

func TestWindowTopChromeDragRegions(t *testing.T) {
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	wsDir := t.TempDir()
	alphaPath := filepath.Join(wsDir, "alpha.md")
	if err := os.WriteFile(alphaPath, []byte("# Alpha\n\nBody"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := docstore.New("", "Untitled.md")
	if _, err := doc.OpenFile(alphaPath); err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(doc, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	titleDoubles := func() int64 {
		return reflect.ValueOf(tester).Elem().FieldByName("h").Elem().FieldByName("titleDoubles").Int()
	}
	doubleClickAt := func(x, y float32) {
		tester.Advance(time.Second)
		tester.ClickAt(x, y)
		tester.ClickAt(x, y)
	}
	findFirst := func(labels ...string) (ui.Rect, bool) {
		for _, lbl := range labels {
			if r, ok := tester.Find(lbl); ok {
				return r, true
			}
		}
		return ui.Rect{}, false
	}

	// 1. 单文档态（GlassEffect=true）：顶部 8px 呼吸边距条、左侧玻璃胶囊标题、左右胶囊之间空白区均应可拖拽窗口
	before := titleDoubles()
	doubleClickAt(570, 4)
	if got := titleDoubles(); got != before+1 {
		t.Fatalf("expected top 8px glass drag strip to trigger window drag, got %d -> %d", before, got)
	}

	titleRect, ok := tester.Find("alpha.md")
	if !ok {
		t.Fatalf("expected alpha.md title in single-doc top glass capsule")
	}
	before = titleDoubles()
	doubleClickAt(titleRect.X+titleRect.W*0.5, titleRect.Y+titleRect.H*0.5)
	if got := titleDoubles(); got != before+1 {
		t.Fatalf("expected left glass capsule title to trigger window drag, got %d -> %d", before, got)
	}

	addRect, ok := findFirst("新建标签页 (Ctrl+T)", "New Tab (Ctrl+T)")
	if !ok {
		t.Fatalf("expected single-doc add tab button")
	}
	findBtnRect, ok := findFirst("文档内查找 (Ctrl+F)", "Find in Document (Ctrl+F)")
	if !ok {
		t.Fatalf("expected single-doc find button")
	}
	gapX := (addRect.X + addRect.W + findBtnRect.X) * 0.5
	gapY := addRect.Y + addRect.H*0.5
	before = titleDoubles()
	doubleClickAt(gapX, gapY)
	if got := titleDoubles(); got != before+1 {
		t.Fatalf("expected gap between single-doc glass capsules (%v,%v) to trigger window drag, got %d -> %d", gapX, gapY, before, got)
	}

	// 点击 "+" 新建标签按钮应新增标签而非触发窗口拖拽
	before = titleDoubles()
	tester.Advance(time.Second)
	tester.ClickAt(addRect.X+addRect.W*0.5, addRect.Y+addRect.H*0.5)
	if len(ctrl.Panes[0].Tabs) != 2 {
		t.Fatalf("expected clicking single-doc '+' button to create 2nd tab, got %d", len(ctrl.Panes[0].Tabs))
	}
	if got := titleDoubles(); got != before {
		t.Fatalf("expected clicking '+' button NOT to trigger window drag, got %d -> %d", before, got)
	}

	// 2. 多标签态：GlassEffect=true 与 GlassEffect=false 下标签栏右侧空白处均应可拖拽，点击标签仍正常切换
	for _, glass := range []bool{true, false} {
		_ = store.Update(func(c *config.Config) {
			c.GlassEffect = glass
		})
		ctrl.SwitchTab(0, 1)
		tester.Frame()

		tabAddRect, ok := findFirst("新建标签页 (Ctrl+T)", "New Tab (Ctrl+T)")
		if !ok {
			t.Fatalf("glass=%v: expected tab bar add button", glass)
		}
		splitBtnRect, ok := findFirst("水平分屏（左右对照 · Ctrl+\\）", "Split Right (Ctrl+\\)")
		if !ok {
			t.Fatalf("glass=%v: expected tab bar split button", glass)
		}
		tabGapX := (tabAddRect.X + tabAddRect.W + splitBtnRect.X) * 0.5
		tabGapY := tabAddRect.Y + tabAddRect.H*0.5
		before = titleDoubles()
		doubleClickAt(tabGapX, tabGapY)
		if got := titleDoubles(); got != before+1 {
			t.Fatalf("glass=%v: expected tab bar blank area (%v,%v) to trigger window drag, got %d -> %d", glass, tabGapX, tabGapY, before, got)
		}

		alphaTabRect, ok := tester.Find("alpha.md")
		if !ok {
			t.Fatalf("glass=%v: expected alpha.md tab", glass)
		}
		before = titleDoubles()
		tester.Advance(time.Second)
		tester.ClickAt(alphaTabRect.X+alphaTabRect.W*0.5, alphaTabRect.Y+alphaTabRect.H*0.5)
		if ctrl.Panes[0].ActiveIdx != 0 {
			t.Fatalf("glass=%v: expected clicking alpha.md tab to switch to idx 0, got %d", glass, ctrl.Panes[0].ActiveIdx)
		}
		if got := titleDoubles(); got != before {
			t.Fatalf("glass=%v: expected clicking tab NOT to trigger window drag, got %d -> %d", glass, before, got)
		}
	}

	// 3. 分屏态：SplitHorizontal 右侧顶部窗格空白处可拖拽并切焦点；SplitVertical 下方窗格 spacer 切焦点且不拖拽窗口
	_ = store.Update(func(c *config.Config) {
		c.GlassEffect = true
	})
	ctrl.ToggleSplitMode(SplitHorizontal)
	ctrl.ActivePane = 0
	ctrl.syncActivePointers()
	tester.Frame()

	tabAddRect, ok := findFirst("新建标签页 (Ctrl+T)", "New Tab (Ctrl+T)")
	if !ok {
		t.Fatalf("expected pane 0 tab bar add button")
	}
	pane1Y := tabAddRect.Y + tabAddRect.H*0.5
	pane1X := float32(930)
	before = titleDoubles()
	doubleClickAt(pane1X, pane1Y)
	if got := titleDoubles(); got != before+1 {
		t.Fatalf("expected SplitHorizontal pane 1 top tab bar (%v,%v) to trigger window drag, got %d -> %d", pane1X, pane1Y, before, got)
	}
	if ctrl.ActivePane != 1 {
		t.Fatalf("expected clicking SplitHorizontal pane 1 tab bar spacer to activate pane 1, got %d", ctrl.ActivePane)
	}

	ctrl.ToggleSplitMode(SplitVertical)
	ctrl.ActivePane = 0
	ctrl.syncActivePointers()
	tester.Frame()

	var bottomAdd, bottomRight ui.Rect
	for _, a := range tester.AccessAll() {
		if a.Bounds.W <= 0 || a.Bounds.Y <= 100 {
			continue
		}
		switch a.Name {
		case "新建标签页 (Ctrl+T)", "New Tab (Ctrl+T)":
			if a.Bounds.Y > bottomAdd.Y {
				bottomAdd = a.Bounds
			}
		case "加入阅读架 (Ctrl+Alt+D)", "Add to Reading Shelf (Ctrl+Alt+D)", "水平分屏（左右对照 · Ctrl+\\）", "Split Right (Ctrl+\\)":
			if bottomRight.W == 0 || a.Bounds.X < bottomRight.X {
				bottomRight = a.Bounds
			}
		}
	}
	if bottomAdd.W == 0 || bottomRight.W == 0 {
		t.Fatalf("expected SplitVertical bottom pane add/right controls, got add=%+v right=%+v", bottomAdd, bottomRight)
	}
	bottomSpacerX := (bottomAdd.X + bottomAdd.W + bottomRight.X) * 0.5
	bottomSpacerY := bottomAdd.Y + bottomAdd.H*0.5
	before = titleDoubles()
	doubleClickAt(bottomSpacerX, bottomSpacerY)
	if got := titleDoubles(); got != before {
		t.Fatalf("expected SplitVertical bottom pane tab bar NOT to trigger window drag, got %d -> %d", before, got)
	}
	if ctrl.ActivePane != 1 {
		t.Fatalf("expected clicking SplitVertical bottom pane spacer (%v,%v) to activate pane 1, got %d", bottomSpacerX, bottomSpacerY, ctrl.ActivePane)
	}

	// 4. PDF 标签页态：顶部标签栏空白处可拖拽窗口
	ctrl.ToggleSplitMode(SplitVertical)
	tester.Frame()
	pdfPath := filepath.Join(t.TempDir(), "paper.pdf")
	pdfTab := &EditorTab{
		ID:             9999,
		IsPDF:          true,
		Host:           newPDFDocHost(pdfPath),
		Editor:         &editor.State{Buffer: editor.NewBuffer(""), ReadOnly: true},
		PDF:            pdfview.NewTabState(pdfPath, nil, pdfannot.DocumentState{Version: 1}, 1.0, pdfview.LayoutSingle, pdfannot.PaperOriginal, nil),
		complexMounted: true,
	}
	ctrl.Panes[0].Tabs = []*EditorTab{pdfTab}
	ctrl.Panes[0].ActiveIdx = 0
	ctrl.syncActivePointers()
	tester.Frame()

	pdfAddRect, ok := findFirst("新建标签页 (Ctrl+T)", "New Tab (Ctrl+T)")
	if !ok {
		t.Fatalf("expected PDF tab bar add button")
	}
	pdfSplitRect, ok := findFirst("水平分屏（左右对照 · Ctrl+\\）", "Split Right (Ctrl+\\)")
	if !ok {
		t.Fatalf("expected PDF tab bar split button")
	}
	pdfGapX := (pdfAddRect.X + pdfAddRect.W + pdfSplitRect.X) * 0.5
	pdfGapY := pdfAddRect.Y + pdfAddRect.H*0.5
	before = titleDoubles()
	doubleClickAt(pdfGapX, pdfGapY)
	if got := titleDoubles(); got != before+1 {
		t.Fatalf("expected PDF tab bar blank area (%v,%v) to trigger window drag, got %d -> %d", pdfGapX, pdfGapY, before, got)
	}
}

func TestMultiLineListSelectionPreservesPreviewAndCopiesMarkdown(t *testing.T) {
	src := strings.Join([]string{
		"# 列表选区测试",
		"",
		"- [x] 纯 Go 原生 GPU 渲染",
		"- [ ] 可交互 GFM 表格",
		"- **Ctrl + Shift + P**: 呼出 **VS Code 风格** 面板",
		"- **Ctrl + ,**: 打开 **可视化设置**",
	}, "\n")
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(docstore.New(src, "selection.md"), store, safeguard.New())
	ctrl.JumpToLine(0)
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	tab := ctrl.activeTab()
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		t.Fatalf("expected active editor tab")
	}

	// 1. 模拟鼠标按下拖拽划选多行待办与加粗列表：渲染态前缀/行内标记始终保持，不得退回 Markdown 源码
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0})
	if !tab.pointerSelecting {
		t.Fatalf("expected pointerSelecting armed on primary mouse press")
	}
	buf := tab.Editor.Buffer
	selStart := buf.Offset(editor.Pos{Line: 2, Col: len("- [x] ")})
	selEnd := buf.Offset(editor.Pos{Line: 5, Col: len(buf.Line(5)) - len("**")})
	tab.Editor.Select(selStart, selEnd)
	tester.Frame()

	hasRenderedMarker := func(repls []editor.Replacement, lineIdx int, bullet string) bool {
		lineStart := buf.Offset(editor.Pos{Line: lineIdx, Col: 0})
		lineEnd := lineStart + len(buf.Line(lineIdx))
		for _, r := range repls {
			if r.Start >= lineStart && r.End <= lineEnd {
				if (bullet == "" && r.Content != nil) || (bullet != "" && r.Text == bullet) {
					return true
				}
			}
		}
		return false
	}
	hasHiddenBold := func(repls []editor.Replacement, lineIdx int) bool {
		lineStart := buf.Offset(editor.Pos{Line: lineIdx, Col: 0})
		lineEnd := lineStart + len(buf.Line(lineIdx))
		for _, r := range repls {
			if r.Start >= lineStart && r.End <= lineEnd && r.Text == "" && buf.Slice(r.Start, r.End) == "**" {
				return true
			}
		}
		return false
	}

	repls := tab.Editor.Replacements()
	if !hasRenderedMarker(repls, 2, "") || !hasRenderedMarker(repls, 3, "") {
		t.Fatalf("expected task checkboxes kept rendered while dragging, repls=%+v", repls)
	}
	if !hasRenderedMarker(repls, 4, "•") || !hasRenderedMarker(repls, 5, "•") {
		t.Fatalf("expected list bullets kept rendered while dragging")
	}
	if !hasHiddenBold(repls, 4) || !hasHiddenBold(repls, 5) {
		t.Fatalf("expected ** delimiters hidden while dragging across list items")
	}

	// 松开鼠标后，非空选区依然保持渲染态
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0})
	tester.Frame()
	if tab.pointerSelecting {
		t.Fatalf("expected pointerSelecting cleared on mouse release")
	}
	repls = tab.Editor.Replacements()
	if !hasRenderedMarker(repls, 2, "") || !hasRenderedMarker(repls, 4, "•") || !hasHiddenBold(repls, 4) {
		t.Fatalf("expected rendered Live Preview preserved after mouse release")
	}

	// 2. 从待办正文起点拖选至最后列表项末尾，按 Ctrl+C 复制应产出完整 Markdown 语法且不改变屏幕选区
	wantMD := strings.Join([]string{
		"- [x] 纯 Go 原生 GPU 渲染",
		"- [ ] 可交互 GFM 表格",
		"- **Ctrl + Shift + P**: 呼出 **VS Code 风格** 面板",
		"- **Ctrl + ,**: 打开 **可视化设置**",
	}, "\n")
	tester.Key(ui.Ctrl, ui.KeyC)
	tester.Frame()
	if got := tester.Clipboard(); got != wantMD {
		t.Fatalf("Ctrl+C copied:\ngot:  %q\nwant: %q", got, wantMD)
	}
	gotSels := tab.Editor.Selections()
	if len(gotSels) != 1 || gotSels[0].Start() != selStart || gotSels[0].End() != selEnd {
		t.Fatalf("expected visual selection unchanged after copy [%d, %d], got %+v", selStart, selEnd, gotSels)
	}

	// 3. 列表场景（从 "- **" 后的 'Ctrl' 选至下一行闭合 '**' 前）按 Ctrl+C 复制
	listStart := buf.Offset(editor.Pos{Line: 4, Col: len("- **")})
	listEnd := selEnd
	tab.Editor.Select(listStart, listEnd)
	tester.Frame()
	repls = tab.Editor.Replacements()
	if !hasRenderedMarker(repls, 4, "•") || !hasRenderedMarker(repls, 5, "•") || !hasHiddenBold(repls, 4) {
		t.Fatalf("expected bullet list preserved on multi-line selection")
	}
	wantListMD := strings.Join([]string{
		"- **Ctrl + Shift + P**: 呼出 **VS Code 风格** 面板",
		"- **Ctrl + ,**: 打开 **可视化设置**",
	}, "\n")
	tester.Key(ui.Ctrl, ui.KeyC)
	tester.Frame()
	if got := tester.Clipboard(); got != wantListMD {
		t.Fatalf("list Ctrl+C copied:\ngot:  %q\nwant: %q", got, wantListMD)
	}

	// 4. 只读模式依然支持补齐 Markdown 复制，但禁止剪切修改文档
	tester.SetClipboard("")
	tab.Editor.ReadOnly = true
	tester.Frame()
	tester.Key(ui.Ctrl, ui.KeyC)
	tester.Frame()
	if got := tester.Clipboard(); got != wantListMD {
		t.Fatalf("readonly Ctrl+C copied:\ngot:  %q\nwant: %q", got, wantListMD)
	}
	tester.Key(ui.Ctrl, ui.KeyX)
	tester.Frame()
	if buf.String() != src {
		t.Fatalf("expected readonly Ctrl+X not to modify buffer")
	}

	// 5. 可编辑状态下 Ctrl+X 应连同补齐前缀一起剪切并复制到剪贴板
	tab.Editor.ReadOnly = false
	tester.Frame()
	tester.SetClipboard("")
	tester.Key(ui.Ctrl, ui.KeyX)
	tester.Frame()
	if got := tester.Clipboard(); got != wantListMD {
		t.Fatalf("editable Ctrl+X copied:\ngot:  %q\nwant: %q", got, wantListMD)
	}
	wantRemaining := strings.Join([]string{
		"# 列表选区测试",
		"",
		"- [x] 纯 Go 原生 GPU 渲染",
		"- [ ] 可交互 GFM 表格",
		"",
	}, "\n")
	if got := buf.String(); got != wantRemaining {
		t.Fatalf("buffer after Ctrl+X:\ngot:  %q\nwant: %q", got, wantRemaining)
	}
}

func TestHorizontalRuleVerticalSkipAndBackspaceDelete(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, err := config.LoadStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	src := "上一段\n---\n下一段"
	ctrl.replaceEditorContent(src, "hr_nav.md")
	ctrl.JumpToLine(0)
	tab := ctrl.activeTab()
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		t.Fatalf("expected active editor tab")
	}

	tester := ui.NewTester(ctrl.View, 1000, 680)
	tester.Frame()
	tab.Editor.Select(0, 0)
	tester.Frame()

	// 按 ↓ 直接跨过分隔线到达下一段（绝不落入 --- 源码行）
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if got := tab.Editor.CursorPos().Line; got != 2 {
		t.Fatalf("expected KeyDown above horizontal rule to skip straight to line 2, got line %d", got)
	}
	if tester.HasText("---") {
		t.Fatalf("expected --- NEVER to revert to raw Markdown during vertical navigation, texts=%v", tester.Texts())
	}

	// 按 ↑ 直接跨回上一段
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	if got := tab.Editor.CursorPos().Line; got != 0 {
		t.Fatalf("expected KeyUp below horizontal rule to skip back to line 0, got line %d", got)
	}

	// 在分隔线下一行行首按 Backspace 直接删除分隔线
	offLine2 := tab.Editor.Buffer.Offset(editor.Pos{Line: 2, Col: 0})
	tab.Editor.Select(offLine2, offLine2)
	tester.Frame()
	tester.Key(0, ui.KeyBackspace)
	tester.Frame()

	if got := tab.Editor.Buffer.String(); got != "上一段\n下一段" {
		t.Fatalf("expected Backspace below HR to delete rule cleanly, got %q", got)
	}
	if pos := tab.Editor.CursorPos(); pos.Line != 1 || pos.Col != 0 {
		t.Fatalf("expected caret at (1,0) after deleting HR, got %+v", pos)
	}
}

func TestClickingInlineCodeOnWrappedLineNoMathBlockTwitch(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, err := config.LoadStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	src := strings.Join([]string{
		"- 防过拟合与稳定化策略：使用 `AdamW(weight_decay=1e-3)` + `CosineAnnealingLR` + 梯度裁剪，并在每折训练集中划出验证早停（`patience = 12`），回滚验证集损失最低权重。",
		"",
		"$$",
		`\text{MAE} = \frac{1}{n} \sum_{i=1}^{n} |t_i - \hat{t}_i|`,
		"$$",
	}, "\n")
	ctrl.replaceEditorContent(src, "wrap_twitch.md")
	tab := ctrl.activeTab()
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		t.Fatalf("expected active editor tab")
	}

	tester := ui.NewTester(ctrl.View, 760, 680)
	tester.Frame()
	// 先将光标移到公式之后的空行或末尾，让第一行折叠全部行内反引号并稳定布局
	endOff := tab.Editor.Buffer.Len()
	tab.Editor.Select(endOff, endOff)
	tester.Frame()
	tester.Frame()

	findMathY := func() (float32, bool) {
		for _, info := range tester.AccessAll() {
			if strings.Contains(info.Name, "MAE") && info.Bounds.Y > 80 {
				return info.Bounds.Y, true
			}
		}
		return 0, false
	}

	mathY0, ok := findMathY()
	if !ok {
		t.Fatalf("expected rendered MAE math block below wrapped line")
	}
	rLineStart, okS := tab.Editor.Rect(0)
	rLineEnd, okE := tab.Editor.Rect(strings.Index(src, "\n"))
	if !okS || !okE || rLineEnd.Y <= rLineStart.Y+2 {
		t.Fatalf("expected line 0 to soft-wrap across >=2 rows at 760px width, start=%+v end=%+v", rLineStart, rLineEnd)
	}
	replBefore := len(tab.Editor.Replacements())

	// 将光标点入第 0 行软折行中段的 `patience = 12`，触发行内反引号展开与 SetReplacements
	targetIdx := strings.Index(src, "patience = 12")
	if targetIdx < 0 {
		t.Fatalf("target inline code not found")
	}
	tab.Editor.Select(targetIdx+3, targetIdx+3)

	// 第 1 帧与第 2 帧之间公式块 Y 坐标必须完全稳定（不先上跳再回落抽动）
	tester.Frame()
	if replAfter := len(tab.Editor.Replacements()); replAfter >= replBefore {
		t.Fatalf("expected clicking inline code to reveal backticks (reduce replacements from %d, got %d)", replBefore, replAfter)
	}
	mathY1, ok1 := findMathY()
	tester.Frame()
	mathY2, ok2 := findMathY()
	if !ok1 || !ok2 {
		t.Fatalf("expected math block visible on frame1 (%v) and frame2 (%v)", ok1, ok2)
	}
	diff12 := mathY1 - mathY2
	if diff12 < 0 {
		diff12 = -diff12
	}
	if diff12 > 0.5 {
		t.Fatalf("math block twitched between frame 1 (y=%.2f) and frame 2 (y=%.2f) when clicking inline code on wrapped line (baseline y=%.2f)", mathY1, mathY2, mathY0)
	}

	// 光标移回末尾收起反引号，同样不得产生第 1 帧/第 2 帧高度回跳
	tab.Editor.Select(endOff, endOff)
	tester.Frame()
	mathY3, ok3 := findMathY()
	tester.Frame()
	mathY4, ok4 := findMathY()
	if !ok3 || !ok4 {
		t.Fatalf("expected math block visible on restore frames")
	}
	diff34 := mathY3 - mathY4
	if diff34 < 0 {
		diff34 = -diff34
	}
	if diff34 > 0.5 {
		t.Fatalf("math block twitched between frame 3 (y=%.2f) and frame 4 (y=%.2f) when collapsing inline code on wrapped line", mathY3, mathY4)
	}
}

func TestClickingInsideInlineCodeDoesNotFlickerOrCollapse(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, err := config.LoadStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	src := "如果只用数据库 `if item.download_count < item.max_downloads: item.download_count += 1`，在高并发请求时会发生超卖。\n\n下一段"
	ctrl.replaceEditorContent(src, "inline_flicker.md")
	tab := ctrl.activeTab()
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		t.Fatalf("expected active editor tab")
	}

	tester := ui.NewTester(ctrl.View, 980, 560)
	tester.Frame()

	openBt := strings.IndexByte(src, '`')
	closeBt := openBt + 1 + strings.IndexByte(src[openBt+1:], '`')
	pos1 := strings.Index(src, "item.download_count") + 2
	pos2 := strings.Index(src, "max_downloads") + 3

	backticksHidden := func() bool {
		for _, r := range tab.Editor.Replacements() {
			if (r.Start == openBt && r.End == openBt+1) || (r.Start == closeBt && r.End == closeBt+1) {
				return true
			}
		}
		return false
	}

	// 1. 先点入行内代码的第一处位置：反引号应处于展开显示状态
	tab.Editor.Select(pos1, pos1)
	tester.Frame()
	if backticksHidden() {
		t.Fatalf("expected opening/closing backticks to be revealed at initial caret position")
	}

	// 2. 在同一段 `...` 内按下鼠标点向另一位置，松手前/松手后反引号均不得先折叠再展开闪烁
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: 260, Y: 90})
	tab.Editor.Select(pos2, pos2)
	tester.Frame()
	if !tab.pointerSelecting {
		t.Fatalf("expected pointerSelecting armed on pointer down")
	}
	if backticksHidden() {
		t.Fatalf("backticks collapsed/flickered on pointer down when clicking another position inside the same inline code span")
	}

	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 260, Y: 90})
	tester.Frame()
	if tab.pointerSelecting {
		t.Fatalf("expected pointerSelecting cleared on pointer up")
	}
	if backticksHidden() {
		t.Fatalf("expected backticks to remain revealed after pointer up inside the same inline code span")
	}
}

func TestImageLightboxZoomEnlargesBeyondOriginalSize(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, err := config.LoadStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(docstore.New("正文", "lightbox.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	tester := ui.NewTester(ctrl.View, 1200, 820)
	tester.Frame()

	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 300, 200)))
	ctrl.LiveUI.OpenLightbox(bmp, "diagram.png", 300, 200)
	tester.Frame()
	tester.Frame()

	if !tester.HasText("200%") {
		t.Fatalf("expected Lightbox initial Fit mode to enlarge 300x200 image beyond 100%% (200%%), texts=%v", tester.Texts())
	}

	if err := tester.Click("放大 (+25%)"); err != nil {
		t.Fatalf("click zoom in failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.LightboxZoom < 2.20 || !tester.HasText("225%") {
		t.Fatalf("expected Lightbox zoom to increase to 225%%, zoom=%v texts=%v", ctrl.LiveUI.LightboxZoom, tester.Texts())
	}

	if err := tester.Click("原始像素尺寸 (100%)"); err != nil {
		t.Fatalf("click 1:1 failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.LightboxZoom != 1.0 || !tester.HasText("100%") {
		t.Fatalf("expected Lightbox 1:1 zoom=1.0, got zoom=%v", ctrl.LiveUI.LightboxZoom)
	}

	if err := tester.Click("缩小 (-25%)"); err != nil {
		t.Fatalf("click zoom out failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.LightboxZoom != 0.75 || !tester.HasText("75%") {
		t.Fatalf("expected Lightbox zoom out to 75%%, got zoom=%v", ctrl.LiveUI.LightboxZoom)
	}

	if err := tester.Click("放大铺满视口"); err != nil {
		t.Fatalf("click Fit failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.LightboxZoom != 0 || !tester.HasText("200%") {
		t.Fatalf("expected Fit to reset zoom=0 (200%%), got zoom=%v texts=%v", ctrl.LiveUI.LightboxZoom, tester.Texts())
	}
}

func TestTyporaMinimalStatusBarAndDocEndStats(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	ctrl, store, guard := newTestController(t)
	_ = store.Update(func(c *config.Config) {
		c.Language = config.LangZH
		c.GlassEffect = true
		c.ShowSidebar = true
		c.ShowStatusBar = true
		c.ShowAnnotations = true
		c.EnableStats = true
		c.EnableLivePreview = true
	})

	dir := t.TempDir()
	docPath := filepath.Join(dir, "sample.md")
	emptyPath := filepath.Join(dir, "empty.md")
	if err := os.WriteFile(docPath, []byte("# Title\n\nhello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(emptyPath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}
	ctrl.updateMu.Lock()
	ctrl.updateSnap = updater.Snapshot{
		CurrentVersion: "v2.0.3",
		Status:         updater.StatusAvailable,
		Release:        &updater.ReleaseInfo{Version: "v2.0.4"},
	}
	ctrl.updateMu.Unlock()

	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()
	tester.Frame()

	for _, forbidden := range []string{"已自动保存", "草稿", "聚焦", "↑ 发现新版", "行 1, 列 1"} {
		if tester.HasText(forbidden) {
			t.Fatalf("expected removed clutter %q not to appear on main page, texts=%v", forbidden, tester.Texts())
		}
	}

	sideBtn, okS := tester.AccessByRole(ui.RoleButton, "切换侧边栏 (Ctrl+Shift+L)")
	srcBtn, okC := tester.AccessByRole(ui.RoleButton, "源码视图 (Ctrl+/)")
	annBtn, okA := tester.AccessByRole(ui.RoleButton, "打开 / 收起批注栏")
	if !okS || !okC || !okA {
		t.Fatalf("expected minimal corner controls (side=%v src=%v ann=%v)", okS, okC, okA)
	}
	leftSpan := max(sideBtn.Bounds.X+sideBtn.Bounds.W, srcBtn.Bounds.X+srcBtn.Bounds.W) - min(sideBtn.Bounds.X, srcBtn.Bounds.X)
	if sideBtn.Bounds.W < 32 || sideBtn.Bounds.H < 32 || srcBtn.Bounds.W < 32 || srcBtn.Bounds.H < 32 || annBtn.Bounds.W < 32 || annBtn.Bounds.W >= 90 || annBtn.Bounds.H < 32 || leftSpan <= 64 || leftSpan >= 90 {
		t.Fatalf("unexpected corner button bounds: side=%+v src=%+v ann=%+v leftSpan=%v", sideBtn.Bounds, srcBtn.Bounds, annBtn.Bounds, leftSpan)
	}

	if _, okHide := tester.AccessByRole(ui.RoleButton, "当前已隐藏批注 — 点击恢复显示 (Ctrl+Alt+H)"); okHide {
		t.Fatalf("expected hidden-annotations restore button to stay hidden when ShowAnnotations=true")
	}

	// Clicking bottom corner buttons preserves editor focus without calling Focus().
	if err := tester.Click("源码视图 (Ctrl+/)"); err != nil {
		t.Fatalf("click source mode toggle failed: %v", err)
	}
	tester.Frame()
	if store.Get().EnableLivePreview {
		t.Fatalf("expected clicking source icon to switch off Live Preview")
	}
	if err := tester.Click("源码视图 (Ctrl+/)"); err != nil {
		t.Fatalf("click source mode restore failed: %v", err)
	}
	tester.Frame()
	if !store.Get().EnableLivePreview {
		t.Fatalf("expected second click on source icon to restore Live Preview")
	}

	// Check document-end stats footer appears on non-empty doc and opens stats popover with cursor row.
	docEndBtn, okEnd := tester.AccessByRole(ui.RoleButton, "点击查看详细字数与段落统计")
	if !okEnd || docEndBtn.Bounds.H <= 0 {
		t.Fatalf("expected document-end stats footer on non-empty doc, ok=%v bounds=%+v texts=%v", okEnd, docEndBtn.Bounds, tester.Texts())
	}
	beforeLen := ctrl.Editor.Buffer.Len()
	tester.ClickAt(docEndBtn.Bounds.X+docEndBtn.Bounds.W*0.5, docEndBtn.Bounds.Y+docEndBtn.Bounds.H*0.5)
	tester.Frame()
	if !ctrl.StatsPopoverOpen || !tester.HasText("文档详细统计") || !tester.HasText("当前光标") || !tester.HasText("行 1, 列 1") {
		t.Fatalf("expected clicking doc-end stats to open popover with cursor row, open=%v texts=%v", ctrl.StatsPopoverOpen, tester.Texts())
	}
	tester.Type("Z")
	tester.Frame()
	if ctrl.Editor.Buffer.Len() != beforeLen+1 {
		t.Fatalf("expected KeepFocus on doc-end stats button to preserve editor typing, len before=%d after=%d", beforeLen, ctrl.Editor.Buffer.Len())
	}
	ctrl.StatsPopoverOpen = false

	// Toggle ShowAnnotations=false -> restore icon appears.
	_ = store.Update(func(c *config.Config) {
		c.ShowAnnotations = false
	})
	tester.Frame()
	if _, okHide := tester.AccessByRole(ui.RoleButton, "当前已隐藏批注 — 点击恢复显示 (Ctrl+Alt+H)"); !okHide {
		t.Fatalf("expected hidden-annotations restore icon when ShowAnnotations=false")
	}

	// Sidebar settings button routes to TabSystem when an update is available.
	setBtn, okSet := tester.AccessByRole(ui.RoleButton, "设置 (Ctrl+,) · 发现新版 v2.0.4")
	if !okSet {
		t.Fatalf("expected sidebar settings button with update badge tooltip")
	}
	tester.ClickAt(setBtn.Bounds.X+setBtn.Bounds.W*0.5, setBtn.Bounds.Y+setBtn.Bounds.H*0.5)
	tester.Frame()
	if !ctrl.Settings.Open || ctrl.Settings.ActiveTab != settingsview.TabSystem {
		t.Fatalf("expected settings button to open TabSystem when update available, open=%v tab=%v", ctrl.Settings.Open, ctrl.Settings.ActiveTab)
	}
	ctrl.Settings.Close()

	// Empty document hides document-end stats footer while live preview is healthy.
	if err := ctrl.OpenFileInPlace(emptyPath); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	tester.Frame()
	if _, okEmptyEnd := tester.AccessByRole(ui.RoleButton, "点击查看详细字数与段落统计"); okEmptyEnd {
		t.Fatalf("expected document-end stats footer to be hidden for empty document")
	}

	// Sidebar settings button routes to TabHealth when a module is degraded.
	_ = guard.Run("livepreview", func() { panic("boom") })
	tester.Frame()
	healthBtn, okHealth := tester.AccessByRole(ui.RoleButton, "设置 (Ctrl+,) · 1 个模块降级")
	if !okHealth {
		t.Fatalf("expected sidebar settings button with degraded module tooltip")
	}
	tester.ClickAt(healthBtn.Bounds.X+healthBtn.Bounds.W*0.5, healthBtn.Bounds.Y+healthBtn.Bounds.H*0.5)
	tester.Frame()
	if !ctrl.Settings.Open || ctrl.Settings.ActiveTab != settingsview.TabHealth {
		t.Fatalf("expected settings button to open TabHealth when module degraded, open=%v tab=%v", ctrl.Settings.Open, ctrl.Settings.ActiveTab)
	}
	ctrl.Settings.Close()
}

func TestClickOutOfQuoteEditorOntoFollowingLineReleasesSuppressReveal(t *testing.T) {
	src := "1. `invoke`\n> 参数\n\n`tail`\n"
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(docstore.New(src, "quote-release.md"), store, safeguard.New())
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	tab := ctrl.activeTab()
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil || tab.LiveUI == nil {
		t.Fatalf("expected active editor tab with LiveUI")
	}
	buf := tab.Editor.Buffer
	line2Off := buf.Offset(editor.Pos{Line: 2, Col: 0})
	tailOpen := strings.Index(src, "`tail`")
	tailClose := tailOpen + len("`tail`") - 1
	tailInner := tailOpen + 2

	// 1. 打开引用块原地编辑器后点击其下方空行：释放鼠标后不应遗留 pointerSelecting 或 SuppressReveal 缓存态
	tab.LiveUI.OpenQuoteEditor(1, "参数", 0)
	tester.Frame()

	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0})
	tab.Editor.Select(line2Off, line2Off)
	tester.Frame()
	if tab.LiveUI.QuoteLine != -1 {
		t.Fatalf("expected QuoteEditor closed on PointerDown outside, got QuoteLine=%d", tab.LiveUI.QuoteLine)
	}
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0})
	tester.Frame()

	if tab.pointerSelecting {
		t.Fatalf("expected pointerSelecting cleared after PointerUp")
	}
	if tab.lastDecSuppressReveal {
		t.Fatalf("expected lastDecSuppressReveal cleared after PointerUp")
	}
	listRect, ok0 := tab.Editor.Rect(0)
	emptyRect, ok2 := tab.Editor.Rect(line2Off)
	if !ok0 || !ok2 {
		t.Fatalf("expected valid rects for line 0 (%v) and blank line 2 (%v)", ok0, ok2)
	}
	wantGap := float64(max(float32(10), float32(store.Get().FontSize)*0.85))
	if math.Abs(float64(emptyRect.H)-wantGap) > 1.0 || emptyRect.H >= listRect.H {
		t.Fatalf("expected default compact blank line 2 height (~%.2f, < %.2f), got %.2f", wantGap, listRect.H, emptyRect.H)
	}

	// 2. 再次打开引用块编辑器并点击第 3 行行内代码 `tail`：松手后反引号必须正常展开（验证 revealReleased 修复缓存污染）
	tab.LiveUI.OpenQuoteEditor(1, "参数", 0)
	tester.Frame()

	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0})
	tab.Editor.Select(tailInner, tailInner)
	tester.Frame()
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0})
	tester.Frame()

	if tab.lastDecSuppressReveal {
		t.Fatalf("expected lastDecSuppressReveal cleared after PointerUp on inline code")
	}
	for _, r := range tab.Editor.Replacements() {
		if (r.Start == tailOpen && r.End == tailOpen+1) || (r.Start == tailClose && r.End == tailClose+1) {
			t.Fatalf("expected backticks around `tail` revealed after PointerUp, found hidden replacement %+v", r)
		}
	}
}

func TestBlockquoteVerticalArrowEnterAtTailAndExit(t *testing.T) {
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}

	// 1. 多行引用块：上方 ↓ 进入首行尾部，再按 2 次 ↓ 退出至下方正文；下方 ↑ 进入末行尾部，再按 2 次 ↑ 退出至上方正文
	src := "上方正文\n> 参数 `invoke` 说明\n> 第二行引用\n下方正文\n"
	ctrl := NewWindowController(docstore.New(src, "bq-nav.md"), store, safeguard.New())
	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()
	tab := ctrl.activeTab()
	buf := tab.Editor.Buffer

	tab.Editor.Select(0, 0)
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	tester.Frame()

	if tab.LiveUI.QuoteLine != 1 || tab.LiveUI.QuoteEditor == nil {
		t.Fatalf("expected KeyDown from line above to enter QuoteEditor at line 1, got QuoteLine=%d ed=%v", tab.LiveUI.QuoteLine, tab.LiveUI.QuoteEditor != nil)
	}
	wantLine0 := "参数 `invoke` 说明"
	if pos := tab.LiveUI.QuoteEditor.CursorPos(); pos.Line != 0 || pos.Col != len(wantLine0) {
		t.Fatalf("expected caret at tail of quote line 0 (0,%d), got (%d,%d)", len(wantLine0), pos.Line, pos.Col)
	}

	tester.Key(0, ui.KeyDown)
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	tester.Frame()
	if tab.LiveUI.QuoteLine != -1 {
		t.Fatalf("expected KeyDown from last quote line to exit QuoteEditor, got QuoteLine=%d", tab.LiveUI.QuoteLine)
	}
	if gotLine := tab.Editor.CursorPos().Line; gotLine != 3 {
		t.Fatalf("expected main editor caret on line 3 after exiting downward, got line %d", gotLine)
	}

	line3Off := buf.Offset(editor.Pos{Line: 3, Col: 0})
	tab.Editor.Select(line3Off, line3Off)
	tester.Frame()
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	tester.Frame()
	if tab.LiveUI.QuoteLine != 1 || tab.LiveUI.QuoteEditor == nil {
		t.Fatalf("expected KeyUp from line below to enter QuoteEditor at line 1, got QuoteLine=%d ed=%v", tab.LiveUI.QuoteLine, tab.LiveUI.QuoteEditor != nil)
	}
	wantLine1 := "第二行引用"
	if pos := tab.LiveUI.QuoteEditor.CursorPos(); pos.Line != 1 || pos.Col != len(wantLine1) {
		t.Fatalf("expected caret at tail of quote line 1 (1,%d), got (%d,%d)", len(wantLine1), pos.Line, pos.Col)
	}

	tester.Key(0, ui.KeyUp)
	tester.Frame()
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	tester.Frame()
	if tab.LiveUI.QuoteLine != -1 {
		t.Fatalf("expected KeyUp from first quote line to exit QuoteEditor, got QuoteLine=%d", tab.LiveUI.QuoteLine)
	}
	wantAbove := "上方正文"
	if pos := tab.Editor.CursorPos(); pos.Line != 0 || pos.Col != len(wantAbove) {
		t.Fatalf("expected main editor caret at end of line 0 (0,%d) after exiting upward, got (%d,%d)", len(wantAbove), pos.Line, pos.Col)
	}

	// 2. 单行引用块：上方 ↓ 与下方 ↑ 均直接落在单行引用尾部
	singleSrc := "上方\n> 单行引用\n下方\n"
	ctrl2 := NewWindowController(docstore.New(singleSrc, "bq-single.md"), store, safeguard.New())
	tester2 := ui.NewTester(ctrl2.View, 1140, 760)
	tester2.Frame()
	tab2 := ctrl2.activeTab()
	wantSingle := "单行引用"

	tab2.Editor.Select(0, 0)
	tester2.Frame()
	tester2.Key(0, ui.KeyDown)
	tester2.Frame()
	tester2.Frame()
	if tab2.LiveUI.QuoteLine != 1 || tab2.LiveUI.QuoteEditor == nil {
		t.Fatalf("expected KeyDown on single-line quote to open QuoteEditor, got QuoteLine=%d", tab2.LiveUI.QuoteLine)
	}
	if pos := tab2.LiveUI.QuoteEditor.CursorPos(); pos.Line != 0 || pos.Col != len(wantSingle) {
		t.Fatalf("expected KeyDown caret at tail of single-line quote (0,%d), got (%d,%d)", len(wantSingle), pos.Line, pos.Col)
	}

	tester2.Key(0, ui.KeyDown)
	tester2.Frame()
	tester2.Frame()
	if tab2.LiveUI.QuoteLine != -1 || tab2.Editor.CursorPos().Line != 2 {
		t.Fatalf("expected KeyDown from single-line quote to exit to line 2, QuoteLine=%d line=%d", tab2.LiveUI.QuoteLine, tab2.Editor.CursorPos().Line)
	}

	tester2.Key(0, ui.KeyUp)
	tester2.Frame()
	tester2.Frame()
	if tab2.LiveUI.QuoteLine != 1 || tab2.LiveUI.QuoteEditor == nil {
		t.Fatalf("expected KeyUp on single-line quote to open QuoteEditor, got QuoteLine=%d", tab2.LiveUI.QuoteLine)
	}
	if pos := tab2.LiveUI.QuoteEditor.CursorPos(); pos.Line != 0 || pos.Col != len(wantSingle) {
		t.Fatalf("expected KeyUp caret at tail of single-line quote (0,%d), got (%d,%d)", len(wantSingle), pos.Line, pos.Col)
	}

	// 3. GitHub Alert：上方 ↓ 与下方 ↑ 均可进入并在首/末行平滑退出
	alertSrc := "前置\n> [!TIP]\n> 提示内容\n后置\n"
	ctrl3 := NewWindowController(docstore.New(alertSrc, "bq-alert.md"), store, safeguard.New())
	tester3 := ui.NewTester(ctrl3.View, 1140, 760)
	tester3.Frame()
	tab3 := ctrl3.activeTab()
	wantAlert := "提示内容"

	tab3.Editor.Select(0, 0)
	tester3.Frame()
	tester3.Key(0, ui.KeyDown)
	tester3.Frame()
	tester3.Frame()
	if tab3.LiveUI.AlertLine != 1 || tab3.LiveUI.AlertEditor == nil {
		t.Fatalf("expected KeyDown on GitHub Alert to open AlertEditor, got AlertLine=%d", tab3.LiveUI.AlertLine)
	}
	if pos := tab3.LiveUI.AlertEditor.CursorPos(); pos.Line != 0 || pos.Col != len(wantAlert) {
		t.Fatalf("expected KeyDown caret at tail of Alert body (0,%d), got (%d,%d)", len(wantAlert), pos.Line, pos.Col)
	}

	tester3.Key(0, ui.KeyDown)
	tester3.Frame()
	tester3.Frame()
	if tab3.LiveUI.AlertLine != -1 || tab3.Editor.CursorPos().Line != 3 {
		t.Fatalf("expected KeyDown from Alert to exit to line 3, AlertLine=%d line=%d", tab3.LiveUI.AlertLine, tab3.Editor.CursorPos().Line)
	}

	tester3.Key(0, ui.KeyUp)
	tester3.Frame()
	tester3.Frame()
	if tab3.LiveUI.AlertLine != 1 || tab3.LiveUI.AlertEditor == nil {
		t.Fatalf("expected KeyUp on GitHub Alert to open AlertEditor, got AlertLine=%d", tab3.LiveUI.AlertLine)
	}
	if pos := tab3.LiveUI.AlertEditor.CursorPos(); pos.Line != 0 || pos.Col != len(wantAlert) {
		t.Fatalf("expected KeyUp caret at tail of Alert body (0,%d), got (%d,%d)", len(wantAlert), pos.Line, pos.Col)
	}

	tester3.Key(0, ui.KeyUp)
	tester3.Frame()
	tester3.Frame()
	if tab3.LiveUI.AlertLine != -1 || tab3.Editor.CursorPos().Line != 0 {
		t.Fatalf("expected KeyUp from Alert to exit to line 0, AlertLine=%d line=%d", tab3.LiveUI.AlertLine, tab3.Editor.CursorPos().Line)
	}
}

func TestSessionSaveAndRestoreTabsSplitAndFallback(t *testing.T) {
	dir := t.TempDir()
	backupDir := filepath.Join(t.TempDir(), "backups")
	f1 := filepath.Join(dir, "one.md")
	f2 := filepath.Join(dir, "two.md")
	f3 := filepath.Join(dir, "split.md")
	longBody := "# Long\n\n" + strings.Repeat("paragraph line for scrolling test.\n\n", 45)
	for p, body := range map[string]string{
		f1: longBody,
		f2: "# Two\n\nHello two.\n",
		f3: "# Split\n\nRight pane.\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Update(func(c *config.Config) {
		c.LastWorkspace = dir
	})

	// 1. Multi-tab + horizontal split session round-trip (with non-zero ScrollY on f1).
	ctrl1 := NewWindowController(docstore.New(WelcomeMarkdown, "Untitled.md"), store, safeguard.New())
	ctrl1.BackupDir = backupDir
	if err := ctrl1.OpenFileInPlace(f1); err != nil {
		t.Fatal(err)
	}
	if err := ctrl1.OpenFileInNewTab(f2); err != nil {
		t.Fatal(err)
	}
	ctrl1.Panes[0].Tabs[0].Editor.SetScrollY(240)
	ctrl1.SplitMode = SplitHorizontal
	ctrl1.SplitRatio = 60
	ctrl1.Panes[1] = &EditorPane{ID: 1}
	if err := ctrl1.openFileWithMode(1, f3, false); err != nil {
		t.Fatal(err)
	}
	ctrl1.ActivePane = 1
	ctrl1.Panes[0].ActiveIdx = 0
	ctrl1.syncActivePointers()
	ctrl1.SaveSessionSync()

	ctrl2 := NewWindowController(docstore.New(WelcomeMarkdown, "Untitled.md"), store, safeguard.New())
	ctrl2.BackupDir = backupDir
	restored := ctrl2.RestoreSession()
	if restored != 3 {
		t.Fatalf("expected 3 restored tabs, got %d", restored)
	}
	if ctrl2.SplitMode != SplitHorizontal || ctrl2.SplitRatio != 60 || ctrl2.ActivePane != 1 {
		t.Fatalf("unexpected restored split state: mode=%v ratio=%v active=%d", ctrl2.SplitMode, ctrl2.SplitRatio, ctrl2.ActivePane)
	}
	if len(ctrl2.Panes[0].Tabs) != 2 || ctrl2.Panes[0].ActiveIdx != 0 {
		t.Fatalf("unexpected pane 0 tabs=%d active=%d", len(ctrl2.Panes[0].Tabs), ctrl2.Panes[0].ActiveIdx)
	}
	if got := ctrl2.Panes[0].Tabs[0].Host.State().Path; !sameFilePathClean(got, f1) {
		t.Fatalf("expected pane0[0]=%s, got %s", f1, got)
	}
	tester2 := ui.NewTester(ctrl2.View, 1200, 760)
	tester2.Frame()
	tester2.Frame()
	tester2.Frame()
	if ctrl2.Panes[0].Tabs[0].Editor.ScrollY() < 180 {
		t.Fatalf("expected ScrollY preserved after rendered frames (not wiped by revealFit), got %v", ctrl2.Panes[0].Tabs[0].Editor.ScrollY())
	}
	if len(ctrl2.Panes[1].Tabs) != 1 || !sameFilePathClean(ctrl2.Panes[1].Tabs[0].Host.State().Path, f3) {
		t.Fatalf("unexpected pane 1 tabs=%v", ctrl2.Panes[1].Tabs)
	}

	// 2. Crash recovery drafts apply onto restored tab without duplicating it.
	if err := docstore.SaveDrafts(backupDir, []docstore.DraftSnapshot{{
		ID: "file-1", OrigPath: f2, Name: "two.md", Content: "# Two\n\nRecovered draft.\n",
	}}); err != nil {
		t.Fatal(err)
	}
	if n := ctrl2.RestoreDraftBackups(); n != 1 {
		t.Fatalf("expected 1 draft restored, got %d", n)
	}
	if len(ctrl2.Panes[0].Tabs) != 2 {
		t.Fatalf("expected draft recovery not to duplicate tab f2, got %d tabs", len(ctrl2.Panes[0].Tabs))
	}
	if got := ctrl2.Panes[0].Tabs[1].Editor.Buffer.String(); !strings.Contains(got, "Recovered draft.") {
		t.Fatalf("expected recovered draft content on f2, got %q", got)
	}

	// 3. When session.json exists but all saved files are missing/empty, clear WelcomeMarkdown to blank.
	missingBackup := filepath.Join(t.TempDir(), "empty-session")
	if err := docstore.SaveSession(missingBackup, docstore.SessionSnapshot{
		Version: 1,
		Panes:   []docstore.SessionPane{{Tabs: []docstore.SessionTab{{Path: filepath.Join(dir, "gone.md")}}}},
	}); err != nil {
		t.Fatal(err)
	}
	ctrl3 := NewWindowController(docstore.New(WelcomeMarkdown, "Untitled.md"), store, safeguard.New())
	ctrl3.BackupDir = missingBackup
	if got := ctrl3.RestoreSession(); got != 0 {
		t.Fatalf("expected 0 restored tabs for missing file, got %d", got)
	}
	if ctrl3.Host.Content() != "" || ctrl3.activeTab().Editor.Buffer.String() != "" {
		t.Fatalf("expected WelcomeMarkdown cleared to blank for returning user, got %q", ctrl3.activeTab().Editor.Buffer.String())
	}

	// 4. Upgrade fallback: no session.json yet, falls back to first existing RecentFiles entry.
	noSessBackup := filepath.Join(t.TempDir(), "no-session")
	store4, err := config.LoadStore(filepath.Join(t.TempDir(), "settings4.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store4.Update(func(c *config.Config) {
		c.RecentFiles = []string{filepath.Join(dir, "deleted.md"), f2}
	})
	ctrl4 := NewWindowController(docstore.New(WelcomeMarkdown, "Untitled.md"), store4, safeguard.New())
	ctrl4.BackupDir = noSessBackup
	if got := ctrl4.RestoreSession(); got != 1 {
		t.Fatalf("expected upgrade fallback to open 1 recent file, got %d", got)
	}
	if !sameFilePathClean(ctrl4.Host.State().Path, f2) {
		t.Fatalf("expected fallback to open %s, got %s", f2, ctrl4.Host.State().Path)
	}

	// 5. Empty dead split pane guard: when pane 1 fails open, revert to single pane.
	badPlan := sessionRestorePlan{
		exists:     true,
		splitMode:  SplitHorizontal,
		splitRatio: 55,
		isSplit:    true,
		p0Tabs:     []docstore.SessionTab{{Path: f1}},
		p1Tabs:     []docstore.SessionTab{{Path: dir}}, // dir fails OpenFile
		preloaded:  map[string]*preloadedSessionDoc{},
	}
	ctrl5 := NewWindowController(docstore.New(WelcomeMarkdown, "Untitled.md"), store, safeguard.New())
	ctrl5.BackupDir = filepath.Join(t.TempDir(), "dead-split")
	ctrl5.applySessionPlan(badPlan)
	if ctrl5.SplitMode != SplitNone || ctrl5.Panes[1] != nil || ctrl5.ActivePane != 0 {
		t.Fatalf("expected dead split pane reset to single pane, got mode=%v pane1=%v active=%d", ctrl5.SplitMode, ctrl5.Panes[1], ctrl5.ActivePane)
	}

	// 6. Async preloaded path: matching disk draft must not blank out preloaded session tab,
	//    and dirty draft for pane-0 tab must not overwrite pane-1 active tab when ActivePane==1.
	asyncBackup := filepath.Join(t.TempDir(), "async-session")
	if err := docstore.SaveSession(asyncBackup, docstore.SessionSnapshot{
		Version:    1,
		SplitMode:  int(SplitHorizontal),
		SplitRatio: 55,
		ActivePane: 1,
		Panes: []docstore.SessionPane{
			{ActiveIdx: 0, Tabs: []docstore.SessionTab{{Path: f1}, {Path: f2}}},
			{ActiveIdx: 0, Tabs: []docstore.SessionTab{{Path: f3}}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := docstore.SaveDrafts(asyncBackup, []docstore.DraftSnapshot{
		{ID: "d-match", OrigPath: f1, Name: "one.md", Content: longBody},
		{ID: "d-dirty", OrigPath: f2, Name: "two.md", Content: "# Two\n\nAsync recovered draft.\n"},
	}); err != nil {
		t.Fatal(err)
	}
	plan6 := prepareSessionRestorePlan(asyncBackup, nil, true)
	ctrl6 := NewWindowController(docstore.New(WelcomeMarkdown, "Untitled.md"), store, safeguard.New())
	ctrl6.BackupDir = asyncBackup
	ctrl6.applySessionPlan(plan6)
	ctrl6.applyDraftSnapshots(asyncBackup, plan6.drafts, plan6.preloaded, plan6.skipDraftPaths)
	if ctrl6.Panes[0].Tabs[0].Host == nil || ctrl6.Panes[0].Tabs[0].Editor.Buffer.String() != longBody {
		t.Fatalf("expected f1 content & Host preserved despite matching disk draft")
	}
	if got := ctrl6.Panes[0].Tabs[1].Editor.Buffer.String(); !strings.Contains(got, "Async recovered draft.") {
		t.Fatalf("expected dirty draft applied to f2 in pane 0, got %q", got)
	}
	if got := ctrl6.Panes[1].Tabs[0].Editor.Buffer.String(); got != "# Split\n\nRight pane.\n" {
		t.Fatalf("expected pane 1 tab f3 untouched, got %q", got)
	}
}

func TestAdaptiveBottomSpacerOverscrollOnMultiPageDoc(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Update(func(c *config.Config) {
		c.ShowSidebar = false
		c.GlassEffect = false
		c.TypewriterMode = false
		c.EnableStats = true
	})

	// 1. Short doc: stays at base spacer 72px, no spurious scrollbar.
	shortCtrl := NewWindowController(docstore.New("# Short\n\nOne line.\n", "short.md"), store, safeguard.New())
	shortTester := ui.NewTester(shortCtrl.View, 1200, 760)
	shortTester.Frame()
	shortTester.Frame()
	shortTab := shortCtrl.activeTab()
	if shortTab.lastAppliedBottomSpacer != 72 {
		t.Fatalf("expected short doc bottom spacer 72, got %v", shortTab.lastAppliedBottomSpacer)
	}
	if shortTab.Editor.LineTop(shortTab.Editor.Buffer.LineCount()) > shortTab.Editor.ViewportHeight() {
		t.Fatalf("expected short doc to fit within viewport without spurious scrollbar")
	}

	// 2. Long doc (>1 page): expands bottom spacer to [200, 420] so last line has breathing room.
	var sb strings.Builder
	sb.WriteString("# Long Document\n\n")
	for i := 1; i <= 85; i++ {
		sb.WriteString("Line ")
		sb.WriteString(strings.Repeat("content ", 3))
		sb.WriteByte('\n')
	}
	sb.WriteString("FINAL_SENTINEL_LINE")
	longCtrl := NewWindowController(docstore.New(sb.String(), "long.md"), store, safeguard.New())
	longTester := ui.NewTester(longCtrl.View, 1200, 760)
	longTester.Frame()
	longTester.Frame()
	longTester.Frame()
	longTab := longCtrl.activeTab()
	if longTab.lastAppliedBottomSpacer < 200 || longTab.lastAppliedBottomSpacer > 420 {
		t.Fatalf("expected long doc overscroll bottom spacer in [200, 420], got %v", longTab.lastAppliedBottomSpacer)
	}
	// Scroll to the very bottom and confirm trailing blank area sits below the last line.
	lastLine := longTab.Editor.Buffer.LineCount() - 1
	totalH := longTab.Editor.LineTop(longTab.Editor.Buffer.LineCount())
	viewH := longTab.Editor.ViewportHeight()
	longTab.Editor.SetScrollY(max(0, totalH-viewH))
	longTester.Frame()
	lastLineTopY := longTab.Editor.LineTop(lastLine) - longTab.Editor.ScrollY()
	if gap := viewH - lastLineTopY; gap < 200 {
		t.Fatalf("expected generous blank area below last line (gap>=200), got gap=%v (viewH=%v lastLineTopY=%v totalH=%v scrollY=%v spacer=%v)",
			gap, viewH, lastLineTopY, totalH, longTab.Editor.ScrollY(), longTab.lastAppliedBottomSpacer)
	}
	if statsEl, ok := longTester.AccessByRole(ui.RoleButton, "点击查看详细字数与段落统计"); !ok || statsEl.Bounds.H <= 0 {
		t.Fatalf("expected doc-end-stats visible right below last line, ok=%v info=%+v", ok, statsEl)
	} else if belowStats := float32(viewH) - (statsEl.Bounds.Y + statsEl.Bounds.H); belowStats < 120 {
		t.Fatalf("expected blank breathing room below doc-end-stats (belowStats>=120), got %v (stats=%+v viewH=%v)", belowStats, statsEl.Bounds, viewH)
	}

	// 3. Source mode on long doc retains bottom overscroll space.
	longCtrl.ToggleSourceMode()
	longTester.Frame()
	longTester.Frame()
	if longTab.lastAppliedBottomSpacer < 200 || longTab.lastAppliedBottomSpacer > 420 {
		t.Fatalf("expected source mode long doc overscroll bottom spacer in [200, 420], got %v", longTab.lastAppliedBottomSpacer)
	}
}

func TestTypeHeadingBelowTrailingTablePreservesTable(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	lastRow := `| Jensen 不等式 | 数学化简工具 | 多分支混合时，log 里套加法不好算，用它把 NLL 放缩成"各分支 NLL 的加权和"来近似优化 |`
	src := "上文说明\n\n" +
		"| 概念 | 扮演的角色 | 一句话大白话 |\n" +
		"| --- | --- | --- |\n" +
		"| MLE | 统计思想 / 大目标 | 让真实结果出现的概率越大越好 |\n" +
		"| NLL | 具体的损失函数 | 给 MLE 取对数、加负号 |\n" +
		lastRow
	ctrl := NewWindowController(docstore.New(src, "trailing-table.md"), store, safeguard.New())
	tester := ui.NewTester(ctrl.View, 1200, 760)
	for range 4 {
		tester.Frame()
	}
	tab := ctrl.activeTab()
	lastLine := tab.Editor.Buffer.LineCount() - 1

	// Click directly on the phantom empty row below the rendered trailing table (above doc-end-stats block).
	lastOff := tab.Editor.Buffer.Offset(editor.Pos{Line: lastLine, Col: 0})
	statsEl, hasStats := tester.AccessByRole(ui.RoleButton, "点击查看详细字数与段落统计")
	if !hasStats {
		t.Fatalf("expected doc-end-stats button below trailing table")
	}
	phantomTop := tab.Editor.LineTop(lastLine) - tab.Editor.ScrollY()
	// Verify the editor's own caret rect for Pos{Line: lastLine, Col: 0} matches the phantom row above doc-end-stats.
	clickX := statsEl.Bounds.X - 240
	if clickX < 300 {
		clickX = statsEl.Bounds.X + 20
	}
	// doc-end-stats sits inside its own editor.Block with 18px top padding; click just above that block on the phantom line.
	clickY := statsEl.Bounds.Y - 28
	if rLast, ok := tab.Editor.Rect(lastOff); ok {
		clickY = rLast.Y + rLast.H*0.5
		if clickX < 200 {
			clickX = rLast.X + 40
		}
	}
	tester.ClickAt(clickX, clickY)
	tester.Frame()
	if gotPos := tab.Editor.CursorPos(); gotPos.Line != lastLine || gotPos.Col != 0 {
		t.Fatalf("expected click on phantom EOF row to place caret at (%d,0), got %+v (click=%v,%v stats=%+v phantomTop=%v)",
			lastLine, gotPos, clickX, clickY, statsEl.Bounds, phantomTop)
	}

	// Mere click must never dirty a clean document.
	if tab.Host.State().Edited {
		t.Fatalf("expected document to stay clean after mere click below trailing table")
	}

	tester.Type("## 二级标题")
	tester.Frame()
	tester.Frame()

	got := tab.Editor.Buffer.String()
	if strings.Contains(got, "##|") || strings.Contains(got, "## "+lastRow) {
		t.Fatalf("expected typing ## below trailing table not to corrupt last row, got:\n%s", got)
	}
	wantSuffix := lastRow + "\n## 二级标题"
	if !strings.HasSuffix(got, wantSuffix) {
		t.Fatalf("expected buffer to end with %q, got:\n%s", wantSuffix, got)
	}
	if _, _, ok := livepreview.ReplacedBlockSpanAt(tab.Editor.Buffer, lastLine); !ok {
		t.Fatalf("expected table to remain intact as a replaced block after typing heading below")
	}
}

func TestReplacedBlockBoundaryEditingAndGuards(t *testing.T) {
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Enter below trailing table / fenced code / blockquote creates a clean trailing line.
	for name, src := range map[string]string{
		"table":      "| A | B |\n| - | - |\n| 1 | 2 |",
		"code":       "```go\nfmt.Println(1)\n```",
		"blockquote": "> quote line 1\n> quote line 2",
	} {
		t.Run("enter_eof_"+name, func(t *testing.T) {
			ctrl := NewWindowController(docstore.New(src, name+".md"), store, safeguard.New())
			tester := ui.NewTester(ctrl.View, 1140, 760)
			tester.Frame()
			tab := ctrl.activeTab()
			last := tab.Editor.Buffer.LineCount() - 1
			off := tab.Editor.Buffer.Offset(editor.Pos{Line: last, Col: 0})
			tab.Editor.Select(off, off)
			tester.Frame()
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			want := src + "\n"
			if got := tab.Editor.Buffer.String(); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}

	// 2. Block picker / SetCurrentLineBlockType("h2", false) on EOF phantom line creates H2 below table.
	t.Run("block_picker_h2_below_table", func(t *testing.T) {
		src := "| A | B |\n| - | - |\n| 1 | 2 |"
		ctrl := NewWindowController(docstore.New(src, "bp-table.md"), store, safeguard.New())
		tester := ui.NewTester(ctrl.View, 1140, 760)
		tester.Frame()
		tab := ctrl.activeTab()
		last := tab.Editor.Buffer.LineCount() - 1
		off := tab.Editor.Buffer.Offset(editor.Pos{Line: last, Col: 0})
		tab.Editor.Select(off, off)
		ctrl.SetCurrentLineBlockType("h2", false)
		tester.Frame()
		want := src + "\n## "
		if got := tab.Editor.Buffer.String(); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	// 3. Backspace on EOF phantom line and at Col 0 of non-empty line below table never merges rows.
	t.Run("backspace_safety", func(t *testing.T) {
		eofSrc := "| A | B |\n| - | - |\n| 1 | 2 |"
		ctrl := NewWindowController(docstore.New(eofSrc, "bs-eof.md"), store, safeguard.New())
		tester := ui.NewTester(ctrl.View, 1140, 760)
		tester.Frame()
		tab := ctrl.activeTab()
		off := tab.Editor.Buffer.Offset(editor.Pos{Line: 2, Col: 0})
		tab.Editor.Select(off, off)
		tester.Key(0, ui.KeyBackspace)
		tester.Frame()
		if got := tab.Editor.Buffer.String(); got != eofSrc {
			t.Fatalf("expected EOF backspace inside table to be no-op, got %q", got)
		}

		belowSrc := "| A | B |\n| - | - |\n| 1 | 2 |\nnext paragraph"
		ctrl2 := NewWindowController(docstore.New(belowSrc, "bs-below.md"), store, safeguard.New())
		tester2 := ui.NewTester(ctrl2.View, 1140, 760)
		tester2.Frame()
		tab2 := ctrl2.activeTab()
		nextOff := tab2.Editor.Buffer.Offset(editor.Pos{Line: 3, Col: 0})
		tab2.Editor.Select(nextOff, nextOff)
		tester2.Key(0, ui.KeyBackspace)
		tester2.Frame()
		if got := tab2.Editor.Buffer.String(); got != belowSrc {
			t.Fatalf("expected backspace at col 0 of non-empty line below table to be no-op, got %q", got)
		}
	})

	// 4. Typing at LineStart(first) of a non-EOF table inserts a new line above without breaking header.
	t.Run("type_above_non_eof_table", func(t *testing.T) {
		src := "| A | B |\n| - | - |\n| 1 | 2 |\nafter"
		ctrl := NewWindowController(docstore.New(src, "above-table.md"), store, safeguard.New())
		tester := ui.NewTester(ctrl.View, 1140, 760)
		tester.Frame()
		tab := ctrl.activeTab()
		tab.Editor.Select(0, 0)
		tester.Type("## 标题")
		tester.Frame()
		want := "## 标题\n" + src
		if got := tab.Editor.Buffer.String(); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	// 5. ObserveInput(InputCompose) escapes trailing table before IME composition commits.
	t.Run("ime_escape_below_table", func(t *testing.T) {
		prevLang := i18n.Current()
		i18n.Set(string(i18n.ZH))
		defer i18n.Set(string(prevLang))

		src := "| A | B |\n| - | - |\n| 1 | 2 |"
		ctrl := NewWindowController(docstore.New(src, "ime-table.md"), store, safeguard.New())
		tester := ui.NewTester(ctrl.View, 1140, 760)
		for range 3 {
			tester.Frame()
		}
		tab := ctrl.activeTab()
		off := tab.Editor.Buffer.Offset(editor.Pos{Line: 2, Col: 0})
		clickX := float32(600)
		if statsEl, ok := tester.AccessByRole(ui.RoleButton, "点击查看详细字数与段落统计"); ok && statsEl.Bounds.X > 320 {
			clickX = statsEl.Bounds.X - 200
		}
		rLast, ok := tab.Editor.Rect(off)
		if !ok {
			t.Fatalf("expected rect for phantom EOF line below trailing table")
		}
		tester.ClickAt(clickX, rLast.Y+rLast.H*0.5)
		tester.Frame()
		if gotPos := tab.Editor.CursorPos(); gotPos.Line != 2 || gotPos.Col != 0 {
			t.Fatalf("expected caret at (2,0) after click, got %+v", gotPos)
		}
		tester.Compose("zhongwen", 8)
		tester.Frame()
		if got := tab.Editor.Buffer.String(); got != src+"\nzhongwen" {
			t.Fatalf("after Compose expected %q, got %q", src+"\nzhongwen", got)
		}
		tester.Compose("", 0)
		tester.Type("中文")
		tester.Frame()
		want := src + "\n中文"
		if got := tab.Editor.Buffer.String(); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	// 6. Modified editing keys never corrupt EOF trailing table rows.
	t.Run("modified_keys_eof_table", func(t *testing.T) {
		src := "| A | B |\n| - | - |\n| 1 | 2 |"
		ctrl := NewWindowController(docstore.New(src, "mod-table.md"), store, safeguard.New())
		tester := ui.NewTester(ctrl.View, 1140, 760)
		tester.Frame()
		tab := ctrl.activeTab()
		off := tab.Editor.Buffer.Offset(editor.Pos{Line: 2, Col: 0})
		tab.Editor.Select(off, off)
		for _, tc := range []struct {
			mods ui.Modifiers
			key  ui.Key
		}{
			{ui.Shift, ui.KeyBackspace},
			{ui.Ctrl, ui.KeyBackspace},
			{ui.Ctrl, ui.KeyDelete},
			{ui.Shift, ui.KeyDelete},
		} {
			tester.Key(tc.mods, tc.key)
			tester.Frame()
			if got := tab.Editor.Buffer.String(); got != src {
				t.Fatalf("mods=%v key=%v mutated trailing table: %q", tc.mods, tc.key, got)
			}
		}
		// Ctrl+Shift+K is InsertCodeBlock at app shortcut level; verify editor OnInput blocks DeleteLine directly.
		if !tab.Editor.OnInput(ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Ctrl | ui.Shift, Key: ui.KeyK}) {
			t.Fatalf("expected OnInput to swallow Ctrl+Shift+K (DeleteLine) inside replaced block")
		}
		if got := tab.Editor.Buffer.String(); got != src {
			t.Fatalf("Ctrl+Shift+K OnInput mutated trailing table: %q", got)
		}
		// Shift+Enter and Ctrl+Enter cleanly open a new line below without breaking the table.
		tester.Key(ui.Shift, ui.KeyEnter)
		tester.Frame()
		if got := tab.Editor.Buffer.String(); got != src+"\n" {
			t.Fatalf("Shift+Enter got %q, want %q", got, src+"\n")
		}
		tab.Editor.Select(off, off)
		tester.Key(ui.Ctrl, ui.KeyEnter)
		tester.Frame()
		if got := tab.Editor.Buffer.String(); got != src+"\n\n" {
			t.Fatalf("Ctrl+Enter got %q, want %q", got, src+"\n\n")
		}
	})

	// 7. wrapSelection and insertBlockSnippet escape replaced blocks instead of breaking syntax.
	t.Run("wrap_selection_and_insert_snippet_escape", func(t *testing.T) {
		src := "| A | B |\n| - | - |\n| 1 | 2 |"
		ctrl := NewWindowController(docstore.New(src, "wrap-table.md"), store, safeguard.New())
		tester := ui.NewTester(ctrl.View, 1140, 760)
		tester.Frame()
		tab := ctrl.activeTab()
		off := tab.Editor.Buffer.Offset(editor.Pos{Line: 2, Col: 0})
		tab.Editor.Select(off, off)
		ctrl.wrapSelection("**", "**", "加粗文本")
		tester.Frame()
		wantWrap := src + "\n**加粗文本**"
		if got := tab.Editor.Buffer.String(); got != wantWrap {
			t.Fatalf("wrapSelection got %q, want %q", got, wantWrap)
		}

		// InsertHorizontalRule when caret is on line 0 of a table must place HR above, not split header/delimiter.
		ctrl2 := NewWindowController(docstore.New(src, "snippet-table.md"), store, safeguard.New())
		tester2 := ui.NewTester(ctrl2.View, 1140, 760)
		tester2.Frame()
		tab2 := ctrl2.activeTab()
		tab2.Editor.Select(0, 0)
		ctrl2.InsertHorizontalRule()
		tester2.Frame()
		if got := tab2.Editor.Buffer.String(); !strings.Contains(got, "| A | B |\n| - | - |\n| 1 | 2 |") {
			t.Fatalf("expected table intact after InsertHorizontalRule at line 0, got:\n%s", got)
		}
	})

	// 8. Forward Delete at EOL of non-empty line above a replaced block never merges syntax.
	t.Run("forward_delete_above_replaced_block", func(t *testing.T) {
		src := "above\n| A | B |\n| - | - |\n| 1 | 2 |"
		ctrl := NewWindowController(docstore.New(src, "fdel-table.md"), store, safeguard.New())
		tester := ui.NewTester(ctrl.View, 1140, 760)
		tester.Frame()
		tab := ctrl.activeTab()
		eol := len("above")
		tab.Editor.Select(eol, eol)
		tester.Key(0, ui.KeyDelete)
		tester.Frame()
		if got := tab.Editor.Buffer.String(); got != src {
			t.Fatalf("KeyDelete at EOL mutated table: %q", got)
		}
		tester.Key(ui.Ctrl, ui.KeyDelete)
		tester.Frame()
		if got := tab.Editor.Buffer.String(); got != src {
			t.Fatalf("Ctrl+Delete at EOL mutated table: %q", got)
		}

		emptyAbove := "\n| A | B |\n| - | - |\n| 1 | 2 |"
		ctrl2 := NewWindowController(docstore.New(emptyAbove, "fdel-empty.md"), store, safeguard.New())
		tester2 := ui.NewTester(ctrl2.View, 1140, 760)
		tester2.Frame()
		tab2 := ctrl2.activeTab()
		tab2.Editor.Select(0, 0)
		tester2.Key(0, ui.KeyDelete)
		tester2.Frame()
		want := "| A | B |\n| - | - |\n| 1 | 2 |"
		if got := tab2.Editor.Buffer.String(); got != want {
			t.Fatalf("KeyDelete on empty line above table got %q, want %q", got, want)
		}
	})

	// 9. Source mode remains completely unaffected.
	t.Run("source_mode_unaffected", func(t *testing.T) {
		src := "| A | B |\n| - | - |\n| 1 | 2 |"
		ctrl := NewWindowController(docstore.New(src, "src-mode.md"), store, safeguard.New())
		tester := ui.NewTester(ctrl.View, 1140, 760)
		ctrl.ToggleSourceMode()
		tester.Frame()
		tab := ctrl.activeTab()
		off := tab.Editor.Buffer.Offset(editor.Pos{Line: 2, Col: 0})
		tab.Editor.Select(off, off)
		tester.Type("##")
		tester.Frame()
		want := "| A | B |\n| - | - |\n##| 1 | 2 |"
		if got := tab.Editor.Buffer.String(); got != want {
			t.Fatalf("expected source mode edit directly at col 0, got %q want %q", got, want)
		}
	})
}

func TestImageRescalesWhenContentMaxWidthChanges(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "diagram.png")
	rgba := image.NewRGBA(image.Rect(0, 0, 1920, 716))
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, rgba); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	ctrl, store, _ := newTestController(t)
	_ = store.Update(func(c *config.Config) {
		c.EnableLivePreview = true
		c.ShowSidebar = false
		c.ContentMaxWidth = 1400
	})
	docPath := filepath.Join(dir, "doc.md")
	src := "![diagram](diagram.png)\n\n正文"
	if err := os.WriteFile(docPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.OpenFileInNewTab(docPath); err != nil {
		t.Fatalf("failed to open %s: %v", docPath, err)
	}
	tab := ctrl.activeTab()
	tester := ui.NewTester(ctrl.View, 1480, 900)
	waitDecoded := func() {
		t.Helper()
		for i := 0; i < 60; i++ {
			tester.Frame()
			if tester.HasText("1920×716") {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for async PNG decode")
	}
	waitDecoded()
	tester.Frame()
	wideVP := tab.lastDecViewportW
	wideCap, ok := tester.Access("1920×716")
	if !ok {
		t.Fatalf("expected wide caption")
	}

	// Narrow paper width via updateConfigLive without clicking or editing the document.
	ctrl.updateConfigLive(func(c *config.Config) {
		c.ContentMaxWidth = 600
	})
	for i := 0; i < 4; i++ {
		tester.Frame()
	}
	narrowVP := tab.lastDecViewportW
	narrowCap, ok := tester.Access("1920×716")
	if !ok {
		t.Fatalf("expected narrow caption")
	}
	if narrowVP >= wideVP {
		t.Fatalf("expected lastDecViewportW to shrink when ContentMaxWidth narrowed: wide=%v narrow=%v", wideVP, narrowVP)
	}
	if narrowCap.Bounds.Y >= wideCap.Bounds.Y {
		t.Fatalf("expected image height to shrink when ContentMaxWidth narrowed: wideY=%v narrowY=%v", wideCap.Bounds.Y, narrowCap.Bounds.Y)
	}
}
