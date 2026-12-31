package livepreview

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// ==================== CSS / HTML 颜色与属性解析 ====================

var namedHTMLColors = map[string]ui.Color{
	"black":       ui.RGB(0, 0, 0),
	"white":       ui.RGB(255, 255, 255),
	"red":         ui.RGB(220, 38, 38),
	"crimson":     ui.RGB(220, 20, 60),
	"tomato":      ui.RGB(255, 99, 71),
	"coral":       ui.RGB(255, 127, 80),
	"orange":      ui.RGB(234, 88, 12),
	"darkorange":  ui.RGB(255, 140, 0),
	"gold":        ui.RGB(234, 179, 8),
	"yellow":      ui.RGB(202, 138, 4),
	"green":       ui.RGB(22, 163, 74),
	"forestgreen": ui.RGB(34, 139, 34),
	"lime":        ui.RGB(101, 163, 13),
	"teal":        ui.RGB(13, 148, 136),
	"cyan":        ui.RGB(8, 145, 178),
	"dodgerblue":  ui.RGB(30, 144, 255),
	"blue":        ui.RGB(37, 99, 235),
	"navy":        ui.RGB(30, 58, 138),
	"indigo":      ui.RGB(79, 70, 229),
	"slateblue":   ui.RGB(106, 90, 205),
	"purple":      ui.RGB(147, 51, 234),
	"violet":      ui.RGB(139, 92, 246),
	"magenta":     ui.RGB(217, 70, 239),
	"pink":        ui.RGB(236, 72, 153),
	"brown":       ui.RGB(146, 64, 14),
	"maroon":      ui.RGB(128, 0, 0),
	"olive":       ui.RGB(128, 128, 0),
	"gray":        ui.RGB(107, 114, 128),
	"grey":        ui.RGB(107, 114, 128),
	"silver":      ui.RGB(156, 163, 175),
}

var (
	reCSSRGB  = regexp.MustCompile(`(?i)^rgba?\(\s*(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})(?:\s*,\s*([0-9.]+))?\s*\)$`)
	reCSSProp = regexp.MustCompile(`(?i)(?:^|;)\s*([a-zA-Z-]+)\s*:\s*([^;]+)`)
)

// parseHTMLColor 解析 #rgb / #rrggbb / rgb(...) / rgba(...) 与常见 CSS 命名颜色。
func parseHTMLColor(raw string) (ui.Color, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ui.Color{}, false
	}
	if strings.HasPrefix(s, "#") {
		hex := s[1:]
		if len(hex) == 3 {
			r, err1 := strconv.ParseUint(strings.Repeat(hex[0:1], 2), 16, 8)
			g, err2 := strconv.ParseUint(strings.Repeat(hex[1:2], 2), 16, 8)
			b, err3 := strconv.ParseUint(strings.Repeat(hex[2:3], 2), 16, 8)
			if err1 == nil && err2 == nil && err3 == nil {
				return ui.RGB(uint8(r), uint8(g), uint8(b)), true
			}
		} else if len(hex) == 6 {
			r, err1 := strconv.ParseUint(hex[0:2], 16, 8)
			g, err2 := strconv.ParseUint(hex[2:4], 16, 8)
			b, err3 := strconv.ParseUint(hex[4:6], 16, 8)
			if err1 == nil && err2 == nil && err3 == nil {
				return ui.RGB(uint8(r), uint8(g), uint8(b)), true
			}
		}
		return ui.Color{}, false
	}
	if m := reCSSRGB.FindStringSubmatch(s); m != nil {
		r, err1 := strconv.Atoi(m[1])
		g, err2 := strconv.Atoi(m[2])
		b, err3 := strconv.Atoi(m[3])
		if err1 == nil && err2 == nil && err3 == nil {
			r = clampInt(r, 0, 255)
			g = clampInt(g, 0, 255)
			b = clampInt(b, 0, 255)
			if m[4] != "" {
				if a, err4 := strconv.ParseFloat(m[4], 32); err4 == nil {
					if a < 0 {
						a = 0
					} else if a > 1 {
						a = 1
					}
					return ui.RGBA(uint8(r), uint8(g), uint8(b), float32(a)), true
				}
			}
			return ui.RGB(uint8(r), uint8(g), uint8(b)), true
		}
	}
	if col, ok := namedHTMLColors[strings.ToLower(s)]; ok {
		return col, true
	}
	return ui.Color{}, false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func parseHTMLStyleColors(style string) (fg, bg ui.Color, hasFG, hasBG bool) {
	for _, m := range reCSSProp.FindAllStringSubmatch(style, -1) {
		prop := strings.ToLower(strings.TrimSpace(m[1]))
		val := strings.TrimSpace(m[2])
		switch prop {
		case "color":
			if col, ok := parseHTMLColor(val); ok {
				fg = col
				hasFG = true
			}
		case "background-color", "background":
			if col, ok := parseHTMLColor(val); ok {
				bg = col
				hasBG = true
			}
		}
	}
	return fg, bg, hasFG, hasBG
}

func extractHTMLAttr(attrs, key string) string {
	for _, m := range reHTMLImgAttr.FindAllStringSubmatch(attrs, -1) {
		if strings.EqualFold(m[1], key) {
			if m[2] != "" {
				return strings.TrimSpace(m[2])
			}
			if m[3] != "" {
				return strings.TrimSpace(m[3])
			}
			return strings.TrimSpace(m[4])
		}
	}
	return ""
}

func parseHTMLAlignFromAttrs(attrs string) (ui.Align, bool) {
	return parseAlignFromTagAttrs(attrs)
}

// ==================== 行内 HTML 标签与实体识别 ====================

var allowedInlineHTMLTags = map[string]bool{
	"b": true, "strong": true,
	"i": true, "em": true, "cite": true,
	"s": true, "del": true, "strike": true,
	"u": true, "ins": true,
	"code": true, "kbd": true, "mark": true,
	"sup": true, "sub": true, "small": true,
	"a": true, "span": true, "font": true, "abbr": true, "q": true,
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIAlphaNum(b byte) bool {
	return isASCIIAlpha(b) || (b >= '0' && b <= '9')
}

// matchHTMLBRTag 检查 s 是否以 <br> / <br/> / <br /> 开头，返回匹配的字节长度。
func matchHTMLBRTag(s string) int {
	if len(s) < 4 || s[0] != '<' {
		return 0
	}
	if !strings.EqualFold(s[1:3], "br") {
		return 0
	}
	i := 3
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i < len(s) && s[i] == '/' {
		i++
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
	}
	if i < len(s) && s[i] == '>' {
		return i + 1
	}
	return 0
}

// scanHTMLOpenTagEnd 从 s[0] == '<' 扫描到闭合的 '>'（正确跳过双引号与单引号内部字符）。
func scanHTMLOpenTagEnd(s string) int {
	var quote byte
	for i := 1; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '>' {
			return i
		}
		if ch == '<' {
			return -1
		}
	}
	return -1
}

// parseInlineHTMLOpenTag 解析白名单内的行内 HTML 开始标签，避免把 List<string> 或比较运算符误判为 HTML。
func parseInlineHTMLOpenTag(s string) (tagName string, openLen int, attrs string, selfClosing bool, ok bool) {
	if len(s) < 3 || s[0] != '<' || !isASCIIAlpha(s[1]) {
		return "", 0, "", false, false
	}
	j := 1
	for j < len(s) && isASCIIAlphaNum(s[j]) {
		j++
	}
	name := strings.ToLower(s[1:j])
	if !allowedInlineHTMLTags[name] {
		return "", 0, "", false, false
	}
	if j >= len(s) {
		return "", 0, "", false, false
	}
	if s[j] != ' ' && s[j] != '\t' && s[j] != '>' && s[j] != '/' {
		return "", 0, "", false, false
	}
	end := scanHTMLOpenTagEnd(s)
	if end < 0 {
		return "", 0, "", false, false
	}
	rawAttrs := strings.TrimSpace(s[j:end])
	sc := false
	if strings.HasSuffix(rawAttrs, "/") {
		sc = true
		rawAttrs = strings.TrimSpace(strings.TrimSuffix(rawAttrs, "/"))
	}
	return name, end + 1, rawAttrs, sc, true
}

// matchBacktickCodeSpan matches a balanced 1- or 2-backtick inline code span starting at start.
func matchBacktickCodeSpan(s string, start int) (closeEnd int, ok bool) {
	n := len(s)
	if start < 0 || start >= n || s[start] != '`' {
		return 0, false
	}
	run := 1
	for start+run < n && s[start+run] == '`' {
		run++
	}
	if run > 2 {
		return 0, false
	}
	for j := start + run; j < n; {
		if s[j] != '`' {
			j++
			continue
		}
		cRun := 1
		for j+cRun < n && s[j+cRun] == '`' {
			cRun++
		}
		if cRun == run {
			return j + run, true
		}
		j += cRun
	}
	return 0, false
}

