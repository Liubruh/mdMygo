package sidebar

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo/ui"
)

// DraggedShelfItem 表示在阅读架内拖拽排序或跨分组移动时的载荷。
type DraggedShelfItem struct {
	Path string
}

func (DraggedShelfItem) shelfDragMarker() {}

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
	if len(cleaned) == 0 {
		s.PendingRoot = ""
		s.Tree = nil
		s.LoadingRoot = ""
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
	if err != nil {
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
		if len(roots) == 0 || sameFilePath(roots[0], idx.Root) || sameFilePath(s.PendingRoot, idx.Root) {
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
	s.LoadingRoots = make(map[string]bool)
	s.FailedRoots = make(map[string]string)
	s.LoadingReadmes = make(map[string]bool)
	s.LoadingDirs = make(map[string]bool)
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

	shelfMap := make(map[string]config.ReadingShelfItem, len(p.ReadingShelf))
	for _, it := range p.ReadingShelf {
		shelfMap[normRootKey(it.Path)] = it
	}

	ui.Column(c).Fill().Children(func() {
		if s.LastError != "" {
			ui.Text(c, i18n.T("读取失败：", "Read failed: ")+s.LastError).FontSize(fs - 1).TextColor(t.Danger).Padding(4, 12)
		}

		// 若既无工作区项目又无阅读架条目，展示空态引导
		if len(roots) == 0 && len(p.ReadingShelf) == 0 {
			s.renderEmptyFilesState(c, p, fs)
			return
		}

		// 统一滚动区域：阅读架（置顶） + 多项目统一目录树（左右对称 10px 内边距）
		ui.Scroll(c.Key("files-main-scroll")).Grow(1).FillWidth().Padding(6, 10, 14, 10).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				// 1. 阅读架区块（支持折叠、在读/参考双分组、拖拽排序与从文件树拖入）
				s.renderReadingShelfSection(c, p, fs, roots)

				// 2. 文档库 / 项目区块标题
				singleLib := len(roots) == 1
				ui.Row(c.Key("sb-projects-hdr")).FillWidth().Padding(8, 2, 4, 2).Gap(5).AlignItems(ui.Center).Children(func() {
					if singleLib {
						libRoot := roots[0]
						projHdr := ui.Row(c.Key("sb-lib-hdr")).FillWidth().Gap(5).Radius(6).AlignItems(ui.Center)
						overHdrDF, isOverHdrDF := ui.DragOver[DraggedFile](projHdr)
						validHdrMove := p.OnMovePath != nil && isOverHdrDF && canDropPathInto(overHdrDF.Path, libRoot)
						if validHdrMove {
							projHdr.Background(t.Accent.Alpha(0.14)).Border(1, t.Accent.Alpha(0.65))
						}
						if p.OnMovePath != nil {
							if df, ok := ui.Drop[DraggedFile](projHdr); ok && canDropPathInto(df.Path, libRoot) {
								p.OnMovePath(df.Path, libRoot)
								c.AnimationFrame()
							}
						}
						projHdr.Children(func() {
							ui.Icon(c, icons.BenchoLibrary).FontSize(fs - 0.8).TextColor(t.TextMuted)
							ui.Text(c, i18n.T("文档库", "LIBRARY")).FontSize(fs - 1.8).Bold().TextColor(t.TextMuted).Grow(1)
							if validHdrMove {
								ui.Text(c, i18n.T("移至根目录", "Move to Root")).FontSize(fs - 2).Bold().TextColor(t.Accent).Shrink(0)
							}
							nfTip := i18n.T("新建文件夹", "New Folder")
							nfBtn := ui.Button(c.Key("sb-lib-new-folder"), "").Label(nfTip).Tooltip(nfTip).
								Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
								Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
								ui.Icon(c, icons.FolderPlus).FontSize(fs - 0.8)
							})
							if nfBtn.Hovered() {
								nfBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
							}
							if nfBtn.Clicked() {
								s.BeginNewFolder(libRoot)
							}
							if p.OnImportFiles != nil {
								impTip := i18n.T("导入文件到文档库", "Import Files to Library")
								impBtn := ui.Button(c.Key("sb-lib-import"), "").Label(impTip).Tooltip(impTip).
									Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
									Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
									ui.Icon(c, icons.BenchoImport).FontSize(fs - 0.8)
								})
								if impBtn.Hovered() {
									impBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
								}
								if impBtn.Clicked() {
									p.OnImportFiles(libRoot)
								}
							}
							if p.OnRefreshDir != nil {
								refTip := i18n.T("刷新文档库", "Refresh Library")
								refBtn := ui.Button(c.Key("ft-refresh-dir"), "").Label(refTip).Tooltip(refTip).
									Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
									Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
									ui.Icon(c, icons.BenchoRefresh).FontSize(fs - 0.8)
								})
								if refBtn.Hovered() {
									refBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
								}
								if refBtn.Clicked() {
									p.OnRefreshDir()
								}
							}
							colTip := i18n.T("折叠全部文件夹", "Collapse All Folders")
							colBtn := ui.Button(c.Key("sb-lib-collapse-all"), "").Label(colTip).Tooltip(colTip).
								Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
								Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
								ui.Icon(c, icons.CollapseAll).FontSize(fs - 0.5)
							})
							if colBtn.Hovered() {
								colBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
							}
							if colBtn.Clicked() {
								s.TreeOutline.Open.Clear()
								s.TreeOutline.Open.Add(libRoot)
								s.TreeOutline.Generation++
								c.AnimationFrame()
							}
						})
						return
					}

					ui.Icon(c, icons.BenchoFolder).FontSize(fs - 0.8).TextColor(t.TextMuted)
					ui.Text(c, i18n.T("项目", "PROJECTS")).FontSize(fs - 1.8).Bold().TextColor(t.TextMuted).Grow(1)
					if len(roots) > 0 {
						ui.Text(c, fmt.Sprintf("%d", len(roots))).FontSize(fs - 2).TextColor(t.TextMuted).
							Padding(0.5, 5.5).Radius(8).Background(t.Border.Alpha(0.35))
						if p.OnRefreshDir != nil {
							refTip := i18n.T("刷新全部项目", "Refresh All Projects")
							refBtn := ui.Button(c.Key("ft-refresh-dir"), "").Label(refTip).Tooltip(refTip).
								Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
								Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
								ui.Icon(c, icons.BenchoRefresh).FontSize(fs - 0.8)
							})
							if refBtn.Hovered() {
								refBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
							}
							if refBtn.Clicked() {
								p.OnRefreshDir()
							}
						}
						allCollapsed := s.AllProjectsCollapsed(roots)
						togIcon := icons.CollapseAll
						togLabel := i18n.T("全部折叠项目", "Collapse All Projects")
						if allCollapsed {
							togIcon = icons.ExpandAll
							togLabel = i18n.T("全部展开项目", "Expand All Projects")
						}
						togBtn := ui.Button(c.Key("sb-proj-toggle-all"), "").Label(togLabel).Tooltip(togLabel).
							Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
							ui.Icon(c, togIcon).FontSize(fs - 0.5)
						})
						if togBtn.Hovered() {
							togBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
						}
						if togBtn.Clicked() {
							s.ToggleAllProjectsCollapsed(roots)
							if p.OnCollapsedProjectsChange != nil {
								p.OnCollapsedProjectsChange(s.CollapsedProjectPaths(roots))
							}
							c.AnimationFrame()
						}
					}
					if p.OnAddProjectFolder != nil {
						addBtn := ui.Button(c.Key("sb-proj-add-inline"), "").Label(i18n.T("添加项目文件夹", "Add Project Folder")).Tooltip(i18n.T("添加项目文件夹", "Add Project Folder")).
							Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
							ui.Icon(c, icons.BenchoPlus).FontSize(fs - 0.5)
						})
						if addBtn.Hovered() {
							addBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
						}
						if addBtn.Clicked() {
							p.OnAddProjectFolder()
						}
					}
				})

				if len(roots) == 0 {
					ui.Column(c).FillWidth().Padding(8, 12).Gap(6).Children(func() {
						ui.Text(c, i18n.T("尚未配置文档库", "No library configured")).FontSize(fs - 0.8).TextColor(t.TextMuted)
						if p.OnInitDefaultLibrary != nil {
							if ui.PrimaryButton(c.Key("ft-init-default-lib"), i18n.T("初始化默认文档库", "Initialize Default Library")).FontSize(fs - 1).Padding(5, 10).Radius(7).Clicked() {
								p.OnInitDefaultLibrary()
							}
						} else if ui.PrimaryButton(c.Key("ft-add-first-proj"), i18n.T("打开文件夹作为文档库…", "Open Folder as Library…")).FontSize(fs - 1).Padding(5, 10).Radius(7).Clicked() && p.OnOpenFolder != nil {
							p.OnOpenFolder()
						}
					})
					return
				}

				if singleLib {
					libRoot := roots[0]
					s.renderSingleLibraryTree(c, p, fs, libRoot, shelfMap)
					return
				}

				// 3. 多项目兼容模式逐项目渲染
				ui.Column(c).FillWidth().Padding(0, 0).Children(func() {
					for idx, root := range roots {
						s.renderProjectBlock(c, p, fs, idx, root, roots, config.FileViewDocs, nil, shelfMap, true)
					}
				})
			})
		})
	})
}

