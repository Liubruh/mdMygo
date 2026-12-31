package app

import (
	"strings"
	"testing"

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

func TestTableCellBoldAndTextColorShortcutsAndBar(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ctrl, _, _ := newTestController(t)
	ctrl.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = true
		c.GlassEffect = false
	})
	const cellText = "项目需要用到的外部程序库称为依赖（dependency）。"
	const src = "| 这一阶段完成的工作 |\n| --- |\n| " + cellText + " |\n\n外部段落"
	tab := ctrl.activeTab()
	ctrl.replaceTabContent(tab, src, "table-fmt.md")

	view := ui.NewTester(ctrl.View, 1000, 680)
	frame := func() { view.Frame(); view.Frame() }
	frame()

	// Open cell (row 0, col 0) and select "依赖（dependency）".
	tab.LiveUI.SelectTableCell(0, 0, 0, cellText)
	frame()
	cellEd := tab.LiveUI.CellEditor
	if cellEd == nil {
		t.Fatal("expected active CellEditor")
	}
	target := "依赖（dependency）"
	selStart := strings.Index(cellText, target)
	selEnd := selStart + len(target)
	cellEd.Select(selStart, selEnd)
	frame()

	boldInfo, ok := view.Access("加粗 (Ctrl+B)")
	if !ok || boldInfo.Bounds.W <= 0 || boldInfo.Bounds.H <= 0 {
		t.Fatalf("expected bold button visible in cell bar, ok=%v info=%+v", ok, boldInfo)
	}
	colorInfo, ok := view.Access("字体颜色")
	if !ok || colorInfo.Bounds.W <= 0 || colorInfo.Bounds.H <= 0 {
		t.Fatalf("expected text color button visible in cell bar, ok=%v info=%+v", ok, colorInfo)
	}
	if boldInfo.Bounds.X < 0 || colorInfo.Bounds.X+colorInfo.Bounds.W > 1000 || boldInfo.Bounds.Y < 0 || boldInfo.Bounds.Y+boldInfo.Bounds.H > 680 {
		t.Fatalf("expected cell format bar inside viewport, bold=%+v color=%+v", boldInfo.Bounds, colorInfo.Bounds)
	}

	// 1. Clicking Bold wraps selection in **...** without closing the table cell and syncs to Markdown table.
	if err := view.Click("加粗 (Ctrl+B)"); err != nil {
		t.Fatalf("click bold: %v", err)
	}
	frame()
	if tab.LiveUI.TableLine != 0 {
		t.Fatalf("expected cell editor to stay open after bold click, TableLine=%d", tab.LiveUI.TableLine)
	}
	if got := cellEd.Buffer.String(); !strings.Contains(got, "**"+target+"**") {
		t.Fatalf("expected bold markdown in cell, got %q", got)
	}
	if got := tab.Editor.Buffer.String(); !strings.Contains(got, "**"+target+"**") || !strings.Contains(got, "外部段落") {
		t.Fatalf("expected bold synced to table buffer without touching outside prose, got %q", got)
	}

	// 2. Clicking Bold again unwraps cleanly.
	if err := view.Click("加粗 (Ctrl+B)"); err != nil {
		t.Fatalf("click bold toggle off: %v", err)
	}
	frame()
	if got := cellEd.Buffer.String(); got != cellText {
		t.Fatalf("expected bold unwrapped to %q, got %q", cellText, got)
	}

	// 3. Ctrl+B shortcut toggles bold inside CellEditor and syncs to table buffer.
	view.Key(ui.Ctrl, ui.KeyB)
	frame()
	if got := cellEd.Buffer.String(); !strings.Contains(got, "**"+target+"**") {
		t.Fatalf("expected Ctrl+B to bold inside cell, got %q", got)
	}

	// 4. Clicking Text Color opens picker without closing CellEditor, and clicking Red applies color keeping bold.
	if err := view.Click("字体颜色"); err != nil {
		t.Fatalf("click text color: %v", err)
	}
	frame()
	if tab.LiveUI.TableLine != 0 || !ctrl.textColorPicker.open {
		t.Fatalf("expected cell editor and color picker open, TableLine=%d open=%v", tab.LiveUI.TableLine, ctrl.textColorPicker.open)
	}
	if err := view.Click("红色"); err != nil {
		t.Fatalf("click red swatch: %v", err)
	}
	frame()
	wantBoth := `**<span style="color:#EF4444">` + target + `</span>**`
	if tab.LiveUI.TableLine != 0 {
		t.Fatalf("expected cell editor open after picking color, TableLine=%d", tab.LiveUI.TableLine)
	}
	if got := cellEd.Buffer.String(); !strings.Contains(got, wantBoth) {
		t.Fatalf("expected canonical bold+red in cell, got %q", got)
	}
	if got := tab.Editor.Buffer.String(); !strings.Contains(got, wantBoth) {
		t.Fatalf("expected canonical bold+red synced to table buffer, got %q", got)
	}

	// Typing continues inside the cell without manually calling Focus().
	cellEnd := cellEd.Buffer.Len()
	cellEd.Select(cellEnd, cellEnd)
	view.Type("!")
	frame()
	if got := cellEd.Buffer.String(); !strings.HasSuffix(got, "!") {
		t.Fatalf("expected typed '!' inside cell editor, got %q", got)
	}

	// 5. Coloring first then bolding produces canonical **<span ...>...</span>** and reset removes span.
	tab.LiveUI.SelectTableCell(0, 0, 0, cellText)
	frame()
	cellEd = tab.LiveUI.CellEditor
	cellEd.Select(selStart, selEnd)
	frame()
	if err := view.Click("字体颜色"); err != nil {
		t.Fatalf("click text color (2): %v", err)
	}
	frame()
	if err := view.Click("红色"); err != nil {
		t.Fatalf("click red swatch (2): %v", err)
	}
	frame()
	view.Key(ui.Ctrl, ui.KeyB)
	frame()
	if got := cellEd.Buffer.String(); !strings.Contains(got, wantBoth) {
		t.Fatalf("expected color-then-bold canonical %q, got %q", wantBoth, got)
	}
	if err := view.Click("字体颜色"); err != nil {
		t.Fatalf("click text color reset: %v", err)
	}
	frame()
	if err := view.Click("恢复默认色"); err != nil {
		t.Fatalf("click reset color: %v", err)
	}
	frame()
	if got := cellEd.Buffer.String(); strings.Contains(got, "<span") || !strings.Contains(got, "**"+target+"**") {
		t.Fatalf("expected color reset keeping bold, got %q", got)
	}

	// 6. Clicking outside the table flushes and closes CellEditor while keeping formatted Markdown.
	outside, ok := view.Access("外部段落")
	if ok {
		view.Press(outside.Bounds.X+4, outside.Bounds.Y+4)
		view.Release(outside.Bounds.X+4, outside.Bounds.Y+4)
		frame()
	} else {
		view.Press(50, 620)
		view.Release(50, 620)
		frame()
	}
	if tab.LiveUI.TableLine >= 0 {
		t.Fatalf("expected clicking outside table to close CellEditor, TableLine=%d", tab.LiveUI.TableLine)
	}
	if got := tab.Editor.Buffer.String(); !strings.Contains(got, "**"+target+"**") {
		t.Fatalf("expected formatted markdown retained after closing cell, got %q", got)
	}

	// 7. Combined bold+italic (***word*** -> toggle italic off -> **word**), strike, link button, and embedded backtick code.
	tab.LiveUI.SelectTableCell(0, 0, 0, "word")
	frame()
	cellEd = tab.LiveUI.CellEditor
	cellEd.Select(0, 4)
	frame()
	view.Key(ui.Ctrl, ui.KeyB)
	frame()
	view.Key(ui.Ctrl, ui.KeyI)
	frame()
	if got := cellEd.Buffer.String(); got != "***word***" {
		t.Fatalf("expected ***word***, got %q", got)
	}
	view.Key(ui.Ctrl, ui.KeyI)
	frame()
	if got := cellEd.Buffer.String(); got != "**word**" {
		t.Fatalf("expected italic toggle off to preserve bold (**word**), got %q", got)
	}

	tab.LiveUI.SelectTableCell(0, 0, 0, "a`b")
	frame()
	cellEd = tab.LiveUI.CellEditor
	cellEd.Select(0, 3)
	frame()
	if err := view.Click("行内代码 (Ctrl+E)"); err != nil {
		t.Fatalf("click inline code: %v", err)
	}
	frame()
	if got := cellEd.Buffer.String(); got != "``a`b``" {
		t.Fatalf("expected double-backtick code wrap, got %q", got)
	}
	if err := view.Click("行内代码 (Ctrl+E)"); err != nil {
		t.Fatalf("click inline code toggle off: %v", err)
	}
	frame()
	if got := cellEd.Buffer.String(); got != "a`b" {
		t.Fatalf("expected double-backtick code unwrapped, got %q", got)
	}

	// Link action button in floating bar.
	tab.LiveUI.SelectTableCell(0, 0, 0, "link")
	frame()
	cellEd = tab.LiveUI.CellEditor
	cellEd.Select(0, 4)
	frame()
	if err := view.Click("超链接 (Ctrl+K)"); err != nil {
		t.Fatalf("click link button: %v", err)
	}
	frame()
	if got := cellEd.Buffer.String(); got != "[link](https://)" {
		t.Fatalf("expected link markdown, got %q", got)
	}

	// 8. Inline-math popover cell (CellUsePopover == true): clicking Bold in floating bar must not close popover.
	mathSrc := "| Col |\n| --- |\n| value $x$ |\n"
	ctrl.replaceTabContent(tab, mathSrc, "table-math-pop.md")
	frame()
	tab.LiveUI.SelectTableCell(0, 0, 0, "value $x$")
	frame()
	if !tab.LiveUI.CellUsePopover || !tab.LiveUI.TableCellPopoverOpen {
		t.Fatal("expected inline-math cell to use popover editor")
	}
	cellEd = tab.LiveUI.CellEditor
	cellEd.Select(0, 5) // "value"
	frame()
	if err := view.Click("加粗 (Ctrl+B)"); err != nil {
		t.Fatalf("click bold on popover cell: %v", err)
	}
	frame()
	if tab.LiveUI.TableLine != 0 || !tab.LiveUI.TableCellPopoverOpen {
		t.Fatalf("expected math popover cell to stay open on bold click, TableLine=%d popOpen=%v", tab.LiveUI.TableLine, tab.LiveUI.TableCellPopoverOpen)
	}
	if got := cellEd.Buffer.String(); got != "**value** $x$" {
		t.Fatalf("expected bolded text inside popover cell, got %q", got)
	}

	// Escape closes math-cell popover even while pointer hovers the format bar.
	if bInfo, ok := view.Access("加粗 (Ctrl+B)"); ok {
		view.Move(bInfo.Bounds.X+4, bInfo.Bounds.Y+4)
		frame()
	}
	view.Key(0, ui.KeyEscape)
	frame()
	if tab.LiveUI.TableLine >= 0 {
		t.Fatalf("expected Escape to close popover even while hovering format bar, TableLine=%d", tab.LiveUI.TableLine)
	}

	// 9. Boundary backtick padding and multi-span Case 2 protection.
	btEd := &editor.State{Buffer: editor.NewBuffer("`a")}
	btEd.Select(0, 2)
	if !toggleWrapInEditor(btEd, "`", "`", "code") || btEd.Buffer.String() != "`` `a ``" {
		t.Fatalf("expected padded double-backtick wrap, got %q", btEd.Buffer.String())
	}
	if !toggleWrapInEditor(btEd, "`", "`", "code") || btEd.Buffer.String() != "`a" {
		t.Fatalf("expected padded double-backtick unwrap back to `a, got %q", btEd.Buffer.String())
	}
	multiEd := &editor.State{Buffer: editor.NewBuffer("**a** **b**")}
	multiEd.Select(0, 11)
	if !toggleWrapInEditor(multiEd, "**", "**", "bold") || multiEd.Buffer.String() == "a** **b" {
		t.Fatalf("must not unwrap across two separate bold spans, got %q", multiEd.Buffer.String())
	}
}
