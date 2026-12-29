package app

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/assets"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/workspace"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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

	// 统一单编辑器加载完整正文，数学块仍保留在 NoteEditor.Blocks() 中渲染而不再拆离到 NoteEditSuffix
	ctrl.beginEditAnnotationBlock(*ctrl.findNoteByID(ctrl.activeTab(), n2.ID), 0)
	if ctrl.NoteEditPrefix != "" || ctrl.NoteEditSuffix != "" {
		t.Fatalf("expected unified note editing without split prefix/suffix, got prefix=%q suffix=%q", ctrl.NoteEditPrefix, ctrl.NoteEditSuffix)
	}
	if got := ctrl.NoteEditor.Buffer.String(); !strings.Contains(got, `\text{Var}`) {
		t.Fatalf("expected full note body loaded into unified NoteEditor, got %q", got)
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

	// 2. 验证精简抽屉不再按旧筛选字段隐藏批注，且导出 Markdown 读书笔记功能仍正常
	ctrl.NoteFilterColor = annotations.ColorPurple
	tester.Frame()
	if !tester.HasText("第一条黄色批注。") || !tester.HasText("第二条紫色批注。") {
		t.Fatalf("expected minimalist drawer to show all notes regardless of stale filter field")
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

	// 1. 单击第一段精确高亮文字内部：应弹出原位批注浮层（展示批注正文、样式/颜色/侧栏/删除按钮），不强行拉开抽屉
	clickOff := s1 + len("高亮")
	tab.Editor.Select(clickOff, clickOff)
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, Clicks: 1, X: 220, Y: 140})
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 221, Y: 140})

	if ctrl.mdNotePopAnnID != n1.ID || ctrl.mdNotePopTabID != tab.ID {
		t.Fatalf("expected floating note popover opened for n1=%s, got ann=%s tab=%d", n1.ID, ctrl.mdNotePopAnnID, ctrl.mdNotePopTabID)
	}
	if ctrl.AnnotationPanelOpen {
		t.Fatalf("expected clicking highlighted text to open popover without forcing right drawer open")
	}

	tester := ui.NewTester(ctrl.View, 1200, 760)
	tester.Frame()
	tester.Frame()
	if !tester.HasText("第一条黄色批注正文。") {
		t.Fatalf("expected floating popover to display note body, texts=%v", tester.Texts())
	}

	// 点击浮层中的「在右侧批注栏查看」按钮：应打开右侧批注抽屉、切回 notes、清掉冲突筛选并定位到 n1
	if err := tester.Click("在右侧批注栏查看"); err != nil {
		t.Fatalf("clicking Open in Notes Drawer inside popover failed: %v", err)
	}
	tester.Frame()
	if !ctrl.AnnotationPanelOpen {
		t.Fatalf("expected AnnotationPanelOpen=true after clicking Open in Notes Drawer")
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
	if ctrl.AnnotationScrollPending || !tester.HasText("第一条黄色批注正文。") {
		t.Fatalf("expected drawer to consume AnnotationScrollPending and display n1 body, pending=%v texts=%v", ctrl.AnnotationScrollPending, tester.Texts())
	}

	// 2. 单击同一行未批注的普通文字，不应弹出批注浮层
	plainOff := strings.Index(src, "第一段包含")
	tab.Editor.Select(plainOff, plainOff)
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, Clicks: 1, X: 100, Y: 140})
	ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 101, Y: 140})
	if ctrl.mdNotePopAnnID != "" {
		t.Fatalf("expected clicking un-annotated plain text NOT to open popover, got %s", ctrl.mdNotePopAnnID)
	}

	// 3. 模拟在同一段文字里拖拽划选（PointerUp 偏移 > 4px 且存在非空选区），不应误触发切换批注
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

	// 1. 第 0 列加宽 90px，后两列等量右移，宽度保持不变。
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
	rColB2, _ := tester.Find("列乙")
	rColC2, _ := tester.Find("列丙")
	if delta := rColB2.X - rColB.X; math.Abs(float64(delta-90)) > 1 {
		t.Fatalf("expected dragged divider to move 90px, moved %.1f", delta)
	}
	if delta := rColC2.X - rColC.X; math.Abs(float64(delta-90)) > 1 || rColB2.W != rColB.W {
		t.Fatalf("the second column should move without resizing, before=%+v after=%+v, next divider moved %.1f", rColB, rColB2, delta)
	}
	if math.Abs(float64(lay.Scroll.MaxX-90)) > 1 {
		t.Fatalf("the table should grow by 90px without squeezing the last column, overflow=%.1f", lay.Scroll.MaxX)
	}

	// 2. 双击第 0 列右边框应将第 0 列列宽贴合内容宽度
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
	fittedB, _ := tester.Find("列乙")
	fittedC, _ := tester.Find("列丙")
	if fittedB.W != rColB.W || fittedC.W != rColC.W || lay.Scroll.MaxX != 0 {
		t.Fatalf("fitting one column changed the others: B=%+v C=%+v", fittedB, fittedC)
	}

	// 3. 定位表头行底部的横向行高分割线（位于表头文字底与第一行数据文字顶之间的中点）
	rColA2, _ := tester.Find("列甲")
	rRow02, _ := tester.Find("数据一")
	headerH, firstH, secondH := lay.MeasuredRowH[-1], lay.MeasuredRowH[0], lay.MeasuredRowH[1]
	rowDivX := rColA2.X + 20
	rowDivY := (rColA2.Y + rColA2.H + rRow02.Y) * 0.5
	tester.Move(rowDivX, rowDivY)
	tester.Press(rowDivX, rowDivY)
	tester.Move(rowDivX, rowDivY+35)
	tester.Move(rowDivX, rowDivY+70)
	tester.Release(rowDivX, rowDivY+70)
	tester.Frame()
	tester.Frame()

	if lay.MeasuredRowH[-1] != headerH+70 || lay.MeasuredRowH[0] != firstH || lay.MeasuredRowH[1] != secondH || len(lay.RowHeights) != 1 {
		t.Fatalf("only the header should grow by 70px, measured=%v manual=%v", lay.MeasuredRowH, lay.RowHeights)
	}
	if b, _ := tester.Find("列乙"); b.X != fittedB.X || b.W != fittedB.W {
		t.Fatalf("row drag changed column layout: before=%+v after=%+v", fittedB, b)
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

func TestAnnotationInPlaceEditNoStyleJumpAndMathNewline(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ws := t.TempDir()
	docPath := filepath.Join(ws, "notes_jump.md")
	src := "# 文档\n\n第一段包含 BGE-M3 模型说明。\n\n第二段用于验证第二条批注位置稳定。\n"
	if err := os.WriteFile(docPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}

	s1 := strings.Index(src, "BGE-M3")
	ctrl.Editor.Select(s1, s1+len("BGE-M3"))
	n1 := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, false)
	noteBody := strings.Join([]string{
		"# 1. 文本向量化模型",
		"编码成向量，在 `RAG` 知识库中相当于索引引擎。",
		"# 2. 怎么生成",
		"提取句首 [CLS] token 向量并归一化。",
		"# 3. 计算相关性",
		"计算查询向量 $q$ 和文档向量 $d$ 的余弦相似度：",
		"",
		"$$",
		`s_{\text{dense}}(q, d) = \mathbf{e}_q^\top \mathbf{e}_d`,
		"$$",
	}, "\n")
	ctrl.UpdateAnnotationBody(n1.ID, noteBody)

	s2 := strings.Index(src, "第二段用于验证")
	ctrl.Editor.Select(s2, s2+len("第二段用于验证"))
	n2 := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorPurple, false)
	ctrl.UpdateAnnotationBody(n2.ID, "下方第二条批注正文")
	ctrl.commitActiveAnnotationEdit()
	ctrl.AnnotationPanelOpen = true

	tester := ui.NewTester(ctrl.View, 1200, 760)
	for i := 0; i < 6; i++ {
		tester.Frame()
	}

	rSecondBefore, ok := tester.Find("下方第二条批注正文")
	if !ok {
		t.Fatalf("expected second note rendered in reading mode")
	}

	targetText := ""
	for _, txt := range tester.Texts() {
		if strings.Contains(txt, "计算查询向量") {
			targetText = txt
			break
		}
	}
	if targetText == "" {
		t.Fatalf("expected paragraph containing 计算查询向量 in reading mode, texts=%v", tester.Texts())
	}
	if err := tester.Click(targetText); err != nil {
		t.Fatalf("clicking paragraph inside first note failed: %v", err)
	}
	for i := 0; i < 6; i++ {
		tester.Frame()
	}

	if ctrl.EditingAnnotationID != n1.ID || ctrl.NoteEditor == nil {
		t.Fatalf("expected first note entered edit mode, editing=%q", ctrl.EditingAnnotationID)
	}
	rSecondAfter, ok := tester.Find("下方第二条批注正文")
	if !ok {
		t.Fatalf("expected second note still visible during editing")
	}
	if dy := math.Abs(float64(rSecondAfter.Y - rSecondBefore.Y)); dy > 4 {
		t.Fatalf("expected zero layout jump when entering edit mode, second note Y before=%v after=%v (delta=%v)", rSecondBefore.Y, rSecondAfter.Y, dy)
	}

	if len(ctrl.NoteEditor.Blocks()) == 0 {
		t.Fatalf("expected display math block preserved inside NoteEditor.Blocks()")
	}
	if len(ctrl.NoteEditor.Replacements()) == 0 {
		t.Fatalf("expected inline markdown replacements active inside NoteEditor")
	}

	// Arrow Down from line 6 (blank line right above trailing math block 7..9) creates new line below $$...$$.
	aboveMath := ctrl.NoteEditor.Buffer.Offset(editor.Pos{Line: 6, Col: 0})
	ctrl.NoteEditor.Select(aboveMath, aboveMath)
	if !ctrl.NoteEditor.OnInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDown}) {
		t.Fatalf("expected Down arrow to skip over trailing math block")
	}
	tester.Type("# 4. 稀疏检索")
	tester.Frame()
	gotAfterDown := ctrl.NoteEditor.Buffer.String()
	idxClose := strings.LastIndex(gotAfterDown, "$$")
	idxHeading := strings.Index(gotAfterDown, "# 4. 稀疏检索")
	if idxHeading <= idxClose {
		t.Fatalf("expected typed heading after closing $$, got:\n%s", gotAfterDown)
	}

	// Enter on closing $$ line inserts a newline below without splitting the block.
	closeLine := 9
	closeOff := ctrl.NoteEditor.Buffer.Offset(editor.Pos{Line: closeLine, Col: 0})
	ctrl.NoteEditor.Select(closeOff, closeOff)
	if !ctrl.NoteEditor.OnInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter}) {
		t.Fatalf("expected Enter on math block handled")
	}
	if _, _, ok := livepreview.DisplayMathSpanAt(ctrl.NoteEditor.Buffer, 7); !ok {
		t.Fatalf("expected math block intact after Enter, got:\n%s", ctrl.NoteEditor.Buffer.String())
	}

	// Typing $$ + Enter opens compact math editor and Done advances focus below it.
	endOff := ctrl.NoteEditor.Buffer.Len()
	ctrl.NoteEditor.Select(endOff, endOff)
	ctrl.NoteEditor.Buffer.Edit(editor.Edit{Start: endOff, End: endOff, Text: "\n$$"})
	ctrl.NoteEditor.Select(ctrl.NoteEditor.Buffer.Len(), ctrl.NoteEditor.Buffer.Len())
	if !ctrl.NoteEditor.OnInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter}) {
		t.Fatalf("expected $$ + Enter in note editor to create math block")
	}
	for i := 0; i < 4; i++ {
		tester.Frame()
	}
	if ctrl.mdNoteRT.liveUI == nil || ctrl.mdNoteRT.liveUI.MathLine < 0 {
		t.Fatalf("expected math popup opened after typing $$ + Enter")
	}
	ctrl.mdNoteRT.liveUI.MathDraft = "x^2 + 1"
	if err := tester.Click("完成 ↵"); err != nil {
		t.Fatalf("clicking Done inside compact math popup failed: %v", err)
	}
	for i := 0; i < 4; i++ {
		tester.Frame()
	}
	if !strings.Contains(ctrl.NoteEditor.Buffer.String(), "x^2 + 1") {
		t.Fatalf("expected math formula committed, got:\n%s", ctrl.NoteEditor.Buffer.String())
	}
	tester.Type("公式后续文字")
	tester.Frame()
	if !strings.Contains(ctrl.NoteEditor.Buffer.String(), "公式后续文字") {
		t.Fatalf("expected typing after Done to go directly into note editor below math block, got:\n%s", ctrl.NoteEditor.Buffer.String())
	}

	// Open math editor, edit draft without clicking Done, then commit externally via commitActiveAnnotationEdit -> must flush draft!
	firstMath, _, ok := livepreview.DisplayMathSpanAt(ctrl.NoteEditor.Buffer, 7)
	if !ok {
		t.Fatalf("expected first math block at line 7")
	}
	ctrl.mdNoteRT.liveUI.OpenMathEditor(firstMath, "a+b")
	mBuf := editor.NewBuffer("a+b")
	ctrl.mdNoteRT.liveUI.MathEditor = &editor.State{Buffer: mBuf}
	ctrl.mdNoteRT.liveUI.MathEditorSyncVer = mBuf.Version()
	mBuf.Edit(editor.Edit{Start: 0, End: mBuf.Len(), Text: "a+b+c"})
	ctrl.commitActiveAnnotationEdit()
	updated := ctrl.findNoteByID(ctrl.activeTab(), n1.ID)
	if updated == nil || !strings.Contains(updated.Body, "a+b+c") {
		t.Fatalf("expected unsaved MathEditor.Buffer draft flushed on commitActiveAnnotationEdit, got %+v", updated)
	}
}

