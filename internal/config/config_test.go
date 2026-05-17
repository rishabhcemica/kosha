package config

import (
	"testing"
)

func TestLoad_MissingBotToken(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for missing TELEGRAM_BOT_TOKEN, got nil")
	}
}

func TestLoad_HappyPath(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "abc")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")
	t.Setenv("OPENROUTER_API_KEY", "key")

	c, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.TelegramBotToken != "abc" {
		t.Errorf("bot token = %q, want abc", c.TelegramBotToken)
	}
	if c.TelegramAllowedUserID != 42 {
		t.Errorf("allowed user = %d, want 42", c.TelegramAllowedUserID)
	}
	want := "postgres://u:p@h:5432/d?sslmode=disable"
	if c.PostgresDSN() != want {
		t.Errorf("DSN = %q, want %q", c.PostgresDSN(), want)
	}
}

func TestLoad_LLMDefaults(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "abc")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")
	t.Setenv("OPENROUTER_API_KEY", "key")

	c, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.OpenRouterAPIKey != "key" {
		t.Errorf("OpenRouterAPIKey = %q, want key", c.OpenRouterAPIKey)
	}
	if c.OpenRouterBaseURL != "https://openrouter.ai/api/v1" {
		t.Errorf("OpenRouterBaseURL = %q, want https://openrouter.ai/api/v1", c.OpenRouterBaseURL)
	}
	if c.ParserModel != "anthropic/claude-haiku-4-5" {
		t.Errorf("ParserModel = %q, want anthropic/claude-haiku-4-5", c.ParserModel)
	}
	if c.ReasonerModel != "anthropic/claude-opus-4-7" {
		t.Errorf("ReasonerModel = %q, want anthropic/claude-opus-4-7", c.ReasonerModel)
	}
}

func TestLoad_MissingOpenRouterKey(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "abc")
	t.Setenv("TELEGRAM_ALLOWED_USER_ID", "42")
	t.Setenv("POSTGRES_HOST", "h")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "d")
	t.Setenv("POSTGRES_USER", "u")
	t.Setenv("POSTGRES_PASSWORD", "p")
	t.Setenv("OPENROUTER_API_KEY", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for missing OPENROUTER_API_KEY, got nil")
	}
}
