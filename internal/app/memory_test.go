package app

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/safeguard"

	"github.com/egoist/mygo/ui/editor"
)

func TestSyncMemoryLimitSwitchesBetweenMarkdownAndPDF(t *testing.T) {
	prevLimit := debug.SetMemoryLimit(-1)
	memPolicyMu.Lock()
	prevManaged, prevCurrent := managedMemLimit, currentMemLimit
	managedMemLimit = true
	currentMemLimit = 0
	memPolicyMu.Unlock()
	defer func() {
		memPolicyMu.Lock()
		managedMemLimit, currentMemLimit = prevManaged, prevCurrent
		memPolicyMu.Unlock()
		debug.SetMemoryLimit(prevLimit)
	}()

	SyncMemoryLimit(true)
	if got := debug.SetMemoryLimit(-1); got != pdfMemLimitBytes {
		t.Fatalf("expected PDF memory limit %d, got %d", pdfMemLimitBytes, got)
	}
	SyncMemoryLimit(false)
	if got := debug.SetMemoryLimit(-1); got != markdownMemLimitBytes {
		t.Fatalf("expected Markdown memory limit %d, got %d", markdownMemLimitBytes, got)
	}
}

func TestMarkdownTabSwitchAndCloseTrimMemorySafely(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "one.md")
	f2 := filepath.Join(dir, "two.md")
	initial := "```go\nold()\n```\n"
	if err := os.WriteFile(f1, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("# Two\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := config.LoadStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(docstore.New("", "Untitled.md"), store, safeguard.New())
	ctrl.BackupDir = t.TempDir()

	if err := ctrl.OpenFileInPlace(f1); err != nil {
		t.Fatal(err)
	}
	tab1 := ctrl.Panes[0].Tabs[0]
	sess := tab1.LiveUI.EnsureCodeSession(0, "go", "old()\n")
	sess.State.Buffer.Edit(editor.Edit{Start: 0, End: sess.State.Buffer.Len(), Text: "updated()"})
	// Mark another idle session on line 99 so TrimMemory should remove it while keeping line 0 active or flushing first.
	tab1.LiveUI.CodeLine = 99
	tab1.LiveUI.EnsureCodeSession(10, "go", "idle()\n")

	if err := ctrl.OpenFileInNewTab(f2); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tab1.Editor.Buffer.String(), "updated()") {
		t.Fatalf("expected unsynced code session flushed before TrimMemory on tab switch, got %q", tab1.Editor.Buffer.String())
	}
	if _, hasIdle := tab1.LiveUI.CodeSessions[10]; hasIdle {
		t.Fatalf("expected idle CodeSession trimmed when switching away from tab 1")
	}

	ctrl.qfDocs = []qfDocEntry{{Path: f1, Title: "One"}}
	ctrl.qfLoading = true
	prevGen := ctrl.qfGen
	ctrl.CloseQuickFinder()
	if ctrl.qfDocs != nil || ctrl.qfLoading || ctrl.qfGen == prevGen {
		t.Fatalf("expected CloseQuickFinder to release qfDocs, clear loading, and bump qfGen")
	}

	ctrl.CloseTab(0, 0)
	if len(tab1.LiveUI.CodeSessions) != 0 {
		t.Fatalf("expected closed tab CodeSessions reset")
	}
	livepreview.TrimImageCache(0)

	// Verify CloseOtherTabs drops GOMEMLIMIT back from PDF limit (448 MiB) to Markdown limit (160 MiB)
	// when closing multiple sibling PDF tabs around an active Markdown tab.
	prevLimit := debug.SetMemoryLimit(-1)
	memPolicyMu.Lock()
	prevManaged, prevCurrent := managedMemLimit, currentMemLimit
	managedMemLimit = true
	currentMemLimit = 0
	memPolicyMu.Unlock()
	defer func() {
		memPolicyMu.Lock()
		managedMemLimit, currentMemLimit = prevManaged, prevCurrent
		memPolicyMu.Unlock()
		debug.SetMemoryLimit(prevLimit)
	}()

	pdf1 := filepath.Join(dir, "a.pdf")
	pdf2 := filepath.Join(dir, "b.pdf")
	_ = os.WriteFile(pdf1, []byte("%PDF-1.4\n%%EOF\n"), 0o644)
	_ = os.WriteFile(pdf2, []byte("%PDF-1.4\n%%EOF\n"), 0o644)
	pt1, err := ctrl.newPDFTab(pdf1)
	if err != nil {
		t.Fatal(err)
	}
	pt2, err := ctrl.newPDFTab(pdf2)
	if err != nil {
		t.Fatal(err)
	}
	if got := debug.SetMemoryLimit(-1); got != pdfMemLimitBytes {
		t.Fatalf("expected PDF memory limit %d after opening PDF tabs, got %d", pdfMemLimitBytes, got)
	}
	ctrl.Panes[0].Tabs = append(ctrl.Panes[0].Tabs, pt1, pt2)
	ctrl.Panes[0].ActiveIdx = 0
	ctrl.CloseOtherTabs(0, 0)
	if pt1.PDF != nil || pt2.PDF != nil {
		t.Fatalf("expected closed PDF tab pointers cleared")
	}
	if got := debug.SetMemoryLimit(-1); got != markdownMemLimitBytes {
		t.Fatalf("expected Markdown memory limit %d after CloseOtherTabs closed all PDFs, got %d", markdownMemLimitBytes, got)
	}
}
