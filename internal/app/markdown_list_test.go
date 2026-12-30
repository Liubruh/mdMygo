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
	src := "1. A\n   1. child\n2. B\n   - C\n3. D\n4. E"
	c.replaceEditorContent(src, "list.md")
	ed := c.Editor
	ed.Select(strings.Index(src, "4. E"), strings.Index(src, "2. B"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) {
		t.Fatal("not handled")
	}
	want := "1. A\n   1. child\n   2. B\n      - C\n   3. D\n2. E"
	if got := ed.Buffer.String(); got != want {
		t.Fatalf("indent: %q", got)
	}
	if sel := ed.Selection(); sel.Head >= sel.Anchor || ed.SelectedText() != "   2. B\n      - C\n   3. D\n" {
		t.Fatalf("selection after indent: %v %q", sel, ed.SelectedText())
	}
	c.handleMarkdownListIndent(c.activeTab(), true)
	if got := ed.Buffer.String(); got != src {
		t.Fatalf("outdent: %q", got)
	}
	ed.Select(strings.Index(src, "B"), strings.Index(src, "B"))
	c.handleMarkdownListIndent(c.activeTab(), false)
	if got := ed.Buffer.String(); got != "1. A\n   1. child\n   2. B\n      - C\n2. D\n3. E" {
		t.Fatalf("single branch: %q", got)
	}
	if !ed.Buffer.Undo() || ed.Buffer.String() != src {
		t.Fatalf("undo: %q", ed.Buffer.String())
	}
}

func TestNestedListMinChildIndentWithTabWidth2(t *testing.T) {
	c, _, _ := newTestController(t)
	c.updateConfig(func(cfg *config.Config) { cfg.TabWidth = 2 })
	cases := []struct {
		name, src, target, want string
	}{
		{"single-digit ordered", "1. A\n2. B", "B", "1. A\n   1. B"},
		{"double-digit ordered", "10. A\n11. B", "B", "10. A\n    1. B"},
		{"unordered", "- A\n- B", "B", "- A\n  - B"},
		{"rejects legacy 2-space ordered child", "1. A\n  1. legacy\n2. B", "B", "1. A\n  1. legacy\n   1. B"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c.replaceEditorContent(tc.src, "list.md")
			pos := strings.Index(tc.src, tc.target)
			c.Editor.Select(pos, pos)
			if !c.handleMarkdownListIndent(c.activeTab(), false) {
				t.Fatal("not handled")
			}
			if got := c.Editor.Buffer.String(); got != tc.want {
				t.Fatalf("want %q, got %q", tc.want, got)
			}
		})
	}
}

