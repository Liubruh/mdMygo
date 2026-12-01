package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareVersionsAndIsNewer(t *testing.T) {
	cases := []struct {
		cur, lat string
		newer    bool
	}{
		{"v0.1.0", "v0.2.0", true},
		{"0.1.0", "v0.1.1", true},
		{"v0.1.9", "v0.1.10", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.3.0", "v0.2.9", false},
		{"v0.2.0-beta.1", "v0.2.0", true},
		{"v0.2.0", "v0.2.0-beta.1", false},
		{"v0.2.0-alpha.1", "v0.2.0-beta.1", true},
		{"dev", "v0.1.0", true},
		{"", "v0.1.0", true},
		{"v0.1.0", "invalid", false},
	}
	for _, tc := range cases {
		if got := IsNewer(tc.cur, tc.lat); got != tc.newer {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.cur, tc.lat, got, tc.newer)
		}
	}
	if !SameVersion("v0.2.0", "0.2.0") || SameVersion("v0.2.0", "v0.2.1") {
		t.Fatalf("SameVersion failed")
	}
}

func TestApplyProxyURL(t *testing.T) {
	raw := "https://github.com/Liubruh/mdMygo/releases/download/v0.2.0/a.zip"
	if got := ApplyProxyURL("", raw); got != raw {
		t.Fatalf("empty proxy changed url: %s", got)
	}
	if got := ApplyProxyURL("not-a-url", raw); got != raw {
		t.Fatalf("invalid proxy changed url: %s", got)
	}
	if got := ApplyProxyURL("https://gh-proxy.com", raw); got != "https://gh-proxy.com/"+raw {
		t.Fatalf("unexpected proxied url without slash: %s", got)
	}
	if got := ApplyProxyURL("  https://gh-proxy.com/  ", raw); got != "https://gh-proxy.com/"+raw {
		t.Fatalf("unexpected proxied url with slash: %s", got)
	}
}

func TestParseWaitPIDArg(t *testing.T) {
	if got := ParseWaitPIDArg([]string{"--foo", "--wait-pid=4321", "note.md"}); got != 4321 {
		t.Fatalf("expected 4321, got %d", got)
	}
	if got := ParseWaitPIDArg([]string{"--wait-pid", "9876"}); got != 9876 {
		t.Fatalf("expected 9876, got %d", got)
	}
	if got := ParseWaitPIDArg([]string{"--wait-pid=-5", "file.md"}); got != 0 {
		t.Fatalf("expected 0 for negative pid, got %d", got)
	}
}

func TestCheckLatest(t *testing.T) {
	t.Run("newer release and platform asset matching", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/repos/Liubruh/mdMygo/releases/latest" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(ghReleasePayload{
				TagName: "v0.2.0",
				Name:    "mdMygo v0.2.0",
				Body:    "- Added auto updater",
				HTMLURL: "https://github.com/Liubruh/mdMygo/releases/tag/v0.2.0",
				Assets: []ghAssetPayload{
					{Name: "mdmygo-v0.2.0-windows-amd64.zip", BrowserDownloadURL: "http://example/win64.zip", Size: 100},
					{Name: "mdmygo-v0.2.0-darwin-arm64.tar.gz", BrowserDownloadURL: "http://example/macarm.tar.gz", Size: 90},
					{Name: "mdmygo-v0.2.0-linux-amd64.tar.gz", BrowserDownloadURL: "http://example/lin64.tar.gz", Size: 80},
					{Name: "checksums.txt", BrowserDownloadURL: "http://example/checksums.txt", Size: 50},
				},
			})
		}))
		defer srv.Close()

		for _, plat := range []struct {
			goos, goarch, wantAsset string
		}{
			{"windows", "amd64", "mdmygo-v0.2.0-windows-amd64.zip"},
			{"darwin", "arm64", "mdmygo-v0.2.0-darwin-arm64.tar.gz"},
			{"linux", "amd64", "mdmygo-v0.2.0-linux-amd64.tar.gz"},
		} {
			cl := NewClient("Liubruh", "mdMygo", "v0.1.0")
			cl.APIBaseURL = srv.URL
			cl.GOOS = plat.goos
			cl.GOARCH = plat.goarch

			rel, hasNew, err := cl.CheckLatest(context.Background())
			if err != nil {
				t.Fatalf("CheckLatest failed for %s/%s: %v", plat.goos, plat.goarch, err)
			}
			if !hasNew {
				t.Fatalf("expected hasNew=true")
			}
			if rel.AssetName != plat.wantAsset || rel.ChecksumURL == "" {
				t.Fatalf("got asset=%q checksum=%q for %s/%s", rel.AssetName, rel.ChecksumURL, plat.goos, plat.goarch)
			}
		}

		// 已是最新版本
		clSame := NewClient("Liubruh", "mdMygo", "v0.2.0")
		clSame.APIBaseURL = srv.URL
		clSame.GOOS = "windows"
		clSame.GOARCH = "amd64"
		_, hasNew, err := clSame.CheckLatest(context.Background())
		if err != nil || hasNew {
			t.Fatalf("expected up-to-date without error, got hasNew=%v err=%v", hasNew, err)
		}
	})

	t.Run("404 returns ErrNoReleases", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		defer srv.Close()
		cl := NewClient("Liubruh", "mdMygo", "v0.1.0")
		cl.APIBaseURL = srv.URL
		_, _, err := cl.CheckLatest(context.Background())
		if !errors.Is(err, ErrNoReleases) {
			t.Fatalf("expected ErrNoReleases, got %v", err)
		}
	})

	t.Run("403 rate limit returns ErrRateLimited", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		}))
		defer srv.Close()
		cl := NewClient("Liubruh", "mdMygo", "v0.1.0")
		cl.APIBaseURL = srv.URL
		_, _, err := cl.CheckLatest(context.Background())
		if !errors.Is(err, ErrRateLimited) {
			t.Fatalf("expected ErrRateLimited, got %v", err)
		}
	})
}

