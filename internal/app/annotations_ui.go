package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/annotbar"
	"github.com/Liubruh/mdMygo/internal/colorpicker"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/notepopover"
	"github.com/Liubruh/mdMygo/internal/search"
	"github.com/Liubruh/mdMygo/internal/sidebar"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type annTabMatchKey struct{}

func (w *WindowController) resolveRightDrawerDir() (isBacklinks bool, curTab string, dir float32) {
	isBacklinks = w.RightDrawerTab == "backlinks"
	curTab = "notes"
	if isBacklinks {
		curTab = "backlinks"
	}
	if w.lastRightDrawerTab != "" && w.lastRightDrawerTab != curTab {
		if curTab == "backlinks" {
			w.rightDrawerDir = 1
		} else {
			w.rightDrawerDir = -1
		}
	}
	if w.rightDrawerDir == 0 {
		w.rightDrawerDir = 1
	}
	w.lastRightDrawerTab = curTab
	return isBacklinks, curTab, w.rightDrawerDir
}

func renderRightDrawerMainTabs(
	c *ui.Context, keyPrefix string, _ float32, glass bool,
	_, _, _, _ ui.Color,
	notesCount, backlinksCount int, isBacklinks bool, onSelect func(tab string),
) {
	sidebar.RenderCompactTabTrack(c, keyPrefix, annTabMatchKey{}, glass, []sidebar.CompactTab{
		{
			ID:      "notes",
			Label:   i18n.T("批注", "Notes"),
			Tooltip: i18n.Tf("批注 (%d)", "Notes (%d)", notesCount),
			Icon:    icons.BenchoMessage,
			Count:   notesCount,
			Active:  !isBacklinks,
			OnClick: func() {
				if onSelect != nil {
					onSelect("notes")
				}
			},
		},
		{
			ID:      "backlinks",
			Label:   i18n.T("反向链接", "Backlinks"),
			Tooltip: i18n.Tf("反向链接 (%d)", "Backlinks (%d)", backlinksCount),
			Icon:    icons.BenchoLink,
			Count:   backlinksCount,
			Active:  isBacklinks,
			OnClick: func() {
				if onSelect != nil {
					onSelect("backlinks")
				}
			},
		},
	})
}

func renderDrawerEmptyState(c *ui.Context, ic *ui.SVG, title string, fs float32, col ui.Color) {
	ui.Column(c).Grow(1).FillWidth().Center().Padding(28).Gap(8).Children(func() {
		ui.Icon(c, ic).FontSize(26).TextColor(col.Alpha(0.55))
		ui.Text(c, title).FontSize(fs).TextColor(col)
	})
}

func renderDrawerBacklinksList(
	c *ui.Context, scrollKey, rowKeyPrefix string, fs float32,
	line, hoverBg, faintText ui.Color,
	backlinks []search.WorkspaceMatch, onJump func(search.WorkspaceMatch),
) {
	t := c.Theme()
	ui.Scroll(c.Key(scrollKey)).Grow(1).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(0).Children(func() {
			for i, item := range backlinks {
				m := item
				bRow := ui.Column(c.Key(fmt.Sprintf("%s-%d", rowKeyPrefix, i))).FillWidth().
					Padding(10, 14).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(line).Cursor(ui.CursorPointer)
				if bRow.Hovered() {
					bRow.Background(hoverBg)
				}
				bRow.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Icon(c, icons.BenchoLink).FontSize(fs - 0.5).TextColor(t.Accent)
						ui.Text(c, m.RelPath).FontSize(fs - 0.2).Bold().TextColor(t.Accent).SingleLine().Grow(1)
						ui.Text(c, fmt.Sprintf("L%d", m.Line)).FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").TextColor(faintText).
							Padding(1, 5).Radius(999).Background(t.Border.Alpha(0.35)).Shrink(0)
					})
					ui.Text(c, strings.TrimSpace(m.LineText)).FontSize(fs - 0.8).TextColor(t.TextMuted).SingleLine()
				})
				if bRow.Clicked() && onJump != nil {
					onJump(m)
				}
			}
		})
	})
}

// ==================== 论文高亮与富文本 Markdown 批注系统 ====================

// ensureTabAnnotationsLoaded 确保当前标签页已加载磁盘伴生批注，并在正文变动后自动校正偏移/行号。
func (w *WindowController) ensureTabAnnotationsLoaded(tab *EditorTab) {
	if tab == nil || tab.Host == nil {
		return
	}
	docPath := tab.Host.State().Path
	if docPath != "" && !sameFilePathClean(docPath, tab.NotesLoadedPath) {
		if w.window() == nil {
			notes, err := annotations.Load(docPath)
			if err == nil {
				tab.Notes = notes
			} else {
				tab.Notes = nil
			}
			tab.NotesLoadedPath = docPath
			tab.NotesHistory = nil
			tab.NotesLoading = false
			tab.NotesSavePending = false
			tab.NotesLoadGen++
			tab.NotesRev++
			tab.NotesReconcileVer = 0
		} else {
			tab.NotesLoadedPath = docPath
			tab.NotesHistory = nil
			tab.Notes = nil
			tab.NotesLoading = true
			tab.NotesSavePending = false
			tab.NotesLoadGen++
			loadGen := tab.NotesLoadGen
			tab.NotesRev++
			tab.NotesReconcileVer = 0
			go func(targetTab *EditorTab, p string, gen uint64) {
				defer func() { _ = recover() }()
				notes, err := annotations.Load(p)
				w.runOnUI(func() {
					if targetTab == nil || targetTab.Host == nil {
						return
					}
					if targetTab.NotesLoadGen != gen || !sameFilePathClean(targetTab.Host.State().Path, p) {
						return
					}
					targetTab.NotesLoading = false
					if err == nil && len(notes) > 0 {
						if len(targetTab.Notes) == 0 {
							targetTab.Notes = notes
						} else {
							seen := make(map[string]bool, len(targetTab.Notes))
							for _, cur := range targetTab.Notes {
								seen[cur.ID] = true
							}
							merged := append([]annotations.Note(nil), targetTab.Notes...)
							for _, loaded := range notes {
								if !seen[loaded.ID] {
									merged = append(merged, loaded)
								}
							}
							annotations.SortNotes(merged)
							targetTab.Notes = merged
						}
						targetTab.NotesHistory = nil
						targetTab.NotesRev++
						targetTab.NotesReconcileVer = 0
					}
					if targetTab.NotesSavePending {
						targetTab.NotesSavePending = false
						w.saveTabAnnotations(targetTab)
					}
				})
			}(tab, docPath, loadGen)
		}
	}
	if tab.Editor != nil && tab.Editor.Buffer != nil && len(tab.Notes) > 0 {
		ver := tab.Editor.Buffer.Version()
		if ver != tab.NotesReconcileVer {
			tab.NotesReconcileVer = ver
			if annotations.Reconcile(tab.Notes, tab.Editor.Buffer.String()) {
				tab.NotesRev++
			}
		}
	}
}

func (w *WindowController) saveTabAnnotations(tab *EditorTab) {
	if tab == nil {
		return
	}
	annotations.SortNotes(tab.Notes)
	tab.NotesRev++
	if tab.Host == nil {
		return
	}
	docPath := tab.Host.State().Path
	if docPath == "" {
		return
	}
	tab.NotesLoadedPath = docPath
	if w.window() != nil && tab.NotesLoading {
		tab.NotesSavePending = true
		return
	}
	notesCopy := make([]annotations.Note, len(tab.Notes))
	copy(notesCopy, tab.Notes)
	if w.window() == nil {
		_ = annotations.Save(docPath, notesCopy)
		return
	}
	go func(p string, list []annotations.Note) {
		_ = annotations.Save(p, list)
	}(docPath, notesCopy)
}

// ToggleShowAnnotations 一键隐藏或显示全部论文高亮、公式/代码评价按钮与右侧批注栏（Ctrl+Alt+H）。
func (w *WindowController) ToggleShowAnnotations() {
	w.updateConfig(func(c *config.Config) {
		c.ShowAnnotations = !c.ShowAnnotations
	})
	if w.currentConfig().ShowAnnotations {
		w.notify(i18n.T("已显示论文高亮与注释", "Highlights & Annotations Shown"), i18n.T("按 Ctrl+Alt+H 可随时一键隐藏", "Press Ctrl+Alt+H to hide anytime"), "info")
	} else {
		w.commitActiveAnnotationEdit()
		w.notify(i18n.T("已一键隐藏全部注释与高亮", "All Highlights & Annotations Hidden"), i18n.T("按 Ctrl+Alt+H 或点击底栏按钮可随时恢复", "Press Ctrl+Alt+H or click status bar button to restore"), "info")
	}
}

// ToggleAnnotationPanel 展开或收起右侧批注抽屉（若当前处于隐藏注释或禅模式状态则自动先恢复显示）。
func (w *WindowController) ToggleAnnotationPanel() {
	cfg := w.currentConfig()
	if !cfg.ShowAnnotations || cfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
		w.AnnotationPanelOpen = true
		return
	}
	w.AnnotationPanelOpen = !w.AnnotationPanelOpen
	if !w.AnnotationPanelOpen {
		w.commitActiveAnnotationEdit()
	}
}

func (w *WindowController) ensureNotesHistory(tab *EditorTab) *annotations.History {
	if tab == nil {
		return nil
	}
	if tab.NotesHistory == nil {
		tab.NotesHistory = annotations.NewHistory()
	}
	return tab.NotesHistory
}

func (w *WindowController) tabBufVer(tab *EditorTab) uint64 {
	if tab != nil && tab.Editor != nil && tab.Editor.Buffer != nil {
		return tab.Editor.Buffer.Version()
	}
	return 0
}

func (w *WindowController) pushAnnotationUndo(tab *EditorTab) {
	if tab == nil {
		return
	}
	w.ensureNotesHistory(tab).Push(tab.Notes, w.tabBufVer(tab))
}

func (w *WindowController) canUndoAnnotation(tab *EditorTab) bool {
	if tab == nil || tab.NotesHistory == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return false
	}
	return tab.NotesHistory.ShouldUndo(tab.Editor.Buffer.Version(), tab.Editor.Buffer.CanUndo())
}

func (w *WindowController) canRedoAnnotation(tab *EditorTab) bool {
	if tab == nil || tab.NotesHistory == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return false
	}
	return tab.NotesHistory.ShouldRedo(tab.Editor.Buffer.Version(), tab.Editor.Buffer.CanRedo())
}

// UndoAnnotation 撤销最近一次 Markdown 批注变更（创建/样式/颜色/删除/正文编辑）。
func (w *WindowController) UndoAnnotation(tab *EditorTab) bool {
	if tab == nil || tab.NotesHistory == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return false
	}
	if w.mdNotePopEditingID != "" && w.mdNotePopTabID == tab.ID {
		w.commitMarkdownPopoverNoteEdit()
	}
	if w.EditingAnnotationID != "" && tab == w.activeTab() {
		w.commitAnnotationEditForTab(tab)
	}
	prev, ok := tab.NotesHistory.Undo(tab.Notes, tab.Editor.Buffer.Version(), tab.Editor.Buffer.CanUndo())
	if !ok {
		return false
	}
	w.closeMarkdownNotePopoverNoCommit()
	w.mdNoteRT.Clear()
	w.mdNoteOrigBody = ""
	w.EditingAnnotationID = ""
	w.EditingAnnotationBlock = -1
	w.NoteEditor = nil
	w.NoteEditorNeedFocus = false
	tab.Notes = prev
	tab.NotesReconcileVer = 0
	if w.ActiveAnnotationID != "" && w.findNoteByID(tab, w.ActiveAnnotationID) == nil {
		w.ActiveAnnotationID = ""
	}
	w.saveTabAnnotations(tab)
	return true
}

