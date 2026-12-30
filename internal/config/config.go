// Package config 管理编辑器的全部用户配置项、边界校验、原子持久化与热重载监听。
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// LanguageMode 表示界面显示语言。
type LanguageMode string

const (
	LangZH LanguageMode = "zh" // 简体中文
	LangEN LanguageMode = "en" // English
)

// ThemeMode 表示界面主题模式。
type ThemeMode string

const (
	ThemeLight  ThemeMode = "light"  // Typora 经典纸感浅色
	ThemeDark   ThemeMode = "dark"   // Night 护眼深色
	ThemeSystem ThemeMode = "system" // 跟随操作系统外观
)

// SidebarTab 表示左侧边栏激活的页签。
type SidebarTab string

const (
	SidebarOutline SidebarTab = "outline" // 文档大纲
	SidebarFiles   SidebarTab = "files"   // 工作区文件树
	SidebarSearch  SidebarTab = "search"  // 侧边栏内嵌全局全文搜索
)

// FileViewMode 表示文件区的三档过滤视图模式。
type FileViewMode string

const (
	FileViewAll    FileViewMode = "all"    // 全部文件（代码与文档一并展示，非文档置灰）
	FileViewDocs   FileViewMode = "docs"   // 仅文档（仅展示支持的 Markdown/文本文件）
	FileViewReadme FileViewMode = "readme" // README 视图（各项目 README 平铺一层，附目录与 H1 标题）
)

// ShelfGroup 表示阅读架中的长期阅读分组。
type ShelfGroup string

const (
	ShelfGroupReading ShelfGroup = "reading" // 在读
	ShelfGroupRef     ShelfGroup = "ref"     // 参考
)

// WorkspaceProfile 描述一个可保存的多项目工作区组合（Multi-Root Workspace）。
type WorkspaceProfile struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Roots []string `json:"roots"`
}

// ReadingShelfItem 描述阅读架中一条跨工作区共享的长期阅读条目（按绝对路径持久化）。
type ReadingShelfItem struct {
	Path         string     `json:"path"`
	Group        ShelfGroup `json:"group"`
	Title        string     `json:"title,omitempty"`
	ScrollY      float64    `json:"scrollY,omitempty"`
	Progress     int        `json:"progress,omitempty"`
	LastReadUnix int64      `json:"lastReadUnix,omitempty"`
	Page         int        `json:"page,omitempty"`
	PageOffset   float64    `json:"pageOffset,omitempty"`
}

// SameFolderOpenMode 控制在同一个文件夹下打开其他文件时的行为。
type SameFolderOpenMode string

const (
	OpenModeTab     SameFolderOpenMode = "tab"     // 在新标签页中打开（超过 1 个标签页时显示标签栏）
	OpenModeReplace SameFolderOpenMode = "replace" // 在当前页原地替换（单页极简模式）
)

