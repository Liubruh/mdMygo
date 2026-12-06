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
)

var (
	wasmInitMu sync.Mutex
	wasmPool   pdfium.Pool
	wasmInst   pdfium.Pdfium
	wasmMu     sync.Mutex
)

func getWasmInstance() (pdfium.Pdfium, error) {
	wasmInitMu.Lock()
	defer wasmInitMu.Unlock()
	if wasmInst != nil {
		return wasmInst, nil
	}
	pool, err := webassembly.Init(webassembly.Config{
		Context:      context.Background(),
		MinIdle:      1,
		MaxIdle:      1,
		MaxTotal:     1,
		ReuseWorkers: true,
		// 在 Windows GUI (-H=windowsgui) 无控制台进程中 os.Stdout/Stderr 句柄无效，
		// 必须重定向至 io.Discard 且清空 WASI FSConfig，否则 wazero 实例化必定失败。
		Stdout:   io.Discard,
		Stderr:   io.Discard,
		FSConfig: wazero.NewFSConfig(),
	})
	if err != nil {
		return nil, err
	}
	inst, err := pool.GetInstance(30 * time.Second)
	if err != nil {
		_ = pool.Close()
		return nil, err
	}
	wasmPool = pool
	wasmInst = inst
	return wasmInst, nil
}

func resetWasmInstanceLocked() {
	wasmInitMu.Lock()
	defer wasmInitMu.Unlock()
	if wasmInst != nil {
		_ = wasmInst.Close()
		wasmInst = nil
	}
	if wasmPool != nil {
		_ = wasmPool.Close()
		wasmPool = nil
	}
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
	raw       []byte
	doc       references.FPDF_DOCUMENT
	cnt       int
	pageSizes [][2]float32
}

func openWasmPDFium(path string) (Document, error) {
	if err := checkPDFFileSize(path); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		// Allow leading whitespace/BOM before %PDF- if any, otherwise let PDFium verify.
		if idx := bytes.Index(raw[:min(len(raw), 1024)], []byte("%PDF-")); idx < 0 {
			return nil, errors.New("invalid PDF file: missing %PDF- header")
		}
	}

	inst, err := getWasmInstance()
	if err != nil {
		return nil, err
	}

	wasmMu.Lock()
	defer wasmMu.Unlock()

	opened, err := inst.OpenDocument(&requests.OpenDocument{
		File: &raw,
	})
	if err != nil {
		if isFatalWasmErr(err) {
			resetWasmInstanceLocked()
		}
		return nil, err
	}

	cntResp, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{
		Document: opened.Document,
	})
	if err != nil || cntResp.PageCount <= 0 || cntResp.PageCount > maxPDFPages {
		_, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: opened.Document})
		if err != nil {
			if isFatalWasmErr(err) {
				resetWasmInstanceLocked()
			}
			return nil, err
		}
		return nil, fmt.Errorf("invalid pdf page count: %d", cntResp.PageCount)
	}

	sizes := make([][2]float32, cntResp.PageCount)
	for i := 0; i < cntResp.PageCount; i++ {
		sz, err := inst.GetPageSize(&requests.GetPageSize{
			Page: requests.Page{
				ByIndex: &requests.PageByIndex{
					Document: opened.Document,
					Index:    i,
				},
			},
		})
		if err == nil && sz.Width > 1 && sz.Height > 1 {
			sizes[i] = [2]float32{float32(sz.Width), float32(sz.Height)}
		} else {
			sizes[i] = [2]float32{595, 842}
		}
	}

	return &wasmPDFiumDoc{
		inst:      inst,
		path:      path,
		raw:       raw,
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
		RenderForm:  true,
		Document:    &d.doc,
	})
	if err != nil {
		if isFatalWasmErr(err) {
			resetWasmInstanceLocked()
			_ = debug.SetMemoryLimit(-1)
		}
		return nil, err
	}
	defer resp.Cleanup()

	rendered := resp.Result.RenderedImage
	if rendered == nil {
		return nil, errors.New("pdfium-wasm rendered empty image")
	}

	// 必须将 WASM 线性内存中的像素拷贝至独立 Go *image.RGBA 后才调用 Cleanup()，
	// 同时在纯白纸底上做 Over 合成（避免含透明通道的 PDF 图表呈现黑底）。
	b := rendered.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), &image.Uniform{C: color.RGBA{255, 255, 255, 255}}, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), rendered, b.Min, draw.Over)

	if rot != 0 {
		return rotateRGBA(out, rot), nil
	}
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
	if len(d.raw) == 0 {
		return nil, errors.New("pdfium-wasm document source unavailable")
	}

	opened, err := d.inst.OpenDocument(&requests.OpenDocument{
		File: &d.raw,
	})
	if err != nil {
		if isFatalWasmErr(err) {
			resetWasmInstanceLocked()
		}
		return nil, err
	}
	copyDoc := opened.Document
	defer func() {
		_, _ = d.inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: copyDoc})
	}()

	var newPages []references.FPDF_PAGE
	defer func() {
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
	if d.doc != "" {
		_, err := d.inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.doc})
		d.doc = ""
		d.raw = nil
		return err
	}
	return nil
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
