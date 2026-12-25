package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Liubruh/mdMygo/internal/ai"
	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/settingsview"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type aiTarget struct {
	tab        *EditorTab
	editor     *editor.State
	buf        *editor.Buffer
	host       DocumentHost
	path       string
	docTitle   string
	version    uint64
	selStart   int
	selEnd     int
	hasSel     bool
	sourceText string
	anchorRect ui.Rect
	hasAnchor  bool
}

type aiSnapshot struct {
	Running       bool
	ActiveTask    ai.TaskKind
	StreamedRaw   string
	Reasoning     string
	Output        string
	Tokens        []string
	ErrMsg        string
	ResolvedModel string
	Elapsed       time.Duration
}

type aiConnSnapshot struct {
	Testing bool
	OK      bool
	Message string
	Models  []string
}

type aiInlineState struct {
	open            bool
	prompt          string
	promptNeedFocus bool
	target          aiTarget
	scroll          ui.ScrollState
	copiedUntil     time.Time

	mu               sync.Mutex
	runID            uint64
	cancel           context.CancelFunc
	running          bool
	activeTask       ai.TaskKind
	streamedRaw      string
	reasoning        string
	output           string
	tokens           []string
	errMsg           string
	resolvedModel    string
	startedAt        time.Time
	elapsed          time.Duration
	lastUIUpdate     time.Time
	testRunID        uint64
	testCancel       context.CancelFunc
	testingConn      bool
	connStatusMsg    string
	connStatusOK     bool
	discoveredModels []string
}

func (s *aiInlineState) snapshot() aiSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	elapsed := s.elapsed
	if s.running && !s.startedAt.IsZero() {
		elapsed = time.Since(s.startedAt)
	}
	var toks []string
	if len(s.tokens) > 0 {
		toks = make([]string, len(s.tokens))
		copy(toks, s.tokens)
	}
	return aiSnapshot{
		Running:       s.running,
		ActiveTask:    s.activeTask,
		StreamedRaw:   s.streamedRaw,
		Reasoning:     s.reasoning,
		Output:        s.output,
		Tokens:        toks,
		ErrMsg:        s.errMsg,
		ResolvedModel: s.resolvedModel,
		Elapsed:       elapsed,
	}
}

func (s *aiInlineState) connSnapshot() aiConnSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	models := make([]string, len(s.discoveredModels))
	copy(models, s.discoveredModels)
	return aiConnSnapshot{
		Testing: s.testingConn,
		OK:      s.connStatusOK,
		Message: s.connStatusMsg,
		Models:  models,
	}
}

func (w *WindowController) aiClient() *ai.Client {
	if w.aiHTTPClient != nil {
		return &ai.Client{HTTPClient: w.aiHTTPClient}
	}
	return ai.NewClient()
}

func aiEndpointFromConfig(cfg config.Config) ai.EndpointConfig {
	timeoutSec := cfg.AI.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	return ai.EndpointConfig{
		Provider:    string(cfg.AI.Provider),
		BaseURL:     cfg.AI.BaseURL,
		APIKey:      cfg.AI.APIKey,
		Model:       cfg.AI.Model,
		Temperature: cfg.AI.Temperature,
		Timeout:     time.Duration(timeoutSec) * time.Second,
	}
}

