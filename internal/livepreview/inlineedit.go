package livepreview

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// InlineStyle represents the active inline formatting applied to typed text.
type InlineStyle struct {
	Color  string // normalized "#RRGGBB" or ""
	Bold   bool
	Italic bool
	Strike bool
	Code   bool
}

// IsZero reports whether no inline formatting or color is active.
func (s InlineStyle) IsZero() bool {
	return s.Color == "" && !s.Bold && !s.Italic && !s.Strike && !s.Code
}

func (s InlineStyle) normalized() (InlineStyle, bool) {
	if s.Color != "" {
		hex, ok := NormalizeTextColor(s.Color)
		if !ok {
			return InlineStyle{}, false
		}
		s.Color = hex
	}
	return s, true
}

type inlineWrapKind uint8

const (
	wrapCode inlineWrapKind = iota + 1
	wrapBold
	wrapItalic
	wrapStrike
	wrapColor
	wrapHTML
)

type inlineWrapper struct {
	kind       inlineWrapKind
	openStart  int
	openEnd    int
	closeStart int
	closeEnd   int
	color      string
	openMark   string
	closeMark  string
}

func isInlineEditBlockedLine(b *editor.Buffer, lineIdx int) bool {
	if b == nil || lineIdx < 0 || lineIdx >= b.LineCount() {
		return true
	}
	from := 0
	if _, fmEnd, ok := ParseFrontmatter(b); ok {
		if lineIdx <= fmEnd {
			return true
		}
		from = fmEnd + 1
	}
	for i := from; i <= lineIdx; i++ {
		trimmed := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if _, _, _, ok := FencePrefix(trimmed); ok {
			_, end, _ := fencedCodeEnd(b, i)
			if lineIdx <= end {
				return true
			}
			i = end
			continue
		}
		if strings.HasPrefix(trimmed, "<") {
			if end, ok := detectHTMLCommentRange(b, i); ok {
				if lineIdx <= end {
					return true
				}
				i = end
				continue
			}
			if _, _, end, ok := detectHTMLPreRange(b, i); ok {
				if lineIdx <= end {
					return true
				}
				i = end
				continue
			}
		}
		if _, mathEnd, ok := displayMathRange(b, i); ok {
			if lineIdx <= mathEnd {
				return true
			}
			i = mathEnd
			continue
		}
		if i == lineIdx {
			if reHR.MatchString(b.Line(i)) || IsStandaloneImageLine(trimmed) || reFootnoteDefLine.MatchString(b.Line(i)) {
				return true
			}
		}
	}
	return false
}

func collectLineWrappers(line string) []inlineWrapper {
	mathSpans := findInlineMathSpans(line)
	fmtSpans := findInlineFormatSpans(line, mathSpans)
	var wrappers []inlineWrapper
	var codeBounds [][2]int
	for _, sp := range fmtSpans {
		openMark := line[sp.openStart:sp.openEnd]
		closeMark := line[sp.closeStart:sp.closeEnd]
		if !sp.isCode && (openMark == "***" || openMark == "___") && len(closeMark) == 3 {
			wrappers = append(wrappers,
				inlineWrapper{
					kind:       wrapBold,
					openStart:  sp.openStart,
					openEnd:    sp.openStart + 2,
					closeStart: sp.closeEnd - 2,
					closeEnd:   sp.closeEnd,
					openMark:   openMark[:2],
					closeMark:  closeMark[:2],
				},
				inlineWrapper{
					kind:       wrapItalic,
					openStart:  sp.openStart + 2,
					openEnd:    sp.openEnd,
					closeStart: sp.closeStart,
					closeEnd:   sp.closeStart + 1,
					openMark:   openMark[2:],
					closeMark:  closeMark[2:],
				},
			)
			continue
		}
		var kind inlineWrapKind
		switch {
		case sp.isCode:
			kind = wrapCode
			codeBounds = append(codeBounds, [2]int{sp.openStart, sp.closeEnd})
		case openMark == "**" || openMark == "__":
			kind = wrapBold
		case openMark == "*" || openMark == "_":
			kind = wrapItalic
		case openMark == "~~":
			kind = wrapStrike
		default:
			continue
		}
		wrappers = append(wrappers, inlineWrapper{
			kind:       kind,
			openStart:  sp.openStart,
			openEnd:    sp.openEnd,
			closeStart: sp.closeStart,
			closeEnd:   sp.closeEnd,
			openMark:   openMark,
			closeMark:  closeMark,
		})
	}
	mdLinkBounds := markdownLinkExcludeBounds(line, mathSpans)
	htmlExclude := make([][2]int, 0, len(mathSpans)+len(codeBounds)+len(mdLinkBounds))
	htmlExclude = append(htmlExclude, mathSpans...)
	htmlExclude = append(htmlExclude, codeBounds...)
	htmlExclude = append(htmlExclude, mdLinkBounds...)
	for _, hs := range findInlineHTMLSpans(line, htmlExclude) {
		if hs.openEnd <= hs.start || hs.end <= hs.closeStart {
			continue
		}
		if col, ok := textColorTag(line[hs.start:hs.openEnd]); ok {
			wrappers = append(wrappers, inlineWrapper{
				kind:       wrapColor,
				openStart:  hs.start,
				openEnd:    hs.openEnd,
				closeStart: hs.closeStart,
				closeEnd:   hs.end,
				color:      fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B),
				openMark:   line[hs.start:hs.openEnd],
				closeMark:  line[hs.closeStart:hs.end],
			})
			continue
		}
		wrappers = append(wrappers, inlineWrapper{
			kind:       wrapHTML,
			openStart:  hs.start,
			openEnd:    hs.openEnd,
			closeStart: hs.closeStart,
			closeEnd:   hs.end,
			openMark:   line[hs.start:hs.openEnd],
			closeMark:  line[hs.closeStart:hs.end],
		})
	}
	slices.SortFunc(wrappers, func(a, b inlineWrapper) int {
		if a.openStart != b.openStart {
			return a.openStart - b.openStart
		}
		return b.closeEnd - a.closeEnd
	})
	return wrappers
}

