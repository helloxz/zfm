package theme

import (
	"github.com/egoist/mygo/ui"
)

// Mode 表示应用的主题模式：跟随系统、亮色或暗色。
type Mode uint8

const (
	ModeSystem Mode = iota
	ModeLight
	ModeDark
)

// Palette 定义方案 A（原生极简）的语义化色板。
// 在初始化阶段预先构建为静态单例，避免在每帧渲染时重复分配 Theme 对象。
type Palette struct {
	Dark bool
	// UI 为注入 MyGo 上下文的基础主题配置，确保内置控件（输入框、滚动条、焦点环等）风格一致。
	UI *ui.Theme
	// WorkspaceUI 为文件列表与网格工作区专用静态主题（关闭悬停灰底，避免滚屏浏览文件时 hover 背景高频跳闪）。
	WorkspaceUI *ui.Theme
	// MiniPlayerUI 为音频迷你播放器内滑杆专用的紧凑主题：MyGo 滑杆的圆点与轨道尺寸
	// 全部由 Spacing 推导，4 → 3 让胶囊圆点由 20×16 缩到 15×12，在 84 宽的音量轨上不再过大。
	// Background 置为透明，保持迷你条自身的底色不被覆盖。
	MiniPlayerUI *ui.Theme

	// 方案 A 专属层级背景色
	ShellBg       ui.Color // 顶部 Tab 栏背景
	SidebarBg     ui.Color // 通栏左侧边栏背景
	CanvasBg      ui.Color // 主工作区内容背景
	SurfaceBg     ui.Color // 输入框、分段控件底色
	SurfaceHover  ui.Color // 悬停态底色
	SurfaceActive ui.Color // 按下/轻激活态底色

	// 分割线与边框
	Border       ui.Color
	BorderStrong ui.Color

	// 文本层级
	TextPrimary   ui.Color
	TextSecondary ui.Color
	TextMuted     ui.Color

	// 主题强调色与危险色
	Accent       ui.Color
	AccentHover  ui.Color
	AccentSoft   ui.Color
	AccentBorder ui.Color
	AccentText   ui.Color
	Danger       ui.Color
	DangerSoft   ui.Color

	// 文件分类语义色（用于图标着色与网格角标淡底）
	FolderColor       ui.Color
	PDFColor          ui.Color
	DocColor          ui.Color
	SpreadsheetColor  ui.Color
	PresentationColor ui.Color
	MarkdownColor     ui.Color
	TextColor         ui.Color
	CodeColor         ui.Color
	ConfigColor       ui.Color
	ImageColor        ui.Color
	VideoColor        ui.Color
	AudioColor        ui.Color
	ArchiveColor      ui.Color
	DiskImageColor    ui.Color
	ExecutableColor   ui.Color
}

// 预构建暗/亮两套只读色板单例，保证每帧 Resolve 零内存分配。
var (
	darkPalette  = buildDarkPalette()
	lightPalette = buildLightPalette()
)

// Resolve 根据用户选择的主题模式与当前系统是否暗色，返回对应的静态色板指针。
func Resolve(mode Mode, systemDark bool) *Palette {
	switch mode {
	case ModeLight:
		return lightPalette
	case ModeDark:
		return darkPalette
	default:
		if systemDark {
			return darkPalette
		}
		return lightPalette
	}
}

// NextMode 在“跟随系统 -> 暗色 -> 亮色”之间循环切换。
func NextMode(cur Mode) Mode {
	switch cur {
	case ModeSystem:
		return ModeDark
	case ModeDark:
		return ModeLight
	default:
		return ModeSystem
	}
}

// ToggleDarkLight 直接在暗色与亮色之间切换（基于当前实际呈现状态）。
func ToggleDarkLight(curDark bool) Mode {
	if curDark {
		return ModeLight
	}
	return ModeDark
}

// BookmarkTagColors 是「个人收藏」可选的 7 种小圆点颜色，索引对应 core.BookmarkColor 的红…灰。
// 与访达标签一致使用固定色值、不随明暗主题切换；黄色略微压深，保证在亮色侧边栏上也能辨认。
var BookmarkTagColors = [...]ui.Color{
	ui.Hex("#FF3B30"), // 红
	ui.Hex("#FF9500"), // 橙
	ui.Hex("#E8B500"), // 黄
	ui.Hex("#34C759"), // 绿
	ui.Hex("#0A84FF"), // 蓝
	ui.Hex("#AF52DE"), // 紫
	ui.Hex("#8E8E93"), // 灰
}

