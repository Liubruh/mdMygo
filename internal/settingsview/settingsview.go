// Package settingsview 实现独立的可视化设置画面（Ctrl+, 或点击底栏齿轮按钮呼出），
// 采用灵动大圆弧设计语言，提供：
//   - 外观、多款内置主题 + 导入/扫描 VS Code 主题 (.json) + VS Code 图标主题 + 液态玻璃开关 + 纸张宽度滑块；
//   - 字体与排版（正文字号、UI 字号、行高、本机系统字体搜索与本地字体热导入）；
//   - 编辑器与功能模块、系统右键集成、模块健康状态与一键恢复。
package settingsview

import (
	"fmt"
	"math"
	"net/url"
	"strings"

	"github.com/Liubruh/mdMygo/internal/assets"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/plugins"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/updater"
	"github.com/Liubruh/mdMygo/internal/version"

	"github.com/egoist/mygo/ui"
)

// Tab 表示可视化设置画面的左侧导航分类。
type Tab int

const (
	TabAppearance Tab = iota
	TabTypography
	TabEditor
	TabAI
	TabPlugins
	TabSystem
	TabHealth
)

// State 保存可视化设置画面的打开状态与临时筛选词。
type State struct {
	Open              bool
	ActiveTab         Tab
	FontSearch        string
	FallbackInput     string       // 手动输入追加的回退字体族名称
	FontTarget        int          // 0=正文字体, 1=UI界面字体
	HoveredFont       string       // 字体列表中当前鼠标悬停的字体族（用于实时预览样例）
	FontList          ui.ListState // 虚拟滚动字体列表状态（避免 500+ 字体一次性建节点掉帧）
	aiShowAPIKey      bool
	aiDraftInit       bool
	aiDraftBaseURL    string
	aiDraftAPIKey     string
	aiDraftModel      string
	aiDraftSysPrompt  string
	aiLastSeenBaseURL string
	aiLastSeenAPIKey  string
	aiLastSeenModel   string
	aiLastSeenSys     string

	lastTab Tab
	tabDir  float32
}

type svNavMatchKey struct{}

// New 创建可视化设置画面状态。
func New() *State {
	return &State{ActiveTab: TabAppearance}
}

// Toggle 切换设置画面显示状态。
func (s *State) Toggle() {
	s.Open = !s.Open
}

// OpenTab 打开设置画面并切换到指定分类。
func (s *State) OpenTab(tab Tab) {
	s.ActiveTab = tab
	s.Open = true
}

// Close 关闭设置画面。
func (s *State) Close() {
	s.Open = false
	s.HoveredFont = ""
}

// Props 传入渲染设置画面所需的配置、健康状态、插件列表与业务回调，保持与主窗口解耦。
type Props struct {
	Config               config.Config
	SettingsPath         string
	PluginsDir           string
	Plugins              []plugins.Plugin
	PluginsLoading       bool
	ContextMenuInstalled bool
	Health               []safeguard.ModuleHealth
	UpdateSnapshot       updater.Snapshot
	AITesting            bool
	AIStatusMessage      string
	AIStatusOK           bool
	AIDiscoveredModels   []string

	OnUpdateConfig          func(func(*config.Config))
	OnUpdateConfigLive      func(func(*config.Config)) // 高频变更（滑块拖动）：仅改内存，防抖落盘
	OnResetConfig           func()
	OnOpenSettingsJSON      func()
	OnCheckUpdates          func()
	OnInstallUpdate         func()
	OnCancelUpdate          func()
	OnOpenUpdateDialog      func()
	OnOpenReleasesPage      func()
	OnImportLocalFont       func()
	OnImportVSCodeTheme     func()
	OnScanVSCodeThemes      func()
	OnImportIconTheme       func()
	OnResetIconTheme        func()
	OnInstallContextMenu    func()
	OnRemoveContextMenu     func()
	OnClearRecents          func()
	OnResetModule           func(name string)
	OnResetAllModules       func()
	OnSelectFont            func(family string, isUI bool)
	OnReloadPlugins         func()
	OnOpenPluginsDir        func()
	OnInstallStarterPlugins func()
	OnTogglePlugin          func(id string, enabled bool)
	OnRunPluginCommand      func(pluginID, cmdID, title string)
	OnSetPluginSetting      func(pluginID, key, value string)
	OnTestAIConnection      func()
	OnRequestUI             func()
}

// View 渲染独立的可视化设置弹窗（大圆弧卡片 + 胶囊导航）。
func (s *State) View(c *ui.Context, p Props) {
	if !s.Open {
		return
	}
	if s.ActiveTab > s.lastTab {
		s.tabDir = 1
	} else if s.ActiveTab < s.lastTab {
		s.tabDir = -1
	}
	if s.tabDir == 0 {
		s.tabDir = 1
	}
	s.lastTab = s.ActiveTab
	dir := s.tabDir

	l := i18n.Resolve(string(p.Config.Language))
	t := c.Theme()
	uiSize := t.FontSize
	if uiSize < 11 {
		uiSize = 13
	}
	ts := fonts.UITypeScale(uiSize)

	shadowColor := ui.RGBA(15, 23, 42, 0.22)
	backdropBg := ui.RGBA(15, 23, 42, 0.22)
	if t.Dark {
		shadowColor = ui.RGBA(0, 0, 0, 0.62)
		backdropBg = ui.RGBA(0, 0, 0, 0.45)
	}

	_, _ = uianim.Dialog(c, "sv-dialog", &s.Open, backdropBg, uianim.Backdrop(), uianim.ModalPop(), func(modal, panel ui.Element) {
		if panel.OverlayShortcut(ui.Cmd, ui.KeyComma) || (ui.Cmd != ui.Ctrl && panel.OverlayShortcut(ui.Ctrl, ui.KeyComma)) {
			s.Close()
			return
		}

		modal.Padding(24)
		panel.WidthPercent(92).HeightPercent(90).MaxWidth(1160).MaxHeight(860).Radius(16).Background(t.Background).
			Border(1, t.Border).Shadow(0, 18, 48, 0, shadowColor).Clip()

		// 顶部标题栏
		ui.Row(c).FillWidth().Height(54).Padding(0, 22).Gap(10).AlignItems(ui.Center).
			Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			if src := assets.AppIconSource(); src != nil {
				ui.Image(c.Key("sv-app-icon"), src).Size(22, 22).Radius(5)
			} else {
				ui.Icon(c, icons.Settings).FontSize(uiSize + 3).TextColor(t.Accent)
			}
			ui.Text(c, l.T("mdMygo 设置", "mdMygo Settings")).FontSize(ts.Title).Bold().TextColor(t.Text)
			curVer := strings.TrimSpace(p.UpdateSnapshot.CurrentVersion)
			if curVer == "" {
				curVer = version.Display()
			}
			ui.Text(c, curVer).FontSize(ts.Micro).FontFeatures("tnum").Bold().Padding(2, 8).Radius(999).
				Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
			ui.Text(c, l.T("所有更改实时热生效并写入 settings.json", "All changes apply live and save to settings.json")).FontSize(ts.Caption).TextColor(t.TextMuted).Grow(1)

			closeBtn := ui.Button(c.Key("sv-close"), "").Label(l.T("关闭设置", "Close Settings")).Padding(5, 7).Radius(8).
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
				ui.Icon(c, icons.Close).FontSize(uiSize + 1)
			})
			if closeBtn.Clicked() {
				s.Close()
			}
		})

		// 主体两栏：左导航 + 右内容
		ui.Row(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).Width(204).FillHeight().Padding(14, 12).
				Background(t.Surface).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Children(func() {
				navItems := []struct {
					tab   Tab
					label string
				}{
					{TabAppearance, l.T("外观与主题", "Appearance")},
					{TabTypography, l.T("字体与排版", "Typography")},
					{TabEditor, l.T("编辑器与功能", "Editor & Features")},
					{TabAI, l.T("AI 助手", "AI Assistant")},
					{TabPlugins, l.T("插件扩展", "Plugins")},
					{TabSystem, l.T("系统与文件", "System & Files")},
					{TabHealth, l.T("模块健康", "Module Health")},
				}
				navRowH := max(float32(36), uiSize*2.7)
				ui.Box(c.Key("sv-nav-list")).FillWidth().Children(func() {
					ui.Column(c.Key("sv-nav-pill-layer")).Absolute().Fill().Gap(5).ZIndex(-1).PassThrough().Children(func() {
						for _, item := range navItems {
							ui.Box(c.Key(fmt.Sprintf("sv-nav-slot-%d", item.tab))).FillWidth().Height(navRowH).PassThrough().Children(func() {
								if s.ActiveTab == item.tab {
									ui.Box(c.Key(fmt.Sprintf("sv-nav-pill-%d", item.tab))).Fill().Radius(10).
										Background(t.Accent.Alpha(0.13)).PassThrough().
										Transition(uianim.SlidingPill(svNavMatchKey{}))
								}
							})
						}
					})
					ui.Column(c.Key("sv-nav-items")).FillWidth().Gap(5).ZIndex(1).Children(func() {
						for _, item := range navItems {
							active := s.ActiveTab == item.tab
							row := ui.Row(c.Key(fmt.Sprintf("sv-nav-%d", item.tab))).FillWidth().Height(navRowH).
								Padding(0, 14).Radius(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).
								Background(ui.Transparent).Transition(uianim.ColorFade())
							if !active && row.Hovered() {
								row.Background(t.Border.Alpha(0.24))
							}
							row.Children(func() {
								txt := ui.Text(c, item.label).FontSize(ts.Body).Grow(1)
								if active {
									txt.Bold().TextColor(t.Accent)
								} else {
									txt.TextColor(t.Text.Alpha(0.88))
								}
								if item.tab == TabSystem && hasVisibleUpdate(p) {
									ui.Box(c).Size(7, 7).Radius(4).Background(t.Accent)
								}
							})
							if row.Clicked() {
								if s.ActiveTab != item.tab {
									s.HoveredFont = ""
								}
								s.ActiveTab = item.tab
							}
						}
					})
				})
			})

			ui.Box(c.Key("sv-tab-stage")).Grow(1).FillHeight().Clip().
				ChildExit(uianim.TabSlideYExit(dir)).Children(func() {
				ui.Column(c.Key(fmt.Sprintf("sv-pane-%d", s.ActiveTab))).Absolute().Fill().
					Transition(uianim.TabSlideY(dir)).Children(func() {
					if s.ActiveTab != TabTypography {
						s.HoveredFont = ""
					} else {
						// 固定置顶实时字体演示样例卡片：无论调节字号/行高还是向下滚动浏览系统字体列表，始终常驻可视区顶部实时预览
						s.renderTypographyPreviewPinned(c, p, l, uiSize)
					}
					ui.Scroll(c.Key(fmt.Sprintf("sv-content-scroll-%d", s.ActiveTab))).Grow(1).FillWidth().Padding(20, 28).Children(func() {
						ui.Column(c).FillWidth().Gap(20).Children(func() {
							switch s.ActiveTab {
							case TabAppearance:
								s.renderAppearance(c, p, l, uiSize)
							case TabTypography:
								s.renderTypography(c, p, l, uiSize)
							case TabEditor:
								s.renderEditor(c, p, l, uiSize)
							case TabAI:
								s.renderAI(c, p, l, uiSize)
							case TabPlugins:
								s.renderPlugins(c, p, l, uiSize)
							case TabSystem:
								s.renderSystem(c, p, l, uiSize)
							case TabHealth:
								s.renderHealth(c, p, l, uiSize)
							}
						})
					})
				})
			})
		})
	})
}

