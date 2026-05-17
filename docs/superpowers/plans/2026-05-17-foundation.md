# Kosha — Plan 1: Foundation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Stand up the Kosha project with Docker, Postgres, a Go service, and a Telegram bot that can record and list manual Transactions via slash commands.

**Architecture:** Single Go binary connects to Postgres and the Telegram Bot API. Postgres schema is applied via a tiny in-process migration runner that executes `*.sql` files in order. The bot exposes `/spend`, `/income`, and `/list` commands so the user can verify end-to-end persistence before any LLM work begins. Everything runs under `docker compose`.

**Tech Stack:** Go 1.23 · `github.com/jackc/pgx/v5` · `github.com/go-telegram-bot-api/telegram-bot-api/v5` · `github.com/testcontainers/testcontainers-go` (test-only) · PostgreSQL 16 · Docker / docker-compose

---

## File Structure

```
.
├── cmd/kosha/main.go                          # entrypoint, wires everything
├── internal/config/config.go                  # loads env vars into typed Config
├── internal/config/config_test.go
├── internal/db/db.go                          # pgx pool + migration runner
├── internal/db/migrations/0001_init.sql       # transactions, categories tables
├── internal/category/category.go              # canonical list + Validate()
├── internal/category/category_test.go
├── internal/transaction/transaction.go        # domain type + validation
├── internal/transaction/transaction_test.go
├── internal/transaction/repo.go               # postgres repo
├── internal/transaction/repo_test.go          # testcontainers integration
├── internal/telegram/bot.go                   # bot factory + update loop
├── internal/telegram/handlers.go              # /spend, /income, /list, /start
├── internal/telegram/handlers_test.go         # handler unit tests with fake repo
├── Dockerfile                                 # multi-stage Go build
├── docker-compose.yml                         # app + postgres + volume
├── .env.example                               # sample environment file
├── .gitignore
├── Makefile                                   # common dev commands
├── go.mod
└── go.sum
```

Boundaries:
- `config` — env parsing only; no behaviour
- `db` — connection pool + migration; no business logic
- `category` — canonical list constant + validation; depended on by `transaction`
- `transaction` — domain type + repo; pure persistence
- `telegram` — protocol adapter; depends on `transaction`, never the reverse

---

## Task 1: Repository scaffold

**Files:**
- Create: `go.mod`
- Create: `.gitignore`
- Create: `Makefile`
- Create: `.env.example`

- [ ] **Step 1: Initialize the Go module**

Run:
```bash
cd /Users/rishabh/projects/pfin && go mod init github.com/rishabh/kosha
```

- [ ] **Step 2: Create `.gitignore`**

```
/bin/
/tmp/
.env
*.test
*.out
.DS_Store
```

- [ ] **Step 3: Create `.env.example`**

```
# Telegram
TELEGRAM_BOT_TOKEN=replace_with_botfather_token
TELEGRAM_ALLOWED_USER_ID=replace_with_your_numeric_telegram_id

# Postgres
POSTGRES_HOST=postgres
POSTGRES_PORT=5432
POSTGRES_DB=kosha
POSTGRES_USER=kosha
POSTGRES_PASSWORD=replace_me

# App
APP_LOG_LEVEL=info
```

- [ ] **Step 4: Create `Makefile`**

```makefile
.PHONY: build run test up down logs fmt

build:
	go build -o bin/kosha ./cmd/kosha

run:
	go run ./cmd/kosha

test:
	go test ./...

up:
	docker compose up -d --build

down:
	docker compose down

logs:
	docker compose logs -f kosha

fmt:
	gofmt -s -w .
```

- [ ] **Step 5: Initialize git and commit**

```bash
cd /Users/rishabh/projects/pfin && git init && git add . && git commit -m "chore: scaffold project with go module, makefile, env template"
```

---

## Task 2: Config loading with validation

**Files:**
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/config/config_test.go`:
```go
package config

import (
	"testing"
)

