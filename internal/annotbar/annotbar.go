package annotbar

import (
	"strings"

	"github.com/Liubruh/mdMygo/internal/colorpicker"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/egoist/mygo/ui"
)

// AllColors 定义批注系统统一的 5 色柔雅纸感荧光色序。
var AllColors = []string{"yellow", "green", "blue", "pink", "purple"}

// 文本标记样式常量（Markdown 与 PDF 共用）。
const (
	StyleHighlight = "highlight"
	StyleUnderline = "underline"
	StyleWavy      = "wavy"
	StyleStrike    = "strike"
)

// AllStyles 返回全部文本标记样式顺序列表。
var AllStyles = []string{StyleHighlight, StyleUnderline, StyleWavy, StyleStrike}

// NormalizeStyle 规范化文本标记样式标识。
func NormalizeStyle(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case StyleUnderline, StyleWavy, StyleStrike:
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return StyleHighlight
	}
}

// StyleIcon 返回文本标记样式对应的线性图标。
func StyleIcon(style string) *ui.SVG {
	switch NormalizeStyle(style) {
	case StyleUnderline:
		return icons.TextUnderline
	case StyleWavy:
		return icons.TextWavy
	case StyleStrike:
		return icons.TextStrike
	default:
		return icons.PDFMarkup
	}
}

// StyleLabel 返回文本标记样式的本地化名称。
func StyleLabel(style string) string {
	switch NormalizeStyle(style) {
	case StyleUnderline:
		return i18n.T("下划线", "Underline")
	case StyleWavy:
		return i18n.T("波浪线", "Wavy Underline")
	case StyleStrike:
		return i18n.T("删除线", "Strikethrough")
	default:
		return i18n.T("高亮", "Highlight")
	}
}

// IsPresetColor reports whether c matches one of the 5 standard preset names.
func IsPresetColor(c string) bool {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "yellow", "green", "blue", "pink", "purple":
		return true
	default:
		return false
	}
}

// NormalizeColor 将颜色标识归一化为合法的 5 色预设或大写 #RRGGBB。
func NormalizeColor(c string) string {
	trimmed := strings.ToLower(strings.TrimSpace(c))
	switch trimmed {
	case "green", "blue", "pink", "purple", "yellow":
		return trimmed
	}
	if hex, ok := colorpicker.NormalizeHex(c); ok {
		return hex
	}
	return "yellow"
}

// AccentColor 返回 5 色批注体系的柔雅纸感强调色，或自定义 #RRGGBB 颜色。
func AccentColor(colorName string) ui.Color {
	norm := NormalizeColor(colorName)
	if strings.HasPrefix(norm, "#") {
		return ui.Hex(norm)
	}
	switch norm {
	case "green":
		return ui.Hex("#4EAD75")
	case "blue":
		return ui.Hex("#5B8DEF")
	case "pink":
		return ui.Hex("#DF6B93")
	case "purple":
		return ui.Hex("#9B7BEA")
	default:
		return ui.Hex("#E5A93C")
	}
}

// ColorLabel 返回荧光笔颜色的本地化名称（自定义色直接返回 #RRGGBB）。
func ColorLabel(colorName string) string {
	norm := NormalizeColor(colorName)
	if strings.HasPrefix(norm, "#") {
		return norm
	}
	switch norm {
	case "green":
		return i18n.T("薄荷绿", "Mint")
	case "blue":
		return i18n.T("晴空蓝", "Sky")
	case "pink":
		return i18n.T("樱花粉", "Rose")
	case "purple":
		return i18n.T("薰衣草紫", "Lavender")
	default:
		return i18n.T("暖阳黄", "Amber")
	}
}

// PresetSwatches 返回 5 色批注体系对应的 colorpicker.Swatch 列表。
func PresetSwatches() []colorpicker.Swatch {
	out := make([]colorpicker.Swatch, 0, len(AllColors))
	for _, cn := range AllColors {
		out = append(out, colorpicker.Swatch{
			Value: cn,
			Color: AccentColor(cn),
			Label: ColorLabel(cn),
		})
	}
	return out
}

