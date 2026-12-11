package zfmui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

const (
	headerHeight  float32 = 42
	toolbarHeight float32 = 44
	// sidebarMinContentWidth 是拖动侧边栏时为主内容区保留的最小宽度，
	// 保证窗口最小宽度下文件列表/网格仍有足够空间。
	sidebarMinContentWidth float32 = 480
	// 侧边栏导航行采用 28px 行高 + 4px 间距：单行节奏仍是 32px，侧边栏总高度不变，
	// 但 hover/选中背景上下各多留 1px 呼吸，20 条收藏时不会显得挤在一起。
	sidebarRowHeight float32 = 28
	// sidebarVolumeRowHeight 是带容量信息的卷行高度：名称 +「可用 / 共」+ 2px 使用率细条。
	// 只有本地卷会变高，容量未知的网络卷仍保持 28px 单行节奏。
	sidebarVolumeRowHeight float32 = 48
	// sidebarIconSlot 是侧边栏导航行的固定图标槽宽度：卷行图标 18px、其余行 16px，
	// 槽位统一后各分组的文字起点严格对齐，行高变化不会让文字左右跳动。
	sidebarIconSlot   float32 = 18
	sidebarRowGap     float32 = 4
	sidebarMarkerSlot float32 = 12 // 分组箭头与收藏颜色圆点共用的右侧标记槽，保证两者中心线对齐
	// 左侧底栏（废纸篓 + 设置）与右侧状态栏共用统一高度，确保底部操作项与状态栏文字保持同一水平基线。
	statusHeight float32 = 36
)

// renderSidebar 渲染方案 A 的左侧通栏边栏：
// 顶部保留干净的 macOS 交通灯避让与拖拽区，中部为个人收藏与位置/设备，底部为废纸篓与设置入口。
// 宽度由外层 ui.Split 决定（可拖动），这里只负责填满第一栏；右侧 1px 分割线也由 Split 绘制。
func (v *AppView) renderSidebar(c *ui.Context, pal *theme.Palette, bar ui.TitleBar) {
	lang := v.state.Lang
	topH := max(bar.Height, headerHeight)

	ui.Column(c).
		Fill().
		Background(pal.SidebarBg).
		Children(func() {
			// 顶部纯拖拽区：避开 macOS 左侧红黄绿交通灯，不堆叠多余文字
			ui.Row(c).
				Height(topH).
				DragWindow().
				Shrink(0)

			// 中部可滚动导航分组：快速访问（系统探测）→ 个人收藏（用户自选）→ 位置与设备。
			// 拖拽收藏排序时，靠近上下边缘会按帧自动滚动，保证 20 条收藏也能一次拖到位。
			v.bookmarkDragActive = false
			scrollEl := ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&v.sidebarScroll)
			scrollEl.Children(func() {
				ui.Column(c).Padding(6, 10, 10, 10).Gap(14).Children(func() {
					v.renderSidebarSection(c, pal, i18n.T(lang, i18n.QuickAccess), "quick-access-header",
						v.state.QuickAccessCollapsed, v.state.QuickAccess,
						func() { v.state.SetQuickAccessCollapsed(!v.state.QuickAccessCollapsed) })
					v.renderBookmarksSection(c, pal)
					v.renderSidebarSection(c, pal, i18n.T(lang, i18n.Locations), "locations-header",
						v.state.LocationsCollapsed, v.state.Locations,
						func() { v.state.SetLocationsCollapsed(!v.state.LocationsCollapsed) })
				})
			})
			v.autoscrollDuringBookmarkDrag(c, scrollEl)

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
					bindMiddleClick(trashBtn, v.state.OpenTrashInNewTab)

					// 底部更多菜单：替代原设置齿轮，集中承载设置、检查更新与关于入口。
					// 使用 MyGo 自绘弹层并向上展开，避免贴近窗口底部时与状态栏/屏幕边缘冲突。
					menuBtn := ui.ButtonBase(c.Key("app-menu")).
						Width(26).
						Height(26).
						Radius(6).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Shrink(0).
						Cursor(ui.CursorPointer).
						Label(i18n.T(lang, i18n.More)).
						Tooltip(i18n.T(lang, i18n.More)).
						PopoverMenuButton(func(m *ui.Menu) {
							if m.Item(i18n.T(lang, i18n.Settings)).Chosen() {
								v.state.ToggleSettings()
							}
							// 操作日志：打开日志弹窗并直接定位到「操作」筛选。
							if m.Item(i18n.T(lang, i18n.LogsActionTitle)).Chosen() {
								v.openLogs(logsFilterOps)
							}
							// 开发版/未配置 updates 的构建没有更新回调，直接不展示避免出现点了没反应的菜单项
							if v.OnCheckUpdates != nil {
								if m.Item(i18n.T(lang, i18n.CheckForUpdates)).Chosen() {
									v.OnCheckUpdates()
								}
							}
							if m.Item(i18n.T(lang, i18n.About)).Chosen() {
								v.state.OpenAbout()
							}
						}, ui.PopoverMenuButtonOptions{
							At:   ui.AnchorTopEnd,
							Self: ui.AnchorBottomEnd,
							Panel: func(panel ui.Element) {
								panel.MinWidth(160).
									Background(pal.CanvasBg).
									Border(1, pal.Border).
									Radius(8)
							},
						})
					if menuBtn.Pressed() {
						menuBtn.Background(pal.SurfaceActive)
					} else if menuBtn.Hovered() {
						menuBtn.Background(pal.SurfaceHover)
					}
					menuBtn.Children(func() {
						ui.Icon(c, icons.Get(icons.Hamburger)).FontSize(14).TextColor(pal.TextSecondary)
					})
				})
		})
}

