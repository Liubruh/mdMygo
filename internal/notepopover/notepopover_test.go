package notepopover

import (
	"testing"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func TestAssembleBody(t *testing.T) {
	if got := AssembleBody("  前段 \r\n", " 正文\r\n第二行 ", "  \n "); got != "前段\n\n正文\n第二行" {
		t.Fatalf("AssembleBody unexpected: %q", got)
	}
	if got := AssembleBody("", "单段", "尾部"); got != "单段\n\n尾部" {
		t.Fatalf("AssembleBody unexpected: %q", got)
	}
}

func TestRenderDismissSuppressFlipAndResize(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	var st State
	st.MarkOpened()
	open := true
	suppress := false
	glass := true
	anchorY := float32(620)
	anchorBottomY := float32(640)

	tester := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			if !open {
				return
			}
			Render(c, &st, Options{
				Key:             "test-pop",
				AnchorX:         300,
				AnchorY:         anchorY,
				AnchorBottomY:   anchorBottomY,
				ViewW:           900,
				ViewH:           700,
				MinTop:          40,
				GlassEffect:     glass,
				HasBody:         true,
				SuppressDismiss: suppress,
				OnDismiss:       func() { open = false },
				RenderHeader: func(c *ui.Context, _ ui.Color, _, _, _ ui.Color) bool {
					ui.Row(c).FillWidth().Height(36).Children(func() {
						ui.Text(c, "标题").FontSize(12)
					})
					return false
				},
				RenderBody: func(c *ui.Context, geo BodyGeometry, _ ui.Color, _, _, _ ui.Color) {
					ui.Box(c).FillWidth().Height(min(100, geo.ScrollMaxH)).Children(func() {
						ui.Text(c, "批注内容").FontSize(12)
					})
				},
			})
		})
	}, 900, 700)

	// 1. JustOpened suppresses first-frame PressedOutside; near bottom flips above anchorY.
	tester.Frame()
	if st.JustOpened {
		t.Fatalf("expected JustOpened cleared after first frame")
	}
	grip, ok := tester.Access("拖动调整批注框大小")
	if !ok || grip.Bounds.Y+grip.Bounds.H > anchorY {
		t.Fatalf("expected popover flipped above anchorY=%v, grip=%+v ok=%v", anchorY, grip, ok)
	}

	// 2. SuppressDismiss keeps popover open on outside click.
	suppress = true
	tester.ClickAt(20, 20)
	tester.Frame()
	if !open {
		t.Fatalf("expected SuppressDismiss to keep popover open")
	}

	// 3. Solid mode resize drag & double-click reset.
	suppress = false
	glass = false
	anchorY = 120
	anchorBottomY = 140
	tester.Frame()
	grip, ok = tester.Access("拖动调整批注框大小")
	if !ok {
		t.Fatalf("missing resize grip in solid mode")
	}
	gx := grip.Bounds.X + grip.Bounds.W*0.5
	gy := grip.Bounds.Y + grip.Bounds.H*0.5
	tester.Press(gx, gy)
	tester.Frame()
	tester.Move(gx+80, gy+60)
	tester.Frame()
	tester.Release(gx+80, gy+60)
	tester.Frame()
	if st.W <= defaultW || st.BodyH <= 100 {
		t.Fatalf("expected resized dimensions larger, got W=%v BodyH=%v", st.W, st.BodyH)
	}
	grip, _ = tester.Access("拖动调整批注框大小")
	gx = grip.Bounds.X + grip.Bounds.W*0.5
	gy = grip.Bounds.Y + grip.Bounds.H*0.5
	tester.ClickAt(gx, gy)
	tester.Advance(80 * 1e6)
	tester.ClickAt(gx, gy)
	tester.Frame()
	if st.W != 0 || st.BodyH != 0 {
		t.Fatalf("expected double-click reset to restore defaults, got W=%v BodyH=%v", st.W, st.BodyH)
	}

	// 4. Outside click dismisses when not suppressed.
	tester.ClickAt(20, 20)
	tester.Frame()
	if open {
		t.Fatalf("expected outside click to dismiss popover")
	}
}

func TestPopoverWheelScrollDoesNotLeakToParent(t *testing.T) {
	var st State
	st.MarkOpened()
	parentScrollX := float32(0)
	parentScrollY := float32(0)
	tester := ui.NewTester(func(c *ui.Context) {
		root := ui.Box(c).Fill()
		root.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputScroll {
				parentScrollX += ev.DX
				parentScrollY += ev.DY
				return true
			}
			return false
		})
		root.Children(func() {
			Render(c, &st, Options{
				Key:           "wheel-pop",
				AnchorX:       300,
				AnchorY:       100,
				AnchorBottomY: 120,
				ViewW:         900,
				ViewH:         700,
				HasBody:       true,
				RenderBody: func(c *ui.Context, geo BodyGeometry, _ ui.Color, _, _, _ ui.Color) {
					sc := ui.Scroll(c.Key("wheel-pop-scroll")).FillWidth().Height(120).TrackScroll(&st.Scroll)
					sc.Children(func() {
						ui.Box(c).FillWidth().Height(600)
					})
				},
			})
		})
	}, 900, 700)

	tester.Frame()
	tester.Frame()
	if st.Scroll.MaxY <= 0 {
		t.Fatalf("expected scrollable popover MaxY > 0, got %v", st.Scroll.MaxY)
	}
	tester.Scroll(300, 180, 0, 120)
	tester.Frame()
	if st.Scroll.Y <= 0 {
		t.Fatalf("expected popover wheel scroll to advance Scroll.Y, got %v (MaxY=%v)", st.Scroll.Y, st.Scroll.MaxY)
	}
	if parentScrollY != 0 {
		t.Fatalf("expected popover wheel scroll not to leak to parent, got parentScrollY=%v", parentScrollY)
	}
	// Pure horizontal wheel should pass through when popover itself has no horizontal overflow.
	tester.Scroll(300, 180, 40, 0)
	tester.Frame()
	if st.Scroll.X != 0 || parentScrollX != 40 {
		t.Fatalf("expected horizontal wheel to pass through when MaxX==0, Scroll.X=%v parentScrollX=%v", st.Scroll.X, parentScrollX)
	}
	// Reset clears scroll offsets and cached maxima so the next opened note starts at top.
	st.Scroll.MaxX = 120
	st.Reset()
	if st.Scroll.X != 0 || st.Scroll.Y != 0 || st.Scroll.MaxX != 0 || st.Scroll.MaxY != 0 {
		t.Fatalf("expected Reset to clear Scroll offsets and maxima, got %+v", st.Scroll)
	}
}
