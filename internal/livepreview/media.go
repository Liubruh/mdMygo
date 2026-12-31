package livepreview

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/Liubruh/mdMygo/internal/i18n"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type cachedImage struct {
	src           ui.ImageSource
	width         int
	height        int
	bytes         int64
	lastUsed      uint64
	renderedFrame uint64
	renderedAt    time.Time
	modTime       time.Time
	checkedAt     time.Time
	loading       bool
	revalidating  bool
	errMsg        string
}

type cachedImageDim struct {
	width    int
	height   int
	lastUsed uint64
}

const (
	maxDecodedImageEdge     = 1920
	imgCacheMaxBytes        = int64(48 << 20)
	imgCacheVisibleMaxBytes = int64(128 << 20)
	imgCacheMaxEntries      = 48
	imgCacheVisibleEntries  = 192
	imgDimCacheMaxEntries   = 512
	imgVisiblePinWindow     = 250 * time.Millisecond
)

// imageSpec 描述从 Markdown 图片语法或 HTML <img> 标签解析出的图片元信息。
type imageSpec struct {
	Alt              string
	Src              string
	Href             string   // 若图片被超链接包裹（如 [![alt](src)](href) 或 <a href="..."><img ...></a>），保留外层链接地址
	Align            ui.Align // ui.Start / ui.Center / ui.End
	HasExplicitAlign bool     // 是否通过 align/text-align/<center> 显式指定了对齐方式
	ZoomPct          float32  // 例如 style="zoom:25%;" -> 25；0 表示未指定
	WidthPx          float32  // 例如 width="360" -> 360；0 表示未指定
	HeightPx         float32  // 例如 height="88" -> 88；0 表示未指定
}

