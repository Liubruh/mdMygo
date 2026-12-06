package livepreview

import (
	"strings"
	"testing"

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