// Config 包含编辑器全部持久化配置项（支持修改 settings.json 后自动热加载）。
type Config struct {
	// 外观、主题与液态玻璃效果
	Language        LanguageMode `json:"language"`                // 界面语言（zh=简体中文 / en=English）
	Theme           ThemeMode    `json:"theme"`                   // 主题 ID（light / warm / dark / nord / catppuccin / tokyo / dracula / system / vscode:xxx）
	PaperTone       string       `json:"paperTone,omitempty"`     // 纸张与文字明暗模式（auto / light / sepia / dark）
	IconTone        string       `json:"iconTone,omitempty"`      // 文件图标明暗模式（auto / light / dark）
	IconTheme       string       `json:"iconTheme"`               // 图标主题（"builtin" 或导入的 VS Code icon-theme.json 路径）
	GlassEffect     bool         `json:"glassEffect"`             // 顶部滚动高斯模糊与液态玻璃效果
	UIAnimations    bool         `json:"uiAnimations"`            // 启用界面过渡与交互动效（侧边栏切换、弹窗与抽屉滑入滑出等）
	FontFamily      string       `json:"fontFamily"`              // 正文排版字体族（留空使用默认无衬线栈）
	FontFallbacks   []string     `json:"fontFallbacks,omitempty"` // 正文排版字体回退链（首字体未命中或缺字时按顺序顺延）
	FontSize        int          `json:"fontSize"`                // 正文字号（12 ~ 24）
	LineHeight      float32      `json:"lineHeight"`              // 正文行高倍率（1.3 ~ 2.2）
	ContentMaxWidth int          `json:"contentMaxWidth"`         // 居中纸张最大宽度（480 ~ 1600，0 为全宽）

	// UI 界面字体（侧边栏 / 底栏 / Quick Pick 面板）
	UIFontFamily    string   `json:"uiFontFamily"`              // UI 界面字体族（留空使用默认）
	UIFontFallbacks []string `json:"uiFontFallbacks,omitempty"` // UI 界面字体回退链
	UIFontSize      int      `json:"uiFontSize"`                // UI 界面字号（11 ~ 18）
	CustomFontPath  string   `json:"customFontPath"`            // 本地导入的自定义 .ttf/.otf/.ttc 字体文件路径
	CustomFontPaths []string `json:"customFontPaths,omitempty"` // 已导入的全部本地字体文件路径列表（重启自动恢复注册）

	// 编辑器与布局
	SoftWrap             bool               `json:"softWrap"`                    // 自动换行
	ShowLineNumbers      bool               `json:"showLineNumbers"`             // 显示行号（Typora 默认隐藏）
	CompactBlankLines    bool               `json:"compactBlankLines"`           // 即时预览中缩小段落间的空行，开启行号时保留标准行高
	ZenMode              bool               `json:"zenMode"`                     // 禅模式 / 专注无界纸面（F11 / Ctrl+Shift+Z）
	TypewriterMode       bool               `json:"typewriterMode"`              // 打字机居中滚动模式（光标始终保持在视口中段）
	FocusMode            bool               `json:"focusMode"`                   // 当前段落聚焦模式（淡化非当前编辑段落）
	SameFolderOpenMode   SameFolderOpenMode `json:"sameFolderOpenMode"`          // 同文件夹下打开其他文件的方式（tab=多标签页 / replace=原地替换）
	TabWidth             int                `json:"tabWidth"`                    // Tab 缩进宽度（2 / 4 / 8）
	DecimalListNumbers   bool               `json:"decimalListNumbers"`          // 有序子列表显示完整编号路径
	ShowSidebar          bool               `json:"showSidebar"`                 // 是否显示左侧边栏
	SidebarWidth         float32            `json:"sidebarWidth"`                // 左侧边栏宽度（DIP）
	SidebarTab           SidebarTab         `json:"sidebarTab"`                  // 侧边栏默认页签（outline / files / search）
	FileViewMode         FileViewMode       `json:"fileViewMode,omitempty"`      // 文件区视图模式（all / docs / readme）
	CollapsedProjects    []string           `json:"collapsedProjects,omitempty"` // 左侧栏已折叠的项目路径列表
	ShelfCollapsed       bool               `json:"shelfCollapsed,omitempty"`    // 左侧栏阅读架是否折叠
	AnnotationPanelWidth float32            `json:"annotationPanelWidth"`        // 右侧批注/反链抽屉宽度（DIP，支持拖拽调节）
	ShowStatusBar        bool               `json:"showStatusBar"`               // 是否显示底部状态栏
	LastWorkspace        string             `json:"lastWorkspace"`               // 上次打开的文件夹路径
	LibraryPath          string             `json:"libraryPath,omitempty"`       // 当前激活的统一文档库根目录（Quiet 风格单库）
	Libraries            []string           `json:"libraries,omitempty"`         // 已保存的文档库路径列表
	Workspaces           []WorkspaceProfile `json:"workspaces,omitempty"`        // 已保存的多项目工作区列表
	ActiveWorkspaceID    string             `json:"activeWorkspaceId,omitempty"` // 当前激活的工作区 ID
	ReadingShelf         []ReadingShelfItem `json:"readingShelf,omitempty"`      // 跨工作区共享的 README/文档阅读架
	RecentFiles          []string           `json:"recentFiles"`                 // 最近打开的文件列表（最多 12 条）
	RecentFolders        []string           `json:"recentFolders"`               // 最近打开的文件夹列表（最多 12 条）

	// 插件扩展配置（含内置 Zed 风格光标动效插件）
	CursorAnimEnabled  bool                         `json:"cursorAnimEnabled"`           // 启用 Zed 风格平滑光标动效与拖尾插件
	CursorAnimStyle    string                       `json:"cursorAnimStyle"`             // 光标动效风格（zed / comet / spark / cat）
	CursorAnimStrength float32                      `json:"cursorAnimStrength"`          // 光标动效拖尾强度（0.4 ~ 1.8）
	SlashCommandOrder  []string                     `json:"slashCommandOrder,omitempty"` // 用户拖拽自定义的 "/" 与 "\" 组件菜单排序
	DisabledPlugins    []string                     `json:"disabledPlugins,omitempty"`   // 被用户禁用的插件 ID 列表
	PluginSettings     map[string]map[string]string `json:"pluginSettings,omitempty"`    // 各插件的自定义配置键值

	// 导出与知识库体验配置
	ExportEmbedImages bool   `json:"exportEmbedImages"`         // 导出单文件 HTML 时将本地图片编码为 Base64 内嵌
	ExportIncludeTOC  bool   `json:"exportIncludeTOC"`          // 导出 HTML 时自动生成带锚点 id 的侧边悬浮目录
	ShowBacklinks     bool   `json:"showBacklinks"`             // 编辑器底部展示当前笔记的反向链接（Backlinks）
	ShowAnnotations   bool   `json:"showAnnotations"`           // 显示论文高亮、公式/代码评价与右侧富文本批注（支持 Ctrl+Alt+H 一键隐藏）
	AnnotationColor   string `json:"annotationColor,omitempty"` // 批注荧光笔记忆色：yellow / green / blue / pink / purple

	// PDF 阅读、批注与手写编辑配置
	PDFPaperFilter   string  `json:"pdfPaperFilter,omitempty"`   // PDF 纸面护眼滤镜：original / sepia / dark-paper
	PDFDefaultZoom   float32 `json:"pdfDefaultZoom,omitempty"`   // PDF 默认缩放倍率（0.5 ~ 3.0）
	PDFDefaultLayout string  `json:"pdfDefaultLayout,omitempty"` // PDF 默认页面布局：single / spread
	PDFClickShowNote bool    `json:"pdfClickShowNote"`           // 点击 PDF 中已评注文本时就地弹出评注浮层（关闭则仅在右侧批注栏定位）
	PDFToolbarScale  float32 `json:"pdfToolbarScale,omitempty"`  // PDF 悬浮工具条缩放比例（0.7 ~ 1.6）
	PDFiumPath       string  `json:"pdfiumPath,omitempty"`       // 可选自定义 PDFium 动态库路径

	// 模块容错特性开关
	EnableLivePreview bool `json:"enableLivePreview"` // 启用 Typora 即时渲染引擎
	EnableOutline     bool `json:"enableOutline"`     // 启用大纲自动解析
	ShowOutlineLevels bool `json:"showOutlineLevels"` // 在大纲标题前显示 H1–H6 标识
	EnableStats       bool `json:"enableStats"`       // 启用底部实时字数统计

	// 应用内自动更新设置（GitHub Releases）
	AutoCheckUpdates bool   `json:"autoCheckUpdates"`         // 启动时自动检查 GitHub Releases 更新
	IgnoredVersion   string `json:"ignoredVersion,omitempty"` // 用户选择跳过提醒的版本号
	UpdateProxy      string `json:"updateProxy,omitempty"`    // 可选 GitHub 下载加速代理前缀（如 https://gh-proxy.com/）

	// 原生 AI 助手配置（OpenAI 兼容接口 / LM Studio 本地服务）
	AI AIConfig `json:"ai"`
}

// AIProviderPreset 表示 AI 模型接口预设类型。
type AIProviderPreset string

