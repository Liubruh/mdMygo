package pdfview

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/pdfengine"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// transparentEditorBg 跳过 mygo editor.Theme 对零值 ui.Color{} 的不透明背景回填，让卡片底色透出。
var transparentEditorBg = ui.Color{R: 1, G: 0, B: 0, A: 0}

// View 渲染 PDF 五层同坐标 GPU 阅读与编辑画布、悬浮工具条与原地批注交互层。
func (ts *TabState) View(c *ui.Context, cfg RenderConfig, onSavePDF func()) {
	if ts == nil {
		return
	}
	t := c.Theme()
	fs := cfg.UIFontSize
	if fs < 11 {
		fs = 12
	}
	if cfg.PaperFilter != "" {
		ts.PaperFilter = cfg.PaperFilter
	}

	// 若正在显示一次性定位闪烁且已过期，自动清除（绝不常驻蓝框）
	if ts.FlashAnnID != "" {
		if time.Now().After(ts.FlashUntil) {
			ts.FlashAnnID = ""
		} else {
			c.AnimationFrame()
		}
	}

	canvasBg := ui.Hex("#F2F4F7")
	if t.Dark {
		canvasBg = ui.Hex("#151618")
	}

	root := ui.Box(c.Key("pdf-stage-root")).Fill().Background(canvasBg)
	rootBounds := root.LayoutBounds()
	if rootBounds.W > 0 {
		ts.lastViewportW = rootBounds.W
		ts.lastViewportH = rootBounds.H
	} else {
		c.AnimationFrame()
	}

	root.Children(func() {
		if ts.DocErr != "" {
			ts.renderErrorCard(c, fs)
			return
		}
		if ts.Doc == nil || ts.PageCount() == 0 {
			ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("正在加载 PDF 文档…", "Loading PDF document…")).FontSize(fs + 1).TextColor(t.TextMuted)
			})
			return
		}

		// 滚动舞台（支持抓手平移、Ctrl+滚轮 / 触控板捏合缩放与双轴滚动）
		scroll := ui.ScrollBoth(c.Key("pdf-scroll-stage")).Fill().TrackScroll(&ts.Scroll)
		scroll.HandleInput(func(ev ui.InputEvent) bool {
			if (ev.Kind == ui.InputScroll && (ev.Mods&(ui.Cmd|ui.Ctrl)) != 0) || ev.Kind == ui.InputZoom {
				if ev.Kind == ui.InputZoom {
					if ev.Scale > 0 && ev.Scale != 1 {
						ts.SetZoom(ts.Zoom * ev.Scale)
					}
				} else {
					step := float32(0.1)
					if ev.DY > 0 {
						ts.SetZoom(ts.Zoom - step)
					} else if ev.DY < 0 {
						ts.SetZoom(ts.Zoom + step)
					}
				}
				return true
			}
			if ts.Tool != ToolPan {
				return false
			}
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button == 0 {
					ts.panDragging = true
					ts.panStartX, ts.panStartY = ev.X, ev.Y
					ts.panScrollX, ts.panScrollY = ts.Scroll.X, ts.Scroll.Y
					return true
				}
			case ui.InputPointerMove:
				if ts.panDragging {
					ts.Scroll.X = clampF(ts.panScrollX-(ev.X-ts.panStartX), 0, ts.Scroll.MaxX)
					ts.Scroll.Y = clampF(ts.panScrollY-(ev.Y-ts.panStartY), 0, ts.Scroll.MaxY)
					return true
				}
			case ui.InputPointerUp:
				if ts.panDragging {
					ts.panDragging = false
					return true
				}
			}
			return false
		})
		if ts.Tool == ToolPan {
			if ts.panDragging {
				scroll.Cursor(ui.CursorGrabbing)
			} else {
				scroll.Cursor(ui.CursorGrab)
			}
		}

		scroll.Children(func() {
			ts.renderPagesContainer(c, cfg, fs, rootBounds)
		})

		// 异步打开时等待页面高度就绪后再定位，超限则钳位至最后一页。
		if ts.PendingJumpPage >= 0 && len(ts.pageTops) > 0 && ts.lastViewportH > 0 {
			targetIdx := min(ts.PendingJumpPage, len(ts.pageTops)-1)
			ts.applyPageJump(targetIdx, ts.pendingJumpOffset)
			c.AnimationFrame()
		} else {
			ts.updateActivePageFromScroll()
		}

		// 悬浮主工具胶囊与次级属性条
		ts.renderFloatingToolbar(c, fs, cfg.GlassEffect, onSavePDF, cfg.OnCyclePaper)

		// 划选悬浮条与已有批注轻浮层
		if cfg.ShowAnnotations {
			ts.renderSelectionBar(c, fs, cfg.GlassEffect, ts.lastViewportW, ts.lastViewportH)
			ts.renderEditPopover(c, fs, cfg.GlassEffect, ts.lastViewportW, ts.lastViewportH)
		}
	})
}

func (ts *TabState) renderErrorCard(c *ui.Context, fs float32) {
	t := c.Theme()
	ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Padding(24).Children(func() {
		ui.Column(c).MaxWidth(480).Padding(20, 24).Gap(8).Radius(10).
			Background(t.Background).Border(1, t.Border).Children(func() {
			ui.Text(c, i18n.T("无法打开 PDF 文档", "Unable to Open PDF")).FontSize(fs + 3).Bold().TextColor(t.Danger)
			ui.Text(c, ts.DocErr).FontSize(fs).TextColor(t.TextMuted)
		})
	})
}

func (ts *TabState) renderPagesContainer(c *ui.Context, cfg RenderConfig, fs float32, rootBounds ui.Rect) {
	n := ts.PageCount()
	ts.pageTops = make([]float32, n)
	ts.pageHeights = make([]float32, n)
	if ts.pageRects == nil {
		ts.pageRects = make(map[string]ui.Rect, n)
	}
	colGap := float32(20)
	topPad := ts.topPadding()

	// 清理过期激光笔轨迹
	now := c.Now()
	if len(ts.Laser) > 0 {
		kept := ts.Laser[:0]
		for _, ls := range ts.Laser {
			if now.Sub(ls.UpdatedAt) < 1400*time.Millisecond {
				kept = append(kept, ls)
			}
		}
		ts.Laser = kept
		if len(ts.Laser) > 0 {
			c.AnimationFrame()
		}
	}

	viewH := max(float32(720), ts.lastViewportH)
	visTop := ts.Scroll.Y - viewH*0.35
	visBot := ts.Scroll.Y + viewH*1.35

	// 使用 MinWidth(lastViewportW) 而非 FillWidth()，确保在 ui.ScrollBoth 下页面始终居于视口中央
	ui.Column(c.Key("pdf-pages-col")).MinWidth(max(0, ts.lastViewportW)).Padding(topPad, 24, 56, 24).Gap(colGap).AlignItems(ui.Center).Children(func() {
		curY := topPad
		if ts.Layout == LayoutSpread {
			for i := 0; i < n; i += 2 {
				idxA := i
				idxB := i + 1
				estH := ts.estimatePageHeight(idxA)
				if idxB < n {
					estH = max(estH, ts.estimatePageHeight(idxB))
				}
				inWin := (curY+estH >= visTop && curY <= visBot) || absInt(idxA-ts.ActivePageIdx) <= 1 || absInt(idxB-ts.ActivePageIdx) <= 1
				var rowH float32
				ui.Row(c.Key(fmt.Sprintf("pdf-spread-%d", i))).Gap(colGap).AlignItems(ui.Start).Children(func() {
					hA := ts.renderSinglePage(c, cfg, fs, idxA, inWin, curY, rootBounds)
					ts.pageTops[idxA] = curY
					ts.pageHeights[idxA] = hA
					rowH = hA
					if idxB < n {
						hB := ts.renderSinglePage(c, cfg, fs, idxB, inWin, curY, rootBounds)
						ts.pageTops[idxB] = curY
						ts.pageHeights[idxB] = hB
						if hB > rowH {
							rowH = hB
						}
					}
				})
				curY += rowH + colGap
			}
		} else {
			for i := 0; i < n; i++ {
				estH := ts.estimatePageHeight(i)
				inWin := (curY+estH >= visTop && curY <= visBot) || absInt(i-ts.ActivePageIdx) <= 1
				ts.pageTops[i] = curY
				h := ts.renderSinglePage(c, cfg, fs, i, inWin, curY, rootBounds)
				ts.pageHeights[i] = h
				curY += h + colGap
			}
		}
	})
}

