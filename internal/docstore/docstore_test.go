package docstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadingHistoryPersistsIndependentlyOfRecentFiles(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	h := OpenReadingHistory(settings)
	first := filepath.Join(dir, "0", "notes.md")
	for i := range 20 {
		h.Remember(SessionTab{
			Path:    filepath.Join(dir, fmt.Sprint(i), "notes.md"),
			ScrollY: float64(i + 1), TopLine: i + 2, LineOffset: .45,
		})
	}
	pdf := SessionTab{Path: filepath.Join(dir, "book.pdf"), HasPDFPos: true, PDFPage: 0, PDFPageOffset: .23}
	h.Remember(pdf)
	if err := h.Flush(); err != nil {
		t.Fatal(err)
	}
	loaded := OpenReadingHistory(settings)
	if pos, ok := loaded.Lookup(first); !ok || pos.TopLine != 2 || pos.LineOffset != .45 {
		t.Fatalf("oldest file evicted or confused with another notes.md: %+v", pos)
	}
	if pos, ok := loaded.Lookup(pdf.Path); !ok || pos != pdf {
		t.Fatalf("first-page offset did not survive reload: %+v", pos)
	}
	loaded.Remember(SessionTab{Path: first})
	if err := loaded.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, ok := OpenReadingHistory(settings).Lookup(first); ok {
		t.Fatal("returning to the top left stale history on disk")
	}
}

