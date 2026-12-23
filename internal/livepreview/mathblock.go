package livepreview

import (
	"fmt"
	"strings"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/mathfmt"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// MathFont 是数学公式块使用的经典衬线数学字体栈。
const MathFont = "Cambria Math, Georgia, Times New Roman, serif"

// displayMathRange 检测从 first 行开始的块级数学公式（支持单行 $$...$$ 与多行 $$\n...\n$$）。
func displayMathRange(b *editor.Buffer, first int) (expr string, last int, ok bool) {
	trimmed := strings.TrimSpace(strings.TrimRight(b.Line(first), "\r"))
	if !strings.HasPrefix(trimmed, "$$") {
		return "", first, false
	}

	// 单行 $$ expr $$
	if len(trimmed) > 4 && strings.HasSuffix(trimmed, "$$") {
		inner := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
		if inner != "" {
			return inner, first, true
		}
	}

	// 多行 $$ ... $$
	if trimmed == "$$" || !strings.HasSuffix(trimmed, "$$") {
		var body []string
		if len(trimmed) > 2 {
			body = append(body, strings.TrimSpace(trimmed[2:]))
		}
		for j := first + 1; j < b.LineCount(); j++ {
			t := strings.TrimSpace(strings.TrimRight(b.Line(j), "\r"))
			if strings.HasSuffix(t, "$$") {
				prefix := strings.TrimSpace(strings.TrimSuffix(t, "$$"))
				if prefix != "" {
					body = append(body, prefix)
				}
				return strings.Join(body, "\n"), j, true
			}
			body = append(body, strings.TrimRight(b.Line(j), "\r"))
		}
	}
	return "", first, false
}

// DisplayMathSpanAt 查询指定行是否位于闭合的块级数学公式（$$ ... $$）区间内，
// 跳过围栏代码块避免误判。用于光标上下移动时直接跳过公式块而不退回源码。
func DisplayMathSpanAt(b *editor.Buffer, targetLine int) (first, last int, ok bool) {
	if b == nil || targetLine < 0 || targetLine >= b.LineCount() {
		return 0, 0, false
	}
	for i := 0; i < b.LineCount(); i++ {
		trimmed := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			if _, codeEnd, closed := fencedCodeEnd(b, i); closed {
				if targetLine >= i && targetLine <= codeEnd {
					return 0, 0, false
				}
				i = codeEnd
				continue
			}
		}
		if _, mEnd, isMath := displayMathRange(b, i); isMath {
			if targetLine >= i && targetLine <= mEnd {
				return i, mEnd, true
			}
			if i > targetLine {
				return 0, 0, false
			}
			i = mEnd
		}
	}
	return 0, 0, false
}

// CommitMathEditor 将当前打开的块级数学公式编辑草稿写回主缓冲区并退出编辑态（内容未改动时不弄脏文档）。
func CommitMathEditor(buf *editor.Buffer, uiState *InteractiveState, onModify func()) {
	if uiState == nil || uiState.MathLine < 0 {
		return
	}
	if uiState.MathEditor != nil && uiState.MathEditor.Buffer != nil && uiState.MathEditor.Buffer.Version() != uiState.MathEditorSyncVer {
		uiState.MathDraft = uiState.MathEditor.Buffer.String()
		uiState.MathEditorSyncVer = uiState.MathEditor.Buffer.Version()
	}
	if buf == nil || uiState.MathLine >= buf.LineCount() {
		uiState.CloseMathEditor()
		return
	}
	rawExpr, endLine, ok := displayMathRange(buf, uiState.MathLine)
	if !ok {
		uiState.CloseMathEditor()
		return
	}
	cleanLatex := strings.TrimSpace(uiState.MathDraft)
	if cleanLatex == strings.TrimSpace(rawExpr) {
		uiState.CloseMathEditor()
		return
	}
	replacement := "$$\n" + cleanLatex + "\n$$"
	startOff := buf.Offset(editor.Pos{Line: uiState.MathLine, Col: 0})
	endOff := buf.Offset(editor.Pos{Line: endLine, Col: len(buf.Line(endLine))})
	buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: replacement})
	uiState.CloseMathEditor()
	if onModify != nil {
		onModify()
	}
}

// mathBlockWidget 构建 Notion 风格的块级数学公式卡片：
//   - 常态：极简圆弧卡片内居中渲染（长公式自动横向平滑滚动，绝不纵向挤压乱码）；
//   - 点击公式卡片：不退回 Markdown 源码，在公式正下方弹出 Notion 风格白色圆角浮层实时预览编辑；
//   - 只有当公式内容完全清空后再按 Backspace / 点击删除时，才删除整个公式块。
func measureMathTextW(c *ui.Context, text, font string, size float32, italic bool, weight int) float32 {
	if text == "" {
		return 0
	}
	if c != nil {
		if w, _ := c.MeasureText(0, ui.Span{Text: text, Font: font, Size: size, Italic: italic, Weight: weight}); w > 0 {
			return w
		}
	}
	units := float32(0)
	for _, r := range text {
		if r > 0x7F {
			units += 1.0
		} else if r == ' ' {
			units += 0.28
		} else {
			units += 0.54
		}
	}
	if weight >= 600 {
		units *= 1.06
	}
	return units * size
}

