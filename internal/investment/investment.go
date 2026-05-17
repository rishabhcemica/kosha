package investment

import (
	"fmt"
	"strings"
	"time"
)

type Kind string

const (
	MutualFund Kind = "mutual_fund"
	Stock      Kind = "stock"
	FD         Kind = "fd"
	Crypto     Kind = "crypto"
	Gold       Kind = "gold"
	Property   Kind = "property"
	Other      Kind = "other"
)

var allKinds = map[Kind]struct{}{
	MutualFund: {}, Stock: {}, FD: {}, Crypto: {}, Gold: {}, Property: {}, Other: {},
}

func ValidKind(s string) bool {
	_, ok := allKinds[Kind(strings.ToLower(strings.TrimSpace(s)))]
	return ok
}

func NormalizeKind(s string) Kind {
	return Kind(strings.ToLower(strings.TrimSpace(s)))
}

type Investment struct {
	ID              int64
	Kind            Kind
	Name            string
	Amount          int64 // paise
	Quantity        float64
	OccurredAt      time.Time
	Note            string
	RecurringRuleID int64 // 0 if not from a rule
}

func (i Investment) Validate() error {
	if !ValidKind(string(i.Kind)) {
		return fmt.Errorf("invalid kind %q", i.Kind)
	}
	if strings.TrimSpace(i.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if i.Amount <= 0 {
		return fmt.Errorf("amount must be positive, got %d", i.Amount)
	}
	if i.Quantity < 0 {
		return fmt.Errorf("quantity cannot be negative, got %f", i.Quantity)
	}
	if i.OccurredAt.IsZero() {
		return fmt.Errorf("occurred_at is required")
	}
	return nil
}
