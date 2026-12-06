package sidebar

import (
	"fmt"
	"math"
	"strings"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/egoist/mygo/ui"
)

func (s *State) renderPDFOutline(c *ui.Context, p Props, fs float32) {
	t := c.Theme()
	if s.pdfOutlineSub != "thumbs" {
		s.pdfOutlineSub = "toc"
	}

	ui.Column(c).Fill().Children(func() {
		// 紧凑二级切换：目录大纲 | 页面缩略图
		hdrBorder := t.Border.Alpha(0.7)
		if p.GlassMode {
			hdrBorder = liquidglass.HairlineBorder(t.Dark)
		}
		ui.Box(c).FillWidth().Padding(8, 10, 6, 10).BorderWidth(0, 0, 1, 0).BorderColor(hdrBorder).Children(func() {
			trackBg := t.Border.Alpha(0.35)
			if p.GlassMode {
				trackBg = liquidglass.FillSubtle(t.Dark)
			} else if t.Dark {
				trackBg = t.Background.Alpha(0.55)
			}
			ui.Row(c.Key("pdf-sb-sub")).FillWidth().Padding(2).Gap(2).Radius(6).Background(trackBg).Children(func() {
				renderSub := func(id, lbl string) {
					active := s.pdfOutlineSub == id
					b := ui.Button(c.Key("pdf-sb-sub-"+id), lbl).KeepFocus().Grow(1).
						FontSize(fs - 0.8).Padding(3, 6).Radius(5).Border(0, ui.Transparent).
						Background(ui.Transparent).TextColor(t.TextMuted)
					if active {
						if p.GlassMode {
							liquidglass.ApplyActivePill(b, t.Dark, 5).TextColor(t.Text).Bold()
						} else {
							b.Background(t.Background).TextColor(t.Text).Bold()
						}
					}
					if b.Clicked() {
						s.pdfOutlineSub = id
					}
				}
				renderSub("toc", i18n.T("目录大纲", "Outline"))
				renderSub("thumbs", i18n.T("页面缩略图", "Thumbnails"))
			})
		})

		if s.pdfOutlineSub == "toc" {
			if len(p.PDFBookmarks) == 0 {
				ui.Column(c).Grow(1).FillWidth().Padding(16).Gap(6).Children(func() {
					ui.Text(c, i18n.T("无内嵌书签目录", "No Embedded Bookmarks")).FontSize(fs).Bold().TextColor(t.TextMuted)
					ui.Text(c, i18n.T("可切换至「页面缩略图」快速浏览或旋转、插入笔记页", "Switch to Thumbnails to navigate, rotate, or insert note pages")).FontSize(fs - 1).TextColor(t.TextMuted)
				})
				return
			}
			ui.Scroll(c.Key("pdf-toc-scroll")).Grow(1).FillWidth().Padding(6, 8).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for i, bm := range p.PDFBookmarks {
						item := bm
						logicalPage := item.PageIndex
						if p.OnPDFMapSourcePage != nil {
							logicalPage = p.OnPDFMapSourcePage(item.PageIndex)
						}
						indent := float32(min(4, item.Level) * 12)
						active := logicalPage == p.PDFCurrentPage
						row := ui.Row(c.Key(fmt.Sprintf("pdf-bm-%d", i))).FillWidth().Padding(5, 8, 5, 8+indent).
							Gap(6).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
						if active {
							row.Background(t.Accent.Alpha(0.13))
						} else if row.Hovered() {
							row.Background(t.Border.Alpha(0.28))
						}
						row.Children(func() {
							lbl := ui.Text(c, item.Title).FontSize(fs - 0.4).SingleLine().Grow(1).MinWidth(0)
							if active {
								lbl.Bold().TextColor(t.Accent)
							} else {
								lbl.TextColor(t.Text)
							}
							ui.Text(c, fmt.Sprintf("p.%d", logicalPage+1)).FontSize(fs - 1.5).TextColor(t.TextMuted).Shrink(0)
						})
						if row.Clicked() && p.OnPDFJumpPage != nil {
							p.OnPDFJumpPage(logicalPage)
						}
					}
				})
			})
			return
		}

		// 页面缩略图视图（仅渲染当前视口邻近缩略图，防止超大 PDF 塞爆 64 槽缓存队列）
		thumbsScroll := ui.Scroll(c.Key("pdf-thumbs-scroll")).TrackScroll(&s.pdfThumbsScroll).Grow(1).FillWidth().Padding(10, 12)
		scrollBounds := thumbsScroll.LayoutBounds()
		viewH := max(float32(480), scrollBounds.H)
		visTop := s.pdfThumbsScroll.Y - viewH*0.5
		visBot := s.pdfThumbsScroll.Y + viewH*1.5
		availCardW := float32(186)
		if scrollBounds.W > 60 {
			availCardW = min(float32(186), scrollBounds.W-24)
		}
		previewW := max(float32(96), availCardW-16)

		thumbsScroll.Children(func() {
			ui.Column(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				var curY float32
				var topSpacer, botSpacer float32
				renderedAny := false
				for _, item := range p.PDFThumbs {
					th := item
					previewH := float32(math.Round(float64(previewW * 226.0 / 170.0)))
					if th.Rotation%180 != 0 {
						previewH = float32(math.Round(float64(previewW * 128.0 / 170.0)))
					}
					estRowH := previewH + 44
					inRange := curY+estRowH >= visTop && curY <= visBot
					curY += estRowH
					if !inRange {
						if !renderedAny {
							topSpacer += estRowH
						} else {
							botSpacer += estRowH
						}
						continue
					}
					if !renderedAny && topSpacer > 0 {
						ui.Box(c).FillWidth().Height(topSpacer)
					}
					renderedAny = true

					active := th.PageIndex == p.PDFCurrentPage
					cardBg := t.Background
					if p.GlassMode {
						cardBg = liquidglass.FillSubtle(t.Dark)
					}
					card := ui.Column(c.Key(fmt.Sprintf("pdf-th-%d", th.PageIndex))).FillWidth().MaxWidth(availCardW).
						Padding(7).Gap(5).Radius(8).Background(cardBg).Cursor(ui.CursorPointer)
					if active {
						card.Border(1.6, t.Accent)
					} else if card.Hovered() {
						card.Border(1, t.Border)
					} else {
						card.Border(1, t.Border.Alpha(0.75))
					}

					cardHovered := card.Hovered()
					card.Children(func() {
						thumbPaper := ui.Hex("#FFFFFF")
						if p.PDFPaperDark {
							thumbPaper = ui.Hex("#1E2025")
						}
						var thumbSrc ui.ImageSource
						if !th.IsNotePage && p.OnRenderPDFThumb != nil {
							thumbSrc = p.OnRenderPDFThumb(th.PageIndex)
						} else {
							thumbSrc = th.Thumb
						}
						pv := ui.Box(c).FillWidth().Height(previewH).Radius(4).Background(thumbPaper).
							Border(1, t.Border.Alpha(0.8)).Clip()
						pv.Children(func() {
							if thumbSrc != nil {
								ui.Image(c, thumbSrc).Fill().Fit(ui.Contain)
							} else if th.IsNotePage {
								ui.Column(c).Fill().Padding(12).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
									ui.Text(c, i18n.T("✏️ 手写笔记页", "✏️ Note Page")).FontSize(fs - 0.5).TextColor(t.TextMuted)
								})
							} else {
								ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
									ui.Text(c, fmt.Sprintf("P.%d", th.PageNum)).FontSize(fs).TextColor(t.TextMuted)
								})
							}

							if cardHovered || active {
								barBg := t.Background.Alpha(0.92)
								barBorder := t.Border
								if p.GlassMode {
									barBg = liquidglass.FillStrong(t.Dark)
									barBorder = liquidglass.HairlineBorder(t.Dark)
								}
								ui.Row(c).Absolute().Top(4).Right(4).Padding(2).Gap(2).Radius(6).
									Background(barBg).Border(1, barBorder).Children(func() {
									rotBtn := ui.Button(c.Key(fmt.Sprintf("pdf-th-rot-%d", th.PageIndex)), "").KeepFocus().
										Label(i18n.T("旋转 90°", "Rotate 90°")).Size(20, 20).Padding(0).Radius(4).Center().
										Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
									rotBtn.Children(func() { ui.Icon(c, icons.PDFRotate).FontSize(fs - 1) })
									if rotBtn.Clicked() && p.OnPDFRotatePage != nil {
										p.OnPDFRotatePage(th.PageIndex)
									}

									insBtn := ui.Button(c.Key(fmt.Sprintf("pdf-th-ins-%d", th.PageIndex)), "").KeepFocus().
										Label(i18n.T("在此页后插入空白笔记页", "Insert Note Page After")).Size(20, 20).Padding(0).Radius(4).Center().
										Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
									insBtn.Children(func() { ui.Icon(c, icons.Plus).FontSize(fs - 1) })
									if insBtn.Clicked() && p.OnPDFInsertNotePage != nil {
										p.OnPDFInsertNotePage(th.PageIndex)
									}

									if th.IsNotePage {
										delBtn := ui.Button(c.Key(fmt.Sprintf("pdf-th-del-%d", th.PageIndex)), "").KeepFocus().
											Label(i18n.T("删除笔记页", "Delete Note Page")).Size(20, 20).Padding(0).Radius(4).Center().
											Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.Danger)
										delBtn.Children(func() { ui.Icon(c, icons.Trash).FontSize(fs - 1) })
										if delBtn.Clicked() && p.OnPDFDeletePage != nil {
											p.OnPDFDeletePage(th.PageIndex)
										}
									}
								})
							}
						})

						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c, i18n.Tf("第 %d 页", "Page %d", th.PageNum)).FontSize(fs - 0.8).TextColor(t.TextMuted)
							ui.Spacer(c)
							if th.AnnCount > 0 {
								ui.Text(c, i18n.Tf("%d 批注", "%d", th.AnnCount)).FontSize(fs - 1.5).
									Padding(1, 5).Radius(999).Background(t.Accent.Alpha(0.14)).TextColor(t.Accent).Bold()
							}
						})
					})
					if card.Clicked() && p.OnPDFJumpPage != nil {
						p.OnPDFJumpPage(th.PageIndex)
					}
				}
				if botSpacer > 0 {
					ui.Box(c).FillWidth().Height(botSpacer)
				}
			})
		})
	})
}

