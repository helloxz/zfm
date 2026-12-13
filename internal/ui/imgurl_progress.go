package zfmui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/i18n"
	"zfm/internal/theme"
)

// renderStatusImgURLProgress 在底部状态栏渲染 ImgURL 单图上传进度胶囊，样式与复制/移动进度胶囊一致。
// 字节发送阶段展示百分比，本地字节发完等待服务端处理时切换为「处理中…」不确定进度条，并提供快捷取消按钮。
// 返回 true 表示当前帧渲染了上传胶囊，供状态栏决定是否绘制相邻分隔线。
func (v *AppView) renderStatusImgURLProgress(c *ui.Context, pal *theme.Palette) bool {
	task := v.state.ImgURLUpload
	if task == nil {
		return false
	}

	lang := v.state.Lang
	progress := task.Progress()
	pctText := formatTransferPercent(progress)

	summaryLabel := fmt.Sprintf(i18n.T(lang, i18n.ImgURLUploading), task.FileName)
	if task.Canceling {
		summaryLabel = i18n.T(lang, i18n.ImgURLCanceling)
	}

	pill := ui.Row(c.Key("status-imgurl-pill")).
		Height(24).
		Radius(6).
		AlignItems(ui.Center).
		Background(pal.SurfaceBg).
		Border(1, pal.Border).
		MinWidth(0).
		Shrink(1)
	if !task.Canceling {
		pill.Padding(0, 3, 0, 0)
	}

	cancelClicked := false
	pill.Children(func() {
		ui.Row(c).
			Height(22).
			Padding(0, 8).
			Gap(7).
			AlignItems(ui.Center).
			MinWidth(0).
			Children(func() {
				ui.Progress(c.Key("status-imgurl-bar"), progress).
					Width(46).
					Height(4).
					Radius(2).
					TextColor(pal.Accent).
					Background(pal.BorderStrong).
					Shrink(0)

				ui.Text(c, summaryLabel).
					FontSize(12).
					TextColor(pal.TextPrimary).
					SingleLine().
					TruncateMiddle().
					MaxWidth(168).
					MinWidth(0)

				if !task.Canceling {
					if task.Processing {
						ui.Text(c, i18n.T(lang, i18n.ImgURLProcessing)).
							FontSize(11).
							TextColor(pal.TextMuted).
							SingleLine().
							Shrink(0)
					} else if pctText != "" {
						ui.Text(c, pctText).
							FontSize(12).
							FontWeight(500).
							TextColor(pal.Accent).
							FontFeatures("tnum").
							Width(36).
							TextAlign(ui.End).
							SingleLine().
							Shrink(0)
					}
				}
			})

		if !task.Canceling {
			cancelBtn := ui.ButtonBase(c.Key("status-imgurl-cancel")).
				Width(18).
				Height(18).
				Radius(4).
				AlignItems(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Cursor(ui.CursorPointer).
				Label(i18n.T(lang, i18n.ImgURLCancelUpload)).
				Tooltip(i18n.T(lang, i18n.ImgURLCancelUpload))
			iconColor := pal.TextMuted
			if cancelBtn.Pressed() {
				cancelBtn.Background(pal.DangerSoft)
				iconColor = pal.Danger
			} else if cancelBtn.Hovered() {
				cancelBtn.Background(pal.SurfaceActive)
				iconColor = pal.Danger
			}
			cancelBtn.Children(func() {
				ui.Icon(c, icons.Get(icons.Close)).FontSize(10).TextColor(iconColor)
			})
			if cancelBtn.Clicked() {
				cancelClicked = true
			}
		}
	})

	if cancelClicked {
		v.state.CancelImgURLUpload()
	}
	return true
}
