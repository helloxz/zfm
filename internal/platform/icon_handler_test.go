package platform

import "testing"

// TestIconHandlerWiring 校验文件图标与类型图标两条注入通道互不影响，
// 渲染层用 HasIconHandler 一次性判断是否需要发起异步图标请求。
func TestIconHandlerWiring(t *testing.T) {
	SetFileIconHandler(nil)
	SetTypeIconHandler(nil)
	t.Cleanup(func() {
		SetFileIconHandler(nil)
		SetTypeIconHandler(nil)
	})

	if HasFileIconHandler() || HasTypeIconHandler() || HasIconHandler() {
		t.Fatal("expected no icon handlers before injection")
	}
	if _, err := TypeIcon("html", 96); err != ErrTypeIconUnsupported {
		t.Fatalf("TypeIcon without a handler = %v, want ErrTypeIconUnsupported", err)
	}

	SetTypeIconHandler(func(ext string, size int) ([]byte, error) {
		return []byte(ext), nil
	})
	if !HasTypeIconHandler() || !HasIconHandler() {
		t.Fatal("expected the type icon handler to be detected")
	}
	if HasFileIconHandler() {
		t.Fatal("expected the file icon channel to stay empty")
	}
	if got, err := TypeIcon("html", 96); err != nil || string(got) != "html" {
		t.Fatalf("TypeIcon(html) = %q, %v", got, err)
	}
	if _, err := FileIcon("/tmp/a.html", 96); err != ErrFileIconUnsupported {
		t.Fatalf("FileIcon = %v, want ErrFileIconUnsupported", err)
	}

	SetTypeIconHandler(nil)
	SetFileIconHandler(func(path string, size int) ([]byte, error) {
		return []byte(path), nil
	})
	if HasTypeIconHandler() {
		t.Fatal("expected the type icon channel to be cleared")
	}
	if got, err := FileIcon("/tmp/a.html", 96); err != nil || string(got) != "/tmp/a.html" {
		t.Fatalf("FileIcon = %q, %v", got, err)
	}
}
