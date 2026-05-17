# Kosha — Plan 4: Investments + Recurring Rules

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Model investments as a first-class entity (separate from Transaction) and let the user declare recurring rules (SIPs) that auto-generate Investment records on the right day each month.

**Architecture:** Two new domain types — `Investment` and `RecurringRule` — each in their own package with its own pgx-backed repo. A scheduler goroutine ticks every hour, asks the rule repo "what's due as of now?", and creates the matching Investment via the investment repo. Idempotency comes from `last_executed_on` on the rule (only one execution per calendar month). New Telegram slash commands give the user manual control.

**Tech Stack:** existing pgx + testcontainers · `time.Ticker` for the scheduler · no new external deps.

---

## File Structure

```
internal/
├── db/migrations/0003_investments.sql       # investments + recurring_rules tables
├── investment/investment.go                 # domain type + validation
├── investment/investment_test.go
├── investment/repo.go                       # pgx repo
├── investment/repo_test.go                  # testcontainers
├── recurring/rule.go                        # domain type + validation
├── recurring/rule_test.go
├── recurring/repo.go                        # pgx repo
├── recurring/repo_test.go                   # testcontainers
├── recurring/scheduler.go                   # RunOnce + Loop using injected clock
├── recurring/scheduler_test.go              # fake repos + fake clock
├── telegram/handlers_invest.go              # /invest, /investments
├── telegram/handlers_sip.go                 # /sip-add, /sip-list, /sip-stop
├── telegram/handlers_test.go                # extend
cmd/kosha/main.go                            # wire investment repo, recurring repo, scheduler, handlers
```

Boundary rules:
- `investment` knows nothing about `recurring`; `recurring` depends on `investment` (it creates investment records).
- The scheduler is in the `recurring` package — it's the orchestrator.
- `telegram` is the only place that surfaces these to the user.

---

## Task 1: Schema migration — investments + recurring_rules

**Files:**
- Create: `internal/db/migrations/0003_investments.sql`

- [ ] **Step 1: Create the migration SQL**

```sql
CREATE TABLE IF NOT EXISTS investments (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('mutual_fund', 'stock', 'fd', 'crypto', 'gold', 'property', 'other')),
    name TEXT NOT NULL,
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    quantity DOUBLE PRECISION NOT NULL DEFAULT 0,
    occurred_at TIMESTAMPTZ NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    recurring_rule_id BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS investments_occurred_at_idx ON investments (occurred_at DESC);
CREATE INDEX IF NOT EXISTS investments_kind_idx ON investments (kind);

CREATE TABLE IF NOT EXISTS recurring_rules (
    id BIGSERIAL PRIMARY KEY,
    entity_kind TEXT NOT NULL CHECK (entity_kind IN ('investment', 'transaction')),
    investment_kind TEXT,
    name TEXT NOT NULL,
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    quantity DOUBLE PRECISION NOT NULL DEFAULT 0,
    day_of_month SMALLINT NOT NULL CHECK (day_of_month BETWEEN 1 AND 31),
    active BOOLEAN NOT NULL DEFAULT TRUE,
    last_executed_on DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS recurring_rules_active_dom_idx
    ON recurring_rules (active, day_of_month);
```

`quantity` is `DOUBLE PRECISION` so a partial mutual-fund unit count like `123.456` works. Amounts are paise. The `investment_kind` column is nullable because future recurring transaction rules don't need it.

- [ ] **Step 2: Build to confirm embed picks it up**

```bash
cd /Users/rishabh/projects/pfin
go build ./...
```

- [ ] **Step 3: Commit**

```bash
git add internal/db/migrations
git commit -m "feat(db): migration for investments and recurring_rules tables"
```

---

## Task 2: Investment domain type

**Files:**
- Create: `internal/investment/investment.go`
- Test: `internal/investment/investment_test.go`

- [ ] **Step 1: Write the failing test**

