package core

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

// PropertiesSession 保存「显示简介 / 属性」弹窗的纯业务状态（不持有任何 UI 控件）。
// 打开瞬间仅消费目录快照中已有字段；大小统计、创建时间与权限全部在后台补齐，
// 渲染帧只读这些已格式化好的字符串。
type PropertiesSession struct {
	Open bool

	Path string
	Name string
	Kind fsops.EntryKind

	Loading         bool
	SizeText        string
	FileCount       int64
	DirCount        int64
	IsDir           bool
	FileCountText   string
	FolderCountText string
	LocationText    string
	CreatedText     string
	ModifiedText    string
	PermText        string
	LinkTarget      string
	Truncated       bool // 目录统计达到上限，SizeText 带 "≥" 前缀
	Partial         bool // 部分子目录无权限读取，大小可能不完整
	ErrMsg          string

	seq    uint64
	cancel context.CancelFunc
}

// propLoadingPlaceholder 是属性弹窗首帧的稳定占位符：
// 先把“创建时间 / 权限”等异步行按最终布局铺好，结果返回时只替换文字，
// 避免行数变化导致弹窗高度增长并重新居中，产生视觉上的跳闪。
const propLoadingPlaceholder = "…"

// propertiesResult 是后台元数据收集完成的一次快照。
// 通过 seq 与当前会话校验，快速切换目标或关闭弹窗后过期结果会被直接丢弃。
type propertiesResult struct {
	seq        uint64
	sizeBytes  int64
	files      int64
	dirs       int64
	isDir      bool
	created    time.Time
	hasCreated bool
	modTime    time.Time
	mode       os.FileMode
	linkTarget string
	truncated  bool
	partial    bool
	err        error
}

// OpenProperties 打开「显示简介 / 属性」弹窗并启动后台元数据收集。
// 明确禁止在 UI 渲染帧内做 stat 或目录遍历，因此这里立即返回可展示的快照，
// 真实大小、创建时间与权限由 goroutine 回填。
func (s *AppState) OpenProperties(entry fsops.Entry) {
	if entry.Path == "" {
		return
	}
	// 复用前先取消上一轮未完成的统计，防止多个目录同时遍历
	s.CloseProperties()

	sess := &s.Properties
	sess.Open = true
	sess.Path = entry.Path
	sess.Name = entry.Name
	if sess.Name == "" {
		sess.Name = filepath.Base(entry.Path)
	}
	sess.Kind = entry.Kind
	sess.IsDir = entry.IsDir || entry.Kind == fsops.KindApp
	sess.LocationText = filepath.Dir(entry.Path)
	sess.ModifiedText = entry.ModTimeText
	sess.Loading = true
	// 提前占位所有将由后台补齐的标量行，保证首帧与结果返回后的行数完全一致
	if platform.SupportsCreatedTime() {
		sess.CreatedText = propLoadingPlaceholder
	}
	if platform.SupportsPermissions() {
		sess.PermText = propLoadingPlaceholder
	}
	// 普通文件大小已在目录快照中，先展示避免第一帧出现“计算中…”闪烁；
	// .app 包在快照里被当作文件且 SizeText 为 "--"，仍需后台按目录统计。
	if !entry.IsDir && entry.Kind != fsops.KindApp && entry.SizeText != "" && entry.SizeText != "--" {
		sess.SizeText = entry.SizeText
	}

	sess.seq++
	seq := sess.seq
	target := entry.Path
	ctx, cancel := context.WithCancel(context.Background())
	sess.cancel = cancel

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		res := collectProperties(ctx, target)
		if ctx.Err() != nil {
			// 弹窗已关闭或切换了目标，放弃结果，不再唤醒主线程
			return
		}
		res.seq = seq
		s.enqueueOpResult(opResult{properties: &res})
	}()
}

// CloseProperties 关闭属性弹窗，立即取消后台遍历并清空引用。
func (s *AppState) CloseProperties() {
	sess := &s.Properties
	if !sess.Open && sess.cancel == nil && sess.Path == "" {
		return
	}
	if sess.cancel != nil {
		sess.cancel()
		sess.cancel = nil
	}
	sess.seq++
	sess.Open = false
	sess.Loading = false
	sess.Path = ""
	sess.Name = ""
	sess.Kind = fsops.KindFolder
	sess.SizeText = ""
	sess.FileCount = 0
	sess.DirCount = 0
	sess.IsDir = false
	sess.FileCountText = ""
	sess.FolderCountText = ""
	sess.LocationText = ""
	sess.CreatedText = ""
	sess.ModifiedText = ""
	sess.PermText = ""
	sess.LinkTarget = ""
	sess.Truncated = false
	sess.Partial = false
	sess.ErrMsg = ""
}

// collectProperties 在后台收集单个路径的完整属性。
// 目录会做一次带预算的递归统计；符号链接只展示自身信息与目标路径，不递归目标目录。
func collectProperties(ctx context.Context, path string) propertiesResult {
	var res propertiesResult

	info, err := platform.StatFile(path)
	if err != nil {
		res.err = err
		return res
	}

	res.mode = info.Mode
	res.modTime = info.ModTime
	res.created = info.Created
	res.hasCreated = info.HasCreated
	res.linkTarget = info.LinkTarget
	res.isDir = info.IsDir

	switch {
	case info.IsSymlink || !info.IsDir:
		res.sizeBytes = info.Size
	default:
		stats := fsops.WalkSize(ctx, path, fsops.DefaultSizeWalkLimits)
		if stats.Err != nil {
			res.err = stats.Err
			return res
		}
		res.sizeBytes = stats.Bytes
		res.files = stats.Files
		res.dirs = stats.Dirs
		res.truncated = stats.Truncated
		res.partial = stats.Partial
	}
	return res
}

// applyPropertiesResult 在主 UI 线程应用后台属性结果；过期结果（seq 不匹配）静默丢弃。
func (s *AppState) applyPropertiesResult(res propertiesResult) {
	sess := &s.Properties
	if !sess.Open || res.seq != sess.seq {
		return
	}

	sess.Loading = false
	if res.err != nil {
		sess.ErrMsg = res.err.Error()
		// 读取失败时收起占位符，避免错误状态下仍显示“计算中”
		sess.CreatedText = ""
		sess.PermText = ""
		return
	}

	sess.ErrMsg = ""
	sess.IsDir = res.isDir
	sess.SizeText = fsops.FormatSize(res.sizeBytes)
	if res.truncated {
		// 达到遍历预算时明确标注“至少”，避免把部分结果误读成精确值
		sess.SizeText = "≥ " + sess.SizeText
	}
	if res.isDir {
		sess.FileCount = res.files
		sess.DirCount = res.dirs
		sess.FileCountText = strconv.FormatInt(res.files, 10)
		sess.FolderCountText = strconv.FormatInt(res.dirs, 10)
	}
	if res.hasCreated {
		sess.CreatedText = formatPropTime(res.created)
	} else {
		sess.CreatedText = ""
	}
	if !res.modTime.IsZero() {
		sess.ModifiedText = formatPropTime(res.modTime)
	}
	if platform.SupportsPermissions() {
		sess.PermText = res.mode.String()
	} else {
		sess.PermText = ""
	}
	sess.LinkTarget = res.linkTarget
	sess.Truncated = res.truncated
	sess.Partial = res.partial
}

// formatPropTime 与文件列表保持一致的时间展示格式，避免属性弹窗出现两套时间格式。
func formatPropTime(t time.Time) string {
	return t.Format("2006-01-02 15:04")
}
