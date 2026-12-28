package livepreview

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type blockAnnotationCtx struct {
	enabled    bool
	notes      []annotations.Note
	activeID   string
	onAnnotate func(kind annotations.TargetKind, line int, quote string)
	onSelect   func(noteID string)
}

// HighlightAccentColor 返回各荧光笔预设的柔雅编辑纸感强调色（用于卡片色条、色点与徽章）。
func HighlightAccentColor(colorName string) ui.Color {
	switch annotations.NormalizeColor(colorName) {
	case annotations.ColorGreen:
		return ui.Hex("#4EAD75")
	case annotations.ColorBlue:
		return ui.Hex("#5B8DEF")
	case annotations.ColorPink:
		return ui.Hex("#DF6B93")
	case annotations.ColorPurple:
		return ui.Hex("#9B7BEA")
	default: // yellow
		return ui.Hex("#E5A93C")
	}
}

// HighlightBgColor 返回论文正文中的柔和半透明荧光笔高亮底色（自动适配亮/暗主题与选中激活态）。
func HighlightBgColor(colorName string, dark bool, active bool) ui.Color {
	var base ui.Color
	switch annotations.NormalizeColor(colorName) {
	case annotations.ColorGreen:
		base = ui.Hex("#4ADE80")
	case annotations.ColorBlue:
		base = ui.Hex("#60A5FA")
	case annotations.ColorPink:
		base = ui.Hex("#F472B6")
	case annotations.ColorPurple:
		base = ui.Hex("#C084FC")
	default:
		base = ui.Hex("#FACC15")
	}
	alpha := float32(0.22)
	if dark {
		alpha = 0.19
	}
	if active {
		alpha += 0.12
	}
	return base.Alpha(alpha)
}

func (ctx blockAnnotationCtx) hasActive() bool {
	if ctx.activeID == "" {
		return false
	}
	for _, n := range ctx.notes {
		if n.ID == ctx.activeID {
			return true
		}
	}
	return false
}

func (ctx blockAnnotationCtx) borderColor() (ui.Color, bool) {
	if !ctx.enabled || len(ctx.notes) == 0 {
		return ui.Transparent, false
	}
	accent := HighlightAccentColor(ctx.notes[0].Color)
	if ctx.hasActive() {
		return accent.Alpha(0.85), true
	}
	return accent.Alpha(0.55), true
}

func renderBlockCommentButton(
	c *ui.Context,
	key string,
	kind annotations.TargetKind,
	line int,
	quote string,
	annCtx blockAnnotationCtx,
	visible bool,
) bool {
	if !annCtx.enabled || (annCtx.onAnnotate == nil && annCtx.onSelect == nil) {
		return false
	}
	count := len(annCtx.notes)
	if count == 0 && !visible {
		return false
	}
	t := c.Theme()
	tip := i18n.T("添加评价/注释", "Add annotation")
	if count > 0 {
		tip = i18n.Tf("查看或新增注释（已有 %d 条）", "View or add annotations (%d)", count)
	}
	btn := ui.Button(c.Key(key), "").KeepFocus().Label(tip).
		Padding(3, 6).Radius(6).Center().Border(0, ui.Transparent)
	if count > 0 {
		accent := HighlightAccentColor(annCtx.notes[0].Color)
		btn.Background(accent.Alpha(0.14)).TextColor(accent).Border(0.8, accent.Alpha(0.35))
		if btn.Hovered() {
			btn.Background(accent.Alpha(0.24))
		}
	} else {
		btn.Background(ui.Transparent).TextColor(t.TextMuted.Alpha(0.62))
		if btn.Hovered() {
			btn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
		}
	}
	btn.Children(func() {
		ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Comment).FontSize(12.5)
			if count > 0 {
				ui.Text(c, fmt.Sprintf("%d", count)).FontSize(10.5).Bold()
			}
		})
	})
	if btn.Clicked() {
		if count > 0 && annCtx.onSelect != nil {
			annCtx.onSelect(annCtx.notes[0].ID)
		} else if annCtx.onAnnotate != nil {
			annCtx.onAnnotate(kind, line, quote)
		}
		return true
	}
	return false
}

// MarkdownNoteRenderOpts 配置批注卡片内部完整 Markdown（含公式、代码、图片）的 GPU 渲染参数。
type MarkdownNoteRenderOpts struct {
	FontFamily     string
	FontSize       float32
	BaseDir        string
	ThemeSpec      themes.Spec
	UIState        *InteractiveState
	OnOpenLink     func(string)
	OnAssetLoaded  func()
	OnOpenLightbox func(src ui.ImageSource, title string, width, height int)
	KeyPrefix      string
}

