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
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/outline"
	"github.com/Liubruh/mdMygo/internal/pdfengine"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo/ui"
)

// DraggedFile 表示从左侧文件树或标签栏拖拽出的文件或文件夹载荷，供文件树移动与编辑区分屏拖放接收。
type DraggedFile struct {
	Path  string
	IsDir bool
}

// CompactTab defines a single icon tab inside RenderCompactTabTrack.
type CompactTab struct {
	ID      string
	Label   string
	Tooltip string
	Icon    *ui.SVG
	Count   int
	Active  bool
	OnClick func()
}

// RenderCompactTabTrack renders a compact Claude-Code-style icon segmented pill bar.
func RenderCompactTabTrack(c *ui.Context, keyPrefix string, matchKey any, glass bool, tabs []CompactTab) {
	t := c.Theme()
	line := t.Border
	hoverBg := t.Border.Alpha(0.32)
	pillTrackBg := t.Border.Alpha(0.38)
	activePillShadow := ui.RGBA(15, 23, 42, 0.08)
	if t.Dark {
		hoverBg = ui.RGBA(255, 255, 255, 0.06)
		pillTrackBg = t.Background.Alpha(0.55)
		activePillShadow = ui.RGBA(0, 0, 0, 0.35)
	}
	if glass {
		line = liquidglass.HairlineBorder(t.Dark)
		pillTrackBg = liquidglass.FillSubtle(t.Dark)
	}

	ui.Box(c.Key(keyPrefix+"-seg-track")).Height(34).Shrink(0).Radius(10).
		Background(pillTrackBg).Border(1, line).Children(func() {
		ui.Row(c.Key(keyPrefix + "-seg-tabs")).Padding(3).Gap(3).AlignItems(ui.Center).ZIndex(1).Children(func() {
			for _, tb := range tabs {
				item := tb
				tab := ui.Row(c.Key(keyPrefix+"-main-tab-"+item.ID)).Height(26).MinWidth(44).Padding(0, 10).Gap(4).Radius(7).
					Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).
					KeepFocus().Shrink(0).
					Role(ui.RoleTab).Label(item.Label).Tooltip(item.Tooltip).
					Background(ui.Transparent).Transition(uianim.ColorFade())
				if !item.Active && tab.Hovered() {
					tab.Background(hoverBg)
				}
				tab.Children(func() {
					if item.Active {
						pill := ui.Box(c.Key(keyPrefix + "-tab-bar-" + item.ID)).Absolute().Fill().ZIndex(-1).PassThrough().
							Transition(uianim.SlidingPill(matchKey))
						if glass {
							liquidglass.ApplyActivePill(pill, t.Dark, 7)
						} else {
							pill.Radius(7).Background(t.Background).Border(1, t.Border.Alpha(0.85)).
								Shadow(0, 1, 3, 0, activePillShadow)
						}
					}
					icCol := t.TextMuted.Alpha(0.82)
					if item.Active {
						icCol = t.Accent
					} else if tab.Hovered() {
						icCol = t.Text
					}
					ui.Icon(c, item.Icon).FontSize(16.5).TextColor(icCol)
					if item.Count > 0 {
						cntBg := t.Border.Alpha(0.45)
						cntCol := t.TextMuted
						if item.Active {
							cntBg = t.Accent.Alpha(0.14)
							cntCol = t.Accent
						}
						ui.Text(c, fmt.Sprintf("%d", item.Count)).FontSize(11).FontFeatures("tnum").Bold().TextColor(cntCol).
							Padding(1, 5).Radius(999).Background(cntBg)
					}
				})
				if tab.Clicked() && item.OnClick != nil {
					item.OnClick()
				}
			}
		})
	})
}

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

	// 大纲章节折叠与视口自动跟随状态
	OutlineFilter       string
	FileFilter          string
	CollapsedHeadings   map[string]bool
	lastActiveHeadingID string
	pdfThumbsScroll     ui.ScrollState

	// 多项目工作区与 README 阅读架状态
	ProjectRootsList  []string
	ProjectTrees      map[string]*workspace.TreeIndex
	ProjectAllTrees   map[string]*workspace.TreeIndex
	ProjectReadmes    map[string][]workspace.DocMeta
	LoadingRoots      map[string]bool
	FailedRoots       map[string]string
	LoadingReadmes    map[string]bool
	CacheGen          uint64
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
	lastTab               config.SidebarTab
	tabDir                float32
	pdfOutlineSub         string // "toc" | "thumbs"
	openMenuID            string
	menuRenderedThisFrame bool
}

type (
	sbPillMatchKey     struct{}
	outlineBarMatchKey struct{}
)