func (s *State) renderAppearance(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	t := c.Theme()
	cfg := p.Config
	sectionTitle(c, l.T("外观与主题", "Appearance & Themes"), l.T("界面语言、内置精选配色、VS Code 主题/文件图标导入、顶部液态玻璃高斯模糊与滑块纸宽", "Interface language, built-in themes, VS Code themes/icons, liquid glass blur, and paper width"), fs)

	// 0. 界面语言切换（简体中文 / English）
	isEN := i18n.Normalize(string(cfg.Language)) == i18n.EN
	settingRow(c, l.T("界面语言", "Language"), l.T("切换界面显示语言（简体中文 / English），更改实时生效", "Switch interface display language (English / 简体中文), takes effect immediately"), fs, func() {
		segmentedButtons(c, "sv-lang", fs, []segOption{
			{
				label:  "简体中文",
				active: !isEN,
				onClick: func() {
					updateCfg(p, func(x *config.Config) { x.Language = config.LangZH })
				},
			},
			{
				label:  "English",
				active: isEN,
				onClick: func() {
					updateCfg(p, func(x *config.Config) { x.Language = config.LangEN })
				},
			},
		})
	})

	// 1. 主题画廊（内置 7 款 + 跟随系统 + 已导入的 VS Code 主题）
	ui.Column(c).FillWidth().Gap(10).Padding(12).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, l.T("配色主题", "Color Theme")).FontSize(fs + 0.5).Bold().Grow(1)
			if ui.Button(c.Key("sv-scan-vsc-th"), l.T("扫描本机 VS Code 主题", "Scan Local VS Code Themes")).FontSize(fs-1).
				Padding(4, 10).Radius(8).Clicked() && p.OnScanVSCodeThemes != nil {
				p.OnScanVSCodeThemes()
			}
			if ui.PrimaryButton(c.Key("sv-imp-vsc-th"), l.T("导入 VS Code 主题…", "Import VS Code Theme…")).FontSize(fs-1).
				Padding(4, 11).Radius(8).Clicked() && p.OnImportVSCodeTheme != nil {
				p.OnImportVSCodeTheme()
			}
		})

		themes.EnsureAllCustomThemesLoadedAsync(p.OnRequestUI)
		allSpecs := themes.AllSpecs()
		lightSpec := themes.Resolve("light", false)
		darkSpec := themes.Resolve("dark", true)

		ui.Row(c).FillWidth().Wrap().Gap(10).Children(func() {
			// 跟随系统：双半幅明暗微缩窗口骨架预览卡片
			sysActive := cfg.Theme == config.ThemeSystem
			sysCard := ui.Column(c.Key("sv-th-system")).Width(138).Padding(6).Gap(6).Radius(10).
				Background(t.Background).Border(1, t.Border).Transition(uianim.ColorFade())
			if sysActive {
				sysCard.Border(1.6, t.Accent).Background(t.Accent.Alpha(0.08))
			}
			sysCard.Children(func() {
				ui.Row(c).FillWidth().Height(52).Radius(6).Border(1, t.Border).Clip().Children(func() {
					// 左半亮色骨架
					ui.Column(c).Grow(1).FillHeight().Background(lightSpec.Background).Padding(5).Gap(3).Children(func() {
						ui.Box(c).Width(28).Height(4).Radius(2).Background(lightSpec.Text.Alpha(0.75))
						ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(lightSpec.TextMuted.Alpha(0.45))
						ui.Box(c).FillWidth().Height(12).Radius(3).Background(lightSpec.CodeBg).Border(0.5, lightSpec.CodeBorder)
					})
					// 右半暗色骨架
					ui.Column(c).Grow(1).FillHeight().Background(darkSpec.Background).Padding(5).Gap(3).Children(func() {
						ui.Box(c).Width(28).Height(4).Radius(2).Background(darkSpec.Accent)
						ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(darkSpec.TextMuted.Alpha(0.5))
						ui.Box(c).FillWidth().Height(12).Radius(3).Background(darkSpec.CodeBg).Border(0.5, darkSpec.CodeBorder)
					})
				})
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
					ui.Text(c, l.T("跟随系统", "Follow System")).FontSize(fs - 1).Bold().SingleLine().Grow(1)
					if sysActive {
						ui.Icon(c, icons.Check).FontSize(fs - 1).TextColor(t.Accent)
					}
				})
			})
			if sysCard.Clicked() {
				updateCfg(p, func(x *config.Config) { x.Theme = config.ThemeSystem })
			}

			for _, sp := range allSpecs {
				spec := sp
				active := string(cfg.Theme) == spec.ID
				card := ui.Column(c.Key("sv-th-"+spec.ID)).Width(138).Padding(6).Gap(6).Radius(10).
					Background(t.Background).Border(1, t.Border).Tooltip(spec.Desc).Transition(uianim.ColorFade())
				if active {
					card.Border(1.6, t.Accent).Background(t.Accent.Alpha(0.08))
				}
				headCol := spec.HeadingColor
				if headCol.A == 0 {
					headCol = spec.Text
				}
				quoteCol := spec.QuoteBorder
				if quoteCol.A == 0 {
					quoteCol = spec.Accent.Alpha(0.65)
				}
				card.Children(func() {
					// 微缩窗口骨架预览图（左侧边栏 + 纸张正文标题/引用条 + 代码块语法强调条）
					ui.Row(c).FillWidth().Height(52).Radius(6).Background(spec.CanvasBg).
						Border(1, spec.Border).Padding(3).Gap(3).Clip().Children(func() {
						// 微缩侧边栏
						ui.Column(c).Width(30).FillHeight().Radius(4).Background(spec.Surface).
							Border(0.5, spec.Border).Padding(4, 3).Gap(3).Children(func() {
							ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(spec.Accent)
							ui.Box(c).Width(16).Height(2.5).Radius(1).Background(spec.TextMuted.Alpha(0.55))
							ui.Box(c).Width(20).Height(2.5).Radius(1).Background(spec.TextMuted.Alpha(0.4))
							ui.Box(c).Width(14).Height(2.5).Radius(1).Background(spec.TextMuted.Alpha(0.35))
						})
						// 微缩正文纸面与代码卡片
						ui.Column(c).Grow(1).FillHeight().Radius(4).Background(spec.Background).
							Border(0.5, spec.Border).Padding(5, 6).Gap(3).Children(func() {
							ui.Box(c).Width(42).Height(4).Radius(2).Background(headCol.Alpha(0.88))
							ui.Row(c).FillWidth().Gap(3).AlignItems(ui.Center).Children(func() {
								ui.Box(c).Width(2.5).Height(5).Radius(1).Background(quoteCol)
								ui.Box(c).Grow(1).Height(2.5).Radius(1).Background(spec.TextMuted.Alpha(0.45))
							})
							ui.Row(c).FillWidth().Height(14).Radius(3).Background(spec.CodeBg).
								Border(0.5, spec.CodeBorder).Padding(3, 4).Gap(3).AlignItems(ui.Center).Children(func() {
								ui.Box(c).Width(14).Height(3).Radius(1.5).Background(spec.TokKeyword)
								ui.Box(c).Width(20).Height(3).Radius(1.5).Background(spec.TokString)
								ui.Box(c).Width(12).Height(3).Radius(1.5).Background(spec.Accent)
							})
						})
					})
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
						txt := ui.Text(c, spec.Name).FontSize(fs - 1).Bold().SingleLine().Grow(1)
						if active {
							txt.TextColor(t.Accent)
							ui.Icon(c, icons.Check).FontSize(fs - 1).TextColor(t.Accent)
						}
					})
				})
				if card.Clicked() {
					id := spec.ID
					updateCfg(p, func(x *config.Config) { x.Theme = config.ThemeMode(id) })
				}
			}
		})
	})

	// 1.5 纸张与文字明暗模式 + 文件图标明暗模式 + PDF 纸面护眼模式
	paperTone := cfg.PaperTone
	if paperTone == "" {
		paperTone = "auto"
	}
	settingRow(c, l.T("纸张与文字主题", "Paper & Text Mode"), l.T("在保留配色主题强调色的同时，独立切换纸张与正文墨水的亮色 / 暖纸 / 暗色模式", "Independently switch paper and text between Light, Sepia, and Dark while keeping your theme accent"), fs, func() {
		segmentedButtons(c, "sv-paper-tone", fs, []segOption{
			{label: l.T("跟随主题", "Auto"), active: paperTone == "auto", onClick: func() { updateCfg(p, func(x *config.Config) { x.PaperTone = "auto" }) }},
			{label: l.T("亮色", "Light"), active: paperTone == "light", onClick: func() { updateCfg(p, func(x *config.Config) { x.PaperTone = "light" }) }},
			{label: l.T("暖纸", "Sepia"), active: paperTone == "sepia", onClick: func() { updateCfg(p, func(x *config.Config) { x.PaperTone = "sepia" }) }},
			{label: l.T("暗色", "Dark"), active: paperTone == "dark", onClick: func() { updateCfg(p, func(x *config.Config) { x.PaperTone = "dark" }) }},
		})
	})

	iconTone := cfg.IconTone
	if iconTone == "" {
		iconTone = "auto"
	}
	settingRow(c, l.T("图标明暗主题", "Icon Theme Tone"), l.T("独立控制文件树、标签页与 VS Code 图标包使用亮色或暗色图标配色", "Independently select light or dark styling for file/folder icons and VS Code icon packs"), fs, func() {
		segmentedButtons(c, "sv-icon-tone", fs, []segOption{
			{label: l.T("跟随主题", "Auto"), active: iconTone == "auto", onClick: func() { updateCfg(p, func(x *config.Config) { x.IconTone = "auto" }) }},
			{label: l.T("亮色图标", "Light"), active: iconTone == "light", onClick: func() { updateCfg(p, func(x *config.Config) { x.IconTone = "light" }) }},
			{label: l.T("暗色图标", "Dark"), active: iconTone == "dark", onClick: func() { updateCfg(p, func(x *config.Config) { x.IconTone = "dark" }) }},
		})
	})

	pdfFilter := cfg.PDFPaperFilter
	if pdfFilter == "" {
		pdfFilter = "original"
	}
	settingRow(c, l.T("PDF 纸面护眼模式", "PDF Paper Mode"), l.T("独立控制 PDF 阅读器纸面底色（原纸 / 护眼暖纸 / 暗夜纸）", "Independently choose PDF paper filter (Original / Sepia / Dark)"), fs, func() {
		segmentedButtons(c, "sv-pdf-paper", fs, []segOption{
			{label: l.T("原纸", "Original"), active: pdfFilter == "original", onClick: func() { updateCfg(p, func(x *config.Config) { x.PDFPaperFilter = "original" }) }},
			{label: l.T("护眼暖纸", "Sepia"), active: pdfFilter == "sepia", onClick: func() { updateCfg(p, func(x *config.Config) { x.PDFPaperFilter = "sepia" }) }},
			{label: l.T("暗夜纸", "Dark"), active: pdfFilter == "dark-paper", onClick: func() { updateCfg(p, func(x *config.Config) { x.PDFPaperFilter = "dark-paper" }) }},
		})
	})

	// 2. VS Code 文件图标主题导入
	settingRow(c, l.T("VS Code 文件图标主题", "VS Code File Icon Theme"), l.Tf("当前：%s（支持导入 VS Code icon-theme.json）", "Active: %s (supports importing VS Code icon-theme.json)", themes.ActiveIconThemeName()), fs, func() {
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c.Key("sv-imp-icons"), l.T("导入图标 JSON…", "Import Icon JSON…")).FontSize(fs-0.5).Padding(5, 11).Radius(8).Clicked() && p.OnImportIconTheme != nil {
				p.OnImportIconTheme()
			}
			if cfg.IconTheme != "" && cfg.IconTheme != "builtin" {
				if ui.Button(c.Key("sv-rst-icons"), l.T("恢复内置", "Reset Built-in")).FontSize(fs-0.5).Padding(5, 10).Radius(8).Clicked() && p.OnResetIconTheme != nil {
					p.OnResetIconTheme()
				}
			}
		})
	})

	// 3. 顶部液态玻璃 / 渐进高斯模糊效果开关
	glassOn := cfg.GlassEffect
	settingRow(c, l.T("顶部液态玻璃与高斯模糊", "Top Liquid Glass & Blur"), l.T("滚动文章至顶部边缘时呈现 macOS 风格渐进高斯模糊与液态玻璃过渡", "Render macOS-style progressive blur and liquid glass fade at the top scroll edge"), fs, func() {
		if ui.Switch(c.Key("sv-sw-glass"), &glassOn).Changed() {
			v := glassOn
			updateCfg(p, func(x *config.Config) { x.GlassEffect = v })
		}
	})

	// 3.5 界面过渡动效开关
	uiAnimOn := cfg.UIAnimations
	settingRow(c, l.T("界面过渡动画", "UI Animations"), l.T("为侧边栏切换、设置弹窗、浮层与抽屉提供平滑 GPU 过渡动效", "Enable smooth GPU transitions for sidebar tabs, settings modal, popovers, and drawers"), fs, func() {
		if ui.Switch(c.Key("sv-sw-uianim"), &uiAnimOn).Changed() {
			v := uiAnimOn
			updateCfg(p, func(x *config.Config) { x.UIAnimations = v })
		}
	})

	// 4. 正文纸张宽度：铺满全宽开关 + 连续滑块进度条（480 ~ 1600 px）
	fullWidth := cfg.ContentMaxWidth == 0
	sliderVal := float64(cfg.ContentMaxWidth)
	if sliderVal < 480 {
		sliderVal = float64(config.Default().ContentMaxWidth)
	}
	ui.Column(c).FillWidth().Padding(4, 0).Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, l.T("正文纸张宽度", "Paper Max Width")).FontSize(fonts.UITypeScale(fs).Body).Bold().TextColor(t.Text)
				desc := l.T("拖动下方滑块自由拉伸居中写作栏宽度（480 ~ 1600 px）", "Drag the slider below to adjust centered paper width (480 ~ 1600 px)")
				if fullWidth {
					desc = l.T("当前已开启铺满全宽，关闭右侧开关即可用滑块自由拉伸宽度", "Full width is enabled. Turn off the switch to adjust width with the slider")
				}
				ui.Text(c, desc).FontSize(fonts.UITypeScale(fs).Caption).TextColor(t.TextMuted)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, l.T("铺满全宽", "Full Width")).FontSize(fonts.UITypeScale(fs).Caption).TextColor(t.TextMuted)
				if ui.Switch(c.Key("sv-sw-fullwidth"), &fullWidth).Changed() {
					fw := fullWidth
					updateCfg(p, func(x *config.Config) {
						if fw {
							x.ContentMaxWidth = 0
						} else {
							x.ContentMaxWidth = config.Default().ContentMaxWidth
						}
					})
				}
			})
		})

		if !fullWidth {
			ui.Row(c.Key("sv-width-slider-wrap")).FillWidth().Gap(10).AlignItems(ui.Center).
				Clip().Transition(uianim.Collapse()).Children(func() {
				ui.Text(c, "480").FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").TextColor(t.TextMuted)
				if ui.Slider(c.Key("sv-width-slider"), &sliderVal, 480, 1600).Grow(1).Changed() {
					snapped := int(math.Round(sliderVal/10.0)) * 10
					updateCfgLive(p, func(x *config.Config) { x.ContentMaxWidth = snapped })
				}
				ui.Text(c, "1600").FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").TextColor(t.TextMuted)
				ui.Text(c, fmt.Sprintf("%d px", cfg.ContentMaxWidth)).FontSize(fonts.UITypeScale(fs).Body).FontFeatures("tnum").Bold().
					TextColor(t.Accent).Width(62).TextAlign(ui.End)
			})
		}
	})

	showSidebar := cfg.ShowSidebar
	settingRow(c, l.T("显示左侧边栏", "Show Left Sidebar"), l.T("包含大纲目录与工作区文件树（快捷键 Ctrl+Shift+L）", "Includes document outline, workspace file tree, and search (Ctrl+Shift+L)"), fs, func() {
		if ui.Switch(c.Key("sv-sw-sidebar"), &showSidebar).Changed() {
			val := showSidebar
			updateCfg(p, func(x *config.Config) { x.ShowSidebar = val })
		}
	})

	showStatus := cfg.ShowStatusBar
	settingRow(c, l.T("显示底部状态栏", "Show Bottom Status Bar"), l.T("底角极简侧边栏、源码与批注开关图标", "Minimal bottom-corner icons for sidebar, source view, and annotations"), fs, func() {
		if ui.Switch(c.Key("sv-sw-status"), &showStatus).Changed() {
			val := showStatus
			updateCfg(p, func(x *config.Config) { x.ShowStatusBar = val })
		}
	})
}

