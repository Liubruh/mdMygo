package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Liubruh/mdMygo/internal/annotbar"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/Liubruh/mdMygo/internal/pdfengine"
	"github.com/Liubruh/mdMygo/internal/pdfview"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// pdfDocHost 为 PDF 标签页提供只读 DocumentHost 适配，复用标签标题、最近文件、阅读架与反向链接逻辑。
type pdfDocHost struct {
	path string
}

func newPDFDocHost(absPath string) *pdfDocHost {
	return &pdfDocHost{path: filepath.Clean(absPath)}
}

func (h *pdfDocHost) Content() string { return "" }
func (h *pdfDocHost) Set(string)    {}
func (h *pdfDocHost) State() mygo.DocumentState {
	return mygo.DocumentState{
		Name:     filepath.Base(h.path),
		Path:     h.path,
		ReadOnly: true,
	}
}
func (h *pdfDocHost) OpenFile(p string) (string, error) {
	h.path = filepath.Clean(p)
	return "", nil
}
func (h *pdfDocHost) NewUntitled(string, string) {}
func (h *pdfDocHost) Save() error                { return nil }
func (h *pdfDocHost) SaveAs(string) error        { return nil }
func (h *pdfDocHost) SaveAnyway() error          { return nil }
func (h *pdfDocHost) Revert() error              { return nil }

type pdfSidecarJob struct {
	dirty  bool
	saving bool
	snap   pdfannot.DocumentState
	notify bool
}

var (
	pdfSidecarMu   sync.Mutex
	pdfSidecarJobs = make(map[string]*pdfSidecarJob)
)

func (w *WindowController) savePDFSidecarAsync(pdfPath string, st pdfannot.DocumentState, notifyResult bool) {
	if strings.TrimSpace(pdfPath) == "" {
		return
	}
	snap := pdfannot.CloneState(st)
	if w.window() == nil {
		err := pdfannot.Save(pdfPath, snap)
		if notifyResult {
			if err != nil {
				w.notify(i18n.T("保存 PDF 批注失败", "Save PDF Annotations Failed"), err.Error(), "error")
			} else {
				w.notify(i18n.T("已保存 PDF 批注", "PDF Annotations Saved"), ".mdmygo", "success")
			}
		}
		return
	}

	pdfSidecarMu.Lock()
	job := pdfSidecarJobs[pdfPath]
	if job == nil {
		job = &pdfSidecarJob{}
		pdfSidecarJobs[pdfPath] = job
	}
	job.snap = snap
	job.dirty = true
	if notifyResult {
		job.notify = true
	}
	shouldStart := !job.saving
	if shouldStart {
		job.saving = true
	}
	pdfSidecarMu.Unlock()

	if !shouldStart {
		return
	}
	go func(targetPath string, j *pdfSidecarJob) {
		defer func() { _ = recover() }()
		for {
			pdfSidecarMu.Lock()
			if !j.dirty {
				j.saving = false
				delete(pdfSidecarJobs, targetPath)
				pdfSidecarMu.Unlock()
				return
			}
			curSnap := j.snap
			wantNotify := j.notify
			j.dirty = false
			j.notify = false
			pdfSidecarMu.Unlock()

			err := pdfannot.Save(targetPath, curSnap)
			if wantNotify {
				w.runOnUI(func() {
					if err != nil {
						w.notify(i18n.T("保存 PDF 批注失败", "Save PDF Annotations Failed"), err.Error(), "error")
					} else {
						w.notify(i18n.T("已保存 PDF 批注", "PDF Annotations Saved"), ".mdmygo", "success")
					}
				})
			}
		}
	}(pdfPath, job)
}

func (w *WindowController) flushAllPDFOnClose() {
	seen := make(map[*pdfview.TabState]bool)
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab == nil || !tab.IsPDF || tab.PDF == nil || seen[tab.PDF] {
				continue
			}
			seen[tab.PDF] = true
			tab.PDF.CommitFreeText()
			tab.PDF.CloseEditPopover()
			if w.pdfEditingAnnID != "" {
				w.commitPDFNoteEdit(tab)
			}
			_ = pdfannot.Save(tab.PDF.Path, tab.PDF.Annot)
			tab.PDF.Close()
		}
	}
}

