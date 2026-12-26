package livepreview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func isolateImageCache(t *testing.T) {
	t.Helper()
	// TrimImageCache(0) 会保留加载中和部分零字节条目，不能用来重置测试环境。
	imgCacheMu.Lock()
	prevCache, prevBytes, prevClock := imgCache, imgCacheBytes, imgCacheClock
	imgCache, imgCacheBytes, imgCacheClock = make(map[string]*cachedImage), 0, 0
	imgCacheMu.Unlock()
	t.Cleanup(func() {
		imgCacheMu.Lock()
		imgCache, imgCacheBytes, imgCacheClock = prevCache, prevBytes, prevClock
		imgCacheMu.Unlock()
	})
}

func TestImageBlocksOnlyLoadVisibleImagesUnderCachePressure(t *testing.T) {
	isolateImageCache(t)
	dir := t.TempDir()
	const first = "first.png"
	const second = "second.png"
	path := func(name string) string { return filepath.Join(dir, name) }
	// 每项按 11 MiB 记账，五张图会超过缓存预算。用小位图避免测试分配几十 MiB。
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	seed := func(name string) {
		imgCacheMu.Lock()
		defer imgCacheMu.Unlock()
		putImgCacheLocked(path(name), &cachedImage{
			src: bmp, width: 1920, height: 1467, bytes: 11 << 20, checkedAt: time.Now(),
		})
	}
	for _, name := range []string{first, second, "third.png", "fourth.png"} {
		seed(name)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 80, 40))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path(second), pngData.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	md := "intro\n\n![first](first.png)\n\n" + strings.Repeat("text\n", 100) + "\n![second](second.png)\n"
	st := &editor.State{Buffer: editor.NewBuffer(md)}
	loaded := make(chan struct{}, 4)
	opts := Options{BaseDir: dir, ViewportWidth: 800, OnAssetLoaded: func() { loaded <- struct{}{} }}
	refresh := func() {
		dec := Compute(st, opts)
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	refresh()
	view := ui.NewTester(func(c *ui.Context) { editor.View(c, st).Fill() }, 800, 800)
	view.Frame()
	view.Frame()
	if !view.HasText("1920×1467") {
		t.Fatal("first image should be visible")
	}
	// 可见图被访问，离屏的第二张图应该首先被淘汰，全文重排不能将其重新加入解码队列。
	seed("fifth.png")
	for range 4 {
		refresh()
		view.Frame()
		imgCacheMu.Lock()
		_, secondLoaded := imgCache[path(second)]
		imgCacheMu.Unlock()
		if secondLoaded || !view.HasText("1920×1467") {
			t.Fatalf("offscreen reload or visible image lost: secondLoaded=%v", secondLoaded)
		}
	}
	st.SetScrollY(st.LineTop(st.Buffer.LineCount()-2) - 120)
	view.Frame()
	select {
	case <-loaded:
	case <-time.After(3 * time.Second):
		t.Fatal("scrolling to the second image should trigger decoding")
	}
	refresh()
	view.Frame()
	if !view.HasText("80×40") {
		t.Fatal("second image did not appear after scrolling")
	}
}

