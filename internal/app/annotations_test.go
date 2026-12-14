package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/assets"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo/ui"
)

func TestAppIconEmbeddedPNG(t *testing.T) {
	if len(assets.AppIconPNG) < 100 || !bytes.HasPrefix(assets.AppIconPNG, []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("expected valid embedded PNG app icon, len=%d", len(assets.AppIconPNG))
	}
}

func TestPaperAnnotationsHighlightsFormulaCodeAndHideToggle(t *testing.T) {
	ws := t.TempDir()
	paperPath := filepath.Join(ws, "transformer.md")
	assetsDir := filepath.Join(ws, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pastedImg := filepath.Join(assetsDir, "note-demo.png")
	if err := os.WriteFile(pastedImg, assets.AppIconPNG, 0o644); err != nil {
		t.Fatal(err)
	}

	paper := strings.Join([]string{
		"# Transformer 论文精读",
		"",
		"Multi-head attention allows the model to jointly attend to information.",
		"",
		"$$",
		`\text{Softmax}\left(\frac{QK^T}{\sqrt{d_k}}\right)V`,
		"$$",
		"",
		"```python",
		"scores = q @ k.transpose(-2, -1) / math.sqrt(d_k)",
		"```",
	}, "\n")
	if err := os.WriteFile(paperPath, []byte(paper), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, _ := config.LoadStore(cfgPath)
	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Sidebar.SetPendingRoot(ws)

	if err := ctrl.OpenFileInPlace(paperPath); err != nil {
		t.Fatalf("OpenFileInPlace failed: %v", err)
	}

	// 1. 划选正文段落添加高亮 + Markdown/公式/粘贴图片批注
	start := strings.Index(paper, "Multi-head attention")
	end := start + len("Multi-head attention")
	ctrl.Editor.Select(start, end)
	nText := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, true)
	if nText == nil {
		t.Fatalf("expected text annotation created")
	}
	ctrl.UpdateAnnotationBody(nText.ID, "**多头注意力**推导见下：\n\n$$\n\\frac{1}{\\sqrt{d_k}}\n$$\n\n![批注截图](assets/note-demo.png)")

	// 2. 为数学公式块与代码块添加评价注释
	nMath := ctrl.AnnotateBlock(ctrl.activeTab(), annotations.TargetMath, 4, `\text{Softmax}`)
	ctrl.UpdateAnnotationBody(nMath.ID, "缩放点积避免梯度消失。")
	nCode := ctrl.AnnotateBlock(ctrl.activeTab(), annotations.TargetCode, 8, "python: scores = q @ k")
	ctrl.UpdateAnnotationBody(nCode.ID, "实际工程里需对 mask 位置填 `-1e9`。")
	ctrl.commitActiveAnnotationEdit()

	// 3. 验证即时渲染在开启注释时注入正文高亮底纹，且公式/代码块仍正常渲染
	decVisible := livepreview.Compute(ctrl.Editor, livepreview.Options{
		UIState:         ctrl.LiveUI,
		ShowAnnotations: true,
		Annotations:     ctrl.activeTab().Notes,
		OnAnnotateBlock: func(annotations.TargetKind, int, string) {},
	})
	hasHighlightBg := false
	for _, bg := range decVisible.TextBackgrounds {
		if bg.Start == start && bg.End == end {
			hasHighlightBg = true
		}
	}
	if !hasHighlightBg {
		t.Fatalf("expected text highlight TextBackground when ShowAnnotations=true")
	}

	// 4. 验证「一键隐藏注释」后所有高亮底纹彻底消失
	ctrl.ToggleShowAnnotations()
	if ctrl.currentConfig().ShowAnnotations {
		t.Fatalf("expected ShowAnnotations=false after ToggleShowAnnotations")
	}
	decHidden := livepreview.Compute(ctrl.Editor, livepreview.Options{
		UIState:         ctrl.LiveUI,
		ShowAnnotations: ctrl.currentConfig().ShowAnnotations,
		Annotations:     ctrl.activeTab().Notes,
	})
	for _, bg := range decHidden.TextBackgrounds {
		if bg.Start == start && bg.End == end {
			t.Fatalf("expected highlight TextBackground hidden when ShowAnnotations=false")
		}
	}

	// 5. 验证批注内粘贴的图片受到 Unused Assets 扫描保护，不会被误判为未引用冗余图片
	rep, err := workspace.FindUnusedAssets(ws)
	if err != nil {
		t.Fatalf("FindUnusedAssets error: %v", err)
	}
	if len(rep.UnusedPaths) != 0 {
		t.Fatalf("expected image referenced inside annotation NOT to be flagged unused, got %v", rep.UnusedPaths)
	}

	// 6. 验证重新打开同一篇论文后，3 条批注（段落 + 公式 + 代码）自动从伴生文件恢复，且原论文 .md 未被污染
	diskPaper, _ := os.ReadFile(paperPath)
	if string(diskPaper) != paper {
		t.Fatalf("original paper markdown file should remain untouched")
	}
	ctrl2 := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl2.BackupDir = t.TempDir()
	if err := ctrl2.OpenFileInPlace(paperPath); err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	ctrl2.ensureTabAnnotationsLoaded(ctrl2.activeTab())
	if len(ctrl2.activeTab().Notes) != 3 {
		t.Fatalf("expected 3 persisted annotations after reopen, got %d", len(ctrl2.activeTab().Notes))
	}
}

func TestCodeSnippetMathSubFormulaAnnotationsAndFocusModeExit(t *testing.T) {
	ws := t.TempDir()
	docPath := filepath.Join(ws, "study.md")
	src := strings.Join([]string{
		"# 第一段",
		"",
		"```go",
		"func add(a, b int) int {",
		"    return a + b",
		"}",
		"```",
		"",
		"$$",
		`\text{Loss} = \frac{1}{N}\sum_{i=1}^N (y_i - \hat{y}_i)^2`,
		"$$",
		"",
		"最后一段说明文字。",
	}, "\n")
	if err := os.WriteFile(docPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}
	tab := ctrl.activeTab()

	// Bug 4: 选中代码块内部片段直接评注
	tab.LiveUI.OpenCodeEditor(2, "go", "func add(a, b int) int {\n    return a + b\n}")
	sess := tab.LiveUI.CodeSessions[2]
	codeText := sess.State.Buffer.String()
	sIdx := strings.Index(codeText, "return a + b")
	sess.State.Select(sIdx, sIdx+len("return a + b"))
	nCode := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorBlue, true)
	if nCode == nil || nCode.Kind != annotations.TargetCode || nCode.Quote != "return a + b" {
		t.Fatalf("expected selected code snippet annotation, got %+v", nCode)
	}

	// Bug 7: 聚焦模式点击代码块后，再点击主编辑器其他段落，CodeLine 自动清除并重新聚焦到新段落
	tab.LiveUI.CodeLine = 2
	lastParaOff := strings.Index(src, "最后一段说明文字。")
	tab.Editor.Select(lastParaOff, lastParaOff)
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown})
	if tab.LiveUI.CodeLine != -1 {
		t.Fatalf("expected CodeLine cleared on main editor click, got %d", tab.LiveUI.CodeLine)
	}
	fStart, fEnd := currentFocusBlockLines(tab)
	if fStart != 12 || fEnd != 12 {
		t.Fatalf("expected Focus Mode shifted to last paragraph line 12, got [%d, %d]", fStart, fEnd)
	}

	// Bug 5: 在数学公式编辑器内划选子公式片段直接批注
	tab.LiveUI.OpenMathEditor(8, `\text{Loss} = \frac{1}{N}\sum_{i=1}^N (y_i - \hat{y}_i)^2`)
	mBuf := tab.LiveUI.MathEditor.Buffer.String()
	mIdx := strings.Index(mBuf, `\frac{1}{N}`)
	tab.LiveUI.MathEditor.Select(mIdx, mIdx+len(`\frac{1}{N}`))
	nMath := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorPurple, true)
	if nMath == nil || nMath.Kind != annotations.TargetMath || nMath.Quote != `\frac{1}{N}` {
		t.Fatalf("expected selected sub-formula annotation, got %+v", nMath)
	}
}

