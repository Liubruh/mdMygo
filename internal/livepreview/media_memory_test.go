package livepreview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestImageCacheByteBudgetLRUAndFallbackDownscale(t *testing.T) {
	TrimImageCache(0)
	defer TrimImageCache(0)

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
