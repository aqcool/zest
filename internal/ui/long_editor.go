package zestui

import (
	"context"
	"fmt"
	"image"
	"image/draw"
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

// ImageEditorCallbacks 定义长图/贴图编辑器导出、OCR 识别与关闭时的外部回调。
type ImageEditorCallbacks struct {
	OnCopyImage func(img *image.NRGBA, dims string)
	OnSaveImage func(img *image.NRGBA, dims string)
	OnPinImage  func(img *image.NRGBA, title string)
	OnCopyText  func(text string)
	OnRecognize func(ctx context.Context, img *image.NRGBA, onProgress func(stage string, pct float64)) (*ocr.Result, error)
	OnClosed    func()
}

type cropSnapshot struct {
	baseImg     *image.NRGBA
	annotations []capture.Annotation
}

// ImageEditorSession 管理支持滚动纵览、缩放、自由裁剪、全套标注与 PP-OCRv6 识字的长图/贴图编辑窗。
type ImageEditorSession struct {
	state        *AppState
	win          *mygo.Window
	title        string
	displayScale float64
	cb           ImageEditorCallbacks

	baseImg *image.NRGBA
	bmp     *ui.Bitmap

	zoom       float64
	autoFitSet bool
	scrollX    float32
	scrollY    float32
	lastViewW  float32
	lastViewH  float32

	cropMode     bool
	cropX, cropY float32
	cropW, cropH float32
	cropHandle   string
	cropDragDir  string
	cropDragOrig [4]float32
	cropDragPt   [2]float32
	cropUndo     []cropSnapshot

	activeTool     capture.Tool
	annoColorIdx   int
	annoStroke     float32
	mosaicBlur     bool
	mosaicStrength int
	annotations    []capture.Annotation
	redoStack      []capture.Annotation
	draftAnno      *capture.Annotation
	drawingAnno    bool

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
	ocrToast    string
	ocrToastAt  time.Time
	ocrCancel   context.CancelFunc

	closed bool
}

// NewImageEditorSession 初始化长图/贴图编辑器会话。
func NewImageEditorSession(
	state *AppState,
	img *image.NRGBA,
	title string,
	displayScale float64,
	cb ImageEditorCallbacks,
) *ImageEditorSession {
	if displayScale <= 0 {
		displayScale = 1
	}
	normalized := cloneOriginNRGBA(img)
	var bmp *ui.Bitmap
	if normalized != nil {
		bmp = ui.NewBitmap(normalized)
	}
	return &ImageEditorSession{
		state:          state,
		title:          title,
		displayScale:   displayScale,
		cb:             cb,
		baseImg:        normalized,
		bmp:            bmp,
		zoom:           1.0,
		annoStroke:     2,
		mosaicStrength: 2,
		cropW:          float32(normalized.Bounds().Dx()) / float32(displayScale),
		cropH:          float32(normalized.Bounds().Dy()) / float32(displayScale),
	}
}

// InitialWindowSize 返回适配屏幕工作区的推荐编辑窗初始逻辑尺寸。
func (s *ImageEditorSession) InitialWindowSize(maxW, maxH int) (int, int) {
	if maxW <= 0 {
		maxW = 1040
	}
	if maxH <= 0 {
		maxH = 760
	}
	natW, natH := s.naturalLogicalSize()
	winW := max(720, min(maxW, int(math.Ceil(float64(natW)))+96))
	winH := max(520, min(maxH, int(math.Ceil(float64(natH)))+140))
	return winW, winH
}

// AttachWindow 绑定原生编辑窗口句柄。
func (s *ImageEditorSession) AttachWindow(w *mygo.Window) {
	s.win = w
}

// ImageSize 返回当前工作底图的物理像素宽高。
func (s *ImageEditorSession) ImageSize() (int, int) {
	if s.baseImg == nil {
		return 0, 0
	}
	b := s.baseImg.Bounds()
	return b.Dx(), b.Dy()
}

// Close 安全关闭编辑窗口并释放位图资源。
func (s *ImageEditorSession) Close() {
	if s.closed {
		return
	}
	s.closed = true
	s.cancelOCR()
	if s.bmp != nil {
		s.bmp.ReleasePixels()
		s.bmp = nil
	}
	if s.win != nil && !s.win.IsDestroyed() {
		s.win.Close()
	}
	if s.cb.OnClosed != nil {
		s.cb.OnClosed()
	}
}

func (s *ImageEditorSession) naturalLogicalSize() (float32, float32) {
	if s.baseImg == nil {
		return 100, 100
	}
	b := s.baseImg.Bounds()
	scale := float32(s.displayScale)
	if scale <= 0 {
		scale = 1
	}
	return max(1, float32(b.Dx())/scale), max(1, float32(b.Dy())/scale)
}

func (s *ImageEditorSession) fitWidthZoom(viewW float32) {
	natW, _ := s.naturalLogicalSize()
	availW := max(200, viewW-48)
	if natW > availW {
		s.zoom = clampFloat64(float64(availW/natW), 0.20, 1.0)
	} else {
		s.zoom = 1.0
	}
	s.scrollX, s.scrollY = 0, 0
}

func (s *ImageEditorSession) imageViewportRect(r ui.Rect) (ui.Rect, float32, float32) {
	natW, natH := s.naturalLogicalSize()
	z := float32(s.zoom)
	imgW, imgH := natW*z, natH*z

	maxScrollX := max(0, imgW+32-r.W)
	maxScrollY := max(0, imgH+32-r.H)
	s.scrollX = clampF(s.scrollX, 0, maxScrollX)
	s.scrollY = clampF(s.scrollY, 0, maxScrollY)

	var ix, iy float32
	if imgW+32 <= r.W {
		ix = r.X + (r.W-imgW)/2
	} else {
		ix = r.X + 16 - s.scrollX
	}
	if imgH+32 <= r.H {
		iy = r.Y + (r.H-imgH)/2
	} else {
		iy = r.Y + 16 - s.scrollY
	}
	return ui.Rect{X: ix, Y: iy, W: imgW, H: imgH}, maxScrollX, maxScrollY
}

// View 渲染顶部控制栏、居中可滚动/缩放长图画布、裁剪与标注工具以及底部状态栏。
func (s *ImageEditorSession) View(c *ui.Context) {
	t := s.state.Theme()
	uiTheme := t.UITheme()
	uiTheme.TooltipDelay = -1
	c.SetTheme(uiTheme)

	applyGlassWindowBackdrop(c, t, s.state.Atmosphere())
	s.handleShortcuts(c)

	ui.Column(c.Key("long-editor-root")).Fill().Children(func() {
		s.renderHeaderToolbar(c, t)
		if s.cropMode || s.activeTool != capture.ToolNone {
			s.renderSubStrip(c, t)
		}
		s.renderCanvasArea(c, t)
		s.renderFooterBar(c, t)
	})
}

func (s *ImageEditorSession) handleShortcuts(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		if s.textEditing {
			s.textEditing = false
			return
		}
		if s.cropMode {
			s.cropMode = false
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
	if c.Shortcut(0, ui.KeyO) {
		s.startOCR()
		return
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ) {
		s.redoAnnotation()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyZ) {
		s.Undo()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyS) {
		s.commitSave()
		return
	}
	if c.Shortcut(0, ui.KeyEnter) {
		if s.cropMode {
			s.ApplyCrop()
			return
		}
		s.commitCopy()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyC) {
		s.commitCopy()
	}
}

func (s *ImageEditorSession) renderHeaderToolbar(c *ui.Context, t theme.Tokens) {
	ui.Row(c.Key("editor-header")).
		FillWidth().
		Height(46).
		Padding(0, 14, 0, 78).
		Gap(4).
		BorderWidth(0, 0, 0.5, 0).
		BorderColor(t.Border).
		AlignItems(ui.Center).
		DragWindow().
		Children(func() {
			if hudToolButton(c, t, "ed-crop", "裁剪", "自由裁剪/裁掉多余头尾", iconCrop, s.cropMode, func() {
				if s.cropMode {
					s.cropMode = false
				} else {
					s.EnterCropMode()
				}
			}) {
			}

			ui.Box(c).Size(1, 18).MarginX(3).Background(t.BorderStrong)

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
				active := !s.cropMode && s.activeTool == item.Tool
				hudToolButton(c, t, "ed-tool-"+item.Label, item.Label, item.Tooltip, item.Icon, active, func() {
					s.cropMode = false
					if s.activeTool == item.Tool {
						s.activeTool = capture.ToolNone
					} else {
						s.activeTool = item.Tool
					}
				})
			}

			ui.Spacer(c)

			canUndo := len(s.annotations) > 0 || len(s.cropUndo) > 0
			hudToolButtonEnabled(c, t, "ed-undo", "撤回", "撤回标注或裁剪 (⌘Z)", iconUndo, false, canUndo, func() {
				s.Undo()
			})
			hudToolButtonEnabled(c, t, "ed-redo", "重做", "重做 (⇧⌘Z)", iconRedo, false, len(s.redoStack) > 0, func() {
				s.redoAnnotation()
			})

			ui.Box(c).Size(1, 18).MarginX(3).Background(t.BorderStrong)

			s.ocrMu.Lock()
			ocrActive := s.ocrBusy || s.ocrResult != nil || s.ocrErr != ""
			s.ocrMu.Unlock()
			hudToolButton(c, t, "ed-ocr", "OCR", "文字识别 PP-OCRv6 (O)", iconOCR, ocrActive, func() {
				if ocrActive {
					s.clearOCR()
				} else {
					s.startOCR()
				}
			})
			hudToolButton(c, t, "ed-pin", "贴图", "贴图到桌面", iconPin, false, func() {
				s.commitPin()
			})
			hudToolButton(c, t, "ed-save", "保存", "保存 PNG (⌘S)", iconSave, false, func() {
				s.commitSave()
			})

			copyBtn := ui.ButtonBase(c.Key("ed-copy")).
				Height(30).
				Padding(0, 12).
				Radius(15).
				Material(glass.Glass{Interactive: true, Tint: t.Accent}).
				Center().
				Label("复制").
				Tooltip("复制成图到剪贴板 (⌘C)").
				Cursor(ui.CursorPointer)
			copyBtn.Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					renderKubaiIconHover(c, "hud-ed-copy", iconCopy, 13, t.AccentFg, copyBtn.Hovered())
					ui.Text(c, "复制").FontSize(11.5).Bold().TextColor(t.AccentFg)
				})
			})
			if copyBtn.Clicked() {
				s.commitCopy()
			}
		})
}

