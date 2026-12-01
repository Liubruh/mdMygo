package search

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// WorkspaceMatch 描述工作区跨文件全文检索或反向链接中的一条命中记录。
type WorkspaceMatch struct {
	FilePath  string // 文件绝对路径
	RelPath   string // 相对工作区根目录的展示路径（统一正斜杠）
	Line      int    // 1-based 行号
	Col       int    // 1-based 字符列号
	Start     int    // 文件内起始字节偏移
	End       int    // 文件内结束字节偏移
	LineText  string // 裁剪后的上下文行文本预览
	MatchText string // 实际命中的文本片段
}

var wsIgnoredDirs = map[string]bool{
	".git":         true,
	".hg":          true,
	".svn":         true,
	"node_modules": true,
	"vendor":       true,
	".idea":        true,
	".vscode":      true,
	"dist":         true,
	"build":        true,
}

const maxWorkspaceSearchFileBytes = 2 << 20 // 单文件上限 2 MiB，避免超大日志拖慢检索

func isWorkspaceDocFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdown", ".mkd", ".txt":
		return true
	default:
		return false
	}
}

func collectWorkspaceDocFiles(root string, maxFiles int) ([]string, error) {
	if strings.TrimSpace(root) == "" {
		return nil, nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if maxFiles <= 0 {
		maxFiles = 5000
	}
	files := make([]string, 0, 64)
	_ = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot {
				if wsIgnoredDirs[name] || (strings.HasPrefix(name, ".") && name != ".github") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !isWorkspaceDocFile(path) {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Size() > maxWorkspaceSearchFileBytes {
			return nil
		}
		files = append(files, path)
		if len(files) >= maxFiles {
			return fs.SkipAll
		}
		return nil
	})
	return files, nil
}

// SearchWorkspace 并发扫描工作区内所有支持的 Markdown/文本文档，返回带行号与上下文预览的匹配列表。
// 返回值依次为：匹配结果列表、实际扫描的文件数、错误信息（如正则语法无效）。
func SearchWorkspace(root, query string, opts Options, maxResults int) ([]WorkspaceMatch, int, error) {
	if strings.TrimSpace(root) == "" || query == "" {
		return nil, 0, nil
	}
	if opts.Regex {
		if _, err := compileSearchRegexp(query, opts); err != nil {
			return nil, 0, err
		}
	}
	if maxResults <= 0 {
		maxResults = 400
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, 0, err
	}
	files, err := collectWorkspaceDocFiles(absRoot, 5000)
	if err != nil || len(files) == 0 {
		return nil, 0, err
	}

	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	if workers < 1 {
		workers = 1
	}
	if workers > len(files) {
		workers = len(files)
	}

	jobs := make(chan string, len(files))
	for _, f := range files {
		jobs <- f
	}
	close(jobs)

	var (
		mu      sync.Mutex
		results []WorkspaceMatch
		scanned atomic.Int64
		total   atomic.Int64
		wg      sync.WaitGroup
	)

	// 每个文件最多取 40 条，防止单篇巨型文件占满结果列表
	const maxPerFile = 40
	hardLimit := int64(maxResults * 2)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				if total.Load() >= hardLimit {
					return
				}
				data, err := os.ReadFile(path)
				if err != nil {
					continue
				}
				scanned.Add(1)
				src := normalizeLineEndings(string(data))
				ms, err := FindAllWithOptions(src, query, opts)
				if err != nil || len(ms) == 0 {
					continue
				}
				rel, err := filepath.Rel(absRoot, path)
				if err != nil {
					rel = filepath.Base(path)
				}
				rel = filepath.ToSlash(rel)

				local := make([]WorkspaceMatch, 0, min(len(ms), maxPerFile))
				lineStarts := buildLineStarts(src)
				for idx, m := range ms {
					if idx >= maxPerFile {
						break
					}
					lineIdx, lineStart, lineEnd := locateLine(lineStarts, len(src), m.Start)
					col := utf8.RuneCountInString(src[lineStart:m.Start]) + 1
					preview := buildLinePreview(src[lineStart:lineEnd], m.Start-lineStart, m.End-lineStart, 120)
					local = append(local, WorkspaceMatch{
						FilePath:  path,
						RelPath:   rel,
						Line:      lineIdx + 1,
						Col:       col,
						Start:     m.Start,
						End:       m.End,
						LineText:  preview,
						MatchText: src[m.Start:m.End],
					})
				}
				if len(local) > 0 {
					mu.Lock()
					results = append(results, local...)
					mu.Unlock()
					total.Add(int64(len(local)))
				}
			}
		}()
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		li := strings.ToLower(results[i].RelPath)
		lj := strings.ToLower(results[j].RelPath)
		if li != lj {
			return li < lj
		}
		if results[i].Line != results[j].Line {
			return results[i].Line < results[j].Line
		}
		return results[i].Start < results[j].Start
	})
	if len(results) > maxResults {
		results = results[:maxResults]
	}
	return results, int(scanned.Load()), nil
}

