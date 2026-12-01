package livepreview

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// MermaidKind 表示解析出的 Mermaid 图表类型。
type MermaidKind uint8

const (
	MermaidUnknown MermaidKind = iota
	MermaidFlowchart
	MermaidSequence
	MermaidPie
	MermaidState
)

type mermaidNodeShape uint8

const (
	shapeRect mermaidNodeShape = iota
	shapeRound
	shapeStadium
	shapeDiamond
	shapeCircle
	shapeCylinder
)

type mermaidNode struct {
	ID    string
	Label string
	Shape mermaidNodeShape
	Layer int
	Order int
	X, Y  float32
	W, H  float32
}

type mermaidEdge struct {
	From   string
	To     string
	Label  string
	Dashed bool
	Thick  bool
	NoHead bool
}

type mermaidSeqMsg struct {
	From   string
	To     string
	Label  string
	Dashed bool
	Note   bool
}

type mermaidPieSlice struct {
	Label string
	Value float64
}

// MermaidDiagram 是纯 Go 解析后的 Mermaid 图表中间表示，用于零依赖原生 GPU 矢量渲染。
type MermaidDiagram struct {
	Kind      MermaidKind
	Direction string // TD / TB / BT / LR / RL
	Title     string

	// Flowchart / State
	Nodes     []*mermaidNode
	NodeByID  map[string]*mermaidNode
	Edges     []mermaidEdge
	CanvasW   float32
	CanvasH   float32
	Subgraphs []string

	// Sequence
	Actors   []string
	Messages []mermaidSeqMsg

	// Pie
	Slices []mermaidPieSlice
}

var (
	reMermaidPieItem  = regexp.MustCompile(`^\s*"([^"]+)"\s*:\s*([0-9]+(?:\.[0-9]+)?)`)
	reMermaidSeqActor = regexp.MustCompile(`(?i)^\s*(?:participant|actor)\s+([^\s]+)(?:\s+as\s+(.+))?$`)
	reMermaidSeqMsg   = regexp.MustCompile(`^\s*([^\s:>-]+)\s*(-->>|->>|-->|->|--x|-x)\s*([^\s:]+)\s*:\s*(.*)$`)
	reMermaidSeqNote  = regexp.MustCompile(`(?i)^\s*note\s+(?:left of|right of|over)\s+([^:]+)\s*:\s*(.*)$`)
)

// ParseMermaid 解析常见的 Mermaid 语法（flowchart / graph / sequenceDiagram / pie / stateDiagram）。
func ParseMermaid(src string) MermaidDiagram {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var clean []string
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "%%") {
			continue
		}
		clean = append(clean, t)
	}
	if len(clean) == 0 {
		return MermaidDiagram{Kind: MermaidUnknown}
	}

	header := clean[0]
	low := strings.ToLower(header)

	switch {
	case strings.HasPrefix(low, "flowchart") || strings.HasPrefix(low, "graph"):
		return parseMermaidFlowchart(clean)
	case strings.HasPrefix(low, "sequencediagram"):
		return parseMermaidSequence(clean[1:])
	case strings.HasPrefix(low, "pie"):
		return parseMermaidPie(clean)
	case strings.HasPrefix(low, "statediagram"):
		return parseMermaidState(clean[1:])
	default:
		// 即使省略了 graph/flowchart 头，只要包含箭头语法也智能回退按流程图解析
		for _, ln := range clean {
			if strings.Contains(ln, "-->") || strings.Contains(ln, "-.->") || strings.Contains(ln, "==>") {
				return parseMermaidFlowchart(append([]string{"flowchart TD"}, clean...))
			}
		}
		return MermaidDiagram{Kind: MermaidUnknown}
	}
}

func parseMermaidFlowchart(lines []string) MermaidDiagram {
	d := MermaidDiagram{
		Kind:      MermaidFlowchart,
		Direction: "TD",
		NodeByID:  make(map[string]*mermaidNode),
	}
	parts := strings.Fields(lines[0])
	if len(parts) >= 2 {
		dir := strings.ToUpper(parts[1])
		switch dir {
		case "TD", "TB", "BT", "LR", "RL":
			d.Direction = dir
		}
	}

	ensureNode := func(tok string) *mermaidNode {
		id, label, shape := parseFlowNodeToken(tok)
		if id == "" {
			return nil
		}
		if existing, ok := d.NodeByID[id]; ok {
			if label != "" && (existing.Label == existing.ID || label != id) {
				existing.Label = label
			}
			if shape != shapeRect && existing.Shape == shapeRect {
				existing.Shape = shape
			}
			return existing
		}
		if label == "" {
			label = id
		}
		n := &mermaidNode{ID: id, Label: label, Shape: shape}
		d.NodeByID[id] = n
		d.Nodes = append(d.Nodes, n)
		return n
	}

	for _, raw := range lines[1:] {
		ln := strings.TrimRight(strings.TrimSpace(raw), ";")
		low := strings.ToLower(ln)
		if ln == "" || strings.HasPrefix(low, "classdef ") || strings.HasPrefix(low, "style ") ||
			strings.HasPrefix(low, "linkstyle ") || strings.HasPrefix(low, "class ") || low == "end" {
			continue
		}
		if strings.HasPrefix(low, "subgraph ") {
			d.Subgraphs = append(d.Subgraphs, strings.TrimSpace(ln[len("subgraph "):]))
			continue
		}

		// 支持链式边 A --> B --> C 与 & 汇聚 A & B --> C
		segs, edges := splitFlowChain(ln)
		if len(edges) == 0 {
			for _, part := range strings.Split(ln, "&") {
				ensureNode(strings.TrimSpace(part))
			}
			continue
		}
		for i, edge := range edges {
			leftGroup := strings.Split(segs[i], "&")
			rightGroup := strings.Split(segs[i+1], "&")
			for _, lt := range leftGroup {
				lnode := ensureNode(strings.TrimSpace(lt))
				if lnode == nil {
					continue
				}
				for _, rt := range rightGroup {
					rnode := ensureNode(strings.TrimSpace(rt))
					if rnode == nil {
						continue
					}
					d.Edges = append(d.Edges, mermaidEdge{
						From:   lnode.ID,
						To:     rnode.ID,
						Label:  edge.Label,
						Dashed: edge.Dashed,
						Thick:  edge.Thick,
						NoHead: edge.NoHead,
					})
				}
			}
		}
	}

	layoutFlowchart(&d)
	return d
}

