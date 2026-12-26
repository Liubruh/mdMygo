package themes

import (
	"encoding/json"
	"errors"
	"math"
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
	if vis.Image != nil || vis.SVG == nil {
		t.Fatalf("expected non-blocking fallback SVG on first icon lookup, got image=%v svg=%v", vis.Image != nil, vis.SVG != nil)
	}
	waitIconImageLoads()
	vis = ResolveFileIcon("README.md", false, ui.Hex("#888888"))
	if vis.Image == nil {
		t.Fatalf("expected custom SVG image from imported VS Code icon theme after async load")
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

func TestApplyPaperAndIconTone(t *testing.T) {
	darkSpec := Resolve("dracula", true)
	autoSpec := ApplyPaperAndIconTone(darkSpec, "auto", "auto")
	if !autoSpec.Dark || autoSpec.Background != darkSpec.Background {
		t.Fatalf("expected auto tone to keep theme unchanged")
	}

	lightOverDark := ApplyPaperAndIconTone(darkSpec, "light", "auto")
	if lightOverDark.Dark || lightOverDark.Accent != darkSpec.Accent {
		t.Fatalf("expected light paper over dracula to switch Dark=false and preserve Accent, got dark=%v accent=%+v", lightOverDark.Dark, lightOverDark.Accent)
	}
	if lightOverDark.Background != ui.Hex("#FFFFFF") {
		t.Fatalf("expected white paper background, got %+v", lightOverDark.Background)
	}

	sepiaOverDark := ApplyPaperAndIconTone(darkSpec, "sepia", "auto")
	if sepiaOverDark.Dark || sepiaOverDark.Accent != darkSpec.Accent {
		t.Fatalf("expected sepia paper over dracula to switch Dark=false and preserve Accent")
	}

	lightSpec := Resolve("vue", false)
	darkOverLight := ApplyPaperAndIconTone(lightSpec, "dark", "auto")
	if !darkOverLight.Dark || darkOverLight.Accent != lightSpec.Accent {
		t.Fatalf("expected dark paper over vue to switch Dark=true and preserve Accent")
	}
}

func TestIconPackLightSectionAndToneToggle(t *testing.T) {
	dir := t.TempDir()
	darkSVG := filepath.Join(dir, "md-dark.svg")
	lightSVG := filepath.Join(dir, "md-light.svg")
	if err := os.WriteFile(darkSVG, []byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#FFFFFF"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lightSVG, []byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#111111"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	iconJSON := filepath.Join(dir, "dual-icons.json")
	raw := `{
		"iconDefinitions": {
			"_md_dark": { "iconPath": "./md-dark.svg" },
			"_md_light": { "iconPath": "./md-light.svg" }
		},
		"fileExtensions": { "md": "_md_dark" },
		"light": {
			"fileExtensions": { "md": "_md_light" }
		}
	}`
	if err := os.WriteFile(iconJSON, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	pack, err := LoadVSCodeIconTheme(iconJSON)
	if err != nil || pack == nil {
		t.Fatalf("LoadVSCodeIconTheme failed: %v", err)
	}
	defer func() {
		ClearCustomIconTheme()
		SetIconTone("auto", false)
	}()

	SetIconTone("light", true)
	if IsIconToneDark() {
		t.Fatalf("expected IsIconToneDark false for light override")
	}
	_ = ResolveFileIcon("note.md", false, ui.Hex("#888888"))

	SetIconTone("dark", false)
	if !IsIconToneDark() {
		t.Fatalf("expected IsIconToneDark true for dark override")
	}
	_ = ResolveFileIcon("note.md", false, ui.Hex("#888888"))
	waitIconImageLoads()

	SetIconTone("light", true)
	lightVis := ResolveFileIcon("note.md", false, ui.Hex("#888888"))
	SetIconTone("dark", false)
	darkVis := ResolveFileIcon("note.md", false, ui.Hex("#888888"))

	if lightVis.Image == nil || darkVis.Image == nil || lightVis.Image == darkVis.Image {
		t.Fatalf("expected distinct light and dark images for VS Code icon pack")
	}

	ClearCustomIconTheme()
	SetIconTone("light", true)
	builtLight := ResolveFileIcon("doc.pdf", false, ui.Hex("#888888"))
	SetIconTone("dark", false)
	builtDark := ResolveFileIcon("doc.pdf", false, ui.Hex("#888888"))
	if builtLight.Tint == builtDark.Tint {
		t.Fatalf("expected distinct built-in icon tints for light vs dark icon tone")
	}
}

func relativeLuminance(c ui.Color) float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func contrastRatio(a, b ui.Color) float64 {
	l1 := relativeLuminance(a)
	l2 := relativeLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestBuiltinThemesMutedContrastAA(t *testing.T) {
	for _, spec := range BuiltinSpecs() {
		checks := []struct {
			name string
			fg   ui.Color
			bg   ui.Color
		}{
			{"Text/Background", spec.Text, spec.Background},
			{"Text/Surface", spec.Text, spec.Surface},
			{"TextMuted/Background", spec.TextMuted, spec.Background},
			{"TextMuted/Surface", spec.TextMuted, spec.Surface},
		}
		for _, ch := range checks {
			ratio := contrastRatio(ch.fg, ch.bg)
			if ratio < 4.5 {
				t.Errorf("theme %q (%s) contrast %.2f < 4.50 (WCAG AA)", spec.ID, ch.name, ratio)
			}
		}
	}
}

func TestLoadVSCodeIconThemeRelocatesUpgradedExtension(t *testing.T) {
	dir := t.TempDir()
	extRoot := filepath.Join(dir, "extensions")

	oldDir := filepath.Join(extRoot, "pkief.material-icon-theme-5.9.0", "dist")
	newDir := filepath.Join(extRoot, "pkief.material-icon-theme-5.41.0", "dist")
	for _, d := range []string{oldDir, newDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	raw := `{"iconDefinitions":{"_md":{"iconPath":"./md.svg"}},"fileExtensions":{"md":"_md"}}`
	if err := os.WriteFile(filepath.Join(oldDir, "material-icons.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(newDir, "material-icons.json")
	if err := os.WriteFile(wantPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	stalePath := filepath.Join(extRoot, "pkief.material-icon-theme-5.40.0", "dist", "material-icons.json")
	pack, err := LoadVSCodeIconTheme(stalePath)
	if err != nil || pack == nil {
		t.Fatalf("expected upgraded extension path to relocate cleanly, got pack=%+v err=%v", pack, err)
	}
	defer ClearCustomIconTheme()
	if pack.Path != wantPath {
		t.Fatalf("expected relocated path %q, got %q", wantPath, pack.Path)
	}

	missingPath := filepath.Join(extRoot, "unknown.icon-pack-1.0.0", "dist", "icons.json")
	if _, err := LoadVSCodeIconTheme(missingPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for missing unrelated extension, got %v", err)
	}
}
