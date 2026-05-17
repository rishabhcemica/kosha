# Kosha — Plan 7: Goals, Suggestions, LLM Q&A, Weekly Digest

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make Kosha proactive. The user sets a financial goal; an LLM-backed analyst answers free-form questions and produces prescriptive suggestions toward that goal; a weekly digest is pushed to Telegram automatically.

**Architecture:** A new `internal/goal` package holds the goal entity + repo. A new `internal/analyst` package wraps the **reasoner** OpenRouter model (Opus) and exposes `Answer(question, snapshot)` for Q&A and `Suggest(goal, snapshot)` for prescriptions. The `Snapshot` is assembled from existing `analytics` + `goal` data. A `Notifier` interface lets non-bot code push messages; the bot implements it. A new digest loop runs every 6 hours, sends a weekly digest when it's been ≥7 days since the last one (tracked in a tiny `system_state` table), and is also invokable via `/digest`. Anomaly alerts are explicitly **out of scope** for this plan — they'll come later.

**Tech Stack:** existing `internal/llm` (just construct a second Client with `cfg.ReasonerModel`), no new external deps.

---

## File Structure

```
internal/
├── db/migrations/0005_goals_state.sql       # financial_goals + system_state tables
├── goal/goal.go                              # domain type + validation
├── goal/goal_test.go
├── goal/repo.go                              # pgx repo
├── goal/repo_test.go                         # testcontainers
├── analyst/snapshot.go                       # Snapshot type + builder
├── analyst/snapshot_test.go
├── analyst/analyst.go                        # Opus-backed Answer + Suggest
├── analyst/analyst_test.go                   # fake llm
├── digest/digest.go                          # generator + scheduler loop
├── digest/digest_test.go
├── digest/state.go                           # system_state key/value repo
├── telegram/notifier.go                      # Bot's Notify method
├── telegram/handlers_goal.go                 # /goal-set, /goal-show
├── telegram/handlers_analyst.go              # /suggest, /digest
├── telegram/handlers.go                      # extend
├── telegram/handlers_test.go                 # extend
cmd/kosha/main.go                             # wire goal, analyst, digest
```

Boundary rules:
- `goal` knows nothing of `analyst` or `digest`.
- `analyst` depends on `goal`, `analytics`, `llm`. It never reads/writes the database directly.
- `digest` depends on `analytics`, `analyst`, `goal`, and `Notifier`. The scheduler loop lives here.
- `telegram` extends with notifier + new handlers; it stays the only place that talks to Telegram.

---

## Task 1: Schema migration — `financial_goals` + `system_state`

**Files:**
- Create: `internal/db/migrations/0005_goals_state.sql`

- [ ] **Step 1: Create the migration**

```sql
CREATE TABLE IF NOT EXISTS financial_goals (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('monthly_savings', 'emergency_fund', 'other')),
    description TEXT NOT NULL DEFAULT '',
    target_paise BIGINT NOT NULL CHECK (target_paise > 0),
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Only one active goal at a time
CREATE UNIQUE INDEX IF NOT EXISTS financial_goals_one_active_uidx
    ON financial_goals ((1)) WHERE active = TRUE;

CREATE TABLE IF NOT EXISTS system_state (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

The partial unique index on `(1) WHERE active = TRUE` enforces "at most one active goal" at the database level. Inserting a second active goal will fail; the application is expected to deactivate the old one before inserting a new one.

- [ ] **Step 2: Build to confirm embed picks it up**

```bash
cd /Users/rishabh/projects/pfin
go build ./...
```

- [ ] **Step 3: Commit**

```bash
git add internal/db/migrations
git commit -m "feat(db): migration for financial_goals + system_state tables"
```

---

## Task 2: Goal domain type + repo

**Files:**
- Create: `internal/goal/goal.go`
- Test: `internal/goal/goal_test.go`
- Create: `internal/goal/repo.go`
- Test: `internal/goal/repo_test.go`

### Steps

- [ ] **Step 1: Write the domain test**

`internal/goal/goal_test.go`:
```go
package goal

