package fsops

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"time"
)

// SizeWalkLimits 限定一次目录大小统计的遍历预算，避免超大目录或网络卷长时间占用后台协程。
type SizeWalkLimits struct {
	MaxEntries int
	Timeout    time.Duration
}

// DefaultSizeWalkLimits 是属性弹窗采用的默认统计预算：
// 最多 20 万个条目、最长 3 秒，超出后返回已统计的部分结果并标记截断。
var DefaultSizeWalkLimits = SizeWalkLimits{
	MaxEntries: 200000,
	Timeout:    3 * time.Second,
}

// SizeStats 汇总目录递归统计结果（不包含 root 自身）。
type SizeStats struct {
	Bytes     int64 // 普通文件字节数总和
	Files     int64 // 文件数量（含符号链接）
	Dirs      int64 // 子目录数量
	Truncated bool  // 达到条目/时间上限，结果不完整
	Partial   bool  // 部分子目录无权限读取，结果不完整
	Err       error // root 自身无法读取
}

// WalkSize 在 ctx 约束下递归统计目录大小与条目数：
// 不跟随符号链接，权限错误跳过并标记 Partial，达到预算后立即停止并标记 Truncated。
// 该函数只做纯文件系统遍历，必须在后台 goroutine 调用，渲染帧禁止直接使用。
func WalkSize(ctx context.Context, root string, limits SizeWalkLimits) SizeStats {
	var st SizeStats
	if limits.MaxEntries <= 0 {
		limits.MaxEntries = DefaultSizeWalkLimits.MaxEntries
	}
	if limits.Timeout <= 0 {
		limits.Timeout = DefaultSizeWalkLimits.Timeout
	}

	walkCtx, cancel := context.WithTimeout(ctx, limits.Timeout)
	defer cancel()

	visited := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		// 每进入一个条目都检查取消/超时信号，保证关闭属性弹窗后遍历尽快停止
		if walkCtx.Err() != nil {
			st.Truncated = true
			return fs.SkipAll
		}
		if path == root {
			if walkErr != nil {
				st.Err = walkErr
				return fs.SkipAll
			}
			return nil
		}
		if walkErr != nil {
			// 单个子目录无权限时跳过，继续统计其余可读内容
			st.Partial = true
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}

		visited++
		if visited > limits.MaxEntries {
			st.Truncated = true
			return fs.SkipAll
		}
		if d.IsDir() {
			st.Dirs++
			return nil
		}

		st.Files++
		// 符号链接不是普通文件，不把链接目标的大小计入，避免跨卷/链接环放大统计
		if d.Type().IsRegular() {
			if info, infoErr := d.Info(); infoErr == nil {
				st.Bytes += info.Size()
			} else {
				st.Partial = true
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) && st.Err == nil {
		st.Err = err
	}
	return st
}
