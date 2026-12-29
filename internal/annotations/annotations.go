// Package annotations 管理论文/长文 Markdown 的高亮与富文本批注（支持段落高亮、数学公式与代码块评论、
// 完整 Markdown/LaTeX/图片批注正文），依托 annotstore 无损持久化，绝不污染原始论文 .md 文档。
package annotations

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotstore"
)

// TargetKind 标识批注锚定的文档对象类型。
type TargetKind string

const (
	TargetText TargetKind = "text" // 段落或选中文本高亮/批注
	TargetMath TargetKind = "math" // 块级数学公式 ($$...$$) 评价注释
	TargetCode TargetKind = "code" // 围栏代码块 / Mermaid 评价注释
)

// 高亮荧光笔预设色名（贴合论文精读习惯）。
const (
	ColorYellow = "yellow"
	ColorGreen  = "green"
	ColorBlue   = "blue"
	ColorPink   = "pink"
	ColorPurple = "purple"
)

// 文本标记样式常量（与 internal/pdfannot 保持统一）。
const (
	StyleHighlight = "highlight"
	StyleUnderline = "underline"
	StyleWavy      = "wavy"
	StyleStrike    = "strike"
)

// AllColors 返回全部高亮颜色顺序列表。
var AllColors = []string{ColorYellow, ColorGreen, ColorBlue, ColorPink, ColorPurple}

// Note 描述单条高亮或富文本 Markdown 批注。
type Note struct {
	ID          string     `json:"id"`
	Kind        TargetKind `json:"kind"`
	Style       string     `json:"style,omitempty"` // 文本标记样式（highlight/underline/wavy/strike）
	Color       string     `json:"color"`
	Line        int        `json:"line"`                  // 0-based 锚定起始行
	EndLine     int        `json:"endLine,omitempty"`     // 0-based 结束行
	StartOffset int        `json:"startOffset,omitempty"` // 字节起始偏移（TargetText 高亮区间）
	EndOffset   int        `json:"endOffset,omitempty"`   // 字节结束偏移（TargetText 高亮区间）
	Quote       string     `json:"quote,omitempty"`       // 被高亮的原文摘录 / 公式源码 / 代码首行（用于行号漂移自动对齐）
	Body        string     `json:"body"`                  // 完整 Markdown 格式注释正文（支持粗体、列表、$...$/$$...$$ 数学公式与粘贴图片）
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

type manifest struct {
	Version   int                 `json:"version"`
	DocID     string              `json:"docId,omitempty"`
	Kind      annotstore.DocKind  `json:"kind,omitempty"`
	DocMeta   *annotstore.DocMeta `json:"docMeta,omitempty"`
	UpdatedAt time.Time           `json:"updatedAt,omitempty"`
	Notes     []Note              `json:"notes"`
}

// NewID 生成唯一批注标识。
func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "note-" + hex.EncodeToString(b[:])
}

// NormalizeColor 规范化高亮色名，支持 5 种预设色名或 #RGB/#RRGGBB 自定义十六进制色，非法值回退为经典黄色荧光笔。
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

// NormalizeStyle 规范化文本标记样式，非法或空值回退为荧光高亮。
func NormalizeStyle(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case StyleHighlight, StyleUnderline, StyleWavy, StyleStrike:
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return StyleHighlight
	}
}

// SidecarPath 返回当前文档对应的批注存储路径（文档库内为 .mdmygo/annotations/<docId>.json，外部文件为应用数据目录）。
func SidecarPath(docPath string) string {
	return annotstore.ResolveAnnotationPath(docPath, annotstore.KindMarkdown)
}

// LegacySidecarPath 返回旧版 v1 同目录伴生路径：<docDir>/.mdmygo/<docBase>.notes.json。
func LegacySidecarPath(docPath string) string {
	return annotstore.LegacySidecarPath(docPath)
}

// Load 读取指定文档的批注列表（按 OS FileID / 指纹 / 路径匹配，并兼容旧版伴生文件）；若尚无批注则返回 nil, nil。
func Load(docPath string) ([]Note, error) {
	data, _, _, found, err := annotstore.ReadPayload(docPath, annotstore.KindMarkdown)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	for i := range m.Notes {
		m.Notes[i].Color = NormalizeColor(m.Notes[i].Color)
		m.Notes[i].Style = NormalizeStyle(m.Notes[i].Style)
		if m.Notes[i].ID == "" {
			m.Notes[i].ID = NewID()
		}
		if m.Notes[i].Kind == "" {
			m.Notes[i].Kind = TargetText
		}
	}
	SortNotes(m.Notes)
	return m.Notes, nil
}

// Save 将文档批注原子写入批注存储（外部文件写入应用数据目录，库内文件写入库根 .mdmygo）；当批注清空时自动清理记录。
func Save(docPath string, notes []Note) error {
	if strings.TrimSpace(docPath) == "" {
		return nil
	}
	if len(notes) == 0 {
		return annotstore.DeletePayload(docPath, annotstore.KindMarkdown)
	}
	copied := make([]Note, len(notes))
	copy(copied, notes)
	SortNotes(copied)

	_, err := annotstore.WritePayload(docPath, annotstore.KindMarkdown, func(docID string, meta annotstore.DocMeta) ([]byte, error) {
		payload, merr := json.MarshalIndent(manifest{
			Version:   2,
			DocID:     docID,
			Kind:      annotstore.KindMarkdown,
			DocMeta:   &meta,
			UpdatedAt: time.Now().UTC(),
			Notes:     copied,
		}, "", "  ")
		if merr != nil {
			return nil, merr
		}
		return append(payload, '\n'), nil
	})
	return err
}