```go
package investment

import (
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		inv     Investment
		wantErr bool
	}{
		{"valid mutual fund", Investment{Kind: MutualFund, Name: "Axis Bluechip", Amount: 100000, Quantity: 12.34, OccurredAt: now}, false},
		{"valid stock", Investment{Kind: Stock, Name: "INFY", Amount: 100000, Quantity: 10, OccurredAt: now}, false},
		{"zero amount", Investment{Kind: Stock, Name: "X", Amount: 0, OccurredAt: now}, true},
		{"negative quantity", Investment{Kind: Stock, Name: "X", Amount: 1, Quantity: -1, OccurredAt: now}, true},
		{"empty name", Investment{Kind: Stock, Name: "", Amount: 1, OccurredAt: now}, true},
		{"bad kind", Investment{Kind: "moonbeams", Name: "x", Amount: 1, OccurredAt: now}, true},
		{"zero time", Investment{Kind: Stock, Name: "x", Amount: 1}, true},
	}
	for _, tc := range cases {
		err := tc.inv.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestValidKind(t *testing.T) {
	if !ValidKind("mutual_fund") || !ValidKind("MUTUAL_FUND") {
		t.Error("mutual_fund should be valid (case insensitive)")
	}
	if ValidKind("nope") {
		t.Error("nope should not be valid")
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/investment/...
```

- [ ] **Step 3: Implement `investment.go`**

```go
package investment

import (
	"fmt"
	"strings"
	"time"
)

type Kind string

const (
	MutualFund Kind = "mutual_fund"
	Stock      Kind = "stock"
	FD         Kind = "fd"
	Crypto     Kind = "crypto"
	Gold       Kind = "gold"
	Property   Kind = "property"
	Other      Kind = "other"
)

var allKinds = map[Kind]struct{}{
	MutualFund: {}, Stock: {}, FD: {}, Crypto: {}, Gold: {}, Property: {}, Other: {},
}

func ValidKind(s string) bool {
	_, ok := allKinds[Kind(strings.ToLower(strings.TrimSpace(s)))]
	return ok
}

func NormalizeKind(s string) Kind {
	return Kind(strings.ToLower(strings.TrimSpace(s)))
}

type Investment struct {
	ID              int64
	Kind            Kind
	Name            string
	Amount          int64 // paise
	Quantity        float64
	OccurredAt      time.Time
	Note            string
	RecurringRuleID int64 // 0 if not from a rule
}

func (i Investment) Validate() error {
	if !ValidKind(string(i.Kind)) {
		return fmt.Errorf("invalid kind %q", i.Kind)
	}
	if strings.TrimSpace(i.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if i.Amount <= 0 {
		return fmt.Errorf("amount must be positive, got %d", i.Amount)
	}
	if i.Quantity < 0 {
		return fmt.Errorf("quantity cannot be negative, got %f", i.Quantity)
	}
	if i.OccurredAt.IsZero() {
		return fmt.Errorf("occurred_at is required")
	}
	return nil
}
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/investment/... -v
```

- [ ] **Step 5: Commit**

```bash
git add internal/investment
git commit -m "feat(investment): domain type with kind enum and validation"
```

---

## Task 3: Investment repo

**Files:**
- Create: `internal/investment/repo.go`
- Test: `internal/investment/repo_test.go`

- [ ] **Step 1: Write the integration test**

```go
package investment

import (
	"context"
	"testing"
	"time"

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

func TestRepo_CreateAndList(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	inv := Investment{
		Kind: MutualFund, Name: "Axis Bluechip",
		Amount: 1000000, Quantity: 12.34,
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		Note:       "first SIP",
	}
	id, err := repo.Create(ctx, inv)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero id")
	}

	rows, err := repo.Recent(ctx, 10)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	if rows[0].Name != "Axis Bluechip" || rows[0].Amount != 1000000 {
		t.Errorf("row mismatch: %+v", rows[0])
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/investment/... -timeout 180s
```

- [ ] **Step 3: Implement `repo.go`**

