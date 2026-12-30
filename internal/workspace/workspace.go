// Package workspace 管理工作区目录树扫描、Markdown 文件过滤及独立 HTML 导出。
package workspace

import (
	"bufio"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// Entry 描述工作区文件树中的一个目录或文档节点。
type Entry struct {
	Path  string // 绝对路径
	Name  string // 文件/目录名
	IsDir bool
}

// ignoredDirs 是扫描工作区时默认跳过的目录，避免卡顿或展示无关系统文件。
var ignoredDirs = map[string]bool{
	".git":         true,
	".hg":          true,
	".svn":         true,
	"node_modules": true,
	"vendor":       true,
	".idea":        true,
	".vscode":      true,
	"dist":         true,
	"build":        true,
	"target":       true,
}

// IsPDFFile 判断路径是否为 PDF 文档。
func IsPDFFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".pdf")
}

// IsSupportedDoc 判断路径是否为编辑器支持打开的文档后缀。
func IsSupportedDoc(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".md", ".markdown", ".mdown", ".mkd", ".txt", ".pdf":
		return true
	default:
		return false
	}
}

// IsReadmeFile 判断文件是否为 README 文档（不区分大小写，如 README.md / readme.markdown）。
func IsReadmeFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	ext := strings.ToLower(filepath.Ext(base))
	if ext == "" || ext == ".pdf" || !IsSupportedDoc(base) {
		return false
	}
	stem := strings.TrimSuffix(base, ext)
	return stem == "readme"
}

func isSidebarHiddenAssetDir(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return low == "assets" || strings.HasSuffix(low, ".assets")
}

// ListDirAll 读取指定目录下的全部非隐藏、非忽略子节点（包含代码文件，供「全部」文件视图展示）。
func ListDirAll(dir string) ([]Entry, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var dirs []Entry
	var files []Entry
	for _, it := range items {
		name := it.Name()
		if strings.HasPrefix(name, ".") && name != ".github" {
			continue
		}
		full := filepath.Join(dir, name)
		if it.IsDir() {
			if ignoredDirs[name] || isSidebarHiddenAssetDir(name) {
				continue
			}
			dirs = append(dirs, Entry{Path: full, Name: name, IsDir: true})
			continue
		}
		files = append(files, Entry{Path: full, Name: name, IsDir: false})
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})
	sort.Slice(files, func(i, j int) bool {
		ri, rj := IsReadmeFile(files[i].Name), IsReadmeFile(files[j].Name)
		if ri != rj {
			return ri
		}
		return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
	})
	return append(dirs, files...), nil
}

// NewShallowAllIndex 仅浅扫 root 第 1 层全部非忽略文件与目录（供「全部」视图使用）。
func NewShallowAllIndex(root string) (*TreeIndex, error) {
	if root == "" {
		return nil, fmt.Errorf("empty workspace root")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	list, err := ListDirAll(abs)
	if err != nil {
		return nil, err
	}
	idx := &TreeIndex{
		Root:       abs,
		Entries:    make(map[string]Entry, len(list)+1),
		Children:   make(map[string][]string, 1),
		LoadedDirs: make(map[string]bool, 4),
	}
	idx.Entries[abs] = Entry{Path: abs, Name: filepath.Base(abs), IsDir: true}
	idx.ApplyDirEntries(abs, list)
	return idx, nil
}

// DocMeta 描述从工作区扫描出的文档（特别是 README）及其轻量级元信息。
type DocMeta struct {
	Path        string // 绝对路径
	Root        string // 所属项目根目录
	RelPath     string // 相对项目根目录路径（正斜杠）
	RelDir      string // 相对目录（根目录文件为空串）
	Name        string // 文件名
	Title       string // 提取的首个 H1 标题（若无则为空）
	Subtitle    string // 标题后首句简短摘要（若无则为空）
	IsReadme    bool
	ModTimeUnix int64 // 磁盘最后修改时间（Unix 秒）
}

// ExtractDocSummary 轻量读取文件前 4KB，跳过 YAML Frontmatter 并提取首个 H1 标题、副标题摘要及修改时间。
func ExtractDocSummary(path string) (title, subtitle string, modUnix int64) {
	info, err := os.Stat(path)
	if err == nil {
		modUnix = info.ModTime().Unix()
	}
	if IsPDFFile(path) {
		base := filepath.Base(path)
		return strings.TrimSuffix(base, filepath.Ext(base)), "PDF", modUnix
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", modUnix
	}
	defer f.Close()

	sc := bufio.NewScanner(io.LimitReader(f, 4096))
	lineNo := 0
	inFrontmatter := false
	inCodeFence := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		lineNo++
		if lineNo == 1 && line == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter {
			if line == "---" || line == "..." {
				inFrontmatter = false
			}
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inCodeFence = !inCodeFence
			continue
		}
		if inCodeFence || line == "" {
			continue
		}
		if title == "" {
			if strings.HasPrefix(line, "# ") {
				title = cleanHeadingPreview(strings.TrimSpace(line[2:]))
				continue
			}
		} else if subtitle == "" {
			// 跳过图片、徽章、HTML 标签与纯分割线，取首句可读导语
			if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "![") ||
				strings.HasPrefix(line, "[![") || strings.HasPrefix(line, "<") ||
				strings.HasPrefix(line, "---") || strings.HasPrefix(line, "***") ||
				strings.HasPrefix(line, "|") {
				continue
			}
			sub := cleanHeadingPreview(strings.TrimLeft(line, ">- *"))
			if len([]rune(sub)) > 64 {
				sub = string([]rune(sub)[:64]) + "…"
			}
			subtitle = sub
			break
		}
	}
	return title, subtitle, modUnix
}