// NoteBlockKind 表示批注正文中可独立原地即时渲染的语义块类型。
type NoteBlockKind uint8

const (
	NoteBlockPara NoteBlockKind = iota
	NoteBlockMath
	NoteBlockCode
	NoteBlockImage
	NoteBlockTable
)

// NoteBlock 描述批注正文中的一个独立语义块（段落 / $$公式块$$ / 围栏代码块 / 图片）。
type NoteBlock struct {
	Kind NoteBlockKind
	Raw  string
}

// SplitNoteBlocks 将批注 Markdown 正文拆分为可逐块即时渲染与原地编辑的语义块列表。
// 当正文为空时返回单个空段落块，便于用户直接点击就地输入。
func SplitNoteBlocks(body string) []NoteBlock {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	if strings.TrimSpace(normalized) == "" {
		return []NoteBlock{{Kind: NoteBlockPara, Raw: ""}}
	}
	lines := strings.Split(normalized, "\n")
	var out []NoteBlock
	var paraBuf []string
	flushPara := func() {
		if len(paraBuf) == 0 {
			return
		}
		raw := strings.TrimSpace(strings.Join(paraBuf, "\n"))
		paraBuf = nil
		if raw != "" {
			out = append(out, NoteBlock{Kind: NoteBlockPara, Raw: raw})
		}
	}

	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			if len(paraBuf) > 0 {
				paraBuf = append(paraBuf, "")
			}
			continue
		}
		// 1. 围栏代码块 ``` / ~~~
		if marker, cnt, _, ok := FencePrefix(trimmed); ok {
			flushPara()
			end := len(lines) - 1
			for j := i + 1; j < len(lines); j++ {
				if IsClosingFence(strings.TrimSpace(lines[j]), marker, cnt) {
					end = j
					break
				}
			}
			out = append(out, NoteBlock{Kind: NoteBlockCode, Raw: strings.Join(lines[i:end+1], "\n")})
			i = end
			continue
		}
		// 2. 块级数学公式 $$ ... $$
		if strings.HasPrefix(trimmed, "$$") {
			flushPara()
			end := i
			if !(len(trimmed) > 4 && strings.HasSuffix(trimmed, "$$")) {
				for j := i + 1; j < len(lines); j++ {
					end = j
					if strings.HasSuffix(strings.TrimSpace(lines[j]), "$$") {
						break
					}
				}
			}
			out = append(out, NoteBlock{Kind: NoteBlockMath, Raw: strings.Join(lines[i:end+1], "\n")})
			i = end
			continue
		}
		// 2.5 GFM 表格 | ... |
		if strings.HasPrefix(trimmed, "|") && i+1 < len(lines) && isTableDelimiter(lines[i+1]) {
			flushPara()
			end := i + 1
			for end+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[end+1]), "|") {
				end++
			}
			out = append(out, NoteBlock{Kind: NoteBlockTable, Raw: strings.Join(lines[i:end+1], "\n")})
			i = end
			continue
		}
		// 3. 独立图片行 ![alt](src) 或 <img>
		if _, ok := parseMarkdownImageLine(trimmed); ok {
			flushPara()
			out = append(out, NoteBlock{Kind: NoteBlockImage, Raw: trimmed})
			continue
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "<img") {
			if _, ok := parseHTMLImageTag(trimmed); ok {
				flushPara()
				out = append(out, NoteBlock{Kind: NoteBlockImage, Raw: trimmed})
				continue
			}
		}
		paraBuf = append(paraBuf, raw)
	}
	flushPara()
	if len(out) == 0 {
		return []NoteBlock{{Kind: NoteBlockPara, Raw: ""}}
	}
	return out
}

