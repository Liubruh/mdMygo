package livepreview

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// ExpandSelectionForMarkdownCopy 将 Live Preview 中因隐藏语法标记而被跳过边界的选区扩展为完整合法的 Markdown 字节区间。
func ExpandSelectionForMarkdownCopy(b *editor.Buffer, start, end int) (int, int) {
	if b == nil {
		return start, end
	}
	lo, hi := start, end
	if hi < lo {
		lo, hi = hi, lo
	}
	bufLen := b.Len()
	if lo < 0 {
		lo = 0
	}
	if hi > bufLen {
		hi = bufLen
	}
	if lo >= hi {
		return start, end
	}

	startPos := b.Pos(lo)
	endPos := b.Pos(hi)
	startLine := startPos.Line
	effectiveEndLine := endPos.Line
	trailingNL := endPos.Col == 0 && endPos.Line > startLine
	if trailingNL {
		effectiveEndLine = endPos.Line - 1
	}

	startCol := startPos.Col
	if !isLineInsideFencedCode(b, startLine) {
		startText := b.Line(startLine)
		endBound := len(startText)
		if effectiveEndLine == startLine && !trailingNL && endPos.Col < endBound {
			endBound = endPos.Col
		}
		var newEnd int
		startCol, newEnd = normalizeInlineBounds(startText, startCol, endBound)
		if effectiveEndLine == startLine && !trailingNL {
			hi = b.Offset(editor.Pos{Line: startLine, Col: newEnd})
			endPos = b.Pos(hi)
		}
		if prefixLen := markdownLinePrefixLen(startText); prefixLen > 0 && startCol > 0 {
			trimmedEnd := len(strings.TrimRight(startText, " \t\r"))
			if startCol < prefixLen ||
				(startCol == prefixLen && (effectiveEndLine > startLine || trailingNL || endPos.Col >= trimmedEnd)) {
				startCol = 0
			}
		}
		lo = b.Offset(editor.Pos{Line: startLine, Col: startCol})
	}

	if !trailingNL && effectiveEndLine > startLine && !isLineInsideFencedCode(b, effectiveEndLine) {
		endText := b.Line(effectiveEndLine)
		_, endCol := normalizeInlineBounds(endText, 0, endPos.Col)
		if prefixLen := markdownLinePrefixLen(endText); prefixLen > 0 && endCol > 0 && endCol < prefixLen {
			endCol = prefixLen
		}
		hi = b.Offset(editor.Pos{Line: effectiveEndLine, Col: endCol})
	}
	return lo, hi
}

// ExpandSelectionsForMarkdownCopy 批量扩展选区并保留每条选区原有的方向（Anchor/Head）。
func ExpandSelectionsForMarkdownCopy(b *editor.Buffer, sels []editor.Selection) ([]editor.Selection, bool) {
	if b == nil || len(sels) == 0 {
		return nil, false
	}
	out := make([]editor.Selection, len(sels))
	changed := false
	for i, s := range sels {
		lo, hi := s.Start(), s.End()
		if lo == hi {
			out[i] = s
			continue
		}
		newLo, newHi := ExpandSelectionForMarkdownCopy(b, lo, hi)
		if newLo != lo || newHi != hi {
			changed = true
		}
		if s.Head >= s.Anchor {
			out[i] = editor.Selection{Anchor: newLo, Head: newHi}
		} else {
			out[i] = editor.Selection{Anchor: newHi, Head: newLo}
		}
	}
	return out, changed
}

// CopyMarkdownForSelections 返回按 Markdown 边界补齐后的选中源码文本（多选区以换行符连接）。
func CopyMarkdownForSelections(b *editor.Buffer, sels []editor.Selection) string {
	if b == nil || len(sels) == 0 {
		return ""
	}
	expanded, _ := ExpandSelectionsForMarkdownCopy(b, sels)
	parts := make([]string, 0, len(expanded))
	for _, s := range expanded {
		if lo, hi := s.Start(), s.End(); lo < hi {
			parts = append(parts, b.Slice(lo, hi))
		}
	}
	return strings.Join(parts, "\n")
}

func isLineInsideFencedCode(b *editor.Buffer, targetLine int) bool {
	if b == nil || targetLine < 0 || targetLine >= b.LineCount() {
		return false
	}
	inFence := false
	var fenceMarker byte
	fenceCount := 0
	for i := 0; i <= targetLine; i++ {
		trimmed := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if !inFence {
			if marker, count, _, ok := FencePrefix(trimmed); ok {
				inFence = true
				fenceMarker = marker
				fenceCount = count
				if i == targetLine {
					return true
				}
			}
			continue
		}
		if i == targetLine {
			return true
		}
		if IsClosingFence(trimmed, fenceMarker, fenceCount) {
			inFence = false
			fenceMarker = 0
			fenceCount = 0
		}
	}
	return false
}

