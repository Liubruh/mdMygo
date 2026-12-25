package app

import (
	"sync"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/i18n"

	"github.com/egoist/mygo"
)

// Registry 维护原生 Window 与 WindowController 的映射，供 macOS 系统菜单栏精准路由命令。
type Registry struct {
	mu      sync.RWMutex
	windows map[*mygo.Window]*WindowController
}

// NewRegistry 创建窗口注册中心。
func NewRegistry() *Registry {
	return &Registry{
		windows: make(map[*mygo.Window]*WindowController),
	}
}

// Register 绑定原生窗口与控制器。
func (r *Registry) Register(win *mygo.Window, ctrl *WindowController) {
	if win == nil || ctrl == nil {
		return
	}
	r.mu.Lock()
	r.windows[win] = ctrl
	r.mu.Unlock()
}

// Unregister 移除已关闭窗口。
func (r *Registry) Unregister(win *mygo.Window) {
	if win == nil {
		return
	}
	r.mu.Lock()
	delete(r.windows, win)
	r.mu.Unlock()
}

// For 获取指定原生窗口对应的控制器。
func (r *Registry) For(win *mygo.Window) *WindowController {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if win != nil {
		if ctrl, ok := r.windows[win]; ok {
			return ctrl
		}
	}
	for _, ctrl := range r.windows {
		return ctrl
	}
	return nil
}