// findMatchingHTMLCloseTag 从 contentStart 起查找与 tagName 平衡配对的闭合标签 </tagName>。
func findMatchingHTMLCloseTag(s string, contentStart int, tagName string) (closeStart, closeEnd int, ok bool) {
	depth := 1
	n := len(s)
	skipCode := tagName != "code"
	for i := contentStart; i < n; {
		if skipCode && s[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if skipCode && s[i] == '`' {
			if end, ok := matchBacktickCodeSpan(s, i); ok {
				i = end
				continue
			}
			for i < n && s[i] == '`' {
				i++
			}
			continue
		}
		if s[i] != '<' {
			i++
			continue
		}
		if i+2 < n && s[i+1] == '/' {
			j := i + 2
			for j < n && isASCIIAlphaNum(s[j]) {
				j++
			}
			if j > i+2 && strings.EqualFold(s[i+2:j], tagName) {
				k := j
				for k < n && (s[k] == ' ' || s[k] == '\t') {
					k++
				}
				if k < n && s[k] == '>' {
					depth--
					if depth == 0 {
						return i, k + 1, true
					}
					i = k + 1
					continue
				}
			}
		}
		if openTag, openLen, _, sc, isOpen := parseInlineHTMLOpenTag(s[i:]); isOpen && openTag == tagName && !sc {
			depth++
			i += openLen
			continue
		}
		i++
	}
	return 0, 0, false
}

func applyInlineHTMLTagStyle(st inlineStyleState, tagName, attrs string) inlineStyleState {
	next := st
	switch tagName {
	case "b", "strong":
		next.bold = true
	case "i", "em", "cite":
		next.italic = true
	case "s", "del", "strike":
		next.strike = true
	case "u", "ins":
		next.underline = true
	case "kbd":
		next.isKbd = true
	case "mark":
		next.isMark = true
	case "sup":
		next.sup = true
	case "sub":
		next.sub = true
	case "small":
		next.small = true
	case "a":
		if href := extractHTMLAttr(attrs, "href"); href != "" {
			next.linkURL = href
		}
	case "span", "font", "abbr", "q":
		if styleVal := extractHTMLAttr(attrs, "style"); styleVal != "" {
			fg, bg, hasFG, hasBG := parseHTMLStyleColors(styleVal)
			if hasFG {
				next.color = fg
			}
			if hasBG {
				next.bgColor = bg
			}
		}
		if tagName == "font" {
			if colVal := extractHTMLAttr(attrs, "color"); colVal != "" {
				if col, ok := parseHTMLColor(colVal); ok {
					next.color = col
				}
			}
		}
	}
	return next
}

// matchHTMLEntity 检查 s 是否以合法 HTML 命名/数字实体（如 &copy; / &#169; / &#x2764;）开头。
func matchHTMLEntity(s string) int {
	if len(s) < 4 || s[0] != '&' {
		return 0
	}
	n := min(len(s), 18)
	if s[1] == '#' {
		if n >= 5 && (s[2] == 'x' || s[2] == 'X') {
			j := 3
			for j < n && ((s[j] >= '0' && s[j] <= '9') || (s[j] >= 'a' && s[j] <= 'f') || (s[j] >= 'A' && s[j] <= 'F')) {
				j++
			}
			if j > 3 && j < n && s[j] == ';' {
				return j + 1
			}
			return 0
		}
		j := 2
		for j < n && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > 2 && j < n && s[j] == ';' {
			return j + 1
		}
		return 0
	}
	if !isASCIIAlpha(s[1]) {
		return 0
	}
	j := 2
	for j < n && isASCIIAlphaNum(s[j]) {
		j++
	}
	if j > 2 && j < n && s[j] == ';' {
		return j + 1
	}
	return 0
}

type inlineHTMLSpan struct {
	tag        string
	start      int
	end        int
	openEnd    int
	closeStart int
	href       string
	entityText string
	isBR       bool
	isCode     bool
	isKbd      bool
	isMark     bool
}

// lineHasStyledInlineHTML 判断一行（在 mathSpans 与 codeSpans 之外）是否包含需要块级 RichText 完整呈现的行内 HTML 样式
// （如 <br />、<u>、<sup>、<sub>、<kbd>、<mark>、<span style="color:...">、<font>、<a href="...">、HTML 实体等）。
func lineHasStyledInlineHTML(line string, mathSpans, codeSpans [][2]int) bool {
	n := len(line)
	remaining := maxInlineColorRunes
	var mdLinkBounds [][2]int
	mdLinksComputed := false
	for i := 0; i < n; {
		if line[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if end := spanEndAtRange(i, mathSpans); end > i {
			i = end
			continue
		}
		if end := spanEndAtRange(i, codeSpans); end > i {
			i = end
			continue
		}
		if line[i] == '<' {
			if brLen := matchHTMLBRTag(line[i:]); brLen > 0 {
				return true
			}
			if tagName, openLen, _, sc, ok := parseInlineHTMLOpenTag(line[i:]); ok && !sc {
				if closeStart, closeEnd, found := findMatchingHTMLCloseTag(line, i+openLen, tagName); found {
					if !mdLinksComputed {
						mdLinkBounds = markdownLinkExcludeBounds(line, mathSpans)
						mdLinksComputed = true
					}
					// Route wrappers containing Markdown links to the rich block off-caret; on-caret Step 14 skips hidden link ranges.
					if !overlapsAny(i, closeEnd, mathSpans) && !overlapsAny(i, i+openLen, codeSpans) && !overlapsAny(closeStart, closeEnd, codeSpans) && !overlapsAny(i, closeEnd, mdLinkBounds) {
						if _, ok := inlineTextColor(line[i:i+openLen], line[i+openLen:closeStart], &remaining); ok {
							i += openLen
							continue
						}
					}
					return true
				}
			}
		}
		if line[i] == '&' {
			if entLen := matchHTMLEntity(line[i:]); entLen > 0 {
				raw := line[i : i+entLen]
				if html.UnescapeString(raw) != raw {
					return true
				}
			}
		}
		i++
	}
	return false
}

func spanEndAtRange(pos int, list [][2]int) int {
	for _, sp := range list {
		if pos >= sp[0] && pos < sp[1] {
			return sp[1]
		}
	}
	return -1
}

// findInlineHTMLComments 返回单行内的 <!-- ... --> 字节区间（排除 exclude 区间）。
func findInlineHTMLComments(line string, exclude [][2]int) [][2]int {
	var out [][2]int
	n := len(line)
	for i := 0; i+3 < n; {
		if end := spanEndAtRange(i, exclude); end > i {
			i = end
			continue
		}
		if line[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if strings.HasPrefix(line[i:], "<!--") {
			if endRel := strings.Index(line[i+4:], "-->"); endRel >= 0 {
				end := i + 4 + endRel + 3
				if !overlapsAny(i, end, exclude) {
					out = append(out, [2]int{i, end})
				}
				i = end
				continue
			}
		}
		i++
	}
	return out
}

// findInlineHTMLSpans 提取单行内配对的行内 HTML 标签与实体（用于光标所在行局部隐藏标签与高亮）。
func findInlineHTMLSpans(line string, exclude [][2]int) []inlineHTMLSpan {
	var out []inlineHTMLSpan
	n := len(line)
	for i := 0; i < n; {
		if end := spanEndAtRange(i, exclude); end > i {
			i = end
			continue
		}
		if line[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if line[i] == '<' {
			if brLen := matchHTMLBRTag(line[i:]); brLen > 0 {
				if !overlapsAny(i, i+brLen, exclude) {
					out = append(out, inlineHTMLSpan{
						tag:   "br",
						start: i,
						end:   i + brLen,
						isBR:  true,
					})
				}
				i += brLen
				continue
			}
			if tagName, openLen, attrs, sc, ok := parseInlineHTMLOpenTag(line[i:]); ok && !sc {
				if closeStart, closeEnd, found := findMatchingHTMLCloseTag(line, i+openLen, tagName); found {
					if !overlapsAny(i, i+openLen, exclude) && !overlapsAny(closeStart, closeEnd, exclude) {
						href := ""
						if tagName == "a" {
							href = extractHTMLAttr(attrs, "href")
						}
						out = append(out, inlineHTMLSpan{
							tag:        tagName,
							start:      i,
							end:        closeEnd,
							openEnd:    i + openLen,
							closeStart: closeStart,
							href:       href,
							isCode:     tagName == "code",
							isKbd:      tagName == "kbd",
							isMark:     tagName == "mark",
						})
					}
					if tagName == "code" {
						i = closeEnd
					} else {
						i += openLen
					}
					continue
				}
			}
		}
		if line[i] == '&' {
			if entLen := matchHTMLEntity(line[i:]); entLen > 0 {
				raw := line[i : i+entLen]
				decoded := html.UnescapeString(raw)
				if decoded != raw && !overlapsAny(i, i+entLen, exclude) {
					out = append(out, inlineHTMLSpan{
						tag:        "entity",
						start:      i,
						end:        i + entLen,
						entityText: decoded,
					})
				}
				i += entLen
				continue
			}
		}
		i++
	}
	return out
}

// findHTMLAnchorAtCol 查找行内指定列偏移是否位于 <a href="...">...</a> 中。
func findHTMLAnchorAtCol(line string, col int) (string, bool) {
	for _, sp := range findInlineHTMLSpans(line, nil) {
		if sp.tag == "a" && sp.href != "" && col >= sp.start && col <= sp.end {
			return sp.href, true
		}
	}
	return "", false
}

// ==================== HTML 注释与对齐容器 ====================

// detectHTMLCommentRange 检测从 first 行开始的完整 HTML 注释块（<!-- ... -->）。
// 仅当存在闭合 --> 且注释结束之后当前行无其他非空内容时返回 true，避免把正在输入的未闭合注释或行内注释误吞全篇。
func detectHTMLCommentRange(b *editor.Buffer, first int) (last int, ok bool) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return first, false
	}
	trimmed := strings.TrimSpace(strings.TrimRight(b.Line(first), "\r"))
	if !strings.HasPrefix(trimmed, "<!--") {
		return first, false
	}
	if endRel := strings.Index(trimmed[4:], "-->"); endRel >= 0 {
		rest := strings.TrimSpace(trimmed[4+endRel+3:])
		// 若同行还有后续非空注释/内容且不是纯注释结尾，则留给行内注释处理器
		if rest == "" {
			return first, true
		}
		if strings.HasPrefix(rest, "<!--") && strings.HasSuffix(rest, "-->") {
			return first, true
		}
		return first, false
	}
	for ln := first + 1; ln < b.LineCount(); ln++ {
		raw := strings.TrimRight(b.Line(ln), "\r")
		if idx := strings.Index(raw, "-->"); idx >= 0 {
			if strings.TrimSpace(raw[idx+3:]) == "" {
				return ln, true
			}
			return ln, true
		}
	}
	return first, false
}

type htmlContainerFrame struct {
	tag      string
	align    ui.Align
	hasAlign bool
}

func activeHTMLAlign(stack []htmlContainerFrame) (ui.Align, bool) {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].hasAlign {
			return stack[i].align, true
		}
	}
	return ui.Start, false
}

