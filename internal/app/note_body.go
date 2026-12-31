package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type noteEditRuntime struct {
	liveUI         *livepreview.InteractiveState
	decBuf         *editor.Buffer
	decVer         uint64
	decAnchor      int
	decHead        int
	decUIRev       uint64
	decDark        bool
	decThemeID     string
	decFont        string
	decFontSize    float32
	decBaseDir     string
	decAssetEp     uint64
	codeBgs        []editor.TextBackground
	readHeights    map[string]float32
	fitPrimeFrames int
}

func (rt *noteEditRuntime) recordReadHeight(key string, h float32) {
	if rt == nil || key == "" || h <= 0 {
		return
	}
	if rt.readHeights == nil {
		rt.readHeights = make(map[string]float32)
	}
	rt.readHeights[key] = h
}

func (rt *noteEditRuntime) readHeight(key string) float32 {
	if rt == nil || rt.readHeights == nil {
		return 0
	}
	return rt.readHeights[key]
}

func (rt *noteEditRuntime) ResetForEdit(_ string) {
	if rt == nil {
		return
	}
	rt.liveUI = livepreview.NewInteractiveState()
	rt.decBuf = nil
	rt.decVer = 0
	rt.decAnchor = 0
	rt.decHead = 0
	rt.decUIRev = 0
	rt.decDark = false
	rt.codeBgs = nil
	rt.fitPrimeFrames = 0
}

func (rt *noteEditRuntime) FlushBeforeCommit(ed *editor.State) {
	if rt == nil || ed == nil || ed.Buffer == nil || rt.liveUI == nil {
		return
	}
	rt.liveUI.ReconcileBuffer(ed.Buffer)
	if livepreview.FlushCodeSessions(ed.Buffer, rt.liveUI) {
		rt.liveUI.ReconcileBuffer(ed.Buffer)
	}
	livepreview.CommitMathEditor(ed.Buffer, rt.liveUI, nil)
	livepreview.CommitTableCell(ed.Buffer, rt.liveUI)
}

func (rt *noteEditRuntime) Clear() {
	if rt == nil {
		return
	}
	rt.liveUI = nil
	rt.decBuf = nil
	rt.codeBgs = nil
	rt.fitPrimeFrames = 0
}

// noteBodyView 描述一条批注正文的统一单编辑器即时渲染视图，
// Markdown 批注抽屉、PDF 批注抽屉与 PDF 悬浮浮层共用同一套渲染、粘贴贴图与插入逻辑。
type noteBodyView struct {
	Key        string
	Body       string
	Editing    bool
	Editor     *editor.State
	NeedFocus  *bool
	RT         *noteEditRuntime
	Opts       livepreview.MarkdownNoteRenderOpts
	EdTheme    *editor.Theme
	BaseDir    string
	Empty      string
	EditorMinH float32
	Begin      func(blockIdx int)
	BeginAt    func(lineIdx int, isMath bool)
	Commit     func()
	Changed    func()
	SaveImage  func(data []byte) (link, name string, err error)
}

func ensureTrailingNoteLine(body string, targetLine int) string {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	if targetLine >= 0 || strings.TrimSpace(normalized) == "" {
		return normalized
	}
	lines := strings.Split(normalized, "\n")
	lastIdx := len(lines) - 1
	lastTrim := strings.TrimSpace(lines[lastIdx])
	if _, _, inMath := livepreview.DisplayMathSpanAt(editor.NewBuffer(normalized), lastIdx); inMath ||
		livepreview.IsStandaloneImageLine(lastTrim) ||
		strings.HasPrefix(lastTrim, "```") ||
		strings.HasPrefix(lastTrim, "~~~") ||
		strings.HasPrefix(lastTrim, "|") {
		normalized += "\n"
	}
	return normalized
}

func newNoteEditorState(body, placeholder string) *editor.State {
	return newNoteEditorStateAt(body, placeholder, -1, false, nil)
}

