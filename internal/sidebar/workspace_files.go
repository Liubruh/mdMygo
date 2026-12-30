package sidebar

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/palette"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo/ui"
)

const (
	treeBaseStart  = float32(8)
	treeIndentStep = float32(18)
	treeIconSlotW  = float32(18)
	treeCurveR     = float32(5.5)
)

// projectPalette 沿用原型中的 5 组低饱和高辨识度项目色标，使侧边栏、标签页、面包屑与快速查找色标完全一致。
var projectPalette = []ui.Color{
	ui.RGB(79, 134, 237),  // 蓝 #4f86ed
	ui.RGB(78, 173, 117),  // 绿 #4ead75
	ui.RGB(223, 107, 147), // 粉 #df6b93
	ui.RGB(147, 112, 219), // 紫 #9370db
	ui.RGB(229, 169, 60),  // 琥珀 #e5a93c
}

// ProjectColor 按项目序号返回稳定的项目色标。
func ProjectColor(index int) ui.Color {
	if index < 0 {
		index = 0
	}
	return projectPalette[index%len(projectPalette)]
}

// ProjectColorForPath 根据路径匹配所属工作区项目根目录，返回对应色标、项目名与是否命中。
func ProjectColorForPath(roots []string, path string) (ui.Color, string, bool) {
	if strings.TrimSpace(path) == "" || len(roots) == 0 {
		return ui.Color{}, "", false
	}
	cleanPath := filepath.Clean(path)
	bestIdx := -1
	bestLen := -1
	for i, r := range roots {
		cleanRoot := filepath.Clean(strings.TrimSpace(r))
		if cleanRoot == "" || cleanRoot == "." {
			continue
		}
		if pathWithinRoot(cleanRoot, cleanPath) && len(cleanRoot) > bestLen {
			bestLen = len(cleanRoot)
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return ui.Color{}, "", false
	}
	return ProjectColor(bestIdx), filepath.Base(filepath.Clean(roots[bestIdx])), true
}

func pathWithinRoot(root, path string) bool {
	if sameFilePath(root, path) {
		return true
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".."
}

func normRootKey(p string) string {
	cleaned := filepath.Clean(strings.TrimSpace(p))
	if cleaned == "." {
		return ""
	}
	return strings.ToLower(cleaned)
}

// SetProjectRoots 同步多项目工作区的根目录列表，并保持与单根 PendingRoot / Tree 的向后兼容。
func (s *State) SetProjectRoots(roots []string) {
	if s == nil {
		return
	}
	var cleaned []string
	seen := make(map[string]bool, len(roots))
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if abs, err := filepath.Abs(r); err == nil {
			r = abs
		}
		r = filepath.Clean(r)
		k := normRootKey(r)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		cleaned = append(cleaned, r)
	}
	s.ProjectRootsList = cleaned
	for fk := range s.FailedRoots {
		baseKey := strings.TrimPrefix(fk, "all:")
		if !seen[baseKey] {
			delete(s.FailedRoots, fk)
		}
	}
	for lk := range s.LoadingRoots {
		baseKey := strings.TrimPrefix(lk, "all:")
		if !seen[baseKey] {
			delete(s.LoadingRoots, lk)
		}
	}
	for rk := range s.LoadingReadmes {
		if !seen[rk] {
			delete(s.LoadingReadmes, rk)
		}
	}
	for k := range s.ProjectTrees {
		if !seen[k] {
			delete(s.ProjectTrees, k)
		}
	}
	for k := range s.ProjectAllTrees {
		if !seen[k] {
			delete(s.ProjectAllTrees, k)
		}
	}
	for k := range s.ProjectReadmes {
		if !seen[k] {
			delete(s.ProjectReadmes, k)
		}
	}
	if len(s.FailedRoots) == 0 {
		s.LastError = ""
	}
	if len(cleaned) == 0 {
		s.PendingRoot = ""
		s.Tree = nil
		s.LoadingRoot = ""
		s.LastError = ""
		return
	}
	primary := cleaned[0]
	s.PendingRoot = primary
	if idx, ok := s.ProjectTrees[normRootKey(primary)]; ok && idx != nil {
		s.Tree = idx
	} else if s.Tree != nil && !sameFilePath(s.Tree.Root, primary) {
		s.Tree = nil
		s.LoadingRoot = ""
	}
}

// ProjectRoots 返回当前工作区的项目根目录有序列表（兼容单目录模式）。
func (s *State) ProjectRoots() []string {
	if s == nil {
		return nil
	}
	if len(s.ProjectRootsList) > 0 {
		out := make([]string, len(s.ProjectRootsList))
		copy(out, s.ProjectRootsList)
		return out
	}
	if r := s.RootPath(); r != "" {
		return []string{r}
	}
	return nil
}

// NeedsProjectLoads 返回当前视图下尚未扫描且未在后台加载中的项目根目录列表。
func (s *State) NeedsProjectLoads(mode config.FileViewMode) (needTrees []string, needReadmes []string) {
	if s == nil {
		return nil, nil
	}
	roots := s.ProjectRoots()
	for _, r := range roots {
		k := normRootKey(r)
		if k == "" {
			continue
		}
		if mode == config.FileViewReadme {
			if _, ok := s.ProjectReadmes[k]; !ok && !s.LoadingReadmes[k] {
				needReadmes = append(needReadmes, r)
			}
			// 同时确保基础树也按需就绪，便于切回文档视图秒开
			if _, ok := s.ProjectTrees[k]; !ok && !s.LoadingRoots[k] && s.FailedRoots[k] == "" {
				needTrees = append(needTrees, r)
			}
		} else if mode == config.FileViewAll {
			allKey := "all:" + k
			if _, ok := s.ProjectAllTrees[k]; !ok && !s.LoadingRoots[allKey] && s.FailedRoots[allKey] == "" {
				needTrees = append(needTrees, r)
			}
		} else {
			if _, ok := s.ProjectTrees[k]; !ok && !s.LoadingRoots[k] && s.FailedRoots[k] == "" {
				needTrees = append(needTrees, r)
			}
		}
	}
	return needTrees, needReadmes
}

// MarkProjectLoading 标记指定项目根目录正在后台扫描文件树。
func (s *State) MarkProjectLoading(root string, allMode bool) {
	if s == nil || root == "" {
		return
	}
	if s.LoadingRoots == nil {
		s.LoadingRoots = make(map[string]bool)
	}
	k := normRootKey(root)
	if allMode {
		s.LoadingRoots["all:"+k] = true
	} else {
		s.LoadingRoots[k] = true
		if sameFilePath(root, s.PendingRoot) {
			s.LoadingRoot = filepath.Clean(root)
		}
	}
}

// MarkProjectReadmesLoading 标记指定项目根目录正在后台扫描 README 列表。
func (s *State) MarkProjectReadmesLoading(root string) {
	if s == nil || root == "" {
		return
	}
	if s.LoadingReadmes == nil {
		s.LoadingReadmes = make(map[string]bool)
	}
	s.LoadingReadmes[normRootKey(root)] = true
}

func (s *State) hasActiveRoot(root string) bool {
	for _, ar := range s.ProjectRoots() {
		if sameFilePath(ar, root) {
			return true
		}
	}
	return false
}

// ApplyProjectIndex 应用单个项目的浅扫树索引，同时保持主树 s.Tree 同步。
func (s *State) ApplyProjectIndex(root string, idx *workspace.TreeIndex, allMode bool, err error) {
	if s == nil {
		return
	}
	k := normRootKey(root)
	failKey := k
	if allMode {
		failKey = "all:" + k
		delete(s.LoadingRoots, failKey)
	} else {
		delete(s.LoadingRoots, k)
		if sameFilePath(root, s.LoadingRoot) {
			s.LoadingRoot = ""
		}
	}
	if !s.hasActiveRoot(root) {
		return
	}
	if err != nil {
		if allMode {
			delete(s.ProjectAllTrees, k)
		} else {
			delete(s.ProjectTrees, k)
			if s.Tree != nil && sameFilePath(s.Tree.Root, root) {
				s.Tree = nil
			}
		}
		if failKey != "" {
			if s.FailedRoots == nil {
				s.FailedRoots = make(map[string]string)
			}
			s.FailedRoots[failKey] = err.Error()
		}
		s.LastError = err.Error()
		return
	}
	if idx == nil {
		return
	}
	if s.FailedRoots != nil {
		delete(s.FailedRoots, failKey)
	}
	s.LastError = ""
	if allMode {
		if s.ProjectAllTrees == nil {
			s.ProjectAllTrees = make(map[string]*workspace.TreeIndex)
		}
		s.ProjectAllTrees[k] = idx
	} else {
		if s.ProjectTrees == nil {
			s.ProjectTrees = make(map[string]*workspace.TreeIndex)
		}
		s.ProjectTrees[k] = idx
		roots := s.ProjectRoots()
		if (len(roots) > 0 && sameFilePath(roots[0], idx.Root)) || sameFilePath(s.PendingRoot, idx.Root) {
			s.Tree = idx
			s.PendingRoot = idx.Root
		}
	}
	s.TreeOutline.Open.Add(idx.Root)
	s.TreeOutline.Generation++
}

// ApplyProjectDirEntries 将按需加载的子目录条目合并到对应项目的文件树中。
func (s *State) ApplyProjectDirEntries(root, dir string, entries []workspace.Entry, allMode bool, err error) {
	if s == nil {
		return
	}
	cleanDir := filepath.Clean(dir)
	loadKey := normRootKey(cleanDir)
	if allMode {
		loadKey = "all:" + loadKey
	}
	delete(s.LoadingDirs, cleanDir)
	delete(s.LoadingDirs, loadKey)

	k := normRootKey(root)
	var tree *workspace.TreeIndex
	if allMode {
		tree = s.ProjectAllTrees[k]
	} else {
		tree = s.ProjectTrees[k]
		if tree == nil && s.Tree != nil && (root == "" || sameFilePath(s.Tree.Root, root)) {
			tree = s.Tree
		}
	}
	if tree == nil {
		return
	}
	if err != nil {
		tree.ApplyDirEntries(cleanDir, nil)
	} else {
		tree.ApplyDirEntries(cleanDir, entries)
	}
	s.TreeOutline.Generation++
}

// ApplyProjectReadmes 保存项目后台扫描得到的全部 README 元信息。
func (s *State) ApplyProjectReadmes(root string, docs []workspace.DocMeta) {
	if s == nil || root == "" {
		return
	}
	k := normRootKey(root)
	delete(s.LoadingReadmes, k)
	if !s.hasActiveRoot(root) {
		return
	}
	if s.ProjectReadmes == nil {
		s.ProjectReadmes = make(map[string][]workspace.DocMeta)
	}
	s.ProjectReadmes[k] = docs
	if s.ShelfTitles == nil {
		s.ShelfTitles = make(map[string]string)
	}
	if s.ShelfModTimes == nil {
		s.ShelfModTimes = make(map[string]int64)
	}
	for _, d := range docs {
		dk := normRootKey(d.Path)
		if d.Title != "" {
			s.ShelfTitles[dk] = d.Title
		}
		if d.ModTimeUnix > 0 {
			s.ShelfModTimes[dk] = d.ModTimeUnix
		}
	}
}

// UpdateShelfMeta 更新阅读架条目的磁盘修改时间与提取标题缓存。
func (s *State) UpdateShelfMeta(path, title string, modUnix int64) {
	if s == nil || path == "" {
		return
	}
	k := normRootKey(path)
	if s.ShelfTitles == nil {
		s.ShelfTitles = make(map[string]string)
	}
	if s.ShelfModTimes == nil {
		s.ShelfModTimes = make(map[string]int64)
	}
	if title != "" {
		s.ShelfTitles[k] = title
	}
	if modUnix > 0 {
		s.ShelfModTimes[k] = modUnix
	}
}

// AllProjectsCollapsed 判断当前展示的项目是否已全部折叠。
func (s *State) AllProjectsCollapsed(roots []string) bool {
	if s == nil || len(roots) == 0 {
		return false
	}
	for _, r := range roots {
		if !s.CollapsedProjects[normRootKey(r)] {
			return false
		}
	}
	return true
}

// CollapseAllProjectsFor 一键折叠指定项目列表及其已展开子目录。
func (s *State) CollapseAllProjectsFor(roots []string) {
	if s == nil {
		return
	}
	if s.CollapsedProjects == nil {
		s.CollapsedProjects = make(map[string]bool)
	}
	for _, r := range roots {
		s.CollapsedProjects[normRootKey(r)] = true
	}
	s.TreeOutline.Open.Clear()
	s.TreeOutline.Generation++
}

// ExpandAllProjectsFor 一键展开指定项目列表。
func (s *State) ExpandAllProjectsFor(roots []string) {
	if s == nil || s.CollapsedProjects == nil {
		return
	}
	for _, r := range roots {
		delete(s.CollapsedProjects, normRootKey(r))
	}
}

// ToggleAllProjectsCollapsed 在“全部折叠”与“全部展开”间切换，返回切换后是否全部折叠。
func (s *State) ToggleAllProjectsCollapsed(roots []string) bool {
	if s == nil {
		return false
	}
	if s.AllProjectsCollapsed(roots) {
		s.ExpandAllProjectsFor(roots)
		return false
	}
	s.CollapseAllProjectsFor(roots)
	return true
}

// SetCollapsedProjects 从持久化配置恢复已折叠项目集合。
func (s *State) SetCollapsedProjects(paths []string) {
	if s == nil {
		return
	}
	s.CollapsedProjects = make(map[string]bool, len(paths))
	for _, p := range paths {
		if k := normRootKey(p); k != "" {
			s.CollapsedProjects[k] = true
		}
	}
}

// CollapsedProjectPaths 返回当前处于折叠状态的项目路径列表（用于配置持久化）。
func (s *State) CollapsedProjectPaths(roots []string) []string {
	if s == nil || len(s.CollapsedProjects) == 0 {
		return nil
	}
	var out []string
	seen := make(map[string]bool, len(s.CollapsedProjects))
	for _, r := range roots {
		rk := normRootKey(r)
		if s.CollapsedProjects[rk] && !seen[rk] {
			seen[rk] = true
			out = append(out, filepath.Clean(r))
		}
	}
	for rk, collapsed := range s.CollapsedProjects {
		if collapsed && !seen[rk] {
			seen[rk] = true
			out = append(out, rk)
		}
	}
	sort.Strings(out)
	return out
}

// CollapseAllProjects 一键折叠所有项目与已展开子目录。
func (s *State) CollapseAllProjects() {
	if s == nil {
		return
	}
	s.CollapseAllProjectsFor(s.ProjectRoots())
}

// InvalidateCaches 清空缓存的文件树与 README 索引（用于强制刷新全部项目）。
func (s *State) InvalidateCaches() {
	if s == nil {
		return
	}
	s.ProjectTrees = make(map[string]*workspace.TreeIndex)
	s.ProjectAllTrees = make(map[string]*workspace.TreeIndex)
	s.ProjectReadmes = make(map[string][]workspace.DocMeta)
	s.Tree = nil
	s.LoadingRoot = ""
	s.LoadingRoots = make(map[string]bool)
	s.FailedRoots = make(map[string]string)
	s.LastError = ""
	s.LoadingReadmes = make(map[string]bool)
	s.LoadingDirs = make(map[string]bool)
	s.CacheGen++
}

func (s *State) rootLoadError(root string, allMode bool) string {
	if s == nil || len(s.FailedRoots) == 0 {
		return ""
	}
	rk := normRootKey(root)
	if rk == "" {
		return ""
	}
	if allMode {
		if msg := s.FailedRoots["all:"+rk]; msg != "" {
			return msg
		}
	}
	return s.FailedRoots[rk]
}

func isMissingDirError(errMsg string) bool {
	lower := strings.ToLower(errMsg)
	return strings.Contains(lower, "no such file") ||
		strings.Contains(lower, "cannot find the file") ||
		strings.Contains(lower, "cannot find the path") ||
		strings.Contains(lower, "does not exist")
}

func (s *State) renderRootErrorCard(c *ui.Context, p Props, fs float32, root, errMsg string, multiRoot bool) {
	t := c.Theme()
	missing := isMissingDirError(errMsg)
	title := i18n.T("无法读取此目录", "Failed to Read Folder")
	if missing {
		title = i18n.T("目录不存在或已移动", "Folder Missing or Moved")
	}
	card := ui.Column(c.Key("sb-root-err-"+normRootKey(root))).FillWidth().Margin(4, 2).Padding(12, 10).Gap(8).Radius(10)
	if p.GlassMode {
		card.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
	} else {
		card.Background(t.Surface.Alpha(0.55)).Border(1, t.Border.Alpha(0.65))
	}
	card.Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.AlertWarning).FontSize(fonts.UITypeScale(fs).Body).TextColor(t.Danger).Shrink(0)
			ui.Text(c, title).FontSize(fonts.UITypeScale(fs).Caption).Bold().TextColor(t.Text).Grow(1).MinWidth(0)
		})
		ui.Text(c, root).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).FillWidth()
		if !missing && strings.TrimSpace(errMsg) != "" {
			ui.Text(c, errMsg).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.Danger).FillWidth()
		}
		ui.Row(c).Gap(6).Wrap().FillWidth().Children(func() {
			if !multiRoot {
				if p.OnOpenFolder != nil {
					if ui.PrimaryButton(c.Key("sb-root-err-switch-"+normRootKey(root)), i18n.T("切换文件夹…", "Switch Folder…")).
						KeepFocus().Shrink(0).FontSize(fonts.UITypeScale(fs).Micro).Padding(4, 9).Radius(6).Clicked() {
						p.OnOpenFolder()
					}
				}
				if p.OnInitDefaultLibrary != nil {
					if ui.Button(c.Key("sb-root-err-init-"+normRootKey(root)), i18n.T("初始化默认库", "Init Default Library")).
						KeepFocus().Shrink(0).FontSize(fonts.UITypeScale(fs).Micro).Padding(4, 9).Radius(6).Clicked() {
						p.OnInitDefaultLibrary()
					}
				}
				if p.OnRefreshDir != nil {
					if ui.Button(c.Key("sb-root-err-retry-"+normRootKey(root)), i18n.T("重试", "Retry")).
						KeepFocus().Shrink(0).FontSize(fonts.UITypeScale(fs).Micro).Padding(4, 9).Radius(6).Clicked() {
						p.OnRefreshDir()
					}
				}
				return
			}
			if p.OnRemoveProjectFolder != nil {
				if ui.Button(c.Key("sb-root-err-rm-"+normRootKey(root)), i18n.T("从工作区移除", "Remove from Workspace")).
					KeepFocus().Shrink(0).FontSize(fonts.UITypeScale(fs).Micro).Padding(4, 9).Radius(6).Clicked() {
					p.OnRemoveProjectFolder(root)
				}
			}
			if p.OnRefreshDir != nil {
				if ui.Button(c.Key("sb-root-err-retry-"+normRootKey(root)), i18n.T("重试", "Retry")).
					KeepFocus().Shrink(0).FontSize(fonts.UITypeScale(fs).Micro).Padding(4, 9).Radius(6).Clicked() {
					p.OnRefreshDir()
				}
			}
		})
	})
}

