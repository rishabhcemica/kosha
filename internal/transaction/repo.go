package transaction

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/category"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) Create(ctx context.Context, t Transaction) (int64, error) {
	t.Category = category.Normalize(t.Category)
	if err := t.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	const q = `
		INSERT INTO transactions (amount_paise, direction, category, occurred_at, note, source)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q,
		t.Amount, string(t.Direction), t.Category, t.OccurredAt, t.Note, string(t.Source),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	return id, nil
}

func (r *Repo) RecentByUser(ctx context.Context, limit int) ([]Transaction, error) {
	const q = `
		SELECT id, amount_paise, direction, category, occurred_at, note, source
		FROM transactions
		ORDER BY occurred_at DESC, id DESC
		LIMIT $1`
	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	var out []Transaction
	for rows.Next() {
		var t Transaction
		var dir, src string
		if err := rows.Scan(&t.ID, &t.Amount, &dir, &t.Category, &t.OccurredAt, &t.Note, &src); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		t.Direction = Direction(dir)
		t.Source = Source(src)
		out = append(out, t)
	}
	return out, rows.Err()
}
