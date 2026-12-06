package zfmui

import (
	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/theme"
)

// paneViewState 保存单个 Pane 在 UI 层的瞬态控件状态（滚动、多选、列宽、路径输入框句柄）。
// 独立于 core.PaneState，保证 core 层零 UI 依赖；关闭 Tab 时同步清理以释放内存。
type paneViewState struct {
	table          ui.ListState
	selection      ui.Selection[string]
	sort           ui.SortOrder
	pathHandle     ui.Handle
	lastNavVersion uint64
}

// AppView 负责将纯业务状态（core.AppState）按方案 A 渲染为 MyGo 原生界面。
// 不直接持有底层窗口句柄，便于单元测试（ui.NewTester）与跨平台复用。
type AppView struct {
	state     *core.AppState
	paneViews map[uint64]*paneViewState
	// OnThemeChange 在用户手动切换暗/亮色时触发，供入口层同步系统窗口标题栏按钮外观。
	OnThemeChange func(mode theme.Mode)
}

// NewAppView 创建主界面渲染控制器。
func NewAppView(state *core.AppState, onThemeChange func(mode theme.Mode)) *AppView {
	return &AppView{
		state:         state,
		paneViews:     make(map[uint64]*paneViewState),
		OnThemeChange: onThemeChange,
	}
}

// View 是 MyGo 每帧调用的声明式渲染入口。
// 注意：渲染帧内仅读取内存状态与静态缓存，严禁执行阻塞磁盘 I/O 或高频大对象分配。
func (v *AppView) View(c *ui.Context) {
	// 主线程每帧先批量消费已完成的后台目录扫描结果（O(1) 队列交换，无锁阻塞）
	v.state.DrainAsync()

	// 解析当前生效色板（零分配返回静态单例）并注入 MyGo 内置控件主题
	systemDark := c.Theme().Dark
	pal := theme.Resolve(v.state.ThemeMode, systemDark)
	c.SetTheme(pal.UI)

	// 回收已关闭 Tab 对应的控件缓存
	v.prunePaneViews()

	// 处理全局导航与标签页快捷键
	v.handleGlobalShortcuts(c)

	bar := c.TitleBar()
	pane := v.state.ActivePane()
	pv := v.paneViewFor(pane)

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
					v.renderToolbar(c, pal, pane, pv)
					v.renderWorkspace(c, pal, pane, pv)
					v.renderStatusBar(c, pal, pane, pv)
				})
		})

	// 设置弹窗覆盖层（位于顶层，支持点击遮罩或 Esc 关闭）
	v.renderSettingsModal(c, pal)
}

func (v *AppView) paneViewFor(pane *core.PaneState) *paneViewState {
	if pane == nil {
		return nil
	}
	pv := v.paneViews[pane.ID]
	if pv == nil {
		pv = &paneViewState{lastNavVersion: pane.NavVersion}
		v.paneViews[pane.ID] = pv
	}
	// 切换目录时清空旧目录的选中集合并复位表格状态，保留用户已调整好的列宽
	if pv.lastNavVersion != pane.NavVersion {
		pv.lastNavVersion = pane.NavVersion
		pv.selection.Clear()
		cols := pv.table.Columns
		pv.table = ui.ListState{Columns: cols}
	}
	return pv
}

func (v *AppView) prunePaneViews() {
	if len(v.paneViews) == 0 {
		return
	}
	// 大多数帧 paneViews 数量等于活跃 Pane 数，先做快速计数避免每帧建 map
	activeCount := 0
	for _, tb := range v.state.Tabs {
		activeCount += len(tb.Panes)
	}
	if len(v.paneViews) <= activeCount {
		return
	}
	for id := range v.paneViews {
		if !v.hasPane(id) {
			delete(v.paneViews, id)
		}
	}
}

func (v *AppView) hasPane(id uint64) bool {
	for _, tb := range v.state.Tabs {
		for _, p := range tb.Panes {
			if p.ID == id {
				return true
			}
		}
	}
	return false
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
	if c.Shortcut(ui.Cmd, ui.KeyL) {
		v.state.StartEditPath()
	}
	if c.Shortcut(ui.Cmd, ui.KeyR) {
		v.state.RefreshCurrent()
	}
	if c.Shortcut(ui.Cmd, ui.KeyUp) {
		v.state.GoUpCurrent()
	}
}
