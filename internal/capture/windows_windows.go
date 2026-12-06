//go:build windows

package capture

import (
	"image"
	"math"
	"os"
	"sync"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	modDwmapi                  = windows.NewLazySystemDLL("dwmapi.dll")
	procEnumWindows            = modUser32.NewProc("EnumWindows")
	procIsWindowVisible        = modUser32.NewProc("IsWindowVisible")
	procIsIconic               = modUser32.NewProc("IsIconic")
	procGetWindowThreadPID     = modUser32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW         = modUser32.NewProc("GetWindowTextW")
	procGetWindowRect          = modUser32.NewProc("GetWindowRect")
	procGetWindowLongPtrW      = modUser32.NewProc("GetWindowLongPtrW")
	procDwmGetWindowAttribute  = modDwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	dwmwaExtendedFrameBounds = 9
	dwmwaCloaked             = 14
	gwlExStyle               = -20
	wsExToolWindow           = 0x00000080
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

var (
	enumWinOnce sync.Once
	enumWinCB   uintptr
	enumWinMu   sync.Mutex
	enumWinSink func(hwnd uintptr) bool
)

func initEnumWinCB() {
	enumWinOnce.Do(func() {
		enumWinCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			if enumWinSink != nil && !enumWinSink(hwnd) {
				return 0
			}
			return 1
		})
	})
}

func listWindows(d mygo.Display) ([]WindowInfo, error) {
	initEnumWinCB()
	scale := d.ScaleFactor
	if scale <= 0 {
		scale = 1
	}

	monRect, ok := monitorPhysicalRect(d)
	if !ok {
		monRect = image.Rect(
			int(math.Round(float64(d.Bounds.X)*scale)),
			int(math.Round(float64(d.Bounds.Y)*scale)),
			int(math.Round(float64(d.Bounds.X+d.Bounds.Width)*scale)),
			int(math.Round(float64(d.Bounds.Y+d.Bounds.Height)*scale)),
		)
	}

	selfPID := uint32(os.Getpid())
	displayLocal := image.Rect(0, 0, d.Bounds.Width, d.Bounds.Height)
	var out []WindowInfo

	enumWinMu.Lock()
	enumWinSink = func(hwnd uintptr) bool {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return true
		}
		iconic, _, _ := procIsIconic.Call(hwnd)
		if iconic != 0 {
			return true
		}
		var cloaked uint32
		if hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked)); hr == 0 && cloaked != 0 {
			return true
		}
		exStyleIdx := -20
		_ = gwlExStyle
		exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, uintptr(exStyleIdx))
		if exStyle&wsExToolWindow != 0 {
			return true
		}
		var pid uint32
		procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == selfPID {
			return true
		}

		var wr winRect
		hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaExtendedFrameBounds, uintptr(unsafe.Pointer(&wr)), unsafe.Sizeof(wr))
		if hr != 0 {
			ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
			if ok == 0 {
				return true
			}
		}

		phys := image.Rect(int(wr.Left), int(wr.Top), int(wr.Right), int(wr.Bottom)).Intersect(monRect)
		if phys.Empty() {
			return true
		}

		local := image.Rect(
			int(math.Round(float64(phys.Min.X-monRect.Min.X)/scale)),
			int(math.Round(float64(phys.Min.Y-monRect.Min.Y)/scale)),
			int(math.Round(float64(phys.Max.X-monRect.Min.X)/scale)),
			int(math.Round(float64(phys.Max.Y-monRect.Min.Y)/scale)),
		).Intersect(displayLocal)
		if local.Dx() < 40 || local.Dy() < 40 {
			return true
		}

		var titleBuf [256]uint16
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
		title := ""
		if n > 0 {
			title = syscall.UTF16ToString(titleBuf[:n])
		}
		if title == "" {
			return true
		}

		out = append(out, WindowInfo{
			ID:     uint32(hwnd),
			Title:  title,
			Bounds: local,
		})
		return true
	}
	procEnumWindows.Call(enumWinCB, 0)
	enumWinSink = nil
	enumWinMu.Unlock()

	return out, nil
}
