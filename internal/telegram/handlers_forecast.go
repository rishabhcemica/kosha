package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/analytics"
)

const defaultAnnualRate = 0.12

func (h *Handler) handleForecast(ctx context.Context, args string) (string, error) {
	if h.analytics == nil {
		return "Analytics not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) == 0 {
		return "Usage: /forecast spending|cashflow|invest [years]", nil
	}
	switch strings.ToLower(parts[0]) {
	case "spending":
		return h.forecastSpending(ctx)
	case "cashflow":
		return h.forecastCashFlow(ctx)
	case "invest":
		years := 5
		if len(parts) >= 2 {
			n, err := strconv.Atoi(parts[1])
			if err != nil || n <= 0 || n > 50 {
				return fmt.Sprintf("years must be 1..50, got %q", parts[1]), nil
			}
			years = n
		}
		return h.forecastInvest(ctx, years)
	default:
		return "Usage: /forecast spending|cashflow|invest [years]", nil
	}
}

func (h *Handler) forecastSpending(ctx context.Context) (string, error) {
	series, err := h.analytics.MonthlySpendSeries(ctx, 6, time.Now().In(h.loc))
	if err != nil {
		return "", fmt.Errorf("series: %w", err)
	}
	// Drop trailing zero (current month if no spending yet) so the forecast isn't biased low.
	trimmed := trimLeadingAndTrailingZeros(series)
	r := analytics.Forecast(trimmed)
	return formatForecast("Next month spending", r), nil
}

func (h *Handler) forecastCashFlow(ctx context.Context) (string, error) {
	rows, err := h.analytics.CashFlow(ctx, 6, time.Now().In(h.loc))
	if err != nil {
		return "", fmt.Errorf("cashflow: %w", err)
	}
	nets := make([]float64, 0, len(rows))
	for _, r := range rows {
		// Skip months with no activity at all
		if r.CreditsRupees == 0 && r.DebitsRupees == 0 {
			continue
		}
		nets = append(nets, r.NetRupees())
	}
	r := analytics.Forecast(nets)
	return formatForecast("Next month net cash flow", r), nil
}

func (h *Handler) forecastInvest(ctx context.Context, years int) (string, error) {
	nw, err := h.analytics.NetWorth(ctx)
	if err != nil {
		return "", fmt.Errorf("net worth: %w", err)
	}
	v := analytics.ProjectInvestmentGrowth(nw, defaultAnnualRate, years)
	return fmt.Sprintf("Net worth in %d years at %.0f%% CAGR: ₹%.2f (current ₹%.2f)",
		years, defaultAnnualRate*100, v, nw), nil
}

func trimLeadingAndTrailingZeros(s []float64) []float64 {
	start, end := 0, len(s)
	for start < end && s[start] == 0 {
		start++
	}
	for end > start && s[end-1] == 0 {
		end--
	}
	out := make([]float64, end-start)
	copy(out, s[start:end])
	return out
}

func formatForecast(label string, r analytics.ForecastResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: ₹%.2f\n", label, r.Mid)
	fmt.Fprintf(&b, "  50%% range: ₹%.2f – ₹%.2f\n", r.Low50, r.High50)
	fmt.Fprintf(&b, "  90%% range: ₹%.2f – ₹%.2f\n", r.Low90, r.High90)
	fmt.Fprintf(&b, "  Based on %d data point(s)", r.Samples)
	if r.Warning != "" {
		fmt.Fprintf(&b, "\n  ⚠ %s", r.Warning)
	}
	return b.String()
}
