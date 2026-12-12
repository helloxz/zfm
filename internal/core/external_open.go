package core

import (
	"os"
	"path/filepath"

	"zfm/internal/i18n"
	"zfm/internal/platform"
)

// EnqueueExternalOpen 记录一次来自系统或其他应用的外部打开请求（主线程调用）。
// 请求仅入队，由下一次 DrainAsync 与同帧内的其他请求合并后再交给后台解析：
// 多选「在访达中显示」会一次性送来多条路径，逐条建标签页会造成大量重复标签。
func (s *AppState) EnqueueExternalOpen(path string) {
	clean := platform.ExpandPath(path)
	if clean == "" {
		return
	}
	s.asyncMu.Lock()
	s.pendingOpens = append(s.pendingOpens, clean)
	s.asyncMu.Unlock()
	// 唤醒主线程渲染一帧，由 DrainAsync 合并落地
	s.Wake()
}

// externalOpenTarget 描述一次外部打开请求最终落地的目录及需要定位的条目。
type externalOpenTarget struct {
	dir        string
	selectPath string // 非空表示 Reveal 语义：目录加载完成后选中该条目
}

// externalOpenBatch 是后台解析完成、待主线程落地的一批外部打开请求。
type externalOpenBatch struct {
	targets []externalOpenTarget
	missing []string
}

// resolveExternalOpenTargets 归并外部打开请求：
//   - 目录：直接浏览该目录；
//   - 文件：多数应用的「在访达中显示」送来的是文件，此时落到父目录并记录定位目标；
//   - 同一目录的多条请求合并，只保留最后一次定位目标。
//
// 含文件系统 stat，必须在后台 goroutine 调用（冷启动阶段除外）。
func resolveExternalOpenTargets(paths []string) (targets []externalOpenTarget, missing []string) {
	targets = make([]externalOpenTarget, 0, len(paths))
	index := make(map[string]int, len(paths))

	for _, raw := range paths {
		clean := platform.ExpandPath(raw)
		if clean == "" {
			continue
		}
		info, err := os.Stat(clean)
		if err != nil {
			missing = append(missing, clean)
			continue
		}
		dir, selectPath := clean, ""
		if !info.IsDir() {
			dir, selectPath = filepath.Dir(clean), clean
		}
		if at, ok := index[dir]; ok {
			if selectPath != "" {
				targets[at].selectPath = selectPath
			}
			continue
		}
		index[dir] = len(targets)
		targets = append(targets, externalOpenTarget{dir: dir, selectPath: selectPath})
	}
	return targets, missing
}

// resolveExternalOpensAsync 在后台解析一批外部打开请求，结果通过操作队列回到主线程。
func (s *AppState) resolveExternalOpensAsync(paths []string) {
	s.loadGroup.Add(1)
	go func() {
		defer s.loadGroup.Done()
		targets, missing := resolveExternalOpenTargets(paths)
		batch := externalOpenBatch{targets: targets, missing: missing}
		s.asyncMu.Lock()
		s.pendingOps = append(s.pendingOps, opResult{externalOpen: &batch})
		wake := s.onWake
		s.asyncMu.Unlock()
		if wake != nil {
			wake()
		}
	}()
}

// OpenExternalPathsAtLaunch 处理随进程冷启动送达的打开请求：
// 未恢复上次会话时复用初始标签页，避免启动后多出一个停留在首页的空白标签；
// 若本次启动已恢复上次关闭前的标签页，则作为新标签页追加并激活，不覆盖用户原有会话。
// 此时尚在启动阶段且窗口未渲染，直接同步解析（与传统启动读盘处于同一阶段）。
func (s *AppState) OpenExternalPathsAtLaunch(paths []string) {
	targets, missing := resolveExternalOpenTargets(paths)
	s.applyExternalOpens(targets, !s.sessionRestored)
	s.toastMissingExternalOpens(missing)
}

// applyExternalOpens 将已解析的外部打开目标落地为标签页（主线程调用）。
// reuseActive 为 true 时首个目标复用当前激活标签页（冷启动首帧场景）。
func (s *AppState) applyExternalOpens(targets []externalOpenTarget, reuseActive bool) {
	for i, tgt := range targets {
		pane := s.ActivePane()
		if !reuseActive || i > 0 || pane == nil {
			pane = s.NewTab(tgt.dir).Active()
		} else {
			s.navigatePane(pane, tgt.dir)
		}
		if pane == nil || tgt.selectPath == "" {
			continue
		}
		pane.PendingSelectPath = tgt.selectPath
		// 目标目录与来源目录一致时会直接复用已有快照、不再触发加载，
		// 此时需要立即定位；否则交给目录加载完成后的 DrainAsync 处理。
		if !pane.Loading && len(pane.Visible) > 0 {
			s.applyPendingFocus(pane)
		}
	}
}

// toastMissingExternalOpens 对无法访问的外部路径给出失败提示（不阻塞打开其余路径）。
func (s *AppState) toastMissingExternalOpens(missing []string) {
	for _, path := range missing {
		s.pushToast(i18n.T(s.Lang, i18n.ToastOpenFailed), path, true)
	}
}
