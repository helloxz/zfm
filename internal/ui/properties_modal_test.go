package zfmui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
)

func TestPropertiesModalFileAndFolder(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("hello zfm"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.bin"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "b.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}

	state := core.NewAppStateWithPath(root)
	state.WaitAsync()
	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.Frame()

	// 1. 右键文件选择「显示简介 / 属性」，展示大小与基本信息
	if err := tt.RightClick("note.txt"); err != nil {
		t.Fatalf("right click note.txt: %v", err)
	}
	if err := tt.ChooseMenuItem(i18n.T(i18n.LangZH, i18n.MenuProperties)); err != nil {
		t.Fatalf("choose properties menu item: %v", err)
	}
	if !state.Properties.Open {
		t.Fatalf("expected properties open after choosing menu item")
	}
	state.WaitAsync()
	tt.Frame()

	if !tt.HasText(i18n.T(i18n.LangZH, i18n.PropGeneral)) {
		t.Fatalf("expected general section in properties modal, texts=%v", tt.Texts())
	}
	if !tt.HasText("9 B") {
		t.Fatalf("expected file size 9 B in properties modal, texts=%v", tt.Texts())
	}
	saveSnapshot(t, tt, "properties_file.png")

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if state.Properties.Open {
		t.Fatalf("expected properties closed after Escape")
	}

	// 2. 文件夹属性异步统计出文件数、子目录数与大小
	if err := tt.Click("sub"); err != nil {
		t.Fatalf("click sub folder: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyI)
	state.WaitAsync()
	tt.Frame()

	if !state.Properties.Open {
		t.Fatalf("expected properties open for folder")
	}
	if state.Properties.FileCount != 2 || state.Properties.DirCount != 0 {
		t.Fatalf("unexpected folder stats: files=%d dirs=%d", state.Properties.FileCount, state.Properties.DirCount)
	}
	if !tt.HasText("6.0 KB") {
		t.Fatalf("expected folder size 6.0 KB, texts=%v", tt.Texts())
	}
	saveSnapshot(t, tt, "properties_folder.png")
}