// renderTypographyPreviewPinned 在「字体与排版」页签顶部常驻显示实时字体与排版演示样例（不随下方列表滚动而消失）。
func (s *State) renderTypographyPreviewPinned(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	t := c.Theme()
	cfg := p.Config

	activeFam := cfg.FontFamily
	activeFallbacks := cfg.FontFallbacks
	previewSize := float32(cfg.FontSize)
	previewLH := cfg.LineHeight
	targetTag := l.T("正文排版", "Editor Body")
	if s.FontTarget == 1 {
		activeFam = cfg.UIFontFamily
		activeFallbacks = cfg.UIFontFallbacks
		previewSize = float32(cfg.UIFontSize)
		previewLH = 1.48
		targetTag = l.T("UI 界面", "UI Interface")
	}
	if previewSize < 11 {
		previewSize = 14
	}
	if previewLH < 1.2 {
		previewLH = 1.65
	}
	previewFam := strings.TrimSpace(activeFam)
	isHoverPreview := false
	if strings.TrimSpace(s.HoveredFont) != "" {
		previewFam = strings.TrimSpace(s.HoveredFont)
		isHoverPreview = true
	}
	previewFamLabel := previewFam
	if previewFamLabel == "" {
		previewFamLabel = l.T("默认无衬线字体栈", "Default Sans Stack")
	}
	effectiveStack := fonts.BuildFontStack(previewFam, activeFallbacks, fonts.DefaultProseStack)

	canvasH := float32(math.Ceil(
		float64(previewSize+2.5)*1.3 +
			float64(previewSize)*float64(previewLH)*2 +
			float64(max(float32(11), previewSize-1.5))*1.4 +
			32,
	))

	ui.Column(c.Key("sv-font-preview-pinned")).FillWidth().Padding(14, 28, 12, 28).Gap(8).
		Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c.Key("sv-font-preview-card")).FillWidth().Height(24).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, l.T("实时字体演示样例", "Live Typography Preview")).FontSize(fonts.UITypeScale(fs).Title).Bold().TextColor(t.Text)
			ui.Text(c, targetTag).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).
				Padding(1, 7).Radius(999).Background(t.Border.Alpha(0.35))
			if len(activeFallbacks) > 0 {
				ui.Text(c, l.Tf("回退 ×%d", "Fallbacks ×%d", len(activeFallbacks))).FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").Bold().TextColor(t.Accent).
					Padding(1, 7).Radius(999).Background(t.Accent.Alpha(0.12))
			}
			if isHoverPreview {
				ui.Text(c, l.T("悬停预览", "Hover Preview")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Accent).
					Padding(1, 7).Radius(999).Background(t.Accent.Alpha(0.14))
			}
			ui.Spacer(c)
			ui.Text(c, l.Tf("%s · %.0fpx · 行高 %.2f", "%s · %.0fpx · Line Height %.2f", previewFamLabel, previewSize, previewLH)).
				FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
		})

		ui.Column(c.Key("sv-font-preview-canvas")).FillWidth().Height(canvasH).Clip().Gap(4).Padding(10, 14).Radius(9).
			Background(t.Background).Border(1, t.Border.Alpha(0.8)).Children(func() {
			heading := ui.Text(c, l.T("优雅写作与清晰排版 · Typography Live Preview", "Typography Live Preview · 优雅写作与清晰排版")).
				FontSize(previewSize + 2.5).Bold().TextColor(t.Text).LineHeight(1.3).SingleLine()
			para := ui.Text(c, l.T("春风得意马蹄疾，一日看尽长安花。The quick brown fox jumps over the lazy dog, 0123456789.", "The quick brown fox jumps over the lazy dog, 0123456789. 春风得意马蹄疾，一日看尽长安花。")).
				FontSize(previewSize).TextColor(t.Text.Alpha(0.92)).LineHeight(previewLH)
			meta := ui.Text(c, l.T("AaBbCcDdEeFfGg  0123456789  「中文标点与数字」  () [] {} => !=", "AaBbCcDdEeFfGg  0123456789  \"Punctuation & Digits\"  () [] {} => !=")).
				FontSize(max(float32(11), previewSize-1.5)).TextColor(t.TextMuted).LineHeight(1.4).SingleLine()
			if effectiveStack != "" {
				heading.Font(effectiveStack)
				para.Font(effectiveStack)
				meta.Font(effectiveStack)
			}
		})
	})
}

