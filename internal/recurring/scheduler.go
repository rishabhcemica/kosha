package recurring

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/rishabh/kosha/internal/investment"
)

type RuleRepo interface {
	DueAsOf(ctx context.Context, now time.Time) ([]Rule, error)
	MarkExecuted(ctx context.Context, id int64, asOf time.Time) error
}

type InvestmentRepo interface {
	Create(ctx context.Context, inv investment.Investment) (int64, error)
}

type Scheduler struct {
	rules RuleRepo
	inv   InvestmentRepo
	log   *slog.Logger
}

func NewScheduler(rules RuleRepo, inv InvestmentRepo, log *slog.Logger) *Scheduler {
	return &Scheduler{rules: rules, inv: inv, log: log}
}

// RunOnce processes all rules due as of now. Returns the number of investments created
// and an aggregate error if any rules failed (others still execute).
func (s *Scheduler) RunOnce(ctx context.Context, now time.Time) (int, error) {
	due, err := s.rules.DueAsOf(ctx, now)
	if err != nil {
		return 0, fmt.Errorf("due: %w", err)
	}
	var errs []error
	created := 0
	for _, rule := range due {
		if rule.EntityKind != EntityInvestment {
			continue
		}
		inv := investment.Investment{
			Kind:            rule.InvestmentKind,
			Name:            rule.Name,
			Amount:          rule.Amount,
			Quantity:        rule.Quantity,
			OccurredAt:      now,
			Note:            "auto-generated from recurring rule",
			RecurringRuleID: rule.ID,
		}
		if _, err := s.inv.Create(ctx, inv); err != nil {
			s.log.Error("scheduler invest create failed", "rule", rule.ID, "err", err)
			errs = append(errs, fmt.Errorf("rule %d: %w", rule.ID, err))
			continue
		}
		if err := s.rules.MarkExecuted(ctx, rule.ID, now); err != nil {
			s.log.Error("scheduler mark executed failed", "rule", rule.ID, "err", err)
			errs = append(errs, fmt.Errorf("rule %d mark: %w", rule.ID, err))
			continue
		}
		created++
	}
	if len(errs) > 0 {
		return created, errors.Join(errs...)
	}
	return created, nil
}

// Loop calls RunOnce immediately, then every `interval` until ctx is cancelled.
// Errors are logged; the loop continues.
func (s *Scheduler) Loop(ctx context.Context, interval time.Duration, clock func() time.Time) {
	if clock == nil {
		clock = time.Now
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()

	for {
		n, err := s.RunOnce(ctx, clock())
		if err != nil {
			s.log.Warn("scheduler tick had errors", "err", err)
		} else if n > 0 {
			s.log.Info("scheduler executed rules", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
