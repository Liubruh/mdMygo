package livepreview

import (
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/mathfmt"

	"github.com/egoist/mygo/ui"
)

type inlineRichOpts struct {
	FontFamily            string
	FontSize              float32
	TextColor             ui.Color
	CodeColor             ui.Color
	CodeBg                ui.Color
	AccentColor           ui.Color
	BoldBase              bool
	BaseWeight            int
	Align                 ui.Align
	LineHeight            float32
	FixedLineHeight       float32     // 以 DIP 为单位的固定行高（用于与子编辑器对齐）
	MatchEditorInlineCode bool        // 与子编辑器统一行内代码字号与字体（点击引用/表格等卡片原地编辑时不放大跳变）
	BreakLongTokens       bool        // 在表格等窄容器内为长行内代码/URL 注入零宽软断点，防止跨列溢出重叠
	FindMatches           []FindMatch // Ctrl+F 查找高亮区间（相对原始 Markdown 文本 src 的字节偏移）
	DarkTheme             bool        // 用于选择高对比度查找高亮底色
}

// insertSoftBreaks 在较长的无空格代码/标识符中于分隔符后插入零宽空格 U+200B，
// 使 `.filter().prefetch_related(...)`、`db.execute(select(User))` 等在窄列中自动优雅换行。
func insertSoftBreaks(s string) string {
	if len(s) <= 12 {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s) + 16)
	runLen := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		sb.WriteByte(ch)
		if ch == ' ' || ch == '\t' || ch == '\n' {
			runLen = 0
			continue
		}
		runLen++
		if i+1 < len(s) {
			switch ch {
			case '.', '(', ')', ',', '_', '/', ':', '=', '-':
				sb.WriteString("\u200B")
				runLen = 0
			default:
				if runLen >= 16 && ch < 0x80 {
					sb.WriteString("\u200B")
					runLen = 0
				}
			}
		}
	}
	return sb.String()
}

type mdSpanKind uint8

const (
	mdSpanText mdSpanKind = iota
	mdSpanCode
	mdSpanMath
	mdSpanLink
)

type mdInlineSeg struct {
	kind      mdSpanKind
	text      string
	url       string
	bold      bool
	italic    bool
	strike    bool
	underline bool
	isKbd     bool
	isMark    bool
	sup       bool
	sub       bool
	small     bool
	color     ui.Color
	bgColor   ui.Color
	nonExact  bool
	rawStart  int
	rawEnd    int
}

type inlineStyleState struct {
	bold      bool
	italic    bool
	strike    bool
	underline bool
	isKbd     bool
	isMark    bool
	sup       bool
	sub       bool
	small     bool
	color     ui.Color
	bgColor   ui.Color
	linkURL   string
}

type inlineLink struct {
	Label string
	URL   string
}

func extractInlineLinks(src string) []inlineLink {
	segs := parseInlineMarkdownSegs(src)
	var out []inlineLink
	for _, seg := range segs {
		if seg.url == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].URL == seg.url {
			out[n-1].Label += seg.text
			continue
		}
		out = append(out, inlineLink{Label: seg.text, URL: seg.url})
	}
	return out
}

// parseInlineMarkdownSegs 将单行 Markdown 文本解析为富文本片段，支持：
//   - 行内代码 `code`（以及被粗体/斜体包裹的 **`code`**）
//   - 粗体 **bold** / __bold__、斜体 *italic* / _italic_、粗斜体 ***text***
//   - 删除线 ~~strike~~
//   - 行内公式 $expr$
//   - 链接 [label](url)
//   - 行内 HTML 标签（<b>/<strong>/<i>/<em>/<u>/<ins>/<s>/<del>/<code>/<kbd>/<mark>/<sup>/<sub>/<small>/<span style="color:...">/<font>/<a href="...">/<br />/<!-- -->）与 HTML 实体
func parseInlineMarkdownSegs(src string) []mdInlineSeg {
	var out []mdInlineSeg
	parseInlineRecursive(src, 0, inlineStyleState{}, &out)
	return out
}

