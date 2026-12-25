package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
		err  bool
	}{
		{"http://127.0.0.1:1234", "http://127.0.0.1:1234/v1", false},
		{"http://127.0.0.1:1234/", "http://127.0.0.1:1234/v1", false},
		{"http://127.0.0.1:1234/v1/", "http://127.0.0.1:1234/v1", false},
		{"http://127.0.0.1:1234/v1/chat/completions", "http://127.0.0.1:1234/v1", false},
		{"http://localhost:1234/v1/models", "http://localhost:1234/v1", false},
		{"https://openrouter.ai/api/v1/chat/completions", "https://openrouter.ai/api/v1", false},
		{"https://proxy.example.com/openai", "https://proxy.example.com/openai", false},
		{"", "", true},
		{"ftp://example.com/v1", "", true},
		{"http:///v1", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeBaseURL(tc.in)
		if tc.err {
			if err == nil {
				t.Fatalf("NormalizeBaseURL(%q) expected error, got %q", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("NormalizeBaseURL(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeBaseURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveAPIKey(t *testing.T) {
	t.Setenv("MDMYGO_TEST_AI_KEY", "secret-from-env")
	if got := ResolveAPIKey(""); got != "" {
		t.Fatalf("expected empty key, got %q", got)
	}
	if got := ResolveAPIKey("  sk-literal  "); got != "sk-literal" {
		t.Fatalf("expected literal key, got %q", got)
	}
	if got := ResolveAPIKey("${MDMYGO_TEST_AI_KEY}"); got != "secret-from-env" {
		t.Fatalf("expected ${VAR} resolution, got %q", got)
	}
	if got := ResolveAPIKey("$MDMYGO_TEST_AI_KEY"); got != "secret-from-env" {
		t.Fatalf("expected $VAR resolution, got %q", got)
	}
}

func TestListModelsAuthAndDedup(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen2.5-7b-instruct"},{"id":"qwen2.5-7b-instruct"},{"id":"deepseek-r1-distill"},{"id":""}]}`))
	}))
	defer srv.Close()

	cli := NewClient()
	// Empty API key (LM Studio): must NOT send Authorization header
	models, err := cli.ListModels(context.Background(), EndpointConfig{BaseURL: srv.URL, APIKey: ""})
	if err != nil {
		t.Fatalf("ListModels failed: %v", err)
	}
	if seenAuth != "" {
		t.Fatalf("expected no Authorization header when key empty, got %q", seenAuth)
	}
	if len(models) != 2 || models[0].ID != "qwen2.5-7b-instruct" || models[1].ID != "deepseek-r1-distill" {
		t.Fatalf("unexpected models: %+v", models)
	}

	// With API key: sends Bearer header
	if _, err := cli.ListModels(context.Background(), EndpointConfig{BaseURL: srv.URL + "/v1", APIKey: "sk-abc"}); err != nil {
		t.Fatalf("ListModels with key failed: %v", err)
	}
	if seenAuth != "Bearer sk-abc" {
		t.Fatalf("expected Bearer sk-abc, got %q", seenAuth)
	}
}

func TestStreamChatLMStudioAutoModelThinkFilterAndReasoning(t *testing.T) {
	var reqModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"lmstudio-qwen-local"}]}`))
		case "/v1/chat/completions":
			var body struct {
				Model  string `json:"model"`
				Stream bool   `json:"stream"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			reqModel = body.Model
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			chunks := []string{
				`{"model":"lmstudio-qwen-local","choices":[{"delta":{"reasoning_content":"plan..."}}]}`,
				`{"choices":[{"delta":{"content":"<thi"}}]}`,
				`{"choices":[{"delta":{"content":"nk>hidden step</thi"}}]}`,
				`{"choices":[{"delta":{"content":"nk>Hello "}}]}`,
				`{"choices":[{"delta":{"content":"World<br>a < b"}}]}`,
			}
			for _, c := range chunks {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", c)
				if flusher != nil {
					flusher.Flush()
				}
			}
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var streamed strings.Builder
	var reasons strings.Builder
	var sawDone bool

	got, resolvedModel, err := NewClient().StreamChat(context.Background(), EndpointConfig{
		BaseURL:     srv.URL, // bare host -> /v1; empty API key & empty model -> auto-discover
		Temperature: 0.2,
		Timeout:     10 * time.Second,
	}, ChatRequest{
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(d StreamDelta) {
		streamed.WriteString(d.Content)
		reasons.WriteString(d.Reasoning)
		if d.Done {
			sawDone = true
		}
	})
	if err != nil {
		t.Fatalf("StreamChat failed: %v", err)
	}
	if reqModel != "lmstudio-qwen-local" || resolvedModel != "lmstudio-qwen-local" {
		t.Fatalf("expected auto-discovered model, req=%q resolved=%q", reqModel, resolvedModel)
	}
	if got != "Hello World<br>a < b" || streamed.String() != got {
		t.Fatalf("unexpected visible output: got=%q streamed=%q", got, streamed.String())
	}
	if !strings.Contains(reasons.String(), "plan...") || !strings.Contains(reasons.String(), "hidden step") {
		t.Fatalf("expected reasoning captured, got %q", reasons.String())
	}
	if !sawDone {
		t.Fatalf("expected Done delta")
	}
}

