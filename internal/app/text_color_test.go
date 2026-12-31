package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/colorpicker"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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

func TestSelectionTextColorFormatSwitchAndApply(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ctrl, _, _ := newTestController(t)
	tab := ctrl.activeTab()
	const src = "Alpha target beta"
	ctrl.replaceTabContent(tab, src, "sample.md")
	start := strings.Index(src, "target")
	tab.Editor.Select(start, start+len("target"))
	view := ui.NewTester(ctrl.View, 1000, 680)
	frame := func() { view.Frame(); view.Frame() }
	frame()
	if err := view.Click("字体颜色"); err != nil {
		t.Fatal(err)
	}
	frame()
	if err := view.Click("切换颜色格式"); err != nil {
		t.Fatal(err)
	}
	frame()
	if ctrl.textColorPicker.state.Format != "RGB" {
		t.Fatalf("expected format RGB after toggle, got %q", ctrl.textColorPicker.state.Format)
	}
	area, ok := view.Access("颜色选择区域")
	if !ok || area.Bounds.W <= 0 || area.Bounds.H <= 0 {
		t.Fatalf("expected spectrum area visible, ok=%v info=%+v", ok, area)
	}
	view.Press(area.Bounds.X+area.Bounds.W*0.3, area.Bounds.Y+area.Bounds.H*0.3)
	view.Move(area.Bounds.X+area.Bounds.W*0.8, area.Bounds.Y+area.Bounds.H*0.2)
	view.Release(area.Bounds.X+area.Bounds.W*0.8, area.Bounds.Y+area.Bounds.H*0.2)
	frame()
	if err := view.Click("应用"); err != nil {
		t.Fatal(err)
	}
	frame()
	if !strings.Contains(tab.Editor.Buffer.String(), `<span style="color:#`) {
		t.Fatalf("expected custom dragged color applied, got %q", tab.Editor.Buffer.String())
	}
}

func TestSlashColorCommandsAndAfterHiddenCloser(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ctrl, _, _ := newTestController(t)
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "前文 /red", "slash.md")
	tab.Editor.Select(tab.Editor.Buffer.Len(), tab.Editor.Buffer.Len())

	trig, ok := detectActiveSlashQuery(tab)
	if !ok || trig.query != "red" {
		t.Fatalf("expected slash query 'red', got ok=%v trig=%+v", ok, trig)
	}
	cmds := filterSlashCommands(trig.query, trig.isMidLine, nil)
	if len(cmds) == 0 || cmds[0].id != "color-red" {
		t.Fatalf("expected color-red match for /red, got %+v", cmds)
	}
	ctrl.executeSlashCommand(tab, trig, cmds[0])

	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputText, Text: "你好"}) {
		t.Fatal("expected InputText to be intercepted for armed color")
	}
	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputText, Text: "世界"}) {
		t.Fatal("expected second InputText to merge into colored span")
	}
	want := `前文 <span style="color:#EF4444">你好世界</span>`
	if got := tab.Editor.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Trigger /默认 directly after hidden closing </span>.
	ctrl.replaceTabContent(tab, `前文 <span style="color:#EF4444">你好</span>/默认`, "slash.md")
	tab.Editor.Select(tab.Editor.Buffer.Len(), tab.Editor.Buffer.Len())
	trig2, ok := detectActiveSlashQuery(tab)
	if !ok || trig2.query != "默认" {
		t.Fatalf("expected slash query after </span>, got ok=%v trig=%+v", ok, trig2)
	}
	cmds2 := filterSlashCommands(trig2.query, trig2.isMidLine, nil)
	if len(cmds2) == 0 || cmds2[0].id != "color-default" {
		t.Fatalf("expected color-default match for /默认, got %+v", cmds2)
	}
	ctrl.executeSlashCommand(tab, trig2, cmds2[0])
	if tab.typingStyleArmed {
		t.Fatal("expected /默认 to step out and disarm typing style")
	}

	for _, rejected := range []string{"https://example.com/red", `C:\red`, "1/2", "</div>/red", "src/*/red"} {
		ctrl.replaceTabContent(tab, rejected, "slash.md")
		tab.Editor.Select(tab.Editor.Buffer.Len(), tab.Editor.Buffer.Len())
		if _, gotOK := detectActiveSlashQuery(tab); gotOK {
			t.Fatalf("expected %q NOT to trigger slash menu", rejected)
		}
	}
	ctrl.replaceTabContent(tab, "**bold**/red", "slash.md")
	tab.Editor.Select(tab.Editor.Buffer.Len(), tab.Editor.Buffer.Len())
	if trig, gotOK := detectActiveSlashQuery(tab); !gotOK || trig.query != "red" {
		t.Fatalf("expected **bold**/red to trigger slash menu, got ok=%v trig=%+v", gotOK, trig)
	}
}

