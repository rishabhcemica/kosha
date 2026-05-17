package analytics

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rishabh/kosha/internal/asset"
	"github.com/rishabh/kosha/internal/db"
	"github.com/rishabh/kosha/internal/transaction"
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

func mustInsertTx(t *testing.T, repo *transaction.Repo, amount int64, dir transaction.Direction, cat string, at time.Time) {
	t.Helper()
	_, err := repo.Create(context.Background(), transaction.Transaction{
		Amount: amount, Direction: dir, Category: cat,
		OccurredAt: at, Source: transaction.SourceTelegram,
	})
	if err != nil {
		t.Fatalf("insert tx: %v", err)
	}
}

func TestSpendingByCategory(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	txRepo := transaction.NewRepo(pool)
	a := New(pool, asset.NewRepo(pool))

	may := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	apr := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)

	mustInsertTx(t, txRepo, 50000, transaction.Debit, "food", may)
	mustInsertTx(t, txRepo, 20000, transaction.Debit, "food", may)
	mustInsertTx(t, txRepo, 100000, transaction.Debit, "shopping", may)
	mustInsertTx(t, txRepo, 99999, transaction.Credit, "income", may) // ignored by spending
	mustInsertTx(t, txRepo, 30000, transaction.Debit, "food", apr)    // wrong month

	may1 := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	got, err := a.SpendingByCategory(ctx, may1)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got["food"] != 700 {
		t.Errorf("food = %v, want 700 (₹500+₹200)", got["food"])
	}
	if got["shopping"] != 1000 {
		t.Errorf("shopping = %v, want 1000", got["shopping"])
	}
	if _, has := got["income"]; has {
		t.Errorf("income should not appear in spending")
	}
}

func TestCashFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	txRepo := transaction.NewRepo(pool)
	a := New(pool, asset.NewRepo(pool))

	may := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	apr := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)

	mustInsertTx(t, txRepo, 5000000, transaction.Credit, "income", apr)
	mustInsertTx(t, txRepo, 3000000, transaction.Debit, "rent", apr)
	mustInsertTx(t, txRepo, 5000000, transaction.Credit, "income", may)
	mustInsertTx(t, txRepo, 100000, transaction.Debit, "food", may)

	asOf := time.Date(2026, 5, 17, 0, 0, 0, 0, time.UTC)
	rows, err := a.CashFlow(ctx, 2, asOf)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("len = %d, want 2", len(rows))
	}
	if rows[0].Month.Month() != time.April || rows[1].Month.Month() != time.May {
		t.Errorf("month order wrong: %v %v", rows[0].Month, rows[1].Month)
	}
	if rows[0].CreditsRupees != 50000 || rows[0].DebitsRupees != 30000 {
		t.Errorf("april: %+v", rows[0])
	}
	if rows[1].CreditsRupees != 50000 || rows[1].DebitsRupees != 1000 {
		t.Errorf("may: %+v", rows[1])
	}
}

func TestMonthlySpendSeries(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	txRepo := transaction.NewRepo(pool)
	a := New(pool, asset.NewRepo(pool))

	// Three months of spending
	mustInsertTx(t, txRepo, 1000000, transaction.Debit, "food",
		time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC))
	mustInsertTx(t, txRepo, 2000000, transaction.Debit, "food",
		time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC))
	mustInsertTx(t, txRepo, 1500000, transaction.Debit, "food",
		time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC))

	asOf := time.Date(2026, 5, 17, 0, 0, 0, 0, time.UTC)
	series, err := a.MonthlySpendSeries(ctx, 3, asOf)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(series) != 3 {
		t.Fatalf("len = %d, want 3", len(series))
	}
	if series[0] != 10000 || series[1] != 20000 || series[2] != 15000 {
		t.Errorf("series = %v, want [10000 20000 15000]", series)
	}
}

func TestNetWorth_NoAssets(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	a := New(pool, asset.NewRepo(pool))
	v, err := a.NetWorth(ctx)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if v != 0 {
		t.Errorf("net worth = %v, want 0", v)
	}
}
