package palette

import (
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
)

const (
	// InlinePanelRadius and InlineRowRadius maintain concentric 14 - 5 = 9 corner geometry.
	InlinePanelRadius = float32(14)
	InlineListPadding = float32(5)
	InlineRowRadius   = float32(9)
)

// InlineMenuOptions configures the shared BoardUI-styled inline caret-anchored popup menu.
type InlineMenuOptions struct {
	Key           string
	Left          float32
	Top           float32
	Width         float32
	ListMaxHeight float32
	GlassEffect   bool
	Scroll        *ui.ScrollState
	Header        func()
	Hints         []KeyHint
	FooterRight   string
	RenderBody    func()
}

// AnchorCaretMenu positions an inline popup below the caret and flips it above near viewport bottom.
func AnchorCaretMenu(caret ui.Rect, hasCaret bool, menuW, estH, viewW, viewH float32) (px, py float32) {
	px, py = 28, 84
	if hasCaret && caret.H > 0 {
		px = max(float32(12), caret.X)
		py = caret.Y + caret.H + 6
		if viewH > 0 && py+estH > viewH-8 {
			flipped := caret.Y - estH - 6
			if flipped >= 8 {
				py = flipped
			} else {
				py = max(float32(8), viewH-estH-8)
			}
		}
	}
	if viewW > 0 && px+menuW > viewW-8 {
		px = max(float32(8), viewW-menuW-8)
	}
	return px, py
}

// RenderCompactFooter renders a compact bottom keycap hint bar for caret-anchored inline menus.
func RenderCompactFooter(c *ui.Context, fs float32, glass bool, hints []KeyHint, rightText string) {
	renderFooterBar(c, glass, 29, 10, 9, 4, fs, max(9.5, fs-2), hints, rightText)
}

// RenderInlineMenu renders the shared BoardUI-styled inline caret menu chrome with optional glass refraction.
func RenderInlineMenu(c *ui.Context, opts InlineMenuOptions) {
	t := c.Theme()
	if t == nil {
		return
	}
	fs := uiFontSize(t)
	panelBg := PanelSurfaceColor(t)

	width := opts.Width
	if width <= 0 {
		width = 304
	}
	listMaxH := opts.ListMaxHeight
	if listMaxH <= 0 {
		listMaxH = 280
	}

	ambShadow := ui.RGBA(15, 23, 42, 0.15)
	cntShadow := ui.RGBA(15, 23, 42, 0.08)
	if t.Dark {
		ambShadow = ui.RGBA(0, 0, 0, 0.54)
		cntShadow = ui.RGBA(0, 0, 0, 0.30)
	}

	// Keep editor focused across clicks and drags inside caret-anchored inline popups.
	panel := ui.Column(c.Key(opts.Key)).KeepFocus().Absolute().Left(opts.Left).Top(opts.Top).Width(width).
		Clip().Transition(uianim.MicroPop())
	if opts.GlassEffect {
		liquidglass.ApplyInteractive(c, opts.Key, panel, t, liquidglass.KindStrong, InlinePanelRadius)
	} else {
		panel.Radius(InlinePanelRadius).Background(panelBg).Border(1, t.Border).
			Shadow(0, 12, 32, -4, ambShadow).Shadow(0, 3, 10, 0, cntShadow)
	}

	panel.Children(func() {
		if opts.Header != nil {
			ui.Row(c).FillWidth().Height(30).Padding(0, 10).Gap(6).AlignItems(ui.Center).Shrink(0).
				BorderWidth(0, 0, 1, 0).BorderColor(SeparatorColor(t, opts.GlassEffect)).Children(opts.Header)
		}

		ui.Box(c.Key(opts.Key + "-list-frame")).FillWidth().MaxHeight(listMaxH).Clip().Children(func() {
			sc := ui.Scroll(c.Key(opts.Key + "-scroll")).FillWidth().MaxHeight(listMaxH).Padding(InlineListPadding)
			if opts.Scroll != nil {
				sc.TrackScroll(opts.Scroll)
			}
			sc.Children(func() {
				if opts.RenderBody != nil {
					opts.RenderBody()
				}
			})

			renderTopScrollFade(c, opts.Key, opts.GlassEffect, opts.Scroll, panelBg, 20.0, 18)
		})

		if len(opts.Hints) > 0 || opts.FooterRight != "" {
			RenderCompactFooter(c, fs, opts.GlassEffect, opts.Hints, opts.FooterRight)
		}
	})
}
