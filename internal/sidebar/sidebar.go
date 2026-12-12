// Package sidebar 实现突出清晰的左侧圆弧卡片边栏：
//   - 高对比度分段胶囊页签（大纲 / 文件）带清晰矢量图标，一眼辨识当前视图
//   - 大纲带左侧强调色定位条与清晰标题层级；文件树带目录工具条（打开文件夹/刷新）与 VS Code 彩色图标
//   - 右键菜单支持原地打开、默认程序打开、资源管理器定位与切换最近项目
package sidebar

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/outline"
	"github.com/Liubruh/mdMygo/internal/pdfengine"
	"github.com/Liubruh/mdMygo/internal/search"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo/ui"
)

// DraggedFile 表示从左侧文件树或标签栏拖拽出的文件载荷，供编辑区分屏拖放接收。
type DraggedFile struct {
	Path string
}

type shelfDragPayload interface {
	shelfDragMarker()
}

func (DraggedFile) shelfDragMarker() {}

// InlineAction 表示侧边栏文件树顶部内联输入框的当前操作类型。
type InlineAction int

const (
	InlineNone InlineAction = iota
	InlineNewFile
	InlineNewFolder
	InlineRename
)

// State 保存文件树索引与展开/选中状态。
type State struct {
	Tree         *workspace.TreeIndex
	PendingRoot  string          // 待懒加载的工作区根目录（窗口创建前零磁盘扫描）
	LoadingRoot  string          // 正在异步浅扫的根目录
	LoadingDirs  map[string]bool // 正在异步按需加载的子目录
	TreeOutline  ui.OutlineState[string]
	DraggingPath string
	LastError    string

	// 大纲搜索筛选、章节折叠与视口自动跟随状态
	OutlineFilter       string
	FileFilter          string
	CollapsedHeadings   map[string]bool
	lastActiveHeadingID string
	activeSearchHitIdx  int
	pdfThumbsScroll     ui.ScrollState

	// 多项目工作区与 README 阅读架状态
	ProjectRootsList  []string
	ProjectTrees      map[string]*workspace.TreeIndex
	ProjectAllTrees   map[string]*workspace.TreeIndex
	ProjectReadmes    map[string][]workspace.DocMeta
	LoadingRoots      map[string]bool
	FailedRoots       map[string]string
	LoadingReadmes    map[string]bool
	CollapsedProjects map[string]bool
	ShelfCollapsed    bool
	ShelfModTimes     map[string]int64
	ShelfTitles       map[string]string

	// 内联新建文件 / 新建文件夹 / 重命名状态
	InlineMode      InlineAction
	InlineTargetDir string // 新建时的父目录，或重命名时的原完整路径
	InlineDraft     string
	InlineNeedFocus bool

	// 侧边栏页签切换方向动画状态
	lastTab            config.SidebarTab
	tabDir             float32
	pdfOutlineSub      string // "toc" | "thumbs"
	pdfSearchNeedFocus bool
}

// FocusPDFSearch 在下次渲染侧边栏 PDF 搜索页签时自动将键盘焦点置于搜索框。
func (s *State) FocusPDFSearch() {
	if s != nil {
		s.pdfSearchNeedFocus = true
	}
}

type (
	sbPillMatchKey     struct{}
	outlineBarMatchKey struct{}
)

func sidebarTabOrder(tab config.SidebarTab) int {
	switch tab {
	case config.SidebarFiles:
		return 1
	case config.SidebarSearch:
		return 2
	default:
		return 0
	}
}

// New 创建侧边栏状态。
func New() *State {
	// 不启用 List.Selected 内置深色选中条，统一以 ActivePath 驱动单源高亮，彻底避免双重高亮与切换延迟。
	return &State{
		activeSearchHitIdx: -1,
		LoadingDirs:        make(map[string]bool),
		CollapsedHeadings:  make(map[string]bool),
		ProjectTrees:       make(map[string]*workspace.TreeIndex),
		ProjectAllTrees:    make(map[string]*workspace.TreeIndex),
		ProjectReadmes:     make(map[string][]workspace.DocMeta),
		LoadingRoots:       make(map[string]bool),
		FailedRoots:        make(map[string]string),
		LoadingReadmes:     make(map[string]bool),
		CollapsedProjects:  make(map[string]bool),
		ShelfModTimes:      make(map[string]int64),
		ShelfTitles:        make(map[string]string),
	}
}

// RootPath 返回当前工作区根目录（优先返回已加载树根目录，其次返回待懒加载目录）。
func (s *State) RootPath() string {
	if s == nil {
		return ""
	}
	if s.Tree != nil && s.Tree.Root != "" {
		return s.Tree.Root
	}
	return s.PendingRoot
}

