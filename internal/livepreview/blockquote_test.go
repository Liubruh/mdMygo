package livepreview

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestGitHubAlertInPlaceEditingSeamless(t *testing.T) {
	md := strings.Join([]string{
		"标题",
		"",
		"> [!TIP]",
		"> **学习收获**: 通过本次复刻，你将掌握 **Tortoise ORM** 进行等价且更优雅的重构。",
		"> - 包含 `inline` 代码",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0)
	uiState := NewInteractiveState()

	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)

	applyDec := func() {
		dec := Compute(st, Options{
			BaseFontSize: 15,
			UIState:      uiState,
		})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		edEl := editor.View(c.Key("test-alert-ed"), st).Fill().Padding(16, 20)
		if uiState.NeedMainEditorFocus {
			edEl.Focus()
			uiState.NeedMainEditorFocus = false
		}
	}, 900, 620)
	tester.Frame()

	// 1. 拖拽划选 Tip 卡片正文并 Ctrl+C 复制，不应打开编辑态或跳回源码
	renderedLine1 := "学习收获: 通过本次复刻，你将掌握 Tortoise ORM 进行等价且更优雅的重构。"
	r1, ok := tester.Find(renderedLine1)
	if !ok {
		t.Fatalf("expected rendered Tip card text to be visible, got texts=%v", tester.Texts())
	}
	tester.Press(r1.X+4, r1.Y+r1.H*0.5)
	tester.Move(r1.X+140, r1.Y+r1.H*0.5)
	tester.Release(r1.X+140, r1.Y+r1.H*0.5)
	tester.Frame()

	if uiState.AlertLine != -1 {
		t.Fatalf("expected drag-select not to open AlertEditor, got AlertLine=%d", uiState.AlertLine)
	}
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Frame()
	if clip := strings.TrimSpace(tester.Clipboard()); clip == "" {
		t.Fatalf("expected Cmd/Ctrl+C inside Tip card to populate clipboard")
	}

	// 2. 轻点 Tip 卡片第一行，应在卡片内部原地打开带实时渲染与透明背景的编辑器
	rEdit, ok := tester.Find(renderedLine1)
	if !ok {
		t.Fatalf("expected rendered Tip card text before click")
	}
	tester.ClickAt(rEdit.X+24, rEdit.Y+rEdit.H*0.5)
	tester.Frame()

	if uiState.AlertLine != 2 || uiState.AlertEditor == nil {
		t.Fatalf("expected in-place AlertEditor opened at line 2, got AlertLine=%d ed=%v", uiState.AlertLine, uiState.AlertEditor != nil)
	}
	if got := uiState.AlertEditor.CursorPos().Line; got != 0 {
		t.Fatalf("expected clicked first alert body line focused at line 0, got %d", got)
	}
	if bg := uiState.AlertEditor.Theme.Background; bg.A != 0 || bg == (ui.Color{}) {
		t.Fatalf("expected AlertEditor Background to use non-zero transparent sentinel, got %+v", bg)
	}
	if al := uiState.AlertEditor.Theme.ActiveLine; al.A != 0 || al == (ui.Color{}) {
		t.Fatalf("expected AlertEditor ActiveLine to use non-zero transparent sentinel, got %+v", al)
	}

	// 卡片内编辑态必须保持 Tip 卡片外框与「完成」按钮，且对 AlertEditor 运行词元级即时渲染（隐藏 ** / ` 等语法标记）
	if !tester.HasText("Tip") || !tester.HasText("完成") {
		t.Fatalf("expected Alert card header and 完成 button to remain visible, got texts=%v", tester.Texts())
	}
	if uiState.AlertDecVer != uiState.AlertEditor.Buffer.Version() {
		t.Fatalf("expected githubAlertBlock to compute Live Preview decorations for AlertEditor (decVer=%d, bufVer=%d)",
			uiState.AlertDecVer, uiState.AlertEditor.Buffer.Version())
	}
	subDec := Compute(uiState.AlertEditor, Options{BaseFontSize: 15})
	hiddenMarkers := make(map[string]bool)
	for _, rp := range subDec.Replacements {
		if rp.Text == "" && rp.End > rp.Start {
			hiddenMarkers[uiState.AlertEditor.Buffer.Slice(rp.Start, rp.End)] = true
		}
	}
	if !hiddenMarkers["**"] || !hiddenMarkers["`"] {
		t.Fatalf("expected AlertEditor Live Preview to hide ** and ` markers away from caret, got hidden=%v", hiddenMarkers)
	}
	if len(subDec.TextBackgrounds) == 0 {
		t.Fatalf("expected AlertEditor Live Preview to style inline code background")
	}

	// 主文档 Decorations 必须依然保留 GitHub Alert 卡片，绝不因进入编辑退回 > [!TIP] 源码
	decEditing := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	hasAlertBlock := false
	for _, blk := range decEditing.Blocks {
		if blk.Line == 2 && blk.Label == "GitHub Alert (TIP)" {
			hasAlertBlock = true
			break
		}
	}
	if !hasAlertBlock {
		t.Fatalf("expected GitHub Alert block to remain rendered while editing in-place")
	}

	// 3. 在 AlertEditor 内编辑应实时同步回写主文档 > 行，同时保留 > [!TIP] 头部不变
	uiState.AlertEditor.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "新增前缀 "})
	tester.Frame()
	if got := st.Buffer.Line(2); got != "> [!TIP]" {
		t.Fatalf("expected alert header line preserved, got %q", got)
	}
	if got := st.Buffer.Line(3); !strings.HasPrefix(got, "> 新增前缀 **学习收获**") {
		t.Fatalf("expected main buffer synced with > prefix, got %q", got)
	}

	// 4. 按 Esc 退出 Alert 原地编辑态
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if uiState.AlertLine != -1 {
		t.Fatalf("expected Esc to close AlertEditor, got AlertLine=%d", uiState.AlertLine)
	}
}

func TestReconcileBufferMigratesAlertLine(t *testing.T) {
	md := strings.Join([]string{
		"前文",
		"",
		"> [!TIP]",
		"> 提示正文",
	}, "\n")
	buf := editor.NewBuffer(md)
	uiState := NewInteractiveState()
	uiState.ReconcileBuffer(buf)
	uiState.OpenAlertEditor(2, "提示正文", 0)

	buf.Edit(editor.Edit{Start: 0, End: 0, Text: "第一行\n第二行\n"})
	uiState.ReconcileBuffer(buf)

	if uiState.AlertLine != 4 {
		t.Fatalf("expected AlertLine migrated from 2 to 4 after inserting 2 lines above, got %d", uiState.AlertLine)
	}
}

