package goal

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/db"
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

func TestRepo_SetAndGetActive(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	// Nothing yet
	g, err := repo.GetActive(ctx)
	if err != nil {
		t.Fatalf("get active: %v", err)
	}
	if g != nil {
		t.Fatal("expected nil goal initially")
	}

	// Set first goal
	id, err := repo.SetActive(ctx, Goal{Kind: MonthlySavings, TargetPaise: 2_000_000, Description: "save 20k/mo"})
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero id")
	}
	g, err = repo.GetActive(ctx)
	if err != nil || g == nil || g.ID != id || g.TargetPaise != 2_000_000 {
		t.Errorf("got %+v err=%v", g, err)
	}

	// Set second goal — first should be deactivated
	id2, err := repo.SetActive(ctx, Goal{Kind: EmergencyFund, TargetPaise: 30_000_000, Description: "6mo"})
	if err != nil {
		t.Fatalf("set2: %v", err)
	}
	if id2 == id {
		t.Error("expected new goal id")
	}
	g, _ = repo.GetActive(ctx)
	if g == nil || g.ID != id2 || g.Kind != EmergencyFund {
		t.Errorf("active = %+v, want emergency", g)
	}
}
