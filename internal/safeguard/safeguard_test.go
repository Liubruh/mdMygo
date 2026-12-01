package safeguard

import (
	"errors"
	"testing"
)

func TestGuardIsolatesPanicAndRecovers(t *testing.T) {
	g := New()
	g.Register("outline")

	if !g.IsHealthy("outline") {
		t.Fatalf("expected registered module to be healthy")
	}

	err := g.Run("outline", func() {
		panic("unexpected ast nil pointer")
	})
	if err == nil {
		t.Fatalf("expected error from recovered panic")
	}
	if g.IsHealthy("outline") {
		t.Fatalf("expected module to be marked unhealthy after panic")
	}
	if g.UnhealthyCount() != 1 {
		t.Fatalf("expected 1 unhealthy module, got %d", g.UnhealthyCount())
	}

	// Reset restores health.
	g.Reset("outline")
	if !g.IsHealthy("outline") || g.UnhealthyCount() != 0 {
		t.Fatalf("expected module to become healthy after reset")
	}
}

func TestRunWithFallback(t *testing.T) {
	g := New()
	val, err := RunWithFallback(g, "livepreview", 42, func() int {
		panic("boom")
	})
	if err == nil {
		t.Fatalf("expected panic error")
	}
	if val != 42 {
		t.Fatalf("expected fallback 42, got %d", val)
	}
}

func TestRunWithError(t *testing.T) {
	g := New()
	want := errors.New("disk full")
	err := g.RunWithError("export", func() error {
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("expected %v, got %v", want, err)
	}
	if g.IsHealthy("export") {
		t.Fatalf("expected unhealthy after returned error")
	}
}