func newNoteEditorStateAt(body, placeholder string, targetLine int, openMath bool, rt *noteEditRuntime) *editor.State {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	buf := editor.NewBuffer(normalized)
	buf.SetLanguage(editor.LanguageFor("note.md"))
	ed := &editor.State{
		Buffer:         buf,
		SoftWrap:       true,
		FitContent:     true,
		NoScrollbars:   true,
		NoActiveLine:   true,
		NoFolding:      true,
		NoIndentGuides: true,
		LineNumbers:    editor.LineNumbersOff,
		Placeholder:    placeholder,
	}
	if openMath && rt != nil && rt.liveUI != nil && targetLine >= 0 && targetLine < buf.LineCount() {
		if first, last, ok := livepreview.DisplayMathSpanAt(buf, targetLine); ok {
			var parts []string
			for ln := first; ln <= last; ln++ {
				t := strings.TrimSpace(strings.TrimRight(buf.Line(ln), "\r"))
				if first == last {
					t = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "$$"), "$$"))
					if t != "" {
						parts = append(parts, t)
					}
				} else {
					if ln == first {
						t = strings.TrimSpace(strings.TrimPrefix(t, "$$"))
					} else if ln == last {
						t = strings.TrimSpace(strings.TrimSuffix(t, "$$"))
					} else {
						t = strings.TrimRight(buf.Line(ln), "\r")
					}
					if t != "" {
						parts = append(parts, t)
					}
				}
			}
			rt.liveUI.OpenMathEditor(first, strings.TrimSpace(strings.Join(parts, "\n")))
			afterOff := buf.Len()
			if last+1 < buf.LineCount() {
				afterOff = buf.Offset(editor.Pos{Line: last + 1, Col: 0})
			}
			ed.Select(afterOff, afterOff)
			return ed
		}
	}
	if targetLine >= 0 && targetLine < buf.LineCount() {
		lineRaw := strings.TrimRight(buf.Line(targetLine), "\r")
		off := buf.Offset(editor.Pos{Line: targetLine, Col: len(lineRaw)})
		ed.Select(off, off)
		return ed
	}
	ed.Select(buf.Len(), buf.Len())
	return ed
}

func insertIntoNoteEditor(ed *editor.State, snippet string, needFocus *bool) {
	if ed == nil || ed.Buffer == nil {
		return
	}
	b := ed.Buffer
	start, end := b.Len(), b.Len()
	if sels := ed.Selections(); len(sels) > 0 {
		start, end = sels[0].Start(), sels[0].End()
	}
	b.Edit(editor.Edit{Start: start, End: end, Text: snippet})
	caret := start + len(snippet)
	ed.Select(caret, caret)
	if needFocus != nil {
		*needFocus = true
	}
}

func insertImageMarkdownIntoNoteEditor(ed *editor.State, alt, link string, needFocus *bool) {
	if ed == nil || ed.Buffer == nil {
		return
	}
	b := ed.Buffer
	start, end := b.Len(), b.Len()
	if sels := ed.Selections(); len(sels) > 0 {
		start, end = sels[0].Start(), sels[0].End()
	}
	pos := b.Pos(start)
	lineStart := b.Offset(editor.Pos{Line: pos.Line, Col: 0})
	prefix := "\n"
	if start == lineStart {
		prefix = ""
	} else if strings.TrimSpace(b.Slice(lineStart, start)) == "" {
		// Remove whitespace-only indentation so the image does not become an indented code block.
		start = lineStart
		prefix = ""
	}
	snippet := fmt.Sprintf("%s![%s](%s)\n", prefix, alt, link)
	b.Edit(editor.Edit{Start: start, End: end, Text: snippet})
	caret := start + len(snippet)
	ed.Select(caret, caret)
	if needFocus != nil {
		*needFocus = true
	}
}

func (w *WindowController) insertImageBytesIntoNote(ed *editor.State, needFocus *bool, save func([]byte) (string, string, error), data []byte) bool {
	if ed == nil || ed.Buffer == nil || save == nil || len(data) == 0 {
		return false
	}
	applySaved := func(link, name string, err error) bool {
		if err != nil {
			w.notify(i18n.T("保存批注图片失败", "Failed to Save Note Image"), err.Error(), "error")
			return false
		}
		insertImageMarkdownIntoNoteEditor(ed, name, link, needFocus)
		w.assetEpoch++
		w.notify(i18n.T("已粘贴图片到批注", "Image Pasted into Note"), name, "success")
		return true
	}
	if w.Win == nil {
		link, name, err := save(data)
		return applySaved(link, name, err)
	}
	imgCopy := append([]byte(nil), data...)
	go func() {
		link, name, err := save(imgCopy)
		w.runOnUI(func() {
			applySaved(link, name, err)
		})
	}()
	return true
}

