package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/i18n"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui/editor"
)

var (
	clipboardReadTextFn = func() string {
		defer func() { _ = recover() }()
		return mygo.Clipboard.ReadText()
	}
	clipboardReadImageFn = func() []byte {
		defer func() { _ = recover() }()
		return mygo.Clipboard.ReadImage()
	}
	clipboardReadPNGFormatFn = func() ([]byte, error) {
		defer func() { _ = recover() }()
		return mygo.Clipboard.ReadFormat(transfer.PNG)
	}
	clipboardReadFilesFn = func() ([]string, error) {
		defer func() { _ = recover() }()
		return mygo.Clipboard.ReadFiles()
	}
)

func readClipboardText() string {
	if clipboardReadTextFn == nil {
		return ""
	}
	return clipboardReadTextFn()
}

func readClipboardImageSource() (data []byte, filePaths []string) {
	if clipboardReadImageFn != nil {
		if b := clipboardReadImageFn(); len(b) > 0 {
			return b, nil
		}
	}
	if clipboardReadPNGFormatFn != nil {
		if b, err := clipboardReadPNGFormatFn(); err == nil && len(b) > 0 {
			return b, nil
		}
	}
	if clipboardReadFilesFn != nil {
		if paths, err := clipboardReadFilesFn(); err == nil && len(paths) > 0 {
			var imgPaths []string
			for _, p := range paths {
				if strings.TrimSpace(p) == "" {
					continue
				}
				switch strings.ToLower(filepath.Ext(p)) {
				case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
					imgPaths = append(imgPaths, p)
				}
			}
			if len(imgPaths) > 0 {
				return nil, imgPaths
			}
		}
	}
	return nil, nil
}

func readClipboardImage() []byte {
	data, paths := readClipboardImageSource()
	if len(data) > 0 {
		return data
	}
	if len(paths) > 0 {
		return readFirstImageFileBytes(paths)
	}
	return nil
}

func readFirstImageFileBytes(paths []string) []byte {
	const maxClipboardImageFileBytes = 32 << 20
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		default:
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.Size() <= 0 || st.Size() > maxClipboardImageFileBytes {
			continue
		}
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			return data
		}
	}
	return nil
}

func detectImageExt(data []byte) string {
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return ".png"
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return ".jpg"
	case len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))):
		return ".gif"
	case len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return ".webp"
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		return ".bmp"
	default:
		return ".png"
	}
}

func writeUniqueImageFile(saveDir, prefix string, data []byte) (string, error) {
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return "", err
	}
	if prefix == "" {
		prefix = "img"
	}
	ext := detectImageExt(data)
	stamp := time.Now().Format("20060102-150405.000")
	const maxSeq = 10000
	for seq := 0; seq < maxSeq; seq++ {
		name := fmt.Sprintf("%s-%s%s", prefix, stamp, ext)
		if seq > 0 {
			name = fmt.Sprintf("%s-%s-%d%s", prefix, stamp, seq, ext)
		}
		fullPath := filepath.Join(saveDir, name)
		f, err := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", err
		}
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			_ = os.Remove(fullPath)
			return "", writeErr
		}
		if closeErr != nil {
			_ = os.Remove(fullPath)
			return "", closeErr
		}
		return name, nil
	}
	return "", fmt.Errorf("could not allocate unique image filename in %s", saveDir)
}

func (w *WindowController) saveImageBytesForPath(docPath string, data []byte, prefix string) (linkPath, name string, err error) {
	var saveDir, relPrefix string
	if docPath != "" {
		saveDir = filepath.Join(filepath.Dir(docPath), "assets")
		relPrefix = "assets/"
	} else {
		saveDir = filepath.Join(os.TempDir(), "mdmygo-images")
	}
	name, err = writeUniqueImageFile(saveDir, prefix, data)
	if err != nil {
		return "", "", err
	}
	if relPrefix != "" {
		return relPrefix + name, name, nil
	}
	return filepath.Join(saveDir, name), name, nil
}

func (w *WindowController) insertBlockSnippetIntoTab(tab *EditorTab, snippet string, selectInsideOffset int) {
	w.insertBlockSnippetCore(tab, snippet, selectInsideOffset, true)
}