// RedoAnnotation 重做最近一次撤销的 Markdown 批注变更。
func (w *WindowController) RedoAnnotation(tab *EditorTab) bool {
	if tab == nil || tab.NotesHistory == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return false
	}
	if w.mdNotePopEditingID != "" && w.mdNotePopTabID == tab.ID {
		w.commitMarkdownPopoverNoteEdit()
	}
	if w.EditingAnnotationID != "" && tab == w.activeTab() {
		w.commitAnnotationEditForTab(tab)
	}
	next, ok := tab.NotesHistory.Redo(tab.Notes, tab.Editor.Buffer.Version(), tab.Editor.Buffer.CanRedo())
	if !ok {
		return false
	}
	w.closeMarkdownNotePopoverNoCommit()
	w.mdNoteRT.Clear()
	w.mdNoteOrigBody = ""
	w.EditingAnnotationID = ""
	w.EditingAnnotationBlock = -1
	w.NoteEditor = nil
	w.NoteEditorNeedFocus = false
	tab.Notes = next
	tab.NotesReconcileVer = 0
	if w.ActiveAnnotationID != "" && w.findNoteByID(tab, w.ActiveAnnotationID) == nil {
		w.ActiveAnnotationID = ""
	}
	w.saveTabAnnotations(tab)
	return true
}

// AnnotateCurrentSelectionOrParagraph 对当前选中文字（或光标所在段落/公式/代码块）添加高亮并打开批注编辑器（Ctrl+Alt+M）。
func (w *WindowController) AnnotateCurrentSelectionOrParagraph(colorName string, openEditor bool) *annotations.Note {
	return w.AnnotateSelectionWithStyle(colorName, annotations.StyleHighlight, openEditor)
}

// AnnotateSelectionWithStyle 按指定颜色与文本标记样式（高亮/下划线/波浪线/删除线）批注当前选区或段落，自动对同一区间去重。
func (w *WindowController) AnnotateSelectionWithStyle(colorName, style string, openEditor bool) *annotations.Note {
	tab := w.activeTab()
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return nil
	}
	w.ensureTabAnnotationsLoaded(tab)
	if curCfg := w.currentConfig(); !curCfg.ShowAnnotations || curCfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
	}

	b := tab.Editor.Buffer

	// 优先检测是否正在代码块内部划选代码片段，或正在数学公式浮层内划选子公式
	if tab.LiveUI != nil {
		if tab.LiveUI.CodeLine >= 0 {
			if sess := tab.LiveUI.CodeSessions[tab.LiveUI.CodeLine]; sess != nil && sess.State != nil && sess.State.Buffer != nil {
				if csels := sess.State.Selections(); len(csels) > 0 && csels[0].End() > csels[0].Start() {
					snip := strings.TrimSpace(sess.State.Buffer.Slice(csels[0].Start(), csels[0].End()))
					if snip != "" {
						return w.AnnotateBlock(tab, annotations.TargetCode, tab.LiveUI.CodeLine, snip)
					}
				}
			}
		}
		if tab.LiveUI.MathLine >= 0 {
			mathQuote := strings.TrimSpace(tab.LiveUI.MathDraft)
			if tab.LiveUI.MathEditor != nil && tab.LiveUI.MathEditor.Buffer != nil {
				if msels := tab.LiveUI.MathEditor.Selections(); len(msels) > 0 && msels[0].End() > msels[0].Start() {
					if sub := strings.TrimSpace(tab.LiveUI.MathEditor.Buffer.Slice(msels[0].Start(), msels[0].End())); sub != "" {
						mathQuote = sub
					}
				}
			}
			line := tab.LiveUI.MathLine
			livepreview.CommitMathEditor(b, tab.LiveUI, func() { w.syncTabBufferToHost(tab) })
			return w.AnnotateBlock(tab, annotations.TargetMath, line, mathQuote)
		}
	}

	sels := tab.Editor.Selections()
	var startOff, endOff int
	var lineIdx, endLine int
	kind := annotations.TargetText
	quote := ""

	if len(sels) > 0 && sels[0].End() > sels[0].Start() {
		startOff, endOff = livepreview.TrimSelectionForAnnotationQuote(b, sels[0].Start(), sels[0].End())
		p1 := b.Pos(startOff)
		p2 := b.Pos(endOff)
		lineIdx = p1.Line
		endLine = p2.Line
		quote = b.Slice(startOff, endOff)
	} else {
		pos := tab.Editor.CursorPos()
		lineIdx = pos.Line
		endLine = pos.Line
		// 若光标正好落在块级数学公式或围栏代码块上，直接以公式/代码评价锚定
		if mFirst, mLast, ok := livepreview.DisplayMathSpanAt(b, lineIdx); ok {
			kind = annotations.TargetMath
			lineIdx = mFirst
			endLine = mLast
			var parts []string
			for ln := mFirst; ln <= mLast; ln++ {
				t := strings.TrimSpace(strings.TrimRight(b.Line(ln), "\r"))
				if t != "$$" {
					parts = append(parts, strings.Trim(t, "$"))
				}
			}
			quote = strings.TrimSpace(strings.Join(parts, "\n"))
		} else {
			lineRaw := strings.TrimRight(b.Line(lineIdx), "\r")
			startOff = b.Offset(editor.Pos{Line: lineIdx, Col: 0})
			endOff = startOff + len(lineRaw)
			startOff, endOff = livepreview.TrimSelectionForAnnotationQuote(b, startOff, endOff)
			p1 := b.Pos(startOff)
			p2 := b.Pos(endOff)
			lineIdx = p1.Line
			endLine = p2.Line
			quote = b.Slice(startOff, endOff)
		}
	}

	if strings.TrimSpace(quote) == "" && kind == annotations.TargetText {
		w.notify(i18n.T("请先选中段落文字或将光标移至非空行", "Select Text or Place Cursor on a Non-Empty Line"), i18n.T("也可直接点击公式或代码块右上角的评论图标", "Or click the comment icon on a math/code block"), "info")
		return nil
	}

	normColor := annotations.NormalizeColor(colorName)
	normStyle := annotations.NormalizeStyle(style)

	// 同一文本区间去重：避免重复批注生成多条相同卡片，改为原位更新颜色/样式并聚焦
	if kind == annotations.TargetText {
		for i := range tab.Notes {
			ex := &tab.Notes[i]
			if ex.Kind != annotations.TargetText {
				continue
			}
			var sameSpan bool
			if ex.EndOffset > ex.StartOffset && endOff > startOff {
				sameSpan = ex.StartOffset == startOff && ex.EndOffset == endOff
			} else {
				sameSpan = ex.Line == lineIdx && ex.EndLine == endLine && ex.Quote == quote
			}
			if sameSpan {
				if ex.Color != normColor || annotations.NormalizeStyle(ex.Style) != normStyle {
					w.flushEditingOrigBodyUndo(tab, ex.ID)
					w.pushAnnotationUndo(tab)
					ex.Color = normColor
					ex.Style = normStyle
					ex.UpdatedAt = time.Now()
					w.saveTabAnnotations(tab)
				}
				w.ActiveAnnotationID = ex.ID
				if openEditor {
					w.AnnotationPanelOpen = true
					w.AnnotationScrollPending = true
					w.beginEditAnnotation(*ex)
				}
				return ex
			}
		}
	}

	now := time.Now()
	note := annotations.Note{
		ID:          annotations.NewID(),
		Kind:        kind,
		Style:       normStyle,
		Color:       normColor,
		Line:        lineIdx,
		EndLine:     endLine,
		StartOffset: startOff,
		EndOffset:   endOff,
		Quote:       quote,
		Body:        "",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if openEditor {
		w.closeMarkdownNotePopover()
		w.commitActiveAnnotationEdit()
	}
	w.pushAnnotationUndo(tab)
	tab.Notes = append(tab.Notes, note)
	w.saveTabAnnotations(tab)
	w.ActiveAnnotationID = note.ID
	if openEditor {
		w.AnnotationPanelOpen = true
		w.AnnotationScrollPending = true
		w.beginEditAnnotation(note)
	}
	return &tab.Notes[len(tab.Notes)-1]
}

// AnnotateBlock 为指定的数学公式（$$...$$）或代码块（``` / Mermaid）创建一条新的评价注释并打开编辑器。
func (w *WindowController) AnnotateBlock(tab *EditorTab, kind annotations.TargetKind, line int, quote string) *annotations.Note {
	if tab == nil {
		tab = w.activeTab()
	}
	if tab == nil {
		return nil
	}
	w.ensureTabAnnotationsLoaded(tab)
	if curCfg := w.currentConfig(); !curCfg.ShowAnnotations || curCfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
	}
	now := time.Now()
	defaultColor := annotations.ColorBlue
	if kind == annotations.TargetMath {
		defaultColor = annotations.ColorPurple
	}
	note := annotations.Note{
		ID:        annotations.NewID(),
		Kind:      kind,
		Color:     defaultColor,
		Line:      line,
		EndLine:   line,
		Quote:     strings.TrimSpace(quote),
		Body:      "",
		CreatedAt: now,
		UpdatedAt: now,
	}
	w.closeMarkdownNotePopover()
	w.commitActiveAnnotationEdit()
	w.pushAnnotationUndo(tab)
	tab.Notes = append(tab.Notes, note)
	w.saveTabAnnotations(tab)
	w.ActiveAnnotationID = note.ID
	w.AnnotationPanelOpen = true
	w.AnnotationScrollPending = true
	w.beginEditAnnotation(note)
	return &tab.Notes[len(tab.Notes)-1]
}

// SelectAnnotation 打开批注栏并定位选中指定 ID 的批注（若该批注尚未填写正文，则自动进入就地编辑）。
func (w *WindowController) SelectAnnotation(noteID string) {
	w.selectAnnotationInternal(noteID, true)
}

// RevealAnnotationInPanel 打开批注栏并直接滚动定位到指定 ID 的批注内容，不抢占主编辑器当前输入焦点。
func (w *WindowController) RevealAnnotationInPanel(noteID string) {
	w.selectAnnotationInternal(noteID, false)
}

