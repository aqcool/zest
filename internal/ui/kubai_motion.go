package zestui

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

type kubaiPlayState struct {
	wasHovered bool
	startAt    time.Time
	playing    bool
}

var (
	kubaiAnimsMu sync.Mutex
	kubaiAnims   = make(map[string]*kubaiPlayState)
)

type kubaiPose struct {
	DX, DY float32
	RotDeg float32
	SX, SY float32
	OX, OY float32
	Alpha  float32
	Trim   float32
}

func defaultKubaiPose() kubaiPose {
	return kubaiPose{SX: 1, SY: 1, Alpha: 1, Trim: 1}
}

type kubaiLayer struct {
	ID        string
	Path      *ui.Path
	Build     func(tMs float64) *ui.Path
	FillTint  bool
	FillSolid bool
	Stroke    bool
}

type kubaiSpec struct {
	Duration float64 // 总时长（秒）
	Layers   []kubaiLayer
	Pose     func(layerID string, tMs float64) kubaiPose
}

// kubaiClamp 将数值限制在 [a, b] 区间。
func kubaiClamp(v, a, b float64) float64 {
	if v < a {
		return a
	}
	if v > b {
		return b
	}
	return v
}

// kubaiSettle 计算欠阻尼弹簧收敛曲线，用于悬停回弹收尾。
func kubaiSettle(t, hz, z float64) float64 {
	if t <= 0 {
		return 1
	}
	w := 2 * math.Pi * hz
	wd := w * math.Sqrt(1-z*z)
	return math.Exp(-z*w*t) * (math.Cos(wd*t) + ((z*w)/wd)*math.Sin(wd*t))
}

func kubaiEaseOut(u float64) float64 {
	u = kubaiClamp(u, 0, 1)
	return 1 - math.Pow(1-u, 3)
}

func kubaiInOut(u float64) float64 {
	u = kubaiClamp(u, 0, 1)
	if u < 0.5 {
		return 4 * u * u * u
	}
	return 1 - math.Pow(-2*u+2, 3)/2
}

const kubaiHomeSec = 0.72

func kubaiKeysValue(tMs, goMs, rest float64, pts ...float64) float64 {
	if len(pts) == 0 || tMs <= 0 {
		return rest
	}
	if goMs <= 0 {
		goMs = 190 + float64(len(pts)-1)*150
	}
	if tMs < goMs {
		seg := goMs / float64(len(pts))
		idx := int(tMs / seg)
		if idx >= len(pts) {
			idx = len(pts) - 1
		}
		prev := rest
		if idx > 0 {
			prev = pts[idx-1]
		}
		cur := pts[idx]
		u := (tMs - float64(idx)*seg) / seg
		if idx == 0 {
			return prev + (cur-prev)*kubaiEaseOut(u)
		}
		return prev + (cur-prev)*kubaiInOut(u)
	}
	last := pts[len(pts)-1]
	return rest + (last-rest)*kubaiSettle((tMs-goMs)/1000.0, 2.2, 0.55)
}

func kubaiRotatePose(tMs, deg, dip, ox, oy float64) kubaiPose {
	p := defaultKubaiPose()
	p.OX, p.OY = float32(ox), float32(oy)
	if tMs < 0 {
		return p
	}
	big := math.Abs(deg) >= 180
	hz, z, lenMs := 1.9, 0.5, 820.0
	if big {
		hz, z, lenMs = 1.25, 0.62, 1050.0
	}
	p.RotDeg = float32(deg * (1 - kubaiSettle(tMs/1000.0, hz, z)))
	if dip > 0 {
		sc := 1 - dip*kubaiClamp(tMs/50.0, 0, 1)*kubaiClamp((lenMs-tMs)/260.0, 0, 1)
		p.SX, p.SY = float32(sc), float32(sc)
	}
	return p
}

func kubaiDrawTrim(tMs, staggerMs float64, idx int) float32 {
	if tMs < 0 {
		return 1
	}
	return float32(kubaiEaseOut((tMs - float64(idx)*staggerMs) / 380.0))
}

func kubaiOrbitOffset(tMs, r, turns float64) (float32, float32) {
	if tMs < 0 {
		return 0, 0
	}
	lenMs := 700 * turns
	q := 2 * math.Pi * turns * kubaiInOut(tMs/lenMs)
	return float32(r * math.Sin(q)), float32(r * (math.Cos(q) - 1) * 0.9)
}