func sidebarTabOrder(tab config.SidebarTab) int {
	switch tab {
	case config.SidebarFiles:
		return 1
	default:
		return 0
	}
}

// New 创建侧边栏状态。
func New() *State {
	// 不启用 List.Selected 内置深色选中条，统一以 ActivePath 驱动单源高亮，彻底避免双重高亮与切换延迟。
	return &State{
		LoadingDirs:       make(map[string]bool),
		CollapsedHeadings: make(map[string]bool),
		ProjectTrees:      make(map[string]*workspace.TreeIndex),
		ProjectAllTrees:   make(map[string]*workspace.TreeIndex),
		ProjectReadmes:    make(map[string][]workspace.DocMeta),
		LoadingRoots:      make(map[string]bool),
		FailedRoots:       make(map[string]string),
		LoadingReadmes:    make(map[string]bool),
		CollapsedProjects: make(map[string]bool),
		ShelfModTimes:     make(map[string]int64),
		ShelfTitles:       make(map[string]string),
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
	hadTree := s.Tree != nil
	prevRoot := s.RootPath()
	s.SetProjectRoots([]string{root})
	if s.LoadingRoot != "" && !sameFilePath(s.LoadingRoot, root) {
		s.LoadingRoot = ""
	}
	if s.Tree == nil && (hadTree || prevRoot == "" || !sameFilePath(prevRoot, root)) {
		s.LoadingDirs = make(map[string]bool)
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
	targetRoot := s.LoadingRoot
	if targetRoot == "" {
		targetRoot = s.PendingRoot
	}
	s.LoadingRoot = ""
	if k := normRootKey(targetRoot); k != "" {
		delete(s.LoadingRoots, k)
	}
	if err != nil {
		if s.Tree != nil && targetRoot != "" && sameFilePath(s.Tree.Root, targetRoot) {
			s.Tree = nil
		}
		if k := normRootKey(targetRoot); k != "" {
			delete(s.ProjectTrees, k)
			if s.FailedRoots == nil {
				s.FailedRoots = make(map[string]string)
			}
			s.FailedRoots[k] = err.Error()
		}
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
	rk := normRootKey(idx.Root)
	s.ProjectTrees[rk] = idx
	if len(s.ProjectRootsList) == 0 {
		s.ProjectRootsList = []string{idx.Root}
	}
	delete(s.LoadingRoots, rk)
	if s.FailedRoots != nil {
		delete(s.FailedRoots, rk)
	}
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
	ActiveTab                 config.SidebarTab
	Headings                  []outline.Heading
	CurrentLine               int
	TotalLines                int
	ActivePath                string
	OutlineOn                 bool
	UIFontSize                float32
	TopInset                  float32 // macOS 隐藏标题栏时给红黄绿灯预留的顶部间距
	IsPDF                     bool
	PDFPageCount              int
	PDFCurrentPage            int
	PDFPaperDark              bool
	PDFBookmarks              []pdfengine.Bookmark
	PDFThumbs                 []PDFThumbInfo
	OnRenderPDFThumb          func(pageIdx int) ui.ImageSource
	OnPDFMapSourcePage        func(sourcePage int) int
	OnPDFJumpPage             func(pageIdx int)
	OnPDFRotatePage           func(pageIdx int)
	OnPDFInsertNotePage       func(afterIdx int)
	OnPDFDeletePage           func(pageIdx int)
	RecentFolders             []string
	WorkspaceName             string
	WorkspaceRoots            []string
	FileViewMode              config.FileViewMode
	ReadingShelf              []config.ReadingShelfItem
	OnChangeTab               func(config.SidebarTab)
	OnJumpHeading             func(line int)
	OnOpenFolder              func()
	OnAddProjectFolder        func()
	OnRemoveProjectFolder     func(root string)
	OnImportFiles             func(targetDir string)
	OnImportFolder            func(targetDir string)
	OnImportPaths             func(paths []string, targetDir string)
	OnInitDefaultLibrary      func()
	OnOpenWorkspaces          func()
	OnOpenRecentFolder        func(dir string)
	OnOpenRecents             func()
	OnChangeFileViewMode      func(mode config.FileViewMode)
	OnRefreshDir              func()
	OnLoadDir                 func(dir string) // 按需懒加载子目录回调
	OnLoadProjectDir          func(root, dir string, allMode bool)
	OnOpenFile                func(path string)
	OnOpenInNewTab            func(path string)
	OnOpenSplitHorizontal     func(path string)
	OnOpenSplitVertical       func(path string)
	OnToggleShelf             func(path, title string)
	OnAddToShelfGroup         func(path, title string, group config.ShelfGroup)
	OnSetShelfGroup           func(path string, group config.ShelfGroup)
	OnMoveShelfItem           func(path, title string, group config.ShelfGroup, beforePath string)
	OnCollapsedProjectsChange func(collapsed []string)
	OnShelfCollapsedChange    func(collapsed bool)
	OnResetShelfProgress      func(path string)
	OnCopyPath                func(path string)
	OnOpenQuickFinder         func()
	OnCreateFile              func(dir, name string)
	OnCreateFolder            func(dir, name string)
	OnRenamePath              func(oldPath, newName string)
	OnMovePath                func(srcPath, targetDir string)
	OnDeletePath              func(path string)
	OnRevealPath              func(path string)
	OnOpenDefault             func(path string)
	GlassMode                 bool
	SettingsOpen              bool
	SettingsBadgeKind         string
	SettingsTooltip           string
	OnOpenSettings            func()
}

// View 渲染紧凑一体式左侧边栏（顶部工作区快速切换 + 大纲/文件分段胶囊）。
func (s *State) View(c *ui.Context, p Props) {
	s.DraggingPath = ""
	s.menuRenderedThisFrame = false
	t := c.Theme()
	activeTab := p.ActiveTab
	if activeTab != config.SidebarFiles {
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
		fs = 13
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

		ui.Row(c.Key("sb-hdr")).FillWidth().Shrink(0).Padding(8, 10).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(hdrBorder).DragWindow().Children(func() {
			RenderCompactTabTrack(c, "sb", sbPillMatchKey{}, p.GlassMode, []CompactTab{
				{
					ID:      "outline",
					Label:   i18n.T("大纲", "Outline"),
					Tooltip: i18n.T("大纲", "Outline"),
					Icon:    icons.BenchoOutline,
					Active:  activeTab == config.SidebarOutline,
					OnClick: func() {
						if p.OnChangeTab != nil {
							p.OnChangeTab(config.SidebarOutline)
						}
					},
				},
				{
					ID:      "files",
					Label:   i18n.T("文件", "Files"),
					Tooltip: i18n.T("文件", "Files"),
					Icon:    icons.BenchoFolder,
					Active:  activeTab == config.SidebarFiles,
					OnClick: func() {
						if p.OnChangeTab != nil {
							p.OnChangeTab(config.SidebarFiles)
						}
					},
				},
			})
			ui.Spacer(c)
			if p.OnOpenSettings != nil {
				tip := p.SettingsTooltip
				if tip == "" {
					tip = i18n.T("设置 (Ctrl+,)", "Settings (Ctrl+,)")
				}
				hoverBg := t.Border.Alpha(0.32)
				if t.Dark {
					hoverBg = ui.RGBA(255, 255, 255, 0.06)
				}
				setBtn := ui.Box(c.Key("sb-settings-btn")).Role(ui.RoleButton).KeepFocus().Shrink(0).
					Size(32, 32).Radius(8).Center().Cursor(ui.CursorPointer).
					Label(tip).Tooltip(tip).Background(ui.Transparent)
				icCol := t.TextMuted.Alpha(0.82)
				if p.SettingsOpen {
					setBtn.Background(t.Accent.Alpha(0.12))
					icCol = t.Accent
				} else if setBtn.Hovered() {
					setBtn.Background(hoverBg)
					icCol = t.Text
				}
				setBtn.Children(func() {
					ui.Icon(c, icons.Settings).FontSize(16.5).TextColor(icCol)
					if p.SettingsBadgeKind != "" {
						badgeCol := t.Accent
						if p.SettingsBadgeKind == "danger" {
							badgeCol = t.Danger
						}
						ui.Box(c.Key("sb-settings-badge")).Absolute().Top(5).Right(5).Size(6, 6).Radius(999).Background(badgeCol).PassThrough()
					}
				})
				if setBtn.Clicked() {
					p.OnOpenSettings()
				}
			}
		})

		ui.Box(c.Key("sb-tab-stage")).Grow(1).FillWidth().Clip().
			ChildExit(uianim.TabSlideXExit(dir)).Children(func() {
			ui.Column(c.Key("sb-pane-" + string(activeTab))).Absolute().Fill().
				Transition(uianim.TabSlideX(dir)).Children(func() {
				switch activeTab {
				case config.SidebarFiles:
					s.renderFiles(c, p, fs)
				default:
					s.renderOutline(c, p, fs)
				}
			})
		})
	})
	if s.openMenuID != "" && !s.menuRenderedThisFrame {
		s.openMenuID = ""
	}
}

func (s *State) renderOutline(c *ui.Context, p Props, fs float32) {
	t := c.Theme()
	ts := fonts.UITypeScale(fs)
	if p.IsPDF {
		s.renderPDFOutline(c, p, fs)
		return
	}
	if !p.OutlineOn {
		ui.Column(c).Fill().Center().Padding(20).Gap(8).Children(func() {
			ui.Icon(c, icons.BenchoOutline).FontSize(24).TextColor(t.TextMuted.Alpha(0.45))
			ui.Text(c, i18n.T("大纲已关闭", "Outline Disabled")).FontSize(ts.Caption).TextColor(t.TextMuted)
		})
		return
	}
	if len(p.Headings) == 0 {
		ui.Column(c).Fill().Center().Padding(20).Gap(8).Children(func() {
			ui.Icon(c, icons.BenchoOutline).FontSize(24).TextColor(t.TextMuted.Alpha(0.45))
			ui.Text(c, i18n.T("暂无标题", "No Headings")).FontSize(ts.Caption).TextColor(t.TextMuted)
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

	ui.Column(c).Fill().Children(func() {
		ui.Scroll(c.Key("outline-scroll")).Grow(1).FillWidth().Padding(6, 12, 8, 8).Children(func() {
			ui.Column(c).FillWidth().Gap(1.5).Children(func() {
				collapsedLevel := 0
				for i, h := range p.Headings {
					if collapsedLevel > 0 {
						if h.Level > collapsedLevel {
							continue
						}
						collapsedLevel = 0
					}
					if hasChildren[i] && s.CollapsedHeadings[h.ID] {
						collapsedLevel = h.Level
					}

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
							ui.Box(c.Key("oh-active-bar-" + h.ID)).Width(2.5).Height(13).Radius(1.5).Background(t.Accent).Shrink(0).
								Transition(uianim.SlidingPill(outlineBarMatchKey{}))
						}
						// H1/H2 含子标题时显示可折叠小箭头
						if hasChildren[i] {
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
						ui.Text(c, fmt.Sprintf("H%d", h.Level)).FontSize(ts.Micro).FontFeatures("tnum").
							TextColor(t.TextMuted.Alpha(0.75)).Shrink(0)

						txt := ui.Text(c, h.Title).SingleLine().Grow(1)
						switch h.Level {
						case 1:
							txt.FontSize(ts.Body).Bold().TextColor(t.Text)
						case 2:
							txt.FontSize(ts.Body).FontWeight(600).TextColor(t.Text.Alpha(0.92))
						default:
							txt.FontSize(ts.Caption).TextColor(t.Text.Alpha(0.88))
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
		pctTip := i18n.Tf("阅读进度 %d%%", "Reading progress %d%%", pct)
		headTip := i18n.Tf("共 %d 个标题", "%d headings", len(p.Headings))
		ui.Row(c).FillWidth().Padding(6, 12).Gap(8).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.75)).Children(func() {
			ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(ts.Micro).FontFeatures("tnum").TextColor(t.TextMuted).Shrink(0).Tooltip(pctTip)
			track := ui.Box(c).Grow(1).Height(4).Radius(999).Background(t.Border.Alpha(0.65)).Clip()
			accentCol := t.Accent
			pctRatio := float32(pct) / 100.0
			track.DrawOver(func(painter *ui.Painter, r ui.Rect) {
				painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * pctRatio, H: r.H}, accentCol, 2)
			})
			ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Tooltip(headTip).Children(func() {
				ui.Icon(c, icons.BenchoHash).FontSize(ts.Micro).TextColor(t.TextMuted)
				ui.Text(c, fmt.Sprintf("%d", len(p.Headings))).FontSize(ts.Micro).FontFeatures("tnum").TextColor(t.TextMuted)
			})
			if anyFoldable {
				foldTip := i18n.T("一键折叠全部子章节", "Collapse all subsections")
				foldIcon := icons.CollapseAll
				if allFolded {
					foldTip = i18n.T("一键展开全部子章节", "Expand all subsections")
					foldIcon = icons.ExpandAll
				}
				foldAllBtn := ui.Button(c.Key("outline-fold-all"), "").Label(foldTip).Tooltip(foldTip).
					Size(22, 22).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
				if foldAllBtn.Hovered() {
					foldAllBtn.Background(t.Border.Alpha(0.35)).TextColor(t.Text)
				}
				foldAllBtn.Children(func() {
					ui.Icon(c, foldIcon).FontSize(fs - 0.5)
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
			Placeholder(placeholder).FontSize(fs-0.5).Padding(2, 4).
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
