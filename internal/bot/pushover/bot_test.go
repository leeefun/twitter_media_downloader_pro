package pushover

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/unkmonster/tmd/internal/bot"
	"github.com/unkmonster/tmd/internal/config"
)

func TestBot_NewBotAndStopIsIdempotent(t *testing.T) {
	zero := &Bot{}
	b := NewBot(&config.PushoverBotConfig{Token: "t", User: "u"}, nil)
	assert.Equal(t, "pushover", b.Name())
	assert.Equal(t, bot.TaskStatus("completed"), bot.TaskStatusCompleted)

	assert.NotPanics(t, func() {
		zero.Stop()
		b.Stop()
		b.Stop()
	})
}
