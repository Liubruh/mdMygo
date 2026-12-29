package colorpicker

import (
	"math"
	"testing"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestColorMathRoundTrip(t *testing.T) {
	if got, ok := NormalizeHex(" #f0a "); !ok || got != "#FF00AA" {
		t.Fatalf("NormalizeHex short hex: got (%q, %v)", got, ok)
	}
	if _, ok := NormalizeHex("#12345"); ok {
		t.Fatal("NormalizeHex should reject 5-digit hex")
	}
	col, ok := ParseHex("#3B82F6")
	if !ok || HexString(col, false) != "#3B82F6" {
		t.Fatalf("ParseHex/HexString mismatch: %+v ok=%v", col, ok)
	}
	alphaCol, ok := ParseHex("#3B82F680")
	if !ok || alphaCol.A != 0x80 || HexString(alphaCol, true) != "#3B82F680" {
		t.Fatalf("ParseHex/HexString alpha mismatch: %+v ok=%v", alphaCol, ok)
	}

	samples := []ui.Color{
		ui.RGB(255, 0, 0),
		ui.RGB(0, 255, 0),
		ui.RGB(0, 0, 255),
		ui.RGB(59, 130, 246),
		ui.RGB(229, 169, 60),
		ui.RGB(18, 171, 239),
		ui.RGB(255, 255, 255),
		ui.RGB(0, 0, 0),
	}
	for _, want := range samples {
		got := HSVAToColor(ColorToHSVA(want))
		if math.Abs(float64(int(got.R)-int(want.R))) > 1 ||
			math.Abs(float64(int(got.G)-int(want.G))) > 1 ||
			math.Abs(float64(int(got.B)-int(want.B))) > 1 {
			t.Fatalf("HSVA round-trip failed: want=%+v got=%+v", want, got)
		}
		h, s, l := RGBToHSL(want.R, want.G, want.B)
		r, g, b := HSLToRGB(h, s, l)
		if math.Abs(float64(int(r)-int(want.R))) > 3 ||
			math.Abs(float64(int(g)-int(want.G))) > 3 ||
			math.Abs(float64(int(b)-int(want.B))) > 3 {
			t.Fatalf("HSL round-trip failed: want=%+v hsl=(%d,%d,%d) got=(%d,%d,%d)", want, h, s, l, r, g, b)
		}
	}

	if ContrastCheckColor(ui.RGB(255, 255, 255)) == ui.RGB(255, 255, 255) {
		t.Fatal("white swatch should use dark checkmark")
	}
	if ContrastCheckColor(ui.RGB(15, 23, 42)) != ui.RGB(255, 255, 255) {
		t.Fatal("dark swatch should use white checkmark")
	}
}

func TestPickerPopoverBoundsFormatsAndKeepFocus(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ed := &editor.State{Buffer: editor.NewBuffer("hello ")}
	ed.Select(6, 6)
	var st State
	curVal := "yellow"
	var changedHex, committedVal string
	swatches := []Swatch{
		{Value: "yellow", Color: ui.Hex("#E5A93C"), Label: "暖阳黄"},
		{Value: "green", Color: ui.Hex("#4EAD75"), Label: "薄荷绿"},
	}

	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(16).Gap(12).Children(func() {
			editor.View(c.Key("ed"), ed).FillWidth().Height(80)
			trig := RenderTrigger(c, "cp-trig", TriggerOptions{
				Active:  curVal != "yellow" && curVal != "green",
				Color:   ui.Hex("#E5A93C"),
				Label:   "自定义颜色",
				OnClick: func() { st.Open = !st.Open },
			})
			RenderPopover(c, trig, &st, Options{
				Key:           "cp",
				Title:         "批注颜色",
				CurrentValue:  curVal,
				CurrentColor:  ui.Hex("#E5A93C"),
				Swatches:      swatches,
				CloseOnSwatch: true,
				OnChange: func(_ ui.Color, hex string) {
					changedHex = hex
				},
				OnCommit: func(val string, _ ui.Color, hex string) {
					if val != "" {
						committedVal = val
						curVal = val
					} else {
						committedVal = hex
						curVal = hex
					}
				},
			})
		})
	}, 640, 520)

	view.Frame()
	if err := view.Click("cp-trig"); err != nil {
		// Fall back to accessible label.
		if err2 := view.Click("自定义颜色"); err2 != nil {
			t.Fatalf("open trigger failed: %v / %v", err, err2)
		}
	}
	view.Frame()
	view.Frame()

	for _, lbl := range []string{"颜色选择区域", "色相滑块", "切换颜色格式", "暖阳黄", "薄荷绿"} {
		info, ok := view.Access(lbl)
		if !ok || info.Bounds.W <= 0 || info.Bounds.H <= 0 || info.Bounds.X < 0 || info.Bounds.X+info.Bounds.W > 640 || info.Bounds.Y < 0 || info.Bounds.Y+info.Bounds.H > 520 {
			t.Fatalf("expected %q visible inside viewport, ok=%v info=%+v", lbl, ok, info)
		}
	}

	// Drag inside the 2D spectrum area and verify live change + commit.
	area, _ := view.Access("颜色选择区域")
	view.Press(area.Bounds.X+area.Bounds.W*0.2, area.Bounds.Y+area.Bounds.H*0.2)
	view.Move(area.Bounds.X+area.Bounds.W*0.85, area.Bounds.Y+area.Bounds.H*0.15)
	view.Release(area.Bounds.X+area.Bounds.W*0.85, area.Bounds.Y+area.Bounds.H*0.15)
	view.Frame()
	if changedHex == "" || committedVal == "" {
		t.Fatalf("expected area drag to trigger OnChange and OnCommit, got change=%q commit=%q", changedHex, committedVal)
	}

	// Drag Hue slider.
	hue, _ := view.Access("色相滑块")
	beforeHue := st.HSVA.H
	view.Press(hue.Bounds.X+hue.Bounds.W*0.1, hue.Bounds.Y+hue.Bounds.H*0.5)
	view.Move(hue.Bounds.X+hue.Bounds.W*0.6, hue.Bounds.Y+hue.Bounds.H*0.5)
	view.Release(hue.Bounds.X+hue.Bounds.W*0.6, hue.Bounds.Y+hue.Bounds.H*0.5)
	view.Frame()
	if math.Abs(float64(st.HSVA.H-beforeHue)) < 20 {
		t.Fatalf("expected hue drag to change H significantly: before=%v after=%v", beforeHue, st.HSVA.H)
	}

	// Cycle formats HEX -> RGB -> HSL -> HSB -> HEX.
	for _, want := range []Format{FormatRGB, FormatHSL, FormatHSB, FormatHex} {
		if err := view.Click("切换颜色格式"); err != nil {
			t.Fatalf("click format button failed: %v", err)
		}
		view.Frame()
		if st.Format != want {
			t.Fatalf("expected format %q, got %q", want, st.Format)
		}
	}

	// KeepFocus invariant: focus editor, open picker, click swatch, type directly without refocusing.
	if err := view.Click("薄荷绿"); err != nil {
		t.Fatalf("click swatch failed: %v", err)
	}
	view.Frame()
	if committedVal != "green" || st.Open {
		t.Fatalf("expected swatch click to commit green and close popover, got commit=%q open=%v", committedVal, st.Open)
	}
}