func (s *State) projectTreeFor(root string, allMode bool) *workspace.TreeIndex {
	k := normRootKey(root)
	if allMode {
		return s.ProjectAllTrees[k]
	}
	if idx := s.ProjectTrees[k]; idx != nil {
		return idx
	}
	if s.Tree != nil && sameFilePath(s.Tree.Root, root) {
		return s.Tree
	}
	return nil
}

func (s *State) renderFiles(c *ui.Context, p Props, fs float32) {
	t := c.Theme()
	if s.CollapsedProjects == nil {
		s.CollapsedProjects = make(map[string]bool)
	}

	roots := p.WorkspaceRoots
	if len(roots) == 0 {
		roots = s.ProjectRoots()
	}
	inlineErrorShown := false
	for _, r := range roots {
		if len(roots) > 1 && s.CollapsedProjects[normRootKey(r)] {
			continue
		}
		if s.rootLoadError(r, false) != "" && s.projectTreeFor(r, false) == nil {
			inlineErrorShown = true
			break
		}
	}

	ui.Column(c).Fill().Children(func() {
		if s.LastError != "" && !inlineErrorShown {
			ui.Text(c, i18n.T("读取失败：", "Read failed: ")+s.LastError).FontSize(fs-1).TextColor(t.Danger).Padding(4, 12)
		}

		if len(roots) == 0 {
			s.renderEmptyFilesState(c, p, fs)
			return
		}

		singleLib := len(roots) == 1
		if singleLib {
			libRoot := roots[0]
			libName := strings.TrimSpace(p.WorkspaceName)
			if libName == "" {
				libName = filepath.Base(libRoot)
			}
			libTip := libName + "\n" + libRoot + "\n" + i18n.T("点击设置或切换父文件夹", "Click to set or switch parent folder")
			const (
				menuSwitchID = "lib-switch"
				menuMoreID   = "lib-more"
				menuNewID    = "lib-new"
			)
			hdrMenuOpen := s.openMenuID == menuSwitchID || s.openMenuID == menuMoreID || s.openMenuID == menuNewID
			rowHoverBg := ui.RGBA(0, 0, 0, 0.055)
			if t.Dark {
				rowHoverBg = ui.RGBA(255, 255, 255, 0.08)
			}

			ui.Box(c).FillWidth().Shrink(0).Padding(8, 8, 4, 8).Children(func() {
				projHdr := ui.Row(c.Key("sb-lib-hdr")).FillWidth().Shrink(0).MinHeight(32).
					Padding(2, 6, 2, 8).Gap(4).Radius(9).AlignItems(ui.Center).Transition(uianim.ColorFade())
				overHdrDF, isOverHdrDF := ui.DragOver[DraggedFile](projHdr)
				validHdrMove := p.OnMovePath != nil && isOverHdrDF && canDropPathInto(overHdrDF.Path, libRoot)
				hdrHovered := projHdr.Hovered()
				showHdrActions := hdrHovered || hdrMenuOpen
				if validHdrMove {
					projHdr.Background(t.Accent.Alpha(0.14)).Border(1, t.Accent.Alpha(0.65))
				} else if showHdrActions {
					projHdr.Background(rowHoverBg)
				}
				if p.OnMovePath != nil {
					if df, ok := ui.Drop[DraggedFile](projHdr); ok && canDropPathInto(df.Path, libRoot) {
						p.OnMovePath(df.Path, libRoot)
						c.AnimationFrame()
					}
				}
				projHdr.Children(func() {
					libSwitchBtn := ui.Row(c.Key("sb-lib-switcher")).KeepFocus().Grow(1).MinWidth(0).
						Gap(4).Padding(2, 2).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).
						Role(ui.RoleButton).Label(i18n.T("文档库", "Library")).Tooltip(libTip)
					libSwitchBtn.Children(func() {
						ui.Text(c, libName).FontSize(fonts.UITypeScale(fs).Title).Bold().TextColor(t.Text).
							SingleLine().Ellipsis("…").MinWidth(0)
						ui.Icon(c, icons.ChevronDown).FontSize(12).TextColor(t.TextMuted).Shrink(0)
					})
					if libSwitchBtn.Clicked() {
						s.toggleMenu(menuSwitchID)
						c.AnimationFrame()
					}
					if s.openMenuID == menuSwitchID {
						s.menuRenderedThisFrame = true
						palette.RenderDropdown(c, libSwitchBtn, palette.DropdownOptions{
							Key:         "dd-lib-switch",
							Width:       248,
							GlassEffect: p.GlassMode,
							Sections:    s.buildParentSwitchSections(p, libRoot),
							OnDismiss:   s.clearMenu,
						})
					}

					if validHdrMove {
						ui.Text(c, i18n.T("移至根目录", "Move to Root")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Accent).
							SingleLine().Ellipsis("…").Shrink(0)
					} else if showHdrActions {
						moreBtn := quietHoverIconBtn(c, "sb-lib-more", i18n.T("更多操作", "More Actions"), icons.MoreHorizontal, 28, 15.5, s.openMenuID == menuMoreID)
						if moreBtn.Clicked() {
							s.toggleMenu(menuMoreID)
							c.AnimationFrame()
						}
						if s.openMenuID == menuMoreID {
							s.menuRenderedThisFrame = true
							palette.RenderDropdown(c, moreBtn, palette.DropdownOptions{
								Key:         "dd-lib-more",
								Width:       236,
								GlassEffect: p.GlassMode,
								Sections:    s.buildLibraryMoreSections(c, p, libRoot),
								OnDismiss:   s.clearMenu,
							})
						}

						newBtn := quietHoverIconBtn(c, "sb-lib-new", i18n.T("新建", "New"), icons.Plus, 28, 15.5, s.openMenuID == menuNewID)
						if newBtn.Clicked() {
							s.toggleMenu(menuNewID)
							c.AnimationFrame()
						}
						if s.openMenuID == menuNewID {
							s.menuRenderedThisFrame = true
							palette.RenderDropdown(c, newBtn, palette.DropdownOptions{
								Key:         "dd-lib-new",
								Width:       228,
								GlassEffect: p.GlassMode,
								Sections:    s.buildNewImportSections(p, libRoot),
								OnDismiss:   s.clearMenu,
							})
						}
					}
				})
				s.attachLibraryContextMenu(c, projHdr, p, roots)
			})

			ui.Scroll(c.Key("files-main-scroll")).Grow(1).FillWidth().Padding(2, 8, 14, 8).Children(func() {
				s.renderSingleLibraryTree(c, p, fs, libRoot)
			})
			return
		}

		wsName := strings.TrimSpace(p.WorkspaceName)
		if wsName == "" {
			wsName = i18n.T("工作区", "Workspace")
		}
		wsTip := i18n.Tf("切换工作区（%d 个项目）", "Switch workspace (%d projects)", len(roots))
		const (
			menuSwitchID = "ws-switch"
			menuMoreID   = "ws-more"
		)
		hdrMenuOpen := s.openMenuID == menuSwitchID || s.openMenuID == menuMoreID
		rowHoverBg := ui.RGBA(0, 0, 0, 0.055)
		if t.Dark {
			rowHoverBg = ui.RGBA(255, 255, 255, 0.08)
		}
		ui.Box(c).FillWidth().Shrink(0).Padding(8, 8, 4, 8).Children(func() {
			projHdr := ui.Row(c.Key("sb-projects-hdr")).FillWidth().Shrink(0).MinHeight(32).
				Padding(2, 6, 2, 8).Gap(4).Radius(9).AlignItems(ui.Center).Transition(uianim.ColorFade())
			showHdrActions := projHdr.Hovered() || hdrMenuOpen
			if showHdrActions {
				projHdr.Background(rowHoverBg)
			}
			projHdr.Children(func() {
				wsBtn := ui.Row(c.Key("sb-ws-switcher")).KeepFocus().Grow(1).MinWidth(0).
					Gap(4).Padding(2, 2).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).
					Role(ui.RoleButton).Label(i18n.T("工作区", "Workspace")).Tooltip(wsTip)
				wsBtn.Children(func() {
					ui.Text(c, wsName).FontSize(fonts.UITypeScale(fs).Title).Bold().TextColor(t.Text).
						SingleLine().Ellipsis("…").MinWidth(0)
					ui.Icon(c, icons.ChevronDown).FontSize(12).TextColor(t.TextMuted).Shrink(0)
				})
				if wsBtn.Clicked() {
					s.toggleMenu(menuSwitchID)
					c.AnimationFrame()
				}
				if s.openMenuID == menuSwitchID {
					s.menuRenderedThisFrame = true
					palette.RenderDropdown(c, wsBtn, palette.DropdownOptions{
						Key:         "dd-ws-switch",
						Width:       248,
						GlassEffect: p.GlassMode,
						Sections:    s.buildParentSwitchSections(p, ""),
						OnDismiss:   s.clearMenu,
					})
				}
				if showHdrActions {
					moreBtn := quietHoverIconBtn(c, "sb-ws-more", i18n.T("更多操作", "More Actions"), icons.MoreHorizontal, 28, 15.5, s.openMenuID == menuMoreID)
					if moreBtn.Clicked() {
						s.toggleMenu(menuMoreID)
						c.AnimationFrame()
					}
					if s.openMenuID == menuMoreID {
						s.menuRenderedThisFrame = true
						palette.RenderDropdown(c, moreBtn, palette.DropdownOptions{
							Key:         "dd-ws-more",
							Width:       236,
							GlassEffect: p.GlassMode,
							Sections:    s.buildWorkspaceMoreSections(c, p, roots),
							OnDismiss:   s.clearMenu,
						})
					}
				}
			})
			s.attachLibraryContextMenu(c, projHdr, p, roots)
		})

		ui.Scroll(c.Key("files-main-scroll")).Grow(1).FillWidth().Padding(2, 8, 14, 8).Children(func() {
			ui.Column(c).FillWidth().Padding(0, 0).Children(func() {
				for idx, root := range roots {
					s.renderProjectBlock(c, p, fs, idx, root, roots, config.FileViewDocs, nil, true)
				}
			})
		})
	})
}

