// Package plugins 实现 mdMygo 的跨语言社区插件引擎：
//   - 开发者只需在插件目录放置 plugin.json 清单与任意脚本/可执行文件（Python / Node.js / Go / PowerShell / Shell 等），无需重新编译主程序；
//   - 宿主与插件通过标准 JSON-over-stdio 协议通信，支持读取当前文档/选区/光标/工作区及用户配置，返回插入、替换选区、全文替换、追加或提示动作；
//   - 插件在后台 goroutine + 超时边界中异步执行，绝不卡顿或拖垮 GPU 主界面；
//   - 内置一键安装两款实用开源示例插件：Zotero 文献引用 (zotero-cite) 与英文 Markdown 翻译为中文 (md-translate)。
package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProtocolVersion 是当前插件 JSON-over-stdio 通信协议版本。
const ProtocolVersion = 1

// Manifest 描述单个插件的 plugin.json 元数据与暴露命令。
type Manifest struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Version         string          `json:"version"`
	Author          string          `json:"author"`
	Description     string          `json:"description"`
	Entry           string          `json:"entry"`               // 可执行命令名或相对路径（如 "python", "node", "./plugin.exe"）
	Args            []string        `json:"args,omitempty"`      // 传递给 Entry 的固定参数（如 ["main.py"]）
	TimeoutMs       int             `json:"timeoutMs,omitempty"` // 默认 30000 ms
	Commands        []Command       `json:"commands"`
	Settings        []SettingSpec   `json:"settings,omitempty"`
	UIContributions UIContributions `json:"uiContributions,omitempty"`
}

// UIContributions declares optional native UI extension slots provided by a plugin.
type UIContributions struct {
	ColorPickers []ColorPickerContribution `json:"colorPickers,omitempty"`
}

// ColorPickerContribution describes a declarative color picker style contributed by a plugin.
type ColorPickerContribution struct {
	ID          string   `json:"id"`
	Style       string   `json:"style"`
	GlowRing    bool     `json:"glowRing,omitempty"`
	Diameter    float32  `json:"diameter,omitempty"`
	OuterRing   []string `json:"outerRing,omitempty"`
	InnerRing   []string `json:"innerRing,omitempty"`
	CenterColor string   `json:"centerColor,omitempty"`
}

// Command 描述插件向 Quick Pick (Ctrl+Shift+P) 与设置面板注册的一条命令。
type Command struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Shortcut    string `json:"shortcut,omitempty"`
}

