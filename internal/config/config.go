package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	TelegramBotToken      string
	TelegramAllowedUserID int64
	PostgresHost          string
	PostgresPort          string
	PostgresDB            string
	PostgresUser          string
	PostgresPassword      string
	LogLevel              string
	OpenRouterAPIKey      string
	OpenRouterBaseURL     string
	ParserModel           string
	ReasonerModel         string
	HTTPPort              string
	SMSWebhookSecret      string
	DashboardUser         string
	DashboardPassword     string
}

func Load() (Config, error) {
	c := Config{
		TelegramBotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		PostgresHost:     os.Getenv("POSTGRES_HOST"),
		PostgresPort:     os.Getenv("POSTGRES_PORT"),
		PostgresDB:       os.Getenv("POSTGRES_DB"),
		PostgresUser:     os.Getenv("POSTGRES_USER"),
		PostgresPassword: os.Getenv("POSTGRES_PASSWORD"),
		LogLevel:         orDefault(os.Getenv("APP_LOG_LEVEL"), "info"),
	}

	if c.TelegramBotToken == "" {
		return c, fmt.Errorf("TELEGRAM_BOT_TOKEN is required")
	}
	uidStr := os.Getenv("TELEGRAM_ALLOWED_USER_ID")
	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil {
		return c, fmt.Errorf("TELEGRAM_ALLOWED_USER_ID must be an integer: %w", err)
	}
	c.TelegramAllowedUserID = uid

	for _, kv := range [][2]string{
		{"POSTGRES_HOST", c.PostgresHost},
		{"POSTGRES_PORT", c.PostgresPort},
		{"POSTGRES_DB", c.PostgresDB},
		{"POSTGRES_USER", c.PostgresUser},
		{"POSTGRES_PASSWORD", c.PostgresPassword},
	} {
		if kv[1] == "" {
			return c, fmt.Errorf("%s is required", kv[0])
		}
	}

	c.OpenRouterAPIKey = os.Getenv("OPENROUTER_API_KEY")
	if c.OpenRouterAPIKey == "" {
		return c, fmt.Errorf("OPENROUTER_API_KEY is required")
	}
	c.OpenRouterBaseURL = orDefault(os.Getenv("OPENROUTER_BASE_URL"), "https://openrouter.ai/api/v1")
	c.ParserModel = orDefault(os.Getenv("KOSHA_PARSER_MODEL"), "anthropic/claude-haiku-4-5")
	c.ReasonerModel = orDefault(os.Getenv("KOSHA_REASONER_MODEL"), "anthropic/claude-opus-4-7")

	c.HTTPPort = orDefault(os.Getenv("HTTP_PORT"), "8080")
	c.SMSWebhookSecret = os.Getenv("SMS_WEBHOOK_SECRET")
	if c.SMSWebhookSecret == "" {
		return c, fmt.Errorf("SMS_WEBHOOK_SECRET is required")
	}

	c.DashboardUser = os.Getenv("DASHBOARD_USER")
	c.DashboardPassword = os.Getenv("DASHBOARD_PASSWORD")
	if c.DashboardUser == "" || c.DashboardPassword == "" {
		return c, fmt.Errorf("DASHBOARD_USER and DASHBOARD_PASSWORD are required")
	}

	return c, nil
}

func (c Config) PostgresDSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable",
		c.PostgresUser, c.PostgresPassword, c.PostgresHost, c.PostgresPort, c.PostgresDB)
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}
