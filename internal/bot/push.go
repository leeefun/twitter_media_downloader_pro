package bot

import "sync"

// PushCore 封装单向推送 bot（Gotify、Pushover）共用的事件订阅、终态去重与日志告警逻辑。
type PushCore struct {
	runtime  Runtime
	markdown bool

	mu       sync.Mutex
	notified map[string]struct{}

	stopCh   chan struct{}
	wg       sync.WaitGroup
	stopOnce sync.Once
}

// NewPushCore 创建单向推送核心引擎。
func NewPushCore(runtime Runtime, markdown bool) *PushCore {
	return &PushCore{
		runtime:  runtime,
		markdown: markdown,
		notified: make(map[string]struct{}),
		stopCh:   make(chan struct{}),
	}
}

// Start 订阅任务变更与错误日志，并通过 deliver 发送通知。
func (p *PushCore) Start(deliver func(title, body string)) {
	if p == nil || p.runtime == nil {
		return
	}
	p.runtime.WatchTasks(p.stopCh, &p.wg, func(tasks []TaskSnapshot) {
		p.NotifyTasks(tasks, deliver)
	})
	p.runtime.WatchLogAlerts(p.stopCh, &p.wg, func(line string) {
		if deliver != nil {
			deliver("🔴 TMD Error", line)
		}
	})
}

// Stop 幂等地停止后台订阅协程。
func (p *PushCore) Stop() {
	if p == nil {
		return
	}
	p.stopOnce.Do(func() {
		if p.stopCh != nil {
			close(p.stopCh)
		}
		p.wg.Wait()
	})
}

// NotifyTasks 根据当前任务全量快照去重并推送终态通知。
func (p *PushCore) NotifyTasks(tasks []TaskSnapshot, deliver func(title, body string)) {
	if p == nil {
		return
	}
	var pending []TaskSnapshot

	p.mu.Lock()
	if p.notified == nil {
		p.notified = make(map[string]struct{})
	}
	// 事件携带当前任务全量快照，清理已从快照消失的历史 ID，防止去重表无限增长。
	live := make(map[string]struct{}, len(tasks))
	for _, task := range tasks {
		live[task.ID] = struct{}{}
	}
	for id := range p.notified {
		if _, ok := live[id]; !ok {
			delete(p.notified, id)
		}
	}
	for _, task := range tasks {
		if task.Status != TaskStatusCompleted && task.Status != TaskStatusFailed {
			continue
		}
		if _, ok := p.notified[task.ID]; ok {
			continue
		}
		p.notified[task.ID] = struct{}{}
		pending = append(pending, task)
	}
	p.mu.Unlock()

	if deliver == nil {
		return
	}
	for _, task := range pending {
		title := "❌ TMD Download Failed"
		if task.Status == TaskStatusCompleted {
			title = "✅ TMD Download Complete"
		}
		deliver(title, FormatTaskResult(task, p.markdown))
	}
}

// NotifiedCount 返回当前已记录的终态任务去重条目数。
func (p *PushCore) NotifiedCount() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.notified)
}