const (
	AIProviderLMStudio AIProviderPreset = "lmstudio" // 本地 LM Studio 服务（OpenAI 兼容，默认 127.0.0.1:1234/v1）
	AIProviderCustom   AIProviderPreset = "custom"   // 自定义 OpenAI 兼容接口地址
	AIProviderOpenAI   AIProviderPreset = "openai"   // OpenAI 官方接口
	AIProviderDeepSeek AIProviderPreset = "deepseek" // DeepSeek 官方接口
)

// AIConfig 保存原生 AI 助手的模型接口与生成参数。
type AIConfig struct {
	Enabled        bool             `json:"enabled"`                  // 是否启用内联 AI 助手（默认关闭，保持主界面极简）
	Provider       AIProviderPreset `json:"provider,omitempty"`       // 接口预设（lmstudio / custom / openai / deepseek）
	BaseURL        string           `json:"baseUrl,omitempty"`        // OpenAI 兼容 Base URL（如 http://127.0.0.1:1234/v1）
	APIKey         string           `json:"apiKey,omitempty"`         // API Key（LM Studio 可留空；支持 ${ENV_VAR}）
	Model          string           `json:"model,omitempty"`          // 模型名称（LM Studio 留空时自动选择首个已加载模型）
	Temperature    float32          `json:"temperature"`              // 采样温度（0.0 ~ 1.5；不加 omitempty 以保留显式 0.0）
	TimeoutSeconds int              `json:"timeoutSeconds,omitempty"` // 请求超时秒数（10 ~ 600）
	SystemPrompt   string           `json:"systemPrompt,omitempty"`   // 全局附加指令（可选）
}

// Default 返回 Typora 极简纸感默认配置。
func Default() Config {
	return Config{
		Language:             LangZH,
		Theme:                ThemeLight,
		PaperTone:            "auto",
		IconTone:             "auto",
		IconTheme:            "builtin",
		GlassEffect:          true,
		UIAnimations:         true,
		FontFamily:           "",
		FontSize:             15,
		LineHeight:           1.70,
		ContentMaxWidth:      760,
		UIFontFamily:         "",
		UIFontSize:           13,
		CustomFontPath:       "",
		SoftWrap:             true,
		ShowLineNumbers:      false,
		CompactBlankLines:    true,
		SameFolderOpenMode:   OpenModeTab,
		TabWidth:             4,
		ShowSidebar:          true,
		SidebarWidth:         244,
		SidebarTab:           SidebarOutline,
		FileViewMode:         FileViewDocs,
		AnnotationPanelWidth: 336,
		ShowStatusBar:        true,
		CursorAnimEnabled:    true,
		CursorAnimStyle:      "zed",
		CursorAnimStrength:   1.0,
		ExportEmbedImages:    true,
		ExportIncludeTOC:     true,
		ShowBacklinks:        true,
		ShowAnnotations:      true,
		AnnotationColor:      "yellow",
		PDFPaperFilter:       "original",
		PDFDefaultZoom:       1.0,
		PDFDefaultLayout:     "single",
		PDFClickShowNote:     true,
		PDFToolbarScale:      1.0,
		EnableLivePreview:    true,
		EnableOutline:        true,
		EnableStats:          true,
		AutoCheckUpdates:     true,
		AI: AIConfig{
			Enabled:        false,
			Provider:       AIProviderLMStudio,
			BaseURL:        "http://127.0.0.1:1234/v1",
			Model:          "",
			Temperature:    0.3,
			TimeoutSeconds: 120,
		},
	}
}

