package stitch

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"sort"
)

// StitchStatus 描述单帧追加的匹配结果，供滚动 UI 反馈状态与失配引导。
type StitchStatus int

const (
	StitchOK StitchStatus = iota
	StitchUnchanged
	StitchReverse
	StitchLost
	StitchAmbiguous
)

const (
	motionDuplicateThreshold = 0.15
	defaultMaxPixels         = int64(32_000_000)
	defaultMaxHeight         = 36000
)

// OverlapOptions 控制相邻两帧垂直重叠区域的检索精度与容错阈值。
type OverlapOptions struct {
	MinOverlapPx  int
	MaxOverlapPct float64
	MaxMAD        float64
}

func (o OverlapOptions) withDefaults() OverlapOptions {
	if o.MinOverlapPx <= 0 {
		o.MinOverlapPx = 24
	}
	if o.MaxOverlapPct <= 0 || o.MaxOverlapPct > 0.96 {
		o.MaxOverlapPct = 0.92
	}
	if o.MaxMAD <= 0 {
		o.MaxMAD = 8.0
	}
	return o
}

// MotionDifference 计算两帧间的抗动画分块灰度差异；若变化仅局限于小块行带（如闪烁光标、局部 GIF），自动剔除最活跃 1/4 区块避免误触发。
func MotionDifference(a, b *image.NRGBA) float64 {
	if a == nil || b == nil || a.Bounds().Dx() != b.Bounds().Dx() || a.Bounds().Dy() != b.Bounds().Dy() {
		return math.Inf(1)
	}
	ab, bb := a.Bounds(), b.Bounds()
	w, h := ab.Dx(), ab.Dy()
	if w <= 0 || h <= 0 {
		return math.Inf(1)
	}

	const cols, rows = 8, 12
	var sums, counts [cols * rows]int
	total, count := 0, 0
	stepY := max(1, h/120)
	stepX := max(1, w/160)

	for y := 0; y < h; y += stepY {
		rowIdx := (y * rows) / h
		rowOffA := (ab.Min.Y + y - a.Rect.Min.Y) * a.Stride
		rowOffB := (bb.Min.Y + y - b.Rect.Min.Y) * b.Stride
		for x := 0; x < w; x += stepX {
			pA := rowOffA + (ab.Min.X+x-a.Rect.Min.X)*4
			pB := rowOffB + (bb.Min.X+x-b.Rect.Min.X)*4
			gA := (77*int(a.Pix[pA]) + 150*int(a.Pix[pA+1]) + 29*int(a.Pix[pA+2])) >> 8
			gB := (77*int(b.Pix[pB]) + 150*int(b.Pix[pB+1]) + 29*int(b.Pix[pB+2])) >> 8
			d := absInt(gA - gB)
			idx := rowIdx*cols + (x*cols)/w
			sums[idx] += d
			counts[idx]++
			total += d
			count++
		}
	}

	var values [cols * rows]float64
	first, last := rows, -1
	peak := 0.0
	for i := range values {
		values[i] = float64(sums[i]) / float64(max(1, counts[i]))
		if values[i] > peak {
			peak = values[i]
		}
		if values[i] > 4 {
			r := i / cols
			if r < first {
				first = r
			}
			if r > last {
				last = r
			}
		}
	}
	if peak < 24 || last < 0 || last-first+1 > rows/3+1 {
		return float64(total) / float64(max(1, count))
	}
	sort.Float64s(values[:])
	keep := (len(values) * 3) / 4
	sum := 0.0
	for _, v := range values[:keep] {
		sum += v
	}
	return sum / float64(keep)
}

// FramesNearlyIdentical 判断两帧在有效内容区是否几乎完全一致（忽略局部动画/光标闪烁）。
func FramesNearlyIdentical(a, b *image.NRGBA) bool {
	return MotionDifference(a, b) < motionDuplicateThreshold
}

