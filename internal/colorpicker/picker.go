package colorpicker

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/egoist/mygo/ui"
)

var rainbowStops = []ui.GradientStop{
	{Color: ui.Hex("#FF0000"), At: 0.0 / 6.0},
	{Color: ui.Hex("#FFFF00"), At: 1.0 / 6.0},
	{Color: ui.Hex("#00FF00"), At: 2.0 / 6.0},
	{Color: ui.Hex("#00FFFF"), At: 3.0 / 6.0},
	{Color: ui.Hex("#0000FF"), At: 4.0 / 6.0},
	{Color: ui.Hex("#FF00FF"), At: 5.0 / 6.0},
	{Color: ui.Hex("#FF0000"), At: 6.0 / 6.0},
}

// Swatch defines a preset color chip inside the picker.
type Swatch struct {
	Value string
	Color ui.Color
	Label string
}

// State holds the interactive state for a single color picker instance.
type State struct {
	Open     bool
	Format   Format
	HSVA     HSVA
	HexInput string
	Ch1      string
	Ch2      string
	Ch3      string
	ChA      string

	draggingArea      bool
	draggingHue       bool
	draggingAlpha     bool
	dirty             bool
	hasSynced         bool
	lastExtColor      ui.Color
	syncedColor       ui.Color
	prevHex           string
	prevCh1           string
	prevCh2           string
	prevCh3           string
	prevChA           string
	areaW, areaH      float32
	hueW, alphaW      float32
	rosetteHoverPlus1 int
	rosetteKeyNav     bool
	rosetteAnimArmed  bool
	rosetteW          float32
	rosetteH          float32
}

// Reset closes the popover and clears transient drag state.
func (s *State) Reset() {
	if s == nil {
		return
	}
	s.Open = false
	s.draggingArea = false
	s.draggingHue = false
	s.draggingAlpha = false
	s.dirty = false
	s.rosetteHoverPlus1 = 0
	s.rosetteKeyNav = false
	s.rosetteAnimArmed = false
}

// OpenForApply opens the picker initialized to c while keeping HexInput empty
// so placeholder-based hex entry works until the user drags or edits inputs.
func (s *State) OpenForApply(c ui.Color) {
	if s == nil {
		return
	}
	s.Open = true
	s.Format = FormatHex
	s.draggingArea = false
	s.draggingHue = false
	s.draggingAlpha = false
	s.dirty = false
	s.HSVA = ColorToHSVA(c)
	if s.HSVA.A == 0 && c.A == 0 {
		s.HSVA.A = 1
	}
	s.lastExtColor = c
	s.syncedColor = c
	s.hasSynced = true
	s.HexInput = ""
	s.prevHex = ""
	s.syncChannelsFromHSVA()
}

// SyncColor aligns the picker state with an external color only when the external
// color itself changes while the user is not actively dragging.
func (s *State) SyncColor(c ui.Color) {
	if s == nil || s.draggingArea || s.draggingHue || s.draggingAlpha {
		return
	}
	if s.hasSynced && s.lastExtColor == c {
		return
	}
	prevH := s.HSVA.H
	s.HSVA = ColorToHSVA(c)
	if s.HSVA.S == 0 || s.HSVA.V == 0 {
		s.HSVA.H = prevH
	}
	if !s.hasSynced && c.A == 0 && c.R == 0 && c.G == 0 && c.B == 0 {
		s.HSVA.A = 1
	}
	s.lastExtColor = c
	s.syncedColor = c
	s.hasSynced = true
	s.syncAllInputsFromHSVA()
}

// SetColor updates HSVA and all editable input fields immediately.
func (s *State) SetColor(c ui.Color) {
	if s == nil {
		return
	}
	prevH := s.HSVA.H
	s.HSVA = ColorToHSVA(c)
	if s.HSVA.S == 0 || s.HSVA.V == 0 {
		s.HSVA.H = prevH
	}
	s.lastExtColor = c
	s.syncedColor = c
	s.hasSynced = true
	s.dirty = true
	s.syncAllInputsFromHSVA()
}

// CurrentColor returns the picker's active sRGB color.
func (s *State) CurrentColor() ui.Color {
	if s == nil {
		return ui.RGB(0, 0, 0)
	}
	return HSVAToColor(s.HSVA)
}

