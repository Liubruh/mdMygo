package sidebar

import (
	"fmt"

	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/outline"
	"github.com/Liubruh/mdMygo/internal/palette"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/egoist/mygo/ui"
)

// OutlineState 随文档标签页保存，不同文档里相同行号的标题可以独立折叠。
type OutlineState struct {
	folded map[string]bool
}

type outlineNode struct {
	parent, depth               int
	guideDepth                  int // -1 表示此行不绘制引导线
	hasChildren, folded, hidden bool
}

type outlineTree struct {
	nodes          []outlineNode
	active, levels int
	visibleLevels  int // 分支折叠深度不一致时为 0
}

// 以最近的较低级别标题作为父节点。即使从 H2 开始或跳过 H3，也只缩进一层。
func buildOutline(headings []outline.Heading, line int, folded map[string]bool) outlineTree {
	if len(headings) == 0 {
		return outlineTree{active: -1}
	}
	// 位于前言或属性区时，与顶栏一样定位到首个标题。
	tree := outlineTree{nodes: make([]outlineNode, len(headings))}
	path := make([]int, 0, 6)
	firstFold := 6
	for i, h := range headings {
		for len(path) > 0 && headings[path[len(path)-1]].Level >= h.Level {
			path = path[:len(path)-1]
		}
		node := &tree.nodes[i]
		node.depth, node.parent, node.guideDepth = len(path), -1, -1
		if node.depth > 0 {
			node.parent = path[node.depth-1]
			parent := tree.nodes[node.parent]
			node.hidden = parent.hidden || parent.folded
		}
		node.hasChildren = i+1 < len(headings) && headings[i+1].Level > h.Level
		node.folded = node.hasChildren && folded[h.ID]
		path = append(path, i)
		tree.levels = max(tree.levels, len(path))
		if node.hidden {
			continue
		}
		tree.visibleLevels = max(tree.visibleLevels, len(path))
		if node.folded {
			firstFold = min(firstFold, len(path))
		}
		// 若阅读位置在已收起的分支里，最后一个可见标题恰好是收起它的祖先。
		if h.Line <= line {
			tree.active = i
		}
	}
	if firstFold < tree.visibleLevels {
		tree.visibleLevels = 0
	}

	// 当前展开章节的子树只画一条线。阅读叶节点时沿直属父章节绘制。
	guide := tree.active
	if node := tree.nodes[guide]; !node.hasChildren || node.folded {
		guide = node.parent
	}
	if guide >= 0 {
		depth := tree.nodes[guide].depth
		for i := guide + 1; i < len(tree.nodes) && tree.nodes[i].depth > depth; i++ {
			tree.nodes[i].guideDepth = depth
		}
	}
	return tree
}

func (st *OutlineState) toggle(id string) {
	if st.folded[id] {
		delete(st.folded, id)
		return
	}
	if st.folded == nil {
		st.folded = make(map[string]bool)
	}
	st.folded[id] = true
}

// 展开到指定深度后仍可逐个展开任意分支。
func (st *OutlineState) showLevels(headings []outline.Heading, tree outlineTree, levels int) {
	clear(st.folded)
	for i, node := range tree.nodes {
		if node.hasChildren && node.depth+1 >= levels {
			st.toggle(headings[i].ID)
		}
	}
}

func (s *State) renderOutline(c *ui.Context, p Props, fs float32) {
	t := c.Theme()
	if p.IsPDF {
		s.renderPDFOutline(c, p, fs)
		return
	}
	ts := fonts.UITypeScale(fs)
	if !p.OutlineOn {
		ui.Column(c).Fill().Center().Padding(20).Gap(8).Children(func() {
			ui.Icon(c, icons.BenchoOutline).FontSize(24).TextColor(t.TextMuted.Alpha(0.45))
			ui.Text(c, i18n.T("大纲已关闭", "Outline Disabled")).FontSize(ts.Caption).TextColor(t.TextMuted)
		})
		return
	}
	if len(p.Headings) == 0 {
		ui.Column(c).Fill().Center().Padding(20).Gap(8).Children(func() {
			ui.Icon(c, icons.BenchoOutline).FontSize(24).TextColor(t.TextMuted.Alpha(0.45))
			ui.Text(c, i18n.T("暂无标题", "No Headings")).FontSize(ts.Caption).TextColor(t.TextMuted)
		})
		return
	}

	st := p.Outline
	if st == nil {
		st = &s.outline
	}
	tree := buildOutline(p.Headings, p.CurrentLine, st.folded)
	activeID := p.Headings[tree.active].ID
	reveal := s.lastOutline != st || s.lastActiveHeadingID != activeID
	s.lastOutline, s.lastActiveHeadingID = st, activeID

	ui.Column(c).Fill().Children(func() {
		if tree.levels > 1 {
			s.renderOutlineActions(c, p, ts, st, tree)
		}
		ui.Scroll(c.Key("outline-scroll")).Grow(1).FillWidth().Padding(4, 9, 6, 6).Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for i, node := range tree.nodes {
					if !node.hidden {
						st.renderRow(c, p, ts, tree, i, reveal)
					}
				}
			})
		})
		renderOutlineProgress(c, p, ts)
	})
}

