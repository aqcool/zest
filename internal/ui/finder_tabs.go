package zestui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/config"
	"github.com/zest-app/zest/internal/theme"
)

func (s *AppState) prefsFinderMenuTab(c *ui.Context, t theme.Tokens) {
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		s.finderMenuGroupCard(c, t, "file", "文件操作", "finder-menu-file")
		s.finderMenuGroupCard(c, t, "open", "快速打开", "finder-menu-open")
	})
}

func (s *AppState) finderMenuGroupCard(c *ui.Context, t theme.Tokens, group, heading, cardKey string) {
	var indices []int
	for i, item := range s.Cfg.RightClick.MenuSchema {
		if item.Group == group {
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 {
		return
	}

	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, heading).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)

		hairlineGroup(c, t, cardKey, func() {
			for pos, idx := range indices {
				if pos > 0 {
					hairlineDivider(c, t)
				}
				item := &s.Cfg.RightClick.MenuSchema[idx]
				row := ui.Row(c.Key("rc-menu-row-" + item.ID)).
					FillWidth().
					Padding(9, 14).
					Gap(10).
					AlignItems(ui.Center)
				row.Children(func() {
					installed := true
					if group == "file" {
						iconCol := t.TextMuted
						if item.Enabled {
							iconCol = t.Accent
						}
						renderKubaiIconHover(c, "rc-file-"+item.ID, fileOpKubaiIcon(item.ID), 18, iconCol, row.Hovered())
					} else {
						iconSrc, ok := appMenuIcon(item.ID)
						installed = ok
						img := ui.Image(c, iconSrc).Size(22, 22)
						if !item.Enabled {
							img.Opacity(0.42)
						}
					}

					labelCol := t.Text
					if !item.Enabled {
						labelCol = t.TextMuted
					}
					ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, item.Label).FontSize(13).TextColor(labelCol)
						if group == "open" && s.SupportsFinderRightClick() && !installed {
							ui.Box(c).
								Padding(1, 5).
								Radius(4).
								Background(t.SurfaceBg).
								Border(0.5, t.Border).
								Children(func() {
									ui.Text(c, "未安装").FontSize(10).TextColor(t.TextMuted)
								})
						}
					})

					if appleSwitch(c, t, "rc-menu-"+item.ID, item.Label, &item.Enabled) {
						s.SaveConfig()
					}
				})
			}
		})
	})
}

func fileOpKubaiIcon(id string) *ui.SVG {
	switch id {
	case "copy_path":
		return iconCopy
	case "toggle_hidden":
		return iconEye
	case "toggle_extensions":
		return iconFileCode
	default:
		return iconMenu
	}
}

func (s *AppState) prefsNewFileTab(c *ui.Context, t theme.Tokens) {
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		hairlineGroup(c, t, "finder-newfile-list", func() {
			for i := range s.Cfg.RightClick.Templates {
				if i > 0 {
					hairlineDivider(c, t)
				}
				tpl := &s.Cfg.RightClick.Templates[i]
				ext := tpl.Ext
				badgeExt := ext
				if !strings.HasPrefix(badgeExt, ".") {
					badgeExt = "." + badgeExt
				}

				ui.Row(c.Key("rc-tpl-row-"+ext)).
					FillWidth().
					Padding(9, 14).
					Gap(10).
					AlignItems(ui.Center).
					Children(func() {
						img := ui.Image(c, fileTypeBrandIcon(ext)).Size(22, 22)
						if !tpl.Enabled {
							img.Opacity(0.42)
						}

						labelCol := t.Text
						if !tpl.Enabled {
							labelCol = t.TextMuted
						}

						ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tpl.Label).FontSize(13).TextColor(labelCol)
							ui.Text(c, badgeExt).FontSize(11).TextColor(t.TextMuted)
						})

						if appleSwitch(c, t, "rc-tpl-"+ext, tpl.Label, &tpl.Enabled) {
							s.SaveConfig()
						}

						delBtn := ui.ButtonBase(c.Key("rc-tpl-del-" + ext)).
							Size(24, 24).
							Radius(6).
							Background(t.SurfaceBg).
							Border(0.5, t.Border).
							Center().
							Label("移除 " + tpl.Label)
						if delBtn.Hovered() {
							delBtn.Background(t.DangerSoft)
						}
						delBtn.Children(func() {
							fg := t.TextMuted
							if delBtn.Hovered() {
								fg = t.Danger
							}
							renderKubaiIconHover(c, "rc-tpl-del-"+ext, iconClose, 12, fg, delBtn.Hovered())
						})
						if delBtn.Clicked() {
							s.removeFileTemplate(ext)
						}
					})
			}

			if len(s.Cfg.RightClick.Templates) > 0 {
				hairlineDivider(c, t)
			}

			ui.Row(c).FillWidth().Padding(9, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				extField := ui.TextInput(c.Key("tpl-ext-in"), &s.newFileExtInput).
					Placeholder(".py").
					Width(78).
					Height(26).
					Radius(6).
					FontSize(11.5).
					Label("扩展名")
				labelField := ui.TextInput(c.Key("tpl-label-in"), &s.newFileLabelInput).
					Placeholder("文件说明（可选）").
					Grow(1).
					Height(26).
					Radius(6).
					FontSize(11.5).
					Label("文件说明")

				addClicked := glassPillButton(c, t, "tpl-add-btn", "添加", nil, false, false).Clicked()
				if addClicked || extField.Submitted() || labelField.Submitted() {
					s.addCustomFileTemplate()
				}
			})
		})

		ui.Text(c, "控制访达右键「新建文件」子菜单中展示的文件类型，关闭或添加后自动生效。").
			FontSize(11).
			TextColor(t.TextMuted).
			Padding(0, 4)
	})
}

func (s *AppState) addCustomFileTemplate() {
	raw := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s.newFileExtInput)), ".")
	if raw == "" {
		return
	}
	ext := "." + raw
	for _, tpl := range s.Cfg.RightClick.Templates {
		if strings.EqualFold(tpl.Ext, ext) {
			s.newFileExtInput = ""
			s.newFileLabelInput = ""
			return
		}
	}
	label := strings.TrimSpace(s.newFileLabelInput)
	if label == "" {
		label = strings.ToUpper(raw) + " 文件"
	}
	s.Cfg.RightClick.Templates = append(s.Cfg.RightClick.Templates, config.FileTemplate{
		Ext:     ext,
		Label:   label,
		Enabled: true,
	})
	s.newFileExtInput = ""
	s.newFileLabelInput = ""
	s.SaveConfig()
}

func (s *AppState) removeFileTemplate(ext string) {
	next := make([]config.FileTemplate, 0, len(s.Cfg.RightClick.Templates))
	for _, tpl := range s.Cfg.RightClick.Templates {
		if tpl.Ext != ext {
			next = append(next, tpl)
		}
	}
	if len(next) == len(s.Cfg.RightClick.Templates) {
		return
	}
	s.Cfg.RightClick.Templates = next
	s.SaveConfig()
}