func TestToggleBoldWithoutSelectionAndEnterResets(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "开头 ", "bold.md")
	tab.Editor.Select(tab.Editor.Buffer.Len(), tab.Editor.Buffer.Len())

	ctrl.toggleInlineFormat(tab, "**")
	if tab.Editor.Buffer.String() != "开头 " {
		t.Fatalf("expected no placeholder inserted, got %q", tab.Editor.Buffer.String())
	}
	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputText, Text: "加粗"}) {
		t.Fatal("expected bold typing interception")
	}
	if got := tab.Editor.Buffer.String(); got != "开头 **加粗**" {
		t.Fatalf("got %q, want %q", got, "开头 **加粗**")
	}

	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter, Mods: 0})
	if tab.typingStyleArmed {
		t.Fatal("expected Enter to reset typing style")
	}
	if tab.Editor.Selection().Head != tab.Editor.Buffer.Len() {
		t.Fatalf("expected caret stepped past **, got %d / %d", tab.Editor.Selection().Head, tab.Editor.Buffer.Len())
	}
}

func TestCaretTextColorPickerKeepFocusAndBounds(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
		c.GlassEffect = false
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "正文", "caret.md")
	tab.Editor.Select(tab.Editor.Buffer.Len(), tab.Editor.Buffer.Len())

	view := ui.NewTester(ctrl.View, 1000, 680)
	frame := func() { view.Frame(); view.Frame() }
	frame()
	ctrl.openCaretTextColorPicker(tab)
	frame()

	pop, ok := view.Access("caret-text-color-popover")
	if !ok || pop.Bounds.W <= 0 || pop.Bounds.H <= 0 {
		// Fallback: check the swatch bounds directly if container has no role label.
		sw, swOk := view.Access("红色")
		if !swOk || sw.Bounds.W <= 0 || sw.Bounds.H <= 0 {
			t.Fatalf("expected visible caret color picker, pop=%v/%+v sw=%v/%+v", ok, pop, swOk, sw)
		}
		if sw.Bounds.X < 0 || sw.Bounds.Y < 0 || sw.Bounds.X+sw.Bounds.W > 1000 || sw.Bounds.Y+sw.Bounds.H > 680 {
			t.Fatalf("swatch out of viewport bounds: %+v", sw.Bounds)
		}
	} else if pop.Bounds.X < 0 || pop.Bounds.Y < 0 || pop.Bounds.X+pop.Bounds.W > 1000 || pop.Bounds.Y+pop.Bounds.H > 680 {
		t.Fatalf("popover out of viewport bounds: %+v", pop.Bounds)
	}

	if err := view.Click("红色"); err != nil {
		t.Fatalf("click red swatch: %v", err)
	}
	frame()
	if ctrl.textColorPicker.open {
		t.Fatal("expected caret picker closed after swatch click")
	}
	if !tab.typingStyleArmed || tab.typingStyle.Color != "#EF4444" {
		t.Fatalf("expected red typing style armed, got armed=%v style=%+v", tab.typingStyleArmed, tab.typingStyle)
	}
	// Type immediately without calling Focus() to verify KeepFocus invariant.
	view.Type("红字")
	frame()
	if got := tab.Editor.Buffer.String(); got != `正文<span style="color:#EF4444">红字</span>` {
		t.Fatalf("expected KeepFocus typing to insert red text, got %q", got)
	}
}

