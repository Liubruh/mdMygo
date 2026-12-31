// Package livepreview 实现类 Typora / Notion 体验的纯 GPU 原生即时渲染引擎。
//
// 第一交互原则：
//   - 原地编辑，永不退回原始 Markdown/HTML 形式：绝不因为用户点击、修改、选中或复制而将已渲染的卡片/组件
//     退回成原始 Markdown 或 HTML 标签源码；所有编辑与复制都在原本的渲染格式与视觉容器内完成
//     （仅当用户主动通过 Ctrl+/ 切入全局源码模式时才显示原始源码）。
//
// 核心体验特性：
//   - 词元级精准行内即时渲染：点击行内某个语法单元（如 `code` 或 **bold**）时，
//     在保持整行视觉渲染的前提下进行原地编辑；
//   - HTML <details> 折叠卡片：支持划选复制、一键复制，以及直接在折叠卡片内部原地修改标题与富文本正文，永不退回 <details> 源码；
//   - Notion 风格可视化表格：边缘 "+" 增行列、点击单元格原地编辑、悬浮胶囊工具条，绝不退回 Markdown；
//   - Typedown 极简代码块：圆角卡片、语言胶囊、点击原地语法高亮编辑，绝不退回 ```；
//   - Notion 风格 LaTeX 数学公式：公式居中、底部编辑浮层实时预览，绝不退回源码；
//   - 全格式真实 GPU 图片：兼容 Markdown 与多行 HTML <img>（含 zoom / width / data-align）。
package livepreview

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/mathfmt"
	"github.com/Liubruh/mdMygo/internal/mdlist"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// ProseFont 复用 fonts.DefaultProseStack 作为西文前置的默认正文排版字体栈。
const ProseFont = fonts.DefaultProseStack

// MonoFont 是代码块使用的等宽字体栈。
const MonoFont = "Cascadia Code, JetBrains Mono, Consolas, monospace"

// TransparentEditorColor 是一个非零结构体但 Alpha=0 的透明色哨兵。
// mygo 的 editor.Theme.resolve() 会把零值 ui.Color{}（即 ui.Transparent）回填为默认不透明背景色，
// 使用 R=1, A=0 可跳过回填同时在 paint.go (ct.Background.A > 0) 中不绘制任何底色，实现卡片内真正无缝透明。
var TransparentEditorColor = ui.Color{R: 1, G: 0, B: 0, A: 0}

// BuildNoteEditorTheme builds a transparent editor theme matching note reading mode so headings never flash blue.
func BuildNoteEditorTheme(spec themes.Spec, t *ui.Theme) *editor.Theme {
	codeCol := spec.TokInline
	if codeCol.A == 0 {
		codeCol = t.Accent
	}
	ct := buildSubEditorTheme(spec, t, t.Text, t.Accent, codeCol, t.Accent)
	ct.Tokens[editor.TokenHeading] = editor.TokenStyle{Color: t.Text, Bold: true}
	ct.Tokens[editor.TokenStrong] = editor.TokenStyle{Color: t.Text, Bold: true}
	ct.Tokens[editor.TokenEmphasis] = editor.TokenStyle{Color: t.Text, Italic: true}
	ct.Tokens[editor.TokenCode] = editor.TokenStyle{Color: codeCol}
	ct.Tokens[editor.TokenLink] = editor.TokenStyle{Color: t.Accent}
	return ct
}

// SkipNonEditableBlockVertical jumps over display math blocks, horizontal rules, and (when skipImages is true)
// standalone image lines on Up/Down so the caret never gets stuck inside hidden markup or falls back to source.
func SkipNonEditableBlockVertical(ed *editor.State, down bool, skipImages bool) (handled, modified bool) {
	if ed == nil || ed.Buffer == nil {
		return false, false
	}
	sels := ed.Selections()
	if len(sels) != 1 || sels[0].Start() != sels[0].End() {
		return false, false
	}
	b := ed.Buffer
	lineInFencedCode := func(target int) bool {
		if target < 0 || target >= b.LineCount() {
			return false
		}
		var marker byte
		var count int
		inFence := false
		for i := 0; i <= target; i++ {
			trimmed := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
			if !inFence {
				if m, cnt, _, ok := FencePrefix(trimmed); ok {
					if i == target {
						return true
					}
					inFence = true
					marker = m
					count = cnt
				}
			} else {
				if i == target {
					return true
				}
				if IsClosingFence(trimmed, marker, count) {
					inFence = false
				}
			}
		}
		return inFence
	}
	nonEditableSpanAt := func(ln int) (int, int, bool) {
		if lineInFencedCode(ln) {
			return 0, 0, false
		}
		if first, last, ok := DisplayMathSpanAt(b, ln); ok {
			return first, last, true
		}
		if skipImages {
			if horizontalRuleAtCompact(b, ln) {
				return ln, ln, true
			}
			if _, imgLast, ok := detectImageRangeWithContext(b, ln, false, ui.Start, false); ok {
				return ln, imgLast, true
			}
		} else if HorizontalRuleAt(b, ln) {
			return ln, ln, true
		}
		return 0, 0, false
	}
	head := sels[0].Head
	pos := b.Pos(head)
	curLine := pos.Line
	_, _, curNonEditable := nonEditableSpanAt(curLine)
	lineRaw := strings.TrimRight(b.Line(curLine), "\r")
	lineStart := b.Offset(editor.Pos{Line: curLine, Col: 0})
	lineEnd := lineStart + len(lineRaw)

	if down {
		if !curNonEditable {
			if rCur, ok1 := ed.Rect(head); ok1 {
				if rEnd, ok2 := ed.Rect(lineEnd); ok2 && rCur.Y+rCur.H*0.5 < rEnd.Y {
					return false, false
				}
			}
		}
		var jumpAfter int
		if _, mLast, ok := nonEditableSpanAt(curLine); ok {
			jumpAfter = mLast + 1
		} else if curLine+1 < b.LineCount() {
			if _, mLast, ok := nonEditableSpanAt(curLine + 1); ok {
				jumpAfter = mLast + 1
			} else {
				return false, false
			}
		} else {
			return false, false
		}
		for jumpAfter < b.LineCount() {
			if _, mLast, ok := nonEditableSpanAt(jumpAfter); ok {
				jumpAfter = mLast + 1
				continue
			}
			break
		}
		if jumpAfter >= b.LineCount() {
			b.Edit(editor.Edit{Start: b.Len(), End: b.Len(), Text: "\n"})
			ed.Select(b.Len(), b.Len())
			return true, true
		}
		targetRaw := strings.TrimRight(b.Line(jumpAfter), "\r")
		col := mapRuneColumn(lineRaw, pos.Col, targetRaw)
		targetOff := b.Offset(editor.Pos{Line: jumpAfter, Col: col})
		ed.Select(targetOff, targetOff)
		return true, false
	}

	if !curNonEditable {
		if rCur, ok1 := ed.Rect(head); ok1 {
			if rStart, ok2 := ed.Rect(lineStart); ok2 && rCur.Y > rStart.Y+2 {
				return false, false
			}
		}
	}
	var jumpBefore int
	if mFirst, _, ok := nonEditableSpanAt(curLine); ok {
		jumpBefore = mFirst - 1
	} else if curLine-1 >= 0 {
		if mFirst, _, ok := nonEditableSpanAt(curLine - 1); ok {
			jumpBefore = mFirst - 1
		} else {
			return false, false
		}
	} else {
		return false, false
	}
	for jumpBefore >= 0 {
		if mFirst, _, ok := nonEditableSpanAt(jumpBefore); ok {
			jumpBefore = mFirst - 1
			continue
		}
		break
	}
	if jumpBefore < 0 {
		return false, false
	}
	targetRaw := strings.TrimRight(b.Line(jumpBefore), "\r")
	col := mapRuneColumn(lineRaw, pos.Col, targetRaw)
	targetOff := b.Offset(editor.Pos{Line: jumpBefore, Col: col})
	ed.Select(targetOff, targetOff)
	return true, false
}

func mapRuneColumn(srcLine string, srcByteCol int, dstLine string) int {
	if srcByteCol <= 0 || dstLine == "" {
		return 0
	}
	if srcByteCol > len(srcLine) {
		srcByteCol = len(srcLine)
	}
	targetRune := utf8.RuneCountInString(srcLine[:srcByteCol])
	runeIdx := 0
	for byteIdx := range dstLine {
		if runeIdx == targetRune {
			return byteIdx
		}
		runeIdx++
	}
	return len(dstLine)
}

// buildSubEditorTheme 为嵌入卡片内的子编辑器构建主题（真正透明背景 + 贴合当前文档配色的行内语法高亮）。
func buildSubEditorTheme(spec themes.Spec, t *ui.Theme, textCol, cursorCol, codeCol, linkCol ui.Color) *editor.Theme {
	var ct editor.Theme
	if spec.Text.A > 0 {
		ct = *themes.BuildEditorTheme(spec, t)
	} else {
		ct = *editor.DefaultTheme(t)
	}
	ct.Background = TransparentEditorColor
	ct.ActiveLine = TransparentEditorColor
	if textCol.A > 0 {
		ct.Text = textCol
		ct.Tokens[editor.TokenStrong] = editor.TokenStyle{Color: textCol, Bold: true}
		ct.Tokens[editor.TokenEmphasis] = editor.TokenStyle{Color: textCol, Italic: true}
	}
	if cursorCol.A > 0 {
		ct.Cursor = cursorCol
	}
	if codeCol.A > 0 {
		ct.Tokens[editor.TokenCode] = editor.TokenStyle{Color: codeCol}
	}
	if linkCol.A > 0 {
		ct.Tokens[editor.TokenLink] = editor.TokenStyle{Color: linkCol}
	}
	return &ct
}

