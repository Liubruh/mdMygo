// Package uianim provides cohesive GPU-accelerated UI animation presets and helpers
// built on top of github.com/egoist/mygo/ui's transition, Match, ChildExit, and Overlay primitives.
package uianim

import (
	"time"

	"github.com/egoist/mygo/ui"
)

var (
	// PillSpring drives shared-element sliding pills and active bars.
	PillSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.14}}
	// TabSpring drives directional tab content transitions.
	TabSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.05}}
	// ModalSpringAnim drives modal dialog card entry transitions.
	ModalSpringAnim = ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0.08}}
	// QuickSpringAnim drives lightweight command/quick-finder palette entry transitions.
	QuickSpringAnim = ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.06}}
	// PopoverSpringAnim drives floating bar and popover entry transitions.
	PopoverSpringAnim = ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.07}}
	// MicroSpringAnim drives inline completion and block-picker menu transitions.
	MicroSpringAnim = ui.Animation{Spring: ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.06}}
)

func normDir(dir float32) float32 {
	if dir < 0 {
		return -1
	}
	return 1
}

// SlidingPill returns a shared-element Match transition for segmented control pills and active indicators.
func SlidingPill(matchKey any) ui.ElementTransition {
	anim := PillSpring
	return ui.ElementTransition{
		Animation: &anim,
		Match:     matchKey,
	}
}

// ColorFade returns a subtle color-only transition for buttons, cards, and interactive rows.
func ColorFade() ui.ElementTransition {
	return ui.ElementTransition{
		Duration: 150 * time.Millisecond,
		Ease:     ui.EaseOut,
		Colors:   true,
	}
}

// TabSlideX returns a directional horizontal slide + fade transition for tab content panes.
func TabSlideX(dir float32) ui.ElementTransition {
	d := normDir(dir)
	anim := TabSpring
	return ui.ElementTransition{
		Animation:    &anim,
		ExitDuration: 160 * time.Millisecond,
		ExitEase:     ui.EaseOut,
		Colors:       true,
		Enter:        &ui.Motion{X: 28 * d, Opacity: 0},
		Exit:         &ui.Motion{X: -28 * d, Opacity: 0},
	}
}

// TabSlideXExit returns the corresponding ChildExit motion for a horizontal tab stage.
func TabSlideXExit(dir float32) ui.Motion {
	d := normDir(dir)
	return ui.Motion{X: -28 * d, Opacity: 0}
}

// TabSlideY returns a directional vertical slide + fade transition for vertical tab content panes.
func TabSlideY(dir float32) ui.ElementTransition {
	d := normDir(dir)
	anim := TabSpring
	return ui.ElementTransition{
		Animation:    &anim,
		ExitDuration: 150 * time.Millisecond,
		ExitEase:     ui.EaseOut,
		Colors:       true,
		Enter:        &ui.Motion{Y: 18 * d, Opacity: 0},
		Exit:         &ui.Motion{Y: -18 * d, Opacity: 0},
	}
}

// TabSlideYExit returns the corresponding ChildExit motion for a vertical tab stage.
func TabSlideYExit(dir float32) ui.Motion {
	d := normDir(dir)
	return ui.Motion{Y: -18 * d, Opacity: 0}
}

// Backdrop returns a smooth opacity-only fade transition for modal dialog scrims.
func Backdrop() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     200 * time.Millisecond,
		Ease:         ui.EaseOut,
		ExitDuration: 160 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Opacity: 0},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// BackdropFast returns a brisk opacity-only fade transition for quick-open palette scrims.
func BackdropFast() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     160 * time.Millisecond,
		Ease:         ui.EaseOut,
		ExitDuration: 130 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Opacity: 0},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// ModalPop returns a spring scale + vertical pop Enter/Exit transition for centered modal dialogs.
func ModalPop() ui.ElementTransition {
	anim := ModalSpringAnim
	return ui.ElementTransition{
		Animation:    &anim,
		ExitDuration: 180 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Y: 24, Scale: 0.93, Opacity: 0},
		Exit:         &ui.Motion{Y: 16, Scale: 0.95, Opacity: 0},
	}
}

// ModalDropDown returns a crisp top-anchored drop-down Enter/Exit transition for command palettes.
func ModalDropDown() ui.ElementTransition {
	anim := QuickSpringAnim
	return ui.ElementTransition{
		Animation:    &anim,
		ExitDuration: 150 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Y: -22, Scale: 0.95, Opacity: 0},
		Exit:         &ui.Motion{Y: -16, Scale: 0.96, Opacity: 0},
	}
}

// ModalZoom returns a centered zoom Enter/Exit transition for image lightbox overlays.
func ModalZoom() ui.ElementTransition {
	anim := ModalSpringAnim
	return ui.ElementTransition{
		Animation:    &anim,
		ExitDuration: 170 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Scale: 0.88, Opacity: 0},
		Exit:         &ui.Motion{Scale: 0.92, Opacity: 0},
	}
}