func normalizeInlineBounds(line string, lo, hi int) (int, int) {
	if lo < 0 {
		lo = 0
	}
	if hi > len(line) {
		hi = len(line)
	}
	if lo >= hi || line == "" {
		return lo, hi
	}

	mathSpans := findInlineMathSpans(line)
	formatSpans := findInlineFormatSpans(line, mathSpans)
	exclude := make([][2]int, 0, len(mathSpans)+len(formatSpans))
	exclude = append(exclude, mathSpans...)
	for _, f := range formatSpans {
		if f.isCode {
			exclude = append(exclude, [2]int{f.openStart, f.closeEnd})
		}
	}
	mdLinks := findMarkdownLinks(line)
	wikiLinks := findWikiLinks(line)
	htmlSpans := findInlineHTMLSpans(line, exclude)

	for {
		prevLo, prevHi := lo, hi
		for _, m := range mathSpans {
			delim := 1
			if m[1]-m[0] >= 4 && strings.HasPrefix(line[m[0]:], "$$") {
				delim = 2
			}
			lo, hi = expandDelimitedSpan(lo, hi, m[0], m[0]+delim, m[1]-delim, m[1])
		}
		for _, f := range formatSpans {
			lo, hi = expandDelimitedSpan(lo, hi, f.openStart, f.openEnd, f.closeStart, f.closeEnd)
		}
		for _, m := range mdLinks {
			if overlapsAny(m.start, m.end, exclude) {
				continue
			}
			lo, hi = expandDelimitedSpan(lo, hi, m.start, m.openEnd, m.tailStart, m.end)
			if m.isImage {
				lo, hi = expandAtomicSpan(lo, hi, m.start, m.end)
			}
		}
		for _, w := range wikiLinks {
			if overlapsAny(w.start, w.end, exclude) {
				continue
			}
			lo, hi = expandDelimitedSpan(lo, hi, w.start, w.openEnd, w.tailStart, w.end)
		}
		for _, h := range htmlSpans {
			if h.isBR || h.entityText != "" {
				lo, hi = expandAtomicSpan(lo, hi, h.start, h.end)
				continue
			}
			if h.openEnd > h.start && h.closeStart >= h.openEnd && h.end > h.closeStart {
				lo, hi = expandDelimitedSpan(lo, hi, h.start, h.openEnd, h.closeStart, h.end)
			}
		}
		if lo == prevLo && hi == prevHi {
			break
		}
	}
	return lo, hi
}

// TrimSelectionForAnnotationQuote trims leading block prefixes and accidental Markdown/HTML
// formatting delimiters swept into a Live Preview selection while keeping inline math intact.
func TrimSelectionForAnnotationQuote(b *editor.Buffer, start, end int) (int, int) {
	if b == nil {
		return start, end
	}
	lo, hi := start, end
	if hi < lo {
		lo, hi = hi, lo
	}
	bufLen := b.Len()
	if lo < 0 {
		lo = 0
	}
	if hi > bufLen {
		hi = bufLen
	}
	if lo >= hi {
		return start, end
	}
	origLo, origHi := lo, hi

	startPos := b.Pos(lo)
	endPos := b.Pos(hi)
	startLine := startPos.Line
	if isLineInsideFencedCode(b, startLine) {
		return lo, hi
	}
	effectiveEndLine := endPos.Line
	trailingNL := endPos.Col == 0 && endPos.Line > startLine
	if trailingNL {
		effectiveEndLine = endPos.Line - 1
	}

	startText := b.Line(startLine)
	startTrimmed := strings.TrimRight(startText, "\r")
	startCol := startPos.Col
	if prefixLen := markdownLinePrefixLen(startText); prefixLen > 0 && startCol < prefixLen {
		if effectiveEndLine > startLine || trailingNL || endPos.Col > prefixLen {
			startCol = prefixLen
		}
	}
	endBound := len(startTrimmed)
	if effectiveEndLine == startLine && !trailingNL && endPos.Col < endBound {
		endBound = endPos.Col
	}
	var newEnd int
	startCol, newEnd = trimInlineBounds(startTrimmed, startCol, endBound)
	if effectiveEndLine == startLine {
		hi = b.Offset(editor.Pos{Line: startLine, Col: newEnd})
		endPos = b.Pos(hi)
	}
	lo = b.Offset(editor.Pos{Line: startLine, Col: startCol})

	if effectiveEndLine > startLine && !isLineInsideFencedCode(b, effectiveEndLine) {
		endText := strings.TrimRight(b.Line(effectiveEndLine), "\r")
		endLimit := min(endPos.Col, len(endText))
		if trailingNL {
			endLimit = len(endText)
		}
		_, endCol := trimInlineBounds(endText, 0, endLimit)
		hi = b.Offset(editor.Pos{Line: effectiveEndLine, Col: endCol})
	}
	if lo >= hi {
		return origLo, origHi
	}
	return lo, hi
}

