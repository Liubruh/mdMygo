package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/palette"
	"github.com/Liubruh/mdMygo/internal/sidebar"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// qfDocEntry 表示跨项目快速查找（Ctrl+P）中的一条候选文档记录。
type qfDocEntry struct {
	Path        string
	Root        string
	ProjectName string
	ProjectIdx  int
	RelPath     string
	Title       string
	Subtitle    string
	IsReadme    bool
	OnShelf     bool
}

// activeWorkspaceRoots 返回当前工作区全部项目根目录（优先取侧边栏多项目列表，回退至配置工作区）。
func (w *WindowController) activeWorkspaceRoots(cfg config.Config) []string {
	if w.Sidebar != nil {
		if roots := w.Sidebar.ProjectRoots(); len(roots) > 0 {
			return roots
		}
	}
	return cfg.ActiveWorkspaceRoots()
}

// activeWorkspaceName 返回当前工作区的展示名称。
func (w *WindowController) activeWorkspaceName(cfg config.Config) string {
	if ws := cfg.ActiveWorkspace(); ws != nil && strings.TrimSpace(ws.Name) != "" {
		return ws.Name
	}
	roots := w.activeWorkspaceRoots(cfg)
	if len(roots) > 1 {
		return i18n.T("我的项目", "My Projects")
	}
	if len(roots) == 1 {
		return filepath.Base(roots[0])
	}
	return ""
}

// AddProjectFolderDialog 弹出文件夹选择器，将新项目根目录加入当前多项目工作区。
func (w *WindowController) AddProjectFolderDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    w.window(),
			Title:     i18n.T("添加项目文件夹到工作区", "Add Project Folder to Workspace"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		dir := paths[0]
		w.runOnUI(func() {
			w.AddProjectFolder(dir)
		})
	}()
}

// AddProjectFolder 将指定目录作为项目根目录加入当前工作区（不关闭现有项目与标签页）。
func (w *WindowController) AddProjectFolder(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	dir = filepath.Clean(dir)
	var added bool
	w.updateConfig(func(c *config.Config) {
		added = c.AddWorkspaceRoot(dir)
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})
	cfg := w.currentConfig()
	w.Sidebar.SetProjectRoots(cfg.ActiveWorkspaceRoots())
	w.ensureWorkspaceLoaded(cfg)
	if added {
		w.notify(i18n.T("已添加项目到工作区", "Project Added to Workspace"), filepath.Base(dir), "success")
	} else {
		w.notify(i18n.T("项目已在当前工作区中", "Project Already in Workspace"), filepath.Base(dir), "info")
	}
}

// RemoveProjectFolder 从当前工作区移除指定项目根目录。
func (w *WindowController) RemoveProjectFolder(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	var removed bool
	w.updateConfig(func(c *config.Config) {
		removed = c.RemoveWorkspaceRoot(dir)
	})
	if !removed {
		return
	}
	cfg := w.currentConfig()
	w.Sidebar.SetProjectRoots(cfg.ActiveWorkspaceRoots())
	w.ensureWorkspaceLoaded(cfg)
	w.notify(i18n.T("已从工作区移除项目", "Project Removed from Workspace"), filepath.Base(dir), "info")
}

// SwitchWorkspace 切换到已保存的多项目工作区组合。
func (w *WindowController) SwitchWorkspace(id string) {
	var ok bool
	w.updateConfig(func(c *config.Config) {
		ok = c.SwitchWorkspace(id)
		if ok {
			c.ShowSidebar = true
			c.SidebarTab = config.SidebarFiles
		}
	})
	if !ok {
		return
	}
	cfg := w.currentConfig()
	w.Sidebar.InvalidateCaches()
	w.Sidebar.SetProjectRoots(cfg.ActiveWorkspaceRoots())
	w.ensureWorkspaceLoaded(cfg)
	w.notify(i18n.T("已切换工作区", "Switched Workspace"), w.activeWorkspaceName(cfg), "success")
}

// CreateWorkspaceFromFolderDialog 选择一个项目文件夹新建独立命名工作区。
func (w *WindowController) CreateWorkspaceFromFolderDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    w.window(),
			Title:     i18n.T("选择首个项目文件夹以创建新工作区", "Select First Project Folder for New Workspace"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		dir := paths[0]
		w.runOnUI(func() {
			name := filepath.Base(filepath.Clean(dir)) + i18n.T(" 工作区", " Workspace")
			w.CreateWorkspace(name, []string{dir})
		})
	}()
}

// CreateWorkspace 新建多项目工作区并立即切换过去。
func (w *WindowController) CreateWorkspace(name string, roots []string) {
	var ws config.WorkspaceProfile
	w.updateConfig(func(c *config.Config) {
		ws = c.CreateWorkspace(name, roots)
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})
	cfg := w.currentConfig()
	w.Sidebar.InvalidateCaches()
	w.Sidebar.SetProjectRoots(cfg.ActiveWorkspaceRoots())
	w.ensureWorkspaceLoaded(cfg)
	w.notify(i18n.T("已新建工作区", "Workspace Created"), ws.Name, "success")
}

// DeleteWorkspace 删除已保存的工作区配置（不删除磁盘文件）。
func (w *WindowController) DeleteWorkspace(id string) {
	var removed bool
	w.updateConfig(func(c *config.Config) {
		removed = c.DeleteWorkspace(id)
	})
	if !removed {
		return
	}
	cfg := w.currentConfig()
	w.Sidebar.InvalidateCaches()
	w.Sidebar.SetProjectRoots(cfg.ActiveWorkspaceRoots())
	w.ensureWorkspaceLoaded(cfg)
	w.notify(i18n.T("已删除工作区配置", "Workspace Deleted"), "", "info")
}

// SetFileViewMode 切换文件区三档视图（全部 / 文档 / README）并按需触发扫描。
func (w *WindowController) SetFileViewMode(mode config.FileViewMode) {
	w.updateConfig(func(c *config.Config) {
		c.FileViewMode = mode
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})
	w.ensureWorkspaceLoaded(w.currentConfig())
}

// ==================== 阅读架操作 ====================

// ToggleActiveDocReadingShelf 切换当前活动文档在阅读架中的收藏状态（Ctrl+Alt+D）。
func (w *WindowController) ToggleActiveDocReadingShelf() {
	if w.Host == nil {
		return
	}
	path := strings.TrimSpace(w.Host.State().Path)
	if path == "" {
		w.notify(i18n.T("请先保存文档", "Save Document First"), i18n.T("未保存到本地的草稿无法加入阅读架", "Unsaved drafts cannot be added to the Reading Shelf"), "warning")
		return
	}
	title := ""
	if tab := w.activeTab(); tab == nil || !tab.IsPDF {
		title = w.currentDocH1Title()
	}
	w.ToggleReadingShelf(path, title)
}