func (s *State) renderSingleLibraryTree(c *ui.Context, p Props, fs float32, root string, shelfMap map[string]config.ReadingShelfItem) {
	t := c.Theme()
	tree := s.projectTreeFor(root, false)
	creatingHere := (s.InlineMode == InlineNewFile || s.InlineMode == InlineNewFolder) &&
		pathWithinRoot(root, s.InlineTargetDir)

	treeBox := ui.Column(c.Key("sb-lib-dropzone")).FillWidth().MinHeight(120).Radius(7).Padding(2, 0)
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
				ui.Icon(c, icons.BenchoFolderOpen).FontSize(fs - 0.5).TextColor(t.Accent)
				ui.Text(c, i18n.T("松手移到文档库根目录", "Drop to move to Library root")).FontSize(fs - 1.5).Bold().TextColor(t.Accent)
			})
		} else if p.OnImportPaths != nil && treeBox.FileDragOver() {
			ui.Row(c).FillWidth().Padding(4, 8).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.BenchoImport).FontSize(fs - 0.5).TextColor(t.Accent)
				ui.Text(c, i18n.T("松手复制导入到文档库", "Drop to copy-import into Library")).FontSize(fs - 1.5).Bold().TextColor(t.Accent)
			})
		}
		if tree == nil {
			if creatingHere {
				ui.Box(c).FillWidth().Padding(0, 0, 0, 6).Children(func() {
					s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
				})
			}
			ui.Text(c, i18n.T("正在加载目录…", "Loading folder…")).FontSize(fs - 1.2).TextColor(t.TextMuted).Padding(3, 10, 6, 12)
			return
		}
		if creatingHere && sameFilePath(s.InlineTargetDir, tree.Root) {
			ui.Box(c).FillWidth().Padding(0, 0, 0, 6).Children(func() {
				s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
			})
		}
		shown := s.renderTreeChildren(c, p, fs, root, tree, tree.Root, filepath.Base(root), 0, false, nil, shelfMap)
		if shown == 0 && !creatingHere {
			ui.Column(c.Key("sb-lib-empty")).FillWidth().Margin(4, 2).Padding(12, 10).Gap(8).
				Radius(8).AlignItems(ui.Center).Background(t.Background.Alpha(0.45)).
				Border(1, t.Border.Alpha(0.55)).Children(func() {
				ui.Icon(c, icons.BenchoImport).FontSize(fs + 4).TextColor(t.TextMuted.Alpha(0.75))
				ui.Text(c, i18n.T("拖入文件或文件夹复制导入", "Drop files or folders to copy-import")).
					FontSize(fs - 1.2).TextColor(t.TextMuted)
				if p.OnImportFiles != nil || p.OnImportFolder != nil {
					ui.Row(c).Gap(6).Wrap().Justify(ui.Center).Children(func() {
						if p.OnImportFiles != nil {
							if ui.PrimaryButton(c.Key("sb-lib-empty-imp-files"), i18n.T("导入文件…", "Import Files…")).
								FontSize(fs - 1.4).Padding(4, 9).Radius(6).Clicked() {
								p.OnImportFiles(root)
							}
						}
						if p.OnImportFolder != nil {
							if ui.Button(c.Key("sb-lib-empty-imp-folder"), i18n.T("导入文件夹…", "Import Folder…")).
								FontSize(fs - 1.4).Padding(4, 9).Radius(6).Clicked() {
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
			ui.Text(c, i18n.T("未配置文档库", "No Library Configured")).FontSize(fs - 0.2).Bold().TextColor(t.TextMuted)
			if p.OnInitDefaultLibrary != nil {
				if ui.PrimaryButton(c.Key("ft-empty-init-lib"), i18n.T("初始化默认文档库", "Initialize Default Library")).FontSize(fs - 0.5).Padding(6, 12).Radius(8).Clicked() {
					p.OnInitDefaultLibrary()
				}
				if p.OnOpenFolder != nil {
					if ui.Button(c.Key("ft-empty-open"), i18n.T("打开文件夹作为文档库…", "Open Folder as Library…")).FontSize(fs - 1).Padding(5, 10).Radius(7).Clicked() {
						p.OnOpenFolder()
					}
				}
			} else if ui.PrimaryButton(c.Key("ft-empty-open"), i18n.T("打开文件夹…", "Open Folder…")).FontSize(fs - 0.5).Padding(6, 12).Radius(8).Clicked() && p.OnOpenFolder != nil {
				p.OnOpenFolder()
			}
			if len(p.RecentFolders) > 0 {
				ui.Text(c, i18n.T("最近打开", "Recent")).FontSize(fs - 1.2).Bold().TextColor(t.TextMuted).Padding(8, 0, 0, 0)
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
							ui.Text(c, filepath.Base(dirPath)).FontSize(fs - 0.5).Bold().TextColor(t.Text).SingleLine()
							ui.Text(c, dirPath).FontSize(fs - 2).TextColor(t.TextMuted).SingleLine()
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

func (s *State) renderReadingShelfSection(c *ui.Context, p Props, fs float32, roots []string) {
	t := c.Theme()
	starGold := ui.RGB(229, 169, 60)
	greenBar := ui.RGB(22, 163, 74)

	// 区块头（可折叠）
	hdr := ui.Row(c.Key("sb-shelf-hdr")).FillWidth().Padding(6, 2, 4, 2).Gap(5).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if hdr.Hovered() {
		hdr.Background(t.Border.Alpha(0.22))
	}
	hdr.Children(func() {
		if s.ShelfCollapsed {
			ui.Icon(c, icons.ChevronRight).FontSize(fs - 1.5).TextColor(t.TextMuted)
		} else {
			ui.Icon(c, icons.ChevronDown).FontSize(fs - 1.5).TextColor(t.TextMuted)
		}
		ui.Icon(c, icons.StarFilled).FontSize(fs - 0.5).TextColor(starGold)
		ui.Text(c, i18n.T("阅读架", "READING SHELF")).FontSize(fs - 1.4).Bold().TextColor(t.TextMuted).Grow(1)
		ui.Text(c, fmt.Sprintf("%d", len(p.ReadingShelf))).FontSize(fs - 2).TextColor(t.TextMuted).
			Padding(0.5, 5.5).Radius(8).Background(t.Border.Alpha(0.35))
	})
	if hdr.Clicked() {
		s.ShelfCollapsed = !s.ShelfCollapsed
		if p.OnShelfCollapsedChange != nil {
			p.OnShelfCollapsedChange(s.ShelfCollapsed)
		}
		c.AnimationFrame()
	}

	if s.ShelfCollapsed {
		return
	}

	ui.Column(c.Key("shelf-body")).FillWidth().Clip().Transition(uianim.Collapse()).Children(func() {
		// 空阅读架：支持直接从文件树拖入文件
		if len(p.ReadingShelf) == 0 {
			ui.Box(c).FillWidth().Padding(2, 0, 6, 0).Children(func() {
				dropBox := ui.Row(c.Key("shelf-empty-drop")).FillWidth().Padding(9, 8).Gap(5).Radius(8).
					Border(1, t.Border.Alpha(0.85)).Justify(ui.Center).AlignItems(ui.Center).
					Tooltip(i18n.T("拖入常看的 README，或点文件右侧 ☆ 加入", "Drag a README here, or click ☆ on any file"))
				dfOver, overRaw := ui.DragOver[DraggedFile](dropBox)
				overFile := overRaw && !dfOver.IsDir && dfOver.Path != ""
				if overFile {
					dropBox.Border(1.4, t.Accent).Background(t.Accent.Alpha(0.10))
				}
				dropBox.Children(func() {
					col := t.TextMuted.Alpha(0.82)
					if overFile {
						col = t.Accent
					}
					ui.Icon(c, icons.Star).FontSize(fs - 0.5).TextColor(col)
					ui.Text(c, i18n.T("拖入或点 ☆ 收藏", "Drop or ☆ to pin")).FontSize(fs - 1.5).TextColor(col)
				})
				if df, ok := ui.Drop[DraggedFile](dropBox); ok && !df.IsDir && df.Path != "" && p.OnMoveShelfItem != nil {
					p.OnMoveShelfItem(df.Path, s.shelfTitleFallback(df.Path, ""), config.ShelfGroupReading, "")
					c.AnimationFrame()
				}
			})
			return
		}

		// 双分组：在读 / 参考
		groups := []struct {
			id    config.ShelfGroup
			label string
			icon  *ui.SVG
		}{
			{config.ShelfGroupReading, i18n.T("在读", "Reading"), icons.BenchoNotebookPen},
			{config.ShelfGroupRef, i18n.T("参考", "Reference"), icons.BenchoBookmark},
		}

		renderShelfGroups := func() {
			shelfWrap := ui.Column(c.Key("shelf-wrap")).FillWidth().Padding(0, 0, 6, 0).Gap(2)
			if p.GlassMode {
				shelfWrap.Padding(4, 0, 6, 0).Radius(11).
					Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
			} else {
				shelfWrap.BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.65))
			}
			shelfWrap.Children(func() {
				for _, g := range groups {
					grp := g
					var items []config.ReadingShelfItem
					for _, it := range p.ReadingShelf {
						itGroup := it.Group
						if itGroup != config.ShelfGroupRef {
							itGroup = config.ShelfGroupReading
						}
						if itGroup == grp.id {
							items = append(items, it)
						}
					}

					groupZone := ui.Column(c.Key("shelf-group-"+string(grp.id))).FillWidth().Gap(2).Padding(2, 6, 4, 6)
					overPayload, overGroupRaw := ui.DragOver[shelfDragPayload](groupZone)
					overGroupDrop := validShelfPayload(overPayload, overGroupRaw)
					if overGroupDrop {
						groupZone.Background(t.Accent.Alpha(0.06)).Radius(6)
					}

					groupZone.Children(func() {
						ui.Row(c).FillWidth().Padding(3, 6, 2, 6).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, grp.icon).FontSize(fs - 1.5).TextColor(t.TextMuted)
							ui.Text(c, fmt.Sprintf("%s · %d", grp.label, len(items))).
								FontSize(fs - 2).TextColor(t.TextMuted)
						})

						if len(items) == 0 {
							emptyHint := ui.Box(c.Key("shelf-empty-"+string(grp.id))).FillWidth().
								Margin(2, 0, 2, 0).Padding(5, 8).Radius(6).
								Border(1, t.Border.Alpha(0.55)).Center()
							if overGroupDrop {
								emptyHint.Border(1.2, t.Accent).Background(t.Accent.Alpha(0.10))
							}
							emptyHint.Children(func() {
								ui.Text(c, i18n.Tf("拖到这里放入「%s」", "Drop here to add to %s", grp.label)).FontSize(fs - 2).TextColor(t.TextMuted)
							})
						}

						for _, item := range items {
							it := item
							s.renderShelfCard(c, p, fs, roots, it, grp.id, greenBar)
						}
					})

					// 拖拽落到分组空白处：移到该分组末尾
					if dropped, ok := ui.Drop[shelfDragPayload](groupZone); ok && p.OnMoveShelfItem != nil {
						switch v := dropped.(type) {
						case DraggedFile:
							if v.Path != "" && !v.IsDir {
								p.OnMoveShelfItem(v.Path, s.shelfTitleFallback(v.Path, ""), grp.id, "")
								c.AnimationFrame()
							}
						case DraggedShelfItem:
							if v.Path != "" {
								p.OnMoveShelfItem(v.Path, s.shelfTitleFallback(v.Path, ""), grp.id, "")
								c.AnimationFrame()
							}
						}
					}
				}
			})
		}

		if p.GlassMode {
			ui.Box(c).FillWidth().Padding(2, 0, 6, 0).Children(renderShelfGroups)
		} else {
			renderShelfGroups()
		}
	})
}

func (s *State) renderShelfCard(
	c *ui.Context, p Props, fs float32, roots []string,
	it config.ReadingShelfItem, grp config.ShelfGroup, greenBar ui.Color,
) {
	t := c.Theme()
	isActive := sameFilePath(it.Path, p.ActivePath)
	title := s.shelfTitleFallback(it.Path, it.Title)
	projCol, projName, hasProj := ProjectColorForPath(roots, it.Path)
	subLoc := s.shelfLocationLabel(roots, it.Path, projName, hasProj)

	// 检查文档是否在用户上次阅读之后有磁盘更新（显示蓝色更新圆点）
	updated := false
	if it.LastReadUnix > 0 {
		if diskMod := s.ShelfModTimes[normRootKey(it.Path)]; diskMod > it.LastReadUnix+2 {
			updated = true
		}
	}

	card := ui.Column(c.Key("shelf-item-"+it.Path)).FillWidth().Margin(1, 0).Padding(6, 9, 6, 9).
		Gap(4).Radius(7).Cursor(ui.CursorPointer).Tooltip(title + "\n" + it.Path)
	card.Drag(DraggedShelfItem{Path: it.Path})

	overCardPayload, overCardRaw := ui.DragOver[shelfDragPayload](card)
	overCardDrop := validShelfPayload(overCardPayload, overCardRaw)
	hovered := card.Hovered()

	if overCardDrop {
		card.Background(t.Accent.Alpha(0.14)).BorderWidth(2, 0, 0, 0).BorderColor(t.Accent)
	} else if isActive {
		card.Background(t.Accent.Alpha(0.13)).Border(1, t.Accent.Alpha(0.26))
	} else if hovered {
		card.Background(t.Border.Alpha(0.30)).Border(1, ui.Transparent)
	} else {
		card.Border(1, ui.Transparent)
	}

	var removeClicked bool
	card.Children(func() {
		// Row 1：标题 + 更新蓝点 + 右侧进度百分比（悬停显示移出 ×）
		ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
			titleTxt := ui.Text(c, title).FontSize(fs - 0.3).Bold().SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			if isActive {
				titleTxt.TextColor(t.Accent)
			} else {
				titleTxt.TextColor(t.Text)
			}
			if updated {
				ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent).Shrink(0).Tooltip(i18n.T("上次阅读后文档已更新", "Document updated since last read"))
			}

			if hovered && p.OnToggleShelf != nil {
				rmBtn := ui.Button(c.Key("shelf-rm-"+it.Path), "").Label(i18n.T("移出阅读架", "Remove from Shelf")).Tooltip(i18n.T("移出阅读架", "Remove from Shelf")).
					Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
					ui.Icon(c, icons.Close).FontSize(fs - 1.5)
				})
				if rmBtn.Hovered() {
					rmBtn.Background(t.Border.Alpha(0.5)).TextColor(t.Text)
				}
				if rmBtn.Clicked() {
					removeClicked = true
				}
			} else if it.Progress >= 100 {
				ui.Box(c).Tooltip(i18n.T("已读 100%", "Completed 100%")).Shrink(0).Children(func() {
					ui.Icon(c, icons.Check).FontSize(fs - 0.5).TextColor(greenBar)
				})
			} else {
				pctLabel := fmt.Sprintf("%d%%", it.Progress)
				pctTxt := ui.Text(c, pctLabel).FontSize(fs - 2).Shrink(0)
				if it.Progress > 0 {
					pctTxt.Bold().TextColor(t.Accent)
				} else {
					pctTxt.TextColor(t.TextMuted)
				}
			}
		})

		// Row 2：项目色点 + 目录位置
		ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
			dotCol := t.TextMuted
			if hasProj {
				dotCol = projCol
			}
			ui.Box(c).Size(6.5, 6.5).Radius(2).Background(dotCol).Shrink(0)
			ui.Text(c, subLoc).FontSize(fs - 1.8).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
		})

		// Row 3：全宽极细进度条（无进度呈浅轨，有进度采用主题强调色，已读 100% 呈现翠绿色）
		pctRatio := float32(it.Progress) / 100.0
		if pctRatio < 0 {
			pctRatio = 0
		} else if pctRatio > 1 {
			pctRatio = 1
		}
		fillCol := t.Accent
		if it.Progress >= 100 {
			fillCol = greenBar
		}
		bar := ui.Box(c).FillWidth().Height(3.5).Radius(999).Background(t.Border.Alpha(0.75)).Clip()
		bar.DrawOver(func(painter *ui.Painter, r ui.Rect) {
			if pctRatio > 0 {
				painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * pctRatio, H: r.H}, fillCol, 1.75)
			}
		})
	})

	// 拖放到卡片上方：插入到当前条目之前
	if dropped, ok := ui.Drop[shelfDragPayload](card); ok && p.OnMoveShelfItem != nil {
		switch v := dropped.(type) {
		case DraggedShelfItem:
			if v.Path != "" && !sameFilePath(v.Path, it.Path) {
				p.OnMoveShelfItem(v.Path, s.shelfTitleFallback(v.Path, ""), grp, it.Path)
				c.AnimationFrame()
			}
		case DraggedFile:
			if v.Path != "" && !v.IsDir {
				p.OnMoveShelfItem(v.Path, s.shelfTitleFallback(v.Path, ""), grp, it.Path)
				c.AnimationFrame()
			}
		}
	}

	// 右键菜单
	card.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("打开", "Open")).Chosen() && p.OnOpenFile != nil {
			p.OnOpenFile(it.Path)
			c.AnimationFrame()
		}
		if p.OnOpenSplitHorizontal != nil {
			if m.Item(i18n.T("在右侧分屏打开", "Open in Split Right")).Chosen() {
				p.OnOpenSplitHorizontal(it.Path)
				c.AnimationFrame()
			}
		}
		m.Separator()
		nextGroup := config.ShelfGroupRef
		nextLabel := i18n.T("移到「参考」组", "Move to Reference")
		if grp == config.ShelfGroupRef {
			nextGroup = config.ShelfGroupReading
			nextLabel = i18n.T("移到「在读」组", "Move to Reading")
		}
		if p.OnSetShelfGroup != nil {
			if m.Item(nextLabel).Chosen() {
				p.OnSetShelfGroup(it.Path, nextGroup)
				c.AnimationFrame()
			}
		}
		if p.OnResetShelfProgress != nil && it.Progress > 0 {
			if m.Item(i18n.T("重置阅读进度", "Reset Reading Progress")).Chosen() {
				p.OnResetShelfProgress(it.Path)
				c.AnimationFrame()
			}
		}
		if p.OnToggleShelf != nil {
			if m.Item(i18n.T("移出阅读架", "Remove from Shelf")).Chosen() {
				p.OnToggleShelf(it.Path, title)
				c.AnimationFrame()
			}
		}
		m.Separator()
		if p.OnCopyPath != nil {
			if m.Item(i18n.T("复制路径", "Copy Path")).Chosen() {
				p.OnCopyPath(it.Path)
			}
		}
		if p.OnRevealPath != nil {
			if m.Item(i18n.T("在资源管理器中显示", "Reveal in File Manager")).Chosen() {
				p.OnRevealPath(it.Path)
			}
		}
	})

	if removeClicked {
		p.OnToggleShelf(it.Path, title)
		c.AnimationFrame()
		return
	}
	if card.DoubleClicked() && p.OnSetShelfGroup != nil {
		nextGroup := config.ShelfGroupRef
		if grp == config.ShelfGroupRef {
			nextGroup = config.ShelfGroupReading
		}
		p.OnSetShelfGroup(it.Path, nextGroup)
		c.AnimationFrame()
		return
	}
	if card.Clicked() && p.OnOpenFile != nil {
		p.OnOpenFile(it.Path)
		c.AnimationFrame()
	}
}