// SetPendingRoot 记录工作区根目录但不触发磁盘扫描，等待切至「文件」页签或异步浅扫时再加载。
func (s *State) SetPendingRoot(root string) {
	if s == nil {
		return
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	root = filepath.Clean(root)
	if s.Tree != nil && sameFilePath(s.Tree.Root, root) {
		s.PendingRoot = s.Tree.Root
		if len(s.ProjectRootsList) == 0 {
			s.ProjectRootsList = []string{s.Tree.Root}
		}
		return
	}
	s.PendingRoot = root
	s.ProjectRootsList = []string{root}
	if s.Tree != nil && !sameFilePath(s.Tree.Root, root) {
		s.Tree = nil
		s.LoadingRoot = ""
		s.LoadingDirs = make(map[string]bool)
		s.LastError = ""
		s.TreeOutline.Open.Clear()
		s.TreeOutline.Generation++
	}
}

// NeedsRootLoad 返回是否存在尚未扫描且未在加载中的待加载根目录。
func (s *State) NeedsRootLoad() bool {
	if s == nil || s.PendingRoot == "" {
		return false
	}
	if s.Tree != nil && sameFilePath(s.Tree.Root, s.PendingRoot) {
		return false
	}
	if s.LoadingRoot != "" && sameFilePath(s.LoadingRoot, s.PendingRoot) {
		return false
	}
	return true
}

// MarkRootLoading 标记指定根目录正在后台浅扫。
func (s *State) MarkRootLoading(root string) {
	if s == nil {
		return
	}
	s.LoadingRoot = filepath.Clean(root)
	if s.LoadingRoots == nil {
		s.LoadingRoots = make(map[string]bool)
	}
	s.LoadingRoots[normRootKey(root)] = true
}

// ApplyIndex 应用异步或同步浅扫得到的根目录索引。
func (s *State) ApplyIndex(idx *workspace.TreeIndex, err error) {
	if s == nil {
		return
	}
	s.LoadingRoot = ""
	if err != nil {
		s.LastError = err.Error()
		return
	}
	if idx == nil {
		return
	}
	s.Tree = idx
	s.PendingRoot = idx.Root
	if s.ProjectTrees == nil {
		s.ProjectTrees = make(map[string]*workspace.TreeIndex)
	}
	s.ProjectTrees[normRootKey(idx.Root)] = idx
	if len(s.ProjectRootsList) == 0 {
		s.ProjectRootsList = []string{idx.Root}
	}
	delete(s.LoadingRoots, normRootKey(idx.Root))
	s.LoadingDirs = make(map[string]bool)
	s.LastError = ""
	s.TreeOutline.Open.Add(idx.Root)
	s.TreeOutline.Generation++
}

// ApplyDirEntries 将按需加载的子目录结果合并进当前文件树。
func (s *State) ApplyDirEntries(dir string, entries []workspace.Entry, err error) {
	if s == nil {
		return
	}
	cleanDir := filepath.Clean(dir)
	delete(s.LoadingDirs, cleanDir)
	delete(s.LoadingDirs, normRootKey(cleanDir))
	if s.Tree == nil {
		return
	}
	if err != nil {
		// 读取失败（如无权限）时也标记为已加载的空目录，避免下一帧 renderFiles
		// 看到「展开但未加载」再次触发 OnLoadDir，陷入每帧重复读盘报错的死循环；
		// 用户可通过「刷新目录」重建索引后重试。
		s.Tree.ApplyDirEntries(cleanDir, nil)
		s.TreeOutline.Generation++
		return
	}
	s.Tree.ApplyDirEntries(cleanDir, entries)
	s.TreeOutline.Generation++
}

// OpenDirs 返回当前在文件树中处于展开状态的子目录路径列表（用于刷新时保持展开态）。
func (s *State) OpenDirs() []string {
	if s == nil {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for p := range s.TreeOutline.Open.All() {
		if seen[normRootKey(p)] {
			continue
		}
		if s.Tree != nil && !sameFilePath(p, s.Tree.Root) {
			if e, ok := s.Tree.Entries[p]; ok && e.IsDir {
				out = append(out, p)
				seen[normRootKey(p)] = true
				continue
			}
		}
		for _, idx := range s.ProjectTrees {
			if idx == nil || sameFilePath(p, idx.Root) {
				continue
			}
			if e, ok := idx.Entries[p]; ok && e.IsDir {
				out = append(out, p)
				seen[normRootKey(p)] = true
				break
			}
		}
	}
	return out
}

func (s *State) isDirLoading(dir string) bool {
	if s == nil || s.LoadingDirs == nil {
		return false
	}
	return s.LoadingDirs[filepath.Clean(dir)]
}

func (s *State) markDirLoading(dir string) {
	if s == nil {
		return
	}
	if s.LoadingDirs == nil {
		s.LoadingDirs = make(map[string]bool)
	}
	s.LoadingDirs[filepath.Clean(dir)] = true
}

// BeginNewFile 在目标文件夹树节点内部原地展开 VS Code 风格「新建 Markdown 文件」输入行。
func (s *State) BeginNewFile(dir string) {
	if dir == "" && s.Tree != nil {
		dir = s.Tree.Root
	}
	if dir == "" {
		return
	}
	s.InlineMode = InlineNewFile
	s.InlineTargetDir = filepath.Clean(dir)
	s.InlineDraft = ""
	s.InlineNeedFocus = true
	s.expandAncestors(s.InlineTargetDir)
	s.TreeOutline.Generation++
}

// BeginNewFolder 在目标文件夹树节点内部原地展开 VS Code 风格「新建文件夹」输入行。
func (s *State) BeginNewFolder(dir string) {
	if dir == "" && s.Tree != nil {
		dir = s.Tree.Root
	}
	if dir == "" {
		return
	}
	s.InlineMode = InlineNewFolder
	s.InlineTargetDir = filepath.Clean(dir)
	s.InlineDraft = ""
	s.InlineNeedFocus = true
	s.expandAncestors(s.InlineTargetDir)
	s.TreeOutline.Generation++
}

// BeginRename 在目标文件/文件夹当前行原地切换为 VS Code 风格内联重命名输入框。
func (s *State) BeginRename(path string) {
	if path == "" {
		return
	}
	s.InlineMode = InlineRename
	s.InlineTargetDir = filepath.Clean(path)
	s.InlineDraft = filepath.Base(path)
	s.InlineNeedFocus = true
	s.expandAncestors(filepath.Dir(s.InlineTargetDir))
	s.TreeOutline.Generation++
}

// CancelInline 关闭文件树内联输入行。
func (s *State) CancelInline() {
	if s.InlineMode == InlineNone {
		return
	}
	s.InlineMode = InlineNone
	s.InlineTargetDir = ""
	s.InlineDraft = ""
	s.InlineNeedFocus = false
	s.TreeOutline.Generation++
}

func (s *State) expandAncestors(dir string) {
	if dir == "" {
		return
	}
	cur := filepath.Clean(dir)
	root := ""
	for _, r := range s.ProjectRoots() {
		if pathWithinRoot(r, cur) {
			root = filepath.Clean(r)
			delete(s.CollapsedProjects, normRootKey(r))
			break
		}
	}
	if root == "" && s.Tree != nil {
		root = filepath.Clean(s.Tree.Root)
	}
	for i := 0; i < 16; i++ {
		s.TreeOutline.Open.Add(cur)
		if root != "" && sameFilePath(cur, root) {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
}

// LoadFolder 浅扫本地根目录第 1 层到文件树索引（子目录留待点击展开时按需懒加载）。
func (s *State) LoadFolder(root string) error {
	if root == "" {
		return nil
	}
	idx, err := workspace.NewShallowIndex(root)
	s.ApplyIndex(idx, err)
	return err
}

// PDFThumbInfo 描述侧边栏「大纲 -> 页面缩略图」中的单页卡片信息。
type PDFThumbInfo struct {
	PageIndex  int
	PageNum    int
	AnnCount   int
	Rotation   int
	IsNotePage bool
	Thumb      ui.ImageSource
}

// Props 传入渲染侧边栏所需的只读数据与事件回调，保持模块解耦。
type Props struct {
	ActiveTab             config.SidebarTab
	Headings              []outline.Heading
	CurrentLine           int
	TotalLines            int
	ActivePath            string
	OutlineOn             bool
	UIFontSize            float32
	TopInset              float32 // macOS 隐藏标题栏时给红黄绿灯预留的顶部间距
	IsPDF                 bool
	PDFPageCount          int
	PDFCurrentPage        int
	PDFPaperDark          bool
	PDFBookmarks          []pdfengine.Bookmark
	PDFThumbs             []PDFThumbInfo
	OnRenderPDFThumb      func(pageIdx int) ui.ImageSource
	OnPDFMapSourcePage    func(sourcePage int) int
	OnPDFJumpPage         func(pageIdx int)
	OnPDFRotatePage       func(pageIdx int)
	OnPDFInsertNotePage   func(afterIdx int)
	OnPDFDeletePage       func(pageIdx int)
	PDFSearchQuery        string
	PDFSearchHits         []pdfengine.SearchHit
	OnPDFSearchChange     func(q string)
	OnPDFJumpSearchHit    func(hit pdfengine.SearchHit)
	RecentFolders         []string
	WorkspaceName         string
	WorkspaceRoots        []string
	FileViewMode          config.FileViewMode
	ReadingShelf          []config.ReadingShelfItem
	SearchQuery           string
	SearchResults         []search.WorkspaceMatch
	SearchScanned         int
	SearchBusy            bool
	SearchErr             string
	SearchCase            bool
	SearchWord            bool
	SearchRegex           bool
	OnSearchQueryChange   func(string)
	OnToggleSearchOpt     func(kind string)
	OnJumpSearchMatch     func(search.WorkspaceMatch)
	OnChangeTab           func(config.SidebarTab)
	OnJumpHeading         func(line int)
	OnOpenFolder          func()
	OnAddProjectFolder    func()
	OnRemoveProjectFolder func(root string)
	OnOpenWorkspaces      func()
	OnOpenRecentFolder    func(dir string)
	OnOpenRecents         func()
	OnChangeFileViewMode  func(mode config.FileViewMode)
	OnRefreshDir          func()
	OnLoadDir             func(dir string) // 按需懒加载子目录回调
	OnLoadProjectDir      func(root, dir string, allMode bool)
	OnOpenFile            func(path string)
	OnOpenInNewTab        func(path string)
	OnOpenSplitHorizontal func(path string)
	OnOpenSplitVertical   func(path string)
	OnToggleShelf             func(path, title string)
	OnAddToShelfGroup         func(path, title string, group config.ShelfGroup)
	OnSetShelfGroup           func(path string, group config.ShelfGroup)
	OnMoveShelfItem           func(path, title string, group config.ShelfGroup, beforePath string)
	OnCollapsedProjectsChange func(collapsed []string)
	OnShelfCollapsedChange    func(collapsed bool)
	OnResetShelfProgress  func(path string)
	OnCopyPath            func(path string)
	OnOpenQuickFinder     func()
	OnCreateFile          func(dir, name string)
	OnCreateFolder        func(dir, name string)
	OnRenamePath          func(oldPath, newName string)
	OnDeletePath          func(path string)
	OnRevealPath          func(path string)
	OnOpenDefault         func(path string)
	GlassMode             bool
}

// View 渲染紧凑一体式三合一左侧边栏（顶部工作区快速切换 + 大纲/文件/全文搜索分段胶囊）。
func (s *State) View(c *ui.Context, p Props) {
	s.DraggingPath = ""
	t := c.Theme()
	activeTab := p.ActiveTab
	if activeTab != config.SidebarFiles && activeTab != config.SidebarSearch {
		activeTab = config.SidebarOutline
	}
	if s.lastTab != "" && s.lastTab != activeTab {
		if sidebarTabOrder(activeTab) >= sidebarTabOrder(s.lastTab) {
			s.tabDir = 1
		} else {
			s.tabDir = -1
		}
	}
	if s.tabDir == 0 {
		s.tabDir = 1
	}
	s.lastTab = activeTab
	dir := s.tabDir
	fs := p.UIFontSize
	if fs < 11 {
		fs = 12
	}

	pillTrackBg := t.Border.Alpha(0.38)
	if p.GlassMode {
		pillTrackBg = liquidglass.FillSubtle(t.Dark)
	} else if t.Dark {
		pillTrackBg = t.Background.Alpha(0.55)
	}
	activePillShadow := ui.RGBA(15, 23, 42, 0.08)
	if t.Dark {
		activePillShadow = ui.RGBA(0, 0, 0, 0.35)
	}
	hdrBorder := t.Border.Alpha(0.8)
	if p.GlassMode {
		hdrBorder = liquidglass.HairlineBorder(t.Dark)
	}

	rootCol := ui.Column(c).Fill()
	if !p.GlassMode {
		rootCol.Background(t.Surface)
	}
	rootCol.Children(func() {
		if p.TopInset > 0 {
			ui.Box(c).FillWidth().Height(p.TopInset).DragWindow()
		}

		// 1. 顶部紧凑工作区切换头 + 三合一分段胶囊（大纲 / 文件 / 搜索）
		ui.Column(c).FillWidth().Padding(8, 10, 8, 10).Gap(7).
			BorderWidth(0, 0, 1, 0).BorderColor(hdrBorder).DragWindow().Children(func() {
			wsRoots := p.WorkspaceRoots
			if len(wsRoots) == 0 {
				wsRoots = s.ProjectRoots()
			}
			wsTitle := i18n.T("未打开文件夹", "No Folder Open")
			wsSub := ""
			if strings.TrimSpace(p.WorkspaceName) != "" && len(wsRoots) > 1 {
				wsTitle = p.WorkspaceName
				wsSub = i18n.Tf("%d 项目", "%d projects", len(wsRoots))
			} else if len(wsRoots) > 1 {
				wsTitle = i18n.T("我的项目", "My Projects")
				wsSub = i18n.Tf("%d 项目", "%d projects", len(wsRoots))
			} else if len(wsRoots) == 1 {
				wsTitle = filepath.Base(wsRoots[0])
			}

			wsHeader := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4)
			wsHeader.Children(func() {
				wsBtn := ui.Row(c.Key("sb-ws-switcher")).Grow(1).MinWidth(0).Padding(4, 6).Gap(5).Radius(7).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip(i18n.T("切换工作区或管理已保存的项目组合", "Switch workspace or manage saved project sets"))
				if wsBtn.Hovered() {
					wsBtn.Background(t.Border.Alpha(0.32))
				}
				wsBtn.Children(func() {
					ui.Box(c).Size(19, 19).Radius(5).Background(t.Accent.Alpha(0.14)).Center().Shrink(0).Children(func() {
						ui.Icon(c, icons.Workspace).FontSize(fs - 0.5).TextColor(t.Accent)
					})
					ui.Text(c, wsTitle).FontSize(fs).Bold().TextColor(t.Text).SingleLine().Grow(1)
					if wsSub != "" {
						ui.Text(c, wsSub).FontSize(fs - 2).TextColor(t.TextMuted).Shrink(0)
					}
					ui.Icon(c, icons.ChevronDown).FontSize(fs - 1.5).TextColor(t.TextMuted)
				})
				if wsBtn.Clicked() {
					if p.OnOpenWorkspaces != nil {
						p.OnOpenWorkspaces()
					} else if p.OnOpenRecents != nil && len(p.RecentFolders) > 0 {
						p.OnOpenRecents()
					} else if p.OnOpenFolder != nil {
						p.OnOpenFolder()
					}
				}

				if len(wsRoots) > 0 {
					newFileBtn := ui.Button(c.Key("ft-new-file"), "").Label(i18n.T("新建 Markdown 文件", "New Markdown File")).Size(26, 26).Padding(0).Radius(6).Center().
						Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
						ui.Icon(c, icons.FilePlus).FontSize(fs + 0.5)
					})
					if newFileBtn.Hovered() {
						newFileBtn.Background(t.Border.Alpha(0.35)).TextColor(t.Text)
					}
					if newFileBtn.Clicked() {
						if activeTab != config.SidebarFiles && p.OnChangeTab != nil {
							p.OnChangeTab(config.SidebarFiles)
						}
						s.BeginNewFile(wsRoots[0])
					}
				}

				addProjBtn := ui.Button(c.Key("ft-add-proj"), "").Label(i18n.T("添加项目文件夹到工作区", "Add Project Folder to Workspace")).Size(26, 26).Padding(0).Radius(6).Center().
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
					ui.Icon(c, icons.FolderPlus).FontSize(fs + 0.5)
				})
				if addProjBtn.Hovered() {
					addProjBtn.Background(t.Border.Alpha(0.35)).TextColor(t.Text)
				}
				if addProjBtn.Clicked() {
					if p.OnAddProjectFolder != nil {
						p.OnAddProjectFolder()
					} else if p.OnOpenFolder != nil {
						p.OnOpenFolder()
					}
				}
			})
			wsHeader.ContextMenu(func(m *ui.Menu) {
				if p.OnAddProjectFolder != nil {
					if m.Item(i18n.T("添加项目文件夹到工作区…", "Add Project Folder to Workspace…")).Chosen() {
						p.OnAddProjectFolder()
					}
				}
				if p.OnOpenWorkspaces != nil {
					if m.Item(i18n.T("切换 / 管理工作区…", "Switch / Manage Workspaces…")).Chosen() {
						p.OnOpenWorkspaces()
					}
				}
				if m.Item(i18n.T("打开单个文件夹（替换当前）…", "Open Folder (Replace Current)…")).Chosen() && p.OnOpenFolder != nil {
					p.OnOpenFolder()
				}
				if len(wsRoots) > 0 {
					m.Separator()
					if m.Item(i18n.T("新建 Markdown 文件…", "New Markdown File…")).Chosen() {
						s.BeginNewFile(wsRoots[0])
					}
					if m.Item(i18n.T("新建文件夹…", "New Folder…")).Chosen() {
						s.BeginNewFolder(wsRoots[0])
					}
					toggleLabel := i18n.T("全部折叠", "Collapse All")
					if s.AllProjectsCollapsed(wsRoots) {
						toggleLabel = i18n.T("全部展开", "Expand All")
					}
					if m.Item(toggleLabel).Chosen() {
						s.ToggleAllProjectsCollapsed(wsRoots)
						if p.OnCollapsedProjectsChange != nil {
							p.OnCollapsedProjectsChange(s.CollapsedProjectPaths(wsRoots))
						}
						c.AnimationFrame()
					}
					if m.Item(i18n.T("刷新全部项目", "Refresh All Projects")).Chosen() && p.OnRefreshDir != nil {
						p.OnRefreshDir()
					}
					if m.Item(i18n.T("在资源管理器中显示", "Reveal in File Manager")).Chosen() && p.OnRevealPath != nil {
						p.OnRevealPath(wsRoots[0])
					}
				}
				if p.OnOpenRecents != nil {
					m.Separator()
					if m.Item(i18n.T("最近打开的文件 / 文件夹…", "Recent Files / Folders…")).Chosen() {
						p.OnOpenRecents()
					}
				}
			})

			// 三合一分段胶囊（大纲 / 文件 / 搜索，带共享元素平滑滑动胶囊指示器）
			sbTabs := []config.SidebarTab{config.SidebarOutline, config.SidebarFiles, config.SidebarSearch}
			trackBorder := t.Border.Alpha(0.65)
			if p.GlassMode {
				trackBorder = liquidglass.HairlineBorder(t.Dark)
			}
			ui.Box(c.Key("sb-seg-track")).FillWidth().Radius(10).
				Background(pillTrackBg).Border(1, trackBorder).Children(func() {
				ui.Row(c.Key("sb-seg-pill-layer")).Absolute().Fill().Padding(2.5).Gap(2).ZIndex(-1).PassThrough().Children(func() {
					for _, tb := range sbTabs {
						ui.Box(c.Key("sb-pill-slot-"+string(tb))).Grow(1).FillHeight().PassThrough().Children(func() {
							if activeTab == tb {
								pill := ui.Box(c.Key("sb-pill-active-"+string(tb))).Fill().PassThrough().
									Transition(uianim.SlidingPill(sbPillMatchKey{}))
								if p.GlassMode {
									liquidglass.ApplyActivePill(pill, t.Dark, 8)
								} else {
									pill.Radius(6).Background(t.Background).Border(1, t.Border.Alpha(0.85)).
										Shadow(0, 1, 3, 0, activePillShadow)
								}
							}
						})
					}
				})
				ui.Row(c.Key("sb-seg-tabs")).FillWidth().Padding(2.5).Gap(2).ZIndex(1).Children(func() {
					renderSegmentTab(c, "tab-outline", i18n.T("大纲", "Outline"), icons.Outline, fs, activeTab == config.SidebarOutline, func() {
						if p.OnChangeTab != nil {
							p.OnChangeTab(config.SidebarOutline)
						}
					})
					renderSegmentTab(c, "tab-files", i18n.T("文件", "Files"), icons.Folder, fs, activeTab == config.SidebarFiles, func() {
						if p.OnChangeTab != nil {
							p.OnChangeTab(config.SidebarFiles)
						}
					})
					renderSegmentTab(c, "tab-search", i18n.T("搜索", "Search"), icons.Search, fs, activeTab == config.SidebarSearch, func() {
						if p.OnChangeTab != nil {
							p.OnChangeTab(config.SidebarSearch)
						}
					})
				})
			})
		})

		ui.Box(c.Key("sb-tab-stage")).Grow(1).FillWidth().Clip().
			ChildExit(uianim.TabSlideXExit(dir)).Children(func() {
			ui.Column(c.Key("sb-pane-" + string(activeTab))).Absolute().Fill().
				Transition(uianim.TabSlideX(dir)).Children(func() {
				switch activeTab {
				case config.SidebarFiles:
					s.renderFiles(c, p, fs)
				case config.SidebarSearch:
					s.renderDockedSearch(c, p, fs)
				default:
					s.renderOutline(c, p, fs)
				}
			})
		})
	})
}