// Action 描述划选批注提示条中的一个图标动作按钮。
type Action struct {
	Key     string
	Icon    *ui.SVG
	Label   string
	Accent  bool
	Color   *ui.Color
	OnClick func()
	Popover func(anchor ui.Element)
}

// Options 配置 Markdown 与 PDF 共用的划选批注提示条外观与交互回调。
type Options struct {
	Key           string
	Left          float32
	Top           float32
	MaxWidth      float32
	GlassEffect   bool
	DarkSurface   bool
	ActiveColor   string
	ColorPicker   *colorpicker.State
	OnSelectColor func(colorName string)
	StyleActions  []Action
	ExtraActions  []Action
}

// EstimateWidth 根据动作图标数估算提示条自然宽度，用于防裁切与定位。
func EstimateWidth(styleCount, extraCount int) float32 {
	w := float32(12) + float32(len(AllColors))*24
	if styleCount > 0 {
		w += 11 + float32(styleCount)*26
	}
	if extraCount > 0 {
		w += 11 + float32(extraCount)*26
	}
	return w
}

// Width includes the highlighter swatches only when annotations are enabled.
func (opts Options) Width() float32 {
	styles, extras := len(opts.StyleActions), len(opts.ExtraActions)
	if opts.OnSelectColor != nil {
		w := EstimateWidth(styles, extras)
		if opts.ColorPicker != nil {
			w += 24
		}
		return w
	}
	w := 12 + float32(styles+extras)*26
	if styles > 0 && extras > 0 {
		w += 11
	}
	return w
}

