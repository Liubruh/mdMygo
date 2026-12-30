package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreSaveReloadAndNormalize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	s, err := LoadStore(path)
	if err != nil {
		t.Fatalf("LoadStore on missing file failed: %v", err)
	}
	def := s.Get()
	if !def.EnableLivePreview || def.FontSize != 15 || def.UIFontSize != 13 || def.SameFolderOpenMode != OpenModeTab ||
		def.ContentMaxWidth != 760 || !def.CompactBlankLines || def.LineHeight != 1.70 {
		t.Fatalf("unexpected default config: %+v", def)
	}

	notified := false
	s.OnChange(func(c Config) {
		notified = c.FontSize == 24 && c.UIFontSize == 18 && c.Theme == ThemeDark
	})

	if err := s.Update(func(c *Config) {
		c.Theme = ThemeDark
		c.SidebarTab = SidebarSearch // legacy value normalizes to SidebarOutline
		c.FontSize = 99              // clamp to 24
		c.UIFontSize = 40            // clamp to 18
		c.FontFamily = "LXGW WenKai"
		c.UIFontFamily = "Segoe UI"
	}); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if !notified {
		t.Fatalf("expected OnChange callback with normalized config")
	}
	if s.Get().SidebarTab != SidebarOutline {
		t.Fatalf("expected legacy SidebarSearch normalized to SidebarOutline, got %q", s.Get().SidebarTab)
	}

	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if reloaded.Get().FontSize != 24 || reloaded.Get().UIFontSize != 18 || reloaded.Get().FontFamily != "LXGW WenKai" {
		t.Fatalf("unexpected reloaded config: %+v", reloaded.Get())
	}
}

func TestStoreHotReloadDetectsExternalEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(c *Config) { c.FontSize = 15 }); err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	defer close(stop)

	reloadedCh := make(chan Config, 1)
	s.StartHotReload(30*time.Millisecond, stop, func(cfg Config) {
		reloadedCh <- cfg
	}, nil)

	// 模拟外部修改 settings.json
	time.Sleep(40 * time.Millisecond)
	if err := os.WriteFile(path, []byte(`{"theme":"dark","fontSize":19,"uiFontSize":14}`), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case cfg := <-reloadedCh:
		if cfg.Theme != ThemeDark || cfg.FontSize != 19 || cfg.UIFontSize != 14 {
			t.Fatalf("unexpected hot-reloaded config: %+v", cfg)
		}
	case <-time.After(1500 * time.Millisecond):
		t.Fatalf("timed out waiting for hot-reload callback")
	}
}

func TestStoreCorruptedJSONFallsBackToDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := LoadStore(path)
	if err == nil {
		t.Fatalf("expected error on broken json")
	}
	if s.Get().FontSize != Default().FontSize {
		t.Fatalf("expected fallback default config, got %+v", s.Get())
	}
}

func TestWorkspacesAndReadingShelfPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	p1 := filepath.Join(dir, "projA")
	p2 := filepath.Join(dir, "projB")
	rm1 := filepath.Join(p1, "README.md")
	rm2 := filepath.Join(p2, "crates", "core", "README.md")

	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Get().FileViewMode != FileViewDocs {
		t.Fatalf("expected default FileViewMode=docs, got %q", s.Get().FileViewMode)
	}

	if err := s.Update(func(c *Config) {
		c.FileViewMode = FileViewReadme
		c.AddWorkspaceRoot(p1)
		c.AddWorkspaceRoot(p2)
		c.AddWorkspaceRoot(p1) // 重复路径去重
		c.AddReadingShelfItem(rm1, "Project A", ShelfGroupReading)
		c.AddReadingShelfItem(rm2, "Core Engine", ShelfGroupRef)
		c.UpdateReadingProgress(rm1, "Project A", 320.5, 48, 1700000100)
		c.MoveReadingShelfItem(rm2, "Core Engine", ShelfGroupReading, rm1)
	}); err != nil {
		t.Fatal(err)
	}

	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := reloaded.Get()
	if cfg.FileViewMode != FileViewReadme {
		t.Fatalf("expected persisted FileViewMode=readme, got %q", cfg.FileViewMode)
	}
	roots := cfg.ActiveWorkspaceRoots()
	if len(roots) != 2 {
		t.Fatalf("expected 2 deduplicated workspace roots, got %v", roots)
	}
	if len(cfg.ReadingShelf) != 2 {
		t.Fatalf("expected 2 reading shelf items, got %+v", cfg.ReadingShelf)
	}
	// rm2 被拖到 rm1 之前且移到 reading 组
	if cfg.ReadingShelf[0].Path != filepath.Clean(rm2) || cfg.ReadingShelf[0].Group != ShelfGroupReading {
		t.Fatalf("unexpected shelf order/group after MoveReadingShelfItem: %+v", cfg.ReadingShelf)
	}
	if cfg.ReadingShelf[1].Progress != 48 || cfg.ReadingShelf[1].ScrollY != 320.5 {
		t.Fatalf("expected preserved reading progress, got %+v", cfg.ReadingShelf[1])
	}

	// 测试新建/切换/移除项目与重置进度
	if err := reloaded.Update(func(c *Config) {
		c.ResetReadingProgress(rm1)
		c.RemoveWorkspaceRoot(p1)
		ws2 := c.CreateWorkspace("学习笔记", []string{p2})
		if !c.SwitchWorkspace(ws2.ID) {
			t.Fatalf("SwitchWorkspace failed")
		}
	}); err != nil {
		t.Fatal(err)
	}
	cfg2 := reloaded.Get()
	if _, item := cfg2.FindReadingShelfItem(rm1); item == nil || item.Progress != 0 || item.ScrollY != 0 {
		t.Fatalf("expected reset reading progress, got %+v", item)
	}
	if ws := cfg2.ActiveWorkspace(); ws == nil || ws.Name != "学习笔记" || len(ws.Roots) != 1 {
		t.Fatalf("unexpected active workspace: %+v", ws)
	}
}

func TestLanguageConfigNormalizeAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Get().Language != LangZH {
		t.Fatalf("expected default Language=zh, got %q", s.Get().Language)
	}

	if err := s.Update(func(c *Config) {
		c.Language = LanguageMode("en-US")
	}); err != nil {
		t.Fatal(err)
	}
	if s.Get().Language != LangEN {
		t.Fatalf("expected normalized Language=en, got %q", s.Get().Language)
	}

	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Get().Language != LangEN {
		t.Fatalf("expected persisted Language=en, got %q", reloaded.Get().Language)
	}

	if err := reloaded.Update(func(c *Config) {
		c.Language = LanguageMode("invalid")
	}); err != nil {
		t.Fatal(err)
	}
	if reloaded.Get().Language != LangZH {
		t.Fatalf("expected fallback Language=zh, got %q", reloaded.Get().Language)
	}
}

func TestFontFallbacksAndCustomFontPathsPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(c *Config) {
		c.FontFamily = "  MissingFont  "
		c.FontFallbacks = []string{" ", "Consolas", "consolas", "Microsoft YaHei"}
		c.UIFontFallbacks = []string{"Segoe UI", "segoe ui", ""}
		c.CustomFontPaths = []string{" C:\\fonts\\a.ttf ", "C:\\fonts\\a.ttf", "C:\\fonts\\b.otf"}
	}); err != nil {
		t.Fatal(err)
	}

	got := s.Get()
	if got.FontFamily != "MissingFont" {
		t.Fatalf("expected trimmed FontFamily, got %q", got.FontFamily)
	}
	if len(got.FontFallbacks) != 2 || got.FontFallbacks[0] != "Consolas" || got.FontFallbacks[1] != "Microsoft YaHei" {
		t.Fatalf("unexpected normalized FontFallbacks: %+v", got.FontFallbacks)
	}
	if len(got.UIFontFallbacks) != 1 || got.UIFontFallbacks[0] != "Segoe UI" {
		t.Fatalf("unexpected normalized UIFontFallbacks: %+v", got.UIFontFallbacks)
	}
	if len(got.CustomFontPaths) != 2 {
		t.Fatalf("unexpected normalized CustomFontPaths: %+v", got.CustomFontPaths)
	}

	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rc := reloaded.Get()
	if len(rc.FontFallbacks) != 2 || rc.FontFallbacks[0] != "Consolas" || rc.FontFallbacks[1] != "Microsoft YaHei" {
		t.Fatalf("unexpected persisted FontFallbacks: %+v", rc.FontFallbacks)
	}
	if len(rc.CustomFontPaths) != 2 {
		t.Fatalf("unexpected persisted CustomFontPaths: %+v", rc.CustomFontPaths)
	}
}

func TestUpdateConfigDefaultsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Get().AutoCheckUpdates {
		t.Fatalf("expected AutoCheckUpdates to default to true")
	}
	if s.Get().IgnoredVersion != "" || s.Get().UpdateProxy != "" {
		t.Fatalf("expected empty IgnoredVersion and UpdateProxy by default, got %+v", s.Get())
	}

	if err := s.Update(func(c *Config) {
		c.AutoCheckUpdates = false
		c.IgnoredVersion = "  v0.2.0  "
		c.UpdateProxy = "  https://gh-proxy.com/  "
	}); err != nil {
		t.Fatal(err)
	}

	got := s.Get()
	if got.AutoCheckUpdates {
		t.Fatalf("expected AutoCheckUpdates to be false")
	}
	if got.IgnoredVersion != "v0.2.0" || got.UpdateProxy != "https://gh-proxy.com/" {
		t.Fatalf("expected trimmed IgnoredVersion and UpdateProxy, got %+v", got)
	}

	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rc := reloaded.Get()
	if rc.AutoCheckUpdates {
		t.Fatalf("expected persisted AutoCheckUpdates=false")
	}
	if rc.IgnoredVersion != "v0.2.0" || rc.UpdateProxy != "https://gh-proxy.com/" {
		t.Fatalf("unexpected reloaded update settings: %+v", rc)
	}
}

