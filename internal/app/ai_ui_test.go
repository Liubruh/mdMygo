package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/ai"
	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/settingsview"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func waitForAI(t *testing.T, ctrl *WindowController) aiSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap := ctrl.AI.snapshot()
		if !snap.Running {
			return snap
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for AI stream to finish")
	return aiSnapshot{}
}

func waitForAIConn(t *testing.T, ctrl *WindowController) aiConnSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap := ctrl.AI.connSnapshot()
		if !snap.Testing {
			return snap
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for AI connection test")
	return aiConnSnapshot{}
}

func newAITestApp(t *testing.T, docContent string, baseURL string) (*WindowController, *config.Store, string) {
	t.Helper()
	ws := t.TempDir()
	docPath := filepath.Join(ws, "paper.md")
	if err := os.WriteFile(docPath, []byte(docContent), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Update(func(c *config.Config) {
		c.AI.Enabled = true
		c.AI.Provider = config.AIProviderLMStudio
		c.AI.BaseURL = baseURL
		c.AI.APIKey = ""
		c.AI.Model = ""
		c.AI.Temperature = 0.2
		c.AI.TimeoutSeconds = 30
	})
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}
	return ctrl, store, docPath
}

func TestAIDefaultDisabledHidesSelectionButtonAndRoutesToSettings(t *testing.T) {
	prev := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prev))

	ws := t.TempDir()
	docPath := filepath.Join(ws, "note.md")
	src := "一段测试文本用于验证默认关闭状态。"
	if err := os.WriteFile(docPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(docPath); err != nil {
		t.Fatal(err)
	}
	if ctrl.currentConfig().AI.Enabled {
		t.Fatalf("expected AI.Enabled to default to false")
	}

	ctrl.Editor.Select(0, len(src))
	tester := ui.NewTester(ctrl.View, 1180, 760)
	tester.Frame()
	tester.Frame()

	aiLabel := "AI 助手：翻译 / 转表格 / 提炼要点 (Ctrl+J)"
	if _, ok := tester.Access(aiLabel); ok {
		t.Fatalf("expected AI button hidden in selection bar when AI.Enabled is false")
	}

	ctrl.OpenAIInline("")
	if ctrl.AI.open {
		t.Fatalf("expected AI popover not to open when disabled")
	}
	if !ctrl.Settings.Open || ctrl.Settings.ActiveTab != settingsview.TabAI {
		t.Fatalf("expected OpenAIInline when disabled to route to Settings TabAI, open=%v tab=%v", ctrl.Settings.Open, ctrl.Settings.ActiveTab)
	}
}

