package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotations"
	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/fonts"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/liquidglass"
	"github.com/Liubruh/mdMygo/internal/livepreview"
	"github.com/Liubruh/mdMygo/internal/themes"
	"github.com/Liubruh/mdMygo/internal/uianim"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type annTabMatchKey struct{}

// ==================== 论文高亮与富文本 Markdown 批注系统 ====================

// ensureTabAnnotationsLoaded 确保当前标签页已加载磁盘伴生批注，并在正文变动后自动校正偏移/行号。
func (w *WindowController) ensureTabAnnotationsLoaded(tab *EditorTab) {
	if tab == nil || tab.Host == nil {
		return
	}
	docPath := tab.Host.State().Path
	if docPath != "" && !strings.EqualFold(filepath.Clean(docPath), filepath.Clean(tab.NotesLoadedPath)) {
		notes, err := annotations.Load(docPath)
		if err == nil {
			tab.Notes = notes
		} else {
			tab.Notes = nil
		}
		tab.NotesLoadedPath = docPath
		tab.NotesRev++
		tab.NotesReconcileVer = 0
	}
	if tab.Editor != nil && tab.Editor.Buffer != nil && len(tab.Notes) > 0 {
		ver := tab.Editor.Buffer.Version()
		if ver != tab.NotesReconcileVer {
			tab.NotesReconcileVer = ver
			if annotations.Reconcile(tab.Notes, tab.Editor.Buffer.String()) {
				tab.NotesRev++
			}
		}
	}
}

func (w *WindowController) saveTabAnnotations(tab *EditorTab) {
	if tab == nil {
		return
	}
	annotations.SortNotes(tab.Notes)
	tab.NotesRev++
	if tab.Host == nil {
		return
	}
	docPath := tab.Host.State().Path
	if docPath == "" {
		return
	}
	tab.NotesLoadedPath = docPath
	notesCopy := make([]annotations.Note, len(tab.Notes))
	copy(notesCopy, tab.Notes)
	if w.window() == nil {
		_ = annotations.Save(docPath, notesCopy)
		return
	}
	go func(p string, list []annotations.Note) {
		_ = annotations.Save(p, list)
	}(docPath, notesCopy)
}

// ToggleShowAnnotations 一键隐藏或显示全部论文高亮、公式/代码评价按钮与右侧批注栏（Ctrl+Alt+H）。
func (w *WindowController) ToggleShowAnnotations() {
	w.updateConfig(func(c *config.Config) {
		c.ShowAnnotations = !c.ShowAnnotations
	})
	if w.currentConfig().ShowAnnotations {
		w.notify(i18n.T("已显示论文高亮与注释", "Highlights & Annotations Shown"), i18n.T("按 Ctrl+Alt+H 可随时一键隐藏", "Press Ctrl+Alt+H to hide anytime"), "info")
	} else {
		w.commitActiveAnnotationEdit()
		w.notify(i18n.T("已一键隐藏全部注释与高亮", "All Highlights & Annotations Hidden"), i18n.T("按 Ctrl+Alt+H 或点击底栏按钮可随时恢复", "Press Ctrl+Alt+H or click status bar button to restore"), "info")
	}
}

// ToggleAnnotationPanel 展开或收起右侧批注抽屉（若当前处于隐藏注释或禅模式状态则自动先恢复显示）。
func (w *WindowController) ToggleAnnotationPanel() {
	cfg := w.currentConfig()
	if !cfg.ShowAnnotations || cfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
		w.AnnotationPanelOpen = true
		return
	}
	w.AnnotationPanelOpen = !w.AnnotationPanelOpen
	if !w.AnnotationPanelOpen {
		w.commitActiveAnnotationEdit()
	}
}

// AnnotateCurrentSelectionOrParagraph 对当前选中文字（或光标所在段落/公式/代码块）添加高亮并打开批注编辑器（Ctrl+Alt+M）。
func (w *WindowController) AnnotateCurrentSelectionOrParagraph(colorName string, openEditor bool) *annotations.Note {
	tab := w.activeTab()
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return nil
	}
	w.ensureTabAnnotationsLoaded(tab)
	if curCfg := w.currentConfig(); !curCfg.ShowAnnotations || curCfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
	}

	b := tab.Editor.Buffer

	// 优先检测是否正在代码块内部划选代码片段，或正在数学公式浮层内划选子公式
	if tab.LiveUI != nil {
		if tab.LiveUI.CodeLine >= 0 {
			if sess := tab.LiveUI.CodeSessions[tab.LiveUI.CodeLine]; sess != nil && sess.State != nil && sess.State.Buffer != nil {
				if csels := sess.State.Selections(); len(csels) > 0 && csels[0].End() > csels[0].Start() {
					snip := strings.TrimSpace(sess.State.Buffer.Slice(csels[0].Start(), csels[0].End()))
					if snip != "" {
						return w.AnnotateBlock(tab, annotations.TargetCode, tab.LiveUI.CodeLine, snip)
					}
				}
			}
		}
		if tab.LiveUI.MathLine >= 0 {
			mathQuote := strings.TrimSpace(tab.LiveUI.MathDraft)
			if tab.LiveUI.MathEditor != nil && tab.LiveUI.MathEditor.Buffer != nil {
				if msels := tab.LiveUI.MathEditor.Selections(); len(msels) > 0 && msels[0].End() > msels[0].Start() {
					if sub := strings.TrimSpace(tab.LiveUI.MathEditor.Buffer.Slice(msels[0].Start(), msels[0].End())); sub != "" {
						mathQuote = sub
					}
				}
			}
			line := tab.LiveUI.MathLine
			livepreview.CommitMathEditor(b, tab.LiveUI, func() { w.syncTabBufferToHost(tab) })
			return w.AnnotateBlock(tab, annotations.TargetMath, line, mathQuote)
		}
	}

	sels := tab.Editor.Selections()
	var startOff, endOff int
	var lineIdx, endLine int
	kind := annotations.TargetText
	quote := ""

	if len(sels) > 0 && sels[0].End() > sels[0].Start() {
		startOff, endOff = sels[0].Start(), sels[0].End()
		p1 := b.Pos(startOff)
		p2 := b.Pos(endOff)
		lineIdx = p1.Line
		endLine = p2.Line
		quote = b.Slice(startOff, endOff)
	} else {
		pos := tab.Editor.CursorPos()
		lineIdx = pos.Line
		endLine = pos.Line
		// 若光标正好落在块级数学公式或围栏代码块上，直接以公式/代码评价锚定
		if mFirst, mLast, ok := livepreview.DisplayMathSpanAt(b, lineIdx); ok {
			kind = annotations.TargetMath
			lineIdx = mFirst
			endLine = mLast
			var parts []string
			for ln := mFirst; ln <= mLast; ln++ {
				t := strings.TrimSpace(strings.TrimRight(b.Line(ln), "\r"))
				if t != "$$" {
					parts = append(parts, strings.Trim(t, "$"))
				}
			}
			quote = strings.TrimSpace(strings.Join(parts, "\n"))
		} else {
			lineRaw := strings.TrimRight(b.Line(lineIdx), "\r")
			startOff = b.Offset(editor.Pos{Line: lineIdx, Col: 0})
			endOff = startOff + len(lineRaw)
			quote = lineRaw
		}
	}

	if strings.TrimSpace(quote) == "" && kind == annotations.TargetText {
		w.notify(i18n.T("请先选中段落文字或将光标移至非空行", "Select Text or Place Cursor on a Non-Empty Line"), i18n.T("也可直接点击公式或代码块右上角的评论图标", "Or click the comment icon on a math/code block"), "info")
		return nil
	}

	now := time.Now()
	note := annotations.Note{
		ID:          annotations.NewID(),
		Kind:        kind,
		Color:       annotations.NormalizeColor(colorName),
		Line:        lineIdx,
		EndLine:     endLine,
		StartOffset: startOff,
		EndOffset:   endOff,
		Quote:       quote,
		Body:        "",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	tab.Notes = append(tab.Notes, note)
	w.saveTabAnnotations(tab)
	w.ActiveAnnotationID = note.ID
	if openEditor {
		w.AnnotationPanelOpen = true
		w.beginEditAnnotation(note)
	}
	return &tab.Notes[len(tab.Notes)-1]
}

