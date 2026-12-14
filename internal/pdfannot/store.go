package pdfannot

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Liubruh/mdMygo/internal/annotstore"
)

var sidecarLocks sync.Map // normalized pdf path -> *sync.Mutex

func lockSidecarPath(pdfPath string) func() {
	clean := strings.TrimSpace(pdfPath)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	clean = filepath.Clean(clean)
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	v, _ := sidecarLocks.LoadOrStore(clean, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// SidecarPath 返回 PDF 文档对应的批注存储路径（文档库内为 .mdmygo/annotations/<docId>.json，外部文件为应用数据目录）。
func SidecarPath(pdfPath string) string {
	return annotstore.ResolveAnnotationPath(pdfPath, annotstore.KindPDF)
}

// LegacySidecarPath 返回旧版 v1 同目录伴生路径：<pdfDir>/.mdmygo/<pdfBase>.notes.json。
func LegacySidecarPath(pdfPath string) string {
	return annotstore.LegacySidecarPath(pdfPath)
}

// Load 读取 PDF 批注状态（按 OS FileID / 指纹 / 路径匹配，并兼容旧版伴生文件）；若尚无记录则返回空 DocumentState 与 nil。
func Load(pdfPath string) (DocumentState, error) {
	data, _, _, found, err := annotstore.ReadPayload(pdfPath, annotstore.KindPDF)
	if err != nil {
		return DocumentState{Version: 1}, err
	}
	if !found {
		return DocumentState{Version: 1}, nil
	}
	var st DocumentState
	if err := json.Unmarshal(data, &st); err != nil {
		return DocumentState{Version: 1}, err
	}
	if st.Version <= 0 {
		st.Version = 1
	}
	for i := range st.Items {
		it := &st.Items[i]
		if it.Type == "" {
			it.Type = AnnHighlight
		}
		if it.ID == "" {
			it.ID = NewID(string(it.Type))
		}
		it.Color = NormalizeColor(it.Color)
		if it.Type == AnnHighlight {
			it.Style = NormalizeStyle(it.Style)
		}
	}
	for i := range st.PageEdits {
		st.PageEdits[i].Rotation = NormalizeRotation(st.PageEdits[i].Rotation)
	}
	return st, nil
}

func hasCustomPageEdits(edits []PageEditOp) bool {
	for i, e := range edits {
		if e.SourcePage != i || NormalizeRotation(e.Rotation) != 0 || (e.PageUID != "" && e.PageUID != fmt.Sprintf("pg-%d", i)) {
			return true
		}
	}
	return false
}

// Save 原子且按路径串行写入 PDF 批注状态；当批注与页面编辑均为空时自动清理存储记录。
func Save(pdfPath string, st DocumentState) error {
	if strings.TrimSpace(pdfPath) == "" {
		return nil
	}
	unlock := lockSidecarPath(pdfPath)
	defer unlock()

	if len(st.Items) == 0 && !hasCustomPageEdits(st.PageEdits) {
		return annotstore.DeletePayload(pdfPath, annotstore.KindPDF)
	}

	copied := CloneState(st)
	pageOrder := make(map[string]int, len(st.PageEdits))
	for i, e := range st.PageEdits {
		pageOrder[e.PageUID] = i
	}
	SortItems(copied.Items, pageOrder)
	if !hasCustomPageEdits(copied.PageEdits) {
		copied.PageEdits = nil
	}

	_, err := annotstore.WritePayload(pdfPath, annotstore.KindPDF, func(docID string, meta annotstore.DocMeta) ([]byte, error) {
		copied.Version = 2
		copied.DocID = docID
		copied.Kind = annotstore.KindPDF
		dm := meta
		copied.DocMeta = &dm
		copied.UpdatedAt = time.Now().UTC()
		payload, merr := json.MarshalIndent(copied, "", "  ")
		if merr != nil {
			return nil, merr
		}
		return append(payload, '\n'), nil
	})
	return err
}
