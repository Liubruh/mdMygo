package palette

import (
	"time"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
)

const (
	// PanelRadius and RowRadius maintain concentric 16 - 6 = 10 corner geometry.
	PanelRadius = float32(16)
	ListPadding = float32(6)
	RowRadius   = float32(10)
)

var highlightSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 165 * time.Millisecond, Bounce: 0}}

// KeyCap describes a single key glyph or label rendered inside a rounded keycap pill.
type KeyCap struct {
	Text string
	Icon *ui.SVG
}

// KeyHint pairs one or more keycaps with an action label in the palette footer.
type KeyHint struct {
	Keys  []KeyCap
	Label string
}

// RowOptions configures a selectable palette row and its shared-element gliding highlight.
type RowOptions struct {
	Key           string
	MatchKey      any
	Active        bool
	GlassEffect   bool
	ScrollPending bool
	PaddingV      float32
	PaddingH      float32
	Gap           float32
	Radius        float32
	Configure     func(row ui.Element) (suppressHighlight bool)
}

// ShellOptions configures the shared BoardUI-styled centered command palette dialog.
type ShellOptions struct {
	Key            string
	Open           *bool
	GlassEffect    bool
	Width          float32
	MaxHeight      float32
	ListMaxHeight  float32
	Query          *string
	Placeholder    string
	FocusInput     *bool
	Scroll         *ui.ScrollState
	HeaderLeft     func()
	HeaderRight    func()
	SubHeader      func()
	BelowList      func()
	Hints          []KeyHint
	FooterRight    string
	OnKey          func(panel ui.Element) bool
	OnQueryChanged func()
	OnQueryCleared func()
	OnSubmit       func()
	RenderBody     func()
}

func uiFontSize(t *ui.Theme) float32 {
	if t == nil || t.FontSize < 11 {
		return 12
	}
	return t.FontSize
}

// RowHighlightTransition returns the critically-damped shared-element Match transition
// used to glide the active row highlight across list items.
func RowHighlightTransition(matchKey any) ui.ElementTransition {
	anim := highlightSpring
	return ui.ElementTransition{
		Animation: &anim,
		Match:     matchKey,
	}
}

// RowHighlightColor returns the neutral BoardUI-style highlight wash for the active row.
func RowHighlightColor(t *ui.Theme, glass bool) ui.Color {
	dark := t != nil && t.Dark
	if glass {
		if dark {
			return ui.RGBA(255, 255, 255, 0.13)
		}
		return ui.RGBA(15, 23, 42, 0.08)
	}
	if t == nil {
		return ui.RGBA(15, 23, 42, 0.075)
	}
	if dark {
		return t.Text.Alpha(0.11)
	}
	return t.Text.Alpha(0.075)
}

// RowHoverColor returns the subtle hover wash for inactive rows.
func RowHoverColor(t *ui.Theme, glass bool) ui.Color {
	dark := t != nil && t.Dark
	if glass {
		if dark {
			return ui.RGBA(255, 255, 255, 0.065)
		}
		return ui.RGBA(15, 23, 42, 0.045)
	}
	if t == nil {
		return ui.RGBA(15, 23, 42, 0.04)
	}
	if dark {
		return t.Text.Alpha(0.055)
	}
	return t.Text.Alpha(0.04)
}

// PanelSurfaceColor returns the solid surface fill matching the current light/dark theme.
func PanelSurfaceColor(t *ui.Theme) ui.Color {
	if t == nil {
		return ui.RGB(255, 255, 255)
	}
	if t.Dark {
		return t.Surface
	}
	return t.Background
}

// SeparatorColor returns the 1px divider color inside the palette shell.
func SeparatorColor(t *ui.Theme, glass bool) ui.Color {
	dark := t != nil && t.Dark
	if glass {
		return liquidglass.HairlineBorder(dark)
	}
	if t == nil {
		return ui.RGBA(15, 23, 42, 0.12)
	}
	return t.Border.Alpha(0.75)
}

// SubtlePillColors returns the pill background and hairline border colors for keycaps and compact badges.
func SubtlePillColors(t *ui.Theme, glass bool) (bg, border ui.Color) {
	dark := t != nil && t.Dark
	if glass {
		return liquidglass.FillSubtle(dark), liquidglass.HairlineBorder(dark)
	}
	if t == nil {
		return ui.RGBA(15, 23, 42, 0.05), ui.RGBA(15, 23, 42, 0.12)
	}
	if dark {
		return t.Background.Alpha(0.65), t.Border.Alpha(0.75)
	}
	return t.Surface, t.Border.Alpha(0.65)
}

