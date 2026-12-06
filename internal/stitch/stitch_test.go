package stitch

import (
	"image"
	"image/color"
	"testing"
)

func makePatternDocument(w, totalH int, stickyHeader, stickyFooter int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, totalH))
	for y := 0; y < totalH; y++ {
		for x := 0; x < w; x++ {
			switch {
			case y < stickyHeader:
				img.SetNRGBA(x, y, color.NRGBA{R: 30, G: 40, B: 60, A: 255})
			case y >= totalH-stickyFooter:
				img.SetNRGBA(x, y, color.NRGBA{R: 25, G: 25, B: 30, A: 255})
			default:
				// 随绝对行号 y 变化的可辨识纹理条带，避免不同行重复
				band := (y / 8)
				r := uint8((band*37 + x/12*13) % 220 + 20)
				g := uint8((band*61 + (y%8)*19) % 220 + 20)
				b := uint8((band*97 + x/20*7) % 220 + 20)
				img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
	return img
}

func TestScrollStitcherOverlapStickyAndEndDetection(t *testing.T) {
	doc := makePatternDocument(240, 500, 24, 16)

	extractView := func(scrollY int) *image.NRGBA {
		view := image.NewNRGBA(image.Rect(0, 0, 240, 200))
		// sticky header 24px
		for y := 0; y < 24; y++ {
			for x := 0; x < 240; x++ {
				view.SetNRGBA(x, y, doc.NRGBAAt(x, y))
			}
		}
		// dynamic viewport 160px
		for y := 0; y < 160; y++ {
			for x := 0; x < 240; x++ {
				view.SetNRGBA(x, 24+y, doc.NRGBAAt(x, 24+scrollY+y))
			}
		}
		// sticky footer 16px
		for y := 0; y < 16; y++ {
			for x := 0; x < 240; x++ {
				view.SetNRGBA(x, 184+y, doc.NRGBAAt(x, 500-16+y))
			}
		}
		return view
	}

	f1 := extractView(0)
	f2 := extractView(90)
	f3 := extractView(180)

	st := NewScrollStitcher(true)
	if added, unchanged := st.Append(f1); added != 200 || unchanged {
		t.Fatalf("frame 1 expected added=200 unchanged=false, got %d %v", added, unchanged)
	}
	if _, unchanged := st.Append(f1); !unchanged {
		t.Fatal("expected identical frame to report unchanged=true")
	}
	if added, unchanged := st.Append(f2); added != 90 || unchanged {
		t.Fatalf("frame 2 expected added=90, got %d %v", added, unchanged)
	}
	if added, unchanged := st.Append(f3); added != 90 || unchanged {
		t.Fatalf("frame 3 expected added=90, got %d %v", added, unchanged)
	}

	out := st.Result()
	if out == nil {
		t.Fatal("expected non-nil stitched result")
	}
	if out.Bounds().Dx() != 240 || out.Bounds().Dy() != 380 {
		t.Fatalf("expected stitched height 24+160+90+90+16=380, got %dx%d", out.Bounds().Dx(), out.Bounds().Dy())
	}
}

func TestScrollStitcherNoDedupe(t *testing.T) {
	doc := makePatternDocument(160, 400, 0, 0)
	f1 := cropRect(doc, image.Rect(0, 0, 160, 120))
	f2 := cropRect(doc, image.Rect(0, 60, 160, 180))

	st := NewScrollStitcher(false)
	st.Append(f1)
	added, _ := st.Append(f2)
	if added != 120 {
		t.Fatalf("expected full 120px appended when autoDedupe=false, got %d", added)
	}
	_, h := st.Size()
	if h != 240 {
		t.Fatalf("expected total height 240, got %d", h)
	}
}

func makeSparseCodeDocument(w, totalH int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, totalH))
	bg := color.NRGBA{R: 250, G: 251, B: 253, A: 255}
	for y := 0; y < totalH; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, bg)
		}
		// 仅在某些行画模拟代码字符像素条，空白行占多数
		if y%18 >= 4 && y%18 <= 11 {
			lineIdx := y / 18
			lineLen := 40 + ((lineIdx*53)%max(10, w-80))
			for x := 16; x < min(w-20, 16+lineLen); x++ {
				if (x/6+lineIdx)%3 != 0 {
					img.SetNRGBA(x, y, color.NRGBA{R: 35, G: 48, B: 74, A: 255})
				}
			}
		}
	}
	return img
}

func TestScrollStitcherRejectsDisjointJumpNoHardAppend(t *testing.T) {
	doc := makePatternDocument(240, 800, 0, 0)
	f1 := cropRect(doc, image.Rect(0, 0, 240, 200))
	fJump := cropRect(doc, image.Rect(0, 400, 240, 600)) // 完全不重叠

	st := NewScrollStitcher(true)
	st.AppendDetailed(f1)
	added, status, _ := st.AppendDetailed(fJump)
	if status != StitchLost || added != 0 {
		t.Fatalf("expected disjoint frame rejected as StitchLost (added=0), got status=%v added=%d", status, added)
	}
	if _, h := st.Size(); h != 200 {
		t.Fatalf("expected height to stay 200 without ov=0 ghost append, got %d", h)
	}
}

func TestScrollStitcherIgnoresReverseAndRubberBand(t *testing.T) {
	doc := makePatternDocument(240, 600, 0, 0)
	f1 := cropRect(doc, image.Rect(0, 0, 240, 200))
	f2 := cropRect(doc, image.Rect(0, 100, 240, 300))
	fBack := cropRect(doc, image.Rect(0, 40, 240, 240)) // 回滚 / 触底回弹

	st := NewScrollStitcher(true)
	st.AppendDetailed(f1)
	if added, status, _ := st.AppendDetailed(f2); status != StitchOK || added != 100 {
		t.Fatalf("expected forward frame added=100, got status=%v added=%d", status, added)
	}
	if added, status, _ := st.AppendDetailed(fBack); status != StitchReverse || added != 0 {
		t.Fatalf("expected reverse frame filtered as StitchReverse, got status=%v added=%d", status, added)
	}
	if _, h := st.Size(); h != 300 {
		t.Fatalf("expected height unchanged at 300 after reverse scroll, got %d", h)
	}
}

