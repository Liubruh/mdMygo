package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/annotstore"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/palette"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/sidebar"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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
	if lib := cfg.ActiveLibraryRoot(); lib != "" {
		return []string{lib}
	}
	return cfg.ActiveWorkspaceRoots()
}

// activeWorkspaceName 返回当前工作区的展示名称。
func (w *WindowController) activeWorkspaceName(cfg config.Config) string {
	if lib := cfg.ActiveLibraryRoot(); lib != "" {
		return filepath.Base(lib)
	}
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

func (w *WindowController) activeLibraryRoot(cfg config.Config) string {
	return cfg.ActiveLibraryRoot()
}

func (w *WindowController) isExternalFileForLibrary(cfg config.Config, docPath string) bool {
	lib := cfg.ActiveLibraryRoot()
	if lib == "" || strings.TrimSpace(docPath) == "" {
		return false
	}
	return !isSubPath(lib, docPath)
}

// EnsureInitialLibrary ensures existing/first-time configs initialize a single default library once,
// while respecting users who explicitly switched back to legacy compatibility workspaces.
func EnsureInitialLibrary(store *config.Store, defaultLibDir string) string {
	if store == nil {
		return ""
	}
	cfg := store.Get()
	if lib := cfg.ActiveLibraryRoot(); lib != "" {
		return lib
	}
	if len(cfg.Libraries) > 0 {
		return ""
	}
	libDir := strings.TrimSpace(defaultLibDir)
	if libDir == "" {
		return ""
	}
	if abs, err := filepath.Abs(libDir); err == nil {
		libDir = abs
	}
	libDir = filepath.Clean(libDir)
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		return ""
	}
	if err := annotstore.EnsureLibraryMarker(libDir); err != nil {
		return ""
	}
	annotstore.SetLibraryRoot(libDir)
	_ = store.Update(func(c *config.Config) {
		c.SetActiveLibrary(libDir)
	})
	return libDir
}

func (w *WindowController) resolveTargetLibraryRoot() (libRoot string, alreadyConfigured bool) {
	cfg := w.currentConfig()
	if lib := cfg.ActiveLibraryRoot(); lib != "" {
		return lib, true
	}
	target := ""
	if w.Sidebar != nil {
		roots := w.Sidebar.ProjectRoots()
		if len(roots) == 1 && strings.TrimSpace(roots[0]) != "" {
			target = roots[0]
		}
	}
	if target == "" {
		target = config.DefaultLibraryPath()
	}
	if abs, err := filepath.Abs(target); err == nil {
		target = abs
	}
	return filepath.Clean(target), false
}

// InitDefaultLibrary 初始化并切换至默认统一文档库。
func (w *WindowController) InitDefaultLibrary() {
	w.SwitchLibrary(config.DefaultLibraryPath())
}

// SwitchLibrary 切换至 Quiet 风格单文档库根目录，并启用库内 .mdmygo 存储。
func (w *WindowController) SwitchLibrary(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	dir = filepath.Clean(dir)
	initDisk := func() error {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		return annotstore.EnsureLibraryMarker(dir)
	}
	apply := func(initErr error) {
		if initErr != nil {
			w.notify(i18n.T("初始化文档库失败", "Failed to Initialize Library"), initErr.Error(), "error")
			return
		}
		annotstore.SetLibraryRoot(dir)
		w.updateConfig(func(c *config.Config) {
			c.SetActiveLibrary(dir)
			c.ShowSidebar = true
			c.SidebarTab = config.SidebarFiles
		})
		cfg := w.currentConfig()
		if w.Sidebar != nil {
			w.Sidebar.InvalidateCaches()
			w.Sidebar.SetProjectRoots([]string{dir})
		}
		w.ensureWorkspaceLoaded(cfg)
		w.notify(i18n.T("已切换文档库", "Switched Library"), filepath.Base(dir), "success")
	}
	if w.window() == nil {
		apply(initDisk())
		return
	}
	go func() {
		err := initDisk()
		w.runOnUI(func() {
			apply(err)
		})
	}()
}

// OpenOrCreateLibraryDialog 选择一个本地文件夹作为统一文档库并切换过去。
func (w *WindowController) OpenOrCreateLibraryDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            w.window(),
			Title:             i18n.T("选择或创建文档库文件夹", "Select or Create Library Folder"),
			Directory:         true,
			CreateDirectories: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		dir := paths[0]
		w.runOnUI(func() {
			w.SwitchLibrary(dir)
		})
	}()
}