func (ts *TabState) estimatePageSize(pageIdx int) (float32, float32) {
	wPt, hPt := ts.PageSizeAt(pageIdx)
	const baseScale = float32(1.28)
	pageW := float32(math.Round(float64(wPt * baseScale * ts.Zoom)))
	pageH := float32(math.Round(float64(hPt * baseScale * ts.Zoom)))
	if pageW < 240 {
		pageW = 240
	}
	if pageH < 240 {
		pageH = 240
	}
	return pageW, pageH
}

func (ts *TabState) estimatePageHeight(pageIdx int) float32 {
	_, h := ts.estimatePageSize(pageIdx)
	return h
}

type readyPageTile struct {
	tx  int
	ty  int
	bmp *ui.Bitmap
}

func (ts *TabState) renderSinglePage(c *ui.Context, cfg RenderConfig, fs float32, pageIdx int, inWindow bool, pageTopY float32, rootBounds ui.Rect) float32 {
	t := c.Theme()
	op := ts.Annot.PageEdits[pageIdx]
	pageW, pageH := ts.estimatePageSize(pageIdx)

	shadowCol := ui.RGBA(15, 23, 42, 0.09)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.42)
	}

	if op.SourcePage >= 0 && ts.Doc != nil && inWindow {
		ts.PreloadPageTextAsync(pageIdx)
	}

	var pageBmp *ui.Bitmap
	var readyTiles []readyPageTile
	var tileCols, tileRows int
	zoomSettling := !ts.lastZoomAt.IsZero() && time.Since(ts.lastZoomAt) < 140*time.Millisecond
	if op.SourcePage >= 0 && ts.Doc != nil && inWindow && ts.lastScale > 0 && !zoomSettling {
		scale := ts.lastScale
		rawW := max(1, int(math.Round(float64(pageW*scale))))
		rawH := max(1, int(math.Round(float64(pageH*scale))))
		if _, hasRegion := ts.Doc.(pdfengine.RegionRenderer); hasRegion && (rawW > 2560 || rawH > 2560 || int64(rawW)*int64(rawH) > 4_000_000) {
			pageBmp = ts.Cache.FindAnyForPage(op.PageUID, op.Rotation, ts.PaperFilter)
			fullW, fullH := clampMaxDim(rawW, rawH, 6144)
			const tileTargetPx = 1024
			tileCols = max(1, (fullW+tileTargetPx-1)/tileTargetPx)
			tileRows = max(1, (fullH+tileTargetPx-1)/tileTargetPx)

			viewH := max(float32(720), ts.lastViewportH)
			vy0 := clamp01((ts.Scroll.Y - viewH*0.15 - pageTopY) / max(1, pageH))
			vy1 := clamp01((ts.Scroll.Y + viewH*1.15 - pageTopY) / max(1, pageH))
			vx0, vx1 := float32(0), float32(1)
			if pb, ok := ts.pageRects[op.PageUID]; ok && pb.W > 0 && ts.lastViewportW > 0 {
				x0 := clamp01((-pb.X - 64) / pb.W)
				x1 := clamp01((ts.lastViewportW - pb.X + 64) / pb.W)
				if x1 > x0 {
					vx0, vx1 = x0, x1
				}
			}

			for ty := 0; ty < tileRows; ty++ {
				ny0 := float32(ty) / float32(tileRows)
				ny1 := float32(ty+1) / float32(tileRows)
				if ny1 <= vy0 || ny0 >= vy1 {
					continue
				}
				for tx := 0; tx < tileCols; tx++ {
					nx0 := float32(tx) / float32(tileCols)
					nx1 := float32(tx+1) / float32(tileCols)
					if nx1 <= vx0 || nx0 >= vx1 {
						continue
					}
					visNorm := pdfannot.NormRect{X: nx0, Y: ny0, W: nx1 - nx0, H: ny1 - ny0}
					key := CacheKey{
						PageUID:  op.PageUID,
						Width:    fullW,
						Height:   fullH,
						Rot:      op.Rotation,
						Filter:   ts.PaperFilter,
						TileCols: tileCols,
						TileRows: tileRows,
						TileX:    tx,
						TileY:    ty,
					}
					srcPage, rot := op.SourcePage, op.Rotation
					if bmp, ok := ts.Cache.GetOrRequest(key, func() (*image.RGBA, error) {
						ts.mu.Lock()
						doc := ts.Doc
						closed := ts.closed
						ts.mu.Unlock()
						if closed || doc == nil {
							return nil, errors.New("pdf document closed")
						}
						reg, ok := doc.(pdfengine.RegionRenderer)
						if !ok {
							return nil, errors.New("pdf region renderer unavailable")
						}
						return reg.RenderPageRegion(srcPage, fullW, fullH, visNorm, rot)
					}); ok && bmp != nil {
						readyTiles = append(readyTiles, readyPageTile{tx: tx, ty: ty, bmp: bmp})
					}
				}
			}
		} else {
			reqW, reqH := clampPDFViewRenderSize(rawW, rawH)
			key := CacheKey{
				PageUID: op.PageUID,
				Width:   reqW,
				Height:  reqH,
				Rot:     op.Rotation,
				Filter:  ts.PaperFilter,
			}
			if bmp, ok := ts.Cache.GetOrRequest(key, func() (*image.RGBA, error) {
				ts.mu.Lock()
				doc := ts.Doc
				closed := ts.closed
				ts.mu.Unlock()
				if closed || doc == nil {
					return nil, errors.New("pdf document closed")
				}
				return doc.RenderPage(op.SourcePage, reqW, reqH, op.Rotation)
			}); ok {
				pageBmp = bmp
			} else {
				pageBmp = ts.Cache.FindAnyForPage(op.PageUID, op.Rotation, ts.PaperFilter)
			}
		}
	} else if op.SourcePage >= 0 && ts.Doc != nil && inWindow {
		pageBmp = ts.Cache.FindAnyForPage(op.PageUID, op.Rotation, ts.PaperFilter)
		if ts.lastScale <= 0 {
			c.AnimationFrame()
		}
	}

	paperRGBA, _, lineRGBA := PaperColors(ts.PaperFilter)
	paperCol := ui.RGBA(paperRGBA.R, paperRGBA.G, paperRGBA.B, 1)
	lineCol := ui.RGBA(lineRGBA.R, lineRGBA.G, lineRGBA.B, 1)

	pageWrap := ui.Box(c.Key("pdf-page-wrap-"+op.PageUID)).Size(pageW, pageH)
	if pb := pageWrap.LayoutBounds(); pb.W > 0 && rootBounds.W > 0 {
		ts.pageRects[op.PageUID] = ui.Rect{
			X: pb.X - rootBounds.X,
			Y: pb.Y - rootBounds.Y,
			W: pb.W,
			H: pb.H,
		}
	}

	pageWrap.Children(func() {
		pageBox := ui.Box(c.Key("pdf-page-"+op.PageUID)).Fill().Radius(4).
			Background(paperCol).Border(1, t.Border).Shadow(0, 4, 18, 0, shadowCol).Clip()

		switch ts.Tool {
		case ToolPan:
			if ts.panDragging {
				pageBox.Cursor(ui.CursorGrabbing)
			} else {
				pageBox.Cursor(ui.CursorGrab)
			}
		case ToolSelect, ToolMarkup:
			if op.SourcePage >= 0 {
				pageBox.Cursor(ui.CursorText)
			}
		case ToolPen, ToolArea, ToolShape, ToolPin, ToolText:
			pageBox.Cursor(ui.CursorCrosshair)
		case ToolEraser:
			pageBox.Cursor(ui.CursorCell)
		}

		// ToolPan 下不注册 pageBox.HandleInput，使按住拖拽直接透传给父级 scroll 平移画布
		if ts.Tool != ToolPan {
			ts.bindPageInput(pageBox, pageIdx, op, pageW, pageH, cfg.ShowAnnotations, cfg.ClickShowNote)
		}

		// Layer 1 + Layer 2 + Layer 3 绘制（单次 Draw 回调内纯 GPU 合批绘制）
		now := c.Now()
		darkPaper := ts.PaperFilter == pdfannot.PaperDarkPaper
		pageBox.Draw(func(p *ui.Painter, r ui.Rect) {
		if sc := p.Scale(); sc > 0 {
			ts.lastScale = sc
		}
		// Layer 1: 页面位图 或 插入笔记页纸张底纹
		if op.SourcePage < 0 {
			switch op.PaperBg {
			case "blank":
			case "grid":
				step := 24 * ts.Zoom
				for y := r.Y + 36*ts.Zoom; y < r.Y+r.H-24*ts.Zoom; y += step {
					p.Line(r.X+28*ts.Zoom, y, r.X+r.W-28*ts.Zoom, y, 1, lineCol)
				}
				for x := r.X + 28*ts.Zoom; x < r.X+r.W-24*ts.Zoom; x += step {
					p.Line(x, r.Y+36*ts.Zoom, x, r.Y+r.H-24*ts.Zoom, 1, lineCol)
				}
			default: // "lined"
				step := 26 * ts.Zoom
				for y := r.Y + 42*ts.Zoom; y < r.Y+r.H-28*ts.Zoom; y += step {
					p.Line(r.X+36*ts.Zoom, y, r.X+r.W-36*ts.Zoom, y, 1, lineCol)
				}
			}
			p.Text(r.X+36*ts.Zoom, r.Y+20*ts.Zoom, i18n.T("空白手写演算页（可用手写 P 或文字 T 直接记录）", "Scratchpad Note Page"), 11*ts.Zoom, t.TextMuted)
		} else if pageBmp != nil || len(readyTiles) > 0 {
			if pageBmp != nil {
				p.Image(pageBmp, r, ui.Contain)
			}
			for _, tl := range readyTiles {
				tileRect := ui.Rect{
					X: r.X + float32(tl.tx)/float32(tileCols)*r.W,
					Y: r.Y + float32(tl.ty)/float32(tileRows)*r.H,
					W: r.W / float32(tileCols),
					H: r.H / float32(tileRows),
				}
				p.Image(tl.bmp, tileRect, ui.FillBox)
			}
		} else {
			p.Text(r.X+24, r.Y+24, fmt.Sprintf("Page %d…", pageIdx+1), 12, t.TextMuted)
		}

		// 搜索命中黄色底色
		for _, h := range ts.CurrentSearchHits() {
			if h.PageIndex == op.SourcePage {
				for _, rc := range h.Rects {
					sr := normToRect(r, rc, op.Rotation)
					p.Fill(sr, ui.RGBA(250, 204, 21, 0.45), 2)
				}
			}
		}

		if !cfg.ShowAnnotations {
			return
		}

		// Layer 2: 文本标记与区域框选
		for _, it := range ts.Annot.Items {
			if it.PageUID != op.PageUID {
				continue
			}
			active := ts.ActiveAnnID == it.ID
			flashing := ts.FlashAnnID == it.ID && now.Before(ts.FlashUntil)
			accent := HighlightAccentColor(it.Color)

			switch it.Type {
			case pdfannot.AnnHighlight:
				rotNorm := pdfannot.NormalizeRotation(op.Rotation)
				verticalText := rotNorm%180 != 0
				for _, rc := range it.Rects {
					hr := normToRect(r, rc, op.Rotation)
					switch it.Style {
					case pdfannot.StyleUnderline:
						lw := float32(1.8)
						if active {
							lw = 2.5
						}
						if verticalText {
							p.Line(hr.X+hr.W, hr.Y, hr.X+hr.W, hr.Y+hr.H, lw, accent)
						} else {
							p.Line(hr.X, hr.Y+hr.H, hr.X+hr.W, hr.Y+hr.H, lw, accent)
						}
					case pdfannot.StyleStrike:
						lw := float32(1.6)
						if active {
							lw = 2.2
						}
						if verticalText {
							cx := hr.X + hr.W*0.5
							p.Line(cx, hr.Y, cx, hr.Y+hr.H, lw, accent)
						} else {
							cy := hr.Y + hr.H*0.54
							p.Line(hr.X, cy, hr.X+hr.W, cy, lw, accent)
						}
					case pdfannot.StyleWavy:
						if verticalText {
							drawWavyLineVert(p, hr.X+hr.W, hr.Y, hr.H, accent)
						} else {
							drawWavyLine(p, hr.X, hr.Y+hr.H, hr.W, accent)
						}
					default:
						p.Fill(hr, highlightFillColor(it.Color, darkPaper, active), 2)
					}
					if flashing {
						p.Stroke(ui.Rect{X: hr.X - 2, Y: hr.Y - 2, W: hr.W + 4, H: hr.H + 4}, t.Accent.Alpha(0.85), 3, 2)
					}
				}
				if strings.TrimSpace(it.Body) != "" && len(it.Rects) > 0 {
					lastRect := normToRect(r, it.Rects[len(it.Rects)-1], op.Rotation)
					badgeR := ui.Rect{X: min(r.X+r.W-10, lastRect.X+lastRect.W-3), Y: max(r.Y+2, lastRect.Y-4), W: 8, H: 8}
					p.Fill(badgeR, accent, 4)
					p.Stroke(badgeR, ui.Hex("#FFFFFF"), 4, 1.2)
				}
			case pdfannot.AnnArea:
				if it.Box != nil {
					ar := normToRect(r, *it.Box, op.Rotation)
					p.Fill(ar, highlightFillColor(it.Color, darkPaper, active).Alpha(0.22), 5)
					if active {
						p.Stroke(ar, accent, 5, 2)
					} else {
						p.StrokeDashed(ar, accent, 5, 1.8)
					}
					if strings.TrimSpace(it.Body) != "" {
						badgeR := ui.Rect{X: min(r.X+r.W-10, ar.X+ar.W-6), Y: max(r.Y+2, ar.Y-4), W: 8, H: 8}
						p.Fill(badgeR, accent, 4)
						p.Stroke(badgeR, ui.Hex("#FFFFFF"), 4, 1.2)
					}
					if flashing {
						p.Stroke(ui.Rect{X: ar.X - 3, Y: ar.Y - 3, W: ar.W + 6, H: ar.H + 6}, t.Accent.Alpha(0.85), 6, 2)
					}
				}
			}
		}

		// 正在划选的即时预览（无常驻蓝框）
		if ts.hoverSel != nil && ts.hoverSel.PageUID == op.PageUID {
			for _, rc := range ts.hoverSel.Rects {
				hr := normToRect(r, rc, op.Rotation)
				p.Fill(hr, t.Accent.Alpha(0.24), 2)
			}
		}
		if ts.PendingSel != nil && ts.PendingSel.PageUID == op.PageUID {
			for _, rc := range ts.PendingSel.Rects {
				hr := normToRect(r, rc, op.Rotation)
				p.Fill(hr, t.Accent.Alpha(0.26), 2)
			}
		}
		if ts.areaDraftBox != nil && ts.areaDraftPage == pageIdx {
			ar := normToRect(r, *ts.areaDraftBox, op.Rotation)
			p.Fill(ar, t.Accent.Alpha(0.14), 5)
			p.StrokeDashed(ar, t.Accent, 5, 1.8)
		}

		// Layer 3: 矢量手写笔迹与图形
		for _, it := range ts.Annot.Items {
			if it.PageUID != op.PageUID {
				continue
			}
			if it.Type == pdfannot.AnnInk {
				drawInkStroke(p, r, it, op.Rotation, darkPaper)
			} else if it.Type == pdfannot.AnnShape && it.ShapePts != nil {
				drawVectorShape(p, r, it, op.Rotation, darkPaper)
			}
		}
		if ts.inkDraft != nil && ts.inkDraftPage == pageIdx {
			if ts.inkDraft.Type == pdfannot.AnnInk {
				drawInkStroke(p, r, *ts.inkDraft, op.Rotation, darkPaper)
			} else if ts.inkDraft.Type == pdfannot.AnnShape {
				drawVectorShape(p, r, *ts.inkDraft, op.Rotation, darkPaper)
			}
		}
		for _, ls := range ts.Laser {
			if ls.PageUID == op.PageUID && len(ls.Points) >= 2 {
				age := float32(now.Sub(ls.UpdatedAt).Seconds() / 1.4)
				if age < 1 {
					col := ui.Hex("#FF3B30").Alpha(1 - age)
					pts := make([][2]float32, len(ls.Points))
					for i, pt := range ls.Points {
						vx, vy := normToVisualPt(pt.X, pt.Y, op.Rotation)
						pts[i] = [2]float32{r.X + vx*r.W, r.Y + vy*r.H}
					}
					p.StrokePolyline(pts, 3.8*(1-age*0.4), col)
				}
			}
		}
		})

		// Layer 4: 原地可编辑 FreeText 文本框 & 便签图钉（独立同级 PassThrough 叠层，不被 pageBox.HandleInput 截获点击）
		if cfg.ShowAnnotations {
			ui.Box(c.Key("pdf-layer4-"+op.PageUID)).Absolute().Fill().PassThrough().Children(func() {
				pinIdx := 0
				itemsSnap := append([]pdfannot.Annotation(nil), ts.Annot.Items...)
				for _, item := range itemsSnap {
					it := item
					if it.PageUID != op.PageUID {
						continue
					}
					switch it.Type {
					case pdfannot.AnnPin:
						pinIdx++
						if it.Pos == nil {
							continue
						}
						vx, vy := normToVisualPt(it.Pos[0], it.Pos[1], op.Rotation)
						px := vx*pageW - 11
						py := vy*pageH - 11
						accent := HighlightAccentColor(it.Color)
						pinBtn := ui.Button(c.Key("pdf-pin-"+it.ID), fmt.Sprintf("%d", pinIdx)).KeepFocus().
							Absolute().Left(px).Top(py).Size(22, 22).Padding(0).Radius(999).Center().
							FontSize(10).Bold().Background(accent).TextColor(ui.Hex("#FFFFFF")).Border(1.5, ui.Hex("#FFFFFF")).
							Tooltip(it.Body)
						if ts.Tool != ToolSelect {
							pinBtn.PassThrough()
						}
						if ts.FlashAnnID == it.ID {
							pinBtn.Shadow(0, 0, 12, 2, t.Accent)
						}
						if ts.Tool == ToolSelect && pinBtn.Clicked() {
							ts.OpenEditPopover(it.ID, op.PageUID, it.Pos[0], it.Pos[1])
						}

					case pdfannot.AnnFreeText:
						if it.Pos == nil {
							continue
						}
						vx, vy := normToVisualPt(it.Pos[0], it.Pos[1], op.Rotation)
						fx := vx * pageW
						fy := vy * pageH
						textCol := ui.Hex("#1F2329")
						if it.InkColor != "" {
							textCol = ui.Hex(it.InkColor)
						}
						if darkPaper && (strings.EqualFold(it.InkColor, "#1F2329") || it.InkColor == "") {
							textCol = ui.Hex("#E6EBF5")
						}
						fSize := it.FontSize
						if fSize < 10 {
							fSize = 14
						}
						scaledFont := fSize * ts.Zoom
						editing := ts.EditingFreeTextID == it.ID && ts.FreeTextEditor != nil

						ftPaperBg := paperCol.Alpha(0.96)
						ftBorder := ui.RGBA(148, 163, 184, 0.55)
						if darkPaper {
							ftBorder = t.Border
						}
						ftShadow := ui.RGBA(15, 23, 42, 0.12)

						ftBox := ui.Row(c.Key("pdf-ft-"+it.ID)).Absolute().Left(fx).Top(fy).
							Padding(4, 8).Gap(4).Radius(6).AlignItems(ui.Start)
						displayText := it.Text
						if editing && !ts.freeTextNeedFocus && ftBox.PressedOutside() {
							ts.CommitFreeText()
							editing = false
							displayText = ""
							for _, curItem := range ts.Annot.Items {
								if curItem.ID == it.ID {
									displayText = curItem.Text
									break
								}
							}
						}
						if editing && ts.FreeTextEditor != nil {
							ftBox.Background(ftPaperBg).Border(1.4, t.Accent).Shadow(0, 2, 10, 0, ftShadow)
						} else {
							editing = false
							if ts.Tool != ToolSelect {
								ftBox.PassThrough()
							} else {
								ftBox.Cursor(ui.CursorPointer)
								if ftBox.Hovered() {
									ftBox.Background(ftPaperBg).Border(1, ftBorder)
								}
								if ftBox.Clicked() {
									ts.StartFreeTextEdit(it.ID)
								}
							}
						}
						ftBox.Children(func() {
							if editing && ts.FreeTextEditor != nil {
								var ftTheme editor.Theme
								if darkPaper {
									ftTheme = *editor.DefaultTheme(t)
								} else {
									ftTheme = *editor.DefaultTheme(ui.LightTheme())
								}
								ftTheme.Background = transparentEditorBg
								ftTheme.ActiveLine = transparentEditorBg
								ftTheme.Text = textCol
								ftTheme.Cursor = t.Accent
								ftTheme.Selection = t.Accent.Alpha(0.24)
								ts.FreeTextEditor.Theme = &ftTheme
								ts.FreeTextEditor.Font = ui.Font{Size: scaledFont}
								ts.FreeTextEditor.LineHeight = 1.4
								ts.FreeTextEditor.SoftWrap = true
								ts.FreeTextEditor.FitContent = true
								ts.FreeTextEditor.NoScrollbars = true
								ts.FreeTextEditor.OnInput = func(ev ui.InputEvent) bool {
									if ev.Kind == ui.InputKeyDown {
										if ev.Key == ui.KeyEscape || (ev.Key == ui.KeyEnter && (ev.Mods&(ui.Cmd|ui.Ctrl)) != 0) {
											ts.CommitFreeText()
											return true
										}
									}
									return false
								}
								edEl := editor.View(c.Key("pdf-ft-ed-"+it.ID), ts.FreeTextEditor).
									MinWidth(160 * ts.Zoom).MaxWidth(340 * ts.Zoom).MinHeight(max(24, scaledFont*1.45)).
									FocusRingColor(ui.Transparent)
								if ts.freeTextNeedFocus {
									ts.freeTextNeedFocus = false
									edEl.Focus(ui.FocusOptions{PreventScroll: true})
								}
								delBtn := ui.Button(c.Key("pdf-ft-del-"+it.ID), "✕").KeepFocus().
									Size(18, 18).Padding(0).Radius(4).Center().FontSize(10).
									Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.Danger)
								if delBtn.Clicked() {
									ts.DeleteAnnotation(it.ID)
								}
							} else if displayText != "" {
								ui.Text(c, displayText).FontSize(scaledFont).TextColor(textCol).MaxWidth(340 * ts.Zoom)
							}
						})
					}
				}
			})
		}
	})

	return pageH
}

