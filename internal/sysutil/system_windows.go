//go:build windows

package sysutil

import (
	"os/exec"

	"golang.org/x/sys/windows/registry"
)

// ShowHiddenFiles 在 Windows 上回退由配置状态维护。
func ShowHiddenFiles() (bool, bool) {
	return false, false
}

// ShowFileExtensions 在 Windows 上无需同步访达扩展名开关。
func ShowFileExtensions() (bool, bool) {
	return false, false
}

// SetShowHiddenFiles 更新 Windows 资源管理器隐藏文件显示状态（HKCU 生效）。
func SetShowHiddenFiles(show bool) error {
	k, _, err := registry.CreateKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`,
		registry.SET_VALUE,
	)
	if err != nil {
		return err
	}
	defer k.Close()

	var hiddenVal uint32 = 2
	if show {
		hiddenVal = 1
	}
	return k.SetDWordValue("Hidden", hiddenVal)
}

// SetShowFileExtensions 在 Windows 上无需同步访达扩展名开关。
func SetShowFileExtensions(bool) error {
	return nil
}

// RevealInFileManager 在 Windows 资源管理器中选中目标文件。
func RevealInFileManager(path string) error {
	return exec.Command("explorer", "/select,", path).Start()
}

// OpenExternal 使用系统默认方式打开本地安装包或外部链接。
func OpenExternal(target string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
}
