package feishu

import (
	"context"

	log "github.com/sirupsen/logrus"
)

func (b *Bot) deliverTask(openID, text string) {
	b.mu.Lock()
	chatID, ok := b.userChats[openID]
	b.mu.Unlock()
	if !ok {
		return
	}
	b.sendText(chatID, text)
}

func (b *Bot) sendLogAlert(line string) {
	cli := b.getClient()
	if cli == nil {
		return
	}
	b.mu.Lock()
	chatIDs := make([]string, 0, len(b.userChats))
	for _, chatID := range b.userChats {
		chatIDs = append(chatIDs, chatID)
	}
	b.mu.Unlock()

	for _, chatID := range chatIDs {
		if _, _, err := cli.Message.Send().ToChatID(chatID).SendText(context.Background(), "🔴 "+line); err != nil {
			log.Warnf("[bot-feishu] Send log alert failed chat_id=%s error=%q", chatID, err.Error())
		}
	}
}
