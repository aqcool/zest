//go:build darwin

package capture

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"runtime"
	"structs"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type scPoint struct {
	_ structs.HostLayout
	X float64
	Y float64
}

type scSize struct {
	_ structs.HostLayout
	W float64
	H float64
}

type scRect struct {
	_      structs.HostLayout
	Origin scPoint
	Size   scSize
}

const (
	scPixelFormatBGRA        uint32 = 0x42475241 // 'BGRA'
	cgBitmapByteOrderMask    uint32 = 0x7000
	cgBitmapByteOrder32Lit   uint32 = 2 << 12
	cgBitmapByteOrder16Lit   uint32 = 1 << 12
	cgBitmapByteOrderDefault uint32 = 0
)

var (
	sckOnce sync.Once
	sckErr  error

	clsSCShareableContent  objc.Class
	clsSCContentFilter     objc.Class
	clsSCStreamConfig      objc.Class
	clsSCScreenshotManager objc.Class
	clsNSArray             objc.Class

	selAlloc              objc.SEL
	selRetain             objc.SEL
	selRelease            objc.SEL
	selArray              objc.SEL
	selArrayWithObject    objc.SEL
	selCount              objc.SEL
	selObjectAtIndex      objc.SEL
	selDisplays           objc.SEL
	selApplications       objc.SEL
	selDisplayID          objc.SEL
	selFrame              objc.SEL
	selProcessID          objc.SEL
	selGetShareable       objc.SEL
	selInitWithDispExApps objc.SEL
	selRespondsToSel      objc.SEL
	selSetIncludeMenuBar  objc.SEL
	selPointPixelScale    objc.SEL
	selSetWidth           objc.SEL
	selSetHeight          objc.SEL
	selSetSourceRect      objc.SEL
	selSetShowsCursor     objc.SEL
	selSetPixelFormat     objc.SEL
	selSetScalesToFit     objc.SEL
	selCaptureImage       objc.SEL

	fnCGImageGetWidth          func(img uintptr) uintptr
	fnCGImageGetHeight         func(img uintptr) uintptr
	fnCGImageGetBytesPerRow    func(img uintptr) uintptr
	fnCGImageGetBitmapInfo     func(img uintptr) uint32
	fnCGImageGetDataProvider   func(img uintptr) uintptr
	fnCGDataProviderCopyData   func(provider uintptr) uintptr
	fnCFDataGetBytePtr         func(data uintptr) unsafe.Pointer
	fnCFDataGetLength          func(data uintptr) int64
	fnSCKCFRelease             func(cf uintptr)

	msgSCKRect      func(obj objc.ID, sel objc.SEL) scRect
	msgSCKSetRect   func(obj objc.ID, sel objc.SEL, r scRect)
	msgSCKSetBool   func(obj objc.ID, sel objc.SEL, v bool)
	msgSCKSetUint32 func(obj objc.ID, sel objc.SEL, v uint32)
	msgSCKSetUint64 func(obj objc.ID, sel objc.SEL, v uint64)
)

