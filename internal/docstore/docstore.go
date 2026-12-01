// Package docstore 实现单窗口文档管理器，取代多窗口 NSDocument 限制：
//   - 在同一个主窗口内原地打开、切换任意文件（绝不再为每个文件弹出新窗口）；
//   - 精准打开命令行/资源管理器右键传入的文件，同时记录修改状态与磁盘时间戳；
//   - 支持原子写盘、另存为、新建未命名草稿以及外部修改冲突检测与安全恢复。
package docstore

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// ErrNoPath 表示当前草稿尚未绑定磁盘路径，需通过另存为指定位置。
var ErrNoPath = errors.New("文档尚未指定保存路径")

// Manager 管理当前窗口的活动文档内容、路径、保存状态与外部修改冲突。
type Manager struct {
	mu           sync.RWMutex
	content      string
	savedContent string
	path         string
	name         string
	modTime      time.Time
	size         int64
	edited       bool
	conflict     bool
	readOnly     bool
	onChange     func()
}

// New 创建一个初始未命名文档管理器。
func New(initialContent, defaultName string) *Manager {
	if defaultName == "" {
		defaultName = "Untitled"
	}
	return &Manager{
		content:      initialContent,
		savedContent: initialContent,
		name:         defaultName,
	}
}

// SetOnChange 注册状态变化回调（如保存、切换或外部冲突发生时刷新 UI）。
func (m *Manager) SetOnChange(fn func()) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

func (m *Manager) notify() {
	m.mu.RLock()
	fn := m.onChange
	m.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// Content 返回当前编辑器文档内容。
func (m *Manager) Content() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.content
}

// Set 更新内存中的文档内容并维护 Edited 脏标记。
func (m *Manager) Set(content string) {
	m.mu.Lock()
	m.content = content
	m.edited = content != m.savedContent
	m.mu.Unlock()
}

// State 返回与 mygo.DocumentState 对齐的文档状态快照。
func (m *Manager) State() mygo.DocumentState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return mygo.DocumentState{
		Name:     m.name,
		Path:     m.path,
		Edited:   m.edited,
		Conflict: m.conflict,
		ReadOnly: m.readOnly,
	}
}

// Path 返回当前文档的绝对磁盘路径（未命名文档为空）。
func (m *Manager) Path() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.path
}

// HasUnsavedChanges 判断当前文档是否存在未落盘的用户修改。
func (m *Manager) HasUnsavedChanges() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.edited && m.content != m.savedContent
}

// OpenFile 读取磁盘文件并在原地接管当前窗口文档状态。
func (m *Manager) OpenFile(path string) (string, error) {
	if path == "" {
		return "", errors.New("文件路径为空")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("目标路径是文件夹而非文件")
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	text := string(data)

	m.mu.Lock()
	m.path = abs
	m.name = filepath.Base(abs)
	m.content = text
	m.savedContent = text
	m.modTime = info.ModTime()
	m.size = info.Size()
	m.edited = false
	m.conflict = false
	m.readOnly = info.Mode().Perm()&0o200 == 0
	m.mu.Unlock()

	m.notify()
	return text, nil
}

// NewUntitled 切换到全新未命名文档。
func (m *Manager) NewUntitled(initialContent, name string) {
	if name == "" {
		name = "Untitled"
	}
	m.mu.Lock()
	m.path = ""
	m.name = name
	m.content = initialContent
	m.savedContent = initialContent
	m.modTime = time.Time{}
	m.size = 0
	m.edited = false
	m.conflict = false
	m.readOnly = false
	m.mu.Unlock()

	m.notify()
}

// Save 保存到当前绑定路径；若未绑定路径则返回 ErrNoPath。
func (m *Manager) Save() error {
	m.mu.RLock()
	path := m.path
	m.mu.RUnlock()
	if path == "" {
		return ErrNoPath
	}
	return m.SaveAs(path)
}

// SaveAnyway 忽略外部修改冲突，强制覆盖保存当前内容。
func (m *Manager) SaveAnyway() error {
	return m.Save()
}

// SaveAs 将当前文档原子写入目标路径并绑定为当前活动文件。
func (m *Manager) SaveAs(path string) error {
	if path == "" {
		return ErrNoPath
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}

	m.mu.RLock()
	content := m.content
	m.mu.RUnlock()

	if err := writeFileAtomic(abs, []byte(content)); err != nil {
		return err
	}
	info, _ := os.Stat(abs)

	m.mu.Lock()
	m.path = abs
	m.name = filepath.Base(abs)
	m.savedContent = content
	m.edited = m.content != m.savedContent
	m.conflict = false
	m.readOnly = false
	if info != nil {
		m.modTime = info.ModTime()
		m.size = info.Size()
	}
	m.mu.Unlock()

	m.notify()
	return nil
}

// Revert 丢弃未保存修改并重新从磁盘加载最新版本。
func (m *Manager) Revert() error {
	m.mu.RLock()
	path := m.path
	m.mu.RUnlock()
	if path == "" {
		return ErrNoPath
	}
	_, err := m.OpenFile(path)
	return err
}

// CheckExternalChange 检查磁盘文件是否被外部程序修改。
//   - 若当前无未保存修改，自动静默重载并返回 reloaded=true；
//   - 若当前存在未保存修改，标记 Conflict=true 并返回 conflict=true。
func (m *Manager) CheckExternalChange() (reloaded bool, conflict bool) {
	m.mu.RLock()
	path := m.path
	prevMod := m.modTime
	prevSize := m.size
	edited := m.edited
	alreadyConflict := m.conflict
	m.mu.RUnlock()

	if path == "" {
		return false, false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false, false
	}
	if info.ModTime().Equal(prevMod) && info.Size() == prevSize {
		return false, false
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return false, false
	}
	diskText := string(data)

	m.mu.Lock()
	if diskText == m.content {
		m.savedContent = diskText
		m.modTime = info.ModTime()
		m.size = info.Size()
		m.edited = false
		m.conflict = false
		m.mu.Unlock()
		return false, false
	}
	if !edited {
		m.content = diskText
		m.savedContent = diskText
		m.modTime = info.ModTime()
		m.size = info.Size()
		m.edited = false
		m.conflict = false
		m.mu.Unlock()
		m.notify()
		return true, false
	}
	m.conflict = true
	m.mu.Unlock()
	if !alreadyConflict {
		m.notify()
	}
	return false, true
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path + ".mdmygo.tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return os.WriteFile(path, data, 0o644)
	}
	return nil
}