func measureMathLineWidth(c *ui.Context, nodes []mathfmt.Node, size float32) float32 {
	total := float32(0)
	subFloor := float32(12)
	labelFloor := float32(11)
	if size < 14 {
		subFloor = max(float32(7.5), size*0.72)
		labelFloor = max(float32(7.0), size*0.64)
	}
	for i, n := range nodes {
		if i > 0 {
			total += 1
		}
		switch n.Kind {
		case mathfmt.NodeText:
			w := 0
			if n.Bold {
				w = 700
			}
			total += measureMathTextW(c, n.Text, MathFont, size, n.Italic, w)
		case mathfmt.NodeProse:
			w := 0
			if n.Bold {
				w = 700
			}
			total += measureMathTextW(c, n.Text, ProseFont, size*0.88, n.Italic, w)
		case mathfmt.NodeScript:
			baseW := measureMathLineWidth(c, n.Base, size)
			subW := measureMathLineWidth(c, n.Sub, size*0.70)
			supW := measureMathLineWidth(c, n.Sup, size*0.70)
			corr := float32(0)
			if len(n.Sup) > 0 && endsWithItalic(n.Base) {
				corr = max(float32(3.0), size*0.20)
			}
			total += baseW + max(subW, supW+corr) + 2
		case mathfmt.NodeFrac:
			subSize := max(subFloor, size*0.84)
			nw := measureMathLineWidth(c, n.Num, subSize)
			dw := measureMathLineWidth(c, n.Den, subSize)
			total += max(nw, dw) + 18
		case mathfmt.NodeSqrt:
			radW := max(float32(15), size*0.82)
			if size < 14 {
				radW = max(float32(9), size*0.82)
			}
			idxW := measureMathLineWidth(c, n.Index, size*0.62)
			bodyW := measureMathLineWidth(c, n.Body, size*0.96)
			total += radW + idxW + bodyW + 14
		case mathfmt.NodeBigOp:
			opSize := size * 1.45
			if n.OpText == "lim" {
				opSize = size * 1.05
			}
			opW := measureMathTextW(c, n.OpText, MathFont, opSize, false, 0)
			subW := measureMathLineWidth(c, n.Sub, size*0.64)
			supW := measureMathLineWidth(c, n.Sup, size*0.64)
			total += max(opW, max(subW, supW)) + 8
		case mathfmt.NodeBrace:
			labelSize := max(labelFloor, size*0.68)
			bodyW := measureMathLineWidth(c, n.Body, size)
			labelW := measureMathLineWidth(c, n.Label, labelSize)
			total += max(bodyW, labelW) + 8
		case mathfmt.NodeAccent:
			total += measureMathLineWidth(c, n.Body, size) + 3
		case mathfmt.NodeMatrix:
			cols := 0
			for _, row := range n.MatrixRows {
				if len(row) > cols {
					cols = len(row)
				}
			}
			cellSize := max(subFloor, size*0.90)
			mw := float32(0)
			for ci := 0; ci < cols; ci++ {
				cw := float32(0)
				for ri := range n.MatrixRows {
					if ci < len(n.MatrixRows[ri]) {
						if w := measureMathLineWidth(c, n.MatrixRows[ri][ci], cellSize); w > cw {
							cw = w
						}
					}
				}
				mw += cw
			}
			if cols > 1 {
				mw += float32(cols-1) * 14
			}
			total += mw + 16 + 18 + 14
		case mathfmt.NodeDelim:
			bw := float32(0)
			for _, d := range n.Delim {
				if d == "" {
					continue
				}
				if hasTallMathNode(n.Body) {
					if d == "‖" || d == "/" || d == "\\" {
						bw += 10
					} else {
						bw += 9
					}
					bw += 2
				} else {
					bw += measureMathTextW(c, d, MathFont, size, false, 0)
				}
			}
			total += measureMathLineWidth(c, n.Body, size) + bw
		}
	}
	return total
}

func measureMathBlockWidth(c *ui.Context, parsed mathfmt.ParsedBlock, size float32) float32 {
	maxW := float32(0)
	for _, ln := range parsed.Lines {
		if w := measureMathLineWidth(c, ln.Nodes, size); w > maxW {
			maxW = w
		}
	}
	if parsed.IsCases {
		maxW += measureMathTextW(c, "{", MathFont, size*1.9, false, 0) + 4
	}
	return maxW
}

func renderCompactNoteMathCard(c *ui.Context, key, expr string, baseSize float32, editing bool, t *ui.Theme) ui.Element {
	parsed := mathfmt.ParseBlock(expr)
	baseMathSz := max(float32(14), baseSize+1.2)
	mathSz := baseMathSz
	needsHScroll := false
	card := ui.Box(c.Key(key + "-card")).FillWidth().Background(t.Surface).Radius(6)
	if editing {
		card.Border(1, t.Accent.Alpha(0.55))
	}
	innerMinW := float32(0)
	if bnd := card.LayoutBounds(); bnd.W > 24 {
		innerMinW = bnd.W - 24
	}
	if strings.TrimSpace(expr) != "" {
		natW := measureMathBlockWidth(c, parsed, baseMathSz)
		if innerMinW == 0 {
			card.DrawOver(func(p *ui.Painter, r ui.Rect) {
				if r.W > 24 && natW > r.W-24 {
					p.AnimationFrame()
				}
			})
		} else if natW > innerMinW {
			scaled := max(float32(9.0), baseMathSz*(innerMinW/natW))
			mathSz = scaled
			needsHScroll = measureMathBlockWidth(c, parsed, scaled) > innerMinW
		}
	}
	card.Children(func() {
		ui.ScrollHorizontal(c.Key(key+"-scroll")).FillWidth().Scrollbars(needsHScroll).Padding(9, 12).Children(func() {
			if strings.TrimSpace(expr) == "" {
				row := ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Shrink(0)
				if innerMinW > 0 {
					row.MinWidth(innerMinW)
				} else {
					row.FillWidth()
				}
				row.Children(func() {
					ui.Text(c, i18n.T("输入 LaTeX 数学公式…", "Enter LaTeX math…")).FontSize(12.5).TextColor(t.TextMuted.Alpha(0.65))
				})
				return
			}
			centerRow := ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Shrink(0)
			if innerMinW > 0 {
				centerRow.MinWidth(innerMinW)
			} else {
				centerRow.FillWidth()
			}
			centerRow.Children(func() {
				if parsed.IsCases {
					ui.Text(c, "{").Font(MathFont).FontSize(mathSz*1.9).TextColor(t.Text).Padding(0, 4, 0, 0).Shrink(0)
				}
				ui.Column(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
					for _, ln := range parsed.Lines {
						renderMathNodes(c, ln.Nodes, mathSz, t.Text, t.TextMuted)
					}
				})
			})
		})
	})
	return card
}

