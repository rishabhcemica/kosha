package telegram

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) handleAnalyze(ctx context.Context, args string) (string, error) {
	if h.analytics == nil {
		return "Analytics not configured.", nil
	}
	offset := 0
	if a := strings.TrimSpace(args); a != "" {
		n, err := strconv.Atoi(a)
		if err != nil || n < 0 {
			return fmt.Sprintf("Usage: /analyze [n] — n is a non-negative integer months ago, got %q", a), nil
		}
		offset = n
	}
	now := time.Now().In(h.loc)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -offset, 0)
	breakdown, err := h.analytics.SpendingByCategory(ctx, month)
	if err != nil {
		return "", fmt.Errorf("analyze: %w", err)
	}
	if len(breakdown) == 0 {
		return fmt.Sprintf("No spending in %s.", month.Format("Jan 2006")), nil
	}
	cats := make([]string, 0, len(breakdown))
	for k := range breakdown {
		cats = append(cats, k)
	}
	sort.Slice(cats, func(i, j int) bool { return breakdown[cats[i]] > breakdown[cats[j]] })

	var b strings.Builder
	var total float64
	fmt.Fprintf(&b, "Spending in %s:\n", month.Format("Jan 2006"))
	for _, c := range cats {
		v := breakdown[c]
		fmt.Fprintf(&b, "  %s: ₹%.2f\n", c, v)
		total += v
	}
	fmt.Fprintf(&b, "Total: ₹%.2f", total)
	return b.String(), nil
}

func (h *Handler) handleCashFlow(ctx context.Context, args string) (string, error) {
	if h.analytics == nil {
		return "Analytics not configured.", nil
	}
	months := 6
	if a := strings.TrimSpace(args); a != "" {
		n, err := strconv.Atoi(a)
		if err != nil || n <= 0 {
			return fmt.Sprintf("Usage: /cashflow [n] — n is a positive integer, got %q", a), nil
		}
		months = n
	}
	rows, err := h.analytics.CashFlow(ctx, months, time.Now().In(h.loc))
	if err != nil {
		return "", fmt.Errorf("cashflow: %w", err)
	}
	if len(rows) == 0 {
		return "No data.", nil
	}
	var b strings.Builder
	b.WriteString("Cash flow:\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "  %s: in ₹%.2f, out ₹%.2f, net ₹%.2f\n",
			r.Month.Format("Jan 2006"), r.CreditsRupees, r.DebitsRupees, r.NetRupees())
	}
	return b.String(), nil
}

func (h *Handler) handleNetWorth(ctx context.Context) (string, error) {
	if h.analytics == nil {
		return "Analytics not configured.", nil
	}
	v, err := h.analytics.NetWorth(ctx)
	if err != nil {
		return "", fmt.Errorf("net worth: %w", err)
	}
	return fmt.Sprintf("Net worth (assets only): ₹%.2f", v), nil
}