func parseInlineRecursive(s string, baseOff int, st inlineStyleState, out *[]mdInlineSeg) {
	n := len(s)
	var plain strings.Builder
	plainStart := -1
	plainNonExact := false
	flushPlain := func(endIdx int) {
		if plain.Len() == 0 {
			plainStart = -1
			plainNonExact = false
			return
		}
		rs := baseOff + plainStart
		if plainStart < 0 {
			rs = baseOff + endIdx - plain.Len()
		}
		kind := mdSpanText
		if st.linkURL != "" {
			kind = mdSpanLink
		}
		*out = append(*out, mdInlineSeg{
			kind:      kind,
			text:      plain.String(),
			url:       st.linkURL,
			bold:      st.bold,
			italic:    st.italic,
			strike:    st.strike,
			underline: st.underline,
			isKbd:     st.isKbd,
			isMark:    st.isMark,
			sup:       st.sup,
			sub:       st.sub,
			small:     st.small,
			color:     st.color,
			bgColor:   st.bgColor,
			nonExact:  plainNonExact,
			rawStart:  rs,
			rawEnd:    baseOff + endIdx,
		})
		plain.Reset()
		plainStart = -1
		plainNonExact = false
	}

	for i := 0; i < n; {
		// 转义字符
		if s[i] == '\\' && i+1 < n && strings.ContainsRune("\\`*_{}[]()#+-.!~$|<>", rune(s[i+1])) {
			if plainStart < 0 {
				plainStart = i
			}
			plain.WriteByte(s[i+1])
			plainNonExact = true
			i += 2
			continue
		}

		// 行内 HTML 注释 <!-- ... -->、换行 <br /> 与行内 HTML 标签
		if s[i] == '<' {
			if strings.HasPrefix(s[i:], "<!--") {
				if endRel := strings.Index(s[i+4:], "-->"); endRel >= 0 {
					flushPlain(i)
					i = i + 4 + endRel + 3
					continue
				}
			}
			if brLen := matchHTMLBRTag(s[i:]); brLen > 0 {
				if plainStart < 0 {
					plainStart = i
				}
				plain.WriteByte('\n')
				plainNonExact = true
				i += brLen
				continue
			}
			if tagName, openLen, attrs, selfClosing, ok := parseInlineHTMLOpenTag(s[i:]); ok && !selfClosing {
				if closeStart, closeEnd, found := findMatchingHTMLCloseTag(s, i+openLen, tagName); found {
					flushPlain(i)
					inner := s[i+openLen : closeStart]
					innerBase := baseOff + i + openLen
					if tagName == "code" {
						decoded := html.UnescapeString(inner)
						*out = append(*out, mdInlineSeg{
							kind:      mdSpanCode,
							text:      decoded,
							url:       st.linkURL,
							bold:      st.bold,
							italic:    st.italic,
							strike:    st.strike,
							underline: st.underline,
							color:     st.color,
							bgColor:   st.bgColor,
							nonExact:  decoded != inner,
							rawStart:  innerBase,
							rawEnd:    baseOff + closeStart,
						})
					} else {
						nextSt := applyInlineHTMLTagStyle(st, tagName, attrs)
						parseInlineRecursive(inner, innerBase, nextSt, out)
					}
					i = closeEnd
					continue
				}
			}
		}

		// HTML 实体解码（如 &copy; / &mdash; / &nbsp; / &#x2764;）
		if s[i] == '&' {
			if entLen := matchHTMLEntity(s[i:]); entLen > 0 {
				rawEnt := s[i : i+entLen]
				decoded := html.UnescapeString(rawEnt)
				if decoded != rawEnt {
					if plainStart < 0 {
						plainStart = i
					}
					plain.WriteString(decoded)
					plainNonExact = true
					i += entLen
					continue
				}
			}
		}

		// 行内代码 `...` 或 ``...``
		if s[i] == '`' {
			run := 1
			for i+run < n && s[i+run] == '`' {
				run++
			}
			if run <= 2 {
				closeIdx := -1
				for j := i + run; j < n; {
					if s[j] != '`' {
						j++
						continue
					}
					cRun := 1
					for j+cRun < n && s[j+cRun] == '`' {
						cRun++
					}
					if cRun == run {
						closeIdx = j
						break
					}
					j += cRun
				}
				if closeIdx > i+run {
					flushPlain(i)
					*out = append(*out, mdInlineSeg{
						kind:      mdSpanCode,
						text:      s[i+run : closeIdx],
						url:       st.linkURL,
						bold:      st.bold,
						italic:    st.italic,
						strike:    st.strike,
						underline: st.underline,
						color:     st.color,
						bgColor:   st.bgColor,
						rawStart:  baseOff + i + run,
						rawEnd:    baseOff + closeIdx,
					})
					i = closeIdx + run
					continue
				}
			}
		}

		// 行内数学公式 $...$
		if s[i] == '$' && (i+1 >= n || s[i+1] != '$') && i+1 < n && s[i+1] != ' ' && s[i+1] != '\t' {
			end := -1
			for j := i + 1; j < n; j++ {
				if s[j] == '\\' {
					j++
					continue
				}
				if s[j] == '`' {
					break
				}
				if s[j] == '$' && s[j-1] != ' ' && s[j-1] != '\t' {
					end = j + 1
					break
				}
			}
			if end > i+2 {
				inner := s[i+1 : end-1]
				if formatted := mathfmt.FormatInline(inner); formatted != "" && !isLikelyCurrencyPair(inner) {
					flushPlain(i)
					*out = append(*out, mdInlineSeg{
						kind:      mdSpanMath,
						text:      formatted,
						url:       st.linkURL,
						bold:      st.bold,
						italic:    st.italic,
						strike:    st.strike,
						underline: st.underline,
						color:     st.color,
						bgColor:   st.bgColor,
						nonExact:  true,
						rawStart:  baseOff + i,
						rawEnd:    baseOff + end,
					})
					i = end
					continue
				}
			}
		}

		// 链接 [label](url)（支持 URL 内成对括号，如维基百科词条或本地 文件(v2).md）
		if s[i] == '[' {
			if closeBr := strings.IndexByte(s[i+1:], ']'); closeBr > 0 {
				brPos := i + 1 + closeBr
				if brPos+1 < n && s[brPos+1] == '(' {
					if parClose := findClosingParen(s, brPos+1); parClose >= 0 {
						label := s[i+1 : brPos]
						target := strings.TrimSpace(s[brPos+2 : parClose])
						flushPlain(i)
						linkSt := st
						linkSt.linkURL = target
						parseInlineRecursive(label, baseOff+i+1, linkSt, out)
						i = parClose + 1
						continue
					}
				}
			}
		}

		// 粗斜体 *** / ___
		if (strings.HasPrefix(s[i:], "***") || strings.HasPrefix(s[i:], "___")) && i+3 < n && s[i+3] != ' ' {
			delim := s[i : i+3]
			if end := findClosingDelim(s, i+3, delim); end > i+3 {
				flushPlain(i)
				nextSt := st
				nextSt.bold = true
				nextSt.italic = true
				parseInlineRecursive(s[i+3:end], baseOff+i+3, nextSt, out)
				i = end + 3
				continue
			}
		}

		// 粗体 ** / __
		if (strings.HasPrefix(s[i:], "**") || strings.HasPrefix(s[i:], "__")) && i+2 < n && s[i+2] != ' ' {
			delim := s[i : i+2]
			if end := findClosingDelim(s, i+2, delim); end > i+2 {
				flushPlain(i)
				nextSt := st
				nextSt.bold = true
				parseInlineRecursive(s[i+2:end], baseOff+i+2, nextSt, out)
				i = end + 2
				continue
			}
		}

		// 删除线 ~~
		if strings.HasPrefix(s[i:], "~~") && i+2 < n && s[i+2] != ' ' {
			if end := findClosingDelim(s, i+2, "~~"); end > i+2 {
				flushPlain(i)
				nextSt := st
				nextSt.strike = true
				parseInlineRecursive(s[i+2:end], baseOff+i+2, nextSt, out)
				i = end + 2
				continue
			}
		}

		// 斜体 * / _
		if (s[i] == '*' || s[i] == '_') && i+1 < n && s[i+1] != ' ' && s[i+1] != s[i] {
			// 避免把 snake_case 中间的下划线误识别为斜体
			if s[i] == '_' && i > 0 && isAlphaNumByte(s[i-1]) {
				if plainStart < 0 {
					plainStart = i
				}
				plain.WriteByte(s[i])
				i++
				continue
			}
			delim := s[i : i+1]
			if end := findClosingDelim(s, i+1, delim); end > i+1 {
				if !(s[i] == '_' && end+1 < n && isAlphaNumByte(s[end+1])) {
					flushPlain(i)
					nextSt := st
					nextSt.italic = true
					parseInlineRecursive(s[i+1:end], baseOff+i+1, nextSt, out)
					i = end + 1
					continue
				}
			}
		}

		if plainStart < 0 {
			plainStart = i
		}
		plain.WriteByte(s[i])
		i++
	}
	flushPlain(n)
}

