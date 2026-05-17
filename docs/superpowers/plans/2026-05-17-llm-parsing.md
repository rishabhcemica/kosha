# Kosha — Plan 2: LLM Parsing

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn any free-form Telegram message ("spent 800 on medicines yesterday") into a structured Transaction via OpenRouter, without needing slash commands.

**Architecture:** A small `internal/llm` package wraps the OpenRouter HTTP API (OpenAI-compatible). A separate `internal/parser` package turns user text + the current date into a `ParseResult` using a strict JSON-schema prompt. The bot routes non-slash messages through the parser; slash commands still work unchanged.

**Tech Stack:** stdlib `net/http` · `encoding/json` · existing pgx/telegram libs · OpenRouter (model env-configurable, default `anthropic/claude-haiku-4-5`).

---

## File Structure

```
internal/
├── config/config.go                   # extend with OpenRouter fields
├── config/config_test.go              # extend
├── llm/client.go                      # OpenRouter HTTP client
├── llm/client_test.go                 # httptest-driven unit tests
├── parser/parser.go                   # transaction parser using llm.Client
├── parser/parser_test.go              # parser with fake llm client
├── telegram/handlers.go               # add HandleFreeform
├── telegram/handlers_test.go          # extend with parser tests
├── telegram/bot.go                    # dispatch non-slash → freeform
cmd/kosha/main.go                      # wire llm client + parser
```

Boundary rules:
- `llm` knows nothing about transactions — just chat completions
- `parser` depends on `llm`, `transaction`, and `category` — produces a `ParseResult` (never persists)
- `telegram` depends on `parser` for freeform; `telegram` is the only place that persists

---

## Task 1: Extend config for OpenRouter

**Files:**
- Modify: `internal/config/config.go`
- Modify: `internal/config/config_test.go`
- Modify: `.env.example`

- [ ] **Step 1: Extend the test**

Append to `internal/config/config_test.go`:
```go
func TestLoad_LLMDefaults(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "abc")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-xxx")

	c, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.OpenRouterAPIKey != "sk-or-xxx" {
		t.Errorf("api key not set")
	}
	if c.ParserModel != "anthropic/claude-haiku-4-5" {
		t.Errorf("parser model default = %q, want anthropic/claude-haiku-4-5", c.ParserModel)
	}
	if c.ReasonerModel != "anthropic/claude-opus-4-7" {
		t.Errorf("reasoner model default = %q, want anthropic/claude-opus-4-7", c.ReasonerModel)
	}
	if c.OpenRouterBaseURL != "https://openrouter.ai/api/v1" {
		t.Errorf("base url default wrong: %q", c.OpenRouterBaseURL)
	}
}

func TestLoad_MissingOpenRouterKey(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "abc")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")
	t.Setenv("OPENROUTER_API_KEY", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for missing OPENROUTER_API_KEY")
	}
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./internal/config/...`
Expected: FAIL — fields don't exist.

- [ ] **Step 3: Extend `Config` struct and `Load`**

In `internal/config/config.go`, add fields to the struct:
```go
	OpenRouterAPIKey  string
	OpenRouterBaseURL string
	ParserModel       string
	ReasonerModel     string
```

Inside `Load()`, after the existing Postgres validation loop and before `return c, nil`, append:
```go
	c.OpenRouterAPIKey = os.Getenv("OPENROUTER_API_KEY")
	if c.OpenRouterAPIKey == "" {
		return c, fmt.Errorf("OPENROUTER_API_KEY is required")
	}
	c.OpenRouterBaseURL = orDefault(os.Getenv("OPENROUTER_BASE_URL"), "https://openrouter.ai/api/v1")
	c.ParserModel = orDefault(os.Getenv("KOSHA_PARSER_MODEL"), "anthropic/claude-haiku-4-5")
	c.ReasonerModel = orDefault(os.Getenv("KOSHA_REASONER_MODEL"), "anthropic/claude-opus-4-7")
```

- [ ] **Step 4: Run, confirm pass**

Run: `go test ./internal/config/... -v`
Expected: all tests PASS (including the original two).

- [ ] **Step 5: Update `.env.example`**