// ImportFilesDialog 弹出多选文件对话框，将外部 Markdown / PDF 复制导入当前文档库。
func (w *WindowController) ImportFilesDialog(targetDir string) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   w.window(),
			Title:    i18n.T("导入 Markdown / PDF 到文档库（复制导入）", "Import Markdown / PDF to Library (Copy)"),
			Multiple: true,
			Filters: []mygo.FileFilter{
				{Name: i18n.T("文档与 PDF", "Markdown / PDF / Text"), Extensions: []string{"md", "markdown", "mdown", "mkd", "txt", "pdf"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		w.runOnUI(func() {
			w.ImportPathsToLibrary(paths, targetDir, true)
		})
	}()
}

// ImportFolderDialog 弹出文件夹选择器，将外部文件夹中的文档复制导入当前文档库。
func (w *WindowController) ImportFolderDialog(targetDir string) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    w.window(),
			Title:     i18n.T("选择要导入到文档库的文件夹（复制导入）", "Select Folder to Import to Library (Copy)"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		dir := paths[0]
		w.runOnUI(func() {
			w.ImportPathsToLibrary([]string{dir}, targetDir, false)
		})
	}()
}

// ImportPathsToLibrary 将一批外部文件/文件夹复制导入到当前文档库（保留原文件与已有批注）。
func (w *WindowController) ImportPathsToLibrary(paths []string, targetDir string, openFirst bool) {
	if len(paths) == 0 {
		return
	}
	libRoot, libWasSet := w.resolveTargetLibraryRoot()
	runImport := func(srcList []string) (workspace.ImportResult, error) {
		if err := os.MkdirAll(libRoot, 0o755); err != nil {
			return workspace.ImportResult{}, err
		}
		if err := annotstore.EnsureLibraryMarker(libRoot); err != nil {
			return workspace.ImportResult{}, err
		}
		var res workspace.ImportResult
		var impErr error
		_ = w.Guard.RunWithError("workspace", func() error {
			res, impErr = workspace.ImportToLibrary(libRoot, targetDir, srcList)
			return impErr
		})
		return res, impErr
	}
	finish := func(res workspace.ImportResult, impErr error) {
		if impErr != nil {
			w.notify(i18n.T("导入文档库失败", "Import to Library Failed"), impErr.Error(), "error")
			return
		}
		if !libWasSet {
			annotstore.SetLibraryRoot(libRoot)
			w.updateConfig(func(c *config.Config) {
				c.SetActiveLibrary(libRoot)
				c.ShowSidebar = true
				c.SidebarTab = config.SidebarFiles
			})
			if w.Sidebar != nil {
				w.Sidebar.InvalidateCaches()
				w.Sidebar.SetProjectRoots([]string{libRoot})
			}
		}
		w.RefreshWorkspace()
		if openFirst && len(res.ImportedFiles) > 0 {
			_ = w.OpenFileInPlace(res.ImportedFiles[0])
		}
		if res.ImportedCount > 0 {
			w.notify(
				i18n.T("已复制导入文档库", "Copied to Library"),
				i18n.Tf("已导入 %d 篇文档（同步 %d 份批注）", "Imported %d docs (%d annotations)", res.ImportedCount, res.AnnotationsCopied),
				"success",
			)
		} else if res.ImportedFolderCount > 0 {
			folderMsg := i18n.Tf("已导入 %d 个文件夹", "Imported %d folders", res.ImportedFolderCount)
			if res.ImportedFolderCount == 1 {
				folderMsg = i18n.T("已导入 1 个文件夹", "Imported 1 folder")
			}
			w.notify(i18n.T("已复制导入文档库", "Copied to Library"), folderMsg, "success")
		} else if len(res.Errors) > 0 {
			w.notify(i18n.T("导入部分失败", "Import Completed with Errors"), res.Errors[0], "warning")
		} else {
			w.notify(i18n.T("未导入新文档", "No New Docs Imported"), i18n.T("所选内容已在文档库中或不受支持", "Selected items are already in the library or unsupported"), "info")
		}
	}

	if w.window() == nil {
		res, impErr := runImport(paths)
		finish(res, impErr)
		return
	}
	copiedPaths := append([]string(nil), paths...)
	go func() {
		res, impErr := runImport(copiedPaths)
		w.runOnUI(func() {
			finish(res, impErr)
		})
	}()
}

type activeFileImportSnap struct {
	tab        *EditorTab
	host       DocumentHost
	dirtyHost  bool
	libRoot    string
	libWasSet  bool
	srcPath    string
	isPDF      bool
	pdfSnap    pdfannot.DocumentState
	pdfPage    int
	pdfPageOff float64
	pdfHasPos  bool
	pdfZoom    float32
	pdfPaper   pdfannot.PaperFilter
	notesSnap  []annotations.Note
}

type activeFileImportResult struct {
	res            workspace.ImportResult
	err            error
	dstPath        string
	preloadedMgr   *docstore.Manager
	preloadedText  string
	preloadedNotes []annotations.Note
	preloadedPDF   pdfannot.DocumentState
	hasPDFState    bool
}

