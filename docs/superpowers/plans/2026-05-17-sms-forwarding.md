# Kosha — Plan 3: SMS Forwarding

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Accept bank SMS alerts from an Android SMS Forwarder app via HTTP webhook, parse them with the existing LLM parser, and persist as Transactions (source = `sms`) — with deduplication to survive replays.

**Architecture:** A standalone HTTP server (`internal/http`) runs alongside the Telegram bot in the same process. The single endpoint `POST /webhooks/sms` requires a shared-secret header, accepts a small JSON payload (`from`, `text`, `received_at`), prepends "Bank SMS from X: …" to the text, and routes it through the existing `parser.Parser`. Dedup happens via a unique `dedup_hash` column on `transactions` so retried POSTs are idempotent.

**Tech Stack:** stdlib `net/http` + `http.ServeMux` · `crypto/sha256` for dedup hashes · existing pgx + parser + transaction packages.

---

## File Structure

```
internal/
├── config/config.go                       # +HTTP port, SMS webhook secret
├── config/config_test.go                  # extend
├── db/migrations/0002_sms_dedup.sql       # add dedup_hash column + unique index
├── transaction/repo.go                    # +CreateIfAbsent
├── transaction/repo_test.go               # extend with dedup test
├── http/server.go                         # http.Server lifecycle + routes
├── http/sms.go                            # POST /webhooks/sms handler
├── http/sms_test.go                       # httptest end-to-end
cmd/kosha/main.go                          # run HTTP server concurrently with bot
docker-compose.yml                         # expose HTTP port + new envs
.env.example                               # add HTTP_PORT + SMS_WEBHOOK_SECRET
```

Boundary rules:
- `http` depends on `parser`, `transaction`, `config` — never the reverse.
- `transaction.Repo` knows how to dedupe but doesn't care about SMS.
- `parser.Parse` is unchanged — SMS context is conveyed via the user-text prefix only.

---

## Task 1: Schema migration for SMS dedup

**Files:**
- Create: `internal/db/migrations/0002_sms_dedup.sql`

The migration is idempotent (uses `IF NOT EXISTS` style or the equivalent for `ALTER TABLE … ADD COLUMN IF NOT EXISTS` — Postgres 9.6+).

- [ ] **Step 1: Create the SQL file**

`internal/db/migrations/0002_sms_dedup.sql`:
```sql
ALTER TABLE transactions
    ADD COLUMN IF NOT EXISTS dedup_hash TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS transactions_dedup_hash_uidx
    ON transactions (dedup_hash)
    WHERE dedup_hash IS NOT NULL;
```

- [ ] **Step 2: Build to confirm embed.FS picks it up**

```bash
cd /Users/rishabh/projects/pfin
go build ./...
```
No errors expected. The migration only applies at runtime, but `go build` confirms nothing else broke.

- [ ] **Step 3: Commit**

```bash
git add internal/db/migrations
git commit -m "feat(db): migration adding nullable unique dedup_hash to transactions"
```

---

## Task 2: Repository `CreateIfAbsent` with dedup

**Files:**
- Modify: `internal/transaction/repo.go`
- Modify: `internal/transaction/repo_test.go`

`CreateIfAbsent(ctx, tx, dedupHash)` inserts if the hash is new, otherwise returns the existing row's ID. Returns `(id int64, created bool, err error)`.

- [ ] **Step 1: Extend the integration test**