func parseMermaidState(lines []string) MermaidDiagram {
	d := MermaidDiagram{
		Kind:      MermaidState,
		Direction: "TD",
		NodeByID:  make(map[string]*mermaidNode),
	}
	ensure := func(id, label string, shape mermaidNodeShape) *mermaidNode {
		if id == "[*]" {
			id = "__start__"
			label = "●"
			shape = shapeCircle
		}
		if ex, ok := d.NodeByID[id]; ok {
			if label != "" && ex.Label == ex.ID {
				ex.Label = label
			}
			return ex
		}
		if label == "" {
			label = id
		}
		n := &mermaidNode{ID: id, Label: label, Shape: shape}
		d.NodeByID[id] = n
		d.Nodes = append(d.Nodes, n)
		return n
	}

	for _, raw := range lines {
		ln := strings.TrimSpace(raw)
		if ln == "" || strings.HasPrefix(strings.ToLower(ln), "direction ") {
			if strings.HasPrefix(strings.ToLower(ln), "direction ") {
				dir := strings.ToUpper(strings.TrimSpace(ln[len("direction "):]))
				if dir == "LR" || dir == "RL" || dir == "TB" || dir == "TD" || dir == "BT" {
					d.Direction = dir
				}
			}
			continue
		}
		if idx := strings.Index(ln, "-->"); idx > 0 {
			left := strings.TrimSpace(ln[:idx])
			rest := strings.TrimSpace(ln[idx+3:])
			right := rest
			label := ""
			if colon := strings.IndexByte(rest, ':'); colon >= 0 {
				right = strings.TrimSpace(rest[:colon])
				label = strings.TrimSpace(rest[colon+1:])
			}
			fromID := left
			toID := right
			if fromID == "[*]" {
				ensure("[*]", "●", shapeCircle)
				fromID = "__start__"
			} else {
				ensure(fromID, fromID, shapeRound)
			}
			if toID == "[*]" {
				if _, ok := d.NodeByID["__end__"]; !ok {
					n := &mermaidNode{ID: "__end__", Label: "◎", Shape: shapeCircle}
					d.NodeByID["__end__"] = n
					d.Nodes = append(d.Nodes, n)
				}
				toID = "__end__"
			} else {
				ensure(toID, toID, shapeRound)
			}
			d.Edges = append(d.Edges, mermaidEdge{From: fromID, To: toID, Label: label})
		}
	}
	layoutFlowchart(&d)
	return d
}

func parseFlowNodeToken(tok string) (id, label string, shape mermaidNodeShape) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return "", "", shapeRect
	}
	// 查找形状定界符起始位置
	shapeStart := strings.IndexAny(tok, "[({")
	if shapeStart < 0 {
		return tok, tok, shapeRect
	}
	id = strings.TrimSpace(tok[:shapeStart])
	rest := strings.TrimSpace(tok[shapeStart:])
	if id == "" {
		id = rest
	}

	stripQuotes := func(s string) string {
		s = strings.TrimSpace(s)
		if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
			return s[1 : len(s)-1]
		}
		return s
	}

	switch {
	case strings.HasPrefix(rest, "([") && strings.HasSuffix(rest, "])") && len(rest) >= 4:
		return id, stripQuotes(rest[2 : len(rest)-2]), shapeStadium
	case strings.HasPrefix(rest, "[(") && strings.HasSuffix(rest, ")]") && len(rest) >= 4:
		return id, stripQuotes(rest[2 : len(rest)-2]), shapeCylinder
	case strings.HasPrefix(rest, "((") && strings.HasSuffix(rest, "))") && len(rest) >= 4:
		return id, stripQuotes(rest[2 : len(rest)-2]), shapeCircle
	case strings.HasPrefix(rest, "{{") && strings.HasSuffix(rest, "}}") && len(rest) >= 4:
		return id, stripQuotes(rest[2 : len(rest)-2]), shapeDiamond
	case strings.HasPrefix(rest, "[[") && strings.HasSuffix(rest, "]]") && len(rest) >= 4:
		return id, stripQuotes(rest[2 : len(rest)-2]), shapeRect
	case strings.HasPrefix(rest, "{") && strings.HasSuffix(rest, "}") && len(rest) >= 2:
		return id, stripQuotes(rest[1 : len(rest)-1]), shapeDiamond
	case strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")") && len(rest) >= 2:
		return id, stripQuotes(rest[1 : len(rest)-1]), shapeRound
	case strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]") && len(rest) >= 2:
		return id, stripQuotes(rest[1 : len(rest)-1]), shapeRect
	default:
		return id, id, shapeRect
	}
}

func splitFlowChain(line string) ([]string, []mermaidEdge) {
	var segs []string
	var edges []mermaidEdge
	inBracket := 0
	inQuote := byte(0)
	segStart := 0

	for i := 0; i < len(line); {
		ch := line[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			i++
			continue
		}
		if ch == '"' {
			inQuote = ch
			i++
			continue
		}
		if ch == '[' || ch == '(' || ch == '{' {
			inBracket++
			i++
			continue
		}
		if ch == ']' || ch == ')' || ch == '}' {
			if inBracket > 0 {
				inBracket--
			}
			i++
			continue
		}
		if inBracket > 0 {
			i++
			continue
		}

		if edge, consumed, ok := matchFlowEdgeAt(line, i); ok {
			segs = append(segs, strings.TrimSpace(line[segStart:i]))
			edges = append(edges, edge)
			i += consumed
			segStart = i
			continue
		}
		i++
	}
	if len(edges) > 0 {
		segs = append(segs, strings.TrimSpace(line[segStart:]))
	}
	return segs, edges
}