// SettingSpec 描述插件暴露给用户在设置界面中填写的配置项（如 API Key、Zotero 端口、.bib 路径等）。
type SettingSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Default     string `json:"default,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
}

// Plugin 是已发现并加载的插件实例。
type Plugin struct {
	Manifest Manifest
	Dir      string
	Enabled  bool
	LoadErr  string
}

// Request 是 mdMygo 通过 stdin 发送给插件的 JSON 请求体。
type Request struct {
	ProtocolVersion int               `json:"protocolVersion"`
	Command         string            `json:"command"`
	Document        DocumentContext   `json:"document"`
	Workspace       string            `json:"workspace"`
	Config          map[string]string `json:"config"`
}

// DocumentContext 提供当前活动文档与选区的只读快照。
type DocumentContext struct {
	Path           string `json:"path"`
	Name           string `json:"name"`
	Content        string `json:"content"`
	Selection      string `json:"selection"`
	SelectionStart int    `json:"selectionStart"`
	SelectionEnd   int    `json:"selectionEnd"`
	CursorLine     int    `json:"cursorLine"`
	CursorCol      int    `json:"cursorCol"`
}

// ActionType 表示插件执行完毕后要求编辑器执行的动作类型。
type ActionType string

const (
	ActionInsertAtCursor     ActionType = "insert_at_cursor"
	ActionReplaceSelection   ActionType = "replace_selection"
	ActionReplaceDocument    ActionType = "replace_document"
	ActionAppendDocument     ActionType = "append_document"
	ActionNotify             ActionType = "notify"
	ActionOpenFile           ActionType = "open_file"
	ActionSetTextColor       ActionType = "set_text_color"
	ActionSetAnnotationColor ActionType = "set_annotation_color"
)

// Response 是插件通过 stdout 返回的 JSON 结果。
type Response struct {
	OK         bool       `json:"ok"`
	Action     ActionType `json:"action,omitempty"`
	Text       string     `json:"text,omitempty"`
	Color      string     `json:"color,omitempty"`
	FilePath   string     `json:"filePath,omitempty"`
	Notice     string     `json:"notice,omitempty"`
	NoticeType string     `json:"noticeType,omitempty"` // "success" | "info" | "warning" | "error"
	Error      string     `json:"error,omitempty"`
}

// Manager 负责扫描、管理与隔离执行用户插件目录中的所有插件。
type Manager struct {
	mu       sync.RWMutex
	dirs     []string
	plugins  []Plugin
	disabled map[string]bool
	loaded   bool
}

// DefaultPluginsDir 返回用户配置目录下的标准插件目录（~/.config/mdmygo/plugins 或 %AppData%/mdmygo/plugins）。
func DefaultPluginsDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "plugins"
	}
	return filepath.Join(dir, "mdmygo", "plugins")
}

// DefaultPluginDirs returns the primary user plugin directory followed by any
// existing local plugins/ folders next to the executable or working directory.
func DefaultPluginDirs() []string {
	dirs := []string{DefaultPluginsDir()}
	seen := map[string]bool{strings.ToLower(filepath.Clean(dirs[0])): true}
	addIfDir := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if seen[key] {
			return
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			dirs = append(dirs, clean)
			seen[key] = true
		}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		addIfDir(filepath.Join(filepath.Dir(exe), "plugins"))
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		addIfDir(filepath.Join(cwd, "plugins"))
	}
	return dirs
}

// NewManager 创建一个插件管理器；dirs 为空时自动使用 DefaultPluginDirs()。
func NewManager(dirs ...string) *Manager {
	cleaned := make([]string, 0, len(dirs)+1)
	for _, d := range dirs {
		if strings.TrimSpace(d) != "" {
			cleaned = append(cleaned, filepath.Clean(d))
		}
	}
	if len(cleaned) == 0 {
		cleaned = append(cleaned, DefaultPluginDirs()...)
	}
	return &Manager{
		dirs:     cleaned,
		disabled: make(map[string]bool),
	}
}

// PrimaryDir 返回主用户插件目录（安装与打开目录均指向此处）。
func (m *Manager) PrimaryDir() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.dirs) == 0 {
		return DefaultPluginsDir()
	}
	return m.dirs[0]
}

// SetDisabledList 根据持久化配置同步已禁用的插件 ID 列表。
func (m *Manager) SetDisabledList(ids []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.disabled = make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			m.disabled[id] = true
		}
	}
	for i := range m.plugins {
		m.plugins[i].Enabled = !m.disabled[m.plugins[i].Manifest.ID]
	}
}

// Reload 扫描全部插件目录并加载所有合法的 plugin.json 清单。
func (m *Manager) Reload() ([]Plugin, error) {
	m.mu.RLock()
	dirs := append([]string(nil), m.dirs...)
	disabled := make(map[string]bool, len(m.disabled))
	for k, v := range m.disabled {
		disabled[k] = v
	}
	m.mu.RUnlock()

	seen := map[string]bool{}
	var loaded []Plugin

	for _, root := range dirs {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			plugDir := filepath.Join(root, e.Name())
			manifestPath := filepath.Join(plugDir, "plugin.json")
			raw, err := os.ReadFile(manifestPath)
			if err != nil {
				continue
			}
			var mf Manifest
			if err := json.Unmarshal(raw, &mf); err != nil {
				loaded = append(loaded, Plugin{
					Manifest: Manifest{ID: e.Name(), Name: e.Name()},
					Dir:      plugDir,
					Enabled:  false,
					LoadErr:  "plugin.json 解析失败: " + err.Error(),
				})
				continue
			}
			if strings.TrimSpace(mf.ID) == "" {
				mf.ID = e.Name()
			}
			if strings.TrimSpace(mf.Name) == "" {
				mf.Name = mf.ID
			}
			if seen[mf.ID] {
				continue
			}
			seen[mf.ID] = true
			loaded = append(loaded, Plugin{
				Manifest: mf,
				Dir:      plugDir,
				Enabled:  !disabled[mf.ID],
			})
		}
	}

	sort.Slice(loaded, func(i, j int) bool {
		return strings.ToLower(loaded[i].Manifest.Name) < strings.ToLower(loaded[j].Manifest.Name)
	})

	m.mu.Lock()
	m.plugins = loaded
	m.loaded = true
	m.mu.Unlock()
	return loaded, nil
}

// IsLoaded 返回插件目录是否已完成至少一次扫描加载。
func (m *Manager) IsLoaded() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.loaded
}

// List 返回当前已加载插件的只读副本。
func (m *Manager) List() []Plugin {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Plugin, len(m.plugins))
	copy(out, m.plugins)
	return out
}

// Find 查找指定 ID 的插件。
func (m *Manager) Find(id string) (Plugin, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.plugins {
		if p.Manifest.ID == id {
			return p, true
		}
	}
	return Plugin{}, false
}

// ActiveColorPicker returns the first enabled plugin color picker contribution,
// applying optional user setting overrides for glowRing and diameter.
func (m *Manager) ActiveColorPicker(pluginSettings map[string]map[string]string) (Plugin, ColorPickerContribution, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.plugins {
		if !p.Enabled || len(p.Manifest.UIContributions.ColorPickers) == 0 {
			continue
		}
		for _, cp := range p.Manifest.UIContributions.ColorPickers {
			if strings.TrimSpace(cp.Style) == "" {
				continue
			}
			out := cp
			out.OuterRing = append([]string(nil), cp.OuterRing...)
			out.InnerRing = append([]string(nil), cp.InnerRing...)
			effective := make(map[string]string, len(p.Manifest.Settings))
			for _, spec := range p.Manifest.Settings {
				if spec.Default != "" {
					effective[spec.Key] = spec.Default
				}
			}
			for k, v := range pluginSettings[p.Manifest.ID] {
				effective[k] = v
			}
			if raw, ok := effective["glowRing"]; ok {
				switch strings.ToLower(strings.TrimSpace(raw)) {
				case "true", "1", "yes", "on":
					out.GlowRing = true
				case "false", "0", "no", "off":
					out.GlowRing = false
				}
			}
			if raw, ok := effective["diameter"]; ok {
				if v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
					out.Diameter = float32(v)
				}
			}
			if math.IsNaN(float64(out.Diameter)) || math.IsInf(float64(out.Diameter), 0) {
				out.Diameter = 0
			}
			if out.Diameter > 0 {
				if out.Diameter < 160 {
					out.Diameter = 160
				} else if out.Diameter > 280 {
					out.Diameter = 280
				}
			}
			return p, out, true
		}
	}
	return Plugin{}, ColorPickerContribution{}, false
}

// Execute 启动指定插件进程，通过 stdin 传入 Request JSON，并从 stdout 解析 Response JSON。
func (m *Manager) Execute(ctx context.Context, pluginID, cmdID string, req Request, userSettings map[string]string) (Response, error) {
	plug, ok := m.Find(pluginID)
	if !ok {
		return Response{}, fmt.Errorf("未找到插件 %q", pluginID)
	}
	if !plug.Enabled {
		return Response{}, fmt.Errorf("插件 %q 已被禁用", plug.Manifest.Name)
	}
	if strings.TrimSpace(plug.Manifest.Entry) == "" {
		return Response{}, fmt.Errorf("插件 %q 缺少 entry 启动命令", plug.Manifest.Name)
	}

	// 合并插件默认设置与用户自定义配置
	mergedCfg := make(map[string]string, len(plug.Manifest.Settings)+len(userSettings))
	for _, spec := range plug.Manifest.Settings {
		mergedCfg[spec.Key] = spec.Default
	}
	for k, v := range userSettings {
		mergedCfg[k] = v
	}

	req.ProtocolVersion = ProtocolVersion
	req.Command = cmdID
	req.Config = mergedCfg

	payload, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}

	timeout := 30 * time.Second
	if plug.Manifest.TimeoutMs > 0 {
		timeout = time.Duration(plug.Manifest.TimeoutMs) * time.Millisecond
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	entry := resolveEntry(plug.Manifest.Entry, plug.Dir)
	cmd := exec.CommandContext(runCtx, entry, plug.Manifest.Args...)
	cmd.Dir = plug.Dir
	hideConsoleWindow(cmd) // Windows GUI 版本下避免每次运行脚本插件闪出黑色控制台窗口
	cmd.Stdin = bytes.NewReader(payload)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return Response{}, fmt.Errorf("插件 %s 执行超时（%v）", plug.Manifest.Name, timeout)
	}

	outStr := strings.TrimSpace(stdout.String())
	if outStr != "" {
		// 兼容插件先打印调试日志再输出最后一行 JSON 的情况
		jsonPayload := extractJSONPayload(outStr)
		var resp Response
		if err := json.Unmarshal([]byte(jsonPayload), &resp); err == nil {
			if !resp.OK && resp.Error != "" {
				return resp, errors.New(resp.Error)
			}
			if runErr != nil && !resp.OK {
				return resp, fmt.Errorf("插件运行失败: %v", runErr)
			}
			return resp, nil
		}
	}

	if runErr != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = runErr.Error()
		}
		return Response{}, fmt.Errorf("插件 %s 执行失败: %s", plug.Manifest.Name, errMsg)
	}
	return Response{}, fmt.Errorf("插件 %s 未返回有效的 JSON 响应", plug.Manifest.Name)
}

func resolveEntry(entry, plugDir string) string {
	// 相对路径（./xxx 或含分隔符）解析到插件目录
	if strings.HasPrefix(entry, "./") || strings.HasPrefix(entry, ".\\") || strings.ContainsAny(entry, `/\`) {
		if !filepath.IsAbs(entry) {
			return filepath.Join(plugDir, filepath.FromSlash(entry))
		}
		return entry
	}
	// 智能兼容 Windows 上常见的 python / python3 / py 命令
	if strings.EqualFold(entry, "python") || strings.EqualFold(entry, "python3") {
		for _, cand := range []string{entry, "python", "python3", "py"} {
			if p, err := exec.LookPath(cand); err == nil {
				return p
			}
		}
	}
	return entry
}

func extractJSONPayload(out string) string {
	if strings.HasPrefix(out, "{") {
		return out
	}
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}") {
			return line
		}
	}
	return out
}