func TestSourceModeCaretColorInsertsSpanWithoutArming(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = false
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "abc", "src.md")
	tab.Editor.Select(3, 3)

	ctrl.applyTypingTextColor(tab, "#EF4444")
	if tab.typingStyleArmed {
		t.Fatal("source mode must not arm unused typingStyle")
	}
	want := `abc<span style="color:#EF4444"></span>`
	if got := tab.Editor.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if caret := tab.Editor.Selection().Head; caret != len(`abc<span style="color:#EF4444">`) {
		t.Fatalf("expected caret inside span, got %d", caret)
	}
}

func TestEnterInsideBoldListItemKeepsPrefixAndClosesWrapper(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "- **hello world**", "list.md")
	pos := strings.Index(tab.Editor.Buffer.String(), "world")
	tab.Editor.Select(pos, pos)

	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter, Mods: 0}) {
		t.Fatal("expected Enter inside list item to be handled")
	}
	want := "- **hello** \n- **world**"
	if got := tab.Editor.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// Caret starts before reopened ** so typing on the new line is default style.
	wantCaret := strings.Index(want, "\n- **world**") + len("\n- ")
	if gotCaret := tab.Editor.Selection().Head; gotCaret != wantCaret {
		t.Fatalf("expected caret at %d, got %d", wantCaret, gotCaret)
	}
}

func TestToggleInlineFormatIgnoredOnNonMarkdownTab(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	goFile := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(goFile, []byte("package main"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctrl.OpenFileInNewTab(goFile)
	tab := ctrl.activeTab()
	tab.Editor.Select(0, 0)

	ctrl.toggleInlineFormat(tab, "**")
	if tab.typingStyleArmed || tab.Editor.Buffer.String() != "package main" {
		t.Fatalf("expected non-Markdown tab untouched, got armed=%v buf=%q", tab.typingStyleArmed, tab.Editor.Buffer.String())
	}
}

func TestIMECompositionAppliesArmedColor(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
		c.GlassEffect = false
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "前文", "ime.md")
	tab.Editor.Select(tab.Editor.Buffer.Len(), tab.Editor.Buffer.Len())

	view := ui.NewTester(ctrl.View, 1000, 680)
	frame := func() { view.Frame(); view.Frame() }
	frame()
	ctrl.openCaretTextColorPicker(tab)
	frame()
	if err := view.Click("红色"); err != nil {
		t.Fatalf("click red swatch: %v", err)
	}
	frame()

	view.Compose("n", 1)
	frame()
	view.Compose("ni", 2)
	frame()
	view.Type("你")
	frame()
	want1 := `前文<span style="color:#EF4444">你</span>`
	if got := tab.Editor.Buffer.String(); got != want1 {
		t.Fatalf("after first IME commit got %q, want %q", got, want1)
	}

	view.Compose("h", 1)
	frame()
	view.Type("好")
	frame()
	want2 := `前文<span style="color:#EF4444">你好</span>`
	if got := tab.Editor.Buffer.String(); got != want2 {
		t.Fatalf("after second IME commit got %q, want %q", got, want2)
	}
}

func TestInactiveSplitPaneDoesNotStyleOtherPaneEdit(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	tabA := ctrl.activeTab()
	ctrl.replaceTabContent(tabA, "abc", "shared.md")
	tabA.Editor.Select(3, 3)
	ctrl.applyTypingTextColor(tabA, "#EF4444")

	// Open second split pane sharing the same buffer.
	ctrl.ToggleSplitMode(SplitHorizontal)
	tabB := ctrl.activeTab()
	if tabB == nil || tabB == tabA || tabB.Editor.Buffer != tabA.Editor.Buffer {
		t.Fatal("expected split pane sharing the same buffer")
	}
	tabB.Editor.Buffer.Edit(editor.Edit{Start: 0, End: tabB.Editor.Buffer.Len(), Text: "xabc"})
	tabA.Editor.Select(4, 4)

	ctrl.syncArmedTypingStyleOnBufferChange(tabA)
	if got := tabA.Editor.Buffer.String(); got != "xabc" {
		t.Fatalf("inactive pane A must not style pane B edit, got %q", got)
	}
	if tabA.typingStyleArmed {
		t.Fatal("expected inactive pane A typingStyle disarmed after buffer change")
	}
}

func TestInlineShortcutsIgnoredDuringFloatingNoteEdit(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "hello", "note.md")
	tab.Editor.Select(0, 5)
	ctrl.mdNotePopEditingID = "note-1"

	view := ui.NewTester(ctrl.View, 980, 680)
	view.Frame()
	view.Key(ui.Ctrl, ui.KeyB)
	view.Key(ui.Ctrl|ui.Alt, ui.KeyC)
	view.Key(ui.Ctrl|ui.Shift|ui.Alt, ui.KeyC)
	view.Frame()

	if got := tab.Editor.Buffer.String(); got != "hello" {
		t.Fatalf("shortcuts must not edit main doc while floating note editor owns focus, got %q", got)
	}
	if ctrl.textColorPicker.open {
		t.Fatal("color picker must not open while floating note editor owns focus")
	}
}

