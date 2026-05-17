# Kosha — Plan 5: Live Portfolio Valuation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Model the user's actual *holdings* as `Asset` records (separate from `Investment` history), automatically refresh mutual-fund NAVs daily from `mfapi.in`, accept manual valuations for everything else (stocks, FDs, crypto, gold, property), and expose total portfolio value via Telegram.

**Architecture:** A new `internal/asset` package holds the domain + repo. A new `internal/pricer` package fetches prices and updates `last_price_paise` / `last_priced_at` on each Asset. The portfolio aggregator (`asset.Repo.PortfolioBreakdown`) groups assets by kind and computes total value. A second background goroutine in `main.go` (alongside the recurring scheduler) calls the pricer once on startup and then daily.

**Tech Stack:** stdlib `net/http` for the mfapi client · pgx-backed repo · no new external deps.

**Scoping note:** *Automatic* pricing in this plan is **mutual-funds-only** (via mfapi.in, free + public, no API key). Stocks, FDs, crypto, gold, and property use **manual valuations** — the user calls `/asset-set-value <id> <amount>` to update them. Automatic stock pricing can be added later without changing the Asset schema.

---

## File Structure

```
internal/
├── db/migrations/0004_assets.sql         # assets table
├── asset/asset.go                        # domain type + validation
├── asset/asset_test.go
├── asset/repo.go                         # pgx repo with valuation queries
├── asset/repo_test.go                    # testcontainers
├── pricer/mfapi.go                       # mfapi.in HTTP client
├── pricer/mfapi_test.go                  # httptest mock
├── pricer/pricer.go                      # PricerService.RunOnce + Loop
├── pricer/pricer_test.go                 # fake asset repo + fake mf client
├── telegram/handlers_asset.go            # /asset-* commands
├── telegram/handlers_portfolio.go        # /portfolio command
├── telegram/handlers.go                  # extend with new switch cases + setter
├── telegram/handlers_test.go             # extend
cmd/kosha/main.go                         # wire asset repo + pricer + handlers
```

Boundary rules:
- `asset` knows about no other Kosha package (only `pgxpool`).
- `pricer` depends on `asset` (it updates asset rows) — never the reverse.
- `telegram` depends on both via narrow interfaces.

---

## Task 1: Schema migration — assets

**Files:**
- Create: `internal/db/migrations/0004_assets.sql`

- [ ] **Step 1: Create the migration**

```sql
CREATE TABLE IF NOT EXISTS assets (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('mutual_fund', 'stock', 'fd', 'crypto', 'gold', 'property', 'other')),
    name TEXT NOT NULL,
    external_id TEXT NOT NULL DEFAULT '',
    quantity DOUBLE PRECISION NOT NULL DEFAULT 0,
    manual_value_paise BIGINT,
    last_price_paise BIGINT,
    last_priced_at TIMESTAMPTZ,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS assets_kind_active_idx ON assets (kind, active);
CREATE INDEX IF NOT EXISTS assets_external_id_idx ON assets (external_id) WHERE external_id <> '';
```

