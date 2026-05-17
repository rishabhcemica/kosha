package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/rishabh/kosha/internal/investment"
	"github.com/rishabh/kosha/internal/recurring"
)

func (h *Handler) handleSipAdd(ctx context.Context, args string) (string, error) {
	if h.rules == nil {
		return "SIP commands not configured.", nil
	}
	parts := strings.SplitN(strings.TrimSpace(args), " ", 3)
	if len(parts) < 3 {
		return "Usage: /sip-add <amount> <day_of_month> <name>", nil
	}
	rupees, err := strconv.ParseFloat(parts[0], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Amount must be a positive number, got %q", parts[0]), nil
	}
	day, err := strconv.Atoi(parts[1])
	if err != nil || day < 1 || day > 31 {
		return fmt.Sprintf("Day must be 1–31, got %q", parts[1]), nil
	}
	name := strings.TrimSpace(parts[2])
	if name == "" {
		return "Usage: /sip-add <amount> <day_of_month> <name>", nil
	}
	rule := recurring.Rule{
		EntityKind:     recurring.EntityInvestment,
		InvestmentKind: investment.MutualFund,
		Name:           name,
		Amount:         int64(rupees * 100),
		DayOfMonth:     day,
		Active:         true,
	}
	id, err := h.rules.Create(ctx, rule)
	if err != nil {
		return "", fmt.Errorf("sip create: %w", err)
	}
	return fmt.Sprintf("SIP added (id %d): ₹%.2f on day %d → %s", id, rupees, day, name), nil
}

func (h *Handler) handleSipList(ctx context.Context) (string, error) {
	if h.rules == nil {
		return "SIP commands not configured.", nil
	}
	rules, err := h.rules.ListActive(ctx)
	if err != nil {
		return "", fmt.Errorf("rule list: %w", err)
	}
	if len(rules) == 0 {
		return "No active SIPs. Try /sip-add 5000 5 \"Axis Bluechip\"", nil
	}
	var b strings.Builder
	b.WriteString("Active SIPs:\n")
	for _, r := range rules {
		last := "never"
		if !r.LastExecutedOn.IsZero() && r.LastExecutedOn.Year() > 1 {
			last = r.LastExecutedOn.Format("02 Jan 2006")
		}
		fmt.Fprintf(&b, "%d. ₹%.2f on day %d → %s (last: %s)\n",
			r.ID, float64(r.Amount)/100, r.DayOfMonth, r.Name, last)
	}
	return b.String(), nil
}

func (h *Handler) handleSipStop(ctx context.Context, args string) (string, error) {
	if h.rules == nil {
		return "SIP commands not configured.", nil
	}
	id, err := strconv.ParseInt(strings.TrimSpace(args), 10, 64)
	if err != nil || id <= 0 {
		return "Usage: /sip-stop <id>", nil
	}
	if err := h.rules.Deactivate(ctx, id); err != nil {
		return "", fmt.Errorf("sip deactivate: %w", err)
	}
	return fmt.Sprintf("SIP %d deactivated.", id), nil
}
