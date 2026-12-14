package app

import (
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"

	"github.com/egoist/mygo/ui"
)

func assertAccessNames(t *testing.T, tester *ui.Tester, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, ok := tester.Access(n); !ok {
			t.Fatalf("expected accessible element %q, texts=%v", n, tester.Texts())
		}
	}
}

func TestAppLanguageSwitchSettingsAndPalette(t *testing.T) {
	defer i18n.Set(string(config.LangZH))

	ctrl, store, _ := newTestController(t)
	tester := ui.NewTester(ctrl.View, 1180, 780)
	tester.Frame()

	// 1. 默认简体中文界面（侧边栏主标签为纯图标 + 本地化无障碍名）
	if got := store.Get().Language; got != config.LangZH {
		t.Fatalf("expected default language %q, got %q", config.LangZH, got)
	}
	assertAccessNames(t, tester, "大纲", "文件")
	if _, ok := tester.AccessByRole(ui.RoleTab, "搜索"); ok {
		t.Fatalf("expected 搜索 tab removed from sidebar")
	}

	// 2. 通过 Ctrl+, 打开可视化设置画面，点击 English 切换界面语言
	tester.Key(ui.Ctrl, ui.KeyComma)
	tester.Frame()
	if !ctrl.Settings.Open {
		t.Fatalf("expected Ctrl+, to open settings view")
	}
	if !tester.HasText("界面语言") || !tester.HasText("English") {
		t.Fatalf("expected language switcher in Appearance settings tab")
	}
	if err := tester.Click("English"); err != nil {
		t.Fatalf("click English failed: %v", err)
	}
	tester.Frame()

	if got := store.Get().Language; got != config.LangEN {
		t.Fatalf("expected persisted language %q, got %q", config.LangEN, got)
	}
	if !tester.HasText("Language") || !tester.HasText("Appearance") || !tester.HasText("Typography") {
		t.Fatalf("expected Settings view to switch to English immediately")
	}

	// 关闭设置画面，验证主界面侧边栏图标标签名切换为英文
	ctrl.Settings.Close()
	tester.Frame()
	assertAccessNames(t, tester, "Outline", "Files")
	if _, ok := tester.AccessByRole(ui.RoleTab, "Search"); ok {
		t.Fatalf("expected Search tab removed from sidebar")
	}

	// 3. 验证命令面板（Ctrl+Shift+P）英文文案与「Switch Interface Language」二级钻取切回中文
	tester.Key(ui.Ctrl|ui.Shift, ui.KeyP)
	tester.Frame()
	if !ctrl.Palette.Open {
		t.Fatalf("expected Ctrl+Shift+P to open Quick Pick")
	}
	if !tester.HasText("Open Visual Settings") || !tester.HasText("Switch Interface Language") {
		t.Fatalf("expected English commands in Quick Pick palette")
	}

	if err := tester.Click("Switch Interface Language (English / 简体中文)"); err != nil {
		t.Fatalf("click Switch Interface Language failed: %v", err)
	}
	tester.Frame()
	if !tester.HasText("Select Interface Language") || !tester.HasText("简体中文") || !tester.HasText("English") {
		t.Fatalf("expected language choices in palette picker step")
	}
	if err := tester.Click("简体中文"); err != nil {
		t.Fatalf("click 简体中文 in palette failed: %v", err)
	}
	tester.Frame()

	if got := store.Get().Language; got != config.LangZH {
		t.Fatalf("expected language to switch back to %q, got %q", config.LangZH, got)
	}
	assertAccessNames(t, tester, "大纲", "文件")
}