func (s *State) toggleMenu(id string) {
	if s.openMenuID == id {
		s.openMenuID = ""
	} else {
		s.openMenuID = id
	}
}

func (s *State) clearMenu() {
	s.openMenuID = ""
}

func quietHoverIconBtn(c *ui.Context, key, tip string, ic *ui.SVG, sz, icSz float32, active bool) ui.Element {
	t := c.Theme()
	btn := ui.Box(c.Key(key)).Role(ui.RoleButton).KeepFocus().Shrink(0).Label(tip).Tooltip(tip).
		Size(sz, sz).Radius(999).Center().Cursor(ui.CursorPointer).
		Background(ui.Transparent).Transition(uianim.ColorFade())
	icCol := t.TextMuted
	if active || btn.Hovered() {
		icCol = t.Text
		if t.Dark {
			btn.Background(ui.RGBA(255, 255, 255, 0.14))
		} else {
			btn.Background(t.Background).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.08))
		}
	}
	btn.Children(func() {
		ui.Icon(c, ic).FontSize(icSz).TextColor(icCol)
	})
	return btn
}

func (s *State) buildParentSwitchSections(p Props, activeRoot string) []palette.DropdownSection {
	var top []palette.DropdownItem
	if p.OnOpenFolder != nil {
		top = append(top, palette.DropdownItem{
			Key:         "set-parent",
			Label:       i18n.T("设置 / 切换父文件夹…", "Set / Switch Parent Folder…"),
			Description: i18n.T("选择本地目录作为文档库根目录", "Choose a local folder as library root"),
			Icon:        icons.QuietFolderOpen,
			OnClick:     p.OnOpenFolder,
		})
	}
	if p.OnOpenWorkspaces != nil {
		top = append(top, palette.DropdownItem{
			Key:     "manage-libs",
			Label:   i18n.T("管理全部文档库与工作区…", "Manage Libraries & Workspaces…"),
			Icon:    icons.BenchoLibrary,
			OnClick: p.OnOpenWorkspaces,
		})
	}
	if p.OnAddProjectFolder != nil {
		top = append(top, palette.DropdownItem{
			Key:     "add-proj",
			Label:   i18n.T("添加项目文件夹到工作区…", "Add Project Folder to Workspace…"),
			Icon:    icons.FolderPlus,
			OnClick: p.OnAddProjectFolder,
		})
	}
	secs := []palette.DropdownSection{{
		Title: i18n.T("父文件夹", "Parent Folder"),
		Items: top,
	}}
	if len(p.RecentFolders) > 0 && p.OnOpenRecentFolder != nil {
		limit := min(len(p.RecentFolders), 5)
		rec := make([]palette.DropdownItem, 0, limit)
		for i := 0; i < limit; i++ {
			dir := p.RecentFolders[i]
			rec = append(rec, palette.DropdownItem{
				Key:         fmt.Sprintf("rec-%d", i),
				Label:       filepath.Base(dir),
				Description: dir,
				Icon:        icons.QuietFolder,
				Selected:    activeRoot != "" && sameFilePath(dir, activeRoot),
				OnClick:     func() { p.OnOpenRecentFolder(dir) },
			})
		}
		secs = append(secs, palette.DropdownSection{
			Title: i18n.T("最近打开", "Recent"),
			Items: rec,
		})
	}
	return secs
}