func buildZipArchive(t *testing.T, entryName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(entryName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildTarGzArchive(t *testing.T, entryName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{
		Name: entryName,
		Mode: 0o755,
		Size: int64(len(content)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestDownloadAndInstallToZipAndTarGz(t *testing.T) {
	newPayload := []byte("NEW-BINARY-V0.2.0")
	zipBytes := buildZipArchive(t, "mdmygo.exe", newPayload)
	tgzBytes := buildTarGzArchive(t, "mdmygo", newPayload)

	checksums := fmt.Sprintf("%s  mdmygo-v0.2.0-windows-amd64.zip\n%s  mdmygo-v0.2.0-linux-amd64.tar.gz\n",
		sha256Hex(zipBytes), sha256Hex(tgzBytes))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/win.zip":
			_, _ = w.Write(zipBytes)
		case "/lin.tar.gz":
			_, _ = w.Write(tgzBytes)
		case "/checksums.txt":
			_, _ = w.Write([]byte(checksums))
		case "/bad-checksums.txt":
			_, _ = w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  mdmygo-v0.2.0-windows-amd64.zip\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Windows zip 替换与清理
	dirWin := t.TempDir()
	exeWin := filepath.Join(dirWin, "mdmygo.exe")
	if err := os.WriteFile(exeWin, []byte("OLD-BINARY-V0.1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	clWin := NewClient("Liubruh", "mdMygo", "v0.1.0")
	clWin.GOOS = "windows"
	clWin.GOARCH = "amd64"

	var stages []string
	err := clWin.DownloadAndInstallTo(context.Background(), ReleaseInfo{
		Version:     "v0.2.0",
		AssetName:   "mdmygo-v0.2.0-windows-amd64.zip",
		AssetURL:    srv.URL + "/win.zip",
		AssetSize:   int64(len(zipBytes)),
		ChecksumURL: srv.URL + "/checksums.txt",
	}, exeWin, "", func(p Progress) {
		if len(stages) == 0 || stages[len(stages)-1] != p.Stage {
			stages = append(stages, p.Stage)
		}
	})
	if err != nil {
		t.Fatalf("windows DownloadAndInstallTo failed: %v", err)
	}
	gotWin, err := os.ReadFile(exeWin)
	if err != nil || !bytes.Equal(gotWin, newPayload) {
		t.Fatalf("expected replaced windows binary, got %q err=%v", gotWin, err)
	}
	if _, err := os.Stat(exeWin + ".old"); err != nil {
		t.Fatalf("expected .old backup on windows before restart cleanup: %v", err)
	}
	CleanupOldBinaryAt(exeWin)
	if _, err := os.Stat(exeWin + ".old"); !os.IsNotExist(err) {
		t.Fatalf("expected CleanupOldBinaryAt to remove .old")
	}
	if len(stages) < 4 {
		t.Fatalf("expected downloading/verifying/extracting/installing stages, got %v", stages)
	}

	// 2. Unix tar.gz 替换
	dirLin := t.TempDir()
	exeLin := filepath.Join(dirLin, "mdmygo")
	if err := os.WriteFile(exeLin, []byte("OLD-UNIX"), 0o755); err != nil {
		t.Fatal(err)
	}
	clLin := NewClient("Liubruh", "mdMygo", "v0.1.0")
	clLin.GOOS = "linux"
	clLin.GOARCH = "amd64"
	if err := clLin.DownloadAndInstallTo(context.Background(), ReleaseInfo{
		Version:     "v0.2.0",
		AssetName:   "mdmygo-v0.2.0-linux-amd64.tar.gz",
		AssetURL:    srv.URL + "/lin.tar.gz",
		AssetSize:   int64(len(tgzBytes)),
		ChecksumURL: srv.URL + "/checksums.txt",
	}, exeLin, "", nil); err != nil {
		t.Fatalf("linux DownloadAndInstallTo failed: %v", err)
	}
	gotLin, err := os.ReadFile(exeLin)
	if err != nil || !bytes.Equal(gotLin, newPayload) {
		t.Fatalf("expected replaced unix binary, got %q err=%v", gotLin, err)
	}

	// 3. SHA-256 不匹配应拒绝并保留原可执行文件
	dirBad := t.TempDir()
	exeBad := filepath.Join(dirBad, "mdmygo.exe")
	orig := []byte("ORIGINAL-INTACT")
	if err := os.WriteFile(exeBad, orig, 0o755); err != nil {
		t.Fatal(err)
	}
	err = clWin.DownloadAndInstallTo(context.Background(), ReleaseInfo{
		Version:     "v0.2.0",
		AssetName:   "mdmygo-v0.2.0-windows-amd64.zip",
		AssetURL:    srv.URL + "/win.zip",
		ChecksumURL: srv.URL + "/bad-checksums.txt",
	}, exeBad, "", nil)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
	afterBad, _ := os.ReadFile(exeBad)
	if !bytes.Equal(afterBad, orig) {
		t.Fatalf("expected original binary untouched on checksum mismatch, got %q", afterBad)
	}
}
