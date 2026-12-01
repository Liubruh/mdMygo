package cursoranim

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTrackerSmoothGlideAndIdleSleep(t *testing.T) {
	tr := NewTracker()
	opts := Options{
		Enabled:  true,
		Style:    StyleZed,
		Strength: 1.0,
		Color:    ui.Hex("#2563EB"),
	}
	t0 := time.Now()
	// 首次初始化不触发额外帧
	if animating := tr.Update(t0, 0, ui.Rect{X: 10, Y: 20, W: 2, H: 18}, true, opts); animating {
		t.Fatalf("first update should initialize without requesting extra frame")
	}
	// 光标大幅跳跃应启动动画并生成拖尾片段
	if animating := tr.Update(t0.Add(16*time.Millisecond), 42, ui.Rect{X: 180, Y: 90, W: 2, H: 18}, true, opts); !animating {
		t.Fatalf("cursor jump should trigger smooth animation")
	}
	if len(tr.segments) == 0 {
		t.Fatalf("expected smear trail segment after jump")
	}
	// 推进足够多帧后应自动收束并停止请求 AnimationFrame（静止零消耗）
	settled := false
	now := t0.Add(32 * time.Millisecond)
	for i := 0; i < 120; i++ {
		if !tr.Update(now, 42, ui.Rect{X: 180, Y: 90, W: 2, H: 18}, true, opts) {
			settled = true
			break
		}
		now = now.Add(16 * time.Millisecond)
	}
	if !settled {
		t.Fatalf("tracker did not settle to idle after animation duration")
	}
}

func TestTrackerCatAndSparkParticles(t *testing.T) {
	t0 := time.Now()
	for _, style := range []string{StyleSpark, StyleCat, StyleComet} {
		tr := NewTracker()
		opts := Options{Enabled: true, Style: style, Strength: 1.2, Color: ui.Hex("#3B82F6")}
		tr.Update(t0, 0, ui.Rect{X: 10, Y: 10, W: 2, H: 18}, true, opts)
		anim := tr.Update(t0.Add(16*time.Millisecond), 20, ui.Rect{X: 220, Y: 40, W: 2, H: 18}, true, opts)
		if !anim {
			t.Fatalf("style %q should animate on jump", style)
		}
		if (style == StyleSpark || style == StyleCat) && len(tr.particles) == 0 {
			t.Fatalf("style %q expected particles/paws on jump", style)
		}
	}
}
