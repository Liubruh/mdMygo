package pdfengine

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
)

func TestMockDocumentSearchAndSubscriptMerge(t *testing.T) {
	doc := NewMockDocument("/tmp/sample.pdf")
	if doc.PageCount() != 3 || doc.Backend() != "mock" {
		t.Fatalf("unexpected mock doc metadata")
	}
	hits, err := SearchDocument(doc, "dmodel", 10)
	if err != nil {
		t.Fatalf("SearchDocument failed: %v", err)
	}
	if len(hits) != 1 || hits[0].PageIndex != 0 || len(hits[0].Rects) != 1 {
		t.Fatalf("expected 1 merged rect hit for subscript query, got %+v", hits)
	}
}

func TestPureGoFallbackOpenRenderSearchAndSave(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "minimal.pdf")
	// 最小可用含 BT...ET 文本流的单页 PDF
	pdfBytes := "%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n" +
		"2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n" +
		"3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R >> endobj\n" +
		"4 0 obj << /Length 44 >> stream\nBT /F1 12 Tf 72 720 Td (Hello Attention PDF) Tj ET\nendstream\nendobj\n%%EOF\n"
	if err := os.WriteFile(pdfPath, []byte(pdfBytes), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := OpenPureGoFallback(pdfPath)
	if err != nil {
		t.Fatalf("OpenPureGoFallback failed: %v", err)
	}
	defer doc.Close()

	if doc.PageCount() != 1 {
		t.Fatalf("expected 1 page, got %d", doc.PageCount())
	}
	img, err := doc.RenderPage(0, 520, 380, 90)
	if err != nil {
		t.Fatalf("RenderPage failed: %v", err)
	}
	if img.Bounds().Dx() != 520 || img.Bounds().Dy() != 380 {
		t.Fatalf("expected rotated bounds 520x380, got %v", img.Bounds())
	}

	hits, err := SearchDocument(doc, "Attention", 10)
	if err != nil {
		t.Fatalf("SearchDocument failed: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("expected 1 fallback search hit, got %+v", hits)
	}

	outPath := filepath.Join(dir, "out.pdf")
	err = doc.SaveWithAnnotations(outPath, nil, []pdfannot.Annotation{
		{ID: "h1", PageUID: "pg-0", Type: pdfannot.AnnHighlight, Color: pdfannot.ColorYellow, Quote: "Attention", Body: "Test note"},
	})
	if err != nil {
		t.Fatalf("SaveWithAnnotations failed: %v", err)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected saved annotated PDF at %s: %v", outPath, err)
	}
}

func TestWasmPDFiumOpenRenderExtractAndSave(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "vector.pdf")

	// Build a valid PDF with proper xref offsets and standard Type1 Helvetica font so PDFium renders glyphs.
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>\nendobj\n",
		"4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
		"5 0 obj\n<< /Length 58 >>\nstream\nBT /F1 24 Tf 72 720 Td (Hello Vector PDFium) Tj ET\nendstream\nendobj\n",
	}
	offsets := make([]int, len(objs))
	for i, obj := range objs {
		offsets[i] = buf.Len()
		buf.WriteString(obj)
	}
	xrefOffset := buf.Len()
	buf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for _, off := range offsets {
		buf.WriteString(pad10(off) + " 00000 n \n")
	}
	buf.WriteString("trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n")
	buf.WriteString(itoa(xrefOffset) + "\n%%EOF\n")

	if err := os.WriteFile(pdfPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := Open(pdfPath, "")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer doc.Close()

	if doc.Backend() != "pdfium-wasm" && doc.Backend() != "pdfium" {
		t.Fatalf("expected real PDFium backend, got %q", doc.Backend())
	}
	if doc.PageCount() != 1 {
		t.Fatalf("expected 1 page, got %d", doc.PageCount())
	}
	wPt, hPt, err := doc.PageSize(0)
	if err != nil || wPt < 500 || hPt < 800 {
		t.Fatalf("unexpected page size: %v x %v, err=%v", wPt, hPt, err)
	}

	img, err := doc.RenderPage(0, 595, 842, 0)
	if err != nil {
		t.Fatalf("RenderPage failed: %v", err)
	}
	nonWhite := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 245 || img.Pix[i+1] < 245 || img.Pix[i+2] < 245 {
			nonWhite++
		}
	}
	if nonWhite < 50 {
		t.Fatalf("expected rendered text glyphs on page, got only %d non-white pixels", nonWhite)
	}

	rotImg, err := doc.RenderPage(0, 842, 595, 90)
	if err != nil || rotImg.Bounds().Dx() != 842 || rotImg.Bounds().Dy() != 595 {
		t.Fatalf("expected rotated 90 render 842x595, got %v (err=%v)", rotImg.Bounds(), err)
	}

	hits, err := SearchDocument(doc, "Vector", 5)
	if err != nil {
		t.Fatalf("SearchDocument failed: %v", err)
	}
	if len(hits) != 1 || len(hits[0].Rects) == 0 {
		t.Fatalf("expected search hit with bounding rects, got %+v", hits)
	}

	outPath := filepath.Join(dir, "annotated.pdf")
	err = doc.SaveWithAnnotations(outPath, nil, []pdfannot.Annotation{
		{ID: "a1", PageUID: "pg-0", Type: pdfannot.AnnHighlight, Style: pdfannot.StyleHighlight, Color: pdfannot.ColorYellow, Rects: hits[0].Rects, Body: "Checked"},
	})
	if err != nil {
		t.Fatalf("SaveWithAnnotations failed: %v", err)
	}
	if st, err := os.Stat(outPath); err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty annotated PDF at %s: %v", outPath, err)
	}
}

