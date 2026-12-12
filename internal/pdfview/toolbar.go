package pdfview

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotbar"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

var inkPaletteHex = []string{
	"#1F2329",
	"#E5484D",
	"#3B82F6",
	"#2F9E63",
	"#9B7BEA",
	"#E5A93C",
}

// HighlightAccentColor 返回 5 色批注体系的柔雅纸感强调色。
func HighlightAccentColor(colorName string) ui.Color {
	switch pdfannot.NormalizeColor(colorName) {
	case pdfannot.ColorGreen:
		return ui.Hex("#4EAD75")
	case pdfannot.ColorBlue:
		return ui.Hex("#5B8DEF")
	case pdfannot.ColorPink:
		return ui.Hex("#DF6B93")
	case pdfannot.ColorPurple:
		return ui.Hex("#9B7BEA")
	default:
		return ui.Hex("#E5A93C")
	}
}

func highlightFillColor(colorName string, darkPaper bool, active bool) ui.Color {
	var base ui.Color
	switch pdfannot.NormalizeColor(colorName) {
	case pdfannot.ColorGreen:
		base = ui.Hex("#4ADE80")
	case pdfannot.ColorBlue:
		base = ui.Hex("#60A5FA")
	case pdfannot.ColorPink:
		base = ui.Hex("#F472B6")
	case pdfannot.ColorPurple:
		base = ui.Hex("#C084FC")
	default:
		base = ui.Hex("#FACC15")
	}
	alpha := float32(0.28)
	if darkPaper {
		alpha = 0.22
	}
	if active {
		alpha += 0.10
	}
	return base.Alpha(alpha)
}

