package transaction

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/db"
	tcpg "github.com/testcontainers/testcontainers-go/modules/postgres"
)

func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pg, err := tcpg.Run(ctx, "postgres:16-alpine",
		tcpg.WithDatabase("kosha"),
		tcpg.WithUsername("kosha"),
		tcpg.WithPassword("kosha"),
		tcpg.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })

	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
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

func TestRepo_CreateAndList(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	tx := Transaction{
		Amount:     50000, // ₹500
		Direction:  Debit,
		Category:   "food",
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		Note:       "lunch",
		Source:     SourceTelegram,
	}
	id, err := repo.Create(ctx, tx)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero id")
	}

	list, err := repo.RecentByUser(ctx, 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("got %d rows, want 1", len(list))
	}
	if list[0].Amount != 50000 || list[0].Category != "food" {
		t.Errorf("row mismatch: %+v", list[0])
	}
}

func TestRepo_CreateIfAbsent_DedupsByHash(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	tx := Transaction{
		Amount:     10000,
		Direction:  Debit,
		Category:   "food",
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		Note:       "dedup test",
		Source:     SourceTelegram,
	}
	hash := "abc123"

	id1, created1, err := repo.CreateIfAbsent(ctx, tx, hash)
	if err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if !created1 {
		t.Fatal("expected created=true on first insert")
	}

	id2, created2, err := repo.CreateIfAbsent(ctx, tx, hash)
	if err != nil {
		t.Fatalf("second insert: %v", err)
	}
	if created2 {
		t.Fatal("expected created=false on duplicate hash")
	}
	if id1 != id2 {
		t.Fatalf("expected same id; got id1=%d id2=%d", id1, id2)
	}

	list, err := repo.RecentByUser(ctx, 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 row, got %d", len(list))
	}
}

func TestRepo_CreateIfAbsent_EmptyHashFallsBackToCreate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	tx := Transaction{
		Amount:     20000,
		Direction:  Credit,
		Category:   "income",
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		Note:       "no dedup",
		Source:     SourceTelegram,
	}

	id1, created1, err := repo.CreateIfAbsent(ctx, tx, "")
	if err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if !created1 {
		t.Fatal("expected created=true")
	}

	id2, created2, err := repo.CreateIfAbsent(ctx, tx, "")
	if err != nil {
		t.Fatalf("second insert: %v", err)
	}
	if !created2 {
		t.Fatal("expected created=true for empty hash")
	}
	if id1 == id2 {
		t.Fatal("expected different ids for empty-hash inserts")
	}

	list, err := repo.RecentByUser(ctx, 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(list))
	}
}
