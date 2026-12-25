package ai

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	rePlaceholder  = regexp.MustCompile(`@@\s*MDMYGO_TOK_(\d+)\s*@@`)
	reHTMLImg      = regexp.MustCompile(`(?i)<img\b[^>]*>`)
	reMarkdownImg  = regexp.MustCompile(`!\[[^\]]*\]\([^)\n]+\)`)
	reWikiLink     = regexp.MustCompile(`\[\[[^\]\n]+\]\]`)
	reInlineMath   = regexp.MustCompile(`\$([^$\n]+)\$`)
	reBlockMath    = regexp.MustCompile(`\$\$[\s\S]*?\$\$`)
	reLeadingFence = regexp.MustCompile("(?i)^(?:```|~~~)\\s*(?:markdown|md)?\\s*$")
)

// ProtectMarkdown 将代码块、数学公式、行内代码、图片链接与 [[WikiLink]] 替换为稳定占位符，
// 防止翻译或润色过程中模型破坏 Markdown 结构。
func ProtectMarkdown(src string) (string, []string) {
	var tokens []string
	stash := func(raw string) string {
		// Flatten any placeholders produced by earlier passes so RestoreMarkdown works in a single pass.
		if len(tokens) > 0 && strings.Contains(raw, "@@") {
			raw = RestoreMarkdown(raw, tokens)
		}
		id := len(tokens)
		tokens = append(tokens, raw)
		return fmt.Sprintf("@@MDMYGO_TOK_%d@@", id)
	}

	// 1. 先行保护围栏代码块（支持 3+ 反引号或波浪线及嵌套围栏）
	s := protectFencedCodeBlocks(src, stash)
	// 2. 在扫描块级公式前先保护行内代码（避免 `$$` text `$$` 被误吞为块级公式）
	s = protectInlineCodeSpans(s, stash)
	// 3. 保护块级 LaTeX 公式 $$...$$
	s = reBlockMath.ReplaceAllStringFunc(s, stash)
	// 4. 保护单行行内公式 $...$（避开纯金额如 $50）
	s = reInlineMath.ReplaceAllStringFunc(s, func(match string) string {
		if len(match) <= 2 {
			return match
		}
		inner := match[1 : len(match)-1]
		if strings.HasPrefix(inner, " ") || strings.HasSuffix(inner, " ") {
			return match
		}
		if isLikelyCurrencyAmount(inner) {
			return match
		}
		return stash(match)
	})
	// 5. 保护 Markdown 图片与 HTML <img>
	s = reMarkdownImg.ReplaceAllStringFunc(s, stash)
	s = reHTMLImg.ReplaceAllStringFunc(s, stash)
	// 6. 保护双向链接 [[WikiLink]]
	s = reWikiLink.ReplaceAllStringFunc(s, stash)
	return s, tokens
}

func protectInlineCodeSpans(src string, stash func(string) string) string {
	var out strings.Builder
	out.Grow(len(src))
	i := 0
	for i < len(src) {
		if src[i] != '`' {
			out.WriteByte(src[i])
			i++
			continue
		}
		openEnd := i
		for openEnd < len(src) && src[openEnd] == '`' {
			openEnd++
		}
		runLen := openEnd - i
		closeStart := -1
		for j := openEnd; j < len(src); {
			if src[j] == '\n' {
				break
			}
			if src[j] != '`' {
				j++
				continue
			}
			end := j
			for end < len(src) && src[end] == '`' {
				end++
			}
			if end-j == runLen {
				closeStart = j
				break
			}
			j = end
		}
		if closeStart >= 0 {
			out.WriteString(stash(src[i : closeStart+runLen]))
			i = closeStart + runLen
			continue
		}
		out.WriteString(src[i:openEnd])
		i = openEnd
	}
	return out.String()
}

func isLikelyCurrencyAmount(s string) bool {
	if s == "" {
		return false
	}
	hasDigit := false
	for _, r := range s {
		if unicode.IsDigit(r) {
			hasDigit = true
			continue
		}
		if r == ',' || r == '.' {
			continue
		}
		return false
	}
	return hasDigit
}

