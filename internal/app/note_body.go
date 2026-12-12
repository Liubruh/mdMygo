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

// noteBodyView 描述一条批注正文的 Typora 块级即时渲染 / 原地块编辑视图，
// Markdown 批注抽屉与 PDF 批注抽屉共用同一套渲染、粘贴贴图与插入逻辑。
type noteBodyView struct {
	Key       string
	Body      string
	Editing   bool
	Prefix    string
	Suffix    string
	Editor    *editor.State
	NeedFocus  *bool
	Opts       livepreview.MarkdownNoteRenderOpts
	EdTheme    *editor.Theme
	BaseDir    string
	Empty      string
	EdBg       ui.Color
	EditorMinH float32
	Begin      func(blockIdx int)
	Commit     func()
	Changed    func()
	SaveImage  func(data []byte) (link, name string, err error)
}

func newNoteEditorState(body, placeholder string) *editor.State {
	buf := editor.NewBuffer(body)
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

func (w *WindowController) insertImageBytesIntoNote(ed *editor.State, needFocus *bool, save func([]byte) (string, string, error), data []byte) bool {
	if ed == nil || ed.Buffer == nil || save == nil || len(data) == 0 {
		return false
	}
	applySaved := func(link, name string, err error) bool {
		if err != nil {
			w.notify(i18n.T("保存批注图片失败", "Failed to Save Note Image"), err.Error(), "error")
			return false
		}
		insertIntoNoteEditor(ed, fmt.Sprintf("\n![%s](%s)\n", name, link), needFocus)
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
			insertIntoNoteEditor(ed, fmt.Sprintf("\n![%s](%s)\n", name, link), needFocus)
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
			insertIntoNoteEditor(ed, fmt.Sprintf("\n![%s](%s)\n", alt, link), needFocus)
			if after != nil {
				after()
			}
		})
	}()
}

func (w *WindowController) renderNoteBody(c *ui.Context, v noteBodyView, fs float32, line, hoverBg, faintText ui.Color) {
	t := c.Theme()
	blockRow := func(prefix string, i int, blk livepreview.NoteBlock, targetIdx int, commitFirst bool) {
		bWrap := ui.Box(c.Key(fmt.Sprintf("%s-%s-%d", prefix, v.Key, i))).FillWidth().Padding(2, 4).Radius(5).Cursor(ui.CursorText)
		if bWrap.Hovered() {
			bWrap.Background(hoverBg)
		}
		bWrap.Children(func() {
			o := v.Opts
			o.KeyPrefix = fmt.Sprintf("%s-md-%s-%d", prefix, v.Key, i)
			livepreview.RenderMarkdownNoteBlock(c, blk, o)
		})
		if bWrap.Clicked() {
			if commitFirst && v.Commit != nil {
				v.Commit()
			}
			if v.Begin != nil {
				v.Begin(targetIdx)
			}
		}
	}

	if !v.Editing || v.Editor == nil || v.Editor.Buffer == nil {
		if strings.TrimSpace(v.Body) == "" && v.Empty != "" {
			box := ui.Box(c.Key("note-empty-" + v.Key)).FillWidth().Padding(4, 6).Radius(5).Cursor(ui.CursorPointer)
			if box.Hovered() {
				box.Background(hoverBg)
			}
			box.Children(func() { ui.Text(c, v.Empty).FontSize(fs - 0.2).TextColor(faintText).FillWidth() })
			if box.Clicked() && v.Begin != nil {
				v.Begin(0)
			}
			return
		}
		ui.Column(c.Key("note-lp-" + v.Key)).FillWidth().Gap(6).Children(func() {
			for i, blk := range livepreview.SplitNoteBlocks(v.Body) {
				blockRow("note-blk", i, blk, i, false)
			}
		})
		return
	}

	ui.Column(c.Key("note-live-ed-" + v.Key)).FillWidth().Gap(6).Children(func() {
		preN := 0
		if strings.TrimSpace(v.Prefix) != "" {
			pre := livepreview.SplitNoteBlocks(v.Prefix)
			preN = len(pre)
			for i, blk := range pre {
				blockRow("note-pre", i, blk, i, true)
			}
		}

		ed := v.Editor
		noteTheme := *v.EdTheme
		noteTheme.Background = livepreview.TransparentEditorColor
		noteTheme.ActiveLine = livepreview.TransparentEditorColor
		ed.Font = ui.Font{Family: livepreview.MonoFont, Size: max(float32(11.5), fs)}
		ed.LineHeight = 1.55
		ed.Theme = &noteTheme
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
			if ev.Key == ui.KeyEscape || (ev.Key == ui.KeyEnter && (ev.Mods&(ui.Ctrl|ui.Cmd)) != 0) {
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
			return false
		}

		edBg := t.Surface
		if v.EdBg.A > 0 {
			edBg = v.EdBg
		}
		edMinH := max(float32(34), v.EditorMinH)
		ui.Box(c.Key("note-ed-box-"+v.Key)).FillWidth().MinHeight(edMinH).Radius(8).
			Background(edBg).Border(1.2, t.Accent.Alpha(0.48)).Padding(6, 9).Clip().Children(func() {
			edEl := editor.View(c.Key("note-ed-view-"+v.Key), ed).FillWidth().MinHeight(max(float32(24), edMinH-12)).FocusRingColor(ui.Transparent)
			if v.NeedFocus != nil && *v.NeedFocus {
				*v.NeedFocus = false
				edEl.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})
		if v.Changed != nil {
			v.Changed()
		}

		if strings.TrimSpace(v.Suffix) != "" {
			for i, blk := range livepreview.SplitNoteBlocks(v.Suffix) {
				blockRow("note-suf", i, blk, preN+1+i, true)
			}
		}

		ui.Row(c).FillWidth().Padding(6, 12, 0, 0).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(line.Alpha(0.8)).Children(func() {
			ui.Spacer(c)
			ui.Text(c, i18n.T("自动保存 · Esc 退出", "Auto-saved · Esc to exit")).FontSize(fs - 1.5).TextColor(faintText)
		})
	})
}
