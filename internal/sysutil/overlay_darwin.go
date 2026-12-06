//go:build darwin

package sysutil

import (
	"runtime"
	"structs"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type nsPoint struct {
	_ structs.HostLayout
	X float64
	Y float64
}

type nsSize struct {
	_ structs.HostLayout
	W float64
	H float64
}

type nsRect struct {
	_      structs.HostLayout
	Origin nsPoint
	Size   nsSize
}

const (
	nsStatusWindowLevel           int64  = 25
	nsScreenSaverWindowLevel      int64  = 1000
	nsStyleMaskNonactivatingPanel uint64 = 1 << 7 // borderless non-activating panel (strips styleTitled)
	overlayCollectionBehavior     uint64 = (1 << 0) | (1 << 4) | (1 << 6) | (1 << 8)
)

var (
	overlayOnce sync.Once
	overlayOK   bool

	clsNSScreen objc.Class

	selScreens              objc.SEL
	selScreenCount          objc.SEL
	selScreenObjAtIdx       objc.SEL
	selScreenFrame          objc.SEL
	selSetStyleMask         objc.SEL
	selSetLevel             objc.SEL
	selSetBehavior          objc.SEL
	selSetHidesOnDeact      objc.SEL
	selSetHasShadow         objc.SEL
	selSetFrameDisplay      objc.SEL
	selOrderFrontReg        objc.SEL
	selMakeKeyAndOrderFront objc.SEL

	msgOverlayVoid        func(obj objc.ID, sel objc.SEL)
	msgOverlayID          func(obj objc.ID, sel objc.SEL) objc.ID
	msgOverlayIDUint      func(obj objc.ID, sel objc.SEL, idx uint64) objc.ID
	msgOverlayIDArg       func(obj objc.ID, sel objc.SEL, arg objc.ID)
	msgOverlayUint        func(obj objc.ID, sel objc.SEL) uint64
	msgOverlayRect        func(obj objc.ID, sel objc.SEL) nsRect
	msgOverlaySetInt      func(obj objc.ID, sel objc.SEL, v int64)
	msgOverlaySetUint     func(obj objc.ID, sel objc.SEL, v uint64)
	msgOverlaySetBool     func(obj objc.ID, sel objc.SEL, v bool)
	msgOverlaySetRectBool func(obj objc.ID, sel objc.SEL, r nsRect, display bool)
)

func initOverlayRuntime() bool {
	overlayOnce.Do(func() {
		libObjC, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		msgSend, err := purego.Dlsym(libObjC, "objc_msgSend")
		if err != nil {
			return
		}
		msgSendStret := msgSend
		if runtime.GOARCH == "amd64" {
			if s, err := purego.Dlsym(libObjC, "objc_msgSend_stret"); err == nil {
				msgSendStret = s
			}
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			return
		}

		clsNSScreen = objc.GetClass("NSScreen")
		if clsNSScreen == 0 {
			return
		}

		selScreens = objc.RegisterName("screens")
		selScreenCount = objc.RegisterName("count")
		selScreenObjAtIdx = objc.RegisterName("objectAtIndex:")
		selScreenFrame = objc.RegisterName("frame")
		selSetStyleMask = objc.RegisterName("setStyleMask:")
		selSetLevel = objc.RegisterName("setLevel:")
		selSetBehavior = objc.RegisterName("setCollectionBehavior:")
		selSetHidesOnDeact = objc.RegisterName("setHidesOnDeactivate:")
		selSetHasShadow = objc.RegisterName("setHasShadow:")
		selSetFrameDisplay = objc.RegisterName("setFrame:display:")
		selOrderFrontReg = objc.RegisterName("orderFrontRegardless")
		selMakeKeyAndOrderFront = objc.RegisterName("makeKeyAndOrderFront:")

		purego.RegisterFunc(&msgOverlayVoid, msgSend)
		purego.RegisterFunc(&msgOverlayID, msgSend)
		purego.RegisterFunc(&msgOverlayIDUint, msgSend)
		purego.RegisterFunc(&msgOverlayIDArg, msgSend)
		purego.RegisterFunc(&msgOverlayUint, msgSend)
		purego.RegisterFunc(&msgOverlayRect, msgSendStret)
		purego.RegisterFunc(&msgOverlaySetInt, msgSend)
		purego.RegisterFunc(&msgOverlaySetUint, msgSend)
		purego.RegisterFunc(&msgOverlaySetBool, msgSend)
		purego.RegisterFunc(&msgOverlaySetRectBool, msgSend)

		overlayOK = true
	})
	return overlayOK
}

func primaryScreenHeight(fallback float64) float64 {
	screens := msgOverlayID(objc.ID(clsNSScreen), selScreens)
	if screens == 0 {
		return fallback
	}
	if msgOverlayUint(screens, selScreenCount) == 0 {
		return fallback
	}
	primary := msgOverlayIDUint(screens, selScreenObjAtIdx, 0)
	if primary == 0 {
		return fallback
	}
	f := msgOverlayRect(primary, selScreenFrame)
	if f.Size.H <= 0 {
		return fallback
	}
	return f.Size.H
}

// ConfigureCaptureOverlay 将截屏选区覆盖窗设为无边框全屏顶层面板，完全覆盖 macOS 顶部菜单栏、刘海区域与底部 Dock。
func ConfigureCaptureOverlay(w *mygo.Window, bounds mygo.Rectangle) {
	if w == nil || w.IsDestroyed() || !initOverlayRuntime() {
		return
	}
	h := w.NativeHandle()
	if h == 0 {
		return
	}
	nsWin := objc.ID(h)

	// mygo 默认为 Frameless 窗口保留 styleTitled，AppKit 会强制将其顶部限制在菜单栏下方；
	// 先剥离 styleTitled 并设为 ScreenSaverWindowLevel，再通过 typed purego 调用精确下发 NSRect 坐标。
	msgOverlaySetUint(nsWin, selSetStyleMask, nsStyleMaskNonactivatingPanel)
	msgOverlaySetInt(nsWin, selSetLevel, nsScreenSaverWindowLevel)
	msgOverlaySetUint(nsWin, selSetBehavior, overlayCollectionBehavior)
	msgOverlaySetBool(nsWin, selSetHidesOnDeact, false)
	msgOverlaySetBool(nsWin, selSetHasShadow, false)

	primaryH := primaryScreenHeight(float64(bounds.Y + bounds.Height))
	cocoaY := primaryH - float64(bounds.Y) - float64(bounds.Height)
	frame := nsRect{
		Origin: nsPoint{X: float64(bounds.X), Y: cocoaY},
		Size:   nsSize{W: float64(bounds.Width), H: float64(bounds.Height)},
	}
	msgOverlaySetRectBool(nsWin, selSetFrameDisplay, frame, true)
	msgOverlayVoid(nsWin, selOrderFrontReg)
	msgOverlayIDArg(nsWin, selMakeKeyAndOrderFront, 0)
}

// ConfigureFloatingOverlay 配置贴图与滚动长截图悬浮窗的跨空间高优先级层级，防止失焦隐藏。
func ConfigureFloatingOverlay(w *mygo.Window) {
	if w == nil || w.IsDestroyed() || !initOverlayRuntime() {
		return
	}
	h := w.NativeHandle()
	if h == 0 {
		return
	}
	nsWin := objc.ID(h)
	msgOverlaySetInt(nsWin, selSetLevel, nsStatusWindowLevel)
	msgOverlaySetUint(nsWin, selSetBehavior, overlayCollectionBehavior)
	msgOverlaySetBool(nsWin, selSetHidesOnDeact, false)
	msgOverlayVoid(nsWin, selOrderFrontReg)
}