func (w *WindowController) selectAnnotationInternal(noteID string, editIfEmpty bool) {
	if noteID == "" {
		return
	}
	if curCfg := w.currentConfig(); !curCfg.ShowAnnotations || curCfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
	}
	if w.EditingAnnotationID != "" && w.EditingAnnotationID != noteID {
		w.commitActiveAnnotationEdit()
	}
	w.RightDrawerTab = "notes"
	w.ActiveAnnotationID = noteID
	w.AnnotationPanelOpen = true
	w.AnnotationScrollPending = true
	if tab := w.activeTab(); tab != nil {
		w.ensureTabAnnotationsLoaded(tab)
		for _, n := range tab.Notes {
			if n.ID != noteID {
				continue
			}
			// 若当前筛选条件会隐藏目标批注，自动清除冲突筛选，确保目标批注立即可见并滚入视口
			if w.NoteFilterKind != "" && n.Kind != w.NoteFilterKind {
				w.NoteFilterKind = ""
			}
			if w.NoteFilterColor != "" && annotations.NormalizeColor(n.Color) != w.NoteFilterColor {
				w.NoteFilterColor = ""
			}
			if editIfEmpty && strings.TrimSpace(n.Body) == "" {
				w.beginEditAnnotation(n)
			}
			break
		}
		tab.NotesRev++
	}
}

// findExactTextAnnotationAtOffset 查找精确覆盖指定字节偏移的正文文本批注（重叠时取范围最窄者）。
func (w *WindowController) findExactTextAnnotationAtOffset(tab *EditorTab, off int) *annotations.Note {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return nil
	}
	w.ensureTabAnnotationsLoaded(tab)
	var best *annotations.Note
	bestSpan := -1
	for i := range tab.Notes {
		n := &tab.Notes[i]
		if n.Kind != annotations.TargetText || n.EndOffset <= n.StartOffset {
			continue
		}
		if off >= n.StartOffset && off <= n.EndOffset {
			span := n.EndOffset - n.StartOffset
			if best == nil || span < bestSpan {
				best = n
				bestSpan = span
			}
		}
	}
	return best
}

// findAnnotationAtOffset 查找文档中指定字节偏移（优先精确命中高亮区间，其次命中同段落/同行标注）对应的批注。
func (w *WindowController) findAnnotationAtOffset(tab *EditorTab, off int) *annotations.Note {
	if exact := w.findExactTextAnnotationAtOffset(tab, off); exact != nil {
		return exact
	}
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return nil
	}
	w.ensureTabAnnotationsLoaded(tab)
	if len(tab.Notes) == 0 {
		return nil
	}
	// 2. 次优匹配点击所在行的段落标注（支持点击已标注段落的任意位置直接跳转对应批注）
	pos := tab.Editor.Buffer.Pos(off)
	for i := range tab.Notes {
		n := &tab.Notes[i]
		if n.Kind != annotations.TargetText {
			continue
		}
		endLine := n.EndLine
		if endLine < n.Line {
			endLine = n.Line
		}
		if pos.Line >= n.Line && pos.Line <= endLine {
			return n
		}
	}
	// 3. 兜底匹配落在同一行的公式或代码块标注
	for i := range tab.Notes {
		n := &tab.Notes[i]
		endLine := n.EndLine
		if endLine < n.Line {
			endLine = n.Line
		}
		if pos.Line >= n.Line && pos.Line <= endLine {
			return n
		}
	}
	return nil
}

func (w *WindowController) beginEditAnnotation(n annotations.Note) {
	w.beginEditAnnotationAtLine(n, -1, false)
}

func (w *WindowController) beginEditAnnotationBlock(n annotations.Note, blockIdx int) {
	if blockIdx < 0 {
		w.beginEditAnnotationAtLine(n, -1, false)
		return
	}
	blocks := livepreview.SplitNoteBlocks(n.Body)
	if blockIdx >= len(blocks) {
		blockIdx = len(blocks) - 1
	}
	targetLine := 0
	if blockIdx > 0 {
		prefix := livepreview.JoinNoteBlocks(blocks[:blockIdx])
		targetLine = strings.Count(prefix, "\n") + 2
	}
	w.beginEditAnnotationAtLine(n, targetLine, blocks[blockIdx].Kind == livepreview.NoteBlockMath)
}

func (w *WindowController) beginEditAnnotationAtLine(n annotations.Note, targetLine int, openMath bool) {
	w.closeMarkdownNotePopover()
	w.commitActiveAnnotationEdit()
	if tab := w.activeTab(); tab != nil {
		if latest := w.findNoteByID(tab, n.ID); latest != nil {
			n = *latest
		}
	}
	w.EditingAnnotationID = n.ID
	w.EditingAnnotationBlock = 0
	w.ActiveAnnotationID = n.ID
	w.NoteEditPrefix = ""
	w.NoteEditSuffix = ""
	w.mdNoteOrigBody = n.Body

	body := ensureTrailingNoteLine(n.Body, targetLine)

	w.mdNoteRT.ResetForEdit(n.ID)
	w.NoteEditor = newNoteEditorStateAt(
		body,
		i18n.T("写下想法，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Write a note (supports Markdown / $math$ / Ctrl+V image)…"),
		targetLine,
		openMath,
		&w.mdNoteRT,
	)
	w.NoteEditorNeedFocus = true
}

func (w *WindowController) assembleEditedNoteBody(currentDraft string) string {
	return notepopover.AssembleBody(w.NoteEditPrefix, currentDraft, w.NoteEditSuffix)
}

func (w *WindowController) commitActiveAnnotationEdit() {
	if w.pdfEditingAnnID != "" {
		w.commitPDFNoteEdit(w.activeTab())
	}
	w.commitAnnotationEditForTab(w.activeTab())
}

func (w *WindowController) commitAnnotationEditForTab(tab *EditorTab) {
	if w.EditingAnnotationID == "" || w.NoteEditor == nil || w.NoteEditor.Buffer == nil {
		w.EditingAnnotationID = ""
		w.EditingAnnotationBlock = -1
		w.NoteEditPrefix = ""
		w.NoteEditSuffix = ""
		return
	}
	w.mdNoteRT.FlushBeforeCommit(w.NoteEditor)
	if tab != nil {
		updatedBody := w.assembleEditedNoteBody(w.NoteEditor.Buffer.String())
		for i := range tab.Notes {
			if tab.Notes[i].ID == w.EditingAnnotationID {
				if updatedBody != w.mdNoteOrigBody {
					prev := annotations.CloneNotes(tab.Notes)
					prev[i].Body = w.mdNoteOrigBody
					w.ensureNotesHistory(tab).Push(prev, w.tabBufVer(tab))
					tab.Notes[i].Body = updatedBody
					tab.Notes[i].UpdatedAt = time.Now()
					w.saveTabAnnotations(tab)
				}
				break
			}
		}
	}
	w.mdNoteRT.Clear()
	w.mdNoteOrigBody = ""
	w.EditingAnnotationID = ""
	w.EditingAnnotationBlock = -1
	w.NoteEditPrefix = ""
	w.NoteEditSuffix = ""
	w.NoteEditor = nil
	w.NoteEditorNeedFocus = false
}

func (w *WindowController) flushEditingOrigBodyUndo(tab *EditorTab, noteID string) {
	if tab == nil || noteID == "" {
		return
	}
	for i := range tab.Notes {
		if tab.Notes[i].ID != noteID {
			continue
		}
		if w.EditingAnnotationID == noteID && tab.Notes[i].Body != w.mdNoteOrigBody {
			prev := annotations.CloneNotes(tab.Notes)
			prev[i].Body = w.mdNoteOrigBody
			w.ensureNotesHistory(tab).Push(prev, w.tabBufVer(tab))
			w.mdNoteOrigBody = tab.Notes[i].Body
		}
		if w.mdNotePopEditingID == noteID && tab.Notes[i].Body != w.mdNotePopOrigBody {
			prev := annotations.CloneNotes(tab.Notes)
			prev[i].Body = w.mdNotePopOrigBody
			w.ensureNotesHistory(tab).Push(prev, w.tabBufVer(tab))
			w.mdNotePopOrigBody = tab.Notes[i].Body
		}
		return
	}
}

// UpdateAnnotationBody 直接更新指定批注的 Markdown 正文并落盘（供编辑器与单元测试调用）。
func (w *WindowController) UpdateAnnotationBody(noteID, body string) bool {
	tab := w.activeTab()
	if tab == nil {
		return false
	}
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	for i := range tab.Notes {
		if tab.Notes[i].ID == noteID {
			if tab.Notes[i].Body != normalized {
				w.flushEditingOrigBodyUndo(tab, noteID)
				w.pushAnnotationUndo(tab)
			}
			tab.Notes[i].Body = normalized
			tab.Notes[i].UpdatedAt = time.Now()
			if w.EditingAnnotationID == noteID && w.NoteEditor != nil && w.NoteEditor.Buffer != nil {
				w.NoteEditPrefix = ""
				w.NoteEditSuffix = ""
				w.EditingAnnotationBlock = 0
				w.mdNoteOrigBody = normalized
				w.NoteEditor.Buffer.EditRemote(editor.Edit{Start: 0, End: w.NoteEditor.Buffer.Len(), Text: normalized})
			}
			if w.mdNotePopEditingID == noteID && w.mdNotePopEditor != nil && w.mdNotePopEditor.Buffer != nil {
				w.mdNotePopOrigBody = normalized
				w.mdNotePopEditor.Buffer.EditRemote(editor.Edit{Start: 0, End: w.mdNotePopEditor.Buffer.Len(), Text: normalized})
			}
			w.saveTabAnnotations(tab)
			return true
		}
	}
	return false
}

func (w *WindowController) setAnnotationColor(tab *EditorTab, noteID, colorName string) {
	if tab == nil {
		return
	}
	norm := annotations.NormalizeColor(colorName)
	for i := range tab.Notes {
		if tab.Notes[i].ID == noteID {
			if tab.Notes[i].Color == norm {
				return
			}
			w.flushEditingOrigBodyUndo(tab, noteID)
			w.pushAnnotationUndo(tab)
			tab.Notes[i].Color = norm
			tab.Notes[i].UpdatedAt = time.Now()
			w.saveTabAnnotations(tab)
			return
		}
	}
}

func (w *WindowController) setAnnotationStyle(tab *EditorTab, noteID, style string) {
	if tab == nil {
		return
	}
	norm := annotations.NormalizeStyle(style)
	for i := range tab.Notes {
		if tab.Notes[i].ID == noteID {
			if annotations.NormalizeStyle(tab.Notes[i].Style) == norm {
				return
			}
			w.flushEditingOrigBodyUndo(tab, noteID)
			w.pushAnnotationUndo(tab)
			tab.Notes[i].Style = norm
			tab.Notes[i].UpdatedAt = time.Now()
			w.saveTabAnnotations(tab)
			return
		}
	}
}

// DeleteAnnotation 删除指定批注并持久化更新。
func (w *WindowController) DeleteAnnotation(noteID string) {
	tab := w.activeTab()
	if tab == nil {
		return
	}
	if w.findNoteByID(tab, noteID) == nil {
		return
	}
	if w.mdNotePopEditingID == noteID && w.mdNotePopEditor != nil && w.mdNotePopEditor.Buffer != nil {
		w.mdNotePopRT.FlushBeforeCommit(w.mdNotePopEditor)
		w.syncMarkdownPopoverDraftLive(tab)
	}
	if w.EditingAnnotationID == noteID && w.NoteEditor != nil && w.NoteEditor.Buffer != nil {
		w.mdNoteRT.FlushBeforeCommit(w.NoteEditor)
		w.syncNoteEditorDraftLive()
	}
	w.flushEditingOrigBodyUndo(tab, noteID)
	w.pushAnnotationUndo(tab)
	if w.mdNotePopAnnID == noteID {
		w.closeMarkdownNotePopoverNoCommit()
	}
	if w.EditingAnnotationID == noteID {
		w.mdNoteRT.Clear()
		w.mdNoteOrigBody = ""
		w.EditingAnnotationID = ""
		w.NoteEditor = nil
	}
	if w.ActiveAnnotationID == noteID {
		w.ActiveAnnotationID = ""
	}
	next := make([]annotations.Note, 0, len(tab.Notes))
	for _, n := range tab.Notes {
		if n.ID != noteID {
			next = append(next, n)
		}
	}
	tab.Notes = next
	w.saveTabAnnotations(tab)
}