func (ts *TabState) bindPageInput(pageBox ui.Element, pageIdx int, op pdfannot.PageEditOp, pageW, pageH float32, showAnnotations, clickShowNote bool) {
	pageBox.HandleInput(func(ev ui.InputEvent) bool {
		vnx := clamp01(ev.X / max(1, pageW))
		vny := clamp01(ev.Y / max(1, pageH))
		nx, ny := visualToNormPt(vnx, vny, op.Rotation)

		switch ts.Tool {
		case ToolSelect, ToolMarkup:
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				// 先检查是否点击了已存在的文本标记或区域框选（仅当批注可见且允许点击弹出时响应）
				if showAnnotations && clickShowNote {
					if hitID := ts.hitTestMarkupOrArea(op.PageUID, nx, ny); hitID != "" && !ev.Repeat {
						ts.OpenEditPopover(hitID, op.PageUID, nx, ny)
						return true
					}
				}
				ts.CloseEditPopover()
				ts.PendingSel = nil
				if ts.EditingFreeTextID != "" {
					ts.CommitFreeText()
				}
				chars, _ := ts.GetCachedPageText(pageIdx)
				if len(chars) > 0 {
					if idx := nearestCharIndex(chars, nx, ny); idx >= 0 {
						ts.selDragPage = pageIdx
						ts.selStartIdx = idx
						ts.selStartX = ev.X
						ts.selStartY = ev.Y
						ts.selActive = true
						ts.hoverSel = nil
						return true
					}
				}
				if showAnnotations && !clickShowNote {
					if hitID := ts.hitTestMarkupOrArea(op.PageUID, nx, ny); hitID != "" {
						ts.ActiveAnnID = hitID
						return true
					}
				}

			case ui.InputPointerMove:
				if ts.selActive && ts.selDragPage == pageIdx {
					chars, _ := ts.GetCachedPageText(pageIdx)
					if idx := nearestCharIndex(chars, nx, ny); idx >= 0 {
						ts.hoverSel = buildSelection(op.PageUID, pageIdx, chars, ts.selStartIdx, idx)
					}
					return true
				}

			case ui.InputPointerUp:
				if ts.selActive && ts.selDragPage == pageIdx {
					ts.selActive = false
					ts.selDragPage = -1
					if !ev.Canceled {
						moved := absF(ev.X-ts.selStartX) >= 3 || absF(ev.Y-ts.selStartY) >= 3
						chars, _ := ts.GetCachedPageText(pageIdx)
						idx := nearestCharIndex(chars, nx, ny)
						if idx < 0 {
							idx = ts.selStartIdx
						}
						if moved || idx != ts.selStartIdx {
							sel := buildSelection(op.PageUID, pageIdx, chars, ts.selStartIdx, idx)
							if sel != nil && len(sel.Rects) > 0 && strings.TrimSpace(sel.Quote) != "" {
								if ts.Tool == ToolMarkup {
									ts.AddHighlight(op.PageUID, ts.MarkupColor, ts.MarkupStyle, sel.Quote, sel.Rects)
								} else {
									ts.PendingSel = sel
								}
							}
						} else if showAnnotations && !clickShowNote {
							if hitID := ts.hitTestMarkupOrArea(op.PageUID, nx, ny); hitID != "" {
								ts.ActiveAnnID = hitID
							}
						}
						ts.hoverSel = nil
					} else {
						ts.hoverSel = nil
					}
					return true
				}
			}

		case ToolPen:
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				now := time.Now()
				if ts.PenPreset == pdfannot.PenLaser {
					ts.Laser = append(ts.Laser, LaserStroke{
						PageUID:   op.PageUID,
						Points:    []pdfannot.InkPoint{{X: nx, Y: ny}},
						UpdatedAt: now,
					})
					ts.inkDraftPage = pageIdx
					return true
				}
				pt := pdfannot.InkPoint{X: nx, Y: ny, W: ts.InkWidth}
				ts.inkDraftPage = pageIdx
				ts.inkDraft = &pdfannot.Annotation{
					ID:        pdfannot.NewID("ink"),
					PageUID:   op.PageUID,
					Type:      pdfannot.AnnInk,
					PenPreset: ts.PenPreset,
					InkColor:  ts.InkColor,
					Width:     ts.InkWidth,
					Opacity:   ts.InkOpacity,
					Points:    []pdfannot.InkPoint{pt},
				}
				ts.lastInkPt = pt
				ts.lastInkPtTime = now
				return true

			case ui.InputPointerMove:
				if ts.inkDraftPage != pageIdx {
					return false
				}
				if ts.PenPreset == pdfannot.PenLaser && len(ts.Laser) > 0 {
					last := &ts.Laser[len(ts.Laser)-1]
					if last.PageUID == op.PageUID {
						last.Points = append(last.Points, pdfannot.InkPoint{X: nx, Y: ny})
						last.UpdatedAt = time.Now()
					}
					return true
				}
				if ts.inkDraft != nil {
					now := time.Now()
					dt := float32(max(1, now.Sub(ts.lastInkPtTime).Milliseconds()))
					dist := float32(math.Hypot(float64((nx-ts.lastInkPt.X)*760), float64((ny-ts.lastInkPt.Y)*1040)))
					vel := dist / dt
					w := ts.InkWidth
					if ev.Pressure > 0 && ev.Pressure != 0.5 {
						w = ts.InkWidth * (0.5 + ev.Pressure*1.1)
					} else {
						w = max(ts.InkWidth*0.45, min(ts.InkWidth*1.35, ts.InkWidth*(1.28-vel*0.28)))
					}
					pt := pdfannot.InkPoint{X: nx, Y: ny, W: w}
					ts.inkDraft.Points = append(ts.inkDraft.Points, pt)
					ts.lastInkPt = pt
					ts.lastInkPtTime = now
					return true
				}

			case ui.InputPointerUp:
				if ts.inkDraftPage == pageIdx {
					if !ev.Canceled && ts.inkDraft != nil && len(ts.inkDraft.Points) >= 2 {
						ts.AddInk(op.PageUID, ts.PenPreset, ts.InkColor, ts.InkWidth, ts.InkOpacity, ts.inkDraft.Points)
					}
					ts.inkDraft = nil
					ts.inkDraftPage = -1
					return true
				}
			}

		case ToolShape:
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				pts := [4]float32{nx, ny, nx, ny}
				ts.inkDraftPage = pageIdx
				ts.inkDraft = &pdfannot.Annotation{
					PageUID:   op.PageUID,
					Type:      pdfannot.AnnShape,
					ShapeKind: ts.ShapeKind,
					InkColor:  ts.InkColor,
					Width:     ts.InkWidth,
					ShapePts:  &pts,
				}
				return true
			case ui.InputPointerMove:
				if ts.inkDraft != nil && ts.inkDraftPage == pageIdx && ts.inkDraft.ShapePts != nil {
					ts.inkDraft.ShapePts[2] = nx
					ts.inkDraft.ShapePts[3] = ny
					return true
				}
			case ui.InputPointerUp:
				if ts.inkDraft != nil && ts.inkDraftPage == pageIdx && ts.inkDraft.ShapePts != nil {
					pts := *ts.inkDraft.ShapePts
					ts.inkDraft = nil
					ts.inkDraftPage = -1
					if !ev.Canceled && math.Hypot(float64((pts[2]-pts[0])*pageW), float64((pts[3]-pts[1])*pageH)) > 8 {
						ts.AddShape(op.PageUID, ts.ShapeKind, ts.InkColor, ts.InkWidth, pts)
					}
					return true
				}
			}

		case ToolArea:
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				ts.areaDraftPage = pageIdx
				ts.areaStartX, ts.areaStartY = nx, ny
				ts.areaDraftBox = &pdfannot.NormRect{X: nx, Y: ny, W: 0, H: 0}
				return true
			case ui.InputPointerMove:
				if ts.areaDraftBox != nil && ts.areaDraftPage == pageIdx {
					x := min(ts.areaStartX, nx)
					y := min(ts.areaStartY, ny)
					ts.areaDraftBox = &pdfannot.NormRect{X: x, Y: y, W: absF(nx - ts.areaStartX), H: absF(ny - ts.areaStartY)}
					return true
				}
			case ui.InputPointerUp:
				if ts.areaDraftBox != nil && ts.areaDraftPage == pageIdx {
					box := *ts.areaDraftBox
					ts.areaDraftBox = nil
					ts.areaDraftPage = -1
					if !ev.Canceled && box.W > 0.025 && box.H > 0.02 {
						added := ts.AddArea(op.PageUID, ts.MarkupColor, fmt.Sprintf("第 %d 页区域框选", pageIdx+1), box)
						if added != nil && ts.OnStartEditID != nil {
							ts.OnStartEditID(added.ID)
						}
					}
					return true
				}
			}

		case ToolEraser:
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button == 0 {
					ts.eraserSnapshot = false
					ts.eraserDirty = false
					ts.EraseAt(op.PageUID, nx, ny)
					return true
				}
			case ui.InputPointerMove:
				if ev.Button == 0 {
					ts.EraseAt(op.PageUID, nx, ny)
					return true
				}
			case ui.InputPointerUp:
				ts.CommitEraser()
				return true
			}

		case ToolText:
			if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
				return true
			}
			if ev.Kind == ui.InputPointerUp && ev.Button == 0 && !ev.Canceled {
				estBoxW := 180*ts.Zoom + 24
				maxVisX := max(8, pageW-estBoxW-8) / max(1, pageW)
				maxVisY := max(8, pageH-42*ts.Zoom-8) / max(1, pageH)
				clampedVX := clampF(vnx, 0.02, maxVisX)
				clampedVY := clampF(vny, 0.02, maxVisY)
				ftNX, ftNY := visualToNormPt(clampedVX, clampedVY, op.Rotation)
				ts.BeginFreeText(op.PageUID, clamp01(ftNX), clamp01(ftNY))
				return true
			}

		case ToolPin:
			if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
				return true
			}
			if ev.Kind == ui.InputPointerUp && ev.Button == 0 && !ev.Canceled {
				added := ts.AddPin(op.PageUID, ts.MarkupColor, fmt.Sprintf("第 %d 页便签", pageIdx+1), clampF(nx, 0.03, 0.96), clampF(ny, 0.03, 0.96))
				ts.Tool = ToolSelect
				if added != nil && ts.OnStartEditID != nil {
					ts.OnStartEditID(added.ID)
				}
				return true
			}
		}
		return false
	})
}

