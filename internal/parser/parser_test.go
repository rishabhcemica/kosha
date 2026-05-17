package parser

import (
	"context"
	"strings"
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
	return strings.Contains(s, sub)
}
