package annotations

const maxHistoryDepth = 50

type historyEntry struct {
	notes  []Note
	bufVer uint64
}

// CloneNotes 返回批注切片的独立深拷贝（Note 仅含值类型字段）。
func CloneNotes(notes []Note) []Note {
	if len(notes) == 0 {
		return nil
	}
	cp := make([]Note, len(notes))
	copy(cp, notes)
	return cp
}

// History 管理 Markdown 文档批注的撤销/重做栈，并与编辑器缓冲区版本号协调，避免抢占正文撤回。
type History struct {
	undo []historyEntry
	redo []historyEntry
}

// NewHistory 创建新的批注撤销/重做历史管理器。
func NewHistory() *History {
	return &History{}
}

// Push 在修改批注前压入当前批注快照及缓冲区版本号，并清空重做栈。
func (h *History) Push(cur []Note, bufVer uint64) {
	if h == nil {
		return
	}
	h.undo = append(h.undo, historyEntry{notes: CloneNotes(cur), bufVer: bufVer})
	if len(h.undo) > maxHistoryDepth {
		drop := len(h.undo) - maxHistoryDepth
		copy(h.undo, h.undo[drop:])
		for i := maxHistoryDepth; i < len(h.undo); i++ {
			h.undo[i] = historyEntry{}
		}
		h.undo = h.undo[:maxHistoryDepth]
	}
	h.redo = nil
}

// CanUndo 返回是否存在可撤销的批注操作。
func (h *History) CanUndo() bool { return h != nil && len(h.undo) > 0 }

// CanRedo 返回是否存在可重做的批注操作。
func (h *History) CanRedo() bool { return h != nil && len(h.redo) > 0 }

// ShouldUndo 判断当前 Ctrl+Z 是否应优先撤回批注（正文版本未变或编辑器无可撤回内容时）。
func (h *History) ShouldUndo(curBufVer uint64, editorCanUndo bool) bool {
	if !h.CanUndo() {
		return false
	}
	return h.undo[len(h.undo)-1].bufVer == curBufVer || !editorCanUndo
}

// ShouldRedo 判断当前 Ctrl+Y / Ctrl+Shift+Z 是否应优先重做批注。
func (h *History) ShouldRedo(curBufVer uint64, editorCanRedo bool) bool {
	if !h.CanRedo() {
		return false
	}
	return h.redo[len(h.redo)-1].bufVer == curBufVer || !editorCanRedo
}

// Undo 撤销上一次批注变更，并将当前快照压入重做栈。
func (h *History) Undo(cur []Note, curBufVer uint64, editorCanUndo bool) ([]Note, bool) {
	if !h.ShouldUndo(curBufVer, editorCanUndo) {
		return cur, false
	}
	h.redo = append(h.redo, historyEntry{notes: CloneNotes(cur), bufVer: curBufVer})
	last := len(h.undo) - 1
	prev := h.undo[last]
	h.undo[last] = historyEntry{}
	h.undo = h.undo[:last]
	return CloneNotes(prev.notes), true
}

// Redo 恢复最近撤销的批注变更，并将当前快照压入撤销栈。
func (h *History) Redo(cur []Note, curBufVer uint64, editorCanRedo bool) ([]Note, bool) {
	if !h.ShouldRedo(curBufVer, editorCanRedo) {
		return cur, false
	}
	h.undo = append(h.undo, historyEntry{notes: CloneNotes(cur), bufVer: curBufVer})
	last := len(h.redo) - 1
	next := h.redo[last]
	h.redo[last] = historyEntry{}
	h.redo = h.redo[:last]
	return CloneNotes(next.notes), true
}

// Clear 清空撤销/重做栈。
func (h *History) Clear() {
	if h == nil {
		return
	}
	h.undo = nil
	h.redo = nil
}
