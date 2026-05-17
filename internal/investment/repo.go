package investment

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) Create(ctx context.Context, inv Investment) (int64, error) {
	inv.Kind = NormalizeKind(string(inv.Kind))
	if err := inv.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	var ruleID sql.NullInt64
	if inv.RecurringRuleID != 0 {
		ruleID = sql.NullInt64{Int64: inv.RecurringRuleID, Valid: true}
	}

	const q = `
		INSERT INTO investments (kind, name, amount_paise, quantity, occurred_at, note, recurring_rule_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		string(inv.Kind), inv.Name, inv.Amount, inv.Quantity, inv.OccurredAt, inv.Note, ruleID,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	return id, nil
}

func (r *Repo) Recent(ctx context.Context, limit int) ([]Investment, error) {
	const q = `
		SELECT id, kind, name, amount_paise, quantity, occurred_at, note,
		       COALESCE(recurring_rule_id, 0)
		FROM investments
		ORDER BY occurred_at DESC, id DESC
		LIMIT $1`
	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []Investment
	for rows.Next() {
		var inv Investment
		var kind string
		if err := rows.Scan(&inv.ID, &kind, &inv.Name, &inv.Amount, &inv.Quantity, &inv.OccurredAt, &inv.Note, &inv.RecurringRuleID); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		inv.Kind = Kind(kind)
		out = append(out, inv)
	}
	return out, rows.Err()
}