func initScreenCaptureKit() error {
	sckOnce.Do(func() {
		libObjC, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			sckErr = err
			return
		}
		msgSend, err := purego.Dlsym(libObjC, "objc_msgSend")
		if err != nil {
			sckErr = err
			return
		}
		msgSendStret := msgSend
		if runtime.GOARCH == "amd64" {
			if s, err := purego.Dlsym(libObjC, "objc_msgSend_stret"); err == nil {
				msgSendStret = s
			}
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			sckErr = err
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/ScreenCaptureKit.framework/ScreenCaptureKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			sckErr = err
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			sckErr = err
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			sckErr = err
			return
		}

		clsSCShareableContent = objc.GetClass("SCShareableContent")
		clsSCContentFilter = objc.GetClass("SCContentFilter")
		clsSCStreamConfig = objc.GetClass("SCStreamConfiguration")
		clsSCScreenshotManager = objc.GetClass("SCScreenshotManager")
		clsNSArray = objc.GetClass("NSArray")
		if clsSCShareableContent == 0 || clsSCContentFilter == 0 || clsSCStreamConfig == 0 || clsSCScreenshotManager == 0 || clsNSArray == 0 {
			sckErr = fmt.Errorf("capture(darwin): ScreenCaptureKit classes unavailable")
			return
		}

		selAlloc = objc.RegisterName("alloc")
		selRetain = objc.RegisterName("retain")
		selRelease = objc.RegisterName("release")
		selArray = objc.RegisterName("array")
		selArrayWithObject = objc.RegisterName("arrayWithObject:")
		selCount = objc.RegisterName("count")
		selObjectAtIndex = objc.RegisterName("objectAtIndex:")
		selDisplays = objc.RegisterName("displays")
		selApplications = objc.RegisterName("applications")
		selDisplayID = objc.RegisterName("displayID")
		selFrame = objc.RegisterName("frame")
		selProcessID = objc.RegisterName("processID")
		selGetShareable = objc.RegisterName("getShareableContentWithCompletionHandler:")
		selInitWithDispExApps = objc.RegisterName("initWithDisplay:excludingApplications:exceptingWindows:")
		selRespondsToSel = objc.RegisterName("respondsToSelector:")
		selSetIncludeMenuBar = objc.RegisterName("setIncludeMenuBar:")
		selPointPixelScale = objc.RegisterName("pointPixelScale")
		selSetWidth = objc.RegisterName("setWidth:")
		selSetHeight = objc.RegisterName("setHeight:")
		selSetSourceRect = objc.RegisterName("setSourceRect:")
		selSetShowsCursor = objc.RegisterName("setShowsCursor:")
		selSetPixelFormat = objc.RegisterName("setPixelFormat:")
		selSetScalesToFit = objc.RegisterName("setScalesToFit:")
		selCaptureImage = objc.RegisterName("captureImageWithFilter:configuration:completionHandler:")

		purego.RegisterLibFunc(&fnCGImageGetWidth, cg, "CGImageGetWidth")
		purego.RegisterLibFunc(&fnCGImageGetHeight, cg, "CGImageGetHeight")
		purego.RegisterLibFunc(&fnCGImageGetBytesPerRow, cg, "CGImageGetBytesPerRow")
		purego.RegisterLibFunc(&fnCGImageGetBitmapInfo, cg, "CGImageGetBitmapInfo")
		purego.RegisterLibFunc(&fnCGImageGetDataProvider, cg, "CGImageGetDataProvider")
		purego.RegisterLibFunc(&fnCGDataProviderCopyData, cg, "CGDataProviderCopyData")
		purego.RegisterLibFunc(&fnCFDataGetBytePtr, cf, "CFDataGetBytePtr")
		purego.RegisterLibFunc(&fnCFDataGetLength, cf, "CFDataGetLength")
		purego.RegisterLibFunc(&fnSCKCFRelease, cf, "CFRelease")

		purego.RegisterFunc(&msgSCKRect, msgSendStret)
		purego.RegisterFunc(&msgSCKSetRect, msgSend)
		purego.RegisterFunc(&msgSCKSetBool, msgSend)
		purego.RegisterFunc(&msgSCKSetUint32, msgSend)
		purego.RegisterFunc(&msgSCKSetUint64, msgSend)
	})
	return sckErr
}

