//go:build !darwin && !windows

package capture

import (
	"fmt"
	"image"
	"runtime"

	"github.com/egoist/mygo"
)

func captureDisplay(d mygo.Display) (*Snapshot, error) {
	return nil, fmt.Errorf("capture: screen capture is not yet implemented on %s", runtime.GOOS)
}

// RectCapturer 在非 darwin/windows 平台上提供占位实现。
type RectCapturer struct {
	display mygo.Display
	rect    image.Rectangle
}

func newRectCapturer(d mygo.Display, logicalRect image.Rectangle) (*RectCapturer, error) {
	return &RectCapturer{display: d, rect: logicalRect.Canon()}, nil
}

// Capture 返回平台未实现错误。
func (rc *RectCapturer) Capture() (*image.NRGBA, error) {
	return CaptureRect(rc.display, rc.rect)
}

// Close 释放抓帧器资源。
func (rc *RectCapturer) Close() {}
