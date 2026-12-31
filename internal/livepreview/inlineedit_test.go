package livepreview

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestInlineMarkersAlwaysHiddenWithCaretInside(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		caret  string
		hidden []string
	}{
		{
			name:   "bold and color span",
			line:   `出的**<span style="color:#EF4444">预占请求</span>**都`,
			caret:  "请",
			hidden: []string{"**", `<span style="color:#EF4444">`, "</span>"},
		},
		{
			name:   "italic and strike",
			line:   `前 *斜体* ~~删除~~ 后`,
			caret:  "斜",
			hidden: []string{"*", "~~"},
		},
		{
			name:   "inline html tags",
			line:   `按 <kbd>Ctrl</kbd> 与 <u>下划线</u>`,
			caret:  "Ctrl",
			hidden: []string{"<kbd>", "</kbd>", "<u>", "</u>"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &editor.State{Buffer: editor.NewBuffer(tc.line)}
			off := strings.Index(tc.line, tc.caret)
			st.Select(off, off)
			dec := Compute(st, Options{BaseFontSize: 15})
			for _, tok := range tc.hidden {
				idx := strings.Index(tc.line, tok)
				covered := false
				for _, r := range dec.Replacements {
					if r.Start <= idx && r.End >= idx+len(tok) && r.Text == "" {
						covered = true
						break
					}
				}
				if !covered {
					t.Fatalf("expected %q to stay hidden in %q, got reps=%+v", tok, tc.line, dec.Replacements)
				}
			}
		})
	}
}

func TestColoredSpanSkipsHiddenBoldDelimiters(t *testing.T) {
	line := `<span style="color:#EF4444">**预占请求**</span>`
	st := &editor.State{Buffer: editor.NewBuffer(line)}
	off := strings.Index(line, "预")
	st.Select(off, off)
	dec := Compute(st, Options{BaseFontSize: 15})
	for _, r := range dec.Replacements {
		if r.Color == ui.RGB(0xEF, 0x44, 0x44) && r.Text == "*" {
			t.Fatalf("hidden bold delimiter must not be emitted as visible colored '*', got %+v", r)
		}
	}
}

func TestInsertStyledTextMergeSplitAndIME(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("前文")}
	st.Select(st.Buffer.Len(), st.Buffer.Len())

	// Start red typing from plain end.
	red := InlineStyle{Color: "#EF4444"}
	if !InsertStyledText(st, "你好", red) {
		t.Fatal("expected InsertStyledText to succeed")
	}
	if got := st.Buffer.String(); got != `前文<span style="color:#EF4444">你好</span>` {
		t.Fatalf("unexpected red insert: %q", got)
	}

	// Continue typing merges into the same span.
	if !InsertStyledText(st, "世界", red) {
		t.Fatal("expected merge insert to succeed")
	}
	if got := st.Buffer.String(); got != `前文<span style="color:#EF4444">你好世界</span>` {
		t.Fatalf("expected merged span, got %q", got)
	}

	// Caret immediately after closing tag with matching style still merges inside.
	st.Select(st.Buffer.Len(), st.Buffer.Len())
	if !InsertStyledText(st, "!", red) {
		t.Fatal("expected outer-edge merge to succeed")
	}
	if got := st.Buffer.String(); got != `前文<span style="color:#EF4444">你好世界!</span>` {
		t.Fatalf("expected merge inside closing tag, got %q", got)
	}

	// Switch to bold + red inside the middle of the red span.
	mid := strings.Index(st.Buffer.String(), "世")
	st.Select(mid, mid)
	if !InsertStyledText(st, "中", InlineStyle{Color: "#3B82F6", Bold: true}) {
		t.Fatal("expected split insert to succeed")
	}
	wantSplit := `前文<span style="color:#EF4444">你好</span>**<span style="color:#3B82F6">中</span>**<span style="color:#EF4444">世界!</span>`
	if got := st.Buffer.String(); got != wantSplit {
		t.Fatalf("split mismatch:\n got: %q\nwant: %q", got, wantSplit)
	}

	// Plain text right after the closing tag goes outside.
	plainPos := strings.Index(st.Buffer.String(), "</span>**<span style=\"color:#EF4444\">")
	st.Select(plainPos, plainPos)
	if !InsertStyledText(st, "平", InlineStyle{}) {
		t.Fatal("expected plain step-out insert")
	}
	if !strings.Contains(st.Buffer.String(), `</span>**平<span style="color:#EF4444">世界!</span>`) {
		t.Fatalf("expected plain text outside closing tags, got %q", st.Buffer.String())
	}
}