func (s *State) buildLibraryMoreSections(c *ui.Context, p Props, libRoot string) []palette.DropdownSection {
	var viewItems []palette.DropdownItem
	if p.OnRefreshDir != nil {
		viewItems = append(viewItems, palette.DropdownItem{
			Key:     "refresh",
			Label:   i18n.T("刷新文档库", "Refresh Library"),
			Icon:    icons.BenchoRefresh,
			OnClick: p.OnRefreshDir,
		})
	}
	viewItems = append(viewItems, palette.DropdownItem{
		Key:   "collapse-all",
		Label: i18n.T("折叠全部文件夹", "Collapse All Folders"),
		Icon:  icons.CollapseAll,
		OnClick: func() {
			s.TreeOutline.Open.Clear()
			s.TreeOutline.Open.Add(libRoot)
			s.TreeOutline.Generation++
			c.AnimationFrame()
		},
	})

	var libItems []palette.DropdownItem
	if p.OnOpenWorkspaces != nil {
		libItems = append(libItems, palette.DropdownItem{
			Key:     "switch-lib",
			Label:   i18n.T("切换 / 管理文档库…", "Switch / Manage Library…"),
			Icon:    icons.BenchoLibrary,
			OnClick: p.OnOpenWorkspaces,
		})
	}
	if p.OnOpenFolder != nil {
		libItems = append(libItems, palette.DropdownItem{
			Key:     "open-folder",
			Label:   i18n.T("打开文件夹作为文档库…", "Open Folder as Library…"),
			Icon:    icons.QuietFolderOpen,
			OnClick: p.OnOpenFolder,
		})
	}
	if p.OnAddProjectFolder != nil {
		libItems = append(libItems, palette.DropdownItem{
			Key:     "add-proj",
			Label:   i18n.T("添加项目文件夹到工作区…", "Add Project Folder to Workspace…"),
			Icon:    icons.FolderPlus,
			OnClick: p.OnAddProjectFolder,
		})
	}

	var sysItems []palette.DropdownItem
	if p.OnRevealPath != nil {
		sysItems = append(sysItems, palette.DropdownItem{
			Key:     "reveal",
			Label:   i18n.T("在文件资源管理器中显示", "Reveal in File Manager"),
			Icon:    icons.FolderOpen,
			OnClick: func() { p.OnRevealPath(libRoot) },
		})
	}
	if p.OnCopyPath != nil {
		sysItems = append(sysItems, palette.DropdownItem{
			Key:     "copy-path",
			Label:   i18n.T("复制路径", "Copy Path"),
			Icon:    icons.Copy,
			OnClick: func() { p.OnCopyPath(libRoot) },
		})
	}
	return []palette.DropdownSection{
		{Items: viewItems},
		{Items: libItems},
		{Items: sysItems},
	}
}

func (s *State) buildWorkspaceMoreSections(c *ui.Context, p Props, roots []string) []palette.DropdownSection {
	var top []palette.DropdownItem
	if p.OnRefreshDir != nil {
		top = append(top, palette.DropdownItem{
			Key:     "refresh-all",
			Label:   i18n.T("刷新全部项目", "Refresh All Projects"),
			Icon:    icons.BenchoRefresh,
			OnClick: p.OnRefreshDir,
		})
	}
	togLabel := i18n.T("全部折叠项目", "Collapse All Projects")
	togIcon := icons.CollapseAll
	if s.AllProjectsCollapsed(roots) {
		togLabel = i18n.T("全部展开项目", "Expand All Projects")
		togIcon = icons.ExpandAll
	}
	top = append(top, palette.DropdownItem{
		Key:   "toggle-all",
		Label: togLabel,
		Icon:  togIcon,
		OnClick: func() {
			s.ToggleAllProjectsCollapsed(roots)
			if p.OnCollapsedProjectsChange != nil {
				p.OnCollapsedProjectsChange(s.CollapsedProjectPaths(roots))
			}
			c.AnimationFrame()
		},
	})
	var wsItems []palette.DropdownItem
	if p.OnAddProjectFolder != nil {
		wsItems = append(wsItems, palette.DropdownItem{
			Key:     "add-proj",
			Label:   i18n.T("添加项目文件夹", "Add Project Folder"),
			Icon:    icons.FolderPlus,
			OnClick: p.OnAddProjectFolder,
		})
	}
	if p.OnOpenWorkspaces != nil {
		wsItems = append(wsItems, palette.DropdownItem{
			Key:     "switch-ws",
			Label:   i18n.T("切换 / 管理工作区…", "Switch / Manage Workspace…"),
			Icon:    icons.Workspace,
			OnClick: p.OnOpenWorkspaces,
		})
	}
	return []palette.DropdownSection{{Items: top}, {Items: wsItems}}
}

func (s *State) buildNewImportSections(p Props, targetDir string) []palette.DropdownSection {
	createItems := []palette.DropdownItem{
		{
			Key:     "new-md",
			Label:   i18n.T("Markdown 文档", "Markdown Document"),
			Icon:    icons.QuietMarkdown,
			OnClick: func() { s.BeginNewFile(targetDir) },
		},
		{
			Key:     "new-folder",
			Label:   i18n.T("文件夹", "Folder"),
			Icon:    icons.QuietFolder,
			OnClick: func() { s.BeginNewFolder(targetDir) },
		},
	}
	var importItems []palette.DropdownItem
	if p.OnImportFiles != nil {
		importItems = append(importItems, palette.DropdownItem{
			Key:     "imp-files",
			Label:   i18n.T("导入文件…", "Import Files…"),
			Icon:    icons.BenchoImport,
			OnClick: func() { p.OnImportFiles(targetDir) },
		})
	}
	if p.OnImportFolder != nil {
		importItems = append(importItems, palette.DropdownItem{
			Key:     "imp-folder",
			Label:   i18n.T("导入文件夹…", "Import Folder…"),
			Icon:    icons.FolderPlus,
			OnClick: func() { p.OnImportFolder(targetDir) },
		})
	}
	return []palette.DropdownSection{
		{Title: i18n.T("新建", "New"), Items: createItems},
		{Title: i18n.T("导入", "Import"), Items: importItems},
	}
}

func (s *State) buildFolderMoreSections(p Props, path string) []palette.DropdownSection {
	var editItems []palette.DropdownItem
	editItems = append(editItems, palette.DropdownItem{
		Key:     "rename",
		Label:   i18n.T("重命名", "Rename"),
		Icon:    icons.BenchoPenLine,
		OnClick: func() { s.BeginRename(path) },
	})
	if p.OnRevealPath != nil {
		editItems = append(editItems, palette.DropdownItem{
			Key:     "reveal",
			Label:   i18n.T("在文件资源管理器中显示", "Reveal in File Manager"),
			Icon:    icons.FolderOpen,
			OnClick: func() { p.OnRevealPath(path) },
		})
	}
	if p.OnCopyPath != nil {
		editItems = append(editItems, palette.DropdownItem{
			Key:     "copy-path",
			Label:   i18n.T("复制路径", "Copy Path"),
			Icon:    icons.Copy,
			OnClick: func() { p.OnCopyPath(path) },
		})
	}
	if p.OnRefreshDir != nil {
		editItems = append(editItems, palette.DropdownItem{
			Key:     "refresh",
			Label:   i18n.T("刷新目录", "Refresh Folder"),
			Icon:    icons.BenchoRefresh,
			OnClick: p.OnRefreshDir,
		})
	}
	var dangerItems []palette.DropdownItem
	if p.OnDeletePath != nil {
		dangerItems = append(dangerItems, palette.DropdownItem{
			Key:     "delete",
			Label:   i18n.T("删除文件夹", "Delete Folder"),
			Icon:    icons.Trash,
			Danger:  true,
			OnClick: func() { p.OnDeletePath(path) },
		})
	}
	return []palette.DropdownSection{{Items: editItems}, {Items: dangerItems}}
}

func (s *State) buildFileMoreSections(p Props, path string, nonDoc bool) []palette.DropdownSection {
	var openItems []palette.DropdownItem
	if !nonDoc {
		if p.OnOpenInNewTab != nil {
			openItems = append(openItems, palette.DropdownItem{
				Key:     "new-tab",
				Label:   i18n.T("在新标签页中打开", "Open in New Tab"),
				Icon:    icons.Plus,
				OnClick: func() { p.OnOpenInNewTab(path) },
			})
		}
		if p.OnOpenSplitHorizontal != nil {
			openItems = append(openItems, palette.DropdownItem{
				Key:     "split-h",
				Label:   i18n.T("在左右分屏中打开", "Open in Split Right"),
				Icon:    icons.SplitHorizontal,
				OnClick: func() { p.OnOpenSplitHorizontal(path) },
			})
		}
		if p.OnOpenSplitVertical != nil {
			openItems = append(openItems, palette.DropdownItem{
				Key:     "split-v",
				Label:   i18n.T("在上下分屏中打开", "Open in Split Down"),
				Icon:    icons.SplitVertical,
				OnClick: func() { p.OnOpenSplitVertical(path) },
			})
		}
	}
	var fileItems []palette.DropdownItem
	fileItems = append(fileItems, palette.DropdownItem{
		Key:     "rename",
		Label:   i18n.T("重命名", "Rename"),
		Icon:    icons.BenchoPenLine,
		OnClick: func() { s.BeginRename(path) },
	})
	if p.OnRevealPath != nil {
		fileItems = append(fileItems, palette.DropdownItem{
			Key:     "reveal",
			Label:   i18n.T("在文件资源管理器中显示", "Reveal in File Manager"),
			Icon:    icons.FolderOpen,
			OnClick: func() { p.OnRevealPath(path) },
		})
	}
	if p.OnCopyPath != nil {
		fileItems = append(fileItems, palette.DropdownItem{
			Key:     "copy-path",
			Label:   i18n.T("复制路径", "Copy Path"),
			Icon:    icons.Copy,
			OnClick: func() { p.OnCopyPath(path) },
		})
	}
	if p.OnOpenDefault != nil {
		fileItems = append(fileItems, palette.DropdownItem{
			Key:     "open-default",
			Label:   i18n.T("用系统默认程序打开", "Open with Default App"),
			Icon:    icons.ExternalLink,
			OnClick: func() { p.OnOpenDefault(path) },
		})
	}
	var dangerItems []palette.DropdownItem
	if p.OnDeletePath != nil {
		dangerItems = append(dangerItems, palette.DropdownItem{
			Key:     "delete",
			Label:   i18n.T("删除文件", "Delete File"),
			Icon:    icons.Trash,
			Danger:  true,
			OnClick: func() { p.OnDeletePath(path) },
		})
	}
	return []palette.DropdownSection{{Items: openItems}, {Items: fileItems}, {Items: dangerItems}}
}

