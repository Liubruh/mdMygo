package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/annotstore"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/cursoranim"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/integration"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/mdlist"
	"github.com/Liubruh/mdMygo/internal/outline"
	"github.com/Liubruh/mdMygo/internal/pdfview"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/sidebar"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

var (
	reMDTaskLine    = regexp.MustCompile(`^(\s*)([-*+]) \[[ xX]\] (.*)$`)
	reMDBulletLine  = regexp.MustCompile(`^(\s*)([-*+]) (.*)$`)
	reMDOrderedLine = regexp.MustCompile(`^(\s*)(\d+)([.)]) (.*)$`)
	reMDQuoteLine   = regexp.MustCompile(`^(\s*)(>+) (.*)$`)
)

// emptyEditorPlaceholderText 返回精简优雅的空白文档占位提示语（窄屏/分屏下不硬截断）。
func emptyEditorPlaceholderText() string {
	return i18n.T("开始写作，或输入 / 与 Ctrl+Shift+P 呼出命令…", "Start writing, or type / or Ctrl+Shift+P for commands…")
}

// SplitMode 表示编辑区的分屏布局模式。
type SplitMode int

const (
	SplitNone       SplitMode = iota // 单屏模式
	SplitHorizontal                  // 左右分屏（水平排列 / 垂直分割线）
	SplitVertical                    // 上下分屏（垂直排列 / 水平分割线）
)

// 大文档首帧两阶段渐进挂载阈值：达到任一阈值时第 1 帧先呈现纯文本编辑器视口与窗口骨架，
// 第 2 帧再挂载 Mermaid、公式 AST、代码块内嵌编辑器与大纲/字数统计，避免大文件启动首帧卡顿。
const (
	LargeDocLineThreshold = 300
	LargeDocByteThreshold = 16 * 1024
)

func isLargeDocBuffer(b *editor.Buffer) bool {
	if b == nil {
		return false
	}
	return b.LineCount() >= LargeDocLineThreshold || b.Len() >= LargeDocByteThreshold
}

// EditorTab 表示单个已打开的文档标签页及其独立的视图、光标、滚动和即时渲染交互状态。
type EditorTab struct {
	ID                  uint64
	IsPDF               bool
	Host                DocumentHost
	Editor              *editor.State
	LiveUI              *livepreview.InteractiveState
	PDF                 *pdfview.TabState
	CursorAnim          *cursoranim.Tracker
	lastObservedEditVer uint64
	needFocus           bool

	// 两阶段首帧渐进挂载状态：大文档第 1 帧为 false（仅纯文本+基础字体），第 2 帧置为 true 挂载复杂块
	complexMounted  bool
	phaseTwoPending bool
	lastDecComplex  bool

	// 每个标签页独立的即时渲染装饰缓存键，避免分屏或切换标签时相互污染
	lastDecVer              uint64
	lastDecCaretKey         string
	lastDecFontSize         int
	lastDecFontFamily       string
	lastDecThemeID          string
	lastDecPath             string
	lastDecAssetEpoch       uint64
	lastDecUIRev            uint64
	lastDecEnabled          bool
	lastDecCompactBlanks    bool
	lastDecListNumbers      bool
	lastDecTabWidth         int
	lastDecSuppressReveal   bool
	lastDecShowLineNumbers  bool
	lastDecGlassEffect      bool
	lastDecTopSpacer        float32
	lastDecBottomSpacer     float32
	lastAppliedBottomSpacer float32
	lastDecSourceLineCount  int
	lastDecViewportW        float32
	lastViewportH           float32
	lastViewportW           float32
	lastTypewriterLine      int
	pendingRestore          docstore.SessionTab
	restoreScrollFrames     int
	lastReadingPos          docstore.SessionTab
	outlinePos              outlinePosition
	outlineState            sidebar.OutlineState
	readingPosSeq           uint64
	pdfRestorePending       bool
	lastDecFindSig          string
	cachedLiveTextBgs       []editor.TextBackground

	// 论文高亮与富文本批注缓存状态（伴生存储于 .mdmygo/<filename>.notes.json，绝不污染原 .md）
	Notes                  []annotations.Note
	NotesHistory           *annotations.History
	NotesLoadedPath        string
	NotesLoading           bool
	NotesLoadGen           uint64
	NotesSavePending       bool
	NotesRev               uint64
	NotesReconcileVer      uint64
	lastDecShowAnnotations bool
	lastDecNotesRev        uint64
	lastDecActiveAnnID     string
	annClickArmed          bool
	annClickX              float32
	annClickY              float32
	pointerSelecting       bool
	sbDragging             bool
	sbDragThumbStart       float32
	sbDragAccumY           float32

	// 待输入行内样式（Notion 风格：无选区先选色/加粗再打字，回车/点击/Esc 自动退出）
	typingStyle             livepreview.InlineStyle
	typingStyleArmed        bool
	typingStyleOff          int
	typingStyleVer          uint64
	typingStyleBufLen       int
	typingStyleLinePrefix   string
	typingStyleComposeStart int
	typingStyleComposeEnd   int
}

// EditorPane 表示一个独立的编辑窗格（每个分屏窗格可独立维护自己的多标签页列表）。
type EditorPane struct {
	ID        int
	Tabs      []*EditorTab
	ActiveIdx int
}

func (p *EditorPane) activeTab() *EditorTab {
	if p == nil || len(p.Tabs) == 0 {
		return nil
	}
	if p.ActiveIdx < 0 {
		p.ActiveIdx = 0
	}
	if p.ActiveIdx >= len(p.Tabs) {
		p.ActiveIdx = len(p.Tabs) - 1
	}
	return p.Tabs[p.ActiveIdx]
}

func (w *WindowController) activePane() *EditorPane {
	if w.SplitMode == SplitNone {
		w.ActivePane = 0
	}
	if w.ActivePane < 0 || w.ActivePane > 1 || w.Panes[w.ActivePane] == nil {
		w.ActivePane = 0
	}
	return w.Panes[w.ActivePane]
}

func (w *WindowController) activeTab() *EditorTab {
	return w.activePane().activeTab()
}

// syncActivePointers 将 WindowController 的快捷指针同步到当前活动窗格的活动标签页，
// 保持侧边栏大纲、底栏统计、插件命令、快捷键与单测访问完全兼容。
func (w *WindowController) syncActivePointers() {
	tab := w.activeTab()
	if tab == nil {
		return
	}
	prev := w.lastActiveTab
	if prev != nil && prev != tab {
		if prev.IsPDF && prev.PDF != nil {
			prev.PDF.CommitFreeText()
			prev.PDF.CloseEditPopover()
			stillVisible := false
			if w.SplitMode != SplitNone {
				otherIdx := 1 - w.ActivePane
				if otherIdx >= 0 && otherIdx < len(w.Panes) && w.Panes[otherIdx] != nil {
					if ot := w.Panes[otherIdx].activeTab(); ot != nil && ot.PDF == prev.PDF {
						stillVisible = true
					}
				}
			}
			if !stillVisible {
				prev.PDF.TrimMemory()
			}
		} else if !prev.IsPDF && prev.LiveUI != nil {
			prevVisible := false
			if w.SplitMode != SplitNone {
				otherIdx := 1 - w.ActivePane
				if otherIdx >= 0 && otherIdx < len(w.Panes) && w.Panes[otherIdx] != nil {
					if ot := w.Panes[otherIdx].activeTab(); ot == prev {
						prevVisible = true
					}
				}
			}
			if !prevVisible {
				if prev.Editor != nil && prev.Editor.Buffer != nil {
					if livepreview.FlushCodeSessions(prev.Editor.Buffer, prev.LiveUI) {
						w.syncTabBufferToHost(prev)
					}
				}
				prev.LiveUI.TrimMemory()
			}
		}
		if w.pdfEditingAnnID != "" {
			w.commitPDFNoteEdit(prev)
		}
		if w.EditingAnnotationID != "" {
			w.commitAnnotationEditForTab(prev)
		}
		if w.mdNotePopAnnID != "" && w.mdNotePopTabID == prev.ID {
			w.closeMarkdownNotePopover()
		}
		if w.AI.open && w.AI.target.tab != tab {
			w.CloseAIInline()
		}
		if w.textColorPicker.open {
			w.textColorPicker.open = false
			w.textColorPicker.caretMode = false
			w.textColorPicker.state.Reset()
		}
		w.ScheduleMemoryReclaim(false)
	}
	w.lastActiveTab = tab
	changed := w.Editor != tab.Editor || w.Host != tab.Host || prev != tab
	w.Host = tab.Host
	w.Editor = tab.Editor
	w.LiveUI = tab.LiveUI
	w.lastObservedEditVer = tab.lastObservedEditVer
	if changed {
		w.cachedValid = false
		if w.Finding {
			w.invalidateFindCache()
			w.recomputeFindMatches()
		}
	}
}

func (w *WindowController) newEditorTab(host DocumentHost, sharedBuf *editor.Buffer, fileNameOrPath string) *EditorTab {
	w.nextTabID++
	buf := sharedBuf
	if buf == nil {
		initial := ""
		if host != nil {
			initial = host.Content()
		}
		buf = editor.NewBuffer(initial)
		if fileNameOrPath == "" && host != nil {
			fileNameOrPath = host.State().Path
		}
		if fileNameOrPath != "" {
			buf.SetLanguage(editor.LanguageFor(fileNameOrPath))
		} else {
			buf.SetLanguage(editor.LanguageFor("document.md"))
		}
	}

	tab := &EditorTab{
		ID:                  w.nextTabID,
		Host:                host,
		lastObservedEditVer: buf.Version(),
		complexMounted:      !isLargeDocBuffer(buf),
		Editor: &editor.State{
			Buffer:          buf,
			SoftWrap:        true,
			LineNumbers:     editor.LineNumbersOff,
			NoIndentGuides:  true,
			NoFolding:       true,
			NoActiveLine:    true,
			NoScrollPastEnd: true,
		},
		LiveUI:     livepreview.NewInteractiveState(),
		CursorAnim: cursoranim.NewTracker(),
	}
	if sharedBuf == nil && buf.Len() > 0 {
		if initOff := livepreview.InitialCaretOffset(buf); initOff > 0 {
			tab.Editor.Select(initOff, initOff)
		}
	}
	tab.Editor.OnInput = func(ev ui.InputEvent) bool {
		return w.handleTabInput(tab, ev)
	}
	tab.Editor.OnDefinition = func(off int) {
		if target, ok := livepreview.LinkTargetAtOffset(tab.Editor.Buffer, off); ok {
			if idx := w.paneIndexOfTab(tab); idx >= 0 && w.ActivePane != idx {
				w.ActivePane = idx
				w.syncActivePointers()
			}
			w.OpenMarkdownLink(target)
		}
	}
	return tab
}

// handleTabInput 统一拦截主编辑器输入事件：
//  1. 点击非活动分屏时立刻切换活动窗格；
//  2. 修复 Markdown 输入 ``` 时因反引号二次自动补全变成 ````（4 个反引号）的问题；
//  3. Markdown 列表（无序 - / * / +、有序 1. / 2.、任务清单 - [ ] 与引用 > ）回车自动续行、空项回车自动退出列表、Tab/Shift+Tab 缩进与反缩进。
func (w *WindowController) handleTabInput(tab *EditorTab, ev ui.InputEvent) bool {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return false
	}
	if ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText {
		tab.pointerSelecting = false
		tab.restoreScrollFrames = 0
	}
	if ev.Kind == ui.InputPointerDown {
		w.clearTypingStyle(tab)
		if w.textColorPicker.caretMode {
			w.textColorPicker.open = false
			w.textColorPicker.caretMode = false
			w.textColorPicker.state.Reset()
		}
		tab.restoreScrollFrames = 0
		w.findScrollConverge = 0
		if idx := w.paneIndexOfTab(tab); idx >= 0 && w.ActivePane != idx {
			w.ActivePane = idx
			w.syncActivePointers()
			w.syncWindowTitle()
		}
		tab.pointerSelecting = ev.Button == 0
		// 记录单击起点，待松手确认未拖拽划选时检查是否点击了已标注段落以直接跳转对应批注
		if ev.Button == 0 && ev.Clicks == 1 && ev.Mods == 0 {
			tab.annClickArmed = true
			tab.annClickX = ev.X
			tab.annClickY = ev.Y
		} else {
			tab.annClickArmed = false
		}
		// 点击正文其他段落时，若数学公式、表格、代码块或提示框正处于编辑/激活态，自动提交并退出（确保聚焦模式立刻跟随新点击的段落）
		if tab.LiveUI != nil {
			tab.LiveUI.ClearCodeSelections(-1)
			if tab.LiveUI.MathLine >= 0 {
				livepreview.CommitMathEditor(tab.Editor.Buffer, tab.LiveUI, func() {
					w.syncTabBufferToHost(tab)
				})
			}
			if tab.LiveUI.TableLine >= 0 {
				tab.LiveUI.CloseTableEditor()
			}
			if tab.LiveUI.CodeLine >= 0 {
				for _, sess := range tab.LiveUI.CodeSessions {
					if sess != nil {
						sess.NeedFocus = false
					}
				}
				tab.LiveUI.CodeLine = -1
				tab.LiveUI.Rev++
			}
			if tab.LiveUI.AlertLine >= 0 {
				tab.LiveUI.CloseAlertEditor()
			}
			if tab.LiveUI.QuoteLine >= 0 {
				tab.LiveUI.CloseQuoteEditor()
			}
			if tab.LiveUI.DetailsLine >= 0 {
				tab.LiveUI.CloseDetailsEditor()
			}
		}
		return false
	}
	if ev.Kind == ui.InputPointerUp {
		tab.pointerSelecting = false
	}
	if ev.Kind == ui.InputPointerUp && ev.Button == 0 {
		armed := tab.annClickArmed
		tab.annClickArmed = false
		if armed && !ev.Canceled && w.currentConfig().ShowAnnotations {
			dx := ev.X - tab.annClickX
			if dx < 0 {
				dx = -dx
			}
			dy := ev.Y - tab.annClickY
			if dy < 0 {
				dy = -dy
			}
			if dx <= 4 && dy <= 4 {
				if sels := tab.Editor.Selections(); len(sels) == 1 && sels[0].Start() == sels[0].End() {
					if note := w.findExactTextAnnotationAtOffset(tab, sels[0].Head); note != nil {
						if w.EditingAnnotationID == note.ID {
							w.commitActiveAnnotationEdit()
						}
						w.OpenMarkdownNotePopover(tab, note.ID)
						if w.AnnotationPanelOpen {
							w.RightDrawerTab = "notes"
							w.ActiveAnnotationID = note.ID
							w.AnnotationScrollPending = true
							if w.NoteFilterKind != "" && note.Kind != w.NoteFilterKind {
								w.NoteFilterKind = ""
							}
							if w.NoteFilterColor != "" && annotations.NormalizeColor(note.Color) != w.NoteFilterColor {
								w.NoteFilterColor = ""
							}
							tab.NotesRev++
						}
					}
				}
			}
		}
		return false
	}
	// 0. Ctrl / Cmd + 鼠标滚轮缩放编辑器正文字号（12 ~ 24 px，防抖落盘不卡顿）；普通滚轮取消查找自动收敛
	if ev.Kind == ui.InputScroll {
		tab.restoreScrollFrames = 0
		w.findScrollConverge = 0
		if tab.LiveUI != nil {
			tab.LiveUI.CancelScrollPin()
		}
	}
	if w.handleFontZoomScroll(ev) {
		return true
	}
	if w.handleLivePreviewClipboard(tab, ev) {
		return true
	}
	// 0.25 Markdown 批注撤销 / 重做（正文版本未变或编辑器无可撤回内容时优先撤回高亮/样式/删除）
	if (tab.LiveUI == nil || !tab.LiveUI.HasActiveSubEditor()) && w.EditingAnnotationID == "" && w.mdNotePopEditingID == "" && !w.Finding {
		if ev.Kind == ui.InputKeyDown && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 && (ev.Mods&ui.Alt) == 0 {
			if ev.Key == ui.KeyZ && (ev.Mods&ui.Shift) == 0 && w.canUndoAnnotation(tab) {
				return w.UndoAnnotation(tab)
			}
			if ((ev.Key == ui.KeyZ && (ev.Mods&ui.Shift) != 0) || (ev.Key == ui.KeyY && (ev.Mods&ui.Shift) == 0)) && w.canRedoAnnotation(tab) {
				return w.RedoAnnotation(tab)
			}
		}
		if ev.Kind == ui.InputCommand {
			if ev.Text == "undo" && w.canUndoAnnotation(tab) {
				return w.UndoAnnotation(tab)
			}
			if ev.Text == "redo" && w.canRedoAnnotation(tab) {
				return w.RedoAnnotation(tab)
			}
		}
	}
	if tab.Editor.ReadOnly {
		return false
	}
	// Clear armed typing style before paste/undo/redo/cut/selectAll can return early (e.g. image paste).
	if ev.Kind == ui.InputCommand {
		switch ev.Text {
		case "undo", "redo", "paste", "pasteAndMatchStyle", "cut", "selectAll":
			w.clearTypingStyle(tab)
		}
	}
	if ev.Kind == ui.InputKeyDown && ev.Mods == ui.Shift && (ev.Key == ui.KeyInsert || ev.Key == ui.KeyDelete) {
		w.clearTypingStyle(tab)
	}
	if ev.Kind == ui.InputKeyDown && ev.Mods&(ui.Ctrl|ui.Cmd) != 0 && ev.Mods&ui.Alt == 0 {
		switch ev.Key {
		case ui.KeyZ, ui.KeyY, ui.KeyV, ui.KeyX, ui.KeyA:
			w.clearTypingStyle(tab)
		}
	}
	// 0.5 快捷键 Ctrl+V / Ctrl+Shift+V / 系统粘贴命令：优先识别剪贴板截图并保存插入
	if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyV && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 && (ev.Mods&ui.Alt) == 0 {
		if (ev.Mods & ui.Shift) != 0 {
			w.pasteClipboardImageIntoTab(tab, false)
			return true
		}
		if strings.TrimSpace(readClipboardText()) == "" {
			if w.pasteClipboardImageIntoTab(tab, true) {
				return true
			}
		}
	}
	if ev.Kind == ui.InputCommand && (ev.Text == "paste" || ev.Text == "pasteAndMatchStyle") {
		if strings.TrimSpace(readClipboardText()) == "" {
			if w.pasteClipboardImageIntoTab(tab, true) {
				return true
			}
		}
	}
	if w.handleReplacedBlockBoundaryInput(tab, ev) {
		return true
	}
	// 1. 修复代码块输入 ``` 时自动补全为 ```` 的问题：
	if ev.Kind == ui.InputText && ev.Text == "`" {
		sels := tab.Editor.Selections()
		if len(sels) == 1 && sels[0].Start() == sels[0].End() {
			b := tab.Editor.Buffer
			off := sels[0].Head
			pos := b.Pos(off)
			lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
			before := b.Slice(lineStart, off)
			if strings.HasSuffix(before, "``") {
				b.Edit(editor.Edit{Start: off, End: off, Text: "`"})
				tab.Editor.Select(off+1, off+1)
				return true
			}
		}
	}
	// 1.5 行首/行间 "/" 与 "\" 快捷组件菜单键盘导航（↑ / ↓ 自动滚入视口 / Enter / Esc）
	if !w.Palette.Open && !w.Settings.Open && !w.Finding && !w.WorkspaceSearchOpen && !w.QuickFinderOpen {
		if trig, ok := detectActiveSlashQuery(tab); ok &&
			!(w.slashDismissedVer == tab.Editor.Buffer.Version() && w.slashDismissedLine == trig.lineIdx) {
			if cmds := filterSlashCommands(trig.query, trig.isMidLine, w.currentConfig().SlashCommandOrder); len(cmds) > 0 && ev.Kind == ui.InputKeyDown && ev.Mods == 0 {
				switch ev.Key {
				case ui.KeyDown:
					w.slashSelected = (w.slashSelected + 1) % len(cmds)
					w.slashScrollPending = true
					return true
				case ui.KeyUp:
					w.slashSelected = (w.slashSelected - 1 + len(cmds)) % len(cmds)
					w.slashScrollPending = true
					return true
				case ui.KeyEnter:
					idx := w.slashSelected
					if idx < 0 || idx >= len(cmds) {
						idx = 0
					}
					w.executeSlashCommand(tab, trig, cmds[idx])
					return true
				case ui.KeyEscape:
					w.slashDismissedVer = tab.Editor.Buffer.Version()
					w.slashDismissedLine = trig.lineIdx
					return true
				}
			}
		}

		// 1.6 双向链接 [[WikiLink]] 自动补全浮层键盘导航（↑ / ↓ / Enter / Tab / Esc）
		if wtrig, ok := detectActiveWikiLinkQuery(tab); ok &&
			!(w.wikiDismissedVer == tab.Editor.Buffer.Version() && w.wikiDismissedLine == wtrig.lineIdx) {
			if items := w.filterWikiLinkCandidates(wtrig.query); len(items) > 0 && ev.Kind == ui.InputKeyDown && ev.Mods == 0 {
				switch ev.Key {
				case ui.KeyDown:
					w.wikiSelected = (w.wikiSelected + 1) % len(items)
					w.wikiScrollPending = true
					return true
				case ui.KeyUp:
					w.wikiSelected = (w.wikiSelected - 1 + len(items)) % len(items)
					w.wikiScrollPending = true
					return true
				case ui.KeyEnter, ui.KeyTab:
					idx := w.wikiSelected
					if idx < 0 || idx >= len(items) {
						idx = 0
					}
					w.executeWikiLinkCompletion(tab, wtrig, items[idx])
					return true
				case ui.KeyEscape:
					w.wikiDismissedVer = tab.Editor.Buffer.Version()
					w.wikiDismissedLine = wtrig.lineIdx
					return true
				}
			}
		}
	}
	// 1.8 即时渲染模式下，按 ↑ / ↓ 经过块级数学公式（$$...$$）或分隔线（--- / <hr />）时直接跳过，进入引用块时原地聚焦尾部，绝不退回 Markdown 源码
	if w.currentConfig().EnableLivePreview && ev.Kind == ui.InputKeyDown && ev.Mods == 0 && (ev.Key == ui.KeyDown || ev.Key == ui.KeyUp) {
		if w.handleDisplayMathVerticalSkip(tab, ev.Key == ui.KeyDown) {
			return true
		}
		if w.handleBlockquoteVerticalEnter(tab, ev.Key == ui.KeyDown) {
			return true
		}
	}
	// 1.9 即时渲染模式下，在分隔线（--- / *** / ___ / <hr />）下一行行首按 Backspace 直接删除整条分隔线
	if w.currentConfig().EnableLivePreview && ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyBackspace {
		sels := tab.Editor.Selections()
		if len(sels) == 1 && sels[0].Start() == sels[0].End() {
			pos := tab.Editor.Buffer.Pos(sels[0].Head)
			if pos.Col == 0 && pos.Line > 0 && livepreview.HorizontalRuleAt(tab.Editor.Buffer, pos.Line-1) {
				if livepreview.DeleteHorizontalRuleLine(tab.Editor, pos.Line-1, func() { w.syncTabBufferToHost(tab) }) {
					return true
				}
			}
		}
	}
	if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) && w.deleteListRows(tab) {
		return true
	}
	// 1.95 即时渲染模式下保护隐藏的行内样式与颜色标签边界（Backspace/Delete 不误伤标签、删空自动清理空标签）
	if w.currentConfig().EnableLivePreview && canChangeTextColor(tab) {
		if ev.Kind == ui.InputCommand && ev.Text == "delete" {
			if livepreview.DeleteInlineBoundary(tab.Editor, false) {
				w.syncTabBufferToHost(tab)
				if tab.typingStyleArmed {
					w.markTypingStyleSynced(tab, -1, 0)
				}
				return true
			}
		}
		if ev.Kind == ui.InputKeyDown && ev.Mods == 0 {
			switch ev.Key {
			case ui.KeyBackspace, ui.KeyDelete:
				if livepreview.DeleteInlineBoundary(tab.Editor, ev.Key == ui.KeyDelete) {
					w.syncTabBufferToHost(tab)
					if tab.typingStyleArmed {
						w.markTypingStyleSynced(tab, -1, 0)
					}
					return true
				}
			case ui.KeyRight:
				sels := tab.Editor.Selections()
				if len(sels) == 1 {
					if sels[0].Start() != sels[0].End() {
						if tab.typingStyleArmed && tab.typingStyleVer == tab.Editor.Buffer.Version() && tab.typingStyleOff == sels[0].End() {
							// Keep armed so pressing → after coloring a selection continues that color.
						}
					} else if tab.typingStyleArmed {
						if livepreview.StepOutInlineEnd(tab.Editor) {
							w.clearTypingStyle(tab)
							return true
						}
					}
				}
			case ui.KeyLeft, ui.KeyUp, ui.KeyDown:
				w.clearTypingStyle(tab)
			case ui.KeyEscape:
				if tab.typingStyleArmed && !w.Palette.Open && !w.Settings.Open && !w.Finding &&
					!w.WorkspaceSearchOpen && !w.QuickFinderOpen && !(w.textColorPicker.open && w.textColorPicker.tabID == tab.ID) {
					livepreview.StepOutInlineEnd(tab.Editor)
					w.clearTypingStyle(tab)
					return true
				}
			}
		}
		if ev.Kind == ui.InputText && ev.Text != "" && ev.Text != "/" && ev.Text != "\\" {
			w.syncArmedTypingStyleOnBufferChange(tab)
			if _, inSlash := detectActiveSlashQuery(tab); !inSlash {
				if _, inWiki := detectActiveWikiLinkQuery(tab); !inWiki {
					if style, armed := w.effectiveTypingStyle(tab); armed {
						if livepreview.InsertStyledText(tab.Editor, ev.Text, style) {
							w.syncTabBufferToHost(tab)
							w.markTypingStyleSynced(tab, -1, 0)
							return true
						}
					}
				}
			}
		}
	}
	// 2. Markdown 无序列表 / 有序列表 / 任务清单 / 引用块：回车自动续行与空项退出
	if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEnter && ev.Mods == 0 {
		w.clearTypingStyle(tab)
		if w.handleMarkdownListEnter(tab) {
			return true
		}
		if w.currentConfig().EnableLivePreview && canChangeTextColor(tab) {
			if livepreview.PrepareEnterInInlineWrappers(tab.Editor) {
				w.syncTabBufferToHost(tab)
				return true
			}
		}
	}
	// 3. 列表行按 Tab / Shift+Tab 自动缩进/反缩进（支持嵌套子列表）
	if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyTab && (ev.Mods == 0 || ev.Mods == ui.Shift) {
		if w.handleMarkdownListIndent(tab, ev.Mods == ui.Shift) {
			return true
		}
	}
	return false
}