func buildDisplayFilter(d mygo.Display) (filter objc.ID, scale float64, err error) {
	if err := initScreenCaptureKit(); err != nil {
		return 0, 0, err
	}

	type shareResult struct {
		content objc.ID
		hasErr  bool
	}
	ch := make(chan shareResult, 1)
	blk := objc.NewBlock(func(_ objc.Block, content uintptr, nsErr uintptr) {
		if content != 0 {
			objc.ID(content).Send(selRetain)
		}
		select {
		case ch <- shareResult{content: objc.ID(content), hasErr: nsErr != 0}:
		default:
			if content != 0 {
				objc.ID(content).Send(selRelease)
			}
		}
	})
	defer blk.Release()

	objc.ID(clsSCShareableContent).Send(selGetShareable, blk)

	var res shareResult
	select {
	case res = <-ch:
	case <-time.After(2 * time.Second):
		return 0, 0, fmt.Errorf("capture(darwin): SCShareableContent timeout")
	}
	if res.content == 0 || res.hasErr {
		if res.content != 0 {
			res.content.Send(selRelease)
		}
		return 0, 0, fmt.Errorf("capture(darwin): SCShareableContent failed")
	}
	defer res.content.Send(selRelease)

	displays := res.content.Send(selDisplays)
	dispCount := objc.Send[uint64](displays, selCount)
	if dispCount == 0 {
		return 0, 0, fmt.Errorf("capture(darwin): no SCDisplay found")
	}

	var matchedDisp objc.ID
	for i := uint64(0); i < dispCount; i++ {
		disp := displays.Send(selObjectAtIndex, i)
		if d.ID != 0 && uint64(objc.Send[uint32](disp, selDisplayID)) == uint64(d.ID) {
			matchedDisp = disp
			break
		}
		if matchedDisp == 0 {
			frame := msgSCKRect(disp, selFrame)
			if math.Abs(frame.Origin.X-float64(d.Bounds.X)) <= 2 &&
				math.Abs(frame.Origin.Y-float64(d.Bounds.Y)) <= 2 &&
				math.Abs(frame.Size.W-float64(d.Bounds.Width)) <= 2 &&
				math.Abs(frame.Size.H-float64(d.Bounds.Height)) <= 2 {
				matchedDisp = disp
			}
		}
	}
	if matchedDisp == 0 {
		matchedDisp = displays.Send(selObjectAtIndex, uint64(0))
	}

	myPID := int32(os.Getpid())
	apps := res.content.Send(selApplications)
	appCount := objc.Send[uint64](apps, selCount)
	var selfApp objc.ID
	for i := uint64(0); i < appCount; i++ {
		app := apps.Send(selObjectAtIndex, i)
		if objc.Send[int32](app, selProcessID) == myPID {
			selfApp = app
			break
		}
	}

	var exApps objc.ID
	if selfApp != 0 {
		exApps = objc.ID(clsNSArray).Send(selArrayWithObject, selfApp)
	} else {
		exApps = objc.ID(clsNSArray).Send(selArray)
	}
	emptyWins := objc.ID(clsNSArray).Send(selArray)

	f := objc.ID(clsSCContentFilter).Send(selAlloc).Send(selInitWithDispExApps, matchedDisp, exApps, emptyWins)
	if f == 0 {
		return 0, 0, fmt.Errorf("capture(darwin): init SCContentFilter failed")
	}
	if objc.Send[bool](f, selRespondsToSel, selSetIncludeMenuBar) {
		msgSCKSetBool(f, selSetIncludeMenuBar, true)
	}

	scale = d.ScaleFactor
	if objc.Send[bool](f, selRespondsToSel, selPointPixelScale) {
		if ps := float64(objc.Send[float32](f, selPointPixelScale)); ps > 0 {
			scale = ps
		}
	}
	if scale <= 0 {
		scale = 1
	}
	return f, scale, nil
}