func kubaiVariableAlpha(tMs, stepMs float64, idx, total int) float32 {
	if tMs < 0 {
		return 1
	}
	period := 120 + float64(total)*stepMs + 460
	if tMs >= period {
		return 1
	}
	const dim = 0.25
	if tMs < 120 {
		return float32(1 - (1-dim)*kubaiClamp(tMs/120.0, 0, 1))
	}
	on := tMs - 120 - float64(idx)*stepMs
	lit := 0.0
	if on >= 0 {
		if on < stepMs*1.5 {
			lit = kubaiClamp(on/120.0, 0, 1)
		} else {
			lit = 1 - kubaiClamp((on-stepMs*1.5)/120.0, 0, 1)
		}
	}
	end := period - 140
	tail := 0.0
	if tMs > end {
		tail = kubaiClamp((tMs-end)/120.0, 0, 1)
	}
	return float32(dim + (1-dim)*math.Max(lit, tail))
}

func kPath(d string) *ui.Path {
	return ui.MustParsePath(d).Cap(ui.RoundCap).Join(ui.RoundJoin)
}

func kRoundedRect(x, y, w, h, r float32) *ui.Path {
	return (&ui.Path{}).
		Cap(ui.RoundCap).
		Join(ui.RoundJoin).
		MoveTo(x+r, y).
		LineTo(x+w-r, y).
		QuadTo(x+w, y, x+w, y+r).
		LineTo(x+w, y+h-r).
		QuadTo(x+w, y+h, x+w-r, y+h).
		LineTo(x+r, y+h).
		QuadTo(x, y+h, x, y+h-r).
		LineTo(x, y+r).
		QuadTo(x, y, x+r, y).
		Close()
}