func (w *WindowController) pasteImageInto(ed *editor.State, needFocus *bool, save func([]byte) (string, string, error), silentIfEmpty bool) bool {
	if ed == nil || ed.Buffer == nil || save == nil {
		return false
	}
	data, paths := readClipboardImageSource()
	if len(data) > 0 {
		return w.insertImageBytesIntoNote(ed, needFocus, save, data)
	}
	if len(paths) == 0 {
		if !silentIfEmpty {
			w.notify(i18n.T("剪贴板中无图片", "No Image in Clipboard"), i18n.T("请先截图或复制图片后再粘贴到批注中", "Copy an image or screenshot before pasting into a note"), "warning")
		}
		return false
	}
	if w.Win == nil {
		fileData := readFirstImageFileBytes(paths)
		if len(fileData) == 0 {
			if !silentIfEmpty {
				w.notify(i18n.T("剪贴板中无图片", "No Image in Clipboard"), i18n.T("请先截图或复制图片后再粘贴到批注中", "Copy an image or screenshot before pasting into a note"), "warning")
			}
			return false
		}
		return w.insertImageBytesIntoNote(ed, needFocus, save, fileData)
	}
	pathsCopy := append([]string(nil), paths...)
	go func() {
		fileData := readFirstImageFileBytes(pathsCopy)
		if len(fileData) == 0 {
			if !silentIfEmpty {
				w.runOnUI(func() {
					w.notify(i18n.T("剪贴板中无图片", "No Image in Clipboard"), i18n.T("请先截图或复制图片后再粘贴到批注中", "Copy an image or screenshot before pasting into a note"), "warning")
				})
			}
			return
		}
		link, name, err := save(fileData)
		w.runOnUI(func() {
			if err != nil {
				w.notify(i18n.T("保存批注图片失败", "Failed to Save Note Image"), err.Error(), "error")
				return
			}
			insertImageMarkdownIntoNoteEditor(ed, name, link, needFocus)
			w.assetEpoch++
			w.notify(i18n.T("已粘贴图片到批注", "Image Pasted into Note"), name, "success")
		})
	}()
	return true
}

