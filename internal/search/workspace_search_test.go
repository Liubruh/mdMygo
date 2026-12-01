package search

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchWorkspaceAndBacklinks(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "notes")
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}

	targetFile := filepath.Join(sub, "Architecture.md")
	if err := os.WriteFile(targetFile, []byte("# Architecture\n\nCore engine design.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Home.md"), []byte("See [[Architecture|系统架构]] and engine details.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "Refs.md"), []byte("Also check [arch](./Architecture.md) for engine.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "ignored.md"), []byte("engine in git dir\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	matches, scanned, err := SearchWorkspace(root, "engine", Options{}, 100)
	if err != nil {
		t.Fatalf("SearchWorkspace failed: %v", err)
	}
	if scanned != 3 {
		t.Fatalf("expected 3 scanned docs (excluding .git), got %d", scanned)
	}
	if len(matches) != 3 {
		t.Fatalf("expected 3 matches across 3 files, got %d (%+v)", len(matches), matches)
	}

	// 验证无效正则返回错误
	if _, _, err := SearchWorkspace(root, "[unclosed", Options{Regex: true}, 10); err == nil {
		t.Fatalf("expected invalid regex error")
	}

	// 验证反向链接同时命中 [[WikiLink]] 与标准相对 Markdown 链接且排除自身
	backlinks, err := FindBacklinks(root, targetFile)
	if err != nil {
		t.Fatalf("FindBacklinks failed: %v", err)
	}
	if len(backlinks) != 2 {
		t.Fatalf("expected 2 backlinks, got %d (%+v)", len(backlinks), backlinks)
	}
	joined := backlinks[0].RelPath + "," + backlinks[1].RelPath
	if !strings.Contains(joined, "Home.md") || !strings.Contains(joined, "notes/Refs.md") {
		t.Fatalf("unexpected backlink sources: %s", joined)
	}
}
