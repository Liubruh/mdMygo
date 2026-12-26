package app

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/egoist/mygo/ui"
)

func readingTestFile(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("# Start\n\n"+strings.Repeat("Paragraph for scrolling.\n\n", 240)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func openReadingTestFile(t *testing.T, ctrl *WindowController, path string) {
	t.Helper()
	if err := ctrl.OpenFileInPlace(path); err != nil {
		t.Fatal(err)
	}
}

func renderReadingTestFrames(ctrl *WindowController) {
	tester := ui.NewTester(ctrl.View, 1120, 720)
	for range 6 {
		tester.Frame()
	}
}

func TestAutomaticReadingPositionReopenAndLaunch(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	ctrl.BackupDir = t.TempDir()
	path := readingTestFile(t, t.TempDir(), "long.md")
	openReadingTestFile(t, ctrl, path)
	renderReadingTestFrames(ctrl)
	// 不满 3% 也应恢复，不需要先加入阅读架。
	want := ctrl.Editor.LineTop(6) + 4
	ctrl.Editor.SetScrollY(want)
	ctrl.CloseTab(0, 0)
	openReadingTestFile(t, ctrl, path)
	// 在首帧布局前再次关闭，不应把等待恢复的位置清零。
	ctrl.CloseTab(0, 0)
	openReadingTestFile(t, ctrl, path)
	renderReadingTestFrames(ctrl)
	if got := ctrl.Editor.ScrollY(); math.Abs(got-want) > 1 {
		t.Fatalf("reopened at %v, want %v", got, want)
	}
	if len(store.Get().ReadingShelf) != 0 {
		t.Fatal("reading a file changed shelf membership")
	}
	ctrl.Editor.SetScrollY(ctrl.Editor.LineTop(124) + 5)
	ctrl.SaveSessionSync()

	// 双击启动直接使用已加载的 Host，变更字号后仍应回到原来的段落。
	reloaded, err := config.LoadStore(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	reloaded.UpdateMemoryOnly(func(c *config.Config) { c.FontSize = 22 })
	mgr := docstore.New("", "Untitled.md")
	if _, err := mgr.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	launched := NewWindowController(mgr, reloaded, nil)
	launched.ConfigureLaunch(path, filepath.Dir(path), true)
	renderReadingTestFrames(launched)
	if pos := launched.activeTab().readingPosition(); pos.TopLine != 125 {
		t.Fatalf("launch after font change lost the original line: %+v", pos)
	}
	launched.Editor.SetScrollY(0)
	launched.CloseTab(0, 0)
	openReadingTestFile(t, launched, path)
	renderReadingTestFrames(launched)
	if got := launched.Editor.ScrollY(); got != 0 {
		t.Fatalf("return to top ignored: %v", got)
	}
	launched.DetachWindow()
}

func TestAutomaticReadingPositionReplaceAndJump(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	defer ctrl.DetachWindow()
	store.UpdateMemoryOnly(func(c *config.Config) { c.SameFolderOpenMode = config.OpenModeReplace })
	dir := t.TempDir()
	a := readingTestFile(t, dir, "first.md")
	b := readingTestFile(t, dir, "second.txt")
	openReadingTestFile(t, ctrl, a)
	renderReadingTestFrames(ctrl)
	ctrl.Editor.SetScrollY(900)
	openReadingTestFile(t, ctrl, b)
	renderReadingTestFrames(ctrl)
	if ctrl.Editor.ScrollY() != 0 {
		t.Fatal("new document inherited the replaced tab's scroll")
	}
	ctrl.Editor.SetScrollY(450)
	openReadingTestFile(t, ctrl, a)
	renderReadingTestFrames(ctrl)
	if y := ctrl.Editor.ScrollY(); math.Abs(y-900) > 1 {
		t.Fatalf("lost position in replaced document: %v", y)
	}
	openReadingTestFile(t, ctrl, b)
	renderReadingTestFrames(ctrl)
	if y := ctrl.Editor.ScrollY(); math.Abs(y-450) > 1 {
		t.Fatalf("lost text file position: %v", y)
	}
	ctrl.OpenMarkdownLink("first.md#start")
	renderReadingTestFrames(ctrl)
	if !sameFilePathClean(ctrl.Host.State().Path, a) || ctrl.Editor.ScrollY() > 60 {
		t.Fatalf("explicit heading jump overridden by history: %v", ctrl.Editor.ScrollY())
	}
}

func TestAutomaticReadingPositionPDF(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	defer ctrl.DetachWindow()
	path := writeSamplePDF(t, t.TempDir(), "two-pages.pdf")
	openReadingTestFile(t, ctrl, path)
	renderReadingTestFrames(ctrl)
	pdf := ctrl.activeTab().PDF
	pdf.Scroll.Y = pdf.Scroll.MaxY - 100
	page, offset, _, ok := pdf.ReadPosition()
	if !ok || page != 1 || offset <= 0 {
		t.Fatalf("expected a position on page 2, got %d, %v (max scroll %v)", page+1, offset, pdf.Scroll.MaxY)
	}
	ctrl.CloseTab(0, 0)
	openReadingTestFile(t, ctrl, path)
	if pos := ctrl.activeTab().readingPosition(); !pos.HasPDFPos || pos.PDFPage != page || math.Abs(pos.PDFPageOffset-offset) > .001 {
		t.Fatalf("lost PDF position before first layout: %+v", pos)
	}
	ctrl.CloseTab(0, 0)
	openReadingTestFile(t, ctrl, path)
	pdf = ctrl.activeTab().PDF
	pdf.Zoom = 1.4
	renderReadingTestFrames(ctrl)
	gotPage, gotOffset, _, ok := pdf.ReadPosition()
	if !ok || gotPage != page || math.Abs(gotOffset-offset) > .002 {
		t.Fatalf("reopened PDF at %d, %v; want %d, %v", gotPage, gotOffset, page, offset)
	}
	ctrl.CloseTab(0, 0)
	openReadingTestFile(t, ctrl, path)
	ctrl.activeTab().PDF.JumpToPage(0)
	if pos := ctrl.activeTab().readingPosition(); pos.PDFPage != 0 || pos.PDFPageOffset != 0 {
		t.Fatalf("explicit page jump overridden by history: %+v", pos)
	}
}

func TestAutomaticReadingPositionSplitSession(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	ctrl.BackupDir = t.TempDir()
	path := readingTestFile(t, t.TempDir(), "shared.md")
	openReadingTestFile(t, ctrl, path)
	ctrl.EnsureSplit(SplitHorizontal)
	renderReadingTestFrames(ctrl)
	left, right := ctrl.Panes[0].activeTab(), ctrl.Panes[1].activeTab()
	left.Editor.SetScrollY(left.Editor.LineTop(42) + 1)
	right.Editor.SetScrollY(0)
	ctrl.SwitchTab(0, 0)
	ctrl.SaveSessionSync()

	// 单独打开取活动窗格，同一文件的两个会话标签仍各自恢复，包含位于文首的副本。
	reopened := NewWindowController(docstore.New("", "Untitled.md"), store, nil)
	openReadingTestFile(t, reopened, path)
	renderReadingTestFrames(reopened)
	if pos := reopened.activeTab().readingPosition(); pos.TopLine != 43 {
		t.Fatalf("expected the active pane's line for independent reopen, got %+v", pos)
	}
	session := NewWindowController(docstore.New("", "Untitled.md"), store, nil)
	session.BackupDir = ctrl.BackupDir
	if got := session.RestoreSession(); got != 2 {
		t.Fatalf("expected two tabs, got %d", got)
	}
	renderReadingTestFrames(session)
	left, right = session.Panes[0].activeTab(), session.Panes[1].activeTab()
	if left.readingPosition().TopLine != 43 || right.Editor.ScrollY() != 0 {
		t.Fatalf("split positions conflated: left=%+v right=%+v", left.readingPosition(), right.readingPosition())
	}
}

func TestAutomaticReadingPositionRenameAndReset(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	defer ctrl.DetachWindow()
	dir := t.TempDir()
	path := readingTestFile(t, dir, "draft.md")
	ctrl.AddToReadingShelf(path, "", config.ShelfGroupReading)
	openReadingTestFile(t, ctrl, path)
	renderReadingTestFrames(ctrl)
	ctrl.Editor.SetScrollY(ctrl.Editor.LineTop(ctrl.Editor.Buffer.LineCount()))
	end := ctrl.Editor.ScrollY()
	ctrl.CloseTab(0, 0)
	if err := ctrl.RenamePathInWorkspace(path, "book.md"); err != nil {
		t.Fatal(err)
	}
	if _, ok := ctrl.readingHistory.Lookup(path); ok {
		t.Fatal("stale history after rename")
	}
	path = filepath.Join(dir, "book.md")
	openReadingTestFile(t, ctrl, path)
	renderReadingTestFrames(ctrl)
	if got := ctrl.Editor.ScrollY(); end == 0 || math.Abs(got-end) > 1 {
		t.Fatalf("lost end-of-file position on rename: got %v, want %v", got, end)
	}
	ctrl.ResetReadingProgress(path)
	ctrl.CloseTab(0, 0)
	openReadingTestFile(t, ctrl, path)
	renderReadingTestFrames(ctrl)
	if got := ctrl.Editor.ScrollY(); got != 0 {
		t.Fatalf("reset position came back: %v", got)
	}
}
