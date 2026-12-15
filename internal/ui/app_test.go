package zfmui

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/platform"
	"zfm/internal/theme"
)

func saveSnapshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("ZFM_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir snapshot dir: %v", err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

func makeSampleDir(t *testing.T) (root, sub string) {
	t.Helper()
	root = t.TempDir()
	sub = filepath.Join(root, "internal")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "cmd"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]int{
		"main.go":          4620,
		"README.md":        3840,
		"architecture.png": 84200,
		"release.zip":      185000,
		".gitignore":       248,
	}
	for name, sz := range files {
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, sz), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sub, "state.go"), []byte("package core\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, sub
}

func TestAppViewM2FileBrowserAndInteractions(t *testing.T) {
	root, sub := makeSampleDir(t)

	state := core.NewAppStateWithPath(root)
	state.WaitAsync()

	var syncedMode theme.Mode
	v := NewAppView(state, func(mode theme.Mode) {
		syncedMode = mode
	})

	tt := ui.NewTester(v.View, 1120, 720)
	// 模拟 macOS 左侧交通灯安全区
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 验证虚拟化详细列表成功渲染本地目录条目，且默认隐藏 .gitignore
	if !tt.HasText("main.go") || !tt.HasText("internal") {
		t.Fatalf("expected files rendered in table, got: %v", tt.Texts())
	}
	if tt.HasText(".gitignore") {
		t.Fatalf("expected .gitignore hidden by default")
	}

	// 2. 点击选中一条文件并截取 M2 暗色详细列表视图
	if err := tt.Click("main.go"); err != nil {
		t.Fatalf("click main.go row: %v", err)
	}
	saveSnapshot(t, tt, "m2_dark_list.png")

	// 3. 验证隐藏文件开关可立即展示 .gitignore
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.HiddenFiles)); err != nil {
		t.Fatalf("click hidden files: %v", err)
	}
	if !state.ShowHidden || !tt.HasText(".gitignore") {
		t.Fatalf("expected .gitignore visible after toggling hidden files")
	}

	// 4. 验证点击表头「大小」触发排序切换
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ColSize)); err != nil {
		t.Fatalf("click size column header: %v", err)
	}
	if state.ActivePane().SortBy != fsops.SortSize {
		t.Fatalf("expected SortSize after clicking size column, got %v", state.ActivePane().SortBy)
	}

	// 5. 验证选中文件夹后按回车进入子目录，以及后退返回
	if err := tt.Click("internal"); err != nil {
		t.Fatalf("click internal folder: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != sub || !tt.HasText("state.go") {
		t.Fatalf("expected entered %q showing state.go, got path=%q texts=%v", sub, state.ActivePane().Path, tt.Texts())
	}

	if err := tt.Click(i18n.T(i18n.LangZH, i18n.Back)); err != nil {
		t.Fatalf("click back: %v", err)
	}
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != root {
		t.Fatalf("expected back to %q, got %q", root, state.ActivePane().Path)
	}

	// 6. 验证 Cmd+L 打开路径编辑模式并按回车跳转
	tt.Key(ui.Cmd, ui.KeyL)
	if !state.ActivePane().EditingPath {
		t.Fatalf("expected EditingPath=true after Cmd+L")
	}
	state.ActivePane().PathInput = sub
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != sub {
		t.Fatalf("expected path editor Enter to jump to %q, got %q", sub, state.ActivePane().Path)
	}

	// 7. 验证多标签页（+ / Cmd+T / Cmd+W）
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.NewTab)); err != nil {
		t.Fatalf("click new tab: %v", err)
	}
	state.WaitAsync()
	if len(state.Tabs) != 2 {
		t.Fatalf("expected 2 tabs, got %d", len(state.Tabs))
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if len(state.Tabs) != 1 {
		t.Fatalf("expected 1 tab after Cmd+W, got %d", len(state.Tabs))
	}

	// 8. 验证设置弹窗内切换亮色主题与英文语言
	tt.Key(ui.Cmd, ui.KeyComma)
	if !state.SettingsOpen {
		t.Fatalf("expected SettingsOpen=true after Cmd+,")
	}
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ThemeLight)); err != nil {
		t.Fatalf("click light theme: %v", err)
	}
	if state.ThemeMode != theme.ModeLight || syncedMode != theme.ModeLight {
		t.Fatalf("expected Light theme synced")
	}
	tt.Key(0, ui.KeyEscape)
	// 返回根目录后截一张亮色列表视图
	state.NavigateCurrent(root)
	state.WaitAsync()
	tt.Frame()
	saveSnapshot(t, tt, "m2_light_list.png")

	// 9. 验证 Windows 右侧控制按钮安全区布局正常
	tt.SetTitleBar(ui.TitleBar{Height: 42, Right: 138})
	tt.Frame()
}

func TestAppViewM3GridViewAndFilter(t *testing.T) {
	root, sub := makeSampleDir(t)

	state := core.NewAppStateWithPath(root)
	state.WaitAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 先在列表视图选中 main.go，然后切换到网格视图，验证选中态完整保留
	if err := tt.Click("main.go"); err != nil {
		t.Fatalf("click main.go in list: %v", err)
	}
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.GridView)); err != nil {
		t.Fatalf("switch to grid view: %v", err)
	}
	if state.ViewMode != core.ViewGrid {
		t.Fatalf("expected ViewGrid")
	}
	pv := v.paneViewFor(state.ActivePane())
	if !pv.selection.Has(filepath.Join(root, "main.go")) {
		t.Fatalf("expected selection preserved after switching to grid view")
	}
	saveSnapshot(t, tt, "m3_dark_grid.png")

	// 2. 验证 Cmd+F 实时过滤 + 状态栏显示“匹配 X / Y” + 清空过滤按钮
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("main")
	if state.ActivePane().SearchQuery != "main" {
		t.Fatalf("expected SearchQuery=main, got %q", state.ActivePane().SearchQuery)
	}
	if len(state.ActivePane().Visible) != 1 || state.ActivePane().Visible[0].Name != "main.go" {
		t.Fatalf("expected only main.go visible after filter, got %+v", state.ActivePane().Visible)
	}
	if !tt.HasText("匹配 1 / 6 个项目") {
		t.Fatalf("expected filtered match stats in status bar, got: %v", tt.Texts())
	}
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ClearSearch)); err != nil {
		t.Fatalf("click clear search: %v", err)
	}
	if state.ActivePane().SearchQuery != "" || len(state.ActivePane().Visible) != 6 {
		t.Fatalf("expected filter cleared and all 6 entries restored")
	}

	// 3. 验证网格视图中点击文件夹 + 回车可进入子目录
	if err := tt.Click("internal"); err != nil {
		t.Fatalf("click internal card in grid: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != sub || !tt.HasText("state.go") {
		t.Fatalf("expected grid Enter to navigate into %q, got %q", sub, state.ActivePane().Path)
	}

	// 4. 切换回根目录并验证亮色网格视图与 Cmd+1 / Cmd+2 视图快捷键
	state.NavigateCurrent(root)
	state.WaitAsync()
	state.SetThemeMode(theme.ModeLight)
	tt.Frame()
	saveSnapshot(t, tt, "m3_light_grid.png")

	tt.Key(ui.Cmd, ui.Key1)
	if state.ViewMode != core.ViewList {
		t.Fatalf("expected ViewList after Cmd+1")
	}
	tt.Key(ui.Cmd, ui.Key2)
	if state.ViewMode != core.ViewGrid {
		t.Fatalf("expected ViewGrid after Cmd+2")
	}
}

