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
	"github.com/zest-app/zest/internal/ocr"
)

// PinSession 管理单个无框置顶桌面贴图窗的缩放、透明度、旋转、OCR 识别、编辑更新与右键菜单状态。
type PinSession struct {
	state        *AppState
	win          *mygo.Window
	img          *image.NRGBA
	bmp          *ui.Bitmap
	title        string
	displayScale float64
	baseW        int
	baseH        int
	scale        float64 // 0.25 ~ 4.0
	opacity      float64 // 0.20 ~ 1.0
	alwaysOnTop  bool

	onCopy      func(img *image.NRGBA)
	onSave      func(img *image.NRGBA)
	onEdit      func(img *image.NRGBA)
	onRecognize func(ctx context.Context, img *image.NRGBA, onProgress func(stage string, pct float64)) (*ocr.Result, error)
	onCopyText  func(text string)
	onCloseAll  func()

	toastMu    sync.Mutex
	toastText  string
	toastUntil time.Time

	ocrCancel context.CancelFunc
	ocrBusy   bool
	closed    bool
}

// NewPinSession 创建贴图会话，按物理像素与缩放倍率推算默认窗口逻辑尺寸。
func NewPinSession(
	state *AppState,
	img *image.NRGBA,
	title string,
	displayScale float64,
	onCopy func(*image.NRGBA),
) *PinSession {
	if displayScale <= 0 {
		displayScale = 1
	}
	normalized := clonePinNRGBA(img)
	w, h := 280, 180
	if normalized != nil && !normalized.Bounds().Empty() {
		w = max(80, int(math.Round(float64(normalized.Bounds().Dx())/displayScale)))
		h = max(60, int(math.Round(float64(normalized.Bounds().Dy())/displayScale)))
	}
	var bmp *ui.Bitmap
	if normalized != nil {
		bmp = ui.NewBitmap(normalized)
	}
	return &PinSession{
		state:        state,
		img:          normalized,
		bmp:          bmp,
		title:        title,
		displayScale: displayScale,
		baseW:        w,
		baseH:        h,
		scale:        1.0,
		opacity:      1.0,
		alwaysOnTop:  true,
		onCopy:       onCopy,
	}
}

// SetActions 配置保存和关闭全部贴图的附加回调。
func (p *PinSession) SetActions(onSave func(*image.NRGBA), onCloseAll func()) {
	p.onSave = onSave
	p.onCloseAll = onCloseAll
}

// SetRichActions 配置保存、编辑、PP-OCRv6 识字、复制文本与关闭全部贴图回调。
func (p *PinSession) SetRichActions(
	onSave func(*image.NRGBA),
	onEdit func(*image.NRGBA),
	onRecognize func(ctx context.Context, img *image.NRGBA, onProgress func(stage string, pct float64)) (*ocr.Result, error),
	onCopyText func(string),
	onCloseAll func(),
) {
	p.onSave = onSave
	p.onEdit = onEdit
	p.onRecognize = onRecognize
	p.onCopyText = onCopyText
	p.onCloseAll = onCloseAll
}

// SetMaxInitialSize 按屏幕工作区限制贴图初始显示缩放倍率，避免长截图或超大图撑出屏幕（仍保留 baseW/baseH 供 100% 还原）。
func (p *PinSession) SetMaxInitialSize(maxW, maxH int) {
	if maxW <= 0 || maxH <= 0 || p.baseW <= 0 || p.baseH <= 0 {
		return
	}
	s := 1.0
	if p.baseW > maxW {
		s = min(s, float64(maxW)/float64(p.baseW))
	}
	if p.baseH > maxH {
		s = min(s, float64(maxH)/float64(p.baseH))
	}
	if s < 0.25 {
		s = 0.25
	}
	p.scale = s
}

// InitialSize 返回贴图窗按当前初始倍率换算的逻辑宽高（DIP）。
func (p *PinSession) InitialSize() (int, int) {
	return max(60, int(math.Round(float64(p.baseW)*p.scale))),
		max(45, int(math.Round(float64(p.baseH)*p.scale)))
}

