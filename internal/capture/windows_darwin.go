//go:build darwin

package capture

import (
	"fmt"
	"image"
	"math"
	"os"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

type cgPoint struct {
	X, Y float64
}

type cgSize struct {
	Width, Height float64
}

type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

const (
	cgWindowListOptionOnScreenOnly          uint32 = 1 << 0
	cgWindowListExcludeDesktopElements      uint32 = 1 << 4
	cfStringEncodingUTF8                    uint32 = 0x08000100
	cfNumberSInt32Type                      int64  = 3
	cfNumberSInt64Type                      int64  = 4
	cfNumberFloat64Type                     int64  = 6
)

var (
	cgWinOnce sync.Once
	cgWinErr  error

	fnCGWindowListCopyWindowInfo                 func(options uint32, relativeToWindow uint32) uintptr
	fnCGRectMakeWithDictionaryRepresentation     func(dict uintptr, rect *cgRect) bool
	fnCFArrayGetCount                            func(array uintptr) int64
	fnCFArrayGetValueAtIndex                     func(array uintptr, idx int64) uintptr
	fnCFDictionaryGetValue                       func(dict uintptr, key uintptr) uintptr
	fnCFNumberGetValue                           func(number uintptr, theType int64, valuePtr unsafe.Pointer) bool
	fnCFStringCreateWithCString                  func(alloc uintptr, cStr string, encoding uint32) uintptr
	fnCFStringGetCString                         func(theString uintptr, buf *byte, bufSize int64, encoding uint32) bool
	fnCFRelease                                  func(cf uintptr)

	keyWindowNumber    uintptr
	keyWindowLayer     uintptr
	keyWindowAlpha     uintptr
	keyWindowOwnerPID  uintptr
	keyWindowName      uintptr
	keyWindowOwnerName uintptr
	keyWindowBounds    uintptr
)

func initCGWindowAPI() error {
	cgWinOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			cgWinErr = fmt.Errorf("capture(darwin): dlopen CoreGraphics: %w", err)
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			cgWinErr = fmt.Errorf("capture(darwin): dlopen CoreFoundation: %w", err)
			return
		}

		purego.RegisterLibFunc(&fnCGWindowListCopyWindowInfo, cg, "CGWindowListCopyWindowInfo")
		purego.RegisterLibFunc(&fnCGRectMakeWithDictionaryRepresentation, cg, "CGRectMakeWithDictionaryRepresentation")
		purego.RegisterLibFunc(&fnCFArrayGetCount, cf, "CFArrayGetCount")
		purego.RegisterLibFunc(&fnCFArrayGetValueAtIndex, cf, "CFArrayGetValueAtIndex")
		purego.RegisterLibFunc(&fnCFDictionaryGetValue, cf, "CFDictionaryGetValue")
		purego.RegisterLibFunc(&fnCFNumberGetValue, cf, "CFNumberGetValue")
		purego.RegisterLibFunc(&fnCFStringCreateWithCString, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&fnCFStringGetCString, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&fnCFRelease, cf, "CFRelease")

		keyWindowNumber = fnCFStringCreateWithCString(0, "kCGWindowNumber", cfStringEncodingUTF8)
		keyWindowLayer = fnCFStringCreateWithCString(0, "kCGWindowLayer", cfStringEncodingUTF8)
		keyWindowAlpha = fnCFStringCreateWithCString(0, "kCGWindowAlpha", cfStringEncodingUTF8)
		keyWindowOwnerPID = fnCFStringCreateWithCString(0, "kCGWindowOwnerPID", cfStringEncodingUTF8)
		keyWindowName = fnCFStringCreateWithCString(0, "kCGWindowName", cfStringEncodingUTF8)
		keyWindowOwnerName = fnCFStringCreateWithCString(0, "kCGWindowOwnerName", cfStringEncodingUTF8)
		keyWindowBounds = fnCFStringCreateWithCString(0, "kCGWindowBounds", cfStringEncodingUTF8)
	})
	return cgWinErr
}

func listWindows(d mygo.Display) ([]WindowInfo, error) {
	if err := initCGWindowAPI(); err != nil {
		return nil, err
	}

	arr := fnCGWindowListCopyWindowInfo(cgWindowListOptionOnScreenOnly|cgWindowListExcludeDesktopElements, 0)
	if arr == 0 {
		return nil, nil
	}
	defer fnCFRelease(arr)

	count := fnCFArrayGetCount(arr)
	if count <= 0 {
		return nil, nil
	}

	selfPID := int64(os.Getpid())
	displayLocal := image.Rect(0, 0, d.Bounds.Width, d.Bounds.Height)
	out := make([]WindowInfo, 0, count)

	for i := int64(0); i < count; i++ {
		dict := fnCFArrayGetValueAtIndex(arr, i)
		if dict == 0 {
			continue
		}

		layer, ok := cfDictInt64(dict, keyWindowLayer)
		if !ok || layer != 0 {
			continue
		}
		alpha, ok := cfDictFloat64(dict, keyWindowAlpha)
		if !ok || alpha <= 0 {
			continue
		}
		pid, ok := cfDictInt64(dict, keyWindowOwnerPID)
		if !ok || pid == selfPID {
			continue
		}

		boundsDict := fnCFDictionaryGetValue(dict, keyWindowBounds)
		if boundsDict == 0 {
			continue
		}
		var r cgRect
		if !fnCGRectMakeWithDictionaryRepresentation(boundsDict, &r) {
			continue
		}
		if r.Size.Width < 40 || r.Size.Height < 40 {
			continue
		}

		local := image.Rect(
			int(math.Round(r.Origin.X))-d.Bounds.X,
			int(math.Round(r.Origin.Y))-d.Bounds.Y,
			int(math.Round(r.Origin.X+r.Size.Width))-d.Bounds.X,
			int(math.Round(r.Origin.Y+r.Size.Height))-d.Bounds.Y,
		).Intersect(displayLocal)
		if local.Dx() < 40 || local.Dy() < 40 {
			continue
		}

		winID, _ := cfDictInt64(dict, keyWindowNumber)
		title := cfDictString(dict, keyWindowName)
		owner := cfDictString(dict, keyWindowOwnerName)
		if title == "" {
			title = owner
		}

		out = append(out, WindowInfo{
			ID:     uint32(winID),
			Title:  title,
			Owner:  owner,
			Bounds: local,
		})
	}
	return out, nil
}

func cfDictInt64(dict, key uintptr) (int64, bool) {
	v := fnCFDictionaryGetValue(dict, key)
	if v == 0 {
		return 0, false
	}
	var res int64
	if fnCFNumberGetValue(v, cfNumberSInt64Type, unsafe.Pointer(&res)) {
		return res, true
	}
	var res32 int32
	if fnCFNumberGetValue(v, cfNumberSInt32Type, unsafe.Pointer(&res32)) {
		return int64(res32), true
	}
	return 0, false
}

func cfDictFloat64(dict, key uintptr) (float64, bool) {
	v := fnCFDictionaryGetValue(dict, key)
	if v == 0 {
		return 0, false
	}
	var res float64
	if fnCFNumberGetValue(v, cfNumberFloat64Type, unsafe.Pointer(&res)) {
		return res, true
	}
	return 0, false
}

func cfDictString(dict, key uintptr) string {
	v := fnCFDictionaryGetValue(dict, key)
	if v == 0 {
		return ""
	}
	var buf [512]byte
	if !fnCFStringGetCString(v, &buf[0], int64(len(buf)), cfStringEncodingUTF8) {
		return ""
	}
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf[:])
}