// CurrentHex returns the picker's active color formatted as #RRGGBB.
func (s *State) CurrentHex() string {
	return HexString(s.CurrentColor(), false)
}

func (s *State) syncAllInputsFromHSVA() {
	s.HexInput = s.CurrentHex()
	s.prevHex = s.HexInput
	s.syncChannelsFromHSVA()
}

func (s *State) syncChannelsFromHSVA() {
	col := s.CurrentColor()
	switch s.Format.normalized() {
	case FormatRGB:
		s.Ch1 = strconv.Itoa(int(col.R))
		s.Ch2 = strconv.Itoa(int(col.G))
		s.Ch3 = strconv.Itoa(int(col.B))
	case FormatHSL:
		h, sat, l := RGBToHSL(col.R, col.G, col.B)
		s.Ch1 = strconv.Itoa(h)
		s.Ch2 = strconv.Itoa(sat)
		s.Ch3 = strconv.Itoa(l)
	case FormatHSB:
		s.Ch1 = strconv.Itoa(int(math.Round(float64(normHue(s.HSVA.H)))))
		s.Ch2 = strconv.Itoa(int(math.Round(float64(clamp01(s.HSVA.S) * 100))))
		s.Ch3 = strconv.Itoa(int(math.Round(float64(clamp01(s.HSVA.V) * 100))))
	default:
		s.Ch1 = strconv.Itoa(int(col.R))
		s.Ch2 = strconv.Itoa(int(col.G))
		s.Ch3 = strconv.Itoa(int(col.B))
	}
	s.ChA = strconv.Itoa(int(math.Round(float64(clamp01(s.HSVA.A) * 100))))
	s.prevCh1, s.prevCh2, s.prevCh3, s.prevChA = s.Ch1, s.Ch2, s.Ch3, s.ChA
}

// TriggerOptions configures the circular color-wheel / custom swatch button.
type TriggerOptions struct {
	Active    bool
	Color     ui.Color
	Label     string
	Size      float32
	DotSize   float32
	RingColor ui.Color
	HoverBg   ui.Color
	OnClick   func()
}

// RenderTrigger draws a compact circular color-wheel trigger button matching preset dots.
func RenderTrigger(c *ui.Context, key string, opts TriggerOptions) ui.Element {
	sz := opts.Size
	if sz <= 0 {
		sz = 22
	}
	baseDot := opts.DotSize
	if baseDot <= 0 {
		baseDot = 12
	}
	ring := opts.RingColor
	if ring.A == 0 {
		ring = c.Theme().Text
	}
	lbl := opts.Label
	if lbl == "" {
		lbl = i18n.T("自定义颜色", "Custom Color")
	}
	btn := ui.Button(c.Key(key), "").KeepFocus().Shrink(0).Label(lbl).Tooltip(lbl).
		Size(sz, sz).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
		Border(0, ui.Transparent).Background(ui.Transparent)
	if btn.Hovered() && opts.HoverBg.A > 0 {
		btn.Background(opts.HoverBg)
	}
	hovered := btn.Hovered()
	innerBg := c.Theme().Background
	if c.Theme().Dark {
		innerBg = c.Theme().Surface
	}
	btn.Draw(func(p *ui.Painter, r ui.Rect) {
		dotSz := baseDot
		if opts.Active || hovered {
			dotSz = baseDot + 1.5
		}
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		dot := ui.Rect{X: cx - dotSz*0.5, Y: cy - dotSz*0.5, W: dotSz, H: dotSz}
		rad := dotSz * 0.5
		if opts.Active {
			p.Fill(dot, opts.Color, rad)
			p.Stroke(dot, ring, rad, 1.6)
			return
		}
		p.FillConicGradient(dot, ui.ConicGradient{Stops: rainbowStops}, rad)
		center := dotSz * 0.36
		inner := ui.Rect{X: cx - center*0.5, Y: cy - center*0.5, W: center, H: center}
		p.Fill(inner, innerBg, center*0.5)
		p.Stroke(dot, ui.RGBA(0, 0, 0, 0.12), rad, 0.8)
	})
	if btn.Clicked() && opts.OnClick != nil {
		opts.OnClick()
	}
	return btn
}

