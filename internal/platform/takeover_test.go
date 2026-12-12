package platform

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestSystemFileViewerHandlerInjection 覆盖接管能力的注入点与默认降级路径，
// 确保单测不会真的改写系统默认打开方式。
func TestSystemFileViewerHandlerInjection(t *testing.T) {
	var applied []bool
	SetSystemFileViewerHandlers(
		func() bool { return true },
		func(enable bool) error {
			applied = append(applied, enable)
			return nil
		},
		func() (bool, error) { return true, nil },
	)
	defer SetSystemFileViewerHandlers(nil, nil, nil)

	if !SystemFileViewerSupported() {
		t.Fatal("expected supported with injected handlers")
	}
	if err := SetSystemFileViewerTakenOver(true); err != nil {
		t.Fatalf("take over: %v", err)
	}
	if len(applied) != 1 || !applied[0] {
		t.Fatalf("expected one takeover call, got %v", applied)
	}
	taken, err := IsSystemFileViewerTakenOver()
	if err != nil || !taken {
		t.Fatalf("expected taken over, got %v err=%v", taken, err)
	}
}

// TestSystemFileViewerUnsupported 覆盖平台不支持时的统一错误，供上层静默隐藏入口。
func TestSystemFileViewerUnsupported(t *testing.T) {
	SetSystemFileViewerHandlers(func() bool { return false }, nil, nil)
	defer SetSystemFileViewerHandlers(nil, nil, nil)

	if SystemFileViewerSupported() {
		t.Fatal("expected unsupported")
	}
	if err := SetSystemFileViewerTakenOver(true); !errors.Is(err, ErrSystemFileViewerUnsupported) {
		t.Fatalf("expected ErrSystemFileViewerUnsupported, got %v", err)
	}
	if _, err := IsSystemFileViewerTakenOver(); !errors.Is(err, ErrSystemFileViewerUnsupported) {
		t.Fatalf("expected ErrSystemFileViewerUnsupported, got %v", err)
	}
}

// TestMyGoMacOSDocumentTypesRegistration 守护 mygo.json 中 macOS 接管访达所需的文档类型声明，
// 防止后续改配置时丢失 Folder（Editor/fold/public.folder）或 AllFiles（*/Viewer），
// 导致 LaunchServices 拒绝将「在访达中显示」的普通文件路由给 ZFM。
func TestMyGoMacOSDocumentTypesRegistration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "mygo.json"))
	if err != nil {
		t.Fatalf("read mygo.json: %v", err)
	}
	var cfg struct {
		MacOS struct {
			InfoPlist struct {
				DocumentTypes []struct {
					Name         string   `json:"CFBundleTypeName"`
					Role         string   `json:"CFBundleTypeRole"`
					Rank         string   `json:"LSHandlerRank"`
					ContentTypes []string `json:"LSItemContentTypes"`
					OSTypes      []string `json:"CFBundleTypeOSTypes"`
					Extensions   []string `json:"CFBundleTypeExtensions"`
				} `json:"CFBundleDocumentTypes"`
			} `json:"infoPlist"`
		} `json:"macos"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}

	var hasFolder, hasAllFiles bool
	for _, dt := range cfg.MacOS.InfoPlist.DocumentTypes {
		if slices.Contains(dt.ContentTypes, "public.folder") {
			hasFolder = true
			if dt.Role != "Editor" {
				t.Errorf("Folder CFBundleTypeRole = %q, want %q", dt.Role, "Editor")
			}
			if dt.Rank != "Alternate" {
				t.Errorf("Folder LSHandlerRank = %q, want %q", dt.Rank, "Alternate")
			}
			if !slices.Contains(dt.OSTypes, "fold") {
				t.Errorf("Folder CFBundleTypeOSTypes = %v, want to contain %q", dt.OSTypes, "fold")
			}
		}
		if slices.Contains(dt.Extensions, "*") {
			hasAllFiles = true
			if dt.Role != "Viewer" {
				t.Errorf("AllFiles CFBundleTypeRole = %q, want %q", dt.Role, "Viewer")
			}
			if dt.Rank != "Alternate" {
				t.Errorf("AllFiles LSHandlerRank = %q, want %q", dt.Rank, "Alternate")
			}
		}
	}
	if !hasFolder {
		t.Fatal("mygo.json missing public.folder entry in macos.infoPlist.CFBundleDocumentTypes")
	}
	if !hasAllFiles {
		t.Fatal("mygo.json missing AllFiles (*) entry in macos.infoPlist.CFBundleDocumentTypes")
	}
}