// AnnotateBlock 为指定的数学公式（$$...$$）或代码块（``` / Mermaid）创建一条新的评价注释并打开编辑器。
func (w *WindowController) AnnotateBlock(tab *EditorTab, kind annotations.TargetKind, line int, quote string) *annotations.Note {
	if tab == nil {
		tab = w.activeTab()
	}
	if tab == nil {
		return nil
	}
	w.ensureTabAnnotationsLoaded(tab)
	if curCfg := w.currentConfig(); !curCfg.ShowAnnotations || curCfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
	}
	now := time.Now()
	defaultColor := annotations.ColorBlue
	if kind == annotations.TargetMath {
		defaultColor = annotations.ColorPurple
	}
	note := annotations.Note{
		ID:        annotations.NewID(),
		Kind:      kind,
		Color:     defaultColor,
		Line:      line,
		EndLine:   line,
		Quote:     strings.TrimSpace(quote),
		Body:      "",
		CreatedAt: now,
		UpdatedAt: now,
	}
	tab.Notes = append(tab.Notes, note)
	w.saveTabAnnotations(tab)
	w.ActiveAnnotationID = note.ID
	w.AnnotationPanelOpen = true
	w.beginEditAnnotation(note)
	return &tab.Notes[len(tab.Notes)-1]
}

// SelectAnnotation 打开批注栏并定位选中指定 ID 的批注（若该批注尚未填写正文，则自动进入就地编辑）。
func (w *WindowController) SelectAnnotation(noteID string) {
	w.selectAnnotationInternal(noteID, true)
}

// RevealAnnotationInPanel 打开批注栏并直接滚动定位到指定 ID 的批注内容，不抢占主编辑器当前输入焦点。
func (w *WindowController) RevealAnnotationInPanel(noteID string) {
	w.selectAnnotationInternal(noteID, false)
}

func (w *WindowController) selectAnnotationInternal(noteID string, editIfEmpty bool) {
	if noteID == "" {
		return
	}
	if curCfg := w.currentConfig(); !curCfg.ShowAnnotations || curCfg.ZenMode {
		w.updateConfig(func(c *config.Config) {
			c.ZenMode = false
			c.ShowAnnotations = true
		})
	}
	if w.EditingAnnotationID != "" && w.EditingAnnotationID != noteID {
		w.commitActiveAnnotationEdit()
	}
	w.RightDrawerTab = "notes"
	w.ActiveAnnotationID = noteID
	w.AnnotationPanelOpen = true
	w.AnnotationScrollPending = true
	if tab := w.activeTab(); tab != nil {
		w.ensureTabAnnotationsLoaded(tab)
		for _, n := range tab.Notes {
			if n.ID != noteID {
				continue
			}
			// 若当前筛选条件会隐藏目标批注，自动清除冲突筛选，确保目标批注立即可见并滚入视口
			if w.NoteFilterKind != "" && n.Kind != w.NoteFilterKind {
				w.NoteFilterKind = ""
			}
			if w.NoteFilterColor != "" && annotations.NormalizeColor(n.Color) != w.NoteFilterColor {
				w.NoteFilterColor = ""
			}
			if editIfEmpty && strings.TrimSpace(n.Body) == "" {
				w.beginEditAnnotation(n)
			}
			break
		}
		tab.NotesRev++
	}
}

// findAnnotationAtOffset 查找文档中指定字节偏移（优先精确命中高亮区间，其次命中同段落/同行标注）对应的批注。
func (w *WindowController) findAnnotationAtOffset(tab *EditorTab, off int) *annotations.Note {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return nil
	}
	w.ensureTabAnnotationsLoaded(tab)
	if len(tab.Notes) == 0 {
		return nil
	}
	// 1. 优先匹配包含点击偏移的精确正文高亮区间（多条重叠时取范围最窄者）
	var bestExact *annotations.Note
	bestSpan := -1
	for i := range tab.Notes {
		n := &tab.Notes[i]
		if n.Kind != annotations.TargetText || n.EndOffset <= n.StartOffset {
			continue
		}
		if off >= n.StartOffset && off <= n.EndOffset {
			span := n.EndOffset - n.StartOffset
			if bestExact == nil || span < bestSpan {
				bestExact = n
				bestSpan = span
			}
		}
	}
	if bestExact != nil {
		return bestExact
	}
	// 2. 次优匹配点击所在行的段落标注（支持点击已标注段落的任意位置直接跳转对应批注）
	pos := tab.Editor.Buffer.Pos(off)
	for i := range tab.Notes {
		n := &tab.Notes[i]
		if n.Kind != annotations.TargetText {
			continue
		}
		endLine := n.EndLine
		if endLine < n.Line {
			endLine = n.Line
		}
		if pos.Line >= n.Line && pos.Line <= endLine {
			return n
		}
	}
	// 3. 兜底匹配落在同一行的公式或代码块标注
	for i := range tab.Notes {
		n := &tab.Notes[i]
		endLine := n.EndLine
		if endLine < n.Line {
			endLine = n.Line
		}
		if pos.Line >= n.Line && pos.Line <= endLine {
			return n
		}
	}
	return nil
}

func (w *WindowController) beginEditAnnotation(n annotations.Note) {
	w.beginEditAnnotationBlock(n, 0)
}

func (w *WindowController) beginEditAnnotationBlock(n annotations.Note, blockIdx int) {
	w.commitActiveAnnotationEdit()
	blocks := livepreview.SplitNoteBlocks(n.Body)
	if blockIdx < 0 {
		blockIdx = 0
	}
	if blockIdx >= len(blocks) {
		blockIdx = len(blocks) - 1
	}
	w.EditingAnnotationID = n.ID
	w.EditingAnnotationBlock = blockIdx
	w.ActiveAnnotationID = n.ID
	w.NoteEditPrefix = livepreview.JoinNoteBlocks(blocks[:blockIdx])
	w.NoteEditSuffix = livepreview.JoinNoteBlocks(blocks[blockIdx+1:])

	buf := editor.NewBuffer(blocks[blockIdx].Raw)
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
		Placeholder:    i18n.T("写下想法，支持 Markdown / $公式$ / Ctrl+V 贴图…", "Write a note (supports Markdown / $math$ / Ctrl+V image)…"),
	}
	ed.Select(buf.Len(), buf.Len())
	w.NoteEditor = ed
	w.NoteEditorNeedFocus = true
	w.AnnotationScrollPending = true
}

func (w *WindowController) assembleEditedNoteBody(currentDraft string) string {
	var parts []string
	if t := strings.TrimSpace(w.NoteEditPrefix); t != "" {
		parts = append(parts, t)
	}
	if t := strings.TrimSpace(strings.ReplaceAll(currentDraft, "\r\n", "\n")); t != "" {
		parts = append(parts, t)
	}
	if t := strings.TrimSpace(w.NoteEditSuffix); t != "" {
		parts = append(parts, t)
	}
	return strings.Join(parts, "\n\n")
}

func (w *WindowController) commitActiveAnnotationEdit() {
	if w.pdfEditingAnnID != "" {
		w.commitPDFNoteEdit(w.activeTab())
	}
	if w.EditingAnnotationID == "" || w.NoteEditor == nil || w.NoteEditor.Buffer == nil {
		w.EditingAnnotationID = ""
		w.EditingAnnotationBlock = -1
		w.NoteEditPrefix = ""
		w.NoteEditSuffix = ""
		return
	}
	tab := w.activeTab()
	if tab != nil {
		updatedBody := w.assembleEditedNoteBody(w.NoteEditor.Buffer.String())
		for i := range tab.Notes {
			if tab.Notes[i].ID == w.EditingAnnotationID {
				if tab.Notes[i].Body != updatedBody {
					tab.Notes[i].Body = updatedBody
					tab.Notes[i].UpdatedAt = time.Now()
					w.saveTabAnnotations(tab)
				}
				break
			}
		}
	}
	w.EditingAnnotationID = ""
	w.EditingAnnotationBlock = -1
	w.NoteEditPrefix = ""
	w.NoteEditSuffix = ""
	w.NoteEditor = nil
	w.NoteEditorNeedFocus = false
}

// UpdateAnnotationBody 直接更新指定批注的 Markdown 正文并落盘（供编辑器与单元测试调用）。
func (w *WindowController) UpdateAnnotationBody(noteID, body string) bool {
	tab := w.activeTab()
	if tab == nil {
		return false
	}
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	for i := range tab.Notes {
		if tab.Notes[i].ID == noteID {
			tab.Notes[i].Body = normalized
			tab.Notes[i].UpdatedAt = time.Now()
			if w.EditingAnnotationID == noteID && w.NoteEditor != nil && w.NoteEditor.Buffer != nil {
				w.NoteEditPrefix = ""
				w.NoteEditSuffix = ""
				w.EditingAnnotationBlock = 0
				w.NoteEditor.Buffer.EditRemote(editor.Edit{Start: 0, End: w.NoteEditor.Buffer.Len(), Text: normalized})
			}
			w.saveTabAnnotations(tab)
			return true
		}
	}
	return false
}

