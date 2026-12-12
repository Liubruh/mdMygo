package pdfengine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/structs"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

const (
	wasmMemoryLimitPages   = uint32(4096)     // 256 MiB 上限，防止 WASM 线性内存无限膨胀
	wasmRecycleRenderBytes = int64(256 << 20) // 单文档累计渲染 256 MiB 像素后自动重建 WASM 实例回收线性内存
)

var (
	wasmInitMu        sync.Mutex
	wasmPool          pdfium.Pool
	wasmInst          pdfium.Pdfium
	wasmCompCache     wazero.CompilationCache
	wasmMu            sync.Mutex
	wasmOpenDocs      int
	wasmRenderedBytes int64
)

// WasmInstanceActive 报告当前是否持有活跃的 WASM PDFium 运行时实例（供测试验证关闭释放）。
func WasmInstanceActive() bool {
	wasmInitMu.Lock()
	defer wasmInitMu.Unlock()
	return wasmInst != nil
}

func getWasmInstance() (pdfium.Pdfium, error) {
	wasmInitMu.Lock()
	defer wasmInitMu.Unlock()
	if wasmInst != nil {
		return wasmInst, nil
	}
	rtCfg := wazero.NewRuntimeConfig().
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
		WithDebugInfoEnabled(false).
		WithMemoryLimitPages(wasmMemoryLimitPages)
	var cc wazero.CompilationCache
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		dir := filepath.Join(cacheDir, "mdmygo", "wazero-cache")
		if mkErr := os.MkdirAll(dir, 0o755); mkErr == nil {
			if c, cErr := wazero.NewCompilationCacheWithDir(dir); cErr == nil {
				cc = c
				rtCfg = rtCfg.WithCompilationCache(cc)
			}
		}
	}
	pool, err := webassembly.Init(webassembly.Config{
		Context:       context.Background(),
		MinIdle:       1,
		MaxIdle:       1,
		MaxTotal:      1,
		ReuseWorkers:  true,
		RuntimeConfig: rtCfg,
		// 在 Windows GUI (-H=windowsgui) 无控制台进程中 os.Stdout/Stderr 句柄无效，
		// 必须重定向至 io.Discard 且清空 WASI FSConfig，否则 wazero 实例化必定失败。
		Stdout:   io.Discard,
		Stderr:   io.Discard,
		FSConfig: wazero.NewFSConfig(),
	})
	if err != nil {
		if cc != nil {
			_ = cc.Close(context.Background())
		}
		return nil, err
	}
	inst, err := pool.GetInstance(30 * time.Second)
	if err != nil {
		_ = pool.Close()
		if cc != nil {
			_ = cc.Close(context.Background())
		}
		return nil, err
	}
	wasmPool = pool
	wasmInst = inst
	wasmCompCache = cc
	debug.FreeOSMemory()
	return wasmInst, nil
}

func resetWasmInstanceLocked() {
	wasmInitMu.Lock()
	if wasmInst != nil {
		_ = wasmInst.Close()
		wasmInst = nil
	}
	if wasmPool != nil {
		_ = wasmPool.Close()
		wasmPool = nil
	}
	if wasmCompCache != nil {
		_ = wasmCompCache.Close(context.Background())
		wasmCompCache = nil
	}
	wasmInitMu.Unlock()
	wasmRenderedBytes = 0
	debug.FreeOSMemory()
}

func isFatalWasmErr(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return len(s) > 0 && (bytes.Contains([]byte(s), []byte("wasm error:")) || bytes.Contains([]byte(s), []byte("out of bounds memory access")))
}

type wasmPDFiumDoc struct {
	inst      pdfium.Pdfium
	path      string
	file      *os.File
	fileSize  int64
	doc       references.FPDF_DOCUMENT
	cnt       int
	pageSizes [][2]float32
}

