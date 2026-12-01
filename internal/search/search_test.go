package search

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindAll(t *testing.T) {
	src := "Hello Markdown, hello world! MARKDOWN is fun."
	got := FindAll(src, "markdown", false)
	if len(got) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(got))
	}
	if src[got[0].Start:got[0].End] != "Markdown" || src[got[1].Start:got[1].End] != "MARKDOWN" {
		t.Fatalf("unexpected slices: %+v", got)
	}

	gotSensitive := FindAll(src, "Markdown", true)
	if len(gotSensitive) != 1 {
		t.Fatalf("expected 1 case-sensitive match, got %d", len(gotSensitive))
	}
}

func TestFindAllWithOptionsWholeWordAndRegex(t *testing.T) {
	src := "cat caterpillar Cat CAT_1 cat."
	ww, err := FindAllWithOptions(src, "cat", Options{WholeWord: true})
	if err != nil {
		t.Fatal(err)
	}
	// 应匹配 "cat"、"Cat"、"cat"，跳过 "caterpillar" 与 "CAT_1"
	if len(ww) != 3 {
		t.Fatalf("expected 3 whole-word matches, got %d: %+v", len(ww), ww)
	}

	reMatches, err := FindAllWithOptions(src, `cat\w*`, Options{Regex: true, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(reMatches) != 3 {
		t.Fatalf("expected 3 regex matches, got %d: %+v", len(reMatches), reMatches)
	}

	if _, err := FindAllWithOptions(src, `[unclosed`, Options{Regex: true}); err == nil {
		t.Fatalf("expected error for invalid regex")
	}
}

func TestUnicodeCaseInsensitiveAndRegexCaptureReplace(t *testing.T) {
	// 1. 文档包含 ToLower 后 UTF-8 字节长度变化的特殊字符（土耳其 İ U+0130、埃符号 Å U+212B、连字 ﬀ）时，
	//    整篇文档的不区分大小写搜索仍必须精准生效，绝不退化为区分大小写。
	src := "İ Å ﬀ Hello world HELLO!"
	got, err := FindAllWithOptions(src, "hello", Options{CaseSensitive: false})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 case-insensitive matches despite Unicode length-changing runes, got %d: %+v", len(got), got)
	}
	if src[got[0].Start:got[0].End] != "Hello" || src[got[1].Start:got[1].End] != "HELLO" {
		t.Fatalf("wrong byte offsets: %q, %q", src[got[0].Start:got[0].End], src[got[1].Start:got[1].End])
	}

	// 2. 正则捕获组 $1 / $2 替换展开
	rSrc := "foo123 and bar456"
	ms, err := FindAllWithOptions(rSrc, `([a-z]+)(\d+)`, Options{Regex: true})
	if err != nil || len(ms) != 2 {
		t.Fatalf("expected 2 regex matches, err=%v ms=%+v", err, ms)
	}
	exp0 := ExpandReplacement(rSrc, ms[0], `([a-z]+)(\d+)`, `$2-$1`, Options{Regex: true})
	if exp0 != "123-foo" {
		t.Fatalf("expected capture expansion 123-foo, got %q", exp0)
	}
	replaced, count, err := ReplaceAllWithOptions(rSrc, `([a-z]+)(\d+)`, `$2:$1`, Options{Regex: true})
	if err != nil || count != 2 || replaced != "123:foo and 456:bar" {
		t.Fatalf("ReplaceAllWithOptions failed: replaced=%q count=%d err=%v", replaced, count, err)
	}
}

func TestSearchWorkspaceCRLFMatchesEditorBufferOffsets(t *testing.T) {
	dir := t.TempDir()
	lfContent := strings.Join([]string{
		"# 第一行 关键词",
		"普通段落一",
		"普通段落二",
		"第四行里的 关键词 命中",
		"",
		"| 列A | 列B |",
		"| --- | --- |",
		"| 表格里的 关键词 | 值 |",
	}, "\n")
	// 以 Windows CRLF 写入磁盘，模拟实际 Windows Markdown 文件
	crlfContent := strings.ReplaceAll(lfContent, "\n", "\r\n")
	mdPath := filepath.Join(dir, "crlf.md")
	if err := os.WriteFile(mdPath, []byte(crlfContent), 0o644); err != nil {
		t.Fatal(err)
	}

	hits, _, _ := SearchWorkspace(dir, "关键词", Options{}, 50)
	if len(hits) != 3 {
		t.Fatalf("expected 3 workspace search hits, got %d: %+v", len(hits), hits)
	}
	want := FindAll(lfContent, "关键词", false)
	if len(want) != len(hits) {
		t.Fatalf("expected %d LF matches, got %d", len(want), len(hits))
	}
	for i := range hits {
		if hits[i].Start != want[i].Start || hits[i].End != want[i].End {
			t.Fatalf("hit[%d] offset mismatch: got [%d,%d], want LF buffer [%d,%d]",
				i, hits[i].Start, hits[i].End, want[i].Start, want[i].End)
		}
		if lfContent[hits[i].Start:hits[i].End] != "关键词" {
			t.Fatalf("hit[%d] slice in LF buffer = %q", i, lfContent[hits[i].Start:hits[i].End])
		}
	}
}
