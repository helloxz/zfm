package i18n

import (
	"runtime"
	"testing"
)

func TestPlatformTrashTerminology(t *testing.T) {
	defer applyPlatformStrings(runtime.GOOS)

	applyPlatformStrings("windows")
	if got := T(LangZH, Trash); got != "回收站" {
		t.Fatalf("windows zh Trash = %q, want 回收站", got)
	}
	if got := T(LangEN, Trash); got != "Recycle Bin" {
		t.Fatalf("windows en Trash = %q, want Recycle Bin", got)
	}
	if got := T(LangZH, MenuMoveToTrash); got != "移入回收站" {
		t.Fatalf("windows zh MenuMoveToTrash = %q, want 移入回收站", got)
	}
	if got := T(LangZH, OpenInSystemTrash); got != "在资源管理器中打开" {
		t.Fatalf("windows zh OpenInSystemTrash = %q, want 在资源管理器中打开", got)
	}
	if got := T(LangZH, OpenInFileManager); got != "在资源管理器中打开" {
		t.Fatalf("windows zh OpenInFileManager = %q, want 在资源管理器中打开", got)
	}
	if got := T(LangZH, AppFileManager); got != "资源管理器" {
		t.Fatalf("windows zh AppFileManager = %q, want 资源管理器", got)
	}
	if got := T(LangZH, EmptyTrashDir); got != "回收站为空" {
		t.Fatalf("windows zh EmptyTrashDir = %q, want 回收站为空", got)
	}
	if got := T(LangZH, MenuEmptyTrash); got != "清空回收站…" {
		t.Fatalf("windows zh MenuEmptyTrash = %q, want 清空回收站…", got)
	}
	if got := T(LangEN, MenuEmptyTrash); got != "Empty Recycle Bin…" {
		t.Fatalf("windows en MenuEmptyTrash = %q, want Empty Recycle Bin…", got)
	}
	if got := T(LangZH, EmptyTrashConfirmTitle); got != "清空回收站？" {
		t.Fatalf("windows zh EmptyTrashConfirmTitle = %q, want 清空回收站？", got)
	}
	if got := T(LangEN, EmptyTrashConfirmOK); got != "Empty Recycle Bin" {
		t.Fatalf("windows en EmptyTrashConfirmOK = %q, want Empty Recycle Bin", got)
	}

	applyPlatformStrings("darwin")
	if got := T(LangZH, Trash); got != "废纸篓" {
		t.Fatalf("darwin zh Trash = %q, want 废纸篓", got)
	}
	if got := T(LangEN, Trash); got != "Trash" {
		t.Fatalf("darwin en Trash = %q, want Trash", got)
	}
	if got := T(LangZH, MenuMoveToTrash); got != "移入废纸篓" {
		t.Fatalf("darwin zh MenuMoveToTrash = %q, want 移入废纸篓", got)
	}
	if got := T(LangZH, OpenInSystemTrash); got != "在访达中打开" {
		t.Fatalf("darwin zh OpenInSystemTrash = %q, want 在访达中打开", got)
	}
	if got := T(LangZH, OpenInFileManager); got != "在访达中打开" {
		t.Fatalf("darwin zh OpenInFileManager = %q, want 在访达中打开", got)
	}
	if got := T(LangZH, AppFileManager); got != "访达" {
		t.Fatalf("darwin zh AppFileManager = %q, want 访达", got)
	}
	if got := T(LangZH, EmptyTrashDir); got != "废纸篓为空" {
		t.Fatalf("darwin zh EmptyTrashDir = %q, want 废纸篓为空", got)
	}
	if got := T(LangZH, MenuEmptyTrash); got != "清空废纸篓…" {
		t.Fatalf("darwin zh MenuEmptyTrash = %q, want 清空废纸篓…", got)
	}
	if got := T(LangEN, MenuEmptyTrash); got != "Empty Trash…" {
		t.Fatalf("darwin en MenuEmptyTrash = %q, want Empty Trash…", got)
	}
	if got := T(LangZH, EmptyTrashConfirmTitle); got != "清空废纸篓？" {
		t.Fatalf("darwin zh EmptyTrashConfirmTitle = %q, want 清空废纸篓？", got)
	}
	if got := T(LangEN, EmptyTrashConfirmOK); got != "Empty Trash" {
		t.Fatalf("darwin en EmptyTrashConfirmOK = %q, want Empty Trash", got)
	}
}

