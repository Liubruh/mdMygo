package pdfannot

import (
	"fmt"
	"path/filepath"
	"strings"
)

func sanitizeWikiBase(s string) string {
	r := strings.NewReplacer("[", "", "]", "", "|", "", "#", "")
	return r.Replace(s)
}

// ExportMarkdown 将 PDF 文档的全部高亮、区域框选、便签、自由文本与手写摘要导出为
// 结构化 Markdown 读书笔记，附带 [[<file>.pdf#page=N|p.N]] 双向回跳锚点。
func ExportMarkdown(docTitle, pdfPath string, pages []PageEditOp, items []Annotation) string {
	trimmedPath := strings.TrimSpace(pdfPath)
	base := ""
	if trimmedPath != "" {
		b := filepath.Base(trimmedPath)
		if b != "." && b != "/" && b != `\` {
			base = b
		}
	}
	if strings.TrimSpace(docTitle) == "" {
		docTitle = base
	}
	if strings.TrimSpace(docTitle) == "" {
		docTitle = "PDF 文档"
	}

	pageNumMap := make(map[string]int, len(pages))
	pageOrder := make(map[string]int, len(pages))
	for i, p := range pages {
		pageNumMap[p.PageUID] = i + 1
		pageOrder[p.PageUID] = i
	}

	copied := make([]Annotation, len(items))
	copy(copied, items)
	SortItems(copied, pageOrder)

	normNL := func(s string) string {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		return strings.ReplaceAll(s, "\r", "\n")
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s — 读书笔记\n\n", docTitle)
	if len(copied) == 0 {
		sb.WriteString("（暂无批注记录）\n")
		return sb.String()
	}

	linkBase := sanitizeWikiBase(base)
	for _, it := range copied {
		pg := pageNumMap[it.PageUID]
		if pg <= 0 {
			pg = 1
		}
		anchor := fmt.Sprintf("[p.%d]", pg)
		if linkBase != "" {
			anchor = fmt.Sprintf("[[%s#page=%d|p.%d]]", linkBase, pg, pg)
		}

		quote := strings.TrimSpace(normNL(it.Quote))
		if quote == "" && it.Type == AnnFreeText {
			quote = strings.TrimSpace(normNL(it.Text))
		}
		body := strings.TrimSpace(normNL(it.Body))
		indentedBody := strings.ReplaceAll(body, "\n", "\n  ")

		if quote != "" {
			fmt.Fprintf(&sb, "> %s %s\n", strings.ReplaceAll(quote, "\n", "\n> "), anchor)
		} else {
			fmt.Fprintf(&sb, "- **%s** %s\n", typeDisplayLabel(it), anchor)
		}
		if body != "" {
			if quote != "" {
				fmt.Fprintf(&sb, "\n- **批注**（%s）：%s\n\n", colorLabel(it.Color), indentedBody)
			} else {
				fmt.Fprintf(&sb, "  %s\n\n", indentedBody)
			}
		} else {
			sb.WriteByte('\n')
		}
	}
	return strings.TrimRight(sb.String(), "\n") + "\n"
}

func typeDisplayLabel(it Annotation) string {
	switch it.Type {
	case AnnHighlight:
		switch it.Style {
		case StyleUnderline:
			return "下划线"
		case StyleWavy:
			return "波浪线"
		case StyleStrike:
			return "删除线"
		default:
			return "高亮"
		}
	case AnnArea:
		return "区域框选"
	case AnnPin:
		return "便签"
	case AnnInk:
		return "手写笔迹"
	case AnnShape:
		return "矢量图形"
	case AnnFreeText:
		return "自由文本"
	default:
		return "批注"
	}
}

func colorLabel(c string) string {
	norm := NormalizeColor(c)
	if strings.HasPrefix(norm, "#") {
		return norm
	}
	switch norm {
	case ColorGreen:
		return "绿"
	case ColorBlue:
		return "蓝"
	case ColorPink:
		return "粉"
	case ColorPurple:
		return "紫"
	default:
		return "黄"
	}
}