func trimInlineBounds(line string, lo, hi int) (int, int) {
	if lo < 0 {
		lo = 0
	}
	if hi > len(line) {
		hi = len(line)
	}
	if lo >= hi || line == "" {
		return lo, hi
	}

	mathSpans := findInlineMathSpans(line)
	formatSpans := findInlineFormatSpans(line, mathSpans)
	exclude := make([][2]int, 0, len(mathSpans)+len(formatSpans))
	exclude = append(exclude, mathSpans...)
	for _, f := range formatSpans {
		if f.isCode {
			exclude = append(exclude, [2]int{f.openStart, f.closeEnd})
		}
	}
	mdLinks := findMarkdownLinks(line)
	wikiLinks := findWikiLinks(line)
	htmlSpans := findInlineHTMLSpans(line, exclude)

	for {
		prevLo, prevHi := lo, hi
		for _, f := range formatSpans {
			lo, hi = trimDelimitedSpan(lo, hi, f.openStart, f.openEnd, f.closeStart, f.closeEnd)
		}
		for _, m := range mdLinks {
			if m.isImage || overlapsAny(m.start, m.end, exclude) {
				continue
			}
			lo, hi = trimDelimitedSpan(lo, hi, m.start, m.openEnd, m.tailStart, m.end)
		}
		for _, w := range wikiLinks {
			if overlapsAny(w.start, w.end, exclude) {
				continue
			}
			lo, hi = trimDelimitedSpan(lo, hi, w.start, w.openEnd, w.tailStart, w.end)
		}
		for _, h := range htmlSpans {
			if h.isBR || h.entityText != "" {
				continue
			}
			if h.openEnd > h.start && h.closeStart >= h.openEnd && h.end > h.closeStart {
				lo, hi = trimDelimitedSpan(lo, hi, h.start, h.openEnd, h.closeStart, h.end)
			}
		}
		if lo == prevLo && hi == prevHi {
			break
		}
	}
	return lo, hi
}

func trimDelimitedSpan(lo, hi, openStart, openEnd, closeStart, closeEnd int) (int, int) {
	if ((lo > openStart && lo < openEnd) || (lo == openStart && hi <= closeEnd)) && openEnd < hi {
		lo = openEnd
	}
	if ((hi > closeStart && hi < closeEnd) || (hi == closeEnd && lo >= openStart)) && lo < closeStart {
		hi = closeStart
	}
	return lo, hi
}

func expandDelimitedSpan(lo, hi, openStart, openEnd, closeStart, closeEnd int) (int, int) {
	if openStart < lo && lo < openEnd && hi > openStart {
		lo = openStart
	}
	if closeStart < hi && hi < closeEnd && lo < closeEnd {
		hi = closeEnd
	}
	if lo <= openEnd && hi >= closeStart && lo < closeEnd && hi > openStart {
		if openStart < lo {
			lo = openStart
		}
		if closeEnd > hi {
			hi = closeEnd
		}
	}
	return lo, hi
}

func expandAtomicSpan(lo, hi, start, end int) (int, int) {
	if start < lo && lo < end && hi > start {
		lo = start
	}
	if start < hi && hi < end && lo < end {
		hi = end
	}
	return lo, hi
}

func markdownLinePrefixLen(line string) int {
	p := 0
	for p < len(line) {
		if m := reQuote.FindStringIndex(line[p:]); m != nil && m[0] == 0 {
			p += m[1]
			continue
		}
		break
	}
	rest := line[p:]
	switch {
	case reHeading.MatchString(rest):
		if m := reHeading.FindStringIndex(rest); m != nil {
			p += m[1]
		}
	case reTask.MatchString(rest):
		if m := reTask.FindStringIndex(rest); m != nil {
			adv := m[1]
			if adv < len(rest) && (rest[adv] == ' ' || rest[adv] == '\t') {
				adv++
			}
			p += adv
		}
	case reBullet.MatchString(rest):
		if m := reBullet.FindStringIndex(rest); m != nil {
			p += m[1]
		}
	case reOrderedList.MatchString(rest):
		if m := reOrderedList.FindStringIndex(rest); m != nil {
			p += m[1]
		}
	}
	return p
}