Append to `.env.example`:
```
# LLM (OpenRouter)
OPENROUTER_API_KEY=replace_with_openrouter_key
OPENROUTER_BASE_URL=https://openrouter.ai/api/v1
KOSHA_PARSER_MODEL=anthropic/claude-haiku-4-5
KOSHA_REASONER_MODEL=anthropic/claude-opus-4-7
```

- [ ] **Step 6: Commit**

```bash
git add internal/config .env.example
git commit -m "feat(config): add OpenRouter API key + model selection envs"
```

---

## Task 2: LLM client (OpenRouter, OpenAI-compatible)

**Files:**
- Create: `internal/llm/client.go`
- Test: `internal/llm/client_test.go`

OpenRouter's chat endpoint is OpenAI-compatible: `POST {base}/chat/completions` with `{"model","messages":[…],"response_format":{…}}`. We pass `response_format: {"type":"json_object"}` to force JSON. Auth header: `Authorization: Bearer <key>`.

- [ ] **Step 1: Write the failing test**

Create `internal/llm/client_test.go`:
```go
package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient_Complete_HappyPath(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %q, want /chat/completions", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("auth header = %q, want Bearer test-key", got)
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)

		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "{\"ok\":true}"}}]
		}`))
	}))
	defer srv.Close()

	c := NewClient(Options{BaseURL: srv.URL, APIKey: "test-key", Model: "anthropic/claude-haiku-4-5"})

	resp, err := c.Complete(context.Background(), Request{
		System: "be terse",
		User:   "ping",
		JSON:   true,
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if resp.Content != `{"ok":true}` {
		t.Errorf("content = %q, want json string", resp.Content)
	}

	if gotBody["model"] != "anthropic/claude-haiku-4-5" {
		t.Errorf("model not forwarded: %v", gotBody["model"])
	}
	rf, ok := gotBody["response_format"].(map[string]any)
	if !ok || rf["type"] != "json_object" {
		t.Errorf("response_format missing/incorrect: %v", gotBody["response_format"])
	}
	msgs, _ := gotBody["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(msgs))
	}
}

func TestClient_Complete_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewClient(Options{BaseURL: srv.URL, APIKey: "k", Model: "x"})
	_, err := c.Complete(context.Background(), Request{User: "hi"})
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("expected 500 error, got %v", err)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./internal/llm/...`
Expected: package missing — fail.

- [ ] **Step 3: Implement `internal/llm/client.go`**

```go
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Options struct {
	BaseURL string
	APIKey  string
	Model   string
	HTTP    *http.Client
}

type Client struct {
	baseURL string
	apiKey  string
	model   string
	http    *http.Client
}

func NewClient(opts Options) *Client {
	c := &Client{
		baseURL: opts.BaseURL,
		apiKey:  opts.APIKey,
		model:   opts.Model,
		http:    opts.HTTP,
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 30 * time.Second}
	}
	return c
}

type Request struct {
	System string
	User   string
	JSON   bool
}

type Response struct {
	Content string
}

type chatRequest struct {
	Model          string         `json:"model"`
	Messages       []chatMessage  `json:"messages"`
	ResponseFormat map[string]any `json:"response_format,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) Complete(ctx context.Context, req Request) (Response, error) {
	body := chatRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: req.System},
			{Role: "user", Content: req.User},
		},
	}
	if req.JSON {
		body.ResponseFormat = map[string]any{"type": "json_object"}
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return Response{}, fmt.Errorf("marshal: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/chat/completions", bytes.NewReader(buf))
	if err != nil {
		return Response{}, fmt.Errorf("new request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("http do: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode >= 400 {
		return Response{}, fmt.Errorf("openrouter %d: %s", resp.StatusCode, string(raw))
	}

	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("unmarshal response: %w", err)
	}
	if parsed.Error != nil {
		return Response{}, fmt.Errorf("openrouter error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return Response{}, fmt.Errorf("no choices in response")
	}
	return Response{Content: parsed.Choices[0].Message.Content}, nil
}
```

- [ ] **Step 4: Run, confirm pass**

Run: `go test ./internal/llm/... -v`
Expected: both tests PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/llm
git commit -m "feat(llm): OpenRouter chat client with json mode"
```

---

## Task 3: Transaction parser

**Files:**
- Create: `internal/parser/parser.go`
- Test: `internal/parser/parser_test.go`

This is the brains. It builds a tight prompt that names the canonical categories, gives the current date for relative phrases ("yesterday"), and asks for JSON matching a strict schema. It validates the result and returns a `ParseResult` indicating success or a specific failure reason.

- [ ] **Step 1: Write the failing test**

Create `internal/parser/parser_test.go`:
```go
package parser

import (
	"context"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/llm"
	"github.com/rishabh/kosha/internal/transaction"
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

func TestParse_Spend(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: `{
		"intent": "record",
		"amount_rupees": 800,
		"direction": "debit",
		"category": "medical",
		"occurred_at": "2026-05-16T10:00:00+05:30",
		"note": "medicines"
	}`}}
	p := New(f, time.UTC)
	now := time.Date(2026, 5, 17, 9, 0, 0, 0, time.UTC)

	res, err := p.Parse(context.Background(), "spent 800 on medicines yesterday", now)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if res.Kind != ResultRecord {
		t.Fatalf("kind = %v, want record", res.Kind)
	}
	if res.Tx.Amount != 80000 {
		t.Errorf("amount = %d, want 80000", res.Tx.Amount)
	}
	if res.Tx.Direction != transaction.Debit {
		t.Errorf("direction = %s", res.Tx.Direction)
	}
	if res.Tx.Category != "medical" {
		t.Errorf("category = %s", res.Tx.Category)
	}
	if res.Tx.Note != "medicines" {
		t.Errorf("note = %q", res.Tx.Note)
	}
}

