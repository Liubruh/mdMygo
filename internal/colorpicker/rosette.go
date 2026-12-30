package colorpicker

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/egoist/mygo/ui"
)

// RosetteSpec configures a plugin-contributed concentric rosette color wheel.
type RosetteSpec struct {
	PluginID    string
	GlowRing    bool
	Diameter    float32
	OuterRing   []ui.Color
	InnerRing   []ui.Color
	CenterColor ui.Color
}

type rosettePetal struct {
	cx, cy float32
	r      float32
	col    ui.Color
	layer  int
}

type (
	rosetteRingBloomKey  struct{}
	rosetteInnerBloomKey struct{}
	rosetteOuterBloomKey struct{}
	rosetteRingAlphaKey  struct{}
	rosetteRingXKey      struct{}
	rosetteRingYKey      struct{}
	rosetteRingRKey      struct{}
	rosettePetalKey      int
)

const rosetteGlowPad = float32(14)

var (
	activeRosetteMu sync.RWMutex
	activeRosette   *RosetteSpec
	rosetteEnterTr  = ui.ElementTransition{
		Animation:    &ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.07}},
		ExitDuration: 140 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Y: 12, Scale: 0.78, Opacity: 0, Flip: true},
		Exit:         &ui.Motion{Y: 8, Scale: 0.86, Opacity: 0, Flip: true},
	}
)

// SetActiveRosette registers (or clears when nil) the active plugin rosette color picker.
func SetActiveRosette(spec *RosetteSpec) {
	activeRosetteMu.Lock()
	defer activeRosetteMu.Unlock()
	if spec == nil {
		activeRosette = nil
		return
	}
	cp := *spec
	cp.OuterRing = append([]ui.Color(nil), spec.OuterRing...)
	cp.InnerRing = append([]ui.Color(nil), spec.InnerRing...)
	activeRosette = &cp
}

// ActiveRosette returns a copy of the active rosette specification, or nil if disabled.
func ActiveRosette() *RosetteSpec {
	activeRosetteMu.RLock()
	defer activeRosetteMu.RUnlock()
	if activeRosette == nil {
		return nil
	}
	cp := *activeRosette
	cp.OuterRing = append([]ui.Color(nil), activeRosette.OuterRing...)
	cp.InnerRing = append([]ui.Color(nil), activeRosette.InnerRing...)
	return &cp
}

func defaultRosetteOuter() []ui.Color {
	return []ui.Color{
		ui.Hex("#FF5B4A"), ui.Hex("#FF8C2B"), ui.Hex("#FFE135"), ui.Hex("#8BE04E"),
		ui.Hex("#2EC46E"), ui.Hex("#2ED4C6"), ui.Hex("#3B9EFF"), ui.Hex("#4A66F5"),
		ui.Hex("#9B5BF5"), ui.Hex("#E64CE6"), ui.Hex("#FF4F9A"), ui.Hex("#D92B4B"),
	}
}

func defaultRosetteInner() []ui.Color {
	return []ui.Color{
		ui.Hex("#E8E3E1"), ui.Hex("#FFF4BF"), ui.Hex("#D3F9E2"), ui.Hex("#CEF6F4"),
		ui.Hex("#D4E5FF"), ui.Hex("#E8DAFF"), ui.Hex("#FFD6E8"),
	}
}

func normalizeRosetteSpec(spec *RosetteSpec) RosetteSpec {
	out := *spec
	if math.IsNaN(float64(out.Diameter)) || math.IsInf(float64(out.Diameter), 0) || out.Diameter <= 0 {
		out.Diameter = 212
	} else if out.Diameter < 160 {
		out.Diameter = 160
	} else if out.Diameter > 280 {
		out.Diameter = 280
	}
	if len(out.OuterRing) == 0 {
		out.OuterRing = defaultRosetteOuter()
	}
	if len(out.InnerRing) == 0 {
		out.InnerRing = defaultRosetteInner()
	}
	if out.CenterColor.A == 0 {
		out.CenterColor = ui.RGB(255, 255, 255)
	}
	return out
}

func buildRosettePetals(spec RosetteSpec, cx, cy, R float32) []rosettePetal {
	petals := make([]rosettePetal, 0, len(spec.OuterRing)+len(spec.InnerRing)+1)
	addRing := func(colors []ui.Color, dist, rad float32, layer int) {
		n := len(colors)
		for i, col := range colors {
			angle := (-90.0 + 360.0*float64(i)/float64(n)) * math.Pi / 180.0
			petals = append(petals, rosettePetal{
				cx:    cx + dist*float32(math.Cos(angle)),
				cy:    cy + dist*float32(math.Sin(angle)),
				r:     rad,
				col:   col,
				layer: layer,
			})
		}
	}
	addRing(spec.OuterRing, R*0.56, R*0.22, 0)
	addRing(spec.InnerRing, R*0.27, R*0.20, 1)
	petals = append(petals, rosettePetal{cx: cx, cy: cy, r: R * 0.19, col: spec.CenterColor, layer: 2})
	return petals
}