// RenderKbd renders a rounded subtle keycap pill for shortcut badges and footer hints.
func RenderKbd(c *ui.Context, text string, fs float32, glass bool) {
	t := c.Theme()
	if t == nil {
		return
	}
	bg, border := SubtlePillColors(t, glass)
	ui.Text(c, text).
		FontSize(max(9.5, fs-2)).Bold().TextColor(t.TextMuted).
		Padding(2, 6).Radius(999).Background(bg).Border(1, border).
		SingleLine().Shrink(0)
}

// RenderKbdIcon renders a compact rounded keycap pill containing an icon glyph.
func RenderKbdIcon(c *ui.Context, svg *ui.SVG, fs float32, glass bool) {
	if svg == nil {
		return
	}
	t := c.Theme()
	if t == nil {
		return
	}
	bg, border := SubtlePillColors(t, glass)
	ui.Box(c).Height(18).MinWidth(18).Padding(0, 4).Radius(999).Center().
		Background(bg).Border(1, border).Shrink(0).Children(func() {
		ui.Icon(c, svg).FontSize(max(10, fs-2)).TextColor(t.TextMuted)
	})
}

func renderFooterBar(c *ui.Context, glass bool, height, padH, colGap, hintGap, fs, labelSize float32, hints []KeyHint, rightText string) {
	t := c.Theme()
	if t == nil {
		return
	}
	ui.Row(c).FillWidth().Height(height).Padding(0, padH).Gap(colGap).AlignItems(ui.Center).Shrink(0).
		BorderWidth(1, 0, 0, 0).BorderColor(SeparatorColor(t, glass)).Children(func() {
		for _, h := range hints {
			ui.Row(c).Gap(hintGap).AlignItems(ui.Center).Shrink(0).Children(func() {
				for _, k := range h.Keys {
					if k.Icon != nil {
						RenderKbdIcon(c, k.Icon, fs, glass)
					} else if k.Text != "" {
						RenderKbd(c, k.Text, fs, glass)
					}
				}
				if h.Label != "" {
					ui.Text(c, h.Label).FontSize(labelSize).TextColor(t.TextMuted).SingleLine()
				}
			})
		}
		ui.Spacer(c)
		if rightText != "" {
			ui.Text(c, rightText).FontSize(labelSize).TextColor(t.TextMuted).SingleLine().Shrink(0)
		}
	})
}

// RenderFooter renders the BoardUI-style key-hint bar along the bottom of the palette.
func RenderFooter(c *ui.Context, fs float32, glass bool, hints []KeyHint, rightText string) {
	renderFooterBar(c, glass, 36, 14, 14, 5, fs, max(10, fs-1.5), hints, rightText)
}

// RenderSectionHeader renders a muted section heading above a group of palette rows.
func RenderSectionHeader(c *ui.Context, label string, fs float32, first bool) {
	t := c.Theme()
	if t == nil {
		return
	}
	top := float32(10)
	if first {
		top = 4
	}
	ui.Text(c, label).
		FontSize(max(10, fs-1.8)).Bold().
		TextColor(t.TextMuted.Alpha(0.85)).
		Padding(top, 10, 4, 10).SingleLine()
}

// RenderSectionHeaderRow renders a custom section header row with consistent section spacing.
func RenderSectionHeaderRow(c *ui.Context, first bool, fn func()) {
	top := float32(10)
	if first {
		top = 4
	}
	ui.Row(c).FillWidth().Padding(top, 10, 4, 10).Gap(6).AlignItems(ui.Center).Children(fn)
}

// RenderEmptyState renders the centered empty message when a search yields no items.
func RenderEmptyState(c *ui.Context, title, subtitle string, fs float32) {
	t := c.Theme()
	if t == nil {
		return
	}
	ui.Column(c).FillWidth().MinHeight(112).Padding(24).Gap(4).Center().Children(func() {
		if title != "" {
			ui.Text(c, title).FontSize(fs).TextColor(t.TextMuted)
		}
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(max(10, fs-1.5)).TextColor(t.TextMuted.Alpha(0.78))
		}
	})
}