func (s *State) attachLibraryContextMenu(c *ui.Context, el ui.Element, p Props, wsRoots []string) {
	el.ContextMenu(func(m *ui.Menu) {
		if p.OnImportFiles != nil {
			target := ""
			if len(wsRoots) == 1 {
				target = wsRoots[0]
			}
			if m.Item(i18n.T("导入文件到文档库…", "Import Files to Library…")).Chosen() {
				p.OnImportFiles(target)
			}
		}
		if p.OnImportFolder != nil {
			target := ""
			if len(wsRoots) == 1 {
				target = wsRoots[0]
			}
			if m.Item(i18n.T("导入文件夹到文档库…", "Import Folder to Library…")).Chosen() {
				p.OnImportFolder(target)
			}
		}
		if p.OnOpenWorkspaces != nil {
			if m.Item(i18n.T("切换 / 管理文档库…", "Switch / Manage Library…")).Chosen() {
				p.OnOpenWorkspaces()
			}
		}
		if p.OnAddProjectFolder != nil {
			if m.Item(i18n.T("添加项目文件夹到工作区…", "Add Project Folder to Workspace…")).Chosen() {
				p.OnAddProjectFolder()
			}
		}
		if m.Item(i18n.T("打开文件夹作为文档库…", "Open Folder as Library…")).Chosen() && p.OnOpenFolder != nil {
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
			if len(wsRoots) == 1 {
				if m.Item(i18n.T("折叠全部文件夹", "Collapse All Folders")).Chosen() {
					s.TreeOutline.Open.Clear()
					s.TreeOutline.Open.Add(wsRoots[0])
					s.TreeOutline.Generation++
					c.AnimationFrame()
				}
				if m.Item(i18n.T("刷新文档库", "Refresh Library")).Chosen() && p.OnRefreshDir != nil {
					p.OnRefreshDir()
				}
			} else {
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
}

func (s *State) renderSingleLibraryTree(c *ui.Context, p Props, fs float32, root string) {
	t := c.Theme()
	tree := s.projectTreeFor(root, false)
	creatingHere := (s.InlineMode == InlineNewFile || s.InlineMode == InlineNewFolder) &&
		pathWithinRoot(root, s.InlineTargetDir)

	treeBox := ui.Column(c.Key("sb-lib-dropzone")).FillWidth().MinHeight(120).Radius(12).Padding(2, 0).Gap(0)
	overRootDF, isOverRootDF := ui.DragOver[DraggedFile](treeBox)
	validRootMove := p.OnMovePath != nil && isOverRootDF && canDropPathInto(overRootDF.Path, root)
	if p.OnImportPaths != nil {
		if dropped := treeBox.DroppedFiles(); len(dropped) > 0 {
			p.OnImportPaths(dropped, root)
			c.AnimationFrame()
		}
	}
	if p.OnMovePath != nil {
		if df, ok := ui.Drop[DraggedFile](treeBox); ok && canDropPathInto(df.Path, root) {
			p.OnMovePath(df.Path, root)
			c.AnimationFrame()
		}
	}
	if (p.OnImportPaths != nil && treeBox.FileDragOver()) || validRootMove {
		treeBox.Border(1.5, t.Accent.Alpha(0.7)).Background(t.Accent.Alpha(0.06))
	}
	treeBox.Children(func() {
		if validRootMove {
			ui.Row(c).FillWidth().Padding(4, 8).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.BenchoFolderOpen).FontSize(fonts.UITypeScale(fs).Caption).TextColor(t.Accent)
				ui.Text(c, i18n.T("松手移到文档库根目录", "Drop to move to Library root")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Accent)
			})
		} else if p.OnImportPaths != nil && treeBox.FileDragOver() {
			ui.Row(c).FillWidth().Padding(4, 8).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.BenchoImport).FontSize(fonts.UITypeScale(fs).Caption).TextColor(t.Accent)
				ui.Text(c, i18n.T("松手复制导入到文档库", "Drop to copy-import into Library")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Accent)
			})
		}
		if tree == nil {
			if errMsg := s.rootLoadError(root, false); errMsg != "" {
				s.renderRootErrorCard(c, p, fs, root, errMsg, false)
				return
			}
			if creatingHere {
				ui.Box(c).FillWidth().Padding(1, 0).Children(func() {
					ui.Box(c).FillWidth().Padding(0, 0, 0, treeBaseStart).Children(func() {
						s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
					})
				})
			}
			ui.Text(c, i18n.T("正在加载目录…", "Loading folder…")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).Padding(3, 10, 6, 12)
			return
		}
		if creatingHere && sameFilePath(s.InlineTargetDir, tree.Root) {
			ui.Box(c).FillWidth().Padding(1, 0).Children(func() {
				ui.Box(c).FillWidth().Padding(0, 0, 0, treeBaseStart).Children(func() {
					s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
				})
			})
		}
		shown := s.renderTreeChildren(c, p, fs, root, tree, tree.Root, filepath.Base(root), 0, nil, false, nil)
		if shown == 0 && !creatingHere {
			ui.Column(c.Key("sb-lib-empty")).FillWidth().Margin(4, 2).Padding(12, 10).Gap(8).
				Radius(10).AlignItems(ui.Center).Background(t.Surface.Alpha(0.45)).
				Border(1, t.Border.Alpha(0.55)).Children(func() {
				ui.Icon(c, icons.BenchoImport).FontSize(fs + 4).TextColor(t.TextMuted.Alpha(0.75))
				ui.Text(c, i18n.T("拖入文件或文件夹复制导入", "Drop files or folders to copy-import")).
					FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
				if p.OnImportFiles != nil || p.OnImportFolder != nil {
					ui.Row(c).Gap(6).Wrap().Justify(ui.Center).Children(func() {
						if p.OnImportFiles != nil {
							if ui.PrimaryButton(c.Key("sb-lib-empty-imp-files"), i18n.T("导入文件…", "Import Files…")).
								FontSize(fonts.UITypeScale(fs).Micro).Padding(4, 9).Radius(6).Clicked() {
								p.OnImportFiles(root)
							}
						}
						if p.OnImportFolder != nil {
							if ui.Button(c.Key("sb-lib-empty-imp-folder"), i18n.T("导入文件夹…", "Import Folder…")).
								FontSize(fonts.UITypeScale(fs).Micro).Padding(4, 9).Radius(6).Clicked() {
								p.OnImportFolder(root)
							}
						}
					})
				}
			})
		}
	})
}

func (s *State) renderEmptyFilesState(c *ui.Context, p Props, fs float32) {
	t := c.Theme()
	ui.Scroll(c.Key("ft-empty-scroll")).Grow(1).FillWidth().Padding(16).Children(func() {
		ui.Column(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.BenchoLibrary).FontSize(26).TextColor(t.TextMuted.Alpha(0.45))
			ui.Text(c, i18n.T("未配置文档库", "No Library Configured")).FontSize(fonts.UITypeScale(fs).Body).Bold().TextColor(t.TextMuted)
			if p.OnInitDefaultLibrary != nil {
				if ui.PrimaryButton(c.Key("ft-empty-init-lib"), i18n.T("初始化默认文档库", "Initialize Default Library")).FontSize(fs-0.5).Padding(6, 12).Radius(8).Clicked() {
					p.OnInitDefaultLibrary()
				}
				if p.OnOpenFolder != nil {
					if ui.Button(c.Key("ft-empty-open"), i18n.T("打开文件夹作为文档库…", "Open Folder as Library…")).FontSize(fs-1).Padding(5, 10).Radius(7).Clicked() {
						p.OnOpenFolder()
					}
				}
			} else if ui.PrimaryButton(c.Key("ft-empty-open"), i18n.T("打开文件夹…", "Open Folder…")).FontSize(fs-0.5).Padding(6, 12).Radius(8).Clicked() && p.OnOpenFolder != nil {
				p.OnOpenFolder()
			}
			if p.OnOpenWorkspaces != nil {
				if ui.Button(c.Key("ft-empty-workspaces"), i18n.T("切换 / 管理文档库…", "Switch / Manage Library…")).FontSize(fs-1).Padding(5, 10).Radius(7).Clicked() {
					p.OnOpenWorkspaces()
				}
			}
			if len(p.RecentFolders) > 0 {
				ui.Text(c, i18n.T("最近打开", "Recent")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.TextMuted).Padding(8, 0, 0, 0)
				limit := min(len(p.RecentFolders), 6)
				for i := 0; i < limit; i++ {
					dirPath := p.RecentFolders[i]
					card := ui.Row(c.Key(fmt.Sprintf("ft-rec-dir-%d", i))).FillWidth().Padding(7, 9).Gap(7).
						Radius(8).AlignItems(ui.Center).Background(t.Background).Border(1, t.Border.Alpha(0.75)).
						Cursor(ui.CursorPointer)
					if p.GlassMode {
						card.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
					}
					if card.Hovered() {
						card.Border(1, t.Accent.Alpha(0.6)).Background(t.Accent.Alpha(0.06))
					}
					card.Children(func() {
						ui.Icon(c, icons.Folder).FontSize(fs + 1).TextColor(t.Accent.Alpha(0.85))
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, filepath.Base(dirPath)).FontSize(fonts.UITypeScale(fs).Caption).Bold().TextColor(t.Text).SingleLine()
							ui.Text(c, dirPath).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).SingleLine()
						})
					})
					if card.Clicked() && p.OnOpenRecentFolder != nil {
						p.OnOpenRecentFolder(dirPath)
					}
				}
			}
		})
	})
}

