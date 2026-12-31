package livepreview

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type quoteLineItem struct {
	lineIdx int
	depth   int
	bodyCol int
	text    string
}

type githubAlertMeta struct {
	kind       string // NOTE / TIP / IMPORTANT / WARNING / CAUTION
	title      string
	accent     ui.Color
	icon       *ui.SVG
	bodyItems  []quoteLineItem
	headerLine int
}

var reGitHubAlertHeader = regexp.MustCompile(`(?i)^\s*\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:\s+(.*))?$`)

// detectGitHubAlert 检测引用块首行是否为 GitHub Alerts 语法（> [!NOTE] / [!TIP] / [!IMPORTANT] / [!WARNING] / [!CAUTION]）。
func detectGitHubAlert(items []quoteLineItem) (githubAlertMeta, bool) {
	if len(items) == 0 || items[0].depth != 1 {
		return githubAlertMeta{}, false
	}
	sub := reGitHubAlertHeader.FindStringSubmatch(items[0].text)
	if sub == nil {
		return githubAlertMeta{}, false
	}
	kind := strings.ToUpper(sub[1])
	customTitle := strings.TrimSpace(sub[2])

	meta := githubAlertMeta{
		kind:       kind,
		bodyItems:  items[1:],
		headerLine: items[0].lineIdx,
	}
	switch kind {
	case "NOTE":
		meta.title = "Note"
		meta.accent = ui.Hex("#2563EB")
		meta.icon = icons.AlertNote
	case "TIP":
		meta.title = "Tip"
		meta.accent = ui.Hex("#16A34A")
		meta.icon = icons.AlertTip
	case "IMPORTANT":
		meta.title = "Important"
		meta.accent = ui.Hex("#7C3AED")
		meta.icon = icons.AlertImportant
	case "WARNING":
		meta.title = "Warning"
		meta.accent = ui.Hex("#D97706")
		meta.icon = icons.AlertWarning
	case "CAUTION":
		meta.title = "Caution"
		meta.accent = ui.Hex("#DC2626")
		meta.icon = icons.AlertCaution
	}
	if customTitle != "" {
		meta.title = customTitle
	}
	return meta, true
}

// blockquoteRange 收集从 first 行开始的连续 Markdown 引用块（`> ...` / `>> ...`）。
func blockquoteRange(b *editor.Buffer, first int) (items []quoteLineItem, last int, ok bool) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return nil, first, false
	}
	m := reQuote.FindStringSubmatchIndex(strings.TrimRight(b.Line(first), "\r"))
	if m == nil {
		return nil, first, false
	}
	last = first
	for ln := first; ln < b.LineCount(); ln++ {
		raw := strings.TrimRight(b.Line(ln), "\r")
		sub := reQuote.FindStringSubmatchIndex(raw)
		if sub == nil {
			break
		}
		depth := sub[5] - sub[4]
		if depth < 1 {
			depth = 1
		}
		body := raw[sub[1]:]
		items = append(items, quoteLineItem{
			lineIdx: ln,
			depth:   depth,
			bodyCol: sub[1],
			text:    body,
		})
		last = ln
	}
	return items, last, len(items) > 0
}

func formatQuoteBodyLines(items []quoteLineItem, isMDQuote bool) string {
	bodyLines := make([]string, 0, len(items))
	for _, it := range items {
		if isMDQuote && it.depth > 1 {
			prefix := strings.Repeat(">", it.depth-1)
			if it.text != "" {
				prefix += " "
			}
			bodyLines = append(bodyLines, prefix+it.text)
		} else {
			bodyLines = append(bodyLines, it.text)
		}
	}
	return strings.Join(bodyLines, "\n")
}