func mathBlockWidget(st *editor.State, first int, rawExpr string, baseSize float32, uiState *InteractiveState, onModify func(), onCopy func(string), annCtx blockAnnotationCtx, findMatches []FindMatch, compactNote bool) editor.Block {
	isEditing := uiState != nil && uiState.MathLine == first
	displaySource := rawExpr
	if isEditing {
		displaySource = uiState.MathDraft
	}

	parsed := mathfmt.ParseBlock(displaySource)
	mathSize := baseSize * 1.12
	if mathSize < 16.5 {
		mathSize = 16.5
	}

	estH := float32(30)
	if compactNote {
		estH = 26
	}
	for _, ln := range parsed.Lines {
		estH += estimateLineHeight(ln.Nodes)
	}
	if compactNote && !isEditing && uiState != nil && uiState.CompactBlockHeights != nil {
		if ch := uiState.CompactBlockHeights[first]; ch > 0 {
			estH = ch
		}
	}
	if isEditing {
		if compactNote {
			estH += 100
		} else {
			estH += 136
		}
	}

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("数学公式: ", "Math: ") + mathfmt.FormatInline(rawExpr),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			cardBg := t.Surface.Alpha(0.86)
			cardBorder := t.Border.Alpha(0.82)
			popupBg := t.Background
			popupShadow := ui.RGBA(15, 23, 42, 0.14)
			if t.Dark {
				popupShadow = ui.RGBA(0, 0, 0, 0.52)
			}

			editingNow := uiState != nil && uiState.MathLine == blk.Line
			liveExpr := rawExpr
			if editingNow {
				liveExpr = uiState.MathDraft
			}
			liveParsed := mathfmt.ParseBlock(liveExpr)

			deleteMathBlock := func() {
				buf := st.Buffer
				_, endLine, ok := displayMathRange(buf, blk.Line)
				if !ok {
					if uiState != nil {
						uiState.CloseMathEditor()
					}
					return
				}
				startOff, endOff := linesByteRange(buf, blk.Line, endLine)
				buf.Edit(editor.Edit{Start: startOff, End: endOff, Text: ""})
				if uiState != nil {
					uiState.CloseMathEditor()
				}
				if onModify != nil {
					onModify()
				}
			}

			commitMath := func() {
				CommitMathEditor(st.Buffer, uiState, onModify)
			}

			if compactNote {
				commitAndAdvance := func() {
					CommitMathEditor(st.Buffer, uiState, onModify)
					if st != nil && st.Buffer != nil {
						if _, endLine, ok := displayMathRange(st.Buffer, blk.Line); ok {
							if endLine+1 >= st.Buffer.LineCount() {
								st.Buffer.Edit(editor.Edit{Start: st.Buffer.Len(), End: st.Buffer.Len(), Text: "\n"})
								st.Select(st.Buffer.Len(), st.Buffer.Len())
								if onModify != nil {
									onModify()
								}
							} else {
								off := st.Buffer.Offset(editor.Pos{Line: endLine + 1, Col: 0})
								st.Select(off, off)
							}
						}
					}
					if uiState != nil {
						uiState.NeedMainEditorFocus = true
					}
					c.AnimationFrame()
				}

				e.Padding(4, 0).Children(func() {
					mathWrap := ui.Column(c.Key(fmt.Sprintf("math-wrap-%d", blk.Line))).FillWidth().Gap(6)
					if editingNow && mathWrap.PressedOutside() {
						commitMath()
						editingNow = false
					}
					if !editingNow && uiState != nil {
						blkLine := blk.Line
						mathWrap.DrawOver(func(p *ui.Painter, r ui.Rect) {
							if r.H > 0 {
								measured := r.H + 8
								prev := uiState.CompactBlockHeights[blkLine]
								if measured-prev > 1 || prev-measured > 1 {
									if uiState.CompactBlockHeights == nil {
										uiState.CompactBlockHeights = make(map[int]float32)
									}
									uiState.CompactBlockHeights[blkLine] = measured
									uiState.Rev++
									p.AnimationFrame()
								}
							}
						})
					}
					mathWrap.Children(func() {
						card := renderCompactNoteMathCard(c, fmt.Sprintf("math-%d", blk.Line), liveExpr, baseSize, editingNow, t)
						if card.Clicked() && uiState != nil && !editingNow {
							CollapseMainEditorSelection(st, uiState)
							uiState.OpenMathEditor(blk.Line, rawExpr)
							c.AnimationFrame()
						}
						if !editingNow {
							return
						}
						ui.Column(c.Key(fmt.Sprintf("math-notion-pop-%d", blk.Line))).FillWidth().
							Background(popupBg).Border(1, t.Border).Radius(8).Padding(8, 10).Gap(6).
							Shadow(0, 6, 18, 0, popupShadow).Clip().Transition(uianim.Collapse()).Children(func() {
							if c.Shortcut(ui.Cmd, ui.KeyEnter) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyEnter)) {
								commitAndAdvance()
								return
							}
							if c.Shortcut(0, ui.KeyEscape) {
								uiState.CloseMathEditor()
								uiState.NeedMainEditorFocus = true
								c.AnimationFrame()
								return
							}
							if uiState.MathDraft == "" && (c.Shortcut(0, ui.KeyBackspace) || c.Shortcut(0, ui.KeyDelete)) {
								deleteMathBlock()
								uiState.NeedMainEditorFocus = true
								return
							}

							if uiState.MathEditor == nil || uiState.MathEditor.Buffer == nil {
								buf := editor.NewBuffer(uiState.MathDraft)
								uiState.MathEditor = &editor.State{
									Buffer:         buf,
									SoftWrap:       true,
									LineNumbers:    editor.LineNumbersOff,
									NoIndentGuides: true,
									NoFolding:      true,
									NoActiveLine:   true,
								}
								uiState.MathEditor.Select(buf.Len(), buf.Len())
								uiState.MathEditorSyncVer = buf.Version()
								uiState.MathNeedFocus = true
							}
							mEd := uiState.MathEditor
							if mEd.Buffer.Version() == uiState.MathEditorSyncVer && mEd.Buffer.String() != uiState.MathDraft {
								mEd.Buffer.EditRemote(editor.Edit{Start: 0, End: mEd.Buffer.Len(), Text: uiState.MathDraft})
								uiState.MathEditorSyncVer = mEd.Buffer.Version()
							}
							mTheme := *editor.DefaultTheme(t)
							mTheme.Background = t.Surface
							mTheme.ActiveLine = TransparentEditorColor
							mEd.Font = ui.Font{Family: MonoFont, Size: 12}
							mEd.LineHeight = 1.45
							mEd.Theme = &mTheme
							mEd.SoftWrap = true
							mEd.OnInput = func(ev ui.InputEvent) bool {
								if ev.Kind == ui.InputPointerDown {
									CollapseMainEditorSelection(st, uiState)
									uiState.MathNeedFocus = true
									return false
								}
								if ev.Kind == ui.InputKeyDown {
									if ev.Key == ui.KeyEnter && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
										commitAndAdvance()
										return true
									}
									if ev.Key == ui.KeyEscape {
										uiState.CloseMathEditor()
										uiState.NeedMainEditorFocus = true
										c.AnimationFrame()
										return true
									}
									if (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) && mEd.Buffer.Len() == 0 {
										deleteMathBlock()
										uiState.NeedMainEditorFocus = true
										return true
									}
								}
								return false
							}

							ui.Box(c.Key(fmt.Sprintf("math-edbox-%d", blk.Line))).FillWidth().Height(58).Radius(6).
								Background(t.Surface).Border(1, t.Border).Padding(5, 7).Clip().Children(func() {
								edEl := editor.View(c.Key(fmt.Sprintf("math-ed-%d", blk.Line)), mEd).
									Fill().FocusRingColor(ui.Transparent)
								if uiState.MathNeedFocus {
									edEl.Focus()
									uiState.MathNeedFocus = false
								}
							})
							if curVer := mEd.Buffer.Version(); curVer != uiState.MathEditorSyncVer {
								uiState.MathEditorSyncVer = curVer
								uiState.MathDraft = mEd.Buffer.String()
							}

							ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
								if strings.TrimSpace(uiState.MathDraft) == "" {
									if ui.Button(c.Key(fmt.Sprintf("math-del-%d", blk.Line)), i18n.T("删除", "Delete")).
										KeepFocus().Shrink(0).FontSize(11).Padding(3, 9).Radius(6).
										Border(0, ui.Transparent).Background(t.Danger.Alpha(0.12)).TextColor(t.Danger).Clicked() {
										deleteMathBlock()
										uiState.NeedMainEditorFocus = true
										return
									}
								} else {
									if ui.Button(c.Key(fmt.Sprintf("math-cancel-%d", blk.Line)), i18n.T("取消", "Cancel")).
										KeepFocus().Shrink(0).FontSize(11).Padding(3, 9).Radius(6).
										Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Clicked() {
										uiState.CloseMathEditor()
										uiState.NeedMainEditorFocus = true
										c.AnimationFrame()
										return
									}
								}
								ui.Spacer(c)
								if ui.PrimaryButton(c.Key(fmt.Sprintf("math-done-%d", blk.Line)), i18n.T("完成 ↵", "Done ↵")).
									KeepFocus().Shrink(0).FontSize(11.5).Padding(3, 12).Radius(6).Clicked() {
									commitAndAdvance()
								}
							})
						})
					})
				})
				return
			}

			e.Padding(8, 0).Children(func() {
				mathWrap := ui.Column(c.Key(fmt.Sprintf("math-wrap-%d", blk.Line))).FillWidth().Gap(8)
				// 点击文档其他段落或公式块外部任意区域时，自动保存并退出公式编辑态（继续渲染卡片避免闪空）
				if editingNow && mathWrap.PressedOutside() {
					commitMath()
					editingNow = false
				}
				mathWrap.Children(func() {
					// 1. Notion 风格上方渲染卡片（圆弧 12px，行间公式严格居中，超长公式自动横向平滑滚动，支持公式评价注释与查找高亮）
					card := ui.Box(c.Key(fmt.Sprintf("math-card-%d", blk.Line))).FillWidth().
						Background(cardBg).Border(1, cardBorder).Radius(12).Transition(uianim.ColorFade())
					if annBorder, ok := annCtx.borderColor(); ok {
						card.Border(1.4, annBorder)
					}
					if len(findMatches) > 0 {
						activeHit := false
						for _, fm := range findMatches {
							if fm.Active {
								activeHit = true
								break
							}
						}
						if activeHit {
							card.Background(ui.RGBA(249, 115, 22, 0.14)).Border(1.8, ui.RGBA(249, 115, 22, 0.85))
						} else {
							card.Background(ui.RGBA(250, 204, 21, 0.12)).Border(1.4, ui.RGBA(245, 158, 11, 0.65))
						}
					}
					if editingNow {
						card.Border(1, t.Accent.Alpha(0.6))
					}
					// 计算卡片可用内宽，保证 ScrollHorizontal 内部在公式未溢出时完整居中显示
					innerMinW := float32(0)
					if bnd := card.LayoutBounds(); bnd.W > 44 {
						innerMinW = bnd.W - 40
					}
					var commentBtnAreaClicked bool
					card.Children(func() {
						ui.Column(c).FillWidth().Padding(16, 20).Gap(10).Children(func() {
							if strings.TrimSpace(liveExpr) == "" {
								ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
									ui.Text(c, i18n.T("输入 LaTeX 数学公式…", "Enter LaTeX math…")).FontSize(13).TextColor(t.TextMuted.Alpha(0.65))
								})
								return
							}
							ui.ScrollHorizontal(c.Key(fmt.Sprintf("math-hscroll-%d", blk.Line))).FillWidth().Scrollbars(false).Children(func() {
								centerRow := ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Shrink(0)
								if innerMinW > 0 {
									centerRow.MinWidth(innerMinW)
								} else {
									centerRow.FillWidth()
								}
								centerRow.Children(func() {
									if liveParsed.IsCases {
										ui.Text(c, "{").Font(MathFont).FontSize(mathSize*2.1).TextColor(t.Text).
											Padding(0, 6, 0, 0).Shrink(0)
									}
									ui.Column(c).AlignItems(ui.Center).Gap(12).Shrink(0).Children(func() {
										for _, ln := range liveParsed.Lines {
											renderMathNodes(c, ln.Nodes, mathSize, t.Text, t.TextMuted)
										}
									})
								})
							})
						})

						// 公式卡片右上角：评价/注释入口（始终淡显、悬停清晰，已有注释时常驻彩色数量徽章；点击不误触展开源码浮层）
						if annCtx.enabled {
							ui.Row(c).Absolute().Top(6).Right(8).Gap(4).AlignItems(ui.Center).Children(func() {
								if renderBlockCommentButton(c, fmt.Sprintf("math-ann-%d", blk.Line), annotations.TargetMath, blk.Line, strings.TrimSpace(liveExpr), annCtx, true) {
									commentBtnAreaClicked = true
								}
							})
						}
					})
					if card.Clicked() && !commentBtnAreaClicked && uiState != nil && !editingNow {
						CollapseMainEditorSelection(st, uiState)
						uiState.OpenMathEditor(blk.Line, rawExpr)
					}

					// 2. Notion 风格下方白色圆角编辑浮层（支持选中子公式片段直接批注！）
					if editingNow {
						ui.Column(c.Key(fmt.Sprintf("math-notion-pop-%d", blk.Line))).FillWidth().MaxWidth(620).
							Background(popupBg).Border(1, t.Border).Radius(12).Padding(12, 14).Gap(8).
							Shadow(0, 10, 28, 0, popupShadow).Clip().Transition(uianim.Collapse()).Children(func() {
							if c.Shortcut(ui.Cmd, ui.KeyEnter) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyEnter)) {
								commitMath()
								return
							}
							if c.Shortcut(0, ui.KeyEscape) {
								uiState.CloseMathEditor()
								return
							}
							if uiState.MathDraft == "" && (c.Shortcut(0, ui.KeyBackspace) || c.Shortcut(0, ui.KeyDelete)) {
								deleteMathBlock()
								return
							}

							if uiState.MathEditor == nil || uiState.MathEditor.Buffer == nil {
								buf := editor.NewBuffer(uiState.MathDraft)
								uiState.MathEditor = &editor.State{
									Buffer:         buf,
									SoftWrap:       true,
									LineNumbers:    editor.LineNumbersOff,
									NoIndentGuides: true,
									NoFolding:      true,
									NoActiveLine:   true,
								}
								uiState.MathEditor.Select(buf.Len(), buf.Len())
								uiState.MathEditorSyncVer = buf.Version()
								uiState.MathNeedFocus = true
							}
							mEd := uiState.MathEditor
							// 双向同步 MathDraft 与 MathEditor：若外部直接修改 MathDraft 则同步入编辑器，否则跟随用户输入
							if mEd.Buffer.Version() == uiState.MathEditorSyncVer && mEd.Buffer.String() != uiState.MathDraft {
								mEd.Buffer.EditRemote(editor.Edit{Start: 0, End: mEd.Buffer.Len(), Text: uiState.MathDraft})
								uiState.MathEditorSyncVer = mEd.Buffer.Version()
							}
							mTheme := *editor.DefaultTheme(t)
							mTheme.Background = t.Surface
							mTheme.ActiveLine = TransparentEditorColor
							mEd.Font = ui.Font{Family: MonoFont, Size: 13}
							mEd.LineHeight = 1.5
							mEd.Theme = &mTheme
							mEd.SoftWrap = true
							mEd.OnInput = func(ev ui.InputEvent) bool {
								if ev.Kind == ui.InputPointerDown {
									CollapseMainEditorSelection(st, uiState)
									uiState.MathNeedFocus = true
									return false
								}
								if ev.Kind == ui.InputKeyDown {
									if ev.Key == ui.KeyEnter && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
										commitMath()
										return true
									}
									if ev.Key == ui.KeyEscape {
										uiState.CloseMathEditor()
										return true
									}
									if (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) && mEd.Buffer.Len() == 0 {
										deleteMathBlock()
										return true
									}
								}
								return false
							}

							// 读取用户在公式源码编辑器内划选的子公式（支持精准批注公式中的某一部分）
							selectedSubFormula := ""
							if msels := mEd.Selections(); len(msels) > 0 && msels[0].End() > msels[0].Start() {
								selectedSubFormula = strings.TrimSpace(mEd.Buffer.Slice(msels[0].Start(), msels[0].End()))
							}

							ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
								ui.Box(c.Key(fmt.Sprintf("math-edbox-%d", blk.Line))).Grow(1).Height(80).Radius(8).
									Background(t.Surface).Border(1, t.Border).Padding(6, 8).Clip().Children(func() {
									edEl := editor.View(c.Key(fmt.Sprintf("math-ed-%d", blk.Line)), mEd).
										Fill().FocusRingColor(ui.Transparent)
									if uiState.MathNeedFocus {
										edEl.Focus()
										uiState.MathNeedFocus = false
									}
								})
								if curVer := mEd.Buffer.Version(); curVer != uiState.MathEditorSyncVer {
									uiState.MathEditorSyncVer = curVer
									uiState.MathDraft = mEd.Buffer.String()
								}

								ui.Column(c).Gap(6).AlignItems(ui.Stretch).Shrink(0).Children(func() {
									if ui.PrimaryButton(c.Key(fmt.Sprintf("math-done-%d", blk.Line)), i18n.T("完成 ↵", "Done ↵")).
										FontSize(12.5).Padding(5, 16).Radius(8).Clicked() {
										commitMath()
									}
									if annCtx.enabled && annCtx.onAnnotate != nil {
										annBtnLabel := i18n.T("批注公式", "Annotate")
										annQuote := strings.TrimSpace(uiState.MathDraft)
										if selectedSubFormula != "" {
											annBtnLabel = i18n.T("批注选中", "Annotate Sel")
											annQuote = selectedSubFormula
										}
										if ui.Button(c.Key(fmt.Sprintf("math-pop-ann-%d", blk.Line)), annBtnLabel).
											KeepFocus().FontSize(11).Padding(4, 10).Radius(7).
											Border(1, t.Accent.Alpha(0.4)).Background(t.Accent.Alpha(0.10)).TextColor(t.Accent).Clicked() {
											commitMath()
											annCtx.onAnnotate(annotations.TargetMath, blk.Line, annQuote)
											return
										}
									}
									ui.Row(c).Gap(4).Children(func() {
										if ui.Button(c.Key(fmt.Sprintf("math-copy-%d", blk.Line)), i18n.T("复制", "Copy")).
											KeepFocus().FontSize(11).Padding(3, 9).Radius(7).
											Border(0, ui.Transparent).Background(t.Surface).TextColor(t.TextMuted).Clicked() {
											if onCopy != nil {
												onCopy(uiState.MathDraft)
											}
										}
										if strings.TrimSpace(uiState.MathDraft) == "" {
											if ui.Button(c.Key(fmt.Sprintf("math-del-%d", blk.Line)), i18n.T("删除", "Delete")).
												KeepFocus().FontSize(11).Padding(3, 9).Radius(7).
												Border(0, ui.Transparent).Background(t.Danger.Alpha(0.12)).TextColor(t.Danger).Clicked() {
												deleteMathBlock()
												return
											}
										} else {
											if ui.Button(c.Key(fmt.Sprintf("math-cancel-%d", blk.Line)), i18n.T("取消", "Cancel")).
												KeepFocus().FontSize(11).Padding(3, 9).Radius(7).
												Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Clicked() {
												uiState.CloseMathEditor()
											}
										}
									})
								})
							})

							tip := i18n.T("实时预览 · 可在上方划选部分公式后点击「批注选中」 · Ctrl+Enter 完成 · Esc 取消", "Live preview · Select a sub-formula above to annotate · Ctrl+Enter Done · Esc Cancel")
							if strings.TrimSpace(uiState.MathDraft) == "" {
								tip = i18n.T("公式块已为空 · 再按 Backspace 或点击「删除」移除公式块", "Empty math block · Press Backspace again or click Delete to remove")
							}
							ui.Text(c, tip).FontSize(10.5).TextColor(t.TextMuted)
						})
					}
				})
			})
		},
	}
}