// Render 绘制 Markdown 与 PDF 共用的 32px 液态玻璃划选批注提示条。
func Render(c *ui.Context, opts Options) {
	t := c.Theme()
	popBg := t.Background
	line := t.Border
	hoverBg := ui.RGBA(15, 23, 42, 0.06)
	shadowCol := ui.RGBA(15, 23, 42, 0.12)
	textCol := t.Text
	mutedCol := t.TextMuted
	ringCol := t.Text
	if opts.DarkSurface || t.Dark {
		popBg = t.Surface
		if opts.DarkSurface && !t.Dark {
			popBg = ui.Hex("#1E222A")
			line = ui.RGBA(255, 255, 255, 0.16)
			textCol = ui.Hex("#EEF2F8")
			mutedCol = ui.Hex("#B8C1D1")
			ringCol = ui.Hex("#F8FAFC")
		}
		hoverBg = ui.RGBA(255, 255, 255, 0.08)
		shadowCol = ui.RGBA(0, 0, 0, 0.50)
	}

	activeCol := NormalizeColor(opts.ActiveColor)
	estW := opts.Width()
	needScroll := opts.MaxWidth > 0 && estW > opts.MaxWidth

	var host ui.Element
	if needScroll {
		host = ui.ScrollHorizontal(c.Key(opts.Key)).Absolute().Left(opts.Left).Top(opts.Top).
			MaxWidth(opts.MaxWidth).Height(32).Scrollbars(false)
	} else {
		host = ui.Row(c.Key(opts.Key)).Absolute().Left(opts.Left).Top(opts.Top).
			Height(32).Padding(0, 6).Gap(2).AlignItems(ui.Center)
	}

	if opts.GlassEffect {
		glassTheme := t
		if opts.DarkSurface && !t.Dark {
			cp := *t
			cp.Dark = true
			cp.Surface = ui.Hex("#1E222A")
			glassTheme = &cp
		}
		liquidglass.ApplyInteractive(c, opts.Key, host, glassTheme, liquidglass.KindCapsule, 999)
	} else {
		host.Radius(999).Background(popBg).Border(1, line).Shadow(0, 6, 20, 0, shadowCol)
	}

	renderContent := func() {
		colors := AllColors
		if opts.OnSelectColor == nil {
			colors = nil
		}
		for _, cn := range colors {
			colName := cn
			dotCol := AccentColor(colName)
			selected := activeCol == colName
			tip := i18n.Tf("选择%s（记忆颜色）", "Select %s", ColorLabel(colName))
			swBtn := ui.Button(c.Key(opts.Key+"-c-"+colName), "").KeepFocus().Label(tip).Tooltip(tip).
				Size(22, 22).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
				Border(0, ui.Transparent).Background(ui.Transparent)
			if swBtn.Hovered() {
				swBtn.Background(hoverBg)
			}
			swBtn.Children(func() {
				dotSz := float32(12)
				if selected || swBtn.Hovered() {
					dotSz = 13.5
				}
				dot := ui.Box(c).Size(dotSz, dotSz).Radius(999).Background(dotCol)
				if selected {
					dot.Border(1.6, ringCol)
				} else {
					dot.Border(0.8, ui.RGBA(0, 0, 0, 0.08))
				}
			})
			if swBtn.Clicked() && opts.OnSelectColor != nil {
				if opts.ColorPicker != nil {
					opts.ColorPicker.Reset()
				}
				opts.OnSelectColor(colName)
			}
		}
		if opts.OnSelectColor != nil && opts.ColorPicker != nil {
			trig := colorpicker.RenderTrigger(c, opts.Key+"-c-custom", colorpicker.TriggerOptions{
				Active:    !IsPresetColor(activeCol),
				Color:     AccentColor(activeCol),
				Label:     i18n.T("自定义批注颜色", "Custom Highlight Color"),
				Size:      22,
				DotSize:   12,
				RingColor: ringCol,
				HoverBg:   hoverBg,
				OnClick: func() {
					opts.ColorPicker.Open = !opts.ColorPicker.Open
					if opts.ColorPicker.Open {
						opts.ColorPicker.SyncColor(AccentColor(activeCol))
					}
				},
			})
			colorpicker.RenderPopover(c, trig, opts.ColorPicker, colorpicker.Options{
				Key:           opts.Key + "-cp",
				Title:         i18n.T("批注颜色", "Highlight Color"),
				CurrentValue:  activeCol,
				CurrentColor:  AccentColor(activeCol),
				Swatches:      PresetSwatches(),
				CloseOnSwatch: true,
				GlassEffect:   opts.GlassEffect,
				DarkSurface:   opts.DarkSurface,
				OnCommit: func(val string, _ ui.Color, hex string) {
					if val != "" {
						opts.OnSelectColor(val)
					} else {
						opts.OnSelectColor(hex)
					}
				},
			})
		}

		needDivider := len(colors) > 0
		renderActions := func(actions []Action) {
			if len(actions) == 0 {
				return
			}
			if needDivider {
				ui.Box(c).Width(1).Height(14).Margin(0, 4).Background(line).Shrink(0)
			}
			needDivider = true
			for _, act := range actions {
				a := act
				btn := ui.Button(c.Key(a.Key), "").KeepFocus().Label(a.Label).Tooltip(a.Label).
					Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent)
				fg := mutedCol
				if a.Accent {
					fg = t.Accent
				}
				if a.Color != nil {
					fg = *a.Color
				}
				if btn.Hovered() {
					if a.Accent {
						btn.Background(t.Accent.Alpha(0.14))
					} else {
						btn.Background(hoverBg)
						if a.Color == nil {
							fg = textCol
						}
					}
				}
				btn.TextColor(fg)
				btn.Children(func() {
					if a.Icon != nil {
						ui.Icon(c, a.Icon).FontSize(14)
					}
				})
				if btn.Clicked() && a.OnClick != nil {
					a.OnClick()
				}
				if a.Popover != nil {
					a.Popover(btn)
				}
			}
		}

		renderActions(opts.StyleActions)
		renderActions(opts.ExtraActions)
	}

	if needScroll {
		host.Children(func() {
			ui.Row(c).Height(32).Padding(0, 6).Gap(2).AlignItems(ui.Center).Children(renderContent)
		})
	} else {
		host.Children(renderContent)
	}
}