// HandleShortcuts 处理 PDF 画布单键工具切换、缩放、复制、删除、Ctrl+Z/Y 撤销重做及 Esc 退出；
// 当 blockPlainKeys 为 true（搜索框/批注框等输入控件聚焦）或正在原地编辑 FreeText 时自动屏蔽单键快捷键，确保输入中英文绝不误触。
func (ts *TabState) HandleShortcuts(c *ui.Context, blockPlainKeys bool) bool {
	if ts == nil {
		return false
	}
	if ts.EditingFreeTextID != "" {
		if c.Shortcut(0, ui.KeyEscape) {
			ts.CommitFreeText()
			return true
		}
		return false
	}
	if ts.PopNoteEditingID != "" {
		if c.Shortcut(0, ui.KeyEscape) {
			ts.CommitPopoverNoteEdit()
			return true
		}
		return false
	}
	if !blockPlainKeys && (c.Shortcut(ui.Cmd, ui.KeyZ) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyZ))) {
		return ts.Undo()
	}
	if !blockPlainKeys && (c.Shortcut(ui.Cmd, ui.KeyY) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyY))) {
		return ts.Redo()
	}
	if !blockPlainKeys && ts.PendingSel != nil && strings.TrimSpace(ts.PendingSel.Quote) != "" {
		if c.Shortcut(ui.Cmd, ui.KeyC) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyC)) {
			if ts.OnCopyText != nil {
				ts.OnCopyText(ts.PendingSel.Quote)
			} else {
				c.WriteClipboard(ts.PendingSel.Quote)
			}
			return true
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyEqual) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyEqual)) {
		ts.SetZoom(ts.Zoom + 0.1)
		return true
	}
	if c.Shortcut(ui.Cmd, ui.KeyMinus) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.KeyMinus)) {
		ts.SetZoom(ts.Zoom - 0.1)
		return true
	}
	if c.Shortcut(ui.Cmd, ui.Key0) || (ui.Cmd != ui.Ctrl && c.Shortcut(ui.Ctrl, ui.Key0)) {
		ts.SetZoom(1.0)
		return true
	}
	if blockPlainKeys {
		return false
	}
	if (c.Shortcut(0, ui.KeyDelete) || c.Shortcut(0, ui.KeyBackspace)) && ts.ActiveAnnID != "" {
		ts.DeleteAnnotation(ts.ActiveAnnID)
		return true
	}
	if c.Shortcut(0, ui.KeyEscape) {
		ts.PendingSel = nil
		ts.CloseEditPopover()
		ts.SubToolbarColorPicker.Reset()
		ts.subToolbarColorTarget = ""
		ts.resetDragState()
		ts.Tool = ToolSelect
		return true
	}
	keyTools := []struct {
		key  ui.Key
		tool Tool
	}{
		{ui.KeyV, ToolSelect},
		{ui.KeyH, ToolPan},
		{ui.KeyM, ToolMarkup},
		{ui.KeyP, ToolPen},
		{ui.KeyE, ToolEraser},
		{ui.KeyA, ToolArea},
		{ui.KeyT, ToolText},
		{ui.KeyS, ToolShape},
		{ui.KeyN, ToolPin},
	}
	for _, kt := range keyTools {
		if c.Shortcut(0, kt.key) {
			ts.resetDragState()
			if ts.Tool != kt.tool {
				ts.SubToolbarColorPicker.Reset()
				ts.subToolbarColorTarget = ""
			}
			ts.Tool = kt.tool
			ts.PendingSel = nil
			ts.CloseEditPopover()
			return true
		}
	}
	return false
}