var (
	imgCacheMu        sync.Mutex
	imgCache          = map[string]*cachedImage{}
	imgDimCache       = map[string]cachedImageDim{}
	imgCacheClock     uint64
	imgRenderFrame    uint64
	imgCacheBytes     int64
	localImgDecodeSem = make(chan struct{}, 4) // 限制本地大图后台并发解码数，避免多图文档瞬时占满 CPU/内存
	httpClient        = &http.Client{Timeout: 15 * time.Second}

	reHTMLImgAttr   = regexp.MustCompile(`(?i)([a-zA-Z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reStyleZoom     = regexp.MustCompile(`(?i)(?:^|[;\s])zoom\s*:\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
	reStyleWidth    = regexp.MustCompile(`(?i)(?:^|[;\s])width\s*:\s*([0-9]+(?:\.[0-9]+)?)\s*(px|%)?`)
	reStyleHeight   = regexp.MustCompile(`(?i)(?:^|[;\s])height\s*:\s*([0-9]+(?:\.[0-9]+)?)\s*(px)?`)
	reStyleTxtAlign = regexp.MustCompile(`(?i)(?:^|[;\s])text-align\s*:\s*(left|center|right)`)
	reHTMLAnchorTag = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))[^>]*>`)
	reHTMLSourceTag = regexp.MustCompile(`(?is)<source\b([^>]*)>`)
)

// BeginImageFrame marks the start of a UI render frame so cache eviction pins images currently on screen.
func BeginImageFrame() {
	imgCacheMu.Lock()
	imgRenderFrame++
	imgCacheMu.Unlock()
}

// detectImageRange 检测从 first 行开始的独立图片（支持 ![alt](src)、[![alt](src)](link)、<picture> 与单/多行 HTML <img> 标签）。
func detectImageRange(b *editor.Buffer, first int) (spec imageSpec, last int, ok bool) {
	return detectImageRangeWithContext(b, first, false, ui.Center, false)
}

// detectImageRangeWithContext 在指定主题明暗模式与容器对齐上下文中检测独立图片或 <picture> 块。
func detectImageRangeWithContext(b *editor.Buffer, first int, darkTheme bool, containerAlign ui.Align, hasContainerAlign bool) (spec imageSpec, last int, ok bool) {
	line := b.Line(first)
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return imageSpec{}, first, false
	}

	applyContainerAlign := func(sp imageSpec) imageSpec {
		if hasContainerAlign && !sp.HasExplicitAlign {
			sp.Align = containerAlign
		}
		return sp
	}

	// 1. 标准 Markdown 图片：![alt](src) 或带外层超链接的 [![alt](src)](href)（支持 URL 内嵌套括号）
	if spec, ok := parseMarkdownImageLine(trimmed); ok {
		return applyContainerAlign(spec), first, true
	}

	lower := strings.ToLower(trimmed)

	// 1.5 HTML <picture>...</picture> 亮/暗模式自适应图片块
	if strings.HasPrefix(lower, "<picture>") || strings.HasPrefix(lower, "<picture ") {
		var combined strings.Builder
		combined.WriteString(trimmed)
		endLine := first
		maxScan := min(b.LineCount()-1, first+12)
		hasClose := strings.Contains(lower, "</picture>")
		for !hasClose && endLine < maxScan {
			endLine++
			nextLine := strings.TrimSpace(b.Line(endLine))
			combined.WriteByte(' ')
			combined.WriteString(nextLine)
			if strings.Contains(strings.ToLower(nextLine), "</picture>") {
				hasClose = true
				break
			}
		}
		if hasClose {
			if parsed, valid := parseHTMLPictureTag(combined.String(), darkTheme); valid {
				return applyContainerAlign(parsed), endLine, true
			}
		}
		return imageSpec{}, first, false
	}

	// 2. HTML <img> 标签（含单行与多行换行写法，以及 <a href="..."><img ...></a> / <p align="center"><img ...></p> / <center><img ...></center>）
	startsHTMLImg := strings.HasPrefix(lower, "<img") ||
		((strings.HasPrefix(lower, "<p") || strings.HasPrefix(lower, "<div") || strings.HasPrefix(lower, "<center") || strings.HasPrefix(lower, "<a")) &&
			strings.Contains(lower, "<img"))
	if !startsHTMLImg {
		return imageSpec{}, first, false
	}

	// 向下合并最多 6 行，直到找到闭合的 '>'（及可能的 </p>/</div>/</center>）
	var combined strings.Builder
	combined.WriteString(trimmed)
	endLine := first
	maxScan := min(b.LineCount()-1, first+6)
	for !hasClosedImgTag(combined.String()) && endLine < maxScan {
		endLine++
		combined.WriteByte(' ')
		combined.WriteString(strings.TrimSpace(b.Line(endLine)))
	}

	rawTag := combined.String()
	parsed, valid := parseHTMLImageTag(rawTag)
	if !valid {
		return imageSpec{}, first, false
	}
	return applyContainerAlign(parsed), endLine, true
}

// parseMarkdownImageLine 解析独立行的 ![alt](src) 与 [![alt](src)](href)，完整支持 URL 中的嵌套括号。
func parseMarkdownImageLine(trimmed string) (imageSpec, bool) {
	if strings.HasPrefix(trimmed, "![") {
		closeBr := strings.IndexByte(trimmed[2:], ']')
		if closeBr < 0 {
			return imageSpec{}, false
		}
		brPos := 2 + closeBr
		if brPos+1 >= len(trimmed) || trimmed[brPos+1] != '(' {
			return imageSpec{}, false
		}
		closePar := findClosingParen(trimmed, brPos+1)
		if closePar != len(trimmed)-1 {
			return imageSpec{}, false
		}
		src := strings.TrimSpace(trimmed[brPos+2 : closePar])
		if src == "" {
			return imageSpec{}, false
		}
		return imageSpec{Alt: trimmed[2:brPos], Src: src, Align: ui.Center}, true
	}
	if strings.HasPrefix(trimmed, "[![") {
		innerCloseBr := strings.IndexByte(trimmed[3:], ']')
		if innerCloseBr < 0 {
			return imageSpec{}, false
		}
		br1 := 3 + innerCloseBr
		if br1+1 >= len(trimmed) || trimmed[br1+1] != '(' {
			return imageSpec{}, false
		}
		par1 := findClosingParen(trimmed, br1+1)
		if par1 < 0 || par1+2 >= len(trimmed) || trimmed[par1+1] != ']' || trimmed[par1+2] != '(' {
			return imageSpec{}, false
		}
		par2 := findClosingParen(trimmed, par1+2)
		if par2 != len(trimmed)-1 {
			return imageSpec{}, false
		}
		src := strings.TrimSpace(trimmed[br1+2 : par1])
		href := strings.TrimSpace(trimmed[par1+3 : par2])
		if src == "" {
			return imageSpec{}, false
		}
		return imageSpec{Alt: trimmed[3:br1], Src: src, Href: href, Align: ui.Center}, true
	}
	return imageSpec{}, false
}

func hasClosedImgTag(s string) bool {
	low := strings.ToLower(s)
	idx := strings.Index(low, "<img")
	if idx < 0 {
		return false
	}
	return strings.IndexByte(low[idx:], '>') >= 0
}

func parseHTMLPictureTag(raw string, darkTheme bool) (imageSpec, bool) {
	spec, ok := parseHTMLImageTag(raw)
	if !ok {
		return imageSpec{}, false
	}
	for _, m := range reHTMLSourceTag.FindAllStringSubmatch(raw, -1) {
		attrs := m[1]
		var media, srcset string
		for _, am := range reHTMLImgAttr.FindAllStringSubmatch(attrs, -1) {
			key := strings.ToLower(am[1])
			val := am[2]
			if val == "" {
				val = am[3]
			}
			if val == "" {
				val = am[4]
			}
			switch key {
			case "media":
				media = strings.ToLower(val)
			case "srcset":
				srcset = strings.TrimSpace(val)
			}
		}
		if srcset == "" || media == "" {
			continue
		}
		normMedia := strings.ReplaceAll(media, " ", "")
		wantDark := strings.Contains(normMedia, "prefers-color-scheme:dark")
		wantLight := strings.Contains(normMedia, "prefers-color-scheme:light")
		if (darkTheme && wantDark) || (!darkTheme && wantLight) {
			candidate := strings.TrimSpace(strings.Split(srcset, ",")[0])
			if fields := strings.Fields(candidate); len(fields) > 0 {
				spec.Src = fields[0]
				break
			}
		}
	}
	return spec, spec.Src != ""
}

func parseAlignValue(val string) (ui.Align, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "left":
		return ui.Start, true
	case "right":
		return ui.End, true
	case "center":
		return ui.Center, true
	default:
		return ui.Center, false
	}
}

func isHTMLImgTagAt(low string, idx int) bool {
	if idx < 0 || !strings.HasPrefix(low[idx:], "<img") {
		return false
	}
	after := idx + 4
	if after >= len(low) {
		return false
	}
	switch low[after] {
	case ' ', '\t', '\n', '\r', '/', '>':
		return true
	default:
		return false
	}
}

func parseHTMLImageTag(raw string) (imageSpec, bool) {
	low := strings.ToLower(raw)
	idx := -1
	for off := 0; off < len(low); {
		rel := strings.Index(low[off:], "<img")
		if rel < 0 {
			break
		}
		cand := off + rel
		if isHTMLImgTagAt(low, cand) {
			idx = cand
			break
		}
		off = cand + 4
	}
	if idx < 0 {
		return imageSpec{}, false
	}
	endIdx := strings.IndexByte(raw[idx:], '>')
	if endIdx < 0 {
		return imageSpec{}, false
	}
	imgChunk := raw[idx : idx+endIdx+1]
	spec := imageSpec{Align: ui.Center}

	// 先检查外层容器 <a href="..."> / <p align="..."> / <div align="..."> / <center>
	if idx > 0 {
		outer := raw[:idx]
		lowOuter := strings.ToLower(outer)
		if am := reHTMLAnchorTag.FindStringSubmatch(outer); am != nil {
			href := am[1]
			if href == "" {
				href = am[2]
			}
			if href == "" {
				href = am[3]
			}
			spec.Href = strings.TrimSpace(href)
		}
		if strings.Contains(lowOuter, "<center") {
			spec.Align = ui.Center
			spec.HasExplicitAlign = true
		}
		if strings.Contains(lowOuter, `align="left"`) || strings.Contains(lowOuter, `align='left'`) {
			spec.Align = ui.Start
			spec.HasExplicitAlign = true
		} else if strings.Contains(lowOuter, `align="right"`) || strings.Contains(lowOuter, `align='right'`) {
			spec.Align = ui.End
			spec.HasExplicitAlign = true
		} else if strings.Contains(lowOuter, `align="center"`) || strings.Contains(lowOuter, `align='center'`) {
			spec.Align = ui.Center
			spec.HasExplicitAlign = true
		}
		if tm := reStyleTxtAlign.FindStringSubmatch(lowOuter); tm != nil {
			if al, ok := parseAlignValue(tm[1]); ok {
				spec.Align = al
				spec.HasExplicitAlign = true
			}
		}
	}

	var titleFallback string
	for _, m := range reHTMLImgAttr.FindAllStringSubmatch(imgChunk, -1) {
		key := strings.ToLower(m[1])
		val := m[2]
		if val == "" {
			val = m[3]
		}
		if val == "" {
			val = m[4]
		}
		switch key {
		case "src":
			spec.Src = strings.TrimSpace(val)
		case "alt":
			spec.Alt = strings.TrimSpace(val)
		case "title":
			titleFallback = strings.TrimSpace(val)
		case "data-align", "align":
			if al, ok := parseAlignValue(val); ok {
				spec.Align = al
				spec.HasExplicitAlign = true
			}
		case "width":
			v := strings.TrimSpace(strings.TrimSuffix(strings.ToLower(val), "px"))
			if strings.HasSuffix(v, "%") {
				if pct, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 32); err == nil && pct > 0 {
					spec.ZoomPct = float32(pct)
				}
			} else if px, err := strconv.ParseFloat(v, 32); err == nil && px > 0 {
				spec.WidthPx = float32(px)
			}
		case "height":
			v := strings.TrimSpace(strings.TrimSuffix(strings.ToLower(val), "px"))
			if !strings.HasSuffix(v, "%") {
				if px, err := strconv.ParseFloat(v, 32); err == nil && px > 0 {
					spec.HeightPx = float32(px)
				}
			}
		case "style":
			if zm := reStyleZoom.FindStringSubmatch(val); zm != nil {
				if pct, err := strconv.ParseFloat(zm[1], 32); err == nil && pct > 0 {
					spec.ZoomPct = float32(pct)
				}
			}
			if wm := reStyleWidth.FindStringSubmatch(val); wm != nil {
				if v, err := strconv.ParseFloat(wm[1], 32); err == nil && v > 0 {
					if wm[2] == "%" {
						spec.ZoomPct = float32(v)
					} else {
						spec.WidthPx = float32(v)
					}
				}
			}
			if hm := reStyleHeight.FindStringSubmatch(val); hm != nil {
				if v, err := strconv.ParseFloat(hm[1], 32); err == nil && v > 0 {
					spec.HeightPx = float32(v)
				}
			}
			if tm := reStyleTxtAlign.FindStringSubmatch(val); tm != nil {
				if al, ok := parseAlignValue(tm[1]); ok {
					spec.Align = al
					spec.HasExplicitAlign = true
				}
			}
		}
	}
	if spec.Alt == "" {
		spec.Alt = titleFallback
	}
	if spec.Src == "" {
		return imageSpec{}, false
	}
	return spec, true
}

// imageSourceKey 只解析地址。全文排版时不能触发图片加载或更新缓存的访问顺序。
func imageSourceKey(rawSrc, baseDir string) string {
	cleaned := strings.TrimSpace(rawSrc)
	// 支持 Markdown 图片可选标题语法：![alt](path "title")
	if idx := strings.IndexAny(cleaned, " \t"); idx > 0 && (strings.Contains(cleaned[idx:], `"`) || strings.Contains(cleaned[idx:], `'`)) {
		cleaned = strings.TrimSpace(cleaned[:idx])
	}
	cleaned = strings.Trim(cleaned, "<>")

	if isRemoteImage(cleaned) {
		return cleaned
	}

	resolved := cleaned
	if unescaped, err := url.PathUnescape(cleaned); err == nil && unescaped != "" {
		resolved = unescaped
	}
	// 处理 file:/// 协议路径
	if len(resolved) >= 8 && strings.EqualFold(resolved[:8], "file:///") {
		if runtime.GOOS == "windows" {
			resolved = resolved[8:]
		} else {
			resolved = resolved[7:]
		}
	}
	if baseDir != "" && !filepath.IsAbs(resolved) {
		resolved = filepath.Join(baseDir, resolved)
	}
	return filepath.Clean(resolved)
}

func isRemoteImage(key string) bool {
	scheme, _, ok := strings.Cut(key, "://")
	return ok && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https"))
}

func resolveImageSource(rawSrc, baseDir string, onLoaded func()) (string, *cachedImage) {
	key := imageSourceKey(rawSrc, baseDir)
	return key, loadImageSource(key, onLoaded)
}

func loadImageSource(key string, onLoaded func()) *cachedImage {
	if isRemoteImage(key) {
		return loadRemoteImage(key, false, onLoaded)
	}
	return loadLocalImage(key, onLoaded)
}

// cachedImageSize 只取尺寸估算块高，避免离屏块的闭包持有已淘汰的位图；像素淘汰后仍回退到轻量尺寸缓存。
func cachedImageSize(key string) (int, int) {
	imgCacheMu.Lock()
	defer imgCacheMu.Unlock()
	if entry := imgCache[key]; entry != nil && entry.width > 0 && entry.height > 0 {
		return entry.width, entry.height
	}
	if dim, ok := imgDimCache[key]; ok && dim.width > 0 && dim.height > 0 {
		return dim.width, dim.height
	}
	return 0, 0
}

func rememberImageDimLocked(key string, width, height int) {
	if key == "" || width <= 0 || height <= 0 {
		return
	}
	imgCacheClock++
	imgDimCache[key] = cachedImageDim{width: width, height: height, lastUsed: imgCacheClock}
	for len(imgDimCache) > imgDimCacheMaxEntries {
		var victimKey string
		var victimSeq uint64
		first := true
		for k, d := range imgDimCache {
			if k == key {
				continue
			}
			if first || d.lastUsed < victimSeq {
				victimKey = k
				victimSeq = d.lastUsed
				first = false
			}
		}
		if first {
			break
		}
		delete(imgDimCache, victimKey)
	}
}