func TestParse_Unknown(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: `{"intent":"unknown","reason":"could not extract amount"}`}}
	p := New(f, time.UTC)

	res, err := p.Parse(context.Background(), "what's the weather", time.Now())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if res.Kind != ResultUnknown {
		t.Fatalf("kind = %v, want unknown", res.Kind)
	}
	if res.Reason == "" {
		t.Error("expected non-empty reason")
	}
}

func TestParse_Query(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: `{"intent":"query"}`}}
	p := New(f, time.UTC)

	res, _ := p.Parse(context.Background(), "how much on food this month?", time.Now())
	if res.Kind != ResultQuery {
		t.Errorf("kind = %v, want query", res.Kind)
	}
}

func TestParse_BadCategoryRejected(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: `{
		"intent":"record","amount_rupees":50,"direction":"debit",
		"category":"moonbeams","occurred_at":"2026-05-17T10:00:00Z","note":""
	}`}}
	p := New(f, time.UTC)
	res, err := p.Parse(context.Background(), "x", time.Now())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if res.Kind != ResultUnknown {
		t.Errorf("kind = %v, want unknown (bad category should be rejected)", res.Kind)
	}
}

func TestParse_BadJSON(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: `not json`}}
	p := New(f, time.UTC)
	res, _ := p.Parse(context.Background(), "x", time.Now())
	if res.Kind != ResultUnknown {
		t.Errorf("kind = %v, want unknown for bad json", res.Kind)
	}
}

func TestParse_PromptContainsContext(t *testing.T) {
	f := &fakeLLM{resp: llm.Response{Content: `{"intent":"unknown"}`}}
	p := New(f, time.UTC)
	now := time.Date(2026, 5, 17, 9, 0, 0, 0, time.UTC)
	_, _ = p.Parse(context.Background(), "spent 100", now)

	if !contains(f.last.System, "categories") {
		t.Error("system prompt missing categories list")
	}
	if !contains(f.last.User, "2026-05-17") {
		t.Errorf("user prompt missing current date: %q", f.last.User)
	}
	if !f.last.JSON {
		t.Error("expected JSON mode")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || (len(s) > 0 && indexOf(s, sub) >= 0))
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./internal/parser/...`
Expected: missing package — fail.

- [ ] **Step 3: Implement `internal/parser/parser.go`**

```go
package parser

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/category"
	"github.com/rishabh/kosha/internal/llm"
	"github.com/rishabh/kosha/internal/transaction"
)

type LLMClient interface {
	Complete(ctx context.Context, req llm.Request) (llm.Response, error)
}

type Parser struct {
	llm LLMClient
	loc *time.Location
}

func New(c LLMClient, loc *time.Location) *Parser {
	if loc == nil {
		loc = time.UTC
	}
	return &Parser{llm: c, loc: loc}
}

type ResultKind int

