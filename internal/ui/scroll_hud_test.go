package zestui

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestScrollSessionIngestPauseAndCopy(t *testing.T) {
	state := NewAppState(nil)
	var copiedImg *image.NRGBA
	var copiedDims string
	closed := false

	sess := NewScrollSession(state, mygo.Display{
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 600},
	}, image.Rect(100, 100, 300, 260), ScrollCallbacks{
		OnCopyImage: func(img *image.NRGBA, dims string) {
			copiedImg = img
			copiedDims = dims
		},
		OnClosed: func() {
			closed = true
		},
	})

	makeScrollableDoc := func(totalH int) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 200, totalH))
		for y := 0; y < totalH; y++ {
			for x := 0; x < 200; x++ {
				band := y / 8
				im.SetNRGBA(x, y, color.NRGBA{
					R: uint8((band*43 + x*5) % 210 + 25),
					G: uint8((band*67 + (y%8)*17) % 210 + 25),
					B: uint8((band*91 + x/8*11) % 210 + 25),
					A: 255,
				})
			}
		}
		return im
	}
	cropView := func(doc *image.NRGBA, scrollY int) *image.NRGBA {
		v := image.NewNRGBA(image.Rect(0, 0, 200, 160))
		for y := 0; y < 160; y++ {
			for x := 0; x < 200; x++ {
				v.SetNRGBA(x, y, doc.NRGBAAt(x, scrollY+y))
			}
		}
		return v
	}

	doc := makeScrollableDoc(500)
	f1 := cropView(doc, 0)
	f2 := cropView(doc, 70)
	fJump := cropView(doc, 320) // 无重叠跳跃，必须被拒绝而不是硬拼

	sess.IngestFrame(f1)
	sess.IngestFrame(f2)
	frames, w, h, _, _, _ := sess.Stats()
	if frames != 2 || w != 200 || h != 230 {
		t.Fatalf("unexpected scroll stats after f2: frames=%d size=%dx%d", frames, w, h)
	}

	// 验证不重叠跳跃帧不会产生 ov=0 垃圾拼接
	sess.IngestFrame(fJump)
	sess.IngestFrame(fJump)
	_, _, hAfterJump, _, _, statusLost := sess.Stats()
	if hAfterJump != 230 || statusLost != "滚动过快，请稍回滚" {
		t.Fatalf("expected disjoint frame rejected with warning, got h=%d status=%q", hAfterJump, statusLost)
	}

	// 验证实时缩略预览视图正常渲染
	pt := ui.NewTester(sess.PreviewView, 136, 200)
	pt.Frame()
	if _, ok := pt.Find("200×230 · 2帧"); !ok {
		t.Fatal("expected live preview metadata pill 200×230 · 2帧")
	}

	// 切换至自动滚动模式后，验证连续 3 次相同画面触发触底自动停止
	sess.ToggleAutoScroll()
	sess.IngestFrame(f2)
	sess.IngestFrame(f2)
	sess.IngestFrame(f2)
	_, _, _, auto, paused, status := sess.Stats()
	if auto || !paused || status != "已到达底部" {
		t.Fatalf("expected auto-stop at bottom, got auto=%v paused=%v status=%q", auto, paused, status)
	}

	tt := ui.NewTester(sess.BarView, 520, 44)
	tt.Frame()
	if err := tt.Click("完成并复制"); err != nil {
		t.Fatalf("click copy in scroll bar: %v", err)
	}
	tt.Frame()

	if !closed || copiedImg == nil || copiedDims == "" {
		t.Fatalf("expected scroll commitCopy to close and return image, closed=%v img=%v", closed, copiedImg != nil)
	}
}

func TestScrollSessionUndoRestoresPreviousHeightAndPauses(t *testing.T) {
	state := NewAppState(nil)
	sess := NewScrollSession(state, mygo.Display{
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 600},
	}, image.Rect(50, 50, 250, 210), ScrollCallbacks{})

	makeDoc := func(totalH int) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 200, totalH))
		for y := 0; y < totalH; y++ {
			for x := 0; x < 200; x++ {
				band := y / 8
				im.SetNRGBA(x, y, color.NRGBA{
					R: uint8((band*41 + x*5) % 200 + 30),
					G: uint8((band*71 + (y%8)*17) % 200 + 30),
					B: uint8((band*97 + x/8*11) % 200 + 30),
					A: 255,
				})
			}
		}
		return im
	}
	cropView := func(doc *image.NRGBA, y0 int) *image.NRGBA {
		v := image.NewNRGBA(image.Rect(0, 0, 200, 160))
		for y := 0; y < 160; y++ {
			for x := 0; x < 200; x++ {
				v.SetNRGBA(x, y, doc.NRGBAAt(x, y0+y))
			}
		}
		return v
	}

	doc := makeDoc(420)
	sess.IngestFrame(cropView(doc, 0))
	sess.IngestFrame(cropView(doc, 70))
	if !sess.Undo() {
		t.Fatal("expected Undo to succeed after second frame")
	}
	frames, _, h, auto, paused, status := sess.Stats()
	if frames != 1 || h != 160 || auto || !paused || status != "已撤回上一段" {
		t.Fatalf("unexpected state after Undo: frames=%d h=%d auto=%v paused=%v status=%q", frames, h, auto, paused, status)
	}
	if sess.Undo() {
		t.Fatal("expected second immediate Undo to return false")
	}
}