// BlockquoteSpanAt 报告缓冲区第 targetLine 行是否位于顶层 Markdown 引用块、GitHub Alert 或 HTML <blockquote> 内。
func BlockquoteSpanAt(b *editor.Buffer, targetLine int) (first, last int, isAlert bool, bodyText string, bodyLineCount int, ok bool) {
	if b == nil || targetLine < 0 || targetLine >= b.LineCount() {
		return 0, 0, false, "", 0, false
	}
	for i := 0; i <= targetLine && i < b.LineCount(); i++ {
		if i == 0 {
			if _, fmLast, hasFM := ParseFrontmatter(b); hasFM {
				if targetLine <= fmLast {
					return 0, 0, false, "", 0, false
				}
				i = fmLast
				continue
			}
		}
		raw := b.Line(i)
		trimmed := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if _, _, _, isFence := FencePrefix(trimmed); isFence {
			_, endLine, _ := fencedCodeEnd(b, i)
			if targetLine <= endLine {
				return 0, 0, false, "", 0, false
			}
			i = endLine
			continue
		}
		if cLast, hasComment := detectHTMLCommentRange(b, i); hasComment {
			if targetLine <= cLast {
				return 0, 0, false, "", 0, false
			}
			i = cLast
			continue
		}
		if _, mEnd, hasMath := displayMathRange(b, i); hasMath {
			if targetLine <= mEnd {
				return 0, 0, false, "", 0, false
			}
			i = mEnd
			continue
		}
		if _, detLast, hasDet := detectHTMLDetailsRange(b, i); hasDet {
			if targetLine <= detLast {
				return 0, 0, false, "", 0, false
			}
			i = detLast
			continue
		}
		if _, _, preLast, hasPre := detectHTMLPreRange(b, i); hasPre {
			if targetLine <= preLast {
				return 0, 0, false, "", 0, false
			}
			i = preLast
			continue
		}
		if _, tblLast, hasTbl := detectHTMLTableRange(b, i); hasTbl {
			if targetLine <= tblLast {
				return 0, 0, false, "", 0, false
			}
			i = tblLast
			continue
		}
		if bqItems, bqLast, hasHTMLBQ := detectHTMLBlockquoteRange(b, i); hasHTMLBQ {
			if targetLine <= bqLast {
				return i, bqLast, false, formatQuoteBodyLines(bqItems, false), max(1, len(bqItems)), true
			}
			i = bqLast
			continue
		}
		if _, _, lstLast, hasList := detectHTMLListRange(b, i); hasList {
			if targetLine <= lstLast {
				return 0, 0, false, "", 0, false
			}
			i = lstLast
			continue
		}
		if strings.HasPrefix(trimmed, "|") && i+1 < b.LineCount() && isTableDelimiter(b.Line(i+1)) {
			tLast := i + 1
			for tLast+1 < b.LineCount() && strings.HasPrefix(strings.TrimSpace(b.Line(tLast+1)), "|") {
				tLast++
			}
			if targetLine <= tLast {
				return 0, 0, false, "", 0, false
			}
			i = tLast
			continue
		}
		if items, qLast, hasBQ := blockquoteRange(b, i); hasBQ {
			if targetLine <= qLast {
				if alert, hasAlert := detectGitHubAlert(items); hasAlert {
					return i, qLast, true, formatQuoteBodyLines(alert.bodyItems, false), max(1, len(alert.bodyItems)), true
				}
				return i, qLast, false, formatQuoteBodyLines(items, true), max(1, len(items)), true
			}
			i = qLast
			continue
		}
	}
	return 0, 0, false, "", 0, false
}

func exitBlockquoteEditor(st *editor.State, openLine int, down bool, isAlert bool, uiState *InteractiveState, onModify func(), flush func()) {
	if flush != nil {
		flush()
	}
	if st == nil || st.Buffer == nil {
		return
	}
	buf := st.Buffer
	last := openLine
	if _, qLast, ok := blockquoteRange(buf, openLine); ok {
		last = qLast
	} else if _, qLast, ok := detectHTMLBlockquoteRange(buf, openLine); ok {
		last = qLast
	}
	if down {
		nextLine := last + 1
		var targetOff int
		if nextLine >= buf.LineCount() {
			buf.Edit(editor.Edit{Start: buf.Len(), End: buf.Len(), Text: "\n"})
			if onModify != nil {
				onModify()
			}
			targetOff = buf.Len()
		} else {
			targetOff = buf.Offset(editor.Pos{Line: nextLine, Col: 0})
		}
		st.Select(targetOff, targetOff)
	} else if openLine > 0 {
		prevLine := openLine - 1
		prevRaw := strings.TrimRight(buf.Line(prevLine), "\r")
		targetOff := buf.Offset(editor.Pos{Line: prevLine, Col: len(prevRaw)})
		st.Select(targetOff, targetOff)
	}
	if uiState != nil {
		if isAlert {
			uiState.CloseAlertEditor()
		} else {
			uiState.CloseQuoteEditor()
		}
		uiState.NeedMainEditorFocus = true
	}
}

func handleBlockquoteSubEditorVerticalExit(ev ui.InputEvent, ed, st *editor.State, openLine int, isAlert bool, uiState *InteractiveState, onModify func(), flush func()) bool {
	if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
		return false
	}
	if ev.Key == ui.KeyDown {
		sels := ed.Selections()
		if len(sels) == 1 && sels[0].Start() == sels[0].End() {
			pos := ed.CursorPos()
			if pos.Line >= ed.Buffer.LineCount()-1 {
				rCur, ok1 := ed.Rect(sels[0].Head)
				rEnd, ok2 := ed.Rect(ed.Buffer.Len())
				if !ok1 || !ok2 || rCur.Y+rCur.H*0.5 >= rEnd.Y {
					exitBlockquoteEditor(st, openLine, true, isAlert, uiState, onModify, flush)
					return true
				}
			}
		}
	}
	if ev.Key == ui.KeyUp && openLine > 0 {
		sels := ed.Selections()
		if len(sels) == 1 && sels[0].Start() == sels[0].End() {
			pos := ed.CursorPos()
			if pos.Line == 0 {
				rCur, ok1 := ed.Rect(sels[0].Head)
				rStart, ok2 := ed.Rect(0)
				if !ok1 || !ok2 || rCur.Y <= rStart.Y+2 {
					exitBlockquoteEditor(st, openLine, false, isAlert, uiState, onModify, flush)
					return true
				}
			}
		}
	}
	return false
}

// blockquoteBlock 将连续引用行渲染为自适应换行的完整竖线引用块：
//   - 左侧竖线通过 AlignItems(ui.Stretch) 自动随折行行数完整延伸到最后一行；
//   - 引用文本使用比正文更柔和的淡雅色，并完整渲染行内粗体/代码/公式/链接；
//   - 支持原生拖拽划选与 Ctrl+C 复制；轻点正文直接在引用块内部原地编辑，绝不退回原始 `>` Markdown 源码。
func RoundedLineMetrics(fontSize, multiplier float32) (lhPx, mul float32) {
	if fontSize <= 0 {
		fontSize = 15
	}
	if multiplier <= 0 {
		multiplier = 1.5
	}
	lhPx = float32(math.Round(float64(fontSize * multiplier)))
	minPx := float32(math.Ceil(float64(fontSize)))
	if lhPx < minPx {
		lhPx = minPx
	}
	return lhPx, lhPx / fontSize
}