func (s *ImageEditorSession) renderSubStrip(c *ui.Context, t theme.Tokens) {
	ui.Row(c.Key("editor-substrip")).
		FillWidth().
		Height(36).
		Padding(0, 14).
		Gap(8).
		BorderWidth(0, 0, 0.5, 0).
		BorderColor(t.Border).
		AlignItems(ui.Center).
		Children(func() {
			if s.cropMode {
				ui.Text(c, fmt.Sprintf("裁剪区域：%.0f × %.0f", s.cropW, s.cropH)).
					FontSize(11.5).
					TextColor(t.TextSecondary)
				ui.Spacer(c)
				if glassPillButton(c, t, "ed-crop-cancel", "取消裁剪", nil, false, false).Clicked() {
					s.cropMode = false
				}
				if glassPillButton(c, t, "ed-crop-apply", "应用裁剪", iconCheck, false, true).Clicked() {
					s.ApplyCrop()
				}
				return
			}

			if s.activeTool == capture.ToolSpotlight {
				ui.Text(c, "拖动框选重点高亮区域，画布其余位置自动压暗").FontSize(11.5).TextColor(t.TextSecondary)
				return
			}

			if s.activeTool == capture.ToolMosaic {
				for _, opt := range []struct {
					label string
					blur  bool
					tip   string
				}{
					{"像素码", false, "方格像素打码"},
					{"高斯模糊", true, "平滑高斯模糊打码"},
				} {
					active := s.mosaicBlur == opt.blur
					btn := ui.ButtonBase(c.Key("ed-mosaic-" + opt.label)).
						Height(22).
						Padding(0, 9).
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
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("ed-mosaic-str-%d", lvl.val))).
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
				dot := ui.ButtonBase(c.Key(fmt.Sprintf("ed-col-%d", idx))).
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
				btn := ui.ButtonBase(c.Key(fmt.Sprintf("ed-stroke-%.0f", sw))).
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

func (s *ImageEditorSession) renderCanvasArea(c *ui.Context, t theme.Tokens) {
	canvasBox := ui.Box(c.Key("editor-canvas-wrap")).
		Grow(1).
		FillWidth().
		Clip().
		Background(ui.RGBA(0, 0, 0, 0.08))

	canvasBox.Children(func() {
		canvas := ui.Box(c.Key("editor-canvas")).
			Fill().
			Cursor(s.canvasCursor()).
			Draw(func(p *ui.Painter, r ui.Rect) {
				s.lastViewW, s.lastViewH = r.W, r.H
				if !s.autoFitSet && r.W > 40 {
					s.autoFitSet = true
					s.fitWidthZoom(r.W)
				}
				s.paintEditorCanvas(p, r, t)
			}).
			HandleInput(func(ev ui.InputEvent) bool {
				return s.handleEditorInput(ev)
			})
		_ = canvas

		if s.textEditing {
			s.renderTextPrompt(c, t)
		}
		s.renderOCROverlay(c, t)
	})
}

func (s *ImageEditorSession) renderTextPrompt(c *ui.Context, t theme.Tokens) {
	viewR := ui.Rect{W: max(300, s.lastViewW), H: max(200, s.lastViewH)}
	imgRect, _, _ := s.imageViewportRect(viewR)
	z := float32(s.zoom)
	px := clampF(imgRect.X+s.textX*z, 12, max(12, viewR.W-230))
	py := clampF(imgRect.Y+s.textY*z, 12, max(12, viewR.H-48))

	ui.Row(c.Key("ed-text-prompt")).
		Absolute().
		Left(px).
		Top(py).
		Padding(6, 8).
		Gap(6).
		Radius(14).
		Material(glass.Glass{Style: glass.Regular}).
		AlignItems(ui.Center).
		Children(func() {
			inp := ui.TextInput(c.Key("ed-text-input"), &s.textDraft).
				Width(140).
				AutoFocus()
			if inp.Submitted() {
				s.commitTextAnnotation()
			}
			if glassPillButton(c, t, "ed-text-ok", "确定", nil, false, true).Clicked() {
				s.commitTextAnnotation()
			}
		})
}

func (s *ImageEditorSession) commitTextAnnotation() {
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

func (s *ImageEditorSession) paintEditorCanvas(p *ui.Painter, r ui.Rect, t theme.Tokens) {
	imgRect, _, maxScrollY := s.imageViewportRect(r)
	if s.bmp != nil {
		p.Fill(imgRect, ui.RGB(255, 255, 255), 4)
		p.Image(s.bmp, imgRect, ui.FillBox)
		p.Stroke(imgRect, t.BorderStrong, 4, 1)
	}

	z := float32(s.zoom)
	p.Clip(imgRect, 0, func() {
		s.paintEditorSpotlights(p, imgRect, z)
		for _, a := range s.annotations {
			s.paintEditorAnnotation(p, imgRect, z, a, t)
		}
		if s.draftAnno != nil {
			s.paintEditorAnnotation(p, imgRect, z, *s.draftAnno, t)
		}
	})

	if s.cropMode {
		cr := ui.Rect{
			X: imgRect.X + s.cropX*z,
			Y: imgRect.Y + s.cropY*z,
			W: s.cropW * z,
			H: s.cropH * z,
		}
		dim := ui.RGBA(0, 0, 0, 0.50)
		if cr.Y > imgRect.Y {
			p.Fill(ui.Rect{X: imgRect.X, Y: imgRect.Y, W: imgRect.W, H: cr.Y - imgRect.Y}, dim, 0)
		}
		if botY := cr.Y + cr.H; botY < imgRect.Y+imgRect.H {
			p.Fill(ui.Rect{X: imgRect.X, Y: botY, W: imgRect.W, H: imgRect.Y + imgRect.H - botY}, dim, 0)
		}
		if cr.X > imgRect.X {
			p.Fill(ui.Rect{X: imgRect.X, Y: cr.Y, W: cr.X - imgRect.X, H: cr.H}, dim, 0)
		}
		if rightX := cr.X + cr.W; rightX < imgRect.X+imgRect.W {
			p.Fill(ui.Rect{X: rightX, Y: cr.Y, W: imgRect.X + imgRect.W - rightX, H: cr.H}, dim, 0)
		}

		p.Stroke(cr, t.Accent, 0, 1.8)
		white := ui.Hex("#FFFFFF")
		activeDir := s.cropHandle
		if s.cropDragDir != "" {
			activeDir = s.cropDragDir
		}
		for _, h := range s.cropHandles(imgRect, z) {
			if h.dir == activeDir {
				p.Fill(ui.Rect{X: h.x - 9, Y: h.y - 9, W: 18, H: 18}, t.AccentSoft, 9)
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

	if maxScrollY > 2 && r.H > 40 {
		trackH := r.H - 16
		thumbH := max(28, trackH*(r.H/(imgRect.H+32)))
		frac := s.scrollY / maxScrollY
		thumbY := r.Y + 8 + frac*(trackH-thumbH)
		p.Fill(ui.Rect{X: r.X + r.W - 7, Y: thumbY, W: 4, H: thumbH}, t.BorderStrong, 2)
	}
}

func (s *ImageEditorSession) paintEditorSpotlights(p *ui.Painter, imgRect ui.Rect, z float32) {
	var spots []ui.Rect
	addSpot := func(a capture.Annotation) {
		if a.Tool != capture.ToolSpotlight {
			return
		}
		x1 := imgRect.X + min(a.X, a.X2)*z
		y1 := imgRect.Y + min(a.Y, a.Y2)*z
		w := absF(a.X2-a.X) * z
		h := absF(a.Y2-a.Y) * z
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
	if topH := max(0, primary.Y-imgRect.Y); topH > 0 {
		p.Fill(ui.Rect{X: imgRect.X, Y: imgRect.Y, W: imgRect.W, H: topH}, dimCol, 0)
	}
	if botY := primary.Y + primary.H; botY < imgRect.Y+imgRect.H {
		p.Fill(ui.Rect{X: imgRect.X, Y: botY, W: imgRect.W, H: imgRect.Y + imgRect.H - botY}, dimCol, 0)
	}
	if leftW := max(0, primary.X-imgRect.X); leftW > 0 {
		p.Fill(ui.Rect{X: imgRect.X, Y: primary.Y, W: leftW, H: primary.H}, dimCol, 0)
	}
	if rightX := primary.X + primary.W; rightX < imgRect.X+imgRect.W {
		p.Fill(ui.Rect{X: rightX, Y: primary.Y, W: imgRect.X + imgRect.W - rightX, H: primary.H}, dimCol, 0)
	}
	rim := ui.RGBA(255, 255, 255, 0.85)
	for _, sp := range spots {
		p.Stroke(sp, rim, 2, 1.5)
	}
}

func (s *ImageEditorSession) paintEditorAnnotation(p *ui.Painter, imgRect ui.Rect, z float32, a capture.Annotation, t theme.Tokens) {
	col := ui.RGBA(a.Color.R, a.Color.G, a.Color.B, float32(a.Color.A)/255.0)
	ox, oy := imgRect.X, imgRect.Y
	stroke := max(1, a.Stroke*z)

	switch a.Tool {
	case capture.ToolRect:
		x1, y1 := min(a.X, a.X2)*z, min(a.Y, a.Y2)*z
		w, h := absF(a.X2-a.X)*z, absF(a.Y2-a.Y)*z
		p.Stroke(ui.Rect{X: ox + x1, Y: oy + y1, W: w, H: h}, col, 2, stroke)

	case capture.ToolEllipse:
		x1, y1 := ox+min(a.X, a.X2)*z, oy+min(a.Y, a.Y2)*z
		x2, y2 := ox+max(a.X, a.X2)*z, oy+max(a.Y, a.Y2)*z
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
		p.StrokePath(path, stroke, col)

	case capture.ToolPen:
		if len(a.Points) == 0 {
			return
		}
		if len(a.Points) == 1 {
			p.FillPath((&ui.Path{}).Circle(ox+a.Points[0].X*z, oy+a.Points[0].Y*z, max(1, stroke*0.5)), col)
			return
		}
		path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin).MoveTo(ox+a.Points[0].X*z, oy+a.Points[0].Y*z)
		for _, pt := range a.Points[1:] {
			path.LineTo(ox+pt.X*z, oy+pt.Y*z)
		}
		p.StrokePath(path, stroke, col)

	case capture.ToolHighlighter:
		if len(a.Points) == 0 {
			return
		}
		hiCol := ui.RGBA(a.Color.R, a.Color.G, a.Color.B, 0.36)
		hiWidth := max(8, a.Stroke*3.2*z)
		if len(a.Points) == 1 {
			p.FillPath((&ui.Path{}).Circle(ox+a.Points[0].X*z, oy+a.Points[0].Y*z, hiWidth*0.5), hiCol)
			return
		}
		path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin).MoveTo(ox+a.Points[0].X*z, oy+a.Points[0].Y*z)
		for _, pt := range a.Points[1:] {
			path.LineTo(ox+pt.X*z, oy+pt.Y*z)
		}
		p.StrokePath(path, hiWidth, hiCol)

	case capture.ToolArrow:
		x1, y1 := ox+a.X*z, oy+a.Y*z
		x2, y2 := ox+a.X2*z, oy+a.Y2*z
		dx, dy := float64(x2-x1), float64(y2-y1)
		length := math.Hypot(dx, dy)
		if length < 1 {
			return
		}
		ux, uy := float32(dx/length), float32(dy/length)
		headLen := max(stroke*4.2, 12)
		if headLen > float32(length)*0.65 {
			headLen = float32(length) * 0.65
		}
		headHalf := headLen * 0.48
		px, py := -uy, ux
		p.StrokePath((&ui.Path{}).MoveTo(x1, y1).LineTo(x2-ux*(headLen*0.7), y2-uy*(headLen*0.7)), stroke, col)
		head := (&ui.Path{}).MoveTo(x2, y2).
			LineTo(x2-ux*headLen+px*headHalf, y2-uy*headLen+py*headHalf).
			LineTo(x2-ux*headLen-px*headHalf, y2-uy*headLen-py*headHalf).Close()
		p.FillPath(head, col)

	case capture.ToolMosaic:
		mr := ui.Rect{
			X: ox + min(a.X, a.X2)*z,
			Y: oy + min(a.Y, a.Y2)*z,
			W: absF(a.X2-a.X) * z,
			H: absF(a.Y2-a.Y) * z,
		}
		if a.MosaicBlur {
			alpha := float32(0.45 + 0.14*float64(max(1, a.Strength)))
			p.Fill(mr, ui.RGBA(235, 240, 248, min(0.82, alpha)), 4)
			p.Stroke(mr, ui.RGBA(255, 255, 255, 0.5), 4, 1)
		} else {
			p.Fill(mr, ui.RGBA(48, 48, 54, 0.72), 2)
			p.Stroke(mr, t.BorderStrong, 2, 1)
		}

	case capture.ToolStep:
		cx, cy := ox+a.X*z, oy+a.Y*z
		r := max(8, 11*z)
		p.FillPath((&ui.Path{}).Circle(cx, cy, r+1.5), ui.Hex("#FFFFFF"))
		p.FillPath((&ui.Path{}).Circle(cx, cy, r), col)
		sp := ui.Span{Text: fmt.Sprintf("%d", a.Step), Size: max(9, 11*z), Weight: 700, Color: ui.Hex("#FFFFFF")}
		tw, th := p.MeasureText(0, sp)
		p.RichText(cx-tw/2, cy-th/2, 0, sp)

	case capture.ToolText:
		if a.Text == "" {
			return
		}
		sp := ui.Span{Text: a.Text, Size: max(10, 12*z), Weight: 600, Color: col}
		tw, th := p.MeasureText(0, sp)
		box := ui.Rect{X: ox + a.X*z, Y: oy + a.Y*z, W: tw + 12, H: th + 8}
		p.Fill(box, t.WindowBg, 4)
		p.Stroke(box, col, 4, 1)
		p.RichText(box.X+6, box.Y+4, 0, sp)
	}
}

func (s *ImageEditorSession) canvasCursor() ui.Cursor {
	if s.cropMode {
		dir := s.cropHandle
		if s.cropDragDir != "" {
			dir = s.cropDragDir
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
		return ui.CursorDefault
	}
	if s.activeTool == capture.ToolText {
		return ui.CursorText
	}
	if s.activeTool != capture.ToolNone {
		return ui.CursorCrosshair
	}
	return ui.CursorDefault
}

func (s *ImageEditorSession) cropHandles(imgRect ui.Rect, z float32) [8]handlePt {
	x1 := imgRect.X + s.cropX*z
	y1 := imgRect.Y + s.cropY*z
	x2 := x1 + s.cropW*z
	y2 := y1 + s.cropH*z
	mx := (x1 + x2) / 2
	my := (y1 + y2) / 2
	return [8]handlePt{
		{"nw", x1, y1}, {"n", mx, y1}, {"ne", x2, y1},
		{"w", x1, my}, {"e", x2, my},
		{"sw", x1, y2}, {"s", mx, y2}, {"se", x2, y2},
	}
}

func (s *ImageEditorSession) hitCropHandle(imgRect ui.Rect, z, px, py float32) string {
	for _, h := range s.cropHandles(imgRect, z) {
		if absF(px-h.x) <= 10 && absF(py-h.y) <= 10 {
			return h.dir
		}
	}
	return ""
}

func (s *ImageEditorSession) handleEditorInput(ev ui.InputEvent) bool {
	viewR := ui.Rect{W: max(300, s.lastViewW), H: max(200, s.lastViewH)}
	imgRect, _, _ := s.imageViewportRect(viewR)
	natW, natH := s.naturalLogicalSize()
	z := float32(s.zoom)

	switch ev.Kind {
	case ui.InputScroll:
		if ev.Mods&ui.Cmd != 0 {
			factor := 1.0 - float64(ev.DY)*0.005
			s.zoom = clampFloat64(s.zoom*factor, 0.20, 3.0)
			return true
		}
		if ev.Mods&ui.Shift != 0 {
			s.scrollX += ev.DY * 1.4
		} else {
			s.scrollX += ev.DX * 1.4
			s.scrollY += ev.DY * 1.4
		}
		s.imageViewportRect(viewR)
		return true

	case ui.InputPointerMove:
		if s.cropMode {
			if s.cropDragDir != "" {
				dx := (ev.X - s.cropDragPt[0]) / z
				dy := (ev.Y - s.cropDragPt[1]) / z
				x, y, w, h := s.cropDragOrig[0], s.cropDragOrig[1], s.cropDragOrig[2], s.cropDragOrig[3]
				const minCrop float32 = 16
				if containsDir(s.cropDragDir, 'e') {
					w = clampF(w+dx, minCrop, natW-x)
				}
				if containsDir(s.cropDragDir, 's') {
					h = clampF(h+dy, minCrop, natH-y)
				}
				if containsDir(s.cropDragDir, 'w') {
					nw := clampF(w-dx, minCrop, x+w)
					x += w - nw
					w = nw
				}
				if containsDir(s.cropDragDir, 'n') {
					nh := clampF(h-dy, minCrop, y+h)
					y += h - nh
					h = nh
				}
				s.cropX, s.cropY, s.cropW, s.cropH = x, y, w, h
				return true
			}
			nextH := s.hitCropHandle(imgRect, z, ev.X, ev.Y)
			if nextH != s.cropHandle {
				s.cropHandle = nextH
				return true
			}
			return false
		}
		if s.drawingAnno && s.draftAnno != nil {
			lx := clampF((ev.X-imgRect.X)/z, 0, natW)
			ly := clampF((ev.Y-imgRect.Y)/z, 0, natH)
			if s.draftAnno.Tool == capture.ToolPen || s.draftAnno.Tool == capture.ToolHighlighter {
				pts := s.draftAnno.Points
				if len(pts) == 0 || math.Hypot(float64(lx-pts[len(pts)-1].X), float64(ly-pts[len(pts)-1].Y)) >= 2.0 {
					s.draftAnno.Points = append(s.draftAnno.Points, capture.Point{X: lx, Y: ly})
				}
			} else {
				s.draftAnno.X2 = lx
				s.draftAnno.Y2 = ly
			}
			return true
		}

	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		if s.cropMode {
			if dir := s.hitCropHandle(imgRect, z, ev.X, ev.Y); dir != "" {
				s.cropDragDir = dir
				s.cropDragOrig = [4]float32{s.cropX, s.cropY, s.cropW, s.cropH}
				s.cropDragPt = [2]float32{ev.X, ev.Y}
				return true
			}
			return false
		}
		if s.activeTool == capture.ToolNone {
			return false
		}
		lx := clampF((ev.X-imgRect.X)/z, 0, natW)
		ly := clampF((ev.Y-imgRect.Y)/z, 0, natH)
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

		case capture.ToolPen, capture.ToolHighlighter:
			s.drawingAnno = true
			s.draftAnno = &capture.Annotation{
				Tool:   s.activeTool,
				Points: []capture.Point{{X: lx, Y: ly}},
				Color:  annotationPalette[s.annoColorIdx].Color,
				Stroke: s.annoStroke,
			}
			return true

		default:
			s.drawingAnno = true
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
		}

	case ui.InputPointerUp:
		if s.cropMode && s.cropDragDir != "" {
			s.cropDragDir = ""
			return true
		}
		if s.drawingAnno && s.draftAnno != nil && !ev.Canceled {
			valid := false
			if s.draftAnno.Tool == capture.ToolPen || s.draftAnno.Tool == capture.ToolHighlighter {
				valid = len(s.draftAnno.Points) >= 2
			} else {
				valid = math.Hypot(float64(s.draftAnno.X2-s.draftAnno.X), float64(s.draftAnno.Y2-s.draftAnno.Y)) >= 4
			}
			if valid {
				s.annotations = append(s.annotations, *s.draftAnno)
				s.redoStack = nil
			}
		}
		s.drawingAnno = false
		s.draftAnno = nil
		return true
	}
	return false
}

// EnterCropMode 进入自由裁剪模式并默认选中整张图片边界。
func (s *ImageEditorSession) EnterCropMode() {
	natW, natH := s.naturalLogicalSize()
	s.activeTool = capture.ToolNone
	s.cropMode = true
	s.cropX, s.cropY = 0, 0
	s.cropW, s.cropH = natW, natH
	s.cropHandle = ""
	s.cropDragDir = ""
}

// SetCropRectLogical 按图像逻辑坐标设置待应用裁剪框（超出边界自动截断）。
func (s *ImageEditorSession) SetCropRectLogical(x, y, w, h float32) {
	natW, natH := s.naturalLogicalSize()
	s.cropX = clampF(x, 0, max(0, natW-16))
	s.cropY = clampF(y, 0, max(0, natH-16))
	s.cropW = clampF(w, 16, natW-s.cropX)
	s.cropH = clampF(h, 16, natH-s.cropY)
}

// ApplyCrop 应用当前裁剪区域更新工作底图、同步平移已有标注并压入可撤回栈。
func (s *ImageEditorSession) ApplyCrop() bool {
	if s.baseImg == nil {
		return false
	}
	scale := s.displayScale
	if scale <= 0 {
		scale = 1
	}
	x0 := int(math.Round(float64(s.cropX) * scale))
	y0 := int(math.Round(float64(s.cropY) * scale))
	x1 := int(math.Round(float64(s.cropX+s.cropW) * scale))
	y1 := int(math.Round(float64(s.cropY+s.cropH) * scale))
	rect := image.Rect(x0, y0, x1, y1).Intersect(s.baseImg.Bounds())
	if rect.Dx() < 8 || rect.Dy() < 8 {
		return false
	}

	s.cropUndo = append(s.cropUndo, cropSnapshot{
		baseImg:     s.baseImg,
		annotations: append([]capture.Annotation(nil), s.annotations...),
	})

	cropped := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(cropped, cropped.Bounds(), s.baseImg, rect.Min, draw.Src)

	ox := float32(rect.Min.X) / float32(scale)
	oy := float32(rect.Min.Y) / float32(scale)
	shifted := make([]capture.Annotation, 0, len(s.annotations))
	for _, a := range s.annotations {
		a.X -= ox
		a.Y -= oy
		a.X2 -= ox
		a.Y2 -= oy
		if len(a.Points) > 0 {
			pts := make([]capture.Point, len(a.Points))
			for i, pt := range a.Points {
				pts[i] = capture.Point{X: pt.X - ox, Y: pt.Y - oy}
			}
			a.Points = pts
		}
		shifted = append(shifted, a)
	}

	s.baseImg = cropped
	s.annotations = shifted
	s.redoStack = nil
	if s.bmp != nil {
		s.bmp.ReleasePixels()
	}
	s.bmp = ui.NewBitmap(s.baseImg)
	s.cropMode = false
	s.scrollX, s.scrollY = 0, 0
	s.clearOCR()
	return true
}

// Undo 优先撤回最近一条标注；若标注为空则撤回最近一次裁剪操作。
func (s *ImageEditorSession) Undo() bool {
	if len(s.annotations) > 0 {
		last := s.annotations[len(s.annotations)-1]
		s.annotations = s.annotations[:len(s.annotations)-1]
		s.redoStack = append(s.redoStack, last)
		return true
	}
	if len(s.cropUndo) > 0 {
		prev := s.cropUndo[len(s.cropUndo)-1]
		s.cropUndo = s.cropUndo[:len(s.cropUndo)-1]
		s.baseImg = prev.baseImg
		s.annotations = prev.annotations
		s.redoStack = nil
		if s.bmp != nil {
			s.bmp.ReleasePixels()
		}
		s.bmp = ui.NewBitmap(s.baseImg)
		s.cropMode = false
		s.clearOCR()
		return true
	}
	return false
}

func (s *ImageEditorSession) redoAnnotation() {
	if len(s.redoStack) > 0 {
		last := s.redoStack[len(s.redoStack)-1]
		s.redoStack = s.redoStack[:len(s.redoStack)-1]
		s.annotations = append(s.annotations, last)
	}
}

func (s *ImageEditorSession) exportAnnotated() (*image.NRGBA, string) {
	out := capture.RenderAnnotated(s.baseImg, s.displayScale, s.annotations)
	dims := fmt.Sprintf("%d × %d", out.Bounds().Dx(), out.Bounds().Dy())
	return out, dims
}

func (s *ImageEditorSession) commitCopy() {
	img, dims := s.exportAnnotated()
	s.Close()
	if s.cb.OnCopyImage != nil {
		s.cb.OnCopyImage(img, dims)
	}
}

func (s *ImageEditorSession) commitSave() {
	img, dims := s.exportAnnotated()
	s.Close()
	if s.cb.OnSaveImage != nil {
		s.cb.OnSaveImage(img, dims)
	}
}

func (s *ImageEditorSession) commitPin() {
	img, dims := s.exportAnnotated()
	s.Close()
	if s.cb.OnPinImage != nil {
		s.cb.OnPinImage(img, dims)
	}
}

func (s *ImageEditorSession) hasOCROverlay() bool {
	s.ocrMu.Lock()
	defer s.ocrMu.Unlock()
	return s.ocrBusy || s.ocrResult != nil || s.ocrErr != ""
}

func (s *ImageEditorSession) cancelOCR() {
	s.ocrMu.Lock()
	cancel := s.ocrCancel
	s.ocrCancel = nil
	s.ocrBusy = false
	s.ocrMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *ImageEditorSession) clearOCR() {
	s.ocrMu.Lock()
	cancel := s.ocrCancel
	s.ocrCancel = nil
	s.ocrBusy = false
	s.ocrStage = ""
	s.ocrProgress = 0
	s.ocrErr = ""
	s.ocrResult = nil
	s.ocrToast = ""
	s.ocrMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *ImageEditorSession) startOCR() {
	if s.cb.OnRecognize == nil || s.baseImg == nil {
		return
	}
	s.clearOCR()
	img, _ := s.exportAnnotated()
	ctx, cancel := context.WithCancel(context.Background())

	s.ocrMu.Lock()
	s.ocrBusy = true
	s.ocrStage = "正在准备 PP-OCRv6"
	s.ocrProgress = 0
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

func (s *ImageEditorSession) renderOCROverlay(c *ui.Context, t theme.Tokens) {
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

	if busy {
		label := stage
		if pct > 0 && pct < 1 {
			label = fmt.Sprintf("%s %.0f%%", stage, pct*100)
		}
		ui.Row(c.Key("ed-ocr-busy")).
			Absolute().
			Right(14).
			Top(14).
			Padding(8, 12).
			Gap(8).
			Radius(14).
			Material(glass.Glass{Style: glass.Regular}).
			AlignItems(ui.Center).
			Children(func() {
				ui.Text(c, label).FontSize(11.5).TextColor(t.Text)
				hudToolButton(c, t, "ed-ocr-stop", "停止", "取消识别", iconClose, false, func() {
					s.clearOCR()
				})
			})
		return
	}

	if errMsg != "" {
		ui.Column(c.Key("ed-ocr-err")).
			Absolute().
			Right(14).
			Top(14).
			Width(290).
			Padding(12).
			Gap(8).
			Radius(14).
			Material(glass.Glass{Style: glass.Regular}).
			Children(func() {
				ui.Text(c, "PP-OCRv6 识别失败").FontSize(12).Bold().TextColor(t.Danger)
				ui.Text(c, errMsg).FontSize(11).TextColor(t.TextSecondary)
				ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
					if glassPillButton(c, t, "ed-ocr-err-close", "关闭", nil, false, false).Clicked() {
						s.clearOCR()
					}
					if glassPillButton(c, t, "ed-ocr-retry", "重试", nil, false, true).Clicked() {
						s.startOCR()
					}
				})
			})
		return
	}

	ui.Column(c.Key("ed-ocr-res")).
		Absolute().
		Right(14).
		Top(14).
		Width(300).
		MaxHeight(300).
		Padding(12).
		Gap(8).
		Radius(14).
		Material(glass.Glass{Style: glass.Regular}).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				hdr := fmt.Sprintf("文字识别 · %d 行", len(res.Lines))
				col := t.Text
				if toast != "" {
					hdr = toast
					col = t.Accent
				}
				ui.Text(c, hdr).FontSize(12).Bold().TextColor(col).Grow(1)
				hudToolButton(c, t, "ed-ocr-close", "收起", "关闭识别面板", iconClose, false, func() {
					s.clearOCR()
				})
			})

			body := res.FullText
			if body == "" {
				body = "未在图像中识别到文字"
			}
			ui.Scroll(c.Key("ed-ocr-scroll")).
				FillWidth().
				MaxHeight(180).
				Padding(8).
				Radius(8).
				Background(ui.RGBA(0, 0, 0, 0.08)).
				Children(func() {
					ui.Text(c, body).FontSize(11.5).TextColor(t.Text)
				})

			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if glassPillButton(c, t, "ed-ocr-copy-all", "复制全部", iconCopy, false, true).Clicked() && res.FullText != "" {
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

func (s *ImageEditorSession) renderFooterBar(c *ui.Context, t theme.Tokens) {
	w, h := s.ImageSize()
	ui.Row(c.Key("editor-footer")).
		FillWidth().
		Height(32).
		Padding(0, 14).
		Gap(10).
		BorderWidth(0.5, 0, 0, 0).
		BorderColor(t.Border).
		AlignItems(ui.Center).
		Children(func() {
			ui.Text(c, fmt.Sprintf("%d × %d px", w, h)).FontSize(11).TextColor(t.TextSecondary)
			ui.Text(c, "滚轮上下浏览 · ⌘+滚轮缩放").FontSize(10.5).TextColor(t.TextMuted).Grow(1)

			zoomOut := ui.ButtonBase(c.Key("ed-zoom-out")).Size(22, 22).Radius(6).Center().Label("缩小").Tooltip("缩小视图").Cursor(ui.CursorPointer)
			if zoomOut.Hovered() {
				zoomOut.Background(t.HoverBg)
			}
			zoomOut.Children(func() { ui.Text(c, "−").FontSize(12).TextColor(t.Text) })
			if zoomOut.Clicked() {
				s.zoom = clampFloat64(s.zoom*0.85, 0.20, 3.0)
			}

			ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(s.zoom*100)))).FontSize(11).TextColor(t.Text).Width(40)

			zoomIn := ui.ButtonBase(c.Key("ed-zoom-in")).Size(22, 22).Radius(6).Center().Label("放大").Tooltip("放大视图").Cursor(ui.CursorPointer)
			if zoomIn.Hovered() {
				zoomIn.Background(t.HoverBg)
			}
			zoomIn.Children(func() { ui.Text(c, "+").FontSize(12).TextColor(t.Text) })
			if zoomIn.Clicked() {
				s.zoom = clampFloat64(s.zoom*1.18, 0.20, 3.0)
			}

			if glassPillButton(c, t, "ed-zoom-fit", "适宽", nil, false, false).Clicked() {
				s.fitWidthZoom(max(320, s.lastViewW))
			}
			if glassPillButton(c, t, "ed-zoom-100", "100%", nil, false, false).Clicked() {
				s.zoom = 1.0
				s.scrollX, s.scrollY = 0, 0
			}
		})
}

func cloneOriginNRGBA(img *image.NRGBA) *image.NRGBA {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}