// JoinNoteBlocks 将多个语义块规范拼回批注 Markdown 正文。
func JoinNoteBlocks(blocks []NoteBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if t := strings.TrimSpace(b.Raw); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

// RenderMarkdownNoteBlock 以极简去边框风格原地渲染批注内的单个语义块（段落 / 公式 / 代码 / 图片）。
func RenderMarkdownNoteBlock(c *ui.Context, blk NoteBlock, opts MarkdownNoteRenderOpts) {
	t := c.Theme()
	fs := opts.FontSize
	if fs <= 0 {
		fs = 13
	}
	fontFamily := strings.TrimSpace(opts.FontFamily)
	if fontFamily == "" {
		fontFamily = ProseFont
	}
	codeCol := opts.ThemeSpec.TokInline
	if codeCol.A == 0 {
		codeCol = t.Accent
	}
	codeBg := opts.ThemeSpec.InlineCodeBg
	if codeBg.A == 0 {
		codeBg = codeCol.Alpha(0.11)
	}
	lhPx, _ := RoundedLineMetrics(fs, 1.60)
	inlineOpts := inlineRichOpts{
		FontFamily:            fontFamily,
		FontSize:              fs,
		TextColor:             t.Text,
		CodeColor:             codeCol,
		CodeBg:                codeBg,
		AccentColor:           t.Accent,
		Align:                 ui.Start,
		FixedLineHeight:       lhPx,
		MatchEditorInlineCode: true,
	}

	raw := strings.TrimSpace(strings.ReplaceAll(blk.Raw, "\r\n", "\n"))
	if raw == "" {
		ui.Text(c, i18n.T("点击直接写批注，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Click to write note (supports Markdown / $math$ / Ctrl+V image)…")).
			Font(fontFamily).FontSize(fs - 0.5).FixedLineHeight(lhPx).TextColor(t.TextMuted.Alpha(0.68))
		return
	}

	switch blk.Kind {
	case NoteBlockCode:
		renderNoteCodeBlock(c, opts.KeyPrefix+"-code", raw, fs, t)
		return

	case NoteBlockMath:
		expr := extractDisplayMathExpr(raw)
		ui.Box(c).FillWidth().Padding(4, 0).Children(func() {
			renderCompactNoteMathCard(c, opts.KeyPrefix+"-math", expr, fs, false, t)
		})
		return

	case NoteBlockTable:
		ui.Box(c).FillWidth().Padding(4, 0).Children(func() {
			renderNoteTable(c, opts.KeyPrefix+"-tbl", strings.Split(raw, "\n"), fs, fontFamily, inlineOpts, t, opts.OnOpenLink)
		})
		return

	case NoteBlockImage:
		if imgSpec, ok := parseMarkdownImageLine(raw); ok {
			ui.Box(c).FillWidth().Padding(4, 0).Children(func() {
				renderNoteImage(c, opts.KeyPrefix+"-img", imgSpec, opts)
			})
			return
		}
		if strings.HasPrefix(strings.ToLower(raw), "<img") {
			if imgSpec, ok := parseHTMLImageTag(raw); ok {
				ui.Box(c).FillWidth().Padding(4, 0).Children(func() {
					renderNoteImage(c, opts.KeyPrefix+"-himg", imgSpec, opts)
				})
				return
			}
		}
	}

	// 普通段落 / 标题 / 引用 / 列表（与 CompactNote 编辑态像素级对齐，无额外行间距）
	lines := strings.Split(raw, "\n")
	ui.Column(c).FillWidth().Gap(0).Children(func() {
		for idx, ln := range lines {
			trimmed := strings.TrimSpace(ln)
			if trimmed == "" {
				ui.Box(c).FillWidth().Height(6)
				continue
			}
			renderNoteTextLine(c, fmt.Sprintf("%s-p-%d", opts.KeyPrefix, idx), ln, fs, fontFamily, inlineOpts, t, opts.OnOpenLink)
		}
	})
}

func renderNoteCodeBlock(c *ui.Context, key, raw string, fs float32, t *ui.Theme) {
	lines := strings.Split(raw, "\n")
	lang := ""
	codeBody := raw
	if marker, cnt, l, ok := FencePrefix(strings.TrimSpace(lines[0])); ok {
		lang = l
		end := len(lines)
		if end > 1 && IsClosingFence(strings.TrimSpace(lines[end-1]), marker, cnt) {
			end--
		}
		if end > 1 {
			codeBody = strings.Join(lines[1:end], "\n")
		} else {
			codeBody = ""
		}
	}
	codeFontSize := max(float32(11), fs-1)
	ui.Box(c).FillWidth().Padding(4, 0).Children(func() {
		ui.Column(c.Key(key)).FillWidth().
			Padding(7, 10).Gap(3).Radius(6).Background(t.Surface).Children(func() {
			if lang != "" {
				ui.Text(c, lang).Font(MonoFont).FontSize(max(float32(9), fs-2.5)).TextColor(t.TextMuted.Alpha(0.75))
			}
			ui.Text(c, codeBody).Font(MonoFont).FontSize(codeFontSize).TextColor(t.Text).LineHeight(1.5)
		})
	})
}

func extractDisplayMathExpr(raw string) string {
	expr := strings.TrimSpace(raw)
	expr = strings.TrimPrefix(expr, "$$")
	expr = strings.TrimSuffix(expr, "$$")
	return strings.TrimSpace(expr)
}

func renderNoteTable(c *ui.Context, key string, tableLines []string, fs float32, fontFamily string, inlineOpts inlineRichOpts, t *ui.Theme, onOpenLink func(string)) bool {
	td := ParseTable(tableLines)
	cols := len(td.Headers)
	if cols == 0 {
		return false
	}
	cellFont := max(float32(11.5), fs*0.91)
	cellLHPx, _ := RoundedLineMetrics(cellFont, 1.45)
	const (
		cellPadV float32 = 5
		cellPadH float32 = 8
	)

	var linkHandled bool
	renderCell := func(cellKey string, colIdx int, colW float32, text string, isHeader bool) {
		al := AlignLeft
		if colIdx < len(td.Aligns) {
			al = td.Aligns[colIdx]
		}
		cOpts := inlineOpts
		cOpts.FontSize = cellFont
		cOpts.FixedLineHeight = cellLHPx
		cOpts.BoldBase = isHeader
		cOpts.Align = alignToUI(al)
		cOpts.BreakLongTokens = true
		cellEl := ui.Column(c.Key(cellKey)).Width(colW).Shrink(0).MinWidth(0).
			Padding(cellPadV, cellPadH).Gap(2).AlignItems(ui.Start).Justify(ui.Start)
		if colIdx > 0 {
			cellEl.BorderWidth(0, 0, 0, 1).BorderColor(t.Border.Alpha(0.45))
		}
		cellEl.Children(func() {
			visLines := splitCellVisualLines(text)
			for li, vln := range visLines {
				if strings.TrimSpace(vln) == "" {
					ui.Box(c).Height(cellLHPx)
					continue
				}
				var lnURL string
				rowEl := ui.Row(c.Key(fmt.Sprintf("%s-l%d", cellKey, li))).FillWidth().Justify(alignToUI(al))
				rowEl.Children(func() {
					_, lnURL = renderInlineMarkdownText(c, vln, cOpts)
				})
				if lnURL != "" && onOpenLink != nil && len(parseInlineMarkdownSegs(vln)) == 1 && rowEl.Clicked() {
					onOpenLink(lnURL)
					linkHandled = true
				}
			}
		})
	}

	wrap := ui.Box(c.Key(key + "-wrap")).FillWidth()
	availW := wrap.LayoutBounds().W - 2
	colWidths, totalW, needsHScroll := resolveCompactNoteTableWidths(c, td, availW, fontFamily, cellFont, cellPadH)
	if availW <= 0 {
		wrap.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if r.W > 2 && totalW > r.W-2 {
				p.AnimationFrame()
			}
		})
	}
	wrap.Children(func() {
		ui.ScrollHorizontal(c.Key(key + "-hscroll")).FillWidth().Scrollbars(needsHScroll).Children(func() {
			ui.Column(c.Key(key)).Width(totalW).Shrink(0).
				Radius(6).Border(1, t.Border.Alpha(0.75)).Clip().Children(func() {
				ui.Row(c.Key(key + "-hdr")).FillWidth().Background(t.Surface).AlignItems(ui.Stretch).Children(func() {
					for j := 0; j < cols; j++ {
						renderCell(fmt.Sprintf("%s-h-%d", key, j), j, colWidths[j], td.Headers[j], true)
					}
				})
				for rIdx, row := range td.Rows {
					ui.Row(c.Key(fmt.Sprintf("%s-r-%d", key, rIdx))).FillWidth().AlignItems(ui.Stretch).
						BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.45)).Children(func() {
						for j := 0; j < cols; j++ {
							val := ""
							if j < len(row) {
								val = row[j]
							}
							renderCell(fmt.Sprintf("%s-c-%d-%d", key, rIdx, j), j, colWidths[j], val, false)
						}
					})
				}
			})
		})
	})
	return linkHandled
}