func openWasmPDFium(path string) (Document, error) {
	if err := checkPDFFileSize(path); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if st.Size() <= 0 || st.Size() > maxPDFFileBytes {
		_ = f.Close()
		return nil, fmt.Errorf("invalid pdf file size: %d", st.Size())
	}
	hdr, err := io.ReadAll(io.LimitReader(f, 1024))
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !bytes.HasPrefix(hdr, []byte("%PDF-")) {
		if idx := bytes.Index(hdr, []byte("%PDF-")); idx < 0 {
			_ = f.Close()
			return nil, errors.New("invalid PDF file: missing %PDF- header")
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, err
	}

	wasmMu.Lock()
	defer wasmMu.Unlock()

	inst, err := getWasmInstance()
	if err != nil {
		_ = f.Close()
		return nil, err
	}

	opened, err := inst.OpenDocument(&requests.OpenDocument{
		FileReader:     f,
		FileReaderSize: st.Size(),
	})
	if err != nil {
		_ = f.Close()
		if isFatalWasmErr(err) || wasmOpenDocs == 0 {
			resetWasmInstanceLocked()
		}
		return nil, err
	}

	cntResp, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{
		Document: opened.Document,
	})
	if err != nil || cntResp.PageCount <= 0 || cntResp.PageCount > maxPDFPages {
		_, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: opened.Document})
		_ = f.Close()
		if err != nil {
			if isFatalWasmErr(err) || wasmOpenDocs == 0 {
				resetWasmInstanceLocked()
			}
			return nil, err
		}
		if wasmOpenDocs == 0 {
			resetWasmInstanceLocked()
		}
		return nil, fmt.Errorf("invalid pdf page count: %d", cntResp.PageCount)
	}

	sizes := make([][2]float32, cntResp.PageCount)
	for i := 0; i < cntResp.PageCount; i++ {
		sz, err := inst.FPDF_GetPageSizeByIndex(&requests.FPDF_GetPageSizeByIndex{
			Document: opened.Document,
			Index:    i,
		})
		if err == nil && sz.Width > 1 && sz.Height > 1 {
			sizes[i] = [2]float32{float32(sz.Width), float32(sz.Height)}
		} else {
			sizes[i] = [2]float32{595, 842}
		}
	}
	wasmOpenDocs++

	return &wasmPDFiumDoc{
		inst:      inst,
		path:      path,
		file:      f,
		fileSize:  st.Size(),
		doc:       opened.Document,
		cnt:       cntResp.PageCount,
		pageSizes: sizes,
	}, nil
}

func (d *wasmPDFiumDoc) Path() string    { return d.path }
func (d *wasmPDFiumDoc) Backend() string { return "pdfium-wasm" }
func (d *wasmPDFiumDoc) PageCount() int  { return d.cnt }

func (d *wasmPDFiumDoc) PageSize(pageIdx int) (float32, float32, error) {
	if pageIdx < 0 || pageIdx >= d.cnt {
		return 0, 0, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	if pageIdx < len(d.pageSizes) && d.pageSizes[pageIdx][0] > 1 && d.pageSizes[pageIdx][1] > 1 {
		return d.pageSizes[pageIdx][0], d.pageSizes[pageIdx][1], nil
	}
	return 595, 842, nil
}

func copyRenderedToOpaqueRGBA(rendered image.Image) *image.RGBA {
	b := rendered.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if src, ok := rendered.(*image.RGBA); ok {
		rowBytes := w * 4
		for y := 0; y < h; y++ {
			srcOff := src.PixOffset(b.Min.X, b.Min.Y+y)
			dstOff := y * out.Stride
			row := out.Pix[dstOff : dstOff+rowBytes]
			copy(row, src.Pix[srcOff:srcOff+rowBytes])
			for i := 0; i < rowBytes; i += 4 {
				a := uint32(row[i+3])
				if a == 255 {
					continue
				}
				if a == 0 {
					row[i+0], row[i+1], row[i+2], row[i+3] = 255, 255, 255, 255
					continue
				}
				inv := 255 - a
				row[i+0] = uint8((uint32(row[i+0])*a + 255*inv + 127) / 255)
				row[i+1] = uint8((uint32(row[i+1])*a + 255*inv + 127) / 255)
				row[i+2] = uint8((uint32(row[i+2])*a + 255*inv + 127) / 255)
				row[i+3] = 255
			}
		}
		return out
	}
	draw.Draw(out, out.Bounds(), &image.Uniform{C: color.RGBA{255, 255, 255, 255}}, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), rendered, b.Min, draw.Over)
	return out
}

func (d *wasmPDFiumDoc) maybeRecycleWasmLocked() {
	if wasmOpenDocs != 1 || wasmRenderedBytes < wasmRecycleRenderBytes || d.file == nil || d.doc == "" || d.inst == nil {
		return
	}
	_, _ = d.inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.doc})
	d.doc = ""
	d.inst = nil
	resetWasmInstanceLocked()
	newInst, err := getWasmInstance()
	if err != nil {
		return
	}
	if _, err := d.file.Seek(0, io.SeekStart); err != nil {
		resetWasmInstanceLocked()
		return
	}
	opened, err := newInst.OpenDocument(&requests.OpenDocument{
		FileReader:     d.file,
		FileReaderSize: d.fileSize,
	})
	if err != nil {
		resetWasmInstanceLocked()
		return
	}
	d.inst = newInst
	d.doc = opened.Document
}