func (w *WindowController) setAnnotationColor(tab *EditorTab, noteID, colorName string) {
	if tab == nil {
		return
	}
	for i := range tab.Notes {
		if tab.Notes[i].ID == noteID {
			tab.Notes[i].Color = annotations.NormalizeColor(colorName)
			tab.Notes[i].UpdatedAt = time.Now()
			w.saveTabAnnotations(tab)
			return
		}
	}
}

// DeleteAnnotation 删除指定批注并持久化更新。
func (w *WindowController) DeleteAnnotation(noteID string) {
	tab := w.activeTab()
	if tab == nil {
		return
	}
	if w.EditingAnnotationID == noteID {
		w.EditingAnnotationID = ""
		w.NoteEditor = nil
	}
	if w.ActiveAnnotationID == noteID {
		w.ActiveAnnotationID = ""
	}
	next := make([]annotations.Note, 0, len(tab.Notes))
	for _, n := range tab.Notes {
		if n.ID != noteID {
			next = append(next, n)
		}
	}
	tab.Notes = next
	w.saveTabAnnotations(tab)
}

func (w *WindowController) jumpToAnnotationTarget(tab *EditorTab, n annotations.Note) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	w.ActiveAnnotationID = n.ID
	b := tab.Editor.Buffer
	if n.Kind == annotations.TargetText && n.EndOffset > n.StartOffset && n.EndOffset <= b.Len() {
		tab.Editor.Select(n.StartOffset, n.EndOffset)
	} else {
		ln := n.Line
		if ln < 0 {
			ln = 0
		}
		if ln >= b.LineCount() {
			ln = b.LineCount() - 1
		}
		off := b.Offset(editor.Pos{Line: ln, Col: 0})
		tab.Editor.Select(off, off)
	}
	ln := n.Line
	if ln < 0 {
		ln = 0
	}
	if ln >= b.LineCount() {
		ln = b.LineCount() - 1
	}
	top := tab.Editor.LineTop(ln)
	viewH := tab.lastViewportH
	if viewH <= 100 {
		viewH = 560
	}
	// 将目标高亮段落/公式/代码块精确滚动到视口垂直正中央（45% 位置），而非顶边
	centerOffset := float64(viewH) * 0.45
	if top > centerOffset {
		tab.Editor.SetScrollY(top - centerOffset)
	} else {
		tab.Editor.SetScrollY(0)
	}
	tab.NotesRev++
}

// pasteImageIntoNoteEditor 将剪贴板截图保存至 assets/ 目录并插入当前批注 Markdown 编辑器。
func (w *WindowController) pasteImageIntoNoteEditor(silentIfEmpty bool) bool {
	if w.NoteEditor == nil || w.NoteEditor.Buffer == nil {
		return false
	}
	data := mygo.Clipboard.ReadImage()
	if len(data) == 0 {
		if !silentIfEmpty {
			w.notify(i18n.T("剪贴板中无图片", "No Image in Clipboard"), i18n.T("请先截图或复制图片后再粘贴到批注中", "Copy an image or screenshot before pasting into a note"), "warning")
		}
		return false
	}
	linkPath, name, err := w.saveImageBytesToAssets(data, "note")
	if err != nil {
		w.notify(i18n.T("保存批注图片失败", "Failed to Save Note Image"), err.Error(), "error")
		return false
	}
	w.insertTextIntoNoteEditor(fmt.Sprintf("\n![%s](%s)\n", name, linkPath))
	w.syncNoteEditorDraftLive()
	w.notify(i18n.T("已粘贴图片到批注", "Image Pasted into Note"), name, "success")
	return true
}

func (w *WindowController) insertLocalImageIntoNoteEditor() {
	if w.NoteEditor == nil || w.NoteEditor.Buffer == nil {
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
			if w.NoteEditor == nil || w.NoteEditor.Buffer == nil {
				return
			}
			linkPath := imgPath
			if w.Host != nil && w.Host.State().Path != "" {
				docDir := filepath.Dir(w.Host.State().Path)
				if rel, e := filepath.Rel(docDir, imgPath); e == nil && !strings.HasPrefix(rel, ".."+string(filepath.Separator)+"..") {
					linkPath = filepath.ToSlash(rel)
				}
			}
			alt := strings.TrimSuffix(filepath.Base(imgPath), filepath.Ext(imgPath))
			w.insertTextIntoNoteEditor(fmt.Sprintf("\n![%s](%s)\n", alt, linkPath))
			w.syncNoteEditorDraftLive()
		})
	}()
}

func (w *WindowController) saveImageBytesToAssets(data []byte, prefix string) (linkPath, name string, err error) {
	var saveDir, relPrefix string
	if w.Host != nil && w.Host.State().Path != "" {
		saveDir = filepath.Join(filepath.Dir(w.Host.State().Path), "assets")
		relPrefix = "assets/"
	} else {
		saveDir = filepath.Join(os.TempDir(), "mdmygo-images")
		relPrefix = ""
	}
	if err = os.MkdirAll(saveDir, 0o755); err != nil {
		return "", "", err
	}
	if prefix == "" {
		prefix = "img"
	}
	name = fmt.Sprintf("%s-%s.png", prefix, time.Now().Format("20060102-150405.000"))
	fullPath := filepath.Join(saveDir, name)
	if err = os.WriteFile(fullPath, data, 0o644); err != nil {
		return "", "", err
	}
	linkPath = fullPath
	if relPrefix != "" {
		linkPath = relPrefix + name
	}
	return linkPath, name, nil
}

func (w *WindowController) insertTextIntoNoteEditor(snippet string) {
	if w.NoteEditor == nil || w.NoteEditor.Buffer == nil {
		return
	}
	b := w.NoteEditor.Buffer
	sels := w.NoteEditor.Selections()
	start, end := b.Len(), b.Len()
	if len(sels) > 0 {
		start, end = sels[0].Start(), sels[0].End()
	}
	b.Edit(editor.Edit{Start: start, End: end, Text: snippet})
	caret := start + len(snippet)
	w.NoteEditor.Select(caret, caret)
	w.NoteEditorNeedFocus = true
}

func (w *WindowController) syncNoteEditorDraftLive() {
	if w.EditingAnnotationID == "" || w.NoteEditor == nil || w.NoteEditor.Buffer == nil {
		return
	}
	tab := w.activeTab()
	if tab == nil {
		return
	}
	txt := w.assembleEditedNoteBody(w.NoteEditor.Buffer.String())
	for i := range tab.Notes {
		if tab.Notes[i].ID == w.EditingAnnotationID {
			if tab.Notes[i].Body != txt {
				tab.Notes[i].Body = txt
				tab.Notes[i].UpdatedAt = time.Now()
			}
			break
		}
	}
}


func annotationColorLabel(colName string) string {
	switch annotations.NormalizeColor(colName) {
	case annotations.ColorGreen:
		return i18n.T("鼠尾草绿", "Sage Green")
	case annotations.ColorBlue:
		return i18n.T("雾蓝", "Mist Blue")
	case annotations.ColorPink:
		return i18n.T("蔷薇粉", "Rose Pink")
	case annotations.ColorPurple:
		return i18n.T("丁香紫", "Lilac Purple")
	default:
		return i18n.T("琥珀黄", "Amber Yellow")
	}
}