func (s *State) renderPDFDockedSearch(c *ui.Context, p Props, fs float32) {
	t := c.Theme()
	q := p.PDFSearchQuery
	ui.Column(c).Fill().Children(func() {
		hdrBorder := t.Border.Alpha(0.75)
		if p.GlassMode {
			hdrBorder = liquidglass.HairlineBorder(t.Dark)
		}
		ui.Column(c).FillWidth().Padding(8, 10, 6, 10).Gap(6).
			BorderWidth(0, 0, 1, 0).BorderColor(hdrBorder).Children(func() {
			in := ui.TextInput(c.Key("pdf-sb-search-in"), &q).
				Placeholder(i18n.T("搜索当前 PDF 正文…", "Search in current PDF…")).
				FontSize(fs - 0.5).Padding(4, 8).Radius(7).FillWidth()
			if p.GlassMode {
				liquidglass.ApplyGlassInput(in, t.Dark, 7)
			}
			if s.pdfSearchNeedFocus {
				s.pdfSearchNeedFocus = false
				in.Focus(ui.FocusOptions{PreventScroll: true})
			}
			if in.Changed() && p.OnPDFSearchChange != nil {
				p.OnPDFSearchChange(q)
			}
			if len(p.PDFSearchHits) > 0 {
				ui.Text(c, i18n.Tf("共命中 %d 处", "%d matches", len(p.PDFSearchHits))).FontSize(fs - 1.5).TextColor(t.TextMuted)
			}
		})

		if strings.TrimSpace(q) == "" {
			ui.Column(c).Grow(1).FillWidth().Padding(16).Children(func() {
				ui.Text(c, i18n.T("输入关键词检索当前 PDF 正文并高亮定位", "Type keywords to search and highlight inside PDF")).FontSize(fs - 0.5).TextColor(t.TextMuted)
			})
			return
		}
		if len(p.PDFSearchHits) == 0 {
			ui.Column(c).Grow(1).FillWidth().Padding(16).Children(func() {
				ui.Text(c, i18n.T("未在 PDF 中找到匹配内容", "No matches found in PDF")).FontSize(fs - 0.5).TextColor(t.TextMuted)
			})
			return
		}

		ui.Scroll(c.Key("pdf-sb-search-scroll")).Grow(1).FillWidth().Padding(6, 8).Children(func() {
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				for i, hit := range p.PDFSearchHits {
					h := hit
					hitBg := t.Background
					hitBorder := t.Border.Alpha(0.8)
					if p.GlassMode {
						hitBg = liquidglass.FillSubtle(t.Dark)
						hitBorder = liquidglass.HairlineBorder(t.Dark)
					}
					card := ui.Column(c.Key(fmt.Sprintf("pdf-hit-%d", i))).FillWidth().
						Padding(7, 9).Gap(3).Radius(8).Background(hitBg).
						Border(1, hitBorder).Cursor(ui.CursorPointer)
					if card.Hovered() {
						card.Border(1, t.Accent.Alpha(0.6))
					}
					card.Children(func() {
						logicalPage := h.PageIndex
						if p.OnPDFMapSourcePage != nil {
							logicalPage = p.OnPDFMapSourcePage(h.PageIndex)
						}
						ui.Text(c, fmt.Sprintf("p.%d", logicalPage+1)).FontSize(fs - 1.5).Bold().TextColor(t.Accent)
						ui.Text(c, "…"+h.Snippet+"…").FontSize(fs - 0.8).TextColor(t.TextMuted).SingleLine()
					})
					if card.Clicked() && p.OnPDFJumpSearchHit != nil {
						p.OnPDFJumpSearchHit(h)
					}
				}
			})
		})
	})
}
