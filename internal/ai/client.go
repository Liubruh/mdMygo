// Package ai 实现纯 Go 原生、零外部依赖的 OpenAI 兼容与 LM Studio 本地模型流式客户端，
// 以及 Markdown 语法结构保护、GFM 表格规范化与内置任务 Prompt 构造。
package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/Liubruh/mdMygo/internal/i18n"
)

// EndpointConfig 描述单个 OpenAI 兼容接口或本地 LM Studio 服务的连接参数。
type EndpointConfig struct {
	Provider    string
	BaseURL     string
	APIKey      string
	Model       string
	Temperature float32
	Timeout     time.Duration
}

// Message 表示一条标准 OpenAI chat completions 消息。
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest 描述一次对话补全请求。
type ChatRequest struct {
	Messages    []Message
	Model       string
	Temperature *float32
	Stream      bool
}

// StreamDelta 表示 SSE 流式响应中的单次增量。
type StreamDelta struct {
	Content   string
	Reasoning string
	Done      bool
}

// ModelInfo 描述从 /models 接口拉取到的模型元数据。
type ModelInfo struct {
	ID      string `json:"id"`
	OwnedBy string `json:"owned_by,omitempty"`
}

// Client 封装纯 Go HTTP/SSE 客户端（不设全局 Client.Timeout，按单次调用 context 控制超时）。
type Client struct {
	HTTPClient *http.Client
}

var defaultHTTPClient = newDefaultHTTPClient()

func newDefaultHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   15 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       90 * time.Second,
		},
	}
}

// NewClient 创建一个复用共享连接池且适用于长 SSE 流式响应的客户端。
func NewClient() *Client {
	return &Client{HTTPClient: defaultHTTPClient}
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return defaultHTTPClient
}

// ResolveAPIKey 解析 API Key；支持 ${ENV_VAR} 与 $ENV_VAR 形式从环境变量读取，留空保持为空（兼容 LM Studio）。
func ResolveAPIKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "${") && strings.HasSuffix(s, "}") {
		name := strings.TrimSpace(s[2 : len(s)-1])
		if isEnvIdent(name) {
			return strings.TrimSpace(os.Getenv(name))
		}
		return s
	}
	if strings.HasPrefix(s, "$") && len(s) > 1 {
		name := s[1:]
		if isEnvIdent(name) {
			return strings.TrimSpace(os.Getenv(name))
		}
	}
	return s
}

func isEnvIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

// NormalizeBaseURL 校验并规范化 OpenAI 兼容接口地址：
//   - 允许直接粘贴完整的 /chat/completions 或 /models 地址，自动剥离尾部路径；
//   - 若路径为空（如 http://127.0.0.1:1234），自动补全 /v1；
//   - 保留自定义非空路径（如 https://openrouter.ai/api/v1 或 https://proxy.example.com/openai）。
func NormalizeBaseURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New(i18n.T("API 接口地址不能为空", "API base URL cannot be empty"))
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf(i18n.T("API 接口地址格式无效：%v", "Invalid API base URL: %v"), err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New(i18n.T("API 接口地址仅支持 http:// 或 https://", "API base URL must start with http:// or https://"))
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", errors.New(i18n.T("API 接口地址缺少主机名", "API base URL is missing host"))
	}
	u.RawQuery = ""
	u.Fragment = ""

	p := strings.TrimRight(u.Path, "/")
	low := strings.ToLower(p)
	for _, suffix := range []string{"/chat/completions", "/models"} {
		if strings.HasSuffix(low, suffix) {
			p = strings.TrimRight(p[:len(p)-len(suffix)], "/")
			low = strings.ToLower(p)
		}
	}
	if p == "" {
		p = "/v1"
	}
	u.Path = p
	return strings.TrimRight(u.String(), "/"), nil
}

// IsLocalEndpoint 判断接口地址是否指向本机服务（如 LM Studio / Ollama / vLLM 本地实例）。
func IsLocalEndpoint(baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "0.0.0.0"
}

