package mdlist

import (
	"strings"
	"testing"
)

func TestNestedListLabels(t *testing.T) {
	tests := []struct{ name, src, classic, path string }{
		{"outline", "1. A\n   1. B\n      1. C\n      1. D\n   1. E\n1. F\n   1. G",
			"1. a. i. ii. b. 2. a.", "1. 1.1 1.1.1 1.1.2 1.2 2. 2.1"},
		{"mixed tabs and spaces", "- a\n\t+ b\n\t    * c\n\t\t  - d\n    - e\n- f",
			"• ◦ ▪ ▫ ◦ •", "• ◦ ▪ ▫ ◦ •"},
		{"mixed kinds", "7) A\n  - B\n    1. C\n    1. D\n  1. E\n9) F",
			"7) ◦ i. ii. a. 8)", "7) ◦ 1. 2. 7.1 8)"},
		{"paragraphs", "3. A\n\n    more\n\n    1. B\n\n3. C\n结束\n1. D",
			"3. a. 4. 1.", "3. 3.1 4. 1."},
		{"rollover", "1. A\n  26. y\n  1. z\n    4. D\n    1. E",
			"1. z. aa. iv. v.", "1. 1.26 1.27 1.27.4 1.27.5"},
		{"non-list", "-foo\n+bar\n1.2 标题\n1234567890. 号码\n1.2.3. abc\n***\n# 1. X", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c Counter
			var classic, path []string
			for line := range strings.SplitSeq(tt.src, "\n") {
				if it := c.Next(line); it.Marker != "" {
					classic = append(classic, c.Label(false))
					path = append(path, c.Label(true))
				}
			}
			if strings.Join(classic, " ") != tt.classic || strings.Join(path, " ") != tt.path {
				t.Fatalf("classic %q, decimal %q", classic, path)
			}
		})
	}
}