func findClosingDelim(s string, from int, delim string) int {
	inCode := false
	for j := from; j+len(delim) <= len(s); j++ {
		if s[j] == '\\' {
			j++
			continue
		}
		if s[j] == '`' {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		if strings.HasPrefix(s[j:], delim) && j > from && s[j-1] != ' ' {
			return j
		}
	}
	return -1
}

func isAlphaNumByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// buildInlineRichSpans 将 Markdown 单行文本转换为 mygo ui.Span 切片（用于表格单元格、引用块等原生富文本渲染）。
func buildInlineRichSpans(src string, opts inlineRichOpts) ([]ui.Span, string) {
	segs := parseInlineMarkdownSegs(src)
	if len(segs) == 0 {
		w := 0
		if opts.BoldBase {
			w = 700
		}
		return []ui.Span{{Text: " ", Weight: w, Color: opts.TextColor}}, ""
	}
	firstURL := ""
	spans := make([]ui.Span, 0, len(segs))
	// 查找高亮配色（当前命中项使用醒目橙色，其他命中项使用柔和琥珀黄）
	findOtherBg := ui.RGBA(250, 204, 21, 0.38)
	findActiveBg := ui.RGBA(249, 115, 22, 0.56)
	if opts.DarkTheme {
		findOtherBg = ui.RGBA(251, 191, 36, 0.34)
		findActiveBg = ui.RGBA(249, 115, 22, 0.58)
	}

	// 将单个 ui.Span 按 opts.FindMatches 拆分为「普通片段 + 命中高亮片段」，支持表格/引用/Alert 内精准局部高亮
	emitWithFindHighlights := func(baseSpan ui.Span, rawStart, rawEnd int, exactBytes bool) {
		if len(opts.FindMatches) == 0 || rawEnd <= rawStart {
			if opts.BreakLongTokens {
				baseSpan.Text = insertSoftBreaks(baseSpan.Text)
			}
			spans = append(spans, baseSpan)
			return
		}
		var segHits []FindMatch
		for _, m := range opts.FindMatches {
			if m.End <= rawStart || m.Start >= rawEnd {
				continue
			}
			segHits = append(segHits, FindMatch{
				Start:  max(m.Start, rawStart) - rawStart,
				End:    min(m.End, rawEnd) - rawStart,
				Active: m.Active,
			})
		}
		if len(segHits) == 0 {
			if opts.BreakLongTokens {
				baseSpan.Text = insertSoftBreaks(baseSpan.Text)
			}
			spans = append(spans, baseSpan)
			return
		}
		// 若该段文本经过了数学格式化或转义导致字节长度不等，则整段高亮
		if !exactBytes || len(baseSpan.Text) != rawEnd-rawStart {
			bg := findOtherBg
			for _, h := range segHits {
				if h.Active {
					bg = findActiveBg
					break
				}
			}
			baseSpan.Background = bg
			if baseSpan.Radius == 0 {
				baseSpan.Radius = 3
			}
			if opts.BreakLongTokens {
				baseSpan.Text = insertSoftBreaks(baseSpan.Text)
			}
			spans = append(spans, baseSpan)
			return
		}
		txt := baseSpan.Text
		cur := 0
		for _, h := range segHits {
			if h.Start > cur && h.Start <= len(txt) {
				part := baseSpan
				part.Text = txt[cur:h.Start]
				if opts.BreakLongTokens {
					part.Text = insertSoftBreaks(part.Text)
				}
				spans = append(spans, part)
			}
			s := max(cur, h.Start)
			e := min(len(txt), h.End)
			if e > s {
				hit := baseSpan
				hit.Text = txt[s:e]
				if opts.BreakLongTokens {
					hit.Text = insertSoftBreaks(hit.Text)
				}
				if h.Active {
					hit.Background = findActiveBg
				} else {
					hit.Background = findOtherBg
				}
				if hit.Radius == 0 {
					hit.Radius = 3
				}
				spans = append(spans, hit)
				cur = e
			}
		}
		if cur < len(txt) {
			tail := baseSpan
			tail.Text = txt[cur:]
			if opts.BreakLongTokens {
				tail.Text = insertSoftBreaks(tail.Text)
			}
			spans = append(spans, tail)
		}
	}

	markBg := ui.RGBA(250, 204, 21, 0.34)
	kbdBg := ui.RGBA(128, 128, 140, 0.14)
	if opts.DarkTheme {
		markBg = ui.RGBA(250, 204, 21, 0.28)
		kbdBg = ui.RGBA(255, 255, 255, 0.12)
	}

	for _, seg := range segs {
		if firstURL == "" && seg.url != "" {
			firstURL = seg.url
		}
		w := 0
		if opts.BaseWeight > 0 {
			w = opts.BaseWeight
		} else if opts.BoldBase {
			w = 700
		}
		if seg.bold {
			w = 700
		}
		exact := !seg.nonExact
		switch seg.kind {
		case mdSpanCode:
			codeCol := opts.CodeColor
			if codeCol.A == 0 {
				codeCol = opts.AccentColor
			}
			if seg.color.A > 0 {
				codeCol = seg.color
			}
			codeBg := opts.CodeBg
			if codeBg.A == 0 {
				codeBg = codeCol.Alpha(0.11)
			}
			if seg.bgColor.A > 0 {
				codeBg = seg.bgColor
			}
			codeFont := MonoFont
			codeSize := max(float32(11), opts.FontSize*0.875)
			padX := float32(4)
			padY := float32(1)
			if opts.MatchEditorInlineCode {
				if opts.FontFamily != "" {
					codeFont = opts.FontFamily
				}
				codeSize = max(float32(11), opts.FontSize)
				padX = 0
				padY = 0
			}
			emitWithFindHighlights(ui.Span{
				Text:          seg.text,
				Font:          codeFont,
				Size:          codeSize,
				Weight:        w,
				Italic:        seg.italic,
				Underline:     seg.underline || seg.url != "",
				Strikethrough: seg.strike,
				Color:         codeCol,
				Background:    codeBg,
				Radius:        4,
				PaddingX:      padX,
				PaddingY:      padY,
			}, seg.rawStart, seg.rawEnd, exact)
		case mdSpanMath:
			col := opts.TextColor
			if seg.color.A > 0 {
				col = seg.color
			}
			emitWithFindHighlights(ui.Span{
				Text:          seg.text,
				Font:          MathFont,
				Size:          opts.FontSize * 1.03,
				Weight:        w,
				Italic:        true,
				Underline:     seg.underline,
				Strikethrough: seg.strike,
				Color:         col,
			}, seg.rawStart, seg.rawEnd, false)
		case mdSpanLink:
			linkCol := opts.AccentColor
			if seg.color.A > 0 {
				linkCol = seg.color
			}
			sp := ui.Span{
				Text:          seg.text,
				Weight:        w,
				Italic:        seg.italic,
				Strikethrough: seg.strike,
				Underline:     true,
				Color:         linkCol,
			}
			applyInlineSegDecor(&sp, seg, opts.FontSize, markBg, kbdBg)
			emitWithFindHighlights(sp, seg.rawStart, seg.rawEnd, exact)
		default:
			col := opts.TextColor
			if seg.color.A > 0 {
				col = seg.color
			}
			sp := ui.Span{
				Text:          seg.text,
				Weight:        w,
				Italic:        seg.italic,
				Underline:     seg.underline,
				Strikethrough: seg.strike,
				Color:         col,
			}
			applyInlineSegDecor(&sp, seg, opts.FontSize, markBg, kbdBg)
			emitWithFindHighlights(sp, seg.rawStart, seg.rawEnd, exact)
		}
	}
	return spans, firstURL
}

func applyInlineSegDecor(sp *ui.Span, seg mdInlineSeg, baseSize float32, markBg, kbdBg ui.Color) {
	if sp == nil {
		return
	}
	if baseSize <= 0 {
		baseSize = 15
	}
	if seg.small {
		sp.Size = max(float32(10.5), baseSize*0.85)
	}
	if seg.sup {
		sp.Size = max(float32(10), baseSize*0.74)
		sp.BaselineShift = baseSize * 0.32
	} else if seg.sub {
		sp.Size = max(float32(10), baseSize*0.74)
		sp.BaselineShift = -baseSize * 0.18
	}
	if seg.isMark {
		sp.Background = markBg
		sp.Radius = 3
		sp.PaddingX = 2
	}
	if seg.isKbd {
		sp.Font = MonoFont
		sp.Size = max(float32(11), baseSize*0.86)
		sp.Background = kbdBg
		sp.Radius = 4
		sp.PaddingX = 5
		sp.PaddingY = 1
	}
	if seg.bgColor.A > 0 {
		sp.Background = seg.bgColor
		if sp.Radius == 0 {
			sp.Radius = 3
		}
		if sp.PaddingX == 0 {
			sp.PaddingX = 2
		}
	}
}

// renderInlineMarkdownText 在表格单元格或引用块内以原生 GPU RichText 渲染行内 Markdown 语法。
// 返回该文本内包含的首个链接 URL（供外部按需挂载点击跳转）。
func renderInlineMarkdownText(c *ui.Context, text string, opts inlineRichOpts) (ui.Element, string) {
	spans, firstURL := buildInlineRichSpans(text, opts)
	rt := ui.RichText(c, spans...).FontSize(opts.FontSize).TextColor(opts.TextColor).TextAlign(opts.Align).Grow(1).MinWidth(0)
	if opts.FontFamily != "" {
		rt.Font(opts.FontFamily)
	}
	if opts.FixedLineHeight > 0 {
		rt.FixedLineHeight(opts.FixedLineHeight)
	} else if opts.LineHeight > 0 {
		rt.LineHeight(opts.LineHeight)
	}
	return rt, firstURL
}

var (
	reQuoteWikiLink      = regexp.MustCompile(`\[\[([^\]|]+)(?:\|([^\]]+))?\]\]`)
	reQuoteOrphanLinkEnd = regexp.MustCompile(`\]\([^)\s]+\)`)
	reQuoteOrphanHTML    = regexp.MustCompile(`(?i)</?(?:strong|b|em|i|u|ins|s|del|code|kbd|mark|sup|sub|small|span|font|a|br)(?:\s+[^>]*)?/?>`)
	reQuoteMultiDelim    = regexp.MustCompile(`\*{2,3}|~~|__|` + "`{2,}")
)

func replaceQuoteMediaOutsideProtected(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	n := len(s)
	for i := 0; i < n; {
		if s[i] == '\\' && i+1 < n {
			sb.WriteString(s[i : i+2])
			i += 2
			continue
		}
		if s[i] == '<' {
			if tagName, openLen, _, selfClosing, ok := parseInlineHTMLOpenTag(s[i:]); ok && !selfClosing && tagName == "code" {
				if _, closeEnd, found := findMatchingHTMLCloseTag(s, i+openLen, tagName); found {
					sb.WriteString(s[i:closeEnd])
					i = closeEnd
					continue
				}
			}
		}
		if s[i] == '`' {
			run := 1
			for i+run < n && s[i+run] == '`' {
				run++
			}
			if run <= 2 {
				closeIdx := -1
				for j := i + run; j < n; {
					if s[j] != '`' {
						j++
						continue
					}
					cRun := 1
					for j+cRun < n && s[j+cRun] == '`' {
						cRun++
					}
					if cRun == run {
						closeIdx = j
						break
					}
					j += cRun
				}
				if closeIdx > i+run {
					sb.WriteString(s[i : closeIdx+run])
					i = closeIdx + run
					continue
				}
			}
		}
		if s[i] == '$' && (i+1 >= n || s[i+1] != '$') && i+1 < n && s[i+1] != ' ' && s[i+1] != '\t' {
			end := -1
			for j := i + 1; j < n; j++ {
				if s[j] == '\\' {
					j++
					continue
				}
				if s[j] == '`' {
					break
				}
				if s[j] == '$' && s[j-1] != ' ' && s[j-1] != '\t' {
					end = j + 1
					break
				}
			}
			if end > i+2 && mathfmt.FormatInline(s[i+1:end-1]) != "" && !isLikelyCurrencyPair(s[i+1:end-1]) {
				sb.WriteString(s[i:end])
				i = end
				continue
			}
		}
		if s[i] == '!' && i+1 < n && s[i+1] == '[' {
			if closeBr := strings.IndexByte(s[i+2:], ']'); closeBr >= 0 {
				brPos := i + 2 + closeBr
				if brPos+1 < n && s[brPos+1] == '(' {
					if parClose := findClosingParen(s, brPos+1); parClose >= 0 {
						sb.WriteString(s[i+2 : brPos])
						i = parClose + 1
						continue
					}
				}
			}
		}
		if s[i] == '[' && i+1 < n && s[i+1] == '[' {
			if loc := reQuoteWikiLink.FindStringSubmatchIndex(s[i:]); loc != nil && loc[0] == 0 {
				if loc[4] >= 0 && loc[5] >= 0 {
					if alias := strings.TrimSpace(s[i+loc[4] : i+loc[5]]); alias != "" {
						sb.WriteString(alias)
						i += loc[1]
						continue
					}
				}
				if loc[2] >= 0 && loc[3] >= 0 {
					sb.WriteString(strings.TrimSpace(s[i+loc[2] : i+loc[3]]))
					i += loc[1]
					continue
				}
			}
		}
		sb.WriteByte(s[i])
		i++
	}
	return sb.String()
}

func stripOrphanMultiDelims(txt, raw string, nonExact bool) string {
	idxs := reQuoteMultiDelim.FindAllStringIndex(txt, -1)
	if len(idxs) == 0 {
		return txt
	}
	rawEscaped := nonExact && strings.ContainsRune(raw, '\\')
	var sb strings.Builder
	sb.Grow(len(txt))
	last := 0
	for _, loc := range idxs {
		lo, hi := loc[0], loc[1]
		prevSpace := false
		if lo > 0 {
			r, _ := utf8.DecodeLastRuneInString(txt[:lo])
			prevSpace = unicode.IsSpace(r)
		}
		nextSpace := false
		if hi < len(txt) {
			r, _ := utf8.DecodeRuneInString(txt[hi:])
			nextSpace = unicode.IsSpace(r)
		}
		keep := prevSpace && nextSpace
		if !keep && rawEscaped {
			tok := txt[lo:hi]
			var esc strings.Builder
			for _, r := range tok {
				esc.WriteByte('\\')
				esc.WriteRune(r)
			}
			if strings.Contains(raw, esc.String()) || strings.Contains(raw, `\`+tok) {
				keep = true
			}
		}
		sb.WriteString(txt[last:lo])
		if keep {
			sb.WriteString(txt[lo:hi])
		}
		last = hi
	}
	sb.WriteString(txt[last:])
	return sb.String()
}

// StripMarkdownForQuote converts raw Markdown quote text (including partial-selection fragments
// such as "BGE-M3**" saved by older versions) into clean display text while preserving prose symbols.
func StripMarkdownForQuote(raw string) string {
	trimmedRaw := strings.TrimSpace(raw)
	if trimmedRaw == "" {
		return ""
	}
	normalized := strings.ReplaceAll(trimmedRaw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	cleanedLines := make([]string, 0, len(lines))
	for _, ln := range lines {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		for {
			m := reQuote.FindStringIndex(s)
			if m == nil || m[0] != 0 {
				break
			}
			s = strings.TrimLeft(s[m[1]:], " \t")
		}
		switch {
		case reHeading.MatchString(s):
			if m := reHeading.FindStringIndex(s); m != nil {
				s = strings.TrimSpace(s[m[1]:])
			}
		case reTask.MatchString(s):
			if m := reTask.FindStringIndex(s); m != nil {
				s = strings.TrimSpace(s[m[1]:])
			}
		case reBullet.MatchString(s):
			if m := reBullet.FindStringIndex(s); m != nil {
				s = strings.TrimSpace(s[m[1]:])
			}
		case reOrderedList.MatchString(s):
			if m := reOrderedList.FindStringIndex(s); m != nil {
				s = strings.TrimSpace(s[m[1]:])
			}
		}

		s = replaceQuoteMediaOutsideProtected(s)

		segs := parseInlineMarkdownSegs(s)
		var sb strings.Builder
		for _, seg := range segs {
			txt := seg.text
			if seg.kind != mdSpanCode && seg.kind != mdSpanMath {
				rawSeg := ""
				if seg.rawStart >= 0 && seg.rawEnd <= len(s) && seg.rawStart < seg.rawEnd {
					rawSeg = s[seg.rawStart:seg.rawEnd]
				}
				txt = reQuoteOrphanLinkEnd.ReplaceAllString(txt, "")
				txt = reQuoteOrphanHTML.ReplaceAllString(txt, "")
				txt = stripOrphanMultiDelims(txt, rawSeg, seg.nonExact)
				txt = stripStrayBoundaryEmphasis(txt)
			}
			sb.WriteString(txt)
		}
		s = strings.Join(strings.Fields(sb.String()), " ")
		if s != "" {
			cleanedLines = append(cleanedLines, s)
		}
	}
	res := strings.Join(cleanedLines, " ")
	if res == "" {
		return trimmedRaw
	}
	return res
}

func stripStrayBoundaryEmphasis(s string) string {
	if !strings.ContainsAny(s, "*_") {
		return s
	}
	runes := []rune(s)
	out := make([]rune, 0, len(runes))
	for i, r := range runes {
		if r == '*' || r == '_' {
			prevSpace := i == 0 || unicode.IsSpace(runes[i-1])
			nextSpace := i == len(runes)-1 || unicode.IsSpace(runes[i+1])
			if prevSpace != nextSpace {
				adj := rune(0)
				if prevSpace && i+1 < len(runes) {
					adj = runes[i+1]
				} else if nextSpace && i > 0 {
					adj = runes[i-1]
				}
				// Only strip stray single */_ adjacent to non-ASCII prose so *ptr, _private, and int* p stay intact.
				if adj > 0x7F && unicode.IsLetter(adj) {
					continue
				}
			}
		}
		out = append(out, r)
	}
	return string(out)
}
