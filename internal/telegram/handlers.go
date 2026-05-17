package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rishabh/kosha/internal/analyst"
	"github.com/rishabh/kosha/internal/analytics"
	"github.com/rishabh/kosha/internal/asset"
	"github.com/rishabh/kosha/internal/category"
	"github.com/rishabh/kosha/internal/goal"
	"github.com/rishabh/kosha/internal/investment"
	"github.com/rishabh/kosha/internal/parser"
	"github.com/rishabh/kosha/internal/recurring"
	"github.com/rishabh/kosha/internal/transaction"
)

type AnalystService interface {
	Answer(ctx context.Context, question string, snap analyst.Snapshot) (string, error)
	Suggest(ctx context.Context, snap analyst.Snapshot) (string, error)
}

type SnapshotBuilder interface {
	Build(ctx context.Context, now time.Time) (analyst.Snapshot, error)
}

type Repo interface {
	Create(ctx context.Context, t transaction.Transaction) (int64, error)
	RecentByUser(ctx context.Context, limit int) ([]transaction.Transaction, error)
}

type Parser interface {
	Parse(ctx context.Context, text string, now time.Time) (parser.Result, error)
}

type InvestRepo interface {
	Create(ctx context.Context, inv investment.Investment) (int64, error)
	Recent(ctx context.Context, limit int) ([]investment.Investment, error)
}

type RuleRepo interface {
	Create(ctx context.Context, rule recurring.Rule) (int64, error)
	ListActive(ctx context.Context) ([]recurring.Rule, error)
	Deactivate(ctx context.Context, id int64) error
}

type AssetRepo interface {
	Create(ctx context.Context, a asset.Asset) (int64, error)
	ListActive(ctx context.Context) ([]asset.Asset, error)
	Get(ctx context.Context, id int64) (asset.Asset, error)
	Deactivate(ctx context.Context, id int64) error
	SetManualValue(ctx context.Context, id int64, paise int64) error
	PortfolioBreakdown(ctx context.Context) (map[string]float64, error)
}

type Analytics interface {
	SpendingByCategory(ctx context.Context, monthStart time.Time) (map[string]float64, error)
	CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]analytics.MonthCashFlow, error)
	MonthlySpendSeries(ctx context.Context, monthsBack int, asOf time.Time) ([]float64, error)
	NetWorth(ctx context.Context) (float64, error)
}

type GoalRepo interface {
	SetActive(ctx context.Context, g goal.Goal) (int64, error)
	GetActive(ctx context.Context) (*goal.Goal, error)
}

type Handler struct {
	repo            Repo
	loc             *time.Location
	parser          Parser
	invest          InvestRepo
	rules           RuleRepo
	assets          AssetRepo
	analytics       Analytics
	goals           GoalRepo
	analyst         AnalystService
	snapshotBuilder SnapshotBuilder
	digester        Digester
}

func (h *Handler) SetParser(p Parser)                    { h.parser = p }
func (h *Handler) SetInvestRepo(r InvestRepo)            { h.invest = r }
func (h *Handler) SetRuleRepo(r RuleRepo)                { h.rules = r }
func (h *Handler) SetAssetRepo(r AssetRepo)              { h.assets = r }
func (h *Handler) SetAnalytics(a Analytics)              { h.analytics = a }
func (h *Handler) SetGoalRepo(r GoalRepo)                { h.goals = r }
func (h *Handler) SetAnalyst(a AnalystService)           { h.analyst = a }
func (h *Handler) SetSnapshotBuilder(b SnapshotBuilder)  { h.snapshotBuilder = b }
func (h *Handler) SetDigester(d Digester)                { h.digester = d }

func NewHandler(repo Repo, loc *time.Location) *Handler {
	if loc == nil {
		loc = time.UTC
	}
	return &Handler{repo: repo, loc: loc}
}

const helpText = `Kosha commands:
/spend <amount> <category> [note]
/income <amount> <category> [note]
/list — recent transactions
/invest <kind> <amount> <name> [qty]
/investments — recent investments
/sip-add <amount> <day> <name>
/sip-list — active SIP rules
/sip-stop <id>
/asset-add <kind> <name> <rupees>            (manual valuation)
/asset-add-mf <scheme_code> <name> <quantity>
/asset-add-stock <ticker> <name> <quantity>  (manual price for now)
/asset-list — list assets with current value
/asset-set-value <id> <rupees>
/asset-remove <id>
/portfolio — total portfolio value
/analyze [n] — spending breakdown (n months ago, default 0)
/cashflow [n] — last n months cash flow (default 6)
/networth — total portfolio value
/forecast spending|cashflow|invest [years] — range forecast
/goal-set <kind> <rupees> <description>
/goal-show — show current goal
/suggest — prescriptive recommendation toward your goal
/digest — preview the weekly digest
/help — this message`