// PaintTextAnnotationDecorations draws Underline, Wavy, and Strike strokes over TargetText annotations.
// StyleHighlight continues to paint via editor.TextBackgrounds underneath text.
func PaintTextAnnotationDecorations(p *ui.Painter, bounds ui.Rect, ed *editor.State, notes []annotations.Note, activeID string) {
	if p == nil || ed == nil || ed.Buffer == nil || len(notes) == 0 || bounds.H <= 0 {
		return
	}
	b := ed.Buffer
	bufLen := b.Len()
	if bufLen <= 0 {
		return
	}
	type segRect struct{ x0, x1, y, h float32 }
	emitStroke := func(style string, sr segRect, col ui.Color, active bool) {
		if sr.x1 <= sr.x0 || sr.h <= 0 {
			return
		}
		if sr.y+sr.h < -4 || sr.y > bounds.H+4 || sr.x1 < -4 || sr.x0 > bounds.W+4 {
			return
		}
		bx0 := bounds.X + sr.x0
		bx1 := bounds.X + sr.x1
		by := bounds.Y + sr.y
		switch style {
		case annotations.StyleUnderline:
			lw := float32(1.8)
			if active {
				lw = 2.4
			}
			y := by + sr.h - 2
			p.Line(bx0, y, bx1, y, lw, col)
		case annotations.StyleStrike:
			lw := float32(1.6)
			if active {
				lw = 2.2
			}
			y := by + sr.h*0.54
			p.Line(bx0, y, bx1, y, lw, col)
		case annotations.StyleWavy:
			lw := float32(1.5)
			if active {
				lw = 2.0
			}
			drawNoteWavyLine(p, bx0, by+sr.h-2, bx1-bx0, lw, col)
		}
	}

	for _, n := range notes {
		if n.Kind != annotations.TargetText {
			continue
		}
		style := annotations.NormalizeStyle(n.Style)
		if style == annotations.StyleHighlight {
			continue
		}
		sOff := max(0, min(n.StartOffset, bufLen))
		eOff := max(0, min(n.EndOffset, bufLen))
		if eOff <= sOff {
			continue
		}
		col := HighlightAccentColor(n.Color)
		active := activeID != "" && n.ID == activeID
		r0, ok0 := ed.Rect(sOff)
		r1, ok1 := ed.Rect(eOff)
		if ok0 && ok1 {
			if r1.Y < -4 && r0.Y < -4 {
				continue
			}
			if r0.Y > bounds.H+4 && r1.Y > bounds.H+4 {
				continue
			}
			if r1.Y >= r0.Y-2 && r1.Y <= r0.Y+2 && r1.X > r0.X {
				emitStroke(style, segRect{x0: r0.X, x1: r1.X, y: r0.Y, h: r0.H}, col, active)
				continue
			}
		}
		// Multi-line or soft-wrapped fallback: merge consecutive runes sharing one visual row.
		slice := b.Slice(sOff, eOff)
		var hasCur bool
		var cur segRect
		flush := func() {
			if hasCur {
				emitStroke(style, cur, col, active)
				hasCur = false
			}
		}
		off := sOff
		for len(slice) > 0 {
			r, sz := utf8.DecodeRuneInString(slice)
			if r == '\n' || r == '\r' {
				flush()
				slice = slice[sz:]
				off += sz
				continue
			}
			ra, oka := ed.Rect(off)
			rb, okb := ed.Rect(off + sz)
			if oka && okb && rb.Y >= ra.Y-2 && rb.Y <= ra.Y+2 && rb.X > ra.X {
				if hasCur && ra.Y >= cur.y-2 && ra.Y <= cur.y+2 {
					cur.x0 = min(cur.x0, ra.X)
					cur.x1 = max(cur.x1, rb.X)
					cur.h = max(cur.h, ra.H)
				} else {
					flush()
					cur = segRect{x0: ra.X, x1: rb.X, y: ra.Y, h: ra.H}
					hasCur = true
				}
			} else if oka {
				glyphW := max(ra.W, ed.Font.Size*0.55)
				if r > 0x7F {
					glyphW = max(ra.W, ed.Font.Size*0.95)
				}
				if hasCur && ra.Y >= cur.y-2 && ra.Y <= cur.y+2 {
					cur.x0 = min(cur.x0, ra.X)
					cur.x1 = max(cur.x1, ra.X+glyphW)
					cur.h = max(cur.h, ra.H)
				} else {
					flush()
					cur = segRect{x0: ra.X, x1: ra.X + glyphW, y: ra.Y, h: ra.H}
					hasCur = true
				}
				flush()
			}
			slice = slice[sz:]
			off += sz
		}
		flush()
	}
}