func matchFlowEdgeAt(s string, pos int) (mermaidEdge, int, bool) {
	rem := s[pos:]
	// 1. -. label .-> / -.->
	if strings.HasPrefix(rem, "-.") {
		if idx := strings.Index(rem[2:], ".->"); idx >= 0 {
			label := strings.TrimSpace(rem[2 : 2+idx])
			consumed := 2 + idx + 3
			lbl2, extra := consumePipeLabel(rem[consumed:])
			if lbl2 != "" {
				label = lbl2
			}
			return mermaidEdge{Label: label, Dashed: true}, consumed + extra, true
		}
		if strings.HasPrefix(rem, "-.->") {
			lbl, extra := consumePipeLabel(rem[4:])
			return mermaidEdge{Label: lbl, Dashed: true}, 4 + extra, true
		}
	}
	// 2. == label ==> / ==>
	if strings.HasPrefix(rem, "==") {
		if strings.HasPrefix(rem, "==>") {
			lbl, extra := consumePipeLabel(rem[3:])
			return mermaidEdge{Label: lbl, Thick: true}, 3 + extra, true
		}
		if idx := strings.Index(rem[2:], "==>"); idx > 0 {
			label := strings.TrimSpace(rem[2 : 2+idx])
			return mermaidEdge{Label: label, Thick: true}, 2 + idx + 3, true
		}
	}
	// 3. --> / ---> / -- label --> / ---
	if strings.HasPrefix(rem, "--") {
		// -- label -->
		if len(rem) > 3 && rem[2] == ' ' {
			if idx := strings.Index(rem[3:], "-->"); idx > 0 {
				label := strings.TrimSpace(rem[3 : 3+idx])
				return mermaidEdge{Label: label}, 3 + idx + 3, true
			}
		}
		// --> 或 --->
		j := 0
		for j < len(rem) && rem[j] == '-' {
			j++
		}
		if j >= 2 && j < len(rem) && rem[j] == '>' {
			consumed := j + 1
			lbl, extra := consumePipeLabel(rem[consumed:])
			return mermaidEdge{Label: lbl}, consumed + extra, true
		}
		if j >= 3 {
			lbl, extra := consumePipeLabel(rem[j:])
			return mermaidEdge{Label: lbl, NoHead: true}, j + extra, true
		}
	}
	return mermaidEdge{}, 0, false
}

func consumePipeLabel(rem string) (string, int) {
	trimmedLeft := strings.TrimLeft(rem, " \t")
	lead := len(rem) - len(trimmedLeft)
	if !strings.HasPrefix(trimmedLeft, "|") {
		return "", 0
	}
	end := strings.IndexByte(trimmedLeft[1:], '|')
	if end < 0 {
		return "", 0
	}
	return strings.TrimSpace(trimmedLeft[1 : 1+end]), lead + end + 2
}

