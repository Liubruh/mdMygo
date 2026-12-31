package app

import (
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/palette"
	"github.com/Liubruh/mdMygo/internal/search"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// ==================== 1. 悬浮式查找与替换面板（右上角不推挤正文画布） ====================

func (w *WindowController) openFindOverlay(withReplace bool) {
	w.Finding = true
	if tab := w.activeTab(); tab != nil && tab.IsPDF && tab.PDF != nil {
		w.ReplaceOpen = false
		w.FindError = ""
		w.findFocusNeeded = true
		w.MatchIdx = 0
		w.lastPDFSearchTab = nil
		w.lastPDFSearchRev = 0
		if w.Query == "" && tab.PDF.SearchQuery != "" {
			w.Query = tab.PDF.SearchQuery
		}
		if w.Query != "" {
			tab.PDF.RunSearch(w.Query)
		}
		return
	}
	if withReplace {
		w.ReplaceOpen = true
	}
	w.findFocusNeeded = true
	// 若当前有单行选区，自动填入查找框
	if w.Editor != nil && w.Editor.Buffer != nil {
		if sels := w.Editor.Selections(); len(sels) > 0 {
			lo, hi := sels[0].Start(), sels[0].End()
			if hi > lo && hi-lo <= 120 {
				sel := w.Editor.Buffer.Slice(lo, hi)
				if !strings.ContainsAny(sel, "\r\n") {
					w.Query = sel
				}
			}
		}
	}
	w.recomputeFindMatches()
}

func (w *WindowController) closeFindOverlay() {
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab != nil && tab.IsPDF && tab.PDF != nil {
				tab.PDF.RunSearch("")
			}
		}
	}
	w.lastPDFSearchTab = nil
	w.lastPDFSearchRev = 0
	w.Finding = false
	w.ReplaceOpen = false
	w.FindError = ""
	w.findMatches = nil
	w.findCacheValid = false
}

func (w *WindowController) invalidateFindCache() {
	w.findCacheValid = false
}

func (w *WindowController) recomputeFindMatches() {
	if tab := w.activeTab(); tab != nil && tab.IsPDF {
		w.findMatches = nil
		w.FindError = ""
		w.findCacheValid = false
		return
	}
	if !w.Finding || w.Query == "" || w.Editor == nil || w.Editor.Buffer == nil {
		w.findMatches = nil
		w.FindError = ""
		w.MatchIdx = 0
		w.findCacheValid = false
		return
	}
	buf := w.Editor.Buffer
	ver := buf.Version()
	// 命中缓存时直接复用上次扫描结果，避免查找栏打开期间每帧拷贝全文并重编译正则
	if w.findCacheValid &&
		w.findCacheBuf == buf &&
		w.findCacheVer == ver &&
		w.findCacheQuery == w.Query &&
		w.findCacheCase == w.FindCaseSensitive &&
		w.findCacheWord == w.FindWholeWord &&
		w.findCacheRegex == w.FindRegex {
		return
	}
	src := buf.String()
	matches, err := search.FindAllWithOptions(src, w.Query, search.Options{
		CaseSensitive: w.FindCaseSensitive,
		WholeWord:     w.FindWholeWord,
		Regex:         w.FindRegex,
	})
	w.findCacheValid = true
	w.findCacheBuf = buf
	w.findCacheVer = ver
	w.findCacheQuery = w.Query
	w.findCacheCase = w.FindCaseSensitive
	w.findCacheWord = w.FindWholeWord
	w.findCacheRegex = w.FindRegex
	if err != nil {
		w.findMatches = nil
		w.FindError = i18n.T("正则表达式无效", "Invalid regular expression")
		w.MatchIdx = 0
		return
	}
	w.FindError = ""
	w.findMatches = matches
	if len(matches) == 0 {
		w.MatchIdx = 0
	} else if w.MatchIdx >= len(matches) {
		w.MatchIdx = 0
	} else if w.MatchIdx < 0 {
		w.MatchIdx = len(matches) - 1
	}
}

func (w *WindowController) jumpToCurrentFindMatch() {
	if len(w.findMatches) == 0 || w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	if w.MatchIdx < 0 || w.MatchIdx >= len(w.findMatches) {
		w.MatchIdx = 0
	}
	m := w.findMatches[w.MatchIdx]
	w.Editor.Select(m.Start, m.End)
	w.scrollToMatchOffset(w.activeTab(), m.Start, m.End, true)
	// 预约最多 4 帧布局收敛：当目标下方/上方存在尚未实测高度的代码块、表格、图片或软折行时，
	// 待块与折行实测完毕后再精准校准居中位置，彻底避免后续匹配项偏位或滚出视口。
	w.findScrollTargetStart = m.Start
	w.findScrollTargetEnd = m.End
	w.findScrollAvoidBar = true
	w.findScrollConverge = 4
}

func (w *WindowController) scrollToMatchOffset(tab *EditorTab, startOff, endOff int, avoidFindBar bool) float64 {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return 0
	}
	tab.restoreScrollFrames = 0
	ed := tab.Editor
	b := ed.Buffer
	if startOff < 0 {
		startOff = 0
	}
	if startOff > b.Len() {
		startOff = b.Len()
	}
	targetY := w.computeMatchTargetY(tab, startOff)

	viewH := float64(540)
	if tab.lastViewportH > 40 {
		viewH = float64(tab.lastViewportH)
	}
	centerOffset := viewH * 0.45
	if avoidFindBar {
		findBarH := float64(96)
		if w.ReplaceOpen {
			findBarH = 136
		}
		centerOffset = viewH * 0.50
		if viewH > findBarH+48 {
			centerOffset = findBarH + (viewH-findBarH)*0.50
		}
	}
	scrollY := targetY - centerOffset
	if scrollY < 0 {
		scrollY = 0
	}
	ed.SetScrollY(scrollY)
	return scrollY
}

// convergeFindScroll 在跳转后的若干帧内，等大文档 Phase 2 挂载及块/折行高度实测完成后二次校准滚动位置。
func (w *WindowController) convergeFindScroll(tab *EditorTab) bool {
	if w.findScrollConverge <= 0 || tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		w.findScrollConverge = 0
		return false
	}
	// 若大文档仍处于首帧轻量占位态，先保持计数不递减，等第 2 帧完整块挂载后再校准
	if !tab.complexMounted {
		return true
	}
	prevY := tab.Editor.ScrollY()
	w.findScrollConverge--
	w.scrollToMatchOffset(tab, w.findScrollTargetStart, w.findScrollTargetEnd, w.findScrollAvoidBar)
	nextY := tab.Editor.ScrollY()
	if math.Abs(nextY-prevY) > 1.5 {
		return true
	}
	return w.findScrollConverge > 0
}

// computeMatchTargetY 精确计算任意字节偏移在文档中的视觉中心 Y 坐标（完整覆盖代码块、表格、公式块、引用块与软折行正文）。
func (w *WindowController) computeMatchTargetY(tab *EditorTab, off int) float64 {
	ed := tab.Editor
	b := ed.Buffer
	pos := b.Pos(off)

	// 1. 围栏代码块（含首尾围栏行）
	if openLine, ok := findEnclosingCodeFenceLine(b, pos.Line); ok {
		relLine := pos.Line - openLine - 1
		if relLine < 0 {
			relLine = 0
		}
		codeBaseY := ed.LineTop(openLine) + 20
		if tab.LiveUI != nil {
			if sess := tab.LiveUI.CodeSessions[openLine]; sess != nil && sess.State != nil && sess.State.Buffer != nil && relLine < sess.State.Buffer.LineCount() {
				return codeBaseY + sess.State.LineTop(relLine)
			}
		}
		codeLineH := float64(max(12, w.currentConfig().FontSize)) * 0.88 * 1.62
		return codeBaseY + float64(relLine)*codeLineH
	}

	// 2. 块级数学公式（$$ ... $$）
	if mFirst, mLast, ok := livepreview.DisplayMathSpanAt(b, pos.Line); ok {
		top := ed.LineTop(mFirst)
		nextTop := ed.LineTop(min(b.LineCount(), mLast+1))
		if nextTop > top {
			return (top + nextTop) * 0.5
		}
		return top + 36
	}

	// 3. GFM 可视化表格（按表头与数据行实测/配置高度计算行内偏移）
	if tFirst, tLast, ok := findEnclosingTableSpan(b, pos.Line); ok {
		top := ed.LineTop(tFirst)
		rel := pos.Line - tFirst
		if rel <= 1 {
			return top + 30
		}
		dataRow := rel - 2
		var lay *livepreview.TableLayout
		if tab.LiveUI != nil && tab.LiveUI.TableLayouts != nil {
			lay = tab.LiveUI.TableLayouts[tFirst]
		}
		hdrH := float64(40)
		if lay != nil && lay.MeasuredRowH != nil && lay.MeasuredRowH[-1] > 20 {
			hdrH = float64(lay.MeasuredRowH[-1])
		} else if lay != nil && lay.RowHeights[-1] > 32 {
			hdrH = float64(lay.RowHeights[-1])
		}
		yOff := float64(18) + hdrH
		for r := 0; r < dataRow; r++ {
			rh := float64(40)
			if lay != nil && lay.MeasuredRowH != nil && lay.MeasuredRowH[r] > 20 {
				rh = float64(lay.MeasuredRowH[r])
			} else if lay != nil && lay.RowHeights[r] > 32 {
				rh = float64(lay.RowHeights[r])
			}
			yOff += rh
		}
		nextTop := ed.LineTop(min(b.LineCount(), tLast+1))
		if nextTop > top && top+yOff > nextTop-20 {
			return (top + nextTop) * 0.5
		}
		return top + yOff
	}

	// 4. 连续引用块 / GitHub Alert 卡片
	if qFirst, qLast, ok := findEnclosingBlockquoteSpan(b, pos.Line); ok {
		top := ed.LineTop(qFirst)
		nextTop := ed.LineTop(min(b.LineCount(), qLast+1))
		span := max(1, qLast-qFirst+1)
		frac := (float64(pos.Line-qFirst) + 0.5) / float64(span)
		if nextTop > top {
			return top + (nextTop-top)*frac
		}
		lineH := float64(max(12, w.currentConfig().FontSize)) * 1.65
		return top + float64(pos.Line-qFirst)*lineH + 16
	}

	// 5. 普通正文（软折行下优先使用 Rect 精确到命中所在的视觉折行）
	if cr, ok := ed.Rect(off); ok && cr.H > 0 {
		return ed.ScrollY() + float64(cr.Y) + float64(cr.H)*0.5
	}
	return ed.LineTop(pos.Line)
}

// findEnclosingCodeFenceLine 判断 line 是否位于闭合的围栏代码块（含首尾围栏行）内部，并返回起始围栏行号。
func findEnclosingCodeFenceLine(b *editor.Buffer, line int) (int, bool) {
	if b == nil || line < 0 || line >= b.LineCount() {
		return 0, false
	}
	inFence := false
	var marker byte
	fenceLen := 0
	openLine := -1
	for i := 0; i < b.LineCount(); i++ {
		t := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if !inFence {
			if m, cnt, _, ok := livepreview.FencePrefix(t); ok {
				inFence = true
				marker = m
				fenceLen = cnt
				openLine = i
			}
			continue
		}
		if livepreview.IsClosingFence(t, marker, fenceLen) {
			if line >= openLine && line <= i {
				return openLine, true
			}
			inFence = false
			openLine = -1
		}
	}
	return 0, false
}

// findEnclosingTableSpan 判断 line 是否位于 GFM 表格行区间内。
func findEnclosingTableSpan(b *editor.Buffer, line int) (int, int, bool) {
	if b == nil || line < 0 || line >= b.LineCount() {
		return 0, 0, false
	}
	trimmed := strings.TrimSpace(strings.TrimRight(b.Line(line), "\r"))
	if !strings.HasPrefix(trimmed, "|") {
		return 0, 0, false
	}
	first := line
	for first > 0 && strings.HasPrefix(strings.TrimSpace(strings.TrimRight(b.Line(first-1), "\r")), "|") {
		first--
	}
	last := line
	for last+1 < b.LineCount() && strings.HasPrefix(strings.TrimSpace(strings.TrimRight(b.Line(last+1), "\r")), "|") {
		last++
	}
	if last-first < 1 || !strings.Contains(b.Line(first+1), "---") {
		return 0, 0, false
	}
	return first, last, true
}

// findEnclosingBlockquoteSpan 判断 line 是否位于连续 Markdown 引用块或 GitHub Alert 内。
func findEnclosingBlockquoteSpan(b *editor.Buffer, line int) (int, int, bool) {
	if b == nil || line < 0 || line >= b.LineCount() {
		return 0, 0, false
	}
	isQuote := func(ln int) bool {
		t := strings.TrimLeft(strings.TrimRight(b.Line(ln), "\r"), " \t")
		return strings.HasPrefix(t, ">")
	}
	if !isQuote(line) {
		return 0, 0, false
	}
	first := line
	for first > 0 && isQuote(first-1) {
		first--
	}
	last := line
	for last+1 < b.LineCount() && isQuote(last+1) {
		last++
	}
	return first, last, true
}

// ReplaceCurrentMatch 替换当前高亮的单个匹配项（正则模式自动展开 $1/$2 捕获组），
// 并推进到替换区间之后的下一处匹配（避免将 foo 替换为 foobar 时原地踏步）。
func (w *WindowController) ReplaceCurrentMatch() {
	w.recomputeFindMatches()
	if len(w.findMatches) == 0 || w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	if w.MatchIdx < 0 || w.MatchIdx >= len(w.findMatches) {
		w.MatchIdx = 0
	}
	m := w.findMatches[w.MatchIdx]
	src := w.Editor.Buffer.String()
	opts := search.Options{
		CaseSensitive: w.FindCaseSensitive,
		WholeWord:     w.FindWholeWord,
		Regex:         w.FindRegex,
	}
	expanded := search.ExpandReplacement(src, m, w.Query, w.ReplaceText, opts)
	w.Editor.Buffer.Edit(editor.Edit{Start: m.Start, End: m.End, Text: expanded})
	afterEnd := m.Start + len(expanded)
	w.Editor.Select(afterEnd, afterEnd)
	w.syncBufferToHost()
	w.invalidateFindCache()
	w.recomputeFindMatches()
	if len(w.findMatches) > 0 {
		nextIdx := 0
		for i, nm := range w.findMatches {
			if nm.Start >= afterEnd {
				nextIdx = i
				break
			}
		}
		w.MatchIdx = nextIdx
		w.jumpToCurrentFindMatch()
	}
}

// ReplaceAllMatches 替换文档中的全部匹配项（正则模式支持 $1/$2 捕获组展开），保持偏移精准无错位。
func (w *WindowController) ReplaceAllMatches() int {
	w.recomputeFindMatches()
	if len(w.findMatches) == 0 || w.Editor == nil || w.Editor.Buffer == nil {
		return 0
	}
	opts := search.Options{
		CaseSensitive: w.FindCaseSensitive,
		WholeWord:     w.FindWholeWord,
		Regex:         w.FindRegex,
	}
	src := w.Editor.Buffer.String()
	nextSrc, count, err := search.ReplaceAllWithOptions(src, w.Query, w.ReplaceText, opts)
	if err != nil || count == 0 {
		return 0
	}
	w.Editor.Buffer.Edit(editor.Edit{Start: 0, End: w.Editor.Buffer.Len(), Text: nextSrc})
	w.syncBufferToHost()
	w.invalidateFindCache()
	w.recomputeFindMatches()
	w.notify(i18n.T("已完成全部替换", "Replaced all matches"), i18n.Tf("共替换 %d 处匹配", "Replaced %d occurrences", count), "success")
	return count
}

