// Package palette 实现 VS Code 风格的顶部悬浮 Quick Pick 命令与配置面板（Ctrl+Shift+P）。
//
// 交互特征（完全对齐 VS Code Quick Input）：
//   - 顶部居中悬浮单列紧凑列表，采用 ">" 提示符；
//   - 支持关键字模糊检索、↑/↓ 键盘选择（自动平滑滚动跟随可见视口）、Enter 执行或钻入二级选项、Esc 返回上级或关闭；
//   - 字体大小随用户配置的 UIFontSize 实时联动。
package palette

import (
	"fmt"
	"strings"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
)

// Item 表示 Quick Pick 列表中的一条配置项或快捷命令。
type Item struct {
	ID        string
	Category  string
	Title     string
	Desc      string
	ValueText   string // 右侧当前值标签（如 "浅色"、"15 px"、"已开启"）
	Shortcut    string // 右侧快捷键徽章（如 "Ctrl+Shift+L"）
	Keywords    string
	PreviewFont string      // 非空时用该字体渲染标题并展示行内/底部实时字体样例预览
	SubStep     func() Step // 非空时按 Enter 钻入二级选项列表
	Run         func() bool // 返回 true 保持面板打开并刷新列表，false 执行后关闭面板
}

// Step 表示 Quick Pick 钻取栈中的一层。
type Step struct {
	Title       string
	Placeholder string
	Items       func() []Item
}

// Matches 判断条目是否匹配搜索词（支持中英文空格分词匹配）。
func (it Item) Matches(query string) bool {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return true
	}
	hay := strings.ToLower(strings.Join([]string{
		it.ID, it.Category, it.Title, it.Desc, it.ValueText, it.Shortcut, it.Keywords,
	}, " "))
	for _, tok := range strings.Fields(q) {
		if !strings.Contains(hay, tok) {
			return false
		}
	}
	return true
}

// State 保存 VS Code Quick Pick 面板状态、滚动状态与多级钻取栈。
type State struct {
	Open          bool
	GlassEffect   bool
	Query         string
	Selected      int
	Stack         []Step
	Scroll        ui.ScrollState
	lastQuery     string
	scrollPending bool
	lastDepth     int
	drillDir      float32
}

// New 创建新的 Quick Pick 面板状态。
func New() *State {
	return &State{}
}

// Toggle 切换面板开关（Ctrl+Shift+P）。
func (s *State) Toggle() {
	if s.Open {
		s.Close()
		return
	}
	s.OpenRoot()
}

// OpenRoot 打开顶层配置与命令列表。
func (s *State) OpenRoot() {
	s.Open = true
	s.Stack = nil
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.Scroll.Y = 0
	s.scrollPending = false
}

// OpenStep 直接打开指定的二级列表（例如点击底栏健康徽章直达模块健康列表）。
func (s *State) OpenStep(step Step) {
	s.Open = true
	s.Stack = []Step{step}
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.Scroll.Y = 0
	s.scrollPending = false
}

// Close 关闭面板并清空钻取栈。
func (s *State) Close() {
	s.Open = false
	s.Stack = nil
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.scrollPending = false
}

// Push 钻入二级配置选项。
func (s *State) Push(step Step) {
	s.Stack = append(s.Stack, step)
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.Scroll.Y = 0
	s.scrollPending = false
}

// Pop 返回上一级；若已在顶层则关闭面板。
func (s *State) Pop() {
	if len(s.Stack) == 0 {
		s.Close()
		return
	}
	s.Stack = s.Stack[:len(s.Stack)-1]
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.Scroll.Y = 0
	s.scrollPending = false
}