func hiddenDelimRanges(wrappers []inlineWrapper) [][2]int {
	if len(wrappers) == 0 {
		return nil
	}
	raw := make([][2]int, 0, len(wrappers)*2)
	for _, w := range wrappers {
		raw = append(raw, [2]int{w.openStart, w.openEnd}, [2]int{w.closeStart, w.closeEnd})
	}
	slices.SortFunc(raw, func(a, b [2]int) int {
		if a[0] != b[0] {
			return a[0] - b[0]
		}
		return a[1] - b[1]
	})
	out := raw[:0]
	for _, r := range raw {
		if len(out) > 0 && r[0] <= out[len(out)-1][1] {
			if r[1] > out[len(out)-1][1] {
				out[len(out)-1][1] = r[1]
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

func enclosingWrappers(wrappers []inlineWrapper, col int) []inlineWrapper {
	var enc []inlineWrapper
	for _, w := range wrappers {
		if w.openEnd <= col && col <= w.closeStart {
			enc = append(enc, w)
		}
	}
	return enc
}

// wrapperBoundaryAt resolves a caret sitting anywhere inside or adjacent to a
// contiguous run of closing markers into the enclosing wrappers at that edge,
// without crossing into an immediately following opening marker.
func wrapperBoundaryAt(wrappers []inlineWrapper, col int) (enc []inlineWrapper, innerEnd, outerEnd int, atClosing bool) {
	lo, hi := col, col
	for {
		expanded := false
		for _, w := range wrappers {
			if w.closeStart <= hi && lo <= w.closeEnd {
				if w.closeStart < lo {
					lo = w.closeStart
					expanded = true
					atClosing = true
				}
				if w.closeEnd > hi {
					hi = w.closeEnd
					expanded = true
					atClosing = true
				}
			}
		}
		if !expanded {
			break
		}
	}
	if atClosing {
		return enclosingWrappers(wrappers, lo), lo, hi, true
	}
	return enclosingWrappers(wrappers, col), col, col, false
}

func styleFromWrappers(ws []inlineWrapper) InlineStyle {
	var st InlineStyle
	for _, w := range ws {
		switch w.kind {
		case wrapCode:
			st.Code = true
		case wrapBold:
			st.Bold = true
		case wrapItalic:
			st.Italic = true
		case wrapStrike:
			st.Strike = true
		case wrapColor:
			st.Color = w.color
		}
	}
	return st
}

func codeDelimiterFor(text string) (open, close string) {
	if !strings.Contains(text, "`") {
		return "`", "`"
	}
	maxRun := 0
	for i := 0; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		j := i + 1
		for j < len(text) && text[j] == '`' {
			j++
		}
		if j-i > maxRun {
			maxRun = j - i
		}
		i = j
	}
	fence := strings.Repeat("`", maxRun+1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		return fence + " ", " " + fence
	}
	return fence, fence
}

func buildWrapMarkers(s InlineStyle) (open, close string) {
	return buildWrapMarkersForText(s, "")
}

func buildWrapMarkersForText(s InlineStyle, text string) (open, close string) {
	var o strings.Builder
	var c strings.Builder
	// Place color outside backticks so Markdown inline code stays intact; keep
	// color inside emphasis delimiters to match SetSelectionTextColor output.
	outerColor := s.Color != "" && s.Code
	codeOpen, codeClose := "", ""
	if s.Code {
		codeOpen, codeClose = codeDelimiterFor(text)
	}
	if outerColor {
		o.WriteString(`<span style="color:` + s.Color + `">`)
	}
	if s.Bold {
		o.WriteString("**")
	}
	if s.Italic {
		o.WriteString("*")
	}
	if s.Strike {
		o.WriteString("~~")
	}
	if s.Code {
		o.WriteString(codeOpen)
	}
	if s.Color != "" && !outerColor {
		o.WriteString(`<span style="color:` + s.Color + `">`)
		c.WriteString("</span>")
	}
	if s.Code {
		c.WriteString(codeClose)
	}
	if s.Strike {
		c.WriteString("~~")
	}
	if s.Italic {
		c.WriteString("*")
	}
	if s.Bold {
		c.WriteString("**")
	}
	if outerColor {
		c.WriteString("</span>")
	}
	return o.String(), c.String()
}

func removeProvided(target InlineStyle, provided InlineStyle) InlineStyle {
	if provided.Bold {
		target.Bold = false
	}
	if provided.Italic {
		target.Italic = false
	}
	if provided.Strike {
		target.Strike = false
	}
	if provided.Code {
		target.Code = false
	}
	if provided.Color != "" && target.Color == provided.Color {
		target.Color = ""
	}
	return target
}

func wrapperMatchesTarget(w inlineWrapper, target InlineStyle) bool {
	switch w.kind {
	case wrapBold:
		return target.Bold
	case wrapItalic:
		return target.Italic
	case wrapStrike:
		return target.Strike
	case wrapCode:
		return target.Code
	case wrapColor:
		return target.Color != "" && target.Color == w.color
	case wrapHTML:
		return true
	default:
		return false
	}
}

// InlineStyleAt returns the active inline formatting style at byte offset.
func InlineStyleAt(b *editor.Buffer, offset int) InlineStyle {
	if b == nil || offset < 0 || offset > b.Len() {
		return InlineStyle{}
	}
	pos := b.Pos(offset)
	if isInlineEditBlockedLine(b, pos.Line) {
		return InlineStyle{}
	}
	raw := strings.TrimRight(b.Line(pos.Line), "\r")
	prefix := markdownLinePrefixLen(raw)
	if pos.Col < prefix {
		return InlineStyle{}
	}
	line := raw[prefix:]
	wrappers := collectLineWrappers(line)
	if len(wrappers) == 0 {
		return InlineStyle{}
	}
	enc := enclosingWrappers(wrappers, pos.Col-prefix)
	return styleFromWrappers(enc)
}

func isWordASCII(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func hasEmphasisStyle(s InlineStyle) bool {
	return (s.Bold || s.Italic || s.Strike) && !s.Code
}

func hasEmphasisMarks(s string) bool {
	return strings.ContainsAny(s, "*_~")
}

// EndsWithInlineCloser reports whether byte col on line sits immediately after
// a parsed closing Markdown or plain color HTML delimiter.
func EndsWithInlineCloser(line string, col int) bool {
	if col <= 0 || col > len(line) {
		return false
	}
	prefix := markdownLinePrefixLen(line)
	if col <= prefix {
		return false
	}
	rel := col - prefix
	for _, w := range collectLineWrappers(line[prefix:]) {
		if w.closeEnd == rel {
			return true
		}
	}
	return false
}

// HandleSubEditorInlineKeys protects hidden inline delimiters in embedded
// sub-editors (quotes, alerts, details, tables) on Backspace/Delete and Enter.
func HandleSubEditorInlineKeys(ed *editor.State, ev ui.InputEvent, handleEnter bool, onModify func()) bool {
	if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
		return false
	}
	switch ev.Key {
	case ui.KeyBackspace, ui.KeyDelete:
		if DeleteInlineBoundary(ed, ev.Key == ui.KeyDelete) {
			if onModify != nil {
				onModify()
			}
			return true
		}
	case ui.KeyEnter:
		if handleEnter && PrepareEnterInInlineWrappers(ed) {
			if onModify != nil {
				onModify()
			}
			return true
		}
	}
	return false
}

// StepOutForStyle repositions a caret at a contiguous closing edge to match next:
// past dropped outer wrappers (keeping matching outer wrappers open for merging),
// or inward to innerEnd when all enclosing wrappers already match next.
func StepOutForStyle(st *editor.State, next InlineStyle) bool {
	if st == nil || st.Buffer == nil || len(st.Selections()) != 1 {
		return false
	}
	next, ok := next.normalized()
	if !ok {
		return false
	}
	sel := st.Selection()
	if sel.Start() != sel.End() {
		return false
	}
	b := st.Buffer
	pos := b.Pos(sel.Head)
	if isInlineEditBlockedLine(b, pos.Line) {
		return false
	}
	raw := strings.TrimRight(b.Line(pos.Line), "\r")
	prefix := markdownLinePrefixLen(raw)
	if pos.Col < prefix {
		return false
	}
	line := raw[prefix:]
	col := pos.Col - prefix
	wrappers := collectLineWrappers(line)
	if len(wrappers) == 0 {
		return false
	}
	enc, innerEnd, outerEnd, atClosing := wrapperBoundaryAt(wrappers, col)
	if !atClosing || len(enc) == 0 {
		return false
	}
	keep := 0
	for keep < len(enc) && wrapperMatchesTarget(enc[keep], next) {
		if enc[keep].kind == wrapCode && (next.Bold || next.Italic || next.Strike || next.Color != "") {
			break
		}
		keep++
	}
	var targetCol int
	switch {
	case keep == 0:
		targetCol = outerEnd
	case keep == len(enc):
		targetCol = innerEnd
	default:
		targetCol = enc[keep].closeEnd
		if targetCol > outerEnd {
			targetCol = outerEnd
		}
	}
	base := b.Offset(editor.Pos{Line: pos.Line, Col: prefix})
	target := base + targetCol
	if target == sel.Head {
		return false
	}
	st.Select(target, target)
	return true
}

func computeRangeStyleEdit(
	b *editor.Buffer,
	start, end int,
	text string,
	style InlineStyle,
	allowExpandStart bool,
) (editStart, editEnd int, editText string, caretOff int, ok bool) {
	posStart, posEnd := b.Pos(start), b.Pos(end)
	if posStart.Line != posEnd.Line || isInlineEditBlockedLine(b, posStart.Line) {
		return 0, 0, "", 0, false
	}
	raw := strings.TrimRight(b.Line(posStart.Line), "\r")
	prefix := markdownLinePrefixLen(raw)
	if posStart.Col < prefix {
		return 0, 0, "", 0, false
	}
	prevRaw := raw[:posStart.Col] + raw[posEnd.Col:]
	prevLine := prevRaw[prefix:]
	prevCol := posStart.Col - prefix
	base := b.Offset(editor.Pos{Line: posStart.Line, Col: prefix})

	wrappers := collectLineWrappers(prevLine)
	var enc []inlineWrapper
	for _, w := range wrappers {
		if w.openEnd <= prevCol && prevCol <= w.closeStart {
			enc = append(enc, w)
		}
	}

	keep := 0
	for keep < len(enc) && wrapperMatchesTarget(enc[keep], style) {
		if enc[keep].kind == wrapCode && (style.Bold || style.Italic || style.Strike || style.Color != "") {
			break
		}
		keep++
	}
	addStyle := removeProvided(style, styleFromWrappers(enc[:keep]))
	open, close := buildWrapMarkersForText(addStyle, text)

	if keep == len(enc) {
		ins := open + text + close
		return start, end, ins, start + len(open) + len(text), true
	}

	// When replacing a wrapper's entire visible content (contiguous opening + closing edges),
	// remove or rewrite the whole wrapper cleanly instead of leaving empty tags or duplicate closers.
	if allowExpandStart && prevCol == enc[len(enc)-1].openEnd {
		contiguousOpen := true
		for i := keep; i < len(enc)-1; i++ {
			if enc[i].openEnd != enc[i+1].openStart {
				contiguousOpen = false
				break
			}
		}
		if contiguousOpen {
			expStart := base + enc[keep].openStart
			expEnd := end
			closeCursor := prevCol
			allClosed := true
			openEndIdx := -1
			for i := len(enc) - 1; i >= keep; i-- {
				if enc[i].closeStart <= closeCursor {
					closeCursor = enc[i].closeEnd
					if ce := base + enc[i].closeEnd + (end - start); ce > expEnd {
						expEnd = ce
					}
				} else {
					allClosed = false
					openEndIdx = i
					break
				}
			}
			if allClosed {
				ins := open + text + close
				return expStart, expEnd, ins, expStart + len(open) + len(text), true
			}
			movedOpen := prevLine[enc[keep].openStart:enc[openEndIdx].openEnd]
			ins := open + text + close + movedOpen
			return expStart, expEnd, ins, expStart + len(open) + len(text), true
		}
	}

	expEnd := end
	closeCursor := prevCol
	var closeBuf, reopenBuf strings.Builder
	for i := len(enc) - 1; i >= keep; i-- {
		closeBuf.WriteString(enc[i].closeMark)
		if enc[i].closeStart <= closeCursor {
			closeCursor = enc[i].closeEnd
			if closeEnd := base + enc[i].closeEnd + (end - start); closeEnd > expEnd {
				expEnd = closeEnd
			}
		}
	}
	for i := keep; i < len(enc); i++ {
		if enc[i].closeStart > closeCursor {
			reopenBuf.WriteString(enc[i].openMark)
		}
	}
	ins := closeBuf.String() + open + text + close + reopenBuf.String()
	return start, expEnd, ins, start + closeBuf.Len() + len(open) + len(text), true
}

// InsertStyledText inserts text at the caret using style, merging into adjacent
// matching wrappers and splitting mismatched wrappers cleanly in one undo step.
func InsertStyledText(st *editor.State, text string, style InlineStyle) bool {
	if st == nil || st.ReadOnly || st.Buffer == nil || text == "" || len(st.Selections()) != 1 {
		return false
	}
	style, ok := style.normalized()
	if !ok {
		return false
	}
	b := st.Buffer
	sel := st.Selection()
	if sel.Start() != sel.End() {
		start, end := sel.Start(), sel.End()
		if es, ee, ins, caret, okR := computeRangeStyleEdit(b, start, end, text, style, true); okR {
			b.Edit(editor.Edit{Start: es, End: ee, Text: ins})
			st.Select(caret, caret)
			return true
		}
		open, close := buildWrapMarkersForText(style, text)
		wrapped := open + text + close
		b.Edit(editor.Edit{Start: start, End: end, Text: wrapped})
		caret := start + len(open) + len(text)
		st.Select(caret, caret)
		return true
	}
	off := sel.Head
	pos := b.Pos(off)
	if isInlineEditBlockedLine(b, pos.Line) {
		return false
	}
	raw := strings.TrimRight(b.Line(pos.Line), "\r")
	prefix := markdownLinePrefixLen(raw)
	if pos.Col < prefix {
		return false
	}
	line := raw[prefix:]
	col := pos.Col - prefix
	base := b.Offset(editor.Pos{Line: pos.Line, Col: prefix})
	wrappers := collectLineWrappers(line)

	// Keep trailing spaces outside CommonMark emphasis closers, and pull
	// preceding spaces back into an immediately adjacent matching wrapper.
	trailWS := ""
	core := text
	if hasEmphasisStyle(style) {
		core = strings.TrimRight(text, " \t")
		trailWS = text[len(core):]
		if core != "" {
			wsStart := col
			for wsStart > 0 && (line[wsStart-1] == ' ' || line[wsStart-1] == '\t') {
				wsStart--
			}
			if wsStart < col {
				wsEnc, wsInnerEnd, wsOuterEnd, wsAtClosing := wrapperBoundaryAt(wrappers, wsStart)
				if wsAtClosing && wsOuterEnd == wsStart && wsInnerEnd < wsStart && styleFromWrappers(wsEnc) == style {
					closeMarks := line[wsInnerEnd:wsStart]
					replacement := line[wsStart:col] + core + closeMarks + trailWS
					b.Edit(editor.Edit{Start: base + wsInnerEnd, End: base + col, Text: replacement})
					caret := base + wsInnerEnd + (col - wsStart) + len(core)
					if trailWS != "" {
						caret = base + wsInnerEnd + len(replacement)
					}
					st.Select(caret, caret)
					return true
				}
			}
		}
	}

	enc, innerEnd, outerEnd, atClosing := wrapperBoundaryAt(wrappers, col)
	encStyle := styleFromWrappers(enc)

	// Pure whitespace inside/at closing edge of an emphasis wrapper steps outside
	// so CommonMark does not lose the closing delimiter; never emit empty wrappers.
	if hasEmphasisStyle(style) && core == "" && trailWS != "" {
		insertAt := col
		if encStyle == style && atClosing {
			insertAt = outerEnd
		}
		b.Edit(editor.Edit{Start: base + insertAt, End: base + insertAt, Text: trailWS})
		caret := base + insertAt + len(trailWS)
		st.Select(caret, caret)
		return true
	}

	// Fast path: caret is already inside or immediately after a matching wrapper.
	if encStyle == style {
		if hasEmphasisStyle(style) && trailWS != "" && atClosing {
			insertion := core
			b.Edit(editor.Edit{Start: base + innerEnd, End: base + innerEnd, Text: insertion})
			outPos := base + outerEnd + len(insertion)
			b.Edit(editor.Edit{Start: outPos, End: outPos, Text: trailWS})
			caret := outPos + len(trailWS)
			st.Select(caret, caret)
			return true
		}
		insertCol := col
		if atClosing {
			insertCol = innerEnd
			if style.IsZero() {
				insertCol = outerEnd
			}
		}
		b.Edit(editor.Edit{Start: base + insertCol, End: base + insertCol, Text: text})
		caret := base + insertCol + len(text)
		st.Select(caret, caret)
		return true
	}

	// Keep outermost wrappers matching target style; never nest non-code markup inside backticks.
	keep := 0
	for keep < len(enc) && wrapperMatchesTarget(enc[keep], style) {
		if enc[keep].kind == wrapCode && (style.Bold || style.Italic || style.Strike || style.Color != "") {
			break
		}
		keep++
	}

	addStyle := removeProvided(style, styleFromWrappers(enc[:keep]))
	insertBody := core
	afterBody := trailWS
	if !hasEmphasisStyle(style) {
		insertBody = text
		afterBody = ""
	}
	open, close := buildWrapMarkersForText(addStyle, insertBody)

	// Every enclosing wrapper is retained: insert additional markers inside it.
	if keep == len(enc) {
		insertCol := col
		if atClosing {
			insertCol = innerEnd
		}
		if afterBody != "" && atClosing {
			insertion := open + insertBody + close
			b.Edit(editor.Edit{Start: base + insertCol, End: base + insertCol, Text: insertion})
			outPos := base + outerEnd + len(insertion)
			b.Edit(editor.Edit{Start: outPos, End: outPos, Text: afterBody})
			caret := outPos + len(afterBody)
			st.Select(caret, caret)
			return true
		}
		insertion := open + insertBody + close + afterBody
		b.Edit(editor.Edit{Start: base + insertCol, End: base + insertCol, Text: insertion})
		caret := base + insertCol + len(open) + len(insertBody)
		if afterBody != "" {
			caret = base + insertCol + len(insertion)
		}
		st.Select(caret, caret)
		return true
	}

	// Caret sits right at the shared opening edge of enc[keep:]: avoid empty heads.
	if !atClosing && len(enc) > keep && enc[len(enc)-1].openEnd == col {
		contiguous := true
		for i := keep; i < len(enc)-1; i++ {
			if enc[i].openEnd != enc[i+1].openStart {
				contiguous = false
				break
			}
		}
		if contiguous {
			insertCol := enc[keep].openStart
			insertion := open + insertBody + close + afterBody
			b.Edit(editor.Edit{Start: base + insertCol, End: base + insertCol, Text: insertion})
			caret := base + insertCol + len(open) + len(insertBody)
			if afterBody != "" {
				caret = base + insertCol + len(insertion)
			}
			st.Select(caret, caret)
			return true
		}
	}

	// Rewrite ***ab*** -> _**a**X**b**_ when dropping bold while keeping italic
	// so neither four-asterisk runs nor delimiter-crossing misparses occur.
	if !atClosing && keep == 0 && len(enc) == 2 &&
		enc[0].kind == wrapBold && enc[0].openMark == "**" &&
		enc[1].kind == wrapItalic && enc[1].openMark == "*" &&
		enc[0].openEnd == enc[1].openStart && enc[1].closeEnd == enc[0].closeStart &&
		!style.Bold && style.Italic && !style.Code {
		innerAdd := style
		innerAdd.Italic = false
		io, ic := buildWrapMarkers(innerAdd)
		left := line[enc[1].openEnd:col]
		right := line[col:enc[1].closeStart]
		var out strings.Builder
		out.WriteString("_")
		if left != "" {
			out.WriteString("**" + left + "**")
		}
		out.WriteString(io + insertBody + ic)
		if right != "" {
			out.WriteString("**" + right + "**")
		}
		out.WriteString("_")
		caret := base + enc[0].openStart + 1
		if left != "" {
			caret += len("**" + left + "**")
		}
		caret += len(io) + len(insertBody)
		if afterBody != "" {
			out.WriteString(afterBody)
			caret = base + enc[0].openStart + out.Len()
		}
		b.Edit(editor.Edit{Start: base + enc[0].openStart, End: base + enc[0].closeEnd, Text: out.String()})
		st.Select(caret, caret)
		return true
	}

	// Partition enc[keep:] into wrappers closing at this edge vs ancestors continuing past it.
	insertCol := col
	var stillOpen []inlineWrapper
	if atClosing {
		insertCol = innerEnd
		for i := keep; i < len(enc); i++ {
			if enc[i].closeEnd <= outerEnd {
				if enc[i].closeEnd > insertCol {
					insertCol = enc[i].closeEnd
				}
			} else {
				stillOpen = append(stillOpen, enc[i])
			}
		}
	} else {
		stillOpen = slices.Clone(enc[keep:])
	}

	// Rewrite underscore emphasis to '*' when splitting creates intraword underscores.
	var rewriteEdits []editor.Edit
	touchWordLeft := insertCol > 0 && isWordASCII(line[insertCol-1])
	touchWordRight := insertCol < len(line) && isWordASCII(line[insertCol])
	insWordLeft := len(insertBody) > 0 && isWordASCII(insertBody[0])
	insWordRight := len(insertBody) > 0 && isWordASCII(insertBody[len(insertBody)-1])
	for i := range stillOpen {
		w := &stillOpen[i]
		if (w.openMark == "_" && w.closeMark == "_") && (touchWordLeft || touchWordRight || insWordLeft || insWordRight) {
			rewriteEdits = append(rewriteEdits,
				editor.Edit{Start: base + w.openStart, End: base + w.openEnd, Text: "*"},
				editor.Edit{Start: base + w.closeStart, End: base + w.closeEnd, Text: "*"},
			)
			w.openMark = "*"
			w.closeMark = "*"
		}
	}

	var closeBuf, reopenBuf strings.Builder
	for i := len(stillOpen) - 1; i >= 0; i-- {
		closeBuf.WriteString(stillOpen[i].closeMark)
	}
	for i := 0; i < len(stillOpen); i++ {
		if stillOpen[i].closeStart > insertCol {
			reopenBuf.WriteString(stillOpen[i].openMark)
		}
	}

	insertion := closeBuf.String() + open + insertBody + close + afterBody + reopenBuf.String()
	edits := append(rewriteEdits, editor.Edit{Start: base + insertCol, End: base + insertCol, Text: insertion})
	slices.SortFunc(edits, func(a, b editor.Edit) int {
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		return a.End - b.End
	})
	b.Edit(edits...)
	// Adjust caret for any underscore-to-star edits (equal length 1->1, but track safely).
	caret := base + insertCol + closeBuf.Len() + len(open) + len(insertBody)
	if afterBody != "" {
		caret += len(afterBody)
	}
	st.Select(caret, caret)
	return true
}

// ApplyStyleToRange styles text directly inserted by an IME in [start, end)
// atomically without ever deleting the range on failure or desyncing ed.marked.
func ApplyStyleToRange(st *editor.State, start, end int, style InlineStyle) (wrapStart, wrapEnd int, ok bool) {
	if st == nil || st.ReadOnly || st.Buffer == nil || start < 0 || end <= start || end > st.Buffer.Len() {
		return 0, 0, false
	}
	style, valid := style.normalized()
	if !valid {
		return 0, 0, false
	}
	b := st.Buffer
	posStart, posEnd := b.Pos(start), b.Pos(end)
	if posStart.Line != posEnd.Line || isInlineEditBlockedLine(b, posStart.Line) {
		return 0, 0, false
	}
	// Preserve existing matching wrapper with zero edits (avoids deleting sole char in **x**).
	if InlineStyleAt(b, start) == style && InlineStyleAt(b, end-1) == style {
		return start, end, true
	}
	text := b.Slice(start, end)
	if hasEmphasisStyle(style) && strings.Trim(text, " \t") == "" {
		return start, end, true
	}
	es, ee, ins, caret, okR := computeRangeStyleEdit(b, start, end, text, style, false)
	if !okR {
		return 0, 0, false
	}
	b.Edit(editor.Edit{Start: es, End: ee, Text: ins})
	st.Select(caret, caret)
	return es, es + len(ins), true
}

// DeleteInlineBoundary protects hidden inline delimiters during Backspace/Delete
// and collapses any wrapper whose visible content becomes empty in one undo step.
func DeleteInlineBoundary(st *editor.State, forward bool) bool {
	if st == nil || st.ReadOnly || st.Buffer == nil || len(st.Selections()) != 1 {
		return false
	}
	sel := st.Selection()
	if sel.Start() != sel.End() {
		return false
	}
	b := st.Buffer
	off := sel.Head
	pos := b.Pos(off)
	if isInlineEditBlockedLine(b, pos.Line) {
		return false
	}
	raw := strings.TrimRight(b.Line(pos.Line), "\r")
	prefix := markdownLinePrefixLen(raw)
	if pos.Col < prefix {
		return false
	}
	line := raw[prefix:]
	col := pos.Col - prefix
	wrappers := collectLineWrappers(line)
	if len(wrappers) == 0 {
		return false
	}
	hidden := hiddenDelimRanges(wrappers)
	base := b.Offset(editor.Pos{Line: pos.Line, Col: prefix})

	var delStart, delEnd int
	touchedHidden := false
	if !forward {
		delEnd = col
		for _, h := range hidden {
			if h[0] < delEnd && delEnd <= h[1] {
				delEnd = h[0]
				touchedHidden = true
				break
			}
		}
		if delEnd <= 0 {
			if !touchedHidden {
				return false
			}
			if prefix > 0 {
				b.Edit(editor.Edit{Start: base - prefix, End: base, Text: ""})
				st.Select(base-prefix, base-prefix)
				return true
			}
			if pos.Line > 0 {
				prevLen := len(strings.TrimRight(b.Line(pos.Line-1), "\r"))
				prevEnd := b.Offset(editor.Pos{Line: pos.Line - 1, Col: prevLen})
				b.Edit(editor.Edit{Start: prevEnd, End: base, Text: ""})
				st.Select(prevEnd, prevEnd)
				return true
			}
			// At document start before hidden opening markers: consume instead of chopping tag bytes.
			return true
		}
		_, sz := utf8.DecodeLastRuneInString(line[:delEnd])
		if sz <= 0 {
			return false
		}
		delStart = delEnd - sz
	} else {
		delStart = col
		for _, h := range hidden {
			if h[0] <= delStart && delStart < h[1] {
				delStart = h[1]
				touchedHidden = true
				break
			}
		}
		if delStart >= len(line) {
			if !touchedHidden {
				return false
			}
			lineEnd := base + len(line)
			if pos.Line+1 < b.LineCount() {
				nextStart := b.Offset(editor.Pos{Line: pos.Line + 1, Col: 0})
				b.Edit(editor.Edit{Start: lineEnd, End: nextStart, Text: ""})
				st.Select(lineEnd, lineEnd)
				return true
			}
			// At document end after hidden closing markers: consume instead of chopping tag bytes.
			return true
		}
		_, sz := utf8.DecodeRuneInString(line[delStart:])
		if sz <= 0 {
			return false
		}
		delEnd = delStart + sz
	}

	// Collapse any wrapper whose entire inner content is deleted.
	removed := make([]bool, len(wrappers))
	expStart, expEnd := delStart, delEnd
	collapsed := false
	for {
		changed := false
		for i, w := range wrappers {
			if removed[i] {
				continue
			}
			if expStart <= w.openEnd && w.closeStart <= expEnd {
				removed[i] = true
				collapsed = true
				changed = true
				if w.openStart < expStart {
					expStart = w.openStart
				}
				if w.closeEnd > expEnd {
					expEnd = w.closeEnd
				}
			}
		}
		if !changed {
			break
		}
	}

	if !touchedHidden && !collapsed {
		return false
	}

	b.Edit(editor.Edit{Start: base + expStart, End: base + expEnd, Text: ""})
	caret := base + expStart
	st.Select(caret, caret)
	return true
}

// InlineEnterSplitAt returns the byte range and replacement markers when a
// collapsed caret is strictly inside inline wrappers (trimming whitespace around
// emphasis closers/openers so both resulting lines remain valid CommonMark).
func InlineEnterSplitAt(st *editor.State) (editStart, editEnd int, closeMarks, midWS, reopenMarks string, ok bool) {
	if st == nil || st.ReadOnly || st.Buffer == nil || len(st.Selections()) != 1 {
		return 0, 0, "", "", "", false
	}
	sel := st.Selection()
	if sel.Start() != sel.End() {
		return 0, 0, "", "", "", false
	}
	b := st.Buffer
	off := sel.Head
	pos := b.Pos(off)
	if isInlineEditBlockedLine(b, pos.Line) {
		return 0, 0, "", "", "", false
	}
	raw := strings.TrimRight(b.Line(pos.Line), "\r")
	prefix := markdownLinePrefixLen(raw)
	if pos.Col < prefix {
		return 0, 0, "", "", "", false
	}
	line := raw[prefix:]
	col := pos.Col - prefix
	wrappers := collectLineWrappers(line)
	if len(wrappers) == 0 {
		return 0, 0, "", "", "", false
	}
	enc, _, outerEnd, atClosing := wrapperBoundaryAt(wrappers, col)
	if len(enc) == 0 {
		return 0, 0, "", "", "", false
	}
	base := b.Offset(editor.Pos{Line: pos.Line, Col: prefix})
	var splitWrappers []inlineWrapper
	splitCol := col
	if atClosing {
		for _, w := range enc {
			if w.closeEnd > outerEnd {
				splitWrappers = append(splitWrappers, w)
			}
		}
		st.Select(base+outerEnd, base+outerEnd)
		if len(splitWrappers) == 0 {
			return 0, 0, "", "", "", false
		}
		splitCol = outerEnd
	} else {
		splitWrappers = enc
	}
	var cm, rm string
	trimCol := splitCol
	leadCol := splitCol
	for {
		// Collapse any contiguous inner wrappers whose opening edge sits right at trimCol
		// so Enter never emits empty wrappers or raw 6-asterisk runs.
		if k := len(splitWrappers) - 1; k >= 0 && trimCol == splitWrappers[k].openEnd {
			for k > 0 && splitWrappers[k-1].openEnd == splitWrappers[k].openStart {
				k--
			}
			if k == 0 {
				st.Select(base+splitWrappers[0].openStart, base+splitWrappers[0].openStart)
				return 0, 0, "", "", "", false
			}
			trimCol = splitWrappers[k].openStart
			splitCol = trimCol
			leadCol = trimCol
			splitWrappers = splitWrappers[:k]
		}
		var closeBuf, reopenBuf strings.Builder
		for i := len(splitWrappers) - 1; i >= 0; i-- {
			closeBuf.WriteString(splitWrappers[i].closeMark)
		}
		for i := 0; i < len(splitWrappers); i++ {
			reopenBuf.WriteString(splitWrappers[i].openMark)
		}
		cm, rm = closeBuf.String(), reopenBuf.String()
		if hasEmphasisMarks(cm) {
			minOpen := splitWrappers[len(splitWrappers)-1].openEnd
			for trimCol > minOpen && (line[trimCol-1] == ' ' || line[trimCol-1] == '\t') {
				trimCol--
			}
			if trimCol == minOpen {
				continue
			}
		}
		break
	}
	if hasEmphasisMarks(rm) {
		maxClose := splitWrappers[len(splitWrappers)-1].closeStart
		for leadCol < maxClose && (line[leadCol] == ' ' || line[leadCol] == '\t') {
			leadCol++
		}
	}
	return base + trimCol, base + leadCol, cm, line[trimCol:splitCol], rm, true
}

// PrepareEnterInInlineWrappers ensures pressing Enter never splits an inline
// HTML or Markdown wrapper open across two lines. Returns true when it already
// inserted the newline and moved the caret (caller should stop further Enter handling).
func PrepareEnterInInlineWrappers(st *editor.State) bool {
	editStart, editEnd, closeMarks, midWS, reopenMarks, ok := InlineEnterSplitAt(st)
	if !ok {
		return false
	}
	replacement := closeMarks + midWS + "\n" + reopenMarks
	st.Buffer.Edit(editor.Edit{Start: editStart, End: editEnd, Text: replacement})
	// Place caret at the start of line 2 (outside reopened wrapper) so new typing is default style.
	caret := editStart + len(closeMarks) + len(midWS) + 1
	st.Select(caret, caret)
	return true
}

// StepOutInlineEnd moves a caret sitting at the inner end of inline wrappers to
// immediately outside their outermost closing tag.
func StepOutInlineEnd(st *editor.State) bool {
	if st == nil || st.Buffer == nil || len(st.Selections()) != 1 {
		return false
	}
	sel := st.Selection()
	if sel.Start() != sel.End() {
		return false
	}
	b := st.Buffer
	pos := b.Pos(sel.Head)
	if isInlineEditBlockedLine(b, pos.Line) {
		return false
	}
	raw := strings.TrimRight(b.Line(pos.Line), "\r")
	prefix := markdownLinePrefixLen(raw)
	if pos.Col < prefix {
		return false
	}
	line := raw[prefix:]
	col := pos.Col - prefix
	wrappers := collectLineWrappers(line)
	if len(wrappers) == 0 {
		return false
	}
	enc, _, outerEnd, atClosing := wrapperBoundaryAt(wrappers, col)
	if len(enc) == 0 || !atClosing {
		return false
	}
	base := b.Offset(editor.Pos{Line: pos.Line, Col: prefix})
	target := base + outerEnd
	if target == sel.Head {
		return false
	}
	st.Select(target, target)
	return true
}

func countRunLeft(b *editor.Buffer, pos int, ch byte) int {
	n := 0
	for pos-n-1 >= 0 && b.Slice(pos-n-1, pos-n)[0] == ch {
		n++
	}
	return n
}

func countRunRight(b *editor.Buffer, pos int, ch byte) int {
	n := 0
	blen := b.Len()
	for pos+n < blen && b.Slice(pos+n, pos+n+1)[0] == ch {
		n++
	}
	return n
}

func countPrefixRun(s string, ch byte) int {
	n := 0
	for n < len(s) && s[n] == ch {
		n++
	}
	return n
}

func countSuffixRun(s string, ch byte) int {
	n := 0
	for n < len(s) && s[len(s)-1-n] == ch {
		n++
	}
	return n
}

func surroundingRunMatches(mark string, leftRun, rightRun int) bool {
	switch mark {
	case "**":
		return leftRun >= 2 && rightRun >= 2
	case "*":
		return leftRun%2 == 1 && rightRun%2 == 1
	case "~~":
		return leftRun == 2 && rightRun == 2
	case "`":
		return leftRun == 1 && rightRun == 1
	default:
		return leftRun == len(mark) && rightRun == len(mark)
	}
}

// ToggleSelectionInlineMark toggles mark ("**", "*", "~~", "`") around a non-empty selection.
func ToggleSelectionInlineMark(st *editor.State, mark string) bool {
	if st == nil || st.ReadOnly || st.Buffer == nil || len(st.Selections()) != 1 || mark == "" {
		return false
	}
	sel := st.Selection()
	start, end := sel.Start(), sel.End()
	if start == end {
		return false
	}
	b := st.Buffer
	ml := len(mark)
	ch := mark[0]
	// Case 1: selection sits directly inside matching delimiters with full run match.
	if start >= ml && end+ml <= b.Len() && b.Slice(start-ml, start) == mark && b.Slice(end, end+ml) == mark &&
		surroundingRunMatches(mark, countRunLeft(b, start, ch), countRunRight(b, end, ch)) {
		b.Edit(
			editor.Edit{Start: start - ml, End: start, Text: ""},
			editor.Edit{Start: end, End: end + ml, Text: ""},
		)
		st.Select(start-ml, end-ml)
		return true
	}
	// Case 2: selection itself includes the matching delimiters with full run match.
	inner := b.Slice(start, end)
	if len(inner) > ml*2 && strings.HasPrefix(inner, mark) && strings.HasSuffix(inner, mark) &&
		surroundingRunMatches(mark, countPrefixRun(inner, ch), countSuffixRun(inner, ch)) {
		unwrapped := inner[ml : len(inner)-ml]
		b.Edit(editor.Edit{Start: start, End: end, Text: unwrapped})
		st.Select(start, start+len(unwrapped))
		return true
	}
	// Case 3: wrap selection and keep selection on the inner text.
	openMark, closeMark := mark, mark
	if mark == "`" {
		openMark, closeMark = codeDelimiterFor(inner)
	}
	b.Edit(editor.Edit{Start: start, End: end, Text: openMark + inner + closeMark})
	st.Select(start+len(openMark), start+len(openMark)+len(inner))
	return true
}
