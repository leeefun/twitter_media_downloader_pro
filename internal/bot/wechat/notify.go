package wechat

import "context"

func (b *Bot) deliverTask(userID, text string) {
	b.sendText(context.Background(), userID, text)
}

func (b *Bot) sendLogAlert(line string) {
	b.mu.Lock()
	userIDs := make([]string, 0, len(b.knownUsers))
	for uid := range b.knownUsers {
		userIDs = append(userIDs, uid)
	}
	b.mu.Unlock()

	for _, userID := range userIDs {
		b.sendText(context.Background(), userID, "🔴 "+line)
	}
}