func cgImageToNRGBA(cgImg uintptr) (*image.NRGBA, error) {
	if cgImg == 0 {
		return nil, fmt.Errorf("capture(darwin): nil CGImage")
	}
	w := int(fnCGImageGetWidth(cgImg))
	h := int(fnCGImageGetHeight(cgImg))
	bpr := int(fnCGImageGetBytesPerRow(cgImg))
	info := fnCGImageGetBitmapInfo(cgImg)
	if w <= 0 || h <= 0 || bpr < w*4 {
		return nil, fmt.Errorf("capture(darwin): invalid CGImage %dx%d bpr=%d", w, h, bpr)
	}

	prov := fnCGImageGetDataProvider(cgImg)
	if prov == 0 {
		return nil, fmt.Errorf("capture(darwin): nil CGDataProvider")
	}
	data := fnCGDataProviderCopyData(prov)
	if data == 0 {
		return nil, fmt.Errorf("capture(darwin): nil CGDataProvider data")
	}
	defer fnSCKCFRelease(data)

	ptr := fnCFDataGetBytePtr(data)
	length := int(fnCFDataGetLength(data))
	if ptr == nil || length < h*bpr {
		return nil, fmt.Errorf("capture(darwin): short CGImage pixel buffer (%d < %d)", length, h*bpr)
	}

	raw := unsafe.Slice((*byte)(ptr), length)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	pix := dst.Pix

	order := info & cgBitmapByteOrderMask
	isBGRA := order == cgBitmapByteOrder32Lit || order == cgBitmapByteOrder16Lit || order == cgBitmapByteOrderDefault
	if order == cgBitmapByteOrderDefault && info&0x1f == 1 {
		isBGRA = false
	}

	for y := 0; y < h; y++ {
		srcRow := raw[y*bpr : y*bpr+w*4]
		dstRow := pix[y*dst.Stride : y*dst.Stride+w*4]
		if isBGRA {
			for x := 0; x < w*4; x += 4 {
				dstRow[x+0] = srcRow[x+2]
				dstRow[x+1] = srcRow[x+1]
				dstRow[x+2] = srcRow[x+0]
				dstRow[x+3] = 255
			}
		} else {
			for x := 0; x < w*4; x += 4 {
				dstRow[x+0] = srcRow[x+0]
				dstRow[x+1] = srcRow[x+1]
				dstRow[x+2] = srcRow[x+2]
				dstRow[x+3] = 255
			}
		}
	}
	return dst, nil
}

func captureWithSCFilter(filter objc.ID, sourceRect scRect, outW, outH int) (*image.NRGBA, error) {
	if filter == 0 || outW <= 0 || outH <= 0 {
		return nil, fmt.Errorf("capture(darwin): invalid capture request")
	}

	cfg := objc.ID(clsSCStreamConfig).Send(selAlloc).Send(objc.RegisterName("init"))
	if cfg == 0 {
		return nil, fmt.Errorf("capture(darwin): alloc SCStreamConfiguration failed")
	}
	defer cfg.Send(selRelease)

	msgSCKSetUint64(cfg, selSetWidth, uint64(outW))
	msgSCKSetUint64(cfg, selSetHeight, uint64(outH))
	msgSCKSetRect(cfg, selSetSourceRect, sourceRect)
	msgSCKSetBool(cfg, selSetShowsCursor, false)
	msgSCKSetUint32(cfg, selSetPixelFormat, scPixelFormatBGRA)
	msgSCKSetBool(cfg, selSetScalesToFit, false)

	type imgResult struct {
		img *image.NRGBA
		err error
	}
	ch := make(chan imgResult, 1)
	blk := objc.NewBlock(func(_ objc.Block, cgImg uintptr, nsErr uintptr) {
		var r imgResult
		if nsErr != 0 || cgImg == 0 {
			r.err = fmt.Errorf("capture(darwin): SCScreenshotManager capture failed")
		} else {
			r.img, r.err = cgImageToNRGBA(cgImg)
		}
		select {
		case ch <- r:
		default:
		}
	})
	defer blk.Release()

	objc.ID(clsSCScreenshotManager).Send(selCaptureImage, filter, cfg, blk)

	select {
	case res := <-ch:
		return res.img, res.err
	case <-time.After(2 * time.Second):
		return nil, fmt.Errorf("capture(darwin): SCScreenshotManager timeout")
	}
}

func captureDisplaySCK(d mygo.Display) (*Snapshot, error) {
	filter, scale, err := buildDisplayFilter(d)
	if err != nil {
		return nil, err
	}
	defer filter.Send(selRelease)

	outW := int(math.Round(float64(d.Bounds.Width) * scale))
	outH := int(math.Round(float64(d.Bounds.Height) * scale))
	rect := scRect{
		Origin: scPoint{X: 0, Y: 0},
		Size:   scSize{W: float64(d.Bounds.Width), H: float64(d.Bounds.Height)},
	}
	img, err := captureWithSCFilter(filter, rect, outW, outH)
	if err != nil {
		return nil, err
	}
	if d.Bounds.Width > 0 && img.Bounds().Dx() > 0 {
		scale = float64(img.Bounds().Dx()) / float64(d.Bounds.Width)
	}
	return &Snapshot{
		Img:    img,
		Bounds: d.Bounds,
		Scale:  scale,
	}, nil
}