func recordSubEditorReadHeight(el ui.Element, fit *subEditorFitState, key int, padV float32) {
	if fit == nil {
		return
	}
	el.DrawOver(func(_ *ui.Painter, r ui.Rect) {
		h := r.H - padV
		if h > 0 {
			fit.readKey = key
			fit.readH = h
		}
	})
}

func guardSubEditorFitContent(edEl ui.Element, ed *editor.State, fit *subEditorFitState, key int, fallbackH float32) {
	if fit == nil || ed == nil || ed.Buffer == nil {
		return
	}
	if !fit.primed {
		initH := fallbackH
		if fit.readKey == key && fit.readH > 0 {
			initH = fit.readH
		}
		if initH > 0 {
			edEl.Height(initH)
		}
	}
	edEl.DrawOver(func(p *ui.Painter, r ui.Rect) {
		actualH := float32(0)
		if lr, ok := ed.Rect(ed.Buffer.Len()); ok {
			actualH = lr.Y + lr.H
		}
		curVer := ed.Buffer.Version()
		if !fit.primed {
			fit.primed = true
			fit.lastW = r.W
			fit.lastVer = curVer
			fit.fixCount = 1
			p.AnimationFrame()
			return
		}
		widthChanged := math.Abs(float64(r.W-fit.lastW)) > 0.75
		if widthChanged || curVer != fit.lastVer {
			fit.fixCount = 0
		}
		if actualH > 0 && (widthChanged || math.Abs(float64(r.H-actualH)) > 0.75) && fit.fixCount < 2 {
			fit.lastW = r.W
			fit.lastVer = curVer
			fit.fixCount++
			p.AnimationFrame()
		} else {
			fit.lastW = r.W
			fit.lastVer = curVer
		}
	})
}

func projectLineFindMatches(b *editor.Buffer, lineIdx, bodyCol, bodyLen int, findMatches []FindMatch) []FindMatch {
	if len(findMatches) == 0 || b == nil || lineIdx < 0 || lineIdx >= b.LineCount() || bodyLen <= 0 {
		return nil
	}
	absLo := b.Offset(editor.Pos{Line: lineIdx, Col: bodyCol})
	absHi := absLo + bodyLen
	var out []FindMatch
	for _, m := range findMatches {
		if m.End <= absLo || m.Start >= absHi {
			continue
		}
		s := max(m.Start, absLo) - absLo
		e := min(m.End, absHi) - absLo
		if e > s {
			out = append(out, FindMatch{Start: s, End: e, Active: m.Active})
		}
	}
	return out
}

