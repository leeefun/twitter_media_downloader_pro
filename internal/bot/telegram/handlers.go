package telegram

import (
	"strconv"
	"strings"

	"github.com/unkmonster/tmd/internal/bot"
)

func (b *Bot) handleUpdates() {
	defer b.core.WG().Done()
	stopCh := b.core.StopCh()
	for {
		select {
		case <-stopCh:
			return
		case update, ok := <-b.updates:
			if !ok {
				return
			}
			if update.Message == nil || !update.Message.IsCommand() {
				continue
			}
			if update.Message.From == nil {
				continue // 频道匿名发帖或非用户消息，无法鉴权
			}
			if !bot.IsAllowed(b.config.AllowedUsers, update.Message.From.ID) {
				b.sendText(update.Message.Chat.ID, bot.UnauthorizedText)
				continue
			}
			scope := strconv.FormatInt(update.Message.Chat.ID, 10)
			reply := b.core.HandleCommand(scope, update.Message.Command(), strings.TrimSpace(update.Message.CommandArguments()), b.deliverTask)
			b.sendText(update.Message.Chat.ID, reply)
		}
	}
}
