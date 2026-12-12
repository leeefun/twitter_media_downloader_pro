package discord

import (
	"errors"

	"github.com/bwmarrin/discordgo"
	log "github.com/sirupsen/logrus"

	"github.com/unkmonster/tmd/internal/bot"
)

func (b *Bot) registerCommands(session *discordgo.Session) error {
	commands := []*discordgo.ApplicationCommand{
		{
			Name:        "dl",
			Description: "Download tweets",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "target",
					Description: "Screen name or list ID",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "type",
					Description: "Download type: user, list, or foll",
					Required:    false,
					Choices: []*discordgo.ApplicationCommandOptionChoice{
						{Name: "user", Value: "user"},
						{Name: "list", Value: "list"},
						{Name: "following", Value: "foll"},
					},
				},
				{
					Type:        discordgo.ApplicationCommandOptionBoolean,
					Name:        "auto_follow",
					Description: "Auto-follow protected users (default false)",
					Required:    false,
				},
				{
					Type:        discordgo.ApplicationCommandOptionBoolean,
					Name:        "skip_profile",
					Description: "Skip profile/avatar download (default false)",
					Required:    false,
				},
				{
					Type:        discordgo.ApplicationCommandOptionBoolean,
					Name:        "no_retry",
					Description: "Skip retry on failure (default false)",
					Required:    false,
				},
				{
					Type:        discordgo.ApplicationCommandOptionBoolean,
					Name:        "follow_members",
					Description: "Follow all list members (default false)",
					Required:    false,
				},
			},
		},
		{
			Name:        "status",
			Description: "Check task status",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "task_id",
					Description: "Task ID",
					Required:    true,
				},
			},
		},
		{
			Name:        "cancel",
			Description: "Cancel a running task",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "task_id",
					Description: "Task ID",
					Required:    true,
				},
			},
		},
		{
			Name:        "tasks",
			Description: "List recent tasks",
		},
		{
			Name:        "stats",
			Description: "Show task statistics",
		},
		{
			Name:        "help",
			Description: "Show available commands",
		},
	}

	_, err := session.ApplicationCommandBulkOverwrite(session.State.User.ID, "", commands)
	return err
}

func (b *Bot) handleInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.Type != discordgo.InteractionApplicationCommand {
		return
	}

	data := i.ApplicationCommandData()
	if !bot.IsAllowed(b.config.AllowedUsers, userIDFromInteraction(i)) {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: bot.UnauthorizedText,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	if data.Name == "dl" {
		b.respond(s, i, b.handleDownloadInteraction(i.ChannelID, data))
		return
	}

	var arg string
	if len(data.Options) > 0 {
		arg = data.Options[0].StringValue()
	}
	b.respond(s, i, b.core.HandleCommand(i.ChannelID, data.Name, arg, b.deliverTask))
}

func (b *Bot) handleDownloadInteraction(channelID string, data discordgo.ApplicationCommandInteractionData) string {
	var dlType, target string
	var flags bot.DownloadOptions
	for _, opt := range data.Options {
		switch opt.Name {
		case "type":
			dlType = opt.StringValue()
		case "target":
			target = opt.StringValue()
		case "auto_follow":
			flags.AutoFollow = opt.BoolValue()
		case "follow_members":
			flags.FollowMembers = opt.BoolValue()
		case "skip_profile":
			flags.SkipProfile = opt.BoolValue()
		case "no_retry":
			flags.NoRetry = opt.BoolValue()
		}
	}
	kind, ok := bot.KindFromString(dlType)
	if !ok {
		return bot.UsageDownloadShort
	}
	req, err := bot.NewDownloadRequest(kind, target, flags)
	if err != nil {
		if errors.Is(err, bot.ErrInvalidListID) {
			return bot.InvalidListIDText
		}
		if errors.Is(err, bot.ErrInvalidScreenName) {
			return bot.InvalidScreenNameText
		}
		return bot.UsageDownloadShort
	}
	return b.core.HandleDownload(channelID, req, b.deliverTask)
}

func (b *Bot) respond(s *discordgo.Session, i *discordgo.InteractionCreate, content string) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: content,
		},
	}); err != nil {
		log.Warnf("[bot-discord] Respond failed error=%q", err.Error())
	}
}

// userIDFromInteraction 安全获取用户 ID，兼容频道和私聊。
func userIDFromInteraction(i *discordgo.InteractionCreate) string {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}