func (w *WindowController) captureActiveFileImport(tab *EditorTab) (activeFileImportSnap, bool) {
	var snap activeFileImportSnap
	if tab == nil || tab.Host == nil {
		return snap, false
	}
	srcPath := strings.TrimSpace(tab.Host.State().Path)
	if srcPath == "" {
		return snap, false
	}
	libRoot, libWasSet := w.resolveTargetLibraryRoot()
	if libRoot == "" || isSubPath(libRoot, srcPath) {
		return snap, false
	}
	snap.tab = tab
	snap.host = tab.Host
	snap.libRoot = libRoot
	snap.libWasSet = libWasSet
	snap.srcPath = srcPath

	if tab.IsPDF && tab.PDF != nil {
		tab.PDF.CommitFreeText()
		tab.PDF.CloseEditPopover()
		if w.pdfEditingAnnID != "" {
			w.commitPDFNoteEdit(tab)
		}
		snap.isPDF = true
		snap.pdfSnap = pdfannot.CloneState(tab.PDF.Annot)
		snap.pdfPage, snap.pdfPageOff, _, snap.pdfHasPos = tab.PDF.ReadPosition()
		snap.pdfZoom = tab.PDF.Zoom
		snap.pdfPaper = tab.PDF.PaperFilter
	} else {
		w.syncTabBufferToHost(tab)
		w.commitActiveAnnotationEdit()
		snap.dirtyHost = tab.Host.State().Edited
		if len(tab.Notes) > 0 {
			snap.notesSnap = append([]annotations.Note(nil), tab.Notes...)
		}
	}
	return snap, true
}

func (w *WindowController) executeActiveFileImport(snap activeFileImportSnap) activeFileImportResult {
	var out activeFileImportResult
	if err := os.MkdirAll(snap.libRoot, 0o755); err != nil {
		out.err = err
		return out
	}
	if err := annotstore.EnsureLibraryMarker(snap.libRoot); err != nil {
		out.err = err
		return out
	}

	if snap.isPDF {
		_ = pdfannot.Save(snap.srcPath, snap.pdfSnap)
	} else {
		if snap.dirtyHost && snap.host != nil {
			_ = w.Guard.RunWithError("docstore", func() error {
				return snap.host.Save()
			})
		}
		if len(snap.notesSnap) > 0 {
			_ = annotations.Save(snap.srcPath, snap.notesSnap)
		}
	}

	var res workspace.ImportResult
	var impErr error
	_ = w.Guard.RunWithError("workspace", func() error {
		res, impErr = workspace.ImportToLibrary(snap.libRoot, "", []string{snap.srcPath})
		return impErr
	})
	out.res = res
	out.err = impErr
	if impErr != nil || len(res.ImportedFiles) == 0 {
		return out
	}

	dstPath := res.ImportedFiles[0]
	out.dstPath = dstPath
	if snap.isPDF {
		if st, lerr := pdfannot.Load(dstPath); lerr == nil {
			out.preloadedPDF = st
			out.hasPDFState = true
		}
	} else {
		mgr := docstore.New("", filepath.Base(dstPath))
		var text string
		openErr := w.Guard.RunWithError("docstore", func() error {
			var e error
			text, e = mgr.OpenFile(dstPath)
			return e
		})
		if openErr == nil {
			out.preloadedMgr = mgr
			out.preloadedText = text
		}
		if notes, nerr := annotations.Load(dstPath); nerr == nil {
			out.preloadedNotes = notes
		}
	}
	return out
}