Append to `internal/transaction/repo_test.go`:
```go
func TestRepo_CreateIfAbsent_DedupsByHash(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	tx := Transaction{
		Amount:     12345,
		Direction:  Debit,
		Category:   "food",
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		Note:       "dedup test",
		Source:     SourceSMS,
	}

	id1, created1, err := repo.CreateIfAbsent(ctx, tx, "hash-abc")
	if err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if !created1 || id1 == 0 {
		t.Fatalf("first should create: created=%v id=%d", created1, id1)
	}

	id2, created2, err := repo.CreateIfAbsent(ctx, tx, "hash-abc")
	if err != nil {
		t.Fatalf("second insert: %v", err)
	}
	if created2 {
		t.Errorf("second should not create")
	}
	if id2 != id1 {
		t.Errorf("dedup returned id=%d, want %d", id2, id1)
	}

	list, err := repo.RecentByUser(ctx, 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("len(list) = %d, want 1 (dedup failed)", len(list))
	}
}

func TestRepo_CreateIfAbsent_EmptyHashFallsBackToCreate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	tx := Transaction{
		Amount: 100, Direction: Debit, Category: "food",
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		Source:     SourceSMS,
	}

	id1, c1, err := repo.CreateIfAbsent(ctx, tx, "")
	if err != nil || !c1 || id1 == 0 {
		t.Fatalf("first: id=%d created=%v err=%v", id1, c1, err)
	}
	id2, c2, err := repo.CreateIfAbsent(ctx, tx, "")
	if err != nil || !c2 || id2 == id1 {
		t.Fatalf("second with empty hash should create new row, got id=%d created=%v err=%v", id2, c2, err)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/transaction/... -timeout 180s
```
Expected: undefined `CreateIfAbsent` — fail.

- [ ] **Step 3: Implement `CreateIfAbsent`**

Append to `internal/transaction/repo.go`:
```go
func (r *Repo) CreateIfAbsent(ctx context.Context, t Transaction, dedupHash string) (int64, bool, error) {
	t.Category = category.Normalize(t.Category)
	if err := t.Validate(); err != nil {
		return 0, false, fmt.Errorf("validate: %w", err)
	}

	if dedupHash == "" {
		id, err := r.Create(ctx, t)
		return id, err == nil, err
	}

	const q = `
		INSERT INTO transactions (amount_paise, direction, category, occurred_at, note, source, dedup_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (dedup_hash) WHERE dedup_hash IS NOT NULL DO NOTHING
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		t.Amount, string(t.Direction), t.Category, t.OccurredAt, t.Note, string(t.Source), dedupHash,
	).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	// pgx returns ErrNoRows on a no-op upsert
	if errors.Is(err, pgx.ErrNoRows) {
		const sel = `SELECT id FROM transactions WHERE dedup_hash = $1`
		if err := r.pool.QueryRow(ctx, sel, dedupHash).Scan(&id); err != nil {
			return 0, false, fmt.Errorf("lookup existing: %w", err)
		}
		return id, false, nil
	}
	return 0, false, fmt.Errorf("insert: %w", err)
}
```

Add to the imports at the top of `repo.go`:
```go
	"errors"

	"github.com/jackc/pgx/v5"
```

Make sure `pgx` is required (it already is, transitively via pgxpool — `go mod tidy` will pull the direct dependency if not already required).

- [ ] **Step 4: Run, confirm pass**

```bash
go test ./internal/transaction/... -v -timeout 180s
```
All four tests (Validate + CreateAndList + the two new dedup tests) PASS.

- [ ] **Step 5: Tidy + build**

```bash
go mod tidy
go build ./...
```

- [ ] **Step 6: Commit**

```bash
git add internal/transaction go.mod go.sum
git commit -m "feat(transaction): CreateIfAbsent with dedup_hash idempotency"
```

---

## Task 3: Config — HTTP port + SMS webhook secret

**Files:**
- Modify: `internal/config/config.go`
- Modify: `internal/config/config_test.go`
- Modify: `.env.example`

- [ ] **Step 1: Extend tests**

Append to `internal/config/config_test.go`:
```go
func TestLoad_HTTPDefaults(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "abc")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("SMS_WEBHOOK_SECRET", "shh")

	c, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.HTTPPort != "8080" {
		t.Errorf("HTTPPort default = %q, want 8080", c.HTTPPort)
	}
	if c.SMSWebhookSecret != "shh" {
		t.Errorf("SMSWebhookSecret = %q, want shh", c.SMSWebhookSecret)
	}
}

func TestLoad_MissingSMSSecret(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "abc")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("SMS_WEBHOOK_SECRET", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for missing SMS_WEBHOOK_SECRET")
	}
}
```

- [ ] **Step 2: Update existing tests that don't set the new env**

In `TestLoad_HappyPath` and `TestLoad_LLMDefaults`, add:
```go
	t.Setenv("SMS_WEBHOOK_SECRET", "shh")