func buildDarkPalette() *Palette {
	t := ui.DarkTheme()
	t.Background = ui.Hex("#1e1e22")
	t.Surface = ui.Hex("#26262c")
	t.SurfaceHover = ui.Hex("#2e2e36")
	t.SurfacePressed = ui.Hex("#363640")
	t.Border = ui.RGBA(255, 255, 255, 0.10)
	t.Text = ui.Hex("#f4f4f5")
	t.TextMuted = ui.Hex("#a1a1aa")
	t.Accent = ui.Hex("#3b82f6")
	t.AccentHover = ui.Hex("#60a5fa")
	t.AccentPressed = ui.Hex("#2563eb")
	t.AccentText = ui.Hex("#ffffff")
	t.Radius = 7
	t.Spacing = 4

	ws := *t
	ws.SurfaceHover = ui.Transparent

	mp := *t
	mp.Spacing = 3
	mp.Background = ui.Transparent

	return &Palette{
		Dark:              true,
		UI:                t,
		WorkspaceUI:       &ws,
		MiniPlayerUI:      &mp,
		ShellBg:           ui.Hex("#18181b"),
		SidebarBg:         ui.Hex("#141417"),
		CanvasBg:          ui.Hex("#1e1e22"),
		SurfaceBg:         ui.Hex("#26262c"),
		SurfaceHover:      ui.Hex("#2d2d35"),
		SurfaceActive:     ui.Hex("#35353f"),
		Border:            ui.RGBA(255, 255, 255, 0.09),
		BorderStrong:      ui.RGBA(255, 255, 255, 0.16),
		TextPrimary:       ui.Hex("#f4f4f5"),
		TextSecondary:     ui.Hex("#a1a1aa"),
		TextMuted:         ui.Hex("#71717a"),
		Accent:            ui.Hex("#3b82f6"),
		AccentHover:       ui.Hex("#60a5fa"),
		AccentSoft:        ui.RGBA(59, 130, 246, 0.18),
		AccentBorder:      ui.RGBA(59, 130, 246, 0.45),
		AccentText:        ui.Hex("#ffffff"),
		Danger:            ui.Hex("#f87171"),
		DangerSoft:        ui.RGBA(248, 113, 113, 0.15),
		FolderColor:       ui.Hex("#60a5fa"),
		PDFColor:          ui.Hex("#f87171"),
		DocColor:          ui.Hex("#818cf8"),
		SpreadsheetColor:  ui.Hex("#4ade80"),
		PresentationColor: ui.Hex("#fb923c"),
		MarkdownColor:     ui.Hex("#38bdf8"),
		TextColor:         ui.Hex("#a1a1aa"),
		CodeColor:         ui.Hex("#34d399"),
		ConfigColor:       ui.Hex("#facc15"),
		ImageColor:        ui.Hex("#c084fc"),
		VideoColor:        ui.Hex("#f472b6"),
		AudioColor:        ui.Hex("#22d3ee"),
		ArchiveColor:      ui.Hex("#d69e6b"),
		DiskImageColor:    ui.Hex("#94a3b8"),
		ExecutableColor:   ui.Hex("#2dd4bf"),
	}
}

func buildLightPalette() *Palette {
	t := ui.LightTheme()
	t.Background = ui.Hex("#ffffff")
	t.Surface = ui.Hex("#f4f4f6")
	t.SurfaceHover = ui.Hex("#eaecef")
	t.SurfacePressed = ui.Hex("#dfe2e7")
	t.Border = ui.RGBA(15, 23, 42, 0.09)
	t.Text = ui.Hex("#18181b")
	t.TextMuted = ui.Hex("#71717a")
	t.Accent = ui.Hex("#2563eb")
	t.AccentHover = ui.Hex("#1d4ed8")
	t.AccentPressed = ui.Hex("#1e40af")
	t.AccentText = ui.Hex("#ffffff")
	t.Radius = 7
	t.Spacing = 4

	ws := *t
	ws.SurfaceHover = ui.Transparent

	mp := *t
	mp.Spacing = 3
	mp.Background = ui.Transparent

	return &Palette{
		Dark:              false,
		UI:                t,
		WorkspaceUI:       &ws,
		MiniPlayerUI:      &mp,
		ShellBg:           ui.Hex("#ededf0"),
		SidebarBg:         ui.Hex("#f5f5f7"),
		CanvasBg:          ui.Hex("#ffffff"),
		SurfaceBg:         ui.Hex("#f4f4f6"),
		SurfaceHover:      ui.Hex("#eaecef"),
		SurfaceActive:     ui.Hex("#e2e5ea"),
		Border:            ui.RGBA(15, 23, 42, 0.09),
		BorderStrong:      ui.RGBA(15, 23, 42, 0.16),
		TextPrimary:       ui.Hex("#18181b"),
		TextSecondary:     ui.Hex("#52525b"),
		TextMuted:         ui.Hex("#71717a"),
		Accent:            ui.Hex("#2563eb"),
		AccentHover:       ui.Hex("#1d4ed8"),
		AccentSoft:        ui.RGBA(37, 99, 235, 0.11),
		AccentBorder:      ui.RGBA(37, 99, 235, 0.35),
		AccentText:        ui.Hex("#ffffff"),
		Danger:            ui.Hex("#dc2626"),
		DangerSoft:        ui.RGBA(220, 38, 38, 0.10),
		FolderColor:       ui.Hex("#3b82f6"),
		PDFColor:          ui.Hex("#dc2626"),
		DocColor:          ui.Hex("#4f46e5"),
		SpreadsheetColor:  ui.Hex("#16a34a"),
		PresentationColor: ui.Hex("#ea580c"),
		MarkdownColor:     ui.Hex("#0284c7"),
		TextColor:         ui.Hex("#64748b"),
		CodeColor:         ui.Hex("#059669"),
		ConfigColor:       ui.Hex("#ca8a04"),
		ImageColor:        ui.Hex("#9333ea"),
		VideoColor:        ui.Hex("#db2777"),
		AudioColor:        ui.Hex("#0891b2"),
		ArchiveColor:      ui.Hex("#9a5b13"),
		DiskImageColor:    ui.Hex("#475569"),
		ExecutableColor:   ui.Hex("#0d9488"),
	}
}