var (
	reHeading     = regexp.MustCompile(`^(#{1,6}) `)
	reTask        = regexp.MustCompile(`^(\s*[-*+] )(\[[ xX]\])`)
	reBullet      = regexp.MustCompile(`^(\s*)([-*+]) `)
	reOrderedList = regexp.MustCompile(`^\s*\d+[.)] `)
	reQuote       = regexp.MustCompile(`^(\s*)(>+) ?`)
	reHR          = regexp.MustCompile(`^\s*(?:---+|___+|\*\*\*+)\s*$`)
	reBareURL     = regexp.MustCompile(`https?://[^\s<>]+`)
)

// FindMatch 描述 Ctrl+F 文档内查找命中的主缓冲区字节区间，供代码块、表格、引用/提示卡片与数学公式同步高亮。
type FindMatch struct {
	Start  int
	End    int
	Active bool
}

// Options 控制即时渲染的基础排版、主题与交互回调参数。
type Options struct {
	FontFamily          string            // 正文排版字体（留空使用默认 ProseFont）
	BaseFontSize        float32           // 正文基准字号
	ViewportWidth       float32           // 编辑纸面当前可用像素宽度（用于图片自适应与放大上限）
	TopSpacerHeight     float32           // 顶部液态玻璃留白高度（滚动后内容自然滑入玻璃之下）
	BottomSpacerHeight  float32           // 底部留白高度（打字机模式下让文档末行也能滚动至视口中央）
	CompactBlankLines   bool              // 缩小正文空行的显示高度，保留可点击的编辑区域
	DecimalListNumbers  bool              // 按父项路径显示有序子列表编号
	ShowLineNumbers     bool              // 是否显示左侧行号槽（显示行号时不压缩空行高度，避免行号基线重叠）
	GlassEffect         bool              // 是否为浮动菜单与读数胶囊启用液态玻璃材质
	SubEditor           bool              // 是否为引用/提示/折叠块内部子编辑器（跳过块级卡片替换，保持内嵌文本直接可编辑）
	InlineOnly          bool              // 仅执行行内词元级即时渲染（用于表格单元格子编辑器，避免把 #/- 误解析为标题/列表）
	CompactNote         bool              // 批注卡片内统一单编辑器即时渲染（无嵌套子编辑器、标题无下划线、图片永不退回源码）
	SuppressReveal      bool              // 指针拖拽划选期间抑制所有行与行内标记展开
	BaseDir             string            // 当前文档所在目录，用于解析相对路径本地图片
	ThemeSpec           themes.Spec       // 当前主题配色（驱动代码卡片等配色）
	EditorTheme         *editor.Theme     // 语法着色主题
	UIState             *InteractiveState // 持久化交互块状态（表格 / 代码块 / Mermaid / Notion 公式浮层）
	OnModify            func()            // 交互修改 Buffer 后的回调
	OnCopyText          func(string)      // 点击复制按钮时的回调
	OnOpenLink          func(string)      // 点击或 Ctrl+点击链接（文档内锚点 / 本地文件 / 外部网址）时的跳转回调
	OnAssetLoaded       func()            // 远程图片异步下载完成后的 UI 刷新回调
	OnOpenLightbox      func(src ui.ImageSource, title string, width, height int)
	BottomFooterText    func() string
	OnClickBottomFooter func()

	// 论文阅读高亮与块级批注（段落高亮 + 数学公式/代码块评价注释，支持一键隐藏）
	ShowAnnotations    bool                                                      // 是否显示高亮与注释入口（关闭时一键彻底隐藏）
	Annotations        []annotations.Note                                        // 当前文档的全部高亮与批注列表
	ActiveAnnotationID string                                                    // 当前聚焦查看/编辑的批注 ID
	OnAnnotateBlock    func(kind annotations.TargetKind, line int, quote string) // 点击公式/代码块评论按钮时的回调
	OnSelectAnnotation func(noteID string)                                       // 点击已存在批注徽章时的回调

	// 文档内查找高亮（Ctrl+F / Ctrl+H）：同步透传至代码块、表格、引用/Alert 与公式块内部高亮显示
	FindMatches []FindMatch
}

// Decorations 是一次即时渲染计算的 GPU 装饰结果。
type Decorations struct {
	Replacements    []editor.Replacement
	Blocks          []editor.Block
	LineStyles      []editor.LineStyle
	TextBackgrounds []editor.TextBackground
}

