// Package liquidglass provides genuine physical Liquid Glass GPU shaders,
// Windows DWM Acrylic / macOS Vibrancy drawer helpers, and interactive cursor-tracking
// optical chrome for mdMygo.
//
// Design philosophy (Apple macOS 26 / iOS 26 Liquid Glass & liquidglass.onemorethink.dev):
//   - Outer window frame & perimeter drawers let the user's real OS backdrop (Windows 11
//     Acrylic / macOS Vibrancy) bleed through without fake wallpaper blobs.
//   - Floating capsules over the live scrolling document run a crystal-clear, low-blur,
//     convex-magnifying Snell lens shader with RGB chromatic prism dispersion, subtle
//     refractive rim absorption depth (visible even on pure white paper), real-time
//     cursor-tracking specular caustic light, and elastic hover/press spring physics.
package liquidglass

import (
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Kind selects the optical preset for a Liquid Glass surface.
type Kind uint8

const (
	// KindDrawer is a translucent side panel fallback when OS vibrancy is unavailable.
	KindDrawer Kind = iota
	// KindCapsule is a crystal-clear convex Liquid Glass floating pill/capsule over document content.
	KindCapsule
	// KindStrong is a higher-clarity optical overlay (command palette, find bar, toasts, popovers).
	KindStrong
)

// headlessFastFill avoids running the slow per-pixel CPU Kage interpreter inside
// multi-frame headless integration tests, while production GPU binaries and
// internal/liquidglass tests always execute the full refractive shader.
var headlessFastFill atomic.Bool

// SetHeadlessFastFill toggles the headless test fast-fill path in a race-free way.
func SetHeadlessFastFill(v bool) {
	headlessFastFill.Store(v)
}

// IsHeadlessFastFill reports whether headless fast-fill mode is enabled.
func IsHeadlessFastFill() bool {
	return headlessFastFill.Load()
}

// Surface implements ui.Material using our custom refractive Liquid Glass GPU fragment shader.
type Surface struct {
	Kind       Kind
	Dark       bool
	Tint       ui.Color
	Radius     float32
	FallbackBg ui.Color

	// Interactive pointer & spring animation state.
	Hover      float32
	Press      float32
	PointerX   float32
	PointerY   float32
	HasPointer bool
}

type lgHoverKey struct{}
type lgPressKey struct{}

type pointerState struct {
	x, y     float32
	hasPos   bool
	pressed  bool
	lastSeen time.Time
}

var (
	pointerMu  sync.Mutex
	pointerMap = make(map[string]*pointerState, 32)
)

func scopedPointerKey(c *ui.Context, key string) string {
	if key == "" {
		return ""
	}
	if c == nil {
		return key
	}
	return fmt.Sprintf("%p:%s", c, key)
}

func prunePointerMapLocked(now time.Time) {
	if len(pointerMap) <= 128 {
		return
	}
	for k, st := range pointerMap {
		if st == nil || now.Sub(st.lastSeen) > 30*time.Second {
			delete(pointerMap, k)
		}
	}
	if len(pointerMap) > 256 {
		target := len(pointerMap) / 2
		for k := range pointerMap {
			delete(pointerMap, k)
			if len(pointerMap) <= target {
				break
			}
		}
	}
}

func pointerSnapshot(key string) (x, y float32, hasPos, pressed bool) {
	if key == "" {
		return 0, 0, false, false
	}
	pointerMu.Lock()
	st := pointerMap[key]
	if st != nil {
		st.lastSeen = time.Now()
		x, y, hasPos, pressed = st.x, st.y, st.hasPos, st.pressed
	}
	pointerMu.Unlock()
	return
}

func updatePointerPos(key string, x, y float32) {
	if key == "" {
		return
	}
	now := time.Now()
	pointerMu.Lock()
	st := pointerMap[key]
	if st == nil {
		prunePointerMapLocked(now)
		st = &pointerState{}
		pointerMap[key] = st
	}
	st.x = x
	st.y = y
	st.hasPos = true
	st.lastSeen = now
	pointerMu.Unlock()
}

func updatePointerPress(key string, down bool) {
	if key == "" {
		return
	}
	now := time.Now()
	pointerMu.Lock()
	st := pointerMap[key]
	if st == nil {
		if !down {
			pointerMu.Unlock()
			return
		}
		prunePointerMapLocked(now)
		st = &pointerState{}
		pointerMap[key] = st
	}
	st.pressed = down
	st.lastSeen = now
	pointerMu.Unlock()
}

var glassShader = shader.MustCompile(`package main

var Radius float
var Bezel float
var Refraction float
var Magnify float
var Dispersion float
var EdgeDark float
var Rim float
var RimWidth float
var Sheen float
var Saturation float
var Tint vec4
var FallbackBg vec3
var Light vec2
var Pointer vec2
var Hover float
var Press float

func sdRoundBox(p vec2, size vec2, r float) float {
	h := size * 0.5
	rad := min(r, min(h.x, h.y))
	q := abs(p-h) - (h - vec2(rad, rad))
	return length(max(q, vec2(0, 0))) + min(max(q.x, q.y), 0.0) - rad
}

func normalAt(p vec2, size vec2, r float) vec2 {
	e := 1.0 / max(pixelScale(), 0.5)
	nx := sdRoundBox(p+vec2(e, 0), size, r) - sdRoundBox(p-vec2(e, 0), size, r)
	ny := sdRoundBox(p+vec2(0, e), size, r) - sdRoundBox(p-vec2(0, e), size, r)
	n := vec2(nx, ny)
	l := length(n)
	if l < 0.00001 {
		return vec2(0, -1)
	}
	return n / l
}

// lensProfile computes Apple squircle Snell refraction magnitude inside the curved bezel (IOR = 1.5).
func lensProfile(t float, bezel float) float {
	if bezel <= 0.0 || t >= bezel {
		return 0.0
	}
	u := 1.0 - max(t, 0.0)/bezel
	v := max(1.0-u*u*u*u, 0.0)
	a := sqrt(v * sqrt(v))
	b := u * u * u
	n := max(sqrt(a*a+b*b), 0.0001)
	s := b / n
	c := a / n
	st := min(s/1.5, 0.99)
	ct := sqrt(max(1.0-st*st, 0.0))
	return (s*ct - c*st) / max(c*ct+s*st, 0.001) / 1.118034
}

func Fragment(dst vec4, pos vec2) vec4 {
	size := rectSize()
	d := sdRoundBox(pos, size, Radius)
	a := clamp(0.5-d*pixelScale(), 0.0, 1.0)
	if a <= 0.0 {
		return vec4(0, 0, 0, 0)
	}
	t := max(-d, 0.0)
	n := vec2(0, -1)
	if t < Bezel || t < 5.0*RimWidth {
		n = normalAt(pos, size, Radius)
	}

	// Convex dome magnification toward capsule center + strong Snell bezel refraction & RGB prism dispersion.
	center := size * 0.5
	baseQ := center + (pos-center)*(1.0-Magnify)
	var col vec3
	if t < Bezel && Bezel > 0.0 {
		disp := Refraction * lensProfile(t, Bezel)
		qR := baseQ - n*(disp*(1.0-Dispersion))
		qG := baseQ - n*disp
		qB := baseQ - n*(disp*(1.0+Dispersion))
		bdR := backdropSample(qR)
		bdG := backdropSample(qG)
		bdB := backdropSample(qB)
		col = vec3(
			bdR.r+FallbackBg.r*(1.0-bdR.a),
			bdG.g+FallbackBg.g*(1.0-bdG.a),
			bdB.b+FallbackBg.b*(1.0-bdB.a),
		)
	} else {
		bd := backdropSample(baseQ)
		col = bd.rgb + FallbackBg*(1.0-bd.a)
	}

	// Preserve highlight/dark readability without crushing contrast; gently boost backdrop saturation.
	luma := 0.2126*col.r + 0.7152*col.g + 0.0722*col.b
	col = clamp(vec3(luma, luma, luma)+(col-vec3(luma, luma, luma))*Saturation, vec3(0, 0, 0), vec3(1, 1, 1))
	col = mix(col, Tint.rgb, Tint.a)

	// Physical curved meniscus absorption trough inside the rim so glass depth reads cleanly even over pure white paper.
	if EdgeDark > 0.0 && t < Bezel {
		uTrough := (t - RimWidth*2.1) / max(RimWidth*2.0, 1.0)
		trough := EdgeDark * exp(-uTrough*uTrough)
		col = col*(1.0-trough) + vec3(0.06, 0.10, 0.18)*(trough*0.35)
	}

	// Gentle top-to-bottom liquid surface sheen across the glass face.
	vy := clamp(pos.y/max(size.y, 1.0), 0.0, 1.0)
	col = col + (vec3(1, 1, 1)-col)*(Sheen*pow(1.0-vy, 2.4))

	// Cursor-tracking radial liquid caustic shimmer across the glass lens.
	pDist := length(pos-Pointer) / max(min(size.x, size.y)*1.7, 36.0)
	if Hover > 0.01 {
		caustic := Hover * (0.16 + 0.10*Press) * exp(-pDist*pDist*2.6)
		col = clamp(col+(vec3(1, 1, 1)-col)*caustic, vec3(0, 0, 0), vec3(1, 1, 1))
	}

	// Dual-lobe diagonal Fresnel specular rim + pointer-proximity moving edge glint.
	if Rim > 0.0 && t < 4.5*RimWidth {
		r := t / max(RimWidth, 0.5)
		dir := dot(-n, Light)
		primary := max(dir, 0.0)
		bounce := max(-dir, 0.0) * 0.42
		rimProx := Hover * 0.65 * exp(-pDist*pDist*1.6)
		spec := Rim * (1.0 + 0.35*Hover + rimProx) * exp(-r*r) * (0.28 + primary + bounce)
		col = clamp(col+(vec3(1, 1, 1)-col)*min(spec, 0.94), vec3(0, 0, 0), vec3(1, 1, 1))
	}
	return vec4(col.x*a, col.y*a, col.z*a, a)
}
`)

// NewSurface creates a Liquid Glass ui.Material configured for the given theme and kind.
func NewSurface(t *ui.Theme, kind Kind, radius float32) Surface {
	dark := t != nil && t.Dark
	var tint, fallback ui.Color
	if t != nil {
		fallback = t.Surface
		switch kind {
		case KindDrawer:
			if dark {
				tint = t.Surface.Alpha(0.55)
			} else {
				tint = t.Surface.Mix(ui.RGB(255, 255, 255), 0.65).Alpha(0.45)
			}
		case KindCapsule:
			if dark {
				tint = ui.RGBA(20, 26, 38, 0.26)
			} else {
				tint = ui.RGBA(255, 255, 255, 0.14)
			}
		case KindStrong:
			if dark {
				tint = t.Surface.Alpha(0.62)
			} else {
				tint = t.Surface.Mix(ui.RGB(255, 255, 255), 0.70).Alpha(0.52)
			}
		}
	} else {
		fallback = ui.RGB(246, 248, 252)
		tint = ui.RGBA(255, 255, 255, 0.14)
	}
	return Surface{
		Kind:       kind,
		Dark:       dark,
		Tint:       tint,
		Radius:     radius,
		FallbackBg: fallback,
	}
}

// String describes the material for UI debugging and accessibility trees.
func (s Surface) String() string {
	return fmt.Sprintf("liquidglass(kind=%d, dark=%v)", s.Kind, s.Dark)
}

// PaintMaterial renders the refractive Liquid Glass surface into box.
func (s Surface) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	if box.W <= 0 || box.H <= 0 {
		return
	}
	r := s.Radius
	if radii[0] > 0 {
		r = radii[0]
	}
	var dx, dy float32
	if s.Press > 0.001 {
		dx = 1.6 * s.Press
		dy = 0.7 * s.Press
		box = ui.Rect{X: box.X - dx, Y: box.Y - dy, W: box.W + 2*dx, H: box.H + 2*dy}
		if r > 0 {
			r += dy
		}
	}
	maxR := float32(math.Min(float64(box.W), float64(box.H))) * 0.5
	if r > maxR {
		r = maxR
	}
	fastFill := IsHeadlessFastFill()
	if p.Preferences().ReduceTransparency || fastFill {
		fb := s.FallbackBg
		if fastFill && s.Tint.A > 0 {
			fb = s.Tint
		} else if fb.A == 0 {
			fb = p.Theme().Surface
		}
		p.FillRadii(box, [4]float32{r, r, r, r}, fb)
		return
	}

	minSide := min(box.W, box.H)
	var blur, bezel, refraction, magnify, dispersion, edgeDark, rim, rimWidth, sheen, saturation float32
	switch s.Kind {
	case KindDrawer:
		blur = 5.0
		bezel = min(22, minSide*0.45)
		refraction = 22
		magnify = 0.015
		dispersion = 0.16
		rimWidth = 1.5
		if s.Dark {
			edgeDark = 0.12
			rim = 0.36
			sheen = 0.04
			saturation = 1.40
		} else {
			edgeDark = 0.06
			rim = 0.52
			sheen = 0.06
			saturation = 1.30
		}
	case KindStrong:
		blur = 3.8
		bezel = min(18, minSide*0.45)
		refraction = 24
		magnify = 0.025
		dispersion = 0.20
		rimWidth = 1.5
		if s.Dark {
			edgeDark = 0.14
			rim = 0.38
			sheen = 0.04
			saturation = 1.40
		} else {
			edgeDark = 0.065
			rim = 0.56
			sheen = 0.06
			saturation = 1.30
		}
	default: // KindCapsule
		blur = 1.5
		bezel = min(15, minSide*0.48)
		refraction = 34
		magnify = 0.045
		dispersion = 0.30
		rimWidth = 1.5
		if s.Dark {
			edgeDark = 0.18
			rim = 0.46
			sheen = 0.05
			saturation = 1.48
		} else {
			edgeDark = 0.09
			rim = 0.68
			sheen = 0.07
			saturation = 1.38
		}
	}
	if s.Press > 0.001 {
		refraction *= 1.0 + 0.18*s.Press
	}

	px := box.W * 0.32
	py := box.H * 0.35
	if s.HasPointer {
		px = s.PointerX + dx
		py = s.PointerY + dy
	}

	tint := []float32{
		float32(s.Tint.R) / 255,
		float32(s.Tint.G) / 255,
		float32(s.Tint.B) / 255,
		float32(s.Tint.A) / 255,
	}
	fb := s.FallbackBg
	if fb.A == 0 {
		fb = p.Theme().Surface
	}
	fallbackVec := []float32{
		float32(fb.R) / 255,
		float32(fb.G) / 255,
		float32(fb.B) / 255,
	}

	glassShader.Draw(p, box, shader.Options{
		Radius:       r,
		BackdropBlur: blur,
		Uniforms: map[string]any{
			"Radius":     r,
			"Bezel":      bezel,
			"Refraction": refraction,
			"Magnify":    magnify,
			"Dispersion": dispersion,
			"EdgeDark":   edgeDark,
			"Rim":        rim,
			"RimWidth":   rimWidth,
			"Sheen":      sheen,
			"Saturation": saturation,
			"Tint":       tint,
			"FallbackBg": fallbackVec,
			"Light":      []float32{-0.65, -0.76},
			"Pointer":    []float32{px, py},
			"Hover":      s.Hover,
			"Press":      s.Press,
		},
	})
}