`external_id` is the scheme code for mutual funds (e.g. mfapi.in's numeric ID), the ticker for stocks (`INFY.NS`), etc. Empty string means "no upstream identifier" (typical for property/gold).

`manual_value_paise` is the **total** value of the asset entered manually (e.g. property ₹50,00,000 = 5_000_000_00 paise). When set, it overrides any computed price × quantity.

`last_price_paise` is the unit price in paise (NAV in paise per unit). Multiply by `quantity` to get the live value.

- [ ] **Step 2: Build to confirm embed picks it up**

```bash
cd /Users/rishabh/projects/pfin
go build ./...
```

- [ ] **Step 3: Commit**

```bash
git add internal/db/migrations
git commit -m "feat(db): migration adding assets table for portfolio holdings"
```

---

## Task 2: Asset domain type

**Files:**
- Create: `internal/asset/asset.go`
- Test: `internal/asset/asset_test.go`

- [ ] **Step 1: Write the failing test**

```go
package asset

import (
	"testing"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		a       Asset
		wantErr bool
	}{
		{"valid mutual fund", Asset{Kind: MutualFund, Name: "Axis Bluechip", ExternalID: "120503", Quantity: 12.34}, false},
		{"valid stock", Asset{Kind: Stock, Name: "INFY", ExternalID: "INFY.NS", Quantity: 100}, false},
		{"valid property with manual value", Asset{Kind: Property, Name: "Bangalore flat", Quantity: 1, ManualValuePaise: ptrI64(500000000)}, false},
		{"empty name", Asset{Kind: Stock, Name: "", Quantity: 1}, true},
		{"bad kind", Asset{Kind: "moonbeams", Name: "x", Quantity: 1}, true},
		{"negative quantity", Asset{Kind: Stock, Name: "x", Quantity: -1}, true},
		{"zero quantity allowed (deferred)", Asset{Kind: Property, Name: "Land", Quantity: 0, ManualValuePaise: ptrI64(100000)}, false},
	}
	for _, tc := range cases {
		err := tc.a.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestValueRupees_PriceTimesQuantity(t *testing.T) {
	a := Asset{
		Kind:           MutualFund,
		Quantity:       10,
		LastPricePaise: ptrI64(50000), // ₹500 per unit
	}
	got := a.ValueRupees()
	want := 5000.0
	if got != want {
		t.Errorf("ValueRupees = %v, want %v", got, want)
	}
}

func TestValueRupees_ManualOverridesPrice(t *testing.T) {
	a := Asset{
		Kind:             Property,
		Quantity:         1,
		ManualValuePaise: ptrI64(50000000), // ₹5,00,000
		LastPricePaise:   ptrI64(1),        // would be ignored
	}
	got := a.ValueRupees()
	want := 500000.0
	if got != want {
		t.Errorf("ValueRupees = %v, want %v", got, want)
	}
}

func TestValueRupees_NoPriceNoManual(t *testing.T) {
	a := Asset{Kind: Stock, Quantity: 100}
	if got := a.ValueRupees(); got != 0 {
		t.Errorf("ValueRupees with no price = %v, want 0", got)
	}
}

func ptrI64(v int64) *int64 { return &v }
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/asset/...
```

- [ ] **Step 3: Implement `asset.go`**

```go
package asset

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

type Asset struct {
	ID               int64
	Kind             Kind
	Name             string
	ExternalID       string
	Quantity         float64
	ManualValuePaise *int64 // when set, takes precedence over LastPrice × Quantity
	LastPricePaise   *int64
	LastPricedAt     time.Time
	Active           bool
}

func (a Asset) Validate() error {
	if !ValidKind(string(a.Kind)) {
		return fmt.Errorf("invalid kind %q", a.Kind)
	}
	if strings.TrimSpace(a.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if a.Quantity < 0 {
		return fmt.Errorf("quantity cannot be negative, got %f", a.Quantity)
	}
	return nil
}

// ValueRupees returns the current total value of the asset, in rupees.
// Order of precedence: ManualValuePaise → LastPricePaise * Quantity → 0.
func (a Asset) ValueRupees() float64 {
	if a.ManualValuePaise != nil {
		return float64(*a.ManualValuePaise) / 100.0
	}
	if a.LastPricePaise != nil {
		return float64(*a.LastPricePaise) * a.Quantity / 100.0
	}
	return 0
}
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/asset/... -v
```

- [ ] **Step 5: Commit**

```bash
git add internal/asset
git commit -m "feat(asset): domain type with manual-value override and ValueRupees"
```

---

## Task 3: Asset repo

**Files:**
- Create: `internal/asset/repo.go`
- Test: `internal/asset/repo_test.go`

The repo exposes: `Create`, `ListActive`, `Get`, `Deactivate`, `SetManualValue`, `UpdatePrice`, `ListPricable` (active assets with a non-empty external_id, ordered for the pricer), and `PortfolioBreakdown` (kind → total rupees).

- [ ] **Step 1: Write the integration test**

```go
package asset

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

func TestRepo_CRUDAndPortfolio(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	// Mutual fund — priceable
	mfID, err := repo.Create(ctx, Asset{Kind: MutualFund, Name: "Axis", ExternalID: "120503", Quantity: 12.34})
	if err != nil {
		t.Fatalf("create mf: %v", err)
	}
	// Property — manual value
	propID, err := repo.Create(ctx, Asset{Kind: Property, Name: "Land", Quantity: 1, ManualValuePaise: ptrI64(500000000)})
	if err != nil {
		t.Fatalf("create prop: %v", err)
	}
	// Stock — no price yet
	if _, err := repo.Create(ctx, Asset{Kind: Stock, Name: "INFY", ExternalID: "INFY.NS", Quantity: 100}); err != nil {
		t.Fatalf("create stock: %v", err)
	}

	// Price the MF
	if err := repo.UpdatePrice(ctx, mfID, 50000, time.Now().UTC()); err != nil {
		t.Fatalf("update price: %v", err)
	}

	got, err := repo.Get(ctx, mfID)
	if err != nil {
		t.Fatalf("get mf: %v", err)
	}
	if got.LastPricePaise == nil || *got.LastPricePaise != 50000 {
		t.Errorf("price = %v, want 50000", got.LastPricePaise)
	}

	// Listing
	all, err := repo.ListActive(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("active = %d, want 3", len(all))
	}

	// Priceable
	pri, err := repo.ListPricable(ctx)
	if err != nil {
		t.Fatalf("pricable: %v", err)
	}
	if len(pri) != 2 {
		t.Errorf("pricable = %d, want 2 (mf + stock)", len(pri))
	}

	// Deactivate property
	if err := repo.Deactivate(ctx, propID); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	after, _ := repo.ListActive(ctx)
	if len(after) != 2 {
		t.Errorf("active after deactivate = %d, want 2", len(after))
	}

	// Portfolio breakdown (after deactivating property, only mf is valued — stock has no price)
	pb, err := repo.PortfolioBreakdown(ctx)
	if err != nil {
		t.Fatalf("portfolio: %v", err)
	}
	mfVal := pb["mutual_fund"]
	want := 12.34 * 500.0 // quantity × ₹500
	if mfVal < want-0.01 || mfVal > want+0.01 {
		t.Errorf("mf portfolio value = %v, want ≈%v", mfVal, want)
	}
}

func TestRepo_SetManualValue(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	id, _ := repo.Create(ctx, Asset{Kind: Property, Name: "Land", Quantity: 1, ManualValuePaise: ptrI64(100)})
	if err := repo.SetManualValue(ctx, id, 50000000); err != nil {
		t.Fatalf("set value: %v", err)
	}
	got, _ := repo.Get(ctx, id)
	if got.ManualValuePaise == nil || *got.ManualValuePaise != 50000000 {
		t.Errorf("manual value = %v, want 50000000", got.ManualValuePaise)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/asset/... -timeout 180s
```

- [ ] **Step 3: Implement `repo.go`**

```go
package asset

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) Create(ctx context.Context, a Asset) (int64, error) {
	a.Kind = NormalizeKind(string(a.Kind))
	if err := a.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	var manual sql.NullInt64
	if a.ManualValuePaise != nil {
		manual = sql.NullInt64{Int64: *a.ManualValuePaise, Valid: true}
	}
	const q = `
		INSERT INTO assets (kind, name, external_id, quantity, manual_value_paise, active)
		VALUES ($1, $2, $3, $4, $5, TRUE)
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		string(a.Kind), a.Name, a.ExternalID, a.Quantity, manual,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	return id, nil
}

