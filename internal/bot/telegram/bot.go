package telegram

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	log "github.com/sirupsen/logrus"

	"github.com/unkmonster/tmd/internal/bot"
	"github.com/unkmonster/tmd/internal/config"
)

const startupTimeout = 15 * time.Second

// Bot 是 Telegram bot 实现。
type Bot struct {
	config *config.TelegramBotConfig
	core   *bot.InteractiveCore

	mu      sync.Mutex
	api     *tgbotapi.BotAPI
	updates tgbotapi.UpdatesChannel
}

// NewBot 创建 Telegram bot 实例。
func NewBot(cfg *config.TelegramBotConfig, runtime bot.Runtime) *Bot {
	return &Bot{
		config: cfg,
		core:   bot.NewInteractiveCore(runtime, true),
	}
}

func (b *Bot) getAPI() *tgbotapi.BotAPI {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.api
}

func (b *Bot) setAPI(api *tgbotapi.BotAPI) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.api = api
}

// Start 启动 bot。非阻塞，启动后台 goroutine 处理消息、事件和日志。
func (b *Bot) Start() error {
	client := &http.Client{Timeout: startupTimeout}
	botAPI, err := tgbotapi.NewBotAPIWithClient(b.config.Token, tgbotapi.APIEndpoint, client)
	if err != nil {
		return fmt.Errorf("telegram: failed to create bot: %w", err)
	}
	// NewBotAPI 同步执行 GetMe，保持启动阶段超时受控；长轮询最多等待 60 秒，随后解除客户端全局超时。
	client.Timeout = 0
	b.setAPI(botAPI)
	log.Infof("[bot-telegram] Started account=%s", botAPI.Self.UserName)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60
	u.AllowedUpdates = []string{"message"}
	b.updates = botAPI.GetUpdatesChan(u)

	b.core.WG().Add(1)
	go b.handleUpdates()
	b.core.StartLoops(b.deliverTask, b.sendLogAlert)
	return nil
}

// Stop 停止 bot，等待所有 goroutine 退出。
func (b *Bot) Stop() {
	if b.core == nil {
		return
	}
	b.core.Stop(nil, func() {
		if api := b.getAPI(); api != nil {
			api.StopReceivingUpdates()
		}
	})
}

// Name 返回 bot 名称。
func (b *Bot) Name() string { return "telegram" }

// sendText 发送 Markdown 文本消息到指定 chat。
func (b *Bot) sendText(chatID int64, text string) {
	api := b.getAPI()
	if api == nil {
		return
	}
	msg := tgbotapi.NewMessage(chatID, text)
	msg.ParseMode = "markdown"
	if _, err := api.Send(msg); err != nil {
		log.Warnf("[bot-telegram] Send message failed chat_id=%d error=%q", chatID, err.Error())
	}
}