func layoutFlowchart(d *MermaidDiagram) {
	if len(d.Nodes) == 0 {
		return
	}
	// 1. 计算节点尺寸
	for _, n := range d.Nodes {
		textW := estimateTextWidth(n.Label, 13)
		n.W = max(float32(92), min(float32(220), textW+28))
		n.H = 38
		switch n.Shape {
		case shapeDiamond:
			n.W = max(float32(114), min(float32(230), textW+44))
			n.H = 54
		case shapeCircle:
			sz := max(float32(46), min(float32(96), textW+22))
			n.W = sz
			n.H = sz
		case shapeCylinder:
			n.H = 44
		}
	}

	// 2. 分层拓扑排序（处理环路防死循环）
	adj := make(map[string][]string, len(d.Nodes))
	inDeg := make(map[string]int, len(d.Nodes))
	for _, e := range d.Edges {
		if e.From == e.To {
			continue
		}
		adj[e.From] = append(adj[e.From], e.To)
		inDeg[e.To]++
	}
	layer := make(map[string]int, len(d.Nodes))
	var queue []string
	for _, n := range d.Nodes {
		if inDeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	if len(queue) == 0 {
		queue = append(queue, d.Nodes[0].ID)
	}
	visited := make(map[string]int, len(d.Nodes))
	for head := 0; head < len(queue); head++ {
		u := queue[head]
		for _, v := range adj[u] {
			if visited[v] > len(d.Nodes)*2 {
				continue
			}
			visited[v]++
			if layer[u]+1 > layer[v] && layer[u]+1 < len(d.Nodes) {
				layer[v] = layer[u] + 1
				queue = append(queue, v)
			}
		}
	}

	maxLayer := 0
	groups := make(map[int][]*mermaidNode)
	for _, n := range d.Nodes {
		l := layer[n.ID]
		n.Layer = l
		if l > maxLayer {
			maxLayer = l
		}
		groups[l] = append(groups[l], n)
	}

	// 3. 依据方向排列坐标
	isHoriz := d.Direction == "LR" || d.Direction == "RL"
	reverse := d.Direction == "BT" || d.Direction == "RL"
	pad := float32(26)
	gapMain := float32(58)
	gapCross := float32(28)

	if !isHoriz {
		layerHeights := make([]float32, maxLayer+1)
		layerWidths := make([]float32, maxLayer+1)
		maxRowW := float32(0)
		for l := 0; l <= maxLayer; l++ {
			row := groups[l]
			var w, h float32
			for i, n := range row {
				if i > 0 {
					w += gapCross
				}
				w += n.W
				if n.H > h {
					h = n.H
				}
			}
			layerWidths[l] = w
			layerHeights[l] = h
			if w > maxRowW {
				maxRowW = w
			}
		}
		d.CanvasW = max(float32(340), maxRowW+pad*2)
		y := pad
		for step := 0; step <= maxLayer; step++ {
			l := step
			if reverse {
				l = maxLayer - step
			}
			row := groups[l]
			x := (d.CanvasW - layerWidths[l]) * 0.5
			for _, n := range row {
				n.X = x
				n.Y = y + (layerHeights[l]-n.H)*0.5
				x += n.W + gapCross
			}
			y += layerHeights[l]
			if step < maxLayer {
				y += gapMain
			}
		}
		d.CanvasH = y + pad
	} else {
		layerWidths := make([]float32, maxLayer+1)
		layerHeights := make([]float32, maxLayer+1)
		maxColH := float32(0)
		for l := 0; l <= maxLayer; l++ {
			col := groups[l]
			var w, h float32
			for i, n := range col {
				if i > 0 {
					h += gapCross
				}
				h += n.H
				if n.W > w {
					w = n.W
				}
			}
			layerWidths[l] = w
			layerHeights[l] = h
			if h > maxColH {
				maxColH = h
			}
		}
		d.CanvasH = max(float32(180), maxColH+pad*2)
		x := pad
		for step := 0; step <= maxLayer; step++ {
			l := step
			if reverse {
				l = maxLayer - step
			}
			col := groups[l]
			y := (d.CanvasH - layerHeights[l]) * 0.5
			for _, n := range col {
				n.X = x + (layerWidths[l]-n.W)*0.5
				n.Y = y
				y += n.H + gapCross
			}
			x += layerWidths[l]
			if step < maxLayer {
				x += gapMain + 16
			}
		}
		d.CanvasW = x + pad
	}
}

func parseMermaidSequence(lines []string) MermaidDiagram {
	d := MermaidDiagram{Kind: MermaidSequence}
	actorAlias := make(map[string]string)
	actorSet := make(map[string]bool)
	addActor := func(id, alias string) {
		if id == "" {
			return
		}
		if alias != "" {
			actorAlias[id] = strings.TrimSpace(alias)
		}
		if !actorSet[id] {
			actorSet[id] = true
			d.Actors = append(d.Actors, id)
		}
	}

	for _, raw := range lines {
		ln := strings.TrimSpace(raw)
		if ln == "" {
			continue
		}
		if m := reMermaidSeqActor.FindStringSubmatch(ln); m != nil {
			addActor(m[1], m[2])
			continue
		}
		if m := reMermaidSeqMsg.FindStringSubmatch(ln); m != nil {
			addActor(m[1], "")
			addActor(m[3], "")
			d.Messages = append(d.Messages, mermaidSeqMsg{
				From:   m[1],
				To:     m[3],
				Label:  strings.TrimSpace(m[4]),
				Dashed: strings.HasPrefix(m[2], "--"),
			})
			continue
		}
		if m := reMermaidSeqNote.FindStringSubmatch(ln); m != nil {
			target := strings.TrimSpace(strings.Split(m[1], ",")[0])
			addActor(target, "")
			d.Messages = append(d.Messages, mermaidSeqMsg{
				From:  target,
				To:    target,
				Label: strings.TrimSpace(m[2]),
				Note:  true,
			})
		}
	}

	// 将内部 ID 替换为 alias（如有）
	for i, id := range d.Actors {
		if alias, ok := actorAlias[id]; ok && alias != "" {
			for j := range d.Messages {
				if d.Messages[j].From == id {
					d.Messages[j].From = alias
				}
				if d.Messages[j].To == id {
					d.Messages[j].To = alias
				}
			}
			d.Actors[i] = alias
		}
	}

	colStep := float32(150)
	d.CanvasW = max(float32(360), float32(len(d.Actors))*colStep+60)
	d.CanvasH = float32(110 + len(d.Messages)*46)
	return d
}

func parseMermaidPie(lines []string) MermaidDiagram {
	d := MermaidDiagram{Kind: MermaidPie}
	// 首行可能带 title
	firstRest := strings.TrimSpace(lines[0][len("pie"):])
	firstRest = strings.TrimSpace(strings.TrimPrefix(firstRest, "showData"))
	if strings.HasPrefix(strings.ToLower(firstRest), "title ") {
		d.Title = strings.TrimSpace(firstRest[len("title "):])
	}
	for _, raw := range lines[1:] {
		ln := strings.TrimSpace(raw)
		if strings.HasPrefix(strings.ToLower(ln), "title ") {
			d.Title = strings.TrimSpace(ln[len("title "):])
			continue
		}
		if m := reMermaidPieItem.FindStringSubmatch(ln); m != nil {
			if val, err := strconv.ParseFloat(m[2], 64); err == nil && val > 0 {
				d.Slices = append(d.Slices, mermaidPieSlice{Label: m[1], Value: val})
			}
		}
	}
	sort.SliceStable(d.Slices, func(i, j int) bool { return d.Slices[i].Value > d.Slices[j].Value })
	d.CanvasW = 540
	d.CanvasH = max(float32(220), float32(len(d.Slices)*28+64))
	return d
}

func estimateTextWidth(s string, fontSize float32) float32 {
	var w float32
	for _, r := range s {
		if r > 0x7F {
			w += fontSize * 0.98
		} else {
			w += fontSize * 0.56
		}
	}
	if utf8.RuneCountInString(s) == 0 {
		return fontSize * 2
	}
	return w
}

func extractCodeBody(b *editor.Buffer, first, last int) string {
	if b == nil || last <= first+1 {
		return ""
	}
	lines := make([]string, 0, last-first-1)
	for ln := first + 1; ln < last && ln < b.LineCount(); ln++ {
		lines = append(lines, strings.TrimRight(b.Line(ln), "\r"))
	}
	return strings.Join(lines, "\n")
}

// mermaidBlockWidget 将 ```mermaid 围栏代码块渲染为原生 GPU 矢量图表卡片，
// 同时支持点击「编辑源码」展开内嵌语法高亮编辑器实时修改并即时预览，以及一键复制。
func mermaidBlockWidget(
	st *editor.State,
	first, last int,
	baseSize float32,
	spec themes.Spec,
	edTheme *editor.Theme,
	uiState *InteractiveState,
	onModify func(),
	onCopy func(string),
	annCtx blockAnnotationCtx,
) editor.Block {
	rawCode := extractCodeBody(st.Buffer, first, last)
	diagram := ParseMermaid(rawCode)
	showSource := uiState != nil && uiState.IsMermaidEditing(first)

	estH := max(float32(150), diagram.CanvasH+56)
	if diagram.Kind == MermaidUnknown {
		estH = 120
	}
	if showSource {
		codeLines := strings.Count(rawCode, "\n") + 1
		estH += float32(codeLines)*baseSize*1.45 + 48
	}

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("Mermaid 图表", "Mermaid Diagram"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			liveCode := rawCode
			if st != nil && st.Buffer != nil {
				if _, curEnd, ok := fencedCodeEnd(st.Buffer, blk.Line); ok {
					liveCode = extractCodeBody(st.Buffer, blk.Line, curEnd)
				}
			}
			liveDiag := ParseMermaid(liveCode)
			editingSrc := uiState != nil && uiState.IsMermaidEditing(blk.Line)

			cardBg := t.Surface
			if !t.Dark {
				cardBg = ui.Hex("#FAFAF9")
			}
			cardBorder := t.Border.Alpha(0.85)

			e.Padding(8, 0).Children(func() {
				cardCol := ui.Column(c.Key(fmt.Sprintf("mmd-card-%d", blk.Line))).FillWidth().
					Background(cardBg).Border(1, cardBorder).Radius(12).Clip()
				if annBorder, ok := annCtx.borderColor(); ok {
					cardCol.Border(1.4, annBorder)
				}
				cardCol.Children(func() {
					// 顶部轻巧栏：Mermaid 徽章 + 编辑源码/预览切换 + 复制按钮
					ui.Row(c).FillWidth().Padding(6, 12).Gap(8).AlignItems(ui.Center).
						Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.65)).Children(func() {
						kindLabel := "Mermaid"
						switch liveDiag.Kind {
						case MermaidFlowchart:
							kindLabel = i18n.T("Mermaid · 流程图", "Mermaid · Flowchart")
						case MermaidSequence:
							kindLabel = i18n.T("Mermaid · 时序图", "Mermaid · Sequence")
						case MermaidPie:
							kindLabel = i18n.T("Mermaid · 饼图", "Mermaid · Pie")
						case MermaidState:
							kindLabel = i18n.T("Mermaid · 状态图", "Mermaid · State")
						}
						if liveDiag.Title != "" {
							kindLabel += " · " + liveDiag.Title
						}
						ui.Text(c, kindLabel).FontSize(11.5).Bold().TextColor(t.Accent).Grow(1).SingleLine()

						toggleText := i18n.T("编辑源码", "Edit Source")
						if editingSrc {
							toggleText = i18n.T("收起源码", "Hide Source")
						}
						if ui.Button(c.Key(fmt.Sprintf("mmd-src-btn-%d", blk.Line)), toggleText).
							KeepFocus().FontSize(11).Padding(3, 9).Radius(6).
							Border(1, t.Border.Alpha(0.75)).Background(t.Background).TextColor(t.TextMuted).Clicked() {
							if uiState != nil {
								uiState.ToggleMermaidEdit(blk.Line)
								if uiState.IsMermaidEditing(blk.Line) {
									if sess := uiState.EnsureCodeSession(blk.Line, "mermaid", liveCode); sess != nil {
										sess.NeedFocus = true
									}
								}
							}
						}

						copyBtn := ui.Button(c.Key(fmt.Sprintf("mmd-copy-%d", blk.Line)), "").
							KeepFocus().Label(i18n.T("复制 Mermaid 源码", "Copy Mermaid Source")).Padding(4, 6).Radius(6).
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
							ui.Icon(c, icons.Copy).FontSize(13)
						})
						if copyBtn.Clicked() && onCopy != nil {
							onCopy(liveCode)
						}

						mmdQuote := "mermaid"
						if firstLn := strings.TrimSpace(strings.Split(liveCode, "\n")[0]); firstLn != "" {
							mmdQuote = "mermaid: " + firstLn
						}
						renderBlockCommentButton(c, fmt.Sprintf("mmd-ann-%d", blk.Line), annotations.TargetCode, blk.Line, mmdQuote, annCtx, true)
					})

					// 中部：纯 GPU 矢量图渲染区（窄图居中，超宽图自动展开实际宽度并支持水平滚动条、Shift+滚轮与鼠标拖拽左右平移）
					cardW := cardCol.LayoutBounds().W
					if cardW < 240 {
						cardW = 640
					}
					contentW := max(cardW-2, liveDiag.CanvasW+32)
					overflowsX := liveDiag.CanvasW+32 > cardW-2
					mmdScroll := uiState.EnsureMermaidScroll(blk.Line)

					scrollWrap := ui.ScrollHorizontal(c.Key(fmt.Sprintf("mmd-scroll-%d", blk.Line))).
						TrackScroll(mmdScroll).FillWidth().Scrollbars(overflowsX)
					if overflowsX {
						scrollWrap.Cursor(ui.CursorGrab)
						maxScrollX := max(float32(0), contentW-(cardW-2))
						scrollWrap.ObserveInput(func(ev ui.InputEvent) {
							switch ev.Kind {
							case ui.InputScroll:
								// Windows 普通鼠标只有纵向滚轮 DY：按住 Shift+滚轮即可横向平滑查看宽 Mermaid 图
								if (ev.Mods&ui.Shift) != 0 && ev.DY != 0 {
									nextX := mmdScroll.X + ev.DY
									if nextX < 0 {
										nextX = 0
									} else if nextX > maxScrollX {
										nextX = maxScrollX
									}
									mmdScroll.X = nextX
									c.AnimationFrame()
								}
							case ui.InputPointerDown:
								if ev.Button == 0 && uiState != nil {
									uiState.DragMermaidLine = blk.Line
									uiState.DragMermaidStartX = ev.X
									uiState.DragMermaidStartScroll = mmdScroll.X
								}
							case ui.InputPointerMove:
								if uiState != nil && uiState.DragMermaidLine == blk.Line {
									nextX := uiState.DragMermaidStartScroll - (ev.X - uiState.DragMermaidStartX)
									if nextX < 0 {
										nextX = 0
									} else if nextX > maxScrollX {
										nextX = maxScrollX
									}
									mmdScroll.X = nextX
									c.AnimationFrame()
								}
							case ui.InputPointerUp:
								if uiState != nil && uiState.DragMermaidLine == blk.Line {
									uiState.DragMermaidLine = -1
								}
							}
						})
					}
					scrollWrap.Children(func() {
						ui.Row(c).Width(contentW).Shrink(0).Justify(ui.Center).Padding(14, 16).Children(func() {
							switch liveDiag.Kind {
							case MermaidFlowchart, MermaidState:
								renderMermaidFlowchartCanvas(c, blk.Line, liveDiag, t)
							case MermaidSequence:
								renderMermaidSequenceCanvas(c, blk.Line, liveDiag, t)
							case MermaidPie:
								renderMermaidPieCanvas(c, blk.Line, liveDiag, t)
							default:
								ui.Column(c).Padding(12, 16).Gap(4).AlignItems(ui.Center).Children(func() {
									ui.Text(c, i18n.T("暂未识别的 Mermaid 图表语法", "Unrecognized Mermaid diagram syntax")).FontSize(13).Bold().TextColor(t.TextMuted)
									ui.Text(c, i18n.T("支持 flowchart / graph / sequenceDiagram / pie / stateDiagram，点击右上角「编辑源码」可即时修改", "Supports flowchart / graph / sequenceDiagram / pie / stateDiagram. Click \"Edit Source\" to modify.")).
										FontSize(11.5).TextColor(t.TextMuted.Alpha(0.8))
								})
							}
						})
					})

					// 底部（展开态）：原地语法高亮源码编辑器，输入/删除/修改即实时重绘上方 Mermaid 图表！
					if editingSrc && uiState != nil {
						sess := uiState.EnsureCodeSession(blk.Line, "mermaid", liveCode)
						if sess != nil && sess.State != nil {
							activeEdTheme := edTheme
							if activeEdTheme == nil {
								activeEdTheme = editor.DefaultTheme(t)
							}
							mmdEdTheme := *activeEdTheme
							mmdEdTheme.Background = t.Background
							mmdEdTheme.ActiveLine = TransparentEditorColor

							sess.State.Font = ui.Font{Family: MonoFont, Size: max(float32(12), baseSize*0.85)}
							sess.State.LineHeight = 1.55
							sess.State.Theme = &mmdEdTheme
							sess.State.SoftWrap = true
							sess.State.FitContent = true
							sess.State.NoScrollbars = true
							sess.State.NoActiveLine = true
							sess.State.NoFolding = true
							sess.State.NoIndentGuides = true
							sess.State.LineNumbers = editor.LineNumbersOff
							// 必须通过 State.OnInput 钩子拦截点击聚焦，切勿调用 edEl.HandleInput(...)，
							// 否则会覆盖 editor.View 内置的 ed.input，导致退格/删除/方向键/点击定位全部失效！
							sess.State.OnInput = func(ev ui.InputEvent) bool {
								if ev.Kind == ui.InputPointerDown {
									CollapseMainEditorSelection(st, uiState)
									if uiState != nil {
										uiState.ClearCodeSelections(blk.Line)
									}
									sess.NeedFocus = true
									return false
								}
								if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
									uiState.ToggleMermaidEdit(blk.Line)
									uiState.NeedMainEditorFocus = true
									return true
								}
								if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyDown && ev.Mods == 0 {
									sels := sess.State.Selections()
									if len(sels) == 1 && sels[0].Start() == sels[0].End() {
										pos := sess.State.CursorPos()
										if pos.Line >= sess.State.Buffer.LineCount()-1 {
											rCur, ok1 := sess.State.Rect(sels[0].Head)
											rEnd, ok2 := sess.State.Rect(sess.State.Buffer.Len())
											if !ok1 || !ok2 || rCur.Y+rCur.H*0.5 >= rEnd.Y {
												exitFencedBlock(st, blk.Line, true, uiState, onModify)
												return true
											}
										}
									}
								}
								return false
							}

							edWrap := ui.Box(c).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.75)).
								Background(t.Background).Padding(8, 12)
							var edEl ui.Element
							edWrap.Children(func() {
								edEl = editor.View(c.Key(fmt.Sprintf("mmd-ed-%d", blk.Line)), sess.State).
									FillWidth().FocusRingColor(ui.Transparent)
								if sess.NeedFocus {
									edEl.Focus()
									sess.NeedFocus = false
								}
								if curVer := sess.State.Buffer.Version(); curVer != sess.LastSyncedVer {
									nextText := strings.ReplaceAll(sess.State.Buffer.String(), "\r\n", "\n")
									sess.LastSyncedVer = curVer
									sess.LastRaw = nextText
									if uiState != nil {
										uiState.PinScrollForBlockEdit(st.ScrollY(), blk.Line)
										c.AnimationFrame()
									}
									if syncFencedCodeBody(st.Buffer, blk.Line, nextText) && onModify != nil {
										onModify()
									}
								}
							})
							if edWrap.Clicked() {
								edEl.Focus()
							}
						}
					}
				})
			})
		},
	}
}