func (h *Handler) HandleCommand(ctx context.Context, cmd, args string) (string, error) {
	switch cmd {
	case "/start", "/help":
		return helpText, nil
	case "/spend":
		return h.recordTx(ctx, transaction.Debit, args)
	case "/income":
		return h.recordTx(ctx, transaction.Credit, args)
	case "/list":
		return h.list(ctx)
	case "/invest":
		return h.handleInvest(ctx, args)
	case "/investments":
		return h.handleInvestmentsList(ctx)
	case "/sip-add":
		return h.handleSipAdd(ctx, args)
	case "/sip-list":
		return h.handleSipList(ctx)
	case "/sip-stop":
		return h.handleSipStop(ctx, args)
	case "/asset-add":
		return h.handleAssetAdd(ctx, args)
	case "/asset-add-mf":
		return h.handleAssetAddMF(ctx, args)
	case "/asset-add-stock":
		return h.handleAssetAddStock(ctx, args)
	case "/asset-list":
		return h.handleAssetList(ctx)
	case "/asset-set-value":
		return h.handleAssetSetValue(ctx, args)
	case "/asset-remove":
		return h.handleAssetRemove(ctx, args)
	case "/portfolio":
		return h.handlePortfolio(ctx)
	case "/analyze":
		return h.handleAnalyze(ctx, args)
	case "/cashflow":
		return h.handleCashFlow(ctx, args)
	case "/networth":
		return h.handleNetWorth(ctx)
	case "/forecast":
		return h.handleForecast(ctx, args)
	case "/goal-set":
		return h.handleGoalSet(ctx, args)
	case "/goal-show":
		return h.handleGoalShow(ctx)
	case "/suggest":
		return h.handleSuggest(ctx)
	case "/digest":
		return h.handleDigest(ctx)
	default:
		return helpText, nil
	}
}

func (h *Handler) recordTx(ctx context.Context, dir transaction.Direction, args string) (string, error) {
	parts := strings.SplitN(strings.TrimSpace(args), " ", 3)
	if len(parts) < 2 {
		return "Usage: amount category [note]", nil
	}
	rupees, err := strconv.ParseFloat(parts[0], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Amount must be a positive number, got %q", parts[0]), nil
	}
	cat := category.Normalize(parts[1])
	if !category.Valid(cat) {
		return fmt.Sprintf("Unknown category %q. Valid: %s", parts[1], strings.Join(category.All(), ", ")), nil
	}
	note := ""
	if len(parts) == 3 {
		note = parts[2]
	}
	tx := transaction.Transaction{
		Amount:     int64(rupees * 100),
		Direction:  dir,
		Category:   cat,
		OccurredAt: time.Now().In(h.loc),
		Note:       note,
		Source:     transaction.SourceTelegram,
	}
	if _, err := h.repo.Create(ctx, tx); err != nil {
		return "", fmt.Errorf("repo create: %w", err)
	}
	verb := "Spent"
	if dir == transaction.Credit {
		verb = "Received"
	}
	return fmt.Sprintf("Recorded. %s ₹%.2f on %s.", verb, rupees, cat), nil
}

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
		if h.analyst == nil || h.snapshotBuilder == nil {
			return "Analysis not configured yet.", nil
		}
		snap, err := h.snapshotBuilder.Build(ctx, time.Now().In(h.loc))
		if err != nil {
			return "", fmt.Errorf("snapshot: %w", err)
		}
		ans, err := h.analyst.Answer(ctx, text, snap)
		if err != nil {
			return "Sorry, I couldn't answer that right now.", nil
		}
		return ans, nil
	default:
		reason := res.Reason
		if reason == "" {
			reason = "I couldn't parse that"
		}
		return reason + ". Try /spend 100 food snack — or /help.", nil
	}
}

func (h *Handler) list(ctx context.Context) (string, error) {
	rows, err := h.repo.RecentByUser(ctx, 10)
	if err != nil {
		return "", fmt.Errorf("repo list: %w", err)
	}
	if len(rows) == 0 {
		return "No transactions yet. Try /spend 100 food snack", nil
	}
	var b strings.Builder
	b.WriteString("Recent transactions:\n")
	for _, t := range rows {
		sign := "-"
		if t.Direction == transaction.Credit {
			sign = "+"
		}
		fmt.Fprintf(&b, "%s ₹%.2f  %s  %s  (%s)\n",
			sign, float64(t.Amount)/100, t.Category, t.OccurredAt.In(h.loc).Format("02 Jan 15:04"), t.Note)
	}
	return b.String(), nil
}
