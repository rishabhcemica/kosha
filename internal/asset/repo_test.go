package asset

import (
	"context"
	"testing"
	"time"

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

func TestRepo_CRUDAndPortfolio(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	// Mutual fund — priceable
	mfID, err := repo.Create(ctx, Asset{Kind: MutualFund, Name: "Axis", ExternalID: "120503", Quantity: 12.34})
	if err != nil {
		t.Fatalf("create mf: %v", err)
	}
	// Property — manual value
	propID, err := repo.Create(ctx, Asset{Kind: Property, Name: "Land", Quantity: 1, ManualValuePaise: ptrI64(500000000)})
	if err != nil {
		t.Fatalf("create prop: %v", err)
	}
	// Stock — no price yet
	if _, err := repo.Create(ctx, Asset{Kind: Stock, Name: "INFY", ExternalID: "INFY.NS", Quantity: 100}); err != nil {
		t.Fatalf("create stock: %v", err)
	}

	// Price the MF
	if err := repo.UpdatePrice(ctx, mfID, 50000, time.Now().UTC()); err != nil {
		t.Fatalf("update price: %v", err)
	}

	got, err := repo.Get(ctx, mfID)
	if err != nil {
		t.Fatalf("get mf: %v", err)
	}
	if got.LastPricePaise == nil || *got.LastPricePaise != 50000 {
		t.Errorf("price = %v, want 50000", got.LastPricePaise)
	}

	// Listing
	all, err := repo.ListActive(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("active = %d, want 3", len(all))
	}

	// Priceable
	pri, err := repo.ListPricable(ctx)
	if err != nil {
		t.Fatalf("pricable: %v", err)
	}
	if len(pri) != 2 {
		t.Errorf("pricable = %d, want 2 (mf + stock)", len(pri))
	}

	// Deactivate property
	if err := repo.Deactivate(ctx, propID); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	after, _ := repo.ListActive(ctx)
	if len(after) != 2 {
		t.Errorf("active after deactivate = %d, want 2", len(after))
	}

	// Portfolio breakdown (after deactivating property, only mf is valued — stock has no price)
	pb, err := repo.PortfolioBreakdown(ctx)
	if err != nil {
		t.Fatalf("portfolio: %v", err)
	}
	mfVal := pb["mutual_fund"]
	want := 12.34 * 500.0 // quantity × ₹500
	if mfVal < want-0.01 || mfVal > want+0.01 {
		t.Errorf("mf portfolio value = %v, want ≈%v", mfVal, want)
	}
}

func TestRepo_SetManualValue(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	pool := newTestPool(t)
	repo := NewRepo(pool)

	id, _ := repo.Create(ctx, Asset{Kind: Property, Name: "Land", Quantity: 1, ManualValuePaise: ptrI64(100)})
	if err := repo.SetManualValue(ctx, id, 50000000); err != nil {
		t.Fatalf("set value: %v", err)
	}
	got, _ := repo.Get(ctx, id)
	if got.ManualValuePaise == nil || *got.ManualValuePaise != 50000000 {
		t.Errorf("manual value = %v, want 50000000", got.ManualValuePaise)
	}
}