func (s *State) renderTypography(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	t := c.Theme()
	cfg := p.Config
	sectionTitle(c, l.T("字体与排版", "Typography & Fonts"), l.T("正文字号、行高、UI 界面字号，以及读取本机系统字体或导入本地字体文件", "Body font size, line height, UI font size, system font picker, and local font import"), fs)

	settingRow(c, l.T("正文字号", "Body Font Size"), l.T("正文与标题缩放基准（12 ~ 24 px）", "Base scale for document body and headings (12 ~ 24 px)"), fs, func() {
		stepper(c, "sv-fontsize", fmt.Sprintf("%d px", cfg.FontSize), fs,
			func() { updateCfg(p, func(x *config.Config) { x.FontSize-- }) },
			func() { updateCfg(p, func(x *config.Config) { x.FontSize++ }) },
		)
	})

	settingRow(c, l.T("UI 界面字号", "UI Font Size"), l.T("侧边栏大纲、文件树、底栏与面板字号（11 ~ 18 px）", "Font size for sidebar, file tree, status bar, and panels (11 ~ 18 px)"), fs, func() {
		stepper(c, "sv-uifontsize", fmt.Sprintf("%d px", cfg.UIFontSize), fs,
			func() { updateCfg(p, func(x *config.Config) { x.UIFontSize-- }) },
			func() { updateCfg(p, func(x *config.Config) { x.UIFontSize++ }) },
		)
	})

	settingRow(c, l.T("正文行高", "Line Height"), l.T("段落行距倍率，推荐 1.60 ~ 1.75", "Paragraph line-height multiplier, 1.60 ~ 1.75 recommended"), fs, func() {
		vals := []float32{1.45, 1.60, 1.70, 1.85, 2.00}
		segs := make([]segOption, 0, len(vals))
		for _, v := range vals {
			lh := v
			segs = append(segs, segOption{
				label:  fmt.Sprintf("%.2f", lh),
				active: math.Abs(float64(cfg.LineHeight-lh)) < 0.04,
				onClick: func() {
					updateCfg(p, func(x *config.Config) { x.LineHeight = lh })
				},
			})
		}
		segmentedButtons(c, "sv-lh", fs, segs)
	})

	settingRow(c, l.T("空行显示", "Blank Line Spacing"), l.T("即时预览中调整段落间的空行高度。显示行号时保持标准高度。", "Adjust blank lines in live preview. Line numbers require standard spacing."), fs, func() {
		segmentedButtons(c, "sv-blank-lines", fs, []segOption{
			{l.T("标准", "Standard"), !cfg.CompactBlankLines, func() { updateCfg(p, func(x *config.Config) { x.CompactBlankLines = false }) }},
			{l.T("紧凑", "Compact"), cfg.CompactBlankLines, func() { updateCfg(p, func(x *config.Config) { x.CompactBlankLines = true }) }},
		})
	})

	settingRow(c, l.T("导入本地字体文件", "Import Local Font"), l.T("支持 .ttf / .otf / .ttc，导入后立即热加载到正文与 UI", "Supports .ttf / .otf / .ttc files with instant hot-registration"), fs, func() {
		if ui.Button(c.Key("sv-import-font"), l.T("选择本地字体文件…", "Choose Font File…")).FontSize(fs).Padding(5, 12).Radius(8).Clicked() && p.OnImportLocalFont != nil {
			p.OnImportLocalFont()
		}
	})

	curFam := cfg.FontFamily
	activeFallbacks := cfg.FontFallbacks
	isUI := s.FontTarget == 1
	if isUI {
		curFam = cfg.UIFontFamily
		activeFallbacks = cfg.UIFontFallbacks
	}
	mutateFallbacks := func(fn func([]string) []string) {
		updateCfg(p, func(x *config.Config) {
			if isUI {
				x.UIFontFallbacks = fn(append([]string(nil), x.UIFontFallbacks...))
			} else {
				x.FontFallbacks = fn(append([]string(nil), x.FontFallbacks...))
			}
		})
	}

	ui.Column(c).FillWidth().Gap(8).Padding(14).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, l.T("选择本机系统字体", "System Fonts")).FontSize(fs + 0.5).Bold().Grow(1)
			segmentedButtons(c, "sv-font-target", fs, []segOption{
				{label: l.T("应用于正文", "For Body"), active: s.FontTarget == 0, onClick: func() { s.FontTarget = 0 }},
				{label: l.T("应用于 UI 界面", "For UI"), active: s.FontTarget == 1, onClick: func() { s.FontTarget = 1 }},
			})
		})

		curDisplay := curFam
		if curDisplay == "" {
			curDisplay = l.T("默认无衬线字体栈", "Default Sans Stack")
		}
		inFallbackSet := make(map[string]bool, len(activeFallbacks))
		for _, fb := range activeFallbacks {
			inFallbackSet[strings.ToLower(strings.TrimSpace(fb))] = true
		}

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.TextInput(c.Key("sv-font-search"), &s.FontSearch).
				Placeholder(l.T("搜索本机已安装字体名称…", "Search installed system fonts…")).FontSize(fs).Radius(8).Grow(1)
			if ui.Button(c.Key("sv-font-reset"), l.T("恢复默认", "Reset")).FontSize(fs-0.5).Padding(4, 10).Radius(8).Clicked() && p.OnSelectFont != nil {
				p.OnSelectFont("", isUI)
			}
		})
		ui.Text(c, l.Tf("当前生效：%s（悬停列表项可实时预览，点击立即应用）", "Active: %s (hover to preview live, click to apply)", curDisplay)).FontSize(fs - 1).TextColor(t.TextMuted)

		sysFonts := fonts.DiscoverSystemFonts(false)
		q := strings.ToLower(strings.TrimSpace(s.FontSearch))
		filtered := make([]fonts.FontInfo, 0, len(sysFonts))
		for _, f := range sysFonts {
			if q != "" && !strings.Contains(strings.ToLower(f.Family), q) {
				continue
			}
			filtered = append(filtered, f)
		}

		nextHoveredFont := ""
		if len(filtered) == 0 {
			ui.Column(c).Height(220).FillWidth().Border(1, t.Border).Radius(10).Background(t.Background).
				Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Text(c, l.T("未找到匹配的本机字体", "No matching system fonts found")).FontSize(fs - 0.5).TextColor(t.TextMuted)
			})
		} else {
			// 定高虚拟滚动列表：仅构建可见视口内的 ~8 行，彻底消除 300~500 字体一次性建节点掉帧，并用字体自身渲染样例预览
			s.FontList.RowHeight = 36
			s.FontList.Key = func(i int) any {
				if i >= 0 && i < len(filtered) {
					return filtered[i].Family
				}
				return i
			}
			ui.List(c.Key("sv-font-list"), &s.FontList, len(filtered), func(i int) {
				f := filtered[i]
				fam := f.Family
				active := strings.EqualFold(curFam, fam)
				inFB := inFallbackSet[strings.ToLower(fam)]
				row := ui.Row(c.Key("sv-f-"+fam)).FillWidth().Height(34).Padding(0, 10).Gap(10).
					Radius(7).AlignItems(ui.Center).Cursor(ui.CursorPointer)
				hovered := row.Hovered()
				if hovered {
					nextHoveredFont = fam
				}
				if active {
					row.Background(t.Accent.Alpha(0.12))
				} else if hovered {
					row.Background(t.Border.Alpha(0.28))
				}
				var fallbackBtnClicked bool
				row.Children(func() {
					txt := ui.Text(c, fam).Font(fam).FontSize(fs + 0.5).Grow(1).SingleLine()
					if active {
						txt.Bold().TextColor(t.Accent)
					} else {
						txt.TextColor(t.Text)
					}
					sampleCol := t.TextMuted.Alpha(0.85)
					if active || hovered {
						sampleCol = t.Text.Alpha(0.92)
					}
					ui.Text(c, l.T("汉文字 Aa 123", "Sample Aa 123")).Font(fam).FontSize(fs).TextColor(sampleCol).SingleLine().Shrink(0)
					if active {
						ui.Text(c, l.T("当前", "Active")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Accent).Shrink(0)
					} else {
						if f.Monospaced {
							ui.Text(c, l.T("等宽", "Mono")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted.Alpha(0.75)).Shrink(0)
						}
						if inFB {
							ui.Text(c, l.T("已回退", "In Fallback")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.Accent).
								Padding(1, 6).Radius(4).Background(t.Accent.Alpha(0.10)).Shrink(0)
						} else if ui.Button(c.Key("sv-fb-add-"+fam), l.T("+ 回退", "+ Fallback")).
							KeepFocus().FontSize(fonts.UITypeScale(fs).Micro).Padding(1, 6).Radius(4).
							Border(1, t.Border.Alpha(0.75)).Background(t.Surface).TextColor(t.TextMuted).Clicked() {
							fallbackBtnClicked = true
							mutateFallbacks(func(list []string) []string {
								return append(list, fam)
							})
						}
					}
				})
				if row.Clicked() && !fallbackBtnClicked && p.OnSelectFont != nil {
					p.OnSelectFont(fam, isUI)
				}
			}).Height(238).FillWidth().Border(1, t.Border).Radius(10).Background(t.Background).Padding(4)
		}
		if nextHoveredFont != s.HoveredFont {
			s.HoveredFont = nextHoveredFont
			c.AnimationFrame()
		}
	})

	// 字体回退顺序管理卡片：当首选字体未安装或缺字时，按列表顺序顺延至下一个可用字体
	sysFonts := fonts.DiscoverSystemFonts(false)
	availMap := make(map[string]bool, len(sysFonts))
	for _, f := range sysFonts {
		if k := strings.ToLower(strings.TrimSpace(f.Family)); k != "" {
			availMap[k] = true
		}
	}
	chain := fonts.ResolveFontChain(curFam, activeFallbacks, fonts.DefaultProseStack, sysFonts)
	firstHit := fonts.FirstHitFamily(chain)
	if firstHit == "" {
		firstHit = l.T("系统默认字体", "System Default")
	}
	targetLabel := l.T("正文排版", "Editor Body")
	if isUI {
		targetLabel = l.T("UI 界面", "UI Interface")
	}

	ui.Column(c.Key("sv-font-fallback-card")).FillWidth().Gap(8).Padding(14).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, l.T("字体回退顺序（未命中自动顺延）", "Font Fallback Chain")).FontSize(fs + 0.5).Bold()
			ui.Text(c, targetLabel).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).
				Padding(1, 7).Radius(999).Background(t.Border.Alpha(0.35))
			ui.Spacer(c)
			ui.Text(c, l.Tf("当前优先命中：%s", "First Hit: %s", firstHit)).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Accent).SingleLine()
		})
		ui.Text(c, l.T("当首选字体未安装或缺少部分字符（如中文/符号）时，渲染引擎将按以下顺序顺延查找：", "When the primary font is missing or lacks glyphs, rendering cascades down this order:")).
			FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)

		// 1. 首选字体状态行
		ui.Row(c.Key("sv-fb-primary")).FillWidth().Padding(6, 10).Gap(8).Radius(7).
			Background(t.Background).Border(1, t.Border.Alpha(0.7)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, l.T("首选", "Primary")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Accent).
				Padding(1, 6).Radius(4).Background(t.Accent.Alpha(0.12)).Shrink(0)
			primaryName := strings.TrimSpace(curFam)
			if primaryName == "" {
				ui.Text(c, l.T("默认无衬线字体栈", "Default Sans Stack")).FontSize(fs - 0.5).TextColor(t.Text).Grow(1).SingleLine()
				ui.Text(c, l.T("已命中", "Matched")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Success).
					Padding(1, 6).Radius(4).Background(t.Success.Alpha(0.12)).Shrink(0)
			} else {
				ui.Text(c, primaryName).Font(fonts.BuildFontStack(primaryName, activeFallbacks, fonts.DefaultProseStack)).
					FontSize(fs - 0.5).TextColor(t.Text).Grow(1).SingleLine()
				pList := fonts.ParseFontList(primaryName)
				primaryHit := len(pList) > 0 && (availMap[strings.ToLower(pList[0])] || fonts.IsGenericFamily(pList[0]))
				if primaryHit {
					ui.Text(c, l.T("已命中", "Matched")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Success).
						Padding(1, 6).Radius(4).Background(t.Success.Alpha(0.12)).Shrink(0)
				} else {
					ui.Text(c, l.T("未安装 · 将顺延", "Missing · Fallback")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Warning).
						Padding(1, 6).Radius(4).Background(t.Warning.Alpha(0.14)).Shrink(0)
				}
			}
		})

		// 2. 自定义回退列表（支持上移/下移/移除）
		for idx, fb := range activeFallbacks {
			idx := idx
			fb := fb
			installed := availMap[strings.ToLower(strings.TrimSpace(fb))] || fonts.IsGenericFamily(fb)
			ui.Row(c.Key(fmt.Sprintf("sv-fb-item-%d-%s", idx, fb))).FillWidth().Padding(6, 10).Gap(6).Radius(7).
				Background(t.Background).Border(1, t.Border.Alpha(0.7)).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("#%d", idx+1)).FontSize(fonts.UITypeScale(fs).Micro).FontFeatures("tnum").Bold().TextColor(t.TextMuted).
					Padding(1, 6).Radius(4).Background(t.Border.Alpha(0.3)).Shrink(0)
				ui.Text(c, fb).Font(fonts.BuildFontStack(fb, nil, fonts.DefaultProseStack)).
					FontSize(fs - 0.5).TextColor(t.Text).Grow(1).SingleLine()
				if installed {
					ui.Text(c, l.T("已命中", "Matched")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Success).
						Padding(1, 6).Radius(4).Background(t.Success.Alpha(0.12)).Shrink(0)
				} else {
					ui.Text(c, l.T("未安装 · 跳过", "Missing · Skipped")).FontSize(fonts.UITypeScale(fs).Micro).Bold().TextColor(t.Warning).
						Padding(1, 6).Radius(4).Background(t.Warning.Alpha(0.14)).Shrink(0)
				}
				if idx > 0 {
					if ui.Button(c.Key(fmt.Sprintf("sv-fb-up-%d", idx)), "↑").KeepFocus().FontSize(fonts.UITypeScale(fs).Micro).
						Padding(1, 6).Radius(4).Border(1, t.Border.Alpha(0.7)).Background(t.Surface).Clicked() {
						mutateFallbacks(func(list []string) []string {
							if idx > 0 && idx < len(list) {
								list[idx-1], list[idx] = list[idx], list[idx-1]
							}
							return list
						})
					}
				}
				if idx+1 < len(activeFallbacks) {
					if ui.Button(c.Key(fmt.Sprintf("sv-fb-dn-%d", idx)), "↓").KeepFocus().FontSize(fonts.UITypeScale(fs).Micro).
						Padding(1, 6).Radius(4).Border(1, t.Border.Alpha(0.7)).Background(t.Surface).Clicked() {
						mutateFallbacks(func(list []string) []string {
							if idx >= 0 && idx+1 < len(list) {
								list[idx], list[idx+1] = list[idx+1], list[idx]
							}
							return list
						})
					}
				}
				if ui.Button(c.Key(fmt.Sprintf("sv-fb-rm-%d", idx)), "×").KeepFocus().FontSize(fonts.UITypeScale(fs).Micro).
					Padding(1, 6).Radius(4).Border(1, t.Border.Alpha(0.7)).Background(t.Surface).TextColor(t.TextMuted).Clicked() {
					mutateFallbacks(func(list []string) []string {
						if idx >= 0 && idx < len(list) {
							return append(list[:idx], list[idx+1:]...)
						}
						return list
					})
				}
			})
		}

		// 3. 系统兜底栈尾行
		ui.Row(c.Key("sv-fb-tail")).FillWidth().Padding(6, 10).Gap(8).Radius(7).
			Background(t.Background.Alpha(0.6)).Border(1, t.Border.Alpha(0.45)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, l.T("系统兜底", "System Default")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).
				Padding(1, 6).Radius(4).Background(t.Border.Alpha(0.28)).Shrink(0)
			ui.Text(c, fonts.DefaultProseStack).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).Grow(1).SingleLine()
		})

		// 4. 手动输入追加回退字体（支持填入尚未安装的跨平台字体名）
		addFallbackInput := func() {
			cand := strings.TrimSpace(s.FallbackInput)
			if cand == "" {
				return
			}
			parsed := fonts.ParseFontList(cand)
			if len(parsed) == 0 {
				return
			}
			mutateFallbacks(func(list []string) []string {
				return append(list, parsed...)
			})
			s.FallbackInput = ""
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			fbIn := ui.TextInput(c.Key("sv-fb-input"), &s.FallbackInput).
				Placeholder(l.T("输入回退字体名（支持未安装字体顺延）…", "Enter fallback font family…")).
				FontSize(fs - 0.5).Radius(8).Grow(1)
			if fbIn.Submitted() {
				addFallbackInput()
			}
			if ui.Button(c.Key("sv-fb-add-btn"), l.T("添加回退", "Add")).KeepFocus().
				FontSize(fs-0.5).Padding(4, 12).Radius(8).Clicked() {
				addFallbackInput()
			}
			if len(activeFallbacks) > 0 {
				if ui.Button(c.Key("sv-fb-clear-btn"), l.T("清空回退", "Clear")).KeepFocus().
					FontSize(fs-0.5).Padding(4, 10).Radius(8).Clicked() {
					mutateFallbacks(func([]string) []string { return nil })
				}
			}
		})
	})
}

