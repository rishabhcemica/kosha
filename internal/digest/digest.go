package digest

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/analyst"
)

const lastDigestKey = "last_digest_at"
const weekly = 7 * 24 * time.Hour

type SnapshotBuilder interface {
	Build(ctx context.Context, now time.Time) (analyst.Snapshot, error)
}

type Suggester interface {
	Suggest(ctx context.Context, snap analyst.Snapshot) (string, error)
}

type Notifier interface {
	Notify(text string) error
}

type Generator struct {
	snap   SnapshotBuilder
	sug    Suggester
	notify Notifier
	state  *StateRepo
	clock  func() time.Time
	loc    *time.Location
	log    *slog.Logger
}

func NewGenerator(snap SnapshotBuilder, sug Suggester, notify Notifier, state *StateRepo, loc *time.Location, log *slog.Logger) *Generator {
	if loc == nil {
		loc = time.UTC
	}
	return &Generator{snap: snap, sug: sug, notify: notify, state: state, clock: time.Now, loc: loc, log: log}
}

// Generate builds the digest text without sending.
func (g *Generator) Generate(ctx context.Context, now time.Time) (string, error) {
	snap, err := g.snap.Build(ctx, now.In(g.loc))
	if err != nil {
		return "", fmt.Errorf("snapshot: %w", err)
	}
	suggestion, err := g.sug.Suggest(ctx, snap)
	if err != nil {
		suggestion = "(suggestion unavailable)"
		g.log.Warn("digest suggest failed", "err", err)
	}

	cats := make([]string, 0, len(snap.SpendingByCategory))
	for k := range snap.SpendingByCategory {
		cats = append(cats, k)
	}
	sort.Slice(cats, func(i, j int) bool {
		return snap.SpendingByCategory[cats[i]] > snap.SpendingByCategory[cats[j]]
	})

	var b strings.Builder
	fmt.Fprintf(&b, "📊 Kosha weekly digest — %s\n\n", now.In(g.loc).Format("02 Jan 2006"))
	fmt.Fprintf(&b, "Spending in %s:\n", snap.CurrentMonth)
	var total float64
	for _, c := range cats {
		v := snap.SpendingByCategory[c]
		fmt.Fprintf(&b, "  %s: ₹%.2f\n", c, v)
		total += v
	}
	fmt.Fprintf(&b, "  Total: ₹%.2f\n", total)
	fmt.Fprintf(&b, "\nIncome: ₹%.2f\n", snap.CurrentMonthIncome)
	fmt.Fprintf(&b, "Forecast next month spend: ₹%.2f\n", snap.ForecastNextMonthMid)
	if snap.ForecastWarning != "" {
		fmt.Fprintf(&b, "  ⚠ %s\n", snap.ForecastWarning)
	}
	if snap.GoalKind != "" {
		fmt.Fprintf(&b, "\nGoal: %s — ₹%.2f (%s)\n", snap.GoalKind, snap.GoalTargetRupees, snap.GoalDescription)
	}
	fmt.Fprintf(&b, "\n💡 %s", suggestion)
	return b.String(), nil
}

// MaybeSend sends the digest if it has been ≥7 days since the last send.
func (g *Generator) MaybeSend(ctx context.Context, now time.Time) (bool, error) {
	last, err := g.state.GetTime(ctx, lastDigestKey)
	if err != nil {
		return false, fmt.Errorf("state get: %w", err)
	}
	if !last.IsZero() && now.Sub(last) < weekly {
		return false, nil
	}
	body, err := g.Generate(ctx, now)
	if err != nil {
		return false, err
	}
	if err := g.notify.Notify(body); err != nil {
		return false, fmt.Errorf("notify: %w", err)
	}
	if err := g.state.SetTime(ctx, lastDigestKey, now); err != nil {
		return false, fmt.Errorf("state set: %w", err)
	}
	return true, nil
}

// Loop checks every interval whether to send. Errors are logged; loop continues.
func (g *Generator) Loop(ctx context.Context, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		sent, err := g.MaybeSend(ctx, g.clock())
		if err != nil {
			g.log.Warn("digest tick had errors", "err", err)
		} else if sent {
			g.log.Info("digest sent")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
