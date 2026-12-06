package zestui

import (
	"fmt"
	"image"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/capture"
	"github.com/zest-app/zest/internal/scroll"
	"github.com/zest-app/zest/internal/stitch"
)

// ScrollCallbacks 定义滚动长截图完成或取消时的外部动作回调。
type ScrollCallbacks struct {
	OnCopyImage func(img *image.NRGBA, dims string)
	OnSaveImage func(img *image.NRGBA, dims string)
	OnPinImage  func(img *image.NRGBA, dims string, screenX, screenY int)
	OnEditImage func(img *image.NRGBA, dims string)
	OnClosed    func()
}

// ScrollSession 管理一次滚动长截图的选区高亮框、控制胶囊、实时预览条与增量拼接线程。
type ScrollSession struct {
	state   *AppState
	display mygo.Display
	sel     image.Rectangle
	cb      ScrollCallbacks

	frameWin   *mygo.Window
	barWin     *mygo.Window
	previewWin *mygo.Window

	mu             sync.Mutex
	stitcher       *stitch.ScrollStitcher
	capturer       *capture.RectCapturer
	autoScroll     bool
	paused         bool
	unchangedCount  int
	lostCount       int
	liveCandidate   *image.NRGBA
	liveCandidateAt time.Time
	uncertainSince  time.Time
	statusText      string
	closed         bool
	started        bool
	stopCh         chan struct{}

	previewBmp *ui.Bitmap
	previewW   int
	previewH   int
	hoverTip   string

	captureFn func() (*image.NRGBA, error)
	wheelAtFn func(screenX, screenY, deltaPx int) error
}

// NewScrollSession 创建滚动长截图会话（默认手动丝滑滚动跟踪，支持一键切换像素步进自动滚动）。
func NewScrollSession(state *AppState, display mygo.Display, sel image.Rectangle, cb ScrollCallbacks) *ScrollSession {
	autoDedupe := true
	if state != nil {
		autoDedupe = state.Cfg.AutoDedupe
	}
	normSel := sel.Canon()
	capturer, _ := capture.NewRectCapturer(display, normSel)
	s := &ScrollSession{
		state:      state,
		display:    display,
		sel:        normSel,
		cb:         cb,
		stitcher:   stitch.NewScrollStitcher(autoDedupe),
		capturer:   capturer,
		autoScroll: false,
		statusText: "请滚动目标区域",
		stopCh:     make(chan struct{}),
	}
	s.captureFn = func() (*image.NRGBA, error) {
		if s.capturer != nil {
			return s.capturer.Capture()
		}
		return capture.CaptureRect(s.display, s.sel)
	}
	s.wheelAtFn = scroll.InjectWheelAt
	return s
}

// AttachWindows 绑定边框指示窗、底部控制栏与侧边实时缩略预览窗口。
func (s *ScrollSession) AttachWindows(frameWin, barWin, previewWin *mygo.Window) {
	s.mu.Lock()
	s.frameWin = frameWin
	s.barWin = barWin
	s.previewWin = previewWin
	s.mu.Unlock()
}

// Start 启动高帧率采样与可选的智能像素滚动协程。
func (s *ScrollSession) Start() {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	if s.autoScroll {
		s.statusText = "自动滚动中"
	} else {
		s.statusText = "请滚动目标区域"
	}
	s.mu.Unlock()

	go func() {
		if img, err := s.captureFn(); err == nil && img != nil {
			s.IngestFrame(img)
		}

		ticker := time.NewTicker(65 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				s.mu.Lock()
				paused := s.paused
				auto := s.autoScroll
				closed := s.closed
				s.mu.Unlock()
				if closed || paused {
					continue
				}

				if auto {
					s.runAutoScrollStep()
					continue
				}

				if img, err := s.captureFn(); err == nil && img != nil {
					s.ingestLiveManualFrame(img, time.Now())
				}
			}
		}
	}()
}