func TestAppViewM4FileOperationsAndMenus(t *testing.T) {
	root, _ := makeSampleDir(t)
	trashBin := t.TempDir()

	// 测试中隔离回收站处理器，不污染系统真实 ~/.Trash
	platform.SetTrashHandler(func(p string) error {
		return os.Rename(p, filepath.Join(trashBin, filepath.Base(p)))
	})
	defer platform.SetTrashHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 快捷键 Cmd/Ctrl+Shift+N「新建文件夹」-> 自动进入行内重命名 -> 输入中文名回车落盘
	tt.Key(ui.Cmd|ui.Shift, ui.KeyN)
	state.WaitAllAsync()
	tt.Frame()
	if state.ActivePane().RenamingPath == "" {
		t.Fatalf("expected inline rename active after creating folder")
	}
	tt.Type("项目资料")
	tt.Key(0, ui.KeyEnter)
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(root, "项目资料")); err != nil {
		t.Fatalf("expected renamed folder on disk: %v", err)
	}

	// 2. 右键 main.go -> 复制 -> 右键粘贴 -> 自动避让重名生成 "main 2.go"
	if err := tt.RightClick("main.go"); err != nil {
		t.Fatalf("right click main.go: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuCopy)); err != nil {
		t.Fatalf("choose copy: %v", err)
	}
	if err := tt.RightClick("main.go"); err != nil {
		t.Fatalf("right click main.go for paste: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuPaste)); err != nil {
		t.Fatalf("choose paste: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	dupFile := filepath.Join(root, "main 2.go")
	if _, err := os.Stat(dupFile); err != nil {
		t.Fatalf("expected pasted file main 2.go: %v", err)
	}

	// 3. 右键 "main 2.go" -> 移入回收站（默认删除策略）
	if err := tt.RightClick("main 2.go"); err != nil {
		t.Fatalf("right click main 2.go: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuMoveToTrash)); err != nil {
		t.Fatalf("choose move to trash: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(dupFile); !os.IsNotExist(err) {
		t.Fatalf("expected main 2.go removed from dir")
	}
	if _, err := os.Stat(filepath.Join(trashBin, "main 2.go")); err != nil {
		t.Fatalf("expected main 2.go moved into trash bin: %v", err)
	}

	// 4. 右键 README.md -> 永久删除… -> 弹出二次确认框 -> 确认彻底删除
	if err := tt.RightClick("README.md"); err != nil {
		t.Fatalf("right click README.md: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuDeletePerm)); err != nil {
		t.Fatalf("choose permanent delete: %v", err)
	}
	if !state.DeleteConfirmOpen {
		t.Fatalf("expected permanent delete confirmation modal open")
	}
	saveSnapshot(t, tt, "m4_dark_confirm_delete.png")

	if err := tt.Click(i18n.T(i18n.LangZH, i18n.DeletePermanently)); err != nil {
		t.Fatalf("click confirm delete: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(root, "README.md")); !os.IsNotExist(err) {
		t.Fatalf("expected README.md permanently deleted")
	}
}

func TestBugfixesOverflowAndRenameBlur(t *testing.T) {
	root := t.TempDir()
	longName := "SuperLongEnglishFolder20261206_v9876543210"
	longName2 := "alphaBetaGamma1234567890_project_release"
	for _, d := range []string{"Downloads", "go", longName, longName2} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go", "hello.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.SetViewMode(core.ViewGrid)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 1. 截屏验证长英文+数字文件夹名在网格视图中不会溢出卡片宽度
	saveSnapshot(t, tt, "bugfix_grid_overflow.png")

	// 2. 网格视图中右键 Downloads -> 重命名 -> 修改名称后直接点击其他文件夹 "go"
	if err := tt.RightClick("Downloads"); err != nil {
		t.Fatalf("right click Downloads: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuRename)); err != nil {
		t.Fatalf("choose rename: %v", err)
	}
	if state.ActivePane().RenamingPath == "" {
		t.Fatalf("expected RenamingPath active")
	}
	tt.Type("Downloads_v2")
	// 点击其他文件夹 "go" 应自动提交重命名、释放输入框并选中 "go"
	if err := tt.Click("go"); err != nil {
		t.Fatalf("click go while renaming: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if state.ActivePane().RenamingPath != "" {
		t.Fatalf("expected rename input released after clicking another folder, still %q", state.ActivePane().RenamingPath)
	}
	if _, err := os.Stat(filepath.Join(root, "Downloads_v2")); err != nil {
		t.Fatalf("expected Downloads renamed to Downloads_v2 on blur: %v", err)
	}

	// 3. 释放后点击并回车应能正常进入 "go" 文件夹（推进虚拟时钟，避免与失焦点击合并为双击）
	tt.Advance(time.Second)
	if err := tt.Click("go"); err != nil {
		t.Fatalf("click go after rename: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	state.WaitAllAsync()
	tt.Frame()
	if state.ActivePane().Path != filepath.Join(root, "go") || !tt.HasText("hello.go") {
		t.Fatalf("expected entered go folder showing hello.go, got path=%q", state.ActivePane().Path)
	}
}

func TestScrollPositionRestoredOnBack(t *testing.T) {
	root := t.TempDir()
	// 创建 120 个文件夹以便产生足够长的可滚动列表与网格
	for i := range 120 {
		dir := filepath.Join(root, fmt.Sprintf("folder_%03d", i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	targetSub := filepath.Join(root, "folder_060")
	if err := os.WriteFile(filepath.Join(targetSub, "inside.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 场景 1：详细列表视图滚到 B1 -> 进入 folder_060 -> 点击返回 -> 恢复至 B1
	t.Run("list-view", func(t *testing.T) {
		state := core.NewAppStateWithPath(root)
		state.SetViewMode(core.ViewList)
		state.WaitAllAsync()

		v := NewAppView(state, nil)
		tt := ui.NewTester(v.View, 1120, 720)
		tt.Frame()

		pv := v.paneViewFor(state.ActivePane())
		pv.table.ScrollTo(55, ui.Start)
		tt.Frame()
		tt.Frame()

		beforeFirst, _ := pv.table.Visible()
		if beforeFirst < 40 {
			t.Fatalf("expected list scrolled down near 55, got first=%d", beforeFirst)
		}

		// 进入 folder_060
		if err := tt.Click("folder_060"); err != nil {
			t.Fatalf("click folder_060: %v", err)
		}
		tt.Key(0, ui.KeyEnter)
		state.WaitAllAsync()
		tt.Frame()
		if state.ActivePane().Path != targetSub {
			t.Fatalf("expected entered %q, got %q", targetSub, state.ActivePane().Path)
		}

		// 点击返回，确认滚动位置恢复到 beforeFirst 且 folder_060 仍可见
		if err := tt.Click(i18n.T(i18n.LangZH, i18n.Back)); err != nil {
			t.Fatalf("click back: %v", err)
		}
		state.WaitAllAsync()
		tt.Frame()
		tt.Frame()

		afterFirst, _ := pv.table.Visible()
		if afterFirst != beforeFirst {
			t.Fatalf("expected list scroll restored to %d, got %d", beforeFirst, afterFirst)
		}
		if !tt.HasText("folder_060") {
			t.Fatalf("expected folder_060 visible after returning to B1")
		}
	})

	// 场景 2：网格视图滚到 B1 -> 进入 folder_060 -> 点击返回 -> 恢复至精确像素偏移 B1
	t.Run("grid-view", func(t *testing.T) {
		state := core.NewAppStateWithPath(root)
		state.SetViewMode(core.ViewGrid)
		state.WaitAllAsync()

		v := NewAppView(state, nil)
		tt := ui.NewTester(v.View, 1120, 720)
		tt.Frame()

		pv := v.paneViewFor(state.ActivePane())
		pv.gridScroll.Y = 960
		tt.Frame()
		tt.Frame()

		beforeY := pv.gridScroll.Y
		if beforeY < 600 {
			t.Fatalf("expected grid scrolled down, got Y=%v", beforeY)
		}

		// 进入 folder_060
		if err := tt.Click("folder_060"); err != nil {
			t.Fatalf("click folder_060 in grid: %v", err)
		}
		tt.Key(0, ui.KeyEnter)
		state.WaitAllAsync()
		tt.Frame()
		if state.ActivePane().Path != targetSub {
			t.Fatalf("expected entered %q, got %q", targetSub, state.ActivePane().Path)
		}

		// 点击返回，确认网格滚动位置恢复到 beforeY 附近（非顶部 0）
		if err := tt.Click(i18n.T(i18n.LangZH, i18n.Back)); err != nil {
			t.Fatalf("click back in grid: %v", err)
		}
		state.WaitAllAsync()
		tt.Frame()
		tt.Frame()

		afterY := pv.gridScroll.Y
		if afterY < beforeY-20 || afterY > beforeY+20 {
			t.Fatalf("expected grid scroll Y restored near %v, got %v", beforeY, afterY)
		}
		if !tt.HasText("folder_060") {
			t.Fatalf("expected folder_060 visible in grid after returning to B1")
		}
	})

	// 场景 3：网格视图滚到底部 -> 进入空的子文件夹 -> 点击后退 / 上级目录 -> 滚动条保持底部而非重置到 0
	// 回归：进入空目录时 ui.GridView 不会布局，若提前调用 grid.ScrollTo(0) 会残留未消费的 req 顶掉返回时的 gridScroll.Y。
	for _, tc := range []struct {
		name      string
		returnKey i18n.Key
	}{
		{name: "grid-view-empty-subfolder-back", returnKey: i18n.Back},
		{name: "grid-view-empty-subfolder-up", returnKey: i18n.Up},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := core.NewAppStateWithPath(root)
			state.SetViewMode(core.ViewGrid)
			state.WaitAllAsync()
			state.SetSort(fsops.SortName, true)

			v := NewAppView(state, nil)
			tt := ui.NewTester(v.View, 1120, 720)
			tt.Frame()

			pv := v.paneViewFor(state.ActivePane())
			if pv.gridScroll.MaxY <= 0 {
				t.Fatalf("expected scrollable grid, got MaxY=%v", pv.gridScroll.MaxY)
			}
			// 滚动到最底部，选中并进入最后一个空子文件夹 folder_119
			pv.gridScroll.Y = pv.gridScroll.MaxY
			tt.Frame()
			tt.Frame()

			beforeY := pv.gridScroll.Y
			if beforeY < pv.gridScroll.MaxY-20 {
				t.Fatalf("expected grid scrolled to bottom near %v, got Y=%v", pv.gridScroll.MaxY, beforeY)
			}

			emptySub := filepath.Join(root, "folder_119")
			if err := tt.Click("folder_119"); err != nil {
				t.Fatalf("click empty folder_119 at bottom: %v", err)
			}
			tt.Key(0, ui.KeyEnter)
			state.WaitAllAsync()
			tt.Frame()
			if state.ActivePane().Path != emptySub || len(state.ActivePane().Visible) != 0 {
				t.Fatalf("expected entered empty %q, got path=%q len=%d", emptySub, state.ActivePane().Path, len(state.ActivePane().Visible))
			}

			// 点击后退或上级目录返回 root，确认滚动条未归零且底部条目仍可见
			if err := tt.Click(i18n.T(i18n.LangZH, tc.returnKey)); err != nil {
				t.Fatalf("click %v: %v", tc.returnKey, err)
			}
			state.WaitAllAsync()
			tt.Frame()
			tt.Frame()

			afterY := pv.gridScroll.Y
			if afterY < beforeY-20 || afterY > beforeY+20 {
				t.Fatalf("expected grid scroll Y restored near %v after returning from empty dir, got %v", beforeY, afterY)
			}
			if !tt.HasText("folder_119") {
				t.Fatalf("expected folder_119 visible at bottom after returning from empty dir")
			}
		})
	}

	// 场景 4：网格视图滚到底部 -> 切到空目录新 Tab -> 切回原 Tab -> 滚动条保持底部不被残留 ScrollTo(0) 顶回顶部
	t.Run("grid-view-switch-empty-tab-and-back", func(t *testing.T) {
		emptyTabDir := filepath.Join(root, "folder_119")
		state := core.NewAppStateWithPath(root)
		state.SetViewMode(core.ViewGrid)
		state.WaitAllAsync()
		state.SetSort(fsops.SortName, true)

		v := NewAppView(state, nil)
		tt := ui.NewTester(v.View, 1120, 720)
		tt.Frame()

		pv := v.paneViewFor(state.ActivePane())
		pv.gridScroll.Y = pv.gridScroll.MaxY
		tt.Frame()
		tt.Frame()

		beforeY := pv.gridScroll.Y
		if beforeY < 600 {
			t.Fatalf("expected grid scrolled to bottom, got Y=%v", beforeY)
		}

		// 新建空目录 Tab 并渲染一帧，再切回第一个 Tab
		state.NewTab(emptyTabDir)
		state.WaitAllAsync()
		tt.Frame()

		state.SwitchTab(0)
		tt.Frame()
		tt.Frame()

		afterY := pv.gridScroll.Y
		if afterY < beforeY-20 || afterY > beforeY+20 {
			t.Fatalf("expected tab 0 grid scroll Y restored near %v after visiting empty tab, got %v", beforeY, afterY)
		}
		if !tt.HasText("folder_119") {
			t.Fatalf("expected folder_119 visible after switching back from empty tab")
		}
	})
}

func TestUXRefinementsBreadcrumbSortAndEject(t *testing.T) {
	root, sub := makeSampleDir(t)
	dmgDir := filepath.Join(t.TempDir(), "MockInstaller")
	if err := os.Mkdir(dmgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	mounted := true
	platform.SetVolumesHandler(func() []platform.Volume {
		vols := []platform.Volume{{ID: "vol-root", Name: "Macintosh HD", Path: "/", Ejectable: false}}
		if mounted {
			vols = append(vols, platform.Volume{ID: "vol-mock", Name: "MockInstaller", Path: dmgDir, Ejectable: true})
		}
		return vols
	})
	defer platform.SetVolumesHandler(nil)

	var ejectedPath string
	platform.SetEjectHandler(func(p string) error {
		ejectedPath = p
		mounted = false
		return nil
	})
	defer platform.SetEjectHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.HomeDir = root
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 聚焦搜索框并截一张列表视图快照，核验搜索框光标/placeholder 无裁切、面包屑无多余按钮、大小列右侧留白、底栏排序按钮与侧边栏 ⏏ 按钮
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	saveSnapshot(t, tt, "ux_light_list_search_focus.png")

	// 1. 点击面包屑末尾空白热区直接进入路径编辑并跳转
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.EditPath)); err != nil {
		t.Fatalf("click breadcrumb edit area: %v", err)
	}
	if !state.ActivePane().EditingPath {
		t.Fatalf("expected EditingPath=true after clicking breadcrumb trailing area")
	}
	state.ActivePane().PathInput = sub
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	state.WaitAllAsync()
	tt.Frame()
	if state.ActivePane().Path != sub {
		t.Fatalf("expected navigated to %q via path editor, got %q", sub, state.ActivePane().Path)
	}

	// 切回 root 并进入网格视图，验证底部状态栏排序弹出菜单可更改排序字段与升降序
	state.NavigateCurrent(root)
	state.SetViewMode(core.ViewGrid)
	state.WaitAllAsync()
	tt.Frame()

	// 默认按修改日期降序
	if !tt.HasText("修改日期 ↓") {
		t.Fatalf("expected status bar sort button showing 修改日期 ↓, got texts: %v", tt.Texts())
	}
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.SortBy)); err != nil {
		t.Fatalf("open status bar sort popover: %v", err)
	}
	saveSnapshot(t, tt, "ux_light_grid_sort_menu.png")
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.ColSize)); err != nil {
		t.Fatalf("choose sort by size: %v", err)
	}
	// 切换排序字段时保留当前方向（默认降序），因此直接得到「大小 ↓」
	if state.ActivePane().SortBy != fsops.SortSize || state.ActivePane().SortAsc {
		t.Fatalf("expected SortSize desc, got by=%v asc=%v", state.ActivePane().SortBy, state.ActivePane().SortAsc)
	}
	tt.Frame()
	if !tt.HasText("大小 ↓") {
		t.Fatalf("expected status bar sort button updated to 大小 ↓")
	}

	// 再次打开排序菜单切为升序，验证方向切换
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.SortBy)); err != nil {
		t.Fatalf("reopen status bar sort popover: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.SortAscending)); err != nil {
		t.Fatalf("choose sort ascending: %v", err)
	}
	if !state.ActivePane().SortAsc {
		t.Fatalf("expected SortAsc=true after choosing ascending")
	}
	tt.Frame()
	if !tt.HasText("大小 ↑") {
		t.Fatalf("expected status bar sort button updated to 大小 ↑")
	}

	// 再切回降序，用于后续混排与「文件夹置顶」断言
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.SortBy)); err != nil {
		t.Fatalf("reopen status bar sort popover: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.SortDescending)); err != nil {
		t.Fatalf("choose sort descending: %v", err)
	}
	if state.ActivePane().SortAsc {
		t.Fatalf("expected SortAsc=false after choosing descending")
	}
	tt.Frame()
	if !tt.HasText("大小 ↓") {
		t.Fatalf("expected status bar sort button updated to 大小 ↓")
	}

	// 默认混排（FoldersFirst=false）下，按大小降序排在最前的应是大文件 release.zip 而非文件夹
	if state.FoldersFirst {
		t.Fatalf("expected FoldersFirst=false (mixed sort) by default")
	}
	if state.ActivePane().Visible[0].IsDir {
		t.Fatalf("expected largest file first in mixed size-desc sort, got %+v", state.ActivePane().Visible[0])
	}
	// 从排序菜单勾选「文件夹置顶」后，文件夹应立刻置顶
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.SortBy)); err != nil {
		t.Fatalf("open sort popover for folders first: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.SortFoldersFirst)); err != nil {
		t.Fatalf("choose folders first: %v", err)
	}
	if !state.FoldersFirst || !state.ActivePane().Visible[0].IsDir {
		t.Fatalf("expected folders pinned to top after toggling FoldersFirst, visible[0]=%+v", state.ActivePane().Visible[0])
	}

	// 3. 验证侧边栏可弹出 DMG 卷常显 ⏏ 按钮，点击弹出后直接移除且不误进入卷目录
	ejectLabel := i18n.T(i18n.LangZH, i18n.EjectVolume) + " MockInstaller"
	if err := tt.Click(ejectLabel); err != nil {
		t.Fatalf("click sidebar eject button %q: %v", ejectLabel, err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if ejectedPath != dmgDir {
		t.Fatalf("expected ejected %q, got %q", dmgDir, ejectedPath)
	}
	if state.ActivePane().Path != root {
		t.Fatalf("clicking eject should not navigate into dmg, got path=%q", state.ActivePane().Path)
	}
	if tt.HasText("MockInstaller") {
		t.Fatalf("expected MockInstaller removed from sidebar after eject")
	}
}

// TestSidebarOpenInNewTabGestures 覆盖侧边栏「中键点击」与「Cmd/Ctrl+点击」：
// 两者都新建标签页打开目标目录，左键仍保持当前标签页内的导航行为。
func TestSidebarOpenInNewTabGestures(t *testing.T) {
	root, _ := makeSampleDir(t)
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	// 用受控条目替换真实个人收藏，避免依赖当前机器的 Home/桌面目录
	state.QuickAccess = []core.SidebarEntry{
		{ID: "home", Path: root, LabelKey: i18n.Home, Icon: icons.Home, Group: core.GroupQuickAccess},
		{ID: "target", Path: target, LabelKey: i18n.Downloads, Icon: icons.Download, Group: core.GroupQuickAccess},
	}
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	label := i18n.T(i18n.LangZH, i18n.Downloads)

	// 左键：不新增标签页，只在当前标签页内导航
	if err := tt.Click(label); err != nil {
		t.Fatalf("left click sidebar entry: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if len(state.Tabs) != 1 {
		t.Fatalf("left click should stay in the current tab, got %d tabs", len(state.Tabs))
	}
	if got := state.ActivePane().Path; got != target {
		t.Fatalf("expected active pane at %q, got %q", target, got)
	}

	// 中键：新建标签页（按下即触发，无需等待抬起）
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("find sidebar entry %q", label)
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	tt.PressButton(2, cx, cy)
	tt.ReleaseButton(2, cx, cy)
	state.WaitAllAsync()
	tt.Frame()
	if len(state.Tabs) != 2 {
		t.Fatalf("middle click should open a new tab, got %d tabs", len(state.Tabs))
	}
	if got := state.ActiveTab().Active().Path; got != target {
		t.Fatalf("expected middle-click tab at %q, got %q", target, got)
	}

	// Cmd/Ctrl+点击：再新建一个标签页；ui.Cmd 在 macOS 为 Cmd，Windows 为 Ctrl
	if err := tt.ClickWith(ui.Cmd, label); err != nil {
		t.Fatalf("cmd/ctrl click sidebar entry: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if len(state.Tabs) != 3 {
		t.Fatalf("cmd/ctrl click should open a new tab, got %d tabs", len(state.Tabs))
	}
	if got := state.ActiveTab().Active().Path; got != target {
		t.Fatalf("expected cmd/ctrl-click tab at %q, got %q", target, got)
	}
}

func TestTabOverflowFixedPlusAndNoNewTabFlicker(t *testing.T) {
	root, _ := makeSampleDir(t)
	var dirs []string
	for i := range 14 {
		d := filepath.Join(root, fmt.Sprintf("project_%02d", i+1))
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, d)
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 工具栏右上角已移除「新建文件夹」按钮
	if tt.HasText(i18n.T(i18n.LangZH, i18n.NewFolder)) {
		t.Fatalf("expected NewFolder button removed from toolbar")
	}

	// 2. 新建 Tab 复制当前目录时立即继承快照，尚未 WaitAllAsync 也不应闪现「正在读取目录...」
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.NewTab)); err != nil {
		t.Fatalf("click new tab: %v", err)
	}
	if tt.HasText(i18n.T(i18n.LangZH, i18n.LoadingDir)) {
		t.Fatalf("new tab should inherit current dir snapshot without flashing loading text")
	}
	if !tt.HasText("main.go") {
		t.Fatalf("expected main.go immediately visible on new tab frame")
	}
	state.WaitAllAsync()
	tt.Frame()
	saveSnapshot(t, tt, "tabs_normal_no_new_folder.png")

	// 3. 打开 14 个标签页触发横向溢出：确认无滚动条阻塞、+ 始终可点、出现 ⌄ 下拉菜单且可切换回任意标签页
	for _, d := range dirs {
		state.NewTab(d)
	}
	state.WaitAllAsync()
	tt.Frame()
	tt.Frame()

	if v.tabScroll.MaxX <= 0 {
		t.Fatalf("expected tab strip overflow (MaxX > 0), got MaxX=%v", v.tabScroll.MaxX)
	}
	// 验证 + 按钮在溢出后依然位于可视区内可点击
	beforeCount := len(state.Tabs)
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.NewTab)); err != nil {
		t.Fatalf("expected fixed + button clickable when tabs overflow: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if len(state.Tabs) != beforeCount+1 {
		t.Fatalf("expected tab count increased after clicking fixed +")
	}

	// 点击 ⌄ 下拉按钮展开全部标签页并切换至 project_01
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.AllTabs)); err != nil {
		t.Fatalf("click tab overflow dropdown: %v", err)
	}
	saveSnapshot(t, tt, "tabs_overflow_dropdown.png")
	if err := tt.ChooseMenuItem("project_01"); err != nil {
		t.Fatalf("choose project_01 from overflow menu: %v", err)
	}
	if state.ActivePane().Path != dirs[0] {
		t.Fatalf("expected switched to %q via overflow menu, got %q", dirs[0], state.ActivePane().Path)
	}
}

func TestGridNewTabZeroLayoutShiftAndAppIcons(t *testing.T) {
	root, _ := makeSampleDir(t)
	// 创建模拟 macOS .app 应用包
	appDir := filepath.Join(root, "ZFM Studio.app")
	if err := os.MkdirAll(filepath.Join(appDir, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 构造真实 PNG 图标字节流注入 FileIconHandler，隔离宿主 GUI 循环并验证异步解码渲染
	var iconBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.SetNRGBA(x, y, color.NRGBA{R: 52, G: 132, B: 245, A: 255})
		}
	}
	if err := png.Encode(&iconBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := iconBuf.Bytes()

	iconCalls := 0
	platform.SetFileIconHandler(func(path string, size int) ([]byte, error) {
		iconCalls++
		return pngBytes, nil
	})
	defer platform.SetFileIconHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.SetViewMode(core.ViewGrid)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 1. 验证网格视图点击 "+" 新建 Tab 时复用固定槽位 GridState，卡片位置零列数跳闪
	beforeRect, ok := tt.Find("main.go")
	if !ok {
		t.Fatalf("expected main.go card visible before new tab")
	}
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.NewTab)); err != nil {
		t.Fatalf("click new tab in grid view: %v", err)
	}
	afterRect, ok := tt.Find("main.go")
	if !ok {
		t.Fatalf("expected main.go card immediately visible on new tab")
	}
	if beforeRect.X != afterRect.X || beforeRect.W != afterRect.W {
		t.Fatalf("expected zero grid column shift on new tab: before=%+v after=%+v", beforeRect, afterRect)
	}
	state.WaitAllAsync()
	tt.Frame()

	// 2. macOS 下验证 .app 被识别为应用程序包（非目录），网格与列表视图均异步渲染真实应用图标
	if runtime.GOOS == "darwin" {
		var appEntry *fsops.Entry
		for i := range state.ActivePane().Visible {
			if state.ActivePane().Visible[i].Name == "ZFM Studio.app" {
				appEntry = &state.ActivePane().Visible[i]
				break
			}
		}
		if appEntry == nil {
			t.Fatalf("expected ZFM Studio.app in visible entries")
		}
		if appEntry.IsDir || appEntry.Kind != fsops.KindApp {
			t.Fatalf("expected .app recognized as KindApp with IsDir=false, got IsDir=%v Kind=%v", appEntry.IsDir, appEntry.Kind)
		}

		v.nativeIcons.WaitIdle()
		tt.Frame()
		if iconCalls == 0 {
			t.Fatalf("expected FileIcon handler called for .app bundle")
		}
		if v.nativeIcons.Get(*appEntry) == nil {
			t.Fatalf("expected decoded app bitmap cached after WaitIdle")
		}
		if !tt.HasText(i18n.T(i18n.LangZH, i18n.KindApp)) {
			t.Fatalf("expected Application kind label rendered in grid")
		}
		saveSnapshot(t, tt, "app_icon_grid.png")

		// 切到列表视图验证同样渲染图标与「应用程序」类型
		state.SetViewMode(core.ViewList)
		tt.Frame()
		if !tt.HasText(i18n.T(i18n.LangZH, i18n.KindApp)) {
			t.Fatalf("expected Application kind label rendered in list")
		}
		saveSnapshot(t, tt, "app_icon_list.png")
	}
}

func TestExecutableNativeIconUsesInjectedHandler(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"setup.exe", "package.msi"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("MZ"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 注入真实 PNG 图标，验证 exe/msi 走与 .app 相同的异步解码与缓存路径。
	var iconBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.SetNRGBA(x, y, color.NRGBA{R: 52, G: 132, B: 245, A: 255})
		}
	}
	if err := png.Encode(&iconBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := iconBuf.Bytes()

	iconCalls := 0
	platform.SetFileIconHandler(func(path string, size int) ([]byte, error) {
		iconCalls++
		return pngBytes, nil
	})
	defer platform.SetFileIconHandler(nil)

	// 在 macOS 上临时模拟 Windows 的扩展名判定，覆盖同一条渲染与缓存路径。
	previous := usesNativeExecutableIcon
	usesNativeExecutableIcon = func(ext string) bool { return ext == "exe" || ext == "msi" }
	defer func() { usesNativeExecutableIcon = previous }()

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 列表视图首次渲染即投递异步加载；WaitIdle 后应拿到两张原生图标。
	v.nativeIcons.WaitIdle()
	tt.Frame()
	if iconCalls < 2 {
		t.Fatalf("expected FileIcon handler called for both exe and msi, got %d", iconCalls)
	}

	for _, name := range []string{"setup.exe", "package.msi"} {
		var entry *fsops.Entry
		for i := range state.ActivePane().Visible {
			if state.ActivePane().Visible[i].Name == name {
				entry = &state.ActivePane().Visible[i]
				break
			}
		}
		if entry == nil {
			t.Fatalf("expected %s in visible entries", name)
		}
		if entry.Kind != fsops.KindExecutable {
			t.Fatalf("expected %s recognized as KindExecutable, got %v", name, entry.Kind)
		}
		if v.nativeIcons.Get(*entry) == nil {
			t.Fatalf("expected decoded native bitmap cached for %s", name)
		}
	}

	// 网格视图下原生图标走早返回，不再叠加 EXE/MSI 扩展名角标，与 .app 保持一致。
	state.SetViewMode(core.ViewGrid)
	tt.Frame()
	if tt.HasText("EXE") || tt.HasText("MSI") {
		t.Fatalf("expected no extension badge for native executable icons")
	}
	saveSnapshot(t, tt, "windows_exec_icon_grid.png")
}

func TestTypeIconsSharedByExtensionAndSkipImages(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.html", "b.html", "report.pdf", "photo.png"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 注入真实 PNG，验证按扩展名共享缓存、图片走内置缩略图而非系统图标。
	var iconBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	if err := png.Encode(&iconBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := iconBuf.Bytes()

	var mu sync.Mutex
	typeCalls := map[string]int{}
	fileCalls := 0
	platform.SetTypeIconHandler(func(ext string, size int) ([]byte, error) {
		mu.Lock()
		typeCalls[ext]++
		mu.Unlock()
		return pngBytes, nil
	})
	defer platform.SetTypeIconHandler(nil)
	platform.SetFileIconHandler(func(path string, size int) ([]byte, error) {
		mu.Lock()
		fileCalls++
		mu.Unlock()
		return pngBytes, nil
	})
	defer platform.SetFileIconHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()
	v.nativeIcons.WaitIdle()
	tt.Frame()

	mu.Lock()
	htmlCalls, pdfCalls, pngCalls := typeCalls["html"], typeCalls["pdf"], typeCalls["png"]
	calls := len(typeCalls)
	fileCallsSeen := fileCalls
	mu.Unlock()

	// 两个 .html 共用一个扩展名缓存项；.png 不再请求系统图标（保留内置缩略图/图片查看器）。
	if htmlCalls != 1 || pdfCalls != 1 || pngCalls != 0 || calls != 2 {
		t.Fatalf("unexpected type icon calls: html=%d pdf=%d png=%d kinds=%d", htmlCalls, pdfCalls, pngCalls, calls)
	}
	if fileCallsSeen != 0 {
		t.Fatalf("expected no per-path icon calls for regular files, got %d", fileCallsSeen)
	}

	entries := state.ActivePane().Visible
	find := func(name string) fsops.Entry {
		for _, entry := range entries {
			if entry.Name == name {
				return entry
			}
		}
		t.Fatalf("expected %s in visible entries", name)
		return fsops.Entry{}
	}
	for _, name := range []string{"a.html", "b.html", "report.pdf"} {
		if v.nativeIcons.Get(find(name)) == nil {
			t.Fatalf("expected shared native bitmap cached for %s", name)
		}
	}
	if v.nativeIcons.Get(find("photo.png")) != nil {
		t.Fatalf("expected images to keep thumbnails instead of system icons")
	}

	// 模拟默认打开程序被更换：主动失效后应重新向系统取一次。
	v.nativeIcons.InvalidateTypeIcons()
	if v.nativeIcons.Get(find("a.html")) != nil {
		t.Fatalf("expected cache miss after invalidation")
	}
	v.nativeIcons.WaitIdle()
	if v.nativeIcons.Get(find("a.html")) == nil {
		t.Fatalf("expected reloaded bitmap after invalidation")
	}
	mu.Lock()
	htmlCalls = typeCalls["html"]
	mu.Unlock()
	if htmlCalls != 2 {
		t.Fatalf("expected html type icon requested twice after invalidation, got %d", htmlCalls)
	}

	// TTL 到期后先返回旧图标，同时在后台刷新，不出现占位闪烁。
	htmlEntry := find("a.html")
	v.nativeIcons.mu.Lock()
	if item := v.nativeIcons.items[nativeIconKey{ext: "html"}]; item != nil {
		item.loadedAt = time.Now().Add(-2 * typeIconTTL).UnixNano()
	}
	v.nativeIcons.mu.Unlock()
	if v.nativeIcons.Get(htmlEntry) == nil {
		t.Fatalf("expected stale bitmap to stay visible during TTL refresh")
	}
	v.nativeIcons.WaitIdle()
	mu.Lock()
	htmlCalls = typeCalls["html"]
	mu.Unlock()
	if htmlCalls != 3 {
		t.Fatalf("expected background refresh after TTL, got %d html calls", htmlCalls)
	}
}

func TestGenericTypeIconsFallBackToTabler(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"main.go", "config.json", "report.pdf"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// .go/.json 返回通用空白页（应回退 Tabler），.pdf 返回带专属图形的图标（应保留）。
	blank := genericDocumentPagePNG(t, 96)
	branded := brandedDocumentPagePNG(t, 96)
	platform.SetTypeIconHandler(func(ext string, size int) ([]byte, error) {
		if ext == "pdf" {
			return branded, nil
		}
		return blank, nil
	})
	defer platform.SetTypeIconHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()
	v.nativeIcons.WaitIdle()
	tt.Frame()

	find := func(name string) fsops.Entry {
		for _, entry := range state.ActivePane().Visible {
			if entry.Name == name {
				return entry
			}
		}
		t.Fatalf("expected %s in visible entries", name)
		return fsops.Entry{}
	}

	for _, name := range []string{"main.go", "config.json"} {
		entry := find(name)
		if v.nativeIcons.Get(entry) != nil {
			t.Fatalf("expected %s to fall back to the in-app icon", name)
		}
		if !v.nativeIcons.Unavailable(entry) {
			t.Fatalf("expected %s to be marked unavailable", name)
		}
	}
	if v.nativeIcons.Get(find("report.pdf")) == nil {
		t.Fatal("expected the branded pdf icon to be kept")
	}
	if v.nativeIcons.Unavailable(find("report.pdf")) {
		t.Fatal("expected the branded pdf icon not to be marked unavailable")
	}

	// 回退 Tabler 的条目在网格视图恢复扩展名角标，便于与文件类型对应。
	state.SetViewMode(core.ViewGrid)
	tt.Frame()
	if !tt.HasText("GO") || !tt.HasText("JSON") {
		t.Fatalf("expected extension badges restored for fallback icons")
	}
}

func TestSwitchTabRestoresGridFocusAndAccent(t *testing.T) {
	root, sub := makeSampleDir(t)
	tabADir := filepath.Join(root, "TabA")
	tabBDir := filepath.Join(root, "TabB")
	publicDir := filepath.Join(tabADir, "Public")
	otherDir := filepath.Join(tabBDir, "Other")
	for _, d := range []string{publicDir, otherDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(publicDir, "hello.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = sub

	state := core.NewAppStateWithPath(tabADir)
	state.SetViewMode(core.ViewGrid)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 1. 在 Tab A 网格视图选中 Public
	if err := tt.Click("Public"); err != nil {
		t.Fatalf("select Public in TabA: %v", err)
	}

	// 2. 新建 Tab B 进入 TabB 目录并选中 Other
	state.NewTab(tabBDir)
	state.WaitAllAsync()
	tt.Frame()
	if err := tt.Click("Other"); err != nil {
		t.Fatalf("select Other in TabB: %v", err)
	}

	// 3. 点击顶部 Tab A 切回 Tab A：网格应自动重获焦点（保持蓝色活跃选中态，而非失焦灰色）
	if err := tt.Click("TabA"); err != nil {
		t.Fatalf("switch back to TabA: %v", err)
	}
	tt.Frame()
	saveSnapshot(t, tt, "tab_switch_grid_focused_blue.png")

	// 4. 无需再次点击内容区，直接按回车应能立即进入 Public（证明焦点已自动回到网格）
	tt.Key(0, ui.KeyEnter)
	state.WaitAllAsync()
	tt.Frame()
	if state.ActivePane().Path != publicDir || !tt.HasText("hello.txt") {
		t.Fatalf("expected Enter after switching back to TabA to open Public (%q), got %q", publicDir, state.ActivePane().Path)
	}
}

func TestTabBarCloseNonLastTabNoPanic(t *testing.T) {
	root, _ := makeSampleDir(t)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 连续点击新建标签页按钮创建至 3 个标签页
	newTabLabel := i18n.T(i18n.LangZH, i18n.NewTab)
	for range 2 {
		if err := tt.Click(newTabLabel); err != nil {
			t.Fatalf("click new tab: %v", err)
		}
		state.WaitAllAsync()
		tt.Frame()
	}
	if len(state.Tabs) != 3 {
		t.Fatalf("expected 3 tabs, got %d", len(state.Tabs))
	}
	id1, id2, id3 := state.Tabs[0].ID, state.Tabs[1].ID, state.Tabs[2].ID

	// 点击首个（非末尾）标签页的关闭按钮，验证遍历期间不会因原地缩容触发 nil 指针崩溃
	closeTabLabel := i18n.T(i18n.LangZH, i18n.CloseTab)
	if err := tt.Click(closeTabLabel); err != nil {
		t.Fatalf("click first tab close button: %v", err)
	}
	tt.Frame()
	if len(state.Tabs) != 2 {
		t.Fatalf("expected 2 tabs after closing first tab, got %d", len(state.Tabs))
	}
	if state.Tabs[0].ID != id2 || state.Tabs[1].ID != id3 {
		t.Fatalf("expected remaining tabs [%d, %d], got [%d, %d]", id2, id3, state.Tabs[0].ID, state.Tabs[1].ID)
	}
	if state.Tabs[0].ID == id1 {
		t.Fatalf("expected first tab %d to be closed", id1)
	}

	// 再次关闭当前首个（非末尾）标签页，确保仅剩最后一个标签页且渲染正常
	if err := tt.Click(closeTabLabel); err != nil {
		t.Fatalf("click second tab close button: %v", err)
	}
	tt.Frame()
	if len(state.Tabs) != 1 || state.Tabs[0].ID != id3 {
		t.Fatalf("expected only last tab %d remaining, got %+v", id3, state.Tabs)
	}
}

func TestTabBarDragReorder(t *testing.T) {
	root := t.TempDir()
	dirs := make([]string, 0, 3)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		d := filepath.Join(root, name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, d)
	}

	state := core.NewAppStateWithPath(dirs[0])
	state.WaitAllAsync()
	state.NewTab(dirs[1])
	state.WaitAllAsync()
	state.NewTab(dirs[2])
	state.WaitAllAsync()
	ids := []int{state.Tabs[0].ID, state.Tabs[1].ID, state.Tabs[2].ID}
	activeBefore := state.ActiveTabID

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 把首个标签 alpha 拖到末尾 gamma 上：应占据目标位置（[alpha beta gamma] -> [beta gamma alpha]）
	first, ok := tt.Find("alpha")
	if !ok {
		t.Fatalf("find alpha tab")
	}
	last, ok := tt.Find("gamma")
	if !ok {
		t.Fatalf("find gamma tab")
	}
	x1, y1 := first.X+first.W/2, first.Y+first.H/2
	x2, y2 := last.X+last.W/2, last.Y+last.H/2
	tt.Press(x1, y1)
	tt.Frame()
	tt.Move(x1+10, y1+4)
	tt.Frame()
	tt.Move(x2, y2)
	tt.Frame()
	tt.Release(x2, y2)
	tt.Frame()
	tt.Frame()

	want := []int{ids[1], ids[2], ids[0]}
	if len(state.Tabs) != 3 {
		t.Fatalf("expected 3 tabs after drag, got %d", len(state.Tabs))
	}
	for i, id := range want {
		if state.Tabs[i].ID != id {
			t.Fatalf("after drag order = [%d %d %d], want %v", state.Tabs[0].ID, state.Tabs[1].ID, state.Tabs[2].ID, want)
		}
	}
	if state.ActiveTabID != activeBefore {
		t.Fatalf("drag reorder must not change active tab: got %d, want %d", state.ActiveTabID, activeBefore)
	}

	// 拖拽不吞点击：重排后点击非激活标签 beta 仍能正常切换
	if err := tt.Click("beta"); err != nil {
		t.Fatalf("click beta tab after drag: %v", err)
	}
	tt.Frame()
	if state.ActiveTabID != ids[1] {
		t.Fatalf("clicking beta after drag should activate it, got active %d want %d", state.ActiveTabID, ids[1])
	}
}

func TestTabMiddleClickAndContextMenu(t *testing.T) {
	root := t.TempDir()
	dirs := make([]string, 0, 3)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		d := filepath.Join(root, name)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, d)
	}

	state := core.NewAppStateWithPath(dirs[0])
	state.WaitAllAsync()
	state.NewTab(dirs[1])
	state.WaitAllAsync()
	state.NewTab(dirs[2])
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 1. 中键关闭非激活标签 beta（按下即触发，与侧边栏手势一致）
	rect, ok := tt.Find("beta")
	if !ok {
		t.Fatalf("find beta tab")
	}
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	tt.PressButton(2, cx, cy)
	tt.ReleaseButton(2, cx, cy)
	state.WaitAllAsync()
	tt.Frame()
	if len(state.Tabs) != 2 {
		t.Fatalf("middle click should close beta, got %d tabs", len(state.Tabs))
	}
	if got := tabDisplayTitle(state.Tabs[0], i18n.LangZH); got != "alpha" {
		t.Fatalf("expected first remaining tab alpha, got %q", got)
	}
	if got := tabDisplayTitle(state.Tabs[1], i18n.LangZH); got != "gamma" {
		t.Fatalf("expected second remaining tab gamma, got %q", got)
	}

	// 2. 右键 alpha 弹出标签菜单，包含关闭自身/左侧/右侧三项
	if err := tt.RightClick("alpha"); err != nil {
		t.Fatalf("right click alpha tab: %v", err)
	}
	lang := i18n.LangZH
	wantItems := []string{
		i18n.T(lang, i18n.CloseTab),
		i18n.T(lang, i18n.CloseLeftTabs),
		i18n.T(lang, i18n.CloseRightTabs),
	}
	menu := tt.Menu()
	for _, want := range wantItems {
		found := false
		for _, got := range menu {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("tab context menu missing %q, got %v", want, menu)
		}
	}

	// 3. 关闭 alpha 右侧的 gamma（当前激活页），激活权应回退到 alpha
	if err := tt.ChooseMenuItem(i18n.T(lang, i18n.CloseRightTabs)); err != nil {
		t.Fatalf("choose close right tabs: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if len(state.Tabs) != 1 || state.Tabs[0].ID != state.ActiveTabID {
		t.Fatalf("expected only anchor tab left active, got %d tabs", len(state.Tabs))
	}
	if got := tabDisplayTitle(state.ActiveTab(), i18n.LangZH); got != "alpha" {
		t.Fatalf("expected active tab alpha, got %q", got)
	}

	// 4. 最后一个标签页中键不关闭，保持至少 1 个标签页
	rect, ok = tt.Find("alpha")
	if !ok {
		t.Fatalf("find alpha tab after closing siblings")
	}
	cx, cy = rect.X+rect.W/2, rect.Y+rect.H/2
	tt.PressButton(2, cx, cy)
	tt.ReleaseButton(2, cx, cy)
	tt.Frame()
	if len(state.Tabs) != 1 {
		t.Fatalf("middle click must not close the last tab, got %d tabs", len(state.Tabs))
	}
}

func TestTabContextMenuDuplicate(t *testing.T) {
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	for _, d := range []string{alpha, beta} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	state := core.NewAppStateWithPath(alpha)
	state.WaitAllAsync()
	state.NewTab(beta)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 右键 alpha（非激活标签）→ 复制标签页：新标签应紧邻源标签右侧并激活
	if err := tt.RightClick("alpha"); err != nil {
		t.Fatalf("right click alpha tab: %v", err)
	}
	lang := i18n.LangZH
	if err := tt.ChooseMenuItem(i18n.T(lang, i18n.DuplicateTab)); err != nil {
		t.Fatalf("choose duplicate tab: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if len(state.Tabs) != 3 {
		t.Fatalf("expected 3 tabs after duplicate, got %d", len(state.Tabs))
	}
	dup := state.Tabs[1]
	if dup.ID != state.ActiveTabID {
		t.Fatalf("expected duplicated tab active, got %d", state.ActiveTabID)
	}
	if got := dup.Active().Path; got != alpha {
		t.Fatalf("duplicated tab path = %q, want %q", got, alpha)
	}
	if got := tabDisplayTitle(dup, lang); got != "alpha" {
		t.Fatalf("duplicated tab title = %q, want alpha", got)
	}
}

func TestTrashTabDisplayPermissionGuideAndVirtualRecycleBin(t *testing.T) {
	root, _ := makeSampleDir(t)

	// 场景 1：打开物理 .Trash 目录时，Tab 标题与面包屑均展示为语义化名称（废纸篓/回收站），而非 ".Trash"
	t.Run("trash-tab-and-breadcrumb-display", func(t *testing.T) {
		mockTrash := filepath.Join(t.TempDir(), ".Trash")
		if err := os.Mkdir(mockTrash, 0o755); err != nil {
			t.Fatal(err)
		}
		platform.SetTrashDirHandler(func() string { return mockTrash })
		defer platform.SetTrashDirHandler(nil)

		state := core.NewAppStateWithPath(root)
		state.WaitAllAsync()

		v := NewAppView(state, nil)
		tt := ui.NewTester(v.View, 1120, 720)
		tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
		tt.SetDark(false)
		tt.Frame()

		trashLabel := i18n.T(i18n.LangZH, i18n.Trash)
		if err := tt.Click(trashLabel); err != nil {
			t.Fatalf("click sidebar trash: %v", err)
		}
		state.WaitAllAsync()
		tt.Frame()

		if !state.ActivePane().IsTrash() {
			t.Fatalf("expected active pane in trash, got path=%q", state.ActivePane().Path)
		}
		if state.SidebarSelected != "trash" {
			t.Fatalf("expected SidebarSelected=trash, got %q", state.SidebarSelected)
		}
		if got := tabDisplayTitle(state.ActiveTab(), i18n.LangZH); got != trashLabel {
			t.Fatalf("expected tab title %q, got %q", trashLabel, got)
		}
		if tt.HasText(".Trash") {
			t.Fatalf("expected raw '.Trash' hidden from tab and breadcrumbs, got texts: %v", tt.Texts())
		}
		if !tt.HasText(i18n.T(i18n.LangZH, i18n.EmptyTrashDir)) {
			t.Fatalf("expected empty trash placeholder %q, got texts: %v", i18n.T(i18n.LangZH, i18n.EmptyTrashDir), tt.Texts())
		}
	})

	// 场景 2：macOS 读取 .Trash 遭遇权限拒绝时展示「完全磁盘访问权限」引导页，支持一键跳转系统设置与访达兜底
	if platform.SupportsFullDiskAccessSettings() && os.Geteuid() != 0 {
		t.Run("macos-trash-permission-guide", func(t *testing.T) {
			deniedTrash := filepath.Join(t.TempDir(), ".Trash")
			if err := os.Mkdir(deniedTrash, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(deniedTrash, 0o700) })

			platform.SetTrashDirHandler(func() string { return deniedTrash })
			defer platform.SetTrashDirHandler(nil)

			fdaClicked := false
			platform.SetOpenFullDiskAccessHandler(func() error {
				fdaClicked = true
				return nil
			})
			defer platform.SetOpenFullDiskAccessHandler(nil)

			extClicked := false
			platform.SetOpenTrashExternalHandler(func() error {
				extClicked = true
				return nil
			})
			defer platform.SetOpenTrashExternalHandler(nil)

			state := core.NewAppStateWithPath(root)
			state.WaitAllAsync()

			v := NewAppView(state, nil)
			tt := ui.NewTester(v.View, 1120, 720)
			tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
			tt.SetDark(false)
			tt.Frame()

			state.OpenTrash()
			state.WaitAllAsync()
			tt.Frame()

			if !state.ActivePane().ErrIsPermission {
				t.Fatalf("expected ErrIsPermission=true for chmod 000 trash dir, errMsg=%q", state.ActivePane().ErrMsg)
			}
			if !tt.HasText(i18n.T(i18n.LangZH, i18n.TrashPermTitle)) {
				t.Fatalf("expected permission guide title rendered, got texts: %v", tt.Texts())
			}
			saveSnapshot(t, tt, "trash_permission_guide.png")

			if err := tt.Click(i18n.T(i18n.LangZH, i18n.OpenSystemSettings)); err != nil {
				t.Fatalf("click open system settings: %v", err)
			}
			if !fdaClicked {
				t.Fatalf("expected OpenFullDiskAccessSettings handler invoked")
			}

			if err := tt.Click(i18n.T(i18n.LangZH, i18n.OpenInSystemTrash)); err != nil {
				t.Fatalf("click open in finder: %v", err)
			}
			if !extClicked {
				t.Fatalf("expected OpenTrashExternal handler invoked")
			}
		})
	}

	// 场景 3：Windows 虚拟回收站（zfm://trash）在应用内 Tab 聚合展示还原后的原始文件名，支持永久删除并清理配对 $I
	t.Run("windows-virtual-recycle-bin", func(t *testing.T) {
		binDir := filepath.Join(t.TempDir(), "$Recycle.Bin", "S-1-5-21-1001")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		rFile := filepath.Join(binDir, "$R123456.md")
		iFile := filepath.Join(binDir, "$I123456.md")
		if err := os.WriteFile(rFile, []byte("# plan"), 0o644); err != nil {
			t.Fatal(err)
		}
		u16 := append(utf16.Encode([]rune(`C:\Users\xiaoz\Desktop\项目计划.md`)), 0)
		meta := make([]byte, 28+len(u16)*2)
		binary.LittleEndian.PutUint64(meta[0:8], 2)
		binary.LittleEndian.PutUint64(meta[8:16], 1024)
		ft := (time.Now().Unix() + 11644473600) * 10_000_000
		binary.LittleEndian.PutUint64(meta[16:24], uint64(ft))
		binary.LittleEndian.PutUint32(meta[24:28], uint32(len(u16)))
		for i, ch := range u16 {
			binary.LittleEndian.PutUint16(meta[28+i*2:28+i*2+2], ch)
		}
		if err := os.WriteFile(iFile, meta, 0o644); err != nil {
			t.Fatal(err)
		}

		platform.SetTrashDirHandler(func() string { return platform.VirtualTrashPath })
		defer platform.SetTrashDirHandler(nil)
		fsops.SetRecycleBinDirsHandler(func() []string { return []string{binDir} })
		defer fsops.SetRecycleBinDirsHandler(nil)

		state := core.NewAppStateWithPath(root)
		state.WaitAllAsync()

		v := NewAppView(state, nil)
		tt := ui.NewTester(v.View, 1120, 720)
		tt.SetTitleBar(ui.TitleBar{Height: 42, Right: 138})
		tt.SetDark(false)
		tt.Frame()

		state.OpenTrash()
		state.WaitAllAsync()
		tt.Frame()

		if state.ActivePane().Path != platform.VirtualTrashPath {
			t.Fatalf("expected path=%q, got %q", platform.VirtualTrashPath, state.ActivePane().Path)
		}
		if !tt.HasText("项目计划.md") {
			t.Fatalf("expected restored original filename 项目计划.md in virtual recycle bin, got: %v", tt.Texts())
		}
		if state.GoUpCurrent() {
			t.Fatalf("expected GoUpCurrent disabled inside virtual recycle bin")
		}

		// 右键永久删除 -> 确认框应展示还原后的原名“项目计划.md”而非 $R123456.md
		if err := tt.RightClick("项目计划.md"); err != nil {
			t.Fatalf("right click recycled item: %v", err)
		}
		if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuDeletePerm)); err != nil {
			t.Fatalf("choose permanent delete: %v", err)
		}
		if !state.DeleteConfirmOpen {
			t.Fatalf("expected delete confirm modal open")
		}
		if len(state.DeleteConfirmNames) != 1 || state.DeleteConfirmNames[0] != "项目计划.md" {
			t.Fatalf("expected DeleteConfirmNames=[项目计划.md], got %+v", state.DeleteConfirmNames)
		}
		if err := tt.Click(i18n.T(i18n.LangZH, i18n.DeletePermanently)); err != nil {
			t.Fatalf("confirm permanent delete: %v", err)
		}
		state.WaitAllAsync()
		tt.Frame()

		if _, err := os.Stat(rFile); !os.IsNotExist(err) {
			t.Fatalf("expected $R file deleted")
		}
		if _, err := os.Stat(iFile); !os.IsNotExist(err) {
			t.Fatalf("expected companion $I file deleted")
		}
		if len(state.ActivePane().Visible) != 0 {
			t.Fatalf("expected virtual recycle bin refreshed to empty, got %+v", state.ActivePane().Visible)
		}
	})
}

func TestOpenInToolbarAndContextSubmenu(t *testing.T) {
	root, sub := makeSampleDir(t)

	available := []platform.OpenInTarget{
		platform.OpenTargetFileManager,
		platform.OpenTargetTerminal,
		platform.OpenTargetVSCode,
		platform.OpenTargetZed,
	}
	platform.SetOpenInTargetsHandler(func() []platform.OpenInTarget {
		return available
	})
	defer platform.SetOpenInTargetsHandler(nil)

	type openCall struct {
		target platform.OpenInTarget
		dir    string
	}
	var calls []openCall
	platform.SetOpenDirInHandler(func(target platform.OpenInTarget, dirPath string) error {
		calls = append(calls, openCall{target: target, dir: dirPath})
		return nil
	})
	defer platform.SetOpenDirInHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 1. 点击工具栏右侧「在…中打开」按钮，分别触发访达/资源管理器、终端、VS Code、Zed
	openInLabel := i18n.T(i18n.LangZH, i18n.OpenIn)
	checks := []struct {
		key    i18n.Key
		target platform.OpenInTarget
	}{
		{i18n.OpenInFileManager, platform.OpenTargetFileManager},
		{i18n.OpenInTerminal, platform.OpenTargetTerminal},
		{i18n.OpenInVSCode, platform.OpenTargetVSCode},
		{i18n.OpenInZed, platform.OpenTargetZed},
	}
	for i, chk := range checks {
		if err := tt.Click(openInLabel); err != nil {
			t.Fatalf("click toolbar open-in button: %v", err)
		}
		if i == 0 {
			saveSnapshot(t, tt, "open_in_toolbar_popover.png")
		}
		if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, chk.key)); err != nil {
			t.Fatalf("choose %q from toolbar popover: %v", i18n.T(i18n.LangZH, chk.key), err)
		}
		state.WaitAllAsync()
		tt.Frame()
		last := calls[len(calls)-1]
		if last.target != chk.target || last.dir != root {
			t.Fatalf("unexpected open call: got %+v, want target=%v dir=%q", last, chk.target, root)
		}
	}

	// 2. 右键子文件夹 "internal" -> 「在…中打开」子菜单 -> 选择 VS Code 应以子文件夹路径启动
	if err := tt.RightClick("internal"); err != nil {
		t.Fatalf("right click internal folder: %v", err)
	}
	if err := tt.ChooseMenuItem(openInLabel, i18n.T(i18n.LangZH, i18n.AppVSCode)); err != nil {
		t.Fatalf("choose VS Code from folder submenu: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	last := calls[len(calls)-1]
	if last.target != platform.OpenTargetVSCode || last.dir != sub {
		t.Fatalf("expected VS Code opened with sub folder %q, got %+v", sub, last)
	}

	// 3. 若本机未安装 Zed，则菜单中不展示 Zed 项
	available = []platform.OpenInTarget{
		platform.OpenTargetFileManager,
		platform.OpenTargetTerminal,
		platform.OpenTargetVSCode,
	}
	state.RefreshOpenInTargetsAsync()
	state.WaitAllAsync()
	tt.Frame()

	if err := tt.Click(openInLabel); err != nil {
		t.Fatalf("reopen toolbar open-in popover: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.OpenInZed)); err == nil {
		t.Fatalf("expected Zed hidden when not detected on host")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 4. 在虚拟回收站（zfm://trash）内仅展示系统文件管理器入口并调用外部回收站打开
	extCalled := false
	platform.SetOpenTrashExternalHandler(func() error {
		extCalled = true
		return nil
	})
	defer platform.SetOpenTrashExternalHandler(nil)

	platform.SetTrashDirHandler(func() string { return platform.VirtualTrashPath })
	defer platform.SetTrashDirHandler(nil)
	fsops.SetRecycleBinDirsHandler(func() []string { return nil })
	defer fsops.SetRecycleBinDirsHandler(nil)

	state.OpenTrash()
	state.WaitAllAsync()
	tt.Frame()

	if err := tt.Click(openInLabel); err != nil {
		t.Fatalf("click toolbar open-in in virtual trash: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.OpenInTerminal)); err == nil {
		t.Fatalf("expected Terminal hidden inside virtual trash")
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.OpenInFileManager)); err != nil {
		t.Fatalf("choose FileManager inside virtual trash: %v", err)
	}
	if !extCalled {
		t.Fatalf("expected OpenTrashExternal invoked inside virtual trash")
	}
}

func TestOpenWithAndCopyPathContextMenu(t *testing.T) {
	root, _ := makeSampleDir(t)

	mockApps := []platform.InstalledApp{
		{Name: "Visual Studio Code", ID: "com.microsoft.VSCode", Path: "/Applications/Visual Studio Code.app"},
		{Name: "Zed", ID: "dev.zed.Zed", Path: "/Applications/Zed.app"},
		{Name: "预览", ID: "com.apple.Preview", Path: "/System/Applications/Preview.app"},
		{Name: "文本编辑", ID: "com.apple.TextEdit", Path: "/System/Applications/TextEdit.app"},
	}
	platform.SetInstalledAppsHandler(func() ([]platform.InstalledApp, error) {
		return mockApps, nil
	})
	defer platform.SetInstalledAppsHandler(nil)
	// 本测试覆盖规则推荐分支，显式返回未启用按文件查询，确保结果不受运行环境本机软件差异影响。
	platform.SetOpenWithAppsForFileHandler(func(string) ([]platform.InstalledApp, bool, error) {
		return nil, false, nil
	})
	defer platform.SetOpenWithAppsForFileHandler(nil)

	var openedFile, openedApp string
	platform.SetOpenWithAppHandler(func(filePath, appPath string) error {
		openedFile = filePath
		openedApp = appPath
		return nil
	})
	defer platform.SetOpenWithAppHandler(nil)

	pickCalled := false
	platform.SetPickOpenWithAppHandler(func(title string) (string, error) {
		pickCalled = true
		return "/Applications/Nova.app", nil
	})
	defer platform.SetPickOpenWithAppHandler(nil)

	var copiedPath string
	platform.SetClipboardTextHandler(func(text string) error {
		copiedPath = text
		return nil
	})
	defer platform.SetClipboardTextHandler(nil)

	// 注入模拟 32px PNG 图标与菜单图标构造器，验证菜单图标异步预热并缓存成功
	var iconBuf bytes.Buffer
	iconImg := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	if err := png.Encode(&iconBuf, iconImg); err != nil {
		t.Fatal(err)
	}
	menuPNG := iconBuf.Bytes()
	platform.SetFileIconHandler(func(path string, size int) ([]byte, error) {
		return menuPNG, nil
	})
	defer platform.SetFileIconHandler(nil)

	builtMenuIcons := 0
	SetMenuIconBuilder(func(data []byte) (ui.MenuIcon, error) {
		builtMenuIcons++
		return nil, nil
	})
	defer SetMenuIconBuilder(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()
	v.menuIcons.WaitIdle()
	if builtMenuIcons == 0 {
		t.Fatalf("expected menu icons prefetched in background for Open With / Open In menus")
	}

	mainPath := filepath.Join(root, "main.go")
	readmePath := filepath.Join(root, "README.md")
	imgPath := filepath.Join(root, "architecture.png")

	// 1. 右键 main.go -> 「复制路径」静默写入完整绝对路径（不弹 Toast）
	if err := tt.RightClick("main.go"); err != nil {
		t.Fatalf("right click main.go: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuCopyPath)); err != nil {
		t.Fatalf("choose copy path: %v", err)
	}
	if copiedPath != mainPath {
		t.Fatalf("copied path = %q, want %q", copiedPath, mainPath)
	}
	if toasts := state.DrainToasts(); len(toasts) != 0 {
		t.Fatalf("expected no toast after Copy Path, got %+v", toasts)
	}

	// 2. 选中 README.md 按快捷键（macOS Opt+Cmd+C / Windows Ctrl+Shift+C）复制完整路径
	if err := tt.Click("README.md"); err != nil {
		t.Fatalf("click README.md: %v", err)
	}
	cpMod, cpKey := copyPathShortcut()
	tt.Key(cpMod, cpKey)
	if copiedPath != readmePath {
		t.Fatalf("shortcut copied path = %q, want %q", copiedPath, readmePath)
	}

	// 3. macOS 下验证「打开方式」子菜单推荐应用与「其他…」原生应用选择器
	if !platform.SupportsSystemOpenWithDialog() {
		openWithLabel := i18n.T(i18n.LangZH, i18n.MenuOpenWith)

		// 右键 main.go -> 打开方式 -> Visual Studio Code
		if err := tt.RightClick("main.go"); err != nil {
			t.Fatalf("right click main.go for open with: %v", err)
		}
		if err := tt.ChooseMenuItem(openWithLabel, "Visual Studio Code"); err != nil {
			t.Fatalf("choose VS Code from Open With submenu: %v", err)
		}
		state.WaitAllAsync()
		if openedFile != mainPath || openedApp != "/Applications/Visual Studio Code.app" {
			t.Fatalf("unexpected OpenWithApp call: file=%q app=%q", openedFile, openedApp)
		}

		// 右键 architecture.png -> 打开方式 -> 预览
		if err := tt.RightClick("architecture.png"); err != nil {
			t.Fatalf("right click architecture.png: %v", err)
		}
		if err := tt.ChooseMenuItem(openWithLabel, "预览"); err != nil {
			t.Fatalf("choose Preview for png: %v", err)
		}
		state.WaitAllAsync()
		if openedFile != imgPath || openedApp != "/System/Applications/Preview.app" {
			t.Fatalf("unexpected OpenWithApp call for png: file=%q app=%q", openedFile, openedApp)
		}

		// 右键 main.go -> 打开方式 -> 其他… -> 使用选择器返回的 App 打开
		if err := tt.RightClick("main.go"); err != nil {
			t.Fatalf("right click main.go for open with other: %v", err)
		}
		if err := tt.ChooseMenuItem(openWithLabel, i18n.T(i18n.LangZH, i18n.MenuOpenWithOther)); err != nil {
			t.Fatalf("choose Other from Open With submenu: %v", err)
		}
		state.WaitAllAsync()
		if !pickCalled || openedFile != mainPath || openedApp != "/Applications/Nova.app" {
			t.Fatalf("expected picker invoked and opened with Nova.app, pick=%v file=%q app=%q", pickCalled, openedFile, openedApp)
		}
	}
}

func TestContextMenuOpenWithSystemAppsAndDefaultLabel(t *testing.T) {
	if platform.SupportsSystemOpenWithDialog() {
		t.Skip("macOS/Linux submenu test only")
	}
	root := t.TempDir()
	pdfPath := filepath.Join(root, "report.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	platform.SetOpenWithAppsForFileHandler(func(p string) ([]platform.InstalledApp, bool, error) {
		if p == pdfPath {
			return []platform.InstalledApp{
				{Name: "WPS Office", ID: "com.kingsoft.wpsoffice.mac", Path: "/Applications/WPS Office.app", IsDefault: true},
				{Name: "UPDF", ID: "com.superace.updf.mac", Path: "/Applications/UPDF.app"},
				{Name: "预览", ID: "com.apple.Preview", Path: "/System/Applications/Preview.app"},
			}, true, nil
		}
		return nil, true, nil
	})
	defer platform.SetOpenWithAppsForFileHandler(nil)

	var openedFile, openedApp string
	platform.SetOpenWithAppHandler(func(filePath, appPath string) error {
		openedFile = filePath
		openedApp = appPath
		return nil
	})
	defer platform.SetOpenWithAppHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	openWithLabel := i18n.T(i18n.LangZH, i18n.MenuOpenWith)
	defaultLabel := "WPS Office" + i18n.T(i18n.LangZH, i18n.MenuOpenWithDefaultSuffix)

	// 1. 默认应用应展示 "WPS Office (默认)" 并可直接触发打开
	if err := tt.RightClick("report.pdf"); err != nil {
		t.Fatalf("right click report.pdf: %v", err)
	}
	if err := tt.ChooseMenuItem(openWithLabel, defaultLabel); err != nil {
		t.Fatalf("choose default app %q: %v", defaultLabel, err)
	}
	state.WaitAllAsync()
	if openedFile != pdfPath || openedApp != "/Applications/WPS Office.app" {
		t.Fatalf("expected opened with WPS Office, got file=%q app=%q", openedFile, openedApp)
	}

	// 2. 非白名单第三方应用（如 UPDF）也应出现在子菜单中并可用
	if err := tt.RightClick("report.pdf"); err != nil {
		t.Fatalf("right click report.pdf for UPDF: %v", err)
	}
	if err := tt.ChooseMenuItem(openWithLabel, "UPDF"); err != nil {
		t.Fatalf("choose UPDF from Open With submenu: %v", err)
	}
	state.WaitAllAsync()
	if openedFile != pdfPath || openedApp != "/Applications/UPDF.app" {
		t.Fatalf("expected opened with UPDF, got file=%q app=%q", openedFile, openedApp)
	}
}

func TestRightClickHighlightsTargetBeforeMenuOpens(t *testing.T) {
	root, _ := makeSampleDir(t)
	mainPath := filepath.Join(root, "main.go")
	readmePath := filepath.Join(root, "README.md")

	// 检测目标矩形区域是否包含蓝色选中高亮像素（蓝通道明显高于红通道）
	hasBlueAccent := func(img *image.RGBA, rect ui.Rect) bool {
		x0, y0 := int(rect.X), int(rect.Y)
		x1, y1 := int(rect.X+rect.W), int(rect.Y+rect.H)
		b := img.Bounds()
		if x0 < b.Min.X {
			x0 = b.Min.X
		}
		if y0 < b.Min.Y {
			y0 = b.Min.Y
		}
		if x1 > b.Max.X {
			x1 = b.Max.X
		}
		if y1 > b.Max.Y {
			y1 = b.Max.Y
		}
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				px := img.RGBAAt(x, y)
				if int(px.B)-int(px.R) >= 18 {
					return true
				}
			}
		}
		return false
	}

	for _, tc := range []struct {
		name     string
		mode     core.ViewMode
		snapshot string
	}{
		{name: "list-view", mode: core.ViewList, snapshot: "right_click_list_highlight.png"},
		{name: "grid-view", mode: core.ViewGrid, snapshot: "right_click_grid_highlight.png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := core.NewAppStateWithPath(root)
			state.SetViewMode(tc.mode)
			state.WaitAllAsync()

			v := NewAppView(state, nil)
			tt := ui.NewTester(v.View, 1120, 720)
			tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
			tt.SetDark(false)
			tt.Frame()

			pv := v.paneViewFor(state.ActivePane())

			// 1. 左键选中 main.go（文件 A）
			if err := tt.Click("main.go"); err != nil {
				t.Fatalf("click main.go: %v", err)
			}
			if !pv.selection.Has(mainPath) || pv.selection.Len() != 1 {
				t.Fatalf("expected only main.go selected, len=%d", pv.selection.Len())
			}

			// 2. 直接右键 README.md（文件 B，不先左键点击 B）
			if err := tt.RightClick("README.md"); err != nil {
				t.Fatalf("right click README.md: %v", err)
			}
			saveSnapshot(t, tt, tc.snapshot)

			// 菜单弹出当帧（无需额外 Frame）就应已切换为仅选中 README.md，且像素级已高亮 B、取消 A 高亮
			if !pv.selection.Has(readmePath) || pv.selection.Has(mainPath) || pv.selection.Len() != 1 {
				t.Fatalf("expected right-click switched selection to README.md only, hasMain=%v hasReadme=%v len=%d",
					pv.selection.Has(mainPath), pv.selection.Has(readmePath), pv.selection.Len())
			}
			if len(tt.Menu()) == 0 {
				t.Fatalf("expected context menu opened for README.md")
			}

			img := tt.Image()
			readmeRect, ok := tt.Find("README.md")
			if !ok {
				t.Fatalf("expected README.md rect")
			}
			if !hasBlueAccent(img, readmeRect) {
				t.Fatalf("expected README.md highlighted with accent color on the frame menu opens")
			}
			tt.CloseMenu()

			// 3. 多选 main.go + README.md 后右键其中已选中的 README.md，应保留全部多选集合
			pv.selection.Add(mainPath)
			tt.Frame()
			if err := tt.RightClick("README.md"); err != nil {
				t.Fatalf("right click already-selected README.md: %v", err)
			}
			if pv.selection.Len() != 2 || !pv.selection.Has(mainPath) || !pv.selection.Has(readmePath) {
				t.Fatalf("expected multi-selection preserved on right-click of selected item, len=%d", pv.selection.Len())
			}
			tt.CloseMenu()
		})
	}
}

func TestFineGrainedFileKindsAndGridBadges(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs_folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := []string{
		"manual.pdf",
		"notes.md",
		"metrics.csv",
		"budget.xlsx",
		"report.docx",
		"slides.pptx",
		"readme.txt",
		"main.go",
		"config.yaml",
		"setup.exe",
		"release.dmg",
		"bundle.zip",
		"movie.mp4",
		"audio.mp3",
		"custom.superlongext",
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte("data"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	// 校验所有细分类图标均可正常解析并缓存
	for kind := fsops.KindFolder; kind <= fsops.KindFile; kind++ {
		if svg := icons.Get(entryIcon(kind)); svg == nil {
			t.Fatalf("expected valid svg icon for kind %v", kind)
		}
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1180, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()
	saveSnapshot(t, tt, "kinds_list_dark.png")

	// 1. 列表视图展示细分类型标签
	wantListLabels := []i18n.Key{
		i18n.KindPDF,
		i18n.KindMarkdown,
		i18n.KindSpreadsheet,
		i18n.KindDoc,
		i18n.KindPresentation,
		i18n.KindText,
		i18n.KindCode,
		i18n.KindConfig,
		i18n.KindExecutable,
		i18n.KindDiskImage,
		i18n.KindArchive,
		i18n.KindVideo,
		i18n.KindAudio,
	}
	for _, key := range wantListLabels {
		label := i18n.T(i18n.LangZH, key)
		if !tt.HasText(label) {
			t.Fatalf("expected detailed list to display kind label %q", label)
		}
	}

	// 2. 切换到网格视图：普通短后缀文件显示极简大写角标，超长后缀不显示角标
	state.SetViewMode(core.ViewGrid)
	tt.Frame()
	saveSnapshot(t, tt, "kinds_grid_dark.png")
	for _, badge := range []string{"PDF", "MD", "CSV", "XLSX", "DOCX", "PPTX", "TXT", "GO", "YAML", "EXE", "DMG", "ZIP", "MP4", "MP3"} {
		if !tt.HasText(badge) {
			t.Fatalf("expected grid view to render extension badge %q", badge)
		}
	}
	if tt.HasText("SUPERLONGEXT") {
		t.Fatalf("expected overly long extension badge to be omitted")
	}

	// 3. 亮色模式网格视图快照
	tt.SetDark(false)
	tt.Frame()
	saveSnapshot(t, tt, "kinds_grid_light.png")
}

func TestAppViewPathAutocomplete(t *testing.T) {
	root := t.TempDir()
	cur := filepath.Join(root, "cur")
	cmd := filepath.Join(root, "zz-cmd")
	for _, dir := range []string{cur, cmd} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cur, "note.md"), []byte("# hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(cur)
	state.WaitAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 进入路径编辑：下拉候选应来自当前目录已加载的内存快照
	tt.Key(ui.Cmd, ui.KeyL)
	if !state.ActivePane().EditingPath {
		t.Fatalf("expected EditingPath=true after Cmd+L")
	}
	tt.Frame()
	// 当前目录下只有 note.md（文件）→ 没有可补全的子目录
	if len(state.ActivePane().Suggestions) != 0 {
		t.Fatalf("expected no subdir suggestions for %q, got %+v", cur, state.ActivePane().Suggestions)
	}

	// 2. 输入父目录前缀：候选由后台轻量扫描补齐
	sep := string(filepath.Separator)
	tt.Type(root + sep + "zz")
	tt.Frame()
	state.WaitAsync()
	tt.Frame()
	if !tt.HasText("zz-cmd") {
		t.Fatalf("expected dropdown to show zz-cmd, texts=%v", tt.Texts())
	}
	saveSnapshot(t, tt, "path_autocomplete_open.png")

	// 3. 点击候选即时跳转，路径编辑随之结束
	if err := tt.Click("zz-cmd"); err != nil {
		t.Fatalf("click suggestion: %v", err)
	}
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != cmd {
		t.Fatalf("expected navigate to %q, got %q", cmd, state.ActivePane().Path)
	}
	if state.ActivePane().EditingPath {
		t.Fatalf("expected path editing closed after choosing suggestion")
	}

	// 4. 候选点击后不得误触发外部点击取消逻辑：重新进入编辑并输入完整路径仍可回车跳转
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	tt.Type(root)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != root {
		t.Fatalf("expected Enter to navigate to typed path, got %q", state.ActivePane().Path)
	}

	// 5. 键盘路径：↓ 打开下拉并高亮首项，Enter 直接选中进入
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	if got := state.ActivePane().Suggestions; len(got) != 2 || got[0] != "cur" || got[1] != "zz-cmd" {
		t.Fatalf("expected current dir subdirs in dropdown, got %+v", got)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	state.WaitAsync()
	tt.Frame()
	if state.ActivePane().Path != cur {
		t.Fatalf("expected keyboard selection to enter %q, got %q", cur, state.ActivePane().Path)
	}
	saveSnapshot(t, tt, "path_autocomplete.png")
}

func TestAppViewPathAutocompleteHoverPausedWhileScrolling(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 14; i++ {
		if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("folder-%02d-long-name", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAsync()
	// 过滤掉文件列表里的同名目录，让后文的文本/像素定位只命中下拉候选行
	state.SetSearchQuery("no-such-entry")

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1000, 700)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 打开路径编辑并按下 ↓ 展开下拉（首项高亮），再把指针悬停到第 5 行
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	row, ok := tt.Find("folder-04-long-name")
	if !ok {
		t.Fatalf("expected dropdown row, texts=%v", tt.Texts())
	}
	cx, cy := row.X+row.W+24, row.Y+row.H/2
	tt.Move(cx, cy)
	tt.Frame()

	// 悬停行右侧是纯色背景条，取样作为“悬停底色”基准
	ref := tt.Image().RGBAAt(int(cx), int(cy))
	hasHoverFill := func() bool {
		img := tt.Image()
		x := int(cx)
		y0, y1 := int(row.Y)-60, int(row.Y)+240
		b := img.Bounds()
		if y0 < b.Min.Y {
			y0 = b.Min.Y
		}
		if y1 > b.Max.Y {
			y1 = b.Max.Y
		}
		for y := y0; y < y1; y++ {
			if img.RGBAAt(x, y) == ref {
				return true
			}
		}
		return false
	}
	if !hasHoverFill() {
		t.Fatalf("expected hover background before scrolling")
	}
	saveSnapshot(t, tt, "path_autocomplete_hover.png")

	// 滚动过程中不得再绘制悬停底色，避免内容从静止指针下经过时背景条逐帧跳变
	tt.Wheel(cx, cy, 0, 40)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if hasHoverFill() {
		t.Fatalf("hover background painted while the dropdown scrolls")
	}

	// 静默期结束后自动恢复高亮
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	if !hasHoverFill() {
		t.Fatalf("hover background not restored after scrolling stopped")
	}
	saveSnapshot(t, tt, "path_autocomplete_scroll.png")
}

func TestSplitPaneUIInteractionsAndToolbarStatusBarReuse(t *testing.T) {
	root, sub := makeSampleDir(t)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1240, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 1. 点击顶栏「左右分栏」按钮开启双栏
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.SplitView)); err != nil {
		t.Fatalf("click split toggle: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if !state.IsSplit() || state.ActiveTab().ActivePane != 1 {
		t.Fatalf("expected split view open with right pane active")
	}

	// 2. 右栏导航进入 sub 目录，验证左右两栏同时渲染各自文件，且共享底栏显示「右栏」
	state.NavigateCurrent(sub)
	state.WaitAllAsync()
	tt.Frame()

	if !tt.HasText("main.go") || !tt.HasText("state.go") {
		t.Fatalf("expected both left (main.go) and right (state.go) visible simultaneously, got: %v", tt.Texts())
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.RightPane)) {
		t.Fatalf("expected active right pane indicator in toolbar/status bar, got: %v", tt.Texts())
	}
	saveSnapshot(t, tt, "split_pane_dark_list.png")

	// 3. 点击非激活的左栏文件条目，验证自动切换焦点到左栏并刷新共享底栏为「左栏」
	if err := tt.Click("main.go"); err != nil {
		t.Fatalf("click left pane row main.go: %v", err)
	}
	tt.Frame()
	if state.ActiveTab().ActivePane != 0 {
		t.Fatalf("expected clicking left pane row to activate pane 0, got %d", state.ActiveTab().ActivePane)
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.LeftPane)) {
		t.Fatalf("expected status bar updated to left pane, got: %v", tt.Texts())
	}

	// 4. 在左栏设置过滤关键字，切回右栏后左栏面板头应展示过滤提示，右栏列表不受影响
	state.SetSearchQuery("README")
	tt.Frame()
	if !tt.HasText("README.md") || tt.HasText("main.go") {
		t.Fatalf("expected left pane filtered to README.md")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBackslash)
	tt.Frame()
	if state.ActiveTab().ActivePane != 1 {
		t.Fatalf("expected Cmd+Shift+\\ to switch active pane to 1, got %d", state.ActiveTab().ActivePane)
	}
	if !tt.HasText("state.go") || !tt.HasText("README") {
		t.Fatalf("expected right pane intact and inactive left filter badge visible, got: %v", tt.Texts())
	}

	// 5. 切换侧边栏折叠与网格视图，确保双栏在两种视图下无崩溃且可正常渲染
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ToggleSidebar)); err != nil {
		t.Fatalf("click toggle sidebar: %v", err)
	}
	tt.Frame()
	if !v.sidebarCollapsed {
		t.Fatalf("expected sidebar collapsed")
	}

	state.SetViewMode(core.ViewGrid)
	tt.Frame()
	if !tt.HasText("state.go") || !tt.HasText("README.md") {
		t.Fatalf("expected both panes rendered in grid mode, got: %v", tt.Texts())
	}
	saveSnapshot(t, tt, "split_pane_dark_grid_collapsed.png")

	// 展开侧边栏并按 Cmd+\ 关闭分栏（应保留当前激活的右栏 sub）
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ToggleSidebar)); err != nil {
		t.Fatalf("click expand sidebar: %v", err)
	}
	tt.Frame()
	if v.sidebarCollapsed {
		t.Fatalf("expected sidebar expanded")
	}

	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Frame()
	if state.IsSplit() {
		t.Fatalf("expected Cmd+\\ to close split view")
	}
	if state.ActivePane().Path != sub {
		t.Fatalf("expected active pane (%q) kept after closing split, got %q", sub, state.ActivePane().Path)
	}
}

func TestPasteAutoSelectToastConflictModalAndHeaderAlignment(t *testing.T) {
	root, sub := makeSampleDir(t)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	state.ToggleSplit()
	state.NavigateCurrent(sub)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1240, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 1. 验证面板头内路径输入框与右侧关闭按钮高度完全齐平（26px）
	state.StartEditPathPane(0)
	tt.Frame()
	if inputRect, ok := tt.Find(i18n.T(i18n.LangZH, i18n.PathPlaceholder)); !ok {
		t.Fatalf("expected path editor input visible")
	} else if closeRect, ok := tt.Find(i18n.T(i18n.LangZH, i18n.ClosePane)); !ok {
		t.Fatalf("expected close pane button visible")
	} else if inputRect.H != closeRect.H {
		t.Fatalf("expected path input height (%.1f) == close button height (%.1f)", inputRect.H, closeRect.H)
	}
	saveSnapshot(t, tt, "split_pane_header_aligned_light.png")
	state.CancelEditPath()
	state.SetActivePane(1)
	tt.Frame()

	// 2. 从左栏复制 main.go 并粘贴到右栏：验证右栏自动高亮选中新文件且状态栏显示「已选 1 项」+ 弹出粘贴完成 Toast
	srcMain := filepath.Join(root, "main.go")
	dstMain := filepath.Join(sub, "main.go")
	state.CopyPaths([]string{srcMain})
	_ = state.DrainToasts()
	state.PasteIntoCurrent()
	state.WaitAllAsync()
	tt.Frame()

	rightPV := v.paneViewFor(state.ActivePane())
	if !rightPV.selection.Has(dstMain) {
		t.Fatalf("expected pasted file %q automatically selected in right pane", dstMain)
	}
	if !tt.HasText(fmt.Sprintf(i18n.T(i18n.LangZH, i18n.ToastPasted), "main.go")) {
		t.Fatalf("expected paste success toast rendered, texts=%v", tt.Texts())
	}
	if !tt.HasText("已选 1 项") {
		t.Fatalf("expected status bar to reflect selected pasted file, texts=%v", tt.Texts())
	}

	// 3. 再次跨目录粘贴同名 main.go：弹出汇总冲突确认框，点击「保留两者」生成 main 2.go 并自动选中
	state.PasteIntoCurrent()
	state.WaitAllAsync()
	tt.Frame()

	if !state.TransferConflict.Open {
		t.Fatalf("expected conflict modal open on duplicate cross-dir paste")
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.ConflictTitle)) || !tt.HasText(i18n.T(i18n.LangZH, i18n.ConflictKeepBoth)) || !tt.HasText(i18n.T(i18n.LangZH, i18n.ConflictReplace)) {
		t.Fatalf("expected conflict modal buttons rendered, texts=%v", tt.Texts())
	}
	saveSnapshot(t, tt, "paste_conflict_modal_light.png")

	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ConflictKeepBoth)); err != nil {
		t.Fatalf("click Keep Both: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()

	dupMain := filepath.Join(sub, "main 2.go")
	if _, err := os.Stat(dupMain); err != nil {
		t.Fatalf("expected main 2.go created after Keep Both: %v", err)
	}
	if !rightPV.selection.Has(dupMain) {
		t.Fatalf("expected newly created %q selected after Keep Both", dupMain)
	}
}

// menuHasLabel 判断无头测试暴露的菜单标签列表（"-" 为分隔线）中是否包含指定菜单项。
func menuHasLabel(items []string, want string) bool {
	for _, it := range items {
		if it == want {
			return true
		}
	}
	return false
}

// TestEntryContextMenuNewItems 验证详细列表被条目填满、不存在可右键空白时，
// 条目右键菜单仍提供「新建文件夹 / 新建文件」入口；虚拟回收站内不提供。
func TestEntryContextMenuNewItems(t *testing.T) {
	newFolderLabel := i18n.T(i18n.LangZH, i18n.NewFolder)
	newFileLabel := i18n.T(i18n.LangZH, i18n.NewFile)

	t.Run("full-list-row-menu", func(t *testing.T) {
		root := t.TempDir()
		// 40 行 × 36px 已超过 720px 窗口的列表可视高度，复现“列表铺满、没有空白区域”的场景
		for i := 0; i < 40; i++ {
			name := fmt.Sprintf("file-%02d.txt", i)
			if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		state := core.NewAppStateWithPath(root)
		state.WaitAllAsync()

		v := NewAppView(state, nil)
		tt := ui.NewTester(v.View, 1120, 720)
		tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
		tt.SetDark(false)
		tt.Frame()

		// 默认按修改时间倒序，最后创建的 file-39 始终位于首行可视区
		if err := tt.RightClick("file-39.txt"); err != nil {
			t.Fatalf("right click row: %v", err)
		}
		menu := tt.Menu()
		if !menuHasLabel(menu, newFolderLabel) || !menuHasLabel(menu, newFileLabel) {
			t.Fatalf("expected new folder/file items in row menu, got: %v", menu)
		}
		if !menuHasLabel(menu, i18n.T(i18n.LangZH, i18n.MenuOpen)) {
			t.Fatalf("expected entry actions kept in row menu, got: %v", menu)
		}

		if err := tt.ChooseMenuItem(newFolderLabel); err != nil {
			t.Fatalf("choose new folder from row menu: %v", err)
		}
		state.WaitAllAsync()
		tt.Frame()
		if state.ActivePane().RenamingPath == "" {
			t.Fatalf("expected inline rename after creating folder from row menu")
		}
		tt.Type("row-menu-folder")
		tt.Key(0, ui.KeyEnter)
		state.WaitAllAsync()
		tt.Frame()
		if _, err := os.Stat(filepath.Join(root, "row-menu-folder")); err != nil {
			t.Fatalf("expected folder created from row menu: %v", err)
		}
	})

	t.Run("virtual-trash-offers-none", func(t *testing.T) {
		binDir := filepath.Join(t.TempDir(), "$Recycle.Bin", "S-1-5-21-1001")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		rFile := filepath.Join(binDir, "$R123456.md")
		iFile := filepath.Join(binDir, "$I123456.md")
		if err := os.WriteFile(rFile, []byte("# plan"), 0o644); err != nil {
			t.Fatal(err)
		}
		u16 := append(utf16.Encode([]rune(`C:\Users\xiaoz\Desktop\项目计划.md`)), 0)
		meta := make([]byte, 28+len(u16)*2)
		binary.LittleEndian.PutUint64(meta[0:8], 2)
		binary.LittleEndian.PutUint64(meta[8:16], 1024)
		ft := (time.Now().Unix() + 11644473600) * 10_000_000
		binary.LittleEndian.PutUint64(meta[16:24], uint64(ft))
		binary.LittleEndian.PutUint32(meta[24:28], uint32(len(u16)))
		for i, ch := range u16 {
			binary.LittleEndian.PutUint16(meta[28+i*2:28+i*2+2], ch)
		}
		if err := os.WriteFile(iFile, meta, 0o644); err != nil {
			t.Fatal(err)
		}

		platform.SetTrashDirHandler(func() string { return platform.VirtualTrashPath })
		defer platform.SetTrashDirHandler(nil)
		fsops.SetRecycleBinDirsHandler(func() []string { return []string{binDir} })
		defer fsops.SetRecycleBinDirsHandler(nil)

		state := core.NewAppStateWithPath(t.TempDir())
		state.WaitAllAsync()
		v := NewAppView(state, nil)
		tt := ui.NewTester(v.View, 1120, 720)
		tt.SetTitleBar(ui.TitleBar{Height: 42, Right: 138})
		tt.SetDark(false)
		state.OpenTrash()
		state.WaitAllAsync()
		tt.Frame()

		if err := tt.RightClick("项目计划.md"); err != nil {
			t.Fatalf("right click virtual recycle item: %v", err)
		}
		menu := tt.Menu()
		if menuHasLabel(menu, newFolderLabel) || menuHasLabel(menu, newFileLabel) {
			t.Fatalf("expected no create items in virtual recycle bin menu, got: %v", menu)
		}
		if !menuHasLabel(menu, i18n.T(i18n.LangZH, i18n.MenuDeletePerm)) {
			t.Fatalf("expected permanent delete kept in virtual recycle bin menu, got: %v", menu)
		}
	})
}

// TestTabTitleIconAndTooltipForVolumeRoot 验证磁盘卷根的标签展示：
// 标题用卷名而非 "/" / "\"，图标换成硬盘，悬停提示保留真实路径；普通目录不受影响。
func TestTabTitleIconAndTooltipForVolumeRoot(t *testing.T) {
	root := platform.RootDir()
	platform.SetVolumesHandler(func() []platform.Volume {
		return []platform.Volume{{ID: "vol-root", Name: "TestDisk", Path: root}}
	})
	defer platform.SetVolumesHandler(nil)
	platform.Volumes()

	pane := core.NewPaneState(1, root)
	if got := paneDisplayTitle(pane, i18n.LangZH); got != "TestDisk" {
		t.Fatalf("root tab title = %q, want TestDisk", got)
	}
	if !isVolumeRoot(pane) {
		t.Fatal("expected root pane recognized as a volume root")
	}
	if got := paneParentDisplayName(pane); got != "" {
		t.Fatalf("root pane parent label = %q, want empty", got)
	}

	tb := &core.Tab{Panes: []*core.PaneState{pane}, ActivePane: 0}
	if got := tabTooltip(tb, i18n.LangZH); got != root {
		t.Fatalf("tab tooltip = %q, want %q", got, root)
	}

	nested := core.NewPaneState(2, filepath.Join(root, "Users"))
	if got := paneDisplayTitle(nested, i18n.LangZH); got != "Users" {
		t.Fatalf("nested tab title = %q, want Users", got)
	}
	if isVolumeRoot(nested) {
		t.Fatal("nested pane must not be treated as a volume root")
	}
}

// TestTabTitleForVolumeRootWithoutName 验证没有系统卷名的根卷（Linux "/"）在标签上
// 显示本地化的「根目录 / Root」，而面包屑与 Tooltip 仍保留真实路径。
func TestTabTitleForVolumeRootWithoutName(t *testing.T) {
	root := platform.RootDir()
	if filepath.VolumeName(root) != "" {
		// Windows 的 C:\ 在没有卷名缓存时会回退成 "C:"，不属于本用例覆盖的「类 Unix 根」分支。
		t.Skip("root volume has a drive letter on this platform")
	}
	platform.SetVolumesHandler(func() []platform.Volume {
		return []platform.Volume{{ID: "vol-root", Path: root}}
	})
	platform.Volumes()
	defer func() {
		platform.SetVolumesHandler(nil)
		// 刷新回真实卷名缓存，避免影响其它用例。
		platform.Volumes()
	}()

	pane := core.NewPaneState(1, root)
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		want := i18n.T(lang, i18n.RootVolume)
		if got := paneDisplayTitle(pane, lang); got != want {
			t.Fatalf("root tab title (lang=%d) = %q, want %q", lang, got, want)
		}
	}
	if got := paneDisplayTitle(pane, i18n.LangZH); got == string(filepath.Separator) {
		t.Fatal("root tab title must not fall back to the bare separator")
	}

	// 面包屑与 Tooltip 不受影响，仍指向真实路径。
	tb := &core.Tab{Panes: []*core.PaneState{pane}, ActivePane: 0}
	if got := tabTooltip(tb, i18n.LangZH); got != root {
		t.Fatalf("tab tooltip = %q, want %q", got, root)
	}
	crumbs := pane.Breadcrumbs()
	if len(crumbs) == 0 || crumbs[0].Path != root {
		t.Fatalf("breadcrumb root = %#v, want path %q", crumbs, root)
	}
}

// TestManualRefreshRendersSuccessToast 验证手动刷新结束后界面出现「刷新完成」轻量提示，
// 与工具栏刷新按钮 / 右键菜单 / Cmd+R 共用的核心入口保持一致。
func TestManualRefreshRendersSuccessToast(t *testing.T) {
	root, _ := makeSampleDir(t)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	_ = state.DrainToasts()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	state.RefreshCurrent()
	state.WaitAllAsync()
	tt.Frame()

	if !tt.HasText(i18n.T(i18n.LangZH, i18n.ToastDirRefreshed)) {
		t.Fatalf("expected refresh success toast rendered, texts=%v", tt.Texts())
	}
}

func TestDirErrorStateClassifiedActions(t *testing.T) {
	root, _ := makeSampleDir(t)
	state := core.NewAppStateWithPath(root)
	state.HomeDir = root
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	missing := filepath.Join(root, "no-such-dir")
	state.NavigateCurrent(missing)
	state.WaitAllAsync()
	tt.Frame()

	// 路径不存在：展示本地化标题与提示，不再直接摊开英文原始错误
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.DirNotExistTitle)) {
		t.Fatalf("expected not-exist title, got texts: %v", tt.Texts())
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.DirNotExistHint)) {
		t.Fatalf("expected not-exist hint, got texts: %v", tt.Texts())
	}
	if tt.HasText("no such file or directory") {
		t.Fatalf("expected raw os error hidden, got texts: %v", tt.Texts())
	}
	for _, label := range []i18n.Key{i18n.ErrBackToLastGood, i18n.ErrGoHome, i18n.Retry} {
		if !tt.HasText(i18n.T(i18n.LangZH, label)) {
			t.Fatalf("expected action %q, got texts: %v", i18n.T(i18n.LangZH, label), tt.Texts())
		}
	}
	saveSnapshot(t, tt, "dir_error_not_exist.png")

	// 「返回上一位置」回到最近一次成功加载的目录
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ErrBackToLastGood)); err != nil {
		t.Fatalf("click back-to-last-good: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != platform.CleanPath(root) || state.ActivePane().ErrMsg != "" {
		t.Fatalf("expected recovery to root, got path=%q err=%q", got, state.ActivePane().ErrMsg)
	}

	// 「回到主目录」同样可用（此处主目录与上一位置相同，点完仍在 root）
	state.NavigateCurrent(missing)
	state.WaitAllAsync()
	tt.Frame()
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ErrGoHome)); err != nil {
		t.Fatalf("click go-home: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if got := state.ActivePane().Path; got != platform.CleanPath(root) {
		t.Fatalf("expected home root, got %q", got)
	}

	// 权限拒绝：非访达回收站场景也给出「打开系统设置」入口（仅 macOS 提供该系统面板）
	if platform.SupportsFullDiskAccessSettings() && os.Geteuid() != 0 {
		denied := filepath.Join(root, "denied")
		if err := os.Mkdir(denied, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(denied, 0o700) })

		state.NavigateCurrent(denied)
		state.WaitAllAsync()
		tt.Frame()
		if !tt.HasText(i18n.T(i18n.LangZH, i18n.DirPermissionTitle)) {
			t.Fatalf("expected permission title, got texts: %v", tt.Texts())
		}
		if !tt.HasText(i18n.T(i18n.LangZH, i18n.OpenSystemSettings)) {
			t.Fatalf("expected open-settings action, got texts: %v", tt.Texts())
		}
		saveSnapshot(t, tt, "dir_error_permission.png")
	}
}

