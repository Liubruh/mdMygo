//go:build windows

package pdfengine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"golang.org/x/sys/windows"
)

type pdfiumLib struct {
	dll *syscall.DLL

	initLibrary       *syscall.Proc
	loadDocument      *syscall.Proc
	loadMemDocument   *syscall.Proc
	closeDocument     *syscall.Proc
	getPageCount      *syscall.Proc
	getPageSizeByIdx  *syscall.Proc
	loadPage          *syscall.Proc
	closePage         *syscall.Proc
	getPageWidthF     *syscall.Proc
	getPageHeightF    *syscall.Proc
	getPageRotation   *syscall.Proc
	setPageRotation   *syscall.Proc
	pageNew           *syscall.Proc
	pageDelete        *syscall.Proc
	pageToDevice      *syscall.Proc
	deviceToPage      *syscall.Proc
	bitmapCreateEx    *syscall.Proc
	bitmapFillRect    *syscall.Proc
	bitmapDestroy     *syscall.Proc
	renderPageBitmap  *syscall.Proc
	textLoadPage      *syscall.Proc
	textClosePage     *syscall.Proc
	textCountChars    *syscall.Proc
	textGetUnicode    *syscall.Proc
	textGetCharBox    *syscall.Proc
	bmGetFirstChild   *syscall.Proc
	bmGetNextSibling  *syscall.Proc
	bmGetTitle        *syscall.Proc
	bmGetDest         *syscall.Proc
	destGetPageIndex  *syscall.Proc
	pageCreateAnnot   *syscall.Proc
	annotSetColor     *syscall.Proc
	annotSetRect      *syscall.Proc
	annotAppendQuad   *syscall.Proc
	annotAddInkStroke *syscall.Proc
	annotSetStringVal *syscall.Proc
	pageCloseAnnot    *syscall.Proc
	saveAsCopy        *syscall.Proc
}

var (
	pdfiumMu         sync.Mutex
	pdfiumInst       *pdfiumLib
	saveWriteBuf     *bytes.Buffer
	saveCallbackOnce sync.Once
	saveCallbackPtr  uintptr
)

func findPDFiumDLL(hint string) string {
	candidates := make([]string, 0, 5)
	if trimmed := stringsTrimCleanAbs(hint); trimmed != "" {
		candidates = append(candidates, trimmed)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "pdfium.dll"),
			filepath.Join(dir, "libs", "pdfium.dll"),
		)
	}
	if appData, err := os.UserConfigDir(); err == nil && appData != "" {
		candidates = append(candidates, filepath.Join(appData, "mdmygo", "libs", "pdfium.dll"))
	}
	for _, c := range candidates {
		clean := filepath.Clean(c)
		if !filepath.IsAbs(clean) {
			continue
		}
		if st, err := os.Stat(clean); err == nil && !st.IsDir() {
			return clean
		}
	}
	return ""
}

func stringsTrimCleanAbs(p string) string {
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return ""
	}
	return clean
}

