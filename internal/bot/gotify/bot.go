package gotify

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/unkmonster/tmd/internal/bot"
	"github.com/unkmonster/tmd/internal/config"
)

// Bot 是 Gotify 推送 bot 实现（单向通知，无命令交互）。
type Bot struct {
	config *config.GotifyBotConfig
	core   *bot.PushCore
	client *http.Client
}

// NewBot 创建 Gotify bot 实例。
func NewBot(cfg *config.GotifyBotConfig, runtime bot.Runtime) *Bot {
	return &Bot{
		config: cfg,
		core:   bot.NewPushCore(runtime, true),
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Start 启动推送订阅。
func (b *Bot) Start() error {
	b.core.Start(b.sendNotification)
	log.Infof("[bot-gotify] Started server=%s", strings.TrimRight(b.config.ServerURL, "/"))
	return nil
}

// Stop 停止推送订阅。
func (b *Bot) Stop() {
	if b.core != nil {
		b.core.Stop()
	}
}

// Name 返回 bot 名称。
func (b *Bot) Name() string { return "gotify" }

type gotifyMessage struct {
	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority"`
}

func (b *Bot) sendNotification(title, message string) {
	priority := b.config.Priority
	if priority == 0 {
		priority = 5
	}
	body, _ := json.Marshal(gotifyMessage{
		Title:    title,
		Message:  message,
		Priority: priority,
	})

	url := strings.TrimRight(b.config.ServerURL, "/") + "/message"
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		log.Warnf("[bot-gotify] Create request failed error=%q", err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gotify-Key", b.config.Token)

	resp, err := b.client.Do(req)
	if err != nil {
		log.Warnf("[bot-gotify] Send notification failed error=%q", err.Error())
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		log.Warnf("[bot-gotify] Send notification failed status=%d", resp.StatusCode)
	}
}
