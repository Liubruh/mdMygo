package livepreview

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestReplacedBlockSpanAt(t *testing.T) {
	t.Run("nil and out of range", func(t *testing.T) {
		if _, _, ok := ReplacedBlockSpanAt(nil, 0); ok {
			t.Fatal("expected false for nil buffer")
		}
		b := editor.NewBuffer("hello")
		if _, _, ok := ReplacedBlockSpanAt(b, -1); ok {
			t.Fatal("expected false for negative line")
		}
		if _, _, ok := ReplacedBlockSpanAt(b, 5); ok {
			t.Fatal("expected false for line beyond LineCount")
		}
	})

	t.Run("frontmatter and html comment ignored", func(t *testing.T) {
		src := "---\ntitle: demo\n---\n\n<!--\n| a | b |\n| - | - |\n| 1 | 2 |\n-->\n\nnormal paragraph"
		b := editor.NewBuffer(src)
		for _, ln := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10} {
			if f, l, ok := ReplacedBlockSpanAt(b, ln); ok {
				t.Fatalf("line %d should not be a replaced block, got (%d,%d)", ln, f, l)
			}
		}
	})

	t.Run("gfm table at eof", func(t *testing.T) {
		src := "intro\n\n| 概念 | 扮演的角色 | 一句话大白话 |\n| --- | --- | --- |\n| MLE | 统计思想 | 概率越大越好 |\n| Jensen 不等式 | 数学化简工具 | 近似优化 |"
		b := editor.NewBuffer(src)
		if _, _, ok := ReplacedBlockSpanAt(b, 0); ok {
			t.Fatal("intro should not be replaced block")
		}
		for ln := 2; ln <= 5; ln++ {
			f, l, ok := ReplacedBlockSpanAt(b, ln)
			if !ok || f != 2 || l != 5 {
				t.Fatalf("line %d: want (2,5,true), got (%d,%d,%v)", ln, f, l, ok)
			}
		}
	})

	t.Run("fenced code containing table and hr", func(t *testing.T) {
		src := "```md\n| a | b |\n| - | - |\n| 1 | 2 |\n---\n```"
		b := editor.NewBuffer(src)
		for ln := 0; ln <= 5; ln++ {
			f, l, ok := ReplacedBlockSpanAt(b, ln)
			if !ok || f != 0 || l != 5 {
				t.Fatalf("line %d: want fence span (0,5,true), got (%d,%d,%v)", ln, f, l, ok)
			}
		}
	})

	t.Run("mermaid display math blockquote hr html details and html blockquote", func(t *testing.T) {
		src := "" +
			"```mermaid\ngraph TD\nA-->B\n```\n" + // 0..3
			"$$\nx^2 + y^2 = z^2\n$$\n" + // 4..6
			"> [!NOTE]\n> line inside alert\n" + // 7..8
			"---\n" + // 9
			"<details>\n<summary>Title</summary>\nBody\n</details>\n" + // 10..13
			"<blockquote>\nQuoted HTML\n</blockquote>\n" + // 14..16
			"<hr />\n" + // 17
			"plain" // 18
		b := editor.NewBuffer(src)
		cases := []struct {
			line         int
			wantF, wantL int
			wantOK       bool
		}{
			{0, 0, 3, true},
			{2, 0, 3, true},
			{3, 0, 3, true},
			{4, 4, 6, true},
			{5, 4, 6, true},
			{6, 4, 6, true},
			{7, 7, 8, true},
			{8, 7, 8, true},
			{9, 9, 9, true},
			{10, 10, 13, true},
			{13, 10, 13, true},
			{14, 14, 16, true},
			{16, 14, 16, true},
			{17, 17, 17, true},
			{18, 0, 0, false},
		}
		for _, tc := range cases {
			f, l, ok := ReplacedBlockSpanAt(b, tc.line)
			if ok != tc.wantOK || f != tc.wantF || l != tc.wantL {
				t.Fatalf("line %d: want (%d,%d,%v), got (%d,%d,%v)", tc.line, tc.wantF, tc.wantL, tc.wantOK, f, l, ok)
			}
		}
	})

	t.Run("single line display math", func(t *testing.T) {
		b := editor.NewBuffer("$$E=mc^2$$")
		f, l, ok := ReplacedBlockSpanAt(b, 0)
		if !ok || f != 0 || l != 0 {
			t.Fatalf("want (0,0,true), got (%d,%d,%v)", f, l, ok)
		}
	})
}