func TestLoad_MissingBotToken(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for missing TELEGRAM_BOT_TOKEN, got nil")
	}
}

func TestLoad_HappyPath(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "abc")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")

	c, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.TelegramBotToken != "abc" {
		t.Errorf("bot token = %q, want abc", c.TelegramBotToken)
	}
	if c.TelegramAllowedUserID != 42 {
		t.Errorf("allowed user = %d, want 42", c.TelegramAllowedUserID)
	}
	want := "postgres://u:p@h:5432/d?sslmode=disable"
	if c.PostgresDSN() != want {
		t.Errorf("DSN = %q, want %q", c.PostgresDSN(), want)
	}
}
```

- [ ] **Step 2: Run test, confirm it fails**

Run: `go test ./internal/config/...`
Expected: FAIL — package missing.

- [ ] **Step 3: Implement `config.go`**

Create `internal/config/config.go`:
```go
package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	TelegramBotToken      string
	TelegramAllowedUserID int64
	PostgresHost          string
	PostgresPort          string
	PostgresDB            string
	PostgresUser          string
	PostgresPassword      string
	LogLevel              string
}

func Load() (Config, error) {
	c := Config{
		TelegramBotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		PostgresHost:     os.Getenv("POSTGRES_HOST"),
		PostgresPort:     os.Getenv("POSTGRES_PORT"),
		PostgresDB:       os.Getenv("POSTGRES_DB"),
		PostgresUser:     os.Getenv("POSTGRES_USER"),
		PostgresPassword: os.Getenv("POSTGRES_PASSWORD"),
		LogLevel:         orDefault(os.Getenv("APP_LOG_LEVEL"), "info"),
	}

	if c.TelegramBotToken == "" {
		return c, fmt.Errorf("TELEGRAM_BOT_TOKEN is required")
	}
	uidStr := os.Getenv("TELEGRAM_ALLOWED_USER_ID")
	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil {
		return c, fmt.Errorf("TELEGRAM_ALLOWED_USER_ID must be an integer: %w", err)
	}
	c.TelegramAllowedUserID = uid

	for _, kv := range [][2]string{
		{"POSTGRES_HOST", c.PostgresHost},
		{"POSTGRES_PORT", c.PostgresPort},
		{"POSTGRES_DB", c.PostgresDB},
		{"POSTGRES_USER", c.PostgresUser},
		{"POSTGRES_PASSWORD", c.PostgresPassword},
	} {
		if kv[1] == "" {
			return c, fmt.Errorf("%s is required", kv[0])
		}
	}
	return c, nil
}

func (c Config) PostgresDSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable",
		c.PostgresUser, c.PostgresPassword, c.PostgresHost, c.PostgresPort, c.PostgresDB)
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}
```

- [ ] **Step 4: Run test, confirm pass**

Run: `go test ./internal/config/...`
Expected: PASS for both tests.

- [ ] **Step 5: Commit**

```bash
git add internal/config go.mod && git commit -m "feat(config): load and validate env config"
```

---

## Task 3: Canonical category list

**Files:**
- Create: `internal/category/category.go`
- Test: `internal/category/category_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/category/category_test.go`:
```go
package category

import "testing"

