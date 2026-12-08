//go:build !darwin && !windows && !linux

package platform

// DirWatcher 在尚未接入系统目录监听的类 Unix 平台提供空实现，保持跨平台统一调用面。
// 这些平台上目录变更由「窗口重新获得焦点时静默校验」兜底。
type DirWatcher struct{}

func NewDirWatcher(_ func(DirWatchEvent)) (*DirWatcher, error) {
	return &DirWatcher{}, nil
}

func (w *DirWatcher) SetPaths(_ []string) {}

func (w *DirWatcher) Close() error { return nil }