// FindVerticalOverlap 检索 top 底部与 bottom 顶部的最大垂直重叠像素高度及匹配置信度（0~1）。
func FindVerticalOverlap(top, bottom *image.NRGBA, opts OverlapOptions) (int, float64) {
	opts = opts.withDefaults()
	if top == nil || bottom == nil {
		return 0, 0
	}
	tb, bb := top.Bounds(), bottom.Bounds()
	w := min(tb.Dx(), bb.Dx())
	if w < 16 || tb.Dy() != bb.Dy() || tb.Dy() < 48 {
		return 0, 0
	}

	a := sampleFeatures(normalizeNRGBA(top))
	b := sampleFeatures(normalizeNRGBA(bottom))
	cols := movingColumns(a, b)
	if len(cols) < 4 {
		return 0, 0
	}
	hdr, ftr := stationaryEdges(a, b)
	res := matchFeatures(a, b, cols, hdr, ftr, opts)
	if !res.valid || res.ambiguous {
		return 0, 0
	}
	avail := tb.Dy() - hdr - ftr
	if avail <= res.shift {
		avail = tb.Dy()
	}
	ov := avail - res.shift
	if ov < opts.MinOverlapPx {
		return 0, 0
	}
	conf := 1.0 - res.score/max(8.0, opts.MaxMAD*1.5)
	if conf < 0 {
		conf = 0
	} else if conf > 1 {
		conf = 1
	}
	return ov, conf
}

type features struct {
	rows         []uint8
	r, g, b      []uint8
	ink          []bool
	n, h         int
}

func sampleFeatures(img *image.NRGBA) features {
	bd := img.Bounds()
	w, h := bd.Dx(), bd.Dy()
	left := max(1, w/100)
	right := w - max(10, w/40)
	if right <= left {
		left = 0
		right = w
	}
	n := min(192, right-left)
	if n < 1 {
		n = 1
	}
	f := features{
		rows: make([]uint8, n*h),
		r:    make([]uint8, n*h),
		g:    make([]uint8, n*h),
		b:    make([]uint8, n*h),
		ink:  make([]bool, n*h),
		n:    n,
		h:    h,
	}
	span := max(1, right-left-1)
	denom := max(1, n-1)
	for y := 0; y < h; y++ {
		rowOff := (bd.Min.Y + y - img.Rect.Min.Y) * img.Stride
		dstOff := y * n
		for i := 0; i < n; i++ {
			x := left + (i*span)/denom
			p := rowOff + (bd.Min.X+x-img.Rect.Min.X)*4
			cr, cg, cb := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			f.r[dstOff+i] = cr
			f.g[dstOff+i] = cg
			f.b[dstOff+i] = cb
			f.rows[dstOff+i] = uint8((77*int(cr) + 150*int(cg) + 29*int(cb)) >> 8)
		}
	}
	for y := 0; y < h; y++ {
		y0 := max(0, y-12) * n
		y1 := max(0, y-6) * n
		y2 := min(h-1, y+6) * n
		y3 := min(h-1, y+12) * n
		cur := y * n
		for x := 0; x < n; x++ {
			v0 := int(f.rows[y0+x])
			v1 := int(f.rows[y1+x])
			v2 := int(f.rows[y2+x])
			v3 := int(f.rows[y3+x])
			// 4 值求中位平均（无需分配切片）
			if v0 > v1 {
				v0, v1 = v1, v0
			}
			if v2 > v3 {
				v2, v3 = v3, v2
			}
			midLo := max(v0, v2)
			midHi := min(v1, v3)
			bg := (midLo + midHi) / 2
			f.ink[cur+x] = absInt(int(f.rows[cur+x])-bg) >= 10
		}
	}
	return f
}

func movingColumns(a, b features) []int {
	var cols []int
	minChanged := max(2, a.h/60)
	for x := 0; x < a.n; x++ {
		changed := 0
		for y := 0; y < a.h; y += 2 {
			if absInt(int(a.rows[y*a.n+x])-int(b.rows[y*b.n+x])) > 8 {
				changed++
			}
		}
		if changed >= minChanged {
			cols = append(cols, x)
		}
	}
	return cols
}

func rowError(a, b features, ay, by int, cols []int) float64 {
	sum, count := 0, 0
	rowA := ay * a.n
	rowB := by * b.n
	for _, x := range cols {
		if !a.ink[rowA+x] && !b.ink[rowB+x] {
			continue
		}
		dr := absInt(int(a.r[rowA+x]) - int(b.r[rowB+x]))
		dg := absInt(int(a.g[rowA+x]) - int(b.g[rowB+x]))
		db := absInt(int(a.b[rowA+x]) - int(b.b[rowB+x]))
		sum += (dr + dg + db) / 3
		count++
	}
	return float64(sum) / float64(max(1, count))
}

