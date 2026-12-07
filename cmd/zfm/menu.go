package main

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"zfm/internal/core"
	"zfm/internal/i18n"
	zfmui "zfm/internal/ui"
)

// localeTagForLang 将应用内部语言枚举映射为 MyGo / macOS 标准 BCP 47 语言标签。
func localeTagForLang(lang i18n.Lang) string {
	if lang == i18n.LangEN {
		return "en"
	}
	return "zh-Hans"
}

// buildAppMenu 构建遵循当前界面语言（中文/英文）的 macOS 原生顶部应用菜单栏。
// 每次用户在设置弹窗中切换语言时重建并调用 mygo.App.SetMenu 即可实时刷新系统菜单栏。
func buildAppMenu(appName string, state *core.AppState, appView *zfmui.AppView) *mygo.Menu {
	lang := state.Lang
	if appName == "" {
		appName = i18n.T(lang, i18n.AppName)
	}

	canActOnWorkspace := func() bool {
		return !state.SettingsOpen && !state.AboutOpen && !state.DeleteConfirmOpen && !state.TransferConflict.Open && !state.Editor.Open
	}

	withAppName := func(k i18n.Key) string {
		return fmt.Sprintf("%s %s", i18n.T(lang, k), appName)
	}

	appSubmenu := []*mygo.MenuItem{
		{
			ID:    "menu-about",
			Label: withAppName(i18n.SysMenuAbout),
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				// 编辑器/图片查看器/删除确认优先；设置弹窗则让位给关于弹窗
				if state.Editor.Open || state.ImageViewer.Open || state.DeleteConfirmOpen {
					return
				}
				state.OpenAbout()
				state.Wake()
			},
		},
		{
			ID:          "menu-settings",
			Label:       i18n.T(lang, i18n.SysMenuSettings),
			Accelerator: "CmdOrCtrl+,",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				state.ToggleSettings()
				state.Wake()
			},
		},
		mygo.Separator(),
		{Label: i18n.T(lang, i18n.SysMenuServices), Role: mygo.RoleServices},
		mygo.Separator(),
		{Label: withAppName(i18n.SysMenuHide), Role: mygo.RoleHide},
		{Label: i18n.T(lang, i18n.SysMenuHideOthers), Role: mygo.RoleHideOthers},
		{Label: i18n.T(lang, i18n.SysMenuShowAll), Role: mygo.RoleUnhide},
		mygo.Separator(),
		{Label: withAppName(i18n.SysMenuQuit), Role: mygo.RoleQuit},
	}
	if mygo.Updater.Enabled() {
		// 仅在构建带 updates 且安装位置可写时加入；开发版/测试环境不会触发插件未初始化 panic。
		appSubmenu = slices.Insert(appSubmenu, 1, updater.MenuItem())
	}

	return mygo.NewMenu([]*mygo.MenuItem{
		{
			Label:   appName,
			Submenu: appSubmenu,
		},
		{
			Label: i18n.T(lang, i18n.SysMenuFile),
			Submenu: []*mygo.MenuItem{
				{
					ID:          "menu-new-tab",
					Label:       i18n.T(lang, i18n.NewTab),
					Accelerator: "CmdOrCtrl+T",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if !canActOnWorkspace() {
							return
						}
						state.NewTab("")
						state.Wake()
					},
				},
				{
					ID:          "menu-close-tab",
					Label:       i18n.T(lang, i18n.CloseTab),
					Accelerator: "CmdOrCtrl+W",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if appView != nil {
							appView.HandleCloseCommand()
							state.Wake()
						}
					},
				},
			},
		},
		{
			Label: i18n.T(lang, i18n.SysMenuEdit),
			Submenu: []*mygo.MenuItem{
				{Label: i18n.T(lang, i18n.SysMenuUndo), Role: mygo.RoleUndo},
				{Label: i18n.T(lang, i18n.SysMenuRedo), Role: mygo.RoleRedo},
				mygo.Separator(),
				{Label: i18n.T(lang, i18n.MenuCut), Role: mygo.RoleCut},
				{Label: i18n.T(lang, i18n.MenuCopy), Role: mygo.RoleCopy},
				{Label: i18n.T(lang, i18n.MenuPaste), Role: mygo.RolePaste},
				{Label: i18n.T(lang, i18n.SysMenuSelectAll), Role: mygo.RoleSelectAll},
			},
		},
		{
			Label: i18n.T(lang, i18n.SysMenuView),
			Submenu: []*mygo.MenuItem{
				{
					ID:          "menu-view-list",
					Label:       i18n.T(lang, i18n.ListView),
					Type:        mygo.MenuItemCheckbox,
					Checked:     state.ViewMode == core.ViewList,
					Accelerator: "CmdOrCtrl+1",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if !canActOnWorkspace() {
							return
						}
						state.SetViewMode(core.ViewList)
						state.Wake()
					},
				},
				{
					ID:          "menu-view-grid",
					Label:       i18n.T(lang, i18n.GridView),
					Type:        mygo.MenuItemCheckbox,
					Checked:     state.ViewMode == core.ViewGrid,
					Accelerator: "CmdOrCtrl+2",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if !canActOnWorkspace() {
							return
						}
						state.SetViewMode(core.ViewGrid)
						state.Wake()
					},
				},
				mygo.Separator(),
				{
					ID:          "menu-split-view",
					Label:       i18n.T(lang, i18n.SplitView),
					Accelerator: "CmdOrCtrl+\\",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if !canActOnWorkspace() {
							return
						}
						state.ToggleSplit()
						state.Wake()
					},
				},
				mygo.Separator(),
				{
					ID:      "menu-toggle-hidden",
					Label:   i18n.T(lang, i18n.HiddenFiles),
					Type:    mygo.MenuItemCheckbox,
					Checked: state.ShowHidden,
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if !canActOnWorkspace() {
							return
						}
						state.ToggleHidden()
						state.Wake()
					},
				},
				{
					ID:      "menu-folders-first",
					Label:   i18n.T(lang, i18n.SortFoldersFirst),
					Type:    mygo.MenuItemCheckbox,
					Checked: state.FoldersFirst,
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if !canActOnWorkspace() {
							return
						}
						state.ToggleFoldersFirst()
						state.Wake()
					},
				},
				{
					ID:          "menu-refresh",
					Label:       i18n.T(lang, i18n.RefreshDir),
					Accelerator: "CmdOrCtrl+R",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if !canActOnWorkspace() {
							return
						}
						state.RefreshCurrent()
						state.Wake()
					},
				},
				mygo.Separator(),
				{Label: i18n.T(lang, i18n.SysMenuFullScreen), Role: mygo.RoleToggleFullScreen},
			},
		},
		{
			Label: i18n.T(lang, i18n.SysMenuWindow),
			Role:  mygo.RoleWindow,
			Submenu: []*mygo.MenuItem{
				{Label: i18n.T(lang, i18n.SysMenuMinimize), Role: mygo.RoleMinimize},
				{Label: i18n.T(lang, i18n.SysMenuZoom), Role: mygo.RoleZoom},
				mygo.Separator(),
				{Label: i18n.T(lang, i18n.SysMenuFront), Role: mygo.RoleFront},
			},
		},
	})
}

// syncNativeMenuChecks 同步视图模式、隐藏文件与文件夹置顶的原生菜单勾选状态（免重建菜单）。
func syncNativeMenuChecks(menu *mygo.Menu, state *core.AppState) {
	if menu == nil || state == nil {
		return
	}
	if it := menu.ItemByID("menu-view-list"); it != nil {
		it.SetChecked(state.ViewMode == core.ViewList)
	}
	if it := menu.ItemByID("menu-view-grid"); it != nil {
		it.SetChecked(state.ViewMode == core.ViewGrid)
	}
	if it := menu.ItemByID("menu-toggle-hidden"); it != nil {
		it.SetChecked(state.ShowHidden)
	}
	if it := menu.ItemByID("menu-folders-first"); it != nil {
		it.SetChecked(state.FoldersFirst)
	}
}