func applySurfaceChrome(el ui.Element, t *ui.Theme, surf Surface, radius float32) ui.Element {
	dark := t != nil && t.Dark
	var borderStops []ui.GradientStop
	var rimTop, bevelBot, ambShadow, cntShadow ui.Color
	if dark {
		borderStops = []ui.GradientStop{
			{Color: ui.RGBA(255, 255, 255, 0.34), At: 0},
			{Color: ui.RGBA(255, 255, 255, 0.08), At: 0.48},
			{Color: ui.RGBA(255, 255, 255, 0.22), At: 1},
		}
		rimTop = ui.RGBA(255, 255, 255, 0.28)
		bevelBot = ui.RGBA(0, 0, 0, 0.26)
		ambShadow = ui.RGBA(0, 0, 0, 0.54)
		cntShadow = ui.RGBA(0, 0, 0, 0.32)
	} else {
		borderStops = []ui.GradientStop{
			{Color: ui.RGBA(255, 255, 255, 0.92), At: 0},
			{Color: ui.RGBA(15, 23, 42, 0.14), At: 0.48},
			{Color: ui.RGBA(255, 255, 255, 0.58), At: 1},
		}
		rimTop = ui.RGBA(255, 255, 255, 0.84)
		bevelBot = ui.RGBA(15, 23, 42, 0.08)
		ambShadow = ui.RGBA(15, 23, 42, 0.12)
		cntShadow = ui.RGBA(15, 23, 42, 0.06)
	}
	return el.Radius(radius).
		Material(surf).
		Border(1, ui.Color{}).
		BorderLinearGradient(ui.LinearGradient{Angle: 135, Stops: borderStops}).
		InsetShadow(0, 1, 1.5, 0, rimTop).
		InsetShadow(0, -1, 1.5, 0, bevelBot).
		Shadow(0, 12, 32, -2, ambShadow).
		Shadow(0, 2, 6, 0, cntShadow)
}

