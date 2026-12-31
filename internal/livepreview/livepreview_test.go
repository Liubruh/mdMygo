package livepreview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/mathfmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestComputeCodeBlockTableMathAndImage(t *testing.T) {
	// 生成一张真实 80x40 PNG 测试图片
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "demo.png")
	img := image.NewRGBA(image.Rect(0, 0, 80, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 80; x++ {
			img.Set(x, y, color.RGBA{R: 37, G: 99, B: 235, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	md := strings.Join([]string{
		"光标停留在此行",
		"",
		"```go",
		"func hello() {",
		"    println(\"hi\")",
		"}",
		"```",
		"",
		"| 名称 | 数值 |",
		"| :--- | ---: |",
		"| A | 100 |",
		"",
		"行内公式：$E = mc^2$ 与 $\\alpha + \\beta$",
		"",
		"$$",
		"\\frac{-b \\pm \\sqrt{b^2 - 4ac}}{2a}",
		"$$",
		"",
		"![测试图片](demo.png)",
		"",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0) // 光标位于第 0 行

	assetReady := make(chan struct{}, 4)
	dec := Compute(st, Options{
		BaseFontSize: 15,
		BaseDir:      tmpDir,
		OnAssetLoaded: func() {
			select {
			case assetReady <- struct{}{}:
			default:
			}
		},
	})

	hasCodeBlock := false
	hasTableBlock := false
	hasMathBlock := false
	hasImageBlock := false
	var firstImageHeight float32
	for _, blk := range dec.Blocks {
		switch {
		case strings.HasPrefix(blk.Label, "代码块"):
			hasCodeBlock = true
		case strings.Contains(blk.Label, "表格"):
			hasTableBlock = true
		case strings.HasPrefix(blk.Label, "数学公式"):
			hasMathBlock = true
		case strings.HasPrefix(blk.Label, "图片"):
			hasImageBlock = true
			firstImageHeight = blk.Height
		}
	}

	if !hasCodeBlock {
		t.Fatalf("expected fenced code block card to be rendered")
	}
	if !hasTableBlock {
		t.Fatalf("expected interactive table block to be rendered")
	}
	if !hasMathBlock {
		t.Fatalf("expected display math block to be rendered")
	}
	if !hasImageBlock {
		t.Fatalf("expected image block to be rendered")
	}

	// 验证行内公式替换已生效
	foundInlineMath := false
	for _, r := range dec.Replacements {
		if strings.Contains(r.Text, "mc²") {
			foundInlineMath = true
		}
	}
	if !foundInlineMath {
		t.Fatalf("expected inline math $E = mc^2$ replacement with mc²")
	}

	// 仅在图片块进入视口后才启动异步解码。
	st.SetReplacements(dec.Replacements)
	st.SetBlocks(dec.Blocks)
	st.SetLineStyles(dec.LineStyles)
	view := ui.NewTester(func(c *ui.Context) { editor.View(c, st).Fill() }, 900, 1600)
	view.Frame()
	view.Frame()
	select {
	case <-assetReady:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for async local image decode callback")
	}

	// 验证异步解码完成后命中缓存且返回真实 80×40 图像（首帧 UI 线程完全零 os.Stat 阻塞）
	_, entry := resolveImageSource("demo.png", tmpDir, nil)
	if entry == nil || entry.src == nil || entry.loading || entry.width != 80 || entry.height != 40 {
		t.Fatalf("expected async-decoded 80x40 image, got %+v", entry)
	}
	decAfter := Compute(st, Options{
		BaseFontSize: 15,
		BaseDir:      tmpDir,
	})
	var secondImageHeight float32
	for _, blk := range decAfter.Blocks {
		if strings.HasPrefix(blk.Label, "图片") {
			secondImageHeight = blk.Height
		}
	}
	if firstImageHeight <= 0 || secondImageHeight <= 0 {
		t.Fatalf("expected positive image heights before (%v) and after (%v) async decode", firstImageHeight, secondImageHeight)
	}
}

func TestBlockReconcileBalancedLinksAndImageResizePreservation(t *testing.T) {
	// 1. 表格/代码块上方插入 3 行后，ReconcileBuffer 必须无损迁移 TableLayouts 与 CodeSessions（且清理已删除块）
	md := "首行\n\n| A | B |\n| :--- | :--- |\n| 1 | 2 |\n\n````markdown\n```go\nfmt.Println()\n```\n````\n"
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	uiState := NewInteractiveState()
	_ = Compute(st, Options{BaseFontSize: 15, UIState: uiState})

	lay := uiState.EnsureTableLayout(2, 2)
	lay.ColWeights[0] = 1.65
	lay.ColWeights[1] = 0.35
	sess := uiState.EnsureCodeSession(6, "markdown", "```go\nfmt.Println()\n```")
	if sess == nil {
		t.Fatalf("expected code session at line 6")
	}

	// 在文档最顶部插入 3 行
	st.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "新增1\n新增2\n新增3\n"})
	_ = Compute(st, Options{BaseFontSize: 15, UIState: uiState})

	if _, oldExists := uiState.TableLayouts[2]; oldExists {
		t.Fatalf("expected old table layout key 2 to be migrated")
	}
	movedLay := uiState.TableLayouts[5]
	if movedLay == nil || movedLay.ColWeights[0] != 1.65 {
		t.Fatalf("expected table layout migrated to line 5 with preserved weights, got %+v", uiState.TableLayouts)
	}
	if _, oldCode := uiState.CodeSessions[6]; oldCode {
		t.Fatalf("expected old code session key 6 to be migrated")
	}
	if uiState.CodeSessions[9] != sess {
		t.Fatalf("expected code session instance migrated to line 9 without re-allocation")
	}

	// 4 反引号外层围栏编辑正文后必须完整保留 ````markdown 与 ````，绝不降级成 3 反引号
	if !syncFencedCodeBody(st.Buffer, 9, "```go\nprintln(42)\n```") {
		t.Fatalf("expected syncFencedCodeBody to succeed for 4-backtick fence")
	}
	if !strings.Contains(st.Buffer.String(), "````markdown\n```go\nprintln(42)\n```\n````") {
		t.Fatalf("expected 4-backtick outer fence preserved verbatim, got:\n%s", st.Buffer.String())
	}

	// 2. 含嵌套括号的维基百科 URL 与本地文件名链接不得在首个 ')' 截断
	linkDoc := "参考 [Go](https://en.wikipedia.org/wiki/Go_(programming_language)) 与 [方案](./设计稿(v2).md)"
	lbuf := editor.NewBuffer(linkDoc)
	goPos := strings.Index(linkDoc, "Go")
	if target, ok := LinkTargetAtOffset(lbuf, goPos); !ok || target != "https://en.wikipedia.org/wiki/Go_(programming_language)" {
		t.Fatalf("expected balanced-paren Wikipedia URL, got ok=%v target=%q", ok, target)
	}
	planPos := strings.Index(linkDoc, "方案")
	if target, ok := LinkTargetAtOffset(lbuf, planPos); !ok || target != "./设计稿(v2).md" {
		t.Fatalf("expected balanced-paren local file link, got ok=%v target=%q", ok, target)
	}

	// 3. 图片拖拽缩放保留外层超链接并清理 style="zoom:...%"
	linkedBuf := editor.NewBuffer(`[![徽章](pic.png)](https://example.com/a_(b))`)
	spec, last, ok := detectImageRange(linkedBuf, 0)
	if !ok || last != 0 || spec.Href != "https://example.com/a_(b)" {
		t.Fatalf("expected linked image spec with Href, got ok=%v spec=%+v", ok, spec)
	}
	writeImageWidthToBuffer(linkedBuf, 0, 0, spec, 320)
	if got := linkedBuf.String(); !strings.Contains(got, `<a href="https://example.com/a_(b)">`) || !strings.Contains(got, `width="320"`) {
		t.Fatalf("expected resized linked image to preserve outer link, got %q", got)
	}

	zoomBuf := editor.NewBuffer(`<img src="pic.png" style="zoom:50%; border-radius:4px;" />`)
	zSpec, _, ok := detectImageRange(zoomBuf, 0)
	if !ok {
		t.Fatalf("expected HTML img with zoom detected")
	}
	writeImageWidthToBuffer(zoomBuf, 0, 0, zSpec, 400)
	gotZoom := zoomBuf.String()
	if strings.Contains(strings.ToLower(gotZoom), "zoom:") || !strings.Contains(gotZoom, `width="400"`) || !strings.Contains(gotZoom, "border-radius:4px") {
		t.Fatalf("expected zoom stripped while keeping width and other styles, got %q", gotZoom)
	}
}

func TestTableInteractiveMutations(t *testing.T) {
	raw := NewTableMarkdown(2, 3)
	lines := strings.Split(raw, "\n")
	td := ParseTable(lines)
	if len(td.Headers) != 3 || len(td.Rows) != 2 {
		t.Fatalf("unexpected initial table: %+v", td)
	}

	td.AddRow()
	if len(td.Rows) != 3 {
		t.Fatalf("expected 3 rows after AddRow, got %d", len(td.Rows))
	}
	td.DeleteRow()
	if len(td.Rows) != 2 {
		t.Fatalf("expected 2 rows after DeleteRow, got %d", len(td.Rows))
	}

	td.AddCol()
	if len(td.Headers) != 4 || len(td.Rows[0]) != 4 {
		t.Fatalf("expected 4 cols after AddCol, got %+v", td)
	}
	td.CycleColAlign(1) // Left -> Center
	td.CycleColAlign(2) // Left -> Center
	td.CycleColAlign(2) // Center -> Right
	formatted := FormatTable(td)
	if !strings.Contains(formatted, ":---:") || !strings.Contains(formatted, "---:") {
		t.Fatalf("expected center and right align delimiters in formatted table:\n%s", formatted)
	}

	td.DeleteCol()
	if len(td.Headers) != 3 {
		t.Fatalf("expected 3 cols after DeleteCol, got %d", len(td.Headers))
	}

	// 验证可以精准删除指定行/列与修改单元格
	td.SetCell(0, 1, "已更新")
	if td.Rows[0][1] != "已更新" {
		t.Fatalf("expected cell updated, got %q", td.Rows[0][1])
	}
	td.DeleteRowAt(0)
	if len(td.Rows) != 1 {
		t.Fatalf("expected 1 row after DeleteRowAt(0), got %d", len(td.Rows))
	}
	td.DeleteRowAt(0)
	if len(td.Rows) != 0 {
		t.Fatalf("expected 0 data rows after deleting last row, got %d", len(td.Rows))
	}

	// 验证表头空列插入、按列排序（数值与字符串）、行列移动、复制行/列、源码对齐格式化及 TableLayout 行列同步
	td2 := ParseTable([]string{
		"| 模块 | 优先级 | 营收 |",
		"| :--- | :---: | ---: |",
		"| zeta | 2 | $900,000 |",
		"| alpha | 10 | $1,240,000 |",
	})
	td2.InsertRowBefore(0)
	td2.SetCell(0, 0, "mid")
	td2.SetCell(0, 1, "3")
	td2.SetCell(0, 2, "$50,000")
	td2.SortByCol(0, true)
	if td2.Rows[0][0] != "alpha" || td2.Rows[1][0] != "mid" || td2.Rows[2][0] != "zeta" {
		t.Fatalf("unexpected sorted rows: %+v", td2.Rows)
	}
	// 验证数值感知排序（10 > 3 > 2 且 $1,240,000 > $900,000 > $50,000）
	td2.SortByCol(1, true)
	if td2.Rows[0][1] != "2" || td2.Rows[1][1] != "3" || td2.Rows[2][1] != "10" {
		t.Fatalf("expected numeric ascending sort on col 1, got %+v", td2.Rows)
	}
	td2.SortByCol(2, false)
	if td2.Rows[0][2] != "$1,240,000" || td2.Rows[1][2] != "$900,000" || td2.Rows[2][2] != "$50,000" {
		t.Fatalf("expected currency descending sort on col 2, got %+v", td2.Rows)
	}

	if !td2.MoveCol(2, 0) || td2.Headers[0] != "营收" {
		t.Fatalf("expected MoveCol(2, 0) to move header 营收 to col 0, got %+v", td2.Headers)
	}
	if !td2.MoveRow(0, 2) || td2.Rows[2][0] != "$1,240,000" {
		t.Fatalf("expected MoveRow(0, 2) to move top row to bottom, got %+v", td2.Rows)
	}
	if !td2.DuplicateRow(1) || len(td2.Rows) != 4 || td2.Rows[2][0] != td2.Rows[1][0] {
		t.Fatalf("expected DuplicateRow(1) to clone row 1 below, got %+v", td2.Rows)
	}
	if colTxt := td2.CopyColText(0); !strings.HasPrefix(colTxt, "营收\n") {
		t.Fatalf("unexpected CopyColText output: %q", colTxt)
	}
	if rowTxt := td2.CopyRowText(0); !strings.Contains(rowTxt, "\t") {
		t.Fatalf("unexpected CopyRowText TSV output: %q", rowTxt)
	}

	td2.InsertColAt(1, "")
	if len(td2.Headers) != 4 || td2.Headers[1] != "" {
		t.Fatalf("expected empty header at inserted col 1, got %+v", td2.Headers)
	}
	aligned := FormatTableAligned(td2)
	if !strings.Contains(aligned, "| alpha |") || !strings.Contains(aligned, ":") {
		t.Fatalf("unexpected aligned markdown:\n%s", aligned)
	}

	lay := &TableLayout{
		ColWeights: []float32{1.5, 0.8},
		ColWidths:  []float32{180, 120},
		RowHeights: map[int]float32{-1: 44, 0: 52, 1: 66},
		TableWidth: 720,
	}
	lay.InsertCol(1)
	if len(lay.ColWeights) != 3 || lay.ColWeights[0] != 1.5 || lay.ColWeights[1] != 1.0 || lay.ColWeights[2] != 0.8 {
		t.Fatalf("unexpected ColWeights after InsertCol: %+v", lay.ColWeights)
	}
	if len(lay.ColWidths) != 3 || lay.ColWidths[0] != 180 || lay.ColWidths[1] != 0 || lay.ColWidths[2] != 120 {
		t.Fatalf("unexpected ColWidths after InsertCol: %+v", lay.ColWidths)
	}
	lay.MoveCol(2, 0)
	if lay.ColWidths[0] != 120 || lay.ColWidths[1] != 180 || lay.ColWidths[2] != 0 {
		t.Fatalf("unexpected ColWidths after MoveCol: %+v", lay.ColWidths)
	}
	lay.DeleteCol(2)
	if len(lay.ColWeights) != 2 || len(lay.ColWidths) != 2 {
		t.Fatalf("unexpected lengths after DeleteCol: weights=%+v widths=%+v", lay.ColWeights, lay.ColWidths)
	}
	lay.InsertRow(1)
	if lay.RowHeights[0] != 52 || lay.RowHeights[2] != 66 || lay.RowHeights[-1] != 44 {
		t.Fatalf("unexpected RowHeights after InsertRow: %+v", lay.RowHeights)
	}
	lay.MoveRow(2, 0)
	if lay.RowHeights[0] != 66 || lay.RowHeights[1] != 52 {
		t.Fatalf("unexpected RowHeights after MoveRow: %+v", lay.RowHeights)
	}
	lay.DuplicateRow(0)
	if lay.RowHeights[0] != 66 || lay.RowHeights[1] != 66 || lay.RowHeights[2] != 52 {
		t.Fatalf("unexpected RowHeights after DuplicateRow: %+v", lay.RowHeights)
	}
	lay.DeleteRow(1)
	if lay.RowHeights[1] != 52 {
		t.Fatalf("unexpected RowHeights after DeleteRow: %+v", lay.RowHeights)
	}
	lay.Reset()
	if lay.TableWidth != 0 || len(lay.RowHeights) != 0 || lay.ColWeights[0] != 1.0 || lay.ColWidths[0] != 0 {
		t.Fatalf("expected TableLayout Reset to clear all custom sizes: %+v", lay)
	}
}

func TestDetectMultilineHTMLImageTag(t *testing.T) {
	md := strings.Join([]string{
		"正文段",
		"",
		`<img title="" src="https://img.blissxy.com/i/2026/11/21/6b0102bf160c6.jpg" alt`,
		`="" data-align="center" style="zoom:25%;">`,
		"",
		"后续段落",
	}, "\n")
	buf := editor.NewBuffer(md)
	spec, last, ok := detectImageRange(buf, 2)
	if !ok {
		t.Fatalf("expected multi-line HTML <img> tag to be detected")
	}
	if last != 3 {
		t.Fatalf("expected multi-line <img> to end at line 3, got %d", last)
	}
	if spec.Src != "https://img.blissxy.com/i/2026/11/21/6b0102bf160c6.jpg" {
		t.Fatalf("unexpected src: %q", spec.Src)
	}
	if spec.ZoomPct != 25 {
		t.Fatalf("expected zoom 25%%, got %v", spec.ZoomPct)
	}
}

func TestTokenLevelInlineRevealOnlyTouchesActiveToken(t *testing.T) {
	line := "- **路径**：`Program\\02_demo\\`"
	st := &editor.State{Buffer: editor.NewBuffer(line)}
	// 把光标放在反引号代码片段内部（"Program" 处）
	codeIdx := strings.Index(line, "Program")
	st.Select(codeIdx, codeIdx)

	dec := Compute(st, Options{BaseFontSize: 15})

	// 1. 行首的 "- " 依然渲染为 "•"
	hasBullet := false
	// 2. "**路径**" 的双星号始终隐藏
	hiddenBoldMarks := 0
	// 3. 光标所在的反引号 "`Program...`" 在即时渲染模式下也始终隐藏（仅 Ctrl+/ 源码模式可见）
	firstTick := strings.Index(line, "`")
	lastTick := strings.LastIndex(line, "`")
	hidOpenTick, hidCloseTick := false, false

	for _, r := range dec.Replacements {
		if r.Text == "•" {
			hasBullet = true
		}
		seg := line[r.Start:r.End]
		if seg == "**" {
			hiddenBoldMarks++
		}
		if r.Start == firstTick && r.End == firstTick+1 {
			hidOpenTick = true
		}
		if r.Start == lastTick && r.End == lastTick+1 {
			hidCloseTick = true
		}
	}

	if !hasBullet {
		t.Fatalf("expected list bullet '-' to stay rendered as '•' while editing inline code")
	}
	if hiddenBoldMarks != 2 {
		t.Fatalf("expected '**路径**' delimiters to stay hidden while editing inline code, got %d hidden", hiddenBoldMarks)
	}
	if !hidOpenTick || !hidCloseTick {
		t.Fatalf("expected inline code backticks to stay hidden in live preview (open=%v close=%v)", hidOpenTick, hidCloseTick)
	}
}

func TestBlankLineSpacing(t *testing.T) {
	md := strings.Join([]string{
		"## 程序 2：特征提取",
		"",
		"- 输入：原始数据",
		"",
		"- 核心逻辑：处理流程",
		"",
		"1. 频域特征",
		"",
		"2. 局部 PAC",
		"",
		"> 引用内容",
		"",
		"后续段落",
	}, "\n")

	blankLines := []int{1, 3, 5, 7, 9, 11}
	st := &editor.State{Buffer: editor.NewBuffer(md)}

	// 标准模式和显示行号时保持原始行高。紧凑模式的行高不随光标位置改变。
	for _, caretOff := range []int{0, st.Buffer.Offset(editor.Pos{Line: 3, Col: 0}), st.Buffer.Offset(editor.Pos{Line: 11, Col: 0})} {
		st.Select(caretOff, caretOff)
		for _, opts := range []Options{{}, {CompactBlankLines: true, ShowLineNumbers: true}, {CompactBlankLines: true}} {
			styles := map[int]editor.LineStyle{}
			for _, ls := range Compute(st, opts).LineStyles {
				styles[ls.Line] = ls
			}
			for _, bl := range blankLines {
				ls, ok := styles[bl]
				if ok != (opts.CompactBlankLines && !opts.ShowLineNumbers) || ok && (ls.Font.Size != 12.75 || ls.LineHeight != 1) {
					t.Fatalf("blank line %d: compact=%v numbers=%v caret=%d, style=%+v", bl, opts.CompactBlankLines, opts.ShowLineNumbers, caretOff, ls)
				}
			}
		}
	}

	// CompactNote 模式下仍须将非光标所在的单空行折叠为 6px，以与批注阅读态保持高度对齐
	st.Select(0, 0)
	decNote := Compute(st, Options{
		BaseFontSize:      13,
		CompactBlankLines: false,
		CompactNote:       true,
	})
	noteStyles := map[int]editor.LineStyle{}
	for _, ls := range decNote.LineStyles {
		noteStyles[ls.Line] = ls
	}
	for _, bl := range blankLines {
		ls, ok := noteStyles[bl]
		if !ok || ls.Font.Size != 6.0 || ls.LineHeight != 1.0 {
			t.Fatalf("expected CompactNote blank line %d to keep 6px alignment (CompactBlankLines=false), got %+v (ok=%v)", bl, ls, ok)
		}
	}
}

func TestCompactBlankLinesStayStableBetweenBlocks(t *testing.T) {
	const src = "正文\n\n```go\nx()\n\ny()\n```\n\n后续\n"
	st := &editor.State{Buffer: editor.NewBuffer(src), Font: ui.Font{Size: 24}, SoftWrap: true, LineHeight: 1.7}
	tester := ui.NewTester(func(c *ui.Context) { editor.View(c, st).Fill() }, 900, 720)
	off := func(line int) int { return st.Buffer.Offset(editor.Pos{Line: line}) }
	var previous ui.Rect
	for _, line := range []int{0, 7, 8} {
		st.Select(off(line), off(line))
		dec := Compute(st, Options{BaseFontSize: 24, CompactBlankLines: true})
		for _, ls := range dec.LineStyles {
			if ls.Line == 4 || ls.Line == 9 {
				t.Fatalf("unexpected style inside code or at EOF: %+v", ls)
			}
		}
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
		tester.Frame()
		tester.Frame()
		gap, ok := st.Rect(off(7))
		next, okNext := st.Rect(off(8))
		if !ok || !okNext || gap.H < 10 || gap.H >= next.H || gap.Y+gap.H > next.Y+0.5 {
			t.Fatalf("expected clickable compact gap before paragraph: gap=%+v next=%+v", gap, next)
		}
		if previous.H != 0 && previous != gap {
			t.Fatalf("moving the cursor shifted the gap: %+v -> %+v", previous, gap)
		}
		previous = gap
	}
	if st.Buffer.String() != src || st.Buffer.CanUndo() {
		t.Fatal("blank line spacing must not edit the document")
	}
}

func TestNestedInlineMarkdownFormats(t *testing.T) {
	md := strings.Join([]string{
		"光标在此行",
		"**`one`** 与 ***粗斜体*** 与 ~~**删除加粗**~~ 与 **前 `code` 后**",
	}, "\n")
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0) // 光标在第 0 行，第 1 行全部嵌套格式均应完整隐藏外层与内层标记

	dec := Compute(st, Options{BaseFontSize: 15})
	line1Start := st.Buffer.Offset(editor.Pos{Line: 1, Col: 0})
	line1 := st.Buffer.Line(1)

	hiddenAt := func(substr string) bool {
		idx := strings.Index(line1, substr)
		if idx < 0 {
			return false
		}
		absStart := line1Start + idx
		absEnd := absStart + len(substr)
		for _, r := range dec.Replacements {
			if r.Start == absStart && r.End == absEnd && r.Text == "" {
				return true
			}
		}
		return false
	}

	// 验证 **`one`** 的外层 ** 和内层 ` 全部被隐藏
	if !hiddenAt("**") {
		t.Fatalf("expected outer ** of **`one`** to be hidden, repls=%+v", dec.Replacements)
	}
	// 检查 **`one`** 的起始 ** ([0,2))、起始 ` ([2,3))、闭合 ` ([6,7))、闭合 ** ([7,9)) 全部隐藏
	wantRanges := [][2]int{{0, 2}, {2, 3}, {6, 7}, {7, 9}}
	for _, wr := range wantRanges {
		found := false
		for _, r := range dec.Replacements {
			if r.Start == line1Start+wr[0] && r.End == line1Start+wr[1] && r.Text == "" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected **`one`** delimiter range %v to be hidden, repls=%+v", wr, dec.Replacements)
		}
	}

	// 验证同时为行内代码 `one` 和 `code` 生成了底纹 TextBackgrounds
	if len(dec.TextBackgrounds) < 2 {
		t.Fatalf("expected inline code TextBackgrounds for nested `one` and `code`, got %+v", dec.TextBackgrounds)
	}

	// 验证 ***粗斜体*** 与 ~~**删除加粗**~~ 的外层标记均被隐藏
	if !hiddenAt("***") {
		t.Fatalf("expected *** bold-italic delimiter to be hidden")
	}
	if !hiddenAt("~~") {
		t.Fatalf("expected ~~ strikethrough outer delimiter to be hidden")
	}
}

func TestSelectionNeverRevertsLivePreview(t *testing.T) {
	src := strings.Join([]string{
		"- [x] 已完成 **重点**",
		"- [ ] 待办 `code` 与 [链接](https://example.com)",
		"- **Ctrl + Shift + P**: 呼出面板",
		"- **Ctrl + ,**: 打开设置",
		"# 标题",
	}, "\n")
	buf := editor.NewBuffer(src)
	st := &editor.State{Buffer: buf}
	opts := Options{
		FontFamily:   ProseFont,
		BaseFontSize: 15,
	}

	// 1. 跨多行选区覆盖任务清单、无序列表与标题：不得退回原始 Markdown
	line0 := buf.Line(0)
	from := len("- [x] ")
	to := buf.Offset(editor.Pos{Line: 4, Col: len(buf.Line(4))})
	st.SetSelections(editor.Selection{Anchor: from, Head: to})

	dec := Compute(st, opts)

	hasHideAt := func(needleLine int, substr string) bool {
		lineStart := buf.Offset(editor.Pos{Line: needleLine, Col: 0})
		rel := strings.Index(buf.Line(needleLine), substr)
		if rel < 0 {
			return false
		}
		target := lineStart + rel
		for _, r := range dec.Replacements {
			if r.Start == target && r.End == target+len(substr) && r.Text == "" {
				return true
			}
		}
		return false
	}
	hasWidgetOnLine := func(lineIdx int, text string) bool {
		lineStart := buf.Offset(editor.Pos{Line: lineIdx, Col: 0})
		lineEnd := lineStart + len(buf.Line(lineIdx))
		for _, r := range dec.Replacements {
			if r.Start >= lineStart && r.End <= lineEnd {
				if (text == "" && r.Content != nil) || (text != "" && r.Text == text) {
					return true
				}
			}
		}
		return false
	}

	if !hasWidgetOnLine(0, "") || !hasWidgetOnLine(1, "") {
		t.Fatalf("expected task checkboxes to stay rendered while multi-line selected, line0=%q repls=%+v", line0, dec.Replacements)
	}
	if !hasWidgetOnLine(2, "•") || !hasWidgetOnLine(3, "•") {
		t.Fatalf("expected bullet markers to stay rendered while multi-line selected, repls=%+v", dec.Replacements)
	}
	if !hasHideAt(0, "**") || !hasHideAt(1, "`") || !hasHideAt(2, "**") || !hasHideAt(4, "# ") {
		t.Fatalf("expected inline & heading markers to stay hidden during non-empty selection, repls=%+v", dec.Replacements)
	}

	// 2. 指针按下抑制标志（SuppressReveal）期间，即使是折叠光标也不得闪烁展开当前行内标记
	line2Caret := buf.Offset(editor.Pos{Line: 2, Col: len("- **Ctrl")})
	st.SetSelections(editor.Selection{Anchor: line2Caret, Head: line2Caret})
	suppressedOpts := opts
	suppressedOpts.SuppressReveal = true
	decSuppressed := Compute(st, suppressedOpts)
	line2Start := buf.Offset(editor.Pos{Line: 2, Col: 0})
	foundBoldHide := false
	foundBullet := false
	for _, r := range decSuppressed.Replacements {
		if r.Start == line2Start && r.Text == "•" {
			foundBullet = true
		}
		if r.Start == line2Start+len("- ") && r.End == line2Start+len("- **") && r.Text == "" {
			foundBoldHide = true
		}
	}
	if !foundBullet || !foundBoldHide {
		t.Fatalf("expected SuppressReveal to keep bullet and inline ** hidden on pointer down, got repls=%+v", decSuppressed.Replacements)
	}
}

func TestExpandSelectionForMarkdownCopy(t *testing.T) {
	t.Run("TaskListAndBoldListMultiline", func(t *testing.T) {
		src := strings.Join([]string{
			"- [x] 纯 Go 原生 GPU 渲染",
			"- [ ] 可交互 GFM 表格",
			"- **Ctrl + Shift + P**: 呼出 **VS Code 风格**",
			"- **Ctrl + ,**: 打开 **可视化设置**",
		}, "\n")
		buf := editor.NewBuffer(src)

		// 选区 1：从 "- [x] " 后的 '纯' 开始，拖选到第二行末尾 -> 补齐 "- [x] "
		start1 := buf.Offset(editor.Pos{Line: 0, Col: len("- [x] ")})
		end1 := buf.Offset(editor.Pos{Line: 1, Col: len(buf.Line(1))})
		lo1, hi1 := ExpandSelectionForMarkdownCopy(buf, start1, end1)
		want1 := "- [x] 纯 Go 原生 GPU 渲染\n- [ ] 可交互 GFM 表格"
		if got := buf.Slice(lo1, hi1); got != want1 {
			t.Fatalf("task multiline copy:\ngot:  %q\nwant: %q", got, want1)
		}

		// 选区 2：从 "- **" 后的 'Ctrl' 开始，拖选到 "- **Ctrl + ,**: 打开 **可视化设置"（跳过尾随 "**"）
		start2 := buf.Offset(editor.Pos{Line: 2, Col: len("- **")})
		line3 := buf.Line(3)
		end2 := buf.Offset(editor.Pos{Line: 3, Col: len(line3) - len("**")})
		lo2, hi2 := ExpandSelectionForMarkdownCopy(buf, start2, end2)
		want2 := "- **Ctrl + Shift + P**: 呼出 **VS Code 风格**\n- **Ctrl + ,**: 打开 **可视化设置**"
		if got := buf.Slice(lo2, hi2); got != want2 {
			t.Fatalf("bold list multiline copy:\ngot:  %q\nwant: %q", got, want2)
		}
	})

	t.Run("InlineTokensAndWholeLinePrefix", func(t *testing.T) {
		lines := []string{
			"foo **bold** bar",
			"foo `code` bar",
			"See [GitHub](https://github.com) now",
			"Ref [[Target|Alias]] end",
			"Nested [**bold link**](https://example.com) end",
			"Math $a+b$ end",
			"Key <kbd>Ctrl</kbd> end",
			"# 标题文本",
			"- **仅选中局部**: 不应误吞前缀与闭合",
			"- **整行加粗**",
		}
		buf := editor.NewBuffer(strings.Join(lines, "\n"))
		slicePos := func(lineIdx int, sub string) (int, int) {
			l := buf.Line(lineIdx)
			idx := strings.Index(l, sub)
			if idx < 0 {
				t.Fatalf("missing %q in line %d %q", sub, lineIdx, l)
			}
			base := buf.Offset(editor.Pos{Line: lineIdx, Col: 0})
			return base + idx, base + idx + len(sub)
		}

		cases := []struct {
			line int
			pick string
			want string
		}{
			{0, "bold", "**bold**"},
			{1, "code", "`code`"},
			{2, "GitHub", "[GitHub](https://github.com)"},
			{3, "Alias", "[[Target|Alias]]"},
			{4, "bold link", "[**bold link**](https://example.com)"},
			{5, "a+b", "$a+b$"},
			{6, "Ctrl", "<kbd>Ctrl</kbd>"},
			{7, "标题文本", "# 标题文本"},
			{8, "局部", "局部"},
			{9, "整行加粗", "- **整行加粗**"},
		}
		for _, tc := range cases {
			s, e := slicePos(tc.line, tc.pick)
			lo, hi := ExpandSelectionForMarkdownCopy(buf, s, e)
			if got := buf.Slice(lo, hi); got != tc.want {
				t.Errorf("line %d pick %q: got %q, want %q", tc.line, tc.pick, got, tc.want)
			}
		}
	})

	t.Run("TrailingNewlineFencedCodeAndBackwardDirection", func(t *testing.T) {
		src := strings.Join([]string{
			"- [x] First line",
			"```md",
			"- **literal code**",
			"```",
		}, "\n")
		buf := editor.NewBuffer(src)

		// 选区包含行尾换行，end 落在下一行 col 0，不得跨行污染 ```md
		lo, hi := ExpandSelectionForMarkdownCopy(buf, buf.Offset(editor.Pos{Line: 0, Col: len("- [x] ")}), buf.Offset(editor.Pos{Line: 1, Col: 0}))
		if got, want := buf.Slice(lo, hi), "- [x] First line\n"; got != want {
			t.Fatalf("trailing newline: got %q, want %q", got, want)
		}

		// 围栏代码块内不得按 Markdown 补齐
		codeLineStart := buf.Offset(editor.Pos{Line: 2, Col: len("- **")})
		codeLineEnd := buf.Offset(editor.Pos{Line: 2, Col: len(buf.Line(2)) - len("**")})
		clo, chi := ExpandSelectionForMarkdownCopy(buf, codeLineStart, codeLineEnd)
		if got, want := buf.Slice(clo, chi), "literal code"; got != want {
			t.Fatalf("fenced code must stay literal: got %q, want %q", got, want)
		}

		// 反向选区（Anchor > Head）必须保持方向一致
		revSel := editor.Selection{
			Anchor: buf.Offset(editor.Pos{Line: 0, Col: len(buf.Line(0))}),
			Head:   buf.Offset(editor.Pos{Line: 0, Col: len("- [x] ")}),
		}
		expanded, changed := ExpandSelectionsForMarkdownCopy(buf, []editor.Selection{revSel})
		if !changed || len(expanded) != 1 {
			t.Fatalf("expected backward selection expansion, changed=%v expanded=%+v", changed, expanded)
		}
		if expanded[0].Anchor <= expanded[0].Head {
			t.Fatalf("expected Anchor > Head preserved, got %+v", expanded[0])
		}
		if got, want := CopyMarkdownForSelections(buf, []editor.Selection{revSel}), "- [x] First line"; got != want {
			t.Fatalf("CopyMarkdownForSelections backward: got %q, want %q", got, want)
		}
	})
}

func TestTableSortByColMixedNumericAndTextTransitive(t *testing.T) {
	td := TableData{
		Headers: []string{"Val"},
		Aligns:  []TableAlign{AlignLeft},
		Rows:    [][]string{{"1a"}, {"10"}, {"2"}, {"b"}, {"1"}},
	}
	td.SortByCol(0, true)
	gotAsc := make([]string, len(td.Rows))
	for i, r := range td.Rows {
		gotAsc[i] = r[0]
	}
	wantAsc := []string{"1", "2", "10", "1a", "b"}
	if strings.Join(gotAsc, ",") != strings.Join(wantAsc, ",") {
		t.Fatalf("SortByCol asc mismatch: got %v, want %v", gotAsc, wantAsc)
	}

	td.SortByCol(0, false)
	gotDesc := make([]string, len(td.Rows))
	for i, r := range td.Rows {
		gotDesc[i] = r[0]
	}
	wantDesc := []string{"10", "2", "1", "b", "1a"}
	if strings.Join(gotDesc, ",") != strings.Join(wantDesc, ",") {
		t.Fatalf("SortByCol desc mismatch: got %v, want %v", gotDesc, wantDesc)
	}
}

func TestCanInlineDelimBodyRejectsNodeProse(t *testing.T) {
	parsed := mathfmt.Parse(`\left( x \text{ if } x > 0 \right)`)
	if len(parsed) == 0 || parsed[0].Kind != mathfmt.NodeDelim {
		t.Fatalf("expected NodeDelim, got %+v", parsed)
	}
	if canInlineDelimBody(parsed[0].Body) {
		t.Fatalf("expected canInlineDelimBody to return false when NodeProse is present so \\text renders with ProseFont")
	}
}

func TestImageWidthEditHandlesUTF8AndStripsHeight(t *testing.T) {
	raw := `<a title="İstanbul"><img src="a.png" width="400" height="300" style="zoom:50%" /></a>`
	buf := editor.NewBuffer(raw)
	spec := imageSpec{Src: "a.png", WidthPx: 400, HeightPx: 300, ZoomPct: 50}

	writeImageWidthToBuffer(buf, 0, 0, spec, 260)
	afterWrite := buf.String()
	if !strings.Contains(afterWrite, `width="260"`) || strings.Contains(afterWrite, `height=`) || strings.Contains(afterWrite, `zoom:`) {
		t.Fatalf("unexpected after writeImageWidthToBuffer: %s", afterWrite)
	}
	if !strings.Contains(afterWrite, `<a title="İstanbul">`) {
		t.Fatalf("expected UTF-8 prefix preserved intact, got %s", afterWrite)
	}

	clearImageWidthInBuffer(buf, 0, 0, spec)
	afterClear := buf.String()
	if strings.Contains(afterClear, `width=`) || strings.Contains(afterClear, `height=`) {
		t.Fatalf("expected width and height stripped on reset, got %s", afterClear)
	}
	if !strings.Contains(afterClear, `<a title="İstanbul"><img src="a.png"`) {
		t.Fatalf("expected <img> structure preserved after clear, got %s", afterClear)
	}
}

func TestHorizontalRuleAtSkipsHTMLBlockquote(t *testing.T) {
	src := strings.Join([]string{
		"---",
		"<blockquote>",
		"---",
		"</blockquote>",
		"***",
	}, "\n")
	buf := editor.NewBuffer(src)
	if !HorizontalRuleAt(buf, 0) {
		t.Fatalf("expected line 0 to be HR")
	}
	if HorizontalRuleAt(buf, 2) {
		t.Fatalf("expected line 2 inside <blockquote> NOT to be treated as standalone HR")
	}
	if !HorizontalRuleAt(buf, 4) {
		t.Fatalf("expected line 4 to be HR")
	}
}

func TestTrimSelectionForAnnotationQuote(t *testing.T) {
	cases := []struct {
		name string
		doc  string
		sel  string
		want string
	}{
		{"trailing bold delim", "使用 **BGE-M3** 编码", "BGE-M3**", "BGE-M3"},
		{"full bold", "使用 **BGE-M3** 编码", "**BGE-M3**", "BGE-M3"},
		{"leading bold", "使用 **BGE-M3** 编码", "**BGE", "BGE"},
		{"full code", "提取 `BGE-M3` 向量", "`BGE-M3`", "BGE-M3"},
		{"trailing code", "提取 `BGE-M3` 向量", "BGE-M3`", "BGE-M3"},
		{"full link", "参考 [BGE-M3](https://example.com) 文档", "[BGE-M3](https://example.com)", "BGE-M3"},
		{"trailing link", "参考 [BGE-M3](https://example.com) 文档", "BGE-M3](https://example.com)", "BGE-M3"},
		{"wikilink alias", "参见 [[Page|BGE-M3]] 说明", "[[Page|BGE-M3]]", "BGE-M3"},
		{"heading prefix", "## BGE-M3 模型", "## BGE-M3", "BGE-M3"},
		{"bullet and bold", "- **BGE-M3** 模型", "- **BGE-M3**", "BGE-M3"},
		{"nested bold italic", "***BGE-M3*** 向量", "***BGE-M3***", "BGE-M3"},
		{"inline math preserved", "计算 $q$ 的向量", "$q$", "$q$"},
		{"only bold fallback", "使用 **BGE-M3** 编码", "**", "**"},
		{"fenced code untouched", "```go\nx := **p\n```", "x := **p", "x := **p"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := editor.NewBuffer(tc.doc)
			start := strings.Index(tc.doc, tc.sel)
			if start < 0 {
				t.Fatalf("sel %q not found in doc %q", tc.sel, tc.doc)
			}
			end := start + len(tc.sel)
			lo, hi := TrimSelectionForAnnotationQuote(b, start, end)
			got := b.Slice(lo, hi)
			if got != tc.want {
				t.Fatalf("TrimSelectionForAnnotationQuote(%q) = %q, want %q", tc.sel, got, tc.want)
			}
		})
	}
	t.Run("trailing newline trims closing delim", func(t *testing.T) {
		doc := "**BGE-M3**\nnext"
		b := editor.NewBuffer(doc)
		lo, hi := TrimSelectionForAnnotationQuote(b, 0, strings.Index(doc, "next"))
		if got := b.Slice(lo, hi); got != "BGE-M3" {
			t.Fatalf("expected BGE-M3 for whole-line selection with trailing newline, got %q", got)
		}
	})
	t.Run("crlf trailing delim trimmed", func(t *testing.T) {
		doc := "**BGE-M3**\r\nnext"
		b := editor.NewBuffer(doc)
		lo, hi := TrimSelectionForAnnotationQuote(b, 0, strings.Index(doc, "\n"))
		if got := b.Slice(lo, hi); got != "BGE-M3" {
			t.Fatalf("expected BGE-M3 for CRLF selection ending before LF, got %q", got)
		}
	})
}

func TestStripMarkdownForQuote(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"BGE-M3**", "BGE-M3"},
		{"**BGE-M3", "BGE-M3"},
		{"在 **BGE-M3** 模型中", "在 BGE-M3 模型中"},
		{"在 **BGE-M3", "在 BGE-M3"},
		{"BGE-M3** 是模型", "BGE-M3 是模型"},
		{"## 1. **标题**", "1. 标题"},
		{"- [x] 任务", "任务"},
		{"> 引用", "引用"},
		{"[[Target|Alias]]", "Alias"},
		{"[[Target]]", "Target"},
		{"计算 $q$ 和 $d$", "计算 q 和 d"},
		{"<mark>高亮</mark>", "高亮"},
		{"高亮</mark>", "高亮"},
		{"文本](https://x)", "文本"},
		{"提取 [CLS] 向量", "提取 [CLS] 向量"},
		{"变量 snake_case 名称", "变量 snake_case 名称"},
		{"公式 2 * 3 = 6", "公式 2 * 3 = 6"},
		{"C++ 与 100%", "C++ 与 100%"},
		{"*ptr", "*ptr"},
		{"_private", "_private"},
		{"int* p", "int* p"},
		{"在 *重点 是", "在 重点 是"},
		{"调用 `__init__` 方法", "调用 __init__ 方法"},
		{"标签 `<b>` 示例", "标签 <b> 示例"},
		{"![plot](plot(v2).png)", "plot"},
		{"图 ![plot](plot(v2).png) ![](x.png) 后", "图 plot 后"},
		{"`[[Target|Alias]]`", "[[Target|Alias]]"},
		{"`![alt](img.png)`", "![alt](img.png)"},
		{"2 ** 3 = 8", "2 ** 3 = 8"},
		{`\*\*lit\*\*`, "**lit**"},
		{"don`t", "don`t"},
	}
	for _, tc := range cases {
		if got := StripMarkdownForQuote(tc.in); got != tc.want {
			t.Fatalf("StripMarkdownForQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCompactNoteDecorationsAndVerticalSkip(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "pic.png")
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	doc := strings.Join([]string{
		"# 1. 标题",
		"",
		"段落 $q$ 文字",
		"",
		"![图](pic.png)",
		"",
		"$$",
		"s = q^T d",
		"$$",
	}, "\n")
	st := &editor.State{Buffer: editor.NewBuffer(doc)}
	imgLineOff := st.Buffer.Offset(editor.Pos{Line: 4, Col: 0})
	st.Select(imgLineOff, imgLineOff)

	uiState := NewInteractiveState()
	dec := Compute(st, Options{
		BaseFontSize:      13,
		BaseDir:           tmpDir,
		CompactBlankLines: true,
		CompactNote:       true,
		UIState:           uiState,
	})

	for _, blk := range dec.Blocks {
		if strings.Contains(blk.Label, "标题分割线") || strings.Contains(blk.Label, "Heading Divider") {
			t.Fatalf("CompactNote must not emit heading underline block")
		}
	}
	foundH1 := false
	for _, ls := range dec.LineStyles {
		if ls.Line == 0 && ls.Font.Size == 15.5 {
			foundH1 = true
		}
	}
	if !foundH1 {
		t.Fatalf("expected compact H1 font size 15.5 (13+2.5), got %+v", dec.LineStyles)
	}
	imgStart, imgEnd := linesByteRange(st.Buffer, 4, 4)
	imgReplaced := false
	for _, rep := range dec.Replacements {
		if rep.Start == imgStart && rep.End == imgEnd {
			imgReplaced = true
		}
	}
	if !imgReplaced {
		t.Fatalf("CompactNote must always hide standalone image source even when caret is on it")
	}
	hasMath := false
	for _, blk := range dec.Blocks {
		if strings.HasPrefix(blk.Label, "数学公式") || strings.HasPrefix(blk.Label, "Math:") {
			hasMath = true
		}
	}
	if !hasMath {
		t.Fatalf("CompactNote must emit math block widget")
	}

	// Place caret on line 5 (blank line just above trailing math block 6..8) and skip down.
	aboveMath := st.Buffer.Offset(editor.Pos{Line: 5, Col: 0})
	st.Select(aboveMath, aboveMath)
	handled, modified := SkipNonEditableBlockVertical(st, true, true)
	if !handled || !modified {
		t.Fatalf("expected SkipNonEditableBlockVertical to append newline after trailing math block, handled=%v modified=%v", handled, modified)
	}
	if st.Buffer.LineCount() != 10 {
		t.Fatalf("expected new trailing line (10 lines), got %d (%q)", st.Buffer.LineCount(), st.Buffer.String())
	}
	if got := st.CursorPos().Line; got != 9 {
		t.Fatalf("expected caret on new line 9, got %d", got)
	}

	// Verify UTF-8 rune boundary safety when skipping vertically from ASCII line to Chinese line.
	utfDoc := "abcdef\n$$\nx\n$$\n中文向量检索测试"
	utfSt := &editor.State{Buffer: editor.NewBuffer(utfDoc)}
	utfSt.Select(4, 4) // ASCII col 4
	if h, _ := SkipNonEditableBlockVertical(utfSt, true, true); !h {
		t.Fatalf("expected vertical skip over math block")
	}
	utfSt.Buffer.Edit(editor.Edit{Start: utfSt.Selection().Head, End: utfSt.Selection().Head, Text: "!"})
	if !strings.Contains(utfSt.Buffer.String(), "中文向量!检索测试") {
		t.Fatalf("expected UTF-8 safe rune-column landing, got %q", utfSt.Buffer.String())
	}

	// Verify IsStandaloneImageLine rejects trailing caption text after <img> and non-img prefixes like <image>.
	if !IsStandaloneImageLine(`<img src="a.png" />`) || !IsStandaloneImageLine(`<img src="a.png"></img>`) {
		t.Fatalf("expected valid standalone HTML img lines accepted")
	}
	if IsStandaloneImageLine(`<img src="a.png">caption`) {
		t.Fatalf("expected HTML img line with trailing text rejected")
	}
	if IsStandaloneImageLine(`<image src="photo.png">`) {
		t.Fatalf("expected <image> tag rejected by IsStandaloneImageLine")
	}
	if _, ok := parseHTMLImageTag(`<image src="photo.png">`); ok {
		t.Fatalf("expected <image> tag rejected by parseHTMLImageTag")
	}

	// Verify FlushCodeSessions does not mark an edit synced when the fence moved before ReconcileBuffer.
	movedDoc := "```go\nold()\n```"
	movedSt := &editor.State{Buffer: editor.NewBuffer(movedDoc)}
	movedUI := NewInteractiveState()
	movedUI.ReconcileBuffer(movedSt.Buffer)
	movedSess := movedUI.EnsureCodeSession(0, "go", "old()")
	movedSess.State.Buffer.Edit(editor.Edit{Start: 0, End: movedSess.State.Buffer.Len(), Text: "moved()"})
	movedSt.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "intro\n"})
	if FlushCodeSessions(movedSt.Buffer, movedUI) {
		t.Fatalf("expected FlushCodeSessions to skip moved fence before ReconcileBuffer")
	}
	movedUI.ReconcileBuffer(movedSt.Buffer)
	if !FlushCodeSessions(movedSt.Buffer, movedUI) {
		t.Fatalf("expected FlushCodeSessions to flush pending edit once fence is reconciled")
	}
	if !strings.Contains(movedSt.Buffer.String(), "moved()") {
		t.Fatalf("expected moved fence body updated after reconcile+flush, got %q", movedSt.Buffer.String())
	}

	// Verify unclosed fenced code block in RenderMarkdownNoteInteractive keeps content out of math/image rendering.
	var clickedMath bool
	var clicked bool
	unclosedTester := ui.NewTester(func(c *ui.Context) {
		RenderMarkdownNoteInteractive(c, "```go\n![plot](pic.png)\n$$x$$", MarkdownNoteRenderOpts{
			KeyPrefix: "unclosed-note",
			FontSize:  13,
		}, func(_ int, isMath bool) {
			clicked = true
			clickedMath = isMath
		})
	}, 400, 300)
	unclosedTester.Frame()
	wantCode := "![plot](pic.png)\n$$x$$"
	if !unclosedTester.HasText(wantCode) {
		t.Fatalf("expected unclosed fenced code rendered literally, texts=%v", unclosedTester.Texts())
	}
	if err := unclosedTester.Click(wantCode); err != nil {
		t.Fatalf("clicking unclosed fenced code failed: %v", err)
	}
	unclosedTester.Frame()
	if !clicked || clickedMath {
		t.Fatalf("expected unclosed fenced code click to report clicked=true isMath=false, got clicked=%v isMath=%v", clicked, clickedMath)
	}

	// Verify FlushCodeSessions writes back unsynced embedded code-editor changes.
	codeDoc := "```go\nold()\n```"
	codeSt := &editor.State{Buffer: editor.NewBuffer(codeDoc)}
	codeUI := NewInteractiveState()
	sess := codeUI.EnsureCodeSession(0, "go", "old()")
	sess.State.Buffer.Edit(editor.Edit{Start: 0, End: sess.State.Buffer.Len(), Text: "updated()"})
	if !FlushCodeSessions(codeSt.Buffer, codeUI) {
		t.Fatalf("expected FlushCodeSessions to flush dirty code session")
	}
	if !strings.Contains(codeSt.Buffer.String(), "updated()") {
		t.Fatalf("expected flushed code in parent buffer, got %q", codeSt.Buffer.String())
	}

	// Verify CommitMathEditor syncs unsynced MathEditor.Buffer edits immediately before committing.
	mathBuf := editor.NewBuffer("$$\na+b\n$$")
	mathUI := NewInteractiveState()
	mathUI.OpenMathEditor(0, "a+b")
	mBuf := editor.NewBuffer("a+b")
	mathUI.MathEditor = &editor.State{Buffer: mBuf}
	mathUI.MathEditorSyncVer = mBuf.Version()
	mBuf.Edit(editor.Edit{Start: 0, End: mBuf.Len(), Text: "a+b+c"})
	CommitMathEditor(mathBuf, mathUI, nil)
	if !strings.Contains(mathBuf.String(), "a+b+c") {
		t.Fatalf("expected CommitMathEditor to flush unsynced MathEditor.Buffer, got %q", mathBuf.String())
	}
}

