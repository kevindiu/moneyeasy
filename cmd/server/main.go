package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/kevindiu/moneyeasy/internal/api"
	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
	"github.com/kevindiu/moneyeasy/internal/report"
)

type botActionsAdapter struct {
	store    *db.Store
	pipeline *ingest.Pipeline
}

func (a *botActionsAdapter) RecordFromText(ctx context.Context, text string) (*domain.Transaction, error) {
	return a.pipeline.RecordNaturalText(ctx, text, "telegram")
}

func (a *botActionsAdapter) RescueEvent(ctx context.Context, eventID string) (*domain.Transaction, error) {
	return a.pipeline.AutoRescueEvent(ctx, eventID)
}

func (a *botActionsAdapter) GenerateReport(ctx context.Context, period string) (string, string, error) {
	var repCfg domain.ReportSettings
	_ = a.store.GetSetting(ctx, "reports", &repCfg)
	useAI := false
	switch period {
	case "daily":
		useAI = repCfg.Daily.UseAISummary
	case "weekly":
		useAI = repCfg.Weekly.UseAISummary
	case "monthly":
		useAI = repCfg.Monthly.UseAISummary
	}
	d, err := report.Generate(ctx, a.store, llm.NewProvider, period, useAI, time.Now())
	if err != nil {
		return "", "", err
	}
	return d.Title, d.Message, nil
}

func main() {
	port := envOrDefault("PORT", "8080")
	dbPath := envOrDefault("DB_PATH", "./data/moneyeasy.db")
	staticDir := envOrDefault("STATIC_DIR", "./web/dist")
	appPassword := os.Getenv("APP_PASSWORD")

	store, err := db.Open(dbPath)
	if err != nil {
		log.Fatalf("failed to open db (%s): %v", dbPath, err)
	}
	defer store.Close()

	dispatcher := notify.NewDispatcher(store)
	pipeline := ingest.NewPipeline(store, dispatcher)
	imapPoller := ingest.NewIMAPPoller(store, pipeline)
	reportScheduler := report.NewScheduler(store, dispatcher)
	recurringScheduler := ingest.NewRecurringScheduler(store, dispatcher)
	recurringScheduler.SetOnTransactionCreated(pipeline.CheckBudgetAlert)
	tgBot := notify.NewTelegramBotService(store, &botActionsAdapter{
		store:    store,
		pipeline: pipeline,
	})

	appCtx, appCancel := context.WithCancel(context.Background())
	defer appCancel()

	var bgWG sync.WaitGroup
	runWorker := func(fn func(context.Context)) {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			fn(appCtx)
		}()
	}
	runWorker(imapPoller.Start)
	runWorker(reportScheduler.Start)
	runWorker(recurringScheduler.Start)
	runWorker(tgBot.Start)
	runWorker(func(ctx context.Context) { runEventRetentionWorker(ctx, store) })

	srv := api.NewServer(store, pipeline, dispatcher, appPassword)
	srv.SetIMAPPoller(imapPoller)
	srv.SetReportScheduler(reportScheduler)
	srv.SetRecurringScheduler(recurringScheduler)

	httpServer := &http.Server{
		Addr:              ":" + port,
		Handler:           srv.Router(staticDir),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		if appPassword == "" {
			log.Printf("WARNING: APP_PASSWORD is not set; UI/Admin APIs are accessible without authentication.")
		}
		log.Printf("MoneyEasy listening on :%s (db=%s, static=%s)", port, dbPath, staticDir)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	appCancel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("http shutdown error: %v", err)
	}

	done := make(chan struct{})
	go func() {
		bgWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		log.Printf("shutdown: background workers did not exit within timeout")
	}
	log.Println("MoneyEasy shutdown complete")
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func runEventRetentionWorker(ctx context.Context, store *db.Store) {
	prune := func() {
		var dedup domain.DedupSettings
		if err := store.GetSetting(ctx, "dedup", &dedup); err != nil {
			return
		}
		if dedup.EventRetentionDays <= 0 {
			return
		}
		cutoff := time.Now().UTC().AddDate(0, 0, -dedup.EventRetentionDays)
		deleted, err := store.PruneOldRawEvents(ctx, cutoff)
		if err != nil {
			log.Printf("retention: prune old raw_events failed: %v", err)
			return
		}
		if deleted > 0 {
			log.Printf("retention: pruned %d raw_event(s) older than %d day(s)", deleted, dedup.EventRetentionDays)
		}
	}

	select {
	case <-ctx.Done():
		return
	case <-time.After(2 * time.Minute):
		prune()
	}

	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			prune()
		}
	}
}