// Apply attaches the Liquid Glass GPU material along with diagonal 1px luminous
// specular border, 3D inner glass bevels, and dual floating shadows to el.
func Apply(el ui.Element, t *ui.Theme, kind Kind, radius float32) ui.Element {
	px, py, over := el.PointerPosition()
	hoverTarget := float32(0)
	if over || el.Hovered() {
		hoverTarget = 1
	}
	surf := NewSurface(t, kind, radius)
	surf.Hover = el.Animate(lgHoverKey{}, hoverTarget, 140*time.Millisecond)
	surf.PointerX = px
	surf.PointerY = py
	surf.HasPointer = over
	return applySurfaceChrome(el, t, surf, radius)
}

// ApplyInteractive attaches the Liquid Glass GPU material with full cursor-tracking
// specular caustics and elastic spring hover/press physics (without stealing child button clicks).
func ApplyInteractive(c *ui.Context, key string, el ui.Element, t *ui.Theme, kind Kind, radius float32) ui.Element {
	return applyInteractive(c, key, el, t, kind, radius, true)
}

// ApplyInteractiveHoverOnly attaches cursor-tracking specular caustics and hover glow
// without press squish or flagTrackPointer, suited for draggable window-caption chrome.
func ApplyInteractiveHoverOnly(c *ui.Context, key string, el ui.Element, t *ui.Theme, kind Kind, radius float32) ui.Element {
	skey := scopedPointerKey(c, key)
	hovered := el.Hovered()
	el.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerMove {
			updatePointerPos(skey, ev.X, ev.Y)
			return true
		}
		return false
	})

	snapX, snapY, hasSnap, _ := pointerSnapshot(skey)
	hoverTarget := float32(0)
	if hovered {
		hoverTarget = 1
	}

	surf := NewSurface(t, kind, radius)
	surf.Hover = el.Animate(lgHoverKey{}, hoverTarget, 140*time.Millisecond)
	if hasSnap {
		surf.PointerX = snapX
		surf.PointerY = snapY
		surf.HasPointer = true
	}
	return applySurfaceChrome(el, t, surf, radius)
}