// Options configures the DiceUI-style color picker popover and content.
type Options struct {
	Key           string
	Title         string
	CurrentValue  string
	CurrentColor  ui.Color
	Swatches      []Swatch
	ShowAlpha     bool
	ShowApply     bool
	CloseOnSwatch bool
	ResetLabel    string
	OnReset       func()
	GlassEffect   bool
	DarkSurface   bool
	OnChange      func(c ui.Color, hex string)
	OnCommit      func(value string, c ui.Color, hex string)
	Footer        func(c *ui.Context)
}

// RenderPopover wraps RenderContent inside a ui.PopoverBase anchored to anchor.
func RenderPopover(c *ui.Context, anchor ui.Element, st *State, opts Options) ui.Element {
	if st == nil {
		return ui.Element{}
	}
	if !st.Open {
		if st.rosetteAnimArmed || st.rosetteKeyNav || st.rosetteHoverPlus1 != 0 || st.draggingArea || st.draggingHue || st.draggingAlpha {
			st.Reset()
		}
		return ui.Element{}
	}
	panel := ui.PopoverBase(c, anchor, &st.Open, func(panel ui.Element) {
		RenderContent(c, panel, st, opts)
	})
	if !st.Open || panel.Dismissed() {
		st.Reset()
	}
	return panel
}

