package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/rishabh/kosha/internal/goal"
)

func (h *Handler) handleGoalSet(ctx context.Context, args string) (string, error) {
	if h.goals == nil {
		return "Goal commands not configured.", nil
	}
	parts := strings.SplitN(strings.TrimSpace(args), " ", 3)
	if len(parts) < 3 {
		return "Usage: /goal-set <kind> <rupees> <description>\nKinds: monthly_savings, emergency_fund, other", nil
	}
	kind := goal.NormalizeKind(parts[0])
	if !goal.ValidKind(string(kind)) {
		return fmt.Sprintf("Unknown goal kind %q. Valid: monthly_savings, emergency_fund, other", parts[0]), nil
	}
	rupees, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || rupees <= 0 {
		return fmt.Sprintf("Target must be a positive number, got %q", parts[1]), nil
	}
	g := goal.Goal{
		Kind:        kind,
		Description: strings.TrimSpace(parts[2]),
		TargetPaise: int64(rupees * 100),
	}
	id, err := h.goals.SetActive(ctx, g)
	if err != nil {
		return "", fmt.Errorf("goal set: %w", err)
	}
	return fmt.Sprintf("Goal set (id %d): %s — ₹%.2f", id, kind, rupees), nil
}

func (h *Handler) handleGoalShow(ctx context.Context) (string, error) {
	if h.goals == nil {
		return "Goal commands not configured.", nil
	}
	g, err := h.goals.GetActive(ctx)
	if err != nil {
		return "", fmt.Errorf("goal get: %w", err)
	}
	if g == nil {
		return "No active goal. Try /goal-set monthly_savings 20000 save 20k/month", nil
	}
	return fmt.Sprintf("Active goal: %s — ₹%.2f\n%s", g.Kind, g.TargetRupees(), g.Description), nil
}