// SearchWorkspaces 并发跨多个项目根目录执行全文检索，多项目时自动在 RelPath 前附加项目目录名消歧。
func SearchWorkspaces(roots []string, query string, opts Options, maxResults int) ([]WorkspaceMatch, int, error) {
	var cleanRoots []string
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if abs, err := filepath.Abs(r); err == nil {
			r = abs
		}
		r = filepath.Clean(r)
		dup := false
		for _, prev := range cleanRoots {
			if strings.EqualFold(prev, r) {
				dup = true
				break
			}
		}
		if !dup {
			cleanRoots = append(cleanRoots, r)
		}
	}
	if len(cleanRoots) == 0 || query == "" {
		return nil, 0, nil
	}
	if len(cleanRoots) == 1 {
		return SearchWorkspace(cleanRoots[0], query, opts, maxResults)
	}
	if maxResults <= 0 {
		maxResults = 400
	}
	var all []WorkspaceMatch
	totalScanned := 0
	type matchKey struct {
		path  string
		start int
		end   int
	}
	seenMatch := make(map[matchKey]bool)
	for _, root := range cleanRoots {
		matches, scanned, err := SearchWorkspace(root, query, opts, maxResults)
		if err != nil {
			return nil, 0, err
		}
		totalScanned += scanned
		projName := filepath.Base(root)
		for _, m := range matches {
			key := matchKey{path: strings.ToLower(filepath.Clean(m.FilePath)), start: m.Start, end: m.End}
			if seenMatch[key] {
				continue
			}
			seenMatch[key] = true
			m.RelPath = projName + "/" + m.RelPath
			all = append(all, m)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		li := strings.ToLower(all[i].RelPath)
		lj := strings.ToLower(all[j].RelPath)
		if li != lj {
			return li < lj
		}
		if all[i].Line != all[j].Line {
			return all[i].Line < all[j].Line
		}
		return all[i].Start < all[j].Start
	})
	if len(all) > maxResults {
		all = all[:maxResults]
	}
	return all, totalScanned, nil
}

var (
	reWikiLinkRef = regexp.MustCompile(`\[\[([^\]\|#\r\n]+)(?:#[^\]\|\r\n]*)?(?:\|[^\]\r\n]*)?\]\]`)
	reMdLinkRef   = regexp.MustCompile(`\]\(([^)\r\n]+)\)`)
)