func (s *State) renderProjectBlock(
	c *ui.Context, p Props, fs float32,
	projIdx int, root string, roots []string, viewMode config.FileViewMode,
	filterTerms []string, multiRoot bool,
) int {
	t := c.Theme()
	rk := normRootKey(root)
	projName := filepath.Base(filepath.Clean(root))
	projCol := ProjectColor(projIdx)
	allMode := viewMode == config.FileViewAll

	if viewMode == config.FileViewReadme {
		docs, scanned := s.ProjectReadmes[rk]
		var matched []workspace.DocMeta
		for _, d := range docs {
			if matchFilterTerms(filterTerms, projName, d.RelPath, d.Title, d.Subtitle) {
				matched = append(matched, d)
			}
		}
		if len(filterTerms) > 0 && scanned && len(matched) == 0 {
			return 0
		}

		collapsed := s.CollapsedProjects[rk] && len(filterTerms) == 0
		countLabel := ""
		if scanned {
			countLabel = fmt.Sprintf("%d", len(matched))
		} else if s.LoadingReadmes[rk] {
			countLabel = "…"
		}
		s.renderProjectHeader(c, p, fs, root, roots, projName, projCol, collapsed, countLabel, multiRoot)
		if collapsed {
			return len(matched)
		}
		if !scanned {
			ui.Text(c, i18n.T("正在扫描 README…", "Scanning READMEs…")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).Padding(3, 10, 6, 26)
			return 0
		}
		if len(matched) == 0 {
			ui.Text(c, i18n.T("此项目下暂无 README", "No READMEs in this project")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted.Alpha(0.72)).Padding(2, 10, 6, 26)
			return 0
		}
		for _, d := range matched {
			s.renderReadmeRow(c, p, fs, d)
		}
		return len(matched)
	}

	tree := s.projectTreeFor(root, allMode)
	loadErr := s.rootLoadError(root, allMode)
	collapsed := s.CollapsedProjects[rk] && len(filterTerms) == 0
	creatingHere := (s.InlineMode == InlineNewFile || s.InlineMode == InlineNewFolder) &&
		pathWithinRoot(root, s.InlineTargetDir)

	countLabel := ""
	if tree != nil {
		countLabel = fmt.Sprintf("%d", len(tree.Children[tree.Root]))
	} else if loadErr == "" && (s.LoadingRoots[rk] || s.LoadingRoots["all:"+rk]) {
		countLabel = "…"
	}

	if len(filterTerms) > 0 && tree != nil {
		if !s.treeHasFilterMatch(tree, tree.Root, projName, filterTerms, 0) {
			return 0
		}
	}

	s.renderProjectHeader(c, p, fs, root, roots, projName, projCol, collapsed, countLabel, multiRoot)
	if collapsed && !creatingHere {
		return 0
	}
	if tree == nil {
		if loadErr != "" {
			s.renderRootErrorCard(c, p, fs, root, loadErr, multiRoot)
			return 0
		}
		if creatingHere {
			s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
		}
		ui.Text(c, i18n.T("正在加载目录…", "Loading folder…")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).Padding(3, 10, 6, 26)
		return 0
	}

	shown := 0
	projBody := ui.Column(c.Key("proj-body-" + rk)).FillWidth().Gap(0)
	if p.OnMovePath != nil {
		if df, ok := ui.Drop[DraggedFile](projBody); ok && canDropPathInto(df.Path, root) {
			p.OnMovePath(df.Path, root)
			c.AnimationFrame()
		}
	}
	projBody.Children(func() {
		if creatingHere && sameFilePath(s.InlineTargetDir, tree.Root) {
			ui.Box(c).FillWidth().Padding(1, 0).Children(func() {
				ui.Box(c).FillWidth().Padding(0, 0, 0, treeBaseStart).Children(func() {
					s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
				})
			})
		}
		shown += s.renderTreeChildren(c, p, fs, root, tree, tree.Root, projName, 0, nil, allMode, filterTerms)
		if shown == 0 && len(filterTerms) == 0 && !creatingHere {
			emptyMsg := i18n.T("暂无 .md / .txt 文档", "No .md / .txt files")
			if allMode {
				emptyMsg = i18n.T("空文件夹", "Empty folder")
			}
			ui.Text(c, emptyMsg).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted.Alpha(0.72)).Padding(2, 10, 6, 26)
		}
	})
	return shown
}

func (s *State) renderProjectHeader(
	c *ui.Context, p Props, fs float32,
	root string, roots []string, projName string, projCol ui.Color,
	collapsed bool, countLabel string, multiRoot bool,
) {
	t := c.Theme()
	rk := normRootKey(root)
	row := ui.Row(c.Key("proj-hdr-"+rk)).FillWidth().Margin(1, 0).Padding(4, 8, 4, 6).Gap(6).
		Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip(root)
	overProjDF, isOverProjDF := ui.DragOver[DraggedFile](row)
	validProjMove := p.OnMovePath != nil && isOverProjDF && canDropPathInto(overProjDF.Path, root)
	if validProjMove {
		row.Background(t.Accent.Alpha(0.14)).Border(1, t.Accent.Alpha(0.65))
	} else if row.Hovered() {
		row.Background(t.Border.Alpha(0.28))
	}
	if p.OnMovePath != nil {
		if df, ok := ui.Drop[DraggedFile](row); ok && canDropPathInto(df.Path, root) {
			p.OnMovePath(df.Path, root)
			c.AnimationFrame()
		}
	}
	row.Children(func() {
		if collapsed {
			ui.Icon(c, icons.ChevronRight).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
		} else {
			ui.Icon(c, icons.ChevronDown).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
		}
		ui.Box(c).Size(8, 8).Radius(2.5).Background(projCol).Shrink(0)
		ui.Text(c, projName).FontSize(fonts.UITypeScale(fs).Body).Bold().TextColor(t.Text).SingleLine().Grow(1)
		if countLabel != "" {
			ui.Text(c, countLabel).FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").TextColor(t.TextMuted).Shrink(0)
		}
	})
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("在此项目新建 Markdown 文件…", "New Markdown File in Project…")).Chosen() {
			s.CollapsedProjects[rk] = false
			if p.OnCollapsedProjectsChange != nil {
				p.OnCollapsedProjectsChange(s.CollapsedProjectPaths(roots))
			}
			s.BeginNewFile(root)
		}
		if m.Item(i18n.T("在此项目新建文件夹…", "New Folder in Project…")).Chosen() {
			s.CollapsedProjects[rk] = false
			if p.OnCollapsedProjectsChange != nil {
				p.OnCollapsedProjectsChange(s.CollapsedProjectPaths(roots))
			}
			s.BeginNewFolder(root)
		}
		m.Separator()
		if p.OnRevealPath != nil {
			if m.Item(i18n.T("在资源管理器中打开", "Reveal in File Manager")).Chosen() {
				p.OnRevealPath(root)
			}
		}
		if p.OnRefreshDir != nil {
			if m.Item(i18n.T("刷新目录", "Refresh Folder")).Chosen() {
				p.OnRefreshDir()
			}
		}
		if p.OnRemoveProjectFolder != nil && multiRoot {
			m.Separator()
			if m.Item(i18n.T("从工作区移除此项目", "Remove Project from Workspace")).Chosen() {
				p.OnRemoveProjectFolder(root)
				c.AnimationFrame()
			}
		}
	})
	if row.Clicked() {
		s.CollapsedProjects[rk] = !collapsed
		if p.OnCollapsedProjectsChange != nil {
			p.OnCollapsedProjectsChange(s.CollapsedProjectPaths(roots))
		}
		c.AnimationFrame()
	}
}

func (s *State) renderReadmeRow(
	c *ui.Context, p Props, fs float32,
	d workspace.DocMeta,
) {
	t := c.Theme()
	isActive := sameFilePath(d.Path, p.ActivePath)
	readmeGreen := ui.RGB(16, 185, 129)
	if t.Dark {
		readmeGreen = ui.RGB(52, 211, 153)
	}

	row := ui.Row(c.Key("rm-row-"+d.Path)).FillWidth().MinHeight(30).Margin(1, 0).Padding(5, 8, 5, 22).
		Gap(8).Radius(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip(d.Path).Transition(uianim.ColorFade())
	row.Drag(DraggedFile{Path: d.Path})
	if row.Dragging() {
		s.DraggingPath = d.Path
	}

	hoverBg := t.Border.Alpha(0.30)
	if t.Dark {
		hoverBg = ui.RGBA(255, 255, 255, 0.06)
	}
	if isActive {
		row.Background(t.Accent.Alpha(0.11))
	} else if row.Hovered() {
		row.Background(hoverBg)
	}

	dirLabel := d.RelDir
	if dirLabel == "" {
		dirLabel = i18n.T("（根目录）", "(root)")
	}
	titleHint := d.Title

	row.Children(func() {
		icCol := readmeGreen
		if isActive {
			icCol = t.Accent
		}
		ui.Icon(c, icons.BookOpen).FontSize(14.5).TextColor(icCol).Shrink(0)

		ui.Row(c).Grow(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
			dirTxt := ui.Text(c, dirLabel).FontSize(fs).SingleLine().Ellipsis("…")
			if isActive {
				dirTxt.Bold().TextColor(t.Text)
			} else if d.RelDir == "" {
				dirTxt.Bold().TextColor(t.Text)
			} else {
				dirTxt.TextColor(t.Text.Alpha(0.92))
			}
			if titleHint != "" {
				ui.Text(c, titleHint).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted.Alpha(0.8)).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			} else {
				ui.Box(c).Grow(1)
			}
		})
	})

	s.attachDocContextMenu(c, row, p, d.Path, false)

	if row.Clicked() && p.OnOpenFile != nil {
		p.OnOpenFile(d.Path)
		c.AnimationFrame()
	}
}

func treeAxisX(r ui.Rect, depth int) float32 {
	return float32(math.Floor(float64(r.X+treeBaseStart+treeIconSlotW*0.5+float32(depth)*treeIndentStep))) + 0.5
}

