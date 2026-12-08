package core

import "time"

// DeleteTask 描述一次正在后台执行的永久删除任务的只读快照。
// 与 TransferTask 一致：仅在主线程 DrainAsync 中更新，渲染帧零锁读取。
//
// 永久删除不可恢复，因此即使第一阶段不提供取消，也必须让用户看到「仍在进行」，
// 否则大目录或慢速磁盘上删除时界面看起来毫无反应，容易被误认为未生效而重复确认。
type DeleteTask struct {
	ID        uint64
	Count     int       // 本次待删除的顶层条目数
	Done      int       // 已处理的顶层条目数（含失败项）
	Current   string    // 当前正在删除的条目基名
	StartedAt time.Time // 用于短操作延迟显现宽限期（避免小文件删除时胶囊闪现）
}

// Progress 返回 [0, 1] 的顶层条目完成比例。
// 仅删除单个条目时无法估算内部进度，返回 -1 交由 UI 显示不确定进度条。
func (t DeleteTask) Progress() float64 {
	if t.Count <= 1 || t.Done <= 0 {
		return -1
	}
	p := float64(t.Done) / float64(t.Count)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

// upsertDeleteTask 新增或更新一条删除任务快照（主线程调用）。
func (s *AppState) upsertDeleteTask(task DeleteTask) {
	for i := range s.Deletes {
		if s.Deletes[i].ID == task.ID {
			s.Deletes[i] = task
			return
		}
	}
	s.Deletes = append(s.Deletes, task)
}

// removeDeleteTask 移除已结束的删除任务，并置空尾部指针避免快照残留（主线程调用）。
func (s *AppState) removeDeleteTask(id uint64) {
	for i := range s.Deletes {
		if s.Deletes[i].ID != id {
			continue
		}
		copy(s.Deletes[i:], s.Deletes[i+1:])
		s.Deletes[len(s.Deletes)-1] = DeleteTask{}
		s.Deletes = s.Deletes[:len(s.Deletes)-1]
		return
	}
}
