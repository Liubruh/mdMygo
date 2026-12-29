package colorpicker

import (
	"math"
	"strings"
	"sync"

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

var (
	activeRosetteMu sync.RWMutex
	activeRosette   *RosetteSpec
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
	hasExtras := opts.OnReset != nil || opts.Footer != nil

	t := c.Theme()
	dark := opts.DarkSurface || t.Dark
	bg := ui.Hex("#161719")
	line := ui.RGBA(255, 255, 255, 0.12)
	if !dark {
		bg = t.Surface
		line = t.Border
	}
	if opts.GlassEffect {
		line = liquidglass.HairlineBorder(dark)
	}

	rad := d*0.5 + 10
	if hasExtras {
		rad = 22
	}
	panel.Padding(10).Gap(8).AlignItems(ui.Center)
	if opts.GlassEffect {
		glassTheme := t
		if opts.DarkSurface && !t.Dark {
			cp := *t
			cp.Dark = true
			cp.Surface = ui.Hex("#161719")
			glassTheme = &cp
		}
		liquidglass.ApplyInteractive(c, opts.Key+"-rosette-panel", panel, glassTheme, liquidglass.KindStrong, rad)
	} else {
		panel.Radius(rad).Background(bg).Border(1, line).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.42))
	}

	var pendingReset bool
	curHex := HexString(opts.CurrentColor, false)

	panel.Children(func() {
		wheel := ui.Box(c.Key(opts.Key+"-rosette")).Size(d, d).KeepFocus().Shrink(0).
			Cursor(ui.CursorPointer).Label(i18n.T("花瓣色盘", "Rosette color wheel"))
		if b := wheel.Bounds(); b.W > 1 && b.H > 1 {
			st.rosetteW, st.rosetteH = b.W, b.H
		}
		hoverIdx := st.rosetteHoverPlus1 - 1
		discBg := ui.Hex("#161719")
		if !dark {
			discBg = t.Surface
		}

		wheel.Draw(func(p *ui.Painter, r ui.Rect) {
			cx := r.X + r.W*0.5
			cy := r.Y + r.H*0.5
			outerR := min(r.W, r.H) * 0.5
			ringR := outerR - 4

			if spec.GlowRing {
				for _, g := range []struct {
					pad   float32
					alpha float32
				}{{5, 0.08}, {3, 0.14}, {1.5, 0.22}} {
					gr := ringR + g.pad
					stops := make([]ui.GradientStop, len(rainbowStops))
					for i, s := range rainbowStops {
						stops[i] = ui.GradientStop{Color: s.Color.Alpha(g.alpha), At: s.At}
					}
					p.FillConicGradient(ui.Rect{X: cx - gr, Y: cy - gr, W: gr * 2, H: gr * 2}, ui.ConicGradient{Stops: stops}, gr)
				}
			}

			ringRect := ui.Rect{X: cx - ringR, Y: cy - ringR, W: ringR * 2, H: ringR * 2}
			p.FillConicGradient(ringRect, ui.ConicGradient{Stops: rainbowStops}, ringR)
			innerR := ringR - 2.5
			p.Fill(ui.Rect{X: cx - innerR, Y: cy - innerR, W: innerR * 2, H: innerR * 2}, discBg, innerR)

			petalR := innerR - 4.5
			petals := buildRosettePetals(spec, cx, cy, petalR)

			drawPetal := func(pt rosettePetal, hovered bool) {
				pr := pt.r
				if hovered {
					pr *= 1.16
				}
				rc := ui.Rect{X: pt.cx - pr, Y: pt.cy - pr, W: pr * 2, H: pr * 2}
				if hovered {
					p.Shadow(rc, pr, 0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.45))
				}
				p.Fill(rc, pt.col, pr)
				if hovered {
					p.Stroke(rc, ui.RGB(255, 255, 255), pr, 2)
					return
				}
				if sameRGB(pt.col, opts.CurrentColor) || strings.EqualFold(HexString(pt.col, false), curHex) && opts.CurrentValue != "" {
					p.Stroke(rc, ContrastCheckColor(pt.col), pr, 1.4)
				}
			}

			for i, pt := range petals {
				if i == hoverIdx {
					continue
				}
				drawPetal(pt, false)
			}
			if hoverIdx >= 0 && hoverIdx < len(petals) {
				drawPetal(petals[hoverIdx], true)
			}
		})

		wheel.HandleInput(func(ev ui.InputEvent) bool {
			w, h := st.rosetteW, st.rosetteH
			if w <= 1 || h <= 1 {
				w, h = d, d
			}
			cx, cy := w*0.5, h*0.5
			petalR := min(w, h)*0.5 - 11
			petals := buildRosettePetals(spec, cx, cy, petalR)

			switch ev.Kind {
			case ui.InputPointerMove:
				idx := hitTestRosette(petals, ev.X, ev.Y)
				if st.rosetteHoverPlus1 != idx+1 {
					st.rosetteHoverPlus1 = idx + 1
					return true
				}
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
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
					st.rosetteHoverPlus1 = ((cur + 1 + n) % n) + 1
					return true
				case ui.KeyLeft, ui.KeyUp:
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