// AttachWindow 绑定原生贴图窗口句柄。
func (p *PinSession) AttachWindow(w *mygo.Window) {
	p.win = w
}

// UpdateImage 在原地更新贴图图像内容与尺寸（例如从编辑器保存回贴图）。
func (p *PinSession) UpdateImage(newImg *image.NRGBA, displayScale float64) {
	if newImg == nil || newImg.Bounds().Empty() || p.closed {
		return
	}
	if displayScale > 0 {
		p.displayScale = displayScale
	}
	normalized := clonePinNRGBA(newImg)
	p.img = normalized
	if p.bmp != nil {
		p.bmp.ReleasePixels()
	}
	p.bmp = ui.NewBitmap(normalized)
	p.baseW = max(80, int(math.Round(float64(normalized.Bounds().Dx())/p.displayScale)))
	p.baseH = max(60, int(math.Round(float64(normalized.Bounds().Dy())/p.displayScale)))
	p.resizeCentered(p.InitialSize())
	p.showToast("已更新贴图")
}

// Rotate90 顺时针旋转贴图 90° 并同步调整贴图窗口尺寸。
func (p *PinSession) Rotate90() {
	if p.img == nil || p.img.Bounds().Empty() {
		return
	}
	b := p.img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	rot := image.NewNRGBA(image.Rect(0, 0, srcH, srcW))
	for y := 0; y < srcH; y++ {
		srcRow := (b.Min.Y + y - p.img.Rect.Min.Y) * p.img.Stride
		nx := srcH - 1 - y
		for x := 0; x < srcW; x++ {
			sp := srcRow + (b.Min.X+x-p.img.Rect.Min.X)*4
			dp := x*rot.Stride + nx*4
			rot.Pix[dp] = p.img.Pix[sp]
			rot.Pix[dp+1] = p.img.Pix[sp+1]
			rot.Pix[dp+2] = p.img.Pix[sp+2]
			rot.Pix[dp+3] = p.img.Pix[sp+3]
		}
	}
	p.img = rot
	if p.bmp != nil {
		p.bmp.ReleasePixels()
	}
	p.bmp = ui.NewBitmap(rot)
	p.baseW, p.baseH = p.baseH, p.baseW
	p.resizeCentered(p.InitialSize())
	p.showToast("已旋转 90°")
}

// Close 关闭贴图窗口并释放显存位图。
func (p *PinSession) Close() {
	if p.closed {
		return
	}
	p.closed = true
	p.toastMu.Lock()
	cancel := p.ocrCancel
	p.ocrCancel = nil
	p.toastMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if p.bmp != nil {
		p.bmp.ReleasePixels()
		p.bmp = nil
	}
	if p.win != nil && !p.win.IsDestroyed() {
		p.win.Close()
	}
}

func (p *PinSession) showToast(msg string) {
	p.toastMu.Lock()
	p.toastText = msg
	p.toastUntil = time.Now().Add(1500 * time.Millisecond)
	p.toastMu.Unlock()
	if p.win != nil && !p.win.IsDestroyed() {
		win := p.win
		win.Update(func() {})
		go func() {
			time.Sleep(1550 * time.Millisecond)
			if !p.closed && !win.IsDestroyed() {
				win.Update(func() {})
			}
		}()
	}
}

func (p *PinSession) currentToast() string {
	p.toastMu.Lock()
	defer p.toastMu.Unlock()
	if p.toastText == "" || time.Now().After(p.toastUntil) {
		return ""
	}
	return p.toastText
}

