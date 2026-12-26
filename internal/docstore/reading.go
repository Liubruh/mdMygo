package docstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ReadingHistory 独立于标签页会话与最近文件列表，避免每次读取界面配置时复制整份历史。
type ReadingHistory struct {
	path      string
	mu        sync.Mutex
	saveMu    sync.Mutex
	positions map[string]SessionTab
	timer     *time.Timer
	dirty     bool
}

func readingKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// OpenReadingHistory 读取本地位置记录。配置路径为空时只在内存中记录。
func OpenReadingHistory(settingsPath string) *ReadingHistory {
	h := &ReadingHistory{positions: make(map[string]SessionTab)}
	if settingsPath == "" {
		return h
	}
	h.path = filepath.Join(filepath.Dir(settingsPath), "reading-positions.json")
	data, err := os.ReadFile(h.path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			h.path = "" // 读取失败时不覆盖现有文件
		}
		return h
	}
	var entries []SessionTab
	if json.Unmarshal(data, &entries) == nil {
		for _, pos := range entries {
			if pos.Path != "" {
				h.positions[readingKey(pos.Path)] = pos
			}
		}
	}
	return h
}

func (h *ReadingHistory) Lookup(path string) (SessionTab, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pos, ok := h.positions[readingKey(path)]
	return pos, ok
}

func (pos SessionTab) AtStart() bool {
	return pos.ScrollY <= 0 && pos.TopLine <= 1 && pos.LineOffset <= 0 && pos.PDFPage <= 0 && pos.PDFPageOffset <= 0
}

// Remember 只保存有偏移的位置，主动回到文首会清除旧记录。
func (h *ReadingHistory) Remember(pos SessionTab) {
	if pos.Path == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	key := readingKey(pos.Path)
	prev, exists := h.positions[key]
	if pos.AtStart() {
		if !exists {
			return
		}
		delete(h.positions, key)
	} else {
		if prev == pos {
			return
		}
		h.positions[key] = pos
	}
	h.scheduleSave()
}

// RemapPaths 在工作区移动、重命名或删除文件时同步更新已关闭文档的记录。
func (h *ReadingHistory) RemapPaths(remap func(string) (string, bool)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var moved []SessionTab
	for key, pos := range h.positions {
		if next, ok := remap(pos.Path); ok {
			delete(h.positions, key)
			pos.Path = next
			moved = append(moved, pos)
		}
	}
	for _, pos := range moved {
		if pos.Path != "" {
			h.positions[readingKey(pos.Path)] = pos
		}
	}
	if len(moved) > 0 {
		h.scheduleSave()
	}
}

func (h *ReadingHistory) scheduleSave() {
	if h.path == "" {
		return
	}
	h.dirty = true
	if h.timer == nil {
		h.timer = time.AfterFunc(500*time.Millisecond, func() { _ = h.Flush() })
	}
}

// Flush 合并短时间内的多次关闭/切换，退出时同步等待最后一次写入完成。
func (h *ReadingHistory) Flush() error {
	// 序列化及写盘期间仍允许界面查询、更新历史。
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	h.mu.Lock()
	if !h.dirty {
		h.mu.Unlock()
		return nil
	}
	h.dirty = false
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	entries := make([]SessionTab, 0, len(h.positions))
	for _, pos := range h.positions {
		entries = append(entries, pos)
	}
	h.mu.Unlock()
	data, err := json.Marshal(entries)
	if err == nil {
		err = writeJSONAtomic(h.path, data)
	}
	if err != nil {
		h.mu.Lock()
		h.dirty = true
		h.mu.Unlock()
	}
	return err
}