func TestValidate(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"food", true},
		{"FOOD", true},
		{"  food  ", true},
		{"medical", true},
		{"investment", true},
		{"unknown", false},
		{"", false},
	}
	for _, tc := range cases {
		got := Valid(tc.in)
		if got != tc.want {
			t.Errorf("Valid(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	if got := Normalize("  Food "); got != "food" {
		t.Errorf("Normalize = %q, want food", got)
	}
}
```

- [ ] **Step 2: Run test, confirm fail**

Run: `go test ./internal/category/...`
Expected: FAIL — package missing.

- [ ] **Step 3: Implement `category.go`**

```go
package category

import "strings"

var defaults = map[string]struct{}{
	"food":          {},
	"shopping":      {},
	"medical":       {},
	"transport":     {},
	"entertainment": {},
	"utilities":     {},
	"rent":          {},
	"income":        {},
	"investment":    {},
	"other":         {},
}

func Normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func Valid(s string) bool {
	_, ok := defaults[Normalize(s)]
	return ok
}

func All() []string {
	out := make([]string, 0, len(defaults))
	for k := range defaults {
		out = append(out, k)
	}
	return out
}
```

- [ ] **Step 4: Run test, confirm pass**

Run: `go test ./internal/category/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/category && git commit -m "feat(category): canonical list with validation"
```

---

## Task 4: Transaction domain type

**Files:**
- Create: `internal/transaction/transaction.go`
- Test: `internal/transaction/transaction_test.go`

- [ ] **Step 1: Write the failing test**

```go
package transaction

import (
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		tx      Transaction
		wantErr bool
	}{
		{"valid debit", Transaction{Amount: 100, Direction: Debit, Category: "food", OccurredAt: now, Source: SourceTelegram}, false},
		{"valid credit", Transaction{Amount: 5000, Direction: Credit, Category: "income", OccurredAt: now, Source: SourceTelegram}, false},
		{"zero amount", Transaction{Amount: 0, Direction: Debit, Category: "food", OccurredAt: now, Source: SourceTelegram}, true},
		{"negative amount", Transaction{Amount: -1, Direction: Debit, Category: "food", OccurredAt: now, Source: SourceTelegram}, true},
		{"bad direction", Transaction{Amount: 1, Direction: "sideways", Category: "food", OccurredAt: now, Source: SourceTelegram}, true},
		{"bad category", Transaction{Amount: 1, Direction: Debit, Category: "moon", OccurredAt: now, Source: SourceTelegram}, true},
		{"zero time", Transaction{Amount: 1, Direction: Debit, Category: "food", Source: SourceTelegram}, true},
		{"bad source", Transaction{Amount: 1, Direction: Debit, Category: "food", OccurredAt: now, Source: "carrier-pigeon"}, true},
	}
	for _, tc := range cases {
		err := tc.tx.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}
```

- [ ] **Step 2: Run test, confirm fail**

Run: `go test ./internal/transaction/...`
Expected: FAIL — package missing.

- [ ] **Step 3: Implement `transaction.go`**

```go
package transaction

import (
	"fmt"
	"time"

	"github.com/rishabh/kosha/internal/category"
)

type Direction string

const (
	Debit  Direction = "debit"
	Credit Direction = "credit"
)

type Source string

const (
	SourceTelegram Source = "telegram"
	SourceSMS      Source = "sms"
)

type Transaction struct {
	ID         int64
	Amount     int64 // stored in paise (1 INR = 100 paise) to avoid float
	Direction  Direction
	Category   string
	OccurredAt time.Time
	Note       string
	Source     Source
}

func (t Transaction) Validate() error {
	if t.Amount <= 0 {
		return fmt.Errorf("amount must be positive, got %d", t.Amount)
	}
	if t.Direction != Debit && t.Direction != Credit {
		return fmt.Errorf("direction must be debit or credit, got %q", t.Direction)
	}
	if !category.Valid(t.Category) {
		return fmt.Errorf("invalid category %q", t.Category)
	}
	if t.OccurredAt.IsZero() {
		return fmt.Errorf("occurred_at is required")
	}
	if t.Source != SourceTelegram && t.Source != SourceSMS {
		return fmt.Errorf("source must be telegram or sms, got %q", t.Source)
	}
	return nil
}
```

- [ ] **Step 4: Run test, confirm pass**

Run: `go test ./internal/transaction/...`
Expected: PASS.

Note: amount is stored as integer paise (₹1 = 100 paise). This avoids floating-point rounding in financial math.

- [ ] **Step 5: Commit**

```bash
git add internal/transaction && git commit -m "feat(transaction): domain type with validation, paise-based amount"
```

---

## Task 5: Postgres schema and migration runner

**Files:**
- Create: `internal/db/migrations/0001_init.sql`
- Create: `internal/db/db.go`

- [ ] **Step 1: Add pgx dependency**

Run:
```bash
go get github.com/jackc/pgx/v5/pgxpool
```

- [ ] **Step 2: Write the migration SQL**

Create `internal/db/migrations/0001_init.sql`:
```sql
CREATE TABLE IF NOT EXISTS schema_migrations (
    version TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS transactions (
    id BIGSERIAL PRIMARY KEY,
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    direction TEXT NOT NULL CHECK (direction IN ('debit', 'credit')),
    category TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL CHECK (source IN ('telegram', 'sms')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS transactions_occurred_at_idx ON transactions (occurred_at DESC);
CREATE INDEX IF NOT EXISTS transactions_category_idx ON transactions (category);
```

- [ ] **Step 3: Implement `db.go`**

Create `internal/db/db.go`:
```go
package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("pgxpool.New: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return pool, nil
}

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	files, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		if !f.IsDir() && strings.HasSuffix(f.Name(), ".sql") {
			names = append(names, f.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			return fmt.Errorf("apply %s: %w", name, err)
		}
		if _, err := pool.Exec(ctx,
			"INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING", name); err != nil {
			return fmt.Errorf("record %s: %w", name, err)
		}
	}
	return nil
}
```

- [ ] **Step 4: Tidy modules**

Run: `go mod tidy`

- [ ] **Step 5: Build to confirm it compiles**

Run: `go build ./...`
Expected: no errors.

- [ ] **Step 6: Commit**

```bash
git add internal/db go.mod go.sum && git commit -m "feat(db): pgx pool + idempotent migration runner with initial transactions schema"
```

---

## Task 6: Transaction repository (integration test with testcontainers)

**Files:**
- Create: `internal/transaction/repo.go`
- Test: `internal/transaction/repo_test.go`

- [ ] **Step 1: Add testcontainers and define the Repo interface**

Run:
```bash
go get github.com/testcontainers/testcontainers-go
go get github.com/testcontainers/testcontainers-go/modules/postgres
```

- [ ] **Step 2: Write the failing integration test**

Create `internal/transaction/repo_test.go`:
```go
package transaction

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/db"
	"github.com/testcontainers/testcontainers-go"
	tcpg "github.com/testcontainers/testcontainers-go/modules/postgres"
)

func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pg, err := tcpg.Run(ctx, "postgres:16-alpine",
		tcpg.WithDatabase("kosha"),
		tcpg.WithUsername("kosha"),
		tcpg.WithPassword("kosha"),
		testcontainers.WithWaitStrategyAndDeadline(60*time.Second, tcpg.DefaultWaitStrategy()),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })

	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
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

	tx := Transaction{
		Amount:     50000, // ₹500
		Direction:  Debit,
		Category:   "food",
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		Note:       "lunch",
		Source:     SourceTelegram,
	}
	id, err := repo.Create(ctx, tx)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero id")
	}

	list, err := repo.RecentByUser(ctx, 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("got %d rows, want 1", len(list))
	}
	if list[0].Amount != 50000 || list[0].Category != "food" {
		t.Errorf("row mismatch: %+v", list[0])
	}
}
```

Note: the testcontainers `Run` signature is the v0.32+ style. If your pinned version differs, follow the package docs for `postgres.Run` or `postgres.RunContainer`.

- [ ] **Step 3: Run test, confirm fail**

Run: `go test ./internal/transaction/...`
Expected: FAIL — `NewRepo` undefined. (Requires Docker running.)

- [ ] **Step 4: Implement `repo.go`**

Create `internal/transaction/repo.go`:
```go
package transaction

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/category"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) Create(ctx context.Context, t Transaction) (int64, error) {
	t.Category = category.Normalize(t.Category)
	if err := t.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	const q = `
		INSERT INTO transactions (amount_paise, direction, category, occurred_at, note, source)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		t.Amount, string(t.Direction), t.Category, t.OccurredAt, t.Note, string(t.Source),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	return id, nil
}

func (r *Repo) RecentByUser(ctx context.Context, limit int) ([]Transaction, error) {
	const q = `
		SELECT id, amount_paise, direction, category, occurred_at, note, source
		FROM transactions
		ORDER BY occurred_at DESC, id DESC
		LIMIT $1`
	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []Transaction
	for rows.Next() {
		var t Transaction
		var dir, src string
		if err := rows.Scan(&t.ID, &t.Amount, &dir, &t.Category, &t.OccurredAt, &t.Note, &src); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		t.Direction = Direction(dir)
		t.Source = Source(src)
		out = append(out, t)
	}
	return out, rows.Err()
}
```