func protectFencedCodeBlocks(src string, stash func(string) string) string {
	lines := strings.Split(src, "\n")
	var out []string
	var block []string
	inFence := false
	var marker byte
	fenceLen := 0

	for _, ln := range lines {
		noCR := strings.TrimRight(ln, "\r")
		if !inFence {
			if m, n, ok := parseFenceOpenIndented(noCR); ok {
				inFence = true
				marker = m
				fenceLen = n
				block = []string{ln}
				continue
			}
			out = append(out, ln)
			continue
		}
		block = append(block, ln)
		if isFenceCloseIndented(noCR, marker, fenceLen) {
			out = append(out, stash(strings.Join(block, "\n")))
			block = nil
			inFence = false
			marker = 0
			fenceLen = 0
		}
	}
	if inFence && len(block) > 0 {
		out = append(out, stash(strings.Join(block, "\n")))
	}
	return strings.Join(out, "\n")
}

// trimUpToThreeSpaces strips up to 3 leading ASCII spaces per CommonMark fence indentation rules.
func trimUpToThreeSpaces(line string) (string, bool) {
	spaces := 0
	for spaces < len(line) && line[spaces] == ' ' {
		spaces++
		if spaces > 3 {
			return "", false
		}
	}
	return line[spaces:], true
}

func parseFenceOpenIndented(line string) (byte, int, bool) {
	s, ok := trimUpToThreeSpaces(line)
	if !ok {
		return 0, 0, false
	}
	return parseFenceOpen(s)
}