// Normalize 校验并修正越界字段，防止手动编辑 JSON 后触发异常。
func (c *Config) Normalize() {
	switch strings.ToLower(strings.TrimSpace(string(c.Language))) {
	case "en", "en-us", "en_us", "en-gb", "en_gb", "english":
		c.Language = LangEN
	default:
		c.Language = LangZH
	}
	if c.Theme == "" {
		c.Theme = ThemeLight
	}
	switch strings.ToLower(strings.TrimSpace(c.PaperTone)) {
	case "auto", "light", "sepia", "dark":
		c.PaperTone = strings.ToLower(strings.TrimSpace(c.PaperTone))
	default:
		c.PaperTone = "auto"
	}
	switch strings.ToLower(strings.TrimSpace(c.IconTone)) {
	case "auto", "light", "dark":
		c.IconTone = strings.ToLower(strings.TrimSpace(c.IconTone))
	default:
		c.IconTone = "auto"
	}
	if c.IconTheme == "" {
		c.IconTheme = "builtin"
	}
	if c.FontSize < 12 {
		c.FontSize = 12
	} else if c.FontSize > 24 {
		c.FontSize = 24
	}
	if c.UIFontSize < 11 {
		c.UIFontSize = 11
	} else if c.UIFontSize > 18 {
		c.UIFontSize = 18
	}
	if c.LineHeight < 1.3 {
		c.LineHeight = 1.3
	} else if c.LineHeight > 2.2 {
		c.LineHeight = 2.2
	}
	if c.ContentMaxWidth != 0 {
		if c.ContentMaxWidth < 480 {
			c.ContentMaxWidth = 480
		} else if c.ContentMaxWidth > 1600 {
			c.ContentMaxWidth = 1600
		}
	}
	if c.TabWidth != 2 && c.TabWidth != 4 && c.TabWidth != 8 {
		c.TabWidth = 4
	}
	if c.SidebarWidth < 160 {
		c.SidebarWidth = 220
	} else if c.SidebarWidth > 440 {
		c.SidebarWidth = 440
	}
	if c.AnnotationPanelWidth <= 0 {
		c.AnnotationPanelWidth = 336
	} else if c.AnnotationPanelWidth < 240 {
		c.AnnotationPanelWidth = 240
	} else if c.AnnotationPanelWidth > 760 {
		c.AnnotationPanelWidth = 760
	}
	switch c.SidebarTab {
	case SidebarOutline, SidebarFiles:
	default:
		c.SidebarTab = SidebarOutline
	}
	switch c.FileViewMode {
	case FileViewAll, FileViewDocs, FileViewReadme:
	default:
		c.FileViewMode = FileViewDocs
	}
	c.normalizeWorkspaces()
	c.normalizeReadingShelf()
	if lib := strings.TrimSpace(c.LibraryPath); lib != "" {
		cleaned := filepath.Clean(lib)
		if cleaned == "." {
			c.LibraryPath = ""
		} else {
			c.LibraryPath = cleaned
		}
	} else {
		c.LibraryPath = ""
	}
	c.Libraries = normalizeRecentList(c.Libraries, 12)
	if c.LibraryPath != "" {
		hasLib := false
		for _, l := range c.Libraries {
			if samePathFold(l, c.LibraryPath) {
				hasLib = true
				break
			}
		}
		if !hasLib {
			c.Libraries = prependRecent(c.Libraries, c.LibraryPath, 12)
		}
	}
	c.CollapsedProjects = normalizeStringList(c.CollapsedProjects, false)
	switch c.SameFolderOpenMode {
	case OpenModeTab, OpenModeReplace:
	default:
		c.SameFolderOpenMode = OpenModeTab
	}
	switch c.CursorAnimStyle {
	case "zed", "comet", "spark", "cat":
	default:
		c.CursorAnimStyle = "zed"
	}
	if c.CursorAnimStrength < 0.4 {
		c.CursorAnimStrength = 1.0
	} else if c.CursorAnimStrength > 1.8 {
		c.CursorAnimStrength = 1.8
	}
	c.FontFamily = strings.TrimSpace(c.FontFamily)
	c.UIFontFamily = strings.TrimSpace(c.UIFontFamily)
	c.FontFallbacks = normalizeStringList(c.FontFallbacks, true)
	c.UIFontFallbacks = normalizeStringList(c.UIFontFallbacks, true)
	c.CustomFontPaths = normalizeStringList(c.CustomFontPaths, false)
	c.RecentFiles = normalizeRecentList(c.RecentFiles, 12)
	c.RecentFolders = normalizeRecentList(c.RecentFolders, 12)
	c.IgnoredVersion = strings.TrimSpace(c.IgnoredVersion)
	c.UpdateProxy = strings.TrimSpace(c.UpdateProxy)
	c.PDFiumPath = strings.TrimSpace(c.PDFiumPath)
	switch strings.ToLower(strings.TrimSpace(c.PDFPaperFilter)) {
	case "original", "sepia", "dark-paper":
		c.PDFPaperFilter = strings.ToLower(strings.TrimSpace(c.PDFPaperFilter))
	default:
		c.PDFPaperFilter = "original"
	}
	if c.PDFDefaultZoom <= 0 {
		c.PDFDefaultZoom = 1.0
	} else if c.PDFDefaultZoom < 0.5 {
		c.PDFDefaultZoom = 0.5
	} else if c.PDFDefaultZoom > 3.0 {
		c.PDFDefaultZoom = 3.0
	}
	switch strings.ToLower(strings.TrimSpace(c.AnnotationColor)) {
	case "yellow", "green", "blue", "pink", "purple":
		c.AnnotationColor = strings.ToLower(strings.TrimSpace(c.AnnotationColor))
	default:
		raw := strings.TrimPrefix(strings.TrimSpace(c.AnnotationColor), "#")
		if len(raw) == 3 {
			raw = strings.Repeat(raw[:1], 2) + strings.Repeat(raw[1:2], 2) + strings.Repeat(raw[2:], 2)
		}
		if len(raw) == 6 && strings.Trim(raw, "0123456789abcdefABCDEF") == "" {
			c.AnnotationColor = "#" + strings.ToUpper(raw)
		} else {
			c.AnnotationColor = "yellow"
		}
	}
	if c.PDFToolbarScale <= 0 {
		c.PDFToolbarScale = 1.0
	} else if c.PDFToolbarScale < 0.7 {
		c.PDFToolbarScale = 0.7
	} else if c.PDFToolbarScale > 1.6 {
		c.PDFToolbarScale = 1.6
	}
	switch strings.ToLower(strings.TrimSpace(c.PDFDefaultLayout)) {
	case "single", "spread":
		c.PDFDefaultLayout = strings.ToLower(strings.TrimSpace(c.PDFDefaultLayout))
	default:
		c.PDFDefaultLayout = "single"
	}
	c.normalizeAI()
}

func (c *Config) normalizeAI() {
	c.AI.BaseURL = strings.TrimSpace(c.AI.BaseURL)
	c.AI.APIKey = strings.TrimSpace(c.AI.APIKey)
	c.AI.Model = strings.TrimSpace(c.AI.Model)
	c.AI.SystemPrompt = strings.TrimSpace(c.AI.SystemPrompt)

	switch strings.ToLower(strings.TrimSpace(string(c.AI.Provider))) {
	case string(AIProviderLMStudio):
		c.AI.Provider = AIProviderLMStudio
	case string(AIProviderCustom):
		c.AI.Provider = AIProviderCustom
	case string(AIProviderOpenAI):
		c.AI.Provider = AIProviderOpenAI
	case string(AIProviderDeepSeek):
		c.AI.Provider = AIProviderDeepSeek
	default:
		if c.AI.BaseURL != "" {
			c.AI.Provider = AIProviderCustom
		} else {
			c.AI.Provider = AIProviderLMStudio
		}
	}

	if c.AI.BaseURL == "" {
		switch c.AI.Provider {
		case AIProviderLMStudio:
			c.AI.BaseURL = "http://127.0.0.1:1234/v1"
		case AIProviderOpenAI:
			c.AI.BaseURL = "https://api.openai.com/v1"
		case AIProviderDeepSeek:
			c.AI.BaseURL = "https://api.deepseek.com/v1"
		}
	}

	if c.AI.Temperature < 0 {
		c.AI.Temperature = 0.3
	} else if c.AI.Temperature > 1.5 {
		c.AI.Temperature = 1.5
	}

	if c.AI.TimeoutSeconds <= 0 {
		c.AI.TimeoutSeconds = 120
	} else if c.AI.TimeoutSeconds < 10 {
		c.AI.TimeoutSeconds = 10
	} else if c.AI.TimeoutSeconds > 600 {
		c.AI.TimeoutSeconds = 600
	}
}

