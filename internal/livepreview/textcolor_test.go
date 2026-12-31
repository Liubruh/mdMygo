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

func TestTextColorInlineClassifierMatchesRendererExclusions(t *testing.T) {
	const wrappedLink = `<span style="color:#FF0000">a [label](url)</span>`
	st := &editor.State{Buffer: editor.NewBuffer(wrappedLink + "\nother")}
	otherPos := st.Buffer.Offset(editor.Pos{Line: 1})
	st.Select(otherPos, otherPos)
	dec := Compute(st, Options{})
	if len(dec.Blocks) != 1 {
		t.Fatalf("expected rich block for color wrapper containing markdown link, got %d blocks and %+v", len(dec.Blocks), dec.Replacements)
	}

	const linkWrappedColor = `[<span style="color:#FF0000">链接</span>](link)`
	st2 := &editor.State{Buffer: editor.NewBuffer(linkWrappedColor + "\nother")}
	otherPos2 := st2.Buffer.Offset(editor.Pos{Line: 1})
	st2.Select(otherPos2, otherPos2)
	dec2 := Compute(st2, Options{})
	if len(dec2.Blocks) != 0 {
		t.Fatalf("expected inline rendering for colored text inside link label, got %d blocks", len(dec2.Blocks))
	}
	var colored strings.Builder
	for _, r := range dec2.Replacements {
		if r.Color == ui.RGB(255, 0, 0) {
			colored.WriteString(r.Text)
		}
	}
	if colored.String() != "链接" {
		t.Fatalf("expected colored link label, got %q", colored.String())
	}
}

func TestTextColorPreservesEntityDecoding(t *testing.T) {
	const src = `prefix <span style="color:#FF0000">A &amp; B</span> suffix`
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	st.Select(0, 0)
	dec := Compute(st, Options{})
	st.SetReplacements(dec.Replacements)
	entStart := strings.Index(src, "&amp;")
	entEnd := entStart + len("&amp;")
	foundEntity := false
	for _, r := range st.Replacements() {
		if r.Start == entStart && r.End == entEnd {
			if r.Text != "&" || r.Color != ui.RGB(255, 0, 0) {
				t.Fatalf("unexpected entity replacement %+v", r)
			}
			foundEntity = true
		}
	}
	if !foundEntity {
		t.Fatalf("entity replacement discarded or missing: %+v", st.Replacements())
	}

	stCaret := &editor.State{Buffer: editor.NewBuffer(src)}
	stCaret.Select(entStart+1, entStart+1)
	decCaret := Compute(stCaret, Options{})
	stCaret.SetReplacements(decCaret.Replacements)
	for _, r := range stCaret.Replacements() {
		if r.Start == entStart && r.End == entEnd && r.Text == "&" {
			t.Fatalf("expected raw entity when caret touches it, got %+v", r)
		}
	}

	const escapedSrc = `prefix <span style="color:#FF0000">A \&amp; B</span> suffix`
	stEsc := &editor.State{Buffer: editor.NewBuffer(escapedSrc)}
	stEsc.Select(0, 0)
	decEsc := Compute(stEsc, Options{})
	stEsc.SetReplacements(decEsc.Replacements)
	escAmp := strings.Index(escapedSrc, "&amp;")
	for _, r := range stEsc.Replacements() {
		if r.Start == escAmp && r.End == escAmp+len("&amp;") && r.Text == "&" {
			t.Fatalf("escaped entity must not be decoded: %+v", r)
		}
	}
}

