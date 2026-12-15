package zfmui

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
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
	// 虚拟时钟不随 Frame 推进，连续两次同坐标 Press 会被 MyGo 计成双击；
	// 每次独立拖拽前推进超过双击阈值（500ms），避免误触发条目双击打开。
	tt.Advance(600 * time.Millisecond)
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

	var openedPaths []string
	platform.SetOpenDefaultHandler(func(path string) error {
		openedPaths = append(openedPaths, path)
		return nil
	})
	t.Cleanup(func() { platform.SetOpenDefaultHandler(noopOpenDefault) })

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()
	state.ToggleSplit()
	state.NavigateCurrent(sub)
	state.WaitAllAsync()
	state.SetActivePane(0)

	v := NewAppView(state, nil)
	v.disableNativeDrag = true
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

	if len(openedPaths) != 0 {
		t.Fatalf("drag gestures must not open files with the system default app, got %v", openedPaths)
	}
}

func TestDragDropIntoSubfolderListGridAndIgnoreSidebar(t *testing.T) {
	root, _ := makeSampleDir(t)
	cmdDir := filepath.Join(root, "cmd")

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	v.disableNativeDrag = true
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

func TestBuildFileDragDataAndPreview(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "测试 图片 01.png")
	pdfPath := filepath.Join(dir, "report final.pdf")
	if err := os.WriteFile(imgPath, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pdfPath, []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}

	data, err := buildFileDragData([]string{
		"",
		"relative/file.txt",
		platform.VirtualTrashPath,
		imgPath,
		imgPath, // 重复路径应自动去重
		pdfPath,
	})
	if err != nil {
		t.Fatalf("buildFileDragData failed: %v", err)
	}
	formats := data.Formats()
	if !slices.Contains(formats, transfer.FileList) || !slices.Contains(formats, transfer.URIList) {
		t.Fatalf("expected FileList and URIList formats, got %v", formats)
	}
	got, err := data.Files()
	if err != nil {
		t.Fatalf("data.Files() failed: %v", err)
	}
	want := []string{platform.CleanPath(imgPath), platform.CleanPath(pdfPath)}
	if !slices.Equal(got, want) {
		t.Fatalf("data.Files() = %q, want %q", got, want)
	}

	emptyData, err := buildFileDragData([]string{"", "rel.txt", platform.VirtualTrashPath})
	if err != nil || len(emptyData.Formats()) != 0 {
		t.Fatalf("expected empty transfer data for invalid paths, got formats=%v err=%v", emptyData.Formats(), err)
	}

	p1 := fallbackDragPreviewImage()
	p2 := fallbackDragPreviewImage()
	if p1 == nil || p1.Bounds().Dx() != 36 || p1.Bounds().Dy() != 36 {
		t.Fatalf("unexpected fallback preview image: %v", p1)
	}
	if p1 != p2 {
		t.Fatalf("expected fallback preview image to be cached singleton")
	}
}

func TestDragShouldMoveForNativeOfferAndExternal(t *testing.T) {
	if dragShouldMoveForNativeOffer(true, transfer.Copy, 0) {
		t.Fatalf("expected explicit Copy suggestion to force copy on same volume")
	}
	if !dragShouldMoveForNativeOffer(false, transfer.Move, 0) {
		t.Fatalf("expected explicit Move suggestion to force move across volumes")
	}
	if !dragShouldMoveForNativeOffer(true, transfer.None, 0) {
		t.Fatalf("expected same volume with no suggestion to default to move")
	}
	if dragShouldMoveForNativeOffer(false, transfer.None, 0) {
		t.Fatalf("expected cross volume with no suggestion to default to copy")
	}
	if externalDropShouldMove(transfer.None) || externalDropShouldMove(transfer.Copy) {
		t.Fatalf("expected external drop without Move modifier to default to copy")
	}
	if !externalDropShouldMove(transfer.Move) {
		t.Fatalf("expected external drop with Move modifier to move")
	}
}