// BuildMenu 构建简洁的跨平台原生应用菜单栏（仅 macOS 挂载；Windows 保持完全无菜单条外观）。
func (r *Registry) BuildMenu() *mygo.Menu {
	dispatch := func(win *mygo.Window, fn func(*WindowController)) {
		if ctrl := r.For(win); ctrl != nil {
			ctrl.runOnUI(func() { fn(ctrl) })
		}
	}

	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{
			Label: i18n.T("文件", "File"),
			Submenu: []*mygo.MenuItem{
				{
					Label:       i18n.T("新建文档", "New Document"),
					Accelerator: "CmdOrCtrl+N",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.NewDocumentInPlace() })
					},
				},
				{
					Label:       i18n.T("新建 Markdown 标签页", "New Markdown Tab"),
					Accelerator: "CmdOrCtrl+T",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.NewDocumentInPlace() })
					},
				},
				{
					Label:       i18n.T("打开文件…", "Open File…"),
					Accelerator: "CmdOrCtrl+O",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenFileDialog() })
					},
				},
				{
					Label: i18n.T("打开文件夹…", "Open Folder…"),
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenFolderDialog() })
					},
				},
				{
					Label: i18n.T("添加项目文件夹到工作区…", "Add Project Folder to Workspace…"),
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.AddProjectFolderDialog() })
					},
				},
				{
					Label: i18n.T("切换 / 管理多项目工作区…", "Switch / Manage Workspaces…"),
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenWorkspacePalette() })
					},
				},
				{
					Label:       i18n.T("跨项目快速查找文档 / README…", "Quick Open File / README…"),
					Accelerator: "CmdOrCtrl+P",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenQuickOpenPalette() })
					},
				},
				{
					Label:       i18n.T("加入 / 移出阅读架", "Toggle Reading Shelf"),
					Accelerator: "CmdOrCtrl+Alt+D",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.ToggleActiveDocReadingShelf() })
					},
				},
				{
					Label:       i18n.T("最近打开的项目…", "Recent Projects…"),
					Accelerator: "CmdOrCtrl+R",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenRecentPalette() })
					},
				},
				mygo.Separator(),
				{
					Label:       i18n.T("保存", "Save"),
					Accelerator: "CmdOrCtrl+S",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.SaveCurrentOrSaveAs() })
					},
				},
				{
					Label:       i18n.T("另存为…", "Save As…"),
					Accelerator: "CmdOrCtrl+Shift+S",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.SaveAsDialog() })
					},
				},
				mygo.Separator(),
				{
					Label:       i18n.T("导出为自包含 HTML…", "Export Self-Contained HTML…"),
					Accelerator: "CmdOrCtrl+Shift+E",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.ExportHTMLDialog() })
					},
				},
				{
					Label:       i18n.T("导出为 PDF…", "Export PDF…"),
					Accelerator: "CmdOrCtrl+Shift+D",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.ExportPDFDialog() })
					},
				},
				mygo.Separator(),
				{Role: mygo.RoleClose, Label: i18n.T("关闭窗口", "Close Window")},
				{Role: mygo.RoleQuit, Label: i18n.T("退出", "Quit")},
			},
		},
		{Role: mygo.RoleEditMenu},
		{
			Label: i18n.T("插入", "Insert"),
			Submenu: []*mygo.MenuItem{
				{
					Label:       i18n.T("快捷创建表格…", "Insert Table…"),
					Accelerator: "CmdOrCtrl+Shift+T",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenInsertTablePalette() })
					},
				},
				{
					Label:       i18n.T("插入本地图片…", "Insert Local Image…"),
					Accelerator: "CmdOrCtrl+Shift+I",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.InsertLocalImageDialog() })
					},
				},
				{
					Label:       i18n.T("粘贴剪贴板图片", "Paste Clipboard Image"),
					Accelerator: "CmdOrCtrl+Shift+V",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.PasteClipboardImage() })
					},
				},
				{
					Label:       i18n.T("插入块级数学公式", "Insert Math Block"),
					Accelerator: "CmdOrCtrl+Shift+M",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.InsertMathBlock() })
					},
				},
				mygo.Separator(),
				{
					Label:       i18n.T("AI 助手…", "AI Assistant…"),
					Accelerator: "CmdOrCtrl+J",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenAIInline("") })
					},
				},
				mygo.Separator(),
				{
					Label:       i18n.T("为选区/段落添加高亮与批注", "Highlight & Annotate Selection"),
					Accelerator: "CmdOrCtrl+Alt+M",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) {
							c.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, true)
						})
					},
				},
				{
					Label:       i18n.T("一键隐藏 / 显示全部注释与高亮", "Toggle Highlights & Annotations"),
					Accelerator: "CmdOrCtrl+Alt+H",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.ToggleShowAnnotations() })
					},
				},
			},
		},
		{
			Label: i18n.T("视图", "View"),
			Submenu: []*mygo.MenuItem{
				{
					Label:       i18n.T("配置与命令面板…", "Command Palette…"),
					Accelerator: "CmdOrCtrl+Shift+P",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.Palette.Toggle() })
					},
				},
				{
					Label:       i18n.T("可视化设置画面…", "Settings…"),
					Accelerator: "CmdOrCtrl+,",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.Settings.Toggle() })
					},
				},
				{
					Label:       i18n.T("显示 / 隐藏侧边栏", "Toggle Sidebar"),
					Accelerator: "CmdOrCtrl+Shift+L",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.ToggleSidebar() })
					},
				},
				{
					Label:       i18n.T("左右分屏", "Split Right"),
					Accelerator: "CmdOrCtrl+\\",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.ToggleSplitMode(SplitHorizontal) })
					},
				},
				{
					Label:       i18n.T("上下分屏", "Split Down"),
					Accelerator: "CmdOrCtrl+Shift+\\",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.ToggleSplitMode(SplitVertical) })
					},
				},
				{
					Label:       i18n.T("关闭当前标签页 / 分屏", "Close Tab / Split"),
					Accelerator: "CmdOrCtrl+W",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.CloseActiveTabOrSplit() })
					},
				},
				{
					Label:       i18n.T("文档内查找…", "Find in Document…"),
					Accelerator: "CmdOrCtrl+F",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.openFindOverlay(false) })
					},
				},
				{
					Label:       i18n.T("工作区全局全文搜索…", "Search Across Workspace…"),
					Accelerator: "CmdOrCtrl+Shift+F",
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenWorkspaceSearch() })
					},
				},
				mygo.Separator(),
				{
					Label: i18n.T("检查更新…", "Check for Updates…"),
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.CheckForUpdatesAsync(false) })
					},
				},
				{
					Label: i18n.T("模块健康状态…", "Module Health…"),
					Click: func(_ *mygo.MenuItem, win *mygo.Window) {
						dispatch(win, func(c *WindowController) { c.OpenHealthPalette() })
					},
				},
			},
		},
		{Role: mygo.RoleWindowMenu},
	})
}