func popHTMLContainer(stack []htmlContainerFrame, tag string) []htmlContainerFrame {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].tag == tag {
			return append(stack[:i], stack[i+1:]...)
		}
	}
	return stack
}

var (
	reContainerOpenLine  = regexp.MustCompile(`(?i)^\s*<(div|p|center|section|header|footer|figure)(?:\s+([^>]*))?>\s*(?:<!--.*?-->\s*)?$`)
	reContainerCloseLine = regexp.MustCompile(`(?i)^\s*</(div|p|center|section|header|footer|figure)>\s*$`)
	reSingleContainer    = regexp.MustCompile(`(?is)^\s*<(div|p|center|figcaption)(?:\s+([^>]*))?>(.*)</([a-zA-Z]+)>\s*$`)
	reHTMLBRLine         = regexp.MustCompile(`(?i)^\s*<br\s*/?>\s*$`)
	reHTMLHRLine         = regexp.MustCompile(`(?i)^\s*<hr(?:\s+[^>]*)?\s*/?>\s*$`)
	reHTMLHeadingLine    = regexp.MustCompile(`(?is)^(\s*<h([1-6])(?:\s+([^>]*))?>)(.*?)(</h[1-6]>\s*)$`)
)

func detectHTMLContainerOpen(trimmed string) (tag string, align ui.Align, hasAlign bool, ok bool) {
	m := reContainerOpenLine.FindStringSubmatch(trimmed)
	if m == nil {
		return "", ui.Start, false, false
	}
	tag = strings.ToLower(m[1])
	if tag == "center" {
		align = ui.Center
		hasAlign = true
	}
	if al, okAl := parseHTMLAlignFromAttrs(m[2]); okAl {
		align = al
		hasAlign = true
	}
	return tag, align, hasAlign, true
}

func detectHTMLContainerClose(trimmed string) (tag string, ok bool) {
	m := reContainerCloseLine.FindStringSubmatch(trimmed)
	if m == nil {
		return "", false
	}
	return strings.ToLower(m[1]), true
}

func detectSingleLineHTMLContainer(trimmed string) (tag string, align ui.Align, hasAlign bool, inner string, ok bool) {
	m := reSingleContainer.FindStringSubmatch(trimmed)
	if m == nil {
		return "", ui.Start, false, "", false
	}
	tag = strings.ToLower(m[1])
	closeTag := strings.ToLower(m[4])
	if tag != closeTag {
		return "", ui.Start, false, "", false
	}
	inner = strings.TrimSpace(m[3])
	// 若内部是嵌套同名标签或多标签图片（交给 media.go），不作为简单文本容器处理
	if strings.Contains(strings.ToLower(inner), "<img") {
		return "", ui.Start, false, "", false
	}
	if tag == "center" || tag == "figcaption" {
		align = ui.Center
		hasAlign = tag == "center"
	}
	if al, okAl := parseHTMLAlignFromAttrs(m[2]); okAl {
		align = al
		hasAlign = true
	}
	return tag, align, hasAlign, inner, true
}

func isHTMLBRLine(trimmed string) bool {
	return reHTMLBRLine.MatchString(trimmed)
}

func isHTMLHRLine(trimmed string) bool {
	return reHTMLHRLine.MatchString(trimmed)
}

func htmlSpacerBlock(line int, height float32) editor.Block {
	if height <= 0 {
		height = 10
	}
	return editor.Block{
		Line:   line,
		Height: height,
		Label:  i18n.T("HTML 换行间距", "HTML Line Break"),
		Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
			e.Height(height)
		},
	}
}

func detectHTMLHeadingLine(line string) (level int, align ui.Align, hasAlign bool, inner string, openStart, openEnd, closeStart, closeEnd int, ok bool) {
	raw := strings.TrimRight(line, "\r")
	idx := reHTMLHeadingLine.FindStringSubmatchIndex(raw)
	if idx == nil {
		return 0, ui.Start, false, "", 0, 0, 0, 0, false
	}
	lvl, err := strconv.Atoi(raw[idx[4]:idx[5]])
	if err != nil || lvl < 1 || lvl > 6 {
		return 0, ui.Start, false, "", 0, 0, 0, 0, false
	}
	attrs := ""
	if idx[6] >= 0 && idx[7] >= 0 {
		attrs = raw[idx[6]:idx[7]]
	}
	align, hasAlign = parseHTMLAlignFromAttrs(attrs)
	inner = raw[idx[8]:idx[9]]
	return lvl, align, hasAlign, inner, idx[2], idx[3], idx[10], idx[11], true
}

// ==================== 对齐标题与对齐/行内 HTML 富文本块 ====================

func alignedHeadingBlock(
	st *editor.State,
	line int,
	level int,
	titleText string,
	align ui.Align,
	fontFamily string,
	baseSize float32,
	spec themes.Spec,
	onOpenLink func(string),
	findMatches []FindMatch,
	subEditor bool,
) editor.Block {
	fontSize, weight, lineHeight, topGap := headingMetrics(level, baseSize)
	topPad := float32(4)
	if !subEditor && line > 0 && topGap > 0 {
		topPad = topGap
	}
	estH := fontSize*lineHeight + topPad + 6

	return editor.Block{
		Line:        line,
		Height:      estH,
		Interactive: true,
		Label:       fmt.Sprintf("H%d: %s", level, strings.TrimSpace(titleText)),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			headingCol := spec.HeadingColor
			if headingCol.A == 0 {
				headingCol = t.Text
			}
			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := spec.InlineCodeBg
			if codeBg.A == 0 {
				codeBg = codeCol.Alpha(0.11)
			}
			links := extractInlineLinks(titleText)

			e.Padding(topPad, 0, 4, 0).Children(func() {
				col := ui.Column(c.Key(fmt.Sprintf("aligned-h-%d", blk.Line))).FillWidth().Gap(4)
				hovered := col.Hovered()
				var linkHandled bool
				col.Children(func() {
					row := ui.Row(c).FillWidth().AlignItems(ui.Center)
					row.Children(func() {
						renderInlineMarkdownText(c, titleText, inlineRichOpts{
							FontFamily:  fontFamily,
							FontSize:    fontSize,
							TextColor:   headingCol,
							CodeColor:   codeCol,
							CodeBg:      codeBg,
							AccentColor: t.Accent,
							BoldBase:    true,
							BaseWeight:  weight,
							Align:       align,
							LineHeight:  lineHeight,
							FindMatches: findMatches,
							DarkTheme:   t.Dark,
						})
					})
					if hovered && len(links) > 0 && onOpenLink != nil {
						ui.Row(c).Absolute().Right(0).Top(2).Gap(4).Children(func() {
							for idx, lk := range links {
								lk := lk
								btn := ui.Button(c.Key(fmt.Sprintf("ah-lk-%d-%d", blk.Line, idx)), "").
									KeepFocus().Label(lk.URL).Size(20, 20).Padding(0).Radius(4).Center().
									Background(t.Surface).Border(1, t.Border.Alpha(0.8)).TextColor(t.Accent).
									Children(func() {
										ui.Icon(c, icons.ExternalLink).FontSize(11)
									})
								if btn.Clicked() {
									linkHandled = true
									onOpenLink(lk.URL)
								}
							}
						})
					}
				})
				if col.Clicked() && !linkHandled {
					if len(links) == 1 && onOpenLink != nil && len(parseInlineMarkdownSegs(titleText)) == 1 {
						onOpenLink(links[0].URL)
						return
					}
					if st != nil && st.Buffer != nil && blk.Line < st.Buffer.LineCount() {
						lineRaw := strings.TrimRight(st.Buffer.Line(blk.Line), "\r")
						off := st.Buffer.Offset(editor.Pos{Line: blk.Line, Col: len(lineRaw)})
						st.Select(off, off)
						c.AnimationFrame()
					}
				}
			})
		},
	}
}

