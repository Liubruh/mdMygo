package pdfengine

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

type fallbackPage struct {
	wPt, hPt float32
	lines    []string
}

type fallbackDoc struct {
	path  string
	raw   []byte
	pages []fallbackPage
}

var (
	rePDFMediaBox = regexp.MustCompile(`/MediaBox\s*\[\s*(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s*\]`)
	rePDFPageLeaf = regexp.MustCompile(`/Type\s*/Page\b`)
)

// OpenPureGoFallback 使用纯 Go 轻量解析器打开 PDF（不依赖外部 C 动态库），
// 支持页面尺寸识别、流解压文本提取、分页阅读渲染、划选坐标定位及标准 PDF 副本导出。
func OpenPureGoFallback(path string) (Document, error) {
	if err := checkPDFFileSize(path); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		if idx := bytes.Index(data[:min(len(data), 1024)], []byte("%PDF-")); idx < 0 {
			return nil, errors.New("invalid PDF file: missing %PDF- header")
		}
	}

	pages := parseFallbackPages(data)
	if len(pages) == 0 {
		pages = []fallbackPage{{
			wPt: 595,
			hPt: 842,
			lines: []string{
				filepath.Base(path),
				"",
				"(Scanned or encrypted PDF page stream; markup, area clip & ink tools remain available.)",
			},
		}}
	}
	return &fallbackDoc{
		path:  path,
		raw:   data,
		pages: pages,
	}, nil
}

func (d *fallbackDoc) Path() string    { return d.path }
func (d *fallbackDoc) Backend() string { return "fallback" }
func (d *fallbackDoc) PageCount() int  { return len(d.pages) }
func (d *fallbackDoc) Close() error    { return nil }

func (d *fallbackDoc) PageSize(pageIdx int) (float32, float32, error) {
	if pageIdx < 0 || pageIdx >= len(d.pages) {
		return 0, 0, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	return d.pages[pageIdx].wPt, d.pages[pageIdx].hPt, nil
}

func (d *fallbackDoc) Bookmarks() ([]Bookmark, error) {
	out := make([]Bookmark, 0, len(d.pages))
	for i, pg := range d.pages {
		title := fmt.Sprintf("Page %d", i+1)
		for _, ln := range pg.lines {
			t := strings.TrimSpace(ln)
			if len([]rune(t)) >= 3 {
				if len([]rune(t)) > 48 {
					t = string([]rune(t)[:48]) + "..."
				}
				title = t
				break
			}
		}
		out = append(out, Bookmark{Title: title, PageIndex: i, Level: 0})
	}
	return out, nil
}

func (d *fallbackDoc) RenderPage(pageIdx int, widthPx, heightPx int, rotation int) (*image.RGBA, error) {
	if pageIdx < 0 || pageIdx >= len(d.pages) {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	widthPx, heightPx = clampRenderSize(widthPx, heightPx)
	rot := pdfannot.NormalizeRotation(rotation)
	reqW, reqH := widthPx, heightPx
	if rot%180 != 0 {
		reqW, reqH = heightPx, widthPx
	}
	pg := d.pages[pageIdx]

	img := image.NewRGBA(image.Rect(0, 0, reqW, reqH))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{255, 255, 255, 255}}, image.Point{}, draw.Src)

	// 页面极简页眉与分割线
	ink := color.RGBA{34, 40, 49, 255}
	muted := color.RGBA{120, 128, 142, 255}
	lineCol := color.RGBA{226, 230, 238, 255}

	marginX := max(24, reqW/13)
	headerY := max(22, reqH/26)
	for x := marginX; x < reqW-marginX; x++ {
		img.SetRGBA(x, headerY+8, lineCol)
		img.SetRGBA(x, reqH-headerY-12, lineCol)
	}

	fd := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(muted),
		Face: basicfont.Face7x13,
	}
	fd.Dot = fixed.P(marginX, headerY)
	fd.DrawString(fmt.Sprintf("%s   |   Page %d / %d", filepath.Base(d.path), pageIdx+1, len(d.pages)))

	// 渲染正文文本行（与 ExtractText 坐标保持严格一致）
	fd.Src = image.NewUniform(ink)
	topY := max(54, reqH/14)
	lineStep := max(18, reqH/44)
	maxLines := (reqH - topY - headerY - 24) / lineStep
	for i, ln := range pg.lines {
		if i >= maxLines {
			break
		}
		y := topY + i*lineStep
		fd.Dot = fixed.P(marginX, y)
		fd.DrawString(ln)
	}

	fd.Src = image.NewUniform(muted)
	fd.Dot = fixed.P(marginX, reqH-headerY+4)
	fd.DrawString("Pure-Go PDF Renderer (Place pdfium.dll beside mdmygo.exe for full vector/CJK fidelity)")

	return rotateRGBA(img, rot), nil
}