func stationaryEdges(a, b features) (int, int) {
	cols := make([]int, a.n)
	for i := range cols {
		cols[i] = i
	}
	top, bottom := 0, 0
	maxEdge := a.h / 4
	for top < maxEdge && rowError(a, b, top, top, cols) < 1.5 {
		top++
	}
	for bottom < maxEdge && rowError(a, b, a.h-bottom-1, a.h-bottom-1, cols) < 1.5 {
		bottom++
	}
	return top, bottom
}

type alignment struct {
	shift            int
	score            float64
	valid, ambiguous bool
}

func matchFeatures(a, b features, cols []int, top, bottom int, opts OverlapOptions) alignment {
	opts = opts.withDefaults()
	start := max(top, a.h/10)
	end := a.h - max(bottom, a.h/12)
	if end-start < 24 {
		start = top
		end = a.h - bottom
	}
	minOverlap := max(opts.MinOverlapPx, a.h/6)
	if minOverlap >= end-start {
		minOverlap = max(12, (end-start)/4)
	}

	var rows []int
	for y := start; y < end; y += 2 {
		lo, hi := 255, 0
		rowB := y * b.n
		for _, x := range cols {
			v := int(b.rows[rowB+x])
			if v < lo {
				lo = v
			}
			if v > hi {
				hi = v
			}
		}
		if hi-lo >= 18 {
			rows = append(rows, y)
		}
	}
	if len(rows) < 6 {
		return alignment{}
	}

	var scratch [28]float64
	score := func(d int) float64 {
		count := sort.SearchInts(rows, end-d)
		if count < 6 {
			return math.Inf(1)
		}
		n := min(28, count)
		values := scratch[:n]
		for i := 0; i < n; i++ {
			y := rows[(i*(count-1))/max(1, n-1)]
			values[i] = rowError(a, b, y+d, y, cols)
		}
		sort.Float64s(values)
		keep := max(6, n-n/6)
		sum := 0.0
		for _, v := range values[:keep] {
			sum += v
		}
		return sum / float64(keep)
	}

	maxShift := end - start - minOverlap
	if maxShift < 1 {
		return alignment{}
	}

	best := alignment{score: math.Inf(1)}
	coarse := make([]alignment, 0, maxShift)
	for d := 1; d <= maxShift; d++ {
		v := score(d)
		coarse = append(coarse, alignment{shift: d, score: v})
		if v < best.score {
			best.shift, best.score = d, v
		}
	}

	sort.Slice(coarse, func(i, j int) bool { return coarse[i].score < coarse[j].score })
	for _, cand := range coarse[:min(5, len(coarse))] {
		for d := max(1, cand.shift-2); d <= min(maxShift, cand.shift+2); d++ {
			if v := score(d); v < best.score {
				best.shift, best.score = d, v
			}
		}
	}

	if best.score > opts.MaxMAD {
		return alignment{}
	}
	second := math.Inf(1)
	for _, cand := range coarse {
		if absInt(cand.shift-best.shift) > 3 && cand.score < second {
			second = cand.score
		}
	}
	best.valid = true
	best.ambiguous = second-best.score < math.Max(0.65, best.score*0.25)
	return best
}

func channelDiff(a, b color.NRGBA) int {
	dr := absInt(int(a.R) - int(b.R))
	dg := absInt(int(a.G) - int(b.G))
	db := absInt(int(a.B) - int(b.B))
	return max(dr, max(dg, db))
}

func stationarySides(a, b *image.NRGBA, top, bottom, delta int, scrollbar image.Rectangle) (int, int) {
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	y0, y1 := top, h-bottom
	activeH := y1 - y0
	if activeH <= 0 {
		return 0, 0
	}
	maxChanged := max(2, activeH/4)
	stationary := func(x int) bool {
		if !scrollbar.Empty() && x >= scrollbar.Min.X && x < scrollbar.Max.X {
			return true
		}
		changed, scrolledInk := 0, 0
		for y := y0; y < y1; y++ {
			ca := a.NRGBAAt(x, y)
			cb := b.NRGBAAt(x, y)
			if channelDiff(ca, cb) <= 8 {
				continue
			}
			changed++
			if changed >= maxChanged {
				return false
			}
			if delta > 0 && y+delta < y1 {
				shifted := a.NRGBAAt(x, y+delta)
				shiftedNow := b.NRGBAAt(x, y+delta)
				if channelDiff(shifted, cb) <= 10 && channelDiff(shifted, shiftedNow) > 8 {
					up := b.NRGBAAt(x, max(y0, y-2))
					down := b.NRGBAAt(x, min(y1-1, y+2))
					if channelDiff(cb, up) > 8 || channelDiff(cb, down) > 8 {
						scrolledInk++
						if scrolledInk >= 3 {
							return false
						}
					}
				}
			}
		}
		return true
	}

	left, right := 0, 0
	for left < w/2 && stationary(left) {
		left++
	}
	for right < w/2 && stationary(w-right-1) {
		right++
	}
	minimum := max(24, min(48, w/30))
	if left < minimum {
		left = 0
	}
	if right < minimum {
		right = 0
	}
	return left, right
}