func loadPDFium(hint string) (*pdfiumLib, error) {
	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()
	if pdfiumInst != nil {
		return pdfiumInst, nil
	}
	dllPath := findPDFiumDLL(hint)
	if dllPath == "" {
		return nil, errPDFiumUnavailable
	}
	h, err := windows.LoadLibraryEx(dllPath, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errPDFiumUnavailable, err)
	}
	dll := &syscall.DLL{Handle: syscall.Handle(h), Name: dllPath}
	mustProc := func(name string) *syscall.Proc {
		p, _ := dll.FindProc(name)
		return p
	}
	lib := &pdfiumLib{
		dll:               dll,
		initLibrary:       mustProc("FPDF_InitLibrary"),
		loadDocument:      mustProc("FPDF_LoadDocument"),
		loadMemDocument:   mustProc("FPDF_LoadMemDocument"),
		closeDocument:     mustProc("FPDF_CloseDocument"),
		getPageCount:      mustProc("FPDF_GetPageCount"),
		getPageSizeByIdx:  mustProc("FPDF_GetPageSizeByIndex"),
		loadPage:          mustProc("FPDF_LoadPage"),
		closePage:         mustProc("FPDF_ClosePage"),
		getPageWidthF:     mustProc("FPDF_GetPageWidthF"),
		getPageHeightF:    mustProc("FPDF_GetPageHeightF"),
		getPageRotation:   mustProc("FPDFPage_GetRotation"),
		setPageRotation:   mustProc("FPDFPage_SetRotation"),
		pageNew:           mustProc("FPDFPage_New"),
		pageDelete:        mustProc("FPDFPage_Delete"),
		pageToDevice:      mustProc("FPDF_PageToDevice"),
		deviceToPage:      mustProc("FPDF_DeviceToPage"),
		bitmapCreateEx:    mustProc("FPDFBitmap_CreateEx"),
		bitmapFillRect:    mustProc("FPDFBitmap_FillRect"),
		bitmapDestroy:     mustProc("FPDFBitmap_Destroy"),
		renderPageBitmap:  mustProc("FPDF_RenderPageBitmap"),
		textLoadPage:      mustProc("FPDFText_LoadPage"),
		textClosePage:     mustProc("FPDFText_ClosePage"),
		textCountChars:    mustProc("FPDFText_CountChars"),
		textGetUnicode:    mustProc("FPDFText_GetUnicode"),
		textGetCharBox:    mustProc("FPDFText_GetCharBox"),
		bmGetFirstChild:   mustProc("FPDFBookmark_GetFirstChild"),
		bmGetNextSibling:  mustProc("FPDFBookmark_GetNextSibling"),
		bmGetTitle:        mustProc("FPDFBookmark_GetTitle"),
		bmGetDest:         mustProc("FPDFBookmark_GetDest"),
		destGetPageIndex:  mustProc("FPDFDest_GetDestPageIndex"),
		pageCreateAnnot:   mustProc("FPDFPage_CreateAnnot"),
		annotSetColor:     mustProc("FPDFAnnot_SetColor"),
		annotSetRect:      mustProc("FPDFAnnot_SetRect"),
		annotAppendQuad:   mustProc("FPDFAnnot_AppendAttachmentPoints"),
		annotAddInkStroke: mustProc("FPDFAnnot_AddInkStroke"),
		annotSetStringVal: mustProc("FPDFAnnot_SetStringValue"),
		pageCloseAnnot:    mustProc("FPDFPage_CloseAnnot"),
		saveAsCopy:        mustProc("FPDF_SaveAsCopy"),
	}
	if lib.initLibrary == nil || lib.loadDocument == nil || lib.closeDocument == nil ||
		lib.getPageCount == nil || lib.loadPage == nil || lib.closePage == nil ||
		lib.bitmapCreateEx == nil || lib.bitmapFillRect == nil || lib.bitmapDestroy == nil ||
		lib.renderPageBitmap == nil {
		_ = dll.Release()
		return nil, errPDFiumUnavailable
	}
	_, _, _ = lib.initLibrary.Call()
	pdfiumInst = lib
	return lib, nil
}

type pdfiumDoc struct {
	lib       *pdfiumLib
	path      string
	raw       []byte
	doc       uintptr
	cnt       int
	pageSizes [][2]float32
}

