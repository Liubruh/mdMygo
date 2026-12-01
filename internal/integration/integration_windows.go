//go:build windows

// Package integration 提供操作系统集成能力：
//   - Windows 资源管理器右键菜单（文件右键、文件夹右键、文件夹空白处右键、打开方式关联），
//     全部写入 HKCU\Software\Classes，无需管理员权限；
//   - 在资源管理器中定位文件/文件夹，或调用系统默认应用打开。
package integration

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const progID = "mdMygo.Markdown"

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

// InstallContextMenu 为当前用户在 Windows 注册表中写入右键菜单与「打开方式」项（无需管理员权限）。
func InstallContextMenu(exePath string) error {
	if strings.TrimSpace(exePath) == "" {
		p, err := os.Executable()
		if err != nil {
			return err
		}
		exePath = p
	}
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		absExe = exePath
	}
	openFileCmd := fmt.Sprintf(`"%s" "%%1"`, absExe)
	openDirCmd := fmt.Sprintf(`"%s" "%%V"`, absExe)

	iconRef := absExe + ",0"
	entries := []struct {
		key   string
		name  string // "" 表示 (Default)
		value string
	}{
		// 1. 任意文件右键 -> 用 mdMygo 打开
		{`HKCU\Software\Classes\*\shell\MdMygoOpen`, "", "用 mdMygo 打开"},
		{`HKCU\Software\Classes\*\shell\MdMygoOpen`, "Icon", iconRef},
		{`HKCU\Software\Classes\*\shell\MdMygoOpen\command`, "", openFileCmd},

		// 2. 文件夹右键 -> 用 mdMygo 打开文件夹
		{`HKCU\Software\Classes\Directory\shell\MdMygoOpen`, "", "用 mdMygo 打开文件夹"},
		{`HKCU\Software\Classes\Directory\shell\MdMygoOpen`, "Icon", iconRef},
		{`HKCU\Software\Classes\Directory\shell\MdMygoOpen\command`, "", openDirCmd},

		// 3. 文件夹空白处右键 -> 用 mdMygo 打开此文件夹
		{`HKCU\Software\Classes\Directory\Background\shell\MdMygoOpen`, "", "用 mdMygo 打开此文件夹"},
		{`HKCU\Software\Classes\Directory\Background\shell\MdMygoOpen`, "Icon", iconRef},
		{`HKCU\Software\Classes\Directory\Background\shell\MdMygoOpen\command`, "", openDirCmd},

		// 4. 注册 Applications 与 Markdown「打开方式」候选程序与默认图标
		{`HKCU\Software\Classes\Applications\mdmygo.exe`, "FriendlyAppName", "mdMygo Markdown 编辑器"},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\DefaultIcon`, "", iconRef},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\shell\open\command`, "", openFileCmd},
		{`HKCU\Software\Classes\` + progID, "", "Markdown Document (mdMygo)"},
		{`HKCU\Software\Classes\` + progID + `\DefaultIcon`, "", iconRef},
		{`HKCU\Software\Classes\` + progID + `\shell\open\command`, "", openFileCmd},
		{`HKCU\Software\Classes\.md\OpenWithProgids`, progID, ""},
		{`HKCU\Software\Classes\.markdown\OpenWithProgids`, progID, ""},
		{`HKCU\Software\Classes\.mdown\OpenWithProgids`, progID, ""},
	}

	for _, e := range entries {
		args := []string{"add", e.key}
		if e.name == "" {
			args = append(args, "/ve")
		} else {
			args = append(args, "/v", e.name)
		}
		args = append(args, "/t", "REG_SZ", "/d", e.value, "/f")
		if out, err := hiddenCmd("reg.exe", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("写入注册表 %s 失败: %v (%s)", e.key, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// UninstallContextMenu 清理当前用户的 Windows 右键菜单与打开方式注册项。
func UninstallContextMenu() error {
	keys := []string{
		`HKCU\Software\Classes\*\shell\MdMygoOpen`,
		`HKCU\Software\Classes\Directory\shell\MdMygoOpen`,
		`HKCU\Software\Classes\Directory\Background\shell\MdMygoOpen`,
		`HKCU\Software\Classes\Applications\mdmygo.exe`,
		`HKCU\Software\Classes\` + progID,
	}
	for _, k := range keys {
		_ = hiddenCmd("reg.exe", "delete", k, "/f").Run()
	}
	for _, ext := range []string{".md", ".markdown", ".mdown"} {
		_ = hiddenCmd("reg.exe", "delete", `HKCU\Software\Classes\`+ext+`\OpenWithProgids`, "/v", progID, "/f").Run()
	}
	return nil
}

// IsContextMenuInstalled 直接调用 Win32 RegOpenKeyEx 查询 HKCU 注册表项（零子进程、零控制台闪烁、微秒级返回）。
func IsContextMenuInstalled() bool {
	subkey, err := syscall.UTF16PtrFromString(`Software\Classes\Directory\shell\MdMygoOpen`)
	if err != nil {
		return false
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, subkey, 0, syscall.KEY_READ, &h); err != nil {
		return false
	}
	_ = syscall.RegCloseKey(h)
	return true
}

// RevealInFileManager 在 Windows 资源管理器中打开并选中目标文件或目录。
func RevealInFileManager(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("路径为空")
	}
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return exec.Command("explorer.exe", path).Start()
	}
	return exec.Command("explorer.exe", "/select,"+path).Start()
}

// OpenWithDefaultApp 使用 Windows 默认关联程序打开指定文件或文件夹。
func OpenWithDefaultApp(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("路径为空")
	}
	return hiddenCmd("cmd.exe", "/c", "start", "", path).Start()
}
