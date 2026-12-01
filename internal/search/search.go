// Package search 提供文档内文本查找与定位计算，支持大小写敏感、全词匹配与正则表达式，与 UI 解耦便于独立测试。
package search

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Match 描述文档中的一个匹配字节区间。
type Match struct {
	Start int // 起始字节偏移
	End   int // 结束字节偏移
}

// Options 控制文档内查找的匹配模式。
type Options struct {
	CaseSensitive bool // 区分大小写 (Aa)
	WholeWord     bool // 全词匹配 (\b)
	Regex         bool // 正则表达式 (.*)
}

// FindAll 查找 src 中所有匹配 query 的字节范围（兼容基础调用，默认非全词、非正则）。
func FindAll(src, query string, caseSensitive bool) []Match {
	m, _ := FindAllWithOptions(src, query, Options{CaseSensitive: caseSensitive})
	return m
}

// FindAllWithOptions 按指定匹配选项查找 src 中所有匹配 query 的字节范围。
func FindAllWithOptions(src, query string, opts Options) ([]Match, error) {
	if query == "" || src == "" {
		return nil, nil
	}

	if opts.Regex {
		re, err := compileSearchRegexp(query, opts)
		if err != nil {
			return nil, err
		}
		locs := re.FindAllStringIndex(src, -1)
		matches := make([]Match, 0, len(locs))
		for _, loc := range locs {
			if loc[1] > loc[0] {
				matches = append(matches, Match{Start: loc[0], End: loc[1]})
			}
		}
		return matches, nil
	}

	haystack := src
	needle := query
	if !opts.CaseSensitive {
		// 对 ASCII 与常见字符做小写折叠快速查找；若文档或查询中存在 ToLower 后 UTF-8 字节长度变化的字符
		// （如土耳其字母 İ U+0130、埃符号 Å U+212B、连字 ﬀ），则退回到 RE2 (?i) Unicode 折叠匹配，
		// 保持字节偏移与原串 100% 精确一致，绝不静默退化为区分大小写。
		lowerSrc := strings.ToLower(src)
		lowerNeedle := strings.ToLower(query)
		if len(lowerSrc) == len(src) && len(lowerNeedle) == len(query) {
			haystack = lowerSrc
			needle = lowerNeedle
		} else {
			pat := `(?i)` + regexp.QuoteMeta(query)
			if opts.WholeWord {
				pat = `\b(?:` + pat + `)\b`
			}
			re, err := regexp.Compile(pat)
			if err != nil {
				return nil, err
			}
			locs := re.FindAllStringIndex(src, -1)
			matches := make([]Match, 0, len(locs))
			for _, loc := range locs {
				if loc[1] > loc[0] {
					matches = append(matches, Match{Start: loc[0], End: loc[1]})
				}
			}
			return matches, nil
		}
	}

	var matches []Match
	offset := 0
	for offset <= len(haystack)-len(needle) {
		idx := strings.Index(haystack[offset:], needle)
		if idx < 0 {
			break
		}
		start := offset + idx
		end := start + len(needle)
		if !opts.WholeWord || isWholeWordBoundary(src, start, end) {
			matches = append(matches, Match{Start: start, End: end})
		}
		if end > offset {
			offset = end
		} else {
			offset++
		}
	}
	return matches, nil
}

func isWholeWordBoundary(src string, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(src[:start])
		if isWordRune(r) {
			return false
		}
	}
	if end < len(src) {
		r, _ := utf8.DecodeRuneInString(src[end:])
		if isWordRune(r) {
			return false
		}
	}
	return true
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func compileSearchRegexp(query string, opts Options) (*regexp.Regexp, error) {
	pat := query
	if opts.WholeWord {
		pat = `\b(?:` + pat + `)\b`
	}
	if !opts.CaseSensitive {
		pat = `(?i)` + pat
	}
	return regexp.Compile(pat)
}

// ExpandReplacement 计算单条匹配在替换时的真实文本：
//   - 非正则模式直接返回字面量 repl；
//   - 正则模式下按 Go regexp 规则展开 $1、$2、${name} 等捕获组引用。
func ExpandReplacement(src string, m Match, query, repl string, opts Options) string {
	if !opts.Regex || m.Start < 0 || m.End > len(src) || m.Start > m.End {
		return repl
	}
	pat := query
	if !opts.CaseSensitive {
		pat = `(?i)` + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return repl
	}
	seg := src[m.Start:m.End]
	sub := re.FindStringSubmatchIndex(seg)
	if sub == nil {
		return repl
	}
	return string(re.ExpandString(nil, repl, seg, sub))
}

// ReplaceAllWithOptions 对全文执行替换并返回新文本与替换次数（正则模式支持 $1 / $2 捕获组展开）。
func ReplaceAllWithOptions(src, query, repl string, opts Options) (string, int, error) {
	if query == "" || src == "" {
		return src, 0, nil
	}
	if opts.Regex {
		re, err := compileSearchRegexp(query, opts)
		if err != nil {
			return src, 0, err
		}
		all := re.FindAllStringSubmatchIndex(src, -1)
		if len(all) == 0 {
			return src, 0, nil
		}
		var sb strings.Builder
		sb.Grow(len(src))
		last := 0
		count := 0
		for _, sub := range all {
			if sub[1] <= sub[0] {
				continue
			}
			sb.WriteString(src[last:sub[0]])
			sb.Write(re.ExpandString(nil, repl, src, sub))
			last = sub[1]
			count++
		}
		sb.WriteString(src[last:])
		return sb.String(), count, nil
	}
	matches, err := FindAllWithOptions(src, query, opts)
	if err != nil || len(matches) == 0 {
		return src, 0, err
	}
	var sb strings.Builder
	sb.Grow(len(src))
	last := 0
	for _, m := range matches {
		sb.WriteString(src[last:m.Start])
		sb.WriteString(repl)
		last = m.End
	}
	sb.WriteString(src[last:])
	return sb.String(), len(matches), nil
}