// hitTestRosette returns the topmost petal containing (x, y), or -1 if none matches.
func hitTestRosette(petals []rosettePetal, x, y float32) int {
	for i := len(petals) - 1; i >= 0; i-- {
		p := petals[i]
		dx := x - p.cx
		dy := y - p.cy
		if dx*dx+dy*dy <= p.r*p.r {
			return i
		}
	}
	return -1
}

func sameRGB(a, b ui.Color) bool {
	return a.R == b.R && a.G == b.G && a.B == b.B
}

func renderRosetteContent(c *ui.Context, panel ui.Element, st *State, opts Options, rawSpec *RosetteSpec) {
	spec := normalizeRosetteSpec(rawSpec)
	d := spec.Diameter
	canvasSz := d + rosetteGlowPad*2
	hasExtras := opts.OnReset != nil || opts.Footer != nil

	t := c.Theme()
	dark := opts.DarkSurface || t.Dark
	discBg := ui.Hex("#161719")
	line := ui.RGBA(255, 255, 255, 0.12)
	if !dark {
		discBg = t.Surface
		line = t.Border
	}
	if opts.GlassEffect {
		line = liquidglass.HairlineBorder(dark)
	}

	panel.AlignItems(ui.Center).Transition(rosetteEnterTr)
	if hasExtras {
		panel.Padding(6, 10, 10, 10).Gap(6)
		if opts.GlassEffect {
			glassTheme := t
			if opts.DarkSurface && !t.Dark {
				cp := *t
				cp.Dark = true
				cp.Surface = ui.Hex("#161719")
				glassTheme = &cp
			}
			liquidglass.ApplyInteractive(c, opts.Key+"-rosette-panel", panel, glassTheme, liquidglass.KindStrong, 24)
		} else {
			panel.Radius(24).Background(discBg).Border(1, line).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.42))
		}
	} else {
		panel.Padding(0).Background(ui.Transparent).Border(0, ui.Transparent)
	}

	var pendingReset bool
	curHex := HexString(opts.CurrentColor, false)

	panel.Children(func() {
		wheel := ui.Box(c.Key(opts.Key+"-rosette")).Size(canvasSz, canvasSz).Focusable().KeepFocus().Shrink(0).
			Cursor(ui.CursorPointer).Label(i18n.T("花瓣色盘", "Rosette color wheel"))
		if b := wheel.Bounds(); b.W > 1 && b.H > 1 {
			st.rosetteW, st.rosetteH = b.W, b.H
		}
		if !wheel.Hovered() && !st.rosetteKeyNav && st.rosetteHoverPlus1 != 0 {
			st.rosetteHoverPlus1 = 0
		}

		// Prime bloom springs once per open so petals unfurl radially from center.
		if !st.rosetteAnimArmed {
			wheel.Jump(rosetteRingBloomKey{}, 0)
			wheel.Jump(rosetteInnerBloomKey{}, 0)
			wheel.Jump(rosetteOuterBloomKey{}, 0)
			wheel.Jump(rosetteRingAlphaKey{}, 0)
			st.rosetteAnimArmed = true
		}

		ringBloom := wheel.Spring(rosetteRingBloomKey{}, 1, ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.05})
		innerBloom := wheel.Spring(rosetteInnerBloomKey{}, 1, ui.SpringOptions{Duration: 290 * time.Millisecond, Bounce: 0.08})
		outerBloom := wheel.Spring(rosetteOuterBloomKey{}, 1, ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.10})

		restW, restH := st.rosetteW, st.rosetteH
		if restW <= 1 || restH <= 1 {
			restW, restH = canvasSz, canvasSz
		}
		restCX, restCY := restW*0.5, restH*0.5
		restRingR := d*0.5 - 2
		restPetalR := restRingR - 7
		restPetals := buildRosettePetals(spec, restCX, restCY, restPetalR)

		hoverIdx := st.rosetteHoverPlus1 - 1
		hoverT := make([]float32, len(restPetals))
		for i := range restPetals {
			target := float32(0)
			if i == hoverIdx {
				target = 1
			}
			hoverT[i] = wheel.Spring(rosettePetalKey(i), target, ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.16})
		}

		// Compute local relative offsets/radii for draw + gliding white selection ring.
		dxOff := make([]float32, len(restPetals))
		dyOff := make([]float32, len(restPetals))
		scaledR := make([]float32, len(restPetals))
		for i, pt := range restPetals {
			bloom := innerBloom
			switch pt.layer {
			case 0:
				bloom = outerBloom
			case 2:
				bloom = ringBloom
			}
			if bloom < 0 {
				bloom = 0
			}
			dxOff[i] = (pt.cx - restCX) * bloom
			dyOff[i] = (pt.cy - restCY) * bloom
			scaledR[i] = pt.r * (0.35 + 0.65*bloom) * (1 + 0.18*hoverT[i])
		}

		// Subtle neighbor yield when a petal is hovered.
		if hoverIdx >= 0 && hoverIdx < len(restPetals) && hoverT[hoverIdx] > 0.01 {
			hp := restPetals[hoverIdx]
			hStrength := hoverT[hoverIdx]
			for i, pt := range restPetals {
				if i == hoverIdx {
					continue
				}
				vx := pt.cx - hp.cx
				vy := pt.cy - hp.cy
				dist := float32(math.Hypot(float64(vx), float64(vy)))
				maxDist := pt.r * 2.6
				if dist > 1e-3 && dist < maxDist {
					falloff := 1 - dist/maxDist
					push := 1.8 * hStrength * falloff
					dxOff[i] += vx / dist * push
					dyOff[i] += vy / dist * push
				}
			}
		}

		ringTargetAlpha := float32(0)
		if hoverIdx >= 0 && hoverIdx < len(restPetals) {
			ringTargetAlpha = 1
		}
		ringAlpha := wheel.Spring(rosetteRingAlphaKey{}, ringTargetAlpha, ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0})
		var ringOffX, ringOffY, ringRad float32
		if hoverIdx >= 0 && hoverIdx < len(restPetals) {
			tx, ty, tr := dxOff[hoverIdx], dyOff[hoverIdx], scaledR[hoverIdx]
			if ringAlpha < 0.05 {
				ringOffX = wheel.Jump(rosetteRingXKey{}, tx)
				ringOffY = wheel.Jump(rosetteRingYKey{}, ty)
				ringRad = wheel.Jump(rosetteRingRKey{}, tr)
			} else {
				ringOpt := ui.SpringOptions{Duration: 190 * time.Millisecond, Bounce: 0.08}
				ringOffX = wheel.Spring(rosetteRingXKey{}, tx, ringOpt)
				ringOffY = wheel.Spring(rosetteRingYKey{}, ty, ringOpt)
				ringRad = wheel.Spring(rosetteRingRKey{}, tr, ringOpt)
			}
		} else {
			ringOpt := ui.SpringOptions{Duration: 190 * time.Millisecond, Bounce: 0.08}
			ringOffX = wheel.Spring(rosetteRingXKey{}, 0, ringOpt)
			ringOffY = wheel.Spring(rosetteRingYKey{}, 0, ringOpt)
			ringRad = wheel.Spring(rosetteRingRKey{}, 0, ringOpt)
		}

		order := make([]int, len(restPetals))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool {
			ia, ib := order[a], order[b]
			ea := hoverT[ia] > 0.01
			eb := hoverT[ib] > 0.01
			if ea != eb {
				return !ea
			}
			if ea && eb {
				return hoverT[ia] < hoverT[ib]
			}
			return restPetals[ia].layer < restPetals[ib].layer
		})

		hasActiveValue := opts.CurrentValue != ""

		wheel.Draw(func(p *ui.Painter, r ui.Rect) {
			cx := r.X + r.W*0.5
			cy := r.Y + r.H*0.5
			ringScale := max(float32(0.01), ringBloom)
			ringR := restRingR * (0.45 + 0.55*ringScale)

			if spec.GlowRing {
				glowLayers := []struct {
					pad   float32
					alpha float32
				}{
					{12, 0.025},
					{9, 0.045},
					{6.5, 0.075},
					{4.5, 0.11},
					{2.5, 0.16},
					{1.0, 0.22},
				}
				fade := clamp01(ringBloom * 1.15)
				for _, g := range glowLayers {
					gr := ringR + g.pad*fade
					stops := make([]ui.GradientStop, len(rainbowStops))
					for i, s := range rainbowStops {
						stops[i] = ui.GradientStop{Color: s.Color.Alpha(g.alpha * fade), At: s.At}
					}
					p.FillConicGradient(ui.Rect{X: cx - gr, Y: cy - gr, W: gr * 2, H: gr * 2}, ui.ConicGradient{Stops: stops}, gr)
				}
			}

			ringRect := ui.Rect{X: cx - ringR, Y: cy - ringR, W: ringR * 2, H: ringR * 2}
			p.FillConicGradient(ringRect, ui.ConicGradient{Stops: rainbowStops}, ringR)
			innerR := max(float32(1), ringR-2.5)
			p.Fill(ui.Rect{X: cx - innerR, Y: cy - innerR, W: innerR * 2, H: innerR * 2}, discBg, innerR)

			// Soft iridescent center bloom dissolves as distinct petals sharpen.
			if haze := max(float32(0), 1-outerBloom) * 0.40; haze > 0.01 {
				hr := innerR * 0.85
				stops := make([]ui.GradientStop, len(rainbowStops))
				for i, s := range rainbowStops {
					stops[i] = ui.GradientStop{Color: s.Color.Alpha(haze), At: s.At}
				}
				p.FillConicGradient(ui.Rect{X: cx - hr, Y: cy - hr, W: hr * 2, H: hr * 2}, ui.ConicGradient{Stops: stops}, hr)
			}

			for _, idx := range order {
				pt := restPetals[idx]
				pr := max(float32(0.5), scaledR[idx])
				px := cx + dxOff[idx]
				py := cy + dyOff[idx]
				rc := ui.Rect{X: px - pr, Y: py - pr, W: pr * 2, H: pr * 2}
				ht := hoverT[idx]
				if ht > 0.01 {
					p.Shadow(rc, pr, 0, 2*ht, 2+8*ht, 0, ui.RGBA(0, 0, 0, 0.42*ht))
				}
				p.Fill(rc, pt.col, pr)
				if ht < 0.25 && (sameRGB(pt.col, opts.CurrentColor) || (hasActiveValue && strings.EqualFold(HexString(pt.col, false), curHex))) {
					p.Stroke(rc, ContrastCheckColor(pt.col), pr, 1.4)
				}
			}

			if ringAlpha > 0.02 && ringRad > 1 {
				rx := cx + ringOffX
				ry := cy + ringOffY
				rc := ui.Rect{X: rx - ringRad, Y: ry - ringRad, W: ringRad * 2, H: ringRad * 2}
				p.Stroke(rc, ui.RGBA(255, 255, 255, clamp01(ringAlpha)), ringRad, 2)
			}
		})

		wheel.HandleInput(func(ev ui.InputEvent) bool {
			w, h := st.rosetteW, st.rosetteH
			if w <= 1 || h <= 1 {
				w, h = canvasSz, canvasSz
			}
			cx, cy := w*0.5, h*0.5
			petals := buildRosettePetals(spec, cx, cy, d*0.5-9)

			switch ev.Kind {
			case ui.InputPointerMove:
				st.rosetteKeyNav = false
				idx := hitTestRosette(petals, ev.X, ev.Y)
				if st.rosetteHoverPlus1 != idx+1 {
					st.rosetteHoverPlus1 = idx + 1
					return true
				}
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				st.rosetteKeyNav = false
				if idx := hitTestRosette(petals, ev.X, ev.Y); idx >= 0 {
					st.rosetteHoverPlus1 = idx + 1
					return true
				}
			case ui.InputPointerUp:
				if ev.Button != 0 || ev.Canceled {
					return false
				}
				idx := hitTestRosette(petals, ev.X, ev.Y)
				if idx < 0 {
					return false
				}
				col := petals[idx].col
				hex := HexString(col, false)
				st.SetColor(col)
				if opts.OnChange != nil {
					opts.OnChange(col, hex)
				}
				st.Reset()
				if opts.OnCommit != nil {
					opts.OnCommit(hex, col, hex)
				}
				return true
			case ui.InputKeyDown:
				n := len(petals)
				if n == 0 {
					return false
				}
				cur := st.rosetteHoverPlus1 - 1
				switch ev.Key {
				case ui.KeyRight, ui.KeyDown:
					st.rosetteKeyNav = true
					st.rosetteHoverPlus1 = ((cur + 1 + n) % n) + 1
					return true
				case ui.KeyLeft, ui.KeyUp:
					st.rosetteKeyNav = true
					if cur < 0 {
						cur = 0
					}
					st.rosetteHoverPlus1 = ((cur - 1 + n) % n) + 1
					return true
				case ui.KeyEnter, ui.KeySpace:
					if cur < 0 || cur >= n {
						cur = n - 1
					}
					col := petals[cur].col
					hex := HexString(col, false)
					st.SetColor(col)
					if opts.OnChange != nil {
						opts.OnChange(col, hex)
					}
					st.Reset()
					if opts.OnCommit != nil {
						opts.OnCommit(hex, col, hex)
					}
					return true
				}
			}
			return false
		})

		if opts.OnReset != nil {
			rl := opts.ResetLabel
			if rl == "" {
				rl = i18n.T("恢复默认色", "Reset Color")
			}
			rb := ui.Button(c.Key(opts.Key+"-rosette-reset"), rl).KeepFocus().Shrink(0).
				Padding(3, 10).FontSize(11).Radius(999).TextColor(t.Accent).
				Background(ui.Transparent).Border(1, line).Cursor(ui.CursorPointer)
			if rb.Hovered() {
				rb.Background(t.Accent.Alpha(0.14))
			}
			if rb.Clicked() {
				pendingReset = true
			}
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
	}
}