func applyInteractive(c *ui.Context, key string, el ui.Element, t *ui.Theme, kind Kind, radius float32, allowPress bool) ui.Element {
	skey := scopedPointerKey(c, key)
	winActive := c == nil || c.WindowActive()
	px, py, over := el.PointerPosition()
	if over {
		updatePointerPos(skey, px, py)
	}
	if !allowPress || !over || !winActive {
		updatePointerPress(skey, false)
	}
	el.ObserveInput(func(ev ui.InputEvent) {
		if ev.Canceled {
			updatePointerPress(skey, false)
			return
		}
		switch ev.Kind {
		case ui.InputPointerMove:
			updatePointerPos(skey, ev.X, ev.Y)
		case ui.InputPointerDown:
			if allowPress && ev.Button == 0 {
				updatePointerPos(skey, ev.X, ev.Y)
				updatePointerPress(skey, true)
			}
		case ui.InputPointerUp:
			updatePointerPress(skey, false)
		}
	})

	snapX, snapY, hasSnap, isPressed := pointerSnapshot(skey)
	hoverTarget := float32(0)
	if over || el.Hovered() {
		hoverTarget = 1
	}
	pressTarget := float32(0)
	if allowPress && winActive && isPressed && (over || el.Hovered()) {
		pressTarget = 1
	}

	surf := NewSurface(t, kind, radius)
	surf.Hover = el.Animate(lgHoverKey{}, hoverTarget, 140*time.Millisecond)
	surf.Press = el.Animate(lgPressKey{}, pressTarget, 110*time.Millisecond)
	if over {
		surf.PointerX = px
		surf.PointerY = py
		surf.HasPointer = true
	} else if hasSnap {
		surf.PointerX = snapX
		surf.PointerY = snapY
		surf.HasPointer = true
	}
	return applySurfaceChrome(el, t, surf, radius)
}