func TestPlainBlockquoteInPlaceEditingAndCopyNeverReverts(t *testing.T) {
	md := strings.Join([]string{
		"前文段落",
		"",
		"> 这是 **引用** 内容与 `inline` 代码",
		"> 第二行引用内容",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0)
	uiState := NewInteractiveState()

	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)

	applyDec := func() {
		dec := Compute(st, Options{
			BaseFontSize: 15,
			UIState:      uiState,
		})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		edEl := editor.View(c.Key("test-quote-ed"), st).Fill().Padding(16, 20)
		if uiState.NeedMainEditorFocus {
			edEl.Focus()
			uiState.NeedMainEditorFocus = false
		}
	}, 900, 620)
	tester.Frame()

	// 1. 主光标即使落入引用行区间，Compute 依然保持 blockquoteBlock 渲染，绝不退回原始 `>` 源码
	qLineOff := st.Buffer.Offset(editor.Pos{Line: 2, Col: 3})
	st.Select(qLineOff, qLineOff)
	decWithCaret := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	hasQuoteBlock := false
	for _, blk := range decWithCaret.Blocks {
		if blk.Line == 2 && blk.Label == "引用块" {
			hasQuoteBlock = true
			break
		}
	}
	if !hasQuoteBlock {
		t.Fatalf("expected plain blockquote to remain rendered even when main caret is inside quote lines")
	}
	st.Select(0, 0)
	tester.Frame()

	// 2. 拖拽划选并 Ctrl+C 复制，绝不打开编辑态或退回源码
	renderedLine1 := "这是 引用 内容与 inline 代码"
	r1, ok := tester.Find(renderedLine1)
	if !ok {
		t.Fatalf("expected rendered blockquote text to be visible, got texts=%v", tester.Texts())
	}
	tester.Press(r1.X+4, r1.Y+r1.H*0.5)
	tester.Move(r1.X+120, r1.Y+r1.H*0.5)
	tester.Release(r1.X+120, r1.Y+r1.H*0.5)
	tester.Frame()
	if uiState.QuoteLine != -1 {
		t.Fatalf("expected drag-select not to open QuoteEditor, got QuoteLine=%d", uiState.QuoteLine)
	}
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Frame()
	if clip := strings.TrimSpace(tester.Clipboard()); clip == "" {
		t.Fatalf("expected Cmd/Ctrl+C inside blockquote to populate clipboard")
	}

	// 3. 轻点引用块正文 -> 在引用块内部原地打开 QuoteEditor，并实时同步回写 `> ` 前缀而不退回源码
	rEdit, ok := tester.Find(renderedLine1)
	if !ok {
		t.Fatalf("expected rendered blockquote text before click")
	}
	tester.ClickAt(rEdit.X+20, rEdit.Y+rEdit.H*0.5)
	tester.Frame()
	if uiState.QuoteLine != 2 || uiState.QuoteEditor == nil {
		t.Fatalf("expected in-place QuoteEditor opened at line 2, got QuoteLine=%d ed=%v", uiState.QuoteLine, uiState.QuoteEditor != nil)
	}
	uiState.QuoteEditor.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "新增 "})
	tester.Frame()
	if got := st.Buffer.Line(2); !strings.HasPrefix(got, "> 新增 这是 **引用**") {
		t.Fatalf("expected main buffer synced with '> ' prefix, got %q", got)
	}
	decEditing := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	stillRendered := false
	for _, blk := range decEditing.Blocks {
		if blk.Line == 2 && blk.Label == "引用块" {
			stillRendered = true
			break
		}
	}
	if !stillRendered {
		t.Fatalf("expected blockquote block to remain rendered while editing in-place")
	}

	// 4. Esc 退出引用原地编辑态
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if uiState.QuoteLine != -1 {
		t.Fatalf("expected Esc to close QuoteEditor, got QuoteLine=%d", uiState.QuoteLine)
	}
}

func TestReconcileBufferMigratesQuoteLine(t *testing.T) {
	md := strings.Join([]string{
		"前文",
		"",
		"> 普通引用第一行",
	}, "\n")
	buf := editor.NewBuffer(md)
	uiState := NewInteractiveState()
	uiState.ReconcileBuffer(buf)
	uiState.OpenQuoteEditor(2, "普通引用第一行", 0)

	buf.Edit(editor.Edit{Start: 0, End: 0, Text: "第一行\n第二行\n"})
	uiState.ReconcileBuffer(buf)

	if uiState.QuoteLine != 4 {
		t.Fatalf("expected QuoteLine migrated from 2 to 4 after inserting 2 lines above, got %d", uiState.QuoteLine)
	}
}

func TestTableNeverRevertsToMarkdownWhenCaretInside(t *testing.T) {
	md := strings.Join([]string{
		"前文",
		"",
		"| 列 A | 列 B |",
		"| :--- | :--- |",
		"| 1 | 2 |",
	}, "\n")
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	uiState := NewInteractiveState()

	// 无论主光标在表头、分隔行还是数据行，Compute 都必须保持渲染可视化表格，绝不退回 `| ... |` 源码
	for _, ln := range []int{2, 3, 4} {
		off := st.Buffer.Offset(editor.Pos{Line: ln, Col: 2})
		st.Select(off, off)
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		found := false
		for _, blk := range dec.Blocks {
			if blk.Line == 2 && (blk.Label == "可视化表格" || blk.Label == "Visual Table") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected visual table block when caret is on table line %d", ln)
		}
	}
}

func TestHTMLBlockquoteStaysRenderedAndEditsInPlace(t *testing.T) {
	md := strings.Join([]string{
		"前导正文",
		"",
		`<blockquote cite="src">`,
		"  <p>HTML 引用原文</p>",
		"</blockquote>",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	// 光标落入 <blockquote> 区间内时依然保持可视化渲染块，绝不退回原始 HTML 源码
	inBQ := st.Buffer.Offset(editor.Pos{Line: 3, Col: 4})
	st.Select(inBQ, inBQ)
	uiState := NewInteractiveState()

	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)
	applyDec := func() {
		dec := Compute(st, Options{
			BaseFontSize: 15,
			UIState:      uiState,
		})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	decWithCaret := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	hasBQ := false
	for _, blk := range decWithCaret.Blocks {
		if blk.Line == 2 && (blk.Label == "引用块" || blk.Label == "Blockquote") {
			hasBQ = true
			break
		}
	}
	if !hasBQ {
		t.Fatalf("expected HTML <blockquote> to remain rendered even with caret inside")
	}

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		editor.View(c.Key("test-html-bq-ed"), st).Fill().Padding(16, 20)
	}, 900, 620)
	st.Select(0, 0)
	tester.Frame()

	rEdit, ok := tester.Find("HTML 引用原文")
	if !ok {
		t.Fatalf("expected rendered HTML blockquote text, got %v", tester.Texts())
	}
	tester.ClickAt(rEdit.X+16, rEdit.Y+rEdit.H*0.5)
	tester.Frame()
	if uiState.QuoteLine != 2 || uiState.QuoteEditor == nil {
		t.Fatalf("expected QuoteEditor opened in-place at line 2 for HTML blockquote, got QuoteLine=%d", uiState.QuoteLine)
	}
	uiState.QuoteEditor.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "新增 "})
	tester.Frame()

	got := st.Buffer.String()
	if !strings.Contains(got, `<blockquote cite="src">`) || !strings.Contains(got, "</blockquote>") || !strings.Contains(got, "新增 HTML 引用原文") {
		t.Fatalf("expected HTML <blockquote> tags preserved with in-place updated content, got:\n%s", got)
	}
}

func TestNestedMarkdownBlockquoteLineInsertPreservesDepth(t *testing.T) {
	md := strings.Join([]string{
		"> 外层第一行",
		">> 内层嵌套行",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0)
	uiState := NewInteractiveState()

	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)
	applyDec := func() {
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		editor.View(c.Key("test-nested-bq-ed"), st).Fill().Padding(16, 20)
	}, 900, 620)
	tester.Frame()

	r1, ok := tester.Find("外层第一行")
	if !ok {
		t.Fatalf("expected outer quote line visible, got %v", tester.Texts())
	}
	tester.ClickAt(r1.X+10, r1.Y+r1.H*0.5)
	tester.Frame()
	if uiState.QuoteLine != 0 || uiState.QuoteEditor == nil {
		t.Fatalf("expected QuoteEditor opened at line 0, got %d", uiState.QuoteLine)
	}
	// 在第一行后插入新外层行，原本第二行的 ">> 内层嵌套行"（子编辑器中为 "> 内层嵌套行"）不得丢失或被错误改写层级
	off := uiState.QuoteEditor.Buffer.Offset(editor.Pos{Line: 0, Col: len("外层第一行")})
	uiState.QuoteEditor.Buffer.Edit(editor.Edit{Start: off, End: off, Text: "\n插入的外层第二行"})
	tester.Frame()

	if st.Buffer.LineCount() < 3 {
		t.Fatalf("expected 3 lines after insert, got %d (%q)", st.Buffer.LineCount(), st.Buffer.String())
	}
	if st.Buffer.Line(0) != "> 外层第一行" || st.Buffer.Line(1) != "> 插入的外层第二行" || st.Buffer.Line(2) != ">> 内层嵌套行" {
		t.Fatalf("unexpected nested blockquote sync result:\n%s", st.Buffer.String())
	}
}

