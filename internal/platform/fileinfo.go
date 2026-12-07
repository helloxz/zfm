package platform

import (
	"os"
	"time"
)

// FileStat 汇总「显示简介 / 属性」弹窗所需的单路径元数据。
// 通过 Lstat 获取，不跟随符号链接，避免链接环或跨卷遍历拖慢后台任务。
type FileStat struct {
	Size       int64
	Mode       os.FileMode
	ModTime    time.Time
	Created    time.Time
	HasCreated bool
	IsDir      bool
	IsSymlink  bool
	LinkTarget string
}

// StatFile 读取单个路径的元数据；stat 本身较快，但仍应在后台 goroutine 调用，
// 防止网络卷或休眠磁盘让渲染帧出现可感知的卡顿。
func StatFile(path string) (FileStat, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return FileStat{}, err
	}

	st := FileStat{
		Size:      info.Size(),
		Mode:      info.Mode(),
		ModTime:   info.ModTime(),
		IsDir:     info.IsDir(),
		IsSymlink: info.Mode()&os.ModeSymlink != 0,
	}
	st.Created, st.HasCreated = createdTime(info)
	if st.IsSymlink {
		if target, linkErr := os.Readlink(path); linkErr == nil {
			st.LinkTarget = target
		}
	}
	return st, nil
}