func drawNoteWavyLine(p *ui.Painter, x, y, w, strokeW float32, c ui.Color) {
	if w <= 2 {
		return
	}
	var path ui.Path
	path.MoveTo(x, y)
	const step float32 = 4
	up := true
	for cur := x; cur < x+w; cur += step {
		nx := min(x+w, cur+step)
		cy := y + 1.8
		if up {
			cy = y - 1.8
		}
		path.QuadTo((cur+nx)*0.5, cy, nx, y)
		up = !up
	}
	p.StrokePath(&path, strokeW, c)
}

func renderNoteTextLine(c *ui.Context, key, ln string, fs float32, fontFamily string, inlineOpts inlineRichOpts, t *ui.Theme, onOpenLink func(string)) bool {
	trimmed := strings.TrimSpace(ln)
	if m := reHeading.FindStringSubmatchIndex(trimmed); m != nil {
		lvl := m[3] - m[2]
		hText := strings.TrimSpace(trimmed[m[1]:])
		hSz := noteHeadingSize(lvl, fs)
		hLHPx, _ := RoundedLineMetrics(hSz, 1.45)
		hOpts := inlineOpts
		hOpts.FontSize = hSz
		hOpts.FixedLineHeight = hLHPx
		hOpts.BoldBase = true
		hOpts.TextColor = t.Text
		ui.Row(c.Key(key)).FillWidth().AlignItems(ui.Start).Children(func() {
			renderInlineMarkdownText(c, hText, hOpts)
		})
		return false
	}
	if m := reQuote.FindStringSubmatchIndex(ln); m != nil {
		qBody := ln[m[1]:]
		ui.Row(c.Key(key)).FillWidth().AlignItems(ui.Start).Gap(0).Children(func() {
			ui.Text(c, "▎ ").Font(fontFamily).FontSize(fs).FixedLineHeight(inlineOpts.FixedLineHeight).TextColor(t.Text.Alpha(0.55)).Shrink(0)
			renderInlineMarkdownText(c, qBody, inlineOpts)
		})
		return false
	}
	if m := reTask.FindStringSubmatchIndex(ln); m != nil {
		lead := ln[:m[3]]
		lead = strings.Replace(lead, "- ", "• ", 1)
		lead = strings.Replace(lead, "* ", "• ", 1)
		lead = strings.Replace(lead, "+ ", "• ", 1)
		bullet := "☐ "
		if strings.Contains(ln[m[4]:m[5]], "x") || strings.Contains(ln[m[4]:m[5]], "X") {
			bullet = "☑ "
		}
		itemBody := strings.TrimLeft(ln[m[5]:], " \t")
		prefix := strings.TrimSuffix(lead, "• ") + bullet
		ui.Row(c.Key(key)).FillWidth().AlignItems(ui.Start).Gap(0).Children(func() {
			ui.Text(c, prefix).Font(fontFamily).FontSize(fs).FixedLineHeight(inlineOpts.FixedLineHeight).TextColor(t.Accent).Shrink(0)
			renderInlineMarkdownText(c, itemBody, inlineOpts)
		})
		return false
	}
	if m := reBullet.FindStringSubmatchIndex(ln); m != nil {
		indent := ln[m[2]:m[3]]
		itemBody := ln[m[1]:]
		ui.Row(c.Key(key)).FillWidth().AlignItems(ui.Start).Gap(0).Children(func() {
			ui.Text(c, indent+"• ").Font(fontFamily).FontSize(fs).FixedLineHeight(inlineOpts.FixedLineHeight).TextColor(t.Text).Shrink(0)
			renderInlineMarkdownText(c, itemBody, inlineOpts)
		})
		return false
	}
	row := ui.Row(c.Key(key)).FillWidth().AlignItems(ui.Start)
	var linkTarget string
	row.Children(func() {
		_, linkTarget = renderInlineMarkdownText(c, ln, inlineOpts)
	})
	if linkTarget != "" && onOpenLink != nil && len(parseInlineMarkdownSegs(ln)) == 1 && row.Clicked() {
		onOpenLink(linkTarget)
		return true
	}
	return false
}