// Compute 根据当前编辑器缓冲区和精确光标偏移，计算词元级即时渲染装饰。
func Compute(st *editor.State, opts Options) Decorations {
	if st == nil || st.Buffer == nil {
		return Decorations{}
	}
	b := st.Buffer
	if opts.UIState != nil {
		// 先同步块锚点行号迁移，确保下方所有交互块读取到的 TableLayouts / CodeSessions / MathLine 均为最新行号
		opts.UIState.ReconcileBuffer(b)
	}
	baseSize := opts.BaseFontSize
	if baseSize <= 0 {
		baseSize = 15
	}
	fontFamily := strings.TrimSpace(opts.FontFamily)
	if fontFamily == "" {
		fontFamily = ProseFont
	}

	var sels []editor.Selection
	var carets map[int]bool
	if !opts.SuppressReveal && (opts.UIState == nil || !opts.UIState.HasActiveSubEditor()) {
		sels = st.Selections()
		carets = activeCaretLines(st)
	}
	fnDefs := scanFootnoteDefs(b)
	var out Decorations

	// 论文高亮与块级注释索引（ShowAnnotations 为 false 时一键彻底隐藏，不注入任何高亮或评论按钮）
	var blockNotesByLine map[int][]annotations.Note
	var lineHasTextAnn map[int]bool
	if opts.ShowAnnotations && !opts.CompactNote && len(opts.Annotations) > 0 {
		bufLen := b.Len()
		blockNotesByLine = make(map[int][]annotations.Note, len(opts.Annotations))
		lineHasTextAnn = make(map[int]bool, len(opts.Annotations))
		for _, n := range opts.Annotations {
			if n.Kind == annotations.TargetText {
				sOff, eOff := n.StartOffset, n.EndOffset
				if sOff < 0 {
					sOff = 0
				}
				if eOff > bufLen {
					eOff = bufLen
				}
				if eOff > sOff {
					if annotations.NormalizeStyle(n.Style) == annotations.StyleHighlight {
						out.TextBackgrounds = append(out.TextBackgrounds, editor.TextBackground{
							Start: sOff,
							End:   eOff,
							Color: HighlightBgColor(n.Color, opts.ThemeSpec.Dark, n.ID == opts.ActiveAnnotationID),
						})
					}
					fromLn := b.Pos(sOff).Line
					toLn := b.Pos(eOff - 1).Line
					for ln := fromLn; ln <= toLn; ln++ {
						lineHasTextAnn[ln] = true
					}
				}
			} else {
				blockNotesByLine[n.Line] = append(blockNotesByLine[n.Line], n)
			}
		}
	}
	blockAnnFor := func(line int) blockAnnotationCtx {
		if !opts.ShowAnnotations || opts.CompactNote {
			return blockAnnotationCtx{}
		}
		return blockAnnotationCtx{
			enabled:    true,
			notes:      blockNotesByLine[line],
			activeID:   opts.ActiveAnnotationID,
			onAnnotate: opts.OnAnnotateBlock,
			onSelect:   opts.OnSelectAnnotation,
		}
	}

	// 辅助函数：截取与字节区间 [lo, hi] 相交的 Ctrl+F 查找高亮，并转为相对于 base 的局部偏移
	appendCompactEOFBlock := func(blk editor.Block, first, last int) {
		if opts.CompactNote && last == b.LineCount()-1 {
			if first == last {
				blk.Above = true
			}
			out.LineStyles = append(out.LineStyles, editor.LineStyle{
				Line:       last,
				Font:       ui.Font{Family: fontFamily, Size: 1},
				LineHeight: 1.0,
			})
		}
		out.Blocks = append(out.Blocks, blk)
	}
	findMatchesInRange := func(lo, hi, base int) []FindMatch {
		if len(opts.FindMatches) == 0 || hi <= lo {
			return nil
		}
		var hits []FindMatch
		for _, m := range opts.FindMatches {
			if m.End <= lo || m.Start >= hi {
				continue
			}
			s := max(m.Start, lo) - base
			e := min(m.End, hi) - base
			if e > s {
				hits = append(hits, FindMatch{Start: s, End: e, Active: m.Active})
			}
		}
		return hits
	}

	// 顶部安全留白块：静止在文档顶部时不遮挡正文，向上滚动后文档内容顺滑穿过顶部液态玻璃/高斯模糊层
	if !opts.InlineOnly && opts.TopSpacerHeight > 0 && b.LineCount() > 0 {
		h := opts.TopSpacerHeight
		out.Blocks = append(out.Blocks, editor.Block{
			Line:   0,
			Above:  true,
			Height: h,
			Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
				e.Height(h)
			},
		})
	}

	var alignStack []htmlContainerFrame
	lists := mdlist.Counter{TabWidth: st.TabSize}

	for i := 0; i < b.LineCount(); i++ {
		// 0. 文档顶部 YAML Frontmatter（--- ... ---）：折叠为 Notion 风格属性胶囊卡片，绝不当成两条分割线渲染
		if i == 0 && !opts.InlineOnly && !opts.CompactNote {
			if fields, fmLast, ok := ParseFrontmatter(b); ok {
				if !rangeHasCaret(carets, 0, fmLast) {
					startOff, endOff := linesByteRange(b, 0, fmLast)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					out.Blocks = append(out.Blocks, frontmatterBlock(st, fmLast, fields, baseSize, opts.ThemeSpec, opts.UIState))
				} else {
					for ln := 0; ln <= fmLast; ln++ {
						out.LineStyles = append(out.LineStyles, editor.LineStyle{
							Line:       ln,
							Font:       ui.Font{Family: MonoFont, Size: baseSize * 0.86},
							LineHeight: 1.52,
						})
					}
				}
				i = fmLast
				continue
			}
		}

		line := b.Line(i)
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		var item mdlist.Item
		if !opts.InlineOnly {
			item = lists.Next(line)
		}

		// 1. 围栏代码块（``` 或 ~~~）—— Mermaid 自动渲染为原生 GPU 矢量图表，其余渲染为 Typedown 极简圆角代码卡片
		if !opts.SubEditor && !opts.InlineOnly && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			lang, last, closed := fencedCodeEnd(b, i)
			if closed {
				startOff, endOff := linesByteRange(b, i, last)
				out.Replacements = append(out.Replacements, editor.Replacement{
					Start: startOff,
					End:   endOff,
				})
				if !opts.CompactNote && strings.EqualFold(strings.TrimSpace(lang), "mermaid") {
					out.Blocks = append(out.Blocks, mermaidBlockWidget(
						st, i, last, baseSize,
						opts.ThemeSpec, opts.EditorTheme, opts.UIState,
						opts.OnModify, opts.OnCopyText, blockAnnFor(i),
					))
				} else {
					var codeFinds []FindMatch
					if i+1 < last {
						bodyStart := b.Offset(editor.Pos{Line: i + 1, Col: 0})
						bodyEnd := b.Offset(editor.Pos{Line: last, Col: 0})
						codeFinds = findMatchesInRange(bodyStart, bodyEnd, bodyStart)
					}
					appendCompactEOFBlock(codeBlockWidget(
						st, i, last, lang, baseSize,
						opts.ThemeSpec, opts.EditorTheme, opts.UIState,
						opts.OnModify, opts.OnCopyText, blockAnnFor(i), codeFinds, opts.CompactNote,
					), i, last)
				}
			} else {
				for ln := i; ln <= last; ln++ {
					sz := baseSize * 0.88
					if ln == i {
						sz = baseSize * 0.84
					}
					out.LineStyles = append(out.LineStyles, editor.LineStyle{
						Line:       ln,
						Font:       ui.Font{Family: MonoFont, Size: sz},
						LineHeight: 1.58,
					})
				}
			}
			i = last
			continue
		}

		// 1.2 HTML 注释块 <!-- ... -->：光标不在其内时整块隐藏，光标进入时以淡雅等宽样式展示源码（且绝不渲染注释内的标题/图片）
		if !opts.InlineOnly && !opts.CompactNote {
			if last, ok := detectHTMLCommentRange(b, i); ok {
				if !rangeHasCaret(carets, i, last) {
					startOff, endOff := linesByteRange(b, i, last)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
				} else {
					for ln := i; ln <= last; ln++ {
						out.LineStyles = append(out.LineStyles, editor.LineStyle{
							Line:       ln,
							Font:       ui.Font{Family: MonoFont, Size: baseSize * 0.86},
							LineHeight: 1.50,
						})
					}
				}
				i = last
				continue
			}

			// 1.3 HTML 对齐容器起止标签（<div align="center"> / <center> / <p align="right"> / </div> 等）
			if tag, al, hasAl, okOpen := detectHTMLContainerOpen(trimmed); okOpen {
				alignStack = append(alignStack, htmlContainerFrame{tag: tag, align: al, hasAlign: hasAl})
				if !carets[i] {
					startOff, endOff := linesByteRange(b, i, i)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
				}
				continue
			}
			if tag, okClose := detectHTMLContainerClose(trimmed); okClose {
				alignStack = popHTMLContainer(alignStack, tag)
				if !carets[i] {
					startOff, endOff := linesByteRange(b, i, i)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
				}
				continue
			}

			// 1.4 独立行 HTML <br />：光标未触碰时隐藏标签本身；若相邻为空行或连续 <br /> 则保留适度垂直留白
			if isHTMLBRLine(trimmed) && !carets[i] {
				startOff, endOff := linesByteRange(b, i, i)
				out.Replacements = append(out.Replacements, editor.Replacement{
					Start: startOff,
					End:   endOff,
				})
				prevBlank := i == 0 || strings.TrimSpace(strings.TrimRight(b.Line(i-1), "\r")) == "" || isHTMLBRLine(strings.TrimSpace(b.Line(i-1)))
				nextBlank := i+1 >= b.LineCount() || strings.TrimSpace(strings.TrimRight(b.Line(i+1), "\r")) == "" || isHTMLBRLine(strings.TrimSpace(b.Line(i+1)))
				if prevBlank || nextBlank {
					out.Blocks = append(out.Blocks, htmlSpacerBlock(i, max(float32(8), baseSize*0.6)))
				}
				continue
			}
		}

		activeAlign, hasContainerAlign := activeHTMLAlign(alignStack)

		// 1.5 空行在光标进入、退出和拖选时保持同一高度。首尾行留给输入，
		// 代码围栏已在上面整块处理。行号需要完整的正文行高。
		if opts.CompactBlankLines && !opts.ShowLineNumbers && !opts.CompactNote && !opts.SubEditor && !opts.InlineOnly &&
			trimmed == "" && i > 0 && i+1 < b.LineCount() {
			out.LineStyles = append(out.LineStyles, editor.LineStyle{
				Line:       i,
				Font:       ui.Font{Family: fontFamily, Size: max(float32(10), baseSize*0.85)},
				LineHeight: 1,
			})
			continue
		}
		// 批注卡片内仍按阅读态的 6px 间距对齐。
		if opts.CompactNote && !opts.ShowLineNumbers && trimmed == "" && !carets[i] {
			prevTrim := ""
			if i > 0 {
				prevTrim = strings.TrimSpace(strings.TrimRight(b.Line(i-1), "\r"))
			}
			nextTrim := ""
			if i+1 < b.LineCount() {
				nextTrim = strings.TrimSpace(strings.TrimRight(b.Line(i+1), "\r"))
			}
			if prevTrim != "" || nextTrim != "" {
				out.LineStyles = append(out.LineStyles, editor.LineStyle{
					Line:       i,
					Font:       ui.Font{Family: fontFamily, Size: 6.0},
					LineHeight: 1.0,
				})
			}
			continue
		}

		// 2. 块级数学公式（$$ ... $$）—— 始终保持 Notion 风格公式卡片渲染，不因光标移动退回 Markdown 源码；
		// 点击卡片弹出下方浮层编辑，点击文档其他区域自动保存并退出编辑态。
		if !opts.SubEditor && !opts.InlineOnly {
			if expr, last, ok := displayMathRange(b, i); ok {
				startOff, endOff := linesByteRange(b, i, last)
				out.Replacements = append(out.Replacements, editor.Replacement{
					Start: startOff,
					End:   endOff,
				})
				mathFinds := findMatchesInRange(startOff, endOff, startOff)
				appendCompactEOFBlock(mathBlockWidget(st, i, expr, baseSize, opts.UIState, opts.OnModify, opts.OnCopyText, blockAnnFor(i), mathFinds, opts.CompactNote), i, last)
				i = last
				continue
			}

			// 2.5 HTML 块级组件：<details> 折叠块 / <table> 表格 / <pre> 代码块 / <blockquote> 引用 / <ul><ol> 列表
			// <details>、<blockquote > 遵循「原地编辑、永不退回源码」原则：点击正文直接在卡片内部修改。
			if !opts.CompactNote {
				if detSpec, last, ok := detectHTMLDetailsRange(b, i); ok {
					startOff, endOff := linesByteRange(b, i, last)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					detFinds := findMatchesInRange(startOff, endOff, 0)
					out.Blocks = append(out.Blocks, htmlDetailsBlock(st, i, last, detSpec, fontFamily, baseSize, opts.ThemeSpec, opts.UIState, opts.OnModify, opts.OnCopyText, opts.OnOpenLink, detFinds))
					i = last
					continue
				}
				if tblSpec, last, ok := detectHTMLTableRange(b, i); ok && !rangeHasCaret(carets, i, last) {
					startOff, endOff := linesByteRange(b, i, last)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					tblFinds := findMatchesInRange(startOff, endOff, 0)
					out.Blocks = append(out.Blocks, htmlTableBlock(st, i, last, tblSpec, fontFamily, baseSize, opts.ThemeSpec, opts.UIState, opts.BaseDir, opts.OnOpenLink, opts.OnAssetLoaded, tblFinds))
					i = last
					continue
				}
				if preLang, preCode, last, ok := detectHTMLPreRange(b, i); ok && !rangeHasCaret(carets, i, last) {
					startOff, endOff := linesByteRange(b, i, last)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					out.Blocks = append(out.Blocks, htmlPreBlock(st, i, preLang, preCode, baseSize, opts.UIState, opts.OnCopyText))
					i = last
					continue
				}
				if bqItems, last, ok := detectHTMLBlockquoteRange(b, i); ok {
					startOff, endOff := linesByteRange(b, i, last)
					bqFinds := findMatchesInRange(startOff, endOff, 0)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					out.Blocks = append(out.Blocks, blockquoteBlock(st, i, last, bqItems, fontFamily, baseSize, opts.ThemeSpec, opts.UIState, opts.OnModify, opts.OnCopyText, opts.OnOpenLink, bqFinds))
					i = last
					continue
				}
				if ordered, listItems, last, ok := detectHTMLListRange(b, i); ok && !rangeHasCaret(carets, i, last) {
					startOff, endOff := linesByteRange(b, i, last)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					out.Blocks = append(out.Blocks, htmlListBlock(st, i, last, ordered, listItems, fontFamily, baseSize, opts.ThemeSpec, opts.UIState, opts.OnOpenLink))
					i = last
					continue
				}
			}
		}

		start := b.Offset(editor.Pos{Line: i})

		// 4. Notion 风格可视化 GFM 表格（始终保持可视化表格渲染与原地编辑，绝不因光标触碰或退出单元格退回原始 Markdown）
		if !opts.SubEditor && !opts.InlineOnly && strings.HasPrefix(trimmed, "|") && i+1 < b.LineCount() && isTableDelimiter(b.Line(i+1)) {
			last := i + 1
			for last+1 < b.LineCount() && strings.HasPrefix(strings.TrimSpace(b.Line(last+1)), "|") {
				last++
			}
			startOff, endOff := linesByteRange(b, i, last)
			tableFinds := findMatchesInRange(startOff, endOff, 0)
			out.Replacements = append(out.Replacements, editor.Replacement{
				Start: startOff,
				End:   endOff,
			})
			if opts.CompactNote {
				appendCompactEOFBlock(compactNoteTableBlock(st, i, last, fontFamily, baseSize, opts.ThemeSpec, opts.UIState, opts.OnModify, opts.OnOpenLink), i, last)
			} else {
				appendCompactEOFBlock(tableBlock(st, i, last, fontFamily, baseSize, opts.ThemeSpec, opts.GlassEffect, opts.UIState, opts.OnModify, opts.OnOpenLink, tableFinds), i, last)
			}
			i = last
			continue
		}

		// 4.5 连续多行/长折行引用块（> ...）：
		//   - GitHub Alerts（> [!NOTE]/[!TIP]/[!IMPORTANT]/[!WARNING]/[!CAUTION]）与普通引用块始终保持可视化卡片渲染并在内部原地编辑，绝不退回 Markdown 源码。
		if !opts.SubEditor && !opts.InlineOnly && !opts.CompactNote {
			if items, last, ok := blockquoteRange(b, i); ok {
				startOff, endOff := linesByteRange(b, i, last)
				bqFinds := findMatchesInRange(startOff, endOff, 0)
				out.Replacements = append(out.Replacements, editor.Replacement{
					Start: startOff,
					End:   endOff,
				})
				out.Blocks = append(out.Blocks, blockquoteBlock(st, i, last, items, fontFamily, baseSize, opts.ThemeSpec, opts.UIState, opts.OnModify, opts.OnCopyText, opts.OnOpenLink, bqFinds))
				i = last
				continue
			}
		}

		if !opts.InlineOnly {
			// 4.8 并排图片与连续状态徽章行（如 README 顶部多枚 shields.io 徽章横向自动折行排版）
			if !opts.CompactNote {
				if badgeSpecs, badgeAlign, last, ok := detectBadgeRowRange(b, i, activeAlign, hasContainerAlign); ok && !rangeHasCaret(carets, i, last) {
					startOff, endOff := linesByteRange(b, i, last)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					out.Blocks = append(out.Blocks, badgeRowBlock(st, i, last, badgeSpecs, badgeAlign, opts.BaseDir, opts.UIState, opts.OnOpenLink, opts.OnAssetLoaded))
					i = last
					continue
				}
			}

			// 5. 独立图片（支持 Markdown、<picture> 与单/多行 HTML <img>）
			if imgSpec, last, ok := detectImageRangeWithContext(b, i, opts.ThemeSpec.Dark, activeAlign, hasContainerAlign); ok {
				if opts.CompactNote {
					startOff, endOff := linesByteRange(b, i, last)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					appendCompactEOFBlock(compactNoteImageBlock(st, i, imgSpec, opts.BaseDir, opts.UIState, opts.OnAssetLoaded, opts.OnOpenLightbox), i, last)
				} else {
					if !rangeHasCaret(carets, i, last) {
						startOff, endOff := linesByteRange(b, i, last)
						out.Replacements = append(out.Replacements, editor.Replacement{
							Start: startOff,
							End:   endOff,
						})
					}
					out.Blocks = append(out.Blocks, imageBlock(st, i, last, imgSpec, opts.BaseDir, opts.ViewportWidth, opts.UIState, opts.OnModify, opts.OnOpenLink, opts.OnAssetLoaded))
				}
				i = last
				continue
			}

			// 6. 分隔线 --- / *** / ___ / <hr />（始终保持渲染为细线块，永不因点击或光标落入退回源码；仅源码模式 Ctrl+/ 可见源码）
			if !opts.SubEditor && (reHR.MatchString(line) || isHTMLHRLine(trimmed)) {
				startOff, endOff := linesByteRange(b, i, i)
				out.Replacements = append(out.Replacements, editor.Replacement{
					Start: startOff,
					End:   endOff,
				})
				appendCompactEOFBlock(hrBlock(st, i, opts.OnModify), i, i)
				continue
			}
		}

		mathSpans := findInlineMathSpans(line)
		inlineSpans := findInlineFormatSpans(line, mathSpans)
		var codeBounds [][2]int
		for _, sp := range inlineSpans {
			if sp.isCode {
				codeBounds = append(codeBounds, [2]int{sp.openStart, sp.closeEnd})
			}
		}

		if !opts.InlineOnly {
			// 6.2 HTML 标题行 <h1>..<h6>
			if !opts.CompactNote {
				if lvl, hAl, hasHAl, hInner, hOpenS, hOpenE, hCloseS, hCloseE, okH := detectHTMLHeadingLine(line); okH {
					resolvedAlign := activeAlign
					resolvedHasAlign := hasContainerAlign
					if hasHAl {
						resolvedAlign = hAl
						resolvedHasAlign = true
					}
					if !carets[i] && !lineHasTextAnn[i] && ((resolvedHasAlign && resolvedAlign != ui.Start) || lineHasStyledInlineHTML(hInner, nil, nil)) {
						startOff, endOff := linesByteRange(b, i, i)
						out.Replacements = append(out.Replacements, editor.Replacement{
							Start: startOff,
							End:   endOff,
						})
						lineFinds := findMatchesInRange(startOff, endOff, start+hOpenE)
						out.Blocks = append(out.Blocks, alignedHeadingBlock(st, i, lvl, hInner, resolvedAlign, fontFamily, baseSize, opts.ThemeSpec, opts.OnOpenLink, lineFinds, opts.SubEditor))
						continue
					}
					out.LineStyles = append(out.LineStyles, headingStyle(i, lvl, baseSize, fontFamily))
					if !opts.SubEditor && i > 0 {
						if _, _, _, topGap := headingMetrics(lvl, baseSize); topGap > 0 {
							out.Blocks = append(out.Blocks, headingTopSpacerBlock(i, topGap))
						}
					}
					if !caretTouchesRange(sels, start+hOpenS, start+hOpenE) {
						out.Replacements = append(out.Replacements, editor.Replacement{Start: start + hOpenS, End: start + hOpenE})
					}
					if !caretTouchesRange(sels, start+hCloseS, start+hCloseE) {
						out.Replacements = append(out.Replacements, editor.Replacement{Start: start + hCloseS, End: start + hCloseE})
					}
				}
			}

			// 6.4 对齐容器内或含行内富 HTML 的 Markdown 标题（如 <div align="center"> 内的 # mdMygo）
			if !opts.CompactNote {
				if m := reHeading.FindStringSubmatchIndex(line); m != nil && !carets[i] && !lineHasTextAnn[i] {
					if (hasContainerAlign && activeAlign != ui.Start) || lineHasStyledInlineHTML(line, mathSpans, codeBounds) {
						level := m[3] - m[2]
						titleText := strings.TrimSpace(line[m[1]:])
						startOff, endOff := linesByteRange(b, i, i)
						out.Replacements = append(out.Replacements, editor.Replacement{
							Start: startOff,
							End:   endOff,
						})
						lineFinds := findMatchesInRange(startOff, endOff, start+m[1])
						out.Blocks = append(out.Blocks, alignedHeadingBlock(st, i, level, titleText, activeAlign, fontFamily, baseSize, opts.ThemeSpec, opts.OnOpenLink, lineFinds, opts.SubEditor))
						continue
					}
				}
			}

			// 6.5 普通 Markdown 标题行样式
			if m := reHeading.FindStringSubmatchIndex(line); m != nil {
				level := m[3] - m[2]
				if opts.CompactNote {
					out.LineStyles = append(out.LineStyles, noteHeadingStyle(i, level, baseSize, fontFamily))
				} else {
					out.LineStyles = append(out.LineStyles, headingStyle(i, level, baseSize, fontFamily))
					if !opts.SubEditor && i > 0 {
						if _, _, _, topGap := headingMetrics(level, baseSize); topGap > 0 {
							out.Blocks = append(out.Blocks, headingTopSpacerBlock(i, topGap))
						}
					}
				}
			}

			// 6.6 单行 HTML 文本容器（<p align="center">...</p> / <center>...</center> / <figcaption>...</figcaption>）
			if !opts.CompactNote {
				if tag, cAl, hasCAl, cInner, okSC := detectSingleLineHTMLContainer(trimmed); okSC && !carets[i] && !lineHasTextAnn[i] {
					resolvedAlign := activeAlign
					if hasCAl {
						resolvedAlign = cAl
					} else if tag == "figcaption" {
						resolvedAlign = ui.Center
					}
					startOff, endOff := linesByteRange(b, i, i)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					innerIdx := strings.Index(line, cInner)
					findBase := start
					if innerIdx >= 0 {
						findBase = start + innerIdx
					}
					lineFinds := findMatchesInRange(startOff, endOff, findBase)
					out.Blocks = append(out.Blocks, alignedTextBlock(st, i, cInner, resolvedAlign, tag == "figcaption", "", 0, fontFamily, baseSize, opts.ThemeSpec, opts.OnOpenLink, lineFinds))
					continue
				}
			}

			// 6.8 对齐容器内的普通段落，或含行内富 HTML 样式/实体的文本行（<kbd>/<mark>/<u>/<sup>/<sub>/<span style="color:...">/<a href>/<br />/&copy;）
			if !opts.CompactNote && !carets[i] && !lineHasTextAnn[i] && trimmed != "" && !reTask.MatchString(line) && !reQuote.MatchString(line) {
				hasSpecialMD := len(findWikiLinks(line)) > 0 || len(findFootnoteRefs(line)) > 0
				useRichHTML := (hasContainerAlign && activeAlign != ui.Start) || (!hasSpecialMD && lineHasStyledInlineHTML(line, mathSpans, codeBounds))
				if useRichHTML {
					bodyText := strings.TrimRight(line, "\r")
					bodyCol := 0
					prefixBullet := ""
					indentPx := float32(0)
					if item.Marker != "" {
						indentPx = float32(mdlist.Columns(item.Indent, st.TabSize)) * baseSize * 0.27
						prefixBullet = lists.Label(opts.DecimalListNumbers)
						bodyCol = item.End() + 1
						bodyText = bodyText[bodyCol:]
					}
					startOff, endOff := linesByteRange(b, i, i)
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: startOff,
						End:   endOff,
					})
					lineFinds := findMatchesInRange(startOff, endOff, start+bodyCol)
					out.Blocks = append(out.Blocks, alignedTextBlock(st, i, bodyText, activeAlign, false, prefixBullet, indentPx, fontFamily, baseSize, opts.ThemeSpec, opts.OnOpenLink, lineFinds))
					continue
				}
			}

			// ==================== 词元级精准行内即时渲染 ====================
			// 即使光标在当前行，也只展开光标真正触碰的那个 Markdown 语法单元，
			// 同一行的其余符号（•、**粗体**、`行内代码`、链接、行内公式）全部保持优美渲染！

			// 7. 隐藏标题 "# "（仅光标触碰前缀时展开）
			if m := reHeading.FindStringIndex(line); m != nil {
				if !caretTouchesRange(sels, start, start+m[1]) {
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: start,
						End:   start + m[1],
					})
				}
			}

			// 8. 任务复选框 / 无序圆点 / 引用竖线
			//    当用户刚敲完 "- " / "> "（光标位于空格之后）立刻即时渲染为 "• " / "▎"，
			//    仅当光标回到前缀标记内部（空格之前）时才展开原始标记以便修改。
			if m := reTask.FindStringSubmatchIndex(line); m != nil {
				if !caretTouchesRange(sels, start+m[0], start+m[5]-1) {
					out.Replacements = append(out.Replacements, taskCheckbox(st, start+len(item.Indent), start+m[5], opts.OnModify))
				}
			} else if item.Marker != "" {
				from, to := start+len(item.Indent), start+item.End()
				label := lists.Label(opts.DecimalListNumbers)
				// 撤销或点到编号两端时保持显示，只有进入数字内部才允许直接改原始序号。
				reveal := caretTouchesRange(sels, from, to)
				if item.Ordered() {
					reveal = caretTouchesRange(sels, from+1, to-1)
				}
				if label != item.Marker && !reveal {
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: from,
						End:   to,
						Text:  label,
					})
				}
			} else if m := reQuote.FindStringSubmatchIndex(line); m != nil {
				if !caretTouchesRange(sels, start+m[0], start+m[5]) {
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: start + m[4],
						End:   start + m[5],
						Text:  "▎",
					})
				}
			}
		}

		mdLinkBounds := markdownLinkExcludeBounds(line, mathSpans)
		htmlExclude := make([][2]int, 0, len(mathSpans)+len(codeBounds)+len(mdLinkBounds))
		htmlExclude = append(htmlExclude, mathSpans...)
		htmlExclude = append(htmlExclude, codeBounds...)
		htmlExclude = append(htmlExclude, mdLinkBounds...)
		htmlSpans := findInlineHTMLSpans(line, htmlExclude)
		var htmlCodeBounds [][2]int
		for _, hs := range htmlSpans {
			if hs.isCode && hs.openEnd < hs.closeStart {
				htmlCodeBounds = append(htmlCodeBounds, [2]int{hs.openEnd, hs.closeStart})
			}
		}

		// 9. 行内数学公式 $...$（仅光标触碰该公式区间时展开）
		for _, ms := range mathSpans {
			if overlapsAny(ms[0], ms[1], htmlCodeBounds) || caretTouchesRange(sels, start+ms[0], start+ms[1]) {
				continue
			}
			formatted := mathfmt.FormatInline(line[ms[0]+1 : ms[1]-1])
			if formatted != "" {
				repl := editor.Replacement{
					Start: start + ms[0],
					End:   start + ms[1],
					Text:  formatted,
				}
				if col, ok := enclosingTextColor(line, htmlSpans, ms[0], ms[1]); ok {
					repl.Color = col
				}
				out.Replacements = append(out.Replacements, repl)
			}
		}

		// 10. 支持任意嵌套的行内强调 / 删除线 / 行内代码标记隐藏（如 **`one`**、***粗斜体***、~~**删除加粗**~~、**含 `code` 文本**）
		//     仅光标触碰对应语法单元时展开该单元标记；同时为行内代码区间附加淡雅底纹，使 **`one`** 同时保留加粗与行内代码双重样式！
		inlineCodeBg := opts.ThemeSpec.InlineCodeBg
		if inlineCodeBg.A == 0 {
			inlineCodeBg = opts.ThemeSpec.TokInline.Alpha(0.11)
		}
		if inlineCodeBg.A == 0 {
			inlineCodeBg = ui.RGBA(128, 128, 140, 0.14)
		}
		var inlineHidden [][2]int
		for _, sp := range inlineSpans {
			if overlapsAny(sp.openStart, sp.closeEnd, htmlCodeBounds) {
				continue
			}
			if sp.isCode && sp.openEnd < sp.closeStart {
				out.TextBackgrounds = append(out.TextBackgrounds, editor.TextBackground{
					Start: start + sp.openEnd,
					End:   start + sp.closeStart,
					Color: inlineCodeBg,
				})
			}
			if caretTouchesRange(sels, start+sp.openStart, start+sp.closeEnd) {
				continue
			}
			inlineHidden = append(inlineHidden, [2]int{sp.openStart, sp.openEnd}, [2]int{sp.closeStart, sp.closeEnd})
			out.Replacements = append(out.Replacements,
				editor.Replacement{Start: start + sp.openStart, End: start + sp.openEnd},
				editor.Replacement{Start: start + sp.closeStart, End: start + sp.closeEnd},
			)
		}

		// 11. 链接 [label](url) 隐藏括号与目标地址（支持含成对括号的维基百科 URL 与本地文件名），
		//     并在末尾呈现精致可点击跳转微图标（同时支持 Ctrl+点击链接任意位置跳转）
		for _, lk := range findMarkdownLinks(line) {
			if lk.isImage || overlapsAny(lk.start, lk.end, mathSpans) || overlapsAny(lk.start, lk.end, htmlCodeBounds) {
				continue
			}
			if caretTouchesRange(sels, start+lk.start, start+lk.end) {
				continue
			}
			inlineHidden = append(inlineHidden, [2]int{lk.openStart, lk.openEnd}, [2]int{lk.tailStart, lk.tailEnd})
			out.Replacements = append(out.Replacements,
				editor.Replacement{Start: start + lk.openStart, End: start + lk.openEnd},
			)
			if lk.target != "" && opts.OnOpenLink != nil {
				out.Replacements = append(out.Replacements, linkJumpChip(start+lk.tailStart, start+lk.tailEnd, lk.target, opts.OnOpenLink))
			} else {
				out.Replacements = append(out.Replacements, editor.Replacement{Start: start + lk.tailStart, End: start + lk.tailEnd})
			}
		}

		// 12. 双向链接 [[WikiLink]] / [[Target|Alias]]：隐藏双括号与别名源路径，呈现淡色高亮与可点击跳转图标
		wikiTint := opts.ThemeSpec.Accent.Alpha(0.10)
		if wikiTint.A == 0 {
			wikiTint = ui.RGBA(37, 99, 235, 0.10)
		}
		for _, wl := range findWikiLinks(line) {
			if overlapsAny(wl.start, wl.end, mathSpans) || overlapsAny(wl.start, wl.end, codeBounds) || overlapsAny(wl.start, wl.end, htmlCodeBounds) {
				continue
			}
			if caretTouchesRange(sels, start+wl.start, start+wl.end) {
				continue
			}
			inlineHidden = append(inlineHidden, [2]int{wl.start, wl.openEnd}, [2]int{wl.tailStart, wl.end})
			if wl.openEnd < wl.tailStart {
				out.TextBackgrounds = append(out.TextBackgrounds, editor.TextBackground{
					Start: start + wl.openEnd,
					End:   start + wl.tailStart,
					Color: wikiTint,
				})
			}
			out.Replacements = append(out.Replacements,
				editor.Replacement{Start: start + wl.start, End: start + wl.openEnd},
			)
			if opts.OnOpenLink != nil {
				out.Replacements = append(out.Replacements, wikiLinkChip(start+wl.tailStart, start+wl.end, wl.target, opts.OnOpenLink))
			} else {
				out.Replacements = append(out.Replacements, editor.Replacement{Start: start + wl.tailStart, End: start + wl.end})
			}
		}

		// 13. 脚注引用 [^1]：渲染为可点击上标胶囊，点击弹出注文预览卡片并支持一键跳转定义行
		for _, fn := range findFootnoteRefs(line) {
			if overlapsAny(fn.start, fn.end, mathSpans) || overlapsAny(fn.start, fn.end, codeBounds) || overlapsAny(fn.start, fn.end, htmlCodeBounds) {
				continue
			}
			if caretTouchesRange(sels, start+fn.start, start+fn.end) {
				continue
			}
			def, hasDef := fnDefs[fn.id]
			inlineHidden = append(inlineHidden, [2]int{fn.start, fn.end})
			out.Replacements = append(out.Replacements, footnoteBadge(start+fn.start, start+fn.end, fn.id, def, hasDef, i, opts.UIState))
		}

		// 14. 词元级行内 HTML 标签与实体（当光标落在该行或存在批注高亮时，仅展开光标触碰的 HTML 标签）
		commentExclude := append(htmlExclude, htmlCodeBounds...)
		for _, cm := range findInlineHTMLComments(line, commentExclude) {
			if !caretTouchesRange(sels, start+cm[0], start+cm[1]) {
				out.Replacements = append(out.Replacements, editor.Replacement{Start: start + cm[0], End: start + cm[1]})
			}
		}
		markBg := ui.RGBA(250, 204, 21, 0.34)
		kbdBg := ui.RGBA(128, 128, 140, 0.14)
		if opts.ThemeSpec.Dark {
			markBg = ui.RGBA(250, 204, 21, 0.28)
			kbdBg = ui.RGBA(255, 255, 255, 0.12)
		}
		handledEntity := make([]bool, len(htmlSpans))
		coloredByInline := make([]bool, len(htmlSpans))
		remaining := maxInlineColorRunes
		for idx, hs := range htmlSpans {
			if hs.openEnd < hs.closeStart {
				if color, ok := inlineTextColor(line[hs.start:hs.openEnd], line[hs.openEnd:hs.closeStart], &remaining); ok {
					coloredByInline[idx] = true
					appendInlineColoredReplacements(&out.Replacements, line, start, hs, color, htmlSpans, idx, handledEntity, sels, inlineHidden)
				}
				switch {
				case hs.isCode:
					enclosingColored := false
					for p := 0; p < idx; p++ {
						if coloredByInline[p] && htmlSpans[p].openEnd <= hs.start && hs.end <= htmlSpans[p].closeStart {
							enclosingColored = true
							break
						}
					}
					if !enclosingColored {
						if col, ok := enclosingTextColor(line, htmlSpans, hs.start, hs.end); ok {
							if n := utf8.RuneCountInString(line[hs.openEnd:hs.closeStart]); remaining-n >= 0 {
								remaining -= n
								appendInlineColoredReplacements(&out.Replacements, line, start, hs, col, htmlSpans, idx, handledEntity, sels, inlineHidden)
							}
						}
					}
					out.TextBackgrounds = append(out.TextBackgrounds, editor.TextBackground{
						Start: start + hs.openEnd,
						End:   start + hs.closeStart,
						Color: inlineCodeBg,
					})
				case hs.isKbd:
					out.TextBackgrounds = append(out.TextBackgrounds, editor.TextBackground{
						Start: start + hs.openEnd,
						End:   start + hs.closeStart,
						Color: kbdBg,
					})
				case hs.isMark:
					out.TextBackgrounds = append(out.TextBackgrounds, editor.TextBackground{
						Start: start + hs.openEnd,
						End:   start + hs.closeStart,
						Color: markBg,
					})
				}
			}
			if caretTouchesRange(sels, start+hs.start, start+hs.end) {
				continue
			}
			if hs.isBR {
				replText := ""
				if strings.TrimSpace(line[hs.end:]) != "" && strings.TrimSpace(line[:hs.start]) != "" {
					replText = " "
				}
				out.Replacements = append(out.Replacements, editor.Replacement{
					Start: start + hs.start,
					End:   start + hs.end,
					Text:  replText,
				})
				continue
			}
			if hs.tag == "entity" {
				if handledEntity[idx] {
					continue
				}
				out.Replacements = append(out.Replacements, editor.Replacement{
					Start: start + hs.start,
					End:   start + hs.end,
					Text:  hs.entityText,
				})
				continue
			}
			if hs.openEnd > hs.start && hs.end > hs.closeStart {
				out.Replacements = append(out.Replacements, editor.Replacement{
					Start: start + hs.start,
					End:   start + hs.openEnd,
				})
				if hs.tag == "a" && hs.href != "" && opts.OnOpenLink != nil {
					out.Replacements = append(out.Replacements, linkJumpChip(start+hs.closeStart, start+hs.end, hs.href, opts.OnOpenLink))
				} else {
					out.Replacements = append(out.Replacements, editor.Replacement{
						Start: start + hs.closeStart,
						End:   start + hs.end,
					})
				}
			}
		}
	}

	if !opts.InlineOnly && opts.BottomSpacerHeight > 0 && b.LineCount() > 0 {
		bh := opts.BottomSpacerHeight
		footerTextFn := opts.BottomFooterText
		onFooterClick := opts.OnClickBottomFooter
		lastLine := b.LineCount() - 1
		if footerTextFn != nil {
			const footerH = float32(48)
			fh := min(footerH, bh)
			out.Blocks = append(out.Blocks, editor.Block{
				Line:        lastLine,
				Above:       false,
				Height:      fh,
				Interactive: true,
				Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
					e.FillWidth().Height(fh)
					label := footerTextFn()
					if label == "" {
						return
					}
					t := c.Theme()
					e.Children(func() {
						ui.Column(c).FillWidth().Padding(22, 0, 0, 0).Children(func() {
							ui.Row(c).FillWidth().Justify(ui.End).AlignItems(ui.Center).Children(func() {
								btn := ui.Row(c.Key("doc-end-stats")).Role(ui.RoleButton).KeepFocus().Shrink(0).
									Label(i18n.T("点击查看详细字数与段落统计", "Click for detailed word and paragraph stats")).
									Padding(3, 8).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
								textCol := t.TextMuted.Alpha(0.70)
								if btn.Hovered() {
									btn.Background(t.Border.Alpha(0.28))
									textCol = t.TextMuted
								}
								btn.Children(func() {
									ui.Text(c, label).FontSize(12).FontFeatures("tnum").TextColor(textCol).SingleLine()
								})
								if btn.Clicked() && onFooterClick != nil {
									onFooterClick()
								}
							})
						})
					})
				},
			})
			if rem := bh - fh; rem > 0 {
				out.Blocks = append(out.Blocks, editor.Block{
					Line:   lastLine,
					Above:  false,
					Height: rem,
					Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
						e.Height(rem)
					},
				})
			}
		} else {
			out.Blocks = append(out.Blocks, editor.Block{
				Line:   lastLine,
				Above:  false,
				Height: bh,
				Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
					e.Height(bh)
				},
			})
		}
	}

	return out
}