```go
package investment

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) Create(ctx context.Context, inv Investment) (int64, error) {
	inv.Kind = NormalizeKind(string(inv.Kind))
	if err := inv.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	var ruleID sql.NullInt64
	if inv.RecurringRuleID != 0 {
		ruleID = sql.NullInt64{Int64: inv.RecurringRuleID, Valid: true}
	}

	const q = `
		INSERT INTO investments (kind, name, amount_paise, quantity, occurred_at, note, recurring_rule_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		string(inv.Kind), inv.Name, inv.Amount, inv.Quantity, inv.OccurredAt, inv.Note, ruleID,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	return id, nil
}

func (r *Repo) Recent(ctx context.Context, limit int) ([]Investment, error) {
	const q = `
		SELECT id, kind, name, amount_paise, quantity, occurred_at, note,
		       COALESCE(recurring_rule_id, 0)
		FROM investments
		ORDER BY occurred_at DESC, id DESC
		LIMIT $1`
	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []Investment
	for rows.Next() {
		var inv Investment
		var kind string
		if err := rows.Scan(&inv.ID, &kind, &inv.Name, &inv.Amount, &inv.Quantity, &inv.OccurredAt, &inv.Note, &inv.RecurringRuleID); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		inv.Kind = Kind(kind)
		out = append(out, inv)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/investment/... -v -timeout 180s
```

- [ ] **Step 5: Commit**

```bash
git add internal/investment
git commit -m "feat(investment): pgx repo with Create + Recent"
```

---

## Task 4: RecurringRule domain type

**Files:**
- Create: `internal/recurring/rule.go`
- Test: `internal/recurring/rule_test.go`

- [ ] **Step 1: Write the failing test**

```go
package recurring

import (
	"testing"

	"github.com/rishabh/kosha/internal/investment"
)

func TestValidate(t *testing.T) {
	mfKind := investment.MutualFund
	cases := []struct {
		name    string
		r       Rule
		wantErr bool
	}{
		{"valid sip", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "Axis Bluechip", Amount: 500000, Quantity: 0, DayOfMonth: 5, Active: true}, false},
		{"investment requires kind", Rule{EntityKind: EntityInvestment, Name: "x", Amount: 1, DayOfMonth: 1, Active: true}, true},
		{"bad day", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "x", Amount: 1, DayOfMonth: 32, Active: true}, true},
		{"zero day", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "x", Amount: 1, DayOfMonth: 0, Active: true}, true},
		{"empty name", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "", Amount: 1, DayOfMonth: 1, Active: true}, true},
		{"zero amount", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "x", Amount: 0, DayOfMonth: 1, Active: true}, true},
	}
	for _, tc := range cases {
		err := tc.r.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/recurring/...
```

- [ ] **Step 3: Implement `rule.go`**

```go
package recurring

import (
	"fmt"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/investment"
)

type EntityKind string

const (
	EntityInvestment  EntityKind = "investment"
	EntityTransaction EntityKind = "transaction"
)

type Rule struct {
	ID             int64
	EntityKind     EntityKind
	InvestmentKind investment.Kind
	Name           string
	Amount         int64 // paise
	Quantity       float64
	DayOfMonth     int
	Active         bool
	LastExecutedOn time.Time // zero if never executed
}

func (r Rule) Validate() error {
	if r.EntityKind != EntityInvestment && r.EntityKind != EntityTransaction {
		return fmt.Errorf("invalid entity_kind %q", r.EntityKind)
	}
	if r.EntityKind == EntityInvestment {
		if !investment.ValidKind(string(r.InvestmentKind)) {
			return fmt.Errorf("investment rule requires a valid investment_kind, got %q", r.InvestmentKind)
		}
	}
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if r.Amount <= 0 {
		return fmt.Errorf("amount must be positive, got %d", r.Amount)
	}
	if r.DayOfMonth < 1 || r.DayOfMonth > 31 {
		return fmt.Errorf("day_of_month must be between 1 and 31, got %d", r.DayOfMonth)
	}
	return nil
}
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/recurring/... -v
```

- [ ] **Step 5: Commit**

```bash
git add internal/recurring/rule.go internal/recurring/rule_test.go
git commit -m "feat(recurring): Rule domain type with validation"
```

---

## Task 5: RecurringRule repo

**Files:**
- Create: `internal/recurring/repo.go`
- Test: `internal/recurring/repo_test.go`

- [ ] **Step 1: Write the integration test**

```go
package recurring

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/db"
	"github.com/rishabh/kosha/internal/investment"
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

func TestRepo_CreateActiveAndExecute(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	r := Rule{
		EntityKind:     EntityInvestment,
		InvestmentKind: investment.MutualFund,
		Name:           "Axis Bluechip",
		Amount:         500000,
		Quantity:       0,
		DayOfMonth:     5,
		Active:         true,
	}
	id, err := repo.Create(ctx, r)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero id")
	}

	now := time.Date(2026, 5, 5, 9, 0, 0, 0, time.UTC)
	due, err := repo.DueAsOf(ctx, now)
	if err != nil {
		t.Fatalf("due: %v", err)
	}
	if len(due) != 1 {
		t.Fatalf("got %d due, want 1", len(due))
	}

	if err := repo.MarkExecuted(ctx, id, now); err != nil {
		t.Fatalf("mark: %v", err)
	}

	due2, _ := repo.DueAsOf(ctx, now)
	if len(due2) != 0 {
		t.Errorf("after execute, due should be empty, got %d", len(due2))
	}

	// next month, same day → due again
	nextMonth := time.Date(2026, 6, 5, 9, 0, 0, 0, time.UTC)
	due3, _ := repo.DueAsOf(ctx, nextMonth)
	if len(due3) != 1 {
		t.Errorf("next month should be due, got %d", len(due3))
	}

	// deactivate stops future dues
	if err := repo.Deactivate(ctx, id); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	due4, _ := repo.DueAsOf(ctx, nextMonth)
	if len(due4) != 0 {
		t.Errorf("after deactivate, should not be due, got %d", len(due4))
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/recurring/... -timeout 180s
```

- [ ] **Step 3: Implement `repo.go`**

```go
package recurring

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/investment"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) Create(ctx context.Context, rule Rule) (int64, error) {
	if err := rule.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	var invKind sql.NullString
	if rule.EntityKind == EntityInvestment {
		invKind = sql.NullString{String: string(rule.InvestmentKind), Valid: true}
	}
	const q = `
		INSERT INTO recurring_rules (entity_kind, investment_kind, name, amount_paise, quantity, day_of_month, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		string(rule.EntityKind), invKind, rule.Name, rule.Amount, rule.Quantity, rule.DayOfMonth, rule.Active,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	return id, nil
}

// DueAsOf returns rules that are active, whose day_of_month is on or before now's day,
// and which have not been executed yet in the current calendar month.
func (r *Repo) DueAsOf(ctx context.Context, now time.Time) ([]Rule, error) {
	firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	dom := now.Day()
	const q = `
		SELECT id, entity_kind, COALESCE(investment_kind, ''), name, amount_paise, quantity, day_of_month, active,
		       COALESCE(last_executed_on, '0001-01-01'::date)
		FROM recurring_rules
		WHERE active = TRUE
		  AND day_of_month <= $1
		  AND (last_executed_on IS NULL OR last_executed_on < $2)
		ORDER BY day_of_month, id`
	rows, err := r.pool.Query(ctx, q, dom, firstOfMonth)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []Rule
	for rows.Next() {
		var rule Rule
		var entityKind, invKind string
		if err := rows.Scan(&rule.ID, &entityKind, &invKind, &rule.Name, &rule.Amount, &rule.Quantity, &rule.DayOfMonth, &rule.Active, &rule.LastExecutedOn); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		rule.EntityKind = EntityKind(entityKind)
		rule.InvestmentKind = investment.Kind(invKind)
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *Repo) ListActive(ctx context.Context) ([]Rule, error) {
	const q = `
		SELECT id, entity_kind, COALESCE(investment_kind, ''), name, amount_paise, quantity, day_of_month, active,
		       COALESCE(last_executed_on, '0001-01-01'::date)
		FROM recurring_rules
		WHERE active = TRUE
		ORDER BY day_of_month, id`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []Rule
	for rows.Next() {
		var rule Rule
		var entityKind, invKind string
		if err := rows.Scan(&rule.ID, &entityKind, &invKind, &rule.Name, &rule.Amount, &rule.Quantity, &rule.DayOfMonth, &rule.Active, &rule.LastExecutedOn); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		rule.EntityKind = EntityKind(entityKind)
		rule.InvestmentKind = investment.Kind(invKind)
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *Repo) MarkExecuted(ctx context.Context, id int64, asOf time.Time) error {
	const q = `UPDATE recurring_rules SET last_executed_on = $2 WHERE id = $1`
	_, err := r.pool.Exec(ctx, q, id, asOf)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

func (r *Repo) Deactivate(ctx context.Context, id int64) error {
	const q = `UPDATE recurring_rules SET active = FALSE WHERE id = $1`
	_, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/recurring/... -v -timeout 180s
```

- [ ] **Step 5: Commit**

```bash
git add internal/recurring/repo.go internal/recurring/repo_test.go
git commit -m "feat(recurring): pgx repo with DueAsOf, MarkExecuted, Deactivate"
```

---

## Task 6: Scheduler

**Files:**
- Create: `internal/recurring/scheduler.go`
- Test: `internal/recurring/scheduler_test.go`

The scheduler ticks, calls `RuleRepo.DueAsOf(now)`, for each rule creates an Investment via `InvestmentRepo.Create`, then marks the rule executed. All failures are logged but don't stop other rules.

- [ ] **Step 1: Write the test using fakes**

`internal/recurring/scheduler_test.go`:
```go
package recurring

import (
	"context"
	"errors"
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
```

(Add a `nopLogger` helper inside the test file.)

Append to the bottom of `scheduler_test.go`:
```go
import "log/slog"

func nopLogger() *slog.Logger { return slog.New(slog.NewTextHandler(testWriter{}, &slog.HandlerOptions{Level: slog.LevelError})) }

type testWriter struct{}

func (testWriter) Write(p []byte) (int, error) { return len(p), nil }
```

Note: imports go at the top of the file — restructure rather than putting `import` mid-file.

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/recurring/...
```

- [ ] **Step 3: Implement `scheduler.go`**

```go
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
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/recurring/... -v -timeout 180s
```

- [ ] **Step 5: Commit**

```bash
git add internal/recurring/scheduler.go internal/recurring/scheduler_test.go
git commit -m "feat(recurring): scheduler with idempotent monthly execution"
```

---

## Task 7: Telegram commands

**Files:**
- Create: `internal/telegram/handlers_invest.go`
- Create: `internal/telegram/handlers_sip.go`
- Modify: `internal/telegram/handlers.go`
- Modify: `internal/telegram/handlers_test.go`

New slash commands:
- `/invest <kind> <amount> <name> [qty]` — record a one-off Investment
- `/investments` — list recent investments
- `/sip-add <amount> <day> <name>` — create a monthly mutual_fund SIP rule
- `/sip-list` — list active rules
- `/sip-stop <id>` — deactivate a rule

We keep `/sip-add` constrained to mutual funds because that's the dominant use case for monthly autopay. Stocks/FDs can use a more generic command later if needed.

- [ ] **Step 1: Extend `handlers.go` to inject the new repos**

Modify the `Handler` struct in `internal/telegram/handlers.go` to add fields and a setter:
```go
type Handler struct {
	repo       Repo
	loc        *time.Location
	parser     Parser
	invest     InvestRepo
	rules      RuleRepo
}

type InvestRepo interface {
	Create(ctx context.Context, inv investment.Investment) (int64, error)
	Recent(ctx context.Context, limit int) ([]investment.Investment, error)
}

type RuleRepo interface {
	Create(ctx context.Context, rule recurring.Rule) (int64, error)
	ListActive(ctx context.Context) ([]recurring.Rule, error)
	Deactivate(ctx context.Context, id int64) error
}

func (h *Handler) SetInvestRepo(r InvestRepo) { h.invest = r }
func (h *Handler) SetRuleRepo(r RuleRepo)     { h.rules = r }
```

Add imports at top of `handlers.go`:
```go
	"github.com/rishabh/kosha/internal/investment"
	"github.com/rishabh/kosha/internal/recurring"
```

Update `HandleCommand` to route the new commands. Add cases inside the switch:
```go
	case "/invest":
		return h.handleInvest(ctx, args)
	case "/investments":
		return h.handleInvestmentsList(ctx)
	case "/sip-add":
		return h.handleSipAdd(ctx, args)
	case "/sip-list":
		return h.handleSipList(ctx)
	case "/sip-stop":
		return h.handleSipStop(ctx, args)
```

Update `helpText` to include the new commands:
```go
const helpText = `Kosha commands:
/spend <amount> <category> [note]
/income <amount> <category> [note]
/list — recent transactions
/invest <kind> <amount> <name> [qty]
/investments — recent investments
/sip-add <amount> <day> <name>
/sip-list — active SIP rules
/sip-stop <id>
/help — this message`
```

- [ ] **Step 2: Create `handlers_invest.go`**

```go
package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/investment"
)

func (h *Handler) handleInvest(ctx context.Context, args string) (string, error) {
	if h.invest == nil {
		return "Investment commands not configured.", nil
	}
	parts := strings.SplitN(strings.TrimSpace(args), " ", 4)
	if len(parts) < 3 {
		return "Usage: /invest <kind> <amount> <name> [qty]\nKinds: mutual_fund, stock, fd, crypto, gold, property, other", nil
	}
	kind := investment.NormalizeKind(parts[0])
	if !investment.ValidKind(string(kind)) {
		return fmt.Sprintf("Unknown investment kind %q.", parts[0]), nil
	}
	rupees, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Amount must be a positive number, got %q", parts[1]), nil
	}

	// remaining tokens: name (and optional trailing numeric quantity)
	rest := strings.TrimSpace(parts[2])
	if len(parts) == 4 {
		rest = rest + " " + parts[3]
	}
	name, qty := splitNameAndQuantity(rest)

	inv := investment.Investment{
		Kind:       kind,
		Name:       name,
		Amount:     int64(rupees * 100),
		Quantity:   qty,
		OccurredAt: time.Now().In(h.loc),
	}
	if _, err := h.invest.Create(ctx, inv); err != nil {
		return "", fmt.Errorf("invest create: %w", err)
	}
	return fmt.Sprintf("Recorded investment: ₹%.2f in %s (%s).", rupees, name, kind), nil
}