func TestBlockquotePixelAlignedAndTableCellInlineVsMathPopoverEditing(t *testing.T) {
	md := strings.Join([]string{
		"前导段落",
		"",
		"> 对应论文: MEDi-SOL",
		"> 期刊: *IEEE JBHI*, DOI: `10.1109/JBHI`",
		"",
		"| 分布族 | 概率密度函数 | 激活 |",
		"| :--- | :--- | :--- |",
		"| Weibull | $\\frac{\\kappa}{b} x$ | `GELU` |",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0)
	uiState := NewInteractiveState()

	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)
	applyDec := func() {
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		editor.View(c.Key("test-continuity-ed"), st).Fill().Padding(16, 20)
	}, 900, 720)
	tester.Frame()

	// 1. 引用块阅读态与编辑态左右文本位置和容器高度保持连贯（不发生 +8px 横移或换行高度骤降）
	qReadRect, ok := tester.Find("对应论文: MEDi-SOL")
	if !ok {
		t.Fatalf("expected blockquote text visible in read mode, texts=%v", tester.Texts())
	}
	tester.ClickAt(qReadRect.X+16, qReadRect.Y+qReadRect.H*0.5)
	tester.Frame()
	if uiState.QuoteLine != 2 || uiState.QuoteEditor == nil {
		t.Fatalf("expected QuoteEditor opened in-place at line 2, got QuoteLine=%d", uiState.QuoteLine)
	}
	qCaretRect, ok := uiState.QuoteEditor.Rect(0)
	if !ok {
		t.Fatalf("expected QuoteEditor caret rect")
	}
	// QuoteEditor 渲染后其内文本起始偏移 ed.textX=8 加上 outer Gap(4) 应与阅读态 Padding(0,4,0,8) 对齐（误差 <= 1.5px）
	if qCaretRect.X < 7 || qCaretRect.X > 9.5 {
		t.Fatalf("expected QuoteEditor internal textX ~8px to match read Padding(0,4,0,8), got %v", qCaretRect.X)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	// 2. 普通 / 行内代码单元格：保持单框内 InlineOnly Live Preview 与零边框跳变
	cRect, ok := tester.Find("GELU")
	if !ok {
		t.Fatalf("expected GELU cell visible, texts=%v", tester.Texts())
	}
	tester.ClickAt(cRect.X+4, cRect.Y+cRect.H*0.5)
	tester.Frame()
	if uiState.TableLine != 5 || uiState.TableRow != 0 || uiState.TableCol != 2 || uiState.CellEditor == nil {
		t.Fatalf("expected inline table CellEditor at (0,2), got line=%d row=%d col=%d", uiState.TableLine, uiState.TableRow, uiState.TableCol)
	}
	if uiState.CellUsePopover || uiState.TableCellPopoverOpen {
		t.Fatalf("expected non-math cell to edit inline without popover")
	}
	if uiState.CellDecVer != uiState.CellEditor.Buffer.Version() {
		t.Fatalf("expected InlineOnly Live Preview decorations computed for table CellEditor")
	}
	if bg := uiState.CellEditor.Theme.Background; bg.A != 0 || bg == (ui.Color{}) {
		t.Fatalf("expected transparent CellEditor background, got %+v", bg)
	}

	// 3. 含行内公式的表格单元格（Weibull 概率密度函数）：点击后单元格继续保留渲染公式，同时弹出锚定浮层编辑且 Esc 可关闭
	mathCellRect, ok := tester.Find("Weibull")
	if !ok {
		t.Fatalf("expected Weibull row visible")
	}
	// 向右平移一格点击第 1 列（公式单元格）
	tester.ClickAt(mathCellRect.X+mathCellRect.W+40, mathCellRect.Y+mathCellRect.H*0.5)
	tester.Frame()
	tester.Frame()
	if uiState.TableLine != 5 || uiState.TableRow != 0 || uiState.TableCol != 1 {
		t.Fatalf("expected click on math cell (0,1), got row=%d col=%d", uiState.TableRow, uiState.TableCol)
	}
	if !uiState.CellUsePopover || !uiState.TableCellPopoverOpen || uiState.CellEditor == nil {
		t.Fatalf("expected inline-math cell to open anchored popover editor, usePop=%v open=%v", uiState.CellUsePopover, uiState.TableCellPopoverOpen)
	}
	if !tester.HasText("实时预览") {
		t.Fatalf("expected math cell popover editor hint visible, texts=%v", tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if uiState.TableLine != -1 || uiState.TableCellPopoverOpen {
		t.Fatalf("expected Esc to close math cell popover and table editor, got line=%d open=%v", uiState.TableLine, uiState.TableCellPopoverOpen)
	}
}

func TestGitHubAlertClickNoHeightJump(t *testing.T) {
	md := strings.Join([]string{
		"前导段落",
		"",
		"> [!TIP]",
		"> **学习收获**: 通过本次复刻，你将掌握如何把一套基于 SQLAlchemy 的业务系统，在保持 API 接口行为 100% 不变的前提下，用现代 Tortoise ORM 进行等价且更优雅的重构。",
		"",
		"后随段落",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0)
	uiState := NewInteractiveState()

	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)
	applyDec := func() {
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		editor.View(c.Key("test-alert-jump-ed"), st).Fill().Padding(16, 20)
	}, 960, 620)
	tester.Frame()
	tester.Frame()

	hdrRead, ok := tester.Find("Tip")
	if !ok {
		t.Fatalf("expected Tip header visible, texts=%v", tester.Texts())
	}
	fullBodyText := "学习收获: 通过本次复刻，你将掌握如何把一套基于 SQLAlchemy 的业务系统，在保持 API 接口行为 100% 不变的前提下，用现代 Tortoise ORM 进行等价且更优雅的重构。"
	bodyRead, ok := tester.Find(fullBodyText)
	if !ok {
		t.Fatalf("expected Tip body visible, texts=%v", tester.Texts())
	}
	line5Off := st.Buffer.Offset(editor.Pos{Line: 5, Col: 0})
	afterRead, ok := st.Rect(line5Off)
	if !ok {
		t.Fatalf("expected following paragraph rect before click")
	}
	if uiState.alertFit.readH <= 0 {
		t.Fatalf("expected readH recorded before click, got %v", uiState.alertFit.readH)
	}

	tester.ClickAt(bodyRead.X+24, bodyRead.Y+min(bodyRead.H*0.25, 10))
	tester.Frame()
	if afterFrame1, okF1 := st.Rect(line5Off); okF1 {
		if dy1 := math.Abs(float64(afterFrame1.Y - afterRead.Y)); dy1 > 2.5 {
			t.Fatalf("expected following paragraph Y stable on frame 1 (no phantom wrap): read=%.2f frame1=%.2f (dy=%.2f, readH=%.2f)",
				afterRead.Y, afterFrame1.Y, dy1, uiState.alertFit.readH)
		}
	}
	tester.Frame()

	if uiState.AlertLine != 2 || uiState.AlertEditor == nil {
		t.Fatalf("expected AlertEditor opened at line 2, got AlertLine=%d", uiState.AlertLine)
	}
	hdrEdit, ok := tester.Find("Tip")
	if !ok {
		t.Fatalf("expected Tip header visible in edit mode")
	}
	afterEdit, ok := st.Rect(line5Off)
	if !ok {
		t.Fatalf("expected following paragraph rect in edit mode")
	}
	if dy := math.Abs(float64(hdrEdit.Y - hdrRead.Y)); dy > 0.75 {
		t.Fatalf("expected Tip header Y unchanged on click: read=%.2f edit=%.2f (dy=%.2f)", hdrRead.Y, hdrEdit.Y, dy)
	}
	if dy := math.Abs(float64(afterEdit.Y - afterRead.Y)); dy > 2.5 {
		t.Fatalf("expected following paragraph Y stable (no height jump/phantom line): read=%.2f edit=%.2f (dy=%.2f, readH=%.2f)",
			afterRead.Y, afterEdit.Y, dy, uiState.alertFit.readH)
	}
	endRect, ok := uiState.AlertEditor.Rect(uiState.AlertEditor.Buffer.Len())
	if !ok {
		t.Fatalf("expected AlertEditor end rect")
	}
	actualEdH := endRect.Y + endRect.H
	if dh := math.Abs(float64(actualEdH - uiState.alertFit.readH)); dh > 2.5 {
		t.Fatalf("expected AlertEditor height ~ readH: actual=%.2f read=%.2f (dh=%.2f)", actualEdH, uiState.alertFit.readH, dh)
	}
	if uiState.alertFit.fixCount > 2 {
		t.Fatalf("expected Alert FitContent guard fixCount <= 2, got %d", uiState.alertFit.fixCount)
	}
	tester.Advance(400 * time.Millisecond)
	tester.Frame()
	if tester.FramePending() {
		t.Fatalf("expected Alert FitContent guard to settle with no idle animation loop")
	}
}

func TestTableSelectedCellHasNoHighlight(t *testing.T) {
	md := strings.Join([]string{
		"| 分布族 | 参数范围 | 激活函数 |",
		"| :--- | :--- | :--- |",
		"| Weibull | b > 0 | GELU |",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(0, 0)
	uiState := NewInteractiveState()

	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)
	applyDec := func() {
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		editor.View(c.Key("test-table-no-hi-ed"), st).Fill().Padding(16, 20)
	}, 900, 500)
	tester.Frame()
	tester.Frame()

	cellRect, ok := tester.Find("Weibull")
	if !ok {
		t.Fatalf("expected table cell visible, texts=%v", tester.Texts())
	}
	// 记录未选中状态下单元格内部左侧留白背景色，随后点击进入原地编辑并比对像素不应出现蓝色高亮填充/边框
	sampleX := int(cellRect.X - 6)
	sampleY := int(cellRect.Y + cellRect.H*0.5)
	if sampleX < 0 {
		sampleX = int(cellRect.X + 2)
	}
	beforeImg := tester.Image()
	beforeBg := beforeImg.RGBAAt(sampleX, sampleY)

	tester.ClickAt(cellRect.X+4, cellRect.Y+cellRect.H*0.5)
	tester.Frame()
	tester.Frame()

	if uiState.TableLine != 0 || uiState.TableRow != 0 || uiState.TableCol != 0 || uiState.CellEditor == nil {
		t.Fatalf("expected CellEditor opened at (0,0), got line=%d row=%d col=%d", uiState.TableLine, uiState.TableRow, uiState.TableCol)
	}
	afterImg := tester.Image()
	afterBg := afterImg.RGBAAt(sampleX, sampleY)
	if afterBg != beforeBg {
		t.Fatalf("expected selected/editing table cell to have no highlight background or border at (%d,%d): before=%+v after=%+v",
			sampleX, sampleY, beforeBg, afterBg)
	}
	uiState.CellEditor.Buffer.Edit(editor.Edit{Start: uiState.CellEditor.Buffer.Len(), End: uiState.CellEditor.Buffer.Len(), Text: "+"})
	tester.Frame()
	if !strings.Contains(st.Buffer.Line(2), "Weibull+") {
		t.Fatalf("expected inline table cell edit to still sync cleanly, got %q", st.Buffer.Line(2))
	}
}

func TestDisplayMathHatSubscriptBaselineAlignment(t *testing.T) {
	md := strings.Join([]string{
		"$$",
		`\text{MAE} = \frac{1}{n} \sum_{i=1}^{n} \left| t_i - \hat{t}_i \right|`,
		"$$",
		"",
		"$$",
		`\text{C-index} = \frac{\sum_{t_j > t_i} \mathbb{1}(\hat{t}_j > \hat{t}_i)}{\sum_{t_j > t_i} 1}`,
		"$$",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(len(md), len(md))
	uiState := NewInteractiveState()
	dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	st.SetReplacements(dec.Replacements)
	st.SetBlocks(dec.Blocks)
	st.SetLineStyles(dec.LineStyles)

	tester := ui.NewTester(func(c *ui.Context) {
		editor.View(c.Key("test-math-ed"), st).Fill().Padding(16, 20)
	}, 900, 520)
	tester.Frame()

	// 1. \mathbb{1} 渲染为双线体 𝟙，且不得出现独立文本控件 '^'（由矢量路径绘制）
	foundIndicator := false
	var hatTBnds, subIBnds ui.Rect
	var hasHatT, hasSubI bool
	for _, info := range tester.AccessAll() {
		if strings.ContainsRune(info.Name, '𝟙') {
			foundIndicator = true
		}
		if info.Name == "^" {
			t.Fatalf("expected \\hat to be vector-drawn without a standalone '^' text element")
		}
		if info.Name == "t" && !hasHatT && info.Bounds.Y > 0 && info.Bounds.Y < 160 {
			hatTBnds = info.Bounds
			hasHatT = true
		}
		if info.Name == "i" && !hasSubI && info.Bounds.Y > 0 && info.Bounds.Y < 160 {
			subIBnds = info.Bounds
			hasSubI = true
		}
	}
	if !foundIndicator {
		t.Fatalf("expected \\mathbb{1} to render '𝟙', texts=%v", tester.Texts())
	}
	if !hasHatT || !hasSubI {
		t.Fatalf("expected separate 't' and 'i' elements for \\hat{t}_i, hasHatT=%v hasSubI=%v texts=%v", hasHatT, hasSubI, tester.Texts())
	}
	tCenterY := hatTBnds.Y + hatTBnds.H*0.5
	iCenterY := subIBnds.Y + subIBnds.H*0.5
	if iCenterY <= tCenterY {
		t.Fatalf("expected subscript 'i' in \\hat{t}_i to sit BELOW 't' center (not floating as superscript): tBounds=%+v iBounds=%+v", hatTBnds, subIBnds)
	}
}

func TestBlockquoteInlineCodeSizeAndPillParityOnClick(t *testing.T) {
	md := "> 把常用配置收进 `Ctrl + Shift + P` 与 `Ctrl + ,`，把画布完全还给文字本身。\n\n正文"

	// 1. 阅读态下开启 MatchEditorInlineCode 后行内代码与子编辑器字号一致（无 0.90 缩小倍率）且带圆角 r=4
	spans, _ := buildInlineRichSpans("把常用配置收进 `Ctrl + Shift + P` 与 `Ctrl + ,`，把画布完全还给文字本身。", inlineRichOpts{
		FontFamily:            "Consolas",
		FontSize:              15,
		MatchEditorInlineCode: true,
	})
	var foundCodeSpan bool
	for _, sp := range spans {
		if sp.Text == "Ctrl + Shift + P" {
			foundCodeSpan = true
			if sp.Size != 15 || sp.Font != "Consolas" || sp.Radius != 4 || sp.PaddingX != 0 || sp.PaddingY != 0 {
				t.Fatalf("expected inline code span to match sub-editor font/size/advance with radius=4, got Size=%v Font=%q Radius=%v PaddingX=%v PaddingY=%v", sp.Size, sp.Font, sp.Radius, sp.PaddingX, sp.PaddingY)
			}
		}
	}
	if !foundCodeSpan {
		t.Fatalf("expected inline code span for Ctrl + Shift + P")
	}

	// 2. 点击进入引用块原地编辑后，ed.TextBackgrounds 为空（不再绘制全行高直角块），改为 QuoteCodeBgs 圆角胶囊
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(len(md), len(md))
	uiState := NewInteractiveState()
	lastVer := uint64(0)
	lastCaret := -1
	lastUIRev := uint64(0)
	applyDec := func() {
		dec := Compute(st, Options{
			FontFamily:   "Consolas",
			BaseFontSize: 15,
			UIState:      uiState,
		})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	applyDec()

	tester := ui.NewTester(func(c *ui.Context) {
		caret := st.Selection().Head
		ver := st.Buffer.Version()
		if ver != lastVer || caret != lastCaret || uiState.Rev != lastUIRev {
			applyDec()
			lastVer = ver
			lastCaret = caret
			lastUIRev = uiState.Rev
		}
		editor.View(c.Key("test-quote-ed"), st).Fill().Padding(16, 20)
	}, 860, 260)
	tester.Frame()

	var quoteTextRect ui.Rect
	for _, info := range tester.AccessAll() {
		if strings.Contains(info.Name, "Ctrl + Shift + P") {
			quoteTextRect = info.Bounds
			break
		}
	}
	if quoteTextRect.W <= 0 || quoteTextRect.H <= 0 {
		t.Fatalf("expected non-empty blockquote text bounds, got %+v", quoteTextRect)
	}

	tester.ClickAt(quoteTextRect.X+quoteTextRect.W*0.3, quoteTextRect.Y+quoteTextRect.H*0.5)
	tester.Frame()
	tester.Frame()

	if uiState.QuoteLine != 0 || uiState.QuoteEditor == nil {
		t.Fatalf("expected QuoteEditor opened in place, line=%d ed=%v", uiState.QuoteLine, uiState.QuoteEditor)
	}
	if len(uiState.QuoteEditor.TextBackgrounds) != 0 {
		t.Fatalf("expected QuoteEditor.TextBackgrounds cleared to avoid full-row square highlight, got %d", len(uiState.QuoteEditor.TextBackgrounds))
	}
	if len(uiState.QuoteCodeBgs) != 2 {
		t.Fatalf("expected 2 QuoteCodeBgs rounded pills cached, got %d", len(uiState.QuoteCodeBgs))
	}

	bg0 := uiState.QuoteCodeBgs[0]
	r0, ok0 := uiState.QuoteEditor.Rect(bg0.Start)
	r1, ok1 := uiState.QuoteEditor.Rect(bg0.End)
	if !ok0 || !ok1 || r1.X <= r0.X || r0.H <= 0 {
		t.Fatalf("expected valid QuoteEditor rects for first code pill, ok0=%v ok1=%v r0=%+v r1=%+v", ok0, ok1, r0, r1)
	}

	startRect, okS := uiState.QuoteEditor.Rect(0)
	endRect, okE := uiState.QuoteEditor.Rect(uiState.QuoteEditor.Buffer.Len())
	if !okS || !okE {
		t.Fatalf("expected valid QuoteEditor start/end rects, okS=%v okE=%v", okS, okE)
	}
	editW := endRect.X - startRect.X

	var readRunW float32
	measureTester := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).AlignItems(ui.Start).Children(func() {
			rt := ui.RichText(c, spans...).Font("Consolas").FontSize(15).FixedLineHeight(25)
			if r := rt.LayoutBounds(); r.W > 0 {
				readRunW = r.W
			}
		})
	}, 1200, 120)
	measureTester.Frame()
	measureTester.Frame()
	if readRunW <= 0 {
		t.Fatalf("expected positive measured readRunW, got %v", readRunW)
	}
	if math.Abs(float64(editW-readRunW)) > 2.5 {
		t.Fatalf("expected blockquote text width to remain stable on entering edit mode (no shrinking): readRunW=%.2f editW=%.2f (diff=%.2f)", readRunW, editW, editW-readRunW)
	}
}

func TestDisplayMathDualScriptNoOverlapAndOperatorSpacing(t *testing.T) {
	md := strings.Join([]string{
		"$$",
		`I_{\text{inter}}^{(1)} = \text{Concat}(l_0^{(1)}, l_1^{(1)})`,
		"$$",
	}, "\n")

	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(len(md), len(md))
	uiState := NewInteractiveState()
	dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
	st.SetReplacements(dec.Replacements)
	st.SetBlocks(dec.Blocks)
	st.SetLineStyles(dec.LineStyles)

	tester := ui.NewTester(func(c *ui.Context) {
		editor.View(c.Key("test-dual-script"), st).Fill().Padding(16, 20)
	}, 960, 400)
	tester.Frame()

	var iBnd, interBnd, eqBnd, concatBnd, zeroBnd ui.Rect
	var sups []ui.Rect
	for _, info := range tester.AccessAll() {
		switch info.Name {
		case "I":
			if iBnd.W == 0 {
				iBnd = info.Bounds
			}
		case "inter":
			interBnd = info.Bounds
		case "(1)":
			sups = append(sups, info.Bounds)
		case "=":
			eqBnd = info.Bounds
		case "Concat":
			concatBnd = info.Bounds
		case "0":
			zeroBnd = info.Bounds
		}
	}
	if iBnd.W == 0 || interBnd.W == 0 || eqBnd.W == 0 || concatBnd.W == 0 || zeroBnd.W == 0 || len(sups) < 2 {
		t.Fatalf("missing math elements: i=%+v inter=%+v eq=%+v concat=%+v zero=%+v sups=%v texts=%v",
			iBnd, interBnd, eqBnd, concatBnd, zeroBnd, sups, tester.Texts())
	}

	// 1. 上标 (1) 不得压住斜体字母 I，且上下标垂直分列而不重叠
	if sups[0].X < iBnd.X+iBnd.W-0.5 {
		t.Fatalf("expected italic correction so superscript %+v does not overlap italic I %+v", sups[0], iBnd)
	}
	if sups[0].Y+sups[0].H > interBnd.Y+1 {
		t.Fatalf("expected stacked superscript %+v above subscript %+v", sups[0], interBnd)
	}

	// 2. 二元运算符 = 左右保留内边距（不得紧贴 Concat）
	if eqBnd.W < 16 {
		t.Fatalf("expected horizontal padding around '=' operator, got bounds=%+v (Concat=%+v)", eqBnd, concatBnd)
	}

	// 3. 纯文本双上下标 l_0^{(1)} 也应垂直堆叠而非横向并排重叠
	if zeroBnd.Y < sups[1].Y+sups[1].H-1 {
		t.Fatalf("expected l_0^{(1)} subscript '0' (%+v) to stack below superscript '(1)' (%+v)", zeroBnd, sups[1])
	}
}

func TestImageEightDirectionResizeCanEnlargeBeyond680(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "arch.png")
	rgba := image.NewRGBA(image.Rect(0, 0, 1440, 982))
	for y := 0; y < 982; y += 8 {
		rgba.SetRGBA(10, y, color.RGBA{R: 60, G: 130, B: 230, A: 255})
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, rgba); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	md := `<p align="left"><img src="arch.png" width="300" /></p>` + "\n\n正文"
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(len(md), len(md))
	uiState := NewInteractiveState()
	var modCount int
	var assetEpoch atomic.Uint64
	computeOpts := func() Options {
		return Options{
			BaseFontSize:  15,
			ViewportWidth: 1200,
			BaseDir:       dir,
			UIState:       uiState,
			OnModify:      func() { modCount++ },
			OnAssetLoaded: func() { assetEpoch.Add(1) },
		}
	}
	dec := Compute(st, computeOpts())
	st.SetReplacements(dec.Replacements)
	st.SetBlocks(dec.Blocks)
	st.SetLineStyles(dec.LineStyles)

	lastVer := st.Buffer.Version()
	lastRev := uiState.Rev
	lastAsset := assetEpoch.Load()
	tester := ui.NewTester(func(c *ui.Context) {
		curAsset := assetEpoch.Load()
		if st.Buffer.Version() != lastVer || uiState.Rev != lastRev || curAsset != lastAsset {
			d := Compute(st, computeOpts())
			st.SetReplacements(d.Replacements)
			st.SetBlocks(d.Blocks)
			st.SetLineStyles(d.LineStyles)
			lastVer = st.Buffer.Version()
			lastRev = uiState.Rev
			lastAsset = curAsset
		}
		editor.View(c.Key("test-img-resize"), st).Fill()
	}, 1200, 900)

	// 等待异步图片解码完成
	loaded := false
	for i := 0; i < 60; i++ {
		tester.Frame()
		if tester.HasText("1440×982") {
			loaded = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !loaded {
		t.Fatalf("timed out waiting for async PNG decode, texts=%v", tester.Texts())
	}

	capInfo, ok := tester.Access("1440×982")
	if !ok {
		t.Fatalf("expected resolution caption bounds")
	}
	// 左对齐图片宽度=300px 时，高度≈205px，右侧边框 X 位于 leftEdge+300
	frameTop := float32(6)
	frameBot := capInfo.Bounds.Y - 4
	frameLeft := float32(8)
	if capInfo.Bounds.X > 12 {
		frameLeft = capInfo.Bounds.X
	}
	rightX := frameLeft + 300 + 3
	midY := (frameTop + frameBot) * 0.5

	// 1. 验证右侧边多步递增拖拽放大可突破 680px 限制，且 DragImgTargetW 全程单调递增无抖动回弹
	tester.Move(rightX, midY)
	tester.Frame()
	if cur := tester.Cursor(); cur != ui.CursorResizeEW {
		t.Fatalf("expected CursorResizeEW on right edge (%v,%v), got %v", rightX, midY, cur)
	}
	tester.Press(rightX, midY)
	tester.Frame()
	prevTargetW := uiState.DragImgTargetW
	for _, stepDX := range []float32{180, 380, 520, 620} {
		tester.Move(rightX+stepDX, midY)
		tester.Frame()
		if uiState.DragImgLine != 0 {
			t.Fatalf("drag capture lost mid-drag at stepDX=%v: DragImgLine=%d", stepDX, uiState.DragImgLine)
		}
		if uiState.DragImgTargetW <= prevTargetW {
			t.Fatalf("expected monotonic DragImgTargetW at stepDX=%v, prev=%v cur=%v", stepDX, prevTargetW, uiState.DragImgTargetW)
		}
		prevTargetW = uiState.DragImgTargetW
	}
	tester.Release(rightX+620, midY)
	tester.Frame()
	for i := 0; i < 40 && uiState.ImgAnimLine >= 0; i++ {
		time.Sleep(16 * time.Millisecond)
		tester.Frame()
	}

	updatedSrc := st.Buffer.Line(0)
	if !strings.Contains(updatedSrc, `width="920"`) {
		t.Fatalf("expected dragging right edge by +620px from 300px to persist width > 680 (around 920), got %q", updatedSrc)
	}

	// 2. 验证顶部边 CursorResizeNS（四面八方拖拽）
	tester.Frame()
	capInfo2, _ := tester.Access("1440×982")
	topY := float32(9)
	midX := frameLeft + 460
	tester.Move(midX, topY)
	tester.Frame()
	if cur := tester.Cursor(); cur != ui.CursorResizeNS {
		t.Fatalf("expected CursorResizeNS on top edge (%v,%v), got %v", midX, topY, cur)
	}
	// 底角 CursorResizeNWSE
	cornerY := capInfo2.Bounds.Y - 10
	cornerX := frameLeft + 920
	tester.Move(cornerX, cornerY)
	tester.Frame()
	if cur := tester.Cursor(); cur != ui.CursorResizeNWSE {
		t.Fatalf("expected CursorResizeNWSE on SE corner (%v,%v), got %v", cornerX, cornerY, cur)
	}
	if modCount == 0 {
		t.Fatalf("expected OnModify invoked after image resize")
	}
}

func TestImageCenterWidthContinuityAndCrossAvailWDrag(t *testing.T) {
	// 1. 验证居中宽度分段映射函数跨 availW 连续且可逆（无 2x->1x 突变跳变）
	const startW, availW = float32(300), float32(860)
	atCross := centerWidthFromDelta(startW, availW, (availW-startW)*0.5)
	beforeCross := centerWidthFromDelta(startW, availW, (availW-startW)*0.5-1)
	afterCross := centerWidthFromDelta(startW, availW, (availW-startW)*0.5+1)
	if math.Abs(float64(atCross-availW)) > 0.01 || atCross-beforeCross > 2.01 || afterCross-atCross > 1.01 {
		t.Fatalf("discontinuity around availW: before=%v at=%v after=%v", beforeCross, atCross, afterCross)
	}
	wOut := centerWidthFromDelta(startW, availW, 300) // (860-300)/2=280 后再超出 +20 => 880
	if math.Abs(float64(wOut-880)) > 0.01 {
		t.Fatalf("expected continuous center width 880, got %v", wOut)
	}
	wBack := centerWidthFromDelta(wOut, availW, -300)
	if math.Abs(float64(wBack-startW)) > 0.01 {
		t.Fatalf("expected exact round-trip back to %v, got %v", startW, wBack)
	}

	// 2. 验证指数阻尼 smoothStepWidth：中间步态位于 cur 与 target 之间，dt=0 或 ReduceMotion 直达目标
	step1 := smoothStepWidth(300, 920, 16*time.Millisecond, 0.026, false)
	if !(step1 > 300 && step1 < 920) {
		t.Fatalf("expected damped intermediate width in (300,920), got %v", step1)
	}
	cur := step1
	for i := 0; i < 25; i++ {
		next := smoothStepWidth(cur, 920, 16*time.Millisecond, 0.026, false)
		if next < cur || next > 920 {
			t.Fatalf("expected monotonic convergence cur=%v next=%v", cur, next)
		}
		cur = next
	}
	if math.Abs(float64(cur-920)) > 0.5 {
		t.Fatalf("expected convergence near 920 after animation frames, got %v", cur)
	}
	if got := smoothStepWidth(300, 920, 0, 0.026, false); got != 920 {
		t.Fatalf("expected dt=0 to snap to 920, got %v", got)
	}
	if got := smoothStepWidth(300, 920, 16*time.Millisecond, 0.026, true); got != 920 {
		t.Fatalf("expected ReduceMotion to snap to 920, got %v", got)
	}

	// 3. 验证居中图片在窄视口跨 availW 拖拽（触发滚动条显现）全程不丢失捕获、无回跳抖动
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "arch.png")
	rgba := image.NewRGBA(image.Rect(0, 0, 1440, 982))
	rgba.SetRGBA(10, 10, color.RGBA{R: 60, G: 130, B: 230, A: 255})
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, rgba); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	md := `<p align="center"><img src="arch.png" width="300" /></p>` + "\n\n正文"
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	st.Select(len(md), len(md))
	uiState := NewInteractiveState()
	var assetEpoch atomic.Uint64
	computeOpts := func() Options {
		return Options{
			BaseFontSize:  15,
			ViewportWidth: 720, // availW=684，使 +360px 拖拽在居中条件下跨越 availW 并溢出滚动
			BaseDir:       dir,
			UIState:       uiState,
			OnAssetLoaded: func() { assetEpoch.Add(1) },
		}
	}
	dec := Compute(st, computeOpts())
	st.SetReplacements(dec.Replacements)
	st.SetBlocks(dec.Blocks)
	st.SetLineStyles(dec.LineStyles)

	lastVer := st.Buffer.Version()
	lastRev := uiState.Rev
	lastAsset := assetEpoch.Load()
	tester := ui.NewTester(func(c *ui.Context) {
		curAsset := assetEpoch.Load()
		if st.Buffer.Version() != lastVer || uiState.Rev != lastRev || curAsset != lastAsset {
			d := Compute(st, computeOpts())
			st.SetReplacements(d.Replacements)
			st.SetBlocks(d.Blocks)
			st.SetLineStyles(d.LineStyles)
			lastVer = st.Buffer.Version()
			lastRev = uiState.Rev
			lastAsset = curAsset
		}
		editor.View(c.Key("test-img-center-avail"), st).Fill()
	}, 720, 720)

	loaded := false
	for i := 0; i < 60; i++ {
		tester.Frame()
		if tester.HasText("1440×982") {
			loaded = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !loaded {
		t.Fatalf("timed out waiting for async PNG decode, texts=%v", tester.Texts())
	}

	capInfo, ok := tester.Access("1440×982")
	if !ok {
		t.Fatalf("expected resolution caption bounds")
	}
	centerX := capInfo.Bounds.X + capInfo.Bounds.W*0.5
	midY := (6 + capInfo.Bounds.Y - 4) * 0.5
	rightX := float32(-1)
	for x := centerX + 146; x <= centerX+210; x += 2 {
		tester.Move(x, midY)
		tester.Frame()
		if tester.Cursor() == ui.CursorResizeEW {
			rightX = x + 2
			break
		}
	}
	if rightX < 0 {
		t.Fatalf("failed to locate CursorResizeEW on centered right edge near x=%v..%v, y=%v", centerX+146, centerX+210, midY)
	}
	tester.Move(rightX, midY)
	tester.Frame()
	if cur := tester.Cursor(); cur != ui.CursorResizeEW {
		t.Fatalf("expected CursorResizeEW on centered right edge (%v,%v), got %v", rightX, midY, cur)
	}
	tester.Press(rightX, midY)
	tester.Frame()
	prevW := uiState.DragImgTargetW
	for _, stepDX := range []float32{120, 192, 260, 360} {
		tester.Move(rightX+stepDX, midY)
		tester.Frame()
		if uiState.DragImgLine != 0 {
			t.Fatalf("center drag capture lost across availW at stepDX=%v: DragImgLine=%d", stepDX, uiState.DragImgLine)
		}
		if uiState.DragImgTargetW <= prevW {
			t.Fatalf("expected monotonic centered DragImgTargetW at stepDX=%v, prev=%v cur=%v", stepDX, prevW, uiState.DragImgTargetW)
		}
		prevW = uiState.DragImgTargetW
	}
	if prevW <= 684 {
		t.Fatalf("expected centered drag across availW=684 to exceed 684, got %v", prevW)
	}
	tester.Release(rightX+360, midY)
	tester.Frame()
	if updated := st.Buffer.Line(0); strings.Contains(updated, `width="300"`) {
		t.Fatalf("expected centered cross-availW drag to persist enlarged width, got %q", updated)
	}
}

func TestBlockquoteFollowingBlankLineNoOverlapAndFullHeight(t *testing.T) {
	md := "1. `invoke`\n> 参数\n"
	var spec themes.Spec
	for _, s := range themes.BuiltinSpecs() {
		if s.ID == "lapis" {
			spec = s
			break
		}
	}
	if spec.QuoteBg.A == 0 {
		t.Fatalf("expected lapis theme to have QuoteBg")
	}
	st := &editor.State{
		Buffer:     editor.NewBuffer(md),
		SoftWrap:   true,
		LineHeight: 1.70,
	}
	uiState := NewInteractiveState()

	var bqBounds ui.Rect
	applyDec := func() {
		dec := Compute(st, Options{
			BaseFontSize:      15,
			ThemeSpec:         spec,
			CompactBlankLines: true,
			UIState:           uiState,
		})
		for k := range dec.Blocks {
			if dec.Blocks[k].Line == 1 {
				orig := dec.Blocks[k].Content
				dec.Blocks[k].Content = func(c *ui.Context, e ui.Element, b editor.Block) {
					orig(c, e, b)
					if r := e.LayoutBounds(); r.W > 0 {
						bqBounds = r
					}
				}
			}
		}
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}

	line2Off := st.Buffer.Offset(editor.Pos{Line: 2, Col: 0})
	for _, tc := range []struct {
		name     string
		caretOff int
	}{
		{name: "caret_on_line_0", caretOff: 0},
		{name: "caret_on_blank_line_2", caretOff: line2Off},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bqBounds = ui.Rect{}
			st.Select(tc.caretOff, tc.caretOff)
			applyDec()
			tester := ui.NewTester(func(c *ui.Context) {
				editor.View(c, st).Fill()
			}, 900, 480)
			tester.Frame()
			tester.Frame()
			tester.Frame()

			if bqBounds.W <= 0 || bqBounds.H <= 0 {
				t.Fatalf("expected measured blockquote bounds, got %+v", bqBounds)
			}
			listRect, ok0 := st.Rect(0)
			emptyRect, ok2 := st.Rect(line2Off)
			if !ok0 || !ok2 {
				t.Fatalf("expected valid rects for line 0 (%v) and blank line 2 (%v)", ok0, ok2)
			}
			if bqBounds.Y+bqBounds.H > emptyRect.Y+0.5 {
				t.Fatalf("blockquote block %+v overlaps following blank line %+v", bqBounds, emptyRect)
			}
			if math.Abs(float64(emptyRect.H-listRect.H)) > 1.0 {
				t.Fatalf("expected blank line height (%.2f) to match normal line height (%.2f)", emptyRect.H, listRect.H)
			}
		})
	}
}

