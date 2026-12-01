// Package stats 提供中英文混合文档的字数、字符数、行数与预计阅读时间统计。
package stats

import (
	"strings"
	"unicode"

	"github.com/Liubruh/mdMygo/internal/i18n"
)

// DocumentStats 表示文档的基础统计结果。
type DocumentStats struct {
	Words      int // 词数（每个 CJK 汉字计 1 词，连续拉丁/数字串计 1 词）
	Chars      int // 非空白字符数
	Lines      int // 总行数
	ReadMin    int // 预计阅读分钟数（按 300 词/分钟估算）
	Paragraphs int // 非空段落数
	CodeLines  int // 围栏代码块内部行数
}

// Analyze 计算给定 Markdown 文本的统计指标。
func Analyze(src string) DocumentStats {
	if src == "" {
		return DocumentStats{Lines: 1}
	}
	var st DocumentStats
	st.Lines = strings.Count(src, "\n") + 1

	inLatinWord := false
	for _, r := range src {
		if !unicode.IsSpace(r) {
			st.Chars++
		}
		if isCJK(r) {
			st.Words++
			inLatinWord = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inLatinWord {
				st.Words++
				inLatinWord = true
			}
		} else {
			inLatinWord = false
		}
	}

	inPara := false
	inFence := false
	var fenceChar byte
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
			}
		} else if inFence {
			st.CodeLines++
		}
		if trimmed != "" {
			if !inPara {
				st.Paragraphs++
				inPara = true
			}
		} else {
			inPara = false
		}
	}

	if st.Words > 0 {
		st.ReadMin = (st.Words + 299) / 300
	}
	return st
}

// Summary 返回适合底部状态栏显示的简短统计文案。
func (s DocumentStats) Summary() string {
	if s.Words == 0 {
		return i18n.Tf("0 词 · %d 行", "0 words · %d lines", s.Lines)
	}
	return i18n.Tf("%d 词 · %d 字符 · 约 %d 分钟", "%d words · %d chars · ~%d min", s.Words, s.Chars, s.ReadMin)
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}
