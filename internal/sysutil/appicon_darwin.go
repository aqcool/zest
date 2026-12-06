//go:build darwin

package sysutil

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	appIconOnce sync.Once
	appIconOK   bool

	iconMsgSendAddr uintptr
	iconPoolPushFn  uintptr
	iconPoolPopFn   uintptr

	iconMsgInitBitmap func(obj objc.ID, sel objc.SEL, planes uintptr, width, height, bitsPerSample, samplesPerPixel int, alpha, planar bool, colorSpace objc.ID, bytesPerRow, bitsPerPixel int) objc.ID
	iconMsgDrawImage  func(obj objc.ID, sel objc.SEL, dst, src nsRect, op uint, fraction float64)
)

func initAppIconRuntime() bool {
	appIconOnce.Do(func() {
		libObjC, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			return
		}
		iconMsgSendAddr, err = purego.Dlsym(libObjC, "objc_msgSend")
		if err != nil {
			return
		}
		iconPoolPushFn, err = purego.Dlsym(libObjC, "objc_autoreleasePoolPush")
		if err != nil {
			return
		}
		iconPoolPopFn, err = purego.Dlsym(libObjC, "objc_autoreleasePoolPop")
		if err != nil {
			return
		}
		purego.RegisterFunc(&iconMsgInitBitmap, iconMsgSendAddr)
		purego.RegisterFunc(&iconMsgDrawImage, iconMsgSendAddr)
		appIconOK = true
	})
	return appIconOK
}

func iconWithPool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool, _, _ := purego.SyscallN(iconPoolPushFn)
	defer purego.SyscallN(iconPoolPopFn, pool)
	fn()
}

func iconSend(obj objc.ID, name string, args ...uintptr) objc.ID {
	var a [10]uintptr
	a[0] = uintptr(obj)
	a[1] = uintptr(objc.RegisterName(name))
	n := copy(a[2:], args)
	r, _, _ := purego.SyscallN(iconMsgSendAddr, a[:n+2]...)
	return objc.ID(r)
}

func iconNSString(s string) objc.ID {
	const nsUTF8StringEncoding = 4
	b := unsafe.StringData(s)
	cls := objc.ID(objc.GetClass("NSString"))
	str := iconSend(iconSend(cls, "alloc"), "initWithBytes:length:encoding:",
		uintptr(unsafe.Pointer(b)), uintptr(len(s)), nsUTF8StringEncoding)
	runtime.KeepAlive(s)
	if str == 0 {
		return 0
	}
	return iconSend(str, "autorelease")
}

func iconGoString(str objc.ID) string {
	const nsUTF8StringEncoding = 4
	if str == 0 {
		return ""
	}
	p := uintptr(iconSend(str, "UTF8String"))
	if p == 0 {
		return ""
	}
	n := int(iconSend(str, "lengthOfBytesUsingEncoding:", nsUTF8StringEncoding))
	if n <= 0 {
		return ""
	}
	return string(unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), n))
}

func iconGoBytes(data objc.ID) []byte {
	if data == 0 {
		return nil
	}
	n := int(iconSend(data, "length"))
	if n <= 0 {
		return nil
	}
	p := uintptr(iconSend(data, "bytes"))
	if p == 0 {
		return nil
	}
	return append([]byte(nil), unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), n)...)
}

func sharedWorkspace() objc.ID {
	cls := objc.ID(objc.GetClass("NSWorkspace"))
	if cls == 0 {
		return 0
	}
	return iconSend(cls, "sharedWorkspace")
}

// AppPathForBundleID 通过 macOS LaunchServices 解析已安装应用的真实 .app 路径。
func AppPathForBundleID(bundleID string) string {
	if bundleID == "" || !initAppIconRuntime() {
		return ""
	}
	var appPath string
	iconWithPool(func() {
		ws := sharedWorkspace()
		if ws == 0 {
			return
		}
		urlObj := iconSend(ws, "URLForApplicationWithBundleIdentifier:", uintptr(iconNSString(bundleID)))
		if urlObj == 0 {
			return
		}
		appPath = iconGoString(iconSend(urlObj, "path"))
	})
	return appPath
}

// AppIconRGBA 调用 NSWorkspace iconForFile: 提取系统真实应用图标并解码为标准 NRGBA 位图。
func AppIconRGBA(appPath string, sizePx int) *image.NRGBA {
	if appPath == "" || sizePx <= 0 || !initAppIconRuntime() {
		return nil
	}
	target := appPath
	if resolved, err := filepath.EvalSymlinks(appPath); err == nil && resolved != "" {
		target = resolved
	}

	var pngBytes []byte
	iconWithPool(func() {
		ws := sharedWorkspace()
		if ws == 0 {
			return
		}
		nsImg := iconSend(ws, "iconForFile:", uintptr(iconNSString(target)))
		if nsImg == 0 {
			return
		}
		clsRep := objc.ID(objc.GetClass("NSBitmapImageRep"))
		clsCS := objc.ID(objc.GetClass("NSColorSpace"))
		clsGC := objc.ID(objc.GetClass("NSGraphicsContext"))
		clsDict := objc.ID(objc.GetClass("NSDictionary"))
		if clsRep == 0 || clsCS == 0 || clsGC == 0 || clsDict == 0 {
			return
		}

		rep := iconMsgInitBitmap(
			iconSend(clsRep, "alloc"),
			objc.RegisterName("initWithBitmapDataPlanes:pixelsWide:pixelsHigh:bitsPerSample:samplesPerPixel:hasAlpha:isPlanar:colorSpaceName:bytesPerRow:bitsPerPixel:"),
			0, sizePx, sizePx, 8, 4, true, false,
			iconNSString("NSCalibratedRGBColorSpace"), 0, 0,
		)
		if rep == 0 {
			return
		}
		rep = iconSend(rep, "autorelease")
		srgb := iconSend(clsCS, "sRGBColorSpace")
		if srgb != 0 {
			if retagged := iconSend(rep, "bitmapImageRepByRetaggingWithColorSpace:", uintptr(srgb)); retagged != 0 {
				rep = retagged
			}
		}

		gc := iconSend(clsGC, "graphicsContextWithBitmapImageRep:", uintptr(rep))
		if gc == 0 {
			return
		}
		iconSend(clsGC, "saveGraphicsState")
		iconSend(clsGC, "setCurrentContext:", uintptr(gc))
		iconSend(gc, "setImageInterpolation:", 3) // NSImageInterpolationHigh
		dst := nsRect{Size: nsSize{W: float64(sizePx), H: float64(sizePx)}}
		iconMsgDrawImage(nsImg, objc.RegisterName("drawInRect:fromRect:operation:fraction:"), dst, nsRect{}, 2, 1.0)
		iconSend(clsGC, "restoreGraphicsState")

		dict := iconSend(clsDict, "dictionary")
		nsData := iconSend(rep, "representationUsingType:properties:", 4, uintptr(dict)) // PNG = 4
		pngBytes = iconGoBytes(nsData)
	})

	if len(pngBytes) == 0 {
		return nil
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil || decoded == nil {
		return nil
	}
	if nrgba, ok := decoded.(*image.NRGBA); ok {
		return nrgba
	}
	b := decoded.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), decoded, b.Min, draw.Src)
	return out
}
