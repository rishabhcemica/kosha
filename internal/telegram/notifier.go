package telegram

import (
	"fmt"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func (b *Bot) Notify(text string) error {
	msg := tgbotapi.NewMessage(b.allowedID, text)
	if _, err := b.api.Send(msg); err != nil {
		return fmt.Errorf("notify send: %w", err)
	}
	return nil
}
