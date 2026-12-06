package theme

import "github.com/egoist/mygo/ui"

// ID 标识 Zest 支持的 5 套原生桌面色彩风格。
type ID string

const (
	Paper     ID = "paper"     // 冰川白（默认）
	Graphite  ID = "graphite"  // 石板暗
	Citrus    ID = "citrus"    // 青柠暗
	Nordic    ID = "nordic"    // 暮雾蓝
	Silver    ID = "silver"    // 银砂浅
	Alabaster ID = "alabaster" // 兼容旧版配置 ID（自动映射至 Silver）
)

// AtmosphereID 标识窗口内置液态玻璃光晕氛围。
type AtmosphereID string

const (
	AtmoAuto   AtmosphereID = "auto"   // 跟随桌面
	AtmoOcean  AtmosphereID = "ocean"  // 暮海蓝（默认）
	AtmoAurora AtmosphereID = "aurora" // 极夜光影
	AtmoMist   AtmosphereID = "mist"   // 晨雾浅白
)

// Atmosphere 描述单套液态玻璃光晕氛围的预览渐变与窗内折射叠加色。
type Atmosphere struct {
	ID      AtmosphereID
	Name    string
	Desc    string
	SwatchA ui.Color
	SwatchB ui.Color
	WashA   ui.Color
	WashB   ui.Color
}

// Atmospheres 返回全部内置玻璃氛围选项。
var Atmospheres = []Atmosphere{
	{
		ID:      AtmoAuto,
		Name:    "跟随桌面",
		Desc:    "纯透毛玻璃",
		SwatchA: ui.RGBA(148, 163, 184, 0.28),
		SwatchB: ui.RGBA(226, 232, 240, 0.42),
		WashA:   ui.Transparent,
		WashB:   ui.Transparent,
	},
	{
		ID:      AtmoOcean,
		Name:    "暮海蓝",
		Desc:    "深海湛蓝光晕",
		SwatchA: ui.Hex("#38BDF8"),
		SwatchB: ui.Hex("#4F46E5"),
		WashA:   ui.RGBA(56, 189, 248, 0.12),
		WashB:   ui.RGBA(99, 102, 241, 0.10),
	},
	{
		ID:      AtmoAurora,
		Name:    "极夜光影",
		Desc:    "极光翡翠微晕",
		SwatchA: ui.Hex("#10B981"),
		SwatchB: ui.Hex("#9333EA"),
		WashA:   ui.RGBA(16, 185, 129, 0.12),
		WashB:   ui.RGBA(168, 85, 247, 0.11),
	},
	{
		ID:      AtmoMist,
		Name:    "晨雾浅白",
		Desc:    "冷调云雾柔光",
		SwatchA: ui.Hex("#93C5FD"),
		SwatchB: ui.Hex("#C4B5FD"),
		WashA:   ui.RGBA(147, 197, 253, 0.16),
		WashB:   ui.RGBA(196, 181, 253, 0.13),
	},
}

// AtmosphereByID 根据 ID 返回对应玻璃氛围，未知值回退至暮海蓝。
func AtmosphereByID(id AtmosphereID) Atmosphere {
	for _, a := range Atmospheres {
		if a.ID == id {
			return a
		}
	}
	return Atmospheres[1]
}

// Tokens 保存单个配色方案的完整界面色值。
type Tokens struct {
	ID            ID
	Name          string
	EnglishName   string
	IsDark        bool
	SwatchBg      ui.Color
	SwatchAccent  ui.Color
	WindowBg      ui.Color
	SidebarBg     ui.Color
	SurfaceBg     ui.Color
	PanelBg       ui.Color
	HoverBg       ui.Color
	PillActive    ui.Color
	Border        ui.Color
	BorderStrong  ui.Color
	Text          ui.Color
	TextSecondary ui.Color
	TextMuted     ui.Color
	Accent        ui.Color
	AccentFg      ui.Color
	AccentSoft    ui.Color
	AccentBorder  ui.Color
	Danger        ui.Color
	DangerSoft    ui.Color
	Warn          ui.Color
	Success       ui.Color

	GlassWash ui.Color
	GlassCard ui.Color
	GlassRim  ui.Color
	AmbientA  ui.Color
	AmbientB  ui.Color
}