func paintTreeGuides(painter *ui.Painter, r ui.Rect, depth int, trunks []bool, hasNext, isDir, hasExpandedBridge bool, col ui.Color) {
	midY := float32(math.Floor(float64(r.Y+r.H*0.5))) + 0.5
	for d, keep := range trunks {
		if keep {
			x := treeAxisX(r, d)
			painter.Line(x, r.Y, x, r.Y+r.H, 1, col)
		}
	}
	if depth >= 1 {
		px := treeAxisX(r, depth-1)
		endX := r.X + treeBaseStart + float32(depth)*treeIndentStep - 2
		var elbow ui.Path
		elbow.MoveTo(px, r.Y).LineTo(px, midY-treeCurveR).QuadTo(px, midY, px+treeCurveR, midY).LineTo(endX, midY)
		painter.StrokePath(&elbow, 1, col)
		if hasNext {
			painter.Line(px, midY-treeCurveR, px, r.Y+r.H, 1, col)
		}
	}
	if isDir && hasExpandedBridge {
		cx := treeAxisX(r, depth)
		painter.Line(cx, midY+9, cx, r.Y+r.H, 1, col)
	}
}

func (s *State) hasVisibleTreeChildren(tree *workspace.TreeIndex, dir, projName string, filterTerms []string, creatingHere bool) bool {
	if creatingHere {
		return true
	}
	if !tree.IsDirLoaded(dir) {
		return false
	}
	for _, chPath := range tree.Children[dir] {
		e, ok := tree.Entries[chPath]
		if !ok {
			continue
		}
		if len(filterTerms) == 0 {
			return true
		}
		if e.IsDir {
			if matchFilterTerms(filterTerms, projName, e.Name) || s.treeHasFilterMatch(tree, chPath, projName, filterTerms, 1) {
				return true
			}
		} else if matchFilterTerms(filterTerms, projName, chPath, e.Name) {
			return true
		}
	}
	return false
}

func (s *State) treeHasFilterMatch(tree *workspace.TreeIndex, dir, projName string, terms []string, depth int) bool {
	if depth > 12 {
		return false
	}
	for _, childPath := range tree.Children[dir] {
		e, ok := tree.Entries[childPath]
		if !ok {
			continue
		}
		if e.IsDir {
			if matchFilterTerms(terms, projName, e.Name) {
				return true
			}
			if s.treeHasFilterMatch(tree, childPath, projName, terms, depth+1) {
				return true
			}
		} else if matchFilterTerms(terms, projName, childPath, e.Name) {
			return true
		}
	}
	return false
}

func (s *State) renderTreeChildren(
	c *ui.Context, p Props, fs float32,
	root string, tree *workspace.TreeIndex, dir, projName string,
	depth int, trunks []bool, allMode bool, filterTerms []string,
) int {
	if depth > 14 {
		return 0
	}
	children := tree.Children[dir]
	if len(children) == 0 {
		return 0
	}

	ordered := make([]workspace.Entry, 0, len(children))
	for _, chPath := range children {
		if e, ok := tree.Entries[chPath]; ok {
			ordered = append(ordered, e)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].IsDir != ordered[j].IsDir {
			return ordered[i].IsDir
		}
		if !ordered[i].IsDir {
			ri, rj := workspace.IsReadmeFile(ordered[i].Name), workspace.IsReadmeFile(ordered[j].Name)
			if ri != rj {
				return ri
			}
		}
		return strings.ToLower(ordered[i].Name) < strings.ToLower(ordered[j].Name)
	})

	var visible []workspace.Entry
	for _, entry := range ordered {
		if len(filterTerms) > 0 {
			if entry.IsDir {
				if !matchFilterTerms(filterTerms, projName, entry.Name) &&
					!s.treeHasFilterMatch(tree, entry.Path, projName, filterTerms, depth+1) {
					continue
				}
			} else if !matchFilterTerms(filterTerms, projName, entry.Path, entry.Name) {
				continue
			}
		}
		visible = append(visible, entry)
	}

	t := c.Theme()
	guideCol := t.TextMuted.Alpha(0.24)
	hoverBg := ui.RGBA(0, 0, 0, 0.045)
	activeBg := ui.RGBA(0, 0, 0, 0.075)
	if t.Dark {
		guideCol = t.TextMuted.Alpha(0.24)
		hoverBg = ui.RGBA(255, 255, 255, 0.06)
		activeBg = ui.RGBA(255, 255, 255, 0.10)
	}
	creatingInTree := s.InlineMode == InlineNewFile || s.InlineMode == InlineNewFolder
	shown := 0

	for idx, entry := range visible {
		path := entry.Path
		hasNext := idx < len(visible)-1
		startPad := treeBaseStart + float32(depth)*treeIndentStep
		rowTrunks := trunks

		if s.InlineMode == InlineRename && sameFilePath(path, s.InlineTargetDir) {
			wrap := ui.Box(c.Key("ft-wrap-"+path)).FillWidth().Padding(1, 0)
			isDir := entry.IsDir
			wrap.DrawOver(func(painter *ui.Painter, r ui.Rect) {
				paintTreeGuides(painter, r, depth, rowTrunks, hasNext, isDir, false, guideCol)
			})
			wrap.Children(func() {
				ui.Box(c).FillWidth().Padding(0, 0, 0, startPad).Children(func() {
					s.renderInlineTreeRow(c, p, fs, isDir, entry.Name)
				})
			})
			shown++
			continue
		}

		if entry.IsDir {
			isOpen := len(filterTerms) > 0 || s.TreeOutline.Open.Has(path)
			creatingHere := creatingInTree && sameFilePath(s.InlineTargetDir, path)
			hasBridge := isOpen && s.hasVisibleTreeChildren(tree, path, projName, filterTerms, creatingHere)
			dirMoreID := "dir-more:" + path
			dirNewID := "dir-new:" + path
			dirMenuOpen := s.openMenuID == dirMoreID || s.openMenuID == dirNewID
			wrap := ui.Box(c.Key("ft-wrap-"+path)).FillWidth().Padding(1, 0)
			wrap.DrawOver(func(painter *ui.Painter, r ui.Rect) {
				paintTreeGuides(painter, r, depth, rowTrunks, hasNext, true, hasBridge, guideCol)
			})

			var rowClicked, actionClicked bool
			wrap.Children(func() {
				row := ui.Row(c.Key("ft-dir-"+path)).FillWidth().MinHeight(30).Padding(2, 6, 2, startPad).
					Gap(7).Radius(9).AlignItems(ui.Center).Cursor(ui.CursorPointer).Transition(uianim.ColorFade())
				row.Drag(DraggedFile{Path: path, IsDir: true})
				overDF, isOverDF := ui.DragOver[DraggedFile](row)
				validMoveOver := p.OnMovePath != nil && isOverDF && canDropPathInto(overDF.Path, path)
				if p.OnImportPaths != nil {
					if dropped := row.DroppedFiles(); len(dropped) > 0 {
						p.OnImportPaths(dropped, path)
						c.AnimationFrame()
					}
				}
				if p.OnMovePath != nil {
					if df, ok := ui.Drop[DraggedFile](row); ok && canDropPathInto(df.Path, path) {
						s.TreeOutline.Open.Add(path)
						p.OnMovePath(df.Path, path)
						c.AnimationFrame()
					}
				}
				osDragOver := p.OnImportPaths != nil && row.FileDragOver()
				hovered := row.Hovered()
				showDirActions := hovered || dirMenuOpen
				if osDragOver || validMoveOver {
					row.Background(t.Accent.Alpha(0.16)).Border(1.2, t.Accent.Alpha(0.75))
				} else if showDirActions {
					row.Background(hoverBg)
				}
				row.Children(func() {
					ui.Box(c).Size(treeIconSlotW, treeIconSlotW).Center().Shrink(0).Children(func() {
						if showDirActions {
							if isOpen {
								ui.Icon(c, icons.ChevronDown).FontSize(13.5).TextColor(t.Text)
							} else {
								ui.Icon(c, icons.ChevronRight).FontSize(13.5).TextColor(t.Text)
							}
							return
						}
						vis := themes.ResolveFileIcon(entry.Name, true, t.TextMuted, isOpen)
						if vis.Image != nil {
							ui.Image(c, vis.Image).Size(15, 15).Fit(ui.Contain)
						} else {
							dirIc := icons.QuietFolder
							if isOpen {
								dirIc = icons.QuietFolderOpen
							}
							ui.Icon(c, dirIc).FontSize(15).TextColor(t.Text.Alpha(0.72))
						}
					})
					ui.Text(c, entry.Name).FontSize(fonts.UITypeScale(fs).Body).TextColor(t.Text.Alpha(0.90)).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					if showDirActions {
						moreBtn := quietHoverIconBtn(c, "dir-more-"+path, i18n.T("更多操作", "More Actions"), icons.MoreHorizontal, 26, 14.5, s.openMenuID == dirMoreID)
						if moreBtn.Clicked() {
							actionClicked = true
							s.toggleMenu(dirMoreID)
							c.AnimationFrame()
						}
						if s.openMenuID == dirMoreID {
							s.menuRenderedThisFrame = true
							palette.RenderDropdown(c, moreBtn, palette.DropdownOptions{
								Key:         "dd-dir-more-" + path,
								Width:       224,
								GlassEffect: p.GlassMode,
								Sections:    s.buildFolderMoreSections(p, path),
								OnDismiss:   s.clearMenu,
							})
						}

						newBtn := quietHoverIconBtn(c, "dir-new-"+path, i18n.T("新建", "New"), icons.Plus, 26, 14.5, s.openMenuID == dirNewID)
						if newBtn.Clicked() {
							actionClicked = true
							s.toggleMenu(dirNewID)
							c.AnimationFrame()
						}
						if s.openMenuID == dirNewID {
							s.menuRenderedThisFrame = true
							palette.RenderDropdown(c, newBtn, palette.DropdownOptions{
								Key:         "dd-dir-new-" + path,
								Width:       220,
								GlassEffect: p.GlassMode,
								Sections:    s.buildNewImportSections(p, path),
								OnDismiss:   s.clearMenu,
							})
						}
					}
				})
				s.attachFolderContextMenu(c, row, p, path)
				rowClicked = row.Clicked()
			})
			if !actionClicked && rowClicked {
				if s.TreeOutline.Open.Has(path) {
					s.TreeOutline.Open.Remove(path)
				} else {
					s.TreeOutline.Open.Add(path)
				}
				s.TreeOutline.Generation++
				c.AnimationFrame()
			}
			shown++

			if isOpen {
				if !tree.IsDirLoaded(path) {
					loadKey := normRootKey(path)
					if allMode {
						loadKey = "all:" + loadKey
					}
					if !s.isDirLoading(path) && !s.LoadingDirs[loadKey] {
						s.markDirLoading(path)
						s.LoadingDirs[loadKey] = true
						if p.OnLoadProjectDir != nil {
							p.OnLoadProjectDir(root, path, allMode)
						} else if p.OnLoadDir != nil && !allMode {
							p.OnLoadDir(path)
						}
					}
				}
				var childTrunks []bool
				if depth >= 1 {
					childTrunks = make([]bool, len(trunks)+1)
					copy(childTrunks, trunks)
					childTrunks[len(trunks)] = hasNext
				}
				dirBody := ui.Column(c.Key("ft-dir-body-" + path)).FillWidth().Gap(0).Radius(4).Clip().Transition(uianim.Collapse())
				if p.OnMovePath != nil {
					overBodyDF, isOverBodyDF := ui.DragOver[DraggedFile](dirBody)
					if isOverBodyDF && canDropPathInto(overBodyDF.Path, path) {
						dirBody.BorderWidth(0, 0, 0, 2).BorderColor(t.Accent.Alpha(0.75)).Background(t.Accent.Alpha(0.05))
					}
					if df, ok := ui.Drop[DraggedFile](dirBody); ok && canDropPathInto(df.Path, path) {
						s.TreeOutline.Open.Add(path)
						p.OnMovePath(df.Path, path)
						c.AnimationFrame()
					}
				}
				dirBody.Children(func() {
					if creatingHere {
						childHasNext := tree.IsDirLoaded(path) && len(tree.Children[path]) > 0
						inWrap := ui.Box(c.Key("ft-in-wrap-"+path)).FillWidth().Padding(1, 0)
						inWrap.DrawOver(func(painter *ui.Painter, r ui.Rect) {
							paintTreeGuides(painter, r, depth+1, childTrunks, childHasNext, s.InlineMode == InlineNewFolder, false, guideCol)
						})
						inWrap.Children(func() {
							ui.Box(c).FillWidth().Padding(0, 0, 0, treeBaseStart+float32(depth+1)*treeIndentStep).Children(func() {
								s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
							})
						})
					}
					if tree.IsDirLoaded(path) {
						shown += s.renderTreeChildren(c, p, fs, root, tree, path, projName, depth+1, childTrunks, allMode, filterTerms)
					}
				})
			}
			continue
		}

		supported := workspace.IsSupportedDoc(entry.Name)
		isActive := sameFilePath(path, p.ActivePath)
		fileMoreID := "file-more:" + path
		fileMenuOpen := s.openMenuID == fileMoreID

		wrap := ui.Box(c.Key("ft-wrap-"+path)).FillWidth().Padding(1, 0)
		wrap.DrawOver(func(painter *ui.Painter, r ui.Rect) {
			paintTreeGuides(painter, r, depth, rowTrunks, hasNext, false, false, guideCol)
		})

		var rowClicked, actionClicked bool
		wrap.Children(func() {
			row := ui.Row(c.Key("ft-"+path)).FillWidth().MinHeight(30).Padding(2, 6, 2, startPad).
				Gap(7).Radius(9).AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip(path).Transition(uianim.ColorFade())
			row.Drag(DraggedFile{Path: path})
			if supported && row.Dragging() {
				s.DraggingPath = path
			}
			hovered := row.Hovered()
			showFileActions := hovered || fileMenuOpen
			if isActive {
				row.Background(activeBg)
			} else if showFileActions {
				row.Background(hoverBg)
			}

			row.Children(func() {
				ui.Box(c).Size(treeIconSlotW, treeIconSlotW).Center().Shrink(0).Children(func() {
					vis := themes.ResolveFileIcon(entry.Name, false, t.TextMuted, false)
					if vis.Image != nil {
						ui.Image(c, vis.Image).Size(15, 15).Fit(ui.Contain)
						return
					}
					ic := icons.QuietDoc
					switch strings.ToLower(filepath.Ext(entry.Name)) {
					case ".md", ".markdown", ".mdown", ".mkd":
						ic = icons.QuietMarkdown
					case ".pdf":
						ic = icons.QuietPDF
					}
					col := t.Text.Alpha(0.72)
					if !supported {
						col = t.TextMuted.Alpha(0.45)
					} else if isActive || hovered {
						col = t.Text
					}
					ui.Icon(c, ic).FontSize(15).TextColor(col)
				})

				txt := ui.Text(c, entry.Name).FontSize(fonts.UITypeScale(fs).Body).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if isActive {
					txt.TextColor(t.Text)
				} else if !supported {
					txt.TextColor(t.TextMuted.Alpha(0.55))
				} else {
					txt.TextColor(t.Text.Alpha(0.88))
				}

				if showFileActions {
					moreBtn := quietHoverIconBtn(c, "file-more-"+path, i18n.T("更多操作", "More Actions"), icons.MoreHorizontal, 26, 14.5, fileMenuOpen)
					if moreBtn.Clicked() {
						actionClicked = true
						s.toggleMenu(fileMoreID)
						c.AnimationFrame()
					}
					if s.openMenuID == fileMoreID {
						s.menuRenderedThisFrame = true
						palette.RenderDropdown(c, moreBtn, palette.DropdownOptions{
							Key:         "dd-file-more-" + path,
							Width:       230,
							GlassEffect: p.GlassMode,
							Sections:    s.buildFileMoreSections(p, path, !supported),
							OnDismiss:   s.clearMenu,
						})
					}
				}
			})

			s.attachDocContextMenu(c, row, p, path, !supported)
			rowClicked = row.Clicked()
		})

		if !actionClicked && rowClicked {
			if supported && p.OnOpenFile != nil {
				p.OnOpenFile(path)
				c.AnimationFrame()
			} else if !supported && p.OnOpenDefault != nil {
				p.OnOpenDefault(path)
			}
		}
		shown++
	}
	return shown
}

