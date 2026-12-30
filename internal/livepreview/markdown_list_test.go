package livepreview

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestListMarkersPreserveSourceAndNestedTasks(t *testing.T) {
	const source = "1. 父项\n    1. **子项**\n        1. 甲\n        1. 乙\n    1. 丙\n1. 丁\n\n- A\n  * B\n    + C\n      - D\n  - [ ] E\n\n~~~\n- example\n~~~"
	b := editor.NewBuffer(source)
	ed := &editor.State{Buffer: b}
	ed.Select(0, b.Len())
	ver := b.Version()
	for _, decimal := range []bool{false, true} {
		dec := Compute(ed, Options{DecimalListNumbers: decimal})
		want := map[int]string{1: "a.", 2: "i.", 3: "ii.", 4: "b.", 5: "2.", 7: "•", 8: "◦", 9: "▪", 10: "▫"}
		if decimal {
			want[1], want[2], want[3], want[4] = "1.1", "1.1.1", "1.1.2", "1.2"
		}
		task := false
		for _, r := range dec.Replacements {
			pos := b.Pos(r.Start)
			if pos.Line == 11 && r.Interactive && pos.Col == 2 {
				task = true
			}
			if pos.Line == 14 {
				t.Fatal("marker in a code fence")
			}
			if r.Text == "" {
				continue
			}
			if r.Text != want[pos.Line] {
				t.Fatalf("line %d: got %q want %q", pos.Line, r.Text, want[pos.Line])
			}
			delete(want, pos.Line)
		}
		if !task || len(want) != 0 {
			t.Fatalf("missing %v or nested task (%t)", want, task)
		}
		if got := CopyMarkdownForSelections(b, ed.Selections()); got != source || b.Version() != ver {
			t.Fatalf("copy or render mutated markdown: %q", got)
		}
	}
}

func TestListMarkersFollowNewText(t *testing.T) {
	b := editor.NewBuffer("1. A\n  1. x\n  2. y\n  3. z")
	ed := &editor.State{Buffer: b}
	ed.Select(b.Len(), b.Len())
	before := Compute(ed, Options{})
	if len(before.Replacements) != 3 || before.Replacements[2].Text != "c." {
		t.Fatal("missing initial ordinal")
	}
	b.EditRemote(editor.Edit{Start: b.Offset(editor.Pos{Line: 2}), End: b.Offset(editor.Pos{Line: 3})})
	after := Compute(ed, Options{})
	if len(after.Replacements) != 2 || after.Replacements[1].Text != "b." {
		t.Fatal("stale ordinal after external deletion")
	}
	if b.String() != "1. A\n  1. x\n  3. z" {
		t.Fatal("source numbering overwritten")
	}
}