// ApplyAcrylicDrawer styles perimeter navigation and annotation drawers to float cleanly over
// Windows 11 DWM Acrylic / macOS Vibrancy when vibrant is true, or as crisp elevated cards otherwise.
// Never uses backdropSample so OS Acrylic shows cleanly through transparent window pixels.
func ApplyAcrylicDrawer(el ui.Element, t *ui.Theme, vibrant bool, radius float32) ui.Element {
	dark := t != nil && t.Dark
	surface := ui.RGB(244, 245, 247)
	if t != nil && t.Surface.A > 0 {
		surface = t.Surface
	}
	if !vibrant {
		ambShadow := ui.RGBA(15, 23, 42, 0.08)
		if dark {
			ambShadow = ui.RGBA(0, 0, 0, 0.42)
		}
		return el.Radius(radius).
			Background(surface).
			Border(1, HairlineBorder(dark)).
			Shadow(0, 8, 24, -4, ambShadow)
	}

	var veil, rimTop, bevelBot, ambShadow, cntShadow ui.Color
	var borderStops []ui.GradientStop
	if dark {
		veil = surface.Alpha(0.46)
		borderStops = []ui.GradientStop{
			{Color: ui.RGBA(255, 255, 255, 0.26), At: 0},
			{Color: ui.RGBA(255, 255, 255, 0.07), At: 0.48},
			{Color: ui.RGBA(255, 255, 255, 0.16), At: 1},
		}
		rimTop = ui.RGBA(255, 255, 255, 0.20)
		bevelBot = ui.RGBA(0, 0, 0, 0.28)
		ambShadow = ui.RGBA(0, 0, 0, 0.48)
		cntShadow = ui.RGBA(0, 0, 0, 0.26)
	} else {
		veil = surface.Mix(ui.RGB(255, 255, 255), 0.55).Alpha(0.36)
		borderStops = []ui.GradientStop{
			{Color: ui.RGBA(255, 255, 255, 0.85), At: 0},
			{Color: ui.RGBA(15, 23, 42, 0.10), At: 0.48},
			{Color: ui.RGBA(255, 255, 255, 0.52), At: 1},
		}
		rimTop = ui.RGBA(255, 255, 255, 0.75)
		bevelBot = ui.RGBA(15, 23, 42, 0.05)
		ambShadow = ui.RGBA(15, 23, 42, 0.10)
		cntShadow = ui.RGBA(15, 23, 42, 0.05)
	}
	return el.Radius(radius).
		Background(veil).
		Border(1, ui.Color{}).
		BorderLinearGradient(ui.LinearGradient{Angle: 135, Stops: borderStops}).
		InsetShadow(0, 1, 1.5, 0, rimTop).
		InsetShadow(0, -1, 1.5, 0, bevelBot).
		Shadow(0, 12, 28, -4, ambShadow).
		Shadow(0, 2, 6, 0, cntShadow)
}

