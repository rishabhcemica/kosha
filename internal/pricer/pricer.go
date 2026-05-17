package pricer

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/rishabh/kosha/internal/asset"
)

type AssetRepo interface {
	ListPricable(ctx context.Context) ([]asset.Asset, error)
	UpdatePrice(ctx context.Context, id int64, pricePaise int64, asOf time.Time) error
}

type MutualFundClient interface {
	LatestNAV(ctx context.Context, schemeCode string) (int64, time.Time, error)
}

type Service struct {
	repo AssetRepo
	mf   MutualFundClient
	log  *slog.Logger
}

func NewService(repo AssetRepo, mf MutualFundClient, log *slog.Logger) *Service {
	return &Service{repo: repo, mf: mf, log: log}
}

// RunOnce refreshes every priceable asset. Returns the number of successful updates.
// Per-asset failures are logged but do not abort the run.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	rows, err := s.repo.ListPricable(ctx)
	if err != nil {
		return 0, fmt.Errorf("list pricable: %w", err)
	}
	updated := 0
	for _, a := range rows {
		switch a.Kind {
		case asset.MutualFund:
			price, when, err := s.mf.LatestNAV(ctx, a.ExternalID)
			if err != nil {
				s.log.Warn("mf price refresh failed", "asset", a.ID, "code", a.ExternalID, "err", err)
				continue
			}
			if err := s.repo.UpdatePrice(ctx, a.ID, price, when); err != nil {
				s.log.Warn("mf price store failed", "asset", a.ID, "err", err)
				continue
			}
			updated++
		default:
			// Stock/FD/Crypto/Gold pricing not implemented yet — silently skip.
			// Users update these via /asset-set-value.
		}
	}
	return updated, nil
}

// Loop refreshes prices once on startup, then every `interval` until ctx is cancelled.
func (s *Service) Loop(ctx context.Context, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		n, err := s.RunOnce(ctx)
		if err != nil {
			s.log.Warn("pricer run had errors", "err", err)
		} else if n > 0 {
			s.log.Info("pricer updated assets", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
