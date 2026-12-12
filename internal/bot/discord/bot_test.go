package discord

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type deadlineRecordingConn struct {
	net.Conn
	deadlines []time.Time
}

func (c *deadlineRecordingConn) SetDeadline(deadline time.Time) error {
	c.deadlines = append(c.deadlines, deadline)
	return c.Conn.SetDeadline(deadline)
}

func TestApplyGatewayStartupDeadlineRestoresLongLivedSettings(t *testing.T) {
	session, err := discordgo.New("Bot token")
	require.NoError(t, err)
	session.Client.Timeout = 2 * time.Second
	session.Dialer.HandshakeTimeout = 3 * time.Second
	dialCalls := 0
	var recorded *deadlineRecordingConn
	var peer net.Conn
	session.Dialer.NetDialContext = func(context.Context, string, string) (net.Conn, error) {
		dialCalls++
		client, server := net.Pipe()
		peer = server
		recorded = &deadlineRecordingConn{Conn: client}
		return recorded, nil
	}

	restore, interrupt := applyGatewayStartupDeadline(session, 50*time.Millisecond)
	conn, err := session.Dialer.NetDialContext(context.Background(), "tcp", "example.invalid:443")
	require.NoError(t, err)
	defer conn.Close()
	defer peer.Close()
	assert.Equal(t, 50*time.Millisecond, session.Client.Timeout)
	assert.Equal(t, 50*time.Millisecond, session.Dialer.HandshakeTimeout)
	require.Len(t, recorded.deadlines, 1)
	assert.False(t, recorded.deadlines[0].IsZero())
	require.NotNil(t, interrupt)

	restore()

	assert.Equal(t, 2*time.Second, session.Client.Timeout)
	assert.Equal(t, 3*time.Second, session.Dialer.HandshakeTimeout)
	require.Len(t, recorded.deadlines, 2)
	assert.True(t, recorded.deadlines[1].IsZero())
	second, err := session.Dialer.NetDialContext(context.Background(), "tcp", "example.invalid:443")
	require.NoError(t, err)
	second.Close()
	peer.Close()
	assert.Equal(t, 2, dialCalls)
}

func TestBot_EscapeDiscord(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"hello", "hello"},
		{"err: something_bad", `err: something\_bad`},
		{"error: *panic*", `error: \*panic\*`},
		{"backtick`here", "backtick\\`here"},
		{"~strike~", "\\~strike\\~"},
		{"|pipe|", "\\|pipe\\|"},
		{">quote", "\\>quote"},
	}
	for _, tt := range tests {
		got := escapeDiscord(tt.input)
		assert.Equal(t, tt.expected, got, "escapeDiscord(%q)", tt.input)
	}
}

func TestBotStopIsIdempotent(t *testing.T) {
	b := &Bot{}

	assert.NotPanics(t, func() {
		b.Stop()
		b.Stop()
	})
}
