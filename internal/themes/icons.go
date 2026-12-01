package themes

import (
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Liubruh/mdMygo/internal/i18n"

	"github.com/egoist/mygo/ui"
)

// FileIconVisual 描述侧边栏单个文件/文件夹的渲染图标（优先外部导入的 VS Code 图标，回退内置彩色矢量图标）。
type FileIconVisual struct {
	Image     ui.ImageSource // 外部 VS Code 图标包加载的 SVG/PNG 图像（非空时直接用 ui.Image 绘制）
	SVG       *ui.SVG        // 内置矢量图标（配合 Tint 着色）
	Tint      ui.Color
}

// IconPack 表示一个加载完成的 VS Code File Icon Theme JSON 图标包。
type IconPack struct {
	Name        string
	Path        string
	BaseDir     string
	Defs        map[string]string // iconDefID -> 绝对图片路径
	FileExt     map[string]string // ext(无点小写) -> iconDefID
	FileNames   map[string]string // filename(小写) -> iconDefID
	DefaultFile string
	DefaultDir  string
	OpenDir     string
}

var (
	iconPackMu     sync.RWMutex
	activeIconPack *IconPack
	iconImageCache = map[string]ui.ImageSource{}
)

// 内置 VS Code Material / Seti 风格彩色矢量文件图标
var (
	svgFolderClosed = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="currentColor"><path d="M1.8 4.2A1.4 1.4 0 0 1 3.2 2.8h3.1l1.3 1.4h5.2a1.4 1.4 0 0 1 1.4 1.4v6.2a1.4 1.4 0 0 1-1.4 1.4H3.2a1.4 1.4 0 0 1-1.4-1.4V4.2Z"/></svg>`))
	svgFolderOpen   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="currentColor"><path d="M1.8 4.4A1.4 1.4 0 0 1 3.2 3h2.9l1.3 1.3h4.8a1.3 1.3 0 0 1 1.3 1.3v.9H4.1a1.2 1.2 0 0 0-1.15.86L1.8 11.4V4.4Z" opacity="0.72"/><path d="M2.2 12.6a1.1 1.1 0 0 0 1.05.8h9.55a1.1 1.1 0 0 0 1.06-.82l1.15-4.35a.9.9 0 0 0-.87-1.13H4.3a1 1 0 0 0-.96.72L2.2 12.6Z"/></svg>`))
	svgFileBase     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M4 2.2h5.1L12.8 5.9v7.1a.9.9 0 0 1-.9.9H4a.9.9 0 0 1-.9-.9V3.1a.9.9 0 0 1 .9-.9Z"/><path d="M9 2.3v3.7h3.7"/></svg>`))
	svgMarkdown     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="1.8" y="3.2" width="12.4" height="9.6" rx="2"/><path d="M4.2 10.2V5.8l2 2.2 2-2.2v4.4M10.8 5.8v4.2m0 0-1.4-1.4m1.4 1.4 1.4-1.4"/></svg>`))
	svgCodeFile     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M5.6 5.2 2.6 8l3 2.8M10.4 5.2 13.4 8l-3 2.8M9 3.6 7 12.4"/></svg>`))
	svgJSONFile     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round"><path d="M5.8 3.2C4.6 3.2 4.3 3.9 4.3 5v1.6c0 .8-.5 1.4-1.2 1.4.7 0 1.2.6 1.2 1.4V11c0 1.1.3 1.8 1.5 1.8M10.2 3.2c1.2 0 1.5.7 1.5 1.8v1.6c0 .8.5 1.4 1.2 1.4-.7 0-1.2.6-1.2 1.4V11c0 1.1-.3 1.8-1.5 1.8"/></svg>`))
	svgImageFile    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="2.2" y="2.8" width="11.6" height="10.4" rx="2"/><circle cx="5.8" cy="6.2" r="1.1"/><path d="m2.5 11.2 3.1-2.8 2.4 2.1 2.2-2.2 3.3 2.9"/></svg>`))
)

// ActiveIconThemeName 返回当前生效的图标主题名称。
func ActiveIconThemeName() string {
	iconPackMu.RLock()
	defer iconPackMu.RUnlock()
	if activeIconPack != nil {
		return activeIconPack.Name
	}
	return i18n.T("内置彩色图标 (VS Code 风格)", "Built-in Color Icons (VS Code Style)")
}

// ClearCustomIconTheme 切换回内置 VS Code 风格彩色矢量图标。
func ClearCustomIconTheme() {
	iconPackMu.Lock()
	activeIconPack = nil
	iconPackMu.Unlock()
}

type cachedIconPackBlob struct {
	Version       int
	SourcePath    string
	SourceSize    int64
	SourceModTime int64
	Pack          IconPack
}

const iconPackCacheVersion = 1

func iconPackCachePath(absPath string) string {
	cacheDir, err := os.UserCacheDir()
	if err != nil || cacheDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(absPath))))
	name := hex.EncodeToString(sum[:12]) + ".gob"
	return filepath.Join(cacheDir, "mdmygo", "icon-cache", name)
}

func loadIconPackCache(absPath string, size, modTime int64) (*IconPack, bool) {
	cp := iconPackCachePath(absPath)
	if cp == "" {
		return nil, false
	}
	f, err := os.Open(cp)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	var blob cachedIconPackBlob
	if err := gob.NewDecoder(f).Decode(&blob); err != nil {
		return nil, false
	}
	if blob.Version != iconPackCacheVersion || blob.SourceSize != size || blob.SourceModTime != modTime ||
		!strings.EqualFold(filepath.Clean(blob.SourcePath), filepath.Clean(absPath)) {
		return nil, false
	}
	p := blob.Pack
	return &p, true
}

func saveIconPackCache(absPath string, size, modTime int64, pack *IconPack) {
	if pack == nil {
		return
	}
	cp := iconPackCachePath(absPath)
	if cp == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(cp), 0o755); err != nil {
		return
	}
	tmp := cp + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return
	}
	encErr := gob.NewEncoder(f).Encode(cachedIconPackBlob{
		Version:       iconPackCacheVersion,
		SourcePath:    absPath,
		SourceSize:    size,
		SourceModTime: modTime,
		Pack:          *pack,
	})
	closeErr := f.Close()
	if encErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		return
	}
	_ = os.Rename(tmp, cp)
}

// LoadVSCodeIconTheme 加载 VS Code 文件图标主题 JSON（如 material-icon-theme / vscode-icons / symbols）。
// 优先命中精简二进制 gob 缓存跳过 JSONC 解析；未命中时使用单遍原地 stripJSONCBytes 过滤并回写缓存。
func LoadVSCodeIconTheme(jsonPath string) (*IconPack, error) {
	if strings.TrimSpace(jsonPath) == "" || jsonPath == "builtin" {
		ClearCustomIconTheme()
		return nil, nil
	}
	absPath, err := filepath.Abs(jsonPath)
	if err != nil {
		absPath = jsonPath
	}

	var srcSize, srcMod int64
	if st, serr := os.Stat(absPath); serr == nil {
		srcSize = st.Size()
		srcMod = st.ModTime().UnixNano()
		if cached, ok := loadIconPackCache(absPath, srcSize, srcMod); ok {
			iconPackMu.Lock()
			activeIconPack = cached
			iconPackMu.Unlock()
			return cached, nil
		}
	}

	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	cleaned := stripJSONCBytes(raw)
	var parsed struct {
		IconDefinitions map[string]struct {
			IconPath string `json:"iconPath"`
		} `json:"iconDefinitions"`
		File           string            `json:"file"`
		Folder         string            `json:"folder"`
		FolderExpanded string            `json:"folderExpanded"`
		FileExtensions map[string]string `json:"fileExtensions"`
		FileNames      map[string]string `json:"fileNames"`
	}
	if err := json.Unmarshal(cleaned, &parsed); err != nil {
		return nil, fmt.Errorf("解析 VS Code 图标主题 JSON 失败: %w", err)
	}
	if len(parsed.IconDefinitions) == 0 {
		return nil, fmt.Errorf("该 JSON 不包含 iconDefinitions 字段")
	}

	baseDir := filepath.Dir(absPath)
	defs := make(map[string]string, len(parsed.IconDefinitions))
	for id, d := range parsed.IconDefinitions {
		if strings.TrimSpace(d.IconPath) == "" {
			continue
		}
		defs[id] = filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(d.IconPath)))
	}

	extMap := make(map[string]string, len(parsed.FileExtensions))
	for k, v := range parsed.FileExtensions {
		extMap[strings.ToLower(strings.TrimPrefix(k, "."))] = v
	}
	nameMap := make(map[string]string, len(parsed.FileNames))
	for k, v := range parsed.FileNames {
		nameMap[strings.ToLower(k)] = v
	}

	pack := &IconPack{
		Name:        strings.TrimSuffix(filepath.Base(absPath), filepath.Ext(absPath)),
		Path:        absPath,
		BaseDir:     baseDir,
		Defs:        defs,
		FileExt:     extMap,
		FileNames:   nameMap,
		DefaultFile: parsed.File,
		DefaultDir:  parsed.Folder,
		OpenDir:     parsed.FolderExpanded,
	}

	iconPackMu.Lock()
	activeIconPack = pack
	iconPackMu.Unlock()

	if srcSize > 0 {
		saveIconPackCache(absPath, srcSize, srcMod, pack)
	}
	return pack, nil
}

// DiscoveredVSCodeIconTheme 表示从本机 ~/.vscode/extensions 扫描到的 VS Code 文件图标包。
type DiscoveredVSCodeIconTheme struct {
	Label string
	Path  string
}

// DiscoverVSCodeIconThemes 自动扫描本机 VS Code 扩展目录中已安装的文件图标主题。
func DiscoverVSCodeIconThemes() []DiscoveredVSCodeIconTheme {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	extDir := filepath.Join(home, ".vscode", "extensions")
	entries, err := os.ReadDir(extDir)
	if err != nil {
		return nil
	}
	var out []DiscoveredVSCodeIconTheme
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pkgPath := filepath.Join(extDir, e.Name(), "package.json")
		raw, err := os.ReadFile(pkgPath)
		if err != nil {
			continue
		}
		var pkg struct {
			Contributes struct {
				IconThemes []struct {
					Label string `json:"label"`
					Path  string `json:"path"`
				} `json:"iconThemes"`
			} `json:"contributes"`
		}
		if err := json.Unmarshal(raw, &pkg); err != nil {
			continue
		}
		for _, it := range pkg.Contributes.IconThemes {
			if it.Path == "" {
				continue
			}
			full := filepath.Join(extDir, e.Name(), filepath.FromSlash(it.Path))
			if st, serr := os.Stat(full); serr == nil && !st.IsDir() {
				label := it.Label
				if label == "" {
					label = strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))
				}
				out = append(out, DiscoveredVSCodeIconTheme{Label: label, Path: full})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label)
	})
	return out
}

// ResolveFileIcon 根据文件名、是否目录、当前主题及可选目录展开态返回最匹配的彩色图标（支持已导入 VS Code 图标包）。
func ResolveFileIcon(name string, isDir bool, muted ui.Color, expanded ...bool) FileIconVisual {
	isExpanded := len(expanded) > 0 && expanded[0]

	iconPackMu.RLock()
	pack := activeIconPack
	iconPackMu.RUnlock()

	if pack != nil {
		if img := pack.lookupImage(name, isDir, isExpanded); img != nil {
			return FileIconVisual{Image: img}
		}
	}

	if isDir {
		if isExpanded {
			return FileIconVisual{SVG: svgFolderOpen, Tint: ui.Hex("#F59E0B").Alpha(0.92)}
		}
		return FileIconVisual{SVG: svgFolderClosed, Tint: ui.Hex("#EAB308").Alpha(0.88)}
	}

	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "md", "markdown", "mdown", "mkd":
		return FileIconVisual{SVG: svgMarkdown, Tint: ui.Hex("#3B82F6")}
	case "go":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#06B6D4")}
	case "py":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#EAB308")}
	case "js", "mjs", "jsx":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#F59E0B")}
	case "ts", "tsx":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#2563EB")}
	case "m", "mat":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#EA580C")}
	case "rs":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#F97316")}
	case "c", "cpp", "h", "hpp", "java", "kt":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#8B5CF6")}
	case "sh", "bash", "zsh", "ps1":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#10B981")}
	case "json", "jsonc", "yaml", "yml", "toml":
		return FileIconVisual{SVG: svgJSONFile, Tint: ui.Hex("#D97706")}
	case "html", "htm", "xml":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#EF4444")}
	case "css", "scss":
		return FileIconVisual{SVG: svgCodeFile, Tint: ui.Hex("#0EA5E9")}
	case "png", "jpg", "jpeg", "gif", "webp", "svg", "bmp":
		return FileIconVisual{SVG: svgImageFile, Tint: ui.Hex("#EC4899")}
	default:
		return FileIconVisual{SVG: svgFileBase, Tint: muted}
	}
}

func (p *IconPack) lookupImage(name string, isDir, expanded bool) ui.ImageSource {
	var defID string
	if isDir {
		if expanded && p.OpenDir != "" {
			defID = p.OpenDir
		} else {
			defID = p.DefaultDir
		}
	} else {
		lower := strings.ToLower(name)
		if id, ok := p.FileNames[lower]; ok {
			defID = id
		} else {
			ext := strings.TrimPrefix(filepath.Ext(lower), ".")
			if id, ok := p.FileExt[ext]; ok {
				defID = id
			} else {
				defID = p.DefaultFile
			}
		}
	}
	if defID == "" {
		return nil
	}
	imgPath, ok := p.Defs[defID]
	if !ok || imgPath == "" {
		return nil
	}
	return loadCachedIconImage(imgPath)
}

func loadCachedIconImage(path string) ui.ImageSource {
	iconPackMu.RLock()
	if src, ok := iconImageCache[path]; ok {
		iconPackMu.RUnlock()
		return src
	}
	iconPackMu.RUnlock()

	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil
	}
	var src ui.ImageSource
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		if svg, e := ui.ParseSVG(data); e == nil && svg != nil {
			src = svg
		}
	} else {
		if bmp, e := ui.DecodeBitmapScaled(data, 64); e == nil && bmp != nil {
			src = bmp
		}
	}
	iconPackMu.Lock()
	iconImageCache[path] = src
	iconPackMu.Unlock()
	return src
}
