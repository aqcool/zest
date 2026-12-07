package zestui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/capture"
	"github.com/zest-app/zest/internal/ocr"
	"github.com/zest-app/zest/internal/theme"
)

type dragMode int

const (
	dragNone dragMode = iota
	dragCreateSel
	dragMoveSel
	dragResizeSel
	dragDrawAnno
)

// CaptureCallbacks 定义选区截屏 HUD 完成或流转时的外部动作回调。
type CaptureCallbacks struct {
	OnCopyImage   func(img *image.NRGBA, dims string)
	OnSaveImage   func(img *image.NRGBA, dims string)
	OnPinImage    func(img *image.NRGBA, title string, screenX, screenY int)
	OnCopyText    func(text string)
	OnStartScroll func(sel image.Rectangle)
	OnRecognize   func(ctx context.Context, img *image.NRGBA, onProgress func(stage string, pct float64)) (*ocr.Result, error)
	OnClosed      func()
}

// CaptureSession 维护一次全屏选区截屏的实时交互状态。
type CaptureSession struct {
	state *AppState
	snap  *capture.Snapshot
	win   *mygo.Window
	cb    CaptureCallbacks

	bgBmp    *ui.Bitmap
	loupeBmp *ui.Bitmap

	hasSel bool
	selX   float32
	selY   float32
	selW   float32
	selH   float32

	cursorX       float32
	cursorY       float32
	cursorSeen    bool
	canvasHovered bool
	hoveredHandle string
	hoveredInSel  bool
	drag          dragMode
	resizeDir  string
	dragStartX float32
	dragStartY float32
	origSelX   float32
	origSelY   float32
	origSelW   float32
	origSelH   float32

	activeTool     capture.Tool
	annoColorIdx   int
	annoStroke     float32
	mosaicBlur     bool
	mosaicStrength int
	annotations    []capture.Annotation
	redoStack      []capture.Annotation
	draftAnno      *capture.Annotation

	windows         []capture.WindowInfo
	windowSnap      bool
	scrollSelect    bool
	hoveredWinIndex int
	snapGuideX      []float32
	snapGuideY      []float32

	textEditing bool
	textX       float32
	textY       float32
	textDraft   string

	ocrMu       sync.Mutex
	ocrBusy     bool
	ocrStage    string
	ocrProgress float64
	ocrErr      string
	ocrResult   *ocr.Result
	ocrScale    float64
	ocrHoverIdx int
	ocrToast    string
	ocrToastAt  time.Time
	ocrCancel   context.CancelFunc

	closed bool
}

var annotationPalette = []struct {
	Name  string
	Color color.NRGBA
}{
	{"红", color.NRGBA{R: 229, G: 72, B: 77, A: 255}},
	{"黄", color.NRGBA{R: 229, G: 160, B: 13, A: 255}},
	{"绿", color.NRGBA{R: 48, G: 164, B: 108, A: 255}},
	{"蓝", color.NRGBA{R: 10, G: 132, B: 255, A: 255}},
	{"黑", color.NRGBA{R: 24, G: 24, B: 27, A: 255}},
}

var strokeOptions = []float32{2, 3, 5}

// NewCaptureSession 初始化一次截屏会话并预建底图与像素级放大镜纹理。
func NewCaptureSession(state *AppState, snap *capture.Snapshot, cb CaptureCallbacks) *CaptureSession {
	s := &CaptureSession{
		state:           state,
		snap:            snap,
		cb:              cb,
		annoStroke:      2,
		mosaicStrength:  2,
		hoveredWinIndex: -1,
		ocrHoverIdx:     -1,
	}
	if snap != nil && snap.Img != nil {
		s.bgBmp = ui.NewBitmap(snap.Img)
		s.loupeBmp = ui.NewBitmap(snap.Img).Pixelated()
	}
	return s
}

// AttachWindow 绑定原生全屏悬浮窗口句柄。
func (s *CaptureSession) AttachWindow(w *mygo.Window) {
	s.win = w
}

// SetInitialSelection 预设选区（如测试初始化）。
func (s *CaptureSession) SetInitialSelection(x, y, w, h float32) {
	s.hasSel = true
	s.selX, s.selY, s.selW, s.selH = x, y, w, h
}

// SetWindowSnap 开启窗口自动吸附识别并注入可见窗口矩形列表。
func (s *CaptureSession) SetWindowSnap(windows []capture.WindowInfo) {
	s.windows = append([]capture.WindowInfo(nil), windows...)
	s.windowSnap = true
	s.hoveredWinIndex = -1
}

// SetScrollSelectMode 设置为“先选区后立即进入滚动长截图”模式。
func (s *CaptureSession) SetScrollSelectMode(on bool) {
	s.scrollSelect = on
}

// Close 安全关闭截屏覆盖层并释放大尺寸截屏位图。
func (s *CaptureSession) Close() {
	if s.closed {
		return
	}
	s.closed = true
	s.cancelOCR()
	if s.bgBmp != nil {
		s.bgBmp.ReleasePixels()
	}
	if s.loupeBmp != nil {
		s.loupeBmp.ReleasePixels()
	}
	if s.win != nil && !s.win.IsDestroyed() {
		s.win.Close()
	}
	if s.cb.OnClosed != nil {
		s.cb.OnClosed()
	}
}

// View 渲染全屏截屏画布、暗化遮罩、批注图层、11x11 放大镜与边缘避让液态玻璃操作胶囊。
func (s *CaptureSession) View(c *ui.Context) {
	t := s.state.Theme()
	uiTheme := t.UITheme()
	uiTheme.TooltipDelay = -1
	c.SetTheme(uiTheme)
	c.Root().Background(ui.Hex("#000000"))

	winW, winH := c.Size()
	s.handleShortcuts(c)

	canvas := ui.Box(c.Key("capture-canvas")).
		Fill().
		Cursor(s.canvasCursor()).
		Draw(func(p *ui.Painter, r ui.Rect) {
			s.paintScene(p, r, t)
		}).
		HandleInput(func(ev ui.InputEvent) bool {
			return s.handleCanvasInput(ev, winW, winH)
		})
	s.canvasHovered = canvas.Hovered()
	if !s.canvasHovered && s.drag == dragNone {
		s.hoveredHandle = ""
		s.hoveredInSel = false
		s.ocrHoverIdx = -1
	}

	if s.textEditing && s.hasSel {
		s.renderTextPrompt(c, t, winW, winH)
	}

	if s.hasSel && s.selW >= 12 && s.selH >= 12 && s.drag != dragCreateSel {
		s.renderSizeBadge(c, t)
		if !s.scrollSelect {
			s.renderOCROverlay(c, t, winW, winH)
			s.renderFloatingToolbar(c, t, winW, winH)
		}
	}
}

func (s *CaptureSession) handleShortcuts(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		if s.textEditing {
			s.textEditing = false
			return
		}
		if s.hasOCROverlay() {
			s.clearOCR()
			return
		}
		if s.activeTool != capture.ToolNone {
			s.activeTool = capture.ToolNone
			return
		}
		s.Close()
		return
	}

	if c.FocusTakesText() {
		return
	}

	if c.Shortcut(0, ui.KeyO) && s.hasSel && !s.scrollSelect {
		s.startOCR()
		return
	}

	if c.Shortcut(0, ui.KeyC) && s.snap != nil {
		_, hex := capture.PixelAtLogical(s.snap, s.cursorX, s.cursorY)
		if s.cb.OnCopyText != nil {
			s.cb.OnCopyText(hex)
		}
		s.Close()
		return
	}

	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ) && len(s.redoStack) > 0 {
		s.redoAnnotation()
		return
	}

	if c.Shortcut(ui.Cmd, ui.KeyZ) && len(s.annotations) > 0 {
		s.undoAnnotation()
		return
	}

	if c.Shortcut(ui.Cmd, ui.KeyS) && s.hasSel {
		s.commitSave()
		return
	}

	if (c.Shortcut(0, ui.KeyEnter) || c.Shortcut(ui.Cmd, ui.KeyC)) && s.hasSel {
		if s.scrollSelect {
			s.commitScroll()
			return
		}
		s.commitCopy()
	}
}

