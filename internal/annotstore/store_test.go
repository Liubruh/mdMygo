package annotstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "mdmygo-annotstore-test-*")
	if err == nil {
		SetExternalRoot(tmp)
	}
	code := m.Run()
	SetExternalRoot("")
	SetLibraryRoot("")
	if tmp != "" {
		_ = os.RemoveAll(tmp)
	}
	os.Exit(code)
}

func TestExternalStoreIsolationAndNoDirPollution(t *testing.T) {
	extRoot := t.TempDir()
	SetExternalRoot(extRoot)
	SetLibraryRoot("")

	desktopDir := t.TempDir()
	docPath := filepath.Join(desktopDir, "paper.md")
	if err := os.WriteFile(docPath, []byte("# Transformer\n\nAttention is all you need."), 0o644); err != nil {
		t.Fatal(err)
	}

	annPath, err := WritePayload(docPath, KindMarkdown, func(docID string, meta DocMeta) ([]byte, error) {
		return json.Marshal(map[string]any{
			"version": 2,
			"docId":   docID,
			"docMeta": meta,
			"notes":   []string{"hello"},
		})
	})
	if err != nil {
		t.Fatalf("WritePayload failed: %v", err)
	}
	if !strings.HasPrefix(strings.ToLower(annPath), strings.ToLower(extRoot)) {
		t.Fatalf("expected external payload inside %s, got %s", extRoot, annPath)
	}
	if _, err := os.Stat(filepath.Join(desktopDir, ".mdmygo")); !os.IsNotExist(err) {
		t.Fatalf("expected NO .mdmygo folder in external directory %s, got err=%v", desktopDir, err)
	}

	data, docID, _, found, err := ReadPayload(docPath, KindMarkdown)
	if err != nil || !found || docID == "" || !strings.Contains(string(data), "hello") {
		t.Fatalf("ReadPayload failed: found=%v docID=%q err=%v data=%s", found, docID, err, string(data))
	}
}

