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
	out, err := a.Answer(context.Background(), "How much did I spend on food?", snap)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if out != f.resp.Content {
		t.Errorf("out = %q, want %q", out, f.resp.Content)
	}
	if !strings.Contains(f.last.User, "How much did I spend on food?") {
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
	if out != f.resp.Content {
		t.Errorf("out = %q, want %q", out, f.resp.Content)
	}
	if f.last.System == "" {
		t.Errorf("LLM not called (system prompt empty)")
	}
}
