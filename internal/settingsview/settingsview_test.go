package settingsview

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/Liubruh/mdMygo/internal/updater"

	"github.com/egoist/mygo/ui"
)

func TestListNumberingControl(t *testing.T) {
	st := New()
	st.OpenTab(TabEditor)
	cfg := config.Default()
	v := ui.NewTester(func(c *ui.Context) {
		st.View(c, Props{Config: cfg, OnUpdateConfig: func(fn func(*config.Config)) { fn(&cfg) }})
	}, 1080, 950)
	v.Frame()
	v.Frame()
	for _, label := range []string{"1. → 1.1 → 1.1.1", "1. → a. → i."} {
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if cfg.DecimalListNumbers != (label == "1. → 1.1 → 1.1.1") {
			t.Fatalf("wrong numbering mode after %q", label)
		}
	}
}

func TestBlankLineSpacingControl(t *testing.T) {
	st := New()
	st.Open = true
	st.ActiveTab = TabTypography
	cfg := config.Default()
	tester := ui.NewTester(func(c *ui.Context) {
		st.View(c, Props{Config: cfg, OnUpdateConfig: func(fn func(*config.Config)) { fn(&cfg) }})
	}, 1080, 950)
	tester.Frame()
	tester.Frame()
	for _, label := range []string{"标准", "紧凑"} {
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if cfg.CompactBlankLines != (label == "紧凑") {
			t.Fatalf("wrong blank line mode after %q", label)
		}
	}
}

func TestSettingsViewRenderAndTabs(t *testing.T) {
	st := New()
	st.Open = true
	cfg := config.Default()
	guard := safeguard.New()
	guard.Register("livepreview")

	view := func(c *ui.Context) {
		st.View(c, Props{
			Config:       cfg,
			SettingsPath: "/tmp/settings.json",
			Health:       guard.Snapshot(),
			OnUpdateConfig: func(fn func(*config.Config)) {
				fn(&cfg)
				cfg.Normalize()
			},
		})
	}

	tester := ui.NewTester(view, 900, 640)
	tester.Frame()

	if !tester.HasText("外观与主题") || !tester.HasText("字体与排版") || !tester.HasText("系统与文件") {
		t.Fatalf("expected settings categories to render")
	}

	// 切换到字体与排版
	st.ActiveTab = TabTypography
	tester.Frame()
	if !tester.HasText("正文字号") || !tester.HasText("UI 界面字号") {
		t.Fatalf("expected typography controls to render")
	}

	// 切换到系统与文件，验证同文件夹打开方式设置项可渲染并切换
	st.ActiveTab = TabSystem
	tester.Frame()
	if !tester.HasText("同文件夹下打开文件的方式") || !tester.HasText("多标签页打开") || !tester.HasText("原地替换当前页") {
		t.Fatalf("expected same-folder open mode controls to render in TabSystem")
	}
	if err := tester.Click("原地替换当前页"); err != nil {
		t.Fatalf("click 原地替换当前页 failed: %v", err)
	}
	tester.Frame()
	if cfg.SameFolderOpenMode != config.OpenModeReplace {
		t.Fatalf("expected SameFolderOpenMode to become replace, got %q", cfg.SameFolderOpenMode)
	}

	// 切换到模块健康
	st.ActiveTab = TabHealth
	tester.Frame()
	if !tester.HasText("livepreview") || !tester.HasText("运行正常") {
		t.Fatalf("expected module health row to render")
	}
}

