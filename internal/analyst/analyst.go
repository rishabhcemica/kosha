package analyst

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/rishabh/kosha/internal/llm"
)

type LLMClient interface {
	Complete(ctx context.Context, req llm.Request) (llm.Response, error)
}

type Analyst struct {
	llm LLMClient
}

func New(c LLMClient) *Analyst {
	return &Analyst{llm: c}
}

const answerSystem = `You are a careful, concise personal finance advisor. You will be given a user question and a JSON snapshot of their finances. Answer the user's question using the snapshot data. Reply in 1-3 short sentences. Always use Indian Rupees (₹) and round to nearest rupee. Do not invent numbers — if the data is missing, say so.`

const suggestSystem = `You are a careful, concise personal finance advisor. You will be given a JSON snapshot of the user's finances including their financial goal. Produce a single prescriptive recommendation in 1-2 sentences that helps them get closer to their goal. Be concrete (give specific rupee amounts and category names from the snapshot). Always use Indian Rupees (₹) and round to nearest rupee. Do not invent numbers.`

func (a *Analyst) Answer(ctx context.Context, question string, snap Snapshot) (string, error) {
	snapJSON, err := json.Marshal(snap)
	if err != nil {
		return "", fmt.Errorf("marshal snapshot: %w", err)
	}
	user := fmt.Sprintf("User question: %s\n\nSnapshot:\n%s", question, string(snapJSON))
	resp, err := a.llm.Complete(ctx, llm.Request{System: answerSystem, User: user})
	if err != nil {
		return "", fmt.Errorf("llm: %w", err)
	}
	return resp.Content, nil
}

func (a *Analyst) Suggest(ctx context.Context, snap Snapshot) (string, error) {
	if snap.GoalKind == "" {
		return "Set a goal first with /goal-set so suggestions can be tailored to it.", nil
	}
	snapJSON, err := json.Marshal(snap)
	if err != nil {
		return "", fmt.Errorf("marshal snapshot: %w", err)
	}
	user := fmt.Sprintf("Snapshot:\n%s", string(snapJSON))
	resp, err := a.llm.Complete(ctx, llm.Request{System: suggestSystem, User: user})
	if err != nil {
		return "", fmt.Errorf("llm: %w", err)
	}
	return resp.Content, nil
}
