// Package fonts 负责通过 MyGo 原生引擎（DirectWrite / CoreText / Fontconfig）零磁盘读取枚举本机字体，
// 并支持用户手动导入外部未安装的 .ttf/.otf/.ttc 字体文件热注册到 GPU 渲染引擎。
package fonts

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/sfnt"
)

// DefaultProseStack 是跨平台西文前置的无衬线正文/UI 兜底字体栈。
const DefaultProseStack = "Inter, Segoe UI Variable Text, Segoe UI, SF Pro Text, PingFang SC, Microsoft YaHei UI, Microsoft YaHei, sans-serif"

// TypeScale 定义以 UIFontSize（默认 13px）为基准的 5 档 UI 字号阶梯，锁定 11px 最小清晰下限。
type TypeScale struct {
	Micro   float32
	Caption float32
	Body    float32
	Title   float32
	Heading float32
}

// UITypeScale 按基准 UI 字号返回 5 档语义字号（小于 11 时回退默认 13）。
func UITypeScale(base float32) TypeScale {
	if base < 11 {
		base = 13
	}
	return TypeScale{
		Micro:   max(float32(11), base-2),
		Caption: max(float32(11), base-1),
		Body:    base,
		Title:   base + 1,
		Heading: base + 5,
	}
}

// FontInfo 描述本机或已热注册的一个可用字体族。
type FontInfo struct {
	Family     string // 字体族名称（直接传给 ui.Font.Family）
	Path       string // 手动导入的外部字体路径（系统字体为空，由系统字体引擎按需映射）
	Monospaced bool   // 是否等宽字体
	Registered bool   // 是否由用户通过 RegisterLocalFont 热注册
}

// FontChainEntry 描述字体回退链中单个候选字体的命中状态。
type FontChainEntry struct {
	Family        string // 字体族名称
	Installed     bool   // 本机系统字体或已热注册字体中是否存在
	Generic       bool   // 是否 CSS 通用族关键字（如 sans-serif）
	ActivePrimary bool   // 在当前环境下顺延后最先命中的主字体
	IsDefaultTail bool   // 是否来自系统兜底栈
}

var (
	cacheMu      sync.RWMutex
	cachedFonts  []FontInfo
	cachedLoaded bool

	regMu           sync.Mutex
	registeredPaths = map[string]string{} // absPath -> family
	registeredByFam = map[string]string{} // lower(family) -> absPath
)

// DiscoverSystemFonts 调用 mygo 原生 ui.FontFamilies()（走 DirectWrite 等内存映射索引，
// 零磁盘 ReadFile、零内存暴涨）返回去重排序后的本机字体列表。
// 结果会被缓存在内存中；传 forceRefresh=true 可强制刷新。
func DiscoverSystemFonts(forceRefresh bool) []FontInfo {
	cacheMu.RLock()
	if cachedLoaded && !forceRefresh {
		out := append([]FontInfo(nil), cachedFonts...)
		cacheMu.RUnlock()
		return out
	}
	cacheMu.RUnlock()

	raw := ui.FontFamilies()

	regMu.Lock()
	regMap := make(map[string]string, len(registeredByFam))
	for k, v := range registeredByFam {
		regMap[k] = v
	}
	regMu.Unlock()

	seen := make(map[string]bool, len(raw))
	result := make([]FontInfo, 0, len(raw))
	for _, f := range raw {
		name := strings.TrimSpace(f.Name)
		if name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, FontInfo{
			Family:     name,
			Path:       regMap[key],
			Monospaced: f.Monospaced,
			Registered: f.Registered,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].Family) < strings.ToLower(result[j].Family)
	})

	cacheMu.Lock()
	cachedFonts = result
	cachedLoaded = true
	cacheMu.Unlock()

	return append([]FontInfo(nil), result...)
}

