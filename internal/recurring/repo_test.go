package recurring

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/db"
	"github.com/rishabh/kosha/internal/investment"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pg, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("kosha"),
		postgres.WithUsername("kosha"),
		postgres.WithPassword("kosha"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })

	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("dsn: %v", err)
	}
	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

func TestRepo_CreateActiveAndExecute(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	r := Rule{
		EntityKind:     EntityInvestment,
		InvestmentKind: investment.MutualFund,
		Name:           "Axis Bluechip",
		Amount:         500000,
		Quantity:       0,
		DayOfMonth:     5,
		Active:         true,
	}
	id, err := repo.Create(ctx, r)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero id")
	}

	now := time.Date(2026, 5, 5, 9, 0, 0, 0, time.UTC)
	due, err := repo.DueAsOf(ctx, now)
	if err != nil {
		t.Fatalf("due: %v", err)
	}
	if len(due) != 1 {
		t.Fatalf("got %d due, want 1", len(due))
	}

	if err := repo.MarkExecuted(ctx, id, now); err != nil {
		t.Fatalf("mark: %v", err)
	}

	due2, _ := repo.DueAsOf(ctx, now)
	if len(due2) != 0 {
		t.Errorf("after execute, due should be empty, got %d", len(due2))
	}

	// next month should be due again
	nextMonth := time.Date(2026, 6, 5, 9, 0, 0, 0, time.UTC)
	due3, _ := repo.DueAsOf(ctx, nextMonth)
	if len(due3) != 1 {
		t.Errorf("next month should be due, got %d", len(due3))
	}

	// deactivate stops future dues
	if err := repo.Deactivate(ctx, id); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	due4, _ := repo.DueAsOf(ctx, nextMonth)
	if len(due4) != 0 {
		t.Errorf("after deactivate, should not be due, got %d", len(due4))
	}
}
