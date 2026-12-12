package telegram

import (
	"strconv"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	log "github.com/sirupsen/logrus"
)

func (b *Bot) deliverTask(scope, text string) {
	chatID, err := strconv.ParseInt(scope, 10, 64)
	if err != nil {
		return
	}
	b.sendText(chatID, text)
}

func (b *Bot) sendLogAlert(line string) {
	api := b.getAPI()
	if api == nil {
		return
	}
	for _, chatID := range b.config.AllowedUsers {
		msg := tgbotapi.NewMessage(chatID, "🔴 `"+escapeMD(line)+"`")
		msg.ParseMode = "markdown"
		if _, err := api.Send(msg); err != nil {
			log.Warnf("[bot-telegram] Send log alert failed chat_id=%d error=%q", chatID, err.Error())
		}
	}
}

func escapeMD(s string) string {
	s = strings.ReplaceAll(s, "_", "\\_")
	s = strings.ReplaceAll(s, "*", "\\*")
	s = strings.ReplaceAll(s, "`", "'")
	s = strings.ReplaceAll(s, "[", "\\[")
	return s
}