- [ ] **Step 5: Run test, confirm pass**

Run: `go test ./internal/transaction/...`
Expected: PASS. (Takes ~10–20s for the container.)

If Docker is not available locally, run `go test -short ./...` to skip integration tests.

- [ ] **Step 6: Commit**

```bash
git add internal/transaction go.mod go.sum && git commit -m "feat(transaction): postgres repo with create + recent listing"
```

---

## Task 7: Telegram bot handlers (unit tested with fake repo)

**Files:**
- Create: `internal/telegram/handlers.go`
- Test: `internal/telegram/handlers_test.go`

- [ ] **Step 1: Write the failing handler test**

Create `internal/telegram/handlers_test.go`:
```go
package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/transaction"
)

type fakeRepo struct {
	created []transaction.Transaction
	recent  []transaction.Transaction
}

func (f *fakeRepo) Create(ctx context.Context, t transaction.Transaction) (int64, error) {
	f.created = append(f.created, t)
	return int64(len(f.created)), nil
}
func (f *fakeRepo) RecentByUser(ctx context.Context, limit int) ([]transaction.Transaction, error) {
	return f.recent, nil
}

func TestHandleSpend_Valid(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo, time.UTC)

	reply, err := h.HandleCommand(context.Background(), "/spend", "500 food lunch with team")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(strings.ToLower(reply), "recorded") {
		t.Errorf("reply = %q, want 'recorded' phrasing", reply)
	}
	if len(repo.created) != 1 {
		t.Fatalf("created = %d, want 1", len(repo.created))
	}
	got := repo.created[0]
	if got.Amount != 50000 || got.Direction != transaction.Debit || got.Category != "food" || got.Note != "lunch with team" {
		t.Errorf("created mismatch: %+v", got)
	}
}

func TestHandleSpend_BadCategory(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo, time.UTC)

	reply, err := h.HandleCommand(context.Background(), "/spend", "100 moonbeams shiny")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(strings.ToLower(reply), "category") {
		t.Errorf("reply = %q, want category error", reply)
	}
	if len(repo.created) != 0 {
		t.Errorf("created = %d, want 0", len(repo.created))
	}
}

func TestHandleIncome(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo, time.UTC)

	if _, err := h.HandleCommand(context.Background(), "/income", "50000 income salary may"); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(repo.created) != 1 {
		t.Fatalf("created = %d, want 1", len(repo.created))
	}
	if repo.created[0].Direction != transaction.Credit {
		t.Errorf("direction = %s, want credit", repo.created[0].Direction)
	}
}

func TestHandleList_Empty(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo, time.UTC)

	reply, err := h.HandleCommand(context.Background(), "/list", "")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(strings.ToLower(reply), "no transactions") {
		t.Errorf("reply = %q, want empty-state message", reply)
	}
}

func TestHandleList_WithRows(t *testing.T) {
	repo := &fakeRepo{recent: []transaction.Transaction{
		{ID: 1, Amount: 50000, Direction: transaction.Debit, Category: "food", OccurredAt: time.Date(2026, 5, 17, 12, 0, 0, 0, time.UTC), Note: "lunch"},
	}}
	h := NewHandler(repo, time.UTC)

	reply, err := h.HandleCommand(context.Background(), "/list", "")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(reply, "₹500") || !strings.Contains(reply, "food") {
		t.Errorf("reply = %q, missing amount/category", reply)
	}
}
```