func TestIMECommitFollowedByRegularTypingWithoutFrame(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "", "ime-fast.md")
	tab.Editor.Select(0, 0)
	ctrl.applyTypingTextColor(tab, "#EF4444")

	// Simulate native IME commit bypassing OnInput, then immediate InputText with no frame between.
	tab.Editor.Buffer.Edit(editor.Edit{Start: 0, End: tab.Editor.Buffer.Len(), Text: "你"})
	tab.Editor.Select(len("你"), len("你"))
	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputText, Text: "!"}) {
		t.Fatal("expected follow-up InputText to be intercepted")
	}
	want := `<span style="color:#EF4444">你!</span>`
	if got := tab.Editor.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCaretTextColorPickerDismissesOnEscapeAndOutsideClick(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
		c.GlassEffect = false
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "hello", "esc.md")
	tab.Editor.Select(5, 5)

	view := ui.NewTester(ctrl.View, 1000, 680)
	frame := func() { view.Frame(); view.Frame() }
	frame()
	ctrl.openCaretTextColorPicker(tab)
	frame()
	if !ctrl.textColorPicker.open {
		t.Fatal("expected caret picker open")
	}
	view.Key(0, ui.KeyEscape)
	frame()
	if ctrl.textColorPicker.open {
		t.Fatal("expected caret picker dismissed on Escape")
	}

	ctrl.openCaretTextColorPicker(tab)
	frame()
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: 20, Y: 20})
	frame()
	if ctrl.textColorPicker.open || ctrl.textColorPicker.caretMode {
		t.Fatal("expected caret picker dismissed on editor pointer down")
	}

	// Switching away to a different tab (including PDF) dismisses textColorPicker.
	ctrl.openCaretTextColorPicker(tab)
	frame()
	ctrl.NewDocumentInPlace()
	frame()
	if ctrl.textColorPicker.open || ctrl.textColorPicker.caretMode {
		t.Fatal("expected caret picker dismissed on tab switch")
	}
}

func TestSlashRedAtLineStartPrioritizesColorRed(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	cmds := filterSlashCommands("red", false, nil)
	if len(cmds) == 0 || cmds[0].id != "color-red" {
		t.Fatalf("expected color-red first for line-start /red, got %+v", cmds)
	}
	defCmds := filterSlashCommands("默认色", false, nil)
	if len(defCmds) == 0 || defCmds[0].id != "color-default" {
		t.Fatalf("expected color-default for /默认色, got %+v", defCmds)
	}
}