func (w *WindowController) currentDocH1Title() string {
	for _, h := range w.cachedHeadings {
		if h.Level == 1 && strings.TrimSpace(h.Title) != "" {
			return strings.TrimSpace(h.Title)
		}
	}
	if len(w.cachedHeadings) > 0 && strings.TrimSpace(w.cachedHeadings[0].Title) != "" {
		return strings.TrimSpace(w.cachedHeadings[0].Title)
	}
	return ""
}

// ToggleReadingShelf 将文档加入或移出阅读架，并同步更新标题/修改时间缓存。
func (w *WindowController) ToggleReadingShelf(path, title string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	if strings.TrimSpace(title) == "" {
		if t, _, mod := workspace.ExtractDocSummary(path); t != "" || mod > 0 {
			title = t
			if w.Sidebar != nil {
				w.Sidebar.UpdateShelfMeta(path, t, mod)
			}
		}
	}
	var added bool
	w.updateConfig(func(c *config.Config) {
		added = c.ToggleReadingShelf(path, title, config.ShelfGroupReading)
	})
	disp := title
	if disp == "" {
		disp = filepath.Base(path)
	}
	if added {
		w.notify(i18n.T("★ 已加入阅读架", "★ Added to Reading Shelf"), disp, "success")
	} else {
		if sameFilePathClean(w.resumeBannerPath, path) {
			w.resumeBannerPath = ""
		}
		w.notify(i18n.T("已移出阅读架", "Removed from Reading Shelf"), disp, "info")
	}
	w.refreshShelfMetaAsync(true)
}

// AddToReadingShelf 将指定文档加入阅读架的指定分组（在读 / 参考）。
func (w *WindowController) AddToReadingShelf(path, title string, group config.ShelfGroup) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	if strings.TrimSpace(title) == "" {
		if t, _, mod := workspace.ExtractDocSummary(path); t != "" || mod > 0 {
			title = t
			if w.Sidebar != nil {
				w.Sidebar.UpdateShelfMeta(path, t, mod)
			}
		}
	}
	w.updateConfig(func(c *config.Config) {
		c.AddReadingShelfItem(path, title, group)
	})
	grpName := i18n.T("在读", "Reading")
	if group == config.ShelfGroupRef {
		grpName = i18n.T("参考", "Reference")
	}
	disp := title
	if disp == "" {
		disp = filepath.Base(path)
	}
	w.notify(i18n.T("★ 已加入阅读架 · ", "★ Added to Shelf · ")+grpName, disp, "success")
	w.refreshShelfMetaAsync(true)
}

// SetReadingShelfGroup 在「在读」与「参考」两个分组之间移动阅读架条目。
func (w *WindowController) SetReadingShelfGroup(path string, group config.ShelfGroup) {
	w.updateConfig(func(c *config.Config) {
		c.SetReadingShelfGroup(path, group)
	})
}

// MoveReadingShelfItem 支持在阅读架内拖拽排序、跨分组移动或从文件树拖入。
func (w *WindowController) MoveReadingShelfItem(path, title string, group config.ShelfGroup, beforePath string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	cfg := w.currentConfig()
	_, existed := cfg.FindReadingShelfItem(path)
	if strings.TrimSpace(title) == "" {
		if t, _, mod := workspace.ExtractDocSummary(path); t != "" || mod > 0 {
			title = t
			if w.Sidebar != nil {
				w.Sidebar.UpdateShelfMeta(path, t, mod)
			}
		}
	}
	w.updateConfig(func(c *config.Config) {
		c.MoveReadingShelfItem(path, title, group, beforePath)
	})
	if existed == nil {
		disp := title
		if disp == "" {
			disp = filepath.Base(path)
		}
		w.notify(i18n.T("★ 已加入阅读架", "★ Added to Reading Shelf"), disp, "success")
		w.refreshShelfMetaAsync(true)
	}
}

// ResetReadingProgress 重置某条阅读架记录的阅读进度。
func (w *WindowController) ResetReadingProgress(path string) {
	w.updateConfig(func(c *config.Config) {
		c.ResetReadingProgress(path)
	})
	if sameFilePathClean(w.resumeBannerPath, path) {
		w.resumeBannerPath = ""
	}
	w.notify(i18n.T("已重置阅读进度", "Reading Progress Reset"), filepath.Base(path), "info")
}

// checkResumeBannerOnOpen 在打开阅读架中的文档时，若有未读完的上次进度则展示「继续阅读」浮动提示条。
func (w *WindowController) checkResumeBannerOnOpen(path string) {
	w.resumeBannerPath = ""
	w.resumeBannerPct = 0
	w.resumeBannerScrollY = 0
	w.resumeBannerUpdated = false
	w.resumeBannerPage = 0
	w.resumeBannerOffset = 0
	if strings.TrimSpace(path) == "" {
		return
	}
	cfg := w.currentConfig()
	_, item := cfg.FindReadingShelfItem(path)
	if item == nil {
		return
	}
	if item.Progress > 3 && item.Progress < 100 {
		w.resumeBannerPath = filepath.Clean(path)
		w.resumeBannerPct = item.Progress
		w.resumeBannerScrollY = item.ScrollY
		w.resumeBannerPage = item.Page
		w.resumeBannerOffset = item.PageOffset
		if item.LastReadUnix > 0 {
			if info, err := os.Stat(path); err == nil && info.ModTime().Unix() > item.LastReadUnix+2 {
				w.resumeBannerUpdated = true
			}
		}
	}
}

// ApplyResumeReading 响应「继续阅读」按钮，恢复上次记录的滚动位置。
func (w *WindowController) ApplyResumeReading() {
	tab := w.activeTab()
	if tab != nil && tab.IsPDF && tab.PDF != nil {
		page, off := w.resumeBannerPage, w.resumeBannerOffset
		w.resumeBannerPath = ""
		if page > 0 {
			tab.PDF.RestorePosition(page-1, off)
		}
		return
	}
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		w.resumeBannerPath = ""
		return
	}
	pct := w.resumeBannerPct
	savedY := w.resumeBannerScrollY
	w.resumeBannerPath = ""
	if savedY > 10 {
		tab.Editor.SetScrollY(savedY)
		w.lastTrackedScrollY = savedY
		w.lastTrackedScrollPct = pct
		return
	}
	totalLines := tab.Editor.Buffer.LineCount()
	if totalLines > 1 && pct > 0 {
		targetLine := int(math.Round(float64(totalLines-1) * float64(pct) / 100.0))
		w.JumpToLine(targetLine)
	}
}

