package zfmui

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
	"zfm/internal/theme"
)

// trashShortcut 返回符合各平台直觉的“移入回收站”快捷键（macOS: Cmd+Backspace, Windows: Delete）。
func trashShortcut() (ui.Modifiers, ui.Key) {
	if runtime.GOOS == "darwin" {
		return ui.Cmd, ui.KeyBackspace
	}
	return 0, ui.KeyDelete
}

// permDeleteShortcut 返回符合各平台直觉的“永久删除”快捷键（macOS: Shift+Cmd+Backspace, Windows: Shift+Delete）。
func permDeleteShortcut() (ui.Modifiers, ui.Key) {
	if runtime.GOOS == "darwin" {
		return ui.Cmd | ui.Shift, ui.KeyBackspace
	}
	return ui.Shift, ui.KeyDelete
}

// copyPathShortcut 返回符合各平台习惯的“复制路径”快捷键（macOS: Opt+Cmd+C, Windows/Linux: Ctrl+Shift+C）。
func copyPathShortcut() (ui.Modifiers, ui.Key) {
	if runtime.GOOS == "darwin" {
		return ui.Alt | ui.Cmd, ui.KeyC
	}
	return ui.Cmd | ui.Shift, ui.KeyC
}

// selectedPaths 返回当前面板所有选中条目的有序路径列表；若多选集为空则回退到当前焦点行。
func selectedPaths(pane *core.PaneState, pv *paneViewState) []string {
	if pane == nil || len(pane.Visible) == 0 {
		return nil
	}
	if pv != nil && pv.selection.Len() > 0 {
		out := make([]string, 0, pv.selection.Len())
		for _, e := range pane.Visible {
			if pv.selection.Has(e.Path) {
				out = append(out, e.Path)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if pane.SelectedRow >= 0 && pane.SelectedRow < len(pane.Visible) {
		return []string{pane.Visible[pane.SelectedRow].Path}
	}
	return nil
}

// menuTargetPaths 根据右键命中的条目行决定操作目标集合：
// 若命中行已在当前多选集中则对全部选中项生效，否则仅作用于当前命中行。
func menuTargetPaths(pane *core.PaneState, pv *paneViewState, row int) []string {
	if pane == nil || row < 0 || row >= len(pane.Visible) {
		return nil
	}
	clicked := pane.Visible[row].Path
	if pv != nil && pv.selection.Has(clicked) && pv.selection.Len() > 1 {
		return selectedPaths(pane, pv)
	}
	return []string{clicked}
}

// buildEntryMenu 构建文件/文件夹条目的右键上下文菜单。
func (v *AppView) buildEntryMenu(m *ui.Menu, pane *core.PaneState, pv *paneViewState, row int) {
	if pane == nil || row < 0 || row >= len(pane.Visible) {
		return
	}
	lang := v.state.Lang
	entry := pane.Visible[row]
	targets := menuTargetPaths(pane, pv, row)
	single := len(targets) == 1
	inTrash := pane.IsTrash()
	inVirtualTrash := pane.IsVirtualTrash()
	inRecent := pane.IsRecent()
	inVirtual := pane.IsVirtual()

	if m.Item(i18n.T(lang, i18n.MenuOpen)).Shortcut(0, ui.KeyEnter).Chosen() {
		_ = v.state.OpenEntry(entry)
	}
	if single && inRecent {
		if m.Item(i18n.T(lang, i18n.MenuRevealInFolder)).Chosen() {
			v.state.RevealInFolder(entry.Path)
		}
	}
	// Linux 白名单内的可执行包（.appimage/.run/.bin）：xdg-open 不会执行它们，必须由应用自己拉起。
	// 缺少执行位时先弹二次确认，确认后再补齐权限运行。
	if single && !entry.IsDir && !inTrash && !inVirtualTrash && core.CanRunEntry(entry) {
		runLabel := i18n.T(lang, i18n.MenuRun)
		if !entry.Executable {
			runLabel = i18n.T(lang, i18n.MenuRunMakeExec)
		}
		if m.Item(runLabel).Chosen() {
			v.state.RunEntry(entry)
		}
	}
	if single && entry.IsDir && !inVirtualTrash {
		if m.Item(i18n.T(lang, i18n.MenuOpenInOtherPane)).Chosen() {
			v.state.OpenInOtherPane(entry.Path)
			v.focusWorkspace = true
		}
		m.Submenu(i18n.T(lang, i18n.OpenIn), func(sm *ui.Menu) {
			v.buildOpenInMenu(sm, entry.Path, false)
		})
	}
	if single && !entry.IsDir && entry.Kind != fsops.KindApp && !inVirtualTrash {
		if platform.SupportsSystemOpenWithDialog() {
			if m.Item(i18n.T(lang, i18n.MenuOpenWith) + "…").Chosen() {
				v.state.OpenWithSystemDialog(entry.Path)
			}
		} else {
			m.Submenu(i18n.T(lang, i18n.MenuOpenWith), func(sm *ui.Menu) {
				v.buildOpenWithMenu(sm, entry)
			})
		}
	}
	if single && fsops.CanEditEntry(entry) {
		if m.Item(i18n.T(lang, i18n.MenuEdit)).Shortcut(ui.Cmd, ui.KeyE).Chosen() {
			v.state.OpenTextEditor(entry, inTrash || inVirtualTrash)
		}
	}
	if m.Item(i18n.T(lang, i18n.MenuRename)).Shortcut(0, ui.KeyF2).Disabled(!single || inVirtualTrash).Chosen() {
		v.state.StartRename(entry.Path, entry.Name)
	}
	// 「显示简介 / 属性」仅支持单条；虚拟回收站条目没有真实路径，无法读取元数据
	if m.Item(i18n.T(lang, i18n.MenuProperties)).Disabled(!single || inVirtualTrash).Chosen() {
		v.state.OpenProperties(entry)
	}
	// 个人收藏只接受真实目录：文件、废纸篓与虚拟视图内的条目都不提供该动作。
	if single && entry.IsDir && !inTrash && !inVirtual {
		v.buildBookmarkToggleItem(m, entry.Path)
	}

	m.Separator()

	if m.Item(i18n.T(lang, i18n.MenuCopy)).Shortcut(ui.Cmd, ui.KeyC).Chosen() {
		v.state.CopyPaths(targets)
	}
	cpMod, cpKey := copyPathShortcut()
	if m.Item(i18n.T(lang, i18n.MenuCopyPath)).Shortcut(cpMod, cpKey).Disabled(inVirtualTrash).Chosen() {
		v.state.CopyPathText(targets)
	}
	if m.Item(i18n.T(lang, i18n.MenuCut)).Shortcut(ui.Cmd, ui.KeyX).Disabled(inVirtualTrash).Chosen() {
		v.state.CutPaths(targets)
	}
	if !inRecent {
		if m.Item(i18n.T(lang, i18n.MenuPaste)).Shortcut(ui.Cmd, ui.KeyV).Disabled(inVirtualTrash || !v.state.CanPaste()).Chosen() {
			v.state.PasteIntoCurrent()
		}
	}
	// 左右双栏且对侧为不同真实目录时，提供一步到位的「复制到另一栏 / 移动到另一栏」
	if tb := v.state.ActiveTab(); tb != nil && tb.IsSplit() {
		if other := tb.OtherPane(); other != nil && !other.IsVirtual() && other.Path != pane.Path {
			m.Separator()
			if m.Item(i18n.T(lang, i18n.MenuCopyToOtherPane)).Chosen() {
				v.state.TransferToOtherPane(targets, false)
			}
			if !inVirtualTrash {
				if m.Item(i18n.T(lang, i18n.MenuMoveToOtherPane)).Chosen() {
					v.state.TransferToOtherPane(targets, true)
				}
			}
		}
	}

	// ImgURL 图床上传：仅在已启用且填写了 Token、且当前右键命中单张支持的图片时出现，零打扰。
	if single && !inVirtualTrash && v.state.CanUploadToImgURL(entry) {
		m.Separator()
		if m.Item(i18n.T(lang, i18n.MenuUploadImgURL)).Chosen() {
			v.state.UploadToImgURL(entry)
		}
	}

	m.Separator()

	// 「最近打开」条目额外提供「从最近打开中移除」（仅清理记录，不删磁盘文件）。
	if inRecent {
		if m.Item(i18n.T(lang, i18n.MenuRemoveRecent)).Chosen() {
			v.state.RemoveRecentPaths(targets)
		}
		m.Separator()
	}

	// 列表视图的行满宽铺满内容区时不存在可右键的空白像素，因此在条目菜单末尾也提供新建入口，
	// 保证任意位置右键都能创建；判定条件与空白区背景菜单保持一致：虚拟视图内不可新建。
	if !inVirtual {
		if m.Item(i18n.T(lang, i18n.NewFolder)).Shortcut(ui.Cmd|ui.Shift, ui.KeyN).Chosen() {
			v.state.CreateNewFolder()
		}
		if m.Item(i18n.T(lang, i18n.NewFile)).Chosen() {
			v.state.CreateNewFile()
		}
		m.Separator()
	}

	if !inTrash {
		tMod, tKey := trashShortcut()
		if m.Item(i18n.T(lang, i18n.MenuMoveToTrash)).Shortcut(tMod, tKey).Chosen() {
			v.state.TrashPaths(targets)
		}
	}
	pMod, pKey := permDeleteShortcut()
	if m.Item(i18n.T(lang, i18n.MenuDeletePerm)).Danger().Shortcut(pMod, pKey).Chosen() {
		v.state.RequestPermanentDelete(targets)
	}
}

// buildBackgroundMenu 构建目录空白区域的右键上下文菜单。
func (v *AppView) buildBackgroundMenu(m *ui.Menu) {
	lang := v.state.Lang
	pane := v.state.ActivePane()
	inVirtualTrash := pane != nil && pane.IsVirtualTrash()
	inRecent := pane != nil && pane.IsRecent()
	inVirtual := pane != nil && pane.IsVirtual()

	if !inVirtual {
		if m.Item(i18n.T(lang, i18n.NewFolder)).Shortcut(ui.Cmd|ui.Shift, ui.KeyN).Chosen() {
			v.state.CreateNewFolder()
		}
		if m.Item(i18n.T(lang, i18n.NewFile)).Chosen() {
			v.state.CreateNewFile()
		}
		m.Separator()
	}

	if pane != nil {
		m.Submenu(i18n.T(lang, i18n.SortBy), func(sm *ui.Menu) {
			v.buildSortMenu(sm, pane)
		})
		m.Separator()
	}

	if !inVirtual {
		if m.Item(i18n.T(lang, i18n.MenuPaste)).Shortcut(ui.Cmd, ui.KeyV).Disabled(!v.state.CanPaste()).Chosen() {
			v.state.PasteIntoCurrent()
		}
	}
	if m.Item(i18n.T(lang, i18n.RefreshDir)).Shortcut(ui.Cmd, ui.KeyR).Chosen() {
		v.state.RefreshCurrent()
	}
	if inRecent {
		m.Separator()
		if m.Item(i18n.T(lang, i18n.MenuClearRecent)).Disabled(len(pane.Entries) == 0).Chosen() {
			v.state.ClearRecent()
		}
		return
	}
	// 空白区右键同时提供「收藏当前文件夹」，与条目右键的收藏动作保持同一套判定。
	if pane != nil && !pane.IsTrash() && !inVirtual {
		v.buildBookmarkToggleItem(m, pane.Path)
	}
	if pane != nil {
		m.Separator()
		if inVirtualTrash {
			if m.Item(i18n.T(lang, i18n.OpenInSystemTrash)).Chosen() {
				v.state.OpenTrashExternal()
			}
		} else {
			if m.Item(i18n.T(lang, i18n.MenuCopyPath)).Chosen() {
				v.state.CopyPathText([]string{pane.Path})
			}
			m.Submenu(i18n.T(lang, i18n.OpenIn), func(sm *ui.Menu) {
				v.buildOpenInMenu(sm, pane.Path, false)
			})
		}
	}
	// 回收站空白区右键菜单末尾提供危险色「清空废纸篓/回收站…」：作为面包屑行内按钮的补充入口，
	// 回收站为空或已有删除任务进行中时置灰禁用；条目右键不提供，避免误触。
	if pane != nil && pane.IsTrash() {
		m.Separator()
		if m.Item(i18n.T(lang, i18n.MenuEmptyTrash)).Danger().Disabled(!v.state.CanEmptyTrash()).Chosen() {
			v.state.RequestEmptyTrash()
		}
	}
}

// buildOpenWithMenu 构建文件条目的「打开方式」子菜单：
// macOS 直接展示系统 Launch Services 登记的全部可用应用（默认应用置顶并标“默认”+ 分割线，对齐访达）；
// Linux 及兜底分支基于本机已装应用按文件类型推荐候选并附带原生应用图标。
// macOS 底部额外提供「其他…」原生应用选择器；Linux 没有等价的选择器语义
// （GTK 文件框只能选可执行文件，无法携带目标文件），因此只保留推荐列表。
func (v *AppView) buildOpenWithMenu(m *ui.Menu, entry fsops.Entry) {
	lang := v.state.Lang
	apps := v.state.RecommendOpenWithApps(entry)
	defaultSuffix := i18n.T(lang, i18n.MenuOpenWithDefaultSuffix)
	for i, app := range apps {
		app := app
		label := app.Name
		if app.IsDefault {
			label += defaultSuffix
		}
		item := m.Item(label)
		if icon := v.menuIcons.Get(app.Path); icon != nil {
			item.Icon(icon)
		}
		if item.Chosen() {
			v.state.OpenWithApp(entry.Path, app.Path)
		}
		if app.IsDefault && i == 0 && len(apps) > 1 {
			m.Separator()
		}
	}
	if runtime.GOOS == "linux" {
		return
	}
	if len(apps) > 0 {
		m.Separator()
	}
	if m.Item(i18n.T(lang, i18n.MenuOpenWithOther)).Chosen() {
		v.state.OpenWithOther(entry.Path)
	}
}

// openInTerminalUsesBuiltinIcon 决定终端项是否改用内嵌 Tabler 图标而不取宿主应用图标。
// Windows 的 wt.exe 是 MSIX 包的应用执行别名，Shell 只能解析出与 cmd.exe 相同的通用控制台图标
// （详见 platform 层 openInTargetIconPathPlatform 的注释），因此这里固定走内置图标；
// 抽成变量便于无头测试在 darwin 上覆盖该分支。
var openInTerminalUsesBuiltinIcon = runtime.GOOS == "windows"

// openInIconKind 表示「在…中打开」菜单项图标的数据来源。
type openInIconKind uint8

const (
	openInIconNone    openInIconKind = iota // 不显示图标（例如 Linux 平台不提供图标路径）
	openInIconBuiltin                       // 内嵌 Tabler 矢量图标
	openInIconNative                        // 宿主应用的原生图标
)

// openInIconKindFor 判定某个外部打开目标应使用的图标来源（纯函数，便于单测覆盖平台判定）：
// 有图标路径但后台确认提取失败时回退内嵌图标，保证菜单各项图标对齐；路径为空则维持无图标。
func openInIconKindFor(target platform.OpenInTarget, iconPath string, loadFailed bool) openInIconKind {
	if target == platform.OpenTargetTerminal && openInTerminalUsesBuiltinIcon {
		return openInIconBuiltin
	}
	if iconPath == "" {
		return openInIconNone
	}
	if loadFailed {
		return openInIconBuiltin
	}
	return openInIconNative
}

// openInFallbackIcon 返回某个外部打开目标的兜底内嵌图标，语义上与目标动作保持一致。
func openInFallbackIcon(target platform.OpenInTarget) icons.Name {
	switch target {
	case platform.OpenTargetFileManager:
		return icons.Folder
	case platform.OpenTargetTerminal:
		return icons.Terminal
	default:
		// VS Code / Zed 等编辑器统一用代码文件图标表达「用编辑器打开」。
		return icons.FileCode
	}
}

// openInMenuIcon 返回「在…中打开」菜单项应显示的图标，工具栏弹出菜单与右键子菜单共用。
func (v *AppView) openInMenuIcon(target platform.OpenInTarget) ui.MenuIcon {
	iconPath := v.state.OpenInIconPaths[target]
	switch openInIconKindFor(target, iconPath, v.menuIcons.Failed(iconPath)) {
	case openInIconBuiltin:
		return builtinMenuIcon(openInFallbackIcon(target))
	case openInIconNative:
		return v.menuIcons.Get(iconPath)
	default:
		return nil
	}
}

// buildOpenInMenu 构建「在…中打开」菜单项，供工具栏弹出按钮、目录空白区右键与文件夹右键子菜单复用。
// fullLabel=true 用于工具栏弹出菜单（展示“在访达中打开”等完整文案）；false 用于“在…中打开”子菜单（展示“访达/终端/VS Code/Zed”短文案）。
func (v *AppView) buildOpenInMenu(m *ui.Menu, dirPath string, fullLabel bool) {
	lang := v.state.Lang
	if platform.IsVirtualTrash(dirPath) {
		key := i18n.AppFileManager
		if fullLabel {
			key = i18n.OpenInFileManager
		}
		item := m.Item(i18n.T(lang, key))
		if icon := v.openInMenuIcon(platform.OpenTargetFileManager); icon != nil {
			item.Icon(icon)
		}
		if item.Chosen() {
			v.state.OpenTrashExternal()
		}
		return
	}

	targets := v.state.OpenInTargets
	if len(targets) == 0 {
		targets = platform.DefaultOpenInTargets()
	}

	hasSystem := false
	editorSepAdded := false
	for _, t := range targets {
		isEditor := t == platform.OpenTargetVSCode || t == platform.OpenTargetZed
		if isEditor && hasSystem && !editorSepAdded {
			m.Separator()
			editorSepAdded = true
		}
		if !isEditor {
			hasSystem = true
		}
		item := m.Item(openInTargetLabel(lang, t, fullLabel))
		if icon := v.openInMenuIcon(t); icon != nil {
			item.Icon(icon)
		}
		if item.Chosen() {
			v.state.OpenIn(t, dirPath)
		}
	}
}

func openInTargetLabel(lang i18n.Lang, target platform.OpenInTarget, fullLabel bool) string {
	switch target {
	case platform.OpenTargetFileManager:
		if fullLabel {
			return i18n.T(lang, i18n.OpenInFileManager)
		}
		return i18n.T(lang, i18n.AppFileManager)
	case platform.OpenTargetTerminal:
		if fullLabel {
			return i18n.T(lang, i18n.OpenInTerminal)
		}
		return i18n.T(lang, i18n.AppTerminal)
	case platform.OpenTargetVSCode:
		if fullLabel {
			return i18n.T(lang, i18n.OpenInVSCode)
		}
		return i18n.T(lang, i18n.AppVSCode)
	case platform.OpenTargetZed:
		if fullLabel {
			return i18n.T(lang, i18n.OpenInZed)
		}
		return i18n.T(lang, i18n.AppZed)
	default:
		return ""
	}
}

// buildSortMenu 构建排序字段与升降序菜单项，供底部状态栏排序弹出按钮与空白区右键子菜单复用。
func (v *AppView) buildSortMenu(m *ui.Menu, pane *core.PaneState) {
	if pane == nil {
		return
	}
	lang := v.state.Lang
	chooseField := func(f fsops.SortField) {
		if pane.SortBy == f {
			v.state.SetSort(f, !pane.SortAsc)
			return
		}
		v.state.SetSort(f, pane.SortAsc)
	}

	if m.Item(i18n.T(lang, i18n.ColName)).Checked(pane.SortBy == fsops.SortName).Chosen() {
		chooseField(fsops.SortName)
	}
	timeKey := i18n.ColModified
	if pane.IsRecent() {
		timeKey = i18n.ColOpenedAt
	}
	if m.Item(i18n.T(lang, timeKey)).Checked(pane.SortBy == fsops.SortModTime).Chosen() {
		chooseField(fsops.SortModTime)
	}
	if !pane.IsRecent() {
		if m.Item(i18n.T(lang, i18n.ColKind)).Checked(pane.SortBy == fsops.SortKind).Chosen() {
			chooseField(fsops.SortKind)
		}
	}
	if m.Item(i18n.T(lang, i18n.ColSize)).Checked(pane.SortBy == fsops.SortSize).Chosen() {
		chooseField(fsops.SortSize)
	}

	m.Separator()

	if m.Item(i18n.T(lang, i18n.SortAscending)).Checked(pane.SortAsc).Chosen() {
		v.state.SetSort(pane.SortBy, true)
	}
	if m.Item(i18n.T(lang, i18n.SortDescending)).Checked(!pane.SortAsc).Chosen() {
		v.state.SetSort(pane.SortBy, false)
	}

	if !pane.IsRecent() {
		m.Separator()

		if m.Item(i18n.T(lang, i18n.SortFoldersFirst)).Checked(v.state.FoldersFirst).Chosen() {
			v.state.ToggleFoldersFirst()
		}
	}
}

// renderRenameInput 渲染列表或网格视图中的行内重命名输入框：
// 支持回车提交、Esc 取消，以及点击外部区域或失去焦点时自动提交并释放输入态。
func (v *AppView) renderRenameInput(c *ui.Context, pal *theme.Palette, pane *core.PaneState, pv *paneViewState, centered bool) {
	ti := ui.TextInput(c.Key("inline-rename"), &pane.RenameInput).
		Bind(&pv.renameHandle).
		Height(26).
		Padding(0, 6).
		Radius(5).
		Background(pal.CanvasBg).
		Border(1, pal.Accent).
		FontSize(12).
		Grow(1).
		MinWidth(0).
		Label(i18n.T(v.state.Lang, i18n.MenuRename))
	if centered {
		ti.TextAlign(ui.Center)
	}

	// 首次显示本输入框时自动聚焦并全选，当帧不触发失焦提交
	if pane.FocusRename {
		pane.FocusRename = false
		pv.renameHandle.SelectAll(c)
		return
	}

	if ti.Submitted() {
		v.state.CommitRename()
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		v.state.CancelRename()
		return
	}
	// 点击其他文件/空白区（PressedOutside）或键盘焦点离开（FocusLeft）时，提交重命名并立即释放状态
	if ti.PressedOutside() || ti.FocusLeft() {
		v.state.CommitRename()
	}
}

// buildBookmarkToggleItem 渲染「添加到个人收藏 / 从个人收藏中移除」单项：
// 已在快速访问中的位置直接禁用并说明原因，避免用户收藏后侧边栏出现两条完全相同的入口。
func (v *AppView) buildBookmarkToggleItem(m *ui.Menu, path string) {
	lang := v.state.Lang
	if v.state.IsBookmarked(path) {
		if m.Item(i18n.T(lang, i18n.MenuRemoveBookmark)).Shortcut(ui.Cmd, ui.KeyD).Chosen() {
			v.state.ToggleBookmark(path)
		}
		return
	}
	if v.state.IsQuickAccessPath(path) {
		m.Item(i18n.T(lang, i18n.BookmarkInQuickAccess)).Disabled(true)
		return
	}
	if m.Item(i18n.T(lang, i18n.MenuAddBookmark)).Shortcut(ui.Cmd, ui.KeyD).Chosen() {
		v.state.AddBookmark(path)
	}
}
