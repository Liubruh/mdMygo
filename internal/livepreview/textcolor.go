package livepreview

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// NormalizeTextColor accepts only RGB hex values before inserting them in HTML.
func NormalizeTextColor(s string) (string, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(hex) == 3 {
		hex = strings.Repeat(hex[:1], 2) + strings.Repeat(hex[1:2], 2) + strings.Repeat(hex[2:], 2)
	}
	if len(hex) != 6 || strings.Trim(hex, "0123456789abcdefABCDEF") != "" {
		return "", false
	}
	return "#" + strings.ToUpper(hex), true
}

// Only a wrapper solely responsible for foreground color can be removed or
// split. Leave other styles and attributes in user-authored HTML intact.
var reTextColorTag = regexp.MustCompile(`(?i)^<(?:span\s+style\s*=\s*["']\s*color\s*:\s*([^;"']+)\s*;?|font\s+color\s*=\s*["']([^"']+))\s*["']\s*>$`)

func textColorTag(open string) (ui.Color, bool) {
	m := reTextColorTag.FindStringSubmatch(open)
	if m == nil {
		return ui.Color{}, false
	}
	return parseHTMLColor(m[1] + m[2])
}

// TextColorAt returns the innermost plain color wrapper at a byte offset.
func TextColorAt(b *editor.Buffer, offset int) (ui.Color, bool) {
	pos := b.Pos(offset)
	line := b.Line(pos.Line)
	tags := findInlineHTMLSpans(line, nil)
	for i := len(tags) - 1; i >= 0; i-- {
		tag := tags[i]
		if tag.openEnd > tag.start && pos.Col >= tag.start && pos.Col < tag.end {
			if color, ok := textColorTag(line[tag.start:tag.openEnd]); ok {
				return color, true
			}
		}
	}
	return ui.Color{}, false
}

// A MyGo replacement is one cursor step. Short highlights can be colored one
// character at a time. The editor overlays replacements on all previous runs,
// so use the existing rich paragraph renderer for large amounts of color.
const maxInlineColorRunes = 160

func inlineTextColor(open, body string, remaining *int) (ui.Color, bool) {
	color, ok := textColorTag(open)
	if !ok || strings.ContainsAny(body, "<`$") {
		return ui.Color{}, false
	}
	*remaining -= utf8.RuneCountInString(body)
	return color, *remaining >= 0
}

// Keep Markdown references and images intact, including an image's leading !.
func protectedColorRanges(line string) [][2]int {
	var protected [][2]int
	for _, link := range findMarkdownLinks(line) {
		if link.isImage {
			protected = append(protected, [2]int{link.start, link.end})
		}
	}
	for _, link := range findWikiLinks(line) {
		protected = append(protected, [2]int{link.start, link.end})
	}
	for _, ref := range findFootnoteRefs(line) {
		protected = append(protected, [2]int{ref.start, ref.end})
	}
	return protected
}

func textColorWrappers(line string) map[int]inlineHTMLSpan {
	var wrappers map[int]inlineHTMLSpan
	for _, tag := range findInlineHTMLSpans(line, nil) {
		if tag.tag != "span" && tag.tag != "font" {
			continue
		}
		if _, ok := textColorTag(line[tag.start:tag.openEnd]); ok {
			if wrappers == nil {
				wrappers = make(map[int]inlineHTMLSpan)
			}
			wrappers[tag.openEnd] = tag
		}
	}
	return wrappers
}