func blockquoteBlock(
	st *editor.State,
	first, last int,
	items []quoteLineItem,
	fontFamily string,
	baseSize float32,
	spec themes.Spec,
	uiState *InteractiveState,
	onModify func(),
	onCopy func(string),
	onOpenLink func(string),
	findMatches []FindMatch,
) editor.Block {
	// GitHub Alerts Callout 彩色圆角提示卡片（> [!NOTE] / [!TIP] / [!IMPORTANT] / [!WARNING] / [!CAUTION]）
	if alert, ok := detectGitHubAlert(items); ok {
		return githubAlertBlock(st, first, alert, fontFamily, baseSize, spec, uiState, onModify, onCopy, onOpenLink, findMatches)
	}

	// 估算折行后的高度（块组件渲染后 mygo 会自动采用真实测量高度）
	bqEstLHPx, _ := RoundedLineMetrics(baseSize, 1.68)
	estH := float32(16)
	if spec.QuoteBg.A > 0 {
		estH = 26
	}
	for _, it := range items {
		rc := utf8.RuneCountInString(it.text)
		wrapped := max(1, (rc+34)/35)
		estH += float32(wrapped) * bqEstLHPx
	}

	var localPress htmlBlockPressState

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("引用块", "Blockquote"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			barCol := spec.QuoteBorder
			if barCol.A == 0 {
				barCol = t.TextMuted.Alpha(0.45)
			}
			quoteTextCol := spec.QuoteText
			if quoteTextCol.A == 0 {
				quoteTextCol = t.Text.Alpha(0.70)
			}
			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = t.Accent
			}
			codeBg := spec.InlineCodeBg
			if codeBg.A == 0 {
				codeBg = codeCol.Alpha(0.11)
			}

			liveItems := items
			isMDQuote := false
			isHTMLQuote := false
			if st != nil && st.Buffer != nil {
				if curItems, _, ok := blockquoteRange(st.Buffer, blk.Line); ok {
					liveItems = curItems
					isMDQuote = true
				} else if curItems, _, ok := detectHTMLBlockquoteRange(st.Buffer, blk.Line); ok {
					liveItems = curItems
					isHTMLQuote = true
				}
			}
			liveBodyText := formatQuoteBodyLines(liveItems, isMDQuote)

			// 仅改写外层标记之后的内容区间，保持 blk.Line 块锚点绝对稳定，绝不卸载内嵌编辑器或退回源码
			syncQuoteBody := func(newBody string) {
				if st == nil || st.Buffer == nil {
					return
				}
				buf := st.Buffer
				normalized := strings.ReplaceAll(newBody, "\r\n", "\n")
				if _, curLast, ok := blockquoteRange(buf, blk.Line); ok {
					firstRaw := strings.TrimRight(buf.Line(blk.Line), "\r")
					indent := ""
					if sub := reQuote.FindStringSubmatchIndex(firstRaw); sub != nil && sub[3] > 0 {
						indent = firstRaw[:sub[3]]
					}
					splitLines := strings.Split(normalized, "\n")
					var sb strings.Builder
					for idx, ln := range splitLines {
						if idx > 0 {
							sb.WriteByte('\n')
						}
						sb.WriteString(indent)
						if ln == "" {
							sb.WriteByte('>')
						} else if strings.HasPrefix(ln, ">") {
							sb.WriteByte('>')
							sb.WriteString(ln)
						} else {
							sb.WriteString("> ")
							sb.WriteString(ln)
						}
					}
					formatted := sb.String()
					startOff := buf.Offset(editor.Pos{Line: blk.Line, Col: 0})
					endOff := buf.Offset(editor.Pos{Line: curLast, Col: len(strings.TrimRight(buf.Line(curLast), "\r"))})
					keepPrefix := len(indent) + 1
					if len(formatted) >= keepPrefix && startOff+keepPrefix <= endOff && buf.Slice(startOff, startOff+keepPrefix) == formatted[:keepPrefix] {
						buf.Edit(editor.Edit{Start: startOff + keepPrefix, End: endOff, Text: formatted[keepPrefix:]})
					} else {
						buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: formatted})
					}
					if onModify != nil {
						onModify()
					}
					return
				}
				if _, curLast, ok := detectHTMLBlockquoteRange(buf, blk.Line); ok {
					startOff, endOff := linesByteRange(buf, blk.Line, curLast)
					rawBlock := buf.Slice(startOff, endOff)
					openEnd := strings.IndexByte(rawBlock, '>')
					closeStart := strings.LastIndex(strings.ToLower(rawBlock), "</blockquote>")
					if openEnd < 0 || closeStart <= openEnd {
						return
					}
					bodyText := normalized
					if strings.Contains(rawBlock, "\n") || strings.Contains(normalized, "\n") {
						bodyText = "\n" + normalized + "\n"
					}
					buf.Edit(editor.Edit{
						Start: startOff + openEnd + 1,
						End:   startOff + closeStart,
						Text:  bodyText,
					})
					if onModify != nil {
						onModify()
					}
				}
			}

			press := &localPress
			if uiState != nil {
				press = &uiState.quotePress
			}
			flushQuote := func() {
				if uiState == nil || uiState.QuoteEditor == nil || uiState.QuoteEditor.Buffer == nil {
					return
				}
				if curVer := uiState.QuoteEditor.Buffer.Version(); curVer != uiState.QuoteEditorSyncVer {
					uiState.QuoteEditorSyncVer = curVer
					syncQuoteBody(uiState.QuoteEditor.Buffer.String())
				}
			}
			editingNow := uiState != nil && uiState.QuoteLine == blk.Line && uiState.QuoteEditor != nil

			e.Padding(5, 0).Children(func() {
				outer := ui.Row(c.Key(fmt.Sprintf("bq-wrap-%d", blk.Line))).FillWidth().
					AlignItems(ui.Stretch).Gap(4).Padding(3, 8, 3, 2).Transition(uianim.ColorFade())
				if spec.QuoteBg.A > 0 {
					outer.Background(spec.QuoteBg).Radius(6).Padding(8, 12, 8, 8)
				}
				if editingNow {
					if outer.PressedOutside() {
						flushQuote()
						uiState.CloseQuoteEditor()
						editingNow = false
						c.AnimationFrame()
					}
				}
				outer.Children(func() {
					// 贯穿全部折行与多段落的左侧圆角引用竖线（编辑态柔和切换强调色，几何零跳变）
					activeBarCol := barCol
					if editingNow {
						activeBarCol = t.Accent.Alpha(0.75)
					}
					ui.Box(c).Width(3.5).Radius(2).Background(activeBarCol).Shrink(0).Transition(uianim.ColorFade())

					bqLHPx, bqLHMul := RoundedLineMetrics(baseSize, 1.68)
					if editingNow && uiState != nil && uiState.QuoteEditor != nil {
						ui.Column(c).Grow(1).Gap(0).Children(func() {
							ed := uiState.QuoteEditor
							bqTheme := buildSubEditorTheme(spec, t, quoteTextCol, t.Accent, codeCol.Alpha(0.88), t.Accent)
							ed.Font = ui.Font{Family: fontFamily, Size: baseSize}
							ed.LineHeight = bqLHMul
							ed.Theme = bqTheme
							ed.SoftWrap = true
							ed.FitContent = true
							ed.NoScrollbars = true
							ed.NoActiveLine = true
							ed.NoFolding = true
							ed.NoIndentGuides = true
							ed.LineNumbers = editor.LineNumbersOff

							curSubVer := ed.Buffer.Version()
							curSel := ed.Selection()
							if curSubVer != uiState.QuoteDecVer || curSel.Anchor != uiState.QuoteDecAnchor || curSel.Head != uiState.QuoteDecHead {
								subDec := Compute(ed, Options{
									FontFamily:        fontFamily,
									BaseFontSize:      baseSize,
									ThemeSpec:         spec,
									CompactBlankLines: false,
									SubEditor:         true,
									OnCopyText:        onCopy,
									OnOpenLink:        onOpenLink,
								})
								ed.SetReplacements(subDec.Replacements)
								ed.SetBlocks(subDec.Blocks)
								ed.SetLineStyles(subDec.LineStyles)
								ed.TextBackgrounds = nil
								uiState.QuoteCodeBgs = subDec.TextBackgrounds
								uiState.QuoteDecVer = curSubVer
								uiState.QuoteDecAnchor = curSel.Anchor
								uiState.QuoteDecHead = curSel.Head
							}

							ed.OnInput = func(ev ui.InputEvent) bool {
								if ev.Kind == ui.InputPointerDown {
									CollapseMainEditorSelection(st, uiState)
									uiState.QuoteNeedFocus = true
									return false
								}
								if HandleSubEditorInlineKeys(ed, ev, true, flushQuote) {
									c.AnimationFrame()
									return true
								}
								if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
									flushQuote()
									uiState.CloseQuoteEditor()
									uiState.NeedMainEditorFocus = true
									c.AnimationFrame()
									return true
								}
								if handleBlockquoteSubEditorVerticalExit(ev, ed, st, blk.Line, false, uiState, onModify, flushQuote) {
									c.AnimationFrame()
									return true
								}
								return false
							}
							pillWrap := ui.Box(c).FillWidth()
							AttachSubEditorCodePills(pillWrap, ed, uiState.QuoteCodeBgs)
							pillWrap.Children(func() {
								edEl := editor.View(c.Key(fmt.Sprintf("bq-ed-%d", blk.Line)), ed).
									FillWidth().FocusRingColor(ui.Transparent)
								guardSubEditorFitContent(edEl, ed, &uiState.quoteFit, blk.Line, 0)
								if uiState.QuoteNeedFocus {
									edEl.Focus()
									uiState.QuoteNeedFocus = false
									c.AnimationFrame()
								}
							})
							flushQuote()
						})
					} else {
						bodyCol := ui.Column(c.Key(fmt.Sprintf("bq-body-%d", blk.Line))).Grow(1).Padding(0, 4, 0, 8).Gap(0)
						bindSelectableClickToEdit(bodyCol, press, blk.Line, 0, func(targetBodyIdx int, url string) {
							if url != "" && onOpenLink != nil {
								onOpenLink(url)
								return
							}
							if uiState != nil && (isMDQuote || isHTMLQuote) {
								CollapseMainEditorSelection(st, uiState)
								uiState.OpenQuoteEditor(blk.Line, liveBodyText, targetBodyIdx)
								c.AnimationFrame()
								return
							}
							focusMainEditorLine(c, st, uiState, blk.Line, false)
						})
						if uiState != nil {
							recordSubEditorReadHeight(bodyCol, &uiState.quoteFit, blk.Line, 0)
						}
						bodyCol.Children(func() {
							for idx, it := range liveItems {
								rowBodyIdx := idx
								item := it
								rowKey := fmt.Sprintf("bq-ln-%d-%d", blk.Line, idx)
								if strings.TrimSpace(item.text) == "" {
									ui.Box(c.Key(rowKey)).FillWidth().Height(bqLHPx)
									continue
								}

								renderParagraph := func() {
									pRow := ui.Row(c.Key(rowKey)).FillWidth().AlignItems(ui.Start)
									var singleURL string
									pRow.ObserveInput(func(ev ui.InputEvent) {
										if ev.Kind == ui.InputPointerDown && ev.Button == 0 && ev.Mods == 0 && press.active && press.blockLine == blk.Line {
											press.targetLine = rowBodyIdx
											press.url = singleURL
										}
									})
									pRow.Children(func() {
										var buf *editor.Buffer
										if st != nil {
											buf = st.Buffer
										}
										_, linkTarget := renderInlineMarkdownText(c, item.text, inlineRichOpts{
											FontFamily:            fontFamily,
											FontSize:              baseSize,
											TextColor:             quoteTextCol,
											CodeColor:             codeCol.Alpha(0.88),
											CodeBg:                codeBg,
											AccentColor:           t.Accent,
											Align:                 ui.Start,
											LineHeight:            1.68,
											FixedLineHeight:       bqLHPx,
											MatchEditorInlineCode: true,
											FindMatches:           projectLineFindMatches(buf, item.lineIdx, item.bodyCol, len(item.text), findMatches),
											DarkTheme:             t.Dark,
										})
										if linkTarget != "" && len(parseInlineMarkdownSegs(item.text)) == 1 {
											singleURL = linkTarget
										}
									})
								}

								if item.depth > 1 {
									// 嵌套引用（>> ）叠加内层竖线
									ui.Row(c).FillWidth().AlignItems(ui.Stretch).Gap(10).Children(func() {
										for d := 1; d < item.depth; d++ {
											ui.Box(c).Width(3).Radius(1.5).Background(barCol.Alpha(0.75)).Shrink(0)
										}
										ui.Box(c).Grow(1).Children(renderParagraph)
									})
								} else {
									renderParagraph()
								}
							}
						})
					}
				})
			})
		},
	}
}