// TestAIConnectionAsync 在后台协程中请求 /models 验证连接并拉取可用模型（兼容免 Key 的 LM Studio）。
func (w *WindowController) TestAIConnectionAsync() {
	cfg := w.currentConfig()
	ep := aiEndpointFromConfig(cfg)
	ep.Timeout = 15 * time.Second

	w.AI.mu.Lock()
	if w.AI.testCancel != nil {
		w.AI.testCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.AI.testRunID++
	myID := w.AI.testRunID
	w.AI.testCancel = cancel
	w.AI.testingConn = true
	w.AI.connStatusOK = false
	w.AI.connStatusMsg = i18n.T("正在连接接口并拉取模型列表…", "Connecting and fetching models…")
	w.AI.mu.Unlock()

	cli := w.aiClient()
	go func() {
		defer cancel()
		var models []ai.ModelInfo
		var err error
		guardErr := w.Guard.RunWithError("ai", func() error {
			models, err = cli.ListModels(ctx, ep)
			return err
		})
		if err == nil && guardErr != nil {
			err = guardErr
		}

		ids := make([]string, 0, len(models))
		for _, m := range models {
			ids = append(ids, m.ID)
		}

		w.AI.mu.Lock()
		if w.AI.testRunID != myID {
			w.AI.mu.Unlock()
			return
		}
		w.AI.testingConn = false
		w.AI.testCancel = nil
		if err != nil {
			w.AI.connStatusOK = false
			w.AI.connStatusMsg = err.Error()
			w.AI.mu.Unlock()
			w.runOnUI(func() {})
			return
		}
		w.AI.connStatusOK = true
		w.AI.discoveredModels = ids
		if len(ids) == 0 {
			w.AI.connStatusMsg = i18n.T("连接成功，但接口未返回模型（请确认 LM Studio 已加载模型）", "Connected, but no models returned (ensure a model is loaded)")
		} else {
			w.AI.connStatusMsg = i18n.Tf("连接成功，发现 %d 个模型", "Connected, found %d model(s)", len(ids))
		}
		w.AI.mu.Unlock()

		w.runOnUI(func() {
			if len(ids) > 0 {
				cur := w.currentConfig()
				if cur.AI.Provider == config.AIProviderLMStudio && strings.TrimSpace(cur.AI.Model) == "" {
					w.updateConfig(func(c *config.Config) {
						if strings.TrimSpace(c.AI.Model) == "" {
							c.AI.Model = ids[0]
						}
					})
				}
			}
		})
	}()
}

func (w *WindowController) cancelAITest() {
	w.AI.mu.Lock()
	cancel := w.AI.testCancel
	w.AI.testCancel = nil
	w.AI.testingConn = false
	w.AI.testRunID++
	w.AI.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// OpenAIInline 在当前活动 Markdown 标签页中打开内联 AI 浮窗；若传入 autoTask 则立即执行。
func (w *WindowController) OpenAIInline(autoTask ai.TaskKind) {
	tab := w.activeTab()
	if tab == nil {
		return
	}
	if tab.IsPDF && tab.PDF != nil {
		w.notify(i18n.T("暂不支持 PDF 选区 AI", "PDF AI Coming Soon"), i18n.T("Phase 1 内联 AI 助手目前仅支持 Markdown 文档", "Phase 1 inline AI assistant supports Markdown documents"), "info")
		return
	}
	cfg := w.currentConfig()
	if !cfg.AI.Enabled {
		w.Settings.OpenTab(settingsview.TabAI)
		w.notify(i18n.T("请先启用 AI 助手", "Enable AI Assistant First"), i18n.T("请在设置 → AI 助手中开启并配置模型接口", "Turn on AI Assistant and configure your endpoint in Settings"), "info")
		return
	}
	if tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}

	b := tab.Editor.Buffer
	docPath, docTitle := "", "Untitled.md"
	if tab.Host != nil {
		st := tab.Host.State()
		docPath = st.Path
		if strings.TrimSpace(st.Name) != "" {
			docTitle = st.Name
		}
	}

	target := aiTarget{
		tab:      tab,
		editor:   tab.Editor,
		buf:      b,
		host:     tab.Host,
		path:     docPath,
		docTitle: docTitle,
		version:  b.Version(),
	}

	if sels := tab.Editor.Selections(); len(sels) > 0 {
		s, e := sels[0].Start(), sels[0].End()
		if e < s {
			s, e = e, s
		}
		if e > s {
			if cfg.EnableLivePreview {
				s, e = livepreview.ExpandSelectionForMarkdownCopy(b, s, e)
			}
			target.selStart = s
			target.selEnd = e
			target.hasSel = true
			target.sourceText = b.Slice(s, e)
			if cr, ok := tab.Editor.Rect(s); ok && cr.H > 0 {
				target.anchorRect = cr
				target.hasAnchor = true
			}
		} else {
			target.selStart = s
			target.selEnd = s
			if cr, ok := tab.Editor.Rect(s); ok && cr.H > 0 {
				target.anchorRect = cr
				target.hasAnchor = true
			}
		}
	} else {
		cur := tab.Editor.Cursor()
		target.selStart = cur
		target.selEnd = cur
		if cr, ok := tab.Editor.Rect(cur); ok && cr.H > 0 {
			target.anchorRect = cr
			target.hasAnchor = true
		}
	}

	w.Palette.Close()
	w.WorkspaceSearchOpen = false
	w.QuickFinderOpen = false
	w.closeFindOverlay()
	w.closeMarkdownNotePopover()
	w.BlockPickerOpen = false

	w.CancelAIRun()
	w.AI.mu.Lock()
	w.AI.streamedRaw = ""
	w.AI.reasoning = ""
	w.AI.output = ""
	w.AI.tokens = nil
	w.AI.errMsg = ""
	w.AI.activeTask = ""
	w.AI.resolvedModel = ""
	w.AI.elapsed = 0
	w.AI.mu.Unlock()

	w.AI.open = true
	w.AI.target = target
	w.AI.promptNeedFocus = true
	w.AI.scroll = ui.ScrollState{}

	if autoTask != "" {
		w.RunAITask(autoTask, "")
	}
}

// CloseAIInline 取消进行中的生成并关闭内联 AI 浮窗。
func (w *WindowController) CloseAIInline() {
	w.CancelAIRun()
	w.AI.open = false
	w.AI.promptNeedFocus = false
}

// CancelAIRun 中止正在进行的 AI SSE 流式请求。
func (w *WindowController) CancelAIRun() {
	w.AI.mu.Lock()
	cancel := w.AI.cancel
	w.AI.cancel = nil
	w.AI.running = false
	if strings.TrimSpace(w.AI.output) == "" && strings.TrimSpace(w.AI.streamedRaw) != "" {
		w.AI.output = ai.CleanTaskOutput(w.AI.activeTask, w.AI.streamedRaw, w.AI.tokens)
	}
	w.AI.runID++
	if !w.AI.startedAt.IsZero() && w.AI.elapsed == 0 {
		w.AI.elapsed = time.Since(w.AI.startedAt)
	}
	w.AI.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RunAITask 基于当前 target 与任务类型发起异步 SSE 流式请求。
func (w *WindowController) RunAITask(kind ai.TaskKind, customPrompt string) {
	if kind == "" {
		kind = ai.TaskCustom
	}
	cfg := w.currentConfig()
	ep := aiEndpointFromConfig(cfg)
	if _, err := ai.NormalizeBaseURL(ep.BaseURL); err != nil {
		w.AI.mu.Lock()
		w.AI.errMsg = err.Error()
		w.AI.mu.Unlock()
		return
	}

	target := w.AI.target
	if kind == ai.TaskCustom && strings.TrimSpace(customPrompt) == "" && !target.hasSel {
		w.AI.mu.Lock()
		w.AI.errMsg = i18n.T("请输入指令，或先选中一段文本再使用快捷技能", "Enter an instruction or select text first")
		w.AI.mu.Unlock()
		return
	}

	if kind != ai.TaskCustom && !target.hasSel && target.buf != nil && target.editor != nil {
		if ps, pe, txt, ok := captureParagraphAtOffset(target.buf, target.selStart); ok {
			target.selStart = ps
			target.selEnd = pe
			target.sourceText = txt
			target.hasSel = true
			target.version = target.buf.Version()
			w.AI.target = target
		} else {
			w.AI.mu.Lock()
			w.AI.errMsg = i18n.T("请先选中一段文字或将光标置于非空段落", "Select text or place cursor inside a non-empty paragraph")
			w.AI.mu.Unlock()
			return
		}
	}

	msgs, tokens := ai.BuildMessages(ai.TaskRequest{
		Kind:              kind,
		Selection:         target.sourceText,
		CustomPrompt:      customPrompt,
		DocTitle:          target.docTitle,
		ExtraSystemPrompt: cfg.AI.SystemPrompt,
	})

	w.AI.mu.Lock()
	prevCancel := w.AI.cancel
	ctx, cancel := context.WithCancel(context.Background())
	w.AI.runID++
	myID := w.AI.runID
	w.AI.cancel = cancel
	w.AI.running = true
	w.AI.activeTask = kind
	w.AI.streamedRaw = ""
	w.AI.reasoning = ""
	w.AI.output = ""
	w.AI.tokens = tokens
	w.AI.errMsg = ""
	w.AI.resolvedModel = ""
	w.AI.startedAt = time.Now()
	w.AI.elapsed = 0
	w.AI.lastUIUpdate = time.Time{}
	w.AI.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}

	cli := w.aiClient()
	toksCopy := append([]string(nil), tokens...)

	go func() {
		defer cancel()
		var liveBuf strings.Builder
		var reasonBuf strings.Builder
		var firstVisSent bool

		finalRaw, usedModel, err := func() (string, string, error) {
			var out, mdl string
			var callErr error
			gErr := w.Guard.RunWithError("ai", func() error {
				out, mdl, callErr = cli.StreamChat(ctx, ep, ai.ChatRequest{
					Messages: msgs,
					Model:    ep.Model,
					Stream:   true,
				}, func(delta ai.StreamDelta) {
					if delta.Content != "" {
						liveBuf.WriteString(delta.Content)
					}
					if delta.Reasoning != "" {
						reasonBuf.WriteString(delta.Reasoning)
					}
					now := time.Now()
					w.AI.mu.Lock()
					if w.AI.runID != myID {
						w.AI.mu.Unlock()
						return
					}
					if delta.Content != "" {
						w.AI.streamedRaw = liveBuf.String()
					}
					if delta.Reasoning != "" {
						w.AI.reasoning = reasonBuf.String()
					}
					shouldNotify := delta.Done ||
						(!firstVisSent && delta.Content != "") ||
						now.Sub(w.AI.lastUIUpdate) >= 35*time.Millisecond
					if shouldNotify {
						if delta.Content != "" {
							firstVisSent = true
						}
						w.AI.lastUIUpdate = now
					}
					w.AI.mu.Unlock()
					if shouldNotify {
						w.runOnUI(func() {})
					}
				})
				return callErr
			})
			if callErr == nil && gErr != nil {
				callErr = gErr
			}
			return out, mdl, callErr
		}()

		w.AI.mu.Lock()
		if w.AI.runID != myID {
			w.AI.mu.Unlock()
			return
		}
		w.AI.running = false
		w.AI.cancel = nil
		w.AI.elapsed = time.Since(w.AI.startedAt)
		if usedModel != "" {
			w.AI.resolvedModel = usedModel
		}
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				w.AI.errMsg = err.Error()
			}
			if strings.TrimSpace(finalRaw) != "" {
				w.AI.output = ai.CleanTaskOutput(kind, finalRaw, toksCopy)
			}
			w.AI.mu.Unlock()
			w.runOnUI(func() {})
			return
		}
		w.AI.streamedRaw = finalRaw
		w.AI.output = ai.CleanTaskOutput(kind, finalRaw, toksCopy)
		w.AI.errMsg = ""
		w.AI.mu.Unlock()
		w.runOnUI(func() {})
	}()
}

