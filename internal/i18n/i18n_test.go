package i18n

import (
	"runtime"
	"testing"
)

func TestPlatformTrashTerminology(t *testing.T) {
	defer applyPlatformStrings(runtime.GOOS == "windows")

	applyPlatformStrings(true)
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

	applyPlatformStrings(false)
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
}