func detectScrollbarStrip(frame *image.NRGBA) image.Rectangle {
	b := frame.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 80 || h < 120 {
		return image.Rectangle{}
	}
	type column struct{ x, top, length int }
	var columns []column
	for x := max(2, w-56); x < w; x++ {
		start, run, bestTop, best, light, dark := 0, 0, 0, 0, 0, 0
		for y := 0; y < h; y++ {
			c := frame.NRGBAAt(x, y)
			neutral := absInt(int(c.R)-int(c.G)) <= 6 && absInt(int(c.R)-int(c.B)) <= 6
			if neutral && c.R >= 230 {
				light++
			} else if neutral && c.R <= 52 {
				dark++
			}
			if neutral && c.R >= 70 && c.R <= 210 {
				if run == 0 {
					start = y
				}
				run++
				if run > best {
					bestTop, best = start, run
				}
			} else {
				run = 0
			}
		}
		track := max(light, dark)
		if track >= h/4 && best >= max(28, h/20) && best < (h*3)/4 {
			columns = append(columns, column{x: x, top: bestTop, length: best})
		}
	}
	for i := 0; i < len(columns); {
		j := i + 1
		for j < len(columns) &&
			columns[j].x == columns[j-1].x+1 &&
			absInt(columns[j].top-columns[i].top) <= 3 &&
			absInt(columns[j].length-columns[i].length) <= 6 {
			j++
		}
		if j-i >= 3 && j-i <= 16 {
			return image.Rect(max(2, columns[i].x-2), 0, min(w, columns[j-1].x+3), h)
		}
		i = j
	}
	return image.Rectangle{}
}

func sidebarBackground(frame *image.NRGBA, left, right int) color.NRGBA {
	if frame == nil || right <= left {
		return color.NRGBA{}
	}
	b := frame.Bounds()
	counts := make(map[color.NRGBA]int)
	var best color.NRGBA
	most := 0
	stepY := max(1, b.Dy()/128)
	stepX := max(1, (right-left)/64)
	for y := 0; y < b.Dy(); y += stepY {
		for x := left; x < right; x += stepX {
			c := frame.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			counts[c]++
			if counts[c] > most {
				best, most = c, counts[c]
			}
		}
	}
	return best
}

func sidebarRightBackground(frame *image.NRGBA, right int) color.NRGBA {
	if frame == nil || right <= 0 {
		return color.NRGBA{}
	}
	w := frame.Bounds().Dx()
	return sidebarBackground(frame, w-right, w)
}

func packSidebarPixels(frame *image.NRGBA, left, right int) *image.NRGBA {
	if frame == nil || left+right == 0 {
		return nil
	}
	b := frame.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, left+right, b.Dy()))
	if left > 0 {
		draw.Draw(out, image.Rect(0, 0, left, b.Dy()), frame, b.Min, draw.Src)
	}
	if right > 0 {
		draw.Draw(out, image.Rect(left, 0, left+right, b.Dy()), frame, image.Pt(b.Max.X-right, b.Min.Y), draw.Src)
	}
	return out
}

type stitchUndo struct {
	chunks              []*image.NRGBA
	previous            *image.NRGBA
	top, bottom         int
	width, height       int
	left, right         int
	prevLeft, prevRight int
	sidebarFill         [2]color.NRGBA
	sidebarFrame        *image.NRGBA
	frameCount          int
}

