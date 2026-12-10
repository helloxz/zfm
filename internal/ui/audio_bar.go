package zfmui

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

const (
	audioBarWidth         float32 = 300
	audioBarExpandedWidth float32 = 320
	audioBarCollapsedH    float32 = 48
	audioBarMargin        float32 = 14
	audioBarPlaylistRowH  float32 = 28
	audioBarPlaylistRows  int     = 6
	// audioBarExpandedChrome 是展开态固定控制区高度（标题、进度、传输控制、分隔线）。
	// 进度行随 MiniPlayerUI 的紧凑滑杆从 20 降到 15 高，整块控制区相应由 97 收窄到 92。
	audioBarExpandedChrome float32 = 92
	// audioBarFrameInterval 是播放中刷新进度与时间的帧间隔（10fps 足够顺滑且开销极低）。
	audioBarFrameInterval = 100 * time.Millisecond
)

// audioBarViewState 保存右下角音频迷你播放器的 UI 瞬态：
// 展开/折叠、播放列表选中项、拖动进度条时的临时秒数、音量落盘去抖与零帧分配的文本缓存。
type audioBarViewState struct {
	expanded      bool
	scrollPending bool
	wasOpen       bool
	list          ui.ListState
	listSel       int
	lastIndex     int

	seekValue float64
	seeking   bool
	volume    float64
	volumeSet bool
	// volumeDirty 标记音量已变化但尚未落盘；值稳定一帧后提交，避免拖动时高频写配置。
	volumeLast  float64
	volumeDirty bool

	cachedNamePath string
	cachedName     string
	cachedPosSec   int64
	cachedPosText  string
	cachedDurSec   int64
	cachedDurText  string
	statusPath     string
	statusPosSec   int64
	statusDurSec   int64
	statusText     string
}

func (a *audioBarViewState) reset() {
	a.expanded = false
	a.scrollPending = false
	a.list = ui.ListState{}
	a.listSel = -1
	a.lastIndex = -1
	a.seekValue = 0
	a.seeking = false
	a.volume = 0
	a.volumeSet = false
	a.volumeLast = 0
	a.volumeDirty = false
	a.cachedNamePath = ""
	a.cachedName = ""
	a.cachedPosSec = -1
	a.cachedPosText = ""
	a.cachedDurSec = -1
	a.cachedDurText = ""
	a.statusPath = ""
	a.statusPosSec = -1
	a.statusDurSec = -1
	a.statusText = ""
}

// audioClock 把时长格式化为 m:ss 或 h:mm:ss；负数按 0 处理。
func audioClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int64(d / time.Second)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// clockText 按秒缓存格式化结果，避免播放时每帧重复格式化时间。
func (a *audioBarViewState) clockText(d time.Duration, pos bool) string {
	sec := int64(d / time.Second)
	if pos {
		if sec != a.cachedPosSec {
			a.cachedPosSec = sec
			a.cachedPosText = audioClock(d)
		}
		return a.cachedPosText
	}
	if sec != a.cachedDurSec {
		a.cachedDurSec = sec
		a.cachedDurText = audioClock(d)
	}
	return a.cachedDurText
}

// statusLine 缓存折叠态的「当前 / 总时长」文本；仅秒数或曲目变化时重建。
func (a *audioBarViewState) statusLine(snap core.AudioSnapshot) string {
	posSec := int64(snap.Position / time.Second)
	durSec := int64(snap.Duration / time.Second)
	if snap.Current.Path == a.statusPath && posSec == a.statusPosSec && durSec == a.statusDurSec {
		return a.statusText
	}
	a.statusPath, a.statusPosSec, a.statusDurSec = snap.Current.Path, posSec, durSec
	a.statusText = audioClock(snap.Position) + " / " + audioClock(snap.Duration)
	return a.statusText
}

// title 缓存当前曲目展示名，避免播放列表切换时每帧拼接路径。
func (a *audioBarViewState) title(snap core.AudioSnapshot) string {
	path := snap.Current.Path
	if path == a.cachedNamePath {
		return a.cachedName
	}
	a.cachedNamePath = path
	a.cachedName = audioEntryLabel(snap.Current)
	return a.cachedName
}