func TestStreamChatNonSSEJSONFallbackAndErrorsAndCancel(t *testing.T) {
	// 1. Non-SSE JSON fallback
	jsonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"m1","choices":[{"message":{"content":"<think>t</think>Plain result"}}]}`))
	}))
	defer jsonSrv.Close()

	got, model, err := NewClient().StreamChat(context.Background(), EndpointConfig{
		BaseURL: jsonSrv.URL,
		Model:   "m1",
	}, ChatRequest{Messages: []Message{{Role: "user", Content: "x"}}}, nil)
	if err != nil || got != "Plain result" || model != "m1" {
		t.Fatalf("unexpected JSON fallback result: got=%q model=%q err=%v", got, model, err)
	}

	// 2. HTTP error JSON parsing
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer errSrv.Close()

	_, _, err = NewClient().StreamChat(context.Background(), EndpointConfig{
		BaseURL: errSrv.URL,
		Model:   "m1",
		APIKey:  "bad",
	}, ChatRequest{Messages: []Message{{Role: "user", Content: "x"}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("expected parsed 401 error, got %v", err)
	}

	// 3. Context cancellation interrupts stream
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"part1\"}}]}\n\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	}))
	defer slowSrv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	_, _, err = NewClient().StreamChat(ctx, EndpointConfig{
		BaseURL: slowSrv.URL,
		Model:   "m1",
	}, ChatRequest{Messages: []Message{{Role: "user", Content: "x"}}}, func(d StreamDelta) {
		if d.Content == "part1" {
			cancel()
		}
	})
	if err == nil {
		t.Fatalf("expected error on canceled stream")
	}
}

func TestProtectRestoreMarkdownAndLanguageDetect(t *testing.T) {
	src := strings.Join([]string{
		"This sentence mentions $x_1 + y_2$, `fmt.Println()`, [[MyNote]], ![img](a.png), and costs $50.",
		"",
		"$$",
		`\frac{1}{\sqrt{d_k}}`,
		"$$",
		"",
		"```go",
		"func hi() { return }",
		"```",
	}, "\n")

	protected, tokens := ProtectMarkdown(src)
	if strings.Contains(protected, "fmt.Println") || strings.Contains(protected, `\sqrt{d_k}`) || strings.Contains(protected, "func hi()") || strings.Contains(protected, "[[MyNote]]") || strings.Contains(protected, "![img](a.png)") {
		t.Fatalf("expected sensitive Markdown constructs protected, got:\n%s", protected)
	}
	if !strings.Contains(protected, "$50") {
		t.Fatalf("expected currency amount $50 left unprotected, got:\n%s", protected)
	}
	// Simulate local model inserting spaces inside placeholder
	noisy := strings.ReplaceAll(protected, "@@MDMYGO_TOK_0@@", "@@ MDMYGO_TOK_0 @@")
	restored := RestoreMarkdown(noisy, tokens)
	if restored != src {
		t.Fatalf("expected exact restoration.\ngot:\n%s\nwant:\n%s", restored, src)
	}

	if got := DetectPrimaryLanguage("这是一段中文说明，包含 `API` 和 `JSON`。"); got != "zh" {
		t.Fatalf("expected zh, got %q", got)
	}
	if got := DetectPrimaryLanguage("This is an English paragraph with $E = mc^2$."); got != "en" {
		t.Fatalf("expected en, got %q", got)
	}
}

