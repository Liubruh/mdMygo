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
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	progID    = "mdMygo.Markdown"
	pdfProgID = "mdMygo.PDF"
)

var (
	shell32DLL         = syscall.NewLazyDLL("shell32.dll")
	procSHChangeNotify = shell32DLL.NewProc("SHChangeNotify")
	procShellExecuteW  = shell32DLL.NewProc("ShellExecuteW")
)

func notifyShellAssocChanged() {
	// SHCNE_ASSOCCHANGED (0x08000000), SHCNF_IDLIST (0x0000)
	_, _, _ = procSHChangeNotify.Call(0x08000000, 0x0000, 0, 0)
}

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func hkcuKeyExists(subkeyPath string) bool {
	subkey, err := syscall.UTF16PtrFromString(subkeyPath)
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

func readHKCUDefaultString(subkeyPath string) string {
	subkey, err := syscall.UTF16PtrFromString(subkeyPath)
	if err != nil {
		return ""
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, subkey, 0, syscall.KEY_READ, &h); err != nil {
		return ""
	}
	defer func() { _ = syscall.RegCloseKey(h) }()
	var typ, bufLen uint32
	if err := syscall.RegQueryValueEx(h, nil, nil, &typ, nil, &bufLen); err != nil || bufLen < 2 {
		return ""
	}
	buf := make([]uint16, (bufLen+1)/2)
	if err := syscall.RegQueryValueEx(h, nil, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &bufLen); err != nil {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func extractRegisteredExePath(cmdLine string) string {
	s := strings.TrimSpace(cmdLine)
	if strings.HasPrefix(s, `"`) {
		if end := strings.IndexByte(s[1:], '"'); end >= 0 {
			p := s[1 : 1+end]
			if filepath.IsAbs(p) {
				if info, err := os.Stat(p); err == nil && !info.IsDir() {
					return p
				}
			}
		}
	}
	return ""
}

// InstallContextMenu 为当前用户在 Windows 注册表中写入右键菜单与「打开方式」项（无需管理员权限，含 .md 与 .pdf）。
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

	iconRef := fmt.Sprintf(`"%s",0`, absExe)
	entries := []struct {
		key   string
		name  string // "" 表示 (Default)
		value string
	}{
		// 1. 任意文件右键 -> 用 mdMygo 打开（同时覆盖 .md/.pdf，不额外重复写 SystemFileAssociations\.pdf 避免双菜单）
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

		// 4. 注册 Applications 与 Markdown / PDF「打开方式」候选程序与默认图标
		{`HKCU\Software\Classes\Applications\mdmygo.exe`, "FriendlyAppName", "mdMygo Markdown & PDF 编辑器"},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\DefaultIcon`, "", iconRef},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\shell\open\command`, "", openFileCmd},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\SupportedTypes`, ".md", ""},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\SupportedTypes`, ".markdown", ""},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\SupportedTypes`, ".mdown", ""},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\SupportedTypes`, ".txt", ""},
		{`HKCU\Software\Classes\Applications\mdmygo.exe\SupportedTypes`, ".pdf", ""},

		{`HKCU\Software\Classes\` + progID, "", "Markdown Document (mdMygo)"},
		{`HKCU\Software\Classes\` + progID + `\DefaultIcon`, "", iconRef},
		{`HKCU\Software\Classes\` + progID + `\shell\open\command`, "", openFileCmd},
		{`HKCU\Software\Classes\.md\OpenWithProgids`, progID, ""},
		{`HKCU\Software\Classes\.markdown\OpenWithProgids`, progID, ""},
		{`HKCU\Software\Classes\.mdown\OpenWithProgids`, progID, ""},

		{`HKCU\Software\Classes\` + pdfProgID, "", "PDF Document (mdMygo)"},
		{`HKCU\Software\Classes\` + pdfProgID + `\DefaultIcon`, "", iconRef},
		{`HKCU\Software\Classes\` + pdfProgID + `\shell\open\command`, "", openFileCmd},
		{`HKCU\Software\Classes\.pdf\OpenWithProgids`, pdfProgID, ""},
		{`HKCU\Software\Classes\.pdf\OpenWithList\mdmygo.exe`, "", ""},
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
	// 清理历史版本遗留的重复 .pdf 作用域键（若存在）
	if hkcuKeyExists(`Software\Classes\SystemFileAssociations\.pdf\shell\MdMygoOpen`) {
		_ = hiddenCmd("reg.exe", "delete", `HKCU\Software\Classes\SystemFileAssociations\.pdf\shell\MdMygoOpen`, "/f").Run()
	}
	notifyShellAssocChanged()
	return nil
}

// UninstallContextMenu 清理当前用户的 Windows 右键菜单与打开方式注册项。
func UninstallContextMenu() error {
	keys := []string{
		`HKCU\Software\Classes\*\shell\MdMygoOpen`,
		`HKCU\Software\Classes\SystemFileAssociations\.pdf\shell\MdMygoOpen`,
		`HKCU\Software\Classes\Directory\shell\MdMygoOpen`,
		`HKCU\Software\Classes\Directory\Background\shell\MdMygoOpen`,
		`HKCU\Software\Classes\Applications\mdmygo.exe`,
		`HKCU\Software\Classes\` + progID,
		`HKCU\Software\Classes\` + pdfProgID,
		`HKCU\Software\Classes\.pdf\OpenWithList\mdmygo.exe`,
	}
	for _, k := range keys {
		_ = hiddenCmd("reg.exe", "delete", k, "/f").Run()
	}
	for _, ext := range []string{".md", ".markdown", ".mdown"} {
		_ = hiddenCmd("reg.exe", "delete", `HKCU\Software\Classes\`+ext+`\OpenWithProgids`, "/v", progID, "/f").Run()
	}
	_ = hiddenCmd("reg.exe", "delete", `HKCU\Software\Classes\.pdf\OpenWithProgids`, "/v", pdfProgID, "/f").Run()
	// 清理历史版本遗留的重复 .pdf 作用域键（若存在）
	if hkcuKeyExists(`Software\Classes\SystemFileAssociations\.pdf\shell\MdMygoOpen`) {
		_ = hiddenCmd("reg.exe", "delete", `HKCU\Software\Classes\SystemFileAssociations\.pdf\shell\MdMygoOpen`, "/f").Run()
	}
	notifyShellAssocChanged()
	return nil
}

// IsContextMenuInstalled 直接调用 Win32 RegOpenKeyEx 查询 HKCU 注册表项（包含部分安装状态以便允许一键清理）。
func IsContextMenuInstalled() bool {
	return hkcuKeyExists(`Software\Classes\Directory\shell\MdMygoOpen`) ||
		hkcuKeyExists(`Software\Classes\*\shell\MdMygoOpen`) ||
		hkcuKeyExists(`Software\Classes\`+pdfProgID)
}

// SyncPDFContextMenuIfInstalled 若用户此前已注册旧版右键菜单：
//   - 清理历史重复的 SystemFileAssociations\.pdf\shell\MdMygoOpen；
//   - 若尚未写入 .pdf ProgID 关联，则沿用已注册的可执行文件路径静默补齐（避免调试/便携进程劫持已安装路径）。
func SyncPDFContextMenuIfInstalled() error {
	if hkcuKeyExists(`Software\Classes\SystemFileAssociations\.pdf\shell\MdMygoOpen`) {
		_ = hiddenCmd("reg.exe", "delete", `HKCU\Software\Classes\SystemFileAssociations\.pdf\shell\MdMygoOpen`, "/f").Run()
		notifyShellAssocChanged()
	}
	if hkcuKeyExists(`Software\Classes\Directory\shell\MdMygoOpen`) && !hkcuKeyExists(`Software\Classes\`+pdfProgID) {
		existingExe := extractRegisteredExePath(readHKCUDefaultString(`Software\Classes\Directory\shell\MdMygoOpen\command`))
		if existingExe == "" {
			return nil
		}
		return InstallContextMenu(existingExe)
	}
	return nil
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

// OpenWithDefaultApp 直接调用 Win32 ShellExecuteW 打开指定 URL、文件或文件夹，不经过 cmd.exe。
func OpenWithDefaultApp(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return fmt.Errorf("路径为空")
	}
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	targetPtr, err := syscall.UTF16PtrFromString(trimmed)
	if err != nil {
		return err
	}
	const swShowNormal = 1
	r, _, callErr := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verbPtr)), uintptr(unsafe.Pointer(targetPtr)), 0, 0, swShowNormal)
	runtime.KeepAlive(verbPtr)
	runtime.KeepAlive(targetPtr)
	if r <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("打开默认应用失败 (code=%d): %w", r, callErr)
		}
		return fmt.Errorf("打开默认应用失败 (code=%d)", r)
	}
	return nil
}