func renderSegmentTab(c *ui.Context, key, label string, ic *ui.SVG, fs float32, active bool, onClick func()) {
	t := c.Theme()
	tab := ui.Row(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Padding(5, 4).Gap(4).Radius(6).
		Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Background(ui.Transparent).Transition(uianim.ColorFade())
	if !active && tab.Hovered() {
		tab.Background(t.Border.Alpha(0.24))
	}
	tab.Children(func() {
		icCol := t.TextMuted
		if active {
			icCol = t.Accent
		}
		ui.Icon(c, ic).FontSize(fs + 0.5).TextColor(icCol)
		txt := ui.Text(c, label).FontSize(fs - 0.3)
		if active {
			txt.Bold().TextColor(t.Text)
		} else {
			txt.TextColor(t.TextMuted)
		}
	})
	if tab.Clicked() && onClick != nil {
		onClick()
	}
}

func (s *State) renderOutline(c *ui.Context, p Props, fs float32) {
	t := c.Theme()
	if p.IsPDF {
		s.renderPDFOutline(c, p, fs)
		return
	}
	if !p.OutlineOn {
		ui.Column(c).Fill().Padding(16).Gap(6).Children(func() {
			ui.Text(c, i18n.T("大纲模块已在配置中关闭", "Outline module is disabled in settings")).FontSize(fs).TextColor(t.TextMuted)
			ui.Text(c, i18n.T("按 Ctrl+Shift+P 可随时开启", "Press Ctrl+Shift+P to enable anytime")).FontSize(fs - 1).TextColor(t.TextMuted)
		})
		return
	}
	if len(p.Headings) == 0 {
		ui.Column(c).Fill().Padding(16).Gap(6).Children(func() {
			ui.Text(c, i18n.T("暂无标题", "No Headings")).FontSize(fs).Bold().TextColor(t.TextMuted)
			ui.Text(c, i18n.T("输入 # 标题 后将自动生成目录", "Type # Heading to generate an outline automatically")).FontSize(fs - 1).TextColor(t.TextMuted)
		})
		return
	}

	activeIdx := -1
	for i, h := range p.Headings {
		if h.Line <= p.CurrentLine {
			activeIdx = i
		}
	}
	activeID := ""
	if activeIdx >= 0 && activeIdx < len(p.Headings) {
		activeID = p.Headings[activeIdx].ID
	}
	needScrollActive := activeID != "" && activeID != s.lastActiveHeadingID
	if activeID != "" {
		s.lastActiveHeadingID = activeID
	}

	// 计算每个 H1/H2 是否拥有子标题（支持章节折叠与一键全折叠/全展开）
	hasChildren := make([]bool, len(p.Headings))
	anyFoldable := false
	allFolded := true
	for i, h := range p.Headings {
		if h.Level <= 2 && i+1 < len(p.Headings) && p.Headings[i+1].Level > h.Level {
			hasChildren[i] = true
			anyFoldable = true
			if s.CollapsedHeadings == nil || !s.CollapsedHeadings[h.ID] {
				allFolded = false
			}
		}
	}
	if s.CollapsedHeadings == nil {
		s.CollapsedHeadings = make(map[string]bool)
	}
	filterQ := strings.ToLower(strings.TrimSpace(s.OutlineFilter))

	ui.Column(c).Fill().Children(func() {
		// 单行紧凑筛选框 + 一键折叠/展开按钮（去除原本冗余的双层小节头，节省 36px 垂直高度）
		ui.Row(c).FillWidth().Padding(8, 10, 4, 10).Gap(5).AlignItems(ui.Center).Children(func() {
			filterIn := ui.TextInput(c.Key("outline-filter"), &s.OutlineFilter).
				Placeholder(i18n.T("筛选章节标题…", "Filter headings…")).FontSize(fs - 1).Padding(4, 8).Radius(7).Grow(1)
			if p.GlassMode {
				liquidglass.ApplyGlassInput(filterIn, t.Dark, 7)
			}
			if anyFoldable {
				foldTip := i18n.T("一键折叠全部子章节", "Collapse all subsections")
				if allFolded {
					foldTip = i18n.T("一键展开全部子章节", "Expand all subsections")
				}
				foldAllBtn := ui.Button(c.Key("outline-fold-all"), "").Label(foldTip).
					Size(28, 28).Padding(0).Radius(6).Center().
					Border(1, t.Border.Alpha(0.75)).Background(t.Background).TextColor(t.TextMuted)
				if p.GlassMode {
					foldAllBtn.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
				}
				if foldAllBtn.Hovered() {
					foldAllBtn.TextColor(t.Text).Border(1, t.Accent.Alpha(0.5))
				}
				foldAllBtn.Children(func() {
					if allFolded {
						ui.Icon(c, icons.ChevronRight).FontSize(fs - 1)
					} else {
						ui.Icon(c, icons.ChevronDown).FontSize(fs - 1)
					}
				})
				if foldAllBtn.Clicked() {
					for i, h := range p.Headings {
						if hasChildren[i] {
							s.CollapsedHeadings[h.ID] = !allFolded
						}
					}
					c.AnimationFrame()
				}
			}
		})

		ui.Scroll(c.Key("outline-scroll")).Grow(1).FillWidth().Padding(2, 12, 8, 8).Children(func() {
			ui.Column(c).FillWidth().Gap(1.5).Children(func() {
				collapsedLevel := 0
				shown := 0
				for i, h := range p.Headings {
					if filterQ == "" {
						if collapsedLevel > 0 {
							if h.Level > collapsedLevel {
								continue
							}
							collapsedLevel = 0
						}
						if hasChildren[i] && s.CollapsedHeadings[h.ID] {
							collapsedLevel = h.Level
						}
					} else if !strings.Contains(strings.ToLower(h.Title), filterQ) {
						continue
					}

					shown++
					indent := float32((h.Level - 1) * 12)
					isActive := i == activeIdx
					row := ui.Row(c.Key("oh-"+h.ID)).FillWidth().Padding(5, 8, 5, 6+indent).Gap(5).Radius(7).AlignItems(ui.Center).
						Transition(uianim.ColorFade())
					if isActive {
						row.Background(t.Accent.Alpha(0.13))
					} else if row.Hovered() {
						row.Background(t.Border.Alpha(0.28))
					}

					// 树形垂直缩进导引细线（Tree Guides）：为 H2+ 子标题绘制左侧层级竖线，长文多级目录一目了然
					lvl := h.Level
					if lvl > 1 {
						guideCol := t.Border.Alpha(0.85)
						row.DrawOver(func(painter *ui.Painter, r ui.Rect) {
							for g := 1; g < lvl && g <= 4; g++ {
								gx := r.X + 10 + float32((g-1)*12)
								painter.Fill(ui.Rect{X: gx, Y: r.Y, W: 1, H: r.H}, guideCol, 0)
							}
						})
					}

					var toggleFoldClicked bool
					row.Children(func() {
						if isActive {
							ui.Box(c.Key("oh-active-bar-"+h.ID)).Width(2.5).Height(13).Radius(1.5).Background(t.Accent).Shrink(0).
								Transition(uianim.SlidingPill(outlineBarMatchKey{}))
						}
						// H1/H2 含子标题时显示可折叠小箭头
						if filterQ == "" && hasChildren[i] {
							folded := s.CollapsedHeadings[h.ID]
							foldBtn := ui.Button(c.Key("oh-fold-"+h.ID), "").Label(i18n.T("折叠/展开章节", "Toggle section")).
								Size(20, 20).Padding(0).Radius(5).Center().
								Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
							if foldBtn.Hovered() {
								foldBtn.Background(t.Border.Alpha(0.35)).TextColor(t.Text)
							}
							foldBtn.Children(func() {
								if folded {
									ui.Icon(c, icons.ChevronRight).FontSize(fs - 2)
								} else {
									ui.Icon(c, icons.ChevronDown).FontSize(fs - 2)
								}
							})
							if foldBtn.Clicked() {
								toggleFoldClicked = true
							}
						}
						// 语义化 H1/H2/H3 微标签
						ui.Text(c, fmt.Sprintf("H%d", h.Level)).FontSize(fs - 2.5).
							TextColor(t.TextMuted).Shrink(0)

						txt := ui.Text(c, h.Title).SingleLine().Grow(1)
						switch h.Level {
						case 1:
							txt.FontSize(fs + 0.3).Bold().TextColor(t.Text)
						case 2:
							txt.FontSize(fs - 0.1).Bold().TextColor(t.Text.Alpha(0.92))
						default:
							txt.FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.88))
						}
						if isActive {
							txt.Bold().TextColor(t.Accent)
						}
					})
					if isActive && needScrollActive {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
					}
					if toggleFoldClicked {
						s.CollapsedHeadings[h.ID] = !s.CollapsedHeadings[h.ID]
						c.AnimationFrame()
					} else if row.Clicked() && p.OnJumpHeading != nil {
						p.OnJumpHeading(h.Line)
					}
				}
				if shown == 0 {
					ui.Text(c, i18n.T("没有匹配的标题", "No matching headings")).FontSize(fs - 1).TextColor(t.TextMuted).Padding(8)
				}
			})
		})

		// 大纲底部阅读进度条与章节总数摘要
		pct := 100
		if p.TotalLines > 1 {
			pct = int(float32(p.CurrentLine+1) / float32(p.TotalLines) * 100)
			if pct < 5 {
				pct = 5
			} else if pct > 100 {
				pct = 100
			}
		}
		ui.Row(c).FillWidth().Padding(6, 12).Gap(8).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.75)).Children(func() {
			ui.Text(c, i18n.Tf("进度 %d%%", "%d%%", pct)).FontSize(fs - 1.5).TextColor(t.TextMuted).Shrink(0)
			track := ui.Box(c).Grow(1).Height(4).Radius(999).Background(t.Border.Alpha(0.65)).Clip()
			accentCol := t.Accent
			pctRatio := float32(pct) / 100.0
			track.DrawOver(func(painter *ui.Painter, r ui.Rect) {
				painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * pctRatio, H: r.H}, accentCol, 2)
			})
			ui.Text(c, i18n.Tf("%d 节", "%d sec", len(p.Headings))).FontSize(fs - 1.5).TextColor(t.TextMuted).Shrink(0)
		})
	})
}

