package uianim

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTransitionPresets(t *testing.T) {
	type matchKey struct{}

	pill := SlidingPill(matchKey{})
	if pill.Animation == nil || pill.Match == nil {
		t.Fatalf("SlidingPill should configure Animation and Match")
	}

	cf := ColorFade()
	if cf.Duration <= 0 || !cf.Colors {
		t.Fatalf("ColorFade should have positive duration and Colors=true, got %+v", cf)
	}

	txPos := TabSlideX(1)
	txNeg := TabSlideX(-3)
	if txPos.Enter == nil || txPos.Exit == nil || txPos.Enter.X <= 0 || txPos.Exit.X >= 0 {
		t.Fatalf("TabSlideX(1) unexpected enter/exit: %+v / %+v", txPos.Enter, txPos.Exit)
	}
	if txNeg.Enter == nil || txNeg.Exit == nil || txNeg.Enter.X >= 0 || txNeg.Exit.X <= 0 {
		t.Fatalf("TabSlideX(-3) should normalize negative direction: %+v / %+v", txNeg.Enter, txNeg.Exit)
	}
	if TabSlideXExit(1).X >= 0 || TabSlideXExit(-1).X <= 0 {
		t.Fatalf("TabSlideXExit direction mismatch")
	}

	tyPos := TabSlideY(0)
	tyNeg := TabSlideY(-1)
	if tyPos.Enter == nil || tyPos.Enter.Y <= 0 || tyNeg.Enter == nil || tyNeg.Enter.Y >= 0 {
		t.Fatalf("TabSlideY direction normalization failed")
	}
	if TabSlideYExit(1).Y >= 0 || TabSlideYExit(-1).Y <= 0 {
		t.Fatalf("TabSlideYExit direction mismatch")
	}

	durationTransitions := []struct {
		name string
		tr   ui.ElementTransition
	}{
		{"Backdrop", Backdrop()},
		{"BackdropFast", BackdropFast()},
		{"Collapse", Collapse()},
		{"DrawerSlideLeft", DrawerSlideLeft()},
		{"DrawerSlideRight", DrawerSlideRight()},
		{"MicroFade", MicroFade()},
	}
	for _, tc := range durationTransitions {
		if tc.tr.Duration <= 0 || tc.tr.ExitDuration <= 0 {
			t.Errorf("%s should have positive enter and exit durations", tc.name)
		}
		if tc.tr.Enter == nil || tc.tr.Exit == nil {
			t.Errorf("%s should have non-nil Enter and Exit motions", tc.name)
		}
		if !tc.tr.Colors {
			t.Errorf("%s should set Colors=true", tc.name)
		}
	}

	springTransitions := []struct {
		name string
		tr   ui.ElementTransition
	}{
		{"ModalPop", ModalPop()},
		{"ModalDropDown", ModalDropDown()},
		{"ModalZoom", ModalZoom()},
		{"FloatingDrop", FloatingDrop()},
		{"PopoverRise", PopoverRise()},
		{"MicroPop", MicroPop()},
	}
	for _, tc := range springTransitions {
		if tc.tr.Animation == nil || tc.tr.ExitDuration <= 0 {
			t.Errorf("%s should have spring Animation and positive ExitDuration", tc.name)
		}
		if tc.tr.Enter == nil || tc.tr.Exit == nil {
			t.Errorf("%s should have non-nil Enter and Exit motions", tc.name)
		}
		if !tc.tr.Colors {
			t.Errorf("%s should set Colors=true", tc.name)
		}
	}
}

func TestDialogEnterExitAndDismissal(t *testing.T) {
	open := false
	innerClicks := 0

	view := func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(255, 255, 255))
		_, _ = Dialog(c, "test-dlg", &open, ui.RGBA(0, 0, 0, 0.5), Backdrop(), ModalPop(), func(modal, panel ui.Element) {
			panel.Width(200).Height(120).Background(ui.RGB(255, 0, 0)).Radius(12)
			if ui.Button(c.Key("dlg-inner-btn"), "InnerAction").Clicked() {
				innerClicks++
			}
		})
	}

	tester := ui.NewTester(view, 400, 300)
	// Frame 1: closed
	tester.Frame()

	// Open dialog: Enter transition starts (panel scaled/shifted & fading in)
	open = true
	tester.Frame()
	if !tester.HasText("InnerAction") {
		t.Fatalf("expected dialog content visible immediately when opened")
	}

	// Mid-entry (~60ms): scrim/panel should be visibly in-flight (not yet full final red)
	tester.Advance(60 * time.Millisecond)
	midCenter := tester.Image().RGBAAt(200, 150)
	// Settle completely
	tester.Advance(450 * time.Millisecond)
	settledCenter := tester.Image().RGBAAt(200, 150)
	if midCenter == settledCenter && settledCenter.R == 255 && settledCenter.G == 0 {
		t.Fatalf("expected in-flight entry animation to differ from settled frame, both=%v", settledCenter)
	}
	if r, ok := tester.Find("InnerAction"); !ok || r.W <= 0 || r.X < 100 || r.X > 300 {
		t.Fatalf("expected settled dialog button centered, ok=%v rect=%+v", ok, r)
	}

	// Clicking inside panel button must NOT dismiss dialog
	if err := tester.Click("InnerAction"); err != nil {
		t.Fatalf("click InnerAction failed: %v", err)
	}
	tester.Frame()
	if !open || innerClicks != 1 {
		t.Fatalf("expected inner click to keep dialog open and increment innerClicks=1, open=%v clicks=%d", open, innerClicks)
	}

	// Clicking backdrop area outside panel (10, 10) dismisses dialog
	tester.ClickAt(10, 10)
	tester.Frame()
	if open {
		t.Fatalf("expected clicking backdrop outside panel to close dialog")
	}

	// Re-open and test Escape dismissal
	open = true
	tester.Advance(450 * time.Millisecond)
	if !open {
		t.Fatalf("expected dialog reopened")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if open {
		t.Fatalf("expected Escape key to dismiss dialog")
	}
	// Let Exit transition finish cleanly
	tester.Advance(300 * time.Millisecond)
}