func TestTypographyLiveFontPreviewSample(t *testing.T) {
	st := New()
	st.Open = true
	st.ActiveTab = TabTypography
	cfg := config.Default()
	cfg.FontSize = 17
	cfg.LineHeight = 1.75
	guard := safeguard.New()

	view := func(c *ui.Context) {
		st.View(c, Props{
			Config:       cfg,
			SettingsPath: "/tmp/settings.json",
			Health:       guard.Snapshot(),
			OnUpdateConfig: func(fn func(*config.Config)) {
				fn(&cfg)
				cfg.Normalize()
			},
			OnSelectFont: func(family string, isUI bool) {
				if isUI {
					cfg.UIFontFamily = family
				} else {
					cfg.FontFamily = family
				}
			},
		})
	}

	tester := ui.NewTester(view, 980, 1080)
	tester.Frame()

	// 验证在标准 1180x720 窗口下，实时字体演示样例常驻置顶在可视区域顶部（不会被下方列表滚动挤出屏幕）
	testerSmall := ui.NewTester(view, 1180, 720)
	testerSmall.Frame()
	if rPin, ok := testerSmall.Find("实时字体演示样例"); !ok || rPin.Y < 0 || rPin.Y > 180 {
		t.Fatalf("expected pinned live font preview at top of 720p viewport, ok=%v rect=%+v", ok, rPin)
	}
	if snapDir := os.Getenv("MDMYGO_SNAP_DIR"); snapDir != "" {
		_ = os.MkdirAll(snapDir, 0o755)
		if f, err := os.Create(filepath.Join(snapDir, "typography-720.png")); err == nil {
			_ = png.Encode(f, testerSmall.Image())
			_ = f.Close()
		}
	}

	// 1. 实时演示样例卡片应渲染标题、中英文样例正文以及当前字号/行高参数
	if !tester.HasText("实时字体演示样例") || !tester.HasText("优雅写作与清晰排版 · Typography Live Preview") {
		t.Fatalf("expected live typography preview card to render sample heading")
	}
	if !tester.HasText("默认无衬线字体栈 · 17px · 行高 1.75") {
		t.Fatalf("expected live typography preview card to reflect current font size and line height")
	}

	// 2. 鼠标悬停本机字体列表第一项时，应实时显示“悬停预览”标签与对应字体名及行内迷你样例
	sysFonts := fonts.DiscoverSystemFonts(false)
	if len(sysFonts) > 0 {
		firstFam := sysFonts[0].Family
		rFont, ok := tester.Find(firstFam)
		if !ok {
			t.Fatalf("expected first system font %q rendered in font list", firstFam)
		}
		if !tester.HasText("汉文字 Aa 123") {
			t.Fatalf("expected inline mini font preview sample in font list")
		}
		tester.Move(rFont.X+10, rFont.Y+rFont.H*0.5)
		tester.Frame()
		wantMeta := fmt.Sprintf("%s · 17px · 行高 1.75", firstFam)
		if !tester.HasText("悬停预览") || !tester.HasText(wantMeta) {
			t.Fatalf("expected hovered font preview badge and %q to appear immediately", wantMeta)
		}

		// 3. 点击字体列表项应应用字体，并在鼠标移开后持续展示选定字体的实时样例
		tester.ClickAt(rFont.X+10, rFont.Y+rFont.H*0.5)
		tester.Move(10, 10)
		tester.Frame()
		if cfg.FontFamily != firstFam {
			t.Fatalf("expected FontFamily updated to %q, got %q", firstFam, cfg.FontFamily)
		}
		if !tester.HasText(wantMeta) {
			t.Fatalf("expected preview card to keep showing selected font %q after pointer leaves list", wantMeta)
		}
	}

	// 4. 切换回其他设置页签后应清理悬停预览状态
	st.HoveredFont = "TempFont"
	st.ActiveTab = TabAppearance
	tester.Frame()
	if st.HoveredFont != "" {
		t.Fatalf("expected HoveredFont cleared when leaving TabTypography, got %q", st.HoveredFont)
	}
}

