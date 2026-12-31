package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Liubruh/mdMygo/internal/annotbar"
	"github.com/Liubruh/mdMygo/internal/colorpicker"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/palette"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type textColorPicker struct {
	open      bool
	caretMode bool
	tabID     uint64
	version   uint64
	selection editor.Selection
	current   string
	state     colorpicker.State
}

type textColorPreset struct {
	id       string
	hex      string
	zhLabel  string
	enLabel  string
	keywords string
}

func textColorPresets() []textColorPreset {
	return []textColorPreset{
		{id: "color-red", hex: "#EF4444", zhLabel: "红色", enLabel: "Red", keywords: "red color text 红 红色 颜色"},
		{id: "color-orange", hex: "#F97316", zhLabel: "橙色", enLabel: "Orange", keywords: "orange color text 橙 橙色 颜色"},
		{id: "color-gold", hex: "#CA8A04", zhLabel: "金色", enLabel: "Gold", keywords: "yellow gold color text 黄 金 黄色 金色 颜色"},
		{id: "color-green", hex: "#16A34A", zhLabel: "绿色", enLabel: "Green", keywords: "green color text 绿 绿色 颜色"},
		{id: "color-teal", hex: "#0D9488", zhLabel: "青色", enLabel: "Teal", keywords: "teal cyan color text 青 青色 颜色"},
		{id: "color-blue", hex: "#3B82F6", zhLabel: "蓝色", enLabel: "Blue", keywords: "blue color text 蓝 蓝色 颜色"},
		{id: "color-purple", hex: "#8B5CF6", zhLabel: "紫色", enLabel: "Violet", keywords: "purple violet color text 紫 紫色 颜色"},
		{id: "color-pink", hex: "#EC4899", zhLabel: "粉色", enLabel: "Pink", keywords: "pink color text 粉 粉色 颜色"},
	}
}

func textColorSwatches() []colorpicker.Swatch {
	presets := textColorPresets()
	out := make([]colorpicker.Swatch, 0, len(presets))
	for _, p := range presets {
		out = append(out, colorpicker.Swatch{
			Value: p.hex,
			Color: ui.Hex(p.hex),
			Label: i18n.T(p.zhLabel, p.enLabel),
		})
	}
	return out
}

func canChangeTextColor(tab *EditorTab) bool {
	if tab == nil || tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil || tab.Editor.ReadOnly ||
		(tab.LiveUI != nil && tab.LiveUI.HasActiveSubEditor()) {
		return false
	}
	if lang := tab.Editor.Buffer.Language(); lang != nil && lang.Name == "Markdown" {
		return true
	}
	if tab.Host == nil {
		return false
	}
	// New documents and .mdown files may have no language assigned.
	path := tab.Host.State().Path
	return path == "" || strings.EqualFold(filepath.Ext(path), ".mdown")
}

func (w *WindowController) clearTypingStyle(tab *EditorTab) {
	if tab == nil {
		return
	}
	tab.typingStyle = livepreview.InlineStyle{}
	tab.typingStyleArmed = false
	tab.typingStyleBufLen = 0
	tab.typingStyleLinePrefix = ""
	tab.typingStyleComposeStart = -1
	tab.typingStyleComposeEnd = 0
}

func (w *WindowController) markTypingStyleSynced(tab *EditorTab, composeStart, composeEnd int) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	b := tab.Editor.Buffer
	caret := tab.Editor.Selection().End()
	pos := b.Pos(caret)
	linePrefix := b.Line(pos.Line)
	if pos.Col <= len(linePrefix) {
		linePrefix = linePrefix[:pos.Col]
	}
	if composeStart >= 0 {
		cPos := b.Pos(composeStart)
		cl := b.Line(cPos.Line)
		if cPos.Col <= len(cl) {
			linePrefix = cl[:cPos.Col]
		}
	}
	tab.typingStyleOff = caret
	tab.typingStyleVer = b.Version()
	tab.typingStyleBufLen = b.Len()
	tab.typingStyleLinePrefix = linePrefix
	tab.typingStyleComposeStart = composeStart
	tab.typingStyleComposeEnd = composeEnd
}

func linePrefixMatches(b *editor.Buffer, off int, want string) bool {
	if off < 0 || off > b.Len() {
		return false
	}
	pos := b.Pos(off)
	line := b.Line(pos.Line)
	if pos.Col > len(line) {
		return false
	}
	return line[:pos.Col] == want
}