func (w *WindowController) newPDFTab(absPath string) (*EditorTab, error) {
	cfg := w.currentConfig()
	layout := pdfview.LayoutSingle
	if cfg.PDFDefaultLayout == string(pdfview.LayoutSpread) {
		layout = pdfview.LayoutSpread
	}

	var doc pdfengine.Document
	var openErr error
	st := pdfannot.DocumentState{Version: 1}
	asyncOpen := w.window() != nil
	if !asyncOpen {
		st, _ = pdfannot.Load(absPath)
		_ = w.Guard.RunWithError("pdf", func() error {
			doc, openErr = pdfengine.Open(absPath, cfg.PDFiumPath)
			return openErr
		})
	}

	ts := pdfview.NewTabState(
		absPath,
		doc,
		st,
		cfg.PDFDefaultZoom,
		layout,
		pdfannot.NormalizePaperFilter(cfg.PDFPaperFilter),
		func() { _ = w.runOnUI(func() {}) },
	)
	if !asyncOpen && openErr != nil {
		ts.DocErr = openErr.Error()
	}
	if cfg.PDFToolbarScale >= 0.7 && cfg.PDFToolbarScale <= 1.6 {
		ts.TBScale = cfg.PDFToolbarScale
	}
	ts.MarkupColor = pdfannot.NormalizeColor(cfg.AnnotationColor)

	ts.OnSaveSidecar = func(p string, docSt pdfannot.DocumentState) {
		w.savePDFSidecarAsync(p, docSt, false)
	}
	ts.OnToolbarScaleChange = func(scale float32) {
		if w.Store != nil {
			_ = w.Store.Update(func(c *config.Config) {
				c.PDFToolbarScale = scale
			})
		}
		for _, pane := range w.Panes {
			if pane == nil {
				continue
			}
			for _, t := range pane.Tabs {
				if t != nil && t.IsPDF && t.PDF != nil {
					t.PDF.TBScale = scale
				}
			}
		}
	}
	ts.OnMarkupColorChange = func(color string) {
		w.setAnnotationColorPreference(color)
	}
	ts.OnQuoteToMD = func(pdfPath string, pageNum int, quote, note string) {
		w.QuotePDFToMarkdown(pdfPath, pageNum, quote, note)
	}
	ts.OnStartEditID = func(annID string) {
		w.startPDFDrawerNoteEdit(annID)
	}
	ts.OnCopyText = w.copyTextToClipboard
	ts.OnNotify = w.notify
	ts.OnRenderPopoverBody = func(c *ui.Context, target pdfannot.Annotation, fs float32, line, hoverBg, faintText ui.Color) {
		cfg := w.currentConfig()
		t := c.Theme()
		edBg := t.Surface
		if cfg.GlassEffect {
			edBg = liquidglass.FillSubtle(t.Dark)
		}
		editing := ts.PopNoteEditingID == target.ID && ts.PopNoteEditor != nil
		begin := func(blockIdx int) {
			for _, cur := range ts.Annot.Items {
				if cur.ID != target.ID {
					continue
				}
				blocks := livepreview.SplitNoteBlocks(cur.Body)
				blockIdx = min(max(blockIdx, 0), len(blocks)-1)
				ts.PopNotePrefix = livepreview.JoinNoteBlocks(blocks[:blockIdx])
				ts.PopNoteSuffix = livepreview.JoinNoteBlocks(blocks[blockIdx+1:])
				ts.PopNoteEditingID = target.ID
				ts.PopNoteEditor = newNoteEditorState(blocks[blockIdx].Raw, i18n.T("写下想法，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Write a note (supports Markdown / $math$ / Ctrl+V image)…"))
				ts.PopNoteNeedFocus = true
				if ts.OnRequestUI != nil {
					ts.OnRequestUI()
				}
				return
			}
		}
		if !editing && strings.TrimSpace(target.Body) != "" {
			hdr := ui.Row(c.Key("pdf-ep-note-hdr-" + target.ID)).FillWidth().Padding(2, 4).Radius(4).Cursor(ui.CursorPointer)
			if hdr.Hovered() {
				hdr.Background(hoverBg)
			}
			hdr.Children(func() {
				ui.Text(c, i18n.T("批注 · 点击编辑", "Note · Click to edit")).FontSize(fs - 2).Bold().TextColor(pdfview.HighlightAccentColor(target.Color))
			})
			if hdr.Clicked() {
				begin(0)
				return
			}
		}
		opts := w.pdfNoteRenderOpts(cfg, absPath, fs)
		var edMinH float32
		if ts.EditPopBodyH > 0 && strings.TrimSpace(ts.PopNotePrefix) == "" && strings.TrimSpace(ts.PopNoteSuffix) == "" {
			edMinH = max(float32(34), ts.EditPopBodyH-36)
		}
		v := noteBodyView{
			Key:        "pop-" + target.ID,
			Body:       target.Body,
			Editing:    editing,
			Prefix:     ts.PopNotePrefix,
			Suffix:     ts.PopNoteSuffix,
			Editor:     ts.PopNoteEditor,
			NeedFocus:  &ts.PopNoteNeedFocus,
			Opts:       opts,
			EdTheme:    EditorTheme(w.themeSpec, t),
			EdBg:       edBg,
			EditorMinH: edMinH,
			BaseDir:    opts.BaseDir,
			Empty:      i18n.T("+ 点击此处添加文字批注…", "+ Click to add a note…"),
			Begin:      begin,
			Commit:     ts.CommitPopoverNoteEdit,
			Changed:    ts.SyncPopoverNoteDraft,
			SaveImage:  func(data []byte) (string, string, error) { return w.savePDFNoteImage(ts.Path, data) },
		}
		w.renderNoteBody(c, v, fs, line, hoverBg, faintText)
	}

	if asyncOpen {
		go func(path, hint string, targetTS *pdfview.TabState) {
			defer func() { _ = recover() }()
			loadedSt, stErr := pdfannot.Load(path)
			var d pdfengine.Document
			var err error
			_ = w.Guard.RunWithError("pdf", func() error {
				d, err = pdfengine.Open(path, hint)
				return err
			})
			var bms []pdfengine.Bookmark
			if d != nil {
				bms, _ = d.Bookmarks()
			}
			scheduled := w.runOnUI(func() {
				targetTS.AttachLoadedSidecar(loadedSt, stErr)
				targetTS.AttachDocument(d, bms, err)
			})
			if !scheduled && d != nil {
				_ = d.Close()
			}
		}(absPath, cfg.PDFiumPath, ts)
	}

	w.nextTabID++
	buf := editor.NewBuffer("")
	return &EditorTab{
		ID:                  w.nextTabID,
		IsPDF:               true,
		Host:                newPDFDocHost(absPath),
		Editor:              &editor.State{Buffer: buf, ReadOnly: true},
		PDF:                 ts,
		complexMounted:      true,
		lastObservedEditVer: buf.Version(),
	}, nil
}

