package feishu

import (
	"context"
	"strings"

	"github.com/chyroc/lark"
	log "github.com/sirupsen/logrus"

	"github.com/unkmonster/tmd/internal/bot"
)

func (b *Bot) handleMessage(_ context.Context, event *lark.EventV2IMMessageReceiveV1) {
	if event.Message.MessageType != lark.MsgTypeText {
		return
	}
	content, err := lark.UnwrapMessageContent(event.Message.MessageType, event.Message.Content)
	if err != nil {
		log.Warnf("[bot-feishu] Unwrap message failed message_type=%s error=%q", event.Message.MessageType, err.Error())
		return
	}
	text := strings.TrimSpace(content.Text.Text)
	if text == "" || !strings.HasPrefix(text, "/") {
		return
	}

	openID := event.Sender.SenderID.OpenID
	if !bot.IsAllowed(b.config.AllowedUsers, openID) {
		b.sendReply(event.Message.MessageID, bot.UnauthorizedText)
		return
	}

	b.mu.Lock()
	b.userChats[openID] = event.Message.ChatID
	b.mu.Unlock()

	fields := strings.Fields(text)
	cmd := strings.TrimPrefix(fields[0], "/")
	args := strings.Join(fields[1:], " ")
	reply := b.core.HandleCommand(openID, cmd, args, b.deliverTask)
	b.sendReply(event.Message.MessageID, reply)
}