func (w *WindowController) renderFloatingFindReplace(c *ui.Context, cfg config.Config, topOffset float32) {
	if !w.Finding {
		return
	}
	t := c.Theme()
	typeScale := fonts.UITypeScale(float32(cfg.UIFontSize))
	fs := float32(cfg.UIFontSize) - 0.5
	if fs < 11 {
		fs = 11
	}
	w.recomputeFindMatches()

	shadowCol := ui.RGBA(15, 23, 42, 0.16)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.52)
	}

	if c.Shortcut(0, ui.KeyEscape) {
		w.closeFindOverlay()
		return
	}

	activeTab := w.activeTab()
	if activeTab != nil && activeTab.IsPDF && activeTab.PDF != nil {
		ts := activeTab.PDF
		hits, searchRev, searchQuery := ts.CurrentSearchState()
		if strings.TrimSpace(w.Query) != "" && searchQuery != w.Query {
			ts.RunSearch(w.Query)
			hits, searchRev, _ = ts.CurrentSearchState()
		}
		tabSwitched := activeTab != w.lastPDFSearchTab
		revChanged := searchRev != w.lastPDFSearchRev
		w.lastPDFSearchTab = activeTab
		w.lastPDFSearchRev = searchRev
		if len(hits) == 0 {
			w.MatchIdx = 0
		} else {
			if w.MatchIdx >= len(hits) {
				w.MatchIdx = 0
			} else if w.MatchIdx < 0 {
				w.MatchIdx = len(hits) - 1
			}
			if revChanged || tabSwitched {
				if revChanged {
					w.MatchIdx = 0
				}
				ts.JumpToPage(ts.LogicalIndexOfSourcePage(hits[w.MatchIdx].PageIndex))
			}
		}
		jumpPDFHit := func(idx int) {
			if idx < 0 || idx >= len(hits) {
				return
			}
			w.MatchIdx = idx
			ts.JumpToPage(ts.LogicalIndexOfSourcePage(hits[idx].PageIndex))
		}
		findCol := ui.Column(c.Key("floating-find-replace")).Absolute().Top(topOffset).Right(12).Width(372).MaxWidthPercent(92).
			Padding(6, 8).Gap(6).Transition(uianim.FloatingDrop())
		if cfg.GlassEffect {
			liquidglass.ApplyInteractive(c, "floating-find-replace", findCol, t, liquidglass.KindStrong, 16)
		} else {
			findCol.Radius(10).Background(t.Surface).Border(1, t.Border).Shadow(0, 8, 24, 0, shadowCol)
		}
		findCol.Children(func() {
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key("fr-query"), &w.Query).Placeholder(i18n.T("搜索 PDF 内容…", "Search in PDF…")).
					FontSize(fs).Radius(7).Grow(1)
				if cfg.GlassEffect {
					liquidglass.ApplyGlassInput(in, t.Dark, 7)
				}
				if w.findFocusNeeded {
					in.AutoFocus()
					in.Focus()
					w.findFocusNeeded = false
				}
				if in.Changed() {
					w.MatchIdx = 0
					ts.RunSearch(w.Query)
					hits, searchRev, _ = ts.CurrentSearchState()
					w.lastPDFSearchRev = searchRev
					if len(hits) > 0 {
						jumpPDFHit(0)
					}
					c.AnimationFrame()
				}
				if in.Submitted() && len(hits) > 0 {
					if c.Modifiers()&ui.Shift != 0 {
						jumpPDFHit((w.MatchIdx - 1 + len(hits)) % len(hits))
					} else {
						jumpPDFHit((w.MatchIdx + 1) % len(hits))
					}
					c.AnimationFrame()
				} else if in.Focused() && c.Shortcut(ui.Shift, ui.KeyEnter) && len(hits) > 0 {
					jumpPDFHit((w.MatchIdx - 1 + len(hits)) % len(hits))
					c.AnimationFrame()
				}

				if strings.TrimSpace(w.Query) != "" {
					if len(hits) == 0 {
						ui.Text(c, i18n.T("0 处", "0")).FontSize(typeScale.Micro).FontFeatures("tnum").TextColor(t.Warning).Padding(0, 3).Shrink(0)
					} else {
						ui.Text(c, fmt.Sprintf("%d/%d", w.MatchIdx+1, len(hits))).
							FontSize(typeScale.Micro).FontFeatures("tnum").TextColor(t.TextMuted).Padding(0, 3).Shrink(0)
					}
				}

				prevBtn := ui.Button(c.Key("fr-prev"), "").KeepFocus().Label(i18n.T("上一处", "Previous match")).
					Size(26, 26).Padding(0).Radius(6).Center().
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
					ui.Icon(c, icons.ChevronUp).FontSize(fs)
				})
				if prevBtn.Hovered() {
					prevBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
				}
				if prevBtn.Clicked() && len(hits) > 0 {
					jumpPDFHit((w.MatchIdx - 1 + len(hits)) % len(hits))
					c.AnimationFrame()
				}

				nextBtn := ui.Button(c.Key("fr-next"), "").KeepFocus().Label(i18n.T("下一处", "Next match")).
					Size(26, 26).Padding(0).Radius(6).Center().
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
					ui.Icon(c, icons.ChevronDown).FontSize(fs)
				})
				if nextBtn.Hovered() {
					nextBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
				}
				if nextBtn.Clicked() && len(hits) > 0 {
					jumpPDFHit((w.MatchIdx + 1) % len(hits))
					c.AnimationFrame()
				}

				closeBtn := ui.Button(c.Key("fr-close"), "").Label(i18n.T("关闭查找 (Esc)", "Close Find (Esc)")).
					Size(26, 26).Padding(0).Radius(6).Center().
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
					ui.Icon(c, icons.Close).FontSize(fs - 0.5)
				})
				if closeBtn.Hovered() {
					closeBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
				}
				if closeBtn.Clicked() {
					w.closeFindOverlay()
				}
			})
		})
		return
	}

	findCol := ui.Column(c.Key("floating-find-replace")).Absolute().Top(topOffset).Right(12).Width(436).MaxWidthPercent(92).
		Padding(6, 8).Gap(6).Transition(uianim.FloatingDrop())
	if cfg.GlassEffect {
		liquidglass.ApplyInteractive(c, "floating-find-replace", findCol, t, liquidglass.KindStrong, 16)
	} else {
		findCol.Radius(10).Background(t.Surface).Border(1, t.Border).Shadow(0, 8, 24, 0, shadowCol)
	}
	findCol.Children(func() {
		// 第 1 行（默认单行紧凑胶囊）：展开替换 + 查找框 + 内联匹配计数 + Aa / ab / .* + SVG 上/下 + 关闭
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			expBtn := ui.Button(c.Key("fr-toggle-rep"), "").Label(i18n.T("展开/收起替换行", "Toggle Replace")).
				Size(26, 26).Padding(0).Radius(6).Center().
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).
				Children(func() {
					if w.ReplaceOpen {
						ui.Icon(c, icons.ChevronDown).FontSize(fs)
					} else {
						ui.Icon(c, icons.ChevronRight).FontSize(fs)
					}
				})
			if expBtn.Hovered() {
				expBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
			}
			if expBtn.Clicked() {
				w.ReplaceOpen = !w.ReplaceOpen
			}

			in := ui.TextInput(c.Key("fr-query"), &w.Query).Placeholder(i18n.T("查找内容… (Ctrl+H 替换)", "Find… (Ctrl+H Replace)")).
				FontSize(fs).Radius(7).Grow(1)
			if cfg.GlassEffect {
				liquidglass.ApplyGlassInput(in, t.Dark, 7)
			}
			if w.findFocusNeeded {
				in.AutoFocus()
				in.Focus()
				w.findFocusNeeded = false
			}
			if in.Changed() {
				w.MatchIdx = 0
				w.recomputeFindMatches()
				if len(w.findMatches) > 0 {
					w.jumpToCurrentFindMatch()
				}
				c.AnimationFrame()
			}
			if in.Submitted() && len(w.findMatches) > 0 {
				if c.Modifiers()&ui.Shift != 0 {
					w.MatchIdx = (w.MatchIdx - 1 + len(w.findMatches)) % len(w.findMatches)
				} else {
					w.MatchIdx = (w.MatchIdx + 1) % len(w.findMatches)
				}
				w.jumpToCurrentFindMatch()
				c.AnimationFrame()
			} else if in.Focused() && c.Shortcut(ui.Shift, ui.KeyEnter) && len(w.findMatches) > 0 {
				w.MatchIdx = (w.MatchIdx - 1 + len(w.findMatches)) % len(w.findMatches)
				w.jumpToCurrentFindMatch()
				c.AnimationFrame()
			}

			if w.Query != "" && w.FindError == "" {
				if len(w.findMatches) == 0 {
					ui.Text(c, i18n.T("0 处", "0")).FontSize(typeScale.Micro).FontFeatures("tnum").TextColor(t.Warning).Padding(0, 3).Shrink(0)
				} else {
					ui.Text(c, fmt.Sprintf("%d/%d", w.MatchIdx+1, len(w.findMatches))).
						FontSize(typeScale.Micro).FontFeatures("tnum").TextColor(t.TextMuted).Padding(0, 3).Shrink(0)
				}
			}

			toggleFlag := func(key, label, tip string, active *bool) {
				b := ui.Button(c.Key(key), label).KeepFocus().Label(tip).FontSize(fs-1).Padding(3, 5).Radius(5).
					Border(1, t.Border.Alpha(0.6))
				if *active {
					b.Background(t.Accent.Alpha(0.16)).Border(1, t.Accent.Alpha(0.75)).TextColor(t.Accent).Bold()
				} else if cfg.GlassEffect {
					b.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark)).TextColor(t.TextMuted)
				} else {
					b.Background(t.Background).TextColor(t.TextMuted)
				}
				if b.Clicked() {
					*active = !*active
					w.MatchIdx = 0
					w.recomputeFindMatches()
					if len(w.findMatches) > 0 {
						w.jumpToCurrentFindMatch()
					}
					c.AnimationFrame()
				}
			}
			toggleFlag("fr-case", "Aa", i18n.T("区分大小写", "Match Case"), &w.FindCaseSensitive)
			toggleFlag("fr-word", "ab", i18n.T("全词匹配", "Whole Word"), &w.FindWholeWord)
			toggleFlag("fr-regex", ".*", i18n.T("正则表达式", "Regular Expression"), &w.FindRegex)

			prevBtn := ui.Button(c.Key("fr-prev"), "").KeepFocus().Label(i18n.T("上一处", "Previous match")).
				Size(26, 26).Padding(0).Radius(6).Center().
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
				ui.Icon(c, icons.ChevronUp).FontSize(fs)
			})
			if prevBtn.Hovered() {
				prevBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
			}
			if prevBtn.Clicked() && len(w.findMatches) > 0 {
				w.MatchIdx = (w.MatchIdx - 1 + len(w.findMatches)) % len(w.findMatches)
				w.jumpToCurrentFindMatch()
				c.AnimationFrame()
			}

			nextBtn := ui.Button(c.Key("fr-next"), "").KeepFocus().Label(i18n.T("下一处", "Next match")).
				Size(26, 26).Padding(0).Radius(6).Center().
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
				ui.Icon(c, icons.ChevronDown).FontSize(fs)
			})
			if nextBtn.Hovered() {
				nextBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
			}
			if nextBtn.Clicked() && len(w.findMatches) > 0 {
				w.MatchIdx = (w.MatchIdx + 1) % len(w.findMatches)
				w.jumpToCurrentFindMatch()
				c.AnimationFrame()
			}

			closeBtn := ui.Button(c.Key("fr-close"), "").Label(i18n.T("关闭查找 (Esc)", "Close Find (Esc)")).
				Size(26, 26).Padding(0).Radius(6).Center().
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
				ui.Icon(c, icons.Close).FontSize(fs - 0.5)
			})
			if closeBtn.Hovered() {
				closeBtn.Background(t.Border.Alpha(0.38)).TextColor(t.Text)
			}
			if closeBtn.Clicked() {
				w.closeFindOverlay()
			}
		})

		if w.FindError != "" {
			ui.Row(c).FillWidth().Padding(0, 4, 0, 30).Children(func() {
				ui.Text(c, w.FindError).FontSize(fs - 1).TextColor(t.Danger).Grow(1)
			})
		}

		// 第 2 行（按需展开）：替换为 + 单个替换 + 全部替换
		if w.ReplaceOpen {
			ui.Row(c.Key("fr-replace-row")).FillWidth().Gap(5).AlignItems(ui.Center).Padding(0, 0, 0, 30).
				Clip().Transition(uianim.Collapse()).Children(func() {
				repIn := ui.TextInput(c.Key("fr-replace"), &w.ReplaceText).Placeholder(i18n.T("替换为…", "Replace with…")).
					FontSize(fs).Radius(7).Grow(1)
				if cfg.GlassEffect {
					liquidglass.ApplyGlassInput(repIn, t.Dark, 7)
				}
				if repIn.Submitted() {
					w.ReplaceCurrentMatch()
				}
				repOneBtn := ui.Button(c.Key("fr-rep-one"), i18n.T("替换", "Replace")).FontSize(fs-1).Padding(3, 8).Radius(6).
					Border(1, t.Border.Alpha(0.8)).Background(t.Background)
				if cfg.GlassEffect {
					repOneBtn.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
				}
				if repOneBtn.Clicked() {
					w.ReplaceCurrentMatch()
				}
				if ui.PrimaryButton(c.Key("fr-rep-all"), i18n.T("全部", "All")).FontSize(fs-1).Padding(3, 8).Radius(6).Clicked() {
					w.ReplaceAllMatches()
				}
			})
		}
	})
}

// buildFindMatchBackgrounds 为编辑器生成全部查找匹配项的高亮背景（当前项醒目橙色高亮，其他项高对比琥珀黄底纹）。
func (w *WindowController) buildFindMatchBackgrounds(t *ui.Theme, tab *EditorTab) []editor.TextBackground {
	if !w.Finding || len(w.findMatches) == 0 || tab == nil || tab != w.activeTab() {
		return nil
	}
	otherCol := ui.RGBA(250, 204, 21, 0.36)
	activeCol := ui.RGBA(249, 115, 22, 0.54)
	if t.Dark {
		otherCol = ui.RGBA(251, 191, 36, 0.34)
		activeCol = ui.RGBA(249, 115, 22, 0.58)
	}
	out := make([]editor.TextBackground, 0, len(w.findMatches))
	for i, m := range w.findMatches {
		col := otherCol
		if i == w.MatchIdx {
			col = activeCol
		}
		out = append(out, editor.TextBackground{Start: m.Start, End: m.End, Color: col})
	}
	return out
}

// ==================== 2. 底部字数统计详情浮层 ====================