func (w *WindowController) syncArmedTypingStyleOnBufferChange(tab *EditorTab) {
	if tab == nil || !tab.typingStyleArmed || !w.currentConfig().EnableLivePreview || !canChangeTextColor(tab) {
		return
	}
	b := tab.Editor.Buffer
	if b.Version() == tab.typingStyleVer {
		return
	}
	if w.activeTab() != tab {
		w.clearTypingStyle(tab)
		return
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 {
		w.clearTypingStyle(tab)
		return
	}
	sel := sels[0]
	newLen := b.Len()

	// Preserve armed style while IME selects clauses or places caret strictly before the end of preedit text.
	if tab.typingStyleComposeStart >= 0 {
		prevCompLen := tab.typingStyleComposeEnd - tab.typingStyleComposeStart
		baseLen := tab.typingStyleBufLen - prevCompLen
		if newLen >= baseLen && sel.Start() >= tab.typingStyleComposeStart {
			compEnd := tab.typingStyleComposeStart + (newLen - baseLen)
			if sel.End() <= compEnd && (sel.Start() != sel.End() || (sel.End() < compEnd && livepreview.InlineStyleAt(b, sel.End()) != tab.typingStyle)) {
				return
			}
		}
	}
	if newLen > tab.typingStyleBufLen && linePrefixMatches(b, tab.typingStyleOff, tab.typingStyleLinePrefix) {
		delta := newLen - tab.typingStyleBufLen
		if sel.Start() >= tab.typingStyleOff && sel.End() <= tab.typingStyleOff+delta &&
			(sel.Start() != sel.End() || sel.End() < tab.typingStyleOff+delta) {
			return
		}
	}
	if sel.Start() != sel.End() {
		w.clearTypingStyle(tab)
		return
	}
	caret := sel.Head

	// Case 2: IME composition update or final commit replacing previous wrapped composition.
	if tab.typingStyleComposeStart >= 0 && caret >= tab.typingStyleComposeStart &&
		linePrefixMatches(b, tab.typingStyleComposeStart, tab.typingStyleLinePrefix) {
		prevCompLen := tab.typingStyleComposeEnd - tab.typingStyleComposeStart
		baseLen := tab.typingStyleBufLen - prevCompLen
		if newLen-baseLen == caret-tab.typingStyleComposeStart {
			if caret == tab.typingStyleComposeStart {
				w.markTypingStyleSynced(tab, -1, 0)
				return
			}
			ins := b.Slice(tab.typingStyleComposeStart, caret)
			if !strings.ContainsAny(ins, "\n/\\") {
				ws, we, ok := livepreview.ApplyStyleToRange(tab.Editor, tab.typingStyleComposeStart, caret, tab.typingStyle)
				if ok {
					w.syncTabBufferToHost(tab)
					w.markTypingStyleSynced(tab, ws, we)
					return
				}
			}
		}
	}

	// Case 1: New IME composition or commit directly at the armed caret offset.
	if caret > tab.typingStyleOff && newLen-tab.typingStyleBufLen == caret-tab.typingStyleOff &&
		linePrefixMatches(b, tab.typingStyleOff, tab.typingStyleLinePrefix) {
		ins := b.Slice(tab.typingStyleOff, caret)
		if !strings.ContainsAny(ins, "\n/\\") {
			if livepreview.InlineStyleAt(b, tab.typingStyleOff) == tab.typingStyle {
				w.markTypingStyleSynced(tab, -1, 0)
				return
			}
			ws, we, ok := livepreview.ApplyStyleToRange(tab.Editor, tab.typingStyleOff, caret, tab.typingStyle)
			if ok {
				w.syncTabBufferToHost(tab)
				w.markTypingStyleSynced(tab, ws, we)
				return
			}
		}
	}

	// If the buffer changed while typing inside a matching wrapper (e.g. a second
	// IME composition or update inside <span ...>...</span>), keep state fresh.
	if !tab.typingStyle.IsZero() && livepreview.InlineStyleAt(b, caret) == tab.typingStyle &&
		b.Pos(caret).Line == b.Pos(min(tab.typingStyleOff, b.Len())).Line {
		w.markTypingStyleSynced(tab, -1, 0)
		return
	}

	w.clearTypingStyle(tab)
}

func (w *WindowController) effectiveTypingStyle(tab *EditorTab) (livepreview.InlineStyle, bool) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return livepreview.InlineStyle{}, false
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].Start() != sels[0].End() {
		return livepreview.InlineStyle{}, false
	}
	caret := sels[0].Head
	ver := tab.Editor.Buffer.Version()
	if tab.typingStyleArmed && tab.typingStyleVer == ver && tab.typingStyleOff == caret {
		return tab.typingStyle, true
	}
	if tab.typingStyleArmed {
		w.clearTypingStyle(tab)
	}
	return livepreview.InlineStyleAt(tab.Editor.Buffer, caret), false
}