func TestSettingsViewLanguageSwitcher(t *testing.T) {
	st := New()
	st.Open = true
	cfg := config.Default()
	guard := safeguard.New()
	guard.Register("livepreview")

	view := func(c *ui.Context) {
		st.View(c, Props{
			Config:       cfg,
			SettingsPath: "/tmp/settings.json",
			Health:       guard.Snapshot(),
			OnUpdateConfig: func(fn func(*config.Config)) {
				fn(&cfg)
				cfg.Normalize()
			},
		})
	}

	tester := ui.NewTester(view, 980, 720)
	tester.Frame()

	// 默认简体中文
	if !tester.HasText("界面语言") || !tester.HasText("简体中文") || !tester.HasText("English") {
		t.Fatalf("expected language switcher controls in Chinese mode")
	}

	// 点击切换为 English
	if err := tester.Click("English"); err != nil {
		t.Fatalf("click English failed: %v", err)
	}
	tester.Frame()
	if cfg.Language != config.LangEN {
		t.Fatalf("expected cfg.Language to become en, got %q", cfg.Language)
	}
	if !tester.HasText("mdMygo Settings") || !tester.HasText("Appearance") || !tester.HasText("Language") {
		t.Fatalf("expected settings view to render in English after clicking English")
	}

	// 检查其他页签英文文案
	st.ActiveTab = TabSystem
	tester.Frame()
	if !tester.HasText("Open Files in Same Folder") || !tester.HasText("Open in Tabs") {
		t.Fatalf("expected TabSystem controls to render in English")
	}

	st.ActiveTab = TabHealth
	tester.Frame()
	if !tester.HasText("Module Health & Fault Isolation") || !tester.HasText("Healthy") {
		t.Fatalf("expected TabHealth controls to render in English")
	}

	// 切换回外观并点回 简体中文
	st.ActiveTab = TabAppearance
	tester.Frame()
	if err := tester.Click("简体中文"); err != nil {
		t.Fatalf("click 简体中文 failed: %v", err)
	}
	tester.Frame()
	if cfg.Language != config.LangZH {
		t.Fatalf("expected cfg.Language to become zh, got %q", cfg.Language)
	}
	if !tester.HasText("mdMygo 设置") || !tester.HasText("外观与主题") {
		t.Fatalf("expected settings view to render in Chinese after clicking 简体中文")
	}
}

func TestTypographyFontFallbackChainUI(t *testing.T) {
	sysFonts := fonts.DiscoverSystemFonts(false)
	if len(sysFonts) == 0 {
		t.Skip("no system fonts discovered")
	}
	installedFam := sysFonts[0].Family

	st := New()
	st.Open = true
	st.ActiveTab = TabTypography
	cfg := config.Default()
	cfg.FontFamily = "NonExistentPrimaryFont"
	cfg.FontFallbacks = []string{"AlsoMissingFont", installedFam}
	guard := safeguard.New()

	view := func(c *ui.Context) {
		st.View(c, Props{
			Config:       cfg,
			SettingsPath: "/tmp/settings.json",
			Health:       guard.Snapshot(),
			OnUpdateConfig: func(fn func(*config.Config)) {
				fn(&cfg)
				cfg.Normalize()
			},
			OnSelectFont: func(family string, isUI bool) {
				if isUI {
					cfg.UIFontFamily = family
				} else {
					cfg.FontFamily = family
				}
			},
		})
	}

	tester := ui.NewTester(view, 1080, 900)
	tester.Frame()

	// 向下滚动右侧内容区，使「字体回退顺序」卡片进入可视视口
	tester.Scroll(700, 350, 0, 900)
	tester.Frame()

	if !tester.HasText("字体回退顺序（未命中自动顺延）") {
		t.Fatalf("expected Font Fallback Chain card in Typography settings")
	}
	if !tester.HasText("未安装 · 将顺延") || !tester.HasText("未安装 · 跳过") {
		t.Fatalf("expected missing status badges for uninstalled primary and fallback fonts")
	}
	if !tester.HasText("已命中") || !tester.HasText("当前优先命中："+installedFam) {
		t.Fatalf("expected first-hit indicator for installed fallback %q", installedFam)
	}
	if !tester.HasText("回退 ×2") {
		t.Fatalf("expected fallback count badge in pinned preview card")
	}

	// 验证上移按钮把 installedFam 从 #2 提升到 #1
	if err := tester.Click("↑"); err != nil {
		t.Fatalf("click move up failed: %v", err)
	}
	tester.Frame()
	if len(cfg.FontFallbacks) != 2 || cfg.FontFallbacks[0] != installedFam {
		t.Fatalf("expected %q moved to first fallback slot, got %+v", installedFam, cfg.FontFallbacks)
	}

	// 验证移除按钮删掉第一个回退项
	if err := tester.Click("×"); err != nil {
		t.Fatalf("click remove failed: %v", err)
	}
	tester.Frame()
	if len(cfg.FontFallbacks) != 1 || cfg.FontFallbacks[0] != "AlsoMissingFont" {
		t.Fatalf("expected first fallback removed, remaining=%+v", cfg.FontFallbacks)
	}

	// 验证清空回退按钮
	if err := tester.Click("清空回退"); err != nil {
		t.Fatalf("click clear fallbacks failed: %v", err)
	}
	tester.Frame()
	if len(cfg.FontFallbacks) != 0 {
		t.Fatalf("expected all fallbacks cleared, got %+v", cfg.FontFallbacks)
	}

	// 验证通过手动输入框批量添加多个回退字体（含未安装字体）并自动清空输入栏
	st.FallbackInput = "MissingCustomA, " + installedFam
	tester.Frame()
	if err := tester.Click("添加回退"); err != nil {
		t.Fatalf("click add fallback failed: %v", err)
	}
	tester.Frame()
	if len(cfg.FontFallbacks) != 2 || cfg.FontFallbacks[0] != "MissingCustomA" || cfg.FontFallbacks[1] != installedFam {
		t.Fatalf("expected manual fallbacks [MissingCustomA %q], got %+v", installedFam, cfg.FontFallbacks)
	}
	if st.FallbackInput != "" {
		t.Fatalf("expected FallbackInput cleared after adding, got %q", st.FallbackInput)
	}
}