func TestNativeDragStartInListAndGridViews(t *testing.T) {
	root, _ := makeSampleDir(t)
	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	// 默认生产配置：disableNativeDrag == false，拖起时应通过 DragDataFrom 初始化 activeNativeDrag
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 1. 列表视图起拖单个文件（从文件名列）
	imgRect, ok := tt.Find("architecture.png")
	if !ok {
		t.Fatalf("architecture.png not found in list view")
	}
	tt.Press(imgRect.X+12, imgRect.Y+imgRect.H/2)
	tt.Move(imgRect.X+28, imgRect.Y+imgRect.H/2+8)
	tt.Frame()

	if v.activeNativeDrag == nil {
		t.Fatalf("expected native drag started from list row")
	}
	wantImg := platform.CleanPath(filepath.Join(root, "architecture.png"))
	if got := v.activeNativeDrag.paths(); !slices.Equal(got, []string{wantImg}) {
		t.Fatalf("list native drag paths = %q, want [%q]", got, wantImg)
	}

	// 模拟外部应用以 Move 完成拖拽：Done 先于下一渲染帧执行，渲染帧末自动刷新源目录并清空瞬态
	if err := os.Remove(filepath.Join(root, "architecture.png")); err != nil {
		t.Fatal(err)
	}
	v.nativeDragEnded = true
	v.nativeDragEndedOp = transfer.Move
	tt.Release(imgRect.X+28, imgRect.Y+imgRect.H/2+8)
	tt.Frame()
	state.WaitAllAsync()
	tt.Frame()

	if v.activeNativeDrag != nil || v.nativeDragEnded {
		t.Fatalf("expected native drag state cleared after frame end")
	}
	if tt.HasText("architecture.png") {
		t.Fatalf("expected source directory refreshed after external move")
	}

	// 2. 网格视图多选后起拖：应携带全部多选路径
	state.SetViewMode(core.ViewGrid)
	tt.Frame()
	pv := v.paneViewFor(state.ActivePane())
	mainPath := filepath.Join(root, "main.go")
	readmePath := filepath.Join(root, "README.md")
	pv.selection.Clear()
	pv.selection.Add(mainPath)
	pv.selection.Add(readmePath)
	tt.Frame()

	mainRect, ok := tt.Find("main.go")
	if !ok {
		t.Fatalf("main.go not found in grid view")
	}
	tt.Press(mainRect.X+10, mainRect.Y+10)
	tt.Move(mainRect.X+26, mainRect.Y+20)
	tt.Frame()

	if v.activeNativeDrag == nil {
		t.Fatalf("expected native drag started from grid card")
	}
	gotMulti := v.activeNativeDrag.paths()
	if len(gotMulti) != 2 || !slices.Contains(gotMulti, mainPath) || !slices.Contains(gotMulti, readmePath) {
		t.Fatalf("grid multi-select native drag paths = %q, want both main.go and README.md", gotMulti)
	}
	v.nativeDragEnded = true
	v.nativeDragEndedOp = transfer.Copy
	tt.Release(mainRect.X+26, mainRect.Y+20)
	tt.Frame()
	if v.activeNativeDrag != nil {
		t.Fatalf("expected grid native drag state cleared after copy")
	}
}