func (ts *TabState) hitTestMarkupOrArea(pageUID string, nx, ny float32) string {
	for i := len(ts.Annot.Items) - 1; i >= 0; i-- {
		it := ts.Annot.Items[i]
		if it.PageUID != pageUID {
			continue
		}
		switch it.Type {
		case pdfannot.AnnHighlight:
			for _, rc := range it.Rects {
				if nx >= rc.X && nx <= rc.X+rc.W && ny >= rc.Y && ny <= rc.Y+rc.H {
					return it.ID
				}
			}
		case pdfannot.AnnArea:
			if it.Box != nil && nx >= it.Box.X && nx <= it.Box.X+it.Box.W && ny >= it.Box.Y && ny <= it.Box.Y+it.Box.H {
				return it.ID
			}
		}
	}
	return ""
}

func (ts *TabState) updateActivePageFromScroll() {
	if ts == nil || len(ts.pageTops) == 0 || ts.Scroll.Scrolling() {
		return
	}
	midY := ts.Scroll.Y + max(float32(120), ts.lastViewportH)*0.35
	bestIdx := 0
	bestDist := float32(math.MaxFloat32)
	for i, top := range ts.pageTops {
		h := float32(800)
		if i < len(ts.pageHeights) && ts.pageHeights[i] > 0 {
			h = ts.pageHeights[i]
		}
		if midY >= top-10 && midY <= top+h+10 {
			if ts.Layout == LayoutSpread && ts.ActivePageIdx == i+1 && i+1 < len(ts.pageTops) && ts.pageTops[i+1] == top {
				return
			}
			ts.ActivePageIdx = i
			return
		}
		center := top + h*0.5
		d := absF(center - midY)
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	ts.ActivePageIdx = bestIdx
}

func nearestCharIndex(chars []pdfengine.TextChar, nx, ny float32) int {
	best := -1
	bestD := float32(math.MaxFloat32)
	const maxHitDist = float32(0.065)
	for i, ch := range chars {
		if ch.Rune == '\n' {
			continue
		}
		cx := ch.Rect.X + ch.Rect.W*0.5
		cy := ch.Rect.Y + ch.Rect.H*0.5
		// 纵向权重更大以贴合自然按行划选习惯
		d := absF(cx-nx) + absF(cy-ny)*3.2
		if d < bestD {
			bestD = d
			best = i
		}
	}
	if bestD > maxHitDist {
		return -1
	}
	return best
}

func clampMaxDim(w, h, maxDim int) (int, int) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if w > maxDim {
		h = max(1, int(int64(h)*int64(maxDim)/int64(w)))
		w = maxDim
	}
	if h > maxDim {
		w = max(1, int(int64(w)*int64(maxDim)/int64(h)))
		h = maxDim
	}
	return w, h
}

