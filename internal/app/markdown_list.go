package app

import (
	"strconv"
	"strings"

	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/mdlist"

	"github.com/egoist/mygo/ui/editor"
)

func protectedListLine(b *editor.Buffer, line, tabWidth int) bool {
	if _, end, ok := livepreview.ParseFrontmatter(b); ok && line <= end {
		return true
	}
	return isInsideUnclosedFenceBefore(b, line, tabWidth) || isInsideUnclosedMathBefore(b, line)
}

func listLineRange(b *editor.Buffer, s editor.Selection) (int, int) {
	first, end := b.Pos(s.Start()).Line, b.Pos(s.End())
	last := end.Line
	if last > first && end.Col == 0 {
		last--
	}
	return first, last
}

func leadingWhitespace(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func lineIndentColumns(line string, tabWidth int) int {
	return mdlist.Columns(leadingWhitespace(line), tabWidth)
}

func shiftListIndent(orig string, current, col, target int, outdent bool) string {
	if outdent {
		return strings.Repeat(" ", max(0, current-col+target))
	}
	return orig + strings.Repeat(" ", max(0, target-col))
}

func listContentColumn(line string, item mdlist.Item, tabWidth int) int {
	return mdlist.Columns(line[:item.End()+1], tabWidth)
}

func fenceOpenerOnLine(line string, tabWidth int) (marker byte, count int, containerCol int, ok bool) {
	if m, n, _, found := livepreview.FencePrefix(strings.TrimSpace(line)); found {
		return m, n, -1, true
	}
	prefixEnd := 0
	for {
		item := mdlist.Parse(line[prefixEnd:])
		if item.Marker == "" {
			return 0, 0, -1, false
		}
		sepStart := prefixEnd + item.End()
		wsEnd := sepStart
		for wsEnd < len(line) && (line[wsEnd] == ' ' || line[wsEnd] == '\t') {
			wsEnd++
		}
		markerEndCol := mdlist.Columns(line[:sepStart], tabWidth)
		contentStartCol := mdlist.Columns(line[:wsEnd], tabWidth)
		// CommonMark treats 5+ columns of padding after a list marker as an indented code block.
		if contentStartCol-markerEndCol >= 5 {
			return 0, 0, -1, false
		}
		prefixEnd = wsEnd
		if m, n, _, found := livepreview.FencePrefix(strings.TrimSpace(line[prefixEnd:])); found {
			return m, n, contentStartCol, true
		}
	}
}

type fenceState struct {
	mark         byte
	minLen       int
	openLine     int
	containerCol int
}

func (f *fenceState) step(i int, line string, tabWidth int) int {
	trimmed := strings.TrimSpace(line)
	if f.minLen > 0 {
		lc := lineIndentColumns(line, tabWidth)
		if f.containerCol >= 0 && trimmed != "" && lc < f.containerCol {
			*f = fenceState{openLine: -1, containerCol: -1}
		} else {
			open := f.openLine
			// CommonMark permits at most 3 spaces before a closing fence inside its container.
			canClose := f.containerCol < 0 || lc-f.containerCol <= 3
			if canClose && livepreview.IsClosingFence(trimmed, f.mark, f.minLen) {
				*f = fenceState{openLine: -1, containerCol: -1}
			}
			return open
		}
	}
	if m, count, contCol, ok := fenceOpenerOnLine(line, tabWidth); ok {
		*f = fenceState{mark: m, minLen: count, openLine: i, containerCol: contCol}
		return i
	}
	return -1
}

// fenceSpans maps each line inside a fenced code block (opening through closing,
// or through the end of its containing block for unclosed fences) to its opening line index.
func fenceSpans(b *editor.Buffer, tabWidth int) []int {
	n := b.LineCount()
	spans := make([]int, n)
	fs := fenceState{openLine: -1, containerCol: -1}
	for i := 0; i < n; i++ {
		spans[i] = fs.step(i, b.Line(i), tabWidth)
	}
	return spans
}

// 只替换行首标记，保留每一行的缩进、正文和行内格式。
func (w *WindowController) toggleListPrefix(prefix string) {
	ed := w.Editor
	b := ed.Buffer
	s := ed.Selection()
	first, last := listLineRange(b, s)
	if protectedListLine(b, first, w.currentConfig().TabWidth) {
		return
	}
	wantOrdered := prefix == "1. "
	remove := true
	for i := first; i <= last; i++ {
		raw := b.Line(i)
		t := strings.TrimSpace(raw)
		if t == "" && first != last {
			continue
		}
		if _, _, _, fence := livepreview.FencePrefix(t); fence || t == "$$" {
			return
		}
		item := mdlist.Parse(raw)
		if item.Marker == "" || item.Ordered() != wantOrdered || reMDTaskLine.MatchString(raw) {
			remove = false
		}
	}
	var edits []editor.Edit
	firstEdited := -1
	seq := mdlist.Counter{TabWidth: w.currentConfig().TabWidth}
	for i := first; i <= last; i++ {
		raw := b.Line(i)
		if strings.TrimSpace(raw) == "" && first != last {
			continue
		}
		if firstEdited < 0 {
			firstEdited = i
		}
		indent, body := stripMarkdownBlockPrefix(raw)
		start := b.Offset(editor.Pos{Line: i})
		text := prefix
		if remove {
			text = ""
		} else if wantOrdered {
			seq.Next(indent + prefix)
			text = strconv.Itoa(seq.Number()) + ". "
		}
		edits = append(edits, editor.Edit{Start: start + len(indent), End: start + len(raw) - len(body), Text: text})
	}
	if len(edits) == 0 {
		return
	}
	b.Transact(func() {
		b.Edit(edits...)
		if wantOrdered && !remove && firstEdited >= 0 {
			renumberList(b, firstEdited, seq.TabWidth, mdlist.Parse(b.Line(firstEdited)))
		}
	})
	if s.Start() == s.End() {
		end := b.Offset(editor.Pos{Line: first, Col: len(b.Line(first))})
		ed.Select(end, end)
	} else {
		lo := b.Offset(editor.Pos{Line: first})
		hi := b.Offset(editor.Pos{Line: last, Col: len(b.Line(last))})
		if s.Anchor > s.Head {
			lo, hi = hi, lo
		}
		ed.Select(lo, hi)
	}
	w.syncBufferToHost()
}

// renumberList 只在用户编辑列表结构的事务中调用。预览和外部刷新不会写回编号。
func renumberList(b *editor.Buffer, changed, width int, original mdlist.Item) {
	if !original.Ordered() {
		return
	}
	oldCol := mdlist.Columns(original.Indent, width)
	newCol := mdlist.Columns(mdlist.Parse(b.Line(changed)).Indent, width)
	outer, inner := min(oldCol, newCol), max(oldCol, newCol)
	delim := original.Delimiter()
	// Ordered markers plus following space are always at least 3 columns wide.
	minContCol := outer + 3
	spans := fenceSpans(b, width)
	first := changed
	for first > 0 {
		if open := spans[first-1]; open >= 0 {
			if mdlist.Parse(b.Line(open)).Marker != "" {
				first = open
				continue
			}
			if lineIndentColumns(b.Line(open), width) < minContCol {
				break
			}
			first = open
			continue
		}
		line := b.Line(first - 1)
		if mdlist.Parse(line).Marker == "" && strings.TrimSpace(line) != "" && lineIndentColumns(line, width) < minContCol {
			break
		}
		first--
	}
	counter := mdlist.Counter{TabWidth: width}
	var edits []editor.Edit
	outerContentCol := minContCol
	resetOrBreak := func(i int) bool {
		if i < changed {
			counter = mdlist.Counter{TabWidth: width}
			outerContentCol = minContCol
			inner = max(oldCol, newCol)
			return false
		}
		return true
	}
	for i := first; i < b.LineCount(); i++ {
		if open := spans[i]; open >= 0 && i != open {
			continue
		}
		line := b.Line(i)
		trimmed := strings.TrimSpace(line)
		item := counter.Next(line)
		if item.Marker == "" && trimmed != "" {
			lc := lineIndentColumns(line, width)
			if lc < outerContentCol {
				if resetOrBreak(i) {
					break
				}
				continue
			}
			if i > changed && lc <= inner {
				inner = outer
			}
			continue
		}
		if item.Marker != "" && mdlist.Columns(item.Indent, width) == outer && item.Delimiter() == delim {
			outerContentCol = listContentColumn(line, item, width)
		}
		if i < changed || item.Marker == "" {
			continue
		}
		// 仅重排移出、移入的两组兄弟项。进入下一父项后不改它的子列表。
		col := mdlist.Columns(item.Indent, width)
		if col < outer || col == outer && item.Delimiter() != delim {
			break
		}
		if i > changed && col == outer {
			inner = outer
		}
		if col != outer && col != inner || item.Delimiter() != delim {
			continue
		}
		digits := item.Marker[:len(item.Marker)-1]
		n, _ := strconv.Atoi(digits)
		want := counter.Number()
		if n == want || want > 999999999 {
			continue
		}
		text := strconv.Itoa(want)
		if digits[0] == '0' && len(text) < len(digits) {
			text = strings.Repeat("0", len(digits)-len(text)) + text
		}
		at := b.Offset(editor.Pos{Line: i, Col: len(item.Indent)})
		edits = append(edits, editor.Edit{Start: at, End: at + len(digits), Text: text})
	}
	if len(edits) > 0 {
		b.Edit(edits...)
	}
}

// 优先对齐现有父项或前一项的子列表，并遵循 CommonMark 最小子缩进（父标记宽 + 空格）。
func targetListIndent(b *editor.Buffer, line, column, step int, outdent bool) int {
	spans := fenceSpans(b, step)
	if outdent {
		limit := column
		for i := line - 1; i >= 0; i-- {
			if open := spans[i]; open >= 0 && i != open {
				i = open + 1
				continue
			}
			raw := b.Line(i)
			if strings.TrimSpace(raw) == "" {
				continue
			}
			item := mdlist.Parse(raw)
			if item.Marker == "" {
				lc := lineIndentColumns(raw, step)
				if lc == 0 {
					break
				}
				limit = min(limit, lc)
				continue
			}
			prev := mdlist.Columns(item.Indent, step)
			if prev < limit {
				return prev
			}
		}
		return max(0, column-step)
	}
	target := column + step
	var reused int
	hasReused := false
	minChild := 0
	for i := line - 1; i >= 0; i-- {
		if open := spans[i]; open >= 0 && i != open {
			i = open + 1
			continue
		}
		raw := b.Line(i)
		if strings.TrimSpace(raw) == "" {
			continue
		}
		item := mdlist.Parse(raw)
		if item.Marker == "" {
			if lineIndentColumns(raw, step) <= column {
				break
			}
			continue
		}
		prev := mdlist.Columns(item.Indent, step)
		if prev < column {
			break
		}
		if prev == column {
			minChild = listContentColumn(raw, item, step)
			break
		}
		reused = prev
		hasReused = true
	}
	if hasReused {
		target = reused
	}
	if minChild > target {
		target = minChild
	}
	return target
}

func (w *WindowController) handleMarkdownListIndent(tab *EditorTab, outdent bool) bool {
	sels := tab.Editor.Selections()
	if len(sels) != 1 || tab.Editor.ReadOnly {
		return false
	}
	s := sels[0]
	b := tab.Editor.Buffer
	first, last := listLineRange(b, s)
	rootLine := b.Line(first)
	root := mdlist.Parse(rootLine)
	step := max(2, w.currentConfig().TabWidth)
	if root.Marker == "" || protectedListLine(b, first, step) {
		return false
	}
	spans := fenceSpans(b, step)
	col := mdlist.Columns(root.Indent, step)
	activeContentCol := listContentColumn(rootLine, root, step)
	for i := first + 1; i <= last; i++ {
		if open := spans[i]; open >= 0 && i != open {
			continue
		}
		line := b.Line(i)
		if strings.TrimSpace(line) == "" {
			continue
		}
		item := mdlist.Parse(line)
		if item.Marker == "" {
			if lineIndentColumns(line, step) < activeContentCol {
				return false
			}
			continue
		}
		current := mdlist.Columns(item.Indent, step)
		if current <= col {
			col = current
			activeContentCol = listContentColumn(line, item, step)
		}
	}
	target := targetListIndent(b, first, col, step, outdent)
	if col == target {
		return true
	}

	// 子列表与达到父项内容列的续行块随父项移动。保留选区方向，下一次 Tab 仍作用于相同的几项。
	var edits []editor.Edit
	branchFence := -1
	activeContentCol = listContentColumn(rootLine, root, step)
	for i := first; i < b.LineCount(); i++ {
		line := b.Line(i)
		if branchFence >= 0 && spans[i] == branchFence {
			if line != "" && line != "\r" {
				lead := leadingWhitespace(line)
				current := mdlist.Columns(lead, step)
				start := b.Offset(editor.Pos{Line: i})
				edits = append(edits, editor.Edit{Start: start, End: start + len(lead), Text: shiftListIndent(lead, current, col, target, outdent)})
			}
			continue
		}
		branchFence = -1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		item := mdlist.Parse(line)
		if item.Marker == "" {
			lead := leadingWhitespace(line)
			current := mdlist.Columns(lead, step)
			if current < activeContentCol {
				break
			}
			if spans[i] == i {
				branchFence = i
			}
			start := b.Offset(editor.Pos{Line: i})
			edits = append(edits, editor.Edit{Start: start, End: start + len(lead), Text: shiftListIndent(lead, current, col, target, outdent)})
			continue
		}
		current := mdlist.Columns(item.Indent, step)
		if i > last && current <= col {
			// 提升中间项时，紧随其后的原同级项成为它的第一个子项。
			if outdent && current == col && root.Ordered() && item.Delimiter() == root.Delimiter() {
				at := b.Offset(editor.Pos{Line: i, Col: len(item.Indent)})
				edits = append(edits, editor.Edit{Start: at, End: at + len(item.Marker) - 1, Text: "1"})
			}
			break
		}
		if spans[i] == i {
			branchFence = i
		}
		if current == col {
			activeContentCol = listContentColumn(line, item, step)
		}
		indent := shiftListIndent(item.Indent, current, col, target, outdent)
		start := b.Offset(editor.Pos{Line: i})
		edit := editor.Edit{Start: start, End: start + len(item.Indent), Text: indent}
		// 移到新的父项下，从 1 开始；已有同级项则由 renumberList 接续。
		if current == col && item.Ordered() {
			edit.End += len(item.Marker) - 1
			edit.Text += "1"
		}
		edits = append(edits, edit)
	}
	b.Transact(func() {
		b.Edit(edits...)
		renumberList(b, first, step, root)
	})
	selection := tab.Editor.Selection()
	if s.Start() != s.End() && s.Start() == b.Offset(editor.Pos{Line: first}) {
		if s.Anchor < s.Head {
			selection.Anchor = s.Anchor
		} else {
			selection.Head = s.Head
		}
	}
	tab.Editor.SetSelections(selection)
	w.syncTabBufferToHost(tab)
	return true
}

// 选区恰好覆盖完整的有序列表行时，下一项继承被删除的序号。
// 其余删除仍交给编辑器，不能把部分选中的正文当作整项删除。
func (w *WindowController) deleteListRows(tab *EditorTab) bool {
	ed := tab.Editor
	s := ed.Selection()
	if s.Start() == s.End() || len(ed.Selections()) != 1 {
		return false
	}
	b := ed.Buffer
	first, next := b.Pos(s.Start()), b.Pos(s.End())
	if first.Col != 0 || next.Col != 0 {
		return false
	}
	item, after := mdlist.Parse(b.Line(first.Line)), mdlist.Parse(b.Line(next.Line))
	if !item.Ordered() || !after.Ordered() || item.Indent != after.Indent ||
		item.Delimiter() != after.Delimiter() || protectedListLine(b, first.Line, w.currentConfig().TabWidth) {
		return false
	}
	for i := first.Line + 1; i < next.Line; i++ {
		if mdlist.Parse(b.Line(i)).Marker == "" {
			return false
		}
	}
	b.Transact(func() {
		b.Edit(editor.Edit{Start: s.Start(), End: s.End() + after.End(), Text: item.Indent + item.Marker})
		renumberList(b, first.Line, w.currentConfig().TabWidth, item)
	})
	ed.Select(s.Start(), s.Start())
	w.syncTabBufferToHost(tab)
	return true
}
