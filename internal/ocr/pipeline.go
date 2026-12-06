package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TextLine 表示识别出的一行文字及在输入图像上的像素外接框。
type TextLine struct {
	Text       string
	Confidence float32
	Box        image.Rectangle
}

// Result 保存一次 OCR 推理的结构化行结果与按阅读顺序拼接的纯文本。
type Result struct {
	Lines    []TextLine
	FullText string
	Elapsed  time.Duration
}

// Options 配置本地 ONNX Runtime 与模型缓存路径及线程数。
type Options struct {
	Dir     string
	Threads int
}

// Engine 管理 PP-OCRv6 (det + rec) 的懒加载会话与线程安全推理。
type Engine struct {
	opts Options

	mu     sync.Mutex
	rt     *ortRuntime
	det    *ortSession
	rec    *ortSession
	dict   []string
	loaded bool
}

// NewEngine 创建一个无 CGO、按需加载模型与动态库的 PP-OCRv6 引擎实例。
func NewEngine(opts Options) *Engine {
	if opts.Threads <= 0 {
		n := runtime.NumCPU() / 2
		if n < 2 {
			n = 2
		}
		if n > 8 {
			n = 8
		}
		opts.Threads = n
	}
	return &Engine{opts: opts}
}

// Close 释放已加载的 ONNX Runtime 会话与动态库。
func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closeLocked()
}

func (e *Engine) closeLocked() error {
	if e.rt != nil {
		e.rt.closeSession(e.det)
		e.rt.closeSession(e.rec)
		e.det = nil
		e.rec = nil
		err := e.rt.close()
		e.rt = nil
		e.loaded = false
		return err
	}
	e.loaded = false
	return nil
}

func (e *Engine) ensureLoadedLocked(ctx context.Context, onProgress func(stage string, pct float64)) error {
	if e.loaded && e.rt != nil && e.det != nil && e.rec != nil && len(e.dict) > 0 {
		return nil
	}
	assets, err := EnsureAssets(ctx, e.opts.Dir, onProgress)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	if onProgress != nil {
		onProgress("正在初始化 PP-OCRv6 引擎", 0.98)
	}
	rawDict, err := os.ReadFile(assets.DictPath)
	if err != nil {
		return fmt.Errorf("ocr: read dictionary: %w", err)
	}
	dict := parseCharacterDict(string(rawDict))
	if len(dict) == 0 {
		return errors.New("ocr: parsed empty character dictionary")
	}

	rt, err := openORT(assets.LibPath)
	if err != nil {
		return fmt.Errorf("ocr: load ONNX Runtime: %w", err)
	}
	detSess, err := rt.openSession(assets.DetPath, e.opts.Threads)
	if err != nil {
		_ = rt.close()
		return fmt.Errorf("ocr: open det session: %w", err)
	}
	recSess, err := rt.openSession(assets.RecPath, e.opts.Threads)
	if err != nil {
		rt.closeSession(detSess)
		_ = rt.close()
		return fmt.Errorf("ocr: open rec session: %w", err)
	}

	e.rt = rt
	e.det = detSess
	e.rec = recSess
	e.dict = dict
	e.loaded = true
	return nil
}

