package capture

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

var (
	uiFontOnce sync.Once
	uiFontSFNT *sfnt.Font
)

func loadSystemFont() *sfnt.Font {
	uiFontOnce.Do(func() {
		for _, path := range systemFontCandidates() {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext == ".ttc" {
				col, err := sfnt.ParseCollection(data)
				if err == nil && col.NumFonts() > 0 {
					if f, err := col.Font(0); err == nil {
						uiFontSFNT = f
						return
					}
				}
				continue
			}
			if f, err := opentype.Parse(data); err == nil {
				uiFontSFNT = f
				return
			}
		}
	})
	return uiFontSFNT
}

func systemFontCandidates() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/Hiragino Sans GB.ttc",
			"/System/Library/Fonts/STHeiti Medium.ttc",
			"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
			"/System/Library/Fonts/Helvetica.ttc",
		}
	case "windows":
		winDir := os.Getenv("WINDIR")
		if winDir == "" {
			winDir = `C:\Windows`
		}
		fontsDir := filepath.Join(winDir, "Fonts")
		return []string{
			filepath.Join(fontsDir, "msyh.ttc"),
			filepath.Join(fontsDir, "simhei.ttf"),
			filepath.Join(fontsDir, "segoeui.ttf"),
			filepath.Join(fontsDir, "arial.ttf"),
		}
	default:
		return []string{
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
			"/usr/share/fonts/TTF/DejaVuSans.ttf",
		}
	}
}

func openFace(sizePx float64) (font.Face, func()) {
	if sizePx < 8 {
		sizePx = 8
	}
	if f := loadSystemFont(); f != nil {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{
			Size:    sizePx,
			DPI:     72,
			Hinting: font.HintingFull,
		})
		if err == nil {
			return face, func() { _ = face.Close() }
		}
	}
	return basicfont.Face7x13, func() {}
}

func measureUnicodeText(sizePx float64, text string) (width, height int) {
	face, cleanup := openFace(sizePx)
	defer cleanup()

	adv := font.MeasureString(face, text)
	w := adv.Ceil()
	m := face.Metrics()
	h := (m.Ascent + m.Descent).Ceil()
	if w < 1 {
		w = 1
	}
	if h < int(math.Ceil(sizePx)) {
		h = int(math.Ceil(sizePx))
	}
	return w, h
}

func drawUnicodeText(dst *image.NRGBA, x, y int, sizePx float64, text string, fg color.NRGBA) (width, height int) {
	if dst == nil || text == "" {
		return 0, 0
	}
	face, cleanup := openFace(sizePx)
	defer cleanup()

	m := face.Metrics()
	baselineY := y + m.Ascent.Ceil()
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(fg),
		Face: face,
		Dot:  fixed.P(x, baselineY),
	}
	d.DrawString(text)

	w := (d.Dot.X - fixed.I(x)).Ceil()
	h := (m.Ascent + m.Descent).Ceil()
	return w, h
}