func TestAnnotationTableRenderingAndNonHighlightStyles(t *testing.T) {
	tblMD := strings.Join([]string{
		"前文说明",
		"",
		"| 对比维度 | BM25 | BGE-M3 |",
		"| :--- | :---: | ---: |",
		"| 语义 | 词频 | 向量 |",
	}, "\n")

	blocks := SplitNoteBlocks(tblMD)
	if len(blocks) != 2 || blocks[1].Kind != NoteBlockTable {
		t.Fatalf("expected SplitNoteBlocks to yield [Para, Table], got %+v", blocks)
	}

	var clickedLine int = -1
	var clickedMath bool
	tt := ui.NewTester(func(c *ui.Context) {
		RenderMarkdownNoteInteractive(c, tblMD, MarkdownNoteRenderOpts{
			KeyPrefix: "tbl-note",
			FontSize:  13,
		}, func(ln int, isMath bool) {
			clickedLine = ln
			clickedMath = isMath
		})
	}, 520, 320)
	tt.Frame()
	if tt.HasText("| :--- | :---: | ---: |") {
		t.Fatalf("expected table delimiter NOT rendered as raw markdown, texts=%v", tt.Texts())
	}
	if !tt.HasText("对比维度") || !tt.HasText("向量") {
		t.Fatalf("expected table header and cell text rendered, texts=%v", tt.Texts())
	}
	if err := tt.Click("向量"); err != nil {
		t.Fatalf("clicking rendered table cell failed: %v", err)
	}
	tt.Frame()
	if clickedLine != 2 || clickedMath {
		t.Fatalf("expected clicking table cell to report line=2 isMath=false, got line=%d isMath=%v", clickedLine, clickedMath)
	}

	// Trailing table inside CompactNote must collapse EOF ghost line.
	st := &editor.State{Buffer: editor.NewBuffer(tblMD)}
	dec := Compute(st, Options{
		BaseFontSize:      13,
		CompactBlankLines: true,
		CompactNote:       true,
	})
	foundCollapsed := false
	for _, ls := range dec.LineStyles {
		if ls.Line == 4 && ls.Font.Size == 1 {
			foundCollapsed = true
		}
	}
	if !foundCollapsed {
		t.Fatalf("expected trailing CompactNote table EOF line collapsed to size 1, styles=%+v", dec.LineStyles)
	}

	// Non-highlight styles must NOT emit TextBackgrounds, while StyleHighlight keeps its TextBackground.
	annDoc := "高亮文字 与 下划线文字 与 波浪线文字 与 删除线文字"
	hlStart := strings.Index(annDoc, "高亮文字")
	ulStart := strings.Index(annDoc, "下划线文字")
	wvStart := strings.Index(annDoc, "波浪线文字")
	stStart := strings.Index(annDoc, "删除线文字")
	annSt := &editor.State{Buffer: editor.NewBuffer(annDoc)}
	annDec := Compute(annSt, Options{
		BaseFontSize:    14,
		ShowAnnotations: true,
		Annotations: []annotations.Note{
			{ID: "hl", Kind: annotations.TargetText, Style: annotations.StyleHighlight, Color: annotations.ColorYellow, StartOffset: hlStart, EndOffset: hlStart + len("高亮文字")},
			{ID: "ul", Kind: annotations.TargetText, Style: annotations.StyleUnderline, Color: annotations.ColorBlue, StartOffset: ulStart, EndOffset: ulStart + len("下划线文字")},
			{ID: "wv", Kind: annotations.TargetText, Style: annotations.StyleWavy, Color: annotations.ColorGreen, StartOffset: wvStart, EndOffset: wvStart + len("波浪线文字")},
			{ID: "sk", Kind: annotations.TargetText, Style: annotations.StyleStrike, Color: annotations.ColorPink, StartOffset: stStart, EndOffset: stStart + len("删除线文字")},
		},
	})
	if len(annDec.TextBackgrounds) != 1 || annDec.TextBackgrounds[0].Start != hlStart {
		t.Fatalf("expected only StyleHighlight to emit TextBackground, got %+v", annDec.TextBackgrounds)
	}
}

