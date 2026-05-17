package pricer

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/rishabh/kosha/internal/asset"
)

type fakeRepo struct {
	pricable []asset.Asset
	updates  []priceUpdate
}

type priceUpdate struct {
	ID    int64
	Price int64
}

func (f *fakeRepo) ListPricable(ctx context.Context) ([]asset.Asset, error) {
	return f.pricable, nil
}

func (f *fakeRepo) UpdatePrice(ctx context.Context, id int64, pricePaise int64, asOf time.Time) error {
	f.updates = append(f.updates, priceUpdate{ID: id, Price: pricePaise})
	return nil
}

type fakeMF struct {
	prices map[string]int64
	err    error
}

func (f *fakeMF) LatestNAV(ctx context.Context, code string) (int64, time.Time, error) {
	if f.err != nil {
		return 0, time.Time{}, f.err
	}
	p, ok := f.prices[code]
	if !ok {
		return 0, time.Time{}, errors.New("not found")
	}
	return p, time.Now(), nil
}

func nopLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestService_RunOnce_UpdatesMutualFunds(t *testing.T) {
	r := &fakeRepo{pricable: []asset.Asset{
		{ID: 1, Kind: asset.MutualFund, ExternalID: "120503"},
		{ID: 2, Kind: asset.MutualFund, ExternalID: "999999"}, // not in fake → skipped
		{ID: 3, Kind: asset.Stock, ExternalID: "INFY.NS"},     // stock silently skipped
	}}
	mf := &fakeMF{prices: map[string]int64{"120503": 5012}}
	s := NewService(r, mf, nopLog())

	n, err := s.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if n != 1 {
		t.Errorf("updated = %d, want 1", n)
	}
	if len(r.updates) != 1 || r.updates[0].ID != 1 || r.updates[0].Price != 5012 {
		t.Errorf("updates = %+v", r.updates)
	}
}

func TestService_RunOnce_MFErrorDoesNotKillLoop(t *testing.T) {
	r := &fakeRepo{pricable: []asset.Asset{
		{ID: 1, Kind: asset.MutualFund, ExternalID: "120503"},
		{ID: 2, Kind: asset.MutualFund, ExternalID: "120504"},
	}}
	mf := &fakeMF{prices: map[string]int64{"120504": 7777}}
	s := NewService(r, mf, nopLog())

	n, _ := s.RunOnce(context.Background())
	if n != 1 {
		t.Errorf("updated = %d, want 1 (one failed, one succeeded)", n)
	}
}