func TestBlockquoteSpanAtSkipsCodeFenceAndDetectsMarkdownAlertHTML(t *testing.T) {
	md := strings.Join([]string{
		"前导",
		"> 普通第一行",
		">> 嵌套第二行",
		"",
		"```md",
		"> 代码块内不是引用",
		"```",
		"",
		"> [!TIP]",
		"> 提示第一行",
		"> 提示第二行",
		"",
		`<blockquote cite="src">`,
		"  <p>HTML 引用</p>",
		"</blockquote>",
		"",
		"```md",
		"> 未闭合代码块内不是引用",
	}, "\n")
	buf := editor.NewBuffer(md)

	if _, _, _, _, _, ok := BlockquoteSpanAt(buf, 0); ok {
		t.Fatalf("expected plain line 0 not to be blockquote")
	}
	if first, last, isAlert, body, count, ok := BlockquoteSpanAt(buf, 2); !ok || first != 1 || last != 2 || isAlert || count != 2 || body != "普通第一行\n> 嵌套第二行" {
		t.Fatalf("unexpected plain/nested blockquote result: first=%d last=%d alert=%v count=%d body=%q ok=%v", first, last, isAlert, count, body, ok)
	}
	if _, _, _, _, _, ok := BlockquoteSpanAt(buf, 5); ok {
		t.Fatalf("expected quote-like line inside fenced code block not to match BlockquoteSpanAt")
	}
	if first, last, isAlert, body, count, ok := BlockquoteSpanAt(buf, 10); !ok || first != 8 || last != 10 || !isAlert || count != 2 || body != "提示第一行\n提示第二行" {
		t.Fatalf("unexpected GitHub Alert result: first=%d last=%d alert=%v count=%d body=%q ok=%v", first, last, isAlert, count, body, ok)
	}
	if first, last, isAlert, body, count, ok := BlockquoteSpanAt(buf, 13); !ok || first != 12 || last != 14 || isAlert || count != 1 || body != "HTML 引用" {
		t.Fatalf("unexpected HTML blockquote result: first=%d last=%d alert=%v count=%d body=%q ok=%v", first, last, isAlert, count, body, ok)
	}
	if _, _, _, _, _, ok := BlockquoteSpanAt(buf, 17); ok {
		t.Fatalf("expected quote-like line inside unclosed fenced code block not to match BlockquoteSpanAt")
	}
}

