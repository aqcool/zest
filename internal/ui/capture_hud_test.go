package zestui

import (
	"context"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/capture"
	"github.com/zest-app/zest/internal/ocr"
)

func TestCaptureHUDToolbarCopyAndPin(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 800; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 32, G: 36, B: 44, A: 255})
		}
	}
	snap := &capture.Snapshot{
		Img:    img,
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 500},
		Scale:  1.0,
	}

	state := NewAppState(nil)
	var copiedDims string
	var copiedImg *image.NRGBA

	sess := NewCaptureSession(state, snap, CaptureCallbacks{
		OnCopyImage: func(out *image.NRGBA, dims string) {
			copiedImg = out
			copiedDims = dims
		},
	})
	sess.SetInitialSelection(60, 50, 320, 200)

	tt := ui.NewTester(sess.View, 800, 500)
	tt.Frame()

	if err := tt.Click("框"); err != nil {
		t.Fatalf("click rect tool: %v", err)
	}
	tt.Frame()
	if sess.activeTool != capture.ToolRect {
		t.Fatalf("expected activeTool ToolRect, got %v", sess.activeTool)
	}

	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click copy button: %v", err)
	}
	tt.Frame()

	if copiedImg == nil || copiedDims != "320 × 200" {
		t.Fatalf("unexpected copy result: img=%v dims=%q", copiedImg != nil, copiedDims)
	}
	if copiedImg.Bounds().Dx() != 320 || copiedImg.Bounds().Dy() != 200 {
		t.Fatalf("expected cropped 320x200, got %dx%d", copiedImg.Bounds().Dx(), copiedImg.Bounds().Dy())
	}
}

func TestCaptureHUDWindowSnapEllipseAndUndoRedo(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
	snap := &capture.Snapshot{
		Img:    img,
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 500},
		Scale:  1.0,
	}
	state := NewAppState(nil)
	sess := NewCaptureSession(state, snap, CaptureCallbacks{})
	sess.SetWindowSnap([]capture.WindowInfo{
		{ID: 1, Title: "Terminal", Bounds: image.Rect(100, 80, 500, 360)},
	})

	tt := ui.NewTester(sess.View, 800, 500)
	tt.Frame()

	// 悬停并点击识别出的窗口矩形，自动锁定为选区
	tt.Move(220, 180)
	tt.Frame()
	tt.ClickAt(220, 180)
	tt.Frame()

	if !sess.hasSel || sess.selW != 400 || sess.selH != 280 {
		t.Fatalf("expected snapped window selection 400x280, got hasSel=%v %.0fx%.0f", sess.hasSel, sess.selW, sess.selH)
	}

	// 切换椭圆工具并检验 Undo/Redo
	if err := tt.Click("圆"); err != nil {
		t.Fatalf("click ellipse tool: %v", err)
	}
	tt.Frame()
	if sess.activeTool != capture.ToolEllipse {
		t.Fatalf("expected activeTool ToolEllipse, got %v", sess.activeTool)
	}

	sess.annotations = append(sess.annotations, capture.Annotation{Tool: capture.ToolEllipse, X: 10, Y: 10, X2: 90, Y2: 70})
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if len(sess.annotations) != 0 || len(sess.redoStack) != 1 {
		t.Fatalf("expected undo to move annotation to redoStack, got ann=%d redo=%d", len(sess.annotations), len(sess.redoStack))
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tt.Frame()
	if len(sess.annotations) != 1 || len(sess.redoStack) != 0 {
		t.Fatalf("expected redo to restore annotation, got ann=%d redo=%d", len(sess.annotations), len(sess.redoStack))
	}
}

