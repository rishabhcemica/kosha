# Kosha — Plan 6: Analysis + Forecasting

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Surface structured insights from the data we've been collecting — spending breakdown, monthly cash flow, net worth, and statistical forecasts with explicit uncertainty bands and data-sufficiency warnings.

**Architecture:** A single new package `internal/analytics` builds aggregations directly via SQL against the `transactions` table and reuses `asset.PortfolioBreakdown` for net worth. Forecasts are computed in Go from historical aggregates (no SQL math). All output is range-based: a forecast returns `Low`, `Mid`, `High` rupee values plus a `Confidence` string and an optional `Warning` when there is too little history. Telegram slash commands surface everything; the LLM-driven Q&A route is deferred to Plan 7.

**Tech Stack:** existing pgx + math stdlib (no new external deps).

---

## File Structure

```
internal/
├── analytics/analytics.go       # spending, cashflow, net worth aggregations
├── analytics/analytics_test.go  # testcontainers integration tests
├── analytics/forecast.go        # statistical forecast helpers + ForecastResult
├── analytics/forecast_test.go   # unit tests with synthetic series
├── telegram/handlers_analyze.go # /analyze, /cashflow, /networth
├── telegram/handlers_forecast.go # /forecast spending|cashflow|invest
├── telegram/handlers.go         # extend with switch cases + setter
├── telegram/handlers_test.go    # extend
cmd/kosha/main.go                # wire analytics
```

Boundary rules:
- `analytics` depends only on `pgxpool` + (for net worth) `asset.Repo`. It exposes the `*Analytics` type with methods.
- `telegram` depends on `analytics` through a narrow interface.
- No new schema — all aggregation is over existing tables.

---

## Task 1: Analytics aggregations

**Files:**
- Create: `internal/analytics/analytics.go`
- Test: `internal/analytics/analytics_test.go`

### Functions

- `SpendingByCategory(ctx, monthStart) (map[string]float64, error)` — for a single calendar month, rupees spent (direction=debit) per category.
- `CashFlow(ctx, monthsBack int) ([]MonthCashFlow, error)` — last N months including current, ordered oldest→newest. Each row: month start (UTC), total credits, total debits in rupees.
- `MonthlySpendSeries(ctx, monthsBack int) ([]float64, error)` — used by forecasters; rupees spent per month, oldest→newest, length = `monthsBack`.
- `NetWorth(ctx) (float64, error)` — sums every active asset's value (calls into `asset.PortfolioBreakdown`).

### Steps

- [ ] **Step 1: Write the failing test**

