package themes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestParseAndImportVSCodeThemeJSONC(t *testing.T) {
	dir := t.TempDir()
	themeFile := filepath.Join(dir, "ocean-dark.json")
	jsonc := `{
		// VS Code comment & trailing comma test
		"name": "Oceanic Pro",
		"type": "dark",
		"colors": {
			"editor.background": "#111827",
			"editor.foreground": "#F9FAFB",
			"sideBar.background": "#0F172A",
			"textLink.foreground": "#38BDF8",
		},
		"tokenColors": [
			{ "scope": "keyword", "settings": { "foreground": "#C084FC" } },
			{ "scope": ["string", "string.quoted"], "settings": { "foreground": "#4ADE80" } },
		],
	}`
	if err := os.WriteFile(themeFile, []byte(jsonc), 0o644); err != nil {
		t.Fatal(err)
	}

	spec, err := ImportVSCodeTheme(themeFile, filepath.Join(dir, "saved"))
	if err != nil {
		t.Fatalf("ImportVSCodeTheme failed: %v", err)
	}
	if spec.Name != "Oceanic Pro" || !spec.Dark {
		t.Fatalf("unexpected imported theme spec: %+v", spec)
	}
	resolved := Resolve(spec.ID, false)
	if resolved.Name != "Oceanic Pro" {
		t.Fatalf("expected Resolve to return imported theme, got %+v", resolved)
	}
}