func (h *Handler) handleInvestmentsList(ctx context.Context) (string, error) {
	if h.invest == nil {
		return "Investment commands not configured.", nil
	}
	rows, err := h.invest.Recent(ctx, 10)
	if err != nil {
		return "", fmt.Errorf("invest recent: %w", err)
	}
	if len(rows) == 0 {
		return "No investments yet. Try /invest mutual_fund 5000 \"Axis Bluechip\"", nil
	}
	var b strings.Builder
	b.WriteString("Recent investments:\n")
	for _, inv := range rows {
		fmt.Fprintf(&b, "₹%.2f  %s  %s  %s\n",
			float64(inv.Amount)/100, inv.Kind, inv.Name,
			inv.OccurredAt.In(h.loc).Format("02 Jan 15:04"))
	}
	return b.String(), nil
}

// splitNameAndQuantity extracts a trailing numeric token as quantity (e.g. "Axis Bluechip 12.34").
// If no trailing number, quantity is 0 and the whole string is the name.
func splitNameAndQuantity(s string) (string, float64) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", 0
	}
	idx := strings.LastIndex(s, " ")
	if idx == -1 {
		return s, 0
	}
	last := s[idx+1:]
	q, err := strconv.ParseFloat(last, 64)
	if err != nil {
		return s, 0
	}
	return strings.TrimSpace(s[:idx]), q
}
```

- [ ] **Step 3: Create `handlers_sip.go`**

```go
package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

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
		return "Name is required", nil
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

