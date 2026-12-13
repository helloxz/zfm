package core

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"zfm/internal/fsops"
	"zfm/internal/platform"
)

// maxPathSuggestions 限制补全下拉的最大候选数：继续输入即可缩小范围，
// 避免超大目录一次性塞满下拉并拖慢每帧构建。
const maxPathSuggestions = 50

// pathInputSplit 描述手动输入路径的拆分结果：目录部分与末段待补全前缀。
type pathInputSplit struct {
	dir    string // 目录部分（含末尾分隔符，保留用户的 "~/" 写法）；输入为纯相对名称时为空
	prefix string // 末段已输入内容，用于候选前缀过滤
}

// splitPathInput 以最后一个路径分隔符拆分输入内容，同时接受 "/" 与 "\"，
// 使 Windows 上两种写法都能补全。根目录（"/"、"C:\"）得到空前缀，
// 从而列出该层全部直属子目录。
func splitPathInput(raw string) pathInputSplit {
	i := strings.LastIndexAny(raw, `/\`)
	if i < 0 {
		return pathInputSplit{prefix: raw}
	}
	return pathInputSplit{dir: raw[:i+1], prefix: raw[i+1:]}
}

// suggestionBase 计算候选读取目录与选中项的拼接前缀：
//   - 含目录部分：保留用户写法（"~/" 继续保留，补全结果更短）；
//   - 纯相对名称：以当前面板目录为基准，选中后补全为绝对路径，避免依赖进程工作目录。
func suggestionBase(p *PaneState, split pathInputSplit) string {
	if split.dir == "" {
		return p.Path + string(filepath.Separator)
	}
	if strings.HasPrefix(split.dir, "~") || filepath.IsAbs(split.dir) {
		return split.dir
	}
	return filepath.Join(p.Path, split.dir) + string(filepath.Separator)
}

// pathSuggestTarget 依据当前输入计算拆分结果、选中项拼接前缀与待读取目录（已展开为绝对路径）。
func pathSuggestTarget(p *PaneState) (split pathInputSplit, base, dir string) {
	split = splitPathInput(p.PathInput)
	// 输入恰好等于当前目录（进入编辑时即是如此）：把整段视为目录部分，
	// 直接列出它的直属子目录，而不是将末级目录名当作父目录下的前缀。
	// "." 与 ".." 例外：它们本身就是要补全的前缀（如 "~/.s"），归一化后会等于当前目录，
	// 若照常短路就会把点前缀吞掉，导致隐藏目录永远无法补全。
	if p.PathInput != "" && platform.ExpandPath(p.PathInput) == p.Path &&
		split.prefix != "." && split.prefix != ".." {
		split = pathInputSplit{dir: p.Path + string(filepath.Separator)}
	}
	base = suggestionBase(p, split)
	return split, base, platform.ExpandPath(base)
}

// RefreshPathSuggestions 依据当前路径输入刷新补全候选。
// 必须由主线程调用：命中当前目录或最近一次目录缓存时只做内存前缀过滤；
// 其他目录交给后台 goroutine 轻量读取，结果经 pending 队列回主线程应用，
// 保证渲染帧内零磁盘访问、零排序重计算。
func (s *AppState) RefreshPathSuggestions() {
	p := s.ActivePane()
	if p == nil || !p.EditingPath {
		return
	}
	// 废纸篓与最近打开等虚拟路径没有真实直属子目录可补全
	if p.IsTrash() || p.IsVirtual() {
		p.clearPathSuggestions()
		return
	}

	split, base, dir := pathSuggestTarget(p)
	if dir == "" {
		p.SuggestDir = ""
		p.Suggestions = nil
		return
	}
	p.SuggestDir = base
	lowerPrefix := strings.ToLower(split.prefix)

	// 1) 当前目录：目录加载时已在后台收集并排序好直属子目录，直接内存过滤。
	//    路径编辑属于显式输入，候选不受「隐藏文件」开关限制：系统隐藏目录（如 /usr、~/Library）
	//    也必须能补全，否则手动路径输入会被悄悄挡住；但点开头目录不参与，避免主目录被点目录刷屏。
	if dir == p.Path {
		p.stopSuggestedRead()
		p.Suggestions = fsops.FilterSubdirs(p.Subdirs, lowerPrefix, true, maxPathSuggestions)
		return
	}

	// 2) 单槽缓存命中：同一父目录内来回输入或退格时避免重复读盘
	if s.suggestCacheDir == dir {
		p.stopSuggestedRead()
		p.Suggestions = fsops.FilterSubdirs(s.suggestCacheNames, lowerPrefix, true, maxPathSuggestions)
		return
	}

	// 3) 切换目录：先清空旧候选，避免旧目录名称被拼到新输入上；
	//    同一目录已有读取在途时不重复发起，结果返回后按最新前缀过滤。
	p.Suggestions = nil
	if p.suggestReadingDir == dir {
		return
	}
	s.startPathSuggestRead(p, dir)
}

// ApplyPathSuggestion 应用补全选中项：拼成完整路径后立即跳转。
func (s *AppState) ApplyPathSuggestion(name string) {
	p := s.ActivePane()
	if p == nil || name == "" {
		return
	}
	target := p.SuggestDir + name
	s.NavigateCurrent(target)
}

// startPathSuggestRead 在后台轻量读取 dir 的直属子目录，完成后投递到主线程队列。
func (s *AppState) startPathSuggestRead(p *PaneState, dir string) {
	p.stopSuggestedRead()
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelSuggest = cancel
	p.suggestReadingDir = dir
	paneID := p.ID

	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		names, err := fsops.ListSubdirs(ctx, dir)
		if errors.Is(err, context.Canceled) {
			return
		}
		s.asyncMu.Lock()
		s.pending = append(s.pending, loadResult{
			suggestOnly:  true,
			paneID:       paneID,
			suggestDir:   dir,
			suggestNames: names,
			err:          err,
		})
		wake := s.onWake
		s.asyncMu.Unlock()
		if wake != nil {
			wake()
		}
	}()
}

// stopSuggestedRead 中止后台补全读取并复位在途标记。
func (p *PaneState) stopSuggestedRead() {
	if p.cancelSuggest != nil {
		p.cancelSuggest()
		p.cancelSuggest = nil
	}
	p.suggestReadingDir = ""
}

// clearPathSuggestions 退出路径编辑或跳转后立即释放候选并中止后台读取，
// 避免已离开的目录继续占用内存与 goroutine。
func (p *PaneState) clearPathSuggestions() {
	p.stopSuggestedRead()
	p.SuggestDir = ""
	p.Suggestions = nil
}

// applyPathSuggestResult 在主线程应用后台补全结果：
// 仅当用户仍停在同一目录时才刷新候选，其余结果只进入单槽缓存供退格复用。
func (s *AppState) applyPathSuggestResult(p *PaneState, res loadResult) {
	// 成功或失败都写入单槽缓存：失败（无权限、目录不存在等）也缓存为空列表，
	// 避免用户继续输入时对同一目录反复发起注定失败的读盘。
	s.suggestCacheDir = res.suggestDir
	s.suggestCacheNames = nil
	if res.err == nil {
		s.suggestCacheNames = res.suggestNames
	}
	// 读取已结束（成功或失败），清除该目录的在途标记，允许后续重新发起
	if p.suggestReadingDir == res.suggestDir {
		p.stopSuggestedRead()
	}
	if !p.EditingPath || res.err != nil {
		return
	}
	split, base, dir := pathSuggestTarget(p)
	// 输入已转向其他目录时丢弃，避免把旧目录候选拼到新输入上
	if base != p.SuggestDir || dir != res.suggestDir {
		return
	}
	p.Suggestions = fsops.FilterSubdirs(res.suggestNames, strings.ToLower(split.prefix), true, maxPathSuggestions)
}
