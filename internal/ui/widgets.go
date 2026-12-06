package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/theme"
)

// iconButton 渲染一个轻量的方形图标按钮，统一处理悬停、按下与禁用态视觉反馈。
func iconButton(c *ui.Context, pal *theme.Palette, icon icons.Name, label string, size float32, disabled bool) bool {
	btn := ui.ButtonBase(c).
		Width(size).
		Height(size).
		Radius(6).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Label(label).
		Tooltip(label).
		Disabled(disabled)

	if !disabled {
		btn.Cursor(ui.CursorPointer)
		if btn.Pressed() {
			btn.Background(pal.SurfaceActive)
		} else if btn.Hovered() {
			btn.Background(pal.SurfaceHover)
		}
	}

	fg := pal.TextSecondary
	if disabled {
		fg = pal.TextMuted
		btn.Opacity(0.42)
	}

	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(14).TextColor(fg)
	})
	return !disabled && btn.Clicked()
}

// segmentedIconButton 渲染分段切换控件中的单个图标项（如列表/网格切换）。
func segmentedIconButton(c *ui.Context, pal *theme.Palette, icon icons.Name, label string, active bool) bool {
	btn := ui.ButtonBase(c).
		Width(28).
		Height(24).
		Radius(5).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Cursor(ui.CursorPointer).
		Label(label).
		Tooltip(label)

	fg := pal.TextMuted
	if active {
		btn.Background(pal.CanvasBg)
		fg = pal.TextPrimary
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
		fg = pal.TextSecondary
	}

	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(fg)
	})
	return btn.Clicked()
}

// verticalDivider 渲染工具栏中的 1px 竖向细分割线。
func verticalDivider(c *ui.Context, pal *theme.Palette, height float32) {
	ui.Box(c).
		Width(1).
		Height(height).
		Background(pal.Border).
		Shrink(0)
}