func (r *Repo) Get(ctx context.Context, id int64) (Asset, error) {
	const q = `
		SELECT id, kind, name, external_id, quantity, manual_value_paise, last_price_paise, last_priced_at, active
		FROM assets WHERE id = $1`
	row := r.pool.QueryRow(ctx, q, id)
	a, err := scanAsset(row)
	if err != nil {
		return Asset{}, fmt.Errorf("get: %w", err)
	}
	return a, nil
}

func (r *Repo) ListActive(ctx context.Context) ([]Asset, error) {
	const q = `
		SELECT id, kind, name, external_id, quantity, manual_value_paise, last_price_paise, last_priced_at, active
		FROM assets
		WHERE active = TRUE
		ORDER BY kind, id`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	var out []Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListPricable returns active assets that have an external_id (so the pricer can refresh them).
// Used by the pricing service.
func (r *Repo) ListPricable(ctx context.Context) ([]Asset, error) {
	const q = `
		SELECT id, kind, name, external_id, quantity, manual_value_paise, last_price_paise, last_priced_at, active
		FROM assets
		WHERE active = TRUE AND external_id <> ''
		ORDER BY kind, id`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	var out []Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Repo) Deactivate(ctx context.Context, id int64) error {
	_, err := r.pool.Exec(ctx, `UPDATE assets SET active = FALSE WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

func (r *Repo) SetManualValue(ctx context.Context, id int64, paise int64) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE assets SET manual_value_paise = $2 WHERE id = $1`, id, paise)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

func (r *Repo) UpdatePrice(ctx context.Context, id int64, pricePaise int64, asOf time.Time) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE assets SET last_price_paise = $2, last_priced_at = $3 WHERE id = $1`,
		id, pricePaise, asOf)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

// PortfolioBreakdown returns total rupee value of active assets grouped by kind.
// Assets with neither manual_value nor last_price contribute zero.
func (r *Repo) PortfolioBreakdown(ctx context.Context) (map[string]float64, error) {
	const q = `
		SELECT kind,
			SUM(
				COALESCE(
					manual_value_paise,
					COALESCE(last_price_paise, 0) * quantity::BIGINT
				)
			) AS total_paise
		FROM assets
		WHERE active = TRUE
		GROUP BY kind`
	// Note: casting quantity to BIGINT loses fractional units. For mutual funds this matters,
	// so we compute the per-row value in Go instead and aggregate there.
	_ = q

	const sel = `
		SELECT kind, quantity, manual_value_paise, last_price_paise
		FROM assets
		WHERE active = TRUE`
	rows, err := r.pool.Query(ctx, sel)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var kind string
		var quantity float64
		var manual, price sql.NullInt64
		if err := rows.Scan(&kind, &quantity, &manual, &price); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		var rupees float64
		switch {
		case manual.Valid:
			rupees = float64(manual.Int64) / 100.0
		case price.Valid:
			rupees = float64(price.Int64) * quantity / 100.0
		}
		out[kind] += rupees
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanAsset(row scanner) (Asset, error) {
	var a Asset
	var kind string
	var manual, price sql.NullInt64
	var pricedAt sql.NullTime
	err := row.Scan(&a.ID, &kind, &a.Name, &a.ExternalID, &a.Quantity, &manual, &price, &pricedAt, &a.Active)
	if err != nil {
		if err == pgx.ErrNoRows {
			return Asset{}, err
		}
		return Asset{}, err
	}
	a.Kind = Kind(kind)
	if manual.Valid {
		v := manual.Int64
		a.ManualValuePaise = &v
	}
	if price.Valid {
		v := price.Int64
		a.LastPricePaise = &v
	}
	if pricedAt.Valid {
		a.LastPricedAt = pricedAt.Time
	}
	return a, nil
}
```

The dead `q` variable is intentional documentation — Go will complain. **Remove it before committing**; the comment explains why we aggregate in Go. Final code should have only the `sel` constant.

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/asset/... -v -timeout 180s
```

- [ ] **Step 5: Full suite + build**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 6: Commit**

```bash
git add internal/asset
git commit -m "feat(asset): pgx repo with CRUD, valuation, and portfolio breakdown"
```

---

## Task 4: Pricer — mfapi.in client + service

**Files:**
- Create: `internal/pricer/mfapi.go`
- Test: `internal/pricer/mfapi_test.go`
- Create: `internal/pricer/pricer.go`
- Test: `internal/pricer/pricer_test.go`

`mfapi.in` returns the latest NAV for a mutual fund scheme at `GET https://api.mfapi.in/mf/{code}/latest`. Response shape:
```json
{"meta":{"scheme_name":"…"},"data":[{"date":"15-05-2026","nav":"50.1234"}],"status":"SUCCESS"}
```

The pricer service iterates `repo.ListPricable()`, calls the appropriate client per `Kind`, and updates each asset.

- [ ] **Step 1: Write the mfapi client test**

`internal/pricer/mfapi_test.go`:
```go
package pricer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMFAPIClient_LatestNAV(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/mf/120503/latest") {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"meta":{"scheme_name":"Axis Bluechip"},"data":[{"date":"15-05-2026","nav":"50.1234"}],"status":"SUCCESS"}`))
	}))
	defer srv.Close()

	c := NewMFAPIClient(srv.URL)
	pricePaise, when, err := c.LatestNAV(context.Background(), "120503")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pricePaise != 5012 {
		t.Errorf("price = %d, want 5012 (50.12 rounded down to paise)", pricePaise)
	}
	if when.Year() != 2026 || when.Month() != 5 || when.Day() != 15 {
		t.Errorf("date = %v, want 15-May-2026", when)
	}
}

