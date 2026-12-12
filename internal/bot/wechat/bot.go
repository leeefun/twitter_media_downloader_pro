package wechat

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/SpellingDragon/wechat-robot-go/wechat"
	log "github.com/sirupsen/logrus"

	"github.com/unkmonster/tmd/internal/bot"
	"github.com/unkmonster/tmd/internal/config"
	"github.com/unkmonster/tmd/internal/logging"
)

// Bot 是微信 iLink bot 实现。
type Bot struct {
	config *config.WeChatBotConfig
	core   *bot.InteractiveCore

	mu         sync.Mutex
	wechatBot  *wechat.Bot
	cancel     context.CancelFunc
	knownUsers map[string]struct{}
}

// NewBot 创建微信 bot 实例。
func NewBot(cfg *config.WeChatBotConfig, runtime bot.Runtime) *Bot {
	return &Bot{
		config:     cfg,
		core:       bot.NewInteractiveCore(runtime, false),
		knownUsers: make(map[string]struct{}),
	}
}

func (b *Bot) getWeChatBot() *wechat.Bot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.wechatBot
}

func (b *Bot) setRuntimeHandles(wb *wechat.Bot, cancel context.CancelFunc) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.wechatBot = wb
	b.cancel = cancel
}

func (b *Bot) getCancel() context.CancelFunc {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cancel
}

// Start 启动 bot。扫码登录后订阅消息和事件。
func (b *Bot) Start() error {
	wb := wechat.NewBot(
		wechat.WithTokenFile(b.config.CredentialPath),
	)
	ctx, cancel := context.WithCancel(context.Background())
	b.setRuntimeHandles(wb, cancel)

	wb.OnMessage(func(ctx context.Context, msg *wechat.Message) error {
		if !bot.IsAllowed(b.config.AllowedUsers, msg.FromUserID) {
			return wb.Reply(ctx, msg, bot.UnauthorizedText)
		}
		b.mu.Lock()
		b.knownUsers[msg.FromUserID] = struct{}{}
		b.mu.Unlock()
		b.handleMessage(ctx, wb, msg)
		return nil
	})

	b.core.StartLoops(b.deliverTask, b.sendLogAlert)

	b.core.WG().Add(1)
	go func() {
		defer b.core.WG().Done()
		b.runWithReconnect(ctx, wb)
	}()

	log.Infof("[bot-wechat] Starting credential_path=%q", logging.Path(b.config.CredentialPath))
	return nil
}

func (b *Bot) runWithReconnect(ctx context.Context, wb *wechat.Bot) {
	stopCh := b.core.StopCh()
	for {
		select {
		case <-stopCh:
			return
		default:
		}

		loginCtx, loginCancel := context.WithTimeout(ctx, 2*time.Minute)
		err := wb.Login(loginCtx, func(qrCode string) {
			// 二维码是可直接扫描的登录凭据，只记录字节大小避免泄露到日志或 Web 面板。
			log.Infof("[bot-wechat] Login QR received bytes=%d hint=scan_to_login", len(qrCode))
		})
		loginCancel()
		if err != nil {
			log.Warnf("[bot-wechat] Login failed retry_after=30s error=%q", err.Error())
			select {
			case <-stopCh:
				return
			case <-time.After(30 * time.Second):
			}
			continue
		}
		log.Info("[bot-wechat] Logged in")

		wb.Run(ctx)

		select {
		case <-stopCh:
			return
		case <-time.After(5 * time.Second):
			log.Warn("[bot-wechat] Connection lost reconnecting=true")
		}
	}
}

// Stop 停止 bot。
func (b *Bot) Stop() {
	if b.core == nil {
		return
	}
	b.core.Stop(func() {
		if cancel := b.getCancel(); cancel != nil {
			cancel()
		}
	}, nil)
}

// Name 返回 bot 名称。
func (b *Bot) Name() string { return "wechat" }

func (b *Bot) handleMessage(ctx context.Context, wb *wechat.Bot, msg *wechat.Message) {
	text := strings.TrimSpace(msg.Text())
	if text == "" || !strings.HasPrefix(text, "/") {
		return
	}
	fields := strings.Fields(text)
	cmd := strings.TrimPrefix(fields[0], "/")
	args := strings.Join(fields[1:], " ")
	reply := b.core.HandleCommand(msg.FromUserID, cmd, args, b.deliverTask)
	if err := wb.Reply(ctx, msg, reply); err != nil {
		log.Warnf("[bot-wechat] Reply failed user_id=%s error=%q", msg.FromUserID, err.Error())
	}
}

func (b *Bot) sendText(ctx context.Context, userID, text string) {
	wb := b.getWeChatBot()
	if wb == nil {
		return
	}
	if err := wb.SendTextToUser(ctx, userID, text); err != nil {
		log.Warnf("[bot-wechat] Send message failed user_id=%s error=%q", userID, err.Error())
	}
}