// persistVolume 在音量值稳定后提交偏好落盘；关闭/销毁前也会调用一次。
func (v *AppView) persistVolume(av *audioBarViewState) {
	if !av.volumeDirty {
		return
	}
	av.volumeDirty = false
	v.state.PersistAudioVolume()
}

// renderAudioBar 渲染右下角悬浮音频迷你条（非模态，不抢文件列表焦点）。
// 迷你条归属于发起预览的 Tab 与其所在栏：只在那个 Tab 显示，栏离开原目录即销毁。
// 播放中按 10fps 请求下一帧刷新进度；切到其它 Tab 时只隐藏、不停播、也不请求帧。
func (v *AppView) renderAudioBar(c *ui.Context, pal *theme.Palette) {
	av := &v.audioBar

	// 归属失效（所在 Tab / 栏关闭，或该栏已切换到其它目录）：立即停止并销毁
	if v.state.AudioSnapshot().Open && !v.state.AudioBindingAlive() {
		v.persistVolume(av)
		v.state.CloseAudioPreview()
	}
	snap := v.state.AudioSnapshot()
	if !snap.Open {
		v.persistVolume(av)
		av.reset()
		av.wasOpen = false
		return
	}
	// 上一帧调整的音量在值稳定后落盘；即使本帧因切 Tab 而隐藏迷你条也要提交
	if av.volumeSet && av.volume == av.volumeLast && av.volumeDirty {
		av.volumeDirty = false
		v.state.PersistAudioVolume()
	}
	// 仅归属 Tab 显示；其它 Tab（含新建 Tab）只隐藏，音频继续播放
	if tb := v.state.ActiveTab(); tb == nil || tb.ID != snap.TabID {
		return
	}
	// 新会话首次出现时回到折叠态；切 Tab 再回来保留原展开状态
	if !av.wasOpen {
		av.reset()
		av.wasOpen = true
	}

	lang := v.state.Lang
	if snap.Playing {
		c.After(audioBarFrameInterval)
	}

	// 后台自动连播会推进索引：同步播放列表选中项，并在展开态把当前曲目滚入可视区
	if av.lastIndex != snap.Index {
		av.lastIndex = snap.Index
		av.listSel = snap.Index
		av.scrollPending = true
	}
	if !av.volumeSet {
		av.volumeSet = true
		av.volume = snap.Volume
		av.volumeLast = snap.Volume
	}

	barW := audioBarWidth
	barH := audioBarCollapsedH
	if av.expanded {
		barW = audioBarExpandedWidth
		barH = audioBarExpandedHeight(len(snap.Items))
	}

	shadowAlpha := float32(0.16)
	if pal.Dark {
		shadowAlpha = 0.42
	}

	bar := ui.Column(c).Key("audio-bar").
		Absolute().
		Right(audioBarMargin).
		Bottom(statusHeight+audioBarMargin).
		Width(barW).
		Height(barH).
		Radius(10).
		Background(pal.CanvasBg).
		Border(1, pal.BorderStrong).
		Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, shadowAlpha)).
		Clip().
		Children(func() {
			if av.expanded {
				v.renderAudioBarExpanded(c, pal, snap, av, lang)
			} else {
				v.renderAudioBarCollapsed(c, pal, snap, av, lang, barW)
			}
		})

	// 展开态下点击播放器外部（文件区、工具栏、侧边栏、其它 Tab）只收起折叠：
	// 不暂停播放、不调用 CloseAudioPreview，下一帧渲染折叠条继续播放。
	// 有模态弹窗时跳过，避免在设置等弹窗里点一下就顺带折叠。
	if av.expanded && !v.hasModalOpen() && bar.PressedOutside() {
		av.expanded = false
		c.Invalidate()
	}

	// 音量值稳定一帧后异步落盘，避免拖动过程中每帧写 settings.json
	if av.volume != av.volumeLast {
		av.volumeLast = av.volume
		av.volumeDirty = true
	} else if av.volumeDirty {
		av.volumeDirty = false
		v.state.PersistAudioVolume()
	}

	// 列表构建完成后再滚动，避免在同帧内被旧布局覆盖
	if av.expanded && av.scrollPending && snap.Index >= 0 {
		av.scrollPending = false
		av.list.ScrollIntoView(snap.Index)
	}
}