func captureParagraphAtOffset(b *editor.Buffer, off int) (int, int, string, bool) {
	if b == nil || b.Len() == 0 {
		return 0, 0, "", false
	}
	if off < 0 {
		off = 0
	} else if off > b.Len() {
		off = b.Len()
	}
	pos := b.Pos(off)
	lineCount := b.LineCount()
	if pos.Line < 0 || pos.Line >= lineCount {
		return 0, 0, "", false
	}
	if strings.TrimSpace(b.Line(pos.Line)) == "" {
		return 0, 0, "", false
	}
	startLine := pos.Line
	for startLine > 0 && strings.TrimSpace(b.Line(startLine-1)) != "" {
		startLine--
	}
	endLine := pos.Line
	for endLine+1 < lineCount && strings.TrimSpace(b.Line(endLine+1)) != "" {
		endLine++
	}
	startOff := b.Offset(editor.Pos{Line: startLine, Col: 0})
	lastLen := len(strings.TrimRight(b.Line(endLine), "\r"))
	endOff := b.Offset(editor.Pos{Line: endLine, Col: lastLen})
	if endOff <= startOff {
		return 0, 0, "", false
	}
	return startOff, endOff, b.Slice(startOff, endOff), true
}

func (w *WindowController) aiTargetAliveAndFresh(t aiTarget) bool {
	if !w.pluginTargetAlive(pluginTarget{
		tab:    t.tab,
		editor: t.editor,
		buf:    t.buf,
		host:   t.host,
		path:   t.path,
	}) {
		return false
	}
	return t.buf.Version() == t.version
}