func cleanHeadingPreview(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "# ")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "`", "")
	return strings.TrimSpace(s)
}

// ScanReadmes 递归扫描项目根目录下全部 README 文件（跳过 node_modules / .git / target 等目录），
// 自动提取 H1 标题与修改时间，根目录 README 置顶、其余按相对路径升序排列。
func ScanReadmes(root string, limit int) []DocMeta {
	return scanDocsFiltered(root, limit, true, true)
}

// ScanDocs 递归扫描项目根目录下全部支持的文档，供跨项目 Ctrl+P 快速查找与计数使用。
func ScanDocs(root string, limit int, withSummary bool) []DocMeta {
	return scanDocsFiltered(root, limit, false, withSummary)
}

func scanDocsFiltered(root string, limit int, onlyReadme bool, withSummary bool) []DocMeta {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = filepath.Clean(root)
	}
	if limit <= 0 {
		limit = 500
	}
	var out []DocMeta
	_ = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if len(out) >= limit {
			return filepath.SkipAll
		}
		name := d.Name()
		if d.IsDir() {
			if path != absRoot {
				if ignoredDirs[name] || (strings.HasPrefix(name, ".") && name != ".github") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !IsSupportedDoc(name) {
			return nil
		}
		isRM := IsReadmeFile(name)
		if onlyReadme && !isRM {
			return nil
		}
		rel, rerr := filepath.Rel(absRoot, path)
		if rerr != nil {
			rel = name
		}
		relSlash := filepath.ToSlash(rel)
		relDir := ""
		if idx := strings.LastIndex(relSlash, "/"); idx >= 0 {
			relDir = relSlash[:idx]
		}
		meta := DocMeta{
			Path:     filepath.Clean(path),
			Root:     absRoot,
			RelPath:  relSlash,
			RelDir:   relDir,
			Name:     name,
			IsReadme: isRM,
		}
		if withSummary {
			meta.Title, meta.Subtitle, meta.ModTimeUnix = ExtractDocSummary(path)
		} else if info, serr := d.Info(); serr == nil {
			meta.ModTimeUnix = info.ModTime().Unix()
		}
		out = append(out, meta)
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if onlyReadme {
			iRoot := out[i].RelDir == ""
			jRoot := out[j].RelDir == ""
			if iRoot != jRoot {
				return iRoot
			}
		} else if out[i].IsReadme != out[j].IsReadme {
			return out[i].IsReadme
		}
		return strings.ToLower(out[i].RelPath) < strings.ToLower(out[j].RelPath)
	})
	return out
}