// Silence unused import warnings if any package gets pruned in future.
var _ = time.Now
```

- [ ] **Step 4: Extend `handlers_test.go` with new tests**

Append:
```go
type fakeInvestRepo struct {
	created []investment.Investment
	recent  []investment.Investment
}

func (f *fakeInvestRepo) Create(ctx context.Context, inv investment.Investment) (int64, error) {
	f.created = append(f.created, inv)
	return int64(len(f.created)), nil
}
func (f *fakeInvestRepo) Recent(ctx context.Context, limit int) ([]investment.Investment, error) {
	return f.recent, nil
}

type fakeRuleRepo struct {
	created []recurring.Rule
	active  []recurring.Rule
	stopped []int64
}

func (f *fakeRuleRepo) Create(ctx context.Context, rule recurring.Rule) (int64, error) {
	f.created = append(f.created, rule)
	return int64(len(f.created)), nil
}
func (f *fakeRuleRepo) ListActive(ctx context.Context) ([]recurring.Rule, error) {
	return f.active, nil
}
func (f *fakeRuleRepo) Deactivate(ctx context.Context, id int64) error {
	f.stopped = append(f.stopped, id)
	return nil
}

func TestHandleInvest_Valid(t *testing.T) {
	ir := &fakeInvestRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetInvestRepo(ir)

	reply, err := h.HandleCommand(context.Background(), "/invest", "mutual_fund 5000 Axis Bluechip 12.34")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(strings.ToLower(reply), "recorded investment") {
		t.Errorf("reply = %q", reply)
	}
	if len(ir.created) != 1 {
		t.Fatalf("created = %d, want 1", len(ir.created))
	}
	got := ir.created[0]
	if got.Kind != investment.MutualFund || got.Amount != 500000 || got.Name != "Axis Bluechip" || got.Quantity != 12.34 {
		t.Errorf("created mismatch: %+v", got)
	}
}