func replacedBlockInsertTarget(b *editor.Buffer, first, last, curLine int) (insertOff int, insertAbove bool) {
	if curLine == last && last == b.LineCount()-1 {
		return b.Len(), false
	}
	if curLine == first {
		return b.Offset(editor.Pos{Line: first, Col: 0}), true
	}
	return b.Offset(editor.Pos{Line: last, Col: len(b.Line(last))}), false
}

func (w *WindowController) escapeReplacedBlockForEdit(tab *EditorTab, text string) bool {
	if tab == nil || tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil || tab.Editor.ReadOnly || !w.currentConfig().EnableLivePreview {
		return false
	}
	if tab.LiveUI != nil && tab.LiveUI.HasActiveSubEditor() {
		return false
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].Start() != sels[0].End() {
		return false
	}
	b := tab.Editor.Buffer
	pos := b.Pos(sels[0].Head)
	first, last, ok := livepreview.ReplacedBlockSpanAt(b, pos.Line)
	if !ok {
		return false
	}
	insertOff, above := replacedBlockInsertTarget(b, first, last, pos.Line)
	if above {
		b.Edit(editor.Edit{Start: insertOff, End: insertOff, Text: text + "\n"})
		caret := insertOff + len(text)
		tab.Editor.Select(caret, caret)
	} else {
		b.Edit(editor.Edit{Start: insertOff, End: insertOff, Text: "\n" + text})
		caret := insertOff + 1 + len(text)
		tab.Editor.Select(caret, caret)
	}
	w.syncTabBufferToHost(tab)
	return true
}

func (w *WindowController) handleReplacedBlockBoundaryInput(tab *EditorTab, ev ui.InputEvent) bool {
	if tab == nil || tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil || tab.Editor.ReadOnly || !w.currentConfig().EnableLivePreview {
		return false
	}
	if tab.LiveUI != nil && tab.LiveUI.HasActiveSubEditor() {
		return false
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].Start() != sels[0].End() {
		return false
	}
	b := tab.Editor.Buffer
	pos := b.Pos(sels[0].Head)
	first, last, ok := livepreview.ReplacedBlockSpanAt(b, pos.Line)
	isDeleteCmd := ev.Kind == ui.InputCommand && ev.Text == "delete"
	isAnyBackspace := (ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyBackspace) || isDeleteCmd
	if !ok {
		lineTrimmedRight := strings.TrimRight(b.Line(pos.Line), "\r")
		nonEmpty := strings.TrimSpace(lineTrimmedRight) != ""
		if isAnyBackspace && pos.Col == 0 && pos.Line > 0 && nonEmpty {
			if !livepreview.HorizontalRuleAt(b, pos.Line-1) {
				if _, _, prevReplaced := livepreview.ReplacedBlockSpanAt(b, pos.Line-1); prevReplaced {
					return true
				}
			}
		}
		isForwardDelete := ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyDelete && ev.Mods != ui.Shift
		if isForwardDelete && pos.Col >= len(lineTrimmedRight) && pos.Line+1 < b.LineCount() && nonEmpty {
			if !livepreview.HorizontalRuleAt(b, pos.Line+1) {
				if _, _, nextReplaced := livepreview.ReplacedBlockSpanAt(b, pos.Line+1); nextReplaced {
					return true
				}
			}
		}
		return false
	}
	if ev.Kind == ui.InputText && ev.Text != "" {
		return w.escapeReplacedBlockForEdit(tab, ev.Text)
	}
	if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEnter && (ev.Mods&ui.Alt) == 0 {
		return w.escapeReplacedBlockForEdit(tab, "")
	}
	isTextPaste := (ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyV && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 && (ev.Mods&(ui.Alt|ui.Shift)) == 0) ||
		(ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyInsert && ev.Mods == ui.Shift) ||
		(ev.Kind == ui.InputCommand && (ev.Text == "paste" || ev.Text == "pasteAndMatchStyle"))
	if isTextPaste {
		w.escapeReplacedBlockForEdit(tab, "")
		return false
	}
	isPlainOrShiftBackspace := (ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyBackspace && (ev.Mods == 0 || ev.Mods == ui.Shift)) || isDeleteCmd
	if isPlainOrShiftBackspace {
		if pos.Line == first && pos.Col == 0 && first > 0 && strings.TrimSpace(strings.TrimRight(b.Line(first-1), "\r")) == "" {
			return false
		}
		if first == last && livepreview.HorizontalRuleAt(b, first) {
			return livepreview.DeleteHorizontalRuleLine(tab.Editor, first, func() { w.syncTabBufferToHost(tab) })
		}
		return true
	}
	if ev.Kind == ui.InputCommand && ev.Text == "cut" {
		return true
	}
	if ev.Kind == ui.InputKeyDown {
		switch ev.Key {
		case ui.KeyBackspace, ui.KeyDelete, ui.KeyTab:
			return true
		case ui.KeyX:
			if (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 && (ev.Mods&(ui.Alt|ui.Shift)) == 0 {
				return true
			}
		case ui.KeyK:
			if (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 && (ev.Mods&ui.Shift) != 0 {
				return true
			}
		case ui.KeyUp, ui.KeyDown:
			if (ev.Mods&ui.Alt) != 0 && (ev.Mods&(ui.Ctrl|ui.Cmd)) == 0 {
				return true
			}
		case ui.KeyBracketLeft, ui.KeyBracketRight:
			if (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 && (ev.Mods&(ui.Alt|ui.Shift)) == 0 {
				return true
			}
		case ui.KeyJ, ui.KeyT:
			if ev.Mods == ui.Ctrl {
				return true
			}
		}
	}
	return false
}

// handleLivePreviewClipboard 在即时渲染模式下复制/剪切时补齐因隐藏语法标记而被跳过边界的 Markdown 源码。
func (w *WindowController) handleLivePreviewClipboard(tab *EditorTab, ev ui.InputEvent) bool {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil || tab.IsPDF || !w.currentConfig().EnableLivePreview {
		return false
	}
	isCopy, isCut := false, false
	switch ev.Kind {
	case ui.InputCommand:
		switch ev.Text {
		case "copy":
			isCopy = true
		case "cut":
			isCut = true
		}
	case ui.InputKeyDown:
		switch {
		case (ev.Key == ui.KeyC && (ev.Mods == ui.Ctrl || ev.Mods == ui.Cmd)) || (ev.Key == ui.KeyInsert && ev.Mods == ui.Ctrl):
			isCopy = true
		case (ev.Key == ui.KeyX && (ev.Mods == ui.Ctrl || ev.Mods == ui.Cmd)) || (ev.Key == ui.KeyDelete && ev.Mods == ui.Shift):
			isCut = true
		}
	}
	if !isCopy && !isCut {
		return false
	}
	if isCut && tab.Editor.ReadOnly {
		return false
	}
	sels := tab.Editor.Selections()
	expanded, changed := livepreview.ExpandSelectionsForMarkdownCopy(tab.Editor.Buffer, sels)
	if !changed {
		return false
	}
	if isCopy {
		orig := append([]editor.Selection(nil), sels...)
		tab.Editor.SetSelections(expanded...)
		ok := tab.Editor.Run(editor.Copy)
		tab.Editor.SetSelections(orig...)
		return ok
	}
	tab.Editor.SetSelections(expanded...)
	return tab.Editor.Run(editor.Cut)
}

// handleFontZoomScroll 响应 Ctrl / Cmd + 鼠标滚轮缩放编辑器正文字号（向上滚放大、向下滚缩小）。
func (w *WindowController) handleFontZoomScroll(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || (ev.Mods&(ui.Ctrl|ui.Cmd)) == 0 || ev.DY == 0 {
		return false
	}
	if !ev.Time.IsZero() && ev.Time.Equal(w.lastZoomEvTime) {
		return true
	}
	w.lastZoomEvTime = ev.Time
	// 普通鼠标滚轮单格滚动幅度较大（>=12 DIP）直接步进 1 px；高精度触控板小增量则累积到阈值再步进
	const trackpadStep = float32(20)
	delta := 0
	if ev.DY <= -12 {
		delta = 1
		w.fontZoomAccum = 0
	} else if ev.DY >= 12 {
		delta = -1
		w.fontZoomAccum = 0
	} else {
		if (w.fontZoomAccum > 0 && ev.DY < 0) || (w.fontZoomAccum < 0 && ev.DY > 0) {
			w.fontZoomAccum = 0
		}
		w.fontZoomAccum += ev.DY
		if w.fontZoomAccum <= -trackpadStep {
			delta = 1
			w.fontZoomAccum = 0
		} else if w.fontZoomAccum >= trackpadStep {
			delta = -1
			w.fontZoomAccum = 0
		}
	}
	if delta != 0 {
		w.updateConfigLive(func(c *config.Config) {
			c.FontSize += delta
		})
	}
	return true
}

// handleDisplayMathVerticalSkip 当光标位于块级数学公式（$$...$$）或水平分隔线（--- / <hr />）
// 上一行按 ↓ 或下一行按 ↑ 时，直接跨过不可原地编辑块跳到另一侧正文行，避免停留或退回源码。
func (w *WindowController) handleDisplayMathVerticalSkip(tab *EditorTab, down bool) bool {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return false
	}
	handled, modified := livepreview.SkipNonEditableBlockVertical(tab.Editor, down, false)
	if modified {
		w.syncTabBufferToHost(tab)
	}
	return handled
}

func (w *WindowController) handleBlockquoteVerticalEnter(tab *EditorTab, down bool) bool {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil || tab.LiveUI == nil {
		return false
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].Start() != sels[0].End() {
		return false
	}
	b := tab.Editor.Buffer
	head := sels[0].Head
	curLine := b.Pos(head).Line
	lineRaw := strings.TrimRight(b.Line(curLine), "\r")
	lineStart := b.Offset(editor.Pos{Line: curLine, Col: 0})
	lineEnd := lineStart + len(lineRaw)

	if down {
		if rCur, ok1 := tab.Editor.Rect(head); ok1 {
			if rEnd, ok2 := tab.Editor.Rect(lineEnd); ok2 && rCur.Y+rCur.H*0.5 < rEnd.Y {
				return false
			}
		}
	} else {
		if rCur, ok1 := tab.Editor.Rect(head); ok1 {
			if rStart, ok2 := tab.Editor.Rect(lineStart); ok2 && rCur.Y > rStart.Y+2 {
				return false
			}
		}
	}
	if _, _, _, _, _, inBQ := livepreview.BlockquoteSpanAt(b, curLine); inBQ {
		return false
	}
	targetLine := curLine - 1
	if down {
		targetLine = curLine + 1
	}
	if targetLine < 0 || targetLine >= b.LineCount() {
		return false
	}
	first, last, isAlert, bodyText, bodyLineCount, ok := livepreview.BlockquoteSpanAt(b, targetLine)
	if !ok {
		return false
	}
	targetBodyLine := max(0, bodyLineCount-1)
	if down {
		targetBodyLine = 0
	}
	if viewH := tab.Editor.ViewportHeight(); viewH > 40 {
		scrollY := tab.Editor.ScrollY()
		top := tab.Editor.LineTop(first)
		bot := tab.Editor.LineTop(min(b.LineCount(), last+1))
		if top < scrollY {
			tab.Editor.SetScrollY(max(0, top-16))
		} else if bot > scrollY+viewH {
			tab.Editor.SetScrollY(max(0, bot-viewH+16))
		}
	}
	if isAlert {
		tab.LiveUI.OpenAlertEditor(first, bodyText, targetBodyLine)
	} else {
		tab.LiveUI.OpenQuoteEditor(first, bodyText, targetBodyLine)
	}
	return true
}

func (w *WindowController) handleMarkdownListEnter(tab *EditorTab) bool {
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].Start() != sels[0].End() {
		return false
	}
	b := tab.Editor.Buffer
	off := sels[0].Head
	pos := b.Pos(off)
	if protectedListLine(b, pos.Line, w.currentConfig().TabWidth) {
		return false
	}
	lineRaw := strings.TrimRight(b.Line(pos.Line), "\r")
	lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
	lineEnd := lineStart + len(lineRaw)
	col := off - lineStart

	item := mdlist.Parse(lineRaw)
	var nextPrefix, body string
	switch {
	case reMDTaskLine.MatchString(lineRaw):
		m := reMDTaskLine.FindStringSubmatch(lineRaw)
		nextPrefix = m[1] + m[2] + " [ ] "
		body = m[3]
	case item.Marker != "":
		nextPrefix = lineRaw[:item.End()+1]
		body = lineRaw[len(nextPrefix):]
	case reMDQuoteLine.MatchString(lineRaw):
		m := reMDQuoteLine.FindStringSubmatch(lineRaw)
		nextPrefix = m[1] + m[2] + " "
		body = m[3]
	default:
		return false
	}

	// 光标位于前缀之前时不拦截，按普通换行处理
	if col < len(nextPrefix) {
		return false
	}
	// 在空白子项上回车先退一级，顶层空项再退出列表。
	if strings.TrimSpace(body) == "" && col == len(lineRaw) {
		if item.Indent != "" {
			return w.handleMarkdownListIndent(tab, true)
		}
		b.Edit(editor.Edit{Start: lineStart, End: lineEnd, Text: ""})
		tab.Editor.Select(lineStart, lineStart)
		w.syncTabBufferToHost(tab)
		return true
	}

	editStart, editEnd := off, off
	var inlineClose, midWS, inlineReopen string
	if w.currentConfig().EnableLivePreview && canChangeTextColor(tab) {
		if es, ee, cMarks, mw, rMarks, ok := livepreview.InlineEnterSplitAt(tab.Editor); ok {
			editStart, editEnd = es, ee
			inlineClose, midWS, inlineReopen = cMarks, mw, rMarks
		} else {
			editStart = tab.Editor.Selection().Head
			editEnd = editStart
		}
	}
	insert := inlineClose + midWS + "\n" + nextPrefix + inlineReopen
	b.Transact(func() {
		b.Edit(editor.Edit{Start: editStart, End: editEnd, Text: insert})
		// Keep caret before inlineReopen so typing on the new line starts in default style.
		caret := editStart + len(inlineClose) + len(midWS) + 1 + len(nextPrefix)
		tab.Editor.Select(caret, caret)
		renumberList(b, pos.Line+1, w.currentConfig().TabWidth, item)
	})
	w.syncTabBufferToHost(tab)
	return true
}

func (w *WindowController) paneIndexOfTab(target *EditorTab) int {
	for i, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, t := range pane.Tabs {
			if t == target {
				return i
			}
		}
	}
	return -1
}

// findTabByPathInOtherPane 查找另一个分屏窗格中是否已打开同一路径文件，以便共享同一 Buffer 实时同步编辑。
func (w *WindowController) findTabByPathInOtherPane(excludePane int, abs string) *EditorTab {
	if abs == "" {
		return nil
	}
	for i, pane := range w.Panes {
		if i == excludePane || pane == nil {
			continue
		}
		for _, t := range pane.Tabs {
			if t != nil && t.Host != nil {
				p := t.Host.State().Path
				if p != "" && strings.EqualFold(filepath.Clean(p), abs) {
					return t
				}
			}
		}
	}
	return nil
}

func (w *WindowController) isHostShared(host DocumentHost, excludeTab *EditorTab) bool {
	if host == nil {
		return false
	}
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, t := range pane.Tabs {
			if t != nil && t != excludeTab && t.Host == host {
				return true
			}
		}
	}
	return false
}

// isSameFolderOrWorkspace 判断目标文件是否与当前打开文件处于同一文件夹、当前多项目工作区任一根目录或阅读架中。
func (w *WindowController) isSameFolderOrWorkspace(abs string) bool {
	targetDir := filepath.Clean(filepath.Dir(abs))
	if tab := w.activeTab(); tab != nil && tab.Host != nil {
		if curPath := tab.Host.State().Path; curPath != "" {
			curDir := filepath.Clean(filepath.Dir(curPath))
			if strings.EqualFold(curDir, targetDir) {
				return true
			}
		}
	}
	cfg := w.currentConfig()
	for _, root := range w.activeWorkspaceRoots(cfg) {
		if root != "" && isSubPath(root, abs) {
			return true
		}
	}
	if _, item := cfg.FindReadingShelfItem(abs); item != nil {
		return true
	}
	return false
}

// OpenFileInNewTab 强制在当前活动窗格的新标签页中打开文件（若已打开则直接激活该标签页）。
func (w *WindowController) OpenFileInNewTab(path string) error {
	return w.openFileWithMode(w.ActivePane, path, true)
}

// OpenFileInSplit 在指定分屏方向（左右或上下）的副窗格中打开目标文件。
func (w *WindowController) OpenFileInSplit(path string, mode SplitMode) error {
	if mode == SplitNone {
		return w.OpenFileInPlace(path)
	}
	if w.Panes[1] == nil {
		w.Panes[1] = &EditorPane{ID: 1}
	}
	w.SplitMode = mode
	if w.SplitRatio < 15 || w.SplitRatio > 85 {
		w.SplitRatio = 50
	}
	w.ActivePane = 1
	return w.openFileWithMode(1, path, true)
}

func (w *WindowController) openFileWithMode(paneIdx int, path string, forceNewTab bool) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	if paneIdx < 0 || paneIdx > 1 {
		paneIdx = 0
	}
	if w.Panes[paneIdx] == nil {
		w.Panes[paneIdx] = &EditorPane{ID: paneIdx}
	}
	pane := w.Panes[paneIdx]
	w.ActivePane = paneIdx

	// 1. 若目标文件已在本窗格某个标签页中打开，直接切换过去；
	// 若此前因历史原因误以文本标签打开了 PDF，原地替换为原生 PDF 渲染标签页。
	for i, t := range pane.Tabs {
		if t != nil && t.Host != nil {
			p := t.Host.State().Path
			if p != "" && strings.EqualFold(filepath.Clean(p), abs) {
				if workspace.IsPDFFile(abs) && !t.IsPDF {
					if newTab, pdfErr := w.newPDFTab(abs); pdfErr == nil && newTab != nil {
						pane.Tabs[i] = newTab
						t = newTab
					}
				}
				if pane.ActiveIdx != i {
					w.observeTabReadingPosition(pane.activeTab())
					w.autoSaveTabIfNeeded(pane.activeTab())
				}
				pane.ActiveIdx = i
				t.needFocus = true
				w.syncActivePointers()
				w.syncWindowTitle()
				w.runOnUI(func() {})
				return nil
			}
		}
	}

	curTab := pane.activeTab()
	prevSnap := w.captureTabPosition(curTab)
	if !w.autoSaveTabIfNeeded(curTab) {
		forceNewTab = true
	}

	// 判断是否应当打开新标签页还是原地替换当前标签页
	cfg := w.currentConfig()
	isInitialPlaceholder := curTab != nil && len(pane.Tabs) == 1 &&
		curTab.Host != nil && curTab.Host.State().Path == "" && !curTab.Host.State().Edited
	sameFolder := w.isSameFolderOrWorkspace(abs)
	openAsNewTab := len(pane.Tabs) == 0 || (!isInitialPlaceholder && (forceNewTab || (sameFolder && cfg.SameFolderOpenMode != config.OpenModeReplace)))

	// 若目标文件为 PDF，走原生 GPU PDF 视图管线（绝不将二进制 PDF 文本写入 Markdown 编辑器）
	if workspace.IsPDFFile(abs) {
		newTab, pdfErr := w.newPDFTab(abs)
		if pdfErr != nil {
			return pdfErr
		}
		if openAsNewTab {
			pane.Tabs = append(pane.Tabs, newTab)
			pane.ActiveIdx = len(pane.Tabs) - 1
		} else if curTab != nil {
			w.closeTabPDFIfUnused(curTab)
			pane.Tabs[pane.ActiveIdx] = newTab
		}
	} else if other := w.findTabByPathInOtherPane(paneIdx, abs); other != nil { // 若另一分屏窗格已打开同一文件，共享同一 Host 与 Buffer 以便双屏实时同步
		if openAsNewTab {
			newTab := w.newEditorTab(other.Host, other.Editor.Buffer, abs)
			newTab.needFocus = true
			pane.Tabs = append(pane.Tabs, newTab)
			pane.ActiveIdx = len(pane.Tabs) - 1
		} else if curTab != nil {
			w.closeTabPDFIfUnused(curTab)
			newTab := w.newEditorTab(other.Host, other.Editor.Buffer, abs)
			newTab.needFocus = true
			pane.Tabs[pane.ActiveIdx] = newTab
		}
	} else {
		if openAsNewTab {
			mgr := docstore.New("", filepath.Base(abs))
			w.bindDocManagerRefresh(mgr)
			var text string
			openErr := w.Guard.RunWithError("docstore", func() error {
				var e error
				text, e = mgr.OpenFile(abs)
				return e
			})
			if openErr != nil {
				return openErr
			}
			newTab := w.newEditorTab(mgr, nil, abs)
			w.replaceTabContent(newTab, text, abs)
			pane.Tabs = append(pane.Tabs, newTab)
			pane.ActiveIdx = len(pane.Tabs) - 1
		} else if curTab != nil {
			// 若当前标签页与其他分屏共享同一 Host，或当前为只读 PDF 标签页，新建独立 docstore.Manager，
			// 避免沿用 pdfDocHost 或连带覆盖另一分屏。
			targetHost := curTab.Host
			shared := w.isHostShared(targetHost, curTab)
			needNewTab := shared || curTab.Host == nil || curTab.IsPDF
			if needNewTab {
				mgr := docstore.New("", filepath.Base(abs))
				w.bindDocManagerRefresh(mgr)
				targetHost = mgr
			}
			var text string
			openErr := w.Guard.RunWithError("docstore", func() error {
				var e error
				text, e = targetHost.OpenFile(abs)
				return e
			})
			if openErr != nil {
				return openErr
			}
			if curTab.IsPDF {
				w.closeTabPDFIfUnused(curTab)
			}
			if needNewTab {
				newTab := w.newEditorTab(targetHost, nil, abs)
				w.replaceTabContent(newTab, text, abs)
				pane.Tabs[pane.ActiveIdx] = newTab
			} else {
				w.replaceTabContent(curTab, text, abs)
			}
		}
	}

	if !openAsNewTab && curTab != nil {
		w.rememberTabPositionOnLeave(prevSnap)
	}
	w.syncActivePointers()
	w.findScrollConverge = 0
	w.restoreReadingPosition(pane.activeTab())

	parentDir := filepath.Dir(abs)
	roots := w.activeWorkspaceRoots(cfg)
	inAnyRoot := false
	for _, r := range roots {
		if r != "" && isSubPath(r, abs) {
			inAnyRoot = true
			break
		}
	}
	_, onShelf := cfg.FindReadingShelfItem(abs)
	// 若已配置统一文档库、已挂载多项目工作区或打开阅读架文档，绝不冲掉当前侧边栏库根目录
	needLoadDir := cfg.ActiveLibraryRoot() == "" && !inAnyRoot && onShelf == nil && len(roots) <= 1
	if needLoadDir {
		w.Sidebar.SetPendingRoot(parentDir)
		if cfg.ShowSidebar && cfg.SidebarTab == config.SidebarFiles {
			w.loadWorkspaceRootAsync(parentDir)
		}
	}
	w.updateConfig(func(c *config.Config) {
		c.AddRecentFile(abs)
		if needLoadDir {
			c.LastWorkspace = parentDir
			c.AddRecentFolder(parentDir)
		}
	})
	w.syncWindowTitle()
	return nil
}

// 未能落盘的标签页必须保留，尤其是尚未解决的外部编辑冲突。
func (w *WindowController) autoSaveTabIfNeeded(tab *EditorTab) bool {
	if tab == nil || tab.Host == nil {
		return true
	}
	st := tab.Host.State()
	if st.Path != "" && st.Edited {
		if st.Conflict {
			return false
		}
		if err := w.saveDocument(tab.Host.Save); err != nil {
			w.notify(i18n.T("已保留未保存的标签页", "Unsaved tab kept open"), err.Error(), "warning")
			return false
		}
	}
	return true
}

func (w *WindowController) bindDocManagerRefresh(mgr *docstore.Manager) {
	if mgr == nil {
		return
	}
	mgr.SetOnChange(func() {
		w.runOnUI(func() {})
	})
}

// SwitchTab 切换指定窗格的活动标签页。
func (w *WindowController) SwitchTab(paneIdx, tabIdx int) {
	if paneIdx < 0 || paneIdx > 1 || w.Panes[paneIdx] == nil {
		return
	}
	pane := w.Panes[paneIdx]
	if tabIdx < 0 || tabIdx >= len(pane.Tabs) {
		return
	}
	w.observeVisibleTabPositions()
	if pane.ActiveIdx != tabIdx {
		w.autoSaveTabIfNeeded(pane.activeTab())
		pane.ActiveIdx = tabIdx
	}
	w.ActivePane = paneIdx
	if tab := pane.activeTab(); tab != nil {
		tab.needFocus = true
	}
	w.syncActivePointers()
	w.syncWindowTitle()
	w.runOnUI(func() {})
}

// CloseTabByID 根据唯一标签 ID 安全关闭对应标签页（供鼠标中键点击等异步事件使用）。
func (w *WindowController) CloseTabByID(paneIdx int, tabID uint64) {
	if paneIdx < 0 || paneIdx > 1 || w.Panes[paneIdx] == nil {
		return
	}
	for i, t := range w.Panes[paneIdx].Tabs {
		if t != nil && t.ID == tabID {
			w.CloseTab(paneIdx, i)
			return
		}
	}
}

