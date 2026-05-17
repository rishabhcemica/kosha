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

	body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, smsResponse{Status: "error", Reason: "cannot read body"})
		return
	}

	var req smsRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, smsResponse{Status: "error", Reason: "invalid JSON"})
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeJSON(w, http.StatusBadRequest, smsResponse{Status: "error", Reason: "text is required"})
		return
	}

	now := time.Now()
	if req.ReceivedAt != "" {
		if t, err := time.Parse(time.RFC3339, req.ReceivedAt); err == nil {
			now = t
		}
	}

	hash := smsHash(req.From, req.Text)
	prompt := formatSMSForParser(req.From, req.Text)

	res, err := h.parser.Parse(r.Context(), prompt, now)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, smsResponse{Status: "error", Reason: err.Error()})
		return
	}

	switch res.Kind {
	case parser.ResultRecord:
		tx := res.Tx
		tx.Source = transaction.SourceSMS
		id, deduped, err := h.repo.CreateIfAbsent(r.Context(), tx, hash)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, smsResponse{Status: "error", Reason: err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, smsResponse{Status: "recorded", ID: id, Deduped: !deduped})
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
