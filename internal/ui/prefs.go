package zestui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/config"
	"github.com/zest-app/zest/internal/rightclick"
	"github.com/zest-app/zest/internal/sysutil"
	"github.com/zest-app/zest/internal/theme"
	"github.com/zest-app/zest/internal/updater"
)

type prefsNavItem struct {
	Tab   int
	Label string
	Icon  *ui.SVG
}

// PrefsView 渲染 760×508 macOS 26 分栏液态玻璃设置窗（偏好设置 + 访达右键）。
func (s *AppState) PrefsView(c *ui.Context) {
	t := s.Theme()
	atmo := s.Atmosphere()
	applyGlassWindowBackdrop(c, t, atmo)

	finderEnabled := s.SupportsFinderRightClick()
	if !finderEnabled && s.PrefsTab >= 4 {
		s.PrefsTab = 0
	}

	if s.PrefsTab == 3 && s.lastPrefsTab != 3 {
		s.RefreshPermissions()
		if finderEnabled {
			s.RefreshFinderExtStatusAsync()
		}
	}
	if (s.PrefsTab == 4 || s.PrefsTab == 5) && s.lastPrefsTab != s.PrefsTab && finderEnabled {
		s.RefreshFinderExtStatusAsync()
	}
	s.lastPrefsTab = s.PrefsTab

	ui.Row(c).Fill().Padding(10).Gap(10).Children(func() {
		s.prefsSidebar(c, t, finderEnabled)
		s.prefsDetailPane(c, t, finderEnabled)
	})
}

func (s *AppState) prefsSidebar(c *ui.Context, t theme.Tokens, finderEnabled bool) {
	shadowCol := ui.RGBA(15, 23, 42, 0.09)
	if t.IsDark {
		shadowCol = ui.RGBA(0, 0, 0, 0.24)
	}

	ui.Column(c.Key("prefs-sidebar")).
		Width(192).
		FillHeight().
		Radius(18).
		Padding(10).
		Gap(12).
		Background(t.SidebarBg).
		Border(1, t.GlassRim).
		Shadow(0, 8, 24, 0, shadowCol).
		Children(func() {
			// 红绿灯安全区拖拽条（TitleBarHiddenInset 下的红绿灯落在侧栏左上圆角内）
			ui.Box(c).FillWidth().Height(30).DragWindow()

			s.prefsSidebarGroup(c, t, "偏好设置", []prefsNavItem{
				{Tab: 0, Label: "外观", Icon: iconPalette},
				{Tab: 1, Label: "通用", Icon: iconSliders},
				{Tab: 2, Label: "快捷键", Icon: iconKeyboard},
				{Tab: 3, Label: "权限", Icon: iconShield},
			})

			if finderEnabled {
				s.prefsSidebarGroup(c, t, "访达右键", []prefsNavItem{
					{Tab: 4, Label: "菜单扩展", Icon: iconMenu},
					{Tab: 5, Label: "新建文件", Icon: iconFilePlus},
				})
			}

			ui.Spacer(c)
		})
}

func (s *AppState) prefsSidebarGroup(c *ui.Context, t theme.Tokens, title string, items []prefsNavItem) {
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		ui.Text(c, title).FontSize(11).Bold().TextColor(t.TextMuted).Padding(0, 10, 2, 10)

		for _, item := range items {
			it := item
			active := s.PrefsTab == it.Tab
			btn := ui.ButtonBase(c.Key("nav-" + it.Label)).
				FillWidth().
				Height(32).
				Padding(0, 10).
				Radius(10).
				Label(it.Label)

			fg := t.TextSecondary
			iconCol := t.TextSecondary
			if active {
				btn.Background(t.PillActive).Border(0.5, t.GlassRim)
				fg = t.Text
				iconCol = t.Accent
			} else if btn.Hovered() {
				btn.Background(t.HoverBg)
				fg = t.Text
				iconCol = t.Text
			}

			btn.Children(func() {
				ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
					renderKubaiIconHover(c, "nav-"+it.Label, it.Icon, 17, iconCol, btn.Hovered())
					txt := ui.Text(c, it.Label).FontSize(12.5).TextColor(fg)
					if active {
						txt.Bold()
					}
				})
			})
			if btn.Clicked() {
				s.PrefsTab = it.Tab
			}
		}
	})
}