// ListDir 读取指定目录下的直接子节点（文件夹优先，其次支持的 Markdown/文本文件，按名称升序）。
func ListDir(dir string) ([]Entry, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var dirs []Entry
	var files []Entry
	for _, it := range items {
		name := it.Name()
		if strings.HasPrefix(name, ".") && name != ".github" {
			continue
		}
		full := filepath.Join(dir, name)
		if it.IsDir() {
			if ignoredDirs[name] || isSidebarHiddenAssetDir(name) {
				continue
			}
			dirs = append(dirs, Entry{Path: full, Name: name, IsDir: true})
			continue
		}
		if IsSupportedDoc(name) {
			files = append(files, Entry{Path: full, Name: name, IsDir: false})
		}
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})
	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
	})
	return append(dirs, files...), nil
}

// TreeIndex 缓存工作区目录结构，供 ui.Outline 按需懒加载或全量渲染使用。
type TreeIndex struct {
	Root       string
	Entries    map[string]Entry    // path -> Entry
	Children   map[string][]string // dirPath -> child paths
	LoadedDirs map[string]bool     // 已扫描过直接子节点的目录集合（用于按需懒加载）
}

// NewShallowIndex 仅浅扫 root 根目录第 1 层（耗时通常 <1ms），子目录留待用户展开时按需懒加载。
func NewShallowIndex(root string) (*TreeIndex, error) {
	if root == "" {
		return nil, fmt.Errorf("empty workspace root")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	list, err := ListDir(abs)
	if err != nil {
		return nil, err
	}
	idx := &TreeIndex{
		Root:       abs,
		Entries:    make(map[string]Entry, len(list)+1),
		Children:   make(map[string][]string, 1),
		LoadedDirs: make(map[string]bool, 4),
	}
	idx.Entries[abs] = Entry{Path: abs, Name: filepath.Base(abs), IsDir: true}
	idx.ApplyDirEntries(abs, list)
	return idx, nil
}

// IsDirLoaded 返回指定目录的直接子节点是否已完成扫描。
func (idx *TreeIndex) IsDirLoaded(dir string) bool {
	if idx == nil || idx.LoadedDirs == nil {
		return false
	}
	return idx.LoadedDirs[filepath.Clean(dir)]
}

// ApplyDirEntries 将指定目录新扫描出的直接子节点合并到索引中，并标记该目录已加载。
func (idx *TreeIndex) ApplyDirEntries(dir string, list []Entry) {
	if idx == nil {
		return
	}
	cleanDir := filepath.Clean(dir)
	if idx.Entries == nil {
		idx.Entries = make(map[string]Entry)
	}
	if idx.Children == nil {
		idx.Children = make(map[string][]string)
	}
	if idx.LoadedDirs == nil {
		idx.LoadedDirs = make(map[string]bool)
	}
	childPaths := make([]string, 0, len(list))
	for _, e := range list {
		idx.Entries[e.Path] = e
		childPaths = append(childPaths, e.Path)
	}
	if len(childPaths) > 0 {
		idx.Children[cleanDir] = childPaths
	} else {
		delete(idx.Children, cleanDir)
	}
	idx.LoadedDirs[cleanDir] = true
}

// BuildIndex 扫描 root 目录（带最大深度与节点数保护，防止超大目录阻塞 UI）。
func BuildIndex(root string, maxDepth, maxNodes int) (*TreeIndex, error) {
	if root == "" {
		return nil, fmt.Errorf("empty workspace root")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if maxDepth <= 0 {
		maxDepth = 5
	}
	if maxNodes <= 0 {
		maxNodes = 2000
	}
	idx := &TreeIndex{
		Root:       abs,
		Entries:    make(map[string]Entry),
		Children:   make(map[string][]string),
		LoadedDirs: make(map[string]bool),
	}
	idx.Entries[abs] = Entry{Path: abs, Name: filepath.Base(abs), IsDir: true}

	count := 0
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > maxDepth || count >= maxNodes {
			return
		}
		list, err := ListDir(dir)
		if err != nil {
			return
		}
		childPaths := make([]string, 0, len(list))
		for _, e := range list {
			if count >= maxNodes {
				break
			}
			count++
			idx.Entries[e.Path] = e
			childPaths = append(childPaths, e.Path)
			if e.IsDir {
				walk(e.Path, depth+1)
			}
		}
		if len(childPaths) > 0 {
			idx.Children[dir] = childPaths
		}
		idx.LoadedDirs[filepath.Clean(dir)] = true
	}
	walk(abs, 1)
	return idx, nil
}

// ExportHTML 将 Markdown 源码渲染为带有类 Typora 纸感排版样式的独立 HTML 字符串。
func ExportHTML(title, markdownSrc string) string {
	doc := parser.New(parser.Default | parser.ExtDollarMath)
	doc.Set(markdownSrc)
	body := doc.HTML()
	if strings.TrimSpace(title) == "" {
		title = "Untitled"
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8" />
<meta name="viewport" content="width=device-width, initial-scale=1.0" />
<title>%s</title>
<style>
  :root { color-scheme: light dark; }
  body {
    max-width: 740px;
    max-width: min(44ic, 740px);
    margin: 40px auto;
    padding: 0 28px 64px;
    font-family: "Inter", -apple-system, BlinkMacSystemFont, "Segoe UI Variable Text", "Segoe UI", "PingFang SC", "Microsoft YaHei UI", "Microsoft YaHei", sans-serif;
    font-size: 16px;
    line-height: 1.7;
    font-kerning: normal;
    text-autospace: normal;
    -webkit-font-smoothing: antialiased;
    color: #24292f;
    background: #ffffff;
  }
  p { margin: 0 0 0.85em; text-wrap: pretty; }
  ul, ol { margin: 0 0 0.9em; padding-left: 1.6em; }
  li { margin: 0.25em 0; text-wrap: pretty; }
  h1, h2, h3, h4, h5, h6 { font-weight: 600; text-wrap: balance; margin-bottom: 0.4em; }
  body > h1:first-child, body > h2:first-child { margin-top: 0; }
  h1 { font-size: 1.75em; font-weight: 700; line-height: 1.25; letter-spacing: -0.025em; margin-top: 1.6em; }
  h2 { font-size: 1.38em; font-weight: 700; line-height: 1.30; letter-spacing: -0.018em; margin-top: 1.8em; }
  h3 { font-size: 1.18em; font-weight: 600; line-height: 1.35; letter-spacing: -0.01em; margin-top: 1.5em; }
  h4 { font-size: 1.06em; font-weight: 600; line-height: 1.40; margin-top: 1.35em; }
  h5, h6 { font-size: 1em; font-weight: 600; line-height: 1.45; margin-top: 1.2em; color: #57606a; }
  code { background: #f3f4f6; padding: 0.15em 0.4em; border-radius: 4px; font-size: 0.875em; font-family: "Cascadia Code", "JetBrains Mono", Consolas, monospace; }
  pre { background: #f6f8fa; padding: 14px 16px; border-radius: 8px; font-size: 0.875em; line-height: 1.58; overflow-x: auto; }
  pre code { background: transparent; padding: 0; font-size: 1em; }
  blockquote { margin: 1em 0; padding: 0.2em 1em; border-left: 4px solid #d0d7de; color: #57606a; }
  blockquote p:last-child { margin-bottom: 0; }
  table { border-collapse: collapse; width: 100%%; margin: 1em 0; font-variant-numeric: tabular-nums; }
  th, td { border: 1px solid #d0d7de; padding: 6px 12px; text-align: left; }
  img { max-width: 100%%; border-radius: 6px; }
  hr { border: none; border-top: 1px solid #d8dee4; margin: 2em 0; }
  @media (prefers-color-scheme: dark) {
    body { color: #e6edf3; background: #16181d; }
    h5, h6 { color: #9ea7b3; }
    code, pre { background: #21262d; }
    blockquote { border-left-color: #444c56; color: #9ea7b3; }
    th, td { border-color: #30363d; }
  }
</style>
</head>
<body>
%s
</body>
</html>
`, html.EscapeString(title), body)
}

// WriteExportHTML 将导出的 HTML 原子写入目标路径。
func WriteExportHTML(destPath, title, markdownSrc string) error {
	content := ExportHTML(title, markdownSrc)
	return os.WriteFile(destPath, []byte(content), 0o644)
}