func renderMermaidFlowchartCanvas(c *ui.Context, keyLine int, d MermaidDiagram, t *ui.Theme) {
	nodeFill := t.Background
	nodeBorder := t.Accent.Alpha(0.55)
	edgeColor := t.TextMuted.Alpha(0.82)
	diamondFill := t.Accent.Alpha(0.10)
	if t.Dark {
		nodeFill = t.Background.Alpha(0.95)
		diamondFill = t.Accent.Alpha(0.16)
	}

	canvas := ui.Box(c.Key(fmt.Sprintf("mmd-flow-%d", keyLine))).Size(d.CanvasW, d.CanvasH).Shrink(0)
	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		ox, oy := r.X, r.Y
		// 1. 绘制连线与矢量箭头
		for _, e := range d.Edges {
			u := d.NodeByID[e.From]
			v := d.NodeByID[e.To]
			if u == nil || v == nil {
				continue
			}
			x0, y0, x1, y1 := computeEdgeEndpoints(u, v, d.Direction)
			x0 += ox
			y0 += oy
			x1 += ox
			y1 += oy

			strokeW := float32(1.5)
			if e.Thick {
				strokeW = 2.6
			}
			col := edgeColor
			if e.Thick {
				col = t.Accent.Alpha(0.85)
			}
			if e.Dashed {
				drawDashedLine(p, x0, y0, x1, y1, strokeW, col)
			} else {
				var path ui.Path
				// 轻微贝塞尔曲线，让多分支流程图柔和优雅
				mx := (x0 + x1) * 0.5
				my := (y0 + y1) * 0.5
				if d.Direction == "LR" || d.Direction == "RL" {
					path.MoveTo(x0, y0).CubeTo(mx, y0, mx, y1, x1, y1)
				} else {
					path.MoveTo(x0, y0).CubeTo(x0, my, x1, my, x1, y1)
				}
				p.StrokePath(&path, strokeW, col)
			}
			if !e.NoHead {
				drawArrowHead(p, x0, y0, x1, y1, col)
			}
		}

		// 2. 绘制节点形状（菱形、圆形、圆柱、圆角/矩形）
		for _, n := range d.Nodes {
			nx, ny, nw, nh := ox+n.X, oy+n.Y, n.W, n.H
			switch n.Shape {
			case shapeDiamond:
				cx, cy := nx+nw*0.5, ny+nh*0.5
				var dp ui.Path
				dp.MoveTo(cx, ny).LineTo(nx+nw, cy).LineTo(cx, ny+nh).LineTo(nx, cy).Close()
				p.FillPath(&dp, diamondFill)
				p.StrokePath(&dp, 1.4, nodeBorder)
			case shapeCircle:
				rad := min(nw, nh) * 0.5
				p.Fill(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, diamondFill, rad)
				p.Stroke(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, nodeBorder, rad, 1.4)
			case shapeStadium:
				rad := nh * 0.5
				p.Fill(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, nodeFill, rad)
				p.Stroke(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, nodeBorder, rad, 1.4)
			case shapeCylinder:
				p.Fill(ui.Rect{X: nx, Y: ny + 4, W: nw, H: nh - 8}, nodeFill, 6)
				p.Stroke(ui.Rect{X: nx, Y: ny + 4, W: nw, H: nh - 8}, nodeBorder, 6, 1.4)
				p.Fill(ui.Rect{X: nx, Y: ny, W: nw, H: 10}, t.Surface, 5)
				p.Stroke(ui.Rect{X: nx, Y: ny, W: nw, H: 10}, nodeBorder, 5, 1.2)
			case shapeRound:
				p.Fill(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, nodeFill, 10)
				p.Stroke(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, nodeBorder, 10, 1.4)
			default:
				p.Fill(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, nodeFill, 6)
				p.Stroke(ui.Rect{X: nx, Y: ny, W: nw, H: nh}, nodeBorder, 6, 1.4)
			}
		}
	})

	canvas.Children(func() {
		// 节点文字
		for _, n := range d.Nodes {
			ui.Row(c).Absolute().Left(n.X + 4).Top(n.Y).Width(n.W - 8).Height(n.H).
				Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Text(c, n.Label).FontSize(12.5).Bold().TextColor(t.Text).TextAlign(ui.Center).SingleLine()
			})
		}
		// 边标签胶囊
		for _, e := range d.Edges {
			if e.Label == "" {
				continue
			}
			u := d.NodeByID[e.From]
			v := d.NodeByID[e.To]
			if u == nil || v == nil {
				continue
			}
			x0, y0, x1, y1 := computeEdgeEndpoints(u, v, d.Direction)
			mx, my := (x0+x1)*0.5, (y0+y1)*0.5
			lw := estimateTextWidth(e.Label, 11) + 14
			ui.Row(c).Absolute().Left(mx - lw*0.5).Top(my - 10).Width(lw).Height(20).
				Justify(ui.Center).AlignItems(ui.Center).Radius(999).
				Background(t.Background).Border(1, t.Border.Alpha(0.7)).Children(func() {
				ui.Text(c, e.Label).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			})
		}
	})
}