// DismissResumeReading 关闭本次打开的「继续阅读」提示条（从头阅读）。
func (w *WindowController) DismissResumeReading() {
	w.resumeBannerPath = ""
}

// trackActiveReadingProgress 在活动文档滚动时平滑更新阅读架进度与位置（防抖写盘，零帧率损耗）。
func (w *WindowController) trackActiveReadingProgress(cfg config.Config, tab *EditorTab) {
	if tab == nil || tab.Host == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	path := strings.TrimSpace(tab.Host.State().Path)
	if path == "" {
		return
	}
	_, item := cfg.FindReadingShelfItem(path)
	if item == nil {
		return
	}
	scrollY := tab.Editor.ScrollY()
	// 用户手动向下滚动后自动隐藏「从上次位置继续」提示条
	if sameFilePathClean(w.resumeBannerPath, path) && scrollY > 40 {
		w.resumeBannerPath = ""
	}
	totalLines := tab.Editor.Buffer.LineCount()
	if totalLines <= 1 {
		return
	}
	viewH := tab.Editor.ViewportHeight()
	if viewH <= 40 && tab.lastViewportH > 40 {
		viewH = float64(tab.lastViewportH)
	}
	if viewH <= 40 {
		return
	}
	lineH := float64(cfg.FontSize) * float64(cfg.LineHeight)
	docH := tab.Editor.LineTop(totalLines-1) + lineH*2
	maxScroll := docH - viewH
	if maxScroll <= 20 {
		return
	}
	pct := int(math.Round(scrollY / maxScroll * 100.0))
	if pct < 0 {
		pct = 0
	} else if pct >= 97 {
		pct = 100
	}
	if scrollY < 8 && item.Progress == 0 {
		return
	}
	if sameFilePathClean(w.lastTrackedScrollPath, path) &&
		pct == w.lastTrackedScrollPct &&
		math.Abs(scrollY-w.lastTrackedScrollY) < 48 {
		return
	}
	// 仅在真正有滚动或阅读到达底部时更新，避免刚打开在顶部 (scrollY==0) 把旧进度归零
	if scrollY < 8 && item.Progress > 0 {
		return
	}
	w.lastTrackedScrollPath = path
	w.lastTrackedScrollPct = pct
	w.lastTrackedScrollY = scrollY
	h1 := w.currentDocH1Title()
	nowUnix := time.Now().Unix()
	w.updateConfigLive(func(c *config.Config) {
		c.UpdateReadingProgress(path, h1, scrollY, pct, nowUnix)
	})
	if w.Sidebar != nil {
		w.Sidebar.UpdateShelfMeta(path, h1, nowUnix)
	}
}

// trackActivePDFReadingProgress 记录阅读架中 PDF 的页码、页内比例与整体进度（与缩放无关，可精确续读）。
func (w *WindowController) trackActivePDFReadingProgress(cfg config.Config, tab *EditorTab) {
	if tab == nil || tab.PDF == nil {
		return
	}
	path := strings.TrimSpace(tab.PDF.Path)
	_, item := cfg.FindReadingShelfItem(path)
	if item == nil {
		return
	}
	scrollY := float64(tab.PDF.Scroll.Y)
	bannerPending := sameFilePathClean(w.resumeBannerPath, path)
	if bannerPending && scrollY > 40 {
		w.resumeBannerPath = ""
		bannerPending = false
	}
	if bannerPending || (scrollY < 8 && item.Progress > 0) {
		return
	}
	page, off, pct, ok := tab.PDF.ReadPosition()
	if !ok || (scrollY < 8 && page == 0 && off < 0.02) {
		return
	}
	if sameFilePathClean(w.lastTrackedScrollPath, path) && pct == w.lastTrackedScrollPct &&
		math.Abs(scrollY-w.lastTrackedScrollY) < 48 {
		return
	}
	w.lastTrackedScrollPath = path
	w.lastTrackedScrollPct = pct
	w.lastTrackedScrollY = scrollY
	nowUnix := time.Now().Unix()
	w.updateConfigLive(func(c *config.Config) {
		c.UpdateReadingPDFPosition(path, page+1, off, pct, nowUnix)
	})
}

// ==================== 多项目后台扫描 ====================

func (w *WindowController) loadProjectRootAsync(root string, allMode bool) {
	if root == "" {
		return
	}
	w.Sidebar.MarkProjectLoading(root, allMode)
	scan := func(target string) (*workspace.TreeIndex, error) {
		if allMode {
			return workspace.NewShallowAllIndex(target)
		}
		return workspace.NewShallowIndex(target)
	}
	if w.Win == nil {
		var idx *workspace.TreeIndex
		err := w.Guard.RunWithError("sidebar", func() error {
			var e error
			idx, e = scan(root)
			return e
		})
		w.Sidebar.ApplyProjectIndex(root, idx, allMode, err)
		return
	}
	go func(target string) {
		var idx *workspace.TreeIndex
		err := w.Guard.RunWithError("sidebar", func() error {
			var e error
			idx, e = scan(target)
			return e
		})
		w.runOnUI(func() {
			w.Sidebar.ApplyProjectIndex(target, idx, allMode, err)
		})
	}(root)
}

func (w *WindowController) loadProjectSubDirAsync(root, dir string, allMode bool) {
	if dir == "" {
		return
	}
	listFn := func(target string) ([]workspace.Entry, error) {
		if allMode {
			return workspace.ListDirAll(target)
		}
		return workspace.ListDir(target)
	}
	if w.Win == nil {
		var entries []workspace.Entry
		err := w.Guard.RunWithError("sidebar", func() error {
			var e error
			entries, e = listFn(dir)
			return e
		})
		w.Sidebar.ApplyProjectDirEntries(root, dir, entries, allMode, err)
		return
	}
	go func(r, target string) {
		var entries []workspace.Entry
		err := w.Guard.RunWithError("sidebar", func() error {
			var e error
			entries, e = listFn(target)
			return e
		})
		w.runOnUI(func() {
			w.Sidebar.ApplyProjectDirEntries(r, target, entries, allMode, err)
		})
	}(root, dir)
}