// RenderMarkdownNoteInteractive renders a note matching CompactNote editor metrics line-for-line
// and defers click callbacks with the original 0-based line index until after the container builds.
func RenderMarkdownNoteInteractive(c *ui.Context, body string, opts MarkdownNoteRenderOpts, onClickLine func(lineIdx int, isMath bool)) {
	t := c.Theme()
	fs := opts.FontSize
	if fs <= 0 {
		fs = 13
	}
	fontFamily := strings.TrimSpace(opts.FontFamily)
	if fontFamily == "" {
		fontFamily = ProseFont
	}
	codeCol := opts.ThemeSpec.TokInline
	if codeCol.A == 0 {
		codeCol = t.Accent
	}
	codeBg := opts.ThemeSpec.InlineCodeBg
	if codeBg.A == 0 {
		codeBg = codeCol.Alpha(0.11)
	}
	lhPx, _ := RoundedLineMetrics(fs, 1.60)
	inlineOpts := inlineRichOpts{
		FontFamily:            fontFamily,
		FontSize:              fs,
		TextColor:             t.Text,
		CodeColor:             codeCol,
		CodeBg:                codeBg,
		AccentColor:           t.Accent,
		Align:                 ui.Start,
		FixedLineHeight:       lhPx,
		MatchEditorInlineCode: true,
	}

	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var pendingClick bool
	var clickLine int
	var clickMath bool
	deferClick := func(ln int, isMath bool) {
		pendingClick = true
		clickLine = ln
		clickMath = isMath
	}

	ui.Column(c.Key(opts.KeyPrefix + "-interactive")).FillWidth().Gap(0).Children(func() {
		for i := 0; i < len(lines); i++ {
			raw := lines[i]
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				prevTrim := ""
				if i > 0 {
					prevTrim = strings.TrimSpace(lines[i-1])
				}
				nextTrim := ""
				if i+1 < len(lines) {
					nextTrim = strings.TrimSpace(lines[i+1])
				}
				blankH := lhPx
				if prevTrim != "" || nextTrim != "" {
					blankH = 6
				}
				lnIdx := i
				bEl := ui.Box(c.Key(fmt.Sprintf("%s-blank-%d", opts.KeyPrefix, i))).FillWidth().Height(blankH).Cursor(ui.CursorText)
				if bEl.Clicked() {
					deferClick(lnIdx, false)
				}
				continue
			}

			if marker, cnt, _, ok := FencePrefix(trimmed); ok {
				end := len(lines) - 1
				for j := i + 1; j < len(lines); j++ {
					if IsClosingFence(strings.TrimSpace(lines[j]), marker, cnt) {
						end = j
						break
					}
				}
				lnIdx := i
				rawBlk := strings.Join(lines[i:end+1], "\n")
				bEl := ui.Box(c.Key(fmt.Sprintf("%s-code-wrap-%d", opts.KeyPrefix, i))).FillWidth().Cursor(ui.CursorText)
				bEl.Children(func() {
					renderNoteCodeBlock(c, fmt.Sprintf("%s-code-%d", opts.KeyPrefix, lnIdx), rawBlk, fs, t)
				})
				if bEl.Clicked() {
					deferClick(lnIdx, false)
				}
				i = end
				continue
			}

			if strings.HasPrefix(trimmed, "$$") {
				end := i
				closed := false
				if len(trimmed) > 4 && strings.HasSuffix(trimmed, "$$") && strings.TrimSpace(trimmed[2:len(trimmed)-2]) != "" {
					closed = true
				} else if trimmed == "$$" || !strings.HasSuffix(trimmed, "$$") {
					for j := i + 1; j < len(lines); j++ {
						if strings.HasSuffix(strings.TrimSpace(lines[j]), "$$") {
							end = j
							closed = true
							break
						}
					}
				}
				if closed {
					lnIdx := i
					expr := extractDisplayMathExpr(strings.Join(lines[i:end+1], "\n"))
					bEl := ui.Box(c.Key(fmt.Sprintf("%s-math-wrap-%d", opts.KeyPrefix, i))).FillWidth().Padding(4, 0).Cursor(ui.CursorText)
					bEl.Children(func() {
						renderCompactNoteMathCard(c, fmt.Sprintf("%s-math-%d", opts.KeyPrefix, lnIdx), expr, fs, false, t)
					})
					if bEl.Clicked() {
						deferClick(lnIdx, true)
					}
					i = end
					continue
				}
			}

			if strings.HasPrefix(trimmed, "|") && i+1 < len(lines) && isTableDelimiter(lines[i+1]) {
				end := i + 1
				for end+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[end+1]), "|") {
					end++
				}
				lnIdx := i
				tblLines := lines[i : end+1]
				bEl := ui.Box(c.Key(fmt.Sprintf("%s-tbl-wrap-%d", opts.KeyPrefix, i))).FillWidth().Padding(4, 0).Cursor(ui.CursorText)
				var tblLinkHandled bool
				bEl.Children(func() {
					tblLinkHandled = renderNoteTable(c, fmt.Sprintf("%s-tbl-%d", opts.KeyPrefix, lnIdx), tblLines, fs, fontFamily, inlineOpts, t, opts.OnOpenLink)
				})
				if !tblLinkHandled && bEl.Clicked() {
					deferClick(lnIdx, false)
				}
				i = end
				continue
			}

			if imgSpec, ok := parseMarkdownImageLine(trimmed); ok {
				lnIdx := i
				bEl := ui.Box(c.Key(fmt.Sprintf("%s-img-wrap-%d", opts.KeyPrefix, i))).FillWidth().Padding(4, 0).Cursor(ui.CursorText)
				var imgHandled bool
				bEl.Children(func() {
					imgHandled = renderNoteImageInteractive(c, fmt.Sprintf("%s-img-%d", opts.KeyPrefix, lnIdx), imgSpec, opts)
				})
				if !imgHandled && bEl.Clicked() {
					deferClick(lnIdx, false)
				}
				continue
			}
			if IsStandaloneImageLine(trimmed) && strings.HasPrefix(strings.ToLower(trimmed), "<img") {
				if imgSpec, ok := parseHTMLImageTag(trimmed); ok {
					lnIdx := i
					bEl := ui.Box(c.Key(fmt.Sprintf("%s-himg-wrap-%d", opts.KeyPrefix, i))).FillWidth().Padding(4, 0).Cursor(ui.CursorText)
					var imgHandled bool
					bEl.Children(func() {
						imgHandled = renderNoteImageInteractive(c, fmt.Sprintf("%s-himg-%d", opts.KeyPrefix, lnIdx), imgSpec, opts)
					})
					if !imgHandled && bEl.Clicked() {
						deferClick(lnIdx, false)
					}
					continue
				}
			}

			lnIdx := i
			bEl := ui.Box(c.Key(fmt.Sprintf("%s-ln-wrap-%d", opts.KeyPrefix, i))).FillWidth().Cursor(ui.CursorText)
			var linkHandled bool
			bEl.Children(func() {
				linkHandled = renderNoteTextLine(c, fmt.Sprintf("%s-ln-%d", opts.KeyPrefix, lnIdx), raw, fs, fontFamily, inlineOpts, t, opts.OnOpenLink)
			})
			if !linkHandled && bEl.Clicked() {
				deferClick(lnIdx, false)
			}
		}
	})

	if pendingClick && onClickLine != nil {
		onClickLine(clickLine, clickMath)
	}
}