// RenderContent builds the full DiceUI Base Color Picker layout inside panel,
// or delegates to the active plugin-contributed rosette picker when registered.
func RenderContent(c *ui.Context, panel ui.Element, st *State, opts Options) {
	if st == nil {
		return
	}
	if spec := ActiveRosette(); spec != nil {
		renderRosetteContent(c, panel, st, opts, spec)
		return
	}
	t := c.Theme()
	dark := opts.DarkSurface || t.Dark
	popBg := t.Surface
	line := t.Border
	fg := t.Text
	muted := t.TextMuted
	hoverBg := ui.RGBA(15, 23, 42, 0.06)
	shadowCol := ui.RGBA(15, 23, 42, 0.16)
	if dark {
		if opts.DarkSurface && !t.Dark {
			popBg = ui.Hex("#1E222A")
			fg = ui.Hex("#EEF2F8")
			muted = ui.Hex("#B8C1D1")
			line = ui.RGBA(255, 255, 255, 0.16)
		}
		hoverBg = ui.RGBA(255, 255, 255, 0.09)
		shadowCol = ui.RGBA(0, 0, 0, 0.45)
	}
	if opts.GlassEffect {
		line = liquidglass.HairlineBorder(dark)
	}

	if !opts.ShowApply {
		st.SyncColor(opts.CurrentColor)
	} else if !st.hasSynced {
		st.OpenForApply(opts.CurrentColor)
	}

	panel.Width(264).Padding(12).Gap(10).Transition(uianim.DropdownPop())
	if opts.GlassEffect {
		glassTheme := t
		if opts.DarkSurface && !t.Dark {
			cp := *t
			cp.Dark = true
			cp.Surface = ui.Hex("#1E222A")
			glassTheme = &cp
		}
		liquidglass.ApplyInteractive(c, opts.Key+"-panel", panel, glassTheme, liquidglass.KindStrong, 14)
	} else {
		panel.Radius(12).Background(popBg).Border(1, line).Shadow(0, 8, 24, 0, shadowCol)
	}

	var pendingReset bool
	type commitReq struct {
		value string
		col   ui.Color
		hex   string
		close bool
	}
	var pendingCommit *commitReq
	var pendingChange *ui.Color

	emitChange := func(col ui.Color, immediate bool) {
		st.syncedColor = col
		st.hasSynced = true
		if immediate {
			if opts.OnChange != nil {
				opts.OnChange(col, HexString(col, opts.ShowAlpha))
			}
			return
		}
		cp := col
		pendingChange = &cp
	}
	emitCommit := func(value string, col ui.Color, closeAfter bool) {
		pendingCommit = &commitReq{
			value: value,
			col:   col,
			hex:   HexString(col, opts.ShowAlpha),
			close: closeAfter,
		}
	}

	panel.Children(func() {
		if opts.Title != "" || opts.OnReset != nil {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				if opts.Title != "" {
					ui.Text(c, opts.Title).FontSize(12).Bold().TextColor(fg).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				} else {
					ui.Spacer(c)
				}
				if opts.OnReset != nil {
					rl := opts.ResetLabel
					if rl == "" {
						rl = i18n.T("恢复默认色", "Reset Color")
					}
					rb := ui.Button(c.Key(opts.Key+"-reset"), rl).KeepFocus().Shrink(0).
						Padding(3, 6).FontSize(11).Radius(5).TextColor(t.Accent).
						Background(ui.Transparent).Border(0, ui.Transparent).Cursor(ui.CursorPointer)
					if rb.Hovered() {
						rb.Background(t.Accent.Alpha(0.12))
					}
					if rb.Clicked() {
						pendingReset = true
					}
				}
			})
		}

		// 2D Saturation / Brightness spectrum area.
		var areaEl ui.Element
		areaEl = ui.Box(c.Key(opts.Key + "-area")).FillWidth().Height(144).Radius(8).KeepFocus().Shrink(0).
			Cursor(ui.CursorCrosshair).Label(i18n.T("颜色选择区域", "Color spectrum area"))
		type areaSKey struct{}
		type areaVKey struct{}
		var thumbS, thumbV float32
		if st.draggingArea {
			thumbS = areaEl.Jump(areaSKey{}, clamp01(st.HSVA.S))
			thumbV = areaEl.Jump(areaVKey{}, clamp01(st.HSVA.V))
		} else {
			thumbS = areaEl.Spring(areaSKey{}, clamp01(st.HSVA.S), ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.06})
			thumbV = areaEl.Spring(areaVKey{}, clamp01(st.HSVA.V), ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.06})
		}
		areaEl.Draw(func(p *ui.Painter, r ui.Rect) {
			pureHue := HSVAToColor(HSVA{H: st.HSVA.H, S: 1, V: 1, A: 1})
			p.FillGradient(r, ui.LinearGradient{From: ui.RGB(255, 255, 255), To: pureHue, Angle: 90}, 8)
			p.FillGradient(r, ui.LinearGradient{From: ui.RGBA(0, 0, 0, 0), To: ui.RGB(0, 0, 0), Angle: 180}, 8)
			p.Stroke(r, line, 8, 1)

			tx := r.X + clamp01(thumbS)*r.W
			ty := r.Y + (1-clamp01(thumbV))*r.H
			drawThumb(p, tx, ty, st.CurrentColor())
		})
		if b := areaEl.Bounds(); b.W > 1 && b.H > 1 {
			st.areaW, st.areaH = b.W, b.H
		}
		updateArea := func(x, y float32) {
			w, h := st.areaW, st.areaH
			if w <= 1 {
				w = 240
			}
			if h <= 1 {
				h = 144
			}
			st.HSVA.S = clamp01(x / w)
			st.HSVA.V = 1 - clamp01(y/h)
			st.dirty = true
			st.syncAllInputsFromHSVA()
			emitChange(st.CurrentColor(), true)
		}
		areaEl.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				st.draggingArea = true
				updateArea(ev.X, ev.Y)
				return true
			case ui.InputPointerMove:
				if !st.draggingArea {
					return false
				}
				updateArea(ev.X, ev.Y)
				return true
			case ui.InputPointerUp:
				if !st.draggingArea {
					return false
				}
				st.draggingArea = false
				if !ev.Canceled && !opts.ShowApply && opts.OnCommit != nil {
					col := st.CurrentColor()
					opts.OnCommit(HexString(col, opts.ShowAlpha), col, HexString(col, opts.ShowAlpha))
				}
				return true
			case ui.InputKeyDown:
				step := float32(0.02)
				if (ev.Mods & ui.Shift) != 0 {
					step = 0.08
				}
				changed := true
				switch ev.Key {
				case ui.KeyLeft:
					st.HSVA.S = clamp01(st.HSVA.S - step)
				case ui.KeyRight:
					st.HSVA.S = clamp01(st.HSVA.S + step)
				case ui.KeyUp:
					st.HSVA.V = clamp01(st.HSVA.V + step)
				case ui.KeyDown:
					st.HSVA.V = clamp01(st.HSVA.V - step)
				default:
					changed = false
				}
				if !changed {
					return false
				}
				st.dirty = true
				st.syncAllInputsFromHSVA()
				emitChange(st.CurrentColor(), true)
				if !opts.ShowApply && opts.OnCommit != nil {
					col := st.CurrentColor()
					opts.OnCommit(HexString(col, opts.ShowAlpha), col, HexString(col, opts.ShowAlpha))
				}
				return true
			}
			return false
		})

		// Preview swatch + Hue slider (+ optional Alpha slider).
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
			preview := ui.Box(c.Key(opts.Key+"-preview")).Size(28, 28).Radius(7).Shrink(0)
			preview.Draw(func(p *ui.Painter, r ui.Rect) {
				if opts.ShowAlpha {
					drawCheckerboard(p, r, 7, 5)
				}
				col := st.CurrentColor()
				if !opts.ShowAlpha {
					col.A = 255
				}
				p.Fill(r, col, 7)
				p.Stroke(r, line, 7, 1)
			})

			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				var hueEl ui.Element
				hueEl = ui.Box(c.Key(opts.Key + "-hue")).FillWidth().Height(14).Radius(999).KeepFocus().Shrink(0).
					Cursor(ui.CursorPointer).Label(i18n.T("色相滑块", "Hue slider"))
				type hueTKey struct{}
				targetHueT := clamp01(normHue(st.HSVA.H) / 360)
				var thumbHueT float32
				if st.draggingHue {
					thumbHueT = hueEl.Jump(hueTKey{}, targetHueT)
				} else {
					thumbHueT = hueEl.Spring(hueTKey{}, targetHueT, ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.06})
				}
				hueEl.Draw(func(p *ui.Painter, r ui.Rect) {
					p.FillGradient(r, ui.LinearGradient{Angle: 90, Stops: rainbowStops}, r.H*0.5)
					p.Stroke(r, line, r.H*0.5, 0.8)
					tx := r.X + clamp01(thumbHueT)*r.W
					tx = max(r.X+r.H*0.5, min(r.X+r.W-r.H*0.5, tx))
					pureHue := HSVAToColor(HSVA{H: st.HSVA.H, S: 1, V: 1, A: 1})
					drawThumb(p, tx, r.Y+r.H*0.5, pureHue)
				})
				if b := hueEl.Bounds(); b.W > 1 {
					st.hueW = b.W
				}
				updateHue := func(x float32) {
					w := st.hueW
					if w <= 1 {
						w = 200
					}
					st.HSVA.H = clamp01(x/w) * 359.9
					st.dirty = true
					st.syncAllInputsFromHSVA()
					emitChange(st.CurrentColor(), true)
				}
				hueEl.HandleInput(func(ev ui.InputEvent) bool {
					switch ev.Kind {
					case ui.InputPointerDown:
						if ev.Button != 0 {
							return false
						}
						st.draggingHue = true
						updateHue(ev.X)
						return true
					case ui.InputPointerMove:
						if !st.draggingHue {
							return false
						}
						updateHue(ev.X)
						return true
					case ui.InputPointerUp:
						if !st.draggingHue {
							return false
						}
						st.draggingHue = false
						if !ev.Canceled && !opts.ShowApply && opts.OnCommit != nil {
							col := st.CurrentColor()
							opts.OnCommit(HexString(col, opts.ShowAlpha), col, HexString(col, opts.ShowAlpha))
						}
						return true
					case ui.InputKeyDown:
						step := float32(2)
						if (ev.Mods & ui.Shift) != 0 {
							step = 10
						}
						if ev.Key == ui.KeyLeft {
							st.HSVA.H = normHue(st.HSVA.H - step)
						} else if ev.Key == ui.KeyRight {
							st.HSVA.H = normHue(st.HSVA.H + step)
						} else {
							return false
						}
						st.dirty = true
						st.syncAllInputsFromHSVA()
						emitChange(st.CurrentColor(), true)
						if !opts.ShowApply && opts.OnCommit != nil {
							col := st.CurrentColor()
							opts.OnCommit(HexString(col, opts.ShowAlpha), col, HexString(col, opts.ShowAlpha))
						}
						return true
					}
					return false
				})

				if opts.ShowAlpha {
					var alphaEl ui.Element
					alphaEl = ui.Box(c.Key(opts.Key + "-alpha")).FillWidth().Height(14).Radius(999).KeepFocus().Shrink(0).
						Cursor(ui.CursorPointer).Label(i18n.T("透明度滑块", "Opacity slider"))
					type alphaTKey struct{}
					var thumbAlphaT float32
					if st.draggingAlpha {
						thumbAlphaT = alphaEl.Jump(alphaTKey{}, clamp01(st.HSVA.A))
					} else {
						thumbAlphaT = alphaEl.Spring(alphaTKey{}, clamp01(st.HSVA.A), ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.06})
					}
					alphaEl.Draw(func(p *ui.Painter, r ui.Rect) {
						rad := r.H * 0.5
						drawCheckerboard(p, r, rad, 4.5)
						opaque := st.CurrentColor()
						opaque.A = 255
						transparent := opaque
						transparent.A = 0
						p.FillGradient(r, ui.LinearGradient{From: transparent, To: opaque, Angle: 90}, rad)
						p.Stroke(r, line, rad, 0.8)
						tx := r.X + clamp01(thumbAlphaT)*r.W
						tx = max(r.X+rad, min(r.X+r.W-rad, tx))
						drawThumb(p, tx, r.Y+rad, st.CurrentColor())
					})
					if b := alphaEl.Bounds(); b.W > 1 {
						st.alphaW = b.W
					}
					updateAlpha := func(x float32) {
						w := st.alphaW
						if w <= 1 {
							w = 200
						}
						st.HSVA.A = clamp01(x / w)
						st.dirty = true
						st.syncAllInputsFromHSVA()
						emitChange(st.CurrentColor(), true)
					}
					alphaEl.HandleInput(func(ev ui.InputEvent) bool {
						switch ev.Kind {
						case ui.InputPointerDown:
							if ev.Button != 0 {
								return false
							}
							st.draggingAlpha = true
							updateAlpha(ev.X)
							return true
						case ui.InputPointerMove:
							if !st.draggingAlpha {
								return false
							}
							updateAlpha(ev.X)
							return true
						case ui.InputPointerUp:
							if !st.draggingAlpha {
								return false
							}
							st.draggingAlpha = false
							if !ev.Canceled && !opts.ShowApply && opts.OnCommit != nil {
								col := st.CurrentColor()
								opts.OnCommit(HexString(col, true), col, HexString(col, true))
							}
							return true
						}
						return false
					})
				}
			})
		})

		// Format switcher + value inputs (+ optional Apply button).
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
			st.Format = st.Format.normalized()
			fmtBtn := ui.Button(c.Key(opts.Key+"-format"), string(st.Format)).KeepFocus().Shrink(0).
				Label(i18n.T("切换颜色格式", "Switch color format")).
				Tooltip(i18n.T("点击切换 HEX / RGB / HSL / HSB", "Click to switch HEX / RGB / HSL / HSB")).
				FontSize(11).Bold().Padding(5, 7).Radius(6).TextColor(muted).
				Background(ui.Transparent).Border(1, line).Cursor(ui.CursorPointer)
			if fmtBtn.Hovered() {
				fmtBtn.Background(hoverBg).TextColor(fg)
			}
			if fmtBtn.Clicked() {
				st.Format = st.Format.Next()
				st.syncChannelsFromHSVA()
			}

			inputValid := false
			switch st.Format {
			case FormatHex:
				placeholder := st.CurrentHex()
				if opts.ShowApply && opts.CurrentValue != "" {
					placeholder = opts.CurrentValue
				}
				in := ui.TextInput(c.Key(opts.Key+"-hex"), &st.HexInput).
					Label(i18n.T("自定义颜色", "Custom Color")).
					Placeholder(placeholder).FontSize(12).Grow(1).MinWidth(0).Padding(5, 7).Radius(6)
				if opts.ShowAlpha && strings.TrimSpace(st.HexInput) != "" {
					if col, ok := ParseHex(st.HexInput); ok {
						inputValid = true
						if st.HexInput != st.prevHex {
							st.prevHex = st.HexInput
							st.HSVA = ColorToHSVA(col)
							st.dirty = true
							st.syncChannelsFromHSVA()
							emitChange(col, false)
						}
					} else {
						in.Border(1, t.Danger)
						st.prevHex = st.HexInput
					}
				} else if hex, ok := NormalizeHex(st.HexInput); ok {
					inputValid = true
					if st.HexInput != st.prevHex {
						st.prevHex = st.HexInput
						if col, okP := ParseHex(hex); okP {
							col.A = uint8(math.Round(float64(clamp01(st.HSVA.A) * 255)))
							prevH := st.HSVA.H
							st.HSVA = ColorToHSVA(col)
							if st.HSVA.S == 0 || st.HSVA.V == 0 {
								st.HSVA.H = prevH
							}
							st.dirty = true
							st.syncChannelsFromHSVA()
							emitChange(col, false)
						}
					}
				} else {
					if st.HexInput != "" {
						in.Border(1, t.Danger)
					}
					st.prevHex = st.HexInput
				}
				if in.Submitted() && inputValid {
					emitCommit(HexString(st.CurrentColor(), opts.ShowAlpha), st.CurrentColor(), opts.ShowApply || opts.CloseOnSwatch)
				}

			case FormatRGB, FormatHSL, FormatHSB:
				labels := [3]string{"R", "G", "B"}
				maxVals := [3]int{255, 255, 255}
				switch st.Format {
				case FormatHSL:
					labels = [3]string{"H", "S", "L"}
					maxVals = [3]int{360, 100, 100}
				case FormatHSB:
					labels = [3]string{"H", "S", "B"}
					maxVals = [3]int{360, 100, 100}
				}
				ptrs := [3]*string{&st.Ch1, &st.Ch2, &st.Ch3}
				submitted := false
				for i := 0; i < 3; i++ {
					in := ui.TextInput(c.Key(opts.Key+"-ch-"+labels[i]), ptrs[i]).
						Label(labels[i]).Placeholder(labels[i]).
						FontSize(11.5).Grow(1).MinWidth(0).Padding(5, 5).Radius(6)
					if _, ok := parseIntRange(*ptrs[i], 0, maxVals[i]); !ok {
						in.Border(1, t.Danger)
					}
					if in.Submitted() {
						submitted = true
					}
				}
				v1, ok1 := parseIntRange(st.Ch1, 0, maxVals[0])
				v2, ok2 := parseIntRange(st.Ch2, 0, maxVals[1])
				v3, ok3 := parseIntRange(st.Ch3, 0, maxVals[2])
				inputValid = ok1 && ok2 && ok3
				edited := st.Ch1 != st.prevCh1 || st.Ch2 != st.prevCh2 || st.Ch3 != st.prevCh3
				if edited {
					st.prevCh1, st.prevCh2, st.prevCh3 = st.Ch1, st.Ch2, st.Ch3
					if inputValid {
						var col ui.Color
						switch st.Format {
						case FormatRGB:
							col = ui.Color{R: uint8(v1), G: uint8(v2), B: uint8(v3), A: uint8(math.Round(float64(clamp01(st.HSVA.A) * 255)))}
							prevH := st.HSVA.H
							st.HSVA = ColorToHSVA(col)
							if st.HSVA.S == 0 || st.HSVA.V == 0 {
								st.HSVA.H = prevH
							}
						case FormatHSL:
							r, g, b := HSLToRGB(v1, v2, v3)
							col = ui.Color{R: r, G: g, B: b, A: uint8(math.Round(float64(clamp01(st.HSVA.A) * 255)))}
							prevH := st.HSVA.H
							st.HSVA = ColorToHSVA(col)
							if st.HSVA.S == 0 || st.HSVA.V == 0 {
								st.HSVA.H = prevH
							}
						case FormatHSB:
							st.HSVA.H = normHue(float32(v1))
							st.HSVA.S = clamp01(float32(v2) / 100)
							st.HSVA.V = clamp01(float32(v3) / 100)
							col = st.CurrentColor()
						}
						st.HexInput = HexString(col, false)
						st.prevHex = st.HexInput
						st.dirty = true
						emitChange(col, false)
					}
				}
				if submitted && inputValid {
					emitCommit(HexString(st.CurrentColor(), opts.ShowAlpha), st.CurrentColor(), opts.ShowApply || opts.CloseOnSwatch)
				}
			}

			if opts.ShowApply {
				canApply := inputValid
				if !canApply && st.dirty && st.HexInput == "" {
					canApply = true
				}
				applyBtn := ui.PrimaryButton(c.Key(opts.Key+"-apply"), i18n.T("应用", "Apply")).
					KeepFocus().Shrink(0).Disabled(!canApply).FontSize(12).Padding(5, 10).Radius(6)
				if canApply && applyBtn.Clicked() {
					emitCommit(HexString(st.CurrentColor(), opts.ShowAlpha), st.CurrentColor(), true)
				}
			}
		})

		// Preset swatches row.
		if len(opts.Swatches) > 0 {
			ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
				for _, sw := range opts.Swatches {
					s := sw
					swHex := HexString(s.Color, false)
					active := strings.EqualFold(opts.CurrentValue, s.Value) || strings.EqualFold(opts.CurrentValue, swHex)
					tip := s.Label
					if tip == "" {
						tip = swHex
					} else if !strings.Contains(strings.ToUpper(tip), swHex) {
						tip = s.Label + " " + swHex
					}
					btn := ui.Button(c.Key(opts.Key+"-sw-"+s.Value), "").KeepFocus().Shrink(0).
						Label(s.Label).Tooltip(tip).Size(22, 22).Padding(0).Radius(6).
						Background(s.Color).Border(1, ui.RGBA(0, 0, 0, 0.12)).Cursor(ui.CursorPointer)
					if active {
						btn.Center().Children(func() {
							ui.Icon(c, icons.Check).FontSize(14).TextColor(ContrastCheckColor(s.Color))
						})
					}
					if btn.Hovered() {
						btn.Border(1.5, fg)
					}
					if btn.Clicked() {
						st.SetColor(s.Color)
						emitCommit(s.Value, s.Color, opts.CloseOnSwatch)
					}
				}
			})
		}

		if opts.Footer != nil {
			opts.Footer(c)
		}
	})

	if pendingReset {
		st.Reset()
		if opts.OnReset != nil {
			opts.OnReset()
		}
		return
	}
	if pendingChange != nil && opts.OnChange != nil {
		col := *pendingChange
		opts.OnChange(col, HexString(col, opts.ShowAlpha))
	}
	if pendingCommit != nil {
		if pendingCommit.close {
			st.Reset()
		}
		if opts.OnCommit != nil {
			opts.OnCommit(pendingCommit.value, pendingCommit.col, pendingCommit.hex)
		}
	}
}