func clampPDFViewRenderSize(w, h int) (int, int) {
	const (
		maxDim    = 2560
		maxPixels = 4_000_000
	)
	w, h = clampMaxDim(w, h, maxDim)
	if px := int64(w) * int64(h); px > maxPixels {
		sc := math.Sqrt(float64(maxPixels) / float64(px))
		w = max(1, int(float64(w)*sc))
		h = max(1, int(float64(h)*sc))
	}
	return w, h
}

func buildSelection(pageUID string, pageIdx int, chars []pdfengine.TextChar, a, b int) *PendingSelection {
	if a > b {
		a, b = b, a
	}
	if a < 0 || b >= len(chars) {
		return nil
	}
	var sb strings.Builder
	raw := make([]pdfannot.RawCharRect, 0, b-a+1)
	for i := a; i <= b; i++ {
		ch := chars[i]
		if ch.Rune == '\n' {
			sb.WriteByte(' ')
			continue
		}
		if ch.Rune != 0 {
			sb.WriteRune(ch.Rune)
		}
		raw = append(raw, pdfannot.RawCharRect{
			X:        ch.Rect.X,
			Y:        ch.Rect.Y,
			W:        ch.Rect.W,
			H:        ch.Rect.H,
			IsSubSup: ch.IsSubSup,
		})
	}
	rects := pdfannot.MergeLineRects(raw)
	anchorX, anchorY := float32(0.5), float32(0.5)
	if len(rects) > 0 {
		anchorX = rects[0].X + rects[0].W*0.5
		anchorY = rects[0].Y
	}
	return &PendingSelection{
		PageUID:     pageUID,
		PageIdx:     pageIdx,
		Quote:       strings.TrimSpace(sb.String()),
		Rects:       rects,
		AnchorNormX: anchorX,
		AnchorNormY: anchorY,
	}
}

