//go:build !windows

package integration

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func InstallContextMenu(_ string) error {
	return fmt.Errorf("当前平台（%s）请使用系统自带的文件关联/打开方式设置", runtime.GOOS)
}

func UninstallContextMenu() error {
	return nil
}

func IsContextMenuInstalled() bool {
	return false
}

func SyncPDFContextMenuIfInstalled() error {
	return nil
}

func RevealInFileManager(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return fmt.Errorf("路径为空")
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("open", "-R", trimmed).Start()
	}
	target := trimmed
	if info, err := os.Stat(trimmed); err == nil && !info.IsDir() {
		target = filepath.Dir(trimmed)
	}
	return exec.Command("xdg-open", target).Start()
}

func OpenWithDefaultApp(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return fmt.Errorf("路径为空")
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("open", trimmed).Start()
	}
	return exec.Command("xdg-open", trimmed).Start()
}