func hasActiveFindMatch(ms []FindMatch) bool {
	for _, m := range ms {
		if m.Active {
			return true
		}
	}
	return false
}

// caretTouchesRange 仅当存在折叠光标落入或紧贴字节区间 [start, end] 时返回 true；非空划选保持渲染态不展开。
func caretTouchesRange(sels []editor.Selection, start, end int) bool {
	for _, s := range sels {
		lo, hi := s.Start(), s.End()
		if lo != hi {
			continue
		}
		if lo <= end && lo >= start {
			return true
		}
	}
	return false
}

func linesByteRange(b *editor.Buffer, first, last int) (int, int) {
	startOff := b.Offset(editor.Pos{Line: first, Col: 0})
	if last+1 < b.LineCount() {
		return startOff, b.Offset(editor.Pos{Line: last + 1, Col: 0})
	}
	return startOff, b.Len()
}

func rangeHasCaret(carets map[int]bool, first, last int) bool {
	for ln := first; ln <= last; ln++ {
		if carets[ln] {
			return true
		}
	}
	return false
}

func findInlineMathSpans(line string) [][2]int {
	var spans [][2]int
	inCode := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '`' {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		if ch == '\\' {
			i++
			continue
		}
		if ch != '$' {
			continue
		}
		if i+1 < len(line) && line[i+1] == '$' {
			i++
			continue
		}
		if i+1 >= len(line) || line[i+1] == ' ' || line[i+1] == '\t' {
			continue
		}
		end := -1
		for j := i + 1; j < len(line); j++ {
			if line[j] == '\\' {
				j++
				continue
			}
			if line[j] == '`' {
				break
			}
			if line[j] == '$' {
				if line[j-1] != ' ' && line[j-1] != '\t' && !(j+1 < len(line) && line[j+1] >= '0' && line[j+1] <= '9') {
					end = j + 1
				}
				break
			}
		}
		if end > i+2 {
			inner := line[i+1 : end-1]
			if !isLikelyCurrencyPair(inner) {
				spans = append(spans, [2]int{i, end})
			}
			i = end - 1
		}
	}
	return spans
}

