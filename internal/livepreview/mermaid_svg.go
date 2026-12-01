package livepreview

import (
	"fmt"
	"html"
	"math"
	"strings"
)

// RenderMermaidSVG 将 Mermaid 源码直接渲染为自包含纯矢量 SVG 字符串，
// 供 HTML / PDF 导出零外部依赖（无需引入 mermaid.js 或浏览器脚本）即可完整展示图表。
func RenderMermaidSVG(src string, dark bool) string {
	d := ParseMermaid(src)
	if d.Kind == MermaidUnknown {
		return ""
	}
	bg := "#FAFAF9"
	nodeFill := "#FFFFFF"
	nodeBorder := "#3B82F6"
	diamondFill := "#EFF6FF"
	textCol := "#1F2937"
	mutedCol := "#6B7280"
	edgeCol := "#64748B"
	if dark {
		bg = "#1E222A"
		nodeFill = "#252B36"
		nodeBorder = "#60A5FA"
		diamondFill = "#1E3A5F"
		textCol = "#E5E7EB"
		mutedCol = "#9CA3AF"
		edgeCol = "#94A3B8"
	}

	var sb strings.Builder
	switch d.Kind {
	case MermaidFlowchart, MermaidState:
		w := max(float32(280), d.CanvasW)
		h := max(float32(140), d.CanvasH)
		fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.1f %.1f" width="%.0f" height="%.0f" style="max-width:100%%;height:auto;background:%s;border-radius:10px;">`,
			w, h, w, h, bg)
		fmt.Fprintf(&sb, `<defs><marker id="mmd-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M 0 1 L 10 5 L 0 9 z" fill="%s"/></marker></defs>`, edgeCol)
		// 连线
		for _, e := range d.Edges {
			u := d.NodeByID[e.From]
			v := d.NodeByID[e.To]
			if u == nil || v == nil {
				continue
			}
			x0, y0, x1, y1 := computeEdgeEndpoints(u, v, d.Direction)
			mx, my := (x0+x1)*0.5, (y0+y1)*0.5
			var pathD string
			if d.Direction == "LR" || d.Direction == "RL" {
				pathD = fmt.Sprintf("M %.1f %.1f C %.1f %.1f, %.1f %.1f, %.1f %.1f", x0, y0, mx, y0, mx, y1, x1, y1)
			} else {
				pathD = fmt.Sprintf("M %.1f %.1f C %.1f %.1f, %.1f %.1f, %.1f %.1f", x0, y0, x0, my, x1, my, x1, y1)
			}
			sw := "1.5"
			col := edgeCol
			if e.Thick {
				sw = "2.5"
				col = nodeBorder
			}
			dash := ""
			if e.Dashed {
				dash = ` stroke-dasharray="5,4"`
			}
			marker := ` marker-end="url(#mmd-arrow)"`
			if e.NoHead {
				marker = ""
			}
			fmt.Fprintf(&sb, `<path d="%s" fill="none" stroke="%s" stroke-width="%s"%s%s/>`, pathD, col, sw, dash, marker)
			if e.Label != "" {
				lw := estimateTextWidth(e.Label, 11) + 14
				fmt.Fprintf(&sb, `<rect x="%.1f" y="%.1f" width="%.1f" height="20" rx="10" fill="%s" stroke="%s" stroke-width="0.9"/>`,
					mx-lw*0.5, my-10, lw, nodeFill, edgeCol)
				fmt.Fprintf(&sb, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-size="11" fill="%s" font-family="sans-serif">%s</text>`,
					mx, my, mutedCol, html.EscapeString(e.Label))
			}
		}
		// 节点
		for _, n := range d.Nodes {
			cx, cy := n.X+n.W*0.5, n.Y+n.H*0.5
			switch n.Shape {
			case shapeDiamond:
				fmt.Fprintf(&sb, `<polygon points="%.1f,%.1f %.1f,%.1f %.1f,%.1f %.1f,%.1f" fill="%s" stroke="%s" stroke-width="1.4"/>`,
					cx, n.Y, n.X+n.W, cy, cx, n.Y+n.H, n.X, cy, diamondFill, nodeBorder)
			case shapeCircle:
				rad := min(n.W, n.H) * 0.5
				fmt.Fprintf(&sb, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s" stroke="%s" stroke-width="1.4"/>`,
					cx, cy, rad, diamondFill, nodeBorder)
			case shapeStadium:
				fmt.Fprintf(&sb, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="%.1f" fill="%s" stroke="%s" stroke-width="1.4"/>`,
					n.X, n.Y, n.W, n.H, n.H*0.5, nodeFill, nodeBorder)
			case shapeRound:
				fmt.Fprintf(&sb, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="10" fill="%s" stroke="%s" stroke-width="1.4"/>`,
					n.X, n.Y, n.W, n.H, nodeFill, nodeBorder)
			default:
				fmt.Fprintf(&sb, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6" fill="%s" stroke="%s" stroke-width="1.4"/>`,
					n.X, n.Y, n.W, n.H, nodeFill, nodeBorder)
			}
			fmt.Fprintf(&sb, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-size="12.5" font-weight="600" fill="%s" font-family="sans-serif">%s</text>`,
				cx, cy, textCol, html.EscapeString(n.Label))
		}
		sb.WriteString(`</svg>`)

	case MermaidSequence:
		w := max(float32(360), d.CanvasW)
		h := max(float32(180), d.CanvasH)
		colStep := (w - 60) / float32(max(1, len(d.Actors)))
		if colStep < 120 {
			colStep = 120
		}
		actorX := make(map[string]float32, len(d.Actors))
		for i, name := range d.Actors {
			actorX[name] = 30 + colStep*(float32(i)+0.5)
		}
		topBoxY, boxH := float32(12), float32(34)
		botBoxY := h - boxH - 12
		fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.1f %.1f" width="%.0f" height="%.0f" style="max-width:100%%;height:auto;background:%s;border-radius:10px;">`,
			w, h, w, h, bg)
		fmt.Fprintf(&sb, `<defs><marker id="mmd-seq-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto"><path d="M 0 1 L 10 5 L 0 9 z" fill="%s"/></marker></defs>`, nodeBorder)
		for _, name := range d.Actors {
			cx := actorX[name]
			bw := min(colStep-16, max(float32(84), estimateTextWidth(name, 12)+22))
			fmt.Fprintf(&sb, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="1.1" stroke-dasharray="5,4"/>`, cx, topBoxY+boxH, cx, botBoxY, edgeCol)
			for _, by := range []float32{topBoxY, botBoxY} {
				fmt.Fprintf(&sb, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="8" fill="%s" stroke="%s" stroke-width="1.3"/>`, cx-bw*0.5, by, bw, boxH, nodeFill, nodeBorder)
				fmt.Fprintf(&sb, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-size="12" font-weight="600" fill="%s" font-family="sans-serif">%s</text>`, cx, by+boxH*0.5, textCol, html.EscapeString(name))
			}
		}
		for i, m := range d.Messages {
			y := topBoxY + boxH + 34 + float32(i)*44
			if m.Note {
				cx := actorX[m.From]
				nw := max(float32(110), estimateTextWidth(m.Label, 11)+20)
				fmt.Fprintf(&sb, `<rect x="%.1f" y="%.1f" width="%.1f" height="24" rx="6" fill="#FEF3C7" stroke="#F59E0B" stroke-width="1"/>`, cx-nw*0.5, y-12, nw)
				fmt.Fprintf(&sb, `<text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="central" font-size="11" fill="#1F2937" font-family="sans-serif">%s</text>`, cx, y, html.EscapeString(m.Label))
				continue
			}
			x0, x1 := actorX[m.From], actorX[m.To]
			dash := ""
			if m.Dashed {
				dash = ` stroke-dasharray="5,4"`
			}
			fmt.Fprintf(&sb, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="1.5"%s marker-end="url(#mmd-seq-arrow)"/>`, x0, y, x1, y, nodeBorder, dash)
			fmt.Fprintf(&sb, `<text x="%.1f" y="%.1f" text-anchor="middle" font-size="11" fill="%s" font-family="sans-serif">%s</text>`, (x0+x1)*0.5, y-6, textCol, html.EscapeString(m.Label))
		}
		sb.WriteString(`</svg>`)

	case MermaidPie:
		var total float64
		for _, sl := range d.Slices {
			total += sl.Value
		}
		if total <= 0 {
			return ""
		}
		colors := []string{"#3B82F6", "#10B981", "#F59E0B", "#8B5CF6", "#EC4899", "#06B6D4", "#EF4444", "#6366F1"}
		w, h := float32(520), max(float32(210), float32(len(d.Slices)*26+56))
		fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.1f %.1f" width="%.0f" height="%.0f" style="max-width:100%%;height:auto;background:%s;border-radius:10px;">`, w, h, w, h, bg)
		cx, cy, rad := 105.0, float64(h)*0.5, 76.0
		ang := -math.Pi / 2
		for i, sl := range d.Slices {
			sweep := (sl.Value / total) * 2 * math.Pi
			endAng := ang + sweep
			x1, y1 := cx+math.Cos(ang)*rad, cy+math.Sin(ang)*rad
			x2, y2 := cx+math.Cos(endAng)*rad, cy+math.Sin(endAng)*rad
			largeArc := 0
			if sweep > math.Pi {
				largeArc = 1
			}
			fmt.Fprintf(&sb, `<path d="M %.1f %.1f L %.1f %.1f A %.1f %.1f 0 %d 1 %.1f %.1f Z" fill="%s" stroke="%s" stroke-width="1.4"/>`,
				cx, cy, x1, y1, rad, rad, largeArc, x2, y2, colors[i%len(colors)], bg)
			ly := 36.0 + float64(i)*24.0
			fmt.Fprintf(&sb, `<rect x="220" y="%.1f" width="12" height="12" rx="3" fill="%s"/>`, ly-6, colors[i%len(colors)])
			fmt.Fprintf(&sb, `<text x="240" y="%.1f" dominant-baseline="central" font-size="12.5" fill="%s" font-family="sans-serif">%s  %.1f%%</text>`,
				ly, textCol, html.EscapeString(sl.Label), sl.Value/total*100)
			ang = endAng
		}
		sb.WriteString(`</svg>`)
	}
	return sb.String()
}
