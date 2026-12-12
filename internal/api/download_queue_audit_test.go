package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/unkmonster/tmd/internal/service"
)

// P1-2 修复回归：队列关闭后 Enqueue 必须返回明确错误（而不是静默丢弃），
// 使调用方能把拒绝的任务转为终态而非永久 queued。
func TestDownloadQueueEnqueueAfterCloseReturnsError(t *testing.T) {
	queue := &DownloadQueue{
		detached: make(map[string]struct{}),
	}
	queue.mu.Lock()
	queue.closed = true
	queue.mu.Unlock()

	err := queue.Enqueue(&Task{ID: "task_x", Status: TaskStatusQueued}, func(ctx context.Context, taskID string, reporter service.ProgressReporter) error {
		return nil
	})

	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrQueueClosed)
}

// P1-2 修复回归：enqueueTask 在队列关闭时把任务转为 Failed 终态并返回错误，
// 调用方（HTTP/Bot/Scheduler）不会再收到"已排队"但永不执行的假成功。
func TestEnqueueTaskRejectsWhenQueueClosed(t *testing.T) {
	server, db := createTestServer(t)
	defer db.Close()
	// 注入无 worker 的 closed 队列：Enqueue 在 closed 时直接拒绝，无需 worker。
	server.downloadQueue = &DownloadQueue{closed: true, detached: make(map[string]struct{})}

	task := server.taskManager.CreateTask(TaskTypeUserDownload, &UserDownloadTaskData{ScreenName: "someone"})
	err := server.EnqueueTask(task)

	assert.Error(t, err)
	got, ok := server.taskManager.GetTask(task.ID)
	require.True(t, ok)
	assert.Equal(t, TaskStatusFailed, got.Status, "rejected task must be terminal, not stuck queued")
	assert.NotEmpty(t, got.Error)
}

// P1-2 修复回归：buildAndEnqueueTask 入队失败时写入 503 并返回 false，
// HTTP 调用方不再得到 202 假成功。
func TestBuildAndEnqueueTaskWrites503WhenQueueClosed(t *testing.T) {
	server, db := createTestServer(t)
	defer db.Close()
	server.downloadQueue = &DownloadQueue{closed: true, detached: make(map[string]struct{})}

	task := server.taskManager.CreateTask(TaskTypeUserDownload, &UserDownloadTaskData{ScreenName: "someone"})

	// 用最小 recorder + 请求构造（buildAndEnqueueTask 只写响应，不读请求）。
	w := &stubResponseWriter{header: make(map[string][]string)}
	ok := server.buildAndEnqueueTask(w, task)

	assert.False(t, ok)
	assert.Equal(t, 503, w.statusCode)
	got, exists := server.taskManager.GetTask(task.ID)
	require.True(t, exists)
	assert.Equal(t, TaskStatusFailed, got.Status)
}

func TestBuildAndEnqueueTaskMarksMapperFailureFailed(t *testing.T) {
	server, db := createTestServer(t)
	defer db.Close()
	// A non-nil queue makes EnqueueTask reach the mapper before admission. No
	// worker is necessary because the unsupported task fails during mapping.
	server.downloadQueue = &DownloadQueue{detached: make(map[string]struct{})}

	task := server.taskManager.CreateTask(TaskType("unsupported"), nil)
	w := &stubResponseWriter{header: make(map[string][]string)}

	ok := server.buildAndEnqueueTask(w, task)

	assert.False(t, ok)
	assert.Equal(t, http.StatusInternalServerError, w.statusCode)
	got, exists := server.taskManager.GetTask(task.ID)
	require.True(t, exists)
	assert.Equal(t, TaskStatusFailed, got.Status)
	assert.NotEmpty(t, got.Error)
}

// stubResponseWriter 最小 http.ResponseWriter 实现（测试用）。
type stubResponseWriter struct {
	header     http.Header
	statusCode int
	body       []byte
}

func (w *stubResponseWriter) Header() http.Header  { return w.header }
func (w *stubResponseWriter) WriteHeader(code int) { w.statusCode = code }
func (w *stubResponseWriter) Write(b []byte) (int, error) {
	w.body = append(w.body, b...)
	return len(b), nil
}

var _ = sync.Once{}
var _ = errors.Is
var _ = time.Second

func TestDownloadQueueStatus_CountsJobsNotHeldTargets(t *testing.T) {
	server, db := createTestServer(t)
	defer db.Close()

	queue := &DownloadQueue{
		server:      server,
		cancelGrace: 20 * time.Millisecond,
		heldTargets: make(map[targetKey]string),
		detached:    make(map[string]struct{}),
		workerDone:  make(chan struct{}),
	}
	queue.cond = sync.NewCond(&queue.mu)
	go queue.workerLoop()
	defer queue.CloseAndWait(time.Second)

	started := make(chan struct{})
	release := make(chan struct{})
	task := server.taskManager.CreateTask(TaskTypeBatchDownload, &BatchDownloadTaskData{
		Users: []string{"alice", "bob", "carol"},
	})
	require.NoError(t, queue.Enqueue(task, func(ctx context.Context, taskID string, reporter service.ProgressReporter) error {
		close(started)
		<-release
		return nil
	}))

	<-started
	pending, active, detached := queue.Status()
	assert.Equal(t, 0, pending)
	assert.Equal(t, 1, active, "multi-target batch job must report 1 active job, not len(heldTargets)")
	assert.Equal(t, 0, detached)

	// Cancelling without releasing triggers detach after cancelGrace; active must drop to 0 while detached is 1.
	server.taskManager.CancelTask(task.ID)
	require.Eventually(t, func() bool {
		_, a, d := queue.Status()
		return a == 0 && d == 1
	}, time.Second, 10*time.Millisecond)

	close(release)
	require.Eventually(t, func() bool {
		p, a, d := queue.Status()
		return p == 0 && a == 0 && d == 0
	}, time.Second, 10*time.Millisecond)
}

func TestHandleLogStream_InvalidLevelReturns400WithoutSSEHeaders(t *testing.T) {
	server, db := createTestServer(t)
	defer db.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/logs/stream?level=bogus", nil)
	rr := httptest.NewRecorder()
	server.handleLogStream(rr, req)

	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.NotContains(t, rr.Header().Get("Content-Type"), "text/event-stream")
	assert.NotContains(t, rr.Body.String(), ": connected")
}

func TestDecodeOptionalBody_OversizedReturns413(t *testing.T) {
	server, db := createTestServer(t)
	defer db.Close()

	oversized := `{"no_retry":true,"pad":"` + strings.Repeat("a", defaultJSONBodyLimit+64) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/alice/download", strings.NewReader(oversized))
	rr := httptest.NewRecorder()
	var dest UserDownloadTaskData

	ok := server.decodeOptionalBody(rr, req, "user_download", &dest)
	assert.False(t, ok)
	assert.Equal(t, http.StatusRequestEntityTooLarge, rr.Code)
}