func TestMFAPIClient_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"FAIL","data":[]}`))
	}))
	defer srv.Close()

	c := NewMFAPIClient(srv.URL)
	_, _, err := c.LatestNAV(context.Background(), "999999")
	if err == nil {
		t.Error("expected error for empty data")
	}
}

func TestMFAPIClient_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", 500)
	}))
	defer srv.Close()
	c := NewMFAPIClient(srv.URL)
	_, _, err := c.LatestNAV(context.Background(), "120503")
	if err == nil {
		t.Error("expected HTTP error")
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/pricer/...
```

- [ ] **Step 3: Implement `mfapi.go`**

```go
package pricer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"
)

const DefaultMFAPIBaseURL = "https://api.mfapi.in"

type MFAPIClient struct {
	baseURL string
	http    *http.Client
}

func NewMFAPIClient(baseURL string) *MFAPIClient {
	return &MFAPIClient{
		baseURL: baseURL,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

type mfapiResp struct {
	Status string `json:"status"`
	Data   []struct {
		Date string `json:"date"`
		NAV  string `json:"nav"`
	} `json:"data"`
}

// LatestNAV returns (price_paise, as_of, error).
// The NAV is converted to paise by multiplying by 100 and truncating (1.234 → 123 paise per unit).
func (c *MFAPIClient) LatestNAV(ctx context.Context, schemeCode string) (int64, time.Time, error) {
	url := fmt.Sprintf("%s/mf/%s/latest", c.baseURL, schemeCode)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("new request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("http do: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, time.Time{}, fmt.Errorf("mfapi %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("read: %w", err)
	}
	var parsed mfapiResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, time.Time{}, fmt.Errorf("unmarshal: %w", err)
	}
	if len(parsed.Data) == 0 {
		return 0, time.Time{}, fmt.Errorf("no nav data for scheme %s", schemeCode)
	}
	nav, err := strconv.ParseFloat(parsed.Data[0].NAV, 64)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("parse nav: %w", err)
	}
	pricePaise := int64(math.Round(nav * 100))
	when, err := time.Parse("02-01-2006", parsed.Data[0].Date)
	if err != nil {
		return pricePaise, time.Time{}, fmt.Errorf("parse date: %w", err)
	}
	return pricePaise, when, nil
}
```

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/pricer/... -v
```

- [ ] **Step 5: Write the pricer service test**

`internal/pricer/pricer_test.go`:
```go
package pricer

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/asset"
)

type fakeRepo struct {
	pricable []asset.Asset
	updates  []priceUpdate
}

type priceUpdate struct {
	ID    int64
	Price int64
}

func (f *fakeRepo) ListPricable(ctx context.Context) ([]asset.Asset, error) {
	return f.pricable, nil
}

func (f *fakeRepo) UpdatePrice(ctx context.Context, id int64, pricePaise int64, asOf time.Time) error {
	f.updates = append(f.updates, priceUpdate{ID: id, Price: pricePaise})
	return nil
}

type fakeMF struct {
	prices map[string]int64
	err    error
}

func (f *fakeMF) LatestNAV(ctx context.Context, code string) (int64, time.Time, error) {
	if f.err != nil {
		return 0, time.Time{}, f.err
	}
	p, ok := f.prices[code]
	if !ok {
		return 0, time.Time{}, errors.New("not found")
	}
	return p, time.Now(), nil
}

func nopLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestService_RunOnce_UpdatesMutualFunds(t *testing.T) {
	r := &fakeRepo{pricable: []asset.Asset{
		{ID: 1, Kind: asset.MutualFund, ExternalID: "120503"},
		{ID: 2, Kind: asset.MutualFund, ExternalID: "999999"}, // not in fake → skipped
		{ID: 3, Kind: asset.Stock, ExternalID: "INFY.NS"},     // stocks not yet supported → skipped silently
	}}
	mf := &fakeMF{prices: map[string]int64{"120503": 5012}}
	s := NewService(r, mf, nopLog())

	n, err := s.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if n != 1 {
		t.Errorf("updated = %d, want 1", n)
	}
	if len(r.updates) != 1 || r.updates[0].ID != 1 || r.updates[0].Price != 5012 {
		t.Errorf("updates = %+v", r.updates)
	}
}

