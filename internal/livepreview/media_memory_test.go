package livepreview

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func isolateImageCache(t *testing.T) {
	t.Helper()
	// TrimImageCache(0) 会保留加载中和部分零字节条目，不能用来重置测试环境。
	imgCacheMu.Lock()
	prevCache, prevDim, prevBytes, prevClock, prevFrame := imgCache, imgDimCache, imgCacheBytes, imgCacheClock, imgRenderFrame
	imgCache, imgDimCache, imgCacheBytes, imgCacheClock, imgRenderFrame = make(map[string]*cachedImage), make(map[string]cachedImageDim), 0, 0, 0
	imgCacheMu.Unlock()
	t.Cleanup(func() {
		imgCacheMu.Lock()
		imgCache, imgDimCache, imgCacheBytes, imgCacheClock, imgRenderFrame = prevCache, prevDim, prevBytes, prevClock, prevFrame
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
	view := ui.NewTester(func(c *ui.Context) {
		BeginImageFrame()
		editor.View(c, st).Fill()
	}, 800, 800)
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

func TestEvictedImageRetainsDimensionsAndSizedPlaceholderOnScrollBack(t *testing.T) {
	isolateImageCache(t)
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "photo.png")
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 800, 600))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, pngData.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	imgCacheMu.Lock()
	putImgCacheLocked(imgPath, &cachedImage{
		src: bmp, width: 800, height: 600, bytes: 11 << 20, checkedAt: time.Now(),
	})
	imgCacheMu.Unlock()

	// Evict via cache pressure without dropping dimensions.
	TrimImageCache(0)
	imgCacheMu.Lock()
	_, inPixelCache := imgCache[imgPath]
	imgCacheMu.Unlock()
	if inPixelCache {
		t.Fatal("expected photo.png evicted from pixel cache")
	}
	if w, h := cachedImageSize(imgPath); w != 800 || h != 600 {
		t.Fatalf("expected retained dims 800x600 after eviction, got %dx%d", w, h)
	}

	st := &editor.State{Buffer: editor.NewBuffer("![photo](photo.png)\n")}
	dec := Compute(st, Options{BaseDir: dir, ViewportWidth: 800})
	var imgBlkHeight float32
	for _, blk := range dec.Blocks {
		if blk.Line == 0 {
			imgBlkHeight = blk.Height
		}
	}
	if imgBlkHeight <= 200 {
		t.Fatalf("expected evicted image block to keep sized estH > 200, got %v", imgBlkHeight)
	}

	ready := make(chan struct{}, 2)
	entry := loadLocalImage(imgPath, func() { ready <- struct{}{} })
	if !entry.loading || entry.width != 800 || entry.height != 600 {
		t.Fatalf("expected reload placeholder to retain 800x600, got loading=%v %dx%d", entry.loading, entry.width, entry.height)
	}
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for photo.png reload")
	}
	imgCacheMu.Lock()
	reloaded := imgCache[imgPath]
	imgCacheMu.Unlock()
	if reloaded == nil || reloaded.src == nil || reloaded.width != 800 || reloaded.height != 600 {
		t.Fatalf("expected reloaded bitmap 800x600, got %+v", reloaded)
	}
}

