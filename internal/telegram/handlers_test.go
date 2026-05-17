package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/analyst"
	"github.com/rishabh/kosha/internal/analytics"
	"github.com/rishabh/kosha/internal/asset"
	"github.com/rishabh/kosha/internal/goal"
	"github.com/rishabh/kosha/internal/investment"
	"github.com/rishabh/kosha/internal/parser"
	"github.com/rishabh/kosha/internal/recurring"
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

// ---- investment / SIP fakes ----

type fakeInvestRepo struct {
	created []investment.Investment
	recent  []investment.Investment
}

func (f *fakeInvestRepo) Create(ctx context.Context, inv investment.Investment) (int64, error) {
	f.created = append(f.created, inv)
	return int64(len(f.created)), nil
}
func (f *fakeInvestRepo) Recent(ctx context.Context, limit int) ([]investment.Investment, error) {
	return f.recent, nil
}

type fakeRuleRepo struct {
	created []recurring.Rule
	active  []recurring.Rule
	stopped []int64
}

func (f *fakeRuleRepo) Create(ctx context.Context, rule recurring.Rule) (int64, error) {
	f.created = append(f.created, rule)
	return int64(len(f.created)), nil
}
func (f *fakeRuleRepo) ListActive(ctx context.Context) ([]recurring.Rule, error) {
	return f.active, nil
}
func (f *fakeRuleRepo) Deactivate(ctx context.Context, id int64) error {
	f.stopped = append(f.stopped, id)
	return nil
}

func TestHandleInvest_Valid(t *testing.T) {
	ir := &fakeInvestRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetInvestRepo(ir)

	reply, err := h.HandleCommand(context.Background(), "/invest", "mutual_fund 5000 Axis Bluechip 12.34")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !strings.Contains(strings.ToLower(reply), "recorded investment") {
		t.Errorf("reply = %q, want 'recorded investment' phrasing", reply)
	}
	if len(ir.created) != 1 {
		t.Fatalf("created = %d, want 1", len(ir.created))
	}
	got := ir.created[0]
	if got.Kind != investment.MutualFund || got.Amount != 500000 || got.Name != "Axis Bluechip" || got.Quantity != 12.34 {
		t.Errorf("created mismatch: %+v", got)
	}
}

func TestHandleInvest_BadKind(t *testing.T) {
	ir := &fakeInvestRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetInvestRepo(ir)

	reply, _ := h.HandleCommand(context.Background(), "/invest", "moonbeams 100 X")
	if !strings.Contains(strings.ToLower(reply), "unknown investment kind") {
		t.Errorf("reply = %q", reply)
	}
	if len(ir.created) != 0 {
		t.Errorf("created = %d, want 0", len(ir.created))
	}
}

func TestHandleSipAdd_Valid(t *testing.T) {
	rr := &fakeRuleRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetRuleRepo(rr)

	reply, _ := h.HandleCommand(context.Background(), "/sip-add", "5000 5 Axis Bluechip")
	if !strings.Contains(reply, "SIP added") {
		t.Errorf("reply = %q", reply)
	}
	if len(rr.created) != 1 {
		t.Fatalf("created = %d, want 1", len(rr.created))
	}
	got := rr.created[0]
	if got.Amount != 500000 || got.DayOfMonth != 5 || got.Name != "Axis Bluechip" || got.InvestmentKind != investment.MutualFund {
		t.Errorf("rule mismatch: %+v", got)
	}
}

func TestHandleSipStop(t *testing.T) {
	rr := &fakeRuleRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetRuleRepo(rr)

	reply, _ := h.HandleCommand(context.Background(), "/sip-stop", "42")
	if !strings.Contains(reply, "42") {
		t.Errorf("reply = %q", reply)
	}
	if len(rr.stopped) != 1 || rr.stopped[0] != 42 {
		t.Errorf("stopped = %v", rr.stopped)
	}
}