func (w *WindowController) renderStatsPopover(c *ui.Context, cfg config.Config) {
	if !w.StatsPopoverOpen || !cfg.EnableStats || cfg.ZenMode {
		return
	}
	t := c.Theme()
	ts := fonts.UITypeScale(float32(cfg.UIFontSize))
	st := w.cachedStats
	shadowCol := ui.RGBA(15, 23, 42, 0.16)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.52)
	}

	if c.Shortcut(0, ui.KeyEscape) {
		w.StatsPopoverOpen = false
		return
	}

	statsBottom := float32(14)
	if cfg.GlassEffect {
		statsBottom = 54
	}
	statsPop := ui.Column(c.Key("stats-popover")).Absolute().Bottom(statsBottom).Right(16).Width(232).
		Padding(12, 14).Gap(7).Transition(uianim.PopoverRise())
	if cfg.GlassEffect {
		liquidglass.ApplyInteractive(c, "stats-popover", statsPop, t, liquidglass.KindStrong, 16)
	} else {
		statsPop.Radius(12).Background(t.Surface).Border(1, t.Border).Shadow(0, 10, 28, 0, shadowCol)
	}
	statsPop.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("文档详细统计", "Document Statistics")).FontSize(ts.Title).Bold().TextColor(t.Text).Grow(1)
			closeBtn := ui.Box(c.Key("sp-close")).Role(ui.RoleButton).KeepFocus().Shrink(0).
				Label(i18n.T("关闭统计", "Close Statistics")).Size(18, 18).Radius(5).Center().Cursor(ui.CursorPointer).
				Background(ui.Transparent)
			icCol := t.TextMuted
			if closeBtn.Hovered() {
				closeBtn.Background(t.Border.Alpha(0.35))
				icCol = t.Text
			}
			closeBtn.Children(func() {
				ui.Icon(c, icons.Close).FontSize(ts.Micro).TextColor(icCol)
			})
			if closeBtn.Clicked() {
				w.StatsPopoverOpen = false
			}
		})
		ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.75))

		statRow := func(label, val string) {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(ts.Caption).TextColor(t.TextMuted).Grow(1)
				ui.Text(c, val).FontSize(ts.Body).FontFeatures("tnum").Bold().TextColor(t.Text)
			})
		}
		statRow(i18n.T("中英文词数", "Words"), i18n.Tf("%d 词", "%d words", st.Words))
		statRow(i18n.T("非空白字符", "Characters"), i18n.Tf("%d 字符", "%d chars", st.Chars))
		statRow(i18n.T("段落数量", "Paragraphs"), i18n.Tf("%d 段", "%d", st.Paragraphs))
		statRow(i18n.T("代码块行数", "Code Lines"), i18n.Tf("%d 行", "%d", st.CodeLines))
		statRow(i18n.T("文档总行数", "Total Lines"), i18n.Tf("%d 行", "%d", st.Lines))
		readStr := i18n.T("< 1 分钟", "< 1 min")
		if st.ReadMin > 0 {
			readStr = i18n.Tf("约 %d 分钟", "~%d min", st.ReadMin)
		}
		statRow(i18n.T("预计阅读时长", "Reading Time"), readStr)
		if tab := w.activeTab(); (tab == nil || !tab.IsPDF) && w.Editor != nil {
			pos := w.Editor.CursorPos()
			statRow(i18n.T("当前光标", "Cursor"), i18n.Tf("行 %d, 列 %d", "Ln %d, Col %d", pos.Line+1, pos.Col+1))
		}
	})
}

// ==================== 3. 图片灯箱居中大图预览 ====================

func (w *WindowController) openImageLightbox(src ui.ImageSource, title string, width, height int) {
	if src == nil {
		return
	}
	if tab := w.activeTab(); tab != nil {
		if tab.LiveUI == nil {
			tab.LiveUI = livepreview.NewInteractiveState()
		}
		w.LiveUI = tab.LiveUI
	} else if w.LiveUI == nil {
		w.LiveUI = livepreview.NewInteractiveState()
	}
	w.LiveUI.OpenLightbox(src, title, width, height)
}

func (w *WindowController) renderImageLightbox(c *ui.Context, cfg config.Config) {
	if w.LiveUI == nil || !w.LiveUI.LightboxOpen || w.LiveUI.LightboxSrc == nil {
		return
	}
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 12 {
		fs = 12
	}
	open := w.LiveUI.LightboxOpen
	_, _ = uianim.Dialog(c, "lightbox-dialog", &open, ui.RGBA(0, 0, 0, 0.72), uianim.Backdrop(), uianim.ModalZoom(), func(modal, panel ui.Element) {
		modal.Padding(20)
		panel.WidthPercent(94).HeightPercent(92).Radius(14).Background(t.Background).
			Border(1, t.Border).Shadow(0, 20, 48, 0, ui.RGBA(0, 0, 0, 0.55)).Padding(14).Gap(10)

		pb := panel.LayoutBounds()
		viewW := pb.W - 28
		if viewW < 240 {
			viewW = 960
		}
		viewH := pb.H - 72
		if viewH < 180 {
			viewH = 580
		}

		imgW := float32(w.LiveUI.LightboxW)
		imgH := float32(w.LiveUI.LightboxH)
		if imgW <= 0 || imgH <= 0 {
			imgW, imgH = 720, 480
		}
		fitScale := min(max(float32(160), viewW-24)/imgW, max(float32(160), viewH-24)/imgH)
		if fitScale < 0.1 {
			fitScale = 0.1
		} else if fitScale > 2.0 {
			fitScale = 2.0
		}
		minZoom := min(float32(0.25), fitScale)
		clampZoom := func(z float32) float32 {
			if z < minZoom {
				return minZoom
			}
			if z > 4.0 {
				return 4.0
			}
			return z
		}
		zoom := w.LiveUI.LightboxZoom
		if zoom <= 0 {
			zoom = fitScale
		}
		zoom = clampZoom(zoom)

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			title := w.LiveUI.LightboxTitle
			if title == "" {
				title = i18n.T("图片预览", "Image Preview")
			}
			ui.Text(c, title).FontSize(fs + 0.5).Bold().TextColor(t.Text).SingleLine().Grow(1)
			if w.LiveUI.LightboxW > 0 && w.LiveUI.LightboxH > 0 {
				ui.Text(c, fmt.Sprintf("%d × %d", w.LiveUI.LightboxW, w.LiveUI.LightboxH)).
					FontSize(fs-1).FontFeatures("tnum").TextColor(t.TextMuted).Padding(0, 6, 0, 0)
			}
			zoomPct := int(math.Round(float64(zoom * 100)))
			if ui.Button(c.Key("lb-zoom-out"), "-").KeepFocus().Label(i18n.T("缩小 (-25%)", "Zoom Out (-25%)")).
				Size(24, 24).Padding(0).Radius(6).Center().Border(1, t.Border).Background(t.Surface).TextColor(t.Text).Clicked() {
				w.LiveUI.LightboxZoom = clampZoom(zoom - 0.25)
			}
			if ui.Button(c.Key("lb-zoom-pct"), fmt.Sprintf("%d%%", zoomPct)).KeepFocus().Label(i18n.T("重置为适应窗口", "Reset to Fit")).
				Height(24).Padding(0, 8).Radius(6).Border(1, t.Border).Background(t.Surface).TextColor(t.Text).FontSize(max(11, fs-1)).FontFeatures("tnum").Clicked() {
				w.LiveUI.LightboxZoom = 0
				w.LiveUI.LightboxScroll = ui.ScrollState{}
			}
			if ui.Button(c.Key("lb-zoom-in"), "+").KeepFocus().Label(i18n.T("放大 (+25%)", "Zoom In (+25%)")).
				Size(24, 24).Padding(0).Radius(6).Center().Border(1, t.Border).Background(t.Surface).TextColor(t.Text).Clicked() {
				w.LiveUI.LightboxZoom = clampZoom(zoom + 0.25)
			}
			if ui.Button(c.Key("lb-zoom-1x"), "1:1").KeepFocus().Label(i18n.T("原始像素尺寸 (100%)", "Actual Size (100%)")).
				Height(24).Padding(0, 8).Radius(6).Border(1, t.Border).Background(t.Surface).TextColor(t.TextMuted).FontSize(fs - 1.5).Clicked() {
				w.LiveUI.LightboxZoom = 1.0
			}
			if ui.Button(c.Key("lb-zoom-fit"), i18n.T("适应", "Fit")).KeepFocus().Label(i18n.T("放大铺满视口", "Fit to Lightbox")).
				Height(24).Padding(0, 8).Radius(6).Border(1, t.Border).Background(t.Surface).TextColor(t.TextMuted).FontSize(fs - 1.5).Clicked() {
				w.LiveUI.LightboxZoom = 0
				w.LiveUI.LightboxScroll = ui.ScrollState{}
			}
			closeBtn := ui.Button(c.Key("lb-close"), "").Label(i18n.T("关闭预览 (Esc)", "Close Preview (Esc)")).Padding(4, 6).Radius(7).
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
				ui.Icon(c, icons.Close).FontSize(fs + 1)
			})
			if closeBtn.Clicked() {
				open = false
			}
		})

		effZoom := w.LiveUI.LightboxZoom
		if effZoom <= 0 {
			effZoom = fitScale
		}
		effZoom = clampZoom(effZoom)
		dispW := imgW * effZoom
		dispH := imgH * effZoom
		canvasW := max(viewW, dispW+24)
		canvasH := max(viewH, dispH+24)
		canPan := dispW+24 > viewW || dispH+24 > viewH

		scrollWrap := ui.ScrollBoth(c.Key("lb-scroll")).TrackScroll(&w.LiveUI.LightboxScroll).
			Grow(1).FillWidth().Radius(8).Background(t.Surface)
		if w.LiveUI.LightboxPanning {
			scrollWrap.Cursor(ui.CursorGrabbing)
		} else if canPan {
			scrollWrap.Cursor(ui.CursorGrab)
		}
		scrollWrap.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputScroll:
				if ev.DY != 0 {
					next := effZoom
					if ev.DY < 0 {
						next *= 1.15
					} else {
						next /= 1.15
					}
					w.LiveUI.LightboxZoom = clampZoom(next)
					c.AnimationFrame()
					return true
				}
			case ui.InputPointerDown:
				if ev.Button == 0 && ev.Clicks >= 2 {
					if w.LiveUI.LightboxZoom == 1.0 {
						w.LiveUI.LightboxZoom = 0
						w.LiveUI.LightboxScroll = ui.ScrollState{}
					} else {
						w.LiveUI.LightboxZoom = 1.0
					}
					c.AnimationFrame()
					return true
				}
				if ev.Button == 0 && canPan {
					w.LiveUI.LightboxPanning = true
					w.LiveUI.LightboxPanStartX = ev.X
					w.LiveUI.LightboxPanStartY = ev.Y
					w.LiveUI.LightboxPanScrollX = w.LiveUI.LightboxScroll.X
					w.LiveUI.LightboxPanScrollY = w.LiveUI.LightboxScroll.Y
					return true
				}
			case ui.InputPointerMove:
				if w.LiveUI.LightboxPanning {
					maxSX := max(float32(0), canvasW-viewW)
					maxSY := max(float32(0), canvasH-viewH)
					nx := max(float32(0), min(maxSX, w.LiveUI.LightboxPanScrollX-(ev.X-w.LiveUI.LightboxPanStartX)))
					ny := max(float32(0), min(maxSY, w.LiveUI.LightboxPanScrollY-(ev.Y-w.LiveUI.LightboxPanStartY)))
					w.LiveUI.LightboxScroll.X = nx
					w.LiveUI.LightboxScroll.Y = ny
					c.AnimationFrame()
					return true
				}
			case ui.InputPointerUp:
				if w.LiveUI.LightboxPanning {
					w.LiveUI.LightboxPanning = false
					return true
				}
			}
			return false
		})
		scrollWrap.Children(func() {
			ui.Box(c).Size(canvasW, canvasH).Center().Children(func() {
				ui.Image(c, w.LiveUI.LightboxSrc).Size(dispW, dispH).Fit(ui.Contain).Radius(6)
			})
		})
	})
	if !open {
		w.LiveUI.CloseLightbox()
	}
}

// ==================== 4. 行首 / 行间 "/" 与 "\" 快捷组件菜单 ====================

type slashGroup uint8

const (
	slashGroupInline slashGroup = iota
	slashGroupHeading
	slashGroupList
	slashGroupBlock
	slashGroupColor
)

type slashHighlightMatch struct {
	tabID uint64
}

type slashCommand struct {
	id          string
	group       slashGroup
	icon        *ui.SVG
	glyph       string
	swatchColor ui.Color
	kbd         string
	title       string
	desc        string
	keywords    string
	inline      bool // true 表示行内组件（如行内公式/行内代码/加粗/链接），在行间触发时优先排在顶部
	run         func(w *WindowController)
}

type slashTrigger struct {
	query     string
	lineIdx   int
	startOff  int
	endOff    int
	trigger   byte // '/' 或 '\'
	isMidLine bool // 触发符之前同一行是否存在非空白正文
}

