package app

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Liubruh/mdMygo/internal/annotbar"
	"github.com/Liubruh/mdMygo/internal/colorpicker"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type textColorPicker struct {
	open      bool
	tabID     uint64
	targetEd  *editor.State
	version   uint64
	selection editor.Selection
	current   string
	state     colorpicker.State
}

var reTrailingColorOpenTag = regexp.MustCompile(`(?i)<span\s+style\s*=\s*["']\s*color\s*:\s*#[0-9a-fA-F]{3,6}\s*;?\s*["']\s*>$`)

func isMarkdownTab(tab *EditorTab) bool {
	if tab == nil || tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil {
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

func canChangeTextColor(tab *EditorTab) bool {
	if !isMarkdownTab(tab) || tab.Editor.ReadOnly ||
		(tab.LiveUI != nil && tab.LiveUI.HasActiveSubEditor()) {
		return false
	}
	return true
}

func canFormatTableCell(tab *EditorTab) (*editor.State, bool) {
	if !isMarkdownTab(tab) || !tab.lastDecEnabled || tab.Editor.ReadOnly || tab.LiveUI == nil ||
		tab.LiveUI.TableLine < 0 || tab.LiveUI.CellEditor == nil ||
		tab.LiveUI.CellEditor.Buffer == nil || tab.LiveUI.CellEditor.ReadOnly {
		return nil, false
	}
	return tab.LiveUI.CellEditor, true
}

func (w *WindowController) syncActiveTableCellToHost(tab *EditorTab) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil || tab.LiveUI == nil {
		return
	}
	if livepreview.SyncTableCell(tab.Editor.Buffer, tab.LiveUI) {
		w.syncTabBufferToHost(tab)
	}
	tab.LiveUI.CellNeedFocus = true
}

func hasExactRunBounds(s string, pos, wantLen int, ch byte) bool {
	if pos < 0 || pos+wantLen > len(s) {
		return false
	}
	for i := 0; i < wantLen; i++ {
		if s[pos+i] != ch {
			return false
		}
	}
	if pos > 0 && s[pos-1] == ch {
		return false
	}
	if pos+wantLen < len(s) && s[pos+wantLen] == ch {
		return false
	}
	return true
}

func codeBacktickDelim(inner string) string {
	maxRun := 0
	for i := 0; i < len(inner); {
		if inner[i] != '`' {
			i++
			continue
		}
		j := i + 1
		for j < len(inner) && inner[j] == '`' {
			j++
		}
		if j-i > maxRun {
			maxRun = j - i
		}
		i = j
	}
	return strings.Repeat("`", maxRun+1)
}

func runLenLeft(s string, end int, ch byte) int {
	n := 0
	for end-n-1 >= 0 && s[end-n-1] == ch {
		n++
	}
	return n
}

func runLenRight(s string, start int, ch byte) int {
	n := 0
	for start+n < len(s) && s[start+n] == ch {
		n++
	}
	return n
}

func toggleWrapInEditor(ed *editor.State, prefix, suffix, placeholder string) bool {
	if ed == nil || ed.Buffer == nil || ed.ReadOnly {
		return false
	}
	sels := ed.Selections()
	if len(sels) != 1 {
		return false
	}
	b := ed.Buffer
	start, end := sels[0].Start(), sels[0].End()
	if start == end {
		replacement := prefix + placeholder + suffix
		b.Edit(editor.Edit{Start: start, End: end, Text: replacement})
		ed.Select(start+len(prefix), start+len(prefix)+len(placeholder))
		return true
	}

	wrapStart, wrapEnd := start, end
	keepInnerOffset := 0
	isEmphasis := prefix == suffix && (prefix == "**" || prefix == "*" || prefix == "~~")
	if isEmphasis {
		lineStart := b.Offset(editor.Pos{Line: b.Pos(start).Line, Col: 0})
		lineEnd := b.Offset(editor.Pos{Line: b.Pos(end).Line, Col: len(strings.TrimRight(b.Line(b.Pos(end).Line), "\r"))})
		if b.Pos(start).Line == b.Pos(end).Line {
			before := b.Slice(lineStart, start)
			after := b.Slice(end, lineEnd)
			if m := reTrailingColorOpenTag.FindStringIndex(before); m != nil && strings.HasPrefix(strings.ToLower(after), "</span>") {
				wrapStart = start - (len(before) - m[0])
				wrapEnd = end + len("</span>")
				keepInnerOffset = len(before) - m[0]
			}
		}
	}

	if prefix == suffix && len(prefix) > 0 {
		ch := prefix[0]
		allSame := strings.Count(prefix, string(ch)) == len(prefix)
		full := b.String()
		// Case 1a: variable-length inline code backtick runs with CommonMark boundary padding.
		if prefix == "`" {
			needsPad := func(s string) bool {
				return strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") ||
					(strings.TrimSpace(s) != "" && strings.HasPrefix(s, " ") && strings.HasSuffix(s, " "))
			}
			padL, padR := 0, 0
			if wrapStart > 0 && full[wrapStart-1] == ' ' && wrapEnd < len(full) && full[wrapEnd] == ' ' &&
				needsPad(full[wrapStart:wrapEnd]) {
				padL, padR = 1, 1
			}
			lRun := runLenLeft(full, wrapStart-padL, '`')
			rRun := runLenRight(full, wrapEnd+padR, '`')
			if lRun > 0 && lRun == rRun {
				b.Edit(
					editor.Edit{Start: wrapStart - padL - lRun, End: wrapStart, Text: ""},
					editor.Edit{Start: wrapEnd, End: wrapEnd + padR + rRun, Text: ""},
				)
				ed.Select(start-padL-lRun, end-padL-lRun)
				return true
			}
			selText := full[start:end]
			inL := runLenRight(selText, 0, '`')
			inR := runLenLeft(selText, len(selText), '`')
			if inL > 0 && inL == inR && len(selText) > 2*inL && runLenLeft(full, start, '`') == 0 && runLenRight(full, end, '`') == 0 {
				inner := selText[inL : len(selText)-inR]
				if len(inner) >= 2 && inner[0] == ' ' && inner[len(inner)-1] == ' ' && needsPad(inner[1:len(inner)-1]) {
					inner = inner[1 : len(inner)-1]
				}
				b.Edit(editor.Edit{Start: start, End: end, Text: inner})
				ed.Select(start, start+len(inner))
				return true
			}
			delim := codeBacktickDelim(selText)
			pad := ""
			if needsPad(selText) {
				pad = " "
			}
			b.Edit(editor.Edit{Start: start, End: end, Text: delim + pad + selText + pad + delim})
			ed.Select(start+len(delim)+len(pad), start+len(delim)+len(pad)+len(selText))
			return true
		}
		// Case 1b: exact surrounding delimiters (also peeling * or ** from combined ***...***).
		if wrapStart >= len(prefix) && wrapEnd+len(suffix) <= len(full) {
			leftOK := full[wrapStart-len(prefix):wrapStart] == prefix
			rightOK := full[wrapEnd:wrapEnd+len(suffix)] == suffix
			lRun := runLenLeft(full, wrapStart, ch)
			rRun := runLenRight(full, wrapEnd, ch)
			combinedStar := ch == '*' && (len(prefix) == 1 || len(prefix) == 2) && lRun == 3 && rRun == 3
			if leftOK && rightOK && (!allSame || combinedStar || (hasExactRunBounds(full, wrapStart-len(prefix), len(prefix), ch) && hasExactRunBounds(full, wrapEnd, len(suffix), ch))) {
				b.Edit(
					editor.Edit{Start: wrapStart - len(prefix), End: wrapStart, Text: ""},
					editor.Edit{Start: wrapEnd, End: wrapEnd + len(suffix), Text: ""},
				)
				ed.Select(start-len(prefix), end-len(prefix))
				return true
			}
		}
		// Case 2: selection itself includes exact outer delimiters (or combined ***...***).
		selText := full[start:end]
		if len(selText) > 2*len(prefix) && strings.HasPrefix(selText, prefix) && strings.HasSuffix(selText, suffix) {
			inner := selText[len(prefix) : len(selText)-len(suffix)]
			inL := runLenRight(selText, 0, ch)
			inR := runLenLeft(selText, len(selText), ch)
			combinedSel := ch == '*' && (len(prefix) == 1 || len(prefix) == 2) && inL == 3 && inR == 3 &&
				runLenLeft(full, start, '*') == 0 && runLenRight(full, end, '*') == 0
			innerOK := !allSame || combinedSel || (selText[len(prefix)] != ch && selText[len(selText)-len(suffix)-1] != ch &&
				!strings.Contains(inner, prefix) &&
				hasExactRunBounds(full, start, len(prefix), ch) && hasExactRunBounds(full, end-len(suffix), len(suffix), ch))
			if innerOK {
				b.Edit(editor.Edit{Start: start, End: end, Text: inner})
				ed.Select(start, start+len(inner))
				return true
			}
		}
	}

	inner := b.Slice(wrapStart, wrapEnd)
	replacement := prefix + inner + suffix
	b.Edit(editor.Edit{Start: wrapStart, End: wrapEnd, Text: replacement})
	selStart := wrapStart + len(prefix) + keepInnerOffset
	ed.Select(selStart, selStart+(end-start))
	return true
}

func (w *WindowController) textColorAction(c *ui.Context, tab *EditorTab, sel editor.Selection) annotbar.Action {
	return w.textColorActionForEditor(c, tab, tab.Editor, sel, func() {
		w.syncTabBufferToHost(tab)
		tab.needFocus = true
	})
}

func (w *WindowController) textColorActionForEditor(c *ui.Context, tab *EditorTab, ed *editor.State, sel editor.Selection, onApplied func()) annotbar.Action {
	picker := &w.textColorPicker
	version := ed.Buffer.Version()
	if picker.tabID != tab.ID || picker.targetEd != ed || picker.version != version || picker.selection != sel {
		picker.open = false
	}
	return annotbar.Action{
		Key: "sel-text-color", Icon: icons.TextColor, Label: i18n.T("字体颜色", "Text Color"),
		OnClick: func() {
			nextOpen := !picker.open || picker.targetEd != ed
			*picker = textColorPicker{open: nextOpen, tabID: tab.ID, targetEd: ed, version: version, selection: sel}
			if col, ok := livepreview.TextColorAt(ed.Buffer, sel.Start()); ok {
				picker.current = fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)
				if nextOpen {
					picker.state.OpenForApply(col)
				}
			} else if nextOpen {
				picker.state.OpenForApply(c.Theme().Text)
			}
		},
		Popover: func(anchor ui.Element) {
			if !picker.open || picker.targetEd != ed {
				if picker.targetEd == ed {
					picker.state.Reset()
				}
				return
			}
			glass := w.currentConfig().GlassEffect
			ui.PopoverBase(c, anchor, &picker.open, func(panel ui.Element) {
				picker.state.Open = picker.open
				picker.render(c, panel, glass, func(hex string) {
					if !picker.open || picker.tabID != tab.ID || picker.targetEd != ed {
						return
					}
					picker.open = false
					picker.state.Reset()
					if livepreview.SetSelectionTextColor(ed, hex) && onApplied != nil {
						onApplied()
					}
					c.AnimationFrame()
				})
			})
		},
	}
}

