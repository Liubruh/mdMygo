package app

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/search"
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

func TestSplitPaneMirrorDoesNotClobberReadingHistory(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	defer ctrl.DetachWindow()
	dir := t.TempDir()
	docA := readingTestFile(t, dir, "doc-a.md")
	docB := readingTestFile(t, dir, "doc-b.md")
	ctrl.AddToReadingShelf(docA, "", config.ShelfGroupReading)
	openReadingTestFile(t, ctrl, docA)
	renderReadingTestFrames(ctrl)

	wantY := ctrl.Editor.LineTop(42) + 2
	ctrl.Editor.SetScrollY(wantY)
	ctrl.updateConfig(func(c *config.Config) {
		c.UpdateReadingProgress(docA, "Start", wantY, 35, 1000)
	})
	ctrl.rememberReadingPosition(ctrl.activeTab().readingPosition())

	// EnsureSplit mirrors docA into Pane 1 at ScrollY=0 and focuses Pane 1.
	ctrl.EnsureSplit(SplitHorizontal)
	if ctrl.ActivePane != 1 {
		t.Fatalf("expected active pane 1 after EnsureSplit, got %d", ctrl.ActivePane)
	}
	ctrl.Panes[1].activeTab().Editor.SetScrollY(0)

	// 1. Failing to open a missing file must not clobber docA history or shelf progress.
	if err := ctrl.OpenFileInPlace(filepath.Join(dir, "missing.md")); err == nil {
		t.Fatal("expected error opening missing file")
	}
	// 2. Opening a new tab in Pane 1 must not clobber docA history or shelf progress.
	if err := ctrl.OpenFileInNewTab(docB); err != nil {
		t.Fatal(err)
	}
	// 3. Closing Pane 1's docA mirror tab via CloseTab must not clobber docA while Pane 0 holds it.
	ctrl.CloseTab(1, 0)
	// 4. Replacing Pane 1's docB tab or calling NewDocumentInPlace in Pane 1 mirror must preserve docA.
	store.UpdateMemoryOnly(func(c *config.Config) { c.SameFolderOpenMode = config.OpenModeReplace })
	if err := ctrl.OpenFileInSplit(docA, SplitHorizontal); err != nil {
		t.Fatal(err)
	}
	ctrl.Panes[1].activeTab().Editor.SetScrollY(0)
	if err := ctrl.OpenFileInPlace(docB); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.OpenFileInPlace(docA); err != nil {
		t.Fatal(err)
	}
	ctrl.Panes[1].activeTab().Editor.SetScrollY(0)
	ctrl.CloseSplit(1)

	pos, ok := ctrl.readingHistory.Lookup(docA)
	if !ok || pos.TopLine != 43 {
		t.Fatalf("expected docA history preserved at TopLine=43, got ok=%v pos=%+v", ok, pos)
	}
	cfg := store.Get()
	if _, item := cfg.FindReadingShelfItem(docA); item == nil || item.Progress != 35 {
		t.Fatalf("expected ReadingShelf progress preserved at 35, got %+v", item)
	}
}

func TestRestoreSessionWithPDFDoesNotClobberOtherPaneHistory(t *testing.T) {
	backupDir := t.TempDir()
	dir := t.TempDir()
	docA := readingTestFile(t, dir, "shared-pdf-session.md")
	pdfB := writeSamplePDF(t, dir, "extra.pdf")

	ctrl, store, _ := newTestController(t)
	defer ctrl.DetachWindow()
	ctrl.BackupDir = backupDir
	openReadingTestFile(t, ctrl, docA)
	renderReadingTestFrames(ctrl)
	ctrl.Panes[0].activeTab().Editor.SetScrollY(0)
	if err := ctrl.OpenFileInNewTab(pdfB); err != nil {
		t.Fatal(err)
	}
	ctrl.EnsureSplit(SplitHorizontal)
	ctrl.Panes[1] = &EditorPane{ID: 1}
	if err := ctrl.openFileWithMode(1, docA, false); err != nil {
		t.Fatal(err)
	}
	renderReadingTestFrames(ctrl)
	pane1Ed := ctrl.Panes[1].activeTab().Editor
	pane1Ed.SetScrollY(pane1Ed.LineTop(42) + 2)
	ctrl.ActivePane = 1
	ctrl.Panes[0].ActiveIdx = 0
	ctrl.syncActivePointers()
	ctrl.SaveSessionSync()

	restored := NewWindowController(docstore.New("", "Untitled.md"), store, nil)
	defer restored.DetachWindow()
	restored.BackupDir = backupDir
	if got := restored.RestoreSession(); got != 3 {
		t.Fatalf("expected 3 restored tabs, got %d", got)
	}
	pos, ok := restored.readingHistory.Lookup(docA)
	if !ok || pos.TopLine != 43 {
		t.Fatalf("restoring [docA@0, pdfB] in pane 0 clobbered pane 1's docA@43: ok=%v pos=%+v", ok, pos)
	}
}