func TestAnnotationSelectionStripsMarkdownQuote(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	ws := t.TempDir()
	docPath := filepath.Join(ws, "md_quote.md")
	src := "使用 **BGE-M3** 编码，并提取 [CLS] 向量。\n"
	if err := os.WriteFile(docPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}

	start := strings.Index(src, "BGE-M3")
	end := strings.Index(src, " 编码")
	ctrl.Editor.Select(start, end)
	n := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, false)
	if n == nil {
		t.Fatalf("expected annotation created")
	}
	if n.Quote != "BGE-M3" {
		t.Fatalf("expected quote trimmed to BGE-M3, got %q", n.Quote)
	}
	if gotSlice := src[n.StartOffset:n.EndOffset]; gotSlice != "BGE-M3" {
		t.Fatalf("expected highlight offsets matching BGE-M3, got %q", gotSlice)
	}
	if changed := annotations.Reconcile([]annotations.Note{*n}, src); changed {
		t.Fatalf("expected trimmed quote offsets to remain exact during Reconcile")
	}

	// 已落盘旧批注含 BGE-M3** 及多行标题/列表前缀时，在右侧抽屉渲染层清洗显示
	ctrl.activeTab().Notes = append(ctrl.activeTab().Notes, annotations.Note{
		ID:    "legacy-note",
		Kind:  annotations.TargetText,
		Color: annotations.ColorYellow,
		Line:  0,
		Quote: "BGE-M3**",
		Body:  "旧批注",
	}, annotations.Note{
		ID:    "legacy-multiline",
		Kind:  annotations.TargetText,
		Color: annotations.ColorBlue,
		Line:  0,
		Quote: "## 标题\n- 列表项",
		Body:  "多行旧批注",
	})
	ctrl.AnnotationPanelOpen = true

	tester := ui.NewTester(ctrl.View, 1200, 720)
	tester.Frame()
	tester.Frame()
	if tester.HasText("BGE-M3**") {
		t.Fatalf("expected legacy raw markdown quote BGE-M3** stripped in drawer UI")
	}
	if !tester.HasText("BGE-M3") {
		t.Fatalf("expected clean BGE-M3 quote shown in drawer UI")
	}
	if tester.HasText("## 标题") || !tester.HasText("标题 列表项") {
		t.Fatalf("expected multiline quote prefixes stripped before joining lines, texts=%v", tester.Texts())
	}

	// 仅含缩进空白的行插入图片时，不得保留 4 空格缩进以免变成缩进代码块
	indentedEd := newNoteEditorState("intro\n\n    ", "")
	indentedEd.Select(indentedEd.Buffer.Len(), indentedEd.Buffer.Len())
	insertImageMarkdownIntoNoteEditor(indentedEd, "name", "link", nil)
	if got := indentedEd.Buffer.String(); got != "intro\n\n![name](link)\n" {
		t.Fatalf("expected inserted image markdown without indentation prefix, got %q", got)
	}
}