func (w *WindowController) renderPDFPaneForTab(c *ui.Context, cfg config.Config, paneIdx int, tab *EditorTab) {
	if tab == nil || tab.PDF == nil {
		return
	}
	t := c.Theme()
	box := ui.Box(c.Key(fmt.Sprintf("pdf-pane-box-%d-%d", paneIdx, tab.ID))).Grow(1).FillWidth()
	box.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && w.ActivePane != paneIdx {
			w.ActivePane = paneIdx
			w.syncActivePointers()
			w.syncWindowTitle()
		}
	})
	box.Children(func() {
		w.Guard.RenderUI(c, "pdf", func() {
			tab.PDF.View(c, pdfview.RenderConfig{
				UIFontSize:      float32(cfg.UIFontSize),
				ShowAnnotations: cfg.ShowAnnotations,
				ClickShowNote:   cfg.PDFClickShowNote,
				GlassEffect:     cfg.GlassEffect,
				PaperFilter:     pdfannot.NormalizePaperFilter(cfg.PDFPaperFilter),
				OnCyclePaper:    func() { w.CyclePDFPaperFilter(tab) },
			}, func() {
				w.SavePDFWithAnnotations(tab)
			})
		})
		if cfg.ShowBacklinks && w.ActivePane == paneIdx {
			w.refreshBacklinksIfNeeded(cfg, tab)
		}
		if w.ActivePane == paneIdx {
			w.trackActivePDFReadingProgress(cfg, tab)
			w.renderResumeReadingBanner(c, cfg, tab, 56)
		}
		if w.ActivePane == paneIdx && !w.Guard.IsHealthy("pdf") {
			ui.Text(c, i18n.T("PDF 视图模块已局部降级", "PDF view degraded")).
				Absolute().Top(12).Right(14).FontSize(11.5).Padding(4, 9).Radius(6).
				Background(t.Danger.Alpha(0.14)).TextColor(t.Danger)
		}
	})
}

func (w *WindowController) closeTabPDFIfUnused(closing *EditorTab) {
	if closing == nil || !closing.IsPDF || closing.PDF == nil {
		return
	}
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, t := range pane.Tabs {
			if t != nil && t != closing && t.PDF == closing.PDF {
				return
			}
		}
	}
	closing.PDF.Close()
}

// QuotePDFToMarkdown 将 PDF 选中文本或批注一键引用到对照 Markdown 笔记并附带可点击回跳页码锚点。
func (w *WindowController) QuotePDFToMarkdown(pdfPath string, pageNum int, quote, note string) {
	if strings.TrimSpace(pdfPath) == "" {
		return
	}
	if pageNum <= 0 {
		pageNum = 1
	}
	base := filepath.Base(pdfPath)
	q := strings.TrimSpace(quote)
	if q == "" {
		q = i18n.Tf("第 %d 页摘录", "Page %d Excerpt", pageNum)
	}

	var sb strings.Builder
	sb.WriteString("\n> ")
	sb.WriteString(strings.ReplaceAll(q, "\n", "\n> "))
	fmt.Fprintf(&sb, " [[%s#page=%d|p.%d]]\n", base, pageNum, pageNum)
	if trimmedNote := strings.TrimSpace(note); trimmedNote != "" {
		fmt.Fprintf(&sb, "- **批注**：%s\n", trimmedNote)
	}
	snippet := sb.String()

	// 优先查找另一窗格已打开的 Markdown 笔记标签页
	var targetTab *EditorTab
	otherPane := 1 - w.ActivePane
	if w.SplitMode != SplitNone && otherPane >= 0 && otherPane <= 1 && w.Panes[otherPane] != nil {
		if cand := w.Panes[otherPane].activeTab(); cand != nil && !cand.IsPDF && cand.Editor != nil && cand.Editor.Buffer != nil {
			targetTab = cand
		}
	}

	appendQuoteToTab := func(targetTab *EditorTab) {
		if targetTab == nil || targetTab.Editor == nil || targetTab.Editor.Buffer == nil {
			return
		}
		b := targetTab.Editor.Buffer
		end := b.Len()
		b.Edit(editor.Edit{Start: end, End: end, Text: snippet})
		w.syncTabBufferToHost(targetTab)
		w.autoSaveTabIfNeeded(targetTab)
		w.notify(i18n.T("已引用到笔记", "Quoted to Markdown Notes"), fmt.Sprintf("%s [p.%d]", filepath.Base(targetTab.Host.State().Path), pageNum), "success")
	}

	if targetTab != nil {
		appendQuoteToTab(targetTab)
		return
	}

	stem := strings.TrimSuffix(base, filepath.Ext(base))
	notesPath := filepath.Join(filepath.Dir(pdfPath), stem+"-notes.md")
	initMD := fmt.Sprintf("# %s — 精读笔记\n\n> 原文：[[%s]]\n", stem, base)
	openNotesAndAppend := func() {
		prevPane := w.ActivePane
		if err := w.OpenFileInSplit(notesPath, SplitHorizontal); err == nil {
			if t := w.activeTab(); t != nil && !t.IsPDF {
				appendQuoteToTab(t)
			}
			if w.Panes[prevPane] != nil {
				w.ActivePane = prevPane
				w.syncActivePointers()
			}
		}
	}
	if w.window() == nil {
		if _, err := os.Stat(notesPath); os.IsNotExist(err) {
			_ = os.WriteFile(notesPath, []byte(initMD), 0o644)
		}
		openNotesAndAppend()
		return
	}
	go func() {
		if _, err := os.Stat(notesPath); os.IsNotExist(err) {
			_ = os.WriteFile(notesPath, []byte(initMD), 0o644)
		}
		w.runOnUI(openNotesAndAppend)
	}()
}

// CyclePDFPaperFilter 循环切换 PDF 纸面护眼滤镜（原纸 -> 护眼暖纸 -> 暗夜护眼）并持久化。
func (w *WindowController) CyclePDFPaperFilter(tab *EditorTab) {
	cfg := w.currentConfig()
	next := pdfannot.PaperSepia
	label := i18n.T("护眼暖纸", "Sepia Paper")
	switch pdfannot.NormalizePaperFilter(cfg.PDFPaperFilter) {
	case pdfannot.PaperSepia:
		next = pdfannot.PaperDarkPaper
		label = i18n.T("暗夜护眼", "Dark Paper")
	case pdfannot.PaperDarkPaper:
		next = pdfannot.PaperOriginal
		label = i18n.T("原纸", "Original Paper")
	}
	w.updateConfig(func(c *config.Config) {
		c.PDFPaperFilter = string(next)
	})
	if tab != nil && tab.PDF != nil {
		tab.PDF.PaperFilter = next
		if tab.PDF.Cache != nil {
			tab.PDF.Cache.InvalidateAll()
		}
		if tab.PDF.ThumbCache != nil {
			tab.PDF.ThumbCache.InvalidateAll()
		}
	}
	w.notify(i18n.T("已切换 PDF 纸面滤镜", "PDF Paper Filter Updated"), label, "info")
}