func normalizeStringList(in []string, caseInsensitive bool) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		key := s
		if caseInsensitive {
			key = strings.ToLower(s)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// AddRecentFile 将文件路径置顶写入最近文件历史（去重并限制最多 12 条）。
func (c *Config) AddRecentFile(path string) {
	c.RecentFiles = prependRecent(c.RecentFiles, path, 12)
}

// AddRecentFolder 将文件夹路径置顶写入最近文件夹历史（去重并限制最多 12 条）。
func (c *Config) AddRecentFolder(dir string) {
	c.RecentFolders = prependRecent(c.RecentFolders, dir, 12)
}

// ClearRecents 清空最近打开的文件与文件夹记录。
func (c *Config) ClearRecents() {
	c.RecentFiles = nil
	c.RecentFolders = nil
}

func (c *Config) normalizeWorkspaces() {
	if len(c.Workspaces) == 0 {
		c.ActiveWorkspaceID = ""
		return
	}
	out := make([]WorkspaceProfile, 0, len(c.Workspaces))
	seenID := make(map[string]bool, len(c.Workspaces))
	for i, ws := range c.Workspaces {
		id := strings.TrimSpace(ws.ID)
		if id == "" || seenID[id] {
			id = fmt.Sprintf("ws-%d", i+1)
			for seenID[id] {
				id += "x"
			}
		}
		seenID[id] = true
		name := strings.TrimSpace(ws.Name)
		if name == "" {
			name = "我的项目"
		}
		roots := normalizeRecentList(ws.Roots, 32)
		out = append(out, WorkspaceProfile{
			ID:    id,
			Name:  name,
			Roots: roots,
		})
	}
	c.Workspaces = out
	if c.ActiveWorkspaceID != "" && !seenID[c.ActiveWorkspaceID] {
		c.ActiveWorkspaceID = out[0].ID
	}
	if c.ActiveWorkspaceID == "" && len(out) > 0 {
		c.ActiveWorkspaceID = out[0].ID
	}
}

func (c *Config) normalizeReadingShelf() {
	if len(c.ReadingShelf) == 0 {
		return
	}
	out := make([]ReadingShelfItem, 0, len(c.ReadingShelf))
	for _, it := range c.ReadingShelf {
		cleaned := filepath.Clean(strings.TrimSpace(it.Path))
		if cleaned == "" || cleaned == "." {
			continue
		}
		dup := false
		for _, seen := range out {
			if samePathFold(seen.Path, cleaned) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		grp := it.Group
		if grp != ShelfGroupRef {
			grp = ShelfGroupReading
		}
		pct := it.Progress
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		scrollY := it.ScrollY
		if scrollY < 0 {
			scrollY = 0
		}
		out = append(out, ReadingShelfItem{
			Path:         cleaned,
			Group:        grp,
			Title:        strings.TrimSpace(it.Title),
			ScrollY:      scrollY,
			Progress:     pct,
			LastReadUnix: it.LastReadUnix,
			Page:         max(it.Page, 0),
			PageOffset:   min(max(it.PageOffset, 0), 1),
		})
	}
	c.ReadingShelf = out
}

// DefaultLibraryPath 返回默认统一文档库路径（~/Documents/mdMygo Library）。
func DefaultLibraryPath() string {
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, "Documents", "mdMygo Library")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return filepath.Join(cfgDir, "mdmygo", "library")
	}
	return filepath.Clean("mdMygo Library")
}

// ActiveLibraryRoot 返回当前激活的文档库根目录（未配置时返回空串）。
func (c *Config) ActiveLibraryRoot() string {
	cleaned := filepath.Clean(strings.TrimSpace(c.LibraryPath))
	if cleaned == "" || cleaned == "." {
		return ""
	}
	return cleaned
}

// SetActiveLibrary 激活指定目录作为统一文档库并记录到历史库列表。
func (c *Config) SetActiveLibrary(dir string) {
	cleaned := filepath.Clean(strings.TrimSpace(dir))
	if cleaned == "" || cleaned == "." {
		return
	}
	c.LibraryPath = cleaned
	c.Libraries = prependRecent(c.Libraries, cleaned, 12)
	c.LastWorkspace = cleaned
	c.AddRecentFolder(cleaned)
}

// PrimaryWorkspaceRoot 按优先级返回当前主根目录（文档库 > 最近工作区 > 首项目根目录）。
func (c *Config) PrimaryWorkspaceRoot() string {
	if lib := c.ActiveLibraryRoot(); lib != "" {
		return lib
	}
	if lw := filepath.Clean(strings.TrimSpace(c.LastWorkspace)); lw != "" && lw != "." {
		return lw
	}
	if ws := c.ActiveWorkspace(); ws != nil && len(ws.Roots) > 0 {
		return filepath.Clean(ws.Roots[0])
	}
	return ""
}

// ActiveWorkspace 返回当前激活的多项目工作区指针（未配置时返回 nil）。
func (c *Config) ActiveWorkspace() *WorkspaceProfile {
	for i := range c.Workspaces {
		if c.Workspaces[i].ID == c.ActiveWorkspaceID {
			return &c.Workspaces[i]
		}
	}
	if len(c.Workspaces) > 0 {
		return &c.Workspaces[0]
	}
	return nil
}

// ActiveWorkspaceRoots 返回当前工作区全部项目根目录（无命名工作区时兼容单目录 LastWorkspace）。
func (c *Config) ActiveWorkspaceRoots() []string {
	if ws := c.ActiveWorkspace(); ws != nil {
		if len(ws.Roots) == 0 {
			return nil
		}
		out := make([]string, len(ws.Roots))
		copy(out, ws.Roots)
		return out
	}
	if lw := filepath.Clean(strings.TrimSpace(c.LastWorkspace)); lw != "" && lw != "." {
		return []string{lw}
	}
	return nil
}