func renderMermaidSequenceCanvas(c *ui.Context, keyLine int, d MermaidDiagram, t *ui.Theme) {
	if len(d.Actors) == 0 {
		return
	}
	colStep := (d.CanvasW - 60) / float32(len(d.Actors))
	if colStep < 120 {
		colStep = 120
	}
	actorX := make(map[string]float32, len(d.Actors))
	for i, name := range d.Actors {
		actorX[name] = 30 + colStep*(float32(i)+0.5)
	}
	topBoxY := float32(12)
	boxH := float32(34)
	botBoxY := d.CanvasH - boxH - 12

	canvas := ui.Box(c.Key(fmt.Sprintf("mmd-seq-%d", keyLine))).Size(d.CanvasW, d.CanvasH).Shrink(0)
	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		ox, oy := r.X, r.Y
		// 生命线与参与者顶/底框
		for _, name := range d.Actors {
			cx := ox + actorX[name]
			drawDashedLine(p, cx, oy+topBoxY+boxH, cx, oy+botBoxY, 1.1, t.Border)
			bw := min(colStep-16, max(float32(84), estimateTextWidth(name, 12)+22))
			for _, by := range []float32{topBoxY, botBoxY} {
				p.Fill(ui.Rect{X: cx - bw*0.5, Y: oy + by, W: bw, H: boxH}, t.Background, 8)
				p.Stroke(ui.Rect{X: cx - bw*0.5, Y: oy + by, W: bw, H: boxH}, t.Accent.Alpha(0.6), 8, 1.3)
			}
		}
		// 消息箭头
		for i, m := range d.Messages {
			y := oy + topBoxY + boxH + 34 + float32(i)*44
			if m.Note {
				continue
			}
			x0 := ox + actorX[m.From]
			x1 := ox + actorX[m.To]
			if math.Abs(float64(x1-x0)) < 2 {
				// 自调用环
				var lp ui.Path
				lp.MoveTo(x0, y-8).LineTo(x0+38, y-8).LineTo(x0+38, y+10).LineTo(x0, y+10)
				p.StrokePath(&lp, 1.4, t.Accent)
				drawArrowHead(p, x0+38, y+10, x0, y+10, t.Accent)
				continue
			}
			if m.Dashed {
				drawDashedLine(p, x0, y, x1, y, 1.4, t.TextMuted)
			} else {
				var lp ui.Path
				lp.MoveTo(x0, y).LineTo(x1, y)
				p.StrokePath(&lp, 1.5, t.Accent)
			}
			drawArrowHead(p, x0, y, x1, y, t.Accent)
		}
	})
	canvas.Children(func() {
		for _, name := range d.Actors {
			cx := actorX[name]
			bw := min(colStep-16, max(float32(84), estimateTextWidth(name, 12)+22))
			for _, by := range []float32{topBoxY, botBoxY} {
				ui.Row(c).Absolute().Left(cx - bw*0.5).Top(by).Width(bw).Height(boxH).
					Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Text(c, name).FontSize(12).Bold().TextColor(t.Text).SingleLine()
				})
			}
		}
		for i, m := range d.Messages {
			y := topBoxY + boxH + 34 + float32(i)*44
			if m.Note {
				cx := actorX[m.From]
				nw := max(float32(110), estimateTextWidth(m.Label, 11)+20)
				ui.Row(c).Absolute().Left(cx - nw*0.5).Top(y - 12).Width(nw).Height(24).
					Justify(ui.Center).AlignItems(ui.Center).Radius(6).
					Background(t.Warning.Alpha(0.14)).Border(1, t.Warning.Alpha(0.5)).Children(func() {
					ui.Text(c, m.Label).FontSize(11).TextColor(t.Text).SingleLine()
				})
				continue
			}
			x0, x1 := actorX[m.From], actorX[m.To]
			mx := (x0 + x1) * 0.5
			if math.Abs(float64(x1-x0)) < 2 {
				mx = x0 + 52
			}
			lw := max(float32(60), estimateTextWidth(m.Label, 11)+12)
			ui.Row(c).Absolute().Left(mx - lw*0.5).Top(y - 20).Width(lw).Height(18).
				Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Text(c, m.Label).FontSize(11).TextColor(t.Text).SingleLine()
			})
		}
	})
}