func openPDFium(path, hint string) (Document, error) {
	lib, err := loadPDFium(hint)
	if err != nil {
		return nil, err
	}
	if err := checkPDFFileSize(path); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) > math.MaxInt32 {
		return nil, fmt.Errorf("pdf file exceeds 32-bit PDFium memory buffer limit")
	}
	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()

	var docHandle uintptr
	if lib.loadMemDocument != nil && len(raw) > 0 {
		docHandle, _, _ = lib.loadMemDocument.Call(uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)), 0)
	} else {
		cPath := append([]byte(path), 0)
		docHandle, _, _ = lib.loadDocument.Call(uintptr(unsafe.Pointer(&cPath[0])), 0)
	}
	if docHandle == 0 {
		return nil, errors.New("pdfium failed to load document")
	}
	cnt, _, _ := lib.getPageCount.Call(docHandle)
	cntInt := int(int32(cnt))
	if cntInt <= 0 || cntInt > maxPDFPages {
		_, _, _ = lib.closeDocument.Call(docHandle)
		return nil, fmt.Errorf("invalid pdf page count: %d", cntInt)
	}
	d := &pdfiumDoc{
		lib:  lib,
		path: path,
		raw:  raw,
		doc:  docHandle,
		cnt:  cntInt,
	}
	sizes := make([][2]float32, cntInt)
	for i := 0; i < cntInt; i++ {
		w, h := d.pageSizeLocked(docHandle, i)
		sizes[i] = [2]float32{w, h}
	}
	d.pageSizes = sizes
	return d, nil
}

func (d *pdfiumDoc) Path() string    { return d.path }
func (d *pdfiumDoc) Backend() string { return "pdfium" }
func (d *pdfiumDoc) PageCount() int  { return d.cnt }

func (d *pdfiumDoc) pageSizeLocked(doc uintptr, pageIdx int) (float32, float32) {
	if d.lib.getPageSizeByIdx != nil {
		var pw, ph float64
		ok, _, _ := d.lib.getPageSizeByIdx.Call(
			doc, uintptr(pageIdx),
			uintptr(unsafe.Pointer(&pw)),
			uintptr(unsafe.Pointer(&ph)),
		)
		if ok != 0 && pw > 1 && ph > 1 {
			return float32(pw), float32(ph)
		}
	}
	return 595, 842
}