// renderSidebarGroupHeader 绘制可折叠分组的标题行：标题 + 右侧标记槽内的折叠箭头，
// 点击整行切换折叠状态。快速访问 / 个人收藏 / 位置与设备共用同一套视觉与点击面积，
// 箭头与收藏颜色圆点共用 sidebarMarkerSlot，保证右侧标记列严格对齐。
func renderSidebarGroupHeader(c *ui.Context, pal *theme.Palette, title, key string, collapsed bool) bool {
	header := ui.ButtonBase(c.Key(key)).
		Padding(2, 10, 4, 10).
		Radius(6).
		Gap(6).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Label(title)
	if header.Pressed() {
		header.Background(pal.SurfaceActive)
	} else if header.Hovered() {
		header.Background(pal.SurfaceHover)
	}
	chevron := icons.ChevronDown
	if collapsed {
		chevron = icons.ChevronRight
	}
	header.Children(func() {
		ui.Text(c, title).
			FontSize(11).
			Bold().
			TextColor(pal.TextMuted).
			SingleLine().
			Grow(1)
		ui.Row(c).
			Width(sidebarMarkerSlot).
			Height(sidebarMarkerSlot).
			Shrink(0).
			AlignItems(ui.Center).
			Justify(ui.Center).
			Children(func() {
				ui.Icon(c, icons.Get(chevron)).FontSize(11).TextColor(pal.TextMuted)
			})
	})
	return header.Clicked()
}

