package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/theme"
)

// AppView 负责将纯业务状态（core.AppState）按方案 A 渲染为 MyGo 原生界面。
// 不直接持有底层窗口句柄，便于单元测试（ui.NewTester）与跨平台复用。
type AppView struct {
	state *core.AppState
	// OnThemeChange 在用户手动切换暗/亮色时触发，供入口层同步系统窗口标题栏按钮外观。
	OnThemeChange func(mode theme.Mode)
}

// NewAppView 创建主界面渲染控制器。
func NewAppView(state *core.AppState, onThemeChange func(mode theme.Mode)) *AppView {
	return &AppView{
		state:         state,
		OnThemeChange: onThemeChange,
	}
}

// View 是 MyGo 每帧调用的声明式渲染入口。
// 注意：渲染帧内仅读取内存状态与静态缓存，严禁执行阻塞磁盘 I/O 或高频大对象分配。
func (v *AppView) View(c *ui.Context) {
	// 解析当前生效色板（零分配返回静态单例）并注入 MyGo 内置控件主题
	systemDark := c.Theme().Dark
	pal := theme.Resolve(v.state.ThemeMode, systemDark)
	c.SetTheme(pal.UI)

	// 处理全局标签页快捷键（Cmd+T / Cmd+W，Windows 自动映射为 Ctrl）
	v.handleGlobalShortcuts(c)

	bar := c.TitleBar()
	pane := v.state.ActivePane()

	// 方案 A 顶层结构：左侧通栏边栏 + 右侧一体化主工作区（顶栏 Tab + 工具栏 + 内容区 + 状态栏）
	ui.Row(c).
		Fill().
		AlignItems(ui.Stretch).
		Background(pal.CanvasBg).
		Children(func() {
			v.renderSidebar(c, pal, bar)

			ui.Column(c).
				Grow(1).
				MinWidth(0).
				AlignItems(ui.Stretch).
				Children(func() {
					v.renderTabBar(c, pal, bar)
					v.renderToolbar(c, pal, pane)
					v.renderWorkspace(c, pal, pane)
					v.renderStatusBar(c, pal)
				})
		})

	// 设置弹窗覆盖层（位于顶层，支持点击遮罩或 Esc 关闭）
	v.renderSettingsModal(c, pal)
}

func (v *AppView) handleGlobalShortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		v.state.ToggleSettings()
	}
	if v.state.SettingsOpen {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyT) {
		v.state.NewTab("")
	}
	if c.Shortcut(ui.Cmd, ui.KeyW) {
		if tb := v.state.ActiveTab(); tb != nil {
			v.state.CloseTab(tb.ID)
		}
	}
}
