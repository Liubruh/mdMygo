package app

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"
)

// 磁盘有新版本是正常的编辑冲突，不应把文档模块标记为故障。
func (w *WindowController) saveDocument(save func() error) error {
	var conflict error
	err := w.Guard.RunWithError("docstore", func() error {
		err := save()
		if errors.Is(err, docstore.ErrExternalChange) {
			conflict = err
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	return conflict
}

// watchDocument 只监听前台文件。通过父目录监听可识别编辑器常用的原子替换。
// 切换文件或关闭窗口时取消监听，后台页及不支持监听的文件仍由定时轮询处理。
func (w *WindowController) watchDocument(mgr *docstore.Manager) {
	path := ""
	if mgr != nil {
		path = mgr.Path()
	}
	if w.watchedDoc == mgr && w.watchedPath == path {
		return
	}
	if w.stopDocWatch != nil {
		w.stopDocWatch()
		w.stopDocWatch = nil
	}
	w.watchedDoc, w.watchedPath = mgr, path
	if path == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.stopDocWatch = cancel
	go func() {
		watcher, err := mygo.WatchFiles(ctx, path, mygo.FileWatchOptions{Debounce: 150 * time.Millisecond})
		if err != nil {
			return
		}
		defer watcher.Close()
		// 补上打开文件至监听就绪间的写入。
		for ctx.Err() == nil {
			w.readExternalChange(mgr, true)
			if _, err := watcher.Next(ctx); err != nil {
				return
			}
		}
	}()
}

// RefreshExternalChangesAsync 在后台协程与 safeguard 边界内强制复核全部已打开文档。
func (w *WindowController) RefreshExternalChangesAsync() {
	w.runExternalChangesAsync(&w.extRefreshBusy, true)
}

// PollExternalChangesAsync 可从任意协程调用。不要在后台读写标签页或编辑器。
func (w *WindowController) PollExternalChangesAsync() {
	w.runExternalChangesAsync(&w.extPollBusy, false)
}

func (w *WindowController) runExternalChangesAsync(busy *atomic.Bool, force bool) {
	if !busy.CompareAndSwap(false, true) {
		return
	}
	if !w.runOnUI(func() {
		mgrs := w.snapshotDocManagers()
		go func() {
			defer busy.Store(false)
			for _, mgr := range mgrs {
				w.readExternalChange(mgr, force)
			}
		}()
	}) {
		busy.Store(false)
	}
}

func (w *WindowController) snapshotDocManagers() []*docstore.Manager {
	seen := make(map[*docstore.Manager]bool)
	var out []*docstore.Manager
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab == nil || tab.IsPDF {
				continue
			}
			mgr, ok := tab.Host.(*docstore.Manager)
			if ok && !seen[mgr] && mgr.Path() != "" {
				seen[mgr] = true
				out = append(out, mgr)
			}
		}
	}
	return out
}

func (w *WindowController) readExternalChange(mgr *docstore.Manager, force bool) {
	var change *docstore.ExternalChange
	if w.Guard != nil {
		_ = w.Guard.Run("docstore", func() {
			change = mgr.ReadExternalChange(force)
		})
	} else {
		change = mgr.ReadExternalChange(force)
	}
	if change != nil {
		w.runOnUI(func() { w.applyExternalChange(mgr, change) })
	}
}

func (w *WindowController) applyExternalChange(mgr *docstore.Manager, change *docstore.ExternalChange) (bool, bool) {
	if change == nil {
		return false, false
	}
	attached := false
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab == nil || tab.Host != mgr || tab.Editor == nil || tab.Editor.Buffer == nil {
				continue
			}
			attached = true
			// 块内编辑器可能还没把草稿写回正文，留待提交后的下一轮再合并。
			if tab.LiveUI.HasActiveSubEditor() || tab.LiveUI.HasPendingSubEditorFocus() {
				return false, false
			}
			w.checkTabBufferEdited(tab)
		}
	}
	if !attached {
		return false, false
	}
	reloaded, conflict := mgr.ApplyExternalChange(change)
	if reloaded {
		w.updateDocumentViews(mgr, change.Edits)
	}
	return reloaded, conflict
}

// reloadTabsForHost 也用于手动选择磁盘版本。
func (w *WindowController) reloadTabsForHost(host DocumentHost) {
	if host == nil {
		return
	}
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab != nil && tab.Host == host && tab.Editor != nil && tab.Editor.Buffer != nil {
				edits := docstore.TextEdits(tab.Editor.Buffer.String(), host.Content())
				w.updateDocumentViews(host, edits)
				return
			}
		}
	}
}

// mapReadingOffset 让阅读锚点跟随原文。插在行首的内容会把原行向后推，
// 整行被改写时定位在替换段的开头，避免跳到文末。
func mapReadingOffset(off int, edits []editor.Edit) int {
	shift := 0
	for _, e := range edits {
		if off < e.Start {
			break
		}
		if off < e.End {
			return e.Start + shift
		}
		shift += len(e.Text) - (e.End - e.Start)
	}
	return off + shift
}

func (w *WindowController) updateDocumentViews(host DocumentHost, edits []editor.Edit) {
	type anchor struct {
		tab *EditorTab
		pos docstore.SessionTab
		top int
	}
	var views []anchor
	buffers := make(map[*editor.Buffer]bool)
	// 两个分屏可共享一个 Buffer，先分别记录顶部位置，再一次性更新正文。
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab == nil || tab.Host != host || tab.Editor == nil || tab.Editor.Buffer == nil {
				continue
			}
			b := tab.Editor.Buffer
			a := anchor{tab: tab, pos: tab.readingPosition()}
			if a.pos.TopLine > 0 {
				off := b.Offset(editor.Pos{Line: a.pos.TopLine - 1})
				a.top = mapReadingOffset(off, edits)
			}
			views = append(views, a)
			buffers[b] = true
		}
	}
	for b := range buffers {
		b.EditRemote(edits...)
		if !host.State().Edited {
			b.MarkSaved()
		}
	}
	for _, a := range views {
		tab := a.tab
		b := tab.Editor.Buffer
		tab.lastObservedEditVer = b.Version()
		tab.lastDecVer = 0
		if a.pos.TopLine > 0 {
			a.pos.TopLine = b.Pos(a.top).Line + 1
		}
		tab.restorePosition(a.pos)
	}
	if w.Host == host {
		w.cachedValid = false
		w.syncActivePointers()
		if w.Finding {
			w.invalidateFindCache()
		}
	}
}
