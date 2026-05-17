package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/analytics"
	"github.com/rishabh/kosha/internal/asset"
	"github.com/rishabh/kosha/internal/goal"
	"github.com/rishabh/kosha/internal/transaction"
)

type fakeAnalytics struct {
	spending map[string]float64
	cashflow []analytics.MonthCashFlow
	netWorth float64
}

func (f *fakeAnalytics) SpendingByCategory(ctx context.Context, m time.Time) (map[string]float64, error) {
	return f.spending, nil
}
func (f *fakeAnalytics) CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]analytics.MonthCashFlow, error) {
	return f.cashflow, nil
}
func (f *fakeAnalytics) NetWorth(ctx context.Context) (float64, error) { return f.netWorth, nil }

type fakeTxRepo struct{ rows []transaction.Transaction }

func (f *fakeTxRepo) RecentByUser(ctx context.Context, limit int) ([]transaction.Transaction, error) {
	return f.rows, nil
}

type fakeAssetRepo struct {
	active    []asset.Asset
	breakdown map[string]float64
}

func (f *fakeAssetRepo) ListActive(ctx context.Context) ([]asset.Asset, error) { return f.active, nil }
func (f *fakeAssetRepo) PortfolioBreakdown(ctx context.Context) (map[string]float64, error) {
	return f.breakdown, nil
}

type fakeGoalRepo struct{ g *goal.Goal }

func (f *fakeGoalRepo) GetActive(ctx context.Context) (*goal.Goal, error) { return f.g, nil }

func newSrv(t *testing.T) *Server {
	t.Helper()
	s, err := New(Options{
		User:     "u",
		Password: "p",
		Loc:      time.UTC,
		Analytics: &fakeAnalytics{
			spending: map[string]float64{"food": 1000},
			cashflow: []analytics.MonthCashFlow{{
				Month: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), CreditsRupees: 50000, DebitsRupees: 1000,
			}},
			netWorth: 250000,
		},
		Transactions: &fakeTxRepo{rows: []transaction.Transaction{
			{ID: 1, Amount: 50000, Direction: transaction.Debit, Category: "food",
				OccurredAt: time.Date(2026, 5, 17, 12, 0, 0, 0, time.UTC), Note: "lunch", Source: transaction.SourceTelegram},
		}},
		Assets: &fakeAssetRepo{
			active:    []asset.Asset{{ID: 1, Kind: asset.MutualFund, Name: "Axis", Quantity: 12.34}},
			breakdown: map[string]float64{"mutual_fund": 6170, "property": 50000},
		},
		Goals: &fakeGoalRepo{g: &goal.Goal{Kind: goal.MonthlySavings, TargetPaise: 2_000_000, Description: "save 20k"}},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return s
}

func TestServer_AuthRequired(t *testing.T) {
	s := newSrv(t)
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
	if w.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("missing WWW-Authenticate header")
	}
}

func TestServer_WrongPassword(t *testing.T) {
	s := newSrv(t)
	r := httptest.NewRequest("GET", "/", nil)
	r.SetBasicAuth("u", "wrong")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestServer_Home(t *testing.T) {
	s := newSrv(t)
	r := httptest.NewRequest("GET", "/", nil)
	r.SetBasicAuth("u", "p")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{"Kosha", "Net worth", "₹250000", "₹1000", "monthly_savings"} {
		if !strings.Contains(body, want) {
			t.Errorf("home missing %q", want)
		}
	}
}

func TestServer_Transactions(t *testing.T) {
	s := newSrv(t)
	r := httptest.NewRequest("GET", "/transactions", nil)
	r.SetBasicAuth("u", "p")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "lunch") || !strings.Contains(w.Body.String(), "food") {
		t.Errorf("transactions page missing rows: %s", w.Body.String())
	}
}

func TestServer_Portfolio(t *testing.T) {
	s := newSrv(t)
	r := httptest.NewRequest("GET", "/portfolio", nil)
	r.SetBasicAuth("u", "p")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status = %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"Portfolio", "mutual_fund", "₹6170", "Axis"} {
		if !strings.Contains(body, want) {
			t.Errorf("portfolio missing %q", want)
		}
	}
}