func TestInsertStyledTextBoldPlusColorStaysCanonical(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("")}
	style := InlineStyle{Bold: true, Color: "#EF4444"}
	if !InsertStyledText(st, "预占", style) {
		t.Fatal("insert failed")
	}
	if !InsertStyledText(st, "请求", style) {
		t.Fatal("merge failed")
	}
	want := `**<span style="color:#EF4444">预占请求</span>**`
	if got := st.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// Caret immediately after outer ** still merges inside.
	st.Select(st.Buffer.Len(), st.Buffer.Len())
	if !InsertStyledText(st, "。", style) {
		t.Fatal("outer merge failed")
	}
	if got := st.Buffer.String(); got != `**<span style="color:#EF4444">预占请求。</span>**` {
		t.Fatalf("outer merge mismatch: %q", got)
	}
}

func TestDeleteInlineBoundaryProtectsAndCollapses(t *testing.T) {
	src := `前**<span style="color:#EF4444">甲乙</span>**后`
	st := &editor.State{Buffer: editor.NewBuffer(src)}

	// Backspace immediately after closing ** deletes only '乙'.
	afterClose := strings.Index(src, "后")
	st.Select(afterClose, afterClose)
	if !DeleteInlineBoundary(st, false) {
		t.Fatal("expected Backspace to be handled")
	}
	if got := st.Buffer.String(); got != `前**<span style="color:#EF4444">甲</span>**后` {
		t.Fatalf("unexpected after first backspace: %q", got)
	}

	// Second Backspace deletes '甲' and collapses both empty wrappers atomically.
	if !DeleteInlineBoundary(st, false) {
		t.Fatal("expected second Backspace to collapse wrapper")
	}
	if got := st.Buffer.String(); got != "前后" {
		t.Fatalf("expected empty wrapper collapsed to %q, got %q", "前后", got)
	}
	if !st.Buffer.Undo() || st.Buffer.String() != `前**<span style="color:#EF4444">甲</span>**后` {
		t.Fatalf("expected single undo step for wrapper collapse, got %q", st.Buffer.String())
	}

	// Forward Delete right before opening ** skips markers and deletes '甲'.
	st2 := &editor.State{Buffer: editor.NewBuffer(`前**<span style="color:#EF4444">甲</span>**后`)}
	beforeOpen := len("前")
	st2.Select(beforeOpen, beforeOpen)
	if !DeleteInlineBoundary(st2, true) {
		t.Fatal("expected Delete to be handled")
	}
	if got := st2.Buffer.String(); got != "前后" {
		t.Fatalf("expected Delete to collapse wrapper to %q, got %q", "前后", got)
	}
}

func TestPrepareEnterInInlineWrappers(t *testing.T) {
	// Case 1: At closing edge -> steps caret outside closing tags and returns false so normal Enter runs.
	src1 := `**<span style="color:#EF4444">甲乙</span>**`
	st1 := &editor.State{Buffer: editor.NewBuffer(src1)}
	innerEnd := strings.Index(src1, "</span>")
	st1.Select(innerEnd, innerEnd)
	if PrepareEnterInInlineWrappers(st1) {
		t.Fatal("expected false when only repositioning caret at closing edge")
	}
	if st1.Selection().Head != len(src1) {
		t.Fatalf("expected caret moved to %d, got %d", len(src1), st1.Selection().Head)
	}

	// Case 2: Strictly inside -> closes line 1, reopens line 2, places caret outside reopened wrapper.
	st2 := &editor.State{Buffer: editor.NewBuffer(src1)}
	mid := strings.Index(src1, "乙")
	st2.Select(mid, mid)
	if !PrepareEnterInInlineWrappers(st2) {
		t.Fatal("expected true when splitting inside wrapper")
	}
	want := "**<span style=\"color:#EF4444\">甲</span>**\n**<span style=\"color:#EF4444\">乙</span>**"
	if got := st2.Buffer.String(); got != want {
		t.Fatalf("split enter mismatch:\n got: %q\nwant: %q", got, want)
	}
	if pos := st2.Buffer.Pos(st2.Selection().Head); pos.Line != 1 || pos.Col != 0 {
		t.Fatalf("expected caret at line 1 col 0, got %+v", pos)
	}
}

