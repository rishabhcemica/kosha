package recurring

import (
	"fmt"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/investment"
)

type EntityKind string

const (
	EntityInvestment  EntityKind = "investment"
	EntityTransaction EntityKind = "transaction"
)

type Rule struct {
	ID             int64
	EntityKind     EntityKind
	InvestmentKind investment.Kind
	Name           string
	Amount         int64 // paise
	Quantity       float64
	DayOfMonth     int
	Active         bool
	LastExecutedOn time.Time // zero if never executed
}

func (r Rule) Validate() error {
	if r.EntityKind != EntityInvestment && r.EntityKind != EntityTransaction {
		return fmt.Errorf("invalid entity_kind %q", r.EntityKind)
	}
	if r.EntityKind == EntityInvestment {
		if !investment.ValidKind(string(r.InvestmentKind)) {
			return fmt.Errorf("investment rule requires a valid investment_kind, got %q", r.InvestmentKind)
		}
	}
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if r.Amount <= 0 {
		return fmt.Errorf("amount must be positive, got %d", r.Amount)
	}
	if r.DayOfMonth < 1 || r.DayOfMonth > 31 {
		return fmt.Errorf("day_of_month must be between 1 and 31, got %d", r.DayOfMonth)
	}
	return nil
}