func (w *WindowController) loadProjectReadmesAsync(root string) {
	if root == "" {
		return
	}
	w.Sidebar.MarkProjectReadmesLoading(root)
	if w.Win == nil {
		docs := workspace.ScanReadmes(root, 400)
		w.Sidebar.ApplyProjectReadmes(root, docs)
		return
	}
	go func(target string) {
		docs := workspace.ScanReadmes(target, 400)
		w.runOnUI(func() {
			w.Sidebar.ApplyProjectReadmes(target, docs)
		})
	}(root)
}

func (w *WindowController) refreshShelfMetaAsync(force bool) {
	if w.Sidebar == nil {
		return
	}
	cfg := w.currentConfig()
	if len(cfg.ReadingShelf) == 0 {
		return
	}
	if !force && (w.shelfMetaLoading || time.Since(w.shelfMetaLoadedAt) < 15*time.Second) {
		return
	}
	items := make([]config.ReadingShelfItem, len(cfg.ReadingShelf))
	copy(items, cfg.ReadingShelf)
	w.shelfMetaLoading = true
	scan := func() []struct {
		path  string
		title string
		mod   int64
	} {
		out := make([]struct {
			path  string
			title string
			mod   int64
		}, 0, len(items))
		for _, it := range items {
			title, _, mod := workspace.ExtractDocSummary(it.Path)
			out = append(out, struct {
				path  string
				title string
				mod   int64
			}{path: it.Path, title: title, mod: mod})
		}
		return out
	}
	applyRes := func(res []struct {
		path  string
		title string
		mod   int64
	}) {
		var fixTitles map[string]string
		for _, r := range res {
			w.Sidebar.UpdateShelfMeta(r.path, r.title, r.mod)
			if workspace.IsPDFFile(r.path) && r.title != "" {
				if fixTitles == nil {
					fixTitles = make(map[string]string)
				}
				fixTitles[filepath.Clean(r.path)] = r.title
			}
		}
		if len(fixTitles) > 0 {
			cfgCur := w.currentConfig()
			dirtyTitle := false
			for _, it := range cfgCur.ReadingShelf {
				if workspace.IsPDFFile(it.Path) && (strings.TrimSpace(it.Title) == "" || strings.ContainsRune(it.Title, '\uFFFD')) {
					dirtyTitle = true
					break
				}
			}
			if dirtyTitle {
				w.updateConfig(func(c *config.Config) {
					for i := range c.ReadingShelf {
						if workspace.IsPDFFile(c.ReadingShelf[i].Path) &&
							(strings.TrimSpace(c.ReadingShelf[i].Title) == "" || strings.ContainsRune(c.ReadingShelf[i].Title, '\uFFFD')) {
							if cleanTitle, ok := fixTitles[filepath.Clean(c.ReadingShelf[i].Path)]; ok {
								c.ReadingShelf[i].Title = cleanTitle
							}
						}
					}
				})
			}
		}
		w.shelfMetaLoading = false
		w.shelfMetaLoadedAt = time.Now()
	}
	if w.Win == nil {
		applyRes(scan())
		return
	}
	go func() {
		res := scan()
		w.runOnUI(func() {
			applyRes(res)
		})
	}()
}

// ==================== 工作区管理面板（Quick Pick） ====================

// OpenWorkspacePalette 打开多项目工作区管理与切换面板。
func (w *WindowController) OpenWorkspacePalette() {
	w.QuickFinderOpen = false
	w.Settings.Close()
	w.Palette.OpenStep(w.workspaceManagerStep())
}

func (w *WindowController) workspaceManagerStep() palette.Step {
	return palette.Step{
		Title:       i18n.T("工作区与多项目管理", "Workspaces & Multi-Project"),
		Placeholder: i18n.T("切换工作区、添加项目文件夹或将最近文件夹加入工作区…", "Switch workspace, add project folder, or attach recent folder…"),
		Items: func() []palette.Item {
			cfg := w.currentConfig()
			roots := w.activeWorkspaceRoots(cfg)
			out := make([]palette.Item, 0, 16)

			out = append(out,
				palette.Item{
					ID: "ws-add-proj", Category: i18n.T("操作", "Action"), Title: i18n.T("添加项目文件夹到当前工作区…", "Add Project Folder to Workspace…"),
					Desc: i18n.T("保留已有项目，挂载更多代码仓库/文档目录以便跨项目翻阅 README", "Keep current projects and mount more repos/doc folders for cross-project reading"),
					Run:  func() bool { w.AddProjectFolderDialog(); return false },
				},
				palette.Item{
					ID: "ws-new", Category: i18n.T("操作", "Action"), Title: i18n.T("新建独立多项目工作区…", "New Multi-Project Workspace…"),
					Desc: i18n.T("选择一个文件夹作为新工作区的首个项目", "Choose a folder as the first project of the new workspace"),
					Run:  func() bool { w.CreateWorkspaceFromFolderDialog(); return false },
				},
			)

			// 已保存的多项目工作区
			for _, ws := range cfg.Workspaces {
				item := ws
				tag := i18n.Tf("%d 个项目", "%d projects", len(item.Roots))
				if item.ID == cfg.ActiveWorkspaceID {
					tag = i18n.T("当前 · ", "Active · ") + tag
				}
				names := make([]string, 0, len(item.Roots))
				for _, r := range item.Roots {
					names = append(names, filepath.Base(r))
				}
				out = append(out, palette.Item{
					ID: "ws-switch-" + item.ID, Category: i18n.T("工作区", "Workspace"), Title: item.Name,
					Desc: strings.Join(names, " · "), ValueText: tag,
					Keywords: item.Name + " " + strings.Join(names, " "),
					Run:      func() bool { w.SwitchWorkspace(item.ID); return false },
				})
			}

			// 当前工作区已挂载的项目（可直接移除）
			if len(roots) > 1 {
				for i, r := range roots {
					dir := r
					out = append(out, palette.Item{
						ID: fmt.Sprintf("ws-rm-%d", i), Category: i18n.T("移除项目", "Remove"),
						Title: i18n.Tf("从工作区移除「%s」", "Remove \"%s\" from Workspace", filepath.Base(dir)),
						Desc:  dir, ValueText: i18n.T("不删磁盘", "Keep files"),
						Run: func() bool { w.RemoveProjectFolder(dir); return true },
					})
				}
			}

			// 将最近打开的文件夹一键加入当前工作区
			for i, dir := range cfg.RecentFolders {
				d := dir
				alreadyIn := false
				for _, r := range roots {
					if sameFilePathClean(r, d) {
						alreadyIn = true
						break
					}
				}
				if alreadyIn {
					continue
				}
				out = append(out, palette.Item{
					ID: fmt.Sprintf("ws-add-rec-%d", i), Category: i18n.T("快捷加入", "Quick Add"),
					Title: i18n.Tf("加入项目「%s」", "Add Project \"%s\"", filepath.Base(d)),
					Desc:  d, ValueText: i18n.T("+ 挂载", "+ Mount"),
					Run: func() bool { w.AddProjectFolder(d); return true },
				})
			}
			return out
		},
	}
}