const (
	outlineIndent = 12
	outlineInset  = 2
	outlineArrow  = 18
)

func (st *OutlineState) renderRow(c *ui.Context, p Props, ts fonts.TypeScale, tree outlineTree, i int, reveal bool) {
	node, active := tree.nodes[i], i == tree.active
	t := c.Theme()
	h := p.Headings[i]
	left := float32(outlineInset + node.depth*outlineIndent)
	row := ui.Row(c.Key("oh-"+h.ID)).FillWidth().AlignItems(ui.Center).KeepFocus().
		Padding(5, 6, 5, left).Gap(3).Radius(6).Cursor(ui.CursorPointer).Transition(uianim.ColorFade())
	if active {
		row.Background(t.Accent.Alpha(0.08))
	} else if row.Hovered() {
		row.Background(t.Border.Alpha(0.26))
	}
	if node.guideDepth >= 0 {
		x := float32(outlineInset + node.guideDepth*outlineIndent + outlineArrow/2)
		col := t.Accent.Alpha(0.21)
		row.DrawOver(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(ui.Rect{X: r.X + x, Y: r.Y, W: 1, H: r.H}, col, 0)
		})
	}

	toggled := false
	row.Children(func() {
		// 所有行预留相同的箭头空间，高亮和悬停都不改变标题位置。
		if node.hasChildren {
			icon := icons.ChevronDown
			label := i18n.Tf("折叠 %s", "Collapse %s", h.Title)
			if node.folded {
				icon = icons.ChevronRight
				label = i18n.Tf("展开 %s", "Expand %s", h.Title)
			}
			btn := ui.Box(c.Key("oh-fold-"+h.ID)).Role(ui.RoleButton).Label(label).Expanded(!node.folded).KeepFocus().
				Size(outlineArrow, outlineArrow).Shrink(0).Center().Radius(4).Cursor(ui.CursorPointer)
			if btn.Hovered() {
				btn.Background(t.Border.Alpha(0.38))
			}
			btn.Children(func() {
				ui.Icon(c, icon).FontSize(ts.Caption).TextColor(t.TextMuted)
			})
			toggled = btn.Clicked()
		} else {
			ui.Box(c).Size(outlineArrow, outlineArrow).Shrink(0)
		}
		if p.ShowOutlineLevels {
			ui.Text(c, fmt.Sprintf("H%d", h.Level)).FontSize(ts.Micro).FontFeatures("tnum").
				Width(ts.Micro + 7).TextColor(t.TextMuted.Alpha(0.75)).Shrink(0)
		}
		size, weight, color := ts.Caption, 400, t.Text.Alpha(0.88)
		switch h.Level {
		case 1:
			size, weight, color = ts.Body, 700, t.Text
		case 2:
			size, weight, color = ts.Body, 600, t.Text.Alpha(0.92)
		}
		txt := ui.Text(c, h.Title).SingleLine().Ellipsis("…").MinWidth(0).Grow(1).
			FontSize(size).FontWeight(weight).TextColor(color)
		if active {
			txt.TextColor(t.Accent).Current(ui.CurrentLocation)
		}
		// 只测量鼠标下的标题，避免短标题的重复提示遮住相邻章节。
		if txt.Hovered() {
			width, _ := c.MeasureText(0, ui.Span{Text: h.Title, Size: size, Weight: weight})
			if width > txt.LayoutBounds().W {
				txt.Tooltip(h.Title)
			}
		}
	})
	if active && (reveal || row.LayoutBounds().H == 0) {
		row.ScrollIntoView()
	}
	if toggled {
		st.toggle(h.ID)
		c.AnimationFrame()
	} else if row.Clicked() && p.OnJumpHeading != nil {
		p.OnJumpHeading(h.Line)
		c.AnimationFrame()
	}
}