func (s *AppState) prefsDetailPane(c *ui.Context, t theme.Tokens, finderEnabled bool) {
	tabTitle := s.prefsTabTitle()
	ui.Column(c.Key("prefs-detail")).Grow(1).FillHeight().Children(func() {
		ui.Row(c).
			FillWidth().
			Height(42).
			Padding(4, 18, 4, 18).
			AlignItems(ui.Center).
			DragWindow().
			Children(func() {
				ui.Text(c, tabTitle).FontSize(17).Bold().TextColor(t.Text)
				ui.Spacer(c)
				if s.PrefsTab == 2 {
					if glassPillButton(c, t, "hk-reset", "恢复默认", nil, false, false).Clicked() {
						s.resetShortcuts()
					}
				}
			})

		ui.Scroll(c).
			Fill().
			Padding(6, 18, 18, 18).
			ScrollbarStyle(ui.ScrollbarStyle{
				ThumbWidth: 4,
				Thumb:      t.Border,
				Hover:      t.BorderStrong,
				Track:      ui.Transparent,
			}).
			Children(func() {
				switch s.PrefsTab {
				case 0:
					s.prefsAppearanceTab(c, t)
				case 1:
					s.prefsGeneralTab(c, t)
				case 2:
					s.prefsShortcutsTab(c, t)
				case 3:
					s.prefsPermissionsTab(c, t)
				case 4:
					if finderEnabled {
						s.prefsFinderMenuTab(c, t)
					}
				case 5:
					if finderEnabled {
						s.prefsNewFileTab(c, t)
					}
				}
			})
	})
}

func (s *AppState) prefsTabTitle() string {
	switch s.PrefsTab {
	case 0:
		return "外观"
	case 1:
		return "通用"
	case 2:
		return "快捷键"
	case 3:
		return "权限"
	case 4:
		return "菜单扩展"
	case 5:
		return "新建文件"
	default:
		return "外观"
	}
}

func (s *AppState) resetShortcuts() {
	s.recordingShortcutField = ""
	s.shortcutNotice = ""
	if s.OnResetShortcuts != nil {
		if err := s.OnResetShortcuts(); err != nil {
			s.shortcutNotice = err.Error()
		}
		return
	}
	s.Cfg.Shortcuts = config.Default().Shortcuts
	s.SaveConfig()
}

func (s *AppState) prefsAppearanceTab(c *ui.Context, t theme.Tokens) {
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, "界面配色").FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)

			ui.Column(c).FillWidth().Gap(10).Children(func() {
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					for _, item := range theme.All[:3] {
						s.themePreviewCard(c, t, item)
					}
				})
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					for _, item := range theme.All[3:] {
						s.themePreviewCard(c, t, item)
					}
					ui.Box(c).Grow(1)
				})
			})
		})

		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, "玻璃氛围").FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)

			ui.Row(c).FillWidth().Gap(10).Children(func() {
				activeID := s.Atmosphere().ID
				for _, at := range theme.Atmospheres {
					atmo := at
					active := atmo.ID == activeID
					borderW := float32(1)
					borderCol := t.Border
					if active {
						borderW = 2
						borderCol = t.Accent
					}

					card := ui.ButtonBase(c.Key("atmo-" + string(atmo.ID))).
						Grow(1).
						Padding(8).
						Radius(12).
						Border(borderW, borderCol).
						Background(t.SurfaceBg).
						Label(atmo.Name)

					if !active && card.Hovered() {
						card.Background(t.HoverBg)
					}

					card.Children(func() {
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							ui.Box(c).
								FillWidth().
								Height(38).
								Radius(8).
								Border(0.5, t.Border).
								Draw(func(p *ui.Painter, r ui.Rect) {
									p.FillGradient(
										r,
										ui.LinearGradient{From: atmo.SwatchA, To: atmo.SwatchB, Angle: 135},
										8,
									)
								})

							ui.Column(c).FillWidth().Gap(1).Padding(0, 2).Children(func() {
								ui.Text(c, atmo.Name).FontSize(12).Bold().TextColor(t.Text)
								ui.Text(c, atmo.Desc).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
							})
						})
					})

					if card.Clicked() {
						s.SetAtmosphere(atmo.ID)
					}
				}
			})
		})
	})
}