func isPinnedVisibleLocked(v *cachedImage, now time.Time) bool {
	if v == nil {
		return false
	}
	if imgRenderFrame > 0 {
		return v.renderedFrame > 0 && v.renderedFrame+1 >= imgRenderFrame
	}
	return !v.renderedAt.IsZero() && now.Sub(v.renderedAt) < imgVisiblePinWindow
}

func estimateImageSourceBytes(src ui.ImageSource, w, h int) int64 {
	if src == nil {
		return 0
	}
	if _, isSVG := src.(*ui.SVG); isSVG {
		return 4096
	}
	if w > 0 && h > 0 {
		return int64(w) * int64(h) * 4
	}
	return 0
}

func downscaleImageIfNeeded(img image.Image, maxEdge int) image.Image {
	if img == nil || maxEdge <= 0 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxEdge && h <= maxEdge {
		return img
	}
	nw, nh := w, h
	if w >= h {
		nw = maxEdge
		nh = max(1, int(math.Round(float64(h)*float64(maxEdge)/float64(w))))
	} else {
		nh = maxEdge
		nw = max(1, int(math.Round(float64(w)*float64(maxEdge)/float64(h))))
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.BiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

func putImgCacheLocked(key string, entry *cachedImage) {
	if entry == nil {
		return
	}
	if prev, ok := imgCache[key]; ok && prev != nil {
		imgCacheBytes -= prev.bytes
		if entry.renderedFrame == 0 {
			entry.renderedFrame = prev.renderedFrame
		}
		if entry.renderedAt.IsZero() {
			entry.renderedAt = prev.renderedAt
		}
	}
	rememberImageDimLocked(key, entry.width, entry.height)
	imgCacheClock++
	entry.lastUsed = imgCacheClock
	imgCache[key] = entry
	imgCacheBytes += entry.bytes
	evictImgCacheLocked(imgCacheMaxBytes, imgCacheMaxEntries, key, true)
}

func evictImgCacheLocked(keepBytes int64, maxEntries int, protectKey string, pinVisible bool) int {
	if keepBytes < 0 {
		keepBytes = 0
	}
	now := time.Now()
	evicted := 0
	evictPass := func(targetBytes int64, targetEntries int, skipVisible bool) {
		for (targetEntries > 0 && len(imgCache) > targetEntries) || imgCacheBytes > targetBytes {
			var victimKey string
			var victim *cachedImage
			for k, v := range imgCache {
				if k == protectKey || v == nil || v.loading || (skipVisible && isPinnedVisibleLocked(v, now)) {
					continue
				}
				if victim == nil || v.lastUsed < victim.lastUsed {
					victimKey = k
					victim = v
				}
			}
			if victim == nil {
				break
			}
			imgCacheBytes -= victim.bytes
			if imgCacheBytes < 0 {
				imgCacheBytes = 0
			}
			delete(imgCache, victimKey)
			evicted++
		}
	}
	evictPass(keepBytes, maxEntries, pinVisible)
	if pinVisible {
		evictPass(imgCacheVisibleMaxBytes, imgCacheVisibleEntries, false)
	}
	return evicted
}

// TrimImageCache evicts least-recently-used non-loading images until cached bytes <= keepBytes.
func TrimImageCache(keepBytes int64) int {
	imgCacheMu.Lock()
	defer imgCacheMu.Unlock()
	return evictImgCacheLocked(keepBytes, 0, "", false)
}

// ImageCacheStats returns the current entry count and estimated decoded pixel bytes.
func ImageCacheStats() (entries int, totalBytes int64) {
	imgCacheMu.Lock()
	defer imgCacheMu.Unlock()
	return len(imgCache), imgCacheBytes
}

// loadLocalImage 完全异步加载本地图片：UI 主线程零 os.Stat / 零文件打开（避免网络盘或 WSL 路径卡顿主界面），
// 全部文件探测、读盘与缩放到位图解码均在受限后台协程池（semaphore=4）中完成，结束后回调 onLoaded 渐进上屏。
func loadLocalImage(path string, onLoaded func()) *cachedImage {
	now := time.Now()
	imgCacheMu.Lock()
	if cur, ok := imgCache[path]; ok {
		imgCacheClock++
		cur.lastUsed = imgCacheClock
		cur.renderedFrame = imgRenderFrame
		cur.renderedAt = now
		// 缓存已存在时直接返回（零 I/O）；若距上次检查超过 3 秒且未在后台校验，则异步静默检查磁盘是否更新
		needRevalidate := !cur.loading && !cur.revalidating && now.Sub(cur.checkedAt) > 3*time.Second
		if needRevalidate {
			cur.revalidating = true
			prevMod := cur.modTime
			imgCacheMu.Unlock()
			go func(p string, oldMod time.Time, cb func()) {
				localImgDecodeSem <- struct{}{}
				defer func() { <-localImgDecodeSem }()
				st, err := os.Stat(p)
				if err != nil || st.IsDir() {
					imgCacheMu.Lock()
					if c, ok := imgCache[p]; ok {
						c.revalidating = false
						c.checkedAt = time.Now()
					}
					imgCacheMu.Unlock()
					return
				}
				if st.ModTime().Equal(oldMod) {
					imgCacheMu.Lock()
					if c, ok := imgCache[p]; ok {
						c.revalidating = false
						c.checkedAt = time.Now()
					}
					imgCacheMu.Unlock()
					return
				}
				data, rerr := os.ReadFile(p)
				var decoded *cachedImage
				if rerr != nil {
					decoded = &cachedImage{errMsg: i18n.T("读取图片失败：", "Failed to read image: ") + rerr.Error(), modTime: st.ModTime(), checkedAt: time.Now()}
				} else {
					decoded = decodeImageBytes(p, data, st.ModTime())
					decoded.checkedAt = time.Now()
				}
				imgCacheMu.Lock()
				putImgCacheLocked(p, decoded)
				imgCacheMu.Unlock()
				if cb != nil {
					cb()
				}
			}(path, prevMod, onLoaded)
			return cur
		}
		imgCacheMu.Unlock()
		return cur
	}

	dim := imgDimCache[path]
	placeholder := &cachedImage{
		width:         dim.width,
		height:        dim.height,
		renderedFrame: imgRenderFrame,
		renderedAt:    now,
		loading:       true,
		checkedAt:     now,
	}
	putImgCacheLocked(path, placeholder)
	imgCacheMu.Unlock()

	go func(p string, cb func()) {
		localImgDecodeSem <- struct{}{}
		defer func() { <-localImgDecodeSem }()

		var decoded *cachedImage
		st, err := os.Stat(p)
		if err != nil {
			decoded = &cachedImage{errMsg: i18n.T("找不到本地图片文件", "Local image file not found"), checkedAt: time.Now()}
		} else if st.IsDir() {
			decoded = &cachedImage{errMsg: i18n.T("路径指向目录而非图片", "Path is a directory, not an image"), checkedAt: time.Now()}
		} else {
			data, rerr := os.ReadFile(p)
			if rerr != nil {
				decoded = &cachedImage{errMsg: i18n.T("读取图片失败：", "Failed to read image: ") + rerr.Error(), modTime: st.ModTime(), checkedAt: time.Now()}
			} else {
				decoded = decodeImageBytes(p, data, st.ModTime())
				decoded.checkedAt = time.Now()
			}
		}

		imgCacheMu.Lock()
		putImgCacheLocked(p, decoded)
		imgCacheMu.Unlock()

		if cb != nil {
			cb()
		}
	}(path, onLoaded)

	return placeholder
}

func loadRemoteImage(rawURL string, forceReload bool, onLoaded func()) *cachedImage {
	now := time.Now()
	imgCacheMu.Lock()
	if !forceReload {
		if cur, ok := imgCache[rawURL]; ok {
			imgCacheClock++
			cur.lastUsed = imgCacheClock
			cur.renderedFrame = imgRenderFrame
			cur.renderedAt = now
			imgCacheMu.Unlock()
			return cur
		}
	}
	dim := imgDimCache[rawURL]
	entry := &cachedImage{
		width:         dim.width,
		height:        dim.height,
		renderedFrame: imgRenderFrame,
		renderedAt:    now,
		loading:       true,
	}
	putImgCacheLocked(rawURL, entry)
	imgCacheMu.Unlock()

	go func() {
		req, err := http.NewRequest(http.MethodGet, rawURL, nil)
		if err != nil {
			storeRemoteResult(rawURL, &cachedImage{errMsg: i18n.T("无效图片链接", "Invalid image URL")}, onLoaded)
			return
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
		req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
		resp, err := httpClient.Do(req)
		if err != nil {
			storeRemoteResult(rawURL, &cachedImage{errMsg: i18n.T("网络图片加载失败", "Failed to load remote image")}, onLoaded)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			storeRemoteResult(rawURL, &cachedImage{errMsg: fmt.Sprintf("HTTP %d", resp.StatusCode)}, onLoaded)
			return
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			storeRemoteResult(rawURL, &cachedImage{errMsg: i18n.T("下载图片失败", "Failed to download image")}, onLoaded)
			return
		}
		decoded := decodeImageBytes(rawURL, data, time.Now())
		storeRemoteResult(rawURL, decoded, onLoaded)
	}()

	return entry
}

func storeRemoteResult(rawURL string, entry *cachedImage, onLoaded func()) {
	imgCacheMu.Lock()
	putImgCacheLocked(rawURL, entry)
	imgCacheMu.Unlock()
	if onLoaded != nil {
		onLoaded()
	}
}

func decodeImageBytes(pathOrURL string, data []byte, mod time.Time) *cachedImage {
	if len(data) == 0 {
		return &cachedImage{errMsg: i18n.T("图片内容为空", "Empty image data"), modTime: mod}
	}
	ext := strings.ToLower(filepath.Ext(strings.Split(pathOrURL, "?")[0]))
	if ext == ".svg" || strings.Contains(strings.ToLower(string(data[:min(256, len(data))])), "<svg") {
		svg, err := ui.ParseSVG(data)
		if err == nil && svg != nil {
			sw, sh := svg.Size()
			w, h := int(math.Round(float64(sw))), int(math.Round(float64(sh)))
			if w <= 0 || h <= 0 {
				w, h = 420, 260
			}
			return &cachedImage{src: svg, width: w, height: h, bytes: estimateImageSourceBytes(svg, w, h), modTime: mod}
		}
	}
	// 优先调用 MyGo 内置缩放解码器
	if bmp, err := ui.DecodeBitmapScaled(data, maxDecodedImageEdge); err == nil && bmp != nil {
		w, h := bmp.Size()
		return &cachedImage{src: bmp, width: w, height: h, bytes: estimateImageSourceBytes(bmp, w, h), modTime: mod}
	}
	// 回退到 Go 标准库 + x/image 解码器（覆盖 WebP / BMP / 特殊 JPEG）
	if img, _, err := image.Decode(bytes.NewReader(data)); err == nil && img != nil {
		scaled := downscaleImageIfNeeded(img, maxDecodedImageEdge)
		b := scaled.Bounds()
		bmp := ui.NewBitmap(scaled)
		return &cachedImage{src: bmp, width: b.Dx(), height: b.Dy(), bytes: estimateImageSourceBytes(bmp, b.Dx(), b.Dy()), modTime: mod}
	}
	return &cachedImage{errMsg: i18n.T("无法解码图片格式", "Unable to decode image format"), modTime: mod}
}

func fitImageSize(w, h int, spec imageSpec, maxW, maxH float32) (float32, float32) {
	if w <= 0 || h <= 0 {
		if spec.WidthPx > 0 && spec.HeightPx > 0 {
			return spec.WidthPx, spec.HeightPx
		}
		return 360, 220
	}
	fw, fh := float32(w), float32(h)

	// 应用 HTML <img> 中常见的 width / height / zoom 属性
	if spec.WidthPx > 0 && spec.HeightPx > 0 {
		fw = spec.WidthPx
		fh = spec.HeightPx
	} else if spec.WidthPx > 0 {
		ratio := spec.WidthPx / fw
		fw = spec.WidthPx
		fh *= ratio
	} else if spec.HeightPx > 0 {
		ratio := spec.HeightPx / fh
		fh = spec.HeightPx
		fw *= ratio
	} else if spec.ZoomPct > 0 {
		scale := spec.ZoomPct / 100.0
		if scale < 0.1 {
			scale = 0.1
		} else if scale > 4.0 {
			scale = 4.0
		}
		fw *= scale
		fh *= scale
	}

	scale := float32(1)
	if maxW > 0 && fw > maxW {
		scale = maxW / fw
	}
	if maxH > 0 && fh*scale > maxH {
		scale = maxH / fh
	}
	rw, rh := fw*scale, fh*scale
	if rw < 12 {
		rw = 12
	}
	if rh < 12 {
		rh = 12
	}
	return rw, rh
}

// IsStandaloneImageLine reports whether trimmed is a standalone Markdown or HTML image line.
func IsStandaloneImageLine(trimmed string) bool {
	if trimmed == "" {
		return false
	}
	if _, ok := parseMarkdownImageLine(trimmed); ok {
		return true
	}
	if isHTMLImgTagAt(strings.ToLower(trimmed), 0) && hasClosedImgTag(trimmed) {
		closeIdx := strings.IndexByte(trimmed, '>')
		if closeIdx < 0 {
			return false
		}
		rest := strings.TrimSpace(trimmed[closeIdx+1:])
		if rest != "" && !strings.EqualFold(rest, "</img>") {
			return false
		}
		_, ok := parseHTMLImageTag(trimmed)
		return ok
	}
	return false
}

func compactNoteImageBlock(st *editor.State, line int, spec imageSpec, baseDir string, uiState *InteractiveState, onLoaded func(), onOpenLightbox func(src ui.ImageSource, title string, width, height int)) editor.Block {
	estH := float32(46)
	if width, height := cachedImageSize(imageSourceKey(spec.Src, baseDir)); width > 0 && height > 0 {
		_, h := fitImageSize(width, height, spec, 286, 220)
		estH = h + 8
		if spec.Alt != "" {
			estH += 18
		}
	}
	return editor.Block{
		Line:        line,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("图片: ", "Image: ") + spec.Src,
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			e.FillWidth().Padding(4, 0).Children(func() {
				renderNoteImage(c, fmt.Sprintf("note-ed-img-%d", blk.Line), spec, MarkdownNoteRenderOpts{
					BaseDir:        baseDir,
					UIState:        uiState,
					OnAssetLoaded:  onLoaded,
					OnOpenLightbox: onOpenLightbox,
				})
			})
		},
	}
}

func fitBlockImage(width, height int, spec imageSpec, availW float32) (float32, float32) {
	if spec.WidthPx > 0 || spec.HeightPx > 0 || spec.ZoomPct > 0 {
		return fitImageSize(width, height, spec, availW, 0)
	}
	return fitImageSize(width, height, spec, availW, max(float32(520), availW*0.72))
}

// imageBlock 构建真实 GPU 图片渲染块（兼容 Markdown、HTML <img> 与 <picture>、支持八方向窗口式拖拽放大缩小、对齐/外层超链接、点击灯箱大图预览与网络重试）。
func imageBlock(st *editor.State, line, lastLine int, spec imageSpec, baseDir string, viewportW float32, uiState *InteractiveState, onModify func(), onOpenLink func(string), onLoaded func()) editor.Block {
	display := strings.TrimSpace(spec.Alt)
	resolved := imageSourceKey(spec.Src, baseDir)

	availW := float32(860)
	if viewportW > 200 {
		availW = max(float32(120), viewportW-36)
	}
	estH := float32(74)
	if width, height := cachedImageSize(resolved); width > 0 && height > 0 {
		imgW, imgH := fitBlockImage(width, height, spec, availW)
		curH := imgH
		if uiState != nil && uiState.DragImgLine == line && uiState.DragImgCurW > 0 {
			curH = uiState.DragImgCurW * (imgH / imgW)
		} else if uiState != nil && uiState.ImgAnimLine == line && uiState.ImgAnimCurW > 0 {
			curH = uiState.ImgAnimCurW * (imgH / imgW)
		}
		isCompact := width <= 140 && height <= 140 && (spec.WidthPx > 0 || spec.HeightPx > 0)
		if isCompact {
			estH = curH + 14
		} else {
			estH = curH + 40
			if display != "" {
				estH += 18
			}
		}
	}

	label := display
	if label == "" {
		label = filepath.Base(resolved)
	}
	isRemote := isRemoteImage(resolved)

	return editor.Block{
		Line:        line,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("图片: ", "Image: ") + label,
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			// 仅在编辑器实际绘制该块时加载。解码完成触发的全文重排不会重新请求离屏图片。
			entry := loadImageSource(resolved, onLoaded)

			jumpToEdit := func() {
				off := st.Buffer.Offset(editor.Pos{Line: blk.Line, Col: 0})
				st.Select(off, off)
			}

			e.Padding(6, 0).Children(func() {
				if entry != nil && (entry.src != nil || (entry.loading && entry.width > 0 && entry.height > 0)) {
					liveAvailW := availW
					if bnd := e.LayoutBounds(); bnd.W > 48 {
						liveAvailW = max(float32(80), bnd.W-8)
					}
					imgW, imgH := fitBlockImage(entry.width, entry.height, spec, liveAvailW)
					maxDragW := min(float32(2400), max(liveAvailW, float32(entry.width)*2.5, float32(1600)))
					now := c.Now()
					reduceMotion := c.Preferences().ReduceMotion
					draggingThis := uiState != nil && uiState.DragImgLine == blk.Line && uiState.DragImgTargetW > 0
					animatingThis := !draggingThis && uiState != nil && uiState.ImgAnimLine == blk.Line && uiState.ImgAnimCurW > 0

					if draggingThis && imgW > 0 {
						dt := now.Sub(uiState.DragImgLastAt)
						if uiState.DragImgLastAt.IsZero() {
							dt = 16 * time.Millisecond
						}
						uiState.DragImgLastAt = now
						nextCurW := smoothStepWidth(uiState.DragImgCurW, uiState.DragImgTargetW, dt, 0.026, reduceMotion)
						uiState.DragImgCurW = nextCurW
						if math.Abs(float64(uiState.DragImgTargetW-nextCurW)) > 0.25 {
							c.AnimationFrame()
						}
					} else if animatingThis && imgW > 0 {
						targetW := uiState.ImgAnimTargetW
						if targetW <= 0 {
							targetW = imgW
						}
						dt := now.Sub(uiState.ImgAnimLastAt)
						if uiState.ImgAnimLastAt.IsZero() {
							dt = 16 * time.Millisecond
						}
						uiState.ImgAnimLastAt = now
						nextCurW := smoothStepWidth(uiState.ImgAnimCurW, targetW, dt, 0.055, reduceMotion)
						uiState.ImgAnimCurW = nextCurW
						if math.Abs(float64(targetW-nextCurW)) <= 0.25 {
							uiState.ImgAnimLine = -1
							uiState.ImgAnimCurW = 0
							uiState.ImgAnimTargetW = 0
							uiState.ImgAnimLastAt = time.Time{}
							animatingThis = false
						} else {
							c.AnimationFrame()
						}
					}

					renderW, renderH := imgW, imgH
					if draggingThis && uiState.DragImgCurW > 0 && imgW > 0 {
						renderW = uiState.DragImgCurW
						renderH = renderW * (imgH / imgW)
					} else if animatingThis && uiState.ImgAnimCurW > 0 && imgW > 0 {
						renderW = uiState.ImgAnimCurW
						renderH = renderW * (imgH / imgW)
					}
					naturalCompact := (entry.width > 0 && entry.height > 0 && entry.width <= 140 && entry.height <= 140) ||
						((entry.width <= 0 || entry.height <= 0) && renderW <= 140 && renderH <= 140)
					isCompactLogo := naturalCompact && (spec.WidthPx > 0 || spec.HeightPx > 0) && !draggingThis && !animatingThis

					box := ui.Column(c).FillWidth().AlignItems(spec.Align).Gap(4)
					boxHovered := box.Hovered()
					stageAvailW := liveAvailW
					if bnd := box.LayoutBounds(); bnd.W > 40 {
						stageAvailW = bnd.W
					}
					box.Children(func() {
						var imgClicked bool
						renderFrame := func() {
							frame := ui.Box(c.Key(fmt.Sprintf("img-frame-%d", blk.Line))).Clip()
							if isCompactLogo {
								frame.Padding(2).Radius(8)
								if boxHovered {
									frame.Background(t.Surface.Alpha(0.75)).Border(1, t.Border.Alpha(0.7))
								}
							} else {
								frame.Padding(3).Radius(8).Background(t.Surface).Border(1, t.Border)
							}
							var anyEdgeHovered bool
							frame.Children(func() {
								if entry.src != nil {
									imgEl := ui.Image(c.Key(fmt.Sprintf("img-view-%d", blk.Line)), entry.src).
										Size(renderW, renderH).Fit(ui.Contain).Radius(5)
									if spec.Href != "" && onOpenLink != nil {
										imgEl.Cursor(ui.CursorPointer)
									} else if uiState != nil {
										imgEl.Cursor(ui.CursorZoomIn)
									}
									if imgEl.Clicked() {
										imgClicked = true
									}
								} else {
									// 异步解码中：按图片头真实宽高精确占位，解码完成后无跳动渐进上屏
									ui.Column(c).Size(renderW, renderH).Radius(5).Background(t.Surface).
										Justify(ui.Center).AlignItems(ui.Center).Gap(4).Children(func() {
										ui.Text(c, i18n.T("图片解码中…", "Decoding image…")).FontSize(11.5).TextColor(t.TextMuted)
									})
								}

								// 窗口式四边+四角八方向透明拖拽手柄（自由放大超出默认栏宽或缩小，双击恢复默认自适应）
								if entry.src != nil && uiState != nil && !isCompactLogo && st != nil && st.Buffer != nil && !st.ReadOnly {
									grip := min(float32(8), min(renderW, renderH)*0.22)
									corner := min(float32(14), min(renderW, renderH)*0.30)
									type resizeSpec struct {
										dir    string
										cursor ui.Cursor
										place  func(h ui.Element)
									}
									handles := []resizeSpec{
										{"n", ui.CursorResizeNS, func(h ui.Element) { h.Left(corner).Right(corner).Top(0).Height(grip) }},
										{"s", ui.CursorResizeNS, func(h ui.Element) { h.Left(corner).Right(corner).Bottom(0).Height(grip) }},
										{"w", ui.CursorResizeEW, func(h ui.Element) { h.Top(corner).Bottom(corner).Left(0).Width(grip) }},
										{"e", ui.CursorResizeEW, func(h ui.Element) { h.Top(corner).Bottom(corner).Right(0).Width(grip) }},
										{"nw", ui.CursorResizeNWSE, func(h ui.Element) { h.Left(0).Top(0).Size(corner, corner) }},
										{"ne", ui.CursorResizeNESW, func(h ui.Element) { h.Right(0).Top(0).Size(corner, corner) }},
										{"sw", ui.CursorResizeNESW, func(h ui.Element) { h.Left(0).Bottom(0).Size(corner, corner) }},
										{"se", ui.CursorResizeNWSE, func(h ui.Element) { h.Right(0).Bottom(0).Size(corner, corner) }},
									}
									for _, hs := range handles {
										dir := hs.dir
										hKey := fmt.Sprintf("img-resize-%s-%d", dir, blk.Line)
										hEl := ui.Box(c.Key(hKey)).
											Absolute().Cursor(hs.cursor).Background(ui.Transparent)
										hs.place(hEl)
										if hEl.Hovered() {
											anyEdgeHovered = true
										}
										if uiState.DragImgLine == blk.Line && uiState.DragImgHandleKey == hKey {
											anyEdgeHovered = true
										}
										if hEl.DoubleClicked() {
											uiState.ImgAnimLine = blk.Line
											uiState.ImgAnimCurW = renderW
											uiState.ImgAnimTargetW = 0
											uiState.ImgAnimLastAt = now
											uiState.DragImgLine = -1
											uiState.DragImgHandleKey = ""
											uiState.DragImgStartW = 0
											uiState.DragImgStartH = 0
											uiState.DragImgAccumX = 0
											uiState.DragImgAccumY = 0
											uiState.DragImgTargetW = 0
											uiState.DragImgCurW = 0
											uiState.DragImgLastAt = time.Time{}
											clearImageWidthInBuffer(st.Buffer, blk.Line, blk.Line+(lastLine-line), spec)
											if onModify != nil {
												onModify()
											}
											uiState.Rev++
											c.AnimationFrame()
										} else {
											dx, dy, held := hEl.Dragged()
											switch {
											case held:
												if uiState.DragImgHandleKey != hKey || uiState.DragImgLine != blk.Line {
													uiState.DragImgLine = blk.Line
													uiState.DragImgHandleKey = hKey
													uiState.DragImgStartW = renderW
													uiState.DragImgStartH = renderH
													uiState.DragImgAccumX = 0
													uiState.DragImgAccumY = 0
													uiState.DragImgTargetW = renderW
													uiState.DragImgCurW = renderW
													uiState.DragImgLastAt = now
													uiState.ImgAnimLine = -1
													uiState.ImgAnimCurW = 0
													uiState.ImgAnimTargetW = 0
													uiState.ImgAnimLastAt = time.Time{}
												}
												if dx != 0 || dy != 0 {
													uiState.DragImgAccumX += dx
													uiState.DragImgAccumY += dy
													aspect := float32(1)
													if uiState.DragImgStartH > 0 {
														aspect = uiState.DragImgStartW / uiState.DragImgStartH
													}
													calcHorizW := func(signedDX float32) float32 {
														if spec.Align == ui.Center {
															return centerWidthFromDelta(uiState.DragImgStartW, stageAvailW, signedDX)
														}
														return uiState.DragImgStartW + signedDX
													}
													var nextW float32
													switch dir {
													case "e":
														nextW = calcHorizW(uiState.DragImgAccumX)
													case "w":
														nextW = calcHorizW(-uiState.DragImgAccumX)
													case "s":
														nextW = uiState.DragImgStartW + uiState.DragImgAccumY*aspect
													case "n":
														nextW = uiState.DragImgStartW - uiState.DragImgAccumY*aspect
													case "se":
														dwX := calcHorizW(uiState.DragImgAccumX) - uiState.DragImgStartW
														nextW = uiState.DragImgStartW + pickDominantDelta(dwX, uiState.DragImgAccumY*aspect)
													case "sw":
														dwX := calcHorizW(-uiState.DragImgAccumX) - uiState.DragImgStartW
														nextW = uiState.DragImgStartW + pickDominantDelta(dwX, uiState.DragImgAccumY*aspect)
													case "ne":
														dwX := calcHorizW(uiState.DragImgAccumX) - uiState.DragImgStartW
														nextW = uiState.DragImgStartW + pickDominantDelta(dwX, -uiState.DragImgAccumY*aspect)
													case "nw":
														dwX := calcHorizW(-uiState.DragImgAccumX) - uiState.DragImgStartW
														nextW = uiState.DragImgStartW + pickDominantDelta(dwX, -uiState.DragImgAccumY*aspect)
													}
													if nextW < 80 {
														nextW = 80
													} else if nextW > maxDragW {
														nextW = maxDragW
													}
													uiState.DragImgTargetW = nextW
													c.AnimationFrame()
												}
											case uiState.DragImgLine == blk.Line && uiState.DragImgHandleKey == hKey:
												canceled := hEl.PressCanceled()
												targetW := uiState.DragImgTargetW
												prevCurW := uiState.DragImgCurW
												startW := uiState.DragImgStartW
												uiState.DragImgLine = -1
												uiState.DragImgHandleKey = ""
												uiState.DragImgAccumX = 0
												uiState.DragImgAccumY = 0
												uiState.DragImgStartW = 0
												uiState.DragImgStartH = 0
												uiState.DragImgTargetW = 0
												uiState.DragImgCurW = 0
												uiState.DragImgLastAt = time.Time{}
												finalW := int(math.Round(float64(targetW)))
												if !canceled && finalW >= 80 && math.Abs(float64(finalW)-float64(imgW)) >= 4 {
													if prevCurW > 0 && math.Abs(float64(prevCurW)-float64(finalW)) > 0.5 {
														uiState.ImgAnimLine = blk.Line
														uiState.ImgAnimCurW = prevCurW
														if float32(finalW) > liveAvailW {
															uiState.ImgAnimTargetW = 0
														} else {
															uiState.ImgAnimTargetW = float32(finalW)
														}
														uiState.ImgAnimLastAt = now
													}
													writeImageWidthToBuffer(st.Buffer, blk.Line, blk.Line+(lastLine-line), spec, finalW)
													if onModify != nil {
														onModify()
													}
													uiState.Rev++
													c.AnimationFrame()
												} else if prevCurW > 0 && math.Abs(float64(prevCurW)-float64(startW)) > 0.5 {
													uiState.ImgAnimLine = blk.Line
													uiState.ImgAnimCurW = prevCurW
													uiState.ImgAnimTargetW = 0
													uiState.ImgAnimLastAt = now
													c.AnimationFrame()
												}
											}
										}
									}
								}
							})
							if anyEdgeHovered || draggingThis {
								frame.Border(1.5, t.Accent.Alpha(0.78))
							}
						}
						framePad := float32(6)
						if isCompactLogo {
							framePad = 4
						}
						overflowsX := renderW+framePad > stageAvailW
						stageMinW := max(stageAvailW, renderW+framePad)
						// 始终保持 ScrollHorizontal 与 img-stage 挂载，防止跨 availW 阈值时 reparent 丢失手柄捕获
						ui.ScrollHorizontal(c.Key(fmt.Sprintf("img-scroll-%d", blk.Line))).
							FillWidth().Scrollbars(overflowsX).Children(func() {
							ui.Row(c.Key(fmt.Sprintf("img-stage-%d", blk.Line))).
								MinWidth(stageMinW).
								Shrink(0).
								Justify(spec.Align).
								AlignItems(ui.Start).
								Children(renderFrame)
						})
						if imgClicked && entry.src != nil && !draggingThis {
							if spec.Href != "" && onOpenLink != nil {
								onOpenLink(spec.Href)
							} else if uiState != nil {
								uiState.OpenLightbox(entry.src, label, entry.width, entry.height)
								c.AnimationFrame()
							}
						}

						if !isCompactLogo {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								if display != "" {
									ui.Text(c, display).FontSize(12).TextColor(t.TextMuted)
								}
								if draggingThis {
									wPx := int(math.Round(float64(renderW)))
									hPx := int(math.Round(float64(renderH)))
									dimLabel := i18n.Tf("%d×%d px", "%d×%d px", wPx, hPx)
									if entry.width > 0 {
										pct := int(math.Round(float64(renderW) / float64(entry.width) * 100))
										dimLabel = i18n.Tf("%d×%d px (%d%%)", "%d×%d px (%d%%)", wPx, hPx, pct)
									}
									ui.Text(c, dimLabel).FontSize(10.5).Bold().TextColor(t.Accent)
								} else if entry.width > 0 && entry.height > 0 {
									ui.Text(c, fmt.Sprintf("%d×%d", entry.width, entry.height)).
										FontSize(10.5).TextColor(t.TextMuted.Alpha(0.65))
								}
								if ui.Button(c.Key("img-edit"), i18n.T("编辑源码", "Edit Source")).FontSize(10.5).
									Padding(1, 6).Radius(4).Border(0, ui.Transparent).
									Background(ui.Transparent).TextColor(t.TextMuted).Clicked() {
									jumpToEdit()
								}
							})
						} else if boxHovered {
							ui.Row(c).Absolute().Right(0).Top(4).Children(func() {
								if ui.Button(c.Key("img-edit-compact"), i18n.T("编辑源码", "Edit Source")).FontSize(10).
									Padding(1, 6).Radius(4).Border(1, t.Border.Alpha(0.7)).
									Background(t.Surface).TextColor(t.TextMuted).Clicked() {
									jumpToEdit()
								}
							})
						}
					})
					return
				}

				// 加载中或加载失败时的清晰卡片（支持远程图片一键重试）
				ui.Row(c).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center).
					Background(t.Surface).Border(1, t.Border).Radius(7).Children(func() {
					badge := i18n.T("图片", "Image")
					badgeColor := t.Accent
					if entry != nil && entry.loading {
						badge = i18n.T("加载中", "Loading")
					} else if entry != nil && entry.errMsg != "" {
						badge = i18n.T("未加载", "Failed")
						badgeColor = t.Warning
					}
					ui.Text(c, badge).FontSize(11).Bold().Padding(2, 7).Radius(4).
						Background(badgeColor.Alpha(0.14)).TextColor(badgeColor)

					ui.Column(c).Gap(2).Grow(1).Children(func() {
						title := display
						if title == "" {
							title = filepath.Base(resolved)
						}
						ui.Text(c, title).FontSize(12.5).Bold()
						sub := resolved
						if entry != nil && entry.errMsg != "" {
							sub = entry.errMsg + " · " + resolved
						}
						ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine()
					})

					if isRemote && entry != nil && !entry.loading {
						if ui.Button(c.Key("img-retry"), i18n.T("重试", "Retry")).KeepFocus().FontSize(11).
							Padding(2, 7).Radius(4).Border(0, ui.Transparent).
							Background(t.Accent.Alpha(0.12)).TextColor(t.Accent).Clicked() {
							loadRemoteImage(resolved, true, onLoaded)
						}
					}
					if ui.Button(c.Key("img-card-edit"), i18n.T("编辑源码", "Edit Source")).FontSize(11).
						Padding(2, 7).Radius(4).Border(0, ui.Transparent).
						Background(ui.Transparent).TextColor(t.TextMuted).Clicked() {
						jumpToEdit()
					}
				})
			})
		},
	}
}