func (d *wasmPDFiumDoc) RenderPage(pageIdx int, widthPx, heightPx int, rotation int) (*image.RGBA, error) {
	if pageIdx < 0 || pageIdx >= d.cnt {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	widthPx, heightPx = clampRenderSize(widthPx, heightPx)
	rot := pdfannot.NormalizeRotation(rotation)
	reqW, reqH := widthPx, heightPx
	if rot%180 != 0 {
		reqW, reqH = heightPx, widthPx
	}

	wasmMu.Lock()
	defer wasmMu.Unlock()
	if d.doc == "" || d.inst == nil {
		return nil, errors.New("document closed")
	}

	resp, err := d.inst.RenderPageInPixels(&requests.RenderPageInPixels{
		Page: requests.Page{
			ByIndex: &requests.PageByIndex{
				Document: d.doc,
				Index:    pageIdx,
			},
		},
		Width:       reqW,
		Height:      reqH,
		RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
		RenderForm:  false,
		Document:    &d.doc,
	})
	if err != nil {
		if isFatalWasmErr(err) {
			d.doc = ""
			d.inst = nil
			resetWasmInstanceLocked()
		}
		return nil, err
	}

	rendered := resp.Result.RenderedImage
	if rendered == nil {
		resp.Cleanup()
		return nil, errors.New("pdfium-wasm rendered empty image")
	}

	// 必须将 WASM 线性内存中的像素拷贝至独立 Go *image.RGBA 后再释放位图，
	// 同时在纯白纸底上做合成（避免含透明通道的 PDF 图表呈现黑底）。
	out := copyRenderedToOpaqueRGBA(rendered)
	resp.Cleanup()

	if rot != 0 {
		out = rotateRGBA(out, rot)
	}
	wasmRenderedBytes += int64(out.Bounds().Dx()) * int64(out.Bounds().Dy()) * 4
	d.maybeRecycleWasmLocked()
	return out, nil
}

func (d *wasmPDFiumDoc) RenderPageRegion(pageIdx int, fullW, fullH int, visNorm pdfannot.NormRect, rotation int) (*image.RGBA, error) {
	if pageIdx < 0 || pageIdx >= d.cnt {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	vx0 := clamp01(visNorm.X)
	vy0 := clamp01(visNorm.Y)
	vx1 := clamp01(visNorm.X + visNorm.W)
	vy1 := clamp01(visNorm.Y + visNorm.H)
	if vx1 <= vx0 || vy1 <= vy0 {
		return nil, errors.New("empty render region")
	}
	rot := pdfannot.NormalizeRotation(rotation)

	mapInv := func(vx, vy float32) (float32, float32) {
		switch rot {
		case 90:
			return vy, 1 - vx
		case 180:
			return 1 - vx, 1 - vy
		case 270:
			return 1 - vy, vx
		default:
			return vx, vy
		}
	}
	ax0, ay0 := mapInv(vx0, vy0)
	ax1, ay1 := mapInv(vx1, vy1)
	nx0, nx1 := clamp01(min(ax0, ax1)), clamp01(max(ax0, ax1))
	ny0, ny1 := clamp01(min(ay0, ay1)), clamp01(max(ay0, ay1))
	if nx1 <= nx0 || ny1 <= ny0 {
		return nil, errors.New("empty unrotated render region")
	}

	pw, ph := float64(595), float64(842)
	if pageIdx < len(d.pageSizes) && d.pageSizes[pageIdx][0] > 1 && d.pageSizes[pageIdx][1] > 1 {
		pw, ph = float64(d.pageSizes[pageIdx][0]), float64(d.pageSizes[pageIdx][1])
	}

	visTileW := max(1, int(math.Round(float64(fullW)*float64(vx1-vx0))))
	visTileH := max(1, int(math.Round(float64(fullH)*float64(vy1-vy0))))
	reqW, reqH := visTileW, visTileH
	if rot%180 != 0 {
		reqW, reqH = visTileH, visTileW
	}
	reqW, reqH = clampRenderSize(reqW, reqH)

	wasmMu.Lock()
	defer wasmMu.Unlock()
	if d.doc == "" {
		return nil, errors.New("document closed")
	}

	resp, err := d.inst.RenderPageInPixels(&requests.RenderPageInPixels{
		Page: requests.Page{
			ByIndex: &requests.PageByIndex{
				Document: d.doc,
				Index:    pageIdx,
			},
		},
		Width:       reqW,
		Height:      reqH,
		RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
		RenderForm:  false,
		Document:    &d.doc,
		Crop: &requests.RenderPageCrop{
			X:      float64(nx0) * pw,
			Y:      float64(ny0) * ph,
			Width:  float64(nx1-nx0) * pw,
			Height: float64(ny1-ny0) * ph,
		},
	})
	if err != nil {
		if isFatalWasmErr(err) {
			d.doc = ""
			d.inst = nil
			resetWasmInstanceLocked()
		}
		return nil, err
	}

	rendered := resp.Result.RenderedImage
	if rendered == nil {
		resp.Cleanup()
		return nil, errors.New("pdfium-wasm rendered empty region image")
	}

	out := copyRenderedToOpaqueRGBA(rendered)
	resp.Cleanup()

	if rot != 0 {
		out = rotateRGBA(out, rot)
	}
	wasmRenderedBytes += int64(out.Bounds().Dx()) * int64(out.Bounds().Dy()) * 4
	d.maybeRecycleWasmLocked()
	return out, nil
}

func (d *wasmPDFiumDoc) ExtractText(pageIdx int) ([]TextChar, error) {
	if pageIdx < 0 || pageIdx >= d.cnt {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	wasmMu.Lock()
	defer wasmMu.Unlock()
	if d.doc == "" {
		return nil, errors.New("document closed")
	}

	pgRef := requests.Page{
		ByIndex: &requests.PageByIndex{
			Document: d.doc,
			Index:    pageIdx,
		},
	}
	pw, ph := 595.0, 842.0
	if pageIdx < len(d.pageSizes) && d.pageSizes[pageIdx][0] > 1 && d.pageSizes[pageIdx][1] > 1 {
		pw, ph = float64(d.pageSizes[pageIdx][0]), float64(d.pageSizes[pageIdx][1])
	}

	// 利用 FPDF_PageToDevice 提取当前页 CropBox 偏移与固有 /Rotate 的精确二维仿射映射至 [0..10000]
	const vScale = 10000
	hasAffine := false
	var axx, axy, atx, ayx, ayy, aty float64
	p00, e0 := d.inst.FPDF_PageToDevice(&requests.FPDF_PageToDevice{Page: pgRef, SizeX: vScale, SizeY: vScale, PageX: 0, PageY: 0})
	px1, e1 := d.inst.FPDF_PageToDevice(&requests.FPDF_PageToDevice{Page: pgRef, SizeX: vScale, SizeY: vScale, PageX: 100, PageY: 0})
	py1, e2 := d.inst.FPDF_PageToDevice(&requests.FPDF_PageToDevice{Page: pgRef, SizeX: vScale, SizeY: vScale, PageX: 0, PageY: 100})
	if e0 == nil && e1 == nil && e2 == nil {
		hasAffine = true
		atx = float64(p00.DeviceX) / float64(vScale)
		aty = float64(p00.DeviceY) / float64(vScale)
		axx = float64(px1.DeviceX-p00.DeviceX) / (100.0 * float64(vScale))
		ayx = float64(px1.DeviceY-p00.DeviceY) / (100.0 * float64(vScale))
		axy = float64(py1.DeviceX-p00.DeviceX) / (100.0 * float64(vScale))
		ayy = float64(py1.DeviceY-p00.DeviceY) / (100.0 * float64(vScale))
	}

	res, err := d.inst.GetPageTextStructured(&requests.GetPageTextStructured{
		Page: pgRef,
		Mode: requests.GetPageTextStructuredModeChars,
	})
	if err != nil {
		return nil, err
	}
	if len(res.Chars) == 0 {
		return nil, nil
	}

	heights := make([]float64, 0, len(res.Chars))
	for _, ch := range res.Chars {
		h := ch.PointPosition.Top - ch.PointPosition.Bottom
		if h > 1.5 && ch.Text != "" && ch.Text != " " && ch.Text != "\n" && ch.Text != "\r" {
			heights = append(heights, h)
		}
	}
	medianH := 10.0
	if len(heights) > 0 {
		sort.Float64s(heights)
		medianH = heights[len(heights)/2]
	}

	out := make([]TextChar, 0, len(res.Chars))
	for _, ch := range res.Chars {
		var r rune
		for _, rn := range ch.Text {
			r = rn
			break
		}
		if r == 0 {
			continue
		}
		pp := ch.PointPosition
		if pp.Right < pp.Left {
			pp.Left, pp.Right = pp.Right, pp.Left
		}
		if pp.Top < pp.Bottom {
			pp.Bottom, pp.Top = pp.Top, pp.Bottom
		}
		var x, y, w, h float32
		if hasAffine {
			mapPt := func(px, py float64) (float64, float64) {
				return axx*px + axy*py + atx, ayx*px + ayy*py + aty
			}
			x0, y0 := mapPt(pp.Left, pp.Bottom)
			x1, y1 := mapPt(pp.Right, pp.Bottom)
			x2, y2 := mapPt(pp.Left, pp.Top)
			x3, y3 := mapPt(pp.Right, pp.Top)
			minX := min(min(x0, x1), min(x2, x3))
			maxX := max(max(x0, x1), max(x2, x3))
			minY := min(min(y0, y1), min(y2, y3))
			maxY := max(max(y0, y1), max(y2, y3))
			x = clamp01(float32(minX))
			y = clamp01(float32(minY))
			w = clamp01(float32(maxX - minX))
			h = clamp01(float32(maxY - minY))
		} else {
			x = clamp01(float32(pp.Left / pw))
			y = clamp01(float32((ph - pp.Top) / ph))
			w = clamp01(float32((pp.Right - pp.Left) / pw))
			h = clamp01(float32((pp.Top - pp.Bottom) / ph))
		}
		if w <= 0 {
			w = 0.002
		}
		if h <= 0 {
			h = 0.004
		}
		charH := pp.Top - pp.Bottom
		isSubSup := charH > 0.5 && charH < medianH*0.74 && r != ' ' && r != '.' && r != ',' && r != '-'
		out = append(out, TextChar{
			Rune:     r,
			Rect:     pdfannot.NormRect{X: x, Y: y, W: w, H: h},
			IsSubSup: isSubSup,
		})
	}
	return out, nil
}

func (d *wasmPDFiumDoc) Bookmarks() ([]Bookmark, error) {
	wasmMu.Lock()
	defer wasmMu.Unlock()
	if d.doc == "" {
		return nil, nil
	}
	resp, err := d.inst.GetBookmarks(&requests.GetBookmarks{
		Document: d.doc,
	})
	if err != nil {
		return nil, err
	}
	var out []Bookmark
	var walk func(items []responses.GetBookmarksBookmark, level int)
	walk = func(items []responses.GetBookmarksBookmark, level int) {
		for _, bm := range items {
			if len(out) >= 512 {
				return
			}
			pgIdx := 0
			if bm.DestInfo != nil && bm.DestInfo.PageIndex >= 0 {
				pgIdx = bm.DestInfo.PageIndex
			} else if bm.ActionInfo != nil && bm.ActionInfo.DestInfo != nil && bm.ActionInfo.DestInfo.PageIndex >= 0 {
				pgIdx = bm.ActionInfo.DestInfo.PageIndex
			}
			if bm.Title != "" {
				out = append(out, Bookmark{
					Title:     bm.Title,
					PageIndex: pgIdx,
					Level:     level,
				})
			}
			if len(bm.Children) > 0 && level < 6 {
				walk(bm.Children, level+1)
			}
		}
	}
	walk(resp.Bookmarks, 0)
	return out, nil
}

func (d *wasmPDFiumDoc) SaveWithAnnotations(dstPath string, edits []pdfannot.PageEditOp, items []pdfannot.Annotation) error {
	outBytes, err := d.buildSavedBytes(edits, items)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	return writeBytesAtomic(dstPath, outBytes)
}

func (d *wasmPDFiumDoc) buildSavedBytes(edits []pdfannot.PageEditOp, items []pdfannot.Annotation) ([]byte, error) {
	wasmMu.Lock()
	defer wasmMu.Unlock()
	if d.path == "" || d.doc == "" || d.inst == nil {
		return nil, errors.New("pdfium-wasm document source unavailable")
	}

	srcFile, err := os.Open(d.path)
	if err != nil {
		return nil, err
	}
	defer srcFile.Close()
	st, err := srcFile.Stat()
	if err != nil {
		return nil, err
	}

	fatal := false
	opened, err := d.inst.OpenDocument(&requests.OpenDocument{
		FileReader:     srcFile,
		FileReaderSize: st.Size(),
	})
	if err != nil {
		if isFatalWasmErr(err) {
			fatal = true
			d.doc = ""
			d.inst = nil
			resetWasmInstanceLocked()
		}
		return nil, err
	}
	copyDoc := opened.Document
	defer func() {
		if fatal || d.inst == nil {
			return
		}
		_, _ = d.inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: copyDoc})
	}()

	var newPages []references.FPDF_PAGE
	defer func() {
		if fatal || d.inst == nil {
			return
		}
		for _, pgRef := range newPages {
			_, _ = d.inst.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: pgRef})
		}
	}()

	pageByUID := make(map[string]int)
	if len(edits) == 0 {
		for i := 0; i < d.cnt; i++ {
			pageByUID[fmt.Sprintf("pg-%d", i)] = i
		}
	} else {
		curIdx := 0
		for _, op := range edits {
			if op.SourcePage < 0 {
				np, err := d.inst.FPDFPage_New(&requests.FPDFPage_New{
					Document:  copyDoc,
					PageIndex: curIdx,
					Width:     595,
					Height:    842,
				})
				if err != nil {
					return nil, err
				}
				if np != nil && np.Page != "" {
					newPages = append(newPages, np.Page)
				}
				pageByUID[op.PageUID] = curIdx
				curIdx++
				continue
			}
			pageByUID[op.PageUID] = curIdx
			if rot := pdfannot.NormalizeRotation(op.Rotation); rot != 0 {
				pgRef := requests.Page{
					ByIndex: &requests.PageByIndex{
						Document: copyDoc,
						Index:    curIdx,
					},
				}
				baseRot := 0
				if gr, err := d.inst.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: pgRef}); err == nil {
					baseRot = int(gr.PageRotation) & 3
				}
				rotEnum := enums.FPDF_PAGE_ROTATION((baseRot + rot/90) & 3)
				_, _ = d.inst.FPDFPage_SetRotation(&requests.FPDFPage_SetRotation{
					Page:   pgRef,
					Rotate: rotEnum,
				})
			}
			curIdx++
		}
	}

	for _, it := range items {
		pgIdx, ok := pageByUID[it.PageUID]
		if !ok {
			continue
		}
		d.writeAnnotWasm(copyDoc, pgIdx, it)
	}

	var out bytes.Buffer
	_, err = d.inst.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{
		Document:   copyDoc,
		Flags:      requests.SaveFlagNoIncremental,
		FileWriter: &out,
	})
	if err != nil || out.Len() == 0 {
		if err != nil {
			if isFatalWasmErr(err) {
				fatal = true
				d.doc = ""
				d.inst = nil
				resetWasmInstanceLocked()
			}
			return nil, err
		}
		return nil, errors.New("FPDF_SaveAsCopy failed")
	}
	return out.Bytes(), nil
}