func normToVisualPt(x, y float32, rot int) (float32, float32) {
	switch pdfannot.NormalizeRotation(rot) {
	case 90:
		return 1 - y, x
	case 180:
		return 1 - x, 1 - y
	case 270:
		return y, 1 - x
	default:
		return x, y
	}
}

func visualToNormPt(vx, vy float32, rot int) (float32, float32) {
	switch pdfannot.NormalizeRotation(rot) {
	case 90:
		return vy, 1 - vx
	case 180:
		return 1 - vx, 1 - vy
	case 270:
		return 1 - vy, vx
	default:
		return vx, vy
	}
}

func normToRect(pageRect ui.Rect, nr pdfannot.NormRect, rot int) ui.Rect {
	vx0, vy0 := normToVisualPt(nr.X, nr.Y, rot)
	vx1, vy1 := normToVisualPt(nr.X+nr.W, nr.Y+nr.H, rot)
	x0, x1 := min(vx0, vx1), max(vx0, vx1)
	y0, y1 := min(vy0, vy1), max(vy0, vy1)
	return ui.Rect{
		X: pageRect.X + x0*pageRect.W,
		Y: pageRect.Y + y0*pageRect.H,
		W: (x1 - x0) * pageRect.W,
		H: (y1 - y0) * pageRect.H,
	}
}