func TestFindHighlightInCodeBlockAndCenteredScrollOnShrunkWindow(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 40; i++ {
		sb.WriteString("这是一段普通正文用于制造足够滚动高度。\n\n")
	}
	sb.WriteString("```go\nfunc targetSymbol() {\n    println(\"ok\")\n}\n```\n")
	for i := 0; i < 30; i++ {
		sb.WriteString("底部补充段落。\n\n")
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New(sb.String(), "find_test.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	// 用较小（缩小后）的窗口高度 340px 渲染并触发 Ctrl+F 查找代码块内的 targetSymbol
	tester := ui.NewTester(ctrl.View, 680, 340)
	tester.Frame()

	ctrl.openFindOverlay(false)
	ctrl.Query = "targetSymbol"
	ctrl.recomputeFindMatches()
	if len(ctrl.findMatches) != 1 {
		t.Fatalf("expected 1 find match inside code block, got %d", len(ctrl.findMatches))
	}
	ctrl.jumpToCurrentFindMatch()
	tester.Frame()

	// 1. 验证代码块内嵌编辑器收到了 Ctrl+F 高亮底纹（而非完全空白）
	tab := ctrl.activeTab()
	pos := tab.Editor.Buffer.Pos(ctrl.findMatches[0].Start)
	openLine, ok := findEnclosingCodeFenceLine(tab.Editor.Buffer, pos.Line)
	if !ok {
		t.Fatalf("expected match line %d inside fenced code block", pos.Line)
	}
	sess := tab.LiveUI.CodeSessions[openLine]
	if sess == nil || len(sess.State.TextBackgrounds) == 0 {
		t.Fatalf("expected Ctrl+F highlight TextBackgrounds inside embedded code block session")
	}

	// 2. 验证跳转滚动位置按缩小后的视口高度居中（非固定 top-96 贴顶）
	scrollY := tab.Editor.ScrollY()
	lineTop := tab.Editor.LineTop(openLine)
	if scrollY <= 0 {
		t.Fatalf("expected scrolled down to match, got scrollY=%v", scrollY)
	}
	visualY := lineTop - scrollY
	if visualY < 96 {
		t.Fatalf("expected match centered below floating find bar (>=96px), got visualY=%v (viewH=%v)", visualY, tab.lastViewportH)
	}
}

func TestRedesignedAnnotationSelectionBarAndLivePreviewPanel(t *testing.T) {
	ws := t.TempDir()
	docPath := filepath.Join(ws, "paper.md")
	src := strings.Join([]string{
		"# 注意力机制精读笔记",
		"",
		"在论文精读场景下，读者常常需要对关键结论做零侵入式的伴生高亮与富文本批注。",
		"",
		"$$",
		`\text{Attention}(Q, K, V) = \text{softmax}\left(\frac{QK^T}{\sqrt{d_k}}\right)V`,
		"$$",
		"",
		"侧边栏、即时渲染与批注抽屉均运行在独立的 safeguard 异常隔离边界内。",
	}, "\n")
	if err := os.WriteFile(docPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}

	// 添加两条批注（含行内公式 + 块级分式/根号公式）
	s1 := strings.Index(src, "零侵入式的伴生高亮与富文本批注")
	ctrl.Editor.Select(s1, s1+len("零侵入式的伴生高亮与富文本批注"))
	n1 := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, false)
	ctrl.UpdateAnnotationBody(n1.ID, "伴生 JSON 存在 `.mdmygo/` 下，绝不污染原始论文。")

	n2 := ctrl.AnnotateBlock(ctrl.activeTab(), annotations.TargetMath, 4, `Attention(Q, K, V) = softmax(QK^T / sqrt(d_k)) V`)
	ctrl.UpdateAnnotationBody(n2.ID, "缩放因子 $\\frac{1}{\\sqrt{d_k}}$ 用于避免点积方差增大导致梯度消失。\n\n$$\n\\text{Var}(q \\cdot k) = d_k\n$$")
	ctrl.commitActiveAnnotationEdit()

	// 验证 SplitNoteBlocks 正确拆分为段落块 + 块级公式块
	blks := livepreview.SplitNoteBlocks(n2.Body)
	if len(blks) != 2 || blks[0].Kind != livepreview.NoteBlockPara || blks[1].Kind != livepreview.NoteBlockMath {
		t.Fatalf("expected 2 blocks (para + math), got %+v", blks)
	}

	// 仅编辑第一块（段落），验证第二块公式保留在 NoteEditSuffix 中持续实时渲染
	ctrl.beginEditAnnotationBlock(*ctrl.findNoteByID(ctrl.activeTab(), n2.ID), 0)
	if !strings.Contains(ctrl.NoteEditSuffix, `\text{Var}`) {
		t.Fatalf("expected math block preserved in NoteEditSuffix while editing para block, got %q", ctrl.NoteEditSuffix)
	}

	// 同时在正文划选一段文字，同屏验证划选悬浮条 + 右侧即时渲染批注栏
	s2 := strings.Index(src, "safeguard 异常隔离边界")
	ctrl.Editor.Select(s2, s2+len("safeguard 异常隔离边界"))
	ctrl.AnnotationPanelOpen = true

	tester := ui.NewTester(ctrl.View, 1180, 720)
	tester.Frame()
	tester.Frame()

	if _, ok := tester.Access("高亮"); !ok {
		t.Fatalf("expected floating selection bar Highlight icon button")
	}
	if _, ok := tester.Access("高亮并添加批注 (Ctrl+Alt+M)"); !ok {
		t.Fatalf("expected floating selection bar Note icon button")
	}
	if _, ok := tester.Access("批注"); !ok || !tester.HasText("自动保存 · Esc 退出") {
		t.Fatalf("expected redesigned floating selection bar and live-preview annotation panel to render")
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "annotations-redesign.png"), tester)
	}

	// 点击颜色点仅记忆颜色，不直接生成高亮；再点击高亮按钮后使用该记忆色生成高亮
	beforeCount := len(ctrl.activeTab().Notes)
	if err := tester.Click("选择薄荷绿（记忆颜色）"); err != nil {
		t.Fatalf("clicking color dot failed: %v", err)
	}
	tester.Frame()
	if len(ctrl.activeTab().Notes) != beforeCount {
		t.Fatalf("expected clicking color dot NOT to immediately create annotation, got %d -> %d", beforeCount, len(ctrl.activeTab().Notes))
	}
	if got := ctrl.currentConfig().AnnotationColor; got != annotations.ColorGreen {
		t.Fatalf("expected persisted AnnotationColor=green, got %q", got)
	}
	if err := tester.Click("高亮"); err != nil {
		t.Fatalf("clicking Highlight button failed: %v", err)
	}
	tester.Frame()
	if len(ctrl.activeTab().Notes) != beforeCount+1 {
		t.Fatalf("expected Highlight click to create 1 annotation, got %d -> %d", beforeCount, len(ctrl.activeTab().Notes))
	}
	if got := ctrl.activeTab().Notes[len(ctrl.activeTab().Notes)-1].Color; got != annotations.ColorGreen {
		t.Fatalf("expected created annotation to use memorized green color, got %q", got)
	}

	// 按 Esc 提交退出编辑，确认整条批注正文中段落与公式块均完好保留
	ctrl.commitActiveAnnotationEdit()
	updated := ctrl.findNoteByID(ctrl.activeTab(), n2.ID)
	if updated == nil || !strings.Contains(updated.Body, `\text{Var}(q \cdot k) = d_k`) {
		t.Fatalf("expected both para and math block preserved after commit, got %+v", updated)
	}
}

