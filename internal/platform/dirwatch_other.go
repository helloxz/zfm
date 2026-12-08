//go:build !darwin && !windows

package platform

// DirWatcher 在非 macOS/Windows 平台提供空实现，保持跨平台统一调用面。
type DirWatcher struct{}

func NewDirWatcher(_ func(DirWatchEvent)) (*DirWatcher, error) {
	return &DirWatcher{}, nil
}

func (w *DirWatcher) SetPaths(_ []string) {}

func (w *DirWatcher) Close() error { return nil }
