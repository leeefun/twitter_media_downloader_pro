package bot

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPushCore_DedupAndPrune(t *testing.T) {
	core := NewPushCore(nil, true)
	var deliveries int
	deliver := func(title, body string) {
		deliveries++
	}

	taskOne := TaskSnapshot{
		ID:      "task_one",
		Status:  TaskStatusCompleted,
		Summary: &TaskSummary{Downloaded: 1},
	}
	taskTwo := TaskSnapshot{
		ID:     "task_two",
		Status: TaskStatusFailed,
		Error:  "boom",
	}

	core.NotifyTasks([]TaskSnapshot{taskOne}, deliver)
	core.NotifyTasks([]TaskSnapshot{taskOne}, deliver)
	assert.Equal(t, 1, deliveries)
	assert.Equal(t, 1, core.NotifiedCount())

	core.NotifyTasks([]TaskSnapshot{taskTwo}, deliver)
	assert.Equal(t, 2, deliveries)
	assert.Equal(t, 1, core.NotifiedCount())

	assert.NotPanics(t, func() {
		core.Stop()
		core.Stop()
		var zero *PushCore
		zero.Stop()
	})
}