import "testing"

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		g       Goal
		wantErr bool
	}{
		{"valid monthly savings", Goal{Kind: MonthlySavings, TargetPaise: 2_000_000, Description: "save ₹20K/month"}, false},
		{"valid emergency fund", Goal{Kind: EmergencyFund, TargetPaise: 30_000_000, Description: "6 months of expenses"}, false},
		{"zero target", Goal{Kind: MonthlySavings, TargetPaise: 0, Description: "x"}, true},
		{"bad kind", Goal{Kind: "yolo", TargetPaise: 1, Description: "x"}, true},
	}
	for _, tc := range cases {
		err := tc.g.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestValidKind(t *testing.T) {
	if !ValidKind("monthly_savings") || !ValidKind("MONTHLY_SAVINGS") {
		t.Error("monthly_savings should be valid")
	}
	if ValidKind("nope") {
		t.Error("nope should not be valid")
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/goal/...
```

- [ ] **Step 3: Implement `goal.go`**

```go
package goal

import (
	"fmt"
	"strings"
	"time"
)

type Kind string

const (
	MonthlySavings Kind = "monthly_savings"
	EmergencyFund  Kind = "emergency_fund"
	Other          Kind = "other"
)

var allKinds = map[Kind]struct{}{MonthlySavings: {}, EmergencyFund: {}, Other: {}}

func ValidKind(s string) bool {
	_, ok := allKinds[Kind(strings.ToLower(strings.TrimSpace(s)))]
	return ok
}

func NormalizeKind(s string) Kind {
	return Kind(strings.ToLower(strings.TrimSpace(s)))
}

type Goal struct {
	ID          int64
	Kind        Kind
	Description string
	TargetPaise int64
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (g Goal) Validate() error {
	if !ValidKind(string(g.Kind)) {
		return fmt.Errorf("invalid kind %q", g.Kind)
	}
	if g.TargetPaise <= 0 {
		return fmt.Errorf("target_paise must be positive, got %d", g.TargetPaise)
	}
	return nil
}

func (g Goal) TargetRupees() float64 { return float64(g.TargetPaise) / 100.0 }
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/goal/... -v
```

- [ ] **Step 5: Write the repo integration test**

`internal/goal/repo_test.go`:
```go
package goal

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/db"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pg, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("kosha"),
		postgres.WithUsername("kosha"),
		postgres.WithPassword("kosha"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("dsn: %v", err)
	}
	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

func TestRepo_SetAndGetActive(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	// Nothing yet
	g, err := repo.GetActive(ctx)
	if err != nil {
		t.Fatalf("get active: %v", err)
	}
	if g != nil {
		t.Fatal("expected nil goal initially")
	}

	// Set first goal
	id, err := repo.SetActive(ctx, Goal{Kind: MonthlySavings, TargetPaise: 2_000_000, Description: "save 20k/mo"})
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero id")
	}
	g, err = repo.GetActive(ctx)
	if err != nil || g == nil || g.ID != id || g.TargetPaise != 2_000_000 {
		t.Errorf("got %+v err=%v", g, err)
	}

	// Set second goal — first should be deactivated
	id2, err := repo.SetActive(ctx, Goal{Kind: EmergencyFund, TargetPaise: 30_000_000, Description: "6mo"})
	if err != nil {
		t.Fatalf("set2: %v", err)
	}
	if id2 == id {
		t.Error("expected new goal id")
	}
	g, _ = repo.GetActive(ctx)
	if g == nil || g.ID != id2 || g.Kind != EmergencyFund {
		t.Errorf("active = %+v, want emergency", g)
	}
}
```

- [ ] **Step 6: Run, confirm fail**

```bash
go test ./internal/goal/... -timeout 180s
```

- [ ] **Step 7: Implement `repo.go`**

```go
package goal

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// SetActive deactivates the current active goal (if any) and inserts a new active one.
// Runs in a single transaction so the unique partial index constraint is never violated.
func (r *Repo) SetActive(ctx context.Context, g Goal) (int64, error) {
	g.Kind = NormalizeKind(string(g.Kind))
	if err := g.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `UPDATE financial_goals SET active = FALSE WHERE active = TRUE`); err != nil {
		return 0, fmt.Errorf("deactivate prev: %w", err)
	}
	var id int64
	err = tx.QueryRow(ctx,
		`INSERT INTO financial_goals (kind, description, target_paise, active)
		 VALUES ($1, $2, $3, TRUE)
		 RETURNING id`,
		string(g.Kind), g.Description, g.TargetPaise,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	return id, nil
}

func (r *Repo) GetActive(ctx context.Context) (*Goal, error) {
	const q = `
		SELECT id, kind, description, target_paise, active, created_at, updated_at
		FROM financial_goals
		WHERE active = TRUE
		LIMIT 1`
	var g Goal
	var kind string
	err := r.pool.QueryRow(ctx, q).Scan(&g.ID, &kind, &g.Description, &g.TargetPaise, &g.Active, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("query: %w", err)
	}
	g.Kind = Kind(kind)
	return &g, nil
}
```

- [ ] **Step 8: Run, confirm pass**

```bash
go test ./internal/goal/... -v -timeout 180s
```

- [ ] **Step 9: Full suite + build**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 10: Commit**

```bash
git add internal/goal
git commit -m "feat(goal): domain type + repo with single-active enforcement"
```

---

## Task 3: Goal Telegram commands

**Files:**
- Modify: `internal/telegram/handlers.go` (interface + switch + help)
- Create: `internal/telegram/handlers_goal.go`
- Modify: `internal/telegram/handlers_test.go`

### Commands

- `/goal-set <kind> <rupees> <description...>` — e.g. `/goal-set monthly_savings 20000 save 20k/month for emergency fund`
- `/goal-show` — display current active goal

### Steps

- [ ] **Step 1: Extend `handlers.go`**

Add imports `"github.com/rishabh/kosha/internal/goal"`.

```go
type GoalRepo interface {
	SetActive(ctx context.Context, g goal.Goal) (int64, error)
	GetActive(ctx context.Context) (*goal.Goal, error)
}
```

Add field `goals GoalRepo` on `Handler` + setter `SetGoalRepo`.

Switch cases (HandleCommand):
```go
	case "/goal-set":
		return h.handleGoalSet(ctx, args)
	case "/goal-show":
		return h.handleGoalShow(ctx)
```

helpText add:
```
/goal-set <kind> <rupees> <description>
/goal-show — show current goal
```

- [ ] **Step 2: Create `handlers_goal.go`**

```go
package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/rishabh/kosha/internal/goal"
)

func (h *Handler) handleGoalSet(ctx context.Context, args string) (string, error) {
	if h.goals == nil {
		return "Goal commands not configured.", nil
	}
	parts := strings.SplitN(strings.TrimSpace(args), " ", 3)
	if len(parts) < 3 {
		return "Usage: /goal-set <kind> <rupees> <description>\nKinds: monthly_savings, emergency_fund, other", nil
	}
	kind := goal.NormalizeKind(parts[0])
	if !goal.ValidKind(string(kind)) {
		return fmt.Sprintf("Unknown goal kind %q. Valid: monthly_savings, emergency_fund, other", parts[0]), nil
	}
	rupees, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Target must be a positive number, got %q", parts[1]), nil
	}
	g := goal.Goal{
		Kind:        kind,
		Description: strings.TrimSpace(parts[2]),
		TargetPaise: int64(rupees * 100),
	}
	id, err := h.goals.SetActive(ctx, g)
	if err != nil {
		return "", fmt.Errorf("goal set: %w", err)
	}
	return fmt.Sprintf("Goal set (id %d): %s — ₹%.2f", id, kind, rupees), nil
}

func (h *Handler) handleGoalShow(ctx context.Context) (string, error) {
	if h.goals == nil {
		return "Goal commands not configured.", nil
	}
	g, err := h.goals.GetActive(ctx)
	if err != nil {
		return "", fmt.Errorf("goal get: %w", err)
	}
	if g == nil {
		return "No active goal. Try /goal-set monthly_savings 20000 save 20k/month", nil
	}
	return fmt.Sprintf("Active goal: %s — ₹%.2f\n%s", g.Kind, g.TargetRupees(), g.Description), nil
}
```

- [ ] **Step 3: Append tests to `handlers_test.go`**

```go
type fakeGoalRepo struct {
	set    []goal.Goal
	active *goal.Goal
}

func (f *fakeGoalRepo) SetActive(ctx context.Context, g goal.Goal) (int64, error) {
	f.set = append(f.set, g)
	f.active = &g
	f.active.ID = int64(len(f.set))
	return f.active.ID, nil
}
func (f *fakeGoalRepo) GetActive(ctx context.Context) (*goal.Goal, error) {
	return f.active, nil
}

func TestHandleGoalSet(t *testing.T) {
	gr := &fakeGoalRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetGoalRepo(gr)

	reply, _ := h.HandleCommand(context.Background(), "/goal-set", "monthly_savings 20000 save twenty per month")
	if !strings.Contains(reply, "Goal set") {
		t.Errorf("reply = %q", reply)
	}
	if len(gr.set) != 1 || gr.set[0].TargetPaise != 2_000_000 || gr.set[0].Kind != goal.MonthlySavings {
		t.Errorf("set = %+v", gr.set)
	}
}

func TestHandleGoalShow_None(t *testing.T) {
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetGoalRepo(&fakeGoalRepo{})
	reply, _ := h.HandleCommand(context.Background(), "/goal-show", "")
	if !strings.Contains(strings.ToLower(reply), "no active goal") {
		t.Errorf("reply = %q", reply)
	}
}

func TestHandleGoalShow_Active(t *testing.T) {
	g := &goal.Goal{ID: 1, Kind: goal.MonthlySavings, TargetPaise: 2_000_000, Description: "savings"}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetGoalRepo(&fakeGoalRepo{active: g})
	reply, _ := h.HandleCommand(context.Background(), "/goal-show", "")
	if !strings.Contains(reply, "₹20000") {
		t.Errorf("reply = %q", reply)
	}
}
```

Add `"github.com/rishabh/kosha/internal/goal"` to imports.

- [ ] **Step 4: Run + full suite + commit**

```bash
go test ./internal/telegram/... -v
go build ./...
go test ./... -timeout 240s
git add internal/telegram
git commit -m "feat(telegram): /goal-set and /goal-show"
```

---

## Task 4: Analyst — Snapshot + Opus-backed Q&A and Suggestions

**Files:**
- Create: `internal/analyst/snapshot.go`
- Create: `internal/analyst/snapshot_test.go`
- Create: `internal/analyst/analyst.go`
- Create: `internal/analyst/analyst_test.go`

### Snapshot

A serializable struct that captures everything the LLM needs:
```go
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
```

A `Builder.Build(ctx, now)` method walks `analytics` + `goal` to populate this.

### Steps

- [ ] **Step 1: Write the snapshot test**

`internal/analyst/snapshot_test.go`:
```go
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
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/analyst/...
```

- [ ] **Step 3: Implement `snapshot.go`**

```go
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
	if len(series) >= 4 {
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
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/analyst/... -v
```

- [ ] **Step 5: Write analyst test**

`internal/analyst/analyst_test.go`:
```go
package analyst

import (
	"context"
	"strings"
	"testing"

	"github.com/rishabh/kosha/internal/llm"
)

type fakeLLM struct {
	resp llm.Response
	err  error
	last llm.Request
}

func (f *fakeLLM) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	f.last = req
	return f.resp, f.err
}

func TestAnalystAnswer_PassesSnapshot(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: "You spent ₹5000 on food this month."}}
	a := New(f)
	snap := Snapshot{CurrentMonth: "May 2026", SpendingByCategory: map[string]float64{"food": 5000}}
	out, err := a.Answer(context.Background(), "how much did i spend on food", snap)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(out, "5000") {
		t.Errorf("output = %q", out)
	}
	if !strings.Contains(f.last.User, "food") {
		t.Errorf("user prompt missing question: %q", f.last.User)
	}
	if !strings.Contains(f.last.User, "May 2026") {
		t.Errorf("user prompt missing snapshot: %q", f.last.User)
	}
}