func (s *State) renderEditor(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	cfg := p.Config
	sectionTitle(c, l.T("编辑器与功能模块", "Editor & Feature Modules"), l.T("控制排版习惯以及各隔离功能模块的开关（任一模块异常可单独关闭）", "Configure writing habits and toggle isolated feature modules individually"), fs)

	softWrap := cfg.SoftWrap
	settingRow(c, l.T("自动换行", "Soft Wrap"), l.T("长行到达纸张边界时自动折行", "Automatically wrap long lines at the paper boundary"), fs, func() {
		if ui.Switch(c.Key("sv-sw-wrap"), &softWrap).Changed() {
			v := softWrap
			updateCfg(p, func(x *config.Config) { x.SoftWrap = v })
		}
	})

	lineNums := cfg.ShowLineNumbers
	settingRow(c, l.T("显示行号槽", "Show Line Numbers"), l.T("Typora 默认隐藏左侧行号以保持纸面纯净", "Hidden by default for a clean paper canvas"), fs, func() {
		if ui.Switch(c.Key("sv-sw-ln"), &lineNums).Changed() {
			v := lineNums
			updateCfg(p, func(x *config.Config) { x.ShowLineNumbers = v })
		}
	})

	zen := cfg.ZenMode
	settingRow(c, l.T("禅模式 / 专注无界纸面 (F11 / Ctrl+Shift+Z)", "Zen Mode (F11 / Ctrl+Shift+Z)"), l.T("收起侧边栏、底栏与外围画布边距，呈现纯粹无边界 Typora 白纸写作体验", "Hide sidebar, status bar, and outer canvas margins for distraction-free writing"), fs, func() {
		if ui.Switch(c.Key("sv-sw-zen"), &zen).Changed() {
			v := zen
			updateCfg(p, func(x *config.Config) { x.ZenMode = v })
		}
	})

	typewriter := cfg.TypewriterMode
	settingRow(c, l.T("打字机居中滚动模式 (Typewriter Mode)", "Typewriter Mode"), l.T("输入或移动光标时自动将当前编辑行保持在视口中段", "Keep the active editing line vertically centered while typing or moving the cursor"), fs, func() {
		if ui.Switch(c.Key("sv-sw-typewriter"), &typewriter).Changed() {
			v := typewriter
			updateCfg(p, func(x *config.Config) { x.TypewriterMode = v })
		}
	})

	focus := cfg.FocusMode
	settingRow(c, l.T("当前段落聚焦模式 (Focus Mode)", "Focus Mode"), l.T("柔和淡化非当前编辑段落，让注意力始终停留在正在书写的文字上", "Softly dim inactive blocks so your attention stays on the current paragraph"), fs, func() {
		if ui.Switch(c.Key("sv-sw-focus"), &focus).Changed() {
			v := focus
			updateCfg(p, func(x *config.Config) { x.FocusMode = v })
		}
	})

	settingRow(c, l.T("Tab 缩进宽度", "Tab Width"), l.T("按 Tab 键或列表缩进使用的空格数量", "Number of spaces used for Tab and list indentation"), fs, func() {
		segmentedButtons(c, "sv-tab", fs, []segOption{
			{label: l.T("2 空格", "2 Spaces"), active: cfg.TabWidth == 2, onClick: func() { updateCfg(p, func(x *config.Config) { x.TabWidth = 2 }) }},
			{label: l.T("4 空格", "4 Spaces"), active: cfg.TabWidth == 4, onClick: func() { updateCfg(p, func(x *config.Config) { x.TabWidth = 4 }) }},
			{label: l.T("8 空格", "8 Spaces"), active: cfg.TabWidth == 8, onClick: func() { updateCfg(p, func(x *config.Config) { x.TabWidth = 8 }) }},
		})
	})

	settingRow(c, l.T("多级列表编号", "Nested list numbering"), l.T("按 Tab 降级，Shift+Tab 升级。切换样式会保留 Markdown 原文。", "Use Tab to indent and Shift+Tab to outdent. Switching styles preserves the source."), fs, func() {
		segmentedButtons(c, "sv-list-numbers", fs, []segOption{
			{label: "1. → a. → i.", active: !cfg.DecimalListNumbers, onClick: func() { updateCfg(p, func(x *config.Config) { x.DecimalListNumbers = false }) }},
			{label: "1. → 1.1 → 1.1.1", active: cfg.DecimalListNumbers, onClick: func() { updateCfg(p, func(x *config.Config) { x.DecimalListNumbers = true }) }},
		})
	})

	live := cfg.EnableLivePreview
	settingRow(c, l.T("Typora / Notion 即时渲染引擎", "Live Preview Engine"), l.T("实时渲染标题、高颜值代码块、Notion 表格、图片与数学公式", "Render headings, syntax-highlighted code blocks, tables, images, and math live"), fs, func() {
		if ui.Switch(c.Key("sv-sw-live"), &live).Changed() {
			v := live
			updateCfg(p, func(x *config.Config) { x.EnableLivePreview = v })
		}
	})

	ol := cfg.EnableOutline
	settingRow(c, l.T("大纲自动解析模块", "Outline Parser"), l.T("实时提取标题目录供左侧边栏跳转", "Automatically extract headings for sidebar outline navigation"), fs, func() {
		if ui.Switch(c.Key("sv-sw-outline"), &ol).Changed() {
			v := ol
			updateCfg(p, func(x *config.Config) { x.EnableOutline = v })
		}
	})

	levels := cfg.ShowOutlineLevels
	settingRow(c, l.T("显示大纲层级标识", "Show Outline Level Labels"), l.T("在侧边栏的标题前显示 H1–H6", "Show H1–H6 before headings in the sidebar"), fs, func() {
		if ui.Switch(c.Key("sv-sw-outline-levels"), &levels).Changed() {
			updateCfg(p, func(x *config.Config) { x.ShowOutlineLevels = levels })
		}
	})

	st := cfg.EnableStats
	settingRow(c, l.T("文末字数与阅读时长统计", "Document-End Word Count"), l.T("在文档末尾安静显示词数与阅读时间，点击查看详细指标与当前光标", "Show word count and reading time at document end; click for detailed metrics and cursor position"), fs, func() {
		if ui.Switch(c.Key("sv-sw-stats"), &st).Changed() {
			v := st
			updateCfg(p, func(x *config.Config) { x.EnableStats = v })
		}
	})

	embedImg := cfg.ExportEmbedImages
	settingRow(c, l.T("单文件 HTML 导出内嵌本地图片（Base64）", "Embed Local Images in HTML Export (Base64)"), l.T("导出 HTML 时自动将本地图片编码为 data URI，分享单个文件不丢图", "Encode local images as Base64 data URIs when exporting self-contained HTML"), fs, func() {
		if ui.Switch(c.Key("sv-sw-export-embed"), &embedImg).Changed() {
			v := embedImg
			updateCfg(p, func(x *config.Config) { x.ExportEmbedImages = v })
		}
	})

	incTOC := cfg.ExportIncludeTOC
	settingRow(c, l.T("HTML 导出生成侧边悬浮目录（TOC）", "Include Floating TOC in HTML Export"), l.T("自动为标题注入锚点 id 并生成右侧目录导航（打印/导出 PDF 时自动隐藏）", "Inject heading anchor IDs and generate a floating table of contents (hidden on print/PDF)"), fs, func() {
		if ui.Switch(c.Key("sv-sw-export-toc"), &incTOC).Changed() {
			v := incTOC
			updateCfg(p, func(x *config.Config) { x.ExportIncludeTOC = v })
		}
	})

	showBL := cfg.ShowBacklinks
	settingRow(c, l.T("显示文档底部反向链接（Backlinks）", "Show Document Backlinks"), l.T("自动扫描工作区内引用当前笔记的 [[WikiLink]] 与 Markdown 链接，支持一键跳转", "Scan workspace for [[WikiLink]] and Markdown references to the current note"), fs, func() {
		if ui.Switch(c.Key("sv-sw-backlinks"), &showBL).Changed() {
			v := showBL
			updateCfg(p, func(x *config.Config) { x.ShowBacklinks = v })
		}
	})

	showAnn := cfg.ShowAnnotations
	settingRow(c, l.T("显示论文高亮与富文本注释 (Ctrl+Alt+H)", "Show Highlights & Annotations (Ctrl+Alt+H)"), l.T("在正文段落、数学公式与代码块上展示高亮与 Markdown/公式/图片批注；关闭即可一键隐藏", "Display highlights and rich Markdown/math/image annotations on text, formulas, and code"), fs, func() {
		if ui.Switch(c.Key("sv-sw-annotations"), &showAnn).Changed() {
			v := showAnn
			updateCfg(p, func(x *config.Config) { x.ShowAnnotations = v })
		}
	})

	clickNote := cfg.PDFClickShowNote
	settingRow(c, l.T("点击 PDF 评注文本时就地显示评注", "Show Note Popover on Annotated PDF Text"), l.T("开启后点击已评注的文字会在原位弹出评注内容并可直接编辑；关闭则仅在右侧批注栏中定位", "Click annotated text to see and edit its note in place; when off, it only locates the note in the side panel"), fs, func() {
		if ui.Switch(c.Key("sv-sw-pdf-click-note"), &clickNote).Changed() {
			v := clickNote
			updateCfg(p, func(x *config.Config) { x.PDFClickShowNote = v })
		}
	})
}

