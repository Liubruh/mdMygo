package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/updater"

	"github.com/egoist/mygo/ui"
)

func TestWindowUpdaterCheckStatusPillAndIgnore(t *testing.T) {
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

	if !tester.HasText("↑ 发现新版 v0.2.0") {
		t.Fatalf("expected status bar update pill to render")
	}

	if err := tester.Click("↑ 发现新版 v0.2.0"); err != nil {
		t.Fatalf("click update pill failed: %v", err)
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
	if tester.HasText("↑ 发现新版 v0.2.0") {
		t.Fatalf("expected status bar pill hidden for ignored version")
	}
}