// CloseTab 关闭指定窗格中的指定标签页；若该窗格最后一个标签页关闭且处于分屏模式，则自动关闭该分屏。
func (w *WindowController) CloseTab(paneIdx, tabIdx int) {
	if paneIdx < 0 || paneIdx > 1 || w.Panes[paneIdx] == nil {
		return
	}
	pane := w.Panes[paneIdx]
	if tabIdx < 0 || tabIdx >= len(pane.Tabs) {
		return
	}
	closing := pane.Tabs[tabIdx]
	w.rememberTabPositionOnLeave(w.captureTabPosition(closing))
	if !closing.IsPDF && closing.LiveUI != nil && closing.Editor != nil && closing.Editor.Buffer != nil {
		if livepreview.FlushCodeSessions(closing.Editor.Buffer, closing.LiveUI) {
			w.syncTabBufferToHost(closing)
		}
	}
	if !w.isHostShared(closing.Host, closing) && !w.autoSaveTabIfNeeded(closing) {
		return
	}
	if closing.IsPDF && closing.PDF != nil {
		pdfShared := false
		for _, p := range w.Panes {
			if p == nil {
				continue
			}
			for _, t := range p.Tabs {
				if t != nil && t != closing && t.PDF == closing.PDF {
					pdfShared = true
					break
				}
			}
			if pdfShared {
				break
			}
		}
		if !pdfShared {
			closing.PDF.CommitPopoverNoteEdit()
		}
		if w.pdfEditingAnnID != "" && closing == w.activeTab() {
			w.commitPDFNoteEdit(closing)
		}
	} else {
		if closing == w.activeTab() && w.EditingAnnotationID != "" {
			w.commitAnnotationEditForTab(closing)
		}
		if w.mdNotePopAnnID != "" && w.mdNotePopTabID == closing.ID {
			w.closeMarkdownNotePopover()
		}
		if w.AI.open && w.AI.target.tab == closing {
			w.CloseAIInline()
		}
	}
	w.closeTabPDFIfUnused(closing)

	pane.Tabs = append(pane.Tabs[:tabIdx], pane.Tabs[tabIdx+1:]...)
	if !closing.IsPDF && closing.LiveUI != nil {
		closing.LiveUI.Reset()
	}
	w.ScheduleMemoryReclaim(true)
	if len(pane.Tabs) == 0 {
		if w.SplitMode != SplitNone {
			w.CloseSplit(paneIdx)
			return
		}
		mgr := docstore.New("", "Untitled.md")
		w.bindDocManagerRefresh(mgr)
		blank := w.newEditorTab(mgr, nil, "document.md")
		blank.needFocus = true
		pane.Tabs = []*EditorTab{blank}
		pane.ActiveIdx = 0
	} else if pane.ActiveIdx >= len(pane.Tabs) {
		pane.ActiveIdx = len(pane.Tabs) - 1
	} else if tabIdx < pane.ActiveIdx {
		pane.ActiveIdx--
	}

	if w.ActivePane == paneIdx {
		if tab := pane.activeTab(); tab != nil {
			tab.needFocus = true
		}
	}
	w.syncActivePointers()
	w.syncWindowTitle()
	w.runOnUI(func() {})
}

// CloseOtherTabs 关闭指定窗格内除 keepIdx 外的全部其他标签页。
func (w *WindowController) CloseOtherTabs(paneIdx, keepIdx int) {
	if paneIdx < 0 || paneIdx > 1 || w.Panes[paneIdx] == nil {
		return
	}
	pane := w.Panes[paneIdx]
	if keepIdx < 0 || keepIdx >= len(pane.Tabs) {
		return
	}
	keep := pane.Tabs[keepIdx]
	w.observeTabReadingPosition(keep)
	for i, t := range pane.Tabs {
		if i == keepIdx || t == nil {
			continue
		}
		w.rememberTabPositionOnLeave(w.captureTabPosition(t))
		if !t.IsPDF && t.LiveUI != nil && t.Editor != nil && t.Editor.Buffer != nil {
			if livepreview.FlushCodeSessions(t.Editor.Buffer, t.LiveUI) {
				w.syncTabBufferToHost(t)
			}
		}
		if !w.isHostShared(t.Host, t) && !w.autoSaveTabIfNeeded(t) {
			return
		}
	}
	for i, t := range pane.Tabs {
		if i == keepIdx || t == nil {
			continue
		}
		w.closeTabPDFIfUnused(t)
		if !t.IsPDF && t.LiveUI != nil {
			t.LiveUI.Reset()
		}
	}
	pane.Tabs = []*EditorTab{keep}
	pane.ActiveIdx = 0
	w.ActivePane = paneIdx
	keep.needFocus = true
	w.ScheduleMemoryReclaim(true)
	w.syncActivePointers()
	w.syncWindowTitle()
	w.runOnUI(func() {})
}

// CloseActiveTabOrSplit 响应 Ctrl+W：若当前窗格有多个标签页则关闭当前标签页，否则若处于分屏则关闭当前分屏。
func (w *WindowController) CloseActiveTabOrSplit() {
	pane := w.activePane()
	if pane == nil {
		return
	}
	if len(pane.Tabs) > 1 {
		w.CloseTab(w.ActivePane, pane.ActiveIdx)
		return
	}
	if w.SplitMode != SplitNone {
		w.CloseSplit(w.ActivePane)
	}
}

// NextTab / PrevTab 在当前活动窗格的多个标签页之间循环切换。
func (w *WindowController) NextTab() {
	pane := w.activePane()
	if pane == nil || len(pane.Tabs) <= 1 {
		return
	}
	w.SwitchTab(w.ActivePane, (pane.ActiveIdx+1)%len(pane.Tabs))
}

func (w *WindowController) PrevTab() {
	pane := w.activePane()
	if pane == nil || len(pane.Tabs) <= 1 {
		return
	}
	w.SwitchTab(w.ActivePane, (pane.ActiveIdx-1+len(pane.Tabs))%len(pane.Tabs))
}

// SetSplitMode 切换或开启水平（左右）/垂直（上下）分屏；若已处于同一分屏模式则再次调用关闭分屏。
func (w *WindowController) ToggleSplitMode(mode SplitMode) {
	if mode == SplitNone {
		w.CloseSplit(1)
		return
	}
	if w.SplitMode == mode {
		w.CloseSplit(1)
		return
	}
	w.EnsureSplit(mode)
}

// EnsureSplit 开启指定方向的分屏（若已处于另一方向则原地切换布局并保留两侧标签页）。
func (w *WindowController) EnsureSplit(mode SplitMode) {
	if mode == SplitNone {
		w.CloseSplit(1)
		return
	}
	if w.SplitRatio < 15 || w.SplitRatio > 85 {
		w.SplitRatio = 50
	}
	if w.Panes[1] == nil || len(w.Panes[1].Tabs) == 0 {
		src := w.activeTab()
		w.observeTabReadingPosition(src)
		if src != nil {
			path := ""
			if src.Host != nil {
				path = src.Host.State().Path
			}
			var mirror *EditorTab
			if src.IsPDF && path != "" {
				if pdfTab, err := w.newPDFTab(path); err == nil {
					mirror = pdfTab
				}
			}
			if mirror == nil {
				// 副分屏默认与当前文档共享同一 Host & Buffer，可左右/上下对照编辑同一长文档，也可随时点侧边栏切换为另一文档
				mirror = w.newEditorTab(src.Host, src.Editor.Buffer, path)
			}
			mirror.needFocus = true
			w.Panes[1] = &EditorPane{
				ID:        1,
				Tabs:      []*EditorTab{mirror},
				ActiveIdx: 0,
			}
		} else {
			mgr := docstore.New("", "Untitled.md")
			w.bindDocManagerRefresh(mgr)
			blank := w.newEditorTab(mgr, nil, "document.md")
			blank.needFocus = true
			w.Panes[1] = &EditorPane{
				ID:        1,
				Tabs:      []*EditorTab{blank},
				ActiveIdx: 0,
			}
		}
		w.ActivePane = 1
	}
	w.SplitMode = mode
	w.syncActivePointers()
	w.syncWindowTitle()
	w.runOnUI(func() {})
}

// CloseSplit 关闭指定索引的分屏窗格并恢复单屏模式。
func (w *WindowController) CloseSplit(paneIdx int) {
	if w.SplitMode == SplitNone {
		return
	}
	if paneIdx < 0 || paneIdx > 1 {
		paneIdx = 1
	}
	closingPane := w.Panes[paneIdx]
	keepPane := w.Panes[1-paneIdx]
	if keepPane != nil {
		for _, kt := range keepPane.Tabs {
			w.observeTabReadingPosition(kt)
		}
	}
	if closingPane != nil {
		for _, t := range closingPane.Tabs {
			if t == nil {
				continue
			}
			w.rememberTabPositionOnLeave(w.captureTabPosition(t))
			if !t.IsPDF && t.LiveUI != nil && t.Editor != nil && t.Editor.Buffer != nil {
				if livepreview.FlushCodeSessions(t.Editor.Buffer, t.LiveUI) {
					w.syncTabBufferToHost(t)
				}
			}
			if !w.isHostShared(t.Host, t) && !w.autoSaveTabIfNeeded(t) {
				return
			}
		}
		for _, t := range closingPane.Tabs {
			if t == nil {
				continue
			}
			w.closeTabPDFIfUnused(t)
			if !t.IsPDF && t.LiveUI != nil {
				t.LiveUI.Reset()
			}
		}
	}
	if keepPane != nil && len(keepPane.Tabs) > 0 {
		keepPane.ID = 0
		w.Panes[0] = keepPane
	}
	w.Panes[1] = nil
	w.SplitMode = SplitNone
	w.ActivePane = 0
	if tab := w.activeTab(); tab != nil {
		tab.needFocus = true
	}
	w.ScheduleMemoryReclaim(true)
	w.syncActivePointers()
	w.syncWindowTitle()
	w.runOnUI(func() {})
}

// SwitchActivePane 在分屏模式下切换焦点窗格（Pane 0 ↔ Pane 1）。
func (w *WindowController) SwitchActivePane() {
	if w.SplitMode == SplitNone || w.Panes[1] == nil {
		return
	}
	w.observeVisibleTabPositions()
	w.ActivePane = 1 - w.ActivePane
	if tab := w.activeTab(); tab != nil {
		tab.needFocus = true
	}
	w.syncActivePointers()
	w.syncWindowTitle()
	w.runOnUI(func() {})
}

// SaveAllModified 在关闭窗口前静默保存所有标签页中已绑定磁盘路径且存在未保存修改的文档，并提交正在编辑的批注。
func (w *WindowController) SaveAllModified() {
	w.commitActiveAnnotationEdit()
	seen := make(map[DocumentHost]bool)
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab == nil || tab.Host == nil || tab.IsPDF || seen[tab.Host] {
				continue
			}
			seen[tab.Host] = true
			st := tab.Host.State()
			if st.Path != "" && st.Edited && !st.Conflict {
				_ = tab.Host.Save()
			}
		}
	}
}

// SnapshotDirtyDrafts 收集当前所有未命名且含用户内容的草稿，以及已绑定路径但尚未落盘的脏文档快照（仅限 UI 线程调用）。
func (w *WindowController) SnapshotDirtyDrafts() []docstore.DraftSnapshot {
	seen := make(map[DocumentHost]bool)
	now := time.Now()
	var out []docstore.DraftSnapshot
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab == nil || tab.Host == nil || tab.IsPDF || seen[tab.Host] {
				continue
			}
			seen[tab.Host] = true
			st := tab.Host.State()
			if st.Path != "" && !st.Edited {
				continue
			}
			content := tab.Host.Content()
			if tab.Editor != nil && tab.Editor.Buffer != nil {
				content = docstore.BufferText(tab.Editor.Buffer)
			}
			if st.Path == "" {
				if strings.TrimSpace(content) == "" {
					continue
				}
				if !st.Edited && content == WelcomeMarkdown {
					continue
				}
				name := st.Name
				if name == "" {
					name = "Untitled.md"
				}
				out = append(out, docstore.DraftSnapshot{
					ID:      fmt.Sprintf("untitled-%d", tab.ID),
					Name:    name,
					Content: content,
					SavedAt: now,
				})
				continue
			}
			if st.Edited {
				var base *string
				if mgr, ok := tab.Host.(*docstore.Manager); ok {
					base = mgr.DraftBase()
				}
				out = append(out, docstore.DraftSnapshot{
					ID:          fmt.Sprintf("file-%d", tab.ID),
					OrigPath:    st.Path,
					BaseContent: base,
					Name:        st.Name,
					Content:     content,
					SavedAt:     now,
				})
			}
		}
	}
	return out
}

// SaveDraftBackupsAsync 在后台协程异步持久化未命名/未保存草稿（Hot Exit 崩溃保护），无变更时零磁盘写入。
func (w *WindowController) SaveDraftBackupsAsync() {
	if !w.draftBackupBusy.CompareAndSwap(false, true) {
		return
	}
	backupDir := w.BackupDir
	if backupDir == "" {
		backupDir = docstore.DefaultBackupDir()
	}
	w.runOnUI(func() {
		drafts := w.SnapshotDirtyDrafts()
		sig := docstore.DraftsSignature(drafts)
		if sig == w.lastDraftSig {
			w.draftBackupBusy.Store(false)
			return
		}
		w.lastDraftSig = sig
		go func() {
			defer w.draftBackupBusy.Store(false)
			_ = docstore.SaveDrafts(backupDir, drafts)
		}()
	})
}

// FlushDraftBackupsSync 在窗口关闭前同步将剩余未命名或未落盘草稿写入 backups/drafts.json。
func (w *WindowController) FlushDraftBackupsSync() {
	backupDir := w.BackupDir
	if backupDir == "" {
		backupDir = docstore.DefaultBackupDir()
	}
	drafts := w.SnapshotDirtyDrafts()
	w.lastDraftSig = docstore.DraftsSignature(drafts)
	_ = docstore.SaveDrafts(backupDir, drafts)
}

func existingFilePath(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// SnapshotSession 采集当前窗口各窗格的磁盘文件标签页、阅读位置与分屏布局（仅限 UI 线程调用）。
func (w *WindowController) SnapshotSession() docstore.SessionSnapshot {
	snap := docstore.SessionSnapshot{
		Version:    1,
		SplitMode:  int(w.SplitMode),
		SplitRatio: w.SplitRatio,
		ActivePane: w.ActivePane,
	}
	paneCount := 1
	if w.SplitMode != SplitNone && w.Panes[1] != nil {
		paneCount = 2
	}
	snap.Panes = make([]docstore.SessionPane, 0, paneCount)
	for i := 0; i < paneCount; i++ {
		pane := w.Panes[i]
		if pane == nil {
			continue
		}
		var sp docstore.SessionPane
		activeMapped := -1
		for idx, tab := range pane.Tabs {
			st := tab.readingPosition()
			if st.Path == "" {
				continue
			}
			if idx == pane.ActiveIdx {
				activeMapped = len(sp.Tabs)
			}
			sp.Tabs = append(sp.Tabs, st)
		}
		if activeMapped < 0 && len(sp.Tabs) > 0 {
			activeMapped = len(sp.Tabs) - 1
		}
		if activeMapped < 0 {
			activeMapped = 0
		}
		sp.ActiveIdx = activeMapped
		snap.Panes = append(snap.Panes, sp)
	}
	return snap
}

// SaveSessionSync 在窗口关闭前同步保存标签页会话至 backups/session.json。
func (w *WindowController) SaveSessionSync() {
	backupDir := w.BackupDir
	if backupDir == "" {
		backupDir = docstore.DefaultBackupDir()
	}
	snap := w.sessionForSave()
	_ = w.readingHistory.Flush()
	w.lastSessionSig = docstore.SessionSignature(snap)
	w.sessionWriteMu.Lock()
	w.sessionSaveGen.Add(1)
	_ = docstore.SaveSession(backupDir, snap)
	w.sessionWriteMu.Unlock()
}

// SaveSessionAsync 在后台协程异步保存标签页会话，无变化时跳过磁盘写入。
func (w *WindowController) SaveSessionAsync() {
	if !w.sessionBackupBusy.CompareAndSwap(false, true) {
		return
	}
	backupDir := w.BackupDir
	if backupDir == "" {
		backupDir = docstore.DefaultBackupDir()
	}
	ok := w.runOnUI(func() {
		snap := w.sessionForSave()
		sig := docstore.SessionSignature(snap)
		if sig == w.lastSessionSig {
			w.sessionBackupBusy.Store(false)
			return
		}
		gen := w.sessionSaveGen.Add(1)
		w.lastSessionSig = sig
		go func() {
			defer w.sessionBackupBusy.Store(false)
			w.sessionWriteMu.Lock()
			defer w.sessionWriteMu.Unlock()
			if w.sessionSaveGen.Load() != gen {
				return
			}
			_ = docstore.SaveSession(backupDir, snap)
		}()
	})
	if !ok {
		w.sessionBackupBusy.Store(false)
	}
}

func filterSessionPaneTabs(sp docstore.SessionPane) ([]docstore.SessionTab, int) {
	kept := make([]docstore.SessionTab, 0, len(sp.Tabs))
	mappedActive := -1
	for i, st := range sp.Tabs {
		if !existingFilePath(st.Path) {
			continue
		}
		if i == sp.ActiveIdx {
			mappedActive = len(kept)
		}
		kept = append(kept, st)
	}
	if mappedActive < 0 {
		mappedActive = 0
	}
	return kept, mappedActive
}

type preloadedSessionDoc struct {
	path string
	mgr  *docstore.Manager
	text string
	err  error
}

func preloadMarkdownDoc(p string) *preloadedSessionDoc {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	abs = filepath.Clean(abs)
	if workspace.IsPDFFile(abs) {
		return &preloadedSessionDoc{path: abs}
	}
	mgr := docstore.New("", filepath.Base(abs))
	text, oerr := mgr.OpenFile(abs)
	return &preloadedSessionDoc{path: abs, mgr: mgr, text: text, err: oerr}
}

func (w *WindowController) openPreloadedDocInPane(paneIdx int, pre *preloadedSessionDoc, forceNewTab bool) error {
	if pre == nil {
		return fmt.Errorf("nil preloaded document")
	}
	if workspace.IsPDFFile(pre.path) {
		return w.openFileWithMode(paneIdx, pre.path, forceNewTab)
	}
	if pre.err != nil {
		return pre.err
	}
	if pre.mgr == nil {
		return w.openFileWithMode(paneIdx, pre.path, forceNewTab)
	}
	if paneIdx < 0 || paneIdx >= len(w.Panes) || w.Panes[paneIdx] == nil {
		return fmt.Errorf("invalid pane %d", paneIdx)
	}
	pane := w.Panes[paneIdx]
	abs := pre.path
	for i, existing := range pane.Tabs {
		if existing != nil && existing.Host != nil && strings.EqualFold(filepath.Clean(existing.Host.State().Path), abs) {
			pane.ActiveIdx = i
			w.ActivePane = paneIdx
			w.syncActivePointers()
			w.syncWindowTitle()
			return nil
		}
	}
	curTab := pane.activeTab()
	isInitialPlaceholder := curTab != nil && len(pane.Tabs) == 1 &&
		curTab.Host != nil && curTab.Host.State().Path == "" && !curTab.Host.State().Edited
	openAsNewTab := len(pane.Tabs) == 0 || (!isInitialPlaceholder && forceNewTab)
	if !openAsNewTab {
		w.rememberTabPositionOnLeave(w.captureTabPosition(curTab))
	}
	if other := w.findTabByPathInOtherPane(paneIdx, abs); other != nil {
		newTab := w.newEditorTab(other.Host, other.Editor.Buffer, abs)
		newTab.needFocus = true
		if openAsNewTab {
			pane.Tabs = append(pane.Tabs, newTab)
			pane.ActiveIdx = len(pane.Tabs) - 1
		} else {
			w.closeTabPDFIfUnused(curTab)
			pane.Tabs[pane.ActiveIdx] = newTab
		}
		w.ActivePane = paneIdx
		w.syncActivePointers()
		w.restoreReadingPosition(newTab)
		w.syncWindowTitle()
		return nil
	}
	w.bindDocManagerRefresh(pre.mgr)
	newTab := w.newEditorTab(pre.mgr, nil, abs)
	w.replaceTabContent(newTab, pre.text, abs)
	if openAsNewTab {
		pane.Tabs = append(pane.Tabs, newTab)
		pane.ActiveIdx = len(pane.Tabs) - 1
	} else {
		w.closeTabPDFIfUnused(curTab)
		pane.Tabs[pane.ActiveIdx] = newTab
	}
	w.ActivePane = paneIdx
	w.syncActivePointers()
	w.restoreReadingPosition(newTab)
	w.syncWindowTitle()
	return nil
}

func (w *WindowController) restorePaneTabs(paneIdx int, tabs []docstore.SessionTab, activeIdx int, preloaded map[string]*preloadedSessionDoc) int {
	opened := 0
	pane := w.Panes[paneIdx]
	if pane == nil {
		return 0
	}
	mappedActive := -1
	for i, st := range tabs {
		var openErr error
		if pre, ok := preloaded[st.Path]; ok {
			openErr = w.openPreloadedDocInPane(paneIdx, pre, opened > 0)
		} else {
			openErr = w.openFileWithMode(paneIdx, st.Path, opened > 0)
		}
		if openErr != nil {
			continue
		}
		tab := pane.activeTab()
		if tab != nil {
			tab.restorePosition(st)
			if i == activeIdx {
				mappedActive = pane.ActiveIdx
			}
		}
		opened++
	}
	if opened > 0 && mappedActive >= 0 && mappedActive < len(pane.Tabs) {
		pane.ActiveIdx = mappedActive
	}
	return opened
}

type sessionRestorePlan struct {
	exists         bool
	splitMode      SplitMode
	splitRatio     float32
	activePane     int
	isSplit        bool
	p0Tabs         []docstore.SessionTab
	p0Active       int
	p1Tabs         []docstore.SessionTab
	p1Active       int
	fallbackTab    string
	preloaded      map[string]*preloadedSessionDoc
	skipDraftPaths map[string]bool
	drafts         []docstore.DraftSnapshot
}

func prepareSessionRestorePlan(backupDir string, recentFiles []string, restoreSession bool) sessionRestorePlan {
	var plan sessionRestorePlan
	plan.preloaded = make(map[string]*preloadedSessionDoc)
	if restoreSession {
		snap, exists, err := docstore.LoadSession(backupDir)
		if err != nil {
			exists = false
		}
		plan.exists = exists
		if exists {
			if len(snap.Panes) > 0 {
				plan.p0Tabs, plan.p0Active = filterSessionPaneTabs(snap.Panes[0])
			}
			plan.isSplit = snap.SplitMode == int(SplitHorizontal) || snap.SplitMode == int(SplitVertical)
			if plan.isSplit && len(snap.Panes) > 1 {
				plan.p1Tabs, plan.p1Active = filterSessionPaneTabs(snap.Panes[1])
			}
			if len(plan.p0Tabs) == 0 && len(plan.p1Tabs) > 0 {
				plan.p0Tabs, plan.p0Active = plan.p1Tabs, plan.p1Active
				plan.p1Tabs = nil
				plan.isSplit = false
			}
			plan.splitMode = SplitMode(snap.SplitMode)
			plan.splitRatio = snap.SplitRatio
			plan.activePane = snap.ActivePane
			for _, st := range plan.p0Tabs {
				if _, seen := plan.preloaded[st.Path]; !seen && !workspace.IsPDFFile(st.Path) {
					plan.preloaded[st.Path] = preloadMarkdownDoc(st.Path)
				}
			}
			for _, st := range plan.p1Tabs {
				if _, seen := plan.preloaded[st.Path]; !seen && !workspace.IsPDFFile(st.Path) {
					plan.preloaded[st.Path] = preloadMarkdownDoc(st.Path)
				}
			}
		} else {
			for _, p := range recentFiles {
				if existingFilePath(p) {
					plan.fallbackTab = p
					if !workspace.IsPDFFile(p) {
						plan.preloaded[p] = preloadMarkdownDoc(p)
					}
					break
				}
			}
		}
	}
	if drafts, err := docstore.LoadDrafts(backupDir); err == nil && len(drafts) > 0 {
		plan.drafts = drafts
		plan.skipDraftPaths = make(map[string]bool)
		for _, d := range drafts {
			if d.OrigPath == "" || workspace.IsPDFFile(d.OrigPath) {
				continue
			}
			if disk, rerr := os.ReadFile(d.OrigPath); rerr == nil && string(disk) == d.Content {
				plan.skipDraftPaths[d.OrigPath] = true
				continue
			}
			if _, seen := plan.preloaded[d.OrigPath]; !seen {
				plan.preloaded[d.OrigPath] = preloadMarkdownDoc(d.OrigPath)
			}
		}
	}
	return plan
}

func (w *WindowController) applySessionPlan(plan sessionRestorePlan) int {
	if plan.exists {
		restored := 0
		if len(plan.p0Tabs) > 0 {
			restored += w.restorePaneTabs(0, plan.p0Tabs, plan.p0Active, plan.preloaded)
		}
		if plan.isSplit && len(plan.p1Tabs) > 0 {
			ratio := plan.splitRatio
			if ratio < 20 || ratio > 80 {
				ratio = 50
			}
			w.SplitMode = plan.splitMode
			w.SplitRatio = ratio
			w.Panes[1] = &EditorPane{ID: 1}
			n1 := w.restorePaneTabs(1, plan.p1Tabs, plan.p1Active, plan.preloaded)
			if n1 == 0 {
				w.SplitMode = SplitNone
				w.Panes[1] = nil
				w.ActivePane = 0
			} else {
				restored += n1
				if plan.activePane == 1 {
					w.ActivePane = 1
				} else {
					w.ActivePane = 0
				}
			}
		}
		if restored == 0 {
			if pane := w.Panes[0]; pane != nil && len(pane.Tabs) == 1 {
				t0 := pane.Tabs[0]
				if t0 != nil && !t0.IsPDF && t0.Host != nil && t0.Editor != nil && t0.Editor.Buffer != nil {
					st0 := t0.Host.State()
					curTxt := t0.Editor.Buffer.String()
					if st0.Path == "" && !st0.Edited && curTxt == WelcomeMarkdown {
						t0.Host.NewUntitled("", "Untitled.md")
						w.replaceTabContent(t0, "", "document.md")
					}
				}
			}
		}
		w.syncActivePointers()
		w.syncWindowTitle()
		return restored
	}
	if plan.fallbackTab != "" {
		var openErr error
		if pre, ok := plan.preloaded[plan.fallbackTab]; ok {
			openErr = w.openPreloadedDocInPane(0, pre, false)
		} else {
			openErr = w.openFileWithMode(0, plan.fallbackTab, false)
		}
		if openErr == nil {
			w.syncActivePointers()
			w.syncWindowTitle()
			return 1
		}
	}
	return 0
}

func (w *WindowController) canApplyAsyncSessionRestore() bool {
	if w.SplitMode != SplitNone || w.Panes[0] == nil || len(w.Panes[0].Tabs) != 1 {
		return false
	}
	t0 := w.Panes[0].Tabs[0]
	if t0 == nil || t0.IsPDF || t0.Host == nil {
		return false
	}
	st := t0.Host.State()
	return st.Path == "" && !st.Edited
}

// RestoreStartupAsync 在后台协程预读 session.json、目标 Markdown 文件与 drafts.json，
// 零阻塞 UI 主线程后一次性挂载标签页与恢复草稿（无窗口单测自动走同步路径）。
func (w *WindowController) RestoreStartupAsync(restoreSession bool) {
	backupDir := w.BackupDir
	if backupDir == "" {
		backupDir = docstore.DefaultBackupDir()
	}
	if w.window() == nil {
		if restoreSession {
			w.RestoreSession()
		}
		w.RestoreDraftBackups()
		return
	}
	recent := append([]string(nil), w.currentConfig().RecentFiles...)
	go func() {
		plan := prepareSessionRestorePlan(backupDir, recent, restoreSession)
		w.runOnUI(func() {
			if restoreSession && w.canApplyAsyncSessionRestore() {
				w.applySessionPlan(plan)
			}
			if len(plan.drafts) > 0 {
				w.applyDraftSnapshots(backupDir, plan.drafts, plan.preloaded, plan.skipDraftPaths)
			}
		})
	}()
}

// RestoreSession 在无命令行启动目标时恢复上次关闭前的标签页与分屏状态；
// 若尚无 session.json（老版本升级首次启动），回退打开最近访问的第一个存在文件。
func (w *WindowController) RestoreSession() int {
	backupDir := w.BackupDir
	if backupDir == "" {
		backupDir = docstore.DefaultBackupDir()
	}
	plan := prepareSessionRestorePlan(backupDir, w.currentConfig().RecentFiles, true)
	return w.applySessionPlan(plan)
}

// RestoreDraftBackups 在启动时无感恢复上次未命名草稿或崩溃前未落盘的编辑内容（Hot Exit）。
func (w *WindowController) RestoreDraftBackups() int {
	backupDir := w.BackupDir
	if backupDir == "" {
		backupDir = docstore.DefaultBackupDir()
	}
	drafts, err := docstore.LoadDrafts(backupDir)
	if err != nil || len(drafts) == 0 {
		return 0
	}
	return w.applyDraftSnapshots(backupDir, drafts, nil, nil)
}

func (w *WindowController) applyDraftSnapshots(backupDir string, drafts []docstore.DraftSnapshot, preloaded map[string]*preloadedSessionDoc, skipDraftPaths map[string]bool) int {
	restored := 0
	for _, d := range drafts {
		if d.OrigPath != "" {
			if workspace.IsPDFFile(d.OrigPath) {
				continue
			}
			if skipDraftPaths[d.OrigPath] {
				continue
			}
			var openErr error
			if pre, ok := preloaded[d.OrigPath]; ok {
				openErr = w.openPreloadedDocInPane(0, pre, true)
			} else {
				// 同步回退路径（单测）下检查磁盘内容是否已一致
				if disk, err := os.ReadFile(d.OrigPath); err == nil && string(disk) == d.Content {
					continue
				}
				openErr = w.openFileWithMode(0, d.OrigPath, true)
			}
			if openErr == nil && w.Panes[0] != nil {
				if tab := w.Panes[0].activeTab(); tab != nil && !tab.IsPDF && tab.Host != nil && tab.Editor != nil && tab.Editor.Buffer != nil && sameFilePathClean(tab.Host.State().Path, d.OrigPath) {
					if mgr, ok := tab.Host.(*docstore.Manager); ok {
						mgr.RestoreDraft(d)
					} else {
						tab.Host.Set(d.Content)
					}
					w.reloadTabsForHost(tab.Host)
					restored++
				}
			}
			continue
		}
		// 未命名草稿：若当前主窗格仅有一页未改动的欢迎页/空白页，直接原地恢复；否则新建标签页承接
		name := d.Name
		if name == "" {
			name = "Untitled.md"
		}
		reused := false
		if pane := w.Panes[0]; pane != nil && len(pane.Tabs) == 1 {
			t0 := pane.Tabs[0]
			if t0 != nil && t0.Host != nil {
				st0 := t0.Host.State()
				curTxt := t0.Editor.Buffer.String()
				if st0.Path == "" && !st0.Edited && (strings.TrimSpace(curTxt) == "" || curTxt == WelcomeMarkdown) {
					t0.Host.NewUntitled("", name)
					t0.Host.Set(d.Content)
					t0.Editor.Buffer.EditRemote(editor.Edit{Start: 0, End: t0.Editor.Buffer.Len(), Text: d.Content})
					t0.Editor.Select(0, 0)
					t0.Editor.SetScrollY(0)
					t0.lastObservedEditVer = t0.Editor.Buffer.Version()
					reused = true
				}
			}
		}
		if !reused {
			mgr := docstore.New("", name)
			mgr.Set(d.Content)
			tab := w.newEditorTab(mgr, nil, "")
			tab.Editor.Buffer.EditRemote(editor.Edit{Start: 0, End: tab.Editor.Buffer.Len(), Text: d.Content})
			tab.lastObservedEditVer = tab.Editor.Buffer.Version()
			pane := w.Panes[0]
			pane.Tabs = append(pane.Tabs, tab)
			pane.ActiveIdx = len(pane.Tabs) - 1
			w.ActivePane = 0
		}
		w.cachedValid = false
		w.syncActivePointers()
		restored++
	}
	if restored > 0 {
		w.syncWindowTitle()
		w.notify(i18n.T("已恢复未保存草稿", "Unsaved Drafts Restored"), i18n.Tf("共自动还原 %d 份草稿（Hot Exit）", "Automatically restored %d drafts (Hot Exit)", restored), "info")
	} else {
		if w.window() != nil {
			go func(dir string) { _ = docstore.ClearDrafts(dir) }(backupDir)
		} else {
			_ = docstore.ClearDrafts(backupDir)
		}
	}
	return restored
}

// resetPrimaryTabsForFolder 切换工作区文件夹时，将主窗格标签重置为新文件夹的首个文档。
func (w *WindowController) resetPrimaryTabsForFolder() {
	if w.SplitMode != SplitNone {
		w.CloseSplit(1)
	}
	pane := w.Panes[0]
	if pane == nil || len(pane.Tabs) <= 1 {
		return
	}
	for _, t := range pane.Tabs {
		if !w.autoSaveTabIfNeeded(t) {
			return
		}
	}
	keep := pane.activeTab()
	w.observeTabReadingPosition(keep)
	for _, t := range pane.Tabs {
		if t == nil || t == keep {
			continue
		}
		w.rememberTabPositionOnLeave(w.captureTabPosition(t))
		if !t.IsPDF && t.LiveUI != nil && t.Editor != nil && t.Editor.Buffer != nil {
			if livepreview.FlushCodeSessions(t.Editor.Buffer, t.LiveUI) {
				w.syncTabBufferToHost(t)
			}
		}
		if !w.autoSaveTabIfNeeded(t) {
			return
		}
	}
	for _, t := range pane.Tabs {
		if t == nil || t == keep {
			continue
		}
		w.closeTabPDFIfUnused(t)
		if !t.IsPDF && t.LiveUI != nil {
			t.LiveUI.Reset()
		}
	}
	pane.Tabs = []*EditorTab{keep}
	pane.ActiveIdx = 0
	w.ScheduleMemoryReclaim(true)
	w.syncActivePointers()
}

// ==================== 分屏与 VS Code 风格多标签栏渲染 ====================

func (w *WindowController) renderEditorArea(c *ui.Context, cfg config.Config, tb ui.TitleBar, cardShadow ui.Color, centerAreaW float32) {
	draggingFile := ""
	if w.Sidebar != nil {
		draggingFile = w.Sidebar.DraggingPath
	}
	showDropZones := draggingFile != "" || w.wasDraggingFile

	ui.Box(c).Fill().Children(func() {
		switch w.SplitMode {
		case SplitHorizontal:
			if w.SplitRatio < 15 || w.SplitRatio > 85 {
				w.SplitRatio = 50
			}
			leftW := centerAreaW * w.SplitRatio / 100
			rightW := centerAreaW - leftW
			ui.SplitPercent(c.Key("editor-split-h"), &w.SplitRatio,
				func() { w.renderEditorPaneCard(c, cfg, tb, cardShadow, 0, showDropZones, &draggingFile, leftW) },
				func() { w.renderEditorPaneCard(c, cfg, tb, cardShadow, 1, showDropZones, &draggingFile, rightW) },
			).SplitGap(1).SplitReset(50).Fill()

		case SplitVertical:
			if w.SplitRatio < 15 || w.SplitRatio > 85 {
				w.SplitRatio = 50
			}
			ui.SplitVerticalPercent(c.Key("editor-split-v"), &w.SplitRatio,
				func() { w.renderEditorPaneCard(c, cfg, tb, cardShadow, 0, showDropZones, &draggingFile, centerAreaW) },
				func() { w.renderEditorPaneCard(c, cfg, tb, cardShadow, 1, showDropZones, &draggingFile, centerAreaW) },
			).SplitGap(1).SplitReset(50).Fill()

		default:
			w.renderEditorPaneCard(c, cfg, tb, cardShadow, 0, false, &draggingFile, centerAreaW)
		}

		// 单屏模式下从左侧文件树或标签栏拖入文件时，呈现 VS Code 风格分区落点（当前 / 右侧水平分屏 / 下方垂直分屏）
		if w.SplitMode == SplitNone && showDropZones {
			w.renderSinglePaneSplitDropOverlay(c, cfg)
		}
	})

	w.wasDraggingFile = draggingFile != ""
}

func (w *WindowController) renderSinglePaneSplitDropOverlay(c *ui.Context, cfg config.Config) {
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}

	makeZone := func(key, title, subtitle string, onDrop func(path string)) {
		zone := ui.Column(c.Key(key)).Fill().Radius(12).Justify(ui.Center).AlignItems(ui.Center).Gap(4)
		dfOver, overRaw := ui.DragOver[sidebar.DraggedFile](zone)
		over := overRaw && !dfOver.IsDir && dfOver.Path != ""
		if over {
			zone.Background(t.Accent.Alpha(0.18)).Border(2, t.Accent)
		} else {
			zone.Background(t.Surface.Alpha(0.72)).Border(1.5, t.Border)
		}
		zone.Children(func() {
			col := t.TextMuted
			if over {
				col = t.Accent
			}
			ui.Text(c, title).FontSize(fs + 1).Bold().TextColor(col)
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(fs - 1).TextColor(col.Alpha(0.85))
			}
		})
		if df, ok := ui.Drop[sidebar.DraggedFile](zone); ok && !df.IsDir && df.Path != "" {
			onDrop(df.Path)
			c.AnimationFrame()
		}
	}

	ui.Row(c.Key("single-pane-drop-overlay")).Absolute().Fill().Padding(14).Gap(10).Children(func() {
		ui.Column(c).Grow(3).FillHeight().Gap(10).Children(func() {
			ui.Box(c).Grow(3).FillWidth().Children(func() {
				makeZone("drop-zone-current", i18n.T("打开到当前编辑区", "Open in Current Pane"), i18n.T("按当前打开方式打开", "Open using current tab mode"), func(path string) {
					if err := w.OpenFileInPlace(path); err != nil {
						w.notify(i18n.T("打开文件失败", "Failed to Open File"), err.Error(), "error")
					}
				})
			})
			ui.Box(c).Grow(1).FillWidth().Children(func() {
				makeZone("drop-zone-split-v", i18n.T("拖入下方 · 垂直分屏", "Drop Below · Split Down"), i18n.T("上下对照编辑", "Top & bottom split"), func(path string) {
					if err := w.OpenFileInSplit(path, SplitVertical); err != nil {
						w.notify(i18n.T("分屏打开文件失败", "Failed to Open in Split"), err.Error(), "error")
					}
				})
			})
		})
		ui.Box(c).Grow(2).FillHeight().Children(func() {
			makeZone("drop-zone-split-h", i18n.T("拖入右侧 · 左右分屏", "Drop Right · Split Right"), i18n.T("水平并排对照编辑", "Side-by-side split"), func(path string) {
				if err := w.OpenFileInSplit(path, SplitHorizontal); err != nil {
					w.notify(i18n.T("分屏打开文件失败", "Failed to Open in Split"), err.Error(), "error")
				}
			})
		})
	})
}

