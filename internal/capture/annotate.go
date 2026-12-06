package capture

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
)

// Tool 标识选区截屏 HUD 中的批注工具类型。
type Tool int

const (
	ToolNone Tool = iota
	ToolRect
	ToolEllipse
	ToolArrow
	ToolPen
	ToolMosaic
	ToolStep
	ToolText
	ToolHighlighter
	ToolSpotlight
)

// Point 表示批注路径中的一个逻辑坐标点。
type Point struct {
	X float32
	Y float32
}

// Annotation 描述一条相对选区左上角（逻辑 DIP）的矢量批注记录。
type Annotation struct {
	Tool       Tool
	X, Y       float32
	X2, Y2     float32
	Points     []Point
	Color      color.NRGBA
	Stroke     float32
	Step       int
	Text       string
	MosaicBlur bool
	Strength   int
}

// RenderAnnotated 将批注列表按显示倍率光栅化合成到裁切后的物理分辨率图像上。
func RenderAnnotated(cropped *image.NRGBA, scale float64, items []Annotation) *image.NRGBA {
	if cropped == nil {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	if scale <= 0 {
		scale = 1
	}

	out := image.NewNRGBA(image.Rect(0, 0, cropped.Bounds().Dx(), cropped.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), cropped, cropped.Bounds().Min, draw.Src)

	var spotlights []image.Rectangle
	for _, a := range items {
		if a.Tool != ToolSpotlight {
			continue
		}
		rx1, rx2 := float64(a.X)*scale, float64(a.X2)*scale
		if rx1 > rx2 {
			rx1, rx2 = rx2, rx1
		}
		ry1, ry2 := float64(a.Y)*scale, float64(a.Y2)*scale
		if ry1 > ry2 {
			ry1, ry2 = ry2, ry1
		}
		r := image.Rect(int(math.Round(rx1)), int(math.Round(ry1)), int(math.Round(rx2)), int(math.Round(ry2))).Intersect(out.Bounds())
		if r.Dx() >= 2 && r.Dy() >= 2 {
			spotlights = append(spotlights, r)
		}
	}
	if len(spotlights) > 0 {
		applySpotlightOverlay(out, spotlights, math.Max(1.2, 1.5*scale))
	}

	for _, a := range items {
		strokePx := math.Max(1, float64(a.Stroke)*scale)
		x1 := float64(a.X) * scale
		y1 := float64(a.Y) * scale
		x2 := float64(a.X2) * scale
		y2 := float64(a.Y2) * scale

		switch a.Tool {
		case ToolRect:
			drawStrokeRect(out, x1, y1, x2, y2, strokePx, a.Color)
		case ToolEllipse:
			drawStrokeEllipse(out, x1, y1, x2, y2, strokePx, a.Color)
		case ToolArrow:
			drawArrow(out, x1, y1, x2, y2, strokePx, a.Color)
		case ToolPen:
			drawFreehandPen(out, scale, a.Points, strokePx, a.Color)
		case ToolHighlighter:
			drawHighlighter(out, scale, a.Points, strokePx, a.Color)
		case ToolMosaic:
			str := a.Strength
			if str <= 0 {
				str = 2
			}
			if a.MosaicBlur {
				radius := int(math.Max(4, math.Round(float64(str)*5*scale)))
				applyGaussianBlur(out, x1, y1, x2, y2, radius)
			} else {
				blockSize := int(math.Max(6, math.Round(float64(4+str*3)*scale)))
				applyMosaic(out, x1, y1, x2, y2, blockSize)
			}
		case ToolStep:
			radius := math.Max(8, 11*scale)
			drawStepBadge(out, x1, y1, radius, a.Step, a.Color)
		case ToolText:
			drawTextTag(out, x1, y1, scale, a.Text, a.Color)
		}
	}
	return out
}

func drawStrokeRect(img *image.NRGBA, x1, y1, x2, y2, stroke float64, c color.NRGBA) {
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	t := int(math.Max(1, math.Round(stroke)))
	ix1, iy1 := int(math.Round(x1)), int(math.Round(y1))
	ix2, iy2 := int(math.Round(x2)), int(math.Round(y2))

	fillSolidRect(img, ix1, iy1, ix2, iy1+t, c)
	fillSolidRect(img, ix1, iy2-t, ix2, iy2, c)
	fillSolidRect(img, ix1, iy1, ix1+t, iy2, c)
	fillSolidRect(img, ix2-t, iy1, ix2, iy2, c)
}

func drawStrokeEllipse(img *image.NRGBA, x1, y1, x2, y2, stroke float64, c color.NRGBA) {
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	rx := (x2 - x1) * 0.5
	ry := (y2 - y1) * 0.5
	if rx < 1 || ry < 1 {
		return
	}
	cx := (x1 + x2) * 0.5
	cy := (y1 + y2) * 0.5
	halfStroke := math.Max(0.5, stroke*0.5)

	r := image.Rect(
		int(math.Floor(x1-halfStroke-2)),
		int(math.Floor(y1-halfStroke-2)),
		int(math.Ceil(x2+halfStroke+2)),
		int(math.Ceil(y2+halfStroke+2)),
	).Intersect(img.Bounds())

	for py := r.Min.Y; py < r.Max.Y; py++ {
		for px := r.Min.X; px < r.Max.X; px++ {
			dx := (float64(px) + 0.5 - cx) / rx
			dy := (float64(py) + 0.5 - cy) / ry
			norm := math.Hypot(dx, dy)
			if norm == 0 {
				continue
			}
			// 近似到椭圆边界的欧氏像素距离（梯度法）
			gx := dx / rx
			gy := dy / ry
			grad := math.Hypot(gx, gy)
			if grad == 0 {
				continue
			}
			dist := math.Abs(norm-1.0) / grad
			cov := math.Max(0, math.Min(1, halfStroke+0.6-dist))
			if cov > 0 {
				blendPixel(img, px, py, color.NRGBA{
					R: c.R, G: c.G, B: c.B,
					A: uint8(math.Round(float64(c.A) * cov)),
				})
			}
		}
	}
}

func drawFreehandPen(img *image.NRGBA, scale float64, pts []Point, stroke float64, c color.NRGBA) {
	if len(pts) == 0 {
		return
	}
	radius := math.Max(0.8, stroke*0.5)
	if len(pts) == 1 {
		fillCircleAA(img, float64(pts[0].X)*scale, float64(pts[0].Y)*scale, radius, c)
		return
	}
	for i := 1; i < len(pts); i++ {
		drawThickSegment(
			img,
			float64(pts[i-1].X)*scale, float64(pts[i-1].Y)*scale,
			float64(pts[i].X)*scale, float64(pts[i].Y)*scale,
			radius, c,
		)
	}
}

func drawArrow(img *image.NRGBA, x1, y1, x2, y2, stroke float64, c color.NRGBA) {
	dx, dy := x2-x1, y2-y1
	length := math.Hypot(dx, dy)
	if length < 1 {
		return
	}
	ux, uy := dx/length, dy/length
	headLen := math.Max(stroke*4.2, 12)
	if headLen > length*0.65 {
		headLen = length * 0.65
	}
	headHalfW := headLen * 0.48

	bx := x2 - ux*(headLen*0.75)
	by := y2 - uy*(headLen*0.75)
	drawThickSegment(img, x1, y1, bx, by, stroke*0.5, c)

	px, py := -uy, ux
	leftX := x2 - ux*headLen + px*headHalfW
	leftY := y2 - uy*headLen + py*headHalfW
	rightX := x2 - ux*headLen - px*headHalfW
	rightY := y2 - uy*headLen - py*headHalfW
	fillTriangle(img, x2, y2, leftX, leftY, rightX, rightY, c)
}

func applyMosaic(img *image.NRGBA, x1, y1, x2, y2 float64, block int) {
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	r := image.Rect(int(x1), int(y1), int(x2), int(y2)).Intersect(img.Bounds())
	if r.Empty() {
		return
	}
	for by := r.Min.Y; by < r.Max.Y; by += block {
		for bx := r.Min.X; bx < r.Max.X; bx += block {
			ex := min(bx+block, r.Max.X)
			ey := min(by+block, r.Max.Y)
			var sr, sg, sb, count uint64
			for y := by; y < ey; y++ {
				for x := bx; x < ex; x++ {
					p := img.NRGBAAt(x, y)
					sr += uint64(p.R)
					sg += uint64(p.G)
					sb += uint64(p.B)
					count++
				}
			}
			if count == 0 {
				continue
			}
			avg := color.NRGBA{
				R: uint8(sr / count),
				G: uint8(sg / count),
				B: uint8(sb / count),
				A: 255,
			}
			fillSolidRect(img, bx, by, ex, ey, avg)
		}
	}
}

func applySpotlightOverlay(img *image.NRGBA, spots []image.Rectangle, border float64) {
	b := img.Bounds()
	dim := color.NRGBA{R: 0, G: 0, B: 0, A: 132}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			pt := image.Pt(x, y)
			inside := false
			for _, sr := range spots {
				if pt.In(sr) {
					inside = true
					break
				}
			}
			if !inside {
				blendPixel(img, x, y, dim)
			}
		}
	}
	rim := color.NRGBA{R: 255, G: 255, B: 255, A: 215}
	for _, sr := range spots {
		drawStrokeRect(img, float64(sr.Min.X), float64(sr.Min.Y), float64(sr.Max.X), float64(sr.Max.Y), border, rim)
	}
}

