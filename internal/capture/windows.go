package capture

import (
	"image"

	"github.com/egoist/mygo"
)

// WindowInfo 描述桌面上单个可见窗口在指定显示器局部坐标系（逻辑 DIP）下的矩形与元信息。
type WindowInfo struct {
	ID     uint32
	Title  string
	Owner  string
	Bounds image.Rectangle
}

// ListWindows 按从前到后的 Z-order 枚举指定显示器上可吸附的可见窗口列表。
func ListWindows(d mygo.Display) ([]WindowInfo, error) {
	return listWindows(d)
}

// FindWindowAt 返回给定显示器局部坐标 (x, y) 下最顶层的窗口。
func FindWindowAt(windows []WindowInfo, x, y int) (WindowInfo, bool) {
	pt := image.Pt(x, y)
	for _, w := range windows {
		if pt.In(w.Bounds) {
			return w, true
		}
	}
	return WindowInfo{}, false
}
