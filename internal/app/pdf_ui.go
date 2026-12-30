package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Liubruh/mdMygo/internal/annotbar"
	"github.com/Liubruh/mdMygo/internal/colorpicker"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/notepopover"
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
func (h *pdfDocHost) Set(string)      {}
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
	SyncMemoryLimit(true)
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
	ts.OnBeforeCommitPopoverNote = func() {
		rt := w.pdfPopRT(ts)
		rt.FlushBeforeCommit(ts.PopNoteEditor)
		rt.Clear()
	}
	ts.OnRenderPopoverBody = func(c *ui.Context, target pdfannot.Annotation, fs float32, line, hoverBg, faintText ui.Color) {
		cfg := w.currentConfig()
		t := c.Theme()
		rt := w.pdfPopRT(ts)
		editing := ts.PopNoteEditingID == target.ID && ts.PopNoteEditor != nil
		beginAt := func(lineIdx int, isMath bool) {
			for _, cur := range ts.Annot.Items {
				if cur.ID != target.ID {
					continue
				}
				body := ensureTrailingNoteLine(cur.Body, lineIdx)
				ts.PopNotePrefix = ""
				ts.PopNoteSuffix = ""
				ts.PopNoteEditingID = target.ID
				rt.ResetForEdit("pop-" + target.ID)
				ts.PopNoteEditor = newNoteEditorStateAt(
					body,
					i18n.T("写下想法，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Write a note (supports Markdown / $math$ / Ctrl+V image)…"),
					lineIdx,
					isMath,
					rt,
				)
				ts.PopNoteNeedFocus = true
				if ts.OnRequestUI != nil {
					ts.OnRequestUI()
				}
				return
			}
		}
		opts := w.pdfNoteRenderOpts(cfg, absPath, fs)
		var edMinH float32
		if ts.EditPop.BodyH > 0 {
			edMinH = max(float32(34), ts.EditPop.BodyH-20)
		}
		v := noteBodyView{
			Key:        "pop-" + target.ID,
			Body:       target.Body,
			Editing:    editing,
			Editor:     ts.PopNoteEditor,
			NeedFocus:  &ts.PopNoteNeedFocus,
			RT:         rt,
			Opts:       opts,
			EdTheme:    EditorTheme(w.themeSpec, t),
			EditorMinH: edMinH,
			BaseDir:    opts.BaseDir,
			Empty:      i18n.T("+ 点击此处添加文字批注…", "+ Click to add a note…"),
			BeginAt:    beginAt,
			Commit: func() {
				ts.CommitPopoverNoteEdit()
				rt.Clear()
			},
			Changed:   ts.SyncPopoverNoteDraft,
			SaveImage: func(data []byte) (string, string, error) { return w.savePDFNoteImage(ts.Path, data) },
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
	delete(w.pdfPopNoteRTs, closing.PDF)
	closing.PDF.Close()
	closing.PDF = nil
	w.scheduleMemoryReclaimWithPDF(false, w.hasAnyOpenPDFTab())
}

func (w *WindowController) pdfPopRT(ts *pdfview.TabState) *noteEditRuntime {
	if ts == nil {
		return nil
	}
	if w.pdfPopNoteRTs == nil {
		w.pdfPopNoteRTs = make(map[*pdfview.TabState]*noteEditRuntime)
	}
	rt := w.pdfPopNoteRTs[ts]
	if rt == nil {
		rt = &noteEditRuntime{}
		w.pdfPopNoteRTs[ts] = rt
	}
	return rt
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
	w.startPDFDrawerNoteEditAtLine(annID, -1, false)
}

func (w *WindowController) startPDFDrawerNoteEditBlock(annID string, blockIdx int) {
	if blockIdx < 0 {
		w.startPDFDrawerNoteEditAtLine(annID, -1, false)
		return
	}
	targetLine := 0
	isMath := false
	if tab := w.activeTab(); tab != nil && tab.IsPDF && tab.PDF != nil {
		for _, it := range tab.PDF.Annot.Items {
			if it.ID == annID {
				blocks := livepreview.SplitNoteBlocks(it.Body)
				if blockIdx >= len(blocks) {
					blockIdx = len(blocks) - 1
				}
				if blockIdx > 0 {
					targetLine = strings.Count(livepreview.JoinNoteBlocks(blocks[:blockIdx]), "\n") + 2
				}
				isMath = blocks[blockIdx].Kind == livepreview.NoteBlockMath
				break
			}
		}
	}
	w.startPDFDrawerNoteEditAtLine(annID, targetLine, isMath)
}

func (w *WindowController) startPDFDrawerNoteEditAtLine(annID string, lineIdx int, isMath bool) {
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
				body := ensureTrailingNoteLine(it.Body, lineIdx)
				w.pdfNotePrefix, w.pdfNoteSuffix = "", ""
				w.pdfDrawerNoteRT.ResetForEdit("pdf-" + it.ID)
				w.pdfNoteEditor = newNoteEditorStateAt(
					body,
					i18n.T("写下想法，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Write a note (supports Markdown / $math$ / Ctrl+V image)…"),
					lineIdx,
					isMath,
					&w.pdfDrawerNoteRT,
				)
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
	w.pdfDrawerNoteRT.FlushBeforeCommit(w.pdfNoteEditor)
	body := ""
	if w.pdfNoteEditor != nil && w.pdfNoteEditor.Buffer != nil {
		body = w.assemblePDFNoteBody(w.pdfNoteEditor.Buffer.String())
	}
	w.pdfDrawerNoteRT.Clear()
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
	isBacklinks, curTab, drawerDir := w.resolveRightDrawerDir()
	meaningfulCount := pdfMeaningfulNoteCount(ts.Annot.Items)

	drawerCol := ui.Column(c.Key("pdf-annotation-drawer")).Width(drawerW).FillHeight().Shrink(0).
		Clip().Transition(uianim.DrawerSlideRight())
	if cfg.GlassEffect {
		liquidglass.ApplyAcrylicDrawer(drawerCol, t, w.lastVibrant, 16)
	} else {
		drawerCol.Background(panelBg)
	}
	w.rightDrawerHasFocus = drawerCol.FocusWithin()
	drawerCol.Children(func() {
		// 1. Minimalist single-row drawer header: compact Notes / Backlinks pill and close button
		ui.Row(c).FillWidth().Shrink(0).Padding(8, 10).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(line).DragWindow().Children(func() {
			renderRightDrawerMainTabs(
				c, "pdf-ann", fs, cfg.GlassEffect, line, hoverBg, pillTrackBg, activePillShadow,
				meaningfulCount, len(w.backlinks), isBacklinks,
				func(next string) { w.RightDrawerTab = next },
			)
			ui.Spacer(c)
			closeBtn := ui.Box(c.Key("pdf-ann-close")).Role(ui.RoleButton).KeepFocus().Shrink(0).
				Label(i18n.T("收起批注栏", "Close Panel")).Tooltip(i18n.T("收起批注栏", "Close Panel")).
				Size(32, 32).Radius(8).Center().Cursor(ui.CursorPointer).
				Background(ui.Transparent)
			closeCol := t.TextMuted
			if closeBtn.Hovered() {
				closeBtn.Background(hoverBg)
				closeCol = t.Text
			}
			closeBtn.Children(func() { ui.Icon(c, icons.BenchoX).FontSize(16.5).TextColor(closeCol) })
			if closeBtn.Clicked() {
				w.commitPDFNoteEdit(tab)
				w.AnnotationPanelOpen = false
			}
		})

		ui.Box(c.Key("pdf-ann-drawer-stage")).Grow(1).FillWidth().Clip().
			ChildExit(uianim.TabSlideXExit(drawerDir)).Children(func() {
			ui.Column(c.Key("pdf-ann-pane-" + curTab)).Absolute().Fill().
				Transition(uianim.TabSlideX(drawerDir)).Children(func() {
				if isBacklinks {
					if len(w.backlinks) == 0 {
						renderDrawerEmptyState(c, icons.BenchoLink, i18n.T("暂无反向链接", "No Backlinks"), fs, faintText)
						return
					}
					renderDrawerBacklinksList(c, "pdf-bl-scroll", "pdf-bl", fs, line, hoverBg, faintText, w.backlinks, w.jumpToBacklinkMatch)
					return
				}

				// 过滤并排序 PDF 批注列表（隐藏无文字评注的纯手写笔迹，避免一次书写刷屏）
				var filtered []pdfannot.Annotation
				for _, it := range ts.Annot.Items {
					if it.Type == pdfannot.AnnInk && strings.TrimSpace(it.Body) == "" {
						continue
					}
					filtered = append(filtered, it)
				}
				pageOrder := make(map[string]int, len(ts.Annot.PageEdits))
				for i, op := range ts.Annot.PageEdits {
					pageOrder[op.PageUID] = i
				}
				pdfannot.SortItems(filtered, pageOrder)

				if len(filtered) == 0 {
					renderDrawerEmptyState(c, icons.BenchoMessage, i18n.T("暂无 PDF 批注", "No PDF Annotations"), fs, faintText)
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
							cardHovered := card.Hovered()
							if active || editing {
								if cfg.GlassEffect {
									card.Background(liquidglass.FillStrong(t.Dark))
								} else {
									card.Background(t.Background)
								}
							} else if cardHovered {
								card.Background(hoverBg)
							}
							if editing && !w.pdfNoteNeedFocus && !(w.pdfColorPicker.Open && w.pdfColorPopID == it.ID) && card.PressedOutside() {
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
								ui.Box(c).Width(2.5).Background(barCol).Shrink(0)

								ui.Column(c).Grow(1).MinWidth(0).Padding(11, 13, 5, 12).Gap(5).Children(func() {
									ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Height(24).Children(func() {
										dotBtn := ui.Button(c.Key("pdf-dot-"+it.ID), "").KeepFocus().
											Label(i18n.T("切换批注颜色", "Change Annotation Color")).Tooltip(i18n.T("点击切换高亮颜色", "Click to change color")).
											Size(20, 20).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
											Border(0, ui.Transparent).Background(ui.Transparent)
										dotBtn.Children(func() {
											sz := float32(8.5)
											if dotBtn.Hovered() {
												sz = 10.5
											}
											ui.Box(c).Size(sz, sz).Radius(999).Background(accent)
										})
										if dotBtn.Clicked() {
											if w.pdfColorPicker.Open && w.pdfColorPopID == it.ID {
												w.pdfColorPicker.Reset()
												w.pdfColorPopID = ""
											} else {
												w.pdfColorPopID = it.ID
												w.pdfColorPicker.Open = true
												w.pdfColorPicker.SyncColor(accent)
											}
										}
										if w.pdfColorPicker.Open && w.pdfColorPopID == it.ID {
											annID := it.ID
											normCol := pdfannot.NormalizeColor(it.Color)
											colorpicker.RenderPopover(c, dotBtn, &w.pdfColorPicker, colorpicker.Options{
												Key:           "pdf-cp-" + annID,
												Title:         i18n.T("批注颜色", "Highlight Color"),
												CurrentValue:  normCol,
												CurrentColor:  accent,
												Swatches:      annotbar.PresetSwatches(),
												CloseOnSwatch: true,
												GlassEffect:   cfg.GlassEffect,
												DarkSurface:   t.Dark,
												OnCommit: func(val string, _ ui.Color, hex string) {
													next := val
													if next == "" {
														next = hex
													}
													ts.SetAnnotationColor(annID, next)
													if annotbar.IsPresetColor(next) {
														w.pdfColorPicker.Reset()
														w.pdfColorPopID = ""
													}
												},
											})
										}

										typeLabel := pdfAnnTypeName(it)
										ui.Box(c).Size(16, 16).Center().Shrink(0).Label(typeLabel).Tooltip(typeLabel).Children(func() {
											ui.Icon(c, pdfAnnTypeIcon(it)).FontSize(fs - 0.5).TextColor(t.TextMuted)
										})
										ui.Text(c, fmt.Sprintf("p.%d", pgNum)).FontSize(fonts.UITypeScale(fs).Caption).FontFeatures("tnum").Bold().TextColor(t.Accent).Shrink(0)
										ui.Spacer(c)

										if editing {
											ui.Text(c, i18n.T("自动保存 · Esc 退出", "Auto-saved · Esc to exit")).
												FontSize(fonts.UITypeScale(fs).Micro).TextColor(faintText).SingleLine().Ellipsis("…").MinWidth(0)
										}

										ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
											if cardHovered || active || editing {
												qBtn := ui.Button(c.Key("pdf-card-q-"+it.ID), "").KeepFocus().
													Label(i18n.T("引用到笔记", "Quote to Notes")).Tooltip(i18n.T("引用到笔记", "Quote to Notes")).
													Size(24, 24).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
													Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
												if qBtn.Hovered() {
													qBtn.Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
												}
												qBtn.Children(func() { ui.Icon(c, icons.QuoteToNote).FontSize(14.5) })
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
													Size(24, 24).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
													Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
												if dBtn.Hovered() {
													dBtn.Background(t.Danger.Alpha(0.14)).TextColor(t.Danger)
												}
												dBtn.Children(func() { ui.Icon(c, icons.BenchoTrash).FontSize(14.5) })
												if dBtn.Clicked() {
													if w.pdfEditingAnnID == it.ID {
														w.pdfDrawerNoteRT.Clear()
														w.pdfEditingAnnID = ""
														w.pdfNoteEditor = nil
													}
													ts.DeleteAnnotation(it.ID)
												}
											}
										})
									})

									if q := strings.Join(strings.Fields(it.Quote), " "); q != "" {
										if r := []rune(q); len(r) > 160 {
											q = string(r[:160]) + "…"
										}
										ui.Row(c).FillWidth().Padding(2, 0, 2, 8).BorderWidth(0, 0, 0, 2).BorderColor(accent).Children(func() {
											ui.Text(c, q).FontSize(fs - 0.8).TextColor(t.TextMuted).LineHeight(1.45).Grow(1).MinWidth(0)
										})
									}

									w.renderNoteBody(c, w.pdfNoteView(tab, it, editing, w.pdfNoteRenderOpts(cfg, ts.Path, fs+0.5), edTheme), fs, line, hoverBg, faintText)
								})
							})
							if card.Clicked() && !editing && w.pdfEditingAnnID != it.ID {
								ts.FlashAnnotation(it.ID)
							}
						}
					})
				})
			})
		})
	})
}