func TestBlockquoteExitFlushesUnsyncedEditsBeforeClosing(t *testing.T) {
	t.Run("quote", func(t *testing.T) {
		st := &editor.State{Buffer: editor.NewBuffer("前\n> 初始\n后\n")}
		uiState := NewInteractiveState()
		uiState.OpenQuoteEditor(1, "初始", 0)
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)

		tester := ui.NewTester(func(c *ui.Context) {
			editor.View(c.Key("bq-flush-q"), st).Fill()
		}, 600, 240)
		tester.Frame()
		tester.Frame()

		ed := uiState.QuoteEditor
		if ed == nil || ed.OnInput == nil {
			t.Fatalf("expected active QuoteEditor with OnInput")
		}
		// Simulate typing + KeyDown arriving before the next render frame.
		end := ed.Buffer.Len()
		ed.Buffer.Edit(editor.Edit{Start: end, End: end, Text: "!"})
		ed.Select(end+1, end+1)
		if !ed.OnInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDown}) {
			t.Fatalf("expected boundary KeyDown to exit QuoteEditor")
		}
		if uiState.QuoteLine != -1 {
			t.Fatalf("expected QuoteEditor closed, got QuoteLine=%d", uiState.QuoteLine)
		}
		if got := st.Buffer.String(); !strings.Contains(got, "> 初始!") {
			t.Fatalf("expected unsynced quote edit flushed before closing, got %q", got)
		}
	})

	t.Run("alert", func(t *testing.T) {
		st := &editor.State{Buffer: editor.NewBuffer("前\n> [!TIP]\n> 提示\n后\n")}
		uiState := NewInteractiveState()
		uiState.OpenAlertEditor(1, "提示", 0)
		dec := Compute(st, Options{BaseFontSize: 15, UIState: uiState})
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)

		tester := ui.NewTester(func(c *ui.Context) {
			editor.View(c.Key("bq-flush-a"), st).Fill()
		}, 600, 240)
		tester.Frame()
		tester.Frame()

		ed := uiState.AlertEditor
		if ed == nil || ed.OnInput == nil {
			t.Fatalf("expected active AlertEditor with OnInput")
		}
		end := ed.Buffer.Len()
		ed.Buffer.Edit(editor.Edit{Start: end, End: end, Text: "?"})
		ed.Select(end+1, end+1)
		if !ed.OnInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDown}) {
			t.Fatalf("expected boundary KeyDown to exit AlertEditor")
		}
		if uiState.AlertLine != -1 {
			t.Fatalf("expected AlertEditor closed, got AlertLine=%d", uiState.AlertLine)
		}
		if got := st.Buffer.String(); !strings.Contains(got, "> 提示?") {
			t.Fatalf("expected unsynced alert edit flushed before closing, got %q", got)
		}
	})
}