func TestExternalFileDropIntoWorkspaceSubfolderAndGuards(t *testing.T) {
	root, _ := makeSampleDir(t)
	cmdDir := filepath.Join(root, "cmd")
	emptyDir := filepath.Join(root, "empty")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 外部临时目录（模拟访达/桌面拖入的外部文件）
	extDir := t.TempDir()
	ext1 := filepath.Join(extDir, "外部图片 1.png")
	ext2 := filepath.Join(extDir, "sub_doc.txt")
	ext3 := filepath.Join(extDir, "grid_pic.png")
	ext4 := filepath.Join(extDir, "empty_drop.txt")
	for _, f := range []string{ext1, ext2, ext3, ext4} {
		if err := os.WriteFile(f, []byte("external-content"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 1. 拖到左侧边栏应被拒绝
	if homeRect, ok := tt.Find(i18n.T(i18n.LangZH, i18n.Home)); ok {
		if tt.DragFiles(homeRect.X+12, homeRect.Y+homeRect.H/2) {
			t.Fatalf("sidebar must not accept external file drops")
		}
		tt.DragFilesOut()
	}

	// 2. 外部文件拖入列表工作区空白处：悬停展示复制提示，松手复制进当前目录且保留源文件
	mainRect, ok := tt.Find("main.go")
	if !ok {
		t.Fatalf("main.go not found")
	}
	dropX := mainRect.X + 40
	dropY := mainRect.Y + 260
	if !tt.DragFiles(dropX, dropY) {
		t.Fatalf("expected workspace pane to accept external file drag")
	}
	if !tt.HasText("复制") {
		t.Fatalf("expected copy hint in status bar on external drag over, texts=%v", tt.Texts())
	}
	if !tt.DropFiles(dropX, dropY, ext1) {
		t.Fatalf("expected workspace pane to take dropped external file")
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(ext1); err != nil {
		t.Fatalf("expected external source file preserved after default copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "外部图片 1.png")); err != nil {
		t.Fatalf("expected external file copied into workspace dir: %v", err)
	}

	// 3. 再次拖入同名外部文件应触发冲突汇总确认弹窗
	if !tt.DropFiles(dropX, dropY, ext1) {
		t.Fatalf("expected conflict drop accepted for conflict resolution")
	}
	state.WaitAllAsync()
	tt.Frame()
	if !state.TransferConflict.Open || len(state.TransferConflict.Conflicts) != 1 || state.TransferConflict.Conflicts[0] != "外部图片 1.png" {
		t.Fatalf("expected conflict modal for external duplicate file, got %+v", state.TransferConflict)
	}
	state.CancelTransferConflict()
	tt.Frame()

	// 4. 列表视图外部文件拖入子文件夹 cmd 行
	cmdRect, ok := tt.Find("cmd")
	if !ok {
		t.Fatalf("cmd folder row not found")
	}
	if !tt.DropFiles(cmdRect.X+16, cmdRect.Y+cmdRect.H/2, ext2) {
		t.Fatalf("expected subfolder row in list view to accept external file drop")
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(cmdDir, "sub_doc.txt")); err != nil {
		t.Fatalf("expected external file copied into cmd/ via list view: %v", err)
	}

	// 5. 网格视图外部文件拖入子文件夹 cmd 卡片
	state.SetViewMode(core.ViewGrid)
	tt.Frame()
	cmdCardRect, ok := tt.Find("cmd")
	if !ok {
		t.Fatalf("cmd folder card not found in grid view")
	}
	if !tt.DropFiles(cmdCardRect.X+10, cmdCardRect.Y+10, ext3) {
		t.Fatalf("expected subfolder card in grid view to accept external file drop")
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(cmdDir, "grid_pic.png")); err != nil {
		t.Fatalf("expected external file copied into cmd/ via grid view: %v", err)
	}

	// 6. 空目录也应支持外部文件拖入
	state.NavigateCurrent(emptyDir)
	state.WaitAllAsync()
	tt.Frame()
	if !tt.DropFiles(600, 360, ext4) {
		t.Fatalf("expected empty directory workspace to accept external file drop")
	}
	state.WaitAllAsync()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(emptyDir, "empty_drop.txt")); err != nil {
		t.Fatalf("expected external file copied into empty directory: %v", err)
	}

	// 7. 虚拟回收站拒绝外部文件拖入
	state.NavigateCurrent(platform.VirtualTrashPath)
	state.WaitAllAsync()
	tt.Frame()
	if tt.DragFiles(600, 360) {
		t.Fatalf("virtual trash must reject external file drops")
	}
}

// TestInternalNativeDragDoesNotLeakLegacyFileDropOver 回归验证：
// 本窗口发起原生拖拽时（activeNativeDrag != nil），源目录面板与子文件夹均不得注册 legacy FileDragOver/DroppedFiles，
// 防止 MyGo 在 DataDragOver 拒绝源目录后回落到 FileDragOver 导致 dropOver 长期滞留、松手后蓝框与底栏提示永不消失。
func TestInternalNativeDragDoesNotLeakLegacyFileDropOver(t *testing.T) {
	root, _ := makeSampleDir(t)
	cmdDir := filepath.Join(root, "cmd")

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.Frame()

	// 起拖文件 architecture.png（触发 DragDataFrom -> activeNativeDrag != nil）
	imgRect, ok := tt.Find("architecture.png")
	if !ok {
		t.Fatalf("architecture.png not found")
	}
	cmdRect, ok := tt.Find("cmd")
	if !ok {
		t.Fatalf("cmd folder not found")
	}
	tt.Press(imgRect.X+12, imgRect.Y+imgRect.H/2)
	tt.Move(imgRect.X+28, imgRect.Y+imgRect.H/2+8)
	tt.Frame()
	if v.activeNativeDrag == nil {
		t.Fatalf("expected activeNativeDrag after native drag start")
	}

	// 模拟 MyGo 在 DataDragOver 拒绝同目录空白区时尝试回落到 legacy FileDragOver：
	// 源面板空白区与子文件夹均必须拒绝 legacy FileDragOver，避免污染 engine.dropOver。
	emptyX := imgRect.X + 40
	emptyY := imgRect.Y + 260
	if tt.DragFiles(emptyX, emptyY) {
		t.Fatalf("source pane must not accept legacy FileDragOver during internal native drag")
	}
	if tt.DragFiles(cmdRect.X+16, cmdRect.Y+cmdRect.H/2) {
		t.Fatalf("subfolder row must not accept legacy FileDragOver during internal native drag")
	}
	if v.activeDropHint.Active || tt.HasText("松手复制到") {
		t.Fatalf("unexpected drop hint during rejected internal drag over same dir: hint=%+v texts=%v", v.activeDropHint, tt.Texts())
	}

	// 模拟原生拖拽结束并进入目标目录 cmd/：窗口高亮与底栏提示均应保持清空
	v.nativeDragEnded = true
	v.nativeDragEndedOp = transfer.Move
	v.nativeDragDroppedInApp = true
	tt.Release(cmdRect.X+16, cmdRect.Y+cmdRect.H/2)
	tt.Frame()
	state.NavigateCurrent(cmdDir)
	state.WaitAllAsync()
	tt.Frame()

	if v.activeNativeDrag != nil || v.activeDropHint.Active {
		t.Fatalf("expected drag state and drop hint cleared after drop, activeNativeDrag=%v hint=%+v", v.activeNativeDrag, v.activeDropHint)
	}
	if tt.HasText("松手复制到") || tt.HasText("松手移动到") {
		t.Fatalf("drop hint must not linger in status bar after drop, texts=%v", tt.Texts())
	}
	if pv := v.paneViewFor(state.ActivePane()); pv != nil && pv.dragHoverFolderPath != "" {
		t.Fatalf("expected dragHoverFolderPath cleared after drop, got %q", pv.dragHoverFolderPath)
	}
}