func getBuiltinSlashCommands() []slashCommand {
	cmds := []slashCommand{
		// 行内组件（支持在段落中间随时插入）
		{id: "inline-math", group: slashGroupInline, icon: icons.MathFormula, kbd: "$", title: i18n.T("行内公式", "Inline Math"), desc: i18n.T("$LaTeX$ 行内数学", "$LaTeX$ inline math"), keywords: "inline math latex formula gs 行内 数学 公式 $", inline: true, run: func(w *WindowController) { w.InsertInlineMath() }},
		{id: "inline-code", group: slashGroupInline, icon: icons.CodeSource, kbd: "`", title: i18n.T("行内代码", "Inline Code"), desc: i18n.T("`code` 代码片段", "`code` snippet"), keywords: "inline code dm 行内 代码", inline: true, run: func(w *WindowController) { w.toggleInlineFormat(w.activeTab(), "`") }},
		{id: "bold", group: slashGroupInline, icon: icons.TextBold, kbd: "**", title: i18n.T("加粗文本", "Bold"), desc: i18n.T("**粗体**", "**bold**"), keywords: "bold strong jc 加粗 粗体", inline: true, run: func(w *WindowController) { w.toggleInlineFormat(w.activeTab(), "**") }},
		{id: "italic", group: slashGroupInline, icon: icons.TextItalic, kbd: "*", title: i18n.T("斜体文本", "Italic"), desc: i18n.T("*斜体*", "*italic*"), keywords: "italic em xt 斜体", inline: true, run: func(w *WindowController) { w.toggleInlineFormat(w.activeTab(), "*") }},
		{id: "text-color", group: slashGroupInline, icon: icons.TextColor, kbd: "A", title: i18n.T("文字颜色", "Text Color"), desc: i18n.T("打开取色器并延续输入颜色", "Pick text color for typing"), keywords: "color text colour font 颜色 字体 变色 彩色", inline: true, run: func(w *WindowController) { w.openCaretTextColorPicker(w.activeTab()) }},
		{id: "link", group: slashGroupInline, icon: icons.Link, kbd: "[]()", title: i18n.T("超链接", "Link"), desc: i18n.T("[文本](https://)", "[text](https://)"), keywords: "link url lj 链接 超链接", inline: true, run: func(w *WindowController) { w.wrapSelection("[", "](https://)", i18n.T("链接文本", "link text")) }},
		{id: "image", group: slashGroupInline, icon: icons.Image, kbd: "![]", title: i18n.T("图片", "Image"), desc: i18n.T("插入本地图片", "Insert local image"), keywords: "image img pic photo tp 图片 插图", inline: true, run: func(w *WindowController) { w.InsertLocalImageDialog() }},
		{id: "ai", group: slashGroupInline, icon: icons.Sparkles, kbd: "Ctrl+J", title: i18n.T("AI 助手", "AI Assistant"), desc: i18n.T("翻译 / 转表格 / 提炼要点 (Ctrl+J)", "Translate / Table / Key Points (Ctrl+J)"), keywords: "ai agent llm translate table summary 翻译 表格 要点 助手", inline: true, run: func(w *WindowController) { w.OpenAIInline("") }},
		// 块级组件与格式转换
		{id: "paragraph", group: slashGroupHeading, icon: icons.Paragraph, kbd: "P", title: i18n.T("普通段落", "Paragraph"), desc: i18n.T("清除格式恢复正文", "Plain body text"), keywords: "paragraph text p dl 段落 正文", run: func(w *WindowController) { w.ConvertCurrentLineToParagraph() }},
		{id: "h1", group: slashGroupHeading, glyph: "H1", kbd: "#", title: i18n.T("一级标题", "Heading 1"), desc: i18n.T("# 标题", "# Heading"), keywords: "h1 heading title bt 标题 一级", run: func(w *WindowController) { w.SetCurrentLineHeading(1) }},
		{id: "h2", group: slashGroupHeading, glyph: "H2", kbd: "##", title: i18n.T("二级标题", "Heading 2"), desc: i18n.T("## 标题", "## Heading"), keywords: "h2 heading title bt 标题 二级", run: func(w *WindowController) { w.SetCurrentLineHeading(2) }},
		{id: "h3", group: slashGroupHeading, glyph: "H3", kbd: "###", title: i18n.T("三级标题", "Heading 3"), desc: i18n.T("### 标题", "### Heading"), keywords: "h3 heading title bt 标题 三级", run: func(w *WindowController) { w.SetCurrentLineHeading(3) }},
		{id: "h4", group: slashGroupHeading, glyph: "H4", kbd: "####", title: i18n.T("四级标题", "Heading 4"), desc: i18n.T("#### 标题", "#### Heading"), keywords: "h4 heading title bt 标题 四级", run: func(w *WindowController) { w.SetCurrentLineHeading(4) }},
		{id: "h5", group: slashGroupHeading, glyph: "H5", kbd: "#####", title: i18n.T("五级标题", "Heading 5"), desc: i18n.T("##### 标题", "##### Heading"), keywords: "h5 heading title bt 标题 五级", run: func(w *WindowController) { w.SetCurrentLineHeading(5) }},
		{id: "h6", group: slashGroupHeading, glyph: "H6", kbd: "######", title: i18n.T("六级标题", "Heading 6"), desc: i18n.T("###### 标题", "###### Heading"), keywords: "h6 heading title bt 标题 六级", run: func(w *WindowController) { w.SetCurrentLineHeading(6) }},
		{id: "bullet", group: slashGroupList, icon: icons.ListBullet, kbd: "-", title: i18n.T("无序列表", "Bulleted List"), desc: i18n.T("- 列表项", "- List item"), keywords: "bullet ul list lb 无序 列表", run: func(w *WindowController) { w.ToggleCurrentLinePrefix("- ") }},
		{id: "ordered", group: slashGroupList, icon: icons.ListOrdered, kbd: "1.", title: i18n.T("有序列表", "Numbered List"), desc: i18n.T("1. 列表项", "1. List item"), keywords: "ordered ol list lb 有序 列表", run: func(w *WindowController) { w.ToggleCurrentLinePrefix("1. ") }},
		{id: "todo", group: slashGroupList, icon: icons.ListTodo, kbd: "[ ]", title: i18n.T("待办事项", "To-Do List"), desc: i18n.T("- [ ] 复选框", "- [ ] Checkbox"), keywords: "todo task checkbox db 待办 任务 清单", run: func(w *WindowController) { w.ToggleCurrentLinePrefix("- [ ] ") }},
		{id: "quote", group: slashGroupList, icon: icons.Quote, kbd: ">", title: i18n.T("引用块", "Blockquote"), desc: i18n.T("> 左侧强调竖线引用", "> Accent border quote"), keywords: "quote blockquote yy 引用", run: func(w *WindowController) { w.ToggleCurrentLinePrefix("> ") }},
		{id: "table", group: slashGroupBlock, icon: icons.Table, kbd: "| |", title: i18n.T("Notion 可视化表格", "Visual Table"), desc: i18n.T("3 列 × 3 行标准表", "3 × 3 table"), keywords: "table grid bg 表格", run: func(w *WindowController) { w.InsertTable(2, 3) }},
		{id: "code", group: slashGroupBlock, icon: icons.CodeSource, kbd: "```", title: i18n.T("围栏代码块", "Code Block"), desc: i18n.T("```go 语法高亮代码卡片", "```go highlighted code"), keywords: "code block fence dmk 代码 代码块", run: func(w *WindowController) { w.InsertCodeBlock() }},
		{id: "math", group: slashGroupBlock, icon: icons.MathFormula, kbd: "$$", title: i18n.T("块级数学公式", "Math Block"), desc: i18n.T("$$ LaTeX $$ 渲染卡片", "$$ LaTeX $$ display math"), keywords: "math block latex formula gs 数学 公式 公式块", run: func(w *WindowController) { w.InsertMathBlock() }},
		{id: "mermaid", group: slashGroupBlock, icon: icons.MermaidDiagram, kbd: "mmd", title: i18n.T("Mermaid 图表", "Mermaid Diagram"), desc: i18n.T("流程图 / 时序图 / 饼图", "Flowchart / Sequence / Pie"), keywords: "mermaid diagram chart lct 流程图 图表", run: func(w *WindowController) { w.InsertMermaidBlock() }},
		{id: "hr", group: slashGroupBlock, icon: icons.Divider, kbd: "---", title: i18n.T("水平分隔线", "Divider"), desc: i18n.T("--- 极简分割线", "--- Horizontal rule"), keywords: "hr divider line fgx 分隔线 分割线", run: func(w *WindowController) { w.InsertHorizontalRule() }},
		{id: "meeting", group: slashGroupBlock, icon: icons.MeetingNotes, kbd: "tpl", title: i18n.T("插入会议记录", "Meeting Notes"), desc: i18n.T("参会人 / 讨论要点 / 行动项", "Attendees / Notes / Action items"), keywords: "meeting notes hy 会议 记录 模板", run: func(w *WindowController) { w.InsertMeetingNotes() }},
		// Notion 风格快捷文字颜色（输入 /red /蓝 /默认色 直接切换后续输入颜色）
		{id: "color-default", group: slashGroupColor, icon: icons.TextColor, title: i18n.T("默认文字颜色", "Default Color"), desc: i18n.T("恢复默认黑色/正文色", "Reset to default text color"), keywords: "default reset plain color 默认 默认色 黑色 清除 恢复 颜色", inline: true, run: func(w *WindowController) { w.applyTypingTextColor(w.activeTab(), "") }},
	}
	for _, p := range textColorPresets() {
		hex := p.hex
		cmds = append(cmds, slashCommand{
			id:          p.id,
			group:       slashGroupColor,
			glyph:       "A",
			swatchColor: ui.Hex(hex),
			title:       i18n.T(p.zhLabel+"文字", p.enLabel),
			desc:        hex,
			keywords:    p.keywords,
			inline:      true,
			run:         func(w *WindowController) { w.applyTypingTextColor(w.activeTab(), hex) },
		})
	}
	return cmds
}

func slashSectionTitle(cmd slashCommand, idx int, isMidLine bool, query string) string {
	if !isMidLine && query == "" && idx == 0 && cmd.id == "inline-math" {
		return i18n.T("常用", "Quick")
	}
	switch cmd.group {
	case slashGroupInline:
		return i18n.T("行内格式", "Inline")
	case slashGroupHeading:
		return i18n.T("文本与标题", "Text & Headings")
	case slashGroupList:
		return i18n.T("列表与引用", "Lists & Quote")
	case slashGroupColor:
		return i18n.T("文字颜色", "Text Color")
	default:
		return i18n.T("插入组件", "Blocks")
	}
}

// isInsideInlineContext 判断同一行光标之前的文本是否处于未闭合的行内代码 `...`、行内公式 $...$ 或链接目标 ](... 中，
// 避免在 LaTeX 源码（如 $\frac）或 URL（如 [a](https://a.com/b）内部误触 "/" / "\" 组件菜单。
func isInsideInlineContext(before string) bool {
	inCode := false
	inMath := false
	for i := 0; i < len(before); i++ {
		ch := before[i]
		if ch == '`' {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		if ch == '\\' && i+1 < len(before) {
			i++ // 跳过转义字符（如 \$）
			continue
		}
		if ch == '$' {
			// 跳过 $$（块级公式分隔符）
			if i+1 < len(before) && before[i+1] == '$' {
				i++
				continue
			}
			inMath = !inMath
		}
	}
	if inCode || inMath {
		return true
	}
	if linkOpen := strings.LastIndex(before, "]("); linkOpen >= 0 {
		if !strings.Contains(before[linkOpen+2:], ")") {
			return true
		}
	}
	return false
}

func isValidSlashQueryRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_'
}

// detectActiveSlashQuery 检测光标是否处于行首或行间 "/关键字" / "\关键字" 组件触发态：
//   - 同时支持 "/" 与 "\"；
//   - 支持在行首、列表项后、空白后、中文字符或中文标点后以及行中间（光标后有文字）触发；
//   - 自动过滤 URL（https://a/b）、Windows 路径（C:\Users）、ASCII 分数（1/2）、HTML 闭合标签（</div>）及行内公式/代码内部。
func detectActiveSlashQuery(tab *EditorTab) (slashTrigger, bool) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return slashTrigger{}, false
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].Start() != sels[0].End() {
		return slashTrigger{}, false
	}
	b := tab.Editor.Buffer
	head := sels[0].Head
	pos := b.Pos(head)
	// 代码块围栏（``` / ```` / ~~~）与块级公式（$$）内部绝不弹出 "/" / "\" 组件菜单
	if isInsideUnclosedFenceBefore(b, pos.Line, tab.Editor.TabSize) || isInsideUnclosedMathBefore(b, pos.Line) {
		return slashTrigger{}, false
	}
	raw := strings.TrimRight(b.Line(pos.Line), "\r")
	if strings.HasPrefix(strings.TrimSpace(raw), "$$") {
		return slashTrigger{}, false
	}
	col := pos.Col
	if col < 0 || col > len(raw) || col == 0 {
		return slashTrigger{}, false
	}
	before := raw[:col]
	if isInsideInlineContext(before) {
		return slashTrigger{}, false
	}

	// 从光标向左扫描最多 24 字节寻找最近的 '/' 或 '\'
	minIdx := col - 24
	if minIdx < 0 {
		minIdx = 0
	}
	trigIdx := -1
	for i := col; i > minIdx; {
		r, sz := utf8.DecodeLastRuneInString(before[:i])
		if sz <= 0 {
			break
		}
		idx := i - sz
		if r == '/' || r == '\\' {
			trigIdx = idx
			break
		}
		if !isValidSlashQueryRune(r) {
			return slashTrigger{}, false
		}
		i = idx
	}
	if trigIdx < 0 {
		return slashTrigger{}, false
	}

	// 检查触发符之前的字符，避免误触网址、路径、闭合标签等普通文本
	if trigIdx > 0 {
		prev, _ := utf8.DecodeLastRuneInString(before[:trigIdx])
		allowedPrev := prev == ' ' || prev == '\t' || prev > 0x7F || prev == '(' || prev == '[' || prev == '{' || livepreview.EndsWithInlineCloser(raw, trigIdx)
		if !allowedPrev {
			return slashTrigger{}, false
		}
	}

	lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
	return slashTrigger{
		query:     strings.ToLower(before[trigIdx+1:]),
		lineIdx:   pos.Line,
		startOff:  lineStart + trigIdx,
		endOff:    lineStart + col,
		trigger:   before[trigIdx],
		isMidLine: strings.TrimSpace(before[:trigIdx]) != "",
	}, true
}

type draggedSlashCmd struct {
	ID string
}

// orderedSlashCommands 按用户拖拽自定义的顺序（或默认顺序）返回完整组件列表，新增内置项自动追加到末尾。
func orderedSlashCommands(customOrder []string) []slashCommand {
	builtin := getBuiltinSlashCommands()
	if len(customOrder) == 0 {
		return builtin
	}
	byID := make(map[string]slashCommand, len(builtin))
	for _, cmd := range builtin {
		byID[cmd.id] = cmd
	}
	seen := make(map[string]bool, len(builtin))
	out := make([]slashCommand, 0, len(builtin))
	for _, id := range customOrder {
		if cmd, ok := byID[id]; ok && !seen[id] {
			out = append(out, cmd)
			seen[id] = true
		}
	}
	for _, cmd := range builtin {
		if !seen[cmd.id] {
			out = append(out, cmd)
		}
	}
	return out
}

func filterSlashCommands(query string, isMidLine bool, customOrder []string) []slashCommand {
	// 一旦用户通过拖拽调整过顺序，始终尊重用户自定义排序（仅按关键字过滤）
	if len(customOrder) > 0 {
		ordered := orderedSlashCommands(customOrder)
		if query == "" {
			return ordered
		}
		var out []slashCommand
		for _, cmd := range ordered {
			hay := strings.ToLower(cmd.id + " " + cmd.title + " " + cmd.desc + " " + cmd.keywords)
			if strings.Contains(hay, query) {
				out = append(out, cmd)
			}
		}
		return out
	}

	var inlineHits, blockHits, colorHits []slashCommand
	for _, cmd := range getBuiltinSlashCommands() {
		if query != "" {
			hay := strings.ToLower(cmd.id + " " + cmd.title + " " + cmd.desc + " " + cmd.keywords)
			if !strings.Contains(hay, query) {
				continue
			}
		}
		if query == "" && cmd.group == slashGroupColor {
			colorHits = append(colorHits, cmd)
			continue
		}
		if cmd.inline {
			inlineHits = append(inlineHits, cmd)
		} else {
			blockHits = append(blockHits, cmd)
		}
	}
	if isMidLine {
		// 行间触发时将行内公式/行内代码/加粗/链接排在最前面
		out := append(inlineHits, blockHits...)
		return append(out, colorHits...)
	}
	// 行首触发时常用块级组件在前，行内公式与图片紧随其后（无搜索词时确保两者都能一眼看到）
	if query == "" {
		out := make([]slashCommand, 0, len(blockHits)+len(inlineHits)+len(colorHits))
		// 先放最常用的行内公式，再放块级组件与其余行内组件，方便行首也能快速找到行内公式
		for _, c := range inlineHits {
			if c.id == "inline-math" {
				out = append(out, c)
			}
		}
		out = append(out, blockHits...)
		for _, c := range inlineHits {
			if c.id != "inline-math" {
				out = append(out, c)
			}
		}
		return append(out, colorHits...)
	}
	combined := append(blockHits, inlineHits...)
	exactHits := make([]slashCommand, 0, 2)
	otherHits := make([]slashCommand, 0, len(combined))
	for _, cmd := range combined {
		isExact := cmd.id == query
		if !isExact {
			for _, kw := range strings.Fields(strings.ToLower(cmd.keywords)) {
				if kw == query {
					isExact = true
					break
				}
			}
		}
		if isExact {
			exactHits = append(exactHits, cmd)
		} else {
			otherHits = append(otherHits, cmd)
		}
	}
	return append(exactHits, otherHits...)
}