func (ts *TabState) renderFloatingToolbar(c *ui.Context, fs float32, glassOn bool, onSavePDF func(), onCyclePaper func()) {
	t := c.Theme()
	pal := resolveToolbarPalette(t, ts.PaperFilter)

	sc := ts.TBScale
	if sc < 0.7 || sc > 1.6 {
		sc = 1
	}
	maxBarW := ts.lastViewportW - 24
	if maxBarW < 260 {
		maxBarW = 960
	}
	maxBarW /= sc
	dragX := max(0, ts.lastViewportW/2-40)
	dragBounds := ui.Rect{X: -dragX, Y: 0, W: 2 * dragX, H: max(0, ts.lastViewportH-90)}

	iconBtn := func(key string, icon *ui.SVG, tip string, active bool) bool {
		btn := ui.Button(c.Key(key), "").KeepFocus().Label(tip).Tooltip(tip).
			Size(27, 27).Padding(0).Radius(6).Center().
			Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.idle)
		if active {
			btn.Background(pal.activeBg).TextColor(pal.activeFg)
		} else if btn.Hovered() {
			btn.Background(pal.hoverBg).TextColor(pal.fg)
		}
		btn.Children(func() { ui.Icon(c, icon).FontSize(fs + 2) })
		return btn.Clicked()
	}

	ui.Column(c.Key("pdf-toolbar-wrap")).Absolute().Top(10).Left(0).Right(0).
		AlignItems(ui.Center).PassThrough().Children(func() {
		ui.Column(c.Key("pdf-toolbar-dock")).AlignItems(ui.Center).Gap(6).
			Scale(sc, sc).TransformOrigin(0.5, 0).
			Draggable(&ts.TBOffset, ui.DraggableOptions{Bounds: &dragBounds, Rigid: true}).Children(func() {
		// 主工具胶囊（支持窄分屏自适应横向滚动与液态玻璃悬浮质感）
		tbScroll := ui.ScrollHorizontal(c.Key("pdf-main-tb-scroll")).MaxWidth(maxBarW).Scrollbars(false)
		if glassOn {
			glassTheme := t
			if pal.darkSurface && !t.Dark {
				cp := *t
				cp.Dark = true
				cp.Surface = ui.Hex("#1E222A")
				glassTheme = &cp
			}
			liquidglass.ApplyInteractive(c, "pdf-main-tb-scroll", tbScroll, glassTheme, liquidglass.KindCapsule, 999)
		} else {
			tbScroll.Radius(9).Background(pal.bg).Border(1, pal.line).Shadow(0, 8, 26, 0, pal.shadow)
		}
		tbScroll.Children(func() {
			ui.Row(c.Key("pdf-main-toolbar")).Height(34).Padding(0, 6).Gap(2).AlignItems(ui.Center).Children(func() {
			tools := []struct {
				tool Tool
				icon *ui.SVG
				tip  string
			}{
				{ToolSelect, icons.PDFSelect, i18n.T("选择文本与对象 (V)", "Select (V)")},
				{ToolPan, icons.PDFHand, i18n.T("抓手平移画布 (H)", "Pan (H)")},
				{ToolMarkup, icons.PDFMarkup, i18n.T("文本标记 (M)", "Markup (M)")},
				{ToolPen, icons.PDFPen, i18n.T("手写笔 (P)", "Pen (P)")},
				{ToolEraser, icons.PDFEraser, i18n.T("笔画橡皮擦 (E)", "Eraser (E)")},
				{ToolArea, icons.PDFArea, i18n.T("框选批注 (A)", "Area Clip (A)")},
				{ToolText, icons.PDFText, i18n.T("自由文本 (T)", "FreeText (T)")},
				{ToolShape, icons.PDFShape, i18n.T("矢量图形 (S)", "Shape (S)")},
				{ToolPin, icons.PDFPin, i18n.T("便签图钉 (N)", "Sticky Pin (N)")},
			}

			for _, item := range tools {
				it := item
				active := ts.Tool == it.tool
				btn := ui.Button(c.Key(fmt.Sprintf("pdf-tool-%d", it.tool)), "").KeepFocus().
					Label(it.tip).Tooltip(it.tip).Size(27, 27).Padding(0).Radius(6).Center().
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.idle)
				if active {
					btn.Background(pal.activeBg).TextColor(pal.activeFg)
				} else if btn.Hovered() {
					btn.Background(pal.hoverBg).TextColor(pal.fg)
				}
				btn.Children(func() {
					ui.Icon(c, it.icon).FontSize(fs + 2)
				})
				if btn.Clicked() {
					ts.CommitFreeText()
					ts.CloseEditPopover()
					ts.resetDragState()
					ts.Tool = it.tool
					ts.PendingSel = nil
				}
			}

			ui.Box(c).Width(1).Height(15).Margin(0, 4).Background(pal.line)

			// Undo / Redo
			undoBtn := ui.Button(c.Key("pdf-undo"), "").KeepFocus().
				Label(i18n.T("撤销 (Ctrl+Z)", "Undo (Ctrl+Z)")).Tooltip(i18n.T("撤销 (Ctrl+Z)", "Undo (Ctrl+Z)")).
				Size(25, 25).Padding(0).Radius(6).Center().Border(0, ui.Transparent).Background(ui.Transparent)
			if ts.History.CanUndo() {
				undoBtn.TextColor(pal.idle)
				if undoBtn.Hovered() {
					undoBtn.Background(pal.hoverBg).TextColor(pal.fg)
				}
			} else {
				undoBtn.TextColor(pal.idle.Alpha(0.32))
			}
			undoBtn.Children(func() { ui.Icon(c, icons.PDFUndo).FontSize(fs + 1.5) })
			if undoBtn.Clicked() {
				ts.Undo()
			}

			redoBtn := ui.Button(c.Key("pdf-redo"), "").KeepFocus().
				Label(i18n.T("重做 (Ctrl+Y)", "Redo (Ctrl+Y)")).Tooltip(i18n.T("重做 (Ctrl+Y)", "Redo (Ctrl+Y)")).
				Size(25, 25).Padding(0).Radius(6).Center().Border(0, ui.Transparent).Background(ui.Transparent)
			if ts.History.CanRedo() {
				redoBtn.TextColor(pal.idle)
				if redoBtn.Hovered() {
					redoBtn.Background(pal.hoverBg).TextColor(pal.fg)
				}
			} else {
				redoBtn.TextColor(pal.idle.Alpha(0.32))
			}
			redoBtn.Children(func() { ui.Icon(c, icons.PDFRedo).FontSize(fs + 1.5) })
			if redoBtn.Clicked() {
				ts.Redo()
			}

			ui.Box(c).Width(1).Height(15).Margin(0, 4).Background(pal.line)

			// 缩放控制
			if iconBtn("pdf-zout", icons.PDFZoomOut, i18n.T("缩小", "Zoom Out"), false) {
				ts.SetZoom(ts.Zoom - 0.1)
			}

			zVal := ui.Button(c.Key("pdf-zreset"), fmt.Sprintf("%d%%", int(ts.Zoom*100+0.5))).KeepFocus().
				Tooltip(i18n.T("点击重置为 100%", "Reset Zoom to 100%")).
				FontSize(fs - 0.5).Padding(2, 6).Radius(5).Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.fg)
			if zVal.Hovered() {
				zVal.Background(pal.hoverBg)
			}
			if zVal.Clicked() {
				ts.SetZoom(1.0)
			}

			if iconBtn("pdf-zin", icons.PDFZoomIn, i18n.T("放大", "Zoom In"), false) {
				ts.SetZoom(ts.Zoom + 0.1)
			}

			if iconBtn("pdf-zfit", icons.PDFFitWidth, i18n.T("缩放至适配当前视口宽度", "Fit Width"), false) {
				ts.FitWidth(ts.lastViewportW)
			}

			ui.Box(c).Width(1).Height(15).Margin(0, 4).Background(pal.line)

			// 单页 / 双页布局切换
			layoutIcon, layoutTip := icons.PDFLayoutSingle, i18n.T("单页布局（点击切换双页）", "Single Page (click for Spread)")
			if ts.Layout == LayoutSpread {
				layoutIcon, layoutTip = icons.PDFLayoutSpread, i18n.T("双页布局（点击切换单页）", "Spread (click for Single Page)")
			}
			if iconBtn("pdf-layout", layoutIcon, layoutTip, ts.Layout == LayoutSpread) {
				if ts.Layout == LayoutSingle {
					ts.Layout = LayoutSpread
				} else {
					ts.Layout = LayoutSingle
				}
			}

			// PDF 纸面明暗模式快速切换（原纸 / 护眼 / 暗夜）
			paperIcon, paperName := icons.PDFPaperOriginal, i18n.T("原纸", "Original")
			switch ts.PaperFilter {
			case pdfannot.PaperSepia:
				paperIcon, paperName = icons.PDFPaperSepia, i18n.T("护眼", "Sepia")
			case pdfannot.PaperDarkPaper:
				paperIcon, paperName = icons.PDFPaperDark, i18n.T("暗夜", "Dark")
			}
			paperTip := i18n.T("纸面模式：", "Paper: ") + paperName + i18n.T("（点击切换 原纸 / 护眼 / 暗夜）", " (click to cycle Original / Sepia / Dark)")
			if iconBtn("pdf-paper-filter", paperIcon, paperTip, ts.PaperFilter == pdfannot.PaperSepia || ts.PaperFilter == pdfannot.PaperDarkPaper) {
				if onCyclePaper != nil {
					onCyclePaper()
				} else {
					switch ts.PaperFilter {
					case pdfannot.PaperSepia:
						ts.PaperFilter = pdfannot.PaperDarkPaper
					case pdfannot.PaperDarkPaper:
						ts.PaperFilter = pdfannot.PaperOriginal
					default:
						ts.PaperFilter = pdfannot.PaperSepia
					}
				}
			}

			sizeTip := i18n.Tf("工具条大小 %d%%（点击切换，拖动工具条可移动位置）", "Toolbar size %d%% (click to cycle, drag the bar to move)", int(sc*100+0.5))
			if iconBtn("pdf-tb-size", icons.PDFToolbarSize, sizeTip, false) {
				switch {
				case sc < 0.95:
					ts.TBScale = 1
				case sc < 1.1:
					ts.TBScale = 1.2
				case sc < 1.3:
					ts.TBScale = 1.4
				default:
					ts.TBScale = 0.85
				}
				if ts.OnToolbarScaleChange != nil {
					ts.OnToolbarScaleChange(ts.TBScale)
				}
			}

			if onSavePDF != nil {
				saveBtn := ui.Button(c.Key("pdf-save-copy"), "").KeepFocus().
					Label(i18n.T("导出带批注 PDF", "Save Annotated PDF")).Tooltip(i18n.T("写入标准 ISO 32000 批注并导出 PDF 副本", "Export PDF with ISO 32000 annotations")).
					Size(26, 26).Padding(0).Radius(6).Center().Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.idle)
				if saveBtn.Hovered() {
					saveBtn.Background(pal.activeBg).TextColor(pal.activeFg)
				}
				saveBtn.Children(func() { ui.Icon(c, icons.PDFSave).FontSize(fs + 1.5) })
				if saveBtn.Clicked() {
					onSavePDF()
				}
			}
			})
		})

		// 上下文次级属性条（仅创建/编辑类工具激活时显示）
		if ts.Tool == ToolPen || ts.Tool == ToolMarkup || ts.Tool == ToolArea || ts.Tool == ToolPin || ts.Tool == ToolShape || ts.Tool == ToolText || ts.Tool == ToolEraser {
			ts.renderSubToolbar(c, fs, pal)
		}
		})
	})
}

