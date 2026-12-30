package sidebar

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/outline"
	"github.com/egoist/mygo/ui"
)

func TestOutlineDepthAndCollapsedReadingPosition(t *testing.T) {
	headings := outline.Extract("## Start\n#### Mid\n##### Child\n###### Deep\n#### Peer\n### Sibling\n## End")
	var st OutlineState
	build := func() outlineTree { return buildOutline(headings, 3, st.folded) }
	tree := build()
	for i, depth := range []int{0, 1, 2, 3, 1, 1, 0} {
		if tree.nodes[i].depth != depth {
			t.Fatalf("depth of %q = %d, want %d", headings[i].Title, tree.nodes[i].depth, depth)
		}
	}
	if tree.active != 3 || tree.levels != 4 || tree.visibleLevels != 4 {
		t.Fatalf("expanded tree: %+v", tree)
	}
	if tree.nodes[3].guideDepth != 2 || tree.nodes[2].guideDepth != -1 || tree.nodes[4].guideDepth != -1 {
		t.Fatal("the guide should stay within the active heading's parent branch")
	}
	st.toggle(headings[2].ID)
	tree = build()
	if tree.active != 2 || !tree.nodes[3].hidden || tree.nodes[4].hidden {
		t.Fatalf("folded H5: %+v", tree)
	}
	st.toggle(headings[1].ID)
	if tree = build(); tree.active != 1 || !tree.nodes[2].hidden {
		t.Fatalf("folded H4: %+v", tree)
	}
	st.toggle(headings[1].ID)
	if tree = build(); tree.active != 2 || !tree.nodes[3].hidden {
		t.Fatalf("lost nested fold: %+v", tree)
	}
	st.showLevels(headings, tree, 2)
	if tree = build(); tree.visibleLevels != 2 || tree.active != 1 || tree.nodes[5].hidden {
		t.Fatalf("show two levels: %+v", tree)
	}
	st.showLevels(headings, tree, tree.levels)
	if tree = build(); tree.active != 3 || len(st.folded) != 0 {
		t.Fatalf("expand all: %+v", tree)
	}
}

func TestOutlineFoldFollowsHeadingAfterExternalInsert(t *testing.T) {
	const src = "# 任务\n## 申请\n### 示例\n## 申请\n### 参数"
	before := outline.Extract(src)
	var st OutlineState
	st.toggle(before[1].ID)
	after := outline.Extract("# 新增章节\n\nAI 补充的说明。\n\n" + src)
	tree := buildOutline(after, after[3].Line, st.folded)
	if tree.active != 2 || !tree.nodes[3].hidden || tree.nodes[5].hidden {
		t.Fatalf("lost fold or folded another heading: %+v", tree)
	}
}

func TestOutlineControlsAndAlignment(t *testing.T) {
	s := New()
	doc1, doc2 := &OutlineState{}, &OutlineState{}
	h := outline.Extract("# 总览\n## 第一章\n### 申请\n#### 细节\n##### 示例\n## 第二章")
	p := Props{Outline: doc1, OutlineOn: true, Headings: h, TotalLines: 6, CurrentLine: 4, UIFontSize: 13}
	jump := -1
	p.OnJumpHeading = func(line int) { jump = line; p.CurrentLine = line }
	p.OnShowOutlineLevels = func(on bool) { p.ShowOutlineLevels = on }
	v := ui.NewTester(func(c *ui.Context) { s.View(c, p) }, 260, 480)
	v.Frame()
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		v.Advance(300 * time.Millisecond)
	}
	left := func(title string) float32 {
		t.Helper()
		r, ok := v.Find(title)
		if !ok || r.W == 0 {
			t.Fatalf("%q not visible", title)
		}
		return r.X
	}
	if v.HasText("H2") || left("第一章") != left("第二章") || left("申请")-left("第一章") != 12 {
		t.Fatal("heading labels should be off, with a 12-DIP step and aligned peers")
	}
	first := left("第一章")
	click("折叠 细节")
	if v.HasText("示例") || jump != -1 || s.lastActiveHeadingID != h[3].ID {
		t.Fatalf("arrow click jumped or lost active ancestor: %d %q", jump, s.lastActiveHeadingID)
	}
	p.Outline = doc2
	v.Frame()
	if !v.HasText("示例") {
		t.Fatal("another tab inherited a fold")
	}
	p.Outline = doc1
	v.Frame()
	if v.HasText("示例") {
		t.Fatal("returning to the tab lost the fold")
	}
	click("展开 细节")
	click("第一章")
	if jump != 1 || left("第一章") != first || s.lastActiveHeadingID != h[1].ID {
		t.Fatalf("title click shifted the row or missed the jump: %d", jump)
	}
	click("全部折叠")
	if v.HasText("第一章") || !v.HasText("总览") {
		t.Fatal("collapse all")
	}
	click("全部展开")
	if !v.HasText("示例") {
		t.Fatal("expand all")
	}
	click("显示层级")
	click("显示至第 2 级")
	if v.HasText("申请") || !v.HasText("第二章") {
		t.Fatal("two levels")
	}
	click("展开 第一章")
	if !v.HasText("申请") || v.HasText("细节") {
		t.Fatal("local expansion after depth selection")
	}
	click("显示层级")
	click("显示 H1–H6 标识")
	if !p.ShowOutlineLevels || !v.HasText("H3") || left("第一章") != left("第二章") {
		t.Fatal("heading labels not enabled or misaligned")
	}
}

func TestOutlineLongTitleTooltip(t *testing.T) {
	s := New()
	h := outline.Extract("# 简介\n## 通过最小实验观察判断顺序对领券结果的影响")
	p := Props{OutlineOn: true, Headings: h, TotalLines: 2, UIFontSize: 13}
	v := ui.NewTester(func(c *ui.Context) { s.View(c, p) }, 210, 380)
	v.Frame()
	for i, want := range []int{1, 2} {
		title := h[i].Title
		r, ok := v.Find(title)
		if !ok {
			t.Fatalf("no title %q", title)
		}
		v.Move(r.X+5, r.Y+r.H/2)
		v.Advance(time.Second)
		got := 0
		for _, text := range v.Texts() {
			if text == title {
				got++
			}
		}
		if got != want {
			t.Fatalf("hover %q: got %d copies including tooltip, want %d", title, got, want)
		}
	}
}

func TestOutlineRevealsNewSectionWithoutLockingScroll(t *testing.T) {
	var src strings.Builder
	for i := range 60 {
		fmt.Fprintf(&src, "## Section %d\n\nText\n\n", i)
	}
	s := New()
	h := outline.Extract(src.String())
	p := Props{OutlineOn: true, Headings: h, TotalLines: 240, UIFontSize: 13}
	v := ui.NewTester(func(c *ui.Context) { s.View(c, p) }, 240, 360)
	v.Frame()
	inView := func(i int) bool {
		r, ok := v.Find(h[i].Title)
		return ok && r.W > 0 && r.Y >= 42 && r.Y+r.H <= 340
	}
	p.CurrentLine = h[52].Line
	v.Frame()
	if !inView(52) {
		t.Fatal("new reading section was not brought into view")
	}
	v.Scroll(90, 174, 0, -1400)
	v.Advance(time.Second)
	p.CurrentLine++
	v.Frame()
	if inView(52) {
		t.Fatal("reading within the same section should not override manual outline scroll")
	}
	p.CurrentLine = h[53].Line
	v.Frame()
	if !inView(53) {
		t.Fatal("changing section should reveal the active row again")
	}
}
