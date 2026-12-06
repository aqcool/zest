//go:build !darwin

package sysutil

import "image"

// AppPathForBundleID 仅在 macOS 返回 Bundle ID 对应的 .app 路径。
func AppPathForBundleID(string) string {
	return ""
}

// AppIconRGBA 仅在 macOS 提取原生应用图标。
func AppIconRGBA(string, int) *image.NRGBA {
	return nil
}