func (s *CaptureSession) canvasCursor() ui.Cursor {
	dir := s.hoveredHandle
	if s.drag == dragResizeSel {
		dir = s.resizeDir
	}
	switch dir {
	case "nw", "se":
		return ui.CursorResizeNWSE
	case "ne", "sw":
		return ui.CursorResizeNESW
	case "n", "s":
		return ui.CursorResizeNS
	case "w", "e":
		return ui.CursorResizeEW
	}
	if s.drag == dragMoveSel {
		return ui.CursorGrabbing
	}
	if s.drag == dragCreateSel || s.drag == dragDrawAnno || !s.hasSel {
		return ui.CursorCrosshair
	}
	if s.activeTool == capture.ToolNone && s.ocrHoverIdx >= 0 {
		return ui.CursorPointer
	}
	if s.hasSel && s.hoveredInSel {
		switch s.activeTool {
		case capture.ToolText:
			return ui.CursorText
		case capture.ToolNone:
			return ui.CursorMove
		default:
			return ui.CursorCrosshair
		}
	}
	return ui.CursorCrosshair
}

func (s *CaptureSession) handleCanvasInput(ev ui.InputEvent, winW, winH float32) bool {
	switch ev.Kind {
	case ui.InputPointerMove:
		moved := !s.cursorSeen || s.cursorX != ev.X || s.cursorY != ev.Y
		s.cursorX, s.cursorY, s.cursorSeen = ev.X, ev.Y, true
		if s.drag == dragNone {
			dirty := moved && !s.hasSel && s.activeTool == capture.ToolNone
			if s.hasSel && s.selW >= 2 && s.selH >= 2 {
				nextHandle := s.hitResizeHandle(ev.X, ev.Y)
				nextInSel := nextHandle == "" && s.pointInSel(ev.X, ev.Y)
				nextOCR := -1
				if nextHandle == "" && s.activeTool == capture.ToolNone {
					nextOCR = s.hitOCRLine(ev.X, ev.Y)
				}
				if nextHandle != s.hoveredHandle || nextInSel != s.hoveredInSel || nextOCR != s.ocrHoverIdx {
					s.hoveredHandle = nextHandle
					s.hoveredInSel = nextInSel
					s.ocrHoverIdx = nextOCR
					dirty = true
				}
			} else if s.hoveredHandle != "" || s.hoveredInSel || s.ocrHoverIdx != -1 {
				s.hoveredHandle = ""
				s.hoveredInSel = false
				s.ocrHoverIdx = -1
				dirty = true
			}
			if s.windowSnap && !s.hasSel {
				idx := -1
				if ev.Mods&ui.Alt == 0 {
					idx = s.findWindowIndexAt(ev.X, ev.Y)
				}
				if idx != s.hoveredWinIndex {
					s.hoveredWinIndex = idx
					dirty = true
				}
			}
			return dirty
		}
		s.updateDrag(ev.X, ev.Y, winW, winH, ev.Mods&ui.Alt != 0)
		return true

	case ui.InputPointerDown:
		if ev.Button != 0 {
			if ev.Button == 1 {
				if s.hasSel {
					s.hasSel = false
					s.hoveredHandle = ""
					s.hoveredInSel = false
					s.ocrHoverIdx = -1
					s.snapGuideX = nil
					s.snapGuideY = nil
					s.clearOCR()
					s.activeTool = capture.ToolNone
					s.annotations = nil
					s.redoStack = nil
					if s.windowSnap && ev.Mods&ui.Alt == 0 {
						s.hoveredWinIndex = s.findWindowIndexAt(ev.X, ev.Y)
					} else {
						s.hoveredWinIndex = -1
					}
				} else {
					s.Close()
				}
				return true
			}
			return false
		}

		s.cursorX, s.cursorY, s.cursorSeen = ev.X, ev.Y, true
		s.dragStartX, s.dragStartY = ev.X, ev.Y
		s.origSelX, s.origSelY, s.origSelW, s.origSelH = s.selX, s.selY, s.selW, s.selH

		if s.hasSel {
			if dir := s.hitResizeHandle(ev.X, ev.Y); dir != "" {
				s.drag = dragResizeSel
				s.resizeDir = dir
				s.hoveredHandle = dir
				s.hoveredInSel = false
				s.ocrHoverIdx = -1
				s.clearOCR()
				return true
			}

			if s.activeTool == capture.ToolNone {
				if idx, line, ok := s.hitOCRLineDetail(ev.X, ev.Y); ok {
					s.ocrHoverIdx = idx
					if s.cb.OnCopyText != nil {
						s.cb.OnCopyText(line.Text)
					}
					s.ocrMu.Lock()
					s.ocrToast = "已复制该行"
					s.ocrToastAt = time.Now()
					s.ocrMu.Unlock()
					return true
				}
			}

			if s.pointInSel(ev.X, ev.Y) {
				lx, ly := ev.X-s.selX, ev.Y-s.selY
				switch s.activeTool {
				case capture.ToolStep:
					stepNum := 1
					for _, a := range s.annotations {
						if a.Tool == capture.ToolStep {
							stepNum++
						}
					}
					s.annotations = append(s.annotations, capture.Annotation{
						Tool:  capture.ToolStep,
						X:     lx,
						Y:     ly,
						Step:  stepNum,
						Color: annotationPalette[s.annoColorIdx].Color,
					})
					s.redoStack = nil
					return true

				case capture.ToolText:
					s.textEditing = true
					s.textX = lx
					s.textY = ly
					s.textDraft = ""
					return true

				case capture.ToolRect, capture.ToolEllipse, capture.ToolArrow, capture.ToolMosaic, capture.ToolSpotlight:
					s.drag = dragDrawAnno
					s.draftAnno = &capture.Annotation{
						Tool:       s.activeTool,
						X:          lx,
						Y:          ly,
						X2:         lx,
						Y2:         ly,
						Color:      annotationPalette[s.annoColorIdx].Color,
						Stroke:     s.annoStroke,
						MosaicBlur: s.activeTool == capture.ToolMosaic && s.mosaicBlur,
						Strength:   s.mosaicStrength,
					}
					return true

				case capture.ToolPen, capture.ToolHighlighter:
					s.drag = dragDrawAnno
					s.draftAnno = &capture.Annotation{
						Tool:   s.activeTool,
						Points: []capture.Point{{X: lx, Y: ly}},
						Color:  annotationPalette[s.annoColorIdx].Color,
						Stroke: s.annoStroke,
					}
					return true

				default:
					s.clearOCR()
					s.drag = dragMoveSel
					return true
				}
			}
		}

		if s.windowSnap && !s.hasSel {
			if ev.Mods&ui.Alt == 0 {
				s.hoveredWinIndex = s.findWindowIndexAt(ev.X, ev.Y)
			} else {
				s.hoveredWinIndex = -1
			}
		}

		s.clearOCR()
		s.hasSel = true
		s.activeTool = capture.ToolNone
		s.annotations = nil
		s.redoStack = nil
		s.textEditing = false
		s.selX, s.selY, s.selW, s.selH = ev.X, ev.Y, 0, 0
		s.drag = dragCreateSel
		return true

	case ui.InputPointerUp:
		if s.drag == dragDrawAnno && s.draftAnno != nil && !ev.Canceled {
			valid := false
			if s.draftAnno.Tool == capture.ToolPen || s.draftAnno.Tool == capture.ToolHighlighter {
				valid = len(s.draftAnno.Points) >= 2
			} else {
				valid = math.Hypot(float64(s.draftAnno.X2-s.draftAnno.X), float64(s.draftAnno.Y2-s.draftAnno.Y)) >= 6
			}
			if valid {
				s.annotations = append(s.annotations, *s.draftAnno)
				s.redoStack = nil
			}
		}
		if s.drag == dragCreateSel && (s.selW < 8 || s.selH < 8) {
			if s.windowSnap && s.hoveredWinIndex >= 0 && s.hoveredWinIndex < len(s.windows) {
				b := s.windows[s.hoveredWinIndex].Bounds
				s.selX = float32(b.Min.X)
				s.selY = float32(b.Min.Y)
				s.selW = float32(b.Dx())
				s.selH = float32(b.Dy())
				s.hasSel = true
			} else {
				s.hasSel = false
			}
		}
		wasCreate := s.drag == dragCreateSel
		s.draftAnno = nil
		s.drag = dragNone
		s.resizeDir = ""
		s.snapGuideX = nil
		s.snapGuideY = nil
		if s.hasSel && s.selW >= 2 && s.selH >= 2 {
			s.hoveredHandle = s.hitResizeHandle(ev.X, ev.Y)
			s.hoveredInSel = s.hoveredHandle == "" && s.pointInSel(ev.X, ev.Y)
		} else {
			s.hoveredHandle = ""
			s.hoveredInSel = false
		}
		if wasCreate && s.scrollSelect && s.hasSel && s.selW >= 12 && s.selH >= 12 {
			s.commitScroll()
		}
		return true
	}
	return false
}