func (s *State) shelfTitleFallback(path, stored string) string {
	if strings.TrimSpace(stored) != "" {
		return stored
	}
	if cached := s.ShelfTitles[normRootKey(path)]; cached != "" {
		return cached
	}
	base := filepath.Base(path)
	if workspace.IsReadmeFile(base) {
		parent := filepath.Base(filepath.Dir(path))
		if parent != "" && parent != "." && parent != string(filepath.Separator) {
			return parent + " README"
		}
	}
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func (s *State) shelfLocationLabel(roots []string, path, projName string, hasProj bool) string {
	if hasProj {
		for _, r := range roots {
			cleanRoot := filepath.Clean(r)
			if pathWithinRoot(cleanRoot, path) {
				if rel, err := filepath.Rel(cleanRoot, path); err == nil {
					relDir := filepath.ToSlash(filepath.Dir(rel))
					if relDir == "." || relDir == "" {
						return projName
					}
					return projName + " · " + relDir
				}
			}
		}
		return projName
	}
	parent := filepath.Base(filepath.Dir(path))
	if parent != "" && parent != "." && parent != string(filepath.Separator) {
		return parent
	}
	return filepath.Dir(path)
}

func (s *State) renderProjectBlock(
	c *ui.Context, p Props, fs float32,
	projIdx int, root string, roots []string, viewMode config.FileViewMode,
	filterTerms []string, shelfMap map[string]config.ReadingShelfItem, multiRoot bool,
) int {
	t := c.Theme()
	rk := normRootKey(root)
	projName := filepath.Base(filepath.Clean(root))
	projCol := ProjectColor(projIdx)
	allMode := viewMode == config.FileViewAll

	// README 视图：平铺项目下全部 README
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
			ui.Text(c, i18n.T("正在扫描 README…", "Scanning READMEs…")).FontSize(fs - 1.2).TextColor(t.TextMuted).Padding(3, 10, 6, 26)
			return 0
		}
		if len(matched) == 0 {
			ui.Text(c, i18n.T("此项目下暂无 README", "No READMEs in this project")).FontSize(fs - 1.2).TextColor(t.TextMuted.Alpha(0.72)).Padding(2, 10, 6, 26)
			return 0
		}
		for _, d := range matched {
			s.renderReadmeRow(c, p, fs, d, shelfMap)
		}
		return len(matched)
	}

	// 文档视图 / 全部视图：懒加载目录树
	tree := s.projectTreeFor(root, allMode)
	collapsed := s.CollapsedProjects[rk] && len(filterTerms) == 0
	creatingHere := (s.InlineMode == InlineNewFile || s.InlineMode == InlineNewFolder) &&
		pathWithinRoot(root, s.InlineTargetDir)

	countLabel := ""
	if tree != nil {
		countLabel = fmt.Sprintf("%d", len(tree.Children[tree.Root]))
	} else if s.LoadingRoots[rk] || s.LoadingRoots["all:"+rk] {
		countLabel = "…"
	}

	// 若处于过滤态且已加载树中没有任何可见匹配项，隐藏空项目头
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
		if creatingHere {
			s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
		}
		ui.Text(c, i18n.T("正在加载目录…", "Loading folder…")).FontSize(fs - 1.2).TextColor(t.TextMuted).Padding(3, 10, 6, 26)
		return 0
	}

	shown := 0
	projBody := ui.Column(c.Key("proj-body-"+rk)).FillWidth()
	if p.OnMovePath != nil {
		if df, ok := ui.Drop[DraggedFile](projBody); ok && canDropPathInto(df.Path, root) {
			p.OnMovePath(df.Path, root)
			c.AnimationFrame()
		}
	}
	projBody.Children(func() {
		if creatingHere && sameFilePath(s.InlineTargetDir, tree.Root) {
			ui.Box(c).FillWidth().Padding(0, 0, 0, 18).Children(func() {
				s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
			})
		}
		shown += s.renderTreeChildren(c, p, fs, root, tree, tree.Root, projName, 1, allMode, filterTerms, shelfMap)
		if shown == 0 && len(filterTerms) == 0 && !creatingHere {
			emptyMsg := i18n.T("暂无 .md / .txt 文档", "No .md / .txt files")
			if allMode {
				emptyMsg = i18n.T("空文件夹", "Empty folder")
			}
			ui.Text(c, emptyMsg).FontSize(fs - 1.2).TextColor(t.TextMuted.Alpha(0.72)).Padding(2, 10, 6, 26)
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
			ui.Icon(c, icons.ChevronRight).FontSize(fs - 1.5).TextColor(t.TextMuted)
		} else {
			ui.Icon(c, icons.ChevronDown).FontSize(fs - 1.5).TextColor(t.TextMuted)
		}
		ui.Box(c).Size(8, 8).Radius(2.5).Background(projCol).Shrink(0)
		ui.Text(c, projName).FontSize(fs - 0.2).Bold().TextColor(t.Text).SingleLine().Grow(1)
		if countLabel != "" {
			ui.Text(c, countLabel).FontSize(fs - 1.8).TextColor(t.TextMuted).Shrink(0)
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
	d workspace.DocMeta, shelfMap map[string]config.ReadingShelfItem,
) {
	t := c.Theme()
	isActive := sameFilePath(d.Path, p.ActivePath)
	_, onShelf := shelfMap[normRootKey(d.Path)]
	readmeGreen := ui.RGB(47, 158, 99)
	starGold := ui.RGB(229, 169, 60)

	row := ui.Row(c.Key("rm-row-"+d.Path)).FillWidth().Margin(0.5, 0).Padding(4.5, 6, 4.5, 22).
		Gap(6).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip(d.Path)
	row.Drag(DraggedFile{Path: d.Path})
	if row.Dragging() {
		s.DraggingPath = d.Path
	}

	hovered := row.Hovered()
	if isActive {
		row.Background(t.Accent.Alpha(0.14))
	} else if hovered {
		row.Background(t.Border.Alpha(0.28))
	}

	dirLabel := d.RelDir
	if dirLabel == "" {
		dirLabel = i18n.T("（根目录）", "(root)")
	}
	titleHint := d.Title

	var starClicked bool
	row.Children(func() {
		if isActive {
			ui.Box(c).Width(2.5).Height(13).Radius(1.5).Background(t.Accent).Shrink(0)
		}
		icCol := readmeGreen
		if isActive {
			icCol = t.Accent
		}
		ui.Icon(c, icons.BookOpen).FontSize(fs + 1).TextColor(icCol)

		// 目录名 + 淡色 H1 标题（一眼区分同名 README）
		ui.Row(c).Grow(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
			dirTxt := ui.Text(c, dirLabel).FontSize(fs - 0.3).SingleLine()
			if isActive {
				dirTxt.Bold().TextColor(t.Accent)
			} else if d.RelDir == "" {
				dirTxt.Bold().TextColor(t.Text)
			} else {
				dirTxt.TextColor(t.Text.Alpha(0.92))
			}
			if titleHint != "" {
				ui.Text(c, titleHint).FontSize(fs - 1.5).TextColor(t.TextMuted.Alpha(0.8)).SingleLine().Grow(1)
			} else {
				ui.Box(c).Grow(1)
			}
		})

		if p.OnToggleShelf != nil && (onShelf || hovered) {
			starBtn := ui.Button(c.Key("rm-star-"+d.Path), "").Label(shelfToggleTip(onShelf)).
				Size(20, 20).Padding(0).Radius(5).Center().
				Border(0, ui.Transparent).Background(ui.Transparent)
			if onShelf {
				starBtn.TextColor(starGold)
			} else {
				starBtn.TextColor(t.TextMuted.Alpha(0.75))
			}
			if starBtn.Hovered() {
				starBtn.Background(starGold.Alpha(0.18)).TextColor(starGold)
			}
			starBtn.Children(func() {
				if onShelf {
					ui.Icon(c, icons.StarFilled).FontSize(fs - 0.8)
				} else {
					ui.Icon(c, icons.Star).FontSize(fs - 0.8)
				}
			})
			if starBtn.Clicked() {
				starClicked = true
			}
		}
	})

	s.attachDocContextMenu(c, row, p, d.Path, titleHint, onShelf, false)

	if starClicked {
		p.OnToggleShelf(d.Path, titleHint)
		c.AnimationFrame()
		return
	}
	if row.Clicked() && p.OnOpenFile != nil {
		p.OnOpenFile(d.Path)
		c.AnimationFrame()
	}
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
	root string, tree *workspace.TreeIndex, dir, projName string, depth int,
	allMode bool, filterTerms []string, shelfMap map[string]config.ReadingShelfItem,
) int {
	if depth > 14 {
		return 0
	}
	children := tree.Children[dir]
	if len(children) == 0 {
		return 0
	}

	// 同级目录内：文件夹在前，README 置顶，其余文件按字母序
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

	t := c.Theme()
	starGold := ui.RGB(229, 169, 60)
	readmeGreen := ui.RGB(47, 158, 99)
	creatingInTree := s.InlineMode == InlineNewFile || s.InlineMode == InlineNewFolder
	shown := 0

	for _, entry := range ordered {
		path := entry.Path
		if len(filterTerms) > 0 {
			if entry.IsDir {
				if !matchFilterTerms(filterTerms, projName, entry.Name) &&
					!s.treeHasFilterMatch(tree, path, projName, filterTerms, depth+1) {
					continue
				}
			} else if !matchFilterTerms(filterTerms, projName, path, entry.Name) {
				continue
			}
		}

		// 重命名原地输入
		if s.InlineMode == InlineRename && sameFilePath(path, s.InlineTargetDir) {
			ui.Box(c).FillWidth().Padding(0, 0, 0, float32(depth*14+8)).Children(func() {
				s.renderInlineTreeRow(c, p, fs, entry.IsDir, entry.Name)
			})
			shown++
			continue
		}

		indent := float32(depth*14 + 8)
		if entry.IsDir {
			isOpen := len(filterTerms) > 0 || s.TreeOutline.Open.Has(path)
			row := ui.Row(c.Key("ft-dir-"+path)).FillWidth().Margin(0.5, 0).Padding(4.5, 8, 4.5, indent).
				Gap(5).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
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
			if osDragOver || validMoveOver {
				row.Background(t.Accent.Alpha(0.16)).Border(1.2, t.Accent.Alpha(0.75))
			} else if row.Hovered() {
				row.Background(t.Border.Alpha(0.28))
			}
			row.Children(func() {
				if isOpen {
					ui.Icon(c, icons.ChevronDown).FontSize(fs - 1.8).TextColor(t.TextMuted.Alpha(0.8))
				} else {
					ui.Icon(c, icons.ChevronRight).FontSize(fs - 1.8).TextColor(t.TextMuted.Alpha(0.8))
				}
				vis := themes.ResolveFileIcon(entry.Name, true, t.TextMuted, isOpen)
				iconSz := fs + 2
				if vis.Image != nil {
					ui.Image(c, vis.Image).Size(iconSz, iconSz).Fit(ui.Contain).Shrink(0)
				} else if vis.SVG != nil {
					ui.Icon(c, vis.SVG).FontSize(iconSz).TextColor(vis.Tint)
				}
				ui.Text(c, entry.Name).FontSize(fs - 0.3).TextColor(t.Text.Alpha(0.9)).SingleLine().Grow(1)
			})
			s.attachFolderContextMenu(c, row, p, path)
			if row.Clicked() {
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
				dirBody := ui.Column(c.Key("ft-dir-body-"+path)).FillWidth().Radius(4)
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
					if creatingInTree && sameFilePath(s.InlineTargetDir, path) {
						ui.Box(c).FillWidth().Padding(0, 0, 0, float32((depth+1)*14+8)).Children(func() {
							s.renderInlineTreeRow(c, p, fs, s.InlineMode == InlineNewFolder, "")
						})
					}
					if tree.IsDirLoaded(path) {
						shown += s.renderTreeChildren(c, p, fs, root, tree, path, projName, depth+1, allMode, filterTerms, shelfMap)
					}
				})
			}
			continue
		}

		// 文件节点
		supported := workspace.IsSupportedDoc(entry.Name)
		isReadme := workspace.IsReadmeFile(entry.Name)
		isActive := sameFilePath(path, p.ActivePath)
		_, onShelf := shelfMap[normRootKey(path)]

		row := ui.Row(c.Key("ft-"+path)).FillWidth().Margin(0.5, 0).Padding(4.5, 6, 4.5, indent+14).
			Gap(6).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip(path)
		row.Drag(DraggedFile{Path: path})
		if supported && row.Dragging() {
			s.DraggingPath = path
		}
		hovered := row.Hovered()
		if isActive {
			row.Background(t.Accent.Alpha(0.14))
		} else if hovered {
			row.Background(t.Border.Alpha(0.28))
		}

		var starClicked bool
		row.Children(func() {
			if isActive {
				ui.Box(c).Width(2.5).Height(13).Radius(1.5).Background(t.Accent).Shrink(0)
			}
			iconSz := fs + 1.5
			if isReadme {
				col := readmeGreen
				if isActive {
					col = t.Accent
				}
				ui.Icon(c, icons.BookOpen).FontSize(iconSz).TextColor(col)
			} else {
				vis := themes.ResolveFileIcon(entry.Name, false, t.TextMuted, false)
				if vis.Image != nil {
					ui.Image(c, vis.Image).Size(iconSz, iconSz).Fit(ui.Contain).Shrink(0)
				} else if vis.SVG != nil {
					col := vis.Tint
					if !supported {
						col = t.TextMuted.Alpha(0.52)
					} else if isActive {
						col = t.Accent
					}
					ui.Icon(c, vis.SVG).FontSize(iconSz).TextColor(col)
				}
			}

			txt := ui.Text(c, entry.Name).FontSize(fs - 0.2).SingleLine().Grow(1).MinWidth(0)
			if isActive {
				txt.Bold().TextColor(t.Accent)
			} else if !supported {
				txt.TextColor(t.TextMuted.Alpha(0.60))
			} else {
				txt.TextColor(t.Text.Alpha(0.92))
			}

			if supported && p.OnToggleShelf != nil && (onShelf || hovered) {
				starBtn := ui.Button(c.Key("ft-star-"+path), "").Label(shelfToggleTip(onShelf)).
					Size(20, 20).Padding(0).Radius(5).Center().
					Border(0, ui.Transparent).Background(ui.Transparent)
				if onShelf {
					starBtn.TextColor(starGold)
				} else {
					starBtn.TextColor(t.TextMuted.Alpha(0.75))
				}
				if starBtn.Hovered() {
					starBtn.Background(starGold.Alpha(0.18)).TextColor(starGold)
				}
				starBtn.Children(func() {
					if onShelf {
						ui.Icon(c, icons.StarFilled).FontSize(fs - 0.8)
					} else {
						ui.Icon(c, icons.Star).FontSize(fs - 0.8)
					}
				})
				if starBtn.Clicked() {
					starClicked = true
				}
			}
		})

		s.attachDocContextMenu(c, row, p, path, "", onShelf, !supported)

		if starClicked {
			p.OnToggleShelf(path, "")
			c.AnimationFrame()
			shown++
			continue
		}
		if row.Clicked() {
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

func (s *State) attachDocContextMenu(c *ui.Context, row ui.Element, p Props, path, titleHint string, onShelf, nonDoc bool) {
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
			if p.OnToggleShelf != nil {
				m.Separator()
				label := i18n.T("★ 加入阅读架", "★ Add to Reading Shelf")
				if onShelf {
					label = i18n.T("移出阅读架", "Remove from Reading Shelf")
				}
				if m.Item(label).Chosen() {
					p.OnToggleShelf(path, titleHint)
					c.AnimationFrame()
				}
				if !onShelf && p.OnAddToShelfGroup != nil {
					if m.Item(i18n.T("加入阅读架 ·「参考」组", "Add to Shelf · Reference")).Chosen() {
						p.OnAddToShelfGroup(path, titleHint, config.ShelfGroupRef)
						c.AnimationFrame()
					}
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

func shelfToggleTip(onShelf bool) string {
	if onShelf {
		return i18n.T("移出阅读架", "Remove from Shelf")
	}
	return i18n.T("加入阅读架", "Add to Shelf")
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

func validShelfPayload(payload shelfDragPayload, ok bool) bool {
	if !ok {
		return false
	}
	switch v := payload.(type) {
	case DraggedShelfItem:
		return v.Path != ""
	case DraggedFile:
		return !v.IsDir && v.Path != ""
	}
	return false
}