func (s *AppState) themePreviewCard(c *ui.Context, t theme.Tokens, item theme.Tokens) {
	active := item.ID == s.Cfg.Theme
	borderW := float32(1)
	borderCol := t.Border
	if active {
		borderW = 2
		borderCol = t.Accent
	}

	card := ui.ButtonBase(c.Key("theme-" + string(item.ID))).
		Grow(1).
		Padding(8).
		Radius(14).
		Border(borderW, borderCol).
		Background(t.SurfaceBg).
		Label(item.Name)

	if !active && card.Hovered() {
		card.Background(t.HoverBg)
	}

	gradA := ui.Hex("#CBD5E1")
	gradB := ui.Hex("#E0E7FF")
	if item.IsDark {
		gradA = ui.Hex("#1B2845")
		gradB = ui.Hex("#274060")
	}

	card.Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).
				FillWidth().
				Height(62).
				Radius(10).
				Padding(7).
				Gap(6).
				Draw(func(p *ui.Painter, r ui.Rect) {
					p.FillGradient(r, ui.LinearGradient{From: gradA, To: gradB, Angle: 135}, 10)
				}).
				Children(func() {
					ui.Box(c).
						Width(26).
						FillHeight().
						Radius(6).
						Background(item.SidebarBg).
						Border(0.5, item.GlassRim)

					ui.Column(c).
						Grow(1).
						FillHeight().
						Radius(6).
						Padding(6).
						Background(item.GlassWash).
						Border(0.5, item.GlassRim).
						Children(func() {
							ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
								ui.Box(c).Size(14, 5).Radius(2.5).Background(item.SwatchAccent)
								ui.Box(c).Size(24, 5).Radius(2.5).Background(item.Text.Alpha(0.28))
							})
							ui.Spacer(c)
							ui.Column(c).FillWidth().Gap(4).Children(func() {
								ui.Box(c).FillWidth().Height(5).Radius(2.5).Background(item.Text.Alpha(0.15))
								ui.Box(c).Width(56).Height(5).Radius(2.5).Background(item.Text.Alpha(0.15))
							})
						})
				})

			ui.Row(c).FillWidth().Padding(0, 4).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Gap(1).Children(func() {
					ui.Text(c, item.Name).FontSize(12).Bold().TextColor(t.Text)
					ui.Text(c, item.EnglishName).FontSize(10.5).TextColor(t.TextMuted)
				})
				ui.Spacer(c)
				ui.Box(c).Size(12, 12).Radius(6).Background(item.SwatchAccent)
			})
		})
	})

	if card.Clicked() {
		s.SetTheme(item.ID)
	}
}

func (s *AppState) prefsGeneralTab(c *ui.Context, t theme.Tokens) {
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		hairlineGroup(c, t, "prefs-general-card", func() {
			s.groupedToggleRow(
				c, t, "cfg-silent",
				"登录时启动",
				"静默驻留菜单栏",
				&s.Cfg.SilentLaunch,
				func(v bool) {
					if s.OnToggleSilentLaunch != nil {
						_ = s.OnToggleSilentLaunch(v)
					}
				},
			)
			if s.SupportsFinderRightClick() {
				hairlineDivider(c, t)
				s.groupedToggleRow(
					c, t, "cfg-hidden",
					"访达显示隐藏文件",
					"",
					&s.Cfg.RightClick.ShowHiddenFiles,
					func(v bool) {
						if s.OnToggleHiddenFiles != nil {
							_ = s.OnToggleHiddenFiles(v)
						}
					},
				)
			}
			hairlineDivider(c, t)
			s.groupedToggleRow(
				c, t, "cfg-window-snap",
				"截图自动吸附窗口",
				"靠近或悬停窗口自动选中，按住 Alt 可临时取消磁吸",
				&s.Cfg.WindowSnap,
				nil,
			)
			hairlineDivider(c, t)
			s.groupedToggleRow(
				c, t, "cfg-dedupe",
				"滚动拼接自动去重",
				"自动裁除相邻重叠区域",
				&s.Cfg.AutoDedupe,
				nil,
			)
			hairlineDivider(c, t)
			s.groupedToggleRow(
				c, t, "cfg-shred",
				"彻底删除前确认",
				"",
				&s.Cfg.RightClick.ConfirmBeforeShred,
				nil,
			)
		})

		s.prefsUpdateCard(c, t)
	})
}

func firstNonEmptyLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(line, "#*- "))
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (s *AppState) prefsUpdateCard(c *ui.Context, t theme.Tokens) {
	curVer := updater.NormalizeVersion(s.Update.CurrentVersion)
	if curVer == "" {
		curVer = updater.FallbackVersion
	}

	subText := "GitHub 发布源 · " + updater.DefaultRepo
	subCol := t.TextMuted
	if s.Update.Err != "" {
		subText = s.Update.Err
		subCol = t.Danger
	} else if s.Update.Status != "" {
		subText = s.Update.Status
		if s.Update.HasUpdate || s.Update.DownloadedPath != "" {
			subCol = t.Accent
		}
	}

	hairlineGroup(c, t, "prefs-update-card", func() {
		ui.Row(c).
			FillWidth().
			Padding(12, 14).
			Gap(12).
			AlignItems(ui.Center).
			Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "软件更新").FontSize(13).Bold().TextColor(t.Text)
						ui.Box(c).Padding(2, 7).Radius(8).Background(t.SurfaceBg).Border(0.5, t.Border).Children(func() {
							ui.Text(c, "v"+curVer).FontSize(10.5).TextColor(t.TextSecondary)
						})
					})
					ui.Text(c, subText).FontSize(11.5).TextColor(subCol)
				})

				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if s.Update.DownloadedPath != "" {
						if glassPillButton(c, t, "upd-open", "打开安装包", nil, false, true).Clicked() && s.OnOpenUpdate != nil {
							s.OnOpenUpdate(s.Update.DownloadedPath)
						}
					} else if s.Update.HasUpdate && s.Update.AssetURL != "" {
						dlLabel := "下载更新"
						if s.Update.Downloading {
							dlLabel = "下载中…"
						}
						if glassPillButton(c, t, "upd-download", dlLabel, nil, false, true).Clicked() && !s.Update.Downloading && s.OnDownloadUpdate != nil {
							s.OnDownloadUpdate()
						}
					}

					if s.Update.ReleaseURL != "" {
						if glassPillButton(c, t, "upd-release", "发布页", nil, false, false).Clicked() && s.OnOpenReleasePage != nil {
							s.OnOpenReleasePage(s.Update.ReleaseURL)
						}
					}

					checkLabel := "检查更新"
					if s.Update.Checking {
						checkLabel = "检查中…"
					}
					checkProminent := !s.Update.HasUpdate && s.Update.DownloadedPath == ""
					if glassPillButton(c, t, "upd-check", checkLabel, nil, false, checkProminent).Clicked() &&
						!s.Update.Checking && !s.Update.Downloading && s.OnCheckUpdate != nil {
						s.OnCheckUpdate()
					}
				})
			})

		if s.Update.Downloading {
			hairlineDivider(c, t)
			var ratio float32
			pctText := updater.FormatBytes(s.Update.DownloadedBytes)
			if s.Update.TotalBytes > 0 {
				ratio = float32(s.Update.DownloadedBytes) / float32(s.Update.TotalBytes)
				if ratio > 1 {
					ratio = 1
				}
				pctText = fmt.Sprintf(
					"%.0f%% · %s / %s",
					ratio*100,
					updater.FormatBytes(s.Update.DownloadedBytes),
					updater.FormatBytes(s.Update.TotalBytes),
				)
			}
			ui.Column(c).FillWidth().Padding(10, 14).Gap(6).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					label := "正在下载更新包"
					if s.Update.AssetName != "" {
						label = "正在下载 " + s.Update.AssetName
					}
					ui.Text(c, label).FontSize(11).TextColor(t.TextSecondary).Grow(1)
					ui.Text(c, pctText).FontSize(11).TextColor(t.TextMuted)
				})
				ui.Box(c).
					FillWidth().
					Height(6).
					Radius(3).
					Background(t.SurfaceBg).
					Border(0.5, t.Border).
					Draw(func(p *ui.Painter, r ui.Rect) {
						if ratio <= 0 {
							return
						}
						fillW := r.W * ratio
						if fillW < 6 {
							fillW = 6
						}
						p.Fill(ui.Rect{X: r.X, Y: r.Y, W: fillW, H: r.H}, t.Accent, 3)
					})
			})
		} else if s.Update.HasUpdate && s.Update.AssetName != "" {
			hairlineDivider(c, t)
			meta := s.Update.AssetName
			if s.Update.AssetSize > 0 {
				meta += " · " + updater.FormatBytes(s.Update.AssetSize)
			}
			if note := firstNonEmptyLine(s.Update.ReleaseNotes); note != "" {
				meta += " · " + note
			}
			ui.Row(c).FillWidth().Padding(9, 14).Children(func() {
				ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
}

type shortcutRowDef struct {
	Field string
	Label string
	Ptr   *string
}

func (s *AppState) shortcutRows() []shortcutRowDef {
	rows := []shortcutRowDef{
		{"region_capture", "区域截屏", &s.Cfg.Shortcuts.RegionCapture},
		{"scroll_capture", "滚动长截图", &s.Cfg.Shortcuts.ScrollCapture},
		{"window_capture", "窗口截屏", &s.Cfg.Shortcuts.WindowCapture},
	}
	if s.SupportsFinderRightClick() {
		rows = append(rows, shortcutRowDef{"open_rc_studio", "右键菜单设置", &s.Cfg.Shortcuts.OpenRCStudio})
	}
	return rows
}

func (s *AppState) prefsShortcutsTab(c *ui.Context, t theme.Tokens) {
	rows := s.shortcutRows()

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		if s.shortcutNotice != "" {
			ui.Box(c).FillWidth().Padding(8, 12).Radius(9).Background(t.DangerSoft).Children(func() {
				ui.Text(c, s.shortcutNotice).FontSize(11).TextColor(t.Danger)
			})
		}

		hairlineGroup(c, t, "prefs-hk-card", func() {
			for idx, r := range rows {
				row := r
				if idx > 0 {
					hairlineDivider(c, t)
				}
				recording := s.recordingShortcutField == row.Field
				ui.Row(c.Key("hk-row-"+row.Field)).
					FillWidth().
					Padding(11, 14).
					AlignItems(ui.Center).
					Children(func() {
						ui.Text(c, row.Label).FontSize(13).TextColor(t.Text).Grow(1)

						displayText := sysutil.FormatShortcut(*row.Ptr)
						if displayText == "" {
							displayText = "无"
						}
						bgCol := t.SurfaceBg
						borderCol := t.Border
						fgCol := t.Text
						if recording {
							displayText = "按下组合键…"
							bgCol = t.AccentSoft
							borderCol = t.Accent
							fgCol = t.Accent
						}

						btn := ui.ButtonBase(c.Key("hk-btn-"+row.Field)).
							Padding(4, 10).
							Radius(8).
							Background(bgCol).
							Border(1, borderCol).
							Focusable().
							Label("修改快捷键 " + row.Label)
						if !recording && btn.Hovered() {
							btn.Background(t.HoverBg)
						}
						if recording {
							btn.Focus()
							btn.HandleInput(func(ev ui.InputEvent) bool {
								if ev.Kind != ui.InputKeyDown {
									return false
								}
								if ev.Key == ui.KeyEscape {
									s.recordingShortcutField = ""
									s.shortcutNotice = ""
									return true
								}
								if ev.Key == ui.KeyBackspace && ev.Mods == 0 {
									s.applyShortcutChange(row.Field, row.Ptr, "")
									return true
								}
								accel, ok := FormatInputAccelerator(ev.Mods, ev.Key)
								if !ok {
									return true
								}
								s.applyShortcutChange(row.Field, row.Ptr, accel)
								return true
							})
						}
						btn.Children(func() {
							ui.Text(c, displayText).FontSize(11.5).TextColor(fgCol)
						})
						if btn.Clicked() {
							if recording {
								s.recordingShortcutField = ""
							} else {
								s.recordingShortcutField = row.Field
								s.shortcutNotice = ""
							}
						}
					})
			}
		})

		ui.Text(c, "点击快捷键胶囊后直接按下新组合键即可修改（按 Esc 取消）。").
			FontSize(11).
			TextColor(t.TextMuted).
			Padding(0, 4)
	})
}