// ListModels 调用 GET {base}/models 获取可用模型列表并去重保序。
func (c *Client) ListModels(ctx context.Context, cfg EndpointConfig) ([]ModelInfo, error) {
	base, err := NormalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if key := ResolveAPIKey(cfg.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, wrapTransportError(base, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return nil, parseHTTPError(resp.StatusCode, resp.Body)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Data []ModelInfo `json:"data"`
	}
	var items []ModelInfo
	if err := json.Unmarshal(raw, &envelope); err == nil && envelope.Data != nil {
		items = envelope.Data
	} else if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf(i18n.T("解析模型列表失败：%v", "Failed to parse model list: %v"), err)
	}

	seen := make(map[string]bool, len(items))
	out := make([]ModelInfo, 0, len(items))
	for _, it := range items {
		id := strings.TrimSpace(it.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		it.ID = id
		out = append(out, it)
	}
	return out, nil
}

// StreamChat 发起 OpenAI 兼容的 SSE 流式补全请求，返回最终可见文本、实际使用的模型名与错误。
// 若连接本地端点（如 LM Studio）且未填写 Model，则自动通过 /models 发现并选用首个已加载模型；
// 若上游返回 application/json 而非 SSE 流，则自动降级解析非流式响应。
func (c *Client) StreamChat(ctx context.Context, cfg EndpointConfig, req ChatRequest, onDelta func(StreamDelta)) (string, string, error) {
	base, err := NormalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return "", "", err
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(cfg.Model)
	}
	if model == "" {
		if IsLocalEndpoint(base) {
			discoverCtx, discoverCancel := context.WithTimeout(ctx, 5*time.Second)
			models, listErr := c.ListModels(discoverCtx, EndpointConfig{
				Provider: cfg.Provider,
				BaseURL:  base,
				APIKey:   cfg.APIKey,
				Timeout:  5 * time.Second,
			})
			discoverCancel()
			if listErr != nil {
				return "", "", listErr
			}
			if len(models) == 0 {
				return "", "", errors.New(i18n.T(
					"本地服务未返回已加载模型，请先在 LM Studio 中加载一个模型后再试",
					"No loaded model found on local server. Load a model in LM Studio and try again",
				))
			}
			model = models[0].ID
		} else {
			return "", "", errors.New(i18n.T(
				"请先在 AI 设置中填写模型名称（或点击「测试连接并拉取模型」）",
				"Please configure a model name in AI settings (or click Test & Fetch Models)",
			))
		}
	}

	temp := cfg.Temperature
	if req.Temperature != nil {
		temp = *req.Temperature
	}
	if temp < 0 {
		temp = 0.3
	} else if temp > 1.5 {
		temp = 1.5
	}

	payload := struct {
		Model       string    `json:"model"`
		Messages    []Message `json:"messages"`
		Temperature float32   `json:"temperature"`
		Stream      bool      `json:"stream"`
	}{
		Model:       model,
		Messages:    req.Messages,
		Temperature: temp,
		Stream:      true,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", model, err
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, base+"/chat/completions", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", model, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream, application/json")
	if key := ResolveAPIKey(cfg.APIKey); key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", model, context.Canceled
		}
		return "", model, wrapTransportError(base, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return "", model, parseHTTPError(resp.StatusCode, resp.Body)
	}

	var visible strings.Builder
	tf := newThinkFilter()
	emit := func(vis, reason string) {
		if vis != "" {
			visible.WriteString(vis)
		}
		if onDelta != nil && (vis != "" || reason != "") {
			onDelta(StreamDelta{Content: vis, Reasoning: reason})
		}
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") && !strings.Contains(ct, "text/event-stream") {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return "", model, err
		}
		var nonStream struct {
			Model   string `json:"model"`
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(raw, &nonStream); err != nil {
			return "", model, fmt.Errorf(i18n.T("解析响应 JSON 失败：%v", "Failed to parse JSON response: %v"), err)
		}
		if strings.TrimSpace(nonStream.Model) != "" {
			model = strings.TrimSpace(nonStream.Model)
		}
		if len(nonStream.Choices) > 0 {
			msg := nonStream.Choices[0].Message
			reason := msg.ReasoningContent
			if reason == "" {
				reason = msg.Reasoning
			}
			if reason != "" {
				emit("", reason)
			}
			vis, tr := tf.Push(msg.Content)
			emit(vis, tr)
			fv, fr := tf.Flush()
			emit(fv, fr)
		}
		if onDelta != nil {
			onDelta(StreamDelta{Done: true})
		}
		return visible.String(), model, nil
	}

	reader := bufio.NewReaderSize(io.LimitReader(resp.Body, 32<<20), 32*1024)
	var eventData []string
	streamDone := false

	processEvent := func() (stop bool, err error) {
		if len(eventData) == 0 {
			return false, nil
		}
		data := strings.TrimSpace(strings.Join(eventData, "\n"))
		eventData = eventData[:0]
		if data == "" {
			return false, nil
		}
		if data == "[DONE]" {
			streamDone = true
			return true, nil
		}
		var chunk struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"delta"`
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return true, fmt.Errorf(i18n.T("解析流式响应事件失败：%v", "Failed to decode SSE chunk JSON: %v"), err)
		}
		if chunk.Error != nil && strings.TrimSpace(chunk.Error.Message) != "" {
			return true, errors.New(strings.TrimSpace(chunk.Error.Message))
		}
		if strings.TrimSpace(chunk.Model) != "" {
			model = strings.TrimSpace(chunk.Model)
		}
		if len(chunk.Choices) > 0 {
			ch := chunk.Choices[0]
			reason := ch.Delta.ReasoningContent
			if reason == "" {
				reason = ch.Delta.Reasoning
			}
			if reason != "" {
				emit("", reason)
			}
			piece := ch.Delta.Content
			if piece == "" && ch.Message.Content != "" {
				piece = ch.Message.Content
			}
			if piece != "" {
				vis, tr := tf.Push(piece)
				emit(vis, tr)
			}
		}
		return false, nil
	}

	for {
		if err := reqCtx.Err(); err != nil {
			return visible.String(), model, err
		}
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			trimmedLine := strings.TrimRight(line, "\r\n")
			if trimmedLine == "" {
				stop, evErr := processEvent()
				if evErr != nil {
					return visible.String(), model, evErr
				}
				if stop {
					break
				}
			} else if strings.HasPrefix(strings.TrimLeft(trimmedLine, " \t"), "data:") {
				rest := strings.TrimPrefix(strings.TrimLeft(trimmedLine, " \t"), "data:")
				rest = strings.TrimPrefix(rest, " ")
				eventData = append(eventData, rest)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				if _, evErr := processEvent(); evErr != nil {
					return visible.String(), model, evErr
				}
				break
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				return visible.String(), model, context.Canceled
			}
			return visible.String(), model, readErr
		}
	}

	fv, fr := tf.Flush()
	emit(fv, fr)
	if !streamDone {
		return visible.String(), model, errors.New(i18n.T(
			"流式响应在完成标记 [DONE] 到达前意外中断，请重试",
			"Stream ended before receiving completion marker [DONE]; please retry",
		))
	}
	if onDelta != nil {
		onDelta(StreamDelta{Done: true})
	}
	return visible.String(), model, nil
}

func wrapTransportError(base string, err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New(i18n.T("请求超时，请检查模型服务响应速度或适当增大超时时间", "Request timed out; check server responsiveness or increase timeout"))
	}
	if IsLocalEndpoint(base) {
		return fmt.Errorf(i18n.T(
			"无法连接本地模型服务（%s）：请确认 LM Studio 已启动 Local Server（默认端口 1234）并加载了模型。详情：%v",
			"Cannot reach local model server (%s): ensure LM Studio Local Server is running (default port 1234) with a loaded model. Details: %v",
		), base, err)
	}
	return fmt.Errorf(i18n.T("网络请求失败：%v", "Network request failed: %v"), err)
}

func parseHTTPError(status int, body io.Reader) error {
	raw, _ := io.ReadAll(io.LimitReader(body, 4096))
	msg := strings.TrimSpace(string(raw))
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &parsed) == nil {
		if m := strings.TrimSpace(parsed.Error.Message); m != "" {
			msg = m
		} else if m := strings.TrimSpace(parsed.Message); m != "" {
			msg = m
		}
	}
	if len(msg) > 280 {
		msg = msg[:280] + "…"
	}
	if msg == "" {
		return fmt.Errorf("HTTP %d %s", status, http.StatusText(status))
	}
	return fmt.Errorf("HTTP %d: %s", status, msg)
}

// thinkFilter 在任意 SSE 分片边界安全剥离 <think>...</think> 推理标签，
// 将推理内容单独输出，同时保证 EOF 时不丢失未匹配的 "<" 普通文本（如 "<br>" 或 "a < b"）。
type thinkFilter struct {
	inThink bool
	pending string
}

const (
	thinkOpenTag  = "<think>"
	thinkCloseTag = "</think>"
)

func newThinkFilter() *thinkFilter {
	return &thinkFilter{}
}

func (f *thinkFilter) Push(chunk string) (visible, reasoning string) {
	if chunk == "" {
		return "", ""
	}
	buf := f.pending + chunk
	f.pending = ""

	var vis, rsn strings.Builder
	for len(buf) > 0 {
		if f.inThink {
			if idx := indexFoldASCII(buf, thinkCloseTag); idx >= 0 {
				rsn.WriteString(buf[:idx])
				buf = buf[idx+len(thinkCloseTag):]
				f.inThink = false
				continue
			}
			keep := partialTagSuffixLenFoldASCII(buf, thinkCloseTag)
			if keep > 0 {
				rsn.WriteString(buf[:len(buf)-keep])
				f.pending = buf[len(buf)-keep:]
			} else {
				rsn.WriteString(buf)
			}
			break
		}
		if idx := indexFoldASCII(buf, thinkOpenTag); idx >= 0 {
			vis.WriteString(buf[:idx])
			buf = buf[idx+len(thinkOpenTag):]
			f.inThink = true
			continue
		}
		keep := partialTagSuffixLenFoldASCII(buf, thinkOpenTag)
		if keep > 0 {
			vis.WriteString(buf[:len(buf)-keep])
			f.pending = buf[len(buf)-keep:]
		} else {
			vis.WriteString(buf)
		}
		break
	}
	return vis.String(), rsn.String()
}

func (f *thinkFilter) Flush() (visible, reasoning string) {
	if f.pending == "" {
		return "", ""
	}
	rem := f.pending
	f.pending = ""
	if f.inThink {
		return "", rem
	}
	return rem, ""
}

func lowerASCIIByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func matchFoldASCIIAt(s string, pos int, prefix string) bool {
	if pos < 0 || pos+len(prefix) > len(s) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if lowerASCIIByte(s[pos+i]) != lowerASCIIByte(prefix[i]) {
			return false
		}
	}
	return true
}

func indexFoldASCII(s, tag string) int {
	if len(tag) == 0 || len(tag) > len(s) {
		return -1
	}
	limit := len(s) - len(tag)
	for i := 0; i <= limit; i++ {
		if matchFoldASCIIAt(s, i, tag) {
			return i
		}
	}
	return -1
}

func partialTagSuffixLenFoldASCII(s, tag string) int {
	maxLen := len(tag) - 1
	if len(s) < maxLen {
		maxLen = len(s)
	}
	for n := maxLen; n >= 1; n-- {
		if matchFoldASCIIAt(s, len(s)-n, tag[:n]) {
			return n
		}
	}
	return 0
}
