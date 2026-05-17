package recurring

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/investment"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) Create(ctx context.Context, rule Rule) (int64, error) {
	if err := rule.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	invKind := sql.NullString{}
	if rule.EntityKind == EntityInvestment {
		invKind = sql.NullString{String: string(rule.InvestmentKind), Valid: true}
	}
	const q = `
		INSERT INTO recurring_rules (entity_kind, investment_kind, name, amount_paise, quantity, day_of_month, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		string(rule.EntityKind), invKind, rule.Name, rule.Amount, rule.Quantity, rule.DayOfMonth, rule.Active,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	return id, nil
}

// DueAsOf returns rules that are active, whose day_of_month is on or before now's day,
// and which have not been executed yet in the current calendar month.
func (r *Repo) DueAsOf(ctx context.Context, now time.Time) ([]Rule, error) {
	firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	dom := now.Day()
	const q = `
		SELECT id, entity_kind, COALESCE(investment_kind, ''), name, amount_paise, quantity, day_of_month, active,
		       COALESCE(last_executed_on, '0001-01-01'::date)
		FROM recurring_rules
		WHERE active = TRUE
		  AND day_of_month <= $1
		  AND (last_executed_on IS NULL OR last_executed_on < $2)
		ORDER BY day_of_month, id`
	rows, err := r.pool.Query(ctx, q, dom, firstOfMonth)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []Rule
	for rows.Next() {
		var rule Rule
		var entityKind, invKind string
		if err := rows.Scan(&rule.ID, &entityKind, &invKind, &rule.Name, &rule.Amount, &rule.Quantity, &rule.DayOfMonth, &rule.Active, &rule.LastExecutedOn); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		rule.EntityKind = EntityKind(entityKind)
		rule.InvestmentKind = investment.Kind(invKind)
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *Repo) ListActive(ctx context.Context) ([]Rule, error) {
	const q = `
		SELECT id, entity_kind, COALESCE(investment_kind, ''), name, amount_paise, quantity, day_of_month, active,
		       COALESCE(last_executed_on, '0001-01-01'::date)
		FROM recurring_rules
		WHERE active = TRUE
		ORDER BY day_of_month, id`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []Rule
	for rows.Next() {
		var rule Rule
		var entityKind, invKind string
		if err := rows.Scan(&rule.ID, &entityKind, &invKind, &rule.Name, &rule.Amount, &rule.Quantity, &rule.DayOfMonth, &rule.Active, &rule.LastExecutedOn); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		rule.EntityKind = EntityKind(entityKind)
		rule.InvestmentKind = investment.Kind(invKind)
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *Repo) MarkExecuted(ctx context.Context, id int64, asOf time.Time) error {
	const q = `UPDATE recurring_rules SET last_executed_on = $2 WHERE id = $1`
	_, err := r.pool.Exec(ctx, q, id, asOf)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

func (r *Repo) Deactivate(ctx context.Context, id int64) error {
	const q = `UPDATE recurring_rules SET active = FALSE WHERE id = $1`
	_, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}