// ==================== 全局跨项目快速查找浮层（Ctrl+P） ====================

// OpenQuickOpenPalette 打开升级版跨项目快速查找浮层（Ctrl+P）：
// 支持 @项目名 筛选、Tab 切换仅 README、Ctrl+D 直接加入/移出阅读架。
func (w *WindowController) OpenQuickOpenPalette() {
	w.Palette.Close()
	w.Settings.Close()
	w.WorkspaceSearchOpen = false
	w.QuickFinderOpen = true
	w.qfQuery = ""
	w.qfLastQuery = ""
	w.qfSelected = 0
	w.qfScroll.Y = 0
	w.qfScrollPending = false
	w.qfFocusNeeded = true
	w.loadQuickFinderDocsAsync()
}

// CloseQuickFinder 关闭跨项目快速查找浮层。
func (w *WindowController) CloseQuickFinder() {
	w.QuickFinderOpen = false
}

func (w *WindowController) loadQuickFinderDocsAsync() {
	w.qfGen++
	gen := w.qfGen
	cfg := w.currentConfig()
	roots := w.activeWorkspaceRoots(cfg)
	shelfSet := make(map[string]bool, len(cfg.ReadingShelf))
	for _, it := range cfg.ReadingShelf {
		shelfSet[strings.ToLower(filepath.Clean(it.Path))] = true
	}

	collect := func() []qfDocEntry {
		seen := make(map[string]bool)
		var out []qfDocEntry
		perRootLimit := 600
		if len(roots) > 3 {
			perRootLimit = 350
		}
		for idx, root := range roots {
			projName := filepath.Base(filepath.Clean(root))
			docs := workspace.ScanDocs(root, perRootLimit, true)
			for _, d := range docs {
				k := strings.ToLower(filepath.Clean(d.Path))
				if seen[k] {
					continue
				}
				seen[k] = true
				out = append(out, qfDocEntry{
					Path:        d.Path,
					Root:        root,
					ProjectName: projName,
					ProjectIdx:  idx,
					RelPath:     d.RelPath,
					Title:       d.Title,
					Subtitle:    d.Subtitle,
					IsReadme:    d.IsReadme,
					OnShelf:     shelfSet[k],
				})
			}
		}
		// 补充阅读架中来自其他工作区的文档，保证跨工作区永远可搜
		for _, it := range cfg.ReadingShelf {
			k := strings.ToLower(filepath.Clean(it.Path))
			if seen[k] {
				continue
			}
			seen[k] = true
			title := it.Title
			sub := ""
			if title == "" {
				title, sub, _ = workspace.ExtractDocSummary(it.Path)
			}
			out = append(out, qfDocEntry{
				Path:        it.Path,
				ProjectName: filepath.Base(filepath.Dir(it.Path)),
				ProjectIdx:  -1,
				RelPath:     filepath.Base(it.Path),
				Title:       title,
				Subtitle:    sub,
				IsReadme:    workspace.IsReadmeFile(it.Path),
				OnShelf:     true,
			})
		}
		return out
	}

	if w.Win == nil {
		w.qfDocs = collect()
		w.qfLoading = false
		return
	}
	w.qfLoading = true
	go func() {
		entries := collect()
		w.runOnUI(func() {
			if w.qfGen != gen {
				return
			}
			w.qfDocs = entries
			w.qfLoading = false
		})
	}()
}

// buildQuickFinderGroups 计算当前查询词与芯片过滤下的分组候选列表（供渲染与单测复用）。
type qfGroup struct {
	Label string
	Items []qfDocEntry
}

