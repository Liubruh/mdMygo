// Package mdlist tracks Markdown list levels without changing the source markers.
package mdlist

import (
	"strconv"
	"strings"
)

// Item describes the source prefix. An empty Marker means a non-list line.
type Item struct {
	Indent string
	Marker string
}

func (i Item) Ordered() bool { return len(i.Marker) > 1 }
func (i Item) End() int      { return len(i.Indent) + len(i.Marker) }
func (i Item) Delimiter() byte {
	if i.Marker == "" {
		return 0
	}
	return i.Marker[len(i.Marker)-1]
}

// Parse accepts Markdown bullets and one to nine decimal digits followed by
// '.' or ')'. The space after the marker is left outside the display replacement.
func Parse(line string) Item {
	body := strings.TrimLeft(line, " \t")
	if len(body) < 2 {
		return Item{}
	}
	n := 1
	switch body[0] {
	case '-', '*', '+':
	default:
		n = 0
		for n < len(body) && n < 9 && '0' <= body[n] && body[n] <= '9' {
			n++
		}
		if n == 0 || n >= len(body) || (body[n] != '.' && body[n] != ')') {
			return Item{}
		}
		n++
	}
	if n >= len(body) || body[n] != ' ' && body[n] != '\t' {
		return Item{}
	}
	return Item{Indent: line[:len(line)-len(body)], Marker: body[:n]}
}

func Columns(indent string, tabWidth int) int {
	if tabWidth <= 0 {
		tabWidth = 4
	}
	col := 0
	for _, ch := range indent {
		if ch == '\t' {
			col += tabWidth - col%tabWidth
		} else {
			col++
		}
	}
	return col
}

type level struct {
	column int
	mark   byte
	number int
}

// Counter uses actual indentation changes, so two, three and four space
// indents can coexist. Each parent retains its own counter across sublists.
type Counter struct {
	TabWidth int
	stack    []level
}

// Next consumes one source line. Blank lines and indented continuations can
// occur inside a loose list. A paragraph at the list's margin ends that list.
func (c *Counter) Next(line string) Item {
	item := Parse(line)
	if item.Marker == "" {
		if len(c.stack) == 0 {
			return item
		}
		rest := strings.TrimLeft(line, " \t")
		if rest != "" {
			col := Columns(line[:len(line)-len(rest)], c.TabWidth)
			for len(c.stack) > 0 && c.stack[len(c.stack)-1].column >= col {
				c.stack = c.stack[:len(c.stack)-1]
			}
		}
		return item
	}

	col := Columns(item.Indent, c.TabWidth)
	mark := item.Delimiter()
	for len(c.stack) > 0 && c.stack[len(c.stack)-1].column > col {
		c.stack = c.stack[:len(c.stack)-1]
	}
	if n := len(c.stack); n > 0 && c.stack[n-1].column == col {
		if c.stack[n-1].mark == mark {
			if item.Ordered() {
				c.stack[n-1].number++
			}
			return item
		}
		c.stack = c.stack[:n-1]
	}
	l := level{column: col, mark: mark}
	if item.Ordered() {
		l.number, _ = strconv.Atoi(item.Marker[:len(item.Marker)-1])
	}
	c.stack = append(c.stack, l)
	return item
}

// Number is the logical ordinal within the current group of siblings.
func (c *Counter) Number() int {
	return c.stack[len(c.stack)-1].number
}

func (c *Counter) Label(hierarchical bool) string {
	if len(c.stack) == 0 {
		return ""
	}
	depth := len(c.stack) - 1
	l := c.stack[depth]
	if !l.ordered() {
		return [...]string{"•", "◦", "▪", "▫"}[depth%4]
	}
	if hierarchical {
		// An unordered parent has no number to contribute to a decimal path.
		first := depth
		for first > 0 && c.stack[first-1].ordered() {
			first--
		}
		if first < depth {
			var label strings.Builder
			for k := first; k <= depth; k++ {
				if k > first {
					label.WriteByte('.')
				}
				label.WriteString(strconv.Itoa(c.stack[k].number))
			}
			return label.String()
		}
	} else if l.number > 0 {
		switch depth % 3 {
		case 1:
			return alphabetic(l.number) + string(l.mark)
		case 2:
			if l.number <= 3999 {
				return roman(l.number) + string(l.mark)
			}
		}
	}
	return strconv.Itoa(l.number) + string(l.mark)
}

func (l level) ordered() bool { return l.mark == '.' || l.mark == ')' }

func alphabetic(n int) string {
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		n--
		i--
		buf[i] = byte('a' + n%26)
		n /= 26
	}
	return string(buf[i:])
}

func roman(n int) string {
	var s strings.Builder
	for _, part := range [...]struct {
		value int
		text  string
	}{
		{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"},
		{50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"},
	} {
		for n >= part.value {
			s.WriteString(part.text)
			n -= part.value
		}
	}
	return s.String()
}
