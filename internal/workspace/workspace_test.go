package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildIndexAndFilters(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ignore.bin"), []byte("xxx"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "todo.markdown"), []byte("- [ ] a"), 0o644); err != nil {
		t.Fatal(err)
	}

	idx, err := BuildIndex(root, 4, 100)
	if err != nil {
		t.Fatalf("BuildIndex failed: %v", err)
	}
	rootChildren := idx.Children[idx.Root]
	if len(rootChildren) != 2 {
		t.Fatalf("expected 2 entries (notes dir + README.md), got %v", rootChildren)
	}
	if !idx.Entries[rootChildren[0]].IsDir || idx.Entries[rootChildren[0]].Name != "notes" {
		t.Fatalf("expected folder first, got %+v", idx.Entries[rootChildren[0]])
	}
	if idx.Entries[rootChildren[1]].Name != "README.md" {
		t.Fatalf("expected README.md second, got %+v", idx.Entries[rootChildren[1]])
	}
}

func TestShallowIndexAndLazySubdirLoad(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "top.md"), []byte("# Top"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "nested.md"), []byte("# Nested"), 0o644); err != nil {
		t.Fatal(err)
	}

	idx, err := NewShallowIndex(root)
	if err != nil {
		t.Fatalf("NewShallowIndex failed: %v", err)
	}
	if !idx.IsDirLoaded(idx.Root) {
		t.Fatalf("expected root to be marked loaded")
	}
	if idx.IsDirLoaded(sub) {
		t.Fatalf("expected nested subdir NOT to be scanned during shallow index")
	}
	if len(idx.Children[sub]) != 0 {
		t.Fatalf("expected nested subdir children to be empty before lazy load")
	}

	entries, err := ListDir(sub)
	if err != nil {
		t.Fatalf("ListDir(sub) failed: %v", err)
	}
	idx.ApplyDirEntries(sub, entries)
	if !idx.IsDirLoaded(sub) {
		t.Fatalf("expected subdir to be marked loaded after ApplyDirEntries")
	}
	if len(idx.Children[sub]) != 1 || idx.Entries[idx.Children[sub][0]].Name != "nested.md" {
		t.Fatalf("expected nested.md after lazy subdir load, got %v", idx.Children[sub])
	}
}

func TestExportHTML(t *testing.T) {
	out := ExportHTML("测试文档", "# 标题\n\n这是**加粗。**文本。")
	if !strings.Contains(out, "<title>测试文档</title>") {
		t.Fatalf("missing escaped title in html")
	}
	if !strings.Contains(out, "<h1>标题</h1>") || !strings.Contains(out, "<strong>加粗。</strong>") {
		t.Fatalf("expected rendered heading and CJK bold, got:\n%s", out)
	}
}

func TestScanReadmesExtractSummaryAndListDirAll(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("README.md", "---\ntitle: demo\n---\n# Root Project\n\nA fast pure Go tool.\n")
	mustWrite("crates/core/README.md", "# Ledger Core\n\nDouble-entry engine.\n")
	mustWrite("node_modules/pkg/README.md", "# Ignored Dep\n")
	mustWrite("target/debug/README.md", "# Ignored Target\n")
	mustWrite("main.go", "package main\n")

	if !IsReadmeFile("README.md") || !IsReadmeFile("sub/readme.markdown") || IsReadmeFile("guide.md") {
		t.Fatalf("unexpected IsReadmeFile classification")
	}

	readmes := ScanReadmes(root, 50)
	if len(readmes) != 2 {
		t.Fatalf("expected 2 non-ignored READMEs, got %+v", readmes)
	}
	if readmes[0].RelDir != "" || readmes[0].Title != "Root Project" || readmes[0].Subtitle != "A fast pure Go tool." {
		t.Fatalf("expected root README first with extracted H1/subtitle, got %+v", readmes[0])
	}
	if readmes[1].RelDir != "crates/core" || readmes[1].Title != "Ledger Core" {
		t.Fatalf("expected nested README second, got %+v", readmes[1])
	}

	allEntries, err := ListDirAll(root)
	if err != nil {
		t.Fatalf("ListDirAll failed: %v", err)
	}
	foundMainGo := false
	for _, e := range allEntries {
		if e.Name == "main.go" {
			foundMainGo = true
		}
		if e.Name == "node_modules" || e.Name == "target" {
			t.Fatalf("expected ignored dir %s skipped in ListDirAll", e.Name)
		}
	}
	if !foundMainGo {
		t.Fatalf("expected main.go visible in ListDirAll, got %+v", allEntries)
	}
}