func githubAlertBlock(
	st *editor.State,
	first int,
	alert githubAlertMeta,
	fontFamily string,
	baseSize float32,
	spec themes.Spec,
	uiState *InteractiveState,
	onModify func(),
	onCopy func(string),
	onOpenLink func(string),
	findMatches []FindMatch,
) editor.Block {
	linePx := baseSize * 1.65
	estH := float32(46)
	for _, it := range alert.bodyItems {
		rc := utf8.RuneCountInString(it.text)
		wrapped := max(1, (rc+32)/33)
		estH += float32(wrapped) * linePx
	}

	var localPress htmlBlockPressState

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       fmt.Sprintf("GitHub Alert (%s)", alert.kind),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			tintAlpha := float32(0.075)
			borderAlpha := float32(0.24)
			if t.Dark {
				tintAlpha = 0.14
				borderAlpha = 0.34
			}
			cardBg := alert.accent.Alpha(tintAlpha)
			borderCol := alert.accent.Alpha(borderAlpha)
			codeCol := spec.TokInline
			if codeCol.A == 0 {
				codeCol = alert.accent
			}
			codeBg := codeCol.Alpha(0.11)

			// 实时读取当前 Alert 正文行，避免旧闭包快照覆盖修改
			liveItems := alert.bodyItems
			liveLast := blk.Line
			if st != nil && st.Buffer != nil {
				if curItems, curLast, ok := blockquoteRange(st.Buffer, blk.Line); ok {
					liveLast = curLast
					if curAlert, ok2 := detectGitHubAlert(curItems); ok2 {
						liveItems = curAlert.bodyItems
					}
				}
			}
			bodyLines := make([]string, 0, len(liveItems))
			for _, it := range liveItems {
				bodyLines = append(bodyLines, it.text)
			}
			liveBodyText := strings.Join(bodyLines, "\n")

			// 仅改写 > [!TIP] 头部之后的引用正文行（从 blk.Line+1 开始），不触碰块首行偏移，保持块 ID 稳定绝不退回 Markdown！
			syncAlertBody := func(newBody string) {
				if st == nil || st.Buffer == nil {
					return
				}
				buf := st.Buffer
				_, curLast, ok := blockquoteRange(buf, blk.Line)
				if !ok {
					return
				}
				normalized := strings.ReplaceAll(newBody, "\r\n", "\n")
				splitLines := strings.Split(normalized, "\n")
				var sb strings.Builder
				for idx, ln := range splitLines {
					if idx > 0 {
						sb.WriteByte('\n')
					}
					if ln == "" {
						sb.WriteString(">")
					} else {
						sb.WriteString("> ")
						sb.WriteString(ln)
					}
				}
				if curLast == blk.Line {
					// 原本仅有首行 > [!TIP]，在其行尾追加换行和正文
					hdrEnd := buf.Offset(editor.Pos{Line: blk.Line, Col: len(strings.TrimRight(buf.Line(blk.Line), "\r"))})
					buf.Edit(editor.Edit{Start: hdrEnd, End: hdrEnd, Text: "\n" + sb.String()})
				} else {
					startOff := buf.Offset(editor.Pos{Line: blk.Line + 1, Col: 0})
					endOff := buf.Offset(editor.Pos{Line: curLast, Col: len(strings.TrimRight(buf.Line(curLast), "\r"))})
					buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: sb.String()})
				}
				if onModify != nil {
					onModify()
				}
			}
			_ = liveLast

			press := &localPress
			if uiState != nil {
				press = &uiState.alertPress
			}
			editingNow := uiState != nil && uiState.AlertLine == blk.Line && uiState.AlertEditor != nil

			e.Padding(6, 0).Children(func() {
				flushAlert := func() {
					if uiState == nil || uiState.AlertEditor == nil || uiState.AlertEditor.Buffer == nil {
						return
					}
					if curVer := uiState.AlertEditor.Buffer.Version(); curVer != uiState.AlertEditorSyncVer {
						uiState.AlertEditorSyncVer = curVer
						syncAlertBody(uiState.AlertEditor.Buffer.String())
					}
				}
				card := ui.Row(c.Key(fmt.Sprintf("alert-card-%d", blk.Line))).FillWidth().
					AlignItems(ui.Stretch).Radius(10).Background(cardBg).Border(1, borderCol).Clip().
					Transition(uianim.ColorFade())
				if editingNow {
					editBorderAlpha := float32(0.48)
					if t.Dark {
						editBorderAlpha = 0.58
					}
					card.Border(1, alert.accent.Alpha(editBorderAlpha))
					if card.PressedOutside() {
						flushAlert()
						uiState.CloseAlertEditor()
						editingNow = false
						c.AnimationFrame()
					}
				}
				card.Children(func() {
					// 左侧语义彩色强调条
					ui.Box(c).Width(4).Background(alert.accent).Shrink(0)

					bodyFont := baseSize - 0.2
					alLHPx, alLHMul := RoundedLineMetrics(bodyFont, 1.65)
					hdrH := float32(math.Round(float64(max(float32(22), (baseSize-0.5)*1.5))))
					ui.Column(c).Grow(1).Padding(10, 0).Gap(6).Children(func() {
						// 顶部图标与标题栏（锁定固定高度，挂载「完成」按钮时高度零跳变）
						ui.Row(c.Key(fmt.Sprintf("alert-hdr-%d", blk.Line))).FillWidth().Height(hdrH).
							Padding(0, 14).AlignItems(ui.Center).Gap(7).Children(func() {
							ui.Icon(c, alert.icon).FontSize(baseSize + 1).TextColor(alert.accent)
							ui.Text(c, alert.title).Font(fontFamily).FontSize(baseSize - 0.5).Bold().TextColor(alert.accent).Grow(1)
							if editingNow {
								if ui.Button(c.Key(fmt.Sprintf("alert-done-%d", blk.Line)), i18n.T("完成", "Done")).KeepFocus().
									Height(max(float32(18), hdrH-2)).FontSize(11).Padding(0, 8).Radius(6).Border(0, ui.Transparent).
									Background(alert.accent.Alpha(0.16)).TextColor(alert.accent).
									Transition(uianim.MicroFade()).Clicked() {
									uiState.CloseAlertEditor()
									uiState.NeedMainEditorFocus = true
									c.AnimationFrame()
									editingNow = false
								}
							}
						})

						if editingNow && uiState != nil && uiState.AlertEditor != nil {
							// 卡片内原地实时渲染编辑正文：透明底色 + 词元级即时渲染 + 像素级对齐，永不退回原始 Markdown 割裂视图
							ed := uiState.AlertEditor
							alTheme := buildSubEditorTheme(spec, t, t.Text.Alpha(0.90), alert.accent, codeCol.Alpha(0.92), alert.accent)
							ed.Font = ui.Font{Family: fontFamily, Size: bodyFont}
							ed.LineHeight = alLHMul
							ed.Theme = alTheme
							ed.SoftWrap = true
							ed.FitContent = true
							ed.NoScrollbars = true
							ed.NoActiveLine = true
							ed.NoFolding = true
							ed.NoIndentGuides = true
							ed.LineNumbers = editor.LineNumbersOff

							curSubVer := ed.Buffer.Version()
							curSel := ed.Selection()
							if curSubVer != uiState.AlertDecVer || curSel.Anchor != uiState.AlertDecAnchor || curSel.Head != uiState.AlertDecHead {
								subDec := Compute(ed, Options{
									FontFamily:        fontFamily,
									BaseFontSize:      baseSize - 0.2,
									ThemeSpec:         spec,
									CompactBlankLines: false,
									SubEditor:         true,
									OnCopyText:        onCopy,
									OnOpenLink:        onOpenLink,
								})
								ed.SetReplacements(subDec.Replacements)
								ed.SetBlocks(subDec.Blocks)
								ed.SetLineStyles(subDec.LineStyles)
								ed.TextBackgrounds = nil
								uiState.AlertCodeBgs = subDec.TextBackgrounds
								uiState.AlertDecVer = curSubVer
								uiState.AlertDecAnchor = curSel.Anchor
								uiState.AlertDecHead = curSel.Head
							}

							ed.OnInput = func(ev ui.InputEvent) bool {
								if ev.Kind == ui.InputPointerDown {
									CollapseMainEditorSelection(st, uiState)
									uiState.AlertNeedFocus = true
									return false
								}
								if HandleSubEditorInlineKeys(ed, ev, true, flushAlert) {
									c.AnimationFrame()
									return true
								}
								if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
									flushAlert()
									uiState.CloseAlertEditor()
									uiState.NeedMainEditorFocus = true
									c.AnimationFrame()
									return true
								}
								if handleBlockquoteSubEditorVerticalExit(ev, ed, st, blk.Line, true, uiState, onModify, flushAlert) {
									c.AnimationFrame()
									return true
								}
								return false
							}
							ui.Box(c).FillWidth().Padding(0, 10, 0, 6).Children(func() {
								pillWrap := ui.Box(c).FillWidth()
								AttachSubEditorCodePills(pillWrap, ed, uiState.AlertCodeBgs)
								pillWrap.Children(func() {
									edEl := editor.View(c.Key(fmt.Sprintf("alert-ed-%d", blk.Line)), ed).
										FillWidth().FocusRingColor(ui.Transparent)
									guardSubEditorFitContent(edEl, ed, &uiState.alertFit, blk.Line, 0)
									if uiState.AlertNeedFocus {
										edEl.Focus()
										uiState.AlertNeedFocus = false
										c.AnimationFrame()
									}
								})
							})
							flushAlert()
						} else {
							// 渲染态：支持原生鼠标拖拽划选复制 + 轻点行内原地编辑（永不因划选误触发跳转，也不退回 [!TIP] 源码）
							if len(liveItems) > 0 {
								bodyCol := ui.Column(c.Key(fmt.Sprintf("alert-body-%d", blk.Line))).FillWidth().Padding(0, 14).Gap(0)
								bindSelectableClickToEdit(bodyCol, press, blk.Line, 0, func(targetBodyIdx int, url string) {
									if url != "" && onOpenLink != nil {
										onOpenLink(url)
										return
									}
									if uiState != nil {
										CollapseMainEditorSelection(st, uiState)
										uiState.OpenAlertEditor(blk.Line, liveBodyText, targetBodyIdx)
										c.AnimationFrame()
									}
								})
								if uiState != nil {
									recordSubEditorReadHeight(bodyCol, &uiState.alertFit, blk.Line, 0)
								}
								bodyCol.Children(func() {
									for idx, it := range liveItems {
										rowBodyIdx := idx
										item := it
										rowKey := fmt.Sprintf("alert-ln-%d-%d", blk.Line, idx)
										if strings.TrimSpace(item.text) == "" {
											ui.Box(c.Key(rowKey)).FillWidth().Height(alLHPx)
											continue
										}
										text := item.text
										bullet := ""
										if bm := reBullet.FindStringSubmatch(item.text); bm != nil {
											bullet = "•"
											text = strings.TrimSpace(item.text[len(bm[0]):])
										}
										pRow := ui.Row(c.Key(rowKey)).FillWidth().Gap(4).AlignItems(ui.Start)
										var singleURL string
										pRow.ObserveInput(func(ev ui.InputEvent) {
											if ev.Kind == ui.InputPointerDown && ev.Button == 0 && ev.Mods == 0 && press.active && press.blockLine == blk.Line {
												press.targetLine = rowBodyIdx
												press.url = singleURL
											}
										})
										pRow.Children(func() {
											if bullet != "" {
												ui.Text(c, bullet).Font(fontFamily).FontSize(bodyFont).TextColor(alert.accent.Alpha(0.85)).FixedLineHeight(alLHPx).Shrink(0).Unselectable()
											}
											_, linkTarget := renderInlineMarkdownText(c, text, inlineRichOpts{
												FontFamily:            fontFamily,
												FontSize:              bodyFont,
												TextColor:             t.Text.Alpha(0.90),
												CodeColor:             codeCol.Alpha(0.92),
												CodeBg:                codeBg,
												AccentColor:           alert.accent,
												Align:                 ui.Start,
												LineHeight:            1.65,
												FixedLineHeight:       alLHPx,
												MatchEditorInlineCode: true,
												FindMatches:           projectLineFindMatches(st.Buffer, item.lineIdx, item.bodyCol, len(item.text), findMatches),
												DarkTheme:             t.Dark,
											})
											if linkTarget != "" && len(parseInlineMarkdownSegs(text)) == 1 {
												singleURL = linkTarget
											}
										})
									}
								})
							}
							if len(liveItems) == 0 && card.Clicked() && uiState != nil {
								CollapseMainEditorSelection(st, uiState)
								uiState.OpenAlertEditor(blk.Line, "", 0)
								c.AnimationFrame()
							}
						}
					})
				})
			})
		},
	}
}

