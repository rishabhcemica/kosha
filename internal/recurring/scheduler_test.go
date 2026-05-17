package recurring

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/investment"
)

type fakeRuleRepo struct {
	rules    []Rule
	executed []int64
}

func (f *fakeRuleRepo) DueAsOf(ctx context.Context, now time.Time) ([]Rule, error) {
	return f.rules, nil
}
func (f *fakeRuleRepo) MarkExecuted(ctx context.Context, id int64, asOf time.Time) error {
	f.executed = append(f.executed, id)
	return nil
}

type fakeInvRepo struct {
	created []investment.Investment
	err     error
}

func (f *fakeInvRepo) Create(ctx context.Context, inv investment.Investment) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.created = append(f.created, inv)
	return int64(len(f.created)), nil
}

func TestRunOnce_ExecutesAndMarks(t *testing.T) {
	r := &fakeRuleRepo{rules: []Rule{
		{ID: 7, EntityKind: EntityInvestment, InvestmentKind: investment.MutualFund, Name: "Axis", Amount: 500000, DayOfMonth: 5, Active: true},
	}}
	i := &fakeInvRepo{}
	s := NewScheduler(r, i, nopLogger())

	now := time.Date(2026, 5, 6, 9, 0, 0, 0, time.UTC)
	n, err := s.RunOnce(context.Background(), now)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if n != 1 {
		t.Errorf("executed = %d, want 1", n)
	}
	if len(i.created) != 1 || i.created[0].Name != "Axis" || i.created[0].Amount != 500000 {
		t.Errorf("created mismatch: %+v", i.created)
	}
	if i.created[0].RecurringRuleID != 7 {
		t.Errorf("missing rule id link: %d", i.created[0].RecurringRuleID)
	}
	if len(r.executed) != 1 || r.executed[0] != 7 {
		t.Errorf("executed = %v, want [7]", r.executed)
	}
}

func TestRunOnce_SkipsNonInvestmentEntities(t *testing.T) {
	r := &fakeRuleRepo{rules: []Rule{
		{ID: 1, EntityKind: EntityTransaction, Name: "rent", Amount: 100, DayOfMonth: 1, Active: true},
	}}
	i := &fakeInvRepo{}
	s := NewScheduler(r, i, nopLogger())

	n, err := s.RunOnce(context.Background(), time.Now())
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if n != 0 {
		t.Errorf("executed = %d, want 0 (transaction rules not handled in this plan)", n)
	}
	if len(i.created) != 0 {
		t.Errorf("should not create investments for transaction rules")
	}
}

func TestRunOnce_InvestmentErrorDoesNotMark(t *testing.T) {
	r := &fakeRuleRepo{rules: []Rule{
		{ID: 9, EntityKind: EntityInvestment, InvestmentKind: investment.MutualFund, Name: "X", Amount: 100, DayOfMonth: 1, Active: true},
	}}
	i := &fakeInvRepo{err: errors.New("db down")}
	s := NewScheduler(r, i, nopLogger())

	_, err := s.RunOnce(context.Background(), time.Now())
	if err == nil {
		t.Fatal("expected aggregate error")
	}
	if len(r.executed) != 0 {
		t.Errorf("should not mark executed when investment create failed")
	}
}

func nopLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(testWriter{}, &slog.HandlerOptions{Level: slog.LevelError}))
}

type testWriter struct{}

func (testWriter) Write(p []byte) (int, error) { return len(p), nil }
