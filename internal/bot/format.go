package bot

import (
	"fmt"
	"strings"
)

// codeText 在 markdown 模式下把文本包成行内代码，避免任务 ID 里的下划线被解析成斜体。
func codeText(value string, markdown bool) string {
	if !markdown || value == "" {
		return value
	}
	return "\x60" + value + "\x60"
}

// FormatTaskStatus 渲染单个任务的状态文本，供 /status 命令输出。
func FormatTaskStatus(task TaskSnapshot, markdown bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task: %s\nType: %s\nStatus: %s",
		codeText(task.ID, markdown), codeText(task.Type, markdown), codeText(string(task.Status), markdown))
	if task.Progress != nil {
		fmt.Fprintf(&b, "\nProgress: %d/%d (failed: %d)", task.Progress.Completed, task.Progress.Total, task.Progress.Failed)
	}
	if task.Error != "" {
		fmt.Fprintf(&b, "\nError: %s", task.Error)
	}
	return b.String()
}

// FormatTaskList 渲染最近任务列表；limit <= 0 表示不截断。
func FormatTaskList(tasks []TaskSnapshot, limit int, markdown bool) string {
	if len(tasks) == 0 {
		return NoTasks
	}
	if limit > 0 && len(tasks) > limit {
		tasks = tasks[:limit]
	}
	var b strings.Builder
	b.WriteString("Recent Tasks:")
	for _, task := range tasks {
		fmt.Fprintf(&b, "\n%s | %s | %s", codeText(task.ID, markdown), codeText(task.Type, markdown), codeText(string(task.Status), markdown))
		if task.Error != "" {
			fmt.Fprintf(&b, "\n  ❌ %s", task.Error)
		}
	}
	return b.String()
}

// FormatCancelMessage 渲染 /cancel 命令的回复文本。
func FormatCancelMessage(result CancelResult, taskID string, markdown bool) string {
	switch result {
	case CancelResultCancelled:
		return fmt.Sprintf("Cancelling %s...", codeText(taskID, markdown))
	case CancelResultNotCancellable:
		return TaskNotCancellable
	default:
		return TaskNotFound
	}
}

// FormatTaskStats 渲染 /stats 命令的回复文本。
func FormatTaskStats(stats TaskStats) string {
	var b strings.Builder
	b.WriteString("Task stats")
	fmt.Fprintf(&b, "\nQueued: %d · Running: %d · Completed: %d", stats.Queued, stats.Running, stats.Completed)
	fmt.Fprintf(&b, "\nFailed: %d · Cancelled: %d · Total: %d", stats.Failed, stats.Cancelled, stats.Total)
	return b.String()
}

// FormatTaskResult 渲染终态任务的完成或失败通知文本。
func FormatTaskResult(task TaskSnapshot, markdown bool) string {
	icon := "✅"
	if task.Status == TaskStatusFailed {
		icon = "❌"
	}
	text := fmt.Sprintf("%s Task %s %s", icon, codeText(task.ID, markdown), task.Status)
	if task.Summary != nil {
		text += fmt.Sprintf("\nDownloaded: %d, Failed: %d", task.Summary.Downloaded, task.Summary.Failed)
	}
	if task.Error != "" {
		text += fmt.Sprintf("\nError: %s", task.Error)
	}
	return text
}