`internal/analytics/analytics_test.go`:
```go
package analytics

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/asset"
	"github.com/rishabh/kosha/internal/db"
	"github.com/rishabh/kosha/internal/transaction"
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

func mustInsertTx(t *testing.T, repo *transaction.Repo, amount int64, dir transaction.Direction, cat string, at time.Time) {
	t.Helper()
	_, err := repo.Create(context.Background(), transaction.Transaction{
		Amount: amount, Direction: dir, Category: cat,
		OccurredAt: at, Source: transaction.SourceTelegram,
	})
	if err != nil {
		t.Fatalf("insert tx: %v", err)
	}
}

func TestSpendingByCategory(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	txRepo := transaction.NewRepo(pool)
	a := New(pool, asset.NewRepo(pool))

	may := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	apr := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)

	mustInsertTx(t, txRepo, 50000, transaction.Debit, "food", may)
	mustInsertTx(t, txRepo, 20000, transaction.Debit, "food", may)
	mustInsertTx(t, txRepo, 100000, transaction.Debit, "shopping", may)
	mustInsertTx(t, txRepo, 99999, transaction.Credit, "income", may) // ignored by spending
	mustInsertTx(t, txRepo, 30000, transaction.Debit, "food", apr)    // wrong month

	may1 := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	got, err := a.SpendingByCategory(ctx, may1)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got["food"] != 700 {
		t.Errorf("food = %v, want 700 (₹500+₹200)", got["food"])
	}
	if got["shopping"] != 1000 {
		t.Errorf("shopping = %v, want 1000", got["shopping"])
	}
	if _, has := got["income"]; has {
		t.Errorf("income should not appear in spending")
	}
}

func TestCashFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	txRepo := transaction.NewRepo(pool)
	a := New(pool, asset.NewRepo(pool))

	may := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	apr := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)

	mustInsertTx(t, txRepo, 5000000, transaction.Credit, "income", apr)
	mustInsertTx(t, txRepo, 3000000, transaction.Debit, "rent", apr)
	mustInsertTx(t, txRepo, 5000000, transaction.Credit, "income", may)
	mustInsertTx(t, txRepo, 100000, transaction.Debit, "food", may)

	asOf := time.Date(2026, 5, 17, 0, 0, 0, 0, time.UTC)
	rows, err := a.CashFlow(ctx, 2, asOf)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("len = %d, want 2", len(rows))
	}
	if rows[0].Month.Month() != time.April || rows[1].Month.Month() != time.May {
		t.Errorf("month order wrong: %v %v", rows[0].Month, rows[1].Month)
	}
	if rows[0].CreditsRupees != 50000 || rows[0].DebitsRupees != 30000 {
		t.Errorf("april: %+v", rows[0])
	}
	if rows[1].CreditsRupees != 50000 || rows[1].DebitsRupees != 1000 {
		t.Errorf("may: %+v", rows[1])
	}
}

func TestMonthlySpendSeries(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	txRepo := transaction.NewRepo(pool)
	a := New(pool, asset.NewRepo(pool))

	// Three months of spending
	mustInsertTx(t, txRepo, 1000000, transaction.Debit, "food",
		time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC))
	mustInsertTx(t, txRepo, 2000000, transaction.Debit, "food",
		time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC))
	mustInsertTx(t, txRepo, 1500000, transaction.Debit, "food",
		time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC))

	asOf := time.Date(2026, 5, 17, 0, 0, 0, 0, time.UTC)
	series, err := a.MonthlySpendSeries(ctx, 3, asOf)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(series) != 3 {
		t.Fatalf("len = %d, want 3", len(series))
	}
	if series[0] != 10000 || series[1] != 20000 || series[2] != 15000 {
		t.Errorf("series = %v, want [10000 20000 15000]", series)
	}
}

func TestNetWorth_NoAssets(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	a := New(pool, asset.NewRepo(pool))
	v, err := a.NetWorth(ctx)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if v != 0 {
		t.Errorf("net worth = %v, want 0", v)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
cd /Users/rishabh/projects/pfin
go test ./internal/analytics/...
```

- [ ] **Step 3: Implement `analytics.go`**