func TestPinSessionZoomAndOpacityBounds(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	state := NewAppState(nil)
	pin := NewPinSession(state, img, "200 × 100", 2.0, nil)

	w, h := pin.InitialSize()
	if w != 200 || h != 100 {
		t.Fatalf("expected 200x100 logical size on 2x display, got %dx%d", w, h)
	}

	pin.applyScroll(-10, false)
	if pin.scale <= 1.0 {
		t.Fatalf("expected scale > 1.0 after zoom in, got %v", pin.scale)
	}

	pin.applyScroll(10, true)
	if pin.opacity >= 1.0 {
		t.Fatalf("expected opacity < 1.0 after alt-scroll down, got %v", pin.opacity)
	}

	tt := ui.NewTester(pin.View, w, h)
	tt.Frame()
}

func TestCaptureHUDHandleHoverCursorAndToolbarTooltips(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
	snap := &capture.Snapshot{
		Img:    img,
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 500},
		Scale:  1.0,
	}
	state := NewAppState(nil)
	sess := NewCaptureSession(state, snap, CaptureCallbacks{})
	sess.SetInitialSelection(100, 80, 300, 200)

	tt := ui.NewTester(sess.View, 800, 500)
	tt.Frame()

	handles := []struct {
		dir    string
		x, y   float32
		cursor ui.Cursor
	}{
		{"nw", 100, 80, ui.CursorResizeNWSE},
		{"n", 250, 80, ui.CursorResizeNS},
		{"ne", 400, 80, ui.CursorResizeNESW},
		{"w", 100, 180, ui.CursorResizeEW},
		{"e", 400, 180, ui.CursorResizeEW},
		{"sw", 100, 280, ui.CursorResizeNESW},
		{"s", 250, 280, ui.CursorResizeNS},
		{"se", 400, 280, ui.CursorResizeNWSE},
	}
	for _, tc := range handles {
		tt.Move(tc.x, tc.y)
		tt.Frame()
		if sess.hoveredHandle != tc.dir {
			t.Fatalf("expected hoveredHandle=%q at (%.0f,%.0f), got %q", tc.dir, tc.x, tc.y, sess.hoveredHandle)
		}
		if got := tt.Cursor(); got != tc.cursor {
			t.Fatalf("handle %q expected cursor %v, got %v", tc.dir, tc.cursor, got)
		}
	}

	// 移动到选区中心，恢复为移动光标
	tt.Move(250, 180)
	tt.Frame()
	if sess.hoveredHandle != "" || tt.Cursor() != ui.CursorMove {
		t.Fatalf("expected center hover cleared and CursorMove, got handle=%q cursor=%v", sess.hoveredHandle, tt.Cursor())
	}

	// 悬停到工具栏按钮，显示对应中文 Tooltip 且切为手形光标
	toolbarTips := []struct {
		label string
		tip   string
	}{
		{"框", "矩形标注"},
		{"长图", "滚动长截图"},
		{"保存", "保存 (⌘S)"},
	}
	for _, tc := range toolbarTips {
		r, ok := tt.Find(tc.label)
		if !ok {
			t.Fatalf("toolbar button %q not found", tc.label)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		if tt.Cursor() != ui.CursorPointer {
			t.Fatalf("button %q expected CursorPointer, got %v", tc.label, tt.Cursor())
		}
		if !tt.HasText(tc.tip) {
			t.Fatalf("button %q expected tooltip %q visible, texts=%q", tc.label, tc.tip, tt.Texts())
		}
		if sess.shouldShowLoupe() {
			t.Fatalf("expected loupe hidden while hovering toolbar button %q", tc.label)
		}
	}

	// 未选区且鼠标移入画布时，应展示放大镜瞄准起点
	sess.hasSel = false
	tt.Move(220, 180)
	tt.Frame()
	if !sess.shouldShowLoupe() {
		t.Fatal("expected loupe visible before selection when pointer is on canvas")
	}
}