func (d *fallbackDoc) ExtractText(pageIdx int) ([]TextChar, error) {
	if pageIdx < 0 || pageIdx >= len(d.pages) {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	pg := d.pages[pageIdx]
	const refW, refH = float32(760), float32(1040)
	marginX := float32(max(24, int(refW)/13))
	topY := float32(max(54, int(refH)/14))
	lineStep := float32(max(18, int(refH)/44))

	var out []TextChar
	for li, ln := range pg.lines {
		yBaseline := topY + float32(li)*lineStep
		yNorm := (yBaseline - 12) / refH
		hNorm := float32(15) / refH
		if yNorm+hNorm > 0.94 {
			break
		}
		xCursor := marginX
		for _, r := range ln {
			cw := float32(7.0)
			if r > 0x2E80 {
				cw = 13.0
			}
			out = append(out, TextChar{
				Rune: r,
				Rect: pdfannot.NormRect{
					X: xCursor / refW,
					Y: yNorm,
					W: cw / refW,
					H: hNorm,
				},
			})
			xCursor += cw
		}
		out = append(out, TextChar{
			Rune: '\n',
			Rect: pdfannot.NormRect{X: xCursor / refW, Y: yNorm, W: 0.002, H: hNorm},
		})
	}
	return out, nil
}

func (d *fallbackDoc) SaveWithAnnotations(dstPath string, edits []pdfannot.PageEditOp, items []pdfannot.Annotation) error {
	// 纯 Go 降级模式导出 PDF 副本，并将批注摘要插入最后一个 %%EOF 之前以符合 ISO 32000 尾部扫描规范。
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	out := make([]byte, len(d.raw))
	copy(out, d.raw)
	if len(items) > 0 || len(edits) > 0 {
		var meta bytes.Buffer
		meta.WriteString("\n% mdMygo-PDF-Annotations-Summary\n")
		for _, it := range items {
			meta.WriteString(fmt.Sprintf("%% [%s:%s] %s | %s\n", it.Type, it.Color, sanitizeComment(it.Quote), sanitizeComment(it.Body)))
		}
		if idx := bytes.LastIndex(out, []byte("%%EOF")); idx >= 0 && len(out)-idx <= 1024 {
			merged := make([]byte, 0, len(out)+meta.Len())
			merged = append(merged, out[:idx]...)
			merged = append(merged, meta.Bytes()...)
			merged = append(merged, out[idx:]...)
			out = merged
		} else {
			out = append(out, meta.Bytes()...)
		}
	}
	return writeBytesAtomic(dstPath, out)
}

func sanitizeComment(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func parseFallbackPages(data []byte) []fallbackPage {
	// 提取流内所有文本块与 MediaBox，按 PDF 页面对象组织
	streams := extractAllStreamTexts(data)
	boxes := rePDFMediaBox.FindAllSubmatch(data, 64)
	pageLeaves := rePDFPageLeaf.FindAllIndex(data, maxPDFPages)

	pageCount := min(len(pageLeaves), 10000)
	if pageCount == 0 {
		pageCount = min(max(1, len(streams)), 10000)
	}
	var wPt, hPt float32 = 595, 842
	if len(boxes) > 0 {
		x0, _ := strconv.ParseFloat(string(boxes[0][1]), 32)
		y0, _ := strconv.ParseFloat(string(boxes[0][2]), 32)
		x1, _ := strconv.ParseFloat(string(boxes[0][3]), 32)
		y1, _ := strconv.ParseFloat(string(boxes[0][4]), 32)
		if x1-x0 > 50 && y1-y0 > 50 {
			wPt = float32(x1 - x0)
			hPt = float32(y1 - y0)
		}
	}

	pages := make([]fallbackPage, pageCount)
	for i := 0; i < pageCount; i++ {
		pages[i] = fallbackPage{wPt: wPt, hPt: hPt}
		if i < len(streams) && len(streams[i]) > 0 {
			pages[i].lines = wrapLines(streams[i], 82)
		} else {
			pages[i].lines = []string{
				fmt.Sprintf("Page %d (No plain text operators in stream; annotation & ink layers active)", i+1),
			}
		}
	}
	return pages
}

func extractAllStreamTexts(data []byte) [][]string {
	const (
		maxFallbackStreams          = 2000
		maxTotalDecompressedBytes   = 32 << 20
	)
	var result [][]string
	offset := 0
	totalDecoded := 0
	for streamCount := 0; streamCount < maxFallbackStreams && totalDecoded < maxTotalDecompressedBytes; streamCount++ {
		idx := bytes.Index(data[offset:], []byte("stream"))
		if idx < 0 {
			break
		}
		start := offset + idx + len("stream")
		if start < len(data) && data[start] == '\r' {
			start++
		}
		if start < len(data) && data[start] == '\n' {
			start++
		}
		endIdx := bytes.Index(data[start:], []byte("endstream"))
		if endIdx < 0 {
			break
		}
		rawStream := bytes.TrimRight(data[start:start+endIdx], "\r\n")
		offset = start + endIdx + len("endstream")

		decoded := tryInflate(rawStream)
		totalDecoded += len(decoded)
		lines := parsePDFTextOperators(decoded)
		if len(lines) > 0 {
			result = append(result, lines)
		}
	}
	return result
}

func tryInflate(b []byte) []byte {
	zr, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return b
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, 4<<20))
	if err != nil && len(out) == 0 {
		return b
	}
	return out
}

