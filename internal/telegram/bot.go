package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Bot struct {
	api       *tgbotapi.BotAPI
	handler   *Handler
	allowedID int64
	log       *slog.Logger
}

func NewBot(token string, allowedUserID int64, h *Handler, log *slog.Logger) (*Bot, error) {
	api, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		return nil, fmt.Errorf("bot api: %w", err)
	}
	return &Bot{api: api, handler: h, allowedID: allowedUserID, log: log}, nil
}

func (b *Bot) Run(ctx context.Context) error {
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	updates := b.api.GetUpdatesChan(u)

	for {
		select {
		case <-ctx.Done():
			b.api.StopReceivingUpdates()
			return nil
		case update, ok := <-updates:
			if !ok {
				return nil
			}
			if update.Message == nil {
				continue
			}
			if update.Message.From == nil || update.Message.From.ID != b.allowedID {
				if update.Message.From != nil {
					b.log.Warn("unauthorized user", "id", update.Message.From.ID)
				}
				continue
			}
			b.dispatch(ctx, update.Message)
		}
	}
}

func (b *Bot) dispatch(ctx context.Context, m *tgbotapi.Message) {
	text := strings.TrimSpace(m.Text)
	var reply string
	var err error
	if strings.HasPrefix(text, "/") {
		cmd, args := splitCommand(text)
		reply, err = b.handler.HandleCommand(ctx, cmd, args)
	} else if text != "" {
		reply, err = b.handler.HandleFreeform(ctx, text)
	} else {
		return
	}
	if err != nil {
		b.log.Error("handler error", "err", err)
		reply = "Sorry, something went wrong."
	}
	msg := tgbotapi.NewMessage(m.Chat.ID, reply)
	if _, err := b.api.Send(msg); err != nil {
		b.log.Error("send failed", "err", err)
	}
}

func splitCommand(text string) (string, string) {
	if !strings.HasPrefix(text, "/") {
		return "/help", ""
	}
	parts := strings.SplitN(text, " ", 2)
	cmd := strings.ToLower(parts[0])
	if i := strings.Index(cmd, "@"); i >= 0 {
		cmd = cmd[:i]
	}
	if len(parts) == 2 {
		return cmd, parts[1]
	}
	return cmd, ""
}