func (w *WindowController) finishActiveFileImport(snap activeFileImportSnap, out activeFileImportResult) (string, error) {
	if out.err != nil {
		w.notify(i18n.T("收入文档库失败", "Import to Library Failed"), out.err.Error(), "error")
		return "", out.err
	}
	if len(out.res.ImportedFiles) == 0 {
		if len(out.res.Errors) > 0 {
			err := fmt.Errorf("%s", out.res.Errors[0])
			w.notify(i18n.T("收入文档库失败", "Import to Library Failed"), err.Error(), "error")
			return "", err
		}
		return "", fmt.Errorf("no file imported")
	}
	dstPath := out.dstPath
	if !snap.libWasSet {
		annotstore.SetLibraryRoot(snap.libRoot)
	}
	w.updateConfig(func(c *config.Config) {
		if !snap.libWasSet {
			c.SetActiveLibrary(snap.libRoot)
			c.ShowSidebar = true
			c.SidebarTab = config.SidebarFiles
		}
		if idx, item := c.FindReadingShelfItem(snap.srcPath); idx >= 0 && item != nil {
			cp := *item
			if _, dstItem := c.FindReadingShelfItem(dstPath); dstItem == nil {
				c.ReadingShelf[idx].Path = filepath.Clean(dstPath)
			} else if cp.Page > 0 {
				c.UpdateReadingPDFPosition(dstPath, cp.Page, cp.PageOffset, cp.Progress, cp.LastReadUnix)
			} else {
				c.UpdateReadingProgress(dstPath, cp.Title, cp.ScrollY, cp.Progress, cp.LastReadUnix)
			}
		}
		c.AddRecentFile(dstPath)
	})
	if !snap.libWasSet && w.Sidebar != nil {
		w.Sidebar.InvalidateCaches()
		w.Sidebar.SetProjectRoots([]string{snap.libRoot})
	}

	// Only replace the source tab if it is still open in a pane; never clobber an unrelated active tab.
	var pane *EditorPane
	tabIdx := -1
	if snap.tab != nil {
		if pIdx := w.paneIndexOfTab(snap.tab); pIdx >= 0 && w.Panes[pIdx] != nil {
			pane = w.Panes[pIdx]
			for i, candidate := range pane.Tabs {
				if candidate == snap.tab {
					tabIdx = i
					break
				}
			}
		}
	}
	if pane != nil && tabIdx >= 0 {
		existingIdx := -1
		for i, candidate := range pane.Tabs {
			if i != tabIdx && candidate != nil && candidate.Host != nil && sameFilePathClean(candidate.Host.State().Path, dstPath) {
				existingIdx = i
				break
			}
		}
		if existingIdx >= 0 {
			w.closeTabPDFIfUnused(pane.Tabs[tabIdx])
			pane.Tabs = append(pane.Tabs[:tabIdx], pane.Tabs[tabIdx+1:]...)
			if existingIdx > tabIdx {
				existingIdx--
			}
			pane.ActiveIdx = existingIdx
			existing := pane.Tabs[existingIdx]
			if existing != nil {
				if existing.IsPDF && existing.PDF != nil && out.hasPDFState {
					existing.PDF.Annot = pdfannot.CloneState(out.preloadedPDF)
				} else if !existing.IsPDF {
					existing.Notes = out.preloadedNotes
					existing.NotesLoadedPath = dstPath
					existing.NotesRev++
					existing.NotesReconcileVer = 0
				}
			}
		} else {
			cur := pane.Tabs[tabIdx]
			if cur != nil && cur.IsPDF {
				if newTab, pdfErr := w.newPDFTab(dstPath); pdfErr == nil && newTab != nil {
					if snap.pdfZoom > 0 {
						newTab.PDF.Zoom = snap.pdfZoom
					}
					if snap.pdfPaper != "" {
						newTab.PDF.PaperFilter = snap.pdfPaper
					}
					if out.hasPDFState {
						newTab.PDF.AttachLoadedSidecar(out.preloadedPDF, nil)
					}
					if snap.pdfHasPos {
						newTab.PDF.RestorePosition(snap.pdfPage, snap.pdfPageOff)
					}
					w.closeTabPDFIfUnused(cur)
					pane.Tabs[tabIdx] = newTab
					pane.ActiveIdx = tabIdx
				}
			} else if out.preloadedMgr != nil {
				w.bindDocManagerRefresh(out.preloadedMgr)
				var scrollY float64
				if cur != nil && cur.Editor != nil {
					scrollY = cur.Editor.ScrollY()
				}
				newTab := w.newEditorTab(out.preloadedMgr, nil, dstPath)
				w.replaceTabContent(newTab, out.preloadedText, dstPath)
				newTab.Editor.SetScrollY(scrollY)
				newTab.Notes = out.preloadedNotes
				newTab.NotesLoadedPath = dstPath
				newTab.NotesRev++
				newTab.NotesReconcileVer = 0
				pane.Tabs[tabIdx] = newTab
				pane.ActiveIdx = tabIdx
			}
		}
	}

	// Rebind any sibling pane tab that was also viewing snap.srcPath / snap.host.
	for pIdx, siblingPane := range w.Panes {
		if siblingPane == nil {
			continue
		}
		for sIdx, sTab := range siblingPane.Tabs {
			if sTab == nil || sTab == snap.tab || sTab.Host == nil {
				continue
			}
			sameHost := snap.host != nil && sTab.Host == snap.host
			samePath := snap.srcPath != "" && sameFilePathClean(sTab.Host.State().Path, snap.srcPath)
			if !sameHost && !samePath {
				continue
			}
			if sTab.IsPDF {
				if newSib, pdfErr := w.newPDFTab(dstPath); pdfErr == nil && newSib != nil {
					if sTab.PDF != nil {
						if sTab.PDF.Zoom > 0 {
							newSib.PDF.Zoom = sTab.PDF.Zoom
						}
						if sTab.PDF.PaperFilter != "" {
							newSib.PDF.PaperFilter = sTab.PDF.PaperFilter
						}
					}
					if out.hasPDFState {
						newSib.PDF.AttachLoadedSidecar(out.preloadedPDF, nil)
					}
					w.closeTabPDFIfUnused(sTab)
					w.Panes[pIdx].Tabs[sIdx] = newSib
				}
			} else if out.preloadedMgr != nil {
				var sharedBuf *editor.Buffer
				if pane != nil && tabIdx >= 0 && pane.Tabs[tabIdx] != nil && pane.Tabs[tabIdx].Editor != nil {
					sharedBuf = pane.Tabs[tabIdx].Editor.Buffer
				}
				var sibScroll float64
				if sTab.Editor != nil {
					sibScroll = sTab.Editor.ScrollY()
				}
				newSib := w.newEditorTab(out.preloadedMgr, sharedBuf, dstPath)
				if sharedBuf == nil {
					w.replaceTabContent(newSib, out.preloadedText, dstPath)
				}
				newSib.Editor.SetScrollY(sibScroll)
				newSib.Notes = out.preloadedNotes
				newSib.NotesLoadedPath = dstPath
				newSib.NotesRev++
				newSib.NotesReconcileVer = 0
				w.Panes[pIdx].Tabs[sIdx] = newSib
			}
		}
	}

	w.syncActivePointers()
	w.syncWindowTitle()
	w.RefreshWorkspace()
	w.notify(i18n.T("已收入文档库", "Imported to Library"), filepath.Base(dstPath), "success")
	return dstPath, nil
}