func TestToggleSelectionInlineMark(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("hello world")}
	st.Select(0, 5)
	if !ToggleSelectionInlineMark(st, "**") || st.Buffer.String() != "**hello** world" {
		t.Fatalf("wrap failed: %q", st.Buffer.String())
	}
	if st.SelectedText() != "hello" {
		t.Fatalf("expected inner selection, got %q", st.SelectedText())
	}
	if !ToggleSelectionInlineMark(st, "**") || st.Buffer.String() != "hello world" {
		t.Fatalf("unwrap failed: %q", st.Buffer.String())
	}
}

func TestInlineStyleAt(t *testing.T) {
	line := `前 **<span style="color:#EF4444">红粗</span>** 后`
	st := &editor.State{Buffer: editor.NewBuffer(line)}
	got := InlineStyleAt(st.Buffer, strings.Index(line, "红"))
	if !got.Bold || got.Color != "#EF4444" || got.Italic || got.Strike || got.Code {
		t.Fatalf("unexpected InlineStyleAt: %+v", got)
	}
	if plain := InlineStyleAt(st.Buffer, 0); !plain.IsZero() {
		t.Fatalf("expected zero style on plain text, got %+v", plain)
	}
}

func TestInsertStyledTextKeepAllEnclosingNoPanic(t *testing.T) {
	src := "**a**"
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	st.Select(3, 3) // immediately before closing **
	if !InsertStyledText(st, "b", InlineStyle{Bold: true, Color: "#EF4444"}) {
		t.Fatal("expected insert to succeed")
	}
	want := `**a<span style="color:#EF4444">b</span>**`
	if got := st.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInsertStyledTextColorAndCodeClosingOrder(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("")}
	if !InsertStyledText(st, "x", InlineStyle{Color: "#EF4444", Code: true}) {
		t.Fatal("expected insert to succeed")
	}
	want := "<span style=\"color:#EF4444\">`x`</span>"
	if got := st.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInsertStyledTextColorAndCodeMultipleChars(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("")}
	style := InlineStyle{Color: "#EF4444", Code: true}
	if !InsertStyledText(st, "h", style) {
		t.Fatal("expected insert 'h' to succeed")
	}
	if !InsertStyledText(st, "e", style) {
		t.Fatal("expected insert 'e' to succeed")
	}
	const openTag = `<span style="color:#EF4444">`
	const closeTag = `</span>`
	want := openTag + "`he`" + closeTag
	if got := st.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	dec := Compute(st, Options{})
	wantColor, ok := textColorTag(openTag)
	if !ok {
		t.Fatal("expected #EF4444 span color to parse")
	}
	hiddenRanges := [][2]int{
		{0, len(openTag)},
		{len(openTag), len(openTag) + 1},
		{len(openTag) + 3, len(openTag) + 4},
		{len(want) - len(closeTag), len(want)},
	}
	for _, hr := range hiddenRanges {
		found := false
		for _, r := range dec.Replacements {
			if r.Start == hr[0] && r.End == hr[1] && r.Text == "" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected hidden replacement for %q [%d,%d), got %+v", want[hr[0]:hr[1]], hr[0], hr[1], dec.Replacements)
		}
	}
	for _, ch := range []struct {
		off  int
		text string
	}{
		{len(openTag) + 1, "h"},
		{len(openTag) + 2, "e"},
	} {
		found := false
		for _, r := range dec.Replacements {
			if r.Start == ch.off && r.End == ch.off+1 && r.Text == ch.text && r.Color == wantColor {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected red replacement for %q at %d, got %+v", ch.text, ch.off, dec.Replacements)
		}
	}
	for i := 0; i < len(dec.Replacements); i++ {
		for j := i + 1; j < len(dec.Replacements); j++ {
			a, b := dec.Replacements[i], dec.Replacements[j]
			if a.Start < b.End && b.Start < a.End {
				t.Fatalf("overlapping replacements: %+v and %+v", a, b)
			}
		}
	}
}

func TestCombinedBoldItalicWrappers(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("")}
	both := InlineStyle{Bold: true, Italic: true}
	if !InsertStyledText(st, "a", both) {
		t.Fatal("insert a failed")
	}
	if got := st.Buffer.String(); got != "***a***" {
		t.Fatalf("got %q, want %q", got, "***a***")
	}
	if got := InlineStyleAt(st.Buffer, 3); got != both {
		t.Fatalf("expected Bold+Italic at caret, got %+v", got)
	}
	if !InsertStyledText(st, "b", both) {
		t.Fatal("insert b failed")
	}
	if got := st.Buffer.String(); got != "***ab***" {
		t.Fatalf("expected merged wrapper '***ab***', got %q", got)
	}
	st.Select(st.Buffer.Len(), st.Buffer.Len())
	if !DeleteInlineBoundary(st, false) || st.Buffer.String() != "***a***" {
		t.Fatalf("expected delete b -> '***a***', got %q", st.Buffer.String())
	}
	if !DeleteInlineBoundary(st, false) || st.Buffer.String() != "" {
		t.Fatalf("expected delete a -> empty, got %q", st.Buffer.String())
	}
}

