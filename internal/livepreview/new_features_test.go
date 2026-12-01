package livepreview

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestFrontmatterAndGitHubAlerts(t *testing.T) {
	src := strings.Join([]string{
		"---",
		"title: 设计文档",
		"tags: [Go, GPU]",
		"date: 2026-11-28",
		"---",
		"",
		"> [!IMPORTANT] 核心原则",
		"> 必须保证零崩溃。",
		"",
		"正文见 [[设计规范|规范文档]] 与脚注[^1]。",
		"",
		"[^1]: 这是脚注完整说明。",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(src)}
	// 光标放在末行，让顶部 Frontmatter 与 Alert、WikiLink、Footnote 全部进入渲染态
	st.Select(st.Buffer.Len(), st.Buffer.Len())

	fields, fmLast, ok := ParseFrontmatter(st.Buffer)
	if !ok || fmLast != 4 || len(fields) != 3 {
		t.Fatalf("ParseFrontmatter unexpected: ok=%v fmLast=%d fields=%+v", ok, fmLast, fields)
	}

	dec := Compute(st, Options{
		UIState:    NewInteractiveState(),
		OnOpenLink: func(string) {},
	})

	hasFM := false
	hasAlert := false
	for _, blk := range dec.Blocks {
		if blk.Label == "YAML Frontmatter 属性卡片" {
			hasFM = true
		}
		if strings.Contains(blk.Label, "GitHub Alert (IMPORTANT)") {
			hasAlert = true
		}
	}
	if !hasFM {
		t.Fatalf("expected Frontmatter block to be emitted")
	}
	if !hasAlert {
		t.Fatalf("expected GitHub Alert (IMPORTANT) block to be emitted")
	}

	hasWikiChip := false
	hasFootnote := false
	for _, rep := range dec.Replacements {
		if strings.Contains(rep.Label, "打开双向链接：设计规范") {
			hasWikiChip = true
		}
		if strings.Contains(rep.Label, "脚注 [1]：这是脚注完整说明。") {
			hasFootnote = true
		}
	}
	if !hasWikiChip {
		t.Fatalf("expected WikiLink chip replacement")
	}
	if !hasFootnote {
		t.Fatalf("expected Footnote badge replacement with definition preview")
	}

	// 验证 LinkTargetAtOffset 识别 [[WikiLink]]
	idx := strings.Index(src, "[[设计规范|规范文档]]")
	target, found := LinkTargetAtOffset(st.Buffer, idx+4)
	if !found || target != "wikilink:设计规范" {
		t.Fatalf("LinkTargetAtOffset failed for WikiLink: found=%v target=%q", found, target)
	}
}

func TestRenderMermaidSVG(t *testing.T) {
	flow := RenderMermaidSVG("graph LR\n  A[开始] --> B{判断}\n  B --> C[结束]", false)
	if !strings.HasPrefix(flow, "<svg ") || !strings.Contains(flow, "开始") || !strings.Contains(flow, "</svg>") {
		t.Fatalf("unexpected flowchart SVG:\n%s", flow)
	}
	pie := RenderMermaidSVG("pie title 占比\n  \"Go\" : 70\n  \"Other\" : 30", true)
	if !strings.HasPrefix(pie, "<svg ") || !strings.Contains(pie, "70.0%") || !strings.Contains(pie, "Other") {
		t.Fatalf("unexpected pie SVG:\n%s", pie)
	}
	seq := RenderMermaidSVG("sequenceDiagram\n  Alice->>Bob: Hello", false)
	if !strings.HasPrefix(seq, "<svg ") || !strings.Contains(seq, "Alice") {
		t.Fatalf("unexpected sequence SVG:\n%s", seq)
	}
}

func TestAlertStaysCardWhenCaretInsideAndTableSoftBreaks(t *testing.T) {
	// Bug 2: 验证长行内代码在表格窄列中自动注入零宽软断点，避免跨列重叠
	broken := insertSoftBreaks(".filter().prefetch_related(User)")
	if !strings.Contains(broken, "\u200B") {
		t.Fatalf("expected zero-width soft breaks in long inline code, got %q", broken)
	}

	// Bug 3: 光标位于 > [!TIP] 行内时，仍然保持 GitHub Alert 卡片渲染（绝不退回 Markdown 源码）
	src := "> [!TIP]\n> 学习收获：通过本次复刻掌握架构。\n\n普通段落。"
	st := &editor.State{Buffer: editor.NewBuffer(src)}
	st.Select(12, 12) // 光标直接落在 [!TIP] 第二行内部
	uiState := NewInteractiveState()
	dec := Compute(st, Options{UIState: uiState})
	foundAlert := false
	for _, blk := range dec.Blocks {
		if blk.Label == "GitHub Alert (TIP)" {
			foundAlert = true
		}
	}
	if !foundAlert {
		t.Fatalf("expected GitHub Alert (TIP) to stay rendered even when caret is inside")
	}

	// Bug 5: 打开数学公式编辑态时初始化可选区的 MathEditor
	uiState.OpenMathEditor(0, `\frac{QK^T}{\sqrt{d_k}}`)
	if uiState.MathEditor == nil || uiState.MathEditor.Buffer.String() != `\frac{QK^T}{\sqrt{d_k}}` {
		t.Fatalf("expected MathEditor initialized with LaTeX source")
	}
	uiState.CloseMathEditor()

	// Bug 1: Mermaid 横向滚动状态持久化与 Reset 清理
	ms := uiState.EnsureMermaidScroll(3)
	ms.X = 120
	if uiState.EnsureMermaidScroll(3).X != 120 {
		t.Fatalf("expected persisted Mermaid scroll X=120")
	}
	uiState.Reset()
	if uiState.EnsureMermaidScroll(3).X != 0 {
		t.Fatalf("expected Mermaid scroll reset to 0")
	}
}

func TestFindMatchHighlightsInsideTableAndAlertSpans(t *testing.T) {
	// 验证 buildInlineRichSpans 按 FindMatches 拆分并高亮命中文本（覆盖表格单元格与引用/Alert 卡片）
	raw := "调用 `select(User)` 查询用户"
	idx := strings.Index(raw, "User")
	spans, _ := buildInlineRichSpans(raw, inlineRichOpts{
		FontSize:    14,
		FindMatches: []FindMatch{{Start: idx, End: idx + 4, Active: true}},
	})
	foundOrange := false
	for _, sp := range spans {
		if sp.Text == "User" && sp.Background.A > 0 {
			foundOrange = true
		}
	}
	if !foundOrange {
		t.Fatalf("expected highlighted span for 'User', got spans=%+v", spans)
	}

	// 验证 locateTableCellSpan 精准计算单元格偏移
	rowLine := "| 维度 | `SQLAlchemy` | 描述 |"
	cs, ce, ok := locateTableCellSpan(rowLine, 1)
	if !ok || rowLine[cs:ce] != "`SQLAlchemy`" {
		t.Fatalf("locateTableCellSpan mismatch: ok=%v got=%q", ok, rowLine[cs:ce])
	}
}