func TestCaptureHUDToolbarBlurRedoCloseAndOCR(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
	snap := &capture.Snapshot{
		Img:    img,
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 500},
		Scale:  1.0,
	}
	state := NewAppState(nil)
	var copiedTexts []string
	sess := NewCaptureSession(state, snap, CaptureCallbacks{
		OnCopyText: func(txt string) {
			copiedTexts = append(copiedTexts, txt)
		},
		OnRecognize: func(_ context.Context, _ *image.NRGBA, _ func(string, float64)) (*ocr.Result, error) {
			return &ocr.Result{
				Lines: []ocr.TextLine{
					{Text: "Hello Zest", Confidence: 0.99, Box: image.Rect(20, 20, 140, 50)},
					{Text: "PP-OCRv6 ONNX", Confidence: 0.98, Box: image.Rect(20, 70, 180, 100)},
				},
				FullText: "Hello Zest\nPP-OCRv6 ONNX",
			}, nil
		},
	})
	sess.SetInitialSelection(60, 50, 320, 200)

	tt := ui.NewTester(sess.View, 800, 500)
	tt.Frame()

	// 切换马赛克 -> 高斯模糊
	if err := tt.Click("码"); err != nil {
		t.Fatalf("click mosaic tool: %v", err)
	}
	tt.Frame()
	if err := tt.Click("高斯模糊"); err != nil {
		t.Fatalf("click gaussian blur mode: %v", err)
	}
	tt.Frame()
	if !sess.mosaicBlur {
		t.Fatal("expected sess.mosaicBlur true after clicking 高斯模糊")
	}

	// 验证荧光笔与聚光灯工具可激活
	if err := tt.Click("荧光"); err != nil {
		t.Fatalf("click highlighter: %v", err)
	}
	tt.Frame()
	if sess.activeTool != capture.ToolHighlighter {
		t.Fatalf("expected ToolHighlighter, got %v", sess.activeTool)
	}
	if err := tt.Click("聚光"); err != nil {
		t.Fatalf("click spotlight: %v", err)
	}
	tt.Frame()
	if sess.activeTool != capture.ToolSpotlight {
		t.Fatalf("expected ToolSpotlight, got %v", sess.activeTool)
	}
	// 切回 ToolNone 便于点击原图识别文本框
	if err := tt.Click("聚光"); err != nil {
		t.Fatalf("toggle spotlight off: %v", err)
	}
	tt.Frame()

	// 触发 OCR 并等待异步推理结束
	if err := tt.Click("OCR"); err != nil {
		t.Fatalf("click OCR: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		sess.ocrMu.Lock()
		busy := sess.ocrBusy
		res := sess.ocrResult
		sess.ocrMu.Unlock()
		if !busy && res != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()

	if !tt.HasText("文字识别 · 2 行") {
		t.Fatalf("expected OCR result header, texts=%q", tt.Texts())
	}

	// 点击原图识别出的第一行文本框 (60+40, 50+35) = (100, 85)
	tt.ClickAt(100, 85)
	tt.Frame()
	if len(copiedTexts) != 1 || copiedTexts[0] != "Hello Zest" {
		t.Fatalf("expected line copy 'Hello Zest', got %v", copiedTexts)
	}

	// 点击结果卡片上的「复制全部」
	if err := tt.Click("复制全部"); err != nil {
		t.Fatalf("click copy all: %v", err)
	}
	tt.Frame()
	if len(copiedTexts) != 2 || copiedTexts[1] != "Hello Zest\nPP-OCRv6 ONNX" {
		t.Fatalf("expected full text copy, got %v", copiedTexts)
	}

	// 点击关闭按钮退出覆盖层
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("click close: %v", err)
	}
	tt.Frame()
	if !sess.closed {
		t.Fatal("expected sess.closed true after clicking 关闭")
	}
}

