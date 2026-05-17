package telegram

import (
	"context"
	"fmt"
	"time"
)

func (h *Handler) handleSuggest(ctx context.Context) (string, error) {
	if h.analyst == nil || h.snapshotBuilder == nil {
		return "Analyst not configured yet.", nil
	}
	snap, err := h.snapshotBuilder.Build(ctx, time.Now().In(h.loc))
	if err != nil {
		return "", fmt.Errorf("snapshot: %w", err)
	}
	out, err := h.analyst.Suggest(ctx, snap)
	if err != nil {
		return "Sorry, I couldn't generate a suggestion right now.", nil
	}
	return out, nil
}

// Digester is implemented by digest.Generator.
type Digester interface {
	Generate(ctx context.Context, now time.Time) (string, error)
}

func (h *Handler) handleDigest(ctx context.Context) (string, error) {
	if h.digester == nil {
		return "Digest not configured.", nil
	}
	return h.digester.Generate(ctx, time.Now().In(h.loc))
}