func (s *CaptureSession) updateDrag(mx, my, winW, winH float32, disableSnap bool) {
	dx := mx - s.dragStartX
	dy := my - s.dragStartY
	s.snapGuideX = s.snapGuideX[:0]
	s.snapGuideY = s.snapGuideY[:0]
	allowEdgeSnap := s.windowSnap && len(s.windows) > 0 && !disableSnap

	switch s.drag {
	case dragCreateSel:
		x1 := clampF(s.dragStartX, 0, winW)
		y1 := clampF(s.dragStartY, 0, winH)
		x2 := clampF(mx, 0, winW)
		y2 := clampF(my, 0, winH)
		if allowEdgeSnap {
			minY, maxY := min(y1, y2), max(y1, y2)
			minX, maxX := min(x1, x2), max(x1, x2)
			if sx1, ok := s.snapXEdge(x1, minY, maxY, winW); ok {
				x1 = sx1
				s.snapGuideX = append(s.snapGuideX, sx1)
			}
			if sx2, ok := s.snapXEdge(x2, minY, maxY, winW); ok {
				x2 = sx2
				s.snapGuideX = append(s.snapGuideX, sx2)
			}
			if sy1, ok := s.snapYEdge(y1, minX, maxX, winH); ok {
				y1 = sy1
				s.snapGuideY = append(s.snapGuideY, sy1)
			}
			if sy2, ok := s.snapYEdge(y2, minX, maxX, winH); ok {
				y2 = sy2
				s.snapGuideY = append(s.snapGuideY, sy2)
			}
		}
		if x1 > x2 {
			x1, x2 = x2, x1
		}
		if y1 > y2 {
			y1, y2 = y2, y1
		}
		s.selX, s.selY, s.selW, s.selH = x1, y1, x2-x1, y2-y1

	case dragMoveSel:
		nx := clampF(s.origSelX+dx, 0, max(0, winW-s.origSelW))
		ny := clampF(s.origSelY+dy, 0, max(0, winH-s.origSelH))
		if allowEdgeSnap {
			if sx, gx, ok := s.snapMovedX(nx, s.origSelW, ny, ny+s.origSelH, winW); ok {
				nx = clampF(sx, 0, max(0, winW-s.origSelW))
				s.snapGuideX = append(s.snapGuideX, gx)
			}
			if sy, gy, ok := s.snapMovedY(ny, s.origSelH, nx, nx+s.origSelW, winH); ok {
				ny = clampF(sy, 0, max(0, winH-s.origSelH))
				s.snapGuideY = append(s.snapGuideY, gy)
			}
		}
		s.selX, s.selY = nx, ny

	case dragResizeSel:
		x, y, w, h := s.origSelX, s.origSelY, s.origSelW, s.origSelH
		const minSize float32 = 24
		if containsDir(s.resizeDir, 'e') {
			w = clampF(w+dx, minSize, winW-x)
		}
		if containsDir(s.resizeDir, 's') {
			h = clampF(h+dy, minSize, winH-y)
		}
		if containsDir(s.resizeDir, 'w') {
			nw := clampF(w-dx, minSize, x+w)
			x += w - nw
			w = nw
		}
		if containsDir(s.resizeDir, 'n') {
			nh := clampF(h-dy, minSize, y+h)
			y += h - nh
			h = nh
		}
		if allowEdgeSnap {
			if containsDir(s.resizeDir, 'e') {
				if sx, ok := s.snapXEdge(x+w, y, y+h, winW); ok && sx-x >= minSize && sx <= winW {
					w = sx - x
					s.snapGuideX = append(s.snapGuideX, sx)
				}
			} else if containsDir(s.resizeDir, 'w') {
				if sx, ok := s.snapXEdge(x, y, y+h, winW); ok && (x+w)-sx >= minSize && sx >= 0 {
					w = (x + w) - sx
					x = sx
					s.snapGuideX = append(s.snapGuideX, sx)
				}
			}
			if containsDir(s.resizeDir, 's') {
				if sy, ok := s.snapYEdge(y+h, x, x+w, winH); ok && sy-y >= minSize && sy <= winH {
					h = sy - y
					s.snapGuideY = append(s.snapGuideY, sy)
				}
			} else if containsDir(s.resizeDir, 'n') {
				if sy, ok := s.snapYEdge(y, x, x+w, winH); ok && (y+h)-sy >= minSize && sy >= 0 {
					h = (y + h) - sy
					y = sy
					s.snapGuideY = append(s.snapGuideY, sy)
				}
			}
		}
		s.selX, s.selY, s.selW, s.selH = x, y, w, h

	case dragDrawAnno:
		if s.draftAnno != nil {
			lx := clampF(mx-s.selX, 0, s.selW)
			ly := clampF(my-s.selY, 0, s.selH)
			if s.draftAnno.Tool == capture.ToolPen || s.draftAnno.Tool == capture.ToolHighlighter {
				pts := s.draftAnno.Points
				if len(pts) == 0 || math.Hypot(float64(lx-pts[len(pts)-1].X), float64(ly-pts[len(pts)-1].Y)) >= 2.0 {
					s.draftAnno.Points = append(s.draftAnno.Points, capture.Point{X: lx, Y: ly})
				}
			} else {
				s.draftAnno.X2 = lx
				s.draftAnno.Y2 = ly
			}
		}
	}
}

func (s *CaptureSession) paintScene(p *ui.Painter, r ui.Rect, t theme.Tokens) {
	if s.bgBmp != nil {
		p.Image(s.bgBmp, r, ui.FillBox)
	} else {
		p.Fill(r, t.WindowBg, 0)
	}

	dim := ui.RGBA(0, 0, 0, 0.36)
	if !s.hasSel || s.selW < 2 || s.selH < 2 {
		if s.windowSnap && s.hoveredWinIndex >= 0 && s.hoveredWinIndex < len(s.windows) {
			win := s.windows[s.hoveredWinIndex]
			wb := win.Bounds
			wx, wy, ww, wh := float32(wb.Min.X), float32(wb.Min.Y), float32(wb.Dx()), float32(wb.Dy())
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: wy}, dim, 0)
			p.Fill(ui.Rect{X: r.X, Y: wy + wh, W: r.W, H: max(0, r.H-(wy+wh))}, dim, 0)
			p.Fill(ui.Rect{X: r.X, Y: wy, W: wx, H: wh}, dim, 0)
			p.Fill(ui.Rect{X: wx + ww, Y: wy, W: max(0, r.W-(wx+ww)), H: wh}, dim, 0)

			box := ui.Rect{X: wx, Y: wy, W: ww, H: wh}
			p.Stroke(box, t.Accent, 0, 2)
			if win.Title != "" {
				sp := ui.Span{Text: win.Title, Size: 11, Weight: 600, Color: t.Text}
				tw, th := p.MeasureText(0, sp)
				pillW := min(ww, tw+20)
				pill := ui.Rect{X: wx + 8, Y: max(8, wy+8), W: pillW, H: th + 10}
				glass.Paint(p, pill, 10, glass.Glass{Style: glass.Regular})
				p.RichText(pill.X+10, pill.Y+5, pillW-20, sp)
			}
		} else {
			p.Fill(r, dim, 0)
		}
	} else {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: s.selY}, dim, 0)
		p.Fill(ui.Rect{X: r.X, Y: s.selY + s.selH, W: r.W, H: max(0, r.H-(s.selY+s.selH))}, dim, 0)
		p.Fill(ui.Rect{X: r.X, Y: s.selY, W: s.selX, H: s.selH}, dim, 0)
		p.Fill(ui.Rect{X: s.selX + s.selW, Y: s.selY, W: max(0, r.W-(s.selX+s.selW)), H: s.selH}, dim, 0)

		selBox := ui.Rect{X: s.selX, Y: s.selY, W: s.selW, H: s.selH}
		p.Clip(selBox, 0, func() {
			s.paintSpotlights(p, selBox)
			for _, a := range s.annotations {
				s.paintAnnotation(p, a, t)
			}
			if s.draftAnno != nil {
				s.paintAnnotation(p, *s.draftAnno, t)
			}
			s.paintOCRBoxes(p, t)
		})

		p.Stroke(selBox, t.Accent, 0, 1.5)
		if len(s.snapGuideX) > 0 || len(s.snapGuideY) > 0 {
			guideCol := t.Accent.Alpha(0.75)
			for _, gx := range s.snapGuideX {
				p.Fill(ui.Rect{X: gx - 0.5, Y: r.Y, W: 1, H: r.H}, guideCol, 0)
			}
			for _, gy := range s.snapGuideY {
				p.Fill(ui.Rect{X: r.X, Y: gy - 0.5, W: r.W, H: 1}, guideCol, 0)
			}
		}
		white := ui.Hex("#FFFFFF")
		activeHandle := s.hoveredHandle
		if s.drag == dragResizeSel {
			activeHandle = s.resizeDir
		}
		for _, h := range s.resizeHandles() {
			if h.dir == activeHandle {
				halo := ui.Rect{X: h.x - 9, Y: h.y - 9, W: 18, H: 18}
				p.Fill(halo, t.AccentSoft, 9)
				hr := ui.Rect{X: h.x - 6, Y: h.y - 6, W: 12, H: 12}
				p.Fill(hr, t.Accent, 6)
				p.Stroke(hr, white, 6, 2)
				continue
			}
			hr := ui.Rect{X: h.x - 4, Y: h.y - 4, W: 8, H: 8}
			p.Fill(hr, white, 2)
			p.Stroke(hr, t.Accent, 2, 1.5)
		}
	}

	if s.shouldShowLoupe() {
		s.paintLoupe(p, r, t)
	}
}

