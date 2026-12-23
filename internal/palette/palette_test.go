package palette

import (
	"fmt"
	"testing"

	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"

	"github.com/egoist/mygo/ui"
)

func TestQuickPickDrillDownAndRun(t *testing.T) {
	p := New()
	p.OpenRoot()

	chosenTheme := "light"
	items := func() []Item {
		return []Item{
			{
				ID:        "theme",
				Category:  "配置",
				Title:     "界面主题",
				ValueText: chosenTheme,
				SubStep: func() Step {
					return Step{
						Title: "界面主题",
						Items: func() []Item {
							return []Item{
								{ID: "light", Title: "浅色（Typora 纸感）", Run: func() bool { chosenTheme = "light"; return false }},
								{ID: "dark", Title: "深色（Night 护眼）", Run: func() bool { chosenTheme = "dark"; return false }},
							}
						},
					}
				},
			},
		}
	}

	tester := ui.NewTester(func(c *ui.Context) {
		p.View(c, items)
	}, 900, 620)
	tester.Frame()

	if !tester.HasText("界面主题") {
		t.Fatalf("expected root item 界面主题")
	}

	if err := tester.Click("界面主题"); err != nil {
		t.Fatalf("click root item failed: %v", err)
	}
	if len(p.Stack) != 1 || !tester.HasText("深色（Night 护眼）") {
		t.Fatalf("expected drill-down into theme sub-step")
	}

	// Escape inside a sub-step pops back to root without closing the palette.
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if !p.Open || len(p.Stack) != 0 {
		t.Fatalf("expected Escape in sub-step to pop back to root, open=%v depth=%d", p.Open, len(p.Stack))
	}

	if err := tester.Click("界面主题"); err != nil {
		t.Fatalf("re-enter sub-step failed: %v", err)
	}
	if backBtn, ok := tester.AccessByRole(ui.RoleButton, "返回上一级"); !ok {
		t.Fatalf("expected back button in sub-step")
	} else {
		tester.ClickAt(backBtn.Bounds.X+backBtn.Bounds.W/2, backBtn.Bounds.Y+backBtn.Bounds.H/2)
		tester.Frame()
		if !p.Open || len(p.Stack) != 0 {
			t.Fatalf("expected back button to pop back to root, open=%v depth=%d", p.Open, len(p.Stack))
		}
	}

	if err := tester.Click("界面主题"); err != nil {
		t.Fatalf("click root item failed: %v", err)
	}
	if err := tester.Click("深色（Night 护眼）"); err != nil {
		t.Fatalf("click dark option failed: %v", err)
	}
	if chosenTheme != "dark" || p.Open {
		t.Fatalf("expected chosenTheme=dark and closed palette, got theme=%s open=%v", chosenTheme, p.Open)
	}
}

func TestHandleListKeysWrapAndPaging(t *testing.T) {
	selected := 0
	scrollPending := false
	tester := ui.NewTester(func(c *ui.Context) {
		HandleListKeys(c, 12, &selected, &scrollPending)
	}, 200, 100)
	tester.Frame()

	tester.Key(0, ui.KeyUp)
	tester.Frame()
	if selected != 11 || !scrollPending {
		t.Fatalf("expected KeyUp from 0 to wrap to 11, got selected=%d scrollPending=%v", selected, scrollPending)
	}

	scrollPending = false
	tester.Key(0, ui.KeyPageUp)
	tester.Frame()
	if selected != 3 || !scrollPending {
		t.Fatalf("expected KeyPageUp from 11 to jump to 3, got selected=%d", selected)
	}

	scrollPending = false
	tester.Key(0, ui.KeyPageDown)
	tester.Frame()
	if selected != 11 || !scrollPending {
		t.Fatalf("expected KeyPageDown from 3 to jump to 11, got selected=%d", selected)
	}

	emptyCount := 0
	selected = 5
	scrollPending = false
	emptyTester := ui.NewTester(func(c *ui.Context) {
		HandleListKeys(c, emptyCount, &selected, &scrollPending)
	}, 200, 100)
	emptyTester.Frame()
	emptyTester.Key(0, ui.KeyDown)
	emptyTester.Key(0, ui.KeyUp)
	emptyTester.Key(0, ui.KeyPageDown)
	emptyTester.Key(0, ui.KeyPageUp)
	emptyTester.Frame()
	if selected != 0 || scrollPending {
		t.Fatalf("expected HandleListKeys with count=0 to clamp selected=0 safely, got selected=%d scrollPending=%v", selected, scrollPending)
	}
}