func TestUIOptimizationsV2BreadcrumbsFrontmatterFoldSidebarSearchAndDrawerBacklinks(t *testing.T) {
	ws := t.TempDir()
	docPath := filepath.Join(ws, "arch.md")
	refPath := filepath.Join(ws, "ref.md")
	docContent := strings.Join([]string{
		"---",
		"tags: [gpu, typora]",
		"status: stable",
		"---",
		"# 一、原生渲染架构",
		"",
		"关键结论段落内容。",
		"",
		"## 1.1 增量回写细节",
		"",
		"子章节正文。",
	}, "\n")
	if err := os.WriteFile(docPath, []byte(docContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(refPath, []byte("# 引用文档\n\n参见 [[arch]] 的实现细节。\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Sidebar.SetPendingRoot(ws)
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}

	// 将光标放到第 6 行（Frontmatter 之外的正文段落），让 Frontmatter 以无框属性区呈现
	ctrl.JumpToLine(6)

	// 添加两条不同颜色的批注，验证右页边胶囊、5 色圆点快筛与导出读书笔记
	sOff := strings.Index(docContent, "关键结论段落内容")
	ctrl.Editor.Select(sOff, sOff+len("关键结论段落内容"))
	nYellow := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, false)
	ctrl.UpdateAnnotationBody(nYellow.ID, "第一条黄色批注。")

	sOff2 := strings.Index(docContent, "子章节正文")
	ctrl.Editor.Select(sOff2, sOff2+len("子章节正文"))
	nPurple := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorPurple, false)
	ctrl.UpdateAnnotationBody(nPurple.ID, "第二条紫色批注。")
	ctrl.Editor.Select(sOff, sOff)
	ctrl.AnnotationPanelOpen = true

	tester := ui.NewTester(ctrl.View, 1240, 760)
	tester.Frame()
	tester.Frame()

	// 1. 验证单文档顶栏实时章节面包屑与无框 Frontmatter 属性折叠开关
	if !tester.HasText("§ 一、原生渲染架构") {
		t.Fatalf("expected live heading breadcrumb in single-tab topbar")
	}
	if !tester.HasText("文档属性 (2 项 · 点击折叠)") {
		t.Fatalf("expected inline frontmatter collapsible header")
	}
	ctrl.LiveUI.FrontmatterCollapsed = true
	ctrl.LiveUI.Rev++
	tester.Frame()
	if !tester.HasText("文档属性 (已折叠 2 项 · 点击展开)") {
		t.Fatalf("expected collapsed inline frontmatter header")
	}

	// 2. 验证右侧抽屉 5 色圆点筛选与导出 Markdown 读书笔记
	ctrl.NoteFilterColor = annotations.ColorPurple
	tester.Frame()
	if tester.HasText("第一条黄色批注。") || !tester.HasText("第二条紫色批注。") {
		t.Fatalf("expected 5-color filter to show only purple note")
	}
	ctrl.NoteFilterColor = ""
	exported := ctrl.ExportAnnotationsMarkdown()
	if !strings.Contains(exported, "第一条黄色批注。") || !strings.Contains(exported, "第二条紫色批注。") {
		t.Fatalf("expected exported reading notes markdown to contain all annotations")
	}
	if _, err := os.Stat(filepath.Join(ws, "arch-读书笔记.md")); err != nil {
		t.Fatalf("expected exported reading notes file on disk: %v", err)
	}

	// 3. 验证右侧抽屉「反向链接」页签
	ctrl.RightDrawerTab = "backlinks"
	tester.Frame()
	if !tester.HasText("ref.md") {
		t.Fatalf("expected backlinks tab in right drawer to list ref.md")
	}

	// 4. 验证已移除左侧边栏「搜索」页签，并由 Ctrl+Shift+F 工作区搜索承担跨文件全文检索
	if _, ok := tester.AccessByRole(ui.RoleTab, "搜索"); ok {
		t.Fatalf("expected docked sidebar search tab removed")
	}
	ctrl.OpenWorkspaceSearch()
	ctrl.SetWorkspaceSearchQuery("增量回写")
	tester.Frame()
	if !ctrl.WorkspaceSearchOpen || !tester.HasText("arch.md") {
		t.Fatalf("expected Ctrl+Shift+F workspace search overlay to display hit in arch.md, open=%v texts=%v", ctrl.WorkspaceSearchOpen, tester.Texts())
	}
}

func TestClickAnnotatedParagraphJumpsDirectlyToNote(t *testing.T) {
	ws := t.TempDir()
	docPath := filepath.Join(ws, "notes_click.md")
	src := strings.Join([]string{
		"# 批注点击跳转验证",
		"",
		"第一段包含重要的高亮标注语句，点击此段落应直接定位到第一条批注。",
		"",
		"第二段包含另一条紫色标注语句，用于验证筛选自动放开与切换。",
	}, "\n")
	if err := os.WriteFile(docPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}
	tab := ctrl.activeTab()

	s1 := strings.Index(src, "高亮标注语句")
	ctrl.Editor.Select(s1, s1+len("高亮标注语句"))
	n1 := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, false)
	ctrl.UpdateAnnotationBody(n1.ID, "第一条黄色批注正文。")

	s2 := strings.Index(src, "紫色标注语句")
	ctrl.Editor.Select(s2, s2+len("紫色标注语句"))
	n2 := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorPurple, false)
	ctrl.UpdateAnnotationBody(n2.ID, "第二条紫色批注正文。")
	ctrl.commitActiveAnnotationEdit()

	// 关闭批注抽屉、切到反链页签，并设置会屏蔽 n1 的紫色筛选
	ctrl.AnnotationPanelOpen = false
	ctrl.RightDrawerTab = "backlinks"
	ctrl.NoteFilterColor = annotations.ColorPurple
	ctrl.ActiveAnnotationID = n2.ID
	ctrl.AnnotationScrollPending = false

	// 1. 模拟单击第一段标注高亮内部：应直接打开右侧批注抽屉、切回 notes、清掉冲突筛选并定位到 n1
	clickOff := s1 + len("高亮")
	tab.Editor.Select(clickOff, clickOff)
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, Clicks: 1, X: 220, Y: 140})
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 221, Y: 140})

	if !ctrl.AnnotationPanelOpen {
		t.Fatalf("expected AnnotationPanelOpen=true after clicking annotated paragraph")
	}
	if ctrl.RightDrawerTab != "notes" {
		t.Fatalf("expected RightDrawerTab=notes, got %q", ctrl.RightDrawerTab)
	}
	if ctrl.NoteFilterColor != "" {
		t.Fatalf("expected conflicting NoteFilterColor cleared, got %q", ctrl.NoteFilterColor)
	}
	if ctrl.ActiveAnnotationID != n1.ID {
		t.Fatalf("expected ActiveAnnotationID=%s, got %s", n1.ID, ctrl.ActiveAnnotationID)
	}
	if !ctrl.AnnotationScrollPending {
		t.Fatalf("expected AnnotationScrollPending=true to scroll panel to target note")
	}

	// 2. 模拟在同一段文字里拖拽划选（PointerUp 偏移 > 4px 且存在非空选区），不应误触发切换批注
	ctrl.ActiveAnnotationID = n2.ID
	ctrl.AnnotationScrollPending = false
	tab.Editor.Select(s1, s1+len("高亮标注"))
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, Clicks: 1, X: 200, Y: 140})
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 260, Y: 140})
	if ctrl.ActiveAnnotationID != n2.ID {
		t.Fatalf("expected drag selection NOT to hijack ActiveAnnotationID, got %s", ctrl.ActiveAnnotationID)
	}
}