const (
	ResultUnknown ResultKind = iota
	ResultRecord
	ResultQuery
)

type Result struct {
	Kind   ResultKind
	Tx     transaction.Transaction
	Reason string
}

type rawResult struct {
	Intent       string  `json:"intent"`
	AmountRupees float64 `json:"amount_rupees"`
	Direction    string  `json:"direction"`
	Category     string  `json:"category"`
	OccurredAt   string  `json:"occurred_at"`
	Note         string  `json:"note"`
	Reason       string  `json:"reason"`
}

func (p *Parser) Parse(ctx context.Context, text string, now time.Time) (Result, error) {
	system := buildSystemPrompt()
	user := fmt.Sprintf("Current date and time: %s\nUser message: %s", now.In(p.loc).Format("2006-01-02T15:04:05-07:00"), text)

	resp, err := p.llm.Complete(ctx, llm.Request{System: system, User: user, JSON: true})
	if err != nil {
		return Result{}, fmt.Errorf("llm complete: %w", err)
	}

	var raw rawResult
	if err := json.Unmarshal([]byte(resp.Content), &raw); err != nil {
		return Result{Kind: ResultUnknown, Reason: "model returned non-JSON output"}, nil
	}

	switch strings.ToLower(raw.Intent) {
	case "query":
		return Result{Kind: ResultQuery}, nil
	case "record":
		// fall through
	default:
		reason := raw.Reason
		if reason == "" {
			reason = "could not understand the message as a transaction"
		}
		return Result{Kind: ResultUnknown, Reason: reason}, nil
	}

	if raw.AmountRupees <= 0 {
		return Result{Kind: ResultUnknown, Reason: "missing or non-positive amount"}, nil
	}
	dir := transaction.Direction(strings.ToLower(strings.TrimSpace(raw.Direction)))
	if dir != transaction.Debit && dir != transaction.Credit {
		return Result{Kind: ResultUnknown, Reason: fmt.Sprintf("invalid direction %q", raw.Direction)}, nil
	}
	cat := category.Normalize(raw.Category)
	if !category.Valid(cat) {
		return Result{Kind: ResultUnknown, Reason: fmt.Sprintf("unknown category %q", raw.Category)}, nil
	}
	occurred, err := time.Parse(time.RFC3339, raw.OccurredAt)
	if err != nil {
		occurred = now
	}

	tx := transaction.Transaction{
		Amount:     int64(raw.AmountRupees * 100),
		Direction:  dir,
		Category:   cat,
		OccurredAt: occurred,
		Note:       strings.TrimSpace(raw.Note),
		Source:     transaction.SourceTelegram,
	}
	if err := tx.Validate(); err != nil {
		return Result{Kind: ResultUnknown, Reason: err.Error()}, nil
	}
	return Result{Kind: ResultRecord, Tx: tx}, nil
}

func buildSystemPrompt() string {
	cats := strings.Join(category.All(), ", ")
	return `You convert one short user message into a JSON object describing a personal-finance event.

Output JSON only — no markdown, no commentary. The JSON shape MUST be exactly:
{
  "intent": "record" | "query" | "unknown",
  "amount_rupees": <number, INR, positive, only when intent="record">,
  "direction": "debit" | "credit",
  "category": <one of the allowed categories below>,
  "occurred_at": <ISO 8601 timestamp with timezone>,
  "note": <short free-text describing what the money was for>,
  "reason": <short string, only when intent="unknown">
}

Use intent="record" when the user is logging spending or income.
Use intent="query" when the user is asking a question about their finances (e.g. "how much did I spend on food this month").
Use intent="unknown" for anything else, or when the message is too ambiguous to extract an amount.

When the user says "yesterday" / "last Friday" / similar, resolve it to a concrete ISO date using the current date provided by the user message. If the user gives only a date (no clock time), use 12:00 local time.

The allowed categories are exactly: ` + cats + `.
Pick the single most specific category. If nothing fits, use "other".
Amounts are always in Indian Rupees (INR). Never include currency symbols in the JSON output.`
}
```

- [ ] **Step 4: Run, confirm pass**

Run: `go test ./internal/parser/... -v`
Expected: all six tests PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/parser
git commit -m "feat(parser): LLM-backed transaction parser with strict JSON schema"
```

---

## Task 4: Wire freeform handler into the bot