func alignedTextBlock(
	st *editor.State,
	line int,
	text string,
	align ui.Align,
	muted bool,
	prefixBullet string,
	indentPx float32,
	fontFamily string,
	baseSize float32,
	spec themes.Spec,
	onOpenLink func(string),
	findMatches []FindMatch,
) editor.Block {
	fontSize := baseSize
	if muted {
		fontSize = max(float32(11.5), baseSize*0.86)
	}
	estH := fontSize*1.68 + 6
	if nl := strings.Count(text, "\n"); nl > 0 {
		estH += float32(nl) * fontSize * 1.6
	}

	return editor.Block{
		Line:        line,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("HTML 富文本段落", "Rich HTML Paragraph"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			textCol := t.Text
			if muted {
				textCol = t.TextMuted
			}
			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := codeCol.Alpha(0.11)
			links := extractInlineLinks(text)

			e.Padding(2, 0).Children(func() {
				wrap := ui.Box(c.Key(fmt.Sprintf("aligned-p-%d", blk.Line))).FillWidth()
				hovered := wrap.Hovered()
				var linkHandled bool
				wrap.Children(func() {
					row := ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(6)
					if indentPx > 0 {
						row.Padding(0, 0, 0, indentPx)
					}
					row.Children(func() {
						if prefixBullet != "" {
							ui.Text(c, prefixBullet).Font(fontFamily).FontSize(fontSize).
								TextColor(t.TextMuted).LineHeight(1.68).Shrink(0)
						}
						renderInlineMarkdownText(c, text, inlineRichOpts{
							FontFamily:  fontFamily,
							FontSize:    fontSize,
							TextColor:   textCol,
							CodeColor:   codeCol,
							CodeBg:      codeBg,
							AccentColor: t.Accent,
							Align:       align,
							LineHeight:  1.68,
							FindMatches: findMatches,
							DarkTheme:   t.Dark,
						})
					})

					if hovered && len(links) > 0 && onOpenLink != nil {
						ui.Row(c).Absolute().Right(0).Top(0).Gap(4).Children(func() {
							for idx, lk := range links {
								lk := lk
								label := strings.TrimSpace(lk.Label)
								if len([]rune(label)) > 16 {
									label = string([]rune(label)[:14]) + "…"
								}
								btn := ui.Button(c.Key(fmt.Sprintf("ap-lk-%d-%d", blk.Line, idx)), label).
									KeepFocus().Label(lk.URL).FontSize(10.5).Padding(2, 7).Radius(4).
									Background(t.Surface).Border(1, t.Border.Alpha(0.85)).TextColor(t.Accent)
								if btn.Clicked() {
									linkHandled = true
									onOpenLink(lk.URL)
								}
							}
						})
					}
				})
				if wrap.Clicked() && !linkHandled {
					if len(links) == 1 && onOpenLink != nil && len(parseInlineMarkdownSegs(text)) == 1 {
						onOpenLink(links[0].URL)
						return
					}
					if st != nil && st.Buffer != nil && blk.Line < st.Buffer.LineCount() {
						lineRaw := strings.TrimRight(st.Buffer.Line(blk.Line), "\r")
						off := st.Buffer.Offset(editor.Pos{Line: blk.Line, Col: len(lineRaw)})
						st.Select(off, off)
						c.AnimationFrame()
					}
				}
			})
		},
	}
}

func focusMainEditorLine(c *ui.Context, st *editor.State, uiState *InteractiveState, targetLine int, atEnd bool) {
	if st == nil || st.Buffer == nil || st.Buffer.LineCount() == 0 {
		return
	}
	if targetLine < 0 {
		targetLine = 0
	}
	if maxLn := st.Buffer.LineCount() - 1; targetLine > maxLn {
		targetLine = maxLn
	}
	col := 0
	if atEnd {
		col = len(strings.TrimRight(st.Buffer.Line(targetLine), "\r"))
	}
	off := st.Buffer.Offset(editor.Pos{Line: targetLine, Col: col})
	st.Select(off, off)
	if uiState != nil {
		uiState.NeedMainEditorFocus = true
		uiState.Rev++
	}
	if c != nil {
		c.AnimationFrame()
	}
}

// bindSelectableClickToEdit 在保留原生文本拖拽选中与 Ctrl+C 复制的前提下（避免使用 .Clicked() 屏蔽 Selectable），
// 通过 ObserveInput 区分「拖拽划词」与「轻点进入编辑」。
func bindSelectableClickToEdit(
	el ui.Element,
	press *htmlBlockPressState,
	blockLine, defaultTargetLine int,
	onClick func(targetLine int, url string),
) {
	el.Selectable()
	if press == nil {
		return
	}
	el.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button == 0 && ev.Mods == 0 && ev.Clicks == 1 {
				*press = htmlBlockPressState{
					active:     true,
					blockLine:  blockLine,
					targetLine: defaultTargetLine,
					x:          ev.X,
					y:          ev.Y,
				}
			} else {
				press.active = false
			}
		case ui.InputPointerUp:
			if !press.active || press.blockLine != blockLine {
				return
			}
			p := *press
			press.active = false
			if ev.Canceled || ev.Button != 0 || ev.Mods != 0 {
				return
			}
			dx, dy := ev.X-p.x, ev.Y-p.y
			if dx*dx+dy*dy <= 16 && onClick != nil {
				onClick(p.targetLine, p.url)
			}
		}
	})
}

// ==================== <details> / <summary> 折叠块 ====================

type htmlDetailsBodyLine struct {
	LineIdx int
	Text    string
}

type htmlDetailsSpec struct {
	DefaultOpen bool
	Summary     string
	SummaryLine int
	BodyLines   []htmlDetailsBodyLine
}

var (
	reDetailsOpenLine = regexp.MustCompile(`(?i)^\s*<details(?:\s+([^>]*))?>`)
	reDetailsCloseTag = regexp.MustCompile(`(?i)</details>`)
	reSummaryPair     = regexp.MustCompile(`(?is)<summary(?:\s+[^>]*)?>(.*?)</summary>`)
)

// detectHTMLDetailsRange 检测闭合的 <details>...</details> 折叠块（未闭合时不折叠，防止输入中途吞掉下文）。
func detectHTMLDetailsRange(b *editor.Buffer, first int) (spec htmlDetailsSpec, last int, ok bool) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return htmlDetailsSpec{}, first, false
	}
	firstLine := strings.TrimRight(b.Line(first), "\r")
	m := reDetailsOpenLine.FindStringSubmatch(firstLine)
	if m == nil {
		return htmlDetailsSpec{}, first, false
	}
	attrs := strings.ToLower(m[1])
	defaultOpen := strings.Contains(attrs, "open")

	depth := 0
	endLine := -1
	maxScan := min(b.LineCount()-1, first+200)
	for ln := first; ln <= maxScan; ln++ {
		raw := strings.TrimRight(b.Line(ln), "\r")
		low := strings.ToLower(raw)
		if strings.Contains(low, "<details") {
			depth += strings.Count(low, "<details")
		}
		if closes := len(reDetailsCloseTag.FindAllStringIndex(low, -1)); closes > 0 {
			depth -= closes
			if depth <= 0 {
				endLine = ln
				break
			}
		}
	}
	if endLine < first {
		return htmlDetailsSpec{}, first, false
	}

	lines := make([]string, 0, endLine-first+1)
	lineStarts := make([]int, 0, endLine-first+1)
	offset := 0
	for ln := first; ln <= endLine; ln++ {
		raw := strings.TrimRight(b.Line(ln), "\r")
		lineStarts = append(lineStarts, offset)
		lines = append(lines, raw)
		offset += len(raw) + 1
	}
	joined := strings.Join(lines, "\n")

	// 剥离最外层 <details ...> 与 </details>
	openEnd := strings.IndexByte(joined, '>')
	closeStart := strings.LastIndex(strings.ToLower(joined), "</details>")
	if openEnd < 0 || closeStart <= openEnd {
		return htmlDetailsSpec{}, first, false
	}
	innerStart := openEnd + 1
	innerEnd := closeStart
	inner := joined[innerStart:innerEnd]

	summary := ""
	summaryLine := first
	sumAbsStart, sumAbsEnd := -1, -1
	if sm := reSummaryPair.FindStringSubmatchIndex(inner); sm != nil {
		summary = strings.TrimSpace(inner[sm[2]:sm[3]])
		sumAbsStart = innerStart + sm[0]
		sumAbsEnd = innerStart + sm[1]
		target := innerStart + sm[2]
		for i, ls := range lineStarts {
			le := ls + len(lines[i])
			if target >= ls && target <= le {
				summaryLine = first + i
				break
			}
		}
	}
	if summary == "" {
		summary = i18n.T("详情", "Details")
	}

	var bodyLines []htmlDetailsBodyLine
	for i, raw := range lines {
		ln := first + i
		ls := lineStarts[i]
		le := ls + len(raw)
		a := max(ls, innerStart)
		z := min(le, innerEnd)
		if z < a || (z == a && (ls < innerStart || le > innerEnd)) {
			continue
		}
		var seg string
		if sumAbsStart >= 0 && a < sumAbsEnd && z > sumAbsStart {
			if sumAbsStart > a {
				seg += joined[a:min(z, sumAbsStart)]
			}
			if sumAbsEnd < z {
				seg += joined[max(a, sumAbsEnd):z]
			}
		} else {
			seg = joined[a:z]
		}
		if strings.TrimSpace(seg) == "" && len(bodyLines) == 0 {
			continue
		}
		bodyLines = append(bodyLines, htmlDetailsBodyLine{LineIdx: ln, Text: seg})
	}
	for len(bodyLines) > 0 && strings.TrimSpace(bodyLines[len(bodyLines)-1].Text) == "" {
		bodyLines = bodyLines[:len(bodyLines)-1]
	}

	return htmlDetailsSpec{
		DefaultOpen: defaultOpen,
		Summary:     summary,
		SummaryLine: summaryLine,
		BodyLines:   bodyLines,
	}, endLine, true
}

