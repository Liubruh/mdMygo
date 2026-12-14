package mathfmt

import (
	"html"
	"strings"
	"unicode"
)

// ToMathML 将 LaTeX 数学公式转为标准 MathML Core 标记，
// 用于自包含单文件 HTML / PDF 导出，零外部 CDN 或 JS 依赖，所有现代浏览器（含 Edge 无头打印）原生高质量渲染。
func ToMathML(latex string, display bool) string {
	var sb strings.Builder
	if display {
		sb.WriteString(`<math xmlns="http://www.w3.org/1998/Math/MathML" display="block">`)
		blk := ParseBlock(latex)
		if len(blk.Lines) == 1 && !blk.IsCases {
			writeMathMLNodes(&sb, blk.Lines[0].Nodes)
		} else {
			if blk.IsCases {
				sb.WriteString(`<mrow><mo stretchy="true">{</mo>`)
			}
			sb.WriteString(`<mtable columnalign="left">`)
			for _, ln := range blk.Lines {
				sb.WriteString(`<mtr><mtd>`)
				writeMathMLNodes(&sb, ln.Nodes)
				sb.WriteString(`</mtd></mtr>`)
			}
			sb.WriteString(`</mtable>`)
			if blk.IsCases {
				sb.WriteString(`</mrow>`)
			}
		}
		sb.WriteString(`</math>`)
		return sb.String()
	}

	sb.WriteString(`<math xmlns="http://www.w3.org/1998/Math/MathML">`)
	writeMathMLNodes(&sb, Parse(latex))
	sb.WriteString(`</math>`)
	return sb.String()
}

func writeMathMLNodes(sb *strings.Builder, nodes []Node) {
	if len(nodes) > 1 {
		sb.WriteString(`<mrow>`)
	}
	for _, n := range nodes {
		writeMathMLNode(sb, n)
	}
	if len(nodes) > 1 {
		sb.WriteString(`</mrow>`)
	}
}