func TestUIAnimationsDefaultAndBackwardCompatibility(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	// 1. Missing settings file defaults UIAnimations to true
	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Get().UIAnimations {
		t.Fatalf("expected UIAnimations to default to true")
	}

	// 2. Old JSON without uiAnimations field preserves default true on load & hot reload
	if err := os.WriteFile(path, []byte(`{"theme":"dark","fontSize":16}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Get().UIAnimations {
		t.Fatalf("expected missing uiAnimations in legacy JSON to preserve default true")
	}

	// 3. Explicit false persists cleanly
	if err := loaded.Update(func(c *Config) {
		c.UIAnimations = false
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Get().UIAnimations {
		t.Fatalf("expected persisted UIAnimations=false")
	}
}

func TestPDFConfigDefaultsAndNormalize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Get().PDFPaperFilter != "original" || s.Get().PDFDefaultZoom != 1.0 || s.Get().PDFDefaultLayout != "single" {
		t.Fatalf("unexpected PDF defaults: %+v", s.Get())
	}
	if err := s.Update(func(c *Config) {
		c.PDFPaperFilter = "SEPIA"
		c.PDFDefaultZoom = 9.0
		c.PDFDefaultLayout = "invalid"
		c.PDFiumPath = "  C:/libs/pdfium.dll  "
	}); err != nil {
		t.Fatal(err)
	}
	got := s.Get()
	if got.PDFPaperFilter != "sepia" || got.PDFDefaultZoom != 3.0 || got.PDFDefaultLayout != "single" || got.PDFiumPath != "C:/libs/pdfium.dll" {
		t.Fatalf("unexpected normalized PDF config: %+v", got)
	}
}

func TestPaperAndIconToneDefaultsAndNormalize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Get().PaperTone != "auto" || s.Get().IconTone != "auto" {
		t.Fatalf("expected auto defaults for PaperTone/IconTone, got paper=%q icon=%q", s.Get().PaperTone, s.Get().IconTone)
	}
	if err := s.Update(func(c *Config) {
		c.PaperTone = " SEPIA "
		c.IconTone = " DARK "
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(); got.PaperTone != "sepia" || got.IconTone != "dark" {
		t.Fatalf("expected normalized sepia/dark, got paper=%q icon=%q", got.PaperTone, got.IconTone)
	}
	if err := s.Update(func(c *Config) {
		c.PaperTone = "invalid"
		c.IconTone = "unknown"
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(); got.PaperTone != "auto" || got.IconTone != "auto" {
		t.Fatalf("expected fallback auto, got paper=%q icon=%q", got.PaperTone, got.IconTone)
	}
}

func TestAnnotationColorAndPDFToolbarScalePersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Get().AnnotationColor != "yellow" || s.Get().PDFToolbarScale != 1.0 {
		t.Fatalf("unexpected defaults: color=%q scale=%v", s.Get().AnnotationColor, s.Get().PDFToolbarScale)
	}
	if err := s.Update(func(c *Config) {
		c.AnnotationColor = " BLUE "
		c.PDFToolbarScale = 1.4
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get(); got.AnnotationColor != "blue" || got.PDFToolbarScale != 1.4 {
		t.Fatalf("unexpected reloaded values: color=%q scale=%v", got.AnnotationColor, got.PDFToolbarScale)
	}
	if err := reloaded.Update(func(c *Config) {
		c.AnnotationColor = "invalid"
		c.PDFToolbarScale = 5.0
	}); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get(); got.AnnotationColor != "yellow" || got.PDFToolbarScale != 1.6 {
		t.Fatalf("expected clamped fallback values, got color=%q scale=%v", got.AnnotationColor, got.PDFToolbarScale)
	}
	if err := reloaded.Update(func(c *Config) {
		c.AnnotationColor = " #12abef "
	}); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get().AnnotationColor; got != "#12ABEF" {
		t.Fatalf("expected custom hex AnnotationColor persisted, got %q", got)
	}
}

func TestCollapsedProjectsAndShelfCollapsedPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Get().CollapsedProjects) != 0 || s.Get().ShelfCollapsed {
		t.Fatalf("expected empty CollapsedProjects and ShelfCollapsed=false by default")
	}
	if err := s.Update(func(c *Config) {
		c.CollapsedProjects = []string{"  D:/projA ", "D:/projA", "D:/projB"}
		c.ShelfCollapsed = true
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Get()
	if !got.ShelfCollapsed || len(got.CollapsedProjects) != 2 || got.CollapsedProjects[0] != "D:/projA" || got.CollapsedProjects[1] != "D:/projB" {
		t.Fatalf("unexpected persisted sidebar collapse state: %+v", got)
	}
}

func TestLibraryConfigSetActiveNormalizeCloneAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	lib1 := filepath.Join(dir, "LibraryA")
	lib2 := filepath.Join(dir, "LibraryB")

	s, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(c *Config) {
		c.SetActiveLibrary(lib1)
		c.SetActiveLibrary(lib2)
		c.SetActiveLibrary(lib1)
	}); err != nil {
		t.Fatal(err)
	}

	got := s.Get()
	if got.ActiveLibraryRoot() != filepath.Clean(lib1) {
		t.Fatalf("expected ActiveLibraryRoot=%q, got %q", lib1, got.ActiveLibraryRoot())
	}
	if len(got.Libraries) != 2 || got.Libraries[0] != filepath.Clean(lib1) || got.Libraries[1] != filepath.Clean(lib2) {
		t.Fatalf("unexpected Libraries order/dedup: %+v", got.Libraries)
	}
	if got.PrimaryWorkspaceRoot() != filepath.Clean(lib1) {
		t.Fatalf("expected PrimaryWorkspaceRoot=%q, got %q", lib1, got.PrimaryWorkspaceRoot())
	}

	cloned := got.Clone()
	cloned.Libraries[0] = "mutated"
	if got.Libraries[0] == "mutated" {
		t.Fatalf("expected Clone to deep-copy Libraries")
	}

	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rc := reloaded.Get()
	if rc.ActiveLibraryRoot() != filepath.Clean(lib1) || len(rc.Libraries) != 2 {
		t.Fatalf("unexpected reloaded library config: %+v", rc)
	}
}

func TestAIConfigDefaultsLegacyAndNormalize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	// 1. Default values (disabled by default, LM Studio endpoint ready once enabled)
	s, err := LoadStore(path)
	if err != nil {
		t.Fatalf("LoadStore failed: %v", err)
	}
	def := s.Get().AI
	if def.Enabled || def.Provider != AIProviderLMStudio || def.BaseURL != "http://127.0.0.1:1234/v1" || def.TimeoutSeconds != 120 {
		t.Fatalf("unexpected default AI config: %+v", def)
	}
	if def.Temperature != 0.3 {
		t.Fatalf("expected default Temperature 0.3, got %v", def.Temperature)
	}

	// 2. Legacy settings.json without "ai" safely inherits defaults (Enabled: false)
	legacyPath := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(legacyPath, []byte(`{"theme":"dark","fontSize":16}`), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyStore, err := LoadStore(legacyPath)
	if err != nil {
		t.Fatalf("LoadStore legacy failed: %v", err)
	}
	legacyAI := legacyStore.Get().AI
	if legacyAI.Enabled || legacyAI.Provider != AIProviderLMStudio || legacyAI.BaseURL != "http://127.0.0.1:1234/v1" {
		t.Fatalf("expected legacy JSON to inherit AI defaults, got %+v", legacyAI)
	}

	// 3. Persist & reload custom OpenAI-compatible endpoint with explicit temperature 0
	if err := s.Update(func(c *Config) {
		c.AI = AIConfig{
			Enabled:        true,
			Provider:       AIProviderCustom,
			BaseURL:        "  https://proxy.example.com/v1  ",
			APIKey:         "  ${MY_API_KEY}  ",
			Model:          "  gpt-4o-mini  ",
			Temperature:    0.0,
			TimeoutSeconds: 999,
			SystemPrompt:   "  Be concise.  ",
		}
	}); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	got := reloaded.Get().AI
	if !got.Enabled || got.Provider != AIProviderCustom || got.BaseURL != "https://proxy.example.com/v1" || got.APIKey != "${MY_API_KEY}" || got.Model != "gpt-4o-mini" {
		t.Fatalf("unexpected persisted custom AI config: %+v", got)
	}
	if got.Temperature != 0.0 || got.TimeoutSeconds != 600 || got.SystemPrompt != "Be concise." {
		t.Fatalf("unexpected normalized AI params: %+v", got)
	}

	// 4. Normalize fills provider default BaseURL, clamps negative temp & low timeout, infers custom provider
	cfg := Default()
	cfg.AI = AIConfig{
		Provider:       "unknown",
		BaseURL:        "http://my-host:8000/v1",
		Temperature:    -0.5,
		TimeoutSeconds: 3,
	}
	cfg.Normalize()
	if cfg.AI.Provider != AIProviderCustom || cfg.AI.Temperature != 0.3 || cfg.AI.TimeoutSeconds != 10 {
		t.Fatalf("unexpected normalized unknown-with-url AI config: %+v", cfg.AI)
	}

	cfgDS := Default()
	cfgDS.AI = AIConfig{
		Provider:       AIProviderDeepSeek,
		BaseURL:        "",
		Temperature:    5.0,
		TimeoutSeconds: 0,
	}
	cfgDS.Normalize()
	if cfgDS.AI.BaseURL != "https://api.deepseek.com/v1" || cfgDS.AI.Temperature != 1.5 || cfgDS.AI.TimeoutSeconds != 120 {
		t.Fatalf("unexpected normalized DeepSeek AI config: %+v", cfgDS.AI)
	}
}

func TestEmptyWorkspaceDoesNotFallbackToStaleLastWorkspace(t *testing.T) {
	libDir := filepath.Join(t.TempDir(), "mdMygo Library")
	p1 := filepath.Join(t.TempDir(), "projA")

	cfg := Default()
	cfg.SetActiveLibrary(libDir)
	emptyWS := cfg.CreateWorkspace("Empty", nil)
	if cfg.LastWorkspace != "" {
		t.Fatalf("expected LastWorkspace cleared on creating empty workspace, got %q", cfg.LastWorkspace)
	}
	if !cfg.SwitchWorkspace(emptyWS.ID) {
		t.Fatal("expected SwitchWorkspace to succeed")
	}
	if cfg.LastWorkspace != "" {
		t.Fatalf("expected LastWorkspace cleared on switching to empty workspace, got %q", cfg.LastWorkspace)
	}
	if roots := cfg.ActiveWorkspaceRoots(); len(roots) != 0 {
		t.Fatalf("expected no fallback roots for empty active workspace, got %v", roots)
	}

	wsWithRoot := cfg.CreateWorkspace("NonEmpty", []string{p1})
	if !cfg.SwitchWorkspace(wsWithRoot.ID) {
		t.Fatal("expected SwitchWorkspace to non-empty workspace to succeed")
	}
	cfg.LastWorkspace = libDir
	if !cfg.RemoveWorkspaceRoot(p1) {
		t.Fatal("expected RemoveWorkspaceRoot to remove p1")
	}
	if cfg.LastWorkspace != "" || len(cfg.ActiveWorkspaceRoots()) != 0 {
		t.Fatalf("expected LastWorkspace and roots cleared after removing last root, last=%q roots=%v", cfg.LastWorkspace, cfg.ActiveWorkspaceRoots())
	}
	cfg.LastWorkspace = libDir
	if roots := cfg.ActiveWorkspaceRoots(); len(roots) != 0 {
		t.Fatalf("expected empty active workspace to ignore stale LastWorkspace, got %v", roots)
	}
	cfg.LastWorkspace = ""

	if !cfg.DeleteWorkspace(wsWithRoot.ID) {
		t.Fatal("expected DeleteWorkspace(wsWithRoot) to succeed")
	}
	if cfg.LastWorkspace != "" {
		t.Fatalf("expected LastWorkspace cleared when switching to empty workspace on delete, got %q", cfg.LastWorkspace)
	}
	if !cfg.DeleteWorkspace(emptyWS.ID) {
		t.Fatal("expected DeleteWorkspace(emptyWS) to succeed")
	}
	if cfg.ActiveWorkspaceID != "" || cfg.LastWorkspace != "" {
		t.Fatalf("expected ActiveWorkspaceID and LastWorkspace cleared after deleting last workspace, id=%q last=%q", cfg.ActiveWorkspaceID, cfg.LastWorkspace)
	}

	// Legacy config without named workspaces still falls back to LastWorkspace.
	legacy := Default()
	legacy.LastWorkspace = libDir
	if roots := legacy.ActiveWorkspaceRoots(); len(roots) != 1 || roots[0] != filepath.Clean(libDir) {
		t.Fatalf("expected legacy LastWorkspace fallback, got %v", roots)
	}
}