func isLikelyCurrencyPair(inner string) bool {
	if len(inner) > 48 && !strings.ContainsAny(inner, `\^_+-=<>*/()`) {
		return true
	}
	return false
}

func overlapsAny(start, end int, spans [][2]int) bool {
	for _, sp := range spans {
		if start < sp[1] && end > sp[0] {
			return true
		}
	}
	return false
}

type inlineFormatSpan struct {
	openStart  int
	openEnd    int
	closeStart int
	closeEnd   int
	isCode     bool
}

// findInlineFormatSpans 扫描一行内的所有行内代码、加粗、斜体与删除线标记，完整支持任意嵌套组合
// （如 **`one`**、*`code`*、***粗斜体***、~~**删除加粗**~~、**含 `a` 与 `b` 的加粗**）。
func findInlineFormatSpans(line string, mathSpans [][2]int) []inlineFormatSpan {
	n := len(line)
	var spans []inlineFormatSpan
	var codeSpans [][2]int

	spanEndAt := func(pos int, list [][2]int) int {
		for _, sp := range list {
			if pos >= sp[0] && pos < sp[1] {
				return sp[1]
			}
		}
		return -1
	}

	// 1. 先提取全部行内代码片段（代码内部不解析 * / _ / ~ 强调符号）
	for i := 0; i < n; {
		if end := spanEndAt(i, mathSpans); end > i {
			i = end
			continue
		}
		if line[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if line[i] != '`' {
			i++
			continue
		}
		run := 1
		for i+run < n && line[i+run] == '`' {
			run++
		}
		if run > 2 {
			i += run
			continue
		}
		closeIdx := -1
		for j := i + run; j < n; {
			if line[j] != '`' {
				j++
				continue
			}
			cRun := 1
			for j+cRun < n && line[j+cRun] == '`' {
				cRun++
			}
			if cRun == run {
				closeIdx = j
				break
			}
			j += cRun
		}
		if closeIdx > i+run && !overlapsAny(i, closeIdx+run, mathSpans) {
			spans = append(spans, inlineFormatSpan{
				openStart:  i,
				openEnd:    i + run,
				closeStart: closeIdx,
				closeEnd:   closeIdx + run,
				isCode:     true,
			})
			codeSpans = append(codeSpans, [2]int{i, closeIdx + run})
			i = closeIdx + run
			continue
		}
		i += run
	}

	// 2. 再用栈匹配可嵌套的强调 / 加粗 / 删除线（跳过数学公式与行内代码内部，允许外层包裹行内代码）
	type delimOpen struct {
		ch    byte
		pos   int
		count int
	}
	var stack []delimOpen

	isWordASCII := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
	}

	for i := 0; i < n; {
		if end := spanEndAt(i, mathSpans); end > i {
			i = end
			continue
		}
		if end := spanEndAt(i, codeSpans); end > i {
			i = end
			continue
		}
		if line[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		ch := line[i]
		if ch != '*' && ch != '_' && ch != '~' {
			i++
			continue
		}
		run := 1
		for i+run < n && line[i+run] == ch {
			run++
		}
		if ch == '~' && run != 2 {
			i += run
			continue
		}
		if run > 3 {
			i += run
			continue
		}

		var prevB, nextB byte
		if i > 0 {
			prevB = line[i-1]
		}
		if i+run < n {
			nextB = line[i+run]
		}
		prevSpace := prevB == 0 || prevB == ' ' || prevB == '\t'
		nextSpace := nextB == 0 || nextB == ' ' || nextB == '\t'

		canOpen := !nextSpace
		canClose := !prevSpace
		if ch == '_' {
			if isWordASCII(prevB) {
				canOpen = false
			}
			if isWordASCII(nextB) {
				canClose = false
			}
		}

		curPos := i
		rem := run
		if canClose {
			for rem > 0 {
				matchIdx := -1
				for k := len(stack) - 1; k >= 0; k-- {
					if stack[k].ch != ch {
						continue
					}
					if ch == '~' && (stack[k].count != 2 || rem != 2) {
						continue
					}
					matchIdx = k
					break
				}
				if matchIdx < 0 {
					break
				}
				op := &stack[matchIdx]
				m := min(op.count, rem)
				contentStart := op.pos + op.count
				if curPos <= contentStart {
					break
				}
				spans = append(spans, inlineFormatSpan{
					openStart:  contentStart - m,
					openEnd:    contentStart,
					closeStart: curPos,
					closeEnd:   curPos + m,
					isCode:     false,
				})
				op.count -= m
				if op.count == 0 {
					stack = stack[:matchIdx]
				} else {
					stack = stack[:matchIdx+1]
				}
				curPos += m
				rem -= m
			}
		}
		if rem > 0 && canOpen {
			stack = append(stack, delimOpen{ch: ch, pos: curPos, count: rem})
		}
		i += run
	}

	return spans
}

func activeCaretLines(st *editor.State) map[int]bool {
	b := st.Buffer
	carets := make(map[int]bool, 4)
	for _, sel := range st.Selections() {
		if sel.Start() != sel.End() {
			continue
		}
		carets[b.Pos(sel.Start()).Line] = true
	}
	return carets
}

func headingMetrics(level int, baseSize float32) (fontSize float32, weight int, lineHeight float32, topGap float32) {
	switch level {
	case 1:
		return baseSize * 1.75, 700, 1.25, 18
	case 2:
		return baseSize * 1.38, 700, 1.30, 14
	case 3:
		return baseSize * 1.18, 600, 1.35, 10
	case 4:
		return baseSize * 1.06, 600, 1.40, 8
	case 5, 6:
		return baseSize * 1.00, 600, 1.45, 6
	default:
		return baseSize, 600, 1.45, 0
	}
}

func headingStyle(line, level int, baseSize float32, fontFamily string) editor.LineStyle {
	fontSize, weight, lineHeight, _ := headingMetrics(level, baseSize)
	return editor.LineStyle{
		Line: line,
		Font: ui.Font{
			Family: fontFamily,
			Size:   fontSize,
			Weight: weight,
		},
		LineHeight: lineHeight,
	}
}

func noteHeadingSize(level int, baseSize float32) float32 {
	if level == 1 {
		return baseSize + 2.5
	}
	if level == 2 {
		return baseSize + 1.5
	}
	return baseSize + 0.6
}

func noteHeadingStyle(line, level int, baseSize float32, fontFamily string) editor.LineStyle {
	hSz := noteHeadingSize(level, baseSize)
	_, mul := RoundedLineMetrics(hSz, 1.45)
	return editor.LineStyle{
		Line: line,
		Font: ui.Font{
			Family: fontFamily,
			Size:   hSz,
			Weight: 700,
		},
		LineHeight: mul,
	}
}

func headingTopSpacerBlock(line int, height float32) editor.Block {
	return editor.Block{
		Line:   line,
		Above:  true,
		Height: height,
		Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
			e.Height(height)
		},
	}
}

