package analyst

import (
	"context"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/analytics"
	"github.com/rishabh/kosha/internal/goal"
)

type fakeAnalytics struct {
	spending  map[string]float64
	cashflow  []analytics.MonthCashFlow
	series    []float64
	netWorth  float64
}

func (f *fakeAnalytics) SpendingByCategory(ctx context.Context, m time.Time) (map[string]float64, error) {
	return f.spending, nil
}
func (f *fakeAnalytics) CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]analytics.MonthCashFlow, error) {
	return f.cashflow, nil
}
func (f *fakeAnalytics) MonthlySpendSeries(ctx context.Context, monthsBack int, asOf time.Time) ([]float64, error) {
	return f.series, nil
}
func (f *fakeAnalytics) NetWorth(ctx context.Context) (float64, error) { return f.netWorth, nil }

type fakeGoalRepo struct{ active *goal.Goal }

func (f *fakeGoalRepo) GetActive(ctx context.Context) (*goal.Goal, error) { return f.active, nil }

func TestBuildSnapshot_WithGoal(t *testing.T) {
	fa := &fakeAnalytics{
		spending: map[string]float64{"food": 5000, "shopping": 3000},
		cashflow: []analytics.MonthCashFlow{
			{Month: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), CreditsRupees: 50000, DebitsRupees: 30000},
		},
		series:   []float64{32000, 30000, 31000},
		netWorth: 500000,
	}
	fg := &fakeGoalRepo{active: &goal.Goal{Kind: goal.MonthlySavings, TargetPaise: 2_000_000, Description: "save 20k/mo"}}

	b := NewBuilder(fa, fg)
	now := time.Date(2026, 5, 17, 0, 0, 0, 0, time.UTC)
	snap, err := b.Build(context.Background(), now)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if snap.GoalKind != "monthly_savings" || snap.GoalTargetRupees != 20000 {
		t.Errorf("goal mismatch: %+v", snap)
	}
	if snap.CurrentMonthIncome != 50000 {
		t.Errorf("income = %v", snap.CurrentMonthIncome)
	}
	if snap.SpendingByCategory["food"] != 5000 {
		t.Errorf("spending = %+v", snap.SpendingByCategory)
	}
	if snap.NetWorthRupees != 500000 {
		t.Errorf("net worth = %v", snap.NetWorthRupees)
	}
	if snap.Last3MonthsAvgSpend < 30000 || snap.Last3MonthsAvgSpend > 32000 {
		t.Errorf("avg spend = %v", snap.Last3MonthsAvgSpend)
	}
}

func TestBuildSnapshot_NoGoal(t *testing.T) {
	fa := &fakeAnalytics{spending: map[string]float64{}}
	b := NewBuilder(fa, &fakeGoalRepo{active: nil})
	snap, err := b.Build(context.Background(), time.Now())
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if snap.GoalKind != "" {
		t.Errorf("expected empty goal kind, got %q", snap.GoalKind)
	}
}