func (w *WindowController) jumpToAnnotationTarget(tab *EditorTab, n annotations.Note) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	tab.restoreScrollFrames = 0
	w.ActiveAnnotationID = n.ID
	b := tab.Editor.Buffer
	if n.Kind == annotations.TargetText && n.EndOffset > n.StartOffset && n.EndOffset <= b.Len() {
		tab.Editor.Select(n.StartOffset, n.EndOffset)
	} else {
		ln := n.Line
		if ln < 0 {
			ln = 0
		}
		if ln >= b.LineCount() {
			ln = b.LineCount() - 1
		}
		off := b.Offset(editor.Pos{Line: ln, Col: 0})
		tab.Editor.Select(off, off)
	}
	ln := n.Line
	if ln < 0 {
		ln = 0
	}
	if ln >= b.LineCount() {
		ln = b.LineCount() - 1
	}
	top := tab.Editor.LineTop(ln)
	viewH := tab.lastViewportH
	if viewH <= 100 {
		viewH = 560
	}
	// 将目标高亮段落/公式/代码块精确滚动到视口垂直正中央（45% 位置），而非顶边
	centerOffset := float64(viewH) * 0.45
	if top > centerOffset {
		tab.Editor.SetScrollY(top - centerOffset)
	} else {
		tab.Editor.SetScrollY(0)
	}
	tab.NotesRev++
}

// pasteImageIntoNoteEditor 将剪贴板截图保存至 assets/ 目录并插入当前批注 Markdown 编辑器。
func (w *WindowController) pasteImageIntoNoteEditor(silentIfEmpty bool) bool {
	ok := w.pasteImageInto(w.NoteEditor, &w.NoteEditorNeedFocus, func(d []byte) (string, string, error) { return w.saveImageBytesToAssets(d, "note") }, silentIfEmpty)
	if ok {
		w.syncNoteEditorDraftLive()
	}
	return ok
}

func (w *WindowController) insertLocalImageIntoNoteEditor() {
	baseDir := ""
	if w.Host != nil && w.Host.State().Path != "" {
		baseDir = filepath.Dir(w.Host.State().Path)
	}
	w.pickImageInto(w.NoteEditor, &w.NoteEditorNeedFocus, baseDir, w.syncNoteEditorDraftLive)
}

func (w *WindowController) saveImageBytesToAssets(data []byte, prefix string) (linkPath, name string, err error) {
	var docPath string
	if w.Host != nil {
		docPath = w.Host.State().Path
	}
	return w.saveImageBytesForPath(docPath, data, prefix)
}

func (w *WindowController) insertTextIntoNoteEditor(snippet string) {
	insertIntoNoteEditor(w.NoteEditor, snippet, &w.NoteEditorNeedFocus)
}

func (w *WindowController) syncNoteEditorDraftLive() {
	if w.EditingAnnotationID == "" || w.NoteEditor == nil || w.NoteEditor.Buffer == nil {
		return
	}
	tab := w.activeTab()
	if tab == nil {
		return
	}
	txt := w.assembleEditedNoteBody(w.NoteEditor.Buffer.String())
	for i := range tab.Notes {
		if tab.Notes[i].ID == w.EditingAnnotationID {
			if tab.Notes[i].Body != txt {
				tab.Notes[i].Body = txt
				tab.Notes[i].UpdatedAt = time.Now()
			}
			break
		}
	}
}

func annotationColorLabel(colName string) string {
	norm := annotations.NormalizeColor(colName)
	if strings.HasPrefix(norm, "#") {
		return norm
	}
	switch norm {
	case annotations.ColorGreen:
		return i18n.T("鼠尾草绿", "Sage Green")
	case annotations.ColorBlue:
		return i18n.T("雾蓝", "Mist Blue")
	case annotations.ColorPink:
		return i18n.T("蔷薇粉", "Rose Pink")
	case annotations.ColorPurple:
		return i18n.T("丁香紫", "Lilac Purple")
	default:
		return i18n.T("琥珀黄", "Amber Yellow")
	}
}

// ExportAnnotationsMarkdown 将当前文档的全部高亮摘录、数学公式与批注导出为独立的 Markdown 读书笔记文件（或复制到剪贴板）。
func (w *WindowController) ExportAnnotationsMarkdown() string {
	tab := w.activeTab()
	if tab == nil {
		return ""
	}
	w.ensureTabAnnotationsLoaded(tab)
	if len(tab.Notes) == 0 {
		w.notify(i18n.T("暂无批注可导出", "No Annotations to Export"), i18n.T("请先对文档段落、公式或代码块添加高亮与批注", "Add highlights or annotations first"), "info")
		return ""
	}
	docTitle := tabBaseName(tab)
	var sb strings.Builder
	fmt.Fprintf(&sb, i18n.T("# %s — 论文精读批注笔记\n\n", "# %s — Reading Notes\n\n"), strings.TrimSuffix(docTitle, filepath.Ext(docTitle)))
	for i, n := range tab.Notes {
		kindStr := i18n.T("段落高亮", "Highlight")
		switch n.Kind {
		case annotations.TargetMath:
			kindStr = i18n.T("数学公式", "Math Formula")
		case annotations.TargetCode:
			kindStr = i18n.T("代码片段", "Code Snippet")
		}
		fmt.Fprintf(&sb, "## %d. %s (L%d · %s)\n\n", i+1, kindStr, n.Line+1, annotationColorLabel(n.Color))
		if q := strings.TrimSpace(n.Quote); q != "" {
			if n.Kind == annotations.TargetMath {
				fmt.Fprintf(&sb, "$$\n%s\n$$\n\n", q)
			} else if n.Kind == annotations.TargetCode {
				fmt.Fprintf(&sb, "```\n%s\n```\n\n", q)
			} else {
				fmt.Fprintf(&sb, "> %s\n\n", strings.ReplaceAll(q, "\n", "\n> "))
			}
		}
		if b := strings.TrimSpace(n.Body); b != "" {
			sb.WriteString(b)
			sb.WriteString("\n\n")
		}
	}
	outMD := sb.String()
	noteCount := len(tab.Notes)
	if tab.Host != nil && tab.Host.State().Path != "" {
		orig := tab.Host.State().Path
		base := strings.TrimSuffix(orig, filepath.Ext(orig))
		outPath := base + i18n.T("-读书笔记.md", "-notes.md")
		if w.window() == nil {
			if err := os.WriteFile(outPath, []byte(outMD), 0o644); err == nil {
				w.notify(i18n.T("已导出 Markdown 读书笔记", "Exported Reading Notes"), filepath.Base(outPath), "success")
				return outMD
			}
		} else {
			go func(dst, content string, cnt int) {
				err := os.WriteFile(dst, []byte(content), 0o644)
				w.runOnUI(func() {
					if err == nil {
						w.notify(i18n.T("已导出 Markdown 读书笔记", "Exported Reading Notes"), filepath.Base(dst), "success")
						return
					}
					mygo.Clipboard.WriteText(content)
					w.notify(i18n.T("已复制读书笔记到剪贴板", "Reading Notes Copied to Clipboard"), i18n.Tf("共整理 %d 条高亮与批注", "Collected %d highlights & annotations", cnt), "success")
				})
			}(outPath, outMD, noteCount)
			return outMD
		}
	}
	mygo.Clipboard.WriteText(outMD)
	w.notify(i18n.T("已复制读书笔记到剪贴板", "Reading Notes Copied to Clipboard"), i18n.Tf("共整理 %d 条高亮与批注", "Collected %d highlights & annotations", noteCount), "success")
	return outMD
}

// renderMarginAnnotationPillsForTab 在正文中含批注的行右侧页边绘制同色系微胶囊锚点（● L14），
// 与右侧批注栏形成直观的双向视觉呼应，点击可立即展开并定位对应批注。
func (w *WindowController) renderMarginAnnotationPillsForTab(c *ui.Context, cfg config.Config, tab *EditorTab, horizPad, viewH float32) {
	if !cfg.ShowAnnotations || tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil || horizPad < 30 {
		return
	}
	w.ensureTabAnnotationsLoaded(tab)
	if len(tab.Notes) == 0 {
		return
	}
	t := c.Theme()
	scrollY := tab.Editor.ScrollY()
	lineCount := tab.Editor.Buffer.LineCount()
	seenLine := make(map[int]bool, len(tab.Notes))

	for _, item := range tab.Notes {
		n := item
		ln := n.Line
		if ln < 0 || ln >= lineCount || seenLine[ln] {
			continue
		}
		seenLine[ln] = true
		y := float32(tab.Editor.LineTop(ln)-scrollY) + 2
		if y < 8 || (viewH > 0 && y > viewH-24) {
			continue
		}
		accent := livepreview.HighlightAccentColor(n.Color)
		isActive := w.ActiveAnnotationID == n.ID
		pill := ui.Row(c.Key("margin-ann-pill-"+n.ID)).
			Absolute().Right(-(horizPad - 6)).Top(y).Height(19).Padding(0, 6).Gap(4).
			Radius(999).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		if isActive || pill.Hovered() {
			pill.Background(accent.Alpha(0.16)).Border(1, accent.Alpha(0.65))
		} else {
			pill.Background(t.Surface).Border(1, t.Border.Alpha(0.85))
		}
		pill.Children(func() {
			ui.Box(c).Size(6, 6).Radius(999).Background(accent)
			txtCol := t.TextMuted
			if isActive || pill.Hovered() {
				txtCol = accent
			}
			ui.Text(c, fmt.Sprintf("L%d", ln+1)).FontSize(10).Bold().TextColor(txtCol)
		})
		if pill.Clicked() {
			w.RightDrawerTab = "notes"
			w.SelectAnnotation(n.ID)
			c.AnimationFrame()
		}
	}
}

// renderSelectionAnnotationBarForTab 当用户在正文中划选文本时，在选区上方弹出极简悬浮荧光笔与「注释」工具条。
// 设计与表格浮动工具栏保持同一套极简语言：32px 轻盈圆角矩形（8px 圆角）、12px 柔雅纸感色点、扁平动作按钮，无双层胶囊套娃。
func (w *WindowController) preferredAnnotationColor() string {
	return annotations.NormalizeColor(w.currentConfig().AnnotationColor)
}

func (w *WindowController) setAnnotationColorPreference(colName string) {
	norm := annotations.NormalizeColor(colName)
	w.updateConfig(func(c *config.Config) {
		c.AnnotationColor = norm
	})
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, t := range pane.Tabs {
			if t != nil && t.IsPDF && t.PDF != nil {
				t.PDF.MarkupColor = norm
			}
		}
	}
}