func (w *WindowController) finishAIDocEdit(t aiTarget) {
	ver := t.buf.Version()
	if t.tab != nil {
		t.tab.lastObservedEditVer = ver
		if t.tab == w.activeTab() {
			w.lastObservedEditVer = ver
		}
		w.syncTabBufferToHost(t.tab)
	} else {
		w.lastObservedEditVer = ver
		if t.host != nil {
			t.host.Set(t.buf.String())
		}
	}
	w.cachedValid = false
}

func (w *WindowController) writeClipboardIfLive(text string) {
	if text == "" || w.window() == nil {
		return
	}
	mygo.Clipboard.WriteText(text)
}

// ApplyAIReplace 使用生成结果替换选区（或插入光标处），单次 b.Edit 保证可一键 Ctrl+Z 撤销。
func (w *WindowController) ApplyAIReplace() bool {
	snap := w.AI.snapshot()
	out := strings.TrimSpace(snap.Output)
	if out == "" {
		return false
	}
	t := w.AI.target
	if !w.aiTargetAliveAndFresh(t) {
		w.writeClipboardIfLive(out)
		w.notify(i18n.T("AI 结果未写回", "AI Output Not Applied"), i18n.T("生成期间文档已切换或修改，结果已复制到剪贴板以免误覆盖", "Document changed while generating; output copied to clipboard instead"), "warning")
		return false
	}
	s, e := t.selStart, t.selEnd
	if s < 0 {
		s = 0
	}
	if e > t.buf.Len() {
		e = t.buf.Len()
	}
	if e < s {
		s, e = e, s
	}
	t.buf.Edit(editor.Edit{Start: s, End: e, Text: out})
	t.editor.Select(s+len(out), s+len(out))
	w.finishAIDocEdit(t)
	w.CloseAIInline()
	w.notify(i18n.T("已应用 AI 结果", "AI Result Applied"), i18n.T("可按 Ctrl+Z 随时撤销", "Press Ctrl+Z to undo anytime"), "success")
	return true
}

// ApplyAIInsertBelow 将生成结果以新段落形式插入到选区结束行下方（或光标所在行下方），保留原文。
func (w *WindowController) ApplyAIInsertBelow() bool {
	snap := w.AI.snapshot()
	out := strings.TrimSpace(snap.Output)
	if out == "" {
		return false
	}
	t := w.AI.target
	if !w.aiTargetAliveAndFresh(t) {
		w.writeClipboardIfLive(out)
		w.notify(i18n.T("AI 结果未插入", "AI Output Not Inserted"), i18n.T("生成期间文档已切换或修改，结果已复制到剪贴板以免写错位置", "Document changed while generating; output copied to clipboard instead"), "warning")
		return false
	}
	insertAt := t.selEnd
	if insertAt < 0 {
		insertAt = 0
	}
	if insertAt > t.buf.Len() {
		insertAt = t.buf.Len()
	}
	if t.hasSel && insertAt > t.selStart {
		endPos := t.buf.Pos(insertAt)
		if endPos.Col == 0 && endPos.Line > 0 {
			endPos = t.buf.Pos(insertAt - 1)
		}
		lineLen := len(strings.TrimRight(t.buf.Line(endPos.Line), "\r"))
		insertAt = t.buf.Offset(editor.Pos{Line: endPos.Line, Col: lineLen})
	} else if !t.hasSel {
		pos := t.buf.Pos(insertAt)
		lineLen := len(strings.TrimRight(t.buf.Line(pos.Line), "\r"))
		insertAt = t.buf.Offset(editor.Pos{Line: pos.Line, Col: lineLen})
	}
	snippet := "\n\n" + out
	caret := insertAt + len(snippet)
	if insertAt < t.buf.Len() {
		rest := t.buf.Slice(insertAt, min(t.buf.Len(), insertAt+2))
		if !strings.HasPrefix(rest, "\n\n") && !strings.HasPrefix(rest, "\r\n\r\n") {
			if strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "\r\n") {
				snippet += "\n"
			} else {
				snippet += "\n\n"
			}
		}
	}
	t.buf.Edit(editor.Edit{Start: insertAt, End: insertAt, Text: snippet})
	t.editor.Select(caret, caret)
	w.finishAIDocEdit(t)
	w.CloseAIInline()
	w.notify(i18n.T("已插入到选区下方", "Inserted Below Selection"), i18n.T("可按 Ctrl+Z 随时撤销", "Press Ctrl+Z to undo anytime"), "success")
	return true
}