// ImportActiveFileToLibrary 同步将当前活动外部文档（含批注与关联图片）复制导入文档库并切换至库内副本。
func (w *WindowController) ImportActiveFileToLibrary() (string, error) {
	snap, ok := w.captureActiveFileImport(w.activeTab())
	if !ok {
		return "", nil
	}
	out := w.executeActiveFileImport(snap)
	return w.finishActiveFileImport(snap, out)
}

// ImportActiveFileToLibraryAsync 在后台协程执行当前外部文档复制导入并刷新界面。
func (w *WindowController) ImportActiveFileToLibraryAsync() {
	snap, ok := w.captureActiveFileImport(w.activeTab())
	if !ok {
		return
	}
	if w.window() == nil {
		out := w.executeActiveFileImport(snap)
		_, _ = w.finishActiveFileImport(snap, out)
		return
	}
	go func() {
		out := w.executeActiveFileImport(snap)
		w.runOnUI(func() {
			_, _ = w.finishActiveFileImport(snap, out)
		})
	}()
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
		c.LibraryPath = ""
		added = c.AddWorkspaceRoot(dir)
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})
	annotstore.SetLibraryRoot("")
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
			c.LibraryPath = ""
			c.ShowSidebar = true
			c.SidebarTab = config.SidebarFiles
		}
	})
	if !ok {
		return
	}
	annotstore.SetLibraryRoot("")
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
		c.LibraryPath = ""
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})
	annotstore.SetLibraryRoot("")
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
	w.CloseQuickFinder()
	w.Settings.Close()
	w.Palette.OpenStep(w.workspaceManagerStep())
}

