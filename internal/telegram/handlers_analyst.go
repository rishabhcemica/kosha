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
