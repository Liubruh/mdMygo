package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/annotstore"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
)

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "mdmygo-workspace-test-*")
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

func TestImportToLibraryPreservesOriginalsAnnotationsAndAssets(t *testing.T) {
	annotstore.SetExternalRoot(t.TempDir())
	annotstore.SetLibraryRoot("")

	srcDir := t.TempDir()
	libDir := t.TempDir()

	// Prepare external Markdown with relative image and an annotation that pastes another image.
	srcAssets := filepath.Join(srcDir, "assets")
	if err := os.MkdirAll(srcAssets, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcAssets, "fig.png"), []byte("png-fig"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcAssets, "note.png"), []byte("png-note"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcMD := filepath.Join(srcDir, "paper.md")
	mdContent := "# Paper\n\nHighlight target.\n\n![fig](assets/fig.png)\n"
	if err := os.WriteFile(srcMD, []byte(mdContent), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := annotations.Save(srcMD, []annotations.Note{{
		ID:        "n1",
		Kind:      annotations.TargetText,
		Color:     annotations.ColorYellow,
		Line:      2,
		Quote:     "Highlight target.",
		Body:      "See ![note](assets/note.png)",
		CreatedAt: now,
		UpdatedAt: now,
	}}); err != nil {
		t.Fatal(err)
	}

	// Prepare external PDF with highlight + PageEdits (rotation & inserted note page).
	srcPDF := filepath.Join(srcDir, "attention.pdf")
	if err := os.WriteFile(srcPDF, []byte("%PDF-1.4\n% attention paper\n%%EOF\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pdfannot.Save(srcPDF, pdfannot.DocumentState{
		Version: 1,
		PageEdits: []pdfannot.PageEditOp{
			{PageUID: "pg-0", SourcePage: 0, Rotation: 90},
			{PageUID: "note-1", SourcePage: -1, PaperBg: "grid"},
		},
		Items: []pdfannot.Annotation{{
			ID:        "hl-1",
			PageUID:   "pg-0",
			Type:      pdfannot.AnnHighlight,
			Style:     pdfannot.StyleHighlight,
			Color:     pdfannot.ColorGreen,
			Quote:     "Attention",
			Body:      "Core idea",
			CreatedAt: now,
			UpdatedAt: now,
		}},
	}); err != nil {
		t.Fatal(err)
	}

	// Copy-import both files into library.
	res, err := ImportToLibrary(libDir, "", []string{srcMD, srcPDF})
	if err != nil {
		t.Fatalf("ImportToLibrary failed: %v", err)
	}
	if res.ImportedCount != 2 || res.AnnotationsCopied != 2 || res.AssetsCopied != 2 {
		t.Fatalf("unexpected import result: %+v", res)
	}

	dstMD := filepath.Join(libDir, "paper.md")
	dstPDF := filepath.Join(libDir, "attention.pdf")

	// Originals remain untouched on disk and still keep their external annotations.
	if raw, err := os.ReadFile(srcMD); err != nil || string(raw) != mdContent {
		t.Fatalf("expected original MD untouched")
	}
	if origNotes, err := annotations.Load(srcMD); err != nil || len(origNotes) != 1 {
		t.Fatalf("expected original external MD notes preserved, got err=%v notes=%+v", err, origNotes)
	}
	if origPDF, err := pdfannot.Load(srcPDF); err != nil || len(origPDF.Items) != 1 || len(origPDF.PageEdits) != 2 {
		t.Fatalf("expected original external PDF state preserved, got err=%v st=%+v", err, origPDF)
	}

	// Imported library files have copied images and v2 library annotations.
	if _, err := os.Stat(filepath.Join(libDir, "assets", "fig.png")); err != nil {
		t.Fatalf("expected copied fig.png: %v", err)
	}
	if _, err := os.Stat(filepath.Join(libDir, "assets", "note.png")); err != nil {
		t.Fatalf("expected copied note.png: %v", err)
	}
	annotstore.SetLibraryRoot(libDir)
	defer annotstore.SetLibraryRoot("")

	dstNotes, err := annotations.Load(dstMD)
	if err != nil || len(dstNotes) != 1 || dstNotes[0].Body != "See ![note](assets/note.png)" {
		t.Fatalf("expected imported MD notes in library, got err=%v notes=%+v", err, dstNotes)
	}
	if sp := annotations.SidecarPath(dstMD); !strings.Contains(filepath.ToSlash(sp), "/.mdmygo/annotations/doc-") {
		t.Fatalf("expected library annotation file path, got %q", sp)
	}
	dstPDFState, err := pdfannot.Load(dstPDF)
	if err != nil || len(dstPDFState.Items) != 1 || len(dstPDFState.PageEdits) != 2 || dstPDFState.PageEdits[0].Rotation != 90 {
		t.Fatalf("expected imported PDF state in library, got err=%v st=%+v", err, dstPDFState)
	}

	// Re-importing identical file reuses target path without creating paper (2).md.
	resDup, err := ImportToLibrary(libDir, "", []string{srcMD})
	if err != nil || len(resDup.ImportedFiles) != 1 || resDup.ImportedFiles[0] != dstMD {
		t.Fatalf("expected identical re-import to reuse %s, got %+v err=%v", dstMD, resDup, err)
	}

	// Importing a different file with colliding name creates paper (2).md.
	otherDir := t.TempDir()
	otherMD := filepath.Join(otherDir, "paper.md")
	if err := os.WriteFile(otherMD, []byte("# Different Paper\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resCollide, err := ImportToLibrary(libDir, "", []string{otherMD})
	if err != nil || len(resCollide.ImportedFiles) != 1 || filepath.Base(resCollide.ImportedFiles[0]) != "paper (2).md" {
		t.Fatalf("expected colliding name to become paper (2).md, got %+v err=%v", resCollide, err)
	}

	// Importing folder skips .git/.mdmygo and preserves subfolder hierarchy.
	folderSrc := filepath.Join(t.TempDir(), "pack")
	_ = os.MkdirAll(filepath.Join(folderSrc, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(folderSrc, ".git", "ignored.md"), []byte("ignore"), 0o644)
	_ = os.MkdirAll(filepath.Join(folderSrc, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(folderSrc, "sub", "guide.md"), []byte("# Guide\n"), 0o644)
	resFolder, err := ImportToLibrary(libDir, "", []string{folderSrc})
	if err != nil || resFolder.ImportedCount != 1 {
		t.Fatalf("expected 1 file imported from folder, got %+v err=%v", resFolder, err)
	}
	if _, err := os.Stat(filepath.Join(libDir, "pack", "sub", "guide.md")); err != nil {
		t.Fatalf("expected nested guide.md imported: %v", err)
	}
	if _, err := os.Stat(filepath.Join(libDir, "pack", ".git")); !os.IsNotExist(err) {
		t.Fatalf("expected .git skipped during folder import")
	}
}

func TestImportParentDirectoryContainingLibraryDoesNotRecurse(t *testing.T) {
	annotstore.SetExternalRoot(t.TempDir())
	annotstore.SetLibraryRoot("")

	parentDir := t.TempDir()
	libDir := filepath.Join(parentDir, "mdMygo Library")
	if err := annotstore.EnsureLibraryMarker(libDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parentDir, "outside.md"), []byte("# Outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "inside.md"), []byte("# Inside\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := ImportToLibrary(libDir, "", []string{parentDir})
	if err != nil {
		t.Fatalf("ImportToLibrary(parentDir) failed: %v", err)
	}
	if res.ImportedCount != 1 {
		t.Fatalf("expected only outside.md imported (count=1), got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(libDir, filepath.Base(parentDir), "outside.md")); err != nil {
		t.Fatalf("expected outside.md imported: %v", err)
	}
	if _, err := os.Stat(filepath.Join(libDir, filepath.Base(parentDir), "mdMygo Library")); !os.IsNotExist(err) {
		t.Fatalf("expected libraryDir inside parentDir to be skipped without recursion")
	}
}

func TestReimportIdenticalFilePreservesNewerLibraryAnnotations(t *testing.T) {
	annotstore.SetExternalRoot(t.TempDir())
	annotstore.SetLibraryRoot("")

	srcDir := t.TempDir()
	libDir := t.TempDir()
	srcMD := filepath.Join(srcDir, "paper.md")
	if err := os.WriteFile(srcMD, []byte("# Paper\nBody"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := annotations.Save(srcMD, []annotations.Note{{
		ID: "ext-1", Kind: annotations.TargetText, Color: annotations.ColorYellow,
		Line: 1, Quote: "Body", Body: "old external note", CreatedAt: now, UpdatedAt: now,
	}}); err != nil {
		t.Fatal(err)
	}

	if _, err := ImportToLibrary(libDir, "", []string{srcMD}); err != nil {
		t.Fatal(err)
	}

	annotstore.SetLibraryRoot(libDir)
	defer annotstore.SetLibraryRoot("")
	dstMD := filepath.Join(libDir, "paper.md")
	if err := annotations.Save(dstMD, []annotations.Note{{
		ID: "lib-2", Kind: annotations.TargetText, Color: annotations.ColorGreen,
		Line: 1, Quote: "Body", Body: "newer library note", CreatedAt: now, UpdatedAt: now,
	}}); err != nil {
		t.Fatal(err)
	}

	res, err := ImportToLibrary(libDir, "", []string{srcMD})
	if err != nil {
		t.Fatalf("re-import failed: %v", err)
	}
	if res.AnnotationsCopied != 0 {
		t.Fatalf("expected existing library annotations not to be overwritten, got %+v", res)
	}
	notes, err := annotations.Load(dstMD)
	if err != nil || len(notes) != 1 || notes[0].ID != "lib-2" {
		t.Fatalf("expected newer library note preserved, got err=%v notes=%+v", err, notes)
	}
}

func TestImportToLibraryEmptyFoldersAndSubfolders(t *testing.T) {
	annotstore.SetExternalRoot(t.TempDir())
	annotstore.SetLibraryRoot("")

	libDir := t.TempDir()
	srcRoot := t.TempDir()

	// 1. Empty root folder imported into libraryRoot.
	emptyDir := filepath.Join(srcRoot, "empty-notes")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := ImportToLibrary(libDir, "", []string{emptyDir})
	if err != nil {
		t.Fatalf("ImportToLibrary(emptyDir) failed: %v", err)
	}
	if res.ImportedCount != 0 || res.ImportedFolderCount != 1 || len(res.Errors) != 0 {
		t.Fatalf("unexpected empty folder result: %+v", res)
	}
	if info, err := os.Stat(filepath.Join(libDir, "empty-notes")); err != nil || !info.IsDir() {
		t.Fatalf("expected empty-notes directory created in libDir, err=%v info=%v", err, info)
	}

	// 2. Nested empty subfolders with ignored .git and node_modules.
	nestedRoot := filepath.Join(srcRoot, "nested-empty")
	for _, rel := range []string{
		filepath.Join("a", "b"),
		"c",
		".git",
		"node_modules",
		filepath.Join(".git", "hooks"),
	} {
		if err := os.MkdirAll(filepath.Join(nestedRoot, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	resNested, err := ImportToLibrary(libDir, "", []string{nestedRoot})
	if err != nil {
		t.Fatalf("ImportToLibrary(nestedRoot) failed: %v", err)
	}
	// Expected: nested-empty, nested-empty/a, nested-empty/a/b, nested-empty/c (4 folders).
	if resNested.ImportedCount != 0 || resNested.ImportedFolderCount != 4 || len(resNested.Errors) != 0 {
		t.Fatalf("unexpected nested empty result: %+v", resNested)
	}
	for _, expected := range []string{
		filepath.Join(libDir, "nested-empty"),
		filepath.Join(libDir, "nested-empty", "a"),
		filepath.Join(libDir, "nested-empty", "a", "b"),
		filepath.Join(libDir, "nested-empty", "c"),
	} {
		if info, err := os.Stat(expected); err != nil || !info.IsDir() {
			t.Fatalf("expected dir %s created, err=%v", expected, err)
		}
	}
	for _, ignored := range []string{
		filepath.Join(libDir, "nested-empty", ".git"),
		filepath.Join(libDir, "nested-empty", "node_modules"),
	} {
		if _, err := os.Stat(ignored); !os.IsNotExist(err) {
			t.Fatalf("expected ignored dir %s skipped", ignored)
		}
	}

	// 3. Empty folder imported into a targetSubDir inside libDir.
	subEmpty := filepath.Join(srcRoot, "sub-empty")
	if err := os.MkdirAll(subEmpty, 0o755); err != nil {
		t.Fatal(err)
	}
	resSub, err := ImportToLibrary(libDir, "target-parent", []string{subEmpty})
	if err != nil {
		t.Fatalf("ImportToLibrary(targetSubDir) failed: %v", err)
	}
	if resSub.ImportedFolderCount != 1 || len(resSub.Errors) != 0 {
		t.Fatalf("unexpected targetSubDir empty result: %+v", resSub)
	}
	if info, err := os.Stat(filepath.Join(libDir, "target-parent", "sub-empty")); err != nil || !info.IsDir() {
		t.Fatalf("expected target-parent/sub-empty created, err=%v", err)
	}

	// 4. Empty folder already inside libDir is skipped.
	insideEmpty := filepath.Join(libDir, "already-inside")
	if err := os.MkdirAll(insideEmpty, 0o755); err != nil {
		t.Fatal(err)
	}
	resInside, err := ImportToLibrary(libDir, "", []string{insideEmpty})
	if err != nil {
		t.Fatalf("ImportToLibrary(insideEmpty) failed: %v", err)
	}
	if resInside.ImportedFolderCount != 0 || resInside.SkippedCount != 1 || len(resInside.Errors) != 0 {
		t.Fatalf("expected inside folder skipped, got %+v", resInside)
	}

	// 5. External folder named .mdmygo is skipped to protect library metadata.
	extDot := filepath.Join(srcRoot, ".mdmygo")
	if err := os.MkdirAll(extDot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDot, "evil.md"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	resDot, err := ImportToLibrary(libDir, "", []string{extDot})
	if err != nil {
		t.Fatalf("ImportToLibrary(.mdmygo) failed: %v", err)
	}
	if resDot.ImportedFolderCount != 0 || resDot.SkippedCount != 1 || len(resDot.Errors) != 0 {
		t.Fatalf("expected external .mdmygo skipped, got %+v", resDot)
	}
	if _, err := os.Stat(filepath.Join(libDir, ".mdmygo", "evil.md")); !os.IsNotExist(err) {
		t.Fatalf("expected external .mdmygo contents not copied into libDir/.mdmygo")
	}

	// 6. Regular file collision at destination records an error and does not count as imported folder.
	collideName := "collide-entry"
	if err := os.WriteFile(filepath.Join(libDir, collideName), []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	collideDir := filepath.Join(srcRoot, collideName)
	if err := os.MkdirAll(collideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	resCollide, err := ImportToLibrary(libDir, "", []string{collideDir})
	if err != nil {
		t.Fatalf("ImportToLibrary(collideDir) returned unexpected top-level err: %v", err)
	}
	if resCollide.ImportedFolderCount != 0 || len(resCollide.Errors) != 1 {
		t.Fatalf("expected collision error, got %+v", resCollide)
	}

	// 7. assets / *.assets directories (and nested subfolders like assets/DL) are skipped during folder import,
	//    and importing a directory named assets directly is also skipped.
	withAssets := filepath.Join(srcRoot, "with-assets")
	for _, rel := range []string{
		filepath.Join("assets", "DL"),
		filepath.Join("note.assets", "sub"),
		"notes",
	} {
		if err := os.MkdirAll(filepath.Join(withAssets, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	resWithAssets, err := ImportToLibrary(libDir, "", []string{withAssets})
	if err != nil {
		t.Fatalf("ImportToLibrary(withAssets) failed: %v", err)
	}
	if resWithAssets.ImportedFolderCount != 2 || len(resWithAssets.Errors) != 0 {
		t.Fatalf("expected only with-assets and with-assets/notes imported (2), got %+v", resWithAssets)
	}
	for _, unexpected := range []string{
		filepath.Join(libDir, "with-assets", "assets"),
		filepath.Join(libDir, "with-assets", "assets", "DL"),
		filepath.Join(libDir, "with-assets", "note.assets"),
	} {
		if _, err := os.Stat(unexpected); !os.IsNotExist(err) {
			t.Fatalf("expected asset dir %s not pre-created during folder import", unexpected)
		}
	}

	directAssets := filepath.Join(srcRoot, "assets")
	if err := os.MkdirAll(filepath.Join(directAssets, "DL"), 0o755); err != nil {
		t.Fatal(err)
	}
	resDirectAssets, err := ImportToLibrary(libDir, "", []string{directAssets})
	if err != nil {
		t.Fatalf("ImportToLibrary(directAssets) failed: %v", err)
	}
	if resDirectAssets.ImportedFolderCount != 0 || resDirectAssets.SkippedCount != 1 {
		t.Fatalf("expected direct assets folder skipped, got %+v", resDirectAssets)
	}
	if _, err := os.Stat(filepath.Join(libDir, "assets")); !os.IsNotExist(err) {
		t.Fatalf("expected libDir/assets not created when importing assets directly")
	}
}
