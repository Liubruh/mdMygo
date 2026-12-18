// Package palette implements the centered command palette (Ctrl+Shift+P)
// and shared BoardUI-styled modal launcher primitives.
package palette

import (
	"fmt"
	"strings"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo/ui"
)

// Item represents an action, setting, or drill-down entry inside the command palette.
type Item struct {
	ID          string
	Category    string
	Icon        *ui.SVG
	Title       string
	Desc        string
	ValueText   string
	Shortcut    string
	Keywords    string
	PreviewFont string
	SubStep     func() Step
	Run         func() bool
}

// Step represents a nested drill-down level in the command palette stack.
type Step struct {
	Title       string
	Placeholder string
	Items       func() []Item
}

type itemSection struct {
	Title string
	Items []Item
}

type paletteHighlightMatch struct {
	depth int
}

// Matches reports whether the item matches all whitespace-separated query tokens.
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

func groupFilteredItems(items []Item) ([]itemSection, []Item) {
	if len(items) == 0 {
		return nil, nil
	}
	sections := make([]itemSection, 0, 8)
	catIdx := make(map[string]int, 8)
	for _, it := range items {
		idx, ok := catIdx[it.Category]
		if !ok {
			idx = len(sections)
			catIdx[it.Category] = idx
			sections = append(sections, itemSection{Title: it.Category})
		}
		sections[idx].Items = append(sections[idx].Items, it)
	}
	flat := make([]Item, 0, len(items))
	for _, sec := range sections {
		flat = append(flat, sec.Items...)
	}
	return sections, flat
}

// State holds the command palette open state, query, selection, scroll, and drill-down stack.
type State struct {
	Open          bool
	GlassEffect   bool
	Query         string
	Selected      int
	Stack         []Step
	Scroll        ui.ScrollState
	lastQuery     string
	scrollPending bool
	focusInput    bool
	lastDepth     int
	drillDir      float32
}

// New returns a new command palette State.
func New() *State {
	return &State{}
}

// Toggle opens the root palette or closes it when already open.
func (s *State) Toggle() {
	if s.Open {
		s.Close()
		return
	}
	s.OpenRoot()
}

// OpenRoot opens the command palette at the root command list.
func (s *State) OpenRoot() {
	s.Open = true
	s.Stack = nil
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.Scroll.Y = 0
	s.scrollPending = false
	s.focusInput = true
}

// OpenStep opens the command palette directly at the specified sub-step.
func (s *State) OpenStep(step Step) {
	s.Open = true
	s.Stack = []Step{step}
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.Scroll.Y = 0
	s.scrollPending = false
	s.focusInput = true
}

// Close closes the command palette and clears its query and navigation stack.
func (s *State) Close() {
	s.Open = false
	s.Stack = nil
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.scrollPending = false
	s.focusInput = false
}

// Push pushes a drill-down Step onto the palette navigation stack.
func (s *State) Push(step Step) {
	s.Stack = append(s.Stack, step)
	s.Query = ""
	s.lastQuery = ""
	s.Selected = 0
	s.Scroll.Y = 0
	s.scrollPending = false
	s.focusInput = true
}

// Pop returns to the previous palette level, or closes the palette when at root.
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
	s.focusInput = true
}

