package annotations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotstore"
)

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "mdmygo-annotations-test-*")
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

func TestSidecarSaveLoadAndReconcile(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "paper.md")
	origDoc := strings.Join([]string{
		"# Attention Is All You Need",
		"",
		"The Transformer relies entirely on self-attention.",
		"",
		"$$",
		`\text{Attention}(Q,K,V) = \text{softmax}\left(\frac{QK^T}{\sqrt{d_k}}\right)V`,
		"$$",
		"",
		"```python",
		"def attention(q, k, v):",
		"    return q @ k.T",
		"```",
	}, "\n")
	if err := os.WriteFile(docPath, []byte(origDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	idx := strings.Index(origDoc, "self-attention")
	now := time.Now()
	notes := []Note{
		{
			ID:          "n-text",
			Kind:        TargetText,
			Color:       ColorYellow,
			Line:        2,
			StartOffset: idx,
			EndOffset:   idx + len("self-attention"),
			Quote:       "self-attention",
			Body:        "核心思想：用 `$QK^T$` 取代循环结构。\n\n![示意图](assets/diagram.png)",
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		{
			ID:        "n-math",
			Kind:      TargetMath,
			Color:     ColorPurple,
			Line:      4,
			Quote:     `\text{Attention}(Q,K,V)`,
			Body:      "注意除以 $$\\sqrt{d_k}$$ 防止点积方差过大。",
			CreatedAt: now,
			UpdatedAt: now,
		},
		{
			ID:        "n-code",
			Kind:      TargetCode,
			Color:     ColorBlue,
			Line:      8,
			Quote:     "def attention(q, k, v):",
			Body:      "此处省略了缩放因子 `scale = 1 / sqrt(d_k)`。",
			CreatedAt: now,
			UpdatedAt: now,
		},
	}

	if err := Save(docPath, notes); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	sidecar := SidecarPath(docPath)
	if sidecar == "" || !strings.HasPrefix(strings.ToLower(sidecar), strings.ToLower(annotstore.ExternalRoot())) {
		t.Fatalf("expected external annotation stored under %s, got: %s", annotstore.ExternalRoot(), sidecar)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mdmygo")); !os.IsNotExist(err) {
		t.Fatalf("expected NO .mdmygo folder created in external document dir %s, got err=%v", dir, err)
	}

	loaded, err := Load(docPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(loaded) != 3 {
		t.Fatalf("expected 3 loaded notes, got %d", len(loaded))
	}

	// 在论文顶部插入 3 行新摘要后，验证 Reconcile 自动校正段落高亮偏移、公式行号与代码行号
	shiftedDoc := "Abstract line 1\nAbstract line 2\n\n" + origDoc
	if !Reconcile(loaded, shiftedDoc) {
		t.Fatalf("expected Reconcile to report shift changes")
	}
	if got := shiftedDoc[loaded[0].StartOffset:loaded[0].EndOffset]; got != "self-attention" {
		t.Fatalf("text highlight drift not reconciled: got %q", got)
	}
	if loaded[0].Line != 5 {
		t.Fatalf("expected text note line shifted to 5, got %d", loaded[0].Line)
	}
	if loaded[1].Line != 7 {
		t.Fatalf("expected math note line shifted to 7, got %d", loaded[1].Line)
	}
	if loaded[2].Line != 11 {
		t.Fatalf("expected code note line shifted to 11, got %d", loaded[2].Line)
	}

	// 清空保存时自动删除空伴生文件
	if err := Save(docPath, nil); err != nil {
		t.Fatalf("clear Save failed: %v", err)
	}
	if _, err := os.Stat(sidecar); !os.IsNotExist(err) {
		t.Fatalf("expected sidecar removed when notes empty")
	}
}

func TestAnnotationsMoveCopyAndLegacyMigration(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "paper.md")
	content := "# Paper\n\nImportant sentence for testing move and copy recovery.\n"
	if err := os.WriteFile(docPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := Save(docPath, []Note{{
		ID:        "n1",
		Kind:      TargetText,
		Color:     ColorBlue,
		Line:      2,
		Quote:     "Important sentence",
		Body:      "Keep this across moves",
		CreatedAt: now,
		UpdatedAt: now,
	}}); err != nil {
		t.Fatal(err)
	}

	// Move & rename external file -> Load must recover note.
	movedPath := filepath.Join(t.TempDir(), "paper-moved.md")
	if err := os.WriteFile(movedPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(docPath)
	loadedMoved, err := Load(movedPath)
	if err != nil || len(loadedMoved) != 1 || loadedMoved[0].Body != "Keep this across moves" {
		t.Fatalf("expected moved doc to recover notes, got err=%v notes=%+v", err, loadedMoved)
	}

	// Legacy v1 sidecar fallback + migration on Save.
	legacyDir := t.TempDir()
	legacyDoc := filepath.Join(legacyDir, "old.md")
	if err := os.WriteFile(legacyDoc, []byte("# Old\nhello"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyPath := LegacySidecarPath(legacyDoc)
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, []byte(`{"version":1,"notes":[{"id":"leg-1","kind":"text","color":"green","line":1,"body":"legacy note"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	legNotes, err := Load(legacyDoc)
	if err != nil || len(legNotes) != 1 || legNotes[0].Body != "legacy note" {
		t.Fatalf("expected legacy sidecar fallback, got err=%v notes=%+v", err, legNotes)
	}
	if err := Save(legacyDoc, legNotes); err != nil {
		t.Fatal(err)
	}
	if sp := SidecarPath(legacyDoc); !strings.HasPrefix(strings.ToLower(sp), strings.ToLower(annotstore.ExternalRoot())) {
		t.Fatalf("expected migrated save in ExternalRoot, got %s", sp)
	}
}