// Recognize 对输入 RGBA/NRGBA 图像执行 PP-OCRv6 文本检测 + 批处理识别，返回按阅读顺序排列的文本结果。
func (e *Engine) Recognize(
	ctx context.Context,
	img *image.NRGBA,
	onProgress func(stage string, pct float64),
) (*Result, error) {
	if img == nil || img.Bounds().Dx() < 2 || img.Bounds().Dy() < 2 {
		return nil, errors.New("ocr: empty image")
	}
	start := time.Now()

	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.ensureLoadedLocked(ctx, onProgress); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if onProgress != nil {
		onProgress("正在检测文字区域", 0.35)
	}
	src := normalizeOriginNRGBA(img)
	detTensor, detW, detH := detPreprocess(src, 960)
	detOuts, err := e.rt.run(e.det, []InputTensor{detTensor})
	if err != nil {
		return nil, fmt.Errorf("ocr: det inference failed: %w", err)
	}
	if len(detOuts) == 0 {
		return nil, errors.New("ocr: det model returned no outputs")
	}
	boxes := dbPostProcess(detOuts[0].Float32, detW, detH, src.Bounds().Dx(), src.Bounds().Dy(), 0.2, 0.45, 1.4, 3000)
	if len(boxes) == 0 {
		return &Result{
			Elapsed: time.Since(start),
		}, nil
	}

	if onProgress != nil {
		onProgress(fmt.Sprintf("正在识别 %d 处文字", len(boxes)), 0.7)
	}
	lines := make([]TextLine, 0, len(boxes))
	const maxBatch = 8
	for off := 0; off < len(boxes); off += maxBatch {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		end := min(len(boxes), off+maxBatch)
		chunk := boxes[off:end]
		crops := make([]*image.NRGBA, len(chunk))
		for i, bx := range chunk {
			crops[i] = cropPadNRGBA(src, bx, 2)
		}
		recTensor := recPreprocessBatch(crops, 48, 320, 3200)
		recOuts, err := e.rt.run(e.rec, []InputTensor{recTensor})
		if err != nil {
			return nil, fmt.Errorf("ocr: rec inference failed: %w", err)
		}
		if len(recOuts) == 0 {
			continue
		}
		decoded := ctcDecodeBatch(recOuts[0], e.dict)
		for i, item := range decoded {
			if i >= len(chunk) {
				break
			}
			txt := strings.TrimSpace(item.text)
			if txt == "" || item.conf < 0.30 {
				continue
			}
			lines = append(lines, TextLine{
				Text:       txt,
				Confidence: item.conf,
				Box:        chunk[i],
			})
		}
	}

	lines = sortTextLines(lines)
	return &Result{
		Lines:    lines,
		FullText: formatFullText(lines),
		Elapsed:  time.Since(start),
	}, nil
}

func detPreprocess(src *image.NRGBA, maxSide int) (InputTensor, int, int) {
	if maxSide <= 0 {
		maxSide = 960
	}
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	ratio := 1.0
	if longest := max(srcW, srcH); longest > maxSide {
		ratio = float64(maxSide) / float64(longest)
	}
	targetW := max(32, int(math.Round(float64(srcW)*ratio/32.0))*32)
	targetH := max(32, int(math.Round(float64(srcH)*ratio/32.0))*32)

	vals := make([]float32, 3*targetH*targetW)
	mean := [3]float64{0.485, 0.456, 0.406}
	std := [3]float64{0.229, 0.224, 0.225}
	planeSize := targetH * targetW

	sxScale := float64(srcW) / float64(targetW)
	syScale := float64(srcH) / float64(targetH)

	for dy := 0; dy < targetH; dy++ {
		sy := (float64(dy)+0.5)*syScale - 0.5
		if sy < 0 {
			sy = 0
		} else if sy > float64(srcH-1) {
			sy = float64(srcH - 1)
		}
		y0 := int(sy)
		y1 := min(srcH-1, y0+1)
		wy := sy - float64(y0)
		wy0 := 1.0 - wy

		row0 := y0 * src.Stride
		row1 := y1 * src.Stride
		outRow := dy * targetW

		for dx := 0; dx < targetW; dx++ {
			sx := (float64(dx)+0.5)*sxScale - 0.5
			if sx < 0 {
				sx = 0
			} else if sx > float64(srcW-1) {
				sx = float64(srcW - 1)
			}
			x0 := int(sx)
			x1 := min(srcW-1, x0+1)
			wx := sx - float64(x0)
			wx0 := 1.0 - wx

			w00 := wx0 * wy0
			w10 := wx * wy0
			w01 := wx0 * wy
			w11 := wx * wy

			p00 := row0 + x0*4
			p10 := row0 + x1*4
			p01 := row1 + x0*4
			p11 := row1 + x1*4

			r := float64(src.Pix[p00])*w00 + float64(src.Pix[p10])*w10 + float64(src.Pix[p01])*w01 + float64(src.Pix[p11])*w11
			g := float64(src.Pix[p00+1])*w00 + float64(src.Pix[p10+1])*w10 + float64(src.Pix[p01+1])*w01 + float64(src.Pix[p11+1])*w11
			b := float64(src.Pix[p00+2])*w00 + float64(src.Pix[p10+2])*w10 + float64(src.Pix[p01+2])*w01 + float64(src.Pix[p11+2])*w11

			idx := outRow + dx
			// PP-OCRv6 NormalizeImage runs on BGR channel order
			vals[idx] = float32((b/255.0 - mean[0]) / std[0])
			vals[planeSize+idx] = float32((g/255.0 - mean[1]) / std[1])
			vals[2*planeSize+idx] = float32((r/255.0 - mean[2]) / std[2])
		}
	}

	return InputTensor{
		Shape:  []int64{1, 3, int64(targetH), int64(targetW)},
		Values: vals,
	}, targetW, targetH
}