func TestTableColumnAndRowDragResizeWithoutSnapBack(t *testing.T) {
	src := strings.Join([]string{
		"# 表格拖拽调整列宽与行高",
		"",
		"| 列甲 | 列乙 | 列丙 |",
		"| --- | --- | --- |",
		"| 数据一 | 数据二 | 数据三 |",
		"| 数据四 | 数据五 | 数据六 |",
	}, "\n")

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New(src, "table_drag.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	// 光标放在标题行，使表格以可视化渲染态展示
	ctrl.Editor.Select(0, 0)

	if !ctrl.currentConfig().GlassEffect {
		t.Fatalf("expected default GlassEffect=true for Liquid Glass table popups")
	}

	tester := ui.NewTester(ctrl.View, 1100, 720)
	tester.Frame()
	tester.Frame()

	_, okA := tester.Find("列甲")
	rColB, okB := tester.Find("列乙")
	rColC, okC := tester.Find("列丙")
	_, okR := tester.Find("数据一")
	if !okA || !okB || !okC || !okR {
		t.Fatalf("expected rendered table cells in tester: okA=%v okB=%v okC=%v okR=%v", okA, okB, okC, okR)
	}

	// 1. 拖拽第 0 列右边框（cellBox 左 padding=14，命中带位于 rColB.X-19 .. rColB.X-9）：仅第 0 列加宽，其余列宽不变、整体右移
	colDivX := rColB.X - 14
	colDivY := rColB.Y + rColB.H*0.5
	tester.Move(colDivX, colDivY)
	tester.Press(colDivX, colDivY)
	tester.Move(colDivX+45, colDivY)
	tester.Move(colDivX+90, colDivY)
	tester.Release(colDivX+90, colDivY)
	tester.Frame()
	tester.Frame()

	lay := ctrl.activeTab().LiveUI.TableLayouts[2]
	if lay == nil || len(lay.ColWidths) < 2 {
		t.Fatalf("expected TableLayout with ColWidths for table at line 2, got %+v", lay)
	}
	if lay.ColWidths[0] < 140 {
		t.Fatalf("expected col 0 widened independently without snap-back, got ColWidths=%v", lay.ColWidths)
	}
	if lay.ColWidths[1] != 0 {
		t.Fatalf("expected col 1 width untouched (0=auto), got ColWidths=%v", lay.ColWidths)
	}
	rColC2, _ := tester.Find("列丙")
	if rColC2.X-rColC.X < 80 {
		t.Fatalf("expected downstream col 丙 to shift right by ~90px when col 0 widened, before=%.1f after=%.1f", rColC.X, rColC2.X)
	}

	// 2. 双击第 0 列右边框应将第 0 列列宽贴合内容宽度
	rColB2, _ := tester.Find("列乙")
	dblX := rColB2.X - 14
	dblY := rColB2.Y + rColB2.H*0.5
	tester.ClickAt(dblX, dblY)
	tester.Advance(50 * time.Millisecond)
	tester.ClickAt(dblX, dblY)
	tester.Frame()
	tester.Frame()
	if lay.ColWidths[0] <= 0 || lay.ColWidths[0] >= 140 {
		t.Fatalf("expected double-click on col divider to fit width to content (<140), got ColWidths=%v", lay.ColWidths)
	}

	// 3. 定位表头行底部的横向行高分割线（位于表头文字底与第一行数据文字顶之间的中点）
	rColA2, _ := tester.Find("列甲")
	rRow02, _ := tester.Find("数据一")
	rowDivX := rColA2.X + 20
	rowDivY := (rColA2.Y + rColA2.H + rRow02.Y) * 0.5
	tester.Move(rowDivX, rowDivY)
	tester.Press(rowDivX, rowDivY)
	tester.Move(rowDivX, rowDivY+35)
	tester.Move(rowDivX, rowDivY+70)
	tester.Release(rowDivX, rowDivY+70)
	tester.Frame()
	tester.Frame()

	if lay.RowHeights[-1] < 90 {
		t.Fatalf("expected header row height increased after vertical drag without snap-back, got RowHeights=%v", lay.RowHeights)
	}
}

func TestTablePillMenusAndRowColActions(t *testing.T) {
	src := strings.Join([]string{
		"# 胶囊菜单与原地操作测试",
		"",
		"| 名称 | 分数 |",
		"| --- | --- |",
		"| Ada | 10 |",
		"| Alan | 2 |",
	}, "\n")

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New(src, "table_menu.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Editor.Select(0, 0)

	if !ctrl.currentConfig().GlassEffect {
		t.Fatalf("expected default GlassEffect=true for Liquid Glass table popups")
	}

	tester := ui.NewTester(ctrl.View, 1100, 720)
	tester.Frame()
	tester.Frame()

	// 1. 悬停并点击表头胶囊（或右键表头）打开列菜单，验证整列选中与排序
	if err := tester.RightClick("分数"); err != nil {
		t.Fatalf("right-click column header failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.TableSelKind != "col" || ctrl.LiveUI.TableSelIndex != 1 || !ctrl.LiveUI.TableMenuOpen {
		t.Fatalf("expected col 1 selected and menu open, got sel=(%q,%d) open=%v", ctrl.LiveUI.TableSelKind, ctrl.LiveUI.TableSelIndex, ctrl.LiveUI.TableMenuOpen)
	}
	if !tester.HasText("升序排列") || !tester.HasText("自适应列宽") {
		t.Fatalf("expected macOS-style column menu items visible")
	}
	if err := tester.Click("升序排列"); err != nil {
		t.Fatalf("click Sort Ascending failed: %v", err)
	}
	tester.Frame()
	mdAfterSort := ctrl.Editor.Buffer.String()
	if strings.Index(mdAfterSort, "Alan") > strings.Index(mdAfterSort, "Ada") {
		t.Fatalf("expected numeric ascending sort (2 before 10), got:\n%s", mdAfterSort)
	}

	// 2. 悬停数据行后点击行胶囊打开行菜单，执行复制行与下方插入行并保持可视化渲染态
	if err := tester.RightClick("Alan"); err != nil {
		t.Fatalf("right-click row cell failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.TableSelKind != "row" || ctrl.LiveUI.TableSelIndex != 0 || !ctrl.LiveUI.TableMenuOpen {
		t.Fatalf("expected row 0 selected and menu open, got sel=(%q,%d) open=%v", ctrl.LiveUI.TableSelKind, ctrl.LiveUI.TableSelIndex, ctrl.LiveUI.TableMenuOpen)
	}
	if !tester.HasText("复制整行到下方") || !tester.HasText("下方插入行") {
		t.Fatalf("expected macOS-style row menu items visible")
	}
	if err := tester.Click("复制整行到下方"); err != nil {
		t.Fatalf("click Duplicate Row failed: %v", err)
	}
	tester.Frame()
	if strings.Count(ctrl.Editor.Buffer.String(), "| Alan | 2 |") != 2 {
		t.Fatalf("expected duplicated row in markdown buffer, got:\n%s", ctrl.Editor.Buffer.String())
	}
	if !tester.HasText("Ada") || tester.HasText("| --- |") {
		t.Fatalf("expected table to remain rendered without reverting to raw markdown")
	}

	// 3. 通过顶部列胶囊按钮打开列菜单，执行左移/右移；通过左侧行胶囊按钮执行下方插入行
	if err := tester.Click("选择第 2 列"); err != nil {
		t.Fatalf("click column pill failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.TableSelKind != "col" || ctrl.LiveUI.TableSelIndex != 1 || !ctrl.LiveUI.TableMenuOpen {
		t.Fatalf("expected col 1 selected via pill click, got sel=(%q,%d) open=%v", ctrl.LiveUI.TableSelKind, ctrl.LiveUI.TableSelIndex, ctrl.LiveUI.TableMenuOpen)
	}
	if err := tester.Click("向左移动"); err != nil {
		t.Fatalf("click Move Left failed: %v", err)
	}
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), "| 分数 | 名称 |") {
		t.Fatalf("expected columns swapped after Move Left, got:\n%s", ctrl.Editor.Buffer.String())
	}

	if err := tester.Click("选择第 1 行"); err != nil {
		t.Fatalf("click row pill failed: %v", err)
	}
	tester.Frame()
	if ctrl.LiveUI.TableSelKind != "row" || ctrl.LiveUI.TableSelIndex != 0 || !ctrl.LiveUI.TableMenuOpen {
		t.Fatalf("expected row 0 selected via pill click, got sel=(%q,%d) open=%v", ctrl.LiveUI.TableSelKind, ctrl.LiveUI.TableSelIndex, ctrl.LiveUI.TableMenuOpen)
	}
	linesBeforeInsert := ctrl.Editor.Buffer.LineCount()
	if err := tester.Click("下方插入行"); err != nil {
		t.Fatalf("click Add Row Below failed: %v", err)
	}
	tester.Frame()
	if ctrl.Editor.Buffer.LineCount() != linesBeforeInsert+1 {
		t.Fatalf("expected Add Row Below to insert 1 line, before=%d after=%d", linesBeforeInsert, ctrl.Editor.Buffer.LineCount())
	}
	if ctrl.LiveUI.CellEditor == nil || ctrl.LiveUI.TableRow != 1 {
		t.Fatalf("expected newly inserted row 1 focused in cell editor, got row=%d editor=%v", ctrl.LiveUI.TableRow, ctrl.LiveUI.CellEditor != nil)
	}

	// 4. 关闭液态玻璃开关后立即重新打开列菜单，确认回退样式同样可正常渲染并操作
	store.UpdateMemoryOnly(func(c *config.Config) {
		c.GlassEffect = false
	})
	tester.Frame()
	if err := tester.Click("选择第 1 列"); err != nil {
		t.Fatalf("click col pill with GlassEffect=false failed: %v", err)
	}
	tester.Frame()
	if !ctrl.LiveUI.TableMenuOpen || !tester.HasText("升序排列") {
		t.Fatalf("expected column menu open and functional when GlassEffect=false")
	}
	if err := tester.Click("居中对齐"); err != nil {
		t.Fatalf("click Center align with GlassEffect=false failed: %v", err)
	}
	tester.Frame()
	if !strings.Contains(ctrl.Editor.Buffer.String(), ":---:") {
		t.Fatalf("expected centered delimiter after clicking align with GlassEffect=false, got:\n%s", ctrl.Editor.Buffer.String())
	}
}

func TestWorkspaceSearchCRLFAndMultiMatchHighlightAndPosition(t *testing.T) {
	ws := t.TempDir()
	docPath := filepath.Join(ws, "long_search.md")

	var sb strings.Builder
	sb.WriteString("# 长文档搜索高亮与定位测试\n\n")
	sb.WriteString("顶部第一次出现 关键锚点 在普通正文段落里。\n\n")
	for i := 0; i < 32; i++ {
		sb.WriteString("填充段落文字，用来拉开足够长的纵向滚动距离以测试搜索滚动定位。\n\n")
	}
	sb.WriteString("| 章节 | 内容说明 |\n| --- | --- |\n| 中部表格 | 第二次出现 关键锚点 位于表格内 |\n\n")
	for i := 0; i < 32; i++ {
		sb.WriteString("下半部分填充段落，确保第三个匹配位于远离顶部的文档末尾。\n\n")
	}
	sb.WriteString("末尾段落第三次出现 关键锚点 应准确滚动到视口中央并高亮。\n")

	// 以 Windows CRLF 落盘，验证跨换行符偏移一致
	crlf := strings.ReplaceAll(sb.String(), "\n", "\r\n")
	if err := os.WriteFile(docPath, []byte(crlf), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Sidebar.SetPendingRoot(ws)
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(ctrl.View, 1080, 520)
	tester.Frame()
	tester.Frame()

	// 执行全局搜索，确认找到全部 3 处命中
	ctrl.SetWorkspaceSearchQuery("关键锚点")
	if len(ctrl.wsSearchResults) != 3 {
		t.Fatalf("expected 3 workspace search hits, got %d", len(ctrl.wsSearchResults))
	}

	// 1. 点击第 2 个搜索结果（位于中部表格中）
	ctrl.jumpToWorkspaceMatch(ctrl.wsSearchResults[1])
	for i := 0; i < 6; i++ {
		tester.Frame()
	}

	tab := ctrl.activeTab()
	if !ctrl.Finding || ctrl.Query != "关键锚点" {
		t.Fatalf("expected workspace hit jump to activate find highlight state: Finding=%v Query=%q", ctrl.Finding, ctrl.Query)
	}
	if len(ctrl.findMatches) != 3 || ctrl.MatchIdx != 1 {
		t.Fatalf("expected 3 findMatches with MatchIdx=1, got len=%d MatchIdx=%d", len(ctrl.findMatches), ctrl.MatchIdx)
	}
	// 验证编辑器背景高亮覆盖了全部 3 个匹配（而非仅第一个）
	matchedHighlight := make([]bool, len(ctrl.findMatches))
	for _, bg := range tab.Editor.TextBackgrounds {
		for idx, fm := range ctrl.findMatches {
			if bg.Start == fm.Start && bg.End == fm.End {
				matchedHighlight[idx] = true
			}
		}
	}
	for idx, ok := range matchedHighlight {
		if !ok {
			t.Fatalf("expected find match #%d (%+v) to have TextBackground highlight, got %v", idx, ctrl.findMatches[idx], matchedHighlight)
		}
	}
	scroll2 := tab.Editor.ScrollY()
	if scroll2 <= 100 {
		t.Fatalf("expected viewport scrolled down to 2nd match in middle table, got scrollY=%v", scroll2)
	}

	// 2. 点击第 3 个搜索结果（位于文档底部）
	ctrl.jumpToWorkspaceMatch(ctrl.wsSearchResults[2])
	for i := 0; i < 6; i++ {
		tester.Frame()
	}
	if ctrl.MatchIdx != 2 {
		t.Fatalf("expected MatchIdx=2 after clicking 3rd result, got %d", ctrl.MatchIdx)
	}
	scroll3 := tab.Editor.ScrollY()
	if scroll3 <= scroll2+100 {
		t.Fatalf("expected viewport scrolled further down to 3rd match (scroll2=%v, scroll3=%v)", scroll2, scroll3)
	}
	pos3 := tab.Editor.Buffer.Pos(ctrl.findMatches[2].Start)
	top3 := tab.Editor.LineTop(pos3.Line)
	visY3 := top3 - scroll3
	if visY3 < 0 || visY3 > float64(tab.lastViewportH) {
		t.Fatalf("expected 3rd match visible inside viewport [0, %v], got visY=%v (lineTop=%v scrollY=%v)",
			tab.lastViewportH, visY3, top3, scroll3)
	}
}

func TestAnnotationDrawerMouseDragResize(t *testing.T) {
	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("# 批注抽屉拖拽调宽测试\n\n一段用于打开批注栏的正文。", "drawer.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.AnnotationPanelOpen = true

	tester := ui.NewTester(ctrl.View, 1240, 720)
	tester.Frame()
	tester.Frame()

	rSplit, ok := tester.Find("拖动调整批注栏宽度")
	if !ok {
		t.Fatalf("expected annotation drawer resize splitter rendered")
	}
	cx := rSplit.X + rSplit.W*0.5
	cy := rSplit.Y + rSplit.H*0.5

	// 向左拖拽 120px：批注栏应从默认 336px 增宽至约 456px 并持久保存
	tester.Move(cx, cy)
	tester.Press(cx, cy)
	tester.Move(cx-60, cy)
	tester.Move(cx-120, cy)
	tester.Release(cx-120, cy)
	tester.Frame()
	tester.Frame()

	gotW := ctrl.currentConfig().AnnotationPanelWidth
	if gotW < 440 || gotW > 475 {
		t.Fatalf("expected AnnotationPanelWidth widened to ~456px after dragging left 120px, got %v", gotW)
	}

	// 再向右拖拽 80px：批注栏应平滑收窄至约 376px
	rSplit2, ok2 := tester.Find("拖动调整批注栏宽度")
	if !ok2 {
		t.Fatalf("expected splitter still rendered after widen")
	}
	cx2 := rSplit2.X + rSplit2.W*0.5
	tester.Move(cx2, cy)
	tester.Press(cx2, cy)
	tester.Move(cx2+40, cy)
	tester.Move(cx2+80, cy)
	tester.Release(cx2+80, cy)
	tester.Frame()
	tester.Frame()

	gotW2 := ctrl.currentConfig().AnnotationPanelWidth
	if gotW2 < 360 || gotW2 > 395 {
		t.Fatalf("expected AnnotationPanelWidth narrowed to ~376px after dragging right 80px, got %v", gotW2)
	}
}
