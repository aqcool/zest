package capture

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/egoist/mygo"
)

func TestCropLogicalAndPixelSampling(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 400; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 30, B: 40, A: 255})
		}
	}
	target := color.NRGBA{R: 0x9A, G: 0xC9, B: 0x2B, A: 255}
	img.SetNRGBA(100, 50, target)

	snap := &Snapshot{
		Img:    img,
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 200, Height: 100},
		Scale:  2.0,
	}

	gotColor, gotHex := PixelAtLogical(snap, 50, 25)
	if gotColor != target || gotHex != "#9AC92B" {
		t.Fatalf("unexpected sampled pixel: %+v %s", gotColor, gotHex)
	}

	cropped := CropLogical(snap, image.Rect(40, 20, 90, 60))
	if cropped.Bounds().Dx() != 100 || cropped.Bounds().Dy() != 80 {
		t.Fatalf("expected physical 100x80 crop, got %dx%d", cropped.Bounds().Dx(), cropped.Bounds().Dy())
	}
	if c := cropped.NRGBAAt(20, 10); c != target {
		t.Fatalf("expected target pixel at cropped (20,10), got %+v", c)
	}
}

func TestRenderAnnotatedAndEncodePNG(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			if x%2 == 0 {
				base.SetNRGBA(x, y, color.NRGBA{R: 240, G: 240, B: 240, A: 255})
			} else {
				base.SetNRGBA(x, y, color.NRGBA{R: 40, G: 40, B: 40, A: 255})
			}
		}
	}

	red := color.NRGBA{R: 229, G: 72, B: 77, A: 255}
	out := RenderAnnotated(base, 1.0, []Annotation{
		{Tool: ToolRect, X: 10, Y: 10, X2: 80, Y2: 60, Color: red, Stroke: 2},
		{Tool: ToolArrow, X: 20, Y: 100, X2: 140, Y2: 90, Color: red, Stroke: 3},
		{Tool: ToolMosaic, X: 100, Y: 10, X2: 160, Y2: 50},
		{Tool: ToolStep, X: 175, Y: 85, Step: 1, Color: red},
	})

	if c := out.NRGBAAt(10, 10); c != red {
		t.Fatalf("expected red border at (10,10), got %+v", c)
	}
	p1 := out.NRGBAAt(110, 20)
	p2 := out.NRGBAAt(111, 20)
	if p1 != p2 || p1.R < 120 || p1.R > 160 {
		t.Fatalf("expected mosaic averaged block around 140, got %+v and %+v", p1, p2)
	}

	pngData, err := EncodePNG(out)
	if err != nil {
		t.Fatalf("EncodePNG failed: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
	if err != nil || cfg.Width != 200 || cfg.Height != 120 {
		t.Fatalf("invalid encoded png: err=%v cfg=%+v", err, cfg)
	}
}

func TestRenderUnicodeTextEllipseAndPen(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 260, 160))
	bg := color.NRGBA{R: 250, G: 250, B: 250, A: 255}
	for y := 0; y < 160; y++ {
		for x := 0; x < 260; x++ {
			base.SetNRGBA(x, y, bg)
		}
	}

	blue := color.NRGBA{R: 10, G: 132, B: 255, A: 255}
	green := color.NRGBA{R: 48, G: 164, B: 108, A: 255}
	out := RenderAnnotated(base, 1.0, []Annotation{
		{Tool: ToolText, X: 16, Y: 16, Text: "Zest 测试标签", Color: blue},
		{Tool: ToolEllipse, X: 20, Y: 70, X2: 120, Y2: 140, Color: green, Stroke: 3},
		{Tool: ToolPen, Points: []Point{{140, 80}, {180, 110}, {220, 90}}, Color: blue, Stroke: 3},
	})

	// 确认文字区域不再只留黑底，必须渲染出带蓝色的前景像素（包括中文与英文字母）
	bluePixels := 0
	for y := 18; y < 48; y++ {
		for x := 24; x < 180; x++ {
			c := out.NRGBAAt(x, y)
			if c.B > 180 && c.R < 100 {
				bluePixels++
			}
		}
	}
	if bluePixels < 15 {
		t.Fatalf("expected non-digit text foreground pixels inside tag, got %d", bluePixels)
	}

	// 确认椭圆边界和手绘笔迹均有像素绘制
	greenPixels := 0
	for y := 68; y < 142; y++ {
		for x := 18; x < 122; x++ {
			c := out.NRGBAAt(x, y)
			if c.G > 140 && c.R < 100 {
				greenPixels++
			}
		}
	}
	if greenPixels < 20 {
		t.Fatalf("expected ellipse border pixels, got %d", greenPixels)
	}

	penCol := out.NRGBAAt(180, 110)
	if penCol.B < 180 {
		t.Fatalf("expected pen stroke pixel near midpoint, got %+v", penCol)
	}
}

func TestRenderHighlighterSpotlightAndGaussianBlur(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			c := color.NRGBA{R: 240, G: 240, B: 240, A: 255}
			if x >= 110 && x < 180 && y >= 20 && y < 60 && ((x+y)%2 == 0) {
				c = color.NRGBA{R: 20, G: 20, B: 20, A: 255}
			}
			base.SetNRGBA(x, y, c)
		}
	}

	yellow := color.NRGBA{R: 229, G: 160, B: 13, A: 255}
	out := RenderAnnotated(base, 1.0, []Annotation{
		{Tool: ToolSpotlight, X: 20, Y: 20, X2: 90, Y2: 80},
		{Tool: ToolHighlighter, Points: []Point{{30, 50}, {80, 50}}, Color: yellow, Stroke: 3},
	})

	// 聚光灯外侧应明显变暗，内部应保持明亮
	outside := out.NRGBAAt(5, 5)
	if outside.R > 150 {
		t.Fatalf("expected darkened outside spotlight, got %+v", outside)
	}
	inside := out.NRGBAAt(30, 25)
	if inside.R < 220 {
		t.Fatalf("expected bright inside spotlight, got %+v", inside)
	}
	// 荧光笔为半透明高亮，仍保留底色成分而非完全实心覆盖
	hl := out.NRGBAAt(55, 50)
	if hl.B < 100 || hl.R < 200 {
		t.Fatalf("expected translucent highlighter tint over white, got %+v", hl)
	}

	// 高斯模糊区域应平滑掉黑白棋盘格高对比像素
	blurOut := RenderAnnotated(base, 1.0, []Annotation{
		{Tool: ToolMosaic, X: 110, Y: 20, X2: 180, Y2: 60, MosaicBlur: true, Strength: 2},
	})
	blurPx := blurOut.NRGBAAt(145, 40)
	if blurPx.R < 90 || blurPx.R > 175 {
		t.Fatalf("expected gaussian blur smoothed value around 130, got %+v", blurPx)
	}
}