func pad10(n int) string {
	s := itoa(n)
	for len(s) < 10 {
		s = "0" + s
	}
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// TestDesktopDirPDFSmokeWhenEnvSet verifies real-world PDFs in MDMYGO_PDF_SMOKE_DIR (including
// -H=windowsgui detached-stdio binaries where os.Stdout/Stderr handles are invalid).
func TestDesktopDirPDFSmokeWhenEnvSet(t *testing.T) {
	dir := strings.TrimSpace(os.Getenv("MDMYGO_PDF_SMOKE_DIR"))
	if dir == "" {
		t.Skip("MDMYGO_PDF_SMOKE_DIR not set")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	tested := 0
	for _, ent := range entries {
		if ent.IsDir() || !strings.EqualFold(filepath.Ext(ent.Name()), ".pdf") {
			continue
		}
		p := filepath.Join(dir, ent.Name())
		doc, err := Open(p, "")
		if err != nil {
			t.Fatalf("Open(%q) failed: %v", p, err)
		}
		if doc.Backend() == "fallback" {
			_ = doc.Close()
			t.Fatalf("Open(%q) degraded to fallback backend!", p)
		}
		w, h, err := doc.PageSize(0)
		if err != nil || w <= 0 || h <= 0 {
			_ = doc.Close()
			t.Fatalf("PageSize(%q) failed: %v (%vx%v)", p, err, w, h)
		}
		img, err := doc.RenderPage(0, 800, int(800*h/w), 0)
		if err != nil || img == nil {
			_ = doc.Close()
			t.Fatalf("RenderPage(%q) failed: %v", p, err)
		}
		nonWhite := 0
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] < 245 || img.Pix[i+1] < 245 || img.Pix[i+2] < 245 {
				nonWhite++
			}
		}
		chars, _ := doc.ExtractText(0)
		if nonWhite < 500 {
			_ = doc.Close()
			t.Fatalf("RenderPage(%q) unexpectedly blank (%d non-white pixels)", ent.Name(), nonWhite)
		}
		t.Logf("PASS file=%s backend=%s pages=%d size=%.1fx%.1f nonWhite=%d chars=%d",
			ent.Name(), doc.Backend(), doc.PageCount(), w, h, nonWhite, len(chars))
		_ = doc.Close()
		tested++
	}
	if tested == 0 {
		t.Fatalf("no PDF files found in %q", dir)
	}
}