func isTableDelimiter(line string) bool {
	s := strings.TrimSpace(strings.TrimRight(line, "\r"))
	if !strings.HasPrefix(s, "|") {
		return false
	}
	s = strings.Trim(s, "|")
	parts := strings.Split(s, "|")
	if len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		c := strings.TrimSpace(p)
		c = strings.Trim(c, ":")
		if len(c) < 1 || strings.Trim(c, "-") != "" {
			return false
		}
	}
	return true
}

func taskCheckbox(st *editor.State, start, end int, onModify func()) editor.Replacement {
	seg := st.Buffer.Slice(start, end)
	done := strings.Contains(seg, "[x]") || strings.Contains(seg, "[X]")
	label := i18n.T("未完成任务", "Unchecked Task")
	icon := icons.CheckBoxUnchecked
	if done {
		label = i18n.T("已完成任务", "Completed Task")
		icon = icons.CheckBoxChecked
	}
	return editor.Replacement{
		Start:       start,
		End:         end,
		Interactive: true,
		Label:       label,
		Width:       22,
		Content: func(c *ui.Context, e ui.Element, r editor.Replacement) {
			t := c.Theme()
			color := t.TextMuted
			if done {
				color = t.Accent
			}
			e.Center().Children(func() {
				btn := ui.Button(c, "").KeepFocus().Padding(0).Background(ui.Transparent).
					Border(0, ui.Transparent).TextColor(color).Children(func() {
					ui.Icon(c, icon).FontSize(15)
				})
				if btn.Clicked() {
					cur := st.Buffer.Slice(r.Start, r.End)
					var next string
					if strings.Contains(cur, "[x]") || strings.Contains(cur, "[X]") {
						next = strings.Replace(strings.Replace(cur, "[x]", "[ ]", 1), "[X]", "[ ]", 1)
					} else {
						next = strings.Replace(cur, "[ ]", "[x]", 1)
					}
					st.Buffer.Edit(editor.Edit{Start: r.Start, End: r.End, Text: next})
					if onModify != nil {
						onModify()
					}
				}
			})
		},
	}
}

