package liquidglass

import (
	"reflect"
	"testing"
	"time"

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

func TestApplyInteractiveHoverOnlyPreservesDragWindow(t *testing.T) {
	theme := ui.Theme{
		Background: ui.RGB(255, 255, 255),
		Surface:    ui.RGB(244, 245, 247),
		Text:       ui.RGB(15, 23, 42),
		Accent:     ui.RGB(59, 130, 246),
		Border:     ui.RGB(227, 231, 238),
	}
	clicks := 0
	tester := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&theme)
		pill := ui.Row(c.Key("drag-pill")).Width(320).Height(40).Padding(0, 12).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Drag Handle")
			btn := ui.Button(c.Key("inner-btn"), "Action")
			if btn.Clicked() {
				clicks++
			}
		})
		ApplyInteractiveHoverOnly(c, "drag-pill", pill, &theme, KindCapsule, 999).DragWindow()
	}, 400, 120)
	tester.Frame()

	titleDoubles := func() int64 {
		return reflect.ValueOf(tester).Elem().FieldByName("h").Elem().FieldByName("titleDoubles").Int()
	}

	tester.Move(40, 20)
	tester.Advance(time.Second)
	tester.ClickAt(40, 20)
	tester.ClickAt(40, 20)
	if got := titleDoubles(); got != 1 {
		t.Fatalf("expected DragWindow double-click on ApplyInteractiveHoverOnly surface to reach window (titleDoubles=1), got %d", got)
	}
	if clicks != 0 {
		t.Fatalf("expected inner button clicks=0, got %d", clicks)
	}

	btnRect, ok := tester.Find("Action")
	if !ok {
		t.Fatalf("expected Action button rect")
	}
	bx, by := btnRect.X+btnRect.W*0.5, btnRect.Y+btnRect.H*0.5
	tester.Advance(time.Second)
	tester.ClickAt(bx, by)
	tester.ClickAt(bx, by)
	if clicks != 2 {
		t.Fatalf("expected inner button to still receive both clicks, got %d", clicks)
	}
	if got := titleDoubles(); got != 1 {
		t.Fatalf("expected clicking inner button NOT to trigger DragWindow (titleDoubles=1), got %d", got)
	}
}