func (s *CaptureSession) shouldShowLoupe() bool {
	if !s.cursorSeen || s.activeTool != capture.ToolNone {
		return false
	}
	if s.drag == dragCreateSel || s.drag == dragResizeSel {
		return true
	}
	return s.canvasHovered && !s.hasSel
}

func (s *CaptureSession) paintAnnotation(p *ui.Painter, a capture.Annotation, t theme.Tokens) {
	col := ui.RGBA(a.Color.R, a.Color.G, a.Color.B, float32(a.Color.A)/255.0)
	ox, oy := s.selX, s.selY

	switch a.Tool {
	case capture.ToolRect:
		x1, y1 := min(a.X, a.X2), min(a.Y, a.Y2)
		w, h := absF(a.X2-a.X), absF(a.Y2-a.Y)
		p.Stroke(ui.Rect{X: ox + x1, Y: oy + y1, W: w, H: h}, col, 2, a.Stroke)

	case capture.ToolEllipse:
		x1, y1 := ox+min(a.X, a.X2), oy+min(a.Y, a.Y2)
		x2, y2 := ox+max(a.X, a.X2), oy+max(a.Y, a.Y2)
		rx, ry := (x2-x1)*0.5, (y2-y1)*0.5
		if rx < 1 || ry < 1 {
			return
		}
		cx, cy := (x1+x2)*0.5, (y1+y2)*0.5
		const k float32 = 0.55228475
		kx, ky := rx*k, ry*k
		path := (&ui.Path{}).
			MoveTo(cx, cy-ry).
			CubeTo(cx+kx, cy-ry, cx+rx, cy-ky, cx+rx, cy).
			CubeTo(cx+rx, cy+ky, cx+kx, cy+ry, cx, cy+ry).
			CubeTo(cx-kx, cy+ry, cx-rx, cy+ky, cx-rx, cy).
			CubeTo(cx-rx, cy-ky, cx-kx, cy-ry, cx, cy-ry).
			Close()
		p.StrokePath(path, a.Stroke, col)

	case capture.ToolPen:
		if len(a.Points) == 0 {
			return
		}
		if len(a.Points) == 1 {
			dot := (&ui.Path{}).Circle(ox+a.Points[0].X, oy+a.Points[0].Y, max(1, a.Stroke*0.5))
			p.FillPath(dot, col)
			return
		}
		path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin).MoveTo(ox+a.Points[0].X, oy+a.Points[0].Y)
		for _, pt := range a.Points[1:] {
			path.LineTo(ox+pt.X, oy+pt.Y)
		}
		p.StrokePath(path, a.Stroke, col)

	case capture.ToolHighlighter:
		if len(a.Points) == 0 {
			return
		}
		hiCol := ui.RGBA(a.Color.R, a.Color.G, a.Color.B, 0.36)
		hiWidth := max(10, a.Stroke*3.2)
		if len(a.Points) == 1 {
			dot := (&ui.Path{}).Circle(ox+a.Points[0].X, oy+a.Points[0].Y, hiWidth*0.5)
			p.FillPath(dot, hiCol)
			return
		}
		path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin).MoveTo(ox+a.Points[0].X, oy+a.Points[0].Y)
		for _, pt := range a.Points[1:] {
			path.LineTo(ox+pt.X, oy+pt.Y)
		}
		p.StrokePath(path, hiWidth, hiCol)

	case capture.ToolArrow:
		x1, y1 := ox+a.X, oy+a.Y
		x2, y2 := ox+a.X2, oy+a.Y2
		dx, dy := float64(x2-x1), float64(y2-y1)
		length := math.Hypot(dx, dy)
		if length < 1 {
			return
		}
		ux, uy := float32(dx/length), float32(dy/length)
		headLen := max(a.Stroke*4.2, 12)
		if headLen > float32(length)*0.65 {
			headLen = float32(length) * 0.65
		}
		headHalf := headLen * 0.48
		px, py := -uy, ux

		shaft := (&ui.Path{}).MoveTo(x1, y1).LineTo(x2-ux*(headLen*0.7), y2-uy*(headLen*0.7))
		p.StrokePath(shaft, a.Stroke, col)

		head := (&ui.Path{}).
			MoveTo(x2, y2).
			LineTo(x2-ux*headLen+px*headHalf, y2-uy*headLen+py*headHalf).
			LineTo(x2-ux*headLen-px*headHalf, y2-uy*headLen-py*headHalf).
			Close()
		p.FillPath(head, col)

	case capture.ToolMosaic:
		x1, y1 := min(a.X, a.X2), min(a.Y, a.Y2)
		w, h := absF(a.X2-a.X), absF(a.Y2-a.Y)
		if a.MosaicBlur {
			blurRect := ui.Rect{X: ox + x1, Y: oy + y1, W: w, H: h}
			alpha := float32(0.45 + 0.14*float64(max(1, a.Strength)))
			p.Fill(blurRect, ui.RGBA(235, 240, 248, min(0.82, alpha)), 4)
			p.Stroke(blurRect, ui.RGBA(255, 255, 255, 0.45), 4, 1)
			return
		}
		cell := float32(4 + max(1, a.Strength)*2)
		for cy := float32(0); cy < h; cy += cell {
			for cx := float32(0); cx < w; cx += cell {
				bw := min(cell, w-cx)
				bh := min(cell, h-cy)
				cellColor := ui.RGBA(48, 48, 54, 0.85)
				if s.snap != nil {
					pc, _ := capture.PixelAtLogical(s.snap, ox+x1+cx+bw/2, oy+y1+cy+bh/2)
					cellColor = ui.RGB(pc.R, pc.G, pc.B)
				}
				p.Fill(ui.Rect{X: ox + x1 + cx, Y: oy + y1 + cy, W: bw, H: bh}, cellColor, 0)
			}
		}

	case capture.ToolStep:
		cx, cy := ox+a.X, oy+a.Y
		outer := (&ui.Path{}).Circle(cx, cy, 11.5)
		inner := (&ui.Path{}).Circle(cx, cy, 10)
		p.FillPath(outer, ui.Hex("#FFFFFF"))
		p.FillPath(inner, col)
		sp := ui.Span{Text: fmt.Sprintf("%d", a.Step), Size: 11, Weight: 700, Color: ui.Hex("#FFFFFF")}
		tw, th := p.MeasureText(0, sp)
		p.RichText(cx-tw/2, cy-th/2, 0, sp)

	case capture.ToolText:
		if a.Text == "" {
			return
		}
		sp := ui.Span{Text: a.Text, Size: 12, Weight: 600, Color: col}
		tw, th := p.MeasureText(0, sp)
		box := ui.Rect{X: ox + a.X, Y: oy + a.Y, W: tw + 12, H: th + 8}
		p.Fill(box, t.WindowBg, 4)
		p.Stroke(box, col, 4, 1)
		p.RichText(box.X+6, box.Y+4, 0, sp)
	}
}

