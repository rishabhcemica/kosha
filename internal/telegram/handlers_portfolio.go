package telegram

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

func (h *Handler) handlePortfolio(ctx context.Context) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	breakdown, err := h.assets.PortfolioBreakdown(ctx)
	if err != nil {
		return "", fmt.Errorf("portfolio breakdown: %w", err)
	}
	if len(breakdown) == 0 {
		return "No assets to value yet. Try /asset-add-mf or /asset-add.", nil
	}
	kinds := make([]string, 0, len(breakdown))
	for k := range breakdown {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	var b strings.Builder
	var total float64
	b.WriteString("Portfolio:\n")
	for _, k := range kinds {
		v := breakdown[k]
		fmt.Fprintf(&b, "  %s: ₹%.2f\n", k, v)
		total += v
	}
	fmt.Fprintf(&b, "Total: ₹%.2f", total)
	return b.String(), nil
}