```go
package analytics

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/asset"
)

type Analytics struct {
	pool   *pgxpool.Pool
	assets *asset.Repo
}

func New(pool *pgxpool.Pool, assets *asset.Repo) *Analytics {
	return &Analytics{pool: pool, assets: assets}
}

type MonthCashFlow struct {
	Month         time.Time // first instant of the month (UTC)
	CreditsRupees float64
	DebitsRupees  float64
}

func (m MonthCashFlow) NetRupees() float64 { return m.CreditsRupees - m.DebitsRupees }

// SpendingByCategory returns rupees spent (direction=debit) in the calendar month
// containing monthStart, grouped by category. monthStart is normalized to first-of-month UTC.
func (a *Analytics) SpendingByCategory(ctx context.Context, monthStart time.Time) (map[string]float64, error) {
	start := startOfMonth(monthStart)
	end := start.AddDate(0, 1, 0)
	const q = `
		SELECT category, COALESCE(SUM(amount_paise), 0)
		FROM transactions
		WHERE direction = 'debit' AND occurred_at >= $1 AND occurred_at < $2
		GROUP BY category`
	rows, err := a.pool.Query(ctx, q, start, end)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var cat string
		var paise int64
		if err := rows.Scan(&cat, &paise); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out[cat] = float64(paise) / 100.0
	}
	return out, rows.Err()
}

// CashFlow returns the last `monthsBack` months ending with the month containing `asOf`,
// ordered oldest → newest.
func (a *Analytics) CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]MonthCashFlow, error) {
	if monthsBack <= 0 {
		return nil, fmt.Errorf("monthsBack must be positive")
	}
	end := startOfMonth(asOf).AddDate(0, 1, 0)
	start := startOfMonth(asOf).AddDate(0, -(monthsBack - 1), 0)
	const q = `
		SELECT date_trunc('month', occurred_at AT TIME ZONE 'UTC') AS m,
		       COALESCE(SUM(CASE WHEN direction = 'credit' THEN amount_paise ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN direction = 'debit'  THEN amount_paise ELSE 0 END), 0)
		FROM transactions
		WHERE occurred_at >= $1 AND occurred_at < $2
		GROUP BY m
		ORDER BY m`
	rows, err := a.pool.Query(ctx, q, start, end)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	byMonth := map[time.Time]MonthCashFlow{}
	for rows.Next() {
		var m time.Time
		var credits, debits int64
		if err := rows.Scan(&m, &credits, &debits); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		m = m.UTC()
		byMonth[m] = MonthCashFlow{
			Month:         m,
			CreditsRupees: float64(credits) / 100.0,
			DebitsRupees:  float64(debits) / 100.0,
		}
	}

	out := make([]MonthCashFlow, monthsBack)
	for i := 0; i < monthsBack; i++ {
		monthAt := start.AddDate(0, i, 0).UTC()
		if cf, ok := byMonth[monthAt]; ok {
			out[i] = cf
		} else {
			out[i] = MonthCashFlow{Month: monthAt}
		}
	}
	return out, nil
}

// MonthlySpendSeries returns debit-only totals (rupees) per month for the last N months ending
// with the month containing asOf. Length is always monthsBack.
func (a *Analytics) MonthlySpendSeries(ctx context.Context, monthsBack int, asOf time.Time) ([]float64, error) {
	flows, err := a.CashFlow(ctx, monthsBack, asOf)
	if err != nil {
		return nil, err
	}
	out := make([]float64, len(flows))
	for i, f := range flows {
		out[i] = f.DebitsRupees
	}
	return out, nil
}

func (a *Analytics) NetWorth(ctx context.Context) (float64, error) {
	bd, err := a.assets.PortfolioBreakdown(ctx)
	if err != nil {
		return 0, fmt.Errorf("portfolio: %w", err)
	}
	var total float64
	for _, v := range bd {
		total += v
	}
	return total, nil
}

func startOfMonth(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/analytics/... -v -timeout 180s
```

- [ ] **Step 5: Full suite + build**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 6: Commit**

```bash
git add internal/analytics
git commit -m "feat(analytics): spending, cashflow, net worth, monthly spend series"
```

---

## Task 2: Forecast helpers

**Files:**
- Create: `internal/analytics/forecast.go`
- Test: `internal/analytics/forecast_test.go`

We use a simple range forecast: take the last N months of values, compute mean and population standard deviation, and produce a 50% and 90% band assuming roughly normal residuals. With fewer than 3 data points, return a warning and a wide flat band (mean ± min(value, mean)).

### Output type

```go
type ForecastResult struct {
	Mid     float64 // mean / point estimate (rupees)
	Low50   float64 // 50% band lower
	High50  float64 // 50% band upper
	Low90   float64 // 90% band lower
	High90  float64 // 90% band upper
	Samples int     // number of data points used
	Warning string  // non-empty when sample size is low
}
```

### Steps

- [ ] **Step 1: Write the failing test**

