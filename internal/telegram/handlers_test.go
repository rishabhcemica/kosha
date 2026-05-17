package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/parser"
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