- [ ] **Step 2: Run test, confirm fail**

Run: `go test ./internal/telegram/...`
Expected: FAIL — package missing.

- [ ] **Step 3: Implement `handlers.go`**

Create `internal/telegram/handlers.go`:
```go
package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/category"
	"github.com/rishabh/kosha/internal/transaction"
)

type Repo interface {
	Create(ctx context.Context, t transaction.Transaction) (int64, error)
	RecentByUser(ctx context.Context, limit int) ([]transaction.Transaction, error)
}

type Handler struct {
	repo Repo
	loc  *time.Location
}

func NewHandler(repo Repo, loc *time.Location) *Handler {
	if loc == nil {
		loc = time.UTC
	}
	return &Handler{repo: repo, loc: loc}
}

const helpText = `Kosha commands:
/spend <amount> <category> [note]
/income <amount> <category> [note]
/list — recent transactions
/help — this message`

func (h *Handler) HandleCommand(ctx context.Context, cmd, args string) (string, error) {
	switch cmd {
	case "/start", "/help":
		return helpText, nil
	case "/spend":
		return h.recordTx(ctx, transaction.Debit, args)
	case "/income":
		return h.recordTx(ctx, transaction.Credit, args)
	case "/list":
		return h.list(ctx)
	default:
		return helpText, nil
	}
}

func (h *Handler) recordTx(ctx context.Context, dir transaction.Direction, args string) (string, error) {
	parts := strings.SplitN(strings.TrimSpace(args), " ", 3)
	if len(parts) < 2 {
		return "Usage: amount category [note]", nil
	}
	rupees, err := strconv.ParseFloat(parts[0], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Amount must be a positive number, got %q", parts[0]), nil
	}
	cat := category.Normalize(parts[1])
	if !category.Valid(cat) {
		return fmt.Sprintf("Unknown category %q. Valid: %s", parts[1], strings.Join(category.All(), ", ")), nil
	}
	note := ""
	if len(parts) == 3 {
		note = parts[2]
	}
	tx := transaction.Transaction{
		Amount:     int64(rupees * 100),
		Direction:  dir,
		Category:   cat,
		OccurredAt: time.Now().In(h.loc),
		Note:       note,
		Source:     transaction.SourceTelegram,
	}
	if _, err := h.repo.Create(ctx, tx); err != nil {
		return "", fmt.Errorf("repo create: %w", err)
	}
	verb := "Spent"
	if dir == transaction.Credit {
		verb = "Received"
	}
	return fmt.Sprintf("Recorded. %s ₹%.2f on %s.", verb, rupees, cat), nil
}

func (h *Handler) list(ctx context.Context) (string, error) {
	rows, err := h.repo.RecentByUser(ctx, 10)
	if err != nil {
		return "", fmt.Errorf("repo list: %w", err)
	}
	if len(rows) == 0 {
		return "No transactions yet. Try /spend 100 food snack", nil
	}
	var b strings.Builder
	b.WriteString("Recent transactions:\n")
	for _, t := range rows {
		sign := "-"
		if t.Direction == transaction.Credit {
			sign = "+"
		}
		fmt.Fprintf(&b, "%s ₹%.2f  %s  %s  (%s)\n",
			sign, float64(t.Amount)/100, t.Category, t.OccurredAt.In(h.loc).Format("02 Jan 15:04"), t.Note)
	}
	return b.String(), nil
}
```