func detailsBodyRawText(spec htmlDetailsSpec) string {
	if len(spec.BodyLines) == 0 {
		return ""
	}
	parts := make([]string, 0, len(spec.BodyLines))
	for _, bl := range spec.BodyLines {
		parts = append(parts, bl.Text)
	}
	return strings.Join(parts, "\n")
}

func detailsCopyText(spec htmlDetailsSpec) string {
	if len(spec.BodyLines) == 0 {
		return spec.Summary
	}
	return strings.TrimSpace(detailsBodyRawText(spec))
}

func htmlDetailsBlock(
	st *editor.State,
	first, last int,
	spec htmlDetailsSpec,
	fontFamily string,
	baseSize float32,
	themeSpec themes.Spec,
	uiState *InteractiveState,
	onModify func(),
	onCopy func(string),
	onOpenLink func(string),
	findMatches []FindMatch,
) editor.Block {
	isOpen := spec.DefaultOpen
	if uiState != nil && uiState.DetailsOpen != nil {
		if v, exists := uiState.DetailsOpen[first]; exists {
			isOpen = v
		}
	}
	editingAtFirst := uiState != nil && uiState.DetailsLine == first
	if editingAtFirst {
		isOpen = true
	}
	estH := float32(42)
	if isOpen {
		estH += float32(max(1, len(spec.BodyLines)))*baseSize*1.6 + 22
	}
	var localPress htmlBlockPressState

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("折叠详情: ", "Details: ") + spec.Summary,
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			liveSpec := spec
			if st != nil && st.Buffer != nil {
				if curSpec, _, okCur := detectHTMLDetailsRange(st.Buffer, blk.Line); okCur {
					liveSpec = curSpec
				}
			}
			liveBodyText := detailsBodyRawText(liveSpec)

			openNow := liveSpec.DefaultOpen
			if uiState != nil && uiState.DetailsOpen != nil {
				if v, exists := uiState.DetailsOpen[blk.Line]; exists {
					openNow = v
				}
			}
			editingNow := uiState != nil && uiState.DetailsLine == blk.Line && uiState.DetailsBodyEditor != nil
			if editingNow {
				openNow = true
			}

			syncDetailsToBuffer := func(newSummary, newBody string) {
				if st == nil || st.Buffer == nil {
					return
				}
				buf := st.Buffer
				_, curLast, okCur := detectHTMLDetailsRange(buf, blk.Line)
				if !okCur {
					return
				}
				startOff := buf.Offset(editor.Pos{Line: blk.Line, Col: 0})
				endOff := buf.Offset(editor.Pos{Line: curLast, Col: len(strings.TrimRight(buf.Line(curLast), "\r"))})
				rawBlock := buf.Slice(startOff, endOff)
				openEnd := strings.IndexByte(rawBlock, '>')
				closeStart := strings.LastIndex(strings.ToLower(rawBlock), "</details>")
				if openEnd < 0 || closeStart <= openEnd {
					return
				}
				sumTrim := strings.TrimSpace(newSummary)
				if sumTrim == "" {
					sumTrim = i18n.T("详情", "Details")
				}
				normBody := strings.ReplaceAll(newBody, "\r\n", "\n")
				normBody = strings.Trim(normBody, "\r\n")
				afterSummarySep := "\n"
				beforeCloseSep := "\n"
				if sm := reSummaryPair.FindStringSubmatchIndex(rawBlock[openEnd+1 : closeStart]); sm != nil {
					between := rawBlock[openEnd+1+sm[1] : closeStart]
					if strings.HasPrefix(strings.ReplaceAll(between, "\r\n", "\n"), "\n\n") {
						afterSummarySep = "\n\n"
					}
					if strings.HasSuffix(strings.ReplaceAll(between, "\r\n", "\n"), "\n\n") {
						beforeCloseSep = "\n\n"
					}
				}
				var inner string
				if strings.TrimSpace(normBody) == "" {
					inner = "\n<summary>" + sumTrim + "</summary>\n"
				} else {
					inner = "\n<summary>" + sumTrim + "</summary>" + afterSummarySep + normBody + beforeCloseSep
				}
				buf.Edit(editor.Edit{
					Start: startOff + openEnd + 1,
					End:   startOff + closeStart,
					Text:  inner,
				})
				if onModify != nil {
					onModify()
				}
			}

			press := &localPress
			if uiState != nil {
				press = &uiState.htmlPress
			}
			codeCol := themeSpec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := codeCol.Alpha(0.11)

			e.Padding(6, 0).Children(func() {
				card := ui.Column(c.Key(fmt.Sprintf("details-%d", blk.Line))).FillWidth().
					Background(t.Surface).Border(1, t.Border).Radius(8).Clip().
					Transition(uianim.ColorFade())
				if editingNow {
					card.Border(1, t.Accent.Alpha(0.48))
					if card.PressedOutside() {
						uiState.CloseDetailsEditor()
						editingNow = false
					}
				}
				cardHovered := card.Hovered()
				card.Children(func() {
					hdr := ui.Row(c.Key(fmt.Sprintf("details-hdr-%d", blk.Line))).FillWidth().
						KeepFocus().Padding(9, 13).Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer)
					if hdr.Hovered() && !editingNow {
						hdr.Background(t.Text.Alpha(0.035))
					}
					var actionClicked bool
					hdr.Children(func() {
						arrow := "▸"
						if openNow {
							arrow = "▾"
						}
						ui.Text(c, arrow).FontSize(12).Bold().TextColor(t.TextMuted).Shrink(0)
						if editingNow {
							sumIn := ui.TextInput(c.Key(fmt.Sprintf("details-sum-in-%d", blk.Line)), &uiState.DetailsSummaryDraft).
								Font(fontFamily).FontSize(baseSize).Bold().TextColor(t.Text).
								Background(ui.Transparent).Border(0, ui.Transparent).Padding(0, 2).Grow(1)
							if sumIn.Submitted() {
								uiState.DetailsNeedFocus = true
								c.AnimationFrame()
							}
							if uiState.DetailsSummaryDraft != uiState.DetailsSummarySynced {
								uiState.DetailsSummarySynced = uiState.DetailsSummaryDraft
								syncDetailsToBuffer(uiState.DetailsSummaryDraft, uiState.DetailsBodyEditor.Buffer.String())
							}
						} else {
							renderInlineMarkdownText(c, liveSpec.Summary, inlineRichOpts{
								FontFamily:  fontFamily,
								FontSize:    baseSize,
								TextColor:   t.Text,
								CodeColor:   codeCol,
								CodeBg:      codeBg,
								AccentColor: t.Accent,
								BoldBase:    true,
								Align:       ui.Start,
								LineHeight:  1.45,
								FindMatches: findMatches,
								DarkTheme:   t.Dark,
							})
						}
						if onCopy != nil {
							copied := uiState != nil && uiState.DetailsCopiedLine == blk.Line && time.Now().Before(uiState.DetailsCopiedUntil)
							copyLabel := i18n.T("复制", "Copy")
							copyColor := t.TextMuted.Alpha(0.75)
							if cardHovered || editingNow {
								copyColor = t.Text
							}
							if copied {
								copyLabel = i18n.T("已复制", "Copied")
								copyColor = t.Success
							}
							if ui.Button(c.Key(fmt.Sprintf("details-copy-%d", blk.Line)), copyLabel).
								KeepFocus().FontSize(10.5).Padding(2, 7).Radius(4).Shrink(0).
								Border(0, ui.Transparent).Background(t.Background.Alpha(0.8)).
								TextColor(copyColor).Clicked() {
								actionClicked = true
								copyPayload := detailsCopyText(liveSpec)
								if editingNow && uiState.DetailsBodyEditor != nil && uiState.DetailsBodyEditor.Buffer != nil {
									copyPayload = strings.TrimSpace(uiState.DetailsBodyEditor.Buffer.String())
								}
								onCopy(copyPayload)
								if uiState != nil {
									uiState.DetailsCopiedLine = blk.Line
									uiState.DetailsCopiedUntil = time.Now().Add(1800 * time.Millisecond)
									c.AnimationFrame()
								}
							}
						}
						if editingNow {
							if ui.Button(c.Key(fmt.Sprintf("details-done-%d", blk.Line)), i18n.T("完成", "Done")).
								KeepFocus().FontSize(10.5).Padding(2, 8).Radius(4).Shrink(0).
								Border(0, ui.Transparent).Background(t.Accent.Alpha(0.16)).
								TextColor(t.Accent).Clicked() {
								actionClicked = true
								uiState.CloseDetailsEditor()
								uiState.NeedMainEditorFocus = true
								c.AnimationFrame()
							}
						} else {
							editColor := t.TextMuted.Alpha(0.75)
							if cardHovered {
								editColor = t.Accent
							}
							if ui.Button(c.Key(fmt.Sprintf("details-edit-%d", blk.Line)), i18n.T("编辑", "Edit")).
								KeepFocus().FontSize(10.5).Padding(2, 7).Radius(4).Shrink(0).
								Border(0, ui.Transparent).Background(t.Background.Alpha(0.8)).
								TextColor(editColor).Clicked() {
								actionClicked = true
								if uiState != nil {
									CollapseMainEditorSelection(st, uiState)
									uiState.OpenDetailsEditor(blk.Line, liveSpec.Summary, liveBodyText, 0)
									c.AnimationFrame()
								}
							}
						}
					})
					if hdr.Clicked() && !actionClicked && !editingNow {
						if uiState != nil {
							if uiState.DetailsOpen == nil {
								uiState.DetailsOpen = make(map[int]bool)
							}
							uiState.DetailsOpen[blk.Line] = !openNow
							uiState.Rev++
							c.AnimationFrame()
						}
					}

					detLHPx, detLHMul := RoundedLineMetrics(baseSize, 1.6)
					if editingNow && uiState != nil && uiState.DetailsBodyEditor != nil {
						ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.65))
						ed := uiState.DetailsBodyEditor
						ed.Font = ui.Font{Family: fontFamily, Size: baseSize}
						ed.LineHeight = detLHMul
						ed.Theme = buildSubEditorTheme(themeSpec, t, t.Text, t.Accent, codeCol, t.Accent)
						ed.SoftWrap = true
						ed.FitContent = true
						ed.NoScrollbars = true
						ed.NoActiveLine = true
						ed.NoFolding = true
						ed.NoIndentGuides = true
						ed.LineNumbers = editor.LineNumbersOff

						curSubVer := ed.Buffer.Version()
						curSel := ed.Selection()
						if curSubVer != uiState.DetailsBodyDecVer || curSel.Anchor != uiState.DetailsBodyDecAnchor || curSel.Head != uiState.DetailsBodyDecCaret {
							subDec := Compute(ed, Options{
								FontFamily:        fontFamily,
								BaseFontSize:      baseSize,
								ThemeSpec:         themeSpec,
								CompactBlankLines: false,
								SubEditor:         true,
								OnCopyText:        onCopy,
								OnOpenLink:        onOpenLink,
							})
							ed.SetReplacements(subDec.Replacements)
							ed.SetBlocks(subDec.Blocks)
							ed.SetLineStyles(subDec.LineStyles)
							ed.TextBackgrounds = nil
							uiState.DetailsCodeBgs = subDec.TextBackgrounds
							uiState.DetailsBodyDecVer = curSubVer
							uiState.DetailsBodyDecAnchor = curSel.Anchor
							uiState.DetailsBodyDecCaret = curSel.Head
						}

						ed.OnInput = func(ev ui.InputEvent) bool {
							if ev.Kind == ui.InputPointerDown {
								CollapseMainEditorSelection(st, uiState)
								uiState.DetailsNeedFocus = true
								return false
							}
							if HandleSubEditorInlineKeys(ed, ev, true, onModify) {
								c.AnimationFrame()
								return true
							}
							if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
								uiState.CloseDetailsEditor()
								uiState.NeedMainEditorFocus = true
								c.AnimationFrame()
								return true
							}
							return false
						}

						ui.Box(c).FillWidth().Padding(10, 10, 10, 6).Children(func() {
							pillWrap := ui.Box(c).FillWidth()
							AttachSubEditorCodePills(pillWrap, ed, uiState.DetailsCodeBgs)
							pillWrap.Children(func() {
								edEl := editor.View(c.Key(fmt.Sprintf("details-ed-%d", blk.Line)), ed).
									FillWidth().FocusRingColor(ui.Transparent)
								guardSubEditorFitContent(edEl, ed, &uiState.detailsFit, blk.Line, 0)
								if uiState.DetailsNeedFocus {
									edEl.Focus()
									uiState.DetailsNeedFocus = false
								}
							})
						})
						if curVer := ed.Buffer.Version(); curVer != uiState.DetailsBodySyncVer {
							uiState.DetailsBodySyncVer = curVer
							syncDetailsToBuffer(uiState.DetailsSummaryDraft, ed.Buffer.String())
						}
					} else if openNow && len(liveSpec.BodyLines) > 0 {
						ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.65))
						bodyCol := ui.Column(c.Key(fmt.Sprintf("details-body-%d", blk.Line))).FillWidth().Padding(10, 14).Gap(0)
						bindSelectableClickToEdit(bodyCol, press, blk.Line, 0, func(targetBodyIdx int, url string) {
							if url != "" && onOpenLink != nil {
								onOpenLink(url)
								return
							}
							if uiState != nil {
								CollapseMainEditorSelection(st, uiState)
								uiState.OpenDetailsEditor(blk.Line, liveSpec.Summary, liveBodyText, targetBodyIdx)
								c.AnimationFrame()
							}
						})
						if uiState != nil {
							recordSubEditorReadHeight(bodyCol, &uiState.detailsFit, blk.Line, 20)
						}
						bodyCol.Children(func() {
							for idx := 0; idx < len(liveSpec.BodyLines); idx++ {
								rowBodyIdx := idx
								bl := liveSpec.BodyLines[idx]
								tr := strings.TrimSpace(bl.Text)
								if tr == "" {
									ui.Box(c.Key(fmt.Sprintf("det-line-%d-%d", blk.Line, idx))).FillWidth().Height(detLHPx)
									continue
								}
								if strings.HasPrefix(tr, "```") || strings.HasPrefix(tr, "~~~") {
									codeStartIdx := min(rowBodyIdx+1, len(liveSpec.BodyLines)-1)
									var codeLines []string
									for j := idx + 1; j < len(liveSpec.BodyLines); j++ {
										if strings.HasPrefix(strings.TrimSpace(liveSpec.BodyLines[j].Text), "```") ||
											strings.HasPrefix(strings.TrimSpace(liveSpec.BodyLines[j].Text), "~~~") {
											idx = j
											break
										}
										codeLines = append(codeLines, liveSpec.BodyLines[j].Text)
										if j == len(liveSpec.BodyLines)-1 {
											idx = j
										}
									}
									codeBox := ui.Box(c.Key(fmt.Sprintf("det-code-%d-%d", blk.Line, idx))).FillWidth().Padding(8, 10).Radius(6).
										Background(t.Background.Alpha(0.7)).Border(1, t.Border.Alpha(0.6))
									codeBox.ObserveInput(func(ev ui.InputEvent) {
										if ev.Kind == ui.InputPointerDown && ev.Button == 0 && ev.Mods == 0 && press.active && press.blockLine == blk.Line {
											press.targetLine = codeStartIdx
											press.url = ""
										}
									})
									codeBox.Children(func() {
										ui.Text(c, strings.Join(codeLines, "\n")).Font(MonoFont).
											FontSize(max(float32(11.5), baseSize*0.88)).TextColor(t.Text).LineHeight(1.5)
									})
									continue
								}

								text := tr
								bullet := ""
								isHeading := false
								if hm := reHeading.FindStringSubmatch(tr); hm != nil {
									isHeading = true
									text = strings.TrimSpace(tr[len(hm[0]):])
								} else if bm := reBullet.FindStringSubmatch(bl.Text); bm != nil {
									bullet = "•"
									text = strings.TrimSpace(bl.Text[len(bm[0]):])
								}
								row := ui.Row(c.Key(fmt.Sprintf("det-line-%d-%d", blk.Line, idx))).FillWidth().Gap(6).AlignItems(ui.Start)
								var singleURL string
								row.ObserveInput(func(ev ui.InputEvent) {
									if ev.Kind == ui.InputPointerDown && ev.Button == 0 && ev.Mods == 0 && press.active && press.blockLine == blk.Line {
										press.targetLine = rowBodyIdx
										press.url = singleURL
									}
								})
								row.Children(func() {
									if bullet != "" {
										ui.Text(c, bullet).Font(fontFamily).FontSize(baseSize).TextColor(t.TextMuted).FixedLineHeight(detLHPx).Shrink(0).Unselectable()
									}
									_, linkURL := renderInlineMarkdownText(c, text, inlineRichOpts{
										FontFamily:            fontFamily,
										FontSize:              baseSize,
										TextColor:             t.Text,
										CodeColor:             codeCol,
										CodeBg:                codeBg,
										AccentColor:           t.Accent,
										BoldBase:              isHeading,
										Align:                 ui.Start,
										LineHeight:            1.6,
										FixedLineHeight:       detLHPx,
										MatchEditorInlineCode: true,
										DarkTheme:             t.Dark,
									})
									if linkURL != "" && len(parseInlineMarkdownSegs(text)) == 1 {
										singleURL = linkURL
									}
								})
							}
						})
					}
				})
			})
		},
	}
}

