//go:build windows

package fsops

import (
	"os/user"
	"path/filepath"

	"zfm/internal/platform"
)

// recycleBinDirsPlatform 枚举 Windows 当前用户在各可用盘符下的 $Recycle.Bin\<SID> 目录。
func recycleBinDirsPlatform() []string {
	u, err := user.Current()
	if err != nil || u.Uid == "" {
		return nil
	}
	vols := platform.Volumes()
	dirs := make([]string, 0, len(vols))
	for _, v := range vols {
		if v.Path == "" {
			continue
		}
		dirs = append(dirs, filepath.Join(v.Path, "$Recycle.Bin", u.Uid))
	}
	return dirs
}
