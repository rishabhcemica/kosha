package goal

import (
	"fmt"
	"strings"
	"time"
)

type Kind string

const (
	MonthlySavings Kind = "monthly_savings"
	EmergencyFund  Kind = "emergency_fund"
	Other          Kind = "other"
)

var allKinds = map[Kind]struct{}{MonthlySavings: {}, EmergencyFund: {}, Other: {}}

func ValidKind(s string) bool {
	_, ok := allKinds[Kind(strings.ToLower(strings.TrimSpace(s)))]
	return ok
}

func NormalizeKind(s string) Kind {
	return Kind(strings.ToLower(strings.TrimSpace(s)))
}

type Goal struct {
	ID          int64
	Kind        Kind
	Description string
	TargetPaise int64
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (g Goal) Validate() error {
	if !ValidKind(string(g.Kind)) {
		return fmt.Errorf("invalid kind %q", g.Kind)
	}
	if g.TargetPaise <= 0 {
		return fmt.Errorf("target_paise must be positive, got %d", g.TargetPaise)
	}
	return nil
}

func (g Goal) TargetRupees() float64 { return float64(g.TargetPaise) / 100.0 }