// TestPlatformLinuxTerminology 覆盖 Linux 的 freedesktop 术语，并确认不会串用 macOS 的「访达/废纸篓」。
func TestPlatformLinuxTerminology(t *testing.T) {
	defer applyPlatformStrings(runtime.GOOS)

	// 先切成 macOS 词表，再切到 Linux，验证 Linux 分支会覆盖掉访达相关文案。
	applyPlatformStrings("darwin")
	applyPlatformStrings("linux")

	cases := []struct {
		lang Lang
		key  Key
		want string
	}{
		{LangZH, Trash, "回收站"},
		{LangEN, Trash, "Trash"},
		{LangZH, MenuMoveToTrash, "移入回收站"},
		{LangEN, MenuMoveToTrash, "Move to Trash"},
		{LangZH, ConfirmDeleteSingle, "将被彻底删除，且无法从回收站恢复。"},
		{LangZH, ToastMovedTrash, "已将 %s 移入回收站"},
		{LangZH, OpenInSystemTrash, "在文件管理器中打开"},
		{LangEN, OpenInSystemTrash, "Open in File Manager"},
		{LangZH, OpenInFileManager, "在文件管理器中打开"},
		{LangZH, AppFileManager, "文件管理器"},
		{LangEN, AppFileManager, "File Manager"},
		{LangZH, EmptyTrashDir, "回收站为空"},
		{LangZH, MenuEmptyTrash, "清空回收站…"},
		{LangEN, MenuEmptyTrash, "Empty Trash…"},
		{LangZH, EmptyTrashConfirmTitle, "清空回收站？"},
		{LangEN, EmptyTrashConfirmOK, "Empty Trash"},
		{LangZH, MenuProperties, "属性"},
		{LangEN, MenuProperties, "Properties"},
		{LangZH, Movies, "视频"},
	}
	for _, c := range cases {
		if got := T(c.lang, c.key); got != c.want {
			t.Fatalf("linux lang=%d key=%d = %q, want %q", c.lang, c.key, got, c.want)
		}
	}

	// 再切回 macOS，确认 Linux 分支没有留下残留。
	applyPlatformStrings("darwin")
	if got := T(LangZH, Trash); got != "废纸篓" {
		t.Fatalf("after switching back to darwin, zh Trash = %q, want 废纸篓", got)
	}
	if got := T(LangEN, Trash); got != "Trash" {
		t.Fatalf("after switching back to darwin, en Trash = %q, want Trash", got)
	}
}

// TestRootVolumeLabel 校验 Linux 根卷的展示名键在中英文下都存在。
func TestRootVolumeLabel(t *testing.T) {
	if got := T(LangZH, RootVolume); got != "根目录" {
		t.Fatalf("zh RootVolume = %q, want 根目录", got)
	}
	if got := T(LangEN, RootVolume); got != "Root" {
		t.Fatalf("en RootVolume = %q, want Root", got)
	}
}

// TestSettingsQuickAccessLabel 校验设置中的快速访问入口分组标题在中英文下均已填写。
func TestSettingsQuickAccessLabel(t *testing.T) {
	if got := T(LangZH, SettingsQuickAccess); got != "快速访问入口" {
		t.Fatalf("zh SettingsQuickAccess = %q", got)
	}
	if got := T(LangEN, SettingsQuickAccess); got != "Quick Access Items" {
		t.Fatalf("en SettingsQuickAccess = %q", got)
	}
}

// TestOneDriveLabel 校验 OneDrive 入口文案在中英文下均已填写。
func TestOneDriveLabel(t *testing.T) {
	if got := T(LangZH, OneDrive); got != "OneDrive" {
		t.Fatalf("zh OneDrive = %q, want OneDrive", got)
	}
	if got := T(LangEN, OneDrive); got != "OneDrive" {
		t.Fatalf("en OneDrive = %q, want OneDrive", got)
	}
}

// TestSpaceLine 校验卷容量行的中英文格式都存在且可被格式化。
func TestSpaceLine(t *testing.T) {
	if got := T(LangZH, SpaceLine); got != "可用 %s / 共 %s" {
		t.Fatalf("zh SpaceLine = %q, want 可用 %%s / 共 %%s", got)
	}
	if got := T(LangEN, SpaceLine); got != "%s free of %s" {
		t.Fatalf("en SpaceLine = %q, want %%s free of %%s", got)
	}
}

// TestLogsKeysTranslated 校验本地日志相关的全部文案在中英文下都已填写，
// 避免新增键只补了一半、界面出现空白按钮。
func TestLogsKeysTranslated(t *testing.T) {
	keys := []Key{
		Logs, LogsActionTitle, LogsOpenDir, LogsClear, LogsClearConfirm,
		LogsFilterAll, LogsFilterOps, LogsFilterErrors, LogsEmpty, LogsCleared,
		LogsOpCopy, LogsOpMove, LogsOpPaste, LogsOpTrash, LogsOpDelete,
		LogsOpError, LogsOpSystem, LogsOpPanic, LogsStatusOK, LogsStatusPartial,
		LogsStatusFailed, LogsStatusSkipped, LogsStatusWarn, LogsStatusCanceled,
	}
	for _, lang := range []Lang{LangZH, LangEN} {
		for _, k := range keys {
			if got := T(lang, k); got == "" {
				t.Fatalf("missing translation lang=%d key=%d", lang, k)
			}
		}
	}
}

// TestEmptyTrashKeysTranslated 校验清空回收站相关文案在中英文表格中均已填写，
// 避免新增键只补了一半导致界面出现空白按钮或弹窗。
func TestEmptyTrashKeysTranslated(t *testing.T) {
	keys := []Key{
		MenuEmptyTrash, EmptyTrashConfirmTitle, EmptyTrashConfirmOK,
		EmptyTrashConfirmOne, EmptyTrashConfirmMany,
	}
	for _, lang := range []Lang{LangZH, LangEN} {
		for _, k := range keys {
			if got := T(lang, k); got == "" {
				t.Fatalf("missing translation lang=%d key=%d", lang, k)
			}
		}
	}
}

func TestDirErrorKeysTranslated(t *testing.T) {
	keys := []Key{
		ErrBackToLastGood, ErrGoHome,
		DirNotExistTitle, DirNotExistHint,
		DirPermissionTitle, DirPermissionHint,
	}
	for _, k := range keys {
		if T(LangZH, k) == "" {
			t.Fatalf("missing ZH copy for key %d", k)
		}
		if T(LangEN, k) == "" {
			t.Fatalf("missing EN copy for key %d", k)
		}
	}
}
