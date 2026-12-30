package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func openExternalTest(t *testing.T, content string) (*WindowController, *docstore.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "live.md")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	ctrl, _, _ := newTestController(t)
	ctrl.BackupDir = dir
	openReadingTestFile(t, ctrl, path)
	return ctrl, ctrl.Host.(*docstore.Manager), path
}

func checkExternalChangesForTest(ctrl *WindowController) (anyReloaded, anyConflict bool) {
	for _, mgr := range ctrl.snapshotDocManagers() {
		reloaded, conflict := ctrl.applyExternalChange(mgr, mgr.ReadExternalChange(true))
		anyReloaded = anyReloaded || reloaded
		anyConflict = anyConflict || conflict
	}
	return
}

func TestExternalExplicitRefreshWithUnchangedMetadata(t *testing.T) {
	ctrl, m, path := openExternalTest(t, "# 旧标题\n")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟上一轮后台检查刚结束，显式刷新仍须立即在后台读盘。
	m.ReadExternalChange(false)
	const disk = "# 新标题\n"
	if err := os.WriteFile(path, []byte(disk), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	ctrl.RefreshExternalChangesAsync()
	deadline := time.Now().Add(2 * time.Second)
	for ctrl.extRefreshBusy.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if ctrl.extRefreshBusy.Load() {
		t.Fatal("async refresh did not finish")
	}
	if !ctrl.Guard.IsHealthy("docstore") || m.Content() != disk || ctrl.Editor.Buffer.String() != disk {
		t.Fatalf("healthy=%v content=%q editor=%q", ctrl.Guard.IsHealthy("docstore"), m.Content(), ctrl.Editor.Buffer.String())
	}
}

func TestExternalUpdateKeepsReadingAndSelectionAcrossPanes(t *testing.T) {
	var src strings.Builder
	src.WriteString("# 外部文件\n\n")
	for i := range 160 {
		fmt.Fprintf(&src, "正文 %03d 的请求号。\n\n", i)
	}
	ctrl, m, path := openExternalTest(t, src.String())
	ctrl.EnsureSplit(SplitHorizontal)
	v := ui.NewTester(ctrl.View, 1250, 760)
	settle := func() {
		for range 6 {
			v.Frame()
		}
	}
	settle()
	left, right := ctrl.Panes[0].activeTab(), ctrl.Panes[1].activeTab()
	buf := left.Editor.Buffer
	if buf != right.Editor.Buffer {
		t.Fatal("expected shared buffer")
	}
	local := strings.Index(buf.String(), "请求号")
	buf.Edit(editor.Edit{Start: local, End: local + len("请求号"), Text: "**请求号**"})
	selectionStart := buf.Offset(editor.Pos{Line: 82})
	left.Editor.Select(selectionStart, selectionStart+len("正文 040"))
	right.Editor.Select(buf.Offset(editor.Pos{Line: 204}), buf.Offset(editor.Pos{Line: 204}))
	settle()
	left.Editor.SetScrollY(left.Editor.LineTop(80) + 4)
	right.Editor.SetScrollY(right.Editor.LineTop(200) + 2)
	settle()
	lpos, rpos := left.readingPosition(), right.readingPosition()
	before := right.Editor.Cursor()
	added := "## 新增章节\n\n"
	next := added + src.String() + "\n## 追加小节\n"
	if err := os.WriteFile(path, []byte(next), 0600); err != nil {
		t.Fatal(err)
	}
	if r, c := checkExternalChangesForTest(ctrl); !r || c {
		t.Fatalf("reload=%v conflict=%v", r, c)
	}
	settle()
	want := strings.Replace(next, "请求号", "**请求号**", 1)
	if m.Content() != want || buf.String() != want || !m.State().Edited {
		t.Fatal("merge did not preserve the local edit exactly once")
	}
	sel := left.Editor.Selection()
	if buf.Slice(sel.Anchor, sel.Head) != "正文 040" || right.Editor.Cursor() != before+len(added) {
		t.Fatalf("selection/caret moved: %+v, %v", sel, right.Editor.CursorPos())
	}
	if lp, rp := left.readingPosition(), right.readingPosition(); lp.TopLine != lpos.TopLine+2 || rp.TopLine != rpos.TopLine+2 {
		t.Fatalf("scroll anchors changed: %d => %d, %d => %d", lpos.TopLine, lp.TopLine, rpos.TopLine, rp.TopLine)
	}
	if len(ctrl.cachedHeadings) != 3 || ctrl.cachedHeadings[2].Title != "追加小节" {
		t.Fatalf("outline stale: %v", ctrl.cachedHeadings)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != next {
		t.Fatal("local draft written without saving")
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Fatal("explicit save lost an edit")
	}
}

func TestExternalOverlapCannotSilentlyOverwrite(t *testing.T) {
	ctrl, m, path := openExternalTest(t, "# 标题\n\n共同内容\n")
	buf := ctrl.Editor.Buffer
	buf.Edit(editor.Edit{Start: buf.Offset(editor.Pos{Line: 2}), End: buf.Len(), Text: "用户笔记\n"})
	ctrl.checkBufferEdited()
	disk := "# 标题\n\nAI 修改后的内容\n"
	if err := os.WriteFile(path, []byte(disk), 0600); err != nil {
		t.Fatal(err)
	}
	if r, c := checkExternalChangesForTest(ctrl); r || !c || !m.State().Conflict {
		t.Fatalf("reload=%v, conflict=%v", r, c)
	}
	if err := ctrl.saveDocument(m.Save); !errors.Is(err, docstore.ErrExternalChange) || !ctrl.Guard.IsHealthy("docstore") {
		t.Fatalf("expected a normal save conflict, got %v", err)
	}
	ctrl.SaveAllModified()
	ctrl.CloseTab(ctrl.ActivePane, ctrl.activePane().ActiveIdx)
	if ctrl.Host != m || !strings.Contains(buf.String(), "用户笔记") {
		t.Fatal("lost unsaved tab")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != disk {
		t.Fatal("auto-save overwrote external content")
	}
	ctrl.FlushDraftBackupsSync()
	reopened, _, _ := newTestController(t)
	reopened.BackupDir = ctrl.BackupDir
	if n := reopened.RestoreDraftBackups(); n != 1 || !reopened.Host.State().Conflict || reopened.Host.Content() != buf.String() {
		t.Fatalf("reopened conflict was lost: n=%d state=%+v", n, reopened.Host.State())
	}
	reopened.SaveAllModified()
	if got, err := os.ReadFile(path); err != nil || string(got) != disk {
		t.Fatal("reopened draft overwrote the disk version")
	}
	if err := m.Revert(); err != nil {
		t.Fatal(err)
	}
	ctrl.ReloadFromHost()
	if m.State().Conflict || buf.String() != disk {
		t.Fatal("manual reload failed")
	}
}