func dbPostProcess(
	prob []float32,
	mapW, mapH, origW, origH int,
	thresh, boxThresh, unclipRatio float64,
	maxCandidates int,
) []image.Rectangle {
	if mapW <= 0 || mapH <= 0 || len(prob) < mapW*mapH || origW <= 0 || origH <= 0 {
		return nil
	}
	if maxCandidates <= 0 {
		maxCandidates = 3000
	}

	n := mapW * mapH
	visited := make([]bool, n)
	queue := make([]int, 0, 256)
	boxes := make([]image.Rectangle, 0, 32)

	scaleX := float64(origW) / float64(mapW)
	scaleY := float64(origH) / float64(mapH)

	for start := 0; start < n; start++ {
		if visited[start] || float64(prob[start]) <= thresh {
			continue
		}
		visited[start] = true
		queue = append(queue[:0], start)

		minX, minY := mapW, mapH
		maxX, maxY := 0, 0
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			cx := cur % mapW
			cy := cur / mapW
			if cx < minX {
				minX = cx
			}
			if cx > maxX {
				maxX = cx
			}
			if cy < minY {
				minY = cy
			}
			if cy > maxY {
				maxY = cy
			}
			for dy := -1; dy <= 1; dy++ {
				ny := cy + dy
				if ny < 0 || ny >= mapH {
					continue
				}
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					nx := cx + dx
					if nx < 0 || nx >= mapW {
						continue
					}
					ni := ny*mapW + nx
					if !visited[ni] && float64(prob[ni]) > thresh {
						visited[ni] = true
						queue = append(queue, ni)
					}
				}
			}
		}

		bw := maxX - minX + 1
		bh := maxY - minY + 1
		if bw < 3 || bh < 3 {
			continue
		}

		var scoreSum float64
		var area int
		for y := minY; y <= maxY; y++ {
			row := y * mapW
			for x := minX; x <= maxX; x++ {
				scoreSum += float64(prob[row+x])
				area++
			}
		}
		if area == 0 || scoreSum/float64(area) < boxThresh {
			continue
		}

		dist := (float64(bw) * float64(bh) * unclipRatio) / (2.0 * float64(bw+bh))
		ox1 := int(math.Floor((float64(minX) - dist) * scaleX))
		oy1 := int(math.Floor((float64(minY) - dist) * scaleY))
		ox2 := int(math.Ceil((float64(maxX+1) + dist) * scaleX))
		oy2 := int(math.Ceil((float64(maxY+1) + dist) * scaleY))

		r := image.Rect(ox1, oy1, ox2, oy2).Intersect(image.Rect(0, 0, origW, origH))
		if r.Dx() >= 4 && r.Dy() >= 4 {
			boxes = append(boxes, r)
			if len(boxes) >= maxCandidates {
				break
			}
		}
	}
	return sortBoxesReadingOrder(boxes)
}

func sortBoxesReadingOrder(boxes []image.Rectangle) []image.Rectangle {
	if len(boxes) <= 1 {
		return boxes
	}
	out := append([]image.Rectangle(nil), boxes...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		overlapY := min(a.Max.Y, b.Max.Y) - max(a.Min.Y, b.Min.Y)
		minH := min(a.Dy(), b.Dy())
		if minH > 0 && overlapY*2 >= minH {
			if a.Min.X != b.Min.X {
				return a.Min.X < b.Min.X
			}
		}
		if a.Min.Y != b.Min.Y {
			return a.Min.Y < b.Min.Y
		}
		return a.Min.X < b.Min.X
	})
	return out
}