// View renders the command palette dialog using the shared BoardUI shell.
func (s *State) View(c *ui.Context, rootItems func() []Item) {
	if !s.Open {
		s.lastDepth = 0
		s.drillDir = 0
		return
	}
	depth := len(s.Stack)
	if depth > s.lastDepth {
		s.drillDir = 1
	} else if depth < s.lastDepth {
		s.drillDir = -1
	} else if depth == 0 && s.lastDepth == 0 {
		s.drillDir = 0
	}
	s.lastDepth = depth
	dir := s.drillDir

	type viewSnapshot struct {
		inSub       bool
		stepTitle   string
		placeholder string
		sections    []itemSection
		flat        []Item
	}

	compute := func() viewSnapshot {
		inSub := len(s.Stack) > 0
		var allItems []Item
		placeholder := i18n.T("输入命令或搜索设置（如：主题、字体、导出、语言）…", "Type a command or search settings…")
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
		sections, flat := groupFilteredItems(filtered)
		if len(flat) == 0 {
			s.Selected = 0
		} else if s.Selected >= len(flat) || s.Selected < 0 {
			s.Selected = 0
		}
		return viewSnapshot{
			inSub:       inSub,
			stepTitle:   stepTitle,
			placeholder: placeholder,
			sections:    sections,
			flat:        flat,
		}
	}

	snap := compute()
	t := c.Theme()
	fs := uiFontSize(t)
	hoveredPreviewFont := ""

	var headerLeft func()
	if snap.inSub {
		headerLeft = func() {
			backBtn := ui.Button(c.Key("qp-back"), "").KeepFocus().
				Label(i18n.T("返回上一级", "Back")).
				Size(24, 24).Padding(0).Radius(6).Center().
				Background(ui.Transparent).Border(0, ui.Transparent).TextColor(t.TextMuted).
				Children(func() {
					ui.Icon(c, icons.Back).FontSize(fs + 1)
				})
			if backBtn.Hovered() {
				backBtn.Background(RowHoverColor(t, s.GlassEffect)).TextColor(t.Text)
			}
			if backBtn.Clicked() {
				s.Pop()
				if s.Open {
					snap = compute()
				}
				c.AnimationFrame()
			}
		}
	}

	var headerRight func()
	if snap.inSub && snap.stepTitle != "" {
		headerRight = func() {
			ui.Text(c, snap.stepTitle).FontSize(max(9.5, fs-1.5)).Bold().TextColor(t.Accent).
				Padding(2, 8).Radius(999).Background(t.Accent.Alpha(0.11)).SingleLine().Shrink(0)
		}
	}

	hints := []KeyHint{
		{Keys: []KeyCap{{Icon: icons.ArrowUp}, {Icon: icons.ArrowDown}}, Label: i18n.T("导航", "Navigate")},
		{Keys: []KeyCap{{Icon: icons.CornerDownLeft}}, Label: i18n.T("应用", "Apply")},
		{Keys: []KeyCap{{Text: "Esc"}}, Label: i18n.T("关闭", "Close")},
	}
	if snap.inSub {
		hints[1].Label = i18n.T("确认", "Confirm")
		hints[2].Label = i18n.T("返回", "Back")
	}

	dismissed := RenderShell(c, ShellOptions{
		Key:           "palette-dialog",
		Open:          &s.Open,
		GlassEffect:   s.GlassEffect,
		Width:         560,
		MaxHeight:     500,
		ListMaxHeight: 356,
		Query:         &s.Query,
		Placeholder:   snap.placeholder,
		FocusInput:    &s.focusInput,
		Scroll:        &s.Scroll,
		HeaderLeft:    headerLeft,
		HeaderRight:   headerRight,
		Hints:         hints,
		FooterRight:   i18n.Tf("%d 项", "%d items", len(snap.flat)),
		OnKey: func(panel ui.Element) bool {
			if panel.OverlayShortcut(ui.Cmd|ui.Shift, ui.KeyP) || (ui.Cmd != ui.Ctrl && panel.OverlayShortcut(ui.Ctrl|ui.Shift, ui.KeyP)) {
				s.Close()
				return true
			}
			HandleListKeys(c, len(snap.flat), &s.Selected, &s.scrollPending)
			return false
		},
		OnQueryChanged: func() {
			snap = compute()
			c.AnimationFrame()
		},
		OnQueryCleared: func() {
			s.Selected = 0
			s.Scroll.Y = 0
			s.scrollPending = true
			snap = compute()
			c.AnimationFrame()
		},
		OnSubmit: func() {
			snap = compute()
			if len(snap.flat) > 0 && s.Selected >= 0 && s.Selected < len(snap.flat) {
				s.activate(snap.flat[s.Selected])
				if s.Open {
					snap = compute()
				}
				c.AnimationFrame()
			}
		},
		RenderBody: func() {
			if len(snap.flat) == 0 {
				RenderEmptyState(c, i18n.T("没有匹配的配置项或命令", "No matching settings or commands"), "", fs)
				return
			}

			shouldScroll := s.scrollPending
			s.scrollPending = false
			depthNow := len(s.Stack)

			levelCol := ui.Column(c.Key(fmt.Sprintf("qp-level-%d", depthNow))).FillWidth().Gap(2)
			if dir != 0 {
				levelCol.Transition(ui.ElementTransition{
					Animation: &uianim.TabSpring,
					Colors:    true,
					Enter:     &ui.Motion{X: 16 * dir, Opacity: 0},
				})
			}

			levelCol.Children(func() {
				flatIdx := 0
				for si, sec := range snap.sections {
					if sec.Title != "" {
						RenderSectionHeader(c, sec.Title, fs, si == 0)
					}
					for _, item := range sec.Items {
						it := item
						idx := flatIdx
						flatIdx++
						active := idx == s.Selected
						rowKey := fmt.Sprintf("qp-row-%d-%d-%s", depthNow, idx, it.ID)
						hovered, clicked := RenderSelectableRow(c, RowOptions{
							Key:           rowKey,
							MatchKey:      paletteHighlightMatch{depth: depthNow},
							Active:        active,
							GlassEffect:   s.GlassEffect,
							ScrollPending: shouldScroll,
						}, func() {
							if it.Icon != nil {
								iconCol := t.TextMuted
								if active {
									iconCol = t.Text
								}
								ui.Icon(c, it.Icon).FontSize(fs + 1.5).TextColor(iconCol).Shrink(0)
							}

							titleCol := t.Text
							if spans := BuildMatchHighlightSpans(it.Title, s.Query, titleCol, t.Accent, t.Accent.Alpha(0.18)); len(spans) > 0 {
								rt := ui.RichText(c, spans...).FontSize(fs + 0.3).Bold().SingleLine()
								if it.PreviewFont != "" {
									rt.Font(it.PreviewFont)
								}
							} else {
								tt := ui.Text(c, it.Title).FontSize(fs + 0.3).Bold().TextColor(titleCol).SingleLine()
								if it.PreviewFont != "" {
									tt.Font(it.PreviewFont)
								}
							}

							if it.Desc != "" {
								ui.Text(c, it.Desc).FontSize(max(10, fs-1)).TextColor(t.TextMuted.Alpha(0.85)).SingleLine().Grow(1)
							} else {
								ui.Box(c).Grow(1)
							}

							if it.PreviewFont != "" {
								ui.Text(c, i18n.T("汉文字 Aa 123", "Sample Aa 123")).Font(it.PreviewFont).FontSize(fs).TextColor(t.TextMuted).SingleLine().Shrink(0)
							}

							if it.ValueText != "" {
								vBg, _ := SubtlePillColors(t, s.GlassEffect)
								ui.Text(c, it.ValueText).FontSize(max(9.5, fs-1.5)).TextColor(t.TextMuted).
									Padding(1.5, 7).Radius(999).Background(vBg).SingleLine().Shrink(0)
							}

							if it.Shortcut != "" {
								RenderKbd(c, it.Shortcut, fs, s.GlassEffect)
							} else if it.SubStep != nil && it.ValueText == "" {
								ui.Icon(c, icons.ChevronRight).FontSize(max(10, fs-1)).TextColor(t.TextMuted.Alpha(0.75)).Shrink(0)
							}
						})
						if hovered && it.PreviewFont != "" {
							hoveredPreviewFont = it.PreviewFont
						}
						if clicked {
							s.activate(it)
							c.AnimationFrame()
							return
						}
					}
				}
			})
		},
		BelowList: func() {
			liveFont := hoveredPreviewFont
			if liveFont == "" && s.Selected >= 0 && s.Selected < len(snap.flat) {
				liveFont = snap.flat[s.Selected].PreviewFont
			}
			if liveFont == "" {
				return
			}
			fontBar := ui.Column(c.Key("qp-font-preview")).FillWidth().Padding(8, 12).Gap(3).
				BorderWidth(1, 0, 0, 0).BorderColor(SeparatorColor(t, s.GlassEffect))
			if !s.GlassEffect {
				fontBar.Background(t.Surface.Alpha(0.65))
			}
			fontBar.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, i18n.T("实时字体演示", "Live Font Preview")).FontSize(max(9.5, fs-1.5)).Bold().TextColor(t.Accent)
					ui.Text(c, liveFont).FontSize(max(9.5, fs-1.5)).TextColor(t.TextMuted).SingleLine()
				})
				ui.Text(c, i18n.T("春风得意马蹄疾，一日看尽长安花 · The quick brown fox 0123456789", "The quick brown fox jumps over the lazy dog · 0123456789")).
					Font(liveFont).FontSize(fs + 2.5).TextColor(t.Text).SingleLine()
			})
		},
	})

	// Escape pops back one level inside sub-steps instead of closing the whole palette.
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

// BuildMatchHighlightSpans splits title into rich text spans highlighting case-insensitive
// matches for each whitespace-separated token in query.
func BuildMatchHighlightSpans(title, query string, baseColor, hlColor, hlBg ui.Color) []ui.Span {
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
