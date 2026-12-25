package icons

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNewCommandPaletteIconsParseCleanly(t *testing.T) {
	cases := []struct {
		name string
		svg  *ui.SVG
	}{
		{"ArrowUp", ArrowUp},
		{"ArrowDown", ArrowDown},
		{"CornerDownLeft", CornerDownLeft},
		{"CloseCircle", CloseCircle},
		{"Palette", Palette},
		{"Globe", Globe},
		{"TypeFont", TypeFont},
		{"ShieldCheck", ShieldCheck},
		{"TextBold", TextBold},
		{"TextItalic", TextItalic},
		{"QuietFolder", QuietFolder},
		{"QuietFolderOpen", QuietFolderOpen},
		{"QuietMarkdown", QuietMarkdown},
		{"QuietDoc", QuietDoc},
		{"QuietPDF", QuietPDF},
		{"MoreHorizontal", MoreHorizontal},
		{"Sparkles", Sparkles},
		{"Translate", Translate},
		{"Stop", Stop},
	}
	for _, tc := range cases {
		if tc.svg == nil {
			t.Fatalf("%s is nil", tc.name)
		}
		if w, h := tc.svg.Size(); w <= 0 || h <= 0 {
			t.Fatalf("%s has invalid size %vx%v", tc.name, w, h)
		}
		if unsup := tc.svg.Unsupported(); len(unsup) > 0 {
			t.Fatalf("%s uses unsupported SVG constructs: %v", tc.name, unsup)
		}
	}
}