func (w *WindowController) renderEditorPaneCard(c *ui.Context, cfg config.Config, tb ui.TitleBar, cardShadow ui.Color, paneIdx int, showPaneDrop bool, draggingFile *string, paneAvailW float32) {
	theme := c.Theme()
	pane := w.Panes[paneIdx]
	if pane == nil {
		return
	}
	tab := pane.activeTab()
	if tab == nil {
		return
	}

	isSplit := w.SplitMode != SplitNone
	isActivePane := w.ActivePane == paneIdx
	// 单屏 Markdown 时：>= 2 个标签页才显示多标签栏（1 页时用面包屑极简顶栏）；
	// 分屏或 PDF 阅读视图时：始终显示精简胶囊标签头，以便辨识文件、阅读架星标、分屏开关与系统窗口按钮。
	showTabBar := len(pane.Tabs) > 1 || isSplit || (tab.IsPDF && tab.PDF != nil)

	card := ui.Box(c.Key(fmt.Sprintf("editor-pane-card-%d", paneIdx))).Fill().Background(theme.Background).Clip()
	if isSplit && paneIdx == 1 {
		if w.SplitMode == SplitHorizontal {
			card.BorderWidth(0, 0, 0, 1).BorderColor(theme.Border)
		} else {
			card.BorderWidth(1, 0, 0, 0).BorderColor(theme.Border)
		}
	}
	card.Children(func() {
		ui.Column(c).Fill().Children(func() {
			if showTabBar {
				w.renderPaneTabBar(c, cfg, tb, paneIdx, pane, isSplit, isActivePane, draggingFile)
			}
			if tab.IsPDF && tab.PDF != nil {
				w.renderPDFPaneForTab(c, cfg, paneIdx, tab)
			} else {
				w.renderPaperEditorForTab(c, cfg, tb, paneIdx, tab, showTabBar, paneAvailW)
			}
		})

		// 分屏状态下从文件树/标签栏拖入文件，可直接松手放入左/右或上/下任意指定分屏
		if showPaneDrop && isSplit {
			paneLabel := i18n.T("松开以在左侧分屏打开", "Drop to open in Left Pane")
			if w.SplitMode == SplitHorizontal && paneIdx == 1 {
				paneLabel = i18n.T("松开以在右侧分屏打开", "Drop to open in Right Pane")
			} else if w.SplitMode == SplitVertical && paneIdx == 0 {
				paneLabel = i18n.T("松开以在上方分屏打开", "Drop to open in Top Pane")
			} else if w.SplitMode == SplitVertical && paneIdx == 1 {
				paneLabel = i18n.T("松开以在下方分屏打开", "Drop to open in Bottom Pane")
			}
			dropZone := ui.Column(c.Key(fmt.Sprintf("pane-drop-%d", paneIdx))).Absolute().Fill().
				Padding(10).Justify(ui.Center).AlignItems(ui.Center)
			dfOver, overRaw := ui.DragOver[sidebar.DraggedFile](dropZone)
			over := overRaw && !dfOver.IsDir && dfOver.Path != ""
			if over {
				dropZone.Background(theme.Accent.Alpha(0.16)).Border(2, theme.Accent).Radius(11)
			} else {
				dropZone.Background(theme.Surface.Alpha(0.45))
			}
			dropZone.Children(func() {
				fs := float32(cfg.UIFontSize)
				if fs < 11 {
					fs = 12
				}
				col := theme.TextMuted
				title := paneLabel
				if over {
					col = theme.Accent
					if dfOver.Path != "" {
						title = paneLabel + ": " + filepath.Base(dfOver.Path)
					}
				}
				ui.Text(c, title).FontSize(fs+0.5).Bold().TextColor(col).
					Padding(6, 14).Radius(999).Background(theme.Background.Alpha(0.92)).Border(1, col.Alpha(0.4))
			})
			if df, ok := ui.Drop[sidebar.DraggedFile](dropZone); ok && !df.IsDir && df.Path != "" {
				if err := w.openFileWithMode(paneIdx, df.Path, false); err != nil {
					w.notify(i18n.T("打开文件失败", "Failed to Open File"), err.Error(), "error")
				}
				c.AnimationFrame()
			}
		}
	})
}

func (w *WindowController) isTopHeaderLeftCollapsed(paneIdx int) bool {
	return paneIdx >= 0 && paneIdx < len(w.topHeaderLeftCollapsed) && w.topHeaderLeftCollapsed[paneIdx]
}

func (w *WindowController) renderPaneTabBar(c *ui.Context, cfg config.Config, tb ui.TitleBar, paneIdx int, pane *EditorPane, isSplit, isActivePane bool, draggingFile *string) {
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}
	barBg := t.Surface
	isTopRightPane := (w.SplitMode == SplitNone && paneIdx == 0) ||
		(w.SplitMode == SplitHorizontal && paneIdx == 1) ||
		(w.SplitMode == SplitVertical && paneIdx == 0)
	canDragWindow := paneIdx == 0 || w.SplitMode == SplitHorizontal

	// Windows 无框隐藏标题栏下，窗口右上角保留原生最小化/最大化/关闭按钮区域（tb.Right），
	// 让分屏与关闭标签按钮完全避开系统控制按钮，绝不重叠！
	captionReserve := float32(0)
	if isTopRightPane && tb.Right > 0 {
		captionReserve = max(0, tb.Right-6)
	}
	tabBarH := max(40, fs+24)
	if isTopRightPane && tb.Height > tabBarH {
		tabBarH = tb.Height
	}

	// 统计同名文件以自动附带父目录消歧
	nameCounts := make(map[string]int, len(pane.Tabs))
	for _, item := range pane.Tabs {
		nameCounts[tabBaseName(item)]++
	}
	wsRoots := w.activeWorkspaceRoots(cfg)
	starGold := ui.RGB(229, 169, 60)
	collapsed := w.isTopHeaderLeftCollapsed(paneIdx)
	anyEdited := false
	for _, item := range pane.Tabs {
		if item != nil && item.Host != nil && item.Host.State().Edited {
			anyEdited = true
			break
		}
	}

	renderRightControls := func() {
		// 右侧精简收入文档库 + 阅读架收藏 + 分屏控制图标区（与系统窗口按钮严格隔离，并加细分隔线）
		ui.Row(c).FillHeight().Padding(0, 8, 0, 6).Gap(3).AlignItems(ui.Center).Shrink(0).Children(func() {
			if activeTab := pane.activeTab(); activeTab != nil && activeTab.Host != nil {
				if activeTabPath := activeTab.Host.State().Path; activeTabPath != "" {
					if w.isExternalFileForLibrary(cfg, activeTabPath) {
						impTip := i18n.T("复制导入到文档库（保留原文件与已有批注）", "Copy-import into Library (keeps original file and annotations)")
						impBtn := ui.Row(c.Key(fmt.Sprintf("pane-import-%d", paneIdx))).
							Role(ui.RoleButton).Label(i18n.T("收入文档库", "Import")).Tooltip(impTip).
							Height(26).Padding(0, 8).Gap(4).Radius(999).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							Background(t.Accent.Alpha(0.12)).Border(1, t.Accent.Alpha(0.45))
						if impBtn.Hovered() {
							impBtn.Background(t.Accent.Alpha(0.22)).Border(1, t.Accent.Alpha(0.7))
						}
						impBtn.Children(func() {
							ui.Icon(c, icons.BenchoImport).FontSize(fs - 0.5).TextColor(t.Accent)
							ui.Text(c, i18n.T("收入文档库", "Import")).FontSize(fs - 1.4).Bold().TextColor(t.Accent).SingleLine()
						})
						if impBtn.Clicked() {
							if w.ActivePane != paneIdx {
								w.ActivePane = paneIdx
								w.syncActivePointers()
							}
							w.ImportActiveFileToLibraryAsync()
							c.AnimationFrame()
						}
					}
					_, onShelf := cfg.FindReadingShelfItem(activeTabPath)
					tip := i18n.T("加入阅读架 (Ctrl+Alt+D)", "Add to Reading Shelf (Ctrl+Alt+D)")
					if onShelf != nil {
						tip = i18n.T("已在阅读架（点击移出 · Ctrl+Alt+D）", "On Reading Shelf (click to remove · Ctrl+Alt+D)")
					}
					shelfBtn := ui.Button(c.Key(fmt.Sprintf("pane-shelf-%d", paneIdx)), "").
						Label(tip).Size(28, 28).Padding(0).Radius(6).Center().
						Border(0, ui.Transparent).Background(ui.Transparent)
					if onShelf != nil {
						shelfBtn.Background(starGold.Alpha(0.16)).TextColor(starGold)
					} else if shelfBtn.Hovered() {
						shelfBtn.Background(t.Border.Alpha(0.45)).TextColor(starGold)
					} else {
						shelfBtn.TextColor(t.TextMuted)
					}
					shelfBtn.Children(func() {
						if onShelf != nil {
							ui.Icon(c, icons.StarFilled).FontSize(fs + 0.5)
						} else {
							ui.Icon(c, icons.Star).FontSize(fs + 0.5)
						}
					})
					if shelfBtn.Clicked() {
						w.ToggleReadingShelf(activeTabPath, "")
						c.AnimationFrame()
					}
				}
			}

			spHBtn := ui.Button(c.Key(fmt.Sprintf("pane-sph-%d", paneIdx)), "").
				Label(i18n.T("水平分屏（左右对照 · Ctrl+\\）", "Split Right (Ctrl+\\)")).Size(28, 28).Padding(0).Radius(6).Center().
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
			if w.SplitMode == SplitHorizontal {
				spHBtn.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
			} else if spHBtn.Hovered() {
				spHBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
			}
			spHBtn.Children(func() {
				ui.Icon(c, icons.SplitHorizontal).FontSize(fs + 1.5)
			})
			if spHBtn.Clicked() {
				w.ToggleSplitMode(SplitHorizontal)
				c.AnimationFrame()
			}

			spVBtn := ui.Button(c.Key(fmt.Sprintf("pane-spv-%d", paneIdx)), "").
				Label(i18n.T("垂直分屏（上下对照 · Ctrl+Shift+\\）", "Split Down (Ctrl+Shift+\\)")).Size(28, 28).Padding(0).Radius(6).Center().
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
			if w.SplitMode == SplitVertical {
				spVBtn.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
			} else if spVBtn.Hovered() {
				spVBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
			}
			spVBtn.Children(func() {
				ui.Icon(c, icons.SplitVertical).FontSize(fs + 1.5)
			})
			if spVBtn.Clicked() {
				w.ToggleSplitMode(SplitVertical)
				c.AnimationFrame()
			}

			if isSplit {
				ui.Box(c).Width(1).Height(14).Background(t.Border.Alpha(0.75)).Shrink(0)
				closePaneBtn := ui.Button(c.Key(fmt.Sprintf("pane-close-%d", paneIdx)), "").
					Label(i18n.T("关闭此分屏", "Close Split Pane")).Size(28, 28).Padding(0).Radius(6).Center().
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
				if closePaneBtn.Hovered() {
					closePaneBtn.Background(t.Danger.Alpha(0.14)).TextColor(t.Danger)
				}
				closePaneBtn.Children(func() {
					ui.Icon(c, icons.Close).FontSize(fs + 0.5)
				})
				if closePaneBtn.Clicked() {
					w.CloseSplit(paneIdx)
					c.AnimationFrame()
				}
			}
		})

		// 为 Windows 原生标题栏预留安全区，或在 HideWindowButtons 开启时渲染垂直精确居中的自定义窗口控制按钮
		if captionReserve > 0 {
			ui.Row(c).FillHeight().AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Box(c).Width(1).Height(16).Background(t.Border.Alpha(0.55)).Shrink(0)
				ui.Box(c.Key(fmt.Sprintf("pane-caption-reserve-%d", paneIdx))).
					Width(captionReserve).FillHeight().Shrink(0).DragWindow()
			})
		} else if isTopRightPane && w.useCustomWindowControls(tb) {
			ui.Row(c).FillHeight().AlignItems(ui.Center).Padding(0, 6, 0, 2).Gap(2).Shrink(0).Children(func() {
				ui.Box(c).Width(1).Height(14).Background(t.Border.Alpha(0.65)).Shrink(0)
				ui.Box(c).Width(4).Shrink(0)
				w.renderWindowControlButtons(c, fmt.Sprintf("tabbar-win-%d", paneIdx), fs)
			})
		}
	}

	renderExpandChip := func(glassIsland bool) {
		expTip := i18n.T("展开文件名与标签", "Expand Filename & Tabs")
		expBtn := ui.Row(c.Key(fmt.Sprintf("pane-tabbar-expand-%d", paneIdx))).
			Role(ui.RoleButton).Label(expTip).Tooltip(expTip).
			AlignItems(ui.Center).Justify(ui.Center).Gap(4).Cursor(ui.CursorPointer).Shrink(0).
			Transition(uianim.MicroFade())
		if glassIsland {
			expBtn.Height(34).Padding(0, 10)
			liquidglass.ApplyInteractiveHoverOnly(c, fmt.Sprintf("pane-tabbar-expand-%d", paneIdx), expBtn, t, liquidglass.KindCapsule, 999)
		} else {
			expBtn.Height(max(26, tabBarH-12)).Padding(0, 8).Radius(999).Background(t.Background).Border(1, t.Border.Alpha(0.85))
			if expBtn.Hovered() {
				expBtn.Background(t.Surface).Border(1, t.Accent.Alpha(0.5))
			}
		}
		expBtn.Children(func() {
			icCol := t.TextMuted
			if expBtn.Hovered() {
				icCol = t.Text
			}
			ui.Icon(c, icons.BenchoChevronRight).FontSize(fs + 1).TextColor(icCol)
			if len(pane.Tabs) > 1 {
				ui.Text(c, fmt.Sprintf("%d", len(pane.Tabs))).FontSize(fs - 1.5).Bold().TextColor(t.TextMuted)
			}
			if anyEdited {
				ui.Box(c).Size(5.5, 5.5).Radius(999).Background(t.Accent).Shrink(0)
			}
		})
		if expBtn.Clicked() {
			w.topHeaderLeftCollapsed[paneIdx] = false
			c.AnimationFrame()
		}
	}

	activatePaneOnPress := func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 && w.ActivePane != paneIdx {
			w.ActivePane = paneIdx
			w.syncActivePointers()
			w.syncWindowTitle()
		}
	}

	if collapsed && cfg.GlassEffect && captionReserve == 0 {
		row := ui.Row(c.Key(fmt.Sprintf("pane-tabbar-collapsed-%d", paneIdx))).FillWidth().
			Padding(8, 10, 4, 10).AlignItems(ui.Center).Gap(8)
		if canDragWindow {
			row.DragWindow()
		}
		row.Children(func() {
			renderExpandChip(true)
			sp := ui.Box(c.Key(fmt.Sprintf("pane-tab-collapsed-spacer-%d", paneIdx))).Grow(1).MinWidth(12).Height(34)
			if canDragWindow {
				sp.DragWindow()
			}
			sp.ObserveInput(activatePaneOnPress)
			rightCap := ui.Row(c.Key(fmt.Sprintf("pane-tabbar-right-%d", paneIdx))).
				Height(38).Padding(0, 4).AlignItems(ui.Center).Shrink(0)
			liquidglass.ApplyInteractiveHoverOnly(c, fmt.Sprintf("pane-tabbar-right-%d", paneIdx), rightCap, t, liquidglass.KindCapsule, 999)
			if canDragWindow {
				rightCap.DragWindow()
			}
			rightCap.Children(func() {
				renderRightControls()
			})
		})
		return
	}

	renderBar := func() {
		tabBar := ui.Row(c.Key(fmt.Sprintf("pane-tabbar-%d", paneIdx))).FillWidth().Height(tabBarH).AlignItems(ui.Stretch)
		if cfg.GlassEffect {
			tabBarRadius := float32(16)
			if captionReserve != 0 {
				tabBarRadius = 0
			}
			liquidglass.ApplyInteractiveHoverOnly(c, fmt.Sprintf("pane-tabbar-%d", paneIdx), tabBar, t, liquidglass.KindCapsule, tabBarRadius)
		} else {
			tabBar.Background(barBg).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
		}
		if canDragWindow {
			tabBar.DragWindow()
		}
		if collapsed {
			tabBar.Children(func() {
				ui.Row(c).FillHeight().Padding(0, 0, 0, 8).AlignItems(ui.Center).Shrink(0).Children(func() {
					renderExpandChip(false)
				})
				sp := ui.Box(c.Key(fmt.Sprintf("pane-tab-collapsed-spacer-%d", paneIdx))).Grow(1).MinWidth(12).FillHeight()
				if canDragWindow {
					sp.DragWindow()
				}
				sp.ObserveInput(activatePaneOnPress)
				renderRightControls()
			})
			return
		}
		tabBar.Children(func() {
			ui.Row(c).FillHeight().Padding(0, 0, 0, 6).AlignItems(ui.Center).Shrink(0).Children(func() {
				hideTip := i18n.T("向左隐藏标签栏", "Hide Tab Bar Left")
				hideBtn := ui.Button(c.Key(fmt.Sprintf("pane-tabbar-hide-%d", paneIdx)), "").KeepFocus().
					Label(hideTip).Tooltip(hideTip).Size(26, 26).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted.Alpha(0.78))
				if hideBtn.Hovered() {
					hideBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
				}
				hideBtn.Children(func() {
					ui.Icon(c, icons.BenchoChevronLeft).FontSize(fs + 0.5)
				})
				if hideBtn.Clicked() {
					w.topHeaderLeftCollapsed[paneIdx] = true
					c.AnimationFrame()
				}
			})

			// 可横向滚动的轻盈悬浮胶囊标签页列表（Floating Pill Tabs）
			tabsScroll := ui.ScrollHorizontal(c.Key(fmt.Sprintf("pane-tabs-scroll-%d", paneIdx))).Grow(1).FillHeight().Scrollbars(false)
			tabsScroll.ObserveInput(activatePaneOnPress)
			tabsScroll.Children(func() {
				ui.Row(c).FillHeight().Padding(4, 6).Gap(4).AlignItems(ui.Center).Children(func() {
					for i, tabItem := range pane.Tabs {
						idx := i
						item := tabItem
						active := idx == pane.ActiveIdx
						label := tabDisplayName(item, nameCounts)
						edited := item.Host != nil && item.Host.State().Edited
						itemPath := ""
						if item.Host != nil {
							itemPath = item.Host.State().Path
						}

						tabEl := ui.Row(c.Key(fmt.Sprintf("pane-tab-%d-%d", paneIdx, item.ID))).
							Height(max(29, tabBarH-10)).Padding(0, 7, 0, 10).Gap(6).AlignItems(ui.Center).Shrink(0)
						if cfg.GlassEffect {
							tabEl.Radius(999)
						} else {
							tabEl.Radius(7)
						}

						tabID := item.ID
						tabEl.HandleInput(func(ev ui.InputEvent) bool {
							// 支持鼠标中键点击关闭标签页（与浏览器 / VS Code 一致）
							if ev.Kind == ui.InputPointerDown && ev.Button == 2 {
								return true
							}
							if ev.Kind == ui.InputPointerUp && ev.Button == 2 && !ev.Canceled {
								w.CloseTabByID(paneIdx, tabID)
								return true
							}
							return false
						})

						if itemPath != "" {
							tabEl.Drag(sidebar.DraggedFile{Path: itemPath})
							if tabEl.Dragging() && draggingFile != nil {
								*draggingFile = itemPath
							}
						}

						tabHovered := tabEl.Hovered()
						if active {
							if cfg.GlassEffect {
								liquidglass.ApplyActivePill(tabEl, t.Dark, 999)
								if isSplit && isActivePane {
									tabEl.Border(1, t.Accent.Alpha(0.45))
								}
							} else {
								bdrCol := t.Border.Alpha(0.95)
								if isSplit && isActivePane {
									bdrCol = t.Accent.Alpha(0.45)
								}
								tabEl.Background(t.Background).Border(1, bdrCol)
							}
						} else if tabHovered {
							if cfg.GlassEffect {
								tabEl.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
							} else {
								tabEl.Background(t.Background.Alpha(0.55)).Border(1, t.Border.Alpha(0.4))
							}
						} else {
							tabEl.Background(ui.Transparent).Border(1, ui.Transparent)
						}

						var closeClicked bool
						tabEl.Children(func() {
							if len(wsRoots) > 1 && itemPath != "" {
								if pCol, _, ok := sidebar.ProjectColorForPath(wsRoots, itemPath); ok {
									ui.Box(c).Size(6.5, 6.5).Radius(2).Background(pCol).Shrink(0)
								}
							}
							// VS Code 风格文件图标
							vis := themes.ResolveFileIcon(tabBaseName(item), false, t.TextMuted)
							iconSz := fs + 1.5
							if vis.Image != nil {
								ui.Image(c, vis.Image).Size(iconSz, iconSz).Fit(ui.Contain).Shrink(0)
							} else if vis.SVG != nil {
								col := vis.Tint
								if active && isActivePane {
									col = t.Accent
								}
								ui.Icon(c, vis.SVG).FontSize(iconSz).TextColor(col)
							}

							txt := ui.Text(c, label).FontSize(fs).SingleLine()
							if active {
								txt.Bold().TextColor(t.Text)
							} else {
								txt.TextColor(t.TextMuted)
							}

							// 未保存圆点与关闭按钮优雅切换：未悬停时未保存显示圆点，悬停或激活时显示清晰的关闭按钮
							closeBtn := ui.Button(c.Key(fmt.Sprintf("tab-x-%d-%d", paneIdx, item.ID)), "").
								Label(i18n.T("关闭标签页", "Close Tab")).Size(20, 20).Padding(0).Radius(5).Center().
								Border(0, ui.Transparent).Background(ui.Transparent)
							btnHovered := closeBtn.Hovered()
							if btnHovered {
								closeBtn.Background(t.Border.Alpha(0.65)).TextColor(t.Text)
							} else if active || tabHovered {
								closeBtn.TextColor(t.TextMuted.Alpha(0.82))
							} else {
								closeBtn.TextColor(t.TextMuted.Alpha(0.0))
							}
							closeBtn.Children(func() {
								if edited && !btnHovered && !tabHovered {
									ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent)
								} else {
									ui.Icon(c, icons.Close).FontSize(fs - 1.5)
								}
							})
							if closeBtn.Clicked() {
								closeClicked = true
							}
						})

						tabEl.ContextMenu(func(m *ui.Menu) {
							if m.Item(i18n.T("关闭标签页", "Close Tab")).Chosen() {
								w.CloseTab(paneIdx, idx)
							}
							if len(pane.Tabs) > 1 {
								if m.Item(i18n.T("关闭其他标签页", "Close Other Tabs")).Chosen() {
									w.CloseOtherTabs(paneIdx, idx)
								}
							}
							if itemPath != "" {
								m.Separator()
								_, onShelf := cfg.FindReadingShelfItem(itemPath)
								shelfLbl := i18n.T("★ 加入阅读架", "★ Add to Reading Shelf")
								if onShelf != nil {
									shelfLbl = i18n.T("移出阅读架", "Remove from Reading Shelf")
								}
								if m.Item(shelfLbl).Chosen() {
									w.ToggleReadingShelf(itemPath, "")
									c.AnimationFrame()
								}
								if m.Item(i18n.T("在左右分屏中打开", "Open in Split Right")).Chosen() {
									_ = w.OpenFileInSplit(itemPath, SplitHorizontal)
								}
								if m.Item(i18n.T("在上下分屏中打开", "Open in Split Down")).Chosen() {
									_ = w.OpenFileInSplit(itemPath, SplitVertical)
								}
							}
						})

						if closeClicked {
							w.CloseTab(paneIdx, idx)
							c.AnimationFrame()
							break
						}
						if tabEl.Clicked() {
							w.SwitchTab(paneIdx, idx)
							c.AnimationFrame()
						}
					}

					// 紧邻最后一个标签右侧的轻量 "+" 新建标签按钮（28×28）
					ui.Row(c).FillHeight().Padding(0, 6).AlignItems(ui.Center).Shrink(0).Children(func() {
						addTabBtn := ui.Button(c.Key(fmt.Sprintf("pane-tab-add-%d", paneIdx)), "").
							Label(i18n.T("新建标签页 (Ctrl+T)", "New Tab (Ctrl+T)")).Size(28, 28).Padding(0).Radius(6).Center().
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
						if addTabBtn.Hovered() {
							addTabBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
						}
						addTabBtn.Children(func() {
							ui.Icon(c, icons.Plus).FontSize(fs + 1)
						})
						if addTabBtn.Clicked() {
							if w.ActivePane != paneIdx {
								w.ActivePane = paneIdx
								w.syncActivePointers()
							}
							w.NewDocumentInPlace()
							c.AnimationFrame()
						}
					})

					// 标签栏末尾留白：点击切换当前窗格焦点，且位于窗口顶部时支持无框拖拽窗口
					spacer := ui.Box(c.Key(fmt.Sprintf("pane-tab-spacer-%d", paneIdx))).Grow(1).MinWidth(24).FillHeight()
					if canDragWindow {
						spacer.DragWindow()
					}
					spacer.ObserveInput(activatePaneOnPress)
				})
			})

			renderRightControls()
		})
	}
	if cfg.GlassEffect && captionReserve == 0 {
		wrap := ui.Box(c).FillWidth().Padding(8, 10, 4, 10)
		if canDragWindow {
			wrap.DragWindow()
		}
		wrap.Children(renderBar)
	} else {
		renderBar()
	}
}