// ApplyAISaveAsNote 将生成结果保存为无损伴生批注（.mdmygo/<doc>.notes.json），绝不污染原始 .md 文档。
func (w *WindowController) ApplyAISaveAsNote() bool {
	snap := w.AI.snapshot()
	out := strings.TrimSpace(snap.Output)
	if out == "" {
		return false
	}
	t := w.AI.target
	if t.tab == nil || t.buf == nil {
		return false
	}
	if !w.aiTargetAliveAndFresh(t) {
		w.writeClipboardIfLive(out)
		w.notify(i18n.T("未保存为批注", "Could Not Save Note"), i18n.T("生成期间文档已切换或修改，结果已复制到剪贴板以免写错位置", "Document changed while generating; output copied to clipboard instead"), "warning")
		return false
	}
	w.ensureTabAnnotationsLoaded(t.tab)
	if curCfg := w.currentConfig(); !curCfg.ShowAnnotations || curCfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
	}
	sOff, eOff := t.selStart, t.selEnd
	if sOff < 0 {
		sOff = 0
	}
	if eOff > t.buf.Len() {
		eOff = t.buf.Len()
	}
	if eOff < sOff {
		sOff, eOff = eOff, sOff
	}
	quote := ""
	if t.hasSel && eOff > sOff {
		sOff, eOff = livepreview.TrimSelectionForAnnotationQuote(t.buf, sOff, eOff)
		quote = strings.TrimSpace(t.buf.Slice(sOff, eOff))
	}
	lineIdx := t.buf.Pos(sOff).Line
	endLine := t.buf.Pos(eOff).Line
	if quote == "" {
		quote = strings.TrimSpace(t.sourceText)
	}
	if quote == "" {
		quote = strings.TrimSpace(strings.TrimRight(t.buf.Line(lineIdx), "\r"))
	}
	now := time.Now()
	note := annotations.Note{
		ID:          annotations.NewID(),
		Kind:        annotations.TargetText,
		Style:       annotations.StyleHighlight,
		Color:       w.preferredAnnotationColor(),
		Line:        lineIdx,
		EndLine:     endLine,
		StartOffset: sOff,
		EndOffset:   eOff,
		Quote:       quote,
		Body:        out,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	w.closeMarkdownNotePopover()
	w.commitActiveAnnotationEdit()
	w.pushAnnotationUndo(t.tab)
	t.tab.Notes = append(t.tab.Notes, note)
	w.saveTabAnnotations(t.tab)
	w.RightDrawerTab = "notes"
	w.AnnotationPanelOpen = true
	w.ActiveAnnotationID = note.ID
	w.AnnotationScrollPending = true
	t.tab.NotesRev++
	w.CloseAIInline()
	w.notify(i18n.T("已存为伴生批注", "Saved as Note"), i18n.T("已写入右侧批注抽屉，原文档未改动", "Added to Notes drawer without modifying source"), "success")
	return true
}

// CopyAIOutput 复制 AI 输出内容到剪贴板。
func (w *WindowController) CopyAIOutput() bool {
	snap := w.AI.snapshot()
	out := strings.TrimSpace(snap.Output)
	if out == "" {
		out = strings.TrimSpace(snap.StreamedRaw)
	}
	if out == "" {
		return false
	}
	if w.window() != nil {
		w.copyTextToClipboard(out)
	}
	return true
}