// SortNotes 按文档阅读顺序（行号 -> 字节偏移 -> 创建时间）排序批注。
func SortNotes(notes []Note) {
	sort.SliceStable(notes, func(i, j int) bool {
		if notes[i].Line != notes[j].Line {
			return notes[i].Line < notes[j].Line
		}
		if notes[i].StartOffset != notes[j].StartOffset {
			return notes[i].StartOffset < notes[j].StartOffset
		}
		return notes[i].CreatedAt.Before(notes[j].CreatedAt)
	})
}

// Reconcile 在文档正文发生增删改后，基于 Quote 文本指纹自动校正高亮偏移与块锚定行号。
// 若有任何一条批注的锚点被更新则返回 true。
func Reconcile(notes []Note, docText string) bool {
	if len(notes) == 0 || docText == "" {
		return false
	}
	changed := false
	lineStarts := computeLineStarts(docText)
	lineCount := len(lineStarts)

	for i := range notes {
		n := &notes[i]
		switch n.Kind {
		case TargetText:
			if n.Quote == "" {
				continue
			}
			// 已有区间仍然精确匹配时，仅同步行号
			if n.StartOffset >= 0 && n.EndOffset <= len(docText) && n.StartOffset < n.EndOffset &&
				docText[n.StartOffset:n.EndOffset] == n.Quote {
				ln := offsetToLine(lineStarts, n.StartOffset)
				if ln != n.Line {
					n.Line = ln
					changed = true
				}
				continue
			}
			// 原区间漂移：在全篇中就近寻找与旧 StartOffset 最接近的 Quote 出现位置
			bestIdx := findNearestOccurrence(docText, n.Quote, n.StartOffset)
			if bestIdx >= 0 {
				n.StartOffset = bestIdx
				n.EndOffset = bestIdx + len(n.Quote)
				n.Line = offsetToLine(lineStarts, bestIdx)
				n.EndLine = offsetToLine(lineStarts, n.EndOffset)
				changed = true
			}
		case TargetMath, TargetCode:
			if n.Line >= lineCount {
				n.Line = max(0, lineCount-1)
				changed = true
			}
			if n.Quote == "" {
				continue
			}
			// 仅当当前行仍是对应块起始围栏且紧随其后的块包含 Quote 时视为未漂移，否则全局就近重定位
			if !isBlockAnchoredAt(docText, lineStarts, n.Line, n.Kind, n.Quote) {
				if idx := findNearestOccurrence(docText, n.Quote, lineStarts[min(n.Line, lineCount-1)]); idx >= 0 {
					ln := offsetToLine(lineStarts, idx)
					// 回溯到最近的围栏行（$$ / ``` / ~~~）
					anchorLn := backtrackBlockStart(docText, lineStarts, ln, n.Kind)
					if anchorLn != n.Line {
						n.Line = anchorLn
						changed = true
					}
				}
			}
		}
	}
	return changed
}

func computeLineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func offsetToLine(starts []int, off int) int {
	idx := sort.Search(len(starts), func(i int) bool { return starts[i] > off }) - 1
	if idx < 0 {
		return 0
	}
	return idx
}

func findNearestOccurrence(haystack, needle string, hint int) int {
	if needle == "" {
		return -1
	}
	best := -1
	bestDist := 1 << 30
	off := 0
	for {
		idx := strings.Index(haystack[off:], needle)
		if idx < 0 {
			break
		}
		abs := off + idx
		dist := abs - hint
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist {
			bestDist = dist
			best = abs
		}
		off = abs + max(1, len(needle))
		if off >= len(haystack) {
			break
		}
	}
	return best
}

func isBlockAnchoredAt(docText string, starts []int, line int, kind TargetKind, quote string) bool {
	if line < 0 || line >= len(starts) {
		return false
	}
	lo := starts[line]
	firstEnd := len(docText)
	if line+1 < len(starts) {
		firstEnd = starts[line+1]
	}
	firstLine := strings.TrimSpace(strings.TrimRight(docText[lo:firstEnd], "\r\n"))
	if kind == TargetMath && !strings.HasPrefix(firstLine, "$$") {
		return false
	}
	if kind == TargetCode && !strings.HasPrefix(firstLine, "```") && !strings.HasPrefix(firstLine, "~~~") {
		return false
	}
	endLine := min(len(starts)-1, line+8)
	hi := len(docText)
	if endLine+1 < len(starts) {
		hi = starts[endLine+1]
	}
	return strings.Contains(docText[lo:hi], quote)
}

func backtrackBlockStart(docText string, starts []int, fromLine int, kind TargetKind) int {
	for ln := fromLine; ln >= 0 && ln >= fromLine-12; ln-- {
		lo := starts[ln]
		hi := len(docText)
		if ln+1 < len(starts) {
			hi = starts[ln+1]
		}
		t := strings.TrimSpace(strings.TrimRight(docText[lo:hi], "\r\n"))
		if kind == TargetMath && strings.HasPrefix(t, "$$") {
			return ln
		}
		if kind == TargetCode && (strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~")) {
			return ln
		}
	}
	return fromLine
}
