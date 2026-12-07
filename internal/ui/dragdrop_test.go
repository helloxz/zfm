package zfmui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

func TestDragShouldMoveMatrix(t *testing.T) {
	cases := []struct {
		name      string
		isDarwin  bool
		sameVol   bool
		mods      ui.Modifiers
		wantMove  bool
	}{
		{"mac-same-default-move", true, true, 0, true},
		{"mac-same-option-copy", true, true, ui.Alt, false},
		{"mac-cross-default-copy", true, false, 0, false},
		{"mac-cross-cmd-move", true, false, ui.Cmd, true},
		{"win-same-default-move", false, true, 0, true},
		{"win-same-ctrl-copy", false, true, ui.Ctrl, false},
		{"win-cross-default-copy", false, false, 0, false},
		{"win-cross-shift-move", false, false, ui.Shift, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := dragShouldMoveForOS(tc.isDarwin, tc.sameVol, tc.mods); got != tc.wantMove {
				t.Fatalf("dragShouldMoveForOS(%v, %v, %v) = %v, want %v", tc.isDarwin, tc.sameVol, tc.mods, got, tc.wantMove)
			}
		})
	}
}

func TestCanDropIntoDirGuards(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	nested := filepath.Join(sub, "nested")
	other := filepath.Join(root, "other")

	payload := fileDragPayload{
		SourceDir: root,
		Paths:     []string{sub},
	}
	if canDropIntoDir(payload, root) {
		t.Fatalf("dropping onto same source directory must be rejected")
	}
	if canDropIntoDir(payload, sub) {
		t.Fatalf("dropping folder onto itself must be rejected")
	}
	if canDropIntoDir(payload, nested) {
		t.Fatalf("dropping folder into its descendant must be rejected")
	}
	if canDropIntoDir(payload, platform.VirtualTrashPath) {
		t.Fatalf("dropping onto virtual trash must be rejected")
	}
	if !canDropIntoDir(payload, other) {
		t.Fatalf("dropping folder into sibling directory should be allowed")
	}
}

func copyModifierForTest() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Alt
	}
	return ui.Ctrl
}

func moveModifierForTest() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Cmd
	}
	return ui.Shift
}

func dragBetween(tt *ui.Tester, x1, y1, x2, y2 float32, mods ui.Modifiers, midCheck func()) {
	tt.Press(x1, y1)
	tt.Frame()
	tt.Move(x1+10, y1+6)
	tt.Frame()
	if mods != 0 {
		tt.HoldModifiers(mods)
	}
	tt.Move(x2, y2)
	tt.Frame()
	if midCheck != nil {
		midCheck()
	}
	tt.Release(x2, y2)
	if mods != 0 {
		tt.HoldModifiers(0)
	}
	tt.Frame()
}