func renderMermaidPieCanvas(c *ui.Context, keyLine int, d MermaidDiagram, t *ui.Theme) {
	if len(d.Slices) == 0 {
		return
	}
	palette := []ui.Color{
		ui.Hex("#3B82F6"), ui.Hex("#10B981"), ui.Hex("#F59E0B"),
		ui.Hex("#8B5CF6"), ui.Hex("#EC4899"), ui.Hex("#06B6D4"),
		ui.Hex("#EF4444"), ui.Hex("#6366F1"),
	}
	var total float64
	for _, sl := range d.Slices {
		total += sl.Value
	}
	if total <= 0 {
		return
	}

	ui.Row(c.Key(fmt.Sprintf("mmd-pie-%d", keyLine))).Gap(28).AlignItems(ui.Center).Children(func() {
		pieSize := float32(176)
		pieBox := ui.Box(c).Size(pieSize, pieSize).Shrink(0)
		pieBox.Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
			rad := min(r.W, r.H)*0.5 - 6
			startAng := -math.Pi / 2
			for i, sl := range d.Slices {
				sweep := (sl.Value / total) * 2 * math.Pi
				endAng := startAng + sweep
				var path ui.Path
				path.MoveTo(cx, cy)
				steps := max(12, int(sweep*24))
				for k := 0; k <= steps; k++ {
					a := startAng + sweep*float64(k)/float64(steps)
					px := cx + float32(math.Cos(a))*rad
					py := cy + float32(math.Sin(a))*rad
					path.LineTo(px, py)
				}
				path.Close()
				p.FillPath(&path, palette[i%len(palette)])
				p.StrokePath(&path, 1.2, t.Background)
				startAng = endAng
			}
		})

		ui.Column(c).Gap(7).Children(func() {
			for i, sl := range d.Slices {
				pct := sl.Value / total * 100
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(10, 10).Radius(3).Background(palette[i%len(palette)]).Shrink(0)
					ui.Text(c, fmt.Sprintf("%s  %.1f%%", sl.Label, pct)).FontSize(12.5).TextColor(t.Text).SingleLine()
				})
			}
		})
	})
}

