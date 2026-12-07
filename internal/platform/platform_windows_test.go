//go:build windows

package platform

import "testing"

func TestUsesNativeExecutableIcon(t *testing.T) {
	for _, ext := range []string{"exe", "msi"} {
		if !UsesNativeExecutableIcon(ext) {
			t.Fatalf("expected %q to use the native shell icon", ext)
		}
	}
	for _, ext := range []string{"lnk", "dll", "bat", "cmd", ""} {
		if UsesNativeExecutableIcon(ext) {
			t.Fatalf("expected %q to keep the in-app icon", ext)
		}
	}
}

func TestWrapFileIconCallsHandler(t *testing.T) {
	wrapped := wrapFileIcon(func(path string, size int) ([]byte, error) {
		return []byte(path), nil
	})
	if wrapped == nil {
		t.Fatal("expected wrapped handler")
	}
	got, err := wrapped("C:\\Windows\\notepad.exe", 96)
	if err != nil {
		t.Fatalf("wrapped handler returned error: %v", err)
	}
	if string(got) != "C:\\Windows\\notepad.exe" {
		t.Fatalf("unexpected handler result: %q", got)
	}
	if wrapFileIcon(nil) != nil {
		t.Fatal("expected nil handler to stay nil")
	}
}

func TestWrapFileIconSkipsRemotePaths(t *testing.T) {
	if !isRemotePath(`\\server\share\app.exe`) {
		t.Fatal("expected UNC path recognized as remote")
	}
	if !isRemotePath(`\\?\UNC\server\share\app.exe`) {
		t.Fatal("expected extended-length UNC path recognized as remote")
	}
	if isRemotePath(`C:\Windows\notepad.exe`) {
		t.Fatal("expected a local drive path not recognized as remote")
	}
	if isRemotePath(`\\?\C:\Windows\notepad.exe`) {
		t.Fatal("expected an extended-length local path not recognized as remote")
	}

	called := false
	wrapped := wrapFileIcon(func(path string, size int) ([]byte, error) {
		called = true
		return nil, nil
	})
	if _, err := wrapped(`\\server\share\app.exe`, 96); err == nil {
		t.Fatal("expected remote path to be skipped")
	}
	if called {
		t.Fatal("expected the shell handler not to run for a remote path")
	}
}
