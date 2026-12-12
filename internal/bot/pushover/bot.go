package pushover

import (
	"net/http"
	"net/url"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/unkmonster/tmd/internal/bot"
	"github.com/unkmonster/tmd/internal/config"
)

// Bot 是 Pushover 推送 bot 实现（单向通知，无命令交互）。
type Bot struct {
	config *config.PushoverBotConfig
	core   *bot.PushCore
	client *http.Client
}

// NewBot 创建 Pushover bot 实例。
func NewBot(cfg *config.PushoverBotConfig, runtime bot.Runtime) *Bot {
	return &Bot{
		config: cfg,
		core:   bot.NewPushCore(runtime, false),
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Start 启动推送订阅。
func (b *Bot) Start() error {
	b.core.Start(b.sendNotification)
	log.Infof("[bot-pushover] Started device=%q sound=%q", b.config.Device, b.config.Sound)
	return nil
}

// Stop 停止推送订阅。
func (b *Bot) Stop() {
	if b.core != nil {
		b.core.Stop()
	}
}

// Name 返回 bot 名称。
func (b *Bot) Name() string { return "pushover" }

func (b *Bot) sendNotification(title, message string) {
	vals := url.Values{
		"token":   {b.config.Token},
		"user":    {b.config.User},
		"title":   {title},
		"message": {message},
	}
	if b.config.Device != "" {
		vals.Set("device", b.config.Device)
	}
	if b.config.Sound != "" {
		vals.Set("sound", b.config.Sound)
	}

	resp, err := b.client.PostForm("https://api.pushover.net/1/messages.json", vals)
	if err != nil {
		log.Warnf("[bot-pushover] Send notification failed error=%q", err.Error())
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		log.Warnf("[bot-pushover] Send notification failed status=%d", resp.StatusCode)
	}
}
