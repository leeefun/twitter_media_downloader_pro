package discord

import (
	log "github.com/sirupsen/logrus"
)

func (b *Bot) deliverTask(channelID, text string) {
	session := b.getSession()
	if session == nil {
		return
	}
	if _, err := session.ChannelMessageSend(channelID, text); err != nil {
		log.Warnf("[bot-discord] Send notification failed channel_id=%s error=%q", channelID, err.Error())
	}
}

func (b *Bot) sendLogAlert(line string) {
	session := b.getSession()
	if session == nil {
		return
	}
	for _, userID := range b.config.AllowedUsers {
		channel, err := session.UserChannelCreate(userID)
		if err != nil {
			log.Warnf("[bot-discord] Create DM failed user_id=%s error=%q", userID, err.Error())
			continue
		}
		if _, err := session.ChannelMessageSend(channel.ID, "🔴 `"+escapeDiscord(line)+"`"); err != nil {
			log.Warnf("[bot-discord] Send log alert failed channel_id=%s error=%q", channel.ID, err.Error())
		}
	}
}

func escapeDiscord(s string) string {
	result := make([]byte, 0, len(s)*2)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '_', '*', '`', '~', '|', '>':
			result = append(result, '\\', c)
		default:
			result = append(result, c)
		}
	}
	return string(result)
}