func TestAdaptiveCompactNoteMathAndTableWidth(t *testing.T) {
	// 1. Table widths shrink proportionally to fit narrow drawers without horizontal scrollbar when feasible.
	td := TableData{
		Headers: []string{"对比维度", "传统 BM25 词权重", "BGE-M3 学习型词权重"},
		Rows: [][]string{
			{"怎么算出来", "套统计公式（看词频、文档频率、长度）", "神经网络前向推理直接预测"},
			{"是否依赖全库统计", "是，需要维护全库的 N 和 avgdl", "否，单段文本输入就能直接算出权重"},
		},
	}
	wideCols, wideTotal, wideScroll := resolveCompactNoteTableWidths(nil, td, 760, ProseFont, 12, 8)
	if wideScroll || wideTotal > 760 || len(wideCols) != 3 {
		t.Fatalf("expected wide table to fit without scrollbar, cols=%v total=%v scroll=%v", wideCols, wideTotal, wideScroll)
	}
	narrowCols, narrowTotal, narrowScroll := resolveCompactNoteTableWidths(nil, td, 220, ProseFont, 12, 8)
	if narrowScroll {
		t.Fatalf("expected 3-col table at 220px (>= 3*52) to shrink cleanly without scrollbar, cols=%v total=%v", narrowCols, narrowTotal)
	}
	if narrowTotal > 220.5 || narrowTotal < 219.5 {
		t.Fatalf("expected narrow table totalW == availW (220), got %v cols=%v", narrowTotal, narrowCols)
	}
	for i, w := range narrowCols {
		if w < 52 {
			t.Fatalf("expected col %d width >= 52, got %v", i, w)
		}
	}
	// Very narrow viewport below cols*52 enables horizontal scroll with floor 52px per col.
	tinyCols, tinyTotal, tinyScroll := resolveCompactNoteTableWidths(nil, td, 120, ProseFont, 12, 8)
	if !tinyScroll || tinyTotal != 156 {
		t.Fatalf("expected tiny table (< 3*52) to enable horizontal scroll with total=156, cols=%v total=%v scroll=%v", tinyCols, tinyTotal, tinyScroll)
	}

	// 2. Wide math block width measurement scales positively across big ops, fractions, braces, and matrices.
	wideMath := `Score(Q, D) = \sum_{t \in Q} \underbrace{IDF(t)}_{\text{词有多稀有}} \cdot \frac{f(t, D) \cdot (k_1 + 1)}{f(t, D) + k_1 \cdot \left(1 - b + b \cdot \frac{|D|}{avgdl}\right)}`
	var baseW, smallW float32
	tt := ui.NewTester(func(c *ui.Context) {
		parsed := mathfmt.ParseBlock(wideMath)
		baseW = measureMathBlockWidth(c, parsed, 14.2)
		smallW = measureMathBlockWidth(c, parsed, 9.5)
		ui.Box(c).Width(240).Children(func() {
			renderCompactNoteMathCard(c, "narrow-math", wideMath, 13, false, c.Theme())
		})
	}, 260, 200)
	tt.Frame()
	tt.Frame()
	if baseW <= 240 || smallW >= baseW {
		t.Fatalf("expected wide math natural width > 240 and smaller font width < baseW, got baseW=%v smallW=%v", baseW, smallW)
	}

	// 3. CompactNote uses compactNoteTableBlock (labeled 批注表格) and records CompactBlockHeights on render.
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))
	tblMD := "| A | B |\n| --- | --- |\n| 1 | 2 |"
	uiState := NewInteractiveState()
	st := &editor.State{Buffer: editor.NewBuffer(tblMD)}
	dec := Compute(st, Options{
		BaseFontSize:      13,
		CompactBlankLines: true,
		CompactNote:       true,
		UIState:           uiState,
	})
	if len(dec.Blocks) != 1 || dec.Blocks[0].Label != "批注表格" {
		t.Fatalf("expected CompactNote table to use compactNoteTableBlock, got %+v", dec.Blocks)
	}
	tblTester := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Width(220).Children(func() {
			el := ui.Box(c).FillWidth()
			dec.Blocks[0].Content(c, el, dec.Blocks[0])
		})
	}, 240, 240)
	tblTester.Frame()
	tblTester.Frame()
	if uiState.CompactBlockHeights[0] <= 0 {
		t.Fatalf("expected compactNoteTableBlock to record CompactBlockHeights[0] > 0, got %+v", uiState.CompactBlockHeights)
	}
}

