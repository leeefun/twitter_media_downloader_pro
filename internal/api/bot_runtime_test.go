package api

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/unkmonster/tmd/internal/bot"
	"github.com/unkmonster/tmd/internal/consolelog"
)

func TestBotRuntime_StartDownloadAndQueries(t *testing.T) {
	// 队列不可用时 StartDownload 应返回错误并将任务标记为 failed
	noQueueRuntime := (&Server{taskManager: NewTaskManager(nil)}).BotRuntime()
	failedSnap, err := noQueueRuntime.StartDownload(bot.Request{Kind: bot.KindUser, Target: "alice"})
	require.Error(t, err)
	assert.Equal(t, bot.TaskStatusFailed, failedSnap.Status)

	server, db := createTestServer(t)
	defer db.Close()
	if server.downloadQueue != nil {
		server.downloadQueue.CloseAndWait(time.Second)
	}
	dq := &DownloadQueue{
		server:      server,
		pending:     make([]*downloadJob, 0),
		heldTargets: make(map[targetKey]string),
		detached:    make(map[string]struct{}),
	}
	dq.cond = sync.NewCond(&dq.mu)
	server.downloadQueue = dq

	rt := server.BotRuntime()

	reqList, err := bot.ParseDownloadCommand("list 12345 sp=true")
	require.NoError(t, err)
	listSnap, err := rt.StartDownload(reqList)
	require.NoError(t, err)
	assert.Equal(t, string(TaskTypeListDownload), listSnap.Type)

	got, ok := rt.GetTask(listSnap.ID)
	require.True(t, ok)
	assert.Equal(t, listSnap.ID, got.ID)

	list := rt.ListTasks()
	require.NotEmpty(t, list)

	reqFoll, err := bot.ParseDownloadCommand("foll elonmusk")
	require.NoError(t, err)
	follSnap, err := rt.StartDownload(reqFoll)
	require.NoError(t, err)
	assert.Equal(t, string(TaskTypeFollowingDownload), follSnap.Type)

	stats := rt.TaskStats()
	assert.GreaterOrEqual(t, stats.Total, 2)

	// 验证 CancelTask 会调用 downloadQueue.Wakeup() 唤醒等待者
	woken := make(chan struct{})
	waiting := make(chan struct{})
	go func() {
		dq.mu.Lock()
		close(waiting)
		dq.cond.Wait()
		dq.mu.Unlock()
		close(woken)
	}()
	<-waiting

	assert.Equal(t, bot.CancelResultCancelled, rt.CancelTask(follSnap.ID))
	select {
	case <-woken:
	case <-time.After(time.Second):
		t.Fatal("CancelTask did not wake download queue worker condition")
	}
	assert.Equal(t, bot.CancelResultNotCancellable, rt.CancelTask(follSnap.ID))
	assert.Equal(t, bot.CancelResultNotFound, rt.CancelTask("missing-task"))
}

func TestBotRuntime_WatchTasks(t *testing.T) {
	eb := NewEventBus()
	rt := (&Server{eventBus: eb}).BotRuntime()
	stopCh := make(chan struct{})
	var wg sync.WaitGroup
	got := make(chan []bot.TaskSnapshot, 1)

	rt.WatchTasks(stopCh, &wg, func(tasks []bot.TaskSnapshot) {
		select {
		case got <- tasks:
		default:
		}
	})

	eb.Publish("other", "ignored")
	eb.Publish("tasks", []*Task{{
		ID:     "task_1",
		Type:   TaskTypeUserDownload,
		Status: TaskStatusCompleted,
		Result: &TaskResult{Main: &TaskMainResult{Downloaded: 5, Failed: 1}},
	}})

	select {
	case snaps := <-got:
		require.Len(t, snaps, 1)
		assert.Equal(t, "task_1", snaps[0].ID)
		assert.Equal(t, bot.TaskStatusCompleted, snaps[0].Status)
		require.NotNil(t, snaps[0].Summary)
		assert.Equal(t, 5, snaps[0].Summary.Downloaded)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for WatchTasks callback")
	}
	close(stopCh)
	wg.Wait()
}

func TestIsBotAlertLogLine(t *testing.T) {
	tests := []struct {
		name string
		line string
		want bool
	}{
		{name: "text formatter error", line: `ERRO[2026-07-29T10:00:00+08:00] [download] failed`, want: true},
		{name: "text formatter fatal", line: `FATA[2026-07-29T10:00:00+08:00] [startup] failed`, want: true},
		{name: "info ignored", line: `INFO[2026-07-29T10:00:00+08:00] [download] complete`, want: false},
		{name: "warning ignored", line: `WARN[2026-07-29T10:00:00+08:00] [download] retrying`, want: false},
		{name: "kv error", line: `time="2026-07-29T10:00:00+08:00" level=error msg="[download] failed"`, want: true},
		{name: "kv fatal", line: `time="2026-07-29T10:00:00+08:00" level=fatal msg="[startup] failed"`, want: true},
		{name: "kv info ignored", line: `time="2026-07-29T10:00:00+08:00" level=info msg="[download] ok"`, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isBotAlertLogLine(tt.line); got != tt.want {
				t.Fatalf("isBotAlertLogLine() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestRunBotLogLoopResubscribesAfterOverflow(t *testing.T) {
	hub := consolelog.NewHub(10)
	stopCh := make(chan struct{})
	var workers sync.WaitGroup
	firstAlertStarted := make(chan struct{})
	releaseFirstAlert := make(chan struct{})
	recovered := make(chan string, 1)
	callCount := 0
	var callsMu sync.Mutex

	runBotLogLoop(hub, stopCh, &workers, func(line string) {
		callsMu.Lock()
		callCount++
		current := callCount
		callsMu.Unlock()
		if current == 1 {
			close(firstAlertStarted)
			<-releaseFirstAlert
			return
		}
		select {
		case recovered <- line:
		default:
		}
	})

	startDeadline := time.NewTimer(time.Second)
	startTicker := time.NewTicker(10 * time.Millisecond)
	for waiting := true; waiting; {
		hub.Add("ERRO[2026-08-09T00:00:00Z] first")
		select {
		case <-firstAlertStarted:
			waiting = false
		case <-startTicker.C:
		case <-startDeadline.C:
			startTicker.Stop()
			t.Fatal("first alert callback did not start")
		}
	}
	startDeadline.Stop()
	startTicker.Stop()
	for i := 0; i < 150; i++ {
		hub.Add(fmt.Sprintf("INFO[2026-08-09T00:00:00Z] queued-%d", i))
	}
	close(releaseFirstAlert)

	deadline := time.NewTimer(3 * time.Second)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for {
		select {
		case line := <-recovered:
			if line != "ERRO[2026-08-09T00:00:00Z] recovered" {
				t.Fatalf("unexpected recovered alert %q", line)
			}
			close(stopCh)
			workers.Wait()
			return
		case <-ticker.C:
			hub.Add("ERRO[2026-08-09T00:00:00Z] recovered")
		case <-deadline.C:
			close(stopCh)
			workers.Wait()
			t.Fatal("log loop did not recover after subscriber overflow")
		}
	}
}