func TestNormalizeGFMTableAndStripFenceAndBuildMessages(t *testing.T) {
	raw := "Sure, here is the table:\n\n```markdown\nName | Score | Note\n--- | :---: | ---:\nAlice | 95\nBob | 88 | Good\n```\n\nHope that helps!"
	got := NormalizeGFMTable(raw)
	want := "| Name | Score | Note |\n| :--- | :---: | ---: |\n| Alice | 95 |  |\n| Bob | 88 | Good |"
	if got != want {
		t.Fatalf("NormalizeGFMTable mismatch.\ngot:\n%s\nwant:\n%s", got, want)
	}

	if stripped := StripOuterMarkdownFence("```markdown\nHello\n```"); stripped != "Hello" {
		t.Fatalf("expected fence stripped, got %q", stripped)
	}
	if kept := StripOuterMarkdownFence("```go\na()\n```\n\n```go\nb()\n```"); !strings.Contains(kept, "```go\na()\n```") {
		t.Fatalf("expected multi-fence output kept intact, got %q", kept)
	}

	// BuildMessages covers all TaskKinds
	msgs, toks := BuildMessages(TaskRequest{Kind: TaskTranslateAuto, Selection: "Hello `world`", DocTitle: "Paper"})
	if len(msgs) != 2 || len(toks) != 1 || !strings.Contains(msgs[0].Content, "Simplified Chinese") || !strings.Contains(msgs[0].Content, "Paper") {
		t.Fatalf("unexpected translate-auto messages: %+v tokens=%v", msgs, toks)
	}
	msgsZH, _ := BuildMessages(TaskRequest{Kind: TaskTranslateAuto, Selection: "你好世界"})
	if !strings.Contains(msgsZH[0].Content, "accurate English") {
		t.Fatalf("expected ZH->EN direction, got %+v", msgsZH)
	}
	msgsTbl, _ := BuildMessages(TaskRequest{Kind: TaskToTable, Selection: "A=1, B=2"})
	if !strings.Contains(msgsTbl[0].Content, "GFM Markdown table") {
		t.Fatalf("unexpected table prompt: %+v", msgsTbl)
	}
	msgsKey, _ := BuildMessages(TaskRequest{Kind: TaskExtractKey, Selection: "long text"})
	if !strings.Contains(msgsKey[0].Content, "core takeaway") {
		t.Fatalf("unexpected extract-key prompt: %+v", msgsKey)
	}
	msgsCustom, _ := BuildMessages(TaskRequest{Kind: TaskCustom, Selection: "raw", CustomPrompt: "Rewrite concisely", ExtraSystemPrompt: "Use formal tone"})
	if !strings.Contains(msgsCustom[1].Content, "Rewrite concisely") || !strings.Contains(msgsCustom[0].Content, "formal tone") {
		t.Fatalf("unexpected custom prompt: %+v", msgsCustom)
	}
}