func (s *CaptureSession) paintLoupe(p *ui.Painter, bounds ui.Rect, t theme.Tokens) {
	const (
		boxW float32 = 104
		boxH float32 = 112
		grid float32 = 66
	)

	lx := s.cursorX + 18
	if lx+boxW+8 > bounds.W {
		lx = s.cursorX - boxW - 18
	}
	ly := s.cursorY - 8
	if ly+boxH+8 > bounds.H {
		ly = s.cursorY - boxH - 12
	}
	if ly < 8 {
		ly = 8
	}

	card := ui.Rect{X: lx, Y: ly, W: boxW, H: boxH}
	glass.Paint(p, card, 14, glass.Glass{Style: glass.Regular})

	viewRect := ui.Rect{X: lx + 6, Y: ly + 6, W: boxW - 12, H: grid}
	p.Fill(viewRect, ui.Hex("#111113"), 8)

	if s.loupeBmp != nil && s.snap != nil {
		scale := float32(s.snap.Scale)
		if scale <= 0 {
			scale = 1
		}
		px := s.cursorX * scale
		py := s.cursorY * scale
		src := ui.Rect{X: px - 5.5, Y: py - 5.5, W: 11, H: 11}
		p.Clip(viewRect, 8, func() {
			p.ImageRegion(s.loupeBmp, src, viewRect, ui.ImageOptions{})
		})
	}

	cx := viewRect.X + viewRect.W/2
	cy := viewRect.Y + viewRect.H/2
	cellW := viewRect.W / 11
	cellH := viewRect.H / 11
	p.Line(viewRect.X, cy, viewRect.X+viewRect.W, cy, 1, t.Accent.Alpha(0.55))
	p.Line(cx, viewRect.Y, cx, viewRect.Y+viewRect.H, 1, t.Accent.Alpha(0.55))
	p.Stroke(ui.Rect{X: cx - cellW/2, Y: cy - cellH/2, W: cellW, H: cellH}, t.Accent, 0, 1.5)
	p.Stroke(viewRect, t.GlassRim, 8, 1)

	sampleCol, hex := capture.PixelAtLogical(s.snap, s.cursorX, s.cursorY)
	swatch := ui.Rect{X: lx + 6, Y: ly + 78, W: 10, H: 10}
	p.Fill(swatch, ui.RGB(sampleCol.R, sampleCol.G, sampleCol.B), 2)
	p.Stroke(swatch, t.BorderStrong, 2, 1)

	p.RichText(lx+20, ly+76, 0, ui.Span{Text: hex, Size: 10.5, Weight: 600, Color: t.Text})
	coords := fmt.Sprintf("%d, %d  [C]", int(s.cursorX), int(s.cursorY))
	p.RichText(lx+6, ly+94, 0, ui.Span{Text: coords, Size: 9.5, Color: t.TextMuted})
}

func (s *CaptureSession) renderSizeBadge(c *ui.Context, t theme.Tokens) {
	top := s.selY - 30
	if top < 8 {
		top = s.selY + 8
	}
	badgeText := fmt.Sprintf("%d × %d", int(math.Round(float64(s.selW))), int(math.Round(float64(s.selH))))
	ui.Box(c.Key("sel-size-badge")).
		Absolute().
		Left(s.selX).
		Top(top).
		Padding(4, 10).
		Radius(12).
		Material(glass.Glass{Style: glass.Regular}).
		IgnoreInput(true).
		Children(func() {
			ui.Text(c, badgeText).FontSize(11).Bold().TextColor(t.Text)
		})
}

func (s *CaptureSession) renderTextPrompt(c *ui.Context, t theme.Tokens, winW, winH float32) {
	px := clampF(s.selX+s.textX, 8, max(8, winW-220))
	py := clampF(s.selY+s.textY, 8, max(8, winH-48))
	ui.Row(c.Key("text-anno-prompt")).
		Absolute().
		Left(px).
		Top(py).
		Padding(6, 8).
		Gap(6).
		Radius(14).
		Material(glass.Glass{Style: glass.Regular}).
		AlignItems(ui.Center).
		Children(func() {
			inp := ui.TextInput(c.Key("text-anno-input"), &s.textDraft).
				Width(140).
				AutoFocus()
			if inp.Submitted() {
				s.commitTextAnnotation()
			}
			if glassPillButton(c, t, "text-anno-ok", "确定", nil, false, true).Clicked() {
				s.commitTextAnnotation()
			}
		})
}

func (s *CaptureSession) commitTextAnnotation() {
	if s.textDraft != "" {
		s.annotations = append(s.annotations, capture.Annotation{
			Tool:  capture.ToolText,
			X:     s.textX,
			Y:     s.textY,
			Text:  s.textDraft,
			Color: annotationPalette[s.annoColorIdx].Color,
		})
		s.redoStack = nil
	}
	s.textEditing = false
	s.textDraft = ""
}

func (s *CaptureSession) renderFloatingToolbar(c *ui.Context, t theme.Tokens, winW, winH float32) {
	const (
		barW float32 = 636
		barH float32 = 42
	)
	subBarH := float32(0)
	if s.activeTool != capture.ToolNone {
		subBarH = 38
	}

	top := s.selY + s.selH + 10
	if top+barH+subBarH+12 > winH {
		if s.selY-(barH+subBarH+14) >= 8 {
			top = s.selY - barH - subBarH - 10
		} else {
			top = max(8, s.selY+s.selH-barH-subBarH-10)
		}
	}
	left := clampF(s.selX+s.selW-barW, 10, max(10, winW-barW-10))

	ui.Column(c.Key("capture-hud-bar")).
		Absolute().
		Left(left).
		Top(top).
		Gap(6).
		AlignItems(ui.End).
		Children(func() {
			if s.activeTool != capture.ToolNone {
				s.renderSubToolbar(c, t)
			}

			ui.Row(c.Key("capture-mainbar")).
				Height(barH).
				Padding(0, 7).
				Gap(3).
				Radius(21).
				Material(glass.Glass{Style: glass.Regular}).
				AlignItems(ui.Center).
				Children(func() {
					tools := []struct {
						Tool    capture.Tool
						Label   string
						Tooltip string
						Icon    *ui.SVG
					}{
						{capture.ToolRect, "框", "矩形标注", iconRect},
						{capture.ToolEllipse, "圆", "椭圆标注", iconEllipse},
						{capture.ToolArrow, "箭", "箭头标注", iconArrow},
						{capture.ToolPen, "笔", "画笔涂鸦", iconPen},
						{capture.ToolHighlighter, "荧光", "荧光笔高亮", iconHighlighter},
						{capture.ToolSpotlight, "聚光", "聚光灯聚焦", iconSpotlight},
						{capture.ToolMosaic, "码", "马赛克/高斯模糊", iconMosaic},
						{capture.ToolStep, "①", "序号标记", iconStep},
						{capture.ToolText, "T", "文字批注", iconText},
					}
					for _, item := range tools {
						active := s.activeTool == item.Tool
						hudToolButton(c, t, "tool-"+item.Label, item.Label, item.Tooltip, item.Icon, active, func() {
							if s.activeTool == item.Tool {
								s.activeTool = capture.ToolNone
							} else {
								s.activeTool = item.Tool
							}
						})
					}

					ui.Box(c).Size(1, 18).MarginX(3).Background(t.BorderStrong)

					s.ocrMu.Lock()
					ocrActive := s.ocrBusy || s.ocrResult != nil || s.ocrErr != ""
					s.ocrMu.Unlock()
					hudToolButton(c, t, "act-ocr", "OCR", "文字识别 PP-OCRv6 (O)", iconOCR, ocrActive, func() {
						if ocrActive {
							s.clearOCR()
						} else {
							s.startOCR()
						}
					})
					hudToolButton(c, t, "act-scroll", "长图", "滚动长截图", iconScroll, false, func() {
						s.commitScroll()
					})
					hudToolButton(c, t, "act-pin", "贴图", "贴图置顶", iconPin, false, func() {
						s.commitPin()
					})

					ui.Box(c).Size(1, 18).MarginX(3).Background(t.BorderStrong)

					hudToolButtonEnabled(c, t, "act-undo", "撤回", "撤回 (⌘Z)", iconUndo, false, len(s.annotations) > 0, func() {
						s.undoAnnotation()
					})
					hudToolButtonEnabled(c, t, "act-redo", "重做", "重做 (⇧⌘Z)", iconRedo, false, len(s.redoStack) > 0, func() {
						s.redoAnnotation()
					})
					hudToolButton(c, t, "act-save", "保存", "保存 (⌘S)", iconSave, false, func() {
						s.commitSave()
					})

					copyBtn := ui.ButtonBase(c.Key("act-copy")).
						Height(30).
						Padding(0, 12).
						Radius(15).
						Material(glass.Glass{Interactive: true, Tint: t.Accent}).
						Center().
						Label("复制").
						Tooltip("复制到剪贴板 (↵)").
						Cursor(ui.CursorPointer)
					copyBtn.Children(func() {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							renderKubaiIconHover(c, "hud-act-copy", iconCopy, 13, t.AccentFg, copyBtn.Hovered())
							ui.Text(c, "复制").FontSize(11.5).Bold().TextColor(t.AccentFg)
						})
					})
					if copyBtn.Clicked() {
						s.commitCopy()
					}

					hudToolButton(c, t, "act-close", "关闭", "关闭截图 (Esc)", iconClose, false, func() {
						s.Close()
					})
				})
		})
}