func TestLibraryStoreAndMoveRecoveryL1L2(t *testing.T) {
	extRoot := t.TempDir()
	SetExternalRoot(extRoot)

	libDir := t.TempDir()
	if err := EnsureLibraryMarker(libDir); err != nil {
		t.Fatal(err)
	}
	SetLibraryRoot(libDir)
	defer SetLibraryRoot("")

	docPath := filepath.Join(libDir, "notes", "intro.md")
	if err := os.MkdirAll(filepath.Dir(docPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "# Intro\n\nSelf-attention mechanism in detail."
	if err := os.WriteFile(docPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	annPath, err := WritePayload(docPath, KindMarkdown, func(docID string, meta DocMeta) ([]byte, error) {
		return json.Marshal(map[string]any{
			"version": 2,
			"docId":   docID,
			"docMeta": meta,
			"notes":   []string{"note-1"},
		})
	})
	if err != nil {
		t.Fatalf("WritePayload failed: %v", err)
	}
	if !strings.Contains(filepath.ToSlash(annPath), "/.mdmygo/annotations/doc-") {
		t.Fatalf("expected library annotation path, got %s", annPath)
	}

	// L1: move/rename on same volume AND edit content slightly -> fileID must still recover!
	movedPath := filepath.Join(libDir, "archive", "intro-renamed.md")
	if err := os.MkdirAll(filepath.Dir(movedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(docPath, movedPath); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(movedPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("\nAppended line after move.")
	_ = f.Close()

	data, _, _, found, err := ReadPayload(movedPath, KindMarkdown)
	if err != nil || !found || !strings.Contains(string(data), "note-1") {
		t.Fatalf("expected L1 recovery after move+append: found=%v err=%v data=%s", found, err, string(data))
	}

	// L2: write a brand new file (new OS fileID) with identical content elsewhere while removing old path.
	rawBytes, _ := os.ReadFile(movedPath)
	if err := os.Remove(movedPath); err != nil {
		t.Fatal(err)
	}
	copiedPath := filepath.Join(libDir, "copy", "intro-copy.md")
	if err := os.MkdirAll(filepath.Dir(copiedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copiedPath, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	data2, _, _, found2, err := ReadPayload(copiedPath, KindMarkdown)
	if err != nil || !found2 || !strings.Contains(string(data2), "note-1") {
		t.Fatalf("expected L2 fingerprint recovery on new file copy: found=%v err=%v", found2, err)
	}
}

func TestZeroByteFilesDoNotFalseMatchL2(t *testing.T) {
	SetExternalRoot(t.TempDir())
	SetLibraryRoot("")

	dir := t.TempDir()
	a := filepath.Join(dir, "empty-a.md")
	b := filepath.Join(dir, "empty-b.md")
	_ = os.WriteFile(a, nil, 0o644)
	_ = os.WriteFile(b, nil, 0o644)

	if _, err := WritePayload(a, KindMarkdown, func(docID string, meta DocMeta) ([]byte, error) {
		return json.Marshal(map[string]any{"version": 2, "docId": docID, "notes": []string{"only-a"}})
	}); err != nil {
		t.Fatal(err)
	}

	if _, _, _, found, err := ReadPayload(b, KindMarkdown); err != nil || found {
		t.Fatalf("expected 0-byte empty-b.md NOT to match empty-a.md via L2, got found=%v err=%v", found, err)
	}
}

func TestLegacyFallbackAndCopyImportKeepsSourceIntact(t *testing.T) {
	SetExternalRoot(t.TempDir())
	SetLibraryRoot("")

	srcDir := t.TempDir()
	legacyDoc := filepath.Join(srcDir, "legacy.md")
	if err := os.WriteFile(legacyDoc, []byte("# Legacy Doc\ncontent"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacySidecar := LegacySidecarPath(legacyDoc)
	if err := os.MkdirAll(filepath.Dir(legacySidecar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacySidecar, []byte(`{"version":1,"notes":[{"id":"n1","body":"legacy note"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	data, _, _, found, err := ReadPayload(legacyDoc, KindMarkdown)
	if err != nil || !found || !strings.Contains(string(data), "legacy note") {
		t.Fatalf("expected legacy sidecar read fallback, got found=%v err=%v", found, err)
	}

	// Copy import into library must preserve legacy/external annotations AND create library annotation.
	libDir := t.TempDir()
	if err := EnsureLibraryMarker(libDir); err != nil {
		t.Fatal(err)
	}
	SetLibraryRoot(libDir)
	defer SetLibraryRoot("")

	dstDoc := filepath.Join(libDir, "legacy.md")
	if err := os.WriteFile(dstDoc, []byte("# Legacy Doc\ncontent"), 0o644); err != nil {
		t.Fatal(err)
	}
	copied, err := CopyAnnotationsForImport(legacyDoc, dstDoc, libDir, KindMarkdown)
	if err != nil || !copied {
		t.Fatalf("CopyAnnotationsForImport failed: copied=%v err=%v", copied, err)
	}

	dstData, dstID, _, dstFound, err := ReadPayload(dstDoc, KindMarkdown)
	if err != nil || !dstFound || dstID == "" || !strings.Contains(string(dstData), "legacy note") {
		t.Fatalf("expected library copy to load imported annotation: found=%v id=%q err=%v", dstFound, dstID, err)
	}
	// Original source still readable too.
	srcData, _, _, srcFound, err := ReadPayload(legacyDoc, KindMarkdown)
	if err != nil || !srcFound || !strings.Contains(string(srcData), "legacy note") {
		t.Fatalf("expected original external doc annotations preserved: found=%v err=%v", srcFound, err)
	}
}

func TestRebuildIndexWhenLocalFilesJSONMissing(t *testing.T) {
	SetExternalRoot(t.TempDir())
	libDir := t.TempDir()
	if err := EnsureLibraryMarker(libDir); err != nil {
		t.Fatal(err)
	}
	SetLibraryRoot(libDir)
	defer SetLibraryRoot("")

	docPath := filepath.Join(libDir, "papers", "sync.md")
	if err := os.MkdirAll(filepath.Dir(docPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docPath, []byte("# Synced Paper\nContent"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WritePayload(docPath, KindMarkdown, func(docID string, meta DocMeta) ([]byte, error) {
		return json.Marshal(map[string]any{
			"version": 2,
			"docId":   docID,
			"kind":    string(KindMarkdown),
			"docMeta": meta,
			"notes":   []string{"synced-note"},
		})
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate cloning/syncing a library without .mdmygo/local/files.json.
	if err := os.Remove(filepath.Join(libDir, ".mdmygo", "local", "files.json")); err != nil {
		t.Fatal(err)
	}

	data, docID, _, found, err := ReadPayload(docPath, KindMarkdown)
	if err != nil || !found || docID == "" || !strings.Contains(string(data), "synced-note") {
		t.Fatalf("expected index rebuild from annotations/*.json, got found=%v id=%q err=%v", found, docID, err)
	}
}

func TestRejectTraversalDocIDAndNullPayload(t *testing.T) {
	SetExternalRoot(t.TempDir())
	libDir := t.TempDir()
	if err := EnsureLibraryMarker(libDir); err != nil {
		t.Fatal(err)
	}
	SetLibraryRoot(libDir)
	defer SetLibraryRoot("")

	if p := annotationPath(filepath.Join(libDir, ".mdmygo"), "../../escape"); p != "" {
		t.Fatalf("expected invalid traversal docID to return empty path, got %q", p)
	}
	if _, _, _, ok := adoptPayloadIntoLibrary(
		filepath.Join(libDir, ".mdmygo"), filepath.Join(libDir, "a.md"), "a.md", "a.md", "", 1, "sha256:aa", KindMarkdown, "doc-1", []byte("null"),
	); ok {
		t.Fatalf("expected JSON null payload not to panic or adopt")
	}
}

func TestNotifyPathRenamedFolderUpdatesDescendants(t *testing.T) {
	SetExternalRoot(t.TempDir())
	libDir := t.TempDir()
	if err := EnsureLibraryMarker(libDir); err != nil {
		t.Fatal(err)
	}
	SetLibraryRoot(libDir)
	defer SetLibraryRoot("")

	oldDir := filepath.Join(libDir, "old-folder")
	oldDoc := filepath.Join(oldDir, "sub", "note.md")
	if err := os.MkdirAll(filepath.Dir(oldDoc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldDoc, []byte("# Folder Doc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WritePayload(oldDoc, KindMarkdown, func(docID string, meta DocMeta) ([]byte, error) {
		return json.Marshal(map[string]any{
			"version": 2,
			"docId":   docID,
			"kind":    string(KindMarkdown),
			"docMeta": meta,
			"notes":   []string{"folder-note"},
		})
	}); err != nil {
		t.Fatal(err)
	}

	newDir := filepath.Join(libDir, "new-folder")
	if err := os.Rename(oldDir, newDir); err != nil {
		t.Fatal(err)
	}
	NotifyPathRenamed(oldDir, newDir)

	newDoc := filepath.Join(newDir, "sub", "note.md")
	if p := ResolveAnnotationPath(newDoc, KindMarkdown); p == "" {
		t.Fatalf("expected ResolveAnnotationPath to find descendant after folder rename")
	}
}

func TestAnnotationFilesForRootIncludesLibrarySubfolder(t *testing.T) {
	SetExternalRoot(t.TempDir())
	libDir := t.TempDir()
	if err := EnsureLibraryMarker(libDir); err != nil {
		t.Fatal(err)
	}
	SetLibraryRoot(libDir)
	defer SetLibraryRoot("")

	subDir := filepath.Join(libDir, "topic")
	docPath := filepath.Join(subDir, "paper.md")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docPath, []byte("# Topic\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	annPath, err := WritePayload(docPath, KindMarkdown, func(docID string, meta DocMeta) ([]byte, error) {
		return json.Marshal(map[string]any{
			"version": 2,
			"docId":   docID,
			"kind":    string(KindMarkdown),
			"docMeta": meta,
			"notes":   []string{"sub-note"},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	files := AnnotationFilesForRoot(subDir)
	found := false
	for _, f := range files {
		if samePathFold(f, annPath) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected AnnotationFilesForRoot(%q) to include %q, got %v", subDir, annPath, files)
	}
}
