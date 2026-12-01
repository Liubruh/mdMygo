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
