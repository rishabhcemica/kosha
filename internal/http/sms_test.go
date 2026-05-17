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
	res  parser.Result
	err  error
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
	if !contains(p.last, "VK-HDFCBK") {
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
	h.ServeHTTP(w, newReq(t, map[string]any{"from": "x", "text": "hello"}, "topsecret"))
	if w.Code != 200 {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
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