// RenderSelectableRow renders a rounded list row backed by a gliding Match highlight layer.
func RenderSelectableRow(c *ui.Context, opts RowOptions, body func()) (hovered, clicked bool) {
	t := c.Theme()
	if t == nil {
		return false, false
	}
	pv := opts.PaddingV
	if pv <= 0 {
		pv = 6.5
	}
	ph := opts.PaddingH
	if ph <= 0 {
		ph = 9
	}
	gap := opts.Gap
	if gap <= 0 {
		gap = 9
	}
	radius := opts.Radius
	if radius <= 0 {
		radius = RowRadius
	}

	// Omit row.Clip() so the shared-element highlight glides freely across row bounds.
	row := ui.Row(c.Key(opts.Key)).FillWidth().Padding(pv, ph).Gap(gap).
		Radius(radius).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	hovered = row.Hovered()
	suppressHighlight := false
	if opts.Configure != nil {
		suppressHighlight = opts.Configure(row)
	}
	if !suppressHighlight && !opts.Active && hovered {
		row.Background(RowHoverColor(t, opts.GlassEffect))
	}
	row.Children(func() {
		if opts.Active && !suppressHighlight {
			hl := ui.Box(c.Key(opts.Key + "-hl")).Absolute().Fill().ZIndex(-1).PassThrough().
				Radius(radius).Background(RowHighlightColor(t, opts.GlassEffect))
			if opts.MatchKey != nil {
				hl.Transition(RowHighlightTransition(opts.MatchKey))
			}
			if opts.GlassEffect {
				hl.Border(1, liquidglass.HairlineBorder(t != nil && t.Dark))
			}
		}
		if body != nil {
			body()
		}
	})
	if opts.Active && opts.ScrollPending {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
	}
	return hovered, row.Clicked()
}

// HandleListKeys processes Up, Down, PageUp, and PageDown list navigation and marks scrollPending.
func HandleListKeys(c *ui.Context, count int, selected *int, scrollPending *bool) {
	if selected == nil {
		return
	}
	if count <= 0 {
		*selected = 0
		return
	}
	if *selected >= count {
		*selected = count - 1
	} else if *selected < 0 {
		*selected = 0
	}
	if c.Shortcut(0, ui.KeyDown) {
		*selected = (*selected + 1) % count
		if scrollPending != nil {
			*scrollPending = true
		}
	}
	if c.Shortcut(0, ui.KeyUp) {
		*selected = (*selected - 1 + count) % count
		if scrollPending != nil {
			*scrollPending = true
		}
	}
	if c.Shortcut(0, ui.KeyPageDown) {
		*selected = min(count-1, *selected+8)
		if scrollPending != nil {
			*scrollPending = true
		}
	}
	if c.Shortcut(0, ui.KeyPageUp) {
		*selected = max(0, *selected-8)
		if scrollPending != nil {
			*scrollPending = true
		}
	}
}

func renderTopScrollFade(c *ui.Context, key string, glass bool, scroll *ui.ScrollState, panelBg ui.Color, fadeDist, height float32) {
	if glass || scroll == nil || scroll.Y <= 0 {
		return
	}
	prog := min(float32(1), float32(scroll.Y)/fadeDist)
	ui.Box(c.Key(key+"-scroll-fade")).Absolute().Top(0).Left(0).Right(0).Height(height).PassThrough().
		Gradient(panelBg.Alpha(prog*0.92), panelBg.Alpha(0), 180)
}

