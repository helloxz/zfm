package platform

import (
	"os"
	"path/filepath"
	"testing"
)

// TestKnownFoldersFromHome 验证主目录探测只收集真实存在的目录，并按固定顺序返回。
func TestKnownFoldersFromHome(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"Desktop", "Downloads", "Pictures"} {
		if err := os.Mkdir(filepath.Join(home, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 同名普通文件不应被当成已知文件夹。
	if err := os.WriteFile(filepath.Join(home, "Documents"), []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := knownFoldersFromHome(home)
	want := []struct {
		id   KnownFolderID
		name string
	}{
		{KnownFolderDesktop, "Desktop"},
		{KnownFolderDownloads, "Downloads"},
		{KnownFolderPictures, "Pictures"},
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d folders, got %+v", len(want), got)
	}
	for i, item := range want {
		if got[i].ID != item.id {
			t.Fatalf("folder %d = %q, want %q", i, got[i].ID, item.id)
		}
		if got[i].Path != filepath.Join(home, item.name) {
			t.Fatalf("folder %d path = %q", i, got[i].Path)
		}
	}
}

// TestKnownFoldersFromHomeLocalizedNames 验证磁盘目录为本地化名称时仍能命中。
func TestKnownFoldersFromHomeLocalizedNames(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "文稿"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := knownFoldersFromHome(home)
	if len(got) != 1 || got[0].ID != KnownFolderDocuments {
		t.Fatalf("expected localized documents folder, got %+v", got)
	}
	if got[0].Path != filepath.Join(home, "文稿") {
		t.Fatalf("unexpected localized path: %q", got[0].Path)
	}
}

// TestKnownFoldersHandlerInjection 验证测试注入的探测实现优先生效。
func TestKnownFoldersHandlerInjection(t *testing.T) {
	defer SetKnownFoldersHandler(nil)
	SetKnownFoldersHandler(func() []KnownFolder {
		return []KnownFolder{{ID: KnownFolderDesktop, Path: "/virtual/Desktop"}}
	})
	got := KnownFolders()
	if len(got) != 1 || got[0].Path != "/virtual/Desktop" {
		t.Fatalf("unexpected injected folders: %+v", got)
	}
}