func TestDragDropCrossPaneMoveCopyAndConflict(t *testing.T) {
	root, sub := makeSampleDir(t)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	state.ToggleSplit()
	state.NavigateCurrent(sub)
	state.WaitAllAsync()
	state.SetActivePane(0)

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1240, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(true)
	tt.Frame()

	// 找到左栏 main.go 与右栏空白投放区（state.go 下方空白处）
	mainRect, ok := tt.Find("main.go")
	if !ok {
		t.Fatalf("main.go not found")
	}
	stateRect, ok := tt.Find("state.go")
	if !ok {
		t.Fatalf("state.go not found")
	}
	dropX := stateRect.X + 40
	dropY := stateRect.Y + stateRect.H + 80

	// 1. 同卷默认拖动：左栏 main.go -> 右栏，应提示「松手移动到“internal”」并执行移动
	var sawMoveHint bool
	dragBetween(tt, mainRect.X+12, mainRect.Y+mainRect.H/2, dropX, dropY, 0, func() {
		sawMoveHint = tt.HasText("松手移动到“internal”")
		saveSnapshot(t, tt, "drag_over_right_pane.png")
	})
	if !sawMoveHint {
		t.Fatalf("expected move drop hint in status bar while dragging over right pane, texts=%v", tt.Texts())
	}
	state.WaitAllAsync()
	tt.Frame()

	if _, err := os.Stat(filepath.Join(root, "main.go")); !os.IsNotExist(err) {
		t.Fatalf("expected main.go moved out of left pane")
	}
	if _, err := os.Stat(filepath.Join(sub, "main.go")); err != nil {
		t.Fatalf("expected main.go moved into right pane: %v", err)
	}

	// 2. 同卷按住复制修饰键（macOS Option / Windows Ctrl）：左栏 README.md -> 右栏，应提示复制并保留源
	readmeRect, ok := tt.Find("README.md")
	if !ok {
		t.Fatalf("README.md not found")
	}
	var sawCopyHint bool
	dragBetween(tt, readmeRect.X+12, readmeRect.Y+readmeRect.H/2, dropX, dropY, copyModifierForTest(), func() {
		sawCopyHint = tt.HasText("松手复制到“internal”")
	})
	if !sawCopyHint {
		t.Fatalf("expected copy drop hint when holding copy modifier, texts=%v", tt.Texts())
	}
	state.WaitAllAsync()
	tt.Frame()

	if _, err := os.Stat(filepath.Join(root, "README.md")); err != nil {
		t.Fatalf("expected README.md preserved in left pane after modifier copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sub, "README.md")); err != nil {
		t.Fatalf("expected README.md copied into right pane: %v", err)
	}

	// 3. 再次把左栏 README.md 拖向右栏（同名冲突）：应唤起汇总冲突确认弹窗而非静默改名
	readmeRect, ok = tt.Find("README.md")
	if !ok {
		t.Fatalf("README.md not found for conflict test")
	}
	dragBetween(tt, readmeRect.X+12, readmeRect.Y+readmeRect.H/2, dropX, dropY, 0, nil)
	state.WaitAllAsync()
	tt.Frame()

	if !state.TransferConflict.Open || len(state.TransferConflict.Conflicts) != 1 || state.TransferConflict.Conflicts[0] != "README.md" {
		t.Fatalf("expected conflict modal for README.md on drag drop, got %+v", state.TransferConflict)
	}
	state.CancelTransferConflict()
	tt.Frame()

	// 4. 跨卷拖拽默认复制，按住移动修饰键切换为移动（通过模拟右栏不同 VolumeKey 验证）
	state.ActiveTab().Panes[0].VolumeKey = "vol-a"
	state.ActiveTab().Panes[1].VolumeKey = "vol-b"
	tt.Frame()

	zipRect, ok := tt.Find("release.zip")
	if !ok {
		t.Fatalf("release.zip not found")
	}
	var sawCrossCopyHint bool
	dragBetween(tt, zipRect.X+12, zipRect.Y+zipRect.H/2, dropX, dropY, 0, func() {
		sawCrossCopyHint = tt.HasText("松手复制到“internal”")
	})
	if !sawCrossCopyHint {
		t.Fatalf("expected cross-volume default copy hint")
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(root, "release.zip")); err != nil {
		t.Fatalf("expected release.zip preserved in source on cross-volume default copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sub, "release.zip")); err != nil {
		t.Fatalf("expected release.zip copied to cross-volume dest: %v", err)
	}

	// 跨卷按住移动修饰键（macOS Cmd / Windows Shift）强制移动
	imgRect, ok := tt.Find("architecture.png")
	if !ok {
		t.Fatalf("architecture.png not found")
	}
	var sawCrossMoveHint bool
	dragBetween(tt, imgRect.X+12, imgRect.Y+imgRect.H/2, dropX, dropY, moveModifierForTest(), func() {
		sawCrossMoveHint = tt.HasText("松手移动到“internal”")
	})
	if !sawCrossMoveHint {
		t.Fatalf("expected cross-volume modifier move hint")
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(root, "architecture.png")); !os.IsNotExist(err) {
		t.Fatalf("expected architecture.png moved out on cross-volume modifier move")
	}
	if _, err := os.Stat(filepath.Join(sub, "architecture.png")); err != nil {
		t.Fatalf("expected architecture.png moved into dest: %v", err)
	}
}

func TestDragDropIntoSubfolderListGridAndIgnoreSidebar(t *testing.T) {
	root, _ := makeSampleDir(t)
	cmdDir := filepath.Join(root, "cmd")

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	// 1. 列表视图单栏内：拖 release.zip 到子文件夹 cmd 行上 -> 移动进入 cmd/
	zipRect, ok := tt.Find("release.zip")
	if !ok {
		t.Fatalf("release.zip not found")
	}
	cmdRect, ok := tt.Find("cmd")
	if !ok {
		t.Fatalf("cmd folder not found")
	}
	var sawFolderHint bool
	dragBetween(tt, zipRect.X+12, zipRect.Y+zipRect.H/2, cmdRect.X+16, cmdRect.Y+cmdRect.H/2, 0, func() {
		sawFolderHint = tt.HasText("松手移动到“cmd”")
		saveSnapshot(t, tt, "drag_over_subfolder_list.png")
	})
	if !sawFolderHint {
		t.Fatalf("expected subfolder drop hint in list view, texts=%v", tt.Texts())
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(cmdDir, "release.zip")); err != nil {
		t.Fatalf("expected release.zip moved into cmd/: %v", err)
	}

	// 2. 拖到左侧边栏「主目录」不应触发投放（明确不支持侧边栏投放）
	mainRect, ok := tt.Find("main.go")
	if !ok {
		t.Fatalf("main.go not found")
	}
	if homeRect, ok := tt.Find(i18n.T(i18n.LangZH, i18n.Home)); ok {
		dragBetween(tt, mainRect.X+12, mainRect.Y+mainRect.H/2, homeRect.X+12, homeRect.Y+homeRect.H/2, 0, nil)
		state.WaitAllAsync()
		tt.Frame()
		if _, err := os.Stat(filepath.Join(root, "main.go")); err != nil {
			t.Fatalf("expected main.go untouched when dropped on sidebar: %v", err)
		}
	}

	// 3. 网格视图：拖 architecture.png 卡片到子文件夹 cmd 卡片上 -> 移动进入 cmd/
	state.SetViewMode(core.ViewGrid)
	tt.Frame()
	imgRect, ok := tt.Find("architecture.png")
	if !ok {
		t.Fatalf("architecture.png card not found in grid view")
	}
	cmdCardRect, ok := tt.Find("cmd")
	if !ok {
		t.Fatalf("cmd card not found in grid view")
	}
	var sawGridFolderHint bool
	dragBetween(tt, imgRect.X+10, imgRect.Y+10, cmdCardRect.X+10, cmdCardRect.Y+10, 0, func() {
		sawGridFolderHint = tt.HasText("松手移动到“cmd”")
	})
	if !sawGridFolderHint {
		t.Fatalf("expected subfolder drop hint in grid view, texts=%v", tt.Texts())
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(cmdDir, "architecture.png")); err != nil {
		t.Fatalf("expected architecture.png moved into cmd/ in grid view: %v", err)
	}
}
