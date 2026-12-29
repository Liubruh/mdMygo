package pdfannot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotstore"
)

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "mdmygo-pdfannot-test-*")
	if err == nil {
		annotstore.SetExternalRoot(tmp)
	}
	code := m.Run()
	annotstore.SetExternalRoot("")
	annotstore.SetLibraryRoot("")
	if tmp != "" {
		_ = os.RemoveAll(tmp)
	}
	os.Exit(code)
}

func TestMergeLineRectsSubscriptAndMultiLine(t *testing.T) {
	// Line 1: "with d" + subscript "model" + "-dimensional"
	// Subscript has smaller height and slightly lower baseline; should merge into 1 flat line rect.
	raw := []RawCharRect{
		{X: 0.10, Y: 0.200, W: 0.05, H: 0.020, IsSubSup: false},
		{X: 0.155, Y: 0.200, W: 0.015, H: 0.020, IsSubSup: false}, // "d"
		{X: 0.171, Y: 0.209, W: 0.045, H: 0.014, IsSubSup: true},  // subscript "model"
		{X: 0.218, Y: 0.200, W: 0.120, H: 0.020, IsSubSup: false}, // "-dimensional"
		// Line 2: "values h times" with slight italic gap
		{X: 0.10, Y: 0.240, W: 0.070, H: 0.020, IsSubSup: false},
		{X: 0.175, Y: 0.240, W: 0.015, H: 0.020, IsSubSup: false},
		{X: 0.195, Y: 0.240, W: 0.060, H: 0.020, IsSubSup: false},
	}
	merged := MergeLineRects(raw)
	if len(merged) != 2 {
		t.Fatalf("expected 2 merged line rects, got %d: %+v", len(merged), merged)
	}
	if merged[0].X != 0.10 || merged[0].W < 0.237 {
		t.Fatalf("expected line 1 to span full width across subscript, got %+v", merged[0])
	}
	if merged[0].Y != 0.200 || merged[0].H < 0.022 {
		t.Fatalf("expected line 1 to unify baseline and embrace subscript, got %+v", merged[0])
	}
	if merged[1].Y != 0.240 || merged[1].W < 0.154 {
		t.Fatalf("expected line 2 merged across italic gap, got %+v", merged[1])
	}
}

func TestSidecarStoreRoundTripAndCleanup(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "paper.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Load(pdfPath)
	if err != nil {
		t.Fatalf("Load missing failed: %v", err)
	}
	if len(st.Items) != 0 {
		t.Fatalf("expected empty items on fresh PDF")
	}

	now := time.Now().UTC().Truncate(time.Second)
	st.Items = []Annotation{
		{
			ID:        "hl-1",
			PageUID:   "pg-0",
			Type:      AnnHighlight,
			Style:     StyleUnderline,
			Color:     "BLUE",
			Rects:     []NormRect{{X: 0.1, Y: 0.2, W: 0.5, H: 0.02}},
			Quote:     "Scaled Dot-Product Attention",
			Body:      "Key formula",
			CreatedAt: now,
			UpdatedAt: now,
		},
	}
	if err := Save(pdfPath, st); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	savedSidecar := SidecarPath(pdfPath)
	if savedSidecar == "" || !strings.HasPrefix(strings.ToLower(savedSidecar), strings.ToLower(annotstore.ExternalRoot())) {
		t.Fatalf("expected external PDF sidecar in %s, got %s", annotstore.ExternalRoot(), savedSidecar)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mdmygo")); !os.IsNotExist(err) {
		t.Fatalf("expected NO .mdmygo folder created in external dir %s, got err=%v", dir, err)
	}

	loaded, err := Load(pdfPath)
	if err != nil {
		t.Fatalf("Load saved failed: %v", err)
	}
	if len(loaded.Items) != 1 || loaded.Items[0].Color != ColorBlue || loaded.Items[0].Style != StyleUnderline {
		t.Fatalf("unexpected reloaded items: %+v", loaded.Items)
	}

	// Clearing all items & custom page edits should remove empty sidecar file.
	loaded.Items = nil
	loaded.PageEdits = nil
	if err := Save(pdfPath, loaded); err != nil {
		t.Fatalf("Save empty cleanup failed: %v", err)
	}
	if _, err := os.Stat(savedSidecar); !os.IsNotExist(err) {
		t.Fatalf("expected empty sidecar file removed, got err=%v", err)
	}
	if got := SidecarPath(pdfPath); got != "" {
		t.Fatalf("expected SidecarPath empty after cleanup, got %q", got)
	}
}