var (
	reHTMLImgOpen        = regexp.MustCompile(`(?i)<img\b`)
	reHTMLWidthAttr      = regexp.MustCompile(`(?i)\bwidth\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	reHTMLWidthAttrFull  = regexp.MustCompile(`(?i)\s*\bwidth\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	reHTMLHeightAttrFull = regexp.MustCompile(`(?i)\s*\bheight\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	reHTMLStyleAttr      = regexp.MustCompile(`(?i)\s*\bstyle\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reStyleZoomDecl      = regexp.MustCompile(`(?i)\bzoom\s*:\s*[^;"]+;?\s*`)
)

// centerWidthFromDelta 计算居中对齐图片跨越 availW 时的连续对称/单侧混合映射，避免斜率突变造成跳动。
func centerWidthFromDelta(startW, availW, dw float32) float32 {
	if availW <= 0 {
		return startW + dw
	}
	if startW <= availW {
		dwCross := (availW - startW) * 0.5
		if dw <= dwCross {
			return startW + 2*dw
		}
		return availW + (dw - dwCross)
	}
	dwCross := availW - startW
	if dw >= dwCross {
		return startW + dw
	}
	return availW + 2*(dw-dwCross)
}

// smoothStepWidth 按帧间隔以指数阻尼平滑逼近目标宽度；关闭动效或 dt<=0 时直接贴合。
func smoothStepWidth(cur, target float32, dt time.Duration, tauSec float64, reduceMotion bool) float32 {
	if reduceMotion || cur <= 0 || dt <= 0 || math.Abs(float64(target-cur)) <= 0.25 {
		return target
	}
	dtSec := dt.Seconds()
	if dtSec > 0.05 {
		dtSec = 0.05
	}
	alpha := float32(1 - math.Exp(-dtSec/tauSec))
	return cur + (target-cur)*alpha
}

func pickDominantDelta(dwX, dwY float32) float32 {
	if math.Abs(float64(dwX)) >= math.Abs(float64(dwY)) {
		return dwX
	}
	return dwY
}

func clearImageWidthInBuffer(b *editor.Buffer, first, last int, spec imageSpec) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return
	}
	if last < first || last >= b.LineCount() {
		last = first
	}
	startOff := b.Offset(editor.Pos{Line: first, Col: 0})
	endOff := b.Offset(editor.Pos{Line: last, Col: len(strings.TrimRight(b.Line(last), "\r"))})
	raw := b.Slice(startOff, endOff)
	if m := reHTMLImgOpen.FindStringIndex(raw); m != nil {
		idx := m[0]
		if closeRel := strings.IndexByte(raw[idx:], '>'); closeRel >= 0 {
			imgEnd := idx + closeRel + 1
			imgTag := stripZoomFromHTMLStyle(raw[idx:imgEnd])
			imgTag = reHTMLWidthAttrFull.ReplaceAllString(imgTag, "")
			imgTag = reHTMLHeightAttrFull.ReplaceAllString(imgTag, "")
			next := raw[:idx] + imgTag + raw[imgEnd:]
			if next != raw {
				b.Edit(editor.Edit{Start: startOff, End: endOff, Text: next})
			}
		}
		return
	}
	if spec.WidthPx > 0 || spec.ZoomPct > 0 {
		altEsc := strings.ReplaceAll(spec.Alt, "\r", "")
		srcEsc := strings.TrimSpace(spec.Src)
		md := fmt.Sprintf("![%s](%s)", altEsc, srcEsc)
		if href := strings.TrimSpace(spec.Href); href != "" {
			md = fmt.Sprintf("[%s](%s)", md, href)
		}
		if md != raw {
			b.Edit(editor.Edit{Start: startOff, End: endOff, Text: md})
		}
	}
}

