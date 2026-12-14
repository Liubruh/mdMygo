package mathfmt

import (
	"strings"
	"testing"
)

func TestToMathMLCoreConstructs(t *testing.T) {
	mml := ToMathML(`\frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`, true)
	for _, want := range []string{`<math xmlns="http://www.w3.org/1998/Math/MathML" display="block">`, `<mfrac>`, `<msqrt>`, `<msup>`, `</math>`} {
		if !strings.Contains(mml, want) {
			t.Fatalf("expected MathML to contain %q, got:\n%s", want, mml)
		}
	}

	mat := ToMathML(`\begin{pmatrix} a & b \\ c & d \end{pmatrix}`, true)
	for _, want := range []string{`<mtable>`, `<mtr>`, `<mtd>`} {
		if !strings.Contains(mat, want) {
			t.Fatalf("expected matrix MathML to contain %q, got:\n%s", want, mat)
		}
	}

	inline := ToMathML(`E = mc^2`, false)
	if !strings.Contains(inline, `<math xmlns="http://www.w3.org/1998/Math/MathML">`) || !strings.Contains(inline, `<msup>`) {
		t.Fatalf("unexpected inline MathML:\n%s", inline)
	}

	delim := ToMathML(`\left(\frac{1}{n}\right) + \mathbb{1}(t_j > t)`, true)
	for _, want := range []string{`<mo stretchy="true">(</mo>`, `<mo stretchy="true">)</mo>`, `<mfrac>`, `𝟙`} {
		if !strings.Contains(delim, want) {
			t.Fatalf("expected MathML to contain %q, got:\n%s", want, delim)
		}
	}
}
