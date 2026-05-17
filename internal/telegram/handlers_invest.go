package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/investment"
)

func (h *Handler) handleInvest(ctx context.Context, args string) (string, error) {
	if h.invest == nil {
		return "Investment commands not configured.", nil
	}
	parts := strings.SplitN(strings.TrimSpace(args), " ", 4)
	if len(parts) < 3 {
		return "Usage: /invest <kind> <amount> <name> [qty]\nKinds: mutual_fund, stock, fd, crypto, gold, property, other", nil
	}
	kind := investment.NormalizeKind(parts[0])
	if !investment.ValidKind(string(kind)) {
		return fmt.Sprintf("Unknown investment kind %q.", parts[0]), nil
	}
	rupees, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Amount must be a positive number, got %q", parts[1]), nil
	}
	// parts[2] holds the remainder (name + optional qty) when len<4,
	// or just the third word when len==4; parts[3] is the trailing text.
	nameAndQty := parts[2]
	if len(parts) == 4 {
		nameAndQty = parts[2] + " " + parts[3]
	}
	name, qty := splitNameAndQuantity(nameAndQty)

	inv := investment.Investment{
		Kind:       kind,
		Name:       name,
		Amount:     int64(rupees * 100),
		Quantity:   qty,
		OccurredAt: time.Now().In(h.loc),
	}
	if _, err := h.invest.Create(ctx, inv); err != nil {
		return "", fmt.Errorf("invest create: %w", err)
	}
	return fmt.Sprintf("Recorded investment: ₹%.2f in %s (%s).", rupees, name, kind), nil
}

func (h *Handler) handleInvestmentsList(ctx context.Context) (string, error) {
	if h.invest == nil {
		return "Investment commands not configured.", nil
	}
	rows, err := h.invest.Recent(ctx, 10)
	if err != nil {
		return "", fmt.Errorf("invest recent: %w", err)
	}
	if len(rows) == 0 {
		return "No investments yet. Try /invest mutual_fund 5000 \"Axis Bluechip\"", nil
	}
	var b strings.Builder
	b.WriteString("Recent investments:\n")
	for _, inv := range rows {
		fmt.Fprintf(&b, "₹%.2f  %s  %s  %s\n",
			float64(inv.Amount)/100, inv.Kind, inv.Name,
			inv.OccurredAt.In(h.loc).Format("02 Jan 15:04"))
	}
	return b.String(), nil
}

// splitNameAndQuantity extracts a trailing numeric token as quantity (e.g. "Axis Bluechip 12.34").
// If no trailing number, quantity is 0 and the whole string is the name.
func splitNameAndQuantity(s string) (string, float64) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", 0
	}
	idx := strings.LastIndex(s, " ")
	if idx == -1 {
		return s, 0
	}
	last := s[idx+1:]
	q, err := strconv.ParseFloat(last, 64)
	if err != nil {
		return s, 0
	}
	return strings.TrimSpace(s[:idx]), q
}