func drawHighlighter(img *image.NRGBA, scale float64, pts []Point, stroke float64, c color.NRGBA) {
	if len(pts) == 0 {
		return
	}
	radius := math.Max(5.0, stroke*1.6)
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		px, py := float64(p.X)*scale, float64(p.Y)*scale
		if px < minX {
			minX = px
		}
		if px > maxX {
			maxX = px
		}
		if py < minY {
			minY = py
		}
		if py > maxY {
			maxY = py
		}
	}
	box := image.Rect(
		int(math.Floor(minX-radius-2)),
		int(math.Floor(minY-radius-2)),
		int(math.Ceil(maxX+radius+2)),
		int(math.Ceil(maxY+radius+2)),
	).Intersect(img.Bounds())
	if box.Empty() {
		return
	}

	cov := make([]uint8, box.Dx()*box.Dy())
	paintSeg := func(ax, ay, bx, by float64) {
		sb := image.Rect(
			int(math.Floor(math.Min(ax, bx)-radius-2)),
			int(math.Floor(math.Min(ay, by)-radius-2)),
			int(math.Ceil(math.Max(ax, bx)+radius+2)),
			int(math.Ceil(math.Max(ay, by)+radius+2)),
		).Intersect(box)
		dx, dy := bx-ax, by-ay
		l2 := dx*dx + dy*dy
		for y := sb.Min.Y; y < sb.Max.Y; y++ {
			for x := sb.Min.X; x < sb.Max.X; x++ {
				px, py := float64(x)+0.5, float64(y)+0.5
				var d float64
				if l2 == 0 {
					d = math.Hypot(px-ax, py-ay)
				} else {
					t := ((px-ax)*dx + (py-ay)*dy) / l2
					t = math.Max(0, math.Min(1, t))
					d = math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
				}
				alpha := math.Max(0, math.Min(1, radius+0.6-d))
				if alpha > 0 {
					v := uint8(math.Round(alpha * 255))
					idx := (y-box.Min.Y)*box.Dx() + (x - box.Min.X)
					if v > cov[idx] {
						cov[idx] = v
					}
				}
			}
		}
	}

	if len(pts) == 1 {
		paintSeg(float64(pts[0].X)*scale, float64(pts[0].Y)*scale, float64(pts[0].X)*scale, float64(pts[0].Y)*scale)
	} else {
		for i := 1; i < len(pts); i++ {
			paintSeg(float64(pts[i-1].X)*scale, float64(pts[i-1].Y)*scale, float64(pts[i].X)*scale, float64(pts[i].Y)*scale)
		}
	}

	const highlightAlpha = 96
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			m := cov[(y-box.Min.Y)*box.Dx()+(x-box.Min.X)]
			if m == 0 {
				continue
			}
			a := uint8((int(m) * highlightAlpha) / 255)
			if a > 0 {
				blendPixel(img, x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: a})
			}
		}
	}
}