func (w *WindowController) armTypingStyle(tab *EditorTab, mutate func(*livepreview.InlineStyle)) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 {
		return
	}
	base, _ := w.effectiveTypingStyle(tab)
	next := base
	mutate(&next)
	if next.Color != "" {
		if norm, ok := livepreview.NormalizeTextColor(next.Color); ok {
			next.Color = norm
		} else {
			next.Color = ""
		}
	}
	// Reposition at closing edges so dropped wrappers are exited while matching
	// outer wrappers stay open for merging (and full matches step inward for IME).
	if sels[0].Start() == sels[0].End() {
		moved := livepreview.StepOutForStyle(tab.Editor, next)
		if next.IsZero() && moved {
			w.clearTypingStyle(tab)
			return
		}
	}
	if next.IsZero() && base.IsZero() {
		w.clearTypingStyle(tab)
		return
	}
	tab.typingStyle = next
	tab.typingStyleArmed = true
	w.markTypingStyleSynced(tab, -1, 0)
}

func (w *WindowController) applyTypingTextColor(tab *EditorTab, hex string) {
	if tab == nil || !canChangeTextColor(tab) {
		return
	}
	if hex != "" {
		norm, ok := livepreview.NormalizeTextColor(hex)
		if !ok {
			return
		}
		hex = norm
		w.lastTextColor = hex
	}
	sel := tab.Editor.Selection()
	if sel.End() > sel.Start() {
		if livepreview.SetSelectionTextColor(tab.Editor, hex) {
			w.syncTabBufferToHost(tab)
		}
		if !w.currentConfig().EnableLivePreview {
			w.clearTypingStyle(tab)
			tab.needFocus = true
			return
		}
		endOff := tab.Editor.Selection().End()
		base := livepreview.InlineStyleAt(tab.Editor.Buffer, endOff)
		base.Color = hex
		tab.typingStyle = base
		tab.typingStyleArmed = hex != ""
		w.markTypingStyleSynced(tab, -1, 0)
		tab.needFocus = true
		return
	}
	if !w.currentConfig().EnableLivePreview {
		w.clearTypingStyle(tab)
		if hex != "" {
			open := `<span style="color:` + hex + `">`
			close := "</span>"
			pos := sel.Start()
			tab.Editor.Buffer.Edit(editor.Edit{Start: pos, End: pos, Text: open + close})
			caret := pos + len(open)
			tab.Editor.Select(caret, caret)
			w.syncTabBufferToHost(tab)
		}
		tab.needFocus = true
		return
	}
	w.armTypingStyle(tab, func(s *livepreview.InlineStyle) {
		s.Color = hex
	})
	tab.needFocus = true
}

func (w *WindowController) toggleInlineFormat(tab *EditorTab, mark string) {
	if !canChangeTextColor(tab) {
		return
	}
	w.escapeReplacedBlockForEdit(tab, "")
	sels := tab.Editor.Selections()
	if len(sels) != 1 {
		return
	}
	sel := sels[0]
	if sel.End() > sel.Start() {
		if livepreview.ToggleSelectionInlineMark(tab.Editor, mark) {
			w.syncTabBufferToHost(tab)
		}
		return
	}
	if !w.currentConfig().EnableLivePreview {
		placeholder := map[string]string{
			"**": i18n.T("加粗文本", "bold text"),
			"*":  i18n.T("斜体文本", "italic text"),
			"~~": i18n.T("删除线文本", "strikethrough"),
			"`":  "code",
		}[mark]
		start := sel.Start()
		tab.Editor.Buffer.Edit(editor.Edit{Start: start, End: start, Text: mark + placeholder + mark})
		tab.Editor.Select(start+len(mark), start+len(mark)+len(placeholder))
		w.syncTabBufferToHost(tab)
		return
	}
	w.armTypingStyle(tab, func(s *livepreview.InlineStyle) {
		switch mark {
		case "**":
			s.Bold = !s.Bold
		case "*":
			s.Italic = !s.Italic
		case "~~":
			s.Strike = !s.Strike
		case "`":
			s.Code = !s.Code
		}
	})
}

func (w *WindowController) lastUsedTextColor() string {
	if norm, ok := livepreview.NormalizeTextColor(w.lastTextColor); ok {
		return norm
	}
	return "#EF4444"
}

func (w *WindowController) openCaretTextColorPicker(tab *EditorTab) {
	if tab == nil || !canChangeTextColor(tab) {
		return
	}
	sel := tab.Editor.Selection()
	ver := tab.Editor.Buffer.Version()
	cur := ""
	initCol := ui.Hex(w.lastUsedTextColor())
	if sel.End() == sel.Start() {
		st, _ := w.effectiveTypingStyle(tab)
		if st.Color != "" {
			cur = st.Color
			if parsed, ok := colorpicker.ParseHex(st.Color); ok {
				initCol = parsed
			}
		}
	} else if col, ok := livepreview.TextColorAt(tab.Editor.Buffer, sel.Start()); ok {
		cur = fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)
		initCol = col
	}
	w.textColorPicker = textColorPicker{
		open:      true,
		caretMode: true,
		tabID:     tab.ID,
		version:   ver,
		selection: sel,
		current:   cur,
	}
	w.textColorPicker.state.OpenForApply(initCol)
}

