package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Liubruh/mdMygo/internal/annotbar"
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
	hex       string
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
			*picker = textColorPicker{open: !picker.open, tabID: tab.ID, version: version, selection: sel}
			if col, ok := livepreview.TextColorAt(tab.Editor.Buffer, sel.Start()); ok {
				picker.current = fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)
			}
		},
		Popover: func(anchor ui.Element) {
			if !picker.open {
				return
			}
			ui.PopoverBase(c, anchor, &picker.open, func(panel ui.Element) {
				picker.render(c, panel, func(hex string) {
					picker.open = false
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

func (picker *textColorPicker) render(c *ui.Context, panel ui.Element, apply func(string)) {
	t := c.Theme()
	panel.Width(240).Padding(12).Gap(10).Radius(12).Background(t.Surface).Border(1, t.Border).
		Shadow(0, 6, 22, 0, ui.RGBA(0, 0, 0, 0.2))
	panel.Children(func() {
		ui.Row(c).AlignItems(ui.Center).FillWidth().Children(func() {
			ui.Text(c, i18n.T("字体颜色", "Text Color")).FontSize(12).Bold().TextColor(t.Text).Grow(1)
			reset := ui.Button(c.Key("text-color-reset"), i18n.T("恢复默认色", "Reset Color")).
				KeepFocus().Padding(3, 6).FontSize(11).Radius(5).TextColor(t.Accent)
			if reset.Clicked() {
				apply("")
			}
		})
		swatches := []struct{ hex, name string }{
			{"#EF4444", i18n.T("红色", "Red")},
			{"#F97316", i18n.T("橙色", "Orange")},
			{"#CA8A04", i18n.T("金色", "Gold")},
			{"#16A34A", i18n.T("绿色", "Green")},
			{"#0D9488", i18n.T("青色", "Teal")},
			{"#3B82F6", i18n.T("蓝色", "Blue")},
			{"#8B5CF6", i18n.T("紫色", "Violet")},
			{"#EC4899", i18n.T("粉色", "Pink")},
		}
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			for _, sw := range swatches {
				btn := ui.Button(c.Key("text-color-"+sw.hex), "").KeepFocus().
					Label(sw.name).Tooltip(sw.name+" "+sw.hex).Size(22, 22).Padding(0).Radius(6).
					Background(ui.Hex(sw.hex)).Border(1, t.Text.Alpha(0.1)).Cursor(ui.CursorPointer)
				if picker.current == sw.hex {
					btn.Center().Children(func() { ui.Icon(c, icons.Check).FontSize(15).TextColor(ui.RGB(255, 255, 255)) })
				}
				if btn.Hovered() {
					btn.Border(1.5, t.Text)
				}
				if btn.Clicked() {
					apply(sw.hex)
				}
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
			placeholder := "#RRGGBB"
			if picker.current != "" {
				placeholder = picker.current
			}
			in := ui.TextInput(c.Key("text-color-hex"), &picker.hex).Label(i18n.T("自定义颜色", "Custom Color")).
				Placeholder(placeholder).FontSize(12).Grow(1).MinWidth(0).Padding(6, 8).Radius(6)
			hex, valid := livepreview.NormalizeTextColor(picker.hex)
			preview := t.Border
			if valid {
				preview = ui.Hex(hex)
			} else if picker.hex != "" {
				in.Border(1, t.Danger)
			} else if picker.current != "" {
				preview = ui.Hex(picker.current)
			}
			ui.Box(c).Size(18, 18).Radius(5).Background(preview).Border(1, t.Border)
			confirm := ui.PrimaryButton(c.Key("text-color-apply"), i18n.T("应用", "Apply")).
				KeepFocus().Disabled(!valid).FontSize(12).Padding(6, 10).Radius(6)
			if valid && (confirm.Clicked() || in.Submitted()) {
				apply(hex)
			}
		})
	})
}