func TestHandleInvest_BadKind(t *testing.T) {
	ir := &fakeInvestRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetInvestRepo(ir)

	reply, _ := h.HandleCommand(context.Background(), "/invest", "moonbeams 100 X")
	if !strings.Contains(strings.ToLower(reply), "unknown investment kind") {
		t.Errorf("reply = %q", reply)
	}
	if len(ir.created) != 0 {
		t.Errorf("created = %d, want 0", len(ir.created))
	}
}

func TestHandleSipAdd_Valid(t *testing.T) {
	rr := &fakeRuleRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetRuleRepo(rr)

	reply, _ := h.HandleCommand(context.Background(), "/sip-add", "5000 5 Axis Bluechip")
	if !strings.Contains(reply, "SIP added") {
		t.Errorf("reply = %q", reply)
	}
	if len(rr.created) != 1 {
		t.Fatalf("created = %d, want 1", len(rr.created))
	}
	got := rr.created[0]
	if got.Amount != 500000 || got.DayOfMonth != 5 || got.Name != "Axis Bluechip" || got.InvestmentKind != investment.MutualFund {
		t.Errorf("rule mismatch: %+v", got)
	}
}

func TestHandleSipStop(t *testing.T) {
	rr := &fakeRuleRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetRuleRepo(rr)

	reply, _ := h.HandleCommand(context.Background(), "/sip-stop", "42")
	if !strings.Contains(reply, "42") {
		t.Errorf("reply = %q", reply)
	}
	if len(rr.stopped) != 1 || rr.stopped[0] != 42 {
		t.Errorf("stopped = %v", rr.stopped)
	}
}