func (s *State) renderAI(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	t := c.Theme()
	cfg := p.Config
	sectionTitle(c, l.T("AI 助手与模型接口", "AI Assistant & Endpoints"), l.T("纯 Go 原生 SSE 流式请求，支持自定义 OpenAI 兼容接口与本地 LM Studio（免 Key）", "Pure-Go native SSE streaming supporting custom OpenAI-compatible endpoints and local LM Studio (no API key required)"), fs)

	aiEnabled := cfg.AI.Enabled
	settingRow(c, l.T("启用内联 AI 助手", "Enable Inline AI Assistant"), l.T("开启后在划选悬浮条显示 AI 星芒按钮，并启用 Ctrl+J / 斜杠命令 / 命令面板入口（默认关闭以保持主界面极简）", "Show the AI sparkle button in the selection bar and enable Ctrl+J / slash menu / Command Palette (off by default)"), fs, func() {
		if ui.Switch(c.Key("sv-ai-enabled"), &aiEnabled).Changed() {
			v := aiEnabled
			updateCfg(p, func(x *config.Config) { x.AI.Enabled = v })
		}
	})

	selectPreset := func(preset config.AIProviderPreset, defaultURL, defaultModel string) {
		updateCfg(p, func(x *config.Config) {
			prevURL := x.AI.BaseURL
			x.AI.Provider = preset
			if defaultURL != "" {
				if !sameURLOrigin(prevURL, defaultURL) {
					x.AI.APIKey = ""
				}
				x.AI.BaseURL = defaultURL
			}
			if defaultModel != "" && strings.TrimSpace(x.AI.Model) == "" {
				x.AI.Model = defaultModel
			}
		})
		s.aiDraftInit = false
	}
	settingRow(c, l.T("模型接口预设", "Provider Preset"), l.T("可一键填入本地 LM Studio、OpenAI 或 DeepSeek，也可选择自定义地址", "Quickly fill local LM Studio, OpenAI, or DeepSeek defaults, or choose a custom endpoint"), fs, func() {
		segmentedButtons(c, "sv-ai-provider", fs, []segOption{
			{
				label:  l.T("LM Studio (本地)", "LM Studio"),
				active: cfg.AI.Provider == config.AIProviderLMStudio,
				onClick: func() {
					selectPreset(config.AIProviderLMStudio, "http://127.0.0.1:1234/v1", "")
				},
			},
			{
				label:  l.T("自定义接口", "Custom"),
				active: cfg.AI.Provider == config.AIProviderCustom,
				onClick: func() {
					selectPreset(config.AIProviderCustom, "", "")
				},
			},
			{
				label:  "OpenAI",
				active: cfg.AI.Provider == config.AIProviderOpenAI,
				onClick: func() {
					selectPreset(config.AIProviderOpenAI, "https://api.openai.com/v1", "gpt-4o-mini")
				},
			},
			{
				label:  "DeepSeek",
				active: cfg.AI.Provider == config.AIProviderDeepSeek,
				onClick: func() {
					selectPreset(config.AIProviderDeepSeek, "https://api.deepseek.com/v1", "deepseek-chat")
				},
			},
		})
	})

	syncAIDraft := func(draft, lastSeen *string, cur string) {
		if !s.aiDraftInit || cur != *lastSeen {
			*draft = cur
			*lastSeen = cur
		}
	}
	syncAIDraft(&s.aiDraftBaseURL, &s.aiLastSeenBaseURL, cfg.AI.BaseURL)
	syncAIDraft(&s.aiDraftAPIKey, &s.aiLastSeenAPIKey, cfg.AI.APIKey)
	syncAIDraft(&s.aiDraftModel, &s.aiLastSeenModel, cfg.AI.Model)
	syncAIDraft(&s.aiDraftSysPrompt, &s.aiLastSeenSys, cfg.AI.SystemPrompt)
	s.aiDraftInit = true

	ui.Column(c.Key("sv-ai-conn-card")).FillWidth().Padding(14).Gap(10).
		Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Text(c, l.T("接口连接", "Endpoint Connection")).FontSize(fs + 0.5).Bold().TextColor(t.Text)

		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(178).Shrink(0).Gap(1).Children(func() {
				ui.Text(c, l.T("API 接口地址", "Base URL")).FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.9))
				ui.Text(c, l.T("自动补全 /v1 或剥离 /chat/completions", "Auto-normalizes /v1 & full paths")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
			})
			if ui.TextInput(c.Key("sv-ai-baseurl"), &s.aiDraftBaseURL).
				Placeholder("http://127.0.0.1:1234/v1").FontSize(fs - 0.5).Radius(8).Grow(1).Changed() {
				next := s.aiDraftBaseURL
				tmp := cfg
				tmp.AI.BaseURL = next
				tmp.Normalize()
				s.aiLastSeenBaseURL = tmp.AI.BaseURL
				updateCfgLive(p, func(x *config.Config) { x.AI.BaseURL = next })
			}
		})

		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(178).Shrink(0).Gap(1).Children(func() {
				ui.Text(c, "API Key").FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.9))
				ui.Text(c, l.T("支持 ${ENV_VAR}；LM Studio 可留空", "Supports ${ENV_VAR}; optional locally")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
			})
			keyIn := ui.TextInput(c.Key("sv-ai-apikey"), &s.aiDraftAPIKey).
				Placeholder(l.T("sk-... 或留空（本地 LM Studio）", "sk-... or empty (local LM Studio)")).
				FontSize(fs - 0.5).Radius(8).Grow(1)
			if !s.aiShowAPIKey {
				keyIn.Password()
			}
			if keyIn.Changed() {
				next := s.aiDraftAPIKey
				s.aiLastSeenAPIKey = strings.TrimSpace(next)
				updateCfgLive(p, func(x *config.Config) { x.AI.APIKey = next })
			}
			eyeIcon := icons.Eye
			eyeTip := l.T("显示 API Key", "Show API Key")
			if s.aiShowAPIKey {
				eyeIcon = icons.EyeOff
				eyeTip = l.T("隐藏 API Key", "Hide API Key")
			}
			eyeBtn := ui.Box(c.Key("sv-ai-key-eye")).Role(ui.RoleButton).KeepFocus().Shrink(0).
				Label(eyeTip).Tooltip(eyeTip).Size(30, 30).Radius(8).Center().
				Border(1, t.Border).Background(t.Background).Cursor(ui.CursorPointer)
			if eyeBtn.Hovered() {
				eyeBtn.Background(t.Border.Alpha(0.28))
			}
			eyeBtn.Children(func() {
				ui.Icon(c, eyeIcon).FontSize(fs + 0.5).TextColor(t.TextMuted)
			})
			if eyeBtn.Clicked() {
				s.aiShowAPIKey = !s.aiShowAPIKey
			}
		})

		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(178).Shrink(0).Gap(1).Children(func() {
				ui.Text(c, l.T("模型名称 (Model)", "Model")).FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.9))
				ui.Text(c, l.T("LM Studio 留空自动用首个模型", "Blank auto-picks loaded local model")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
			})
			if ui.TextInput(c.Key("sv-ai-model"), &s.aiDraftModel).
				Placeholder(l.T("例如 gpt-4o-mini / deepseek-chat / 留空自动", "e.g. gpt-4o-mini / deepseek-chat / auto")).
				FontSize(fs - 0.5).Radius(8).Grow(1).Changed() {
				next := s.aiDraftModel
				s.aiLastSeenModel = strings.TrimSpace(next)
				updateCfgLive(p, func(x *config.Config) { x.AI.Model = next })
			}
		})

		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
			btnLabel := l.T("测试连接并拉取模型", "Test & Fetch Models")
			if p.AITesting {
				btnLabel = l.T("测试中…", "Testing…")
			}
			testBtn := ui.PrimaryButton(c.Key("sv-ai-test"), btnLabel).Shrink(0).FontSize(fs-0.5).Padding(5, 13).Radius(8)
			if testBtn.Clicked() && !p.AITesting && p.OnTestAIConnection != nil {
				p.OnTestAIConnection()
			}
			if strings.TrimSpace(p.AIStatusMessage) != "" {
				statusCol := t.Danger
				if p.AIStatusOK {
					statusCol = t.Success
				}
				ui.Text(c, p.AIStatusMessage).FontSize(fs - 0.8).TextColor(statusCol).Grow(1).MinWidth(0)
			}
		})

		if len(p.AIDiscoveredModels) > 0 {
			ui.Column(c.Key("sv-ai-models-list")).FillWidth().Gap(6).Padding(6, 0, 0, 0).
				BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.55)).Children(func() {
				ui.Text(c, l.T("点击下方模型一键填入：", "Click a discovered model to select:")).FontSize(fs - 1.2).TextColor(t.TextMuted)
				ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
					for i, mid := range p.AIDiscoveredModels {
						modelID := mid
						active := strings.TrimSpace(cfg.AI.Model) == modelID
						chip := ui.Button(c.Key(fmt.Sprintf("sv-ai-mdl-chip-%d", i)), modelID).Shrink(0).
							FontSize(fs-1.2).Padding(3, 10).Radius(999).Cursor(ui.CursorPointer)
						if active {
							chip.Background(t.Accent).TextColor(t.AccentText).Border(1, t.Accent)
						} else {
							chip.Background(t.Background).TextColor(t.Text).Border(1, t.Border)
						}
						if chip.Clicked() {
							updateCfg(p, func(x *config.Config) { x.AI.Model = modelID })
						}
					}
				})
			})
		}
	})

	ui.Column(c.Key("sv-ai-params-card")).FillWidth().Padding(14).Gap(10).
		Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Text(c, l.T("生成参数", "Generation Parameters")).FontSize(fs + 0.5).Bold().TextColor(t.Text)

		tempVal := float64(cfg.AI.Temperature)
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, l.T("采样温度", "Temperature")).FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.9)).Width(178).Shrink(0)
			if ui.Slider(c.Key("sv-ai-temp"), &tempVal, 0.0, 1.5).Grow(1).Changed() {
				tv := float32(math.Round(tempVal*10) / 10)
				updateCfgLive(p, func(x *config.Config) { x.AI.Temperature = tv })
			}
			ui.Text(c, fmt.Sprintf("%.1f", cfg.AI.Temperature)).FontSize(fonts.UITypeScale(fs).Caption).FontFeatures("tnum").Bold().TextColor(t.Accent).Width(42).Shrink(0).TextAlign(ui.End)
		})

		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, l.T("请求超时时间", "Request Timeout")).FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.9)).Width(178).Shrink(0)
			segmentedButtons(c, "sv-ai-timeout", fs, []segOption{
				{label: "60s", active: cfg.AI.TimeoutSeconds == 60, onClick: func() { updateCfg(p, func(x *config.Config) { x.AI.TimeoutSeconds = 60 }) }},
				{label: "120s", active: cfg.AI.TimeoutSeconds == 120 || cfg.AI.TimeoutSeconds == 0, onClick: func() { updateCfg(p, func(x *config.Config) { x.AI.TimeoutSeconds = 120 }) }},
				{label: "300s", active: cfg.AI.TimeoutSeconds == 300, onClick: func() { updateCfg(p, func(x *config.Config) { x.AI.TimeoutSeconds = 300 }) }},
			})
		})

		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(178).Shrink(0).Gap(1).Children(func() {
				ui.Text(c, l.T("全局附加指令（可选）", "Extra System Prompt")).FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.9))
				ui.Text(c, l.T("追加到每次翻译/制表/提炼请求末尾", "Appended to every inline AI task")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
			})
			if ui.TextInput(c.Key("sv-ai-sysprompt"), &s.aiDraftSysPrompt).
				Placeholder(l.T("例如：保持学术严谨语气，保留英文专业缩写", "e.g. Keep academic tone and preserve acronyms")).
				FontSize(fs - 0.5).Radius(8).Grow(1).Changed() {
				next := s.aiDraftSysPrompt
				s.aiLastSeenSys = strings.TrimSpace(next)
				updateCfgLive(p, func(x *config.Config) { x.AI.SystemPrompt = next })
			}
		})
	})

	ui.Row(c.Key("sv-ai-shortcut-tip")).FillWidth().Padding(11, 14).Gap(8).AlignItems(ui.Center).
		Radius(10).Background(t.Accent.Alpha(0.08)).Border(1, t.Accent.Alpha(0.22)).Children(func() {
		ui.Icon(c, icons.Sparkles).FontSize(fs + 2).TextColor(t.Accent).Shrink(0)
		ui.Text(c, l.T("快捷入口：划选文本点击悬浮条「AI」图标 · Ctrl+J 呼出内联浮窗 · 输入 /ai · Ctrl+Shift+P 搜索 AI 命令", "Shortcuts: Click AI in selection bar · Ctrl+J for inline popover · type /ai · Ctrl+Shift+P for AI commands")).
			FontSize(fs - 0.8).TextColor(t.Text.Alpha(0.9)).Grow(1).MinWidth(0)
	})
}

func sameURLOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