func TestWasmPDFium200PageMemoryAndCleanup(t *testing.T) {
	const totalPages = 200
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "200pages.pdf")

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	totalObjs := 4 + totalPages
	offsets := make([]int, 0, totalObjs)

	// 1: Catalog
	offsets = append(offsets, buf.Len())
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	// 2: Pages
	offsets = append(offsets, buf.Len())
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [")
	for i := 0; i < totalPages; i++ {
		if i > 0 {
			buf.WriteByte(' ')
		}
		fmt.Fprintf(&buf, "%d 0 R", 3+i)
	}
	fmt.Fprintf(&buf, "] /Count %d >>\nendobj\n", totalPages)

	fontObj := 3 + totalPages
	contentObj := 4 + totalPages
	for i := 0; i < totalPages; i++ {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>\nendobj\n", 3+i, fontObj, contentObj)
	}

	offsets = append(offsets, buf.Len())
	fmt.Fprintf(&buf, "%d 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n", fontObj)

	stream := "BT /F1 24 Tf 72 720 Td (Page Memory Smoke) Tj ET"
	offsets = append(offsets, buf.Len())
	fmt.Fprintf(&buf, "%d 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", contentObj, len(stream), stream)

	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", totalObjs+1)
	for _, off := range offsets {
		buf.WriteString(pad10(off) + " 00000 n \n")
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjs+1, xrefOffset)

	if err := os.WriteFile(pdfPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := Open(pdfPath, "")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if doc.PageCount() != totalPages {
		_ = doc.Close()
		t.Fatalf("expected %d pages, got %d", totalPages, doc.PageCount())
	}

	for i := 0; i < totalPages; i += 10 {
		img, err := doc.RenderPage(i, 800, 1132, 0)
		if err != nil || img == nil {
			_ = doc.Close()
			t.Fatalf("RenderPage(%d) failed: %v", i, err)
		}
		nonWhite := 0
		for p := 0; p < len(img.Pix); p += 4 {
			if img.Pix[p] < 245 || img.Pix[p+1] < 245 || img.Pix[p+2] < 245 {
				nonWhite++
			}
		}
		if nonWhite < 30 {
			_ = doc.Close()
			t.Fatalf("page %d rendered too few non-white pixels: %d", i, nonWhite)
		}
	}

	if rr, ok := doc.(RegionRenderer); ok {
		tiles := []struct {
			rot  int
			rect pdfannot.NormRect
		}{
			{0, pdfannot.NormRect{X: 0, Y: 0, W: 0.5, H: 0.5}},
			{0, pdfannot.NormRect{X: 0.5, Y: 0.5, W: 0.5, H: 0.5}},
			{90, pdfannot.NormRect{X: 0.5, Y: 0, W: 0.5, H: 0.5}},
			{90, pdfannot.NormRect{X: 0, Y: 0.5, W: 0.5, H: 0.5}},
		}
		for idx, tc := range tiles {
			fw, fh := 4000, 5660
			if tc.rot%180 != 0 {
				fw, fh = 5660, 4000
			}
			tileImg, err := rr.RenderPageRegion(0, fw, fh, tc.rect, tc.rot)
			if err != nil || tileImg == nil {
				_ = doc.Close()
				t.Fatalf("RenderPageRegion case %d failed: %v", idx, err)
			}
			b := tileImg.Bounds()
			if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > maxRenderDim || b.Dy() > maxRenderDim {
				_ = doc.Close()
				t.Fatalf("RenderPageRegion case %d invalid bounds: %v", idx, b)
			}
		}
	}

	var msBefore runtime.MemStats
	runtime.ReadMemStats(&msBefore)
	t.Logf("during 200-page render: HeapAlloc=%.1f MiB HeapInuse=%.1f MiB Sys=%.1f MiB",
		float64(msBefore.HeapAlloc)/(1024*1024),
		float64(msBefore.HeapInuse)/(1024*1024),
		float64(msBefore.Sys)/(1024*1024),
	)

	backend := doc.Backend()
	if err := doc.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if backend == "pdfium-wasm" && WasmInstanceActive() {
		t.Fatalf("expected WasmInstanceActive() == false after closing last document")
	}

	runtime.GC()
	var msAfter runtime.MemStats
	runtime.ReadMemStats(&msAfter)
	t.Logf("after close + GC: HeapAlloc=%.1f MiB HeapInuse=%.1f MiB Sys=%.1f MiB",
		float64(msAfter.HeapAlloc)/(1024*1024),
		float64(msAfter.HeapInuse)/(1024*1024),
		float64(msAfter.Sys)/(1024*1024),
	)
	if msAfter.HeapAlloc >= 160<<20 {
		t.Fatalf("HeapAlloc after close too high: %.1f MiB (limit 160 MiB)", float64(msAfter.HeapAlloc)/(1024*1024))
	}
}