// renderDockedSearch 在侧边栏内嵌渲染全局全文搜索视图（无需弹窗遮挡正文即可对照浏览跨文件匹配项）。
func (s *State) renderDockedSearch(c *ui.Context, p Props, fs float32) {
	if p.IsPDF {
		s.renderPDFDockedSearch(c, p, fs)
		return
	}
	t := c.Theme()
	q := p.SearchQuery
	hdrBorder := t.Border.Alpha(0.75)
	if p.GlassMode {
		hdrBorder = liquidglass.HairlineBorder(t.Dark)
	}
	ui.Column(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(8, 10, 6, 10).Gap(6).
			BorderWidth(0, 0, 1, 0).BorderColor(hdrBorder).Children(func() {
			in := ui.TextInput(c.Key("sb-docked-search-in"), &q).
				Placeholder(i18n.T("跨文件全文搜索…", "Search across workspace…")).FontSize(fs - 0.5).Padding(4, 8).Radius(7).FillWidth()
			if p.GlassMode {
				liquidglass.ApplyGlassInput(in, t.Dark, 7)
			}
			if in.Changed() && p.OnSearchQueryChange != nil {
				s.activeSearchHitIdx = -1
				p.OnSearchQueryChange(q)
			}

			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				optBtn := func(key, label, tip string, active bool) {
					b := ui.Button(c.Key(key), label).Label(tip).FontSize(fs - 1.5).Padding(2, 6).Radius(5).
						Border(1, t.Border.Alpha(0.75)).Background(t.Background).TextColor(t.TextMuted)
					if p.GlassMode {
						b.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
					}
					if active {
						b.Border(1, t.Accent).Background(t.Accent.Alpha(0.14)).TextColor(t.Accent).Bold()
					}
					if b.Clicked() && p.OnToggleSearchOpt != nil {
						p.OnToggleSearchOpt(key)
					}
				}
				optBtn("case", "Aa", i18n.T("区分大小写", "Match Case"), p.SearchCase)
				optBtn("word", "ab", i18n.T("全词匹配", "Match Whole Word"), p.SearchWord)
				optBtn("regex", ".*", i18n.T("正则表达式", "Use Regular Expression"), p.SearchRegex)
				ui.Spacer(c)
				if len(p.SearchResults) > 0 {
					ui.Text(c, i18n.Tf("%d 处命中", "%d matches", len(p.SearchResults))).FontSize(fs - 1.5).TextColor(t.TextMuted)
				}
			})
		})

		if s.RootPath() == "" {
			ui.Column(c).Grow(1).FillWidth().Padding(16).Gap(8).Children(func() {
				ui.Text(c, i18n.T("尚未打开笔记文件夹", "No folder opened yet")).FontSize(fs).Bold().TextColor(t.TextMuted)
				if ui.PrimaryButton(c.Key("sb-search-open-dir"), i18n.T("打开文件夹…", "Open Folder…")).FontSize(fs - 0.5).Padding(5, 10).Radius(7).Clicked() && p.OnOpenFolder != nil {
					p.OnOpenFolder()
				}
			})
			return
		}

		if p.SearchErr != "" {
			ui.Text(c, p.SearchErr).FontSize(fs - 1).TextColor(t.Danger).Padding(10, 12)
			return
		}

		if len(p.SearchResults) == 0 {
			ui.Column(c).Grow(1).FillWidth().Padding(16).Children(func() {
				msg := i18n.T("输入关键词在工作区所有文档中全文检索", "Type keywords to search across all workspace documents")
				if strings.TrimSpace(q) != "" && !p.SearchBusy {
					msg = i18n.Tf("已扫描 %d 个文档，无匹配结果", "Scanned %d files, no matches found", p.SearchScanned)
				} else if p.SearchBusy {
					msg = i18n.T("正在并发检索工作区…", "Searching workspace…")
				}
				ui.Text(c, msg).FontSize(fs - 0.5).TextColor(t.TextMuted)
			})
			return
		}

		ui.Scroll(c.Key("sb-search-scroll")).Grow(1).FillWidth().Padding(6, 12, 6, 8).Children(func() {
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				hlBg := ui.RGBA(249, 115, 22, 0.28)
				if t.Dark {
					hlBg = ui.RGBA(249, 115, 22, 0.42)
				}
				for i, item := range p.SearchResults {
					idx := i
					m := item
					isActiveHit := s.activeSearchHitIdx == idx
					card := ui.Column(c.Key(fmt.Sprintf("sb-ws-hit-%d", idx))).FillWidth().
						Padding(7, 9).Gap(3).Radius(8).Background(t.Background).Border(1, t.Border.Alpha(0.8)).
						Cursor(ui.CursorPointer)
					if p.GlassMode {
						card.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
					}
					if isActiveHit {
						card.Border(1.2, t.Accent.Alpha(0.75)).Background(t.Accent.Alpha(0.10))
					} else if card.Hovered() {
						card.Border(1, t.Accent.Alpha(0.55)).Background(t.Accent.Alpha(0.06))
					}
					card.Children(func() {
						ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, m.RelPath).FontSize(fs - 0.5).Bold().TextColor(t.Text).SingleLine().Grow(1)
							ui.Text(c, fmt.Sprintf("L%d", m.Line)).FontSize(fs - 2).TextColor(t.Accent).
								Padding(1, 5).Radius(999).Background(t.Accent.Alpha(0.11)).Shrink(0)
						})
						preview := strings.TrimSpace(m.LineText)
						hitPos := -1
						if m.MatchText != "" && preview != "" {
							hitPos = strings.Index(preview, m.MatchText)
							if hitPos < 0 {
								if lo := strings.Index(strings.ToLower(preview), strings.ToLower(m.MatchText)); lo >= 0 && lo+len(m.MatchText) <= len(preview) {
									hitPos = lo
								}
							}
						}
						if hitPos >= 0 {
							spans := make([]ui.Span, 0, 3)
							if hitPos > 0 {
								spans = append(spans, ui.Span{Text: preview[:hitPos], Color: t.TextMuted})
							}
							spans = append(spans, ui.Span{
								Text:       preview[hitPos : hitPos+len(m.MatchText)],
								Color:      t.Text,
								Weight:     700,
								Background: hlBg,
								Radius:     3,
								PaddingX:   2,
							})
							if hitPos+len(m.MatchText) < len(preview) {
								spans = append(spans, ui.Span{Text: preview[hitPos+len(m.MatchText):], Color: t.TextMuted})
							}
							ui.RichText(c, spans...).FontSize(fs - 1).TextColor(t.TextMuted).SingleLine()
						} else {
							ui.Text(c, preview).FontSize(fs - 1).TextColor(t.TextMuted).SingleLine()
						}
					})
					if card.Clicked() && p.OnJumpSearchMatch != nil {
						s.activeSearchHitIdx = idx
						p.OnJumpSearchMatch(m)
						c.AnimationFrame()
					}
				}
			})
		})
	})
}