func (s *AppState) applyShortcutChange(field string, ptr *string, newAccel string) {
	if newAccel != "" {
		for _, other := range s.shortcutRows() {
			if other.Field != field && *other.Ptr == newAccel {
				s.shortcutNotice = "已被「" + other.Label + "」占用"
				s.recordingShortcutField = ""
				return
			}
		}
	}
	oldAccel := *ptr
	if s.OnUpdateShortcut != nil {
		if err := s.OnUpdateShortcut(field, oldAccel, newAccel); err != nil {
			s.shortcutNotice = err.Error()
			s.recordingShortcutField = ""
			return
		}
	} else {
		*ptr = newAccel
		s.SaveConfig()
	}
	s.recordingShortcutField = ""
	s.shortcutNotice = ""
}

func (s *AppState) prefsPermissionsTab(c *ui.Context, t theme.Tokens) {
	hairlineGroup(c, t, "prefs-perm-card", func() {
		s.permRow(
			c, t, "perm-screen",
			"屏幕录制",
			"区域、窗口与滚动截图需要此权限",
			"已就绪",
			"前往授权",
			s.ScreenPerm,
			func() { s.GuidePermission(permissionflow.ScreenRecording) },
		)
		hairlineDivider(c, t)
		s.permRow(
			c, t, "perm-access",
			"辅助功能",
			"自动模拟滚轮与全局热键监听需要此权限",
			"已就绪",
			"前往授权",
			s.AccessPerm,
			func() { s.GuidePermission(permissionflow.Accessibility) },
		)
		if s.SupportsFinderRightClick() {
			hairlineDivider(c, t)
			desc := s.FinderExtStatus.Summary
			if desc == "" {
				desc = "FinderSync 右键菜单集成状态"
			}
			extPerm := PermStatus{
				Granted: s.FinderExtStatus.Installed && s.FinderExtStatus.Enabled,
			}
			s.permRow(
				c, t, "perm-finder-ext",
				"访达同步扩展",
				desc,
				"系统设置",
				"一键启用",
				extPerm,
				func() {
					_ = rightclick.InstallOrEnableExtension("")
					s.RefreshFinderExtStatusAsync()
				},
			)
		}
	})
}