// audioBarExpandedHeight 计算展开态高度：固定控制区 + 播放列表上下留白与行数（最多 6 行，超出内部滚动）。
func audioBarExpandedHeight(itemCount int) float32 {
	return audioBarExpandedChrome + audioBarPlaylistHeight(itemCount) + 12
}

func audioBarPlaylistHeight(itemCount int) float32 {
	rows := itemCount
	if rows < 1 {
		rows = 1
	}
	if rows > audioBarPlaylistRows {
		rows = audioBarPlaylistRows
	}
	return float32(rows) * audioBarPlaylistRowH
}

func (v *AppView) renderAudioBarCollapsed(c *ui.Context, pal *theme.Palette, snap core.AudioSnapshot, av *audioBarViewState, lang i18n.Lang, barW float32) {
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Grow(1).Padding(0, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			if audioBarPlayButton(c, pal, snap.Playing, i18n.T(lang, audioBarPlayLabel(snap.Playing)), 30, snap.Loading) {
				v.state.ToggleAudioPlayback()
			}

			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, av.title(snap)).
					FontSize(12.5).
					FontWeight(500).
					TextColor(pal.TextPrimary).
					SingleLine().
					TruncateMiddle()

				status := av.statusLine(snap)
				statusColor := pal.TextMuted
				switch {
				case snap.Loading:
					status = i18n.T(lang, i18n.AudioLoading)
				case snap.ErrMsg != "":
					status = i18n.T(lang, i18n.AudioPlayFailed)
					statusColor = pal.Danger
				}
				ui.Text(c, status).
					FontSize(10.5).
					TextColor(statusColor).
					FontFeatures("tnum").
					SingleLine().
					TruncateMiddle()
			})

			if audioBarIconButton(c, pal, "audio-bar-expand", icons.ChevronUp, i18n.T(lang, i18n.AudioExpand), 22) {
				av.expanded = true
				av.scrollPending = true
			}
			if audioBarIconButton(c, pal, "audio-bar-close", icons.Close, i18n.T(lang, i18n.AudioClose), 22) {
				v.persistVolume(av)
				v.state.CloseAudioPreview()
			}
		})

		audioBarProgressLine(c, pal, snap.Position, snap.Duration, barW)
	})
}

