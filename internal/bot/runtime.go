package bot

import "sync"

// TaskStatus 表示 bot 视角下的任务状态。
type TaskStatus string

const (
	TaskStatusQueued    TaskStatus = "queued"
	TaskStatusRunning   TaskStatus = "running"
	TaskStatusCompleted TaskStatus = "completed"
	TaskStatusFailed    TaskStatus = "failed"
	TaskStatusCancelled TaskStatus = "cancelled"
)

// IsTerminal 报告任务是否已进入终态（不再转换状态）。
func (s TaskStatus) IsTerminal() bool {
	return s == TaskStatusCompleted || s == TaskStatusFailed || s == TaskStatusCancelled
}

// TaskProgress 保存进行中任务的计数快照。
type TaskProgress struct {
	Completed int
	Total     int
	Failed    int
}

// TaskSummary 保存终态任务主阶段下载与失败计数。
type TaskSummary struct {
	Downloaded int
	Failed     int
}

// TaskSnapshot 是与具体 HTTP/API 模型解耦的任务只读视图。
type TaskSnapshot struct {
	ID       string
	Type     string
	Status   TaskStatus
	Progress *TaskProgress
	Summary  *TaskSummary
	Error    string
}

// TaskStats 表示各状态任务数量统计。
type TaskStats struct {
	Queued    int
	Running   int
	Completed int
	Failed    int
	Cancelled int
	Total     int
}

// CancelResult 表示取消任务操作的结果。
type CancelResult int

const (
	CancelResultNotFound CancelResult = iota
	CancelResultNotCancellable
	CancelResultCancelled
)

// Runtime 是 bot 平台适配器与后端任务系统交互的窄契约。
type Runtime interface {
	StartDownload(req Request) (TaskSnapshot, error)
	GetTask(taskID string) (TaskSnapshot, bool)
	ListTasks() []TaskSnapshot
	CancelTask(taskID string) CancelResult
	TaskStats() TaskStats
	WatchTasks(stopCh <-chan struct{}, wg *sync.WaitGroup, fn func([]TaskSnapshot))
	WatchLogAlerts(stopCh <-chan struct{}, wg *sync.WaitGroup, fn func(line string))
}