// RectCapturer 在 macOS 上复用 ScreenCaptureKit SCContentFilter，实现微秒级内存直出局部抓帧。
type RectCapturer struct {
	display    mygo.Display
	rect       image.Rectangle
	filter     objc.ID
	sourceRect scRect
	outW       int
	outH       int
}

func newRectCapturer(d mygo.Display, logicalRect image.Rectangle) (*RectCapturer, error) {
	norm := logicalRect.Canon()
	rc := &RectCapturer{
		display: d,
		rect:    norm,
	}
	if filter, scale, err := buildDisplayFilter(d); err == nil && filter != 0 {
		outW := max(1, int(math.Round(float64(norm.Dx())*scale)))
		outH := max(1, int(math.Round(float64(norm.Dy())*scale)))
		rc.filter = filter
		rc.sourceRect = scRect{
			Origin: scPoint{X: float64(norm.Min.X), Y: float64(norm.Min.Y)},
			Size:   scSize{W: float64(norm.Dx()), H: float64(norm.Dy())},
		}
		rc.outW = outW
		rc.outH = outH
	}
	return rc, nil
}

// Capture 执行单次选区抓帧（优先走 ScreenCaptureKit，失败自动降级）。
func (rc *RectCapturer) Capture() (*image.NRGBA, error) {
	if rc.filter != 0 {
		if img, err := captureWithSCFilter(rc.filter, rc.sourceRect, rc.outW, rc.outH); err == nil && img != nil {
			return img, nil
		}
	}
	return CaptureRect(rc.display, rc.rect)
}

// Close 释放持有的 ScreenCaptureKit SCContentFilter。
func (rc *RectCapturer) Close() {
	if rc.filter != 0 {
		rc.filter.Send(selRelease)
		rc.filter = 0
	}
}

// captureDisplay 优先使用 ScreenCaptureKit 内存直出抓屏（毫秒级且包含菜单栏与 Dock），不可用时降级 screencapture。
func captureDisplay(d mygo.Display) (*Snapshot, error) {
	if d.Bounds.Width <= 0 || d.Bounds.Height <= 0 {
		return nil, fmt.Errorf("capture(darwin): invalid display bounds %+v", d.Bounds)
	}
	if snap, err := captureDisplaySCK(d); err == nil && snap != nil {
		return snap, nil
	}
	return captureDisplayCLI(d)
}

func captureDisplayCLI(d mygo.Display) (*Snapshot, error) {
	tmp, err := os.CreateTemp("", "zest-snap-*.png")
	if err != nil {
		return nil, fmt.Errorf("capture(darwin): create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	regionArg := fmt.Sprintf("-R%d,%d,%d,%d",
		d.Bounds.X, d.Bounds.Y, d.Bounds.Width, d.Bounds.Height,
	)
	cmd := exec.Command("/usr/sbin/screencapture", "-x", "-r", "-t", "png", regionArg, tmpPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("capture(darwin): screencapture failed: %w (%s)", err, string(out))
	}

	f, err := os.Open(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("capture(darwin): open snapshot: %w", err)
	}
	defer f.Close()

	decoded, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("capture(darwin): decode png: %w", err)
	}
	nrgba := ToNRGBA(decoded)

	scale := d.ScaleFactor
	if d.Bounds.Width > 0 && nrgba.Bounds().Dx() > 0 {
		scale = float64(nrgba.Bounds().Dx()) / float64(d.Bounds.Width)
	}
	if scale <= 0 {
		scale = 1
	}

	return &Snapshot{
		Img:    nrgba,
		Bounds: d.Bounds,
		Scale:  scale,
	}, nil
}
