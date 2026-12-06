package pdfengine

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
)

// MockDocument 提供纯内存 PDF 测试替身，用于离线单元测试与性能基准验证。
type MockDocument struct {
	path        string
	pages       [][]TextChar
	bookmarks   []Bookmark
	RenderCalls atomic.Int32
	SavedPath   string
	SavedEdits  []pdfannot.PageEditOp
	SavedItems  []pdfannot.Annotation
}

// NewMockDocument 创建包含 3 页学术论文样例数据的 MockDocument。
func NewMockDocument(path string) *MockDocument {
	buildLine := func(text string, y float32, subRange [2]int) []TextChar {
		out := make([]TextChar, 0, len([]rune(text))+1)
		x := float32(0.08)
		for i, r := range []rune(text) {
			isSub := subRange[1] > subRange[0] && i >= subRange[0] && i < subRange[1]
			yy := y
			hh := float32(0.020)
			if isSub {
				yy += 0.008
				hh = 0.014
			}
			out = append(out, TextChar{
				Rune:     r,
				Rect:     pdfannot.NormRect{X: x, Y: yy, W: 0.011, H: hh},
				IsSubSup: isSub,
			})
			x += 0.012
		}
		out = append(out, TextChar{Rune: '\n', Rect: pdfannot.NormRect{X: x, Y: y, W: 0.002, H: 0.020}})
		return out
	}

	p0 := append(buildLine("Attention Is All You Need", 0.10, [2]int{}),
		buildLine("with dmodel-dimensional keys and values", 0.22, [2]int{6, 11})...)
	p1 := append(buildLine("Multi-Head Attention", 0.12, [2]int{}),
		buildLine("Transformer achieves 28.4 BLEU on WMT14", 0.28, [2]int{})...)
	p2 := buildLine("Conclusion and References", 0.14, [2]int{})

	return &MockDocument{
		path:  path,
		pages: [][]TextChar{p0, p1, p2},
		bookmarks: []Bookmark{
			{Title: "1. Introduction", PageIndex: 0, Level: 0},
			{Title: "2. Multi-Head Attention", PageIndex: 1, Level: 1},
			{Title: "3. Conclusion", PageIndex: 2, Level: 0},
		},
	}
}

func (m *MockDocument) Path() string    { return m.path }
func (m *MockDocument) Backend() string { return "mock" }
func (m *MockDocument) PageCount() int  { return len(m.pages) }
func (m *MockDocument) Close() error    { return nil }

func (m *MockDocument) PageSize(pageIdx int) (float32, float32, error) {
	if pageIdx < 0 || pageIdx >= len(m.pages) {
		return 0, 0, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	return 595, 842, nil
}

func (m *MockDocument) RenderPage(pageIdx int, widthPx, heightPx int, rotation int) (*image.RGBA, error) {
	if pageIdx < 0 || pageIdx >= len(m.pages) {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	m.RenderCalls.Add(1)
	if widthPx <= 0 {
		widthPx = 320
	}
	if heightPx <= 0 {
		heightPx = 440
	}
	img := image.NewRGBA(image.Rect(0, 0, widthPx, heightPx))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{255, 255, 255, 255}}, image.Point{}, draw.Src)
	return rotateRGBA(img, rotation), nil
}

func (m *MockDocument) ExtractText(pageIdx int) ([]TextChar, error) {
	if pageIdx < 0 || pageIdx >= len(m.pages) {
		return nil, fmt.Errorf("page index out of range: %d", pageIdx)
	}
	cp := make([]TextChar, len(m.pages[pageIdx]))
	copy(cp, m.pages[pageIdx])
	return cp, nil
}

func (m *MockDocument) Bookmarks() ([]Bookmark, error) {
	cp := make([]Bookmark, len(m.bookmarks))
	copy(cp, m.bookmarks)
	return cp, nil
}

func (m *MockDocument) SaveWithAnnotations(dstPath string, edits []pdfannot.PageEditOp, items []pdfannot.Annotation) error {
	m.SavedPath = dstPath
	m.SavedEdits = append([]pdfannot.PageEditOp(nil), edits...)
	m.SavedItems = append([]pdfannot.Annotation(nil), items...)
	if dstPath == "" {
		return nil
	}
	_ = os.MkdirAll(filepath.Dir(dstPath), 0o755)
	return os.WriteFile(dstPath, []byte("%PDF-1.4\n% mock annotated pdf\n"), 0o644)
}