// RenderShell renders the shared BoardUI-styled modal command palette frame and returns whether the dialog was dismissed.
func RenderShell(c *ui.Context, opts ShellOptions) bool {
	if opts.Open == nil || !*opts.Open {
		return false
	}
	t := c.Theme()
	if t == nil {
		return false
	}
	fs := uiFontSize(t)
	panelBg := PanelSurfaceColor(t)

	width := opts.Width
	if width <= 0 {
		width = 560
	}
	maxH := opts.MaxHeight
	if maxH <= 0 {
		maxH = 520
	}
	listMaxH := opts.ListMaxHeight
	if listMaxH <= 0 {
		listMaxH = 360
	}

	scrim := ui.RGBA(0, 0, 0, 0.20)
	ambShadow := ui.RGBA(15, 23, 42, 0.16)
	cntShadow := ui.RGBA(15, 23, 42, 0.08)
	if t.Dark {
		scrim = ui.RGBA(0, 0, 0, 0.44)
		ambShadow = ui.RGBA(0, 0, 0, 0.56)
		cntShadow = ui.RGBA(0, 0, 0, 0.30)
	}

	_, dismissed := uianim.Dialog(c, opts.Key, opts.Open, scrim, uianim.BackdropFast(), uianim.ModalDropDown(), func(modal, panel ui.Element) {
		modal.Justify(ui.Start).AlignItems(ui.Center).Padding(52, 16, 16, 16).TransformOrigin(0.5, 0.08)
		panel.Width(width).MaxWidthPercent(94).MaxHeight(maxH).Clip()
		if opts.GlassEffect {
			liquidglass.ApplyInteractive(c, opts.Key, panel, t, liquidglass.KindStrong, PanelRadius)
		} else {
			panel.Radius(PanelRadius).Background(panelBg).Border(1, t.Border).
				Shadow(0, 18, 44, -4, ambShadow).Shadow(0, 4, 12, 0, cntShadow)
		}

		if opts.OnKey != nil && opts.OnKey(panel) {
			return
		}

		ui.Row(c).FillWidth().Height(44).Padding(0, 12, 0, 14).Gap(9).AlignItems(ui.Center).Shrink(0).
			BorderWidth(0, 0, 1, 0).BorderColor(SeparatorColor(t, opts.GlassEffect)).Children(func() {
			if opts.HeaderLeft != nil {
				opts.HeaderLeft()
			} else {
				iconCol := t.TextMuted
				if opts.Query != nil && *opts.Query != "" {
					iconCol = t.Text
				}
				ui.Icon(c, icons.Search).FontSize(fs + 1.8).TextColor(iconCol).Shrink(0)
			}

			if opts.Query != nil {
				inp := ui.TextInput(c.Key(opts.Key+"-input"), opts.Query).
					Placeholder(opts.Placeholder).
					FontSize(fs+0.8).
					Border(0, ui.Transparent).
					Background(ui.Transparent).
					FocusRing(false).
					Grow(1).
					AutoFocus()
				if opts.FocusInput != nil && *opts.FocusInput {
					inp.Focus()
					*opts.FocusInput = false
				}
				if inp.Changed() && opts.OnQueryChanged != nil {
					opts.OnQueryChanged()
				}
				if inp.Submitted() && opts.OnSubmit != nil {
					opts.OnSubmit()
				}
			} else {
				ui.Box(c).Grow(1)
			}

			if opts.HeaderRight != nil {
				opts.HeaderRight()
			}

			if opts.Query != nil && *opts.Query != "" {
				clearBtn := ui.Box(c.Key(opts.Key+"-clear")).Role(ui.RoleButton).KeepFocus().
					Label(i18n.T("清空搜索", "Clear search")).
					Size(22, 22).Radius(999).Center().Cursor(ui.CursorPointer).Shrink(0).
					TextColor(t.TextMuted).Transition(uianim.MicroFade()).
					Children(func() {
						ui.Icon(c, icons.CloseCircle).FontSize(fs + 0.5)
					})
				if clearBtn.Hovered() {
					clearBtn.TextColor(t.Text)
				}
				if clearBtn.Clicked() {
					*opts.Query = ""
					if opts.FocusInput != nil {
						*opts.FocusInput = true
					}
					if opts.OnQueryCleared != nil {
						opts.OnQueryCleared()
					} else if opts.OnQueryChanged != nil {
						opts.OnQueryChanged()
					}
					c.AnimationFrame()
				}
			}
		})

		if opts.Open != nil && !*opts.Open {
			return
		}

		if opts.SubHeader != nil {
			opts.SubHeader()
		}

		ui.Box(c.Key(opts.Key + "-list-frame")).FillWidth().MaxHeight(listMaxH).Clip().Children(func() {
			sc := ui.Scroll(c.Key(opts.Key + "-scroll")).FillWidth().MaxHeight(listMaxH).Padding(ListPadding)
			if opts.Scroll != nil {
				sc.TrackScroll(opts.Scroll)
			}
			sc.Children(func() {
				if opts.RenderBody != nil {
					opts.RenderBody()
				}
			})

			renderTopScrollFade(c, opts.Key, opts.GlassEffect, opts.Scroll, panelBg, 24.0, 22)
		})

		if opts.BelowList != nil {
			opts.BelowList()
		}

		RenderFooter(c, fs, opts.GlassEffect, opts.Hints, opts.FooterRight)
	})

	return dismissed
}
