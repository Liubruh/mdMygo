package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallStarterPluginsAndReload(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager(dir)

	n, err := mgr.InstallStarterPlugins(true)
	if err != nil {
		t.Fatalf("InstallStarterPlugins failed: %v", err)
	}
	if n != 2 {
		t.Fatalf("expected 2 starter plugins installed, got %d", n)
	}

	list := mgr.List()
	if len(list) != 2 {
		t.Fatalf("expected 2 loaded plugins, got %d", len(list))
	}

	zotero, ok := mgr.Find("zotero-cite")
	if !ok || !zotero.Enabled || len(zotero.Manifest.Commands) < 2 {
		t.Fatalf("unexpected zotero plugin: %+v", zotero)
	}
	tr, ok := mgr.Find("md-translate")
	if !ok || !tr.Enabled || len(tr.Manifest.Commands) < 2 {
		t.Fatalf("unexpected translator plugin: %+v", tr)
	}

	// 测试禁用插件
	mgr.SetDisabledList([]string{"zotero-cite"})
	zotero, _ = mgr.Find("zotero-cite")
	if zotero.Enabled {
		t.Fatalf("expected zotero-cite to be disabled")
	}
	if _, err := mgr.Execute(context.Background(), "zotero-cite", "pick-citation", Request{}, nil); err == nil {
		t.Fatalf("expected error executing disabled plugin")
	}
}

func TestExecuteCustomPluginJSONStdioProtocol(t *testing.T) {
	dir := t.TempDir()
	plugDir := filepath.Join(dir, "echo-upper")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var manifest string
	if runtime.GOOS == "windows" {
		manifest = `{
  "id": "echo-upper",
  "name": "Echo Upper",
  "version": "1.0.0",
  "entry": "powershell",
  "args": ["-NoProfile", "-Command", "$raw = [Console]::In.ReadToEnd(); $req = $raw | ConvertFrom-Json; $out = @{ ok = $true; action = 'replace_selection'; text = ($req.document.selection.ToUpper() + ':' + $req.config.suffix); notice = 'done'; noticeType = 'success' }; $out | ConvertTo-Json -Compress"],
  "commands": [{"id": "upper", "title": "转大写"}],
  "settings": [{"key": "suffix", "label": "后缀", "default": "OK"}]
}`
	} else {
		manifest = `{
  "id": "echo-upper",
  "name": "Echo Upper",
  "version": "1.0.0",
  "entry": "sh",
  "args": ["-c", "cat >/dev/null; printf '{\"ok\":true,\"action\":\"replace_selection\",\"text\":\"HELLO:CUSTOM\",\"notice\":\"done\",\"noticeType\":\"success\"}'"],
  "commands": [{"id": "upper", "title": "转大写"}],
  "settings": [{"key": "suffix", "label": "后缀", "default": "OK"}]
}`
	}
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(dir)
	if _, err := mgr.Reload(); err != nil {
		t.Fatal(err)
	}

	resp, err := mgr.Execute(context.Background(), "echo-upper", "upper", Request{
		Document: DocumentContext{Selection: "hello"},
	}, map[string]string{"suffix": "CUSTOM"})
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if !resp.OK || resp.Action != ActionReplaceSelection || !strings.Contains(resp.Text, "HELLO:CUSTOM") {
		t.Fatalf("unexpected plugin response: %+v", resp)
	}
}

func TestDeclarativeColorPickerSlotAndColorActions(t *testing.T) {
	dir := t.TempDir()
	plugDir := filepath.Join(dir, "rosette-test")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "id": "rosette-test",
  "name": "Rosette Test",
  "version": "1.0.0",
  "uiContributions": {
    "colorPickers": [{
      "id": "main",
      "style": "rosette",
      "glowRing": true,
      "diameter": 212,
      "outerRing": ["#FF5A4E", "#4EAD75"],
      "innerRing": ["#FFE4D6"],
      "centerColor": "#FFFFFF"
    }]
  }
}`
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(dir)
	if _, err := mgr.Reload(); err != nil {
		t.Fatal(err)
	}
	plug, cp, ok := mgr.ActiveColorPicker(map[string]map[string]string{
		"rosette-test": {"glowRing": "false", "diameter": "500"},
	})
	if !ok || plug.Manifest.ID != "rosette-test" {
		t.Fatalf("expected active color picker plugin, got ok=%v plug=%+v", ok, plug)
	}
	if cp.Style != "rosette" || cp.GlowRing || cp.Diameter != 280 {
		t.Fatalf("unexpected overrides applied: %+v", cp)
	}
	if _, cpNaN, ok := mgr.ActiveColorPicker(map[string]map[string]string{
		"rosette-test": {"diameter": "NaN"},
	}); !ok || cpNaN.Diameter != 212 {
		t.Fatalf("expected NaN diameter ignored, got ok=%v cp=%+v", ok, cpNaN)
	}

	mgr.SetDisabledList([]string{"rosette-test"})
	if _, _, ok := mgr.ActiveColorPicker(nil); ok {
		t.Fatal("disabled plugin must not supply an active color picker")
	}

	var resp Response
	if err := json.Unmarshal([]byte(`{"ok":true,"action":"set_text_color","color":"#12ABEF"}`), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Action != ActionSetTextColor || resp.Color != "#12ABEF" {
		t.Fatalf("unexpected color response: %+v", resp)
	}
}

func TestBundledCozyColorPickerManifestLoads(t *testing.T) {
	pluginsDir := filepath.Join("..", "..", "plugins")
	mgr := NewManager(pluginsDir)
	if _, err := mgr.Reload(); err != nil {
		t.Fatalf("Reload bundled plugins failed: %v", err)
	}
	plug, cp, ok := mgr.ActiveColorPicker(nil)
	if !ok || plug.Manifest.ID != "cozy-color-picker" || cp.Style != "rosette" {
		t.Fatalf("expected bundled cozy-color-picker rosette active, got ok=%v plug=%+v cp=%+v", ok, plug, cp)
	}
	if len(cp.OuterRing) != 12 || len(cp.InnerRing) != 7 || cp.CenterColor != "#FFFFFF" {
		t.Fatalf("unexpected rosette ring counts: outer=%d inner=%d center=%q", len(cp.OuterRing), len(cp.InnerRing), cp.CenterColor)
	}
}