// AddWorkspaceRoot 将项目文件夹加入当前活动工作区（如尚无工作区则自动创建默认工作区并保留 LastWorkspace）。
func (c *Config) AddWorkspaceRoot(dir string) bool {
	cleaned := filepath.Clean(strings.TrimSpace(dir))
	if cleaned == "" || cleaned == "." {
		return false
	}
	ws := c.ActiveWorkspace()
	if ws == nil {
		var initRoots []string
		if strings.TrimSpace(c.LastWorkspace) != "" {
			initRoots = append(initRoots, filepath.Clean(c.LastWorkspace))
		}
		initRoots = append(initRoots, cleaned)
		c.Workspaces = append(c.Workspaces, WorkspaceProfile{
			ID:    "default",
			Name:  "我的项目",
			Roots: normalizeRecentList(initRoots, 32),
		})
		c.ActiveWorkspaceID = "default"
		c.LastWorkspace = cleaned
		c.AddRecentFolder(cleaned)
		return true
	}
	for _, r := range ws.Roots {
		if samePathFold(r, cleaned) {
			return false
		}
	}
	ws.Roots = append(ws.Roots, cleaned)
	c.LastWorkspace = cleaned
	c.AddRecentFolder(cleaned)
	return true
}

// RemoveWorkspaceRoot 从当前活动工作区移除指定项目根目录。
func (c *Config) RemoveWorkspaceRoot(dir string) bool {
	cleaned := filepath.Clean(strings.TrimSpace(dir))
	if cleaned == "" || cleaned == "." {
		return false
	}
	ws := c.ActiveWorkspace()
	if ws == nil {
		return false
	}
	out := make([]string, 0, len(ws.Roots))
	removed := false
	for _, r := range ws.Roots {
		if samePathFold(r, cleaned) {
			removed = true
			continue
		}
		out = append(out, r)
	}
	if !removed {
		return false
	}
	ws.Roots = out
	if len(out) > 0 {
		c.LastWorkspace = out[0]
	} else {
		c.LastWorkspace = ""
	}
	return true
}

// CreateWorkspace 新建一个命名多项目工作区并激活。
func (c *Config) CreateWorkspace(name string, roots []string) WorkspaceProfile {
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("工作区 %d", len(c.Workspaces)+1)
	}
	seen := make(map[string]bool, len(c.Workspaces))
	for _, w := range c.Workspaces {
		seen[w.ID] = true
	}
	id := fmt.Sprintf("ws-%d", len(c.Workspaces)+1)
	for seen[id] {
		id += "a"
	}
	ws := WorkspaceProfile{
		ID:    id,
		Name:  name,
		Roots: normalizeRecentList(roots, 32),
	}
	c.Workspaces = append(c.Workspaces, ws)
	c.ActiveWorkspaceID = ws.ID
	if len(ws.Roots) > 0 {
		c.LastWorkspace = ws.Roots[0]
	} else {
		c.LastWorkspace = ""
	}
	return ws
}

// SwitchWorkspace 切换到指定 ID 的已保存工作区。
func (c *Config) SwitchWorkspace(id string) bool {
	for i := range c.Workspaces {
		if c.Workspaces[i].ID == id {
			c.ActiveWorkspaceID = id
			if len(c.Workspaces[i].Roots) > 0 {
				c.LastWorkspace = c.Workspaces[i].Roots[0]
			} else {
				c.LastWorkspace = ""
			}
			return true
		}
	}
	return false
}

// RenameWorkspace 重命名指定工作区。
func (c *Config) RenameWorkspace(id, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for i := range c.Workspaces {
		if c.Workspaces[i].ID == id {
			c.Workspaces[i].Name = name
			return true
		}
	}
	return false
}

// DeleteWorkspace 删除指定工作区。
func (c *Config) DeleteWorkspace(id string) bool {
	out := make([]WorkspaceProfile, 0, len(c.Workspaces))
	removed := false
	for _, w := range c.Workspaces {
		if w.ID == id {
			removed = true
			continue
		}
		out = append(out, w)
	}
	if !removed {
		return false
	}
	c.Workspaces = out
	if c.ActiveWorkspaceID == id {
		if len(out) > 0 {
			c.ActiveWorkspaceID = out[0].ID
			if len(out[0].Roots) > 0 {
				c.LastWorkspace = out[0].Roots[0]
			} else {
				c.LastWorkspace = ""
			}
		} else {
			c.ActiveWorkspaceID = ""
			c.LastWorkspace = ""
		}
	}
	return true
}

// FindReadingShelfItem 按绝对路径查找阅读架条目，未找到时返回 (-1, nil)。
func (c *Config) FindReadingShelfItem(path string) (int, *ReadingShelfItem) {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if cleaned == "" || cleaned == "." {
		return -1, nil
	}
	for i := range c.ReadingShelf {
		if samePathFold(c.ReadingShelf[i].Path, cleaned) {
			return i, &c.ReadingShelf[i]
		}
	}
	return -1, nil
}

// ToggleReadingShelf 将指定文档加入或移出阅读架，返回操作后是否位于阅读架中。
func (c *Config) ToggleReadingShelf(path, title string, group ShelfGroup) bool {
	if idx, _ := c.FindReadingShelfItem(path); idx >= 0 {
		c.ReadingShelf = append(c.ReadingShelf[:idx], c.ReadingShelf[idx+1:]...)
		return false
	}
	c.AddReadingShelfItem(path, title, group)
	return true
}

// AddReadingShelfItem 将文档加入阅读架（若已存在则更新分组与标题）。
func (c *Config) AddReadingShelfItem(path, title string, group ShelfGroup) {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if cleaned == "" || cleaned == "." {
		return
	}
	if group != ShelfGroupRef {
		group = ShelfGroupReading
	}
	if idx, item := c.FindReadingShelfItem(cleaned); idx >= 0 {
		item.Group = group
		if strings.TrimSpace(title) != "" {
			item.Title = strings.TrimSpace(title)
		}
		return
	}
	c.ReadingShelf = append(c.ReadingShelf, ReadingShelfItem{
		Path:  cleaned,
		Group: group,
		Title: strings.TrimSpace(title),
	})
}