`internal/analytics/forecast_test.go`:
```go
package analytics

import (
	"math"
	"strings"
	"testing"
)

func almostEqual(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestForecast_ConstantSeries(t *testing.T) {
	r := Forecast([]float64{1000, 1000, 1000, 1000})
	if !almostEqual(r.Mid, 1000) {
		t.Errorf("mid = %v", r.Mid)
	}
	if !almostEqual(r.Low50, 1000) || !almostEqual(r.High90, 1000) {
		t.Errorf("zero-variance bands should equal mean, got %+v", r)
	}
	if r.Warning != "" {
		t.Errorf("constant 4-sample series should not warn: %q", r.Warning)
	}
}

func TestForecast_VariableSeries(t *testing.T) {
	r := Forecast([]float64{800, 1000, 1200, 1100, 900})
	if r.Mid < 990 || r.Mid > 1010 {
		t.Errorf("mid ≈ 1000, got %v", r.Mid)
	}
	if r.Low50 >= r.Mid || r.High50 <= r.Mid {
		t.Errorf("50%% band wrong: %+v", r)
	}
	if r.Low90 >= r.Low50 || r.High90 <= r.High50 {
		t.Errorf("90%% band must be wider than 50%%: %+v", r)
	}
	if r.Warning != "" {
		t.Errorf("5 samples should not warn: %q", r.Warning)
	}
}

func TestForecast_FewSamplesWarns(t *testing.T) {
	r := Forecast([]float64{1000, 1200})
	if r.Samples != 2 {
		t.Errorf("samples = %d", r.Samples)
	}
	if !strings.Contains(strings.ToLower(r.Warning), "limited history") {
		t.Errorf("warning missing or wrong: %q", r.Warning)
	}
}

func TestForecast_EmptyWarns(t *testing.T) {
	r := Forecast(nil)
	if r.Mid != 0 || r.Warning == "" {
		t.Errorf("expected zero forecast with warning, got %+v", r)
	}
}

func TestProjectInvestmentGrowth(t *testing.T) {
	v := ProjectInvestmentGrowth(1_00_000, 0.12, 5)
	want := 1_00_000 * math.Pow(1.12, 5)
	if !almostEqual(v, want) {
		t.Errorf("growth = %v, want %v", v, want)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/analytics/...
```

- [ ] **Step 3: Implement `forecast.go`**

```go
package analytics

import (
	"math"
)

type ForecastResult struct {
	Mid     float64
	Low50   float64
	High50  float64
	Low90   float64
	High90  float64
	Samples int
	Warning string
}

// Forecast returns a point + range estimate for the next period given a series of past values.
// Bands assume a normal-ish distribution; with <3 samples we widen them and emit a warning.
func Forecast(series []float64) ForecastResult {
	n := len(series)
	if n == 0 {
		return ForecastResult{Warning: "no history available to forecast — start logging transactions"}
	}
	var sum float64
	for _, v := range series {
		sum += v
	}
	mean := sum / float64(n)

	var variance float64
	for _, v := range series {
		d := v - mean
		variance += d * d
	}
	stddev := math.Sqrt(variance / float64(n))

	r := ForecastResult{
		Mid:     mean,
		Samples: n,
	}
	// 50% band ≈ mean ± 0.6745σ; 90% band ≈ mean ± 1.6449σ.
	r.Low50 = math.Max(0, mean-0.6745*stddev)
	r.High50 = mean + 0.6745*stddev
	r.Low90 = math.Max(0, mean-1.6449*stddev)
	r.High90 = mean + 1.6449*stddev

	if n < 3 {
		r.Warning = "limited history (< 3 months) — treat this as a rough guess"
		// widen bands when we don't trust them
		spread := math.Max(stddev, mean*0.25)
		r.Low50 = math.Max(0, mean-0.6745*spread)
		r.High50 = mean + 0.6745*spread
		r.Low90 = math.Max(0, mean-1.6449*spread)
		r.High90 = mean + 1.6449*spread
	}
	return r
}

// ProjectInvestmentGrowth returns the future value of a current investment at a constant
// annual rate (e.g. 0.12 for 12% CAGR) over years.
func ProjectInvestmentGrowth(currentValue, annualRate float64, years int) float64 {
	if years <= 0 {
		return currentValue
	}
	return currentValue * math.Pow(1+annualRate, float64(years))
}
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/analytics/... -v
```

- [ ] **Step 5: Commit**

```bash
git add internal/analytics
git commit -m "feat(analytics): range forecast with data-sufficiency warning + investment growth"
```

---

## Task 3: Telegram /analyze, /cashflow, /networth

**Files:**
- Create: `internal/telegram/handlers_analyze.go`
- Modify: `internal/telegram/handlers.go` (interface + switch cases + help)
- Modify: `internal/telegram/handlers_test.go` (fake + tests)