func parseFenceOpen(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	info := trimmed[n:]
	if ch == '`' && strings.ContainsRune(info, '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func isFenceCloseIndented(line string, marker byte, minLen int) bool {
	s, ok := trimUpToThreeSpaces(line)
	if !ok {
		return false
	}
	return isFenceClose(s, marker, minLen)
}

func isFenceClose(trimmed string, marker byte, minLen int) bool {
	if len(trimmed) < minLen || trimmed[0] != marker {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == marker {
		n++
	}
	if n < minLen {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

// RestoreMarkdown 宽容地还原 @@MDMYGO_TOK_N@@ 占位符（即使小模型在内部插入了空格也能恢复）。
func RestoreMarkdown(text string, tokens []string) string {
	if len(tokens) == 0 {
		return text
	}
	return rePlaceholder.ReplaceAllStringFunc(text, func(m string) string {
		sub := rePlaceholder.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		idx, err := strconv.Atoi(sub[1])
		if err != nil || idx < 0 || idx >= len(tokens) {
			return m
		}
		return tokens[idx]
	})
}

// DetectPrimaryLanguage 粗略判断文本主语言（跳过已保护的代码/公式占位符），返回 "zh" 或 "en"。
func DetectPrimaryLanguage(src string) string {
	stripped, _ := ProtectMarkdown(src)
	stripped = rePlaceholder.ReplaceAllString(stripped, "")
	han := 0
	latin := 0
	for _, r := range stripped {
		if unicode.Is(unicode.Han, r) {
			han++
		} else if unicode.Is(unicode.Latin, r) {
			latin++
		}
	}
	if han == 0 {
		return "en"
	}
	// 中英混排技术文档只要中文占一定比例即视为中文源文本
	if han*2 >= latin {
		return "zh"
	}
	return "en"
}

// StripOuterMarkdownFence 若整段输出被单个 ```markdown ... ``` 或 ``` ... ``` 包裹，则剥离最外层围栏。
func StripOuterMarkdownFence(text string) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 {
		return trimmed
	}
	first := strings.TrimSpace(lines[0])
	last := lines[len(lines)-1]
	if !reLeadingFence.MatchString(first) {
		return trimmed
	}
	marker := first[0]
	fenceLen := 0
	for fenceLen < len(first) && first[fenceLen] == marker {
		fenceLen++
	}
	if !isFenceCloseIndented(last, marker, fenceLen) {
		return trimmed
	}
	// 确保中间不存在提前闭合的同级围栏（保留 4+ 空格缩进的字面代码行）
	for i := 1; i < len(lines)-1; i++ {
		if isFenceCloseIndented(lines[i], marker, fenceLen) {
			return trimmed
		}
	}
	return strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
}

// NormalizeGFMTable 从模型输出中提取并规范化 GFM 表格：
//   - 自动剥离外层 Markdown 代码围栏与表格前后的客套说明；
//   - 为缺少首尾竖线的表格行补齐 `|`，确保兼容 livepreview 表格识别器；
//   - 统一各行单元格列数并规范分隔行。
func NormalizeGFMTable(text string) string {
	cleaned := StripOuterMarkdownFence(text)
	if cleaned == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(cleaned, "\r\n", "\n"), "\n")

	// 查找首个疑似 GFM 表格头 + 分隔行
	startIdx := -1
	for i := 0; i+1 < len(lines); i++ {
		if looksLikeTableRow(lines[i]) && looksLikeTableDelim(lines[i+1]) {
			startIdx = i
			break
		}
	}
	if startIdx < 0 {
		return cleaned
	}
	endIdx := startIdx + 1
	for endIdx+1 < len(lines) && looksLikeTableRow(lines[endIdx+1]) {
		endIdx++
	}

	headerCells := splitPipeCells(lines[startIdx])
	delimCells := splitPipeCells(lines[startIdx+1])
	cols := max(len(headerCells), len(delimCells))

	var bodyRows [][]string
	for i := startIdx + 2; i <= endIdx; i++ {
		cells := splitPipeCells(lines[i])
		if len(cells) > cols {
			cols = len(cells)
		}
		bodyRows = append(bodyRows, cells)
	}
	if cols == 0 {
		return cleaned
	}

	pad := func(row []string) []string {
		if len(row) >= cols {
			return row[:cols]
		}
		out := make([]string, cols)
		copy(out, row)
		return out
	}

	var sb strings.Builder
	writeRow := func(cells []string) {
		sb.WriteString("| ")
		for j, c := range pad(cells) {
			if j > 0 {
				sb.WriteString(" | ")
			}
			sb.WriteString(strings.TrimSpace(c))
		}
		sb.WriteString(" |")
	}

	writeRow(headerCells)
	sb.WriteByte('\n')
	sb.WriteString("| ")
	for j := 0; j < cols; j++ {
		if j > 0 {
			sb.WriteString(" | ")
		}
		spec := ""
		if j < len(delimCells) {
			spec = strings.TrimSpace(delimCells[j])
		}
		left := strings.HasPrefix(spec, ":")
		right := strings.HasSuffix(spec, ":")
		switch {
		case left && right:
			sb.WriteString(":---:")
		case right:
			sb.WriteString("---:")
		default:
			sb.WriteString(":---")
		}
	}
	sb.WriteString(" |")

	for _, r := range bodyRows {
		sb.WriteByte('\n')
		writeRow(r)
	}
	return sb.String()
}

func looksLikeTableRow(line string) bool {
	s := strings.TrimSpace(line)
	return s != "" && strings.Contains(s, "|")
}

func looksLikeTableDelim(line string) bool {
	s := strings.TrimSpace(line)
	if !strings.Contains(s, "|") || !strings.Contains(s, "-") {
		return false
	}
	cells := splitPipeCells(s)
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		c := strings.TrimSpace(cell)
		c = strings.Trim(c, ":")
		if len(c) < 1 || strings.Trim(c, "-") != "" {
			return false
		}
	}
	return true
}

func splitPipeCells(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	if strings.HasSuffix(s, "|") && !strings.HasSuffix(s, `\|`) {
		s = s[:len(s)-1]
	}
	var cells []string
	var cur strings.Builder
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

// CleanTaskOutput 对模型最终返回执行占位符还原、外层围栏剥离与任务专属清洗。
func CleanTaskOutput(kind TaskKind, raw string, tokens []string) string {
	out := strings.ReplaceAll(raw, "\r\n", "\n")
	// Strip model-added outer fence while protected source blocks are still placeholders.
	out = StripOuterMarkdownFence(out)
	out = RestoreMarkdown(out, tokens)
	if kind == TaskToTable {
		out = NormalizeGFMTable(out)
	}
	return strings.TrimSpace(out)
}
