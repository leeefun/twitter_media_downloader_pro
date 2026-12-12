package feishu

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/unkmonster/tmd/internal/config"
)

func TestBot_CallbackHandlerBeforeStartReturnsUnavailable(t *testing.T) {
	b := NewBot(&config.FeishuBotConfig{}, nil)
	req := httptest.NewRequest(http.MethodPost, b.CallbackPath(), nil)
	rec := httptest.NewRecorder()

	b.CallbackHandler().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestBotStopIsIdempotent(t *testing.T) {
	b := &Bot{}

	assert.NotPanics(t, func() {
		b.Stop()
		b.Stop()
	})
}