```
(otherwise `Load()` will newly fail on the missing secret.)

In `TestLoad_MissingOpenRouterKey`, it already expects an error, so add `t.Setenv("SMS_WEBHOOK_SECRET", "shh")` so the test still triggers on the right missing var.

- [ ] **Step 3: Run, confirm fail**

```bash
go test ./internal/config/...
```
Expected: new fields missing — fail.

- [ ] **Step 4: Extend `Config` struct**

Add fields:
```go
	HTTPPort         string
	SMSWebhookSecret string
```

In `Load()`, before `return c, nil`, append:
```go
	c.HTTPPort = orDefault(os.Getenv("HTTP_PORT"), "8080")
	c.SMSWebhookSecret = os.Getenv("SMS_WEBHOOK_SECRET")
	if c.SMSWebhookSecret == "" {
		return c, fmt.Errorf("SMS_WEBHOOK_SECRET is required")
	}
```

- [ ] **Step 5: Run, confirm pass**

```bash
go test ./internal/config/... -v
```

- [ ] **Step 6: Update `.env.example`**

Append:
```
# HTTP server
HTTP_PORT=8080
SMS_WEBHOOK_SECRET=replace_with_a_long_random_string
```

- [ ] **Step 7: Commit**

```bash
git add internal/config .env.example
git commit -m "feat(config): HTTP port + SMS webhook secret"
```

---

## Task 4: SMS webhook handler

**Files:**
- Create: `internal/http/server.go`
- Create: `internal/http/sms.go`
- Create: `internal/http/sms_test.go`

### Design

- Endpoint: `POST /webhooks/sms`
- Required header: `X-Kosha-Secret: <secret>` — constant-time compared
- JSON body shape:
  ```json
  {"from":"VK-HDFCBK","text":"INR 500.00 debited …","received_at":"2026-05-17T10:00:00+05:30"}
  ```
- `received_at` is optional — if absent, server clock is used
- Server computes `dedup_hash = sha256(from + "|" + text)` hex; stable across retries
- Sends `from + ": " + text` to the parser as the user message
- On `ResultRecord` → `repo.CreateIfAbsent(ctx, tx, hash)` → 200 with `{"status":"recorded","id":N,"deduped":bool}`
- On `ResultQuery` or `ResultUnknown` → 200 with `{"status":"ignored","reason":"…"}` (so the forwarder app doesn't keep retrying)
- On parser/LLM error → 502 with `{"error":"…"}`

### Implementation

- [ ] **Step 1: Create `internal/http/sms_test.go`**

```go
package http

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/parser"
	"github.com/rishabh/kosha/internal/transaction"
)

type fakeRepo struct {
	created []transaction.Transaction
	hashes  []string
}

func (f *fakeRepo) CreateIfAbsent(ctx context.Context, t transaction.Transaction, hash string) (int64, bool, error) {
	for i, h := range f.hashes {
		if h == hash && hash != "" {
			return int64(i + 1), false, nil
		}
	}
	f.created = append(f.created, t)
	f.hashes = append(f.hashes, hash)
	return int64(len(f.created)), true, nil
}

type fakeParser struct {
	res parser.Result
	err error
	last string
}

func (f *fakeParser) Parse(ctx context.Context, text string, now time.Time) (parser.Result, error) {
	f.last = text
	return f.res, f.err
}

func recordParser() *fakeParser {
	return &fakeParser{res: parser.Result{
		Kind: parser.ResultRecord,
		Tx: transaction.Transaction{
			Amount: 50000, Direction: transaction.Debit, Category: "shopping",
			OccurredAt: time.Now().UTC(), Source: transaction.SourceTelegram,
		},
	}}
}

func newReq(t *testing.T, body any, secret string) *http.Request {
	t.Helper()
	buf, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/webhooks/sms", bytes.NewReader(buf))
	r.Header.Set("Content-Type", "application/json")
	if secret != "" {
		r.Header.Set("X-Kosha-Secret", secret)
	}
	return r
}