**Files:**
- Modify: `internal/telegram/handlers.go`
- Modify: `internal/telegram/handlers_test.go`
- Modify: `internal/telegram/bot.go`

- [ ] **Step 1: Extend the handler test**

Append to `internal/telegram/handlers_test.go`:
```go
type fakeParser struct {
	res parser.Result
	err error
}

func (f *fakeParser) Parse(ctx context.Context, text string, now time.Time) (parser.Result, error) {
	return f.res, f.err
}

func TestHandleFreeform_Record(t *testing.T) {
	repo := &fakeRepo{}
	p := &fakeParser{res: parser.Result{
		Kind: parser.ResultRecord,
		Tx: transaction.Transaction{
			Amount: 80000, Direction: transaction.Debit, Category: "medical",
			OccurredAt: time.Date(2026, 5, 16, 10, 0, 0, 0, time.UTC),
			Note:       "medicines", Source: transaction.SourceTelegram,
		},
	}}
	h := NewHandler(repo, time.UTC)
	h.SetParser(p)

	reply, err := h.HandleFreeform(context.Background(), "spent 800 on medicines yesterday")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(strings.ToLower(reply), "recorded") || !strings.Contains(reply, "₹800") {
		t.Errorf("reply = %q", reply)
	}
	if len(repo.created) != 1 {
		t.Fatalf("created = %d, want 1", len(repo.created))
	}
}

func TestHandleFreeform_Query(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo, time.UTC)
	h.SetParser(&fakeParser{res: parser.Result{Kind: parser.ResultQuery}})

	reply, _ := h.HandleFreeform(context.Background(), "how much on food this month?")
	if !strings.Contains(strings.ToLower(reply), "analysis") {
		t.Errorf("reply = %q, want analysis-deferred message", reply)
	}
	if len(repo.created) != 0 {
		t.Errorf("created = %d, want 0", len(repo.created))
	}
}

func TestHandleFreeform_Unknown(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo, time.UTC)
	h.SetParser(&fakeParser{res: parser.Result{Kind: parser.ResultUnknown, Reason: "missing amount"}})

	reply, _ := h.HandleFreeform(context.Background(), "??")
	if !strings.Contains(strings.ToLower(reply), "missing amount") {
		t.Errorf("reply = %q, want reason in reply", reply)
	}
}

func TestHandleFreeform_NoParserConfigured(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo, time.UTC)

	reply, _ := h.HandleFreeform(context.Background(), "spent 100 on food")
	if !strings.Contains(strings.ToLower(reply), "/spend") {
		t.Errorf("reply = %q, want slash-command fallback hint", reply)
	}
}
```

Also add to the imports at the top of `handlers_test.go`:
```go
	"github.com/rishabh/kosha/internal/parser"
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./internal/telegram/...`
Expected: undefined identifiers (`HandleFreeform`, `SetParser`, etc.) — fail.

- [ ] **Step 3: Extend `handlers.go`**

Add to the top of `internal/telegram/handlers.go` (alongside existing imports):
```go
	"github.com/rishabh/kosha/internal/parser"
```

Add a `Parser` interface, a field on `Handler`, and a setter:
```go
type Parser interface {
	Parse(ctx context.Context, text string, now time.Time) (parser.Result, error)
}

func (h *Handler) SetParser(p Parser) { h.parser = p }
```

Modify the `Handler` struct to add the parser field:
```go
type Handler struct {
	repo   Repo
	loc    *time.Location
	parser Parser
}
```

Add `HandleFreeform`:
```go
func (h *Handler) HandleFreeform(ctx context.Context, text string) (string, error) {
	if h.parser == nil {
		return "I can only understand slash commands right now. Try /spend 100 food snack or /help.", nil
	}
	res, err := h.parser.Parse(ctx, text, time.Now().In(h.loc))
	if err != nil {
		return "Sorry, my brain is unavailable right now. Try /spend or /list.", nil
	}
	switch res.Kind {
	case parser.ResultRecord:
		if _, err := h.repo.Create(ctx, res.Tx); err != nil {
			return "", fmt.Errorf("repo create: %w", err)
		}
		verb := "Spent"
		if res.Tx.Direction == transaction.Credit {
			verb = "Received"
		}
		return fmt.Sprintf("Recorded. %s ₹%.2f on %s (%s).",
			verb, float64(res.Tx.Amount)/100, res.Tx.Category, res.Tx.OccurredAt.In(h.loc).Format("02 Jan")), nil
	case parser.ResultQuery:
		return "Analysis features are coming in a later release. For now I can only record transactions.", nil
	default:
		reason := res.Reason
		if reason == "" {
			reason = "I couldn't parse that"
		}
		return reason + ". Try /spend 100 food snack — or /help.", nil
	}
}
```

