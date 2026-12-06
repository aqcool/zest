//go:build darwin

package scroll

import (
	"fmt"
	"structs"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

type cgPoint struct {
	_ structs.HostLayout
	X float64
	Y float64
}

const (
	cgScrollEventUnitPixel uint32 = 0
	cgScrollEventUnitLine  uint32 = 1
	cgHIDEventTap          uint32 = 0
)

var (
	wheelOnce sync.Once
	wheelErr  error

	fnCGEventCreateScrollWheelEvent func(source uintptr, units uint32, wheelCount uint32, wheel1 int32) uintptr
	fnCGEventPost                   func(tap uint32, event uintptr)
	fnCGWarpMouseCursorPosition     func(newCursorPosition cgPoint) int32
	fnCFRelease                     func(cf uintptr)
)

func initWheelAPI() error {
	wheelOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			wheelErr = fmt.Errorf("scroll(darwin): dlopen CoreGraphics: %w", err)
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			wheelErr = fmt.Errorf("scroll(darwin): dlopen CoreFoundation: %w", err)
			return
		}

		purego.RegisterLibFunc(&fnCGEventCreateScrollWheelEvent, cg, "CGEventCreateScrollWheelEvent")
		purego.RegisterLibFunc(&fnCGEventPost, cg, "CGEventPost")
		purego.RegisterLibFunc(&fnCGWarpMouseCursorPosition, cg, "CGWarpMouseCursorPosition")
		purego.RegisterLibFunc(&fnCFRelease, cf, "CFRelease")
	})
	return wheelErr
}

func injectWheel(deltaLines int) error {
	if err := initWheelAPI(); err != nil {
		return err
	}
	ev := fnCGEventCreateScrollWheelEvent(0, cgScrollEventUnitLine, 1, int32(deltaLines))
	if ev == 0 {
		return fmt.Errorf("scroll(darwin): failed to create wheel event (check Accessibility permission)")
	}
	defer fnCFRelease(ev)
	fnCGEventPost(cgHIDEventTap, ev)
	return nil
}

func injectWheelAt(screenX, screenY, deltaPixels int) error {
	if err := initWheelAPI(); err != nil {
		return err
	}
	fnCGWarpMouseCursorPosition(cgPoint{X: float64(screenX), Y: float64(screenY)})

	// 拆分为 3 次微步像素滚动，减少平滑惯性动画跳跃感
	const steps = 3
	base := deltaPixels / steps
	rem := deltaPixels - base*(steps-1)
	for i := 0; i < steps; i++ {
		d := base
		if i == steps-1 {
			d = rem
		}
		if d == 0 {
			continue
		}
		ev := fnCGEventCreateScrollWheelEvent(0, cgScrollEventUnitPixel, 1, int32(d))
		if ev == 0 {
			return fmt.Errorf("scroll(darwin): failed to create pixel wheel event (check Accessibility permission)")
		}
		fnCGEventPost(cgHIDEventTap, ev)
		fnCFRelease(ev)
		if i < steps-1 {
			time.Sleep(18 * time.Millisecond)
		}
	}
	return nil
}
