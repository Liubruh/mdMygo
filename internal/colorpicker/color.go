// Package colorpicker provides a reusable DiceUI-style color picker component
// with a 2D saturation/brightness area, hue/alpha sliders, HEX/RGB/HSL/HSB format
// switching, and preset swatches.
package colorpicker

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Format identifies the editable text representation inside the color picker.
type Format string

const (
	FormatHex Format = "HEX"
	FormatRGB Format = "RGB"
	FormatHSL Format = "HSL"
	FormatHSB Format = "HSB"
)

// Next cycles through the supported color formats.
func (f Format) Next() Format {
	switch f {
	case FormatHex:
		return FormatRGB
	case FormatRGB:
		return FormatHSL
	case FormatHSL:
		return FormatHSB
	default:
		return FormatHex
	}
}

func (f Format) normalized() Format {
	switch f {
	case FormatRGB, FormatHSL, FormatHSB:
		return f
	default:
		return FormatHex
	}
}

// HSVA holds hue in [0, 360) and saturation, value, alpha in [0, 1].
type HSVA struct {
	H, S, V, A float32
}

// NormalizeHex validates a 3- or 6-digit RGB hex string and returns uppercase #RRGGBB.
func NormalizeHex(s string) (string, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(hex) == 3 {
		hex = strings.Repeat(hex[:1], 2) + strings.Repeat(hex[1:2], 2) + strings.Repeat(hex[2:], 2)
	}
	if len(hex) != 6 || strings.Trim(hex, "0123456789abcdefABCDEF") != "" {
		return "", false
	}
	return "#" + strings.ToUpper(hex), true
}

// ParseHex parses #RGB, #RRGGBB, or #RRGGBBAA into a ui.Color.
func ParseHex(s string) (ui.Color, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(hex) == 3 {
		hex = strings.Repeat(hex[:1], 2) + strings.Repeat(hex[1:2], 2) + strings.Repeat(hex[2:], 2)
	}
	if (len(hex) != 6 && len(hex) != 8) || strings.Trim(hex, "0123456789abcdefABCDEF") != "" {
		return ui.Color{}, false
	}
	parseByte := func(sub string) uint8 {
		v, _ := strconv.ParseUint(sub, 16, 8)
		return uint8(v)
	}
	r := parseByte(hex[0:2])
	g := parseByte(hex[2:4])
	b := parseByte(hex[4:6])
	if len(hex) == 8 {
		a := parseByte(hex[6:8])
		return ui.Color{R: r, G: g, B: b, A: a}, true
	}
	return ui.RGB(r, g, b), true
}

// HexString formats c as uppercase #RRGGBB (or #RRGGBBAA when includeAlpha is true and c.A < 255).
func HexString(c ui.Color, includeAlpha bool) string {
	if includeAlpha && c.A < 255 {
		return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
	}
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func normHue(h float32) float32 {
	h = float32(math.Mod(float64(h), 360))
	if h < 0 {
		h += 360
	}
	return h
}

// ColorToHSVA converts an sRGB ui.Color into HSVA.
func ColorToHSVA(c ui.Color) HSVA {
	rf := float32(c.R) / 255
	gf := float32(c.G) / 255
	bf := float32(c.B) / 255
	af := float32(c.A) / 255
	if c.A == 0 && c.R == 0 && c.G == 0 && c.B == 0 {
		af = 0
	}

	maxC := max(rf, max(gf, bf))
	minC := min(rf, min(gf, bf))
	d := maxC - minC

	var h float32
	if d > 1e-6 {
		switch maxC {
		case rf:
			h = 60 * float32(math.Mod(float64((gf-bf)/d), 6))
		case gf:
			h = 60 * ((bf-rf)/d + 2)
		default:
			h = 60 * ((rf-gf)/d + 4)
		}
		if h < 0 {
			h += 360
		}
	}
	var s float32
	if maxC > 1e-6 {
		s = d / maxC
	}
	return HSVA{H: h, S: s, V: maxC, A: af}
}

// HSVAToColor converts HSVA into an sRGB ui.Color.
func HSVAToColor(h HSVA) ui.Color {
	hue := normHue(h.H)
	sat := clamp01(h.S)
	val := clamp01(h.V)
	alpha := clamp01(h.A)

	c := val * sat
	x := c * (1 - float32(math.Abs(math.Mod(float64(hue/60), 2)-1)))
	m := val - c

	var rf, gf, bf float32
	switch {
	case hue < 60:
		rf, gf, bf = c, x, 0
	case hue < 120:
		rf, gf, bf = x, c, 0
	case hue < 180:
		rf, gf, bf = 0, c, x
	case hue < 240:
		rf, gf, bf = 0, x, c
	case hue < 300:
		rf, gf, bf = x, 0, c
	default:
		rf, gf, bf = c, 0, x
	}
	return ui.Color{
		R: uint8(math.Round(float64((rf + m) * 255))),
		G: uint8(math.Round(float64((gf + m) * 255))),
		B: uint8(math.Round(float64((bf + m) * 255))),
		A: uint8(math.Round(float64(alpha * 255))),
	}
}

// RGBToHSL converts 8-bit RGB to integer HSL (h in [0, 359], s/l in [0, 100]).
func RGBToHSL(r, g, b uint8) (h, s, l int) {
	rf := float64(r) / 255
	gf := float64(g) / 255
	bf := float64(b) / 255
	maxC := max(rf, max(gf, bf))
	minC := min(rf, min(gf, bf))
	d := maxC - minC

	lf := (maxC + minC) / 2
	var hf, sf float64
	if d > 1e-9 {
		if lf > 0.5 {
			sf = d / (2 - maxC - minC)
		} else {
			sf = d / (maxC + minC)
		}
		switch maxC {
		case rf:
			hf = math.Mod((gf-bf)/d, 6)
			if hf < 0 {
				hf += 6
			}
		case gf:
			hf = (bf-rf)/d + 2
		default:
			hf = (rf-gf)/d + 4
		}
		hf *= 60
	}
	hi := int(math.Round(hf)) % 360
	if hi < 0 {
		hi += 360
	}
	return hi, int(math.Round(sf * 100)), int(math.Round(lf * 100))
}

// HSLToRGB converts integer HSL (h in [0, 360], s/l in [0, 100]) to 8-bit RGB.
func HSLToRGB(h, s, l int) (r, g, b uint8) {
	hf := math.Mod(float64(h), 360)
	if hf < 0 {
		hf += 360
	}
	sf := float64(max(0, min(100, s))) / 100
	lf := float64(max(0, min(100, l))) / 100

	c := (1 - math.Abs(2*lf-1)) * sf
	x := c * (1 - math.Abs(math.Mod(hf/60, 2)-1))
	m := lf - c/2

	var rf, gf, bf float64
	switch {
	case hf < 60:
		rf, gf, bf = c, x, 0
	case hf < 120:
		rf, gf, bf = x, c, 0
	case hf < 180:
		rf, gf, bf = 0, c, x
	case hf < 240:
		rf, gf, bf = 0, x, c
	case hf < 300:
		rf, gf, bf = x, 0, c
	default:
		rf, gf, bf = c, 0, x
	}
	return uint8(math.Round((rf + m) * 255)),
		uint8(math.Round((gf + m) * 255)),
		uint8(math.Round((bf + m) * 255))
}

// ContrastCheckColor returns white or dark ink for readable checkmarks on c.
func ContrastCheckColor(c ui.Color) ui.Color {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	lum := 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
	if lum > 0.42 {
		return ui.Hex("#111827")
	}
	return ui.RGB(255, 255, 255)
}