func (s *State) renderPlugins(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	t := c.Theme()
	cfg := p.Config
	sectionTitle(c, l.T("插件扩展中心", "Plugins & Extensions"), l.T("支持任意语言编写（Python / Node / Go / Shell，JSON-over-stdio 协议），放入插件目录即热识别", "Supports plugins in any language (Python / Node / Go / Shell via JSON-over-stdio) with hot discovery"), fs)

	// 内置原生 GPU 插件：Zed 风格平滑光标动效（Cursor Animation）
	animOn := cfg.CursorAnimEnabled
	ui.Column(c.Key("sv-pl-cursor-anim")).FillWidth().Padding(14).Gap(10).
		Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					ui.Text(c, l.T("光标动效与拖尾（Zed Cursor Animation）", "Zed Cursor Animation & Trail")).FontSize(fs + 1).Bold().TextColor(t.Text)
					ui.Text(c, l.T("内置 GPU 插件", "Built-in GPU")).FontSize(fonts.UITypeScale(fs).Micro).
						Padding(1, 7).Radius(999).Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
				})
				ui.Text(c, l.T("模仿 Zed / Neovide 的平滑弹性光标跟随与流线拖尾动效，静止时零性能消耗", "Smooth spring cursor interpolation and trail inspired by Zed / Neovide (0% overhead when idle)")).FontSize(fs - 0.5).TextColor(t.TextMuted)
			})
			if ui.Switch(c.Key("sv-sw-cursor-anim"), &animOn).Changed() {
				v := animOn
				updateCfg(p, func(x *config.Config) { x.CursorAnimEnabled = v })
			}
		})

		if cfg.CursorAnimEnabled {
			ui.Column(c.Key("sv-cursor-anim-opts")).FillWidth().Gap(10).
				Clip().Transition(uianim.Collapse()).Children(func() {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, l.T("动效风格", "Style")).FontSize(fs - 0.5).TextColor(t.TextMuted).Width(74)
					segmentedButtons(c, "sv-cursor-style", fs, []segOption{
						{label: l.T("Zed 拖尾", "Zed Smear"), active: cfg.CursorAnimStyle == "zed" || cfg.CursorAnimStyle == "", onClick: func() { updateCfg(p, func(x *config.Config) { x.CursorAnimStyle = "zed" }) }},
						{label: l.T("流星光晕", "Comet"), active: cfg.CursorAnimStyle == "comet", onClick: func() { updateCfg(p, func(x *config.Config) { x.CursorAnimStyle = "comet" }) }},
						{label: l.T("灵动粒子", "Spark"), active: cfg.CursorAnimStyle == "spark", onClick: func() { updateCfg(p, func(x *config.Config) { x.CursorAnimStyle = "spark" }) }},
						{label: l.T("萌宠猫爪", "Cat Paw"), active: cfg.CursorAnimStyle == "cat", onClick: func() { updateCfg(p, func(x *config.Config) { x.CursorAnimStyle = "cat" }) }},
					})
				})
				strengthVal := float64(cfg.CursorAnimStrength)
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, l.T("拖尾强度", "Strength")).FontSize(fs - 0.5).TextColor(t.TextMuted).Width(74)
					if ui.Slider(c.Key("sv-cursor-strength"), &strengthVal, 0.4, 1.8).Grow(1).Changed() {
						sv := float32(math.Round(strengthVal*10) / 10)
						updateCfgLive(p, func(x *config.Config) { x.CursorAnimStrength = sv })
					}
					ui.Text(c, fmt.Sprintf("%.1fx", cfg.CursorAnimStrength)).FontSize(fonts.UITypeScale(fs).Caption).FontFeatures("tnum").Bold().TextColor(t.Accent).Width(44).TextAlign(ui.End)
				})
			})
		}
	})

	// 插件目录与管理动作条
	ui.Column(c).FillWidth().Padding(12).Gap(8).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Puzzle).FontSize(fs + 2.5).TextColor(t.Accent)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, l.T("插件存放目录", "Plugins Directory")).FontSize(fs).Bold().TextColor(t.Text)
				ui.Text(c, p.PluginsDir).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted).SingleLine()
			})
		})
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			if ui.PrimaryButton(c.Key("sv-pl-install-starters"), l.T("安装示例插件（Zotero / 翻译）", "Install Starter Plugins (Zotero / Translate)")).
				FontSize(fs-0.5).Padding(5, 12).Radius(8).Clicked() && p.OnInstallStarterPlugins != nil {
				p.OnInstallStarterPlugins()
			}
			if ui.Button(c.Key("sv-pl-open-dir"), l.T("打开插件目录", "Open Plugins Folder")).
				FontSize(fs-0.5).Padding(5, 11).Radius(8).Clicked() && p.OnOpenPluginsDir != nil {
				p.OnOpenPluginsDir()
			}
			if ui.Button(c.Key("sv-pl-reload"), l.T("重新扫描插件", "Rescan Plugins")).
				FontSize(fs-0.5).Padding(5, 11).Radius(8).Clicked() && p.OnReloadPlugins != nil {
				p.OnReloadPlugins()
			}
		})
	})

	if len(p.Plugins) == 0 {
		ui.Column(c).FillWidth().Padding(18).Gap(6).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
			if p.PluginsLoading {
				ui.Text(c, l.T("正在后台加载插件…", "Loading plugins in background…")).FontSize(fs + 0.5).Bold().TextColor(t.TextMuted)
				ui.Text(c, l.T("稍候片刻即可显示已安装插件列表。", "Installed plugins will appear here shortly.")).FontSize(fs - 0.5).TextColor(t.TextMuted)
			} else {
				ui.Text(c, l.T("当前尚未安装任何插件", "No plugins installed yet")).FontSize(fs + 0.5).Bold().TextColor(t.TextMuted)
				ui.Text(c, l.T("点击上方「安装示例插件」即可获得 Zotero 文献引用与英文 Markdown 翻译插件，也可参考 docs/PLUGIN_DEV.md 自行编写。", "Click \"Install Starter Plugins\" above for Zotero Citation and Markdown Translator, or see docs/PLUGIN_DEV.md to build your own.")).
					FontSize(fs - 0.5).TextColor(t.TextMuted)
			}
		})
		return
	}

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		for _, pl := range p.Plugins {
			plug := pl
			enabled := plug.Enabled
			ui.Column(c.Key("sv-pl-card-"+plug.Manifest.ID)).FillWidth().Padding(14).Gap(10).
				Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
				// 头部：名称、版本、作者与启用开关
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
							ui.Text(c, plug.Manifest.Name).FontSize(fs + 1).Bold().TextColor(t.Text)
							if plug.Manifest.Version != "" {
								ui.Text(c, "v"+plug.Manifest.Version).FontSize(fonts.UITypeScale(fs).Micro).
									Padding(1, 7).Radius(999).Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
							}
							if len(plug.Manifest.UIContributions.ColorPickers) > 0 {
								ui.Text(c, l.T("UI 扩展 · 取色器", "UI Slot · Color Picker")).FontSize(fonts.UITypeScale(fs).Micro).
									Padding(1, 7).Radius(999).Background(t.Border.Alpha(0.45)).TextColor(t.Text)
							}
							if plug.Manifest.Author != "" {
								ui.Text(c, "by "+plug.Manifest.Author).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
							}
						})
						if plug.Manifest.Description != "" {
							ui.Text(c, plug.Manifest.Description).FontSize(fs - 0.5).TextColor(t.TextMuted)
						}
						if plug.LoadErr != "" {
							ui.Text(c, plug.LoadErr).FontSize(fs - 1).TextColor(t.Danger)
						}
					})
					if ui.Switch(c.Key("sv-pl-sw-"+plug.Manifest.ID), &enabled).Changed() && p.OnTogglePlugin != nil {
						p.OnTogglePlugin(plug.Manifest.ID, enabled)
					}
				})

				// 命令快捷执行按钮（同时也全部注册在 Ctrl+Shift+P 命令面板中）
				if enabled && len(plug.Manifest.Commands) > 0 {
					ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
						for _, cm := range plug.Manifest.Commands {
							cmd := cm
							if ui.Button(c.Key("sv-pl-run-"+plug.Manifest.ID+"-"+cmd.ID), "▶ "+cmd.Title).
								FontSize(fs-1).Padding(4, 10).Radius(8).
								Background(t.Background).Border(1, t.Border).Clicked() && p.OnRunPluginCommand != nil {
								s.Close()
								p.OnRunPluginCommand(plug.Manifest.ID, cmd.ID, cmd.Title)
							}
						}
					})
				}

				// 插件专属配置项（如 API Key、Zotero 地址、.bib 路径等）
				if len(plug.Manifest.Settings) > 0 {
					ui.Column(c).FillWidth().Gap(7).Padding(10, 0, 0, 0).
						BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.6)).Children(func() {
						for _, sp := range plug.Manifest.Settings {
							spec := sp
							val := spec.Default
							if cfg.PluginSettings != nil {
								if pm, ok := cfg.PluginSettings[plug.Manifest.ID]; ok {
									if saved, exists := pm[spec.Key]; exists {
										val = saved
									}
								}
							}
							ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
								ui.Text(c, spec.Label).FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.88)).Width(190).SingleLine()
								in := ui.TextInput(c.Key("sv-pl-cfg-"+plug.Manifest.ID+"-"+spec.Key), &val).
									FontSize(fs - 0.5).Radius(7).Placeholder(spec.Placeholder).Grow(1)
								if spec.Secret {
									in.Password()
								}
								if in.Changed() && p.OnSetPluginSetting != nil {
									p.OnSetPluginSetting(plug.Manifest.ID, spec.Key, val)
								}
							})
						}
					})
				}
			})
		}
	})
}

func (s *State) renderSystem(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	t := c.Theme()
	cfg := p.Config
	sectionTitle(c, l.T("系统集成与文件管理", "System Integration & Files"), l.T("管理同文件夹多标签打开方式、Windows 右键菜单、最近项目历史与 settings.json 热加载", "Manage tab open behavior, Windows context menu, recent items, and settings.json hot reload"), fs)

	settingRow(c, l.T("同文件夹下打开文件的方式", "Open Files in Same Folder"), l.T("多标签页模式下，同文件夹打开 2 个以上文件时显示 VS Code 风格标签栏（仅 1 个标签页时自动隐藏）", "In multi-tab mode, a VS Code-style tab bar appears when 2+ files are open (auto-hidden for 1 tab)"), fs, func() {
		segmentedButtons(c, "sv-open-mode", fs, []segOption{
			{
				label:  l.T("多标签页打开", "Open in Tabs"),
				active: cfg.SameFolderOpenMode != config.OpenModeReplace,
				onClick: func() {
					updateCfg(p, func(x *config.Config) { x.SameFolderOpenMode = config.OpenModeTab })
				},
			},
			{
				label:  l.T("原地替换当前页", "Replace Current"),
				active: cfg.SameFolderOpenMode == config.OpenModeReplace,
				onClick: func() {
					updateCfg(p, func(x *config.Config) { x.SameFolderOpenMode = config.OpenModeReplace })
				},
			},
		})
	})

	s.renderUpdateCard(c, p, l, fs)

	ctxDesc := l.T("当前状态：未注册（写入 HKCU 用户级注册表，支持 .md / .pdf 右键及「打开方式」，无需管理员权限）", "Status: Not registered (writes to HKCU user registry for .md / .pdf context menu & Open With, no admin required)")
	if p.ContextMenuInstalled {
		ctxDesc = l.T("当前状态：已注册（可在资源管理器右键任意 .md / .pdf 文件或文件夹选择「用 mdMygo 打开」）", "Status: Registered (right-click any .md / .pdf file or folder in Explorer to \"Open with mdMygo\")")
	}
	settingRow(c, l.T("Windows 资源管理器右键菜单", "Windows Explorer Context Menu"), ctxDesc, fs, func() {
		ui.Row(c).Gap(6).Children(func() {
			if ui.PrimaryButton(c.Key("sv-ctx-install"), l.T("注册右键菜单", "Register Menu")).FontSize(fs-0.5).Padding(5, 12).Radius(8).Clicked() && p.OnInstallContextMenu != nil {
				p.OnInstallContextMenu()
			}
			if p.ContextMenuInstalled {
				if ui.Button(c.Key("sv-ctx-remove"), l.T("移除", "Remove")).FontSize(fs-0.5).Padding(5, 10).Radius(8).Clicked() && p.OnRemoveContextMenu != nil {
					p.OnRemoveContextMenu()
				}
			}
		})
	})

	recentDesc := l.Tf("已记录 %d 个最近文件夹、%d 个最近文件（按 Ctrl+R 快速切换）", "%d recent folders, %d recent files recorded (press Ctrl+R to switch)", len(cfg.RecentFolders), len(cfg.RecentFiles))
	settingRow(c, l.T("最近打开的项目记录", "Recent Projects History"), recentDesc, fs, func() {
		if ui.Button(c.Key("sv-clear-recents"), l.T("清空历史", "Clear History")).FontSize(fs-0.5).Padding(5, 12).Radius(8).Clicked() && p.OnClearRecents != nil {
			p.OnClearRecents()
		}
	})

	settingRow(c, l.T("用户配置文件 (settings.json)", "User Config File (settings.json)"), p.SettingsPath, fs, func() {
		if ui.Button(c.Key("sv-open-json"), l.T("在编辑器中打开", "Open in Editor")).FontSize(fs-0.5).Padding(5, 12).Radius(8).Clicked() && p.OnOpenSettingsJSON != nil {
			s.Close()
			p.OnOpenSettingsJSON()
		}
	})

	settingRow(c, l.T("恢复默认设置", "Reset Default Settings"), l.T("将外观、字体与编辑器选项重置为 Typora 经典默认值", "Restore appearance, typography, and editor options to classic defaults"), fs, func() {
		if ui.Button(c.Key("sv-reset-all"), l.T("恢复默认配置", "Reset All")).FontSize(fs-0.5).Padding(5, 12).Radius(8).
			TextColor(t.Danger).Clicked() && p.OnResetConfig != nil {
			p.OnResetConfig()
		}
	})
}

func hasVisibleUpdate(p Props) bool {
	if p.UpdateSnapshot.Status != updater.StatusAvailable || p.UpdateSnapshot.Release == nil {
		return false
	}
	return !updater.SameVersion(p.Config.IgnoredVersion, p.UpdateSnapshot.Release.Version)
}