func TestSMSHandler_Recorded(t *testing.T) {
	repo := &fakeRepo{}
	p := recordParser()
	h := NewSMSHandler(repo, p, "topsecret")

	req := newReq(t, map[string]any{
		"from": "VK-HDFCBK",
		"text": "INR 500.00 debited from A/c XX1234",
	}, "topsecret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if len(repo.created) != 1 {
		t.Fatalf("created = %d, want 1", len(repo.created))
	}
	if repo.created[0].Source != transaction.SourceSMS {
		t.Errorf("source = %s, want sms", repo.created[0].Source)
	}
	if p.last == "" || !contains(p.last, "VK-HDFCBK") {
		t.Errorf("parser text didn't carry sender: %q", p.last)
	}

	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["status"] != "recorded" {
		t.Errorf("status = %v, want recorded", resp["status"])
	}
}

func TestSMSHandler_Deduped(t *testing.T) {
	repo := &fakeRepo{}
	p := recordParser()
	h := NewSMSHandler(repo, p, "topsecret")

	body := map[string]any{"from": "VK-HDFCBK", "text": "INR 500.00 debited from A/c XX1234"}
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newReq(t, body, "topsecret"))
		if w.Code != 200 {
			t.Fatalf("iter %d: status = %d body=%s", i, w.Code, w.Body.String())
		}
	}
	if len(repo.created) != 1 {
		t.Errorf("created = %d, want 1 after dedup", len(repo.created))
	}
}

