package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/rishabh/kosha/internal/analyst"
	"github.com/rishabh/kosha/internal/analytics"
	"github.com/rishabh/kosha/internal/asset"
	"github.com/rishabh/kosha/internal/config"
	"github.com/rishabh/kosha/internal/dashboard"
	"github.com/rishabh/kosha/internal/db"
	"github.com/rishabh/kosha/internal/digest"
	"github.com/rishabh/kosha/internal/goal"
	khttp "github.com/rishabh/kosha/internal/http"
	"github.com/rishabh/kosha/internal/investment"
	"github.com/rishabh/kosha/internal/llm"
	"github.com/rishabh/kosha/internal/parser"
	"github.com/rishabh/kosha/internal/pricer"
	"github.com/rishabh/kosha/internal/recurring"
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
	investRepo := investment.NewRepo(pool)
	ruleRepo := recurring.NewRepo(pool)
	assetRepo := asset.NewRepo(pool)
	goalRepo := goal.NewRepo(pool)
	stateRepo := digest.NewStateRepo(pool)
	analyticsSvc := analytics.New(pool, assetRepo)
	handler := telegram.NewHandler(repo, loc)

	llmClient := llm.NewClient(llm.Options{
		BaseURL: cfg.OpenRouterBaseURL,
		APIKey:  cfg.OpenRouterAPIKey,
		Model:   cfg.ParserModel,
	})
	parserInst := parser.New(llmClient, loc)

	reasonerClient := llm.NewClient(llm.Options{
		BaseURL: cfg.OpenRouterBaseURL,
		APIKey:  cfg.OpenRouterAPIKey,
		Model:   cfg.ReasonerModel,
	})
	analystSvc := analyst.New(reasonerClient)
	snapBuilder := analyst.NewBuilder(analyticsSvc, goalRepo)

	handler.SetParser(parserInst)
	handler.SetInvestRepo(investRepo)
	handler.SetRuleRepo(ruleRepo)
	handler.SetAssetRepo(assetRepo)
	handler.SetAnalytics(analyticsSvc)
	handler.SetGoalRepo(goalRepo)
	handler.SetAnalyst(analystSvc)
	handler.SetSnapshotBuilder(snapBuilder)

	bot, err := telegram.NewBot(cfg.TelegramBotToken, cfg.TelegramAllowedUserID, handler, log)
	if err != nil {
		log.Error("bot init", "err", err)
		os.Exit(1)
	}

	digestGen := digest.NewGenerator(snapBuilder, analystSvc, bot, stateRepo, loc, log)
	handler.SetDigester(digestGen)

	dash, err := dashboard.New(dashboard.Options{
		User:         cfg.DashboardUser,
		Password:     cfg.DashboardPassword,
		Loc:          loc,
		Analytics:    analyticsSvc,
		Transactions: repo,
		Assets:       assetRepo,
		Goals:        goalRepo,
		Logger:       log,
	})
	if err != nil {
		log.Error("dashboard init", "err", err)
		os.Exit(1)
	}

	smsHandler := khttp.NewSMSHandler(repo, parserInst, cfg.SMSWebhookSecret)
	httpServer := khttp.NewServer(":"+cfg.HTTPPort, smsHandler, dash, log)

	scheduler := recurring.NewScheduler(ruleRepo, investRepo, log)
	mfClient := pricer.NewMFAPIClient(pricer.DefaultMFAPIBaseURL)
	priceService := pricer.NewService(assetRepo, mfClient, log)

	log.Info("kosha starting")

	var wg sync.WaitGroup
	wg.Add(5)

	var botErr, httpErr error
	go func() {
		defer wg.Done()
		defer cancel()
		botErr = bot.Run(ctx)
	}()
	go func() {
		defer wg.Done()
		defer cancel()
		httpErr = httpServer.Run(ctx)
	}()
	go func() {
		defer wg.Done()
		defer cancel()
		scheduler.Loop(ctx, time.Hour, nil)
	}()
	go func() {
		defer wg.Done()
		defer cancel()
		priceService.Loop(ctx, 24*time.Hour)
	}()
	go func() {
		defer wg.Done()
		defer cancel()
		digestGen.Loop(ctx, 6*time.Hour)
	}()
	wg.Wait()

	if botErr != nil && !errors.Is(botErr, context.Canceled) {
		log.Error("bot run", "err", botErr)
	}
	if httpErr != nil && !errors.Is(httpErr, context.Canceled) {
		log.Error("http run", "err", httpErr)
	}
	log.Info("kosha stopped")
}