// All 按展示顺序返回全部 5 套配色主题（冰川白排第一）。
var All = []Tokens{
	{
		ID:            Paper,
		Name:          "冰川白",
		EnglishName:   "Glacier",
		IsDark:        false,
		SwatchBg:      ui.Hex("#F4F7FB"),
		SwatchAccent:  ui.Hex("#0071E3"),
		WindowBg:      ui.Hex("#F5F7FA"),
		SidebarBg:     ui.RGBA(255, 255, 255, 0.70),
		SurfaceBg:     ui.RGBA(15, 23, 42, 0.045),
		PanelBg:       ui.RGBA(248, 250, 253, 0.88),
		HoverBg:       ui.RGBA(15, 23, 42, 0.08),
		PillActive:    ui.RGBA(0, 113, 227, 0.12),
		Border:        ui.RGBA(15, 23, 42, 0.10),
		BorderStrong:  ui.RGBA(15, 23, 42, 0.17),
		Text:          ui.Hex("#111827"),
		TextSecondary: ui.Hex("#4B5563"),
		TextMuted:     ui.Hex("#6B7280"),
		Accent:        ui.Hex("#0071E3"),
		AccentFg:      ui.Hex("#FFFFFF"),
		AccentSoft:    ui.RGBA(0, 113, 227, 0.14),
		AccentBorder:  ui.RGBA(0, 113, 227, 0.36),
		Danger:        ui.Hex("#DC2626"),
		DangerSoft:    ui.RGBA(220, 38, 38, 0.10),
		Warn:          ui.Hex("#D97706"),
		Success:       ui.Hex("#16A34A"),
		GlassWash:     ui.RGBA(248, 250, 253, 0.76),
		GlassCard:     ui.RGBA(15, 23, 42, 0.04),
		GlassRim:      ui.RGBA(255, 255, 255, 0.90),
		AmbientA:      ui.RGBA(147, 197, 253, 0.16),
		AmbientB:      ui.RGBA(196, 181, 253, 0.12),
	},
	{
		ID:            Graphite,
		Name:          "石板暗",
		EnglishName:   "Obsidian",
		IsDark:        true,
		SwatchBg:      ui.Hex("#1C1C20"),
		SwatchAccent:  ui.Hex("#0A84FF"),
		WindowBg:      ui.Hex("#161618"),
		SidebarBg:     ui.RGBA(38, 38, 44, 0.58),
		SurfaceBg:     ui.RGBA(255, 255, 255, 0.055),
		PanelBg:       ui.RGBA(26, 26, 30, 0.88),
		HoverBg:       ui.RGBA(255, 255, 255, 0.10),
		PillActive:    ui.RGBA(255, 255, 255, 0.14),
		Border:        ui.RGBA(255, 255, 255, 0.11),
		BorderStrong:  ui.RGBA(255, 255, 255, 0.18),
		Text:          ui.Hex("#F5F5F7"),
		TextSecondary: ui.Hex("#A1A1AA"),
		TextMuted:     ui.Hex("#71717A"),
		Accent:        ui.Hex("#0A84FF"),
		AccentFg:      ui.Hex("#FFFFFF"),
		AccentSoft:    ui.RGBA(10, 132, 255, 0.20),
		AccentBorder:  ui.RGBA(10, 132, 255, 0.44),
		Danger:        ui.Hex("#FF453A"),
		DangerSoft:    ui.RGBA(255, 69, 58, 0.14),
		Warn:          ui.Hex("#FFB340"),
		Success:       ui.Hex("#30D158"),
		GlassWash:     ui.RGBA(22, 22, 26, 0.66),
		GlassCard:     ui.RGBA(255, 255, 255, 0.055),
		GlassRim:      ui.RGBA(255, 255, 255, 0.22),
		AmbientA:      ui.RGBA(10, 132, 255, 0.14),
		AmbientB:      ui.RGBA(94, 92, 230, 0.10),
	},
	{
		ID:            Citrus,
		Name:          "青柠暗",
		EnglishName:   "Zest",
		IsDark:        true,
		SwatchBg:      ui.Hex("#191C18"),
		SwatchAccent:  ui.Hex("#9ED42A"),
		WindowBg:      ui.Hex("#171917"),
		SidebarBg:     ui.RGBA(34, 38, 32, 0.60),
		SurfaceBg:     ui.RGBA(255, 255, 255, 0.055),
		PanelBg:       ui.RGBA(26, 29, 25, 0.90),
		HoverBg:       ui.RGBA(255, 255, 255, 0.095),
		PillActive:    ui.RGBA(158, 212, 42, 0.20),
		Border:        ui.RGBA(225, 240, 210, 0.11),
		BorderStrong:  ui.RGBA(225, 240, 210, 0.18),
		Text:          ui.Hex("#EFF2EC"),
		TextSecondary: ui.Hex("#A3ABA0"),
		TextMuted:     ui.Hex("#71786E"),
		Accent:        ui.Hex("#9ED42A"),
		AccentFg:      ui.Hex("#12160E"),
		AccentSoft:    ui.RGBA(158, 212, 42, 0.18),
		AccentBorder:  ui.RGBA(158, 212, 42, 0.42),
		Danger:        ui.Hex("#E5534B"),
		DangerSoft:    ui.RGBA(229, 83, 75, 0.14),
		Warn:          ui.Hex("#D99B26"),
		Success:       ui.Hex("#9ED42A"),
		GlassWash:     ui.RGBA(22, 25, 21, 0.68),
		GlassCard:     ui.RGBA(255, 255, 255, 0.055),
		GlassRim:      ui.RGBA(225, 245, 200, 0.22),
		AmbientA:      ui.RGBA(158, 212, 42, 0.14),
		AmbientB:      ui.RGBA(52, 211, 153, 0.09),
	},
	{
		ID:            Nordic,
		Name:          "暮雾蓝",
		EnglishName:   "Nordic",
		IsDark:        true,
		SwatchBg:      ui.Hex("#161E29"),
		SwatchAccent:  ui.Hex("#6BA1FF"),
		WindowBg:      ui.Hex("#151B24"),
		SidebarBg:     ui.RGBA(30, 41, 58, 0.58),
		SurfaceBg:     ui.RGBA(200, 222, 255, 0.06),
		PanelBg:       ui.RGBA(23, 31, 44, 0.90),
		HoverBg:       ui.RGBA(200, 222, 255, 0.105),
		PillActive:    ui.RGBA(107, 161, 255, 0.20),
		Border:        ui.RGBA(190, 215, 255, 0.12),
		BorderStrong:  ui.RGBA(190, 215, 255, 0.18),
		Text:          ui.Hex("#E8EFF8"),
		TextSecondary: ui.Hex("#94A3B8"),
		TextMuted:     ui.Hex("#64748B"),
		Accent:        ui.Hex("#6BA1FF"),
		AccentFg:      ui.Hex("#0C1320"),
		AccentSoft:    ui.RGBA(107, 161, 242, 0.20),
		AccentBorder:  ui.RGBA(107, 161, 242, 0.42),
		Danger:        ui.Hex("#EF6461"),
		DangerSoft:    ui.RGBA(239, 100, 97, 0.15),
		Warn:          ui.Hex("#E3A84F"),
		Success:       ui.Hex("#4ADE80"),
		GlassWash:     ui.RGBA(20, 27, 38, 0.66),
		GlassCard:     ui.RGBA(200, 222, 255, 0.06),
		GlassRim:      ui.RGBA(210, 230, 255, 0.24),
		AmbientA:      ui.RGBA(107, 161, 255, 0.15),
		AmbientB:      ui.RGBA(56, 189, 248, 0.10),
	},
	{
		ID:            Silver,
		Name:          "银砂浅",
		EnglishName:   "Silver",
		IsDark:        false,
		SwatchBg:      ui.Hex("#ECECEE"),
		SwatchAccent:  ui.Hex("#2C2C30"),
		WindowBg:      ui.Hex("#ECECEE"),
		SidebarBg:     ui.RGBA(250, 250, 252, 0.72),
		SurfaceBg:     ui.RGBA(24, 24, 27, 0.05),
		PanelBg:       ui.RGBA(240, 240, 244, 0.90),
		HoverBg:       ui.RGBA(24, 24, 27, 0.085),
		PillActive:    ui.RGBA(44, 44, 48, 0.11),
		Border:        ui.RGBA(24, 24, 27, 0.10),
		BorderStrong:  ui.RGBA(24, 24, 27, 0.17),
		Text:          ui.Hex("#18181B"),
		TextSecondary: ui.Hex("#52525B"),
		TextMuted:     ui.Hex("#71717A"),
		Accent:        ui.Hex("#2C2C30"),
		AccentFg:      ui.Hex("#FFFFFF"),
		AccentSoft:    ui.RGBA(44, 44, 48, 0.12),
		AccentBorder:  ui.RGBA(44, 44, 48, 0.34),
		Danger:        ui.Hex("#DC2626"),
		DangerSoft:    ui.RGBA(220, 38, 38, 0.10),
		Warn:          ui.Hex("#D97706"),
		Success:       ui.Hex("#16A34A"),
		GlassWash:     ui.RGBA(236, 236, 240, 0.78),
		GlassCard:     ui.RGBA(24, 24, 27, 0.045),
		GlassRim:      ui.RGBA(255, 255, 255, 0.88),
		AmbientA:      ui.RGBA(148, 163, 184, 0.14),
		AmbientB:      ui.RGBA(203, 213, 225, 0.10),
	},
}

// UITheme 将 Zest 配色令牌映射为 mygo/ui 原生控件主题，确保开关、滑块与输入框融于液态玻璃。
func (t Tokens) UITheme() *ui.Theme {
	ut := ui.LightTheme()
	if t.IsDark {
		ut = ui.DarkTheme()
	}
	ut.Background = t.WindowBg
	ut.Surface = t.GlassCard
	ut.SurfaceHover = t.HoverBg
	ut.SurfacePressed = t.BorderStrong
	ut.Border = t.Border
	ut.Text = t.Text
	ut.TextMuted = t.TextSecondary
	ut.Accent = t.Accent
	ut.AccentHover = t.Accent
	ut.AccentPressed = t.AccentBorder
	ut.AccentText = t.AccentFg
	ut.Danger = t.Danger
	ut.Warning = t.Warn
	ut.Success = t.Success
	ut.Selection = t.AccentSoft
	ut.Focus = t.AccentBorder
	ut.Radius = 10
	return ut
}

// ByID 根据主题 ID 返回对应令牌，未知 ID 回退到冰川白（Paper）。
func ByID(id ID) Tokens {
	if id == Alabaster {
		id = Silver
	}
	for _, t := range All {
		if t.ID == id {
			return t
		}
	}
	return All[0]
}