func (s *ScrollSession) runAutoScrollStep() {
	if s.wheelAtFn == nil {
		return
	}
	stepPx := -min(260, max(90, (s.sel.Dy()*38)/100))
	targetX := s.display.Bounds.X + s.sel.Min.X + (s.sel.Dx()*45)/100
	targetY := s.display.Bounds.Y + s.sel.Min.Y + s.sel.Dy()/2

	if err := s.wheelAtFn(targetX, targetY, stepPx); err != nil {
		s.mu.Lock()
		s.autoScroll = false
		s.statusText = "请手动滚动"
		s.mu.Unlock()
		s.redrawWindows()
		return
	}

	// 等待平滑滚动动画完全停稳后再采样，避免截到半透明重影或回弹中间帧
	var prev, settled *image.NRGBA
	for i := 0; i < 9; i++ {
		select {
		case <-s.stopCh:
			return
		case <-time.After(45 * time.Millisecond):
		}
		img, err := s.captureFn()
		if err != nil || img == nil {
			continue
		}
		settled = img
		if prev != nil && i >= 1 && stitch.FramesNearlyIdentical(prev, img) {
			break
		}
		prev = img
	}
	if settled != nil {
		s.IngestFrame(settled)
	}
}

// IngestFrame 向拼接器投喂一帧截图，处理精确对齐、回滚屏蔽、失配提示与实时预览更新。
func (s *ScrollSession) IngestFrame(img *image.NRGBA) {
	s.ingestFrameWithOptions(img, time.Now(), false)
}

func (s *ScrollSession) ingestLiveManualFrame(img *image.NRGBA, now time.Time) {
	s.ingestFrameWithOptions(img, now, true)
}

func (s *ScrollSession) ingestFrameWithOptions(img *image.NRGBA, now time.Time, debounceLost bool) {
	if img == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if s.liveCandidate == nil || stitch.MotionDifference(s.liveCandidate, img) > 0.7 {
		s.liveCandidate = img
		s.liveCandidateAt = now
	}
	settled := now.Sub(s.liveCandidateAt) >= 120*time.Millisecond

	added, st, _ := s.stitcher.AppendDetailed(img)
	needPreview := false

	switch st {
	case stitch.StitchUnchanged:
		s.uncertainSince = time.Time{}
		s.unchangedCount++
		if s.autoScroll && s.unchangedCount >= 3 {
			s.autoScroll = false
			s.paused = true
			s.statusText = "已到达底部"
		}
	case stitch.StitchOK:
		s.uncertainSince = time.Time{}
		s.unchangedCount = 0
		s.lostCount = 0
		if s.autoScroll && !s.paused {
			s.statusText = "自动滚动中"
		} else if !s.paused {
			if s.stitcher.FrameCount() == 1 {
				s.statusText = "请滚动目标区域"
			} else {
				s.statusText = "手动拼接中"
			}
		}
		if added > 0 || s.previewBmp == nil {
			needPreview = true
		}
	case stitch.StitchReverse:
		s.uncertainSince = time.Time{}
		s.unchangedCount = 0
		s.lostCount = 0
		if !s.paused && !s.autoScroll {
			s.statusText = "已忽略回滚"
		}
	case stitch.StitchLost, stitch.StitchAmbiguous:
		s.unchangedCount = 0
		if !debounceLost {
			s.lostCount++
			if s.lostCount >= 2 {
				s.statusText = "滚动过快，请稍回滚"
			}
		} else {
			if s.uncertainSince.IsZero() {
				s.uncertainSince = now
			}
			if settled && now.Sub(s.uncertainSince) >= 650*time.Millisecond {
				s.lostCount = max(s.lostCount, 2)
				s.statusText = "暂未对齐，请稍停或略回滚"
			}
		}
	}

	if needPreview {
		s.refreshPreviewLocked()
	}
	s.mu.Unlock()
	s.redrawWindows()
}

func (s *ScrollSession) refreshPreviewLocked() {
	const targetW = 118
	const maxH = 340

	thumb := s.stitcher.Preview(targetW, maxH)
	if thumb == nil || thumb.Bounds().Empty() {
		return
	}
	if s.previewBmp != nil {
		s.previewBmp.ReleasePixels()
	}
	s.previewBmp = ui.NewBitmap(thumb)
	s.previewW = thumb.Bounds().Dx()
	s.previewH = thumb.Bounds().Dy()
}

