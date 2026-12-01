package livepreview

import (
	"testing"

	"github.com/Liubruh/mdMygo/internal/outline"

	"github.com/egoist/mygo/ui/editor"
)

func TestParseInlineMarkdownSegs(t *testing.T) {
	segs := parseInlineMarkdownSegs("环境 `.venv-py38` 与 **`boldCode`** 及 [跳转](#sec-1)")
	var sawCode, sawBoldCode, sawLink bool
	for _, s := range segs {
		if s.kind == mdSpanCode && s.text == ".venv-py38" {
			sawCode = true
		}
		if s.kind == mdSpanCode && s.text == "boldCode" && s.bold {
			sawBoldCode = true
		}
		if s.kind == mdSpanLink && s.text == "跳转" && s.url == "#sec-1" {
			sawLink = true
		}
	}
	if !sawCode || !sawBoldCode || !sawLink {
		t.Fatalf("unexpected parsed inline segs: %+v", segs)
	}
}

func TestParseMermaidDiagrams(t *testing.T) {
	flow := ParseMermaid("flowchart TD\n  A[Start] --> B{Decision}\n  B -->|Yes| C([Done])\n  B -.-> D[(DB)]\n")
	if flow.Kind != MermaidFlowchart || len(flow.Nodes) != 4 || len(flow.Edges) != 3 {
		t.Fatalf("flowchart parse failed: kind=%v nodes=%d edges=%d", flow.Kind, len(flow.Nodes), len(flow.Edges))
	}
	if flow.CanvasW <= 0 || flow.CanvasH <= 0 {
		t.Fatalf("expected non-zero flowchart canvas size, got %vx%v", flow.CanvasW, flow.CanvasH)
	}

	seq := ParseMermaid("sequenceDiagram\n  participant U as 用户\n  participant S as 服务端\n  U->>S: 登录请求\n  S-->>U: 返回 JWT\n")
	if seq.Kind != MermaidSequence || len(seq.Actors) != 2 || len(seq.Messages) != 2 {
		t.Fatalf("sequence parse failed: %+v", seq)
	}

	pie := ParseMermaid("pie title 分布\n  \"Go\" : 60\n  \"Rust\" : 40\n")
	if pie.Kind != MermaidPie || len(pie.Slices) != 2 || pie.Title != "分布" {
		t.Fatalf("pie parse failed: %+v", pie)
	}
}

func TestBlockquoteAndMermaidComputeBlocks(t *testing.T) {
	src := "# 标题\n\n> 第一行很长的引用说明，包含 **粗体** 和 `code`。\n> 第二行继续引用。\n\n```mermaid\nflowchart LR\n  A[输入] --> B[输出]\n```\n"
	buf := editor.NewBuffer(src)
	st := &editor.State{Buffer: buf}
	st.Select(0, 0) // 光标在首行，远离引用与 Mermaid

	dec := Compute(st, Options{BaseFontSize: 15, UIState: NewInteractiveState()})
	var hasQuote, hasMermaid bool
	for _, blk := range dec.Blocks {
		if blk.Label == "引用块" {
			hasQuote = true
		}
		if blk.Label == "Mermaid 图表" {
			hasMermaid = true
		}
	}
	if !hasQuote {
		t.Fatalf("expected blockquote block for multi-line quote")
	}
	if !hasMermaid {
		t.Fatalf("expected Mermaid block for ```mermaid fence")
	}
}

func TestLinkTargetAtOffsetAndOutlineMatchAnchor(t *testing.T) {
	src := "- [三、 模块二：鉴权依赖注入与安全体系 (Auth & Security)](#三-模块二鉴权依赖注入与安全体系-auth--security)\n\n## 三、 模块二：鉴权依赖注入与安全体系 (Auth & Security)\n"
	buf := editor.NewBuffer(src)
	target, ok := LinkTargetAtOffset(buf, 12)
	if !ok || target != "#三-模块二鉴权依赖注入与安全体系-auth--security" {
		t.Fatalf("LinkTargetAtOffset got (%q, %v)", target, ok)
	}

	headings := outline.Extract(src)
	h, matched := outline.MatchAnchor(headings, target)
	if !matched || h.Line != 2 {
		t.Fatalf("MatchAnchor failed: headings=%+v target=%q matched=%v h=%+v", headings, target, matched, h)
	}
}
