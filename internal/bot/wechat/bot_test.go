package wechat

import (
	"testing"

	"github.com/stretchr/testify/assert"

	botpkg "github.com/unkmonster/tmd/internal/bot"
	"github.com/unkmonster/tmd/internal/config"
)

func TestBot_NotifyTaskChanges(t *testing.T) {
	sut := NewBot(&config.WeChatBotConfig{}, nil)

	// 无匹配会话的已完成任务不应发送通知或崩溃
	sut.core.NotifyTasks([]botpkg.TaskSnapshot{
		{ID: "task_orphan", Status: botpkg.TaskStatusCompleted, Summary: &botpkg.TaskSummary{Downloaded: 1}},
	}, sut.deliverTask)

	// 运行中任务保留追踪
	sut.core.Tracker().Track("user1", "task_run")
	sut.core.NotifyTasks([]botpkg.TaskSnapshot{
		{ID: "task_run", Status: botpkg.TaskStatusRunning},
	}, sut.deliverTask)
	assert.Equal(t, 1, sut.core.Tracker().Pending("user1"),
		"running tasks should not be cleaned up")

	// 已取消任务释放追踪但不触发发送
	sut.core.Tracker().Track("user2", "task_cancel")
	sut.core.NotifyTasks([]botpkg.TaskSnapshot{
		{ID: "task_cancel", Status: botpkg.TaskStatusCancelled},
	}, sut.deliverTask)
	assert.Equal(t, 0, sut.core.Tracker().Pending("user2"),
		"cancelled tasks should be dropped from the tracker")

	sut.core.NotifyTasks(nil, sut.deliverTask)
}

func TestBotStopIsIdempotent(t *testing.T) {
	b := &Bot{}

	assert.NotPanics(t, func() {
		b.Stop()
		b.Stop()
	})
}
