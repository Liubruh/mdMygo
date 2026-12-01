package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Liubruh/mdMygo/internal/config"

	"github.com/egoist/mygo/ui"
)

func TestMultiProjectWorkspaceReadmeViewReadingShelfAndQuickFinder(t *testing.T) {
	ctrl, store, _ := newTestController(t)

	wsBase := t.TempDir()
	proj1 := filepath.Join(wsBase, "rust-ledger")
	proj2 := filepath.Join(wsBase, "ml-notes")

	mustWrite := func(base, rel, content string) string {
		full := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return full
	}

	p1RootRM := mustWrite(proj1, "README.md", "# Rust Ledger\n\n纯文本复式记账工具。\n\n## 安装\n\ncargo install\n")
	p1CoreRM := mustWrite(proj1, "crates/core/README.md", "# Ledger Core Engine\n\n账户模型与分录校验。\n"+strings.Repeat("\n普通段落正文。\n", 40))
	mustWrite(proj1, "main.rs", "fn main() {}\n")
	p2RootRM := mustWrite(proj2, "README.md", "# ML Notes\n\n机器学习笔记总览。\n")
	p2TransRM := mustWrite(proj2, "transformer/README.md", "# Transformer Architecture\n\nAttention 与位置编码推导。\n")

	// 1. 多项目工作区：依次挂载两个项目文件夹
	ctrl.AddProjectFolder(proj1)
	ctrl.AddProjectFolder(proj2)
	cfg1 := store.Get()
	if roots := cfg1.ActiveWorkspaceRoots(); len(roots) != 2 {
		t.Fatalf("expected 2 active workspace roots, got %v", roots)
	}

	tester := ui.NewTester(ctrl.View, 1200, 780)
	tester.Frame()

	// 2. 切换至「README」平铺视图：两个项目下同名 README 通过目录 + H1 标题清晰区分
	ctrl.SetFileViewMode(config.FileViewReadme)
	tester.Frame()
	if !tester.HasText("rust-ledger") || !tester.HasText("ml-notes") {
		t.Fatalf("expected both project headers visible in multi-root sidebar")
	}
	if !tester.HasText("crates/core") || !tester.HasText("Ledger Core Engine") {
		t.Fatalf("expected flattened README row with rel dir and H1 title for crates/core")
	}
	if !tester.HasText("transformer") || !tester.HasText("Transformer Architecture") {
		t.Fatalf("expected flattened README row with rel dir and H1 title for transformer")
	}

	// 3. 切换至「全部」视图：能看见非 Markdown 代码文件 main.rs
	ctrl.SetFileViewMode(config.FileViewAll)
	tester.Frame()
	if !tester.HasText("main.rs") {
		t.Fatalf("expected non-markdown file main.rs visible in FileViewAll mode")
	}

	// 4. 阅读架：加入在读/参考分组、拖拽移动、进度恢复提示条
	ctrl.SetFileViewMode(config.FileViewReadme)
	ctrl.ToggleReadingShelf(p1CoreRM, "")
	ctrl.AddToReadingShelf(p2TransRM, "", config.ShelfGroupRef)
	ctrl.updateConfig(func(c *config.Config) {
		c.UpdateReadingProgress(p1CoreRM, "Ledger Core Engine", 260, 42, time.Now().Unix()-3600)
	})
	tester.Frame()
	if !tester.HasText("阅读架") || !tester.HasText("42%") || !tester.HasText("在读 · 1") || !tester.HasText("参考 · 1") {
		t.Fatalf("expected reading shelf with two groups and 42%% progress badge")
	}

	// 打开阅读架中未读完的文档应弹出「上次读到 42% · 继续阅读」浮动条，且不冲掉多项目工作区
	if err := ctrl.OpenFileInPlace(p1CoreRM); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if len(ctrl.Sidebar.ProjectRoots()) != 2 {
		t.Fatalf("expected multi-root workspace preserved after opening shelf doc, got %v", ctrl.Sidebar.ProjectRoots())
	}
	if !tester.HasText("上次读到 42%") || !tester.HasText("继续阅读") {
		t.Fatalf("expected resume reading banner when opening shelf doc with saved progress")
	}
	ctrl.ApplyResumeReading()
	tester.Frame()
	if tester.HasText("上次读到 42%") {
		t.Fatalf("expected resume reading banner dismissed after ApplyResumeReading")
	}
	if ctrl.Editor.ScrollY() < 100 {
		t.Fatalf("expected ScrollY restored near saved offset, got %v", ctrl.Editor.ScrollY())
	}

	// 5. Ctrl+P 跨项目快速查找：支持 @项目名、Tab 仅 README 与 Ctrl+D 一键加入阅读架
	ctrl.OpenQuickOpenPalette()
	tester.Frame()
	if !ctrl.QuickFinderOpen || !tester.HasText("★ 阅读架") {
		t.Fatalf("expected QuickFinderOpen with reading shelf section")
	}

	// 输入 @ml transformer 过滤出 ml-notes 下的 Transformer README
	ctrl.qfQuery = "@ml transformer"
	tester.Frame()
	_, flat, projPrefix := ctrl.buildQuickFinderGroups(store.Get())
	if projPrefix != "ml" || len(flat) != 1 || !strings.EqualFold(filepath.Clean(flat[0].Path), filepath.Clean(p2TransRM)) {
		t.Fatalf("expected @ml transformer to match transformer/README.md, got prefix=%q flat=%+v", projPrefix, flat)
	}

	// 输入 @rust rust 并按 Ctrl+D 将 rust-ledger 根 README 加入阅读架（不关闭浮层）
	ctrl.qfQuery = "@rust 复式记账"
	tester.Frame()
	tester.Key(ui.Ctrl, ui.KeyD)
	tester.Frame()
	if !ctrl.QuickFinderOpen {
		t.Fatalf("expected Ctrl+D inside QuickFinder to keep overlay open")
	}
	cfgAfterD := store.Get()
	if _, item := cfgAfterD.FindReadingShelfItem(p1RootRM); item == nil {
		t.Fatalf("expected Ctrl+D in QuickFinder to add %s to reading shelf", p1RootRM)
	}
	ctrl.CloseQuickFinder()
	tester.Frame()

	// 6. 多项目跨仓库全文搜索：同时命中两个项目并带项目名前缀
	ctrl.SetWorkspaceSearchQuery("README")
	if len(ctrl.wsSearchResults) == 0 {
		// 搜索中文正文关键词验证两个项目同时命中
		ctrl.SetWorkspaceSearchQuery("工具")
	}
	ctrl.SetWorkspaceSearchQuery("与")
	hasP1, hasP2 := false, false
	for _, m := range ctrl.wsSearchResults {
		if strings.HasPrefix(m.RelPath, "rust-ledger/") {
			hasP1 = true
		}
		if strings.HasPrefix(m.RelPath, "ml-notes/") {
			hasP2 = true
		}
	}
	if !hasP1 || !hasP2 {
		t.Fatalf("expected multi-root workspace search hits from both projects, got %+v", ctrl.wsSearchResults)
	}
	_ = p2RootRM
}