func TestImageCacheByteBudgetLRUAndFallbackDownscale(t *testing.T) {
	isolateImageCache(t)

	// 1. Oversized image is downscaled to maxDecodedImageEdge (1920) and accounts RGBA bytes.
	src := image.NewRGBA(image.Rect(0, 0, 2400, 1200))
	src.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	scaled := downscaleImageIfNeeded(src, maxDecodedImageEdge)
	if scaled.Bounds().Dx() != maxDecodedImageEdge || scaled.Bounds().Dy() != 960 {
		t.Fatalf("expected downscaled 1920x960, got %dx%d", scaled.Bounds().Dx(), scaled.Bounds().Dy())
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	decoded := decodeImageBytes("big.png", buf.Bytes(), time.Now())
	if decoded == nil || decoded.errMsg != "" || decoded.src == nil {
		t.Fatalf("decodeImageBytes failed: %+v", decoded)
	}
	if decoded.width > maxDecodedImageEdge || decoded.height > maxDecodedImageEdge {
		t.Fatalf("expected decoded dimensions <= %d, got %dx%d", maxDecodedImageEdge, decoded.width, decoded.height)
	}
	wantBytes := int64(decoded.width) * int64(decoded.height) * 4
	if decoded.bytes != wantBytes {
		t.Fatalf("expected bytes=%d, got %d", wantBytes, decoded.bytes)
	}

	// 2. Byte-budgeted LRU eviction keeps most recently used entries.
	const entryBytes = int64(20 << 20)
	imgCacheMu.Lock()
	putImgCacheLocked("old", &cachedImage{bytes: entryBytes})
	putImgCacheLocked("mid", &cachedImage{bytes: entryBytes})
	// Touch "old" so "mid" becomes the least-recently-used entry.
	imgCacheClock++
	imgCache["old"].lastUsed = imgCacheClock
	putImgCacheLocked("new", &cachedImage{bytes: entryBytes})
	_, hasOld := imgCache["old"]
	_, hasMid := imgCache["mid"]
	_, hasNew := imgCache["new"]
	imgCacheMu.Unlock()
	if !hasOld || hasMid || !hasNew {
		t.Fatalf("expected LRU to keep old & new and evict mid (old=%v mid=%v new=%v)", hasOld, hasMid, hasNew)
	}
	if entries, total := ImageCacheStats(); entries != 2 || total != 2*entryBytes {
		t.Fatalf("unexpected cache stats: entries=%d total=%d", entries, total)
	}

	// 3. TrimImageCache respects keepBytes and never evicts loading entries.
	imgCacheMu.Lock()
	putImgCacheLocked("loading-item", &cachedImage{loading: true, bytes: 0})
	imgCacheMu.Unlock()
	evicted := TrimImageCache(10 << 20)
	if evicted != 2 {
		t.Fatalf("expected 2 non-loading entries evicted, got %d", evicted)
	}
	imgCacheMu.Lock()
	_, hasLoading := imgCache["loading-item"]
	imgCacheMu.Unlock()
	if !hasLoading {
		t.Fatalf("expected loading entry preserved by TrimImageCache")
	}
}

func TestInteractiveStateTrimMemoryPreservesActiveSessionAndLayouts(t *testing.T) {
	st := NewInteractiveState()
	activeSess := &CodeBlockSession{State: &editor.State{Buffer: editor.NewBuffer("active()")}, Lang: "go"}
	idleSess := &CodeBlockSession{State: &editor.State{Buffer: editor.NewBuffer("idle()")}, Lang: "go"}
	st.CodeSessions[2] = activeSess
	st.CodeSessions[10] = idleSess
	st.CodeLine = 2
	st.EditLangLine = -1

	st.TableLayouts[5] = &TableLayout{
		ColWidths:     []float32{120, 240},
		autoRawWidths: []float32{100, 200},
		autoFitWidths: []float32{120, 220},
		autoSig:       "sig-1",
	}
	st.LightboxOpen = false
	st.LightboxSrc = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 4, 4)))

	st.TrimMemory()

	if _, ok := st.CodeSessions[2]; !ok {
		t.Fatalf("expected active CodeLine session preserved")
	}
	if _, ok := st.CodeSessions[10]; ok {
		t.Fatalf("expected idle CodeSession evicted by TrimMemory")
	}
	if st.LightboxSrc != nil {
		t.Fatalf("expected closed LightboxSrc cleared by TrimMemory")
	}
	tl := st.TableLayouts[5]
	if tl == nil || len(tl.ColWidths) != 2 || tl.ColWidths[0] != 120 || tl.autoSig != "" || tl.autoRawWidths != nil || tl.autoFitWidths != nil {
		t.Fatalf("expected user ColWidths preserved and cached auto measurements cleared, got %+v", tl)
	}
}
