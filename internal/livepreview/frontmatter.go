package livepreview

import (
	"fmt"
	"strings"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// FrontmatterField 描述文档顶部 YAML Frontmatter 中的单个属性键值对。
type FrontmatterField struct {
	Key    string
	Values []string
	IsList bool
}

// ParseFrontmatter 识别文档开头以 `---` 包裹的 YAML Frontmatter 块，返回解析后的属性字段与结束行号。
// 仅当第 0 行为 `---`、存在闭合 `---`（或 `...`）且内部包含至少一个有效 `key:` 字段时返回 ok=true，
// 避免把普通水平分隔线误判为 Frontmatter。
func ParseFrontmatter(b *editor.Buffer) ([]FrontmatterField, int, bool) {
	if b == nil || b.LineCount() < 3 {
		return nil, 0, false
	}
	first := strings.TrimSpace(strings.TrimRight(b.Line(0), "\r"))
	if first != "---" {
		return nil, 0, false
	}
	maxScan := b.LineCount()
	if maxScan > 80 {
		maxScan = 80
	}
	endLine := -1
	for i := 1; i < maxScan; i++ {
		t := strings.TrimSpace(strings.TrimRight(b.Line(i), "\r"))
		if t == "---" || t == "..." {
			endLine = i
			break
		}
	}
	if endLine <= 1 {
		return nil, 0, false
	}

	var fields []FrontmatterField
	for i := 1; i < endLine; i++ {
		raw := strings.TrimRight(b.Line(i), "\r")
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && len(fields) > 0 {
			val := trimYAMLQuotes(strings.TrimSpace(trimmed[2:]))
			if val != "" {
				fields[len(fields)-1].Values = append(fields[len(fields)-1].Values, val)
				fields[len(fields)-1].IsList = true
			}
			continue
		}
		colon := strings.IndexByte(raw, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(raw[:colon])
		if key == "" || strings.ContainsAny(key, " \t#[]") {
			continue
		}
		valStr := strings.TrimSpace(raw[colon+1:])
		if strings.HasPrefix(valStr, "[") && strings.HasSuffix(valStr, "]") {
			inner := strings.TrimSpace(valStr[1 : len(valStr)-1])
			var vals []string
			if inner != "" {
				for _, part := range strings.Split(inner, ",") {
					v := trimYAMLQuotes(strings.TrimSpace(part))
					if v != "" {
						vals = append(vals, v)
					}
				}
			}
			fields = append(fields, FrontmatterField{Key: key, Values: vals, IsList: true})
		} else if valStr == "" {
			fields = append(fields, FrontmatterField{Key: key, IsList: true})
		} else {
			fields = append(fields, FrontmatterField{Key: key, Values: []string{trimYAMLQuotes(valStr)}})
		}
	}
	if len(fields) == 0 {
		return nil, 0, false
	}
	return fields, endLine, true
}

func trimYAMLQuotes(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func isFrontmatterPillField(f FrontmatterField) bool {
	if f.IsList || len(f.Values) > 1 {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(f.Key)) {
	case "tags", "tag", "keywords", "categories", "category", "status", "type":
		return true
	}
	return false
}

// frontmatterBlock 将文档顶部的 YAML Frontmatter 渲染为无外框紧凑属性区（Minimal Inline Properties）：
//   - 摒弃厚重的外框盒子，采用轻盈键值行 + 底部细分隔线，支持一键折叠为单行摘要；
//   - 点击属性值或右上角「编辑属性 / YAML 源码」按钮可将光标移入第 1 行，立即展开原始 YAML 源码供编辑。
func frontmatterBlock(
	st *editor.State,
	lastLine int,
	fields []FrontmatterField,
	baseSize float32,
	spec themes.Spec,
	uiState *InteractiveState,
) editor.Block {
	collapsed := uiState != nil && uiState.FrontmatterCollapsed
	estH := float32(38 + len(fields)*26)
	if estH < 58 {
		estH = 58
	}
	if collapsed {
		estH = 38
	}
	return editor.Block{
		Line:        0,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("YAML Frontmatter 属性卡片", "YAML Frontmatter Properties"),
		Content: func(c *ui.Context, e ui.Element, _ editor.Block) {
			t := c.Theme()
			borderCol := t.Border
			if spec.Border.A > 0 {
				borderCol = spec.Border
			}
			accent := t.Accent
			if spec.Accent.A > 0 {
				accent = spec.Accent
			}
			fs := baseSize - 2
			if fs < 11.5 {
				fs = 11.5
			}

			focusYAML := func() {
				if st != nil && st.Buffer != nil && st.Buffer.LineCount() > 1 {
					targetLine := 1
					if targetLine > lastLine {
						targetLine = 0
					}
					raw := strings.TrimRight(st.Buffer.Line(targetLine), "\r")
					off := st.Buffer.Offset(editor.Pos{Line: targetLine, Col: len(raw)})
					st.Select(off, off)
				}
			}

			e.Padding(2, 0, 10, 0).Children(func() {
				card := ui.Column(c.Key("fm-card")).FillWidth().Padding(4, 2, 10, 2).Gap(6).
					BorderWidth(0, 0, 1, 0).BorderColor(borderCol.Alpha(0.85))
				card.Children(func() {
					// 紧凑顶部控制行：一键折叠/展开 + 编辑 YAML 源码
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						toggleLabel := i18n.Tf("文档属性 (%d 项 · 点击折叠)", "Properties (%d · click to collapse)", len(fields))
						if collapsed {
							toggleLabel = i18n.Tf("文档属性 (已折叠 %d 项 · 点击展开)", "Properties (%d collapsed · click to expand)", len(fields))
						}
						foldBtn := ui.Row(c.Key("fm-fold-btn")).Padding(2, 6).Gap(5).Radius(5).
							AlignItems(ui.Center).Cursor(ui.CursorPointer)
						if foldBtn.Hovered() {
							foldBtn.Background(t.Border.Alpha(0.32))
						}
						foldBtn.Children(func() {
							ui.Icon(c, icons.Tag).FontSize(fs - 0.5).TextColor(accent)
							ui.Text(c, toggleLabel).FontSize(fs - 0.8).Bold().TextColor(t.TextMuted)
						})
						if foldBtn.Clicked() && uiState != nil {
							uiState.FrontmatterCollapsed = !uiState.FrontmatterCollapsed
							uiState.Rev++
							c.AnimationFrame()
						}

						ui.Spacer(c)

						editBtn := ui.Button(c.Key("fm-edit-btn"), i18n.T("编辑属性", "Edit YAML")).FontSize(fs - 1.2).
							Padding(2, 7).Radius(5).Border(0, ui.Transparent).
							Background(ui.Transparent).TextColor(accent)
						if editBtn.Hovered() {
							editBtn.Background(accent.Alpha(0.12))
						}
						if editBtn.Clicked() {
							focusYAML()
						}
					})

					if !collapsed {
						// 无框紧凑属性键值对列表
						ui.Column(c).FillWidth().Padding(0, 6).Gap(5).Children(func() {
							for idx, f := range fields {
								field := f
								row := ui.Row(c.Key(fmt.Sprintf("fm-row-%d", idx))).FillWidth().Gap(10).AlignItems(ui.Center)
								row.Children(func() {
									ui.Text(c, field.Key).FontSize(fs - 0.5).TextColor(t.TextMuted.Alpha(0.82)).
										Width(88).SingleLine().Shrink(0)
									if len(field.Values) == 0 {
										ui.Text(c, "—").FontSize(fs - 0.5).TextColor(t.TextMuted.Alpha(0.5))
									} else if isFrontmatterPillField(field) {
										ui.Row(c).Grow(1).Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
											for j, v := range field.Values {
												ui.Text(c.Key(fmt.Sprintf("fm-pill-%d-%d", idx, j)), v).FontSize(fs - 1).TextColor(accent).
													Padding(1.5, 8).Radius(999).
													Background(accent.Alpha(0.11)).
													Border(0.8, accent.Alpha(0.26))
											}
										})
									} else {
										txt := ui.Text(c, strings.Join(field.Values, ", ")).FontSize(fs).TextColor(t.Text).Grow(1)
										if strings.EqualFold(field.Key, "title") {
											txt.Bold()
										}
									}
								})
								if row.Clicked() {
									focusYAML()
								}
							}
						})
					}
				})
			})
		},
	}
}