func estimateLineHeight(nodes []mathfmt.Node) float32 {
	h := float32(34)
	for _, n := range nodes {
		switch n.Kind {
		case mathfmt.NodeScript:
			if len(n.Sub) > 0 && len(n.Sup) > 0 && h < 40 {
				h = 40
			}
			if sub := estimateLineHeight(n.Base); sub > h {
				h = sub
			}
		case mathfmt.NodeBrace:
			if h < 86 {
				h = 86
			}
		case mathfmt.NodeFrac, mathfmt.NodeBigOp:
			if h < 58 {
				h = 58
			}
		case mathfmt.NodeSqrt:
			sub := estimateLineHeight(n.Body) + 6
			if sub > h {
				h = sub
			}
		case mathfmt.NodeMatrix:
			mh := float32(max(1, len(n.MatrixRows)))*28 + 14
			if mh > h {
				h = mh
			}
		case mathfmt.NodeDelim:
			sub := estimateLineHeight(n.Body)
			if hasTallMathNode(n.Body) {
				sub += 4
			}
			if sub > h {
				h = sub
			}
		}
	}
	return h
}

func renderMathNodes(c *ui.Context, nodes []mathfmt.Node, size float32, color, muted ui.Color) {
	ui.Row(c).AlignItems(ui.Center).Gap(1).Shrink(0).Children(func() {
		var spanBuf []ui.Span
		flushSpans := func() {
			if len(spanBuf) == 0 {
				return
			}
			var leadSpaces, trailSpaces int
			for len(spanBuf) > 0 {
				trimmed := strings.TrimLeft(spanBuf[0].Text, " ")
				leadSpaces += len(spanBuf[0].Text) - len(trimmed)
				if trimmed != "" {
					spanBuf[0].Text = trimmed
					break
				}
				spanBuf = spanBuf[1:]
			}
			for len(spanBuf) > 0 {
				last := len(spanBuf) - 1
				trimmed := strings.TrimRight(spanBuf[last].Text, " ")
				trailSpaces += len(spanBuf[last].Text) - len(trimmed)
				if trimmed != "" {
					spanBuf[last].Text = trimmed
					break
				}
				spanBuf = spanBuf[:last]
			}
			spaceW := max(float32(3.5), size*0.26)
			if len(spanBuf) == 0 {
				if leadSpaces+trailSpaces > 0 {
					ui.Box(c).Width(spaceW * float32(min(leadSpaces+trailSpaces, 3))).Shrink(0)
				}
				spanBuf = nil
				return
			}
			rt := ui.RichText(c, spanBuf...).Font(MathFont).FontSize(size).TextColor(color).SingleLine().Shrink(0)
			if leadSpaces > 0 || trailSpaces > 0 {
				rt.Padding(0, float32(min(trailSpaces, 2))*spaceW, 0, float32(min(leadSpaces, 2))*spaceW)
			}
			spanBuf = nil
		}

		for _, n := range nodes {
			switch n.Kind {
			case mathfmt.NodeText:
				w := 0
				if n.Bold {
					w = 700
				}
				spanBuf = append(spanBuf, ui.Span{
					Text:   n.Text,
					Italic: n.Italic,
					Weight: w,
					Color:  color,
				})

			case mathfmt.NodeProse:
				flushSpans()
				txt := ui.Text(c, n.Text).Font(ProseFont).FontSize(size * 0.88).TextColor(color).SingleLine().Shrink(0)
				if n.Bold {
					txt.Bold()
				}
				if n.Italic {
					txt.Italic()
				}

			case mathfmt.NodeScript:
				if isSimpleScript(n) {
					appendSimpleNodes(&spanBuf, n.Base, size, 0, color)
					if len(n.Sub) > 0 {
						appendSimpleNodes(&spanBuf, n.Sub, size*0.72, -size*0.20, color)
					}
					if len(n.Sup) > 0 {
						appendSimpleNodes(&spanBuf, n.Sup, size*0.72, size*0.36, color)
					}
				} else {
					flushSpans()
					tallBase := hasTallMathNode(n.Base)
					rowAlign := ui.Center
					if len(n.Sub) == 0 && len(n.Sup) > 0 && tallBase {
						rowAlign = ui.Start
					}
					offsetH := max(float32(6), size*0.44)
					scriptGap := float32(0)
					if len(n.Sup) > 0 && len(n.Sub) > 0 {
						scriptGap = max(float32(1.5), size*0.09)
					}
					italicCorr := float32(0)
					if len(n.Sup) > 0 && endsWithItalic(n.Base) {
						italicCorr = max(float32(3.0), size*0.20)
					}
					ui.Row(c).AlignItems(rowAlign).Gap(1.5).Shrink(0).Children(func() {
						renderMathNodes(c, n.Base, size, color, muted)
						ui.Column(c).AlignItems(ui.Start).Gap(scriptGap).Shrink(0).Children(func() {
							if len(n.Sup) == 0 && len(n.Sub) > 0 {
								ui.Box(c).Height(offsetH)
							}
							if len(n.Sup) > 0 {
								if italicCorr > 0 {
									ui.Box(c).Padding(0, 0, 0, italicCorr).Shrink(0).Children(func() {
										renderMathNodes(c, n.Sup, size*0.70, color, muted)
									})
								} else {
									renderMathNodes(c, n.Sup, size*0.70, color, muted)
								}
							}
							if len(n.Sub) > 0 {
								renderMathNodes(c, n.Sub, size*0.70, color, muted)
							} else if len(n.Sup) > 0 && !tallBase {
								ui.Box(c).Height(offsetH)
							}
						})
					})
				}

			case mathfmt.NodeFrac:
				flushSpans()
				subSize := size * 0.84
				minSub := float32(12)
				if size < 14 {
					minSub = max(float32(7.5), size*0.72)
				}
				if subSize < minSub {
					subSize = minSub
				}
				ui.Column(c).AlignItems(ui.Center).Padding(0, 5).Gap(2).Shrink(0).Children(func() {
					ui.Box(c).Padding(0, 4).Shrink(0).Children(func() {
						renderMathNodes(c, n.Num, subSize, color, muted)
					})
					ui.Box(c).FillWidth().Height(1.25).Background(color)
					ui.Box(c).Padding(0, 4).Shrink(0).Children(func() {
						renderMathNodes(c, n.Den, subSize, color, muted)
					})
				})

			case mathfmt.NodeSqrt:
				flushSpans()
				radW := max(float32(15), size*0.82)
				if size < 14 {
					radW = max(float32(9), size*0.82)
				}
				ui.Row(c).AlignItems(ui.Stretch).Padding(0, 3).Shrink(0).Children(func() {
					if len(n.Index) > 0 {
						ui.Box(c).Padding(0, 0, 0, 0).AlignItems(ui.Start).Shrink(0).Children(func() {
							renderMathNodes(c, n.Index, size*0.62, color, muted)
						})
					}
					// 用矢量 Path 绘制自适应高度的 TeX 风格完整根号（左起笔钩 + 粗下折 + 细斜上直连顶横线 vinculum）
					radBox := ui.Row(c).AlignItems(ui.Stretch).Shrink(0)
					radColor := color
					radBox.DrawOver(func(p *ui.Painter, r ui.Rect) {
						if r.W <= radW || r.H <= 4 {
							return
						}
						topY := r.Y + 1.5
						botY := r.Y + r.H - 2.0
						midY := r.Y + r.H*0.58
						if r.H < size*1.8 {
							midY = r.Y + r.H*0.48
						}
						x0 := r.X + 1.0
						xHook := r.X + radW*0.26
						xValley := r.X + radW*0.56
						xTop := r.X + radW
						xEnd := r.X + r.W - 1.0

						var hook ui.Path
						hook.MoveTo(x0, midY+2.2).LineTo(xHook, midY)
						p.StrokePath(&hook, 1.3, radColor)

						var down ui.Path
						down.MoveTo(xHook, midY).LineTo(xValley, botY)
						p.StrokePath(&down, 2.0, radColor)

						var upAndBar ui.Path
						upAndBar.MoveTo(xValley, botY).LineTo(xTop, topY).LineTo(xEnd, topY)
						p.StrokePath(&upAndBar, 1.35, radColor)
					})
					radBox.Children(func() {
						ui.Box(c).Width(radW).Shrink(0)
						ui.Box(c).Padding(5, 5, 2, 3).Shrink(0).Children(func() {
							renderMathNodes(c, n.Body, size*0.96, color, muted)
						})
					})
				})

			case mathfmt.NodeBigOp:
				flushSpans()
				ui.Column(c).AlignItems(ui.Center).Padding(0, 4).Gap(0).Shrink(0).Children(func() {
					if len(n.Sup) > 0 {
						renderMathNodes(c, n.Sup, size*0.64, color, muted)
					}
					opSize := size * 1.45
					if n.OpText == "lim" {
						opSize = size * 1.05
					}
					ui.Text(c, n.OpText).Font(MathFont).FontSize(opSize).TextColor(color).SingleLine().Shrink(0)
					if len(n.Sub) > 0 {
						renderMathNodes(c, n.Sub, size*0.64, color, muted)
					}
				})

			case mathfmt.NodeBrace:
				flushSpans()
				labelSize := size * 0.68
				minLabel := float32(11)
				if size < 14 {
					minLabel = max(float32(7.0), size*0.64)
				}
				if labelSize < minLabel {
					labelSize = minLabel
				}
				ui.Column(c).AlignItems(ui.Center).Padding(0, 4).Gap(2).Shrink(0).Children(func() {
					if n.Over {
						if len(n.Label) > 0 {
							renderMathNodes(c, n.Label, labelSize, muted, muted)
						}
						ui.Box(c).FillWidth().Height(5).Radius(3).
							BorderWidth(1, 1, 0, 1).BorderColor(muted.Alpha(0.75))
						renderMathNodes(c, n.Body, size, color, muted)
					} else {
						renderMathNodes(c, n.Body, size, color, muted)
						ui.Box(c).FillWidth().Height(5).Radius(3).
							BorderWidth(0, 1, 1, 1).BorderColor(muted.Alpha(0.75))
						if len(n.Label) > 0 {
							renderMathNodes(c, n.Label, labelSize, muted, muted)
						}
					}
				})

			case mathfmt.NodeAccent:
				flushSpans()
				// 对称上下留白保持被修饰符号与周围基线严格居中对齐，再用矢量路径绘制重音符号避免偏移。
				vp := max(float32(3), size*0.22)
				accentSym := n.AccentSym
				box := ui.Box(c).Padding(vp, 1.5, vp, 1.5).Shrink(0)
				box.Children(func() {
					renderMathNodes(c, n.Body, size, color, muted)
				})
				box.DrawOver(func(p *ui.Painter, r ui.Rect) {
					if r.W < 3 || r.H < 4 {
						return
					}
					col := color.Alpha(0.92)
					strokeW := max(float32(1.1), size*0.075)
					cx := r.X + r.W*0.5
					hw := max(float32(3.4), min(r.W*0.34, size*0.29))
					var path ui.Path
					switch accentSym {
					case "underline":
						uy := r.Y + r.H - vp*0.78
						path.MoveTo(r.X+1.5, uy).LineTo(r.X+r.W-1.5, uy)
						p.StrokePath(&path, strokeW, col)
					case "overline":
						ay := r.Y + vp*0.78
						path.MoveTo(r.X+1.5, ay).LineTo(r.X+r.W-1.5, ay)
						p.StrokePath(&path, strokeW, col)
					case "bar":
						ay := r.Y + vp*0.78
						l := max(r.X+1.5, cx-hw*1.15)
						rr := min(r.X+r.W-1.5, cx+hw*1.15)
						path.MoveTo(l, ay).LineTo(rr, ay)
						p.StrokePath(&path, strokeW, col)
					case "vec":
						ay := r.Y + vp*0.80
						ah := max(float32(2.1), size*0.13)
						path.MoveTo(cx-hw, ay).LineTo(cx+hw, ay)
						path.MoveTo(cx+hw-ah, ay-ah*0.72).LineTo(cx+hw, ay).LineTo(cx+hw-ah, ay+ah*0.72)
						p.StrokePath(&path, strokeW, col)
					case "tilde":
						ay := r.Y + vp*0.78
						path.MoveTo(cx-hw, ay+1.0).CubeTo(cx-hw*0.35, ay-1.8, cx+hw*0.35, ay+2.8, cx+hw, ay-0.2)
						p.StrokePath(&path, strokeW, col)
					case "dot":
						ay := r.Y + vp*0.78
						dw := max(float32(1.4), size*0.09)
						path.MoveTo(cx-dw*0.5, ay).LineTo(cx+dw*0.5, ay)
						p.StrokePath(&path, dw*1.3, col)
					case "ddot":
						ay := r.Y + vp*0.78
						dw := max(float32(1.3), size*0.085)
						dx := max(float32(2.0), size*0.12)
						var p1, p2 ui.Path
						p1.MoveTo(cx-dx-dw*0.5, ay).LineTo(cx-dx+dw*0.5, ay)
						p2.MoveTo(cx+dx-dw*0.5, ay).LineTo(cx+dx+dw*0.5, ay)
						p.StrokePath(&p1, dw*1.25, col)
						p.StrokePath(&p2, dw*1.25, col)
					default: // "hat"
						ay := r.Y + max(float32(1.2), vp*0.42)
						chH := max(float32(2.5), size*0.17)
						path.MoveTo(cx-hw, ay+chH).LineTo(cx, ay).LineTo(cx+hw, ay+chH)
						p.StrokePath(&path, strokeW, col)
					}
				})

			case mathfmt.NodeMatrix:
				flushSpans()
				renderMathMatrix(c, n, size, color, muted)

			case mathfmt.NodeDelim:
				if hasTallMathNode(n.Body) {
					flushSpans()
					ui.Row(c).AlignItems(ui.Stretch).Gap(2).Shrink(0).Children(func() {
						drawMathBracket(c, n.Delim[0], color)
						ui.Row(c).AlignItems(ui.Center).Shrink(0).Children(func() {
							renderMathNodes(c, n.Body, size, color, muted)
						})
						drawMathBracket(c, n.Delim[1], color)
					})
				} else if canInlineDelimBody(n.Body) {
					if n.Delim[0] != "" {
						spanBuf = append(spanBuf, ui.Span{Text: n.Delim[0], Font: MathFont, Size: size, Color: color})
					}
					appendSimpleMathSequence(&spanBuf, n.Body, size, color)
					if n.Delim[1] != "" {
						spanBuf = append(spanBuf, ui.Span{Text: n.Delim[1], Font: MathFont, Size: size, Color: color})
					}
				} else {
					flushSpans()
					inline := make([]mathfmt.Node, 0, len(n.Body)+2)
					if n.Delim[0] != "" {
						inline = append(inline, mathfmt.Node{Kind: mathfmt.NodeText, Text: n.Delim[0]})
					}
					inline = append(inline, n.Body...)
					if n.Delim[1] != "" {
						inline = append(inline, mathfmt.Node{Kind: mathfmt.NodeText, Text: n.Delim[1]})
					}
					renderMathNodes(c, inline, size, color, muted)
				}
			}
		}
		flushSpans()
	})
}