// View 渲染无框贴图画面：防闪烁悬浮工具栏、状态气泡、中心锚点缩放、旋转、OCR 与快捷编辑。
func (p *PinSession) View(c *ui.Context) {
	t := p.state.Theme()
	uiTheme := t.UITheme()
	uiTheme.TooltipDelay = -1
	c.SetTheme(uiTheme)
	c.Root().Background(t.WindowBg)

	if c.Shortcut(0, ui.KeyEscape) {
		p.Close()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyC) && p.onCopy != nil && p.img != nil {
		p.onCopy(p.img)
		p.showToast("已复制图片")
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyS) && p.onSave != nil && p.img != nil {
		p.onSave(p.img)
		return
	}
	if c.Shortcut(0, ui.KeyR) {
		p.Rotate90()
		return
	}
	if c.Shortcut(0, ui.KeyE) && p.onEdit != nil && p.img != nil {
		p.onEdit(p.img)
		return
	}
	if c.Shortcut(0, ui.KeyO) && p.onRecognize != nil && p.img != nil {
		p.triggerOCR()
		return
	}
	if c.Shortcut(0, ui.Key0) {
		p.resetView()
		return
	}

	winW, _ := c.Size()

	root := ui.Box(c.Key("pin-surface")).
		Fill().
		DragWindow().
		Border(1, ui.RGBA(255, 255, 255, 0.42)).
		Draw(func(painter *ui.Painter, r ui.Rect) {
			if p.bmp != nil {
				painter.Image(p.bmp, r, ui.FillBox)
			}
			painter.Stroke(r, ui.RGBA(255, 255, 255, 0.42), 0, 1)
		}).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputScroll && ev.DY != 0 {
				p.applyScroll(ev.DY, ev.Mods&ui.Alt != 0)
				return true
			}
			return false
		})

	if root.RightClicked() && p.win != nil && !p.win.IsDestroyed() {
		p.showContextMenu()
	}

	if root.DoubleClicked() {
		p.Close()
		return
	}

	// 将 HUD 与气泡直接挂入 root 子树，确保鼠标移动到按钮上时 root.Hovered() 持续成立，消除闪烁
	root.Children(func() {
		if msg := p.currentToast(); msg != "" {
			ui.Row(c.Key("pin-toast")).
				Absolute().
				Top(10).
				Left(max(8, (winW-140)/2)).
				Padding(4, 10).
				Radius(12).
				Material(glass.Glass{Style: glass.Regular}).
				Center().
				Children(func() {
					ui.Text(c, msg).FontSize(11).Bold().TextColor(t.Text)
				})
		}

		if !root.Hovered() {
			return
		}

		compact := winW > 0 && winW < 285
		pct := fmt.Sprintf("%d%%", int(math.Round(p.opacity*100)))
		ui.Row(c.Key("pin-hud")).
			Absolute().
			Right(8).
			Bottom(8).
			Padding(3, 6).
			Gap(3).
			Radius(14).
			Material(glass.Glass{Style: glass.Regular}).
			AlignItems(ui.Center).
			Children(func() {
				decBtn := ui.ButtonBase(c.Key("pin-op-dec")).Size(20, 20).Radius(10).Center().Label("降低不透明度").Tooltip("降低不透明度 (⌥+滚轮)").Cursor(ui.CursorPointer)
				if decBtn.Hovered() {
					decBtn.Background(t.HoverBg)
				}
				decBtn.Children(func() {
					ui.Text(c, "−").FontSize(11).Bold().TextColor(t.Text)
				})
				if decBtn.Clicked() {
					p.stepOpacity(-0.10)
				}

				ui.Text(c, pct).FontSize(10).Bold().TextColor(t.Text)

				incBtn := ui.ButtonBase(c.Key("pin-op-inc")).Size(20, 20).Radius(10).Center().Label("提高不透明度").Tooltip("提高不透明度 (⌥+滚轮)").Cursor(ui.CursorPointer)
				if incBtn.Hovered() {
					incBtn.Background(t.HoverBg)
				}
				incBtn.Children(func() {
					ui.Text(c, "+").FontSize(11).Bold().TextColor(t.Text)
				})
				if incBtn.Clicked() {
					p.stepOpacity(0.10)
				}

				ui.Box(c).Size(1, 12).MarginX(2).Background(t.BorderStrong)

				if !compact {
					if p.onEdit != nil && p.img != nil {
						hudToolButton(c, t, "pin-edit", "编辑", "编辑与裁剪贴图 (E)", iconPen, false, func() {
							p.onEdit(p.img)
						})
					}
					if p.onRecognize != nil && p.img != nil {
						hudToolButton(c, t, "pin-ocr", "OCR", "识别并复制文字 (O)", iconOCR, p.ocrBusy, func() {
							p.triggerOCR()
						})
					}
					hudToolButton(c, t, "pin-rot", "旋转", "顺时针旋转 90° (R)", iconRotate, false, func() {
						p.Rotate90()
					})
					hudToolButton(c, t, "pin-top", "置顶", "切换始终置顶", iconPin, p.alwaysOnTop, func() {
						p.toggleAlwaysOnTop()
					})
					if p.onSave != nil && p.img != nil {
						hudToolButton(c, t, "pin-save", "保存", "导出 PNG (⌘S)", iconSave, false, func() {
							p.onSave(p.img)
						})
					}
				}

				copyBtn := ui.ButtonBase(c.Key("pin-copy-btn")).Height(22).Padding(0, 7).Radius(11).Center().Label("复制贴图").Tooltip("复制图片 (⌘C)").Cursor(ui.CursorPointer)
				if copyBtn.Hovered() {
					copyBtn.Background(t.HoverBg)
				}
				copyBtn.Children(func() {
					ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
						renderKubaiIconHover(c, "pin-copy", iconCopy, 12, t.Text, copyBtn.Hovered())
						ui.Text(c, "复制").FontSize(10).Bold().TextColor(t.Text)
					})
				})
				if copyBtn.Clicked() && p.onCopy != nil && p.img != nil {
					p.onCopy(p.img)
					p.showToast("已复制图片")
				}

				closeBtn := ui.ButtonBase(c.Key("pin-close-btn")).Size(22, 22).Radius(11).Center().Label("关闭贴图").Tooltip("关闭贴图 (Esc)").Cursor(ui.CursorPointer)
				if closeBtn.Hovered() {
					closeBtn.Background(t.DangerSoft)
				}
				closeBtn.Children(func() {
					fg := t.Text
					if closeBtn.Hovered() {
						fg = t.Danger
					}
					renderKubaiIconHover(c, "pin-close", iconClose, 12, fg, closeBtn.Hovered())
				})
				if closeBtn.Clicked() {
					p.Close()
				}
			})
	})
}