// RenderMarkdownNote 在批注卡片内以纯 GPU 原生渲染完整 Markdown 正文（基于语义块拆分复用 RenderMarkdownNoteBlock）。
func RenderMarkdownNote(c *ui.Context, body string, opts MarkdownNoteRenderOpts) {
	blocks := SplitNoteBlocks(body)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		for idx, blk := range blocks {
			bOpts := opts
			bOpts.KeyPrefix = fmt.Sprintf("%s-b%d", opts.KeyPrefix, idx)
			RenderMarkdownNoteBlock(c, blk, bOpts)
		}
	})
}

func renderNoteImage(c *ui.Context, key string, spec imageSpec, opts MarkdownNoteRenderOpts) {
	renderNoteImageInteractive(c, key, spec, opts)
}

func renderNoteImageInteractive(c *ui.Context, key string, spec imageSpec, opts MarkdownNoteRenderOpts) bool {
	t := c.Theme()
	entry := resolveNoteImageEntry(spec.Src, opts.BaseDir, opts.OnAssetLoaded)
	if entry == nil || entry.loading {
		if entry != nil && entry.width > 0 && entry.height > 0 {
			w, h := fitImageSize(entry.width, entry.height, spec, 286, 220)
			ui.Column(c.Key(key)).FillWidth().AlignItems(ui.Center).Gap(3).Children(func() {
				ui.Column(c.Key(key+"-loading")).Size(w, h).Radius(7).Background(t.Background).Border(1, t.Border).
					Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.T("正在加载图片…", "Loading image…")).FontSize(11.5).TextColor(t.TextMuted)
				})
				if spec.Alt != "" {
					ui.Text(c, spec.Alt).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				}
			})
			return false
		}
		ui.Row(c.Key(key)).FillWidth().Padding(8, 10).Radius(8).Background(t.Background).Border(1, t.Border).Children(func() {
			ui.Text(c, i18n.T("正在加载图片…", "Loading image…")).FontSize(11.5).TextColor(t.TextMuted)
		})
		return false
	}
	if entry.errMsg != "" || entry.src == nil {
		ui.Row(c.Key(key)).FillWidth().Padding(6, 10).Radius(8).Background(t.Background).Border(1, t.Border).Children(func() {
			ui.Text(c, i18n.T("图片无法加载：", "Failed to load image: ")+spec.Src).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		return false
	}
	w, h := fitImageSize(entry.width, entry.height, spec, 286, 220)
	clicked := false
	imgWrap := ui.Column(c.Key(key)).FillWidth().AlignItems(ui.Center).Gap(3)
	imgWrap.Children(func() {
		imgEl := ui.Image(c.Key(key+"-bmp"), entry.src).Size(w, h).Radius(7).Border(1, t.Border.Alpha(0.65))
		if (opts.OnOpenLightbox != nil || opts.UIState != nil) && imgEl.Clicked() {
			clicked = true
			title := spec.Alt
			if title == "" {
				title = filepath.Base(spec.Src)
			}
			if opts.OnOpenLightbox != nil {
				opts.OnOpenLightbox(entry.src, title, entry.width, entry.height)
			} else {
				opts.UIState.OpenLightbox(entry.src, title, entry.width, entry.height)
			}
		}
		if spec.Alt != "" {
			ui.Text(c, spec.Alt).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
		}
	})
	return clicked
}

func resolveNoteImageEntry(rawSrc, baseDir string, onLoaded func()) *cachedImage {
	if strings.TrimSpace(rawSrc) == "" {
		return nil
	}
	_, entry := resolveImageSource(rawSrc, baseDir, onLoaded)
	return entry
}