func TestVisibleImagesOverSoftBudgetDoNotThrashAndEvictAfterScroll(t *testing.T) {
	isolateImageCache(t)
	dir := t.TempDir()
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 120, 80))); err != nil {
		t.Fatal(err)
	}
	BeginImageFrame()
	var md strings.Builder
	paths := make([]string, 5)
	seeded := make(map[string]*cachedImage, 5)
	now := time.Now()
	for i := range 5 {
		name := fmt.Sprintf("vis-%d.png", i)
		p := filepath.Join(dir, name)
		paths[i] = p
		if err := os.WriteFile(p, pngData.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		entry := &cachedImage{
			src:           bmp,
			width:         120,
			height:        80,
			bytes:         11 << 20,
			renderedFrame: imgRenderFrame,
			renderedAt:    now,
			checkedAt:     now,
		}
		seeded[p] = entry
		imgCacheMu.Lock()
		putImgCacheLocked(p, entry)
		imgCacheMu.Unlock()
		fmt.Fprintf(&md, "![img%d](%s)\n\n", i, name)
	}
	md.WriteString(strings.Repeat("filler line\n", 120))
	st := &editor.State{Buffer: editor.NewBuffer(md.String())}
	var asyncReloads atomic.Int64
	opts := Options{
		BaseDir:       dir,
		ViewportWidth: 800,
		OnAssetLoaded: func() { asyncReloads.Add(1) },
	}
	refresh := func() {
		dec := Compute(st, opts)
		st.SetReplacements(dec.Replacements)
		st.SetBlocks(dec.Blocks)
		st.SetLineStyles(dec.LineStyles)
	}
	refresh()
	view := ui.NewTester(func(c *ui.Context) {
		BeginImageFrame()
		editor.View(c, st).Fill()
	}, 800, 1400)
	view.Frame()
	view.Frame()

	assertVisibleDecoded := func(phase string) {
		t.Helper()
		imgCacheMu.Lock()
		defer imgCacheMu.Unlock()
		for _, q := range paths {
			got := imgCache[q]
			if got == nil || got != seeded[q] || got.loading || got.src != bmp || got.bytes != 11<<20 {
				t.Fatalf("%s: visible image %s lost decoded identity (got=%+v want=%p)", phase, q, got, seeded[q])
			}
		}
		if imgCacheBytes != 5*(11<<20) {
			t.Fatalf("%s: imgCacheBytes = %d, want %d", phase, imgCacheBytes, 5*(11<<20))
		}
	}
	assertVisibleDecoded("after initial frames")
	if n := asyncReloads.Load(); n != 0 {
		t.Fatalf("expected 0 async reloads after initial frames, got %d", n)
	}

	// Re-inserting each visible entry at 11 MiB (55 MiB > 48 MiB soft cap) must not evict visible peers.
	for i, p := range paths {
		next := &cachedImage{
			src: bmp, width: 120, height: 80, bytes: 11 << 20, checkedAt: time.Now(),
		}
		imgCacheMu.Lock()
		putImgCacheLocked(p, next)
		seeded[p] = next
		for _, q := range paths {
			got := imgCache[q]
			if got == nil || got != seeded[q] || got.loading || got.src != bmp || got.bytes != 11<<20 {
				imgCacheMu.Unlock()
				t.Fatalf("insert %d (%s): visible image %s lost decoded identity (got=%+v want=%p)", i, p, q, got, seeded[q])
			}
		}
		if imgCacheBytes != 5*(11<<20) {
			gotBytes := imgCacheBytes
			imgCacheMu.Unlock()
			t.Fatalf("insert %d (%s): imgCacheBytes = %d, want %d", i, p, gotBytes, 5*(11<<20))
		}
		imgCacheMu.Unlock()
		view.Frame()
		if n := asyncReloads.Load(); n != 0 {
			t.Fatalf("insert %d (%s): unexpected async reload count %d", i, p, n)
		}
	}

	// Scroll well past all 5 images and render 2 frames so they are no longer pinned.
	st.SetScrollY(st.LineTop(st.Buffer.LineCount() - 1))
	view.Frame()
	view.Frame()
	other := filepath.Join(dir, "other.png")
	imgCacheMu.Lock()
	putImgCacheLocked(other, &cachedImage{
		src: bmp, width: 120, height: 80, bytes: 11 << 20, checkedAt: time.Now(),
	})
	totalBytes := imgCacheBytes
	remaining := 0
	for _, p := range paths {
		if imgCache[p] != nil {
			remaining++
		}
	}
	imgCacheMu.Unlock()
	if totalBytes > imgCacheMaxBytes {
		t.Fatalf("expected offscreen images evicted back <= %d bytes, got %d", imgCacheMaxBytes, totalBytes)
	}
	if remaining >= len(paths) {
		t.Fatalf("expected at least one offscreen image evicted, %d/%d remain", remaining, len(paths))
	}
	if n := asyncReloads.Load(); n != 0 {
		t.Fatalf("expected 0 leaked async reloads before cache restore, got %d", n)
	}
}

func TestImageSourceKeyFileScheme(t *testing.T) {
	if runtime.GOOS == "windows" {
		got := imageSourceKey("File:///C:/tmp/pic.png", `D:\base`)
		if want := filepath.Clean(`C:\tmp\pic.png`); got != want {
			t.Fatalf("windows file:/// key = %q, want %q", got, want)
		}
		return
	}
	for _, raw := range []string{"file:///abs/img.png", "FILE:///abs/img.png", "File:///abs/img.png"} {
		if got := imageSourceKey(raw, "/base/dir"); got != "/abs/img.png" {
			t.Fatalf("imageSourceKey(%q) = %q, want /abs/img.png", raw, got)
		}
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
