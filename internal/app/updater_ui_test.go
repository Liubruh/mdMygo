package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/settingsview"
	"github.com/Liubruh/mdMygo/internal/updater"

	"github.com/egoist/mygo/ui"
)

func TestWindowUpdaterCheckStatusPillAndIgnore(t *testing.T) {
	prevLang := i18n.Current()
	i18n.Set(string(config.LangZH))
	defer i18n.Set(string(prevLang))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/Liubruh/mdMygo/releases/latest" {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, `{
			"tag_name": "v0.2.0",
			"name": "mdMygo v0.2.0",
			"body": "Support one-click GitHub updates",
			"html_url": "https://github.com/Liubruh/mdMygo/releases/tag/v0.2.0",
			"assets": [
				{
					"name": "mdmygo-v0.2.0-windows-amd64.zip",
					"browser_download_url": "https://example.invalid/mdmygo.zip",
					"size": 1048576
				}
			]
		}`)
	}))
	defer srv.Close()

	ctrl, store, _ := newTestController(t)
	_ = store.Update(func(c *config.Config) {
		c.Language = config.LangZH
		c.ShowSidebar = true
	})
	ctrl.Updater = updater.NewClient("Liubruh", "mdMygo", "v0.1.0")
	ctrl.Updater.APIBaseURL = srv.URL
	ctrl.Updater.GOOS = "windows"
	ctrl.Updater.GOARCH = "amd64"
	ctrl.updateMu.Lock()
	ctrl.updateSnap.CurrentVersion = "v0.1.0"
	ctrl.updateMu.Unlock()

	ctrl.CheckForUpdatesAsync(true)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ctrl.UpdateSnapshot().Status == updater.StatusAvailable {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap := ctrl.UpdateSnapshot()
	if snap.Status != updater.StatusAvailable || snap.Release == nil || snap.Release.Version != "v0.2.0" {
		t.Fatalf("expected StatusAvailable v0.2.0, got %+v", snap)
	}

	tester := ui.NewTester(ctrl.View, 1140, 760)
	tester.Frame()

	if tester.HasText("↑ 发现新版 v0.2.0") {
		t.Fatalf("expected removed bottom-bar update pill not to render")
	}

	setBtn, ok := tester.AccessByRole(ui.RoleButton, "设置 (Ctrl+,) · 发现新版 v0.2.0")
	if !ok {
		t.Fatalf("expected sidebar settings button with update badge tooltip, texts=%v", tester.Texts())
	}
	tester.ClickAt(setBtn.Bounds.X+setBtn.Bounds.W*0.5, setBtn.Bounds.Y+setBtn.Bounds.H*0.5)
	tester.Frame()
	if !ctrl.Settings.Open || ctrl.Settings.ActiveTab != settingsview.TabSystem {
		t.Fatalf("expected settings button to open TabSystem, open=%v tab=%v", ctrl.Settings.Open, ctrl.Settings.ActiveTab)
	}

	if err := tester.Click("查看更新说明"); err != nil {
		t.Fatalf("click release notes in settings failed: %v", err)
	}
	tester.Frame()

	if !ctrl.updateDialogOpen || !tester.HasText("Support one-click GitHub updates") || !tester.HasText("立即下载并安装") {
		t.Fatalf("expected update dialog with release notes and install button")
	}

	if err := tester.Click("跳过此版本"); err != nil {
		t.Fatalf("click skip version failed: %v", err)
	}
	tester.Frame()

	if ctrl.updateDialogOpen {
		t.Fatalf("expected update dialog closed after skipping version")
	}
	if got := store.Get().IgnoredVersion; got != "v0.2.0" {
		t.Fatalf("expected IgnoredVersion=v0.2.0, got %q", got)
	}
	ctrl.Settings.Close()
	tester.Frame()
	if _, stillHasUpdate := tester.AccessByRole(ui.RoleButton, "设置 (Ctrl+,) · 发现新版 v0.2.0"); stillHasUpdate {
		t.Fatalf("expected update badge tooltip cleared for ignored version")
	}
	if _, okPlain := tester.AccessByRole(ui.RoleButton, "设置 (Ctrl+,)"); !okPlain {
		t.Fatalf("expected sidebar settings button to revert to plain tooltip")
	}
}
