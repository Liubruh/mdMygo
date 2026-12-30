package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/egoist/mygo/ui"
)

func newOutlineWindow(t *testing.T, src string) (*WindowController, *ui.Tester) {
	t.Helper()
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(docstore.New(src, "outline.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.updateConfig(func(c *config.Config) {
		c.ShowSidebar = true
		c.SidebarTab = config.SidebarOutline
		c.EnableOutline = true
	})
	view := ui.NewTester(ctrl.View, 1120, 720)
	view.SetScale(1.25)
	view.Frame()
	view.Advance(400 * time.Millisecond)
	return ctrl, view
}

func TestOutlineFollowsReadingAndEditing(t *testing.T) {
	body := strings.Repeat("A paragraph of text.\n\n", 36)
	ctrl, v := newOutlineWindow(t, "# One\n\n"+body+"## Two\n\n"+body+"### Three\n\n"+body+"## Four\n\nThe end.")
	tab := ctrl.activeTab()
	ed := tab.Editor
	assertSection := func(want string) {
		t.Helper()
		v.Advance(400 * time.Millisecond)
		name, line := ctrl.activeSectionForTab(tab)
		if name != want {
			t.Fatalf("section %q at line %d, want %q (scroll %.1f, caret %v)", name, line, want, ed.ScrollY(), ed.CursorPos())
		}
		if a, ok := v.Access(want); !ok || a.Current != ui.CurrentLocation {
			t.Fatalf("missing outline highlight for %q: ok=%v current=%v", want, ok, a.Current)
		}
	}
	assertSection("One")
	caret := ed.Cursor()
	v.Scroll(740, 370, 0, float32(ed.LineTop(ctrl.cachedHeadings[1].Line)+8))
	assertSection("Two")
	if ed.Cursor() != caret {
		t.Fatal("scrolling the document moved the caret")
	}
	v.Scroll(740, 370, 0, float32(ed.LineTop(ed.Buffer.LineCount())))
	assertSection("Four")
	if err := v.Click("Three"); err != nil {
		t.Fatal(err)
	}
	assertSection("Three")
	if ed.CursorPos().Line != ctrl.cachedHeadings[2].Line {
		t.Fatal("outline click missed the heading")
	}
	v.Scroll(740, 370, 0, -float32(ed.LineTop(ed.Buffer.LineCount())))
	assertSection("One")
}

func TestOutlineSkipsFrontmatterAndFollowsCaretInShortFile(t *testing.T) {
	ctrl, v := newOutlineWindow(t, "---\ntags: [notes]\nstatus: draft\n---\n# First\n\nIntro\n\n## Second\n\nEnd.")
	if h := ctrl.cachedHeadings; len(h) != 2 || h[0].Line != 4 || h[1].Line != 8 {
		t.Fatalf("expected only body headings at the original lines, got %+v", h)
	}
	for _, title := range []string{"Second", "First"} {
		if err := v.Click(title); err != nil {
			t.Fatal(err)
		}
		v.Advance(350 * time.Millisecond)
		if a, ok := v.Access(title); !ok || a.Current != ui.CurrentLocation || !v.HasText("§ "+title) {
			t.Fatalf("outline and breadcrumb should both show %q", title)
		}
	}
}

func TestOutlineWidthAndLabelsPersist(t *testing.T) {
	ctrl, v := newOutlineWindow(t, "# Document\n\n## A section\n")
	r, ok := v.Find("拖动调整侧边栏宽度")
	if !ok {
		t.Fatal("no sidebar splitter")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	start := ctrl.Store.Get().SidebarWidth
	v.Press(x, y)
	v.Move(x+60, y)
	v.Release(x+60, y)
	v.Advance(350 * time.Millisecond)
	if got := ctrl.Store.Get().SidebarWidth; got != start+60 {
		t.Fatalf("sidebar width = %.1f, want %.1f", got, start+60)
	}
	if ctrl.Store.Get().ShowOutlineLevels {
		t.Fatal("labels enabled by default")
	}
	for _, label := range []string{"显示层级", "显示 H1–H6 标识"} {
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		v.Advance(350 * time.Millisecond)
	}
	reloaded, err := config.LoadStore(ctrl.Store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if cfg := reloaded.Get(); cfg.SidebarWidth != start+60 || !cfg.ShowOutlineLevels || !v.HasText("H2") {
		t.Fatalf("reloaded sidebar width = %.1f, labels = %v", cfg.SidebarWidth, cfg.ShowOutlineLevels)
	}
}