// ReorderSlashCommand 将源组件 draggedID 拖拽移动到目标组件 targetID 所在位置，并持久化到配置。
func (w *WindowController) ReorderSlashCommand(draggedID, targetID string, isMidLine bool) {
	if draggedID == "" || targetID == "" || draggedID == targetID {
		return
	}
	base := filterSlashCommands("", isMidLine, w.currentConfig().SlashCommandOrder)
	ids := make([]string, 0, len(base))
	fromIdx, toIdx := -1, -1
	for i, cmd := range base {
		ids = append(ids, cmd.id)
		if cmd.id == draggedID {
			fromIdx = i
		}
		if cmd.id == targetID {
			toIdx = i
		}
	}
	if fromIdx < 0 || toIdx < 0 || fromIdx == toIdx {
		return
	}
	// 移除 draggedID 后插入到 targetID 位置
	ids = append(ids[:fromIdx], ids[fromIdx+1:]...)
	if toIdx > len(ids) {
		toIdx = len(ids)
	}
	next := make([]string, 0, len(ids)+1)
	next = append(next, ids[:toIdx]...)
	next = append(next, draggedID)
	next = append(next, ids[toIdx:]...)

	w.updateConfig(func(c *config.Config) {
		c.SlashCommandOrder = next
	})
	w.slashSelected = toIdx
	w.slashScrollPending = true
}

func (w *WindowController) executeSlashCommand(tab *EditorTab, trig slashTrigger, cmd slashCommand) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	b := tab.Editor.Buffer
	startOff, endOff := trig.startOff, trig.endOff
	if startOff < 0 {
		startOff = 0
	}
	if endOff > b.Len() {
		endOff = b.Len()
	}
	if endOff < startOff {
		endOff = startOff
	}
	// 仅删除 "/关键字" 或 "\关键字" 自身，完整保留该行前后已输入的其他正文内容！
	b.Edit(editor.Edit{Start: startOff, End: endOff, Text: ""})
	tab.Editor.Select(startOff, startOff)
	w.syncTabBufferToHost(tab)
	w.slashSelected = 0
	cmd.run(w)
}

func (w *WindowController) renderSlashMenuForTab(c *ui.Context, cfg config.Config, tab *EditorTab, viewW, viewH float32) {
	if w.Palette.Open || w.Settings.Open || w.Finding || w.WorkspaceSearchOpen || w.QuickFinderOpen {
		return
	}
	trig, ok := detectActiveSlashQuery(tab)
	if !ok {
		w.slashSelected = 0
		w.slashScroll.Y = 0
		w.slashScrollPending = false
		w.slashLastQuery = ""
		return
	}
	if w.slashDismissedVer == tab.Editor.Buffer.Version() && w.slashDismissedLine == trig.lineIdx {
		return
	}
	if trig.query != w.slashLastQuery {
		w.slashSelected = 0
		w.slashScroll.Y = 0
		w.slashScrollPending = true
		w.slashLastQuery = trig.query
	}
	cmds := filterSlashCommands(trig.query, trig.isMidLine, cfg.SlashCommandOrder)
	if len(cmds) == 0 {
		return
	}
	if w.slashSelected >= len(cmds) {
		w.slashSelected = 0
		w.slashScrollPending = true
	} else if w.slashSelected < 0 {
		w.slashSelected = len(cmds) - 1
		w.slashScrollPending = true
	}

	if c.Shortcut(0, ui.KeyEscape) {
		w.slashDismissedVer = tab.Editor.Buffer.Version()
		w.slashDismissedLine = trig.lineIdx
		return
	}

	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}

	const menuW = float32(328)
	const listMaxH = float32(288)
	grouped := len(cfg.SlashCommandOrder) == 0
	secCount := 0
	if grouped {
		prevSec := ""
		for i, cm := range cmds {
			sec := slashSectionTitle(cm, i, trig.isMidLine, trig.query)
			if sec != "" && sec != prevSec {
				secCount++
				prevSec = sec
			}
		}
	}
	estMenuH := min(listMaxH+70, float32(len(cmds)*30+secCount*24+70))
	cr, hasCaret := tab.Editor.Rect(tab.Editor.Cursor())
	px, py := palette.AnchorCaretMenu(cr, hasCaret, menuW, estMenuH, viewW, viewH)

	shouldScroll := w.slashScrollPending
	w.slashScrollPending = false
	var chosenCmd *slashCommand

	headerTip := i18n.T("插入组件 · 拖动调序", "Insert block · Drag to reorder")
	if len(cfg.SlashCommandOrder) > 0 {
		headerTip = i18n.T("自定义顺序 · 拖动调序", "Custom order · Drag to reorder")
	} else if trig.isMidLine {
		headerTip = i18n.T("行内插入 · 拖动调序", "Insert inline · Drag to reorder")
	}

	palette.RenderInlineMenu(c, palette.InlineMenuOptions{
		Key:           "slash-menu",
		Left:          px,
		Top:           py,
		Width:         menuW,
		ListMaxHeight: listMaxH,
		GlassEffect:   cfg.GlassEffect,
		Scroll:        &w.slashScroll,
		Header: func() {
			palette.RenderKbd(c, string(trig.trigger), fs, cfg.GlassEffect)
			ui.Text(c, headerTip).FontSize(max(9.5, fs-2)).TextColor(t.TextMuted).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if trig.query != "" {
				pBg, pBorder := palette.SubtlePillColors(t, cfg.GlassEffect)
				ui.Text(c, trig.query).FontSize(max(9.5, fs-2.2)).Bold().TextColor(t.Accent).
					Padding(1, 6).Radius(999).Background(pBg).Border(1, pBorder).SingleLine().Shrink(0)
			}
			if len(cfg.SlashCommandOrder) > 0 {
				resetBtn := ui.Button(c.Key("slash-reset-order"), i18n.T("重置", "Reset")).KeepFocus().
					FontSize(max(9.5, fs-2.5)).Padding(1.5, 6).Radius(6).Border(0, ui.Transparent).
					Background(ui.Transparent).TextColor(t.TextMuted).Shrink(0)
				if resetBtn.Hovered() {
					resetBtn.Background(palette.RowHoverColor(t, cfg.GlassEffect)).TextColor(t.Text)
				}
				if resetBtn.Clicked() {
					w.updateConfig(func(x *config.Config) { x.SlashCommandOrder = nil })
					w.slashSelected = 0
					w.slashScroll.Y = 0
					c.AnimationFrame()
				}
			}
		},
		RenderBody: func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				prevSec := ""
				for i, cm := range cmds {
					cmd := cm
					if grouped {
						sec := slashSectionTitle(cmd, i, trig.isMidLine, trig.query)
						if sec != "" && sec != prevSec {
							palette.RenderSectionHeader(c, sec, fs, prevSec == "")
							prevSec = sec
						}
					}

					active := i == w.slashSelected
					var rowHovered bool
					_, clicked := palette.RenderSelectableRow(c, palette.RowOptions{
						Key:           "slash-" + cmd.id,
						MatchKey:      slashHighlightMatch{tabID: tab.ID},
						Active:        active,
						GlassEffect:   cfg.GlassEffect,
						ScrollPending: shouldScroll,
						PaddingV:      5.5,
						PaddingH:      7,
						Gap:           6,
						Radius:        palette.InlineRowRadius,
						Configure: func(row ui.Element) bool {
							rowHovered = row.Hovered()
							row.Drag(draggedSlashCmd{ID: cmd.id})
							if dropped, ok := ui.Drop[draggedSlashCmd](row); ok && dropped.ID != cmd.id {
								w.ReorderSlashCommand(dropped.ID, cmd.id, trig.isMidLine)
								c.AnimationFrame()
							}
							if dragOverItem, isDragOver := ui.DragOver[draggedSlashCmd](row); isDragOver && dragOverItem.ID != cmd.id {
								row.Background(t.Accent.Alpha(0.12)).BorderWidth(2, 0, 0, 0).BorderColor(t.Accent)
								return true
							}
							return false
						},
					}, func() {
						gripAlpha := float32(0.30)
						if rowHovered || active {
							gripAlpha = 0.78
						}
						ui.Icon(c, icons.DragHandle).FontSize(11).TextColor(t.TextMuted.Alpha(gripAlpha)).Shrink(0)

						iconCol := t.TextMuted
						if active {
							iconCol = t.Text
						}
						ui.Box(c).Width(18).Center().Shrink(0).Children(func() {
							if cmd.swatchColor.A > 0 {
								ui.Box(c).Size(18, 18).Radius(5).Center().
									Background(cmd.swatchColor.Alpha(0.14)).
									Border(1, cmd.swatchColor.Alpha(0.45)).
									Children(func() {
										ui.Text(c, cmd.glyph).FontSize(max(10, fs-1.5)).Bold().TextColor(cmd.swatchColor).SingleLine()
									})
							} else if cmd.icon != nil {
								ui.Icon(c, cmd.icon).FontSize(fs + 0.5).TextColor(iconCol)
							} else if cmd.glyph != "" {
								ui.Text(c, cmd.glyph).FontSize(max(9.5, fs-2)).Bold().TextColor(iconCol).SingleLine()
							}
						})

						if spans := palette.BuildMatchHighlightSpans(cmd.title, trig.query, t.Text, t.Accent, t.Accent.Alpha(0.18)); len(spans) > 0 {
							ui.RichText(c, spans...).FontSize(fs - 0.3).Bold().SingleLine().Shrink(0)
						} else {
							ui.Text(c, cmd.title).FontSize(fs - 0.3).Bold().TextColor(t.Text).SingleLine().Shrink(0)
						}

						ui.Text(c, cmd.desc).FontSize(max(9.5, fs-1.8)).TextColor(t.TextMuted.Alpha(0.82)).
							Grow(1).MinWidth(0).SingleLine().Ellipsis("…")

						if cmd.kbd != "" {
							palette.RenderKbd(c, cmd.kbd, fs, cfg.GlassEffect)
						}
					})
					if clicked && chosenCmd == nil {
						cCmd := cmd
						chosenCmd = &cCmd
					}
				}
			})
		},
		Hints: []palette.KeyHint{
			{Keys: []palette.KeyCap{{Icon: icons.ArrowUp}, {Icon: icons.ArrowDown}}, Label: i18n.T("选择", "Move")},
			{Keys: []palette.KeyCap{{Icon: icons.CornerDownLeft}}, Label: i18n.T("插入", "Insert")},
			{Keys: []palette.KeyCap{{Text: "Esc"}}, Label: i18n.T("关闭", "Close")},
		},
		FooterRight: i18n.Tf("%d 项", "%d", len(cmds)),
	})
	if chosenCmd != nil {
		w.executeSlashCommand(tab, trig, *chosenCmd)
		c.AnimationFrame()
	}
}

// ==================== 4.5 左侧 "+" 区块选择框（新增或修改 Markdown 格式） ====================