func (w *WindowController) renderSelectionAnnotationBarForTab(c *ui.Context, cfg config.Config, tab *EditorTab, edBounds ui.Rect, minTop float32) {
	viewW, viewH := edBounds.W, edBounds.H
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	if w.Palette.Open || w.Settings.Open || w.Finding || w.WorkspaceSearchOpen || w.QuickFinderOpen || w.BlockPickerOpen || (w.AI.open && w.AI.target.tab == tab) {
		w.textColorPicker.open = false
		w.annColorPicker.Reset()
		if tab.LiveUI != nil {
			tab.LiveUI.CellFormatBarRect = ui.Rect{}
		}
		return
	}
	if cellEd, ok := canFormatTableCell(tab); ok {
		w.renderTableCellFormatBarForTab(c, cfg, tab, cellEd, edBounds, minTop)
		return
	}
	if tab.LiveUI != nil {
		tab.LiveUI.CellFormatBarRect = ui.Rect{}
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].End() <= sels[0].Start() {
		w.textColorPicker.open = false
		w.annColorPicker.Reset()
		return
	}
	if w.annColorPickerTabID != tab.ID || w.annColorPickerSel != sels[0] {
		w.annColorPicker.Reset()
		w.annColorPickerTabID = tab.ID
		w.annColorPickerSel = sels[0]
	}
	canColor := canChangeTextColor(tab)
	if !cfg.ShowAnnotations && !canColor {
		return
	}
	selText := strings.TrimSpace(tab.Editor.Buffer.Slice(sels[0].Start(), sels[0].End()))
	if selText == "" {
		return
	}
	cr, ok := tab.Editor.Rect(sels[0].Start())
	if !ok && canColor && cfg.EnableLivePreview {
		// 长彩色段落渲染为整行富文本块，编辑器不再提供原始字符的坐标。
		buf := tab.Editor.Buffer
		start := sels[0].Start()
		if _, colored := livepreview.TextColorAt(buf, start); colored {
			cr.Y = float32(tab.Editor.LineTop(buf.Pos(start).Line) - tab.Editor.ScrollY())
			cr.H = float32(cfg.FontSize) * cfg.LineHeight
			ok = true
		}
	}
	if !ok || cr.H <= 0 {
		return
	}
	const barH = float32(32)
	if minTop < 10 {
		minTop = 10
	}
	px := max(12, cr.X)
	py := cr.Y - barH - 8
	if py < minTop {
		py = cr.Y + cr.H + 8
	}

	t := c.Theme()
	copied := c.Now().Before(w.SelBarCopiedUntil)
	if copied {
		c.AnimationFrame()
	}

	activeCol := w.preferredAnnotationColor()
	copyIcon := icons.Copy
	var copyCol *ui.Color
	if copied {
		copyIcon = icons.Check
		okCol := t.Success
		copyCol = &okCol
	}

	extraActions := make([]annotbar.Action, 0, 4)
	if canColor {
		extraActions = append(extraActions, w.textColorAction(c, tab, sels[0]))
	}
	if cfg.ShowAnnotations {
		extraActions = append(extraActions, annotbar.Action{
			Key:   "sel-add-comment",
			Icon:  icons.Comment,
			Label: i18n.T("高亮并添加批注 (Ctrl+Alt+M)", "Highlight & Annotate (Ctrl+Alt+M)"),
			OnClick: func() {
				w.AnnotateSelectionWithStyle(activeCol, annotations.StyleHighlight, true)
				endOff := sels[0].End()
				tab.Editor.Select(endOff, endOff)
				c.AnimationFrame()
			},
		})
	}
	extraActions = append(extraActions, annotbar.Action{
		Key:   "sel-copy-quote",
		Icon:  copyIcon,
		Label: i18n.T("复制摘录", "Copy Quote"),
		Color: copyCol,
		OnClick: func() {
			clipText := selText
			if !tab.IsPDF && w.currentConfig().EnableLivePreview {
				if md := livepreview.CopyMarkdownForSelections(tab.Editor.Buffer, tab.Editor.Selections()); md != "" {
					clipText = md
				}
			}
			c.WriteClipboard(clipText)
			w.SelBarCopiedUntil = c.Now().Add(900 * time.Millisecond)
			c.AnimationFrame()
		},
	})
	if cfg.AI.Enabled {
		extraActions = append(extraActions, annotbar.Action{
			Key:    "sel-ai-assist",
			Icon:   icons.Sparkles,
			Label:  i18n.T("AI 助手：翻译 / 转表格 / 提炼要点 (Ctrl+J)", "AI Assistant: Translate / Table / Key Points (Ctrl+J)"),
			Accent: true,
			OnClick: func() {
				w.OpenAIInline("")
				c.AnimationFrame()
			},
		})
	}
	if viewH > 0 && py+barH > viewH-8 {
		py = max(minTop, viewH-barH-8)
	}
	maxBarW := float32(0)
	if viewW > 24 {
		maxBarW = viewW - 20
	}

	styleActions := make([]annotbar.Action, 0, len(annotbar.AllStyles))
	for _, st := range annotbar.AllStyles {
		s := st
		styleActions = append(styleActions, annotbar.Action{
			Key:   "sel-st-" + s,
			Icon:  annotbar.StyleIcon(s),
			Label: annotbar.StyleLabel(s),
			OnClick: func() {
				w.AnnotateSelectionWithStyle(activeCol, s, false)
				endOff := sels[0].End()
				tab.Editor.Select(endOff, endOff)
				c.AnimationFrame()
			},
		})
	}

	opts := annotbar.Options{
		Key:           "sel-ann-bar",
		Left:          px,
		Top:           py,
		MaxWidth:      maxBarW,
		GlassEffect:   cfg.GlassEffect,
		DarkSurface:   t.Dark,
		ActiveColor:   activeCol,
		ColorPicker:   &w.annColorPicker,
		OnSelectColor: w.setAnnotationColorPreference,
		StyleActions:  styleActions,
		ExtraActions:  extraActions,
	}
	if !cfg.ShowAnnotations {
		opts.OnSelectColor = nil
		opts.ColorPicker = nil
		opts.StyleActions = nil
	}
	if width := opts.Width(); viewW > 0 && px+width > viewW-10 {
		opts.Left = max(10, viewW-width-10)
	}
	annotbar.Render(c, opts)
}

func (w *WindowController) renderTableCellFormatBarForTab(c *ui.Context, cfg config.Config, tab *EditorTab, cellEd *editor.State, edBounds ui.Rect, minTop float32) {
	resetBarAndPicker := func() {
		tab.LiveUI.CellFormatBarRect = ui.Rect{}
		if w.textColorPicker.targetEd == cellEd {
			w.textColorPicker.open = false
			w.textColorPicker.state.Reset()
		}
	}
	cellSels := cellEd.Selections()
	if len(cellSels) != 1 || cellSels[0].End() <= cellSels[0].Start() {
		resetBarAndPicker()
		return
	}
	selText := strings.TrimSpace(cellEd.Buffer.Slice(cellSels[0].Start(), cellSels[0].End()))
	if selText == "" {
		resetBarAndPicker()
		return
	}
	cellBounds := tab.LiveUI.CellEditorBounds
	if cellBounds.W <= 0 || cellBounds.H <= 0 {
		resetBarAndPicker()
		return
	}
	cr, ok := cellEd.Rect(cellSels[0].Start())
	if ok {
		cr.X += cellBounds.X - edBounds.X
		cr.Y += cellBounds.Y - edBounds.Y
	} else {
		cr = ui.Rect{
			X: cellBounds.X - edBounds.X,
			Y: cellBounds.Y - edBounds.Y,
			W: cellBounds.W,
			H: min(cellBounds.H, float32(cfg.FontSize)*cfg.LineHeight),
		}
		ok = true
	}
	if !ok || cr.H <= 0 {
		resetBarAndPicker()
		return
	}

	const barH = float32(32)
	if minTop < 10 {
		minTop = 10
	}
	px := max(12, cr.X)
	py := cr.Y - barH - 8
	if py < minTop {
		py = cr.Y + cr.H + 8
	}
	if edBounds.H > 0 && py+barH > edBounds.H-8 {
		py = max(minTop, edBounds.H-barH-8)
	}
	maxBarW := float32(0)
	if edBounds.W > 24 {
		maxBarW = edBounds.W - 20
	}

	t := c.Theme()
	copied := c.Now().Before(w.SelBarCopiedUntil)
	if copied {
		c.AnimationFrame()
	}
	copyIcon := icons.Copy
	var copyCol *ui.Color
	if copied {
		copyIcon = icons.Check
		okCol := t.Success
		copyCol = &okCol
	}

	var pendingAction func()
	wrapAction := func(key string, icon *ui.SVG, label, prefix, suffix, placeholder string) annotbar.Action {
		return annotbar.Action{
			Key: key, Icon: icon, Label: label,
			OnClick: func() {
				pendingAction = func() {
					if toggleWrapInEditor(cellEd, prefix, suffix, placeholder) {
						w.syncActiveTableCellToHost(tab)
					}
					c.AnimationFrame()
				}
			},
		}
	}

	styleActions := []annotbar.Action{
		wrapAction("cell-bold", icons.TextBold, i18n.T("加粗 (Ctrl+B)", "Bold (Ctrl+B)"), "**", "**", i18n.T("加粗文本", "bold")),
		wrapAction("cell-italic", icons.TextItalic, i18n.T("斜体 (Ctrl+I)", "Italic (Ctrl+I)"), "*", "*", i18n.T("斜体文本", "italic")),
		wrapAction("cell-strike", icons.TextStrike, i18n.T("删除线 (Ctrl+Shift+X)", "Strikethrough (Ctrl+Shift+X)"), "~~", "~~", i18n.T("删除线文本", "strikethrough")),
		wrapAction("cell-code", icons.CodeSource, i18n.T("行内代码 (Ctrl+E)", "Inline Code (Ctrl+E)"), "`", "`", "code"),
		wrapAction("cell-link", icons.Link, i18n.T("超链接 (Ctrl+K)", "Link (Ctrl+K)"), "[", "](https://)", i18n.T("链接文字", "link text")),
	}
	extraActions := []annotbar.Action{
		w.textColorActionForEditor(c, tab, cellEd, cellSels[0], func() {
			w.syncActiveTableCellToHost(tab)
		}),
		{
			Key: "cell-copy", Icon: copyIcon, Label: i18n.T("复制", "Copy"), Color: copyCol,
			OnClick: func() {
				pendingAction = func() {
					clipText := selText
					if w.currentConfig().EnableLivePreview {
						if md := livepreview.CopyMarkdownForSelections(cellEd.Buffer, cellEd.Selections()); md != "" {
							clipText = md
						}
					}
					c.WriteClipboard(clipText)
					w.SelBarCopiedUntil = c.Now().Add(900 * time.Millisecond)
					c.AnimationFrame()
				}
			},
		},
	}

	opts := annotbar.Options{
		Key:          "table-cell-fmt-bar",
		Left:         px,
		Top:          py,
		MaxWidth:     maxBarW,
		GlassEffect:  cfg.GlassEffect,
		DarkSurface:  t.Dark,
		StyleActions: styleActions,
		ExtraActions: extraActions,
	}
	barW := opts.Width()
	if maxBarW > 0 && barW > maxBarW {
		barW = maxBarW
	}
	if edBounds.W > 0 && px+barW > edBounds.W-12 {
		px = max(12, edBounds.W-barW-12)
		opts.Left = px
	}
	tab.LiveUI.CellFormatBarRect = ui.Rect{X: px, Y: py, W: barW, H: barH}
	if tab.LiveUI.TableCellPopoverOpen {
		// Lift above the math-cell ui.Overlay popover using window-space coordinates.
		ui.Overlay(c, func() {
			opts.Left = edBounds.X + px
			opts.Top = edBounds.Y + py
			annotbar.Render(c, opts)
		})
	} else {
		annotbar.Render(c, opts)
	}
	if pendingAction != nil {
		pendingAction()
	}
}

