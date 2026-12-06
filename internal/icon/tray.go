package icon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// TrayPNG 生成 32x32（macOS 2x Retina 对应 16x16pt）单色透明底几何 Z 图标。
// 当 TrayOptions.IconIsTemplate 为 true 时，macOS 会按菜单栏深浅色自动反色。
func TrayPNG() []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	type seg struct{ x1, y1, x2, y2 float64 }
	segs := []seg{
		{6.5, 8.0, 25.5, 8.0},
		{25.5, 8.0, 6.5, 24.0},
		{6.5, 24.0, 25.5, 24.0},
	}

	const halfWidth = 2.0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			minDist := 1e9
			for _, s := range segs {
				d := distPointToSegment(px, py, s.x1, s.y1, s.x2, s.y2)
				if d < minDist {
					minDist = d
				}
			}
			cov := clamp01(halfWidth + 0.6 - minDist)
			if cov > 0 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: 0,
					G: 0,
					B: 0,
					A: uint8(math.Round(cov * 255)),
				})
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func distPointToSegment(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-x1, py-y1)
	}
	t := ((px-x1)*dx + (py-y1)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	projX := x1 + t*dx
	projY := y1 + t*dy
	return math.Hypot(px-projX, py-projY)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
