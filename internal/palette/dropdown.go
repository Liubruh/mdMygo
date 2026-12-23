package palette

import (
	"fmt"

	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
)

const (
	// DropdownRadius, DropdownPadding, and DropdownItemRadius keep concentric 14 - 4 = 10 corners.
	DropdownRadius     = float32(14)
	DropdownPadding    = float32(4)
	DropdownItemRadius = float32(10)
)

// DropdownItem describes a single actionable row inside RenderDropdown.
type DropdownItem struct {
	Key         string
	Label       string
	Description string
	Icon        *ui.SVG
	Shortcut    string
	Selected    bool
	Danger      bool
	Disabled    bool
	OnClick     func()
}

// DropdownSection groups related items with an optional heading and automatic divider.
type DropdownSection struct {
	Title string
	Items []DropdownItem
}

// DropdownOptions configures the shared BoardUI-styled dropdown menu popover.
type DropdownOptions struct {
	Key         string
	Width       float32
	MaxHeight   float32
	Anchor      ui.Anchor
	SelfAnchor  ui.Anchor
	MarginTop   float32
	GlassEffect bool
	Sections    []DropdownSection
	OnDismiss   func()
}

// RenderDropdown renders a BoardUI-styled dropdown menu attached to target in an Overlay.
func RenderDropdown(c *ui.Context, target ui.Element, opts DropdownOptions) {
	t := c.Theme()
	if t == nil {
		return
	}
	totalItems := 0
	for _, sec := range opts.Sections {
		totalItems += len(sec.Items)
	}
	if totalItems == 0 {
		return
	}
	fs := uiFontSize(t)
	w := opts.Width
	if w <= 0 {
		w = 240
	}
	maxH := opts.MaxHeight
	if maxH <= 0 {
		maxH = 420
	}
	anchor := opts.Anchor
	if anchor == 0 {
		anchor = ui.AnchorBottomLeft
	}
	selfAnchor := opts.SelfAnchor
	if selfAnchor == 0 {
		selfAnchor = ui.AnchorTopLeft
	}
	marginTop := opts.MarginTop
	if marginTop <= 0 {
		marginTop = 4
	}

	hoverBg := ui.RGBA(0, 0, 0, 0.045)
	dangerCol := ui.RGB(169, 16, 29)
	shadowSm := ui.RGBA(0, 0, 0, 0.04)
	shadowLg := ui.RGBA(15, 23, 42, 0.10)
	if t.Dark {
		hoverBg = ui.RGBA(255, 255, 255, 0.08)
		dangerCol = ui.RGB(223, 58, 66)
		shadowSm = ui.RGBA(0, 0, 0, 0.16)
		shadowLg = ui.RGBA(0, 0, 0, 0.36)
	}

	var pendingClick func()
	dismissed := false
	ui.Overlay(c, func() {
		panel := ui.Column(c.Key(opts.Key)).KeepFocus().
			AttachTo(target, anchor, selfAnchor).Margin(marginTop, 0).
			Width(w).MaxHeight(maxH).Padding(DropdownPadding).
			Clip().Transition(uianim.DropdownPop()).Role(ui.RoleMenu)
		if opts.GlassEffect {
			liquidglass.ApplyInteractive(c, opts.Key, panel, t, liquidglass.KindStrong, DropdownRadius)
		} else {
			panel.Radius(DropdownRadius).Background(PanelSurfaceColor(t)).Border(1, t.Border).
				Shadow(0, 1, 2, 0, shadowSm).Shadow(0, 8, 24, -4, shadowLg)
		}
		if panel.PressedOutside() || panel.OverlayShortcut(0, ui.KeyEscape) {
			dismissed = true
		}
		panel.Children(func() {
			scrollMaxH := max(float32(64), maxH-DropdownPadding*2)
			ui.Scroll(c.Key(opts.Key + "-scroll")).FillWidth().MaxHeight(scrollMaxH).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					renderedSec := 0
					for sIdx, sec := range opts.Sections {
						if len(sec.Items) == 0 {
							continue
						}
						if renderedSec > 0 {
							ui.Box(c).FillWidth().Height(1).Margin(3, 4).
								Background(SeparatorColor(t, opts.GlassEffect)).Shrink(0)
						}
						renderedSec++
						if sec.Title != "" {
							ui.Text(c, sec.Title).FontSize(max(10.5, fs-1.5)).Bold().
								TextColor(t.TextMuted).Padding(4, 8, 2, 8).SingleLine().Shrink(0)
						}
						for iIdx, item := range sec.Items {
							it := item
							rowKey := it.Key
							if rowKey == "" {
								rowKey = fmt.Sprintf("%d-%d", sIdx, iIdx)
							}
							row := ui.Row(c.Key(opts.Key+"-it-"+rowKey)).FillWidth().MinHeight(32).
								Padding(6, 8).Gap(8).Radius(DropdownItemRadius).AlignItems(ui.Center).
								KeepFocus().Role(ui.RoleMenuItem).Label(it.Label).Transition(uianim.ColorFade())
							hovered := row.Hovered()
							if !it.Disabled {
								row.Cursor(ui.CursorPointer)
								if hovered || it.Selected {
									row.Background(hoverBg)
								}
							}
							lblCol := t.Text
							icCol := t.TextMuted
							if hovered && !it.Disabled {
								icCol = t.Text
							}
							if it.Danger && !it.Disabled {
								lblCol = dangerCol
								icCol = dangerCol
							} else if it.Disabled {
								lblCol = t.TextMuted.Alpha(0.45)
								icCol = t.TextMuted.Alpha(0.45)
							}
							row.Children(func() {
								if it.Icon != nil {
									ui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
										ui.Icon(c, it.Icon).FontSize(15).TextColor(icCol)
									})
								}
								if it.Description == "" {
									ui.Text(c, it.Label).FontSize(fs + 0.2).TextColor(lblCol).
										SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
								} else {
									ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
										ui.Text(c, it.Label).FontSize(fs + 0.2).TextColor(lblCol).
											SingleLine().Ellipsis("…")
										ui.Text(c, it.Description).FontSize(max(10.5, fs-1.3)).
											TextColor(t.TextMuted).SingleLine().Ellipsis("…")
									})
								}
								if it.Shortcut != "" {
									ui.Text(c, it.Shortcut).FontSize(max(10.5, fs-1.2)).
										TextColor(t.TextMuted.Alpha(0.75)).Shrink(0)
								}
								if it.Selected {
									ui.Icon(c, icons.Check).FontSize(13).TextColor(t.Accent).Shrink(0)
								}
							})
							if !it.Disabled && row.Clicked() && it.OnClick != nil {
								pendingClick = it.OnClick
							}
						}
					}
				})
			})
		})
	})

	if pendingClick != nil {
		if opts.OnDismiss != nil {
			opts.OnDismiss()
		}
		pendingClick()
		c.AnimationFrame()
	} else if dismissed && opts.OnDismiss != nil {
		opts.OnDismiss()
		c.AnimationFrame()
	}
}