func TestPickerKeepFocusTypingIntoEditor(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.EN))
	defer i18n.Set(string(prevLang))

	ed := &editor.State{Buffer: editor.NewBuffer("abc")}
	ed.Select(3, 3)
	var st State
	didFocus := false
	swatches := []Swatch{{Value: "blue", Color: ui.Hex("#5B8DEF"), Label: "Sky"}}

	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(16).Gap(12).Children(func() {
			edEl := editor.View(c.Key("ed"), ed).FillWidth().Height(60)
			if !didFocus {
				edEl.Focus()
				didFocus = true
			}
			trig := RenderTrigger(c, "cp-trig", TriggerOptions{
				Label:   "Custom Color",
				OnClick: func() { st.Open = !st.Open },
			})
			RenderPopover(c, trig, &st, Options{
				Key:           "cp",
				Title:         "Highlight Color",
				CurrentValue:  "yellow",
				CurrentColor:  ui.Hex("#E5A93C"),
				Swatches:      swatches,
				CloseOnSwatch: true,
			})
		})
	}, 520, 460)

	view.Frame()
	if err := view.Click("Custom Color"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("Sky"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Type("Z")
	view.Frame()
	if got := ed.Buffer.String(); got != "abcZ" {
		t.Fatalf("expected typing after KeepFocus swatch click to land in editor, got %q", got)
	}
}
