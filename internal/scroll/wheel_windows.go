//go:build windows

package scroll

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modUser32        = windows.NewLazySystemDLL("user32.dll")
	procSendInput    = modUser32.NewProc("SendInput")
	procSetCursorPos = modUser32.NewProc("SetCursorPos")
)

const (
	inputMouse      uint32 = 0
	mouseEventWheel uint32 = 0x0800
	wheelDelta      int32  = 120
)

type mouseInput struct {
	Dx          int32
	Dy          int32
	MouseData   uint32
	DwFlags     uint32
	Time        uint32
	DwExtraInfo uintptr
}

type winInput struct {
	Type uint32
	Mi   mouseInput
}

func injectWheel(deltaLines int) error {
	in := winInput{
		Type: inputMouse,
		Mi: mouseInput{
			MouseData: uint32(int32(deltaLines) * wheelDelta),
			DwFlags:   mouseEventWheel,
		},
	}
	n, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if n == 0 {
		return fmt.Errorf("scroll(windows): SendInput failed: %w", err)
	}
	return nil
}

func injectWheelAt(screenX, screenY, deltaPixels int) error {
	_, _, _ = procSetCursorPos.Call(uintptr(screenX), uintptr(screenY))
	delta := (int32(deltaPixels) * wheelDelta) / 40
	if delta == 0 {
		if deltaPixels < 0 {
			delta = -wheelDelta
		} else if deltaPixels > 0 {
			delta = wheelDelta
		}
	}
	in := winInput{
		Type: inputMouse,
		Mi: mouseInput{
			MouseData: uint32(delta),
			DwFlags:   mouseEventWheel,
		},
	}
	n, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if n == 0 {
		return fmt.Errorf("scroll(windows): SendInput failed: %w", err)
	}
	return nil
}