func hasTallMathNode(nodes []mathfmt.Node) bool {
	for _, n := range nodes {
		switch n.Kind {
		case mathfmt.NodeFrac, mathfmt.NodeBigOp, mathfmt.NodeBrace, mathfmt.NodeMatrix:
			return true
		case mathfmt.NodeSqrt, mathfmt.NodeDelim:
			if hasTallMathNode(n.Body) {
				return true
			}
		case mathfmt.NodeScript:
			if hasTallMathNode(n.Base) {
				return true
			}
		}
	}
	return false
}

func canInlineDelimBody(nodes []mathfmt.Node) bool {
	for _, n := range nodes {
		switch n.Kind {
		case mathfmt.NodeText:
		case mathfmt.NodeScript:
			if !isSimpleScript(n) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func appendSimpleMathSequence(dst *[]ui.Span, nodes []mathfmt.Node, size float32, color ui.Color) {
	for _, n := range nodes {
		switch n.Kind {
		case mathfmt.NodeText, mathfmt.NodeProse:
			appendSimpleNodes(dst, []mathfmt.Node{n}, size, 0, color)
		case mathfmt.NodeScript:
			appendSimpleNodes(dst, n.Base, size, 0, color)
			if len(n.Sub) > 0 {
				appendSimpleNodes(dst, n.Sub, size*0.72, -size*0.20, color)
			}
			if len(n.Sup) > 0 {
				appendSimpleNodes(dst, n.Sup, size*0.72, size*0.36, color)
			}
		}
	}
}

func drawMathBracket(c *ui.Context, delim string, color ui.Color) {
	if delim == "" {
		return
	}
	bw := float32(9)
	if delim == "‖" || delim == "/" || delim == "\\" {
		bw = 10
	}
	box := ui.Box(c).Width(bw).Shrink(0)
	col := color.Alpha(0.9)
	box.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if r.H < 4 {
			return
		}
		y0, y1 := r.Y+2, r.Y+r.H-2
		midY := (y0 + y1) * 0.5
		var path ui.Path
		switch delim {
		case "[":
			path.MoveTo(r.X+r.W-1, y0).LineTo(r.X+2.5, y0).LineTo(r.X+2.5, y1).LineTo(r.X+r.W-1, y1)
			p.StrokePath(&path, 1.4, col)
		case "]":
			path.MoveTo(r.X+1, y0).LineTo(r.X+r.W-2.5, y0).LineTo(r.X+r.W-2.5, y1).LineTo(r.X+1, y1)
			p.StrokePath(&path, 1.4, col)
		case "(":
			path.MoveTo(r.X+r.W-1.5, y0).CubeTo(r.X+1.5, y0+(y1-y0)*0.22, r.X+1.5, y1-(y1-y0)*0.22, r.X+r.W-1.5, y1)
			p.StrokePath(&path, 1.4, col)
		case ")":
			path.MoveTo(r.X+1.5, y0).CubeTo(r.X+r.W-1.5, y0+(y1-y0)*0.22, r.X+r.W-1.5, y1-(y1-y0)*0.22, r.X+1.5, y1)
			p.StrokePath(&path, 1.4, col)
		case "{":
			xOut, xMid, xIn := r.X+1.5, r.X+r.W*0.52, r.X+r.W-1
			path.MoveTo(xIn, y0).LineTo(xMid, y0+3).LineTo(xMid, midY-3).LineTo(xOut, midY).LineTo(xMid, midY+3).LineTo(xMid, y1-3).LineTo(xIn, y1)
			p.StrokePath(&path, 1.35, col)
		case "}":
			xIn, xMid, xOut := r.X+1, r.X+r.W*0.48, r.X+r.W-1.5
			path.MoveTo(xIn, y0).LineTo(xMid, y0+3).LineTo(xMid, midY-3).LineTo(xOut, midY).LineTo(xMid, midY+3).LineTo(xMid, y1-3).LineTo(xIn, y1)
			p.StrokePath(&path, 1.35, col)
		case "|":
			cx := r.X + r.W*0.5
			path.MoveTo(cx, y0).LineTo(cx, y1)
			p.StrokePath(&path, 1.4, col)
		case "‖":
			cx := r.X + r.W*0.5
			var p1, p2 ui.Path
			p1.MoveTo(cx-2, y0).LineTo(cx-2, y1)
			p2.MoveTo(cx+2, y0).LineTo(cx+2, y1)
			p.StrokePath(&p1, 1.25, col)
			p.StrokePath(&p2, 1.25, col)
		case "⟨":
			path.MoveTo(r.X+r.W-1.5, y0).LineTo(r.X+2, midY).LineTo(r.X+r.W-1.5, y1)
			p.StrokePath(&path, 1.4, col)
		case "⟩":
			path.MoveTo(r.X+1.5, y0).LineTo(r.X+r.W-2, midY).LineTo(r.X+1.5, y1)
			p.StrokePath(&path, 1.4, col)
		case "⌊":
			path.MoveTo(r.X+2.5, y0).LineTo(r.X+2.5, y1).LineTo(r.X+r.W-1, y1)
			p.StrokePath(&path, 1.4, col)
		case "⌋":
			path.MoveTo(r.X+r.W-2.5, y0).LineTo(r.X+r.W-2.5, y1).LineTo(r.X+1, y1)
			p.StrokePath(&path, 1.4, col)
		case "⌈":
			path.MoveTo(r.X+r.W-1, y0).LineTo(r.X+2.5, y0).LineTo(r.X+2.5, y1)
			p.StrokePath(&path, 1.4, col)
		case "⌉":
			path.MoveTo(r.X+1, y0).LineTo(r.X+r.W-2.5, y0).LineTo(r.X+r.W-2.5, y1)
			p.StrokePath(&path, 1.4, col)
		case "/":
			path.MoveTo(r.X+r.W-2, y0).LineTo(r.X+2, y1)
			p.StrokePath(&path, 1.35, col)
		case "\\":
			path.MoveTo(r.X+2, y0).LineTo(r.X+r.W-2, y1)
			p.StrokePath(&path, 1.35, col)
		}
	})
}

// renderMathMatrix 使用自适应矢量括号与网格列对齐渲染 LaTeX 矩阵环境（pmatrix / bmatrix / vmatrix / Vmatrix / Bmatrix / matrix）。
func renderMathMatrix(c *ui.Context, n mathfmt.Node, size float32, color, muted ui.Color) {
	if len(n.MatrixRows) == 0 {
		return
	}
	cols := 0
	for _, r := range n.MatrixRows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	cellSize := size * 0.90
	minCell := float32(12)
	if size < 14 {
		minCell = max(float32(7.5), size*0.72)
	}
	if cellSize < minCell {
		cellSize = minCell
	}

	ui.Row(c).AlignItems(ui.Stretch).Padding(0, 4).Gap(3).Shrink(0).Children(func() {
		drawMathBracket(c, n.MatrixDelim[0], color)
		ui.Row(c).Gap(14).Padding(3, 4).AlignItems(ui.Center).Shrink(0).Children(func() {
			// 按列堆叠确保每一列视觉水平居中对齐
			for ci := 0; ci < cols; ci++ {
				ui.Column(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
					for ri := range n.MatrixRows {
						var cell []mathfmt.Node
						if ci < len(n.MatrixRows[ri]) {
							cell = n.MatrixRows[ri][ci]
						}
						if len(cell) == 0 {
							ui.Text(c, " ").Font(MathFont).FontSize(cellSize)
						} else {
							renderMathNodes(c, cell, cellSize, color, muted)
						}
					}
				})
			}
		})
		drawMathBracket(c, n.MatrixDelim[1], color)
	})
}