func (ts *TabState) renderSubToolbar(c *ui.Context, fs float32, pal toolbarPalette) {
	t := c.Theme()
	ui.Row(c.Key("pdf-sub-toolbar")).Height(30).Padding(0, 9).Gap(6).AlignItems(ui.Center).
		Radius(8).Background(pal.bg).Border(1, pal.line).Shadow(0, 4, 14, 0, pal.shadow).Children(func() {
		switch ts.Tool {
		case ToolPen:
			presets := []struct {
				id, lbl string
			}{
				{pdfannot.PenFountain, i18n.T("钢笔", "Fountain")},
				{pdfannot.PenHighlighter, i18n.T("荧光刷", "Brush")},
				{pdfannot.PenLaser, i18n.T("激光笔", "Laser")},
			}
			for _, pr := range presets {
				p := pr
				b := ui.Button(c.Key("pdf-pp-"+p.id), p.lbl).KeepFocus().FontSize(fs - 0.8).Padding(2, 7).Radius(5).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.idle)
				if ts.PenPreset == p.id {
					b.Background(pal.activeBg).TextColor(pal.activeFg).Bold()
				} else if b.Hovered() {
					b.Background(pal.hoverBg).TextColor(pal.fg)
				}
				if b.Clicked() {
					ts.PenPreset = p.id
				}
			}
			ui.Box(c).Width(1).Height(14).Background(pal.line)
			for _, hex := range inkPaletteHex {
				hx := hex
				sw := ui.Button(c.Key("pdf-ink-"+hx), "").KeepFocus().Size(18, 18).Padding(0).Radius(999).Center().
					Border(0, ui.Transparent).Background(ui.Transparent)
				sw.Children(func() {
					sz := float32(12)
					if ts.InkColor == hx {
						sz = 14
					}
					dot := ui.Box(c).Size(sz, sz).Radius(999).Background(ui.Hex(hx))
					if ts.InkColor == hx {
						dot.Border(1.5, pal.fg)
					}
				})
				if sw.Clicked() {
					ts.InkColor = hx
				}
			}
			ui.Box(c).Width(1).Height(14).Background(pal.line)
			for _, w := range []float32{2, 3.5, 6, 10} {
				ww := w
				wb := ui.Button(c.Key(fmt.Sprintf("pdf-w-%.1f", ww)), fmt.Sprintf("%.0fpx", ww)).KeepFocus().
					FontSize(fs - 1).Padding(2, 5).Radius(4).Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.idle)
				if math.Abs(float64(ts.InkWidth-ww)) < 0.6 {
					wb.Background(pal.activeBg).TextColor(pal.activeFg).Bold()
				} else if wb.Hovered() {
					wb.Background(pal.hoverBg).TextColor(pal.fg)
				}
				if wb.Clicked() {
					ts.InkWidth = ww
				}
			}

		case ToolMarkup, ToolArea, ToolPin:
			if ts.Tool == ToolMarkup {
				styles := []struct{ id, lbl string }{
					{pdfannot.StyleHighlight, i18n.T("高亮", "Highlight")},
					{pdfannot.StyleUnderline, i18n.T("下划线", "Underline")},
					{pdfannot.StyleWavy, i18n.T("波浪线", "Wavy")},
					{pdfannot.StyleStrike, i18n.T("删除线", "Strike")},
				}
				for _, st := range styles {
					s := st
					b := ui.Button(c.Key("pdf-ms-"+s.id), s.lbl).KeepFocus().FontSize(fs - 0.8).Padding(2, 7).Radius(5).
						Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.idle)
					if ts.MarkupStyle == s.id {
						b.Background(pal.activeBg).TextColor(pal.activeFg).Bold()
					} else if b.Hovered() {
						b.Background(pal.hoverBg).TextColor(pal.fg)
					}
					if b.Clicked() {
						ts.MarkupStyle = s.id
					}
				}
				ui.Box(c).Width(1).Height(14).Background(pal.line)
			} else if ts.Tool == ToolArea {
				ui.Text(c, i18n.T("拖拽框选公式或图表：", "Drag to clip area:")).FontSize(fs - 0.8).TextColor(pal.idle)
			} else {
				ui.Text(c, i18n.T("点击页面放置便签：", "Click page to place pin:")).FontSize(fs - 0.8).TextColor(pal.idle)
			}
			for _, cn := range pdfannot.AllColors {
				colName := cn
				sw := ui.Button(c.Key("pdf-mc-"+colName), "").KeepFocus().Size(19, 19).Padding(0).Radius(999).Center().
					Border(0, ui.Transparent).Background(ui.Transparent)
				sw.Children(func() {
					sz := float32(12)
					if ts.MarkupColor == colName {
						sz = 14
					}
					dot := ui.Box(c).Size(sz, sz).Radius(999).Background(HighlightAccentColor(colName))
					if ts.MarkupColor == colName {
						dot.Border(1.5, pal.fg)
					}
				})
				if sw.Clicked() {
					ts.MarkupColor = colName
					if ts.OnMarkupColorChange != nil {
						ts.OnMarkupColorChange(colName)
					}
				}
			}

		case ToolShape:
			shapes := []struct{ id, lbl string }{
				{pdfannot.ShapeArrow, i18n.T("箭头", "Arrow")},
				{pdfannot.ShapeRect, i18n.T("矩形", "Rect")},
				{pdfannot.ShapeEllipse, i18n.T("椭圆", "Ellipse")},
			}
			for _, sh := range shapes {
				s := sh
				b := ui.Button(c.Key("pdf-sk-"+s.id), s.lbl).KeepFocus().FontSize(fs - 0.8).Padding(2, 7).Radius(5).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.idle)
				if ts.ShapeKind == s.id {
					b.Background(pal.activeBg).TextColor(pal.activeFg).Bold()
				} else if b.Hovered() {
					b.Background(pal.hoverBg).TextColor(pal.fg)
				}
				if b.Clicked() {
					ts.ShapeKind = s.id
				}
			}
			ui.Box(c).Width(1).Height(14).Background(pal.line)
			for _, hex := range inkPaletteHex {
				hx := hex
				sw := ui.Button(c.Key("pdf-shink-"+hx), "").KeepFocus().Size(18, 18).Padding(0).Radius(999).Center().
					Border(0, ui.Transparent).Background(ui.Transparent)
				sw.Children(func() {
					dot := ui.Box(c).Size(12, 12).Radius(999).Background(ui.Hex(hx))
					if ts.InkColor == hx {
						dot.Border(1.5, pal.fg)
					}
				})
				if sw.Clicked() {
					ts.InkColor = hx
				}
			}

		case ToolText:
			ui.Text(c, i18n.T("点击页面插入文字：", "Click page to insert text:")).FontSize(fs - 0.8).TextColor(pal.idle)
			for _, hex := range inkPaletteHex {
				hx := hex
				sw := ui.Button(c.Key("pdf-tc-"+hx), "").KeepFocus().Size(18, 18).Padding(0).Radius(999).Center().
					Border(0, ui.Transparent).Background(ui.Transparent)
				sw.Children(func() {
					dot := ui.Box(c).Size(12, 12).Radius(999).Background(ui.Hex(hx))
					if ts.TextColor == hx {
						dot.Border(1.5, pal.fg)
					}
				})
				if sw.Clicked() {
					ts.TextColor = hx
				}
			}
			ui.Box(c).Width(1).Height(14).Background(pal.line)
			for _, sz := range []float32{12, 14, 16, 20} {
				s := sz
				b := ui.Button(c.Key(fmt.Sprintf("pdf-ts-%.0f", s)), fmt.Sprintf("%.0fpx", s)).KeepFocus().
					FontSize(fs - 1).Padding(2, 5).Radius(4).Border(0, ui.Transparent).Background(ui.Transparent).TextColor(pal.idle)
				if ts.TextSize == s {
					b.Background(pal.activeBg).TextColor(pal.activeFg).Bold()
				} else if b.Hovered() {
					b.Background(pal.hoverBg).TextColor(pal.fg)
				}
				if b.Clicked() {
					ts.TextSize = s
				}
			}

		case ToolEraser:
			ui.Text(c, i18n.T("点击或划过任意手写笔迹/图形即可擦除", "Click or sweep over ink/shape to erase")).FontSize(fs - 0.8).TextColor(pal.idle)
			clrBtn := ui.Button(c.Key("pdf-clear-ink"), i18n.T("清除本页手写", "Clear Page Ink")).KeepFocus().
				FontSize(fs - 0.8).Padding(2, 7).Radius(5).Border(0, ui.Transparent).
				Background(t.Danger.Alpha(0.16)).TextColor(t.Danger)
			if clrBtn.Clicked() {
				ts.ClearPageInk(ts.PageUIDAt(ts.ActivePageIdx))
			}
		}
	})
}

