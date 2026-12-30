package docstore

import (
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"
)

// ExternalChange 仅在文档版本仍一致时生效。读文件、比较及合并均可在后台完成。
type ExternalChange struct {
	manager    *Manager
	revision   uint64
	info       os.FileInfo
	disk, next string
	conflict   bool
	Edits      []editor.Edit // 以当前编辑器缓冲区的 LF 字节偏移为准
}

// 文件系统可能合并时间戳，外部编辑器也可能主动保留它。即使未收到文件通知，
// 也要定期核对内容，同时避免空闲文件和大体积未保存文件每两秒全量重读磁盘。
const (
	contentVerifyInterval    = 10 * time.Second
	largeFilePollVerifyBytes = 512 * 1024
)

// ReadExternalChange 文件通知和显式刷新使用 force，只有后台轮询可以延后内容复核。
func (m *Manager) ReadExternalChange(force bool) *ExternalChange {
	return m.readExternalChange(force, time.Now())
}

func (m *Manager) readExternalChange(force bool, now time.Time) *ExternalChange {
	m.mu.RLock()
	path, mod, size := m.path, m.modTime, m.size
	base, local, revision, conflict := m.savedContent, m.content, m.revision, m.conflict
	edited, verifyAfter := m.edited, m.verifyAfter
	m.mu.RUnlock()
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	sameMetadata := info.ModTime().Equal(mod) && info.Size() == size
	canDefer := !edited || info.Size() > largeFilePollVerifyBytes
	if !force && !conflict && canDefer && sameMetadata && now.Before(verifyAfter) {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	// 写入途中又被修改或替换，留给下一次通知或定时检查。
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(info, after) || !after.ModTime().Equal(info.ModTime()) || after.Size() != int64(len(data)) || info.Size() != after.Size() {
		return nil
	}
	// 只缓存已确认未变的结果。读取失败、冲突或尚未在 UI 应用的更新都需要下轮重试。
	if !force && !conflict && sameMetadata && string(data) == base {
		if canDefer {
			m.mu.Lock()
			if m.revision == revision {
				m.verifyAfter = now.Add(contentVerifyInterval)
			}
			m.mu.Unlock()
		}
		return nil
	}
	disk := string(data)
	change := &ExternalChange{manager: m, revision: revision, info: after, disk: disk, next: local}
	if disk == base || disk == local {
		return change
	}
	old, incoming := editor.NewBuffer(local), editor.NewBuffer(disk)
	change.next = disk
	if local != base {
		change.next, change.conflict = mergeDocument(base, old, incoming)
	}
	if !change.conflict {
		change.Edits = diffEdits(old, incoming)
	}
	return change
}

func mergeDocument(base string, local, disk *editor.Buffer) (merged string, conflict bool) {
	saved := editor.NewBuffer(base)
	edits, ok := rebaseLocal(diffEdits(saved, local), diffEdits(saved, disk))
	if !ok {
		return "", true
	}
	if len(edits) > 0 {
		disk.EditRemote(edits...)
	}
	return BufferText(disk), false
}

// ApplyExternalChange 在 UI 线程复查版本，防止后台读取期间用户的新输入被覆盖。
func (m *Manager) ApplyExternalChange(change *ExternalChange) (reloaded, conflict bool) {
	if change == nil || change.manager != m || !m.saveMu.TryLock() {
		return false, false
	}
	m.mu.Lock()
	if change.revision != m.revision {
		m.mu.Unlock()
		m.saveMu.Unlock()
		return false, false
	}
	wasConflict, wasEdited := m.conflict, m.edited
	m.conflict = change.conflict
	if !change.conflict {
		reloaded = m.content != change.next
		m.content, m.savedContent = change.next, change.disk
		m.edited = change.next != change.disk
		m.modTime, m.size = change.info.ModTime(), change.info.Size()
		m.verifyAfter = time.Time{}
		m.readOnly = change.info.Mode().Perm()&0o200 == 0
	}
	m.revision++
	notify := reloaded || wasConflict != m.conflict || wasEdited != m.edited
	m.mu.Unlock()
	m.saveMu.Unlock()
	if notify {
		m.notify()
	}
	return reloaded, change.conflict
}

// BufferText 保留每行的原始换行符，避免 Windows 文档被误判为全篇修改。
func BufferText(b *editor.Buffer) string {
	var out strings.Builder
	out.Grow(b.Len())
	_, _ = b.WriteTo(&out)
	return out.String()
}

// DraftBase 保留未保存编辑对应的磁盘版本，恢复草稿时仍可识别外部改动。
func (m *Manager) DraftBase() *string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	base := m.savedContent
	return &base
}