func TestAISelectionBarPopoverTranslateAndUndo(t *testing.T) {
	prev := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prev))

	var mu sync.Mutex
	var lastUserPrompt string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			if r.Header.Get("Authorization") != "" {
				t.Errorf("expected empty Authorization header for LM Studio")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"lmstudio-qwen-local"}]}`))
		case "/v1/chat/completions":
			var body struct {
				Messages []ai.Message `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			if len(body.Messages) >= 2 {
				lastUserPrompt = body.Messages[1].Content
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			reply := "<think>translate carefully</think>这是一个包含 @@MDMYGO_TOK_0@@ 和 @@MDMYGO_TOK_1@@ 的句子。"
			_, _ = fmt.Fprintf(w, "data: {\"model\":\"lmstudio-qwen-local\",\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", reply)
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src := "# Demo\n\nThis sentence contains `fmt.Println()` and $x_1 + y_2$.\n\nEnd line."
	ctrl, _, _ := newAITestApp(t, src, srv.URL)

	selTarget := "This sentence contains `fmt.Println()` and $x_1 + y_2$."
	sIdx := strings.Index(src, selTarget)
	ctrl.Editor.Select(sIdx, sIdx+len(selTarget))

	tester := ui.NewTester(ctrl.View, 1180, 760)
	tester.Frame()
	tester.Frame()

	aiLabel := "AI 助手：翻译 / 转表格 / 提炼要点 (Ctrl+J)"
	if _, ok := tester.Access(aiLabel); !ok {
		t.Fatalf("expected AI button in selection floating bar, texts=%v", tester.Texts())
	}
	if err := tester.Click(aiLabel); err != nil {
		t.Fatalf("click AI button failed: %v", err)
	}
	tester.Frame()
	if !ctrl.AI.open {
		t.Fatalf("expected AI inline popover opened")
	}
	if _, ok := tester.Access("高亮"); ok {
		t.Fatalf("expected selection bar hidden while AI popover is open")
	}

	// Lightweight Bounds() sanity assertions on open popover controls in glass mode.
	runInfo, okRun := tester.AccessByRole(ui.RoleButton, "运行")
	setInfo, okSet := tester.AccessByRole(ui.RoleButton, "AI 设置")
	closeInfo, okClose := tester.AccessByRole(ui.RoleButton, "关闭 AI 浮窗 (Esc)")
	if !okRun || !okSet || !okClose {
		t.Fatalf("expected popover header controls accessible, run=%v set=%v close=%v", okRun, okSet, okClose)
	}
	for name, info := range map[string]ui.AccessInfo{"run": runInfo, "settings": setInfo, "close": closeInfo} {
		if info.Bounds.H <= 0 || info.Bounds.W <= 0 {
			t.Fatalf("expected positive bounds for %s button, got %+v", name, info.Bounds)
		}
		if info.Bounds.X+info.Bounds.W > 1180 || info.Bounds.Y+info.Bounds.H > 760 {
			t.Fatalf("expected %s button within viewport, got %+v", name, info.Bounds)
		}
	}
	if runInfo.Bounds.X+runInfo.Bounds.W > setInfo.Bounds.X+0.5 || setInfo.Bounds.X+setInfo.Bounds.W > closeInfo.Bounds.X+0.5 {
		t.Fatalf("expected header buttons non-overlapping: run=%+v set=%+v close=%+v", runInfo.Bounds, setInfo.Bounds, closeInfo.Bounds)
	}

	if err := tester.Click("中 ↔ 英翻译"); err != nil {
		t.Fatalf("click translate preset failed: %v", err)
	}
	snap := waitForAI(t, ctrl)
	if snap.ErrMsg != "" {
		t.Fatalf("unexpected AI error: %s", snap.ErrMsg)
	}
	mu.Lock()
	sent := lastUserPrompt
	mu.Unlock()
	if !strings.Contains(sent, "@@MDMYGO_TOK_0@@") || strings.Contains(sent, "fmt.Println") {
		t.Fatalf("expected protected placeholders sent to model, got %q", sent)
	}
	wantOut := "这是一个包含 `fmt.Println()` 和 $x_1 + y_2$ 的句子。"
	if snap.Output != wantOut {
		t.Fatalf("unexpected cleaned translation output:\ngot:  %q\nwant: %q", snap.Output, wantOut)
	}
	if strings.Contains(snap.Output, "<think>") {
		t.Fatalf("expected <think> stripped from output, got %q", snap.Output)
	}

	tester.Frame()
	if err := tester.Click("替换选区"); err != nil {
		t.Fatalf("click 替换选区 failed: %v", err)
	}
	tester.Frame()
	if ctrl.AI.open {
		t.Fatalf("expected AI popover closed after Replace")
	}
	if !strings.Contains(ctrl.Editor.Buffer.String(), wantOut) {
		t.Fatalf("expected buffer updated with translation, got %q", ctrl.Editor.Buffer.String())
	}

	if !ctrl.Editor.Buffer.Undo() {
		t.Fatalf("expected Undo to revert AI replacement")
	}
	if ctrl.Editor.Buffer.String() != src {
		t.Fatalf("expected exact original text after Undo.\ngot:\n%s\nwant:\n%s", ctrl.Editor.Buffer.String(), src)
	}
}