// ScrollStitcher 维护滚动长截图过程中增量采集帧的无缝切片拼接、边栏去重、滚动条消除与单步撤回状态。
type ScrollStitcher struct {
	autoDedupe          bool
	chunks              []*image.NRGBA
	previous            *image.NRGBA
	top, bottom         int
	width, height       int
	frameCount          int
	last                *stitchUndo
	scrollbar           image.Rectangle
	sidebarFrame        *image.NRGBA
	left, right         int
	prevLeft, prevRight int
	sidebarFill         [2]color.NRGBA
	maxPixels           int64
	maxHeight           int
}

// NewScrollStitcher 创建一个滚动长截图拼接器。
func NewScrollStitcher(autoDedupe bool) *ScrollStitcher {
	return &ScrollStitcher{
		autoDedupe: autoDedupe,
		maxPixels:  defaultMaxPixels,
		maxHeight:  defaultMaxHeight,
	}
}

// CanUndo 返回当前是否可撤回最近一次已拼接的滚动片段。
func (s *ScrollStitcher) CanUndo() bool {
	return s.last != nil
}

// Undo 撤回最近一次拼接并将状态精确回退到上一步。
func (s *ScrollStitcher) Undo() bool {
	if s.last == nil {
		return false
	}
	u := s.last
	s.chunks = u.chunks
	s.previous = u.previous
	s.top, s.bottom = u.top, u.bottom
	s.width, s.height = u.width, u.height
	s.left, s.right = u.left, u.right
	s.prevLeft, s.prevRight = u.prevLeft, u.prevRight
	s.sidebarFill = u.sidebarFill
	s.sidebarFrame = u.sidebarFrame
	s.frameCount = u.frameCount
	s.last = nil
	return true
}

func (s *ScrollStitcher) saveUndo() {
	s.last = &stitchUndo{
		chunks:       append([]*image.NRGBA(nil), s.chunks...),
		previous:     s.previous,
		top:          s.top,
		bottom:       s.bottom,
		width:        s.width,
		height:       s.height,
		left:         s.left,
		right:        s.right,
		prevLeft:     s.prevLeft,
		prevRight:    s.prevRight,
		sidebarFill:  s.sidebarFill,
		sidebarFrame: s.sidebarFrame,
		frameCount:   s.frameCount,
	}
}

func (s *ScrollStitcher) fits(w, h int) bool {
	return w > 0 && h > 0 && h <= s.maxHeight && int64(w)*int64(h) <= s.maxPixels
}

func (s *ScrollStitcher) prefixChunks(height int) []*image.NRGBA {
	chunks := make([]*image.NRGBA, 0, len(s.chunks)+1)
	for _, c := range s.chunks {
		if height <= 0 {
			break
		}
		ch := c.Bounds().Dy()
		if height >= ch {
			chunks = append(chunks, c)
			height -= ch
		} else {
			cb := c.Bounds()
			chunks = append(chunks, cropRect(c, image.Rect(cb.Min.X, cb.Min.Y, cb.Max.X, cb.Min.Y+height)))
			break
		}
	}
	return chunks
}

// Append 尝试追加一帧图像，返回新增像素高度以及是否与上一帧几乎完全一致。
func (s *ScrollStitcher) Append(frame *image.NRGBA) (addedPx int, unchanged bool) {
	added, status, _ := s.AppendDetailed(frame)
	return added, status == StitchUnchanged
}