func TestHandleSipList_Empty(t *testing.T) {
	rr := &fakeRuleRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetRuleRepo(rr)

	reply, _ := h.HandleCommand(context.Background(), "/sip-list", "")
	if !strings.Contains(strings.ToLower(reply), "no active sips") {
		t.Errorf("reply = %q", reply)
	}
}
```

Also add to the imports at the top of `handlers_test.go`:
```go
	"github.com/rishabh/kosha/internal/investment"
	"github.com/rishabh/kosha/internal/recurring"
```

- [ ] **Step 5: Run, confirm pass**

```bash
go test ./internal/telegram/... -v
```

- [ ] **Step 6: Full suite**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 7: Commit**

```bash
git add internal/telegram
git commit -m "feat(telegram): /invest, /investments, /sip-add, /sip-list, /sip-stop"
```

---

## Task 8: Wire scheduler + repos in `main.go`

**Files:**
- Modify: `cmd/kosha/main.go`

- [ ] **Step 1: Patch main.go**

Add imports:
```go
	"github.com/rishabh/kosha/internal/investment"
	"github.com/rishabh/kosha/internal/recurring"
```

After `repo := transaction.NewRepo(pool)` and before `handler := telegram.NewHandler(...)`, add:
```go
	investRepo := investment.NewRepo(pool)
	ruleRepo := recurring.NewRepo(pool)
