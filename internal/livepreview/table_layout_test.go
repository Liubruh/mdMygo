package livepreview

import (
	"slices"
	"testing"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestFitTableColumns(t *testing.T) {
	natural := []float32{80, 111, 408, 408, 342}
	original := slices.Clone(natural)
	fit := func(w float32) []float32 {
		return fitTableColumns(natural, nil, w, 21.84, 14)
	}
	if got := fit(718); got[0] != 80 || got[1] < 103 || got[2] <= got[4] || got[4] <= got[1] {
		t.Fatalf("expected short labels to fit and longer columns to get more room: %v", got)
	}
	if got := fit(468); got[1] < 91 || slices.Min(got[2:]) < 104 {
		t.Fatalf("expected tighter padding to leave space for the short name and four-character headers: %v", got)
	}
	wide := fit(1600)
	if wide[2]-natural[2] <= wide[0]-natural[0] || wide[0] < natural[0] {
		t.Fatalf("longer columns should receive more of the extra space: %v", wide)
	}
	fit(350)
	if !slices.Equal(fit(1600), wide) || !slices.Equal(natural, original) {
		t.Fatalf("resize changed the layout or measurement cache: %v, cache %v", wide, natural)
	}
	if got := fitTableColumns([]float32{64, 340, 30000}, nil, 600, 16, 14); got[0] != 64 || got[1] < 180 || got[2] <= got[1] {
		t.Fatalf("a long URL should not crowd out the other columns: %v", got)
	}
}

func TestShortTableFillsAvailableWidth(t *testing.T) {
	for _, tc := range []struct {
		name            string
		natural, manual []float32
		available       float32
		want            []float32
	}{
		{"single column", []float32{60}, nil, 1416, []float32{1416}},
		{"empty cells", []float32{60, 60, 60}, nil, 900, []float32{300, 300, 300}},
		{"content weights exclude padding", []float32{76, 116, 196}, nil, 668, []float32{116, 196, 356}},
		{"manual column", []float32{76, 100, 116}, []float32{0, 150, 0}, 642, []float32{176, 150, 316}},
		{"fractional remainder", []float32{60, 60}, []float32{111.5}, 800, []float32{111.5, 688.5}},
		{"all manual", []float32{60, 60}, []float32{100, 200}, 900, []float32{100, 200}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := fitTableColumns(tc.natural, tc.manual, tc.available, 16, 14)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got widths %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFitTableColumnsReservesManualWidths(t *testing.T) {
	natural := []float32{80, 110, 700, 400, 340}
	manual := []float32{0, 152.5, 0, 0, 0}
	naturalTotal := natural[0] + manual[1] + natural[2] + natural[3] + natural[4]
	for w := 100; w <= 1800; w++ {
		got := fitTableColumns(natural, manual, float32(w), 22, 14)
		var total float32
		for i, width := range got {
			if manual[i] > 0 {
				if width != manual[i] {
					t.Fatalf("width %d: manual column changed to %v", w, got)
				}
			} else if width < minAutoColW || (float32(w) < naturalTotal && width > natural[i]) {
				t.Fatalf("width %d: automatic column out of bounds: %v", w, got)
			}
			total += width
		}
		want := max(float32(w), 4*minAutoColW+manual[1])
		if total != want {
			t.Fatalf("width %d: got %v totaling %v, want %v", w, got, total, want)
		}
	}
	if got := fitTableColumns(natural, natural, 220, 22, 14); !slices.Equal(got, natural) {
		t.Fatalf("all columns were manually sized: %v", got)
	}
}

func TestTableWidthTracksContentAndManualResizes(t *testing.T) {
	td := TableData{Headers: []string{"ID", "Name", "Note"}, Rows: [][]string{{"1", "Alice", "ok"}}}
	lay := NewInteractiveState().EnsureTableLayout(0, 3)
	layout := func(version uint64) []float32 {
		widths, _ := resolveTableColumnWidths(nil, td, 960, ProseFont, 16, 14, lay, version, 0)
		return widths
	}
	before := layout(1)
	td.Rows[0][2] = "Delivery instructions"
	after := layout(2)
	if after[2] <= before[2] || after[1] >= before[1] || after[0]+after[1]+after[2] != 960 {
		t.Fatalf("changing cell contents should redistribute widths: %v -> %v", before, after)
	}
	want := slices.Clone(after)
	for _, change := range []struct {
		col   int
		delta float32
	}{{2, -80}, {1, 50}, {2, 120}, {0, -10}} {
		want[change.col] += change.delta
		lay.ColWidths[change.col] = want[change.col]
		if got := layout(2); !slices.Equal(got, want) {
			t.Fatalf("resizing column %d: got %v, want %v", change.col, got, want)
		}
		// A document edit outside this table must not redistribute its columns.
		if got := layout(3); !slices.Equal(got, want) {
			t.Fatalf("unrelated edit changed widths: got %v, want %v", got, want)
		}
	}
	lay.resetColumnWidths()
	if got := layout(3); !slices.Equal(got, after) {
		t.Fatalf("reset should restore the automatic layout: got %v, want %v", got, after)
	}
}

func TestTableReflowsOnResizeAndRestoresAutoWidths(t *testing.T) {
	const src = `前文

| 编号 | 服务 | 使用场景 | 主要作用 | 注意事项 |
| --- | --- | --- | --- | --- |
| 01 | Redis | 高并发请求需要快速判断库存是否充足 | 暂存库存数据，减少数据库的重复查询 | 需要考虑缓存过期后的回源压力 |
| 02 | MySQL | 保存订单记录和库存变更历史 | 通过事务保证订单与扣减库存同步完成 | 更新库存时先判断剩余数量 |

后文`
	st := &editor.State{
		Buffer: editor.NewBuffer(src), SoftWrap: true, NoScrollbars: true,
		Font: ui.Font{Family: ProseFont, Size: 24}, LineHeight: 1.45,
	}
	state := NewInteractiveState()
	dec := Compute(st, Options{UIState: state, BaseFontSize: 24})
	st.SetReplacements(dec.Replacements)
	st.SetBlocks(dec.Blocks)
	st.SetLineStyles(dec.LineStyles)
	view := ui.NewTester(func(c *ui.Context) { editor.View(c, st).Fill() }, 1200, 800)
	lay := state.TableLayouts[2]
	if lay == nil || lay.MeasuredRowH[0] <= 0 {
		t.Fatal("expected a measured table")
	}
	wideH := lay.MeasuredRowH[0]
	// Only resize the viewport. Reflow must not depend on another input event.
	for _, width := range []int{850, 846, 620} {
		view.SetSize(width, 800)
		last, ok := view.Find("注意事项")
		if !ok || last.W <= 0 || lay.Scroll.MaxX > 0 || view.FramePending() {
			t.Fatalf("width %d: expected entire table to fit and settle, last=%+v scroll=%+v", width, last, lay.Scroll)
		}
	}
	if lay.MeasuredRowH[0] <= wideH {
		t.Fatal("expected long cells to wrap onto more lines")
	}
	view.SetSize(280, 800)
	if lay.Scroll.MaxX <= 0 {
		t.Fatal("expected horizontal scrolling below the minimum table width")
	}
	lay.Scroll.X = lay.Scroll.MaxX
	view.SetSize(1200, 800)
	if lay.Scroll.X != 0 || lay.Scroll.MaxX != 0 || lay.MeasuredRowH[0] != wideH {
		t.Fatalf("widening did not restore the table: %+v", lay)
	}

	// The divider should follow the pointer even when the left columns wrap.
	view.SetSize(1000, 800)
	last, _ := view.Find("注意事项")
	x, y := last.X-14, last.Y+last.H/2
	view.Move(x, y)
	view.Press(x, y)
	view.Move(x+20, y)
	if lay.Scroll.MaxX != 20 {
		t.Fatalf("neighboring columns changed during drag: overflow=%v", lay.Scroll.MaxX)
	}
	view.Move(x+40, y)
	view.Release(x+40, y)
	view.Frame()
	after, _ := view.Find("注意事项")
	if delta := after.X - last.X; delta < 39 || delta > 41 || lay.ColWidths[3] <= 0 || lay.ColWidths[2] != 0 || lay.Scroll.MaxX != 40 {
		t.Fatalf("dragged by 40, divider moved by %v, manual widths %v", delta, lay.ColWidths)
	}
	pinned := lay.ColWidths[3]
	view.SetSize(850, 800)
	if lay.ColWidths[3] != pinned || lay.Scroll.MaxX > 0 {
		t.Fatalf("expected only the dragged column to stay fixed after resize: %+v", lay)
	}

	lay.ColWidths[1] = 800
	lay.RowHeights[1] = 140
	view.SetSize(840, 800)
	if lay.Scroll.MaxX <= 0 || lay.ColWidths[1] != 800 {
		t.Fatal("manual width must survive a resize")
	}
	if err := view.RightClick("编号"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(i18n.T("恢复整表自适应", "Restore Automatic Widths")); err != nil {
		t.Fatal(err)
	}
	if lay.Scroll.MaxX > 0 || lay.ColWidths[1] != 0 || lay.ColWidths[3] != 0 || lay.RowHeights[1] != 140 || state.TableMenuOpen {
		t.Fatalf("reset should clear only column widths and close the menu: %+v", lay)
	}
	if st.Buffer.String() != src || st.Buffer.CanUndo() {
		t.Fatal("layout changes must not edit the document")
	}
}