type toolbarPalette struct {
	darkSurface bool
	bg          ui.Color
	fg          ui.Color
	idle        ui.Color
	line        ui.Color
	hoverBg     ui.Color
	activeBg    ui.Color
	activeFg    ui.Color
	shadow      ui.Color
}

func resolveToolbarPalette(t *ui.Theme, paper pdfannot.PaperFilter) toolbarPalette {
	if paper == pdfannot.PaperDarkPaper {
		activeFg := t.Accent
		if !t.Dark {
			activeFg = t.Accent.Mix(ui.Hex("#FFFFFF"), 0.28)
		}
		return toolbarPalette{
			darkSurface: true,
			bg:          ui.Hex("#23262E").Alpha(0.96),
			fg:          ui.Hex("#FFFFFF"),
			idle:        ui.Hex("#E2E8F0"),
			line:        ui.RGBA(255, 255, 255, 0.30),
			hoverBg:     ui.RGBA(255, 255, 255, 0.14),
			activeBg:    activeFg.Alpha(0.22),
			activeFg:    activeFg,
			shadow:      ui.RGBA(0, 0, 0, 0.52),
		}
	}
	if t.Dark {
		return toolbarPalette{
			darkSurface: true,
			bg:          t.Surface.Alpha(0.96),
			fg:          t.Text,
			idle:        t.Text.Alpha(0.86),
			line:        t.Text.Alpha(0.24),
			hoverBg:     ui.RGBA(255, 255, 255, 0.12),
			activeBg:    t.Accent.Alpha(0.20),
			activeFg:    t.Accent,
			shadow:      ui.RGBA(0, 0, 0, 0.45),
		}
	}
	return toolbarPalette{
		darkSurface: false,
		bg:          t.Background.Alpha(0.96),
		fg:          t.Text,
		idle:        t.TextMuted,
		line:        t.Border,
		hoverBg:     t.Border.Alpha(0.38),
		activeBg:    t.Accent.Alpha(0.14),
		activeFg:    t.Accent,
		shadow:      ui.RGBA(15, 23, 42, 0.10),
	}
}

