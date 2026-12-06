package pdfannot

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxSidecarBytes = 32 << 20

var sidecarLocks sync.Map // normalized sidecar path -> *sync.Mutex

func lockSidecarPath(sidecar string) func() {
	key := strings.ToLower(filepath.Clean(sidecar))
	v, _ := sidecarLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// SidecarPath 返回 PDF 文档对应的伴生批注 JSON 路径：<pdfDir>/.mdmygo/<pdfBase>.notes.json。
// 该路径以点目录隐藏，绝不改动原始 PDF 文件，且随文件夹同步迁移。
func SidecarPath(pdfPath string) string {
	pdfPath = strings.TrimSpace(pdfPath)
	if pdfPath == "" {
		return ""
	}
	if abs, err := filepath.Abs(pdfPath); err == nil {
		pdfPath = abs
	}
	return filepath.Join(filepath.Dir(pdfPath), ".mdmygo", filepath.Base(pdfPath)+".notes.json")
}

// Load 读取 PDF 伴生批注状态；若尚无伴生文件则返回空 DocumentState 与 nil。
func Load(pdfPath string) (DocumentState, error) {
	sidecar := SidecarPath(pdfPath)
	if sidecar == "" {
		return DocumentState{Version: 1}, nil
	}
	if stInfo, err := os.Stat(sidecar); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DocumentState{Version: 1}, nil
		}
		return DocumentState{Version: 1}, err
	} else if stInfo.Size() > maxSidecarBytes {
		return DocumentState{Version: 1}, fmt.Errorf("sidecar exceeds max size (%d bytes)", stInfo.Size())
	}
	data, err := os.ReadFile(sidecar)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DocumentState{Version: 1}, nil
		}
		return DocumentState{Version: 1}, err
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

// Save 原子且按路径串行写入 PDF 伴生批注状态；当批注与页面编辑均为空时自动清理空伴生文件。
func Save(pdfPath string, st DocumentState) error {
	sidecar := SidecarPath(pdfPath)
	if sidecar == "" {
		return nil
	}
	unlock := lockSidecarPath(sidecar)
	defer unlock()

	if len(st.Items) == 0 && !hasCustomPageEdits(st.PageEdits) {
		if err := os.Remove(sidecar); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	dir := filepath.Dir(sidecar)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	copied := CloneState(st)
	if copied.Version <= 0 {
		copied.Version = 1
	}
	pageOrder := make(map[string]int, len(st.PageEdits))
	for i, e := range st.PageEdits {
		pageOrder[e.PageUID] = i
	}
	SortItems(copied.Items, pageOrder)
	if !hasCustomPageEdits(copied.PageEdits) {
		copied.PageEdits = nil
	}

	payload, err := json.MarshalIndent(copied, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, filepath.Base(sidecar)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(payload); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := replaceFileAtomic(tmpPath, sidecar); err != nil {
		return err
	}
	cleanup = false
	return nil
}