func (w *WindowController) buildQuickFinderGroups(cfg config.Config) ([]qfGroup, []qfDocEntry, string) {
	roots := w.activeWorkspaceRoots(cfg)
	shelfMap := make(map[string]config.ReadingShelfItem, len(cfg.ReadingShelf))
	for _, it := range cfg.ReadingShelf {
		shelfMap[strings.ToLower(filepath.Clean(it.Path))] = it
	}

	raw := strings.TrimSpace(w.qfQuery)
	fields := strings.Fields(strings.ToLower(raw))
	projPrefix := ""
	var tokens []string
	for _, f := range fields {
		if strings.HasPrefix(f, "@") && len(f) > 1 {
			projPrefix = strings.TrimPrefix(f, "@")
			continue
		}
		tokens = append(tokens, f)
	}

	makeEntryFromPath := func(path, storedTitle string) qfDocEntry {
		cleanP := filepath.Clean(path)
		k := strings.ToLower(cleanP)
		for _, d := range w.qfDocs {
			if strings.ToLower(filepath.Clean(d.Path)) == k {
				d.OnShelf = shelfMap[k].Path != ""
				return d
			}
		}
		projIdx := -1
		projName := filepath.Base(filepath.Dir(cleanP))
		relPath := filepath.Base(cleanP)
		for i, r := range roots {
			if isSubPath(r, cleanP) {
				projIdx = i
				projName = filepath.Base(filepath.Clean(r))
				if rel, err := filepath.Rel(r, cleanP); err == nil {
					relPath = filepath.ToSlash(rel)
				}
				break
			}
		}
		title := storedTitle
		if title == "" && w.Sidebar != nil {
			title = w.Sidebar.ShelfTitles[k]
		}
		return qfDocEntry{
			Path:        cleanP,
			ProjectName: projName,
			ProjectIdx:  projIdx,
			RelPath:     relPath,
			Title:       title,
			IsReadme:    workspace.IsReadmeFile(cleanP),
			OnShelf:     shelfMap[k].Path != "",
		}
	}

	// 空输入且未开启筛选芯片时：展示「★ 阅读架」+「最近打开」
	if raw == "" && !w.qfOnlyReadme && !w.qfOnlyShelf {
		var groups []qfGroup
		var flat []qfDocEntry
		if len(cfg.ReadingShelf) > 0 {
			shelfEntries := make([]qfDocEntry, 0, len(cfg.ReadingShelf))
			for _, it := range cfg.ReadingShelf {
				e := makeEntryFromPath(it.Path, it.Title)
				e.OnShelf = true
				shelfEntries = append(shelfEntries, e)
			}
			groups = append(groups, qfGroup{Label: i18n.T("★ 阅读架", "★ Reading Shelf"), Items: shelfEntries})
			flat = append(flat, shelfEntries...)
		}
		var recEntries []qfDocEntry
		for _, rf := range cfg.RecentFiles {
			k := strings.ToLower(filepath.Clean(rf))
			if _, on := shelfMap[k]; on {
				continue
			}
			recEntries = append(recEntries, makeEntryFromPath(rf, ""))
			if len(recEntries) >= 6 {
				break
			}
		}
		if len(recEntries) > 0 {
			groups = append(groups, qfGroup{Label: i18n.T("最近打开", "Recent Files"), Items: recEntries})
			flat = append(flat, recEntries...)
		}
		// 补充展示尚未出现在阅读架/最近打开中的工作区文档（README 优先），打开 Ctrl+P 即可一眼浏览
		if len(w.qfDocs) > 0 {
			seenFlat := make(map[string]bool, len(flat))
			for _, f := range flat {
				seenFlat[strings.ToLower(filepath.Clean(f.Path))] = true
			}
			var rest []qfDocEntry
			for _, d := range w.qfDocs {
				if seenFlat[strings.ToLower(filepath.Clean(d.Path))] {
					continue
				}
				rest = append(rest, d)
				if len(rest) >= 24 {
					break
				}
			}
			if len(rest) > 0 {
				groups = append(groups, qfGroup{Label: i18n.T("工作区文档", "Workspace Docs"), Items: rest})
				flat = append(flat, rest...)
			}
		}
		return groups, flat, projPrefix
	}

	// 模糊检索过滤 + 排序（阅读架 > README > 路径更短）
	var matched []qfDocEntry
	for _, d := range w.qfDocs {
		k := strings.ToLower(filepath.Clean(d.Path))
		d.OnShelf = shelfMap[k].Path != ""
		if projPrefix != "" && !strings.HasPrefix(strings.ToLower(d.ProjectName), projPrefix) {
			continue
		}
		if w.qfOnlyReadme && !d.IsReadme {
			continue
		}
		if w.qfOnlyShelf && !d.OnShelf {
			continue
		}
		if len(tokens) > 0 {
			hay := strings.ToLower(d.ProjectName + " " + d.RelPath + " " + d.Title + " " + d.Subtitle)
			ok := true
			for _, tok := range tokens {
				if !strings.Contains(hay, tok) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}
		matched = append(matched, d)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].OnShelf != matched[j].OnShelf {
			return matched[i].OnShelf
		}
		if matched[i].IsReadme != matched[j].IsReadme {
			return matched[i].IsReadme
		}
		if len(matched[i].RelPath) != len(matched[j].RelPath) {
			return len(matched[i].RelPath) < len(matched[j].RelPath)
		}
		return strings.ToLower(matched[i].RelPath) < strings.ToLower(matched[j].RelPath)
	})
	if len(matched) > 120 {
		matched = matched[:120]
	}
	if len(matched) == 0 {
		return nil, nil, projPrefix
	}
	return []qfGroup{{Label: i18n.Tf("%d 个结果", "%d results", len(matched)), Items: matched}}, matched, projPrefix
}