func TestLargeDocPhaseTwoRestorePositionUnderReplace(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	defer ctrl.DetachWindow()
	store.UpdateMemoryOnly(func(c *config.Config) { c.SameFolderOpenMode = config.OpenModeReplace })
	dir := t.TempDir()
	shortDoc := readingTestFile(t, dir, "short.md")

	var sb strings.Builder
	sb.WriteString("# Large Doc\n\n")
	for i := range 20 {
		sb.WriteString("## Section\n\n```go\n")
		sb.WriteString(strings.Repeat("fmt.Println(\"hello\")\n", 10))
		sb.WriteString("```\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n")
		if i == 15 {
			sb.WriteString("## Target Anchor\n\nTarget paragraph for phase two restore.\n\n")
		}
		sb.WriteString(strings.Repeat("Body text line for large document scrolling.\n\n", 3))
	}
	largeDoc := filepath.Join(dir, "large.md")
	if err := os.WriteFile(largeDoc, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(ctrl.View, 1120, 720)
	openReadingTestFile(t, ctrl, largeDoc)
	for range 6 {
		tester.Frame()
	}
	if !ctrl.activeTab().complexMounted {
		t.Fatal("expected large doc complexMounted=true after frames")
	}
	targetLine := 0
	for i := range ctrl.Editor.Buffer.LineCount() {
		if strings.Contains(ctrl.Editor.Buffer.Line(i), "Target paragraph for phase two restore.") {
			targetLine = i
			break
		}
	}
	if targetLine == 0 {
		t.Fatal("failed to locate target line")
	}
	wantY := ctrl.Editor.LineTop(targetLine) + 2
	ctrl.Editor.SetScrollY(wantY)
	// Replace with short doc so edBounds.H > 40 is already populated before reopening large doc.
	openReadingTestFile(t, ctrl, shortDoc)
	for range 3 {
		tester.Frame()
	}
	openReadingTestFile(t, ctrl, largeDoc)
	for range 8 {
		tester.Frame()
	}
	gotLine := ctrl.activeTab().readingPosition().TopLine
	if gotLine < targetLine || gotLine > targetLine+2 {
		t.Fatalf("large doc Phase-2 restore landed on TopLine=%d, want near %d (ScrollY=%v, wantY=%v)", gotLine, targetLine+1, ctrl.Editor.ScrollY(), wantY)
	}
}

func TestExplicitNavigationOverridesAndDeletePruning(t *testing.T) {
	ctrl, _, _ := newTestController(t)
	defer ctrl.DetachWindow()
	dir := t.TempDir()
	path := readingTestFile(t, dir, "nav.md")
	openReadingTestFile(t, ctrl, path)
	renderReadingTestFrames(ctrl)
	// Save a position far down the document.
	ctrl.Editor.SetScrollY(ctrl.Editor.LineTop(180))
	ctrl.CloseTab(0, 0)

	// 1. Workspace search match jump overrides restored scroll.
	ctrl.jumpToWorkspaceMatch(search.WorkspaceMatch{
		FilePath: path, Line: 1, Start: 0, End: 7, MatchText: "# Start",
	})
	renderReadingTestFrames(ctrl)
	if ctrl.Editor.ScrollY() > 80 {
		t.Fatalf("workspace search jump overridden by history: %v", ctrl.Editor.ScrollY())
	}

	// 2. Backlink match jump overrides restored scroll.
	ctrl.Editor.SetScrollY(ctrl.Editor.LineTop(180))
	ctrl.CloseTab(0, 0)
	ctrl.jumpToBacklinkMatch(search.WorkspaceMatch{
		FilePath: path, Line: 1, Start: 0, End: 7, MatchText: "# Start",
	})
	renderReadingTestFrames(ctrl)
	if ctrl.Editor.ScrollY() > 80 {
		t.Fatalf("backlink jump overridden by history: %v", ctrl.Editor.ScrollY())
	}

	// 3. Annotation jump overrides pending restoreScrollFrames.
	ctrl.Editor.SetScrollY(ctrl.Editor.LineTop(180))
	ctrl.CloseTab(0, 0)
	openReadingTestFile(t, ctrl, path)
	ctrl.jumpToAnnotationTarget(ctrl.activeTab(), annotations.Note{
		ID: "n1", Kind: annotations.TargetText, StartOffset: 0, EndOffset: 7, Line: 0,
	})
	renderReadingTestFrames(ctrl)
	if ctrl.Editor.ScrollY() > 80 {
		t.Fatalf("annotation jump overridden by history: %v", ctrl.Editor.ScrollY())
	}

	// 4. Permanent delete prunes readingHistory.
	ctrl.Editor.SetScrollY(ctrl.Editor.LineTop(180))
	ctrl.CloseTab(0, 0)
	if _, ok := ctrl.readingHistory.Lookup(path); !ok {
		t.Fatal("expected history present before delete")
	}
	if err := ctrl.removePathInWorkspace(path, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := ctrl.readingHistory.Lookup(path); ok {
		t.Fatal("expected readingHistory pruned after permanent delete")
	}
}

func TestReplaceActiveSplitPanePreservesLatestReadingPosition(t *testing.T) {
	ctrl, store, _ := newTestController(t)
	defer ctrl.DetachWindow()
	store.UpdateMemoryOnly(func(c *config.Config) { c.SameFolderOpenMode = config.OpenModeReplace })
	dir := t.TempDir()
	docA := readingTestFile(t, dir, "split-owner-a.md")
	docB := readingTestFile(t, dir, "split-owner-b.md")

	openReadingTestFile(t, ctrl, docA)
	ctrl.EnsureSplit(SplitHorizontal)
	renderReadingTestFrames(ctrl)
	left, right := ctrl.Panes[0].activeTab(), ctrl.Panes[1].activeTab()
	right.Editor.SetScrollY(0)
	left.Editor.SetScrollY(left.Editor.LineTop(42) + 2)

	ctrl.SwitchTab(0, 0)
	if err := ctrl.OpenFileInPlace(docB); err != nil {
		t.Fatal(err)
	}
	pos, ok := ctrl.readingHistory.Lookup(docA)
	if !ok || pos.TopLine != 43 {
		t.Fatalf("replacing active pane discarded docA TopLine=43 while mirror sat at top: ok=%v pos=%+v", ok, pos)
	}

	if err := ctrl.OpenFileInPlace(docA); err != nil {
		t.Fatal(err)
	}
	renderReadingTestFrames(ctrl)
	if pos := ctrl.Panes[0].activeTab().readingPosition(); pos.TopLine != 43 {
		t.Fatalf("reopening docA in pane 0 lost TopLine=43: %+v", pos)
	}

	// Scroll pane 1 first (older seq), then pane 0 deeper (newer seq); closing stale pane 1 must not overwrite.
	right = ctrl.Panes[1].activeTab()
	right.Editor.SetScrollY(right.Editor.LineTop(9) + 2)
	renderReadingTestFrames(ctrl)
	left = ctrl.Panes[0].activeTab()
	left.Editor.SetScrollY(left.Editor.LineTop(79) + 2)
	renderReadingTestFrames(ctrl)
	ctrl.CloseSplit(1)
	if pos, ok := ctrl.readingHistory.Lookup(docA); ok && pos.TopLine == 10 {
		t.Fatalf("closing stale pane 1 overwrote history with older TopLine=10: %+v", pos)
	}
	ctrl.CloseTab(0, 0)
	if pos, ok := ctrl.readingHistory.Lookup(docA); !ok || pos.TopLine != 80 {
		t.Fatalf("closing pane 0 expected TopLine=80 saved, got ok=%v pos=%+v", ok, pos)
	}
}

func TestCaseSensitivePathsDoNotSuppressEachOtherOnLinux(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("case-sensitive filesystem check applies on Linux")
	}
	dir := t.TempDir()
	lowerPDF := writeSamplePDF(t, dir, "book.pdf")
	upperPDF := writeSamplePDF(t, dir, "Book.pdf")
	info1, err := os.Stat(lowerPDF)
	if err != nil {
		t.Fatal(err)
	}
	info2, err := os.Stat(upperPDF)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(info1, info2) {
		t.Skip("filesystem is case-insensitive")
	}
	docC := readingTestFile(t, dir, "c.md")
	docD := readingTestFile(t, dir, "d.md")

	ctrl, store, _ := newTestController(t)
	defer ctrl.DetachWindow()
	ctrl.BackupDir = t.TempDir()
	openReadingTestFile(t, ctrl, lowerPDF)
	if err := ctrl.OpenFileInNewTab(docC); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.OpenFileInSplit(upperPDF, SplitHorizontal); err != nil {
		t.Fatal(err)
	}
	renderReadingTestFrames(ctrl)
	upperTab := ctrl.Panes[1].activeTab()
	upperTab.PDF.Scroll.Y = upperTab.PDF.Scroll.MaxY - 100
	if page, _, _, ok := upperTab.PDF.ReadPosition(); !ok || page != 1 {
		t.Fatalf("expected Book.pdf scrolled to page 2, got ok=%v page=%d", ok, page)
	}

	// Active pane 0 sits on c.md while background tab holds book.pdf; session save must keep Book.pdf.
	ctrl.ActivePane = 0
	ctrl.Panes[0].ActiveIdx = 1
	ctrl.syncActivePointers()
	ctrl.SaveSessionSync()
	if pos, ok := ctrl.readingHistory.Lookup(upperPDF); !ok || pos.PDFPage != 1 {
		t.Fatalf("sessionForSave dropped Book.pdf position due to book.pdf in active pane: ok=%v pos=%+v", ok, pos)
	}

	// Replacing Book.pdf in pane 1 must also keep Book.pdf's departure snapshot.
	store.UpdateMemoryOnly(func(c *config.Config) { c.SameFolderOpenMode = config.OpenModeReplace })
	ctrl.ActivePane = 1
	ctrl.syncActivePointers()
	if err := ctrl.OpenFileInPlace(docD); err != nil {
		t.Fatal(err)
	}
	if pos, ok := ctrl.readingHistory.Lookup(upperPDF); !ok || pos.PDFPage != 1 {
		t.Fatalf("replacing Book.pdf dropped its position due to book.pdf in pane 0: ok=%v pos=%+v", ok, pos)
	}
}
