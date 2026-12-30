// Package outline 基于 ui/markdown/parser 提取文档标题层级结构，
// 供左侧边栏大纲视图展示以及点击跳转到对应行号。
package outline

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui/markdown/parser"
)

var (
	reOutlineHTMLTag     = regexp.MustCompile(`(?i)</?(?:b|strong|i|em|u|ins|s|del|strike|code|kbd|mark|sup|sub|small|span|font|a|abbr|cite|q|br|h[1-6])(?:\s+[^>]*)?/?>`)
	reOutlineHTMLHeading = regexp.MustCompile(`(?is)<h([1-6])(?:\s+[^>]*)?>(.*?)</h[1-6]>`)
)

// Heading 表示文档中的一个标题条目。
type Heading struct {
	ID     string // 唯一标识（供列表/大纲定位）
	Level  int    // 标题级别 1..6
	Title  string // 去除 Markdown 标记后的纯标题文本
	Line   int    // 所在源码行号（从 0 开始）
	Offset int    // 所在源码字节偏移
}

// Extract 解析 Markdown 文本并返回按文档顺序排列的标题列表。
func Extract(src string) []Heading {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	doc := parser.Parse(src)
	var out []Heading
	// 行号会随外部插入的段落改变。用级别、标题和同名序号保持原来的折叠状态。
	seen := make(map[string]int)
	headingID := func(level int, title string) string {
		key := fmt.Sprintf("h%d:%s", level, title)
		seen[key]++
		return fmt.Sprintf("%d:%s", seen[key], key)
	}
	for i := 1; i < doc.Len(); i++ {
		b := doc.Block(i)
		switch b.Kind {
		case parser.Heading:
			title := cleanHeadingText(doc.Lines(i))
			if title == "" {
				title = "(空标题)"
			}
			line := lineAtOffset(src, b.Start)
			out = append(out, Heading{
				ID:     headingID(b.Level, title),
				Level:  b.Level,
				Title:  title,
				Line:   line,
				Offset: b.Start,
			})
		case parser.HTMLBlock:
			rawBlock := doc.Lines(i)
			inComment := false
			relOff := 0
			for _, ln := range strings.SplitAfter(rawBlock, "\n") {
				cleanLn := stripOutlineHTMLComments(ln, &inComment)
				if hm := reOutlineHTMLHeading.FindStringSubmatch(cleanLn); hm != nil {
					if lvl, err := strconv.Atoi(hm[1]); err == nil && lvl >= 1 && lvl <= 6 {
						title := cleanHeadingText(hm[2])
						if title == "" {
							title = "(空标题)"
						}
						absOff := b.Start + relOff
						line := lineAtOffset(src, absOff)
						out = append(out, Heading{
							ID:     headingID(lvl, title),
							Level:  lvl,
							Title:  title,
							Line:   line,
							Offset: absOff,
						})
					}
				}
				relOff += len(ln)
			}
		}
	}
	return out
}

func stripOutlineHTMLComments(ln string, inComment *bool) string {
	s := ln
	var sb strings.Builder
	for len(s) > 0 {
		if *inComment {
			if end := strings.Index(s, "-->"); end >= 0 {
				*inComment = false
				s = s[end+3:]
				continue
			}
			return sb.String()
		}
		if start := strings.Index(s, "<!--"); start >= 0 {
			sb.WriteString(s[:start])
			rest := s[start+4:]
			if end := strings.Index(rest, "-->"); end >= 0 {
				s = rest[end+3:]
				continue
			}
			*inComment = true
			return sb.String()
		}
		sb.WriteString(s)
		break
	}
	return sb.String()
}

func cleanHeadingText(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimLeft(s, "#")
	s = strings.TrimSpace(s)
	// 去除行尾闭合 ATX 标题的 ###
	s = strings.TrimRight(s, "#")
	s = strings.TrimSpace(s)
	// 剥离行内 HTML 标签并解码 HTML 实体
	s = reOutlineHTMLTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	// 简单去除常见行内标记符号，保持大纲干净
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "~~", "")
	s = strings.ReplaceAll(s, "`", "")
	return strings.TrimSpace(s)
}

func lineAtOffset(src string, offset int) int {
	if offset <= 0 {
		return 0
	}
	if offset > len(src) {
		offset = len(src)
	}
	return strings.Count(src[:offset], "\n")
}

// Slugify 按 GitHub / Typora 兼容规则将标题文本转为锚点 slug：
// 保留中英文字符、数字、连字符和空格（空格转为 -），移除中英文标点，全小写。
// 例如："三、 模块二：鉴权依赖注入与安全体系 (Auth & Security)" -> "三-模块二鉴权依赖注入与安全体系-auth--security"。
func Slugify(title string) string {
	s := strings.TrimSpace(title)
	if s == "" {
		return ""
	}
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r == ' ' || r == '\t':
			sb.WriteByte('-')
		case r == '-' || r == '_':
			sb.WriteRune(r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(unicode.ToLower(r))
		default:
			// 标点符号（如 、 ： （ ） & . / 等）按 GitHub 规则直接剔除
		}
	}
	return strings.Trim(sb.String(), "-")
}

// MatchAnchor 在文档标题列表中按 GitHub/Typora 锚点规则查找匹配项（支持 URL 编码、重复标题 -1/-2 后缀与宽松归一化回退）。
func MatchAnchor(headings []Heading, rawAnchor string) (Heading, bool) {
	a := strings.TrimSpace(strings.TrimPrefix(rawAnchor, "#"))
	if a == "" || len(headings) == 0 {
		return Heading{}, false
	}
	if decoded, err := url.QueryUnescape(a); err == nil && decoded != "" {
		a = decoded
	}
	target := strings.ToLower(strings.TrimSpace(a))

	// 1. 精确 GitHub slug 匹配（支持重复标题的 -1, -2 计数后缀）
	seen := make(map[string]int, len(headings))
	for _, h := range headings {
		base := Slugify(h.Title)
		slug := base
		if cnt := seen[base]; cnt > 0 {
			slug = fmt.Sprintf("%s-%d", base, cnt)
		}
		seen[base]++
		if slug == target || base == target {
			return h, true
		}
	}

	// 2. 折叠连续连字符后的宽松 slug 匹配（兼容不同工具对 "Auth & Security" 生成单/双连字符的差异）
	normTarget := normalizeLooseSlug(target)
	if normTarget != "" {
		for _, h := range headings {
			if normalizeLooseSlug(Slugify(h.Title)) == normTarget {
				return h, true
			}
			if normalizeLooseSlug(h.Title) == normTarget {
				return h, true
			}
		}
		// 3. 子串包含兜底（如省略前缀序号的目录跳转）
		for _, h := range headings {
			cand := normalizeLooseSlug(h.Title)
			if cand != "" && (strings.Contains(cand, normTarget) || strings.Contains(normTarget, cand)) {
				return h, true
			}
		}
	}
	return Heading{}, false
}

func normalizeLooseSlug(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}