func writeMathMLNode(sb *strings.Builder, n Node) {
	switch n.Kind {
	case NodeProse:
		sb.WriteString(`<mtext>`)
		sb.WriteString(html.EscapeString(n.Text))
		sb.WriteString(`</mtext>`)

	case NodeText:
		txt := strings.TrimSpace(n.Text)
		if txt == "" {
			if n.Text != "" {
				sb.WriteString(`<mspace width="0.25em"/>`)
			}
			return
		}
		allDigits := true
		for _, r := range txt {
			if !unicode.IsDigit(r) && r != '.' {
				allDigits = false
				break
			}
		}
		if allDigits {
			sb.WriteString(`<mn>`)
			sb.WriteString(html.EscapeString(txt))
			sb.WriteString(`</mn>`)
			return
		}
		allLetters := true
		for _, r := range txt {
			if !unicode.IsLetter(r) {
				allLetters = false
				break
			}
		}
		if allLetters && n.Italic {
			if n.Bold {
				sb.WriteString(`<mi mathvariant="bold-italic">`)
			} else {
				sb.WriteString(`<mi>`)
			}
			sb.WriteString(html.EscapeString(txt))
			sb.WriteString(`</mi>`)
			return
		}
		if allLetters {
			if n.Bold {
				sb.WriteString(`<mi mathvariant="bold">`)
			} else {
				sb.WriteString(`<mi mathvariant="normal">`)
			}
			sb.WriteString(html.EscapeString(txt))
			sb.WriteString(`</mi>`)
			return
		}
		sb.WriteString(`<mo>`)
		sb.WriteString(html.EscapeString(txt))
		sb.WriteString(`</mo>`)

	case NodeFrac:
		sb.WriteString(`<mfrac>`)
		writeMathMLGroup(sb, n.Num)
		writeMathMLGroup(sb, n.Den)
		sb.WriteString(`</mfrac>`)

	case NodeSqrt:
		if len(n.Index) > 0 {
			sb.WriteString(`<mroot>`)
			writeMathMLGroup(sb, n.Body)
			writeMathMLGroup(sb, n.Index)
			sb.WriteString(`</mroot>`)
		} else {
			sb.WriteString(`<msqrt>`)
			writeMathMLNodes(sb, n.Body)
			sb.WriteString(`</msqrt>`)
		}

	case NodeScript:
		hasSub := len(n.Sub) > 0
		hasSup := len(n.Sup) > 0
		switch {
		case hasSub && hasSup:
			sb.WriteString(`<msubsup>`)
			writeMathMLGroup(sb, n.Base)
			writeMathMLGroup(sb, n.Sub)
			writeMathMLGroup(sb, n.Sup)
			sb.WriteString(`</msubsup>`)
		case hasSub:
			sb.WriteString(`<msub>`)
			writeMathMLGroup(sb, n.Base)
			writeMathMLGroup(sb, n.Sub)
			sb.WriteString(`</msub>`)
		case hasSup:
			sb.WriteString(`<msup>`)
			writeMathMLGroup(sb, n.Base)
			writeMathMLGroup(sb, n.Sup)
			sb.WriteString(`</msup>`)
		default:
			writeMathMLNodes(sb, n.Base)
		}

	case NodeBigOp:
		hasSub := len(n.Sub) > 0
		hasSup := len(n.Sup) > 0
		op := `<mo largeop="true">` + html.EscapeString(n.OpText) + `</mo>`
		switch {
		case hasSub && hasSup:
			sb.WriteString(`<munderover>`)
			sb.WriteString(op)
			writeMathMLGroup(sb, n.Sub)
			writeMathMLGroup(sb, n.Sup)
			sb.WriteString(`</munderover>`)
		case hasSub:
			sb.WriteString(`<munder>`)
			sb.WriteString(op)
			writeMathMLGroup(sb, n.Sub)
			sb.WriteString(`</munder>`)
		case hasSup:
			sb.WriteString(`<mover>`)
			sb.WriteString(op)
			writeMathMLGroup(sb, n.Sup)
			sb.WriteString(`</mover>`)
		default:
			sb.WriteString(op)
		}

	case NodeBrace:
		if n.Over {
			sb.WriteString(`<mover><mover accent="true">`)
			writeMathMLGroup(sb, n.Body)
			sb.WriteString(`<mo stretchy="true">&#x23DE;</mo></mover>`)
			writeMathMLGroup(sb, n.Label)
			sb.WriteString(`</mover>`)
		} else {
			sb.WriteString(`<munder><munder accentunder="true">`)
			writeMathMLGroup(sb, n.Body)
			sb.WriteString(`<mo stretchy="true">&#x23DF;</mo></munder>`)
			writeMathMLGroup(sb, n.Label)
			sb.WriteString(`</munder>`)
		}

	case NodeAccent:
		if n.AccentSym == "underline" {
			sb.WriteString(`<munder accentunder="true">`)
			writeMathMLGroup(sb, n.Body)
			sb.WriteString(`<mo stretchy="true">&#xAF;</mo></munder>`)
			return
		}
		mark := "&#x00AF;"
		switch n.AccentSym {
		case "hat":
			mark = "^"
		case "vec":
			mark = "&#x2192;"
		case "tilde":
			mark = "~"
		case "dot":
			mark = "&#x02D9;"
		case "ddot":
			mark = "&#x00A8;"
		}
		sb.WriteString(`<mover accent="true">`)
		writeMathMLGroup(sb, n.Body)
		sb.WriteString(`<mo stretchy="true">` + mark + `</mo></mover>`)

	case NodeMatrix:
		sb.WriteString(`<mrow>`)
		if n.MatrixDelim[0] != "" {
			sb.WriteString(`<mo stretchy="true">` + html.EscapeString(n.MatrixDelim[0]) + `</mo>`)
		}
		sb.WriteString(`<mtable>`)
		for _, row := range n.MatrixRows {
			sb.WriteString(`<mtr>`)
			for _, cell := range row {
				sb.WriteString(`<mtd>`)
				writeMathMLNodes(sb, cell)
				sb.WriteString(`</mtd>`)
			}
			sb.WriteString(`</mtr>`)
		}
		sb.WriteString(`</mtable>`)
		if n.MatrixDelim[1] != "" {
			sb.WriteString(`<mo stretchy="true">` + html.EscapeString(n.MatrixDelim[1]) + `</mo>`)
		}
		sb.WriteString(`</mrow>`)

	case NodeDelim:
		sb.WriteString(`<mrow>`)
		if n.Delim[0] != "" {
			sb.WriteString(`<mo stretchy="true">` + html.EscapeString(n.Delim[0]) + `</mo>`)
		}
		writeMathMLNodes(sb, n.Body)
		if n.Delim[1] != "" {
			sb.WriteString(`<mo stretchy="true">` + html.EscapeString(n.Delim[1]) + `</mo>`)
		}
		sb.WriteString(`</mrow>`)
	}
}

func writeMathMLGroup(sb *strings.Builder, nodes []Node) {
	if len(nodes) == 0 {
		sb.WriteString(`<mrow></mrow>`)
		return
	}
	if len(nodes) == 1 {
		writeMathMLNode(sb, nodes[0])
		return
	}
	sb.WriteString(`<mrow>`)
	for _, n := range nodes {
		writeMathMLNode(sb, n)
	}
	sb.WriteString(`</mrow>`)
}