func TestInsertStyledTextSplitsContinuingAncestor(t *testing.T) {
	// **a *b*c** with caret immediately before italic closing '*'
	src := "**a *b*c**"
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	pos := strings.Index(src, "*c**")
	st.Select(pos, pos)
	if !InsertStyledText(st, "x", InlineStyle{}) {
		t.Fatal("expected plain insert to succeed")
	}
	want := "**a *b***x**c**"
	if got := st.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestToggleSelectionInlineMarkFullRunMatch(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("hello")}
	st.Select(0, 5)
	if !ToggleSelectionInlineMark(st, "**") || st.Buffer.String() != "**hello**" {
		t.Fatalf("bold wrap failed: %q", st.Buffer.String())
	}
	if !ToggleSelectionInlineMark(st, "*") || st.Buffer.String() != "***hello***" {
		t.Fatalf("italic wrap on bold failed: %q", st.Buffer.String())
	}
	if !ToggleSelectionInlineMark(st, "*") || st.Buffer.String() != "**hello**" {
		t.Fatalf("italic unwrap on bold+italic failed: %q", st.Buffer.String())
	}
	if !ToggleSelectionInlineMark(st, "**") || st.Buffer.String() != "hello" {
		t.Fatalf("bold unwrap failed: %q", st.Buffer.String())
	}
}