// Undo 撤回最近一段已拼接画面，暂停采集并将预览与状态回退至上一步。
func (s *ScrollSession) Undo() bool {
	s.mu.Lock()
	if s.closed || !s.stitcher.Undo() {
		s.mu.Unlock()
		return false
	}
	s.paused = true
	s.autoScroll = false
	s.unchangedCount = 0
	s.lostCount = 0
	s.uncertainSince = time.Time{}
	s.statusText = "已撤回上一段"
	s.refreshPreviewLocked()
	s.mu.Unlock()
	s.redrawWindows()
	return true
}

// Stats 返回当前拼接帧数、输出像素尺寸、失配计数与暂停/自动状态快照。
func (s *ScrollSession) Stats() (frames, outW, outH int, autoScroll, paused bool, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, h := s.stitcher.Size()
	return s.stitcher.FrameCount(), w, h, s.autoScroll, s.paused, s.statusText
}

// ToggleAutoScroll 切换自动像素滚动与手动实时追踪模式。
func (s *ScrollSession) ToggleAutoScroll() {
	s.mu.Lock()
	s.autoScroll = !s.autoScroll
	s.unchangedCount = 0
	s.lostCount = 0
	if s.autoScroll {
		s.paused = false
		s.statusText = "自动滚动中"
	} else if !s.paused {
		s.statusText = "请滚动目标区域"
	}
	s.mu.Unlock()
	s.redrawWindows()
}

// TogglePause 暂停或恢复滚动采样。
func (s *ScrollSession) TogglePause() {
	s.mu.Lock()
	s.paused = !s.paused
	s.lostCount = 0
	if s.paused {
		s.statusText = "已暂停"
	} else if s.autoScroll {
		s.statusText = "自动滚动中"
	} else {
		s.statusText = "手动拼接中"
	}
	s.mu.Unlock()
	s.redrawWindows()
}

// Close 安全停止采集协程、释放抓帧与预览显存资源并关闭窗口。
func (s *ScrollSession) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.stopCh)
	fw, bw, pw := s.frameWin, s.barWin, s.previewWin
	capRef := s.capturer
	s.capturer = nil
	if s.previewBmp != nil {
		s.previewBmp.ReleasePixels()
		s.previewBmp = nil
	}
	s.mu.Unlock()

	if capRef != nil {
		capRef.Close()
	}

	closeWin := func(w *mygo.Window) {
		if w != nil && !w.IsDestroyed() {
			w.Close()
		}
	}
	closeWin(bw)
	closeWin(pw)
	closeWin(fw)
	if s.cb.OnClosed != nil {
		s.cb.OnClosed()
	}
}

// FrameView 渲染透明鼠标穿透的滚动捕获边框指示层（位于抓帧区域外侧）。
func (s *ScrollSession) FrameView(c *ui.Context) {
	t := s.state.Theme()
	c.Root().Background(ui.Transparent)

	ui.Box(c.Key("scroll-frame-outline")).
		Fill().
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Stroke(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)}, t.Accent, 2, 2)
		})
}

// PreviewView 渲染选区旁边的实时缩略长图预览条。
func (s *ScrollSession) PreviewView(c *ui.Context) {
	t := s.state.Theme()
	c.SetTheme(t.UITheme())
	c.Root().Background(ui.Transparent)

	s.mu.Lock()
	bmp := s.previewBmp
	pw, ph := s.previewW, s.previewH
	frames := s.stitcher.FrameCount()
	outW, outH := s.stitcher.Size()
	lost := s.lostCount
	s.mu.Unlock()

	borderCol := t.GlassRim
	if lost >= 2 {
		borderCol = t.Danger
	}

	ui.Column(c.Key("scroll-preview-card")).
		Fill().
		Padding(8).
		Gap(6).
		Radius(14).
		Border(1, borderCol).
		Material(glass.Glass{Style: glass.Regular}).
		Children(func() {
			ui.Box(c).
				Grow(1).
				FillWidth().
				Radius(8).
				Background(ui.RGBA(0, 0, 0, 0.16)).
				Center().
				Children(func() {
					if bmp != nil && pw > 0 && ph > 0 {
						ui.Image(c, bmp).Size(float32(pw), float32(ph))
					} else {
						ui.Text(c, "等待滚动…").FontSize(10.5).TextColor(t.TextMuted)
					}
				})

			meta := fmt.Sprintf("%d×%d · %d帧", outW, outH, frames)
			ui.Row(c).FillWidth().Center().Children(func() {
				ui.Text(c, meta).FontSize(10).Bold().TextColor(t.TextSecondary)
			})
		})
}

