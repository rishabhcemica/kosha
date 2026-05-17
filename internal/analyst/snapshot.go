package analyst

import (
	"context"
	"fmt"
	"time"

	"github.com/rishabh/kosha/internal/analytics"
	"github.com/rishabh/kosha/internal/goal"
)

type AnalyticsSource interface {
	SpendingByCategory(ctx context.Context, monthStart time.Time) (map[string]float64, error)
	CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]analytics.MonthCashFlow, error)
	MonthlySpendSeries(ctx context.Context, monthsBack int, asOf time.Time) ([]float64, error)
	NetWorth(ctx context.Context) (float64, error)
}

type GoalSource interface {
	GetActive(ctx context.Context) (*goal.Goal, error)
}

type Snapshot struct {
	GoalKind             string             `json:"goal_kind,omitempty"`
	GoalDescription      string             `json:"goal_description,omitempty"`
	GoalTargetRupees     float64            `json:"goal_target_rupees,omitempty"`
	CurrentMonth         string             `json:"current_month"`
	SpendingByCategory   map[string]float64 `json:"spending_by_category"`
	CurrentMonthIncome   float64            `json:"current_month_income"`
	Last3MonthsAvgSpend  float64            `json:"last_3_months_avg_spend"`
	ForecastNextMonthMid float64            `json:"forecast_next_month_mid"`
	ForecastWarning      string             `json:"forecast_warning,omitempty"`
	NetWorthRupees       float64            `json:"net_worth_rupees"`
}

type Builder struct {
	a AnalyticsSource
	g GoalSource
}

func NewBuilder(a AnalyticsSource, g GoalSource) *Builder {
	return &Builder{a: a, g: g}
}

func (b *Builder) Build(ctx context.Context, now time.Time) (Snapshot, error) {
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	snap := Snapshot{
		CurrentMonth:       now.Format("January 2006"),
		SpendingByCategory: map[string]float64{},
	}

	spending, err := b.a.SpendingByCategory(ctx, monthStart)
	if err != nil {
		return snap, fmt.Errorf("spending: %w", err)
	}
	snap.SpendingByCategory = spending

	cf, err := b.a.CashFlow(ctx, 1, now)
	if err != nil {
		return snap, fmt.Errorf("cashflow: %w", err)
	}
	if len(cf) > 0 {
		snap.CurrentMonthIncome = cf[0].CreditsRupees
	}

	series, err := b.a.MonthlySpendSeries(ctx, 4, now) // 3 prior + current
	if err != nil {
		return snap, fmt.Errorf("series: %w", err)
	}
	// Use prior 3 months (skip current month which may be incomplete)
	if len(series) >= 3 {
		prior := series[:3]
		var sum float64
		for _, v := range prior {
			sum += v
		}
		snap.Last3MonthsAvgSpend = sum / 3
	}

	forecast := analytics.Forecast(trimZeros(series))
	snap.ForecastNextMonthMid = forecast.Mid
	snap.ForecastWarning = forecast.Warning

	nw, err := b.a.NetWorth(ctx)
	if err != nil {
		return snap, fmt.Errorf("net worth: %w", err)
	}
	snap.NetWorthRupees = nw

	g, err := b.g.GetActive(ctx)
	if err != nil {
		return snap, fmt.Errorf("goal: %w", err)
	}
	if g != nil {
		snap.GoalKind = string(g.Kind)
		snap.GoalDescription = g.Description
		snap.GoalTargetRupees = g.TargetRupees()
	}
	return snap, nil
}

func trimZeros(s []float64) []float64 {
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
