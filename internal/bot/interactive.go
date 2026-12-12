package bot

import (
	"errors"
	"fmt"
	"sync"
)

const defaultRecentTasksLimit = 10

// InteractiveCore 封装交互式 bot（Telegram、Discord、飞书、微信）共用的命令分发、
// 会话任务追踪、终态通知和生命周期控制。
type InteractiveCore struct {
	runtime  Runtime
	markdown bool
	tracker  *TaskTracker

	stopCh   chan struct{}
	wg       sync.WaitGroup
	stopOnce sync.Once
}

// NewInteractiveCore 创建交互式 bot 核心引擎。
func NewInteractiveCore(runtime Runtime, markdown bool) *InteractiveCore {
	return &InteractiveCore{
		runtime:  runtime,
		markdown: markdown,
		tracker:  NewTaskTracker(),
		stopCh:   make(chan struct{}),
	}
}

// StartLoops 启动任务事件与错误日志订阅循环。
func (c *InteractiveCore) StartLoops(deliverTask func(scope, text string), onLogAlert func(line string)) {
	if c == nil || c.runtime == nil {
		return
	}
	c.runtime.WatchTasks(c.stopCh, &c.wg, func(tasks []TaskSnapshot) {
		c.NotifyTasks(tasks, deliverTask)
	})
	if onLogAlert != nil {
		c.runtime.WatchLogAlerts(c.stopCh, &c.wg, onLogAlert)
	}
}

// StopCh 返回停止信号通道，供平台轮询/重连协程监听。
func (c *InteractiveCore) StopCh() <-chan struct{} {
	if c == nil {
		return nil
	}
	return c.stopCh
}

// WG 返回平台辅助协程共享的 WaitGroup。
func (c *InteractiveCore) WG() *sync.WaitGroup {
	if c == nil {
		return nil
	}
	return &c.wg
}

// Stop 幂等地关闭停止通道并等待后台协程退出。beforeWait 在关闭通道前调用，afterWait 在 Wait 返回后调用。
func (c *InteractiveCore) Stop(beforeWait, afterWait func()) {
	if c == nil {
		return
	}
	c.stopOnce.Do(func() {
		if beforeWait != nil {
			beforeWait()
		}
		if c.stopCh != nil {
			close(c.stopCh)
		}
		c.wg.Wait()
		if afterWait != nil {
			afterWait()
		}
	})
}

// Tracker 返回底层会话任务追踪器。
func (c *InteractiveCore) Tracker() *TaskTracker {
	if c == nil {
		return nil
	}
	return c.tracker
}

// NotifyTasks 处理一批任务快照：释放所有终态任务的追踪归属，并为 completed/failed 任务投递通知。
func (c *InteractiveCore) NotifyTasks(tasks []TaskSnapshot, deliver func(scope, text string)) {
	if c == nil {
		return
	}
	type notification struct {
		scope string
		text  string
	}
	var notifications []notification
	for _, task := range tasks {
		if !task.Status.IsTerminal() {
			continue
		}
		scopes := c.tracker.Drain(task.ID)
		// 取消的任务不发通知，但必须从追踪表里移除以避免泄漏。
		if task.Status == TaskStatusCancelled || deliver == nil {
			continue
		}
		text := FormatTaskResult(task, c.markdown)
		for _, scope := range scopes {
			notifications = append(notifications, notification{scope: scope, text: text})
		}
	}
	for _, n := range notifications {
		deliver(n.scope, n.text)
	}
}

// HandleDownload 提交已解析的下载请求、登记会话归属并处理即时终态竞争，返回回复给用户的消息。
func (c *InteractiveCore) HandleDownload(scope string, req Request, deliverTask func(scope, text string)) string {
	if c == nil || c.runtime == nil {
		return EnqueueFailed
	}
	task, err := c.runtime.StartDownload(req)
	if err != nil {
		return fmt.Sprintf("Failed to enqueue download task: %s", err.Error())
	}
	c.tracker.Track(scope, task.ID)
	// 入队后 worker 可能在事件循环处理前就完成或失败，主动查一次以防漏推终态通知。
	if latest, ok := c.runtime.GetTask(task.ID); ok && latest.Status.IsTerminal() {
		c.NotifyTasks([]TaskSnapshot{latest}, deliverTask)
	}
	return DownloadStartedMessage(req.Target, task.ID, c.markdown)
}

// HandleDownloadRaw 解析文本形式的 /dl 参数并提交下载。
func (c *InteractiveCore) HandleDownloadRaw(scope, raw string, deliverTask func(scope, text string)) string {
	if raw == "" {
		return UsageDownload
	}
	req, err := ParseDownloadCommand(raw)
	if err != nil {
		if errors.Is(err, ErrInvalidListID) {
			return InvalidListIDText
		}
		if errors.Is(err, ErrInvalidScreenName) {
			return InvalidScreenNameText
		}
		return UsageDownloadShort
	}
	return c.HandleDownload(scope, req, deliverTask)
}

// HandleCommand 统一处理交互式命令（start/help、dl/download、status、cancel、tasks、stats）。
func (c *InteractiveCore) HandleCommand(scope, cmd, args string, deliverTask func(scope, text string)) string {
	switch cmd {
	case "start", "help":
		return HelpText
	case "dl", "download":
		return c.HandleDownloadRaw(scope, args, deliverTask)
	case "status":
		if args == "" {
			return UsageStatus
		}
		if c == nil || c.runtime == nil {
			return TaskNotFound
		}
		task, ok := c.runtime.GetTask(args)
		if !ok {
			return TaskNotFound
		}
		return FormatTaskStatus(task, c.markdown)
	case "cancel":
		if args == "" {
			return UsageCancel
		}
		if c == nil || c.runtime == nil {
			return TaskNotFound
		}
		return FormatCancelMessage(c.runtime.CancelTask(args), args, c.markdown)
	case "tasks":
		if c == nil || c.runtime == nil {
			return NoTasks
		}
		return FormatTaskList(c.runtime.ListTasks(), defaultRecentTasksLimit, c.markdown)
	case "stats":
		if c == nil || c.runtime == nil {
			return FormatTaskStats(TaskStats{})
		}
		return FormatTaskStats(c.runtime.TaskStats())
	default:
		return UnknownCommandText
	}
}