// BarView 渲染浮动在选区下方的液态玻璃滚动长截图控制胶囊。
func (s *ScrollSession) BarView(c *ui.Context) {
	t := s.state.Theme()
	uiTheme := t.UITheme()
	uiTheme.TooltipDelay = -1
	c.SetTheme(uiTheme)
	c.Root().Background(ui.Transparent)

	if c.Shortcut(0, ui.KeyEscape) {
		s.Close()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyS) {
		s.commitSave()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyZ) {
		s.Undo()
		return
	}
	if c.Shortcut(0, ui.KeyEnter) || c.Shortcut(ui.Cmd, ui.KeyC) {
		s.commitCopy()
		return
	}

	s.mu.Lock()
	frames := s.stitcher.FrameCount()
	outW, outH := s.stitcher.Size()
	auto := s.autoScroll
	paused := s.paused
	canUndo := s.stitcher.CanUndo()
	status := s.statusText
	lost := s.lostCount
	s.mu.Unlock()

	ui.Row(c.Key("scroll-control-bar")).
		Fill().
		Padding(0, 10).
		Gap(5).
		Radius(24).
		Material(glass.Glass{Style: glass.Regular}).
		AlignItems(ui.Center).
		Children(func() {
			dotCol := t.Success
			if lost >= 2 {
				dotCol = t.Danger
			} else if paused {
				dotCol = t.Warn
			}
			ui.Box(c).Size(8, 8).Radius(4).Background(dotCol)

			info := fmt.Sprintf("%s · %d帧 · %d×%d", status, frames, outW, outH)
			txtCol := t.Text
			if lost >= 2 {
				txtCol = t.Danger
			} else if s.hoverTip != "" {
				info = fmt.Sprintf("%s · %d帧 · %d×%d", s.hoverTip, frames, outW, outH)
				txtCol = t.Accent
			}
			ui.Text(c, info).FontSize(11).TextColor(txtCol).SingleLine().Grow(1).MinWidth(0)

			nextHoverTip := ""
			undoFg := t.TextSecondary
			if !canUndo {
				undoFg = t.TextMuted
			}
			undoBtn := ui.ButtonBase(c.Key("scroll-undo")).
				Height(30).
				Padding(0, 7).
				Radius(15).
				Center().
				Disabled(!canUndo).
				Label("撤回").
				Tooltip("撤回上一段 (⌘Z)")
			if !canUndo {
				undoBtn.Opacity(0.38)
			} else {
				undoBtn.Cursor(ui.CursorPointer)
				if undoBtn.Hovered() {
					undoFg = t.Text
					undoBtn.Background(t.HoverBg)
					nextHoverTip = "撤回上一段"
				}
			}
			undoBtn.Children(func() {
				renderKubaiIconHover(c, "hud-scroll-undo", iconUndo, 15, undoFg, canUndo && undoBtn.Hovered())
			})
			if undoBtn.Clicked() {
				s.Undo()
			}

			autoLabel := "自动滚"
			autoTip := "切换自动滚动"
			if auto {
				autoLabel = "自动中"
				autoTip = "切换手动滚动"
			}
			if hudToolButton(c, t, "scroll-auto", autoLabel, autoTip, iconScroll, auto, func() {
				s.ToggleAutoScroll()
			}) {
				nextHoverTip = autoTip
			}

			pauseLabel := "暂停"
			pauseTip := "暂停拼接"
			pauseIcon := iconPause
			if paused {
				pauseLabel = "继续"
				pauseTip = "继续拼接"
				pauseIcon = iconPlay
			}
			if hudToolButton(c, t, "scroll-pause", pauseLabel, pauseTip, pauseIcon, paused, func() {
				s.TogglePause()
			}) {
				nextHoverTip = pauseTip
			}

			if s.cb.OnEditImage != nil {
				if hudToolButton(c, t, "scroll-edit", "编辑", "编辑与裁剪长图", iconPen, false, func() {
					s.commitEdit()
				}) {
					nextHoverTip = "编辑与裁剪长图"
				}
			}
			if hudToolButton(c, t, "scroll-pin", "贴图", "贴图置顶", iconPin, false, func() {
				s.commitPin()
			}) {
				nextHoverTip = "贴图置顶"
			}
			if hudToolButton(c, t, "scroll-save", "保存", "保存长图 (⌘S)", iconSave, false, func() {
				s.commitSave()
			}) {
				nextHoverTip = "保存长图"
			}

			copyBtn := ui.ButtonBase(c.Key("scroll-copy")).
				Height(30).
				Padding(0, 12).
				Radius(15).
				Material(glass.Glass{Interactive: true, Tint: t.Accent}).
				Center().
				Label("完成并复制").
				Tooltip("完成并复制 (↵)").
				Cursor(ui.CursorPointer)
			copyBtn.Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					renderKubaiIconHover(c, "hud-scroll-copy", iconCopy, 13, t.AccentFg, copyBtn.Hovered())
					ui.Text(c, "复制").FontSize(11.5).Bold().TextColor(t.AccentFg)
				})
			})
			if copyBtn.Hovered() {
				nextHoverTip = "完成并复制"
			}
			if copyBtn.Clicked() {
				s.commitCopy()
			}

			if hudToolButton(c, t, "scroll-cancel", "取消", "取消长截图 (Esc)", iconClose, false, func() {
				s.Close()
			}) {
				nextHoverTip = "取消长截图"
			}
			if nextHoverTip != s.hoverTip {
				s.hoverTip = nextHoverTip
				if s.barWin != nil && !s.barWin.IsDestroyed() {
					s.barWin.Invalidate()
				}
			}
		})
}

