package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

const (
	sidebarWidth  float32 = 216
	headerHeight  float32 = 42
	toolbarHeight float32 = 44
	// 左侧底栏（废纸篓 + 设置）与右侧状态栏共用统一高度，确保底部操作项与状态栏文字保持同一水平基线。
	statusHeight float32 = 36
)

// renderSidebar 渲染方案 A 的左侧通栏边栏：
// 顶部保留干净的 macOS 交通灯避让与拖拽区，中部为个人收藏与位置/设备，底部为废纸篓与设置入口。
func (v *AppView) renderSidebar(c *ui.Context, pal *theme.Palette, bar ui.TitleBar) {
	lang := v.state.Lang
	topH := max(bar.Height, headerHeight)

	ui.Column(c).
		Width(sidebarWidth).
		Shrink(0).
		Background(pal.SidebarBg).
		BorderWidth(0, 1, 0, 0).
		BorderColor(pal.Border).
		Children(func() {
			// 顶部纯拖拽区：避开 macOS 左侧红黄绿交通灯，不堆叠多余文字
			ui.Row(c).
				Height(topH).
				DragWindow().
				Shrink(0)

			// 中部可滚动导航分组
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(6, 10, 10, 10).Gap(14).Children(func() {
					v.renderSidebarSection(c, pal, i18n.T(lang, i18n.Favorites), v.state.Favorites)
					v.renderSidebarSection(c, pal, i18n.T(lang, i18n.Locations), v.state.Locations)
				})
			})

			// 底部辅助栏：与右侧状态栏保持相同 36px 高度以对齐基线，不绘制顶部分割线以保持左侧通栏一体感
			ui.Row(c).
				Height(statusHeight).
				Padding(0, 8).
				Gap(4).
				AlignItems(ui.Center).
				Shrink(0).
				Children(func() {
					trashActive := v.state.SidebarSelected == "trash"
					trashBtn := ui.ButtonBase(c.Key("sidebar-trash")).
						Grow(1).
						Height(26).
						Padding(0, 8).
						Gap(8).
						Radius(6).
						AlignItems(ui.Center).
						Justify(ui.Start).
						Cursor(ui.CursorPointer).
						Label(i18n.T(lang, i18n.Trash))
					trashIconColor := pal.TextMuted
					trashTextColor := pal.TextSecondary
					if trashActive {
						trashBtn.Background(pal.AccentSoft)
						trashIconColor = pal.Accent
						trashTextColor = pal.TextPrimary
					} else if trashBtn.Pressed() {
						trashBtn.Background(pal.SurfaceActive)
					} else if trashBtn.Hovered() {
						trashBtn.Background(pal.SurfaceHover)
						trashTextColor = pal.TextPrimary
					}
					trashBtn.Children(func() {
						ui.Icon(c, icons.Get(icons.Trash)).FontSize(14).TextColor(trashIconColor)
						t := ui.Text(c, i18n.T(lang, i18n.Trash)).
							FontSize(12).
							TextColor(trashTextColor).
							SingleLine()
						if trashActive {
							t.FontWeight(500)
						}
					})
					if trashBtn.Clicked() {
						if trashBtn.ClickModifiers()&ui.Cmd != 0 {
							v.state.OpenTrashInNewTab()
						} else {
							v.state.OpenTrash()
						}
					}
					bindSidebarNewTabGesture(trashBtn, v.state.OpenTrashInNewTab)

					if iconButton(c.Key("open-settings"), pal, icons.Settings, i18n.T(lang, i18n.Settings), 26, false) {
						v.state.ToggleSettings()
					}
				})
		})
}

// bindSidebarNewTabGesture 为非左键入口补充「在新标签页打开」手势：
// 中键（Button==2）按下即触发，无需等待抬起；返回 false 保证不吞事件，
// 从而保留按钮按下态高亮，以及可弹出卷已有的右键菜单。
//
// 注意：MyGo 未提供 MiddleClicked 查询，中键只能经 HandleInput 按原始
// 指针事件识别；macOS 的 otherMouseDown 不区分具体附加键，鼠标侧键
// 也会被归入 Button==2。Cmd/Ctrl+左键由调用方通过 Clicked() 与
// ClickModifiers() 判定（macOS 为 Cmd，Windows/Linux 为 Ctrl）。
func bindSidebarNewTabGesture(el ui.Element, open func()) {
	el.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && ev.Button == 2 {
			open()
		}
		return false
	})
}