func TestHistoryUndoRedoAndDeepClone(t *testing.T) {
	h := NewHistory()
	cur := DocumentState{
		Version: 1,
		Items: []Annotation{
			{ID: "a1", PageUID: "p1", Type: AnnPin, Color: ColorYellow, Pos: &[2]float32{0.2, 0.3}},
		},
	}
	h.Push(cur)
	cur.Items[0].Pos[0] = 0.9
	cur.Items = append(cur.Items, Annotation{ID: "a2", PageUID: "p1", Type: AnnInk, Color: ColorPink})

	prev, ok := h.Undo(cur)
	if !ok || len(prev.Items) != 1 || prev.Items[0].Pos[0] != 0.2 {
		t.Fatalf("unexpected undo state: ok=%v, state=%+v", ok, prev)
	}
	next, ok := h.Redo(prev)
	if !ok || len(next.Items) != 2 || next.Items[0].Pos[0] != 0.9 {
		t.Fatalf("unexpected redo state: ok=%v, state=%+v", ok, next)
	}
}

func TestExportMarkdown(t *testing.T) {
	pages := []PageEditOp{{PageUID: "p1", SourcePage: 0}, {PageUID: "p2", SourcePage: 1}}
	items := []Annotation{
		{ID: "1", PageUID: "p2", Type: AnnHighlight, Color: ColorGreen, Quote: "28.4 BLEU", Body: "SOTA", Rects: []NormRect{{X: 0.1, Y: 0.2, W: 0.2, H: 0.02}}},
		{ID: "2", PageUID: "p1", Type: AnnArea, Color: ColorBlue, Quote: "Formula (1)", Body: "Scale by $1/\\sqrt{d_k}$", Box: &NormRect{X: 0.2, Y: 0.5, W: 0.4, H: 0.1}},
	}
	out := ExportMarkdown("Transformer", "/tmp/attention.pdf", pages, items)
	if !strings.Contains(out, "# Transformer — 读书笔记") {
		t.Fatalf("missing header: %s", out)
	}
	idxP1 := strings.Index(out, "[[attention.pdf#page=1|p.1]]")
	idxP2 := strings.Index(out, "[[attention.pdf#page=2|p.2]]")
	if idxP1 < 0 || idxP2 < 0 || idxP1 > idxP2 {
		t.Fatalf("expected p.1 before p.2 in sorted export, got:\n%s", out)
	}
}

func TestSaveSortsByDefaultPageEditsOrder(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "doc.pdf")
	st := DocumentState{
		Version: 1,
		PageEdits: []PageEditOp{
			{PageUID: "pg-0", SourcePage: 0},
			{PageUID: "pg-1", SourcePage: 1},
		},
		Items: []Annotation{
			{ID: "later", PageUID: "pg-1", Type: AnnHighlight, Color: ColorYellow, Rects: []NormRect{{X: 0.1, Y: 0.1, W: 0.2, H: 0.02}}},
			{ID: "earlier", PageUID: "pg-0", Type: AnnHighlight, Color: ColorBlue, Rects: []NormRect{{X: 0.1, Y: 0.5, W: 0.2, H: 0.02}}},
		},
	}
	if err := Save(pdfPath, st); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	loaded, err := Load(pdfPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(loaded.Items) != 2 || loaded.Items[0].ID != "earlier" || loaded.Items[1].ID != "later" {
		t.Fatalf("expected items sorted pg-0 before pg-1 even when default PageEdits stripped, got %+v", loaded.Items)
	}
}

