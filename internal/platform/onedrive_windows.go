//go:build windows

package platform

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// oneDriveAccountsKey 是 OneDrive 客户端记录各登录账户同步根路径的注册表位置。
// 每个账户子键（Personal / Business1 / ...）下的 UserFolder 值指向该账户的本地同步根目录。
const oneDriveAccountsKey = `Software\Microsoft\OneDrive\Accounts`

// listOneDriveRoots 探测 Windows 本机已登录的 OneDrive 本地同步根：
//  1. 读取 HKCU\Software\Microsoft\OneDrive\Accounts 下各账户的 UserFolder（覆盖个人版/商业版多账户）；
//  2. 追加 %OneDrive% / %OneDriveConsumer% / %OneDriveCommercial% 环境变量兜底；
//  3. 只保留本地真实存在的目录，去重并稳定排序。
//
// 探测仅读取注册表与环境变量、校验本地目录，不启动 OneDrive.exe、不访问网络，
// 避免在启动阶段触发按需下载或同步，也避免云端/UNC 路径阻塞 UI 线程。
func listOneDriveRoots() []OneDriveRoot {
	candidates := oneDriveRegistryFolders()
	for _, env := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		if p := strings.TrimSpace(os.Getenv(env)); p != "" {
			candidates = append(candidates, p)
		}
	}
	return filterOneDriveRoots(candidates, func(p string) bool {
		// OneDrive 同步根正常位于本地磁盘；网络路径跳过 stat，避免失联共享或按需同步拖慢启动。
		if isRemotePath(p) {
			return false
		}
		info, err := os.Stat(p)
		return err == nil && info.IsDir()
	})
}

// oneDriveRegistryFolders 读取 OneDrive 账户注册表，返回各账户配置的 UserFolder。
// 注册表不存在、权限不足或结构残缺时静默跳过对应项，由环境变量兜底，不影响没有 OneDrive 的机器。
func oneDriveRegistryFolders() []string {
	accounts, err := registry.OpenKey(registry.CURRENT_USER, oneDriveAccountsKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer accounts.Close()

	names, err := accounts.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		sub, err := registry.OpenKey(accounts, name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		raw, valType, err := sub.GetStringValue("UserFolder")
		sub.Close()
		if err != nil || strings.TrimSpace(raw) == "" {
			continue
		}
		if valType == registry.EXPAND_SZ {
			// 兼容 REG_EXPAND_SZ 中可能存在的 %USERPROFILE% 等环境变量占位。
			if expanded, expandErr := registry.ExpandString(raw); expandErr == nil {
				raw = expanded
			}
		}
		out = append(out, strings.TrimSpace(raw))
	}
	return out
}