func TestSwitchingColorAtClosingEdgeStepsOutForIME(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	tab := ctrl.activeTab()
	src := `<span style="color:#EF4444">a</span>`
	ctrl.replaceTabContent(tab, src, "ime-switch.md")
	// Caret immediately before </span>.
	innerEnd := strings.Index(src, "</span>")
	tab.Editor.Select(innerEnd, innerEnd)

	ctrl.applyTypingTextColor(tab, "#3B82F6")
	if tab.typingStyleOff != len(src) {
		t.Fatalf("expected caret stepped out to %d before IME, got %d", len(src), tab.typingStyleOff)
	}
	view := ui.NewTester(ctrl.View, 980, 640)
	frame := func() { view.Frame(); view.Frame() }
	frame()
	view.Compose("n", 1)
	frame()
	view.Type("你")
	frame()
	want := `<span style="color:#EF4444">a</span><span style="color:#3B82F6">你</span>`
	if got := tab.Editor.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Nested **<span style="color:#EF4444">a</span>**: switching color keeps bold open
	// and places caret between </span> and ** so IME merges cleanly without emitting ****.
	nested := `**<span style="color:#EF4444">a</span>**`
	ctrl.replaceTabContent(tab, nested, "ime-nested-switch.md")
	nInnerEnd := strings.Index(nested, "</span>")
	wantOff := nInnerEnd + len("</span>")
	tab.Editor.Select(nInnerEnd, nInnerEnd)
	ctrl.applyTypingTextColor(tab, "#3B82F6")
	if tab.typingStyleOff != wantOff {
		t.Fatalf("expected nested caret stepped to %d (between </span> and **), got %d", wantOff, tab.typingStyleOff)
	}
	frame()
	view.Compose("n", 1)
	frame()
	view.Type("你")
	frame()
	wantNested := `**<span style="color:#EF4444">a</span><span style="color:#3B82F6">你</span>**`
	if got := tab.Editor.Buffer.String(); got != wantNested {
		t.Fatalf("got %q, want %q", got, wantNested)
	}
}