func (p *PinSession) triggerOCR() {
	if p.onRecognize == nil || p.img == nil || p.ocrBusy {
		return
	}
	src := clonePinNRGBA(p.img)
	ctx, cancel := context.WithCancel(context.Background())
	p.toastMu.Lock()
	p.ocrCancel = cancel
	p.ocrBusy = true
	p.toastMu.Unlock()
	p.showToast("正在识别文字…")

	go func() {
		res, err := p.onRecognize(ctx, src, func(stage string, pct float64) {
			if pct > 0 && pct < 1 {
				p.showToast(fmt.Sprintf("%s %.0f%%", stage, pct*100))
			}
		})
		p.toastMu.Lock()
		p.ocrBusy = false
		p.ocrCancel = nil
		p.toastMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			p.showToast("识别失败")
			return
		}
		if res == nil || res.FullText == "" {
			p.showToast("未识别到文字")
			return
		}
		if p.onCopyText != nil {
			p.onCopyText(res.FullText)
		}
		p.showToast(fmt.Sprintf("已识别并复制 %d 行", len(res.Lines)))
	}()
}

func (p *PinSession) toggleAlwaysOnTop() {
	p.alwaysOnTop = !p.alwaysOnTop
	if p.win != nil && !p.win.IsDestroyed() {
		p.win.SetAlwaysOnTop(p.alwaysOnTop)
	}
	if p.alwaysOnTop {
		p.showToast("已开启置顶")
	} else {
		p.showToast("已取消置顶")
	}
}