// SetSelectionTextColor colors Markdown prose without spanning line breaks or
// changing the text inside code, formulas, links' destinations or block markers.
// An empty color removes the formatting. All edits share one undo step.
func SetSelectionTextColor(st *editor.State, color string) bool {
	if st == nil || st.ReadOnly || st.Buffer == nil || len(st.Selections()) != 1 {
		return false
	}
	sel := st.Selection()
	if sel.Start() == sel.End() {
		return false
	}
	var open, close string
	if color != "" {
		hex, ok := NormalizeTextColor(color)
		if !ok {
			return false
		}
		open, close = `<span style="color:`+hex+`">`, "</span>"
	}

	b := st.Buffer
	first, last := b.Pos(sel.Start()).Line, b.Pos(sel.End()-1).Line
	var edits []editor.Edit
	start, end, delta := -1, 0, 0
	from := 0
	if _, fmEnd, ok := ParseFrontmatter(b); ok {
		from = fmEnd + 1
	}
	for i := from; i <= last; i++ {
		line := b.Line(i)
		trimmed := strings.TrimSpace(line)
		if _, _, _, ok := FencePrefix(trimmed); ok {
			_, i, _ = fencedCodeEnd(b, i)
			continue
		}
		if strings.HasPrefix(trimmed, "<") {
			if end, ok := detectHTMLCommentRange(b, i); ok {
				i = end
				continue
			}
			if _, _, end, ok := detectHTMLPreRange(b, i); ok {
				i = end
				continue
			}
			if _, _, _, ok := detectHTMLContainerOpen(trimmed); ok {
				continue
			}
			if _, ok := detectHTMLContainerClose(trimmed); ok {
				continue
			}
		}
		if _, mathEnd, ok := displayMathRange(b, i); ok {
			i = mathEnd
			continue
		}
		if i < first || trimmed == "" || reHR.MatchString(line) || strings.HasPrefix(trimmed, "|") ||
			IsStandaloneImageLine(trimmed) || reFootnoteDefLine.MatchString(line) {
			continue
		}
		base := b.Offset(editor.Pos{Line: i})
		// Parse the inline content separately so list bullets and heading
		// prefixes never end up inside the generated HTML.
		prefix := markdownLinePrefixLen(line)
		line = line[prefix:]
		base += prefix
		protected := protectedColorRanges(line)
		wrappers := textColorWrappers(line)
		for _, seg := range parseInlineMarkdownSegs(line) {
			if seg.kind != mdSpanText && seg.kind != mdSpanLink {
				continue
			}
			lo, hi := max(seg.rawStart, sel.Start()-base), min(seg.rawEnd, sel.End()-base)
			if lo >= hi || overlapsAny(lo, hi, protected) || strings.TrimSpace(line[lo:hi]) == "" {
				continue
			}
			// Keep indentation and Markdown's two-space hard line breaks outside new tags.
			tag, wrapped := wrappers[seg.rawStart]
			wrapped = wrapped && tag.closeStart == seg.rawEnd
			if !wrapped {
				lo = hi - len(strings.TrimLeft(line[lo:hi], " \t"))
				hi = lo + len(strings.TrimRight(line[lo:hi], " \t\r"))
			}
			// A partial recolor splits an existing span into siblings. Keep
			// the unselected text on either side in its original color.
			a, z := lo, hi
			before, after := open, close
			if wrapped {
				oldOpen, oldClose := line[tag.start:tag.openEnd], line[tag.closeStart:tag.end]
				if oldOpen == open {
					continue
				}
				if lo == tag.openEnd {
					a = tag.start
				} else {
					before = oldClose + before
				}
				if hi == tag.closeStart {
					z = tag.end
				} else {
					after += oldOpen
				}
			} else if color == "" {
				continue
			}
			if start < 0 {
				start = base + a + delta + len(before)
			}
			end = base + a + delta + len(before) + hi - lo
			if line[a:lo] != before {
				edits = append(edits, editor.Edit{Start: base + a, End: base + lo, Text: before})
			}
			if line[hi:z] != after {
				edits = append(edits, editor.Edit{Start: base + hi, End: base + z, Text: after})
			}
			delta += len(before) + len(after) - (lo - a) - (z - hi)
		}
	}
	if len(edits) == 0 {
		return false
	}
	b.Edit(edits...)
	if sel.Anchor > sel.Head {
		start, end = end, start
	}
	st.Select(start, end)
	return true
}
