// Package mathfmt 提供纯 Go、零依赖的 LaTeX 数学公式解析与排版格式化引擎：
//   - FormatInline：将行内 $...$ 公式转为高可读性的 Unicode 数学符号；
//   - SplitLines：识别多行公式（\\ 与换行、\begin{aligned}/\begin{cases} 等环境）；
//   - Parse：将公式解析为结构化 AST（分式 \frac、根号 \sqrt、大型算子 \sum/\int、
//     上下括号标注 \underbrace/\overbrace、文本模式 \text/\textbf、上下标与修饰符），
//     供 livepreview 的原生 GPU 管线零乱码渲染。
package mathfmt

import (
	"strings"
	"unicode"
)

// NodeKind 表示数学公式抽象语法树节点类型。
type NodeKind uint8

const (
	NodeText   NodeKind = iota // 普通数学符号或变量
	NodeProse                  // \text{...} / \textbf{...} 自然语言正文（中文/英文正体）
	NodeFrac                   // 竖直分式 \frac{Num}{Den}
	NodeSqrt                   // 根号 \sqrt[Index]{Body}
	NodeScript                 // 上下标 Base^{Sup}_{Sub}
	NodeBigOp                  // 大型算子（\sum / \prod / \int / \lim）及其上下限
	NodeBrace                  // 上/下大括号标注 \underbrace{Body}_{Label} / \overbrace{Body}^{Label}
	NodeAccent                 // 上下装饰线 \overline / \underline / \hat / \vec / \bar / \tilde
	NodeMatrix                 // 矩阵环境 \begin{matrix|pmatrix|bmatrix|Bmatrix|vmatrix|Vmatrix|smallmatrix}
	NodeDelim                  // 自适应伸缩定界符 \left<open>...\right<close>
)

// Node 是数学公式结构化节点。
type Node struct {
	Kind        NodeKind
	Text        string
	Italic      bool       // 变量字母采用数学斜体
	Bold        bool       // \textbf / \mathbf 加粗
	Num         []Node     // NodeFrac 分子
	Den         []Node     // NodeFrac 分母
	Index       []Node     // NodeSqrt 根次（可选）
	Body        []Node     // NodeSqrt / NodeBrace / NodeAccent / NodeDelim 主体
	Base        []Node     // NodeScript 基础项
	Sup         []Node     // NodeScript / NodeBigOp 上标或上限
	Sub         []Node     // NodeScript / NodeBigOp 下标或下限
	Label       []Node     // NodeBrace 括号上方或下方说明文字
	Over        bool       // NodeBrace: true=overbrace, false=underbrace
	OpText      string     // NodeBigOp 符号本体（∑、∏、∫、lim）
	AccentSym   string     // NodeAccent 修饰符（bar / overline / underline / hat / vec / tilde / dot）
	MatrixDelim [2]string  // NodeMatrix 左右括号定界符（如 "[", "]" / "(", ")" / "|", "|"）
	MatrixRows  [][][]Node // NodeMatrix 行 × 列单元格节点
	Delim       [2]string  // NodeDelim 左右定界符
}

// EquationLine 表示块级公式解析后的单行（支持 cases 左大括号标记）。
type EquationLine struct {
	Nodes []Node
}

// ParsedBlock 是整个块级 $$...$$ 公式的解析结果。
type ParsedBlock struct {
	IsCases bool
	Lines   []EquationLine
}

// ParseBlock 解析可能包含多行、\begin{aligned}/\begin{cases} 环境的完整块级公式。
func ParseBlock(raw string) ParsedBlock {
	cleaned := strings.TrimSpace(raw)
	isCases := false

	// 识别并剥离常见 LaTeX 多行环境包裹
	for _, env := range []string{"cases", "dcases"} {
		if strings.Contains(cleaned, `\begin{`+env+`}`) {
			isCases = true
			cleaned = stripEnvironment(cleaned, env)
		}
	}
	for _, env := range []string{
		"aligned", "align", "align*", "gather", "gathered",
		"equation", "equation*", "split", "multline", "multline*",
	} {
		if strings.Contains(cleaned, `\begin{`+env+`}`) {
			cleaned = stripEnvironment(cleaned, env)
		}
	}

	rawLines := splitEquationLines(cleaned)
	lines := make([]EquationLine, 0, len(rawLines))
	for _, rl := range rawLines {
		// 仅将 aligned/cases 中位于矩阵环境外部的列对齐符 & 替换为干净空格，保留矩阵内部 & 作为列分隔符
		rl = replaceTopLevelAlignAmpersands(rl)
		nodes := Parse(rl)
		if len(nodes) > 0 {
			lines = append(lines, EquationLine{Nodes: nodes})
		}
	}
	if len(lines) == 0 {
		lines = append(lines, EquationLine{Nodes: Parse(cleaned)})
	}
	return ParsedBlock{
		IsCases: isCases,
		Lines:   lines,
	}
}

func stripEnvironment(src, env string) string {
	src = strings.ReplaceAll(src, `\begin{`+env+`}`, "")
	src = strings.ReplaceAll(src, `\end{`+env+`}`, "")
	return strings.TrimSpace(src)
}

