//go:build !windows

package integration

import (
	"fmt"
	"os/exec"
	"runtime"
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

func RevealInFileManager(path string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", "-R", path).Start()
	}
	return exec.Command("xdg-open", path).Start()
}

func OpenWithDefaultApp(path string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", path).Start()
	}
	return exec.Command("xdg-open", path).Start()
}