### Commands

- `/analyze [n]` — spending breakdown for the month that is `n` calendar months ago (default 0 = current). E.g. `/analyze 1` shows last month.
- `/cashflow [n]` — last `n` months cash flow (default 6).
- `/networth` — total live portfolio value.

### Steps

- [ ] **Step 1: Extend `handlers.go`**

Add import:
```go
	"github.com/rishabh/kosha/internal/analytics"
```

Add interface:
```go
type Analytics interface {
	SpendingByCategory(ctx context.Context, monthStart time.Time) (map[string]float64, error)
	CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]analytics.MonthCashFlow, error)
	MonthlySpendSeries(ctx context.Context, monthsBack int, asOf time.Time) ([]float64, error)
	NetWorth(ctx context.Context) (float64, error)
}
```

Add field on `Handler`:
```go
	analytics Analytics
```

And setter:
```go
func (h *Handler) SetAnalytics(a Analytics) { h.analytics = a }
```

In `HandleCommand` switch:
```go
	case "/analyze":
		return h.handleAnalyze(ctx, args)
	case "/cashflow":
		return h.handleCashFlow(ctx, args)
	case "/networth":
		return h.handleNetWorth(ctx)
	case "/forecast":
		return h.handleForecast(ctx, args)
```

Update `helpText` to include:
```
/analyze [n] — spending breakdown (n months ago, default 0)
/cashflow [n] — last n months cash flow (default 6)
/networth — total portfolio value
/forecast spending|cashflow|invest [years] — range forecast
```

- [ ] **Step 2: Create `handlers_analyze.go`**

```go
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
```

- [ ] **Step 3: Append fakes + tests to `handlers_test.go`**

```go
type fakeAnalytics struct {
	spending  map[string]float64
	cashflow  []analytics.MonthCashFlow
	series    []float64
	netWorth  float64
	calls     int
}

func (f *fakeAnalytics) SpendingByCategory(ctx context.Context, monthStart time.Time) (map[string]float64, error) {
	f.calls++
	return f.spending, nil
}
func (f *fakeAnalytics) CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]analytics.MonthCashFlow, error) {
	return f.cashflow, nil
}
func (f *fakeAnalytics) MonthlySpendSeries(ctx context.Context, monthsBack int, asOf time.Time) ([]float64, error) {
	return f.series, nil
}
func (f *fakeAnalytics) NetWorth(ctx context.Context) (float64, error) {
	return f.netWorth, nil
}

func TestHandleAnalyze(t *testing.T) {
	fa := &fakeAnalytics{spending: map[string]float64{"food": 500, "shopping": 1200}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/analyze", "")
	if !strings.Contains(reply, "food") || !strings.Contains(reply, "₹1200") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.Contains(reply, "Total: ₹1700") {
		t.Errorf("total missing: %q", reply)
	}
}

func TestHandleAnalyze_PastMonth(t *testing.T) {
	fa := &fakeAnalytics{spending: map[string]float64{"food": 100}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	if _, err := h.HandleCommand(context.Background(), "/analyze", "2"); err != nil {
		t.Fatalf("err: %v", err)
	}
	if fa.calls != 1 {
		t.Errorf("calls = %d", fa.calls)
	}
}

func TestHandleCashFlow(t *testing.T) {
	fa := &fakeAnalytics{cashflow: []analytics.MonthCashFlow{
		{Month: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), CreditsRupees: 50000, DebitsRupees: 30000},
		{Month: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), CreditsRupees: 50000, DebitsRupees: 10000},
	}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/cashflow", "2")
	if !strings.Contains(reply, "Apr 2026") || !strings.Contains(reply, "May 2026") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.Contains(reply, "net ₹40000") {
		t.Errorf("missing net: %q", reply)
	}
}

func TestHandleNetWorth(t *testing.T) {
	fa := &fakeAnalytics{netWorth: 1234567}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/networth", "")
	if !strings.Contains(reply, "₹1234567") {
		t.Errorf("reply = %q", reply)
	}
}
```

Add to imports at the top of `handlers_test.go`:
```go
	"github.com/rishabh/kosha/internal/analytics"
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/telegram/... -v
```