func (p *PinSession) resetView() {
	p.scale = 1.0
	p.opacity = 1.0
	p.resizeCentered(p.baseW, p.baseH)
	if p.win != nil && !p.win.IsDestroyed() {
		p.win.SetOpacity(1.0)
	}
	p.showToast("已还原 100%")
}

func (p *PinSession) resizeCentered(nw, nh int) {
	nw = max(60, nw)
	nh = max(45, nh)
	if p.win == nil || p.win.IsDestroyed() {
		return
	}
	b := p.win.Bounds()
	if b.Width > 0 && b.Height > 0 {
		cx := b.X + b.Width/2
		cy := b.Y + b.Height/2
		p.win.SetBounds(mygo.Rectangle{
			X:      cx - nw/2,
			Y:      cy - nh/2,
			Width:  nw,
			Height: nh,
		})
		return
	}
	p.win.SetSize(nw, nh)
}

func (p *PinSession) stepOpacity(delta float64) {
	p.opacity = clampFloat64(p.opacity+delta, 0.20, 1.0)
	if p.win != nil && !p.win.IsDestroyed() {
		p.win.SetOpacity(p.opacity)
	}
	p.showToast(fmt.Sprintf("不透明度 %d%%", int(math.Round(p.opacity*100))))
}

func (p *PinSession) applyScroll(dy float32, adjustOpacity bool) {
	dir := 1.0
	if dy > 0 {
		dir = -1.0
	}

	if adjustOpacity {
		p.stepOpacity(dir * 0.08)
		return
	}

	p.scale = clampFloat64(p.scale+dir*0.10, 0.25, 4.0)
	nw := max(60, int(math.Round(float64(p.baseW)*p.scale)))
	nh := max(45, int(math.Round(float64(p.baseH)*p.scale)))
	p.resizeCentered(nw, nh)
	p.showToast(fmt.Sprintf("缩放 %d%%", int(math.Round(p.scale*100))))
}

func (p *PinSession) showContextMenu() {
	items := []*mygo.MenuItem{
		{
			Label:       "复制图片",
			Accelerator: "CmdOrCtrl+C",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if p.onCopy != nil && p.img != nil {
					p.onCopy(p.img)
					p.showToast("已复制图片")
				}
			},
		},
		{
			Label:       "导出 PNG…",
			Accelerator: "CmdOrCtrl+S",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if p.onSave != nil && p.img != nil {
					p.onSave(p.img)
				}
			},
		},
		mygo.Separator(),
	}
	if p.onEdit != nil && p.img != nil {
		items = append(items, &mygo.MenuItem{
			Label:       "编辑与裁剪…",
			Accelerator: "E",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				p.onEdit(p.img)
			},
		})
	}
	if p.onRecognize != nil && p.img != nil {
		items = append(items, &mygo.MenuItem{
			Label:       "识别文字并复制 (PP-OCRv6)",
			Accelerator: "O",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				p.triggerOCR()
			},
		})
	}
	items = append(items,
		&mygo.MenuItem{
			Label:       "顺时针旋转 90°",
			Accelerator: "R",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				p.Rotate90()
			},
		},
		&mygo.MenuItem{
			Label:       "还原 100% 大小与不透明",
			Accelerator: "0",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				p.resetView()
			},
		},
		&mygo.MenuItem{
			Label:   "始终置顶",
			Type:    mygo.MenuItemCheckbox,
			Checked: p.alwaysOnTop,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				p.toggleAlwaysOnTop()
			},
		},
		mygo.Separator(),
		&mygo.MenuItem{
			Label:       "关闭贴图",
			Accelerator: "Escape",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				p.Close()
			},
		},
	)
	if p.onCloseAll != nil {
		items = append(items, &mygo.MenuItem{
			Label: "关闭全部贴图",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				p.onCloseAll()
			},
		})
	}
	mygo.NewMenu(items).Popup(p.win)
}

func clonePinNRGBA(img *image.NRGBA) *image.NRGBA {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}

func clampFloat64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