func (v *AppView) renderSidebarSection(c *ui.Context, pal *theme.Palette, title string, entries []core.SidebarEntry) {
	lang := v.state.Lang
	ui.Column(c).Gap(2).Children(func() {
		ui.Row(c).Padding(2, 10, 4, 10).Children(func() {
			ui.Text(c, title).
				FontSize(11).
				Bold().
				TextColor(pal.TextMuted).
				SingleLine()
		})

		for _, entry := range entries {
			entry := entry
			active := v.state.SidebarSelected == entry.ID

			if !entry.Ejectable {
				item := ui.ButtonBase(c.Key(entry.ID)).
					Height(30).
					Padding(0, 10).
					Gap(8).
					Radius(7).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer).
					Label(entry.Label(lang))

				iconColor := pal.TextMuted
				textColor := pal.TextSecondary
				if active {
					item.Background(pal.AccentSoft)
					iconColor = pal.Accent
					textColor = pal.TextPrimary
				} else if item.Pressed() {
					item.Background(pal.SurfaceActive)
				} else if item.Hovered() {
					item.Background(pal.SurfaceHover)
					textColor = pal.TextPrimary
				}

				item.Children(func() {
					ui.Icon(c, icons.Get(entry.Icon)).FontSize(14).TextColor(iconColor).Shrink(0)
					t := ui.Text(c, entry.Label(lang)).
						FontSize(13).
						TextColor(textColor).
						SingleLine().
						Grow(1).
						MinWidth(0)
					if active {
						t.FontWeight(500)
					}
				})

				if item.Clicked() {
					if item.ClickModifiers()&ui.Cmd != 0 {
						v.state.OpenSidebarInNewTab(entry)
					} else {
						v.state.SelectSidebar(entry)
					}
				}
				bindSidebarNewTabGesture(item, func() {
					v.state.OpenSidebarInNewTab(entry)
				})
				continue
			}

			// 可弹出卷（如 macOS DMG 镜像/外置磁盘）：导航区与右侧常显 ⏏ 弹出按钮并列拆分，避免点击弹出时误触发进入该卷。
			row := ui.Row(c.Key(entry.ID)).
				Height(30).
				Padding(0, 4, 0, 0).
				Gap(2).
				Radius(7).
				AlignItems(ui.Center).
				ContextMenu(func(m *ui.Menu) {
					if m.Item(i18n.T(lang, i18n.EjectVolume)).Chosen() {
						v.state.EjectVolume(entry.Path)
					}
				})

			iconColor := pal.TextMuted
			textColor := pal.TextSecondary
			if active {
				row.Background(pal.AccentSoft)
				iconColor = pal.Accent
				textColor = pal.TextPrimary
			} else if row.Hovered() {
				row.Background(pal.SurfaceHover)
				textColor = pal.TextPrimary
			}

			row.Children(func() {
				navBtn := ui.ButtonBase(c.Key(entry.ID+"-nav")).
					Grow(1).
					MinWidth(0).
					Height(30).
					Padding(0, 4, 0, 10).
					Gap(8).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer).
					Label(entry.Label(lang))
				if !active && navBtn.Pressed() {
					row.Background(pal.SurfaceActive)
				}
				navBtn.Children(func() {
					ui.Icon(c, icons.Get(entry.Icon)).FontSize(14).TextColor(iconColor).Shrink(0)
					t := ui.Text(c, entry.Label(lang)).
						FontSize(13).
						TextColor(textColor).
						SingleLine().
						Grow(1).
						MinWidth(0)
					if active {
						t.FontWeight(500)
					}
				})
				if navBtn.Clicked() {
					if navBtn.ClickModifiers()&ui.Cmd != 0 {
						v.state.OpenSidebarInNewTab(entry)
					} else {
						v.state.SelectSidebar(entry)
					}
				}
				bindSidebarNewTabGesture(navBtn, func() {
					v.state.OpenSidebarInNewTab(entry)
				})

				ejectLabel := i18n.T(lang, i18n.EjectVolume) + " " + entry.Label(lang)
				ejectBtn := ui.ButtonBase(c.Key(entry.ID + "-eject")).
					Width(22).
					Height(22).
					Radius(5).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Cursor(ui.CursorPointer).
					Label(ejectLabel).
					Tooltip(i18n.T(lang, i18n.EjectVolume))
				ejectColor := pal.TextMuted
				if ejectBtn.Pressed() {
					ejectBtn.Background(pal.SurfaceActive)
					ejectColor = pal.TextPrimary
				} else if ejectBtn.Hovered() {
					ejectBtn.Background(pal.SurfaceActive)
					ejectColor = pal.TextPrimary
				}
				ejectBtn.Children(func() {
					ui.Icon(c, icons.Get(icons.Eject)).FontSize(12).TextColor(ejectColor)
				})
				if ejectBtn.Clicked() {
					v.state.EjectVolume(entry.Path)
				}
			})
		}
	})
}
