package notepopover

import (
	"strings"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/egoist/mygo/ui"
)

const (
	defaultMinW float32 = 340
	defaultW    float32 = 360
	defaultMaxW float32 = 760
	minBodyH    float32 = 84
)

// State stores anchor sizing, scroll offset, and interactive resize state for a floating note popover.
type State struct {
	W          float32
	BodyH      float32
	LastBodyH  float32
	JustOpened bool
	Scroll     ui.ScrollState

	resizeMode  string
	dragStartW  float32
	dragStartH  float32
	dragAccumX  float32
	dragAccumY  float32
	dragLockedY float32
}

// BodyGeometry reports resolved height constraints for the popover's scrollable body region.
type BodyGeometry struct {
	FixedBodyH float32
	ScrollMaxH float32
	MinBodyH   float32
	MaxBodyH   float32
}

// Options configures a shared floating note popover rendered for either Markdown or PDF annotations.
type Options struct {
	Key             string
	AnchorX         float32
	AnchorY         float32
	AnchorBottomY   float32
	ViewW           float32
	ViewH           float32
	MinTop          float32
	GlassEffect     bool
	DarkSurface     bool
	Editing         bool
	HasBody         bool
	SuppressDismiss bool
	OnDismiss       func()
	RenderHeader    func(c *ui.Context, line, fg, idle, hoverBg ui.Color) bool
	RenderBody      func(c *ui.Context, geo BodyGeometry, line, fg, idle, hoverBg ui.Color)
}

// MarkOpened prevents the opening pointer press from immediately triggering PressedOutside dismissal.
func (s *State) MarkOpened() {
	if s == nil {
		return
	}
	s.JustOpened = true
}

// Reset clears transient open and drag state when closing a popover while keeping user-resized dimensions.
func (s *State) Reset() {
	if s == nil {
		return
	}
	s.JustOpened = false
	s.Scroll.X = 0
	s.Scroll.Y = 0
	s.Scroll.MaxX = 0
	s.Scroll.MaxY = 0
	s.resizeMode = ""
	s.dragAccumX = 0
	s.dragAccumY = 0
}

// ResetSize restores the popover width and body height to defaults.
func (s *State) ResetSize() {
	if s == nil {
		return
	}
	s.W = 0
	s.BodyH = 0
	s.resizeMode = ""
	s.dragAccumX = 0
	s.dragAccumY = 0
}

// EffectiveWidth returns the clamped popover width for the given viewport width.
func (s *State) EffectiveWidth(viewW float32) float32 {
	maxPopW := max(float32(220), min(defaultMaxW, viewW-24))
	minPopW := min(defaultMinW, maxPopW)
	defW := min(defaultW, maxPopW)
	if s == nil || s.W <= 0 {
		return max(minPopW, defW)
	}
	return max(minPopW, min(maxPopW, s.W))
}

// IsResizing reports whether the user is actively dragging a resize edge or corner grip.
func (s *State) IsResizing() bool {
	return s != nil && s.resizeMode != ""
}