func (v *AppView) renderAudioBarExpanded(c *ui.Context, pal *theme.Palette, snap core.AudioSnapshot, av *audioBarViewState, lang i18n.Lang) {
	// 顶部标题 + 收起 / 关闭
	ui.Row(c).Padding(10, 12, 0, 12).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.Get(icons.Music)).FontSize(13).TextColor(pal.TextMuted).Shrink(0)
		ui.Text(c, av.title(snap)).
			Grow(1).
			MinWidth(0).
			FontSize(12.5).
			FontWeight(500).
			TextColor(pal.TextPrimary).
			SingleLine().
			TruncateMiddle()
		if audioBarIconButton(c, pal, "audio-bar-collapse", icons.ChevronDown, i18n.T(lang, i18n.AudioCollapse), 22) {
			av.expanded = false
		}
		if audioBarIconButton(c, pal, "audio-bar-close", icons.Close, i18n.T(lang, i18n.AudioClose), 22) {
			v.persistVolume(av)
			v.state.CloseAudioPreview()
		}
	})

	if snap.ErrMsg != "" {
		// 无法解码：展示原因而非进度条，避免无效拖动
		ui.Row(c).Padding(2, 12, 0, 12).Children(func() {
			ui.Text(c, i18n.T(lang, i18n.AudioPlayFailed)+" · "+snap.ErrMsg).
				FillWidth().
				FontSize(11).
				TextColor(pal.Danger).
				SingleLine().
				TruncateMiddle()
		})
	} else {
		v.renderAudioBarSeek(c, pal, snap.Position, snap.Duration, av)
	}

	// 传输控制：上一首 / 播放暂停 / 下一首 / 音量
	// 左内边距 6 让 24px 传输按钮里的图标左缘正好与上方时间文本对齐（6 + 6 = 12）。
	ui.Row(c).Padding(6, 12, 8, 6).Gap(8).AlignItems(ui.Center).Children(func() {
		disabled := len(snap.Items) <= 1
		if audioBarTransportButton(c, pal, "audio-bar-prev", icons.PlayerPrev, i18n.T(lang, i18n.AudioPrev), 24, disabled) {
			v.state.AudioPrev()
		}
		if audioBarPlayButton(c, pal, snap.Playing, i18n.T(lang, audioBarPlayLabel(snap.Playing)), 26, snap.Loading) {
			v.state.ToggleAudioPlayback()
		}
		if audioBarTransportButton(c, pal, "audio-bar-next", icons.PlayerNext, i18n.T(lang, i18n.AudioNext), 24, disabled) {
			v.state.AudioNext()
		}

		ui.Box(c).Grow(1)

		ui.Icon(c, icons.Get(icons.Volume)).FontSize(13).TextColor(pal.TextMuted).Shrink(0)
		volumeLabel := i18n.T(lang, i18n.AudioVolume)
		// 播放器滑杆套用紧凑主题：圆点 20×16 → 15×12，轨道同步变细，
		// 拖动、键盘与无障碍语义仍由 MyGo 内置 Slider 实现。
		ui.Themed(c, pal.MiniPlayerUI).Shrink(0).Children(func() {
			vol := ui.Slider(c.Key("audio-bar-volume"), &av.volume, 0, 1).
				Width(84).
				Label(volumeLabel)
			if vol.Changed() {
				v.state.SetAudioVolume(av.volume)
			}
		})
	})

	ui.Divider(c)

	// 播放列表：点击行切换曲目，当前曲目高亮
	items := snap.Items
	av.list.SelectionColor = pal.AccentSoft
	av.list.SelectionTextColor = pal.TextPrimary
	av.list.KeepAccent = true
	av.list.Selected = &av.listSel
	av.list.Key = func(i int) any { return items[i].Path }
	av.list.Label = func(i int) string { return audioEntryLabel(items[i]) }

	listHeight := audioBarPlaylistHeight(len(items))
	ui.Box(c).FillWidth().Height(listHeight+12).Padding(6, 6, 6, 6).Children(func() {
		// 与文件列表共用关闭 hover 底色的工作区主题，滚动时行悬停不再高频跳变闪烁；
		// 当前曲目的显式选中色保持不变。
		ui.Themed(c, pal.WorkspaceUI).FillWidth().Height(listHeight).Children(func() {
			lst := ui.List(c.Key("audio-bar-playlist"), &av.list, len(items), func(i int) {
				current := i == snap.Index
				nameColor := pal.TextSecondary
				iconColor := pal.TextMuted
				if current {
					nameColor = pal.TextPrimary
					iconColor = pal.Accent
				}
				ui.Row(c).
					FillWidth().
					Height(audioBarPlaylistRowH).
					Padding(0, 6).
					Gap(6).
					AlignItems(ui.Center).
					Children(func() {
						ui.Icon(c, icons.Get(icons.Music)).FontSize(11).TextColor(iconColor).Shrink(0)
						ui.Text(c, audioEntryLabel(items[i])).
							FontSize(12).
							TextColor(nameColor).
							SingleLine().
							TruncateMiddle().
							Grow(1).
							MinWidth(0)
					})
			}).Height(listHeight)
			if lst.Changed() {
				v.state.PlayAudioIndex(av.listSel)
			}
		})
	})
}

// renderAudioBarSeek 渲染进度行：左当前时间、中间可拖动滑杆、右总时长。
// 拖动期间冻结播放位置回写，松手后由播放器继续驱动。
func (v *AppView) renderAudioBarSeek(c *ui.Context, pal *theme.Palette, pos, dur time.Duration, av *audioBarViewState) {
	durSec := dur.Seconds()
	if durSec <= 0 {
		durSec = 1
	}
	if !av.seeking {
		av.seekValue = pos.Seconds()
		if av.seekValue > durSec {
			av.seekValue = durSec
		}
	}

	ui.Row(c).Padding(4, 12, 0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, av.clockText(pos, true)).
			FontSize(10.5).
			TextColor(pal.TextMuted).
			FontFeatures("tnum").
			Shrink(0)
		ui.Themed(c, pal.MiniPlayerUI).Grow(1).MinWidth(0).Children(func() {
			seek := ui.Slider(c.Key("audio-bar-seek"), &av.seekValue, 0, durSec).
				FillWidth()
			if seek.Pressed() {
				av.seeking = true
			} else {
				av.seeking = false
			}
			if seek.Changed() && dur > 0 {
				v.state.SeekAudio(time.Duration(av.seekValue * float64(time.Second)))
			}
		})
		ui.Text(c, av.clockText(dur, false)).
			FontSize(10.5).
			TextColor(pal.TextMuted).
			FontFeatures("tnum").
			Shrink(0)
	})
}