func (s *State) renderOutlineActions(c *ui.Context, p Props, ts fonts.TypeScale, st *OutlineState, tree outlineTree) {
	t := c.Theme()
	const menu = "outline-levels"
	show := func(levels int) {
		st.showLevels(p.Headings, tree, levels)
		s.lastActiveHeadingID = ""
		c.AnimationFrame()
	}
	ui.Row(c.Key("outline-actions")).FillWidth().Shrink(0).AlignItems(ui.Center).Padding(4, 9).Gap(2).Children(func() {
		tip := i18n.T("显示层级", "Levels")
		btn := ui.Row(c.Key(menu)).Role(ui.RoleButton).Label(tip).KeepFocus().Cursor(ui.CursorPointer).
			Height(26).Padding(0, 6).Radius(5).Gap(4).AlignItems(ui.Center)
		if btn.Hovered() || s.openMenuID == menu {
			btn.Background(t.Border.Alpha(0.28))
		}
		btn.Children(func() {
			ui.Text(c, tip).SingleLine().FontSize(min(ts.Caption, 13)).TextColor(t.TextMuted)
			ui.Icon(c, icons.ChevronDown).FontSize(ts.Micro).TextColor(t.TextMuted)
		})
		if btn.Clicked() {
			s.toggleMenu(menu)
			c.AnimationFrame()
		}
		if s.openMenuID == menu {
			s.menuRenderedThisFrame = true
			items := make([]palette.DropdownItem, 0, tree.levels)
			for level := 1; level <= tree.levels; level++ {
				title := i18n.Tf("显示至第 %d 级", "Show through level %d", level)
				if level == tree.levels {
					title = i18n.T("全部层级", "All levels")
				}
				items = append(items, palette.DropdownItem{
					Key:      fmt.Sprintf("depth-%d", level),
					Label:    title,
					Selected: level == tree.visibleLevels,
					OnClick:  func() { show(level) },
				})
			}
			sections := []palette.DropdownSection{{Items: items}}
			if p.OnShowOutlineLevels != nil {
				sections = append(sections, palette.DropdownSection{Items: []palette.DropdownItem{{
					Key:      "labels",
					Label:    i18n.T("显示 H1–H6 标识", "Show H1–H6 labels"),
					Selected: p.ShowOutlineLevels,
					OnClick:  func() { p.OnShowOutlineLevels(!p.ShowOutlineLevels) },
				}}})
			}
			palette.RenderDropdown(c, btn, palette.DropdownOptions{
				Key: "dd-outline-levels", Width: 202, Sections: sections, OnDismiss: s.clearMenu,
			})
		}
		ui.Spacer(c)
		if quietHoverIconBtn(c, "outline-expand-all", i18n.T("全部展开", "Expand all"), icons.ExpandAll, 26, 15, false).Clicked() {
			show(tree.levels)
		}
		if quietHoverIconBtn(c, "outline-fold-all", i18n.T("全部折叠", "Collapse all"), icons.CollapseAll, 26, 15, false).Clicked() {
			show(1)
		}
	})
}

func renderOutlineProgress(c *ui.Context, p Props, ts fonts.TypeScale) {
	t := c.Theme()
	// 大纲底部阅读进度条与章节总数摘要
	pct := 100
	if p.TotalLines > 1 {
		pct = int(float32(p.CurrentLine+1) / float32(p.TotalLines) * 100)
		pct = min(100, max(0, pct))
	}
	pctTip := i18n.Tf("阅读进度 %d%%", "Reading progress %d%%", pct)
	headTip := i18n.Tf("共 %d 个标题", "%d headings", len(p.Headings))
	ui.Row(c).FillWidth().Padding(6, 12).Gap(8).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border.Alpha(0.75)).Children(func() {
		ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(ts.Micro).FontFeatures("tnum").TextColor(t.TextMuted).Shrink(0).Tooltip(pctTip)
		track := ui.Box(c).Grow(1).Height(4).Radius(999).Background(t.Border.Alpha(0.65)).Clip()
		accentCol := t.Accent
		pctRatio := float32(pct) / 100.0
		track.DrawOver(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * pctRatio, H: r.H}, accentCol, 2)
		})
		ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Tooltip(headTip).Children(func() {
			ui.Icon(c, icons.BenchoHash).FontSize(ts.Micro).TextColor(t.TextMuted)
			ui.Text(c, fmt.Sprintf("%d", len(p.Headings))).FontSize(ts.Micro).FontFeatures("tnum").TextColor(t.TextMuted)
		})
	})
}