func (s *CaptureSession) renderSubToolbar(c *ui.Context, t theme.Tokens) {
	ui.Row(c.Key("anno-subbar")).
		Height(32).
		Padding(0, 10).
		Gap(8).
		Radius(16).
		Material(glass.Glass{Style: glass.Regular}).
		AlignItems(ui.Center).
		Children(func() {
			if s.activeTool == capture.ToolSpotlight {
				ui.Text(c, "拖动框选重点聚焦区，其余区域自动压暗").FontSize(11.5).TextColor(t.TextSecondary)
				return
			}
			if s.activeTool == capture.ToolMosaic {
				for _, opt := range []struct {
					label string
					blur  bool
					tip   string
				}{
					{"像素码", false, "方格马赛克遮挡"},
					{"高斯模糊", true, "平滑高斯模糊遮挡"},
				} {
					active := s.mosaicBlur == opt.blur
					btn := ui.ButtonBase(c.Key("mosaic-mode-" + opt.label)).
						Height(22).
						Padding(0, 8).
						Radius(11).
						Center().
						Label(opt.label).
						Tooltip(opt.tip).
						Cursor(ui.CursorPointer)
					fg := t.TextSecondary
					if active {
						fg = t.AccentFg
						btn.Material(glass.Glass{Interactive: true, Tint: t.Accent})
					} else if btn.Hovered() {
						fg = t.Text
						btn.Background(t.HoverBg)
					}
					btn.Children(func() {
						ui.Text(c, opt.label).FontSize(11).TextColor(fg)
					})
					if btn.Clicked() {
						s.mosaicBlur = opt.blur
					}
				}

				ui.Box(c).Size(1, 14).Background(t.BorderStrong)

				for _, lvl := range []struct {
					val   int
					label string
				}{
					{1, "轻"},
					{2, "中"},
					{3, "强"},
				} {
					active := s.mosaicStrength == lvl.val
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("mosaic-str-%d", lvl.val))).
						Height(22).
						Padding(0, 7).
						Radius(11).
						Center().
						Label("强度 " + lvl.label).
						Tooltip("打码强度：" + lvl.label).
						Cursor(ui.CursorPointer)
					fg := t.TextSecondary
					if active {
						fg = t.AccentFg
						btn.Material(glass.Glass{Interactive: true, Tint: t.Accent})
					} else if btn.Hovered() {
						fg = t.Text
						btn.Background(t.HoverBg)
					}
					btn.Children(func() {
						ui.Text(c, lvl.label).FontSize(11).TextColor(fg)
					})
					if btn.Clicked() {
						s.mosaicStrength = lvl.val
					}
				}
				return
			}

			for idx, sw := range annotationPalette {
				bCol := t.GlassRim
				if idx == s.annoColorIdx {
					bCol = t.Accent
				}
				dot := ui.ButtonBase(c.Key(fmt.Sprintf("col-%d", idx))).
					Size(16, 16).
					Radius(8).
					Border(2, bCol).
					Background(ui.RGB(sw.Color.R, sw.Color.G, sw.Color.B)).
					Label("颜色 " + sw.Name).
					Tooltip("颜色 · " + sw.Name).
					Cursor(ui.CursorPointer)
				if dot.Clicked() {
					s.annoColorIdx = idx
				}
			}

			ui.Box(c).Size(1, 14).Background(t.BorderStrong)

			for _, sw := range strokeOptions {
				active := s.annoStroke == sw
				var tint ui.Color
				if active {
					tint = t.AccentSoft
				}
				btn := ui.ButtonBase(c.Key(fmt.Sprintf("stroke-%.0f", sw))).
					Size(24, 22).
					Radius(11).
					Center().
					Material(glass.Glass{Interactive: true, Tint: tint}).
					Label(fmt.Sprintf("线宽 %.0f", sw)).
					Tooltip(fmt.Sprintf("线宽 %.0fpx", sw)).
					Cursor(ui.CursorPointer)
				btn.Children(func() {
					sz := sw + 2
					dotCol := t.TextSecondary
					if active {
						dotCol = t.Accent
					}
					ui.Box(c).Size(sz, sz).Radius(sz / 2).Background(dotCol)
				})
				if btn.Clicked() {
					s.annoStroke = sw
				}
			}
		})
}

func (s *CaptureSession) undoAnnotation() {
	if len(s.annotations) > 0 {
		last := s.annotations[len(s.annotations)-1]
		s.annotations = s.annotations[:len(s.annotations)-1]
		s.redoStack = append(s.redoStack, last)
	}
}

func (s *CaptureSession) redoAnnotation() {
	if len(s.redoStack) > 0 {
		last := s.redoStack[len(s.redoStack)-1]
		s.redoStack = s.redoStack[:len(s.redoStack)-1]
		s.annotations = append(s.annotations, last)
	}
}

func (s *CaptureSession) hasOCROverlay() bool {
	s.ocrMu.Lock()
	defer s.ocrMu.Unlock()
	return s.ocrBusy || s.ocrResult != nil || s.ocrErr != ""
}

func (s *CaptureSession) cancelOCR() {
	s.ocrMu.Lock()
	cancel := s.ocrCancel
	s.ocrCancel = nil
	s.ocrBusy = false
	s.ocrMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *CaptureSession) clearOCR() {
	s.ocrMu.Lock()
	cancel := s.ocrCancel
	s.ocrCancel = nil
	s.ocrBusy = false
	s.ocrStage = ""
	s.ocrProgress = 0
	s.ocrErr = ""
	s.ocrResult = nil
	s.ocrScale = 0
	s.ocrToast = ""
	s.ocrMu.Unlock()
	s.ocrHoverIdx = -1
	if cancel != nil {
		cancel()
	}
}

