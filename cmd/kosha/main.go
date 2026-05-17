package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rishabh/kosha/internal/config"
	"github.com/rishabh/kosha/internal/db"
	"github.com/rishabh/kosha/internal/llm"
	"github.com/rishabh/kosha/internal/parser"
	"github.com/rishabh/kosha/internal/telegram"
	"github.com/rishabh/kosha/internal/transaction"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	pool, err := db.Open(ctx, cfg.PostgresDSN())
	if err != nil {
		log.Error("db open", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		log.Error("db migrate", "err", err)
		os.Exit(1)
	}

	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		loc = time.UTC
	}

	repo := transaction.NewRepo(pool)
	handler := telegram.NewHandler(repo, loc)

	llmClient := llm.NewClient(llm.Options{
		BaseURL: cfg.OpenRouterBaseURL,
		APIKey:  cfg.OpenRouterAPIKey,
		Model:   cfg.ParserModel,
	})
	handler.SetParser(parser.New(llmClient, loc))

	bot, err := telegram.NewBot(cfg.TelegramBotToken, cfg.TelegramAllowedUserID, handler, log)
	if err != nil {
		log.Error("bot init", "err", err)
		os.Exit(1)
	}

	log.Info("kosha starting")
	if err := bot.Run(ctx); err != nil {
		log.Error("bot run", "err", err)
		os.Exit(1)
	}
	log.Info("kosha stopped")
}