// AttachSubEditorCodePills 在子编辑器文本底层绘制与阅读态一致的圆角（r=4）紧凑行内代码胶囊底色，
// 替代 editor.TextBackgrounds 的全行高直角矩形，确保点击原地编辑时不产生底纹形状跳变。
func AttachSubEditorCodePills(wrap ui.Element, ed *editor.State, bgs []editor.TextBackground) {
	if !wrap.Valid() || ed == nil || ed.Buffer == nil || len(bgs) == 0 {
		return
	}
	wrap.Draw(func(p *ui.Painter, bounds ui.Rect) {
		buf := ed.Buffer
		bufLen := buf.Len()
		if bufLen <= 0 {
			return
		}
		fontSize := ed.Font.Size
		if fontSize <= 0 {
			fontSize = 14
		}
		paintPill := func(rowY, x0, x1, rowH float32, col ui.Color) {
			if x1 <= x0 || rowH <= 0 || col.A <= 0 {
				return
			}
			pillH := min(rowH, fontSize*1.32)
			pillPadX := min(fontSize*0.22, float32(4))
			insetY := float32(0)
			if rowH > pillH {
				insetY = (rowH - pillH) * 0.5
			}
			p.Fill(ui.Rect{
				X: bounds.X + x0 - pillPadX,
				Y: bounds.Y + rowY + insetY,
				W: (x1 - x0) + 2*pillPadX,
				H: pillH,
			}, col, 4)
		}
		for _, bg := range bgs {
			if bg.Color.A <= 0 {
				continue
			}
			start := max(0, min(bg.Start, bufLen))
			end := max(0, min(bg.End, bufLen))
			if end <= start {
				continue
			}
			if r0, ok0 := ed.Rect(start); ok0 {
				if r1, ok1 := ed.Rect(end); ok1 && r1.Y >= r0.Y-2 && r1.Y <= r0.Y+2 && r1.X >= r0.X {
					paintPill(r0.Y, r0.X, r1.X, r0.H, bg.Color)
					continue
				}
			}
			var hasSeg bool
			var curY, minX, maxX, rowH float32
			flush := func() {
				if hasSeg {
					paintPill(curY, minX, maxX, rowH, bg.Color)
					hasSeg = false
				}
			}
			emitSpan := func(from, to int) {
				ra, oka := ed.Rect(from)
				rb, okb := ed.Rect(to)
				if !oka || !okb {
					return
				}
				if rb.Y < ra.Y-2 || rb.Y > ra.Y+2 || rb.X < ra.X {
					if hasSeg && ra.Y >= curY-2 && ra.Y <= curY+2 {
						endX := ra.X + max(ra.W, ed.Font.Size*0.55)
						if ra.X < minX {
							minX = ra.X
						}
						if endX > maxX {
							maxX = endX
						}
						if ra.H > rowH {
							rowH = ra.H
						}
					}
					flush()
					return
				}
				if hasSeg && ra.Y >= curY-2 && ra.Y <= curY+2 {
					if ra.X < minX {
						minX = ra.X
					}
					if rb.X > maxX {
						maxX = rb.X
					}
					if ra.H > rowH {
						rowH = ra.H
					}
					return
				}
				flush()
				hasSeg = true
				curY = ra.Y
				minX = ra.X
				maxX = rb.X
				rowH = ra.H
			}
			sub := buf.Slice(start, end)
			prevRel := -1
			for rel := range sub {
				if prevRel >= 0 {
					emitSpan(start+prevRel, start+rel)
				}
				prevRel = rel
			}
			if prevRel >= 0 {
				emitSpan(start+prevRel, end)
			}
			flush()
		}
	})
}