// RegisterLocalFont 读取用户手动选择的外部未安装字体文件（.ttf/.otf/.ttc/.otc），
// 解析字体族名称并通过 ui.RegisterFont 热注册到 GPU 引擎。
func RegisterLocalFont(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("字体路径为空")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}

	regMu.Lock()
	if fam, ok := registeredPaths[abs]; ok {
		regMu.Unlock()
		return fam, nil
	}
	regMu.Unlock()

	data, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	var buf sfnt.Buffer
	families := parseFamiliesFromBytes(data, &buf)
	family := ""
	if len(families) > 0 {
		family = families[0]
	} else {
		family = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
	}

	if err := ui.RegisterFont(data, family); err != nil {
		return "", err
	}

	regMu.Lock()
	registeredPaths[abs] = family
	registeredByFam[strings.ToLower(family)] = abs
	regMu.Unlock()

	// 使缓存失效，下次打开字体选择器时包含新注册的本地字体
	cacheMu.Lock()
	cachedLoaded = false
	cacheMu.Unlock()

	return family, nil
}

func parseFamiliesFromBytes(data []byte, buf *sfnt.Buffer) []string {
	col, err := sfnt.ParseCollection(data)
	if err != nil {
		return nil
	}
	n := col.NumFonts()
	if n > 8 {
		n = 8
	}
	seen := map[string]bool{}
	var out []string
	for i := 0; i < n; i++ {
		f, err := col.Font(i)
		if err != nil {
			continue
		}
		name := readFamilyName(f, buf)
		if name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") {
			continue
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func readFamilyName(f *sfnt.Font, buf *sfnt.Buffer) string {
	// 优先读取 Typographic Family (ID 16)，其次常规 Family (ID 1)
	if name, err := f.Name(buf, sfnt.NameIDTypographicFamily); err == nil && strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	if name, err := f.Name(buf, sfnt.NameIDFamily); err == nil && strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return ""
}

// IsGenericFamily 判断字体名是否为 CSS/DirectWrite 通用字体族关键字。
func IsGenericFamily(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sans-serif", "serif", "monospace", "system-ui",
		"ui-sans-serif", "ui-serif", "ui-monospace",
		"cursive", "fantasy", "emoji":
		return true
	default:
		return false
	}
}

// ParseFontList 将逗号分隔的字体列表拆分为去除了空白与首尾引号的字体族切片。
func ParseFontList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		s := strings.TrimSpace(p)
		s = strings.Trim(s, `"'`)
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// BuildFontStack 将首选字体、自定义回退列表与系统兜底栈按优先级合并为逗号分隔字体栈，
// 保持原有顺延优先级并按大小写不敏感去重。
func BuildFontStack(primary string, fallbacks []string, defaultTail string) string {
	var out []string
	seen := make(map[string]bool)
	appendUnique := func(list []string) {
		for _, fam := range list {
			key := strings.ToLower(fam)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, fam)
		}
	}
	appendUnique(ParseFontList(primary))
	for _, fb := range fallbacks {
		appendUnique(ParseFontList(fb))
	}
	appendUnique(ParseFontList(defaultTail))
	return strings.Join(out, ", ")
}

// ResolveFontChain 根据当前可用字体列表解析整条字体回退链的命中与顺延状态，
// 并将首个已安装或通用族标记为 ActivePrimary。
func ResolveFontChain(primary string, fallbacks []string, defaultTail string, available []FontInfo) []FontChainEntry {
	availMap := make(map[string]bool, len(available))
	for _, f := range available {
		if k := strings.ToLower(strings.TrimSpace(f.Family)); k != "" {
			availMap[k] = true
		}
	}

	var entries []FontChainEntry
	seen := make(map[string]bool)
	firstHitAssigned := false

	appendGroup := func(items []string, isTail bool) {
		for _, fam := range items {
			key := strings.ToLower(fam)
			if seen[key] {
				continue
			}
			seen[key] = true
			gen := IsGenericFamily(fam)
			inst := availMap[key]
			active := false
			if !firstHitAssigned && (inst || gen) {
				active = true
				firstHitAssigned = true
			}
			entries = append(entries, FontChainEntry{
				Family:        fam,
				Installed:     inst,
				Generic:       gen,
				ActivePrimary: active,
				IsDefaultTail: isTail,
			})
		}
	}

	appendGroup(ParseFontList(primary), false)
	for _, fb := range fallbacks {
		appendGroup(ParseFontList(fb), false)
	}
	appendGroup(ParseFontList(defaultTail), true)
	return entries
}

// FirstHitFamily 返回回退链中首个实际命中的字体族名称；若全链均未命中则返回空字符串。
func FirstHitFamily(chain []FontChainEntry) string {
	for _, e := range chain {
		if e.ActivePrimary {
			return e.Family
		}
	}
	return ""
}