func TestAnalystSuggest_NoGoalReturnsHint(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: "Try saving 10k a month."}}
	a := New(f)
	out, err := a.Suggest(context.Background(), Snapshot{})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(strings.ToLower(out), "goal") {
		t.Errorf("expected goal hint in output for missing goal, got %q", out)
	}
}

func TestAnalystSuggest_WithGoalCallsLLM(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: "Cut dining by ₹2000 to hit your savings goal."}}
	a := New(f)
	out, err := a.Suggest(context.Background(), Snapshot{
		GoalKind: "monthly_savings", GoalTargetRupees: 20000,
		SpendingByCategory: map[string]float64{"food": 6000},
		CurrentMonthIncome: 50000,
	})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(out, "dining") {
		t.Errorf("output = %q", out)
	}
	if !strings.Contains(f.last.System, "personal finance") {
		t.Errorf("system prompt missing role")
	}
}
```

- [ ] **Step 6: Run, confirm fail**

```bash
go test ./internal/analyst/...
```

- [ ] **Step 7: Implement `analyst.go`**

```go
package analyst

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/rishabh/kosha/internal/llm"
)

type LLMClient interface {
	Complete(ctx context.Context, req llm.Request) (llm.Response, error)
}

type Analyst struct {
	llm LLMClient
}