func TestSystemSoftwareUpdatesCard(t *testing.T) {
	st := New()
	st.Open = true
	st.ActiveTab = TabSystem
	cfg := config.Default()
	guard := safeguard.New()

	installClicked := false
	snap := updater.Snapshot{
		CurrentVersion: "v0.1.0",
		Status:         updater.StatusAvailable,
		Release: &updater.ReleaseInfo{
			Version: "v0.2.0",
			Name:    "v0.2.0",
			Notes:   "Auto update support",
		},
	}

	view := func(c *ui.Context) {
		st.View(c, Props{
			Config:         cfg,
			SettingsPath:   "/tmp/settings.json",
			Health:         guard.Snapshot(),
			UpdateSnapshot: snap,
			OnUpdateConfig: func(fn func(*config.Config)) {
				fn(&cfg)
				cfg.Normalize()
			},
			OnInstallUpdate: func() {
				installClicked = true
			},
		})
	}

	tester := ui.NewTester(view, 1080, 900)
	tester.Frame()

	if !tester.HasText("v0.1.0") || !tester.HasText("发现新版本 v0.2.0") || !tester.HasText("软件更新（GitHub Releases）") {
		t.Fatalf("expected software updates card with current and available version")
	}
	if err := tester.Click("立即更新并重启"); err != nil {
		t.Fatalf("click update & restart failed: %v", err)
	}
	tester.Frame()
	if !installClicked {
		t.Fatalf("expected OnInstallUpdate callback to fire")
	}
}

func TestSettingsModalAnimationsAndNavTransitions(t *testing.T) {
	st := New()
	cfg := config.Default()
	guard := safeguard.New()

	view := func(c *ui.Context) {
		st.View(c, Props{
			Config:       cfg,
			SettingsPath: "/tmp/settings.json",
			Health:       guard.Snapshot(),
			OnUpdateConfig: func(fn func(*config.Config)) {
				fn(&cfg)
				cfg.Normalize()
			},
		})
	}

	tester := ui.NewTester(view, 1080, 780)
	// Frame 1: closed -> arms ModalAnim closed state
	tester.Frame()

	// Open settings modal -> triggers entry animation & renders Appearance
	st.OpenTab(TabAppearance)
	tester.Frame()
	tester.Frame()
	if !tester.HasText("界面过渡动画") {
		t.Fatalf("expected UI Animations row in Appearance tab")
	}

	// Click nav tab 字体与排版 -> directional slide +1
	if err := tester.Click("字体与排版"); err != nil {
		t.Fatalf("click 字体与排版 nav failed: %v", err)
	}
	tester.Frame()
	if st.ActiveTab != TabTypography || st.tabDir != 1 {
		t.Fatalf("expected TabTypography with tabDir=1, got tab=%v dir=%v", st.ActiveTab, st.tabDir)
	}
	if !tester.HasText("正文字号") {
		t.Fatalf("expected typography content after tab switch")
	}

	// Click back to 外观与主题 -> directional slide -1
	if err := tester.Click("外观与主题"); err != nil {
		t.Fatalf("click 外观与主题 nav failed: %v", err)
	}
	tester.Frame()
	if st.ActiveTab != TabAppearance || st.tabDir != -1 {
		t.Fatalf("expected TabAppearance with tabDir=-1, got tab=%v dir=%v", st.ActiveTab, st.tabDir)
	}

	// Close modal
	st.Close()
	tester.Frame()
	if st.Open {
		t.Fatalf("expected settings modal closed")
	}
}

