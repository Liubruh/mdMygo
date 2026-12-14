package workspace

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Liubruh/mdMygo/internal/annotstore"
)

// UnusedAssetsReport 汇总工作区 assets/ 目录下的未引用冗余图片扫描结果。
type UnusedAssetsReport struct {
	TotalAssets int
	UnusedPaths []string
	TotalBytes  int64
}

var (
	reAssetMdLink   = regexp.MustCompile(`!?\[[^\]]*\]\(([^)\r\n]+)\)`)
	reAssetHTMLSrc  = regexp.MustCompile(`(?i)\bsrc\s*=\s*(?:"([^"]+)"|'([^']+)')`)
	reAssetWikiLink = regexp.MustCompile(`!?\[\[([^\]\|\#\r\n]+)`)
)

func isImageAssetExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".avif":
		return true
	default:
		return false
	}
}

func isInAssetsDir(absRoot, path string) bool {
	rel, err := filepath.Rel(absRoot, path)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	// 检查路径的任意祖先目录名是否为 assets 或 *.assets（如 Typora 的 note.assets）
	for i := 0; i < len(parts)-1; i++ {
		low := strings.ToLower(parts[i])
		if low == "assets" || strings.HasSuffix(low, ".assets") {
			return true
		}
	}
	return false
}

// FindUnusedAssets 扫描工作区下所有 assets/（及 *.assets/）目录中的图片文件，
// 并与全部 Markdown/文本/HTML 文档中的图片与链接引用交叉比对，找出未被任何文档引用的冗余图片。
func FindUnusedAssets(root string) (UnusedAssetsReport, error) {
	var rep UnusedAssetsReport
	if strings.TrimSpace(root) == "" {
		return rep, nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return rep, err
	}

	type assetEntry struct {
		path string
		size int64
	}
	var assets []assetEntry
	var docFiles []string

	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot {
				// 允许扫描 .mdmygo 伴生批注目录，确保粘贴在论文注释里的图片不会被误判为未引用图片
				if ignoredDirs[name] || (strings.HasPrefix(name, ".") && name != ".github" && name != ".mdmygo") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		slashPath := filepath.ToSlash(strings.ToLower(path))
		isV2LibAnnot := ext == ".json" && strings.Contains(slashPath, "/.mdmygo/annotations/")
		if !IsPDFFile(path) && (IsSupportedDoc(path) || ext == ".html" || ext == ".htm" || strings.HasSuffix(slashPath, ".notes.json") || isV2LibAnnot) {
			docFiles = append(docFiles, path)
			return nil
		}
		if isImageAssetExt(ext) && isInAssetsDir(absRoot, path) {
			var sz int64
			if info, err := d.Info(); err == nil {
				sz = info.Size()
			}
			assets = append(assets, assetEntry{path: path, size: sz})
		}
		return nil
	})
	if err != nil {
		return rep, err
	}
	rep.TotalAssets = len(assets)
	if len(assets) == 0 {
		return rep, nil
	}

	seenDoc := make(map[string]bool, len(docFiles))
	for _, p := range docFiles {
		seenDoc[strings.ToLower(filepath.Clean(p))] = true
	}
	for _, p := range annotstore.AnnotationFilesForRoot(absRoot) {
		k := strings.ToLower(filepath.Clean(p))
		if !seenDoc[k] {
			seenDoc[k] = true
			docFiles = append(docFiles, p)
		}
	}

	// 收集所有文档中被引用的路径（绝对路径小写规范化 + 文件名小写，双保险防误删）
	usedAbs := make(map[string]bool, len(assets))
	usedBase := make(map[string]bool, len(assets))
	recordRef := func(docDir, raw string) {
		s := strings.TrimSpace(raw)
		if s == "" {
			return
		}
		if strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">") {
			s = strings.TrimSpace(s[1 : len(s)-1])
		}
		// 裁剪可选标题 "title"
		if idx := strings.IndexAny(s, " \t"); idx > 0 {
			tail := strings.TrimSpace(s[idx:])
			if strings.HasPrefix(tail, `"`) || strings.HasPrefix(tail, `'`) {
				s = strings.TrimSpace(s[:idx])
			}
		}
		low := strings.ToLower(s)
		if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "data:") {
			return
		}
		if hash := strings.IndexAny(s, "#?"); hash >= 0 {
			s = s[:hash]
		}
		if dec, err := url.PathUnescape(s); err == nil && dec != "" {
			s = dec
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		usedBase[strings.ToLower(filepath.Base(filepath.FromSlash(s)))] = true
		cand := filepath.FromSlash(s)
		if !filepath.IsAbs(cand) {
			if abs, err := filepath.Abs(filepath.Join(docDir, cand)); err == nil {
				usedAbs[strings.ToLower(filepath.Clean(abs))] = true
			}
			if abs, err := filepath.Abs(filepath.Join(absRoot, cand)); err == nil {
				usedAbs[strings.ToLower(filepath.Clean(abs))] = true
			}
		} else {
			usedAbs[strings.ToLower(filepath.Clean(cand))] = true
		}
	}

	for _, docPath := range docFiles {
		data, err := os.ReadFile(docPath)
		if err != nil {
			continue
		}
		src := string(data)
		docDir := filepath.Dir(docPath)
		for _, sub := range reAssetMdLink.FindAllStringSubmatch(src, -1) {
			if len(sub) >= 2 {
				recordRef(docDir, sub[1])
			}
		}
		for _, sub := range reAssetHTMLSrc.FindAllStringSubmatch(src, -1) {
			if len(sub) >= 3 {
				if sub[1] != "" {
					recordRef(docDir, sub[1])
				} else if sub[2] != "" {
					recordRef(docDir, sub[2])
				}
			}
		}
		for _, sub := range reAssetWikiLink.FindAllStringSubmatch(src, -1) {
			if len(sub) >= 2 {
				recordRef(docDir, sub[1])
			}
		}
	}

	for _, a := range assets {
		normAbs := strings.ToLower(filepath.Clean(a.path))
		normBase := strings.ToLower(filepath.Base(a.path))
		if usedAbs[normAbs] || usedBase[normBase] {
			continue
		}
		rep.UnusedPaths = append(rep.UnusedPaths, a.path)
		rep.TotalBytes += a.size
	}
	sort.Strings(rep.UnusedPaths)
	return rep, nil
}
