//go:build windows

package capture

import (
	"fmt"
	"image"
	"math"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	modUser32 = windows.NewLazySystemDLL("user32.dll")
	modGdi32  = windows.NewLazySystemDLL("gdi32.dll")

	procGetDC                  = modUser32.NewProc("GetDC")
	procReleaseDC              = modUser32.NewProc("ReleaseDC")
	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procGetDIBits              = modGdi32.NewProc("GetDIBits")
	procDeleteObject           = modGdi32.NewProc("DeleteObject")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")
	procGetMonitorInfoW        = modUser32.NewProc("GetMonitorInfoW")
)

type winMonitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

func monitorPhysicalRect(d mygo.Display) (image.Rectangle, bool) {
	if d.ID == 0 {
		return image.Rectangle{}, false
	}
	var mi winMonitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	ok, _, _ := procGetMonitorInfoW.Call(uintptr(d.ID), uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		return image.Rectangle{}, false
	}
	r := image.Rect(int(mi.RcMonitor.Left), int(mi.RcMonitor.Top), int(mi.RcMonitor.Right), int(mi.RcMonitor.Bottom))
	if r.Empty() {
		return image.Rectangle{}, false
	}
	return r, true
}

const (
	srccopy      = 0x00CC0020
	captureblt   = 0x40000000
	dibRGBColors = 0
	biRGB        = 0
)

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// captureDisplay 通过纯 Go 调用 Win32 GDI BitBlt + GetDIBits 零 CGO 捕获指定显示器。
func captureDisplay(d mygo.Display) (*Snapshot, error) {
	scale := d.ScaleFactor
	if scale <= 0 {
		scale = 1
	}

	physX := int(math.Round(float64(d.Bounds.X) * scale))
	physY := int(math.Round(float64(d.Bounds.Y) * scale))
	physW := int(math.Round(float64(d.Bounds.Width) * scale))
	physH := int(math.Round(float64(d.Bounds.Height) * scale))
	if monRect, ok := monitorPhysicalRect(d); ok {
		physX = monRect.Min.X
		physY = monRect.Min.Y
		physW = monRect.Dx()
		physH = monRect.Dy()
		if d.Bounds.Width > 0 {
			scale = float64(physW) / float64(d.Bounds.Width)
		}
	}
	if physW <= 0 || physH <= 0 {
		return nil, fmt.Errorf("capture(windows): invalid physical size %dx%d", physW, physH)
	}

	screenDC, _, err := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("capture(windows): GetDC failed: %w", err)
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, err := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("capture(windows): CreateCompatibleDC failed: %w", err)
	}
	defer procDeleteDC.Call(memDC)

	hBmp, _, err := procCreateCompatibleBitmap.Call(screenDC, uintptr(physW), uintptr(physH))
	if hBmp == 0 {
		return nil, fmt.Errorf("capture(windows): CreateCompatibleBitmap failed: %w", err)
	}
	defer procDeleteObject.Call(hBmp)

	oldObj, _, _ := procSelectObject.Call(memDC, hBmp)
	defer procSelectObject.Call(memDC, oldObj)

	ok, _, err := procBitBlt.Call(
		memDC,
		0, 0,
		uintptr(physW), uintptr(physH),
		screenDC,
		uintptr(physX), uintptr(physY),
		uintptr(srccopy|captureblt),
	)
	if ok == 0 {
		return nil, fmt.Errorf("capture(windows): BitBlt failed: %w", err)
	}

	hdr := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       int32(physW),
		BiHeight:      -int32(physH),
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: biRGB,
	}

	raw := make([]byte, physW*physH*4)
	lines, _, callErr := procGetDIBits.Call(
		memDC,
		hBmp,
		0,
		uintptr(physH),
		uintptr(unsafe.Pointer(&raw[0])),
		uintptr(unsafe.Pointer(&hdr)),
		dibRGBColors,
	)
	if lines == 0 {
		if callErr != syscall.Errno(0) {
			return nil, fmt.Errorf("capture(windows): GetDIBits failed: %w", callErr)
		}
		return nil, fmt.Errorf("capture(windows): GetDIBits returned 0 scanlines")
	}

	dst := image.NewNRGBA(image.Rect(0, 0, physW, physH))
	pix := dst.Pix
	for i := 0; i < len(raw); i += 4 {
		pix[i+0] = raw[i+2]
		pix[i+1] = raw[i+1]
		pix[i+2] = raw[i+0]
		pix[i+3] = 255
	}

	return &Snapshot{
		Img:    dst,
		Bounds: d.Bounds,
		Scale:  scale,
	}, nil
}

// RectCapturer 在 Windows 上复用 Win32 GDI 区域抓帧流程。
type RectCapturer struct {
	display mygo.Display
	rect    image.Rectangle
}

func newRectCapturer(d mygo.Display, logicalRect image.Rectangle) (*RectCapturer, error) {
	return &RectCapturer{display: d, rect: logicalRect.Canon()}, nil
}

// Capture 捕获当前选区图像。
func (rc *RectCapturer) Capture() (*image.NRGBA, error) {
	return CaptureRect(rc.display, rc.rect)
}

// Close 释放抓帧器资源。
func (rc *RectCapturer) Close() {}