func applyGaussianBlur(img *image.NRGBA, x1, y1, x2, y2 float64, radius int) {
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	r := image.Rect(int(x1), int(y1), int(x2), int(y2)).Intersect(img.Bounds())
	w, h := r.Dx(), r.Dy()
	if w < 2 || h < 2 || radius < 1 {
		return
	}
	if radius > 40 {
		radius = 40
	}
	boxR := max(1, (radius+1)/2)

	bufA := make([]uint8, w*h*3)
	bufB := make([]uint8, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(r.Min.X+x, r.Min.Y+y)
			off := (y*w + x) * 3
			bufA[off] = c.R
			bufA[off+1] = c.G
			bufA[off+2] = c.B
		}
	}

	win := 2*boxR + 1
	// 3 次可分离水平+垂直盒式模糊逼近高斯平滑
	for pass := 0; pass < 3; pass++ {
		for y := 0; y < h; y++ {
			rowOff := y * w * 3
			var sr, sg, sb int
			for k := -boxR; k <= boxR; k++ {
				cx := k
				if cx < 0 {
					cx = 0
				} else if cx >= w {
					cx = w - 1
				}
				p := rowOff + cx*3
				sr += int(bufA[p])
				sg += int(bufA[p+1])
				sb += int(bufA[p+2])
			}
			for x := 0; x < w; x++ {
				dst := rowOff + x*3
				bufB[dst] = uint8(sr / win)
				bufB[dst+1] = uint8(sg / win)
				bufB[dst+2] = uint8(sb / win)

				lx := x - boxR
				if lx < 0 {
					lx = 0
				}
				rx := x + boxR + 1
				if rx >= w {
					rx = w - 1
				}
				lp := rowOff + lx*3
				rp := rowOff + rx*3
				sr += int(bufA[rp]) - int(bufA[lp])
				sg += int(bufA[rp+1]) - int(bufA[lp+1])
				sb += int(bufA[rp+2]) - int(bufA[lp+2])
			}
		}

		for x := 0; x < w; x++ {
			var sr, sg, sb int
			for k := -boxR; k <= boxR; k++ {
				cy := k
				if cy < 0 {
					cy = 0
				} else if cy >= h {
					cy = h - 1
				}
				p := (cy*w + x) * 3
				sr += int(bufB[p])
				sg += int(bufB[p+1])
				sb += int(bufB[p+2])
			}
			for y := 0; y < h; y++ {
				dst := (y*w + x) * 3
				bufA[dst] = uint8(sr / win)
				bufA[dst+1] = uint8(sg / win)
				bufA[dst+2] = uint8(sb / win)

				ty := y - boxR
				if ty < 0 {
					ty = 0
				}
				by := y + boxR + 1
				if by >= h {
					by = h - 1
				}
				tp := (ty*w + x) * 3
				bp := (by*w + x) * 3
				sr += int(bufB[bp]) - int(bufB[tp])
				sg += int(bufB[bp+1]) - int(bufB[tp+1])
				sb += int(bufB[bp+2]) - int(bufB[tp+2])
			}
		}
	}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := (y*w + x) * 3
			img.SetNRGBA(r.Min.X+x, r.Min.Y+y, color.NRGBA{
				R: bufA[off],
				G: bufA[off+1],
				B: bufA[off+2],
				A: 255,
			})
		}
	}
}