// AssembleBody joins non-empty prefix, draft, and suffix blocks with blank lines.
func AssembleBody(prefix, draft, suffix string) string {
	var parts []string
	for _, seg := range []string{prefix, strings.ReplaceAll(draft, "\r\n", "\n"), suffix} {
		if t := strings.TrimSpace(seg); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

// Render draws a floating note popover shell with auto-flip anchoring, wheel scroll isolation,
// liquid glass or solid chrome, PressedOutside dismissal, and 3-way resize handles.
func Render(c *ui.Context, st *State, opts Options) {
	if st == nil {
		return
	}
	t := c.Theme()
	darkSurface := opts.DarkSurface || t.Dark
	popBg := t.Background
	line := t.Border
	fg := t.Text
	idle := t.TextMuted
	hoverBg := ui.RGBA(15, 23, 42, 0.06)
	shadowCol := ui.RGBA(15, 23, 42, 0.14)
	if darkSurface {
		popBg = t.Surface
		if !t.Dark {
			popBg = ui.Hex("#1E222A")
			line = ui.RGBA(255, 255, 255, 0.16)
			fg = ui.Hex("#EEF2F8")
			idle = ui.Hex("#B8C1D1")
		}
		hoverBg = ui.RGBA(255, 255, 255, 0.08)
		shadowCol = ui.RGBA(0, 0, 0, 0.50)
	}

	viewW := opts.ViewW
	if viewW <= 0 {
		viewW = 900
	}
	viewH := opts.ViewH
	if viewH <= 0 {
		viewH = 700
	}
	minTop := opts.MinTop
	if minTop <= 0 {
		minTop = 12
	}

	maxPopW := max(float32(220), min(defaultMaxW, viewW-24))
	minPopW := min(defaultMinW, maxPopW)
	popW := st.EffectiveWidth(viewW)

	maxBodyH := max(float32(160), viewH-110)
	var fixedBodyH float32
	scrollMaxH := float32(220)
	if st.BodyH > 0 {
		fixedBodyH = max(minBodyH, min(maxBodyH, st.BodyH))
		scrollMaxH = fixedBodyH
	}
	geo := BodyGeometry{
		FixedBodyH: fixedBodyH,
		ScrollMaxH: scrollMaxH,
		MinBodyH:   minBodyH,
		MaxBodyH:   maxBodyH,
	}

	estH := float32(76)
	if fixedBodyH > 0 {
		estH = fixedBodyH + 56
	} else if opts.Editing {
		estH = 196
	} else if opts.HasBody {
		estH = 150
	}

	anchorBottom := opts.AnchorBottomY
	if anchorBottom <= opts.AnchorY {
		anchorBottom = opts.AnchorY + 14
	}
	defW := min(defaultW, maxPopW)
	px := max(12, min(max(12, viewW-popW-12), opts.AnchorX-defW*0.5))
	var py float32
	if st.resizeMode != "" {
		py = max(minTop, min(st.dragLockedY, viewH-estH-14))
	} else {
		py = anchorBottom + 6
		if py+min(estH, 240) > viewH-14 && opts.AnchorY-10-min(estH, 240) >= minTop {
			py = max(minTop, opts.AnchorY-estH-6)
		} else if py+estH > viewH-14 {
			py = max(minTop, viewH-estH-14)
		}
	}

	popCard := ui.Column(c.Key(opts.Key)).Absolute().Left(px).Top(py).Width(popW)
	if opts.GlassEffect {
		glassTheme := t
		if darkSurface && !t.Dark {
			cp := *t
			cp.Dark = true
			cp.Surface = ui.Hex("#1E222A")
			glassTheme = &cp
		}
		liquidglass.ApplyInteractive(c, opts.Key, popCard, glassTheme, liquidglass.KindStrong, 12)
	} else {
		popCard.Radius(12).Background(popBg).Border(1, line).Shadow(0, 8, 26, 0, shadowCol)
	}

	// Drive the popover's tracked ScrollState directly because mygo runs HandleInput
	// along the hit chain before ui.Scroll containers process wheel events.
	popCard.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
			return false
		}
		dx, dy := ev.DX, ev.DY
		if (ev.Mods&ui.Shift) != 0 && dx == 0 {
			dx, dy = dy, 0
		}
		if dy == 0 && dx != 0 && st.Scroll.MaxX <= 0 {
			return false
		}
		nextX, nextY := st.Scroll.X, st.Scroll.Y
		if dy != 0 {
			if st.Scroll.MaxY > 0 {
				nextY = max(0, min(st.Scroll.MaxY, st.Scroll.Y+dy))
			} else {
				nextY = 0
			}
		}
		if dx != 0 && st.Scroll.MaxX > 0 {
			nextX = max(0, min(st.Scroll.MaxX, st.Scroll.X+dx))
		}
		if nextX != st.Scroll.X || nextY != st.Scroll.Y {
			st.Scroll.X = nextX
			st.Scroll.Y = nextY
			c.AnimationFrame()
		}
		return true
	})

	if !st.JustOpened && !opts.SuppressDismiss && st.resizeMode == "" && popCard.PressedOutside() {
		if opts.OnDismiss != nil {
			opts.OnDismiss()
		}
		return
	}
	st.JustOpened = false

	popCard.Children(func() {
		if opts.RenderHeader != nil && opts.RenderHeader(c, line, fg, idle, hoverBg) {
			return
		}
		if opts.RenderBody != nil {
			opts.RenderBody(c, geo, line, fg, idle, hoverBg)
		}

		handleResize := func(el ui.Element, mode string) {
			if el.DoubleClicked() {
				st.ResetSize()
				c.AnimationFrame()
				return
			}
			dx, dy, held := el.Dragged()
			if held {
				if st.resizeMode != mode {
					st.resizeMode = mode
					st.dragStartW = popW
					startH := fixedBodyH
					if startH <= 0 {
						startH = st.LastBodyH
					}
					if startH <= 0 {
						startH = max(minBodyH, estH-56)
					}
					st.dragStartH = max(minBodyH, min(maxBodyH, startH))
					st.dragAccumX = 0
					st.dragAccumY = 0
					st.dragLockedY = py
				}
				if dx != 0 || dy != 0 {
					st.dragAccumX += dx
					st.dragAccumY += dy
					if mode == "e" || mode == "se" {
						st.W = max(minPopW, min(maxPopW, st.dragStartW+st.dragAccumX))
					}
					if mode == "s" || mode == "se" {
						st.BodyH = max(minBodyH, min(maxBodyH, st.dragStartH+st.dragAccumY))
					}
					c.AnimationFrame()
				}
			} else if st.resizeMode == mode {
				st.resizeMode = ""
				st.dragAccumX = 0
				st.dragAccumY = 0
			}
		}

		edgeRight := ui.Box(c.Key(opts.Key + "-resize-e")).Absolute().Right(0).Top(34).Bottom(14).Width(6).
			KeepFocus().Cursor(ui.CursorResizeEW)
		handleResize(edgeRight, "e")

		edgeBottom := ui.Box(c.Key(opts.Key + "-resize-s")).Absolute().Left(8).Right(14).Bottom(0).Height(6).
			KeepFocus().Cursor(ui.CursorResizeNS)
		handleResize(edgeBottom, "s")

		cornerGrip := ui.Box(c.Key(opts.Key+"-resize-se")).Absolute().Right(1).Bottom(1).Size(16, 16).
			Center().KeepFocus().Cursor(ui.CursorResizeNWSE).
			Label(i18n.T("拖动调整批注框大小", "Resize note box")).
			Tooltip(i18n.T("拖动调整批注框大小（双击恢复默认）", "Drag to resize note box (double-click to reset)"))
		gripCol := t.TextMuted.Alpha(0.45)
		if cornerGrip.Hovered() || st.resizeMode == "se" {
			gripCol = t.Accent
		}
		cornerGrip.Children(func() {
			ui.Icon(c, icons.ResizeCorner).FontSize(12).TextColor(gripCol)
		})
		handleResize(cornerGrip, "se")
	})
}