// ExportPDFAnnotationsMarkdown 将当前 PDF 的全部批注导出为同目录 Markdown 读书笔记并复制。
func (w *WindowController) ExportPDFAnnotationsMarkdown(tab *EditorTab) {
	if tab == nil || !tab.IsPDF || tab.PDF == nil {
		return
	}
	pdfPath := tab.PDF.Path
	base := filepath.Base(pdfPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	md := pdfannot.ExportMarkdown(stem, pdfPath, tab.PDF.Annot.PageEdits, tab.PDF.Annot.Items)
	outPath := filepath.Join(filepath.Dir(pdfPath), stem+"-读书笔记.md")
	go func(p, content string) {
		err := os.WriteFile(p, []byte(content), 0o644)
		w.runOnUI(func() {
			if err != nil {
				w.notify(i18n.T("导出失败", "Export Failed"), err.Error(), "error")
				return
			}
			w.copyTextToClipboard(content)
			w.notify(i18n.T("已导出 PDF 读书笔记", "PDF Notes Exported"), filepath.Base(p), "success")
		})
	}(outPath, md)
}

// SavePDFWithAnnotations 将批注、手写与页面修改异步写入标准 ISO 32000 PDF 副本（不阻塞 UI 线程）。
func (w *WindowController) SavePDFWithAnnotations(tab *EditorTab) {
	if tab == nil || !tab.IsPDF || tab.PDF == nil {
		return
	}
	ext := filepath.Ext(tab.PDF.Path)
	dst := strings.TrimSuffix(tab.PDF.Path, ext) + "-annotated" + ext
	ts := tab.PDF
	snap := pdfannot.CloneState(ts.Annot)
	go func() {
		defer func() { _ = recover() }()
		var err error
		_ = w.Guard.RunWithError("pdf", func() error {
			err = ts.ExportSnapshotAnnotatedPDF(dst, snap)
			return err
		})
		w.runOnUI(func() {
			if err != nil {
				w.notify(i18n.T("写入 PDF 失败", "PDF Writeback Failed"), err.Error(), "error")
				return
			}
			w.notify(i18n.T("已保存带批注 PDF", "Annotated PDF Saved"), filepath.Base(dst), "success")
		})
	}()
}

func (w *WindowController) startPDFDrawerNoteEdit(annID string) {
	w.startPDFDrawerNoteEditBlock(annID, 0)
}

func (w *WindowController) startPDFDrawerNoteEditBlock(annID string, blockIdx int) {
	if w.pdfEditingAnnID != "" {
		w.commitPDFNoteEdit(w.activeTab())
	}
	if curCfg := w.currentConfig(); curCfg.ZenMode || !curCfg.ShowAnnotations {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
	}
	w.RightDrawerTab = "notes"
	w.AnnotationPanelOpen = true
	w.pdfEditingAnnID = annID
	if tab := w.activeTab(); tab != nil && tab.IsPDF && tab.PDF != nil {
		tab.PDF.CloseEditPopover()
		tab.PDF.ActiveAnnID = annID
		for _, it := range tab.PDF.Annot.Items {
			if it.ID == annID {
				if w.NoteFilterColor != "" && pdfannot.NormalizeColor(it.Color) != w.NoteFilterColor {
					w.NoteFilterColor = ""
				}
				switch w.pdfFilterKind {
				case "markup":
					if it.Type != pdfannot.AnnHighlight {
						w.pdfFilterKind = ""
					}
				case "object":
					if it.Type != pdfannot.AnnArea && it.Type != pdfannot.AnnPin && it.Type != pdfannot.AnnFreeText {
						w.pdfFilterKind = ""
					}
				case "ink":
					if it.Type != pdfannot.AnnInk && it.Type != pdfannot.AnnShape {
						w.pdfFilterKind = ""
					}
				}
				blocks := livepreview.SplitNoteBlocks(it.Body)
				blockIdx = min(max(blockIdx, 0), len(blocks)-1)
				w.pdfNotePrefix = livepreview.JoinNoteBlocks(blocks[:blockIdx])
				w.pdfNoteSuffix = livepreview.JoinNoteBlocks(blocks[blockIdx+1:])
				w.pdfNoteEditor = newNoteEditorState(blocks[blockIdx].Raw, i18n.T("写下想法，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Write a note (supports Markdown / $math$ / Ctrl+V image)…"))
				w.pdfNoteNeedFocus = true
				break
			}
		}
	}
	w.runOnUI(func() {})
}

func (w *WindowController) syncPDFNoteDraftLive(tab *EditorTab) {
	if w.pdfEditingAnnID == "" || w.pdfNoteEditor == nil || w.pdfNoteEditor.Buffer == nil || tab == nil || tab.PDF == nil {
		return
	}
	body := w.assemblePDFNoteBody(w.pdfNoteEditor.Buffer.String())
	tab.PDF.SyncAnnotationBodyLive(w.pdfEditingAnnID, body)
}

func (w *WindowController) commitPDFNoteEdit(tab *EditorTab) {
	if w.pdfEditingAnnID == "" {
		return
	}
	id := w.pdfEditingAnnID
	body := ""
	if w.pdfNoteEditor != nil && w.pdfNoteEditor.Buffer != nil {
		body = w.assemblePDFNoteBody(w.pdfNoteEditor.Buffer.String())
	}
	w.pdfNotePrefix, w.pdfNoteSuffix = "", ""
	w.pdfEditingAnnID = ""
	w.pdfNoteEditor = nil
	w.pdfNoteNeedFocus = false
	if tab != nil && tab.PDF != nil {
		tab.PDF.UpdateAnnotationBody(id, body)
	}
}

func (w *WindowController) renderPDFAnnotationDrawer(c *ui.Context, cfg config.Config, tab *EditorTab, edTheme *editor.Theme, drawerW float32) {
	if tab == nil || tab.PDF == nil {
		return
	}
	ts := tab.PDF
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11.5 {
		fs = 12
	}
	// 语义化主题色板（跟随当前主题 Token，避免暖纸/自定义浅色主题发白割裂）
	panelBg := t.Surface
	line := t.Border
	hoverBg := t.Border.Alpha(0.32)
	pillTrackBg := t.Border.Alpha(0.38)
	activePillShadow := ui.RGBA(15, 23, 42, 0.08)
	if t.Dark {
		hoverBg = ui.RGBA(255, 255, 255, 0.06)
		pillTrackBg = t.Background.Alpha(0.55)
		activePillShadow = ui.RGBA(0, 0, 0, 0.35)
	}
	faintText := t.TextMuted
	if cfg.GlassEffect {
		line = liquidglass.HairlineBorder(t.Dark)
		pillTrackBg = liquidglass.FillSubtle(t.Dark)
	}

	if drawerW <= 0 {
		drawerW = 336
	}
	isBacklinks := w.RightDrawerTab == "backlinks"

	drawerCol := ui.Column(c.Key("pdf-annotation-drawer")).Width(drawerW).FillHeight().Shrink(0).
		Clip().Transition(uianim.DrawerSlideRight())
	if cfg.GlassEffect {
		liquidglass.ApplyAcrylicDrawer(drawerCol, t, w.lastVibrant, 16)
	} else {
		drawerCol.Background(panelBg)
	}
	w.rightDrawerHasFocus = drawerCol.FocusWithin()
	drawerCol.Children(func() {
		// 1. 顶部 Segmented 胶囊切换栏（批注 | 反向链接）
		ui.Column(c).FillWidth().Padding(10, 12, 8, 12).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(line).DragWindow().Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Box(c.Key("pdf-ann-seg-track")).Grow(1).Radius(8).
					Background(pillTrackBg).Border(1, line).Children(func() {
					ui.Row(c.Key("pdf-ann-seg-pill-layer")).Absolute().Fill().Padding(2.5).Gap(2).ZIndex(-1).PassThrough().Children(func() {
						ui.Box(c.Key("pdf-ann-pill-slot-notes")).Grow(1).FillHeight().PassThrough().Children(func() {
							if !isBacklinks {
								pill := ui.Box(c.Key("pdf-ann-tab-bar-notes")).Fill().PassThrough().
									Transition(uianim.SlidingPill(annTabMatchKey{}))
								if cfg.GlassEffect {
									liquidglass.ApplyActivePill(pill, t.Dark, 6)
								} else {
									pill.Radius(6).Background(t.Background).Border(1, t.Border.Alpha(0.85)).
										Shadow(0, 1, 3, 0, activePillShadow)
								}
							}
						})
						ui.Box(c.Key("pdf-ann-pill-slot-bl")).Grow(1).FillHeight().PassThrough().Children(func() {
							if isBacklinks {
								pill := ui.Box(c.Key("pdf-ann-tab-bar-bl")).Fill().PassThrough().
									Transition(uianim.SlidingPill(annTabMatchKey{}))
								if cfg.GlassEffect {
									liquidglass.ApplyActivePill(pill, t.Dark, 6)
								} else {
									pill.Radius(6).Background(t.Background).Border(1, t.Border.Alpha(0.85)).
										Shadow(0, 1, 3, 0, activePillShadow)
								}
							}
						})
					})
					ui.Row(c.Key("pdf-ann-seg-tabs")).FillWidth().Padding(2.5).Gap(2).ZIndex(1).Children(func() {
						notesTab := ui.Row(c.Key("pdf-ann-tab-notes")).Grow(1).Padding(4, 6).Gap(5).Radius(6).
							Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							Background(ui.Transparent).Transition(uianim.ColorFade())
						if isBacklinks && notesTab.Hovered() {
							notesTab.Background(hoverBg)
						}
						notesTab.Children(func() {
							lbl := ui.Text(c, i18n.T("批注", "Notes")).FontSize(fs - 0.2).SingleLine()
							if !isBacklinks {
								lbl.Bold().TextColor(t.Text)
							} else {
								lbl.TextColor(t.TextMuted)
							}
							cntBg := t.Border.Alpha(0.55)
							cntCol := t.TextMuted
							if !isBacklinks {
								cntBg = t.Accent.Alpha(0.14)
								cntCol = t.Accent
							}
							ui.Text(c, fmt.Sprintf("%d", pdfMeaningfulNoteCount(ts.Annot.Items))).FontSize(fs - 1.5).
								Padding(1, 5).Radius(999).Background(cntBg).TextColor(cntCol)
						})
						if notesTab.Clicked() {
							w.RightDrawerTab = "notes"
						}

						blTab := ui.Row(c.Key("pdf-ann-tab-bl")).Grow(1).Padding(4, 6).Gap(5).Radius(6).
							Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							Background(ui.Transparent).Transition(uianim.ColorFade())
						if !isBacklinks && blTab.Hovered() {
							blTab.Background(hoverBg)
						}
						blTab.Children(func() {
							lbl := ui.Text(c, i18n.T("反向链接", "Backlinks")).FontSize(fs - 0.2).SingleLine()
							if isBacklinks {
								lbl.Bold().TextColor(t.Text)
							} else {
								lbl.TextColor(t.TextMuted)
							}
							cntBg := t.Border.Alpha(0.55)
							cntCol := t.TextMuted
							if isBacklinks {
								cntBg = t.Accent.Alpha(0.14)
								cntCol = t.Accent
							}
							ui.Text(c, fmt.Sprintf("%d", len(w.backlinks))).FontSize(fs - 1.5).
								Padding(1, 5).Radius(999).Background(cntBg).TextColor(cntCol)
						})
						if blTab.Clicked() {
							w.RightDrawerTab = "backlinks"
						}
					})
				})

				ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
					if !isBacklinks && len(ts.Annot.Items) > 0 {
						expBtn := ui.Button(c.Key("pdf-ann-export"), "").KeepFocus().
							Label(i18n.T("导出批注为 Markdown 读书笔记", "Export Annotations to Markdown")).
							Tooltip(i18n.T("导出批注为 Markdown 读书笔记", "Export Annotations to Markdown")).
							Size(28, 28).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
						if expBtn.Hovered() {
							expBtn.Background(hoverBg).TextColor(t.Text)
						}
						expBtn.Children(func() { ui.Icon(c, icons.Copy).FontSize(13.5) })
						if expBtn.Clicked() {
							w.commitPDFNoteEdit(tab)
							ts.CommitPopoverNoteEdit()
							w.ExportPDFAnnotationsMarkdown(tab)
						}
					}
					hideBtn := ui.Button(c.Key("pdf-ann-hide"), "").KeepFocus().
						Label(i18n.T("一键隐藏全部高亮与批注 (Ctrl+Alt+H)", "Hide all highlights & annotations (Ctrl+Alt+H)")).
						Tooltip(i18n.T("一键隐藏全部高亮与批注 (Ctrl+Alt+H)", "Hide all highlights & annotations (Ctrl+Alt+H)")).
						Size(28, 28).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
						Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
					if hideBtn.Hovered() {
						hideBtn.Background(hoverBg).TextColor(t.Text)
					}
					hideBtn.Children(func() { ui.Icon(c, icons.EyeOff).FontSize(14) })
					if hideBtn.Clicked() {
						w.commitPDFNoteEdit(tab)
						ts.CommitPopoverNoteEdit()
						w.ToggleShowAnnotations()
					}
					closeBtn := ui.Button(c.Key("pdf-ann-close"), "").KeepFocus().
						Label(i18n.T("收起批注栏", "Close Panel")).Tooltip(i18n.T("收起批注栏", "Close Panel")).
						Size(28, 28).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
						Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
					if closeBtn.Hovered() {
						closeBtn.Background(hoverBg).TextColor(t.Text)
					}
					closeBtn.Children(func() { ui.Icon(c, icons.Close).FontSize(13.5) })
					if closeBtn.Clicked() {
						w.commitPDFNoteEdit(tab)
						w.AnnotationPanelOpen = false
					}
				})
			})

			if !isBacklinks {
				ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					filters := []struct{ id, lbl string }{
						{"", i18n.T("全部", "All")},
						{"markup", i18n.T("标记", "Markup")},
						{"object", i18n.T("框选/便签", "Clip/Pin")},
						{"ink", i18n.T("手写", "Ink")},
					}
					for _, fl := range filters {
						f := fl
						active := w.pdfFilterKind == f.id
						b := ui.Button(c.Key("pdf-flt-"+f.id), f.lbl).KeepFocus().FontSize(fs - 0.5).Padding(3, 7).Radius(6).
							Cursor(ui.CursorPointer).Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
						if active {
							b.Background(t.Accent.Alpha(0.13)).TextColor(t.Accent).Bold()
						} else if b.Hovered() {
							b.Background(hoverBg).TextColor(t.Text)
						}
						if b.Clicked() {
							w.pdfFilterKind = f.id
						}
					}
					ui.Spacer(c)
					for _, cn := range pdfannot.AllColors {
						colName := cn
						active := w.NoteFilterColor == colName
						cLbl := annotbar.ColorLabel(colName)
						cb := ui.Button(c.Key("pdf-cflt-"+colName), "").KeepFocus().
							Label(i18n.Tf("按%s筛选", "Filter by %s", cLbl)).Tooltip(i18n.Tf("按%s筛选", "Filter by %s", cLbl)).
							Size(20, 20).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
							Border(0, ui.Transparent).Background(ui.Transparent)
						cb.Children(func() {
							sz := float32(10)
							bdrW := float32(0)
							bdrCol := ui.Transparent
							if active {
								sz = 12
								bdrW = 1.5
								bdrCol = t.Text
							} else if cb.Hovered() {
								sz = 11.5
							}
							ui.Box(c).Size(sz, sz).Radius(999).Background(pdfview.HighlightAccentColor(colName)).Border(bdrW, bdrCol)
						})
						if cb.Clicked() {
							if w.NoteFilterColor == colName {
								w.NoteFilterColor = ""
							} else {
								w.NoteFilterColor = colName
							}
						}
					}
				})
			}
		})

		if isBacklinks {
			if len(w.backlinks) == 0 {
				ui.Column(c).Grow(1).FillWidth().Center().Padding(28).Gap(8).Children(func() {
					ui.Icon(c, icons.Link).FontSize(22).TextColor(faintText.Alpha(0.55))
					ui.Text(c, i18n.T("暂无反向链接", "No Backlinks")).FontSize(fs + 0.5).TextColor(t.TextMuted)
					ui.Text(c, i18n.T("在 Markdown 笔记中点击「引用到笔记」或写入 [[PDF文件名]] 后，将自动显示关联关系。", "Notes referencing this PDF will appear here.")).
						FontSize(fs - 1).TextColor(faintText).TextAlign(ui.Center).LineHeight(1.6)
				})
				return
			}
			ui.Scroll(c.Key("pdf-bl-scroll")).Grow(1).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					for i, item := range w.backlinks {
						m := item
						row := ui.Column(c.Key(fmt.Sprintf("pdf-bl-%d", i))).FillWidth().Padding(10, 14).Gap(4).
							BorderWidth(0, 0, 1, 0).BorderColor(line).Cursor(ui.CursorPointer)
						if row.Hovered() {
							row.Background(hoverBg)
						}
						row.Children(func() {
							ui.Text(c, m.RelPath).FontSize(fs - 0.2).Bold().TextColor(t.Accent).SingleLine()
							ui.Text(c, strings.TrimSpace(m.LineText)).FontSize(fs - 0.8).TextColor(t.TextMuted).SingleLine()
						})
						if row.Clicked() {
							w.jumpToBacklinkMatch(m)
						}
					}
				})
			})
			return
		}

		// 过滤并排序 PDF 批注列表（默认“全部”隐藏无文字评注的纯手写笔迹，避免一次书写刷屏）
		var filtered []pdfannot.Annotation
		for _, it := range ts.Annot.Items {
			if w.NoteFilterColor != "" && pdfannot.NormalizeColor(it.Color) != w.NoteFilterColor {
				continue
			}
			switch w.pdfFilterKind {
			case "markup":
				if it.Type != pdfannot.AnnHighlight {
					continue
				}
			case "object":
				if it.Type != pdfannot.AnnArea && it.Type != pdfannot.AnnPin && it.Type != pdfannot.AnnFreeText {
					continue
				}
			case "ink":
				if it.Type != pdfannot.AnnInk && it.Type != pdfannot.AnnShape {
					continue
				}
			default:
				if it.Type == pdfannot.AnnInk && strings.TrimSpace(it.Body) == "" {
					continue
				}
			}
			filtered = append(filtered, it)
		}
		pageOrder := make(map[string]int, len(ts.Annot.PageEdits))
		for i, op := range ts.Annot.PageEdits {
			pageOrder[op.PageUID] = i
		}
		pdfannot.SortItems(filtered, pageOrder)

		if len(filtered) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Padding(28).Gap(8).Children(func() {
				ui.Icon(c, icons.Comment).FontSize(22).TextColor(faintText.Alpha(0.55))
				ui.Text(c, i18n.T("暂无 PDF 批注", "No PDF Annotations")).FontSize(fs + 0.5).TextColor(t.TextMuted)
				ui.Text(c, i18n.T("划选文本即可高亮或加注，\n也可使用手写笔、框选、便签与自由文本。", "Select text to highlight or annotate,\nor use pen, area clip, pin, and free text.")).
					FontSize(fs - 1).TextColor(faintText).TextAlign(ui.Center).LineHeight(1.6)
			})
			return
		}

		ui.Scroll(c.Key("pdf-ann-list-scroll")).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for _, item := range filtered {
					it := item
					accent := pdfview.HighlightAccentColor(it.Color)
					active := ts.ActiveAnnID == it.ID
					editing := w.pdfEditingAnnID == it.ID && w.pdfNoteEditor != nil
					pgNum := ts.PageIndexOfUID(it.PageUID) + 1

					card := ui.Row(c.Key("pdf-ann-card-"+it.ID)).FillWidth().AlignItems(ui.Stretch).
						BorderWidth(0, 0, 1, 0).BorderColor(line)
					if active || editing {
						if cfg.GlassEffect {
							card.Background(liquidglass.FillStrong(t.Dark))
						} else {
							card.Background(t.Background)
						}
					} else if card.Hovered() {
						card.Background(hoverBg)
					}
					if editing && !w.pdfNoteNeedFocus && card.PressedOutside() {
						w.commitPDFNoteEdit(tab)
						editing = false
						for _, cur := range ts.Annot.Items {
							if cur.ID == it.ID {
								it.Body = cur.Body
								break
							}
						}
					}

					card.Children(func() {
						barCol := ui.Transparent
						if active || editing {
							barCol = accent
						}
						ui.Box(c).Width(2.5).FillHeight().Background(barCol)

						ui.Column(c).Grow(1).MinWidth(0).Padding(11, 13, 11, 12).Gap(5).Children(func() {
							ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
								dotBtn := ui.Button(c.Key("pdf-dot-"+it.ID), "").KeepFocus().
									Label(i18n.T("切换批注颜色", "Cycle Annotation Color")).Tooltip(i18n.T("点击切换高亮颜色", "Click to cycle color")).
									Size(16, 16).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
									Border(0, ui.Transparent).Background(ui.Transparent)
								dotBtn.Children(func() { ui.Box(c).Size(8.5, 8.5).Radius(999).Background(accent) })
								if dotBtn.Clicked() {
									nextColor := pdfannot.AllColors[0]
									for idx, cn := range pdfannot.AllColors {
										if cn == pdfannot.NormalizeColor(it.Color) {
											nextColor = pdfannot.AllColors[(idx+1)%len(pdfannot.AllColors)]
											break
										}
									}
									ts.SetAnnotationColor(it.ID, nextColor)
								}

								badgeBg := t.Surface
								if cfg.GlassEffect {
									badgeBg = liquidglass.FillSubtle(t.Dark)
								}
								ui.Text(c, pdfAnnTypeName(it)).FontSize(fs - 1.2).Padding(1, 5).Radius(4).
									Background(badgeBg).TextColor(t.TextMuted)
								ui.Text(c, fmt.Sprintf("p.%d", pgNum)).FontSize(fs - 1).Bold().TextColor(t.Accent)
								ui.Spacer(c)

								qBtn := ui.Button(c.Key("pdf-card-q-"+it.ID), "").KeepFocus().
									Label(i18n.T("引用到笔记", "Quote to Notes")).Tooltip(i18n.T("引用到笔记", "Quote to Notes")).
									Size(22, 22).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
									Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
								if qBtn.Hovered() {
									qBtn.Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
								}
								qBtn.Children(func() { ui.Icon(c, icons.QuoteToNote).FontSize(13) })
								if qBtn.Clicked() {
									w.commitPDFNoteEdit(tab)
									ts.CommitPopoverNoteEdit()
									body := it.Body
									for _, cur := range ts.Annot.Items {
										if cur.ID == it.ID {
											body = cur.Body
											break
										}
									}
									w.QuotePDFToMarkdown(ts.Path, pgNum, it.Quote, body)
								}

								dBtn := ui.Button(c.Key("pdf-card-d-"+it.ID), "").KeepFocus().
									Label(i18n.T("删除", "Delete")).Tooltip(i18n.T("删除批注", "Delete")).
									Size(22, 22).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
									Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
								if dBtn.Hovered() {
									dBtn.Background(t.Danger.Alpha(0.14)).TextColor(t.Danger)
								}
								dBtn.Children(func() { ui.Icon(c, icons.Trash).FontSize(13) })
								if dBtn.Clicked() {
									if w.pdfEditingAnnID == it.ID {
										w.pdfEditingAnnID = ""
										w.pdfNoteEditor = nil
									}
									ts.DeleteAnnotation(it.ID)
								}
							})

							if q := strings.Join(strings.Fields(it.Quote), " "); q != "" {
								if r := []rune(q); len(r) > 160 {
									q = string(r[:160]) + "…"
								}
								ui.Row(c).FillWidth().Padding(2, 0, 2, 8).BorderWidth(0, 0, 0, 2).BorderColor(accent).Children(func() {
									ui.Text(c, q).FontSize(fs - 0.8).TextColor(t.TextMuted).LineHeight(1.45).Grow(1).MinWidth(0)
								})
							}

							edBg := t.Surface
							if cfg.GlassEffect {
								edBg = liquidglass.FillSubtle(t.Dark)
							}
							w.renderNoteBody(c, w.pdfNoteView(tab, it, editing, w.pdfNoteRenderOpts(cfg, ts.Path, fs+0.5), edTheme, edBg), fs, line, hoverBg, faintText)
						})
					})
					if card.Clicked() && !editing && w.pdfEditingAnnID != it.ID {
						ts.FlashAnnotation(it.ID)
					}
				}
			})
		})
	})
}