func TestFitBlockImageClampsToPaperWidth(t *testing.T) {
	// Plain Markdown 1920x716 image scales proportionally with availW and restores when widened.
	w1200, h1200 := fitBlockImage(1920, 716, imageSpec{}, 1200)
	w800, h800 := fitBlockImage(1920, 716, imageSpec{}, 800)
	w440, h440 := fitBlockImage(1920, 716, imageSpec{}, 440)
	if math.Abs(float64(w1200-1200)) > 0.5 || math.Abs(float64(w800-800)) > 0.5 || math.Abs(float64(w440-440)) > 0.5 {
		t.Fatalf("expected plain image fitted to availW, got 1200->%v 800->%v 440->%v", w1200, w800, w440)
	}
	wantAspect := float64(716) / float64(1920)
	if math.Abs(float64(h800)/float64(w800)-wantAspect) > 0.01 || !(h1200 > h800 && h800 > h440) {
		t.Fatalf("expected preserved aspect ratio, got (%v,%v) (%v,%v) (%v,%v)", w1200, h1200, w800, h800, w440, h440)
	}

	// Explicit HTML width="1200" clamps down to 800 when paper narrows, and expands back to 1200 when widened.
	exp := imageSpec{WidthPx: 1200}
	ew800, eh800 := fitBlockImage(1920, 716, exp, 800)
	if math.Abs(float64(ew800-800)) > 0.5 || math.Abs(float64(eh800)-800*wantAspect) > 1.0 {
		t.Fatalf("expected explicit 1200px image clamped to 800px, got %vx%v", ew800, eh800)
	}
	ew1400, eh1400 := fitBlockImage(1920, 716, exp, 1400)
	if math.Abs(float64(ew1400-1200)) > 0.5 || math.Abs(float64(eh1400)-1200*wantAspect) > 1.0 {
		t.Fatalf("expected explicit 1200px image restored to 1200px on wide paper, got %vx%v", ew1400, eh1400)
	}
}