// renderInlineTreeRow 在文件树目标目录同层级原地渲染 VS Code 风格输入框（图标 + 强调色细框 + 回车确认 / Esc 或点击外部取消）。
func (s *State) renderInlineTreeRow(c *ui.Context, p Props, fs float32, isDir bool, existingName string) {
	t := c.Theme()
	placeholder := i18n.T("输入文件名（自动补全 .md）", "File name (.md auto-appended)")
	if isDir {
		placeholder = i18n.T("输入文件夹名称…", "Folder name…")
	}
	if s.InlineMode == InlineRename {
		placeholder = i18n.T("输入新名称…", "New name…")
	}

	commit := func() {
		name := strings.TrimSpace(s.InlineDraft)
		mode := s.InlineMode
		target := s.InlineTargetDir
		s.CancelInline()
		if name == "" {
			return
		}
		switch mode {
		case InlineNewFile:
			if p.OnCreateFile != nil {
				p.OnCreateFile(target, name)
			}
		case InlineNewFolder:
			if p.OnCreateFolder != nil {
				p.OnCreateFolder(target, name)
			}
		case InlineRename:
			if p.OnRenamePath != nil {
				p.OnRenamePath(target, name)
			}
		}
		c.AnimationFrame()
	}

	iconName := strings.TrimSpace(s.InlineDraft)
	if iconName == "" {
		if existingName != "" {
			iconName = existingName
		} else if !isDir {
			iconName = "untitled.md"
		}
	}

	rowBg := t.Background
	if p.GlassMode {
		rowBg = liquidglass.FillStrong(t.Dark)
	}
	row := ui.Row(c.Key(fmt.Sprintf("ft-inline-row-%d-%s", s.InlineMode, s.InlineTargetDir))).
		FillWidth().Padding(3, 6).Gap(6).Radius(7).AlignItems(ui.Center).
		Background(rowBg).Border(1.4, t.Accent)
	if row.PressedOutside() {
		s.CancelInline()
		c.AnimationFrame()
		return
	}
	row.Children(func() {
		if c.Shortcut(0, ui.KeyEscape) {
			s.CancelInline()
			return
		}
		vis := themes.ResolveFileIcon(iconName, isDir, t.Accent)
		iconSz := fs + 2
		if vis.Image != nil {
			ui.Image(c, vis.Image).Size(iconSz, iconSz).Fit(ui.Contain).Shrink(0)
		} else if vis.SVG != nil {
			ui.Icon(c, vis.SVG).FontSize(iconSz).TextColor(vis.Tint)
		}

		in := ui.TextInput(c.Key(fmt.Sprintf("ft-inline-in-%d-%s", s.InlineMode, s.InlineTargetDir)), &s.InlineDraft).
			Placeholder(placeholder).FontSize(fs - 0.5).Padding(2, 4).
			Border(0, ui.Transparent).Background(ui.Transparent).FocusRing(false).Grow(1).AutoFocus()
		if s.InlineNeedFocus {
			in.Focus()
			s.InlineNeedFocus = false
		}
		if in.Submitted() {
			commit()
			return
		}

		cancelBtn := ui.Button(c.Key("ft-inline-x"), "").Label(i18n.T("取消 (Esc)", "Cancel (Esc)")).Size(18, 18).Padding(0).Radius(4).Center().
			Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
			ui.Icon(c, icons.Close).FontSize(fs - 2)
		})
		if cancelBtn.Clicked() {
			s.CancelInline()
		}
	})
}

func sameFilePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
