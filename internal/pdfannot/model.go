// Package pdfannot 管理 PDF 文档的高亮/下划线/波浪线/删除线、区域框选、便签、矢量手写、
// 矢量图形与自由文本批注数据模型、字符包围盒同行合并算法、Undo/Redo 历史栈、
// 隐藏伴生文件 .mdmygo/<filename>.pdf.notes.json 原子持久化与 Markdown 读书笔记导出。
package pdfannot

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotstore"
)

// AnnType 标识 PDF 批注对象的语义类型。
type AnnType string

const (
	AnnHighlight AnnType = "highlight" // 文本标记（高亮/下划线/波浪线/删除线）
	AnnArea      AnnType = "area"      // 区域框选（公式/图表）
	AnnPin       AnnType = "pin"       // 便签图钉
	AnnInk       AnnType = "ink"       // 矢量手写笔迹
	AnnShape     AnnType = "shape"     // 矢量图形（arrow/rect/ellipse）
	AnnFreeText  AnnType = "freetext"  // 原地自由文本框
)

// 文本标记样式常量。
const (
	StyleHighlight = "highlight"
	StyleUnderline = "underline"
	StyleWavy      = "wavy"
	StyleStrike    = "strike"
)

// 矢量图形类型常量。
const (
	ShapeArrow   = "arrow"
	ShapeRect    = "rect"
	ShapeEllipse = "ellipse"
)

// 手写笔刷预设常量。
const (
	PenFountain    = "fountain"
	PenHighlighter = "highlighter"
	PenLaser       = "laser"
)

// PaperFilter 标识 PDF 纸面护眼滤镜模式（独立于应用明暗主题）。
type PaperFilter string

const (
	PaperOriginal  PaperFilter = "original"
	PaperSepia     PaperFilter = "sepia"
	PaperDarkPaper PaperFilter = "dark-paper"
)

// 与 internal/annotations 统一的 5 色柔雅纸感荧光色系。
const (
	ColorYellow = "yellow"
	ColorGreen  = "green"
	ColorBlue   = "blue"
	ColorPink   = "pink"
	ColorPurple = "purple"
)

// AllColors 返回全部预设高亮颜色顺序列表。
var AllColors = []string{ColorYellow, ColorGreen, ColorBlue, ColorPink, ColorPurple}

// NormRect 描述页面归一化矩形（[0..1] × [0..1]，原点位于未旋转页面左上角）。
type NormRect struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w"`
	H float32 `json:"h"`
}

// InkPoint 描述归一化手写采样点及瞬时压感/速度线宽（单位：页面逻辑像素基准）。
type InkPoint struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w,omitempty"`
}

