package livepreview

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/mathfmt"
	"github.com/Liubruh/mdMygo/internal/themes"

	"github.com/egoist/mygo/ui"
)

type blockAnnotationCtx struct {
	enabled    bool
	notes      []annotations.Note
	activeID   string
	onAnnotate func(kind annotations.TargetKind, line int, quote string)
	onSelect   func(noteID string)
}

// HighlightAccentColor 返回各荧光笔预设的柔雅编辑纸感强调色（用于卡片色条、色点与徽章）。
func HighlightAccentColor(colorName string) ui.Color {
	switch annotations.NormalizeColor(colorName) {
	case annotations.ColorGreen:
		return ui.Hex("#4EAD75")
	case annotations.ColorBlue:
		return ui.Hex("#5B8DEF")
	case annotations.ColorPink:
		return ui.Hex("#DF6B93")
	case annotations.ColorPurple:
		return ui.Hex("#9B7BEA")
	default: // yellow
		return ui.Hex("#E5A93C")
	}
}

// HighlightBgColor 返回论文正文中的柔和半透明荧光笔高亮底色（自动适配亮/暗主题与选中激活态）。
func HighlightBgColor(colorName string, dark bool, active bool) ui.Color {
	var base ui.Color
	switch annotations.NormalizeColor(colorName) {
	case annotations.ColorGreen:
		base = ui.Hex("#4ADE80")
	case annotations.ColorBlue:
		base = ui.Hex("#60A5FA")
	case annotations.ColorPink:
		base = ui.Hex("#F472B6")
	case annotations.ColorPurple:
		base = ui.Hex("#C084FC")
	default:
		base = ui.Hex("#FACC15")
	}
	alpha := float32(0.22)
	if dark {
		alpha = 0.19
	}
	if active {
		alpha += 0.12
	}
	return base.Alpha(alpha)
}

func (ctx blockAnnotationCtx) hasActive() bool {
	if ctx.activeID == "" {
		return false
	}
	for _, n := range ctx.notes {
		if n.ID == ctx.activeID {
			return true
		}
	}
	return false
}

func (ctx blockAnnotationCtx) borderColor() (ui.Color, bool) {
	if !ctx.enabled || len(ctx.notes) == 0 {
		return ui.Transparent, false
	}
	accent := HighlightAccentColor(ctx.notes[0].Color)
	if ctx.hasActive() {
		return accent.Alpha(0.85), true
	}
	return accent.Alpha(0.55), true
}

func renderBlockCommentButton(
	c *ui.Context,
	key string,
	kind annotations.TargetKind,
	line int,
	quote string,
	annCtx blockAnnotationCtx,
	visible bool,
) bool {
	if !annCtx.enabled || (annCtx.onAnnotate == nil && annCtx.onSelect == nil) {
		return false
	}
	count := len(annCtx.notes)
	if count == 0 && !visible {
		return false
	}
	t := c.Theme()
	tip := i18n.T("添加评价/注释", "Add annotation")
	if count > 0 {
		tip = i18n.Tf("查看或新增注释（已有 %d 条）", "View or add annotations (%d)", count)
	}
	btn := ui.Button(c.Key(key), "").KeepFocus().Label(tip).
		Padding(3, 6).Radius(6).Center().Border(0, ui.Transparent)
	if count > 0 {
		accent := HighlightAccentColor(annCtx.notes[0].Color)
		btn.Background(accent.Alpha(0.14)).TextColor(accent).Border(0.8, accent.Alpha(0.35))
		if btn.Hovered() {
			btn.Background(accent.Alpha(0.24))
		}
	} else {
		btn.Background(ui.Transparent).TextColor(t.TextMuted.Alpha(0.62))
		if btn.Hovered() {
			btn.Background(t.Border.Alpha(0.45)).TextColor(t.Text)
		}
	}
	btn.Children(func() {
		ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Comment).FontSize(12.5)
			if count > 0 {
				ui.Text(c, fmt.Sprintf("%d", count)).FontSize(10.5).Bold()
			}
		})
	})
	if btn.Clicked() {
		if count > 0 && annCtx.onSelect != nil {
			annCtx.onSelect(annCtx.notes[0].ID)
		} else if annCtx.onAnnotate != nil {
			annCtx.onAnnotate(kind, line, quote)
		}
		return true
	}
	return false
}