func TestSMSHandler_WrongSecret(t *testing.T) {
	h := NewSMSHandler(&fakeRepo{}, recordParser(), "topsecret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, newReq(t, map[string]any{"from": "x", "text": "y"}, "wrong"))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestSMSHandler_MissingSecret(t *testing.T) {
	h := NewSMSHandler(&fakeRepo{}, recordParser(), "topsecret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, newReq(t, map[string]any{"from": "x", "text": "y"}, ""))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestSMSHandler_IgnoredUnknown(t *testing.T) {
	p := &fakeParser{res: parser.Result{Kind: parser.ResultUnknown, Reason: "no amount"}}
	repo := &fakeRepo{}
	h := NewSMSHandler(repo, p, "topsecret")

	w := httptest.NewRecorder()
	h.ServeHTTP(w, newReq(t, map[string]any{"from": "PROMO", "text": "BUY NOW 50% OFF"}, "topsecret"))
	if w.Code != 200 {
		t.Fatalf("status = %d", w.Code)
	}
	if len(repo.created) != 0 {
		t.Errorf("created = %d, want 0", len(repo.created))
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["status"] != "ignored" {
		t.Errorf("status = %v, want ignored", resp["status"])
	}
}

func TestSMSHandler_RejectsNonPOST(t *testing.T) {
	h := NewSMSHandler(&fakeRepo{}, recordParser(), "topsecret")
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/webhooks/sms", nil)
	r.Header.Set("X-Kosha-Secret", "topsecret")
	h.ServeHTTP(w, r)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", w.Code)
	}
}

func TestSMSHandler_RejectsBadJSON(t *testing.T) {
	h := NewSMSHandler(&fakeRepo{}, recordParser(), "topsecret")
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/webhooks/sms", bytes.NewReader([]byte("not json")))
	r.Header.Set("X-Kosha-Secret", "topsecret")
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && bytesContains([]byte(s), []byte(sub))
}
func bytesContains(b, sub []byte) bool { return bytes.Contains(b, sub) }
```

- [ ] **Step 2: Run, confirm fail**

```bash
go test ./internal/http/...
```

- [ ] **Step 3: Implement `internal/http/sms.go`**

```go
package http

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/parser"
	"github.com/rishabh/kosha/internal/transaction"
)

type SMSRepo interface {
	CreateIfAbsent(ctx context.Context, t transaction.Transaction, dedupHash string) (int64, bool, error)
}

type SMSParser interface {
	Parse(ctx context.Context, text string, now time.Time) (parser.Result, error)
}

type SMSHandler struct {
	repo   SMSRepo
	parser SMSParser
	secret string
}

func NewSMSHandler(repo SMSRepo, p SMSParser, secret string) *SMSHandler {
	return &SMSHandler{repo: repo, parser: p, secret: secret}
}

type smsRequest struct {
	From       string `json:"from"`
	Text       string `json:"text"`
	ReceivedAt string `json:"received_at"`
}

type smsResponse struct {
	Status  string `json:"status"`
	ID      int64  `json:"id,omitempty"`
	Deduped bool   `json:"deduped,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

func (h *SMSHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !h.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	var req smsRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		http.Error(w, "text required", http.StatusBadRequest)
		return
	}

	now := time.Now()
	if req.ReceivedAt != "" {
		if t, err := time.Parse(time.RFC3339, req.ReceivedAt); err == nil {
			now = t
		}
	}

	dedupHash := smsHash(req.From, req.Text)

	res, err := h.parser.Parse(r.Context(), formatSMSForParser(req.From, req.Text), now)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, smsResponse{Status: "error", Reason: err.Error()})
		return
	}

	switch res.Kind {
	case parser.ResultRecord:
		tx := res.Tx
		tx.Source = transaction.SourceSMS
		id, created, err := h.repo.CreateIfAbsent(r.Context(), tx, dedupHash)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, smsResponse{Status: "error", Reason: err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, smsResponse{Status: "recorded", ID: id, Deduped: !created})
	case parser.ResultQuery:
		writeJSON(w, http.StatusOK, smsResponse{Status: "ignored", Reason: "query-like SMS not actionable"})
	default:
		reason := res.Reason
		if reason == "" {
			reason = "not a transaction"
		}
		writeJSON(w, http.StatusOK, smsResponse{Status: "ignored", Reason: reason})
	}
}

func (h *SMSHandler) authorized(r *http.Request) bool {
	got := r.Header.Get("X-Kosha-Secret")
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(h.secret)) == 1
}

func smsHash(from, text string) string {
	sum := sha256.Sum256([]byte(from + "|" + text))
	return hex.EncodeToString(sum[:])
}

func formatSMSForParser(from, text string) string {
	if from == "" {
		return "Bank SMS: " + text
	}
	return fmt.Sprintf("Bank SMS from %s: %s", from, text)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
```

- [ ] **Step 4: Implement `internal/http/server.go`** (server lifecycle)

```go
package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

type Server struct {
	srv *http.Server
	log *slog.Logger
}

func NewServer(addr string, sms *SMSHandler, log *slog.Logger) *Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	mux.Handle("POST /webhooks/sms", sms)

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return &Server{srv: srv, log: log}
}

func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		s.log.Info("http server listening", "addr", s.srv.Addr)
		err := s.srv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}
```

Note: the `mux.Handle("POST /webhooks/sms", …)` syntax is Go 1.22+ method-aware routing. Confirmed available on Go 1.25.

- [ ] **Step 5: Run, confirm pass**

```bash
go test ./internal/http/... -v
```
All 7 tests PASS.

- [ ] **Step 6: Full suite + build**

```bash
go build ./...
go test ./... -timeout 180s
```

- [ ] **Step 7: Commit**

```bash
git add internal/http
git commit -m "feat(http): SMS webhook with shared-secret auth, dedup, parser routing"
```

---

## Task 5: Wire HTTP server in `main.go`

**Files:**
- Modify: `cmd/kosha/main.go`

Run the HTTP server concurrently with the Telegram bot. If either fails, cancel the shared context so the other shuts down too.

- [ ] **Step 1: Patch `cmd/kosha/main.go`**

Add to the imports (alongside existing ones):
```go
	"errors"
	"sync"

	khttp "github.com/rishabh/kosha/internal/http"
```
The `khttp` alias avoids shadowing `net/http` if it ever gets used here. We don't currently import `net/http` in main, but the alias makes intent clear.

Replace the existing `log.Info("kosha starting")` + bot.Run block with concurrent run:
```go
	smsHandler := khttp.NewSMSHandler(repo, parser.New(llmClient, loc), cfg.SMSWebhookSecret)
	httpServer := khttp.NewServer(":"+cfg.HTTPPort, smsHandler, log)

	log.Info("kosha starting")

	var wg sync.WaitGroup
	wg.Add(2)

	var botErr, httpErr error
	go func() {
		defer wg.Done()
		defer cancel()
		botErr = bot.Run(ctx)
	}()
	go func() {
		defer wg.Done()
		defer cancel()
		httpErr = httpServer.Run(ctx)
	}()
	wg.Wait()

	if botErr != nil && !errors.Is(botErr, context.Canceled) {
		log.Error("bot run", "err", botErr)
	}
	if httpErr != nil && !errors.Is(httpErr, context.Canceled) {
		log.Error("http run", "err", httpErr)
	}
	log.Info("kosha stopped")
```

Remove the now-redundant earlier instantiation of `parser.New(llmClient, loc)` for the Telegram handler — instead, instantiate it once and reuse:
```go
	parserInst := parser.New(llmClient, loc)
	handler.SetParser(parserInst)
	smsHandler := khttp.NewSMSHandler(repo, parserInst, cfg.SMSWebhookSecret)
```

- [ ] **Step 2: Build**

```bash
go build ./...
```

- [ ] **Step 3: Full suite**

```bash
go test ./... -timeout 180s
```

- [ ] **Step 4: Commit**

```bash
git add cmd/kosha
git commit -m "feat(main): run Telegram bot and HTTP server concurrently"
```

---

## Task 6: docker-compose — expose port + envs

**Files:**
- Modify: `docker-compose.yml`

- [ ] **Step 1: Add port mapping and envs**

Under the `kosha` service in `docker-compose.yml`, add:

```yaml
    ports:
      - "${HTTP_PORT:-8080}:${HTTP_PORT:-8080}"
```

In the `environment:` block under `kosha`, add:
```yaml
      HTTP_PORT: ${HTTP_PORT:-8080}
      SMS_WEBHOOK_SECRET: ${SMS_WEBHOOK_SECRET}
      OPENROUTER_API_KEY: ${OPENROUTER_API_KEY}
      OPENROUTER_BASE_URL: ${OPENROUTER_BASE_URL:-https://openrouter.ai/api/v1}
      KOSHA_PARSER_MODEL: ${KOSHA_PARSER_MODEL:-anthropic/claude-haiku-4-5}
      KOSHA_REASONER_MODEL: ${KOSHA_REASONER_MODEL:-anthropic/claude-opus-4-7}
```

(The OpenRouter envs should already work via Plan 2, but if you didn't add them to compose yet, add them now — they're required for the binary to start.)

- [ ] **Step 2: Validate compose**

```bash
docker compose config > /dev/null && echo "ok"
```

- [ ] **Step 3: Commit**

```bash
git add docker-compose.yml
git commit -m "build(compose): expose HTTP port and forward LLM/SMS envs"
```

---

## Task 7: Final review + tag

- [ ] **Step 1: gofmt + vet + full suite**

```bash
gofmt -s -w .
go vet ./...
go test ./... -timeout 180s
```
All green, no diff, no warnings.

- [ ] **Step 2: Rebuild docker image**

```bash
docker build -t kosha:dev .
```

- [ ] **Step 3: Tag**

```bash
git tag -a v0.3.0-sms -m "Plan 3 complete: SMS webhook with dedup and shared-secret auth"
```

---

## Self-Review Notes

- **Spec coverage:** HTTP endpoint ✅, shared-secret auth ✅, parser routing ✅, dedup ✅, runs concurrently with bot ✅, exposed via compose ✅.
- **Out of scope:** TLS termination (handled by reverse proxy in deployment), rate limiting (single-user app), Android-side SMS Forwarder config (covered in Plan 9 install guide), webhook signing beyond a static secret.
- **Type consistency:** `parser.Result` and `parser.Parser` reused unchanged. `SMSRepo` interface narrows to just the dedup method — independent of `telegram.Repo`, which is fine.
- **Security note:** The shared secret is transmitted in a header. In production this MUST run behind HTTPS — covered in the Plan 9 install guide. For local-only testing the plaintext header is acceptable.
- **Idempotency:** Same `(from, text)` always produces the same hash → safe for the Android forwarder app to retry on flaky networks.