func TestUndoAndDisableLivePreviewClearArmedTypingStyle(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "前文", "undo-ime.md")
	tab.Editor.Select(len("前文"), len("前文"))
	ctrl.applyTypingTextColor(tab, "#EF4444")

	view := ui.NewTester(ctrl.View, 980, 640)
	frame := func() { view.Frame(); view.Frame() }
	frame()
	view.Compose("n", 1)
	frame()
	view.Type("你")
	frame()
	if got := tab.Editor.Buffer.String(); got != `前文<span style="color:#EF4444">你</span>` {
		t.Fatalf("setup IME commit got %q", got)
	}

	// Ctrl+Z must disarm typingStyle so the undone plain text is never re-wrapped on the next frame.
	view.Key(ui.Ctrl, ui.KeyZ)
	frame()
	if tab.typingStyleArmed {
		t.Fatal("expected Ctrl+Z to clear typingStyleArmed")
	}
	if strings.Contains(tab.Editor.Buffer.String(), "#EF4444") {
		t.Fatalf("Ctrl+Z must not re-wrap text with armed color, got %q", tab.Editor.Buffer.String())
	}

	// Deleting "c" from "abc", arming red at offset 2, then Ctrl+Z must restore plain "abc".
	ctrl.replaceTabContent(tab, "abc", "undo-del.md")
	tab.Editor.Select(3, 3)
	frame()
	view.Key(0, ui.KeyBackspace)
	frame()
	ctrl.applyTypingTextColor(tab, "#EF4444")
	view.Key(ui.Ctrl, ui.KeyZ)
	frame()
	if got := tab.Editor.Buffer.String(); got != "abc" {
		t.Fatalf("expected plain %q after undo, got %q", "abc", got)
	}

	// Disabling Live Preview must clear armed style so source-mode typing stays untouched on resume.
	ctrl.replaceTabContent(tab, "", "toggle-live.md")
	tab.Editor.Select(0, 0)
	ctrl.applyTypingTextColor(tab, "#EF4444")
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = false
	})
	frame()
	view.Type("abc")
	frame()
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	frame()
	if got := tab.Editor.Buffer.String(); got != "abc" {
		t.Fatalf("expected plain %q after toggling live preview, got %q", "abc", got)
	}

	// Native InputCommand ("undo" / "paste") and Shift+Insert must also clear typingStyleArmed,
	// and InputCommand "delete" immediately after </span> must protect tag bytes.
	prevClipText := clipboardReadTextFn
	prevClipImg := clipboardReadImageFn
	prevClipPNG := clipboardReadPNGFormatFn
	prevClipFiles := clipboardReadFilesFn
	clipboardReadTextFn = func() string { return "pasted" }
	clipboardReadImageFn = func() []byte { return nil }
	clipboardReadPNGFormatFn = func() ([]byte, error) { return nil, nil }
	clipboardReadFilesFn = func() ([]string, error) { return nil, nil }
	defer func() {
		clipboardReadTextFn = prevClipText
		clipboardReadImageFn = prevClipImg
		clipboardReadPNGFormatFn = prevClipPNG
		clipboardReadFilesFn = prevClipFiles
	}()
	ctrl.replaceTabContent(tab, "ab", "cmd-clear.md")
	tab.Editor.Select(2, 2)
	for _, ev := range []ui.InputEvent{
		{Kind: ui.InputCommand, Text: "undo"},
		{Kind: ui.InputCommand, Text: "paste"},
		{Kind: ui.InputKeyDown, Mods: ui.Shift, Key: ui.KeyInsert},
	} {
		ctrl.applyTypingTextColor(tab, "#EF4444")
		ctrl.handleTabInput(tab, ev)
		if tab.typingStyleArmed {
			t.Fatalf("expected event %+v to clear typingStyleArmed", ev)
		}
	}

	colorSrc := `<span style="color:#EF4444">ab</span>`
	ctrl.replaceTabContent(tab, colorSrc, "cmd-delete.md")
	tab.Editor.Select(len(colorSrc), len(colorSrc))
	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputCommand, Text: "delete"}) {
		t.Fatal("expected InputCommand delete after </span> to be handled by DeleteInlineBoundary")
	}
	wantAfterDel := `<span style="color:#EF4444">a</span>`
	if got := tab.Editor.Buffer.String(); got != wantAfterDel {
		t.Fatalf("got %q, want %q", got, wantAfterDel)
	}
}

func TestToggleInlineFormatIgnoredInSubEditor(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "main text", "sub.md")
	tab.Editor.Select(0, 4)
	tab.LiveUI.OpenQuoteEditor(0, "quote", 0)

	ctrl.toggleInlineFormat(tab, "**")
	if tab.Editor.Buffer.String() != "main text" || tab.typingStyleArmed {
		t.Fatalf("expected toggleInlineFormat to ignore active sub-editor, got %q armed=%v", tab.Editor.Buffer.String(), tab.typingStyleArmed)
	}
}

