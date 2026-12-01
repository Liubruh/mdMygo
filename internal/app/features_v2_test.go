package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/safeguard"

	"github.com/egoist/mygo/ui/editor"
)

func TestHotExitDraftBackupAndRestore(t *testing.T) {
	backupDir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, _ := config.LoadStore(cfgPath)

	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = backupDir

	// 模拟用户在未命名文档中输入重要内容但未按 Ctrl+S 即退出/崩溃
	draftText := "# 灵感草稿\n\n这段内容尚未另存为文件。"
	ctrl.Editor.Buffer.Edit(editor.Edit{Start: 0, End: ctrl.Editor.Buffer.Len(), Text: draftText})
	ctrl.syncBufferToHost()
	ctrl.FlushDraftBackupsSync()

	// 模拟下一次重新启动编辑器（全新空控制器）
	mgr2 := docstore.New(WelcomeMarkdown, "Untitled.md")
	ctrl2 := NewWindowController(mgr2, store, safeguard.New())
	ctrl2.BackupDir = backupDir

	restored := ctrl2.RestoreDraftBackups()
	if restored != 1 {
		t.Fatalf("expected 1 restored draft, got %d", restored)
	}
	if ctrl2.Editor.Buffer.String() != draftText {
		t.Fatalf("restored text mismatch: got %q", ctrl2.Editor.Buffer.String())
	}
}

func TestWorkspaceSearchAndWikiLinkFlow(t *testing.T) {
	ws := t.TempDir()
	noteA := filepath.Join(ws, "Alpha.md")
	noteB := filepath.Join(ws, "Beta.md")
	if err := os.WriteFile(noteA, []byte("# Alpha\n\nKeyword: quantum_flux\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noteB, []byte("# Beta\n\nBack to [[Alpha]]\n\n## 目标章节\nDetails here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	store, _ := config.LoadStore(cfgPath)
	mgr := docstore.New("", "Untitled.md")
	ctrl := NewWindowController(mgr, store, safeguard.New())
	ctrl.BackupDir = t.TempDir()
	ctrl.Sidebar.SetPendingRoot(ws)

	// 1. 测试工作区全局全文搜索（Ctrl+Shift+F）并跳转到命中行
	ctrl.OpenWorkspaceSearch()
	ctrl.SetWorkspaceSearchQuery("quantum_flux")
	if len(ctrl.wsSearchResults) != 1 {
		t.Fatalf("expected 1 workspace search hit, got %d", len(ctrl.wsSearchResults))
	}
	ctrl.jumpToWorkspaceMatch(ctrl.wsSearchResults[0])
	if !strings.EqualFold(filepath.Clean(ctrl.Host.State().Path), filepath.Clean(noteA)) {
		t.Fatalf("expected jump to open Alpha.md, got %q", ctrl.Host.State().Path)
	}

	// 2. 测试反向链接检测（Beta.md 引用了 Alpha.md）
	ctrl.refreshBacklinksIfNeeded(ctrl.currentConfig(), ctrl.activeTab())
	if len(ctrl.backlinks) != 1 || !strings.Contains(ctrl.backlinks[0].RelPath, "Beta.md") {
		t.Fatalf("expected 1 backlink from Beta.md, got %+v", ctrl.backlinks)
	}

	// 3. 测试 [[WikiLink]] 自动补全
	ctrl.Editor.Buffer.Edit(editor.Edit{Start: ctrl.Editor.Buffer.Len(), End: ctrl.Editor.Buffer.Len(), Text: "\n参考 [[Be"})
	ctrl.Editor.Select(ctrl.Editor.Buffer.Len(), ctrl.Editor.Buffer.Len())
	trig, ok := detectActiveWikiLinkQuery(ctrl.activeTab())
	if !ok || trig.query != "Be" {
		t.Fatalf("expected active WikiLink trigger 'Be', got ok=%v trig=%+v", ok, trig)
	}
	cands := ctrl.filterWikiLinkCandidates(trig.query)
	if len(cands) != 1 || cands[0].Name != "Beta" {
		t.Fatalf("expected Beta candidate, got %+v", cands)
	}
	ctrl.executeWikiLinkCompletion(ctrl.activeTab(), trig, cands[0])
	if !strings.Contains(ctrl.Editor.Buffer.String(), "[[Beta]]") {
		t.Fatalf("expected [[Beta]] inserted, got %q", ctrl.Editor.Buffer.String())
	}

	// 4. 测试点击 [[Beta#目标章节]] 跳转打开 Beta.md
	ctrl.OpenMarkdownLink("wikilink:Beta#目标章节")
	if !strings.EqualFold(filepath.Clean(ctrl.Host.State().Path), filepath.Clean(noteB)) {
		t.Fatalf("expected wikilink navigation to open Beta.md, got %q", ctrl.Host.State().Path)
	}
}
