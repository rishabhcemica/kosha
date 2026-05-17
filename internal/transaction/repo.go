package transaction

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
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

// CreateIfAbsent inserts a transaction idempotently. If dedupHash is empty it
// behaves like Create (always inserts). If dedupHash is non-empty it uses an
// ON CONFLICT … DO NOTHING upsert: returns the existing id with created=false
// when the hash is already present.
func (r *Repo) CreateIfAbsent(ctx context.Context, t Transaction, dedupHash string) (id int64, created bool, err error) {
	t.Category = category.Normalize(t.Category)
	if err := t.Validate(); err != nil {
		return 0, false, fmt.Errorf("validate: %w", err)
	}

	if dedupHash == "" {
		id, err := r.Create(ctx, t)
		return id, true, err
	}

	const q = `
		INSERT INTO transactions (amount_paise, direction, category, occurred_at, note, source, dedup_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (dedup_hash) WHERE dedup_hash IS NOT NULL DO NOTHING
		RETURNING id`

	scanErr := r.pool.QueryRow(ctx, q,
		t.Amount, string(t.Direction), t.Category, t.OccurredAt, t.Note, string(t.Source), dedupHash,
	).Scan(&id)

	if scanErr == nil {
		return id, true, nil
	}
	if !errors.Is(scanErr, pgx.ErrNoRows) {
		return 0, false, fmt.Errorf("insert: %w", scanErr)
	}

	// Conflict — fetch existing id.
	const sel = `SELECT id FROM transactions WHERE dedup_hash = $1`
	if err := r.pool.QueryRow(ctx, sel, dedupHash).Scan(&id); err != nil {
		return 0, false, fmt.Errorf("lookup existing: %w", err)
	}
	return id, false, nil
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