func recPreprocessBatch(crops []*image.NRGBA, imgH, minPadW, maxW int) InputTensor {
	if imgH <= 0 {
		imgH = 48
	}
	if minPadW <= 0 {
		minPadW = 320
	}
	if maxW <= 0 {
		maxW = 3200
	}

	batch := len(crops)
	resizedWidths := make([]int, batch)
	padW := minPadW
	for i, c := range crops {
		b := c.Bounds()
		cw, ch := max(1, b.Dx()), max(1, b.Dy())
		rw := int(math.Ceil(float64(imgH) * float64(cw) / float64(ch)))
		if rw < 16 {
			rw = 16
		}
		if rw > maxW {
			rw = maxW
		}
		resizedWidths[i] = rw
		if rw > padW {
			padW = rw
		}
	}

	planeSize := imgH * padW
	sampleSize := 3 * planeSize
	vals := make([]float32, batch*sampleSize)

	for bi, crop := range crops {
		sb := crop.Bounds()
		srcW, srcH := max(1, sb.Dx()), max(1, sb.Dy())
		rw := resizedWidths[bi]
		sxScale := float64(srcW) / float64(rw)
		syScale := float64(srcH) / float64(imgH)
		baseOff := bi * sampleSize

		for dy := 0; dy < imgH; dy++ {
			sy := (float64(dy)+0.5)*syScale - 0.5
			if sy < 0 {
				sy = 0
			} else if sy > float64(srcH-1) {
				sy = float64(srcH - 1)
			}
			y0 := int(sy)
			y1 := min(srcH-1, y0+1)
			wy := sy - float64(y0)
			wy0 := 1.0 - wy
			row0 := (sb.Min.Y + y0 - crop.Rect.Min.Y) * crop.Stride
			row1 := (sb.Min.Y + y1 - crop.Rect.Min.Y) * crop.Stride
			outRow := dy * padW

			for dx := 0; dx < rw; dx++ {
				sx := (float64(dx)+0.5)*sxScale - 0.5
				if sx < 0 {
					sx = 0
				} else if sx > float64(srcW-1) {
					sx = float64(srcW - 1)
				}
				x0 := int(sx)
				x1 := min(srcW-1, x0+1)
				wx := sx - float64(x0)
				wx0 := 1.0 - wx

				w00 := wx0 * wy0
				w10 := wx * wy0
				w01 := wx0 * wy
				w11 := wx * wy

				p00 := row0 + (sb.Min.X+x0-crop.Rect.Min.X)*4
				p10 := row0 + (sb.Min.X+x1-crop.Rect.Min.X)*4
				p01 := row1 + (sb.Min.X+x0-crop.Rect.Min.X)*4
				p11 := row1 + (sb.Min.X+x1-crop.Rect.Min.X)*4

				r := float64(crop.Pix[p00])*w00 + float64(crop.Pix[p10])*w10 + float64(crop.Pix[p01])*w01 + float64(crop.Pix[p11])*w11
				g := float64(crop.Pix[p00+1])*w00 + float64(crop.Pix[p10+1])*w10 + float64(crop.Pix[p01+1])*w01 + float64(crop.Pix[p11+1])*w11
				b := float64(crop.Pix[p00+2])*w00 + float64(crop.Pix[p10+2])*w10 + float64(crop.Pix[p01+2])*w01 + float64(crop.Pix[p11+2])*w11

				idx := baseOff + outRow + dx
				vals[idx] = float32((b/255.0 - 0.5) / 0.5)
				vals[planeSize+idx] = float32((g/255.0 - 0.5) / 0.5)
				vals[2*planeSize+idx] = float32((r/255.0 - 0.5) / 0.5)
			}
		}
	}

	return InputTensor{
		Shape:  []int64{int64(batch), 3, int64(imgH), int64(padW)},
		Values: vals,
	}
}

type decodedText struct {
	text string
	conf float32
}

func ctcDecodeBatch(out OutputTensor, dict []string) []decodedText {
	if len(out.Shape) != 3 || len(out.Float32) == 0 {
		return nil
	}
	batch := int(out.Shape[0])
	steps := int(out.Shape[1])
	classes := int(out.Shape[2])
	if batch <= 0 || steps <= 0 || classes <= 0 || len(out.Float32) < batch*steps*classes {
		return nil
	}

	res := make([]decodedText, batch)
	for bi := 0; bi < batch; bi++ {
		var sb strings.Builder
		var confSum float64
		var confCnt int
		prevIdx := 0

		for t := 0; t < steps; t++ {
			off := (bi*steps + t) * classes
			row := out.Float32[off : off+classes]
			bestIdx := 0
			bestVal := row[0]
			needSoftmax := bestVal < -0.001 || bestVal > 1.001
			for c := 1; c < classes; c++ {
				v := row[c]
				if v < -0.001 || v > 1.001 {
					needSoftmax = true
				}
				if v > bestVal {
					bestVal = v
					bestIdx = c
				}
			}

			prob := float64(bestVal)
			if needSoftmax {
				var sumExp float64
				maxV := float64(bestVal)
				for _, v := range row {
					sumExp += math.Exp(float64(v) - maxV)
				}
				if sumExp > 0 {
					prob = 1.0 / sumExp
				}
			}

			if bestIdx != 0 && bestIdx != prevIdx {
				charIdx := bestIdx - 1
				if charIdx < len(dict) {
					sb.WriteString(dict[charIdx])
					confSum += prob
					confCnt++
				} else if bestIdx == len(dict)+1 {
					sb.WriteByte(' ')
					confSum += prob
					confCnt++
				}
			}
			prevIdx = bestIdx
		}

		conf := float32(0)
		if confCnt > 0 {
			conf = float32(confSum / float64(confCnt))
		}
		res[bi] = decodedText{
			text: sb.String(),
			conf: conf,
		}
	}
	return res
}