// renderAnnotationPanel 渲染右侧极简 Typora 即时渲染批注侧栏：
//   - 去除多层卡片/预览框嵌套，采用 1px 细线分隔的扁平列表与下划线筛选页签；
//   - 直接点击任意段落、公式或代码块就地即时编辑，其余块保持原生 GPU 渲染态，失焦 / Esc / Ctrl+Enter 自动保存并立刻渲染。
func (w *WindowController) clampAnnotationPanelWidth(width, containerW float32) float32 {
	if width <= 0 {
		width = 336
	}
	if width < 240 {
		width = 240
	}
	maxW := float32(760)
	if containerW > 420 {
		limit := containerW * 0.62
		if limit < 320 {
			limit = 320
		}
		if limit < maxW {
			maxW = limit
		}
	}
	if width > maxW {
		width = maxW
	}
	return width
}

func (w *WindowController) effectiveAnnotationPanelWidth(cfg config.Config, containerW float32) float32 {
	base := cfg.AnnotationPanelWidth
	if w.annDrawerDragActive && w.annDrawerWidthLive > 0 {
		base = w.annDrawerWidthLive
	}
	return w.clampAnnotationPanelWidth(base, containerW)
}

func (w *WindowController) renderAnnotationPanel(c *ui.Context, cfg config.Config, spec themes.Spec, edTheme *editor.Theme, _ ui.Color, drawerW float32) {
	if !cfg.ShowAnnotations || !w.AnnotationPanelOpen {
		return
	}
	tab := w.activeTab()
	if tab == nil {
		return
	}
	if tab.IsPDF && tab.PDF != nil {
		w.Guard.RenderUI(c, "pdf", func() {
			w.renderPDFAnnotationDrawer(c, cfg, tab, edTheme, drawerW)
		})
		return
	}
	w.ensureTabAnnotationsLoaded(tab)

	if !w.AnnotationColorPopOpen && w.AnnotationColorPopID != "" {
		w.AnnotationColorPopID = ""
		w.mdDrawerColorPicker.Reset()
	}

	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11.5 {
		fs = 12
	}
	proseFamily := fonts.BuildFontStack(cfg.FontFamily, cfg.FontFallbacks, livepreview.ProseFont)
	baseDir := ""
	if tab.Host != nil && tab.Host.State().Path != "" {
		baseDir = filepath.Dir(tab.Host.State().Path)
	} else if w.Sidebar != nil {
		baseDir = w.Sidebar.RootPath()
	}

	// 语义化主题色板（100% 跟随当前主题 Token，修复浅色暖纸模式下发白割裂）
	panelBg := t.Surface
	line := t.Border
	hoverBg := t.Border.Alpha(0.32)
	pillTrackBg := t.Border.Alpha(0.38)
	activePillShadow := ui.RGBA(15, 23, 42, 0.08)
	if t.Dark {
		hoverBg = ui.RGBA(255, 255, 255, 0.06)
		pillTrackBg = t.Background.Alpha(0.55)
		activePillShadow = ui.RGBA(0, 0, 0, 0.35)
	}
	faintText := t.TextMuted
	dangerSoft := t.Danger.Alpha(0.11)
	if cfg.GlassEffect {
		line = liquidglass.HairlineBorder(t.Dark)
		pillTrackBg = liquidglass.FillSubtle(t.Dark)
	}

	filtered := tab.Notes

	iconBtn := func(key, tip string, ic *ui.SVG, sz, icSz float32, danger bool) ui.Element {
		rad := float32(6)
		if sz >= 28 {
			rad = 8
		}
		btn := ui.Box(c.Key(key)).Role(ui.RoleButton).KeepFocus().Shrink(0).
			Label(tip).Tooltip(tip).Size(sz, sz).Radius(rad).Center().Cursor(ui.CursorPointer).
			Background(ui.Transparent)
		icCol := t.TextMuted
		if btn.Hovered() {
			if danger {
				btn.Background(dangerSoft)
				icCol = t.Danger
			} else {
				btn.Background(hoverBg)
				icCol = t.Text
			}
		}
		btn.Children(func() {
			ui.Icon(c, ic).FontSize(icSz).TextColor(icCol)
		})
		return btn
	}

	isBacklinksTab, curTab, drawerDir := w.resolveRightDrawerDir()

	if drawerW <= 0 {
		drawerW = 336
	}
	drawerCol := ui.Column(c.Key("annotation-drawer")).Width(drawerW).FillHeight().Shrink(0).
		Clip().Transition(uianim.DrawerSlideRight())
	if cfg.GlassEffect {
		liquidglass.ApplyAcrylicDrawer(drawerCol, t, w.lastVibrant, 16)
	} else {
		drawerCol.Background(panelBg)
	}
	drawerCol.Children(func() {
		// 1. Minimalist single-row drawer header: compact Notes / Backlinks pill and close button
		ui.Row(c).FillWidth().Shrink(0).Padding(8, 10).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(line).DragWindow().Children(func() {
			renderRightDrawerMainTabs(
				c, "ann", fs, cfg.GlassEffect, line, hoverBg, pillTrackBg, activePillShadow,
				len(tab.Notes), len(w.backlinks), isBacklinksTab,
				func(next string) { w.RightDrawerTab = next },
			)
			ui.Spacer(c)
			if iconBtn("ann-hdr-close", i18n.T("收起批注栏", "Close Panel"), icons.BenchoX, 32, 16.5, false).Clicked() {
				w.commitActiveAnnotationEdit()
				w.AnnotationPanelOpen = false
			}
		})

		ui.Box(c.Key("ann-drawer-stage")).Grow(1).FillWidth().Clip().
			ChildExit(uianim.TabSlideXExit(drawerDir)).Children(func() {
			ui.Column(c.Key("ann-pane-" + curTab)).Absolute().Fill().
				Transition(uianim.TabSlideX(drawerDir)).Children(func() {
				// 若当前位于「反向链接」页签，渲染引用了本文档的全部工作区笔记卡片
				if isBacklinksTab {
					if len(w.backlinks) == 0 {
						renderDrawerEmptyState(c, icons.BenchoLink, i18n.T("暂无反向链接", "No Backlinks"), fs, faintText)
						return
					}
					renderDrawerBacklinksList(c, "ann-backlinks-scroll", "drawer-bl", fs, line, hoverBg, faintText, w.backlinks, w.jumpToBacklinkMatch)
					return
				}

				// 2. 空态提示
				if len(filtered) == 0 {
					renderDrawerEmptyState(c, icons.BenchoMessage, i18n.T("暂无批注", "No Annotations"), fs, faintText)
					return
				}

				shouldScroll := w.AnnotationScrollPending
				w.AnnotationScrollPending = false

				// 3. 扁平细线分隔的批注列表（点击任意块直接即时渲染编辑）
				ui.Scroll(c.Key("ann-panel-scroll")).TrackScroll(&w.AnnotationPanelScroll).Grow(1).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(0).Children(func() {
						for _, item := range filtered {
							n := item
							isActive := w.ActiveAnnotationID == n.ID
							isEditingNote := w.EditingAnnotationID == n.ID && w.NoteEditor != nil
							accent := livepreview.HighlightAccentColor(n.Color)

							noteRow := ui.Row(c.Key("ann-card-"+n.ID)).FillWidth().AlignItems(ui.Stretch).
								BorderWidth(0, 0, 1, 0).BorderColor(line)
							rowHovered := noteRow.Hovered()
							if isActive || isEditingNote {
								if cfg.GlassEffect {
									noteRow.Background(liquidglass.FillStrong(t.Dark))
								} else {
									noteRow.Background(t.Background)
								}
							} else if rowHovered {
								noteRow.Background(hoverBg)
							}

							// 点击正在编辑的批注项外部时自动提交并切回渲染态
							if isEditingNote && !w.AnnotationColorPopOpen && !w.NoteEditorNeedFocus && noteRow.PressedOutside() {
								w.commitActiveAnnotationEdit()
								if updated := w.findNoteByID(tab, n.ID); updated != nil {
									n = *updated
								}
								isEditingNote = false
							}

							noteRow.Children(func() {
								// 激活态最左侧 2.5px 细色条（非激活透明占位，零抖动）
								barCol := ui.Transparent
								if isActive || isEditingNote {
									barCol = accent
								}
								ui.Box(c).Width(2.5).Background(barCol).Shrink(0)

								ui.Column(c).Grow(1).MinWidth(0).Padding(12, 14, 6, 13.5).Gap(7).Children(func() {
									// 顶部元信息行：可点击色点（弹出 5 色微浮层） + 位置 + 悬停显现精简操作
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Height(24).Children(func() {
										dotBtn := ui.Button(c.Key("ann-dot-"+n.ID), "").KeepFocus().
											Label(i18n.T("切换高亮颜色", "Change highlight color")).Tooltip(i18n.T("切换颜色", "Change color")).
											Size(20, 20).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
											Border(0, ui.Transparent).Background(ui.Transparent)
										dotBtn.Children(func() {
											sz := float32(8.5)
											if dotBtn.Hovered() {
												sz = 10.5
											}
											ui.Box(c).Size(sz, sz).Radius(999).Background(accent)
										})
										if dotBtn.Clicked() {
											if w.AnnotationColorPopOpen && w.AnnotationColorPopID == n.ID {
												w.AnnotationColorPopOpen = false
												w.AnnotationColorPopID = ""
												w.mdDrawerColorPicker.Reset()
											} else {
												w.AnnotationColorPopID = n.ID
												w.AnnotationColorPopOpen = true
												w.mdDrawerColorPicker.Open = true
												w.mdDrawerColorPicker.SyncColor(livepreview.HighlightAccentColor(n.Color))
											}
										}
										if w.AnnotationColorPopOpen && w.AnnotationColorPopID == n.ID {
											noteID := n.ID
											normCol := annotations.NormalizeColor(n.Color)
											ui.PopoverBase(c, dotBtn, &w.AnnotationColorPopOpen, func(panel ui.Element) {
												w.mdDrawerColorPicker.Open = w.AnnotationColorPopOpen
												var footer func(c *ui.Context)
												if n.Kind == annotations.TargetText {
													footer = func(c *ui.Context) {
														ui.Row(c).FillWidth().Gap(3).AlignItems(ui.Center).
															Padding(6, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(line).Children(func() {
															curStyle := annotations.NormalizeStyle(n.Style)
															for _, st := range annotbar.AllStyles {
																s := st
																sLbl := annotbar.StyleLabel(s)
																sb := ui.Button(c.Key("ann-st-"+noteID+"-"+s), "").KeepFocus().Shrink(0).
																	Label(sLbl).Tooltip(sLbl).
																	Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
																	Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
																if curStyle == s {
																	sb.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
																} else if sb.Hovered() {
																	sb.Background(hoverBg).TextColor(t.Text)
																}
																sb.Children(func() { ui.Icon(c, annotbar.StyleIcon(s)).FontSize(13.5) })
																if sb.Clicked() {
																	w.setAnnotationStyle(tab, noteID, s)
																	w.AnnotationColorPopOpen = false
																	w.AnnotationColorPopID = ""
																	w.mdDrawerColorPicker.Reset()
																}
															}
														})
													}
												}
												colorpicker.RenderContent(c, panel, &w.mdDrawerColorPicker, colorpicker.Options{
													Key:           "ann-cp-" + noteID,
													Title:         i18n.T("批注颜色", "Highlight Color"),
													CurrentValue:  normCol,
													CurrentColor:  livepreview.HighlightAccentColor(normCol),
													Swatches:      annotbar.PresetSwatches(),
													CloseOnSwatch: true,
													GlassEffect:   cfg.GlassEffect,
													DarkSurface:   t.Dark,
													OnCommit: func(val string, _ ui.Color, hex string) {
														targetCol := val
														if targetCol == "" {
															targetCol = hex
														}
														w.setAnnotationColor(tab, noteID, targetCol)
														if !w.mdDrawerColorPicker.Open || annotbar.IsPresetColor(targetCol) {
															w.AnnotationColorPopOpen = false
															w.AnnotationColorPopID = ""
															w.mdDrawerColorPicker.Reset()
														}
													},
													Footer: footer,
												})
											})
										}

										kindLabel := annotbar.StyleLabel(n.Style)
										kindIcon := annotbar.StyleIcon(n.Style)
										switch n.Kind {
										case annotations.TargetMath:
											kindLabel = i18n.T("公式", "Math")
											kindIcon = icons.MathFormula
										case annotations.TargetCode:
											kindLabel = i18n.T("代码", "Code")
											kindIcon = icons.BenchoCode
										}
										ui.Box(c).Size(16, 16).Center().Shrink(0).Label(kindLabel).Tooltip(kindLabel).Children(func() {
											ui.Icon(c, kindIcon).FontSize(fs - 0.5).TextColor(faintText)
										})
										ui.Text(c, fmt.Sprintf("L%d", n.Line+1)).FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").TextColor(faintText).Shrink(0)
										ui.Spacer(c)

										if isEditingNote {
											ui.Text(c, i18n.T("自动保存 · Esc 退出", "Auto-saved · Esc to exit")).
												FontSize(fonts.UITypeScale(fs).Micro).TextColor(faintText).SingleLine().Ellipsis("…").MinWidth(0)
										}

										// 操作图标：平时隐藏，悬停或选中时浮现（删除仅悬停变红）
										ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
											if rowHovered || isActive || isEditingNote {
												if n.Kind == annotations.TargetMath || n.Kind == annotations.TargetCode {
													if iconBtn("ann-more-"+n.ID, i18n.T("为同一公式/代码块追评", "Add another note for this block"), icons.BenchoPlus, 24, 14.5, false).Clicked() {
														w.AnnotateBlock(tab, n.Kind, n.Line, n.Quote)
													}
												}
												if iconBtn("ann-del-"+n.ID, i18n.T("删除此条高亮与批注", "Delete highlight & annotation"), icons.BenchoTrash, 24, 14.5, true).Clicked() {
													w.DeleteAnnotation(n.ID)
													return
												}
											}
										})
									})

									// 原文摘录：极简 2px 细色条 + 单行淡字（无厚背景框），点击居中跳转原文
									if q := strings.TrimSpace(n.Quote); q != "" {
										excerpt := q
										if n.Kind == annotations.TargetText {
											excerpt = livepreview.StripMarkdownForQuote(excerpt)
										}
										excerpt = strings.ReplaceAll(excerpt, "\n", " ")
										if len([]rune(excerpt)) > 68 {
											excerpt = string([]rune(excerpt)[:68]) + "…"
										}
										qRow := ui.Row(c.Key("ann-quote-"+n.ID)).FillWidth().Padding(1, 0, 1, 9).
											BorderWidth(0, 0, 0, 2).BorderColor(accent.Alpha(0.75)).Cursor(ui.CursorPointer)
										qHovered := qRow.Hovered()
										qRow.Children(func() {
											qCol := t.TextMuted
											if qHovered {
												qCol = t.Text
											}
											qTxt := ui.Text(c, excerpt).FontSize(fs - 0.8).TextColor(qCol).SingleLine().Grow(1)
											if n.Kind == annotations.TargetCode || n.Kind == annotations.TargetMath {
												qTxt.Font(livepreview.MonoFont)
											}
										})
										if qRow.Clicked() {
											w.jumpToAnnotationTarget(tab, n)
										}
									}

									// Typora 块级即时渲染正文区（无预览区、无编辑/保存按钮，点哪块就地编辑哪块）
									baseRenderOpts := livepreview.MarkdownNoteRenderOpts{
										FontFamily: proseFamily,
										FontSize:   fs + 0.5,
										BaseDir:    baseDir,
										ThemeSpec:  spec,
										UIState:    tab.LiveUI,
										OnOpenLink: w.OpenMarkdownLink,
										OnAssetLoaded: func() {
											w.runOnUI(func() { w.assetEpoch++ })
										},
									}

									w.renderNoteBody(c, w.mdNoteView(tab, n, isEditingNote, baseRenderOpts, edTheme), fs, line, hoverBg, faintText)
								})
							})

							if (isActive || isEditingNote) && shouldScroll {
								noteRow.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
							}
						}
					})
				})
			})
		})
	})
}