func TestHandleSipList_Empty(t *testing.T) {
	rr := &fakeRuleRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetRuleRepo(rr)

	reply, _ := h.HandleCommand(context.Background(), "/sip-list", "")
	if !strings.Contains(strings.ToLower(reply), "no active sips") {
		t.Errorf("reply = %q, want 'no active sips' message", reply)
	}
}

// ---- asset fakes ----

type fakeAssetRepo struct {
	created   []asset.Asset
	active    []asset.Asset
	breakdown map[string]float64
	deact     []int64
	setVal    []struct {
		id    int64
		paise int64
	}
}

func (f *fakeAssetRepo) Create(ctx context.Context, a asset.Asset) (int64, error) {
	f.created = append(f.created, a)
	return int64(len(f.created)), nil
}
func (f *fakeAssetRepo) ListActive(ctx context.Context) ([]asset.Asset, error) {
	return f.active, nil
}
func (f *fakeAssetRepo) Get(ctx context.Context, id int64) (asset.Asset, error) {
	return asset.Asset{ID: id}, nil
}
func (f *fakeAssetRepo) Deactivate(ctx context.Context, id int64) error {
	f.deact = append(f.deact, id)
	return nil
}
func (f *fakeAssetRepo) SetManualValue(ctx context.Context, id int64, paise int64) error {
	f.setVal = append(f.setVal, struct {
		id    int64
		paise int64
	}{id, paise})
	return nil
}
func (f *fakeAssetRepo) PortfolioBreakdown(ctx context.Context) (map[string]float64, error) {
	return f.breakdown, nil
}

func TestHandleAssetAddManual(t *testing.T) {
	ar := &fakeAssetRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/asset-add", "property bangalore_flat 5000000")
	if !strings.Contains(reply, "Asset 1 added") {
		t.Errorf("reply = %q", reply)
	}
	if len(ar.created) != 1 {
		t.Fatalf("created = %d", len(ar.created))
	}
	got := ar.created[0]
	if got.Kind != asset.Property || got.Name != "bangalore flat" || got.ManualValuePaise == nil || *got.ManualValuePaise != 500000000 {
		t.Errorf("asset mismatch: %+v val=%v", got, got.ManualValuePaise)
	}
}

func TestHandleAssetAddMF(t *testing.T) {
	ar := &fakeAssetRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/asset-add-mf", "120503 Axis_Bluechip 12.345")
	if !strings.Contains(reply, "Mutual fund asset 1") {
		t.Errorf("reply = %q", reply)
	}
	if len(ar.created) != 1 {
		t.Fatalf("created = %d", len(ar.created))
	}
	got := ar.created[0]
	if got.Kind != asset.MutualFund || got.ExternalID != "120503" || got.Name != "Axis Bluechip" || got.Quantity != 12.345 {
		t.Errorf("asset mismatch: %+v", got)
	}
}

func TestHandleAssetSetValue(t *testing.T) {
	ar := &fakeAssetRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/asset-set-value", "3 25000")
	if !strings.Contains(reply, "₹25000") {
		t.Errorf("reply = %q", reply)
	}
	if len(ar.setVal) != 1 || ar.setVal[0].id != 3 || ar.setVal[0].paise != 2500000 {
		t.Errorf("setVal = %+v", ar.setVal)
	}
}

