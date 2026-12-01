package mathfmt

import (
	"strings"
	"testing"
)

func TestFormatInlineCommonExpressions(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`E = mc^2`, "E = mc²"},
		{`x_i + y_j`, "xᵢ + yⱼ"},
		{`\alpha + \beta = \gamma`, "α + β = γ"},
		{`\frac{1}{2}`, "½"},
		{`\sqrt{a^2 + b^2}`, "√(a² + b²)"},
		{`x \in \mathbb{R}`, "x ∈ ℝ"},
		{`\sum_{i=1}^{n} i`, "∑ᵢ₌₁ⁿ i"},
	}
	for _, tc := range cases {
		got := FormatInline(tc.in)
		if got != tc.want {
			t.Errorf("FormatInline(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseBlockLongODEWithUnderbrace(t *testing.T) {
	raw := `\frac{ds}{dt} = \underbrace{r s \left(1 - \frac{s}{K}\right)}_{\text{内生清醒恢复项 (Logistic 增长)}} - \underbrace{c(t) \cdot \frac{s^2}{s^2 + h^2}}_{\text{非线性睡眠抑制项 (Hill 饱和开关)}}
\frac{dc}{dt} = m \implies c(t) = m \cdot t + c_0`

	blk := ParseBlock(raw)
	if len(blk.Lines) != 2 {
		t.Fatalf("expected 2 equation lines, got %d", len(blk.Lines))
	}

	braces := 0
	for _, n := range blk.Lines[0].Nodes {
		if n.Kind == NodeBrace {
			braces++
			if len(n.Body) == 0 || len(n.Label) == 0 {
				t.Fatalf("expected underbrace with both Body and Label, got %+v", n)
			}
		}
		if n.Kind == NodeText && strings.Contains(n.Text, "underbrace") {
			t.Fatalf("raw command name 'underbrace' should never leak into text nodes")
		}
	}
	if braces != 2 {
		t.Fatalf("expected 2 underbrace nodes on line 1, got %d", braces)
	}
}

func TestParseStructuredDisplayMath(t *testing.T) {
	nodes := Parse(`\frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`)
	if len(nodes) != 1 || nodes[0].Kind != NodeFrac {
		t.Fatalf("expected single top-level NodeFrac, got %+v", nodes)
	}
	hasSqrt := false
	for _, n := range nodes[0].Num {
		if n.Kind == NodeSqrt {
			hasSqrt = true
		}
	}
	if !hasSqrt {
		t.Fatalf("expected NodeSqrt inside fraction numerator: %+v", nodes[0].Num)
	}

	// 大型算子上下限
	sumNodes := Parse(`\sum_{i=1}^{n} x_i`)
	if len(sumNodes) == 0 || sumNodes[0].Kind != NodeBigOp || sumNodes[0].OpText != "∑" {
		t.Fatalf("expected NodeBigOp sum, got %+v", sumNodes)
	}
	if len(sumNodes[0].Sub) == 0 || len(sumNodes[0].Sup) == 0 {
		t.Fatalf("expected both Sub and Sup on sum operator, got %+v", sumNodes[0])
	}

	// 验证畸形输入不崩溃
	_ = Parse(`\frac{\sqrt{`)
	if s := FormatInline(`\unknowncmd + 1`); !strings.Contains(s, "1") {
		t.Fatalf("unexpected fallback output: %q", s)
	}
}

func TestMatricesAndInlineAccents(t *testing.T) {
	// 1. LaTeX 矩阵环境（bmatrix / pmatrix / vmatrix）不得把 beginbmatrix 当普通英文输出
	blk := ParseBlock(`A = \begin{bmatrix} 1 & 2 \\ 3 & 4 \end{bmatrix} + \begin{pmatrix} x \\ y \end{pmatrix}`)
	if len(blk.Lines) != 1 {
		t.Fatalf("expected 1 equation line containing 2 matrices, got %d lines", len(blk.Lines))
	}
	matrices := 0
	for _, n := range blk.Lines[0].Nodes {
		if n.Kind == NodeText && strings.Contains(n.Text, "begin") {
			t.Fatalf("raw 'begin' leaked into matrix node: %+v", n)
		}
		if n.Kind == NodeMatrix {
			matrices++
			if len(n.MatrixRows) != 2 {
				t.Fatalf("expected 2 matrix rows, got %d", len(n.MatrixRows))
			}
		}
	}
	if matrices != 2 {
		t.Fatalf("expected 2 NodeMatrix nodes, got %d", matrices)
	}
	if inl := FormatInline(`\begin{bmatrix} 1 & 2 \\ 3 & 4 \end{bmatrix}`); inl != "[1, 2; 3, 4]" {
		t.Fatalf("unexpected inline matrix format: %q", inl)
	}

	// 2. 行内修饰符：\underline 补全、多字母 \overline{AB} 全覆盖、多字母 \vec{AB} 清晰包裹
	if got := FormatInline(`\overline{AB}`); got != "A\u0305B\u0305" {
		t.Fatalf("expected overline on every letter of AB, got %q", got)
	}
	if got := FormatInline(`\underline{xy}`); got != "x\u0332y\u0332" {
		t.Fatalf("expected underline on every letter of xy, got %q", got)
	}
	if got := FormatInline(`\vec{AB}`); got != "→(AB)" {
		t.Fatalf("expected multi-letter vec to render as →(AB), got %q", got)
	}
	if got := FormatInline(`\vec{v}`); got != "v\u20D7" {
		t.Fatalf("expected single-letter vec to keep combining arrow, got %q", got)
	}
}
