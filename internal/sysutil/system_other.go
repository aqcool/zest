//go:build !darwin && !windows

package sysutil

import (
	"os/exec"
	"path/filepath"
)

// ShowHiddenFiles 读取当前隐藏文件开关状态（其他桌面平台占位返回 false）。
func ShowHiddenFiles() (bool, bool) {
	return false, false
}

// ShowFileExtensions 读取当前扩展名开关状态（其他桌面平台占位返回 false）。
func ShowFileExtensions() (bool, bool) {
	return false, false
}

// SetShowHiddenFiles 在其他桌面平台为无操作占位。
func SetShowHiddenFiles(bool) error {
	return nil
}

// SetShowFileExtensions 在其他桌面平台为无操作占位。
func SetShowFileExtensions(bool) error {
	return nil
}

// RevealInFileManager 打开文件所在目录。
func RevealInFileManager(path string) error {
	return exec.Command("xdg-open", filepath.Dir(path)).Start()
}

// OpenExternal 使用系统默认方式打开本地安装包或外部链接。
func OpenExternal(target string) error {
	return exec.Command("xdg-open", target).Start()
}
