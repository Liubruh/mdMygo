package workspace

import (
	"encoding/base64"
	"fmt"
	"html"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Liubruh/mdMygo/internal/mathfmt"
	"github.com/Liubruh/mdMygo/internal/outline"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// ExportOptions 配置自包含单文件 HTML / PDF 导出的主题、图片内嵌、目录与图表渲染能力。
type ExportOptions struct {
	Title         string
	BaseDir       string                  // 文档所在目录，用于解析相对路径本地图片
	EmbedImages   bool                    // 将本地图片编码为 Base64 data URI 内嵌到单文件 HTML
	IncludeTOC    bool                    // 自动生成带标题锚点 id 的侧边悬浮目录（打印时自动隐藏）
	DarkTheme     bool                    // 跟随当前亮/暗主题配色
	BgColor       string                  // 页面背景色（CSS hex，留空按亮/暗默认）
	SurfaceColor  string                  // 卡片/代码块底色
	TextColor     string                  // 正文主色
	MutedColor    string                  // 次级文字色
	BorderColor   string                  // 边框/分隔线色
	AccentColor   string                  // 强调色（链接/TOC 激活态）
	RenderMermaid func(src string) string // 将 ```mermaid 源码渲染为内联 SVG 字符串的回调
}

var (
	reExportHeadingTag = regexp.MustCompile(`(?s)<h([1-6])>(.*?)</h[1-6]>`)
	reExportHTMLTag    = regexp.MustCompile(`<[^>]+>`)
	reExportImgSrc     = regexp.MustCompile(`(?i)(<img\b[^>]*?\bsrc\s*=\s*)(?:"([^"]+)"|'([^']+)')`)
	reExportMermaidPre = regexp.MustCompile(`(?s)<pre><code class="language-mermaid">(.*?)</code></pre>`)
	reExportAlertBQ    = regexp.MustCompile(`(?s)<blockquote>\s*<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:[^\n<]*)(?:<br\s*/?>|\s*\n)?(.*?)</p>(.*?)</blockquote>`)
)

// ExportHTMLWithOptions 生成完全自包含的单文件 HTML（内置 MathML 公式、Mermaid 内联 SVG、可选 Base64 本地图片内嵌、
// 侧边悬浮目录 TOC、YAML Frontmatter 属性条、GitHub Alerts 警告块与精细 @media print 打印样式）。
func ExportHTMLWithOptions(markdownSrc string, opts ExportOptions) string {
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = "Untitled"
	}

	// 1. 提取并渲染顶部 YAML Frontmatter 为精致属性卡片，避免被解析成两条 <hr>
	fmHTML, bodySrc := extractFrontmatterForExport(markdownSrc)

	// 2. 预处理块级/行内数学公式为占位符 -> 渲染完 Markdown 后回填标准 MathML Core（零外部 CDN/JS）
	bodySrc, mathTokens := extractMathForExport(bodySrc)

	// 3. 解析 Markdown（启用 GFM、表格、任务列表、脚注、Alerts 等全部扩展）
	doc := parser.New(parser.Default | parser.ExtDollarMath)
	doc.Set(bodySrc)
	bodyHTML := doc.HTML()

	// 4. 将 ```mermaid 代码块替换为原生矢量 SVG 卡片
	if opts.RenderMermaid != nil {
		bodyHTML = reExportMermaidPre.ReplaceAllStringFunc(bodyHTML, func(m string) string {
			sub := reExportMermaidPre.FindStringSubmatch(m)
			if len(sub) < 2 {
				return m
			}
			raw := html.UnescapeString(sub[1])
			if svg := opts.RenderMermaid(raw); svg != "" {
				return `<figure class="mermaid-card">` + svg + `</figure>`
			}
			return m
		})
	}

	// 5. 回填 MathML 数学公式
	for tok, mml := range mathTokens {
		bodyHTML = strings.ReplaceAll(bodyHTML, "<p>"+tok+"</p>", mml)
		bodyHTML = strings.ReplaceAll(bodyHTML, tok, mml)
	}

	// 6. 升级 GitHub Alerts 引用块样式（[!NOTE] / [!TIP] / [!IMPORTANT] / [!WARNING] / [!CAUTION]）
	bodyHTML = decorateExportAlerts(bodyHTML)

	// 7. 为标题注入锚点 id 并生成侧边悬浮目录（TOC）
	var tocHTML string
	bodyHTML, tocHTML = injectHeadingIDsAndTOC(bodyHTML, opts.IncludeTOC)

	// 8. 可选：将本地图片转为 Base64 data URI 内嵌，实现真正离线可分享单文件 HTML
	if opts.EmbedImages && opts.BaseDir != "" {
		bodyHTML = embedLocalImagesBase64(bodyHTML, opts.BaseDir)
	}

	bg, surf, txt, muted, border, accent := resolveExportPalette(opts)
	scheme := "light"
	if opts.DarkTheme {
		scheme = "dark"
	}

	layoutClass := "doc-shell"
	if tocHTML != "" {
		layoutClass = "doc-shell has-toc"
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN" data-theme="%s">
<head>
<meta charset="UTF-8" />
<meta name="viewport" content="width=device-width, initial-scale=1.0" />
<title>%s</title>
<style>
  :root {
    color-scheme: %s;
    --bg: %s;
    --surface: %s;
    --text: %s;
    --muted: %s;
    --border: %s;
    --accent: %s;
  }
  * { box-sizing: border-box; }
  html { scroll-behavior: smooth; }
  body {
    margin: 0;
    padding: 0;
    font-family: "Inter", -apple-system, BlinkMacSystemFont, "Segoe UI Variable Text", "Segoe UI", "PingFang SC", "Microsoft YaHei UI", "Microsoft YaHei", sans-serif;
    font-size: 16px;
    line-height: 1.7;
    font-kerning: normal;
    text-autospace: normal;
    -webkit-font-smoothing: antialiased;
    color: var(--text);
    background: var(--bg);
    -webkit-print-color-adjust: exact;
    print-color-adjust: exact;
  }
  .doc-shell {
    max-width: 740px;
    max-width: min(44ic, 740px);
    margin: 0 auto;
    padding: 40px 28px 72px;
  }
  .doc-shell.has-toc {
    max-width: 1060px;
    display: grid;
    grid-template-columns: 230px minmax(0, 740px);
    grid-template-columns: 230px minmax(0, min(44ic, 740px));
    gap: 36px;
    align-items: start;
  }
  .toc {
    position: sticky;
    top: 28px;
    max-height: calc(100vh - 56px);
    overflow-y: auto;
    padding: 14px 16px;
    border-radius: 12px;
    background: var(--surface);
    border: 1px solid var(--border);
    font-size: 13px;
    line-height: 1.5;
    font-variant-numeric: tabular-nums;
  }
  .toc-title {
    font-weight: 700;
    font-size: 12px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--muted);
    margin: 0 0 10px;
  }
  .toc ul { list-style: none; margin: 0; padding: 0; }
  .toc li { margin: 4px 0; }
  .toc a {
    color: var(--muted);
    text-decoration: none;
    display: block;
    padding: 2px 6px;
    border-radius: 6px;
    transition: background 0.15s, color 0.15s;
  }
  .toc a:hover { color: var(--accent); background: color-mix(in srgb, var(--accent) 10%%, transparent); }
  .toc li.toc-l2 { padding-left: 10px; }
  .toc li.toc-l3 { padding-left: 20px; }
  .toc li.toc-l4 { padding-left: 30px; }
  .doc-article { min-width: 0; }
  .fm-card {
    display: flex;
    flex-wrap: wrap;
    gap: 8px 14px;
    padding: 12px 16px;
    margin-bottom: 24px;
    border-radius: 10px;
    background: var(--surface);
    border: 1px solid var(--border);
    font-size: 13px;
    font-variant-numeric: tabular-nums;
  }
  .fm-item { display: inline-flex; align-items: center; gap: 6px; }
  .fm-key { color: var(--muted); font-weight: 600; }
  .fm-val { color: var(--text); }
  .fm-tag {
    display: inline-block;
    padding: 1px 8px;
    border-radius: 999px;
    background: color-mix(in srgb, var(--accent) 14%%, transparent);
    color: var(--accent);
    font-size: 12px;
  }
  p { margin: 0 0 0.85em; text-wrap: pretty; }
  ul, ol { margin: 0 0 0.9em; padding-left: 1.6em; }
  li { margin: 0.25em 0; text-wrap: pretty; }
  h1, h2, h3, h4, h5, h6 {
    font-weight: 600;
    color: var(--text);
    text-wrap: balance;
    margin-bottom: 0.4em;
    scroll-margin-top: 20px;
  }
  .doc-article > h1:first-child, .doc-article > h2:first-child { margin-top: 0; }
  h1 { font-size: 1.75em; font-weight: 700; line-height: 1.25; letter-spacing: -0.025em; margin-top: 1.6em; }
  h2 { font-size: 1.38em; font-weight: 700; line-height: 1.30; letter-spacing: -0.018em; margin-top: 1.8em; }
  h3 { font-size: 1.18em; font-weight: 600; line-height: 1.35; letter-spacing: -0.01em; margin-top: 1.5em; }
  h4 { font-size: 1.06em; font-weight: 600; line-height: 1.40; margin-top: 1.35em; }
  h5, h6 { font-size: 1em; font-weight: 600; line-height: 1.45; margin-top: 1.2em; color: var(--muted); }
  a { color: var(--accent); text-decoration: none; }
  a:hover { text-decoration: underline; }
  code {
    background: var(--surface);
    padding: 0.15em 0.42em;
    border-radius: 4px;
    font-size: 0.875em;
    font-family: "Cascadia Code", "JetBrains Mono", Consolas, monospace;
  }
  pre {
    background: var(--surface);
    border: 1px solid var(--border);
    padding: 14px 16px;
    border-radius: 8px;
    font-size: 0.875em;
    line-height: 1.58;
    overflow-x: auto;
  }
  pre code { background: transparent; padding: 0; border: none; font-size: 1em; }
  blockquote {
    margin: 1em 0;
    padding: 0.25em 1em;
    border-left: 4px solid var(--border);
    color: var(--muted);
  }
  blockquote p:last-child, .md-alert p:last-child { margin-bottom: 0; }
  .md-alert {
    margin: 1.1em 0;
    padding: 12px 16px;
    border-radius: 10px;
    border: 1px solid var(--border);
    border-left-width: 4px;
    background: var(--surface);
  }
  .md-alert-title { font-weight: 700; font-size: 13.5px; margin-bottom: 6px; }
  .md-alert-note { border-left-color: #2563EB; background: rgba(37, 99, 235, 0.08); }
  .md-alert-note .md-alert-title { color: #2563EB; }
  .md-alert-tip { border-left-color: #16A34A; background: rgba(22, 163, 74, 0.08); }
  .md-alert-tip .md-alert-title { color: #16A34A; }
  .md-alert-important { border-left-color: #7C3AED; background: rgba(124, 58, 237, 0.08); }
  .md-alert-important .md-alert-title { color: #7C3AED; }
  .md-alert-warning { border-left-color: #D97706; background: rgba(217, 119, 6, 0.09); }
  .md-alert-warning .md-alert-title { color: #D97706; }
  .md-alert-caution { border-left-color: #DC2626; background: rgba(220, 38, 38, 0.08); }
  .md-alert-caution .md-alert-title { color: #DC2626; }
  table { border-collapse: collapse; width: 100%%; margin: 1.1em 0; font-variant-numeric: tabular-nums; }
  th, td { border: 1px solid var(--border); padding: 7px 12px; text-align: left; }
  th { background: var(--surface); font-weight: 600; }
  img { max-width: 100%%; border-radius: 6px; }
  hr { border: none; border-top: 1px solid var(--border); margin: 2em 0; }
  .math-block {
    margin: 1.2em 0;
    padding: 14px 18px;
    border-radius: 10px;
    background: var(--surface);
    border: 1px solid var(--border);
    text-align: center;
    overflow-x: auto;
  }
  .mermaid-card {
    margin: 1.2em 0;
    padding: 12px;
    border-radius: 10px;
    background: var(--surface);
    border: 1px solid var(--border);
    text-align: center;
  }
  @media (max-width: 960px) {
    .doc-shell.has-toc { grid-template-columns: 1fr; }
    .toc { position: static; max-height: none; }
  }
  @page { margin: 16mm 14mm; }
  @media print {
    body { background: #ffffff !important; color: #111827 !important; }
    .doc-shell, .doc-shell.has-toc { display: block; max-width: 100%%; padding: 0; }
    .toc, .no-print { display: none !important; }
    pre, table, .math-block, .mermaid-card, .md-alert, .fm-card, figure, img {
      break-inside: avoid;
      page-break-inside: avoid;
    }
    h1, h2, h3, h4 { break-after: avoid; page-break-after: avoid; }
    a { color: inherit; text-decoration: none; }
  }
</style>
</head>
<body>
<div class="%s">
%s
<main class="doc-article">
%s%s
</main>
</div>
</body>
</html>
`, scheme, html.EscapeString(title), scheme, bg, surf, txt, muted, border, accent, layoutClass, tocHTML, fmHTML, bodyHTML)
}

// WriteExportHTMLWithOptions 将自包含 HTML 写入目标文件。
func WriteExportHTMLWithOptions(destPath, markdownSrc string, opts ExportOptions) error {
	content := ExportHTMLWithOptions(markdownSrc, opts)
	return os.WriteFile(destPath, []byte(content), 0o644)
}

func resolveExportPalette(opts ExportOptions) (bg, surf, txt, muted, border, accent string) {
	if opts.DarkTheme {
		bg, surf, txt, muted, border, accent = "#16181d", "#21262d", "#e6edf3", "#9ea7b3", "#30363d", "#60a5fa"
	} else {
		bg, surf, txt, muted, border, accent = "#ffffff", "#f6f8fa", "#24292f", "#57606a", "#d0d7de", "#2563eb"
	}
	if opts.BgColor != "" {
		bg = opts.BgColor
	}
	if opts.SurfaceColor != "" {
		surf = opts.SurfaceColor
	}
	if opts.TextColor != "" {
		txt = opts.TextColor
	}
	if opts.MutedColor != "" {
		muted = opts.MutedColor
	}
	if opts.BorderColor != "" {
		border = opts.BorderColor
	}
	if opts.AccentColor != "" {
		accent = opts.AccentColor
	}
	return
}

// extractFrontmatterForExport 提取文档开头的 YAML Frontmatter，渲染为属性卡片并返回剩余正文。
func extractFrontmatterForExport(src string) (string, string) {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return "", src
	}
	end := -1
	for i := 1; i < len(lines) && i < 64; i++ {
		t := strings.TrimSpace(lines[i])
		if t == "---" || t == "..." {
			end = i
			break
		}
	}
	if end < 0 {
		return "", src
	}
	type kv struct {
		key  string
		vals []string
		list bool
	}
	var items []kv
	for i := 1; i < end; i++ {
		raw := lines[i]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && len(items) > 0 {
			items[len(items)-1].vals = append(items[len(items)-1].vals, strings.Trim(strings.TrimSpace(trimmed[2:]), `"'`))
			items[len(items)-1].list = true
			continue
		}
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			continue
		}
		k := strings.TrimSpace(trimmed[:colon])
		v := strings.TrimSpace(trimmed[colon+1:])
		if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			inner := strings.TrimSpace(v[1 : len(v)-1])
			var parts []string
			for _, p := range strings.Split(inner, ",") {
				if p = strings.Trim(strings.TrimSpace(p), `"'`); p != "" {
					parts = append(parts, p)
				}
			}
			items = append(items, kv{key: k, vals: parts, list: true})
		} else if v != "" {
			items = append(items, kv{key: k, vals: []string{strings.Trim(v, `"'`)}})
		} else {
			items = append(items, kv{key: k, list: true})
		}
	}
	if len(items) == 0 {
		return "", src
	}
	var sb strings.Builder
	sb.WriteString(`<section class="fm-card">`)
	for _, it := range items {
		sb.WriteString(`<span class="fm-item"><span class="fm-key">` + html.EscapeString(it.key) + `</span>`)
		if it.list {
			for _, tag := range it.vals {
				sb.WriteString(`<span class="fm-tag">` + html.EscapeString(tag) + `</span>`)
			}
		} else if len(it.vals) > 0 {
			sb.WriteString(`<span class="fm-val">` + html.EscapeString(it.vals[0]) + `</span>`)
		}
		sb.WriteString(`</span>`)
	}
	sb.WriteString(`</section>`)
	return sb.String(), strings.Join(lines[end+1:], "\n")
}

// extractMathForExport 将代码块之外的 $$...$$ 与 $...$ 公式提前替换为占位符并生成标准 MathML。
func extractMathForExport(src string) (string, map[string]string) {
	tokens := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out []string
	var openFence byte
	openFenceLen := 0
	seq := 0

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if openFenceLen == 0 {
			if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
				cnt := 0
				for cnt < len(trimmed) && trimmed[cnt] == trimmed[0] {
					cnt++
				}
				if cnt >= 3 {
					openFence = trimmed[0]
					openFenceLen = cnt
					out = append(out, lines[i])
					continue
				}
			}
		} else {
			if len(trimmed) >= openFenceLen && strings.Trim(trimmed, string(openFence)) == "" {
				openFence = 0
				openFenceLen = 0
			}
			out = append(out, lines[i])
			continue
		}

		// 块级公式 $$ ... $$
		if strings.HasPrefix(trimmed, "$$") {
			if len(trimmed) > 4 && strings.HasSuffix(trimmed, "$$") {
				expr := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
				seq++
				tok := fmt.Sprintf("MDMYGOMATHBLK%dEND", seq)
				tokens[tok] = `<div class="math-block">` + mathfmt.ToMathML(expr, true) + `</div>`
				out = append(out, "", tok, "")
				continue
			}
			if trimmed == "$$" {
				end := -1
				for j := i + 1; j < len(lines); j++ {
					if strings.TrimSpace(lines[j]) == "$$" {
						end = j
						break
					}
				}
				if end > i {
					expr := strings.Join(lines[i+1:end], "\n")
					seq++
					tok := fmt.Sprintf("MDMYGOMATHBLK%dEND", seq)
					tokens[tok] = `<div class="math-block">` + mathfmt.ToMathML(expr, true) + `</div>`
					out = append(out, "", tok, "")
					i = end
					continue
				}
			}
		}

		// 行内公式 $...$（避开行内代码 `...`）
		line := replaceInlineMathTokens(lines[i], &seq, tokens)
		out = append(out, line)
	}
	return strings.Join(out, "\n"), tokens
}

func replaceInlineMathTokens(line string, seq *int, tokens map[string]string) string {
	if !strings.ContainsRune(line, '$') {
		return line
	}
	var sb strings.Builder
	inCode := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '`' {
			inCode = !inCode
			sb.WriteByte(ch)
			continue
		}
		if inCode {
			sb.WriteByte(ch)
			continue
		}
		if ch == '\\' && i+1 < len(line) {
			sb.WriteByte(ch)
			sb.WriteByte(line[i+1])
			i++
			continue
		}
		if ch == '$' && i+1 < len(line) && line[i+1] != '$' && line[i+1] != ' ' && line[i+1] != '\t' {
			end := -1
			for j := i + 1; j < len(line); j++ {
				if line[j] == '\\' {
					j++
					continue
				}
				if line[j] == '`' {
					break
				}
				if line[j] == '$' && line[j-1] != ' ' && line[j-1] != '\t' {
					end = j
					break
				}
			}
			if end > i+1 {
				expr := line[i+1 : end]
				*seq++
				tok := fmt.Sprintf("MDMYGOMATHINL%dEND", *seq)
				tokens[tok] = mathfmt.ToMathML(expr, false)
				sb.WriteString(tok)
				i = end
				continue
			}
		}
		sb.WriteByte(ch)
	}
	return sb.String()
}

func decorateExportAlerts(bodyHTML string) string {
	labels := map[string]string{
		"NOTE":      "Note",
		"TIP":       "Tip",
		"IMPORTANT": "Important",
		"WARNING":   "Warning",
		"CAUTION":   "Caution",
	}
	return reExportAlertBQ.ReplaceAllStringFunc(bodyHTML, func(m string) string {
		sub := reExportAlertBQ.FindStringSubmatch(m)
		if len(sub) < 4 {
			return m
		}
		kind := strings.ToUpper(sub[1])
		cls := strings.ToLower(kind)
		firstPara := strings.TrimSpace(sub[2])
		rest := sub[3]
		var sb strings.Builder
		fmt.Fprintf(&sb, `<div class="md-alert md-alert-%s"><div class="md-alert-title">%s</div>`, cls, labels[kind])
		if firstPara != "" {
			sb.WriteString("<p>" + firstPara + "</p>")
		}
		sb.WriteString(rest)
		sb.WriteString(`</div>`)
		return sb.String()
	})
}

func injectHeadingIDsAndTOC(bodyHTML string, includeTOC bool) (string, string) {
	type tocEntry struct {
		level int
		id    string
		text  string
	}
	var entries []tocEntry
	used := make(map[string]int)

	updated := reExportHeadingTag.ReplaceAllStringFunc(bodyHTML, func(m string) string {
		sub := reExportHeadingTag.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		lvl := int(sub[1][0] - '0')
		inner := sub[2]
		plain := strings.TrimSpace(html.UnescapeString(reExportHTMLTag.ReplaceAllString(inner, "")))
		slug := outline.Slugify(plain)
		if slug == "" {
			slug = fmt.Sprintf("section-%d", len(entries)+1)
		}
		if cnt := used[slug]; cnt > 0 {
			used[slug] = cnt + 1
			slug = fmt.Sprintf("%s-%d", slug, cnt)
		} else {
			used[slug] = 1
		}
		entries = append(entries, tocEntry{level: lvl, id: slug, text: plain})
		return fmt.Sprintf(`<h%d id="%s">%s</h%d>`, lvl, html.EscapeString(slug), inner, lvl)
	})

	if !includeTOC || len(entries) == 0 {
		return updated, ""
	}
	var toc strings.Builder
	toc.WriteString(`<nav class="toc no-print" aria-label="目录"><div class="toc-title">目录</div><ul>`)
	for _, e := range entries {
		lvl := e.level
		if lvl > 4 {
			lvl = 4
		}
		fmt.Fprintf(&toc, `<li class="toc-l%d"><a href="#%s">%s</a></li>`, lvl, html.EscapeString(e.id), html.EscapeString(e.text))
	}
	toc.WriteString(`</ul></nav>`)
	return updated, toc.String()
}

func embedLocalImagesBase64(bodyHTML, baseDir string) string {
	return reExportImgSrc.ReplaceAllStringFunc(bodyHTML, func(m string) string {
		sub := reExportImgSrc.FindStringSubmatch(m)
		if len(sub) < 4 {
			return m
		}
		prefix := sub[1]
		src := sub[2]
		quote := `"`
		if src == "" {
			src = sub[3]
			quote = `'`
		}
		low := strings.ToLower(strings.TrimSpace(src))
		if low == "" || strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "data:") {
			return m
		}
		localPath := src
		if !filepath.IsAbs(localPath) {
			localPath = filepath.Join(baseDir, filepath.FromSlash(localPath))
		}
		data, err := os.ReadFile(localPath)
		if err != nil || len(data) == 0 {
			return m
		}
		ext := strings.ToLower(filepath.Ext(localPath))
		mimeType := mime.TypeByExtension(ext)
		if mimeType == "" {
			switch ext {
			case ".png":
				mimeType = "image/png"
			case ".jpg", ".jpeg":
				mimeType = "image/jpeg"
			case ".gif":
				mimeType = "image/gif"
			case ".webp":
				mimeType = "image/webp"
			case ".svg":
				mimeType = "image/svg+xml"
			case ".bmp":
				mimeType = "image/bmp"
			default:
				mimeType = "application/octet-stream"
			}
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		return fmt.Sprintf(`%s%sdata:%s;base64,%s%s`, prefix, quote, mimeType, encoded, quote)
	})
}