// MarkdownNoteRenderOpts 配置批注卡片内部完整 Markdown（含公式、代码、图片）的 GPU 渲染参数。
type MarkdownNoteRenderOpts struct {
	FontFamily    string
	FontSize      float32
	BaseDir       string
	ThemeSpec     themes.Spec
	UIState       *InteractiveState
	OnOpenLink    func(string)
	OnAssetLoaded func()
	KeyPrefix     string
}

// NoteBlockKind 表示批注正文中可独立原地即时渲染的语义块类型。
type NoteBlockKind uint8

const (
	NoteBlockPara NoteBlockKind = iota
	NoteBlockMath
	NoteBlockCode
	NoteBlockImage
)

// NoteBlock 描述批注正文中的一个独立语义块（段落 / $$公式块$$ / 围栏代码块 / 图片）。
type NoteBlock struct {
	Kind NoteBlockKind
	Raw  string
}

// SplitNoteBlocks 将批注 Markdown 正文拆分为可逐块即时渲染与原地编辑的语义块列表。
// 当正文为空时返回单个空段落块，便于用户直接点击就地输入。
func SplitNoteBlocks(body string) []NoteBlock {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	if strings.TrimSpace(normalized) == "" {
		return []NoteBlock{{Kind: NoteBlockPara, Raw: ""}}
	}
	lines := strings.Split(normalized, "\n")
	var out []NoteBlock
	var paraBuf []string
	flushPara := func() {
		if len(paraBuf) == 0 {
			return
		}
		raw := strings.TrimSpace(strings.Join(paraBuf, "\n"))
		paraBuf = nil
		if raw != "" {
			out = append(out, NoteBlock{Kind: NoteBlockPara, Raw: raw})
		}
	}

	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			if len(paraBuf) > 0 {
				paraBuf = append(paraBuf, "")
			}
			continue
		}
		// 1. 围栏代码块 ``` / ~~~
		if marker, cnt, _, ok := FencePrefix(trimmed); ok {
			flushPara()
			end := len(lines) - 1
			for j := i + 1; j < len(lines); j++ {
				if IsClosingFence(strings.TrimSpace(lines[j]), marker, cnt) {
					end = j
					break
				}
			}
			out = append(out, NoteBlock{Kind: NoteBlockCode, Raw: strings.Join(lines[i:end+1], "\n")})
			i = end
			continue
		}
		// 2. 块级数学公式 $$ ... $$
		if strings.HasPrefix(trimmed, "$$") {
			flushPara()
			end := i
			if !(len(trimmed) > 4 && strings.HasSuffix(trimmed, "$$")) {
				for j := i + 1; j < len(lines); j++ {
					end = j
					if strings.HasSuffix(strings.TrimSpace(lines[j]), "$$") {
						break
					}
				}
			}
			out = append(out, NoteBlock{Kind: NoteBlockMath, Raw: strings.Join(lines[i:end+1], "\n")})
			i = end
			continue
		}
		// 3. 独立图片行 ![alt](src) 或 <img>
		if _, ok := parseMarkdownImageLine(trimmed); ok {
			flushPara()
			out = append(out, NoteBlock{Kind: NoteBlockImage, Raw: trimmed})
			continue
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "<img") {
			if _, ok := parseHTMLImageTag(trimmed); ok {
				flushPara()
				out = append(out, NoteBlock{Kind: NoteBlockImage, Raw: trimmed})
				continue
			}
		}
		paraBuf = append(paraBuf, raw)
	}
	flushPara()
	if len(out) == 0 {
		return []NoteBlock{{Kind: NoteBlockPara, Raw: ""}}
	}
	return out
}

