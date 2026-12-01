package docstore

import (
	"testing"
	"time"
)

func TestDraftRecoveryRoundTrip(t *testing.T) {
	dir := t.TempDir()

	drafts := []DraftSnapshot{
		{ID: "u1", Name: "Untitled.md", Content: "# 临时草稿\n未保存内容", SavedAt: time.Now()},
		{ID: "f1", OrigPath: "/tmp/a.md", Name: "a.md", Content: "modified", SavedAt: time.Now()},
	}
	sig1 := DraftsSignature(drafts)
	if sig1 == "" {
		t.Fatalf("expected non-empty signature")
	}
	if err := SaveDrafts(dir, drafts); err != nil {
		t.Fatalf("SaveDrafts failed: %v", err)
	}

	loaded, err := LoadDrafts(dir)
	if err != nil {
		t.Fatalf("LoadDrafts failed: %v", err)
	}
	if len(loaded) != 2 || loaded[0].Content != drafts[0].Content || loaded[1].OrigPath != drafts[1].OrigPath {
		t.Fatalf("loaded drafts mismatch: %+v", loaded)
	}

	if err := ClearDrafts(dir); err != nil {
		t.Fatalf("ClearDrafts failed: %v", err)
	}
	after, err := LoadDrafts(dir)
	if err != nil || len(after) != 0 {
		t.Fatalf("expected empty drafts after clear, got %+v err=%v", after, err)
	}
}
