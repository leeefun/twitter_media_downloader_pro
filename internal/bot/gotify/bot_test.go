package gotify

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/unkmonster/tmd/internal/bot"
	"github.com/unkmonster/tmd/internal/config"
)

func TestBot_NotifyTaskChangesDoesNotRepeatTerminalTask(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		assert.Equal(t, "/message", r.URL.Path)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	b := NewBot(&config.GotifyBotConfig{
		ServerURL: server.URL,
		Token:     "test-token",
	}, nil)
	task := bot.TaskSnapshot{
		ID:      "task_test",
		Status:  bot.TaskStatusCompleted,
		Summary: &bot.TaskSummary{Downloaded: 1},
	}

	b.core.NotifyTasks([]bot.TaskSnapshot{task}, b.sendNotification)
	b.core.NotifyTasks([]bot.TaskSnapshot{task}, b.sendNotification)

	assert.Equal(t, 1, requests)
}

func TestBot_NotifyTaskChangesPrunesExpiredTasks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	b := NewBot(&config.GotifyBotConfig{ServerURL: server.URL, Token: "test-token"}, nil)
	first := bot.TaskSnapshot{ID: "task_one", Status: bot.TaskStatusCompleted}
	second := bot.TaskSnapshot{ID: "task_two", Status: bot.TaskStatusCompleted}

	b.core.NotifyTasks([]bot.TaskSnapshot{first}, b.sendNotification)
	b.core.NotifyTasks([]bot.TaskSnapshot{second}, b.sendNotification)

	assert.Equal(t, 1, b.core.NotifiedCount(), "expired tasks should be pruned from notified map")
}

func TestBotStopIsIdempotent(t *testing.T) {
	b := &Bot{}

	assert.NotPanics(t, func() {
		b.Stop()
		b.Stop()
	})
}