func parseCharacterDict(yml string) []string {
	idx := strings.Index(yml, "character_dict:")
	if idx < 0 {
		return nil
	}
	lines := strings.Split(yml[idx+len("character_dict:"):], "\n")
	dict := make([]string, 0, len(lines))
	started := false
	for _, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") {
			started = true
			dict = append(dict, unquoteYAMLScalar(strings.TrimSpace(trimmed[2:])))
			continue
		}
		if started && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			break
		}
		if started && strings.Contains(trimmed, ":") && !strings.HasPrefix(trimmed, "-") {
			break
		}
	}
	return dict
}

func unquoteYAMLScalar(s string) string {
	n := len(s)
	if n >= 2 && s[0] == '\'' && s[n-1] == '\'' {
		return strings.ReplaceAll(s[1:n-1], "''", "'")
	}
	if n >= 2 && s[0] == '"' && s[n-1] == '"' {
		if unq, err := strconv.Unquote(s); err == nil {
			return unq
		}
		return s[1 : n-1]
	}
	return s
}

func sortTextLines(lines []TextLine) []TextLine {
	if len(lines) <= 1 {
		return lines
	}
	out := append([]TextLine(nil), lines...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Box, out[j].Box
		overlapY := min(a.Max.Y, b.Max.Y) - max(a.Min.Y, b.Min.Y)
		minH := min(a.Dy(), b.Dy())
		if minH > 0 && overlapY*2 >= minH {
			if a.Min.X != b.Min.X {
				return a.Min.X < b.Min.X
			}
		}
		if a.Min.Y != b.Min.Y {
			return a.Min.Y < b.Min.Y
		}
		return a.Min.X < b.Min.X
	})
	return out
}

func formatFullText(lines []TextLine) string {
	if len(lines) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(lines[0].Text)
	prev := lines[0].Box
	for i := 1; i < len(lines); i++ {
		cur := lines[i].Box
		overlapY := min(prev.Max.Y, cur.Max.Y) - max(prev.Min.Y, cur.Min.Y)
		minH := min(prev.Dy(), cur.Dy())
		if minH > 0 && overlapY*2 >= minH && cur.Min.X >= prev.Min.X {
			sb.WriteByte(' ')
		} else {
			sb.WriteByte('\n')
		}
		sb.WriteString(lines[i].Text)
		prev = cur
	}
	return sb.String()
}

func normalizeOriginNRGBA(img *image.NRGBA) *image.NRGBA {
	b := img.Bounds()
	if b.Min.X == 0 && b.Min.Y == 0 {
		return img
	}
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		srcOff := (b.Min.Y + y - img.Rect.Min.Y) * img.Stride + (b.Min.X-img.Rect.Min.X)*4
		dstOff := y * out.Stride
		copy(out.Pix[dstOff:dstOff+b.Dx()*4], img.Pix[srcOff:srcOff+b.Dx()*4])
	}
	return out
}

func cropPadNRGBA(src *image.NRGBA, r image.Rectangle, pad int) *image.NRGBA {
	sb := src.Bounds()
	padded := image.Rect(r.Min.X-pad, r.Min.Y-pad, r.Max.X+pad, r.Max.Y+pad).Intersect(sb)
	if padded.Empty() {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	out := image.NewNRGBA(image.Rect(0, 0, padded.Dx(), padded.Dy()))
	for y := 0; y < padded.Dy(); y++ {
		srcOff := (padded.Min.Y + y - src.Rect.Min.Y) * src.Stride + (padded.Min.X-src.Rect.Min.X)*4
		dstOff := y * out.Stride
		copy(out.Pix[dstOff:dstOff+padded.Dx()*4], src.Pix[srcOff:srcOff+padded.Dx()*4])
	}
	return out
}