func (w *WindowController) useCustomWindowControls(tb ui.TitleBar) bool {
	return runtime.GOOS != "darwin" && tb.Right == 0 && w.Win != nil
}

// renderWindowControlButtons 渲染与当前主题与顶栏垂直精确对齐的极简自定义窗口控制按钮（最小化 / 最大化还原 / 关闭）。
func (w *WindowController) renderWindowControlButtons(c *ui.Context, keyPrefix string, fs float32) {
	if w.Win == nil {
		return
	}
	t := c.Theme()
	iconSz := max(float32(12), fs+0.5)

	minBtn := ui.Button(c.Key(keyPrefix+"-min"), "").Label(i18n.T("最小化", "Minimize")).
		Size(28, 24).Padding(0).Radius(6).Center().
		Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
	if minBtn.Hovered() {
		minBtn.Background(t.Border.Alpha(0.55)).TextColor(t.Text)
	}
	minBtn.Children(func() {
		ui.Icon(c, icons.WinMinimize).FontSize(iconSz)
	})
	if minBtn.Clicked() {
		w.Win.Minimize()
	}

	maximized := w.Win.IsMaximized()
	maxLabel := i18n.T("最大化", "Maximize")
	maxIcon := icons.WinMaximize
	if maximized {
		maxLabel = i18n.T("还原窗口", "Restore")
		maxIcon = icons.WinRestore
	}
	maxBtn := ui.Button(c.Key(keyPrefix+"-max"), "").Label(maxLabel).
		Size(28, 24).Padding(0).Radius(6).Center().
		Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
	if maxBtn.Hovered() {
		maxBtn.Background(t.Border.Alpha(0.55)).TextColor(t.Text)
	}
	maxBtn.Children(func() {
		ui.Icon(c, maxIcon).FontSize(iconSz)
	})
	if maxBtn.Clicked() {
		if maximized {
			w.Win.Unmaximize()
		} else {
			w.Win.Maximize()
		}
	}

	closeBtn := ui.Button(c.Key(keyPrefix+"-close"), "").Label(i18n.T("关闭窗口", "Close Window")).
		Size(28, 24).Padding(0).Radius(6).Center().
		Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
	if closeBtn.Hovered() {
		closeBtn.Background(ui.Hex("#E81123")).TextColor(ui.Hex("#FFFFFF"))
	}
	closeBtn.Children(func() {
		ui.Icon(c, icons.WinClose).FontSize(iconSz)
	})
	if closeBtn.Clicked() {
		w.Win.Close()
	}
}

func tabBaseName(tab *EditorTab) string {
	if tab != nil && tab.Host != nil {
		st := tab.Host.State()
		if st.Name != "" {
			return st.Name
		}
		if st.Path != "" {
			return filepath.Base(st.Path)
		}
	}
	return "Untitled.md"
}

func tabDisplayName(tab *EditorTab, counts map[string]int) string {
	base := tabBaseName(tab)
	if (counts[base] > 1 || workspace.IsReadmeFile(base)) && tab != nil && tab.Host != nil && tab.Host.State().Path != "" {
		parent := filepath.Base(filepath.Dir(tab.Host.State().Path))
		if parent != "" && parent != "." && parent != string(filepath.Separator) {
			return base + " · " + parent
		}
	}
	return base
}

func tabBreadcrumbMeta(tab *EditorTab) (docTitle, docPath, parentCrumb string, edited bool) {
	docTitle = tabBaseName(tab)
	if tab != nil && tab.Host != nil {
		st := tab.Host.State()
		edited = st.Edited
		docPath = st.Path
		if st.Path != "" {
			parent := filepath.Base(filepath.Dir(st.Path))
			if parent != "" && parent != "." && parent != string(filepath.Separator) {
				parentCrumb = parent
			}
		}
	}
	return docTitle, docPath, parentCrumb, edited
}

func (w *WindowController) activeSectionForTab(tab *EditorTab) (string, int) {
	if tab == nil || tab.Editor == nil || tab != w.activeTab() || len(w.cachedHeadings) == 0 {
		return "", -1
	}
	curLn := tab.outlineLine()
	current := w.cachedHeadings[0]
	for _, h := range w.cachedHeadings {
		if h.Line > curLn {
			break
		}
		current = h
	}
	return current.Title, current.Line
}