// mdNoteView 组装 Markdown 批注抽屉的共用正文视图（渲染与编辑逻辑见 note_body.go）。
func (w *WindowController) mdNoteView(tab *EditorTab, n annotations.Note, editing bool, opts livepreview.MarkdownNoteRenderOpts, edTheme *editor.Theme) noteBodyView {
	return noteBodyView{
		Key:       n.ID,
		Body:      n.Body,
		Editing:   editing && w.EditingAnnotationID == n.ID,
		Editor:    w.NoteEditor,
		NeedFocus: &w.NoteEditorNeedFocus,
		RT:        &w.mdNoteRT,
		Opts:      opts,
		EdTheme:   edTheme,
		BaseDir:   opts.BaseDir,
		Begin: func(idx int) {
			if cur := w.findNoteByID(tab, n.ID); cur != nil {
				w.beginEditAnnotationBlock(*cur, idx)
			}
		},
		BeginAt: func(lineIdx int, isMath bool) {
			if cur := w.findNoteByID(tab, n.ID); cur != nil {
				w.beginEditAnnotationAtLine(*cur, lineIdx, isMath)
			}
		},
		Commit:    w.commitActiveAnnotationEdit,
		Changed:   w.syncNoteEditorDraftLive,
		SaveImage: func(data []byte) (string, string, error) { return w.saveImageBytesToAssets(data, "note") },
	}
}

func (w *WindowController) findNoteByID(tab *EditorTab, id string) *annotations.Note {
	if tab == nil {
		return nil
	}
	for i := range tab.Notes {
		if tab.Notes[i].ID == id {
			return &tab.Notes[i]
		}
	}
	return nil
}

func (w *WindowController) findTabByID(tabID uint64) *EditorTab {
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, t := range pane.Tabs {
			if t != nil && t.ID == tabID {
				return t
			}
		}
	}
	return nil
}

// OpenMarkdownNotePopover opens the shared floating note popover anchored at the clicked Markdown annotation.
func (w *WindowController) OpenMarkdownNotePopover(tab *EditorTab, noteID string) {
	if tab == nil || noteID == "" {
		return
	}
	if w.mdNotePopAnnID != noteID {
		w.mdNotePopColorPicker.Reset()
	}
	if w.mdNotePopEditingID != "" && w.mdNotePopEditingID != noteID {
		w.commitMarkdownPopoverNoteEdit()
	}
	w.ActiveAnnotationID = noteID
	w.mdNotePopTabID = tab.ID
	w.mdNotePopAnnID = noteID
	w.mdNotePop.MarkOpened()
}

func (w *WindowController) closeMarkdownNotePopoverNoCommit() {
	w.mdNotePopRT.Clear()
	w.mdNotePopOrigBody = ""
	w.mdNotePopTabID = 0
	w.mdNotePopAnnID = ""
	w.mdNotePopEditingID = ""
	w.mdNotePopEditor = nil
	w.mdNotePopNeedFocus = false
	w.mdNotePopColorPicker.Reset()
	w.mdNotePop.Reset()
}

func (w *WindowController) closeMarkdownNotePopover() {
	w.commitMarkdownPopoverNoteEdit()
	w.closeMarkdownNotePopoverNoCommit()
}

func (w *WindowController) commitMarkdownPopoverNoteEdit() {
	if w.mdNotePopEditingID == "" || w.mdNotePopEditor == nil || w.mdNotePopEditor.Buffer == nil {
		w.mdNotePopRT.Clear()
		w.mdNotePopOrigBody = ""
		w.mdNotePopEditingID = ""
		w.mdNotePopEditor = nil
		w.mdNotePopNeedFocus = false
		return
	}
	w.mdNotePopRT.FlushBeforeCommit(w.mdNotePopEditor)
	tab := w.findTabByID(w.mdNotePopTabID)
	if tab != nil {
		updatedBody := notepopover.AssembleBody("", w.mdNotePopEditor.Buffer.String(), "")
		for i := range tab.Notes {
			if tab.Notes[i].ID == w.mdNotePopEditingID {
				if updatedBody != w.mdNotePopOrigBody {
					prev := annotations.CloneNotes(tab.Notes)
					prev[i].Body = w.mdNotePopOrigBody
					w.ensureNotesHistory(tab).Push(prev, w.tabBufVer(tab))
					tab.Notes[i].Body = updatedBody
					tab.Notes[i].UpdatedAt = time.Now()
					w.saveTabAnnotations(tab)
				}
				break
			}
		}
	}
	w.mdNotePopRT.Clear()
	w.mdNotePopOrigBody = ""
	w.mdNotePopEditingID = ""
	w.mdNotePopEditor = nil
	w.mdNotePopNeedFocus = false
}

func (w *WindowController) syncMarkdownPopoverDraftLive(tab *EditorTab) {
	if tab == nil || w.mdNotePopEditingID == "" || w.mdNotePopEditor == nil || w.mdNotePopEditor.Buffer == nil {
		return
	}
	body := notepopover.AssembleBody("", w.mdNotePopEditor.Buffer.String(), "")
	for i := range tab.Notes {
		if tab.Notes[i].ID == w.mdNotePopEditingID {
			if tab.Notes[i].Body != body {
				tab.Notes[i].Body = body
				tab.Notes[i].UpdatedAt = time.Now()
			}
			break
		}
	}
}