func pdfMeaningfulNoteCount(items []pdfannot.Annotation) int {
	n := 0
	for _, it := range items {
		if it.Type == pdfannot.AnnInk && strings.TrimSpace(it.Body) == "" {
			continue
		}
		n++
	}
	return n
}

func pdfAnnTypeName(it pdfannot.Annotation) string {
	switch it.Type {
	case pdfannot.AnnHighlight:
		switch it.Style {
		case pdfannot.StyleUnderline:
			return i18n.T("下划线", "Underline")
		case pdfannot.StyleWavy:
			return i18n.T("波浪线", "Wavy")
		case pdfannot.StyleStrike:
			return i18n.T("删除线", "Strike")
		default:
			return i18n.T("高亮", "Highlight")
		}
	case pdfannot.AnnArea:
		return i18n.T("框选", "Clip")
	case pdfannot.AnnPin:
		return i18n.T("便签", "Pin")
	case pdfannot.AnnInk:
		return i18n.T("手写", "Ink")
	case pdfannot.AnnShape:
		return i18n.T("图形", "Shape")
	case pdfannot.AnnFreeText:
		return i18n.T("自由文本", "Text")
	default:
		return i18n.T("批注", "Note")
	}
}

func parsePDFPageAnchor(anchor string) (int, bool) {
	a := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(anchor, "#")))
	if a == "" {
		return 0, false
	}
	a = strings.TrimPrefix(a, "page=")
	a = strings.TrimPrefix(a, "p.")
	a = strings.TrimPrefix(a, "p=")
	if amp := strings.IndexByte(a, '&'); amp >= 0 {
		a = a[:amp]
	}
	n, err := strconv.Atoi(strings.TrimSpace(a))
	if err != nil || n <= 0 {
		return 0, false
	}
	return n - 1, true
}

