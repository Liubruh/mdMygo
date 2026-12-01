package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportHTMLWithOptionsSelfContained(t *testing.T) {
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 最小合法 PNG 头字节用于校验 Base64 编码
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0D}
	if err := os.WriteFile(filepath.Join(assetsDir, "shot.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	md := strings.Join([]string{
		"---",
		"title: 导出测试",
		"tags: [Go, Markdown]",
		"---",
		"",
		"# 第一章 概览",
		"",
		"行内公式 $E = mc^2$ 与图片 ![截图](assets/shot.png)。",
		"",
		"$$",
		`\frac{1}{2}`,
		"$$",
		"",
		"> [!WARNING]",
		"> 注意检查备份。",
		"",
		"```mermaid",
		"graph LR",
		"  A --> B",
		"```",
		"",
		"## 1.1 子节",
	}, "\n")

	htmlOut := ExportHTMLWithOptions(md, ExportOptions{
		Title:       "导出测试",
		BaseDir:     dir,
		EmbedImages: true,
		IncludeTOC:  true,
		DarkTheme:   true,
		RenderMermaid: func(src string) string {
			if strings.Contains(src, "A --> B") {
				return `<svg data-test="mermaid"></svg>`
			}
			return ""
		},
	})

	checks := []string{
		`data-theme="dark"`,
		`class="fm-card"`,
		`Go`,
		`<math xmlns="http://www.w3.org/1998/Math/MathML"`,
		`<mfrac>`,
		`data:image/png;base64,`,
		`<svg data-test="mermaid"></svg>`,
		`alert-warning`,
		`<nav class="toc no-print"`,
		`id="`,
		`@media print`,
		`break-inside: avoid`,
	}
	for _, want := range checks {
		if !strings.Contains(htmlOut, want) {
			t.Fatalf("exported HTML missing %q", want)
		}
	}
}

func TestFindUnusedAssets(t *testing.T) {
	root := t.TempDir()
	assetsDir := filepath.Join(root, "assets")
	noteAssetsDir := filepath.Join(root, "sub", "note.assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(noteAssetsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeFile := func(p, body string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeFile(filepath.Join(assetsDir, "used_md.png"), "12345")
	writeFile(filepath.Join(assetsDir, "used_html.jpg"), "12345")
	writeFile(filepath.Join(assetsDir, "used_wiki.svg"), "12345")
	orphan1 := filepath.Join(assetsDir, "orphan1.png")
	orphan2 := filepath.Join(noteAssetsDir, "orphan2.webp")
	writeFile(orphan1, "1234567890")
	writeFile(orphan2, "12345")

	writeFile(filepath.Join(root, "index.md"), strings.Join([]string{
		"![a](assets/used_md.png)",
		`<img src="./assets/used_html.jpg" />`,
		"![[used_wiki.svg]]",
	}, "\n"))

	rep, err := FindUnusedAssets(root)
	if err != nil {
		t.Fatalf("FindUnusedAssets error: %v", err)
	}
	if rep.TotalAssets != 5 {
		t.Fatalf("expected 5 total assets, got %d", rep.TotalAssets)
	}
	if len(rep.UnusedPaths) != 2 {
		t.Fatalf("expected 2 unused assets, got %v", rep.UnusedPaths)
	}
	if rep.TotalBytes != 15 {
		t.Fatalf("expected 15 unused bytes, got %d", rep.TotalBytes)
	}
}