func (w *WindowController) workspaceManagerStep() palette.Step {
	return palette.Step{
		Title:       i18n.T("文档库与工作区", "Library & Workspace"),
		Placeholder: i18n.T("导入文件到文档库、切换文档库或打开兼容项目…", "Import files, switch document library, or open legacy folders…"),
		Items: func() []palette.Item {
			cfg := w.currentConfig()
			activeLib := cfg.ActiveLibraryRoot()
			defaultLib := config.DefaultLibraryPath()
			out := make([]palette.Item, 0, 16)

			if tab := w.activeTab(); tab != nil && tab.Host != nil {
				if p := tab.Host.State().Path; p != "" && w.isExternalFileForLibrary(cfg, p) {
					out = append(out, palette.Item{
						ID: "lib-import-active", Category: i18n.T("文档库", "Library"), Icon: icons.BenchoImport, Title: i18n.T("将当前外部文件收入文档库", "Copy-Import Current File to Library"),
						Desc: i18n.T("保留原文件与全部批注，复制沉淀到当前文档库", "Keep original file and annotations while copying into active library"),
						Run:  func() bool { w.ImportActiveFileToLibraryAsync(); return false },
					})
				}
			}

			out = append(out,
				palette.Item{
					ID: "lib-import-files", Category: i18n.T("导入", "Import"), Icon: icons.BenchoImport, Title: i18n.T("导入文件到当前文档库…", "Import Files to Current Library…"),
					Desc: i18n.T("选择外部 Markdown / PDF 复制导入文档库，自动带上图片与批注", "Copy external Markdown / PDF files with images & annotations into library"),
					Run:  func() bool { w.ImportFilesDialog(""); return false },
				},
				palette.Item{
					ID: "lib-import-folder", Category: i18n.T("导入", "Import"), Icon: icons.BenchoImport, Title: i18n.T("导入文件夹到当前文档库…", "Import Folder to Current Library…"),
					Desc: i18n.T("保留文件夹层级复制导入全部文档与批注", "Copy folder hierarchy of docs & annotations into library"),
					Run:  func() bool { w.ImportFolderDialog(""); return false },
				},
				palette.Item{
					ID: "lib-switch-dir", Category: i18n.T("文档库", "Library"), Icon: icons.FolderOpen, Title: i18n.T("切换 / 打开其他文档库文件夹…", "Switch / Open Other Library Folder…"),
					Desc: i18n.T("指定本地目录作为单一统一文档库（Quiet 风格）", "Choose a local folder as your unified single-root library"),
					Run:  func() bool { w.OpenOrCreateLibraryDialog(); return false },
				},
			)
			if activeLib == "" || !sameFilePathClean(activeLib, defaultLib) {
				out = append(out, palette.Item{
					ID: "lib-init-default", Category: i18n.T("文档库", "Library"), Icon: icons.BenchoLibrary, Title: i18n.T("初始化 / 切换至默认文档库", "Initialize / Switch to Default Library"),
					Desc: defaultLib,
					Run:  func() bool { w.InitDefaultLibrary(); return false },
				})
			}

			// 已保存的文档库
			for i, lib := range cfg.Libraries {
				l := lib
				tag := i18n.T("文档库", "Library")
				if sameFilePathClean(l, activeLib) {
					tag = i18n.T("当前", "Active")
				}
				out = append(out, palette.Item{
					ID: fmt.Sprintf("lib-saved-%d", i), Category: i18n.T("已保存文档库", "Libraries"), Icon: icons.BenchoLibrary, Title: filepath.Base(l),
					Desc: l, ValueText: tag,
					Run: func() bool { w.SwitchLibrary(l); return false },
				})
			}

			// 兼容模式：最近外部文件夹 & 旧版多项目工作区
			for i, dir := range cfg.RecentFolders {
				d := dir
				if sameFilePathClean(d, activeLib) {
					continue
				}
				isSavedLib := false
				for _, lib := range cfg.Libraries {
					if sameFilePathClean(lib, d) {
						isSavedLib = true
						break
					}
				}
				if isSavedLib {
					continue
				}
				out = append(out, palette.Item{
					ID: fmt.Sprintf("lib-compat-rec-%d", i), Category: i18n.T("兼容文件夹", "Folders"), Icon: icons.FolderOpen,
					Title: i18n.Tf("作为文档库打开「%s」", "Open \"%s\" as Library", filepath.Base(d)),
					Desc:  d,
					Run:   func() bool { w.SwitchLibrary(d); return false },
				})
			}
			for _, ws := range cfg.Workspaces {
				item := ws
				names := make([]string, 0, len(item.Roots))
				for _, r := range item.Roots {
					names = append(names, filepath.Base(r))
				}
				tag := i18n.Tf("%d 个项目", "%d projects", len(item.Roots))
				if activeLib == "" && item.ID == cfg.ActiveWorkspaceID {
					tag = i18n.T("当前 · ", "Active · ") + tag
				}
				out = append(out, palette.Item{
					ID: "ws-switch-" + item.ID, Category: i18n.T("旧版多项目", "Legacy Multi-Root"), Icon: icons.Workspace, Title: item.Name,
					Desc: strings.Join(names, " · "), ValueText: tag,
					Keywords: item.Name + " " + strings.Join(names, " "),
					Run:      func() bool { w.SwitchWorkspace(item.ID); return false },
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
	w.qfGen++
	w.qfLoading = false
	w.qfDocs = nil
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
			if w.qfGen != gen || !w.QuickFinderOpen {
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

type qfHighlightMatch struct{}

func (w *WindowController) renderQuickFinderOverlay(c *ui.Context, cfg config.Config) {
	if !w.QuickFinderOpen {
		return
	}
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}
	starGold := ui.RGB(229, 169, 60)
	readmeGreen := ui.RGB(47, 158, 99)
	roots := w.activeWorkspaceRoots(cfg)

	type qfSnap struct {
		groups           []qfGroup
		flat             []qfDocEntry
		activeProjPrefix string
		matchQuery       string
	}
	compute := func() qfSnap {
		curCfg := w.currentConfig()
		groups, flat, activeProjPrefix := w.buildQuickFinderGroups(curCfg)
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
		return qfSnap{
			groups:           groups,
			flat:             flat,
			activeProjPrefix: activeProjPrefix,
			matchQuery:       removeAtProjectToken(w.qfQuery),
		}
	}
	snap := compute()

	hints := []palette.KeyHint{
		{Keys: []palette.KeyCap{{Icon: icons.ArrowUp}, {Icon: icons.ArrowDown}}, Label: i18n.T("导航", "Navigate")},
		{Keys: []palette.KeyCap{{Icon: icons.CornerDownLeft}}, Label: i18n.T("打开", "Open")},
		{Keys: []palette.KeyCap{{Text: "Ctrl+D"}}, Label: i18n.T("阅读架", "Shelf")},
		{Keys: []palette.KeyCap{{Text: "Tab"}}, Label: "README"},
	}

	if dismissed := palette.RenderShell(c, palette.ShellOptions{
		Key:           "qf-dialog",
		Open:          &w.QuickFinderOpen,
		GlassEffect:   cfg.GlassEffect,
		Width:         620,
		MaxHeight:     540,
		ListMaxHeight: 356,
		Query:         &w.qfQuery,
		Placeholder:   i18n.T("跨项目查找文档，如：core readme · @项目名 限定项目 · 空格分词", "Search docs across projects, e.g. core readme · @project · space-separated"),
		FocusInput:    &w.qfFocusNeeded,
		Scroll:        &w.qfScroll,
		Hints:         hints,
		FooterRight:   i18n.Tf("%d 项", "%d items", len(snap.flat)),
		OnKey: func(panel ui.Element) bool {
			if panel.OverlayShortcut(ui.Cmd, ui.KeyP) || (ui.Cmd != ui.Ctrl && panel.OverlayShortcut(ui.Ctrl, ui.KeyP)) {
				w.CloseQuickFinder()
				return true
			}
			if panel.OverlayShortcut(0, ui.KeyTab) {
				w.qfOnlyReadme = !w.qfOnlyReadme
				w.qfSelected = 0
				w.qfScroll.Y = 0
				w.qfScrollPending = true
				snap = compute()
				c.AnimationFrame()
			}
			if len(snap.flat) > 0 && (panel.OverlayShortcut(ui.Cmd, ui.KeyD) || (ui.Cmd != ui.Ctrl && panel.OverlayShortcut(ui.Ctrl, ui.KeyD))) {
				sel := snap.flat[w.qfSelected]
				w.ToggleReadingShelf(sel.Path, sel.Title)
				snap = compute()
				c.AnimationFrame()
			}
			palette.HandleListKeys(c, len(snap.flat), &w.qfSelected, &w.qfScrollPending)
			return false
		},
		OnQueryChanged: func() {
			snap = compute()
			c.AnimationFrame()
		},
		OnQueryCleared: func() {
			w.qfSelected = 0
			w.qfScroll.Y = 0
			w.qfScrollPending = true
			snap = compute()
			c.AnimationFrame()
		},
		OnSubmit: func() {
			snap = compute()
			if len(snap.flat) > 0 && w.qfSelected >= 0 && w.qfSelected < len(snap.flat) {
				target := snap.flat[w.qfSelected]
				w.CloseQuickFinder()
				if err := w.OpenFileInPlace(target.Path); err != nil {
					w.notify(i18n.T("打开文件失败", "Failed to open file"), err.Error(), "error")
				}
			}
		},
		SubHeader: func() {
			ui.Row(c).FillWidth().Padding(7, 12).Gap(6).AlignItems(ui.Center).Wrap().
				BorderWidth(0, 0, 1, 0).BorderColor(palette.SeparatorColor(t, cfg.GlassEffect)).Children(func() {
				renderChip := func(key, label string, active bool, dotCol *ui.Color, onClick func()) {
					chip := ui.Row(c.Key(key)).KeepFocus().Padding(2.5, 9).Gap(5).Radius(999).
						AlignItems(ui.Center).Cursor(ui.CursorPointer)
					if active {
						chip.Background(t.Accent.Alpha(0.14)).Border(1, t.Accent.Alpha(0.55))
					} else if chip.Hovered() {
						chip.Background(palette.RowHoverColor(t, cfg.GlassEffect)).Border(1, palette.SeparatorColor(t, cfg.GlassEffect))
					} else if cfg.GlassEffect {
						chip.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
					} else {
						chip.Background(t.Surface).Border(1, t.Border.Alpha(0.85))
					}
					chip.Children(func() {
						if dotCol != nil {
							ui.Box(c).Size(6.5, 6.5).Radius(2).Background(*dotCol).Shrink(0)
						}
						txt := ui.Text(c, label).FontSize(max(10, fs-1.2)).SingleLine()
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
						snap = compute()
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
					ui.Box(c).Width(1).Height(13).Background(palette.SeparatorColor(t, cfg.GlassEffect)).Margin(0, 2)
					limit := min(len(roots), 6)
					for i := 0; i < limit; i++ {
						pName := filepath.Base(filepath.Clean(roots[i]))
						pCol := sidebar.ProjectColor(i)
						active := snap.activeProjPrefix != "" && strings.HasPrefix(strings.ToLower(pName), snap.activeProjPrefix)
						pn := pName
						renderChip(fmt.Sprintf("qf-chip-p-%d", i), pn, active, &pCol, func() {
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
		},
		RenderBody: func() {
			if w.qfLoading && len(snap.flat) == 0 {
				palette.RenderEmptyState(c, i18n.T("正在索引工作区文档…", "Indexing workspace docs…"), "", fs)
				return
			}
			if len(snap.flat) == 0 {
				msg := i18n.T("没有匹配的文档", "No matching documents")
				if len(roots) == 0 && len(cfg.ReadingShelf) == 0 {
					msg = i18n.T("尚未打开项目文件夹，可先添加项目到工作区", "No project folder open yet. Add a project to your workspace first.")
				}
				palette.RenderEmptyState(c, msg, "", fs)
				return
			}

			shouldScroll := w.qfScrollPending
			w.qfScrollPending = false

			ui.Column(c).FillWidth().Gap(2).Children(func() {
				flatIdx := 0
				for gi, grp := range snap.groups {
					palette.RenderSectionHeader(c, grp.Label, fs, gi == 0)
					for _, item := range grp.Items {
						idx := flatIdx
						flatIdx++
						it := item
						selected := idx == w.qfSelected
						var starClicked bool

						_, clicked := palette.RenderSelectableRow(c, palette.RowOptions{
							Key:           fmt.Sprintf("qf-row-%d-%s", idx, it.Path),
							MatchKey:      qfHighlightMatch{},
							Active:        selected,
							GlassEffect:   cfg.GlassEffect,
							ScrollPending: shouldScroll,
							PaddingV:      6,
							PaddingH:      9,
							Gap:           9,
						}, func() {
							if it.IsReadme {
								ui.Icon(c, icons.BookOpen).FontSize(fs + 2).TextColor(readmeGreen).Shrink(0)
							} else {
								iconCol := t.TextMuted
								if selected {
									iconCol = t.Accent
								}
								ui.Icon(c, icons.FileText).FontSize(fs + 1.5).TextColor(iconCol).Shrink(0)
							}

							dispTitle := it.Title
							if dispTitle == "" {
								dispTitle = filepath.Base(it.Path)
							}
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
									if spans := palette.BuildMatchHighlightSpans(dispTitle, snap.matchQuery, t.Text, t.Accent, t.Accent.Alpha(0.18)); len(spans) > 0 {
										ui.RichText(c, spans...).FontSize(fs + 0.2).Bold().SingleLine()
									} else {
										ui.Text(c, dispTitle).FontSize(fs + 0.2).Bold().TextColor(t.Text).SingleLine()
									}
									if it.Subtitle != "" {
										ui.Text(c, it.Subtitle).FontSize(max(10, fs-1.5)).TextColor(t.TextMuted.Alpha(0.82)).SingleLine().Grow(1)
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
									ui.Text(c, it.ProjectName+" / "+it.RelPath).FontSize(max(10, fs-1.5)).
										TextColor(t.TextMuted).SingleLine().Grow(1)
								})
							})

							if selected && !it.OnShelf {
								palette.RenderKbd(c, "Ctrl+D", fs, cfg.GlassEffect)
							}
							starBtn := ui.Button(c.Key(fmt.Sprintf("qf-star-%d-%s", idx, it.Path)), "").KeepFocus().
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

						if starClicked {
							w.ToggleReadingShelf(it.Path, it.Title)
							snap = compute()
							c.AnimationFrame()
							continue
						}
						if clicked {
							w.CloseQuickFinder()
							if err := w.OpenFileInPlace(it.Path); err != nil {
								w.notify(i18n.T("打开文件失败", "Failed to open file"), err.Error(), "error")
							}
							return
						}
					}
				}
			})
		},
	}); dismissed {
		w.CloseQuickFinder()
	}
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
			if ui.PrimaryButton(c.Key("resume-go"), i18n.T("继续阅读", "Resume")).FontSize(fs-1).Padding(3, 10).Radius(6).Clicked() {
				w.ApplyResumeReading()
				c.AnimationFrame()
			}
			dismissBtn := ui.Button(c.Key("resume-dismiss"), i18n.T("从头看", "Start Over")).FontSize(fs-1).Padding(3, 8).Radius(6).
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