// JoinNoteBlocks 将多个语义块规范拼回批注 Markdown 正文。
func JoinNoteBlocks(blocks []NoteBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if t := strings.TrimSpace(b.Raw); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

// RenderMarkdownNoteBlock 以极简去边框风格原地渲染批注内的单个语义块（段落 / 公式 / 代码 / 图片）。
func RenderMarkdownNoteBlock(c *ui.Context, blk NoteBlock, opts MarkdownNoteRenderOpts) {
	t := c.Theme()
	fs := opts.FontSize
	if fs <= 0 {
		fs = 13
	}
	fontFamily := strings.TrimSpace(opts.FontFamily)
	if fontFamily == "" {
		fontFamily = ProseFont
	}
	codeCol := opts.ThemeSpec.TokInline
	if codeCol.A == 0 {
		codeCol = t.Accent
	}
	codeBg := codeCol.Alpha(0.11)
	inlineOpts := inlineRichOpts{
		FontFamily:  fontFamily,
		FontSize:    fs,
		TextColor:   t.Text,
		CodeColor:   codeCol,
		CodeBg:      codeBg,
		AccentColor: t.Accent,
		Align:       ui.Start,
		LineHeight:  1.62,
	}

	raw := strings.TrimSpace(strings.ReplaceAll(blk.Raw, "\r\n", "\n"))
	if raw == "" {
		ui.Text(c, i18n.T("点击直接写批注，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Click to write note (supports Markdown / $math$ / Ctrl+V image)…")).
			FontSize(fs - 0.5).TextColor(t.TextMuted.Alpha(0.68))
		return
	}

	switch blk.Kind {
	case NoteBlockCode:
		lines := strings.Split(raw, "\n")
		lang := ""
		codeBody := raw
		if _, _, l, ok := FencePrefix(strings.TrimSpace(lines[0])); ok {
			lang = l
			end := len(lines)
			if end > 1 && strings.HasPrefix(strings.TrimSpace(lines[end-1]), "```") || (end > 1 && strings.HasPrefix(strings.TrimSpace(lines[end-1]), "~~~")) {
				end--
			}
			if end > 1 {
				codeBody = strings.Join(lines[1:end], "\n")
			} else {
				codeBody = ""
			}
		}
		ui.Column(c.Key(opts.KeyPrefix+"-code")).FillWidth().
			Padding(7, 10).Gap(3).Radius(6).Background(t.Surface).Children(func() {
			if lang != "" {
				ui.Text(c, lang).Font(MonoFont).FontSize(fs - 2.5).TextColor(t.TextMuted.Alpha(0.75))
			}
			ui.Text(c, codeBody).Font(MonoFont).FontSize(fs - 1).TextColor(t.Text).LineHeight(1.5)
		})
		return

	case NoteBlockMath:
		expr := strings.TrimSpace(raw)
		expr = strings.TrimPrefix(expr, "$$")
		expr = strings.TrimSuffix(expr, "$$")
		expr = strings.TrimSpace(expr)
		parsed := mathfmt.ParseBlock(expr)
		mathSz := max(float32(14), fs+1.2)
		ui.ScrollHorizontal(c.Key(opts.KeyPrefix+"-math")).FillWidth().
			Scrollbars(false).Background(t.Surface).
			Radius(6).Padding(9, 12).Children(func() {
			ui.Row(c).MinWidth(280).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				if parsed.IsCases {
					ui.Text(c, "{").Font(MathFont).FontSize(mathSz * 1.9).TextColor(t.Text).Padding(0, 4, 0, 0)
				}
				ui.Column(c).AlignItems(ui.Center).Gap(8).Children(func() {
					for _, ln := range parsed.Lines {
						renderMathNodes(c, ln.Nodes, mathSz, t.Text, t.TextMuted)
					}
				})
			})
		})
		return

	case NoteBlockImage:
		if imgSpec, ok := parseMarkdownImageLine(raw); ok {
			renderNoteImage(c, opts.KeyPrefix+"-img", imgSpec, opts)
			return
		}
		if strings.HasPrefix(strings.ToLower(raw), "<img") {
			if imgSpec, ok := parseHTMLImageTag(raw); ok {
				renderNoteImage(c, opts.KeyPrefix+"-himg", imgSpec, opts)
				return
			}
		}
	}

	// 普通段落 / 标题 / 引用 / 列表（支持行内 Markdown 与 $...$ 公式）
	lines := strings.Split(raw, "\n")
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		prevBlank := false
		for idx, ln := range lines {
			trimmed := strings.TrimSpace(ln)
			if trimmed == "" {
				if !prevBlank {
					ui.Box(c).Height(5)
					prevBlank = true
				}
				continue
			}
			prevBlank = false
			if m := reHeading.FindStringSubmatchIndex(trimmed); m != nil {
				lvl := m[3] - m[2]
				hText := strings.TrimSpace(trimmed[m[1]:])
				hSz := fs + 2.5
				if lvl == 2 {
					hSz = fs + 1.5
				} else if lvl >= 3 {
					hSz = fs + 0.6
				}
				ui.Row(c).FillWidth().Children(func() {
					ui.Text(c, hText).Font(fontFamily).FontSize(hSz).Bold().TextColor(t.Text)
				})
				continue
			}
			if strings.HasPrefix(trimmed, ">") {
				qBody := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
				ui.Row(c).FillWidth().AlignItems(ui.Stretch).Gap(8).Padding(1, 0).Children(func() {
					ui.Box(c).Width(2.5).Radius(1.5).Background(t.Accent.Alpha(0.5)).Shrink(0)
					qOpts := inlineOpts
					qOpts.TextColor = t.Text.Alpha(0.75)
					ui.Box(c).Grow(1).Children(func() {
						renderInlineMarkdownText(c, qBody, qOpts)
					})
				})
				continue
			}
			if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ ") {
				itemBody := strings.TrimSpace(trimmed[2:])
				bullet := "•"
				if strings.HasPrefix(itemBody, "[ ] ") {
					bullet = "☐"
					itemBody = strings.TrimSpace(itemBody[4:])
				} else if strings.HasPrefix(itemBody, "[x] ") || strings.HasPrefix(itemBody, "[X] ") {
					bullet = "☑"
					itemBody = strings.TrimSpace(itemBody[4:])
				}
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
					ui.Text(c, bullet).FontSize(fs).TextColor(t.Accent).Shrink(0)
					ui.Box(c).Grow(1).Children(func() {
						renderInlineMarkdownText(c, itemBody, inlineOpts)
					})
				})
				continue
			}
			row := ui.Row(c.Key(fmt.Sprintf("%s-p-%d", opts.KeyPrefix, idx))).FillWidth()
			var linkTarget string
			row.Children(func() {
				_, linkTarget = renderInlineMarkdownText(c, ln, inlineOpts)
			})
			if linkTarget != "" && opts.OnOpenLink != nil && len(parseInlineMarkdownSegs(ln)) == 1 && row.Clicked() {
				opts.OnOpenLink(linkTarget)
			}
		}
	})
}