func TestSettingsViewAITabPresetsModelChipsAndTestCallback(t *testing.T) {
	prev := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prev))

	st := New()
	st.OpenTab(TabAI)
	cfg := config.Default()
	testCalled := 0
	models := []string{"qwen2.5-7b-instruct", "deepseek-r1-distill"}

	view := func(c *ui.Context) {
		st.View(c, Props{
			Config:             cfg,
			SettingsPath:       "/tmp/settings.json",
			AIStatusMessage:    "已连接，发现 2 个模型",
			AIStatusOK:         true,
			AIDiscoveredModels: models,
			OnUpdateConfig: func(fn func(*config.Config)) {
				fn(&cfg)
				cfg.Normalize()
			},
			OnTestAIConnection: func() {
				testCalled++
			},
		})
	}

	tester := ui.NewTester(view, 1100, 780)
	tester.Frame()

	if !tester.HasText("AI 助手与模型接口") || !tester.HasText("LM Studio (本地)") || !tester.HasText("自定义接口") || !tester.HasText("DeepSeek") {
		t.Fatalf("expected AI tab controls to render, texts=%v", tester.Texts())
	}

	if err := tester.Click("DeepSeek"); err != nil {
		t.Fatalf("click DeepSeek preset failed: %v", err)
	}
	tester.Frame()
	if cfg.AI.Provider != config.AIProviderDeepSeek || cfg.AI.BaseURL != "https://api.deepseek.com/v1" || cfg.AI.Model != "deepseek-chat" {
		t.Fatalf("unexpected DeepSeek preset config: %+v", cfg.AI)
	}

	if err := tester.Click("LM Studio (本地)"); err != nil {
		t.Fatalf("click LM Studio preset failed: %v", err)
	}
	tester.Frame()
	if cfg.AI.Provider != config.AIProviderLMStudio || cfg.AI.BaseURL != "http://127.0.0.1:1234/v1" {
		t.Fatalf("unexpected LM Studio preset config: %+v", cfg.AI)
	}

	if err := tester.Click("自定义接口"); err != nil {
		t.Fatalf("click Custom preset failed: %v", err)
	}
	tester.Frame()
	if cfg.AI.Provider != config.AIProviderCustom || cfg.AI.BaseURL != "http://127.0.0.1:1234/v1" {
		t.Fatalf("expected Custom preset to preserve BaseURL, got %+v", cfg.AI)
	}

	// Switching between different preset origins must clear APIKey to avoid cross-provider disclosure.
	if err := tester.Click("OpenAI"); err != nil {
		t.Fatalf("click OpenAI preset failed: %v", err)
	}
	tester.Frame()
	cfg.AI.APIKey = "sk-openai-secret"
	st.aiDraftAPIKey = "sk-openai-secret"
	st.aiLastSeenAPIKey = "sk-openai-secret"
	if err := tester.Click("DeepSeek"); err != nil {
		t.Fatalf("click DeepSeek preset after OpenAI failed: %v", err)
	}
	tester.Frame()
	if cfg.AI.APIKey != "" || st.aiDraftAPIKey != "" {
		t.Fatalf("expected APIKey cleared on cross-origin preset switch, cfg=%q draft=%q", cfg.AI.APIKey, st.aiDraftAPIKey)
	}

	if err := tester.Click("测试连接并拉取模型"); err != nil {
		t.Fatalf("click test connection failed: %v", err)
	}
	tester.Frame()
	if testCalled != 1 {
		t.Fatalf("expected OnTestAIConnection called once, got %d", testCalled)
	}

	if err := tester.Click("qwen2.5-7b-instruct"); err != nil {
		t.Fatalf("click model chip failed: %v", err)
	}
	tester.Frame()
	if cfg.AI.Model != "qwen2.5-7b-instruct" {
		t.Fatalf("expected selected model chip to update cfg.AI.Model, got %q", cfg.AI.Model)
	}

	// Typing trailing space in SystemPrompt and clearing BaseURL must not snap back mid-edit.
	// Use a taller tester so sv-ai-sysprompt is guaranteed visible without scrolling.
	tallTester := ui.NewTester(view, 1100, 1200)
	tallTester.Frame()
	if info, ok := tallTester.Access("例如：保持学术严谨语气，保留英文专业缩写"); ok {
		tallTester.ClickAt(info.Bounds.X+10, info.Bounds.Y+info.Bounds.H*0.5)
	} else {
		var inputs []ui.AccessInfo
		for _, a := range tallTester.AccessAll() {
			if a.Role == ui.RoleTextField {
				inputs = append(inputs, a)
			}
		}
		if len(inputs) == 0 {
			t.Fatalf("expected AI text inputs in accessibility tree")
		}
		last := inputs[len(inputs)-1]
		tallTester.ClickAt(last.Bounds.X+10, last.Bounds.Y+last.Bounds.H*0.5)
	}
	tallTester.Frame()
	tallTester.Type("keep academic ")
	tallTester.Frame()
	if st.aiDraftSysPrompt != "keep academic " {
		t.Fatalf("expected trailing space preserved in aiDraftSysPrompt, got %q (cfg=%q)", st.aiDraftSysPrompt, cfg.AI.SystemPrompt)
	}
	if cfg.AI.SystemPrompt != "keep academic" {
		t.Fatalf("expected normalized config to trim trailing space, got %q", cfg.AI.SystemPrompt)
	}

	st.aiDraftBaseURL = ""
	tmp := cfg
	tmp.AI.Provider = config.AIProviderLMStudio
	cfg = tmp
	cfg.AI.BaseURL = ""
	cfg.Normalize()
	st.aiLastSeenBaseURL = cfg.AI.BaseURL
	tallTester.Frame()
	if st.aiDraftBaseURL != "" {
		t.Fatalf("expected cleared aiDraftBaseURL not to snap back mid-edit, got %q", st.aiDraftBaseURL)
	}
}

