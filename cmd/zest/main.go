package main

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/capture"
	"github.com/zest-app/zest/internal/config"
	"github.com/zest-app/zest/internal/icon"
	"github.com/zest-app/zest/internal/ocr"
	"github.com/zest-app/zest/internal/rightclick"
	"github.com/zest-app/zest/internal/sysutil"
	zestui "github.com/zest-app/zest/internal/ui"
	"github.com/zest-app/zest/internal/updater"
)

type captureMode int

const (
	modeRegion captureMode = iota
	modeWindow
	modeScrollSelect
)

func main() {
	store, err := config.Load()
	if err != nil {
		log.Printf("zest: load config fallback to defaults: %v", err)
	}

	// 若由原生右键扩展通过 --rc-action 调用，无 GUI 的指令直接执行并退出
	if handled, out, cliErr := rightclick.ExecuteCLI(os.Args[1:], store); handled {
		if out != "" {
			fmt.Println(out)
		}
		if cliErr != nil {
			fmt.Fprintln(os.Stderr, cliErr)
			os.Exit(1)
		}
		return
	}

	visionPinPath := parseVisionPinArg(os.Args[1:])
	state := zestui.NewAppState(store)

	ocrDir := ""
	if store != nil {
		ocrDir = filepath.Join(store.Dir(), "ocr")
	}
	ocrEngine := ocr.NewEngine(ocr.Options{Dir: ocrDir})
	defer ocrEngine.Close()

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)

	var (
		quitting      bool
		prefsWin      *mygo.Window
		captureActive atomic.Bool

		pinsMu          sync.Mutex
		activePins      = make(map[*zestui.PinSession]struct{})
		refreshTrayMenu func()
	)

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		quitting = true
	})

	mygo.App.OnOpenURL(func(rawURL string) {
		go func() {
			handled, out, urlErr := rightclick.ExecuteURL(rawURL, store)
			if !handled {
				return
			}
			if urlErr != nil {
				log.Printf("zest: handle url %q failed: %v", rawURL, urlErr)
				state.SetStatus("右键操作失败: " + urlErr.Error())
				return
			}
			if store != nil {
				cfg := store.Get()
				mygo.RunOnMain(func() {
					state.Cfg = cfg
					state.RefreshAll()
				})
			}
			if out != "" {
				state.SetStatus("已完成右键操作: " + out)
			} else {
				state.SetStatus("已完成右键操作")
			}
		}()
	})

	copyImageToClipboard := func(img *image.NRGBA, dims string, scale float64) {
		go func() {
			data, err := capture.EncodePNG(img)
			if err != nil {
				log.Printf("zest: encode png failed: %v", err)
				return
			}
			mygo.Clipboard.WriteImage(data)
			state.AddRecentCaptureWithScale("选区捕获", dims, scale, img)
			state.SetStatus("已复制 " + dims)
		}()
	}

	saveImageWithDialog := func(img *image.NRGBA, dims string, scale float64) {
		go func() {
			data, err := capture.EncodePNG(img)
			if err != nil {
				log.Printf("zest: encode png failed: %v", err)
				return
			}
			defaultName := fmt.Sprintf("Zest_%s.png", time.Now().Format("20060102_150405"))
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
				DefaultPath: defaultName,
			})
			if err != nil || path == "" {
				return
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				log.Printf("zest: save png failed: %v", err)
				state.SetStatus("保存失败")
				return
			}
			state.AddRecentCaptureWithScale("已保存", dims, scale, img)
			state.SetStatus("已保存 " + dims)
		}()
	}

	closeAllPins := func() {
		pinsMu.Lock()
		list := make([]*zestui.PinSession, 0, len(activePins))
		for p := range activePins {
			list = append(list, p)
		}
		pinsMu.Unlock()
		mygo.RunOnMain(func() {
			for _, p := range list {
				p.Close()
			}
		})
	}

	var openPinWindow func(img *image.NRGBA, title string, screenX, screenY int, scale float64)

	openImageEditor := func(img *image.NRGBA, title string, scale float64, targetPin *zestui.PinSession) {
		if img == nil {
			return
		}
		if scale <= 0 {
			scale = 1
		}
		mygo.RunOnMain(func() {
			cursor := mygo.Screen.CursorScreenPoint()
			display := mygo.Screen.DisplayNearestPoint(cursor)
			if display.Bounds.Width <= 0 || display.Bounds.Height <= 0 {
				display = mygo.Screen.PrimaryDisplay()
			}
			area := display.WorkArea
			if area.Width <= 0 || area.Height <= 0 {
				area = display.Bounds
			}
			maxW := max(720, (area.Width*84)/100)
			maxH := max(520, (area.Height*86)/100)

			var edWin *mygo.Window
			edSess := zestui.NewImageEditorSession(state, img, title, scale, zestui.ImageEditorCallbacks{
				OnCopyImage: func(out *image.NRGBA, dims string) {
					copyImageToClipboard(out, dims, scale)
				},
				OnSaveImage: func(out *image.NRGBA, dims string) {
					saveImageWithDialog(out, dims, scale)
				},
				OnPinImage: func(out *image.NRGBA, dims string) {
					if targetPin != nil {
						targetPin.UpdateImage(out, scale)
						return
					}
					state.AddRecentCaptureWithScale("长图编辑", dims, scale, out)
					cx := area.X + max(20, (area.Width-int(float64(out.Bounds().Dx())/scale))/2)
					cy := area.Y + 40
					openPinWindow(out, dims, cx, cy, scale)
				},
				OnCopyText: func(text string) {
					mygo.Clipboard.WriteText(text)
					state.SetStatus("已复制文本 " + text)
				},
				OnRecognize: ocrEngine.Recognize,
				OnClosed: func() {
					state.UnregisterWindow(edWin)
				},
			})

			w, h := edSess.InitialWindowSize(maxW, maxH)
			edWin = mygo.NewWindow(mygo.WindowOptions{
				Title:           "Zest 编辑",
				Width:           w,
				Height:          h,
				MinWidth:        640,
				MinHeight:       460,
				UseContentSize:  true,
				TitleBarStyle:   "hiddenInset",
				Vibrancy:        mygo.VibrancyGlass,
				BackgroundColor: "transparent",
				Content:         ui.View(edSess.View),
			})
			edSess.AttachWindow(edWin)
			state.RegisterWindow(edWin)
			edWin.OnClosed(func() {
				edSess.Close()
			})
			edWin.Show()
			edWin.Focus()
		})
	}

	openPinWindow = func(img *image.NRGBA, title string, screenX, screenY int, scale float64) {
		if img == nil {
			return
		}
		if scale <= 0 {
			scale = 1
		}
		pin := zestui.NewPinSession(state, img, title, scale, func(src *image.NRGBA) {
			copyImageToClipboard(src, title, scale)
		})
		pin.SetRichActions(
			func(src *image.NRGBA) {
				saveImageWithDialog(src, title, scale)
			},
			func(src *image.NRGBA) {
				openImageEditor(src, title, scale, pin)
			},
			ocrEngine.Recognize,
			func(text string) {
				mygo.Clipboard.WriteText(text)
				state.SetStatus("已复制文本 " + text)
			},
			closeAllPins,
		)

		mygo.RunOnMain(func() {
			display := mygo.Screen.DisplayNearestPoint(mygo.Point{X: screenX, Y: screenY})
			if display.Bounds.Width <= 0 || display.Bounds.Height <= 0 {
				display = mygo.Screen.PrimaryDisplay()
			}
			area := display.WorkArea
			if area.Width <= 0 || area.Height <= 0 {
				area = display.Bounds
			}
			pin.SetMaxInitialSize(max(240, (area.Width*78)/100), max(200, (area.Height*78)/100))
			w, h := pin.InitialSize()

			px := max(area.X+8, min(screenX, area.X+area.Width-w-8))
			py := max(area.Y+8, min(screenY, area.Y+area.Height-h-8))

			win := mygo.NewWindow(mygo.WindowOptions{
				Title:          "Zest Pin",
				X:              px,
				Y:              py,
				Width:          w,
				Height:         h,
				UseContentSize: true,
				Frameless:      true,
				AlwaysOnTop:    true,
				Panel:          true,
				SkipTaskbar:    true,
				CornerRadius:   8,
				Content:        ui.View(pin.View),
			})
			pin.AttachWindow(win)
			state.RegisterWindow(win)

			pinsMu.Lock()
			activePins[pin] = struct{}{}
			pinsMu.Unlock()
			if refreshTrayMenu != nil {
				refreshTrayMenu()
			}

			win.OnClosed(func() {
				state.UnregisterWindow(win)
				pinsMu.Lock()
				delete(activePins, pin)
				pinsMu.Unlock()
				pin.Close()
				if refreshTrayMenu != nil {
					refreshTrayMenu()
				}
			})
			win.Show()
			sysutil.ConfigureFloatingOverlay(win)
		})
	}

	startScrollCapture := func(display mygo.Display, sel image.Rectangle) {
		if sel.Dx() < 12 || sel.Dy() < 12 {
			captureActive.Store(false)
			return
		}
		scale := display.ScaleFactor
		if scale <= 0 {
			scale = 1
		}

		mygo.RunOnMain(func() {
			var frameWin, barWin, previewWin *mygo.Window
			sess := zestui.NewScrollSession(state, display, sel, zestui.ScrollCallbacks{
				OnCopyImage: func(img *image.NRGBA, dims string) {
					copyImageToClipboard(img, dims, scale)
				},
				OnSaveImage: func(img *image.NRGBA, dims string) {
					saveImageWithDialog(img, dims, scale)
				},
				OnPinImage: func(img *image.NRGBA, title string, sx, sy int) {
					state.AddRecentCaptureWithScale("滚动长图", title, scale, img)
					openPinWindow(img, title, sx, sy, scale)
				},
				OnEditImage: func(img *image.NRGBA, dims string) {
					state.AddRecentCaptureWithScale("滚动长图", dims, scale, img)
					openImageEditor(img, dims, scale, nil)
				},
				OnClosed: func() {
					state.UnregisterWindow(frameWin)
					state.UnregisterWindow(barWin)
					state.UnregisterWindow(previewWin)
					captureActive.Store(false)
				},
			})

			frameWin = mygo.NewWindow(mygo.WindowOptions{
				Title:             "Zest Scroll Frame",
				X:                 display.Bounds.X + sel.Min.X - 3,
				Y:                 display.Bounds.Y + sel.Min.Y - 3,
				Width:             sel.Dx() + 6,
				Height:            sel.Dy() + 6,
				Frameless:         true,
				AlwaysOnTop:       true,
				Panel:             true,
				SkipTaskbar:       true,
				Transparent:       true,
				BackgroundColor:   "transparent",
				IgnoreMouseEvents: true,
				DisableResize:     true,
				DisableMove:       true,
				DisableShadow:     true,
				Content:           ui.View(sess.FrameView),
			})

			const barW = 628
			const barH = 48
			barX := display.Bounds.X + sel.Max.X - barW
			if barX < display.Bounds.X+8 {
				barX = display.Bounds.X + 8
			}
			if barX+barW > display.Bounds.X+display.Bounds.Width-8 {
				barX = display.Bounds.X + display.Bounds.Width - barW - 8
			}
			barY := display.Bounds.Y + sel.Max.Y + 8
			if barY+barH > display.Bounds.Y+display.Bounds.Height-8 {
				barY = display.Bounds.Y + sel.Min.Y - barH - 8
			}
			if barY < display.Bounds.Y+8 {
				barY = display.Bounds.Y + 8
			}

			barWin = mygo.NewWindow(mygo.WindowOptions{
				Title:           "Zest Scroll Controls",
				X:               barX,
				Y:               barY,
				Width:           barW,
				Height:          barH,
				Frameless:       true,
				AlwaysOnTop:     true,
				Panel:           true,
				SkipTaskbar:     true,
				CornerRadius:    24,
				Vibrancy:        mygo.VibrancyGlass,
				Transparent:     true,
				BackgroundColor: "transparent",
				DisableResize:   true,
				DisableMove:     true,
				Content:         ui.View(sess.BarView),
			})

			const prevW = 136
			prevH := min(400, max(160, sel.Dy()))
			prevX := display.Bounds.X + sel.Max.X + 10
			if prevX+prevW > display.Bounds.X+display.Bounds.Width-8 {
				prevX = display.Bounds.X + sel.Min.X - prevW - 10
			}
			if prevX < display.Bounds.X+8 {
				prevX = display.Bounds.X + display.Bounds.Width - prevW - 8
			}
			prevY := display.Bounds.Y + sel.Min.Y
			if prevY+prevH > display.Bounds.Y+display.Bounds.Height-8 {
				prevY = display.Bounds.Y + display.Bounds.Height - prevH - 8
			}
			if prevY < display.Bounds.Y+8 {
				prevY = display.Bounds.Y + 8
			}

			previewWin = mygo.NewWindow(mygo.WindowOptions{
				Title:             "Zest Scroll Preview",
				X:                 prevX,
				Y:                 prevY,
				Width:             prevW,
				Height:            prevH,
				Frameless:         true,
				AlwaysOnTop:       true,
				Panel:             true,
				SkipTaskbar:       true,
				CornerRadius:      14,
				Vibrancy:          mygo.VibrancyGlass,
				Transparent:       true,
				BackgroundColor:   "transparent",
				IgnoreMouseEvents: true,
				DisableResize:     true,
				DisableMove:       true,
				Content:           ui.View(sess.PreviewView),
			})

			state.RegisterWindow(frameWin)
			state.RegisterWindow(barWin)
			state.RegisterWindow(previewWin)
			sess.AttachWindows(frameWin, barWin, previewWin)

			barWin.OnClosed(func() {
				sess.Close()
			})
			frameWin.Show()
			previewWin.Show()
			barWin.Show()
			sysutil.ConfigureFloatingOverlay(frameWin)
			sysutil.ConfigureFloatingOverlay(previewWin)
			sysutil.ConfigureFloatingOverlay(barWin)
			sess.Start()
		})
	}

	startCapture := func(mode captureMode) {
		if !captureActive.CompareAndSwap(false, true) {
			return
		}

		go func() {
			time.Sleep(80 * time.Millisecond)

			cursor := mygo.Screen.CursorScreenPoint()
			display := mygo.Screen.DisplayNearestPoint(cursor)
			if display.Bounds.Width <= 0 || display.Bounds.Height <= 0 {
				display = mygo.Screen.PrimaryDisplay()
			}

			snap, err := capture.CaptureDisplay(display)
			if err != nil {
				captureActive.Store(false)
				log.Printf("zest: capture display failed: %v", err)
				state.SetStatus("抓屏失败，请检查屏幕录制权限")
				return
			}

			var winList []capture.WindowInfo
			if mode == modeWindow || state.Cfg.WindowSnap {
				if wins, werr := capture.ListWindows(display); werr == nil {
					winList = wins
				}
			}

			mygo.RunOnMain(func() {
				var launchedScroll atomic.Bool
				sess := zestui.NewCaptureSession(state, snap, zestui.CaptureCallbacks{
					OnCopyImage: func(img *image.NRGBA, dims string) {
						copyImageToClipboard(img, dims, snap.Scale)
					},
					OnSaveImage: func(img *image.NRGBA, dims string) {
						saveImageWithDialog(img, dims, snap.Scale)
					},
					OnPinImage: func(img *image.NRGBA, title string, sx, sy int) {
						state.AddRecentCaptureWithScale("桌面贴图", title, snap.Scale, img)
						openPinWindow(img, title, sx, sy, snap.Scale)
					},
					OnCopyText: func(text string) {
						mygo.Clipboard.WriteText(text)
						state.SetStatus("已复制文本 " + text)
					},
					OnRecognize: ocrEngine.Recognize,
					OnStartScroll: func(sel image.Rectangle) {
						launchedScroll.Store(true)
						startScrollCapture(display, sel)
					},
					OnClosed: func() {
						if !launchedScroll.Load() {
							captureActive.Store(false)
						}
					},
				})

				switch mode {
				case modeRegion:
					if state.Cfg.WindowSnap && len(winList) > 0 {
						sess.SetWindowSnap(winList)
					}
				case modeWindow:
					if len(winList) > 0 {
						sess.SetWindowSnap(winList)
					} else {
						w := float32(display.Bounds.Width) * 0.55
						h := float32(display.Bounds.Height) * 0.55
						sess.SetInitialSelection(
							(float32(display.Bounds.Width)-w)/2,
							(float32(display.Bounds.Height)-h)/2,
							w, h,
						)
					}
				case modeScrollSelect:
					if state.Cfg.WindowSnap && len(winList) > 0 {
						sess.SetWindowSnap(winList)
					}
					sess.SetScrollSelectMode(true)
				}

				hudWin := mygo.NewWindow(mygo.WindowOptions{
					Title:         "Zest Capture",
					X:              display.Bounds.X,
					Y:              display.Bounds.Y,
					Width:          display.Bounds.Width,
					Height:         display.Bounds.Height,
					UseContentSize: true,
					Frameless:      true,
					AlwaysOnTop:    true,
					Panel:          true,
					SkipTaskbar:    true,
					DisableResize:  true,
					DisableMove:    true,
					DisableShadow:  true,
					Content:        ui.View(sess.View),
				})
				sess.AttachWindow(hudWin)
				hudWin.OnClosed(func() {
					sess.Close()
					if !launchedScroll.Load() {
						captureActive.Store(false)
					}
				})
				sysutil.ConfigureCaptureOverlay(hudWin, display.Bounds)
				hudWin.Show()
				hudWin.Focus()
				sysutil.ConfigureCaptureOverlay(hudWin, display.Bounds)
			})
		}()
	}

	mygo.App.WhenReady(func() {
		tray, err := mygo.NewTray(mygo.TrayOptions{
			ID:             "zest-tray",
			Icon:           icon.TrayPNG(),
			IconIsTemplate: true,
			ToolTip:        "Zest",
		})
		if err != nil {
			log.Printf("zest: failed to create tray: %v", err)
		}

		if tray != nil {
			mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
				tray.Destroy()
			})
		}

		buildTrayMenu := func() *mygo.Menu {
			pinsMu.Lock()
			pinCount := len(activePins)
			pinsMu.Unlock()

			recentSub := make([]*mygo.MenuItem, 0, len(state.Recents)+3)
			if len(state.Recents) == 0 {
				recentSub = append(recentSub, &mygo.MenuItem{
					Label:    "暂无捕获记录",
					Disabled: true,
				})
			} else {
				for _, rec := range state.Recents {
					item := rec
					recentSub = append(recentSub, &mygo.MenuItem{
						Label:    item.Title,
						Badge:    item.Dims,
						Disabled: item.Img == nil,
						Click: func(*mygo.MenuItem, *mygo.Window) {
							if state.OnPinRecent != nil && item.Img != nil {
								state.OnPinRecent(item)
							}
						},
					})
				}
				recentSub = append(recentSub,
					mygo.Separator(),
					&mygo.MenuItem{
						Label:    "复制最近一张",
						Disabled: state.Recents[0].Img == nil,
						Click: func(*mygo.MenuItem, *mygo.Window) {
							if state.OnCopyRecent != nil && len(state.Recents) > 0 && state.Recents[0].Img != nil {
								state.OnCopyRecent(state.Recents[0])
							}
						},
					},
					&mygo.MenuItem{
						Label: "清空最近记录",
						Click: func(*mygo.MenuItem, *mygo.Window) {
							state.ClearRecents()
						},
					},
				)
			}

			closePinsLabel := "关闭全部贴图"
			if pinCount > 0 {
				closePinsLabel = fmt.Sprintf("关闭全部贴图 (%d)", pinCount)
			}

			menuItems := []*mygo.MenuItem{
				{
					Label:       "区域截屏",
					Accelerator: state.Cfg.Shortcuts.RegionCapture,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if state.OnStartRegion != nil {
							state.OnStartRegion()
						}
					},
				},
				{
					Label:       "窗口截屏",
					Accelerator: state.Cfg.Shortcuts.WindowCapture,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if state.OnStartWindow != nil {
							state.OnStartWindow()
						}
					},
				},
				{
					Label:       "滚动长截图",
					Accelerator: state.Cfg.Shortcuts.ScrollCapture,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if state.OnStartScroll != nil {
							state.OnStartScroll()
						}
					},
				},
				mygo.Separator(),
				{
					Label:   "最近捕获",
					Submenu: recentSub,
				},
			}
			if runtime.GOOS == "darwin" {
				menuItems = append(menuItems, &mygo.MenuItem{
					Label:       "右键菜单设置…",
					Accelerator: state.Cfg.Shortcuts.OpenRCStudio,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if state.OnOpenRCStudio != nil {
							state.OnOpenRCStudio()
						}
					},
				})
			}
			menuItems = append(menuItems,
				mygo.Separator(),
				&mygo.MenuItem{
					Label:    closePinsLabel,
					Disabled: pinCount == 0,
					Click:    func(*mygo.MenuItem, *mygo.Window) { closeAllPins() },
				},
				&mygo.MenuItem{
					Label:       "偏好设置…",
					Accelerator: "CmdOrCtrl+,",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if state.OnOpenPrefs != nil {
							state.OnOpenPrefs()
						}
					},
				},
				&mygo.MenuItem{
					Label: "检查更新…",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						state.PrefsTab = 1
						state.RefreshPermissions()
						prefsWin.Show()
						prefsWin.Focus()
						if state.OnCheckUpdate != nil {
							state.OnCheckUpdate()
						}
					},
				},
				mygo.Separator(),
				&mygo.MenuItem{
					Label:       "退出 Zest",
					Accelerator: "CmdOrCtrl+Q",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if state.OnQuit != nil {
							state.OnQuit()
						}
					},
				},
			)
			return mygo.NewMenu(menuItems)
		}

		refreshTrayMenu = func() {
			if tray == nil {
				return
			}
			mygo.RunOnMain(func() {
				tray.SetMenu(buildTrayMenu())
			})
		}

		prefsWin = mygo.NewWindow(mygo.WindowOptions{
			Title:         "Zest",
			Width:         760,
			Height:        508,
			Hidden:        true,
			TitleBarStyle:  mygo.TitleBarHiddenInset,
			TitleBarHeight: 42,
			Vibrancy:       mygo.VibrancyGlass,
			Content:       ui.View(state.PrefsView),
		})
		prefsWin.OnClose(func(e *mygo.CloseEvent) {
			if !quitting {
				e.PreventDefault()
				prefsWin.Hide()
			}
		})
		prefsWin.OnFocus(func() {
			state.RefreshPermissions()
			if runtime.GOOS == "darwin" {
				state.RefreshFinderExtStatusAsync()
			}
		})
		state.RegisterWindow(prefsWin)

		state.OnTrayMenuChanged = refreshTrayMenu
		state.OnOpenPrefs = func() {
			if state.PrefsTab >= 4 {
				state.PrefsTab = 0
			}
			state.RefreshPermissions()
			prefsWin.Show()
			prefsWin.Focus()
		}
		state.OnStartRegion = func() {
			startCapture(modeRegion)
		}
		state.OnStartWindow = func() {
			startCapture(modeWindow)
		}
		state.OnStartScroll = func() {
			startCapture(modeScrollSelect)
		}
		state.OnOpenRCStudio = func() {
			if runtime.GOOS != "darwin" {
				if state.OnOpenPrefs != nil {
					state.OnOpenPrefs()
				}
				return
			}
			state.PrefsTab = 4
			state.RefreshFinderExtStatusAsync()
			prefsWin.Show()
			prefsWin.Focus()
		}
		state.OnPinRecent = func(rec zestui.RecentCapture) {
			d := mygo.Screen.PrimaryDisplay()
			scale := rec.Scale
			if scale <= 0 {
				scale = d.ScaleFactor
			}
			openPinWindow(rec.Img, rec.Dims, d.Bounds.X+120, d.Bounds.Y+100, scale)
		}
		state.OnCopyRecent = func(rec zestui.RecentCapture) {
			copyImageToClipboard(rec.Img, rec.Dims, rec.Scale)
		}
		state.OnSaveRecent = func(rec zestui.RecentCapture) {
			saveImageWithDialog(rec.Img, rec.Dims, rec.Scale)
		}
		state.OnToggleSilentLaunch = func(enabled bool) error {
			return mygo.App.SetOpenAtLogin(enabled)
		}
		state.OnToggleHiddenFiles = sysutil.SetShowHiddenFiles

		appVersion := updater.NormalizeVersion(strings.TrimSpace(mygo.App.Version()))
		if appVersion == "" {
			appVersion = updater.FallbackVersion
		}
		state.SetUpdateState(func(u *zestui.UpdateState) {
			u.CurrentVersion = appVersion
		})

		var updateBusy atomic.Bool
		state.OnCheckUpdate = func() {
			if !updateBusy.CompareAndSwap(false, true) {
				return
			}
			state.SetUpdateState(func(u *zestui.UpdateState) {
				u.Checking = true
				u.Err = ""
				u.Status = "正在从 GitHub 检查最新版本…"
			})
			go func() {
				defer updateBusy.Store(false)
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()

				res, checkErr := updater.CheckLatest(ctx, appVersion)
				state.SetUpdateState(func(u *zestui.UpdateState) {
					u.Checking = false
					u.CheckedOnce = true
					if checkErr != nil {
						u.Err = checkErr.Error()
						u.Status = ""
						return
					}
					prevLatest := u.LatestVersion
					u.LatestVersion = res.LatestVersion
					u.HasUpdate = res.HasUpdate
					u.ReleaseNotes = res.Release.Body
					u.ReleaseURL = res.Release.HTMLURL
					if prevLatest != res.LatestVersion {
						u.DownloadedPath = ""
					}
					if res.Asset != nil {
						u.AssetName = res.Asset.Name
						u.AssetURL = res.Asset.DownloadURL
						u.AssetSize = res.Asset.Size
					} else {
						u.AssetName = ""
						u.AssetURL = ""
						u.AssetSize = 0
					}
					if res.HasUpdate {
						if res.Asset != nil {
							u.Status = fmt.Sprintf("发现新版本 v%s，可直接下载更新", res.LatestVersion)
						} else {
							u.Status = fmt.Sprintf("发现新版本 v%s，请前往发布页获取对应平台安装包", res.LatestVersion)
						}
					} else {
						u.Status = fmt.Sprintf("当前已是最新版本 (v%s)", res.CurrentVersion)
					}
				})
			}()
		}

		state.OnDownloadUpdate = func() {
			asset := updater.ReleaseAsset{
				Name:        state.Update.AssetName,
				DownloadURL: state.Update.AssetURL,
				Size:        state.Update.AssetSize,
			}
			if asset.DownloadURL == "" {
				return
			}
			if !updateBusy.CompareAndSwap(false, true) {
				return
			}
			state.SetUpdateState(func(u *zestui.UpdateState) {
				u.Downloading = true
				u.Err = ""
				u.DownloadedBytes = 0
				u.TotalBytes = asset.Size
				u.DownloadedPath = ""
				u.Status = "正在准备下载更新…"
			})
			go func() {
				defer updateBusy.Store(false)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
				defer cancel()

				var lastTick time.Time
				destPath, dlErr := updater.DownloadAsset(ctx, asset, updater.DefaultDownloadDir(), func(downloaded, total int64) {
					now := time.Now()
					if now.Sub(lastTick) < 80*time.Millisecond && (total <= 0 || downloaded < total) {
						return
					}
					lastTick = now
					state.SetUpdateState(func(u *zestui.UpdateState) {
						u.DownloadedBytes = downloaded
						if total > 0 {
							u.TotalBytes = total
						}
					})
				})

				state.SetUpdateState(func(u *zestui.UpdateState) {
					u.Downloading = false
					if dlErr != nil {
						u.Err = dlErr.Error()
						u.Status = ""
						return
					}
					u.DownloadedPath = destPath
					u.Status = fmt.Sprintf("已下载 %s，点击即可打开安装", filepath.Base(destPath))
				})
			}()
		}

		state.OnOpenUpdate = func(path string) {
			if path == "" {
				return
			}
			if openErr := sysutil.OpenExternal(path); openErr != nil {
				state.SetUpdateState(func(u *zestui.UpdateState) {
					u.Err = fmt.Sprintf("打开安装包失败: %v", openErr)
				})
			}
		}

		state.OnOpenReleasePage = func(url string) {
			if url == "" {
				return
			}
			if openErr := sysutil.OpenExternal(url); openErr != nil {
				state.SetUpdateState(func(u *zestui.UpdateState) {
					u.Err = fmt.Sprintf("打开发布页失败: %v", openErr)
				})
			}
		}

		shortcutHandlerFor := func(field string) (func(), *string) {
			switch field {
			case "region_capture":
				return state.OnStartRegion, &state.Cfg.Shortcuts.RegionCapture
			case "scroll_capture":
				return state.OnStartScroll, &state.Cfg.Shortcuts.ScrollCapture
			case "window_capture":
				return state.OnStartWindow, &state.Cfg.Shortcuts.WindowCapture
			case "open_rc_studio":
				if runtime.GOOS != "darwin" {
					return nil, nil
				}
				return state.OnOpenRCStudio, &state.Cfg.Shortcuts.OpenRCStudio
			default:
				return nil, nil
			}
		}

		registerAllShortcuts := func() {
			registerShortcut(state.Cfg.Shortcuts.RegionCapture, state.OnStartRegion)
			registerShortcut(state.Cfg.Shortcuts.ScrollCapture, state.OnStartScroll)
			registerShortcut(state.Cfg.Shortcuts.WindowCapture, state.OnStartWindow)
			if runtime.GOOS == "darwin" {
				registerShortcut(state.Cfg.Shortcuts.OpenRCStudio, state.OnOpenRCStudio)
			}
		}

		state.OnUpdateShortcut = func(field, oldAccel, newAccel string) error {
			fn, ptr := shortcutHandlerFor(field)
			if fn == nil || ptr == nil {
				return fmt.Errorf("unknown shortcut field %q", field)
			}
			if oldAccel != "" {
				mygo.GlobalShortcut.Unregister(oldAccel)
			}
			if newAccel != "" {
				if err := mygo.GlobalShortcut.Register(newAccel, fn); err != nil {
					if oldAccel != "" {
						_ = mygo.GlobalShortcut.Register(oldAccel, fn)
					}
					return err
				}
			}
			*ptr = newAccel
			state.SaveConfig()
			refreshTrayMenu()
			return nil
		}

		state.OnResetShortcuts = func() error {
			fields := []string{"region_capture", "scroll_capture", "window_capture"}
			if runtime.GOOS == "darwin" {
				fields = append(fields, "open_rc_studio")
			}
			for _, field := range fields {
				if _, ptr := shortcutHandlerFor(field); ptr != nil && *ptr != "" {
					mygo.GlobalShortcut.Unregister(*ptr)
				}
			}
			state.Cfg.Shortcuts = config.Default().Shortcuts
			registerAllShortcuts()
			state.SaveConfig()
			refreshTrayMenu()
			return nil
		}

		state.OnQuit = func() {
			quitting = true
			mygo.App.Quit()
		}

		registerAllShortcuts()
		refreshTrayMenu()
		state.RefreshPermissions()

		// 若从右键菜单通过「图片处理」传入本地图片，直接以桌面贴图形式打开
		if visionPinPath != "" {
			if img, title, ok := loadImageFile(visionPinPath); ok {
				d := mygo.Screen.PrimaryDisplay()
				scale := d.ScaleFactor
				if scale <= 0 {
					scale = 1
				}
				openPinWindow(img, title, d.Bounds.X+120, d.Bounds.Y+100, scale)
			}
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func parseVisionPinArg(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "--rc-action" && i+2 < len(args) && args[i+1] == "vision-pin" {
			return args[i+2]
		}
	}
	return ""
}

func loadImageFile(path string) (*image.NRGBA, string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", false
	}
	defer f.Close()
	decoded, _, err := image.Decode(f)
	if err != nil {
		return nil, "", false
	}
	b := decoded.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), decoded, b.Min, draw.Src)
	return dst, fmt.Sprintf("%d × %d", b.Dx(), b.Dy()), true
}

func registerShortcut(accel string, fn func()) {
	if accel == "" || fn == nil {
		return
	}
	if err := mygo.GlobalShortcut.Register(accel, fn); err != nil {
		log.Printf("zest: register shortcut %q skipped: %v", accel, err)
	}
}