func TestHandlePortfolio(t *testing.T) {
	ar := &fakeAssetRepo{breakdown: map[string]float64{
		"mutual_fund": 12345,
		"property":    5000000,
	}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/portfolio", "")
	if !strings.Contains(reply, "mutual_fund: ₹12345") || !strings.Contains(reply, "property: ₹5000000") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.Contains(reply, "Total: ₹5012345") {
		t.Errorf("missing total: %q", reply)
	}
}

func TestHandleAssetList_Empty(t *testing.T) {
	ar := &fakeAssetRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAssetRepo(ar)

	reply, _ := h.HandleCommand(context.Background(), "/asset-list", "")
	if !strings.Contains(strings.ToLower(reply), "no assets yet") {
		t.Errorf("reply = %q", reply)
	}
}

// ---- analytics fakes ----

type fakeAnalytics struct {
	spending map[string]float64
	cashflow []analytics.MonthCashFlow
	series   []float64
	netWorth float64
	calls    int
}

func (f *fakeAnalytics) SpendingByCategory(ctx context.Context, monthStart time.Time) (map[string]float64, error) {
	f.calls++
	return f.spending, nil
}
func (f *fakeAnalytics) CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]analytics.MonthCashFlow, error) {
	return f.cashflow, nil
}
func (f *fakeAnalytics) MonthlySpendSeries(ctx context.Context, monthsBack int, asOf time.Time) ([]float64, error) {
	return f.series, nil
}
func (f *fakeAnalytics) NetWorth(ctx context.Context) (float64, error) {
	return f.netWorth, nil
}