func New(c LLMClient) *Analyst {
	return &Analyst{llm: c}
}

const answerSystem = `You are a careful, concise personal finance advisor. You will be given a user question and a JSON snapshot of their finances. Answer the user's question using the snapshot data. Reply in 1-3 short sentences. Always use Indian Rupees (₹) and round to nearest rupee. Do not invent numbers — if the data is missing, say so.`

const suggestSystem = `You are a careful, concise personal finance advisor. You will be given a JSON snapshot of the user's finances including their financial goal. Produce a single prescriptive recommendation in 1-2 sentences that helps them get closer to their goal. Be concrete (give specific rupee amounts and category names from the snapshot). Always use Indian Rupees (₹) and round to nearest rupee. Do not invent numbers.`

func (a *Analyst) Answer(ctx context.Context, question string, snap Snapshot) (string, error) {
	snapJSON, err := json.Marshal(snap)
	if err != nil {
		return "", fmt.Errorf("marshal snapshot: %w", err)
	}
	user := fmt.Sprintf("User question: %s\n\nSnapshot:\n%s", question, string(snapJSON))
	resp, err := a.llm.Complete(ctx, llm.Request{System: answerSystem, User: user})
	if err != nil {
		return "", fmt.Errorf("llm: %w", err)
	}
	return resp.Content, nil
}