func TestService_RunOnce_MFErrorDoesNotKillLoop(t *testing.T) {
	r := &fakeRepo{pricable: []asset.Asset{
		{ID: 1, Kind: asset.MutualFund, ExternalID: "120503"},
		{ID: 2, Kind: asset.MutualFund, ExternalID: "120504"},
	}}
	mf := &fakeMF{prices: map[string]int64{"120504": 7777}}
	s := NewService(r, mf, nopLog())

	n, _ := s.RunOnce(context.Background())
	if n != 1 {
		t.Errorf("updated = %d, want 1 (one failed, one succeeded)", n)
	}
}
```

- [ ] **Step 6: Run, confirm fail**

```bash
go test ./internal/pricer/...
```

- [ ] **Step 7: Implement `pricer.go`**

```go
package pricer

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/rishabh/kosha/internal/asset"
)

type AssetRepo interface {
	ListPricable(ctx context.Context) ([]asset.Asset, error)
	UpdatePrice(ctx context.Context, id int64, pricePaise int64, asOf time.Time) error
}

type MutualFundClient interface {
	LatestNAV(ctx context.Context, schemeCode string) (int64, time.Time, error)
}

type Service struct {
	repo AssetRepo
	mf   MutualFundClient
	log  *slog.Logger
}

func NewService(repo AssetRepo, mf MutualFundClient, log *slog.Logger) *Service {
	return &Service{repo: repo, mf: mf, log: log}
}

// RunOnce refreshes every priceable asset. Returns the number of successful updates.
// Per-asset failures are logged but do not abort the run.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	rows, err := s.repo.ListPricable(ctx)
	if err != nil {
		return 0, fmt.Errorf("list pricable: %w", err)
	}
	updated := 0
	for _, a := range rows {
		switch a.Kind {
		case asset.MutualFund:
			price, when, err := s.mf.LatestNAV(ctx, a.ExternalID)
			if err != nil {
				s.log.Warn("mf price refresh failed", "asset", a.ID, "code", a.ExternalID, "err", err)
				continue
			}
			if err := s.repo.UpdatePrice(ctx, a.ID, price, when); err != nil {
				s.log.Warn("mf price store failed", "asset", a.ID, "err", err)
				continue
			}
			updated++
		default:
			// Stock/FD/Crypto/Gold pricing not implemented yet — silently skip.
			// Users update these via /asset-set-value.
		}
	}
	return updated, nil
}

