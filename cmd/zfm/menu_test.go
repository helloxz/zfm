package main

import (
	"testing"

	"zfm/internal/core"
	"zfm/internal/i18n"
)

func TestBuildAppMenuBilingualAndChecks(t *testing.T) {
	if got := localeTagForLang(i18n.LangZH); got != "zh-Hans" {
		t.Fatalf("zh locale tag = %q, want zh-Hans", got)
	}
	if got := localeTagForLang(i18n.LangEN); got != "en" {
		t.Fatalf("en locale tag = %q, want en", got)
	}

	st := core.NewAppStateWithPath(t.TempDir())
	st.WaitAllAsync()

	// 中文菜单校验
	st.SetLang(i18n.LangZH)
	zhMenu := buildAppMenu("ZFM Dev", st, nil)
	zhTop := zhMenu.Items()
	if len(zhTop) != 5 {
		t.Fatalf("expected 5 top menus, got %d", len(zhTop))
	}
	wantZH := []string{"ZFM Dev", "文件", "编辑", "显示", "窗口"}
	for i, want := range wantZH {
		if zhTop[i].Label != want {
			t.Fatalf("zh top menu[%d] = %q, want %q", i, zhTop[i].Label, want)
		}
	}
	if zhTop[0].Submenu[0].Label != "关于 ZFM Dev" {
		t.Fatalf("zh about label = %q, want 关于 ZFM Dev", zhTop[0].Submenu[0].Label)
	}
	if it := zhMenu.ItemByID("menu-about"); it == nil || it.Label != "关于 ZFM Dev" {
		t.Fatalf("unexpected zh about item: %+v", it)
	} else {
		it.Click(nil, nil)
		if !st.AboutOpen {
			t.Fatalf("expected menu-about to open the about modal")
		}
		st.AboutOpen = false
	}
	if it := zhMenu.ItemByID("menu-settings"); it == nil || it.Label != "设置…" {
		t.Fatalf("unexpected zh settings item: %+v", it)
	}
	if it := zhMenu.ItemByID("menu-split-view"); it == nil || it.Label != "左右分栏" {
		t.Fatalf("unexpected zh split-view item: %+v", it)
	} else {
		it.Click(nil, nil)
		if !st.IsSplit() {
			t.Fatalf("expected menu-split-view to toggle split view on")
		}
		it.Click(nil, nil)
		if st.IsSplit() {
			t.Fatalf("expected menu-split-view to toggle split view off")
		}
	}

	// 勾选态同步校验
	st.SetViewMode(core.ViewGrid)
	st.ToggleHidden()
	st.ToggleFoldersFirst()
	syncNativeMenuChecks(zhMenu, st)
	if !zhMenu.ItemByID("menu-view-grid").IsChecked() || zhMenu.ItemByID("menu-view-list").IsChecked() {
		t.Fatalf("expected grid checked and list unchecked")
	}
	if !zhMenu.ItemByID("menu-toggle-hidden").IsChecked() || !zhMenu.ItemByID("menu-folders-first").IsChecked() {
		t.Fatalf("expected hidden and folders-first checked")
	}

	// 切换英文后菜单全部同步为英文
	st.SetLang(i18n.LangEN)
	enMenu := buildAppMenu("ZFM Dev", st, nil)
	enTop := enMenu.Items()
	wantEN := []string{"ZFM Dev", "File", "Edit", "View", "Window"}
	for i, want := range wantEN {
		if enTop[i].Label != want {
			t.Fatalf("en top menu[%d] = %q, want %q", i, enTop[i].Label, want)
		}
	}
	if enTop[0].Submenu[0].Label != "About ZFM Dev" {
		t.Fatalf("en about label = %q, want About ZFM Dev", enTop[0].Submenu[0].Label)
	}
	if it := enMenu.ItemByID("menu-about"); it == nil || it.Label != "About ZFM Dev" {
		t.Fatalf("unexpected en about item: %+v", it)
	}
	if it := enMenu.ItemByID("menu-settings"); it == nil || it.Label != "Settings…" {
		t.Fatalf("unexpected en settings item: %+v", it)
	}
}