- [ ] **Step 5: Commit**

```bash
git add internal/telegram
git commit -m "feat(telegram): /analyze, /cashflow, /networth commands"
```

---

## Task 4: Telegram /forecast

**Files:**
- Create: `internal/telegram/handlers_forecast.go`
- Extend: `internal/telegram/handlers_test.go`

### Subcommands

- `/forecast spending` — next month projected spend
- `/forecast cashflow` — uses last 6 months credits/debits to predict next month net
- `/forecast invest [years]` — assumes 12% CAGR on current net worth (assets only)

### Steps

- [ ] **Step 1: Create `handlers_forecast.go`**

```go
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
```

- [ ] **Step 2: Append tests to `handlers_test.go`**

```go
func TestHandleForecast_Spending(t *testing.T) {
	fa := &fakeAnalytics{series: []float64{1000, 1100, 900, 1200, 1000, 1100}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/forecast", "spending")
	if !strings.Contains(reply, "Next month spending") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.Contains(reply, "50%") || !strings.Contains(reply, "90%") {
		t.Errorf("missing bands: %q", reply)
	}
}

func TestHandleForecast_Invest(t *testing.T) {
	fa := &fakeAnalytics{netWorth: 1_00_000}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/forecast", "invest 5")
	if !strings.Contains(reply, "5 years") {
		t.Errorf("reply = %q", reply)
	}
}

func TestHandleForecast_Unknown(t *testing.T) {
	fa := &fakeAnalytics{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/forecast", "weather")
	if !strings.Contains(strings.ToLower(reply), "usage") {
		t.Errorf("reply = %q", reply)
	}
}
```

- [ ] **Step 3: Run, confirm pass**

```bash
go test ./internal/telegram/... -v
```

- [ ] **Step 4: Full suite + build**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 5: Commit**

```bash
git add internal/telegram
git commit -m "feat(telegram): /forecast spending|cashflow|invest"
```

---

## Task 5: Wire analytics in `main.go`

**Files:**
- Modify: `cmd/kosha/main.go`

- [ ] **Step 1: Patch**

Add import:
```go
	"github.com/rishabh/kosha/internal/analytics"
```

After `assetRepo := asset.NewRepo(pool)`, add:
```go
	analyticsSvc := analytics.New(pool, assetRepo)
```

After `handler.SetAssetRepo(assetRepo)`, add:
```go
	handler.SetAnalytics(analyticsSvc)
```

- [ ] **Step 2: Build + test**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 3: Commit**

```bash
git add cmd/kosha
git commit -m "feat(main): wire analytics service into bot handler"
```

---

## Task 6: Final review + tag

- [ ] **Step 1: gofmt + vet + docker build**

```bash
gofmt -s -w .
go vet ./...
docker build -t kosha:dev .
```

- [ ] **Step 2: Tag**

```bash
git tag -a v0.6.0-analytics -m "Plan 6 complete: analysis + forecasting"
```

---

## Self-Review Notes

- **Spec coverage:** Spending pattern analysis ✅, cash flow ✅, net worth ✅, three forecast types (spending, cashflow, investment growth) ✅, data-sufficiency warning when < 3 samples ✅, range output (50%/90%) ✅.
- **Out of scope:** LLM-driven natural-language Q&A (Plan 7), prescriptive suggestions (Plan 7), per-category forecasting (single aggregate is enough for v1), liabilities/loans in net worth (no liabilities modelled yet — net worth = assets total).
- **Statistical caveats:** The 50/90 bands assume roughly-normal residuals, which is wrong for spending data (often heavy-tailed). For a personal-finance tool with single-digit months of history, the bands are a directional indicator, not a probability. The warning emphasizes this when n < 3; users with more history should interpret the bands generously.
- **Time zone:** Aggregations bucket by UTC month (`date_trunc('month', occurred_at AT TIME ZONE 'UTC')`). The user is in Asia/Kolkata; this is close enough for monthly buckets and avoids per-tz query complexity. Can be revisited if it bites.
- **Type consistency:** `telegram.Analytics` interface matches `*analytics.Analytics` methods exactly.
