package outline

import "testing"

func TestExtractHeadings(t *testing.T) {
	src := "# 一级标题\n\n正文内容\n\n## **二级标题** `code`\n\n```markdown\n# 代码块里的不是标题\n```\n\n### 三级标题 ###\n"
	got := Extract(src)
	if len(got) != 3 {
		t.Fatalf("expected 3 headings, got %d: %+v", len(got), got)
	}
	if got[0].Level != 1 || got[0].Title != "一级标题" || got[0].Line != 0 {
		t.Fatalf("unexpected heading 0: %+v", got[0])
	}
	if got[1].Level != 2 || got[1].Title != "二级标题 code" || got[1].Line != 4 {
		t.Fatalf("unexpected heading 1: %+v", got[1])
	}
	if got[2].Level != 3 || got[2].Title != "三级标题" || got[2].Line != 10 {
		t.Fatalf("unexpected heading 2: %+v", got[2])
	}
}

func TestExtractHTMLHeadingsAndEntities(t *testing.T) {
	src := "<h1 align=\"center\"><b>mdMygo</b> &amp; Guide</h1>\n\n<!--\n<h2>注释里的不是标题</h2>\n-->\n\n## List&lt;string&gt; &amp; <u>Inline</u>\n"
	got := Extract(src)
	if len(got) != 2 {
		t.Fatalf("expected 2 headings (ignoring commented HTML heading), got %d: %+v", len(got), got)
	}
	if got[0].Level != 1 || got[0].Title != "mdMygo & Guide" || got[0].Line != 0 {
		t.Fatalf("unexpected html heading 0: %+v", got[0])
	}
	if got[1].Level != 2 || got[1].Title != "List<string> & Inline" || got[1].Line != 6 {
		t.Fatalf("unexpected md heading with entities 1: %+v", got[1])
	}
}