// FillSubtle returns a translucent background tint for nested controls inside glass drawers.
func FillSubtle(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.07)
	}
	return ui.RGBA(255, 255, 255, 0.36)
}

// FillStrong returns an elevated translucent pill/card fill for active controls inside glass drawers.
func FillStrong(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.16)
	}
	return ui.RGBA(255, 255, 255, 0.74)
}

// HairlineBorder returns a delicate semi-transparent hairline border suitable for glass containers.
func HairlineBorder(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.13)
	}
	return ui.RGBA(15, 23, 42, 0.09)
}

// ApplyActivePill styles an active tab / segmented control pill inside a glass container
// with elevated translucency, top specular bevel, and crisp shadow instead of solid opaque color.
func ApplyActivePill(el ui.Element, dark bool, radius float32) ui.Element {
	rimTop := ui.RGBA(255, 255, 255, 0.85)
	shadow := ui.RGBA(15, 23, 42, 0.08)
	if dark {
		rimTop = ui.RGBA(255, 255, 255, 0.25)
		shadow = ui.RGBA(0, 0, 0, 0.35)
	}
	return el.Radius(radius).
		Background(FillStrong(dark)).
		Border(1, HairlineBorder(dark)).
		InsetShadow(0, 1, 0, 0, rimTop).
		Shadow(0, 2, 8, 0, shadow)
}

// ApplyGlassInput replaces opaque TextInput Surface backgrounds with a subtle frosted input well.
func ApplyGlassInput(el ui.Element, dark bool, radius float32) ui.Element {
	return el.Radius(radius).
		Background(FillSubtle(dark)).
		Border(1, HairlineBorder(dark))
}