func isSimpleScript(n mathfmt.Node) bool {
	if len(n.Sub) > 0 && len(n.Sup) > 0 {
		return false
	}
	if len(n.Sup) > 0 && endsWithItalic(n.Base) {
		return false
	}
	return allTextOnly(n.Base) && allTextOnly(n.Sub) && allTextOnly(n.Sup)
}

func endsWithItalic(nodes []mathfmt.Node) bool {
	for i := len(nodes) - 1; i >= 0; i-- {
		n := nodes[i]
		switch n.Kind {
		case mathfmt.NodeText, mathfmt.NodeProse:
			if strings.TrimSpace(n.Text) == "" {
				continue
			}
			return n.Italic
		case mathfmt.NodeAccent, mathfmt.NodeDelim:
			return endsWithItalic(n.Body)
		case mathfmt.NodeScript:
			if len(n.Sub) == 0 && len(n.Sup) == 0 {
				return endsWithItalic(n.Base)
			}
			return false
		default:
			return false
		}
	}
	return false
}

func allTextOnly(nodes []mathfmt.Node) bool {
	for _, n := range nodes {
		if n.Kind != mathfmt.NodeText {
			return false
		}
	}
	return true
}

func appendSimpleNodes(spans *[]ui.Span, nodes []mathfmt.Node, size, shift float32, color ui.Color) {
	for _, n := range nodes {
		if n.Kind == mathfmt.NodeText {
			w := 0
			if n.Bold {
				w = 700
			}
			*spans = append(*spans, ui.Span{
				Text:          n.Text,
				Size:          size,
				BaselineShift: shift,
				Italic:        n.Italic,
				Weight:        w,
				Color:         color,
			})
		}
	}
}