func (w *WindowController) renderPaperEditorForTab(c *ui.Context, cfg config.Config, tb ui.TitleBar, paneIdx int, tab *EditorTab, hasTabBar bool, paneAvailW float32) {
	t := c.Theme()
	dragH := max(tb.Height, 28)
	horizPad := float32(42)
	if w.SplitMode == SplitHorizontal {
		horizPad = 24
	}
	proseFamily := fonts.BuildFontStack(cfg.FontFamily, cfg.FontFallbacks, livepreview.ProseFont)

	paperHost := ui.Box(c).Grow(1).FillWidth().Background(t.Background)
	paperHost.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputScroll && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
			w.handleFontZoomScroll(ev)
		}
	})
	paperHost.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputScroll && (ev.Mods&(ui.Ctrl|ui.Cmd)) == 0 && ev.DY != 0 && tab.Editor != nil && tab.Editor.Buffer != nil {
			viewH := tab.Editor.ViewportHeight()
			if viewH <= 20 {
				viewH = float64(tab.lastViewportH)
			}
			if viewH <= 20 {
				return false
			}
			totalH := tab.Editor.LineTop(tab.Editor.Buffer.LineCount())
			maxScroll := max(0.0, totalH-viewH)
			if maxScroll <= 1 {
				return false
			}
			curY := tab.Editor.ScrollY()
			nextY := max(0.0, min(curY+float64(ev.DY), maxScroll))
			if nextY != curY {
				tab.restoreScrollFrames = 0
				if tab.LiveUI != nil {
					tab.LiveUI.CancelScrollPin()
				}
				tab.Editor.SetScrollY(nextY)
				return true
			}
		}
		return false
	})
	paperHost.Children(func() {
		// 1. 写作纸面画布
		ui.Column(c).Fill().AlignItems(ui.Center).Children(func() {
			paper := ui.Column(c).FillHeight().FillWidth().Padding(0, horizPad, 0, horizPad)
			if cfg.ContentMaxWidth > 0 {
				paper.MaxWidth(float32(cfg.ContentMaxWidth))
			}
			paper.Children(func() {
				edBox := ui.Box(c).Grow(1).FillWidth()
				edBounds := edBox.LayoutBounds()
				prevViewportH := tab.lastViewportH
				if edBounds.H > 40 {
					tab.lastViewportH = edBounds.H
					if prevViewportH <= 40 {
						c.AnimationFrame()
					}
					// Beat Select()'s pending revealFit on first frame where viewH > 0,
					// and wait until Phase-2 complex blocks mount on large docs before spending restore frames.
					if tab.restoreScrollFrames > 0 && tab.Editor != nil {
						if tab.phaseTwoPending {
							c.AnimationFrame()
						} else {
							tab.restoreEditorScroll()
							if tab.restoreScrollFrames > 0 {
								c.AnimationFrame()
							}
						}
					}
				}
				if edBounds.W > 120 {
					tab.lastViewportW = edBounds.W
				}
				edBox.Children(func() {
					edEl := editor.View(c.Key(fmt.Sprintf("md-editor-%d-%d", paneIdx, tab.ID)), tab.Editor).
						Fill().FocusRingColor(ui.Transparent).
						ObserveInput(func(ev ui.InputEvent) {
							if ev.Kind == ui.InputCompose && ev.Text != "" &&
								(tab.LiveUI == nil || (!tab.LiveUI.HasActiveSubEditor() && !tab.LiveUI.HasPendingSubEditorFocus())) &&
								w.EditingAnnotationID == "" && w.mdNotePopEditingID == "" &&
								!w.Finding && !w.Palette.Open && !w.Settings.Open &&
								!w.WorkspaceSearchOpen && !w.QuickFinderOpen && !w.AI.open {
								w.escapeReplacedBlockForEdit(tab, "")
							}
						})
					if w.ActivePane == paneIdx {
						edEl.AutoFocus()
					}
					if tab.needFocus || (tab.LiveUI != nil && tab.LiveUI.NeedMainEditorFocus) {
						edEl.Focus()
						tab.needFocus = false
						if tab.LiveUI != nil {
							tab.LiveUI.NeedMainEditorFocus = false
						}
					}
					if edEl.Focused() {
						// 主编辑器获得键盘焦点时清除残留的代码块激活标记与选区（若正处于向子块移交焦点的首帧过渡期则保留）
						if tab.LiveUI != nil && !tab.LiveUI.HasPendingSubEditorFocus() {
							tab.LiveUI.ClearCodeSelections(-1)
							if tab.LiveUI.CodeLine >= 0 {
								tab.LiveUI.CodeLine = -1
								tab.LiveUI.Rev++
							}
						}
						if w.ActivePane != paneIdx {
							w.ActivePane = paneIdx
							w.syncActivePointers()
							w.syncWindowTitle()
						}
					} else {
						tab.pointerSelecting = false
					}
					w.checkTabBufferEdited(tab)

					// 子块编辑器内容增长或折叠选区后的滚动锚定稳定：保持视口不被 mygo restoreScroll/reveal 顶飞
					if tab.LiveUI != nil && tab.LiveUI.PinScrollFrames > 0 {
						target := tab.LiveUI.PinScrollY
						if tab.LiveUI.PinBlockLine >= 0 {
							if sess := tab.LiveUI.CodeSessions[tab.LiveUI.PinBlockLine]; sess != nil && sess.State != nil {
								viewH := tab.Editor.ViewportHeight()
								if viewH <= 40 {
									viewH = float64(tab.lastViewportH)
								}
								if viewH > 40 {
									blockTop := tab.Editor.LineTop(tab.LiveUI.PinBlockLine)
									if cr, ok := sess.State.Rect(sess.State.Cursor()); ok {
										caretTop := blockTop + 21 + float64(cr.Y)
										caretBot := caretTop + float64(cr.H)
										const margin = 36.0
										if caretBot+margin > target+viewH {
											target = caretBot + margin - viewH
										} else if caretTop-margin < target {
											target = max(0, caretTop-margin)
										}
									}
								}
							}
						}
						if target < 0 {
							target = 0
						}
						tab.Editor.SetScrollY(target)
						tab.LiveUI.PinScrollFrames--
						if tab.LiveUI.PinScrollFrames > 0 {
							c.AnimationFrame()
						} else {
							tab.LiveUI.PinBlockLine = -1
						}
					}

					// 查找/搜索跳转后的多帧布局收敛：在块卡片与软折行完成实测后精准二次校准滚动位置
					if w.ActivePane == paneIdx && w.findScrollConverge > 0 && w.convergeFindScroll(tab) {
						c.AnimationFrame()
					}

					// 打字机居中滚动模式（Typewriter Mode）：按编辑器真实视口高度的 45% 动态居中（配合底部留白块支持末行居中）
					if cfg.TypewriterMode && w.ActivePane == paneIdx {
						curLine := tab.Editor.CursorPos().Line
						if tab.LiveUI != nil && tab.LiveUI.HasActiveSubEditor() {
							tab.lastTypewriterLine = curLine
						} else if curLine != tab.lastTypewriterLine {
							tab.lastTypewriterLine = curLine
							viewH := tab.lastViewportH
							if viewH <= 0 {
								viewH = 540
							}
							centerOffset := float64(viewH) * 0.45
							top := tab.Editor.LineTop(curLine)
							if top > centerOffset {
								tab.Editor.SetScrollY(top - centerOffset)
							} else {
								tab.Editor.SetScrollY(0)
							}
						}
					}

					// 当前段落聚焦模式（Focus Mode）：按语义块（代码块含空行 / 表格 / 公式 / 引用 / 自然段）与
					// LineTop 真实渲染高度计算遮罩边界，绝不截断代码块或糊住渲染卡片下半截
					if cfg.FocusMode && w.ActivePane == paneIdx && tab.Editor.Buffer.Len() > 0 {
						startLine, endLine := currentFocusBlockLines(tab)
						scrollY := tab.Editor.ScrollY()
						topY := float32(tab.Editor.LineTop(startLine)-scrollY) - 4
						var botY float32
						hasBottomVeil := false
						if endLine+1 < tab.Editor.Buffer.LineCount() {
							botY = float32(tab.Editor.LineTop(endLine+1)-scrollY) + 4
							hasBottomVeil = true
						}
						veil := t.Background.Alpha(0.58)
						ui.Box(c.Key(fmt.Sprintf("focus-veil-%d-%d", paneIdx, tab.ID))).
							Absolute().Fill().PassThrough().DrawOver(func(p *ui.Painter, r ui.Rect) {
							if topY > 0 {
								h := min(topY, r.H)
								if h > 0 {
									p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: h}, veil, 0)
								}
							}
							if hasBottomVeil && botY < r.H {
								startY := max(float32(0), botY)
								if r.H-startY > 0 {
									p.Fill(ui.Rect{X: r.X, Y: r.Y + startY, W: r.W, H: r.H - startY}, veil, 0)
								}
							}
						})
					}

					if cfg.ShowAnnotations && len(tab.Notes) > 0 {
						notesSnap := tab.Notes
						activeAnnID := w.ActiveAnnotationID
						ui.Box(c.Key(fmt.Sprintf("ann-strokes-%d-%d", paneIdx, tab.ID))).
							Absolute().Fill().PassThrough().DrawOver(func(p *ui.Painter, r ui.Rect) {
							livepreview.PaintTextAnnotationDecorations(p, r, tab.Editor, notesSnap, activeAnnID)
						})
					}

					// 行首/行间 "/" 与 "\" 快捷组件菜单 + 双向链接 [[ 补全菜单 + 脚注悬浮预览 + 论文划词高亮条 + 右页边批注微胶囊 + 原位批注浮层 + 左侧 "+" 区块格式选择器（仅活动窗格）
					if w.ActivePane == paneIdx {
						floatMinTop := float32(10)
						if !hasTabBar && cfg.GlassEffect {
							floatMinTop = max(dragH, 48) + 8
						}
						w.renderSlashMenuForTab(c, cfg, tab, edBounds.W, edBounds.H)
						w.renderWikiLinkMenuForTab(c, cfg, tab, edBounds.W, edBounds.H)
						w.renderCaretTextColorPickerForTab(c, cfg, tab, edBounds.W, edBounds.H)
						w.renderSelectionAnnotationBarForTab(c, cfg, tab, edBounds.W, edBounds.H, floatMinTop)
						if cfg.EnableLivePreview && tab.typingStyleArmed && tab.typingStyle.Color != "" && canChangeTextColor(tab) &&
							tab.typingStyleVer == tab.Editor.Buffer.Version() && tab.typingStyleOff == tab.Editor.Cursor() {
							if cr, ok := tab.Editor.Rect(tab.Editor.Cursor()); ok && cr.H > 0 {
								accent := ui.Hex(tab.typingStyle.Color)
								ui.Box(c.Key(fmt.Sprintf("typing-color-bar-%d-%d", paneIdx, tab.ID))).
									Absolute().Fill().PassThrough().DrawOver(func(p *ui.Painter, r ui.Rect) {
									barX := r.X + cr.X - 3
									barY := r.Y + cr.Y + cr.H - 1
									p.Fill(ui.Rect{X: barX, Y: barY, W: 7, H: 2.5}, accent, 1.2)
								})
							}
						}
						w.Guard.RenderUI(c, "ai", func() {
							w.renderAIInlinePopoverForTab(c, cfg, tab, edBounds.W, edBounds.H, floatMinTop)
						})
						w.renderMarginAnnotationPillsForTab(c, cfg, tab, horizPad, edBounds.H)
						w.renderMarkdownNotePopoverForTab(c, cfg, tab, edBounds.W, edBounds.H, floatMinTop)
						w.renderFootnotePopupForTab(c, cfg, tab)
						w.renderBlockPickerForTab(c, cfg, tb, tab, hasTabBar, horizPad, edBounds.H)
					}

					// Zed 风格平滑光标动效与拖尾覆盖层（仅在光标运动时请求 AnimationFrame，静止零开销；子块编辑态不绘制主编辑器拖尾）
					if cfg.CursorAnimEnabled && tab.CursorAnim != nil && w.ActivePane == paneIdx {
						if tab.LiveUI != nil && tab.LiveUI.HasActiveSubEditor() {
							tab.CursorAnim.Reset()
						} else {
							animOpts := cursoranim.Options{
								Enabled:  cfg.CursorAnimEnabled,
								Style:    cfg.CursorAnimStyle,
								Strength: cfg.CursorAnimStrength,
								Color:    t.Accent,
							}
							caretRect, caretOK := tab.Editor.Rect(tab.Editor.Cursor())
							if tab.CursorAnim.Update(c.Now(), tab.Editor.Cursor(), caretRect, caretOK, animOpts) {
								c.AnimationFrame()
							}
							tracker := tab.CursorAnim
							ui.Box(c.Key(fmt.Sprintf("cursor-anim-%d-%d", paneIdx, tab.ID))).
								Absolute().Fill().PassThrough().DrawOver(func(p *ui.Painter, r ui.Rect) {
								tracker.Paint(p, r.X, r.Y, animOpts)
							})
						}
					}

					// 空白文档占位提示语：按第 0 字节光标实际矩形（含顶部留白块与行号槽偏移）精确对齐绘制，
					// 彻底解决 mygo 内置 Placeholder 忽略 TopSpacerHeight 导致的上下错位问题！
					if tab.Editor.Buffer.Len() == 0 {
						px, py, ph := float32(8), float32(12), float32(cfg.FontSize)*cfg.LineHeight
						if !hasTabBar {
							py = max(tb.Height, 30) + 22
						}
						if cr, ok := tab.Editor.Rect(0); ok && cr.H > 0 {
							px, py, ph = cr.X, cr.Y, cr.H
						}
						ui.Row(c.Key(fmt.Sprintf("md-placeholder-%d-%d", paneIdx, tab.ID))).
							Absolute().Left(px).Top(py).Right(8).Height(ph).
							AlignItems(ui.Center).PassThrough().Children(func() {
							ui.Text(c, emptyEditorPlaceholderText()).
								Font(proseFamily).FontSize(float32(cfg.FontSize)).
								TextColor(t.TextMuted.Alpha(0.78)).SingleLine()
						})
					}
				})

				// 后台自动刷新当前笔记的反向链接（Backlinks 已迁入右侧知识与批注抽屉第 2 页签，不再常驻挤占编辑器底部空间）
				if cfg.ShowBacklinks && w.ActivePane == paneIdx {
					w.refreshBacklinksIfNeeded(cfg, tab)
				}
				// 阅读架文档滚动时防抖记录阅读进度与滚动位置
				if w.ActivePane == paneIdx {
					w.trackActiveReadingProgress(cfg, tab)
				}
			})
		})

		w.renderPaneRightScrollbar(c, cfg, dragH, paneIdx, tab, hasTabBar)

		// 2. 单文档态灵动一体化顶栏：GlassEffect 开启时呈现左右悬浮液态玻璃胶囊岛（透明高折射晶体直接悬浮于高对比纯白纸面滚动内容之上）
		if !hasTabBar && (paneIdx == 0 || w.SplitMode == SplitHorizontal) {
			fs := float32(cfg.UIFontSize)
			if fs < 11 {
				fs = 12
			}
			headerH := max(dragH, 40)
			isTopRight := (w.SplitMode == SplitNone && paneIdx == 0) || (w.SplitMode == SplitHorizontal && paneIdx == 1)

			availW := paneAvailW - 24
			if !cfg.GlassEffect || paneAvailW <= 0 {
				availW = 900
			}
			narrowTop := cfg.GlassEffect && availW < 580
			compactTop := cfg.GlassEffect && availW < 480

			headerBar := ui.Row(c.Key(fmt.Sprintf("top-drag-bar-%d", paneIdx))).AlignItems(ui.Center)
			if cfg.GlassEffect {
				headerBar.Absolute().Top(0).Left(0).Right(0).Height(48).Padding(10, 12, 0, 12).Gap(8).DragWindow()
			} else {
				headerBar.Absolute().Top(0).Left(0).Right(0).Height(headerH).Padding(0, 10, 0, 14).
					BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.55)).DragWindow()
			}
			headerHovered := headerBar.Hovered()

			docTitle, docPath, parentCrumb, edited := tabBreadcrumbMeta(tab)
			wsRoots := w.activeWorkspaceRoots(cfg)
			projCol, projName, hasProj := sidebar.ProjectColorForPath(wsRoots, docPath)
			_, onShelf := cfg.FindReadingShelfItem(docPath)
			starGold := ui.RGB(229, 169, 60)

			// 顶栏和左侧大纲使用相同的当前章节。
			activeSectionTitle, activeSectionLine := w.activeSectionForTab(tab)

			headerBar.Children(func() {
				collapsed := w.isTopHeaderLeftCollapsed(paneIdx)
				if collapsed {
					expTip := i18n.T("展开文件名与标签", "Expand Filename & Tabs")
					expBtn := ui.Row(c.Key(fmt.Sprintf("top-left-expand-%d", paneIdx))).
						Role(ui.RoleButton).Label(expTip).Tooltip(docTitle + " · " + i18n.T("点击展开", "Click to expand")).
						AlignItems(ui.Center).Justify(ui.Center).Gap(4).Cursor(ui.CursorPointer).Shrink(0).
						Transition(uianim.MicroFade())
					if cfg.GlassEffect {
						expBtn.Height(34).Padding(0, 9)
						liquidglass.ApplyInteractiveHoverOnly(c, fmt.Sprintf("top-left-expand-%d", paneIdx), expBtn, t, liquidglass.KindCapsule, 999).DragWindow()
					} else {
						expBtn.Height(26).Padding(0, 8).Radius(999).Background(t.Surface).Border(1, t.Border.Alpha(0.75))
						if expBtn.Hovered() {
							expBtn.Background(t.Background).Border(1, t.Accent.Alpha(0.5))
						}
					}
					expBtn.Children(func() {
						icCol := t.TextMuted
						if expBtn.Hovered() {
							icCol = t.Text
						}
						ui.Icon(c, icons.BenchoChevronRight).FontSize(fs + 1).TextColor(icCol)
						if edited {
							ui.Box(c).Size(5.5, 5.5).Radius(999).Background(t.Accent).Shrink(0)
						}
					})
					if expBtn.Clicked() {
						w.topHeaderLeftCollapsed[paneIdx] = false
						c.AnimationFrame()
					}
					if !cfg.GlassEffect {
						ui.Box(c).Grow(1).MinWidth(12).FillHeight().DragWindow()
					}
				} else {
					// 左侧：向左隐藏按钮 + 项目色标 + 路径 + 文档名 + 实时章节面包屑胶囊 + 快捷新建按钮
					leftRow := ui.Row(c.Key(fmt.Sprintf("top-glass-left-%d", paneIdx))).MinWidth(0).AlignItems(ui.Center).Gap(6).
						Transition(uianim.MicroFade())
					if cfg.GlassEffect {
						leftRow.Height(38).Padding(0, 8, 0, 6).Shrink(1)
						if availW > 300 {
							leftRow.MaxWidth(availW * 0.58).Clip()
						}
						liquidglass.ApplyInteractiveHoverOnly(c, fmt.Sprintf("top-glass-left-%d", paneIdx), leftRow, t, liquidglass.KindCapsule, 999).DragWindow()
					} else {
						leftRow.Grow(1)
					}
					leftRow.Children(func() {
						hideTip := i18n.T("向左隐藏文件名", "Hide Filename Left")
						hideBtn := ui.Button(c.Key(fmt.Sprintf("top-left-hide-%d", paneIdx)), "").KeepFocus().
							Label(hideTip).Tooltip(hideTip).Size(24, 24).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted.Alpha(0.75))
						if hideBtn.Hovered() {
							hideBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
						}
						hideBtn.Children(func() {
							ui.Icon(c, icons.BenchoChevronLeft).FontSize(fs + 0.5)
						})
						if hideBtn.Clicked() {
							w.topHeaderLeftCollapsed[paneIdx] = true
							c.AnimationFrame()
						}

						if hasProj {
							ui.Box(c).Size(7, 7).Radius(2).Background(projCol).Shrink(0)
							if !narrowTop && len(wsRoots) > 1 && !strings.EqualFold(projName, parentCrumb) {
								ui.Text(c, projName+" /").FontSize(fs - 0.8).TextColor(t.TextMuted).SingleLine()
							}
						}
						if !narrowTop && parentCrumb != "" {
							ui.Text(c, parentCrumb+" /").FontSize(fs - 0.8).TextColor(t.TextMuted).SingleLine()
						}
						titleAlpha := float32(0.86)
						if headerHovered || cfg.GlassEffect {
							titleAlpha = 1.0
						}
						ui.Text(c, docTitle).FontSize(fs).Bold().TextColor(t.Text.Alpha(titleAlpha)).SingleLine()
						if edited {
							ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent.Alpha(0.88)).Shrink(0)
						}

						if !compactTop && activeSectionTitle != "" {
							ui.Text(c, "›").FontSize(fs - 0.5).TextColor(t.TextMuted).Shrink(0)
							maxRunes := 26
							if narrowTop {
								maxRunes = 14
							}
							secLabel := "§ " + activeSectionTitle
							if len([]rune(secLabel)) > maxRunes {
								secLabel = string([]rune(secLabel)[:maxRunes]) + "…"
							}
							secBg := t.Surface
							secRadius := float32(6)
							if cfg.GlassEffect {
								secBg = t.Accent.Alpha(0.11)
								secRadius = 999
							}
							secBtn := ui.Button(c.Key(fmt.Sprintf("top-crumb-sec-%d", paneIdx)), secLabel).
								Label(i18n.T("定位当前大纲章节", "Locate current outline section")).FontSize(fs-1).Padding(2, 8).Radius(secRadius).
								Border(0, ui.Transparent).Background(secBg).TextColor(t.Accent)
							if secBtn.Hovered() {
								secBtn.Background(t.Accent.Alpha(0.18))
							}
							if secBtn.Clicked() {
								if cfg.ZenMode || !cfg.ShowSidebar || cfg.SidebarTab != config.SidebarOutline {
									w.updateConfig(func(x *config.Config) {
										x.ZenMode = false
										x.ShowSidebar = true
										x.SidebarTab = config.SidebarOutline
									})
								} else if activeSectionLine >= 0 {
									w.JumpToLine(activeSectionLine)
								}
								c.AnimationFrame()
							}
						}

						quickAdd := ui.Button(c.Key(fmt.Sprintf("single-top-add-%d", paneIdx)), "").
							Label(i18n.T("新建标签页 (Ctrl+T)", "New Tab (Ctrl+T)")).Size(28, 28).Padding(0).Radius(999).Center().
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
						if quickAdd.Hovered() {
							quickAdd.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
						}
						quickAdd.Children(func() {
							ui.Icon(c, icons.Plus).FontSize(fs)
						})
						if quickAdd.Clicked() {
							w.NewDocumentInPlace()
							c.AnimationFrame()
						}
					})
				}

				if cfg.GlassEffect {
					ui.Box(c).Grow(1).MinWidth(12).FillHeight().DragWindow()
				}

				// 右侧：收入文档库 + 阅读架收藏胶囊 + 快捷搜索/分屏图标 + 自定义窗口控制按钮（位于顶栏右侧独立区，绝不压迫正文首行）
				rightRow := ui.Row(c.Key(fmt.Sprintf("top-glass-right-%d", paneIdx))).Justify(ui.End).AlignItems(ui.Center).Gap(4).Shrink(0)
				if cfg.GlassEffect {
					rightRow.Height(38).Padding(0, 6)
					liquidglass.ApplyInteractiveHoverOnly(c, fmt.Sprintf("top-glass-right-%d", paneIdx), rightRow, t, liquidglass.KindCapsule, 999).DragWindow()
				}
				rightRow.Children(func() {
					if docPath != "" && w.isExternalFileForLibrary(cfg, docPath) {
						impRadius := float32(6)
						if cfg.GlassEffect {
							impRadius = 999
						}
						impTip := i18n.T("复制导入到文档库（保留原文件与已有批注）", "Copy-import into Library (keeps original file and annotations)")
						impBtn := ui.Row(c.Key(fmt.Sprintf("single-top-import-%d", paneIdx))).
							Role(ui.RoleButton).Label(i18n.T("收入文档库", "Import")).Tooltip(impTip).
							Radius(impRadius).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							Background(t.Accent.Alpha(0.12)).Border(1, t.Accent.Alpha(0.45))
						if compactTop {
							impBtn.Size(28, 28).Padding(0).Center()
						} else {
							impBtn.Padding(3, 9).Gap(4)
						}
						if impBtn.Hovered() {
							impBtn.Background(t.Accent.Alpha(0.22)).Border(1, t.Accent.Alpha(0.7))
						}
						impBtn.Children(func() {
							ui.Icon(c, icons.BenchoImport).FontSize(fs - 0.8).TextColor(t.Accent)
							if !compactTop {
								ui.Text(c, i18n.T("收入文档库", "Import")).FontSize(fs - 1.2).Bold().TextColor(t.Accent).SingleLine()
							}
						})
						if impBtn.Clicked() {
							if w.ActivePane != paneIdx {
								w.ActivePane = paneIdx
								w.syncActivePointers()
							}
							w.ImportActiveFileToLibraryAsync()
							c.AnimationFrame()
						}
					}
					if docPath != "" {
						shelfLabel := i18n.T("加入阅读架", "Add to Shelf")
						if onShelf != nil {
							shelfLabel = i18n.T("已在阅读架", "On Shelf")
						}
						shelfRadius := float32(6)
						if cfg.GlassEffect {
							shelfRadius = 999
						}
						shelfBtn := ui.Row(c.Key(fmt.Sprintf("single-top-shelf-%d", paneIdx))).
							Radius(shelfRadius).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							Tooltip(i18n.T("加入或移出长期阅读架 (Ctrl+Alt+D)", "Toggle Reading Shelf (Ctrl+Alt+D)"))
						if compactTop {
							shelfBtn.Size(28, 28).Padding(0).Center()
						} else {
							shelfBtn.Padding(3, 9).Gap(4)
						}
						if onShelf != nil {
							shelfBtn.Background(starGold.Alpha(0.16)).Border(1, starGold.Alpha(0.48))
						} else if shelfBtn.Hovered() {
							shelfBtn.Background(t.Border.Alpha(0.35)).Border(1, starGold.Alpha(0.55))
						} else if cfg.GlassEffect {
							shelfBtn.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
						} else {
							shelfBtn.Background(t.Surface).Border(1, t.Border.Alpha(0.8))
						}
						shelfBtn.Children(func() {
							if onShelf != nil {
								ui.Icon(c, icons.StarFilled).FontSize(fs - 0.8).TextColor(starGold)
								if !compactTop {
									ui.Text(c, shelfLabel).FontSize(fs - 1.2).Bold().TextColor(starGold).SingleLine()
								}
							} else {
								ui.Icon(c, icons.Star).FontSize(fs - 0.8).TextColor(t.TextMuted)
								if !compactTop {
									ui.Text(c, shelfLabel).FontSize(fs - 1.2).TextColor(t.TextMuted).SingleLine()
								}
							}
						})
						if shelfBtn.Clicked() {
							w.ToggleReadingShelf(docPath, w.currentDocH1Title())
							c.AnimationFrame()
						}
					}

					findBtn := ui.Button(c.Key(fmt.Sprintf("single-top-find-%d", paneIdx)), "").
						Label(i18n.T("文档内查找 (Ctrl+F)", "Find in Document (Ctrl+F)")).Size(28, 28).Padding(0).Radius(999).Center().
						Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
					if w.Finding {
						findBtn.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
					} else if findBtn.Hovered() {
						findBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
					}
					findBtn.Children(func() {
						ui.Icon(c, icons.Search).FontSize(fs + 0.5)
					})
					if findBtn.Clicked() {
						w.openFindOverlay(false)
						c.AnimationFrame()
					}

					spBtn := ui.Button(c.Key(fmt.Sprintf("single-top-split-%d", paneIdx)), "").
						Label(i18n.T("开启双栏对照 (Ctrl+\\)", "Split Right (Ctrl+\\)")).Size(28, 28).Padding(0).Radius(999).Center().
						Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
					if spBtn.Hovered() {
						spBtn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
					}
					spBtn.Children(func() {
						ui.Icon(c, icons.SplitHorizontal).FontSize(fs + 1)
					})
					if spBtn.Clicked() {
						w.ToggleSplitMode(SplitHorizontal)
						c.AnimationFrame()
					}

					if isTopRight && w.useCustomWindowControls(tb) {
						ui.Box(c).Width(1).Height(14).Background(t.Border.Alpha(0.65)).Margin(0, 3)
						w.renderWindowControlButtons(c, fmt.Sprintf("single-win-%d", paneIdx), fs)
					}
				})
			})
		}
	})
}

func (w *WindowController) renderPaneRightScrollbar(c *ui.Context, cfg config.Config, dragH float32, paneIdx int, tab *EditorTab, hasTabBar bool) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	viewH := float32(tab.Editor.ViewportHeight())
	if viewH <= 20 {
		viewH = tab.lastViewportH
	}
	contentH := float32(tab.Editor.LineTop(tab.Editor.Buffer.LineCount()))
	if viewH <= 20 || contentH-viewH <= 1 {
		tab.sbDragging = false
		return
	}

	t := c.Theme()
	topInset := float32(4)
	if !hasTabBar {
		topInset = max(dragH, 40) + 10
	}
	botInset := float32(4)
	if cfg.GlassEffect && !cfg.ZenMode {
		botInset = 42
	}

	barStyle := ui.ScrollbarStyle{
		TrackWidth: 12,
		ThumbWidth: 6,
		Radius:     3,
		MinLength:  28,
		Thumb:      t.TextMuted.Alpha(0.28),
		Hover:      t.TextMuted.Alpha(0.50),
		Active:     t.TextMuted.Alpha(0.70),
	}
	if cfg.GlassEffect {
		barStyle = ui.ScrollbarStyle{
			TrackWidth: 10,
			ThumbWidth: 5,
			Radius:     2.5,
			MinLength:  28,
			Thumb:      t.TextMuted.Alpha(0.26),
			Hover:      t.TextMuted.Alpha(0.48),
			Active:     t.TextMuted.Alpha(0.68),
		}
	}

	sbEl := ui.Box(c.Key(fmt.Sprintf("pane-right-scrollbar-%d-%d", paneIdx, tab.ID))).
		KeepFocus().Absolute().Top(topInset).Bottom(botInset).Right(2).
		Width(barStyle.TrackWidth).ZIndex(6).
		Label(i18n.T("文档滚动条", "Document Scrollbar"))
	trackH := sbEl.LayoutBounds().H
	if trackH <= 12 {
		trackH = max(float32(40), viewH-topInset-botInset)
	}
	bar := ui.Scrollbar{
		Box:     ui.Rect{W: barStyle.TrackWidth, H: trackH},
		View:    viewH,
		Content: contentH,
		Offset:  float32(tab.Editor.ScrollY()),
		Style:   barStyle,
	}

	sbEl.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputPointerDown || ev.Button != 0 {
			return
		}
		tab.restoreScrollFrames = 0
		if tab.LiveUI != nil {
			tab.LiveUI.CancelScrollPin()
		}
		t0, tLen := bar.Thumb()
		if ev.Y >= t0 && ev.Y <= t0+tLen {
			tab.sbDragThumbStart = t0
			tab.sbDragAccumY = 0
			tab.sbDragging = true
		} else {
			newTop := ev.Y - tLen*0.5
			tab.sbDragThumbStart = newTop
			tab.sbDragAccumY = 0
			tab.sbDragging = true
			tab.Editor.SetScrollY(float64(bar.OffsetAt(newTop)))
			c.AnimationFrame()
		}
	})

	_, dy, held := sbEl.Dragged()
	if held {
		tab.sbDragging = true
		if dy != 0 {
			tab.sbDragAccumY += dy
			tab.Editor.SetScrollY(float64(bar.OffsetAt(tab.sbDragThumbStart + tab.sbDragAccumY)))
			c.AnimationFrame()
		}
	} else if tab.sbDragging {
		tab.sbDragging = false
	}

	sbEl.DrawOver(func(p *ui.Painter, r ui.Rect) {
		paintBar := bar
		paintBar.Box = r
		p.ScrollbarTrack(paintBar)
		if contentH > 0 {
			if w.Finding && tab == w.activeTab() && len(w.findMatches) > 0 {
				tickCol := ui.RGBA(249, 115, 22, 0.72)
				lastY := float32(-10)
				for i, m := range w.findMatches {
					if i > 20000 {
						break
					}
					line := tab.Editor.Buffer.Pos(m.Start).Line
					yy := float32(tab.Editor.LineTop(line)/float64(contentH)) * r.H
					if yy-lastY < 2 {
						continue
					}
					lastY = yy
					p.Fill(ui.Rect{X: r.X + 2, Y: r.Y + yy, W: max(float32(2), r.W-4), H: 2}, tickCol, 0)
				}
			}
			curLine := tab.Editor.CursorPos().Line
			caretY := float32(tab.Editor.LineTop(curLine)/float64(contentH)) * r.H
			p.Fill(ui.Rect{X: r.X + 1, Y: r.Y + caretY, W: max(float32(2), r.W-2), H: 2}, t.Text.Alpha(0.45), 0)
		}
		p.ScrollbarThumb(paintBar, ui.ScrollbarState{
			Hovered:  sbEl.Hovered(),
			Dragging: tab.sbDragging,
		})
	})
}

func (w *WindowController) syncVisiblePanesEditorConfig(theme *ui.Theme, spec themes.Spec, cfg config.Config, tb ui.TitleBar) {
	isSplit := w.SplitMode != SplitNone
	for i, pane := range w.Panes {
		if i == 1 && !isSplit {
			continue
		}
		if pane == nil {
			continue
		}
		tab := pane.activeTab()
		if tab == nil {
			continue
		}
		hasTabBar := len(pane.Tabs) > 1 || isSplit
		topSpacer := max(tb.Height, 34) + 22
		if !hasTabBar && cfg.GlassEffect {
			topSpacer = max(tb.Height, 40) + 26
		}
		if hasTabBar {
			topSpacer = 12
		}
		w.syncTabEditorConfig(tab, theme, spec, cfg, topSpacer)
	}
}

