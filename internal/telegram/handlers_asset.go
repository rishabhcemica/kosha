package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/rishabh/kosha/internal/asset"
)

func (h *Handler) handleAssetAdd(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) != 3 {
		return "Usage: /asset-add <kind> <name> <rupees>  (name must be a single token; use _ for spaces)", nil
	}
	kind := asset.NormalizeKind(parts[0])
	if !asset.ValidKind(string(kind)) {
		return fmt.Sprintf("Unknown asset kind %q", parts[0]), nil
	}
	name := strings.ReplaceAll(parts[1], "_", " ")
	rupees, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Value must be a positive number, got %q", parts[2]), nil
	}
	manual := int64(rupees * 100)
	a := asset.Asset{Kind: kind, Name: name, Quantity: 1, ManualValuePaise: &manual}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Asset %d added: %s (%s) at ₹%.2f", id, name, kind, rupees), nil
}

func (h *Handler) handleAssetAddMF(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) != 3 {
		return "Usage: /asset-add-mf <scheme_code> <name> <quantity>  (name as single token; use _ for spaces)", nil
	}
	code := strings.TrimSpace(parts[0])
	name := strings.ReplaceAll(parts[1], "_", " ")
	qty, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || qty <= 0 {
		return fmt.Sprintf("Quantity must be positive, got %q", parts[2]), nil
	}
	a := asset.Asset{Kind: asset.MutualFund, Name: name, ExternalID: code, Quantity: qty}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Mutual fund asset %d added: %s (code %s, %.4f units)", id, name, code, qty), nil
}

func (h *Handler) handleAssetAddStock(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) != 3 {
		return "Usage: /asset-add-stock <ticker> <name> <quantity>  (name as single token)", nil
	}
	ticker := strings.ToUpper(strings.TrimSpace(parts[0]))
	name := strings.ReplaceAll(parts[1], "_", " ")
	qty, err := strconv.ParseFloat(parts[2], 64)
	if err != nil || qty <= 0 {
		return fmt.Sprintf("Quantity must be positive, got %q", parts[2]), nil
	}
	a := asset.Asset{Kind: asset.Stock, Name: name, ExternalID: ticker, Quantity: qty}
	id, err := h.assets.Create(ctx, a)
	if err != nil {
		return "", fmt.Errorf("asset create: %w", err)
	}
	return fmt.Sprintf("Stock asset %d added: %s (%s, %.4f shares). Use /asset-set-value to set current value.", id, name, ticker, qty), nil
}

func (h *Handler) handleAssetList(ctx context.Context) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	rows, err := h.assets.ListActive(ctx)
	if err != nil {
		return "", fmt.Errorf("asset list: %w", err)
	}
	if len(rows) == 0 {
		return "No assets yet. Try /asset-add-mf 120503 \"Axis Bluechip\" 12.34", nil
	}
	var b strings.Builder
	b.WriteString("Active assets:\n")
	for _, a := range rows {
		fmt.Fprintf(&b, "%d. %s (%s) — ₹%.2f\n", a.ID, a.Name, a.Kind, a.ValueRupees())
	}
	return b.String(), nil
}

func (h *Handler) handleAssetSetValue(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	parts := strings.Fields(args)
	if len(parts) != 2 {
		return "Usage: /asset-set-value <id> <rupees>", nil
	}
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || id <= 0 {
		return fmt.Sprintf("Invalid id %q", parts[0]), nil
	}
	rupees, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Value must be a positive number, got %q", parts[1]), nil
	}
	if err := h.assets.SetManualValue(ctx, id, int64(rupees*100)); err != nil {
		return "", fmt.Errorf("asset set value: %w", err)
	}
	return fmt.Sprintf("Asset %d value set to ₹%.2f", id, rupees), nil
}

func (h *Handler) handleAssetRemove(ctx context.Context, args string) (string, error) {
	if h.assets == nil {
		return "Asset commands not configured.", nil
	}
	id, err := strconv.ParseInt(strings.TrimSpace(args), 10, 64)
	if err != nil || id <= 0 {
		return "Usage: /asset-remove <id>", nil
	}
	if err := h.assets.Deactivate(ctx, id); err != nil {
		return "", fmt.Errorf("asset deactivate: %w", err)
	}
	return fmt.Sprintf("Asset %d removed.", id), nil
}