func (s *CaptureSession) startOCR() {
	if s.cb.OnRecognize == nil || !s.hasSel {
		return
	}
	s.clearOCR()

	img, _ := s.exportCropped()
	scale := 1.0
	if s.snap != nil && s.snap.Scale > 0 {
		scale = s.snap.Scale
	} else if rect := s.logicalRect(); rect.Dx() > 0 && img != nil {
		scale = float64(img.Bounds().Dx()) / float64(rect.Dx())
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.ocrMu.Lock()
	s.ocrBusy = true
	s.ocrStage = "正在准备 PP-OCRv6"
	s.ocrProgress = 0
	s.ocrScale = scale
	s.ocrCancel = cancel
	s.ocrMu.Unlock()

	refresh := func() {
		if s.win != nil && !s.win.IsDestroyed() {
			s.win.Update(func() {})
		}
	}
	refresh()

	go func() {
		res, err := s.cb.OnRecognize(ctx, img, func(stage string, pct float64) {
			s.ocrMu.Lock()
			if s.ocrBusy {
				s.ocrStage = stage
				s.ocrProgress = pct
			}
			s.ocrMu.Unlock()
			refresh()
		})
		if ctx.Err() != nil {
			return
		}
		s.ocrMu.Lock()
		s.ocrBusy = false
		s.ocrCancel = nil
		if err != nil {
			s.ocrErr = err.Error()
		} else {
			if res == nil {
				res = &ocr.Result{}
			}
			s.ocrResult = res
		}
		s.ocrMu.Unlock()
		refresh()
	}()
}

func (s *CaptureSession) ocrLineRect(ln ocr.TextLine, scale float64) ui.Rect {
	if scale <= 0 {
		scale = 1
	}
	return ui.Rect{
		X: s.selX + float32(ln.Box.Min.X)/float32(scale),
		Y: s.selY + float32(ln.Box.Min.Y)/float32(scale),
		W: float32(ln.Box.Dx()) / float32(scale),
		H: float32(ln.Box.Dy()) / float32(scale),
	}
}

func (s *CaptureSession) hitOCRLine(x, y float32) int {
	idx, _, ok := s.hitOCRLineDetail(x, y)
	if !ok {
		return -1
	}
	return idx
}

func (s *CaptureSession) hitOCRLineDetail(x, y float32) (int, ocr.TextLine, bool) {
	s.ocrMu.Lock()
	res := s.ocrResult
	scale := s.ocrScale
	s.ocrMu.Unlock()
	if res == nil || len(res.Lines) == 0 {
		return -1, ocr.TextLine{}, false
	}
	for i, ln := range res.Lines {
		r := s.ocrLineRect(ln, scale)
		if x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H {
			return i, ln, true
		}
	}
	return -1, ocr.TextLine{}, false
}

func (s *CaptureSession) paintSpotlights(p *ui.Painter, selBox ui.Rect) {
	var spots []ui.Rect
	addSpot := func(a capture.Annotation) {
		if a.Tool != capture.ToolSpotlight {
			return
		}
		x1 := s.selX + min(a.X, a.X2)
		y1 := s.selY + min(a.Y, a.Y2)
		w := absF(a.X2 - a.X)
		h := absF(a.Y2 - a.Y)
		if w >= 4 && h >= 4 {
			spots = append(spots, ui.Rect{X: x1, Y: y1, W: w, H: h})
		}
	}
	for _, a := range s.annotations {
		addSpot(a)
	}
	if s.draftAnno != nil {
		addSpot(*s.draftAnno)
	}
	if len(spots) == 0 {
		return
	}

	dimCol := ui.RGBA(0, 0, 0, 0.52)
	primary := spots[0]
	topH := max(0, primary.Y-selBox.Y)
	botY := primary.Y + primary.H
	botH := max(0, selBox.Y+selBox.H-botY)
	leftW := max(0, primary.X-selBox.X)
	rightX := primary.X + primary.W
	rightW := max(0, selBox.X+selBox.W-rightX)

	if topH > 0 {
		p.Fill(ui.Rect{X: selBox.X, Y: selBox.Y, W: selBox.W, H: topH}, dimCol, 0)
	}
	if botH > 0 {
		p.Fill(ui.Rect{X: selBox.X, Y: botY, W: selBox.W, H: botH}, dimCol, 0)
	}
	if leftW > 0 {
		p.Fill(ui.Rect{X: selBox.X, Y: primary.Y, W: leftW, H: primary.H}, dimCol, 0)
	}
	if rightW > 0 {
		p.Fill(ui.Rect{X: rightX, Y: primary.Y, W: rightW, H: primary.H}, dimCol, 0)
	}
	rim := ui.RGBA(255, 255, 255, 0.85)
	for _, sp := range spots {
		p.Stroke(sp, rim, 2, 1.5)
	}
}

func (s *CaptureSession) paintOCRBoxes(p *ui.Painter, t theme.Tokens) {
	s.ocrMu.Lock()
	res := s.ocrResult
	scale := s.ocrScale
	s.ocrMu.Unlock()
	if res == nil || len(res.Lines) == 0 {
		return
	}
	for i, ln := range res.Lines {
		box := s.ocrLineRect(ln, scale)
		fillCol := ui.RGBA(t.Accent.R, t.Accent.G, t.Accent.B, 0.14)
		strokeCol := ui.RGBA(t.Accent.R, t.Accent.G, t.Accent.B, 0.55)
		strokeW := float32(1)
		if i == s.ocrHoverIdx {
			fillCol = ui.RGBA(t.Accent.R, t.Accent.G, t.Accent.B, 0.28)
			strokeCol = t.Accent
			strokeW = 1.6
		}
		p.Fill(box, fillCol, 3)
		p.Stroke(box, strokeCol, 3, strokeW)
	}
}

func (s *CaptureSession) renderOCROverlay(c *ui.Context, t theme.Tokens, winW, winH float32) {
	s.ocrMu.Lock()
	busy := s.ocrBusy
	stage := s.ocrStage
	pct := s.ocrProgress
	errMsg := s.ocrErr
	res := s.ocrResult
	toast := s.ocrToast
	toastAt := s.ocrToastAt
	s.ocrMu.Unlock()

	if !busy && errMsg == "" && res == nil {
		return
	}
	if toast != "" && time.Since(toastAt) > 2*time.Second {
		toast = ""
	}

	const panelW float32 = 300
	left := s.selX + s.selW + 12
	if left+panelW > winW-10 {
		left = s.selX - panelW - 12
	}
	if left < 10 {
		left = clampF(s.selX+s.selW-panelW, 10, max(10, winW-panelW-10))
	}
	top := clampF(s.selY, 10, max(10, winH-280))

	if busy {
		label := stage
		if pct > 0 && pct < 1 {
			label = fmt.Sprintf("%s %.0f%%", stage, pct*100)
		}
		ui.Row(c.Key("ocr-progress-card")).
			Absolute().
			Left(left).
			Top(top).
			Padding(8, 12).
			Gap(8).
			Radius(14).
			Material(glass.Glass{Style: glass.Regular}).
			AlignItems(ui.Center).
			Children(func() {
				ui.Text(c, label).FontSize(11.5).TextColor(t.Text)
				hudToolButton(c, t, "ocr-abort", "停止", "取消识别", iconClose, false, func() {
					s.clearOCR()
				})
			})
		return
	}

	if errMsg != "" {
		ui.Column(c.Key("ocr-error-card")).
			Absolute().
			Left(left).
			Top(top).
			Width(panelW).
			Padding(12).
			Gap(8).
			Radius(14).
			Material(glass.Glass{Style: glass.Regular}).
			Children(func() {
				ui.Text(c, "PP-OCRv6 识别失败").FontSize(12.5).Bold().TextColor(t.Danger)
				ui.Text(c, errMsg).FontSize(11).TextColor(t.TextSecondary)
				ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
					if glassPillButton(c, t, "ocr-close-err", "关闭", nil, false, false).Clicked() {
						s.clearOCR()
					}
					if glassPillButton(c, t, "ocr-retry", "重试", nil, false, true).Clicked() {
						s.startOCR()
					}
				})
			})
		return
	}

	ui.Column(c.Key("ocr-result-card")).
		Absolute().
		Left(left).
		Top(top).
		Width(panelW).
		MaxHeight(260).
		Padding(12).
		Gap(8).
		Radius(14).
		Material(glass.Glass{Style: glass.Regular}).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				title := fmt.Sprintf("文字识别 · %d 行", len(res.Lines))
				if toast != "" {
					title = toast
				}
				titleCol := t.Text
				if toast != "" {
					titleCol = t.Accent
				}
				ui.Text(c, title).FontSize(12).Bold().TextColor(titleCol).Grow(1)
				hudToolButton(c, t, "ocr-panel-close", "收起", "关闭识别面板 (Esc)", iconClose, false, func() {
					s.clearOCR()
				})
			})

			body := res.FullText
			if body == "" {
				body = "未在选区内识别到文字"
			}
			ui.Scroll(c.Key("ocr-result-scroll")).
				FillWidth().
				MaxHeight(150).
				Padding(8).
				Radius(8).
				Background(ui.RGBA(0, 0, 0, 0.08)).
				Children(func() {
					ui.Text(c, body).FontSize(11.5).TextColor(t.Text)
				})

			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "点击原图蓝框可复制单行").FontSize(10.5).TextColor(t.TextMuted).Grow(1)
				if glassPillButton(c, t, "ocr-copy-all", "复制全部", iconCopy, false, true).Clicked() && res.FullText != "" {
					if s.cb.OnCopyText != nil {
						s.cb.OnCopyText(res.FullText)
					}
					s.ocrMu.Lock()
					s.ocrToast = "已复制全部文字"
					s.ocrToastAt = time.Now()
					s.ocrMu.Unlock()
				}
			})
		})
}