func TestQuickPickKeyboardScrollsDownIntoView(t *testing.T) {
	p := New()
	p.OpenRoot()

	items := func() []Item {
		out := make([]Item, 0, 24)
		for i := 0; i < 24; i++ {
			out = append(out, Item{
				ID:    fmt.Sprintf("item-%02d", i),
				Title: fmt.Sprintf("配置项 %02d", i),
			})
		}
		return out
	}

	tester := ui.NewTester(func(c *ui.Context) {
		p.View(c, items)
	}, 900, 620)
	tester.Frame()

	if p.Scroll.Y != 0 {
		t.Fatalf("expected initial scroll Y=0, got %v", p.Scroll.Y)
	}

	// 连续按向下键 18 次，选到下方原本超出视口的条目
	for i := 0; i < 18; i++ {
		tester.Key(0, ui.KeyDown)
	}
	if p.Selected != 18 {
		t.Fatalf("expected Selected=18, got %d", p.Selected)
	}
	if p.Scroll.Y <= 0 {
		t.Fatalf("expected Quick Pick scroll container to scroll down when selecting item 18, got Y=%v (MaxY=%v)", p.Scroll.Y, p.Scroll.MaxY)
	}
}

func TestQuickPickSectionGroupingAndVisualKeyboardOrder(t *testing.T) {
	p := New()
	p.OpenRoot()

	var ran []string
	items := func() []Item {
		return []Item{
			{ID: "f1", Category: "文件", Icon: icons.FileText, Title: "打开文件", Run: func() bool { ran = append(ran, "f1"); return false }},
			{ID: "v1", Category: "视图", Icon: icons.Sidebar, Title: "切换侧栏", Run: func() bool { ran = append(ran, "v1"); return false }},
			{ID: "f2", Category: "文件", Icon: icons.FilePlus, Title: "保存文档", Run: func() bool { ran = append(ran, "f2"); return false }},
			{ID: "v2", Category: "视图", Icon: icons.FocusTarget, Title: "禅模式", Run: func() bool { ran = append(ran, "v2"); return false }},
		}
	}

	tester := ui.NewTester(func(c *ui.Context) {
		p.View(c, items)
	}, 900, 620)
	tester.Frame()

	if !tester.HasText("文件") || !tester.HasText("视图") {
		t.Fatalf("expected section headers 文件 and 视图, texts=%v", tester.Texts())
	}

	// Visual order groups 文件 items (f1, f2) before 视图 items (v1, v2).
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if p.Selected != 1 {
		t.Fatalf("expected Selected=1, got %d", p.Selected)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if len(ran) != 1 || ran[0] != "f2" {
		t.Fatalf("expected KeyDown from f1 to select grouped f2 visually, got ran=%v", ran)
	}
}

func TestShellClearButtonAndGlassMode(t *testing.T) {
	prevFast := liquidglass.IsHeadlessFastFill()
	liquidglass.SetHeadlessFastFill(true)
	defer liquidglass.SetHeadlessFastFill(prevFast)

	open := true
	glass := false
	query := "seed"
	selected := 0
	clearedCount := 0
	var scroll ui.ScrollState

	tester := ui.NewTester(func(c *ui.Context) {
		type hlMatch struct{}
		RenderShell(c, ShellOptions{
			Key:         "test-shell",
			Open:        &open,
			GlassEffect: glass,
			Query:       &query,
			Placeholder: "Search…",
			Scroll:      &scroll,
			Hints: []KeyHint{
				{Keys: []KeyCap{{Icon: icons.ArrowUp}, {Icon: icons.ArrowDown}}, Label: "Navigate"},
			},
			FooterRight: "1 item",
			OnQueryCleared: func() {
				clearedCount++
			},
			RenderBody: func() {
				RenderSectionHeader(c, "Group", 12, true)
				RenderSelectableRow(c, RowOptions{
					Key:         "row-0",
					MatchKey:    hlMatch{},
					Active:      selected == 0,
					GlassEffect: glass,
				}, func() {
					ui.Text(c, "First Row").FontSize(12).Grow(1)
					RenderKbd(c, "Ctrl+K", 12, glass)
				})
			},
		})
	}, 900, 620)
	tester.Frame()

	clearBtn, ok := tester.AccessByRole(ui.RoleButton, "清空搜索")
	if !ok {
		t.Fatalf("expected clear search button when query is non-empty")
	}
	tester.ClickAt(clearBtn.Bounds.X+clearBtn.Bounds.W/2, clearBtn.Bounds.Y+clearBtn.Bounds.H/2)
	tester.Frame()

	if query != "" || clearedCount != 1 {
		t.Fatalf("expected query cleared and callback fired once, got query=%q clearedCount=%d", query, clearedCount)
	}
	if _, stillShown := tester.AccessByRole(ui.RoleButton, "清空搜索"); stillShown {
		t.Fatalf("expected clear search button hidden when query is empty")
	}

	glass = true
	query = "glass"
	tester.Frame()
	if !tester.HasText("First Row") || !tester.HasText("Ctrl+K") {
		t.Fatalf("expected shell rows and kbd badge to render cleanly in glass mode")
	}
}

func TestInlineMenuAnchorAndGlassMode(t *testing.T) {
	prevFast := liquidglass.IsHeadlessFastFill()
	liquidglass.SetHeadlessFastFill(true)
	defer liquidglass.SetHeadlessFastFill(prevFast)

	if px, py := AnchorCaretMenu(ui.Rect{}, false, 316, 200, 1200, 760); px != 28 || py != 84 {
		t.Fatalf("expected fallback anchor (28, 84), got (%v, %v)", px, py)
	}
	if px, py := AnchorCaretMenu(ui.Rect{X: 120, Y: 100, W: 2, H: 18}, true, 316, 200, 1200, 760); px != 120 || py != 124 {
		t.Fatalf("expected below-caret anchor (120, 124), got (%v, %v)", px, py)
	}
	if _, py := AnchorCaretMenu(ui.Rect{X: 120, Y: 680, W: 2, H: 18}, true, 316, 200, 1200, 760); py != 474 {
		t.Fatalf("expected bottom-edge flip above caret py=474, got %v", py)
	}
	if px, _ := AnchorCaretMenu(ui.Rect{X: 980, Y: 100, W: 2, H: 18}, true, 316, 200, 1100, 760); px != 776 {
		t.Fatalf("expected right-edge horizontal clamp px=776, got %v", px)
	}

	glass := false
	suppressRow0 := true
	configuredCount := 0
	clickedRow := -1
	var scroll ui.ScrollState
	type inlineMatch struct{}

	tester := ui.NewTester(func(c *ui.Context) {
		RenderInlineMenu(c, InlineMenuOptions{
			Key:           "inline-test",
			Left:          40,
			Top:           40,
			Width:         312,
			ListMaxHeight: 220,
			GlassEffect:   glass,
			Scroll:        &scroll,
			Header: func() {
				RenderKbd(c, "/", 12, glass)
				ui.Text(c, "Inline Header").FontSize(11).Grow(1)
			},
			RenderBody: func() {
				RenderSectionHeader(c, "Section", 12, true)
				for i, label := range []string{"Row Zero", "Row One"} {
					idx := i
					_, clicked := RenderSelectableRow(c, RowOptions{
						Key:         fmt.Sprintf("inline-row-%d", idx),
						MatchKey:    inlineMatch{},
						Active:      idx == 0,
						GlassEffect: glass,
						Radius:      InlineRowRadius,
						Configure: func(row ui.Element) bool {
							configuredCount++
							if idx == 0 && suppressRow0 {
								row.BorderWidth(2, 0, 0, 0)
								return true
							}
							return false
						},
					}, func() {
						ui.Text(c, label).FontSize(12).Grow(1)
					})
					if clicked {
						clickedRow = idx
					}
				}
			},
			Hints: []KeyHint{
				{Keys: []KeyCap{{Icon: icons.ArrowUp}, {Icon: icons.ArrowDown}}, Label: "Move"},
			},
			FooterRight: "2 items",
		})
	}, 900, 620)
	tester.Frame()

	if configuredCount == 0 {
		t.Fatalf("expected RowOptions.Configure callback to run")
	}
	if !tester.HasText("Inline Header") || !tester.HasText("Row Zero") || !tester.HasText("2 items") {
		t.Fatalf("expected inline menu header, rows, and footer text, got %v", tester.Texts())
	}

	if err := tester.Click("Row Zero"); err != nil {
		t.Fatalf("click Row Zero with suppressHighlight failed: %v", err)
	}
	tester.Frame()
	if clickedRow != 0 {
		t.Fatalf("expected clickedRow=0, got %d", clickedRow)
	}

	suppressRow0 = false
	glass = true
	tester.Frame()
	if err := tester.Click("Row One"); err != nil {
		t.Fatalf("click Row One in glass mode failed: %v", err)
	}
	tester.Frame()
	if clickedRow != 1 {
		t.Fatalf("expected clickedRow=1 in glass mode, got %d", clickedRow)
	}

	nilScrollTester := ui.NewTester(func(c *ui.Context) {
		RenderInlineMenu(c, InlineMenuOptions{
			Key:  "inline-nil-scroll",
			Left: 20,
			Top:  20,
			RenderBody: func() {
				ui.Text(c, "No Scroll Item").FontSize(12)
			},
		})
	}, 600, 400)
	nilScrollTester.Frame()
	if !nilScrollTester.HasText("No Scroll Item") {
		t.Fatalf("expected RenderInlineMenu with nil Scroll to render cleanly")
	}
}

func TestPaletteQueryUpdateBeforeSubmit(t *testing.T) {
	p := New()
	p.OpenRoot()

	var ran []string
	items := func() []Item {
		return []Item{
			{ID: "alpha", Title: "Alpha", Run: func() bool { ran = append(ran, "Alpha"); return false }},
			{ID: "beta", Title: "Beta", Run: func() bool { ran = append(ran, "Beta"); return false }},
		}
	}

	tester := ui.NewTester(func(c *ui.Context) {
		p.View(c, items)
	}, 900, 620)
	tester.Frame()

	tester.Type("Beta")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()

	if len(ran) != 1 || ran[0] != "Beta" {
		t.Fatalf("expected typing Beta then Enter to activate Beta, got %v", ran)
	}
}

func TestBoardUIDropdownRenderClickAndDismiss(t *testing.T) {
	prevFast := liquidglass.IsHeadlessFastFill()
	liquidglass.SetHeadlessFastFill(true)
	defer liquidglass.SetHeadlessFastFill(prevFast)

	open := true
	glass := false
	draft := "a"
	needFocus := true
	clicked := ""

	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(24).Gap(12).Children(func() {
			btn := ui.Button(c.Key("dd-trigger"), "Menu").Size(80, 28)
			if open {
				RenderDropdown(c, btn, DropdownOptions{
					Key:         "dd-test",
					Width:       240,
					GlassEffect: glass,
					OnDismiss:   func() { open = false },
					Sections: []DropdownSection{
						{
							Title: "Actions",
							Items: []DropdownItem{
								{
									Key:         "rename",
									Label:       "Rename",
									Description: "Changes folder on disk",
									Icon:        icons.BenchoPenLine,
									OnClick:     func() { clicked = "rename" },
								},
							},
						},
						{
							Items: []DropdownItem{
								{
									Key:     "delete",
									Label:   "Delete",
									Icon:    icons.Trash,
									Danger:  true,
									OnClick: func() { clicked = "delete" },
								},
							},
						},
					},
				})
			}
			in := ui.TextInput(c.Key("dd-sentinel"), &draft).Size(200, 30)
			if needFocus {
				in.Focus()
				needFocus = false
			}
		})
	}, 640, 480)
	tester.Frame()

	if !tester.HasText("Actions") || !tester.HasText("Rename") || !tester.HasText("Changes folder on disk") || !tester.HasText("Delete") {
		t.Fatalf("expected dropdown sections, subtitle, and danger item visible, texts=%v", tester.Texts())
	}
	menuInfo, okMenu := tester.AccessByRole(ui.RoleMenu, "")
	if okMenu && (menuInfo.Bounds.H <= 0 || menuInfo.Bounds.W <= 0) {
		t.Fatalf("expected non-empty dropdown menu bounds, got %+v", menuInfo.Bounds)
	}
	trigInfo, okTrig := tester.Access("Menu")
	renInfo, okRen := tester.Access("Rename")
	if !okTrig || !okRen || renInfo.Bounds.H <= 0 || renInfo.Bounds.Y < trigInfo.Bounds.Y+trigInfo.Bounds.H {
		t.Fatalf("expected Rename item positioned below trigger with H>0, trig=%+v ren=%+v", trigInfo.Bounds, renInfo.Bounds)
	}

	// Clicking an item closes the dropdown, runs OnClick, and keeps focus on sentinel input.
	if err := tester.Click("Rename"); err != nil {
		t.Fatalf("click Rename failed: %v", err)
	}
	tester.Frame()
	if open || clicked != "rename" {
		t.Fatalf("expected Rename to close dropdown and fire callback, got open=%v clicked=%q", open, clicked)
	}
	tester.Type("b")
	tester.Frame()
	if draft != "ab" {
		t.Fatalf("expected KeepFocus typing after dropdown click to produce 'ab', got %q", draft)
	}

	// Escape dismisses dropdown in glass mode.
	open = true
	glass = true
	tester.Frame()
	if !tester.HasText("Delete") {
		t.Fatalf("expected dropdown visible in glass mode")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if open {
		t.Fatalf("expected Escape to dismiss dropdown")
	}

	// Clicking outside dismisses dropdown.
	open = true
	glass = false
	tester.Frame()
	tester.ClickAt(560, 400)
	tester.Frame()
	if open {
		t.Fatalf("expected outside click to dismiss dropdown")
	}
}