func (w *WindowController) syncTabEditorConfig(tab *EditorTab, theme *ui.Theme, spec themes.Spec, cfg config.Config, topSpacer float32) {
	if tab == nil || tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	liveActive := cfg.EnableLivePreview && w.Guard.IsHealthy("livepreview")
	proseFamily := fonts.BuildFontStack(cfg.FontFamily, cfg.FontFallbacks, livepreview.ProseFont)
	edTheme := EditorTheme(spec, theme)
	tab.Editor.NoScrollbars = true
	tab.Editor.Scrollbar = ui.ScrollbarStyle{}

	tab.Editor.SoftWrap = cfg.SoftWrap
	tab.Editor.TabSize = cfg.TabWidth
	tab.Editor.LineHeight = cfg.LineHeight
	tab.Editor.Font = ui.Font{
		Family: proseFamily,
		Size:   float32(cfg.FontSize),
	}
	tab.Editor.NoIndentGuides = true
	tab.Editor.NoFolding = true
	tab.Editor.NoActiveLine = true
	tab.Editor.NoScrollPastEnd = true
	if cfg.ShowLineNumbers {
		tab.Editor.LineNumbers = editor.LineNumbersOn
	} else {
		tab.Editor.LineNumbers = editor.LineNumbersOff
	}
	tab.Editor.Theme = edTheme

	docPath := ""
	if tab.Host != nil {
		docPath = tab.Host.State().Path
	}
	if liveActive {
		w.syncArmedTypingStyleOnBufferChange(tab)
	}
	ver := tab.Editor.Buffer.Version()
	caretKey := caretSignatureOf(tab.Editor)
	uiRev := uint64(0)
	if tab.LiveUI != nil {
		uiRev = tab.LiveUI.Rev
	}

	// 大文档两阶段首帧（Phase 1）：仅初始化基础正文字体与顶部安全留白，跳过 Mermaid / 公式 AST / 代码块子编辑器等重装饰，
	// 待首帧呈现后于下一帧（AnimationFrame）再渐进挂载完整装饰。
	if liveActive && !tab.complexMounted {
		if tab.lastDecEnabled || tab.lastDecComplex || tab.lastDecTopSpacer != topSpacer || tab.lastDecVer != ver || tab.lastDecPath != docPath {
			tab.Editor.SetReplacements(nil)
			tab.Editor.SetLineStyles(nil)
			tab.Editor.TextBackgrounds = nil
			if topSpacer > 0 && tab.Editor.Buffer.LineCount() > 0 {
				h := topSpacer
				tab.Editor.SetBlocks([]editor.Block{{
					Line:   0,
					Above:  true,
					Height: h,
					Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
						e.Height(h)
					},
				}})
			} else {
				tab.Editor.SetBlocks(nil)
			}
			tab.lastDecEnabled = false
			tab.lastDecComplex = false
			tab.lastDecSuppressReveal = false
			tab.lastDecTopSpacer = topSpacer
			tab.lastAppliedBottomSpacer = 0
			tab.lastDecVer = ver
			tab.lastDecPath = docPath
		}
		tab.phaseTwoPending = true
		return
	}

	bottomSpacer := computeBottomSpacer(tab, cfg)

	w.ensureTabAnnotationsLoaded(tab)

	findSig := ""
	var liveFindMatches []livepreview.FindMatch
	if w.Finding && tab == w.activeTab() && len(w.findMatches) > 0 {
		findSig = fmt.Sprintf("%s:%d:%d:%v:%v:%v:%d", w.Query, w.MatchIdx, len(w.findMatches), w.FindCaseSensitive, w.FindWholeWord, w.FindRegex, ver)
		liveFindMatches = make([]livepreview.FindMatch, len(w.findMatches))
		for i, m := range w.findMatches {
			liveFindMatches[i] = livepreview.FindMatch{
				Start:  m.Start,
				End:    m.End,
				Active: i == w.MatchIdx,
			}
		}
	}

	viewportW := float32(0)
	if tab.lastViewportW > 120 {
		viewportW = float32(int(tab.lastViewportW) / 16 * 16)
	}

	sourceLineCount := tab.Editor.Buffer.LineCount()
	nonCaretChange := liveActive != tab.lastDecEnabled || tab.complexMounted != tab.lastDecComplex ||
		bottomSpacer != tab.lastDecBottomSpacer ||
		(!liveActive && (topSpacer != tab.lastDecTopSpacer || sourceLineCount != tab.lastDecSourceLineCount)) ||
		(liveActive && (ver != tab.lastDecVer ||
			cfg.FontSize != tab.lastDecFontSize || proseFamily != tab.lastDecFontFamily ||
			spec.ID != tab.lastDecThemeID || docPath != tab.lastDecPath ||
			w.assetEpoch != tab.lastDecAssetEpoch || uiRev != tab.lastDecUIRev ||
			cfg.CompactBlankLines != tab.lastDecCompactBlanks ||
			cfg.DecimalListNumbers != tab.lastDecListNumbers || cfg.TabWidth != tab.lastDecTabWidth ||
			cfg.ShowLineNumbers != tab.lastDecShowLineNumbers ||
			cfg.GlassEffect != tab.lastDecGlassEffect ||
			cfg.ShowAnnotations != tab.lastDecShowAnnotations ||
			tab.NotesRev != tab.lastDecNotesRev ||
			w.ActiveAnnotationID != tab.lastDecActiveAnnID ||
			findSig != tab.lastDecFindSig ||
			topSpacer != tab.lastDecTopSpacer ||
			viewportW != tab.lastDecViewportW))
	caretChanged := liveActive && caretKey != tab.lastDecCaretKey
	revealReleased := liveActive && tab.lastDecSuppressReveal && !tab.pointerSelecting
	needUpdate := nonCaretChange || ((caretChanged || revealReleased) && !tab.pointerSelecting)

	if needUpdate {
		if liveActive {
			baseDir := ""
			if docPath != "" {
				baseDir = filepath.Dir(docPath)
			} else if root := w.Sidebar.RootPath(); root != "" {
				baseDir = root
			}
			curTab := tab
			dec, err := safeguard.RunWithFallback(w.Guard, "livepreview", livepreview.Decorations{}, func() livepreview.Decorations {
				return livepreview.Compute(curTab.Editor, livepreview.Options{
					FontFamily:         proseFamily,
					BaseFontSize:       float32(cfg.FontSize),
					ViewportWidth:      viewportW,
					TopSpacerHeight:    topSpacer,
					BottomSpacerHeight: bottomSpacer,
					CompactBlankLines:  cfg.CompactBlankLines,
					DecimalListNumbers: cfg.DecimalListNumbers,
					ShowLineNumbers:    cfg.ShowLineNumbers,
					GlassEffect:        cfg.GlassEffect,
					SuppressReveal:     curTab.pointerSelecting,
					BaseDir:            baseDir,
					ThemeSpec:          spec,
					EditorTheme:        edTheme,
					UIState:            curTab.LiveUI,
					OnModify:           func() { w.syncTabBufferToHost(curTab) },
					OnCopyText:         w.copyTextToClipboard,
					OnOpenLink:         w.OpenMarkdownLink,
					OnAssetLoaded: func() {
						w.runOnUI(func() {
							w.assetEpoch++
						})
					},
					ShowAnnotations:    cfg.ShowAnnotations,
					Annotations:        curTab.Notes,
					ActiveAnnotationID: w.ActiveAnnotationID,
					OnAnnotateBlock: func(kind annotations.TargetKind, line int, quote string) {
						w.AnnotateBlock(curTab, kind, line, quote)
					},
					OnSelectAnnotation: w.SelectAnnotation,
					FindMatches:        liveFindMatches,
					BottomFooterText: func() string {
						curCfg := w.currentConfig()
						if !curCfg.EnableStats || curCfg.ZenMode || w.activeTab() != curTab || curTab.Editor == nil || curTab.Editor.Buffer == nil || curTab.Editor.Buffer.Len() == 0 {
							return ""
						}
						st := w.cachedStats
						if st.Words == 0 {
							return ""
						}
						if st.ReadMin > 0 {
							return i18n.Tf("%d 词 · 约 %d 分钟", "%d words · ~%d min", st.Words, st.ReadMin)
						}
						return i18n.Tf("%d 词 · < 1 分钟", "%d words · < 1 min", st.Words)
					},
					OnClickBottomFooter: func() {
						w.StatsPopoverOpen = !w.StatsPopoverOpen
					},
				})
			})
			if err != nil {
				applyTabLiveDecorations(tab.Editor, nil, nil, nil)
				tab.cachedLiveTextBgs = nil
				tab.lastAppliedBottomSpacer = 0
			} else {
				applyTabLiveDecorations(tab.Editor, dec.Replacements, dec.Blocks, dec.LineStyles)
				tab.cachedLiveTextBgs = dec.TextBackgrounds
				tab.lastAppliedBottomSpacer = bottomSpacer
			}
		} else {
			var srcBlocks []editor.Block
			if sourceLineCount > 0 {
				if topSpacer > 0 {
					th := topSpacer
					srcBlocks = append(srcBlocks, editor.Block{
						Line:   0,
						Above:  true,
						Height: th,
						Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
							e.Height(th)
						},
					})
				}
				if bottomSpacer > 0 {
					bh := bottomSpacer
					srcBlocks = append(srcBlocks, editor.Block{
						Line:   sourceLineCount - 1,
						Above:  false,
						Height: bh,
						Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
							e.Height(bh)
						},
					})
					tab.lastAppliedBottomSpacer = bh
				} else {
					tab.lastAppliedBottomSpacer = 0
				}
			} else {
				tab.lastAppliedBottomSpacer = 0
			}
			applyTabLiveDecorations(tab.Editor, nil, srcBlocks, nil)
			tab.cachedLiveTextBgs = nil
		}
		tab.lastDecSourceLineCount = sourceLineCount
		tab.lastDecVer = ver
		tab.lastDecCaretKey = caretKey
		tab.lastDecFontSize = cfg.FontSize
		tab.lastDecFontFamily = proseFamily
		tab.lastDecThemeID = spec.ID
		tab.lastDecPath = docPath
		tab.lastDecAssetEpoch = w.assetEpoch
		tab.lastDecUIRev = uiRev
		tab.lastDecEnabled = liveActive
		tab.lastDecComplex = tab.complexMounted
		tab.lastDecCompactBlanks = cfg.CompactBlankLines
		tab.lastDecListNumbers = cfg.DecimalListNumbers
		tab.lastDecTabWidth = cfg.TabWidth
		tab.lastDecSuppressReveal = liveActive && tab.pointerSelecting
		tab.lastDecShowLineNumbers = cfg.ShowLineNumbers
		tab.lastDecGlassEffect = cfg.GlassEffect
		tab.lastDecShowAnnotations = cfg.ShowAnnotations
		tab.lastDecNotesRev = tab.NotesRev
		tab.lastDecActiveAnnID = w.ActiveAnnotationID
		tab.lastDecTopSpacer = topSpacer
		tab.lastDecBottomSpacer = bottomSpacer
		tab.lastDecViewportW = viewportW
		tab.lastDecFindSig = "" // 强制同步合并查找高亮
	}

	// 合并行内代码底纹与查找全部匹配高亮（同时支持即时渲染与纯源码模式）
	if needUpdate || findSig != tab.lastDecFindSig {
		findBgs := w.buildFindMatchBackgrounds(theme, tab)
		if len(findBgs) == 0 {
			tab.Editor.TextBackgrounds = tab.cachedLiveTextBgs
		} else {
			merged := make([]editor.TextBackground, 0, len(tab.cachedLiveTextBgs)+len(findBgs))
			merged = append(merged, tab.cachedLiveTextBgs...)
			merged = append(merged, findBgs...)
			tab.Editor.TextBackgrounds = merged
		}
		tab.lastDecFindSig = findSig
	}
}

// currentFocusBlockLines 计算聚焦模式（Focus Mode）下当前正在编辑的完整语义块行范围 [startLine, endLine]：
//   - 若正在编辑代码块 / 公式块 / 表格卡片，聚焦整个卡片所在行区间；
//   - 若光标位于包含空行的围栏代码块、块级公式或表格内，完整保留整个块，不因内部空行被截断遮暗；
//   - 否则按上下空行聚合自然段。
func currentFocusBlockLines(tab *EditorTab) (int, int) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return 0, 0
	}
	b := tab.Editor.Buffer
	n := b.LineCount()
	if n == 0 {
		return 0, 0
	}
	line := tab.Editor.CursorPos().Line
	if tab.LiveUI != nil {
		switch {
		case tab.LiveUI.CodeLine >= 0 && tab.LiveUI.CodeLine < n:
			line = tab.LiveUI.CodeLine
		case tab.LiveUI.MathLine >= 0 && tab.LiveUI.MathLine < n:
			line = tab.LiveUI.MathLine
		case tab.LiveUI.TableLine >= 0 && tab.LiveUI.TableLine < n:
			line = tab.LiveUI.TableLine
		}
	}
	if line < 0 {
		line = 0
	} else if line >= n {
		line = n - 1
	}

	// 扫描块级结构，命中围栏代码块 / 数学公式 / 表格时返回整块范围
	for i := 0; i < n; i++ {
		trimmed := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if m, fLen, _, ok := livepreview.FencePrefix(trimmed); ok {
			end := n - 1
			for j := i + 1; j < n; j++ {
				if livepreview.IsClosingFence(strings.TrimSpace(strings.TrimRight(b.Line(j), "\r")), m, fLen) {
					end = j
					break
				}
			}
			if line >= i && line <= end {
				return i, end
			}
			i = end
			continue
		}
		if mFirst, mLast, ok := livepreview.DisplayMathSpanAt(b, i); ok && mFirst == i {
			if line >= mFirst && line <= mLast {
				return mFirst, mLast
			}
			i = mLast
			continue
		}
		if strings.HasPrefix(trimmed, "|") && i+1 < n && strings.Contains(b.Line(i+1), "---") {
			end := i + 1
			for end+1 < n && strings.HasPrefix(strings.TrimSpace(b.Line(end+1)), "|") {
				end++
			}
			if line >= i && line <= end {
				return i, end
			}
			i = end
			continue
		}
		if i > line {
			break
		}
	}

	startLine := line
	for startLine > 0 && strings.TrimSpace(b.Line(startLine-1)) != "" {
		startLine--
	}
	endLine := line
	for endLine+1 < n && strings.TrimSpace(b.Line(endLine+1)) != "" {
		endLine++
	}
	return startLine, endLine
}

// currentParagraphByteRange 计算光标所在自然段（上下空行之间）的起止字节偏移。
func currentParagraphByteRange(b *editor.Buffer, line int) (int, int) {
	if b == nil || b.LineCount() == 0 {
		return 0, 0
	}
	if line < 0 {
		line = 0
	}
	if line >= b.LineCount() {
		line = b.LineCount() - 1
	}
	startLine := line
	for startLine > 0 && strings.TrimSpace(b.Line(startLine-1)) != "" {
		startLine--
	}
	endLine := line
	for endLine+1 < b.LineCount() && strings.TrimSpace(b.Line(endLine+1)) != "" {
		endLine++
	}
	startOff := b.Offset(editor.Pos{Line: startLine, Col: 0})
	endOff := b.Offset(editor.Pos{Line: endLine, Col: len(strings.TrimRight(b.Line(endLine), "\r"))})
	return startOff, endOff
}

func applyTabLiveDecorations(ed *editor.State, repls []editor.Replacement, blocks []editor.Block, styles []editor.LineStyle) {
	if ed == nil {
		return
	}
	if !ed.SoftWrap || ed.Buffer == nil {
		ed.SetReplacements(repls)
		ed.SetBlocks(blocks)
		ed.SetLineStyles(styles)
		return
	}
	oldRepls := append([]editor.Replacement(nil), ed.Replacements()...)
	oldStyles := append([]editor.LineStyle(nil), ed.LineStyles()...)
	ed.SetReplacements(repls)
	ed.SetBlocks(blocks)
	ed.SetLineStyles(styles)
	prewarmChangedWraps(ed, oldRepls, repls, oldStyles, styles)
}

// prewarmChangedWraps 在 SetReplacements/SetLineStyles 失效软折行高度缓存后立即重算受影响行高，
// 防止点击行内语法时第 1 帧高度回退为 1 行导致下方数学公式或代码块卡片上下抽动。
func prewarmChangedWraps(ed *editor.State, oldRepls, newRepls []editor.Replacement, oldStyles, newStyles []editor.LineStyle) {
	if ed == nil || !ed.SoftWrap || ed.Buffer == nil {
		return
	}
	buf := ed.Buffer
	nLines := buf.LineCount()
	bufLen := buf.Len()
	if nLines <= 0 {
		return
	}
	dirty := make(map[int]struct{})
	clamp := func(off int) int {
		if off < 0 {
			return 0
		}
		if off > bufLen {
			return bufLen
		}
		return off
	}
	markRange := func(start, end int) {
		start, end = clamp(start), clamp(end)
		if end < start {
			start, end = end, start
		}
		startLine := buf.Pos(start).Line
		endLine := buf.Pos(end).Line
		if endLine-startLine > 4 {
			return
		}
		for ln := startLine; ln <= endLine && ln < nLines; ln++ {
			dirty[ln] = struct{}{}
		}
	}
	replEqual := func(a, b editor.Replacement) bool {
		return a.Start == b.Start && a.End == b.End &&
			a.Text == b.Text && a.Width == b.Width && a.Color == b.Color &&
			a.Interactive == b.Interactive && a.Label == b.Label &&
			(a.Content != nil) == (b.Content != nil)
	}
	for i, j := 0, 0; i < len(oldRepls) || j < len(newRepls); {
		switch {
		case i < len(oldRepls) && j < len(newRepls) && replEqual(oldRepls[i], newRepls[j]):
			i++
			j++
		case j >= len(newRepls) || (i < len(oldRepls) && (oldRepls[i].Start < newRepls[j].Start || (oldRepls[i].Start == newRepls[j].Start && oldRepls[i].End <= newRepls[j].End))):
			markRange(oldRepls[i].Start, oldRepls[i].End)
			i++
		default:
			markRange(newRepls[j].Start, newRepls[j].End)
			j++
		}
	}
	for i, j := 0, 0; i < len(oldStyles) || j < len(newStyles); {
		switch {
		case i < len(oldStyles) && j < len(newStyles) && oldStyles[i] == newStyles[j]:
			i++
			j++
		case j >= len(newStyles) || (i < len(oldStyles) && oldStyles[i].Line <= newStyles[j].Line):
			if ln := oldStyles[i].Line; ln >= 0 && ln < nLines {
				dirty[ln] = struct{}{}
			}
			i++
		default:
			if ln := newStyles[j].Line; ln >= 0 && ln < nLines {
				dirty[ln] = struct{}{}
			}
			j++
		}
	}
	if len(dirty) == 0 {
		return
	}
	for _, sel := range ed.Selections() {
		if ln := buf.Pos(clamp(sel.Head)).Line; ln >= 0 && ln < nLines {
			dirty[ln] = struct{}{}
		}
		if ln := buf.Pos(clamp(sel.Anchor)).Line; ln >= 0 && ln < nLines {
			dirty[ln] = struct{}{}
		}
	}
	for ln := range dirty {
		_, _ = ed.Rect(buf.Offset(editor.Pos{Line: ln, Col: 0}))
	}
}

// advancePendingPhaseTwo 在第 1 帧构建结束后将等待渐进挂载的大文档标签页推进到第 2 帧。
func (w *WindowController) advancePendingPhaseTwo() bool {
	any := false
	isSplit := w.SplitMode != SplitNone
	for i, pane := range w.Panes {
		if i == 1 && !isSplit {
			continue
		}
		if pane == nil {
			continue
		}
		if tab := pane.activeTab(); tab != nil && tab.phaseTwoPending {
			tab.phaseTwoPending = false
			tab.complexMounted = true
			any = true
		}
	}
	return any
}

func (w *WindowController) checkVisibleBuffersEdited() {
	isSplit := w.SplitMode != SplitNone
	for i, pane := range w.Panes {
		if i == 1 && !isSplit {
			continue
		}
		if pane != nil {
			w.checkTabBufferEdited(pane.activeTab())
		}
	}
}

func (w *WindowController) checkTabBufferEdited(tab *EditorTab) {
	if tab == nil || tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	ver := tab.Editor.Buffer.Version()
	if ver == tab.lastObservedEditVer {
		return
	}
	tab.lastObservedEditVer = ver
	w.tryAutoCreateBlockOnEnterForTab(tab)
	nextVer := tab.Editor.Buffer.Version()
	tab.lastObservedEditVer = nextVer
	// 同步所有共享同一 Buffer 的其他分屏标签版本号，避免重复触发建块
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, other := range pane.Tabs {
			if other != nil && other != tab && other.Editor != nil && other.Editor.Buffer == tab.Editor.Buffer {
				other.lastObservedEditVer = nextVer
			}
		}
	}
	w.syncTabBufferToHost(tab)
	if tab == w.activeTab() {
		w.lastObservedEditVer = nextVer
	}
}

func (w *WindowController) syncTabBufferToHost(tab *EditorTab) {
	if tab != nil && tab.Host != nil && tab.Editor != nil && tab.Editor.Buffer != nil {
		tab.Host.Set(docstore.BufferText(tab.Editor.Buffer))
	}
}

func (w *WindowController) replaceTabContent(tab *EditorTab, text, fileNameOrPath string) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	if tab.LiveUI != nil {
		tab.LiveUI.Reset()
	}
	if tab.CursorAnim != nil {
		tab.CursorAnim.Reset()
	}
	tab.Editor.Buffer.SetLanguage(editor.LanguageFor(fileNameOrPath))
	tab.Editor.Buffer.EditRemote(editor.Edit{Start: 0, End: tab.Editor.Buffer.Len(), Text: text})
	tab.lastObservedEditVer = tab.Editor.Buffer.Version()
	tab.needFocus = true
	initOff := livepreview.InitialCaretOffset(tab.Editor.Buffer)
	tab.Editor.Select(initOff, initOff)
	tab.restoreScrollFrames = 0
	tab.lastReadingPos = docstore.SessionTab{}
	tab.outlinePos = outlinePosition{}
	tab.outlineState = sidebar.OutlineState{}
	tab.readingPosSeq = 0
	tab.pdfRestorePending = false
	tab.Editor.SetScrollY(0)
	tab.complexMounted = !isLargeDocBuffer(tab.Editor.Buffer)
	tab.phaseTwoPending = false
	tab.lastDecComplex = false
	tab.lastDecSuppressReveal = false
	tab.lastAppliedBottomSpacer = 0
	tab.lastDecBottomSpacer = 0
	tab.lastDecSourceLineCount = 0
	tab.lastDecVer = 0
	tab.lastDecPath = ""
	if w.AI.open && w.AI.target.tab == tab {
		w.CloseAIInline()
	}
	tab.Notes = nil
	tab.NotesLoadedPath = ""
	tab.NotesLoading = false
	tab.NotesSavePending = false
	tab.NotesLoadGen++
	tab.NotesReconcileVer = 0
	tab.NotesRev++
	if tab == w.activeTab() {
		w.commitActiveAnnotationEdit()
		w.ActiveAnnotationID = ""
		w.lastObservedEditVer = tab.lastObservedEditVer
		w.cachedValid = false
		if w.Finding {
			w.invalidateFindCache()
			w.recomputeFindMatches()
		}
	}
}

func computeBottomSpacer(tab *EditorTab, cfg config.Config) float32 {
	const baseBottomSpacer = float32(72)
	vh := float32(tab.Editor.ViewportHeight())
	if vh <= 40 {
		vh = tab.lastViewportH
	}
	if cfg.TypewriterMode {
		if vh <= 0 {
			vh = 540
		}
		return max(float32(200), float32(int(vh*0.50)/16*16))
	}
	if vh <= 40 || tab.Editor == nil || tab.Editor.Buffer == nil || tab.Editor.Buffer.LineCount() == 0 {
		return baseBottomSpacer
	}
	totalH := tab.Editor.LineTop(tab.Editor.Buffer.LineCount())
	naturalH := totalH - float64(tab.lastAppliedBottomSpacer)
	wasOverscroll := tab.lastAppliedBottomSpacer > baseBottomSpacer
	exceeds := naturalH+float64(baseBottomSpacer) > float64(vh)
	if wasOverscroll {
		exceeds = naturalH+float64(baseBottomSpacer) >= float64(vh)-24
	}
	if !exceeds {
		return baseBottomSpacer
	}
	overscroll := float32(int(vh*0.40) / 16 * 16)
	return max(float32(200), min(float32(420), overscroll))
}

func caretSignatureOf(ed *editor.State) string {
	if ed == nil {
		return ""
	}
	sels := ed.Selections()
	if len(sels) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, s := range sels {
		fmt.Fprintf(&sb, "%d:%d,", s.Start(), s.End())
	}
	return sb.String()
}

// ==================== 工作区文件 / 文件夹管理（新建、重命名、删除） ====================

// TriggerNewFileInSidebar 展开左侧边栏文件树并弹出内联「新建 Markdown 文件」输入框。
func (w *WindowController) TriggerNewFileInSidebar() {
	root := w.Sidebar.RootPath()
	if w.Sidebar == nil || root == "" {
		w.NewDocumentInPlace()
		return
	}
	w.updateConfig(func(c *config.Config) {
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})
	if w.Sidebar.NeedsRootLoad() {
		w.loadWorkspaceRootAsync(root)
	}
	if tab := w.activeTab(); tab != nil {
		tab.needFocus = false
	}
	w.Sidebar.BeginNewFile(root)
}

// TriggerNewFolderInSidebar 展开左侧边栏文件树并弹出内联「新建文件夹」输入框。
func (w *WindowController) TriggerNewFolderInSidebar() {
	root := w.Sidebar.RootPath()
	if w.Sidebar == nil || root == "" {
		w.notify(i18n.T("请先打开工作区文件夹", "Open a Workspace Folder First"), i18n.T("按 Ctrl+Shift+P 搜索「打开笔记文件夹」", "Press Ctrl+Shift+P and select \"Open Folder\""), "warning")
		return
	}
	w.updateConfig(func(c *config.Config) {
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarFiles
	})
	if w.Sidebar.NeedsRootLoad() {
		w.loadWorkspaceRootAsync(root)
	}
	if tab := w.activeTab(); tab != nil {
		tab.needFocus = false
	}
	w.Sidebar.BeginNewFolder(root)
}

// CreateFileInWorkspace 在指定目录下创建新 Markdown/文本文件并立即打开（未写扩展名时自动补全 .md）。
func (w *WindowController) CreateFileInWorkspace(dir, name string) error {
	name = strings.TrimSpace(name)
	if dir == "" && w.Sidebar != nil {
		dir = w.Sidebar.RootPath()
	}
	if dir == "" || name == "" {
		return nil
	}
	if filepath.Ext(name) == "" {
		name += ".md"
	}
	fullPath := filepath.Join(dir, name)
	if _, err := os.Stat(fullPath); err == nil {
		// 文件已存在时直接打开它，不覆写原有内容
		if openErr := w.OpenFileInPlace(fullPath); openErr != nil {
			w.notify(i18n.T("打开已有文件失败", "Failed to Open Existing File"), openErr.Error(), "error")
			return openErr
		}
		w.notify(i18n.T("已打开已有文件", "Opened Existing File"), filepath.Base(fullPath), "info")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		w.notify(i18n.T("创建文件失败", "Failed to Create File"), err.Error(), "error")
		return err
	}
	if err := os.WriteFile(fullPath, []byte(""), 0o644); err != nil {
		w.notify(i18n.T("创建文件失败", "Failed to Create File"), err.Error(), "error")
		return err
	}
	w.RefreshWorkspace()
	if w.Sidebar != nil {
		w.Sidebar.TreeOutline.Open.Add(dir)
	}
	if err := w.OpenFileInPlace(fullPath); err != nil {
		w.notify(i18n.T("打开新建文件失败", "Failed to Open New File"), err.Error(), "error")
		return err
	}
	w.notify(i18n.T("已新建文件", "File Created"), filepath.Base(fullPath), "success")
	return nil
}

// CreateFolderInWorkspace 在指定目录下创建新文件夹并刷新文件树。
func (w *WindowController) CreateFolderInWorkspace(dir, name string) error {
	name = strings.TrimSpace(name)
	if dir == "" && w.Sidebar != nil {
		dir = w.Sidebar.RootPath()
	}
	if dir == "" || name == "" {
		return nil
	}
	fullPath := filepath.Join(dir, name)
	if err := os.MkdirAll(fullPath, 0o755); err != nil {
		w.notify(i18n.T("创建文件夹失败", "Failed to Create Folder"), err.Error(), "error")
		return err
	}
	w.RefreshWorkspace()
	if w.Sidebar != nil {
		w.Sidebar.TreeOutline.Open.Add(dir)
		w.Sidebar.TreeOutline.Open.Add(fullPath)
	}
	w.notify(i18n.T("已新建文件夹", "Folder Created"), filepath.Base(fullPath), "success")
	return nil
}

func (w *WindowController) applyMovedOrRenamedPath(absOld, absNew string, isDir bool) {
	mapMovedPath := func(p string) (string, bool) {
		if p == "" {
			return "", false
		}
		cleanP := filepath.Clean(p)
		if sameFilePathClean(cleanP, absOld) {
			return absNew, true
		}
		if isDir && pathWithinDir(absOld, cleanP) {
			relBase, relTarget := absOld, cleanP
			if runtime.GOOS == "windows" {
				relBase = strings.ToLower(absOld)
				relTarget = strings.ToLower(cleanP)
			}
			if rel, relErr := filepath.Rel(relBase, relTarget); relErr == nil {
				depth := strings.Count(filepath.ToSlash(rel), "/") + 1
				parts := strings.Split(filepath.ToSlash(cleanP), "/")
				if len(parts) >= depth {
					rel = filepath.FromSlash(strings.Join(parts[len(parts)-depth:], "/"))
				}
				return filepath.Join(absNew, rel), true
			}
		}
		return "", false
	}

	type tabBind struct {
		tab     *EditorTab
		newPath string
	}
	var matches []tabBind
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab == nil || tab.Host == nil {
				continue
			}
			if newPath, ok := mapMovedPath(tab.Host.State().Path); ok {
				matches = append(matches, tabBind{tab: tab, newPath: newPath})
			}
		}
	}
	handledHosts := make(map[DocumentHost]bool, len(matches))
	w.readingHistory.RemapPaths(mapMovedPath)
	for _, m := range matches {
		tab := m.tab
		if !handledHosts[tab.Host] {
			handledHosts[tab.Host] = true
			wasDirty := tab.Host.State().Edited
			prevContent := tab.Host.Content()
			_, _ = tab.Host.OpenFile(m.newPath)
			if wasDirty {
				tab.Host.Set(prevContent)
			}
		}
		tab.NotesLoadedPath = m.newPath
		if tab.IsPDF && tab.PDF != nil {
			tab.PDF.Path = m.newPath
		}
	}

	w.updateConfig(func(c *config.Config) {
		for i := range c.ReadingShelf {
			if np, ok := mapMovedPath(c.ReadingShelf[i].Path); ok {
				c.ReadingShelf[i].Path = np
			}
		}
		for i := range c.RecentFiles {
			if np, ok := mapMovedPath(c.RecentFiles[i]); ok {
				c.RecentFiles[i] = np
			}
		}
	})
}

// RenamePathInWorkspace 重命名工作区内的文件或文件夹，并同步更新已打开的标签页路径。
func (w *WindowController) RenamePathInWorkspace(oldPath, newName string) error {
	newName = strings.TrimSpace(newName)
	if oldPath == "" || newName == "" {
		return nil
	}
	absOld, err := filepath.Abs(oldPath)
	if err != nil {
		absOld = filepath.Clean(oldPath)
	}
	absNew := filepath.Join(filepath.Dir(absOld), newName)
	if sameFilePathClean(absOld, absNew) {
		return nil
	}
	performRename := func() (bool, error) {
		st, statErr := os.Stat(absOld)
		isDir := statErr == nil && st.IsDir()
		if err := os.Rename(absOld, absNew); err != nil {
			return false, err
		}
		annotstore.NotifyPathRenamed(absOld, absNew)
		return isDir, nil
	}
	applyRename := func(isDir bool, renameErr error) error {
		if renameErr != nil {
			w.notify(i18n.T("重命名失败", "Rename Failed"), renameErr.Error(), "error")
			return renameErr
		}
		w.applyMovedOrRenamedPath(absOld, absNew, isDir)
		w.RefreshWorkspace()
		w.syncWindowTitle()
		w.notify(i18n.T("已重命名", "Renamed"), filepath.Base(absNew), "success")
		return nil
	}
	if w.window() == nil {
		isDir, rerr := performRename()
		return applyRename(isDir, rerr)
	}
	go func() {
		isDir, rerr := performRename()
		w.runOnUI(func() {
			_ = applyRename(isDir, rerr)
		})
	}()
	return nil
}