// Loop refreshes prices once on startup, then every `interval` until ctx is cancelled.
func (s *Service) Loop(ctx context.Context, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		n, err := s.RunOnce(ctx)
		if err != nil {
			s.log.Warn("pricer run had errors", "err", err)
		} else if n > 0 {
			s.log.Info("pricer updated assets", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
```

- [ ] **Step 8: Run, confirm pass**

```bash
go test ./internal/pricer/... -v -timeout 180s
```

- [ ] **Step 9: Full suite + build**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 10: Commit**

```bash
git add internal/pricer
git commit -m "feat(pricer): mfapi.in client and refresh service for mutual fund assets"
```

---

## Task 5: Telegram commands — /asset-* and /portfolio

**Files:**
- Create: `internal/telegram/handlers_asset.go`
- Create: `internal/telegram/handlers_portfolio.go`
- Modify: `internal/telegram/handlers.go`
- Modify: `internal/telegram/handlers_test.go`

New commands:
- `/asset-add <kind> <name>` — manual asset (no price feed; user will set value separately)
- `/asset-add mutual_fund <scheme_code> <name> <quantity>` — auto-priced mutual fund
- `/asset-add stock <ticker> <name> <quantity>` — manual price for now
- `/asset-list` — list active assets with current value
- `/asset-set-value <id> <rupees>` — set manual value (overrides any price)
- `/asset-remove <id>` — deactivate
- `/portfolio` — total value broken down by kind

To keep the surface simple, all `/asset-add` invocations share one parser that distinguishes by argument count: if the second token parses as a number, treat it as quantity (asset with no external_id); else treat the second token as the external_id (scheme code or ticker) and the next two tokens as name + quantity.

For this plan I'll keep `/asset-add` to **two forms** for clarity:
- `/asset-add <kind> <name> <value>` — for property/gold/FD/crypto/other (manual valuation)
- `/asset-add-mf <scheme_code> <name> <quantity>` — for mutual funds
- `/asset-add-stock <ticker> <name> <quantity>` — for stocks (manual price)

This makes the commands unambiguous.

- [ ] **Step 1: Extend `internal/telegram/handlers.go`**

Add the imports and new interface alongside existing ones:
```go
	"github.com/rishabh/kosha/internal/asset"
```

```go
type AssetRepo interface {
	Create(ctx context.Context, a asset.Asset) (int64, error)
	ListActive(ctx context.Context) ([]asset.Asset, error)
	Get(ctx context.Context, id int64) (asset.Asset, error)
	Deactivate(ctx context.Context, id int64) error
	SetManualValue(ctx context.Context, id int64, paise int64) error
	PortfolioBreakdown(ctx context.Context) (map[string]float64, error)
}
```

Extend the `Handler` struct: `assets AssetRepo`. Add setter:
```go
func (h *Handler) SetAssetRepo(r AssetRepo) { h.assets = r }
```

In `HandleCommand`'s switch, add:
```go
	case "/asset-add":
		return h.handleAssetAdd(ctx, args)
	case "/asset-add-mf":
		return h.handleAssetAddMF(ctx, args)
	case "/asset-add-stock":
		return h.handleAssetAddStock(ctx, args)
	case "/asset-list":
		return h.handleAssetList(ctx)
	case "/asset-set-value":
		return h.handleAssetSetValue(ctx, args)
	case "/asset-remove":
		return h.handleAssetRemove(ctx, args)
	case "/portfolio":
		return h.handlePortfolio(ctx)
```

Update `helpText` to list:
```
/asset-add <kind> <name> <rupees>            (manual valuation)
/asset-add-mf <scheme_code> <name> <quantity>
/asset-add-stock <ticker> <name> <quantity>  (manual price for now)
/asset-list — list assets with current value
/asset-set-value <id> <rupees>
/asset-remove <id>
/portfolio — total portfolio value
```

- [ ] **Step 2: Create `internal/telegram/handlers_asset.go`**

```go
package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/rishabh/kosha/internal/asset"
)

func (h *Handler) handleAssetAdd(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.SplitN(strings.TrimSpace(args), " ", 3)
	if len(parts) < 3 {
		return "Usage: /asset-add <kind> <name> <rupees>", nil
	}
	kind := asset.NormalizeKind(parts[0])
	if !asset.ValidKind(string(kind)) {
		return fmt.Sprintf("Unknown asset kind %q", parts[0]), nil
	}
	// last token = rupees
	idx := strings.LastIndex(parts[2], " ")
	if idx == -1 {
		return "Usage: /asset-add <kind> <name> <rupees>", nil
	}
	name := strings.TrimSpace(parts[1] + " " + parts[2][:idx])
	rupeesStr := parts[2][idx+1:]
	rupees, err := strconv.ParseFloat(rupeesStr, 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Value must be a positive number, got %q", rupeesStr), nil
	}
	// Reconstruct name correctly when args was "kind name rupees" with no extra spaces in name.
	// Simpler model: if parts has 3 tokens, name = parts[1] and rupees = parts[2].
	if !strings.Contains(parts[2], " ") {
		name = parts[1]
		rupeesStr = parts[2]
		rupees, err = strconv.ParseFloat(rupeesStr, 64)
		if err != nil || rupees <= 0 {
			return fmt.Sprintf("Value must be a positive number, got %q", rupeesStr), nil
		}
	}

	manual := int64(rupees * 100)
	a := asset.Asset{
		Kind:             kind,
		Name:             name,
		Quantity:         1,
		ManualValuePaise: &manual,
	}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Asset %d added: %s (%s) at ₹%.2f", id, name, kind, rupees), nil
}

func (h *Handler) handleAssetAddMF(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.SplitN(strings.TrimSpace(args), " ", 3)
	if len(parts) < 3 {
		return "Usage: /asset-add-mf <scheme_code> <name> <quantity>", nil
	}
	code := strings.TrimSpace(parts[0])
	// name is everything between code and the last token (qty)
	idx := strings.LastIndex(parts[2], " ")
	var name, qtyStr string
	if idx == -1 {
		name = parts[1]
		qtyStr = parts[2]
	} else {
		name = strings.TrimSpace(parts[1] + " " + parts[2][:idx])
		qtyStr = parts[2][idx+1:]
	}
	qty, err := strconv.ParseFloat(qtyStr, 64)
	if err != nil || qty <= 0 {
		return fmt.Sprintf("Quantity must be positive, got %q", qtyStr), nil
	}
	a := asset.Asset{Kind: asset.MutualFund, Name: name, ExternalID: code, Quantity: qty}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Mutual fund asset %d added: %s (code %s, %.4f units)", id, name, code, qty), nil
}

func (h *Handler) handleAssetAddStock(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.SplitN(strings.TrimSpace(args), " ", 3)
	if len(parts) < 3 {
		return "Usage: /asset-add-stock <ticker> <name> <quantity>", nil
	}
	ticker := strings.ToUpper(strings.TrimSpace(parts[0]))
	idx := strings.LastIndex(parts[2], " ")
	var name, qtyStr string
	if idx == -1 {
		name = parts[1]
		qtyStr = parts[2]
	} else {
		name = strings.TrimSpace(parts[1] + " " + parts[2][:idx])
		qtyStr = parts[2][idx+1:]
	}
	qty, err := strconv.ParseFloat(qtyStr, 64)
	if err != nil || qty <= 0 {
		return fmt.Sprintf("Quantity must be positive, got %q", qtyStr), nil
	}
	a := asset.Asset{Kind: asset.Stock, Name: name, ExternalID: ticker, Quantity: qty}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Stock asset %d added: %s (%s, %.4f shares). Use /asset-set-value to set current value.", id, name, ticker, qty), nil
}

func (h *Handler) handleAssetList(ctx context.Context) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	rows, err := h.assets.ListActive(ctx)
	if err != nil {
		return "", fmt.Errorf("asset list: %w", err)
	}
	if len(rows) == 0 {
		return "No assets yet. Try /asset-add-mf 120503 \"Axis Bluechip\" 12.34", nil
	}
	var b strings.Builder
	b.WriteString("Active assets:\n")
	for _, a := range rows {
		fmt.Fprintf(&b, "%d. %s (%s) — ₹%.2f\n", a.ID, a.Name, a.Kind, a.ValueRupees())
	}
	return b.String(), nil
}

func (h *Handler) handleAssetSetValue(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) != 2 {
		return "Usage: /asset-set-value <id> <rupees>", nil
	}
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || id <= 0 {
		return fmt.Sprintf("Invalid id %q", parts[0]), nil
	}
	rupees, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Value must be a positive number, got %q", parts[1]), nil
	}
	if err := h.assets.SetManualValue(ctx, id, int64(rupees*100)); err != nil {
		return "", fmt.Errorf("asset set value: %w", err)
	}
	return fmt.Sprintf("Asset %d value set to ₹%.2f", id, rupees), nil
}

