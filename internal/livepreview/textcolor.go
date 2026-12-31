package livepreview

import (
	"html"
	"regexp"
	"slices"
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

func enclosingTextColor(line string, htmlSpans []inlineHTMLSpan, lo, hi int) (ui.Color, bool) {
	for i := len(htmlSpans) - 1; i >= 0; i-- {
		hs := htmlSpans[i]
		if hs.openEnd > hs.start && hs.openEnd <= lo && hi <= hs.closeStart {
			if col, ok := textColorTag(line[hs.start:hs.openEnd]); ok {
				return col, true
			}
		}
	}
	return ui.Color{}, false
}

// A MyGo replacement is one cursor step. Short highlights can be colored one
// character at a time. The editor overlays replacements on all previous runs,
// so use the existing rich paragraph renderer for large amounts of color.
const maxInlineColorRunes = 160

func bodyHasNonCodeSpecial(body string) bool {
	n := len(body)
	for i := 0; i < n; {
		if body[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if body[i] == '`' {
			end, ok := matchBacktickCodeSpan(body, i)
			if !ok {
				return true
			}
			i = end
			continue
		}
		if body[i] == '<' || body[i] == '$' {
			return true
		}
		i++
	}
	return false
}

func inlineTextColor(open, body string, remaining *int) (ui.Color, bool) {
	color, ok := textColorTag(open)
	if !ok || bodyHasNonCodeSpecial(body) {
		return ui.Color{}, false
	}
	*remaining -= utf8.RuneCountInString(body)
	return color, *remaining >= 0
}

func markdownLinkExcludeBounds(line string, mathSpans [][2]int) [][2]int {
	var bounds [][2]int
	for _, lk := range findMarkdownLinks(line) {
		if lk.isImage || overlapsAny(lk.start, lk.end, mathSpans) {
			continue
		}
		bounds = append(bounds, [2]int{lk.openStart, lk.openEnd}, [2]int{lk.tailStart, lk.tailEnd})
	}
	return bounds
}

func appendInlineColoredReplacements(
	out *[]editor.Replacement,
	line string,
	lineStart int,
	hs inlineHTMLSpan,
	color ui.Color,
	htmlSpans []inlineHTMLSpan,
	spanIdx int,
	handled []bool,
	sels []editor.Selection,
	hiddenRanges [][2]int,
) {
	j := spanIdx + 1
	for pos := hs.openEnd; pos < hs.closeStart; {
		if end := spanEndAtRange(pos, hiddenRanges); end > pos {
			pos = min(end, hs.closeStart)
			continue
		}
		for j < len(htmlSpans) && (htmlSpans[j].tag != "entity" || htmlSpans[j].end <= pos) {
			j++
		}
		if j < len(htmlSpans) && htmlSpans[j].start == pos && htmlSpans[j].end <= hs.closeStart &&
			!caretTouchesRange(sels, lineStart+htmlSpans[j].start, lineStart+htmlSpans[j].end) {
			ent := htmlSpans[j]
			*out = append(*out, editor.Replacement{
				Start: lineStart + ent.start,
				End:   lineStart + ent.end,
				Text:  ent.entityText,
				Color: color,
			})
			handled[j] = true
			pos = ent.end
			j++
			continue
		}
		_, size := utf8.DecodeRuneInString(line[pos:hs.closeStart])
		end := pos + size
		*out = append(*out, editor.Replacement{
			Start: lineStart + pos,
			End:   lineStart + end,
			Text:  line[pos:end],
			Color: color,
		})
		pos = end
	}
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

func subtractRanges(lo, hi int, exclude [][2]int) [][2]int {
	if lo >= hi {
		return nil
	}
	var relevant [][2]int
	for _, ex := range exclude {
		if ex[1] > lo && ex[0] < hi {
			relevant = append(relevant, [2]int{max(lo, ex[0]), min(hi, ex[1])})
		}
	}
	if len(relevant) == 0 {
		return [][2]int{{lo, hi}}
	}
	slices.SortFunc(relevant, func(a, b [2]int) int {
		if a[0] != b[0] {
			return a[0] - b[0]
		}
		return a[1] - b[1]
	})
	var out [][2]int
	cur := lo
	for _, ex := range relevant {
		if ex[0] > cur {
			out = append(out, [2]int{cur, ex[0]})
		}
		if ex[1] > cur {
			cur = ex[1]
		}
	}
	if cur < hi {
		out = append(out, [2]int{cur, hi})
	}
	return out
}

func inlineAtomicTokens(line string, start, end int) [][2]int {
	var tokens [][2]int
	for i := start; i < end; {
		if line[i] == '\\' && i+1 < end {
			tokens = append(tokens, [2]int{i, i + 2})
			i += 2
			continue
		}
		if line[i] == '<' {
			if brLen := matchHTMLBRTag(line[i:end]); brLen > 0 {
				tokens = append(tokens, [2]int{i, i + brLen})
				i += brLen
				continue
			}
		}
		if line[i] == '&' {
			if entLen := matchHTMLEntity(line[i:end]); entLen > 0 {
				raw := line[i : i+entLen]
				if html.UnescapeString(raw) != raw {
					tokens = append(tokens, [2]int{i, i + entLen})
					i += entLen
					continue
				}
			}
		}
		if line[i] == '*' || line[i] == '_' || line[i] == '~' {
			j := i + 1
			for j < end && line[j] == line[i] {
				j++
			}
			if j-i >= 2 {
				tokens = append(tokens, [2]int{i, j})
				i = j
				continue
			}
		}
		i++
	}
	return tokens
}

func endsWithOddBackslashes(line string, start, pos int) bool {
	count := 0
	for i := pos - 1; i >= start && line[i] == '\\'; i-- {
		count++
	}
	return count%2 == 1
}

// Reject edits that would insert HTML inside an escape sequence, <br> tag, entity,
// literal delimiter run, or immediately after an unescaped backslash where '<' would be escaped.
func splitsAtomicToken(line string, segStart, lo, hi int, tokens [][2]int, insertAtLo, insertAtHi bool) bool {
	for _, tok := range tokens {
		if insertAtLo && tok[0] < lo && lo < tok[1] {
			return true
		}
		if insertAtHi && tok[0] < hi && hi < tok[1] {
			return true
		}
	}
	if insertAtLo && endsWithOddBackslashes(line, segStart, lo) {
		return true
	}
	if insertAtHi && endsWithOddBackslashes(line, segStart, hi) {
		return true
	}
	return false
}

func posInAny(pos int, spans [][2]int) bool {
	for _, sp := range spans {
		if sp[0] <= pos && pos < sp[1] {
			return true
		}
	}
	return false
}

func enclosedInAny(start, end int, spans [][2]int) bool {
	for _, sp := range spans {
		if sp[0] <= start && end <= sp[1] {
			return true
		}
	}
	return false
}

func findTextColorWrappersAndHTMLCode(line string) (wrappers []inlineHTMLSpan, htmlCode [][2]int) {
	rawTags := findInlineHTMLSpans(line, nil)
	var rawHTMLCode [][2]int
	for _, tag := range rawTags {
		if tag.isCode {
			rawHTMLCode = append(rawHTMLCode, [2]int{tag.start, tag.end})
		}
	}
	mathSpans := findInlineMathSpans(line)
	var mdCodeMath [][2]int
	for _, ms := range mathSpans {
		if !enclosedInAny(ms[0], ms[1], rawHTMLCode) {
			mdCodeMath = append(mdCodeMath, ms)
		}
	}
	for _, sp := range findInlineFormatSpans(line, mathSpans) {
		if sp.isCode && !enclosedInAny(sp.openStart, sp.closeEnd, rawHTMLCode) {
			mdCodeMath = append(mdCodeMath, [2]int{sp.openStart, sp.closeEnd})
		}
	}
	for _, tag := range rawTags {
		if posInAny(tag.start, mdCodeMath) || posInAny(tag.closeStart, mdCodeMath) {
			continue
		}
		if tag.isCode {
			htmlCode = append(htmlCode, [2]int{tag.start, tag.end})
			continue
		}
		if tag.tag != "span" && tag.tag != "font" {
			continue
		}
		if _, ok := textColorTag(line[tag.start:tag.openEnd]); ok {
			wrappers = append(wrappers, tag)
		}
	}
	return wrappers, htmlCode
}

func hasStraddlingSeg(segs []mdInlineSeg, tag inlineHTMLSpan) bool {
	for _, seg := range segs {
		if seg.rawStart < tag.end && seg.rawEnd > tag.start && !(seg.rawStart >= tag.openEnd && seg.rawEnd <= tag.closeStart) {
			return true
		}
	}
	return false
}

func partitionDirectInner(wrappers []inlineHTMLSpan) []inlineHTMLSpan {
	var direct []inlineHTMLSpan
	for _, w := range wrappers {
		if len(direct) == 0 || w.start >= direct[len(direct)-1].end {
			direct = append(direct, w)
		}
	}
	return direct
}

func subWrappersInside(wrappers []inlineHTMLSpan, parent inlineHTMLSpan) []inlineHTMLSpan {
	var inner []inlineHTMLSpan
	for _, w := range wrappers {
		if w.start >= parent.openEnd && w.end <= parent.closeStart {
			inner = append(inner, w)
		}
	}
	return inner
}

func appendCoalescedEdit(edits *[]editor.Edit, start, end int, text string) {
	if start == end && text == "" {
		return
	}
	if n := len(*edits); n > 0 && (*edits)[n-1].End == start {
		(*edits)[n-1].End = end
		(*edits)[n-1].Text += text
		return
	}
	*edits = append(*edits, editor.Edit{Start: start, End: end, Text: text})
}

func trimASCIIWSRange(line string, lo, hi int) (int, int) {
	lo = hi - len(strings.TrimLeft(line[lo:hi], " \t"))
	hi = lo + len(strings.TrimRight(line[lo:hi], " \t\r"))
	return lo, hi
}

func isEditableColorSeg(seg mdInlineSeg) bool {
	return seg.kind == mdSpanText || seg.kind == mdSpanLink
}

func validSegParts(line string, seg mdInlineSeg, lineSelStart, lineSelEnd int, protected [][2]int, open, close string) [][2]int {
	if !isEditableColorSeg(seg) {
		return nil
	}
	lo, hi := max(seg.rawStart, lineSelStart), min(seg.rawEnd, lineSelEnd)
	if lo >= hi {
		return nil
	}
	tokens := inlineAtomicTokens(line, seg.rawStart, seg.rawEnd)
	var parts [][2]int
	for _, p := range subtractRanges(lo, hi, protected) {
		if strings.TrimSpace(line[p[0]:p[1]]) == "" {
			continue
		}
		insertLo := p[0] > seg.rawStart || open != ""
		insertHi := p[1] < seg.rawEnd || close != ""
		if splitsAtomicToken(line, seg.rawStart, p[0], p[1], tokens, insertLo, insertHi) {
			continue
		}
		parts = append(parts, p)
	}
	return parts
}

type lineColorCursor struct {
	line          string
	base          int
	lineSelStart  int
	lineSelEnd    int
	open          string
	close         string
	protected     [][2]int
	htmlCodeSpans [][2]int
	edits         *[]editor.Edit
	delta         *int
	selStart      *int
	selEnd        *int
}

func (lc *lineColorCursor) emit(start, end int, text string) {
	appendCoalescedEdit(lc.edits, lc.base+start, lc.base+end, text)
	*lc.delta += len(text) - (end - start)
}

func (lc *lineColorCursor) trackSel(postLo, postHi int) {
	if *lc.selStart < 0 || postLo < *lc.selStart {
		*lc.selStart = postLo
	}
	if postHi > *lc.selEnd {
		*lc.selEnd = postHi
	}
}

func (lc *lineColorCursor) codeElementBounds(seg mdInlineSeg, minStart, limitEnd int) (int, int, bool) {
	if seg.kind == mdSpanCode {
		for _, hc := range lc.htmlCodeSpans {
			if seg.rawStart >= hc[0] && seg.rawEnd <= hc[1] && hc[0] >= minStart && hc[1] <= limitEnd {
				return hc[0], hc[1], true
			}
		}
		closeRun := 0
		for seg.rawEnd+closeRun < limitEnd && lc.line[seg.rawEnd+closeRun] == '`' {
			closeRun++
		}
		if closeRun < 1 || closeRun > 2 {
			return 0, 0, false
		}
		cs := seg.rawStart - closeRun
		ce := seg.rawEnd + closeRun
		if cs < minStart || ce > limitEnd {
			return 0, 0, false
		}
		for i := cs; i < seg.rawStart; i++ {
			if lc.line[i] != '`' {
				return 0, 0, false
			}
		}
		if endsWithOddBackslashes(lc.line, 0, cs) {
			return 0, 0, false
		}
		return cs, ce, true
	}
	return seg.rawStart, seg.rawEnd, seg.rawStart >= minStart && seg.rawEnd <= limitEnd
}

func (lc *lineColorCursor) applyOutsideSeg(seg mdInlineSeg) {
	if seg.kind == mdSpanCode || seg.kind == mdSpanMath {
		cs, ce, ok := lc.codeElementBounds(seg, 0, len(lc.line))
		if !ok || lc.lineSelEnd <= cs || lc.lineSelStart >= ce || overlapsAny(cs, ce, lc.protected) {
			return
		}
		if lc.open == "" {
			lc.trackSel(lc.base+max(cs, lc.lineSelStart)+*lc.delta, lc.base+min(ce, lc.lineSelEnd)+*lc.delta)
			return
		}
		lc.emit(cs, cs, lc.open)
		lc.trackSel(lc.base+max(cs, lc.lineSelStart)+*lc.delta, lc.base+min(ce, lc.lineSelEnd)+*lc.delta)
		lc.emit(ce, ce, lc.close)
		return
	}
	if !isEditableColorSeg(seg) {
		return
	}
	lo, hi := max(seg.rawStart, lc.lineSelStart), min(seg.rawEnd, lc.lineSelEnd)
	if lo >= hi {
		return
	}
	tokens := inlineAtomicTokens(lc.line, seg.rawStart, seg.rawEnd)
	for _, r := range subtractRanges(lo, hi, lc.protected) {
		// Keep indentation and Markdown's two-space hard line breaks outside new tags.
		r0, r1 := trimASCIIWSRange(lc.line, r[0], r[1])
		if r0 >= r1 {
			continue
		}
		if lc.open == "" {
			lc.trackSel(lc.base+r0+*lc.delta, lc.base+r1+*lc.delta)
			continue
		}
		if splitsAtomicToken(lc.line, seg.rawStart, r0, r1, tokens, true, true) {
			continue
		}
		lc.emit(r0, r0, lc.open)
		lc.trackSel(lc.base+r0+*lc.delta, lc.base+r1+*lc.delta)
		lc.emit(r1, r1, lc.close)
	}
}

func segsSliceInRange(segs []mdInlineSeg, start, end int) []mdInlineSeg {
	lo := 0
	for lo < len(segs) && segs[lo].rawStart < start {
		lo++
	}
	hi := lo
	for hi < len(segs) && segs[hi].rawEnd <= end {
		hi++
	}
	return segs[lo:hi]
}

func (lc *lineColorCursor) applyWrapper(tag inlineHTMLSpan, wSegs []mdInlineSeg, innerWrappers []inlineHTMLSpan) {
	bodyStart, bodyEnd := tag.openEnd, tag.closeStart
	if lc.lineSelEnd <= bodyStart || lc.lineSelStart >= bodyEnd {
		return
	}
	oldOpen, oldClose := lc.line[tag.start:bodyStart], lc.line[bodyEnd:tag.end]
	sameColor := len(innerWrappers) == 0 && oldOpen == lc.open && (lc.open == "" || oldClose == lc.close)

	allSegsSelected := len(wSegs) > 0 && len(innerWrappers) == 0 && !overlapsAny(bodyStart, bodyEnd, lc.protected)
	for _, seg := range wSegs {
		if lc.lineSelStart > seg.rawStart || lc.lineSelEnd < seg.rawEnd {
			allSegsSelected = false
			break
		}
	}
	fullWrapper := (lc.lineSelStart <= bodyStart && lc.lineSelEnd >= bodyEnd) || allSegsSelected

	if fullWrapper {
		if sameColor {
			lc.trackSel(lc.base+max(bodyStart, lc.lineSelStart)+*lc.delta, lc.base+min(bodyEnd, lc.lineSelEnd)+*lc.delta)
			return
		}
		lc.emit(tag.start, bodyStart, lc.open)
		postSelLo := lc.base + max(bodyStart, lc.lineSelStart) + *lc.delta
		var strip [][2]int
		for _, iw := range innerWrappers {
			strip = append(strip, [2]int{iw.start, iw.openEnd}, [2]int{iw.closeStart, iw.end})
		}
		slices.SortFunc(strip, func(a, b [2]int) int {
			return a[0] - b[0]
		})
		for _, r := range strip {
			lc.emit(r[0], r[1], "")
		}
		postSelHi := lc.base + min(bodyEnd, lc.lineSelEnd) + *lc.delta
		lc.trackSel(postSelLo, postSelHi)
		lc.emit(bodyEnd, tag.end, lc.close)
		return
	}

	if sameColor {
		for _, seg := range wSegs {
			if seg.kind == mdSpanCode || seg.kind == mdSpanMath {
				if cs, ce, ok := lc.codeElementBounds(seg, bodyStart, bodyEnd); ok && lc.lineSelEnd > cs && lc.lineSelStart < ce {
					lc.trackSel(lc.base+max(cs, lc.lineSelStart)+*lc.delta, lc.base+min(ce, lc.lineSelEnd)+*lc.delta)
				}
				continue
			}
			if !isEditableColorSeg(seg) {
				continue
			}
			lo, hi := max(seg.rawStart, lc.lineSelStart), min(seg.rawEnd, lc.lineSelEnd)
			if lo < hi {
				lc.trackSel(lc.base+lo+*lc.delta, lc.base+hi+*lc.delta)
			}
		}
		return
	}

	directInner := partitionDirectInner(innerWrappers)
	// When recoloring inside a single inner wrapper, edit it in place instead of splitting the outer span.
	if lc.open != "" {
		for _, iw := range directInner {
			if lc.lineSelStart >= iw.openEnd && lc.lineSelEnd <= iw.closeStart {
				lc.applyWrapper(iw, segsSliceInRange(wSegs, iw.openEnd, iw.closeStart), subWrappersInside(innerWrappers, iw))
				return
			}
		}
	}

	// Single-segment wrapper: split in place so unselected sides preserve their original color.
	if len(wSegs) == 1 && len(innerWrappers) == 0 && wSegs[0].rawStart == bodyStart && wSegs[0].rawEnd == bodyEnd && isEditableColorSeg(wSegs[0]) {
		parts := validSegParts(lc.line, wSegs[0], lc.lineSelStart, lc.lineSelEnd, lc.protected, lc.open, lc.close)
		if len(parts) == 0 {
			return
		}
		for idx, p := range parts {
			if idx == 0 {
				if p[0] == bodyStart {
					lc.emit(tag.start, bodyStart, lc.open)
				} else {
					lc.emit(p[0], p[0], oldClose+lc.open)
				}
			} else {
				lc.emit(parts[idx-1][1], parts[idx-1][1], lc.close+oldOpen)
				lc.emit(p[0], p[0], oldClose+lc.open)
			}
			lc.trackSel(lc.base+p[0]+*lc.delta, lc.base+p[1]+*lc.delta)
		}
		last := parts[len(parts)-1]
		if last[1] == bodyEnd {
			lc.emit(bodyEnd, tag.end, lc.close)
		} else {
			lc.emit(last[1], last[1], lc.close+oldOpen)
		}
		return
	}

	segParts := make([][][2]int, len(wSegs))
	codeSegSelected := make([]bool, len(wSegs))
	hasAny := false
	for idx, seg := range wSegs {
		if seg.kind == mdSpanCode || seg.kind == mdSpanMath {
			if cs, ce, ok := lc.codeElementBounds(seg, bodyStart, bodyEnd); ok && lc.lineSelEnd > cs && lc.lineSelStart < ce && !overlapsAny(cs, ce, lc.protected) {
				codeSegSelected[idx] = true
				hasAny = true
			}
			continue
		}
		parts := validSegParts(lc.line, seg, lc.lineSelStart, lc.lineSelEnd, lc.protected, lc.open, lc.close)
		if len(parts) > 0 {
			segParts[idx] = parts
			hasAny = true
		}
	}
	if !hasAny {
		return
	}
	for _, iw := range directInner {
		if hasStraddlingSeg(wSegs, iw) {
			return
		}
	}

	lc.emit(tag.start, bodyStart, "")
	prevEnd := bodyStart
	wrapUnselected := func(segStart, a, b int, tokens [][2]int) {
		for _, u := range subtractRanges(a, b, lc.protected) {
			if strings.TrimSpace(lc.line[u[0]:u[1]]) == "" {
				continue
			}
			if splitsAtomicToken(lc.line, segStart, u[0], u[1], tokens, u[0] > bodyStart, u[1] < bodyEnd) {
				continue
			}
			lc.emit(u[0], u[0], oldOpen)
			lc.emit(u[1], u[1], oldClose)
			if u[1] > prevEnd {
				prevEnd = u[1]
			}
		}
	}
	emitPlainSeg := func(idx int) {
		seg := wSegs[idx]
		if seg.kind == mdSpanCode || seg.kind == mdSpanMath {
			if cs, ce, ok := lc.codeElementBounds(seg, prevEnd, bodyEnd); ok {
				if codeSegSelected[idx] {
					if lc.open != "" {
						lc.emit(cs, cs, lc.open)
					}
					lc.trackSel(lc.base+max(cs, lc.lineSelStart)+*lc.delta, lc.base+min(ce, lc.lineSelEnd)+*lc.delta)
					if lc.close != "" {
						lc.emit(ce, ce, lc.close)
					}
				} else if !overlapsAny(cs, ce, lc.protected) {
					lc.emit(cs, cs, oldOpen)
					lc.emit(ce, ce, oldClose)
				}
				if ce > prevEnd {
					prevEnd = ce
				}
			} else if seg.rawEnd > prevEnd {
				prevEnd = seg.rawEnd
			}
			return
		}
		if !isEditableColorSeg(seg) {
			if seg.rawEnd > prevEnd {
				prevEnd = seg.rawEnd
			}
			return
		}
		tokens := inlineAtomicTokens(lc.line, seg.rawStart, seg.rawEnd)
		parts := segParts[idx]
		if len(parts) == 0 {
			wrapUnselected(seg.rawStart, seg.rawStart, seg.rawEnd, tokens)
			if seg.rawEnd > prevEnd {
				prevEnd = seg.rawEnd
			}
			return
		}
		cursor := seg.rawStart
		for _, p := range parts {
			if cursor < p[0] {
				wrapUnselected(seg.rawStart, cursor, p[0], tokens)
			}
			if lc.open != "" {
				lc.emit(p[0], p[0], lc.open)
			}
			lc.trackSel(lc.base+p[0]+*lc.delta, lc.base+p[1]+*lc.delta)
			if lc.close != "" {
				lc.emit(p[1], p[1], lc.close)
			}
			if p[1] > prevEnd {
				prevEnd = p[1]
			}
			cursor = p[1]
		}
		if cursor < seg.rawEnd {
			wrapUnselected(seg.rawStart, cursor, seg.rawEnd, tokens)
		}
		if seg.rawEnd > prevEnd {
			prevEnd = seg.rawEnd
		}
	}

	idx := 0
	for _, iw := range directInner {
		for idx < len(wSegs) && wSegs[idx].rawEnd <= iw.start {
			emitPlainSeg(idx)
			idx++
		}
		for idx < len(wSegs) && wSegs[idx].rawStart < iw.openEnd {
			idx++
		}
		iwStart := idx
		for idx < len(wSegs) && wSegs[idx].rawEnd <= iw.closeStart {
			idx++
		}
		lc.applyWrapper(iw, wSegs[iwStart:idx], subWrappersInside(innerWrappers, iw))
		if iw.end > prevEnd {
			prevEnd = iw.end
		}
		for idx < len(wSegs) && wSegs[idx].rawStart < iw.end {
			idx++
		}
	}
	for idx < len(wSegs) {
		emitPlainSeg(idx)
		idx++
	}
	lc.emit(bodyEnd, tag.end, "")
}

func applyLineTextColor(lc *lineColorCursor) {
	segs := parseInlineMarkdownSegs(lc.line)
	wrappers, htmlCode := findTextColorWrappersAndHTMLCode(lc.line)
	lc.htmlCodeSpans = htmlCode
	topWrappers := partitionDirectInner(wrappers)

	sIdx := 0
	for _, top := range topWrappers {
		for sIdx < len(segs) && segs[sIdx].rawEnd <= top.start {
			lc.applyOutsideSeg(segs[sIdx])
			sIdx++
		}
		if hasStraddlingSeg(segs, top) {
			for sIdx < len(segs) && segs[sIdx].rawStart < top.end {
				sIdx++
			}
			continue
		}
		for sIdx < len(segs) && segs[sIdx].rawStart < top.openEnd {
			sIdx++
		}
		wStart := sIdx
		for sIdx < len(segs) && segs[sIdx].rawEnd <= top.closeStart {
			sIdx++
		}
		lc.applyWrapper(top, segs[wStart:sIdx], subWrappersInside(wrappers, top))
		for sIdx < len(segs) && segs[sIdx].rawStart < top.end {
			sIdx++
		}
	}
	for sIdx < len(segs) {
		lc.applyOutsideSeg(segs[sIdx])
		sIdx++
	}
}

// SetSelectionTextColor colors Markdown prose without spanning line breaks or
// changing links' destinations or block markers; inline code and inline math are
// wrapped outside their delimiters without altering code or formula syntax.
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
		lc := lineColorCursor{
			line:         line,
			base:         base,
			lineSelStart: sel.Start() - base,
			lineSelEnd:   sel.End() - base,
			open:         open,
			close:        close,
			protected:    protectedColorRanges(line),
			edits:        &edits,
			delta:        &delta,
			selStart:     &start,
			selEnd:       &end,
		}
		applyLineTextColor(&lc)
	}
	filtered := edits[:0]
	for _, e := range edits {
		if b.Slice(e.Start, e.End) != e.Text {
			filtered = append(filtered, e)
		}
	}
	if len(filtered) == 0 {
		return false
	}
	b.Edit(filtered...)
	if start >= 0 {
		if sel.Anchor > sel.Head {
			start, end = end, start
		}
		st.Select(start, end)
	}
	return true
}