func (w *WindowController) renderBlockPickerForTab(c *ui.Context, cfg config.Config, tb ui.TitleBar, tab *EditorTab, hasTabBar bool, horizPad, viewH float32) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil || w.Palette.Open || w.Settings.Open || w.Finding {
		return
	}
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}

	minTop := float32(10)
	if !hasTabBar {
		minTop = max(tb.Height, 34) + 8
	}

	btnSize := float32(28)
	btnX := -(btnSize + 8)
	if horizPad < 36 {
		btnSize = 24
		btnX = -(btnSize - 2)
	}
	btnY := minTop + 6
	if cr, ok := tab.Editor.Rect(tab.Editor.Cursor()); ok && cr.H > 0 {
		btnY = cr.Y + (cr.H-btnSize)*0.5
		if btnY < minTop {
			btnY = minTop
		}
	}

	shadowCol := ui.RGBA(15, 23, 42, 0.14)
	btnShadow := ui.RGBA(15, 23, 42, 0.08)
	cardBg := t.Background
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.55)
		btnShadow = ui.RGBA(0, 0, 0, 0.35)
		cardBg = t.Surface
	}

	// 1. 左侧页边幽灵式 "+" 悬浮触发手柄（Ghost Gutter Handle）：
	// 常态打字时无边框无阴影极淡隐退（零视觉跟随噪音），鼠标移近或展开菜单时柔和浮现卡片质感。
	trigBtn := ui.Button(c.Key("block-picker-trigger"), "").
		Label(i18n.T("插入或修改区块", "Insert or turn into block")).KeepFocus().
		Absolute().Left(btnX).Top(btnY).Size(btnSize, btnSize).
		Padding(0).Radius(7).Center()
	if w.BlockPickerOpen {
		trigBtn.Background(t.Accent.Alpha(0.14)).Border(1, t.Accent.Alpha(0.65)).TextColor(t.Accent).Shadow(0, 2, 8, 0, btnShadow)
	} else if trigBtn.Hovered() {
		trigBtn.Background(t.Surface).Border(1, t.Accent.Alpha(0.45)).TextColor(t.Accent).Shadow(0, 2, 6, 0, btnShadow)
	} else {
		trigBtn.Background(ui.Transparent).Border(0, ui.Transparent).TextColor(t.TextMuted.Alpha(0.32))
	}
	trigBtn.Children(func() {
		ui.Icon(c, icons.Plus).FontSize(14)
	})
	if trigBtn.Clicked() {
		w.BlockPickerOpen = !w.BlockPickerOpen
		if w.BlockPickerOpen {
			w.blockPickerInsertBelow = false
		}
		c.AnimationFrame()
	}

	if !w.BlockPickerOpen {
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		w.BlockPickerOpen = false
		return
	}

	activeKind := currentLineBlockType(tab)
	cardLeft := btnX + btnSize + 10
	cardTop := max(minTop, btnY-4)
	const pickerCardEstH = float32(344)
	if viewH > 0 && cardTop+pickerCardEstH > viewH-8 {
		cardTop = max(minTop, viewH-pickerCardEstH-8)
	}

	finishAction := func() {
		w.BlockPickerOpen = false
		w.blockPickerInsertBelow = false
		tab.needFocus = true
		c.AnimationFrame()
	}

	panel := ui.Column(c.Key("block-picker-panel")).
		Absolute().Left(cardLeft).Top(cardTop).Width(316).
		Padding(14, 14, 12, 14).Gap(10).Radius(14).
		Background(cardBg).Border(1, t.Border.Alpha(0.9)).
		Shadow(0, 14, 36, 0, shadowCol).Transition(uianim.MicroPop())

	if panel.PressedOutside() && !trigBtn.Hovered() {
		w.BlockPickerOpen = false
		return
	}

	panel.Children(func() {
		// 顶栏："插入区块" + 右侧 "+" 切换「在下方新行新增 / 修改当前行格式」
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, i18n.T("插入区块", "Insert Block")).FontSize(fs + 1.5).Bold().TextColor(t.Text).Grow(1)
			if w.blockPickerInsertBelow {
				ui.Text(c, i18n.T("下方新增", "Insert Below")).FontSize(fs-2).Bold().TextColor(t.Accent).
					Padding(2, 6).Radius(999).Background(t.Accent.Alpha(0.12))
			}
			modeBtn := ui.Button(c.Key("bp-insert-below-btn"), "").
				Label(i18n.T("切换在下方新行插入", "Toggle insert on new line below")).KeepFocus().
				Size(26, 26).Padding(0).Radius(7).Center()
			if w.blockPickerInsertBelow {
				modeBtn.Background(t.Accent.Alpha(0.16)).Border(1, t.Accent.Alpha(0.65)).TextColor(t.Accent)
			} else {
				modeBtn.Background(t.Surface).Border(1, t.Border.Alpha(0.85)).TextColor(t.TextMuted)
				if modeBtn.Hovered() {
					modeBtn.Border(1, t.Accent.Alpha(0.5)).TextColor(t.Text)
				}
			}
			modeBtn.Children(func() {
				ui.Icon(c, icons.Plus).FontSize(12.5)
			})
			if modeBtn.Clicked() {
				w.blockPickerInsertBelow = !w.blockPickerInsertBelow
				c.AnimationFrame()
			}
		})

		// 第一分组：区块类型（4 列网格，支持点击修改当前行格式或下方新增）
		ui.Text(c, i18n.T("区块类型", "Block Type")).FontSize(fs - 1.5).TextColor(t.TextMuted)

		type blockTile struct {
			id      string
			label   string
			heading string // 非空时以粗体文字（H1~H6）居中显示
			icon    *ui.SVG
			run     func()
		}

		applyType := func(kind string) func() {
			return func() {
				w.SetCurrentLineBlockType(kind, w.blockPickerInsertBelow)
				finishAction()
			}
		}

		rows := [][]blockTile{
			{
				{id: "paragraph", label: i18n.T("段落", "Text"), icon: icons.Paragraph, run: applyType("paragraph")},
				{id: "h1", label: "H1", heading: "H1", run: applyType("h1")},
				{id: "h2", label: "H2", heading: "H2", run: applyType("h2")},
				{id: "h3", label: "H3", heading: "H3", run: applyType("h3")},
			},
			{
				{id: "h4", label: "H4", heading: "H4", run: applyType("h4")},
				{id: "h5", label: "H5", heading: "H5", run: applyType("h5")},
				{id: "h6", label: "H6", heading: "H6", run: applyType("h6")},
				{id: "bullet", label: i18n.T("无序列表", "Bullets"), icon: icons.ListBullet, run: applyType("bullet")},
			},
			{
				{id: "ordered", label: i18n.T("有序列表", "Numbered"), icon: icons.ListOrdered, run: applyType("ordered")},
				{id: "todo", label: i18n.T("待办事项", "To-Do"), icon: icons.ListTodo, run: applyType("todo")},
				{id: "quote", label: i18n.T("引用", "Quote"), icon: icons.Quote, run: applyType("quote")},
				{id: "code", label: i18n.T("代码块", "Code"), icon: icons.CodeSource, run: func() { w.InsertCodeBlock(); finishAction() }},
			},
			{
				{id: "image", label: i18n.T("图片", "Image"), icon: icons.Image, run: func() { finishAction(); w.InsertLocalImageDialog() }},
				{id: "inline-math", label: i18n.T("行内公式", "Inline $"), icon: icons.MathFormula, run: func() { w.InsertInlineMath(); finishAction() }},
				{id: "math-block", label: i18n.T("公式块", "Math $$"), icon: icons.MathFormula, run: func() { w.InsertMathBlock(); finishAction() }},
				{id: "mermaid", label: "Mermaid", icon: icons.MermaidDiagram, run: func() { w.InsertMermaidBlock(); finishAction() }},
			},
		}

		ui.Column(c).FillWidth().Gap(4).Children(func() {
			for ri, tileRow := range rows {
				ui.Row(c.Key(fmt.Sprintf("bp-row-%d", ri))).FillWidth().Gap(4).Children(func() {
					for _, tile := range tileRow {
						tl := tile
						isActive := !w.blockPickerInsertBelow && activeKind == tl.id
						b := ui.Button(c.Key("bp-tile-"+tl.id), "").
							Label(tl.label).KeepFocus().Grow(1).Height(50).
							Padding(5, 4).Radius(9).Center().Border(1, ui.Transparent)
						if isActive {
							b.Background(t.Accent.Alpha(0.13)).Border(1, t.Accent.Alpha(0.45)).TextColor(t.Accent)
						} else {
							b.Background(ui.Transparent).TextColor(t.Text)
							if b.Hovered() {
								b.Background(t.Surface).Border(1, t.Border.Alpha(0.75))
							}
						}
						b.Children(func() {
							if tl.heading != "" {
								ui.Text(c, tl.heading).FontSize(fs + 1).Bold().SingleLine()
							} else {
								ui.Column(c).AlignItems(ui.Center).Justify(ui.Center).Gap(4).Children(func() {
									if tl.icon != nil {
										ui.Icon(c, tl.icon).FontSize(15)
									}
									ui.Text(c, tl.label).FontSize(fs - 1.5).SingleLine()
								})
							}
						})
						if b.Clicked() {
							tl.run()
						}
					}
				})
			}
		})

		ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.6))

		// 第二分组：插入（表格 / 分隔线 / 插入会议记录）
		ui.Text(c, i18n.T("插入", "Insert")).FontSize(fs - 1.5).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			insertAction := func(key, label string, icon *ui.SVG, onClick func()) {
				b := ui.Button(c.Key(key), "").Label(label).KeepFocus().
					Padding(6, 8).Radius(8).Border(1, ui.Transparent).
					Background(ui.Transparent).TextColor(t.Text)
				if b.Hovered() {
					b.Background(t.Surface).Border(1, t.Border.Alpha(0.75))
				}
				b.Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icon).FontSize(14).TextColor(t.TextMuted)
						ui.Text(c, label).FontSize(fs - 0.5).SingleLine()
					})
				})
				if b.Clicked() {
					onClick()
					finishAction()
				}
			}
			insertAction("bp-ins-table", i18n.T("表格", "Table"), icons.Table, func() { w.InsertTable(2, 3) })
			insertAction("bp-ins-hr", i18n.T("分隔线", "Divider"), icons.Divider, func() { w.InsertHorizontalRule() })
			insertAction("bp-ins-meeting", i18n.T("插入会议记录", "Meeting Notes"), icons.MeetingNotes, func() { w.InsertMeetingNotes() })
		})
	})
}

// ==================== 5. 工作区文档收集辅助 ====================

func collectWorkspaceDocs(root string, limit int) []string {
	var files []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(files) >= limit {
			return filepath.SkipAll
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") && name != ".github" ||
				name == "node_modules" || name == "vendor" || name == "dist" || name == "build") {
				return filepath.SkipDir
			}
			return nil
		}
		if workspace.IsSupportedDoc(name) {
			files = append(files, path)
		}
		return nil
	})
	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(filepath.Base(files[i])) < strings.ToLower(filepath.Base(files[j]))
	})
	return files
}

// ==================== 6. 专注模式与源码模式快捷切换 ====================

// ToggleSourceMode 在「即时渲染 ↔ 纯 Markdown 源码视图」之间无缝切换（Ctrl+/）。
func (w *WindowController) ToggleSourceMode() {
	w.updateConfig(func(c *config.Config) {
		c.EnableLivePreview = !c.EnableLivePreview
	})
	if w.currentConfig().EnableLivePreview {
		w.notify(i18n.T("已切换为即时渲染视图", "Switched to Live Preview"), i18n.T("按 Ctrl+/ 可随时切回纯源码视图", "Press Ctrl+/ anytime to switch back to Source view"), "info")
	} else {
		w.notify(i18n.T("已切换为纯 Markdown 源码视图", "Switched to Markdown Source View"), i18n.T("按 Ctrl+/ 恢复即时渲染视图", "Press Ctrl+/ to restore Live Preview"), "info")
	}
}

// ToggleZenMode 切换专注无界纸面（禅模式 · F11）。
func (w *WindowController) ToggleZenMode() {
	w.updateConfig(func(c *config.Config) {
		c.ZenMode = !c.ZenMode
	})
	if w.currentConfig().ZenMode {
		w.StatsPopoverOpen = false
		w.notify(i18n.T("已进入禅模式", "Entered Zen Mode"), i18n.T("按 F11 退出", "Press F11 to exit"), "info")
	} else {
		w.notify(i18n.T("已退出禅模式", "Exited Zen Mode"), "", "info")
	}
}

// ==================== 7. 工作区全局全文搜索（Ctrl+Shift+F） ====================

func (w *WindowController) workspaceRootDir() string {
	if w.Sidebar != nil {
		if r := w.Sidebar.RootPath(); r != "" {
			return r
		}
		if r := w.Sidebar.PendingRoot; r != "" {
			return r
		}
	}
	if w.Host != nil {
		if p := w.Host.State().Path; p != "" {
			return filepath.Dir(p)
		}
	}
	return w.currentConfig().LastWorkspace
}

// OpenWorkspaceSearch 打开工作区全局全文搜索浮层（Ctrl+Shift+F）。
func (w *WindowController) OpenWorkspaceSearch() {
	w.Palette.Close()
	w.Settings.Close()
	w.CloseAIInline()
	w.WorkspaceSearchOpen = true
	w.wsSearchFocusNeeded = true
	if w.Editor != nil && w.Editor.Buffer != nil {
		if sels := w.Editor.Selections(); len(sels) > 0 {
			lo, hi := sels[0].Start(), sels[0].End()
			if hi > lo && hi-lo <= 80 {
				sel := w.Editor.Buffer.Slice(lo, hi)
				if !strings.ContainsAny(sel, "\r\n") {
					w.wsSearchQuery = sel
				}
			}
		}
	}
	if strings.TrimSpace(w.wsSearchQuery) != "" {
		w.triggerWorkspaceSearch()
	}
}

// CloseWorkspaceSearch 关闭工作区全局全文搜索浮层。
func (w *WindowController) CloseWorkspaceSearch() {
	w.WorkspaceSearchOpen = false
	w.wsSearchBusy = false
}

// SetWorkspaceSearchQuery 设置搜索词并立即触发检索（供单测与脚本驱动）。
func (w *WindowController) SetWorkspaceSearchQuery(q string) {
	w.wsSearchQuery = q
	w.triggerWorkspaceSearch()
}

func (w *WindowController) triggerWorkspaceSearch() {
	w.wsSearchGen++
	gen := w.wsSearchGen
	q := w.wsSearchQuery
	roots := w.activeWorkspaceRoots(w.currentConfig())
	if len(roots) == 0 {
		if r := w.workspaceRootDir(); r != "" {
			roots = []string{r}
		}
	}
	opts := search.Options{
		CaseSensitive: w.wsSearchCase,
		WholeWord:     w.wsSearchWord,
		Regex:         w.wsSearchRegex,
	}
	if strings.TrimSpace(q) == "" || len(roots) == 0 {
		w.wsSearchResults = nil
		w.wsSearchFilesScanned = 0
		w.wsSearchSelected = 0
		w.wsSearchBusy = false
		w.wsSearchErr = ""
		return
	}
	if w.window() == nil {
		matches, scanned, err := search.SearchWorkspaces(roots, q, opts, 400)
		w.wsSearchBusy = false
		w.wsSearchFilesScanned = scanned
		if err != nil {
			w.wsSearchResults = nil
			w.wsSearchErr = i18n.T("正则表达式无效", "Invalid regular expression")
			w.wsSearchSelected = 0
			return
		}
		w.wsSearchErr = ""
		w.wsSearchResults = matches
		w.wsSearchSelected = 0
		return
	}
	w.wsSearchBusy = true
	w.wsSearchResults = nil
	w.wsSearchFilesScanned = 0
	w.wsSearchSelected = 0
	w.wsSearchErr = ""
	go func() {
		matches, scanned, err := search.SearchWorkspaces(roots, q, opts, 400)
		w.runOnUI(func() {
			if w.wsSearchGen != gen {
				return
			}
			w.wsSearchBusy = false
			w.wsSearchFilesScanned = scanned
			if err != nil {
				w.wsSearchResults = nil
				w.wsSearchErr = i18n.T("正则表达式无效", "Invalid regular expression")
				w.wsSearchSelected = 0
				return
			}
			w.wsSearchErr = ""
			w.wsSearchResults = matches
			w.wsSearchSelected = 0
			w.wsSearchScrollPending = true
		})
	}()
}

// resolveWorkspaceMatchRange 将工作区检索结果精确映射到当前活动编辑器缓冲区的字节区间（兼容 CRLF 与未保存编辑）。
func resolveWorkspaceMatchRange(b *editor.Buffer, m search.WorkspaceMatch) (int, int) {
	if b == nil {
		return 0, 0
	}
	bufLen := b.Len()
	// 1. 若 Start..End 在缓冲区内且文本一致，直接采用
	if m.Start >= 0 && m.End > m.Start && m.End <= bufLen {
		if m.MatchText == "" || b.Slice(m.Start, m.End) == m.MatchText {
			return m.Start, m.End
		}
	}
	// 2. 按 1-based 行号与列号在当前缓冲区内定位（兼容外部/未保存微小偏移）
	lineIdx := m.Line - 1
	if lineIdx < 0 {
		lineIdx = 0
	}
	if lineIdx >= b.LineCount() {
		lineIdx = max(0, b.LineCount()-1)
	}
	lineRaw := b.Line(lineIdx)
	lineStart := b.Offset(editor.Pos{Line: lineIdx, Col: 0})
	if m.MatchText != "" {
		// 先尝试按 Col 换算字节偏移
		colByte := 0
		if m.Col > 1 {
			rCount := 0
			for i := range lineRaw {
				if rCount == m.Col-1 {
					colByte = i
					break
				}
				rCount++
			}
		}
		if colByte+len(m.MatchText) <= len(lineRaw) && lineRaw[colByte:colByte+len(m.MatchText)] == m.MatchText {
			return lineStart + colByte, lineStart + colByte + len(m.MatchText)
		}
		if idx := strings.Index(lineRaw, m.MatchText); idx >= 0 {
			return lineStart + idx, lineStart + idx + len(m.MatchText)
		}
	}
	start := max(0, min(m.Start, bufLen))
	end := max(start, min(m.End, bufLen))
	return start, end
}

