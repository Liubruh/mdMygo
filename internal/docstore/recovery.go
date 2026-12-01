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
	ID       string    `json:"id"`
	OrigPath string    `json:"origPath,omitempty"` // 原始磁盘路径（未命名文档为空）
	Name     string    `json:"name"`
	Content  string    `json:"content"`
	SavedAt  time.Time `json:"savedAt"`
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
		_, _ = h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))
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

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(draftManifest{
		Version: 1,
		Drafts:  drafts,
	}, "", "  ")
	if err != nil {
		return err
	}

	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		// Windows 目标存在时兜底覆盖写
		_ = os.Remove(target)
		if err2 := os.Rename(tmp, target); err2 != nil {
			_ = os.Remove(tmp)
			return os.WriteFile(target, payload, 0o644)
		}
	}
	return nil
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