// ExportAnnotationsMarkdown 将当前文档的全部高亮摘录、数学公式与批注导出为独立的 Markdown 读书笔记文件（或复制到剪贴板）。
func (w *WindowController) ExportAnnotationsMarkdown() string {
	tab := w.activeTab()
	if tab == nil {
		return ""
	}
	w.ensureTabAnnotationsLoaded(tab)
	if len(tab.Notes) == 0 {
		w.notify(i18n.T("暂无批注可导出", "No Annotations to Export"), i18n.T("请先对文档段落、公式或代码块添加高亮与批注", "Add highlights or annotations first"), "info")
		return ""
	}
	docTitle := tabBaseName(tab)
	var sb strings.Builder
	fmt.Fprintf(&sb, i18n.T("# %s — 论文精读批注笔记\n\n", "# %s — Reading Notes\n\n"), strings.TrimSuffix(docTitle, filepath.Ext(docTitle)))
	for i, n := range tab.Notes {
		kindStr := i18n.T("段落高亮", "Highlight")
		switch n.Kind {
		case annotations.TargetMath:
			kindStr = i18n.T("数学公式", "Math Formula")
		case annotations.TargetCode:
			kindStr = i18n.T("代码片段", "Code Snippet")
		}
		fmt.Fprintf(&sb, "## %d. %s (L%d · %s)\n\n", i+1, kindStr, n.Line+1, annotationColorLabel(n.Color))
		if q := strings.TrimSpace(n.Quote); q != "" {
			if n.Kind == annotations.TargetMath {
				fmt.Fprintf(&sb, "$$\n%s\n$$\n\n", q)
			} else if n.Kind == annotations.TargetCode {
				fmt.Fprintf(&sb, "```\n%s\n```\n\n", q)
			} else {
				fmt.Fprintf(&sb, "> %s\n\n", strings.ReplaceAll(q, "\n", "\n> "))
			}
		}
		if b := strings.TrimSpace(n.Body); b != "" {
			sb.WriteString(b)
			sb.WriteString("\n\n")
		}
	}
	outMD := sb.String()
	if tab.Host != nil && tab.Host.State().Path != "" {
		orig := tab.Host.State().Path
		base := strings.TrimSuffix(orig, filepath.Ext(orig))
		outPath := base + i18n.T("-读书笔记.md", "-notes.md")
		if err := os.WriteFile(outPath, []byte(outMD), 0o644); err == nil {
			w.notify(i18n.T("已导出 Markdown 读书笔记", "Exported Reading Notes"), filepath.Base(outPath), "success")
			return outMD
		}
	}
	mygo.Clipboard.WriteText(outMD)
	w.notify(i18n.T("已复制读书笔记到剪贴板", "Reading Notes Copied to Clipboard"), i18n.Tf("共整理 %d 条高亮与批注", "Collected %d highlights & annotations", len(tab.Notes)), "success")
	return outMD
}

// renderMarginAnnotationPillsForTab 在正文中含批注的行右侧页边绘制同色系微胶囊锚点（● L14），
// 与右侧批注栏形成直观的双向视觉呼应，点击可立即展开并定位对应批注。
func (w *WindowController) renderMarginAnnotationPillsForTab(c *ui.Context, cfg config.Config, tab *EditorTab, horizPad, viewH float32) {
	if !cfg.ShowAnnotations || tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil || horizPad < 30 {
		return
	}
	w.ensureTabAnnotationsLoaded(tab)
	if len(tab.Notes) == 0 {
		return
	}
	t := c.Theme()
	scrollY := tab.Editor.ScrollY()
	lineCount := tab.Editor.Buffer.LineCount()
	seenLine := make(map[int]bool, len(tab.Notes))

	for _, item := range tab.Notes {
		n := item
		ln := n.Line
		if ln < 0 || ln >= lineCount || seenLine[ln] {
			continue
		}
		seenLine[ln] = true
		y := float32(tab.Editor.LineTop(ln)-scrollY) + 2
		if y < 8 || (viewH > 0 && y > viewH-24) {
			continue
		}
		accent := livepreview.HighlightAccentColor(n.Color)
		isActive := w.ActiveAnnotationID == n.ID
		pill := ui.Row(c.Key("margin-ann-pill-" + n.ID)).
			Absolute().Right(-(horizPad - 6)).Top(y).Height(19).Padding(0, 6).Gap(4).
			Radius(999).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		if isActive || pill.Hovered() {
			pill.Background(accent.Alpha(0.16)).Border(1, accent.Alpha(0.65))
		} else {
			pill.Background(t.Surface).Border(1, t.Border.Alpha(0.85))
		}
		pill.Children(func() {
			ui.Box(c).Size(6, 6).Radius(999).Background(accent)
			txtCol := t.TextMuted
			if isActive || pill.Hovered() {
				txtCol = accent
			}
			ui.Text(c, fmt.Sprintf("L%d", ln+1)).FontSize(10).Bold().TextColor(txtCol)
		})
		if pill.Clicked() {
			w.RightDrawerTab = "notes"
			w.SelectAnnotation(n.ID)
			c.AnimationFrame()
		}
	}
}

// renderSelectionAnnotationBarForTab 当用户在正文中划选文本时，在选区上方弹出极简悬浮荧光笔与「注释」工具条。
// 设计与表格浮动工具栏保持同一套极简语言：32px 轻盈圆角矩形（8px 圆角）、12px 柔雅纸感色点、扁平动作按钮，无双层胶囊套娃。
func (w *WindowController) renderSelectionAnnotationBarForTab(c *ui.Context, cfg config.Config, tab *EditorTab, viewW, viewH float32) {
	if !cfg.ShowAnnotations || tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	if w.Palette.Open || w.Settings.Open || w.Finding || w.WorkspaceSearchOpen || w.QuickFinderOpen || w.BlockPickerOpen {
		return
	}
	sels := tab.Editor.Selections()
	if len(sels) != 1 || sels[0].End() <= sels[0].Start() {
		return
	}
	selText := strings.TrimSpace(tab.Editor.Buffer.Slice(sels[0].Start(), sels[0].End()))
	if selText == "" {
		return
	}
	cr, ok := tab.Editor.Rect(sels[0].Start())
	if !ok || cr.H <= 0 {
		return
	}
	const barW = float32(216)
	const barH = float32(32)
	px := max(12, cr.X)
	py := cr.Y - barH - 8
	if py < 10 {
		py = cr.Y + cr.H + 8
	}
	if viewW > 0 && px+barW > viewW-10 {
		px = max(10, viewW-barW-10)
	}
	if viewH > 0 && py+barH > viewH-8 {
		py = max(8, viewH-barH-8)
	}

	t := c.Theme()
	popBg := t.Background
	line := t.Border
	hoverBg := ui.RGBA(15, 23, 42, 0.05)
	shadowCol := ui.RGBA(15, 23, 42, 0.11)
	if t.Dark {
		popBg = t.Surface
		hoverBg = ui.RGBA(255, 255, 255, 0.065)
		shadowCol = ui.RGBA(0, 0, 0, 0.48)
	}

	copied := c.Now().Before(w.SelBarCopiedUntil)
	if copied {
		c.AnimationFrame()
	}

	selBar := ui.Row(c.Key("sel-ann-bar")).Absolute().Left(px).Top(py).Height(barH).Padding(0, 5).Gap(1).
		AlignItems(ui.Center)
	if cfg.GlassEffect {
		liquidglass.ApplyInteractive(c, "sel-ann-bar", selBar, t, liquidglass.KindCapsule, 999)
	} else {
		selBar.Radius(8).Background(popBg).Border(1, line).Shadow(0, 6, 20, 0, shadowCol)
	}
	selBar.Children(func() {
		// 5 颗柔雅纸感荧光色点（22×22 舒适热区 + 居中 12px 圆点）
		for _, colName := range annotations.AllColors {
			cn := colName
			dotCol := livepreview.HighlightAccentColor(cn)
			tip := annotationColorLabel(cn) + i18n.T("高亮", " Highlight")
			swBtn := ui.Button(c.Key("sel-hl-"+cn), "").KeepFocus().Label(tip).Tooltip(tip).
				Size(22, 22).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
				Border(0, ui.Transparent).Background(ui.Transparent)
			if swBtn.Hovered() {
				swBtn.Background(hoverBg)
			}
			swBtn.Children(func() {
				dotSz := float32(12)
				if swBtn.Hovered() {
					dotSz = 13.5
				}
				ui.Box(c).Size(dotSz, dotSz).Radius(999).Background(dotCol).
					Border(0.8, ui.RGBA(0, 0, 0, 0.08))
			})
			if swBtn.Clicked() {
				w.AnnotateCurrentSelectionOrParagraph(cn, false)
				endOff := sels[0].End()
				tab.Editor.Select(endOff, endOff)
				c.AnimationFrame()
			}
		}

		ui.Box(c).Width(1).Height(14).Margin(0, 4).Background(line).Shrink(0)

		// 扁平轻盈「注释」动作按钮（悬停显现浅底与强调色图标）
		addBtn := ui.Button(c.Key("sel-add-comment"), "").KeepFocus().
			Label(i18n.T("高亮并添加批注 (Ctrl+Alt+M)", "Highlight & Annotate (Ctrl+Alt+M)")).Tooltip(i18n.T("高亮并添加批注 (Ctrl+Alt+M)", "Highlight & Annotate (Ctrl+Alt+M)")).
			Height(24).Padding(0, 8).Radius(5).Border(0, ui.Transparent).Cursor(ui.CursorPointer).
			Background(ui.Transparent).TextColor(t.Text)
		addHover := addBtn.Hovered()
		if addHover {
			addBtn.Background(hoverBg)
		}
		addBtn.Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				icCol := t.TextMuted
				if addHover {
					icCol = t.Accent
				}
				ui.Icon(c, icons.Comment).FontSize(13.5).TextColor(icCol)
				ui.Text(c, i18n.T("注释", "Note")).FontSize(12).TextColor(t.Text)
			})
		})
		if addBtn.Clicked() {
			w.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, true)
			c.AnimationFrame()
		}

		// 复制摘录小图标
		copyBtn := ui.Button(c.Key("sel-copy-quote"), "").KeepFocus().
			Label(i18n.T("复制摘录", "Copy Quote")).Tooltip(i18n.T("复制摘录", "Copy Quote")).
			Size(24, 24).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
			Border(0, ui.Transparent).Background(ui.Transparent)
		if copied {
			copyBtn.TextColor(t.Success)
		} else if copyBtn.Hovered() {
			copyBtn.Background(hoverBg).TextColor(t.Text)
		} else {
			copyBtn.TextColor(t.TextMuted)
		}
		copyBtn.Children(func() {
			if copied {
				ui.Icon(c, icons.Check).FontSize(13.5)
			} else {
				ui.Icon(c, icons.Copy).FontSize(13.5)
			}
		})
		if copyBtn.Clicked() {
			c.WriteClipboard(selText)
			w.SelBarCopiedUntil = c.Now().Add(900 * time.Millisecond)
			c.AnimationFrame()
		}
	})
}

