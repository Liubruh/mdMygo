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

	// 等待后台受限并发池异步解码完成并回调 OnAssetLoaded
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

	// 验证表头空列插入、按列排序、源码对齐格式化及 TableLayout 行列同步
	td2 := ParseTable([]string{
		"| 模块 | 优先级 |",
		"| :--- | :---: |",
		"| zeta | 2 |",
		"| alpha | 1 |",
	})
	td2.InsertRowBefore(0)
	td2.SetCell(0, 0, "mid")
	td2.SetCell(0, 1, "3")
	td2.SortByCol(0, true)
	if td2.Rows[0][0] != "alpha" || td2.Rows[1][0] != "mid" || td2.Rows[2][0] != "zeta" {
		t.Fatalf("unexpected sorted rows: %+v", td2.Rows)
	}
	td2.InsertColAt(1, "")
	if len(td2.Headers) != 3 || td2.Headers[1] != "" {
		t.Fatalf("expected empty header at inserted col 1, got %+v", td2.Headers)
	}
	aligned := FormatTableAligned(td2)
	if !strings.Contains(aligned, "| alpha |") || !strings.Contains(aligned, ":") {
		t.Fatalf("unexpected aligned markdown:\n%s", aligned)
	}

	lay := &TableLayout{
		ColWeights: []float32{1.5, 0.8},
		RowHeights: map[int]float32{-1: 44, 0: 52, 1: 66},
		TableWidth: 720,
	}
	lay.InsertCol(1)
	if len(lay.ColWeights) != 3 || lay.ColWeights[0] != 1.5 || lay.ColWeights[1] != 1.0 || lay.ColWeights[2] != 0.8 {
		t.Fatalf("unexpected ColWeights after InsertCol: %+v", lay.ColWeights)
	}
	lay.DeleteCol(1)
	if len(lay.ColWeights) != 2 || lay.ColWeights[1] != 0.8 {
		t.Fatalf("unexpected ColWeights after DeleteCol: %+v", lay.ColWeights)
	}
	lay.InsertRow(1)
	if lay.RowHeights[0] != 52 || lay.RowHeights[2] != 66 || lay.RowHeights[-1] != 44 {
		t.Fatalf("unexpected RowHeights after InsertRow: %+v", lay.RowHeights)
	}
	lay.DeleteRow(1)
	if lay.RowHeights[1] != 66 {
		t.Fatalf("unexpected RowHeights after DeleteRow: %+v", lay.RowHeights)
	}
	lay.Reset()
	if lay.TableWidth != 0 || len(lay.RowHeights) != 0 || lay.ColWeights[0] != 1.0 {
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

	// 1. 行首的 "- " 依然渲染为 "•"（不应展开）
	hasBullet := false
	// 2. "**路径**" 的双星号依然隐藏（不应展开）
	hiddenBoldMarks := 0
	// 3. 光标所在的反引号 "`Program...`" 必须展开（不应被隐藏）
	firstTick := strings.Index(line, "`")
	lastTick := strings.LastIndex(line, "`")
	hidCodeTick := false

	for _, r := range dec.Replacements {
		if r.Text == "•" {
			hasBullet = true
		}
		seg := line[r.Start:r.End]
		if seg == "**" {
			hiddenBoldMarks++
		}
		if r.Start == firstTick || r.Start == lastTick {
			hidCodeTick = true
		}
	}

	if !hasBullet {
		t.Fatalf("expected list bullet '-' to stay rendered as '•' while editing inline code")
	}
	if hiddenBoldMarks != 2 {
		t.Fatalf("expected '**路径**' delimiters to stay hidden while editing inline code, got %d hidden", hiddenBoldMarks)
	}
	if hidCodeTick {
		t.Fatalf("expected active inline code backticks to be revealed when caret is inside it")
	}
}

func TestCompactBlankLinesMatchesTypedownSpacing(t *testing.T) {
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
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0) // 光标位于第 0 行

	dec := Compute(st, Options{
		BaseFontSize:      15,
		CompactBlankLines: true,
	})

	stylesByLine := map[int]editor.LineStyle{}
	for _, ls := range dec.LineStyles {
		stylesByLine[ls.Line] = ls
	}

	// 行 1（标题后空行）、行 3（列表项间空行）、行 7（有序列表项间空行）均应折叠为紧凑行距
	if ls, ok := stylesByLine[1]; !ok || ls.Font.Size > 7 {
		t.Fatalf("expected compact blank line after heading (line 1), got %+v", ls)
	}
	if ls, ok := stylesByLine[3]; !ok || ls.Font.Size > 4 {
		t.Fatalf("expected tight blank line between list items (line 3), got %+v", ls)
	}
	if ls, ok := stylesByLine[7]; !ok || ls.Font.Size > 4 {
		t.Fatalf("expected tight blank line between ordered list items (line 7), got %+v", ls)
	}

	// 当光标落到空行 3 上时，不再压缩该空行，保证输入体验自然
	off3 := st.Buffer.Offset(editor.Pos{Line: 3, Col: 0})
	st.Select(off3, off3)
	decActive := Compute(st, Options{
		BaseFontSize:      15,
		CompactBlankLines: true,
	})
	for _, ls := range decActive.LineStyles {
		if ls.Line == 3 {
			t.Fatalf("expected active blank line 3 with caret not to be compacted, got %+v", ls)
		}
	}

	// 当开启左侧行号槽时，不得压缩空行高度（防止行号基线重叠与错位）
	st.Select(0, 0)
	decWithLineNums := Compute(st, Options{
		BaseFontSize:      15,
		CompactBlankLines: true,
		ShowLineNumbers:   true,
	})
	for _, ls := range decWithLineNums.LineStyles {
		if ls.Line == 1 || ls.Line == 3 || ls.Line == 5 || ls.Line == 7 {
			t.Fatalf("expected blank line %d not to be shrunk when ShowLineNumbers is true, got %+v", ls.Line, ls)
		}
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
