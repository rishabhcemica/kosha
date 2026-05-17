package analytics

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/asset"
)

type Analytics struct {
	pool   *pgxpool.Pool
	assets *asset.Repo
}

func New(pool *pgxpool.Pool, assets *asset.Repo) *Analytics {
	return &Analytics{pool: pool, assets: assets}
}

type MonthCashFlow struct {
	Month         time.Time // first instant of the month (UTC)
	CreditsRupees float64
	DebitsRupees  float64
}

func (m MonthCashFlow) NetRupees() float64 { return m.CreditsRupees - m.DebitsRupees }

// SpendingByCategory returns rupees spent (direction=debit) in the calendar month
// containing monthStart, grouped by category. monthStart is normalized to first-of-month UTC.
func (a *Analytics) SpendingByCategory(ctx context.Context, monthStart time.Time) (map[string]float64, error) {
	start := startOfMonth(monthStart)
	end := start.AddDate(0, 1, 0)
	const q = `
		SELECT category, COALESCE(SUM(amount_paise), 0)
		FROM transactions
		WHERE direction = 'debit' AND occurred_at >= $1 AND occurred_at < $2
		GROUP BY category`
	rows, err := a.pool.Query(ctx, q, start, end)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var cat string
		var paise int64
		if err := rows.Scan(&cat, &paise); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out[cat] = float64(paise) / 100.0
	}
	return out, rows.Err()
}

// CashFlow returns the last `monthsBack` months ending with the month containing `asOf`,
// ordered oldest → newest.
func (a *Analytics) CashFlow(ctx context.Context, monthsBack int, asOf time.Time) ([]MonthCashFlow, error) {
	if monthsBack <= 0 {
		return nil, fmt.Errorf("monthsBack must be positive")
	}
	end := startOfMonth(asOf).AddDate(0, 1, 0)
	start := startOfMonth(asOf).AddDate(0, -(monthsBack - 1), 0)
	const q = `
		SELECT date_trunc('month', occurred_at AT TIME ZONE 'UTC') AS m,
		       COALESCE(SUM(CASE WHEN direction = 'credit' THEN amount_paise ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN direction = 'debit'  THEN amount_paise ELSE 0 END), 0)
		FROM transactions
		WHERE occurred_at >= $1 AND occurred_at < $2
		GROUP BY m
		ORDER BY m`
	rows, err := a.pool.Query(ctx, q, start, end)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	byMonth := map[time.Time]MonthCashFlow{}
	for rows.Next() {
		var m time.Time
		var credits, debits int64
		if err := rows.Scan(&m, &credits, &debits); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		m = m.UTC()
		byMonth[m] = MonthCashFlow{
			Month:         m,
			CreditsRupees: float64(credits) / 100.0,
			DebitsRupees:  float64(debits) / 100.0,
		}
	}

	out := make([]MonthCashFlow, monthsBack)
	for i := 0; i < monthsBack; i++ {
		monthAt := start.AddDate(0, i, 0).UTC()
		if cf, ok := byMonth[monthAt]; ok {
			out[i] = cf
		} else {
			out[i] = MonthCashFlow{Month: monthAt}
		}
	}
	return out, nil
}

// MonthlySpendSeries returns debit-only totals (rupees) per month for the last N months ending
// with the month containing asOf. Length is always monthsBack.
func (a *Analytics) MonthlySpendSeries(ctx context.Context, monthsBack int, asOf time.Time) ([]float64, error) {
	flows, err := a.CashFlow(ctx, monthsBack, asOf)
	if err != nil {
		return nil, err
	}
	out := make([]float64, len(flows))
	for i, f := range flows {
		out[i] = f.DebitsRupees
	}
	return out, nil
}

func (a *Analytics) NetWorth(ctx context.Context) (float64, error) {
	bd, err := a.assets.PortfolioBreakdown(ctx)
	if err != nil {
		return 0, fmt.Errorf("portfolio: %w", err)
	}
	var total float64
	for _, v := range bd {
		total += v
	}
	return total, nil
}

func startOfMonth(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
