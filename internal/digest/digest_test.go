package digest

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/analyst"
)

type fakeSnap struct{ snap analyst.Snapshot }

func (f *fakeSnap) Build(ctx context.Context, now time.Time) (analyst.Snapshot, error) {
	return f.snap, nil
}

type fakeSug struct{ text string }

func (f *fakeSug) Suggest(ctx context.Context, s analyst.Snapshot) (string, error) {
	return f.text, nil
}

type fakeNotifier struct {
	mu     sync.Mutex
	sent   []string
	failOn int
	count  int
}

func (f *fakeNotifier) Notify(text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count++
	f.sent = append(f.sent, text)
	return nil
}

func nopLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestGenerate_ContainsExpectedSections(t *testing.T) {
	snap := analyst.Snapshot{
		CurrentMonth:         "May 2026",
		SpendingByCategory:   map[string]float64{"food": 5000, "shopping": 1200},
		CurrentMonthIncome:   50000,
		ForecastNextMonthMid: 6500,
		NetWorthRupees:       100000,
		GoalKind:             "monthly_savings",
		GoalTargetRupees:     20000,
		GoalDescription:      "save 20k/mo",
	}
	g := NewGenerator(&fakeSnap{snap: snap}, &fakeSug{text: "Cut shopping"}, &fakeNotifier{}, nil, time.UTC, nopLog())

	out, err := g.Generate(context.Background(), time.Date(2026, 5, 17, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	for _, want := range []string{"weekly digest", "food", "shopping", "₹6500", "Goal:", "monthly_savings", "Cut shopping"} {
		if !strings.Contains(out, want) {
			t.Errorf("digest missing %q\n---\n%s", want, out)
		}
	}
}
