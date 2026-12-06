package zestui

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/theme"
)

type appleSwitchAnimKey struct{}

// applyGlassWindowBackdrop 直接在 Root 底层绘制磨砂色调与可选氛围微光（绝不叠加在前景子节点之上）。
func applyGlassWindowBackdrop(c *ui.Context, t theme.Tokens, atmo theme.Atmosphere) {
	c.SetTheme(t.UITheme())
	vibrant := c.Vibrancy()
	if vibrant {
		c.Root().Background(ui.Transparent)
	} else {
		c.Root().Background(t.WindowBg)
	}

	c.Root().Draw(func(p *ui.Painter, r ui.Rect) {
		if vibrant {
			p.Fill(r, t.GlassWash, 0)
		}
		if atmo.ID != "" && atmo.ID != theme.AtmoAuto {
			p.FillGradient(
				r,
				ui.LinearGradient{From: atmo.WashA, To: atmo.WashB, Angle: 135},
				0,
			)
		}
	})
}

// hairlineGroup 渲染原型样式的轻量细线分组容器。
func hairlineGroup(c *ui.Context, t theme.Tokens, key string, fn func()) ui.Element {
	return ui.Column(c.Key(key)).
		FillWidth().
		Radius(12).
		Background(t.GlassCard).
		Border(1, t.Border).
		Children(fn)
}

// hairlineDivider 渲染列表项之间的内缩细分割线。
func hairlineDivider(c *ui.Context, t theme.Tokens) {
	ui.Box(c).FillWidth().Padding(0, 14).Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(t.Border)
	})
}

// glassSectionCard 渲染分组卡片容器。
func glassSectionCard(c *ui.Context, t theme.Tokens, key string, fn func()) ui.Element {
	return hairlineGroup(c, t, key, fn)
}

// glassPillButton 渲染通透细线胶囊按钮（无多层毛玻璃黑圈叠影）。
func glassPillButton(
	c *ui.Context,
	t theme.Tokens,
	key, label string,
	icon *ui.SVG,
	active, prominent bool,
) ui.Element {
	bg := t.SurfaceBg
	fg := t.Text
	borderCol := t.Border

	btn := ui.ButtonBase(c.Key(key)).
		Height(26).
		Padding(0, 11).
		Radius(13).
		Center().
		Label(label)

	switch {
	case prominent:
		bg = t.Accent
		fg = t.AccentFg
		borderCol = t.Accent
	case active:
		bg = t.AccentSoft
		fg = t.Accent
		borderCol = t.AccentBorder
	case btn.Hovered():
		bg = t.HoverBg
	}

	btn.Background(bg).Border(1, borderCol)
	btn.Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			if icon != nil {
				renderKubaiIconHover(c, "pill-"+key, icon, 13, fg, btn.Hovered())
			}
			txt := ui.Text(c, label).FontSize(11.5).TextColor(fg)
			if prominent {
				txt.Bold()
			}
		})
	})
	return btn
}

// appleSwitch 渲染对齐 macOS / 原型规格的 38×22px 原生滑动开关。
func appleSwitch(c *ui.Context, t theme.Tokens, key, label string, val *bool) bool {
	trackCol := t.BorderStrong
	target := float32(2)
	if *val {
		trackCol = t.Accent
		target = 18
	}

	btn := ui.ButtonBase(c.Key(key)).
		Size(38, 22).
		Radius(11).
		Background(trackCol).
		Label(label)
	pos := btn.Animate(appleSwitchAnimKey{}, target, 160*time.Millisecond)
	btn.Children(func() {
		ui.Box(c).
			Absolute().
			Top(2).
			Left(pos).
			Size(18, 18).
			Radius(9).
			Background(ui.Hex("#FFFFFF")).
			Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.25)).
			PassThrough()
	})
	if btn.Clicked() {
		*val = !*val
		return true
	}
	return false
}
