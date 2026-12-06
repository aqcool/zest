//go:build !darwin

package sysutil

import "github.com/egoist/mygo"

// ConfigureCaptureOverlay 在非 macOS 平台上由框架默认全屏参数处理。
func ConfigureCaptureOverlay(_ *mygo.Window, _ mygo.Rectangle) {}

// ConfigureFloatingOverlay 在非 macOS 平台上无需额外窗口层级调整。
func ConfigureFloatingOverlay(_ *mygo.Window) {}