func (a *Analyst) Suggest(ctx context.Context, snap Snapshot) (string, error) {
	if snap.GoalKind == "" {
		return "Set a goal first with /goal-set so suggestions can be tailored to it.", nil
	}
	snapJSON, err := json.Marshal(snap)
	if err != nil {
		return "", fmt.Errorf("marshal snapshot: %w", err)
	}
	user := fmt.Sprintf("Snapshot:\n%s", string(snapJSON))
	resp, err := a.llm.Complete(ctx, llm.Request{System: suggestSystem, User: user})
	if err != nil {
		return "", fmt.Errorf("llm: %w", err)
	}
	return resp.Content, nil
}
```

- [ ] **Step 8: Run, confirm pass**

```bash
go test ./internal/analyst/... -v
```

- [ ] **Step 9: Full suite + commit**

```bash
go build ./...
go test ./... -timeout 240s
git add internal/analyst
git commit -m "feat(analyst): snapshot builder + Opus Answer and Suggest"
```

---

## Task 5: Wire LLM Q&A + `/suggest` command

**Files:**
- Modify: `internal/telegram/handlers.go`
- Create: `internal/telegram/handlers_analyst.go`
- Modify: `internal/telegram/handlers_test.go`

The freeform handler currently returns "Analysis features are coming in a later release" when the parser classifies a message as a query. Replace that with a call into the analyst.

### Steps

- [ ] **Step 1: Extend `handlers.go`**

Add imports:
```go
	"github.com/rishabh/kosha/internal/analyst"
```

Add interface (use a narrow one):
```go
type AnalystService interface {
	Answer(ctx context.Context, question string, snap analyst.Snapshot) (string, error)
	Suggest(ctx context.Context, snap analyst.Snapshot) (string, error)
}

type SnapshotBuilder interface {
	Build(ctx context.Context, now time.Time) (analyst.Snapshot, error)
}
```

Add fields + setters:
```go
	analyst         AnalystService
	snapshotBuilder SnapshotBuilder

func (h *Handler) SetAnalyst(a AnalystService) { h.analyst = a }
func (h *Handler) SetSnapshotBuilder(b SnapshotBuilder) { h.snapshotBuilder = b }
```

Add `/suggest` case in the switch:
```go
	case "/suggest":
		return h.handleSuggest(ctx)
```

Update `HandleFreeform` so the `parser.ResultQuery` branch calls into the analyst instead of returning a placeholder:
```go
	case parser.ResultQuery:
		if h.analyst == nil || h.snapshotBuilder == nil {
			return "Analysis not configured yet.", nil
		}
		snap, err := h.snapshotBuilder.Build(ctx, time.Now().In(h.loc))
		if err != nil {
			return "", fmt.Errorf("snapshot: %w", err)
		}
		ans, err := h.analyst.Answer(ctx, text, snap)
		if err != nil {
			return "Sorry, I couldn't answer that right now.", nil
		}
		return ans, nil
