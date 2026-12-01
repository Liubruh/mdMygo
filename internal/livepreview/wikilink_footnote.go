package livepreview

import (
	"regexp"
	"strings"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type wikiLinkMatch struct {
	start     int
	end       int
	openEnd   int
	tailStart int
	target    string
	display   string
}

// findWikiLinks 扫描单行内的双向链接 [[Target]]、[[Target|Alias]]、[[Target#Heading|Alias]]（忽略 ![[...]] 嵌入与转义）。
func findWikiLinks(line string) []wikiLinkMatch {
	var out []wikiLinkMatch
	n := len(line)
	for i := 0; i+3 < n; {
		if line[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if line[i] != '[' || line[i+1] != '[' {
			i++
			continue
		}
		if i > 0 && line[i-1] == '!' {
			i += 2
			continue
		}
		closeIdx := strings.Index(line[i+2:], "]]")
		if closeIdx <= 0 {
			i += 2
			continue
		}
		closePos := i + 2 + closeIdx
		inner := line[i+2 : closePos]
		if strings.ContainsAny(inner, "\r\n[]") || strings.TrimSpace(inner) == "" {
			i = closePos + 2
			continue
		}
		openEnd := i + 2
		target := strings.TrimSpace(inner)
		display := target
		if pipe := strings.IndexByte(inner, '|'); pipe >= 0 {
			target = strings.TrimSpace(inner[:pipe])
			alias := strings.TrimSpace(inner[pipe+1:])
			if alias != "" {
				display = alias
				openEnd = i + 2 + pipe + 1
			}
		}
		if target != "" {
			out = append(out, wikiLinkMatch{
				start:     i,
				end:       closePos + 2,
				openEnd:   openEnd,
				tailStart: closePos,
				target:    target,
				display:   display,
			})
		}
		i = closePos + 2
	}
	return out
}

func wikiLinkChip(start, end int, target string, onOpenLink func(string)) editor.Replacement {
	tip := i18n.T("打开双向链接：", "Open WikiLink: ") + target
	return editor.Replacement{
		Start:       start,
		End:         end,
		Interactive: true,
		Label:       tip,
		Width:       18,
		Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
			t := c.Theme()
			e.Center().Children(func() {
				btn := ui.Button(c, "").KeepFocus().Label(tip).Size(16, 16).Padding(0).Radius(4).Center().
					Cursor(ui.CursorPointer).Border(0, ui.Transparent).Background(t.Accent.Alpha(0.10)).
					TextColor(t.Accent)
				if btn.Hovered() {
					btn.Background(t.Accent.Alpha(0.22))
				}
				btn.Children(func() {
					ui.Icon(c, icons.Link).FontSize(10.5)
				})
				if btn.Clicked() && onOpenLink != nil {
					onOpenLink("wikilink:" + target)
				}
			})
		},
	}
}

type footnoteDef struct {
	id   string
	line int
	text string
}

type footnoteRefMatch struct {
	start int
	end   int
	id    string
}

var (
	reFootnoteDefLine = regexp.MustCompile(`^\[\^([^\]\s]+)\]:\s*(.*)$`)
	reFootnoteRef     = regexp.MustCompile(`\[\^([^\]\s]+)\]`)
)

// scanFootnoteDefs 预扫描整篇文档的脚注定义 `[^id]: 注文内容`（支持缩进续行）。
func scanFootnoteDefs(b *editor.Buffer) map[string]footnoteDef {
	if b == nil {
		return nil
	}
	var defs map[string]footnoteDef
	n := b.LineCount()
	for i := 0; i < n; i++ {
		raw := strings.TrimRight(b.Line(i), "\r")
		sub := reFootnoteDefLine.FindStringSubmatch(raw)
		if sub == nil {
			continue
		}
		id := sub[1]
		var sb strings.Builder
		sb.WriteString(strings.TrimSpace(sub[2]))
		for j := i + 1; j < n; j++ {
			nextRaw := strings.TrimRight(b.Line(j), "\r")
			if strings.HasPrefix(nextRaw, "  ") || strings.HasPrefix(nextRaw, "\t") {
				t := strings.TrimSpace(nextRaw)
				if t != "" {
					if sb.Len() > 0 {
						sb.WriteByte(' ')
					}
					sb.WriteString(t)
				}
			} else {
				break
			}
		}
		if defs == nil {
			defs = make(map[string]footnoteDef, 8)
		}
		defs[id] = footnoteDef{
			id:   id,
			line: i,
			text: sb.String(),
		}
	}
	return defs
}

// findFootnoteRefs 扫描单行内的脚注引用 `[^1]`（自动排除行首定义 `[^1]:`）。
func findFootnoteRefs(line string) []footnoteRefMatch {
	if reFootnoteDefLine.MatchString(line) {
		return nil
	}
	locs := reFootnoteRef.FindAllStringSubmatchIndex(line, -1)
	if len(locs) == 0 {
		return nil
	}
	out := make([]footnoteRefMatch, 0, len(locs))
	for _, loc := range locs {
		if len(loc) < 4 {
			continue
		}
		// 若紧跟 ':' 则是脚注定义而非引用
		if loc[1] < len(line) && line[loc[1]] == ':' {
			continue
		}
		if loc[0] > 0 && line[loc[0]-1] == '\\' {
			continue
		}
		out = append(out, footnoteRefMatch{
			start: loc[0],
			end:   loc[1],
			id:    line[loc[2]:loc[3]],
		})
	}
	return out
}

func footnoteBadge(start, end int, id string, def footnoteDef, hasDef bool, refLine int, uiState *InteractiveState) editor.Replacement {
	labelText := id
	tip := i18n.Tf("脚注 [%s]（未找到定义）", "Footnote [%s] (definition not found)", id)
	if hasDef {
		if def.text != "" {
			tip = i18n.Tf("脚注 [%s]：%s（点击查看完整注文）", "Footnote [%s]: %s (click to preview)", id, def.text)
		} else {
			tip = i18n.Tf("脚注 [%s]（点击跳转定义）", "Footnote [%s] (click to jump to definition)", id)
		}
	}
	w := float32(len([]rune(labelText))*7 + 12)
	if w < 18 {
		w = 18
	}
	if w > 54 {
		w = 54
	}
	return editor.Replacement{
		Start:       start,
		End:         end,
		Interactive: true,
		Label:       tip,
		Width:       w,
		Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
			t := c.Theme()
			accent := t.Accent
			if !hasDef {
				accent = t.TextMuted
			}
			e.AlignItems(ui.Start).Justify(ui.Center).Children(func() {
				btn := ui.Button(c, labelText).KeepFocus().Label(tip).
					FontSize(10).Bold().Padding(0.5, 4).Radius(999).
					Cursor(ui.CursorPointer).
					Border(0.8, accent.Alpha(0.35)).
					Background(accent.Alpha(0.12)).
					TextColor(accent)
				if btn.Hovered() {
					btn.Background(accent.Alpha(0.24))
				}
				if btn.Clicked() && uiState != nil {
					if uiState.FootnotePopupOpen && uiState.FootnotePopupID == id && uiState.FootnotePopupRefLine == refLine {
						uiState.FootnotePopupOpen = false
					} else {
						uiState.FootnotePopupOpen = true
						uiState.FootnotePopupID = id
						uiState.FootnotePopupRefLine = refLine
						if hasDef {
							uiState.FootnotePopupText = def.text
							uiState.FootnotePopupDefLine = def.line
						} else {
							uiState.FootnotePopupText = ""
							uiState.FootnotePopupDefLine = -1
						}
					}
					uiState.Rev++
				}
			})
		},
	}
}