// stripZoomFromHTMLStyle 清理 <img> 内联 style 中的旧 zoom 声明（若清理后 style 为空则移除整个 style 属性），
// 防止写入 width 属性后在浏览器中与 zoom 叠加双重缩放。
func stripZoomFromHTMLStyle(raw string) string {
	return reHTMLStyleAttr.ReplaceAllStringFunc(raw, func(match string) string {
		sub := reHTMLStyleAttr.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		val := sub[1]
		quote := `"`
		if val == "" && sub[2] != "" {
			val = sub[2]
			quote = `'`
		}
		cleaned := strings.TrimSpace(reStyleZoomDecl.ReplaceAllString(val, ""))
		cleaned = strings.Trim(cleaned, "; ")
		if cleaned == "" {
			return ""
		}
		return " style=" + quote + cleaned + quote
	})
}

// writeImageWidthToBuffer 将拖拽后的图片宽度写回文档源码：
//   - HTML <img>：更新或插入 width 属性并清理旧 style="zoom:...%"，保留外层 <a href="..."> 等包裹标签；
//   - 带超链接的 Markdown 图片 [![alt](src)](href)：转换为 <a href="..."><img ... width="NNN" /></a> 完整保留超链接；
//   - 普通 Markdown 图片 ![alt](src)：转换为带 width 的 <img ... /> 标签。
func writeImageWidthToBuffer(b *editor.Buffer, first, last int, spec imageSpec, widthPx int) {
	if b == nil || first < 0 || first >= b.LineCount() || widthPx <= 0 {
		return
	}
	if last < first || last >= b.LineCount() {
		last = first
	}
	startOff := b.Offset(editor.Pos{Line: first, Col: 0})
	endOff := b.Offset(editor.Pos{Line: last, Col: len(strings.TrimRight(b.Line(last), "\r"))})
	raw := b.Slice(startOff, endOff)
	widthAttr := fmt.Sprintf(`width="%d"`, widthPx)

	var next string
	if m := reHTMLImgOpen.FindStringIndex(raw); m != nil {
		idx := m[0]
		if closeRel := strings.IndexByte(raw[idx:], '>'); closeRel >= 0 {
			imgEnd := idx + closeRel + 1
			imgTag := stripZoomFromHTMLStyle(raw[idx:imgEnd])
			imgTag = reHTMLHeightAttrFull.ReplaceAllString(imgTag, "")
			if reHTMLWidthAttr.MatchString(imgTag) {
				imgTag = reHTMLWidthAttr.ReplaceAllString(imgTag, widthAttr)
			} else {
				insAt := len(imgTag) - 1
				if insAt > 0 && imgTag[insAt-1] == '/' {
					insAt--
				}
				imgTag = strings.TrimRight(imgTag[:insAt], " ") + " " + widthAttr + " " + strings.TrimLeft(imgTag[insAt:], " ")
			}
			next = raw[:idx] + imgTag + raw[imgEnd:]
		}
	}
	if next == "" {
		altEsc := strings.ReplaceAll(spec.Alt, `"`, `&quot;`)
		srcEsc := strings.ReplaceAll(strings.TrimSpace(spec.Src), `"`, `&quot;`)
		imgTag := fmt.Sprintf(`<img src="%s" alt="%s" %s />`, srcEsc, altEsc, widthAttr)
		if href := strings.TrimSpace(spec.Href); href != "" {
			hrefEsc := strings.ReplaceAll(href, `"`, `&quot;`)
			next = fmt.Sprintf(`<a href="%s">%s</a>`, hrefEsc, imgTag)
		} else {
			next = imgTag
		}
	}
	b.Edit(editor.Edit{Start: startOff, End: endOff, Text: next})
}