func (h *Handler) handleAssetRemove(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	id, err := strconv.ParseInt(strings.TrimSpace(args), 10, 64)
	if err != nil || id <= 0 {
		return "Usage: /asset-remove <id>", nil
	}
	if err := h.assets.Deactivate(ctx, id); err != nil {
		return "", fmt.Errorf("asset deactivate: %w", err)
	}
	return fmt.Sprintf("Asset %d removed.", id), nil
}
```

Note: the messy `handleAssetAdd` logic above is overcomplicated for the "name with spaces" case. Simplify to: the spec is `/asset-add <kind> <name> <rupees>` with exactly three tokens — names with spaces require quotes or are joined. For this plan, **require three space-separated tokens**: kind, name (single word), rupees. The implementer should remove the duplicate logic.

Here is the clean form to use:
```go
func (h *Handler) handleAssetAdd(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) != 3 {
		return "Usage: /asset-add <kind> <name> <rupees>  (name must be a single token; use _ for spaces)", nil
	}
	kind := asset.NormalizeKind(parts[0])
	if !asset.ValidKind(string(kind)) {
		return fmt.Sprintf("Unknown asset kind %q", parts[0]), nil
	}
	name := strings.ReplaceAll(parts[1], "_", " ")
	rupees, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Value must be a positive number, got %q", parts[2]), nil
	}
	manual := int64(rupees * 100)
	a := asset.Asset{Kind: kind, Name: name, Quantity: 1, ManualValuePaise: &manual}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Asset %d added: %s (%s) at ₹%.2f", id, name, kind, rupees), nil
}
```

Apply the same `strings.Fields` + `_`-for-space convention to `handleAssetAddMF` and `handleAssetAddStock` — name is a single token, replace underscores with spaces.

```go
func (h *Handler) handleAssetAddMF(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) != 3 {
		return "Usage: /asset-add-mf <scheme_code> <name> <quantity>  (name as single token; use _ for spaces)", nil
	}
	code := strings.TrimSpace(parts[0])
	name := strings.ReplaceAll(parts[1], "_", " ")
	qty, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || qty <= 0 {
		return fmt.Sprintf("Quantity must be positive, got %q", parts[2]), nil
	}
	a := asset.Asset{Kind: asset.MutualFund, Name: name, ExternalID: code, Quantity: qty}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Mutual fund asset %d added: %s (code %s, %.4f units)", id, name, code, qty), nil
}

func (h *Handler) handleAssetAddStock(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) != 3 {
		return "Usage: /asset-add-stock <ticker> <name> <quantity>  (name as single token)", nil
	}
	ticker := strings.ToUpper(strings.TrimSpace(parts[0]))
	name := strings.ReplaceAll(parts[1], "_", " ")
	qty, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || qty <= 0 {
		return fmt.Sprintf("Quantity must be positive, got %q", parts[2]), nil
	}
	a := asset.Asset{Kind: asset.Stock, Name: name, ExternalID: ticker, Quantity: qty}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Stock asset %d added: %s (%s, %.4f shares). Use /asset-set-value to set current value.", id, name, ticker, qty), nil
}
```

Use only the clean forms — discard the messy versions shown earlier.

- [ ] **Step 3: Create `internal/telegram/handlers_portfolio.go`**

```go
package telegram

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

func (h *Handler) handlePortfolio(ctx context.Context) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	breakdown, err := h.assets.PortfolioBreakdown(ctx)
	if err != nil {
		return "", fmt.Errorf("portfolio breakdown: %w", err)
	}
	if len(breakdown) == 0 {
		return "No assets to value yet. Try /asset-add-mf or /asset-add.", nil
	}
	kinds := make([]string, 0, len(breakdown))
	for k := range breakdown {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	var b strings.Builder
	var total float64
	b.WriteString("Portfolio:\n")
	for _, k := range kinds {
		v := breakdown[k]
		fmt.Fprintf(&b, "  %s: ₹%.2f\n", k, v)
		total += v
	}
	fmt.Fprintf(&b, "Total: ₹%.2f", total)
	return b.String(), nil
}
```

- [ ] **Step 4: Extend `internal/telegram/handlers_test.go`**

Append a `fakeAssetRepo` and tests. Add to imports at top:
```go
	"github.com/rishabh/kosha/internal/asset"
```

```go
type fakeAssetRepo struct {
	created   []asset.Asset
	active    []asset.Asset
	breakdown map[string]float64
	deact     []int64
	setVal    []struct {
		id    int64
		paise int64
	}
}

func (f *fakeAssetRepo) Create(ctx context.Context, a asset.Asset) (int64, error) {
	f.created = append(f.created, a)
	return int64(len(f.created)), nil
}
func (f *fakeAssetRepo) ListActive(ctx context.Context) ([]asset.Asset, error) {
	return f.active, nil
}
func (f *fakeAssetRepo) Get(ctx context.Context, id int64) (asset.Asset, error) {
	return asset.Asset{ID: id}, nil
}
func (f *fakeAssetRepo) Deactivate(ctx context.Context, id int64) error {
	f.deact = append(f.deact, id)
	return nil
}
func (f *fakeAssetRepo) SetManualValue(ctx context.Context, id int64, paise int64) error {
	f.setVal = append(f.setVal, struct {
		id    int64
		paise int64
	}{id, paise})
	return nil
}
func (f *fakeAssetRepo) PortfolioBreakdown(ctx context.Context) (map[string]float64, error) {
	return f.breakdown, nil
}