// splitEquationLines 按 \\ 与顶级换行符拆分多行公式（不会在 {...} 花括号或 \begin{...}...\end{...} 环境内部错误断行）。
func splitEquationLines(src string) []string {
	var lines []string
	var cur strings.Builder
	depth := 0
	envDepth := 0
	for i := 0; i < len(src); i++ {
		if strings.HasPrefix(src[i:], `\begin{`) {
			if endBr := strings.IndexByte(src[i+7:], '}'); endBr >= 0 {
				envDepth++
				tok := src[i : i+7+endBr+1]
				cur.WriteString(tok)
				i += len(tok) - 1
				continue
			}
		}
		if strings.HasPrefix(src[i:], `\end{`) {
			if endBr := strings.IndexByte(src[i+5:], '}'); endBr >= 0 {
				if envDepth > 0 {
					envDepth--
				}
				tok := src[i : i+5+endBr+1]
				cur.WriteString(tok)
				i += len(tok) - 1
				continue
			}
		}
		ch := src[i]
		if ch == '\\' && i+1 < len(src) {
			next := src[i+1]
			if next == '\\' && depth == 0 && envDepth == 0 {
				if s := strings.TrimSpace(cur.String()); s != "" {
					lines = append(lines, s)
				}
				cur.Reset()
				i++
				// 跳过可选行距参数如 \\[4pt]
				if i+1 < len(src) && src[i+1] == '[' {
					for i+1 < len(src) && src[i+1] != ']' {
						i++
					}
					if i+1 < len(src) && src[i+1] == ']' {
						i++
					}
				}
				continue
			}
			cur.WriteByte(ch)
			cur.WriteByte(next)
			i++
			continue
		}
		if ch == '{' {
			depth++
			cur.WriteByte(ch)
			continue
		}
		if ch == '}' {
			if depth > 0 {
				depth--
			}
			cur.WriteByte(ch)
			continue
		}
		if (ch == '\n' || ch == '\r') && depth == 0 && envDepth == 0 {
			if s := strings.TrimSpace(cur.String()); s != "" {
				lines = append(lines, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		lines = append(lines, s)
	}
	return lines
}

// replaceTopLevelAlignAmpersands 仅替换位于 \begin{...}...\end{...} 外部的对齐符 &，避免破坏矩阵列分隔符。
func replaceTopLevelAlignAmpersands(src string) string {
	var sb strings.Builder
	sb.Grow(len(src))
	envDepth := 0
	for i := 0; i < len(src); i++ {
		if strings.HasPrefix(src[i:], `\begin{`) {
			if endBr := strings.IndexByte(src[i+7:], '}'); endBr >= 0 {
				envDepth++
				tok := src[i : i+7+endBr+1]
				sb.WriteString(tok)
				i += len(tok) - 1
				continue
			}
		}
		if strings.HasPrefix(src[i:], `\end{`) {
			if endBr := strings.IndexByte(src[i+5:], '}'); endBr >= 0 {
				if envDepth > 0 {
					envDepth--
				}
				tok := src[i : i+5+endBr+1]
				sb.WriteString(tok)
				i += len(tok) - 1
				continue
			}
		}
		if src[i] == '\\' && i+1 < len(src) {
			sb.WriteByte(src[i])
			sb.WriteByte(src[i+1])
			i++
			continue
		}
		if src[i] == '&' && envDepth == 0 {
			sb.WriteString(` \quad `)
			continue
		}
		sb.WriteByte(src[i])
	}
	return sb.String()
}

// Parse 将单行 LaTeX 公式解析为结构化节点列表。
func Parse(latex string) []Node {
	p := &parser{src: strings.TrimSpace(latex)}
	return p.parseSequence(0)
}

// FormatInline 将行内 LaTeX 数学表达式转为紧凑清晰的 Unicode 数学文本。
func FormatInline(latex string) string {
	nodes := Parse(latex)
	var sb strings.Builder
	renderInlineNodes(&sb, nodes)
	return collapseSpaces(sb.String())
}

func collapseSpaces(s string) string {
	s = strings.TrimSpace(s)
	var out strings.Builder
	out.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		if r == ' ' {
			if !prevSpace {
				out.WriteRune(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		out.WriteRune(r)
	}
	return out.String()
}

func renderInlineNodes(sb *strings.Builder, nodes []Node) {
	for _, n := range nodes {
		switch n.Kind {
		case NodeText, NodeProse:
			sb.WriteString(n.Text)
		case NodeFrac:
			var num, den strings.Builder
			renderInlineNodes(&num, n.Num)
			renderInlineNodes(&den, n.Den)
			ns, ds := collapseSpaces(num.String()), collapseSpaces(den.String())
			if vf, ok := vulgarFraction(ns, ds); ok {
				sb.WriteString(vf)
				continue
			}
			if needsParens(ns) {
				ns = "(" + ns + ")"
			}
			if needsParens(ds) {
				ds = "(" + ds + ")"
			}
			sb.WriteString(ns)
			sb.WriteString("/")
			sb.WriteString(ds)
		case NodeSqrt:
			if len(n.Index) > 0 {
				var idx strings.Builder
				renderInlineNodes(&idx, n.Index)
				sb.WriteString(toSuperscript(collapseSpaces(idx.String())))
			}
			var body strings.Builder
			renderInlineNodes(&body, n.Body)
			bs := collapseSpaces(body.String())
			if len([]rune(bs)) <= 1 {
				sb.WriteString("√")
				sb.WriteString(bs)
			} else {
				sb.WriteString("√(")
				sb.WriteString(bs)
				sb.WriteString(")")
			}
		case NodeScript:
			renderInlineNodes(sb, n.Base)
			if len(n.Sub) > 0 {
				var sub strings.Builder
				renderInlineNodes(&sub, n.Sub)
				sb.WriteString(toSubscript(collapseSpaces(sub.String())))
			}
			if len(n.Sup) > 0 {
				var sup strings.Builder
				renderInlineNodes(&sup, n.Sup)
				sb.WriteString(toSuperscript(collapseSpaces(sup.String())))
			}
		case NodeBigOp:
			sb.WriteString(n.OpText)
			if len(n.Sub) > 0 {
				var sub strings.Builder
				renderInlineNodes(&sub, n.Sub)
				sb.WriteString(toSubscript(collapseSpaces(sub.String())))
			}
			if len(n.Sup) > 0 {
				var sup strings.Builder
				renderInlineNodes(&sup, n.Sup)
				sb.WriteString(toSuperscript(collapseSpaces(sup.String())))
			}
			sb.WriteByte(' ')
		case NodeBrace:
			renderInlineNodes(sb, n.Body)
			if len(n.Label) > 0 {
				sb.WriteString(" [")
				renderInlineNodes(sb, n.Label)
				sb.WriteString("]")
			}
		case NodeAccent:
			var bodyBuf strings.Builder
			renderInlineNodes(&bodyBuf, n.Body)
			body := collapseSpaces(bodyBuf.String())
			runes := []rune(body)
			switch n.AccentSym {
			case "bar", "overline":
				// 对每个非空字符施加组合上划线 U+0305，使 \overline{AB} 横线完整覆盖整个符号串
				for _, r := range runes {
					sb.WriteRune(r)
					if r != ' ' {
						sb.WriteRune('\u0305')
					}
				}
			case "underline":
				// 补全 \underline 行内渲染：对每个非空字符施加组合下划线 U+0332
				for _, r := range runes {
					sb.WriteRune(r)
					if r != ' ' {
						sb.WriteRune('\u0332')
					}
				}
			case "vec":
				if len(runes) <= 1 {
					sb.WriteString(body)
					sb.WriteRune('\u20D7')
				} else {
					// 多字母向量 \vec{AB}：与 \sqrt(...) 一致清晰包裹，避免箭头仅落在末字母 B 上
					sb.WriteString("→(")
					sb.WriteString(body)
					sb.WriteByte(')')
				}
			case "hat":
				sb.WriteString(body)
				sb.WriteRune('\u0302')
			case "tilde":
				sb.WriteString(body)
				sb.WriteRune('\u0303')
			case "dot":
				sb.WriteString(body)
				sb.WriteRune('\u0307')
			case "ddot":
				sb.WriteString(body)
				sb.WriteRune('\u0308')
			default:
				sb.WriteString(body)
			}
		case NodeMatrix:
			sb.WriteString(n.MatrixDelim[0])
			for ri, row := range n.MatrixRows {
				if ri > 0 {
					sb.WriteString("; ")
				}
				for ci, cell := range row {
					if ci > 0 {
						sb.WriteString(", ")
					}
					var cb strings.Builder
					renderInlineNodes(&cb, cell)
					sb.WriteString(collapseSpaces(cb.String()))
				}
			}
			sb.WriteString(n.MatrixDelim[1])

		case NodeDelim:
			sb.WriteString(n.Delim[0])
			renderInlineNodes(sb, n.Body)
			sb.WriteString(n.Delim[1])
		}
	}
}

func needsParens(s string) bool {
	return strings.ContainsAny(s, " +-−×÷=")
}

func vulgarFraction(num, den string) (string, bool) {
	switch num + "/" + den {
	case "1/2":
		return "½", true
	case "1/3":
		return "⅓", true
	case "2/3":
		return "⅔", true
	case "1/4":
		return "¼", true
	case "3/4":
		return "¾", true
	case "1/5":
		return "⅕", true
	case "1/8":
		return "⅛", true
	}
	return "", false
}

// ==================== 递归下降 LaTeX 解析器 ====================

type parser struct {
	src string
	pos int
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

func (p *parser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *parser) skipSpaces() {
	for !p.eof() && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '\n' || p.src[p.pos] == '\r') {
		p.pos++
	}
}

func (p *parser) parseSequence(stop byte) []Node {
	nodes, _, _ := p.parseSequenceUntil(stop, false)
	return nodes
}

func (p *parser) parseSequenceUntil(stop byte, stopRight bool) ([]Node, string, bool) {
	var out []Node
	for !p.eof() {
		ch := p.peek()
		if stop != 0 && ch == stop {
			p.pos++
			break
		}
		if stopRight && ch == '}' {
			// 未闭合的 \left 遇到外层分组 '}' 时提前返回，避免吞掉外层闭合括号
			break
		}
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			p.skipSpaces()
			if len(out) > 0 && out[len(out)-1].Kind == NodeText && !strings.HasSuffix(out[len(out)-1].Text, " ") {
				if !p.eof() && (stop == 0 || p.peek() != stop) && (!stopRight || p.peek() != '}') && p.peek() != '^' && p.peek() != '_' {
					out = append(out, Node{Kind: NodeText, Text: " "})
				}
			}
			continue
		}

		if ch == '^' || ch == '_' {
			p.attachScripts(&out)
			continue
		}

		if stopRight && ch == '\\' {
			if closed, rightDelim := p.tryConsumeRight(); closed {
				if len(out) > 0 && out[len(out)-1].Kind == NodeText && out[len(out)-1].Text == " " {
					out = out[:len(out)-1]
				}
				return out, rightDelim, true
			}
		}

		atom := p.parseAtom()
		if len(atom) > 0 {
			if len(out) > 0 && out[len(out)-1].Kind == NodeText && strings.HasSuffix(out[len(out)-1].Text, " ") &&
				atom[0].Kind == NodeText && strings.HasPrefix(atom[0].Text, " ") {
				out[len(out)-1].Text = strings.TrimRight(out[len(out)-1].Text, " ")
				if out[len(out)-1].Text == "" {
					out = out[:len(out)-1]
				}
			}
			out = append(out, atom...)
			if !p.eof() && (p.peek() == '^' || p.peek() == '_') {
				p.attachScripts(&out)
			}
		}
	}
	return out, "", false
}

func (p *parser) tryConsumeRight() (bool, string) {
	if p.eof() || p.peek() != '\\' {
		return false, ""
	}
	savePos := p.pos
	p.pos++
	var cmd strings.Builder
	for !p.eof() {
		c := p.peek()
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			cmd.WriteByte(c)
			p.pos++
		} else {
			break
		}
	}
	if cmd.String() != "right" {
		p.pos = savePos
		return false, ""
	}
	return true, p.parseDelimiterToken()
}

func (p *parser) parseDelimiterToken() string {
	p.skipSpaces()
	if p.eof() {
		return ""
	}
	switch p.peek() {
	case '.':
		p.pos++
		return ""
	case '(', ')', '[', ']', '|', '/':
		c := p.peek()
		p.pos++
		return string(c)
	case '\\':
		savePos := p.pos
		p.pos++
		if p.eof() {
			p.pos = savePos
			return ""
		}
		switch p.peek() {
		case '{', '}':
			c := p.peek()
			p.pos++
			return string(c)
		case '|':
			p.pos++
			return "‖"
		}
		var cmd strings.Builder
		for !p.eof() {
			c := p.peek()
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
				cmd.WriteByte(c)
				p.pos++
			} else {
				break
			}
		}
		switch cmd.String() {
		case "lvert", "rvert", "vert":
			return "|"
		case "lVert", "rVert", "Vert":
			return "‖"
		case "lbrace":
			return "{"
		case "rbrace":
			return "}"
		case "lbrack":
			return "["
		case "rbrack":
			return "]"
		case "langle":
			return "⟨"
		case "rangle":
			return "⟩"
		case "lfloor":
			return "⌊"
		case "rfloor":
			return "⌋"
		case "lceil":
			return "⌈"
		case "rceil":
			return "⌉"
		case "backslash":
			return "\\"
		default:
			p.pos = savePos
			return ""
		}
	default:
		return ""
	}
}

func (p *parser) attachScripts(out *[]Node) {
	var sup, sub []Node
	for !p.eof() {
		p.skipSpaces()
		if p.eof() {
			break
		}
		ch := p.peek()
		if ch == '^' && sup == nil {
			p.pos++
			p.skipSpaces()
			sup = p.parseGroupOrAtom()
		} else if ch == '_' && sub == nil {
			p.pos++
			p.skipSpaces()
			sub = p.parseGroupOrAtom()
		} else {
			break
		}
	}
	if len(sup) == 0 && len(sub) == 0 {
		return
	}
	if len(*out) > 0 {
		last := &(*out)[len(*out)-1]
		if last.Kind == NodeBigOp {
			if len(sup) > 0 {
				last.Sup = sup
			}
			if len(sub) > 0 {
				last.Sub = sub
			}
			return
		}
		if last.Kind == NodeBrace {
			if last.Over && len(sup) > 0 {
				last.Label = sup
				return
			}
			if !last.Over && len(sub) > 0 {
				last.Label = sub
				return
			}
		}
	}
	var base []Node
	if len(*out) > 0 {
		base = []Node{(*out)[len(*out)-1]}
		*out = (*out)[:len(*out)-1]
	}
	*out = append(*out, Node{
		Kind: NodeScript,
		Base: base,
		Sup:  sup,
		Sub:  sub,
	})
}

func (p *parser) parseGroupOrAtom() []Node {
	p.skipSpaces()
	if p.eof() {
		return nil
	}
	if p.peek() == '{' {
		p.pos++
		return p.parseSequence('}')
	}
	return p.parseAtom()
}

// readRawBraceGroup 按文本模式读取 {...} 原文（供 \text / \textbf / \textrm 使用，避免中文与标点被数学化拆分）。
func (p *parser) readRawBraceGroup() string {
	p.skipSpaces()
	if p.eof() {
		return ""
	}
	if p.peek() != '{' {
		r, sz := decodeFirstRune(p.src[p.pos:])
		p.pos += sz
		return string(r)
	}
	p.pos++ // skip '{'
	depth := 1
	var sb strings.Builder
	for !p.eof() && depth > 0 {
		ch := p.peek()
		if ch == '\\' && p.pos+1 < len(p.src) {
			next := p.src[p.pos+1]
			// 处理 \text 内部常见转义与嵌套样式命令
			switch next {
			case '{', '}', '%', '_', '&', '#', '$', ' ':
				sb.WriteByte(next)
				p.pos += 2
				continue
			case ',', ';':
				sb.WriteByte(' ')
				p.pos += 2
				continue
			}
			// 检查是否是嵌套样式命令如 \textbf{...}
			p.pos++
			cmdStart := p.pos
			for !p.eof() && isASCIILetter(p.peek()) {
				p.pos++
			}
			cmd := p.src[cmdStart:p.pos]
			if sym, ok := latexSymbols[cmd]; ok {
				sb.WriteString(strings.TrimSpace(sym))
			} else if cmd == "textbf" || cmd == "textit" || cmd == "text" || cmd == "mathrm" {
				sb.WriteString(p.readRawBraceGroup())
			}
			continue
		}
		if ch == '{' {
			depth++
			p.pos++
			continue
		}
		if ch == '}' {
			depth--
			p.pos++
			continue
		}
		sb.WriteByte(ch)
		p.pos++
	}
	// 清理偶见的 Markdown 残留星号强调（如 **中文**）
	text := strings.TrimSpace(sb.String())
	text = strings.ReplaceAll(text, "**", "")
	return text
}

func (p *parser) parseAtom() []Node {
	if p.eof() {
		return nil
	}
	ch := p.peek()
	if ch == '{' {
		p.pos++
		return p.parseSequence('}')
	}
	if ch == '\\' {
		return p.parseCommand()
	}

	switch ch {
	case '-':
		p.pos++
		return []Node{{Kind: NodeText, Text: " − "}}
	case '+':
		p.pos++
		return []Node{{Kind: NodeText, Text: " + "}}
	case '=':
		p.pos++
		return []Node{{Kind: NodeText, Text: " = "}}
	case '<':
		p.pos++
		return []Node{{Kind: NodeText, Text: " < "}}
	case '>':
		p.pos++
		return []Node{{Kind: NodeText, Text: " > "}}
	case ',':
		p.pos++
		return []Node{{Kind: NodeText, Text: ", "}}
	case ';':
		p.pos++
		return []Node{{Kind: NodeText, Text: "; "}}
	}

	r, size := decodeFirstRune(p.src[p.pos:])
	p.pos += size
	// 非 ASCII 字符（如中文）按正文正体输出，ASCII 字母按数学斜体变量输出
	if r > 127 {
		return []Node{{Kind: NodeProse, Text: string(r)}}
	}
	isVar := unicode.IsLetter(r)
	return []Node{{Kind: NodeText, Text: string(r), Italic: isVar}}
}

func (p *parser) parseCommand() []Node {
	p.pos++ // skip '\'
	if p.eof() {
		return nil
	}
	ch := p.peek()
	if !isASCIILetter(ch) {
		p.pos++
		switch ch {
		case ',', ';', ':':
			return []Node{{Kind: NodeText, Text: " "}}
		case ' ':
			return []Node{{Kind: NodeText, Text: " "}}
		case '!':
			return nil
		case '{', '}', '%', '_', '&', '#', '$':
			return []Node{{Kind: NodeText, Text: string(ch)}}
		case '|':
			return []Node{{Kind: NodeText, Text: "‖"}}
		case '\\':
			return []Node{{Kind: NodeText, Text: "  "}}
		default:
			return []Node{{Kind: NodeText, Text: string(ch)}}
		}
	}

	start := p.pos
	for !p.eof() && isASCIILetter(p.peek()) {
		p.pos++
	}
	cmd := p.src[start:p.pos]

	switch cmd {
	case "begin":
		return p.parseBeginEnvironment()
	case "end":
		_ = p.readRawBraceGroup()
		return nil
	case "frac", "dfrac", "tfrac", "cfrac":
		num := p.parseGroupOrAtom()
		den := p.parseGroupOrAtom()
		return []Node{{Kind: NodeFrac, Num: num, Den: den}}

	case "sqrt":
		p.skipSpaces()
		var idx []Node
		if !p.eof() && p.peek() == '[' {
			p.pos++
			idx = p.parseSequence(']')
		}
		body := p.parseGroupOrAtom()
		return []Node{{Kind: NodeSqrt, Index: idx, Body: body}}

	case "underbrace":
		body := p.parseGroupOrAtom()
		return []Node{{Kind: NodeBrace, Over: false, Body: body}}

	case "overbrace":
		body := p.parseGroupOrAtom()
		return []Node{{Kind: NodeBrace, Over: true, Body: body}}

	case "overline", "underline", "hat", "widehat", "bar", "vec", "tilde", "widetilde", "dot", "ddot":
		body := p.parseGroupOrAtom()
		sym := cmd
		if sym == "widehat" {
			sym = "hat"
		} else if sym == "widetilde" {
			sym = "tilde"
		}
		return []Node{{Kind: NodeAccent, AccentSym: sym, Body: body}}

	case "text", "textrm", "textsf", "texttt", "mbox", "hbox":
		txt := p.readRawBraceGroup()
		if txt == "" {
			return nil
		}
		return []Node{{Kind: NodeProse, Text: txt}}
	}
	return p.parseRemainingCommand(cmd)
}

func (p *parser) parseBeginEnvironment() []Node {
	env := strings.TrimSpace(p.readRawBraceGroup())
	if env == "" {
		return nil
	}
	endMarker := `\end{` + env + `}`
	beginMarker := `\begin{` + env + `}`
	startPos := p.pos
	depth := 1
	endPos := -1
	for i := p.pos; i < len(p.src); {
		if strings.HasPrefix(p.src[i:], beginMarker) {
			depth++
			i += len(beginMarker)
			continue
		}
		if strings.HasPrefix(p.src[i:], endMarker) {
			depth--
			if depth == 0 {
				endPos = i
				p.pos = i + len(endMarker)
				break
			}
			i += len(endMarker)
			continue
		}
		i++
	}
	var body string
	if endPos >= 0 {
		body = strings.TrimSpace(p.src[startPos:endPos])
	} else {
		body = strings.TrimSpace(p.src[startPos:])
		p.pos = len(p.src)
	}

	var delim [2]string
	isMatrix := true
	switch env {
	case "matrix", "smallmatrix":
		delim = [2]string{"", ""}
	case "pmatrix":
		delim = [2]string{"(", ")"}
	case "bmatrix":
		delim = [2]string{"[", "]"}
	case "Bmatrix":
		delim = [2]string{"{", "}"}
	case "vmatrix":
		delim = [2]string{"|", "|"}
	case "Vmatrix":
		delim = [2]string{"‖", "‖"}
	default:
		isMatrix = false
	}
	if !isMatrix {
		// 非矩阵环境回退解析其内部表达式，绝不输出裸的 "begin..." 英文串
		return Parse(body)
	}

	rowStrs := splitEquationLines(body)
	rows := make([][][]Node, 0, len(rowStrs))
	for _, rs := range rowStrs {
		colStrs := splitMatrixColumns(rs)
		rowCells := make([][]Node, 0, len(colStrs))
		for _, cs := range colStrs {
			rowCells = append(rowCells, Parse(strings.TrimSpace(cs)))
		}
		if len(rowCells) > 0 {
			rows = append(rows, rowCells)
		}
	}
	return []Node{{
		Kind:        NodeMatrix,
		MatrixDelim: delim,
		MatrixRows:  rows,
	}}
}

func splitMatrixColumns(row string) []string {
	var cols []string
	var cur strings.Builder
	depth := 0
	envDepth := 0
	for i := 0; i < len(row); i++ {
		if strings.HasPrefix(row[i:], `\begin{`) {
			if endBr := strings.IndexByte(row[i+7:], '}'); endBr >= 0 {
				envDepth++
				tok := row[i : i+7+endBr+1]
				cur.WriteString(tok)
				i += len(tok) - 1
				continue
			}
		}
		if strings.HasPrefix(row[i:], `\end{`) {
			if endBr := strings.IndexByte(row[i+5:], '}'); endBr >= 0 {
				if envDepth > 0 {
					envDepth--
				}
				tok := row[i : i+5+endBr+1]
				cur.WriteString(tok)
				i += len(tok) - 1
				continue
			}
		}
		ch := row[i]
		if ch == '\\' && i+1 < len(row) {
			cur.WriteByte(ch)
			cur.WriteByte(row[i+1])
			i++
			continue
		}
		if ch == '{' {
			depth++
			cur.WriteByte(ch)
			continue
		}
		if ch == '}' {
			if depth > 0 {
				depth--
			}
			cur.WriteByte(ch)
			continue
		}
		if ch == '&' && depth == 0 && envDepth == 0 {
			cols = append(cols, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	cols = append(cols, cur.String())
	return cols
}

func (p *parser) parseRemainingCommand(cmd string) []Node {
	switch cmd {

	case "textbf":
		txt := p.readRawBraceGroup()
		if txt == "" {
			return nil
		}
		return []Node{{Kind: NodeProse, Text: txt, Bold: true}}

	case "textit":
		txt := p.readRawBraceGroup()
		if txt == "" {
			return nil
		}
		return []Node{{Kind: NodeProse, Text: txt, Italic: true}}

	case "mathrm", "operatorname", "rm", "sf", "tt":
		nodes := p.parseGroupOrAtom()
		for i := range nodes {
			nodes[i].Italic = false
		}
		return nodes

	case "mathbf", "boldsymbol", "bm", "bf":
		nodes := p.parseGroupOrAtom()
		for i := range nodes {
			nodes[i].Bold = true
			nodes[i].Italic = false
		}
		return nodes

	case "mathbb":
		nodes := p.parseGroupOrAtom()
		var sb strings.Builder
		renderInlineNodes(&sb, nodes)
		return []Node{{Kind: NodeText, Text: toBlackboardBold(strings.TrimSpace(sb.String()))}}

	case "mathcal", "mathscr", "mathfrak":
		return p.parseGroupOrAtom()

	case "color", "textcolor":
		_ = p.readRawBraceGroup() // 忽略颜色名参数
		if cmd == "textcolor" {
			return p.parseGroupOrAtom()
		}
		return nil

	case "left":
		openDelim := p.parseDelimiterToken()
		body, closeDelim, ok := p.parseSequenceUntil(0, true)
		if !ok {
			var out []Node
			if openDelim != "" {
				out = append(out, Node{Kind: NodeText, Text: openDelim})
			}
			out = append(out, body...)
			return out
		}
		return []Node{{
			Kind:  NodeDelim,
			Delim: [2]string{openDelim, closeDelim},
			Body:  body,
		}}

	case "right":
		closeDelim := p.parseDelimiterToken()
		if closeDelim == "" {
			return nil
		}
		return []Node{{Kind: NodeText, Text: closeDelim}}

	case "big", "Big", "bigg", "Bigg", "bigl", "bigr", "Bigl", "Bigr",
		"displaystyle", "textstyle", "scriptstyle", "limits", "nolimits", "notag", "nonumber":
		return nil

	case "quad":
		return []Node{{Kind: NodeText, Text: "  "}}
	case "qquad":
		return []Node{{Kind: NodeText, Text: "    "}}

	case "sum":
		return []Node{{Kind: NodeBigOp, OpText: "∑"}}
	case "prod":
		return []Node{{Kind: NodeBigOp, OpText: "∏"}}
	case "int":
		return []Node{{Kind: NodeBigOp, OpText: "∫"}}
	case "iint":
		return []Node{{Kind: NodeBigOp, OpText: "∬"}}
	case "iiint":
		return []Node{{Kind: NodeBigOp, OpText: "∭"}}
	case "oint":
		return []Node{{Kind: NodeBigOp, OpText: "∮"}}
	case "lim":
		return []Node{{Kind: NodeBigOp, OpText: "lim"}}
	case "bigcup":
		return []Node{{Kind: NodeBigOp, OpText: "⋃"}}
	case "bigcap":
		return []Node{{Kind: NodeBigOp, OpText: "⋂"}}
	}

	if sym, ok := latexSymbols[cmd]; ok {
		return []Node{{Kind: NodeText, Text: sym}}
	}
	if _, ok := namedFunctions[cmd]; ok {
		return []Node{{Kind: NodeText, Text: cmd}}
	}
	return []Node{{Kind: NodeText, Text: cmd}}
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func decodeFirstRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 0
}

// ==================== 符号与上下标映射表 ====================

var namedFunctions = map[string]struct{}{
	"sin": {}, "cos": {}, "tan": {}, "cot": {}, "sec": {}, "csc": {},
	"arcsin": {}, "arccos": {}, "arctan": {}, "sinh": {}, "cosh": {}, "tanh": {},
	"log": {}, "ln": {}, "exp": {}, "max": {}, "min": {}, "sup": {}, "inf": {},
	"det": {}, "dim": {}, "gcd": {}, "arg": {}, "deg": {}, "ker": {}, "Pr": {},
	"argmax": {}, "argmin": {}, "softmax": {}, "Var": {}, "Cov": {},
}

var latexSymbols = map[string]string{
	// 希腊字母（小写）
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ",
	"varepsilon": "ε", "zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ",
	"iota": "ι", "kappa": "κ", "lambda": "λ", "mu": "μ", "nu": "ν",
	"xi": "ξ", "pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ",
	"sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ", "phi": "ϕ",
	"varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	// 希腊字母（大写）
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ",
	"Pi": "Π", "Sigma": "Σ", "Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
	// 运算符与关系符
	"pm": " ± ", "mp": " ∓ ", "times": " × ", "div": " ÷ ", "cdot": " · ",
	"ast": " ∗ ", "star": " ⋆ ", "circ": " ∘ ", "bullet": " • ", "oplus": " ⊕ ", "otimes": " ⊗ ",
	"leq": " ≤ ", "le": " ≤ ", "geq": " ≥ ", "ge": " ≥ ", "neq": " ≠ ", "ne": " ≠ ",
	"approx": " ≈ ", "equiv": " ≡ ", "sim": " ∼ ", "simeq": " ≃ ", "cong": " ≅ ", "propto": " ∝ ",
	"ll": " ≪ ", "gg": " ≫ ", "perp": " ⊥ ", "parallel": " ∥ ", "mid": " ∣ ", "coloneqq": " ≔ ",
	// 集合与逻辑
	"in": " ∈ ", "notin": " ∉ ", "ni": " ∋ ",
	"subset": " ⊂ ", "subseteq": " ⊆ ", "supset": " ⊃ ", "supseteq": " ⊇ ",
	"cup": " ∪ ", "cap": " ∩ ", "setminus": " ∖ ", "emptyset": "∅", "varnothing": "∅",
	"forall": "∀", "exists": "∃", "nexists": "∄", "neg": "¬", "lnot": "¬",
	"land": " ∧ ", "lor": " ∨ ", "wedge": " ∧ ", "vee": " ∨ ",
	"implies": " ⟹ ", "impliedby": " ⟸ ", "iff": " ⟺ ", "therefore": " ∴ ", "because": " ∵ ",
	// 箭头
	"to": " → ", "rightarrow": " → ", "leftarrow": " ← ", "leftrightarrow": " ↔ ",
	"longrightarrow": " ⟶ ", "longleftarrow": " ⟵ ",
	"Rightarrow": " ⇒ ", "Leftarrow": " ⇐ ", "Leftrightarrow": " ⇔ ",
	"mapsto": " ↦ ", "uparrow": "↑", "downarrow": "↓",
	// 微积分与常用常量
	"infty": "∞", "partial": "∂", "nabla": "∇", "hbar": "ℏ", "ell": "ℓ",
	"Re": "ℜ", "Im": "ℑ", "aleph": "ℵ", "wp": "℘", "angle": "∠", "triangle": "△",
	"degree": "°", "prime": "′", "dagger": "†", "ddagger": "‡",
	// 省略号与定界符
	"dots": "…", "ldots": "…", "cdots": "⋯", "vdots": "⋮", "ddots": "⋱",
	"langle": "⟨", "rangle": "⟩", "lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
}

func toBlackboardBold(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch r {
		case '0':
			sb.WriteRune('𝟘')
		case '1':
			sb.WriteRune('𝟙')
		case '2':
			sb.WriteRune('𝟚')
		case 'R':
			sb.WriteRune('ℝ')
		case 'N':
			sb.WriteRune('ℕ')
		case 'Z':
			sb.WriteRune('ℤ')
		case 'Q':
			sb.WriteRune('ℚ')
		case 'C':
			sb.WriteRune('ℂ')
		case 'P':
			sb.WriteRune('ℙ')
		case 'E':
			sb.WriteRune('𝔼')
		case 'F':
			sb.WriteRune('𝔽')
		case 'H':
			sb.WriteRune('ℍ')
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

var supMap = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '−': '⁻', '=': '⁼', '(': '⁽', ')': '⁾',
	'a': 'ᵃ', 'b': 'ᵇ', 'c': 'ᶜ', 'd': 'ᵈ', 'e': 'ᵉ', 'f': 'ᶠ', 'g': 'ᵍ', 'h': 'ʰ',
	'i': 'ⁱ', 'j': 'ʲ', 'k': 'ᵏ', 'l': 'ˡ', 'm': 'ᵐ', 'n': 'ⁿ', 'o': 'ᵒ', 'p': 'ᵖ',
	'r': 'ʳ', 's': 'ˢ', 't': 'ᵗ', 'u': 'ᵘ', 'v': 'ᵛ', 'w': 'ʷ', 'x': 'ˣ', 'y': 'ʸ', 'z': 'ᶻ',
	'A': 'ᴬ', 'B': 'ᴮ', 'D': 'ᴰ', 'E': 'ᴱ', 'G': 'ᴳ', 'H': 'ᴴ', 'I': 'ᴵ', 'J': 'ᴶ',
	'K': 'ᴷ', 'L': 'ᴸ', 'M': 'ᴹ', 'N': 'ᴺ', 'O': 'ᴼ', 'P': 'ᴾ', 'R': 'ᴿ', 'T': 'ᵀ',
	'U': 'ᵁ', 'V': 'ⱽ', 'W': 'ᵂ',
}

var subMap = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄',
	'5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '−': '₋', '=': '₌', '(': '₍', ')': '₎',
	'a': 'ₐ', 'e': 'ₑ', 'h': 'ₕ', 'i': 'ᵢ', 'j': 'ⱼ', 'k': 'ₖ', 'l': 'ₗ', 'm': 'ₘ',
	'n': 'ₙ', 'o': 'ₒ', 'p': 'ₚ', 'r': 'ᵣ', 's': 'ₛ', 't': 'ₜ', 'u': 'ᵤ', 'v': 'ᵥ', 'x': 'ₓ',
}

func toSuperscript(s string) string {
	var sb strings.Builder
	allMapped := true
	for _, r := range s {
		if r == ' ' {
			continue
		}
		if mapped, ok := supMap[r]; ok {
			sb.WriteRune(mapped)
		} else {
			allMapped = false
			break
		}
	}
	if allMapped && sb.Len() > 0 {
		return sb.String()
	}
	return "^(" + s + ")"
}

func toSubscript(s string) string {
	var sb strings.Builder
	allMapped := true
	for _, r := range s {
		if r == ' ' {
			continue
		}
		if mapped, ok := subMap[r]; ok {
			sb.WriteRune(mapped)
		} else {
			allMapped = false
			break
		}
	}
	if allMapped && sb.Len() > 0 {
		return sb.String()
	}
	return "_(" + s + ")"
}