// renderAnnotationPanel 渲染右侧极简 Typora 即时渲染批注侧栏：
//   - 去除多层卡片/预览框嵌套，采用 1px 细线分隔的扁平列表与下划线筛选页签；
//   - 直接点击任意段落、公式或代码块就地即时编辑，其余块保持原生 GPU 渲染态，失焦 / Esc / Ctrl+Enter 自动保存并立刻渲染。
func (w *WindowController) clampAnnotationPanelWidth(width, containerW float32) float32 {
	if width <= 0 {
		width = 336
	}
	if width < 240 {
		width = 240
	}
	maxW := float32(760)
	if containerW > 420 {
		limit := containerW * 0.62
		if limit < 320 {
			limit = 320
		}
		if limit < maxW {
			maxW = limit
		}
	}
	if width > maxW {
		width = maxW
	}
	return width
}

func (w *WindowController) effectiveAnnotationPanelWidth(cfg config.Config, containerW float32) float32 {
	base := cfg.AnnotationPanelWidth
	if w.annDrawerDragActive && w.annDrawerWidthLive > 0 {
		base = w.annDrawerWidthLive
	}
	return w.clampAnnotationPanelWidth(base, containerW)
}

func (w *WindowController) renderAnnotationPanel(c *ui.Context, cfg config.Config, spec themes.Spec, edTheme *editor.Theme, _ ui.Color, drawerW float32) {
	if !cfg.ShowAnnotations || !w.AnnotationPanelOpen {
		return
	}
	tab := w.activeTab()
	if tab == nil {
		return
	}
	if tab.IsPDF && tab.PDF != nil {
		w.Guard.RenderUI(c, "pdf", func() {
			w.renderPDFAnnotationDrawer(c, cfg, tab, drawerW)
		})
		return
	}
	w.ensureTabAnnotationsLoaded(tab)

	if !w.AnnotationColorPopOpen && w.AnnotationColorPopID != "" {
		w.AnnotationColorPopID = ""
	}

	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11.5 {
		fs = 12
	}
	proseFamily := fonts.BuildFontStack(cfg.FontFamily, cfg.FontFallbacks, livepreview.ProseFont)
	baseDir := ""
	if tab.Host != nil && tab.Host.State().Path != "" {
		baseDir = filepath.Dir(tab.Host.State().Path)
	} else if w.Sidebar != nil {
		baseDir = w.Sidebar.RootPath()
	}

	// 语义化主题色板（100% 跟随当前主题 Token，修复浅色暖纸模式下发白割裂）
	panelBg := t.Surface
	line := t.Border
	hoverBg := t.Border.Alpha(0.32)
	popBg := t.Background
	shadowCol := ui.RGBA(15, 23, 42, 0.10)
	pillTrackBg := t.Border.Alpha(0.38)
	activePillShadow := ui.RGBA(15, 23, 42, 0.08)
	if t.Dark {
		hoverBg = ui.RGBA(255, 255, 255, 0.06)
		popBg = t.Surface
		shadowCol = ui.RGBA(0, 0, 0, 0.45)
		pillTrackBg = t.Background.Alpha(0.55)
		activePillShadow = ui.RGBA(0, 0, 0, 0.35)
	}
	faintText := t.TextMuted
	dangerSoft := t.Danger.Alpha(0.11)
	if cfg.GlassEffect {
		line = liquidglass.HairlineBorder(t.Dark)
		pillTrackBg = liquidglass.FillSubtle(t.Dark)
	}

	filtered := make([]annotations.Note, 0, len(tab.Notes))
	for _, n := range tab.Notes {
		if w.NoteFilterKind != "" && n.Kind != w.NoteFilterKind {
			continue
		}
		if w.NoteFilterColor != "" && annotations.NormalizeColor(n.Color) != w.NoteFilterColor {
			continue
		}
		filtered = append(filtered, n)
	}

	iconBtn := func(key, tip string, ic *ui.SVG, sz, icSz float32, danger bool) ui.Element {
		btn := ui.Button(c.Key(key), "").KeepFocus().Label(tip).Tooltip(tip).
			Size(sz, sz).Padding(0).Radius(6).Center().Cursor(ui.CursorPointer).
			Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
		if btn.Hovered() {
			if danger {
				btn.Background(dangerSoft).TextColor(t.Danger)
			} else {
				btn.Background(hoverBg).TextColor(t.Text)
			}
		}
		btn.Children(func() {
			ui.Icon(c, ic).FontSize(icSz)
		})
		return btn
	}

	isBacklinksTab := w.RightDrawerTab == "backlinks"
	curTab := "notes"
	if isBacklinksTab {
		curTab = "backlinks"
	}
	if w.lastRightDrawerTab != "" && w.lastRightDrawerTab != curTab {
		if curTab == "backlinks" {
			w.rightDrawerDir = 1
		} else {
			w.rightDrawerDir = -1
		}
	}
	if w.rightDrawerDir == 0 {
		w.rightDrawerDir = 1
	}
	w.lastRightDrawerTab = curTab
	drawerDir := w.rightDrawerDir

	if drawerW <= 0 {
		drawerW = 336
	}
	drawerCol := ui.Column(c.Key("annotation-drawer")).Width(drawerW).FillHeight().Shrink(0).
		Clip().Transition(uianim.DrawerSlideRight())
	if cfg.GlassEffect {
		liquidglass.ApplyAcrylicDrawer(drawerCol, t, w.lastVibrant, 16)
	} else {
		drawerCol.Background(panelBg)
	}
	drawerCol.Children(func() {
		// 1. 顶部 Segmented 胶囊切换栏（批注 / 反向链接）+ 轻胶囊分类与 5 色圆点快筛
		ui.Column(c).FillWidth().Padding(10, 12, 8, 12).Gap(8).
			BorderWidth(0, 0, 1, 0).BorderColor(line).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Box(c.Key("ann-seg-track")).Grow(1).Radius(8).
					Background(pillTrackBg).Border(1, line).Children(func() {
					ui.Row(c.Key("ann-seg-pill-layer")).Absolute().Fill().Padding(2.5).Gap(2).ZIndex(-1).PassThrough().Children(func() {
						ui.Box(c.Key("ann-pill-slot-notes")).Grow(1).FillHeight().PassThrough().Children(func() {
							if !isBacklinksTab {
								pill := ui.Box(c.Key("ann-tab-bar-notes")).Fill().PassThrough().
									Transition(uianim.SlidingPill(annTabMatchKey{}))
								if cfg.GlassEffect {
									liquidglass.ApplyActivePill(pill, t.Dark, 6)
								} else {
									pill.Radius(6).Background(t.Background).Border(1, t.Border.Alpha(0.85)).
										Shadow(0, 1, 3, 0, activePillShadow)
								}
							}
						})
						ui.Box(c.Key("ann-pill-slot-backlinks")).Grow(1).FillHeight().PassThrough().Children(func() {
							if isBacklinksTab {
								pill := ui.Box(c.Key("ann-tab-bar-backlinks")).Fill().PassThrough().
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
					ui.Row(c.Key("ann-seg-tabs")).FillWidth().Padding(2.5).Gap(2).ZIndex(1).Children(func() {
						notesTab := ui.Row(c.Key("ann-main-tab-notes")).Grow(1).Padding(4, 6).Gap(5).Radius(6).
							Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							Background(ui.Transparent).Transition(uianim.ColorFade())
						if isBacklinksTab && notesTab.Hovered() {
							notesTab.Background(hoverBg)
						}
						notesTab.Children(func() {
							lbl := ui.Text(c, i18n.T("批注", "Notes")).FontSize(fs - 0.2).SingleLine()
							if !isBacklinksTab {
								lbl.Bold().TextColor(t.Text)
							} else {
								lbl.TextColor(t.TextMuted)
							}
							cntBg := t.Border.Alpha(0.55)
							cntCol := t.TextMuted
							if !isBacklinksTab {
								cntBg = t.Accent.Alpha(0.14)
								cntCol = t.Accent
							}
							ui.Text(c, fmt.Sprintf("%d", len(tab.Notes))).FontSize(fs - 1.5).TextColor(cntCol).
								Padding(1, 5).Radius(999).Background(cntBg)
						})
						if notesTab.Clicked() {
							w.RightDrawerTab = "notes"
						}

						blTab := ui.Row(c.Key("ann-main-tab-backlinks")).Grow(1).Padding(4, 6).Gap(5).Radius(6).
							Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							Background(ui.Transparent).Transition(uianim.ColorFade())
						if !isBacklinksTab && blTab.Hovered() {
							blTab.Background(hoverBg)
						}
						blTab.Children(func() {
							lbl := ui.Text(c, i18n.T("反向链接", "Backlinks")).FontSize(fs - 0.2).SingleLine()
							if isBacklinksTab {
								lbl.Bold().TextColor(t.Text)
							} else {
								lbl.TextColor(t.TextMuted)
							}
							cntBg := t.Border.Alpha(0.55)
							cntCol := t.TextMuted
							if isBacklinksTab {
								cntBg = t.Accent.Alpha(0.14)
								cntCol = t.Accent
							}
							ui.Text(c, fmt.Sprintf("%d", len(w.backlinks))).FontSize(fs - 1.5).TextColor(cntCol).
								Padding(1, 5).Radius(999).Background(cntBg)
						})
						if blTab.Clicked() {
							w.RightDrawerTab = "backlinks"
						}
					})
				})

				ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
					if !isBacklinksTab && len(tab.Notes) > 0 {
						if iconBtn("ann-hdr-export", i18n.T("一键导出全部批注为 Markdown 读书笔记", "Export all annotations as Markdown reading notes"), icons.Copy, 28, 13.5, false).Clicked() {
							w.ExportAnnotationsMarkdown()
						}
					}
					if iconBtn("ann-hdr-add", i18n.T("新建批注 (Ctrl+Alt+M)", "New Annotation (Ctrl+Alt+M)"), icons.Plus, 28, 14, false).Clicked() {
						w.RightDrawerTab = "notes"
						w.AnnotateCurrentSelectionOrParagraph(annotations.ColorYellow, true)
					}
					if iconBtn("ann-hdr-hide", i18n.T("一键隐藏全部高亮与批注 (Ctrl+Alt+H)", "Hide all highlights & annotations (Ctrl+Alt+H)"), icons.EyeOff, 28, 14, false).Clicked() {
						w.ToggleShowAnnotations()
					}
					if iconBtn("ann-hdr-close", i18n.T("收起批注栏", "Close Panel"), icons.Close, 28, 13.5, false).Clicked() {
						w.commitActiveAnnotationEdit()
						w.AnnotationPanelOpen = false
					}
				})
			})

			if !isBacklinksTab {
				// 轻胶囊分类筛选页签（全部 / 段落 / 公式 / 代码）+ 右侧 5 色圆点快筛（消除双层下划线冲突）
				ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					filters := []struct {
						kind  annotations.TargetKind
						label string
					}{
						{"", i18n.T("全部", "All")},
						{annotations.TargetText, i18n.T("段落", "Text")},
						{annotations.TargetMath, i18n.T("公式", "Math")},
						{annotations.TargetCode, i18n.T("代码", "Code")},
					}
					for _, f := range filters {
						fk := f.kind
						active := w.NoteFilterKind == fk
						pill := ui.Button(c.Key("ann-flt-"+string(fk)), f.label).KeepFocus().
							FontSize(fs - 0.5).Padding(3, 8).Radius(6).Cursor(ui.CursorPointer).
							Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
						if active {
							pill.Background(t.Accent.Alpha(0.13)).TextColor(t.Accent).Bold()
						} else if pill.Hovered() {
							pill.Background(hoverBg).TextColor(t.Text)
						}
						if pill.Clicked() {
							w.NoteFilterKind = fk
						}
					}

					ui.Spacer(c)

					// 5 色圆点快速筛选器
					ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
						for _, colName := range annotations.AllColors {
							cn := colName
							dotCol := livepreview.HighlightAccentColor(cn)
							isColActive := w.NoteFilterColor == cn
							cBtn := ui.Button(c.Key("ann-cflt-"+cn), "").KeepFocus().
								Label(i18n.Tf("按%s筛选", "Filter by %s", annotationColorLabel(cn))).
								Size(20, 20).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
								Border(0, ui.Transparent).Background(ui.Transparent)
							cBtn.Children(func() {
								sz := float32(10)
								bdrW := float32(0)
								bdrCol := ui.Transparent
								if isColActive {
									sz = 12
									bdrW = 1.5
									bdrCol = t.Text
								} else if cBtn.Hovered() {
									sz = 11.5
								}
								ui.Box(c).Size(sz, sz).Radius(999).Background(dotCol).Border(bdrW, bdrCol)
							})
							if cBtn.Clicked() {
								if w.NoteFilterColor == cn {
									w.NoteFilterColor = ""
								} else {
									w.NoteFilterColor = cn
								}
							}
						}
					})
				})
			}
		})

		ui.Box(c.Key("ann-drawer-stage")).Grow(1).FillWidth().Clip().
			ChildExit(uianim.TabSlideXExit(drawerDir)).Children(func() {
			ui.Column(c.Key("ann-pane-" + curTab)).Absolute().Fill().
				Transition(uianim.TabSlideX(drawerDir)).Children(func() {
				// 若当前位于「反向链接」页签，渲染引用了本文档的全部工作区笔记卡片
				if isBacklinksTab {
					if len(w.backlinks) == 0 {
						ui.Column(c).Grow(1).FillWidth().Center().Padding(28).Gap(8).Children(func() {
							ui.Icon(c, icons.Link).FontSize(22).TextColor(faintText.Alpha(0.55))
							ui.Text(c, i18n.T("暂无反向链接", "No Backlinks")).FontSize(fs + 0.5).TextColor(t.TextMuted)
							ui.Text(c, i18n.T("当工作区其他笔记通过 [[WikiLink]] 或相对链接引用本文档时，将自动在此汇总展示。", "Notes referencing this document via [[WikiLink]] or relative links will appear here.")).
								FontSize(fs - 1).TextColor(faintText).TextAlign(ui.Center).LineHeight(1.65)
						})
						return
					}
					ui.Scroll(c.Key("ann-backlinks-scroll")).Grow(1).FillWidth().Children(func() {
						ui.Column(c).FillWidth().Gap(0).Children(func() {
							for i, item := range w.backlinks {
								m := item
								bRow := ui.Column(c.Key(fmt.Sprintf("drawer-bl-%d", i))).FillWidth().
									Padding(11, 14).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(line).Cursor(ui.CursorPointer)
								if bRow.Hovered() {
									bRow.Background(hoverBg)
								}
								bRow.Children(func() {
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
										ui.Icon(c, icons.Link).FontSize(fs - 0.5).TextColor(t.Accent)
										ui.Text(c, m.RelPath).FontSize(fs - 0.2).Bold().TextColor(t.Accent).SingleLine().Grow(1)
										ui.Text(c, i18n.Tf("第 %d 行", "Line %d", m.Line)).FontSize(fs - 1.5).TextColor(faintText)
									})
									ui.Text(c, strings.TrimSpace(m.LineText)).FontSize(fs - 0.8).TextColor(t.TextMuted).SingleLine()
								})
								if bRow.Clicked() {
									w.jumpToBacklinkMatch(m)
								}
							}
						})
					})
					return
				}

				// 2. 空态提示
				if len(filtered) == 0 {
					ui.Column(c).Grow(1).FillWidth().Center().Padding(28).Gap(8).Children(func() {
						ui.Icon(c, icons.Comment).FontSize(22).TextColor(faintText.Alpha(0.55))
						ui.Text(c, i18n.T("暂无批注", "No Annotations")).FontSize(fs + 0.5).TextColor(t.TextMuted)
						ui.Text(c, i18n.T("划选正文即可高亮或添加批注，\n也可点击公式/代码块右上角评论图标。\n直接点击批注内容即可就地实时编辑。", "Select text to highlight or annotate,\nor click the comment icon on math/code blocks.\nClick any note to edit inline.")).
							FontSize(fs - 1).TextColor(faintText).TextAlign(ui.Center).LineHeight(1.65)
					})
					return
				}

		shouldScroll := w.AnnotationScrollPending
		w.AnnotationScrollPending = false

		// 3. 扁平细线分隔的批注列表（点击任意块直接即时渲染编辑）
		ui.Scroll(c.Key("ann-panel-scroll")).TrackScroll(&w.AnnotationPanelScroll).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(0).Children(func() {
				for _, item := range filtered {
					n := item
					isActive := w.ActiveAnnotationID == n.ID
					isEditingNote := w.EditingAnnotationID == n.ID && w.NoteEditor != nil
					accent := livepreview.HighlightAccentColor(n.Color)

					noteRow := ui.Row(c.Key("ann-card-"+n.ID)).FillWidth().AlignItems(ui.Stretch).
						BorderWidth(0, 0, 1, 0).BorderColor(line)
					rowHovered := noteRow.Hovered()
					if isActive || isEditingNote {
						if cfg.GlassEffect {
							noteRow.Background(liquidglass.FillStrong(t.Dark))
						} else {
							noteRow.Background(t.Background)
						}
					} else if rowHovered {
						noteRow.Background(hoverBg)
					}

					// 点击正在编辑的批注项外部时自动提交并切回渲染态
					if isEditingNote && !w.AnnotationColorPopOpen && noteRow.PressedOutside() {
						w.commitActiveAnnotationEdit()
						isEditingNote = false
					}

					noteRow.Children(func() {
						// 激活态最左侧 2.5px 细色条（非激活透明占位，零抖动）
						barCol := ui.Transparent
						if isActive || isEditingNote {
							barCol = accent
						}
						ui.Box(c).Width(2.5).Background(barCol).Shrink(0)

						ui.Column(c).Grow(1).MinWidth(0).Padding(12, 14, 12, 13.5).Gap(7).Children(func() {
							// 顶部元信息行：可点击色点（弹出 5 色微浮层） + 位置 + 悬停显现精简操作
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Height(20).Children(func() {
								dotBtn := ui.Button(c.Key("ann-dot-"+n.ID), "").KeepFocus().
									Label(i18n.T("切换高亮颜色", "Change highlight color")).Tooltip(i18n.T("切换颜色", "Change color")).
									Size(16, 16).Padding(0).Radius(999).Center().Cursor(ui.CursorPointer).
									Border(0, ui.Transparent).Background(ui.Transparent)
								dotBtn.Children(func() {
									sz := float32(8.5)
									if dotBtn.Hovered() {
										sz = 10.5
									}
									ui.Box(c).Size(sz, sz).Radius(999).Background(accent)
								})
								if dotBtn.Clicked() {
									if w.AnnotationColorPopOpen && w.AnnotationColorPopID == n.ID {
										w.AnnotationColorPopOpen = false
										w.AnnotationColorPopID = ""
									} else {
										w.AnnotationColorPopID = n.ID
										w.AnnotationColorPopOpen = true
									}
								}
								if w.AnnotationColorPopOpen && w.AnnotationColorPopID == n.ID {
									noteID := n.ID
									ui.PopoverBase(c, dotBtn, &w.AnnotationColorPopOpen, func(panel ui.Element) {
										panel.Padding(3, 4).Gap(2)
										if cfg.GlassEffect {
											liquidglass.Apply(panel, t, liquidglass.KindStrong, 10)
										} else {
											panel.Radius(7).Background(popBg).Border(1, line).Shadow(0, 6, 20, 0, shadowCol)
										}
										panel.Children(func() {
											ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
												for _, cn := range annotations.AllColors {
													col := cn
													swCol := livepreview.HighlightAccentColor(col)
													sw := ui.Button(c.Key("ann-sw-"+noteID+"-"+col), "").KeepFocus().
														Label(annotationColorLabel(col)).Tooltip(annotationColorLabel(col)).
														Size(20, 20).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
														Border(0, ui.Transparent).Background(ui.Transparent)
													if sw.Hovered() {
														sw.Background(hoverBg)
													}
													sw.Children(func() {
														bdrCol := ui.RGBA(0, 0, 0, 0.08)
														bdrW := float32(0.8)
														if annotations.NormalizeColor(n.Color) == col {
															bdrCol = t.Text
															bdrW = 1.6
														}
														ui.Box(c).Size(11, 11).Radius(999).Background(swCol).Border(bdrW, bdrCol)
													})
													if sw.Clicked() {
														w.setAnnotationColor(tab, noteID, col)
														w.AnnotationColorPopOpen = false
														w.AnnotationColorPopID = ""
													}
												}
											})
										})
									})
								}

								kindLabel := i18n.T("段落", "Text")
								switch n.Kind {
								case annotations.TargetMath:
									kindLabel = i18n.T("公式", "Math")
								case annotations.TargetCode:
									kindLabel = i18n.T("代码", "Code")
								}
								ui.Text(c, fmt.Sprintf("%s · L%d", kindLabel, n.Line+1)).FontSize(fs - 1).TextColor(faintText)
								ui.Spacer(c)

								// 操作图标：平时隐藏，悬停或选中时浮现（删除仅悬停变红）
								if rowHovered || isActive || isEditingNote {
									if n.Kind == annotations.TargetMath || n.Kind == annotations.TargetCode {
										if iconBtn("ann-more-"+n.ID, i18n.T("为同一公式/代码块追评", "Add another note for this block"), icons.Plus, 22, 13, false).Clicked() {
											w.AnnotateBlock(tab, n.Kind, n.Line, n.Quote)
										}
									}
									if iconBtn("ann-del-"+n.ID, i18n.T("删除此条高亮与批注", "Delete highlight & annotation"), icons.Trash, 22, 13, true).Clicked() {
										w.DeleteAnnotation(n.ID)
										return
									}
								}
							})

							// 原文摘录：极简 2px 细色条 + 单行淡字（无厚背景框），点击居中跳转原文
							if q := strings.TrimSpace(n.Quote); q != "" {
								excerpt := strings.ReplaceAll(q, "\n", " ")
								if len([]rune(excerpt)) > 68 {
									excerpt = string([]rune(excerpt)[:68]) + "…"
								}
								qRow := ui.Row(c.Key("ann-quote-"+n.ID)).FillWidth().Padding(1, 0, 1, 9).
									BorderWidth(0, 0, 0, 2).BorderColor(accent.Alpha(0.75)).Cursor(ui.CursorPointer)
								qHovered := qRow.Hovered()
								qRow.Children(func() {
									qCol := t.TextMuted
									if qHovered {
										qCol = t.Text
									}
									qTxt := ui.Text(c, excerpt).FontSize(fs - 0.8).TextColor(qCol).SingleLine().Grow(1)
									if n.Kind == annotations.TargetCode || n.Kind == annotations.TargetMath {
										qTxt.Font(livepreview.MonoFont)
									}
								})
								if qRow.Clicked() {
									w.jumpToAnnotationTarget(tab, n)
								}
							}

							// Typora 块级即时渲染正文区（无预览区、无编辑/保存按钮，点哪块就地编辑哪块）
							baseRenderOpts := livepreview.MarkdownNoteRenderOpts{
								FontFamily: proseFamily,
								FontSize:   fs + 0.5,
								BaseDir:    baseDir,
								ThemeSpec:  spec,
								UIState:    tab.LiveUI,
								OnOpenLink: w.OpenMarkdownLink,
								OnAssetLoaded: func() {
									w.runOnUI(func() { w.assetEpoch++ })
								},
							}

							if isEditingNote {
								w.renderLiveEditingNoteBody(c, tab, n, fs, baseRenderOpts, edTheme, line, hoverBg, faintText)
							} else {
								blocks := livepreview.SplitNoteBlocks(n.Body)
								ui.Column(c.Key("ann-lp-"+n.ID)).FillWidth().Gap(6).Children(func() {
									for bIdx, blk := range blocks {
										idx := bIdx
										bWrap := ui.Box(c.Key(fmt.Sprintf("ann-blk-%s-%d", n.ID, idx))).
											FillWidth().Padding(2, 4).Radius(5).Cursor(ui.CursorText)
										if bWrap.Hovered() {
											bWrap.Background(hoverBg)
										}
										bWrap.Children(func() {
											bOpts := baseRenderOpts
											bOpts.KeyPrefix = fmt.Sprintf("ann-md-%s-%d", n.ID, idx)
											livepreview.RenderMarkdownNoteBlock(c, blk, bOpts)
										})
										if bWrap.Clicked() {
											w.beginEditAnnotationBlock(n, idx)
										}
									}
								})
							}
						})
					})

					if (isActive || isEditingNote) && shouldScroll {
						noteRow.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
					}
				}
			})
		})
			})
		})
	})
}