var (
	reSingleWrapperOpen  = regexp.MustCompile(`(?is)^<(p|div|center)\b([^>]*)>(.*)$`)
	reSingleWrapperClose = regexp.MustCompile(`(?is)</(p|div|center)>\s*$`)
)

// parseInlineImagesFromLine 解析单行内的 1 个或多个并排图片/徽章（支持 `[![alt](src)](href)`、`![alt](src)`、`<a ...><img ...></a>`、`<img ...>`），
// 允许外层单行包裹 `<p align="...">...</p>` / `<div align="...">...</div>` / `<center>...</center>`，仅允许空格或 `&nbsp;` 分隔。
func parseInlineImagesFromLine(trimmed string, defaultAlign ui.Align) ([]imageSpec, ui.Align, bool) {
	s := strings.TrimSpace(trimmed)
	if s == "" {
		return nil, defaultAlign, false
	}
	align := defaultAlign

	if m := reSingleWrapperOpen.FindStringSubmatch(s); m != nil {
		tag := strings.ToLower(m[1])
		attrs := m[2]
		rest := m[3]
		closeRe := "</" + tag + ">"
		lowRest := strings.ToLower(rest)
		if strings.HasSuffix(strings.TrimSpace(lowRest), closeRe) {
			idx := strings.LastIndex(lowRest, closeRe)
			if idx >= 0 && strings.TrimSpace(rest[idx+len(closeRe):]) == "" {
				if tag == "center" {
					align = ui.Center
				}
				if al, ok := parseAlignFromTagAttrs(attrs); ok {
					align = al
				}
				s = strings.TrimSpace(rest[:idx])
			}
		}
	}
	if s == "" {
		return nil, align, false
	}

	var specs []imageSpec
	i := 0
	n := len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i+6 <= n && strings.EqualFold(s[i:i+6], "&nbsp;") {
			i += 6
			continue
		}
		if i >= n {
			break
		}

		// 1. [![alt](src)](href)
		if strings.HasPrefix(s[i:], "[![") {
			brRel := strings.IndexByte(s[i+3:], ']')
			if brRel < 0 {
				return nil, align, false
			}
			br1 := i + 3 + brRel
			if br1+1 >= n || s[br1+1] != '(' {
				return nil, align, false
			}
			par1 := findClosingParen(s, br1+1)
			if par1 < 0 || par1+2 >= n || s[par1+1] != ']' || s[par1+2] != '(' {
				return nil, align, false
			}
			par2 := findClosingParen(s, par1+2)
			if par2 < 0 {
				return nil, align, false
			}
			src := strings.TrimSpace(s[br1+2 : par1])
			href := strings.TrimSpace(s[par1+3 : par2])
			if src == "" {
				return nil, align, false
			}
			specs = append(specs, imageSpec{Alt: s[i+3 : br1], Src: src, Href: href, Align: align})
			i = par2 + 1
			continue
		}

		// 2. ![alt](src)
		if strings.HasPrefix(s[i:], "![") {
			brRel := strings.IndexByte(s[i+2:], ']')
			if brRel < 0 {
				return nil, align, false
			}
			br := i + 2 + brRel
			if br+1 >= n || s[br+1] != '(' {
				return nil, align, false
			}
			par := findClosingParen(s, br+1)
			if par < 0 {
				return nil, align, false
			}
			src := strings.TrimSpace(s[br+2 : par])
			if src == "" {
				return nil, align, false
			}
			specs = append(specs, imageSpec{Alt: s[i+2 : br], Src: src, Align: align})
			i = par + 1
			continue
		}

		// 3. <a ...><img ...></a>
		if i+2 < n && (s[i] == '<') && (s[i+1] == 'a' || s[i+1] == 'A') && (s[i+2] == ' ' || s[i+2] == '\t' || s[i+2] == '>') {
			lowRest := strings.ToLower(s[i:])
			closeIdx := strings.Index(lowRest, "</a>")
			if closeIdx < 0 {
				return nil, align, false
			}
			chunk := s[i : i+closeIdx+4]
			// 确认 <a> 内部除 <img ...> 与空白外没有其他非标签文本
			if imgSp, ok := parseHTMLImageTag(chunk); ok && isAnchorOnlyImage(chunk) {
				if !imgSp.HasExplicitAlign {
					imgSp.Align = align
				}
				specs = append(specs, imgSp)
				i += closeIdx + 4
				continue
			}
			return nil, align, false
		}

		// 4. <img ...>
		if i+4 < n && strings.EqualFold(s[i:i+4], "<img") && (s[i+4] == ' ' || s[i+4] == '\t' || s[i+4] == '/' || s[i+4] == '>') {
			closeIdx := strings.IndexByte(s[i:], '>')
			if closeIdx < 0 {
				return nil, align, false
			}
			chunk := s[i : i+closeIdx+1]
			imgSp, ok := parseHTMLImageTag(chunk)
			if !ok {
				return nil, align, false
			}
			if !imgSp.HasExplicitAlign {
				imgSp.Align = align
			}
			specs = append(specs, imgSp)
			i += closeIdx + 1
			continue
		}

		return nil, align, false
	}

	return specs, align, len(specs) > 0
}

