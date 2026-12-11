package zfmui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/assets/icons"
	"zfm/internal/core"
	"zfm/internal/i18n"
)

// TestSidebarSystemGroupsCollapse 覆盖「快速访问」与「位置与设备」的折叠：
// 标题可点击、折叠后条目消失、展开后恢复，且两组互不影响。
// 折叠状态本身写入 settings.json 的映射由 config 包子测试覆盖。
func TestSidebarSystemGroupsCollapse(t *testing.T) {
	root := t.TempDir()
	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	// 用受控条目替换平台探测结果，避免依赖运行机器的真实用户目录与磁盘卷。
	state.QuickAccess = []core.SidebarEntry{
		{ID: "qa-test", Path: root, LabelKey: i18n.Home, CustomLabel: "测试快速访问项", Icon: icons.Home, Group: core.GroupQuickAccess},
	}
	state.Locations = []core.SidebarEntry{
		{ID: "loc-test", Path: root, LabelKey: i18n.LocalDisk, CustomLabel: "测试位置项", Icon: icons.HardDrive, Group: core.GroupLocations},
	}

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	if !tt.HasText("测试快速访问项") || !tt.HasText("测试位置项") {
		t.Fatalf("expected both groups expanded by default, texts=%v", tt.Texts())
	}

	// 1. 折叠快速访问：只隐藏自己的条目，位置与设备保持展开。
	quickHeader := i18n.T(i18n.LangZH, i18n.QuickAccess)
	if err := tt.Click(quickHeader); err != nil {
		t.Fatalf("click quick access header: %v", err)
	}
	if !state.QuickAccessCollapsed {
		t.Fatalf("expected quick access collapsed")
	}
	tt.Frame()
	if tt.HasText("测试快速访问项") {
		t.Fatalf("collapsed quick access must hide its rows")
	}
	if !tt.HasText("测试位置项") {
		t.Fatalf("collapsing quick access must not affect locations")
	}

	// 2. 再点一次展开。
	if err := tt.Click(quickHeader); err != nil {
		t.Fatalf("click quick access header to expand: %v", err)
	}
	if state.QuickAccessCollapsed {
		t.Fatalf("expected quick access expanded")
	}
	tt.Frame()
	if !tt.HasText("测试快速访问项") {
		t.Fatalf("expanded quick access must show its rows")
	}

	// 3. 折叠位置与设备：快速访问保持展开。
	locationsHeader := i18n.T(i18n.LangZH, i18n.Locations)
	if err := tt.Click(locationsHeader); err != nil {
		t.Fatalf("click locations header: %v", err)
	}
	if !state.LocationsCollapsed {
		t.Fatalf("expected locations collapsed")
	}
	tt.Frame()
	if tt.HasText("测试位置项") {
		t.Fatalf("collapsed locations must hide its rows")
	}
	if !tt.HasText("测试快速访问项") {
		t.Fatalf("collapsing locations must not affect quick access")
	}

	// 4. 恢复展开，避免后续用例继承折叠状态（同一 state 生命周期内）。
	if err := tt.Click(locationsHeader); err != nil {
		t.Fatalf("click locations header to expand: %v", err)
	}
	if state.LocationsCollapsed {
		t.Fatalf("expected locations expanded")
	}
}