func TestHandleAnalyze(t *testing.T) {
	fa := &fakeAnalytics{spending: map[string]float64{"food": 500, "shopping": 1200}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/analyze", "")
	if !strings.Contains(reply, "food") || !strings.Contains(reply, "₹1200") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.Contains(reply, "Total: ₹1700") {
		t.Errorf("total missing: %q", reply)
	}
}

func TestHandleAnalyze_PastMonth(t *testing.T) {
	fa := &fakeAnalytics{spending: map[string]float64{"food": 100}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	if _, err := h.HandleCommand(context.Background(), "/analyze", "2"); err != nil {
		t.Fatalf("err: %v", err)
	}
	if fa.calls != 1 {
		t.Errorf("calls = %d", fa.calls)
	}
}

func TestHandleCashFlow(t *testing.T) {
	fa := &fakeAnalytics{cashflow: []analytics.MonthCashFlow{
		{Month: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), CreditsRupees: 50000, DebitsRupees: 30000},
	}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/cashflow", "")
	if !strings.Contains(reply, "Apr 2026") {
		t.Errorf("reply = %q, want month", reply)
	}
	if !strings.Contains(reply, "₹50000") {
		t.Errorf("reply = %q, want credits", reply)
	}
	if !strings.Contains(reply, "net ₹20000") {
		t.Errorf("reply = %q, want net", reply)
	}
}

func TestHandleNetWorth(t *testing.T) {
	fa := &fakeAnalytics{netWorth: 1500000}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/networth", "")
	if !strings.Contains(reply, "₹1500000") {
		t.Errorf("reply = %q, want net worth", reply)
	}
}

func TestHandleForecast_Spending(t *testing.T) {
	fa := &fakeAnalytics{series: []float64{1000, 1100, 900, 1200, 1000, 1100}}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/forecast", "spending")
	if !strings.Contains(reply, "Next month spending") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.Contains(reply, "50%") || !strings.Contains(reply, "90%") {
		t.Errorf("missing bands: %q", reply)
	}
}

func TestHandleForecast_Invest(t *testing.T) {
	fa := &fakeAnalytics{netWorth: 1_00_000}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/forecast", "invest 5")
	if !strings.Contains(reply, "5 years") {
		t.Errorf("reply = %q", reply)
	}
}

func TestHandleForecast_Unknown(t *testing.T) {
	fa := &fakeAnalytics{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalytics(fa)

	reply, _ := h.HandleCommand(context.Background(), "/forecast", "weather")
	if !strings.Contains(strings.ToLower(reply), "usage") {
		t.Errorf("reply = %q", reply)
	}
}

type fakeGoalRepo struct {
	set    []goal.Goal
	active *goal.Goal
}

func (f *fakeGoalRepo) SetActive(ctx context.Context, g goal.Goal) (int64, error) {
	f.set = append(f.set, g)
	f.active = &g
	f.active.ID = int64(len(f.set))
	return f.active.ID, nil
}
func (f *fakeGoalRepo) GetActive(ctx context.Context) (*goal.Goal, error) {
	return f.active, nil
}

func TestHandleGoalSet(t *testing.T) {
	gr := &fakeGoalRepo{}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetGoalRepo(gr)

	reply, _ := h.HandleCommand(context.Background(), "/goal-set", "monthly_savings 20000 save twenty per month")
	if !strings.Contains(reply, "Goal set") {
		t.Errorf("reply = %q", reply)
	}
	if len(gr.set) != 1 || gr.set[0].TargetPaise != 2_000_000 || gr.set[0].Kind != goal.MonthlySavings {
		t.Errorf("set = %+v", gr.set)
	}
}

func TestHandleGoalShow_None(t *testing.T) {
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetGoalRepo(&fakeGoalRepo{})
	reply, _ := h.HandleCommand(context.Background(), "/goal-show", "")
	if !strings.Contains(strings.ToLower(reply), "no active goal") {
		t.Errorf("reply = %q", reply)
	}
}

func TestHandleGoalShow_Active(t *testing.T) {
	g := &goal.Goal{ID: 1, Kind: goal.MonthlySavings, TargetPaise: 2_000_000, Description: "savings"}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetGoalRepo(&fakeGoalRepo{active: g})
	reply, _ := h.HandleCommand(context.Background(), "/goal-show", "")
	if !strings.Contains(reply, "₹20000") {
		t.Errorf("reply = %q", reply)
	}
}

// ---- analyst fakes ----

type fakeAnalyst struct {
	answer  string
	suggest string
	called  string
}

func (f *fakeAnalyst) Answer(ctx context.Context, q string, snap analyst.Snapshot) (string, error) {
	f.called = "answer:" + q
	return f.answer, nil
}

func (f *fakeAnalyst) Suggest(ctx context.Context, snap analyst.Snapshot) (string, error) {
	f.called = "suggest"
	return f.suggest, nil
}

type fakeSnapshotBuilder struct{ snap analyst.Snapshot }

func (f *fakeSnapshotBuilder) Build(ctx context.Context, now time.Time) (analyst.Snapshot, error) {
	return f.snap, nil
}

func TestHandleSuggest(t *testing.T) {
	an := &fakeAnalyst{suggest: "Cut food by ₹2000"}
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetAnalyst(an)
	h.SetSnapshotBuilder(&fakeSnapshotBuilder{})

	reply, _ := h.HandleCommand(context.Background(), "/suggest", "")
	if !strings.Contains(reply, "Cut food") {
		t.Errorf("reply = %q", reply)
	}
	if an.called != "suggest" {
		t.Errorf("called = %q", an.called)
	}
}

func TestHandleFreeform_QueryRoutesToAnalyst(t *testing.T) {
	repo := &fakeRepo{}
	an := &fakeAnalyst{answer: "You spent ₹5000 on food"}
	h := NewHandler(repo, time.UTC)
	h.SetParser(&fakeParser{res: parser.Result{Kind: parser.ResultQuery}})
	h.SetAnalyst(an)
	h.SetSnapshotBuilder(&fakeSnapshotBuilder{})

	reply, _ := h.HandleFreeform(context.Background(), "how much on food this month")
	if !strings.Contains(reply, "5000") {
		t.Errorf("reply = %q", reply)
	}
	if !strings.HasPrefix(an.called, "answer:") {
		t.Errorf("called = %q", an.called)
	}
}

type fakeDigester struct{ text string }

func (f *fakeDigester) Generate(ctx context.Context, now time.Time) (string, error) {
	return f.text, nil
}

func TestHandleDigest(t *testing.T) {
	h := NewHandler(&fakeRepo{}, time.UTC)
	h.SetDigester(&fakeDigester{text: "weekly digest body"})

	reply, _ := h.HandleCommand(context.Background(), "/digest", "")
	if !strings.Contains(reply, "weekly digest body") {
		t.Errorf("reply = %q", reply)
	}
}