func (w *WindowController) renderQuickFinderOverlay(c *ui.Context, cfg config.Config) {
	if !w.QuickFinderOpen {
		return
	}
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}
	shadowColor := ui.RGBA(15, 23, 42, 0.20)
	if t.Dark {
		shadowColor = ui.RGBA(0, 0, 0, 0.56)
	}
	starGold := ui.RGB(229, 169, 60)
	readmeGreen := ui.RGB(47, 158, 99)

	_, _ = uianim.Dialog(c, "qf-dialog", &w.QuickFinderOpen, ui.RGBA(15, 23, 42, 0.14), uianim.BackdropFast(), uianim.ModalDropDown(), func(modal, panel ui.Element) {
		if panel.OverlayShortcut(ui.Cmd, ui.KeyP) || (ui.Cmd != ui.Ctrl && panel.OverlayShortcut(ui.Ctrl, ui.KeyP)) {
			w.CloseQuickFinder()
			return
		}
		if panel.OverlayShortcut(0, ui.KeyTab) {
			w.qfOnlyReadme = !w.qfOnlyReadme
			w.qfSelected = 0
			w.qfScroll.Y = 0
			w.qfScrollPending = true
			c.AnimationFrame()
		}

		modal.Justify(ui.Start).AlignItems(ui.Center).Padding(46, 16, 0, 16).TransformOrigin(0.5, 0.12)
		panel.Width(640).MaxHeight(540).Radius(13).
			Background(t.Background).Border(1, t.Border).
			Shadow(0, 18, 44, 0, shadowColor).Clip()

		groups, flat, activeProjPrefix := w.buildQuickFinderGroups(cfg)

		if w.qfQuery != w.qfLastQuery {
			w.qfSelected = 0
			w.qfScroll.Y = 0
			w.qfScrollPending = true
			w.qfLastQuery = w.qfQuery
		}
		if len(flat) == 0 {
			w.qfSelected = 0
		} else if w.qfSelected >= len(flat) {
			w.qfSelected = len(flat) - 1
		} else if w.qfSelected < 0 {
			w.qfSelected = 0
		}

		// Ctrl+D 快速将当前选中结果加入 / 移出阅读架（不关闭浮层）
		if len(flat) > 0 && (panel.OverlayShortcut(ui.Cmd, ui.KeyD) || (ui.Cmd != ui.Ctrl && panel.OverlayShortcut(ui.Ctrl, ui.KeyD))) {
			sel := flat[w.qfSelected]
			w.ToggleReadingShelf(sel.Path, sel.Title)
			c.AnimationFrame()
		}

		// 键盘上下导航
		if len(flat) > 0 {
			if c.Shortcut(0, ui.KeyDown) {
				w.qfSelected = (w.qfSelected + 1) % len(flat)
				w.qfScrollPending = true
			}
			if c.Shortcut(0, ui.KeyUp) {
				w.qfSelected = (w.qfSelected - 1 + len(flat)) % len(flat)
				w.qfScrollPending = true
			}
			if c.Shortcut(0, ui.KeyPageDown) {
				w.qfSelected = min(len(flat)-1, w.qfSelected+8)
				w.qfScrollPending = true
			}
			if c.Shortcut(0, ui.KeyPageUp) {
				w.qfSelected = max(0, w.qfSelected-8)
				w.qfScrollPending = true
			}
		}

		// 1. 顶部搜索输入框
		ui.Row(c).FillWidth().Padding(10, 14).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Icon(c, icons.Search).FontSize(fs + 2).TextColor(t.TextMuted)
			inp := ui.TextInput(c.Key("qf-input"), &w.qfQuery).
				Placeholder(i18n.T("跨项目查找文档，如：core readme · @项目名 限定项目 · 空格分词", "Search docs across projects, e.g. core readme · @project · space-separated")).
				FontSize(fs + 1).Border(0, ui.Transparent).Background(ui.Transparent).FocusRing(false).Grow(1).AutoFocus()
			if w.qfFocusNeeded {
				inp.Focus()
				w.qfFocusNeeded = false
			}
			if inp.Submitted() && len(flat) > 0 {
				target := flat[w.qfSelected]
				w.CloseQuickFinder()
				if err := w.OpenFileInPlace(target.Path); err != nil {
					w.notify(i18n.T("打开文件失败", "Failed to open file"), err.Error(), "error")
				}
				return
			}
		})

		// 2. 筛选芯片栏（仅 README / ★ 仅阅读架 / 各项目色标芯片）
		roots := w.activeWorkspaceRoots(cfg)
		ui.Row(c).FillWidth().Padding(7, 12).Gap(6).AlignItems(ui.Center).Wrap().
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.75)).Children(func() {
			renderChip := func(key, label string, active bool, dotCol *ui.Color, onClick func()) {
				chip := ui.Row(c.Key(key)).Padding(2.5, 9).Gap(5).Radius(12).AlignItems(ui.Center).Cursor(ui.CursorPointer)
				if active {
					chip.Background(t.Accent.Alpha(0.14)).Border(1, t.Accent.Alpha(0.55))
				} else if chip.Hovered() {
					chip.Background(t.Border.Alpha(0.32)).Border(1, t.Border)
				} else {
					chip.Background(t.Surface).Border(1, t.Border.Alpha(0.85))
				}
				chip.Children(func() {
					if dotCol != nil {
						ui.Box(c).Size(6.5, 6.5).Radius(2).Background(*dotCol).Shrink(0)
					}
					txt := ui.Text(c, label).FontSize(fs - 1.2).SingleLine()
					if active {
						txt.Bold().TextColor(t.Accent)
					} else {
						txt.TextColor(t.TextMuted)
					}
				})
				if chip.Clicked() {
					onClick()
					w.qfSelected = 0
					w.qfScroll.Y = 0
					w.qfFocusNeeded = true
					c.AnimationFrame()
				}
			}

			renderChip("qf-chip-readme", i18n.T("仅 README", "README only"), w.qfOnlyReadme, nil, func() {
				w.qfOnlyReadme = !w.qfOnlyReadme
			})
			renderChip("qf-chip-shelf", i18n.T("★ 仅阅读架", "★ Shelf only"), w.qfOnlyShelf, nil, func() {
				w.qfOnlyShelf = !w.qfOnlyShelf
			})

			if len(roots) > 0 {
				ui.Box(c).Width(1).Height(13).Background(t.Border).Margin(0, 2)
				limit := min(len(roots), 6)
				for i := 0; i < limit; i++ {
					pName := filepath.Base(filepath.Clean(roots[i]))
					pCol := sidebar.ProjectColor(i)
					active := activeProjPrefix != "" && strings.HasPrefix(strings.ToLower(pName), activeProjPrefix)
					pn := pName
					renderChip(fmt.Sprintf("qf-chip-p-%d", i), pn, active, &pCol, func() {
						// 切换 @项目名 前缀
						cleaned := removeAtProjectToken(w.qfQuery)
						if active {
							w.qfQuery = cleaned
						} else {
							w.qfQuery = strings.TrimSpace("@"+pn+" "+cleaned) + " "
						}
					})
				}
			}
		})

		// 3. 结果列表
		shouldScroll := w.qfScrollPending
		w.qfScrollPending = false

		ui.Scroll(c.Key("qf-scroll")).TrackScroll(&w.qfScroll).MaxHeight(350).FillWidth().Padding(4, 0, 6, 0).Children(func() {
			if w.qfLoading && len(flat) == 0 {
				ui.Column(c).FillWidth().Padding(28).Center().Children(func() {
					ui.Text(c, i18n.T("正在索引工作区文档…", "Indexing workspace docs…")).FontSize(fs).TextColor(t.TextMuted)
				})
				return
			}
			if len(flat) == 0 {
				ui.Column(c).FillWidth().Padding(28).Gap(6).Center().Children(func() {
					msg := i18n.T("没有匹配的文档", "No matching documents")
					if len(roots) == 0 && len(cfg.ReadingShelf) == 0 {
						msg = i18n.T("尚未打开项目文件夹，可先添加项目到工作区", "No project folder open yet. Add a project to your workspace first.")
					}
					ui.Text(c, msg).FontSize(fs).TextColor(t.TextMuted)
				})
				return
			}

			ui.Column(c).FillWidth().Gap(1).Children(func() {
				flatIdx := 0
				for _, grp := range groups {
					ui.Text(c, grp.Label).FontSize(fs - 1.8).Bold().TextColor(t.TextMuted.Alpha(0.8)).
						Padding(7, 16, 3, 16)
					for _, item := range grp.Items {
						idx := flatIdx
						flatIdx++
						it := item
						selected := idx == w.qfSelected

						row := ui.Row(c.Key(fmt.Sprintf("qf-row-%d-%s", idx, it.Path))).
							Margin(0, 6).Padding(6, 10).Gap(9).Radius(7).
							AlignItems(ui.Center).Cursor(ui.CursorPointer)
						if selected {
							row.Background(t.Accent.Alpha(0.14))
						} else if row.Hovered() {
							row.Background(t.Border.Alpha(0.26))
						}

						var starClicked bool
						row.Children(func() {
							if it.IsReadme {
								ui.Icon(c, icons.BookOpen).FontSize(fs + 2).TextColor(readmeGreen)
							} else {
								ui.Icon(c, icons.FileText).FontSize(fs + 1.5).TextColor(t.Accent.Alpha(0.85))
							}

							dispTitle := it.Title
							if dispTitle == "" {
								dispTitle = filepath.Base(it.Path)
							}
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
									tt := ui.Text(c, dispTitle).FontSize(fs + 0.2).Bold().SingleLine()
									if selected {
										tt.TextColor(t.Accent)
									} else {
										tt.TextColor(t.Text)
									}
									if it.Subtitle != "" {
										ui.Text(c, it.Subtitle).FontSize(fs - 1.5).TextColor(t.TextMuted.Alpha(0.82)).SingleLine().Grow(1)
									} else {
										ui.Box(c).Grow(1)
									}
								})
								ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
									dotCol := t.TextMuted.Alpha(0.45)
									if it.ProjectIdx >= 0 {
										dotCol = sidebar.ProjectColor(it.ProjectIdx)
									}
									ui.Box(c).Size(6.5, 6.5).Radius(2).Background(dotCol).Shrink(0)
									ui.Text(c, it.ProjectName+" / "+it.RelPath).FontSize(fs - 1.5).
										TextColor(t.TextMuted).SingleLine().Grow(1)
								})
							})

							if selected && !it.OnShelf {
								ui.Text(c, i18n.T("Ctrl+D 加入", "Ctrl+D Shelf")).FontSize(fs - 2).TextColor(t.TextMuted.Alpha(0.85)).Shrink(0)
							}
							starBtn := ui.Button(c.Key(fmt.Sprintf("qf-star-%d-%s", idx, it.Path)), "").
								Label(func() string {
									if it.OnShelf {
										return i18n.T("移出阅读架 (Ctrl+D)", "Remove from Reading Shelf (Ctrl+D)")
									}
									return i18n.T("加入阅读架 (Ctrl+D)", "Add to Reading Shelf (Ctrl+D)")
								}()).Size(24, 24).Padding(0).Radius(6).Center().
								Border(0, ui.Transparent).Background(ui.Transparent)
							if it.OnShelf {
								starBtn.TextColor(starGold)
							} else {
								starBtn.TextColor(t.TextMuted.Alpha(0.75))
							}
							if starBtn.Hovered() {
								starBtn.Background(starGold.Alpha(0.18)).TextColor(starGold)
							}
							starBtn.Children(func() {
								if it.OnShelf {
									ui.Icon(c, icons.StarFilled).FontSize(fs + 0.5)
								} else {
									ui.Icon(c, icons.Star).FontSize(fs + 0.5)
								}
							})
							if starBtn.Clicked() {
								starClicked = true
							}
						})

						if selected && shouldScroll {
							row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
						}
						if starClicked {
							w.ToggleReadingShelf(it.Path, it.Title)
							c.AnimationFrame()
							continue
						}
						if row.Clicked() {
							w.CloseQuickFinder()
							if err := w.OpenFileInPlace(it.Path); err != nil {
								w.notify(i18n.T("打开文件失败", "Failed to open file"), err.Error(), "error")
							}
							return
						}
					}
				}
			})
		})

		// 4. 底部快捷键说明条
		ui.Row(c).FillWidth().Padding(6, 14).Gap(12).AlignItems(ui.Center).
			Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			ui.Text(c, i18n.T("↑↓ 选择 · Enter 打开 · Ctrl+D 加入/移出阅读架 · Tab 仅 README · Esc 关闭", "↑↓ Navigate · Enter Open · Ctrl+D Shelf · Tab README only · Esc Close")).
				FontSize(fs - 1.5).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, i18n.Tf("%d 项", "%d items", len(flat))).FontSize(fs - 1.5).TextColor(t.TextMuted)
		})
	})
}

