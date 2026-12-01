//go:build windows

package updater

import (
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const winSynchronize = 0x00100000

// WaitForProcessExit 等待指定 PID 的旧进程完全退出，避免新进程过早竞争单实例锁。
func WaitForProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 {
		return
	}
	h, err := syscall.OpenProcess(winSynchronize, false, uint32(pid))
	if err != nil || h == 0 {
		return
	}
	defer syscall.CloseHandle(h)

	ms := uint32(timeout.Milliseconds())
	if ms == 0 {
		ms = 10000
	}
	_, _ = syscall.WaitForSingleObject(h, ms)
}

func launchDetached(exePath string, args []string) error {
	cmd := exec.Command(exePath, args...)
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}
