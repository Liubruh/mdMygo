package app

import (
	"fmt"
	"path/filepath"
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
	version   uint64
	selection editor.Selection
	current   string
	state     colorpicker.State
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

func (w *WindowController) textColorAction(c *ui.Context, tab *EditorTab, sel editor.Selection) annotbar.Action {
	picker := &w.textColorPicker
	version := tab.Editor.Buffer.Version()
	if picker.tabID != tab.ID || picker.version != version || picker.selection != sel {
		picker.open = false
	}
	return annotbar.Action{
		Key: "sel-text-color", Icon: icons.TextColor, Label: i18n.T("字体颜色", "Text Color"),
		OnClick: func() {
			nextOpen := !picker.open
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
			if !picker.open {
				picker.state.Reset()
				return
			}
			glass := w.currentConfig().GlassEffect
			ui.PopoverBase(c, anchor, &picker.open, func(panel ui.Element) {
				picker.state.Open = picker.open
				picker.render(c, panel, glass, func(hex string) {
					picker.open = false
					picker.state.Reset()
					if livepreview.SetSelectionTextColor(tab.Editor, hex) {
						w.syncTabBufferToHost(tab)
					}
					tab.needFocus = true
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
