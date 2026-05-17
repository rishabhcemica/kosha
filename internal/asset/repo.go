package asset

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) Create(ctx context.Context, a Asset) (int64, error) {
	a.Kind = NormalizeKind(string(a.Kind))
	if err := a.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	var manual sql.NullInt64
	if a.ManualValuePaise != nil {
		manual = sql.NullInt64{Int64: *a.ManualValuePaise, Valid: true}
	}
	const q = `
		INSERT INTO assets (kind, name, external_id, quantity, manual_value_paise, active)
		VALUES ($1, $2, $3, $4, $5, TRUE)
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		string(a.Kind), a.Name, a.ExternalID, a.Quantity, manual,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	return id, nil
}

func (r *Repo) Get(ctx context.Context, id int64) (Asset, error) {
	const q = `
		SELECT id, kind, name, external_id, quantity, manual_value_paise, last_price_paise, last_priced_at, active
		FROM assets WHERE id = $1`
	row := r.pool.QueryRow(ctx, q, id)
	a, err := scanAsset(row)
	if err != nil {
		return Asset{}, fmt.Errorf("get: %w", err)
	}
	return a, nil
}

func (r *Repo) ListActive(ctx context.Context) ([]Asset, error) {
	const q = `
		SELECT id, kind, name, external_id, quantity, manual_value_paise, last_price_paise, last_priced_at, active
		FROM assets
		WHERE active = TRUE
		ORDER BY kind, id`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	var out []Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListPricable returns active assets that have an external_id (so the pricer can refresh them).
// Used by the pricing service.
func (r *Repo) ListPricable(ctx context.Context) ([]Asset, error) {
	const q = `
		SELECT id, kind, name, external_id, quantity, manual_value_paise, last_price_paise, last_priced_at, active
		FROM assets
		WHERE active = TRUE AND external_id <> ''
		ORDER BY kind, id`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	var out []Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Repo) Deactivate(ctx context.Context, id int64) error {
	_, err := r.pool.Exec(ctx, `UPDATE assets SET active = FALSE WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

func (r *Repo) SetManualValue(ctx context.Context, id int64, paise int64) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE assets SET manual_value_paise = $2 WHERE id = $1`, id, paise)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

func (r *Repo) UpdatePrice(ctx context.Context, id int64, pricePaise int64, asOf time.Time) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE assets SET last_price_paise = $2, last_priced_at = $3 WHERE id = $1`,
		id, pricePaise, asOf)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

// PortfolioBreakdown returns total rupee value of active assets grouped by kind.
// Assets with neither manual_value nor last_price contribute zero.
// We aggregate in Go (not SQL) to avoid casting quantity::BIGINT which loses fractional units
// for mutual funds (e.g. 12.34 units). The SQL GROUP BY approach is left as a comment only.
func (r *Repo) PortfolioBreakdown(ctx context.Context) (map[string]float64, error) {
	const sel = `
		SELECT kind, quantity, manual_value_paise, last_price_paise
		FROM assets
		WHERE active = TRUE`
	rows, err := r.pool.Query(ctx, sel)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var kind string
		var quantity float64
		var manual, price sql.NullInt64
		if err := rows.Scan(&kind, &quantity, &manual, &price); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		var rupees float64
		switch {
		case manual.Valid:
			rupees = float64(manual.Int64) / 100.0
		case price.Valid:
			rupees = float64(price.Int64) * quantity / 100.0
		}
		out[kind] += rupees
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanAsset(row scanner) (Asset, error) {
	var a Asset
	var kind string
	var manual, price sql.NullInt64
	var pricedAt sql.NullTime
	err := row.Scan(&a.ID, &kind, &a.Name, &a.ExternalID, &a.Quantity, &manual, &price, &pricedAt, &a.Active)
	if err != nil {
		if err == pgx.ErrNoRows {
			return Asset{}, err
		}
		return Asset{}, err
	}
	a.Kind = Kind(kind)
	if manual.Valid {
		v := manual.Int64
		a.ManualValuePaise = &v
	}
	if price.Valid {
		v := price.Int64
		a.LastPricePaise = &v
	}
	if pricedAt.Valid {
		a.LastPricedAt = pricedAt.Time
	}
	return a, nil
}