func (w *WindowController) jumpToWorkspaceMatch(m search.WorkspaceMatch) {
	w.CloseWorkspaceSearch()
	if err := w.OpenFileInPlace(m.FilePath); err != nil {
		w.notify(i18n.T("打开文件失败", "Failed to open file"), err.Error(), "error")
		return
	}
	if w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	start, end := resolveWorkspaceMatchRange(w.Editor.Buffer, m)

	// 同步激活文档内查找高亮，使目标文档中的全部匹配项（含代码块、表格、引用与公式内）全部高亮，
	// 当前点击的命中项醒目橙色高亮，并复用精准居中与多帧收敛滚动逻辑！
	if strings.TrimSpace(w.wsSearchQuery) != "" {
		w.Query = w.wsSearchQuery
		w.FindCaseSensitive = w.wsSearchCase
		w.FindWholeWord = w.wsSearchWord
		w.FindRegex = w.wsSearchRegex
		w.Finding = true
		w.invalidateFindCache()
		w.recomputeFindMatches()
		if len(w.findMatches) > 0 {
			bestIdx := 0
			bestDist := math.MaxInt
			targetLine := max(0, m.Line-1)
			for i, fm := range w.findMatches {
				if fm.Start == start && fm.End == end {
					bestIdx = i
					break
				}
				dist := fm.Start - start
				if dist < 0 {
					dist = -dist
				}
				if w.Editor.Buffer.Pos(fm.Start).Line != targetLine {
					dist += 1 << 20
				}
				if dist < bestDist {
					bestDist = dist
					bestIdx = i
				}
			}
			w.MatchIdx = bestIdx
			w.jumpToCurrentFindMatch()
			return
		}
	}

	w.Editor.Select(start, end)
	w.scrollToMatchOffset(w.activeTab(), start, end, w.Finding)
	w.findScrollTargetStart = start
	w.findScrollTargetEnd = end
	w.findScrollAvoidBar = w.Finding
	w.findScrollConverge = 4
}

func (w *WindowController) jumpToBacklinkMatch(m search.WorkspaceMatch) {
	if err := w.OpenFileInPlace(m.FilePath); err != nil {
		w.notify(i18n.T("打开文件失败", "Failed to open file"), err.Error(), "error")
		return
	}
	if w.Editor == nil || w.Editor.Buffer == nil {
		return
	}
	start, end := resolveWorkspaceMatchRange(w.Editor.Buffer, m)
	w.Editor.Select(start, end)
	w.scrollToMatchOffset(w.activeTab(), start, end, w.Finding)
	w.findScrollTargetStart = start
	w.findScrollTargetEnd = end
	w.findScrollAvoidBar = w.Finding
	w.findScrollConverge = 4
}

type wsHighlightMatch struct{}

type wsMatchGroup struct {
	FilePath string
	RelPath  string
	Items    []search.WorkspaceMatch
}

func groupWorkspaceMatches(matches []search.WorkspaceMatch) ([]wsMatchGroup, []search.WorkspaceMatch) {
	if len(matches) == 0 {
		return nil, nil
	}
	groups := make([]wsMatchGroup, 0, 12)
	idxByPath := make(map[string]int, 12)
	relCounts := make(map[string]int, 12)
	for _, m := range matches {
		key := m.FilePath
		if key == "" {
			key = m.RelPath
		}
		idx, ok := idxByPath[key]
		if !ok {
			idx = len(groups)
			idxByPath[key] = idx
			relCounts[m.RelPath]++
			groups = append(groups, wsMatchGroup{FilePath: m.FilePath, RelPath: m.RelPath})
		}
		groups[idx].Items = append(groups[idx].Items, m)
	}
	for i := range groups {
		if relCounts[groups[i].RelPath] > 1 && groups[i].FilePath != "" {
			groups[i].RelPath = filepath.ToSlash(groups[i].FilePath)
		}
	}
	flat := make([]search.WorkspaceMatch, 0, len(matches))
	for _, g := range groups {
		flat = append(flat, g.Items...)
	}
	return groups, flat
}

func (w *WindowController) renderWorkspaceSearchOverlay(c *ui.Context, cfg config.Config) {
	if !w.WorkspaceSearchOpen {
		return
	}
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11.5 {
		fs = 12
	}

	groups, flat := groupWorkspaceMatches(w.wsSearchResults)
	if len(flat) == 0 {
		w.wsSearchSelected = 0
	} else if w.wsSearchSelected >= len(flat) {
		w.wsSearchSelected = len(flat) - 1
	} else if w.wsSearchSelected < 0 {
		w.wsSearchSelected = 0
	}

	var subHeader func()
	if w.wsSearchErr != "" {
		subHeader = func() {
			ui.Row(c).FillWidth().Padding(6, 14).BorderWidth(0, 0, 1, 0).
				BorderColor(palette.SeparatorColor(t, cfg.GlassEffect)).Children(func() {
				ui.Text(c, w.wsSearchErr).FontSize(max(10, fs-1.2)).TextColor(t.Danger).SingleLine()
			})
		}
	}

	hints := []palette.KeyHint{
		{Keys: []palette.KeyCap{{Icon: icons.ArrowUp}, {Icon: icons.ArrowDown}}, Label: i18n.T("导航", "Navigate")},
		{Keys: []palette.KeyCap{{Icon: icons.CornerDownLeft}}, Label: i18n.T("跳转", "Jump")},
		{Keys: []palette.KeyCap{{Text: "Esc"}}, Label: i18n.T("关闭", "Close")},
	}
	footerRight := ""
	switch {
	case w.wsSearchBusy:
		footerRight = i18n.T("搜索中…", "Searching…")
	case len(flat) > 0:
		footerRight = i18n.Tf("%d 处匹配 · %d 文档", "%d matches · %d docs", len(flat), w.wsSearchFilesScanned)
	default:
		if root := w.workspaceRootDir(); root != "" {
			footerRight = filepath.Base(root)
		}
	}

	if dismissed := palette.RenderShell(c, palette.ShellOptions{
		Key:           "ws-search-dialog",
		Open:          &w.WorkspaceSearchOpen,
		GlassEffect:   cfg.GlassEffect,
		Width:         660,
		MaxHeight:     560,
		ListMaxHeight: 416,
		Query:         &w.wsSearchQuery,
		Placeholder:   i18n.T("在工作区所有 .md / .txt 文档中全文检索…", "Search across all .md / .txt files in workspace…"),
		FocusInput:    &w.wsSearchFocusNeeded,
		Scroll:        &w.wsSearchScroll,
		SubHeader:     subHeader,
		Hints:         hints,
		FooterRight:   footerRight,
		OnKey: func(panel ui.Element) bool {
			if panel.OverlayShortcut(ui.Cmd|ui.Shift, ui.KeyF) || (ui.Cmd != ui.Ctrl && panel.OverlayShortcut(ui.Ctrl|ui.Shift, ui.KeyF)) {
				w.CloseWorkspaceSearch()
				return true
			}
			palette.HandleListKeys(c, len(flat), &w.wsSearchSelected, &w.wsSearchScrollPending)
			return false
		},
		OnQueryChanged: func() {
			w.triggerWorkspaceSearch()
			groups, flat = groupWorkspaceMatches(w.wsSearchResults)
			c.AnimationFrame()
		},
		OnQueryCleared: func() {
			w.triggerWorkspaceSearch()
			groups, flat = groupWorkspaceMatches(w.wsSearchResults)
			c.AnimationFrame()
		},
		OnSubmit: func() {
			if !w.wsSearchBusy && len(flat) > 0 && w.wsSearchSelected >= 0 && w.wsSearchSelected < len(flat) {
				w.jumpToWorkspaceMatch(flat[w.wsSearchSelected])
			}
		},
		HeaderRight: func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				toggleChip := func(key, label, tip string, active bool, onToggle func()) {
					btn := ui.Button(c.Key(key), label).KeepFocus().Label(tip).
						FontSize(max(10, fs-1.2)).Padding(3, 6).Radius(6)
					if active {
						btn.Border(1, t.Accent.Alpha(0.75)).Background(t.Accent.Alpha(0.15)).TextColor(t.Accent).Bold()
					} else if cfg.GlassEffect {
						btn.Border(1, liquidglass.HairlineBorder(t.Dark)).Background(liquidglass.FillSubtle(t.Dark)).TextColor(t.TextMuted)
					} else {
						btn.Border(1, t.Border.Alpha(0.8)).Background(t.Background).TextColor(t.TextMuted)
					}
					if btn.Clicked() {
						onToggle()
						w.wsSearchFocusNeeded = true
						w.triggerWorkspaceSearch()
						groups, flat = groupWorkspaceMatches(w.wsSearchResults)
						c.AnimationFrame()
					}
				}
				toggleChip("ws-opt-case", "Aa", i18n.T("区分大小写", "Match Case"), w.wsSearchCase, func() { w.wsSearchCase = !w.wsSearchCase })
				toggleChip("ws-opt-word", "ab", i18n.T("全词匹配", "Whole Word"), w.wsSearchWord, func() { w.wsSearchWord = !w.wsSearchWord })
				toggleChip("ws-opt-regex", ".*", i18n.T("正则表达式", "Regular Expression"), w.wsSearchRegex, func() { w.wsSearchRegex = !w.wsSearchRegex })
			})
		},
		RenderBody: func() {
			if len(flat) == 0 {
				root := w.workspaceRootDir()
				switch {
				case root == "":
					palette.RenderEmptyState(c,
						i18n.T("尚未打开工作区文件夹", "No workspace folder open"),
						i18n.T("请先通过「打开文件夹」载入笔记目录", "Use Open Folder to load a notes directory first"),
						fs)
				case w.wsSearchBusy:
					palette.RenderEmptyState(c, i18n.T("正在并发扫描工作区文档…", "Scanning workspace documents…"), "", fs)
				case strings.TrimSpace(w.wsSearchQuery) == "":
					palette.RenderEmptyState(c,
						i18n.T("输入关键词开始跨文件全文搜索", "Type to search across workspace files"),
						i18n.T("支持区分大小写、全词匹配与正则表达式", "Supports match case, whole word, and regex"),
						fs)
				case w.wsSearchErr != "":
					palette.RenderEmptyState(c,
						i18n.T("请检查正则表达式语法", "Check regular expression syntax"),
						i18n.T("关闭 .* 开关可切换为纯文本检索", "Turn off .* to search plain text instead"),
						fs)
				default:
					palette.RenderEmptyState(c,
						i18n.Tf("已扫描 %d 个文档，未找到匹配结果", "Scanned %d docs, no matches found", w.wsSearchFilesScanned),
						i18n.T("试试调整关键词或放宽大小写/全词限制", "Try another keyword or relax case/whole-word filters"),
						fs)
				}
				return
			}

			shouldScroll := w.wsSearchScrollPending
			w.wsSearchScrollPending = false
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				flatIdx := 0
				for gi, grp := range groups {
					g := grp
					palette.RenderSectionHeaderRow(c, gi == 0, func() {
						ts := fonts.UITypeScale(fs)
						ui.Icon(c, icons.FileText).FontSize(ts.Micro).TextColor(t.Accent.Alpha(0.85)).Shrink(0)
						ui.Text(c, g.RelPath).FontSize(ts.Micro).Bold().TextColor(t.TextMuted).SingleLine().Grow(1)
						ui.Text(c, fmt.Sprintf("%d", len(g.Items))).FontSize(ts.Micro).FontFeatures("tnum").TextColor(t.TextMuted.Alpha(0.75)).Shrink(0)
					})
					for _, item := range g.Items {
						idx := flatIdx
						flatIdx++
						m := item
						sel := idx == w.wsSearchSelected

						_, clicked := palette.RenderSelectableRow(c, palette.RowOptions{
							Key:           fmt.Sprintf("ws-res-%d", idx),
							MatchKey:      wsHighlightMatch{},
							Active:        sel,
							GlassEffect:   cfg.GlassEffect,
							ScrollPending: shouldScroll,
							PaddingV:      5.5,
							PaddingH:      9,
							Gap:           9,
						}, func() {
							badgeBg, _ := palette.SubtlePillColors(t, cfg.GlassEffect)
							ui.Text(c, fmt.Sprintf("L%d", m.Line)).
								FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").Bold().TextColor(t.TextMuted).
								Padding(1.5, 6).Radius(999).Background(badgeBg).SingleLine().Shrink(0)
							ui.Box(c).Grow(1).MinWidth(0).Children(func() {
								renderHighlightedSnippet(c, m.LineText, m.MatchText, fs-0.5, t)
							})
						})
						if clicked && !w.wsSearchBusy {
							w.jumpToWorkspaceMatch(m)
							return
						}
					}
				}
			})
		},
	}); dismissed {
		w.CloseWorkspaceSearch()
	}
}

// renderHighlightedSnippet 在工作区搜索结果预览行中高亮命中的关键词片段。
func renderHighlightedSnippet(c *ui.Context, lineText, matchText string, fs float32, t *ui.Theme) {
	text := strings.TrimSpace(lineText)
	if matchText == "" || text == "" {
		ui.Text(c, text).FontSize(fs).TextColor(t.TextMuted).SingleLine()
		return
	}
	idx := strings.Index(text, matchText)
	if idx < 0 {
		idx = strings.Index(strings.ToLower(text), strings.ToLower(matchText))
		if idx >= 0 && idx+len(matchText) > len(text) {
			idx = -1
		}
	}
	if idx < 0 {
		ui.Text(c, text).FontSize(fs).TextColor(t.TextMuted).SingleLine()
		return
	}
	hlBg := ui.RGBA(249, 115, 22, 0.28)
	if t.Dark {
		hlBg = ui.RGBA(249, 115, 22, 0.42)
	}
	spans := make([]ui.Span, 0, 3)
	if idx > 0 {
		spans = append(spans, ui.Span{Text: text[:idx], Color: t.TextMuted})
	}
	spans = append(spans, ui.Span{
		Text:       text[idx : idx+len(matchText)],
		Color:      t.Text,
		Weight:     700,
		Background: hlBg,
		Radius:     3,
		PaddingX:   2,
	})
	if idx+len(matchText) < len(text) {
		spans = append(spans, ui.Span{Text: text[idx+len(matchText):], Color: t.TextMuted})
	}
	ui.RichText(c, spans...).FontSize(fs).TextColor(t.TextMuted).SingleLine()
}

// ==================== 8. 双向链接 [[WikiLink]] 自动补全、脚注悬浮预览与底部反向链接 ====================

type wikiLinkTrigger struct {
	lineIdx   int
	openOff   int // "[[" 起始字节偏移
	cursorOff int
	query     string
}

type wikiLinkCandidate struct {
	Name    string // 不含扩展名的笔记标题
	RelPath string // 相对路径展示
	Full    string // 绝对路径
}

func isLineInsideFencedBlock(b *editor.Buffer, lineIdx int) bool {
	if b == nil || lineIdx < 0 {
		return false
	}
	inFence := false
	var fenceChar byte
	fenceLen := 0
	for i := 0; i < lineIdx && i < b.LineCount(); i++ {
		t := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if !inFence {
			if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
				ch := t[0]
				n := 0
				for n < len(t) && t[n] == ch {
					n++
				}
				if n >= 3 {
					inFence = true
					fenceChar = ch
					fenceLen = n
				}
			}
		} else {
			if len(t) >= fenceLen && t[0] == fenceChar {
				allSame := true
				for k := 0; k < len(t); k++ {
					if t[k] != fenceChar {
						allSame = false
						break
					}
				}
				if allSame {
					inFence = false
				}
			}
		}
	}
	return inFence
}

