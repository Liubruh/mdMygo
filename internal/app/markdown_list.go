package app

import (
	"strconv"
	"strings"

	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/mdlist"

	"github.com/egoist/mygo/ui/editor"
)

func protectedListLine(b *editor.Buffer, line int) bool {
	if _, end, ok := livepreview.ParseFrontmatter(b); ok && line <= end {
		return true
	}
	return isInsideUnclosedFenceBefore(b, line) || isInsideUnclosedMathBefore(b, line)
}

func listLineRange(b *editor.Buffer, s editor.Selection) (int, int) {
	first, end := b.Pos(s.Start()).Line, b.Pos(s.End())
	last := end.Line
	if last > first && end.Col == 0 {
		last--
	}
	return first, last
}

// 只替换行首标记，保留每一行的缩进、正文和行内格式。
func (w *WindowController) toggleListPrefix(prefix string) {
	ed := w.Editor
	b := ed.Buffer
	s := ed.Selection()
	first, last := listLineRange(b, s)
	if protectedListLine(b, first) {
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
	seq := mdlist.Counter{TabWidth: w.currentConfig().TabWidth}
	for i := first; i <= last; i++ {
		raw := b.Line(i)
		if strings.TrimSpace(raw) == "" && first != last {
			continue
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
		if wantOrdered && !remove {
			renumberList(b, first, seq.TabWidth, mdlist.Parse(b.Line(first)))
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
	first := changed
	for first > 0 {
		line := b.Line(first - 1)
		if mdlist.Parse(line).Marker == "" && strings.TrimSpace(line) != "" {
			break
		}
		first--
	}
	counter := mdlist.Counter{TabWidth: width}
	var edits []editor.Edit
	for i := first; i < b.LineCount(); i++ {
		line := b.Line(i)
		item := counter.Next(line)
		if item.Marker == "" && strings.TrimSpace(line) != "" {
			break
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

// 优先对齐现有父项或前一项的子列表，兼容同一文档中的不同缩进宽度。
func targetListIndent(b *editor.Buffer, line, column, step int, outdent bool) int {
	target := column + step
	if outdent {
		target = max(0, column-step)
	}
	for i := line - 1; i >= 0; i-- {
		raw := b.Line(i)
		if strings.TrimSpace(raw) == "" {
			continue
		}
		item := mdlist.Parse(raw)
		if item.Marker == "" {
			break
		}
		prev := mdlist.Columns(item.Indent, step)
		if outdent {
			if prev < column {
				return prev
			}
		} else {
			if prev <= column {
				break
			}
			target = prev
		}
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
	root := mdlist.Parse(b.Line(first))
	if root.Marker == "" || protectedListLine(b, first) {
		return false
	}
	step := max(2, w.currentConfig().TabWidth)
	col := mdlist.Columns(root.Indent, step)
	for i := first + 1; i <= last; i++ {
		line := b.Line(i)
		if strings.TrimSpace(line) == "" {
			continue
		}
		item := mdlist.Parse(line)
		if item.Marker == "" {
			return false
		}
		col = min(col, mdlist.Columns(item.Indent, step))
	}
	target := targetListIndent(b, first, col, step, outdent)
	if col == target {
		return true
	}

	// 子列表随父项移动。保留选区方向，下一次 Tab 仍作用于相同的几项。
	var edits []editor.Edit
	for i := first; i < b.LineCount(); i++ {
		line := b.Line(i)
		if strings.TrimSpace(line) == "" {
			continue
		}
		item := mdlist.Parse(line)
		current := mdlist.Columns(item.Indent, step)
		if item.Marker == "" {
			break
		}
		if i > last && current <= col {
			// 提升中间项时，紧随其后的原同级项成为它的第一个子项。
			if outdent && current == col && root.Ordered() && item.Delimiter() == root.Delimiter() {
				at := b.Offset(editor.Pos{Line: i, Col: len(item.Indent)})
				edits = append(edits, editor.Edit{Start: at, End: at + len(item.Marker) - 1, Text: "1"})
			}
			break
		}
		indent := item.Indent
		if outdent {
			indent = strings.Repeat(" ", current-col+target)
		} else {
			indent += strings.Repeat(" ", target-col)
		}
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
		item.Delimiter() != after.Delimiter() || protectedListLine(b, first.Line) {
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
