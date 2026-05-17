package asset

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

type Asset struct {
	ID               int64
	Kind             Kind
	Name             string
	ExternalID       string
	Quantity         float64
	ManualValuePaise *int64 // when set, takes precedence over LastPrice × Quantity
	LastPricePaise   *int64
	LastPricedAt     time.Time
	Active           bool
}

func (a Asset) Validate() error {
	if !ValidKind(string(a.Kind)) {
		return fmt.Errorf("invalid kind %q", a.Kind)
	}
	if strings.TrimSpace(a.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if a.Quantity < 0 {
		return fmt.Errorf("quantity cannot be negative, got %f", a.Quantity)
	}
	return nil
}

// ValueRupees returns the current total value of the asset, in rupees.
// Order of precedence: ManualValuePaise → LastPricePaise * Quantity → 0.
func (a Asset) ValueRupees() float64 {
	if a.ManualValuePaise != nil {
		return float64(*a.ManualValuePaise) / 100.0
	}
	if a.LastPricePaise != nil {
		return float64(*a.LastPricePaise) * a.Quantity / 100.0
	}
	return 0
}
