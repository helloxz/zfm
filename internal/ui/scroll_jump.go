package zfmui

import (
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

const (
	// scrollJumpSegmentSize 是悬浮「回顶 / 到底」按钮单段热区的边长（DIP）。
	scrollJumpSegmentSize float32 = 24
	// scrollJumpInset 是控件距内容区右边缘的间距：让开 12 DIP 的悬浮滚动条热区，
	// 避免控件与滚动条拖动互相抢命中。
	scrollJumpInset float32 = 14
	// scrollJumpHideRatio 是淡出滞回线：滚回不足 0.8 屏后才隐藏，避免停在阈值处反复闪烁。
	scrollJumpHideRatio float32 = 0.8
	// scrollJumpFade 是控件整体淡入淡出时长。
	scrollJumpFade = 120 * time.Millisecond
)

// scrollJumpExtent 计算当前视图的滚动度量：已滚过的距离、距离末尾的剩余距离与一屏的长度。
// 列表以「可见行数」为一屏，网格以视口像素高度为一屏；ok 为 false 表示当前没有可滚动内容，
// 或列表尚未完成首次布局（Visible 返回的仍是上一帧的旧行号）。
func scrollJumpExtent(mode core.ViewMode, first, last, total int, gridY, gridMaxY, gridViewH float32) (scrolled, remaining, viewport float32, ok bool) {
	if total <= 0 {
		return 0, 0, 0, false
	}
	if mode == core.ViewGrid {
		if gridViewH <= 0 || gridMaxY <= 0 {
			return 0, 0, 0, false
		}
		return gridY, gridMaxY - gridY, gridViewH, true
	}
	// 切目录 / 切视图的首帧可能拿到旧目录的行号，越界时直接视为不可滚动。
	if first < 0 || first >= total || last < first || last >= total {
		return 0, 0, 0, false
	}
	rows := last - first + 1
	if rows <= 0 || total <= rows {
		return 0, 0, 0, false
	}
	return float32(first), float32(total - 1 - last), float32(rows), true
}

// scrollJumpFlags 根据滚动度量决定两个方向是否显示：
// 滚过一屏才出现上箭头，剩余不足一屏时下箭头消失；整体以「上箭头出现」为门控，
// 刚打开目录（顶部一屏内）不出现任何控件。
func scrollJumpFlags(scrolled, remaining, viewport float32, prevTop, prevBottom bool) (showTop, showBottom bool) {
	if viewport <= 0 {
		return false, false
	}
	hide := viewport * scrollJumpHideRatio
	showTop = scrolled >= viewport
	if prevTop && scrolled > hide {
		showTop = true
	}
	showBottom = remaining >= viewport
	if prevBottom && remaining > hide {
		showBottom = true
	}
	showBottom = showBottom && showTop
	return showTop, showBottom
}

// scrollJumpState 读取当前面板的滚动位置并更新显隐状态（滞后一帧，O(1)、零分配）。
func (v *AppView) scrollJumpState(pane *core.PaneState, pv *paneViewState) (showTop, showBottom bool) {
	if pv == nil {
		return false, false
	}
	if pane == nil || pane.Loading || len(pane.Visible) == 0 || v.hasModalOpen() {
		pv.jumpTopShown, pv.jumpBottomShown = false, false
		return false, false
	}

	mode := v.state.ViewMode
	first, last := 0, -1
	if mode != core.ViewGrid {
		first, last = pv.table.Visible()
	}
	scrolled, remaining, viewport, ok := scrollJumpExtent(
		mode, first, last, len(pane.Visible),
		pv.gridScroll.Y, pv.gridScroll.MaxY, pv.gridRect.H,
	)
	if !ok {
		pv.jumpTopShown, pv.jumpBottomShown = false, false
		return false, false
	}

	pv.jumpTopShown, pv.jumpBottomShown = scrollJumpFlags(scrolled, remaining, viewport, pv.jumpTopShown, pv.jumpBottomShown)
	return pv.jumpTopShown, pv.jumpBottomShown
}

// renderScrollJump 渲染大目录右侧中段的悬浮「回顶 / 到底」控件：
// 位置内缩 14 DIP 让开滚动条，滚过一屏后才淡入；点击只移动视口、不改选中项。
func (v *AppView) renderScrollJump(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState, slotIdx int) {
	showTop, showBottom := v.scrollJumpState(pane, pv)
	if !showTop && !showBottom {
		return
	}

	lang := v.state.Lang
	// 悬浮胶囊需要压住下方的文件名 / 缩略图：用近乎不透明的 SurfaceBg 保证 chevron 可读，
	// 阴影只做最低限度的层级分离，避免变成一块“白卡片”。
	shadowAlpha := float32(0.30)
	if !pal.Dark {
		shadowAlpha = 0.12
	}
	ui.Column(c.Key(paneSlotKey(slotIdx)+"-scroll-jump")).
		Absolute().
		End(scrollJumpInset).
		TopPercent(50).
		TranslatePercent(0, -50).
		Radius(scrollJumpSegmentSize/2).
		Background(pal.SurfaceBg.Alpha(0.94)).
		Border(1, pal.Border).
		Shadow(0, 6, 16, 0, ui.RGBA(0, 0, 0, shadowAlpha)).
		Clip().
		// 只做整组淡入淡出：高度随可用方向在 24 / 48 之间变化，
		// 不做尺寸过渡，避免自动高度与过渡互相驱动。
		Transition(ui.ElementTransition{
			Duration: scrollJumpFade,
			Enter:    &ui.Motion{Opacity: 0},
			Exit:     &ui.Motion{Opacity: 0},
		}).
		Children(func() {
			if showTop && scrollJumpSegment(c, pal, paneSlotKey(slotIdx)+"-scroll-jump-top", icons.ChevronUp, i18n.T(lang, i18n.ScrollToTop)) {
				v.activatePane(slotIdx)
				v.jumpPaneToStart(pv)
				v.focusWorkspace = true
			}
			if showBottom && scrollJumpSegment(c, pal, paneSlotKey(slotIdx)+"-scroll-jump-bottom", icons.ChevronDown, i18n.T(lang, i18n.ScrollToBottom)) {
				v.activatePane(slotIdx)
				v.jumpPaneToEnd(pane, pv)
				v.focusWorkspace = true
			}
		})
}

// scrollJumpSegment 渲染胶囊内的一段图标热区，悬停时只点亮当前段。
func scrollJumpSegment(c *ui.Context, pal *theme.Palette, key string, icon icons.Name, label string) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Width(scrollJumpSegmentSize).
		Height(scrollJumpSegmentSize).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Label(label).
		Cursor(ui.CursorPointer)

	if btn.Pressed() {
		btn.Background(pal.SurfaceActive)
	} else if btn.Hovered() {
		btn.Background(pal.SurfaceHover)
	}

	fg := pal.TextSecondary
	if btn.Hovered() {
		fg = pal.TextPrimary
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(fg)
	})
	return btn.Clicked()
}

// jumpPaneToStart 把视口移回顶部。列表与网格都走各自的虚拟化滚动状态，
// 不直接写 gridScroll.Y，避免绕过内部锚点与返回时的位置恢复逻辑。
func (v *AppView) jumpPaneToStart(pv *paneViewState) {
	if v.state.ViewMode == core.ViewGrid {
		pv.grid.ScrollTo(0, ui.Start)
		return
	}
	pv.table.ScrollTo(0, ui.Start)
}

// jumpPaneToEnd 把视口移到底部，同样只移动视口、不改选中项。
func (v *AppView) jumpPaneToEnd(pane *core.PaneState, pv *paneViewState) {
	if pane == nil || len(pane.Visible) == 0 {
		return
	}
	if v.state.ViewMode == core.ViewGrid {
		pv.grid.ScrollTo(len(pane.Visible)-1, ui.End)
		return
	}
	pv.table.ScrollToEnd()
}
