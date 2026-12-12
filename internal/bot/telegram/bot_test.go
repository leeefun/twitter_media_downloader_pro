package telegram

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBot_EscapeMD(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"hello", "hello"},
		{"err: something_bad", `err: something\_bad`},
		{"error: *panic*", `error: \*panic\*`},
		{"backtick`here", "backtick'here"},
		{"[warn]", `\[warn]`},
	}
	for _, tt := range tests {
		got := escapeMD(tt.input)
		assert.Equal(t, tt.expected, got, "escapeMD(%q)", tt.input)
	}
}

func TestBotStopIsIdempotent(t *testing.T) {
	b := &Bot{}

	assert.NotPanics(t, func() {
		b.Stop()
		b.Stop()
	})
}