func TestPDFAnnotationsMoveCopyAndPageEditsPersistence(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "attention.pdf")
	pdfBytes := []byte("%PDF-1.4\n% move & copy test payload with enough unique bytes\n%%EOF\n")
	if err := os.WriteFile(pdfPath, pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	st := DocumentState{
		Version: 1,
		PageEdits: []PageEditOp{
			{PageUID: "pg-0", SourcePage: 0, Rotation: 90},
			{PageUID: "note-1", SourcePage: -1, PaperBg: "lined"},
		},
		Items: []Annotation{
			{
				ID:        "hl-move",
				PageUID:   "pg-0",
				Type:      AnnHighlight,
				Style:     StyleHighlight,
				Color:     ColorGreen,
				Rects:     []NormRect{{X: 0.1, Y: 0.2, W: 0.4, H: 0.03}},
				Quote:     "Attention",
				Body:      "Move safe",
				CreatedAt: now,
				UpdatedAt: now,
			},
			{
				ID:        "ink-note",
				PageUID:   "note-1",
				Type:      AnnInk,
				Color:     ColorPink,
				Points:    []InkPoint{{X: 0.1, Y: 0.1, W: 2}, {X: 0.2, Y: 0.2, W: 2}},
				CreatedAt: now,
				UpdatedAt: now,
			},
		},
	}
	if err := Save(pdfPath, st); err != nil {
		t.Fatal(err)
	}

	// Move & rename PDF (remove old path, keep L1/L2) -> recovers items + PageEdits.
	movedDir := t.TempDir()
	movedPDF := filepath.Join(movedDir, "attention-renamed.pdf")
	if err := os.Rename(pdfPath, movedPDF); err != nil {
		if err := os.WriteFile(movedPDF, pdfBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(pdfPath)
	}
	loadedMoved, err := Load(movedPDF)
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedMoved.Items) != 2 || len(loadedMoved.PageEdits) != 2 || loadedMoved.PageEdits[0].Rotation != 90 || loadedMoved.PageEdits[1].SourcePage != -1 {
		t.Fatalf("expected moved PDF to preserve Items + PageEdits, got %+v", loadedMoved)
	}

	// Copy PDF (new fileID, identical content) -> L2 fingerprint recovers Items + PageEdits.
	copiedPDF := filepath.Join(t.TempDir(), "attention-copy.pdf")
	if err := os.WriteFile(copiedPDF, pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	loadedCopied, err := Load(copiedPDF)
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedCopied.Items) != 2 || len(loadedCopied.PageEdits) != 2 {
		t.Fatalf("expected copied PDF to preserve Items + PageEdits via L2, got %+v", loadedCopied)
	}

	// Legacy v1 sidecar fallback.
	legacyDir := t.TempDir()
	legacyPDF := filepath.Join(legacyDir, "old.pdf")
	if err := os.WriteFile(legacyPDF, []byte("%PDF-1.4\nlegacy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacySidecar := LegacySidecarPath(legacyPDF)
	if err := os.MkdirAll(filepath.Dir(legacySidecar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacySidecar, []byte(`{"version":1,"items":[{"id":"leg-hl","pageUid":"pg-0","type":"highlight","color":"purple","body":"legacy pdf note"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loadedLegacy, err := Load(legacyPDF)
	if err != nil || len(loadedLegacy.Items) != 1 || loadedLegacy.Items[0].Body != "legacy pdf note" {
		t.Fatalf("expected legacy PDF fallback, got err=%v state=%+v", err, loadedLegacy)
	}
}

func TestCustomHexColorAndExportLabel(t *testing.T) {
	if got := NormalizeColor(" #12abef "); got != "#12ABEF" {
		t.Fatalf("expected #12ABEF, got %q", got)
	}
	r, g, b := ColorRGB("#12abef")
	if r != 0x12 || g != 0xAB || b != 0xEF {
		t.Fatalf("unexpected ColorRGB: (%d,%d,%d)", r, g, b)
	}
	if got := colorLabel("#12abef"); got != "#12ABEF" {
		t.Fatalf("expected custom hex export label, got %q", got)
	}
	if got := NormalizeColor("bogus"); got != ColorYellow {
		t.Fatalf("expected fallback yellow, got %q", got)
	}
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "custom.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Save(pdfPath, DocumentState{Items: []Annotation{{ID: "c1", PageUID: "pg-0", Type: AnnHighlight, Color: "#12abef", Quote: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(pdfPath)
	if err != nil || len(loaded.Items) != 1 || loaded.Items[0].Color != "#12ABEF" {
		t.Fatalf("expected custom hex PDF color round-trip, err=%v loaded=%+v", err, loaded)
	}
}