// renderLiveEditingNoteBody 在正在编辑的批注内实现 Typora 块级即时渲染：
// 当前聚焦的单个语义块就地展开为自适应无滚动条输入框，其上方和下方的其他段落/公式/图片块始终保持实时 GPU 渲染态，
// 底部仅在编辑态轻柔呈现 3 个无边框插入图标（图片 / 行内公式 / 块级公式）与「自动保存 · Esc 退出」提示。
func (w *WindowController) renderLiveEditingNoteBody(
	c *ui.Context,
	tab *EditorTab,
	n annotations.Note,
	fs float32,
	baseRenderOpts livepreview.MarkdownNoteRenderOpts,
	edTheme *editor.Theme,
	line, hoverBg, faintText ui.Color,
) {
	t := c.Theme()
	ui.Column(c.Key("ann-live-ed-"+n.ID)).FillWidth().Gap(6).Children(func() {
		// 1. 当前编辑块之前的已渲染块（点击可立即切到该块编辑）
		if strings.TrimSpace(w.NoteEditPrefix) != "" {
			preBlocks := livepreview.SplitNoteBlocks(w.NoteEditPrefix)
			for i, blk := range preBlocks {
				idx := i
				bWrap := ui.Box(c.Key(fmt.Sprintf("ann-pre-%s-%d", n.ID, idx))).
					FillWidth().Padding(2, 4).Radius(5).Cursor(ui.CursorText)
				if bWrap.Hovered() {
					bWrap.Background(hoverBg)
				}
				bWrap.Children(func() {
					bOpts := baseRenderOpts
					bOpts.KeyPrefix = fmt.Sprintf("ann-pre-md-%s-%d", n.ID, idx)
					livepreview.RenderMarkdownNoteBlock(c, blk, bOpts)
				})
				if bWrap.Clicked() {
					w.commitActiveAnnotationEdit()
					if cur := w.findNoteByID(tab, n.ID); cur != nil {
						w.beginEditAnnotationBlock(*cur, idx)
					}
					return
				}
			}
		}

		// 2. 当前正在编辑的单个块（FitContent + SoftWrap，贴合正文无需独立预览区）
		if w.NoteEditor != nil && w.NoteEditor.Buffer != nil {
			noteTheme := *edTheme
			noteTheme.Background = livepreview.TransparentEditorColor
			noteTheme.ActiveLine = livepreview.TransparentEditorColor
			w.NoteEditor.Font = ui.Font{Family: livepreview.MonoFont, Size: max(float32(11.5), fs)}
			w.NoteEditor.LineHeight = 1.55
			w.NoteEditor.Theme = &noteTheme
			w.NoteEditor.SoftWrap = true
			w.NoteEditor.FitContent = true
			w.NoteEditor.NoScrollbars = true
			w.NoteEditor.NoActiveLine = true
			w.NoteEditor.NoFolding = true
			w.NoteEditor.NoIndentGuides = true
			w.NoteEditor.LineNumbers = editor.LineNumbersOff
			w.NoteEditor.OnInput = func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputKeyDown {
					if ev.Key == ui.KeyEnter && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
						w.commitActiveAnnotationEdit()
						return true
					}
					if ev.Key == ui.KeyEscape {
						w.commitActiveAnnotationEdit()
						return true
					}
					if ev.Key == ui.KeyV && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0 {
						if (ev.Mods & ui.Shift) != 0 {
							w.pasteImageIntoNoteEditor(false)
							return true
						}
						if strings.TrimSpace(mygo.Clipboard.ReadText()) == "" && len(mygo.Clipboard.ReadImage()) > 0 {
							w.pasteImageIntoNoteEditor(true)
							return true
						}
					}
				}
				return false
			}

			edBg := t.Surface
			if w.currentConfig().GlassEffect {
				edBg = liquidglass.FillSubtle(t.Dark)
			}
			edBox := ui.Box(c.Key("ann-ed-box-"+n.ID)).FillWidth().MinHeight(34).Radius(6).
				Background(edBg).Border(1.5, t.Accent.Alpha(0.58)).Padding(5, 8).Clip()
			edBox.Children(func() {
				edEl := editor.View(c.Key("ann-ed-view-"+n.ID), w.NoteEditor).FillWidth().FocusRingColor(ui.Transparent)
				if w.NoteEditorNeedFocus {
					edEl.Focus()
					w.NoteEditorNeedFocus = false
				}
			})
			w.syncNoteEditorDraftLive()
		}

		// 3. 当前编辑块之后的已渲染块（点击可立即切到该块编辑）
		if strings.TrimSpace(w.NoteEditSuffix) != "" {
			sufBlocks := livepreview.SplitNoteBlocks(w.NoteEditSuffix)
			baseIdx := 1
			if strings.TrimSpace(w.NoteEditPrefix) != "" {
				baseIdx += len(livepreview.SplitNoteBlocks(w.NoteEditPrefix))
			}
			for i, blk := range sufBlocks {
				targetIdx := baseIdx + i
				bWrap := ui.Box(c.Key(fmt.Sprintf("ann-suf-%s-%d", n.ID, i))).
					FillWidth().Padding(2, 4).Radius(5).Cursor(ui.CursorText)
				if bWrap.Hovered() {
					bWrap.Background(hoverBg)
				}
				bWrap.Children(func() {
					bOpts := baseRenderOpts
					bOpts.KeyPrefix = fmt.Sprintf("ann-suf-md-%s-%d", n.ID, i)
					livepreview.RenderMarkdownNoteBlock(c, blk, bOpts)
				})
				if bWrap.Clicked() {
					w.commitActiveAnnotationEdit()
					if cur := w.findNoteByID(tab, n.ID); cur != nil {
						w.beginEditAnnotationBlock(*cur, targetIdx)
					}
					return
				}
			}
		}

		// 4. 极简无边框底部 3 图标插入条（图片 / 行内公式 / 块级公式 + 自动保存提示）
		ui.Row(c).FillWidth().Padding(6, 0, 0, 0).Gap(2).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(line.Alpha(0.8)).Children(func() {
			miniBtn := func(key, tip string, ic *ui.SVG) bool {
				b := ui.Button(c.Key(key), "").KeepFocus().Label(tip).Tooltip(tip).
					Size(24, 24).Padding(0).Radius(5).Center().Cursor(ui.CursorPointer).
					Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted)
				if b.Hovered() {
					b.Background(hoverBg).TextColor(t.Text)
				}
				b.Children(func() { ui.Icon(c, ic).FontSize(14) })
				return b.Clicked()
			}
			if miniBtn("ann-ins-img-"+n.ID, i18n.T("粘贴截图或插入本地图片 (Ctrl+V)", "Paste screenshot or insert image (Ctrl+V)"), icons.Image) {
				if !w.pasteImageIntoNoteEditor(true) {
					w.insertLocalImageIntoNoteEditor()
				}
			}
			if miniBtn("ann-ins-inl-math-"+n.ID, i18n.T("插入行内公式 $...$", "Insert inline math $...$"), icons.MathFormula) {
				w.insertTextIntoNoteEditor(`$\alpha + \beta$`)
				w.syncNoteEditorDraftLive()
			}
			if miniBtn("ann-ins-blk-math-"+n.ID, i18n.T("新增块级公式 $$...$$", "Insert math block $$...$$"), icons.MathBlock) {
				w.commitActiveAnnotationEdit()
				if cur := w.findNoteByID(tab, n.ID); cur != nil {
					nextBody := strings.TrimSpace(cur.Body)
					if nextBody != "" {
						nextBody += "\n\n"
					}
					nextBody += "$$\n\\frac{a}{b}\n$$"
					w.UpdateAnnotationBody(cur.ID, nextBody)
					if updated := w.findNoteByID(tab, n.ID); updated != nil {
						blks := livepreview.SplitNoteBlocks(updated.Body)
						w.beginEditAnnotationBlock(*updated, max(0, len(blks)-1))
					}
				}
			}
			ui.Spacer(c)
			ui.Text(c, i18n.T("自动保存 · Esc 退出", "Auto-saved · Esc to exit")).FontSize(fs - 1.5).TextColor(faintText)
		})
	})
}

func (w *WindowController) findNoteByID(tab *EditorTab, id string) *annotations.Note {
	if tab == nil {
		return nil
	}
	for i := range tab.Notes {
		if tab.Notes[i].ID == id {
			return &tab.Notes[i]
		}
	}
	return nil
}