// ==================== HTML <table>...</table> 原生表格块 ====================

type htmlTableCell struct {
	Text     string
	Align    ui.Align
	IsHeader bool
}

type htmlTableSpec struct {
	Rows [][]htmlTableCell
}

var (
	reHTMLTableOpen  = regexp.MustCompile(`(?i)^\s*<table(?:\s+[^>]*)?>`)
	reHTMLTableClose = regexp.MustCompile(`(?i)</table>`)
	reHTMLTR         = regexp.MustCompile(`(?is)<tr(?:\s+[^>]*)?>(.*?)</tr>`)
	reHTMLCell       = regexp.MustCompile(`(?is)<(th|td)(?:\s+([^>]*))?>(.*?)</(th|td)>`)
)

func detectHTMLTableRange(b *editor.Buffer, first int) (spec htmlTableSpec, last int, ok bool) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return htmlTableSpec{}, first, false
	}
	firstTrim := strings.TrimSpace(strings.TrimRight(b.Line(first), "\r"))
	if !reHTMLTableOpen.MatchString(firstTrim) {
		return htmlTableSpec{}, first, false
	}

	depth := 0
	endLine := -1
	maxScan := min(b.LineCount()-1, first+200)
	var lines []string
	for ln := first; ln <= maxScan; ln++ {
		raw := strings.TrimRight(b.Line(ln), "\r")
		lines = append(lines, raw)
		low := strings.ToLower(raw)
		if strings.Contains(low, "<table") {
			depth += strings.Count(low, "<table")
		}
		if closes := len(reHTMLTableClose.FindAllStringIndex(low, -1)); closes > 0 {
			depth -= closes
			if depth <= 0 {
				endLine = ln
				break
			}
		}
	}
	if endLine < first {
		return htmlTableSpec{}, first, false
	}

	joined := strings.Join(lines, "\n")
	var rows [][]htmlTableCell
	for _, rm := range reHTMLTR.FindAllStringSubmatch(joined, -1) {
		rowBody := rm[1]
		var cells []htmlTableCell
		for _, cm := range reHTMLCell.FindAllStringSubmatch(rowBody, -1) {
			tag := strings.ToLower(cm[1])
			closeTag := strings.ToLower(cm[4])
			if tag != closeTag {
				continue
			}
			al := ui.Start
			if tag == "th" {
				al = ui.Center
			}
			if parsedAl, hasAl := parseHTMLAlignFromAttrs(cm[2]); hasAl {
				al = parsedAl
			}
			cellText := strings.TrimSpace(cm[3])
			cellText = cellMarkdownToEditable(cellText)
			// 折叠源码缩进换行但保留 <br> 转换来的换行
			cells = append(cells, htmlTableCell{
				Text:     cellText,
				Align:    al,
				IsHeader: tag == "th",
			})
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
		}
	}
	if len(rows) == 0 {
		return htmlTableSpec{}, first, false
	}
	return htmlTableSpec{Rows: rows}, endLine, true
}

