package capture

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"github.com/egoist/mygo"
)

// Snapshot 保存单个显示器的物理像素快照及对应的逻辑 DIP 坐标信息。
type Snapshot struct {
	Img    *image.NRGBA
	Bounds mygo.Rectangle // 显示器逻辑坐标与宽高（DIP）
	Scale  float64        // 实际缩放倍率（物理像素 / 逻辑 DIP）
}

// CaptureDisplay 捕获指定显示器的完整画面（零 CGO，按平台分发）。
func CaptureDisplay(d mygo.Display) (*Snapshot, error) {
	return captureDisplay(d)
}

// CaptureRect 捕获指定显示器上的局部逻辑区域，供后续 M3 滚动长截图复用。
func CaptureRect(d mygo.Display, logicalRect image.Rectangle) (*image.NRGBA, error) {
	snap, err := captureDisplay(d)
	if err != nil {
		return nil, err
	}
	return CropLogical(snap, logicalRect), nil
}

// NewRectCapturer 创建可复用的区域抓帧器，在滚动长截图期间直接从显卡帧缓冲采样并剔除自身悬浮窗。
func NewRectCapturer(d mygo.Display, logicalRect image.Rectangle) (*RectCapturer, error) {
	return newRectCapturer(d, logicalRect)
}

// CropLogical 将相对于显示器左上角的逻辑 DIP 选区裁切为物理分辨率子图。
func CropLogical(snap *Snapshot, dipRect image.Rectangle) *image.NRGBA {
	if snap == nil || snap.Img == nil {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	scale := snap.Scale
	if scale <= 0 {
		scale = 1
	}

	norm := dipRect.Canon()
	srcBounds := snap.Img.Bounds()
	pxRect := image.Rect(
		int(math.Round(float64(norm.Min.X)*scale)),
		int(math.Round(float64(norm.Min.Y)*scale)),
		int(math.Round(float64(norm.Max.X)*scale)),
		int(math.Round(float64(norm.Max.Y)*scale)),
	).Intersect(srcBounds)

	if pxRect.Empty() {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}

	dst := image.NewNRGBA(image.Rect(0, 0, pxRect.Dx(), pxRect.Dy()))
	draw.Draw(dst, dst.Bounds(), snap.Img, pxRect.Min, draw.Src)
	return dst
}

// PixelAtLogical 读取逻辑坐标 (dipX, dipY) 处的真实像素颜色及大写 #RRGGBB 字符串。
func PixelAtLogical(snap *Snapshot, dipX, dipY float32) (color.NRGBA, string) {
	if snap == nil || snap.Img == nil {
		return color.NRGBA{A: 255}, "#000000"
	}
	scale := snap.Scale
	if scale <= 0 {
		scale = 1
	}
	b := snap.Img.Bounds()
	px := int(math.Round(float64(dipX) * scale))
	py := int(math.Round(float64(dipY) * scale))
	if px < b.Min.X {
		px = b.Min.X
	}
	if px >= b.Max.X {
		px = b.Max.X - 1
	}
	if py < b.Min.Y {
		py = b.Min.Y
	}
	if py >= b.Max.Y {
		py = b.Max.Y - 1
	}
	c := snap.Img.NRGBAAt(px, py)
	hex := fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	return c, hex
}

// EncodePNG 将图像编码为标准 PNG 字节流，供剪贴板写入与本地保存使用。
func EncodePNG(img image.Image) ([]byte, error) {
	if img == nil {
		return nil, fmt.Errorf("capture: nil image")
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ToNRGBA 将任意 image.Image 安全转换为紧致存储的 *image.NRGBA。
func ToNRGBA(src image.Image) *image.NRGBA {
	if nrgba, ok := src.(*image.NRGBA); ok && nrgba.Bounds().Min == (image.Point{}) {
		return nrgba
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}
