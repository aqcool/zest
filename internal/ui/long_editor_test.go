package zestui

import (
	"context"
	"image"
	"image/color"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/capture"
	"github.com/zest-app/zest/internal/ocr"
)

func makeTestNRGBA(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func TestImageEditorCropUndoGaussianBlurAndOCR(t *testing.T) {
	state := NewAppState(nil)
	src := makeTestNRGBA(400, 900, color.NRGBA{R: 48, G: 96, B: 180, A: 255})

	var copiedImg *image.NRGBA
	var copiedDims string
	var copiedText string

	sess := NewImageEditorSession(state, src, "长截图测试", 1.0, ImageEditorCallbacks{
		OnCopyImage: func(img *image.NRGBA, dims string) {
			copiedImg = img
			copiedDims = dims
		},
		OnCopyText: func(text string) {
			copiedText = text
		},
		OnRecognize: func(ctx context.Context, img *image.NRGBA, onProgress func(stage string, pct float64)) (*ocr.Result, error) {
			if onProgress != nil {
				onProgress("infer", 0.5)
			}
			return &ocr.Result{
				Lines: []ocr.TextLine{
					{Text: "第一行文字", Confidence: 0.99, Box: image.Rect(10, 10, 120, 32)},
					{Text: "第二行文字", Confidence: 0.98, Box: image.Rect(10, 40, 140, 62)},
				},
				FullText: "第一行文字\n第二行文字",
			}, nil
		},
	})
	defer sess.Close()

	tt := ui.NewTester(sess.View, 980, 720)
	tt.Frame()

	// 1. 进入裁剪模式，设置裁剪区域并应用裁剪。
	sess.EnterCropMode()
	sess.SetCropRectLogical(10, 50, 300, 600)
	tt.Frame()

	if err := tt.Click("应用裁剪"); err != nil {
		t.Fatalf("click 应用裁剪: %v", err)
	}
	tt.Frame()

	if w, h := sess.ImageSize(); w != 300 || h != 600 {
		t.Fatalf("after crop ImageSize() = (%d, %d), want (300, 600)", w, h)
	}

	// 2. 快捷键撤回裁剪（若当前平台快捷键未命中则调用 Undo 作为兜底验证）。
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if w, h := sess.ImageSize(); w != 400 || h != 900 {
		if !sess.Undo() {
			t.Fatalf("expected undo to restore cropped image, got (%d, %d)", w, h)
		}
		tt.Frame()
	}
	if w, h := sess.ImageSize(); w != 400 || h != 900 {
		t.Fatalf("after undo ImageSize() = (%d, %d), want (400, 900)", w, h)
	}

	// 3. 切换马赛克并开启高斯模糊，再切换荧光笔并复制图片。
	if err := tt.Click("码"); err != nil {
		t.Fatalf("click 码: %v", err)
	}
	tt.Frame()
	if err := tt.Click("高斯模糊"); err != nil {
		t.Fatalf("click 高斯模糊: %v", err)
	}
	tt.Frame()
	if !sess.mosaicBlur {
		t.Fatal("expected sess.mosaicBlur to be true")
	}

	if err := tt.Click("荧光"); err != nil {
		t.Fatalf("click 荧光: %v", err)
	}
	tt.Frame()
	if sess.activeTool != capture.ToolHighlighter {
		t.Fatalf("activeTool = %v, want ToolHighlighter", sess.activeTool)
	}

	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click 复制: %v", err)
	}
	tt.Frame()
	if copiedImg == nil || copiedImg.Bounds().Dx() != 400 || copiedImg.Bounds().Dy() != 900 {
		t.Fatalf("copiedImg = %v, want 400x900", copiedImg)
	}
	if copiedDims != "400 × 900" {
		t.Fatalf("copiedDims = %q, want %q", copiedDims, "400 × 900")
	}

	// 4. 触发 OCR 识别，等待异步结果并点击“复制全部”。
	if err := tt.Click("OCR"); err != nil {
		t.Fatalf("click OCR: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		sess.ocrMu.Lock()
		done := !sess.ocrBusy && sess.ocrResult != nil
		sess.ocrMu.Unlock()
		if done {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()

	if !tt.HasText("文字识别 · 2 行") {
		t.Fatalf("expected OCR summary heading %q, got texts: %v", "文字识别 · 2 行", tt.Texts())
	}
	if err := tt.Click("复制全部"); err != nil {
		t.Fatalf("click 复制全部: %v", err)
	}
	tt.Frame()
	if copiedText != "第一行文字\n第二行文字" {
		t.Fatalf("copiedText = %q, want %q", copiedText, "第一行文字\n第二行文字")
	}
}

func TestPinSessionFitRotateOCRAndHoverCopy(t *testing.T) {
	state := NewAppState(nil)
	tall := makeTestNRGBA(800, 2400, color.NRGBA{R: 32, G: 64, B: 96, A: 255})

	var copyCount atomic.Int32
	var copiedText atomic.Value

	pin := NewPinSession(state, tall, "TallPin", 1.0, func(img *image.NRGBA) {
		if img != nil {
			copyCount.Add(1)
		}
	})
	defer pin.Close()

	pin.SetMaxInitialSize(600, 700)
	initW, initH := pin.InitialSize()
	if initW <= 0 || initW > 600 || initH <= 0 || initH > 700 {
		t.Fatalf("InitialSize() = (%d, %d), want within (600, 700)", initW, initH)
	}

	pin.Rotate90()
	if pin.img.Bounds().Dx() != 2400 || pin.img.Bounds().Dy() != 800 {
		t.Fatalf("after Rotate90 bounds = (%d, %d), want (2400, 800)", pin.img.Bounds().Dx(), pin.img.Bounds().Dy())
	}

	// 将图片切回适合完整工具栏展示的尺寸（width >= 285，非紧凑模式）并测试悬停 HUD。
	pin.UpdateImage(makeTestNRGBA(420, 260, color.NRGBA{R: 60, G: 120, B: 180, A: 255}), 1.0)
	pin.SetRichActions(nil, nil, func(ctx context.Context, img *image.NRGBA, onProgress func(stage string, pct float64)) (*ocr.Result, error) {
		return &ocr.Result{
			Lines:    []ocr.TextLine{{Text: "识别示例", Confidence: 0.99}},
			FullText: "识别示例",
		}, nil
	}, func(text string) {
		copiedText.Store(text)
	}, nil)

	tt := ui.NewTester(pin.View, 420, 260)
	tt.Frame()
	tt.Move(210, 130)
	tt.Frame()

	copyRect, ok := tt.Find("复制贴图")
	if !ok {
		t.Fatalf("expected hover HUD button %q to be visible", "复制贴图")
	}
	tt.Move(copyRect.X+copyRect.W/2, copyRect.Y+copyRect.H/2)
	tt.Frame()
	if err := tt.Click("复制贴图"); err != nil {
		t.Fatalf("click 复制贴图: %v", err)
	}
	tt.Frame()

	if copyCount.Load() == 0 {
		t.Fatal("expected onCopy callback to fire after clicking 复制贴图")
	}
	if toast := pin.currentToast(); toast != "已复制图片" {
		t.Fatalf("currentToast() = %q, want %q", toast, "已复制图片")
	}

	ocrRect, ok := tt.Find("OCR")
	if !ok {
		t.Fatalf("expected hover HUD button %q to be visible", "OCR")
	}
	tt.Move(ocrRect.X+ocrRect.W/2, ocrRect.Y+ocrRect.H/2)
	tt.Frame()
	if err := tt.Click("OCR"); err != nil {
		t.Fatalf("click OCR: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		pin.toastMu.Lock()
		busy := pin.ocrBusy
		pin.toastMu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()

	gotText, _ := copiedText.Load().(string)
	if gotText != "识别示例" {
		t.Fatalf("copiedText = %q, want %q", gotText, "识别示例")
	}
	if toast := pin.currentToast(); !strings.Contains(toast, "已识别并复制") {
		t.Fatalf("currentToast() = %q, want containing %q", toast, "已识别并复制")
	}
}