func parseIntRange(s string, lo, hi int) (int, bool) {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || v < lo || v > hi {
		return 0, false
	}
	return v, true
}

func drawThumb(p *ui.Painter, cx, cy float32, fill ui.Color) {
	const outer = float32(14)
	r := ui.Rect{X: cx - outer*0.5, Y: cy - outer*0.5, W: outer, H: outer}
	rad := outer * 0.5
	p.Shadow(r, rad, 0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.35))
	fill.A = 255
	p.Fill(r, fill, rad)
	p.Stroke(r, ui.RGB(255, 255, 255), rad, 2)
	p.Stroke(ui.Rect{X: r.X - 0.5, Y: r.Y - 0.5, W: r.W + 1, H: r.H + 1}, ui.RGBA(0, 0, 0, 0.25), rad+0.5, 0.8)
}

func drawCheckerboard(p *ui.Painter, r ui.Rect, radius, cell float32) {
	p.Clip(r, radius, func() {
		p.Fill(r, ui.RGB(255, 255, 255), 0)
		light := ui.RGB(214, 219, 226)
		rows := int(math.Ceil(float64(r.H / cell)))
		cols := int(math.Ceil(float64(r.W / cell)))
		for row := 0; row < rows; row++ {
			for col := 0; col < cols; col++ {
				if (row+col)%2 == 0 {
					continue
				}
				p.Fill(ui.Rect{X: r.X + float32(col)*cell, Y: r.Y + float32(row)*cell, W: cell, H: cell}, light, 0)
			}
		}
	})
}