func TestNestedListMovesContinuationBlocks(t *testing.T) {
	c, _, _ := newTestController(t)
	c.updateConfig(func(cfg *config.Config) { cfg.TabWidth = 2 })
	src := "- A\n- B\n  continuation\n  - child\n- C"
	c.replaceEditorContent(src, "list.md")
	pos := strings.Index(src, "B")
	c.Editor.Select(pos, pos)
	if !c.handleMarkdownListIndent(c.activeTab(), false) {
		t.Fatal("not handled")
	}
	want := "- A\n  - B\n    continuation\n    - child\n- C"
	if got := c.Editor.Buffer.String(); got != want {
		t.Fatalf("indent: %q", got)
	}
	if !c.handleMarkdownListIndent(c.activeTab(), true) || c.Editor.Buffer.String() != src {
		t.Fatalf("outdent: %q", c.Editor.Buffer.String())
	}

	// Selecting parent together with its continuation line moves the whole branch.
	c.Editor.Select(strings.Index(src, "- B"), strings.Index(src, "  - child"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != want {
		t.Fatalf("selection with continuation: %q", c.Editor.Buffer.String())
	}

	// A separate paragraph indented less than the parent content column must not move.
	separate := "- A\n- B\n\n outside"
	c.replaceEditorContent(separate, "list.md")
	c.Editor.Select(strings.Index(separate, "B"), strings.Index(separate, "B"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != "- A\n  - B\n\n outside" {
		t.Fatalf("separate paragraph moved: %q", c.Editor.Buffer.String())
	}

	// Fenced code markers before the caret must not pollute the reused child indent.
	fenced := "- A\n  ```md\n            - literal\n  ```\n- B"
	c.replaceEditorContent(fenced, "list.md")
	c.Editor.Select(strings.Index(fenced, "B"), strings.Index(fenced, "B"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != "- A\n  ```md\n            - literal\n  ```\n  - B" {
		t.Fatalf("fence marker polluted indent: %q", c.Editor.Buffer.String())
	}

	// Top-level fence separates lists: neither selection nor indent target may cross it.
	topFence := "- A\n```md\n    - literal\n```\n- B"
	c.replaceEditorContent(topFence, "list.md")
	c.Editor.Select(strings.Index(topFence, "B"), strings.Index(topFence, "B"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != "- A\n```md\n    - literal\n```\n  - B" {
		t.Fatalf("top-level fence leaked child indent: %q", c.Editor.Buffer.String())
	}
	crossSel := "- A\n- B\n```md\nfoo\n```\n- C"
	c.replaceEditorContent(crossSel, "list.md")
	c.Editor.Select(strings.Index(crossSel, "- B"), strings.Index(crossSel, "- C")+len("- C"))
	if c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != crossSel {
		t.Fatalf("selection crossed top-level fence: %q", c.Editor.Buffer.String())
	}

	// Adjacent top-level fence immediately after a branch fence must not move with the branch.
	adjFence := "- A\n- B\n  ```md\n  in\n  ```\n```go\nout\n```"
	c.replaceEditorContent(adjFence, "list.md")
	c.Editor.Select(strings.Index(adjFence, "B"), strings.Index(adjFence, "B"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != "- A\n  - B\n    ```md\n    in\n    ```\n```go\nout\n```" {
		t.Fatalf("adjacent top-level fence moved: %q", c.Editor.Buffer.String())
	}
}

func TestNestedListRenumberPastContinuationAndCodeFence(t *testing.T) {
	c, _, _ := newTestController(t)
	v := ui.NewTester(c.View, 1180, 780)
	v.Frame()

	src := "1. A\n   continuation\n2. B"
	c.replaceEditorContent(src, "list.md")
	c.Editor.Select(len("1. A"), len("1. A"))
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	want := "1. A\n2. \n   continuation\n3. B"
	if got := c.Editor.Buffer.String(); got != want {
		t.Fatalf("enter with continuation: want %q, got %q", want, got)
	}
	v.Key(ui.Ctrl, ui.KeyZ)
	v.Frame()
	if got := c.Editor.Buffer.String(); got != src {
		t.Fatalf("undo: want %q, got %q", src, got)
	}

	// A paragraph indented less than the ordered content column separates independent lists.
	separate := "1. A\n\n  outside\n\n7. B"
	c.replaceEditorContent(separate, "list.md")
	c.Editor.Select(len(separate), len(separate))
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := c.Editor.Buffer.String(); got != separate+"\n8. " {
		t.Fatalf("separate lists merged: %q", got)
	}

	// Three-space paragraph is below "10. "'s 4-column content indent and must not break renumbering at changed.
	wideSep := "10. A\n\n   outside\n\n11. B"
	c.replaceEditorContent(wideSep, "list.md")
	c.Editor.Select(len(wideSep), len(wideSep))
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := c.Editor.Buffer.String(); got != wideSep+"\n12. " {
		t.Fatalf("wide-marker separate lists failed: %q", got)
	}

	// Top-level fenced code blocks must separate independent lists in both directions.
	topFenceEnd := "1. A\n2. B\n\n```md\ncode\n```\n\n7. C"
	c.replaceEditorContent(topFenceEnd, "list.md")
	c.Editor.Select(len(topFenceEnd), len(topFenceEnd))
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := c.Editor.Buffer.String(); got != topFenceEnd+"\n8. " {
		t.Fatalf("top-level fence merged list backward: %q", got)
	}

	topFenceFwd := "1. A\n\n```md\n1. literal\n```\n\n1. B"
	c.replaceEditorContent(topFenceFwd, "list.md")
	c.Editor.Select(len("1. A"), len("1. A"))
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := c.Editor.Buffer.String(); got != "1. A\n2. \n\n```md\n1. literal\n```\n\n1. B" {
		t.Fatalf("top-level fence merged list forward: %q", got)
	}

	fenceSrc := "1. A\n   ```md\n   1. literal\n   ```\n2. B"
	c.replaceEditorContent(fenceSrc, "list.md")
	c.Editor.Select(len("1. A"), len("1. A"))
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	fenceWant := "1. A\n2. \n   ```md\n   1. literal\n   ```\n3. B"
	if got := c.Editor.Buffer.String(); got != fenceWant {
		t.Fatalf("enter with code fence: want %q, got %q", fenceWant, got)
	}
}

func TestNestedListToggleLeadingBlankLineRenumbersSiblings(t *testing.T) {
	c, _, _ := newTestController(t)
	src := "\nalpha\nbeta\n1. gamma"
	c.replaceEditorContent(src, "list.md")
	c.Editor.Select(0, strings.Index(src, "1. gamma"))
	c.toggleListPrefix("1. ")
	want := "\n1. alpha\n2. beta\n3. gamma"
	if got := c.Editor.Buffer.String(); got != want {
		t.Fatalf("want %q, got %q", want, got)
	}
}

func TestNestedListPrefixedFenceOpenersAndWhitespaceBody(t *testing.T) {
	c, _, _ := newTestController(t)

	// Closed list-prefixed fence moves only its own branch (default TabWidth=4).
	src := "- A\n- ```\n  code\n  ```\n- C\n\n# Heading"
	c.replaceEditorContent(src, "list.md")
	c.Editor.Select(strings.Index(src, "- ```"), strings.Index(src, "- ```"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) {
		t.Fatal("not handled")
	}
	want := "- A\n    - ```\n      code\n      ```\n- C\n\n# Heading"
	if got := c.Editor.Buffer.String(); got != want {
		t.Fatalf("indent list-prefixed fence: want %q, got %q", want, got)
	}
	if !c.handleMarkdownListIndent(c.activeTab(), true) || c.Editor.Buffer.String() != src {
		t.Fatalf("outdent list-prefixed fence: %q", c.Editor.Buffer.String())
	}

	// Unclosed list-prefixed fence must end at its containing list item boundary,
	// without swallowing sibling items or pairing with a later top-level fence.
	unclosed := "- A\n- ```\n  code\n- C\n\n```\noutside\n```"
	c.replaceEditorContent(unclosed, "list.md")
	c.Editor.Select(strings.Index(unclosed, "- ```"), strings.Index(unclosed, "- ```"))
	wantUnclosed := "- A\n    - ```\n      code\n- C\n\n```\noutside\n```"
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != wantUnclosed {
		t.Fatalf("unclosed list-prefixed fence: %q", c.Editor.Buffer.String())
	}
	// Sibling item "- C" after the unclosed list-prefixed fence must stay editable.
	c.replaceEditorContent(unclosed, "list.md")
	c.Editor.Select(strings.Index(unclosed, "- C"), strings.Index(unclosed, "- C"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != "- A\n- ```\n  code\n    - C\n\n```\noutside\n```" {
		t.Fatalf("sibling after unclosed list-prefixed fence blocked: %q", c.Editor.Buffer.String())
	}

	// Ordinary unclosed fence stays protected through EOF and must not be renumbered.
	c.updateConfig(func(cfg *config.Config) { cfg.TabWidth = 2 })
	ordUnclosed := "1. A\n   1. x\n   2. y\n    ```\n   7. literal"
	c.replaceEditorContent(ordUnclosed, "list.md")
	c.Editor.Select(strings.Index(ordUnclosed, "x"), strings.Index(ordUnclosed, "x"))
	if !c.handleMarkdownListIndent(c.activeTab(), true) || c.Editor.Buffer.String() != "1. A\n2. x\n   1. y\n    ```\n   7. literal" {
		t.Fatalf("ordinary unclosed fence renumbered: %q", c.Editor.Buffer.String())
	}
	c.updateConfig(func(cfg *config.Config) { cfg.TabWidth = 4 })

	// Ordered list-prefixed fence keeps its interior literal on Enter below.
	v := ui.NewTester(c.View, 1180, 780)
	v.Frame()
	ordFence := "1. ```go\n   1. code\n   ```\n2. B"
	c.replaceEditorContent(ordFence, "list.md")
	c.Editor.Select(len(ordFence), len(ordFence))
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := c.Editor.Buffer.String(); got != ordFence+"\n3. " {
		t.Fatalf("ordered list-prefixed fence enter: %q", got)
	}

	// Fence at parent content column ends the inner child list just like a paragraph continuation.
	c.updateConfig(func(cfg *config.Config) { cfg.TabWidth = 2 })
	bookkeep := "1. A\n   1. x\n   2. y\n   ```\n   code\n   ```\n   7. z\n2. C"
	c.replaceEditorContent(bookkeep, "list.md")
	c.Editor.Select(strings.Index(bookkeep, "x"), strings.Index(bookkeep, "x"))
	if !c.handleMarkdownListIndent(c.activeTab(), true) {
		t.Fatal("outdent not handled")
	}
	wantBookkeep := "1. A\n2. x\n   1. y\n   ```\n   code\n   ```\n   7. z\n3. C"
	if got := c.Editor.Buffer.String(); got != wantBookkeep {
		t.Fatalf("fence continuation bookkeeping: want %q, got %q", wantBookkeep, got)
	}

	// Non-empty whitespace-only lines inside an attached fence move with the fence; empty lines stay empty.
	wsFence := "- A\n- B\n  ```\n    \n\n  ```"
	c.replaceEditorContent(wsFence, "list.md")
	c.Editor.Select(strings.Index(wsFence, "B"), strings.Index(wsFence, "B"))
	wantWs := "- A\n  - B\n    ```\n      \n\n    ```"
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != wantWs {
		t.Fatalf("indent whitespace code line: want %q, got %q", wantWs, c.Editor.Buffer.String())
	}
	if !c.handleMarkdownListIndent(c.activeTab(), true) || c.Editor.Buffer.String() != wsFence {
		t.Fatalf("outdent whitespace code line: %q", c.Editor.Buffer.String())
	}

	// TabWidth=2: tab-indented list-prefixed fence protects col-4 interior lines.
	tab2 := "\t- ```\n    1. inside\n    ```"
	c.replaceEditorContent(tab2, "list.md")
	c.Editor.Select(strings.Index(tab2, "inside"), strings.Index(tab2, "inside"))
	if c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != tab2 {
		t.Fatalf("TabWidth=2 bypassed tab-indented list fence: %q", c.Editor.Buffer.String())
	}

	// TabWidth=8: col-6 line exits col-10 tab-indented list fence and remains editable.
	c.updateConfig(func(cfg *config.Config) { cfg.TabWidth = 8 })
	tab8 := "\t- ```\n      1. outside"
	c.replaceEditorContent(tab8, "list.md")
	c.Editor.Select(strings.Index(tab8, "outside"), strings.Index(tab8, "outside"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != "\t- ```\n        1. outside" {
		t.Fatalf("TabWidth=8 falsely blocked outside line: %q", c.Editor.Buffer.String())
	}

	// Full list padding sets containerCol=4 for "-   ```", so "  - C" exits the fence.
	c.updateConfig(func(cfg *config.Config) { cfg.TabWidth = 2 })
	padded := "-   ```\n    code\n  - C"
	c.replaceEditorContent(padded, "list.md")
	c.Editor.Select(strings.Index(padded, "C"), strings.Index(padded, "C"))
	if !c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != "-   ```\n    code\n    - C" {
		t.Fatalf("padded list opener swallowed sibling: %q", c.Editor.Buffer.String())
	}

	// Code line indented 4+ spaces beyond containerCol must not close the fence early.
	deepClose := "- ```\n      ```\n  1. literal\n  ```"
	c.replaceEditorContent(deepClose, "list.md")
	c.Editor.Select(strings.Index(deepClose, "literal"), strings.Index(deepClose, "literal"))
	if c.handleMarkdownListIndent(c.activeTab(), false) || c.Editor.Buffer.String() != deepClose {
		t.Fatalf("deep-indented fence line closed container early: %q", c.Editor.Buffer.String())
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
