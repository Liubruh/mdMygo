package pdfannot

const maxHistoryDepth = 50

// History 管理 PDF 批注与页面编辑的撤销/重做快照栈。
type History struct {
	undo []DocumentState
	redo []DocumentState
}

// NewHistory 创建新的撤销/重做历史管理器。
func NewHistory() *History {
	return &History{}
}

// Push 在修改状态前压入当前快照并清空重做栈。
func (h *History) Push(cur DocumentState) {
	if h == nil {
		return
	}
	h.undo = append(h.undo, CloneState(cur))
	if len(h.undo) > maxHistoryDepth {
		drop := len(h.undo) - maxHistoryDepth
		copy(h.undo, h.undo[drop:])
		for i := maxHistoryDepth; i < len(h.undo); i++ {
			h.undo[i] = DocumentState{}
		}
		h.undo = h.undo[:maxHistoryDepth]
	}
	h.redo = nil
}

// CanUndo 返回是否存在可撤销操作。
func (h *History) CanUndo() bool { return h != nil && len(h.undo) > 0 }

// CanRedo 返回是否存在可重做操作。
func (h *History) CanRedo() bool { return h != nil && len(h.redo) > 0 }

// Undo 撤销到上一个快照，并将当前状态压入重做栈。
func (h *History) Undo(cur DocumentState) (DocumentState, bool) {
	if !h.CanUndo() {
		return cur, false
	}
	h.redo = append(h.redo, CloneState(cur))
	last := len(h.undo) - 1
	prev := h.undo[last]
	h.undo[last] = DocumentState{}
	h.undo = h.undo[:last]
	return CloneState(prev), true
}

// Redo 恢复最近撤销的快照，并将当前状态压入撤销栈。
func (h *History) Redo(cur DocumentState) (DocumentState, bool) {
	if !h.CanRedo() {
		return cur, false
	}
	h.undo = append(h.undo, CloneState(cur))
	last := len(h.redo) - 1
	next := h.redo[last]
	h.redo[last] = DocumentState{}
	h.redo = h.redo[:last]
	return CloneState(next), true
}

// Clear 清空撤销/重做栈。
func (h *History) Clear() {
	if h == nil {
		return
	}
	h.undo = nil
	h.redo = nil
}
