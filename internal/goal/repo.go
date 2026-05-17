package goal

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// SetActive deactivates the current active goal (if any) and inserts a new active one.
// Runs in a single transaction so the unique partial index constraint is never violated.
func (r *Repo) SetActive(ctx context.Context, g Goal) (int64, error) {
	g.Kind = NormalizeKind(string(g.Kind))
	if err := g.Validate(); err != nil {
		return 0, fmt.Errorf("validate: %w", err)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `UPDATE financial_goals SET active = FALSE WHERE active = TRUE`); err != nil {
		return 0, fmt.Errorf("deactivate prev: %w", err)
	}
	var id int64
	err = tx.QueryRow(ctx,
		`INSERT INTO financial_goals (kind, description, target_paise, active)
		 VALUES ($1, $2, $3, TRUE)
		 RETURNING id`,
		string(g.Kind), g.Description, g.TargetPaise,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	return id, nil
}

func (r *Repo) GetActive(ctx context.Context) (*Goal, error) {
	const q = `
		SELECT id, kind, description, target_paise, active, created_at, updated_at
		FROM financial_goals
		WHERE active = TRUE
		LIMIT 1`
	var g Goal
	var kind string
	err := r.pool.QueryRow(ctx, q).Scan(&g.ID, &kind, &g.Description, &g.TargetPaise, &g.Active, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("query: %w", err)
	}
	g.Kind = Kind(kind)
	return &g, nil
}