func pdfAnnTypeIcon(it pdfannot.Annotation) *ui.SVG {
	switch it.Type {
	case pdfannot.AnnHighlight:
		switch it.Style {
		case pdfannot.StyleUnderline:
			return icons.TextUnderline
		case pdfannot.StyleWavy:
			return icons.TextWavy
		case pdfannot.StyleStrike:
			return icons.TextStrike
		default:
			return icons.PDFMarkup
		}
	case pdfannot.AnnArea:
		return icons.BenchoSquareDashed
	case pdfannot.AnnPin:
		return icons.PDFPin
	case pdfannot.AnnInk:
		return icons.BenchoPenLine
	case pdfannot.AnnShape:
		return icons.PDFShape
	case pdfannot.AnnFreeText:
		return icons.PDFText
	default:
		return icons.BenchoMessage
	}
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
	return notepopover.AssembleBody(w.pdfNotePrefix, draft, w.pdfNoteSuffix)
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
func (w *WindowController) pdfNoteView(tab *EditorTab, it pdfannot.Annotation, editing bool, opts livepreview.MarkdownNoteRenderOpts, edTheme *editor.Theme) noteBodyView {
	ts := tab.PDF
	return noteBodyView{
		Key:       "pdf-" + it.ID,
		Body:      it.Body,
		Editing:   editing,
		Editor:    w.pdfNoteEditor,
		NeedFocus: &w.pdfNoteNeedFocus,
		RT:        &w.pdfDrawerNoteRT,
		Opts:      opts,
		EdTheme:   edTheme,
		BaseDir:   opts.BaseDir,
		Empty:     i18n.T("点击此处添加评注…", "Click to add comment…"),
		Begin: func(idx int) {
			ts.FlashAnnotation(it.ID)
			w.startPDFDrawerNoteEditBlock(it.ID, idx)
		},
		BeginAt: func(lineIdx int, isMath bool) {
			ts.FlashAnnotation(it.ID)
			w.startPDFDrawerNoteEditAtLine(it.ID, lineIdx, isMath)
		},
		Commit:    func() { w.commitPDFNoteEdit(tab) },
		Changed:   func() { w.syncPDFNoteDraftLive(tab) },
		SaveImage: func(data []byte) (string, string, error) { return w.savePDFNoteImage(ts.Path, data) },
	}
}
