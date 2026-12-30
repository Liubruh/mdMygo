package app

import (
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestNestedListEditing(t *testing.T) {
	c, _, _ := newTestController(t)
	v := ui.NewTester(c.View, 1180, 780)
	v.Frame()
	set := func(src string, off int) {
		c.replaceEditorContent(src, "list.md")
		c.Editor.Select(off, off)
		v.Frame()
	}
	check := func(want string, label string) {
		t.Helper()
		v.Frame()
		if got := c.Editor.Buffer.String(); got != want {
			t.Fatalf("want %q, got %q", want, got)
		}
		if label == "" {
			return
		}
		for _, r := range c.Editor.Replacements() {
			if r.Text == label {
				return
			}
		}
		t.Fatalf("missing %q in %#v", label, c.Editor.Replacements())
	}
	set("1. 父项", len("1. 父项"))
	v.Key(0, ui.KeyEnter)
	check("1. 父项\n2. ", "")
	v.Key(0, ui.KeyTab)
	check("1. 父项\n    1. ", "a.")
	v.Type("子项")
	v.Key(0, ui.KeyEnter)
	check("1. 父项\n    1. 子项\n    2. ", "b.")
	v.Key(0, ui.KeyTab)
	check("1. 父项\n    1. 子项\n        1. ", "i.")
	v.Type("孙项")
	v.Key(0, ui.KeyEnter)
	src := "1. 父项\n    1. 子项\n        1. 孙项\n        2. "
	check(src, "ii.")
	before := c.Editor.Buffer.Version()
	c.updateConfig(func(cfg *config.Config) { cfg.DecimalListNumbers = true })
	check(src, "1.1.2")
	if c.Editor.Buffer.Version() != before {
		t.Fatal("style switch edited Markdown")
	}
	v.Key(ui.Shift, ui.KeyTab)
	check("1. 父项\n    1. 子项\n        1. 孙项\n    2. ", "1.2")
	v.Key(0, ui.KeyEnter)
	check("1. 父项\n    1. 子项\n        1. 孙项\n2. ", "")
	v.Key(0, ui.KeyEnter)
	check("1. 父项\n    1. 子项\n        1. 孙项\n", "")

	// Inserting before a sibling updates later numbers in the same undo step.
	src = "9. A\n10. B\n11. C\n\n# 下节\n6. D"
	set(src, len("9. A"))
	v.Key(0, ui.KeyEnter)
	check("9. A\n10. \n11. B\n12. C\n\n# 下节\n6. D", "")
	if c.Editor.Cursor() != len("9. A\n10. ") {
		t.Fatalf("caret: %v", c.Editor.CursorPos())
	}
	v.Key(ui.Ctrl, ui.KeyZ)
	check(src, "")

	// 删除完整列表项后，后续同级项接号，其他父项下的子列表保持原文。
	src = "1. A\n    1. a\n    2. b\n    3. c\n2. B\n    1. x\n    1. y"
	set(src, 0)
	c.Editor.Select(strings.Index(src, "    2. b"), strings.Index(src, "    3. c"))
	v.Key(0, ui.KeyDelete)
	check("1. A\n    1. a\n    2. c\n2. B\n    1. x\n    1. y", "1.2")
	v.Key(ui.Ctrl, ui.KeyZ)
	check(src, "1.3")
	c.Editor.Select(strings.Index(src, "    1. a"), strings.Index(src, "    2. b"))
	v.Key(0, ui.KeyBackspace)
	check("1. A\n    1. b\n    2. c\n2. B\n    1. x\n    1. y", "1.2")
}

func TestNestedListIndentPreservesSubtreeAndSelection(t *testing.T) {
	c, _, _ := newTestController(t)
	src := "1. A\n  1. child\n2. B\n  - C\n3. D\n4. E"
	c.replaceEditorContent(src, "list.md")
	ed := c.Editor
	ed.Select(strings.Index(src, "4. E"), strings.Index(src, "2. B"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) {
		t.Fatal("not handled")
	}
	want := "1. A\n  1. child\n  2. B\n    - C\n  3. D\n2. E"
	if got := ed.Buffer.String(); got != want {
		t.Fatalf("indent: %q", got)
	}
	if sel := ed.Selection(); sel.Head >= sel.Anchor || ed.SelectedText() != "  2. B\n    - C\n  3. D\n" {
		t.Fatalf("selection after indent: %v %q", sel, ed.SelectedText())
	}
	c.handleMarkdownListIndent(c.activeTab(), true)
	if got := ed.Buffer.String(); got != src {
		t.Fatalf("outdent: %q", got)
	}
	ed.Select(strings.Index(src, "B"), strings.Index(src, "B"))
	c.handleMarkdownListIndent(c.activeTab(), false)
	if got := ed.Buffer.String(); got != "1. A\n  1. child\n  2. B\n    - C\n2. D\n3. E" {
		t.Fatalf("single branch: %q", got)
	}
	if !ed.Buffer.Undo() || ed.Buffer.String() != src {
		t.Fatalf("undo: %q", ed.Buffer.String())
	}
}

func TestNestedListProtectedBlocks(t *testing.T) {
	c, _, _ := newTestController(t)
	for _, src := range []string{"~~~md\n1. x\n~~~", "$$\n1. x\n$$", "---\ntags:\n  - x\n---"} {
		c.replaceEditorContent(src, "test.md")
		pos := strings.Index(src, "x")
		c.Editor.Select(pos, pos)
		if c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != src {
			t.Errorf("changed %q", src)
		}
	}
}

func TestNestedListBulkToggle(t *testing.T) {
	c, _, _ := newTestController(t)
	v := ui.NewTester(c.View, 1180, 780)
	v.Frame()
	src := "领券\n    **校验**\n        查库存\n    发券\n结束"
	c.replaceEditorContent(src, "list.md")
	ed := c.Editor
	ed.Select(0, ed.Buffer.Len())
	v.Frame()
	check := func(want string) {
		t.Helper()
		v.Frame()
		if got := ed.Buffer.String(); got != want {
			t.Fatalf("want %q, got %q", want, got)
		}
	}
	v.Key(ui.Ctrl|ui.Shift, ui.KeyO)
	check("1. 领券\n    1. **校验**\n        1. 查库存\n    2. 发券\n2. 结束")
	v.Key(ui.Ctrl|ui.Shift, ui.KeyU)
	check("- 领券\n    - **校验**\n        - 查库存\n    - 发券\n- 结束")
	v.Key(ui.Ctrl|ui.Shift, ui.KeyU)
	check(src)

	c.replaceEditorContent("1. A\n    1. B\n    2. C\n    3. D\n2. E", "list.md")
	ed.Select(len("1. A\n    1. B"), len("1. A\n    1. B"))
	v.Frame()
	v.Key(ui.Shift, ui.KeyTab)
	check("1. A\n2. B\n    1. C\n    2. D\n3. E")
}
