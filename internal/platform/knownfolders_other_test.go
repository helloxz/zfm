//go:build !darwin && !windows

package platform

import (
	"os"
	"path/filepath"
	"testing"
)

// TestReadXDGUserDirs 验证 user-dirs.dirs 的解析与 $HOME 展开。
func TestReadXDGUserDirs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user-dirs.dirs")
	content := "# comment\nXDG_DESKTOP_DIR=\"$HOME/桌面\"\nXDG_DOWNLOAD_DIR=\"$HOME/Downloads\"\nXDG_VIDEOS_DIR=\"/data/videos\"\nXDG_UNKNOWN_DIR=\"$HOME/nope\"\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got := readXDGUserDirs(path)
	if want := filepath.Join(HomeDir(), "桌面"); got[KnownFolderDesktop] != want {
		t.Fatalf("desktop = %q, want %q", got[KnownFolderDesktop], want)
	}
	if want := filepath.Join(HomeDir(), "Downloads"); got[KnownFolderDownloads] != want {
		t.Fatalf("downloads = %q, want %q", got[KnownFolderDownloads], want)
	}
	if got[KnownFolderMovies] != "/data/videos" {
		t.Fatalf("movies = %q, want /data/videos", got[KnownFolderMovies])
	}
}

// TestExpandXDGUserDirValue 覆盖相对路径与非绝对值的兜底行为。
func TestExpandXDGUserDirValue(t *testing.T) {
	if got := expandXDGUserDirValue("\"\""); got != "" {
		t.Fatalf("empty value expanded to %q", got)
	}
	if got := expandXDGUserDirValue("\"relative/path\""); got != "" {
		t.Fatalf("relative value expanded to %q", got)
	}
	if got := expandXDGUserDirValue("\"~/Pictures\""); got != filepath.Join(HomeDir(), "Pictures") {
		t.Fatalf("tilde value expanded to %q", got)
	}
}
