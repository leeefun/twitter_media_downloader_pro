package bot

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRuntime struct {
	mu           sync.Mutex
	tasks        map[string]TaskSnapshot
	startSnap    TaskSnapshot
	startErr     error
	immediateEnd bool
	cancelRes    CancelResult
	stats        TaskStats
	cancelledID  string
	lastReq      Request
}

func (f *fakeRuntime) StartDownload(req Request) (TaskSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReq = req
	if f.startErr != nil {
		return f.startSnap, f.startErr
	}
	snap := f.startSnap
	if f.immediateEnd {
		snap.Status = TaskStatusFailed
		snap.Error = "boom"
	}
	if f.tasks == nil {
		f.tasks = make(map[string]TaskSnapshot)
	}
	f.tasks[snap.ID] = snap
	return snap, nil
}

func (f *fakeRuntime) GetTask(taskID string) (TaskSnapshot, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	snap, ok := f.tasks[taskID]
	return snap, ok
}

func (f *fakeRuntime) ListTasks() []TaskSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]TaskSnapshot, 0, len(f.tasks))
	for _, s := range f.tasks {
		out = append(out, s)
	}
	return out
}

func (f *fakeRuntime) CancelTask(taskID string) CancelResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelledID = taskID
	return f.cancelRes
}

func (f *fakeRuntime) TaskStats() TaskStats {
	return f.stats
}

func (f *fakeRuntime) WatchTasks(<-chan struct{}, *sync.WaitGroup, func([]TaskSnapshot)) {}
func (f *fakeRuntime) WatchLogAlerts(<-chan struct{}, *sync.WaitGroup, func(string))     {}

func TestInteractiveCore_CommandsAndLifecycle(t *testing.T) {
	rt := &fakeRuntime{
		startSnap: TaskSnapshot{ID: "task_1", Type: "user_download", Status: TaskStatusQueued},
		cancelRes: CancelResultCancelled,
		stats:     TaskStats{Queued: 1, Total: 1},
	}
	core := NewInteractiveCore(rt, true)

	assert.Equal(t, HelpText, core.HandleCommand("chat-1", "start", "", nil))
	assert.Equal(t, HelpText, core.HandleCommand("chat-1", "help", "", nil))
	assert.Equal(t, UnknownCommandText, core.HandleCommand("chat-1", "nope", "", nil))
	assert.Equal(t, UsageDownload, core.HandleCommand("chat-1", "dl", "", nil))
	assert.Equal(t, InvalidListIDText, core.HandleCommand("chat-1", "dl", "list abc", nil))
	assert.Equal(t, InvalidScreenNameText, core.HandleCommand("chat-1", "dl", "bad-name!", nil))

	reply := core.HandleCommand("chat-1", "dl", "@elonmusk sp=true", nil)
	assert.Contains(t, reply, "elonmusk")
	assert.Contains(t, reply, "\x60task_1\x60")
	assert.Equal(t, 1, core.Tracker().Pending("chat-1"))
	assert.Equal(t, "elonmusk", rt.lastReq.Target)
	assert.True(t, rt.lastReq.Flags.SkipProfile)

	statusReply := core.HandleCommand("chat-1", "status", "task_1", nil)
	assert.Contains(t, statusReply, "\x60task_1\x60")
	assert.Equal(t, TaskNotFound, core.HandleCommand("chat-1", "status", "missing", nil))

	cancelReply := core.HandleCommand("chat-1", "cancel", "task_1", nil)
	assert.Contains(t, cancelReply, "Cancelling")
	assert.Equal(t, "task_1", rt.cancelledID)

	assert.Contains(t, core.HandleCommand("chat-1", "tasks", "", nil), "Recent Tasks:")
	assert.Contains(t, core.HandleCommand("chat-1", "stats", "", nil), "Total: 1")

	core.NotifyTasks([]TaskSnapshot{{ID: "task_1", Status: TaskStatusCancelled}}, nil)
	assert.Equal(t, 0, core.Tracker().Pending("chat-1"))

	assert.NotPanics(t, func() {
		core.Stop(nil, nil)
		core.Stop(nil, nil)
		var zero *InteractiveCore
		zero.Stop(nil, nil)
	})
}

func TestInteractiveCore_ImmediateTerminalAndFailure(t *testing.T) {
	t.Run("enqueue failure", func(t *testing.T) {
		rt := &fakeRuntime{startErr: errors.New("queue full")}
		core := NewInteractiveCore(rt, false)
		reply := core.HandleCommand("u1", "dl", "alice", nil)
		assert.Contains(t, reply, "queue full")
		assert.Equal(t, 0, core.Tracker().Pending("u1"))
	})

	t.Run("immediate terminal notifies and drains", func(t *testing.T) {
		rt := &fakeRuntime{
			startSnap:    TaskSnapshot{ID: "task_fast", Type: "user_download", Status: TaskStatusQueued},
			immediateEnd: true,
		}
		core := NewInteractiveCore(rt, false)
		var delivered []string
		reply := core.HandleCommand("u1", "dl", "alice", func(scope, text string) {
			delivered = append(delivered, scope+":"+text)
		})
		assert.Contains(t, reply, "task_fast")
		require.Len(t, delivered, 1)
		assert.Contains(t, delivered[0], "u1:❌ Task task_fast failed")
		assert.Equal(t, 0, core.Tracker().Pending("u1"))
	})
}