func (w *WindowController) insertBlockSnippetCore(tab *EditorTab, snippet string, selectInsideOffset int, autoSave bool) {
	if tab == nil || tab.Editor == nil || tab.Editor.Buffer == nil {
		return
	}
	w.escapeReplacedBlockForEdit(tab, "")
	b := tab.Editor.Buffer
	pos := tab.Editor.CursorPos()
	lineText := b.Line(pos.Line)
	insertAt := b.Offset(editor.Pos{Line: pos.Line, Col: len(lineText)})

	prefix := "\n\n"
	if strings.TrimSpace(lineText) == "" {
		insertAt = b.Offset(editor.Pos{Line: pos.Line, Col: 0})
		if pos.Line == 0 && b.Len() == 0 {
			prefix = ""
		} else {
			prefix = "\n"
		}
	}
	suffix := "\n\n"
	full := prefix + snippet + suffix
	b.Edit(editor.Edit{Start: insertAt, End: insertAt, Text: full})

	caretPos := insertAt + len(full) - 1
	if selectInsideOffset >= 0 {
		caretPos = insertAt + len(prefix) + selectInsideOffset
	}
	if caretPos > b.Len() {
		caretPos = b.Len()
	}
	tab.Editor.Select(caretPos, caretPos)
	w.syncTabBufferToHost(tab)
	if autoSave {
		w.autoSaveTabIfNeeded(tab)
	}
}

func (w *WindowController) insertPastedImageIntoTab(tab *EditorTab, data []byte) bool {
	if tab == nil || tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil || tab.Editor.ReadOnly || len(data) == 0 {
		return false
	}
	var docPath string
	if tab.Host != nil {
		docPath = tab.Host.State().Path
	}
	applySaved := func(linkPath, name string, err error) bool {
		if err != nil {
			w.notify(i18n.T("保存剪贴板图片失败", "Failed to Save Clipboard Image"), err.Error(), "error")
			return false
		}
		if tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil || tab.Editor.ReadOnly {
			return false
		}
		w.insertBlockSnippetIntoTab(tab, fmt.Sprintf("![%s](%s)", name, linkPath), -1)
		w.assetEpoch++
		w.notify(i18n.T("已粘贴剪贴板图片", "Clipboard Image Pasted"), name, "success")
		return true
	}
	if w.Win == nil {
		linkPath, name, err := w.saveImageBytesForPath(docPath, data, "img")
		return applySaved(linkPath, name, err)
	}
	imgCopy := append([]byte(nil), data...)
	go func() {
		linkPath, name, err := w.saveImageBytesForPath(docPath, imgCopy, "img")
		w.runOnUI(func() {
			applySaved(linkPath, name, err)
		})
	}()
	return true
}

func (w *WindowController) pasteClipboardImageIntoTab(tab *EditorTab, silentIfEmpty bool) bool {
	if tab == nil || tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil || tab.Editor.ReadOnly {
		return false
	}
	data, paths := readClipboardImageSource()
	if len(data) > 0 {
		return w.insertPastedImageIntoTab(tab, data)
	}
	if len(paths) == 0 {
		if !silentIfEmpty {
			w.notify(i18n.T("剪贴板中无图片", "No Image in Clipboard"), i18n.T("请先截图或复制一张图片后再按 Ctrl+Shift+V", "Copy an image or take a screenshot before pressing Ctrl+Shift+V"), "warning")
		}
		return false
	}
	if w.Win == nil {
		fileData := readFirstImageFileBytes(paths)
		if len(fileData) == 0 {
			if !silentIfEmpty {
				w.notify(i18n.T("剪贴板中无图片", "No Image in Clipboard"), i18n.T("请先截图或复制一张图片后再按 Ctrl+Shift+V", "Copy an image or take a screenshot before pressing Ctrl+Shift+V"), "warning")
			}
			return false
		}
		return w.insertPastedImageIntoTab(tab, fileData)
	}
	var docPath string
	if tab.Host != nil {
		docPath = tab.Host.State().Path
	}
	pathsCopy := append([]string(nil), paths...)
	go func() {
		fileData := readFirstImageFileBytes(pathsCopy)
		if len(fileData) == 0 {
			if !silentIfEmpty {
				w.runOnUI(func() {
					w.notify(i18n.T("剪贴板中无图片", "No Image in Clipboard"), i18n.T("请先截图或复制一张图片后再按 Ctrl+Shift+V", "Copy an image or take a screenshot before pressing Ctrl+Shift+V"), "warning")
				})
			}
			return
		}
		linkPath, name, err := w.saveImageBytesForPath(docPath, fileData, "img")
		w.runOnUI(func() {
			if err != nil {
				w.notify(i18n.T("保存剪贴板图片失败", "Failed to Save Clipboard Image"), err.Error(), "error")
				return
			}
			if tab.IsPDF || tab.Editor == nil || tab.Editor.Buffer == nil || tab.Editor.ReadOnly {
				return
			}
			w.insertBlockSnippetIntoTab(tab, fmt.Sprintf("![%s](%s)", name, linkPath), -1)
			w.assetEpoch++
			w.notify(i18n.T("已粘贴剪贴板图片", "Clipboard Image Pasted"), name, "success")
		})
	}()
	return true
}
