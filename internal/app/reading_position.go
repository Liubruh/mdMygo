package app

import (
	"math"
	"sort"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/workspace"
)

type tabPositionSnapshot struct {
	tab *EditorTab
	pos docstore.SessionTab
	seq uint64
}

type outlinePosition struct {
	cursor       int
	scrollY      float64
	followCursor bool
}

// 编辑、跳转时跟随光标，单独滚动时用视口上方的阅读位置。大纲和顶栏共用此行号。
func (tab *EditorTab) outlineLine() int {
	ed := tab.Editor
	pos := &tab.outlinePos
	y, height, cursor := ed.ScrollY(), ed.ViewportHeight(), ed.Cursor()
	if cursor != pos.cursor {
		pos.followCursor = true
	} else if y != pos.scrollY {
		pos.followCursor = false
	}
	pos.cursor, pos.scrollY = cursor, y
	n := ed.Buffer.LineCount()
	// 文档全部可见时没有滚动阅读位置，布局收敛产生的位移也不应改变当前章节。
	if height <= 0 || ed.LineTop(n) <= height {
		return ed.CursorPos().Line
	}
	if pos.followCursor {
		line := ed.CursorPos().Line
		if ed.LineTop(line) < y+height && ed.LineTop(line+1) > y {
			return line
		}
	}
	if y <= 0 {
		return 0
	}
	if y+height >= ed.LineTop(n)-1 {
		return n - 1
	}
	// 避开悬浮顶栏，使用实际行高以兼容软换行、图片和代码块。
	target := y + min(128, height*0.2)
	return min(n-1, sort.Search(n, func(i int) bool { return ed.LineTop(i+1) > target }))
}

func sameReadingPos(a, b docstore.SessionTab) bool {
	if a.HasPDFPos || b.HasPDFPos {
		return a.HasPDFPos == b.HasPDFPos &&
			a.PDFPage == b.PDFPage &&
			math.Abs(a.PDFPageOffset-b.PDFPageOffset) < 0.005
	}
	return a.TopLine == b.TopLine &&
		math.Abs(a.LineOffset-b.LineOffset) < 1e-4 &&
		math.Abs(a.ScrollY-b.ScrollY) < 0.5
}

// readingPosition 同时供标签页会话和按文件续读使用。尚未布局的后台标签保留原目标。
func (tab *EditorTab) readingPosition() docstore.SessionTab {
	if tab == nil || tab.Host == nil {
		return docstore.SessionTab{}
	}
	pos := docstore.SessionTab{Path: tab.Host.State().Path}
	if pos.Path == "" {
		return pos
	}
	if tab.IsPDF {
		pos.PDFPage, pos.PDFPageOffset, pos.HasPDFPos = tab.PDF.SnapshotPosition()
		return pos
	}
	if tab.restoreScrollFrames > 0 {
		saved := tab.pendingRestore
		saved.Path = pos.Path
		return saved
	}
	ed := tab.Editor
	if ed == nil || ed.Buffer == nil {
		return pos
	}
	pos.ScrollY = ed.ScrollY()
	if pos.ScrollY > 0 && ed.ViewportHeight() > 0 {
		// 记录顶部逻辑行与行内比例，窗口宽度、字号或换行变化后仍能找到原文。
		n := ed.Buffer.LineCount()
		line := sort.Search(n, func(i int) bool { return ed.LineTop(i+1) > pos.ScrollY })
		if line < n {
			top := ed.LineTop(line)
			if height := ed.LineTop(line+1) - top; height > 0 {
				pos.TopLine = line + 1
				pos.LineOffset = (pos.ScrollY - top) / height
			}
		}
	}
	return pos
}

func (w *WindowController) observeTabReadingPosition(tab *EditorTab) {
	if tab == nil || tab.Host == nil {
		return
	}
	if tab.IsPDF {
		if tab.PDF == nil || tab.PDF.PendingJumpPage >= 0 {
			return
		}
		if tab.pdfRestorePending {
			tab.pdfRestorePending = false
			if pos := tab.readingPosition(); pos.HasPDFPos {
				tab.lastReadingPos = pos
			}
			return
		}
	} else if tab.restoreScrollFrames > 0 {
		return
	}
	pos := tab.readingPosition()
	key := docstore.ReadingPathKey(pos.Path)
	if key == "" || (tab.IsPDF && !pos.HasPDFPos) {
		return
	}
	if docstore.ReadingPathKey(tab.lastReadingPos.Path) != key {
		tab.lastReadingPos = pos
		if !pos.AtStart() {
			w.readingPosSeq++
			tab.readingPosSeq = w.readingPosSeq
		} else {
			tab.readingPosSeq = 0
		}
		return
	}
	if !sameReadingPos(tab.lastReadingPos, pos) {
		tab.lastReadingPos = pos
		w.readingPosSeq++
		tab.readingPosSeq = w.readingPosSeq
	}
}

func (w *WindowController) observeVisibleTabPositions() {
	for i, pane := range w.Panes {
		if pane == nil || (i > 0 && w.SplitMode == SplitNone) {
			continue
		}
		w.observeTabReadingPosition(pane.activeTab())
	}
}

func (w *WindowController) captureTabPosition(tab *EditorTab) tabPositionSnapshot {
	if tab == nil || tab.Host == nil {
		return tabPositionSnapshot{}
	}
	key := docstore.ReadingPathKey(tab.readingPosition().Path)
	if key != "" {
		// 先观测其他同路径标签，确保当前标签尚未渲染的程序化滚动在同序竞争中胜出。
		for _, pane := range w.Panes {
			if pane == nil {
				continue
			}
			for _, other := range pane.Tabs {
				if other != nil && other != tab && other.Host != nil && docstore.ReadingPathKey(other.Host.State().Path) == key {
					w.observeTabReadingPosition(other)
				}
			}
		}
	}
	w.observeTabReadingPosition(tab)
	return tabPositionSnapshot{tab: tab, pos: tab.readingPosition(), seq: tab.readingPosSeq}
}