func TestP0TypographyHeadingRhythmAndFontStack(t *testing.T) {
	if ProseFont != fonts.DefaultProseStack {
		t.Fatalf("expected ProseFont to reuse fonts.DefaultProseStack, got %q vs %q", ProseFont, fonts.DefaultProseStack)
	}

	const baseSize float32 = 15
	want := []struct {
		level  int
		scale  float32
		weight int
		lh     float32
		topGap float32
	}{
		{1, 1.75, 700, 1.25, 18},
		{2, 1.38, 700, 1.30, 14},
		{3, 1.18, 600, 1.35, 10},
		{4, 1.06, 600, 1.40, 8},
		{5, 1.00, 600, 1.45, 6},
		{6, 1.00, 600, 1.45, 6},
	}

	doc := "# H1\n\n## H2\n\n### H3\n\n#### H4\n\n##### H5\n\n###### H6\n\n正文"
	st := &editor.State{Buffer: editor.NewBuffer(doc)}
	dec := Compute(st, Options{BaseFontSize: baseSize, CompactBlankLines: true})

	stylesByLine := map[int]editor.LineStyle{}
	for _, ls := range dec.LineStyles {
		stylesByLine[ls.Line] = ls
	}
	spacersByLine := map[int]editor.Block{}
	for _, blk := range dec.Blocks {
		if strings.Contains(blk.Label, "标题分割线") || strings.Contains(blk.Label, "Heading Divider") {
			t.Fatalf("unexpected heading divider block emitted: %+v", blk)
		}
		if blk.Above {
			spacersByLine[blk.Line] = blk
		}
	}

	for _, w := range want {
		ln := (w.level - 1) * 2
		ls, ok := stylesByLine[ln]
		if !ok {
			t.Fatalf("missing LineStyle for H%d (line %d)", w.level, ln)
		}
		if ls.Font.Size != baseSize*w.scale || ls.Font.Weight != w.weight || ls.LineHeight != w.lh {
			t.Fatalf("H%d style mismatch: got size=%v weight=%d lh=%v, want size=%v weight=%d lh=%v",
				w.level, ls.Font.Size, ls.Font.Weight, ls.LineHeight, baseSize*w.scale, w.weight, w.lh)
		}
		blk, hasSpacer := spacersByLine[ln]
		if ln == 0 {
			if hasSpacer {
				t.Fatalf("first-line heading (line 0) must not emit top spacer block, got %+v", blk)
			}
		} else if !hasSpacer || blk.Height != w.topGap || blk.Interactive {
			t.Fatalf("H%d top spacer mismatch: ok=%v blk=%+v wantHeight=%v", w.level, hasSpacer, blk, w.topGap)
		}
	}

	for _, mode := range []struct {
		name string
		opts Options
	}{
		{"CompactNote", Options{BaseFontSize: baseSize, CompactNote: true}},
		{"SubEditor", Options{BaseFontSize: baseSize, SubEditor: true}},
		{"InlineOnly", Options{BaseFontSize: baseSize, InlineOnly: true}},
	} {
		modeDec := Compute(st, mode.opts)
		for _, blk := range modeDec.Blocks {
			if blk.Above {
				t.Fatalf("%s must not emit heading top spacer block, got %+v", mode.name, blk)
			}
		}
	}

	// HTML heading without alignment falls through to headingStyle and must emit stable spacer without divider.
	htmlDoc := "前一段\n\n<h2>HTML 二级标题</h2>\n\n后一段"
	htmlSt := &editor.State{Buffer: editor.NewBuffer(htmlDoc)}
	htmlDec := Compute(htmlSt, Options{BaseFontSize: baseSize, CompactBlankLines: true})
	var htmlHasSpacer bool
	for _, blk := range htmlDec.Blocks {
		if strings.Contains(blk.Label, "标题分割线") || strings.Contains(blk.Label, "Heading Divider") {
			t.Fatalf("HTML heading must not emit divider block: %+v", blk)
		}
		if blk.Line == 2 && blk.Above && blk.Height == 14 {
			htmlHasSpacer = true
		}
	}
	if !htmlHasSpacer {
		t.Fatalf("expected HTML H2 on line 2 to emit Above spacer of 14px, blocks=%+v", htmlDec.Blocks)
	}

	// Aligned heading inside a SubEditor must keep compact 4px top padding (no extra heading topGap).
	alignedDoc := "<div align=\"center\">\n# Centered H1\n</div>"
	alignedSt := &editor.State{Buffer: editor.NewBuffer(alignedDoc)}
	alignedSubDec := Compute(alignedSt, Options{BaseFontSize: baseSize, SubEditor: true})
	var sawAlignedSub bool
	for _, blk := range alignedSubDec.Blocks {
		if blk.Line == 1 && strings.HasPrefix(blk.Label, "H1:") {
			sawAlignedSub = true
			fontSize, _, lh, _ := headingMetrics(1, baseSize)
			wantEst := fontSize*lh + 4 + 6
			if blk.Height != wantEst {
				t.Fatalf("expected SubEditor aligned H1 Height=%.2f (4px topPad), got %.2f", wantEst, blk.Height)
			}
		}
	}
	if !sawAlignedSub {
		t.Fatalf("expected aligned H1 block in SubEditor, blocks=%+v", alignedSubDec.Blocks)
	}

	// Real geometry check: gapAbove > gapBelow and caret moving into heading does not shift heading Y.
	const proseDoc = "前一段\n\n## 二级标题\n\n后一段"
	geoSt := &editor.State{
		Buffer:     editor.NewBuffer(proseDoc),
		Font:       ui.Font{Family: ProseFont, Size: baseSize},
		LineHeight: 1.70,
		SoftWrap:   true,
	}
	applyDec := func() {
		d := Compute(geoSt, Options{BaseFontSize: baseSize, CompactBlankLines: true})
		geoSt.SetReplacements(d.Replacements)
		geoSt.SetBlocks(d.Blocks)
		geoSt.SetLineStyles(d.LineStyles)
	}
	tester := ui.NewTester(func(c *ui.Context) { editor.View(c, geoSt).Fill() }, 800, 480)
	off := func(ln int) int { return geoSt.Buffer.Offset(editor.Pos{Line: ln}) }

	geoSt.Select(off(0), off(0))
	applyDec()
	tester.Frame()
	tester.Frame()

	prevR, ok0 := geoSt.Rect(off(0))
	headR, ok2 := geoSt.Rect(off(2))
	nextR, ok4 := geoSt.Rect(off(4))
	if !ok0 || !ok2 || !ok4 {
		t.Fatalf("expected valid rects for prose/heading/prose: ok0=%v ok2=%v ok4=%v", ok0, ok2, ok4)
	}
	gapAbove := headR.Y - (prevR.Y + prevR.H)
	gapBelow := nextR.Y - (headR.Y + headR.H)
	if gapAbove <= gapBelow {
		t.Fatalf("expected heading proximity (gapAbove > gapBelow), got gapAbove=%.2f gapBelow=%.2f (prev=%+v head=%+v next=%+v)",
			gapAbove, gapBelow, prevR, headR, nextR)
	}

	geoSt.Select(off(2)+3, off(2)+3)
	applyDec()
	tester.Frame()
	tester.Frame()
	headRAfter, ok2After := geoSt.Rect(off(2))
	if !ok2After || headRAfter.Y != headR.Y {
		t.Fatalf("moving caret into heading must not shift Y: before=%+v after=%+v (ok=%v)", headR, headRAfter, ok2After)
	}
}

func TestInlineRichCodeScale(t *testing.T) {
	cases := []struct {
		base float32
		want float32
	}{
		{16, 14},
		{15, 13.125},
		{12, 11},
	}
	for _, tc := range cases {
		spans, _ := buildInlineRichSpans("text `code` end", inlineRichOpts{FontSize: tc.base})
		found := false
		for _, sp := range spans {
			if sp.Text == "code" {
				found = true
				if sp.Size != tc.want {
					t.Fatalf("FontSize=%v: expected inline code size %v, got %v", tc.base, tc.want, sp.Size)
				}
			}
		}
		if !found {
			t.Fatalf("expected inline code span for FontSize=%v, spans=%+v", tc.base, spans)
		}
	}
}
