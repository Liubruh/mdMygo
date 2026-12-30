package docstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DraftSnapshot 表示一份用于 Hot Exit / 崩溃恢复的未命名或未保存文档快照。
type DraftSnapshot struct {
	ID          string    `json:"id"`
	OrigPath    string    `json:"origPath,omitempty"` // 原始磁盘路径（未命名文档为空）
	Name        string    `json:"name"`
	Content     string    `json:"content"`
	BaseContent *string   `json:"baseContent,omitempty"` // 已绑定文件的草稿基线，兼容没有此字段的旧快照
	SavedAt     time.Time `json:"savedAt"`
}

type draftManifest struct {
	Version int             `json:"version"`
	Drafts  []DraftSnapshot `json:"drafts"`
}

var draftFileMu sync.Mutex

// DefaultBackupDir 返回 Hot Exit 草稿备份目录（Windows 下为 %APPDATA%\mdmygo\backups）。
func DefaultBackupDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return filepath.Join(".", ".mdmygo-backups")
	}
	return filepath.Join(dir, "mdmygo", "backups")
}

// DraftsSignature 为快照列表计算内容指纹，供后台定时备份在无变更时跳过磁盘写入。
func DraftsSignature(drafts []DraftSnapshot) string {
	if len(drafts) == 0 {
		return ""
	}
	h := sha256.New()
	for _, d := range drafts {
		_, _ = h.Write([]byte(d.OrigPath))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(d.Name))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(d.Content))
		if d.BaseContent != nil {
			_, _ = h.Write([]byte{0})
			_, _ = h.Write([]byte(*d.BaseContent))
		}
		_, _ = h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func writeJSONAtomic(target string, payload []byte) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(target)
		if err2 := os.Rename(tmp, target); err2 != nil {
			_ = os.Remove(tmp)
			return os.WriteFile(target, payload, 0o644)
		}
	}
	return nil
}

// SaveDrafts 将未保存/未命名草稿原子持久化到 dir/drafts.json；
// 若 drafts 为空则清理备份文件，保持干净状态。
func SaveDrafts(dir string, drafts []DraftSnapshot) error {
	if dir == "" {
		dir = DefaultBackupDir()
	}
	draftFileMu.Lock()
	defer draftFileMu.Unlock()

	target := filepath.Join(dir, "drafts.json")
	if len(drafts) == 0 {
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	payload, err := json.MarshalIndent(draftManifest{
		Version: 1,
		Drafts:  drafts,
	}, "", "  ")
	if err != nil {
		return err
	}
	return writeJSONAtomic(target, payload)
}

// LoadDrafts 读取上次未保存或崩溃残留的草稿快照列表。
func LoadDrafts(dir string) ([]DraftSnapshot, error) {
	if dir == "" {
		dir = DefaultBackupDir()
	}
	draftFileMu.Lock()
	defer draftFileMu.Unlock()

	target := filepath.Join(dir, "drafts.json")
	data, err := os.ReadFile(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var m draftManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m.Drafts, nil
}

// ClearDrafts 清除所有已落盘的崩溃恢复草稿快照。
func ClearDrafts(dir string) error {
	return SaveDrafts(dir, nil)
}

// SessionTab 描述关闭窗口前某个已打开的磁盘文件标签页及阅读位置。
type SessionTab struct {
	Path          string  `json:"path"`
	ScrollY       float64 `json:"scrollY,omitempty"`
	TopLine       int     `json:"topLine,omitempty"`    // 1-based，旧版仅保存 ScrollY
	LineOffset    float64 `json:"lineOffset,omitempty"` // 视口顶部在该行渲染高度中的比例
	HasPDFPos     bool    `json:"hasPDFPos,omitempty"`
	PDFPage       int     `json:"pdfPage,omitempty"`
	PDFPageOffset float64 `json:"pdfPageOffset,omitempty"`
}

// SessionPane 描述单个窗格的标签页列表及当前激活下标。
type SessionPane struct {
	Tabs      []SessionTab `json:"tabs"`
	ActiveIdx int          `json:"activeIdx"`
}

// SessionSnapshot 描述上次退出时的窗口标签页与分屏会话状态。
type SessionSnapshot struct {
	Version    int           `json:"version"`
	SplitMode  int           `json:"splitMode"`
	SplitRatio float32       `json:"splitRatio,omitempty"`
	ActivePane int           `json:"activePane"`
	Panes      []SessionPane `json:"panes"`
}

// SessionSignature 为会话快照计算稳定内容指纹，用于后台定时保存去重。
func SessionSignature(snap SessionSnapshot) string {
	b, err := json.Marshal(snap)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// HasSession 返回 session.json 是否已存在（用于区分首次安装与主动关闭全部标签页的回访用户）。
func HasSession(dir string) bool {
	if dir == "" {
		dir = DefaultBackupDir()
	}
	info, err := os.Stat(filepath.Join(dir, "session.json"))
	return err == nil && !info.IsDir()
}

// SaveSession 将标签页会话原子写入 dir/session.json。
func SaveSession(dir string, snap SessionSnapshot) error {
	if dir == "" {
		dir = DefaultBackupDir()
	}
	if snap.Version == 0 {
		snap.Version = 1
	}
	draftFileMu.Lock()
	defer draftFileMu.Unlock()

	payload, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	return writeJSONAtomic(filepath.Join(dir, "session.json"), payload)
}

// LoadSession 读取上次保存的标签页会话；文件不存在时返回 exists=false, err=nil。
func LoadSession(dir string) (snap SessionSnapshot, exists bool, err error) {
	if dir == "" {
		dir = DefaultBackupDir()
	}
	draftFileMu.Lock()
	defer draftFileMu.Unlock()

	data, rerr := os.ReadFile(filepath.Join(dir, "session.json"))
	if rerr != nil {
		if errors.Is(rerr, os.ErrNotExist) {
			return SessionSnapshot{}, false, nil
		}
		return SessionSnapshot{}, false, rerr
	}
	if uerr := json.Unmarshal(data, &snap); uerr != nil {
		return SessionSnapshot{}, true, uerr
	}
	return snap, true, nil
}