func isAnchorOnlyImage(chunk string) bool {
	openEnd := strings.IndexByte(chunk, '>')
	closeStart := strings.LastIndex(strings.ToLower(chunk), "</a>")
	if openEnd < 0 || closeStart <= openEnd {
		return false
	}
	inner := strings.TrimSpace(chunk[openEnd+1 : closeStart])
	low := strings.ToLower(inner)
	if !strings.HasPrefix(low, "<img") {
		return false
	}
	gt := strings.IndexByte(inner, '>')
	return gt >= 0 && strings.TrimSpace(inner[gt+1:]) == ""
}

func parseAlignFromTagAttrs(attrs string) (ui.Align, bool) {
	for _, m := range reHTMLImgAttr.FindAllStringSubmatch(attrs, -1) {
		key := strings.ToLower(m[1])
		val := m[2]
		if val == "" {
			val = m[3]
		}
		if val == "" {
			val = m[4]
		}
		switch key {
		case "align":
			if al, ok := parseAlignValue(val); ok {
				return al, true
			}
		case "style":
			if tm := reStyleTxtAlign.FindStringSubmatch(val); tm != nil {
				if al, ok := parseAlignValue(tm[1]); ok {
					return al, true
				}
			}
		}
	}
	return ui.Start, false
}

// isLikelyBadgeSpec 判断图片是否属于状态徽章/小图标（如 shields.io、badgen.net、带链接的小图或显式高度 <= 36px）。
func isLikelyBadgeSpec(spec imageSpec) bool {
	if spec.HeightPx > 0 && spec.HeightPx <= 36 {
		return true
	}
	low := strings.ToLower(spec.Src)
	if strings.Contains(low, "shields.io") ||
		strings.Contains(low, "badgen.net") ||
		strings.Contains(low, "badge") ||
		strings.Contains(low, "codecov.io") ||
		strings.Contains(low, "coveralls.io") {
		return true
	}
	return spec.Href != ""
}

