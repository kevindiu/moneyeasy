package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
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
	ev, err := a.store.GetRawEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	var parsed llm.ExtractResult
	if ev.LLMResultJSON != "" {
		_ = json.Unmarshal([]byte(ev.LLMResultJSON), &parsed)
	}
	amount := parsed.Amount
	merchant := parsed.Merchant
	if amount <= 0 {
		if nl, err := a.pipeline.ParseNaturalText(ctx, ev.RawPayload); err == nil {
			amount = nl.Amount
			if merchant == "" {
				merchant = nl.Merchant
			}
		}
	}
	if amount <= 0 {
		return nil, errNoAmountInEvent
	}
	cats, _ := a.store.ListCategories(ctx)
	catID := ""
	for _, c := range cats {
		if parsed.CategorySuggestion != "" && c.Name == parsed.CategorySuggestion {
			catID = c.ID
			break
		}
	}
	if catID == "" {
		catID = "cat_other"
	}
	res, err := a.pipeline.ForceRecordEvent(ctx, eventID, ingest.ForceRecordInput{
		Amount:        amount,
		Currency:      parsed.Currency,
		Merchant:      merchant,
		CategoryID:    catID,
		PaymentMethod: parsed.PaymentMethod,
		OccurredAt:    parsed.OccurredAt,
	})
	if err != nil {
		return nil, err
	}
	return res.Transaction, nil
}

var errNoAmountInEvent = &botActionErr{"未能自動抽出金額，請用 Web UI Inbox 手動補記"}

type botActionErr struct{ msg string }

func (e *botActionErr) Error() string { return e.msg }

func (a *botActionsAdapter) GenerateReport(ctx context.Context, period string) (string, string, error) {
	d, err := report.Generate(ctx, a.store, llm.NewProvider, period, true, time.Now())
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
	tgBot := notify.NewTelegramBotService(store, &botActionsAdapter{
		store:    store,
		pipeline: pipeline,
	})

	appCtx, appCancel := context.WithCancel(context.Background())
	defer appCancel()
	go imapPoller.Start(appCtx)
	go reportScheduler.Start(appCtx)
	go recurringScheduler.Start(appCtx)
	go tgBot.Start(appCtx)

	srv := api.NewServer(store, pipeline, dispatcher, appPassword)
	srv.SetIMAPPoller(imapPoller)
	srv.SetReportScheduler(reportScheduler)

	httpServer := &http.Server{
		Addr:              ":" + port,
		Handler:           srv.Router(staticDir),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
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
	_ = httpServer.Shutdown(ctx)
	log.Println("MoneyEasy shutdown complete")
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
