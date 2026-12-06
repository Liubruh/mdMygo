package liquidglass

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGlassShaderCompilesAndRendersLightAndDark(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
		kind Kind
	}{
		{"light-drawer", false, KindDrawer},
		{"light-capsule", false, KindCapsule},
		{"light-strong", false, KindStrong},
		{"dark-drawer", true, KindDrawer},
		{"dark-capsule", true, KindCapsule},
		{"dark-strong", true, KindStrong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme := ui.Theme{
				Dark:       tc.dark,
				Background: ui.RGB(255, 255, 255),
				Surface:    ui.RGB(244, 245, 247),
				Accent:     ui.RGB(59, 130, 246),
				Success:    ui.RGB(16, 185, 129),
				Border:     ui.RGB(227, 231, 238),
			}
			if tc.dark {
				theme.Background = ui.RGB(21, 25, 34)
				theme.Surface = ui.RGB(30, 36, 49)
				theme.Border = ui.RGB(55, 65, 81)
			}

			tester := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(&theme)
				ui.Column(c).Fill().Background(theme.Background).Children(func() {
					box := ui.Row(c.Key("glass-box")).Width(280).Height(120).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "Glass Sample")
					})
					Apply(box, &theme, tc.kind, 16)

					pill := ui.Row(c.Key("glass-pill")).Width(220).Height(40).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "Interactive Lens")
					})
					ApplyInteractive(c, "test-pill", pill, &theme, tc.kind, 999)
				})
			}, 480, 320)
			tester.Frame()

			if !tester.HasText("Glass Sample") {
				t.Fatalf("expected glass sample text to render")
			}
			if !tester.HasText("Interactive Lens") {
				t.Fatalf("expected interactive lens text to render")
			}
		})
	}
}

func TestAcrylicDrawerVibrantAndFallback(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dark    bool
		vibrant bool
	}{
		{"light-vibrant", false, true},
		{"light-fallback", false, false},
		{"dark-vibrant", true, true},
		{"dark-fallback", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme := ui.Theme{
				Dark:       tc.dark,
				Background: ui.RGB(255, 255, 255),
				Surface:    ui.RGB(244, 245, 247),
				Accent:     ui.RGB(59, 130, 246),
				Border:     ui.RGB(227, 231, 238),
			}
			if tc.dark {
				theme.Background = ui.RGB(21, 25, 34)
				theme.Surface = ui.RGB(30, 36, 49)
				theme.Border = ui.RGB(55, 65, 81)
			}
			tester := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(&theme)
				drawer := ui.Column(c.Key("drawer")).Width(240).Height(200).Children(func() {
					ui.Text(c, "Drawer Content")
				})
				ApplyAcrylicDrawer(drawer, &theme, tc.vibrant, 16)
			}, 320, 240)
			tester.Frame()

			if !tester.HasText("Drawer Content") {
				t.Fatalf("expected drawer text to render")
			}
		})
	}
}

func TestReduceTransparencyFallback(t *testing.T) {
	theme := ui.Theme{
		Background: ui.RGB(255, 255, 255),
		Surface:    ui.RGB(244, 245, 247),
		Accent:     ui.RGB(59, 130, 246),
		Success:    ui.RGB(16, 185, 129),
		Border:     ui.RGB(227, 231, 238),
	}
	tester := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&theme)
		box := ui.Box(c.Key("glass-fallback")).Width(200).Height(80).Children(func() {
			ui.Text(c, "Fallback Text")
		})
		Apply(box, &theme, KindDrawer, 16)
	}, 400, 240)
	tester.SetPreferences(ui.Preferences{ReduceTransparency: true})
	tester.Frame()

	if !tester.HasText("Fallback Text") {
		t.Fatalf("expected text to render under ReduceTransparency")
	}
}
