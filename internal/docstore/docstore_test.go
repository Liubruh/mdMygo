package docstore

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenSwitchAndSaveInPlace(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.md")
	f2 := filepath.Join(dir, "b.md")
	if err := os.WriteFile(f1, []byte("# Doc A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("# Doc B\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := New("# Welcome", "Untitled")
	if mgr.State().Path != "" {
		t.Fatalf("expected empty path initially")
	}

	// 打开文件 A
	txt, err := mgr.OpenFile(f1)
	if err != nil || txt != "# Doc A\n" {
		t.Fatalf("open f1 failed: %q, %v", txt, err)
	}
	if mgr.State().Name != "a.md" || mgr.State().Edited {
		t.Fatalf("unexpected state after open: %+v", mgr.State())
	}

	// 编辑并保存 A
	mgr.Set("# Doc A Edited\n")
	if !mgr.HasUnsavedChanges() {
		t.Fatalf("expected unsaved changes")
	}
	if err := mgr.Save(); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if mgr.HasUnsavedChanges() {
		t.Fatalf("expected clean state after save")
	}

	// 原地切换到文件 B
	txt2, err := mgr.OpenFile(f2)
	if err != nil || txt2 != "# Doc B\n" {
		t.Fatalf("switch to f2 failed: %q, %v", txt2, err)
	}
	if mgr.State().Name != "b.md" || mgr.State().Path != f2 {
		t.Fatalf("expected switched path %s, got %+v", f2, mgr.State())
	}

	// 验证文件 A 确实已持久化
	gotA, _ := os.ReadFile(f1)
	if string(gotA) != "# Doc A Edited\n" {
		t.Fatalf("unexpected disk content for a.md: %q", string(gotA))
	}
}

func TestExternalChangeReloadAndConflict(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "note.md")
	if err := os.WriteFile(f, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := New("", "Untitled")
	if _, err := mgr.OpenFile(f); err != nil {
		t.Fatal(err)
	}

	// 外部修改（当前干净）-> 静默重载
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(f, []byte("v2-from-disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(f, future, future)

	reloaded, conflict := mgr.CheckExternalChange()
	if !reloaded || conflict || mgr.Content() != "v2-from-disk" {
		t.Fatalf("expected clean auto-reload, got reloaded=%v conflict=%v content=%q", reloaded, conflict, mgr.Content())
	}

	// 本地有修改后再被外部修改 -> 触发冲突
	mgr.Set("local-edit")
	future2 := future.Add(2 * time.Second)
	if err := os.WriteFile(f, []byte("v3-external"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(f, future2, future2)

	reloaded, conflict = mgr.CheckExternalChange()
	if reloaded || !conflict || !mgr.State().Conflict {
		t.Fatalf("expected conflict flag, got reloaded=%v conflict=%v state=%+v", reloaded, conflict, mgr.State())
	}
}
