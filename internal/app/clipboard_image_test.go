package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/safeguard"
	"github.com/egoist/mygo/ui"
)

func withMockClipboard(t *testing.T, textFn func() string, imgFn func() []byte, pngFmtFn func() ([]byte, error), filesFn func() ([]string, error)) {
	t.Helper()
	origText := clipboardReadTextFn
	origImg := clipboardReadImageFn
	origPNG := clipboardReadPNGFormatFn
	origFiles := clipboardReadFilesFn
	clipboardReadTextFn = textFn
	clipboardReadImageFn = imgFn
	clipboardReadPNGFormatFn = pngFmtFn
	clipboardReadFilesFn = filesFn
	t.Cleanup(func() {
		clipboardReadTextFn = origText
		clipboardReadImageFn = origImg
		clipboardReadPNGFormatFn = origPNG
		clipboardReadFilesFn = origFiles
	})
}

func newTestMarkdownWindow(t *testing.T, content string) (*WindowController, *EditorTab, string) {
	t.Helper()
	ws := t.TempDir()
	mdPath := filepath.Join(ws, "note.md")
	if err := os.WriteFile(mdPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	store, _ := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	if err := ctrl.OpenFileInPlace(mdPath); err != nil {
		t.Fatalf("OpenFileInPlace failed: %v", err)
	}
	tab := ctrl.activeTab()
	if tab == nil || tab.Editor == nil {
		t.Fatalf("expected active markdown tab")
	}
	return ctrl, tab, ws
}

func TestHandleTabInputCtrlVPastesScreenshotImage(t *testing.T) {
	ctrl, tab, ws := newTestMarkdownWindow(t, "hello")
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	withMockClipboard(
		t,
		func() string { return "" },
		func() []byte { return pngBytes },
		func() ([]byte, error) { return nil, nil },
		func() ([]string, error) { return nil, nil },
	)

	prevEpoch := ctrl.assetEpoch
	handled := ctrl.handleTabInput(tab, ui.InputEvent{
		Kind: ui.InputKeyDown,
		Mods: ui.Ctrl,
		Key:  ui.KeyV,
	})
	if !handled {
		t.Fatalf("expected Ctrl+V with image in clipboard to be handled")
	}
	if ctrl.assetEpoch != prevEpoch+1 {
		t.Fatalf("expected assetEpoch incremented, got %d -> %d", prevEpoch, ctrl.assetEpoch)
	}
	got := tab.Editor.Buffer.String()
	if !strings.Contains(got, "](assets/img-") || !strings.Contains(got, ".png)") {
		t.Fatalf("expected inserted markdown image link, got %q", got)
	}
	assets, err := os.ReadDir(filepath.Join(ws, "assets"))
	if err != nil || len(assets) != 1 || filepath.Ext(assets[0].Name()) != ".png" {
		t.Fatalf("expected 1 saved .png in assets/, got %+v err=%v", assets, err)
	}
}

func TestHandleTabInputCtrlVPrefersTextWhenPresent(t *testing.T) {
	ctrl, tab, _ := newTestMarkdownWindow(t, "hello")
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00}
	withMockClipboard(
		t,
		func() string { return "copied text" },
		func() []byte { return pngBytes },
		func() ([]byte, error) { return nil, nil },
		func() ([]string, error) { return nil, nil },
	)

	if handled := ctrl.handleTabInput(tab, ui.InputEvent{
		Kind: ui.InputKeyDown,
		Mods: ui.Ctrl,
		Key:  ui.KeyV,
	}); handled {
		t.Fatalf("expected plain Ctrl+V to defer to text paste when clipboard has text")
	}
	if handled := ctrl.handleTabInput(tab, ui.InputEvent{
		Kind: ui.InputKeyDown,
		Mods: ui.Ctrl | ui.Shift,
		Key:  ui.KeyV,
	}); !handled {
		t.Fatalf("expected Ctrl+Shift+V to paste image even when clipboard also has text")
	}
	if got := tab.Editor.Buffer.String(); !strings.Contains(got, "](assets/img-") {
		t.Fatalf("expected image inserted on Ctrl+Shift+V, got %q", got)
	}
}

func TestHandleTabInputPasteCommandAndFileClipboard(t *testing.T) {
	ctrl, tab, ws := newTestMarkdownWindow(t, "")
	srcImg := filepath.Join(t.TempDir(), "snap.jpg")
	jpgBytes := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	if err := os.WriteFile(srcImg, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	withMockClipboard(
		t,
		func() string { return "" },
		func() []byte { return nil },
		func() ([]byte, error) { return nil, nil },
		func() ([]string, error) { return []string{srcImg}, nil },
	)

	if handled := ctrl.handleTabInput(tab, ui.InputEvent{
		Kind: ui.InputCommand,
		Text: "paste",
	}); !handled {
		t.Fatalf("expected InputCommand paste with copied image file to be handled")
	}
	if got := tab.Editor.Buffer.String(); !strings.Contains(got, "](assets/img-") || !strings.Contains(got, ".jpg)") {
		t.Fatalf("expected .jpg markdown image inserted, got %q", got)
	}
	assets, err := os.ReadDir(filepath.Join(ws, "assets"))
	if err != nil || len(assets) != 1 || filepath.Ext(assets[0].Name()) != ".jpg" {
		t.Fatalf("expected 1 saved .jpg in assets/, got %+v err=%v", assets, err)
	}
}

func TestDetectImageExt(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"png", []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, ".png"},
		{"jpg", []byte{0xff, 0xd8, 0xff, 0xe0}, ".jpg"},
		{"gif", []byte("GIF89a..."), ".gif"},
		{"webp", []byte("RIFF\x00\x00\x00\x00WEBP"), ".webp"},
		{"bmp", []byte{'B', 'M', 0x00}, ".bmp"},
		{"fallback", []byte("unknown"), ".png"},
	}
	for _, tc := range cases {
		if got := detectImageExt(tc.data); got != tc.want {
			t.Errorf("%s: detectImageExt = %q, want %q", tc.name, got, tc.want)
		}
	}
}