func TestAIToTableInsertBelowSaveAsNoteAndStaleGuard(t *testing.T) {
	prev := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prev))

	mode := "table"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"local-model-a"},{"id":"local-model-b"}]}`))
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			var reply string
			switch mode {
			case "table":
				reply = "好的，整理如下：\n\n```markdown\n项目 | 优势 | 体积\n--- | :---: | ---:\nmdMygo | 原生极速 | 20MB\nElectron | 生态成熟 | 150MB\n```\n"
			default:
				reply = "纯 Go 原生方案在体积和启动速度上优势明显。\n\n- **体积**：单文件约 20MB\n- **渲染**：Direct3D 11 / Metal 原生 GPU"
			}
			_, _ = fmt.Fprintf(w, "data: {\"model\":\"local-model-a\",\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", reply)
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src := "mdMygo 原生极速 20MB，Electron 生态成熟 150MB。"
	ctrl, store, docPath := newAITestApp(t, src, srv.URL)

	ctrl.TestAIConnectionAsync()
	conn := waitForAIConn(t, ctrl)
	if !conn.OK || len(conn.Models) != 2 || conn.Models[0] != "local-model-a" {
		t.Fatalf("unexpected connection test snapshot: %+v", conn)
	}
	// Wait for runOnUI auto-fill callback separately from worker connSnapshot.Testing.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if store.Get().AI.Model == "local-model-a" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if store.Get().AI.Model != "local-model-a" {
		t.Fatalf("expected LM Studio empty model auto-filled from /models, got %q", store.Get().AI.Model)
	}
	ctrl.Settings.OpenTab(settingsview.TabAI)
	tester := ui.NewTester(ctrl.View, 1180, 760)
	tester.Frame()
	if !tester.HasText("local-model-a") || !tester.HasText("local-model-b") {
		t.Fatalf("expected discovered models displayed in Settings AI tab")
	}
	ctrl.Settings.Close()

	ctrl.Editor.Select(0, len(src))
	ctrl.OpenAIInline(ai.TaskToTable)
	snap := waitForAI(t, ctrl)
	if snap.ErrMsg != "" || !strings.HasPrefix(snap.Output, "| 项目 | 优势 | 体积 |") {
		t.Fatalf("unexpected table output: %+v", snap)
	}
	if !ctrl.ApplyAIReplace() {
		t.Fatalf("expected ApplyAIReplace to succeed")
	}
	dec := livepreview.Compute(ctrl.Editor, livepreview.Options{UIState: ctrl.LiveUI})
	if len(dec.Blocks) == 0 {
		t.Fatalf("expected livepreview to recognize generated GFM table as a block, buf=%q", ctrl.Editor.Buffer.String())
	}

	mode = "summary"
	before := ctrl.Editor.Buffer.String()
	ctrl.Editor.Select(0, len(before))
	ctrl.OpenAIInline(ai.TaskExtractKey)
	snap = waitForAI(t, ctrl)
	if snap.ErrMsg != "" || !strings.Contains(snap.Output, "**体积**") {
		t.Fatalf("unexpected summary output: %+v", snap)
	}
	if !ctrl.ApplyAIInsertBelow() {
		t.Fatalf("expected ApplyAIInsertBelow to succeed")
	}
	after := ctrl.Editor.Buffer.String()
	if !strings.HasPrefix(after, before+"\n\n") || !strings.Contains(after, "单文件约 20MB") {
		t.Fatalf("expected summary inserted below original content, got:\n%s", after)
	}

	beforeNote := ctrl.Editor.Buffer.String()
	ctrl.Editor.Select(0, len("mdMygo"))
	ctrl.OpenAIInline(ai.TaskExtractKey)
	snap = waitForAI(t, ctrl)
	if snap.ErrMsg != "" {
		t.Fatalf("unexpected summary error: %s", snap.ErrMsg)
	}
	if !ctrl.ApplyAISaveAsNote() {
		t.Fatalf("expected ApplyAISaveAsNote to succeed")
	}
	if ctrl.Editor.Buffer.String() != beforeNote {
		t.Fatalf("expected Save as Note NOT to modify source markdown")
	}
	tab := ctrl.activeTab()
	if !ctrl.AnnotationPanelOpen || ctrl.RightDrawerTab != "notes" || len(tab.Notes) != 1 {
		t.Fatalf("expected annotation drawer opened with 1 note, open=%v tab=%q notes=%d", ctrl.AnnotationPanelOpen, ctrl.RightDrawerTab, len(tab.Notes))
	}
	if tab.Notes[0].Style != annotations.StyleHighlight {
		t.Fatalf("expected saved AI note to default to StyleHighlight, got %q", tab.Notes[0].Style)
	}
	diskSrc, _ := os.ReadFile(docPath)
	if string(diskSrc) != src {
		t.Fatalf("expected original file on disk unchanged")
	}
	if !ctrl.UndoAnnotation(tab) || len(tab.Notes) != 0 {
		t.Fatalf("expected UndoAnnotation to revert AI saved note, notes=%d", len(tab.Notes))
	}

	ctrl.Editor.Select(0, 10)
	ctrl.OpenAIInline(ai.TaskExtractKey)
	snap = waitForAI(t, ctrl)
	if snap.ErrMsg != "" {
		t.Fatalf("unexpected error: %s", snap.ErrMsg)
	}
	ctrl.Editor.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "MANUAL EDIT\n"})
	if ctrl.ApplyAIReplace() {
		t.Fatalf("expected ApplyAIReplace to refuse overwrite on stale buffer")
	}
	if ctrl.ApplyAISaveAsNote() {
		t.Fatalf("expected ApplyAISaveAsNote to refuse saving stale annotation anchor")
	}
	if len(tab.Notes) != 0 {
		t.Fatalf("expected no stale note saved, got %d", len(tab.Notes))
	}
	if !strings.HasPrefix(ctrl.Editor.Buffer.String(), "MANUAL EDIT\n") {
		t.Fatalf("expected manual edit preserved when stale guard triggered")
	}
}

func TestAIInsertBelowSeparatesFollowingParagraphAndBottomPopoverFitsViewport(t *testing.T) {
	prev := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prev))

	// 1. Insert below on "first\nsecond" separates the new paragraph cleanly.
	ctrl, _, _ := newAITestApp(t, "first\nsecond", "http://127.0.0.1:1")
	ctrl.Editor.Select(0, len("first"))
	ctrl.OpenAIInline("")
	ctrl.AI.mu.Lock()
	ctrl.AI.output = "result"
	ctrl.AI.mu.Unlock()
	if !ctrl.ApplyAIInsertBelow() {
		t.Fatalf("expected ApplyAIInsertBelow to succeed")
	}
	if got, want := ctrl.Editor.Buffer.String(), "first\n\nresult\n\nsecond"; got != want {
		t.Fatalf("expected separated paragraph.\ngot:  %q\nwant: %q", got, want)
	}

	// 2. Bottom-of-pane selection with tall output keeps action buttons inside 760px viewport.
	longOut := strings.Repeat("这是一段较长的 AI 预览内容用于测试视口底部钳制。\n\n", 18)
	ctrl.Editor.Select(0, len("first"))
	ctrl.OpenAIInline("")
	ctrl.AI.target.anchorRect = ui.Rect{X: 80, Y: 660, W: 200, H: 22}
	ctrl.AI.target.hasAnchor = true
	ctrl.AI.mu.Lock()
	ctrl.AI.output = longOut
	ctrl.AI.streamedRaw = longOut
	ctrl.AI.running = false
	ctrl.AI.mu.Unlock()

	tester := ui.NewTester(ctrl.View, 1180, 760)
	tester.Frame()
	tester.Frame()

	for _, label := range []string{"替换选区", "插入下方", "存为批注"} {
		info, ok := tester.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("expected action button %q visible, texts=%v", label, tester.Texts())
		}
		if info.Bounds.Y < 0 || info.Bounds.Y+info.Bounds.H > 760 {
			t.Fatalf("expected action button %q inside viewport [0,760], got %+v", label, info.Bounds)
		}
	}
}

func TestAITabSwitchClosesPopoverAndOverlaysHideIt(t *testing.T) {
	prev := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prev))

	ws := t.TempDir()
	doc1 := filepath.Join(ws, "one.md")
	doc2 := filepath.Join(ws, "two.md")
	_ = os.WriteFile(doc1, []byte("first doc text"), 0o644)
	_ = os.WriteFile(doc2, []byte("second doc text"), 0o644)

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Update(func(c *config.Config) { c.AI.Enabled = true })
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(doc1); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.OpenFileInNewTab(doc2); err != nil {
		t.Fatal(err)
	}
	ctrl.OpenAIInline("")
	if !ctrl.AI.open {
		t.Fatalf("expected AI popover open on tab 2")
	}

	// Overlay guard: WorkspaceSearchOpen hides popover rendering and clears it via OpenWorkspaceSearch.
	tester := ui.NewTester(ctrl.View, 1180, 760)
	ctrl.WorkspaceSearchOpen = true
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleButton, "关闭 AI 浮窗 (Esc)"); ok {
		t.Fatalf("expected AI popover hidden while WorkspaceSearchOpen is true")
	}
	ctrl.WorkspaceSearchOpen = false
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleButton, "关闭 AI 浮窗 (Esc)"); !ok {
		t.Fatalf("expected AI popover visible again after closing WorkspaceSearchOpen")
	}

	// Switching tabs closes orphaned AI popover so shortcuts and selection bar remain usable.
	ctrl.SwitchTab(ctrl.ActivePane, 0)
	if ctrl.AI.open {
		t.Fatalf("expected SwitchTab to close AI popover opened on previous tab")
	}
}
