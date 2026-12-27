// Package icons 提供供 MyGo GPU 渲染管线直接绘制的极简矢量 SVG 图标，
// 替代粗糙的文字或 Emoji，统一全应用视觉语言。
package icons

import "github.com/egoist/mygo/ui"

var (
	// Sidebar 侧边栏切换图标
	Sidebar = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="11" rx="1.6"/><path d="M6 2.5v11"/></svg>`))

	// Settings 可视化设置画面（齿轮）图标
	Settings = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="2.2"/><path d="M8 2v1.6M8 12.4V14M2 8h1.6M12.4 8H14M3.8 3.8l1.1 1.1M11.1 11.1l1.1 1.1M12.2 3.8l-1.1 1.1M4.9 11.1l-1.1 1.1"/></svg>`))

	// Command Quick Pick 命令面板图标
	Command = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="11" rx="2"/><path d="m5 6.3 2 1.7-2 1.7M8.5 9.7h2.5"/></svg>`))

	// Folder 文件夹图标
	Folder = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h3l1.3 1.5h4.7A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5v-7Z"/></svg>`))

	// File 文档图标
	File = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M4 2.5h5.2L12.5 5.8V13a.8.8 0 0 1-.8.8H4a.8.8 0 0 1-.8-.8V3.3a.8.8 0 0 1 .8-.8Z"/></svg>`))

	// Search 搜索放大镜图标
	Search = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="7.2" cy="7.2" r="4.6"/><path d="m10.8 10.8 3.1 3.1"/></svg>`))

	// CheckBoxUnchecked 未勾选任务框
	CheckBoxUnchecked = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="2.2" y="2.2" width="11.6" height="11.6" rx="3"/></svg>`))

	// CheckBoxChecked 已勾选任务框
	CheckBoxChecked = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="2.2" y="2.2" width="11.6" height="11.6" rx="3"/><path d="m5.2 8.2 1.9 2 3.7-4.1"/></svg>`))

	// Back 返回箭头图标（用于 VS Code Quick Pick 二级选项返回）
	Back = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M10 3.5 5.5 8l4.5 4.5"/></svg>`))

	// Close 关闭图标
	Close = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M4 4l8 8M12 4l-8 8"/></svg>`))

	// History 最近打开项目图标
	History = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.5"/><path d="M8 4.8V8l2.2 1.4"/></svg>`))

	// Outline 文档大纲图标
	Outline = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round"><path d="M2.5 4h11M2.5 8h8M2.5 12h9.5"/></svg>`))

	// Copy 极简复制图标（Typedown 风格代码块右上角）
	Copy = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="5.5" y="5.5" width="8" height="8" rx="1.6"/><path d="M3.8 10.5H3.3A1.3 1.3 0 0 1 2 9.2V3.3A1.3 1.3 0 0 1 3.3 2h5.9a1.3 1.3 0 0 1 1.3 1.3v.5"/></svg>`))

	// Refresh 刷新目录图标
	Refresh = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M13.2 8a5.2 5.2 0 1 1-1.4-3.5L13.5 6"/><path d="M13.5 2.8V6h-3.2"/></svg>`))

	// FolderOpen 切换/打开文件夹图标
	FolderOpen = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M2 5a1.5 1.5 0 0 1 1.5-1.5h2.6l1.3 1.4h4.6a1.3 1.3 0 0 1 1.3 1.3v.8H4.3L2.6 12.2A.9.9 0 0 1 2 11.4V5Z"/><path d="M2.6 12.3h9.6a1 1 0 0 0 1-.8l1-4.5H4.4l-1.8 5.3Z"/></svg>`))

	// Puzzle 插件扩展图标
	Puzzle = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M6.5 2.5a1.5 1.5 0 1 1 3 0V4h2.2a1.3 1.3 0 0 1 1.3 1.3v2.2h1.5a1.5 1.5 0 1 1 0 3H13v2.2a1.3 1.3 0 0 1-1.3 1.3H3.3A1.3 1.3 0 0 1 2 12.7V5.3A1.3 1.3 0 0 1 3.3 4h3.2V2.5Z"/></svg>`))

	// SplitHorizontal 左右分屏图标（水平排列 / 垂直分割线）
	SplitHorizontal = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="11" rx="1.6"/><path d="M8 2.5v11"/></svg>`))

	// SplitVertical 上下分屏图标（垂直排列 / 水平分割线）
	SplitVertical = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="11" rx="1.6"/><path d="M2 8h12"/></svg>`))

	// FilePlus 新建文件图标
	FilePlus = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M4 2.5h5.2L12.5 5.8V13a.8.8 0 0 1-.8.8H4a.8.8 0 0 1-.8-.8V3.3a.8.8 0 0 1 .8-.8Z"/><path d="M8 7v4M6 9h4"/></svg>`))

	// FolderPlus 新建文件夹图标
	FolderPlus = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h3l1.3 1.5h4.7A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5v-7Z"/><path d="M8 7v3.6M6.2 8.8h3.6"/></svg>`))

	// WinMinimize 自定义窗口最小化图标（对齐 Windows 11 极简线条）
	WinMinimize = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linecap="round"><path d="M3.5 8h9"/></svg>`))

	// WinMaximize 自定义窗口最大化图标
	WinMaximize = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"><rect x="3.5" y="3.5" width="9" height="9" rx="1.2"/></svg>`))

	// WinRestore 自定义窗口还原图标
	WinRestore = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round"><rect x="3.2" y="5.2" width="7.6" height="7.6" rx="1.1"/><path d="M5.4 5.2V4a1 1 0 0 1 1-1h5.6a1 1 0 0 1 1 1v5.6a1 1 0 0 1-1 1h-1.2"/></svg>`))

	// WinClose 自定义窗口关闭图标
	WinClose = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linecap="round"><path d="M4 4l8 8M12 4l-8 8"/></svg>`))

	// ExternalLink 链接跳转微图标
	ExternalLink = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M6.5 3.5H12.5V9.5"/><path d="M12.5 3.5 5 11"/></svg>`))

	// Plus 轻量加号图标（多标签栏新建标签 / 顶栏快捷新建）
	Plus = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M8 3.2v9.6M3.2 8h9.6"/></svg>`))

	// CodeSource 源码视图切换图标（</> · Ctrl+/）
	CodeSource = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M5.5 5 2.5 8l3 3M10.5 5l3 3-3 3M9.2 3.8 6.8 12.2"/></svg>`))

	// Check 复制成功对勾图标
	Check = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="m3.5 8.5 3 3 6-6.5"/></svg>`))

	// ChevronRight 右向折叠小箭头
	ChevronRight = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3.8 10.2 8 6 12.2"/></svg>`))

	// ChevronDown 下向展开小箭头
	ChevronDown = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3.8 6 8 10.2 12.2 6"/></svg>`))

	// ChevronUp 上向收起/上一处小箭头
	ChevronUp = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3.8 10 8 5.8 12.2 10"/></svg>`))

	// FocusTarget 聚焦模式瞄准图标
	FocusTarget = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="2.1"/><path d="M2.5 5.2V3.5a1 1 0 0 1 1-1h1.7M13.5 5.2V3.5a1 1 0 0 0-1-1h-1.7M2.5 10.8v1.7a1 1 0 0 0 1 1h1.7M13.5 10.8v1.7a1 1 0 0 1-1 1h-1.7"/></svg>`))

	// Paragraph 段落图标（区块选择器）
	Paragraph = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round"><path d="M2.5 4h11M2.5 8h11M2.5 12h6.8"/></svg>`))

	// ListBullet 无序列表图标
	ListBullet = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"><circle cx="3.2" cy="4.2" r="1" fill="currentColor" stroke="none"/><circle cx="3.2" cy="8" r="1" fill="currentColor" stroke="none"/><circle cx="3.2" cy="11.8" r="1" fill="currentColor" stroke="none"/><path d="M6.2 4.2h7.3M6.2 8h7.3M6.2 11.8h7.3"/></svg>`))

	// ListOrdered 有序列表图标
	ListOrdered = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M2.6 3.5h1.2v2.4M2.4 9.2c.5-.6 1.6-.5 1.6.3 0 .5-.6.9-1.6 1.6h1.7M6.5 4.2h7M6.5 8h7M6.5 11.8h7"/></svg>`))

	// ListTodo 待办事项图标（圆形对勾）
	ListTodo = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="m5.5 8.1 1.7 1.8 3.4-3.7"/></svg>`))

	// Quote 引用块图标
	Quote = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M3 4.2A1.7 1.7 0 0 1 4.7 2.5h6.6A1.7 1.7 0 0 1 13 4.2v5.4a1.7 1.7 0 0 1-1.7 1.7H6.6L3.6 13.5v-2.2H4.7A1.7 1.7 0 0 1 3 9.6V4.2Z"/><path d="M5.6 5.8h4.8M5.6 8.3h3.2"/></svg>`))

	// Image 图片图标
	Image = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="2.2" y="2.8" width="11.6" height="10.4" rx="1.8"/><circle cx="5.7" cy="6.1" r="1.1"/><path d="m2.8 11.6 3.3-3.1 2.5 2.3 1.9-1.7 2.7 2.5"/></svg>`))

	// Table 表格图标
	Table = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="2.2" y="2.8" width="11.6" height="10.4" rx="1.6"/><path d="M2.2 6.4h11.6M2.2 9.8h11.6M6.5 6.4v6.8M10.5 6.4v6.8"/></svg>`))

	// Divider 水平分隔线图标
	Divider = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M2.5 8h11"/></svg>`))

	// MeetingNotes 会议记录图标
	MeetingNotes = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="4.8" y="4.8" width="8.6" height="8.6" rx="1.6"/><path d="M3.2 10.6h-.3A1.4 1.4 0 0 1 1.5 9.2V3.1a1.4 1.4 0 0 1 1.4-1.4h6.1a1.4 1.4 0 0 1 1.4 1.4v.3"/></svg>`))

	// MathFormula 数学公式图标（Σ）
	MathFormula = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M12.2 3.2H4.2l4.4 4.8-4.4 4.8h8"/></svg>`))

	// MermaidDiagram 流程图图标
	MermaidDiagram = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="5.4" y="2" width="5.2" height="3.2" rx="1"/><rect x="1.8" y="10.8" width="4.8" height="3.2" rx="1"/><rect x="9.4" y="10.8" width="4.8" height="3.2" rx="1"/><path d="M8 5.2v2.6M4.2 10.8V7.8h7.6v3"/></svg>`))

	// DragHandle 六点拖拽排序手柄图标
	DragHandle = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="currentColor" stroke="none"><circle cx="5.8" cy="4" r="1.15"/><circle cx="10.2" cy="4" r="1.15"/><circle cx="5.8" cy="8" r="1.15"/><circle cx="10.2" cy="8" r="1.15"/><circle cx="5.8" cy="12" r="1.15"/><circle cx="10.2" cy="12" r="1.15"/></svg>`))

	// FileText 带文本行的文档图标
	FileText = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M4 2.5h5.2L12.5 5.8V13a.8.8 0 0 1-.8.8H4a.8.8 0 0 1-.8-.8V3.3a.8.8 0 0 1 .8-.8Z"/><path d="M5.6 8.2h4.8M5.6 10.6h3.2"/></svg>`))

	// Tag 属性标签图标（YAML Frontmatter 顶部属性卡片）
	Tag = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 7.7V3.6A1.1 1.1 0 0 1 3.6 2.5h4.1a1.1 1.1 0 0 1 .78.32l4.7 4.7a1.1 1.1 0 0 1 0 1.56l-4.1 4.1a1.1 1.1 0 0 1-1.56 0l-4.7-4.7a1.1 1.1 0 0 1-.32-.78Z"/><circle cx="5.6" cy="5.6" r="1" fill="currentColor" stroke="none"/></svg>`))

	// Link 双向链接 / 反向链接图标
	Link = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M6.7 9.3a3.2 3.2 0 0 0 4.5 0l1.6-1.6a3.2 3.2 0 0 0-4.5-4.5L7.4 4.1"/><path d="M9.3 6.7a3.2 3.2 0 0 0-4.5 0L3.2 8.3a3.2 3.2 0 0 0 4.5 4.5l.9-.9"/></svg>`))

	// AlertNote GitHub Alerts [!NOTE] 信息图标
	AlertNote = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="6"/><path d="M8 7.2v3.6"/><circle cx="8" cy="5" r=".75" fill="currentColor" stroke="none"/></svg>`))

	// AlertTip GitHub Alerts [!TIP] 灯泡提示图标
	AlertTip = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M5.8 11.2c0-1.2-1.8-2-1.8-4.2a4 4 0 1 1 8 0c0 2.2-1.8 3-1.8 4.2"/><path d="M6.2 13.4h3.6M6.6 11.2h2.8"/></svg>`))

	// AlertImportant GitHub Alerts [!IMPORTANT] 重要强调图标
	AlertImportant = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M3 3.5A1.5 1.5 0 0 1 4.5 2h7A1.5 1.5 0 0 1 13 3.5v6.8a1.5 1.5 0 0 1-1.5 1.5H7.2L4.2 14v-2.2h-.2A1 1 0 0 1 3 10.8V3.5Z"/><path d="M8 4.8v3.1"/><circle cx="8" cy="9.7" r=".7" fill="currentColor" stroke="none"/></svg>`))

	// AlertWarning GitHub Alerts [!WARNING] 警告三角图标
	AlertWarning = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M7.15 2.8a1 1 0 0 1 1.7 0l5.1 8.8a1 1 0 0 1-.85 1.5H2.9a1 1 0 0 1-.85-1.5l5.1-8.8Z"/><path d="M8 6.2v2.9"/><circle cx="8" cy="11" r=".7" fill="currentColor" stroke="none"/></svg>`))

	// AlertCaution GitHub Alerts [!CAUTION] 危险八角停牌图标
	AlertCaution = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M5.6 2.2h4.8l3.4 3.4v4.8l-3.4 3.4H5.6l-3.4-3.4V5.6l3.4-3.4Z"/><path d="M8 5.2v3.3"/><circle cx="8" cy="10.6" r=".75" fill="currentColor" stroke="none"/></svg>`))

	// Comment 论文批注/评价气泡图标
	Comment = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.38" stroke-linecap="round" stroke-linejoin="round"><path d="M2.6 3.8A1.6 1.6 0 0 1 4.2 2.2h7.6a1.6 1.6 0 0 1 1.6 1.6v6.2a1.6 1.6 0 0 1-1.6 1.6H6.5L3.3 14v-2.4h-.1a.6.6 0 0 1-.6-.6V3.8Z"/><path d="M5.4 5.7h5.2M5.4 8.2h3.4"/></svg>`))

	// Eye 显示注释图标
	Eye = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.38" stroke-linecap="round" stroke-linejoin="round"><path d="M1.6 8s2.4-4.2 6.4-4.2S14.4 8 14.4 8s-2.4 4.2-6.4 4.2S1.6 8 1.6 8Z"/><circle cx="8" cy="8" r="2"/></svg>`))

	// EyeOff 一键隐藏注释图标
	EyeOff = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.38" stroke-linecap="round" stroke-linejoin="round"><path d="M2.2 2.2l11.6 11.6"/><path d="M6.4 4.1A6.6 6.6 0 0 1 8 3.8c4 0 6.4 4.2 6.4 4.2a11.7 11.7 0 0 1-2.2 2.7"/><path d="M9.7 11.8A6.5 6.5 0 0 1 8 12.2C4 12.2 1.6 8 1.6 8a11.8 11.8 0 0 1 2.7-3"/></svg>`))

	// Trash 删除批注图标
	Trash = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M3 4.5h10M6.2 4.5V3.1a.9.9 0 0 1 .9-.9h1.8a.9.9 0 0 1 .9.9v1.4"/><path d="M4.2 4.5l.6 8.4a1.2 1.2 0 0 0 1.2 1.1h4a1.2 1.2 0 0 0 1.2-1.1l.6-8.4"/></svg>`))

	// Star 收藏/加入阅读架空心星图标
	Star = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round"><path d="m8 2.1 1.75 3.65 4.02.58-2.91 2.83.69 4.01L8 11.28l-3.55 1.89.69-4.01-2.91-2.83 4.02-.58L8 2.1Z"/></svg>`))

	// StarFilled 已加入阅读架实心星图标
	StarFilled = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="currentColor" stroke="currentColor" stroke-width="1.1" stroke-linejoin="round"><path d="m8 2.1 1.75 3.65 4.02.58-2.91 2.83.69 4.01L8 11.28l-3.55 1.89.69-4.01-2.91-2.83 4.02-.58L8 2.1Z"/></svg>`))

	// BookOpen README / 阅读图标
	BookOpen = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 3.6A1.1 1.1 0 0 1 3.6 2.5H6.5A1.5 1.5 0 0 1 8 4v9.5a1.5 1.5 0 0 0-1.5-1.5H2.5V3.6Z"/><path d="M13.5 3.6a1.1 1.1 0 0 0-1.1-1.1H9.5A1.5 1.5 0 0 0 8 4v9.5A1.5 1.5 0 0 1 9.5 12h4V3.6Z"/></svg>`))

	// Workspace 多项目工作区四格图标
	Workspace = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round"><rect x="2.2" y="2.2" width="4.6" height="4.6" rx="1.1"/><rect x="9.2" y="2.2" width="4.6" height="4.6" rx="1.1"/><rect x="2.2" y="9.2" width="4.6" height="4.6" rx="1.1"/><rect x="9.2" y="9.2" width="4.6" height="4.6" rx="1.1"/></svg>`))

	// CollapseAll 全部折叠项目/目录图标
	CollapseAll = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="m4.5 9.8 3.5-3.4 3.5 3.4"/><path d="M3.2 13h9.6"/></svg>`))

	// ExpandAll 全部展开项目/目录图标
	ExpandAll = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="m4.5 6.2 3.5 3.4 3.5-3.4"/><path d="M3.2 3h9.6"/></svg>`))

	// Update 软件更新图标
	Update = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M8 10.5V2.8"/><path d="m4.8 6 3.2-3.2L11.2 6"/><path d="M2.8 11.2v1.3A1.3 1.3 0 0 0 4.1 13.8h7.8a1.3 1.3 0 0 0 1.3-1.3v-1.3"/></svg>`))

	// PDFSelect 选择指针图标
	PDFSelect = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="m3.5 2.5 4.3 11 1.7-4.3 4.3-1.7-10.3-5Z"/></svg>`))

	// PDFHand 抓手平移图标
	PDFHand = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"><path d="M6.2 8V3.6a.9.9 0 1 1 1.8 0V7.5M8 7V2.8a.9.9 0 1 1 1.8 0V7.5M9.8 7.5V3.8a.9.9 0 1 1 1.8 0v4.8M11.6 7.8v-.8a.9.9 0 1 1 1.8 0v2.9a4 4 0 0 1-4 4H7.6a3.4 3.4 0 0 1-2.6-1.2L3.2 10a.9.9 0 0 1 1.3-1.2L6.2 10"/></svg>`))

	// PDFMarkup 文本荧光标记图标
	PDFMarkup = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="m6.2 7.5-3.7 3.7v2.3h2.3l3.7-3.7"/><path d="m13.5 5.2-2.7-2.7-5.3 5.3 2.7 2.7 5.3-5.3Z"/><path d="M9.5 13.5h4"/></svg>`))

	// PDFPen 手写钢笔图标
	PDFPen = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="m8.2 12.6 4.9-4.9-2.8-2.8-4.9 4.9-1.2 4 4-1.2Z"/><path d="m11.5 3.7 1.3-1.3a1.4 1.4 0 0 1 2 2l-1.3 1.3"/></svg>`))

	// PDFEraser 橡皮擦图标
	PDFEraser = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="m5.2 13.5-2.7-2.7a1.3 1.3 0 0 1 0-1.8l5.8-5.8a1.3 1.3 0 0 1 1.8 0l3.4 3.4a1.3 1.3 0 0 1 0 1.8l-5.1 5.1"/><path d="M5.2 13.5h8.3"/><path d="m5 6.8 4.2 4.2"/></svg>`))

	// PDFArea 区域框选批注图标
	PDFArea = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 5.2V3.2a.7.7 0 0 1 .7-.7h2M13.5 5.2V3.2a.7.7 0 0 0-.7-.7h-2M2.5 10.8v2a.7.7 0 0 0 .7.7h2M13.5 10.8v2a.7.7 0 0 1-.7.7h-2"/><rect x="4.8" y="4.8" width="6.4" height="6.4" rx="1" stroke-dasharray="1.8 1.5"/></svg>`))

	// PDFText 自由文本框图标
	PDFText = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M3 4.5V2.8h10v1.7M8 2.8v10.4M5.8 13.2h4.4"/></svg>`))

	// PDFShape 矢量图形（箭头）图标
	PDFShape = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 12.5 12.5 3.5"/><path d="M7 3.5h5.5V9"/></svg>`))

	// PDFPin 便签图钉图标
	PDFPin = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M8 14s4.5-4 4.5-7.7a4.5 4.5 0 1 0-9 0C3.5 10 8 14 8 14Z"/><circle cx="8" cy="6.2" r="1.5"/></svg>`))

	// PDFRotate 顺时针旋转页面图标
	PDFRotate = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M13.2 8a5.2 5.2 0 1 1-1.6-3.7L13.4 6"/><path d="M13.4 2.8V6h-3.2"/></svg>`))

	// PDFZoomOut / PDFZoomIn / PDFFitWidth 缩放与适配宽度图标（Lucide 线性风格）
	PDFZoomOut  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 8h9"/></svg>`))
	PDFZoomIn   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 8h9M8 3.5v9"/></svg>`))
	PDFFitWidth = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 8h11M5 5.5 2.5 8 5 10.5M11 5.5l2.5 2.5-2.5 2.5"/></svg>`))

	// PDFLayoutSingle / PDFLayoutSpread 单页 / 双页布局图标
	PDFLayoutSingle = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="4.2" y="2.5" width="7.6" height="11" rx="1.3"/></svg>`))
	PDFLayoutSpread = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="2.8" width="11" height="10.4" rx="1.4"/><path d="M8 2.8v10.4"/></svg>`))

	// PDFPaperOriginal / PDFPaperSepia / PDFPaperDark 原纸 / 护眼 / 暗夜纸面图标
	PDFPaperOriginal = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="2.7"/><path d="M8 1.8v1.4M8 12.8v1.4M1.8 8h1.4M12.8 8h1.4M3.6 3.6l1 1M11.4 11.4l1 1M3.6 12.4l1-1M11.4 4.6l1-1"/></svg>`))
	PDFPaperSepia    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M8 4.2C6.8 3.2 5 2.9 2.5 3v8.6c2.5-.1 4.3.2 5.5 1.2 1.2-1 3-1.3 5.5-1.2V3C11 2.9 9.2 3.2 8 4.2ZM8 4.2v8.6"/></svg>`))
	PDFPaperDark     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M13 9.3A5.2 5.2 0 0 1 6.7 3a5.2 5.2 0 1 0 6.3 6.3Z"/></svg>`))

	// PDFToolbarSize 调整工具条大小图标
	PDFToolbarSize = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M10 2.5h3.5V6M6 13.5H2.5V10M13.5 2.5 9.5 6.5M2.5 13.5l4-4"/></svg>`))

	// PDFUndo 撤销图标
	PDFUndo = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M5.5 9.2 2.8 6.5l2.7-2.7"/><path d="M2.8 6.5h6.7a3.5 3.5 0 1 1 0 7H7.2"/></svg>`))

	// PDFRedo 重做图标
	PDFRedo = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="m10.5 9.2 2.7-2.7-2.7-2.7"/><path d="M13.2 6.5H6.5a3.5 3.5 0 1 0 0 7h2.3"/></svg>`))

	// PDFSave 导出/保存 PDF 图标
	PDFSave = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M13.5 10.2v2.1a1.2 1.2 0 0 1-1.2 1.2H3.7a1.2 1.2 0 0 1-1.2-1.2v-2.1"/><path d="M8 2.6v7.4"/><path d="m5.2 7.3 2.8 2.8 2.8-2.8"/></svg>`))

	// ResizeCorner 右下角拖拽调整大小手柄图标
	ResizeCorner = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round"><path d="M13.2 7.2 7.2 13.2M13.2 11.2 11.2 13.2"/></svg>`))

	// TextUnderline / TextWavy / TextStrike / QuoteToNote 划选批注提示条线性图标
	TextUnderline = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 3v4.5a3.5 3.5 0 0 0 7 0V3"/><path d="M3 13.2h10"/></svg>`))
	TextWavy      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 2.8v4.2a3.5 3.5 0 0 0 7 0V2.8"/><path d="M2.5 12.6c1-.9 1.9-.9 2.8 0s1.8.9 2.7 0 1.8-.9 2.7 0 1.8.9 2.8 0"/></svg>`))
	TextStrike    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4.8c-.4-1.1-1.5-1.8-3-1.8-1.7 0-2.9.9-2.9 2.2 0 .9.5 1.5 1.4 1.9"/><path d="M5 11.2c.4 1.1 1.6 1.8 3.1 1.8 1.8 0 3-.9 3-2.3 0-.8-.4-1.4-1.1-1.8"/><path d="M2.5 8h11"/></svg>`))
	QuoteToNote   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M3 3.5v9"/><path d="M5.8 4.8h6.7M5.8 8h4.4M5.8 11.2h2.8"/><path d="m11.5 9.2 2.2 2.2-2.2 2.2"/><path d="M10 11.4h3.7"/></svg>`))

	ArrowUp        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M8 13V3.2"/><path d="M4.2 7 8 3.2 11.8 7"/></svg>`))
	ArrowDown      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M8 3v9.8"/><path d="M4.2 9 8 12.8 11.8 9"/></svg>`))
	CornerDownLeft = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M12.8 3.5v4a2 2 0 0 1-2 2H3.6"/><path d="M6.4 6.7 3.6 9.5l2.8 2.8"/></svg>`))
	CloseCircle    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.55" stroke-linecap="round"><circle cx="8" cy="8" r="6.1" fill="currentColor" opacity="0.20" stroke="none"/><path d="m5.8 5.8 4.4 4.4M10.2 5.8l-4.4 4.4"/></svg>`))
	Palette        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.2a5.8 5.8 0 1 0 0 11.6c.8 0 1.4-.6 1.4-1.3 0-.4-.1-.7-.4-1-.3-.3-.4-.6-.4-1 0-.7.6-1.3 1.3-1.3h1.5a2.4 2.4 0 0 0 2.4-2.4A4.6 4.6 0 0 0 8 2.2Z"/><circle cx="5.2" cy="7.2" r=".75" fill="currentColor" stroke="none"/><circle cx="7.4" cy="4.9" r=".75" fill="currentColor" stroke="none"/><circle cx="10.4" cy="5.6" r=".75" fill="currentColor" stroke="none"/></svg>`))
	Globe          = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.8"/><ellipse cx="8" cy="8" rx="2.6" ry="5.8"/><path d="M2.4 8h11.2"/></svg>`))
	TypeFont       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M3.2 4.4V3h9.6v1.4M8 3v10M5.7 13h4.6"/></svg>`))
	TextColor      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round"><path stroke-width="1.5" d="M3.8 10.7 8 1.6l4.2 9.1M5.2 7.7h5.6"/><path stroke-width="2.3" d="M2 14h12"/></svg>`))
	ShieldCheck    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.38" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.2 3 4.3v3.5c0 3.1 2.1 5.3 5 6 2.9-.7 5-2.9 5-6V4.3L8 2.2Z"/><path d="m5.7 8.1 1.6 1.6 3.1-3.3"/></svg>`))
	TextBold       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><path d="M4.2 3h4.2a2.4 2.4 0 0 1 0 4.8H4.2V3Z"/><path d="M4.2 7.8h4.8a2.6 2.6 0 0 1 0 5.2H4.2V7.8Z"/></svg>`))
	TextItalic     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M9.8 3H6.2M9.8 13H6.2M8.8 3 7.2 13"/></svg>`))

	QuietFolder     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2 4.4A1.4 1.4 0 0 1 3.4 3h2.85c.4 0 .77.18 1.02.49l.71.88c.25.31.62.49 1.02.49h3.6A1.4 1.4 0 0 1 14 6.26v5.34A1.4 1.4 0 0 1 12.6 13H3.4A1.4 1.4 0 0 1 2 11.6V4.4Z"/></svg>`))
	QuietFolderOpen = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2 4.4A1.4 1.4 0 0 1 3.4 3h2.7c.4 0 .77.18 1.02.49l.68.84c.25.31.62.49 1.02.49H12.4A1.3 1.3 0 0 1 13.7 6.1v.9H4.2a1.2 1.2 0 0 0-1.15.86L2 11.5V4.4Z"/><path d="M2.3 12.3a1 1 0 0 0 .96.72h9.45a1 1 0 0 0 .97-.75l.96-3.95a.9.9 0 0 0-.88-1.12H4.2a1 1 0 0 0-.96.73L2.3 12.3Z"/></svg>`))
	QuietMarkdown   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M3.4 2.2h6.1L12.8 5.5v7.9a.9.9 0 0 1-.9.9H3.4a.9.9 0 0 1-.9-.9V3.1a.9.9 0 0 1 .9-.9Z"/><path d="M9.3 2.3v3.3h3.3"/><path d="M4.5 11.2V7.6l1.45 1.85L7.4 7.6v3.6" stroke-width="1.2"/><path d="M8.7 11.2V7.6h1a1.3 1.3 0 0 1 1.3 1.3v1a1.3 1.3 0 0 1-1.3 1.3h-1Z" stroke-width="1.2"/></svg>`))
	QuietDoc        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M3.4 2.2h6.1L12.8 5.5v7.9a.9.9 0 0 1-.9.9H3.4a.9.9 0 0 1-.9-.9V3.1a.9.9 0 0 1 .9-.9Z"/><path d="M9.3 2.3v3.3h3.3"/><path d="M5 7.4h5.6M5 9.6h5.6M5 11.8h3.6"/></svg>`))
	QuietPDF        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M3.4 2.2h6.1L12.8 5.5v7.9a.9.9 0 0 1-.9.9H3.4a.9.9 0 0 1-.9-.9V3.1a.9.9 0 0 1 .9-.9Z"/><path d="M9.3 2.3v3.3h3.3"/><path d="M5 7.8h6M5 10.2h4.2"/><path d="M4.8 4.4h2.4" stroke-width="1.5"/></svg>`))

	Sparkles  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M7.2 2.2 8.5 6.1l3.9 1.3-3.9 1.3-1.3 3.9-1.3-3.9-3.9-1.3 3.9-1.3 1.3-3.9Z"/><path d="M12.6 2v2.4M11.4 3.2h2.4M12.8 11.2v2M11.8 12.2h2"/></svg>`))
	Translate = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M2.2 4.2h6.8M5.6 2.5v1.7M7.2 4.2c-.6 2.4-2.1 4.4-4.4 5.8M3.9 6.6c.9 1.4 2.1 2.5 3.6 3.3"/><path d="m8.6 13.4 2.5-6.6 2.5 6.6M9.5 11.2h3.2"/></svg>`))
	Stop      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="currentColor" stroke="none"><rect x="4" y="4" width="8" height="8" rx="1.6"/></svg>`))
)
