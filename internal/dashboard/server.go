package dashboard

import (
	"context"
	"crypto/subtle"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/rishabh/kosha/internal/analytics"
	"github.com/rishabh/kosha/internal/asset"
	"github.com/rishabh/kosha/internal/goal"
	"github.com/rishabh/kosha/internal/transaction"
)

//go:embed templates/*.html
var tplFS embed.FS

type Analytics interface {
	SpendingByCategory(ctx context.Context, monthStart time.Time) (map[string]float64, error)
	CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]analytics.MonthCashFlow, error)
	NetWorth(ctx context.Context) (float64, error)
}

type TransactionRepo interface {
	RecentByUser(ctx context.Context, limit int) ([]transaction.Transaction, error)
}

type AssetRepo interface {
	ListActive(ctx context.Context) ([]asset.Asset, error)
	PortfolioBreakdown(ctx context.Context) (map[string]float64, error)
}

type GoalRepo interface {
	GetActive(ctx context.Context) (*goal.Goal, error)
}

type Options struct {
	User         string
	Password     string
	Loc          *time.Location
	Analytics    Analytics
	Transactions TransactionRepo
	Assets       AssetRepo
	Goals        GoalRepo
	Logger       *slog.Logger
}

type Server struct {
	opts Options
	tpl  *template.Template
	mux  *http.ServeMux
}

func New(opts Options) (*Server, error) {
	if opts.User == "" || opts.Password == "" {
		return nil, fmt.Errorf("dashboard: user and password are required")
	}
	if opts.Loc == nil {
		opts.Loc = time.UTC
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	tpl, err := template.New("").Funcs(funcMap()).ParseFS(tplFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	s := &Server{opts: opts, tpl: tpl, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /", s.handleHome)
	s.mux.HandleFunc("GET /transactions", s.handleTransactions)
	s.mux.HandleFunc("GET /portfolio", s.handlePortfolio)
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		w.Header().Set("WWW-Authenticate", `Basic realm="kosha"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) authorized(r *http.Request) bool {
	user, pass, ok := r.BasicAuth()
	if !ok {
		return false
	}
	uOK := subtle.ConstantTimeCompare([]byte(user), []byte(s.opts.User)) == 1
	pOK := subtle.ConstantTimeCompare([]byte(pass), []byte(s.opts.Password)) == 1
	return uOK && pOK
}

type homeData struct {
	NetWorth          float64
	MonthSpending     float64
	MonthIncome       float64
	MonthNet          float64
	SpendingByCat     []categoryRow
	Goal              *goal.Goal
	GoalTargetRupees  float64
	CurrentMonthLabel string
}

type categoryRow struct {
	Name  string
	Value float64
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().In(s.opts.Loc)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)

	spending, err := s.opts.Analytics.SpendingByCategory(ctx, monthStart)
	if err != nil {
		s.fail(w, err)
		return
	}
	cf, err := s.opts.Analytics.CashFlow(ctx, 1, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	nw, err := s.opts.Analytics.NetWorth(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	g, err := s.opts.Goals.GetActive(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}

	var monthSpend, monthIncome float64
	if len(cf) > 0 {
		monthSpend = cf[0].DebitsRupees
		monthIncome = cf[0].CreditsRupees
	}
	cats := make([]categoryRow, 0, len(spending))
	for k, v := range spending {
		cats = append(cats, categoryRow{Name: k, Value: v})
	}
	sort.Slice(cats, func(i, j int) bool { return cats[i].Value > cats[j].Value })

	data := homeData{
		NetWorth:          nw,
		MonthSpending:     monthSpend,
		MonthIncome:       monthIncome,
		MonthNet:          monthIncome - monthSpend,
		SpendingByCat:     cats,
		Goal:              g,
		CurrentMonthLabel: now.Format("January 2006"),
	}
	if g != nil {
		data.GoalTargetRupees = g.TargetRupees()
	}
	s.render(w, "home", data)
}

type txRow struct {
	Date     string
	Sign     string
	Amount   float64
	Category string
	Note     string
	Source   string
}

func (s *Server) handleTransactions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.opts.Transactions.RecentByUser(ctx, 50)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]txRow, 0, len(rows))
	for _, t := range rows {
		sign := "-"
		if t.Direction == transaction.Credit {
			sign = "+"
		}
		out = append(out, txRow{
			Date:     t.OccurredAt.In(s.opts.Loc).Format("02 Jan 15:04"),
			Sign:     sign,
			Amount:   float64(t.Amount) / 100.0,
			Category: t.Category,
			Note:     t.Note,
			Source:   string(t.Source),
		})
	}
	s.render(w, "transactions", out)
}

type portfolioData struct {
	Breakdown []categoryRow
	Total     float64
	Assets    []assetRow
}

type assetRow struct {
	Name        string
	Kind        string
	Quantity    float64
	ValueRupees float64
}

func (s *Server) handlePortfolio(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	bd, err := s.opts.Assets.PortfolioBreakdown(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	assets, err := s.opts.Assets.ListActive(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}

	kinds := make([]categoryRow, 0, len(bd))
	var total float64
	for k, v := range bd {
		kinds = append(kinds, categoryRow{Name: k, Value: v})
		total += v
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i].Value > kinds[j].Value })

	rows := make([]assetRow, 0, len(assets))
	for _, a := range assets {
		rows = append(rows, assetRow{
			Name:        a.Name,
			Kind:        string(a.Kind),
			Quantity:    a.Quantity,
			ValueRupees: a.ValueRupees(),
		})
	}
	s.render(w, "portfolio", portfolioData{Breakdown: kinds, Total: total, Assets: rows})
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, name+".html", data); err != nil {
		s.opts.Logger.Error("template execute", "name", name, "err", err)
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.opts.Logger.Error("dashboard error", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

func funcMap() template.FuncMap {
	return template.FuncMap{
		"rupees": func(v float64) string {
			return fmt.Sprintf("₹%.0f", v)
		},
		"rupeesPrecise": func(v float64) string {
			return fmt.Sprintf("₹%.2f", v)
		},
	}
}