// RemoveReadingShelfItem 从阅读架中移除指定文档。
func (c *Config) RemoveReadingShelfItem(path string) bool {
	idx, _ := c.FindReadingShelfItem(path)
	if idx < 0 {
		return false
	}
	c.ReadingShelf = append(c.ReadingShelf[:idx], c.ReadingShelf[idx+1:]...)
	return true
}

// SetReadingShelfGroup 更改阅读架条目的分组（在读 / 参考）。
func (c *Config) SetReadingShelfGroup(path string, group ShelfGroup) bool {
	_, item := c.FindReadingShelfItem(path)
	if item == nil {
		return false
	}
	if group != ShelfGroupRef {
		group = ShelfGroupReading
	}
	item.Group = group
	return true
}

// MoveReadingShelfItem 支持在阅读架内拖拽排序或跨分组移动；若目标文件尚未在阅读架中则自动加入。
func (c *Config) MoveReadingShelfItem(path, title string, targetGroup ShelfGroup, beforePath string) {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if cleaned == "" || cleaned == "." {
		return
	}
	if targetGroup != ShelfGroupRef {
		targetGroup = ShelfGroupReading
	}
	var item ReadingShelfItem
	if idx, existing := c.FindReadingShelfItem(cleaned); idx >= 0 {
		item = *existing
		c.ReadingShelf = append(c.ReadingShelf[:idx], c.ReadingShelf[idx+1:]...)
	} else {
		item = ReadingShelfItem{
			Path:  cleaned,
			Title: strings.TrimSpace(title),
		}
	}
	item.Group = targetGroup

	if strings.TrimSpace(beforePath) != "" {
		beforeClean := filepath.Clean(strings.TrimSpace(beforePath))
		if !samePathFold(beforeClean, cleaned) {
			for i := range c.ReadingShelf {
				if samePathFold(c.ReadingShelf[i].Path, beforeClean) {
					c.ReadingShelf = append(c.ReadingShelf[:i], append([]ReadingShelfItem{item}, c.ReadingShelf[i:]...)...)
					return
				}
			}
		}
	}
	c.ReadingShelf = append(c.ReadingShelf, item)
}

// UpdateReadingProgress 更新阅读架条目的滚动位置、阅读百分比与最近阅读时间戳。
func (c *Config) UpdateReadingProgress(path, title string, scrollY float64, progress int, readUnix int64) bool {
	_, item := c.FindReadingShelfItem(path)
	if item == nil {
		return false
	}
	if progress < 0 {
		progress = 0
	} else if progress > 100 {
		progress = 100
	}
	if scrollY < 0 {
		scrollY = 0
	}
	if strings.TrimSpace(title) != "" {
		item.Title = strings.TrimSpace(title)
	}
	item.ScrollY = scrollY
	item.Progress = progress
	if readUnix > 0 {
		item.LastReadUnix = readUnix
	}
	return true
}

// UpdateReadingPDFPosition 记录 PDF 阅读架条目的精确位置：1-based 页码、页内纵向比例与整体百分比。
func (c *Config) UpdateReadingPDFPosition(path string, page int, offset float64, progress int, readUnix int64) bool {
	if !c.UpdateReadingProgress(path, "", 0, progress, readUnix) {
		return false
	}
	_, item := c.FindReadingShelfItem(path)
	item.Page = max(page, 0)
	item.PageOffset = min(max(offset, 0), 1)
	return true
}

// ResetReadingProgress 重置指定阅读架条目的阅读进度与滚动位置。
func (c *Config) ResetReadingProgress(path string) bool {
	_, item := c.FindReadingShelfItem(path)
	if item == nil {
		return false
	}
	item.ScrollY = 0
	item.Progress = 0
	item.Page = 0
	item.PageOffset = 0
	return true
}

func prependRecent(list []string, item string, limit int) []string {
	cleaned := filepath.Clean(item)
	if cleaned == "" || cleaned == "." {
		return normalizeRecentList(list, limit)
	}
	out := make([]string, 0, limit)
	out = append(out, cleaned)
	for _, existing := range list {
		ec := filepath.Clean(existing)
		if ec == "" || ec == "." || samePathFold(ec, cleaned) {
			continue
		}
		out = append(out, ec)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func normalizeRecentList(list []string, limit int) []string {
	if len(list) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(list), limit))
	for _, item := range list {
		cleaned := filepath.Clean(item)
		if cleaned == "" || cleaned == "." {
			continue
		}
		dup := false
		for _, seen := range out {
			if samePathFold(seen, cleaned) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		out = append(out, cleaned)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func samePathFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// Clone 返回当前 Config 的深拷贝（包含全部切片与嵌套 PluginSettings 映射），
// 确保并发读、JSON 序列化或界面渲染期间不会与写入产生数据竞争或 map 并发崩溃。
func (c Config) Clone() Config {
	out := c
	if c.FontFallbacks != nil {
		out.FontFallbacks = append([]string(nil), c.FontFallbacks...)
	}
	if c.UIFontFallbacks != nil {
		out.UIFontFallbacks = append([]string(nil), c.UIFontFallbacks...)
	}
	if c.CustomFontPaths != nil {
		out.CustomFontPaths = append([]string(nil), c.CustomFontPaths...)
	}
	if c.RecentFiles != nil {
		out.RecentFiles = append([]string(nil), c.RecentFiles...)
	}
	if c.RecentFolders != nil {
		out.RecentFolders = append([]string(nil), c.RecentFolders...)
	}
	if c.Libraries != nil {
		out.Libraries = append([]string(nil), c.Libraries...)
	}
	if c.SlashCommandOrder != nil {
		out.SlashCommandOrder = append([]string(nil), c.SlashCommandOrder...)
	}
	if c.DisabledPlugins != nil {
		out.DisabledPlugins = append([]string(nil), c.DisabledPlugins...)
	}
	if c.Workspaces != nil {
		out.Workspaces = make([]WorkspaceProfile, len(c.Workspaces))
		for i, wp := range c.Workspaces {
			if wp.Roots != nil {
				wp.Roots = append([]string(nil), wp.Roots...)
			}
			out.Workspaces[i] = wp
		}
	}
	if c.ReadingShelf != nil {
		out.ReadingShelf = append([]ReadingShelfItem(nil), c.ReadingShelf...)
	}
	if c.PluginSettings != nil {
		out.PluginSettings = make(map[string]map[string]string, len(c.PluginSettings))
		for k, inner := range c.PluginSettings {
			if inner == nil {
				out.PluginSettings[k] = nil
				continue
			}
			cp := make(map[string]string, len(inner))
			for ik, iv := range inner {
				cp[ik] = iv
			}
			out.PluginSettings[k] = cp
		}
	}
	return out
}

// Store 提供并发安全的配置读写、持久化、热重载与变更订阅。
type Store struct {
	mu        sync.RWMutex
	saveMu    sync.Mutex // 串行化写盘，并与热重载轮询互斥
	path      string
	cfg       Config
	dirty     bool
	lastBytes []byte
	listeners []func(Config)
}

// DefaultPath 返回用户系统配置目录下的 settings.json 路径。
func DefaultPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "mdmygo.settings.json"
	}
	return filepath.Join(dir, "mdmygo", "settings.json")
}

// LoadStore 加载配置文件；文件不存在或损坏时安全回退默认值，不阻塞启动。
func LoadStore(path string) (*Store, error) {
	if path == "" {
		path = DefaultPath()
	}
	s := &Store{
		path: path,
		cfg:  Default(),
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return s, err
	}
	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		if path != "" {
			_ = os.WriteFile(path+".bak", data, 0o644)
		}
		return s, err
	}
	cfg.Normalize()
	s.cfg = cfg.Clone()
	s.lastBytes = bytes.Clone(data)
	return s, nil
}

