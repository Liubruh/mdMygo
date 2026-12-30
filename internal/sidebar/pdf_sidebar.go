package sidebar

import (
	"fmt"
	"math"

	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/egoist/mygo/ui"
)

type pdfSubPillMatchKey struct{}

func (s *State) renderPDFOutline(c *ui.Context, p Props, fs float32) {
	t := c.Theme()
	ts := fonts.UITypeScale(fs)
	if s.pdfOutlineSub != "thumbs" {
		s.pdfOutlineSub = "toc"
	}

	ui.Column(c).Fill().Children(func() {
		// 紧凑二级切换：目录大纲 | 页面缩略图（Bencho 图标胶囊栏）
		hdrBorder := t.Border.Alpha(0.7)
		trackBorder := t.Border.Alpha(0.65)
		if p.GlassMode {
			hdrBorder = liquidglass.HairlineBorder(t.Dark)
			trackBorder = liquidglass.HairlineBorder(t.Dark)
		}
		activePillShadow := ui.RGBA(15, 23, 42, 0.08)
		if t.Dark {
			activePillShadow = ui.RGBA(0, 0, 0, 0.35)
		}
		ui.Box(c).FillWidth().Padding(8, 10, 6, 10).BorderWidth(0, 0, 1, 0).BorderColor(hdrBorder).Children(func() {
			trackBg := t.Border.Alpha(0.35)
			if p.GlassMode {
				trackBg = liquidglass.FillSubtle(t.Dark)
			} else if t.Dark {
				trackBg = t.Background.Alpha(0.55)
			}
			subs := []struct {
				id  string
				lbl string
				ic  *ui.SVG
			}{
				{"toc", i18n.T("目录大纲", "Outline"), icons.BenchoBookmark},
				{"thumbs", i18n.T("页面缩略图", "Thumbnails"), icons.BenchoGrid},
			}
			ui.Box(c.Key("pdf-sb-sub")).FillWidth().Radius(9).Background(trackBg).Border(1, trackBorder).Children(func() {
				ui.Row(c.Key("pdf-sb-sub-pill-layer")).Absolute().Fill().Padding(3).Gap(3).ZIndex(-1).PassThrough().Children(func() {
					for _, sub := range subs {
						ui.Box(c.Key("pdf-sub-pill-slot-" + sub.id)).Grow(1).FillHeight().PassThrough().Children(func() {
							if s.pdfOutlineSub == sub.id {
								pill := ui.Box(c.Key("pdf-sub-pill-active-" + sub.id)).Fill().PassThrough().
									Transition(uianim.SlidingPill(pdfSubPillMatchKey{}))
								if p.GlassMode {
									liquidglass.ApplyActivePill(pill, t.Dark, 6)
								} else {
									pill.Radius(6).Background(t.Background).Border(1, t.Border.Alpha(0.85)).
										Shadow(0, 1, 3, 0, activePillShadow)
								}
							}
						})
					}
				})
				ui.Row(c.Key("pdf-sb-sub-tabs")).FillWidth().Padding(3).Gap(3).ZIndex(1).Children(func() {
					for _, sub := range subs {
						it := sub
						active := s.pdfOutlineSub == it.id
						tab := ui.Row(c.Key("pdf-sb-sub-"+it.id)).Grow(1).Basis(0).MinWidth(0).Height(28).Padding(0, 6).Radius(6).
							Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							Role(ui.RoleTab).Label(it.lbl).Tooltip(it.lbl).
							Background(ui.Transparent).Transition(uianim.ColorFade())
						if !active && tab.Hovered() {
							tab.Background(t.Border.Alpha(0.24))
						}
						tab.Children(func() {
							icCol := t.TextMuted.Alpha(0.8)
							if active {
								icCol = t.Accent
							} else if tab.Hovered() {
								icCol = t.Text
							}
							ui.Icon(c, it.ic).FontSize(max(float32(16), fs+4)).TextColor(icCol)
						})
						if tab.Clicked() {
							s.pdfOutlineSub = it.id
						}
					}
				})
			})
		})

		if s.pdfOutlineSub == "toc" {
			if len(p.PDFBookmarks) == 0 {
				ui.Column(c).Grow(1).FillWidth().Center().Padding(20).Gap(10).Children(func() {
					ui.Icon(c, icons.BenchoBookmark).FontSize(24).TextColor(t.TextMuted.Alpha(0.45))
					ui.Text(c, i18n.T("无书签目录", "No Bookmarks")).FontSize(ts.Caption).TextColor(t.TextMuted)
					goThumbs := ui.Button(c.Key("pdf-toc-goto-thumbs"), "").KeepFocus().
						Label(i18n.T("页面缩略图", "Thumbnails")).Tooltip(i18n.T("切换至页面缩略图", "Switch to Thumbnails")).
						Size(30, 26).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
						Border(1, t.Border.Alpha(0.75)).Background(t.Background).TextColor(t.TextMuted)
					if p.GlassMode {
						goThumbs.Background(liquidglass.FillSubtle(t.Dark)).Border(1, liquidglass.HairlineBorder(t.Dark))
					}
					if goThumbs.Hovered() {
						goThumbs.Border(1, t.Accent.Alpha(0.55)).TextColor(t.Accent)
					}
					goThumbs.Children(func() {
						ui.Icon(c, icons.BenchoGrid).FontSize(fs + 1)
					})
					if goThumbs.Clicked() {
						s.pdfOutlineSub = "thumbs"
					}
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
							lbl := ui.Text(c, item.Title).FontSize(ts.Body).SingleLine().Grow(1).MinWidth(0)
							if active {
								lbl.Bold().TextColor(t.Accent)
							} else {
								lbl.TextColor(t.Text)
							}
							ui.Text(c, fmt.Sprintf("p.%d", logicalPage+1)).FontSize(ts.Micro).FontFeatures("tnum").TextColor(t.TextMuted).Shrink(0)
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
								ui.Column(c).Fill().Center().Tooltip(i18n.T("手写笔记页", "Note Page")).Children(func() {
									ui.Icon(c, icons.BenchoPenLine).FontSize(20).TextColor(t.TextMuted.Alpha(0.65))
								})
							} else {
								ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
									ui.Text(c, fmt.Sprintf("P.%d", th.PageNum)).FontSize(ts.Body).FontFeatures("tnum").TextColor(t.TextMuted)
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
									rotTip := i18n.T("旋转 90°", "Rotate 90°")
									rotBtn := ui.Button(c.Key(fmt.Sprintf("pdf-th-rot-%d", th.PageIndex)), "").KeepFocus().
										Label(rotTip).Tooltip(rotTip).Size(20, 20).Padding(0).Radius(4).Center().
										Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
									if rotBtn.Hovered() {
										rotBtn.Background(t.Border.Alpha(0.35)).TextColor(t.Text)
									}
									rotBtn.Children(func() { ui.Icon(c, icons.BenchoRotateCW).FontSize(fs - 1) })
									if rotBtn.Clicked() && p.OnPDFRotatePage != nil {
										p.OnPDFRotatePage(th.PageIndex)
									}

									insTip := i18n.T("在此页后插入空白笔记页", "Insert Note Page After")
									insBtn := ui.Button(c.Key(fmt.Sprintf("pdf-th-ins-%d", th.PageIndex)), "").KeepFocus().
										Label(insTip).Tooltip(insTip).Size(20, 20).Padding(0).Radius(4).Center().
										Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
									if insBtn.Hovered() {
										insBtn.Background(t.Border.Alpha(0.35)).TextColor(t.Text)
									}
									insBtn.Children(func() { ui.Icon(c, icons.BenchoPlus).FontSize(fs - 1) })
									if insBtn.Clicked() && p.OnPDFInsertNotePage != nil {
										p.OnPDFInsertNotePage(th.PageIndex)
									}

									if th.IsNotePage {
										delTip := i18n.T("删除笔记页", "Delete Note Page")
										delBtn := ui.Button(c.Key(fmt.Sprintf("pdf-th-del-%d", th.PageIndex)), "").KeepFocus().
											Label(delTip).Tooltip(delTip).Size(20, 20).Padding(0).Radius(4).Center().
											Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.Danger)
										if delBtn.Hovered() {
											delBtn.Background(t.Danger.Alpha(0.14))
										}
										delBtn.Children(func() { ui.Icon(c, icons.BenchoTrash).FontSize(fs - 1) })
										if delBtn.Clicked() && p.OnPDFDeletePage != nil {
											p.OnPDFDeletePage(th.PageIndex)
										}
									}
								})
							}
						})

						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c, fmt.Sprintf("p.%d", th.PageNum)).FontSize(ts.Caption).FontFeatures("tnum").TextColor(t.TextMuted)
							ui.Spacer(c)
							if th.AnnCount > 0 {
								annTip := i18n.Tf("%d 条批注", "%d annotations", th.AnnCount)
								ui.Row(c).Padding(1, 5).Gap(3).Radius(999).Background(t.Accent.Alpha(0.14)).AlignItems(ui.Center).Tooltip(annTip).Children(func() {
									ui.Icon(c, icons.BenchoMessage).FontSize(ts.Micro).TextColor(t.Accent)
									ui.Text(c, fmt.Sprintf("%d", th.AnnCount)).FontSize(ts.Micro).FontFeatures("tnum").TextColor(t.Accent).Bold()
								})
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