func pathWithinDir(dir, target string) bool {
	if dir == "" || target == "" {
		return false
	}
	cleanDir := filepath.Clean(dir)
	cleanTarget := filepath.Clean(target)
	if runtime.GOOS == "windows" {
		cleanDir = strings.ToLower(cleanDir)
		cleanTarget = strings.ToLower(cleanTarget)
	}
	if cleanDir == cleanTarget {
		return true
	}
	rel, err := filepath.Rel(cleanDir, cleanTarget)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// MovePathInWorkspace 将工作区内的文件或文件夹移动到目标文件夹，并同步更新已打开标签页、阅读架、最近文件与批注索引。
func (w *WindowController) MovePathInWorkspace(srcPath, targetDir string) error {
	srcPath = strings.TrimSpace(srcPath)
	targetDir = strings.TrimSpace(targetDir)
	if srcPath == "" || targetDir == "" {
		return nil
	}
	absSrc, err := filepath.Abs(srcPath)
	if err != nil {
		absSrc = filepath.Clean(srcPath)
	}
	absTargetDir, err := filepath.Abs(targetDir)
	if err != nil {
		absTargetDir = filepath.Clean(targetDir)
	}
	if sameFilePathClean(filepath.Dir(absSrc), absTargetDir) {
		return nil
	}
	absDst := filepath.Join(absTargetDir, filepath.Base(absSrc))

	type moveOutcome struct {
		isDir   bool
		warn    bool
		title   string
		message string
		err     error
	}
	performMove := func() moveOutcome {
		srcInfo, serr := os.Stat(absSrc)
		if serr != nil {
			return moveOutcome{title: i18n.T("移动失败", "Move Failed"), message: serr.Error(), err: serr}
		}
		dstInfo, derr := os.Stat(absTargetDir)
		if derr != nil || !dstInfo.IsDir() {
			if derr == nil {
				derr = fmt.Errorf("target is not a directory: %s", absTargetDir)
			}
			return moveOutcome{title: i18n.T("移动失败", "Move Failed"), message: derr.Error(), err: derr}
		}
		if sameFilePathClean(absSrc, absTargetDir) || (srcInfo.IsDir() && pathWithinDir(absSrc, absTargetDir)) {
			cerr := fmt.Errorf("cannot move folder into itself or subfolder")
			return moveOutcome{
				warn:    true,
				title:   i18n.T("无法移动", "Cannot Move"),
				message: i18n.T("不能将文件夹移动到自身或子目录内", "Cannot move a folder into itself or a subfolder"),
				err:     cerr,
			}
		}
		if _, statErr := os.Stat(absDst); statErr == nil {
			cerr := fmt.Errorf("destination already exists: %s", absDst)
			return moveOutcome{
				warn:    true,
				title:   i18n.T("无法移动", "Cannot Move"),
				message: i18n.Tf("目标文件夹已存在「%s」", "\"%s\" already exists in destination folder", filepath.Base(absDst)),
				err:     cerr,
			}
		}
		if rerr := os.Rename(absSrc, absDst); rerr != nil {
			return moveOutcome{title: i18n.T("移动失败", "Move Failed"), message: rerr.Error(), err: rerr}
		}
		annotstore.NotifyPathRenamed(absSrc, absDst)
		return moveOutcome{isDir: srcInfo.IsDir()}
	}
	applyMove := func(out moveOutcome) error {
		if out.err != nil {
			kind := "error"
			if out.warn {
				kind = "warning"
			}
			w.notify(out.title, out.message, kind)
			return out.err
		}
		w.applyMovedOrRenamedPath(absSrc, absDst, out.isDir)
		if w.Sidebar != nil {
			w.Sidebar.TreeOutline.Open.Add(absTargetDir)
		}
		w.RefreshWorkspace()
		w.syncWindowTitle()
		w.notify(i18n.T("已移动", "Moved"), filepath.Base(absDst), "success")
		return nil
	}
	if w.window() == nil {
		return applyMove(performMove())
	}
	go func() {
		out := performMove()
		w.runOnUI(func() {
			_ = applyMove(out)
		})
	}()
	return nil
}

// moveToTrash 将文件或文件夹移入系统回收站（单测可替换为桩实现）。
var moveToTrash = func(path string) error { return mygo.Shell.TrashItem(path) }

// ConfirmDeletePathInWorkspace 侧边栏右键删除入口：先弹出原生二次确认对话框，确认后移入回收站；
// 若无法移入回收站（如网络盘、超出回收站容量），再次询问是否永久删除。
func (w *WindowController) ConfirmDeletePathInWorkspace(targetPath string) {
	if targetPath == "" {
		return
	}
	isDir := false
	if info, err := os.Stat(targetPath); err == nil && info.IsDir() {
		isDir = true
	}
	kind := i18n.T("文件", "file")
	deleteTitle := i18n.T("删除文件", "Delete File")
	if isDir {
		kind = i18n.T("文件夹", "folder")
		deleteTitle = i18n.T("删除文件夹", "Delete Folder")
	}
	name := filepath.Base(targetPath)
	parent := w.window()
	go func() {
		detail := targetPath
		if isDir {
			detail += i18n.T("\n\n文件夹内的全部内容都会被一并删除。", "\n\nAll contents inside this folder will also be removed.")
		}
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:             parent,
			Type:               mygo.MessageWarning,
			Title:              deleteTitle,
			Message:            i18n.Tf("确定要将%s「%s」移到回收站吗？", "Move %s \"%s\" to Trash?", kind, name),
			Detail:             detail,
			Buttons:            []string{i18n.T("移到回收站", "Move to Trash"), i18n.T("取消", "Cancel")},
			DefaultButton:      1,
			CancelButton:       1,
			DestructiveButtons: []int{0},
		})
		if err != nil || res.Button != 0 {
			return
		}
		w.runOnUI(func() {
			trashErr := w.DeletePathInWorkspace(targetPath)
			if trashErr == nil {
				return
			}
			if _, statErr := os.Stat(targetPath); statErr != nil {
				return // 已不存在（例如系统已直接删除），无需再询问
			}
			go func() {
				res2, err2 := mygo.Dialog.Message(mygo.MessageOptions{
					Parent:             parent,
					Type:               mygo.MessageWarning,
					Title:              i18n.T("无法移到回收站", "Unable to Move to Trash"),
					Message:            i18n.Tf("%s「%s」无法移到回收站，是否永久删除？", "Cannot move %s \"%s\" to Trash. Delete permanently?", kind, name),
					Detail:             trashErr.Error() + i18n.T("\n\n永久删除后无法恢复。", "\n\nThis action cannot be undone."),
					Buttons:            []string{i18n.T("永久删除", "Delete Permanently"), i18n.T("取消", "Cancel")},
					DefaultButton:      1,
					CancelButton:       1,
					DestructiveButtons: []int{0},
				})
				if err2 != nil || res2.Button != 0 {
					return
				}
				w.runOnUI(func() { _ = w.deletePathPermanently(targetPath) })
			}()
		})
	}()
}

// DeletePathInWorkspace 将工作区内的文件或文件夹移入系统回收站，并自动关闭对应已打开的标签页。
func (w *WindowController) DeletePathInWorkspace(targetPath string) error {
	return w.removePathInWorkspace(targetPath, false)
}

func (w *WindowController) deletePathPermanently(targetPath string) error {
	return w.removePathInWorkspace(targetPath, true)
}

func (w *WindowController) removePathInWorkspace(targetPath string, permanent bool) error {
	if targetPath == "" {
		return nil
	}
	abs, err := filepath.Abs(targetPath)
	if err != nil {
		abs = filepath.Clean(targetPath)
	}
	// 先关闭打开该路径的标签页，防止 Windows 文件句柄占用或残留无效标签
	for pi := len(w.Panes) - 1; pi >= 0; pi-- {
		pane := w.Panes[pi]
		if pane == nil {
			continue
		}
		for ti := len(pane.Tabs) - 1; ti >= 0; ti-- {
			tab := pane.Tabs[ti]
			if tab != nil && tab.Host != nil {
				p := tab.Host.State().Path
				if p != "" && (strings.EqualFold(filepath.Clean(p), abs) || isSubPath(abs, p)) {
					w.CloseTab(pi, ti)
				}
			}
		}
	}
	var rmErr error
	if permanent {
		rmErr = os.RemoveAll(abs)
	} else {
		rmErr = moveToTrash(abs)
	}
	if rmErr != nil {
		w.RefreshWorkspace()
		w.notify(i18n.T("删除失败", "Delete Failed"), rmErr.Error(), "error")
		return rmErr
	}
	w.readingHistory.RemapPaths(func(path string) (string, bool) {
		return "", isSubPath(abs, path)
	})
	w.RefreshWorkspace()
	if permanent {
		w.notify(i18n.T("已永久删除", "Deleted Permanently"), filepath.Base(abs), "info")
	} else {
		w.notify(i18n.T("已移到回收站", "Moved to Trash"), filepath.Base(abs), "info")
	}
	return nil
}

// ==================== Markdown 快捷排版操作（标题 / 列表 / 任务 / 引用 / 分隔线） ====================

// stripMarkdownBlockPrefix 剥离行首任意块级 Markdown 标记（标题 / 任务 / 无序列表 / 有序列表 / 引用），
// 返回缩进前缀与纯正文，确保在不同区块类型间互相转换时不会残留冲突前缀。
func stripMarkdownBlockPrefix(lineRaw string) (indent, body string) {
	trimmedLeft := strings.TrimLeft(lineRaw, " \t")
	indent = lineRaw[:len(lineRaw)-len(trimmedLeft)]
	// 1. 标题（仅支持无缩进或轻缩进的 # ~ ###### + 空格）
	hashes := 0
	for hashes < len(trimmedLeft) && hashes < 6 && trimmedLeft[hashes] == '#' {
		hashes++
	}
	if hashes > 0 && hashes < len(trimmedLeft) && trimmedLeft[hashes] == ' ' {
		return indent, trimmedLeft[hashes+1:]
	}
	// 2. 任务 / 无序 / 有序 / 引用
	switch {
	case reMDTaskLine.MatchString(trimmedLeft):
		return indent, reMDTaskLine.FindStringSubmatch(trimmedLeft)[3]
	case reMDBulletLine.MatchString(trimmedLeft):
		return indent, reMDBulletLine.FindStringSubmatch(trimmedLeft)[3]
	case reMDOrderedLine.MatchString(trimmedLeft):
		return indent, reMDOrderedLine.FindStringSubmatch(trimmedLeft)[4]
	case reMDQuoteLine.MatchString(trimmedLeft):
		return indent, reMDQuoteLine.FindStringSubmatch(trimmedLeft)[3]
	default:
		return indent, trimmedLeft
	}
}

// currentLineBlockType 识别光标所在行的当前 Markdown 区块类型（供区块选择框高亮当前态）。
func currentLineBlockType(tab *EditorTab) string {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return "paragraph"
	}
	b := tab.Editor.Buffer
	pos := tab.Editor.CursorPos()
	if pos.Line < 0 || pos.Line >= b.LineCount() {
		return "paragraph"
	}
	trimmedLeft := strings.TrimLeft(strings.TrimRight(b.Line(pos.Line), "\r"), " \t")
	hashes := 0
	for hashes < len(trimmedLeft) && hashes < 6 && trimmedLeft[hashes] == '#' {
		hashes++
	}
	if hashes > 0 && hashes < len(trimmedLeft) && trimmedLeft[hashes] == ' ' {
		return fmt.Sprintf("h%d", hashes)
	}
	switch {
	case reMDTaskLine.MatchString(trimmedLeft):
		return "todo"
	case reMDBulletLine.MatchString(trimmedLeft):
		return "bullet"
	case reMDOrderedLine.MatchString(trimmedLeft):
		return "ordered"
	case reMDQuoteLine.MatchString(trimmedLeft):
		return "quote"
	default:
		return "paragraph"
	}
}

// ConvertCurrentLineToParagraph 清除当前行首的标题/列表/任务/引用前缀，还原为普通段落。
func (w *WindowController) ConvertCurrentLineToParagraph() {
	if w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	w.escapeReplacedBlockForEdit(w.activeTab(), "")
	b := w.Editor.Buffer
	pos := w.Editor.CursorPos()
	lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
	lineRaw := strings.TrimRight(b.Line(pos.Line), "\r")
	indent, body := stripMarkdownBlockPrefix(lineRaw)
	nextLine := indent + body
	b.Edit(editor.Edit{Start: lineStart, End: lineStart + len(lineRaw), Text: nextLine})
	caret := lineStart + len(nextLine)
	w.Editor.Select(caret, caret)
	w.syncBufferToHost()
}

// SetCurrentLineBlockType 将当前行转换为指定区块类型（或当 insertBelow=true 且当前行非空时在下方新行创建）。
func (w *WindowController) SetCurrentLineBlockType(kind string, insertBelow bool) {
	if w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	w.escapeReplacedBlockForEdit(w.activeTab(), "")
	if insertBelow {
		b := w.Editor.Buffer
		pos := w.Editor.CursorPos()
		lineRaw := strings.TrimRight(b.Line(pos.Line), "\r")
		if strings.TrimSpace(lineRaw) != "" {
			lineEnd := b.Offset(editor.Pos{Line: pos.Line, Col: len(lineRaw)})
			b.Edit(editor.Edit{Start: lineEnd, End: lineEnd, Text: "\n"})
			w.Editor.Select(lineEnd+1, lineEnd+1)
			w.syncBufferToHost()
		}
	}
	switch kind {
	case "paragraph":
		w.ConvertCurrentLineToParagraph()
	case "h1":
		w.SetCurrentLineHeading(1)
	case "h2":
		w.SetCurrentLineHeading(2)
	case "h3":
		w.SetCurrentLineHeading(3)
	case "h4":
		w.SetCurrentLineHeading(4)
	case "h5":
		w.SetCurrentLineHeading(5)
	case "h6":
		w.SetCurrentLineHeading(6)
	case "bullet":
		w.ToggleCurrentLinePrefix("- ")
	case "ordered":
		w.ToggleCurrentLinePrefix("1. ")
	case "todo":
		w.ToggleCurrentLinePrefix("- [ ] ")
	case "quote":
		w.ToggleCurrentLinePrefix("> ")
	}
}

// SetCurrentLineHeading 将当前行切换为 1~6 级标题（level==0 清除标题前缀，重复按同一级别还原为正文）。
func (w *WindowController) SetCurrentLineHeading(level int) {
	if w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	w.escapeReplacedBlockForEdit(w.activeTab(), "")
	b := w.Editor.Buffer
	pos := w.Editor.CursorPos()
	lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
	lineRaw := strings.TrimRight(b.Line(pos.Line), "\r")
	curHashes := 0
	for curHashes < len(lineRaw) && curHashes < 6 && lineRaw[curHashes] == '#' {
		curHashes++
	}
	if !(curHashes > 0 && curHashes < len(lineRaw) && lineRaw[curHashes] == ' ') {
		curHashes = 0
	}
	_, rest := stripMarkdownBlockPrefix(lineRaw)
	newPrefix := ""
	if level >= 1 && level <= 6 && curHashes != level {
		newPrefix = strings.Repeat("#", level) + " "
	}
	b.Edit(editor.Edit{Start: lineStart, End: lineStart + len(lineRaw), Text: newPrefix + rest})
	caret := lineStart + len(newPrefix) + len(rest)
	w.Editor.Select(caret, caret)
	w.syncBufferToHost()
}

// ToggleCurrentLinePrefix 切换当前行的块级前缀（无序列表 "- "、有序列表 "1. "、任务清单 "- [ ] "、引用 "> "）。
func (w *WindowController) ToggleCurrentLinePrefix(prefix string) {
	if w.Editor == nil || w.Editor.Buffer == nil || w.Editor.ReadOnly {
		return
	}
	w.escapeReplacedBlockForEdit(w.activeTab(), "")
	if prefix == "1. " || prefix == "- " {
		w.toggleListPrefix(prefix)
		return
	}
	b := w.Editor.Buffer
	pos := w.Editor.CursorPos()
	lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
	lineRaw := strings.TrimRight(b.Line(pos.Line), "\r")

	trimmedLeft := strings.TrimLeft(lineRaw, " \t")
	indent := lineRaw[:len(lineRaw)-len(trimmedLeft)]

	var nextLine string
	if strings.HasPrefix(trimmedLeft, prefix) {
		nextLine = indent + strings.TrimPrefix(trimmedLeft, prefix)
	} else {
		// 先剥离原有标题/列表/引用前缀，避免叠加出 "- ## " 或 "- 1. " 等冲突前缀
		_, clean := stripMarkdownBlockPrefix(lineRaw)
		nextLine = indent + prefix + clean
	}

	b.Edit(editor.Edit{Start: lineStart, End: lineStart + len(lineRaw), Text: nextLine})
	caret := lineStart + len(nextLine)
	w.Editor.Select(caret, caret)
	w.syncBufferToHost()
}

// InsertHorizontalRule 插入一条 Markdown 分隔线 ---。
func (w *WindowController) InsertHorizontalRule() {
	w.insertBlockSnippet("---", -1)
}

// ==================== 文件内锚点、本地文件与外部 URL 跳转 ====================

// OpenMarkdownLink 统一处理 Markdown 链接跳转：
//  1. `#heading-slug`：按 GitHub/Typora 规则匹配当前文档标题并平滑滚动定位；
//  2. `http://` / `https://` / `mailto:`：调用系统默认浏览器/应用打开；
//  3. 本地相对或绝对路径（支持 `other.md#anchor`）：在 mdMygo 内打开并可选定位到目标标题，非文本文件交由系统默认程序打开。
func (w *WindowController) OpenMarkdownLink(rawTarget string) {
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return
	}
	// 去除 Markdown 尖括号包裹 `<https://...>` 与可选引号标题 `"title"`
	if strings.HasPrefix(target, "<") && strings.HasSuffix(target, ">") {
		target = strings.TrimSpace(target[1 : len(target)-1])
	} else if idx := strings.IndexAny(target, " \t"); idx > 0 {
		// 仅在不是本地含空格文件路径时裁剪链接标题
		tail := strings.TrimSpace(target[idx:])
		if strings.HasPrefix(tail, `"`) || strings.HasPrefix(tail, `'`) {
			target = strings.TrimSpace(target[:idx])
		}
	}

	// 0. 双向链接 [[WikiLink]] 跳转（内部协议前缀 wikilink:）
	if strings.HasPrefix(target, "wikilink:") {
		wikiTarget := strings.TrimSpace(strings.TrimPrefix(target, "wikilink:"))
		if wikiTarget == "" {
			return
		}
		notePart := wikiTarget
		anchorPart := ""
		if hash := strings.IndexByte(wikiTarget, '#'); hash >= 0 {
			notePart = strings.TrimSpace(wikiTarget[:hash])
			anchorPart = strings.TrimSpace(wikiTarget[hash:])
		}
		if notePart == "" && anchorPart != "" {
			if !w.jumpToAnchorInActiveDoc(anchorPart) {
				w.notify(i18n.T("未找到目标标题", "Heading Not Found"), strings.TrimPrefix(anchorPart, "#"), "warning")
			}
			return
		}
		resolved := w.resolveWikiLinkPath(notePart)
		if resolved == "" {
			w.notify(i18n.T("未找到双向链接笔记", "WikiLink Note Not Found"), notePart, "warning")
			return
		}
		if workspace.IsPDFFile(resolved) {
			if pgIdx, ok := parsePDFPageAnchor(anchorPart); ok && w.jumpToPDFPageInPane(resolved, pgIdx) {
				return
			}
			if err := w.OpenFileInPlace(resolved); err != nil {
				w.notify(i18n.T("打开双向链接失败", "Failed to Open WikiLink"), err.Error(), "error")
				return
			}
			if pgIdx, ok := parsePDFPageAnchor(anchorPart); ok {
				if t := w.activeTab(); t != nil && t.IsPDF && t.PDF != nil {
					t.PDF.JumpToPage(pgIdx)
				}
			}
			return
		}
		if err := w.OpenFileInPlace(resolved); err != nil {
			w.notify(i18n.T("打开双向链接失败", "Failed to Open WikiLink"), err.Error(), "error")
			return
		}
		if anchorPart != "" {
			w.jumpToAnchorInActiveDoc(anchorPart)
		}
		return
	}

	// 1. 当前文档内部锚点跳转（如 #三-模块二鉴权依赖注入与安全体系-auth--security）
	if strings.HasPrefix(target, "#") {
		if w.jumpToAnchorInActiveDoc(target) {
			return
		}
		w.notify(i18n.T("未找到目标标题", "Heading Not Found"), strings.TrimPrefix(target, "#"), "warning")
		return
	}

	// 2. 外部网址 / 邮件协议：系统默认浏览器打开
	low := strings.ToLower(target)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "mailto:") {
		go func() {
			if err := integration.OpenWithDefaultApp(target); err != nil {
				w.runOnUI(func() {
					w.notify(i18n.T("打开外部链接失败", "Failed to Open External Link"), err.Error(), "error")
				})
			}
		}()
		return
	}

	// 3. 本地文件跳转（支持 file:// 前缀与 path/to/doc.md#anchor 组合）
	if strings.HasPrefix(low, "file://") {
		if u, err := url.Parse(target); err == nil && u.Path != "" {
			p := u.Path
			if runtime.GOOS == "windows" && len(p) > 2 && p[0] == '/' && p[2] == ':' {
				p = p[1:]
			}
			target = filepath.FromSlash(p)
			if u.Fragment != "" {
				target += "#" + u.Fragment
			}
		}
	}

	filePart := target
	anchorPart := ""
	if hash := strings.IndexByte(target, '#'); hash >= 0 {
		filePart = strings.TrimSpace(target[:hash])
		anchorPart = strings.TrimSpace(target[hash:])
	}
	if decoded, err := url.PathUnescape(filePart); err == nil && decoded != "" {
		filePart = decoded
	}

	resolved := w.resolveLocalLinkPath(filePart)
	if resolved == "" {
		w.notify(i18n.T("未找到目标文件", "Target File Not Found"), filePart, "warning")
		return
	}

	ext := strings.ToLower(filepath.Ext(resolved))
	if ext == ".pdf" {
		if pgIdx, ok := parsePDFPageAnchor(anchorPart); ok && w.jumpToPDFPageInPane(resolved, pgIdx) {
			return
		}
		if err := w.OpenFileInPlace(resolved); err != nil {
			w.notify(i18n.T("打开 PDF 链接失败", "Failed to Open PDF Link"), err.Error(), "error")
			return
		}
		if pgIdx, ok := parsePDFPageAnchor(anchorPart); ok {
			if t := w.activeTab(); t != nil && t.IsPDF && t.PDF != nil {
				t.PDF.JumpToPage(pgIdx)
			}
		}
		return
	}
	isTextDoc := ext == ".md" || ext == ".markdown" || ext == ".mdown" || ext == ".mkd" || ext == ".txt" || ext == ".json" || ext == ""
	if isTextDoc {
		if err := w.OpenFileInPlace(resolved); err != nil {
			w.notify(i18n.T("打开本地链接失败", "Failed to Open Local Link"), err.Error(), "error")
			return
		}
		if anchorPart != "" {
			w.jumpToAnchorInActiveDoc(anchorPart)
		}
		return
	}

	go func() {
		if err := integration.OpenWithDefaultApp(resolved); err != nil {
			w.runOnUI(func() {
				w.notify(i18n.T("打开本地文件失败", "Failed to Open Local File"), err.Error(), "error")
			})
		}
	}()
}

func (w *WindowController) jumpToAnchorInActiveDoc(anchor string) bool {
	if w.Editor == nil || w.Editor.Buffer == nil {
		return false
	}
	headings := bodyHeadings(w.Editor.Buffer, outline.Extract(w.Editor.Buffer.String()))
	h, ok := outline.MatchAnchor(headings, anchor)
	if !ok {
		return false
	}
	w.JumpToLine(h.Line)
	w.runOnUI(func() {})
	return true
}

func (w *WindowController) resolveLocalLinkPath(relOrAbs string) string {
	if relOrAbs == "" {
		return ""
	}
	cleaned := filepath.FromSlash(relOrAbs)
	tryPath := func(candidate string) string {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
		if filepath.Ext(candidate) == "" {
			if info, err := os.Stat(candidate + ".md"); err == nil && !info.IsDir() {
				return candidate + ".md"
			}
		}
		return ""
	}

	if filepath.IsAbs(cleaned) {
		return tryPath(cleaned)
	}
	if w.Host != nil && w.Host.State().Path != "" {
		if p := tryPath(filepath.Join(filepath.Dir(w.Host.State().Path), cleaned)); p != "" {
			return p
		}
	}
	if w.Sidebar != nil {
		if root := w.Sidebar.RootPath(); root != "" {
			if p := tryPath(filepath.Join(root, cleaned)); p != "" {
				return p
			}
		}
	}
	return tryPath(cleaned)
}

// resolveWikiLinkPath 在当前文档目录与整个工作区中按文件名（不含扩展名）或相对路径解析 [[WikiLink]] 目标。
func (w *WindowController) resolveWikiLinkPath(noteTarget string) string {
	noteTarget = strings.TrimSpace(noteTarget)
	if noteTarget == "" {
		return ""
	}
	if p := w.resolveLocalLinkPath(noteTarget); p != "" {
		return p
	}
	root := w.workspaceRootDir()
	if root == "" {
		return ""
	}
	wantSlash := strings.ToLower(filepath.ToSlash(noteTarget))
	wantNoExt := strings.TrimSuffix(wantSlash, strings.ToLower(filepath.Ext(wantSlash)))
	docs := collectWorkspaceDocs(root, 2000)
	var fallback string
	for _, full := range docs {
		base := filepath.Base(full)
		baseLow := strings.ToLower(base)
		stemLow := strings.TrimSuffix(baseLow, strings.ToLower(filepath.Ext(baseLow)))
		rel, err := filepath.Rel(root, full)
		relSlash := baseLow
		if err == nil {
			relSlash = strings.ToLower(filepath.ToSlash(rel))
		}
		relNoExt := strings.TrimSuffix(relSlash, strings.ToLower(filepath.Ext(relSlash)))
		if relSlash == wantSlash || relNoExt == wantNoExt {
			return full
		}
		if (baseLow == wantSlash || stemLow == wantNoExt) && fallback == "" {
			fallback = full
		}
	}
	return fallback
}