func (picker *textColorPicker) render(c *ui.Context, panel ui.Element, glass bool, apply func(string)) {
	swatches := []colorpicker.Swatch{
		{Value: "#EF4444", Color: ui.Hex("#EF4444"), Label: i18n.T("红色", "Red")},
		{Value: "#F97316", Color: ui.Hex("#F97316"), Label: i18n.T("橙色", "Orange")},
		{Value: "#CA8A04", Color: ui.Hex("#CA8A04"), Label: i18n.T("金色", "Gold")},
		{Value: "#16A34A", Color: ui.Hex("#16A34A"), Label: i18n.T("绿色", "Green")},
		{Value: "#0D9488", Color: ui.Hex("#0D9488"), Label: i18n.T("青色", "Teal")},
		{Value: "#3B82F6", Color: ui.Hex("#3B82F6"), Label: i18n.T("蓝色", "Blue")},
		{Value: "#8B5CF6", Color: ui.Hex("#8B5CF6"), Label: i18n.T("紫色", "Violet")},
		{Value: "#EC4899", Color: ui.Hex("#EC4899"), Label: i18n.T("粉色", "Pink")},
	}
	curCol := c.Theme().Text
	if col, ok := colorpicker.ParseHex(picker.current); ok {
		curCol = col
	}
	colorpicker.RenderContent(c, panel, &picker.state, colorpicker.Options{
		Key:           "text-color",
		Title:         i18n.T("字体颜色", "Text Color"),
		CurrentValue:  picker.current,
		CurrentColor:  curCol,
		Swatches:      swatches,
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