func (ts *TabState) anchorToViewport(pageUID string, normX, normY float32) (vx, vy float32, ok bool) {
	if ts == nil || ts.pageRects == nil {
		return 0, 0, false
	}
	rc, exists := ts.pageRects[pageUID]
	if !exists || rc.W <= 0 || rc.H <= 0 {
		return 0, 0, false
	}
	rot := 0
	for _, op := range ts.Annot.PageEdits {
		if op.PageUID == pageUID {
			rot = op.Rotation
			break
		}
	}
	px, py := normToVisualPt(normX, normY, rot)
	vx = rc.X + px*rc.W
	vy = rc.Y + py*rc.H
	if vy < -20 || vy > ts.lastViewportH+20 || vx < -20 || vx > ts.lastViewportW+20 {
		return 0, 0, false
	}
	return vx, vy, true
}

func (ts *TabState) renderSelectionBar(c *ui.Context, fs float32, glassOn bool, viewW, viewH float32) {
	if ts.PendingSel == nil || len(ts.PendingSel.Rects) == 0 {
		return
	}
	ax, ay, ok := ts.anchorToViewport(ts.PendingSel.PageUID, ts.PendingSel.AnchorNormX, ts.PendingSel.AnchorNormY)
	if !ok {
		return
	}
	estW := annotbar.EstimateWidth(4, 3)
	maxBarW := max(float32(180), viewW-24)
	barW := min(estW, maxBarW)
	const barH = float32(32)
	px := max(12, min(viewW-barW-12, ax-barW*0.5))
	py := ay - barH - 8
	if py < 50 {
		py = min(viewH-barH-8, ay+24)
	}

	activeCol := pdfannot.NormalizeColor(ts.MarkupColor)
	applyMarkup := func(style string) {
		sel := ts.PendingSel
		if sel == nil {
			return
		}
		ts.PendingSel = nil
		ts.AddHighlight(sel.PageUID, activeCol, style, sel.Quote, sel.Rects)
	}

	annotbar.Render(c, annotbar.Options{
		Key:         "pdf-sel-bar",
		Left:        px,
		Top:         py,
		MaxWidth:    maxBarW,
		GlassEffect: glassOn,
		DarkSurface: ts.PaperFilter == pdfannot.PaperDarkPaper || c.Theme().Dark,
		ActiveColor: activeCol,
		OnSelectColor: func(colName string) {
			ts.MarkupColor = colName
			if ts.OnMarkupColorChange != nil {
				ts.OnMarkupColorChange(colName)
			}
		},
		StyleActions: []annotbar.Action{
			{Key: "pdf-sel-st-hl", Icon: icons.PDFMarkup, Label: i18n.T("高亮", "Highlight"), OnClick: func() { applyMarkup(pdfannot.StyleHighlight) }},
			{Key: "pdf-sel-st-ul", Icon: icons.TextUnderline, Label: i18n.T("下划线", "Underline"), OnClick: func() { applyMarkup(pdfannot.StyleUnderline) }},
			{Key: "pdf-sel-st-wavy", Icon: icons.TextWavy, Label: i18n.T("波浪线", "Wavy Underline"), OnClick: func() { applyMarkup(pdfannot.StyleWavy) }},
			{Key: "pdf-sel-st-strike", Icon: icons.TextStrike, Label: i18n.T("删除线", "Strikethrough"), OnClick: func() { applyMarkup(pdfannot.StyleStrike) }},
		},
		ExtraActions: []annotbar.Action{
			{
				Key:   "pdf-sel-ann",
				Icon:  icons.Comment,
				Label: i18n.T("批注", "Note"),
				OnClick: func() {
					sel := ts.PendingSel
					if sel == nil {
						return
					}
					ts.PendingSel = nil
					if added := ts.AddHighlight(sel.PageUID, activeCol, pdfannot.StyleHighlight, sel.Quote, sel.Rects); added != nil && ts.OnStartEditID != nil {
						ts.OnStartEditID(added.ID)
					}
				},
			},
			{
				Key:   "pdf-sel-copy",
				Icon:  icons.Copy,
				Label: i18n.T("复制", "Copy"),
				OnClick: func() {
					if ts.PendingSel == nil {
						return
					}
					if ts.OnCopyText != nil {
						ts.OnCopyText(ts.PendingSel.Quote)
					} else {
						c.WriteClipboard(ts.PendingSel.Quote)
					}
					ts.PendingSel = nil
				},
			},
			{
				Key:    "pdf-sel-qmd",
				Icon:   icons.QuoteToNote,
				Label:  i18n.T("引用到笔记", "Quote to Notes"),
				Accent: true,
				OnClick: func() {
					sel := ts.PendingSel
					if sel == nil {
						return
					}
					ts.PendingSel = nil
					if ts.OnQuoteToMD != nil {
						ts.OnQuoteToMD(ts.Path, sel.PageIdx+1, sel.Quote, "")
					}
				},
			},
		},
	})
}