func (s *State) renderUpdateCard(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	t := c.Theme()
	cfg := p.Config
	snap := p.UpdateSnapshot
	curVer := strings.TrimSpace(snap.CurrentVersion)
	if curVer == "" {
		curVer = version.Display()
	}

	badgeText := l.Tf("当前版本 %s", "Current %s", curVer)
	badgeColor := t.TextMuted
	detailText := l.Tf("仓库：%s · 点击右侧检查 GitHub Releases 最新版本", "Repo: %s · Check GitHub Releases for newer builds", version.RepoSlug())

	switch snap.Status {
	case updater.StatusChecking:
		badgeText = l.T("正在检查…", "Checking…")
		badgeColor = t.Accent
		detailText = l.T("正在连接 GitHub Releases API 查询最新版本…", "Querying GitHub Releases API…")
	case updater.StatusUpToDate:
		badgeText = l.T("已是最新版本", "Up to Date")
		badgeColor = t.Success
		if snap.NoReleaseYet {
			detailText = l.T("GitHub 仓库尚未发布任何 Release（推送 v* 标签即可触发自动构建发布）", "No GitHub Releases published yet (push a v* tag to publish)")
		} else if !snap.CheckedAt.IsZero() {
			detailText = l.Tf("当前版本 %s 已是最新（检查于 %s）", "Version %s is up to date (checked %s)", curVer, snap.CheckedAt.Format("15:04:05"))
		}
	case updater.StatusAvailable:
		if snap.Release != nil {
			badgeText = l.Tf("发现新版本 %s", "Update %s Available", snap.Release.Version)
			badgeColor = t.Accent
			detailText = l.Tf("当前 %s → 最新 %s · 支持 SHA-256 校验与原地替换重启", "Current %s → Latest %s · SHA-256 verified in-place update", curVer, snap.Release.Version)
		}
	case updater.StatusDownloading:
		pct := int(math.Round(float64(snap.Progress.Percent * 100)))
		badgeText = l.Tf("更新中 %d%%", "Updating %d%%", pct)
		badgeColor = t.Accent
		switch snap.Progress.Stage {
		case "verifying":
			detailText = l.T("正在校验安装包 SHA-256 完整性…", "Verifying SHA-256 checksum…")
		case "extracting":
			detailText = l.T("正在解压新版程序…", "Extracting new binary…")
		case "installing":
			detailText = l.T("正在原子替换并准备重启…", "Swapping binary and preparing restart…")
		default:
			if snap.Progress.Total > 0 {
				detailText = l.Tf("正在下载：%.1f MB / %.1f MB", "Downloading: %.1f MB / %.1f MB",
					float64(snap.Progress.Downloaded)/(1024*1024),
					float64(snap.Progress.Total)/(1024*1024))
			} else {
				detailText = l.Tf("正在下载：%.1f MB", "Downloading: %.1f MB", float64(snap.Progress.Downloaded)/(1024*1024))
			}
		}
	case updater.StatusReadyToRestart:
		badgeText = l.T("准备重启", "Restarting")
		badgeColor = t.Success
		detailText = l.T("新版本已就绪，正在自动重启…", "Update installed, relaunching…")
	case updater.StatusError:
		badgeText = l.T("检查/更新失败", "Update Failed")
		badgeColor = t.Danger
		if snap.Error != "" {
			detailText = snap.Error
		}
	}

	ui.Column(c).FillWidth().Gap(10).Padding(12).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Update).FontSize(fs + 2).TextColor(t.Accent)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, l.T("软件更新（GitHub Releases）", "Software Updates (GitHub Releases)")).FontSize(fs + 0.5).Bold().TextColor(t.Text)
					ui.Text(c, badgeText).FontSize(fonts.UITypeScale(fs).Micro).Bold().Padding(2, 8).Radius(999).
						Background(badgeColor.Alpha(0.14)).TextColor(badgeColor)
				})
				ui.Text(c, detailText).FontSize(fs - 1).TextColor(t.TextMuted)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				switch snap.Status {
				case updater.StatusDownloading:
					if ui.Button(c.Key("sv-upd-cancel"), l.T("取消", "Cancel")).FontSize(fs-0.5).Padding(5, 11).Radius(8).Clicked() && p.OnCancelUpdate != nil {
						p.OnCancelUpdate()
					}
				case updater.StatusAvailable:
					if ui.PrimaryButton(c.Key("sv-upd-install"), l.T("立即更新并重启", "Update & Restart")).FontSize(fs-0.5).Padding(5, 12).Radius(8).Clicked() && p.OnInstallUpdate != nil {
						p.OnInstallUpdate()
					}
					if ui.Button(c.Key("sv-upd-notes"), l.T("查看更新说明", "Release Notes")).FontSize(fs-0.5).Padding(5, 10).Radius(8).Clicked() && p.OnOpenUpdateDialog != nil {
						p.OnOpenUpdateDialog()
					}
				case updater.StatusChecking:
					ui.Button(c.Key("sv-upd-checking"), l.T("检查中…", "Checking…")).FontSize(fs-0.5).Padding(5, 12).Radius(8).
						TextColor(t.TextMuted)
				default:
					if ui.PrimaryButton(c.Key("sv-upd-check"), l.T("检查更新", "Check for Updates")).FontSize(fs-0.5).Padding(5, 12).Radius(8).Clicked() && p.OnCheckUpdates != nil {
						p.OnCheckUpdates()
					}
				}
				if ui.Button(c.Key("sv-upd-gh"), "GitHub Releases").FontSize(fs-0.5).Padding(5, 10).Radius(8).Clicked() && p.OnOpenReleasesPage != nil {
					p.OnOpenReleasesPage()
				}
			})
		})

		if snap.Status == updater.StatusDownloading {
			pct := snap.Progress.Percent
			if pct < 0 {
				pct = 0
			} else if pct > 1 {
				pct = 1
			}
			ui.Box(c.Key("sv-upd-progress-track")).FillWidth().Height(6).Radius(3).Background(t.Border.Alpha(0.45)).Clip().Children(func() {
				if pct > 0 {
					ui.Box(c.Key("sv-upd-progress-fill")).WidthPercent(pct * 100).FillHeight().Radius(3).Background(t.Accent)
				}
			})
		}

		// 自动检查开关
		autoCheck := cfg.AutoCheckUpdates
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Padding(6, 0, 0, 0).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.55)).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, l.T("启动时自动检查 GitHub 更新", "Auto-check GitHub updates on startup")).FontSize(fs).Bold().TextColor(t.Text)
				ui.Text(c, l.T("后台静默查询新版本，不阻塞编辑器首帧启动", "Checks silently in the background without delaying startup")).FontSize(fs - 1).TextColor(t.TextMuted)
			})
			if ui.Switch(c.Key("sv-upd-auto"), &autoCheck).Changed() {
				updateCfg(p, func(x *config.Config) { x.AutoCheckUpdates = autoCheck })
			}
		})

		// 可选下载加速代理前缀
		proxyVal := cfg.UpdateProxy
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(230).Gap(1).Children(func() {
				ui.Text(c, l.T("GitHub 下载加速代理（可选）", "GitHub Download Proxy (Optional)")).FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.9))
				ui.Text(c, l.T("留空直连 GitHub，或填写镜像前缀", "Leave empty for direct, or enter mirror prefix")).FontSize(fonts.UITypeScale(fs).Micro).TextColor(t.TextMuted)
			})
			if ui.TextInput(c.Key("sv-upd-proxy"), &proxyVal).
				FontSize(fs - 0.5).Radius(7).Placeholder("https://gh-proxy.com/").Grow(1).Changed() {
				nextProxy := proxyVal
				updateCfgLive(p, func(x *config.Config) { x.UpdateProxy = nextProxy })
			}
		})
	})
}

func (s *State) renderHealth(c *ui.Context, p Props, l i18n.Lang, fs float32) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, l.T("模块健康与故障隔离", "Module Health & Fault Isolation")).FontSize(fs + 3).Bold().TextColor(t.Text)
			ui.Text(c, l.T("每个功能子模块运行在独立 safeguard 边界内，单点故障绝不影响写作", "Each submodule runs in an isolated safeguard boundary so a fault never interrupts writing")).FontSize(fs - 0.5).TextColor(t.TextMuted)
		})
		if ui.Button(c.Key("sv-health-reset-all"), l.T("一键恢复全部", "Recover All")).FontSize(fs-0.5).Padding(5, 12).Radius(8).Clicked() && p.OnResetAllModules != nil {
			p.OnResetAllModules()
		}
	})

	ui.Column(c).FillWidth().Gap(7).Children(func() {
		for _, m := range p.Health {
			mod := m
			ui.Row(c.Key("sv-mod-"+mod.Name)).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center).
				Radius(10).Background(t.Surface).Border(1, t.Border).Children(func() {
				statusText := l.T("运行正常", "Healthy")
				statusColor := t.Success
				if !mod.Healthy {
					statusText = l.Tf("已隔离 (%d)", "Isolated (%d)", mod.PanicCount)
					statusColor = t.Danger
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, mod.Name).FontSize(fs + 0.5).Bold()
					if !mod.Healthy && mod.LastError != "" {
						ui.Text(c, mod.LastError).FontSize(fs - 1).TextColor(t.Danger).SingleLine()
					}
				})
				ui.Text(c, statusText).FontSize(fs-1).Bold().Padding(2, 9).Radius(999).
					Background(statusColor.Alpha(0.14)).TextColor(statusColor)
				if !mod.Healthy {
					if ui.Button(c.Key("sv-mod-rst-"+mod.Name), l.T("恢复", "Recover")).FontSize(fs-1).Padding(3, 9).Radius(8).Clicked() && p.OnResetModule != nil {
						p.OnResetModule(mod.Name)
					}
				}
			})
		}
	})
}

// ==================== 复用小组件 ====================

type segOption struct {
	label   string
	active  bool
	onClick func()
}

func sectionTitle(c *ui.Context, title, desc string, fs float32) {
	t := c.Theme()
	ts := fonts.UITypeScale(fs)
	ui.Column(c).FillWidth().Gap(4).Padding(0, 0, 6, 0).Children(func() {
		ui.Text(c, title).FontSize(ts.Heading).Bold().TextColor(t.Text)
		ui.Text(c, desc).FontSize(ts.Caption).TextColor(t.TextMuted)
	})
}

func settingRow(c *ui.Context, title, desc string, fs float32, control func()) {
	t := c.Theme()
	ts := fonts.UITypeScale(fs)
	ui.Row(c).FillWidth().Padding(4, 0).Gap(14).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(ts.Body).Bold().TextColor(t.Text)
			if desc != "" {
				ui.Text(c, desc).FontSize(ts.Caption).TextColor(t.TextMuted)
			}
		})
		if control != nil {
			control()
		}
	})
}

func segmentedButtons(c *ui.Context, keyPrefix string, fs float32, opts []segOption) {
	t := c.Theme()
	ts := fonts.UITypeScale(fs)
	ui.Row(c).Gap(2).Padding(3).Radius(10).Background(t.Surface).Border(1, t.Border).Children(func() {
		for i, o := range opts {
			opt := o
			btn := ui.Button(c.Key(fmt.Sprintf("%s-%d", keyPrefix, i)), opt.label).
				FontSize(ts.Caption).Padding(4, 11).Radius(7).Border(0, ui.Transparent).
				Transition(uianim.ColorFade())
			if opt.active {
				btn.Background(t.Accent).TextColor(t.AccentText)
			} else {
				btn.Background(ui.Transparent).TextColor(t.TextMuted)
			}
			if btn.Clicked() && opt.onClick != nil {
				opt.onClick()
			}
		}
	})
}

func stepper(c *ui.Context, keyPrefix, value string, fs float32, onDec, onInc func()) {
	t := c.Theme()
	ts := fonts.UITypeScale(fs)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		if ui.Button(c.Key(keyPrefix+"-dec"), "−").FontSize(ts.Title).Padding(3, 10).Radius(8).Clicked() && onDec != nil {
			onDec()
		}
		ui.Text(c, value).FontSize(ts.Body).FontFeatures("tnum").Bold().TextColor(t.Text).Width(56).TextAlign(ui.Center)
		if ui.Button(c.Key(keyPrefix+"-inc"), "+").FontSize(ts.Title).Padding(3, 10).Radius(8).Clicked() && onInc != nil {
			onInc()
		}
	})
}

func updateCfg(p Props, mutate func(*config.Config)) {
	if p.OnUpdateConfig != nil {
		p.OnUpdateConfig(mutate)
	}
}

// updateCfgLive 供滑块拖动等高频（每帧）变更使用：仅更新内存配置，由宿主防抖后统一落盘；
// 宿主未提供时回退为普通即时落盘。
func updateCfgLive(p Props, mutate func(*config.Config)) {
	if p.OnUpdateConfigLive != nil {
		p.OnUpdateConfigLive(mutate)
		return
	}
	updateCfg(p, mutate)
}