func parsePDFTextOperators(stream []byte) []string {
	var lines []string
	var cur strings.Builder
	flush := func() {
		s := strings.TrimSpace(cur.String())
		if s != "" {
			lines = append(lines, s)
		}
		cur.Reset()
	}

	for i := 0; i < len(stream); i++ {
		if stream[i] == '(' {
			txt, next := readPDFLiteralString(stream, i)
			i = next
			// Look ahead briefly for Tj or TJ or '
			tail := strings.TrimSpace(string(stream[min(len(stream), i+1):min(len(stream), i+10)]))
			if strings.HasPrefix(tail, "Tj") || strings.HasPrefix(tail, "'") || strings.HasPrefix(tail, "\"") || strings.Contains(tail, "]") {
				if cur.Len() > 0 && txt != "" && !strings.HasPrefix(txt, " ") {
					cur.WriteByte(' ')
				}
				cur.WriteString(txt)
			} else if len(txt) >= 2 && utf8.ValidString(txt) {
				if cur.Len() > 0 {
					cur.WriteByte(' ')
				}
				cur.WriteString(txt)
			}
		} else if i+2 <= len(stream) && (bytes.Equal(stream[i:i+2], []byte("Td")) || bytes.Equal(stream[i:i+2], []byte("TD")) || bytes.Equal(stream[i:i+2], []byte("T*")) || bytes.Equal(stream[i:i+2], []byte("ET"))) {
			flush()
		}
	}
	flush()
	return lines
}

func readPDFLiteralString(b []byte, openIdx int) (string, int) {
	var out strings.Builder
	depth := 0
	for i := openIdx; i < len(b); i++ {
		ch := b[i]
		if ch == '\\' && i+1 < len(b) {
			i++
			switch b[i] {
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case '(', ')', '\\':
				out.WriteByte(b[i])
			default:
				out.WriteByte(b[i])
			}
			continue
		}
		if ch == '(' {
			if depth > 0 {
				out.WriteByte(ch)
			}
			depth++
			continue
		}
		if ch == ')' {
			depth--
			if depth <= 0 {
				return out.String(), i
			}
			out.WriteByte(ch)
			continue
		}
		if ch >= 32 && ch < 127 {
			out.WriteByte(ch)
		}
	}
	return out.String(), len(b) - 1
}

func wrapLines(in []string, maxCols int) []string {
	var out []string
	for _, s := range in {
		r := []rune(s)
		for len(r) > maxCols {
			out = append(out, string(r[:maxCols]))
			r = r[maxCols:]
		}
		out = append(out, string(r))
	}
	return out
}

func rotateRGBA(src *image.RGBA, deg int) *image.RGBA {
	rot := pdfannot.NormalizeRotation(deg)
	if rot == 0 || src == nil {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	switch rot {
	case 90:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(h-1-y, x, src.RGBAAt(x, y))
			}
		}
	case 180:
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(w-1-x, h-1-y, src.RGBAAt(x, y))
			}
		}
	case 270:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetRGBA(y, w-1-x, src.RGBAAt(x, y))
			}
		}
	default:
		return src
	}
	return dst
}

func writeBytesAtomic(path string, payload []byte) error {
	dir := filepath.Dir(path)
	tmpFile, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(payload); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := replaceFileAtomic(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