func (w *WindowController) startMarkdownPopoverNoteEditAtLine(tab *EditorTab, n annotations.Note, targetLine int, openMath bool) {
	if tab == nil {
		return
	}
	if w.mdNotePopEditingID != "" && w.mdNotePopEditingID != n.ID {
		w.commitMarkdownPopoverNoteEdit()
	}
	w.mdNotePopTabID = tab.ID
	w.mdNotePopAnnID = n.ID
	w.mdNotePopEditingID = n.ID
	w.mdNotePopOrigBody = n.Body
	body := ensureTrailingNoteLine(n.Body, targetLine)
	w.mdNotePopRT.ResetForEdit("mdpop-" + n.ID)
	w.mdNotePopEditor = newNoteEditorStateAt(
		body,
		i18n.T("写下想法，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Write a note (supports Markdown / $math$ / Ctrl+V image)…"),
		targetLine,
		openMath,
		&w.mdNotePopRT,
	)
	w.mdNotePopNeedFocus = true
}

func (w *WindowController) renderMarkdownNotePopoverForTab(c *ui.Context, cfg config.Config, tab *EditorTab, viewW, viewH, minTop float32) {
	if !cfg.ShowAnnotations || tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	if w.mdNotePopAnnID == "" || w.mdNotePopTabID != tab.ID {
		return
	}
	notePtr := w.findNoteByID(tab, w.mdNotePopAnnID)
	if notePtr == nil {
		w.closeMarkdownNotePopoverNoCommit()
		return
	}
	target := *notePtr
	bufLen := tab.Editor.Buffer.Len()
	anchorOff := max(0, min(target.StartOffset, bufLen))
	if target.Kind != annotations.TargetText {
		ln := max(0, min(target.Line, tab.Editor.Buffer.LineCount()-1))
		anchorOff = tab.Editor.Buffer.Offset(editor.Pos{Line: ln, Col: 0})
	}
	cr, ok := tab.Editor.Rect(anchorOff)
	if !ok || cr.H <= 0 {
		return
	}
	anchorX := cr.X
	if target.EndOffset > target.StartOffset && target.EndOffset <= bufLen {
		if er, okE := tab.Editor.Rect(target.EndOffset); okE && er.Y >= cr.Y-2 && er.Y <= cr.Y+2 && er.X > cr.X {
			anchorX = (cr.X + er.X) * 0.5
		}
	}

	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11.5 {
		fs = 12
	}
	proseFamily := fonts.BuildFontStack(cfg.FontFamily, cfg.FontFallbacks, livepreview.ProseFont)
	baseDir := ""
	if tab.Host != nil && tab.Host.State().Path != "" {
		baseDir = filepath.Dir(tab.Host.State().Path)
	} else if w.Sidebar != nil {
		baseDir = w.Sidebar.RootPath()
	}

	editingNote := w.mdNotePopEditingID == target.ID && w.mdNotePopEditor != nil
	hasBody := strings.TrimSpace(target.Body) != ""
	lightboxOpen := w.LiveUI != nil && w.LiveUI.LightboxOpen

	if minTop < 12 {
		minTop = 12
	}
	notepopover.Render(c, &w.mdNotePop, notepopover.Options{
		Key:             "md-ep",
		AnchorX:         anchorX,
		AnchorY:         cr.Y,
		AnchorBottomY:   cr.Y + cr.H,
		ViewW:           viewW,
		ViewH:           viewH,
		MinTop:          minTop,
		GlassEffect:     cfg.GlassEffect,
		DarkSurface:     t.Dark,
		Editing:         editingNote,
		HasBody:         hasBody,
		SuppressDismiss: w.mdNotePopNeedFocus || lightboxOpen || w.mdNotePopColorPicker.Open,
		OnDismiss:       w.closeMarkdownNotePopover,
		RenderHeader: func(c *ui.Context, line, fg, idle, hoverBg ui.Color) bool {
			closed := false
			ui.Row(c.Key("md-ep-bar")).FillWidth().Height(36).Padding(0, 8).Gap(2).AlignItems(ui.Center).Children(func() {
				normCol := annotations.NormalizeColor(target.Color)
				for _, cn := range annotations.AllColors {
					colName := cn
					dotCol := livepreview.HighlightAccentColor(colName)
					selected := normCol == colName
					cTip := annotbar.ColorLabel(colName)
					sw := ui.Button(c.Key("md-ep-c-"+colName), "").KeepFocus().Shrink(0).Label(cTip).Tooltip(cTip).
						Size(22, 22).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
						Border(0, ui.Transparent).Background(ui.Transparent)
					if sw.Hovered() {
						sw.Background(hoverBg)
					}
					sw.Children(func() {
						dotSz := float32(12)
						if selected || sw.Hovered() {
							dotSz = 13.5
						}
						dot := ui.Box(c).Size(dotSz, dotSz).Radius(999).Background(dotCol)
						if selected {
							dot.Border(1.6, fg)
						} else {
							dot.Border(0.8, ui.RGBA(0, 0, 0, 0.08))
						}
					})
					if sw.Clicked() {
						w.mdNotePopColorPicker.Reset()
						w.setAnnotationColor(tab, target.ID, colName)
						target.Color = colName
						normCol = colName
					}
				}
				mdTrig := colorpicker.RenderTrigger(c, "md-ep-c-custom", colorpicker.TriggerOptions{
					Active:    !annotbar.IsPresetColor(normCol),
					Color:     livepreview.HighlightAccentColor(normCol),
					Label:     i18n.T("自定义批注颜色", "Custom Highlight Color"),
					Size:      22,
					DotSize:   12,
					RingColor: fg,
					HoverBg:   hoverBg,
					OnClick: func() {
						w.mdNotePopColorPicker.Open = !w.mdNotePopColorPicker.Open
						if w.mdNotePopColorPicker.Open {
							w.mdNotePopColorPicker.SyncColor(livepreview.HighlightAccentColor(normCol))
						}
					},
				})
				colorpicker.RenderPopover(c, mdTrig, &w.mdNotePopColorPicker, colorpicker.Options{
					Key:           "md-ep-cp",
					Title:         i18n.T("批注颜色", "Highlight Color"),
					CurrentValue:  normCol,
					CurrentColor:  livepreview.HighlightAccentColor(normCol),
					Swatches:      annotbar.PresetSwatches(),
					CloseOnSwatch: true,
					GlassEffect:   cfg.GlassEffect,
					DarkSurface:   t.Dark,
					OnCommit: func(val string, _ ui.Color, hex string) {
						next := val
						if next == "" {
							next = hex
						}
						w.setAnnotationColor(tab, target.ID, next)
						target.Color = next
					},
				})

				if target.Kind == annotations.TargetText {
					ui.Box(c).Width(1).Height(14).Margin(0, 4).Background(line).Shrink(0)
					curStyle := annotations.NormalizeStyle(target.Style)
					for _, st := range annotbar.AllStyles {
						s := st
						lbl := annotbar.StyleLabel(s)
						b := ui.Button(c.Key("md-ep-s-"+s), "").KeepFocus().Shrink(0).Label(lbl).Tooltip(lbl).
							Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(idle)
						if curStyle == s {
							b.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
						} else if b.Hovered() {
							b.Background(hoverBg).TextColor(fg)
						}
						b.Children(func() { ui.Icon(c, annotbar.StyleIcon(s)).FontSize(14) })
						if b.Clicked() {
							w.setAnnotationStyle(tab, target.ID, s)
							target.Style = s
						}
					}
				}

				ui.Spacer(c)

				drawerBtn := ui.Button(c.Key("md-ep-drawer"), "").KeepFocus().Shrink(0).
					Label(i18n.T("在右侧批注栏查看", "Open in Notes Drawer")).Tooltip(i18n.T("在右侧批注栏打开", "Open in Notes Drawer")).
					Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(idle)
				if drawerBtn.Hovered() {
					drawerBtn.Background(hoverBg).TextColor(t.Accent)
				}
				drawerBtn.Children(func() { ui.Icon(c, icons.Comment).FontSize(14) })
				if drawerBtn.Clicked() {
					annID := target.ID
					w.closeMarkdownNotePopover()
					w.RevealAnnotationInPanel(annID)
					closed = true
				}

				delBtn := ui.Button(c.Key("md-ep-del"), "").KeepFocus().Shrink(0).
					Label(i18n.T("删除批注", "Delete")).Tooltip(i18n.T("删除批注", "Delete")).
					Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(idle)
				if delBtn.Hovered() {
					delBtn.Background(t.Danger.Alpha(0.14)).TextColor(t.Danger)
				}
				delBtn.Children(func() { ui.Icon(c, icons.Trash).FontSize(14) })
				if delBtn.Clicked() {
					w.DeleteAnnotation(target.ID)
					closed = true
				}
			})
			return closed || w.mdNotePopAnnID != target.ID
		},
		RenderBody: func(c *ui.Context, geo notepopover.BodyGeometry, line, _, idle, hoverBg ui.Color) {
			opts := livepreview.MarkdownNoteRenderOpts{
				FontFamily: proseFamily,
				FontSize:   fs + 0.5,
				BaseDir:    baseDir,
				ThemeSpec:  w.themeSpec,
				UIState:    tab.LiveUI,
				OnOpenLink: w.OpenMarkdownLink,
				OnAssetLoaded: func() {
					w.runOnUI(func() { w.assetEpoch++ })
				},
			}
			var edMinH float32
			if w.mdNotePop.BodyH > 0 {
				edMinH = max(float32(34), w.mdNotePop.BodyH-20)
			}
			ui.Column(c.Key("md-ep-body-wrap")).FillWidth().Padding(8, 10, 12, 10).Gap(6).
				BorderWidth(1, 0, 0, 0).BorderColor(line.Alpha(0.8)).Children(func() {
				noteScroll := ui.Scroll(c.Key("md-ep-note-scroll")).FillWidth().TrackScroll(&w.mdNotePop.Scroll)
				if geo.FixedBodyH > 0 {
					noteScroll.Height(geo.FixedBodyH)
				} else {
					noteScroll.MaxHeight(geo.ScrollMaxH)
				}
				noteScroll.Children(func() {
					v := noteBodyView{
						Key:        "mdpop-" + target.ID,
						Body:       target.Body,
						Editing:    w.mdNotePopEditingID == target.ID && w.mdNotePopEditor != nil,
						Editor:     w.mdNotePopEditor,
						NeedFocus:  &w.mdNotePopNeedFocus,
						RT:         &w.mdNotePopRT,
						Opts:       opts,
						EdTheme:    EditorTheme(w.themeSpec, t),
						BaseDir:    baseDir,
						Empty:      i18n.T("+ 点击此处添加文字批注…", "+ Click to add a note…"),
						EditorMinH: edMinH,
						BeginAt: func(lineIdx int, isMath bool) {
							if cur := w.findNoteByID(tab, target.ID); cur != nil {
								w.startMarkdownPopoverNoteEditAtLine(tab, *cur, lineIdx, isMath)
							}
						},
						Commit:    w.commitMarkdownPopoverNoteEdit,
						Changed:   func() { w.syncMarkdownPopoverDraftLive(tab) },
						SaveImage: func(data []byte) (string, string, error) { return w.saveImageBytesToAssets(data, "note") },
					}
					w.renderNoteBody(c, v, fs, line, hoverBg, idle)
				})
				if rc := noteScroll.Bounds(); rc.H > 0 {
					w.mdNotePop.LastBodyH = rc.H
				}
			})
		},
	})
}