func htmlTableBlock(
	st *editor.State,
	first, last int,
	td htmlTableSpec,
	fontFamily string,
	baseSize float32,
	spec themes.Spec,
	uiState *InteractiveState,
	baseDir string,
	onOpenLink func(string),
	onLoaded func(),
	findMatches []FindMatch,
) editor.Block {
	maxCols := 0
	for _, r := range td.Rows {
		if len(r) > maxCols {
			maxCols = len(r)
		}
	}
	if maxCols < 1 {
		maxCols = 1
	}
	estH := float32(len(td.Rows))*34 + 18
	var localPress htmlBlockPressState

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       i18n.Tf("HTML 表格 (%d×%d)", "HTML Table (%d×%d)", len(td.Rows), maxCols),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := codeCol.Alpha(0.11)
			press := &localPress
			if uiState != nil {
				press = &uiState.htmlPress
			}

			e.Padding(8, 0).Children(func() {
				shell := ui.Column(c.Key(fmt.Sprintf("html-tbl-%d", blk.Line))).FillWidth().
					Radius(8).Border(1, t.Border).Background(t.Background).Clip()
				hovered := shell.Hovered()
				shell.Children(func() {
					rowsWrap := ui.Column(c.Key(fmt.Sprintf("htbl-body-%d", blk.Line))).FillWidth()
					bindSelectableClickToEdit(rowsWrap, press, blk.Line, blk.Line, func(targetLine int, _ string) {
						focusMainEditorLine(c, st, uiState, targetLine, false)
					})
					rowsWrap.Children(func() {
						for rIdx, row := range td.Rows {
							if rIdx > 0 {
								ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.65))
							}
							isHdrRow := len(row) > 0 && row[0].IsHeader
							rowEl := ui.Row(c).FillWidth().AlignItems(ui.Stretch)
							if isHdrRow {
								rowEl.Background(t.Surface)
							}
							rowEl.Children(func() {
								for colIdx := 0; colIdx < maxCols; colIdx++ {
									if colIdx > 0 {
										ui.Box(c).Width(1).Background(t.Border.Alpha(0.55)).Shrink(0)
									}
									var cell htmlTableCell
									if colIdx < len(row) {
										cell = row[colIdx]
									}
									ui.Box(c).Grow(1).MinWidth(0).Padding(8, 12).Children(func() {
										if imgSp, okImg := parseHTMLImageTag(strings.TrimSpace(cell.Text)); okImg &&
											strings.HasPrefix(strings.ToLower(strings.TrimSpace(cell.Text)), "<img") {
											resolved, entry := resolveImageSource(imgSp.Src, baseDir, onLoaded)
											if entry != nil && entry.src != nil {
												w, h := fitImageSize(entry.width, entry.height, imgSp, 220, 140)
												ui.Column(c).FillWidth().AlignItems(cell.Align).Children(func() {
													ui.Image(c.Key(fmt.Sprintf("htbl-img-%d-%d-%d", blk.Line, rIdx, colIdx)), entry.src).
														Size(w, h).Fit(ui.Contain).Radius(4)
												})
												return
											}
											ui.Text(c, resolved).FontSize(baseSize * 0.88).TextColor(t.TextMuted).SingleLine()
											return
										}
										renderInlineMarkdownText(c, cell.Text, inlineRichOpts{
											FontFamily:      fontFamily,
											FontSize:        max(float32(12), baseSize*0.92),
											TextColor:       t.Text,
											CodeColor:       codeCol,
											CodeBg:          codeBg,
											AccentColor:     t.Accent,
											BoldBase:        cell.IsHeader,
											Align:           cell.Align,
											LineHeight:      1.55,
											BreakLongTokens: true,
											FindMatches:     findMatches,
											DarkTheme:       t.Dark,
										})
									})
								}
							})
						}
					})

					if hovered {
						ui.Row(c).Absolute().Right(6).Top(6).Children(func() {
							if ui.Button(c.Key(fmt.Sprintf("htbl-edit-%d", blk.Line)), i18n.T("编辑源码", "Edit Source")).
								KeepFocus().FontSize(10.5).Padding(2, 7).Radius(4).
								Background(t.Surface).Border(1, t.Border).TextColor(t.TextMuted).Clicked() {
								focusMainEditorLine(c, st, uiState, blk.Line, false)
							}
						})
					}
				})
			})
		},
	}
}

// ==================== HTML <blockquote>、<ul>/<ol> 与 <pre> 块 ====================

var (
	reHTMLBQOpen    = regexp.MustCompile(`(?i)^\s*<blockquote(?:\s+[^>]*)?>`)
	reHTMLBQClose   = regexp.MustCompile(`(?i)</blockquote>`)
	reHTMLListOpen  = regexp.MustCompile(`(?i)^\s*<(ul|ol)(?:\s+[^>]*)?>`)
	reHTMLListClose = regexp.MustCompile(`(?i)</(ul|ol)>`)
	reHTMLLI        = regexp.MustCompile(`(?is)<li(?:\s+[^>]*)?>(.*?)</li>`)
	reHTMLPreOpen   = regexp.MustCompile(`(?i)^\s*<pre(?:\s+[^>]*)?>`)
	reHTMLPreClose  = regexp.MustCompile(`(?i)</pre>`)
	reHTMLCodeLang  = regexp.MustCompile(`(?i)<code\b[^>]*\bclass\s*=\s*["'][^"']*language-([a-zA-Z0-9_+-]+)[^"']*["'][^>]*>`)
	reStripHTMLTags = regexp.MustCompile(`<[^>]+>`)
)

func detectHTMLBlockquoteRange(b *editor.Buffer, first int) (items []quoteLineItem, last int, ok bool) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return nil, first, false
	}
	firstTrim := strings.TrimSpace(strings.TrimRight(b.Line(first), "\r"))
	if !reHTMLBQOpen.MatchString(firstTrim) {
		return nil, first, false
	}
	depth := 0
	endLine := -1
	maxScan := min(b.LineCount()-1, first+120)
	var lines []string
	for ln := first; ln <= maxScan; ln++ {
		raw := strings.TrimRight(b.Line(ln), "\r")
		lines = append(lines, raw)
		low := strings.ToLower(raw)
		if strings.Contains(low, "<blockquote") {
			depth += strings.Count(low, "<blockquote")
		}
		if closes := len(reHTMLBQClose.FindAllStringIndex(low, -1)); closes > 0 {
			depth -= closes
			if depth <= 0 {
				endLine = ln
				break
			}
		}
	}
	if endLine < first {
		return nil, first, false
	}
	joined := strings.Join(lines, "\n")
	openEnd := strings.IndexByte(joined, '>')
	closeStart := strings.LastIndex(strings.ToLower(joined), "</blockquote>")
	if openEnd < 0 || closeStart <= openEnd {
		return nil, first, false
	}
	inner := strings.TrimSpace(joined[openEnd+1 : closeStart])
	if inner == "" {
		return []quoteLineItem{{lineIdx: first, depth: 1, text: ""}}, endLine, true
	}
	for idx, rawLn := range strings.Split(inner, "\n") {
		t := strings.TrimSpace(rawLn)
		if t == "" {
			continue
		}
		// 去除单行外层 <p>...</p>
		if _, _, _, pInner, okP := detectSingleLineHTMLContainer(t); okP {
			t = pInner
		}
		items = append(items, quoteLineItem{
			lineIdx: min(endLine, first+idx),
			depth:   1,
			text:    t,
		})
	}
	if len(items) == 0 {
		return nil, first, false
	}
	return items, endLine, true
}