func (w *WindowController) jumpToPDFPageInPane(absPDFPath string, pageIdx int) bool {
	clean := filepath.Clean(absPDFPath)
	for pIdx, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for tIdx, tab := range pane.Tabs {
			if tab != nil && tab.IsPDF && tab.PDF != nil && strings.EqualFold(filepath.Clean(tab.PDF.Path), clean) {
				pane.ActiveIdx = tIdx
				w.ActivePane = pIdx
				w.syncActivePointers()
				tab.PDF.JumpToPage(pageIdx)
				return true
			}
		}
	}
	return false
}

func (w *WindowController) assemblePDFNoteBody(draft string) string {
	var parts []string
	for _, s := range []string{w.pdfNotePrefix, strings.ReplaceAll(draft, "\r\n", "\n"), w.pdfNoteSuffix} {
		if t := strings.TrimSpace(s); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (w *WindowController) pdfNoteRenderOpts(cfg config.Config, pdfPath string, size float32) livepreview.MarkdownNoteRenderOpts {
	return livepreview.MarkdownNoteRenderOpts{
		FontFamily:    fonts.BuildFontStack(cfg.FontFamily, cfg.FontFallbacks, livepreview.ProseFont),
		FontSize:      size,
		BaseDir:       filepath.Dir(pdfPath),
		ThemeSpec:     w.themeSpec,
		OnOpenLink:    w.OpenMarkdownLink,
		OnAssetLoaded: func() { w.runOnUI(func() { w.assetEpoch++ }) },
	}
}

func (w *WindowController) savePDFNoteImage(pdfPath string, data []byte) (string, string, error) {
	return w.saveImageBytesForPath(strings.TrimSpace(pdfPath), data, "note")
}

// pdfNoteView 组装 PDF 批注抽屉的共用正文视图（渲染与编辑逻辑见 note_body.go）。
func (w *WindowController) pdfNoteView(tab *EditorTab, it pdfannot.Annotation, editing bool, opts livepreview.MarkdownNoteRenderOpts, edTheme *editor.Theme, edBg ui.Color) noteBodyView {
	ts := tab.PDF
	return noteBodyView{
		Key:       "pdf-" + it.ID,
		Body:      it.Body,
		Editing:   editing,
		Prefix:    w.pdfNotePrefix,
		Suffix:    w.pdfNoteSuffix,
		Editor:    w.pdfNoteEditor,
		NeedFocus: &w.pdfNoteNeedFocus,
		Opts:      opts,
		EdTheme:   edTheme,
		EdBg:      edBg,
		BaseDir:   opts.BaseDir,
		Empty:     i18n.T("点击此处添加评注…", "Click to add comment…"),
		Begin: func(idx int) {
			ts.FlashAnnotation(it.ID)
			w.startPDFDrawerNoteEditBlock(it.ID, idx)
		},
		Commit:    func() { w.commitPDFNoteEdit(tab) },
		Changed:   func() { w.syncPDFNoteDraftLive(tab) },
		SaveImage: func(data []byte) (string, string, error) { return w.savePDFNoteImage(ts.Path, data) },
	}
}