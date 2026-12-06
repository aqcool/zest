//go:build darwin

package sysutil

import (
	"os/exec"
	"strings"
)

func readDefaultsBool(domain, key string) (bool, bool) {
	out, err := exec.Command("defaults", "read", domain, key).Output()
	if err != nil {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(string(out))) {
	case "1", "true", "yes":
		return true, true
	case "0", "false", "no":
		return false, true
	default:
		return false, false
	}
}

// ShowHiddenFiles 读取当前 macOS 访达是否显示隐藏文件。
func ShowHiddenFiles() (bool, bool) {
	return readDefaultsBool("com.apple.finder", "AppleShowAllFiles")
}

// ShowFileExtensions 读取当前 macOS 访达是否显示所有文件扩展名。
func ShowFileExtensions() (bool, bool) {
	return readDefaultsBool("NSGlobalDomain", "AppleShowAllExtensions")
}

// SetShowHiddenFiles 更新 macOS 访达隐藏文件显示设置并刷新。
func SetShowHiddenFiles(show bool) error {
	val := "false"
	if show {
		val = "true"
	}
	if err := exec.Command("defaults", "write", "com.apple.finder", "AppleShowAllFiles", "-bool", val).Run(); err != nil {
		return err
	}
	_ = exec.Command("killall", "Finder").Run()
	return nil
}

// SetShowFileExtensions 更新 macOS 访达文件扩展名显示设置并刷新。
func SetShowFileExtensions(show bool) error {
	val := "false"
	if show {
		val = "true"
	}
	if err := exec.Command("defaults", "write", "NSGlobalDomain", "AppleShowAllExtensions", "-bool", val).Run(); err != nil {
		return err
	}
	_ = exec.Command("killall", "Finder").Run()
	return nil
}

// RevealInFileManager 在访达中选中并打开指定路径。
func RevealInFileManager(path string) error {
	return exec.Command("open", "-R", path).Start()
}

// OpenExternal 使用系统默认方式打开本地安装包或外部链接。
func OpenExternal(target string) error {
	return exec.Command("open", target).Start()
}
