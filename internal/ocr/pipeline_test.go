package ocr

import (
	"image"
	"image/color"
	"testing"
)

func TestParseCharacterDict(t *testing.T) {
	yml := `
Global:
  model_name: PP-OCRv6_small_rec
PostProcess:
  name: CTCLabelDecode
  character_dict:
  - '!'
  - '"'
  - ''''
  - A
  - 中
  - 🚂
NextSection:
  foo: bar
`
	got := parseCharacterDict(yml)
	want := []string{"!", `"`, "'", "A", "中", "🚂"}
	if len(got) != len(want) {
		t.Fatalf("expected %d entries, got %d (%v)", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("dict[%d]: expected %q, got %q", i, want[i], got[i])
		}
	}
}

func TestDetAndRecPreprocessShapesAndRanges(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 128, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 128; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 128, B: 0, A: 255})
		}
	}

	detTensor, dw, dh := detPreprocess(img, 960)
	if dw%32 != 0 || dh%32 != 0 || len(detTensor.Values) != 3*dw*dh {
		t.Fatalf("unexpected det tensor shape=%v len=%d", detTensor.Shape, len(detTensor.Values))
	}

	recTensor := recPreprocessBatch([]*image.NRGBA{img}, 48, 320, 3200)
	if len(recTensor.Shape) != 4 || recTensor.Shape[0] != 1 || recTensor.Shape[1] != 3 || recTensor.Shape[2] != 48 || recTensor.Shape[3] != 320 {
		t.Fatalf("unexpected rec tensor shape: %v", recTensor.Shape)
	}
	for _, v := range recTensor.Values {
		if v < -1.01 || v > 1.01 {
			t.Fatalf("rec normalized value out of [-1,1]: %v", v)
		}
	}
}

func TestDBPostProcessReadingOrder(t *testing.T) {
	const mapW, mapH = 64, 48
	const origW, origH = 640, 480
	prob := make([]float32, mapW*mapH)
	fill := func(x0, y0, x1, y1 int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				prob[y*mapW+x] = 0.92
			}
		}
	}
	// 先填第二行与第一行右侧、再填第一行左侧，检验输出按自然阅读顺序重排
	fill(8, 28, 30, 34)
	fill(34, 8, 52, 14)
	fill(6, 8, 22, 14)

	boxes := dbPostProcess(prob, mapW, mapH, origW, origH, 0.2, 0.45, 1.4, 3000)
	if len(boxes) != 3 {
		t.Fatalf("expected 3 detected boxes, got %d (%v)", len(boxes), boxes)
	}
	if boxes[0].Min.X > boxes[1].Min.X || boxes[2].Min.Y <= boxes[0].Max.Y {
		t.Fatalf("unexpected reading order: %v", boxes)
	}
}

func TestCTCDecodeBatch(t *testing.T) {
	dict := []string{"H", "i", "！"}
	// 1 x 6 x 5 classes: [blank, H, i, ！, space]
	const classes = 5
	seq := []int{1, 1, 0, 2, 4, 3}
	logits := make([]float32, 6*classes)
	for tIdx, cls := range seq {
		for c := 0; c < classes; c++ {
			logits[tIdx*classes+c] = -6
		}
		logits[tIdx*classes+cls] = 4
	}
	out := OutputTensor{
		Shape:   []int64{1, 6, classes},
		Float32: logits,
	}
	decoded := ctcDecodeBatch(out, dict)
	if len(decoded) != 1 || decoded[0].text != "Hi ！" || decoded[0].conf < 0.9 {
		t.Fatalf("unexpected ctc decode result: %+v", decoded)
	}
}