- [ ] **Step 4: Update `bot.go` dispatch to route non-slash messages through `HandleFreeform`**

Replace the body of `dispatch` in `internal/telegram/bot.go`:
```go
func (b *Bot) dispatch(ctx context.Context, m *tgbotapi.Message) {
	text := strings.TrimSpace(m.Text)
	var reply string
	var err error
	if strings.HasPrefix(text, "/") {
		cmd, args := splitCommand(text)
		reply, err = b.handler.HandleCommand(ctx, cmd, args)
	} else if text != "" {
		reply, err = b.handler.HandleFreeform(ctx, text)
	} else {
		return
	}
	if err != nil {
		b.log.Error("handler error", "err", err)
		reply = "Sorry, something went wrong."
	}
	msg := tgbotapi.NewMessage(m.Chat.ID, reply)
	if _, err := b.api.Send(msg); err != nil {
		b.log.Error("send failed", "err", err)
	}
}
```

- [ ] **Step 5: Run all telegram tests, confirm pass**

Run: `go test ./internal/telegram/... -v`
Expected: all original + new tests PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/telegram
git commit -m "feat(telegram): route free-form messages through LLM parser"
```

---

## Task 5: Wire LLM client and parser in `main.go`

**Files:**
- Modify: `cmd/kosha/main.go`

- [ ] **Step 1: Add imports and construction**

Modify `cmd/kosha/main.go`. Add imports:
```go
	"github.com/rishabh/kosha/internal/llm"
	"github.com/rishabh/kosha/internal/parser"
```

After `handler := telegram.NewHandler(repo, loc)` and before `bot, err := telegram.NewBot(...)`, insert:
```go
	llmClient := llm.NewClient(llm.Options{
		BaseURL: cfg.OpenRouterBaseURL,
		APIKey:  cfg.OpenRouterAPIKey,
		Model:   cfg.ParserModel,
	})
	handler.SetParser(parser.New(llmClient, loc))
```

- [ ] **Step 2: Build to confirm wiring**

Run: `go build ./...`
Expected: no errors.

- [ ] **Step 3: Run full test suite**

Run: `go test ./... -timeout 180s`
Expected: all green.

- [ ] **Step 4: Commit**

```bash
git add cmd/kosha
git commit -m "feat(main): wire OpenRouter LLM client and parser into bot"
```

---

## Task 6: Final review

- [ ] **Step 1: gofmt + vet**

Run: `gofmt -s -w . && go vet ./...`
Expected: no diff, no warnings.

- [ ] **Step 2: Rebuild docker image to confirm new deps compile inside the container**

Run: `docker build -t kosha:dev .`
Expected: success.

- [ ] **Step 3: Tag milestone**

```bash
git tag -a v0.2.0-llm-parsing -m "Plan 2 complete: free-form Telegram messages parsed via OpenRouter"
```

---

## Self-Review Notes

- **Spec coverage:** Free-form text → Transaction via OpenRouter ✅. Configurable model via env ✅. Date resolution for relative phrases ✅. Query-vs-record-vs-unknown intent classification ✅. Failure mode (unknown) shows the reason to the user ✅.
- **Out of scope (deferred to later plans):** Actual `query` answering (Plan 6), SMS parsing (Plan 3), confidence thresholds and per-message cost telemetry.
- **Type consistency:** `parser.Result`, `parser.ResultKind` enum, `parser.Parser` and the `telegram.Parser` interface all use the same `Parse(ctx, text, now)` signature. The fake `LLMClient` and the real `llm.Client` both implement `Complete(ctx, llm.Request) (llm.Response, error)`.
- **Open assumption:** OpenRouter's JSON mode is honored by Claude Haiku in practice. If the model occasionally returns prose, the parser already falls back to `ResultUnknown` with a clear reason — graceful degradation, no crash.