var kubaiSpecs = map[*ui.SVG]*kubaiSpec{
	iconPalette: {
		Duration: (120 + 3*160 + 460) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "board", Path: kPath("M14.195 20.805A9.075 9.075 0 1 1 20.805 14.195A4.926 4.926 0 0 0 14.195 20.805Z"), FillTint: true, Stroke: true},
			{ID: "p0", Path: (&ui.Path{}).Circle(7.418, 12.401, 1.291), FillSolid: true},
			{ID: "p1", Path: (&ui.Path{}).Circle(9.362, 8.232, 1.291), FillSolid: true},
			{ID: "p2", Path: (&ui.Path{}).Circle(13.944, 7.831, 1.291), FillSolid: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			switch id {
			case "p0":
				p.Alpha = kubaiVariableAlpha(tMs, 160, 0, 3)
			case "p1":
				p.Alpha = kubaiVariableAlpha(tMs, 160, 1, 3)
			case "p2":
				p.Alpha = kubaiVariableAlpha(tMs, 160, 2, 3)
			}
			return p
		},
	},
	iconSliders: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{
				ID: "t1",
				Build: func(tMs float64) *ui.Path {
					dx := 0.0
					if tMs >= 0 {
						dx = kubaiKeysValue(tMs, 340, 0, -7.7, -7.7, 0)
					}
					kx := 16.0 + dx
					path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin)
					if kx-3.6 > 3.925 {
						path.MoveTo(3.925, 7).LineTo(float32(kx-3.6), 7)
					}
					if kx+3.6 < 20.075 {
						path.MoveTo(float32(kx+3.6), 7).LineTo(20.075, 7)
					}
					return path
				},
				Stroke: true,
			},
			{
				ID: "t2",
				Build: func(tMs float64) *ui.Path {
					dx := 0.0
					if tMs >= 0 {
						dx = kubaiKeysValue(tMs, 340, 0, 7.7, 7.7, 0)
					}
					kx := 8.0 + dx
					path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin)
					if kx-3.6 > 3.925 {
						path.MoveTo(3.925, 17).LineTo(float32(kx-3.6), 17)
					}
					if kx+3.6 < 20.075 {
						path.MoveTo(float32(kx+3.6), 17).LineTo(20.075, 17)
					}
					return path
				},
				Stroke: true,
			},
			{ID: "k1", Path: (&ui.Path{}).Circle(16, 7, 2.825), FillTint: true, Stroke: true},
			{ID: "k2", Path: (&ui.Path{}).Circle(8, 17, 2.825), FillTint: true, Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs < 0 {
				return p
			}
			switch id {
			case "k1":
				p.DX = float32(kubaiKeysValue(tMs, 340, 0, -7.7, -7.7, 0))
			case "k2":
				p.DX = float32(kubaiKeysValue(tMs, 340, 0, 7.7, 7.7, 0))
			}
			return p
		},
	},
	iconKeyboard: {
		Duration: (120 + 5*120 + 460) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "case", Path: kPath("M2.925 10.56C2.925 8.647 2.925 7.433 3.679 6.679C4.433 5.925 5.647 5.925 7.56 5.925L16.44 5.925C18.353 5.925 19.567 5.925 20.321 6.679C21.075 7.433 21.075 8.647 21.075 10.56L21.075 13.44C21.075 15.353 21.075 16.567 20.321 17.321C19.567 18.075 18.353 18.075 16.44 18.075L7.56 18.075C5.647 18.075 4.433 18.075 3.679 17.321C2.925 16.567 2.925 15.353 2.925 13.44Z"), FillTint: true, Stroke: true},
			{ID: "k0", Path: (&ui.Path{}).Circle(6.637, 10, 1), FillSolid: true},
			{ID: "k1", Path: (&ui.Path{}).Circle(10.213, 10, 1), FillSolid: true},
			{ID: "k2", Path: (&ui.Path{}).Circle(13.787, 10, 1), FillSolid: true},
			{ID: "k3", Path: (&ui.Path{}).Circle(17.363, 10, 1), FillSolid: true},
			{ID: "space", Path: kPath("M8 14L16 14"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			switch id {
			case "k0":
				p.Alpha = kubaiVariableAlpha(tMs, 120, 0, 5)
			case "k1":
				p.Alpha = kubaiVariableAlpha(tMs, 120, 1, 5)
			case "k2":
				p.Alpha = kubaiVariableAlpha(tMs, 120, 2, 5)
			case "k3":
				p.Alpha = kubaiVariableAlpha(tMs, 120, 3, 5)
			case "space":
				p.Alpha = kubaiVariableAlpha(tMs, 120, 4, 5)
			}
			return p
		},
	},
	iconShield: {
		Duration: 0.44,
		Layers: []kubaiLayer{
			{ID: "shield", Path: kPath("M4.925 6A3.075 3.075 0 0 1 8 2.925H16A3.075 3.075 0 0 1 19.075 6V11.5A10.017 10.017 0 0 1 12 21.075A10.017 10.017 0 0 1 4.925 11.5Z"), FillTint: true, Stroke: true},
			{ID: "check", Path: kPath("M8.555 11.5L10.94 13.885L15.445 9.38"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if id == "check" {
				p.Trim = kubaiDrawTrim(tMs, 0, 0)
			}
			return p
		},
	},
	iconMenu: {
		Duration: (380 + 150 + 60) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "t0", Path: kPath("M4.925 5.86C4.925 5.061 4.925 4.555 5.24 4.24C5.555 3.925 6.061 3.925 6.86 3.925L9.14 3.925C9.939 3.925 10.445 3.925 10.76 4.24C11.075 4.555 11.075 5.061 11.075 5.86L11.075 8.14C11.075 8.939 11.075 9.445 10.76 9.76C10.445 10.075 9.939 10.075 9.14 10.075L6.86 10.075C6.061 10.075 5.555 10.075 5.24 9.76C4.925 9.445 4.925 8.939 4.925 8.14Z"), FillTint: true, Stroke: true},
			{ID: "l0", Path: kPath("M15.925 5L21.075 5"), Stroke: true},
			{ID: "l1", Path: kPath("M15.925 9L21.075 9"), Stroke: true},
			{ID: "t1", Path: kPath("M4.925 15.86C4.925 15.061 4.925 14.555 5.24 14.24C5.555 13.925 6.061 13.925 6.86 13.925L9.14 13.925C9.939 13.925 10.445 13.925 10.76 14.24C11.075 14.555 11.075 15.061 11.075 15.86L11.075 18.14C11.075 18.939 11.075 19.445 10.76 19.76C10.445 20.075 9.939 20.075 9.14 20.075L6.86 20.075C6.061 20.075 5.555 20.075 5.24 19.76C4.925 19.445 4.925 18.939 4.925 18.14Z"), FillTint: true, Stroke: true},
			{ID: "l2", Path: kPath("M15.925 15L21.075 15"), Stroke: true},
			{ID: "l3", Path: kPath("M15.925 19L21.075 19"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			switch id {
			case "t0", "l0", "l1":
				p.Trim = kubaiDrawTrim(tMs, 150, 0)
			case "t1", "l2", "l3":
				p.Trim = kubaiDrawTrim(tMs, 150, 1)
			}
			return p
		},
	},
	iconFilePlus: {
		Duration: 0.82,
		Layers: []kubaiLayer{
			{ID: "page", Path: kPath("M10.46 21.075C8.175 21.075 6.726 21.075 5.826 20.174C4.925 19.274 4.925 17.825 4.925 15.54L4.925 8.46C4.925 6.175 4.925 4.726 5.826 3.826C6.726 2.925 8.175 2.925 10.46 2.925L13.54 2.925C15.825 2.925 17.274 2.925 18.174 3.826C19.075 4.726 19.075 6.175 19.075 8.46L19.075 13.197"), Stroke: true},
			{ID: "l1", Path: kPath("M8.775 8L15.225 8"), Stroke: true},
			{ID: "l2", Path: kPath("M8.775 12L14.025 12"), Stroke: true},
			{ID: "badge", Path: kPath("M16 14.925L16 21.075M12.925 18L19.075 18"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			if id == "badge" {
				return kubaiRotatePose(tMs, 90, 0, 16, 18)
			}
			return defaultKubaiPose()
		},
	},
	iconCopy: {
		Duration: (190 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "back", Path: kPath("M6.7 15.075C5.5 15.075 4.9 14.7 4.606 14.394C3.925 13.713 3.925 12.617 3.925 10.89L3.925 8.11C3.925 6.383 3.925 5.287 4.606 4.606C5.287 3.925 6.383 3.925 8.11 3.925L10.89 3.925C12.617 3.925 13.713 3.925 14.394 4.606C14.75 4.96 15.0 5.55 15.06 6.7"), Stroke: true},
			{ID: "front", Path: kPath("M8.925 13.11C8.925 11.383 8.925 10.287 9.606 9.606C10.287 8.925 11.383 8.925 13.11 8.925L15.89 8.925C17.617 8.925 18.713 8.925 19.394 9.606C20.075 10.287 20.075 11.383 20.075 13.11L20.075 15.89C20.075 17.617 20.075 18.713 19.394 19.394C18.713 20.075 17.617 20.075 15.89 20.075L13.11 20.075C11.383 20.075 10.287 20.075 9.606 19.394C8.925 18.713 8.925 17.617 8.925 15.89Z"), FillTint: true, Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs < 0 {
				return p
			}
			switch id {
			case "front":
				p.DX = float32(kubaiKeysValue(tMs, 190, 0, 1.0))
				p.DY = float32(kubaiKeysValue(tMs, 190, 0, 1.0))
			case "back":
				p.DX = float32(kubaiKeysValue(tMs, 190, 0, -0.9))
				p.DY = float32(kubaiKeysValue(tMs, 190, 0, -0.9))
			}
			return p
		},
	},
	iconEye: {
		Duration: (420 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "eye", Path: kPath("M2.925 12A9.816 9.816 0 0 1 21.075 12A9.816 9.816 0 0 1 2.925 12Z"), FillTint: true, Stroke: true},
			{ID: "iris", Path: (&ui.Path{}).Circle(12, 12, 2.65), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			p.OX, p.OY = 12, 12
			if tMs >= 0 {
				p.SY = float32(kubaiKeysValue(tMs, 420, 1, 0.12, 1))
			}
			return p
		},
	},
	iconFileCode: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "page", Path: kPath("M4.925 8.46C4.925 6.175 4.925 4.726 5.826 3.826C6.726 2.925 8.175 2.925 10.46 2.925L13.54 2.925C15.825 2.925 17.274 2.925 18.174 3.826C19.075 4.726 19.075 6.175 19.075 8.46L19.075 15.54C19.075 17.825 19.075 19.274 18.174 20.174C17.274 21.075 15.825 21.075 13.54 21.075L10.46 21.075C8.175 21.075 6.726 21.075 5.826 20.174C4.925 19.274 4.925 17.825 4.925 15.54Z"), FillTint: true, Stroke: true},
			{ID: "lt", Path: kPath("M10.325 9L8.275 12L10.325 15"), Stroke: true},
			{ID: "gt", Path: kPath("M13.675 9L15.725 12L13.675 15"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs < 0 {
				return p
			}
			switch id {
			case "lt":
				p.DX = float32(kubaiKeysValue(tMs, 340, 0, -0.8, 0.2))
			case "gt":
				p.DX = float32(kubaiKeysValue(tMs, 340, 0, 0.8, -0.2))
			}
			return p
		},
	},
	iconRect: {
		Duration: 0.82,
		Layers: []kubaiLayer{
			{ID: "shape", Path: kPath("M3.925 10.36C3.925 7.704 3.925 6.019 4.972 4.972C6.019 3.925 7.704 3.925 10.36 3.925L13.64 3.925C16.296 3.925 17.981 3.925 19.028 4.972C20.075 6.019 20.075 7.704 20.075 10.36L20.075 13.64C20.075 16.296 20.075 17.981 19.028 19.028C17.981 20.075 16.296 20.075 13.64 20.075L10.36 20.075C7.704 20.075 6.019 20.075 4.972 19.028C3.925 17.981 3.925 16.296 3.925 13.64Z"), FillTint: true, Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			return kubaiRotatePose(tMs, 90, 0.08, 12, 12)
		},
	},
	iconEllipse: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "shape", Path: (&ui.Path{}).Circle(12, 12, 9.075), FillTint: true, Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			p.OX, p.OY = 12, 12
			if tMs >= 0 {
				sc := float32(kubaiKeysValue(tMs, 340, 1, 0.86, 1.04))
				p.SX, p.SY = sc, sc
			}
			return p
		},
	},
	iconArrow: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "arrow", Path: kPath("M5.58 18.42L17 7M9.929 7L17 7L17 14.071"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs >= 0 {
				p.DX = float32(kubaiKeysValue(tMs, 340, 0, 1.2, -0.25))
				p.DY = float32(kubaiKeysValue(tMs, 340, 0, -1.2, 0.25))
			}
			return p
		},
	},
	iconPen: {
		Duration: 1.40,
		Layers: []kubaiLayer{
			{ID: "pencil", Path: kPath("M5.888 20.211C4.465 20.768 3.808 21.025 3.391 20.609C2.975 20.192 3.232 19.535 3.789 18.112L4.508 16.274L16.904 3.879C17.167 3.615 17.767 3.016 18.513 3.016C19.258 3.016 19.858 3.615 20.121 3.879C20.385 4.142 20.984 4.742 20.984 5.487C20.984 6.233 20.385 6.833 20.121 7.096L7.726 19.492Z"), FillTint: true, Stroke: true},
			{ID: "band", Path: kPath("M15.681 5.102L18.898 8.319"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			p.DX, p.DY = kubaiOrbitOffset(tMs, 0.8, 2)
			return p
		},
	},
	iconMosaic: {
		Duration: (340 + 720 + 210) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "t0", Path: kPath("M3.925 5.86C3.925 5.061 3.925 4.555 4.24 4.24C4.555 3.925 5.061 3.925 5.86 3.925L8.14 3.925C8.939 3.925 9.445 3.925 9.76 4.24C10.075 4.555 10.075 5.061 10.075 5.86L10.075 8.14C10.075 8.939 10.075 9.445 9.76 9.76C9.445 10.075 8.939 10.075 8.14 10.075L5.86 10.075C5.061 10.075 4.555 10.075 4.24 9.76C3.925 9.445 3.925 8.939 3.925 8.14Z"), FillTint: true, Stroke: true},
			{ID: "t1", Path: kPath("M13.925 5.86C13.925 5.061 13.925 4.555 14.24 4.24C14.555 3.925 15.061 3.925 15.86 3.925L18.14 3.925C18.939 3.925 19.445 3.925 19.76 4.24C20.075 4.555 20.075 5.061 20.075 5.86L20.075 8.14C20.075 8.939 20.075 9.445 19.76 9.76C19.445 10.075 18.939 10.075 18.14 10.075L15.86 10.075C15.061 10.075 14.555 10.075 14.24 9.76C13.925 9.445 13.925 8.939 13.925 8.14Z"), FillTint: true, Stroke: true},
			{ID: "t2", Path: kPath("M3.925 15.86C3.925 15.061 3.925 14.555 4.24 14.24C4.555 13.925 5.061 13.925 5.86 13.925L8.14 13.925C8.939 13.925 9.445 13.925 9.76 14.24C10.075 14.555 10.075 15.061 10.075 15.86L10.075 18.14C10.075 18.939 10.075 19.445 9.76 19.76C9.445 20.075 8.939 20.075 8.14 20.075L5.86 20.075C5.061 20.075 4.555 20.075 4.24 19.76C3.925 19.445 3.925 18.939 3.925 18.14Z"), FillTint: true, Stroke: true},
			{ID: "t3", Path: kPath("M13.925 15.86C13.925 15.061 13.925 14.555 14.24 14.24C14.555 13.925 15.061 13.925 15.86 13.925L18.14 13.925C18.939 13.925 19.445 13.925 19.76 14.24C20.075 14.555 20.075 15.061 20.075 15.86L20.075 18.14C20.075 18.939 20.075 19.445 19.76 19.76C19.445 20.075 18.939 20.075 18.14 20.075L15.86 20.075C15.061 20.075 14.555 20.075 14.24 19.76C13.925 19.445 13.925 18.939 13.925 18.14Z"), FillTint: true, Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			p.OX, p.OY = 12, 12
			if tMs < 0 {
				return p
			}
			idx := 0
			switch id {
			case "t1":
				idx = 1
			case "t2":
				idx = 2
			case "t3":
				idx = 3
			}
			sc := float32(kubaiKeysValue(tMs-float64(idx)*70, 340, 1, 0.86, 1.03))
			p.SX, p.SY = sc, sc
			return p
		},
	},
	iconStep: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "ring", Path: (&ui.Path{}).Circle(12, 12, 8.5), FillTint: true, Stroke: true},
			{ID: "num", Path: kPath("M10.6 9.5L12.3 8.3V15.8"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			p.OX, p.OY = 12, 12
			if tMs >= 0 {
				sc := float32(kubaiKeysValue(tMs, 340, 1, 0.86, 1.06))
				p.SX, p.SY = sc, sc
			}
			return p
		},
	},
	iconText: {
		Duration: (380 + 2*150 + 40) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "bar", Path: kPath("M4.925 7V4H19.075V7"), Stroke: true},
			{ID: "stem", Path: kPath("M12 4L12 20"), Stroke: true},
			{ID: "foot", Path: kPath("M9 20L15 20"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			switch id {
			case "bar":
				p.Trim = kubaiDrawTrim(tMs, 150, 0)
			case "stem":
				p.Trim = kubaiDrawTrim(tMs, 150, 1)
			case "foot":
				p.Trim = kubaiDrawTrim(tMs, 150, 2)
			}
			return p
		},
	},
	iconUndo: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "arc", Path: kPath("M20.154 16.777A7.825 7.825 0 1 0 4.846 16.777"), Stroke: true},
			{ID: "head", Path: kPath("M7.191 14.178L4.846 16.777L2.247 14.432"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			p.OX, p.OY = 12.5, 15.15
			if tMs >= 0 {
				p.RotDeg = float32(kubaiKeysValue(tMs, 340, 0, -28, 4))
			}
			return p
		},
	},
	iconScroll: {
		Duration: (360 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "top", Path: kPath("M3.925 6C3.925 4.854 4.854 3.925 6 3.925L18 3.925C19.146 3.925 20.075 4.854 20.075 6C20.075 7.146 19.146 8.075 18 8.075L6 8.075C4.854 8.075 3.925 7.146 3.925 6Z"), FillTint: true, Stroke: true},
			{ID: "bottom", Path: kPath("M3.925 18C3.925 18 3.925 17.141 4.533 16.533C5.141 15.925 6 15.925 6 15.925L18 15.925C18 15.925 18.859 15.925 19.467 16.533C20.075 17.141 20.075 18 20.075 18C20.075 18 20.075 18.859 19.467 19.467C18.859 20.075 18 20.075 18 20.075L6 20.075C6 20.075 5.141 20.075 4.533 19.467C3.925 18.859 3.925 18 3.925 18Z"), FillTint: true, Stroke: true},
			{ID: "sides", Path: kPath("M6 8.075L6 15.925M18 8.075L18 15.925"), Stroke: true},
			{ID: "text", Path: kPath("M9.35 12L14.65 12"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs < 0 {
				return p
			}
			switch id {
			case "bottom":
				p.DY = float32(kubaiKeysValue(tMs, 360, 0, -2.6, 0))
			case "sides", "text":
				p.OX, p.OY = 12, 9
				p.SY = float32(kubaiKeysValue(tMs, 360, 1, 0.55, 1))
			}
			return p
		},
	},
	iconPin: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "head", Path: kPath("M7.925 5.175C7.925 4.246 7.925 3.657 8.291 3.291C8.657 2.925 9.246 2.925 10.175 2.925L13.825 2.925C14.754 2.925 15.343 2.925 15.709 3.291C16.075 3.657 16.075 4.246 16.075 5.175L16.075 5.925C16.075 6.207 16.075 6.561 15.855 6.78C15.636 7 15.282 7 15 7V11L18.579 14.513C18.695 14.627 18.888 14.816 18.982 15.039C19.075 15.262 19.075 15.532 19.075 15.695C19.075 16.018 19.075 16.489 18.782 16.782C18.489 17.075 18.018 17.075 17.695 17.075L6.305 17.075C5.982 17.075 5.511 17.075 5.218 16.782C4.925 16.489 4.925 16.018 4.925 15.695C4.925 15.532 4.925 15.262 5.018 15.039C5.112 14.816 5.305 14.627 5.421 14.513L9 11V7C8.718 7 8.364 7 8.145 6.78C7.925 6.561 7.925 6.207 7.925 5.925Z"), FillTint: true, Stroke: true},
			{ID: "needle", Path: kPath("M12 17.075L12 21.075"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs >= 0 {
				p.DY = float32(kubaiKeysValue(tMs, 340, 0, -1.2, 0.6))
			}
			return p
		},
	},
	iconSave: {
		Duration: (300 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "disk", Path: kPath("M3.925 9.46C3.925 7.175 3.925 5.726 4.826 4.826C5.726 3.925 7.175 3.925 9.46 3.925L15.605 3.925C15.975 3.925 16.242 3.925 16.462 4.016C16.683 4.108 16.872 4.297 17.133 4.558L19.442 6.867C19.703 7.128 19.892 7.317 19.984 7.538C20.075 7.758 20.075 8.025 20.075 8.395L20.075 14.54C20.075 16.825 20.075 18.274 19.174 19.174C18.274 20.075 16.825 20.075 14.54 20.075L9.46 20.075C7.175 20.075 5.726 20.075 4.826 19.174C3.925 18.274 3.925 16.825 3.925 14.54Z"), FillTint: true, Stroke: true},
			{ID: "shutter", Path: kPath("M8 3.925V7A1 1 0 0 0 9 8H14A1 1 0 0 0 15 7V3.925"), Stroke: true},
			{ID: "label", Path: kPath("M8 20.075V15A1 1 0 0 1 9 14H15A1 1 0 0 1 16 15V20.075"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if id == "shutter" && tMs >= 0 {
				p.DX = float32(kubaiKeysValue(tMs, 300, 0, -2.0))
			}
			return p
		},
	},
	iconClose: {
		Duration: 0.82,
		Layers: []kubaiLayer{
			{ID: "x", Path: kPath("M5.925 5.925L18.075 18.075M18.075 5.925L5.925 18.075"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			return kubaiRotatePose(tMs, 90, 0, 12, 12)
		},
	},
	iconCheck: {
		Duration: 0.42,
		Layers: []kubaiLayer{
			{ID: "check", Path: kPath("M3.925 11.786L9.595 17.456L20.075 5.944"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			p.Trim = kubaiDrawTrim(tMs, 0, 0)
			return p
		},
	},
	iconPlus: {
		Duration: 0.82,
		Layers: []kubaiLayer{
			{ID: "plus", Path: kPath("M12 3.925L12 20.075M3.925 12L20.075 12"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			return kubaiRotatePose(tMs, 90, 0, 12, 12)
		},
	},
	iconPlay: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "play", Path: kPath("M5.925 10.371C5.925 7.049 5.925 5.329 7.205 4.613C8.484 3.897 9.951 4.798 12.78 6.536L15.433 8.166C18.01 9.748 19.399 10.602 19.399 12C19.399 13.398 18.01 14.252 15.433 15.834L12.78 17.464C9.951 19.202 8.484 20.103 7.205 19.387C5.925 18.671 5.925 16.951 5.925 13.629Z"), FillTint: true, Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs >= 0 {
				p.DX = float32(kubaiKeysValue(tMs, 340, 0, 1.2, -0.2))
			}
			return p
		},
	},
	iconPause: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "left", Path: kPath("M4.925 6C4.925 5.59 4.925 4.848 5.386 4.386C5.848 3.925 6.59 3.925 7 3.925C7.41 3.925 8.152 3.925 8.614 4.386C9.075 4.848 9.075 5.59 9.075 6V18C9.075 18.41 9.075 19.152 8.614 19.614C8.152 20.075 7.41 20.075 7 20.075C6.59 20.075 5.848 20.075 5.386 19.614C4.925 19.152 4.925 18.41 4.925 18Z"), FillTint: true, Stroke: true},
			{ID: "right", Path: kPath("M14.925 6C14.925 5.59 14.925 4.848 15.386 4.386C15.848 3.925 16.59 3.925 17 3.925C17.41 3.925 18.152 3.925 18.614 4.386C19.075 4.848 19.075 5.59 19.075 6V18C19.075 18.41 19.075 19.152 18.614 19.614C18.152 20.075 17.41 20.075 17 20.075C16.59 20.075 15.848 20.075 15.386 19.614C14.925 19.152 14.925 18.41 14.925 18Z"), FillTint: true, Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs < 0 {
				return p
			}
			switch id {
			case "left":
				p.DX = float32(kubaiKeysValue(tMs, 340, 0, -0.7, 0.15))
			case "right":
				p.DX = float32(kubaiKeysValue(tMs, 340, 0, 0.7, -0.15))
			}
			return p
		},
	},
	iconHighlighter: {
		Duration: (380 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "tip", Path: kPath("M9.5 14.5L15.8 8.2L19 11.4L12.7 17.7L8.2 18.8Z"), FillTint: true, Stroke: true},
			{ID: "cap", Path: kPath("M15 4.5L19.5 9"), Stroke: true},
			{ID: "line", Path: kPath("M4.5 20H16"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			if id == "line" {
				p := defaultKubaiPose()
				p.Trim = kubaiDrawTrim(tMs, 0, 0)
				return p
			}
			return kubaiRotatePose(tMs, -12, -1.0, 12, 14)
		},
	},
	iconSpotlight: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "frame", Path: kRoundedRect(3.5, 4.5, 17, 15, 3), Stroke: true},
			{ID: "spot", Path: (&ui.Path{}).Circle(12, 12, 4.2), FillTint: true, Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if id == "spot" && tMs >= 0 {
				s := float32(kubaiKeysValue(tMs, 340, 1, 1.22, 0.94))
				p.SX, p.SY = s, s
				p.OX, p.OY = 12, 12
			}
			return p
		},
	},
	iconRedo: {
		Duration: (360 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "arc", Path: kPath("M3.846 16.777A7.825 7.825 0 1 1 19.154 16.777"), Stroke: true},
			{ID: "tip", Path: kPath("M16.809 14.178L19.154 16.777L21.753 14.432"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			return kubaiRotatePose(tMs, 36, 0, 12, 12)
		},
	},
	iconOCR: {
		Duration: (360 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "box", Path: kRoundedRect(6.5, 7, 11, 10, 1.8), FillTint: true},
			{ID: "corners", Path: kPath("M4 8V5.5C4 4.672 4.672 4 5.5 4H8M16 4H18.5C19.328 4 20 4.672 20 5.5V8M20 16V18.5C20 19.328 19.328 20 18.5 20H16M8 20H5.5C4.672 20 4 19.328 4 18.5V16"), Stroke: true},
			{ID: "lines", Path: kPath("M8 10H16M8 14H13.2"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if tMs < 0 {
				return p
			}
			switch id {
			case "corners":
				s := float32(kubaiKeysValue(tMs, 360, 1, 1.10, 0.98))
				p.SX, p.SY = s, s
				p.OX, p.OY = 12, 12
			case "lines":
				p.Trim = kubaiDrawTrim(tMs, 40, 0)
			}
			return p
		},
	},
	iconCrop: {
		Duration: (340 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "area", Path: kRoundedRect(7, 7, 10, 10, 1), FillTint: true},
			{ID: "l1", Path: kPath("M7 3V15.2C7 16.194 7.806 17 8.8 17H21"), Stroke: true},
			{ID: "l2", Path: kPath("M3 7H15.2C16.194 7 17 7.806 17 8.8V21"), Stroke: true},
		},
		Pose: func(id string, tMs float64) kubaiPose {
			p := defaultKubaiPose()
			if id == "area" && tMs >= 0 {
				s := float32(kubaiKeysValue(tMs, 340, 1, 0.90, 1.04))
				p.SX, p.SY = s, s
				p.OX, p.OY = 12, 12
			}
			return p
		},
	},
	iconRotate: {
		Duration: (380 + 720) / 1000.0,
		Layers: []kubaiLayer{
			{ID: "head", Path: kPath("M20 4V9H15"), Stroke: true},
			{ID: "arc", Path: kPath("M19.5 13A7.5 7.5 0 1 1 17.3 6.7L20 9"), Stroke: true},
		},
		Pose: func(_ string, tMs float64) kubaiPose {
			return kubaiRotatePose(tMs, 90, 0.04, 12, 12)
		},
	},
}

func getKubaiPlayState(key string) *kubaiPlayState {
	kubaiAnimsMu.Lock()
	defer kubaiAnimsMu.Unlock()
	st, ok := kubaiAnims[key]
	if !ok {
		st = &kubaiPlayState{}
		kubaiAnims[key] = st
	}
	return st
}

// renderKubaiIcon 以默认静态或自身悬停状态渲染 Kubai 双色图标。
func renderKubaiIcon(c *ui.Context, ic *ui.SVG, size float32, fg ui.Color) ui.Element {
	return ui.Image(c, ic).Size(size, size).TextColor(fg)
}

// renderKubaiIconHover 渲染绑定父控件悬停状态的 Kubai 原生弹簧矢量动态图标。
func renderKubaiIconHover(c *ui.Context, animKey string, ic *ui.SVG, size float32, fg ui.Color, hovered bool) ui.Element {
	spec := kubaiSpecs[ic]
	if spec == nil {
		return ui.Image(c, ic).Size(size, size).TextColor(fg)
	}

	st := getKubaiPlayState(animKey)
	kubaiAnimsMu.Lock()
	if hovered && !st.wasHovered {
		st.startAt = c.Now()
		st.playing = true
	}
	st.wasHovered = hovered
	kubaiAnimsMu.Unlock()

	return ui.Box(c.Key("kb-" + animKey)).Size(size, size).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
		tMs := -1.0
		kubaiAnimsMu.Lock()
		if st.playing {
			elapsed := p.Now().Sub(st.startAt).Seconds() * 1000.0
			if elapsed < spec.Duration*1000.0 {
				tMs = elapsed
				p.AnimationFrame()
			} else {
				st.playing = false
			}
		}
		kubaiAnimsMu.Unlock()

		p.Transform(ui.Translation(r.X, r.Y), 0, 0, func() {
			p.Transform(ui.Scaling(r.W/24, r.H/24), 0, 0, func() {
				for _, layer := range spec.Layers {
					path := layer.Path
					if layer.Build != nil {
						path = layer.Build(tMs)
					}
					if path == nil {
						continue
					}

					pose := defaultKubaiPose()
					if spec.Pose != nil {
						pose = spec.Pose(layer.ID, tMs)
					}

					col := fg.Alpha(pose.Alpha)
					drawPath := func() {
						if layer.FillTint {
							p.FillPath(path, col.Alpha(pose.Alpha*0.18))
						}
						if layer.FillSolid {
							p.FillPath(path, col)
						}
						if layer.Stroke && pose.Trim > 0.001 {
							sp := path
							if pose.Trim < 0.999 {
								sp = path.Trim(0, pose.Trim).Cap(ui.RoundCap).Join(ui.RoundJoin)
							}
							p.StrokePath(sp, 1.85, col)
						}
					}

					hasXform := pose.DX != 0 || pose.DY != 0 || pose.RotDeg != 0 || pose.SX != 1 || pose.SY != 1
					if !hasXform {
						drawPath()
						continue
					}
					tr := ui.Scaling(pose.SX, pose.SY).
						Then(ui.Rotation(pose.RotDeg)).
						Then(ui.Translation(pose.DX, pose.DY))
					p.Transform(tr, pose.OX, pose.OY, drawPath)
				}
			})
		})
	})
}