func TestHandleAssetAddManual(t *testing.T) {
	ar := &fakeAssetRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/asset-add", "property bangalore_flat 5000000")
	if !strings.Contains(reply, "Asset 1 added") {
		t.Errorf("reply = %q", reply)
	}
	if len(ar.created) != 1 {
		t.Fatalf("created = %d", len(ar.created))
	}
	got := ar.created[0]
	if got.Kind != asset.Property || got.Name != "bangalore flat" || got.ManualValuePaise == nil || *got.ManualValuePaise != 500000000 {
		t.Errorf("asset mismatch: %+v val=%v", got, got.ManualValuePaise)
	}
}

func TestHandleAssetAddMF(t *testing.T) {
	ar := &fakeAssetRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/asset-add-mf", "120503 Axis_Bluechip 12.345")
	if !strings.Contains(reply, "Mutual fund asset 1") {
		t.Errorf("reply = %q", reply)
	}
	if len(ar.created) != 1 {
		t.Fatalf("created = %d", len(ar.created))
	}
	got := ar.created[0]
	if got.Kind != asset.MutualFund || got.ExternalID != "120503" || got.Name != "Axis Bluechip" || got.Quantity != 12.345 {
		t.Errorf("asset mismatch: %+v", got)
	}
}

func TestHandleAssetSetValue(t *testing.T) {
	ar := &fakeAssetRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/asset-set-value", "3 25000")
	if !strings.Contains(reply, "₹25000") {
		t.Errorf("reply = %q", reply)
	}
	if len(ar.setVal) != 1 || ar.setVal[0].id != 3 || ar.setVal[0].paise != 2500000 {
		t.Errorf("setVal = %+v", ar.setVal)
	}
}

func TestHandlePortfolio(t *testing.T) {
	ar := &fakeAssetRepo{breakdown: map[string]float64{
		"mutual_fund": 12345,
		"property":    5000000,
	}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/portfolio", "")
	if !strings.Contains(reply, "mutual_fund: ₹12345") || !strings.Contains(reply, "property: ₹5000000") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.Contains(reply, "Total: ₹5012345") {
		t.Errorf("missing total: %q", reply)
	}
}

func TestHandleAssetList_Empty(t *testing.T) {
	ar := &fakeAssetRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/asset-list", "")
	if !strings.Contains(strings.ToLower(reply), "no assets yet") {
		t.Errorf("reply = %q", reply)
	}
}
```

- [ ] **Step 5: Run, confirm pass**

```bash
go test ./internal/telegram/... -v
```

- [ ] **Step 6: Full suite + build**

```bash
go build ./...
go test ./... -timeout 240s
```

- [ ] **Step 7: Commit**

```bash
git add internal/telegram
git commit -m "feat(telegram): /asset-* and /portfolio commands"
```

---

## Task 6: Wire pricer + asset repo in `main.go`

**Files:**
- Modify: `cmd/kosha/main.go`

- [ ] **Step 1: Patch main.go**

Add imports:
```go
	"github.com/rishabh/kosha/internal/asset"
	"github.com/rishabh/kosha/internal/pricer"
```

After the existing repo construction lines, add:
```go
	assetRepo := asset.NewRepo(pool)
	handler.SetAssetRepo(assetRepo)
```

After the scheduler is created, add the pricer:
```go
	mfClient := pricer.NewMFAPIClient(pricer.DefaultMFAPIBaseURL)
	priceService := pricer.NewService(assetRepo, mfClient, log)
```

Bump `wg.Add(3)` to `wg.Add(4)` and add the fourth goroutine:
```go
	go func() {
		defer wg.Done()
		defer cancel()
		priceService.Loop(ctx, 24*time.Hour)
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
git commit -m "feat(main): wire asset repo and daily pricing service"
```

---

## Task 7: Final review + tag

- [ ] **Step 1: gofmt + vet**

```bash
gofmt -s -w .
go vet ./...
```

- [ ] **Step 2: Rebuild Docker image**

```bash
docker build -t kosha:dev .
```

- [ ] **Step 3: Tag**

```bash
git tag -a v0.5.0-portfolio -m "Plan 5 complete: assets, mfapi pricing, portfolio valuation"
```

---

## Self-Review Notes

- **Spec coverage:** Asset model ✅, automatic MF pricing via mfapi.in ✅, manual values for everything else ✅, daily refresh loop ✅, `/portfolio` aggregation ✅, full CRUD via Telegram ✅.
- **Out of scope:** Automatic stock pricing (deferred — Yahoo Finance is unofficial and rate-limited; user updates stock value manually via `/asset-set-value`), per-asset performance metrics (cost basis vs current value diff — Plan 6 work), historical price tracking (only current price is stored).
- **Edge cases handled:**
  - Asset with neither manual nor live price → contributes 0 to portfolio.
  - mfapi 500/timeout → that asset is logged + skipped; other assets continue.
  - Empty `external_id` → asset isn't returned by `ListPricable`; pricer doesn't waste an API call.
- **Type consistency:** `asset.Repo` methods match the `telegram.AssetRepo` interface. The pricer's `AssetRepo` is a narrower interface (just `ListPricable` + `UpdatePrice`).
- **Name-with-spaces UX trade-off:** Telegram messages are space-delimited; quoted-string parsing in Go is annoying. We use `_` as a space substitute in `/asset-add*` commands. The user can always rename later via a future command; not blocking.