func TestReadingHistoryMalformedBackupAndBoundedOrder(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	historyPath := filepath.Join(dir, "reading-positions.json")
	corrupt := []byte("{not valid json")
	if err := os.WriteFile(historyPath, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	h := OpenReadingHistory(settings)
	bak, err := os.ReadFile(historyPath + ".bak")
	if err != nil {
		t.Fatalf("expected .bak backup for malformed json: %v", err)
	}
	if string(bak) != string(corrupt) {
		t.Fatalf("backup content mismatch: got %q, want %q", bak, corrupt)
	}

	const total = maxReadingHistoryEntries + 6
	for i := range total {
		h.Remember(SessionTab{
			Path:    filepath.Join(dir, fmt.Sprintf("doc-%04d.md", i)),
			TopLine: i + 2,
		})
	}
	if err := h.Flush(); err != nil {
		t.Fatal(err)
	}
	firstBytes, err := os.ReadFile(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	reloaded := OpenReadingHistory(settings)
	for i := range 6 {
		p := filepath.Join(dir, fmt.Sprintf("doc-%04d.md", i))
		if _, ok := reloaded.Lookup(p); ok {
			t.Fatalf("expected oldest entry %d evicted", i)
		}
	}
	for i := 6; i < total; i++ {
		p := filepath.Join(dir, fmt.Sprintf("doc-%04d.md", i))
		if pos, ok := reloaded.Lookup(p); !ok || pos.TopLine != i+2 {
			t.Fatalf("expected entry %d preserved with TopLine=%d, got ok=%v pos=%+v", i, i+2, ok, pos)
		}
	}
	reloaded.Remember(SessionTab{Path: filepath.Join(dir, "doc-0006.md"), TopLine: 999})
	reloaded.Remember(SessionTab{Path: filepath.Join(dir, "doc-0006.md"), TopLine: 8})
	if err := reloaded.Flush(); err != nil {
		t.Fatal(err)
	}
	reloaded2 := OpenReadingHistory(settings)
	reloaded2.Remember(SessionTab{Path: filepath.Join(dir, "doc-new.md"), TopLine: 10})
	if _, ok := reloaded2.Lookup(filepath.Join(dir, "doc-0007.md")); ok {
		t.Fatal("expected doc-0007.md evicted after doc-0006.md recency was persisted")
	}
	if pos, ok := reloaded2.Lookup(filepath.Join(dir, "doc-0006.md")); !ok || pos.TopLine != 8 {
		t.Fatalf("expected updated doc-0006.md preserved at TopLine=8, got ok=%v pos=%+v", ok, pos)
	}
	// Trigger a clean save of the exact same state to confirm deterministic JSON ordering.
	h.mu.Lock()
	h.dirty = true
	h.mu.Unlock()
	if err := h.Flush(); err != nil {
		t.Fatal(err)
	}
	secondBytes, err := os.ReadFile(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(firstBytes) != string(secondBytes) {
		t.Fatal("expected deterministic serialized order across flushes")
	}
}

func TestOpenReadingHistoryTrimsLargeLegacyFileQuickly(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	historyPath := filepath.Join(dir, "reading-positions.json")
	entries := make([]SessionTab, 0, 10001)
	for i := range 10000 {
		entries = append(entries, SessionTab{
			Path:    filepath.Join(dir, fmt.Sprintf("doc-%05d.md", i)),
			TopLine: i + 2,
		})
	}
	revisited := filepath.Join(dir, "doc-00010.md")
	entries = append(entries, SessionTab{
		Path:    revisited,
		TopLine: 555,
	})
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(historyPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	h := OpenReadingHistory(settings)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("OpenReadingHistory took too long to trim 10k legacy entries: %v", elapsed)
	}
	if len(h.positions) != maxReadingHistoryEntries {
		t.Fatalf("expected %d entries after trim, got %d", maxReadingHistoryEntries, len(h.positions))
	}
	if _, ok := h.Lookup(filepath.Join(dir, "doc-00000.md")); ok {
		t.Fatal("expected oldest entry doc-00000.md to be evicted")
	}
	if pos, ok := h.Lookup(revisited); !ok || pos.TopLine != 555 {
		t.Fatalf("expected revisited doc-00010.md preserved at TopLine=555, got ok=%v pos=%+v", ok, pos)
	}
	if pos, ok := h.Lookup(filepath.Join(dir, "doc-09999.md")); !ok || pos.TopLine != 10001 {
		t.Fatalf("expected newest entry doc-09999.md preserved at TopLine=10001, got ok=%v pos=%+v", ok, pos)
	}
}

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

func TestSessionSaveLoadAndHasSession(t *testing.T) {
	dir := t.TempDir()
	if HasSession(dir) {
		t.Fatalf("expected HasSession=false before SaveSession")
	}
	if snap, exists, err := LoadSession(dir); err != nil || exists || len(snap.Panes) != 0 {
		t.Fatalf("expected missing session, got exists=%v err=%v snap=%+v", exists, err, snap)
	}

	want := SessionSnapshot{
		Version:    1,
		SplitMode:  1,
		SplitRatio: 55,
		ActivePane: 1,
		Panes: []SessionPane{
			{
				ActiveIdx: 1,
				Tabs: []SessionTab{
					{Path: `C:\notes\a.md`, ScrollY: 120.5},
					{Path: `C:\notes\b.md`, ScrollY: 0},
				},
			},
			{
				ActiveIdx: 0,
				Tabs: []SessionTab{
					{Path: `C:\papers\p.pdf`, HasPDFPos: true, PDFPage: 0, PDFPageOffset: 0.42},
				},
			},
		},
	}
	if err := SaveSession(dir, want); err != nil {
		t.Fatalf("SaveSession failed: %v", err)
	}
	if !HasSession(dir) {
		t.Fatalf("expected HasSession=true after SaveSession")
	}
	got, exists, err := LoadSession(dir)
	if err != nil || !exists {
		t.Fatalf("LoadSession failed: exists=%v err=%v", exists, err)
	}
	if SessionSignature(got) != SessionSignature(want) {
		t.Fatalf("session round-trip mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}

	// Empty session still records exists=true so returning users who closed all tabs do not see welcome demo.
	if err := SaveSession(dir, SessionSnapshot{Version: 1}); err != nil {
		t.Fatalf("SaveSession(empty) failed: %v", err)
	}
	gotEmpty, existsEmpty, err := LoadSession(dir)
	if err != nil || !existsEmpty || len(gotEmpty.Panes) != 0 {
		t.Fatalf("expected empty session persisted with exists=true, got exists=%v err=%v snap=%+v", existsEmpty, err, gotEmpty)
	}
}