func TestScrollStitcherHandlesSparseTextWithMovingScrollbar(t *testing.T) {
	doc := makeSparseCodeDocument(260, 700)
	viewWithBar := func(scrollY int) *image.NRGBA {
		v := cropRect(doc, image.Rect(0, scrollY, 260, scrollY+200))
		// 在右侧 10px 绘制随 scrollY 下移的滚动条滑块
		barTop := 10 + (scrollY*100)/500
		for y := barTop; y < barTop+40; y++ {
			for x := 248; x < 256; x++ {
				v.SetNRGBA(x, y, color.NRGBA{R: 120, G: 130, B: 145, A: 255})
			}
		}
		return v
	}

	st := NewScrollStitcher(true)
	st.AppendDetailed(viewWithBar(0))
	added, status, _ := st.AppendDetailed(viewWithBar(90))
	if status != StitchOK || added != 90 {
		t.Fatalf("expected sparse code with moving scrollbar added=90, got status=%v added=%d", status, added)
	}
}

func TestScrollStitcherRemovesNeutralScrollbarAndDeduplicatesSidebar(t *testing.T) {
	const w, h = 320, 220
	const sidebarW = 72
	doc := makeSparseCodeDocument(w-sidebarW, 700)

	makeFrame := func(scrollY int) *image.NRGBA {
		out := image.NewNRGBA(image.Rect(0, 0, w, h))
		sideBg := color.NRGBA{R: 242, G: 243, B: 245, A: 255}
		for y := 0; y < h; y++ {
			for x := 0; x < sidebarW; x++ {
				c := sideBg
				// 首屏第 20..40 行在侧边栏画一个静态菜单图标条
				if y >= 24 && y < 38 && x >= 14 && x < 54 {
					c = color.NRGBA{R: 50, G: 60, B: 80, A: 255}
				}
				out.SetNRGBA(x, y, c)
			}
			for x := sidebarW; x < w; x++ {
				out.SetNRGBA(x, y, doc.NRGBAAt(x-sidebarW, scrollY+y))
			}
		}
		// 右侧中性灰轨道 + 滑块（x=306..312）
		for y := 0; y < h; y++ {
			for x := 304; x < 316; x++ {
				out.SetNRGBA(x, y, color.NRGBA{R: 248, G: 248, B: 248, A: 255})
			}
		}
		thumbY := 14 + (scrollY*100)/400
		for y := thumbY; y < thumbY+44; y++ {
			for x := 306; x < 312; x++ {
				out.SetNRGBA(x, y, color.NRGBA{R: 150, G: 150, B: 150, A: 255})
			}
		}
		return out
	}

	st := NewScrollStitcher(true)
	st.AppendDetailed(makeFrame(0))
	added, status, _ := st.AppendDetailed(makeFrame(100))
	if status != StitchOK || added != 100 {
		t.Fatalf("expected sidebar/scrollbar frame added=100, got status=%v added=%d", status, added)
	}
	res := st.Result()
	if res == nil || res.Bounds().Dy() != 320 {
		t.Fatalf("expected stitched height 320, got %v", res)
	}
	// 验证侧边栏菜单图标仅保留在首屏，下半部分不会重复出现
	if c := res.NRGBAAt(25, 224+28); c.R < 200 {
		t.Fatalf("expected sidebar repeated icon erased below first viewport, got %+v", c)
	}
	// 验证右侧中性滚动条滑块区域被轨道背景平滑擦除
	if c := res.NRGBAAt(309, 25); c.R < 210 {
		t.Fatalf("expected scrollbar thumb erased, got %+v", c)
	}
}

func TestScrollStitcherIgnoresLocalizedAnimationAndSupportsUndo(t *testing.T) {
	doc := makePatternDocument(240, 600, 0, 0)
	f1 := cropRect(doc, image.Rect(0, 0, 240, 200))
	fAnim := cropRect(f1, f1.Bounds())
	// 仅在局部小区域（y=16..32）闪烁动画，应判为几乎静止
	for y := 16; y < 32; y++ {
		for x := 20; x < 60; x++ {
			fAnim.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	if !FramesNearlyIdentical(f1, fAnim) {
		t.Fatalf("expected localized animation ignored (motionDiff=%.3f)", MotionDifference(f1, fAnim))
	}

	f2 := cropRect(doc, image.Rect(0, 80, 240, 280))
	st := NewScrollStitcher(true)
	st.AppendDetailed(f1)
	if st.CanUndo() {
		t.Fatal("should not undo before second frame")
	}
	added, status, _ := st.AppendDetailed(f2)
	if status != StitchOK || added != 80 {
		t.Fatalf("expected f2 added=80, got status=%v added=%d", status, added)
	}
	if !st.CanUndo() {
		t.Fatal("expected CanUndo after append")
	}
	if !st.Undo() {
		t.Fatal("expected Undo to succeed")
	}
	if _, h := st.Size(); h != 200 || st.FrameCount() != 1 {
		t.Fatalf("expected size/frame restored to 200/1 after Undo, got h=%d frames=%d", h, st.FrameCount())
	}
	if prev := st.Preview(118, 340); prev == nil || prev.Bounds().Dx() != 118 {
		t.Fatalf("expected valid Preview after Undo, got %v", prev)
	}
}