func TestImageAdaptsWhenViewportNarrows(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "wide.png")
	rgba := image.NewRGBA(image.Rect(0, 0, 1920, 716))
	rgba.SetRGBA(10, 10, color.RGBA{R: 40, G: 120, B: 220, A: 255})
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, rgba); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	for _, tc := range []struct {
		name string
		md   string
	}{
		{name: "markdown", md: "![wide](wide.png)\n\n正文"},
		{name: "explicit_html_width", md: `<img src="wide.png" width="1400" />` + "\n\n正文"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &editor.State{Buffer: editor.NewBuffer(tc.md)}
			st.Select(len(tc.md), len(tc.md))
			uiState := NewInteractiveState()
			var assetEpoch atomic.Uint64
			curW := float32(1100)
			compute := func() {
				d := Compute(st, Options{
					BaseFontSize:  15,
					ViewportWidth: curW,
					BaseDir:       dir,
					UIState:       uiState,
					OnAssetLoaded: func() { assetEpoch.Add(1) },
				})
				st.SetReplacements(d.Replacements)
				st.SetBlocks(d.Blocks)
				st.SetLineStyles(d.LineStyles)
			}
			compute()
			lastAsset := assetEpoch.Load()
			render := func(w float32) float32 {
				curW = w
				compute()
				tester := ui.NewTester(func(c *ui.Context) {
					if a := assetEpoch.Load(); a != lastAsset {
						lastAsset = a
						compute()
					}
					editor.View(c.Key("img-adapt"), st).Fill()
				}, int(w), 720)
				loaded := false
				for i := 0; i < 60; i++ {
					tester.Frame()
					if tester.HasText("1920×716") {
						loaded = true
						break
					}
					time.Sleep(15 * time.Millisecond)
				}
				if !loaded {
					t.Fatalf("timed out waiting for async PNG decode")
				}
				tester.Frame()
				capInfo, ok := tester.Access("1920×716")
				if !ok {
					t.Fatalf("expected resolution caption")
				}
				if capInfo.Bounds.X+capInfo.Bounds.W > w {
					t.Fatalf("image caption clipped right edge at viewport %v: %+v", w, capInfo.Bounds)
				}
				return capInfo.Bounds.Y
			}
			wideY := render(1100)
			narrowY := render(640)
			if narrowY >= wideY {
				t.Fatalf("expected narrower viewport (640) to scale image shorter than 1100: wideY=%v narrowY=%v", wideY, narrowY)
			}
		})
	}
}