func (ts *TabState) renderEditPopover(c *ui.Context, fs float32, glassOn bool, viewW, viewH float32) {
	if ts.EditPopAnn == "" {
		return
	}
	var target pdfannot.Annotation
	found := false
	for i := range ts.Annot.Items {
		if ts.Annot.Items[i].ID == ts.EditPopAnn {
			target = ts.Annot.Items[i]
			found = true
			break
		}
	}
	if !found {
		ts.CloseEditPopover()
		return
	}
	ax, ay, ok := ts.anchorToViewport(ts.EditPopPageUID, ts.EditPopNormX, ts.EditPopNormY)
	if !ok {
		return
	}
	t := c.Theme()
	darkSurface := ts.PaperFilter == pdfannot.PaperDarkPaper || t.Dark
	popBg := t.Background
	line := t.Border
	fg := t.Text
	idle := t.TextMuted
	hoverBg := ui.RGBA(15, 23, 42, 0.06)
	shadowCol := ui.RGBA(15, 23, 42, 0.14)
	if darkSurface {
		popBg = t.Surface
		if !t.Dark {
			popBg = ui.Hex("#1E222A")
			line = ui.RGBA(255, 255, 255, 0.16)
			fg = ui.Hex("#EEF2F8")
			idle = ui.Hex("#B8C1D1")
		}
		hoverBg = ui.RGBA(255, 255, 255, 0.08)
		shadowCol = ui.RGBA(0, 0, 0, 0.50)
	}
	minPopW := float32(250)
	maxPopW := max(minPopW, min(float32(760), viewW-24))
	defaultPopW := min(float32(360), maxPopW)
	popW := defaultPopW
	if ts.EditPopW > 0 {
		popW = max(minPopW, min(maxPopW, ts.EditPopW))
	}
	minBodyH := float32(84)
	maxBodyH := max(float32(160), viewH-110)
	var fixedBodyH float32
	scrollMaxH := float32(220)
	if ts.EditPopBodyH > 0 {
		fixedBodyH = max(minBodyH, min(maxBodyH, ts.EditPopBodyH))
		scrollMaxH = fixedBodyH
	}

	editingNote := ts.PopNoteEditingID == target.ID && ts.PopNoteEditor != nil
	hasBody := strings.TrimSpace(target.Body) != ""
	estH := float32(76)
	if fixedBodyH > 0 {
		estH = fixedBodyH + 56
	} else if editingNote {
		estH = 196
	} else if hasBody {
		estH = 150
	}
	px := max(12, min(viewW-popW-12, ax-defaultPopW*0.5))
	var py float32
	if ts.editPopResizeMode != "" {
		py = max(54, min(ts.editPopDragLockedY, viewH-estH-14))
	} else {
		py = ay + 20
		if py+min(estH, 240) > viewH-14 && ay-10-min(estH, 240) >= 54 {
			py = max(54, ay-estH-10)
		} else if py+estH > viewH-14 {
			py = max(54, viewH-estH-14)
		}
	}

	popCard := ui.Column(c.Key("pdf-edit-pop")).Absolute().Left(px).Top(py).Width(popW)
	if glassOn {
		glassTheme := t
		if darkSurface && !t.Dark {
			cp := *t
			cp.Dark = true
			cp.Surface = ui.Hex("#1E222A")
			glassTheme = &cp
		}
		liquidglass.ApplyInteractive(c, "pdf-edit-pop", popCard, glassTheme, liquidglass.KindStrong, 12)
	} else {
		popCard.Radius(12).Background(popBg).Border(1, line).Shadow(0, 8, 26, 0, shadowCol)
	}
	if !ts.editPopJustOpened && !ts.PopNoteNeedFocus && ts.editPopResizeMode == "" && popCard.PressedOutside() {
		ts.CloseEditPopover()
		return
	}
	ts.editPopJustOpened = false

	popCard.Children(func() {
		popClosed := false
		// 1. 顶部紧凑工具条（5 色点 · 样式线性图标 · 打开侧栏/引用/删除）
		ui.Row(c.Key("pdf-ep-bar")).FillWidth().Height(36).Padding(0, 8).Gap(2).AlignItems(ui.Center).Children(func() {
			for _, cn := range pdfannot.AllColors {
				colName := cn
				dotCol := HighlightAccentColor(colName)
				selected := target.Color == colName
				cTip := annotbar.ColorLabel(colName)
				sw := ui.Button(c.Key("pdf-ep-c-"+colName), "").KeepFocus().Label(cTip).Tooltip(cTip).
					Size(22, 22).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent)
				if sw.Hovered() {
					sw.Background(hoverBg)
				}
				sw.Children(func() {
					dotSz := float32(12)
					if selected || sw.Hovered() {
						dotSz = 13.5
					}
					dot := ui.Box(c).Size(dotSz, dotSz).Radius(999).Background(dotCol)
					if selected {
						dot.Border(1.6, fg)
					} else {
						dot.Border(0.8, ui.RGBA(0, 0, 0, 0.08))
					}
				})
				if sw.Clicked() {
					ts.SetAnnotationColor(target.ID, colName)
					target.Color = colName
				}
			}

			if target.Type == pdfannot.AnnHighlight {
				ui.Box(c).Width(1).Height(14).Margin(0, 4).Background(line)
				for _, st := range []struct {
					id   string
					icon *ui.SVG
					lbl  string
				}{
					{pdfannot.StyleHighlight, icons.PDFMarkup, i18n.T("高亮", "Highlight")},
					{pdfannot.StyleUnderline, icons.TextUnderline, i18n.T("下划线", "Underline")},
					{pdfannot.StyleWavy, icons.TextWavy, i18n.T("波浪线", "Wavy Underline")},
					{pdfannot.StyleStrike, icons.TextStrike, i18n.T("删除线", "Strikethrough")},
				} {
					s := st
					active := target.Style == s.id
					b := ui.Button(c.Key("pdf-ep-s-"+s.id), "").KeepFocus().Label(s.lbl).Tooltip(s.lbl).
						Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
						Border(0, ui.Transparent).Background(ui.Transparent).TextColor(idle)
					if active {
						b.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
					} else if b.Hovered() {
						b.Background(hoverBg).TextColor(fg)
					}
					b.Children(func() { ui.Icon(c, s.icon).FontSize(14) })
					if b.Clicked() {
						ts.SetAnnotationStyle(target.ID, s.id)
						target.Style = s.id
					}
				}
			}

			ui.Spacer(c)

			if ts.OnStartEditID != nil {
				drawerBtn := ui.Button(c.Key("pdf-ep-drawer"), "").KeepFocus().
					Label(i18n.T("在右侧批注栏查看", "Open in Notes Drawer")).Tooltip(i18n.T("在右侧批注栏打开", "Open in Notes Drawer")).
					Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(idle)
				if drawerBtn.Hovered() {
					drawerBtn.Background(hoverBg).TextColor(t.Accent)
				}
				drawerBtn.Children(func() { ui.Icon(c, icons.Comment).FontSize(14) })
				if drawerBtn.Clicked() {
					annID := target.ID
					ts.CloseEditPopover()
					ts.OnStartEditID(annID)
					popClosed = true
				}
			}
			if ts.OnQuoteToMD != nil {
				qBtn := ui.Button(c.Key("pdf-ep-qmd"), "").KeepFocus().
					Label(i18n.T("引用到笔记", "Quote to Notes")).Tooltip(i18n.T("引用到笔记", "Quote to Notes")).
					Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.Accent)
				if qBtn.Hovered() {
					qBtn.Background(t.Accent.Alpha(0.14))
				}
				qBtn.Children(func() { ui.Icon(c, icons.QuoteToNote).FontSize(14) })
				if qBtn.Clicked() {
					ts.CommitPopoverNoteEdit()
					bodySnap := target.Body
					for _, cur := range ts.Annot.Items {
						if cur.ID == target.ID {
							bodySnap = cur.Body
							break
						}
					}
					ts.OnQuoteToMD(ts.Path, ts.PageIndexOfUID(target.PageUID)+1, target.Quote, bodySnap)
					ts.CloseEditPopover()
					popClosed = true
				}
			}
			delBtn := ui.Button(c.Key("pdf-ep-del"), "").KeepFocus().
				Label(i18n.T("删除批注", "Delete")).Tooltip(i18n.T("删除批注", "Delete")).
				Size(24, 24).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(idle)
			if delBtn.Hovered() {
				delBtn.Background(t.Danger.Alpha(0.14)).TextColor(t.Danger)
			}
			delBtn.Children(func() { ui.Icon(c, icons.Trash).FontSize(14) })
			if delBtn.Clicked() {
				ts.DeleteAnnotation(target.ID)
				popClosed = true
			}
		})

		if popClosed || ts.EditPopAnn != target.ID {
			return
		}

		// 2. 批注正文展示 / 原地便捷编辑区
		editingNote = ts.PopNoteEditingID == target.ID && ts.PopNoteEditor != nil
		ui.Column(c.Key("pdf-ep-body-wrap")).FillWidth().Padding(8, 10, 12, 10).Gap(6).
			BorderWidth(1, 0, 0, 0).BorderColor(line.Alpha(0.8)).Children(func() {
			if ts.OnRenderPopoverBody != nil {
				noteScroll := ui.Scroll(c.Key("pdf-ep-note-scroll")).FillWidth()
				if fixedBodyH > 0 {
					noteScroll.Height(fixedBodyH)
				} else {
					noteScroll.MaxHeight(scrollMaxH)
				}
				noteScroll.Children(func() {
					ts.OnRenderPopoverBody(c, target, fs, line, hoverBg, idle)
				})
				if rc := noteScroll.Bounds(); rc.H > 0 {
					ts.editPopLastBodyH = rc.H
				}
			} else if editingNote && ts.PopNoteEditor != nil {
				edTheme := *editor.DefaultTheme(t)
				edTheme.Background = transparentEditorBg
				edTheme.ActiveLine = transparentEditorBg
				ts.PopNoteEditor.Theme = &edTheme
				ts.PopNoteEditor.Font = ui.Font{Size: max(float32(12), fs)}
				ts.PopNoteEditor.LineHeight = 1.5
				ts.PopNoteEditor.SoftWrap = true
				ts.PopNoteEditor.FitContent = true
				ts.PopNoteEditor.NoScrollbars = true
				ts.PopNoteEditor.OnInput = func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputKeyDown {
						if ev.Key == ui.KeyEscape || (ev.Key == ui.KeyEnter && (ev.Mods&(ui.Cmd|ui.Ctrl)) != 0) {
							ts.CommitPopoverNoteEdit()
							return true
						}
					}
					return false
				}

				edBox := ui.Box(c.Key("pdf-ep-edbox-"+target.ID)).FillWidth().MinHeight(48).
					Padding(6, 8).Radius(6).Background(t.Surface).Border(1.2, t.Accent.Alpha(0.75)).Clip()
				if fixedBodyH > 0 {
					edBox.Height(max(48, fixedBodyH-28))
				} else {
					edBox.MaxHeight(150)
				}
				edBox.Children(func() {
					edScroll := ui.Scroll(c.Key("pdf-ep-edscroll-"+target.ID)).FillWidth()
					if fixedBodyH > 0 {
						edScroll.Height(max(36, fixedBodyH-40))
					} else {
						edScroll.MaxHeight(138)
					}
					edScroll.Children(func() {
						edEl := editor.View(c.Key("pdf-ep-ed-"+target.ID), ts.PopNoteEditor).FillWidth().FocusRingColor(ui.Transparent)
						if ts.PopNoteNeedFocus {
							ts.PopNoteNeedFocus = false
							edEl.Focus(ui.FocusOptions{PreventScroll: true})
						}
					})
				})
				if rc := edBox.Bounds(); rc.H > 0 {
					ts.editPopLastBodyH = rc.H + 28
				}
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.T("Ctrl+Enter 保存", "Ctrl+Enter to save")).FontSize(fs - 2).TextColor(t.TextMuted.Alpha(0.75))
					ui.Spacer(c)
					cancelBtn := ui.Button(c.Key("pdf-ep-cancel"), i18n.T("取消", "Cancel")).KeepFocus().
						FontSize(fs - 1.4).Padding(2, 8).Radius(5).Border(1, line).Background(ui.Transparent).TextColor(t.TextMuted)
					if cancelBtn.Clicked() {
						ts.PopNoteEditingID = ""
						ts.PopNoteEditor = nil
						ts.PopNoteNeedFocus = false
					}
					saveBtn := ui.Button(c.Key("pdf-ep-save"), i18n.T("保存", "Save")).KeepFocus().
						FontSize(fs - 1.4).Padding(2, 9).Radius(5).Border(0, ui.Transparent).Background(t.Accent).TextColor(ui.Hex("#FFFFFF"))
					if saveBtn.Clicked() {
						ts.CommitPopoverNoteEdit()
					}
				})
			} else if hasBody {
				noteBox := ui.Column(c.Key("pdf-ep-note-read")).FillWidth().Padding(5, 7).Gap(4).Radius(6).
					Background(t.Surface.Alpha(0.65)).Cursor(ui.CursorPointer)
				if noteBox.Hovered() {
					noteBox.Background(t.Surface).Border(1, line)
				}
				noteBox.Children(func() {
					ui.Text(c, i18n.T("批注 · 点击编辑", "Note · Click to edit")).FontSize(fs - 2).Bold().TextColor(HighlightAccentColor(target.Color))
					ns := ui.Scroll(c.Key("pdf-ep-note-scroll")).FillWidth()
					if fixedBodyH > 0 {
						ns.Height(fixedBodyH)
					} else {
						ns.MaxHeight(140)
					}
					ns.Children(func() {
						ui.Text(c, target.Body).FontSize(fs - 0.2).TextColor(t.Text).LineHeight(1.5).FillWidth()
					})
					if rc := ns.Bounds(); rc.H > 0 {
						ts.editPopLastBodyH = rc.H
					}
				})
				if noteBox.Clicked() {
					ts.StartPopoverNoteEdit(target.ID)
				}
			} else {
				addBtn := ui.Box(c.Key("pdf-ep-add-note")).FillWidth().Padding(5, 8).Radius(6).
					Background(t.Surface.Alpha(0.55)).Cursor(ui.CursorPointer)
				if addBtn.Hovered() {
					addBtn.Background(t.Surface).Border(1, line)
				}
				addBtn.Children(func() {
					ui.Text(c, i18n.T("+ 点击此处添加文字批注…", "+ Click to add a note…")).FontSize(fs - 0.5).TextColor(t.TextMuted)
				})
				if addBtn.Clicked() {
					ts.StartPopoverNoteEdit(target.ID)
				}
			}
		})

		handleResize := func(el ui.Element, mode string) {
			if el.DoubleClicked() {
				ts.EditPopW = 0
				ts.EditPopBodyH = 0
				ts.editPopResizeMode = ""
				ts.editPopDragAccumX = 0
				ts.editPopDragAccumY = 0
				c.AnimationFrame()
				return
			}
			dx, dy, held := el.Dragged()
			if held {
				if ts.editPopResizeMode != mode {
					ts.editPopResizeMode = mode
					ts.editPopDragStartW = popW
					startH := fixedBodyH
					if startH <= 0 {
						startH = ts.editPopLastBodyH
					}
					if startH <= 0 {
						startH = max(minBodyH, estH-56)
					}
					ts.editPopDragStartH = max(minBodyH, min(maxBodyH, startH))
					ts.editPopDragAccumX = 0
					ts.editPopDragAccumY = 0
					ts.editPopDragLockedY = py
				}
				if dx != 0 || dy != 0 {
					ts.editPopDragAccumX += dx
					ts.editPopDragAccumY += dy
					if mode == "e" || mode == "se" {
						ts.EditPopW = max(minPopW, min(maxPopW, ts.editPopDragStartW+ts.editPopDragAccumX))
					}
					if mode == "s" || mode == "se" {
						ts.EditPopBodyH = max(minBodyH, min(maxBodyH, ts.editPopDragStartH+ts.editPopDragAccumY))
					}
					c.AnimationFrame()
				}
			} else if ts.editPopResizeMode == mode {
				ts.editPopResizeMode = ""
				ts.editPopDragAccumX = 0
				ts.editPopDragAccumY = 0
			}
		}

		edgeRight := ui.Box(c.Key("pdf-ep-resize-e")).Absolute().Right(0).Top(34).Bottom(14).Width(6).
			KeepFocus().Cursor(ui.CursorResizeEW)
		handleResize(edgeRight, "e")

		edgeBottom := ui.Box(c.Key("pdf-ep-resize-s")).Absolute().Left(8).Right(14).Bottom(0).Height(6).
			KeepFocus().Cursor(ui.CursorResizeNS)
		handleResize(edgeBottom, "s")

		cornerGrip := ui.Box(c.Key("pdf-ep-resize-se")).Absolute().Right(1).Bottom(1).Size(16, 16).
			Center().KeepFocus().Cursor(ui.CursorResizeNWSE).
			Label(i18n.T("拖动调整批注框大小", "Resize note box")).
			Tooltip(i18n.T("拖动调整批注框大小（双击恢复默认）", "Drag to resize note box (double-click to reset)"))
		gripCol := t.TextMuted.Alpha(0.45)
		if cornerGrip.Hovered() || ts.editPopResizeMode == "se" {
			gripCol = t.Accent
		}
		cornerGrip.Children(func() {
			ui.Icon(c, icons.ResizeCorner).FontSize(12).TextColor(gripCol)
		})
		handleResize(cornerGrip, "se")
	})
}

