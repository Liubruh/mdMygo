package colorpicker

import (
	"math"
	"testing"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestRosetteGeometryAndHitTest(t *testing.T) {
	spec := normalizeRosetteSpec(&RosetteSpec{GlowRing: true, Diameter: 212})
	petals := buildRosettePetals(spec, 100, 100, 90)
	if len(petals) != 12+7+1 {
		t.Fatalf("expected 20 petals (12 outer + 7 inner + 1 center), got %d", len(petals))
	}
	centerIdx := hitTestRosette(petals, 100, 100)
	if centerIdx != len(petals)-1 {
		t.Fatalf("expected center petal priority, got idx=%d (want %d)", centerIdx, len(petals)-1)
	}
	if out := hitTestRosette(petals, 0, 0); out != -1 {
		t.Fatalf("expected outside hit-test -1, got %d", out)
	}
	// Outer ring top petal sits straight above center (-90 deg).
	topIdx := hitTestRosette(petals, 100, 100-90*0.56)
	if topIdx != 0 {
		t.Fatalf("expected top outer petal idx=0, got %d", topIdx)
	}
	nanSpec := normalizeRosetteSpec(&RosetteSpec{Diameter: float32(math.NaN())})
	if nanSpec.Diameter != 212 {
		t.Fatalf("expected NaN diameter normalized to 212, got %v", nanSpec.Diameter)
	}
}

func TestRosettePluginOverrideAndFallback(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	SetActiveRosette(&RosetteSpec{
		PluginID:    "cozy-color-picker",
		GlowRing:    true,
		Diameter:    212,
		OuterRing:   defaultRosetteOuter(),
		InnerRing:   defaultRosetteInner(),
		CenterColor: ui.RGB(255, 255, 255),
	})
	defer SetActiveRosette(nil)

	ed := &editor.State{Buffer: editor.NewBuffer("abc")}
	ed.Select(3, 3)
	didFocus := false
	var st State
	var committed string

	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(16).Gap(12).Children(func() {
			edEl := editor.View(c.Key("ed"), ed).FillWidth().Height(60)
			if !didFocus {
				edEl.Focus()
				didFocus = true
			}
			trig := RenderTrigger(c, "cp-trig", TriggerOptions{
				Label:   "自定义颜色",
				OnClick: func() { st.Open = !st.Open },
			})
			RenderPopover(c, trig, &st, Options{
				Key:          "cp",
				CurrentColor: ui.Hex("#FF5B4A"),
				OnCommit: func(val string, _ ui.Color, hex string) {
					if val != "" {
						committed = val
					} else {
						committed = hex
					}
				},
			})
		})
	}, 640, 520)

	view.Frame()
	if err := view.Click("自定义颜色"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Frame()

	wheel, ok := view.Access("花瓣色盘")
	if !ok || wheel.Bounds.W <= 0 || wheel.Bounds.H <= 0 {
		t.Fatalf("expected rosette wheel visible, ok=%v info=%+v", ok, wheel)
	}
	if _, ok := view.Access("颜色选择区域"); ok {
		t.Fatal("DiceUI spectrum area should be replaced while rosette plugin is active")
	}

	cx := wheel.Bounds.X + wheel.Bounds.W*0.5
	cy := wheel.Bounds.Y + wheel.Bounds.H*0.5
	view.Move(cx, cy)
	view.Frame()
	if st.rosetteHoverPlus1 == 0 {
		t.Fatal("expected hover state updated over center petal")
	}
	view.Press(cx, cy)
	view.Release(cx, cy)
	view.Frame()
	if committed != "#FFFFFF" || st.Open {
		t.Fatalf("expected center click to commit #FFFFFF and close, got committed=%q open=%v", committed, st.Open)
	}

	// KeepFocus invariant: typing directly lands in editor without re-focusing.
	view.Type("Q")
	view.Frame()
	if got := ed.Buffer.String(); got != "abcQ" {
		t.Fatalf("expected KeepFocus typing to land in editor, got %q", got)
	}

	// Disabling plugin falls back cleanly to built-in DiceUI picker.
	SetActiveRosette(nil)
	if err := view.Click("自定义颜色"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if _, ok := view.Access("颜色选择区域"); !ok {
		t.Fatal("expected built-in DiceUI picker fallback after disabling rosette plugin")
	}
}