func (w *WindowController) renderCaretTextColorPickerForTab(c *ui.Context, cfg config.Config, tab *EditorTab, viewW, viewH float32) {
	picker := &w.textColorPicker
	if !picker.open || !picker.caretMode {
		return
	}
	if tab == nil || picker.tabID != tab.ID || !canChangeTextColor(tab) {
		picker.open = false
		picker.caretMode = false
		picker.state.Reset()
		return
	}
	if w.Palette.Open || w.Settings.Open || w.Finding || w.WorkspaceSearchOpen || w.QuickFinderOpen || w.BlockPickerOpen || (w.AI.open && w.AI.target.tab == tab) {
		picker.open = false
		picker.caretMode = false
		picker.state.Reset()
		return
	}
	if tab.Editor.Buffer.Version() != picker.version {
		picker.open = false
		picker.caretMode = false
		picker.state.Reset()
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		picker.open = false
		picker.caretMode = false
		picker.state.Reset()
		tab.needFocus = true
		c.AnimationFrame()
		return
	}
	const popW = float32(264)
	const popH = float32(340)
	cr, hasCaret := tab.Editor.Rect(tab.Editor.Cursor())
	px, py := palette.AnchorCaretMenu(cr, hasCaret, popW, popH, viewW, viewH)

	var pendingHex *string
	panel := ui.Column(c.Key("caret-text-color-popover")).Absolute().Left(px).Top(py).KeepFocus()
	picker.state.Open = picker.open
	picker.render(c, panel, cfg.GlassEffect, func(hex string) {
		v := hex
		pendingHex = &v
	})
	if panel.PressedOutside() {
		picker.open = false
		picker.caretMode = false
		picker.state.Reset()
		c.AnimationFrame()
		return
	}
	if pendingHex != nil {
		hex := *pendingHex
		picker.open = false
		picker.caretMode = false
		picker.state.Reset()
		w.applyTypingTextColor(tab, hex)
		c.AnimationFrame()
	}
}

func (w *WindowController) textColorAction(c *ui.Context, tab *EditorTab, sel editor.Selection) annotbar.Action {
	picker := &w.textColorPicker
	version := tab.Editor.Buffer.Version()
	if !picker.caretMode && (picker.tabID != tab.ID || picker.version != version || picker.selection != sel) {
		picker.open = false
	}
	return annotbar.Action{
		Key: "sel-text-color", Icon: icons.TextColor, Label: i18n.T("字体颜色", "Text Color"),
		OnClick: func() {
			nextOpen := !picker.open || picker.caretMode
			*picker = textColorPicker{open: nextOpen, tabID: tab.ID, version: version, selection: sel}
			if col, ok := livepreview.TextColorAt(tab.Editor.Buffer, sel.Start()); ok {
				picker.current = fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)
				if nextOpen {
					picker.state.OpenForApply(col)
				}
			} else if nextOpen {
				picker.state.OpenForApply(c.Theme().Text)
			}
		},
		Popover: func(anchor ui.Element) {
			if !picker.open || picker.caretMode {
				if !picker.caretMode {
					picker.state.Reset()
				}
				return
			}
			glass := w.currentConfig().GlassEffect
			ui.PopoverBase(c, anchor, &picker.open, func(panel ui.Element) {
				picker.state.Open = picker.open
				picker.render(c, panel, glass, func(hex string) {
					picker.open = false
					picker.state.Reset()
					w.applyTypingTextColor(tab, hex)
					c.AnimationFrame()
				})
			})
		},
	}
}

func (picker *textColorPicker) render(c *ui.Context, panel ui.Element, glass bool, apply func(string)) {
	curCol := c.Theme().Text
	if col, ok := colorpicker.ParseHex(picker.current); ok {
		curCol = col
	}
	colorpicker.RenderContent(c, panel, &picker.state, colorpicker.Options{
		Key:           "text-color",
		Title:         i18n.T("字体颜色", "Text Color"),
		CurrentValue:  picker.current,
		CurrentColor:  curCol,
		Swatches:      textColorSwatches(),
		ShowApply:     true,
		CloseOnSwatch: true,
		ResetLabel:    i18n.T("恢复默认色", "Reset Color"),
		OnReset:       func() { apply("") },
		GlassEffect:   glass,
		DarkSurface:   c.Theme().Dark,
		OnCommit: func(val string, _ ui.Color, hex string) {
			if val != "" {
				apply(val)
			} else {
				apply(hex)
			}
		},
	})
}