func (w *WindowController) rememberTabPositionOnLeave(snap tabPositionSnapshot) {
	key := docstore.ReadingPathKey(snap.pos.Path)
	if key == "" {
		return
	}
	hasOther := false
	otherNonStart := false
	var maxOtherSeq uint64
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, other := range pane.Tabs {
			if other == nil || other == snap.tab || other.Host == nil {
				continue
			}
			if docstore.ReadingPathKey(other.Host.State().Path) != key {
				continue
			}
			hasOther = true
			if !other.readingPosition().AtStart() {
				otherNonStart = true
			}
			if other.readingPosSeq > maxOtherSeq {
				maxOtherSeq = other.readingPosSeq
			}
		}
	}
	if hasOther {
		if snap.pos.AtStart() && (otherNonStart || snap.seq == 0) {
			return
		}
		if maxOtherSeq > snap.seq {
			return
		}
	}
	w.rememberReadingPosition(snap.pos)
}

func (w *WindowController) rememberReadingPosition(pos docstore.SessionTab) {
	if pos.Path == "" || (workspace.IsPDFFile(pos.Path) && !pos.HasPDFPos) {
		return
	}
	w.readingHistory.Remember(pos)
	// 回到文首后同时清除旧版阅读架的续读位置，避免下次打开被旧进度带回。
	if pos.AtStart() {
		cfg := w.currentConfig()
		if _, item := cfg.FindReadingShelfItem(pos.Path); item != nil && (item.Progress != 0 || item.ScrollY != 0 || item.Page > 1 || item.PageOffset != 0) {
			w.lastTrackedScrollPath = ""
			w.updateConfigLive(func(c *config.Config) { c.ResetReadingProgress(pos.Path) })
		}
	}
}

// sessionForSave 保留分屏各自的位置。同一文件在两侧打开时，独立重开优先使用活动窗格。
func (w *WindowController) sessionForSave() docstore.SessionSnapshot {
	snap := w.SnapshotSession()
	activePaths := make(map[string]bool)
	if snap.ActivePane >= 0 && snap.ActivePane < len(snap.Panes) {
		for _, pos := range snap.Panes[snap.ActivePane].Tabs {
			if key := docstore.ReadingPathKey(pos.Path); key != "" {
				activePaths[key] = true
			}
		}
	}
	for pi, pane := range snap.Panes {
		for _, pos := range pane.Tabs {
			if pi != snap.ActivePane {
				if key := docstore.ReadingPathKey(pos.Path); key != "" && activePaths[key] {
					continue
				}
			}
			w.rememberReadingPosition(pos)
		}
	}
	return snap
}

func (w *WindowController) restoreReadingPosition(tab *EditorTab) {
	if tab == nil || tab.Host == nil {
		return
	}
	path := tab.Host.State().Path
	if path == "" {
		return
	}
	pos, ok := w.readingHistory.Lookup(path)
	if !ok {
		// 兼容升级前保存在阅读架中的进度，含仅保存了百分比的早期记录。
		cfg := w.currentConfig()
		_, item := cfg.FindReadingShelfItem(path)
		if item == nil {
			return
		}
		pos = docstore.SessionTab{
			Path: path, ScrollY: item.ScrollY, HasPDFPos: item.Page > 0,
			PDFPage: max(0, item.Page-1), PDFPageOffset: item.PageOffset,
		}
		if !tab.IsPDF && pos.ScrollY == 0 && item.Progress > 0 {
			pos.TopLine = 1 + int(math.Round(float64(tab.Editor.Buffer.LineCount()-1)*float64(item.Progress)/100))
		}
	}
	tab.restorePosition(pos)
}

func (tab *EditorTab) restorePosition(pos docstore.SessionTab) {
	if pos.Path == "" && tab.Host != nil {
		pos.Path = tab.Host.State().Path
	}
	tab.lastReadingPos = pos
	tab.readingPosSeq = 0
	tab.pdfRestorePending = tab.IsPDF && (pos.HasPDFPos || pos.PDFPage > 0)
	if tab.IsPDF {
		if pos.HasPDFPos || pos.PDFPage > 0 {
			tab.PDF.RestorePosition(pos.PDFPage, pos.PDFPageOffset)
		}
		return
	}
	tab.restoreScrollFrames = 0
	tab.Editor.SetScrollY(max(0, pos.ScrollY))
	if pos.ScrollY > 0 || pos.TopLine > 0 {
		tab.pendingRestore = pos
		tab.restoreScrollFrames = 3
		tab.lastTypewriterLine = tab.Editor.CursorPos().Line
	}
}

// restoreEditorScroll 在首次布局、长文档渐进挂载和软换行测量后校准位置。
func (tab *EditorTab) restoreEditorScroll() {
	pos := tab.pendingRestore
	ed := tab.Editor
	y := pos.ScrollY
	if pos.TopLine > 0 && ed.ViewportHeight() > 0 {
		line := min(pos.TopLine, ed.Buffer.LineCount()) - 1
		top := ed.LineTop(line)
		y = top + (ed.LineTop(line+1)-top)*min(1, max(0, pos.LineOffset))
	}
	ed.SetScrollY(y)
	tab.restoreScrollFrames--
	if tab.restoreScrollFrames == 0 {
		tab.lastReadingPos = tab.readingPosition()
	}
}
