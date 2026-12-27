package livepreview

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestTextColorPartialRecolorAndReset(t *testing.T) {
	const src = "前文 甲乙丙丁 后文"
	const red = `<span style="color:#FF0000">`
	const blue = `<span style="color:#0000FF">`
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	selectBackwards := func(target string) {
		i := strings.Index(st.Buffer.String(), target)
		st.Select(i+len(target), i)
	}
	selectBackwards("甲乙丙丁")
	if !SetSelectionTextColor(st, "#f00") || st.Selection().Head > st.Selection().Anchor {
		t.Fatal("expected a backwards selection after applying a color")
	}
	selectBackwards("乙丙")
	if !SetSelectionTextColor(st, "0000ff") || st.SelectedText() != "乙丙" {
		t.Fatalf("lost selection %q", st.SelectedText())
	}
	want := "前文 " + red + "甲</span>" + blue + "乙丙</span>" + red + "丁</span> 后文"
	if got := st.Buffer.String(); got != want {
		t.Fatalf("partial recolor: got %q, want %q", got, want)
	}
	if SetSelectionTextColor(st, "#0000ff") {
		t.Fatal("applying the same color should not create an undo step")
	}
	if !SetSelectionTextColor(st, "") || st.Buffer.String() != strings.Replace(want, blue+"乙丙</span>", "乙丙", 1) {
		t.Fatalf("reset of only the selected text failed: %q", st.Buffer.String())
	}
	st.Select(0, st.Buffer.Len())
	if !SetSelectionTextColor(st, "") || st.Buffer.String() != src {
		t.Fatalf("reset changed plain text: %q", st.Buffer.String())
	}
}

func TestTextColorRespectsMarkdownStructure(t *testing.T) {
	const src = "# 标题\n\n- **加粗** 和 [链接](https://example.com/a)\n- [ ] 任务\n\n```java\nint a = 0;\n```\n\n`code` 和 $x$\n\n![alt](img.png)\n"
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	st.Select(0, st.Buffer.Len())
	if !SetSelectionTextColor(st, "1a2b3c") {
		t.Fatal("expected a color edit")
	}
	const tag = `<span style="color:#1A2B3C">`
	colored := st.Buffer.String()
	for _, fragment := range []string{
		"# " + tag + "标题</span>", "- **" + tag + "加粗</span>**", "[" + tag + "链接</span>](https://example.com/a)",
		"- [ ] " + tag + "任务</span>", "\n\n```java\nint a = 0;\n```\n\n", "`code`", "$x$", "![alt](img.png)",
	} {
		if !strings.Contains(colored, fragment) {
			t.Fatalf("missing %q in %q", fragment, colored)
		}
	}
	if !st.Buffer.Undo() || st.Buffer.String() != src || !st.Buffer.Redo() || st.Buffer.String() != colored {
		t.Fatal("multiline changes must undo and redo in a single step")
	}
	st.Select(0, st.Buffer.Len())
	if !SetSelectionTextColor(st, "") || st.Buffer.String() != src {
		t.Fatalf("reset changed source: %q", st.Buffer.String())
	}
}

func TestTextColorSafety(t *testing.T) {
	const src = "```html\n<span>Test</span>\n```\n\n正文"
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	st.Select(8, 23)
	if SetSelectionTextColor(st, "#fff") {
		t.Fatal("code fence was edited")
	}
	st.Select(strings.Index(src, "正文"), len(src))
	for _, bad := range []string{"#1245", "zxy", "#12345678", `red" onclick="`, "##fff"} {
		if SetSelectionTextColor(st, bad) {
			t.Fatalf("invalid color %q accepted", bad)
		}
	}
	st.ReadOnly = true
	if SetSelectionTextColor(st, "#abc") || st.Buffer.String() != src || st.Buffer.CanUndo() {
		t.Fatal("read-only or invalid edit changed source")
	}
}

func TestTextColorInEditorKeepsCharactersSelectable(t *testing.T) {
	const md = `普通 <span style="color:#FF0000">中文🌈</span> [<span style="color:#FF0000">链接</span>](link)`
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, st.Buffer.Len())
	dec := Compute(st, Options{})
	var colored strings.Builder
	for _, r := range dec.Replacements {
		if r.Color == ui.RGB(255, 0, 0) {
			if st.Buffer.Slice(r.Start, r.End) != r.Text || len([]rune(r.Text)) != 1 {
				t.Fatalf("unexpected character replacement %+v", r)
			}
			colored.WriteString(r.Text)
		}
	}
	if colored.String() != "中文🌈链接" || len(dec.Blocks) != 0 {
		t.Fatalf("expected inline color, got %q and %d blocks", colored.String(), len(dec.Blocks))
	}
}