// View 渲染 VS Code 风格顶部悬浮 Quick Pick 弹窗。
func (s *State) View(c *ui.Context, rootItems func() []Item) {
	if !s.Open {
		s.lastDepth = 0
		s.drillDir = 1
		return
	}
	depth := len(s.Stack)
	if depth > s.lastDepth {
		s.drillDir = 1
	} else if depth < s.lastDepth {
		s.drillDir = -1
	}
	if s.drillDir == 0 {
		s.drillDir = 1
	}
	s.lastDepth = depth
	dir := s.drillDir

	t := c.Theme()
	uiSize := t.FontSize
	if uiSize < 11 {
		uiSize = 12
	}

	shadowColor := ui.RGBA(15, 23, 42, 0.18)
	if t.Dark {
		shadowColor = ui.RGBA(0, 0, 0, 0.55)
	}

	_, dismissed := uianim.Dialog(c, "palette-dialog", &s.Open, ui.Transparent, uianim.BackdropFast(), uianim.ModalDropDown(), func(modal, panel ui.Element) {
		// 面板内支持再次按 Ctrl+Shift+P 直接关闭（使用 OverlayShortcut 避免与外部快捷键冲突）
		if panel.OverlayShortcut(ui.Cmd|ui.Shift, ui.KeyP) || (ui.Cmd != ui.Ctrl && panel.OverlayShortcut(ui.Ctrl|ui.Shift, ui.KeyP)) {
			s.Close()
			return
		}

		// VS Code 风格 + 灵动大圆弧悬浮面板（支持液态玻璃材质）
		modal.Justify(ui.Start).AlignItems(ui.Center).Padding(18, 16, 0, 16).TransformOrigin(0.5, 0.12)
		panel.Width(610).MaxHeight(468).Clip()
		if s.GlassEffect {
			liquidglass.ApplyInteractive(c, "palette-dialog", panel, t, liquidglass.KindStrong, 18)
		} else {
			panel.Radius(14).Background(t.Background).Border(1, t.Border).Shadow(0, 18, 44, 0, shadowColor)
		}

		inSub := len(s.Stack) > 0
		var allItems []Item
		placeholder := i18n.T("输入配置项或命令（如：语言、字体、UI字号、主题、右键、行高、健康）…", "Type a setting or command (e.g. language, font, theme, line height, health)…")
		stepTitle := ""
		if inSub {
			top := s.Stack[len(s.Stack)-1]
			stepTitle = top.Title
			if top.Placeholder != "" {
				placeholder = top.Placeholder
			} else {
				placeholder = i18n.Tf("搜索或选择「%s」…", "Search or select \"%s\"…", top.Title)
			}
			if top.Items != nil {
				allItems = top.Items()
			}
		} else if rootItems != nil {
			allItems = rootItems()
		}

		if s.Query != s.lastQuery {
			s.Selected = 0
			s.Scroll.Y = 0
			s.scrollPending = true
			s.lastQuery = s.Query
		}

		filtered := make([]Item, 0, len(allItems))
		for _, it := range allItems {
			if it.Matches(s.Query) {
				filtered = append(filtered, it)
			}
		}
		if len(filtered) == 0 {
			s.Selected = 0
		} else if s.Selected >= len(filtered) {
			s.Selected = 0
		} else if s.Selected < 0 {
			s.Selected = len(filtered) - 1
		}

		// 键盘导航 ↑ / ↓ / PageDown / PageUp，触发自动滚入可视区
		if len(filtered) > 0 {
			if c.Shortcut(0, ui.KeyDown) {
				s.Selected = (s.Selected + 1) % len(filtered)
				s.scrollPending = true
			}
			if c.Shortcut(0, ui.KeyUp) {
				s.Selected = (s.Selected - 1 + len(filtered)) % len(filtered)
				s.scrollPending = true
			}
			if c.Shortcut(0, ui.KeyPageDown) {
				s.Selected += 8
				if s.Selected >= len(filtered) {
					s.Selected = len(filtered) - 1
				}
				s.scrollPending = true
			}
			if c.Shortcut(0, ui.KeyPageUp) {
				s.Selected -= 8
				if s.Selected < 0 {
					s.Selected = 0
				}
				s.scrollPending = true
			}
		}

		// 1. 顶部搜索输入框
		inpBorder := t.Border
		if s.GlassEffect {
			inpBorder = liquidglass.HairlineBorder(t.Dark)
		}
		ui.Row(c).FillWidth().Padding(8, 10).Gap(6).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(inpBorder).Children(func() {
			if inSub {
				backBtn := ui.Button(c.Key("qp-back"), "").Padding(3, 5).Background(ui.Transparent).
					Border(0, ui.Transparent).TextColor(t.TextMuted).Children(func() {
					ui.Icon(c, icons.Back).FontSize(uiSize + 1)
				})
				if backBtn.Clicked() {
					s.Pop()
					return
				}
			} else {
				ui.Text(c, ">").FontSize(uiSize + 2).Bold().TextColor(t.Accent).Padding(0, 2)
			}

			inp := ui.TextInput(c.Key("qp-input"), &s.Query).
				Placeholder(placeholder).FontSize(uiSize + 1).Grow(1).AutoFocus()
			if s.GlassEffect {
				liquidglass.ApplyGlassInput(inp, t.Dark, 8)
			}
			if inp.Submitted() && len(filtered) > 0 {
				s.activate(filtered[s.Selected])
				return
			}

			if inSub && stepTitle != "" {
				ui.Text(c, stepTitle).FontSize(uiSize - 1).TextColor(t.Accent).
					Padding(2, 7).Radius(4).Background(t.Accent.Alpha(0.12))
			}
		})

		// 2. 单列紧凑候选列表（带 TrackScroll + ScrollIntoView 键盘自动跟随）
		shouldScroll := s.scrollPending
		s.scrollPending = false

		hoveredPreviewFont := ""
		ui.Scroll(c.Key("qp-scroll")).TrackScroll(&s.Scroll).MaxHeight(352).FillWidth().Padding(4).Children(func() {
			if len(filtered) == 0 {
				ui.Column(c).FillWidth().Padding(24).Center().Children(func() {
					ui.Text(c, i18n.T("没有匹配的配置项或命令", "No matching settings or commands")).FontSize(uiSize).TextColor(t.TextMuted)
				})
				return
			}
			ui.Column(c.Key(fmt.Sprintf("qp-level-%d", depth))).FillWidth().Gap(1).
				Transition(ui.ElementTransition{
					Animation: &uianim.TabSpring,
					Colors:    true,
					Enter:     &ui.Motion{X: 16 * dir, Opacity: 0},
				}).Children(func() {
				for i, it := range filtered {
					active := i == s.Selected
					row := ui.Row(c.Key(fmt.Sprintf("qp-row-%d-%d-%s", len(s.Stack), i, it.ID))).
						FillWidth().Padding(7, 11).Gap(8).AlignItems(ui.Center).Radius(8)
					rowHovered := row.Hovered()
					if rowHovered && it.PreviewFont != "" {
						hoveredPreviewFont = it.PreviewFont
					}
					if active {
						if t.Dark {
							row.Background(t.Accent.Alpha(0.20))
						} else {
							row.Background(t.Accent.Alpha(0.13))
						}
					} else if rowHovered {
						row.Background(t.Border.Alpha(0.28))
					}
					row.Children(func() {
						titleColor := t.Text
						subColor := t.TextMuted
						if active {
							// 左侧 2px 强调色定位条，与任意暗/亮主题自然融合
							ui.Box(c).Width(2).Height(15).Radius(1).Background(t.Accent).Shrink(0)
							if t.Dark {
								titleColor = t.Text
								subColor = t.Text.Alpha(0.75)
							} else {
								titleColor = t.Accent
								subColor = t.Accent.Alpha(0.78)
							}
						}

						if it.Category != "" {
							ui.Text(c, it.Category+":").FontSize(uiSize - 0.5).TextColor(subColor)
						}
						if spans := buildMatchHighlightSpans(it.Title, s.Query, titleColor, t.Accent, t.Accent.Alpha(0.20)); len(spans) > 0 {
							rt := ui.RichText(c, spans...).FontSize(uiSize + 0.5).Bold().SingleLine()
							if it.PreviewFont != "" {
								rt.Font(it.PreviewFont)
							}
						} else {
							tt := ui.Text(c, it.Title).FontSize(uiSize + 0.5).Bold().TextColor(titleColor).SingleLine()
							if it.PreviewFont != "" {
								tt.Font(it.PreviewFont)
							}
						}
						if it.Desc != "" {
							ui.Text(c, it.Desc).FontSize(uiSize - 0.5).TextColor(subColor).SingleLine().Grow(1)
						} else {
							ui.Box(c).Grow(1)
						}
						if it.PreviewFont != "" {
							ui.Text(c, i18n.T("汉文字 Aa 123", "Sample Aa 123")).Font(it.PreviewFont).FontSize(uiSize).TextColor(subColor).SingleLine().Shrink(0)
						}

						if it.ValueText != "" {
							bg := t.Surface
							if active && t.Dark {
								bg = t.Accent.Alpha(0.18)
							}
							ui.Text(c, it.ValueText).FontSize(uiSize - 1).TextColor(subColor).
								Padding(1, 6).Radius(3).Background(bg)
						}
						if it.Shortcut != "" {
							bg := t.Surface
							if active && t.Dark {
								bg = t.Accent.Alpha(0.18)
							}
							ui.Text(c, it.Shortcut).FontSize(uiSize - 1.5).TextColor(subColor).
								Padding(1, 5).Radius(3).Background(bg).Border(1, t.Border.Alpha(0.8))
						}
					})
					if active && shouldScroll {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
					}
					if row.Clicked() {
						s.activate(it)
					}
				}
			})
		})

		// 2.5 若当前候选为字体列表，实时在底部展示当前选中/悬停字体的演示样例
		livePreviewFont := hoveredPreviewFont
		if livePreviewFont == "" && s.Selected >= 0 && s.Selected < len(filtered) {
			livePreviewFont = filtered[s.Selected].PreviewFont
		}
		if livePreviewFont != "" {
			ui.Column(c.Key("qp-font-preview")).FillWidth().Padding(8, 12).Gap(3).
				Background(t.Background).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, i18n.T("实时字体演示", "Live Font Preview")).FontSize(uiSize - 1.5).Bold().TextColor(t.Accent)
					ui.Text(c, livePreviewFont).FontSize(uiSize - 1.5).TextColor(t.TextMuted).SingleLine()
				})
				ui.Text(c, i18n.T("春风得意马蹄疾，一日看尽长安花 · The quick brown fox 0123456789", "The quick brown fox jumps over the lazy dog · 0123456789")).
					Font(livePreviewFont).FontSize(uiSize + 2.5).TextColor(t.Text).SingleLine()
			})
		}

		// 3. 极简底部快捷键提示条
		tip := i18n.T("↑↓ 选择 · Enter 应用/进入 · Esc 关闭", "↑↓ Select · Enter Apply · Esc Close")
		if inSub {
			tip = i18n.T("↑↓ 选择 · Enter 确认 · Esc 返回上级", "↑↓ Select · Enter Confirm · Esc Back")
		}
		ui.Row(c).FillWidth().Padding(5, 11).AlignItems(ui.Center).
			Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			ui.Text(c, tip).FontSize(uiSize - 1).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, i18n.Tf("%d 项", "%d items", len(filtered))).FontSize(uiSize - 1).TextColor(t.TextMuted)
		})
	})

	// 在二级菜单里按 Escape 优先返回上一级，而不是直接关闭整个面板
	if dismissed && len(s.Stack) > 0 {
		s.Open = true
		s.Pop()
	}
}