func drawStepBadge(img *image.NRGBA, cx, cy, r float64, num int, bg color.NRGBA) {
	fillCircleAA(img, cx, cy, r+1.6, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	fillCircleAA(img, cx, cy, r, bg)

	label := strconv.Itoa(max(1, num))
	pixelScale := max(1, int(math.Round(r/6.5)))
	glyphW := 3 * pixelScale
	glyphH := 5 * pixelScale
	gap := pixelScale
	totalW := len(label)*glyphW + (len(label)-1)*gap
	startX := int(math.Round(cx)) - totalW/2
	startY := int(math.Round(cy)) - glyphH/2

	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	for i, ch := range label {
		drawTinyDigit(img, startX+i*(glyphW+gap), startY, pixelScale, ch, white)
	}
}

func drawTextTag(img *image.NRGBA, x, y, scale float64, text string, accent color.NRGBA) {
	if text == "" {
		return
	}
	fontPx := math.Max(11, 13*scale)
	textW, textH := measureUnicodeText(fontPx, text)
	padX := int(math.Round(7 * scale))
	padY := int(math.Round(4 * scale))
	boxW := textW + padX*2
	boxH := textH + padY*2

	ix, iy := int(math.Round(x)), int(math.Round(y))
	fillSolidRect(img, ix, iy, ix+boxW, iy+boxH, color.NRGBA{R: 24, G: 24, B: 27, A: 235})
	drawStrokeRect(img, float64(ix), float64(iy), float64(ix+boxW), float64(iy+boxH), math.Max(1, scale), accent)
	drawUnicodeText(img, ix+padX, iy+padY, fontPx, text, accent)
}

func fillSolidRect(img *image.NRGBA, x1, y1, x2, y2 int, c color.NRGBA) {
	r := image.Rect(x1, y1, x2, y2).Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			blendPixel(img, x, y, c)
		}
	}
}