func (d *wasmPDFiumDoc) writeAnnotWasm(doc references.FPDF_DOCUMENT, pageIdx int, it pdfannot.Annotation) {
	pgRef := requests.Page{
		ByIndex: &requests.PageByIndex{
			Document: doc,
			Index:    pageIdx,
		},
	}
	sz, err := d.inst.GetPageSize(&requests.GetPageSize{Page: pgRef})
	pw, ph := float32(595), float32(842)
	if err == nil && sz.Width > 1 && sz.Height > 1 {
		pw, ph = float32(sz.Width), float32(sz.Height)
	}

	subtype := enums.FPDF_ANNOT_SUBTYPE_HIGHLIGHT
	switch it.Type {
	case pdfannot.AnnHighlight:
		switch it.Style {
		case pdfannot.StyleUnderline:
			subtype = enums.FPDF_ANNOT_SUBTYPE_UNDERLINE
		case pdfannot.StyleWavy:
			subtype = enums.FPDF_ANNOT_SUBTYPE_SQUIGGLY
		case pdfannot.StyleStrike:
			subtype = enums.FPDF_ANNOT_SUBTYPE_STRIKEOUT
		default:
			subtype = enums.FPDF_ANNOT_SUBTYPE_HIGHLIGHT
		}
	case pdfannot.AnnArea:
		subtype = enums.FPDF_ANNOT_SUBTYPE_SQUARE
	case pdfannot.AnnPin:
		subtype = enums.FPDF_ANNOT_SUBTYPE_TEXT
	case pdfannot.AnnInk:
		subtype = enums.FPDF_ANNOT_SUBTYPE_INK
	case pdfannot.AnnFreeText:
		subtype = enums.FPDF_ANNOT_SUBTYPE_FREETEXT
	case pdfannot.AnnShape:
		switch it.ShapeKind {
		case pdfannot.ShapeEllipse:
			subtype = enums.FPDF_ANNOT_SUBTYPE_CIRCLE
		case pdfannot.ShapeArrow:
			subtype = enums.FPDF_ANNOT_SUBTYPE_LINE
		default:
			subtype = enums.FPDF_ANNOT_SUBTYPE_SQUARE
		}
	}

	created, err := d.inst.FPDFPage_CreateAnnot(&requests.FPDFPage_CreateAnnot{
		Page:    pgRef,
		Subtype: subtype,
	})
	if err != nil {
		return
	}
	annot := created.Annotation
	defer func() {
		_, _ = d.inst.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: annot})
	}()

	r, g, b, a := colorToRGBA(it.Color, it.Type == pdfannot.AnnHighlight && it.Style == pdfannot.StyleHighlight)
	_, _ = d.inst.FPDFAnnot_SetColor(&requests.FPDFAnnot_SetColor{
		Annotation: annot,
		ColorType:  enums.FPDFANNOT_COLORTYPE_Color,
		R:          uint(r),
		G:          uint(g),
		B:          uint(b),
		A:          uint(a),
	})

	rc := annotBoundsPDF(pw, ph, it)
	_, _ = d.inst.FPDFAnnot_SetRect(&requests.FPDFAnnot_SetRect{
		Annotation: annot,
		Rect: structs.FPDF_FS_RECTF{
			Left:   rc.Left,
			Bottom: rc.Bottom,
			Right:  rc.Right,
			Top:    rc.Top,
		},
	})

	if it.Type == pdfannot.AnnHighlight && len(it.Rects) > 0 {
		for _, nrc := range it.Rects {
			x0 := nrc.X * pw
			x1 := (nrc.X + nrc.W) * pw
			y1 := (1 - nrc.Y) * ph
			y0 := (1 - (nrc.Y + nrc.H)) * ph
			_, _ = d.inst.FPDFAnnot_AppendAttachmentPoints(&requests.FPDFAnnot_AppendAttachmentPoints{
				Annotation: annot,
				AttachmentPoints: structs.FPDF_FS_QUADPOINTSF{
					X1: x0, Y1: y1,
					X2: x1, Y2: y1,
					X3: x0, Y3: y0,
					X4: x1, Y4: y0,
				},
			})
		}
	}

	if it.Type == pdfannot.AnnInk && len(it.Points) >= 2 {
		pts := make([]structs.FPDF_FS_POINTF, len(it.Points))
		for i, p := range it.Points {
			pts[i] = structs.FPDF_FS_POINTF{
				X: p.X * pw,
				Y: (1 - p.Y) * ph,
			}
		}
		_, _ = d.inst.FPDFAnnot_AddInkStroke(&requests.FPDFAnnot_AddInkStroke{
			Annotation: annot,
			Points:     pts,
		})
	}

	content := it.Body
	if it.Type == pdfannot.AnnFreeText && it.Text != "" {
		content = it.Text
	}
	if content != "" {
		_, _ = d.inst.FPDFAnnot_SetStringValue(&requests.FPDFAnnot_SetStringValue{
			Annotation: annot,
			Key:        "Contents",
			Value:      content,
		})
	}
}

func (d *wasmPDFiumDoc) Close() error {
	wasmMu.Lock()
	defer wasmMu.Unlock()
	var err error
	wasOpen := d.doc != "" || d.file != nil
	if d.doc != "" && d.inst != nil {
		_, err = d.inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.doc})
		d.doc = ""
	}
	d.inst = nil
	if d.file != nil {
		_ = d.file.Close()
		d.file = nil
	}
	if wasOpen {
		if wasmOpenDocs > 0 {
			wasmOpenDocs--
		}
		if wasmOpenDocs == 0 {
			resetWasmInstanceLocked()
		}
	}
	return err
}

func clamp01(v float32) float32 {
	if math.IsNaN(float64(v)) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