// AppendDetailed 尝试追加一帧图像并返回精确匹配状态（StitchOK / StitchUnchanged / StitchReverse / StitchLost / StitchAmbiguous）。
func (s *ScrollStitcher) AppendDetailed(frame *image.NRGBA) (addedPx int, status StitchStatus, conf float64) {
	if frame == nil || frame.Bounds().Empty() {
		return 0, StitchLost, 0
	}
	norm := normalizeNRGBA(frame)
	w, h := norm.Bounds().Dx(), norm.Bounds().Dy()
	if w < 16 || h < 48 {
		return 0, StitchLost, 0
	}

	if s.previous == nil {
		if !s.fits(w, h) {
			return 0, StitchLost, 0
		}
		first := cropRect(norm, norm.Bounds())
		s.width, s.height = w, h
		s.previous = first
		s.chunks = []*image.NRGBA{first}
		s.scrollbar = detectScrollbarStrip(first)
		s.frameCount = 1
		return h, StitchOK, 1
	}

	if w != s.width || h != s.previous.Bounds().Dy() {
		return 0, StitchLost, 0
	}

	if !s.autoDedupe {
		if !s.fits(w, s.height+h) {
			return 0, StitchLost, 0
		}
		s.saveUndo()
		piece := cropRect(norm, norm.Bounds())
		s.chunks = append(s.chunks, piece)
		s.previous = cropRect(norm, norm.Bounds())
		s.height += h
		s.frameCount++
		return h, StitchOK, 1
	}

	if MotionDifference(s.previous, norm) < motionDuplicateThreshold {
		return 0, StitchUnchanged, 1
	}

	a, b := sampleFeatures(s.previous), sampleFeatures(norm)
	cols := movingColumns(a, b)
	if len(cols) < 4 {
		return 0, StitchUnchanged, 1
	}

	top, bottom := s.top, s.bottom
	if len(s.chunks) == 1 && s.last == nil {
		top, bottom = stationaryEdges(a, b)
	}

	forward := matchFeatures(a, b, cols, top, bottom, OverlapOptions{})
	reverse := matchFeatures(b, a, cols, top, bottom, OverlapOptions{})
	if reverse.valid && !reverse.ambiguous && (!forward.valid || reverse.score+1 < forward.score) {
		return 0, StitchReverse, 0
	}
	if !forward.valid {
		return 0, StitchLost, 0
	}
	if forward.ambiguous {
		return 0, StitchAmbiguous, 0
	}

	delta := forward.shift
	left, right := stationarySides(s.previous, norm, top, bottom, delta, s.scrollbar)
	if !s.fits(w, s.height+delta) {
		return 0, StitchLost, 0
	}

	s.saveUndo()

	seam := (max(top, h/10) + h - max(bottom, h/12) - delta) / 2
	seam = clampInt(seam, 0, h-1)
	cut := clampInt(s.height-h+seam+delta, 0, s.height)

	topLeft, topRight := left, right
	if s.height == h {
		s.sidebarFrame = packSidebarPixels(s.previous, left, right)
	} else if cut < h {
		topLeft, topRight = min(left, s.left), min(right, s.right)
	} else {
		topLeft, topRight = s.left, s.right
	}

	s.chunks = s.prefixChunks(cut)
	s.top, s.bottom = top, bottom
	if topLeft != s.left || topRight != s.right {
		s.sidebarFill = [2]color.NRGBA{
			sidebarBackground(s.sidebarFrame, 0, topLeft),
			sidebarRightBackground(s.sidebarFrame, topRight),
		}
	}
	s.left, s.right = topLeft, topRight
	prevLeft, prevRight := s.prevLeft, s.prevRight
	s.prevLeft, s.prevRight = left, right
	s.previous = cropRect(norm, norm.Bounds())

	chunk := cropRect(s.previous, image.Rect(0, seam, w, h))
	confirmedLeft := s.left
	if confirmedLeft == 0 && prevLeft > 0 && prevLeft <= w/3 && left <= w/3 {
		confirmedLeft = prevLeft
	}
	confirmedRight := s.right
	if confirmedRight == 0 && prevRight > 0 && prevRight <= w/3 && right <= w/3 {
		confirmedRight = prevRight
	}
	eraseLeft, eraseRight := min(left, confirmedLeft), min(right, confirmedRight)
	if eraseLeft > 0 {
		fill := s.sidebarFill[0]
		if s.left == 0 {
			fill = sidebarBackground(s.previous, 0, eraseLeft)
		}
		draw.Draw(chunk, image.Rect(0, 0, eraseLeft, chunk.Bounds().Dy()), image.NewUniform(fill), image.Point{}, draw.Src)
	}
	if eraseRight > 0 {
		fill := s.sidebarFill[1]
		if s.right == 0 {
			fill = sidebarBackground(s.previous, w-eraseRight, w)
		}
		draw.Draw(chunk, image.Rect(w-eraseRight, 0, w, chunk.Bounds().Dy()), image.NewUniform(fill), image.Point{}, draw.Src)
	}

	s.chunks = append(s.chunks, chunk)
	s.height = cut + chunk.Bounds().Dy()
	s.frameCount++

	matchConf := 1.0 - forward.score/12.0
	if matchConf < 0 {
		matchConf = 0
	} else if matchConf > 1 {
		matchConf = 1
	}
	return delta, StitchOK, matchConf
}

// FrameCount 返回成功参与拼接的有效帧数。
func (s *ScrollStitcher) FrameCount() int {
	return s.frameCount
}

