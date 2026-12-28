package docstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxReadingHistoryEntries = 1024

// ReadingHistory 独立于标签页会话与最近文件列表，避免每次读取界面配置时复制整份历史。
type ReadingHistory struct {
	path      string
	mu        sync.Mutex
	saveMu    sync.Mutex
	positions map[string]SessionTab
	entrySeq  map[string]uint64
	seq       uint64
	timer     *time.Timer
	dirty     bool
}

// ReadingPathKey normalizes a document path using OS case-sensitivity rules.
func ReadingPathKey(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// OpenReadingHistory 读取本地位置记录。配置路径为空时只在内存中记录。
func OpenReadingHistory(settingsPath string) *ReadingHistory {
	h := &ReadingHistory{
		positions: make(map[string]SessionTab),
		entrySeq:  make(map[string]uint64),
	}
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
	if err := json.Unmarshal(data, &entries); err != nil {
		_ = os.WriteFile(h.path+".bak", data, 0o644)
		return h
	}
	for _, pos := range entries {
		key := ReadingPathKey(pos.Path)
		if key == "" {
			continue
		}
		h.seq++
		h.entrySeq[key] = h.seq
		h.positions[key] = pos
	}
	h.trimOldestLocked()
	return h
}

func (h *ReadingHistory) trimOldestLocked() {
	excess := len(h.positions) - maxReadingHistoryEntries
	if excess <= 0 {
		return
	}
	if excess == 1 {
		var oldestKey string
		var oldestSeq uint64
		first := true
		for k := range h.positions {
			s := h.entrySeq[k]
			if first || s < oldestSeq || (s == oldestSeq && k < oldestKey) {
				oldestKey = k
				oldestSeq = s
				first = false
			}
		}
		if !first {
			delete(h.positions, oldestKey)
			delete(h.entrySeq, oldestKey)
		}
		return
	}
	type keySeq struct {
		key string
		seq uint64
	}
	items := make([]keySeq, 0, len(h.positions))
	for k := range h.positions {
		items = append(items, keySeq{key: k, seq: h.entrySeq[k]})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].seq != items[j].seq {
			return items[i].seq < items[j].seq
		}
		return items[i].key < items[j].key
	})
	for _, item := range items[:excess] {
		delete(h.positions, item.key)
		delete(h.entrySeq, item.key)
	}
}

func (h *ReadingHistory) Lookup(path string) (SessionTab, bool) {
	key := ReadingPathKey(path)
	if key == "" {
		return SessionTab{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	pos, ok := h.positions[key]
	return pos, ok
}

func (pos SessionTab) AtStart() bool {
	return pos.ScrollY <= 0 && pos.TopLine <= 1 && pos.LineOffset <= 0 && pos.PDFPage <= 0 && pos.PDFPageOffset <= 0
}

// Remember 只保存有偏移的位置，主动回到文首会清除旧记录。
func (h *ReadingHistory) Remember(pos SessionTab) {
	key := ReadingPathKey(pos.Path)
	if key == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	prev, exists := h.positions[key]
	if pos.AtStart() {
		if !exists {
			return
		}
		delete(h.positions, key)
		delete(h.entrySeq, key)
	} else {
		if exists && prev == pos {
			return
		}
		h.seq++
		h.entrySeq[key] = h.seq
		h.positions[key] = pos
		h.trimOldestLocked()
	}
	h.scheduleSave()
}

// RemapPaths 在工作区移动、重命名或删除文件时同步更新已关闭文档的记录。
func (h *ReadingHistory) RemapPaths(remap func(string) (string, bool)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	type movedEntry struct {
		pos SessionTab
		seq uint64
	}
	var moved []movedEntry
	for key, pos := range h.positions {
		if next, ok := remap(pos.Path); ok {
			seq := h.entrySeq[key]
			delete(h.positions, key)
			delete(h.entrySeq, key)
			pos.Path = next
			moved = append(moved, movedEntry{pos: pos, seq: seq})
		}
	}
	for _, m := range moved {
		if key := ReadingPathKey(m.pos.Path); key != "" {
			h.positions[key] = m.pos
			h.entrySeq[key] = m.seq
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
	type orderedEntry struct {
		pos SessionTab
		seq uint64
	}
	ordered := make([]orderedEntry, 0, len(h.positions))
	for k, pos := range h.positions {
		ordered = append(ordered, orderedEntry{pos: pos, seq: h.entrySeq[k]})
	}
	h.mu.Unlock()
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].seq != ordered[j].seq {
			return ordered[i].seq < ordered[j].seq
		}
		return ReadingPathKey(ordered[i].pos.Path) < ReadingPathKey(ordered[j].pos.Path)
	})
	entries := make([]SessionTab, len(ordered))
	for i, item := range ordered {
		entries[i] = item.pos
	}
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