// audioBarProgressLine 渲染折叠态底部 2px 进度细线（轨道 + 已播放比例）。
func audioBarProgressLine(c *ui.Context, pal *theme.Palette, pos, dur time.Duration, width float32) {
	ui.Row(c).Height(2).FillWidth().Background(pal.Border).Shrink(0).Children(func() {
		if dur <= 0 {
			return
		}
		ratio := float32(pos.Seconds() / dur.Seconds())
		if ratio <= 0 {
			return
		}
		if ratio > 1 {
			ratio = 1
		}
		w := (width - 2) * ratio
		if w < 1 {
			w = 1
		}
		ui.Box(c).Width(w).Height(2).Background(pal.Accent)
	})
}

func audioBarPlayLabel(playing bool) i18n.Key {
	if playing {
		return i18n.AudioPause
	}
	return i18n.AudioPlay
}

// audioBarPlayButton 渲染强调色圆形播放/暂停按钮。
func audioBarPlayButton(c *ui.Context, pal *theme.Palette, playing bool, label string, size float32, disabled bool) bool {
	btn := ui.ButtonBase(c.Key("audio-bar-play")).
		Width(size).
		Height(size).
		Radius(size / 2).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Background(pal.Accent).
		Label(label).
		Tooltip(label).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.55)
	} else if btn.Hovered() {
		btn.Background(pal.AccentHover)
	}
	icon := icons.PlayerPlay
	if playing {
		icon = icons.PlayerPause
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(size * 0.46).TextColor(pal.AccentText)
	})
	return !disabled && btn.Clicked()
}

// audioBarIconButton 渲染音频条内的轻量图标按钮（悬停浅灰、按下更深）。
func audioBarIconButton(c *ui.Context, pal *theme.Palette, key string, icon icons.Name, label string, size float32) bool {
	return audioBarIconButtonWithDisabled(c, pal, key, icon, label, size, false)
}

// audioBarTransportButton 渲染传输按钮（上一首/下一首）：不画悬停与按下底色，
// 让图标本身直接与上方内容左对齐，视觉更干净；点击区域仍保持完整。
func audioBarTransportButton(c *ui.Context, pal *theme.Palette, key string, icon icons.Name, label string, size float32, disabled bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Width(size).
		Height(size).
		Radius(5).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Cursor(ui.CursorPointer).
		Label(label).
		Tooltip(label).
		Disabled(disabled)
	fg := pal.TextSecondary
	if disabled {
		fg = pal.TextMuted
		btn.Opacity(0.4)
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(size * 0.5).TextColor(fg)
	})
	return !disabled && btn.Clicked()
}

func audioBarIconButtonWithDisabled(c *ui.Context, pal *theme.Palette, key string, icon icons.Name, label string, size float32, disabled bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Width(size).
		Height(size).
		Radius(5).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Label(label).
		Tooltip(label).
		Disabled(disabled)
	fg := pal.TextSecondary
	if disabled {
		fg = pal.TextMuted
		btn.Opacity(0.4)
	} else {
		if btn.Pressed() {
			btn.Background(pal.SurfaceActive)
		} else if btn.Hovered() {
			btn.Background(pal.SurfaceHover)
		}
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(size * 0.5).TextColor(fg)
	})
	return !disabled && btn.Clicked()
}

// audioEntryLabel 返回播放列表行的展示名。
func audioEntryLabel(e fsops.Entry) string {
	if e.Name != "" {
		return e.Name
	}
	return filepath.Base(e.Path)
}