func (s *ScrollSession) snapshotResult() (*image.NRGBA, string) {
	s.mu.Lock()
	img := s.stitcher.Result()
	s.mu.Unlock()
	if img == nil {
		return nil, "0 × 0"
	}
	dims := fmt.Sprintf("%d × %d", img.Bounds().Dx(), img.Bounds().Dy())
	return img, dims
}

func (s *ScrollSession) commitCopy() {
	img, dims := s.snapshotResult()
	s.Close()
	if img != nil && s.cb.OnCopyImage != nil {
		s.cb.OnCopyImage(img, dims)
	}
}

func (s *ScrollSession) commitSave() {
	img, dims := s.snapshotResult()
	s.Close()
	if img != nil && s.cb.OnSaveImage != nil {
		s.cb.OnSaveImage(img, dims)
	}
}

func (s *ScrollSession) commitPin() {
	img, dims := s.snapshotResult()
	sx := s.display.Bounds.X + s.sel.Min.X
	sy := s.display.Bounds.Y + s.sel.Min.Y
	s.Close()
	if img != nil && s.cb.OnPinImage != nil {
		s.cb.OnPinImage(img, dims, sx, sy)
	}
}

func (s *ScrollSession) commitEdit() {
	img, dims := s.snapshotResult()
	s.Close()
	if img != nil && s.cb.OnEditImage != nil {
		s.cb.OnEditImage(img, dims)
	}
}

func (s *ScrollSession) redrawWindows() {
	s.mu.Lock()
	bw, pw := s.barWin, s.previewWin
	s.mu.Unlock()
	if bw != nil && !bw.IsDestroyed() {
		bw.Update(func() {})
	}
	if pw != nil && !pw.IsDestroyed() {
		pw.Update(func() {})
	}
}