// RestoreDraft 在刚刚打开的文件上恢复草稿。冲突时保留原基线，避免下次自动保存覆盖磁盘。
func (m *Manager) RestoreDraft(d DraftSnapshot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	disk := m.savedContent
	next := d.Content
	m.conflict = false
	if d.BaseContent != nil && *d.BaseContent != disk && next != disk {
		merged, conflict := mergeDocument(*d.BaseContent, editor.NewBuffer(next), editor.NewBuffer(disk))
		if conflict {
			m.conflict = true
			m.savedContent = *d.BaseContent
		} else {
			next = merged
		}
	}
	m.revision++
	m.content, m.edited = next, next != m.savedContent
}

// TextEdits 返回把当前缓冲区更新到目标文本所需的局部编辑。
func TextEdits(old, next string) []editor.Edit {
	return diffEdits(editor.NewBuffer(old), editor.NewBuffer(next))
}

// diffEdits 先对比完整行，再缩小到真正不同的 UTF-8 字符区间。
// 保留未修改的区间，供编辑器平移光标、选区和撤销记录。
func diffEdits(old, next *editor.Buffer) []editor.Edit {
	d := editor.DiffState{Old: old, New: next}
	offset := func(b *editor.Buffer, line int) int {
		if line >= b.LineCount() {
			return b.Len()
		}
		return b.Offset(editor.Pos{Line: line})
	}
	var edits []editor.Edit
	for _, h := range d.Hunks() {
		start, end := offset(old, h.OldStart), offset(old, h.OldEnd)
		a, b := old.Slice(start, end), next.Slice(offset(next, h.NewStart), offset(next, h.NewEnd))
		prefix := 0
		for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
			prefix++
		}
		for prefix > 0 && prefix < len(a) && !utf8.RuneStart(a[prefix]) {
			prefix--
		}
		suffix := 0
		for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-suffix-1] == b[len(b)-suffix-1] {
			suffix++
		}
		for suffix > 0 && !utf8.RuneStart(a[len(a)-suffix]) {
			suffix--
		}
		edits = append(edits, editor.Edit{Start: start + prefix, End: end - suffix, Text: b[prefix : len(b)-suffix]})
	}
	return edits
}

// rebaseLocal 将基于共同保存版本的本地编辑，平移到磁盘新版本上。
// 相同改动只保留一次，交叉替换或同位置的不同插入必须由用户决定。
func rebaseLocal(local, disk []editor.Edit) ([]editor.Edit, bool) {
	var result []editor.Edit
	shift := 0
	for _, edit := range local {
		duplicate := false
		for len(disk) > 0 {
			other := disk[0]
			if other == edit {
				duplicate = true
			} else if edit.Start == other.Start && edit.Start == edit.End && other.Start == other.End {
				return nil, false
			} else if edit.End <= other.Start {
				break
			} else if other.End > edit.Start {
				return nil, false
			}
			shift += len(other.Text) - (other.End - other.Start)
			disk = disk[1:]
			if duplicate {
				break
			}
		}
		if !duplicate {
			edit.Start += shift
			edit.End += shift
			result = append(result, edit)
		}
	}
	return result, true
}
