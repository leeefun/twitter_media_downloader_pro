package bot

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsAllowed(t *testing.T) {
	assert.True(t, IsAllowed([]string(nil), "any"))
	assert.True(t, IsAllowed([]int64{100, 200}, 100))
	assert.False(t, IsAllowed([]int64{100, 200}, 300))
}

func TestFormatTaskStatus(t *testing.T) {
	task := TaskSnapshot{
		ID:       "task_123",
		Type:     "user_download",
		Status:   TaskStatusRunning,
		Progress: &TaskProgress{Completed: 3, Total: 10, Failed: 1},
	}
	plain := FormatTaskStatus(task, false)
	assert.Contains(t, plain, "Task: task_123")
	assert.Contains(t, plain, "Progress: 3/10 (failed: 1)")

	marked := FormatTaskStatus(task, true)
	assert.Contains(t, marked, "\x60task_123\x60")

	task.Error = "boom"
	assert.Contains(t, FormatTaskStatus(task, false), "Error: boom")
}

func TestFormatTaskList(t *testing.T) {
	assert.Equal(t, NoTasks, FormatTaskList(nil, 10, false))

	tasks := []TaskSnapshot{
		{ID: "task_1", Type: "user_download", Status: TaskStatusCompleted},
		{ID: "task_2", Type: "list_download", Status: TaskStatusFailed, Error: "boom"},
	}
	text := FormatTaskList(tasks, 1, false)
	assert.Contains(t, text, "task_1")
	assert.NotContains(t, text, "task_2")
	assert.Contains(t, text, "Recent Tasks:")

	text = FormatTaskList(tasks, 0, true)
	assert.Contains(t, text, "task_2")
	assert.Contains(t, text, "❌ boom")
}

func TestFormatCancelMessage(t *testing.T) {
	assert.Contains(t, FormatCancelMessage(CancelResultCancelled, "task_1", true), "Cancelling")
	assert.Equal(t, TaskNotCancellable, FormatCancelMessage(CancelResultNotCancellable, "task_1", false))
	assert.Equal(t, TaskNotFound, FormatCancelMessage(CancelResultNotFound, "task_1", false))
}

func TestFormatTaskStats(t *testing.T) {
	text := FormatTaskStats(TaskStats{Queued: 1, Running: 2, Completed: 3, Failed: 4, Cancelled: 5, Total: 15})
	assert.Contains(t, text, "Queued: 1")
	assert.Contains(t, text, "Total: 15")
}

func TestFormatTaskResult(t *testing.T) {
	done := FormatTaskResult(TaskSnapshot{
		ID:      "task_1",
		Status:  TaskStatusCompleted,
		Summary: &TaskSummary{Downloaded: 10, Failed: 1},
	}, true)
	assert.Contains(t, done, "✅")
	assert.Contains(t, done, "\x60task_1\x60")
	assert.Contains(t, done, "Downloaded: 10, Failed: 1")

	failed := FormatTaskResult(TaskSnapshot{
		ID:     "task_2",
		Status: TaskStatusFailed,
		Error:  "something went wrong",
	}, false)
	assert.Contains(t, failed, "❌ Task task_2 failed")
	assert.Contains(t, failed, "Error: something went wrong")
}