func (w *WindowController) pickImageInto(ed *editor.State, needFocus *bool, baseDir string, after func()) {
	if ed == nil || ed.Buffer == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: w.window(),
			Title:  i18n.T("选择要插入批注的本地图片", "Select Image to Insert into Note"),
			Filters: []mygo.FileFilter{
				{Name: i18n.T("图片文件", "Image Files"), Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp", "svg"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		imgPath := paths[0]
		w.runOnUI(func() {
			if ed == nil || ed.Buffer == nil {
				return
			}
			link := imgPath
			if baseDir != "" {
				if rel, e := filepath.Rel(baseDir, imgPath); e == nil && !strings.HasPrefix(rel, "..") {
					link = filepath.ToSlash(rel)
				}
			}
			alt := strings.TrimSuffix(filepath.Base(imgPath), filepath.Ext(imgPath))
			insertImageMarkdownIntoNoteEditor(ed, alt, link, needFocus)
			if after != nil {
				after()
			}
		})
	}()
}

func guardNoteEditorFitContent(edEl ui.Element, ed *editor.State, rt *noteEditRuntime, key string) {
	if rt == nil || ed == nil || ed.Buffer == nil {
		return
	}
	if rt.fitPrimeFrames < 2 {
		if h := rt.readHeight(key); h > 0 {
			edEl.Height(h)
		}
	}
	edEl.DrawOver(func(p *ui.Painter, _ ui.Rect) {
		if rt.fitPrimeFrames < 2 {
			rt.fitPrimeFrames++
			p.AnimationFrame()
		}
	})
}

func (w *WindowController) renderNoteBody(c *ui.Context, v noteBodyView, fs float32, line, hoverBg, faintText ui.Color) {
	t := c.Theme()
	noteFS := v.Opts.FontSize
	if noteFS <= 0 {
		noteFS = fs
	}
	fontFamily := strings.TrimSpace(v.Opts.FontFamily)
	if fontFamily == "" {
		fontFamily = livepreview.ProseFont
	}
	lhPx, lhMul := livepreview.RoundedLineMetrics(noteFS, 1.60)
	callBeginAt := func(ln int, isMath bool) {
		if v.BeginAt != nil {
			v.BeginAt(ln, isMath)
		} else if v.Begin != nil {
			v.Begin(max(0, ln))
		}
	}

	if !v.Editing || v.Editor == nil || v.Editor.Buffer == nil {
		ui.Column(c.Key("note-read-wrap-" + v.Key)).FillWidth().Gap(0).Children(func() {
			if strings.TrimSpace(v.Body) == "" {
				placeholder := v.Empty
				if placeholder == "" {
					placeholder = i18n.T("点击直接写批注，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Click to write note (supports Markdown / $math$ / Ctrl+V image)…")
				}
				box := ui.Box(c.Key("note-empty-"+v.Key)).FillWidth().Padding(0, 4, 0, 8).Cursor(ui.CursorText)
				box.Children(func() {
					ui.Text(c, placeholder).Font(fontFamily).FontSize(noteFS - 0.5).FixedLineHeight(lhPx).TextColor(faintText).FillWidth()
				})
				if box.Clicked() {
					callBeginAt(-1, false)
				}
				ui.Box(c.Key("note-tail-" + v.Key)).FillWidth().Height(6).Cursor(ui.CursorText)
				return
			}

			var pendingClick bool
			var clickLine int
			var clickMath bool
			readBox := ui.Box(c.Key("note-lp-"+v.Key)).FillWidth().Padding(0, 4, 0, 8).Cursor(ui.CursorText)
			if v.RT != nil {
				readBox.DrawOver(func(_ *ui.Painter, r ui.Rect) {
					if r.H > 0 {
						v.RT.recordReadHeight(v.Key, r.H)
					}
				})
			}
			readBox.Children(func() {
				o := v.Opts
				o.FontFamily = fontFamily
				o.FontSize = noteFS
				o.KeyPrefix = "note-md-" + v.Key
				o.OnOpenLightbox = w.openImageLightbox
				livepreview.RenderMarkdownNoteInteractive(c, v.Body, o, func(ln int, isMath bool) {
					pendingClick = true
					clickLine = ln
					clickMath = isMath
				})
			})
			if !pendingClick && readBox.Clicked() {
				pendingClick = true
				clickLine = -1
				clickMath = false
			}
			tailBox := ui.Box(c.Key("note-tail-" + v.Key)).FillWidth().Height(6).Cursor(ui.CursorText)
			if tailBox.Clicked() {
				pendingClick = true
				clickLine = -1
				clickMath = false
			}
			if pendingClick {
				callBeginAt(clickLine, clickMath)
			}
		})
		return
	}

	rt := v.RT
	var uiState *livepreview.InteractiveState
	if rt != nil {
		if v.Editor != nil && rt.decBuf != nil && rt.decBuf != v.Editor.Buffer {
			rt.ResetForEdit(v.Key)
		}
		if rt.liveUI == nil {
			rt.liveUI = livepreview.NewInteractiveState()
		}
		rt.liveUI.CompactMode = true
		uiState = rt.liveUI
	}

	ed := v.Editor
	noteTheme := livepreview.BuildNoteEditorTheme(v.Opts.ThemeSpec, t)
	ed.Font = ui.Font{Family: fontFamily, Size: noteFS}
	ed.LineHeight = lhMul
	ed.Theme = noteTheme
	ed.SoftWrap = true
	ed.FitContent = true
	ed.NoScrollbars = true
	ed.NoActiveLine = true
	ed.NoFolding = true
	ed.NoIndentGuides = true
	ed.LineNumbers = editor.LineNumbersOff

	applyNoteDec := func() {
		dec := livepreview.Compute(ed, livepreview.Options{
			FontFamily:     fontFamily,
			BaseFontSize:   noteFS,
			CompactNote:    true,
			BaseDir:        v.BaseDir,
			ThemeSpec:      v.Opts.ThemeSpec,
			EditorTheme:    noteTheme,
			UIState:        uiState,
			OnModify:       v.Changed,
			OnOpenLink:     v.Opts.OnOpenLink,
			OnAssetLoaded:  v.Opts.OnAssetLoaded,
			OnOpenLightbox: w.openImageLightbox,
		})
		ed.SetReplacements(dec.Replacements)
		ed.SetBlocks(dec.Blocks)
		ed.SetLineStyles(dec.LineStyles)
		ed.TextBackgrounds = nil
		if rt != nil {
			rt.codeBgs = dec.TextBackgrounds
		}
	}

	if rt != nil {
		curVer := ed.Buffer.Version()
		curSel := ed.Selection()
		var curUIRev uint64
		if uiState != nil {
			curUIRev = uiState.Rev
		}
		if rt.decBuf != ed.Buffer || curVer != rt.decVer || curSel.Anchor != rt.decAnchor || curSel.Head != rt.decHead ||
			curUIRev != rt.decUIRev || t.Dark != rt.decDark || v.Opts.ThemeSpec.ID != rt.decThemeID ||
			fontFamily != rt.decFont || noteFS != rt.decFontSize || v.BaseDir != rt.decBaseDir || w.assetEpoch != rt.decAssetEp {
			applyNoteDec()
			rt.decBuf = ed.Buffer
			rt.decVer = curVer
			rt.decAnchor = curSel.Anchor
			rt.decHead = curSel.Head
			rt.decUIRev = curUIRev
			rt.decDark = t.Dark
			rt.decThemeID = v.Opts.ThemeSpec.ID
			rt.decFont = fontFamily
			rt.decFontSize = noteFS
			rt.decBaseDir = v.BaseDir
			rt.decAssetEp = w.assetEpoch
		}
	} else {
		applyNoteDec()
	}

	ed.OnInput = func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputCommand && (ev.Text == "paste" || ev.Text == "pasteAndMatchStyle") {
			if strings.TrimSpace(readClipboardText()) == "" {
				if w.pasteImageInto(ed, v.NeedFocus, v.SaveImage, true) {
					return true
				}
			}
			return false
		}
		if ev.Kind != ui.InputKeyDown {
			return false
		}
		if ev.Key == ui.KeyEscape {
			if uiState != nil && uiState.MathLine >= 0 {
				uiState.CloseMathEditor()
				uiState.NeedMainEditorFocus = true
				c.AnimationFrame()
				return true
			}
			if rt != nil {
				rt.FlushBeforeCommit(ed)
			}
			if v.Commit != nil {
				v.Commit()
			}
			return true
		}
		if ev.Key == ui.KeyEnter && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
			if rt != nil {
				rt.FlushBeforeCommit(ed)
			}
			if v.Commit != nil {
				v.Commit()
			}
			return true
		}
		if ev.Key == ui.KeyV && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 && (ev.Mods&ui.Alt) == 0 {
			if (ev.Mods & ui.Shift) != 0 {
				w.pasteImageInto(ed, v.NeedFocus, v.SaveImage, false)
				return true
			}
			if strings.TrimSpace(readClipboardText()) == "" {
				if w.pasteImageInto(ed, v.NeedFocus, v.SaveImage, true) {
					return true
				}
			}
		}
		if ev.Mods == 0 && (ev.Key == ui.KeyDown || ev.Key == ui.KeyUp) {
			handled, modified := livepreview.SkipNonEditableBlockVertical(ed, ev.Key == ui.KeyDown, true)
			if modified && v.Changed != nil {
				v.Changed()
			}
			if handled {
				return true
			}
		}
		if ev.Mods == 0 && (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) {
			if livepreview.DeleteInlineBoundary(ed, ev.Key == ui.KeyDelete) {
				if v.Changed != nil {
					v.Changed()
				}
				return true
			}
		}
		if ev.Mods == 0 && ev.Key == ui.KeyEnter {
			sels := ed.Selections()
			if len(sels) == 1 && sels[0].Start() == sels[0].End() {
				b := ed.Buffer
				off := sels[0].Head
				pos := b.Pos(off)
				curLine := pos.Line
				if _, mLast, ok := livepreview.DisplayMathSpanAt(b, curLine); ok {
					if mLast+1 >= b.LineCount() {
						b.Edit(editor.Edit{Start: b.Len(), End: b.Len(), Text: "\n"})
						ed.Select(b.Len(), b.Len())
					} else if strings.TrimSpace(strings.TrimRight(b.Line(mLast+1), "\r")) != "" {
						nextOff := b.Offset(editor.Pos{Line: mLast + 1, Col: 0})
						b.Edit(editor.Edit{Start: nextOff, End: nextOff, Text: "\n"})
						ed.Select(nextOff, nextOff)
					} else {
						nextOff := b.Offset(editor.Pos{Line: mLast + 1, Col: 0})
						ed.Select(nextOff, nextOff)
					}
					if v.Changed != nil {
						v.Changed()
					}
					return true
				}
				if livepreview.PrepareEnterInInlineWrappers(ed) {
					if v.Changed != nil {
						v.Changed()
					}
					return true
				}
				curLineRaw := strings.TrimRight(b.Line(curLine), "\r")
				curLineTrim := strings.TrimSpace(curLineRaw)
				if pos.Col == len(curLineRaw) && !isInsideUnclosedFenceBefore(b, curLine, ed.TabSize) && !isInsideUnclosedMathBefore(b, curLine) {
					if curLineTrim == "$$" {
						b.Edit(editor.Edit{Start: off, End: off, Text: "\n\n$$\n"})
						afterOff := b.Offset(editor.Pos{Line: curLine + 3, Col: 0})
						ed.Select(afterOff, afterOff)
						if uiState != nil {
							uiState.OpenMathEditor(curLine, "")
						}
						if v.Changed != nil {
							v.Changed()
						}
						c.AnimationFrame()
						return true
					}
					if marker, fenceLen, lang, isFence := livepreview.FencePrefix(curLineTrim); isFence {
						fence := strings.Repeat(string(marker), fenceLen)
						b.Edit(editor.Edit{Start: off, End: off, Text: "\n\n" + fence + "\n"})
						afterOff := b.Offset(editor.Pos{Line: curLine + 3, Col: 0})
						ed.Select(afterOff, afterOff)
						if uiState != nil {
							uiState.OpenCodeEditor(curLine, lang, "")
						}
						if v.Changed != nil {
							v.Changed()
						}
						c.AnimationFrame()
						return true
					}
				}
			}
		}
		return false
	}

	ui.Column(c.Key("note-live-ed-" + v.Key)).FillWidth().Gap(0).Children(func() {
		edWrap := ui.Box(c.Key("note-ed-box-" + v.Key)).FillWidth()
		if v.EditorMinH > 0 {
			edWrap.MinHeight(v.EditorMinH)
		}
		if rt != nil {
			livepreview.AttachSubEditorCodePills(edWrap, ed, rt.codeBgs)
		}
		edWrap.Children(func() {
			edEl := editor.View(c.Key("note-ed-view-"+v.Key), ed).FillWidth().FocusRingColor(ui.Transparent)
			guardNoteEditorFitContent(edEl, ed, rt, v.Key)
			wantFocus := (v.NeedFocus != nil && *v.NeedFocus) || (uiState != nil && uiState.NeedMainEditorFocus)
			if wantFocus {
				if uiState == nil || (uiState.MathLine < 0 && uiState.CodeLine < 0) {
					if v.NeedFocus != nil {
						*v.NeedFocus = false
					}
					if uiState != nil {
						uiState.NeedMainEditorFocus = false
					}
					edEl.Focus(ui.FocusOptions{PreventScroll: true})
				} else if v.NeedFocus != nil {
					*v.NeedFocus = false
				}
			}
		})
		if v.Changed != nil {
			v.Changed()
		}

		tailH := float32(6)
		if lastIdx := ed.Buffer.LineCount() - 1; lastIdx >= 0 {
			for _, ls := range ed.LineStyles() {
				if ls.Line == lastIdx && ls.Font.Size == 1 {
					tailH = 5
					break
				}
			}
		}
		tailBox := ui.Box(c.Key("note-tail-" + v.Key)).FillWidth().Height(tailH).Cursor(ui.CursorText)
		if tailBox.Clicked() {
			if rt != nil {
				rt.FlushBeforeCommit(ed)
			}
			lastLine := ed.Buffer.LineCount() - 1
			if strings.TrimSpace(strings.TrimRight(ed.Buffer.Line(lastLine), "\r")) != "" {
				ed.Buffer.Edit(editor.Edit{Start: ed.Buffer.Len(), End: ed.Buffer.Len(), Text: "\n"})
			}
			ed.Select(ed.Buffer.Len(), ed.Buffer.Len())
			if uiState != nil {
				uiState.CloseMathEditor()
				uiState.CloseCodeEditor()
				uiState.NeedMainEditorFocus = true
			}
			if v.NeedFocus != nil {
				*v.NeedFocus = true
			}
			if v.Changed != nil {
				v.Changed()
			}
			c.AnimationFrame()
		}
	})
}