func (s *AppState) groupedToggleRow(c *ui.Context, t theme.Tokens, key, title, desc string, val *bool, onChanged func(bool)) {
	ui.Row(c).
		FillWidth().
		Padding(11, 14).
		Gap(12).
		AlignItems(ui.Center).
		Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(13).TextColor(t.Text)
				if desc != "" {
					ui.Text(c, desc).FontSize(11).TextColor(t.TextMuted)
				}
			})
			if appleSwitch(c, t, key, title, val) {
				s.SaveConfig()
				if onChanged != nil {
					onChanged(*val)
				}
			}
		})
}

func (s *AppState) permRow(
	c *ui.Context,
	t theme.Tokens,
	key, title, desc, okText, waitText string,
	st PermStatus,
	onGuide func(),
) {
	ui.Row(c).
		FillWidth().
		Padding(12, 14).
		Gap(12).
		AlignItems(ui.Center).
		Children(func() {
			dotCol := t.Warn
			statusLabel := "未启用"
			if st.Granted || st.Unsupported {
				dotCol = t.Success
				statusLabel = "已启用"
			}

			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(dotCol)
					ui.Text(c, title).FontSize(13).Bold().TextColor(t.Text)
					ui.Text(c, statusLabel).FontSize(11).TextColor(t.TextMuted)
				})
				ui.Text(c, desc).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 0, 0, 16)
			})

			switch {
			case st.Unsupported:
				ui.Box(c).Padding(4, 10).Radius(12).Background(t.SurfaceBg).Border(1, t.Border).Children(func() {
					ui.Text(c, "无需授权").FontSize(11).TextColor(t.TextMuted)
				})
			case st.Granted:
				if glassPillButton(c, t, key, okText, nil, false, false).Clicked() && onGuide != nil {
					onGuide()
				}
			default:
				btnLabel := waitText
				if st.Guiding {
					btnLabel = "等待中…"
				}
				if glassPillButton(c, t, key, btnLabel, nil, false, true).Clicked() && !st.Guiding && onGuide != nil {
					onGuide()
				}
			}
		})
}