func hudToolButtonEnabled(
	c *ui.Context,
	t theme.Tokens,
	key, label, tooltip string,
	ic *ui.SVG,
	active, enabled bool,
	onClick func(),
) bool {
	if tooltip == "" {
		tooltip = label
	}
	fg := t.TextSecondary
	btn := ui.ButtonBase(c.Key(key)).
		Height(30).
		Padding(0, 7).
		Radius(15).
		Center().
		Disabled(!enabled).
		Label(label).
		Tooltip(tooltip)
	if !enabled {
		fg = t.TextMuted
		btn.Opacity(0.38)
	} else {
		btn.Cursor(ui.CursorPointer)
		if active {
			fg = t.AccentFg
			btn.Material(glass.Glass{Interactive: true, Tint: t.Accent})
		} else if btn.Hovered() {
			fg = t.Text
			btn.Background(t.HoverBg)
		}
	}
	btn.Children(func() {
		if ic != nil {
			renderKubaiIconHover(c, "hud-"+key, ic, 15, fg, enabled && btn.Hovered())
		} else {
			ui.Text(c, label).FontSize(11.5).TextColor(fg)
		}
	})
	if enabled && btn.Clicked() && onClick != nil {
		onClick()
	}
	return enabled && btn.Hovered()
}

func hudToolButton(
	c *ui.Context,
	t theme.Tokens,
	key, label, tooltip string,
	ic *ui.SVG,
	active bool,
	onClick func(),
) bool {
	if tooltip == "" {
		tooltip = label
	}
	fg := t.TextSecondary
	btn := ui.ButtonBase(c.Key(key)).
		Height(30).
		Padding(0, 7).
		Radius(15).
		Center().
		Label(label).
		Tooltip(tooltip).
		Cursor(ui.CursorPointer)
	if active {
		fg = t.AccentFg
		btn.Material(glass.Glass{Interactive: true, Tint: t.Accent})
	} else if btn.Hovered() {
		fg = t.Text
		btn.Background(t.HoverBg)
	}
	btn.Children(func() {
		if ic != nil {
			renderKubaiIconHover(c, "hud-"+key, ic, 15, fg, btn.Hovered())
		} else {
			ui.Text(c, label).FontSize(11.5).TextColor(fg)
		}
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn.Hovered()
}

func (s *CaptureSession) exportCropped() (*image.NRGBA, string) {
	rect := s.logicalRect()
	cropped := capture.CropLogical(s.snap, rect)
	scale := 1.0
	if s.snap != nil && s.snap.Scale > 0 {
		scale = s.snap.Scale
	}
	finalImg := capture.RenderAnnotated(cropped, scale, s.annotations)
	dims := fmt.Sprintf("%d × %d", rect.Dx(), rect.Dy())
	return finalImg, dims
}

func (s *CaptureSession) commitCopy() {
	img, dims := s.exportCropped()
	s.Close()
	if s.cb.OnCopyImage != nil {
		s.cb.OnCopyImage(img, dims)
	}
}

func (s *CaptureSession) commitSave() {
	img, dims := s.exportCropped()
	s.Close()
	if s.cb.OnSaveImage != nil {
		s.cb.OnSaveImage(img, dims)
	}
}

func (s *CaptureSession) commitPin() {
	img, dims := s.exportCropped()
	screenX, screenY := int(s.selX), int(s.selY)
	if s.snap != nil {
		screenX += s.snap.Bounds.X
		screenY += s.snap.Bounds.Y
	}
	s.Close()
	if s.cb.OnPinImage != nil {
		s.cb.OnPinImage(img, dims, screenX, screenY)
	}
}

func (s *CaptureSession) commitScroll() {
	sel := s.logicalRect()
	s.Close()
	if s.cb.OnStartScroll != nil {
		s.cb.OnStartScroll(sel)
	}
}

const (
	windowProximitySnapPx float32 = 18
	edgeSnapThresholdPx   float32 = 8
)

func (s *CaptureSession) findWindowIndexAt(x, y float32) int {
	pt := image.Pt(int(math.Round(float64(x))), int(math.Round(float64(y))))
	for i, w := range s.windows {
		if pt.In(w.Bounds) {
			return i
		}
	}

	bestIdx := -1
	bestDist := windowProximitySnapPx + 0.001
	for i, w := range s.windows {
		dx := float32(0)
		if x < float32(w.Bounds.Min.X) {
			dx = float32(w.Bounds.Min.X) - x
		} else if x > float32(w.Bounds.Max.X) {
			dx = x - float32(w.Bounds.Max.X)
		}
		dy := float32(0)
		if y < float32(w.Bounds.Min.Y) {
			dy = float32(w.Bounds.Min.Y) - y
		} else if y > float32(w.Bounds.Max.Y) {
			dy = y - float32(w.Bounds.Max.Y)
		}
		dist := float32(math.Hypot(float64(dx), float64(dy)))
		if dist < bestDist {
			bestDist = dist
			bestIdx = i
		}
	}
	return bestIdx
}

func (s *CaptureSession) snapXEdge(val, minY, maxY, winW float32) (float32, bool) {
	bestVal := val
	bestDist := edgeSnapThresholdPx + 0.001
	found := false

	check := func(cand float32) {
		d := float32(math.Abs(float64(val - cand)))
		if d < bestDist {
			bestDist = d
			bestVal = cand
			found = true
		}
	}

	check(0)
	check(winW)
	for _, w := range s.windows {
		if float32(w.Bounds.Max.Y) < minY-32 || float32(w.Bounds.Min.Y) > maxY+32 {
			continue
		}
		check(float32(w.Bounds.Min.X))
		check(float32(w.Bounds.Max.X))
	}
	return bestVal, found
}

func (s *CaptureSession) snapYEdge(val, minX, maxX, winH float32) (float32, bool) {
	bestVal := val
	bestDist := edgeSnapThresholdPx + 0.001
	found := false

	check := func(cand float32) {
		d := float32(math.Abs(float64(val - cand)))
		if d < bestDist {
			bestDist = d
			bestVal = cand
			found = true
		}
	}

	check(0)
	check(winH)
	for _, w := range s.windows {
		if float32(w.Bounds.Max.X) < minX-32 || float32(w.Bounds.Min.X) > maxX+32 {
			continue
		}
		check(float32(w.Bounds.Min.Y))
		check(float32(w.Bounds.Max.Y))
	}
	return bestVal, found
}

func (s *CaptureSession) snapMovedX(x, w, minY, maxY, winW float32) (newX, guideX float32, ok bool) {
	lx, okL := s.snapXEdge(x, minY, maxY, winW)
	rx, okR := s.snapXEdge(x+w, minY, maxY, winW)
	switch {
	case okL && okR:
		if math.Abs(float64(lx-x)) <= math.Abs(float64(rx-(x+w))) {
			return lx, lx, true
		}
		return rx - w, rx, true
	case okL:
		return lx, lx, true
	case okR:
		return rx - w, rx, true
	default:
		return x, 0, false
	}
}

func (s *CaptureSession) snapMovedY(y, h, minX, maxX, winH float32) (newY, guideY float32, ok bool) {
	ty, okT := s.snapYEdge(y, minX, maxX, winH)
	by, okB := s.snapYEdge(y+h, minX, maxX, winH)
	switch {
	case okT && okB:
		if math.Abs(float64(ty-y)) <= math.Abs(float64(by-(y+h))) {
			return ty, ty, true
		}
		return by - h, by, true
	case okT:
		return ty, ty, true
	case okB:
		return by - h, by, true
	default:
		return y, 0, false
	}
}

func (s *CaptureSession) logicalRect() image.Rectangle {
	return image.Rect(
		int(math.Round(float64(s.selX))),
		int(math.Round(float64(s.selY))),
		int(math.Round(float64(s.selX+s.selW))),
		int(math.Round(float64(s.selY+s.selH))),
	)
}

type handlePt struct {
	dir string
	x   float32
	y   float32
}

func (s *CaptureSession) resizeHandles() [8]handlePt {
	mx := s.selX + s.selW/2
	my := s.selY + s.selH/2
	rx := s.selX + s.selW
	by := s.selY + s.selH
	return [8]handlePt{
		{"nw", s.selX, s.selY},
		{"n", mx, s.selY},
		{"ne", rx, s.selY},
		{"w", s.selX, my},
		{"e", rx, my},
		{"sw", s.selX, by},
		{"s", mx, by},
		{"se", rx, by},
	}
}

func (s *CaptureSession) hitResizeHandle(x, y float32) string {
	const hitR float32 = 10
	for _, h := range s.resizeHandles() {
		if absF(x-h.x) <= hitR && absF(y-h.y) <= hitR {
			return h.dir
		}
	}
	return ""
}

func (s *CaptureSession) pointInSel(x, y float32) bool {
	return x >= s.selX && x <= s.selX+s.selW && y >= s.selY && y <= s.selY+s.selH
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func containsDir(dir string, ch byte) bool {
	for i := 0; i < len(dir); i++ {
		if dir[i] == ch {
			return true
		}
	}
	return false
}