// Path 返回配置文件路径。
func (s *Store) Path() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.path
}

// Get 返回当前配置的深拷贝。
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Clone()
}

// UpdateMemoryOnly 仅更新内存中的配置并规范化，不写磁盘（供启动期避免首帧前阻塞落盘，稍后统一异步写入）。
func (s *Store) UpdateMemoryOnly(mutate func(*Config)) {
	if mutate == nil {
		return
	}
	s.mu.Lock()
	cfg := s.cfg.Clone()
	mutate(&cfg)
	cfg.Normalize()
	s.cfg = cfg
	s.dirty = true
	s.mu.Unlock()
}

// Update 原子更新配置、自动校验、落盘持久化并通知全部监听者。
func (s *Store) Update(mutate func(*Config)) error {
	s.mu.Lock()
	cfg := s.cfg.Clone()
	if mutate != nil {
		mutate(&cfg)
	}
	cfg.Normalize()
	s.cfg = cfg
	s.dirty = true
	s.mu.Unlock()

	err := s.persist()
	s.mu.RLock()
	latest := s.cfg.Clone()
	listeners := append([]func(Config){}, s.listeners...)
	s.mu.RUnlock()
	for _, fn := range listeners {
		fn(latest.Clone())
	}
	return err
}

// Save 将当前内存中的配置（含 UpdateMemoryOnly 的变更）落盘并通知监听者。
func (s *Store) Save() error {
	err := s.persist()
	s.mu.RLock()
	cfg := s.cfg.Clone()
	listeners := append([]func(Config){}, s.listeners...)
	s.mu.RUnlock()
	for _, fn := range listeners {
		fn(cfg.Clone())
	}
	return err
}

// persist 串行化写盘：在 saveMu 内读取最新配置写入磁盘，并在同一临界区内更新 lastBytes，
// 热重载轮询（ReloadFromDisk）同样需要 saveMu，因此不会在「已写盘、未更新 lastBytes」
// 的时间窗内把自身写入误判为外部修改。
func (s *Store) persist() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	s.mu.RLock()
	cfg := s.cfg.Clone()
	path := s.path
	s.mu.RUnlock()

	written, err := saveAtomic(path, cfg)
	if err == nil && written != nil {
		s.mu.Lock()
		s.lastBytes = written
		s.dirty = false
		s.mu.Unlock()
	}
	return err
}

// ReloadFromDisk 主动从磁盘重新读取配置文件；若内容发生变化则热更新并通知订阅者。
func (s *Store) ReloadFromDisk() (changed bool, err error) {
	// 正在写盘时跳过本轮轮询，避免读到写入中间态或把自身写入误判为外部修改
	if !s.saveMu.TryLock() {
		return false, nil
	}
	defer func() {
		if changed {
			s.notifyListeners()
		}
	}()
	defer s.saveMu.Unlock()

	s.mu.RLock()
	path := s.path
	prevBytes := s.lastBytes
	dirty := s.dirty
	s.mu.RUnlock()

	// 若内存存在尚未落盘的连续拖动/记忆更新，不以旧盘内容覆盖内存态
	if dirty || path == "" {
		return false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if bytes.Equal(data, prevBytes) {
		return false, nil
	}

	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return false, err
	}
	cfg.Normalize()

	s.mu.Lock()
	s.cfg = cfg
	s.lastBytes = bytes.Clone(data)
	s.mu.Unlock()
	return true, nil
}

func (s *Store) notifyListeners() {
	s.mu.RLock()
	cfg := s.cfg.Clone()
	listeners := append([]func(Config){}, s.listeners...)
	s.mu.RUnlock()
	for _, fn := range listeners {
		fn(cfg.Clone())
	}
}

// Reset 恢复默认配置并落盘。
func (s *Store) Reset() error {
	return s.Update(func(c *Config) {
		*c = Default()
	})
}

// OnChange 注册配置热更新回调。
func (s *Store) OnChange(fn func(Config)) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = append(s.listeners, fn)
}

func saveAtomic(path string, cfg Config) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	tmpFile, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return nil, err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(data); err != nil {
		return nil, err
	}
	if err := tmpFile.Sync(); err != nil {
		return nil, err
	}
	if err := tmpFile.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return nil, err
	}
	cleanup = false
	return data, nil
}