func drawWavyLine(p *ui.Painter, x, y, w float32, c ui.Color) {
	if w <= 2 {
		return
	}
	var path ui.Path
	path.MoveTo(x, y)
	step := float32(4)
	up := true
	for cur := x; cur < x+w; cur += step {
		nx := min(x+w, cur+step)
		cy := y + 2
		if up {
			cy = y - 2
		}
		path.QuadTo((cur+nx)*0.5, cy, nx, y)
		up = !up
	}
	p.StrokePath(&path, 1.5, c)
}

func drawWavyLineVert(p *ui.Painter, x, y, h float32, c ui.Color) {
	if h <= 2 {
		return
	}
	var path ui.Path
	path.MoveTo(x, y)
	step := float32(4)
	right := true
	for cur := y; cur < y+h; cur += step {
		ny := min(y+h, cur+step)
		cx := x - 2
		if right {
			cx = x + 2
		}
		path.QuadTo(cx, (cur+ny)*0.5, x, ny)
		right = !right
	}
	p.StrokePath(&path, 1.5, c)
}

func drawInkStroke(p *ui.Painter, r ui.Rect, it pdfannot.Annotation, rot int, darkPaper bool) {
	if len(it.Points) < 2 {
		return
	}
	col := ui.Hex("#E5484D")
	if it.InkColor != "" {
		col = ui.Hex(it.InkColor)
	}
	if darkPaper && (strings.EqualFold(it.InkColor, "#1F2329") || it.InkColor == "") {
		col = ui.Hex("#E6EBF5")
	}
	alpha := it.Opacity
	if alpha <= 0 {
		alpha = 0.92
	}
	if it.PenPreset == pdfannot.PenHighlighter {
		alpha = min(alpha, 0.42)
	}
	col = col.Alpha(alpha)

	scaleW := r.W / 760.0
	var path ui.Path
	path.Cap(ui.RoundCap).Join(ui.RoundJoin)
	vx0, vy0 := normToVisualPt(it.Points[0].X, it.Points[0].Y, rot)
	path.MoveTo(r.X+vx0*r.W, r.Y+vy0*r.H)
	for i := 1; i < len(it.Points)-1; i++ {
		mx := (it.Points[i].X + it.Points[i+1].X) * 0.5
		my := (it.Points[i].Y + it.Points[i+1].Y) * 0.5
		cx, cy := normToVisualPt(it.Points[i].X, it.Points[i].Y, rot)
		vmx, vmy := normToVisualPt(mx, my, rot)
		path.QuadTo(r.X+cx*r.W, r.Y+cy*r.H, r.X+vmx*r.W, r.Y+vmy*r.H)
	}
	last := it.Points[len(it.Points)-1]
	vlx, vly := normToVisualPt(last.X, last.Y, rot)
	path.LineTo(r.X+vlx*r.W, r.Y+vly*r.H)
	baseW := it.Width
	if baseW <= 0 {
		baseW = 3
	}
	if it.PenPreset == pdfannot.PenFountain {
		var wSum float32
		var wCnt int
		for _, pt := range it.Points {
			if pt.W > 0 {
				wSum += pt.W
				wCnt++
			}
		}
		if wCnt > 0 {
			baseW = wSum / float32(wCnt)
		}
	} else if it.PenPreset == pdfannot.PenHighlighter {
		baseW = max(12, baseW*3.4)
	}
	p.StrokePath(&path, baseW*scaleW, col)
}

func drawVectorShape(p *ui.Painter, r ui.Rect, it pdfannot.Annotation, rot int, darkPaper bool) {
	if it.ShapePts == nil {
		return
	}
	col := ui.Hex("#3B82F6")
	if it.InkColor != "" {
		col = ui.Hex(it.InkColor)
	}
	if darkPaper && (strings.EqualFold(it.InkColor, "#1F2329") || it.InkColor == "") {
		col = ui.Hex("#E6EBF5")
	}
	w := it.Width
	if w <= 0 {
		w = 2.5
	}
	scaleW := w * (r.W / 760.0)
	vx1, vy1 := normToVisualPt(it.ShapePts[0], it.ShapePts[1], rot)
	vx2, vy2 := normToVisualPt(it.ShapePts[2], it.ShapePts[3], rot)
	x1 := r.X + vx1*r.W
	y1 := r.Y + vy1*r.H
	x2 := r.X + vx2*r.W
	y2 := r.Y + vy2*r.H

	switch it.ShapeKind {
	case pdfannot.ShapeRect:
		rc := ui.Rect{X: min(x1, x2), Y: min(y1, y2), W: absF(x2 - x1), H: absF(y2 - y1)}
		p.Stroke(rc, col, 3, scaleW)
	case pdfannot.ShapeEllipse:
		cx, cy := (x1+x2)*0.5, (y1+y2)*0.5
		rx, ry := absF(x2-x1)*0.5, absF(y2-y1)*0.5
		const segs = 28
		pts := make([][2]float32, segs+1)
		for i := 0; i <= segs; i++ {
			ang := float64(i) * 2 * math.Pi / segs
			pts[i] = [2]float32{cx + rx*float32(math.Cos(ang)), cy + ry*float32(math.Sin(ang))}
		}
		p.StrokePolyline(pts, scaleW, col)
	default: // arrow
		p.Line(x1, y1, x2, y2, scaleW, col)
		ang := math.Atan2(float64(y2-y1), float64(x2-x1))
		head := float64(12 * (r.W / 760.0))
		ax := x2 - float32(head*math.Cos(ang-math.Pi/6))
		ay := y2 - float32(head*math.Sin(ang-math.Pi/6))
		bx := x2 - float32(head*math.Cos(ang+math.Pi/6))
		by := y2 - float32(head*math.Sin(ang+math.Pi/6))
		p.Line(x2, y2, ax, ay, scaleW, col)
		p.Line(x2, y2, bx, by, scaleW, col)
	}
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// RenderThumbnailImage 同步或从缓存获取指定页缩略图图像源（不阻塞 UI 线程）。
func (ts *TabState) RenderThumbnailImage(pageIdx int) ui.ImageSource {
	if ts == nil || ts.Doc == nil || pageIdx < 0 || pageIdx >= len(ts.Annot.PageEdits) {
		return nil
	}
	op := ts.Annot.PageEdits[pageIdx]
	if op.SourcePage < 0 {
		return nil
	}
	w, h := 148, 204
	if pdfannot.NormalizeRotation(op.Rotation)%180 != 0 {
		w, h = 204, 148
	}
	key := CacheKey{
		PageUID: op.PageUID,
		Width:   w,
		Height:  h,
		Rot:     op.Rotation,
		Filter:  ts.PaperFilter,
		Thumb:   true,
	}
	cache := ts.ThumbCache
	if cache == nil {
		cache = ts.Cache
	}
	if bmp, ok := cache.GetOrRequest(key, func() (*image.RGBA, error) {
		ts.mu.Lock()
		doc := ts.Doc
		closed := ts.closed
		ts.mu.Unlock()
		if closed || doc == nil {
			return nil, errors.New("pdf document closed")
		}
		return doc.RenderPage(op.SourcePage, w, h, op.Rotation)
	}); ok {
		return bmp
	}
	return nil
}

// PlaceholderThumbnail 返回插入空白笔记页的缩略图占位图像源。
func PlaceholderThumbnail() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 74, 102))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{252, 252, 253, 255}}, image.Point{}, draw.Src)
	return img
}