func (d *pdfiumDoc) PageSize(pageIdx int) (float32, float32, error) {
	if pageIdx < 0 || pageIdx >= d.cnt {
		return 0, 0, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	if pageIdx < len(d.pageSizes) && d.pageSizes[pageIdx][0] > 1 && d.pageSizes[pageIdx][1] > 1 {
		return d.pageSizes[pageIdx][0], d.pageSizes[pageIdx][1], nil
	}
	return 595, 842, nil
}

func (d *pdfiumDoc) RenderPage(pageIdx int, widthPx, heightPx int, rotation int) (*image.RGBA, error) {
	if pageIdx < 0 || pageIdx >= d.cnt {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	widthPx, heightPx = clampRenderSize(widthPx, heightPx)
	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()
	if d.doc == 0 {
		return nil, errors.New("document closed")
	}
	pg, _, _ := d.lib.loadPage.Call(d.doc, uintptr(pageIdx))
	if pg == 0 {
		return nil, fmt.Errorf("failed to load page %d", pageIdx)
	}
	defer d.lib.closePage.Call(pg)

	stride := widthPx * 4
	img := image.NewRGBA(image.Rect(0, 0, widthPx, heightPx))
	// FPDFBitmap_BGRA = 4
	bmp, _, _ := d.lib.bitmapCreateEx.Call(
		uintptr(widthPx), uintptr(heightPx), 4,
		uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(stride),
	)
	if bmp == 0 {
		return nil, errors.New("FPDFBitmap_CreateEx failed")
	}
	defer d.lib.bitmapDestroy.Call(bmp)

	_, _, _ = d.lib.bitmapFillRect.Call(bmp, 0, 0, uintptr(widthPx), uintptr(heightPx), 0xFFFFFFFF)
	rotCode := (pdfannot.NormalizeRotation(rotation) / 90) & 3
	// 仅 FPDF_ANNOT (0x01)：不启用 LCD 子像素文字，避免彩色边缘在暗夜反色后发糊
	_, _, _ = d.lib.renderPageBitmap.Call(bmp, pg, 0, 0, uintptr(widthPx), uintptr(heightPx), uintptr(rotCode), 0x01)
	runtime.KeepAlive(img)

	// PDFium 输出为 BGRA（little-endian），原地转换为 RGBA。
	for i := 0; i < len(img.Pix); i += 4 {
		b, r := img.Pix[i+0], img.Pix[i+2]
		img.Pix[i+0] = r
		img.Pix[i+2] = b
		img.Pix[i+3] = 255
	}
	return img, nil
}

func (d *pdfiumDoc) RenderPageRegion(pageIdx int, fullW, fullH int, visNorm pdfannot.NormRect, rotation int) (*image.RGBA, error) {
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
	visTileW := max(1, int(math.Round(float64(fullW)*float64(vx1-vx0))))
	visTileH := max(1, int(math.Round(float64(fullH)*float64(vy1-vy0))))
	tileW, tileH := clampRenderSize(visTileW, visTileH)
	sx := float64(tileW) / float64(visTileW)
	sy := float64(tileH) / float64(visTileH)
	offX := int(math.Round(float64(vx0) * float64(fullW) * sx))
	offY := int(math.Round(float64(vy0) * float64(fullH) * sy))
	scaledFullW := max(1, int(math.Round(float64(fullW)*sx)))
	scaledFullH := max(1, int(math.Round(float64(fullH)*sy)))

	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()
	if d.doc == 0 {
		return nil, errors.New("document closed")
	}
	pg, _, _ := d.lib.loadPage.Call(d.doc, uintptr(pageIdx))
	if pg == 0 {
		return nil, fmt.Errorf("failed to load page %d", pageIdx)
	}
	defer d.lib.closePage.Call(pg)

	stride := tileW * 4
	img := image.NewRGBA(image.Rect(0, 0, tileW, tileH))
	bmp, _, _ := d.lib.bitmapCreateEx.Call(
		uintptr(tileW), uintptr(tileH), 4,
		uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(stride),
	)
	if bmp == 0 {
		return nil, errors.New("FPDFBitmap_CreateEx failed")
	}
	defer d.lib.bitmapDestroy.Call(bmp)

	_, _, _ = d.lib.bitmapFillRect.Call(bmp, 0, 0, uintptr(tileW), uintptr(tileH), 0xFFFFFFFF)
	rotCode := (pdfannot.NormalizeRotation(rotation) / 90) & 3
	_, _, _ = d.lib.renderPageBitmap.Call(
		bmp, pg,
		uintptr(uint32(int32(-offX))), uintptr(uint32(int32(-offY))),
		uintptr(scaledFullW), uintptr(scaledFullH),
		uintptr(rotCode), 0x01,
	)
	runtime.KeepAlive(img)

	for i := 0; i < len(img.Pix); i += 4 {
		b, r := img.Pix[i+0], img.Pix[i+2]
		img.Pix[i+0] = r
		img.Pix[i+2] = b
		img.Pix[i+3] = 255
	}
	return img, nil
}

func (d *pdfiumDoc) ExtractText(pageIdx int) ([]TextChar, error) {
	if pageIdx < 0 || pageIdx >= d.cnt {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()
	if d.doc == 0 || d.lib.textLoadPage == nil || d.lib.textClosePage == nil ||
		d.lib.textCountChars == nil || d.lib.textGetUnicode == nil || d.lib.textGetCharBox == nil {
		return nil, errors.New("document text extraction unavailable")
	}
	pg, _, _ := d.lib.loadPage.Call(d.doc, uintptr(pageIdx))
	if pg == 0 {
		return nil, nil
	}
	defer d.lib.closePage.Call(pg)

	pw32, ph32 := d.pageSizeLocked(d.doc, pageIdx)
	pw, ph := float64(pw32), float64(ph32)

	const vScale = 10000
	hasAffine := false
	var axx, axy, atx, ayx, ayy, aty float64
	if runtime.GOARCH == "amd64" && d.lib.pageToDevice != nil {
		var dx0, dy0, dx1, dy1, dx2, dy2 int32
		ok0, _, _ := d.lib.pageToDevice.Call(pg, 0, 0, vScale, vScale, 0, uintptr(math.Float64bits(0)), uintptr(math.Float64bits(0)), uintptr(unsafe.Pointer(&dx0)), uintptr(unsafe.Pointer(&dy0)))
		ok1, _, _ := d.lib.pageToDevice.Call(pg, 0, 0, vScale, vScale, 0, uintptr(math.Float64bits(100)), uintptr(math.Float64bits(0)), uintptr(unsafe.Pointer(&dx1)), uintptr(unsafe.Pointer(&dy1)))
		ok2, _, _ := d.lib.pageToDevice.Call(pg, 0, 0, vScale, vScale, 0, uintptr(math.Float64bits(0)), uintptr(math.Float64bits(100)), uintptr(unsafe.Pointer(&dx2)), uintptr(unsafe.Pointer(&dy2)))
		if ok0 != 0 && ok1 != 0 && ok2 != 0 {
			hasAffine = true
			atx = float64(dx0) / float64(vScale)
			aty = float64(dy0) / float64(vScale)
			axx = float64(dx1-dx0) / (100.0 * float64(vScale))
			ayx = float64(dy1-dy0) / (100.0 * float64(vScale))
			axy = float64(dx2-dx0) / (100.0 * float64(vScale))
			ayy = float64(dy2-dy0) / (100.0 * float64(vScale))
		}
	}

	tp, _, _ := d.lib.textLoadPage.Call(pg)
	if tp == 0 {
		return nil, nil
	}
	defer d.lib.textClosePage.Call(tp)

	cntRaw, _, _ := d.lib.textCountChars.Call(tp)
	cnt := int(int32(cntRaw))
	if cnt <= 0 || cnt > 2_000_000 {
		return nil, nil
	}
	out := make([]TextChar, 0, cnt)
	for i := 0; i < cnt; i++ {
		uni, _, _ := d.lib.textGetUnicode.Call(tp, uintptr(i))
		var left, right, bottom, top float64
		ok, _, _ := d.lib.textGetCharBox.Call(
			tp, uintptr(i),
			uintptr(unsafe.Pointer(&left)),
			uintptr(unsafe.Pointer(&right)),
			uintptr(unsafe.Pointer(&bottom)),
			uintptr(unsafe.Pointer(&top)),
		)
		if ok == 0 {
			continue
		}
		if right < left {
			left, right = right, left
		}
		if top < bottom {
			bottom, top = top, bottom
		}
		var x, y, w, h float32
		if hasAffine {
			mapPt := func(px, py float64) (float64, float64) {
				return axx*px + axy*py + atx, ayx*px + ayy*py + aty
			}
			x0, y0 := mapPt(left, bottom)
			x1, y1 := mapPt(right, bottom)
			x2, y2 := mapPt(left, top)
			x3, y3 := mapPt(right, top)
			minX := min(min(x0, x1), min(x2, x3))
			maxX := max(max(x0, x1), max(x2, x3))
			minY := min(min(y0, y1), min(y2, y3))
			maxY := max(max(y0, y1), max(y2, y3))
			x = clamp01(float32(minX))
			y = clamp01(float32(minY))
			w = clamp01(float32(maxX - minX))
			h = clamp01(float32(maxY - minY))
		} else {
			x = clamp01(float32(left / pw))
			y = clamp01(float32((ph - top) / ph))
			w = clamp01(float32((right - left) / pw))
			h = clamp01(float32((top - bottom) / ph))
		}
		out = append(out, TextChar{
			Rune: rune(uint32(uni)),
			Rect: pdfannot.NormRect{X: x, Y: y, W: w, H: h},
		})
	}
	return out, nil
}

func (d *pdfiumDoc) Bookmarks() ([]Bookmark, error) {
	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()
	if d.doc == 0 || d.lib.bmGetFirstChild == nil || d.lib.bmGetNextSibling == nil {
		return nil, nil
	}
	visited := make(map[uintptr]struct{}, 64)
	steps := 0
	var out []Bookmark
	var walk func(parent uintptr, level int)
	walk = func(parent uintptr, level int) {
		if level > 6 || len(out) >= 512 || steps >= 4096 {
			return
		}
		cur, _, _ := d.lib.bmGetFirstChild.Call(d.doc, parent)
		for cur != 0 && len(out) < 512 && steps < 4096 {
			steps++
			if _, seen := visited[cur]; seen {
				break
			}
			visited[cur] = struct{}{}
			title := d.readBookmarkTitle(cur)
			pgIdx := 0
			if d.lib.bmGetDest != nil && d.lib.destGetPageIndex != nil {
				dest, _, _ := d.lib.bmGetDest.Call(d.doc, cur)
				if dest != 0 {
					idx, _, _ := d.lib.destGetPageIndex.Call(d.doc, dest)
					if int32(idx) >= 0 {
						pgIdx = int(int32(idx))
					}
				}
			}
			if title != "" {
				out = append(out, Bookmark{Title: title, PageIndex: pgIdx, Level: level})
			}
			walk(cur, level+1)
			cur, _, _ = d.lib.bmGetNextSibling.Call(d.doc, cur)
		}
	}
	walk(0, 0)
	return out, nil
}

func (d *pdfiumDoc) readBookmarkTitle(bm uintptr) string {
	if d.lib.bmGetTitle == nil {
		return ""
	}
	sz, _, _ := d.lib.bmGetTitle.Call(bm, 0, 0)
	if sz <= 2 || sz > 4096 {
		return ""
	}
	buf := make([]byte, sz)
	n, _, _ := d.lib.bmGetTitle.Call(bm, uintptr(unsafe.Pointer(&buf[0])), sz)
	if n < 2 {
		return ""
	}
	if n > sz {
		n = sz
	}
	u16 := make([]uint16, n/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(buf[i*2:])
	}
	for len(u16) > 0 && u16[len(u16)-1] == 0 {
		u16 = u16[:len(u16)-1]
	}
	return string(utf16.Decode(u16))
}

type fpdfFileWrite struct {
	version    int32
	writeBlock uintptr
}

type fpdfPointF struct {
	X, Y float32
}

type fpdfQuadPointsF struct {
	X1, Y1, X2, Y2, X3, Y3, X4, Y4 float32
}

func (d *pdfiumDoc) SaveWithAnnotations(dstPath string, edits []pdfannot.PageEditOp, items []pdfannot.Annotation) error {
	outBytes, err := d.buildSavedBytes(edits, items)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	return writeBytesAtomic(dstPath, outBytes)
}

func (d *pdfiumDoc) buildSavedBytes(edits []pdfannot.PageEditOp, items []pdfannot.Annotation) ([]byte, error) {
	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()
	if d.doc == 0 || d.lib.saveAsCopy == nil {
		return nil, errors.New("pdfium save unavailable")
	}

	// 简化增量：若需要应用旋转与插入空白笔记页，直接通过 PDFium API 修改副本页面后保存。
	var copyDoc uintptr
	if d.lib.loadMemDocument != nil && len(d.raw) > 0 && len(d.raw) <= math.MaxInt32 {
		copyDoc, _, _ = d.lib.loadMemDocument.Call(uintptr(unsafe.Pointer(&d.raw[0])), uintptr(len(d.raw)), 0)
	} else {
		cPath := append([]byte(d.path), 0)
		copyDoc, _, _ = d.lib.loadDocument.Call(uintptr(unsafe.Pointer(&cPath[0])), 0)
	}
	if copyDoc == 0 {
		return nil, errors.New("pdfium failed to reload document for writeback")
	}
	defer d.lib.closeDocument.Call(copyDoc)

	pageHandleByUID := make(map[string]uintptr)
	pageIndexByUID := make(map[string]int)
	defer func() {
		for _, pg := range pageHandleByUID {
			if pg != 0 {
				d.lib.closePage.Call(pg)
			}
		}
	}()
	bindPage := func(uid string, idx int, pg uintptr) {
		if prev := pageHandleByUID[uid]; prev != 0 && prev != pg {
			d.lib.closePage.Call(prev)
		}
		pageHandleByUID[uid] = pg
		pageIndexByUID[uid] = idx
	}

	if len(edits) == 0 {
		for i := 0; i < d.cnt; i++ {
			pg, _, _ := d.lib.loadPage.Call(copyDoc, uintptr(i))
			if pg != 0 {
				bindPage(fmt.Sprintf("pg-%d", i), i, pg)
			}
		}
	} else {
		// 应用页面旋转与插入空白页
		curIdx := 0
		for _, op := range edits {
			if op.SourcePage < 0 {
				if d.lib.pageNew == nil || runtime.GOARCH != "amd64" {
					return nil, errors.New("pdfium page insertion unavailable on this architecture/dll")
				}
				pg, _, _ := d.lib.pageNew.Call(copyDoc, uintptr(curIdx), uintptr(math.Float64bits(595)), uintptr(math.Float64bits(842)))
				if pg == 0 {
					return nil, fmt.Errorf("FPDFPage_New failed at index %d", curIdx)
				}
				bindPage(op.PageUID, curIdx, pg)
				curIdx++
				continue
			}
			pg, _, _ := d.lib.loadPage.Call(copyDoc, uintptr(curIdx))
			if pg != 0 {
				if rot := pdfannot.NormalizeRotation(op.Rotation); rot != 0 && d.lib.setPageRotation != nil {
					baseRot := 0
					if d.lib.getPageRotation != nil {
						r, _, _ := d.lib.getPageRotation.Call(pg)
						baseRot = int(int32(r)) & 3
					}
					d.lib.setPageRotation.Call(pg, uintptr((baseRot+rot/90)&3))
				}
				bindPage(op.PageUID, curIdx, pg)
			}
			curIdx++
		}
	}

	// 写入标准 ISO 32000 批注对象
	if d.lib.pageCreateAnnot != nil && d.lib.pageCloseAnnot != nil {
		for _, it := range items {
			pg := pageHandleByUID[it.PageUID]
			if pg == 0 {
				continue
			}
			pw, ph := d.pageSizeLocked(copyDoc, pageIndexByUID[it.PageUID])
			d.writeAnnotToPDFiumPage(pg, pw, ph, it)
		}
	}

	var out bytes.Buffer
	saveCallbackOnce.Do(func() {
		saveCallbackPtr = syscall.NewCallbackCDecl(func(_ uintptr, dataPtr *byte, size uint32) (ret uintptr) {
			defer func() {
				if recover() != nil {
					ret = 0
				}
			}()
			if saveWriteBuf != nil && size > 0 && dataPtr != nil {
				saveWriteBuf.Write(unsafe.Slice(dataPtr, size))
			}
			return 1
		})
	})
	saveWriteBuf = &out
	defer func() { saveWriteBuf = nil }()
	fw := fpdfFileWrite{version: 1, writeBlock: saveCallbackPtr}
	// FPDF_INCREMENTAL = 1, FPDF_NO_INCREMENTAL = 2
	ok, _, _ := d.lib.saveAsCopy.Call(copyDoc, uintptr(unsafe.Pointer(&fw)), 2)
	if ok == 0 || out.Len() == 0 {
		return nil, errors.New("FPDF_SaveAsCopy failed")
	}
	return out.Bytes(), nil
}

func (d *pdfiumDoc) writeAnnotToPDFiumPage(pg uintptr, pw, ph float32, it pdfannot.Annotation) {
	// PDFium FPDF_ANNOT_* 子类型常量:
	// TEXT=1, LINK=2, FREETEXT=3, LINE=4, SQUARE=5, CIRCLE=6, HIGHLIGHT=9, UNDERLINE=10, SQUIGGLY=11, STRIKEOUT=12, INK=15
	subtype := uintptr(9)
	switch it.Type {
	case pdfannot.AnnHighlight:
		switch it.Style {
		case pdfannot.StyleUnderline:
			subtype = 10
		case pdfannot.StyleWavy:
			subtype = 11
		case pdfannot.StyleStrike:
			subtype = 12
		default:
			subtype = 9
		}
	case pdfannot.AnnArea:
		subtype = 5
	case pdfannot.AnnPin:
		subtype = 1
	case pdfannot.AnnInk:
		subtype = 15
	case pdfannot.AnnFreeText:
		subtype = 3
	case pdfannot.AnnShape:
		switch it.ShapeKind {
		case pdfannot.ShapeEllipse:
			subtype = 6
		case pdfannot.ShapeArrow:
			subtype = 4
		default:
			subtype = 5
		}
	}

	if d.lib.pageCreateAnnot == nil || d.lib.pageCloseAnnot == nil {
		return
	}
	annot, _, _ := d.lib.pageCreateAnnot.Call(pg, subtype)
	if annot == 0 {
		return
	}
	defer d.lib.pageCloseAnnot.Call(annot)

	r, g, b, a := colorToRGBA(it.Color, it.Type == pdfannot.AnnHighlight && it.Style == pdfannot.StyleHighlight)
	if d.lib.annotSetColor != nil {
		// FPDFANNOT_COLORTYPE_Color = 0
		d.lib.annotSetColor.Call(annot, 0, uintptr(r), uintptr(g), uintptr(b), uintptr(a))
	}

	if d.lib.annotSetRect != nil {
		rect := annotBoundsPDF(pw, ph, it)
		d.lib.annotSetRect.Call(annot, uintptr(unsafe.Pointer(&rect)))
	}

	if it.Type == pdfannot.AnnHighlight && len(it.Rects) > 0 && d.lib.annotAppendQuad != nil {
		for _, nrc := range it.Rects {
			x0 := clamp01(nrc.X) * pw
			x1 := clamp01(nrc.X+nrc.W) * pw
			y1 := (1 - clamp01(nrc.Y)) * ph
			y0 := (1 - clamp01(nrc.Y+nrc.H)) * ph
			qp := fpdfQuadPointsF{
				X1: x0, Y1: y1,
				X2: x1, Y2: y1,
				X3: x0, Y3: y0,
				X4: x1, Y4: y0,
			}
			d.lib.annotAppendQuad.Call(annot, uintptr(unsafe.Pointer(&qp)))
		}
	}

	if it.Type == pdfannot.AnnInk && len(it.Points) >= 2 && d.lib.annotAddInkStroke != nil {
		pts := make([]fpdfPointF, len(it.Points))
		for i, p := range it.Points {
			pts[i] = fpdfPointF{X: p.X * pw, Y: (1 - p.Y) * ph}
		}
		d.lib.annotAddInkStroke.Call(annot, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	}

	content := it.Body
	if it.Type == pdfannot.AnnFreeText && it.Text != "" {
		content = it.Text
	}
	if content != "" && d.lib.annotSetStringVal != nil {
		key := append([]byte("Contents"), 0)
		u16 := utf16.Encode([]rune(content))
		u16 = append(u16, 0)
		d.lib.annotSetStringVal.Call(annot, uintptr(unsafe.Pointer(&key[0])), uintptr(unsafe.Pointer(&u16[0])))
	}
}

func (d *pdfiumDoc) Close() error {
	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()
	if d.doc != 0 {
		d.lib.closeDocument.Call(d.doc)
		d.doc = 0
		d.raw = nil
	}
	return nil
}