func TestInsertStyledTextInsideCodeDoesNotNestMarkup(t *testing.T) {
	src := "`code`"
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	st.Select(3, 3) // `co|de`
	if !InsertStyledText(st, "X", InlineStyle{Bold: true, Code: true}) {
		t.Fatal("expected insert to succeed")
	}
	want := "`co`**`X`**`de`"
	if got := st.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDeleteInlineBoundaryLineStartAndEnd(t *testing.T) {
	// 1. Backspace at visual start of `- **hello**` strips list prefix without corrupting `**`.
	stList := &editor.State{Buffer: editor.NewBuffer("- **hello**")}
	stList.Select(4, 4) // right after `- **`
	if !DeleteInlineBoundary(stList, false) {
		t.Fatal("expected Backspace at list-prefixed bold start to be handled")
	}
	if got := stList.Buffer.String(); got != "**hello**" {
		t.Fatalf("expected prefix stripped cleanly, got %q", got)
	}

	// 2. Backspace at doc start before hidden `<span ...>` consumes safely.
	stDocStart := &editor.State{Buffer: editor.NewBuffer(`<span style="color:#EF4444">hello</span>`)}
	afterOpen := len(`<span style="color:#EF4444">`)
	stDocStart.Select(afterOpen, afterOpen)
	if !DeleteInlineBoundary(stDocStart, false) {
		t.Fatal("expected Backspace at doc start hidden opener to be consumed")
	}
	if got := stDocStart.Buffer.String(); got != `<span style="color:#EF4444">hello</span>` {
		t.Fatalf("tag was corrupted: %q", got)
	}

	// 3. Backspace on line 1 before hidden opener joins with line 0 cleanly.
	stJoinPrev := &editor.State{Buffer: editor.NewBuffer("top\n**hello**")}
	stJoinPrev.Select(len("top\n**"), len("top\n**"))
	if !DeleteInlineBoundary(stJoinPrev, false) {
		t.Fatal("expected Backspace at line 1 hidden opener to join lines")
	}
	if got := stJoinPrev.Buffer.String(); got != "top**hello**" {
		t.Fatalf("unexpected join result: %q", got)
	}

	// 4. Delete at doc end after hidden closer consumes safely.
	stDocEnd := &editor.State{Buffer: editor.NewBuffer("**hello**")}
	stDocEnd.Select(7, 7) // right before closing **
	if !DeleteInlineBoundary(stDocEnd, true) {
		t.Fatal("expected Delete at doc end hidden closer to be consumed")
	}
	if got := stDocEnd.Buffer.String(); got != "**hello**" {
		t.Fatalf("tag was corrupted: %q", got)
	}

	// 5. Delete at line 0 end before hidden closer joins with line 1 cleanly.
	stJoinNext := &editor.State{Buffer: editor.NewBuffer("**hello**\nnext")}
	stJoinNext.Select(7, 7)
	if !DeleteInlineBoundary(stJoinNext, true) {
		t.Fatal("expected Delete at line 0 hidden closer to join lines")
	}
	if got := stJoinNext.Buffer.String(); got != "**hello**next" {
		t.Fatalf("unexpected join result: %q", got)
	}
}

func TestInsertStyledTextTrailingWhitespaceBold(t *testing.T) {
	bold := InlineStyle{Bold: true}
	st := &editor.State{Buffer: editor.NewBuffer("")}
	if !InsertStyledText(st, "a", bold) || st.Buffer.String() != "**a**" {
		t.Fatalf("step 1 got %q", st.Buffer.String())
	}
	if !InsertStyledText(st, " ", bold) || st.Buffer.String() != "**a** " {
		t.Fatalf("step 2 got %q", st.Buffer.String())
	}
	if !InlineStyleAt(st.Buffer, 2).Bold {
		t.Fatalf("expected 'a' to stay bold after space, got %+v", InlineStyleAt(st.Buffer, 2))
	}
	if !InsertStyledText(st, "b", bold) || st.Buffer.String() != "**a b**" {
		t.Fatalf("step 3 got %q, want %q", st.Buffer.String(), "**a b**")
	}
	if !InlineStyleAt(st.Buffer, 2).Bold || !InlineStyleAt(st.Buffer, 4).Bold {
		t.Fatalf("expected both 'a' and 'b' bold in %q", st.Buffer.String())
	}
}

func TestInsertStyledTextContextValidEmphasisSplits(t *testing.T) {
	// _ab_ + plain "X" rewrites underscore delimiters to '*' so X is genuinely plain.
	st1 := &editor.State{Buffer: editor.NewBuffer("_ab_")}
	st1.Select(2, 2)
	if !InsertStyledText(st1, "X", InlineStyle{}) {
		t.Fatal("split _ab_ failed")
	}
	if got := st1.Buffer.String(); got != "*a*X*b*" {
		t.Fatalf("got %q, want %q", got, "*a*X*b*")
	}
	if !InlineStyleAt(st1.Buffer, 1).Italic || !InlineStyleAt(st1.Buffer, 3).IsZero() || !InlineStyleAt(st1.Buffer, 5).Italic {
		t.Fatalf("unexpected styles in %q: a=%+v X=%+v b=%+v", st1.Buffer.String(),
			InlineStyleAt(st1.Buffer, 1), InlineStyleAt(st1.Buffer, 3), InlineStyleAt(st1.Buffer, 5))
	}

	// ***ab*** + italic "X" avoids **** runs and delimiter-crossing misparses.
	st2 := &editor.State{Buffer: editor.NewBuffer("***ab***")}
	st2.Select(4, 4)
	if !InsertStyledText(st2, "X", InlineStyle{Italic: true}) {
		t.Fatal("split ***ab*** failed")
	}
	if got := st2.Buffer.String(); got != "_**a**X**b**_" {
		t.Fatalf("got %q, want %q", got, "_**a**X**b**_")
	}
	if sA := InlineStyleAt(st2.Buffer, 3); !sA.Bold || !sA.Italic {
		t.Fatalf("expected 'a' bold+italic, got %+v", sA)
	}
	if sX := InlineStyleAt(st2.Buffer, 6); sX.Bold || !sX.Italic {
		t.Fatalf("expected 'X' italic only, got %+v", sX)
	}
	if sB := InlineStyleAt(st2.Buffer, 9); !sB.Bold || !sB.Italic {
		t.Fatalf("expected 'b' bold+italic, got %+v", sB)
	}
}

func TestEndsWithInlineCloser(t *testing.T) {
	for _, tc := range []struct {
		line string
		col  int
		want bool
	}{
		{`**bold**/red`, len(`**bold**`), true},
		{`<span style="color:#EF4444">hi</span>/default`, len(`<span style="color:#EF4444">hi</span>`), true},
		{`src/*/red`, len(`src/*`), false},
		{`</div>/red`, len(`</div>`), false},
	} {
		if got := EndsWithInlineCloser(tc.line, tc.col); got != tc.want {
			t.Fatalf("EndsWithInlineCloser(%q, %d) = %v, want %v", tc.line, tc.col, got, tc.want)
		}
	}
}

func TestInlineEnterSplitTrimsEmphasisWhitespace(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("- **hello world**")}
	st.Select(strings.Index(st.Buffer.String(), "world"), strings.Index(st.Buffer.String(), "world"))
	es, ee, cm, mw, rm, ok := InlineEnterSplitAt(st)
	if !ok {
		t.Fatal("expected split ok")
	}
	st.Buffer.Edit(editor.Edit{Start: es, End: ee, Text: cm + mw + "\n- " + rm})
	want := "- **hello** \n- **world**"
	if got := st.Buffer.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if !InlineStyleAt(st.Buffer, strings.Index(want, "hello")).Bold {
		t.Fatal("expected 'hello' to remain bold in CommonMark")
	}
}