- [ ] **Step 4: Run test, confirm pass**

Run: `go test ./internal/telegram/...`
Expected: PASS for all four cases.

- [ ] **Step 5: Commit**

```bash
git add internal/telegram && git commit -m "feat(telegram): /spend, /income, /list, /help handlers with unit tests"
```

---

## Task 8: Bot wiring + main.go

**Files:**
- Create: `internal/telegram/bot.go`
- Create: `cmd/kosha/main.go`

- [ ] **Step 1: Add telegram bot dependency**

Run:
```bash
go get github.com/go-telegram-bot-api/telegram-bot-api/v5
```

- [ ] **Step 2: Implement `bot.go`**

Create `internal/telegram/bot.go`:
```go
package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Bot struct {
	api       *tgbotapi.BotAPI
	handler   *Handler
	allowedID int64
	log       *slog.Logger
}

func NewBot(token string, allowedUserID int64, h *Handler, log *slog.Logger) (*Bot, error) {
	api, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		return nil, fmt.Errorf("bot api: %w", err)
	}
	return &Bot{api: api, handler: h, allowedID: allowedUserID, log: log}, nil
}

func (b *Bot) Run(ctx context.Context) error {
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	updates := b.api.GetUpdatesChan(u)

	for {
		select {
		case <-ctx.Done():
			b.api.StopReceivingUpdates()
			return nil
		case update, ok := <-updates:
			if !ok {
				return nil
			}
			if update.Message == nil {
				continue
			}
			if update.Message.From == nil || update.Message.From.ID != b.allowedID {
				b.log.Warn("unauthorized user", "id", update.Message.From.ID)
				continue
			}
			b.dispatch(ctx, update.Message)
		}
	}
}

func (b *Bot) dispatch(ctx context.Context, m *tgbotapi.Message) {
	text := strings.TrimSpace(m.Text)
	cmd, args := splitCommand(text)
	reply, err := b.handler.HandleCommand(ctx, cmd, args)
	if err != nil {
		b.log.Error("handler error", "err", err)
		reply = "Sorry, something went wrong."
	}
	msg := tgbotapi.NewMessage(m.Chat.ID, reply)
	if _, err := b.api.Send(msg); err != nil {
		b.log.Error("send failed", "err", err)
	}
}

func splitCommand(text string) (string, string) {
	if !strings.HasPrefix(text, "/") {
		return "/help", ""
	}
	parts := strings.SplitN(text, " ", 2)
	cmd := strings.ToLower(parts[0])
	if i := strings.Index(cmd, "@"); i >= 0 {
		cmd = cmd[:i]
	}
	if len(parts) == 2 {
		return cmd, parts[1]
	}
	return cmd, ""
}
```