// Size 返回当前已拼接长图的像素宽高。
func (s *ScrollStitcher) Size() (int, int) {
	return s.width, s.height
}

// Result 合成并返回完整的长截图副本（含首屏侧边栏固定贴合与滚动条擦除）。
func (s *ScrollStitcher) Result() *image.NRGBA {
	w, h := s.Size()
	if w <= 0 || h <= 0 {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	y := 0
	for _, c := range s.chunks {
		ch := c.Bounds().Dy()
		draw.Draw(out, image.Rect(0, y, w, y+ch), c, c.Bounds().Min, draw.Src)
		y += ch
	}
	if f := s.sidebarFrame; f != nil {
		if s.left > 0 {
			r := image.Rect(0, 0, s.left, min(h, f.Bounds().Dy()))
			if !r.Empty() {
				draw.Draw(out, r, f, f.Bounds().Min, draw.Src)
			}
		}
		if s.right > 0 {
			r := image.Rect(w-s.right, 0, w, min(h, f.Bounds().Dy()))
			if !r.Empty() {
				srcX := f.Bounds().Min.X + f.Bounds().Dx() - s.right
				draw.Draw(out, r, f, image.Pt(srcX, f.Bounds().Min.Y), draw.Src)
			}
		}
	}
	if !s.scrollbar.Empty() {
		srcX := max(0, s.scrollbar.Min.X-2)
		for py := 0; py < h; py++ {
			bg := out.NRGBAAt(srcX, py)
			for px := s.scrollbar.Min.X; px < s.scrollbar.Max.X && px < w; px++ {
				out.SetNRGBA(px, py, bg)
			}
		}
	}
	return out
}

// Preview 零全图拷贝直接按切片采样生成侧边实时缩略图；当长图超出 maxH 比例时优先展示最底部拼接推进区域。
func (s *ScrollStitcher) Preview(dstW, maxDstH int) *image.NRGBA {
	if s.width <= 0 || s.height <= 0 || dstW <= 0 || maxDstH <= 0 || len(s.chunks) == 0 {
		return nil
	}
	totalDstH := max(1, (s.height*dstW)/s.width)
	yStartDst := 0
	outH := totalDstH
	if outH > maxDstH {
		yStartDst = totalDstH - maxDstH
		outH = maxDstH
	}

	ends := make([]int, len(s.chunks))
	acc := 0
	for i, c := range s.chunks {
		acc += c.Bounds().Dy()
		ends[i] = acc
	}

	sampleAt := func(x, y int) color.NRGBA {
		if !s.scrollbar.Empty() && x >= s.scrollbar.Min.X && x < s.scrollbar.Max.X {
			x = max(0, s.scrollbar.Min.X-2)
		}
		if f := s.sidebarFrame; f != nil && y < f.Bounds().Dy() {
			if s.left > 0 && x < s.left {
				return f.NRGBAAt(f.Bounds().Min.X+x, f.Bounds().Min.Y+y)
			}
			if s.right > 0 && x >= s.width-s.right {
				fx := f.Bounds().Dx() - s.right + (x - (s.width - s.right))
				return f.NRGBAAt(f.Bounds().Min.X+fx, f.Bounds().Min.Y+y)
			}
		}
		i := sort.SearchInts(ends, y+1)
		if i >= len(s.chunks) {
			return color.NRGBA{A: 255}
		}
		start := 0
		if i > 0 {
			start = ends[i-1]
		}
		c := s.chunks[i]
		return c.NRGBAAt(c.Bounds().Min.X+x, c.Bounds().Min.Y+y-start)
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dstW, outH))
	for dy := 0; dy < outH; dy++ {
		sy := ((yStartDst + dy) * s.height) / totalDstH
		if sy >= s.height {
			sy = s.height - 1
		}
		for dx := 0; dx < dstW; dx++ {
			sx := (dx * s.width) / dstW
			if sx >= s.width {
				sx = s.width - 1
			}
			c := sampleAt(sx, sy)
			c.A = 255
			dst.SetNRGBA(dx, dy, c)
		}
	}
	return dst
}

func cropRect(src *image.NRGBA, r image.Rectangle) *image.NRGBA {
	r = r.Intersect(src.Bounds())
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), src, r.Min, draw.Src)
	return dst
}

func normalizeNRGBA(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	if b.Min.X == 0 && b.Min.Y == 0 {
		return src
	}
	return cropRect(src, b)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