// FindBacklinks 并发扫描工作区内引用 targetPath 的所有双向链接 [[WikiLink]] 与标准 Markdown 相对链接。
func FindBacklinks(root, targetPath string) ([]WorkspaceMatch, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(targetPath) == "" {
		return nil, nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return nil, err
	}
	targetBase := filepath.Base(absTarget)
	targetStem := strings.TrimSuffix(targetBase, filepath.Ext(targetBase))
	if targetStem == "" {
		return nil, nil
	}
	targetRel, _ := filepath.Rel(absRoot, absTarget)
	targetRelSlash := filepath.ToSlash(targetRel)
	targetRelNoExt := strings.TrimSuffix(targetRelSlash, filepath.Ext(targetRelSlash))

	files, err := collectWorkspaceDocFiles(absRoot, 5000)
	if err != nil || len(files) == 0 {
		return nil, err
	}

	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	if workers < 1 {
		workers = 1
	}
	if workers > len(files) {
		workers = len(files)
	}

	jobs := make(chan string, len(files))
	for _, f := range files {
		if strings.EqualFold(filepath.Clean(f), filepath.Clean(absTarget)) {
			continue
		}
		jobs <- f
	}
	close(jobs)

	var (
		mu      sync.Mutex
		results []WorkspaceMatch
		wg      sync.WaitGroup
	)

	matchesTargetWiki := func(raw string) bool {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			return false
		}
		cleanSlash := filepath.ToSlash(clean)
		cleanNoExt := strings.TrimSuffix(cleanSlash, filepath.Ext(cleanSlash))
		return strings.EqualFold(cleanNoExt, targetStem) ||
			strings.EqualFold(cleanSlash, targetBase) ||
			strings.EqualFold(cleanNoExt, targetRelNoExt) ||
			strings.EqualFold(cleanSlash, targetRelSlash)
	}

	matchesTargetMdLink := func(sourceFile, raw string) bool {
		clean := strings.TrimSpace(raw)
		if clean == "" || strings.HasPrefix(clean, "#") || strings.Contains(clean, "://") {
			return false
		}
		if idx := strings.IndexAny(clean, "#?"); idx >= 0 {
			clean = clean[:idx]
		}
		clean = strings.Trim(clean, "<>\"'")
		if clean == "" {
			return false
		}
		resolved := clean
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(filepath.Dir(sourceFile), filepath.FromSlash(clean))
		}
		if abs, err := filepath.Abs(resolved); err == nil {
			if strings.EqualFold(filepath.Clean(abs), filepath.Clean(absTarget)) {
				return true
			}
		}
		return strings.EqualFold(filepath.Base(clean), targetBase)
	}

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				data, err := os.ReadFile(path)
				if err != nil {
					continue
				}
				src := normalizeLineEndings(string(data))
				// 快速粗过滤：不含目标文件名词干时直接跳过正则扫描
				lowSrc := strings.ToLower(src)
				if !strings.Contains(lowSrc, strings.ToLower(targetStem)) {
					continue
				}
				rel, err := filepath.Rel(absRoot, path)
				if err != nil {
					rel = filepath.Base(path)
				}
				rel = filepath.ToSlash(rel)
				lineStarts := buildLineStarts(src)
				seenLine := make(map[int]bool)
				var local []WorkspaceMatch

				for _, loc := range reWikiLinkRef.FindAllStringSubmatchIndex(src, -1) {
					if len(loc) < 4 {
						continue
					}
					if !matchesTargetWiki(src[loc[2]:loc[3]]) {
						continue
					}
					lineIdx, lineStart, lineEnd := locateLine(lineStarts, len(src), loc[0])
					if seenLine[lineIdx] {
						continue
					}
					seenLine[lineIdx] = true
					local = append(local, WorkspaceMatch{
						FilePath:  path,
						RelPath:   rel,
						Line:      lineIdx + 1,
						Col:       utf8.RuneCountInString(src[lineStart:loc[0]]) + 1,
						Start:     loc[0],
						End:       loc[1],
						LineText:  buildLinePreview(src[lineStart:lineEnd], loc[0]-lineStart, loc[1]-lineStart, 110),
						MatchText: src[loc[0]:loc[1]],
					})
				}
				for _, loc := range reMdLinkRef.FindAllStringSubmatchIndex(src, -1) {
					if len(loc) < 4 {
						continue
					}
					if !matchesTargetMdLink(path, src[loc[2]:loc[3]]) {
						continue
					}
					lineIdx, lineStart, lineEnd := locateLine(lineStarts, len(src), loc[0])
					if seenLine[lineIdx] {
						continue
					}
					seenLine[lineIdx] = true
					local = append(local, WorkspaceMatch{
						FilePath:  path,
						RelPath:   rel,
						Line:      lineIdx + 1,
						Col:       utf8.RuneCountInString(src[lineStart:loc[0]]) + 1,
						Start:     loc[0],
						End:       loc[1],
						LineText:  buildLinePreview(src[lineStart:lineEnd], loc[0]-lineStart, loc[1]-lineStart, 110),
						MatchText: src[loc[2]:loc[3]],
					})
				}
				if len(local) > 0 {
					mu.Lock()
					results = append(results, local...)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		li := strings.ToLower(results[i].RelPath)
		lj := strings.ToLower(results[j].RelPath)
		if li != lj {
			return li < lj
		}
		return results[i].Line < results[j].Line
	})
	if len(results) > 100 {
		results = results[:100]
	}
	return results, nil
}

// normalizeLineEndings 将磁盘文本中的 CRLF (\r\n) 与独立 CR (\r) 统一为 LF (\n)，
// 使搜索计算出的 Start/End 字节偏移与 editor.Buffer 内部字节偏移 100% 一致（彻底消除 Windows CRLF 偏移漂移）。
func normalizeLineEndings(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func buildLineStarts(src string) []int {
	starts := []int{0}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func locateLine(lineStarts []int, totalLen, offset int) (lineIdx, start, end int) {
	lineIdx = sort.Search(len(lineStarts), func(i int) bool {
		return lineStarts[i] > offset
	}) - 1
	if lineIdx < 0 {
		lineIdx = 0
	}
	start = lineStarts[lineIdx]
	if lineIdx+1 < len(lineStarts) {
		end = lineStarts[lineIdx+1]
	} else {
		end = totalLen
	}
	for end > start && (end-1 < totalLen) {
		break
	}
	return lineIdx, start, end
}

func buildLinePreview(line string, relStart, relEnd, maxRunes int) string {
	line = strings.TrimRight(line, "\r\n")
	trimmedLeft := strings.TrimLeft(line, " \t")
	cut := len(line) - len(trimmedLeft)
	relStart -= cut
	relEnd -= cut
	if relStart < 0 {
		relStart = 0
	}
	if relEnd < relStart {
		relEnd = relStart
	}
	runes := []rune(trimmedLeft)
	if len(runes) <= maxRunes {
		return trimmedLeft
	}
	// 以命中位置为中心截断展示，保证上下文始终可见
	matchRunePos := utf8.RuneCountInString(trimmedLeft[:min(relStart, len(trimmedLeft))])
	lo := matchRunePos - maxRunes/3
	if lo < 0 {
		lo = 0
	}
	hi := lo + maxRunes
	if hi > len(runes) {
		hi = len(runes)
		lo = max(0, hi-maxRunes)
	}
	prefix := ""
	suffix := ""
	if lo > 0 {
		prefix = "…"
	}
	if hi < len(runes) {
		suffix = "…"
	}
	return prefix + string(runes[lo:hi]) + suffix
}