- [ ] **Step 3: Implement `main.go`**

Create `cmd/kosha/main.go`:
```go
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rishabh/kosha/internal/config"
	"github.com/rishabh/kosha/internal/db"
	"github.com/rishabh/kosha/internal/telegram"
	"github.com/rishabh/kosha/internal/transaction"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	pool, err := db.Open(ctx, cfg.PostgresDSN())
	if err != nil {
		log.Error("db open", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		log.Error("db migrate", "err", err)
		os.Exit(1)
	}

	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		loc = time.UTC
	}

	repo := transaction.NewRepo(pool)
	handler := telegram.NewHandler(repo, loc)
	bot, err := telegram.NewBot(cfg.TelegramBotToken, cfg.TelegramAllowedUserID, handler, log)
	if err != nil {
		log.Error("bot init", "err", err)
		os.Exit(1)
	}

	log.Info("kosha starting")
	if err := bot.Run(ctx); err != nil {
		log.Error("bot run", "err", err)
		os.Exit(1)
	}
	log.Info("kosha stopped")
}
```

- [ ] **Step 4: Build to confirm it compiles**

Run: `go mod tidy && go build ./...`
Expected: no errors.

- [ ] **Step 5: Commit**

```bash
git add cmd internal/telegram go.mod go.sum && git commit -m "feat(bot): wire bot, handlers, db and main entrypoint"
```

