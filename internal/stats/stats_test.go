package stats

import "testing"

func TestAnalyzeMixedChineseAndEnglish(t *testing.T) {
	st := Analyze("# 你好 MyGo\n\n这是一个 Markdown 编辑器，支持 2026 年的新特性。")
	// 你好(2) + MyGo(1) + 这是一个(4) + Markdown(1) + 编辑器支持(5) + 2026(1) + 年的新特性(5) = 19
	if st.Words != 19 {
		t.Fatalf("expected 19 words, got %d", st.Words)
	}
	if st.Lines != 3 {
		t.Fatalf("expected 3 lines, got %d", st.Lines)
	}
	if st.Paragraphs != 2 {
		t.Fatalf("expected 2 paragraphs, got %d", st.Paragraphs)
	}
	if st.ReadMin != 1 {
		t.Fatalf("expected 1 min read time, got %d", st.ReadMin)
	}

	stCode := Analyze("正文\n\n```go\nline1()\nline2()\n```\n")
	if stCode.CodeLines != 2 {
		t.Fatalf("expected 2 fenced code lines, got %d", stCode.CodeLines)
	}
}