// RenderMarkdownNote 在批注卡片内以纯 GPU 原生渲染完整 Markdown 正文（基于语义块拆分复用 RenderMarkdownNoteBlock）。
func RenderMarkdownNote(c *ui.Context, body string, opts MarkdownNoteRenderOpts) {
	blocks := SplitNoteBlocks(body)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		for idx, blk := range blocks {
			bOpts := opts
			bOpts.KeyPrefix = fmt.Sprintf("%s-b%d", opts.KeyPrefix, idx)
			RenderMarkdownNoteBlock(c, blk, bOpts)
		}
	})
}

func renderNoteImage(c *ui.Context, key string, spec imageSpec, opts MarkdownNoteRenderOpts) {
	t := c.Theme()
	entry := resolveNoteImageEntry(spec.Src, opts.BaseDir, opts.OnAssetLoaded)
	if entry == nil || entry.loading {
		ui.Row(c.Key(key)).FillWidth().Padding(8, 10).Radius(8).Background(t.Background).Border(1, t.Border).Children(func() {
			ui.Text(c, i18n.T("正在加载图片…", "Loading image…")).FontSize(11.5).TextColor(t.TextMuted)
		})
		return
	}
	if entry.errMsg != "" || entry.src == nil {
		ui.Row(c.Key(key)).FillWidth().Padding(6, 10).Radius(8).Background(t.Background).Border(1, t.Border).Children(func() {
			ui.Text(c, i18n.T("图片无法加载：", "Failed to load image: ")+spec.Src).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		return
	}
	w, h := fitImageSize(entry.width, entry.height, spec, 286, 220)
	imgWrap := ui.Column(c.Key(key)).FillWidth().AlignItems(ui.Center).Gap(3)
	imgWrap.Children(func() {
		imgEl := ui.Image(c.Key(key+"-bmp"), entry.src).Size(w, h).Radius(7).Border(1, t.Border.Alpha(0.65))
		if opts.UIState != nil && imgEl.Clicked() {
			title := spec.Alt
			if title == "" {
				title = filepath.Base(spec.Src)
			}
			opts.UIState.OpenLightbox(entry.src, title, entry.width, entry.height)
		}
		if spec.Alt != "" {
			ui.Text(c, spec.Alt).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
		}
	})
}

func resolveNoteImageEntry(rawSrc, baseDir string, onLoaded func()) *cachedImage {
	src := strings.TrimSpace(rawSrc)
	if src == "" {
		return nil
	}
	low := strings.ToLower(src)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return loadRemoteImage(src, false, onLoaded)
	}
	localPath := filepath.FromSlash(src)
	if !filepath.IsAbs(localPath) && baseDir != "" {
		localPath = filepath.Join(baseDir, localPath)
	}
	return loadLocalImage(localPath, onLoaded)
}