---

## Task 9: Dockerfile

**Files:**
- Create: `Dockerfile`

- [ ] **Step 1: Write the multi-stage Dockerfile**

```dockerfile
# syntax=docker/dockerfile:1.7

FROM golang:1.23-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/kosha ./cmd/kosha

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 kosha
USER kosha
COPY --from=build /out/kosha /usr/local/bin/kosha
ENTRYPOINT ["/usr/local/bin/kosha"]
```

- [ ] **Step 2: Build the image to verify**

Run:
```bash
docker build -t kosha:dev .
```
Expected: image builds successfully.

- [ ] **Step 3: Commit**

```bash
git add Dockerfile && git commit -m "build: multi-stage Dockerfile for kosha"
```

---

## Task 10: docker-compose with Postgres

**Files:**
- Create: `docker-compose.yml`

- [ ] **Step 1: Write the compose file**

```yaml
services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_DB: ${POSTGRES_DB}
      POSTGRES_USER: ${POSTGRES_USER}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
    volumes:
      - kosha_pg_data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U $${POSTGRES_USER} -d $${POSTGRES_DB}"]
      interval: 5s
      timeout: 3s
      retries: 10
    restart: unless-stopped

  kosha:
    build: .
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      TELEGRAM_BOT_TOKEN: ${TELEGRAM_BOT_TOKEN}
      TELEGRAM_ALLOWED_USER_ID: ${TELEGRAM_ALLOWED_USER_ID}
      POSTGRES_HOST: postgres
      POSTGRES_PORT: 5432
      POSTGRES_DB: ${POSTGRES_DB}
      POSTGRES_USER: ${POSTGRES_USER}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      APP_LOG_LEVEL: ${APP_LOG_LEVEL:-info}
    restart: unless-stopped

volumes:
  kosha_pg_data:
```

- [ ] **Step 2: Smoke-test the stack**

Pre-req: copy `.env.example` → `.env` and fill in `TELEGRAM_BOT_TOKEN`, `TELEGRAM_ALLOWED_USER_ID`, and a strong `POSTGRES_PASSWORD`.

Run:
```bash
docker compose up -d --build
docker compose logs -f kosha
```
Expected log line: `"msg":"kosha starting"` with no errors.

Send `/start` to your Telegram bot from your allowed account. You should receive the help text. Then try `/spend 250 food samosa` and `/list`.

Stop:
```bash
docker compose down
```

- [ ] **Step 3: Commit**

```bash
git add docker-compose.yml && git commit -m "build: docker-compose stack for app + postgres with named volume"
```

---

## Task 11: Final review

- [ ] **Step 1: Run the full test suite**

Run: `go test ./...`
Expected: all green (integration tests need Docker).

- [ ] **Step 2: Run `gofmt` and `go vet`**

Run: `gofmt -s -w . && go vet ./...`
Expected: no diff, no warnings.

- [ ] **Step 3: Tag the milestone**

```bash
git tag -a v0.1.0-foundation -m "Plan 1 complete: bot can record and list transactions via Postgres"
```

---

## Self-Review Notes

- **Spec coverage:** All five Plan 1 deliverables (Docker, Postgres, Go scaffold, Telegram echo, manual Transaction insert) are covered by Tasks 1–10.
- **Out of scope (deferred to later plans):** LLM parsing, SMS forwarding, investments, recurring rules, dashboard, forecasting, suggestions. The bot only understands fixed slash commands for now — this is intentional so we can verify persistence end-to-end before adding LLM cost.
- **Types check across tasks:** `Repo` interface in Task 7 matches `*Repo` from Task 6 (`Create`, `RecentByUser`). `Direction`, `Source`, and `Transaction` field names are consistent from Task 4 onward.
- **Open assumptions:** Single hardcoded user via `TELEGRAM_ALLOWED_USER_ID`. Multi-user support is not in this plan and will not be added — Kosha is personal-use only.
