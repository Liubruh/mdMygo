// Package pdfengine 提供零 CGO 的 PDF 渲染、文本坐标提取、书签大纲解析与标准 ISO 32000 写回能力：
//   - Windows 下优先动态加载 PDFium (pdfium.dll) 获得原生高保真渲染与写回；
//   - 未配备 PDFium 或跨平台无动态库时自动无缝降级为纯 Go 解析渲染引擎；
//   - 同时提供 MockDocument 供全量单元测试离线运行。
package pdfengine

import (
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"os"
	"strings"
	"unicode"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
)

const (
	maxPDFFileBytes = 256 << 20 // 256 MiB 上限，防止恶意或损坏大文件耗尽内存
	maxPDFPages     = 100000
	maxRenderDim    = 2560
	maxRenderPixels = 4_000_000
)

func clampRenderSize(w, h int) (int, int) {
	if w <= 0 {
		w = 760
	}
	if h <= 0 {
		h = 1040
	}
	if w > maxRenderDim {
		h = int(int64(h) * int64(maxRenderDim) / int64(w))
		w = maxRenderDim
	}
	if h > maxRenderDim {
		w = int(int64(w) * int64(maxRenderDim) / int64(h))
		h = maxRenderDim
	}
	pixels := int64(w) * int64(h)
	if pixels > maxRenderPixels && pixels > 0 {
		scale := math.Sqrt(float64(maxRenderPixels) / float64(pixels))
		w = int(float64(w) * scale)
		h = int(float64(h) * scale)
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

func checkPDFFileSize(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.Size() > maxPDFFileBytes {
		return fmt.Errorf("pdf file too large (%d bytes, max %d)", st.Size(), maxPDFFileBytes)
	}
	return nil
}

var errPDFiumUnavailable = errors.New("pdfium dynamic library unavailable")

// TextChar 描述页面中单个字符的 Unicode 码点、归一化包围盒及上下标标记。
type TextChar struct {
	Rune     rune
	Rect     pdfannot.NormRect
	IsSubSup bool
}

// Bookmark 描述 PDF 内嵌目录大纲条目。
type Bookmark struct {
	Title     string
	PageIndex int // 0-based
	Level     int // 0-based 缩进层级
}

// SearchHit 描述单页全文检索命中片段与高亮矩形组。
type SearchHit struct {
	PageIndex int
	Snippet   string
	Rects     []pdfannot.NormRect
}

// Document 抽象可渲染、可取词、可写回批注的 PDF 文档引擎实例。
type Document interface {
	Path() string
	Backend() string
	PageCount() int
	PageSize(pageIdx int) (wPt, hPt float32, err error)
	RenderPage(pageIdx int, widthPx, heightPx int, rotation int) (*image.RGBA, error)
	ExtractText(pageIdx int) ([]TextChar, error)
	Bookmarks() ([]Bookmark, error)
	SaveWithAnnotations(dstPath string, edits []pdfannot.PageEditOp, items []pdfannot.Annotation) error
	Close() error
}

// RegionRenderer 支持按可视区域局部光栅化高倍率 PDF 页面切片，避免整页大图爆内存。
type RegionRenderer interface {
	RenderPageRegion(pageIdx int, fullW, fullH int, visNorm pdfannot.NormRect, rotation int) (*image.RGBA, error)
}

// Open 打开指定路径的 PDF 文档：
//   1. 若系统已配置原生 PDFium 动态库，优先使用；
//   2. 否则自动启用内置零配置 WASM PDFium 引擎（完整矢量/公式/CJK 渲染与文本坐标提取）；
//   3. 若前两者均失败，降级为纯 Go 轻量解析引擎。
func Open(path string, pdfiumHint string) (Document, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("empty pdf path")
	}
	if err := checkPDFFileSize(path); err != nil {
		return nil, err
	}
	if doc, err := openPDFium(path, pdfiumHint); err == nil && doc != nil {
		return doc, nil
	}
	if doc, err := openWasmPDFium(path); err == nil && doc != nil {
		return doc, nil
	} else if err != nil {
		log.Printf("warning: openWasmPDFium(%q) failed: %v; falling back to pure-Go renderer", path, err)
	}
	return OpenPureGoFallback(path)
}

// SearchPage 在指定页面中检索 query（大小写不敏感），返回带上下文摘录与同行合并高亮矩形的命中结果。
func SearchPage(doc Document, pageIdx int, query string) ([]SearchHit, error) {
	q := strings.TrimSpace(query)
	if doc == nil || q == "" {
		return nil, nil
	}
	chars, err := doc.ExtractText(pageIdx)
	if err != nil || len(chars) == 0 {
		return nil, err
	}
	runes := make([]rune, len(chars))
	for i, ch := range chars {
		r := ch.Rune
		if r == 0 || unicode.IsControl(r) {
			r = ' '
		}
		runes[i] = unicode.ToLower(r)
	}
	qRunes := []rune(strings.ToLower(q))
	if len(qRunes) == 0 || len(qRunes) > len(runes) {
		return nil, nil
	}

	var hits []SearchHit
	for i := 0; i <= len(runes)-len(qRunes); i++ {
		matched := true
		for j := range qRunes {
			if runes[i+j] != qRunes[j] {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		raw := make([]pdfannot.RawCharRect, 0, len(qRunes))
		for j := range qRunes {
			c := chars[i+j]
			raw = append(raw, pdfannot.RawCharRect{
				X:        c.Rect.X,
				Y:        c.Rect.Y,
				W:        c.Rect.W,
				H:        c.Rect.H,
				IsSubSup: c.IsSubSup,
			})
		}
		snipStart := max(0, i-22)
		snipEnd := min(len(chars), i+len(qRunes)+34)
		var snip strings.Builder
		for k := snipStart; k < snipEnd; k++ {
			r := chars[k].Rune
			if r == 0 || r == '\n' || r == '\r' || r == '\t' {
				snip.WriteByte(' ')
			} else {
				snip.WriteRune(r)
			}
		}
		hits = append(hits, SearchHit{
			PageIndex: pageIdx,
			Snippet:   strings.TrimSpace(snip.String()),
			Rects:     pdfannot.MergeLineRects(raw),
		})
		i += len(qRunes) - 1
	}
	return hits, nil
}

// SearchDocument 在整份 PDF 文档中检索 query，最多返回 maxHits 条结果。
func SearchDocument(doc Document, query string, maxHits int) ([]SearchHit, error) {
	return SearchDocumentCtx(doc, query, maxHits, nil)
}

// SearchDocumentCtx 在整份 PDF 文档中检索 query，支持通过 canceled 回调随时中止过期扫描。
func SearchDocumentCtx(doc Document, query string, maxHits int, canceled func() bool) ([]SearchHit, error) {
	if doc == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	if maxHits <= 0 {
		maxHits = 80
	}
	var all []SearchHit
	n := doc.PageCount()
	for p := 0; p < n; p++ {
		if canceled != nil && canceled() {
			return nil, nil
		}
		hits, err := SearchPage(doc, p, query)
		if err != nil {
			continue
		}
		for _, h := range hits {
			all = append(all, h)
			if len(all) >= maxHits {
				return all, nil
			}
		}
	}
	return all, nil
}

type fpdfRect struct {
	Left, Bottom, Right, Top float32
}

func annotBoundsPDF(pw, ph float32, it pdfannot.Annotation) fpdfRect {
	var minX, minY, maxX, maxY float32
	hasPt := false
	expand := func(x, y float32) {
		if !hasPt {
			minX, maxX = x, x
			minY, maxY = y, y
			hasPt = true
			return
		}
		minX = min(minX, x)
		minY = min(minY, y)
		maxX = max(maxX, x)
		maxY = max(maxY, y)
	}
	switch {
	case len(it.Rects) > 0:
		for _, rc := range it.Rects {
			expand(rc.X, rc.Y)
			expand(rc.X+rc.W, rc.Y+rc.H)
		}
	case it.Box != nil:
		expand(it.Box.X, it.Box.Y)
		expand(it.Box.X+it.Box.W, it.Box.Y+it.Box.H)
	case it.Pos != nil:
		expand(it.Pos[0], it.Pos[1])
		expand(min(1, it.Pos[0]+0.22), min(1, it.Pos[1]+0.05))
	case it.ShapePts != nil:
		expand(it.ShapePts[0], it.ShapePts[1])
		expand(it.ShapePts[2], it.ShapePts[3])
	case len(it.Points) > 0:
		for _, p := range it.Points {
			expand(p.X, p.Y)
		}
	}
	if !hasPt {
		minX, minY, maxX, maxY = 0.1, 0.1, 0.2, 0.15
	}
	minX, minY = clamp01(minX), clamp01(minY)
	maxX, maxY = clamp01(maxX), clamp01(maxY)
	return fpdfRect{
		Left:   minX * pw,
		Bottom: (1 - maxY) * ph,
		Right:  maxX * pw,
		Top:    (1 - minY) * ph,
	}
}

func colorToRGBA(c string, translucent bool) (r, g, b, a uint8) {
	a = 230
	if translucent {
		a = 95
	}
	switch pdfannot.NormalizeColor(c) {
	case pdfannot.ColorGreen:
		return 78, 173, 117, a
	case pdfannot.ColorBlue:
		return 91, 141, 239, a
	case pdfannot.ColorPink:
		return 223, 107, 147, a
	case pdfannot.ColorPurple:
		return 155, 123, 234, a
	default:
		return 229, 169, 60, a
	}
}