```

(Replace the existing `parser.ResultQuery` branch — the parameter `text` is the original message; make sure it's in scope. If the current `HandleFreeform` doesn't keep `text` accessible, refactor that branch.)

helpText add:
```
/suggest — prescriptive recommendation toward your goal
```

- [ ] **Step 2: Create `handlers_analyst.go`**

```go
package telegram

import (
	"context"
	"fmt"
	"time"
)

func (h *Handler) handleSuggest(ctx context.Context) (string, error) {
	if h.analyst == nil || h.snapshotBuilder == nil {
		return "Analyst not configured yet.", nil
	}
	snap, err := h.snapshotBuilder.Build(ctx, time.Now().In(h.loc))
	if err != nil {
		return "", fmt.Errorf("snapshot: %w", err)
	}
	out, err := h.analyst.Suggest(ctx, snap)
	if err != nil {
		return "Sorry, I couldn't generate a suggestion right now.", nil
	}
	return out, nil
}
```

- [ ] **Step 3: Append tests**

Add to `handlers_test.go`:
```go
type fakeAnalyst struct {
	answer  string
	suggest string
	called  string
}

func (f *fakeAnalyst) Answer(ctx context.Context, q string, snap analyst.Snapshot) (string, error) {
	f.called = "answer:" + q
	return f.answer, nil
}
func (f *fakeAnalyst) Suggest(ctx context.Context, snap analyst.Snapshot) (string, error) {
	f.called = "suggest"
	return f.suggest, nil
}

type fakeSnapshotBuilder struct{ snap analyst.Snapshot }

func (f *fakeSnapshotBuilder) Build(ctx context.Context, now time.Time) (analyst.Snapshot, error) {
	return f.snap, nil
}

func TestHandleSuggest(t *testing.T) {
	an := &fakeAnalyst{suggest: "Cut food by ₹2000"}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalyst(an)
	h.SetSnapshotBuilder(&fakeSnapshotBuilder{})

	reply, _ := h.HandleCommand(context.Background(), "/suggest", "")
	if !strings.Contains(reply, "Cut food") {
		t.Errorf("reply = %q", reply)
	}
	if an.called != "suggest" {
		t.Errorf("called = %q", an.called)
	}
}

func TestHandleFreeform_QueryRoutesToAnalyst(t *testing.T) {
	repo := &fakeRepo{}
	an := &fakeAnalyst{answer: "You spent ₹5000 on food"}
	h := NewHandler(repo, time.UTC)
	h.SetParser(&fakeParser{res: parser.Result{Kind: parser.ResultQuery}})
	h.SetAnalyst(an)
	h.SetSnapshotBuilder(&fakeSnapshotBuilder{})

	reply, _ := h.HandleFreeform(context.Background(), "how much on food this month")
	if !strings.Contains(reply, "5000") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.HasPrefix(an.called, "answer:") {
		t.Errorf("called = %q", an.called)
	}
}
```

Add `"github.com/rishabh/kosha/internal/analyst"` to imports.

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/telegram/... -v
```

- [ ] **Step 5: Full suite + commit**

```bash
go build ./...
go test ./... -timeout 240s
git add internal/telegram
git commit -m "feat(telegram): wire analyst into query intent and add /suggest"
```

---

## Task 6: Notifier interface + Bot.Notify

**Files:**
- Create: `internal/telegram/notifier.go`

The bot wraps `tgbotapi.BotAPI` and knows the allowed user's chat. Add a method that lets non-bot packages send a message.

- [ ] **Step 1: Create `notifier.go`**

```go
package telegram

import (
	"fmt"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// Notify sends an unsolicited message to the configured allowed user.
// The chat ID equals the user ID for direct messages.
func (b *Bot) Notify(text string) error {
	msg := tgbotapi.NewMessage(b.allowedID, text)
	if _, err := b.api.Send(msg); err != nil {
		return fmt.Errorf("notify send: %w", err)
	}
	return nil
}
```

(`b.api` and `b.allowedID` already exist as fields on `Bot`.)

- [ ] **Step 2: Build to confirm**

```bash
go build ./...
```

- [ ] **Step 3: Commit**