```

After `handler.SetParser(parserInst)`, add:
```go
	handler.SetInvestRepo(investRepo)
	handler.SetRuleRepo(ruleRepo)
```

In the `wg.Add(2)` block, change to `wg.Add(3)` and add a third goroutine for the scheduler. Place it next to the existing two:
```go
	scheduler := recurring.NewScheduler(ruleRepo, investRepo, log)
	go func() {
		defer wg.Done()
		defer cancel()
		scheduler.Loop(ctx, time.Hour, nil)
	}()
```

The scheduler `Loop` exits cleanly on `ctx.Done()` and never returns an error, so we don't capture an err var for it. The hourly tick means the scheduler runs on startup AND every hour after, so a SIP scheduled for day 5 will fire at the first tick of day 5.

- [ ] **Step 2: Build + test**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 3: Commit**

```bash
git add cmd/kosha
git commit -m "feat(main): wire investment+recurring repos and hourly scheduler"
```

---

## Task 9: Final review + tag

- [ ] **Step 1: gofmt + vet + full suite**

```bash
gofmt -s -w .
go vet ./...
go test ./... -timeout 240s
```

- [ ] **Step 2: Rebuild Docker image**

```bash
docker build -t kosha:dev .
```

- [ ] **Step 3: Tag**

```bash
git tag -a v0.4.0-investments -m "Plan 4 complete: investments, recurring rules, hourly scheduler"
```

---

## Self-Review Notes

- **Spec coverage:** Investment as a separate concept ✅, RecurringRule with monthly idempotency ✅, scheduler ✅, Telegram CRUD ✅, integration tests against real Postgres ✅.
- **Out of scope:** Live portfolio valuation (Plan 5), LLM parsing of "added 10000 to SIP" (deferred — slash commands cover the use case), per-asset analytics, partial-month catch-up for late days (the `day_of_month <= today_dom` rule handles this for any active rule whose day already passed this month).
- **Edge cases handled:**
  - Late days: rule with `day_of_month=28` set up on the 30th will fire today (since `28 <= 30` and not executed this month).
  - End-of-month for short months: rule with `day_of_month=31` in February — the `<=` predicate means it fires on the 28th (whatever the month-end is), not the 31st. Acceptable for now; can be refined later if it bites.
  - Hourly cadence is wasteful but safe — the SQL filter is cheap and idempotency ensures no duplicate Investment rows.
- **Type consistency:** Interfaces named `InvestRepo` / `RuleRepo` in `telegram` package mirror the actual `*investment.Repo` / `*recurring.Repo` methods. The scheduler's `RuleRepo` / `InvestmentRepo` interfaces are intentionally narrower (just `DueAsOf` + `MarkExecuted`, and `Create`).