func (s *State) attachDocContextMenu(c *ui.Context, row ui.Element, p Props, path string, nonDoc bool) {
	row.ContextMenu(func(m *ui.Menu) {
		if !nonDoc {
			if m.Item(i18n.T("在 mdMygo 中打开", "Open in mdMygo")).Chosen() && p.OnOpenFile != nil {
				p.OnOpenFile(path)
				c.AnimationFrame()
			}
			if p.OnOpenInNewTab != nil {
				if m.Item(i18n.T("在新标签页中打开", "Open in New Tab")).Chosen() {
					p.OnOpenInNewTab(path)
					c.AnimationFrame()
				}
			}
			if p.OnOpenSplitHorizontal != nil {
				if m.Item(i18n.T("在左右分屏中打开", "Open in Split Right")).Chosen() {
					p.OnOpenSplitHorizontal(path)
					c.AnimationFrame()
				}
			}
			if p.OnOpenSplitVertical != nil {
				if m.Item(i18n.T("在上下分屏中打开", "Open in Split Down")).Chosen() {
					p.OnOpenSplitVertical(path)
					c.AnimationFrame()
				}
			}
			m.Separator()
		}
		if m.Item(i18n.T("在同级目录新建文件…", "New File in Same Folder…")).Chosen() {
			s.BeginNewFile(filepath.Dir(path))
		}
		if m.Item(i18n.T("在同级目录新建文件夹…", "New Folder in Same Folder…")).Chosen() {
			s.BeginNewFolder(filepath.Dir(path))
		}
		if m.Item(i18n.T("重命名…", "Rename…")).Chosen() {
			s.BeginRename(path)
		}
		if p.OnDeletePath != nil {
			if m.Item(i18n.T("删除文件", "Delete File")).Chosen() {
				p.OnDeletePath(path)
				c.AnimationFrame()
			}
		}
		m.Separator()
		if p.OnCopyPath != nil {
			if m.Item(i18n.T("复制路径", "Copy Path")).Chosen() {
				p.OnCopyPath(path)
			}
		}
		if m.Item(i18n.T("用系统默认程序打开", "Open with Default App")).Chosen() && p.OnOpenDefault != nil {
			p.OnOpenDefault(path)
		}
		if m.Item(i18n.T("在资源管理器中显示", "Reveal in File Manager")).Chosen() && p.OnRevealPath != nil {
			p.OnRevealPath(path)
		}
	})
}

func (s *State) attachFolderContextMenu(c *ui.Context, row ui.Element, p Props, path string) {
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("在此文件夹新建文件…", "New File Here…")).Chosen() {
			s.BeginNewFile(path)
		}
		if m.Item(i18n.T("在此文件夹新建子文件夹…", "New Subfolder Here…")).Chosen() {
			s.BeginNewFolder(path)
		}
		if p.OnImportFiles != nil {
			if m.Item(i18n.T("导入文件到此文件夹…", "Import Files Here…")).Chosen() {
				p.OnImportFiles(path)
			}
		}
		m.Separator()
		if m.Item(i18n.T("重命名文件夹…", "Rename Folder…")).Chosen() {
			s.BeginRename(path)
		}
		if p.OnDeletePath != nil {
			if m.Item(i18n.T("删除文件夹", "Delete Folder")).Chosen() {
				p.OnDeletePath(path)
				c.AnimationFrame()
			}
		}
		m.Separator()
		if p.OnRevealPath != nil {
			if m.Item(i18n.T("在资源管理器中打开文件夹", "Reveal Folder in File Manager")).Chosen() {
				p.OnRevealPath(path)
			}
		}
		if p.OnRefreshDir != nil {
			if m.Item(i18n.T("刷新目录", "Refresh Folder")).Chosen() {
				p.OnRefreshDir()
			}
		}
	})
}

func matchFilterTerms(terms []string, fields ...string) bool {
	if len(terms) == 0 {
		return true
	}
	hay := strings.ToLower(strings.Join(fields, " "))
	for _, term := range terms {
		if !strings.Contains(hay, term) {
			return false
		}
	}
	return true
}

func canDropPathInto(srcPath, targetDir string) bool {
	srcPath = strings.TrimSpace(srcPath)
	targetDir = strings.TrimSpace(targetDir)
	if srcPath == "" || targetDir == "" {
		return false
	}
	cleanSrc := filepath.Clean(srcPath)
	cleanTarget := filepath.Clean(targetDir)
	if sameFilePath(cleanSrc, cleanTarget) || sameFilePath(filepath.Dir(cleanSrc), cleanTarget) {
		return false
	}
	if pathWithinRoot(cleanSrc, cleanTarget) {
		return false
	}
	return true
}
