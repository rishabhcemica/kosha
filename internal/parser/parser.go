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

// LLMClient is the interface the parser depends on.
type LLMClient interface {
	Complete(ctx context.Context, req llm.Request) (llm.Response, error)
}

// Parser converts free-form text into structured transactions via an LLM.
type Parser struct {
	llm LLMClient
	loc *time.Location
}

// New returns a Parser. loc defaults to UTC if nil.
func New(c LLMClient, loc *time.Location) *Parser {
	if loc == nil {
		loc = time.UTC
	}
	return &Parser{llm: c, loc: loc}
}

// ResultKind indicates what the parser found.
type ResultKind int

const (
	ResultUnknown ResultKind = iota
	ResultRecord
	ResultQuery
)

// Result holds the outcome of a Parse call.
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

// Parse sends text to the LLM and returns a structured Result.
func (p *Parser) Parse(ctx context.Context, text string, now time.Time) (Result, error) {
	system := buildSystemPrompt()
	user := fmt.Sprintf("Current date and time: %s\nUser message: %s",
		now.In(p.loc).Format("2006-01-02T15:04:05-07:00"), text)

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
		// fall through to validation below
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
  "category": <one of the allowed categories>,
  "occurred_at": <RFC3339 timestamp, infer from context>,
  "note": <short description, may be empty string>,
  "reason": <non-empty only when intent="unknown", explain why>
}

Allowed categories: ` + cats + `

Rules:
- Use the current date/time provided in the user message to resolve relative phrases like "yesterday" or "last week".
- If the message is a spending/income record, set intent="record".
- If the message asks about past spending or balances, set intent="query".
- If you cannot extract a clear financial transaction, set intent="unknown" and explain in "reason".
- Amount must be in INR (rupees). Do not include currency symbols.
- direction is "debit" for expenses/outgoing, "credit" for income/incoming.`
}