func isHorizontalRuleLine(line string) bool {
	raw := strings.TrimRight(line, "\r")
	trimmed := strings.TrimSpace(raw)
	return reHR.MatchString(raw) || isHTMLHRLine(trimmed)
}

// horizontalRuleAtCompact matches CompactNote mode, excluding only fenced code and display math blocks.
func horizontalRuleAtCompact(b *editor.Buffer, targetLine int) bool {
	if b == nil || targetLine < 0 || targetLine >= b.LineCount() {
		return false
	}
	for i := 0; i <= targetLine && i < b.LineCount(); i++ {
		trimmed := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if _, _, _, isFence := FencePrefix(trimmed); isFence {
			if _, endLine, closed := fencedCodeEnd(b, i); closed {
				if targetLine <= endLine {
					return false
				}
				i = endLine
				continue
			}
		}
		if _, mEnd, ok := displayMathRange(b, i); ok {
			if targetLine <= mEnd {
				return false
			}
			i = mEnd
			continue
		}
		if i == targetLine {
			return isHorizontalRuleLine(b.Line(i))
		}
	}
	return false
}

// HorizontalRuleAt 报告缓冲区第 targetLine 行是否为顶层 Markdown/HTML 水平分隔线
// （自动排除 YAML Frontmatter、围栏代码块、HTML 注释、公式块、HTML 折叠/预格式化块内部）。
func HorizontalRuleAt(b *editor.Buffer, targetLine int) bool {
	if b == nil || targetLine < 0 || targetLine >= b.LineCount() {
		return false
	}
	for i := 0; i <= targetLine && i < b.LineCount(); i++ {
		if i == 0 {
			if _, fmLast, ok := ParseFrontmatter(b); ok {
				if targetLine <= fmLast {
					return false
				}
				i = fmLast
				continue
			}
		}
		raw := b.Line(i)
		trimmed := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if _, _, _, isFence := FencePrefix(trimmed); isFence {
			if _, endLine, closed := fencedCodeEnd(b, i); closed {
				if targetLine <= endLine {
					return false
				}
				i = endLine
				continue
			}
		}
		if last, ok := detectHTMLCommentRange(b, i); ok {
			if targetLine <= last {
				return false
			}
			i = last
			continue
		}
		if _, mEnd, ok := displayMathRange(b, i); ok {
			if targetLine <= mEnd {
				return false
			}
			i = mEnd
			continue
		}
		if _, detLast, ok := detectHTMLDetailsRange(b, i); ok {
			if targetLine <= detLast {
				return false
			}
			i = detLast
			continue
		}
		if _, _, preLast, ok := detectHTMLPreRange(b, i); ok {
			if targetLine <= preLast {
				return false
			}
			i = preLast
			continue
		}
		if _, tblLast, ok := detectHTMLTableRange(b, i); ok {
			if targetLine <= tblLast {
				return false
			}
			i = tblLast
			continue
		}
		if _, bqLast, ok := detectHTMLBlockquoteRange(b, i); ok {
			if targetLine <= bqLast {
				return false
			}
			i = bqLast
			continue
		}
		if _, _, lstLast, ok := detectHTMLListRange(b, i); ok {
			if targetLine <= lstLast {
				return false
			}
			i = lstLast
			continue
		}
		if i == targetLine {
			return isHorizontalRuleLine(raw)
		}
	}
	return false
}