// SetZoom 调整 PDF 缩放倍率并钳制在 [0.5, 3.0]，同时按比例保持当前视口中心滚动位置。
func (ts *TabState) SetZoom(z float32) {
	oldZoom := ts.Zoom
	if z < 0.5 {
		z = 0.5
	} else if z > 3.0 {
		z = 3.0
	}
	next := float32(math.Round(float64(z)*100)) / 100
	if oldZoom > 0 && next != oldZoom && ts.lastViewportH > 0 {
		scale := next / oldZoom
		nextY := max(0, (ts.Scroll.Y+ts.lastViewportH*0.5)*scale-ts.lastViewportH*0.5)
		nextX := ts.Scroll.X
		if ts.lastViewportW > 0 {
			nextX = max(0, (ts.Scroll.X+ts.lastViewportW*0.5)*scale-ts.lastViewportW*0.5)
		}
		ts.Scroll.X = nextX
		ts.Scroll.Y = nextY
		ts.Scroll.ScrollTo(nextX, nextY, ui.Animation{})
	}
	ts.Zoom = next
	if next != oldZoom {
		ts.lastZoomAt = time.Now()
		if ts.Cache != nil {
			ts.Cache.CancelPending()
		}
		if ts.OnRequestUI != nil {
			ts.zoomTimerMu.Lock()
			if ts.zoomTimer != nil {
				ts.zoomTimer.Stop()
			}
			ts.zoomTimer = time.AfterFunc(150*time.Millisecond, func() {
				if !ts.isClosed() && ts.OnRequestUI != nil {
					ts.OnRequestUI()
				}
			})
			ts.zoomTimerMu.Unlock()
		}
	}
}

// FitWidth 将当前 PDF 缩放比例适配至可用视口宽度。
func (ts *TabState) FitWidth(viewportW float32) {
	if ts == nil || viewportW <= 120 {
		return
	}
	wPt, _ := ts.PageSizeAt(ts.ActivePageIdx)
	if wPt <= 10 {
		wPt = 595
	}
	avail := viewportW - 72
	if ts.Layout == LayoutSpread {
		avail = (viewportW - 96) * 0.5
	}
	if avail < 200 {
		avail = 200
	}
	ts.SetZoom(avail / (wPt * 1.28))
}