func TestCaptureHUDLoupeFollowsPointerWithoutManualFrame(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 600, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 600; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 120, B: 200, A: 255})
		}
	}
	snap := &capture.Snapshot{
		Img:    img,
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 600, Height: 400},
		Scale:  1,
	}

	sess := NewCaptureSession(NewAppState(nil), snap, CaptureCallbacks{})
	defer sess.Close()

	// 未框选时，指针移动应返回 true 以请求重绘放大镜。
	if !sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerMove, X: 90, Y: 90}, 600, 400) {
		t.Fatal("expected handleCanvasInput to return true when moving before selection")
	}

	tt := ui.NewTester(sess.View, 600, 400)
	tt.Frame()

	// 不手动调用 tt.Frame()，连续 Move 后画布像素必须随放大镜位置自动更新。
	tt.Move(120, 120)
	img1 := tt.Image()
	oldBefore := img1.RGBAAt(160, 140)
	newBefore := img1.RGBAAt(400, 260)

	tt.Move(360, 240)
	if sess.cursorX != 360 || sess.cursorY != 240 {
		t.Fatalf("cursor = (%.0f, %.0f), want (360, 240)", sess.cursorX, sess.cursorY)
	}
	img2 := tt.Image()
	oldAfter := img2.RGBAAt(160, 140)
	newAfter := img2.RGBAAt(400, 260)

	if oldBefore == oldAfter && newBefore == newAfter {
		t.Fatalf("expected loupe pixels to redraw on Move without manual Frame(); old=(%v->%v) new=(%v->%v)",
			oldBefore, oldAfter, newBefore, newAfter)
	}

	// 已存在选区时，在选区外空白区域移动鼠标不应触发无效重绘。
	sess.SetInitialSelection(100, 100, 200, 150)
	if sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerMove, X: 20, Y: 20}, 600, 400) {
		t.Fatal("expected handleCanvasInput to return false outside existing selection")
	}
}

func TestCaptureHUDWindowProximityAndEdgeSnap(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
	snap := &capture.Snapshot{
		Img:    img,
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 500},
		Scale:  1.0,
	}
	sess := NewCaptureSession(NewAppState(nil), snap, CaptureCallbacks{})
	defer sess.Close()
	sess.SetWindowSnap([]capture.WindowInfo{
		{ID: 1, Title: "Terminal", Bounds: image.Rect(100, 80, 500, 360)},
	})

	// 1. 距离目标窗口边缘 10px（x=90, y=180）时仍能自动吸附高亮，单击即选中整个窗口
	sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerMove, X: 90, Y: 180}, 800, 500)
	if sess.hoveredWinIndex != 0 {
		t.Fatalf("expected proximity snap to window 0 at (90,180), got %d", sess.hoveredWinIndex)
	}
	sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: 90, Y: 180}, 800, 500)
	sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 90, Y: 180}, 800, 500)
	if !sess.hasSel || sess.selX != 100 || sess.selY != 80 || sess.selW != 400 || sess.selH != 280 {
		t.Fatalf("expected click near window to select 100,80 400x280, got hasSel=%v (%.0f,%.0f %.0fx%.0f)",
			sess.hasSel, sess.selX, sess.selY, sess.selW, sess.selH)
	}

	// 右键取消选区后，移动到远离窗口的位置 (20, 20) 不应吸附
	sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerDown, Button: 1, X: 20, Y: 20}, 800, 500)
	if sess.hasSel || sess.hoveredWinIndex != -1 {
		t.Fatalf("expected no snap at (20,20), got hasSel=%v hovered=%d", sess.hasSel, sess.hoveredWinIndex)
	}

	// 2. 自由拖拽框选，终点靠近窗口右下角 6px 内 (495, 356) 时自动磁吸至 (500, 360)
	sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: 200, Y: 150}, 800, 500)
	sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerMove, X: 495, Y: 356}, 800, 500)
	if sess.selX != 200 || sess.selY != 150 || sess.selW != 300 || sess.selH != 210 {
		t.Fatalf("expected magnetic edge snap to (200,150 300x210), got (%.0f,%.0f %.0fx%.0f)",
			sess.selX, sess.selY, sess.selW, sess.selH)
	}

	// 3. 按住 Alt 键拖动时临时禁用磁吸
	sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerMove, Mods: ui.Alt, X: 495, Y: 356}, 800, 500)
	if sess.selW != 295 || sess.selH != 206 {
		t.Fatalf("expected Alt to disable edge snap (295x206), got %.0fx%.0f", sess.selW, sess.selH)
	}
	sess.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, Mods: ui.Alt, X: 495, Y: 356}, 800, 500)
}
