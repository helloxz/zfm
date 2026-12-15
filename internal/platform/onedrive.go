package platform

import (
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// OneDriveRoot 描述 Windows 上一个已登录 OneDrive 账户的本地同步根目录。
type OneDriveRoot struct {
	Path string
}

var (
	oneDriveRootsMu sync.RWMutex
	oneDriveRootsFn func() []OneDriveRoot
)

// SetOneDriveRootsHandler 允许测试注入自定义 OneDrive 同步根探测实现，避免依赖运行机器的真实 OneDrive 账户。
func SetOneDriveRootsHandler(fn func() []OneDriveRoot) {
	oneDriveRootsMu.Lock()
	oneDriveRootsFn = fn
	oneDriveRootsMu.Unlock()
}

// OneDriveRoots 返回本机已登录 OneDrive 账户的本地同步根目录（仅 Windows 探测，其余平台恒为空）。
// 仅在启动构建侧边栏快速访问时调用一次，不在渲染帧内使用。
func OneDriveRoots() []OneDriveRoot {
	oneDriveRootsMu.RLock()
	fn := oneDriveRootsFn
	oneDriveRootsMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return listOneDriveRoots()
}

// filterOneDriveRoots 对候选同步根做规范化、有效性校验、去重与稳定排序：
//   - 跳过空值、相对路径与无效目录，避免侧边栏出现点击即报错的死项；
//   - 行去重与排序均按小写路径比较，符合 Windows 路径大小写不敏感语义；
//   - 按规范化路径升序排列，保证多账户入口顺序稳定（默认 OneDrive 目录排在商业版目录之前）。
func filterOneDriveRoots(candidates []string, valid func(string) bool) []OneDriveRoot {
	seen := make(map[string]struct{}, len(candidates))
	out := make([]OneDriveRoot, 0, len(candidates))
	for _, raw := range candidates {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if !filepath.IsAbs(p) {
			continue
		}
		if valid != nil && !valid(p) {
			continue
		}
		key := strings.ToLower(p)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, OneDriveRoot{Path: p})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path)
	})
	return out
}