func TestNonColorInlineHTMLBoundaryAndEnterProtection(t *testing.T) {
	// Backspace at closing edge of <kbd>a</kbd> collapses cleanly without chopping '>'.
	st := &editor.State{Buffer: editor.NewBuffer("press <kbd>a</kbd> now")}
	after := strings.Index(st.Buffer.String(), " now")
	st.Select(after, after)
	if !DeleteInlineBoundary(st, false) {
		t.Fatal("expected Backspace on </kbd> to be handled")
	}
	if got := st.Buffer.String(); got != "press  now" {
		t.Fatalf("expected <kbd>a</kbd> collapsed cleanly, got %q", got)
	}

	// Enter strictly inside <u>ab</u> splits without leaving unclosed tags.
	st2 := &editor.State{Buffer: editor.NewBuffer("<u>ab</u>")}
	st2.Select(4, 4) // between a and b
	if !PrepareEnterInInlineWrappers(st2) {
		t.Fatal("expected Enter split inside <u>")
	}
	if got := st2.Buffer.String(); got != "<u>a</u>\n<u>b</u>" {
		t.Fatalf("got %q, want %q", got, "<u>a</u>\n<u>b</u>")
	}
}

func TestApplyStyleToRangeNeverDropsText(t *testing.T) {
	// Sole character in **x** stays intact with zero corruption (no reHR deletion).
	st := &editor.State{Buffer: editor.NewBuffer("**x**")}
	if _, _, ok := ApplyStyleToRange(st, 2, 3, InlineStyle{Bold: true}); !ok {
		t.Fatal("expected ok when range already matches bold wrapper")
	}
	if got := st.Buffer.String(); got != "**x**" {
		t.Fatalf("got %q, want %q", got, "**x**")
	}

	// Blocked line preserves typed text intact.
	stBlocked := &editor.State{Buffer: editor.NewBuffer("a# title")}
	if _, _, ok := ApplyStyleToRange(stBlocked, 0, 1, InlineStyle{Color: "#EF4444"}); ok {
		// If treated as prose line it wraps validly; never deletes 'a'.
		if !strings.Contains(stBlocked.Buffer.String(), "a") {
			t.Fatalf("typed char lost: %q", stBlocked.Buffer.String())
		}
	} else if stBlocked.Buffer.String() != "a# title" {
		t.Fatalf("failed ApplyStyleToRange modified buffer: %q", stBlocked.Buffer.String())
	}
}