func TestStreamProtocolAndThinkFilterEdgeCases(t *testing.T) {
	// 1. Stream ending before [DONE] returns error while preserving partial text.
	truncSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"model\":\"m1\",\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"))
	}))
	defer truncSrv.Close()

	got, _, err := NewClient().StreamChat(context.Background(), EndpointConfig{
		BaseURL: truncSrv.URL,
		Model:   "m1",
	}, ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if err == nil {
		t.Fatalf("expected error when SSE stream ends before [DONE]")
	}
	if got != "partial" {
		t.Fatalf("expected partial text preserved, got %q", got)
	}

	// 2. Multi-line SSE data event is joined with newlines before JSON decoding.
	multiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"model\":\"m1\",\"choices\":[\ndata: {\"delta\":{\"content\":\"Hello\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer multiSrv.Close()

	gotMulti, _, err := NewClient().StreamChat(context.Background(), EndpointConfig{
		BaseURL: multiSrv.URL,
		Model:   "m1",
	}, ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if err != nil || gotMulti != "Hello" {
		t.Fatalf("expected multi-line SSE event decoded as Hello, got=%q err=%v", gotMulti, err)
	}

	// 3. thinkFilter handles UTF-8 case expansion ('İ' U+0130) without panicking.
	tf := newThinkFilter()
	vis, rsn := tf.Push("İstanbul<THINK>secret</think>Done")
	fv, fr := tf.Flush()
	if vis+fv != "İstanbulDone" || rsn+fr != "secret" {
		t.Fatalf("unexpected thinkFilter UTF-8 result: vis=%q rsn=%q", vis+fv, rsn+fr)
	}

	// 4. Malformed SSE JSON event propagates an error while retaining preceding partial output.
	badJSONSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"model\":\"m1\",\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {malformed-json\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer badJSONSrv.Close()

	gotBad, _, err := NewClient().StreamChat(context.Background(), EndpointConfig{
		BaseURL: badJSONSrv.URL,
		Model:   "m1",
	}, ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if err == nil {
		t.Fatalf("expected error on malformed SSE JSON event")
	}
	if gotBad != "ok" {
		t.Fatalf("expected partial output before malformed event preserved, got %q", gotBad)
	}
}

func TestMarkdownProtectionAndFenceEdgeCases(t *testing.T) {
	// 1. Multi-backtick inline code span stays intact.
	multiCode := "Use ``Use `tick` here`` safely."
	prot, toks := ProtectMarkdown(multiCode)
	if strings.Contains(prot, "tick") {
		t.Fatalf("expected multi-backtick inline code fully protected, got %q", prot)
	}
	if got := RestoreMarkdown(prot, toks); got != multiCode {
		t.Fatalf("expected restored multi-backtick code %q, got %q", multiCode, got)
	}

	// 2. Four-space indented closing fence stays inside code block.
	indented := "````\n    ````\nprint(\"keep this\")\n````\nTranslate me."
	protInd, toksInd := ProtectMarkdown(indented)
	if strings.Contains(protInd, "keep this") || !strings.Contains(protInd, "Translate me.") {
		t.Fatalf("expected 4-space indented fence kept inside block, got %q", protInd)
	}
	if got := RestoreMarkdown(protInd, toksInd); got != indented {
		t.Fatalf("expected exact indented fence restore, got %q", got)
	}

	// 3. Nested placeholder (math inside image alt text) flattens cleanly on restore.
	nested := "![plot $x$](plot.png)"
	protNested, toksNested := ProtectMarkdown(nested)
	if got := RestoreMarkdown(protNested, toksNested); got != nested {
		t.Fatalf("expected nested placeholder restored to %q, got %q", nested, got)
	}

	// 4. CleanTaskOutput strips model outer fence BEFORE restoring protected source fence.
	codeOnly := "```\nfmt.Println(1)\n```"
	protCode, toksCode := ProtectMarkdown(codeOnly)
	if got := CleanTaskOutput(TaskTranslateEN, "```markdown\n"+protCode+"\n```", toksCode); got != codeOnly {
		t.Fatalf("expected protected unlabeled code block preserved verbatim, got %q", got)
	}
	if got := CleanTaskOutput(TaskTranslateEN, protCode, toksCode); got != codeOnly {
		t.Fatalf("expected protected unlabeled code block not stripped by StripOuterMarkdownFence, got %q", got)
	}

	// 5. Mismatched closing fence (``` ... ~~~) is NOT stripped.
	mismatch := "```\nhello\n~~~"
	if got := StripOuterMarkdownFence(mismatch); got != mismatch {
		t.Fatalf("expected mismatched fence left intact, got %q", got)
	}

	// 6. Inline code spans are protected before scanning for block math.
	codeDollars := "`$$` Translate this `$$`"
	protDollars, toksDollars := ProtectMarkdown(codeDollars)
	if !strings.Contains(protDollars, "Translate this") {
		t.Fatalf("expected inline `$$` spans not to swallow surrounding text as block math, got %q", protDollars)
	}
	if got := RestoreMarkdown(protDollars, toksDollars); got != codeDollars {
		t.Fatalf("expected exact restore for inline `$$` spans, got %q", got)
	}
}