// detectActiveWikiLinkQuery 检测光标前是否存在正在输入的 `[[关键词`（跳过围栏代码块与行内代码）。
func detectActiveWikiLinkQuery(tab *EditorTab) (wikiLinkTrigger, bool) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return wikiLinkTrigger{}, false
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].Start() != sels[0].End() {
		return wikiLinkTrigger{}, false
	}
	b := tab.Editor.Buffer
	off := sels[0].Head
	pos := b.Pos(off)
	if pos.Line < 0 || pos.Line >= b.LineCount() {
		return wikiLinkTrigger{}, false
	}
	if isLineInsideFencedBlock(b, pos.Line) {
		return wikiLinkTrigger{}, false
	}
	lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
	before := b.Slice(lineStart, off)
	idx := strings.LastIndex(before, "[[")
	if idx < 0 {
		return wikiLinkTrigger{}, false
	}
	// 排除 ![[ 图片嵌入与已闭合的 [[...]]
	if idx > 0 && before[idx-1] == '!' {
		return wikiLinkTrigger{}, false
	}
	query := before[idx+2:]
	if strings.Contains(query, "]]") || strings.ContainsAny(query, "\r\n[]") {
		return wikiLinkTrigger{}, false
	}
	// 若光标位于未闭合行内反引号代码内则不触发
	if strings.Count(before[:idx], "`")%2 == 1 {
		return wikiLinkTrigger{}, false
	}
	return wikiLinkTrigger{
		lineIdx:   pos.Line,
		openOff:   lineStart + idx,
		cursorOff: off,
		query:     query,
	}, true
}

func (w *WindowController) filterWikiLinkCandidates(query string) []wikiLinkCandidate {
	root := w.workspaceRootDir()
	if root == "" {
		return nil
	}
	now := time.Now()
	if w.wikiCandidatesRoot != root || now.Sub(w.wikiCandidatesAt) > 3*time.Second {
		w.wikiCandidates = collectWorkspaceDocs(root, 1200)
		w.wikiCandidatesRoot = root
		w.wikiCandidatesAt = now
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]wikiLinkCandidate, 0, min(len(w.wikiCandidates), 40))
	for _, full := range w.wikiCandidates {
		base := filepath.Base(full)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		rel, err := filepath.Rel(root, full)
		if err != nil {
			rel = base
		}
		relSlash := filepath.ToSlash(rel)
		if q != "" && !strings.Contains(strings.ToLower(stem), q) && !strings.Contains(strings.ToLower(relSlash), q) {
			continue
		}
		out = append(out, wikiLinkCandidate{
			Name:    stem,
			RelPath: relSlash,
			Full:    full,
		})
		if len(out) >= 40 {
			break
		}
	}
	return out
}

func (w *WindowController) executeWikiLinkCompletion(tab *EditorTab, trig wikiLinkTrigger, cand wikiLinkCandidate) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	b := tab.Editor.Buffer
	endOff := trig.cursorOff
	// 若编辑器自动配对在光标右侧生成了 "]]" 或 "]"，一并吞掉避免出现 [[Note]]]]
	if endOff+2 <= b.Len() && b.Slice(endOff, endOff+2) == "]]" {
		endOff += 2
	} else if endOff+1 <= b.Len() && b.Slice(endOff, endOff+1) == "]" {
		endOff++
	}
	inserted := "[[" + cand.Name + "]]"
	b.Edit(editor.Edit{Start: trig.openOff, End: endOff, Text: inserted})
	caret := trig.openOff + len(inserted)
	tab.Editor.Select(caret, caret)
	w.syncTabBufferToHost(tab)
	w.wikiSelected = 0
}

type wikiHighlightMatch struct {
	tabID uint64
}

func (w *WindowController) renderWikiLinkMenuForTab(c *ui.Context, cfg config.Config, tab *EditorTab, viewW, viewH float32) {
	if w.Palette.Open || w.Settings.Open || w.Finding || w.WorkspaceSearchOpen || w.QuickFinderOpen {
		return
	}
	trig, ok := detectActiveWikiLinkQuery(tab)
	if !ok {
		w.wikiSelected = 0
		w.wikiScroll.Y = 0
		w.wikiScrollPending = false
		w.wikiLastQuery = ""
		return
	}
	if w.wikiDismissedVer == tab.Editor.Buffer.Version() && w.wikiDismissedLine == trig.lineIdx {
		return
	}
	if trig.query != w.wikiLastQuery {
		w.wikiSelected = 0
		w.wikiScroll.Y = 0
		w.wikiScrollPending = true
		w.wikiLastQuery = trig.query
	}
	items := w.filterWikiLinkCandidates(trig.query)
	if len(items) == 0 {
		return
	}
	if w.wikiSelected >= len(items) {
		w.wikiSelected = 0
		w.wikiScrollPending = true
	} else if w.wikiSelected < 0 {
		w.wikiSelected = len(items) - 1
		w.wikiScrollPending = true
	}
	if c.Shortcut(0, ui.KeyEscape) {
		w.wikiDismissedVer = tab.Editor.Buffer.Version()
		w.wikiDismissedLine = trig.lineIdx
		return
	}

	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}
	const menuW = float32(316)
	const listMaxH = float32(248)
	estH := min(listMaxH+70, float32(len(items)*30+70))
	cr, hasCaret := tab.Editor.Rect(tab.Editor.Cursor())
	px, py := palette.AnchorCaretMenu(cr, hasCaret, menuW, estH, viewW, viewH)

	shouldScroll := w.wikiScrollPending
	w.wikiScrollPending = false
	var chosenCand *wikiLinkCandidate

	palette.RenderInlineMenu(c, palette.InlineMenuOptions{
		Key:           "wikilink-menu",
		Left:          px,
		Top:           py,
		Width:         menuW,
		ListMaxHeight: listMaxH,
		GlassEffect:   cfg.GlassEffect,
		Scroll:        &w.wikiScroll,
		Header: func() {
			linkCol := t.TextMuted
			if trig.query != "" {
				linkCol = t.Text
			}
			ui.Icon(c, icons.Link).FontSize(fs + 0.5).TextColor(linkCol).Shrink(0)
			ui.Text(c, i18n.T("双向链接", "WikiLink")).FontSize(max(10, fs-1.5)).Bold().TextColor(t.TextMuted).SingleLine().Grow(1)
			if trig.query != "" {
				pBg, pBorder := palette.SubtlePillColors(t, cfg.GlassEffect)
				ui.Text(c, "[["+trig.query).FontSize(max(9.5, fs-2.2)).Bold().TextColor(t.Accent).
					Padding(1, 6).Radius(999).Background(pBg).Border(1, pBorder).SingleLine().Shrink(0)
			}
		},
		RenderBody: func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for i, it := range items {
					cand := it
					active := i == w.wikiSelected
					_, clicked := palette.RenderSelectableRow(c, palette.RowOptions{
						Key:           fmt.Sprintf("wl-item-%d-%s", i, cand.RelPath),
						MatchKey:      wikiHighlightMatch{tabID: tab.ID},
						Active:        active,
						GlassEffect:   cfg.GlassEffect,
						ScrollPending: shouldScroll,
						PaddingV:      5.5,
						PaddingH:      8,
						Gap:           7,
						Radius:        palette.InlineRowRadius,
					}, func() {
						iconCol := t.TextMuted
						if active {
							iconCol = t.Text
						}
						ui.Icon(c, icons.FileText).FontSize(fs + 0.5).TextColor(iconCol).Shrink(0)
						if spans := palette.BuildMatchHighlightSpans(cand.Name, trig.query, t.Text, t.Accent, t.Accent.Alpha(0.18)); len(spans) > 0 {
							ui.RichText(c, spans...).FontSize(fs - 0.2).Bold().MaxWidth(185).SingleLine().Ellipsis("…").Shrink(0)
						} else {
							ui.Text(c, cand.Name).FontSize(fs - 0.2).Bold().TextColor(t.Text).MaxWidth(185).SingleLine().Ellipsis("…").Shrink(0)
						}
						ui.Text(c, cand.RelPath).FontSize(max(9.5, fs-2)).TextColor(t.TextMuted.Alpha(0.82)).
							Grow(1).MinWidth(0).SingleLine().Ellipsis("…").TextAlign(ui.End)
					})
					if clicked && chosenCand == nil {
						cCand := cand
						chosenCand = &cCand
					}
				}
			})
		},
		Hints: []palette.KeyHint{
			{Keys: []palette.KeyCap{{Icon: icons.ArrowUp}, {Icon: icons.ArrowDown}}, Label: i18n.T("选择", "Move")},
			{Keys: []palette.KeyCap{{Icon: icons.CornerDownLeft}, {Text: "Tab"}}, Label: i18n.T("插入", "Insert")},
			{Keys: []palette.KeyCap{{Text: "Esc"}}},
		},
		FooterRight: i18n.Tf("%d 篇", "%d", len(items)),
	})
	if chosenCand != nil {
		w.executeWikiLinkCompletion(tab, trig, *chosenCand)
		c.AnimationFrame()
	}
}

// renderFootnotePopupForTab 在点击 [^1] 上标后呈现悬浮注文预览卡片，支持一键跳转至脚注定义行。
func (w *WindowController) renderFootnotePopupForTab(c *ui.Context, cfg config.Config, tab *EditorTab) {
	if tab == nil || tab.LiveUI == nil || !tab.LiveUI.FootnotePopupOpen {
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		tab.LiveUI.FootnotePopupOpen = false
		tab.LiveUI.Rev++
		return
	}
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11.5 {
		fs = 12
	}
	shadowCol := ui.RGBA(15, 23, 42, 0.16)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.52)
	}

	popup := ui.Column(c.Key("footnote-preview-popup")).Absolute().Bottom(14).Right(14).
		Width(360).MaxWidthPercent(90).Padding(11, 14).Gap(7).
		Radius(11).Background(t.Surface).Border(1, t.Border).Shadow(0, 10, 28, 0, shadowCol).
		Transition(uianim.PopoverRise())
	popup.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, fmt.Sprintf("[^%s]", tab.LiveUI.FootnotePopupID)).FontSize(fs-1).Bold().
				TextColor(t.Accent).Padding(1, 7).Radius(999).Background(t.Accent.Alpha(0.12))
			ui.Text(c, i18n.T("脚注预览", "Footnote Preview")).FontSize(fs - 0.5).Bold().TextColor(t.Text).Grow(1)
			if tab.LiveUI.FootnotePopupDefLine >= 0 {
				if ui.Button(c.Key("fn-jump-def"), i18n.T("跳转定义", "Go to Definition")).KeepFocus().FontSize(fs-1.5).
					Padding(2, 8).Radius(6).Border(1, t.Border).Background(t.Background).TextColor(t.Accent).Clicked() {
					line := tab.LiveUI.FootnotePopupDefLine
					tab.LiveUI.FootnotePopupOpen = false
					tab.LiveUI.Rev++
					w.JumpToLine(line)
				}
			}
			closeBtn := ui.Button(c.Key("fn-close"), "").KeepFocus().Label(i18n.T("关闭", "Close")).
				Size(22, 22).Padding(0).Radius(6).Center().
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).
				Children(func() {
					ui.Icon(c, icons.Close).FontSize(fs - 1)
				})
			if closeBtn.Clicked() {
				tab.LiveUI.FootnotePopupOpen = false
				tab.LiveUI.Rev++
			}
		})

		body := strings.TrimSpace(tab.LiveUI.FootnotePopupText)
		if body == "" {
			if tab.LiveUI.FootnotePopupDefLine >= 0 {
				body = i18n.T("（该脚注定义为空）", "(Footnote definition is empty)")
			} else {
				body = i18n.Tf("文档中尚未定义 [^%s]: 注文内容", "Footnote [^%s] is not defined in this document", tab.LiveUI.FootnotePopupID)
			}
			ui.Text(c, body).FontSize(fs - 0.5).TextColor(t.TextMuted)
		} else {
			ui.Text(c, body).FontSize(fs).TextColor(t.Text).LineHeight(1.55)
		}
	})
}

func (w *WindowController) refreshBacklinksIfNeeded(cfg config.Config, tab *EditorTab) {
	if !cfg.ShowBacklinks || tab == nil || tab.Host == nil {
		return
	}
	curPath := tab.Host.State().Path
	root := w.workspaceRootDir()
	if curPath == "" || root == "" {
		w.backlinksPath = ""
		w.backlinksRoot = ""
		w.backlinks = nil
		return
	}
	if strings.EqualFold(filepath.Clean(curPath), filepath.Clean(w.backlinksPath)) &&
		strings.EqualFold(filepath.Clean(root), filepath.Clean(w.backlinksRoot)) {
		return
	}
	w.backlinksPath = curPath
	w.backlinksRoot = root
	w.backlinksGen++
	gen := w.backlinksGen
	if w.window() == nil {
		links, _ := search.FindBacklinks(root, curPath)
		w.backlinks = links
		w.backlinksBusy = false
		return
	}
	w.backlinksBusy = true
	go func(r, p string, g uint64) {
		links, _ := search.FindBacklinks(r, p)
		w.runOnUI(func() {
			if w.backlinksGen != g {
				return
			}
			w.backlinksBusy = false
			w.backlinks = links
		})
	}(root, curPath, gen)
}

func (w *WindowController) renderBacklinksPanel(c *ui.Context, cfg config.Config, tab *EditorTab) {
	if len(w.backlinks) == 0 {
		return
	}
	t := c.Theme()
	ts := fonts.UITypeScale(float32(cfg.UIFontSize))

	ui.Column(c.Key("backlinks-panel")).FillWidth().Padding(6, 0, 8, 0).Gap(5).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.75)).Children(func() {
		hdr := ui.Row(c.Key("backlinks-hdr")).FillWidth().AlignItems(ui.Center).Gap(6).
			Padding(4, 6).Radius(7)
		if hdr.Hovered() {
			hdr.Background(t.Border.Alpha(0.24))
		}
		hdr.Children(func() {
			if w.backlinksExpanded {
				ui.Icon(c, icons.ChevronDown).FontSize(ts.Caption).TextColor(t.TextMuted)
			} else {
				ui.Icon(c, icons.ChevronRight).FontSize(ts.Caption).TextColor(t.TextMuted)
			}
			ui.Icon(c, icons.Link).FontSize(ts.Caption).TextColor(t.Accent)
			ui.Text(c, i18n.Tf("反向链接（%d 篇笔记引用了当前文档）", "Backlinks (%d notes link to this document)", len(w.backlinks))).
				FontSize(ts.Caption).FontFeatures("tnum").Bold().TextColor(t.TextMuted).Grow(1).SingleLine()
		})
		if hdr.Clicked() {
			w.backlinksExpanded = !w.backlinksExpanded
		}

		if w.backlinksExpanded {
			ui.Scroll(c.Key("backlinks-list")).FillWidth().MaxHeight(140).Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					for i, item := range w.backlinks {
						m := item
						row := ui.Row(c.Key(fmt.Sprintf("bl-row-%d", i))).FillWidth().
							Padding(5, 8).Gap(8).Radius(7).AlignItems(ui.Center)
						if row.Hovered() {
							row.Background(t.Accent.Alpha(0.10))
						}
						row.Children(func() {
							ui.Text(c, m.RelPath).FontSize(ts.Caption).Bold().TextColor(t.Accent).SingleLine()
							ui.Text(c, fmt.Sprintf(":%d", m.Line)).FontSize(ts.Micro).FontFeatures("tnum").TextColor(t.TextMuted)
							ui.Text(c, m.LineText).FontSize(ts.Caption).TextColor(t.TextMuted).SingleLine().Grow(1)
						})
						if row.Clicked() {
							w.jumpToBacklinkMatch(m)
						}
					}
				})
			})
		}
	})
}
