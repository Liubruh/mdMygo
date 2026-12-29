package app

import (
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestSelectionTextColorToolbar(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	tab := ctrl.activeTab()
	const src = "标题\n\n前言 重要文字 后续。\n\n结束"
	ctrl.replaceTabContent(tab, src, "sample.md")
	start := strings.Index(src, "重要文字")
	tab.Editor.Select(start, start+len("重要文字"))
	view := ui.NewTester(ctrl.View, 1000, 680)
	frame := func() { view.Frame(); view.Frame() }
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %q: %v, selection=%+v, open=%v", label, err, tab.Editor.Selection(), ctrl.textColorPicker.open)
		}
		frame()
	}
	frame()
	click("字体颜色")
	click("红色")
	red := strings.Replace(src, "重要文字", `<span style="color:#EF4444">重要文字</span>`, 1)
	if got := tab.Editor.Buffer.String(); got != red || tab.Host.Content() != red || tab.Editor.SelectedText() != "重要文字" {
		t.Fatalf("unexpected edit %q, host %q, selected %q", got, tab.Host.Content(), tab.Editor.SelectedText())
	}
	if len(tab.Notes) != 0 || ctrl.textColorPicker.open {
		t.Fatal("text color should dismiss the picker without creating an annotation")
	}

	click("字体颜色")
	if ctrl.textColorPicker.current != "#EF4444" {
		t.Fatalf("picker did not remember the selection's current color: %+v", ctrl.textColorPicker)
	}
	click("自定义颜色")
	view.Type("f0")
	frame()
	view.Key(0, ui.KeyEnter)
	if !ctrl.textColorPicker.open || tab.Editor.Buffer.String() != red {
		t.Fatal("invalid color must leave document and picker intact")
	}
	view.Type("a")
	frame()
	click("应用")
	custom := strings.Replace(red, "#EF4444", "#FF00AA", 1)
	if got := tab.Editor.Buffer.String(); got != custom {
		t.Fatalf("unexpected custom color %q, picker=%+v", got, ctrl.textColorPicker)
	}

	ctrl.updateConfig(func(c *config.Config) { c.ShowAnnotations = false })
	frame()
	if _, ok := view.Access("高亮"); ok {
		t.Fatal("disabled annotation controls should stay hidden")
	}
	click("字体颜色")
	click("恢复默认色")
	if tab.Editor.Buffer.String() != src || tab.Host.Content() != src {
		t.Fatalf("reset failed: %q", tab.Editor.Buffer.String())
	}
	view.Key(ui.Ctrl, ui.KeyZ)
	frame()
	if got := tab.Editor.Buffer.String(); got != custom {
		t.Fatalf("expected a single undo to restore the color, got %q", got)
	}
}

func TestSelectionTextColorLongParagraph(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	tab := ctrl.activeTab()
	text := strings.Repeat("长段落", 80)
	src := "前文\n\n" + text + "\n\n后文"
	ctrl.replaceTabContent(tab, src, "long.md")
	start := strings.Index(src, text)
	tab.Editor.Select(start, start+len(text))
	view := ui.NewTester(ctrl.View, 1000, 750)
	view.Frame()
	view.Frame()
	for _, label := range []string{"字体颜色", "蓝色", "字体颜色", "恢复默认色"} {
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
		view.Frame()
		if label == "蓝色" {
			if !strings.Contains(tab.Editor.Buffer.String(), "#3B82F6") || len(tab.Editor.Replacements()) >= len([]rune(text)) {
				t.Fatal("long colors should use the rich paragraph renderer")
			}
		}
	}
	if tab.Editor.Buffer.String() != src {
		t.Fatal("long paragraph did not reset cleanly")
	}
}

func TestSelectionTextColorGuards(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "some text", "test.md")
	tab.Editor.Select(0, 4)
	view := ui.NewTester(ctrl.View, 980, 680)
	view.Frame()
	view.Frame()
	if err := view.Click("字体颜色"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	tab.Editor.Select(5, 9)
	view.Frame()
	if ctrl.textColorPicker.open {
		t.Fatal("a changed selection must close the old picker")
	}
	tab.Editor.ReadOnly = true
	view.Frame()
	if _, ok := view.Access("字体颜色"); ok {
		t.Fatal("read-only selection offered a document edit")
	}
}