func detectHTMLListRange(b *editor.Buffer, first int) (ordered bool, items []string, last int, ok bool) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return false, nil, first, false
	}
	firstTrim := strings.TrimSpace(strings.TrimRight(b.Line(first), "\r"))
	m := reHTMLListOpen.FindStringSubmatch(firstTrim)
	if m == nil {
		return false, nil, first, false
	}
	ordered = strings.EqualFold(m[1], "ol")
	depth := 0
	endLine := -1
	maxScan := min(b.LineCount()-1, first+150)
	var lines []string
	for ln := first; ln <= maxScan; ln++ {
		raw := strings.TrimRight(b.Line(ln), "\r")
		lines = append(lines, raw)
		low := strings.ToLower(raw)
		if strings.Contains(low, "<ul") || strings.Contains(low, "<ol") {
			depth += strings.Count(low, "<ul") + strings.Count(low, "<ol")
		}
		if closes := len(reHTMLListClose.FindAllStringIndex(low, -1)); closes > 0 {
			depth -= closes
			if depth <= 0 {
				endLine = ln
				break
			}
		}
	}
	if endLine < first {
		return false, nil, first, false
	}
	joined := strings.Join(lines, "\n")
	for _, lm := range reHTMLLI.FindAllStringSubmatch(joined, -1) {
		item := strings.TrimSpace(lm[1])
		if item != "" {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return false, nil, first, false
	}
	return ordered, items, endLine, true
}

func htmlListBlock(
	st *editor.State,
	first, last int,
	ordered bool,
	items []string,
	fontFamily string,
	baseSize float32,
	spec themes.Spec,
	uiState *InteractiveState,
	onOpenLink func(string),
) editor.Block {
	estH := float32(len(items))*baseSize*1.7 + 10
	var localPress htmlBlockPressState

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("HTML 列表", "HTML List"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := codeCol.Alpha(0.11)
			press := &localPress
			if uiState != nil {
				press = &uiState.htmlPress
			}

			e.Padding(4, 0).Children(func() {
				wrap := ui.Box(c.Key(fmt.Sprintf("html-list-%d", blk.Line))).FillWidth()
				hovered := wrap.Hovered()
				wrap.Children(func() {
					listBody := ui.Column(c.Key(fmt.Sprintf("html-list-body-%d", blk.Line))).FillWidth().Gap(4)
					bindSelectableClickToEdit(listBody, press, blk.Line, blk.Line, func(targetLine int, _ string) {
						focusMainEditorLine(c, st, uiState, targetLine, false)
					})
					listBody.Children(func() {
						for idx, item := range items {
							prefix := "•"
							if ordered {
								prefix = fmt.Sprintf("%d.", idx+1)
							}
							ui.Row(c).FillWidth().Padding(0, 0, 0, 8).Gap(8).AlignItems(ui.Start).Children(func() {
								ui.Text(c, prefix).Font(fontFamily).FontSize(baseSize).
									TextColor(t.TextMuted).LineHeight(1.65).Shrink(0).Unselectable()
								renderInlineMarkdownText(c, item, inlineRichOpts{
									FontFamily:  fontFamily,
									FontSize:    baseSize,
									TextColor:   t.Text,
									CodeColor:   codeCol,
									CodeBg:      codeBg,
									AccentColor: t.Accent,
									Align:       ui.Start,
									LineHeight:  1.65,
									DarkTheme:   t.Dark,
								})
							})
						}
					})
					if hovered {
						ui.Row(c).Absolute().Right(0).Top(0).Children(func() {
							if ui.Button(c.Key(fmt.Sprintf("hlist-edit-%d", blk.Line)), i18n.T("编辑源码", "Edit Source")).
								KeepFocus().FontSize(10.5).Padding(2, 7).Radius(4).
								Background(t.Surface).Border(1, t.Border).TextColor(t.TextMuted).Clicked() {
								focusMainEditorLine(c, st, uiState, blk.Line, false)
							}
						})
					}
				})
			})
		},
	}
}

func detectHTMLPreRange(b *editor.Buffer, first int) (lang string, code string, last int, ok bool) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return "", "", first, false
	}
	firstTrim := strings.TrimSpace(strings.TrimRight(b.Line(first), "\r"))
	if !reHTMLPreOpen.MatchString(firstTrim) {
		return "", "", first, false
	}
	endLine := -1
	maxScan := min(b.LineCount()-1, first+300)
	var lines []string
	for ln := first; ln <= maxScan; ln++ {
		raw := strings.TrimRight(b.Line(ln), "\r")
		lines = append(lines, raw)
		if reHTMLPreClose.MatchString(raw) {
			endLine = ln
			break
		}
	}
	if endLine < first {
		return "", "", first, false
	}
	joined := strings.Join(lines, "\n")
	openEnd := strings.IndexByte(joined, '>')
	closeStart := strings.LastIndex(strings.ToLower(joined), "</pre>")
	if openEnd < 0 || closeStart <= openEnd {
		return "", "", first, false
	}
	inner := joined[openEnd+1 : closeStart]
	if lm := reHTMLCodeLang.FindStringSubmatch(inner); lm != nil {
		lang = lm[1]
	}
	innerTrim := strings.TrimSpace(inner)
	lowInner := strings.ToLower(innerTrim)
	if strings.HasPrefix(lowInner, "<code") {
		if cOpen := strings.IndexByte(innerTrim, '>'); cOpen >= 0 {
			if cClose := strings.LastIndex(lowInner, "</code>"); cClose > cOpen {
				inner = innerTrim[cOpen+1 : cClose]
			}
		}
	}
	inner = reStripHTMLTags.ReplaceAllString(inner, "")
	inner = html.UnescapeString(inner)
	inner = strings.Trim(inner, "\r\n")
	return lang, inner, endLine, true
}

func htmlPreBlock(
	st *editor.State,
	first int,
	lang, code string,
	baseSize float32,
	uiState *InteractiveState,
	onCopy func(string),
) editor.Block {
	lineCount := max(1, strings.Count(code, "\n")+1)
	estH := float32(lineCount)*baseSize*1.45 + 48
	var localPress htmlBlockPressState

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("HTML 代码块", "HTML Code Block"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			press := &localPress
			if uiState != nil {
				press = &uiState.htmlPress
			}

			e.Padding(8, 0).Children(func() {
				card := ui.Column(c.Key(fmt.Sprintf("html-pre-%d", blk.Line))).FillWidth().
					Radius(8).Background(t.Surface).Border(1, t.Border).Clip()
				card.Children(func() {
					ui.Row(c).FillWidth().Padding(6, 12).Gap(8).AlignItems(ui.Center).
						Background(t.Text.Alpha(0.03)).Children(func() {
						label := strings.TrimSpace(lang)
						if label == "" {
							label = "pre"
						}
						ui.Text(c, label).Font(MonoFont).FontSize(11).Bold().TextColor(t.TextMuted)
						ui.Box(c).Grow(1)
						if onCopy != nil {
							if ui.Button(c.Key(fmt.Sprintf("hpre-copy-%d", blk.Line)), i18n.T("复制", "Copy")).
								KeepFocus().FontSize(10.5).Padding(2, 7).Radius(4).
								Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Clicked() {
								onCopy(code)
							}
						}
						if ui.Button(c.Key(fmt.Sprintf("hpre-edit-%d", blk.Line)), i18n.T("编辑源码", "Edit Source")).
							KeepFocus().FontSize(10.5).Padding(2, 7).Radius(4).
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Clicked() {
							focusMainEditorLine(c, st, uiState, blk.Line, false)
						}
					})
					ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.6))
					codeBody := ui.Box(c.Key(fmt.Sprintf("hpre-body-%d", blk.Line))).FillWidth().Padding(10, 14)
					bindSelectableClickToEdit(codeBody, press, blk.Line, blk.Line, func(targetLine int, _ string) {
						focusMainEditorLine(c, st, uiState, targetLine, false)
					})
					codeBody.Children(func() {
						ui.Text(c, code).Font(MonoFont).FontSize(max(float32(12), baseSize*0.88)).
							TextColor(t.Text).LineHeight(1.52)
					})
				})
			})
		},
	}
}

// InitialCaretOffset 返回打开文档时主编辑器的推荐初始光标偏移：
// 自动跳过文档顶部的 YAML Frontmatter（---...---）、前置 HTML 注释与对齐容器起止标签（如 <div align="center">），
// 避免开屏就把隐藏语法容器展开成原始源码。
func InitialCaretOffset(b *editor.Buffer) int {
	if b == nil || b.LineCount() == 0 {
		return 0
	}
	i := 0
	if _, fmLast, ok := ParseFrontmatter(b); ok && fmLast+1 < b.LineCount() {
		i = fmLast + 1
	}
	for i < b.LineCount() {
		if last, ok := detectHTMLCommentRange(b, i); ok && last+1 < b.LineCount() {
			i = last + 1
			continue
		}
		trimmed := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if _, _, _, ok := detectHTMLContainerOpen(trimmed); ok && i+1 < b.LineCount() {
			i++
			continue
		}
		break
	}
	if i == 0 || i >= b.LineCount() {
		return 0
	}
	return b.Offset(editor.Pos{Line: i, Col: 0})
}