func TestAnnotationTableReadingAndEditingConsistency(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	doc := "这里是一段用于测试批注表格的论文正文。\n"
	ctrl := NewWindowController(docstore.New(doc, "tbl_note.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Editor.Select(0, len("这里是一段"))
	n := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, false)
	tblBody := strings.Join([]string{
		"### 对比表",
		"",
		"| 对比维度 | BM25 | BGE-M3 |",
		"| :--- | :--- | :--- |",
		"| 怎么算 | 统计公式 | 神经推理 |",
	}, "\n")
	ctrl.UpdateAnnotationBody(n.ID, tblBody)
	ctrl.AnnotationPanelOpen = true

	tester := ui.NewTester(ctrl.View, 1200, 760)
	tester.Frame()
	tester.Frame()

	// 阅读态不应退回原始 | :--- | 管道表格源码
	if tester.HasText("| :--- | :--- | :--- |") {
		t.Fatalf("expected reading mode to render table instead of raw delimiter, texts=%v", tester.Texts())
	}
	if !tester.HasText("对比维度") || !tester.HasText("神经推理") {
		t.Fatalf("expected table header and cell rendered in reading mode, texts=%v", tester.Texts())
	}

	// 点击表格进入原地编辑后再退出，依然渲染为表格且末尾自动补空行便于续写
	if err := tester.Click("神经推理"); err != nil {
		t.Fatalf("clicking rendered table cell failed: %v", err)
	}
	tester.Frame()
	if ctrl.EditingAnnotationID != n.ID || ctrl.NoteEditor == nil {
		t.Fatalf("expected clicking table cell to enter unified note editing")
	}
	ctrl.commitActiveAnnotationEdit()
	tester.Frame()
	if tester.HasText("| :--- | :--- | :--- |") || !tester.HasText("神经推理") {
		t.Fatalf("expected table still rendered cleanly after exiting edit mode, texts=%v", tester.Texts())
	}

	// 从空行/末尾进入编辑时自动补 \n 方便在表格下方续写
	ctrl.beginEditAnnotationAtLine(*ctrl.findNoteByID(ctrl.activeTab(), n.ID), -1, false)
	if !strings.HasSuffix(ctrl.NoteEditor.Buffer.String(), "\n") {
		t.Fatalf("expected trailing newline appended when opening edit on trailing table, got %q", ctrl.NoteEditor.Buffer.String())
	}
}

func TestAnnotationDeduplicationAndCtrlZUndoRedo(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	doc := "RAG 是一种结合检索与生成的技术范式。\n"
	ctrl := NewWindowController(docstore.New(doc, "dedup_undo.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	tab := ctrl.activeTab()

	start := strings.Index(doc, "结合检索与生成")
	end := start + len("结合检索与生成")
	tab.Editor.Select(start, end)
	n1 := ctrl.AnnotateSelectionWithStyle(annotations.ColorPurple, annotations.StyleHighlight, false)
	if n1 == nil || len(tab.Notes) != 1 {
		t.Fatalf("expected 1 note created, got %d", len(tab.Notes))
	}

	// 再次对同一选区批注：必须原地更新去重，不得生成两条 L1 重复卡片
	tab.Editor.Select(start, end)
	n2 := ctrl.AnnotateSelectionWithStyle(annotations.ColorGreen, annotations.StyleUnderline, false)
	if len(tab.Notes) != 1 || n2.ID != n1.ID || tab.Notes[0].Color != annotations.ColorGreen || tab.Notes[0].Style != annotations.StyleUnderline {
		t.Fatalf("expected duplicate selection deduplicated and updated in place, notes=%+v", tab.Notes)
	}

	// Ctrl+Z 先撤销颜色/样式更新，再撤销创建高亮
	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Ctrl, Key: ui.KeyZ}) {
		t.Fatalf("expected Ctrl+Z handled by annotation undo")
	}
	if len(tab.Notes) != 1 || tab.Notes[0].Color != annotations.ColorPurple || tab.Notes[0].Style != annotations.StyleHighlight {
		t.Fatalf("expected first Ctrl+Z to restore purple highlight, got %+v", tab.Notes)
	}
	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Ctrl, Key: ui.KeyZ}) {
		t.Fatalf("expected second Ctrl+Z handled by annotation undo")
	}
	if len(tab.Notes) != 0 {
		t.Fatalf("expected second Ctrl+Z to remove created highlight, got %+v", tab.Notes)
	}

	// Ctrl+Y 与 Ctrl+Shift+Z 重做
	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Ctrl, Key: ui.KeyY}) || len(tab.Notes) != 1 {
		t.Fatalf("expected Ctrl+Y to redo highlight creation, got %+v", tab.Notes)
	}
	if !ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Ctrl | ui.Shift, Key: ui.KeyZ}) || tab.Notes[0].Style != annotations.StyleUnderline {
		t.Fatalf("expected Ctrl+Shift+Z to redo style update, got %+v", tab.Notes)
	}

	// 编辑正文期间（已实时写入草稿）再切换颜色并提交，连续两次 Ctrl+Z 必须先撤颜色再撤正文，不得“复活”新草稿
	noteID := tab.Notes[0].ID
	ctrl.UpdateAnnotationBody(noteID, "原始内容")
	ctrl.beginEditAnnotationAtLine(tab.Notes[0], -1, false)
	ctrl.NoteEditor.Buffer.Edit(editor.Edit{Start: 0, End: ctrl.NoteEditor.Buffer.Len(), Text: "草稿新内容"})
	ctrl.syncNoteEditorDraftLive()
	ctrl.setAnnotationColor(tab, noteID, annotations.ColorPink)
	ctrl.commitActiveAnnotationEdit()

	if got := ctrl.findNoteByID(tab, noteID); got == nil || got.Body != "草稿新内容" || got.Color != annotations.ColorPink {
		t.Fatalf("expected committed state {草稿新内容, pink}, got %+v", got)
	}
	if !ctrl.UndoAnnotation(tab) {
		t.Fatalf("expected 1st UndoAnnotation to revert color")
	}
	if got := ctrl.findNoteByID(tab, noteID); got == nil || got.Body != "草稿新内容" || got.Color != annotations.ColorGreen {
		t.Fatalf("expected 1st undo to keep 草稿新内容 and restore green color, got %+v", got)
	}
	if !ctrl.UndoAnnotation(tab) {
		t.Fatalf("expected 2nd UndoAnnotation to revert body")
	}
	if got := ctrl.findNoteByID(tab, noteID); got == nil || got.Body != "原始内容" || got.Color != annotations.ColorGreen {
		t.Fatalf("expected 2nd undo to restore 原始内容 without resurrecting 草稿新内容, got %+v", got)
	}

	// 同行重复出现的相同单词但偏移不同：必须创建第 2 条批注，不得覆盖第 1 条
	dupDoc := "attention and attention"
	tab.Editor.Buffer.Edit(editor.Edit{Start: 0, End: tab.Editor.Buffer.Len(), Text: dupDoc})
	firstOff := strings.Index(dupDoc, "attention")
	secondOff := strings.LastIndex(dupDoc, "attention")
	tab.Notes = nil
	tab.NotesHistory = nil
	tab.Editor.Select(firstOff, firstOff+len("attention"))
	d1 := ctrl.AnnotateSelectionWithStyle(annotations.ColorYellow, annotations.StyleHighlight, false)
	tab.Editor.Select(secondOff, secondOff+len("attention"))
	d2 := ctrl.AnnotateSelectionWithStyle(annotations.ColorBlue, annotations.StyleUnderline, false)
	if len(tab.Notes) != 2 || d1.ID == d2.ID {
		t.Fatalf("expected distinct same-line occurrences to create 2 notes, got %+v", tab.Notes)
	}
	if tab.Notes[0].Color != annotations.ColorYellow || tab.Notes[1].Color != annotations.ColorBlue {
		t.Fatalf("expected first note untouched and second note blue underline, got %+v", tab.Notes)
	}

	// 新增正文编辑后，Ctrl+Z 不应抢占正文撤回
	tab.Editor.Buffer.Edit(editor.Edit{Start: tab.Editor.Buffer.Len(), End: tab.Editor.Buffer.Len(), Text: "追加"})
	if ctrl.handleTabInput(tab, ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Ctrl, Key: ui.KeyZ}) {
		t.Fatalf("expected Ctrl+Z NOT to hijack document undo after buffer edit")
	}
}