func TestLoadVSCodeIconThemeAndFallback(t *testing.T) {
	dir := t.TempDir()
	svgPath := filepath.Join(dir, "md.svg")
	if err := os.WriteFile(svgPath, []byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#2563EB"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	iconJSON := filepath.Join(dir, "my-icons.json")
	raw := `{
		"iconDefinitions": {
			"_md": { "iconPath": "./md.svg" }
		},
		"fileExtensions": {
			"md": "_md"
		}
	}`
	if err := os.WriteFile(iconJSON, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	pack, err := LoadVSCodeIconTheme(iconJSON)
	if err != nil || pack == nil {
		t.Fatalf("LoadVSCodeIconTheme failed: %v", err)
	}
	defer ClearCustomIconTheme()

	vis := ResolveFileIcon("README.md", false, ui.Hex("#888888"))
	if vis.Image == nil {
		t.Fatalf("expected custom SVG image from imported VS Code icon theme")
	}

	// 内置回退图标检查
	ClearCustomIconTheme()
	pyVis := ResolveFileIcon("train.py", false, ui.Hex("#888888"))
	if pyVis.SVG == nil {
		t.Fatalf("expected built-in colored SVG icon for .py")
	}

	// 二次加载同一图标包应命中精简二进制 gob 缓存并返回一致的映射结果
	pack2, err := LoadVSCodeIconTheme(iconJSON)
	if err != nil || pack2 == nil || pack2.FileExt["md"] != "_md" {
		t.Fatalf("expected second LoadVSCodeIconTheme to hit binary cache, got pack=%+v err=%v", pack2, err)
	}
}

func TestStripJSONCBytesSinglePassAndLoadCustomThemeByID(t *testing.T) {
	input := `{
		// line comment with "quotes"
		"url": "https://example.com//keep/*ok*/",
		"escaped": "a\"b, }",
		"arr": [1, 2, /* trailing comment */ ],
		"obj": {
			"k": "v", // trailing comma before comment
		},
	}`
	cleaned := stripJSONCBytes([]byte(input))
	var parsed map[string]any
	if err := json.Unmarshal(cleaned, &parsed); err != nil {
		t.Fatalf("stripJSONCBytes produced invalid JSON: %v\noutput:\n%s", err, string(cleaned))
	}
	if parsed["url"] != "https://example.com//keep/*ok*/" {
		t.Fatalf("expected URL inside string to be preserved, got %v", parsed["url"])
	}
	if parsed["escaped"] != `a"b, }` {
		t.Fatalf("expected escaped quotes inside string to be preserved, got %v", parsed["escaped"])
	}

	dir := t.TempDir()
	savedDir := filepath.Join(dir, "saved")
	thA := filepath.Join(dir, "alpha.json")
	thB := filepath.Join(dir, "beta.json")
	rawA := `{"name": "Lazy Alpha", "type": "dark", "colors": {"editor.background": "#101010", }, /* c */ }`
	rawB := `{"name": "Lazy Beta", "type": "light", "colors": {"editor.background": "#fafafa", }, }`
	if err := os.WriteFile(thA, []byte(rawA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(thB, []byte(rawB), 0o644); err != nil {
		t.Fatal(err)
	}
	specA, err := ImportVSCodeTheme(thA, savedDir)
	if err != nil {
		t.Fatal(err)
	}
	specB, err := ImportVSCodeTheme(thB, savedDir)
	if err != nil {
		t.Fatal(err)
	}

	// 清空内存缓存，验证 LoadCustomThemeByID 仅加载指定 ID 对应的那一个 JSON
	customMu.Lock()
	delete(customThemes, specA.ID)
	delete(customThemes, specB.ID)
	customMu.Unlock()

	if _, ok := LoadCustomThemeByID("light", savedDir); ok {
		t.Fatalf("builtin theme should not trigger custom theme load")
	}
	got, ok := LoadCustomThemeByID(specA.ID, savedDir)
	if !ok || got.Name != "Lazy Alpha" {
		t.Fatalf("expected LoadCustomThemeByID to load Lazy Alpha, got ok=%v spec=%+v", ok, got)
	}
	customMu.RLock()
	_, bLoaded := customThemes[specB.ID]
	customMu.RUnlock()
	if bLoaded {
		t.Fatalf("expected unrelated custom theme %q NOT to be loaded on startup", specB.ID)
	}
}

func TestWindowBackgroundCSS(t *testing.T) {
	if got := WindowBackgroundCSS("light"); got != "#F6F8FA" {
		t.Fatalf("expected #F6F8FA for light, got %q", got)
	}
	if got := WindowBackgroundCSS("dark"); got != "#262A2D" {
		t.Fatalf("expected #262A2D for dark, got %q", got)
	}
	if got := WindowBackgroundCSS("system"); got != "light-dark(#F6F8FA, #262A2D)" {
		t.Fatalf("expected light-dark(#F6F8FA, #262A2D) for system, got %q", got)
	}
}

func TestTyporaClassicBuiltinThemes(t *testing.T) {
	wantIDs := []string{
		"light", "dark", "newsprint", "vue", "lapis", "lapis-dark",
		"pixyll", "gothic", "whitey", "drake", "warm", "nord",
		"catppuccin", "tokyo", "dracula",
	}
	specs := BuiltinSpecs()
	byID := make(map[string]Spec, len(specs))
	for _, sp := range specs {
		byID[sp.ID] = sp
	}
	for _, id := range wantIDs {
		sp, ok := byID[id]
		if !ok {
			t.Fatalf("missing built-in Typora theme %q", id)
		}
		resolved := Resolve(id, false)
		if resolved.ID != id {
			t.Fatalf("Resolve(%q) returned ID %q", id, resolved.ID)
		}
		if sp.Background.A == 0 || sp.Text.A == 0 || sp.Accent.A == 0 || sp.CodeBg.A == 0 || sp.Selection.A == 0 {
			t.Fatalf("theme %q has incomplete core/selection colors: %+v", id, sp)
		}
		uiTheme := BuildUITheme(sp, "Segoe UI", 13)
		if uiTheme.Selection.A == 0 {
			t.Fatalf("theme %q BuildUITheme produced zero Selection", id)
		}
		edTheme := BuildEditorTheme(sp, uiTheme)
		if edTheme == nil || edTheme.Selection.A == 0 {
			t.Fatalf("theme %q BuildEditorTheme produced nil or zero Selection", id)
		}
	}
}

func TestResolveFileIconFolderExpandedState(t *testing.T) {
	ClearCustomIconTheme()
	closed := ResolveFileIcon("docs", true, ui.Hex("#888888"), false)
	opened := ResolveFileIcon("docs", true, ui.Hex("#888888"), true)
	if closed.SVG == nil || opened.SVG == nil || closed.SVG == opened.SVG {
		t.Fatalf("expected distinct built-in SVGs for closed vs expanded folder")
	}
}