func TestInsertStyledTextWhitespaceOnlyAndSharedOpenAndSelectionAndBackticks(t *testing.T) {
	// Pure whitespace on empty buffer with Bold must not emit "**** ".
	stWS := &editor.State{Buffer: editor.NewBuffer("")}
	if !InsertStyledText(stWS, " ", InlineStyle{Bold: true}) || stWS.Buffer.String() != " " {
		t.Fatalf("expected plain space, got %q", stWS.Buffer.String())
	}

	// Shared opening edge of ***ab*** inserts plain X before all opening markers.
	stOpen := &editor.State{Buffer: editor.NewBuffer("***ab***")}
	stOpen.Select(3, 3)
	if !InsertStyledText(stOpen, "X", InlineStyle{}) || stOpen.Buffer.String() != "X***ab***" {
		t.Fatalf("got %q, want %q", stOpen.Buffer.String(), "X***ab***")
	}

	// Replacing a selection inside **ab** with plain X preserves bold on 'b'.
	stSel := &editor.State{Buffer: editor.NewBuffer("**ab**")}
	stSel.Select(2, 3) // 'a'
	if !InsertStyledText(stSel, "X", InlineStyle{}) || stSel.Buffer.String() != "X**b**" {
		t.Fatalf("got %q, want %q", stSel.Buffer.String(), "X**b**")
	}

	// Code style containing an embedded backtick uses double backticks.
	stCode := &editor.State{Buffer: editor.NewBuffer("")}
	if !InsertStyledText(stCode, "a`b", InlineStyle{Code: true}) || stCode.Buffer.String() != "``a`b``" {
		t.Fatalf("got %q, want %q", stCode.Buffer.String(), "``a`b``")
	}

	// Replacing tail char inside **ab** with plain X consumes closing ** (no duplicate **).
	stTail := &editor.State{Buffer: editor.NewBuffer("**ab**")}
	stTail.Select(3, 4) // 'b'
	if !InsertStyledText(stTail, "X", InlineStyle{}) || stTail.Buffer.String() != "**a**X" {
		t.Fatalf("got %q, want %q", stTail.Buffer.String(), "**a**X")
	}

	// ApplyStyleToRange at closing edge of color span switching color emits no duplicate </span>.
	stSwitch := &editor.State{Buffer: editor.NewBuffer(`<span style="color:#EF4444">ah</span>`)}
	hIdx := strings.Index(stSwitch.Buffer.String(), "h")
	if _, _, ok := ApplyStyleToRange(stSwitch, hIdx, hIdx+1, InlineStyle{Color: "#3B82F6"}); !ok {
		t.Fatal("expected color switch ok")
	}
	wantSwitch := `<span style="color:#EF4444">a</span><span style="color:#3B82F6">h</span>`
	if got := stSwitch.Buffer.String(); got != wantSwitch {
		t.Fatalf("got %q, want %q", got, wantSwitch)
	}

	// Replacing sole content of nested **<span ...>a</span>** with plain X yields "X" cleanly.
	stNested := &editor.State{Buffer: editor.NewBuffer(`**<span style="color:#EF4444">a</span>**`)}
	aIdx := strings.Index(stNested.Buffer.String(), "a</span>")
	stNested.Select(aIdx, aIdx+1)
	if !InsertStyledText(stNested, "X", InlineStyle{}) || stNested.Buffer.String() != "X" {
		t.Fatalf("got %q, want %q", stNested.Buffer.String(), "X")
	}

	// Partially closing an inner HTML wrapper whose outer wrapper continues must not leave an empty tag.
	stPartial := &editor.State{Buffer: editor.NewBuffer(`**<span style="color:#EF4444">a</span>b**`)}
	pIdx := strings.Index(stPartial.Buffer.String(), "a</span>")
	stPartial.Select(pIdx, pIdx+1)
	if !InsertStyledText(stPartial, "X", InlineStyle{}) || stPartial.Buffer.String() != "X**b**" {
		t.Fatalf("got %q, want %q", stPartial.Buffer.String(), "X**b**")
	}

	// Enter at contiguous nested opening edges repositions cleanly without empty wrappers or ****** runs.
	stEnterBI := &editor.State{Buffer: editor.NewBuffer("***hello***")}
	stEnterBI.Select(3, 3)
	if PrepareEnterInInlineWrappers(stEnterBI) {
		t.Fatalf("expected reposition-only at ***hello*** opening edge, got %q", stEnterBI.Buffer.String())
	}
	if stEnterBI.Selection().Start() != 0 || stEnterBI.Selection().End() != 0 {
		t.Fatalf("expected caret at 0, got %+v", stEnterBI.Selection())
	}

	stEnterBC := &editor.State{Buffer: editor.NewBuffer(`**<span style="color:#EF4444">hello</span>**`)}
	hStart := strings.Index(stEnterBC.Buffer.String(), "hello")
	stEnterBC.Select(hStart, hStart)
	if PrepareEnterInInlineWrappers(stEnterBC) {
		t.Fatalf("expected reposition-only at nested color opening edge, got %q", stEnterBC.Buffer.String())
	}
	if stEnterBC.Selection().Start() != 0 {
		t.Fatalf("expected caret at 0, got %+v", stEnterBC.Selection())
	}

	// Enter at start of inner wrapper after outer text splits only the outer wrapper without emptying inner tag.
	stEnterInner := &editor.State{Buffer: editor.NewBuffer(`**hello <span style="color:#EF4444">world</span>**`)}
	wStart := strings.Index(stEnterInner.Buffer.String(), "world")
	stEnterInner.Select(wStart, wStart)
	if !PrepareEnterInInlineWrappers(stEnterInner) {
		t.Fatal("expected Enter to split outer bold wrapper")
	}
	wantInner := "**hello** \n**<span style=\"color:#EF4444\">world</span>**"
	if got := stEnterInner.Buffer.String(); got != wantInner {
		t.Fatalf("got %q, want %q", got, wantInner)
	}
	if caret := stEnterInner.Selection().Start(); caret != len("**hello** \n") {
		t.Fatalf("expected caret before reopened ** on line 2 (%d), got %d", len("**hello** \n"), caret)
	}

	// Enter right after whitespace inside nested HTML wrapper collapses the inner wrapper cleanly.
	stEnterWS := &editor.State{Buffer: editor.NewBuffer("**<u> world</u>**")}
	stEnterWS.Select(6, 6)
	if PrepareEnterInInlineWrappers(stEnterWS) {
		t.Fatalf("expected reposition-only for **<u> world</u>** at col 6, got %q", stEnterWS.Buffer.String())
	}
	if stEnterWS.Selection().Start() != 0 {
		t.Fatalf("expected caret at 0, got %+v", stEnterWS.Selection())
	}

	// Same with outer text before the inner wrapper with leading space: preserves inner tag intact.
	stEnterInnerWS := &editor.State{Buffer: editor.NewBuffer(`**hello <span style="color:#EF4444"> world</span>**`)}
	wsStart := strings.Index(stEnterInnerWS.Buffer.String(), "world")
	stEnterInnerWS.Select(wsStart, wsStart)
	if !PrepareEnterInInlineWrappers(stEnterInnerWS) {
		t.Fatal("expected Enter to split outer bold wrapper")
	}
	wantInnerWS := "**hello** \n**<span style=\"color:#EF4444\"> world</span>**"
	if got := stEnterInnerWS.Buffer.String(); got != wantInnerWS {
		t.Fatalf("got %q, want %q", got, wantInnerWS)
	}
}

func TestStepOutForStyleClampsToOuterEnd(t *testing.T) {
	src := `***<span style="color:#EF4444">b</span> c***`
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	innerEnd := strings.Index(src, "</span>")
	outerEnd := innerEnd + len("</span>")
	st.Select(innerEnd, innerEnd)

	// Dropping italic inside nested ***<span ...>b</span> c*** must stop at </span> (outerEnd),
	// not teleport past " c*".
	if !StepOutForStyle(st, InlineStyle{Bold: true, Color: "#EF4444"}) {
		t.Fatal("expected StepOutForStyle to move caret to outerEnd")
	}
	if got := st.Selection().Start(); got != outerEnd {
		t.Fatalf("got caret %d, want outerEnd %d", got, outerEnd)
	}
}