func TestTextColorDoesNotSplitEscapesOrEntities(t *testing.T) {
	selectText := func(st *editor.State, target string) {
		idx := strings.Index(st.Buffer.String(), target)
		if idx < 0 {
			t.Fatalf("missing %q in %q", target, st.Buffer.String())
		}
		st.Select(idx, idx+len(target))
	}

	for _, tc := range []struct {
		src, sel string
		wantOK   bool
		wantOut  string
	}{
		{`a\*b`, `*`, false, `a\*b`},
		{`a\*b`, `a\`, false, `a\*b`},
		{`a\*b`, `\*`, true, `a<span style="color:#FF0000">\*</span>b`},
		{`a\*b`, `a\*b`, true, `<span style="color:#FF0000">a\*b</span>`},
		{`&amp;`, `amp`, false, `&amp;`},
		{`A &amp; B`, `A &am`, false, `A &amp; B`},
		{`&amp;`, `&amp;`, true, `<span style="color:#FF0000">&amp;</span>`},
		{`foo\`, `foo\`, false, `foo\`},
		{`**b`, `*`, false, `**b`},
		{`__b`, `_`, false, `__b`},
		{`~~b`, `~`, false, `~~b`},
		{`a **b`, `**`, true, `a <span style="color:#FF0000">**</span>b`},
	} {
		st := &editor.State{Buffer: editor.NewBuffer(tc.src)}
		selectText(st, tc.sel)
		if gotOK := SetSelectionTextColor(st, "#FF0000"); gotOK != tc.wantOK || st.Buffer.String() != tc.wantOut {
			t.Fatalf("src=%q sel=%q: got (%v, %q), want (%v, %q)", tc.src, tc.sel, gotOK, st.Buffer.String(), tc.wantOK, tc.wantOut)
		}
	}

	const wrappedEsc = `<span style="color:#FF0000">a\*b</span>`
	st := &editor.State{Buffer: editor.NewBuffer(wrappedEsc)}
	selectText(st, `*`)
	if SetSelectionTextColor(st, "") || st.Buffer.String() != wrappedEsc {
		t.Fatalf("partial reset must not split escape: %q", st.Buffer.String())
	}
	selectText(st, `a\*b`)
	if !SetSelectionTextColor(st, "") || st.Buffer.String() != `a\*b` {
		t.Fatalf("full reset failed: %q", st.Buffer.String())
	}
}

func TestTextColorExcludesProtectedWithoutSkippingProse(t *testing.T) {
	const red = `<span style="color:#FF0000">`
	for _, tc := range []struct {
		src, want string
	}{
		{`before [[page]] after`, red + `before</span> [[page]] ` + red + `after</span>`},
		{`before [^1] after`, red + `before</span> [^1] ` + red + `after</span>`},
		{`before ![alt](img.png) after`, red + `before</span> ![alt](img.png) ` + red + `after</span>`},
	} {
		st := &editor.State{Buffer: editor.NewBuffer(tc.src)}
		st.Select(0, st.Buffer.Len())
		if !SetSelectionTextColor(st, "#FF0000") || st.Buffer.String() != tc.want {
			t.Fatalf("color %q: got %q, want %q", tc.src, st.Buffer.String(), tc.want)
		}
		if !SetSelectionTextColor(st, "") || st.Buffer.String() != tc.src {
			t.Fatalf("reset %q failed: got %q", tc.src, st.Buffer.String())
		}
	}

	st := &editor.State{Buffer: editor.NewBuffer(`[[page]]`)}
	st.Select(0, st.Buffer.Len())
	if SetSelectionTextColor(st, "#FF0000") {
		t.Fatalf("protected wikilink alone must not be colored: %q", st.Buffer.String())
	}
}

func TestTextColorResetAndRecolorWithMarkdownFormatting(t *testing.T) {
	const red = `<span style="color:#FF0000">`
	const blue = `<span style="color:#0000FF">`
	selectText := func(st *editor.State, target string) {
		s := st.Buffer.String()
		bodyOff := strings.Index(s, ">") + 1
		idx := strings.Index(s[bodyOff:], target)
		if idx < 0 {
			t.Fatalf("missing %q in %q", target, s)
		}
		idx += bodyOff
		st.Select(idx, idx+len(target))
	}

	const src = red + `a **bold** b</span>`
	for _, tc := range []struct {
		in, sel, color, want string
	}{
		{src, `a **bold** b`, "", `a **bold** b`},
		{src, `a **bold** b`, "#0000FF", blue + `a **bold** b</span>`},
		{src, `bold`, "", red + `a </span>**bold**<span style="color:#FF0000"> b</span>`},
		{src, `bold`, "#0000FF", red + `a </span>**<span style="color:#0000FF">bold</span>**<span style="color:#FF0000"> b</span>`},
		{src, `ol`, "", red + `a </span>**<span style="color:#FF0000">b</span>ol<span style="color:#FF0000">d</span>**<span style="color:#FF0000"> b</span>`},
		{red + `**bold**</span>`, `bold`, "", `**bold**`},
	} {
		st := &editor.State{Buffer: editor.NewBuffer(tc.in)}
		selectText(st, tc.sel)
		if !SetSelectionTextColor(st, tc.color) || st.Buffer.String() != tc.want {
			t.Fatalf("in=%q sel=%q color=%q: got %q, want %q", tc.in, tc.sel, tc.color, st.Buffer.String(), tc.want)
		}
	}

	const litStars = red + `a <u>x</u> **b</span>`
	stStar := &editor.State{Buffer: editor.NewBuffer(litStars)}
	selectText(stStar, `*`)
	if SetSelectionTextColor(stStar, "") || stStar.Buffer.String() != litStars {
		t.Fatalf("splitting literal ** delimiter must be rejected: %q", stStar.Buffer.String())
	}
	var parsed strings.Builder
	for _, seg := range parseInlineMarkdownSegs(stStar.Buffer.String()) {
		parsed.WriteString(seg.text)
	}
	if parsed.String() != "a x **b" {
		t.Fatalf("expected parsed text %q, got %q", "a x **b", parsed.String())
	}
	selectText(stStar, `**b`)
	wantStarsReset := red + `a </span><u><span style="color:#FF0000">x</span></u> **b`
	if !SetSelectionTextColor(stStar, "") || stStar.Buffer.String() != wantStarsReset {
		t.Fatalf("resetting full **b failed: got %q, want %q", stStar.Buffer.String(), wantStarsReset)
	}
}

func TestTextColorPreservesSelectionOnAlreadyColoredText(t *testing.T) {
	const red = `<span style="color:#FF0000">`
	for _, tc := range []struct {
		src       string
		backwards bool
		wantPlain string
	}{
		{red + `A</span> B`, false, `A B`},
		{`A ` + red + `B</span>`, false, `A B`},
		{red + `A</span> B`, true, `A B`},
	} {
		st := &editor.State{Buffer: editor.NewBuffer(tc.src)}
		if tc.backwards {
			st.Select(st.Buffer.Len(), 0)
		} else {
			st.Select(0, st.Buffer.Len())
		}
		if !SetSelectionTextColor(st, "#FF0000") {
			t.Fatalf("expected edit for %q", tc.src)
		}
		if tc.backwards && st.Selection().Head > st.Selection().Anchor {
			t.Fatalf("expected backwards selection preserved for %q", tc.src)
		}
		if !SetSelectionTextColor(st, "") || st.Buffer.String() != tc.wantPlain {
			t.Fatalf("reset after same-color apply for %q: got %q, want %q", tc.src, st.Buffer.String(), tc.wantPlain)
		}
	}
}

func TestTextColorHTMLCodeAndNestedWrappers(t *testing.T) {
	const red = `<span style="color:#FF0000">`
	const blue = `<span style="color:#0000FF">`
	const green = `<span style="color:#00FF00">`
	selectBody := func(st *editor.State, target string) {
		s := st.Buffer.String()
		off := strings.LastIndex(s, ">") + 1
		idx := strings.Index(s[off:], target)
		if idx < 0 {
			// Fallback to searching after the first '>' for multi-tag bodies.
			off = strings.Index(s, ">") + 1
			idx = strings.Index(s[off:], target)
		}
		if idx < 0 {
			t.Fatalf("missing %q in %q", target, s)
		}
		idx += off
		st.Select(idx, idx+len(target))
	}

	const withHTMLCode = red + `a <code>x</code> b</span>`
	stCode := &editor.State{Buffer: editor.NewBuffer(withHTMLCode)}
	selectBody(stCode, `a`)
	if !SetSelectionTextColor(stCode, "") {
		t.Fatal("expected edit when resetting prose beside HTML code")
	}
	if strings.Contains(stCode.Buffer.String(), `<code><span`) || strings.Contains(stCode.Buffer.String(), `</span></code>`) {
		t.Fatalf("injected color span inside HTML code element: %q", stCode.Buffer.String())
	}
	wantCode := `a ` + red + `<code>x</code></span>` + red + ` b</span>`
	if stCode.Buffer.String() != wantCode {
		t.Fatalf("HTML code reset: got %q, want %q", stCode.Buffer.String(), wantCode)
	}

	const nested = red + `a ` + blue + `b</span> c</span>`
	for _, tc := range []struct {
		sel, color string
		wantOK     bool
		wantOut    string
	}{
		{`b`, "", true, red + `a </span>b` + red + ` c</span>`},
		{`b`, "#00FF00", true, red + `a ` + green + `b</span> c</span>`},
		{`b`, "#0000FF", false, nested},
		{`a`, "", true, `a ` + blue + `b</span>` + red + ` c</span>`},
	} {
		st := &editor.State{Buffer: editor.NewBuffer(nested)}
		s := st.Buffer.String()
		var idx int
		if tc.sel == `b` {
			idx = strings.Index(s, blue) + len(blue)
		} else {
			idx = strings.Index(s, red) + len(red)
		}
		st.Select(idx, idx+len(tc.sel))
		if gotOK := SetSelectionTextColor(st, tc.color); gotOK != tc.wantOK || st.Buffer.String() != tc.wantOut {
			t.Fatalf("nested sel=%q color=%q: got (%v, %q), want (%v, %q)", tc.sel, tc.color, gotOK, st.Buffer.String(), tc.wantOK, tc.wantOut)
		}
	}

	const brSrc = `foo<br>bar`
	stBR := &editor.State{Buffer: editor.NewBuffer(brSrc)}
	brIdx := strings.Index(brSrc, `foo<b`)
	stBR.Select(brIdx, brIdx+len(`foo<b`))
	if SetSelectionTextColor(stBR, "#FF0000") || stBR.Buffer.String() != brSrc {
		t.Fatalf("partial <br> split must be rejected: %q", stBR.Buffer.String())
	}
	stBR.Select(0, stBR.Buffer.Len())
	if !SetSelectionTextColor(stBR, "#FF0000") || stBR.Buffer.String() != red+brSrc+`</span>` {
		t.Fatalf("full <br> line color failed: %q", stBR.Buffer.String())
	}

	const withBacktick = red + "a `code` b</span>"
	stBTFull := &editor.State{Buffer: editor.NewBuffer(withBacktick)}
	selectBody(stBTFull, "a `code` b")
	if !SetSelectionTextColor(stBTFull, "") || stBTFull.Buffer.String() != "a `code` b" {
		t.Fatalf("full backtick wrapper reset failed: %q", stBTFull.Buffer.String())
	}
	stBTPart := &editor.State{Buffer: editor.NewBuffer(withBacktick)}
	selectBody(stBTPart, "a")
	if !SetSelectionTextColor(stBTPart, "") || stBTPart.Buffer.String() != "a "+red+"`code`</span>"+red+" b</span>" {
		t.Fatalf("partial backtick wrapper reset failed: %q", stBTPart.Buffer.String())
	}

	for _, tc := range []struct {
		src, want string
	}{
		{red + "a <code>`x`</code> b</span>", "a " + red + "<code>`x`</code></span>" + red + " b</span>"},
		{red + `a <code>$x$</code> b</span>`, `a ` + red + `<code>$x$</code></span>` + red + ` b</span>`},
	} {
		stHC := &editor.State{Buffer: editor.NewBuffer(tc.src)}
		selectBody(stHC, "a")
		if !SetSelectionTextColor(stHC, "") || stHC.Buffer.String() != tc.want {
			t.Fatalf("HTML code with md syntax %q: got %q, want %q", tc.src, stHC.Buffer.String(), tc.want)
		}
	}

	const crossNested = red + `a **b ` + blue + `c** d</span></span>`
	stCross := &editor.State{Buffer: editor.NewBuffer(crossNested)}
	bIdx := strings.Index(crossNested, "b ")
	stCross.Select(bIdx, bIdx+1)
	if SetSelectionTextColor(stCross, "") || stCross.Buffer.String() != crossNested || stCross.Selection().Start() != bIdx || stCross.Selection().End() != bIdx+1 {
		t.Fatalf("malformed cross-nested wrapper must be left intact: got (%q, sel=%v..%v)", stCross.Buffer.String(), stCross.Selection().Start(), stCross.Selection().End())
	}

	const withImage = red + `a ![alt](img.png) b</span>`
	stImgReset := &editor.State{Buffer: editor.NewBuffer(withImage)}
	selectBody(stImgReset, "a")
	wantImgReset := `a ![alt](img.png)` + red + ` b</span>`
	if !SetSelectionTextColor(stImgReset, "") || stImgReset.Buffer.String() != wantImgReset {
		t.Fatalf("partial reset beside image: got %q, want %q", stImgReset.Buffer.String(), wantImgReset)
	}
	stImgRecolor := &editor.State{Buffer: editor.NewBuffer(withImage)}
	selectBody(stImgRecolor, "a")
	wantImgRecolor := blue + `a</span> ![alt](img.png)` + red + ` b</span>`
	if !SetSelectionTextColor(stImgRecolor, "#0000FF") || stImgRecolor.Buffer.String() != wantImgRecolor {
		t.Fatalf("partial recolor beside image: got %q, want %q", stImgRecolor.Buffer.String(), wantImgRecolor)
	}

	for _, src := range []string{
		red + "a ```x``</span>",
		red + "a \\```x``</span>",
	} {
		stTicks := &editor.State{Buffer: editor.NewBuffer(src)}
		selectBody(stTicks, "a")
		if !SetSelectionTextColor(stTicks, "") {
			t.Fatalf("expected edit for %q", src)
		}
		got := stTicks.Buffer.String()
		if strings.Contains(got, red+red) || strings.Contains(got, `\<span`) {
			t.Fatalf("corrupted backticks for %q: got %q", src, got)
		}
	}
}

func TestTextColorIncludesInlineCodeAndMath(t *testing.T) {
	const red = `<span style="color:#EF4444">`
	const blue = `<span style="color:#0000FF">`
	wantRed := ui.Hex("#EF4444")

	// 1. Coloring prose containing inline code wraps outside backticks and renders all runes red inline.
	const src = "以 `//` 开头的文字叫作注释（comment）"
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	st.Select(0, st.Buffer.Len())
	if !SetSelectionTextColor(st, "#EF4444") {
		t.Fatal("expected color edit on inline code line")
	}
	colored := st.Buffer.String()
	wantColored := red + "以</span> " + red + "`//`</span> " + red + "开头的文字叫作注释（comment）</span>"
	if colored != wantColored {
		t.Fatalf("got %q, want %q", colored, wantColored)
	}
	// Also test the single-wrapper form from Issue #15 directly (<span ...>以 `//` ...</span>).
	for _, tc := range []struct {
		name, md string
	}{
		{"multi_span", colored},
		{"single_span", red + src + `</span>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stC := &editor.State{Buffer: editor.NewBuffer(tc.md)}
			stC.Select(0, 0)
			dec := Compute(stC, Options{})
			if len(dec.Blocks) != 0 {
				t.Fatalf("expected inline rendering for colored inline code, got %d blocks", len(dec.Blocks))
			}
			// Verify zero overlapping Replacement ranges and red color covers "//".
			var slashColored strings.Builder
			for i := 0; i < len(dec.Replacements); i++ {
				r := dec.Replacements[i]
				for j := i + 1; j < len(dec.Replacements); j++ {
					o := dec.Replacements[j]
					if r.Start < o.End && o.Start < r.End {
						t.Fatalf("overlapping replacements: %+v vs %+v", r, o)
					}
				}
				if r.Color == wantRed && r.Text != "" {
					slashColored.WriteString(r.Text)
				}
			}
			if !strings.Contains(slashColored.String(), "//") {
				t.Fatalf("expected inline code // colored red, got %q", slashColored.String())
			}
			if len(dec.TextBackgrounds) == 0 {
				t.Fatal("expected inlineCodeBg TextBackground for //")
			}
		})
	}
	st.Select(0, st.Buffer.Len())
	if !SetSelectionTextColor(st, "") || st.Buffer.String() != src {
		t.Fatalf("reset failed: got %q, want %q", st.Buffer.String(), src)
	}

	// 2. Recoloring/resetting only the inline code inside an existing color span wraps outside backticks.
	const wrappedBT = red + "a `//` b</span>"
	stRe := &editor.State{Buffer: editor.NewBuffer(wrappedBT)}
	idx := strings.Index(wrappedBT, "//")
	stRe.Select(idx, idx+2)
	if !SetSelectionTextColor(stRe, "#0000FF") {
		t.Fatal("expected recolor edit on inline code")
	}
	if got, want := stRe.Buffer.String(), red+"a </span>"+blue+"`//`</span>"+red+" b</span>"; got != want {
		t.Fatalf("recolor got %q, want %q", got, want)
	}
	if !SetSelectionTextColor(stRe, "") {
		t.Fatal("expected reset edit on inline code")
	}
	if got, want := stRe.Buffer.String(), red+"a </span>`//`"+red+" b</span>"; got != want {
		t.Fatalf("reset got %q, want %q", got, want)
	}

	// 3. HTML <code> inside color span renders red both off-caret (rich block) and on-caret (inline),
	//    and selecting <code>//</code> wraps outside <code>.
	const htmlCodePlain = `<code>//</code>`
	stHC := &editor.State{Buffer: editor.NewBuffer(htmlCodePlain)}
	stHC.Select(0, stHC.Buffer.Len())
	if !SetSelectionTextColor(stHC, "#EF4444") {
		t.Fatal("expected color edit on HTML <code>")
	}
	if got, want := stHC.Buffer.String(), red+htmlCodePlain+`</span>`; got != want {
		t.Fatalf("HTML code color got %q, want %q", got, want)
	}
	stHCOff := &editor.State{Buffer: editor.NewBuffer(red + htmlCodePlain + "</span>\nnext")}
	stHCOff.Select(stHCOff.Buffer.Len(), stHCOff.Buffer.Len())
	if d := Compute(stHCOff, Options{}); len(d.Blocks) != 1 {
		t.Fatalf("expected rich block off-caret for colored <code>, got %d blocks", len(d.Blocks))
	}
	stHCOn := &editor.State{Buffer: editor.NewBuffer(red + htmlCodePlain + "</span>\nnext")}
	stHCOn.Select(0, 0)
	dOn := Compute(stHCOn, Options{})
	var hcRed strings.Builder
	for _, r := range dOn.Replacements {
		if r.Color == wantRed {
			hcRed.WriteString(r.Text)
		}
	}
	if hcRed.String() != "//" || len(dOn.TextBackgrounds) == 0 {
		t.Fatalf("expected red inline replacement and background for on-caret <code>, got %q bg=%d", hcRed.String(), len(dOn.TextBackgrounds))
	}

	// 4. Inline math inside color span inherits color on Step 9 replacement and wraps outside $x$.
	const mathSrc = `$x$`
	stMath := &editor.State{Buffer: editor.NewBuffer(mathSrc)}
	stMath.Select(0, stMath.Buffer.Len())
	if !SetSelectionTextColor(stMath, "#EF4444") || stMath.Buffer.String() != red+mathSrc+`</span>` {
		t.Fatalf("math color got %q", stMath.Buffer.String())
	}
	stMath.Select(0, 0)
	dMath := Compute(stMath, Options{})
	foundMathRed := false
	for _, r := range dMath.Replacements {
		if r.Color == wantRed && r.Text != "" {
			foundMathRed = true
		}
	}
	if !foundMathRed {
		t.Fatalf("expected inline math replacement to inherit red color, got %+v", dMath.Replacements)
	}

	// 5. Literal HTML inside backticks must NOT be parsed as a color tag, even when wrapped in a color span.
	const litHTML = "`" + red + "x</span>`"
	stLit := &editor.State{Buffer: editor.NewBuffer(litHTML)}
	stLit.Select(0, 0)
	dLit := Compute(stLit, Options{})
	for _, r := range dLit.Replacements {
		if r.Color == wantRed {
			t.Fatalf("literal HTML inside backticks must not be parsed as color tag: %+v", r)
		}
	}
	for _, inner := range []string{"`</span>`", "`<span>`"} {
		wrapped := red + inner + "</span>"
		stW := &editor.State{Buffer: editor.NewBuffer(wrapped)}
		stW.Select(0, 0)
		dW := Compute(stW, Options{})
		var coloredTxt strings.Builder
		for _, r := range dW.Replacements {
			if r.Color == wantRed {
				coloredTxt.WriteString(r.Text)
			}
		}
		if !strings.Contains(coloredTxt.String(), strings.Trim(inner, "`")) {
			t.Fatalf("expected wrapped literal tag %q colored red, got %q", wrapped, coloredTxt.String())
		}
		stW.Select(0, stW.Buffer.Len())
		if !SetSelectionTextColor(stW, "") || stW.Buffer.String() != inner {
			t.Fatalf("resetting wrapped literal tag %q failed: got %q", wrapped, stW.Buffer.String())
		}
	}

	// 6. Colored wrapper containing both inline code and a Markdown link has zero overlapping replacements on-caret.
	const codeAndLink = red + "`code` [label](https://example.com)</span>"
	stCL := &editor.State{Buffer: editor.NewBuffer(codeAndLink)}
	stCL.Select(0, 0)
	dCL := Compute(stCL, Options{OnOpenLink: func(string) {}})
	for i := 0; i < len(dCL.Replacements); i++ {
		r := dCL.Replacements[i]
		for j := i + 1; j < len(dCL.Replacements); j++ {
			o := dCL.Replacements[j]
			if r.Start < o.End && o.Start < r.End {
				t.Fatalf("overlapping replacements on code+link: %+v vs %+v", r, o)
			}
		}
	}

	// 7. Partial reset beside a protected image containing $x$ must not inject tags inside image syntax.
	const imgMath = red + "a ![$x$](img.png) b</span>"
	stIM := &editor.State{Buffer: editor.NewBuffer(imgMath)}
	aPos := strings.Index(imgMath, "a ")
	stIM.Select(aPos, aPos+1)
	if !SetSelectionTextColor(stIM, "") {
		t.Fatal("expected reset edit for 'a' beside image with math")
	}
	if got := stIM.Buffer.String(); got != "a ![$x$](img.png)"+red+" b</span>" {
		t.Fatalf("partial reset injected tags inside image syntax: got %q", got)
	}

	// 8. Colored HTML <code> containing $x$ or <!-- c --> keeps literal code colored with zero overlaps.
	for _, tc := range []struct {
		name, md, wantCode string
		caret              int
	}{
		{"math_on_caret", red + `<code>$x$</code></span>`, `$x$`, 0},
		{"math_in_task_off_caret", `- [ ] ` + red + `<code>$x$</code></span>`, `$x$`, -1},
		{"comment_on_caret", red + `<code><!-- c --></code></span>`, `<!-- c -->`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stC := &editor.State{Buffer: editor.NewBuffer(tc.md)}
			if tc.caret >= 0 {
				stC.Select(tc.caret, tc.caret)
			} else {
				stC.Select(stC.Buffer.Len(), stC.Buffer.Len())
			}
			d := Compute(stC, Options{})
			var codeRed strings.Builder
			for i := 0; i < len(d.Replacements); i++ {
				r := d.Replacements[i]
				for j := i + 1; j < len(d.Replacements); j++ {
					o := d.Replacements[j]
					if r.Start < o.End && o.Start < r.End {
						t.Fatalf("overlapping replacements: %+v vs %+v", r, o)
					}
				}
				if r.Color == wantRed {
					codeRed.WriteString(r.Text)
				}
			}
			if codeRed.String() != tc.wantCode {
				t.Fatalf("got literal red code %q, want %q", codeRed.String(), tc.wantCode)
			}
			if len(d.TextBackgrounds) == 0 {
				t.Fatal("expected inlineCodeBg TextBackground for HTML code")
			}
		})
	}
}