// Collapse returns an accordion-style collapse + fade transition for expandable sub-panels.
func Collapse() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     200 * time.Millisecond,
		Ease:         ui.EaseOut,
		ExitDuration: 160 * time.Millisecond,
		ExitEase:     ui.EaseInOut,
		Colors:       true,
		Enter:        &ui.Motion{Collapse: true, Opacity: 0},
		Exit:         &ui.Motion{Collapse: true, Opacity: 0},
	}
}

// DrawerSlideLeft returns a slide-in/out transition from the left edge for the sidebar drawer.
func DrawerSlideLeft() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     250 * time.Millisecond,
		Ease:         ui.EaseOut,
		ExitDuration: 190 * time.Millisecond,
		ExitEase:     ui.EaseInOut,
		Colors:       true,
		Enter:        &ui.Motion{X: -28, Opacity: 0},
		Exit:         &ui.Motion{X: -28, Opacity: 0},
	}
}

// DrawerSlideRight returns a slide-in/out transition from the right edge for the annotation drawer.
func DrawerSlideRight() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     250 * time.Millisecond,
		Ease:         ui.EaseOut,
		ExitDuration: 190 * time.Millisecond,
		ExitEase:     ui.EaseInOut,
		Colors:       true,
		Enter:        &ui.Motion{X: 28, Opacity: 0},
		Exit:         &ui.Motion{X: 28, Opacity: 0},
	}
}

// FloatingDrop returns a spring drop-down + scale transition for top floating bars and banners.
func FloatingDrop() ui.ElementTransition {
	anim := PopoverSpringAnim
	return ui.ElementTransition{
		Animation:    &anim,
		ExitDuration: 150 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Y: -16, Scale: 0.96, Opacity: 0},
		Exit:         &ui.Motion{Y: -10, Scale: 0.97, Opacity: 0},
	}
}

// PopoverRise returns a spring rise-up + scale transition for bottom popovers and previews.
func PopoverRise() ui.ElementTransition {
	anim := PopoverSpringAnim
	return ui.ElementTransition{
		Animation:    &anim,
		ExitDuration: 150 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Y: 14, Scale: 0.94, Opacity: 0},
		Exit:         &ui.Motion{Y: 10, Scale: 0.96, Opacity: 0},
	}
}

// MicroPop returns a snappy spring pop transition for inline completion/block menus.
func MicroPop() ui.ElementTransition {
	anim := MicroSpringAnim
	return ui.ElementTransition{
		Animation:    &anim,
		ExitDuration: 120 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Y: -10, Scale: 0.95, Opacity: 0},
		Exit:         &ui.Motion{Y: -6, Scale: 0.97, Opacity: 0},
	}
}

// MicroFade returns a subtle scale + fade transition for conditional toolbar icon buttons.
func MicroFade() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     150 * time.Millisecond,
		Ease:         ui.EaseOut,
		ExitDuration: 110 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Scale: 0.90, Opacity: 0},
		Exit:         &ui.Motion{Scale: 0.90, Opacity: 0},
	}
}

// DropdownPop returns a crisp 150ms BoardUI dropdown scale/fade transition with auto-flip.
func DropdownPop() ui.ElementTransition {
	return ui.ElementTransition{
		Duration:     150 * time.Millisecond,
		Ease:         ui.EaseOut,
		ExitDuration: 120 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Colors:       true,
		Enter:        &ui.Motion{Y: -6, Scale: 0.95, Opacity: 0, Flip: true},
		Exit:         &ui.Motion{Y: -4, Scale: 0.96, Opacity: 0, Flip: true},
	}
}

// Dialog renders an animated modal dialog over the window while *open is true.
// It separates the full-screen scrim fade from the dialog card's scale/slide/fade
// Enter & Exit transitions using two direct children of ui.Overlay, preserving
// Modal() focus trapping, Escape dismissal, outside-click dismissal, and RoleDialog.
// Returns (panel, dismissed).
func Dialog(
	c *ui.Context,
	key string,
	open *bool,
	backdropBg ui.Color,
	backdropTr ui.ElementTransition,
	panelTr ui.ElementTransition,
	fn func(modal, panel ui.Element),
) (ui.Element, bool) {
	if open == nil || !*open {
		return ui.Element{}, false
	}
	var panel ui.Element
	dismissed := false
	ui.Overlay(c, func() {
		if backdropBg.A > 0 {
			ui.Box(c.Key(key + "-scrim")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
				Background(backdropBg).PassThrough().Transition(backdropTr)
		}
		modal := ui.Box(c.Key(key + "-modal")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Center().Modal().Transition(panelTr)
		dismissed = modal.Clicked() || modal.OverlayShortcut(0, ui.KeyEscape)
		if dismissed {
			*open = false
		}
		modal.Children(func() {
			panel = ui.Box(c.Key(key + "-panel")).Role(ui.RoleDialog)
			_ = panel.Clicked()
			if fn != nil {
				panel.Children(func() {
					fn(modal, panel)
				})
			}
		})
	})
	return panel, dismissed
}
