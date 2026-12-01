package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/docstore"
	"github.com/Liubruh/mdMygo/internal/safeguard"
)

func TestOpenMarkdownLinkAnchorAndRelativeFile(t *testing.T) {
	dir := t.TempDir()
	docA := filepath.Join(dir, "index.md")
	docB := filepath.Join(dir, "target.md")

	contentA := "# 目录\n\n- [跳到文内](#三-模块二鉴权依赖注入与安全体系-auth--security)\n- [跳到外部文件](./target.md#第二节)\n\n## 三、 模块二：鉴权依赖注入与安全体系 (Auth & Security)\n\n正文内容\n"
	contentB := "# 目标文档\n\n第一段\n\n## 第二节\n\n目标内容\n"
	if err := os.WriteFile(docA, []byte(contentA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docB, []byte(contentB), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := config.LoadStore(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	mgr := docstore.New("", "Untitled.md")
	if _, err := mgr.OpenFile(docA); err != nil {
		t.Fatal(err)
	}
	ctrl := NewWindowController(mgr, store, safeguard.New())

	// 1. 测试文件内锚点跳转
	ctrl.OpenMarkdownLink("#三-模块二鉴权依赖注入与安全体系-auth--security")
	if got := ctrl.Editor.CursorPos().Line; got != 5 {
		t.Fatalf("expected anchor jump to line 5, got %d", got)
	}

	// 2. 测试相对路径本地文件 + 锚点组合跳转
	ctrl.OpenMarkdownLink("./target.md#第二节")
	if ctrl.Host == nil || filepath.Clean(ctrl.Host.State().Path) != filepath.Clean(docB) {
		t.Fatalf("expected active document %q, got %+v", docB, ctrl.Host.State().Path)
	}
	if got := ctrl.Editor.CursorPos().Line; got != 4 {
		t.Fatalf("expected cross-file anchor jump to line 4, got %d", got)
	}
}