// ReplacedBlockSpanAt reports whether line sits inside an always-visual replaced block matching Compute's precedence.
func ReplacedBlockSpanAt(b *editor.Buffer, line int) (first, last int, ok bool) {
	if b == nil || line < 0 || line >= b.LineCount() {
		return 0, 0, false
	}
	for i := 0; i < b.LineCount() && i <= line; i++ {
		if i == 0 {
			if _, fmLast, okFM := ParseFrontmatter(b); okFM {
				i = fmLast
				continue
			}
		}
		raw := b.Line(i)
		trimmed := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			_, fLast, closed := fencedCodeEnd(b, i)
			if closed && line <= fLast {
				return i, fLast, true
			}
			i = fLast
			continue
		}
		if cLast, okC := detectHTMLCommentRange(b, i); okC {
			i = cLast
			continue
		}
		if _, mLast, okM := displayMathRange(b, i); okM {
			if line <= mLast {
				return i, mLast, true
			}
			i = mLast
			continue
		}
		if _, dLast, okD := detectHTMLDetailsRange(b, i); okD {
			if line <= dLast {
				return i, dLast, true
			}
			i = dLast
			continue
		}
		if _, tblLast, okT := detectHTMLTableRange(b, i); okT {
			i = tblLast
			continue
		}
		if _, _, preLast, okP := detectHTMLPreRange(b, i); okP {
			i = preLast
			continue
		}
		if _, bqLast, okHBQ := detectHTMLBlockquoteRange(b, i); okHBQ {
			if line <= bqLast {
				return i, bqLast, true
			}
			i = bqLast
			continue
		}
		if _, _, lstLast, okL := detectHTMLListRange(b, i); okL {
			i = lstLast
			continue
		}
		if strings.HasPrefix(trimmed, "|") && i+1 < b.LineCount() && isTableDelimiter(b.Line(i+1)) {
			tLast := i + 1
			for tLast+1 < b.LineCount() && strings.HasPrefix(strings.TrimSpace(b.Line(tLast+1)), "|") {
				tLast++
			}
			if line <= tLast {
				return i, tLast, true
			}
			i = tLast
			continue
		}
		if _, bqLast, okBQ := blockquoteRange(b, i); okBQ {
			if line <= bqLast {
				return i, bqLast, true
			}
			i = bqLast
			continue
		}
		if _, _, badgeLast, okB := detectBadgeRowRange(b, i, ui.Start, false); okB {
			i = badgeLast
			continue
		}
		if _, imgLast, okI := detectImageRangeWithContext(b, i, false, ui.Start, false); okI {
			i = imgLast
			continue
		}
		if (reHR.MatchString(raw) || isHTMLHRLine(trimmed)) && i == line {
			return i, i, true
		}
	}
	return 0, 0, false
}

// DeleteHorizontalRuleLine 删除指定行上的分隔线（--- / *** / ___ / <hr />），
// 并保持紧邻文档结构与光标位置干净可用。
func DeleteHorizontalRuleLine(st *editor.State, line int, onModify func()) bool {
	if st == nil || st.Buffer == nil || st.ReadOnly || !HorizontalRuleAt(st.Buffer, line) {
		return false
	}
	buf := st.Buffer
	delStart, delEnd := linesByteRange(buf, line, line)
	if line == buf.LineCount()-1 && line > 0 {
		delStart = buf.Offset(editor.Pos{Line: line - 1, Col: len(strings.TrimRight(buf.Line(line-1), "\r"))})
		delEnd = buf.Len()
	}
	buf.Edit(editor.Edit{Start: delStart, End: delEnd, Text: ""})
	caretOff := min(delStart, buf.Len())
	st.Select(caretOff, caretOff)
	if onModify != nil {
		onModify()
	}
	return true
}

func hrBlock(st *editor.State, line int, onModify func()) editor.Block {
	return editor.Block{
		Line:        line,
		Height:      22,
		Interactive: true,
		Label:       i18n.T("分隔线", "Horizontal Rule"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			e.FillWidth().Height(22).Children(func() {
				row := ui.Row(c.Key(fmt.Sprintf("hr-block-%d", blk.Line))).Fill().AlignItems(ui.Center)
				hovered := row.Hovered()
				lineCol := t.Border
				if hovered {
					lineCol = t.TextMuted.Alpha(0.55)
				}
				row.Children(func() {
					ui.Box(c).FillWidth().Height(1).Background(lineCol).Transition(uianim.ColorFade())
					if hovered && st != nil && st.Buffer != nil && !st.ReadOnly {
						delTip := i18n.T("删除分隔线", "Delete horizontal rule")
						btnBg := t.Surface
						if btnBg.A == 0 {
							btnBg = t.Background
						}
						btn := ui.Button(c.Key(fmt.Sprintf("hr-del-%d", blk.Line)), "").KeepFocus().
							Absolute().Right(0).Top(2).Size(18, 18).Padding(0).Center().Radius(4).
							Border(1, t.Border.Alpha(0.65)).Background(btnBg).
							TextColor(t.TextMuted).Cursor(ui.CursorPointer).
							Label(delTip).Tooltip(delTip).Transition(uianim.MicroFade())
						if btn.Hovered() {
							btn.TextColor(t.Danger).Border(1, t.Danger.Alpha(0.55))
						}
						btn.Children(func() {
							ui.Icon(c, icons.BenchoX).FontSize(11)
						})
						if btn.Clicked() {
							DeleteHorizontalRuleLine(st, blk.Line, onModify)
						}
					}
				})
			})
		},
	}
}

func linkJumpChip(start, end int, target string, onOpenLink func(string)) editor.Replacement {
	tip := i18n.T("点击跳转：", "Open link: ") + target
	if strings.HasPrefix(target, "#") {
		tip = i18n.T("跳转到文内标题：", "Jump to heading: ") + strings.TrimPrefix(target, "#")
	}
	return editor.Replacement{
		Start:       start,
		End:         end,
		Interactive: true,
		Label:       tip,
		Width:       18,
		Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
			t := c.Theme()
			e.Center().Children(func() {
				btn := ui.Button(c, "").KeepFocus().Label(tip).Size(16, 16).Padding(0).Radius(4).Center().
					Cursor(ui.CursorPointer).Border(0, ui.Transparent).Background(ui.Transparent).
					TextColor(t.Accent.Alpha(0.75))
				if btn.Hovered() {
					btn.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
				}
				btn.Children(func() {
					ui.Icon(c, icons.ExternalLink).FontSize(11)
				})
				if btn.Clicked() && onOpenLink != nil {
					onOpenLink(target)
				}
			})
		},
	}
}

type mdLinkMatch struct {
	start     int
	end       int
	openStart int
	openEnd   int
	tailStart int
	tailEnd   int
	label     string
	target    string
	isImage   bool
}

// findClosingParen 从 openParenIdx（'('）起查找匹配的闭合 ')'，正确支持 URL 中的成对括号（如 Wikipedia 链接或 文件(v2).md）、
// 转义括号 \) 以及尖括号包裹的 <url>。
func findClosingParen(s string, openParenIdx int) int {
	if openParenIdx < 0 || openParenIdx >= len(s) || s[openParenIdx] != '(' {
		return -1
	}
	depth := 1
	inAngle := false
	for i := openParenIdx + 1; i < len(s); i++ {
		ch := s[i]
		if ch == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if inAngle {
			if ch == '>' {
				inAngle = false
			}
			continue
		}
		if ch == '<' && i == openParenIdx+1 {
			inAngle = true
			continue
		}
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// findMarkdownLinks 扫描单行内的 Markdown 链接 [label](url) 与图片 ![alt](src)，支持含括号的 URL。
func findMarkdownLinks(line string) []mdLinkMatch {
	var out []mdLinkMatch
	n := len(line)
	for i := 0; i < n; {
		if line[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		isImg := false
		openStart := i
		if line[i] == '!' && i+1 < n && line[i+1] == '[' {
			isImg = true
			i++
		} else if line[i] != '[' {
			i++
			continue
		}
		// 扫描到对应的 ']'（支持 label 内部转义 \]）
		brClose := -1
		for j := i + 1; j < n; j++ {
			if line[j] == '\\' && j+1 < n {
				j++
				continue
			}
			if line[j] == '[' {
				break
			}
			if line[j] == ']' {
				brClose = j
				break
			}
		}
		if brClose <= i+1 || brClose+1 >= n || line[brClose+1] != '(' {
			i++
			continue
		}
		parClose := findClosingParen(line, brClose+1)
		if parClose < 0 {
			i++
			continue
		}
		target := strings.TrimSpace(line[brClose+2 : parClose])
		out = append(out, mdLinkMatch{
			start:     openStart,
			end:       parClose + 1,
			openStart: openStart,
			openEnd:   i + 1,
			tailStart: brClose,
			tailEnd:   parClose + 1,
			label:     line[i+1 : brClose],
			target:    target,
			isImage:   isImg,
		})
		i = parClose + 1
	}
	return out
}

// LinkTargetAtOffset 查找缓冲区指定字节偏移处是否位于 Markdown 链接 `[label](url)` 或裸露 `http(s)://...` 网址内。
// 供 Ctrl+点击（Cmd+点击）与 F12 跳转使用。
func LinkTargetAtOffset(b *editor.Buffer, offset int) (string, bool) {
	if b == nil || offset < 0 || offset > b.Len() {
		return "", false
	}
	pos := b.Pos(offset)
	line := strings.TrimRight(b.Line(pos.Line), "\r")
	lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
	col := offset - lineStart
	if col < 0 || col > len(line) {
		return "", false
	}
	for _, lk := range findMarkdownLinks(line) {
		if lk.isImage {
			continue
		}
		if col >= lk.start && col <= lk.end && lk.target != "" {
			return lk.target, true
		}
	}
	for _, wl := range findWikiLinks(line) {
		if col >= wl.start && col <= wl.end && wl.target != "" {
			return "wikilink:" + wl.target, true
		}
	}
	if href, ok := findHTMLAnchorAtCol(line, col); ok {
		return href, true
	}
	for _, m := range reBareURL.FindAllStringIndex(line, -1) {
		if col >= m[0] && col <= m[1] {
			raw := line[m[0]:m[1]]
			raw = trimUnbalancedTrailingURLChars(raw)
			if raw != "" {
				return raw, true
			}
		}
	}
	return "", false
}

func trimUnbalancedTrailingURLChars(u string) string {
	for len(u) > 0 {
		last := u[len(u)-1]
		if strings.ContainsRune(".,;:!?", rune(last)) {
			u = u[:len(u)-1]
			continue
		}
		if last == ')' && strings.Count(u, ")") > strings.Count(u, "(") {
			u = u[:len(u)-1]
			continue
		}
		break
	}
	return u
}