func TestSlashColorRosettePickerCommitsAndDoesNotReopen(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	colorpicker.SetActiveRosette(&colorpicker.RosetteSpec{
		PluginID:    "cozy-color-picker",
		GlowRing:    true,
		Diameter:    212,
		OuterRing:   []ui.Color{ui.Hex("#FF5B4A"), ui.Hex("#3B9EFF")},
		InnerRing:   []ui.Color{ui.Hex("#E8E3E1")},
		CenterColor: ui.Hex("#EF4444"),
	})
	defer colorpicker.SetActiveRosette(nil)

	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
		c.GlassEffect = false
	})
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, "", "slash-rosette.md")
	tab.Editor.Select(0, 0)

	view := ui.NewTester(ctrl.View, 1000, 680)
	frame := func() { view.Frame(); view.Frame() }
	frame()

	// Part 1: /color + Enter opens rosette picker; clicking center petal commits #EF4444,
	// closes the picker without reopening on subsequent frames, and keeps editor focus.
	view.Type("/color")
	frame()
	view.Key(0, ui.KeyEnter)
	frame()
	view.Advance(400 * time.Millisecond)
	view.Frame()
	if !ctrl.textColorPicker.open || !ctrl.textColorPicker.caretMode {
		t.Fatalf("expected caret rosette picker open after /color Enter, open=%v caretMode=%v", ctrl.textColorPicker.open, ctrl.textColorPicker.caretMode)
	}
	wheel, ok := view.Access("花瓣色盘")
	if !ok || wheel.Bounds.W <= 0 || wheel.Bounds.H <= 0 {
		t.Fatalf("expected rosette wheel bounds visible, ok=%v info=%+v", ok, wheel)
	}
	cx := wheel.Bounds.X + wheel.Bounds.W*0.5
	cy := wheel.Bounds.Y + wheel.Bounds.H*0.5
	view.Move(cx, cy)
	view.Frame()
	view.Press(cx, cy)
	view.Release(cx, cy)
	frame()
	frame()
	if ctrl.textColorPicker.open || ctrl.textColorPicker.caretMode {
		t.Fatalf("expected rosette picker closed and not reopened after commit, open=%v caretMode=%v", ctrl.textColorPicker.open, ctrl.textColorPicker.caretMode)
	}
	if !tab.typingStyleArmed || tab.typingStyle.Color != "#EF4444" {
		t.Fatalf("expected armed color #EF4444 after rosette commit, armed=%v style=%+v", tab.typingStyleArmed, tab.typingStyle)
	}
	view.Type("hi")
	frame()
	if got := tab.Editor.Buffer.String(); got != `<span style="color:#EF4444">hi</span>` {
		t.Fatalf("expected typed text colored with #EF4444 without refocusing, got %q", got)
	}

	// Part 2: mouse-clicking "文字颜色" in /color slash menu opens DiceUI caret picker,
	// keeps it open on the next frame, and clicking "红色" commits and keeps focus.
	colorpicker.SetActiveRosette(nil)
	ctrl.replaceTabContent(tab, "", "slash-dice.md")
	tab.Editor.Select(0, 0)
	frame()
	view.Type("/color")
	frame()
	if err := view.Click("文字颜色"); err != nil {
		t.Fatalf("click 文字颜色 in slash menu: %v", err)
	}
	frame()
	frame()
	if !ctrl.textColorPicker.open || !ctrl.textColorPicker.caretMode {
		t.Fatalf("expected DiceUI caret picker to remain open after clicking 文字颜色, open=%v caretMode=%v", ctrl.textColorPicker.open, ctrl.textColorPicker.caretMode)
	}
	if err := view.Click("红色"); err != nil {
		t.Fatalf("click 红色 swatch: %v", err)
	}
	frame()
	if ctrl.textColorPicker.open || ctrl.textColorPicker.caretMode {
		t.Fatalf("expected DiceUI caret picker closed after swatch click, open=%v caretMode=%v", ctrl.textColorPicker.open, ctrl.textColorPicker.caretMode)
	}
	if !tab.typingStyleArmed || tab.typingStyle.Color != "#EF4444" {
		t.Fatalf("expected armed color #EF4444 after swatch click, armed=%v style=%+v", tab.typingStyleArmed, tab.typingStyle)
	}
	view.Type("ok")
	frame()
	if got := tab.Editor.Buffer.String(); got != `<span style="color:#EF4444">ok</span>` {
		t.Fatalf("expected typed text colored with #EF4444 after DiceUI swatch click, got %q", got)
	}
}
