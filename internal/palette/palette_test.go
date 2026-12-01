package palette

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQuickPickDrillDownAndRun(t *testing.T) {
	p := New()
	p.OpenRoot()

	chosenTheme := "light"
	items := func() []Item {
		return []Item{
			{
				ID:        "theme",
				Category:  "配置",
				Title:     "界面主题",
				ValueText: chosenTheme,
				SubStep: func() Step {
					return Step{
						Title: "界面主题",
						Items: func() []Item {
							return []Item{
								{ID: "light", Title: "浅色（Typora 纸感）", Run: func() bool { chosenTheme = "light"; return false }},
								{ID: "dark", Title: "深色（Night 护眼）", Run: func() bool { chosenTheme = "dark"; return false }},
							}
						},
					}
				},
			},
		}
	}

	tester := ui.NewTester(func(c *ui.Context) {
		p.View(c, items)
	}, 900, 620)
	tester.Frame()

	if !tester.HasText("界面主题") {
		t.Fatalf("expected root item 界面主题")
	}

	if err := tester.Click("界面主题"); err != nil {
		t.Fatalf("click root item failed: %v", err)
	}
	if len(p.Stack) != 1 || !tester.HasText("深色（Night 护眼）") {
		t.Fatalf("expected drill-down into theme sub-step")
	}

	if err := tester.Click("深色（Night 护眼）"); err != nil {
		t.Fatalf("click dark option failed: %v", err)
	}
	if chosenTheme != "dark" || p.Open {
		t.Fatalf("expected chosenTheme=dark and closed palette, got theme=%s open=%v", chosenTheme, p.Open)
	}
}

func TestQuickPickKeyboardScrollsDownIntoView(t *testing.T) {
	p := New()
	p.OpenRoot()

	items := func() []Item {
		out := make([]Item, 0, 24)
		for i := 0; i < 24; i++ {
			out = append(out, Item{
				ID:    fmt.Sprintf("item-%02d", i),
				Title: fmt.Sprintf("配置项 %02d", i),
			})
		}
		return out
	}

	tester := ui.NewTester(func(c *ui.Context) {
		p.View(c, items)
	}, 900, 620)
	tester.Frame()

	if p.Scroll.Y != 0 {
		t.Fatalf("expected initial scroll Y=0, got %v", p.Scroll.Y)
	}

	// 连续按向下键 18 次，选到下方原本超出视口的条目
	for i := 0; i < 18; i++ {
		tester.Key(0, ui.KeyDown)
	}
	if p.Selected != 18 {
		t.Fatalf("expected Selected=18, got %d", p.Selected)
	}
	if p.Scroll.Y <= 0 {
		t.Fatalf("expected Quick Pick scroll container to scroll down when selecting item 18, got Y=%v (MaxY=%v)", p.Scroll.Y, p.Scroll.MaxY)
	}
}