func (w *WindowController) renderAIInlinePopoverForTab(c *ui.Context, cfg config.Config, tab *EditorTab, viewW, viewH, minTop float32) {
	if !w.AI.open || tab == nil || w.AI.target.tab != tab {
		return
	}
	if w.Palette.Open || w.Settings.Open || w.WorkspaceSearchOpen || w.QuickFinderOpen || w.Finding {
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		w.CloseAIInline()
		return
	}

	if minTop < 10 {
		minTop = 10
	}
	t := c.Theme()
	snap := w.AI.snapshot()
	if snap.Running {
		c.AnimationFrame()
	}

	popW := float32(540)
	if viewW > 24 && popW > viewW-24 {
		popW = viewW - 24
	}
	if popW < 280 {
		popW = 280
	}

	presets := ai.BuiltinPresets()
	displayText := snap.Output
	if snap.Running && snap.StreamedRaw != "" {
		displayText = ai.RestoreMarkdown(ai.StripOuterMarkdownFence(snap.StreamedRaw), snap.Tokens)
	}
	hasOutput := strings.TrimSpace(snap.Output) != ""
	previewMaxH := float32(280)
	if viewH > 0 {
		previewMaxH = min(float32(280), max(float32(80), viewH-minTop-16-176))
	}
	estH := float32(128)
	if snap.ErrMsg != "" {
		estH += 76
	}
	if strings.TrimSpace(displayText) != "" {
		estH += previewMaxH + 56
	} else if snap.Running {
		estH += 48
	}

	px := float32(12)
	py := max(minTop, float32(48))
	if viewW > popW+24 {
		px = (viewW - popW) * 0.5
	}
	if w.AI.target.hasAnchor {
		ar := w.AI.target.anchorRect
		px = max(12, ar.X)
		py = ar.Y + ar.H + 10
		if viewH > 0 && py+estH > viewH-12 {
			if ar.Y-10-estH >= minTop {
				py = ar.Y - 10 - estH
			} else {
				py = max(minTop, viewH-estH-12)
			}
		}
	}
	if viewW > 0 && px+popW > viewW-12 {
		px = max(12, viewW-popW-12)
	}
	if viewH > 0 && py+estH > viewH-12 {
		py = max(minTop, viewH-estH-12)
	}
	if py < minTop {
		py = minTop
	}

	shadowCol := ui.RGBA(15, 23, 42, 0.18)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.55)
	}
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}

	card := ui.Column(c.Key("ai-inline-popover")).Absolute().Left(px).Top(py).Width(popW).
		Padding(10, 12).Gap(8).Transition(uianim.FloatingDrop())
	if cfg.GlassEffect {
		liquidglass.ApplyInteractive(c, "ai-inline-popover", card, t, liquidglass.KindStrong, 16)
	} else {
		card.Radius(14).Background(t.Surface).Border(1, t.Border).Shadow(0, 12, 32, 0, shadowCol)
	}

	// Drive the popover's tracked ScrollState directly so wheel events never leak to the editor below.
	card.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
			return false
		}
		dx, dy := ev.DX, ev.DY
		if (ev.Mods&ui.Shift) != 0 && dx == 0 {
			dx, dy = dy, 0
		}
		if dy == 0 && dx != 0 && w.AI.scroll.MaxX <= 0 {
			return false
		}
		nextX, nextY := w.AI.scroll.X, w.AI.scroll.Y
		if dy != 0 {
			if w.AI.scroll.MaxY > 0 {
				nextY = max(0, min(w.AI.scroll.MaxY, w.AI.scroll.Y+dy))
			} else {
				nextY = 0
			}
		}
		if dx != 0 && w.AI.scroll.MaxX > 0 {
			nextX = max(0, min(w.AI.scroll.MaxX, w.AI.scroll.X+dx))
		}
		if nextX != w.AI.scroll.X || nextY != w.AI.scroll.Y {
			w.AI.scroll.X = nextX
			w.AI.scroll.Y = nextY
			c.AnimationFrame()
		}
		return true
	})

	copied := c.Now().Before(w.AI.copiedUntil)
	if copied {
		c.AnimationFrame()
	}

	var pendingAction func()
	card.Children(func() {
		ui.Row(c.Key("ai-hdr-row")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Sparkles).FontSize(fs + 3).TextColor(t.Accent).Shrink(0)
			in := ui.TextInput(c.Key("ai-prompt-input"), &w.AI.prompt).
				Placeholder(i18n.T("输入指令（例如：整理成三列对比表），按回车执行…", "Ask AI (e.g. summarize into 3 bullets), press Enter…")).
				FontSize(fs).Radius(8).Grow(1).MinWidth(0)
			if cfg.GlassEffect {
				liquidglass.ApplyGlassInput(in, t.Dark, 8)
			}
			if w.AI.promptNeedFocus {
				in.AutoFocus()
				in.Focus()
				w.AI.promptNeedFocus = false
			}
			if in.Submitted() && !snap.Running {
				prompt := w.AI.prompt
				pendingAction = func() { w.RunAITask(ai.TaskCustom, prompt) }
			}

			if snap.Running {
				stopBtn := ui.Button(c.Key("ai-stop-btn"), i18n.T("停止", "Stop")).KeepFocus().Shrink(0).
					FontSize(fs-0.5).Padding(4, 10).Radius(8).
					Background(t.Danger.Alpha(0.14)).TextColor(t.Danger).Border(1, t.Danger.Alpha(0.35))
				if stopBtn.Clicked() {
					pendingAction = w.CancelAIRun
				}
			} else {
				runBtn := ui.PrimaryButton(c.Key("ai-run-btn"), i18n.T("运行", "Run")).KeepFocus().Shrink(0).
					FontSize(fs-0.5).Padding(4, 11).Radius(8)
				if runBtn.Clicked() {
					prompt := w.AI.prompt
					pendingAction = func() { w.RunAITask(ai.TaskCustom, prompt) }
				}
			}

			setTip := i18n.T("AI 设置", "AI Settings")
			setBtn := ui.Box(c.Key("ai-open-settings")).Role(ui.RoleButton).KeepFocus().Shrink(0).
				Label(setTip).Tooltip(i18n.T("打开 AI 模型与接口设置", "Open AI Settings")).
				Size(26, 26).Radius(7).Center().Cursor(ui.CursorPointer)
			if setBtn.Hovered() {
				setBtn.Background(t.Border.Alpha(0.38))
			}
			setBtn.Children(func() { ui.Icon(c, icons.Settings).FontSize(fs + 1).TextColor(t.TextMuted) })
			if setBtn.Clicked() {
				pendingAction = func() { w.Settings.OpenTab(settingsview.TabAI) }
			}

			closeTip := i18n.T("关闭 AI 浮窗 (Esc)", "Close AI Popover (Esc)")
			closeBtn := ui.Box(c.Key("ai-close-btn")).Role(ui.RoleButton).KeepFocus().Shrink(0).
				Label(closeTip).Tooltip(i18n.T("关闭 (Esc)", "Close (Esc)")).
				Size(26, 26).Radius(7).Center().Cursor(ui.CursorPointer)
			if closeBtn.Hovered() {
				closeBtn.Background(t.Border.Alpha(0.38))
			}
			closeBtn.Children(func() { ui.Icon(c, icons.Close).FontSize(fs + 0.5).TextColor(t.TextMuted) })
			if closeBtn.Clicked() {
				pendingAction = w.CloseAIInline
			}
		})

		ui.Row(c).FillWidth().Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
			for _, pr := range presets {
				preset := pr
				active := snap.ActiveTask == preset.Kind && (snap.Running || hasOutput || snap.ErrMsg != "")
				chip := ui.Button(c.Key("ai-preset-"+string(preset.Kind)), preset.Label()).KeepFocus().Shrink(0).
					Tooltip(preset.Desc()).FontSize(fs-0.8).Padding(3, 9).Radius(999).Cursor(ui.CursorPointer)
				if active {
					chip.Background(t.Accent.Alpha(0.16)).TextColor(t.Accent).Border(1, t.Accent.Alpha(0.45))
				} else {
					chipBg := t.Background
					chipBorder := t.Border
					if cfg.GlassEffect {
						chipBg = liquidglass.FillSubtle(t.Dark)
						chipBorder = liquidglass.HairlineBorder(t.Dark)
					}
					chip.Background(chipBg).TextColor(t.Text.Alpha(0.88)).Border(1, chipBorder)
				}
				if chip.Clicked() {
					kind := preset.Kind
					pendingAction = func() { w.RunAITask(kind, "") }
				}
			}

			ui.Box(c).Grow(1)
			badgeText := i18n.T("当前段落", "Paragraph")
			if w.AI.target.hasSel {
				badgeText = i18n.Tf("已选 %d 字", "%d chars", len([]rune(w.AI.target.sourceText)))
			}
			ui.Text(c, badgeText).FontSize(fs - 1.6).TextColor(t.TextMuted).Shrink(0)
		})

		if snap.ErrMsg != "" {
			ui.Column(c.Key("ai-err-box")).FillWidth().Padding(9, 11).Gap(6).Radius(9).
				Background(t.Danger.Alpha(0.09)).Border(1, t.Danger.Alpha(0.32)).Children(func() {
				ui.Text(c, snap.ErrMsg).FontSize(fs - 0.4).TextColor(t.Danger).FillWidth()
				ui.Row(c).Gap(6).Children(func() {
					if ui.Button(c.Key("ai-err-settings"), i18n.T("打开 AI 设置", "Open AI Settings")).KeepFocus().Shrink(0).
						FontSize(fs-1).Padding(3, 9).Radius(7).Clicked() {
						pendingAction = func() { w.Settings.OpenTab(settingsview.TabAI) }
					}
					if snap.ActiveTask != "" {
						if ui.Button(c.Key("ai-err-retry"), i18n.T("重试", "Retry")).KeepFocus().Shrink(0).
							FontSize(fs-1).Padding(3, 9).Radius(7).Clicked() {
							task := snap.ActiveTask
							prompt := w.AI.prompt
							pendingAction = func() { w.RunAITask(task, prompt) }
						}
					}
				})
			})
		} else if snap.Running && strings.TrimSpace(displayText) == "" {
			waitLabel := i18n.T("正在生成…", "Generating…")
			if strings.TrimSpace(snap.Reasoning) != "" {
				waitLabel = i18n.T("模型思考中…", "Model is thinking…")
			}
			rowBg := t.Background.Alpha(0.7)
			rowBorder := t.Border.Alpha(0.7)
			if cfg.GlassEffect {
				rowBg = liquidglass.FillSubtle(t.Dark)
				rowBorder = liquidglass.HairlineBorder(t.Dark)
			}
			ui.Row(c.Key("ai-loading-row")).FillWidth().Padding(10, 12).Gap(8).AlignItems(ui.Center).
				Radius(9).Background(rowBg).Border(1, rowBorder).Children(func() {
				ui.Icon(c, icons.Sparkles).FontSize(fs + 1).TextColor(t.Accent).Shrink(0)
				ui.Text(c, waitLabel).FontSize(fs - 0.3).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				ui.Text(c, fmt.Sprintf("%.1fs", snap.Elapsed.Seconds())).FontSize(fs - 1.2).TextColor(t.TextMuted).Shrink(0)
			})
		}

		if strings.TrimSpace(displayText) != "" {
			baseDir := ""
			if w.AI.target.path != "" {
				baseDir = filepath.Dir(w.AI.target.path)
			}
			proseFamily := fonts.BuildFontStack(cfg.FontFamily, cfg.FontFallbacks, livepreview.ProseFont)
			renderOpts := livepreview.MarkdownNoteRenderOpts{
				FontFamily: proseFamily,
				FontSize:   max(float32(12.5), float32(cfg.FontSize)-1.5),
				BaseDir:    baseDir,
				ThemeSpec:  w.themeSpec,
				UIState:    tab.LiveUI,
				OnOpenLink: w.OpenMarkdownLink,
				KeyPrefix:  "ai-prev",
			}
			prevBg := t.Background
			prevBorder := t.Border.Alpha(0.85)
			if cfg.GlassEffect {
				prevBg = liquidglass.FillSubtle(t.Dark)
				prevBorder = liquidglass.HairlineBorder(t.Dark)
			}
			ui.Scroll(c.Key("ai-preview-scroll")).TrackScroll(&w.AI.scroll).FillWidth().MaxHeight(previewMaxH).
				Padding(10, 12).Radius(9).Background(prevBg).Border(1, prevBorder).Children(func() {
				livepreview.RenderMarkdownNote(c, displayText, renderOpts)
			})
		}

		if !snap.Running && hasOutput {
			ui.Row(c.Key("ai-ftr-row")).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Padding(2, 0, 0, 0).Children(func() {
				primaryLabel := i18n.T("插入光标处", "Insert")
				if w.AI.target.hasSel {
					primaryLabel = i18n.T("替换选区", "Replace")
				}
				if ui.PrimaryButton(c.Key("ai-apply-replace"), primaryLabel).KeepFocus().Shrink(0).
					FontSize(fs-0.6).Padding(4, 11).Radius(8).Clicked() {
					pendingAction = func() { w.ApplyAIReplace() }
				}
				if ui.Button(c.Key("ai-apply-below"), i18n.T("插入下方", "Insert Below")).KeepFocus().Shrink(0).
					FontSize(fs-0.6).Padding(4, 10).Radius(8).Clicked() {
					pendingAction = func() { w.ApplyAIInsertBelow() }
				}
				if ui.Button(c.Key("ai-apply-note"), i18n.T("存为批注", "Save as Note")).KeepFocus().Shrink(0).
					FontSize(fs-0.6).Padding(4, 10).Radius(8).Clicked() {
					pendingAction = func() { w.ApplyAISaveAsNote() }
				}
				copyLabel := i18n.T("复制", "Copy")
				if copied {
					copyLabel = i18n.T("已复制", "Copied")
				}
				if ui.Button(c.Key("ai-copy-btn"), copyLabel).KeepFocus().Shrink(0).
					FontSize(fs-0.6).Padding(4, 9).Radius(8).Clicked() {
					out := strings.TrimSpace(snap.Output)
					if out == "" {
						out = strings.TrimSpace(snap.StreamedRaw)
					}
					if out != "" {
						c.WriteClipboard(out)
						w.AI.copiedUntil = c.Now().Add(900 * time.Millisecond)
						c.AnimationFrame()
					}
				}
				if snap.ActiveTask != "" {
					if ui.Button(c.Key("ai-retry-btn"), i18n.T("重试", "Retry")).KeepFocus().Shrink(0).
						FontSize(fs-0.6).Padding(4, 9).Radius(8).Clicked() {
						task := snap.ActiveTask
						prompt := w.AI.prompt
						pendingAction = func() { w.RunAITask(task, prompt) }
					}
				}
				meta := fmt.Sprintf("%.1fs", snap.Elapsed.Seconds())
				if snap.ResolvedModel != "" {
					meta = snap.ResolvedModel + " · " + meta
				}
				ui.Box(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, meta).FontSize(fs - 1.8).TextColor(t.TextMuted).SingleLine().Ellipsis("…").TextAlign(ui.End)
				})
			})
		} else if snap.Running && strings.TrimSpace(displayText) != "" {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("正在流式接收…", "Streaming…")).FontSize(fs - 1.5).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				ui.Text(c, fmt.Sprintf("%.1fs", snap.Elapsed.Seconds())).FontSize(fs - 1.5).TextColor(t.TextMuted).Shrink(0)
			})
		}
	})
	if pendingAction != nil {
		pendingAction()
	}
}