func drawThickSegment(img *image.NRGBA, x1, y1, x2, y2, radius float64, c color.NRGBA) {
	minX := int(math.Floor(math.Min(x1, x2) - radius - 2))
	maxX := int(math.Ceil(math.Max(x1, x2) + radius + 2))
	minY := int(math.Floor(math.Min(y1, y2) - radius - 2))
	maxY := int(math.Ceil(math.Max(y1, y2) + radius + 2))

	r := image.Rect(minX, minY, maxX, maxY).Intersect(img.Bounds())
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy

	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			var d float64
			if l2 == 0 {
				d = math.Hypot(px-x1, py-y1)
			} else {
				t := ((px-x1)*dx + (py-y1)*dy) / l2
				t = math.Max(0, math.Min(1, t))
				d = math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
			}
			cov := math.Max(0, math.Min(1, radius+0.6-d))
			if cov > 0 {
				blendPixel(img, x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: uint8(math.Round(float64(c.A) * cov))})
			}
		}
	}
}

func fillCircleAA(img *image.NRGBA, cx, cy, radius float64, c color.NRGBA) {
	r := image.Rect(
		int(math.Floor(cx-radius-2)),
		int(math.Floor(cy-radius-2)),
		int(math.Ceil(cx+radius+2)),
		int(math.Ceil(cy+radius+2)),
	).Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			cov := math.Max(0, math.Min(1, radius+0.6-d))
			if cov > 0 {
				blendPixel(img, x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: uint8(math.Round(float64(c.A) * cov))})
			}
		}
	}
}

func fillTriangle(img *image.NRGBA, x1, y1, x2, y2, x3, y3 float64, c color.NRGBA) {
	minX := int(math.Floor(math.Min(x1, math.Min(x2, x3))))
	maxX := int(math.Ceil(math.Max(x1, math.Max(x2, x3))))
	minY := int(math.Floor(math.Min(y1, math.Min(y2, y3))))
	maxY := int(math.Ceil(math.Max(y1, math.Max(y2, y3))))

	r := image.Rect(minX, minY, maxX+1, maxY+1).Intersect(img.Bounds())
	edge := func(ax, ay, bx, by, px, py float64) float64 {
		return (px-ax)*(by-ay) - (py-ay)*(bx-ax)
	}
	area := edge(x1, y1, x2, y2, x3, y3)
	if area == 0 {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			w1 := edge(x2, y2, x3, y3, px, py)
			w2 := edge(x3, y3, x1, y1, px, py)
			w3 := edge(x1, y1, x2, y2, px, py)
			if (area > 0 && w1 >= 0 && w2 >= 0 && w3 >= 0) ||
				(area < 0 && w1 <= 0 && w2 <= 0 && w3 <= 0) {
				blendPixel(img, x, y, c)
			}
		}
	}
}

func blendPixel(img *image.NRGBA, x, y int, src color.NRGBA) {
	if src.A == 0 {
		return
	}
	if src.A == 255 {
		img.SetNRGBA(x, y, src)
		return
	}
	dst := img.NRGBAAt(x, y)
	sa := float64(src.A) / 255.0
	da := 1.0 - sa
	img.SetNRGBA(x, y, color.NRGBA{
		R: uint8(math.Round(float64(src.R)*sa + float64(dst.R)*da)),
		G: uint8(math.Round(float64(src.G)*sa + float64(dst.G)*da)),
		B: uint8(math.Round(float64(src.B)*sa + float64(dst.B)*da)),
		A: 255,
	})
}

var tinyDigits = map[rune][5]string{
	'0': {"111", "101", "101", "101", "111"},
	'1': {"010", "110", "010", "010", "111"},
	'2': {"111", "001", "111", "100", "111"},
	'3': {"111", "001", "111", "001", "111"},
	'4': {"101", "101", "111", "001", "001"},
	'5': {"111", "100", "111", "001", "111"},
	'6': {"111", "100", "111", "101", "111"},
	'7': {"111", "001", "001", "001", "001"},
	'8': {"111", "101", "111", "101", "111"},
	'9': {"111", "101", "111", "001", "111"},
}

func drawTinyDigit(img *image.NRGBA, x, y, scale int, ch rune, c color.NRGBA) {
	rows, ok := tinyDigits[ch]
	if !ok {
		return
	}
	for ry, row := range rows {
		for rx, bit := range row {
			if bit == '1' {
				fillSolidRect(img, x+rx*scale, y+ry*scale, x+(rx+1)*scale, y+(ry+1)*scale, c)
			}
		}
	}
}