func computeEdgeEndpoints(u, v *mermaidNode, dir string) (x0, y0, x1, y1 float32) {
	ucx, ucy := u.X+u.W*0.5, u.Y+u.H*0.5
	vcx, vcy := v.X+v.W*0.5, v.Y+v.H*0.5
	if dir == "LR" || dir == "RL" {
		if vcx >= ucx {
			return u.X + u.W, ucy, v.X, vcy
		}
		return u.X, ucy, v.X + v.W, vcy
	}
	if vcy >= ucy {
		return ucx, u.Y + u.H, vcx, v.Y
	}
	return ucx, u.Y, vcx, v.Y + v.H
}

func drawArrowHead(p *ui.Painter, x0, y0, x1, y1 float32, col ui.Color) {
	ang := math.Atan2(float64(y1-y0), float64(x1-x0))
	headLen := float64(8.5)
	spread := float64(0.45)
	ax := x1 - float32(math.Cos(ang-spread)*headLen)
	ay := y1 - float32(math.Sin(ang-spread)*headLen)
	bx := x1 - float32(math.Cos(ang+spread)*headLen)
	by := y1 - float32(math.Sin(ang+spread)*headLen)
	var ap ui.Path
	ap.MoveTo(x1, y1).LineTo(ax, ay).LineTo(bx, by).Close()
	p.FillPath(&ap, col)
}

func drawDashedLine(p *ui.Painter, x0, y0, x1, y1, width float32, col ui.Color) {
	dist := float32(math.Hypot(float64(x1-x0), float64(y1-y0)))
	if dist <= 0.5 {
		return
	}
	dash := float32(5.5)
	gap := float32(4.0)
	ux := (x1 - x0) / dist
	uy := (y1 - y0) / dist
	for d := float32(0); d < dist; d += dash + gap {
		end := min(dist, d+dash)
		var seg ui.Path
		seg.MoveTo(x0+ux*d, y0+uy*d).LineTo(x0+ux*end, y0+uy*end)
		p.StrokePath(&seg, width, col)
	}
}