func TestMarkdownAnnotationStylesAndPopoverSwitching(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	doc := "这里演示高亮、下划线、波浪线与删除线四种批注样式。\n"
	ctrl := NewWindowController(docstore.New(doc, "styles.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	tab := ctrl.activeTab()

	s := strings.Index(doc, "下划线、波浪线")
	e := s + len("下划线、波浪线")
	tab.Editor.Select(s, e)

	tester := ui.NewTester(ctrl.View, 1200, 760)
	tester.Frame()
	tester.Frame()

	// 划选条应包含 4 种标记样式按钮且几何边界合法
	for _, lbl := range []string{"高亮", "下划线", "波浪线", "删除线"} {
		info, ok := tester.Access(lbl)
		if !ok || info.Bounds.H <= 0 || info.Bounds.W <= 0 {
			t.Fatalf("expected selection bar style button %q with positive bounds, ok=%v info=%+v", lbl, ok, info)
		}
	}
	if err := tester.Click("波浪线"); err != nil {
		t.Fatalf("clicking Wavy button failed: %v", err)
	}
	tester.Frame()
	if len(tab.Notes) != 1 || tab.Notes[0].Style != annotations.StyleWavy {
		t.Fatalf("expected wavy annotation created, got %+v", tab.Notes)
	}

	// 点击划选条上的 KeepFocus 按钮后不调 Focus() 直接键入仍应进入主编辑器（WORKFLOW.md §3.4 #1）
	tab.Editor.Select(s, e)
	tester.Frame()
	if err := tester.Click("选择薄荷绿（记忆颜色）"); err != nil {
		t.Fatalf("clicking memorized color swatch failed: %v", err)
	}
	tester.Frame()
	tester.Type("X")
	tester.Frame()
	if !strings.Contains(tab.Editor.Buffer.String(), "X") {
		t.Fatalf("expected direct typing after clicking KeepFocus selection bar swatch to land in editor, got %q", tab.Editor.Buffer.String())
	}

	// 打开原位批注浮层，校验顶栏按钮 Bounds 合法且不越界，并切换为删除线
	ctrl.OpenMarkdownNotePopover(tab, tab.Notes[0].ID)
	tester.Frame()
	tester.Frame()
	for _, lbl := range []string{"高亮", "下划线", "波浪线", "删除线", "在右侧批注栏查看", "删除批注"} {
		info, ok := tester.Access(lbl)
		if !ok || info.Bounds.W <= 0 || info.Bounds.H <= 0 || info.Bounds.X < 0 || info.Bounds.X+info.Bounds.W > 1200 {
			t.Fatalf("expected popover header button %q visible within viewport, ok=%v info=%+v", lbl, ok, info)
		}
	}
	if err := tester.Click("删除线"); err != nil {
		t.Fatalf("clicking Strike style inside popover failed: %v", err)
	}
	tester.Frame()
	if tab.Notes[0].Style != annotations.StyleStrike {
		t.Fatalf("expected popover style switch to strike, got %q", tab.Notes[0].Style)
	}

	// 在右侧抽屉色点浮层中也可切换为下划线
	ctrl.closeMarkdownNotePopover()
	ctrl.AnnotationPanelOpen = true
	tester.Frame()
	if err := tester.Click("切换高亮颜色"); err != nil {
		t.Fatalf("clicking drawer color dot failed: %v", err)
	}
	tester.Frame()
	if err := tester.Click("下划线"); err != nil {
		t.Fatalf("clicking Underline style inside drawer popover failed: %v", err)
	}
	tester.Frame()
	if tab.Notes[0].Style != annotations.StyleUnderline {
		t.Fatalf("expected drawer style switch to underline, got %q", tab.Notes[0].Style)
	}

	// 验证原位批注浮层中点击自定义取色触发器打开 DiceUI 面板且不误关下方批注浮层
	ctrl.AnnotationColorPopOpen = false
	ctrl.AnnotationColorPopID = ""
	ctrl.AnnotationPanelOpen = false
	ctrl.OpenMarkdownNotePopover(tab, tab.Notes[0].ID)
	tester.Frame()
	tester.Frame()
	if err := tester.Click("自定义批注颜色"); err != nil {
		t.Fatalf("clicking custom color trigger in popover failed: %v", err)
	}
	tester.Frame()
	if !ctrl.mdNotePopColorPicker.Open || ctrl.mdNotePopAnnID == "" {
		t.Fatalf("expected custom color picker open without dismissing note popover, cpOpen=%v popID=%q", ctrl.mdNotePopColorPicker.Open, ctrl.mdNotePopAnnID)
	}
	area, ok := tester.Access("颜色选择区域")
	if !ok || area.Bounds.W <= 0 || area.Bounds.H <= 0 {
		t.Fatalf("expected spectrum area visible inside popover, ok=%v info=%+v", ok, area)
	}
	tester.Press(area.Bounds.X+area.Bounds.W*0.3, area.Bounds.Y+area.Bounds.H*0.2)
	tester.Move(area.Bounds.X+area.Bounds.W*0.8, area.Bounds.Y+area.Bounds.H*0.25)
	tester.Release(area.Bounds.X+area.Bounds.W*0.8, area.Bounds.Y+area.Bounds.H*0.25)
	tester.Frame()
	if ctrl.mdNotePopAnnID == "" || !strings.HasPrefix(tab.Notes[0].Color, "#") {
		t.Fatalf("expected note popover kept open and custom hex color saved, popID=%q color=%q", ctrl.mdNotePopAnnID, tab.Notes[0].Color)
	}
}

func TestTallNoteInPlaceEditPreservesScrollPosition(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prevLang))

	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	ctrl := NewWindowController(docstore.New("长批注锚点段落\n", "tall.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	tab := ctrl.activeTab()
	tab.Editor.Select(0, len("长批注锚点段落"))
	n := ctrl.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, false)

	var lines []string
	for i := 1; i <= 80; i++ {
		lines = append(lines, fmt.Sprintf("第 %02d 行批注正文内容，用于验证超过一页的长批注点击编辑不跳动。", i))
		if i == 15 {
			lines = append(lines, "$$\nScore(Q, D) = \\sum_{t \\in Q} IDF(t) \\cdot \\frac{f(t, D) \\cdot (k_1 + 1)}{f(t, D) + k_1}\n$$")
		}
		if i == 25 {
			lines = append(lines, "| 维度 | BM25 | BGE-M3 |\n| --- | --- | --- |\n| 方式 | 词频统计 | 向量推理 |")
		}
	}
	ctrl.UpdateAnnotationBody(n.ID, strings.Join(lines, "\n\n"))
	ctrl.AnnotationPanelOpen = true
	ctrl.AnnotationScrollPending = false

	tester := ui.NewTester(ctrl.View, 1200, 600)
	tester.Frame()
	tester.Frame()

	// Scroll down into the middle of the tall note card.
	ctrl.AnnotationPanelScroll.Y = 420
	tester.Frame()
	beforeY := ctrl.AnnotationPanelScroll.Y
	if beforeY <= 100 {
		t.Fatalf("expected tall note drawer scrolled down (>100), got %v (MaxY=%v)", beforeY, ctrl.AnnotationPanelScroll.MaxY)
	}

	// Clicking inside the note to enter in-place edit must NOT re-trigger ScrollCenter.
	// Note: mygo's tester.Frame() settles pending AnimationFrame calls until idle.
	ctrl.beginEditAnnotationAtLine(tab.Notes[0], 10, false)
	if ctrl.AnnotationScrollPending {
		t.Fatalf("expected beginEditAnnotationAtLine NOT to set AnnotationScrollPending")
	}
	tester.Frame()
	if ctrl.mdNoteRT.fitPrimeFrames != 2 {
		t.Fatalf("expected fitPrimeFrames=2 after settle, got %d", ctrl.mdNoteRT.fitPrimeFrames)
	}
	if tester.FramePending() {
		t.Fatalf("expected no infinite animation loop (FramePending=true) after tall-note edit settled")
	}
	afterY := ctrl.AnnotationPanelScroll.Y
	if afterY < beforeY-40 || afterY > beforeY+40 {
		t.Fatalf("expected scroll position preserved on tall-note edit, beforeY=%v afterY=%v", beforeY, afterY)
	}
}