// renderSidebarSection 渲染系统生成的导航分组（快速访问 / 位置与设备）。
// 标题行是折叠开关，折叠后只保留标题，条目不参与渲染（也不占用滚动高度）。
func (v *AppView) renderSidebarSection(c *ui.Context, pal *theme.Palette, title, headerKey string, collapsed bool, entries []core.SidebarEntry, onToggle func()) {
	lang := v.state.Lang
	ui.Column(c).Gap(sidebarRowGap).Children(func() {
		if renderSidebarGroupHeader(c, pal, title, headerKey, collapsed) && onToggle != nil {
			onToggle()
		}
		if collapsed {
			return
		}

		for _, entry := range entries {
			entry := entry
			active := v.state.SidebarSelected == entry.ID
			capacityKnown := hasVolumeCapacity(entry)
			rowHeight := sidebarRowHeight
			if capacityKnown {
				rowHeight = sidebarVolumeRowHeight
			}

			if !entry.Ejectable {
				item := ui.ButtonBase(c.Key(entry.ID)).
					Height(rowHeight).
					Padding(0, 10).
					Gap(8).
					Radius(7).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer).
					Label(entry.Label(lang))

				iconColor := pal.TextMuted
				textColor := pal.TextSecondary
				capacityColor := pal.TextMuted
				if active {
					item.Background(pal.AccentSoft)
					iconColor = pal.Accent
					textColor = pal.TextPrimary
					capacityColor = pal.TextSecondary
				} else if item.Pressed() {
					item.Background(pal.SurfaceActive)
				} else if item.Hovered() {
					item.Background(pal.SurfaceHover)
					textColor = pal.TextPrimary
				}

				item.Children(func() {
					renderSidebarIcon(c, entry.Icon, sidebarIconSize(entry), iconColor)
					renderVolumeLabel(c, pal, entry, lang, textColor, capacityColor, active)
				})

				if item.Clicked() {
					if item.ClickModifiers()&ui.Cmd != 0 {
						v.state.OpenSidebarInNewTab(entry)
					} else {
						v.state.SelectSidebar(entry)
					}
				}
				bindMiddleClick(item, func() {
					v.state.OpenSidebarInNewTab(entry)
				})
				continue
			}

			// 可弹出卷（如 macOS DMG 镜像/外置磁盘）：导航区与右侧常显 ⏏ 弹出按钮并列拆分，避免点击弹出时误触发进入该卷。
			row := ui.Row(c.Key(entry.ID)).
				Height(rowHeight).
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
			capacityColor := pal.TextMuted
			if active {
				row.Background(pal.AccentSoft)
				iconColor = pal.Accent
				textColor = pal.TextPrimary
				capacityColor = pal.TextSecondary
			} else if row.Hovered() {
				row.Background(pal.SurfaceHover)
				textColor = pal.TextPrimary
			}

			row.Children(func() {
				navBtn := ui.ButtonBase(c.Key(entry.ID+"-nav")).
					Grow(1).
					MinWidth(0).
					Height(rowHeight).
					Padding(0, 4, 0, 10).
					Gap(8).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer).
					Label(entry.Label(lang))
				if !active && navBtn.Pressed() {
					row.Background(pal.SurfaceActive)
				}
				navBtn.Children(func() {
					renderSidebarIcon(c, entry.Icon, sidebarIconSize(entry), iconColor)
					renderVolumeLabel(c, pal, entry, lang, textColor, capacityColor, active)
				})
				if navBtn.Clicked() {
					if navBtn.ClickModifiers()&ui.Cmd != 0 {
						v.state.OpenSidebarInNewTab(entry)
					} else {
						v.state.SelectSidebar(entry)
					}
				}
				bindMiddleClick(navBtn, func() {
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

// renderVolumeLabel 绘制卷行的名称；容量已知时追加一行「可用 / 共」与 2px 使用率细条，
// 容量未知（网络卷、光驱、非本地文件系统）时退回原来的单行布局。
func renderVolumeLabel(c *ui.Context, pal *theme.Palette, entry core.SidebarEntry, lang i18n.Lang, nameColor, capacityColor ui.Color, active bool) {
	if !hasVolumeCapacity(entry) {
		t := ui.Text(c, entry.Label(lang)).
			FontSize(13).
			TextColor(nameColor).
			SingleLine().
			Grow(1).
			MinWidth(0)
		if active {
			t.FontWeight(500)
		}
		return
	}
	ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
		t := ui.Text(c, entry.Label(lang)).
			FontSize(13).
			TextColor(nameColor).
			SingleLine()
		if active {
			t.FontWeight(500)
		}
		ui.Text(c, volumeCapacityLine(entry, lang)).
			FontSize(11).
			TextColor(capacityColor).
			SingleLine()
		ui.Row(c).Height(2).FillWidth().Background(pal.BorderStrong).Shrink(0).Children(func() {
			ui.Box(c).WidthPercent(volumeUsedPercent(entry)).Height(2).Background(pal.Accent)
		})
	})
}

// renderSidebarIcon 在固定宽度图标槽内居中绘制导航图标：
// 槽位让卷行 18px 的磁盘图标与其余行 16px 的图标共用同一条文字起始线。
func renderSidebarIcon(c *ui.Context, name icons.Name, size float32, color ui.Color) {
	ui.Row(c).
		Width(sidebarIconSlot).
		Height(sidebarIconSlot).
		Shrink(0).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Children(func() {
			ui.Icon(c, icons.Get(name)).FontSize(size).TextColor(color)
		})
}

// sidebarIconSize 返回导航图标尺寸：卷行跟随两行内容放大到 18px，其余分组保持 16px。
func sidebarIconSize(entry core.SidebarEntry) float32 {
	if entry.Group == core.GroupLocations {
		return 18
	}
	return 16
}

// hasVolumeCapacity 判断卷是否带容量信息；未知容量的卷保持 28px 单行布局。
func hasVolumeCapacity(entry core.SidebarEntry) bool {
	return entry.TotalBytes > 0 && entry.FreeBytes <= entry.TotalBytes
}

// volumeCapacityLine 组合容量行文案：中文为「可用 128.4 GB / 共 512 GB」，
// 英文用「128.4 GB free of 512 GB」的紧凑写法，避免弹出按钮占用宽度后在最小侧栏宽度下被省略。
func volumeCapacityLine(entry core.SidebarEntry, lang i18n.Lang) string {
	return fmt.Sprintf(i18n.T(lang, i18n.SpaceLine),
		fsops.FormatCapacity(entry.FreeBytes), fsops.FormatCapacity(entry.TotalBytes))
}

// volumeUsedPercent 返回已用容量的百分比（0~100），用于容量行下方的使用率细条。
func volumeUsedPercent(entry core.SidebarEntry) float32 {
	if entry.TotalBytes == 0 || entry.FreeBytes >= entry.TotalBytes {
		return 0
	}
	pct := float32(float64(entry.TotalBytes-entry.FreeBytes) / float64(entry.TotalBytes) * 100)
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// bookmarkDragPayload 是收藏项拖拽排序的窗口内负载：只携带稳定 ID 与来源下标。
// 它与文件拖拽负载（fileDragPayload）类型不同，因此把文件拖到收藏行不会误触发「移动到该目录」，
// 一期刻意不支持用收藏行承接文件，避免高风险的方向误判。
type bookmarkDragPayload struct {
	ID    string
	Index int
}

// bookmarkMove 是暂存到下一帧开头的排序变更。
type bookmarkMove struct {
	from    int
	to      int
	pending bool
}

// renderBookmarksSection 渲染用户自选的「个人收藏」分组：
// 空分组整组隐藏（不占位、不显示 0）；组标题兼作折叠开关，折叠状态持久化到 settings.json。
func (v *AppView) renderBookmarksSection(c *ui.Context, pal *theme.Palette) {
	items := v.state.Bookmarks
	if len(items) == 0 {
		return
	}
	lang := v.state.Lang
	collapsed := v.state.BookmarksCollapsed

	ui.Column(c).Gap(sidebarRowGap).Children(func() {
		if renderSidebarGroupHeader(c, pal, i18n.T(lang, i18n.Favorites), "bookmarks-header", collapsed) {
			v.state.SetBookmarksCollapsed(!collapsed)
		}

		if collapsed {
			return
		}
		for i := range v.state.Bookmarks {
			v.renderBookmarkRow(c, pal, i)
		}
	})
}

// renderBookmarkRow 渲染单条收藏：文件夹图标 + 别名 + 名称右侧固定颜色圆点，
// 同时处理失效态、行内重命名、拖拽排序与右键菜单。
func (v *AppView) renderBookmarkRow(c *ui.Context, pal *theme.Palette, idx int) {
	if idx < 0 || idx >= len(v.state.Bookmarks) {
		return
	}
	bm := v.state.Bookmarks[idx]
	lang := v.state.Lang
	label := bm.DisplayLabel()
	description := bookmarkDescription(lang, bm)

	// 行内重命名态：不渲染按钮、拖拽与右键，避免输入框抢焦点时误触发导航。
	if v.bookmarkRenameID == bm.ID {
		row := ui.Row(c.Key(bm.ID+"-rename")).
			Height(sidebarRowHeight).
			Padding(0, 10).
			Gap(8).
			Radius(7).
			AlignItems(ui.Center)
		row.Children(func() {
			renderBookmarkFolderIcon(c, pal, false)
			v.renderBookmarkRenameInput(c, pal, bm)
			renderBookmarkDot(c, bm)
		})
		return
	}

	active := v.state.SidebarSelected == bm.ID
	row := ui.ButtonBase(c.Key(bm.ID)).
		Height(sidebarRowHeight).
		Padding(0, 10).
		Gap(8).
		Radius(7).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Label(label).
		Description(description).
		ContextMenu(func(m *ui.Menu) {
			v.buildBookmarkMenu(m, bm)
		})

	textColor := pal.TextSecondary
	if active {
		row.Background(pal.AccentSoft)
		textColor = pal.TextPrimary
	} else if row.Pressed() {
		row.Background(pal.SurfaceActive)
	} else if row.Hovered() {
		row.Background(pal.SurfaceHover)
		textColor = pal.TextPrimary
	}
	// 失效目录始终保持弱化文字，即使悬停或残留选中态也不恢复为主色，避免看起来仍可用。
	if bm.Missing {
		textColor = pal.TextMuted
	}

	// 拖拽排序：拖到某一行即占据该行的位置（先摘除再插入，语义直观且无需处理上下半区判定）。
	if payload, ok := ui.Drop[bookmarkDragPayload](row); ok {
		if payload.Index != idx {
			v.pendingBookmarkMove = bookmarkMove{from: payload.Index, to: idx, pending: true}
		}
	}
	if payload, ok := ui.DragOver[bookmarkDragPayload](row); ok && payload.Index != idx {
		row.Background(pal.AccentSoft)
		textColor = pal.TextPrimary
	}
	row.Drag(bookmarkDragPayload{ID: bm.ID, Index: idx})

	row.Children(func() {
		renderBookmarkFolderIcon(c, pal, active)
		t := ui.Text(c, label).
			FontSize(13).
			TextColor(textColor).
			SingleLine().
			Grow(1).
			MinWidth(0)
		if active {
			t.FontWeight(500)
		}
		renderBookmarkDot(c, bm)
	})

	// 右侧 tooltip：只显示完整路径，行内已可见的别名与颜色不再重复，也不遮挡正在浏览的收藏列表。
	v.renderBookmarkTip(c, pal, row, bm)

	if row.Clicked() {
		if row.ClickModifiers()&ui.Cmd != 0 {
			v.state.OpenBookmarkInNewTab(bm)
		} else {
			v.state.SelectBookmark(bm)
		}
	}
	if row.Dragging() {
		v.bookmarkDragActive = true
	}
	bindMiddleClick(row, func() {
		v.state.OpenBookmarkInNewTab(bm)
	})
}

// renderBookmarkFolderIcon 渲染收藏行左侧的文件夹图标：与快速访问 / 位置与设备共用同一图标列，
// 选中时跟随主题强调色，其余状态保持弱化，让颜色圆点成为唯一的彩色信息。
func renderBookmarkFolderIcon(c *ui.Context, pal *theme.Palette, active bool) {
	color := pal.TextMuted
	if active {
		color = pal.Accent
	}
	renderSidebarIcon(c, icons.Folder, 16, color)
}

// renderBookmarkDot 渲染名称右侧固定位置的 7px 颜色圆点：
// 固定在右端可以让所有收藏的圆点形成一条竖列，扫读颜色比夹在图标前更快，也不会挤占名称起点。
// 圆点放在与分组折叠箭头同宽的标记槽内居中，保证两列中心线严格对齐。
// 旧数据或未知颜色按默认灰显示；失效目录的圆点降低不透明度，避免看起来仍然可用。
func renderBookmarkDot(c *ui.Context, bm core.Bookmark) {
	color := bm.Color
	if color == core.BookmarkColorNone || int(color) > len(theme.BookmarkTagColors) {
		color = core.BookmarkColorGray
	}
	slot := ui.Row(c).
		Width(sidebarMarkerSlot).
		Height(sidebarMarkerSlot).
		Shrink(0).
		AlignItems(ui.Center).
		Justify(ui.Center)
	if bm.Missing {
		slot.Opacity(0.4)
	}
	slot.Children(func() {
		ui.Row(c).
			Width(7).
			Height(7).
			Radius(3.5).
			Background(theme.BookmarkTagColors[int(color)-1])
	})
}

// renderBookmarkRenameInput 渲染侧边栏行内别名输入框：回车提交、Esc 取消、失焦或点击外部提交。
func (v *AppView) renderBookmarkRenameInput(c *ui.Context, pal *theme.Palette, bm core.Bookmark) {
	lang := v.state.Lang
	ti := ui.TextInput(c.Key(bm.ID+"-rename-input"), &v.bookmarkRenameText).
		Bind(&v.bookmarkRenameHandle).
		Height(24).
		Padding(0, 6).
		Radius(5).
		Background(pal.CanvasBg).
		Border(1, pal.Accent).
		FontSize(12).
		Grow(1).
		MinWidth(0).
		Label(i18n.T(lang, i18n.MenuRename))

	if v.bookmarkRenameFocus {
		v.bookmarkRenameFocus = false
		v.bookmarkRenameHandle.SelectAll(c)
		return
	}
	if ti.Submitted() {
		v.commitBookmarkRename()
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		v.cancelBookmarkRename()
		return
	}
	if ti.PressedOutside() || ti.FocusLeft() {
		v.commitBookmarkRename()
	}
}

// startBookmarkRename 进入行内重命名，并把当前展示名预填为编辑起点。
func (v *AppView) startBookmarkRename(bm core.Bookmark) {
	v.bookmarkRenameID = bm.ID
	v.bookmarkRenameText = bm.DisplayLabel()
	v.bookmarkRenameFocus = true
}

func (v *AppView) commitBookmarkRename() {
	if v.bookmarkRenameID != "" {
		v.state.RenameBookmark(v.bookmarkRenameID, v.bookmarkRenameText)
	}
	v.cancelBookmarkRename()
}

func (v *AppView) cancelBookmarkRename() {
	v.bookmarkRenameID = ""
	v.bookmarkRenameText = ""
	v.bookmarkRenameFocus = false
}

// buildBookmarkMenu 构建收藏项右键菜单：新标签页打开 / 重命名 / 颜色 / 移除。
func (v *AppView) buildBookmarkMenu(m *ui.Menu, bm core.Bookmark) {
	lang := v.state.Lang
	if m.Item(i18n.T(lang, i18n.MenuOpenInNewTab)).Chosen() {
		v.state.OpenBookmarkInNewTab(bm)
	}
	if m.Item(i18n.T(lang, i18n.MenuRename)).Chosen() {
		v.startBookmarkRename(bm)
	}
	m.Submenu(i18n.T(lang, i18n.MenuBookmarkColor), func(sm *ui.Menu) {
		for _, color := range bookmarkColorChoices() {
			label := color.Label(lang)
			if color == core.BookmarkColorGray {
				// 灰色是默认态，菜单里显式标注，用户知道这里是“回到默认”而不是第七种彩色。
				label = i18n.T(lang, i18n.BookmarkColorGrayDefault)
			}
			item := sm.Item(label).Radio(bm.Color == color)
			if icon := bookmarkDotMenuIcon(color); icon != nil {
				item.Icon(icon)
			}
			if item.Chosen() {
				v.state.SetBookmarkColor(bm.ID, color)
			}
		}
	})
	m.Separator()
	if m.Item(i18n.T(lang, i18n.MenuRemoveBookmark)).Chosen() {
		v.state.RemoveBookmarkWithToast(bm.ID)
	}
}

// bookmarkColorChoices 返回颜色子菜单的固定顺序：彩色在前，默认灰放在最后作为“回到默认”。
// 「无颜色」不再提供：所有收藏统一带颜色标记，避免出现“有的有圆点、有的没有”的第三态。
func bookmarkColorChoices() []core.BookmarkColor {
	return []core.BookmarkColor{
		core.BookmarkColorRed,
		core.BookmarkColorOrange,
		core.BookmarkColorYellow,
		core.BookmarkColorGreen,
		core.BookmarkColorBlue,
		core.BookmarkColorPurple,
		core.BookmarkColorGray,
	}
}

// bookmarkDescription 是收藏行交给辅助技术的完整描述：别名、颜色名、完整路径与失效状态。
// 可视 tooltip 只显示路径，颜色信息通过这里保留，避免读屏用户只能看到名称。
func bookmarkDescription(lang i18n.Lang, bm core.Bookmark) string {
	parts := make([]string, 0, 4)
	parts = append(parts, bm.DisplayLabel(), bm.Color.Label(lang), bm.Path)
	if bm.Missing {
		parts = append(parts, i18n.T(lang, i18n.BookmarkMissing))
	}
	return strings.Join(parts, " · ")
}

// renderBookmarkTip 在收藏行右侧渲染轻量提示：
// 气泡锚定在行的右边缘并垂直居中，内容只有完整路径（失效时补一行状态说明），
// 使用与当前主题相反的底色，避免和侧边栏背景混在一起。鼠标可穿透气泡。
func (v *AppView) renderBookmarkTip(c *ui.Context, pal *theme.Palette, anchor ui.Element, bm core.Bookmark) {
	if bm.Path == "" {
		return
	}
	lang := v.state.Lang
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.AttachTo(anchor, ui.AnchorRight, ui.AnchorLeft).
			MarginStart(8).
			MaxWidth(320).
			Padding(6, 10).
			Radius(6).
			Background(pal.TextPrimary)
		tip.Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				if bm.Missing {
					ui.Text(c, i18n.T(lang, i18n.BookmarkMissing)).
						FontSize(11).
						TextColor(pal.SidebarBg).
						Opacity(0.65).
						SingleLine()
				}
				ui.Text(c, bm.Path).
					FontSize(12).
					TextColor(pal.SidebarBg).
					MaxLines(2)
			})
		})
	})
}

// autoscrollDuringBookmarkDrag 在拖拽收藏项时按指针位置自动滚动侧边栏：
// 上下各 36 DIP 为热区，每帧滚动 14 DIP，并持续请求下一帧，
// 让指针停在边缘不动时也能继续滚向屏幕外的目标位置（20 条收藏一次拖到位）。
func (v *AppView) autoscrollDuringBookmarkDrag(c *ui.Context, scrollEl ui.Element) {
	if !v.bookmarkDragActive {
		return
	}
	_, y, over := scrollEl.PointerPosition()
	if !over {
		return
	}
	const (
		edge = 36.0
		step = 14.0
	)
	h := scrollEl.Bounds().H
	if y < edge && v.sidebarScroll.Y > 0 {
		v.sidebarScroll.Y = max(0, v.sidebarScroll.Y-step)
		c.AnimationFrame()
		return
	}
	if y > h-edge && v.sidebarScroll.Y < v.sidebarScroll.MaxY {
		v.sidebarScroll.Y = min(v.sidebarScroll.MaxY, v.sidebarScroll.Y+step)
		c.AnimationFrame()
	}
}