// detectBadgeRowRange 检测并排图片或连续多行状态徽章（如 README 顶部一排 shields.io 徽章），
// 将它们合并为一行自适应折行（Wrap）的精致徽章排。
func detectBadgeRowRange(b *editor.Buffer, first int, containerAlign ui.Align, hasContainerAlign bool) ([]imageSpec, ui.Align, int, bool) {
	if b == nil || first < 0 || first >= b.LineCount() {
		return nil, ui.Start, first, false
	}
	baseAlign := ui.Start
	if hasContainerAlign {
		baseAlign = containerAlign
	}

	trimmed := strings.TrimSpace(strings.TrimRight(b.Line(first), "\r"))
	specs, lineAlign, ok := parseInlineImagesFromLine(trimmed, baseAlign)
	if !ok || len(specs) == 0 {
		return nil, ui.Start, first, false
	}

	if len(specs) >= 2 {
		return specs, lineAlign, first, true
	}

	if !isLikelyBadgeSpec(specs[0]) {
		return nil, ui.Start, first, false
	}

	all := make([]imageSpec, 0, 8)
	all = append(all, specs...)
	last := first
	for ln := first + 1; ln < b.LineCount(); ln++ {
		nextTrim := strings.TrimSpace(strings.TrimRight(b.Line(ln), "\r"))
		if nextTrim == "" {
			break
		}
		more, _, okMore := parseInlineImagesFromLine(nextTrim, lineAlign)
		if !okMore || len(more) == 0 {
			break
		}
		allBadge := true
		for _, m := range more {
			if !isLikelyBadgeSpec(m) {
				allBadge = false
				break
			}
		}
		if !allBadge {
			break
		}
		all = append(all, more...)
		last = ln
	}
	return all, lineAlign, last, true
}

func badgeRowBlock(
	st *editor.State,
	first, last int,
	specs []imageSpec,
	align ui.Align,
	baseDir string,
	uiState *InteractiveState,
	onOpenLink func(string),
	onLoaded func(),
) editor.Block {
	estH := float32(34)
	for _, sp := range specs {
		if sp.HeightPx > 34 && sp.HeightPx < 180 {
			estH = max(estH, sp.HeightPx+12)
		}
	}

	return editor.Block{
		Line:        first,
		Height:      estH,
		Interactive: true,
		Label:       i18n.T("徽章/图片行", "Badges / Image Row"),
		Content: func(c *ui.Context, e ui.Element, blk editor.Block) {
			t := c.Theme()
			jumpToEdit := func() {
				if st != nil && st.Buffer != nil && blk.Line < st.Buffer.LineCount() {
					off := st.Buffer.Offset(editor.Pos{Line: blk.Line, Col: 0})
					st.Select(off, off)
				}
			}

			e.Padding(4, 0).Children(func() {
				row := ui.Row(c.Key(fmt.Sprintf("badge-row-%d", blk.Line))).
					FillWidth().Wrap().Gap(6).Justify(align).AlignItems(ui.Center)
				rowHovered := row.Hovered()
				rowMaxW := float32(320)
				if bnd := e.LayoutBounds(); bnd.W > 48 {
					rowMaxW = min(rowMaxW, max(float32(80), bnd.W-8))
				}
				var itemHandled bool
				row.Children(func() {
					for idx, sp := range specs {
						sp := sp
						resolved, entry := resolveImageSource(sp.Src, baseDir, onLoaded)
						itemKey := fmt.Sprintf("badge-%d-%d", blk.Line, idx)

						if entry != nil && entry.src != nil {
							maxH := float32(160)
							maxW := rowMaxW
							if isLikelyBadgeSpec(sp) && sp.WidthPx == 0 && sp.HeightPx == 0 && sp.ZoomPct == 0 {
								maxH = 26
								maxW = min(rowMaxW, float32(280))
							}
							w, h := fitImageSize(entry.width, entry.height, sp, maxW, maxH)
							imgEl := ui.Image(c.Key(itemKey), entry.src).Size(w, h).Fit(ui.Contain).Radius(3)
							if sp.Href != "" && onOpenLink != nil {
								imgEl.Cursor(ui.CursorPointer)
							}
							if imgEl.Clicked() {
								itemHandled = true
								if sp.Href != "" && onOpenLink != nil {
									onOpenLink(sp.Href)
								} else if uiState != nil {
									title := strings.TrimSpace(sp.Alt)
									if title == "" {
										title = filepath.Base(resolved)
									}
									uiState.OpenLightbox(entry.src, title, entry.width, entry.height)
									c.AnimationFrame()
								}
							}
							continue
						}

						// 加载中或加载失败：紧凑胶囊占位，避免大块错误框堆叠
						label := strings.TrimSpace(sp.Alt)
						if label == "" {
							label = filepath.Base(resolved)
						}
						if label == "" || label == "." {
							label = "badge"
						}
						pill := ui.Row(c.Key(itemKey+"-pill")).Padding(2, 8).Radius(4).
							Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center)
						if sp.Href != "" && onOpenLink != nil {
							pill.Cursor(ui.CursorPointer)
						}
						pill.Children(func() {
							ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine()
						})
						if pill.Clicked() {
							itemHandled = true
							if sp.Href != "" && onOpenLink != nil {
								onOpenLink(sp.Href)
							} else {
								jumpToEdit()
							}
						}
					}

					if rowHovered {
						if ui.Button(c.Key(fmt.Sprintf("badge-edit-%d", blk.Line)), i18n.T("编辑", "Edit")).
							FontSize(10).Padding(1, 6).Radius(4).Border(0, ui.Transparent).
							Background(t.Surface).TextColor(t.TextMuted).Clicked() {
							itemHandled = true
							jumpToEdit()
						}
					}
				})
				if row.Clicked() && !itemHandled {
					jumpToEdit()
				}
			})
		},
	}
}