func removeAtProjectToken(q string) string {
	var keep []string
	for _, f := range strings.Fields(q) {
		if strings.HasPrefix(f, "@") {
			continue
		}
		keep = append(keep, f)
	}
	return strings.Join(keep, " ")
}

func sameFilePathClean(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// renderResumeReadingBanner 在打开阅读架中未读完的文档时，在画布顶部居中展示轻盈浮动继续阅读条。
func (w *WindowController) renderResumeReadingBanner(c *ui.Context, cfg config.Config, tab *EditorTab, topOffset float32) {
	if tab == nil || tab.Host == nil || w.resumeBannerPath == "" {
		return
	}
	if !sameFilePathClean(tab.Host.State().Path, w.resumeBannerPath) {
		return
	}
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}
	shadowColor := ui.RGBA(15, 23, 42, 0.14)
	if t.Dark {
		shadowColor = ui.RGBA(0, 0, 0, 0.45)
	}
	msg := i18n.Tf("上次读到 %d%%", "Last read at %d%%", w.resumeBannerPct)
	if tab.IsPDF && w.resumeBannerPage > 0 {
		msg = i18n.Tf("上次读到第 %d 页 · %d%%", "Last read at page %d · %d%%", w.resumeBannerPage, w.resumeBannerPct)
	}
	if w.resumeBannerUpdated {
		msg += i18n.T(" · 文档在此后有更新", " · Document updated since")
	}

	ui.Row(c.Key("resume-reading-banner-wrap")).Absolute().Top(topOffset).Left(0).Right(0).
		Justify(ui.Center).PassThrough().Transition(uianim.FloatingDrop()).Children(func() {
		ui.Row(c.Key("resume-reading-banner")).Padding(6, 10, 6, 12).Gap(10).Radius(9).AlignItems(ui.Center).
			Background(t.Background).Border(1, t.Border).Shadow(0, 8, 22, 0, shadowColor).Children(func() {
			ui.Icon(c, icons.BookOpen).FontSize(fs + 1).TextColor(t.Accent)
			ui.Text(c, msg).FontSize(fs - 0.5).Bold().TextColor(t.Text)
			if ui.PrimaryButton(c.Key("resume-go"), i18n.T("继续阅读", "Resume")).FontSize(fs - 1).Padding(3, 10).Radius(6).Clicked() {
				w.ApplyResumeReading()
				c.AnimationFrame()
			}
			dismissBtn := ui.Button(c.Key("resume-dismiss"), i18n.T("从头看", "Start Over")).FontSize(fs - 1).Padding(3, 8).Radius(6).
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
			if dismissBtn.Hovered() {
				dismissBtn.Background(t.Border.Alpha(0.35)).TextColor(t.Text)
			}
			if dismissBtn.Clicked() {
				w.DismissResumeReading()
				c.AnimationFrame()
			}
		})
	})
}
