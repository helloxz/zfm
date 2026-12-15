package zfmui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/platform"
)

func menuContains(menu []string, label string) bool {
	for _, item := range menu {
		if item == label {
			return true
		}
	}
	return false
}

// TestEmptyTrashButtonConfirmAndContextMenu 覆盖清空回收站入口的完整 UI 链路：
// 仅回收站非空时显示按钮、条目右键不出现该入口、空白区右键提供入口、确认框展示数量并可取消/确认、
// 清空后回到空态隐藏按钮且右键菜单项置灰。
func TestEmptyTrashButtonConfirmAndContextMenu(t *testing.T) {
	root, _ := makeSampleDir(t)
	trashDir := filepath.Join(t.TempDir(), ".Trash")
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	trashFiles := []string{
		filepath.Join(trashDir, "项目计划.md"),
		filepath.Join(trashDir, "旧稿.txt"),
	}
	for _, p := range trashFiles {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	platform.SetTrashDirHandler(func() string { return trashDir })
	defer platform.SetTrashDirHandler(nil)

	state := core.NewAppStateWithPath(root)
	state.WaitAllAsync()

	app := NewAppView(state, nil)
	app.disableNativeDrag = true
	tt := ui.NewTester(app.View, 1280, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})
	tt.SetDark(false)
	tt.Frame()

	label := i18n.T(i18n.LangZH, i18n.MenuEmptyTrash)

	// 普通目录不显示清空按钮。
	if tt.HasText(label) {
		t.Fatalf("expected empty trash button hidden outside trash, texts=%v", tt.Texts())
	}

	// 打开回收站：面包屑行内不再渲染清空按钮，清空入口仅在空白区右键菜单中。
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.Trash)); err != nil {
		t.Fatalf("click sidebar trash: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()
	if !state.ActivePane().IsTrash() {
		t.Fatalf("expected active pane in trash, got %q", state.ActivePane().Path)
	}
	if !state.CanEmptyTrash() {
		t.Fatalf("expected non-empty trash to remain clearable via context menu")
	}
	if tt.HasText(label) {
		t.Fatalf("expected no inline empty trash button in toolbar, texts=%v", tt.Texts())
	}

	// 条目右键菜单不提供清空废纸篓，避免误触。
	if err := tt.RightClick("项目计划.md"); err != nil {
		t.Fatalf("right click trash entry: %v", err)
	}
	if menuContains(tt.Menu(), label) {
		t.Fatalf("entry context menu must not contain %q, menu=%v", label, tt.Menu())
	}
	tt.CloseMenu()

	// 空白区右键菜单末尾提供清空入口，选择后打开二次确认弹窗。
	tt.RightClickAt(760, 620)
	tt.Frame()
	if !menuContains(tt.Menu(), label) {
		t.Fatalf("expected background menu item %q, menu=%v", label, tt.Menu())
	}
	if err := tt.ChooseMenuItem(label); err != nil {
		t.Fatalf("choose empty trash from background menu: %v", err)
	}
	tt.Frame()
	if !state.EmptyTrashConfirmOpen {
		t.Fatalf("expected empty trash confirm modal open")
	}
	count := len(state.ActivePane().Entries)
	if state.EmptyTrashConfirmCount != count || count != 2 {
		t.Fatalf("expected confirm count=%d, got %d", count, state.EmptyTrashConfirmCount)
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.EmptyTrashConfirmTitle)) {
		t.Fatalf("expected confirm modal title, texts=%v", tt.Texts())
	}
	desc := fmt.Sprintf(i18n.T(i18n.LangZH, i18n.EmptyTrashConfirmMany), count)
	if !tt.HasText(desc) {
		t.Fatalf("expected confirm modal desc %q, texts=%v", desc, tt.Texts())
	}

	// 取消只关闭弹窗，不删除任何文件。
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.Cancel)); err != nil {
		t.Fatalf("click cancel: %v", err)
	}
	tt.Frame()
	if state.EmptyTrashConfirmOpen || state.EmptyTrashConfirmCount != 0 {
		t.Fatalf("expected confirm modal closed and count reset")
	}
	for _, p := range trashFiles {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected %s kept after cancel, err=%v", p, err)
		}
	}

	// 再次通过空白区右键菜单打开确认框，再点红色主按钮执行清空。
	tt.RightClickAt(760, 620)
	tt.Frame()
	if err := tt.ChooseMenuItem(label); err != nil {
		t.Fatalf("choose empty trash from background menu: %v", err)
	}
	tt.Frame()
	if !state.EmptyTrashConfirmOpen {
		t.Fatalf("expected confirm modal open from background menu")
	}
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.EmptyTrashConfirmOK)); err != nil {
		t.Fatalf("click confirm empty trash: %v", err)
	}
	state.WaitAllAsync()
	tt.Frame()

	if state.EmptyTrashConfirmOpen {
		t.Fatalf("expected confirm modal closed after confirm")
	}
	for _, p := range trashFiles {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed, err=%v", p, err)
		}
	}
	if entries, err := os.ReadDir(trashDir); err != nil || len(entries) != 0 {
		t.Fatalf("expected trash dir emptied, entries=%d err=%v", len(entries), err)
	}
	if tt.HasText(label) {
		t.Fatalf("expected empty trash label absent from rendered view, texts=%v", tt.Texts())
	}
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.EmptyTrashDir)) {
		t.Fatalf("expected empty trash placeholder, texts=%v", tt.Texts())
	}

	// 空回收站：空白区右键菜单项仍存在但置灰禁用。
	tt.RightClickAt(760, 620)
	tt.Frame()
	if !menuContains(tt.Menu(), label) {
		t.Fatalf("expected disabled background menu item %q, menu=%v", label, tt.Menu())
	}
	if err := tt.ChooseMenuItem(label); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected disabled menu item error, got %v", err)
	}
	tt.CloseMenu()
}