func TestSettingsViewProximityAndBounds(t *testing.T) {
	prev := i18n.Current()
	i18n.Set(string(i18n.ZH))
	defer i18n.Set(string(prev))

	cfg := config.Default()
	if cfg.UIFontSize != 13 {
		t.Fatalf("expected default UIFontSize=13, got %d", cfg.UIFontSize)
	}
	guard := safeguard.New()
	guard.Register("livepreview")

	cases := []struct {
		tab    Tab
		label  string
		scroll float32
	}{
		{TabAppearance, "外观与主题", 0},
		{TabAppearance, "界面语言", 0},
		{TabAppearance, "正文纸张宽度", 900},
		{TabTypography, "字体与排版", 0},
		{TabTypography, "正文字号", 0},
		{TabAI, "AI 助手与模型接口", 0},
		{TabAI, "启用内联 AI 助手", 0},
	}
	for _, tc := range cases {
		st := New()
		st.OpenTab(tc.tab)
		tester := ui.NewTester(func(c *ui.Context) {
			st.View(c, Props{
				Config:       cfg,
				SettingsPath: "/tmp/settings.json",
				Health:       guard.Snapshot(),
				OnUpdateConfig: func(fn func(*config.Config)) {
					fn(&cfg)
					cfg.Normalize()
				},
			})
		}, 1080, 780)
		tester.Frame()
		tester.Frame()
		if tc.scroll > 0 {
			tester.Scroll(700, 350, 0, tc.scroll)
			tester.Frame()
			tester.Frame()
		}

		rect, ok := tester.Find(tc.label)
		if !ok || rect.H <= 0 || rect.W <= 0 {
			t.Fatalf("tab %v: expected visible label %q with positive bounds, ok=%v rect=%+v", tc.tab, tc.label, ok, rect)
		}
		if rect.X < 0 || rect.Y < 0 || rect.X+rect.W > 1080 || rect.Y+rect.H > 780 {
			t.Fatalf("tab %v: label %q out of 1080x780 viewport bounds: %+v", tc.tab, tc.label, rect)
		}
	}
}