func (s *State) activate(it Item) {
	if it.SubStep != nil {
		s.Push(it.SubStep())
		return
	}
	if it.Run != nil {
		keepOpen := it.Run()
		if keepOpen {
			return
		}
	}
	s.Close()
}

// buildMatchHighlightSpans 将标题中命中搜索分词的字符片段以强调色高亮渲染（支持中英文与空格分词）。
func buildMatchHighlightSpans(title, query string, baseColor, hlColor, hlBg ui.Color) []ui.Span {
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(tokens) == 0 || title == "" {
		return nil
	}
	runes := []rune(title)
	lowerRunes := []rune(strings.ToLower(title))
	if len(runes) != len(lowerRunes) {
		return nil
	}
	matched := make([]bool, len(runes))
	anyHit := false
	for _, tok := range tokens {
		tokRunes := []rune(tok)
		if len(tokRunes) == 0 || len(tokRunes) > len(lowerRunes) {
			continue
		}
		for i := 0; i <= len(lowerRunes)-len(tokRunes); i++ {
			ok := true
			for j := 0; j < len(tokRunes); j++ {
				if lowerRunes[i+j] != tokRunes[j] {
					ok = false
					break
				}
			}
			if ok {
				for j := 0; j < len(tokRunes); j++ {
					matched[i+j] = true
				}
				anyHit = true
			}
		}
	}
	if !anyHit {
		return nil
	}
	var spans []ui.Span
	start := 0
	for i := 1; i <= len(runes); i++ {
		if i == len(runes) || matched[i] != matched[start] {
			seg := string(runes[start:i])
			if matched[start] {
				spans = append(spans, ui.Span{
					Text:       seg,
					Color:      hlColor,
					Background: hlBg,
					Weight:     700,
					Radius:     2,
				})
			} else {
				spans = append(spans, ui.Span{
					Text:  seg,
					Color: baseColor,
				})
			}
			start = i
		}
	}
	return spans
}