// Annotation 描述单条 PDF 批注、手写或自由文本对象。
type Annotation struct {
	ID        string      `json:"id"`
	PageUID   string      `json:"pageUid"`
	Type      AnnType     `json:"type"`
	Style     string      `json:"style,omitempty"`
	Color     string      `json:"color"`
	Rects     []NormRect  `json:"rects,omitempty"`
	Box       *NormRect   `json:"box,omitempty"`
	Pos       *[2]float32 `json:"pos,omitempty"`
	Points    []InkPoint  `json:"points,omitempty"`
	PenPreset string      `json:"penPreset,omitempty"`
	InkColor  string      `json:"inkColor,omitempty"`
	Width     float32     `json:"width,omitempty"`
	Opacity   float32     `json:"opacity,omitempty"`
	ShapeKind string      `json:"shapeKind,omitempty"`
	ShapePts  *[4]float32 `json:"shapePts,omitempty"`
	Text      string      `json:"text,omitempty"`
	FontSize  float32     `json:"fontSize,omitempty"`
	Quote     string      `json:"quote,omitempty"`
	Body      string      `json:"body"`
	CreatedAt time.Time   `json:"createdAt"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

// PageEditOp 描述单页逻辑编排（原页映射、旋转角度或插入的空白/横线/点阵笔记页）。
type PageEditOp struct {
	PageUID    string `json:"pageUid"`
	SourcePage int    `json:"sourcePage"`        // 0-based 原 PDF 页码；-1 表示插入的笔记页
	PaperBg    string `json:"paperBg,omitempty"` // blank | lined | grid
	Rotation   int    `json:"rotation"`          // 0 | 90 | 180 | 270
}

// DocumentState 是单个 PDF 文档的完整伴生持久化状态。
type DocumentState struct {
	Version   int                 `json:"version"`
	DocID     string              `json:"docId,omitempty"`
	Kind      annotstore.DocKind  `json:"kind,omitempty"`
	DocMeta   *annotstore.DocMeta `json:"docMeta,omitempty"`
	UpdatedAt time.Time           `json:"updatedAt,omitempty"`
	PageEdits []PageEditOp        `json:"pageEdits,omitempty"`
	Items     []Annotation        `json:"items"`
}

// NewID 生成带前缀的唯一批注标识。
func NewID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	if prefix == "" {
		prefix = "ann"
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

// NormalizeColor 规范化批注色名，支持 5 种预设色名或 #RGB/#RRGGBB 自定义十六进制色，非法值回退为经典黄色。
func NormalizeColor(c string) string {
	trimmed := strings.ToLower(strings.TrimSpace(c))
	switch trimmed {
	case ColorYellow, ColorGreen, ColorBlue, ColorPink, ColorPurple:
		return trimmed
	}
	if hex, ok := normalizeHexColor(trimmed); ok {
		return hex
	}
	return ColorYellow
}

// ColorRGB returns the 8-bit sRGB channels for a preset name or custom #RRGGBB annotation color.
func ColorRGB(c string) (r, g, b uint8) {
	norm := NormalizeColor(c)
	if strings.HasPrefix(norm, "#") && len(norm) == 7 {
		rv, _ := strconv.ParseUint(norm[1:3], 16, 8)
		gv, _ := strconv.ParseUint(norm[3:5], 16, 8)
		bv, _ := strconv.ParseUint(norm[5:7], 16, 8)
		return uint8(rv), uint8(gv), uint8(bv)
	}
	switch norm {
	case ColorGreen:
		return 78, 173, 117
	case ColorBlue:
		return 91, 141, 239
	case ColorPink:
		return 223, 107, 147
	case ColorPurple:
		return 155, 123, 234
	default:
		return 229, 169, 60
	}
}

func normalizeHexColor(s string) (string, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(hex) == 3 {
		hex = strings.Repeat(hex[:1], 2) + strings.Repeat(hex[1:2], 2) + strings.Repeat(hex[2:], 2)
	}
	if len(hex) != 6 || strings.Trim(hex, "0123456789abcdefABCDEF") != "" {
		return "", false
	}
	return "#" + strings.ToUpper(hex), true
}

// NormalizeStyle 规范化文本标记样式。
func NormalizeStyle(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case StyleHighlight, StyleUnderline, StyleWavy, StyleStrike:
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return StyleHighlight
	}
}

// NormalizePaperFilter 规范化纸面护眼滤镜。
func NormalizePaperFilter(f string) PaperFilter {
	switch strings.ToLower(strings.TrimSpace(f)) {
	case string(PaperOriginal), string(PaperSepia), string(PaperDarkPaper):
		return PaperFilter(strings.ToLower(strings.TrimSpace(f)))
	default:
		return PaperOriginal
	}
}

// NormalizeRotation 将旋转角度规范为 0/90/180/270。
func NormalizeRotation(deg int) int {
	deg %= 360
	if deg < 0 {
		deg += 360
	}
	switch {
	case deg >= 315 || deg < 45:
		return 0
	case deg < 135:
		return 90
	case deg < 225:
		return 180
	default:
		return 270
	}
}

// CloneState 对 DocumentState 执行深拷贝，供 Undo/Redo 与异步落盘使用。
func CloneState(st DocumentState) DocumentState {
	out := DocumentState{
		Version:   st.Version,
		DocID:     st.DocID,
		Kind:      st.Kind,
		UpdatedAt: st.UpdatedAt,
	}
	if st.DocMeta != nil {
		dm := *st.DocMeta
		out.DocMeta = &dm
	}
	if len(st.PageEdits) > 0 {
		out.PageEdits = make([]PageEditOp, len(st.PageEdits))
		copy(out.PageEdits, st.PageEdits)
	}
	if len(st.Items) > 0 {
		out.Items = make([]Annotation, len(st.Items))
		for i, it := range st.Items {
			cp := it
			if len(it.Rects) > 0 {
				cp.Rects = make([]NormRect, len(it.Rects))
				copy(cp.Rects, it.Rects)
			}
			if it.Box != nil {
				b := *it.Box
				cp.Box = &b
			}
			if it.Pos != nil {
				p := *it.Pos
				cp.Pos = &p
			}
			if len(it.Points) > 0 {
				cp.Points = make([]InkPoint, len(it.Points))
				copy(cp.Points, it.Points)
			}
			if it.ShapePts != nil {
				sp := *it.ShapePts
				cp.ShapePts = &sp
			}
			out.Items[i] = cp
		}
	}
	return out
}

// PrimaryY 返回批注在页面上的纵向锚点位置，用于排序。
func (a Annotation) PrimaryY() float32 {
	if len(a.Rects) > 0 {
		return a.Rects[0].Y
	}
	if a.Box != nil {
		return a.Box.Y
	}
	if a.Pos != nil {
		return a.Pos[1]
	}
	if len(a.Points) > 0 {
		return a.Points[0].Y
	}
	if a.ShapePts != nil {
		return min(a.ShapePts[1], a.ShapePts[3])
	}
	return 0
}

// SortItems 按页面顺序 -> 纵向坐标 -> 创建时间排序批注。
func SortItems(items []Annotation, pageOrder map[string]int) {
	sort.SliceStable(items, func(i, j int) bool {
		pi := pageOrder[items[i].PageUID]
		pj := pageOrder[items[j].PageUID]
		if pi != pj {
			return pi < pj
		}
		yi, yj := items[i].PrimaryY(), items[j].PrimaryY()
		if yi != yj {
			return yi < yj
		}
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})
}
