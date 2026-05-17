package transaction

import (
	"fmt"
	"time"

	"github.com/rishabh/kosha/internal/category"
)

type Direction string

const (
	Debit  Direction = "debit"
	Credit Direction = "credit"
)

type Source string

const (
	SourceTelegram Source = "telegram"
	SourceSMS      Source = "sms"
)

type Transaction struct {
	ID         int64
	Amount     int64 // paise (1 INR = 100 paise)
	Direction  Direction
	Category   string
	OccurredAt time.Time
	Note       string
	Source     Source
}

func (t Transaction) Validate() error {
	if t.Amount <= 0 {
		return fmt.Errorf("amount must be positive, got %d", t.Amount)
	}
	if t.Direction != Debit && t.Direction != Credit {
		return fmt.Errorf("direction must be debit or credit, got %q", t.Direction)
	}
	if !category.Valid(t.Category) {
		return fmt.Errorf("invalid category %q", t.Category)
	}
	if t.OccurredAt.IsZero() {
		return fmt.Errorf("occurred_at is required")
	}
	if t.Source != SourceTelegram && t.Source != SourceSMS {
		return fmt.Errorf("source must be telegram or sms, got %q", t.Source)
	}
	return nil
}