```bash
git add internal/telegram/notifier.go
git commit -m "feat(telegram): Bot.Notify for pushing unsolicited messages"
```

---

## Task 7: Digest service + scheduler

**Files:**
- Create: `internal/digest/state.go`
- Create: `internal/digest/digest.go`
- Create: `internal/digest/digest_test.go`
- Modify: `internal/telegram/handlers.go` + `handlers_analyst.go` for `/digest`

A weekly digest contains: cash flow summary + spending by category + prescriptive suggestion. Sent via Notifier.

### Components

- `state.SystemStateRepo` — Get/Set string values by key (uses `system_state` table)
- `digest.Generator` — builds the digest text from snapshot + Suggest
- `digest.Scheduler.Loop(ctx, interval)` — every `interval`, check `system_state["last_digest_at"]`; if ≥7 days ago, send + record.

### Steps

- [ ] **Step 1: Implement `state.go`**

```go
package digest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type StateRepo struct {
	pool *pgxpool.Pool
}

func NewStateRepo(pool *pgxpool.Pool) *StateRepo {
	return &StateRepo{pool: pool}
}

func (r *StateRepo) Get(ctx context.Context, key string) (string, error) {
	var v string
	err := r.pool.QueryRow(ctx, `SELECT value FROM system_state WHERE key = $1`, key).Scan(&v)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("get: %w", err)
	}
	return v, nil
}

func (r *StateRepo) Set(ctx context.Context, key, value string) error {
	const q = `
		INSERT INTO system_state (key, value, updated_at) VALUES ($1, $2, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`
	if _, err := r.pool.Exec(ctx, q, key, value); err != nil {
		return fmt.Errorf("set: %w", err)
	}
	return nil
}

func (r *StateRepo) GetTime(ctx context.Context, key string) (time.Time, error) {
	v, err := r.Get(ctx, key)
	if err != nil || v == "" {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, v)
}

func (r *StateRepo) SetTime(ctx context.Context, key string, t time.Time) error {
	return r.Set(ctx, key, t.UTC().Format(time.RFC3339))
}
```

- [ ] **Step 2: Implement `digest.go`**

```go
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
	snap    SnapshotBuilder
	sug     Suggester
	notify  Notifier
	state   *StateRepo
	clock   func() time.Time
	loc     *time.Location
	log     *slog.Logger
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
	fmt.Fprintf(&b, "  Total: ₹%.2f\n\n", total)
	fmt.Fprintf(&b, "Income this month: ₹%.2f\n", snap.CurrentMonthIncome)
	fmt.Fprintf(&b, "Net cash flow: ₹%.2f\n", snap.CurrentMonthIncome-total)
	fmt.Fprintf(&b, "Net worth: ₹%.2f\n", snap.NetWorthRupees)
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
// Returns (sent bool, err error).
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

// Loop checks every `interval` whether to send. Errors are logged; loop continues.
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
```

- [ ] **Step 3: Write `digest_test.go`**

```go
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
	mu    sync.Mutex
	sent  []string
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
```

(`MaybeSend` is exercised end-to-end against Postgres in a future test if needed, but for this plan unit testing `Generate` is enough since `MaybeSend` is thin glue.)

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/digest/... -v
```

- [ ] **Step 5: Add `/digest` to Telegram**

In `handlers.go` switch:
```go
	case "/digest":
		return h.handleDigest(ctx)
```

In `handlers_analyst.go` append:
```go
type Digester interface {
	Generate(ctx context.Context, now time.Time) (string, error)
}

func (h *Handler) SetDigester(d Digester) { h.digester = d }

func (h *Handler) handleDigest(ctx context.Context) (string, error) {
	if h.digester == nil {
		return "Digest not configured.", nil
	}
	return h.digester.Generate(ctx, time.Now().In(h.loc))
}
```

Add the `digester Digester` field to `Handler` in `handlers.go`.

helpText add:
```
/digest — preview the weekly digest
```

- [ ] **Step 6: Append test**

```go
type fakeDigester struct{ text string }

func (f *fakeDigester) Generate(ctx context.Context, now time.Time) (string, error) {
	return f.text, nil
}

func TestHandleDigest(t *testing.T) {
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetDigester(&fakeDigester{text: "weekly digest body"})

	reply, _ := h.HandleCommand(context.Background(), "/digest", "")
	if !strings.Contains(reply, "weekly digest body") {
		t.Errorf("reply = %q", reply)
	}
}
```

- [ ] **Step 7: Run + full suite + build + commit**

```bash
go test ./... -timeout 240s
go build ./...
git add internal/digest internal/telegram
git commit -m "feat(digest): weekly digest generator + scheduler + /digest command"
```

---

## Task 8: Wire it all up in `main.go`

**Files:**
- Modify: `cmd/kosha/main.go`

- [ ] **Step 1: Patch**

Add imports:
```go
	"github.com/rishabh/kosha/internal/analyst"
	"github.com/rishabh/kosha/internal/digest"
	"github.com/rishabh/kosha/internal/goal"
```

After `assetRepo := asset.NewRepo(pool)`:
```go
	goalRepo := goal.NewRepo(pool)
	stateRepo := digest.NewStateRepo(pool)
```

Build the reasoner LLM client and analyst:
```go
	reasonerClient := llm.NewClient(llm.Options{
		BaseURL: cfg.OpenRouterBaseURL,
		APIKey:  cfg.OpenRouterAPIKey,
		Model:   cfg.ReasonerModel,
	})
	analystSvc := analyst.New(reasonerClient)
	snapBuilder := analyst.NewBuilder(analyticsSvc, goalRepo)
```

Attach to handler:
```go
	handler.SetGoalRepo(goalRepo)
	handler.SetAnalyst(analystSvc)
	handler.SetSnapshotBuilder(snapBuilder)
```

After `bot, err := telegram.NewBot(...)`, build the digester:
```go
	digestGen := digest.NewGenerator(snapBuilder, analystSvc, bot, stateRepo, loc, log)
	handler.SetDigester(digestGen)
```

Note `bot` implements `digest.Notifier` because of the `Notify` method added in Task 6. Confirm with `var _ digest.Notifier = (*telegram.Bot)(nil)` if you want a compile-time check, or just rely on `go build`.

Bump `wg.Add(4)` to `wg.Add(5)` and add a fifth goroutine:
```go
	go func() {
		defer wg.Done()
		defer cancel()
		digestGen.Loop(ctx, 6*time.Hour)
	}()
```

- [ ] **Step 2: Build + full suite**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 3: Commit**

```bash
git add cmd/kosha
git commit -m "feat(main): wire goals, analyst, digest scheduler"
```

---

## Task 9: Final review + tag

- [ ] **Step 1: gofmt + vet + docker build**

```bash
gofmt -s -w .
go vet ./...
docker build -t kosha:dev .
```

- [ ] **Step 2: Tag**

```bash
git tag -a v0.7.0-suggestions -m "Plan 7 complete: goals, LLM Q&A, suggestions, weekly digest"
```

---

## Self-Review Notes

- **Spec coverage:** Goal entity ✅ (single active enforced by unique partial index), `/goal-set` + `/goal-show` ✅, free-form Q&A via Opus ✅ (existing parser intent="query" now flows into analyst.Answer), prescriptive suggestions ✅ (`/suggest`), weekly digest with auto-send + manual `/digest` preview ✅. Anomaly alerts deferred.
- **Type consistency:** `analyst.AnalyticsSource` and `analyst.GoalSource` match the methods already exposed by `*analytics.Analytics` and `*goal.Repo` respectively. The `telegram.Handler` setters are independent so any subset can be wired (useful for tests).
- **Cost note:** `Suggest` and `Answer` use `cfg.ReasonerModel` (Opus by default — ~15x cost vs Haiku). The parser still uses Haiku. The digest sends one `Suggest` call per week → ~1 Opus call/week + ad-hoc `/suggest` and Q&A. Affordable for a single user.
- **Scheduling:** Digest tick fires every 6 hours; if last_digest_at is ≥7 days old, send. First boot sends immediately because `last_digest_at` is empty — adjust the state row manually if you want a delayed first send.
- **Concurrency:** `bot.Notify` calls `bot.api.Send` from a goroutine other than `bot.Run`. The telegram-bot-api `BotAPI.Send` is goroutine-safe (it just executes an HTTP call) so this is fine.
- **Open assumption:** The free-form parser already classifies `intent="query"` for question-like messages. With the analyst wired in, these now flow through Opus end-to-end. If the parser is wrong (e.g. classifies a record as a query), the analyst will still try to answer — graceful failure mode.
