package report

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

type reportMockLLM struct{}

func (r *reportMockLLM) Name() string { return "mock:report" }
func (r *reportMockLLM) ExtractExpense(_ context.Context, _ llm.ExtractRequest) (*llm.ExtractResult, error) {
	return &llm.ExtractResult{}, nil
}
func (r *reportMockLLM) CompleteText(_ context.Context, _, _ string) (string, error) {
	return "• 今期主要支出集中喺飲食同便利店，整體開支控制良好。", nil
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGenerateAndDispatchReportToSelectedChannel(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()

	loc, _ := time.LoadLocation("Asia/Tokyo")
	now := time.Date(2026, 12, 1, 22, 5, 0, 0, loc)

	// Seed today's and yesterday's transactions
	_ = store.CreateTransaction(ctx, &domain.Transaction{
		Amount:        1200,
		Currency:      "JPY",
		Merchant:      "一蘭拉麵",
		CategoryID:    "cat_food",
		PaymentMethod: "PayPay",
		OccurredAt:    time.Date(2026, 12, 1, 13, 0, 0, 0, loc),
		Source:        "push",
	})
	_ = store.CreateTransaction(ctx, &domain.Transaction{
		Amount:        800,
		Currency:      "JPY",
		Merchant:      "7-Eleven",
		CategoryID:    "cat_konbini",
		PaymentMethod: "PayPay",
		OccurredAt:    time.Date(2026, 11, 30, 12, 0, 0, 0, loc),
		Source:        "push",
	})

	var ch1Calls, ch2Calls int
	var lastTitle string
	dispatcher := notify.NewDispatcher(store)
	dispatcher.SetHTTPClient(&http.Client{
		Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
			var ev notify.NotificationEvent
			_ = json.NewDecoder(r.Body).Decode(&ev)
			switch r.URL.String() {
			case "https://hook.test/ch1":
				ch1Calls++
				lastTitle = ev.Title
			case "https://hook.test/ch2":
				ch2Calls++
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("ok")),
				Header:     make(http.Header),
			}, nil
		}),
	})

	ch1 := &domain.NotificationChannel{
		Name:    "Target Webhook",
		Type:    "webhook",
		Enabled: true,
		Config:  domain.ChannelConfig{URL: "https://hook.test/ch1"},
	}
	ch2 := &domain.NotificationChannel{
		Name:    "Other Webhook",
		Type:    "webhook",
		Enabled: true,
		Config:  domain.ChannelConfig{URL: "https://hook.test/ch2"},
	}
	_ = store.CreateChannel(ctx, ch1)
	_ = store.CreateChannel(ctx, ch2)

	// Enable daily schedule targeting ch1 only (in Asia/Tokyo timezone matching test clock)
	_ = store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency: "JPY",
		Timezone:        "Asia/Tokyo",
	})
	_ = store.SaveSetting(ctx, "reports", domain.ReportSettings{
		Daily: domain.ReportScheduleConfig{
			Enabled:      true,
			Time:         "22:00",
			UseAISummary: true,
			ChannelIDs:   []string{ch1.ID},
		},
	})

	sched := NewScheduler(store, dispatcher)
	sched.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &reportMockLLM{}, nil
	})

	sched.CheckAndSend(ctx, now)
	// Running again in the same day should NOT double-send
	sched.CheckAndSend(ctx, now.Add(2*time.Minute))

	if ch1Calls != 1 {
		t.Fatalf("expected ch1 called once, got %d", ch1Calls)
	}
	if ch2Calls != 0 {
		t.Fatalf("expected ch2 not called, got %d", ch2Calls)
	}
	if !strings.Contains(lastTitle, "日報") {
		t.Fatalf("expected daily report title, got %q", lastTitle)
	}

	// Verify weekly & monthly report generation
	weekly, err := Generate(ctx, store, func(_ domain.LLMSettings) (llm.Provider, error) { return &reportMockLLM{}, nil }, "weekly", true, now)
	if err != nil {
		t.Fatalf("Generate weekly error: %v", err)
	}
	if weekly.TotalAmount != 2000 || weekly.TransactionCount != 2 || weekly.AISummary == "" {
		t.Fatalf("unexpected weekly report: %+v", weekly)
	}

	monthly, err := Generate(ctx, store, nil, "monthly", false, time.Date(2026, 12, 2, 10, 0, 0, 0, loc))
	if err != nil {
		t.Fatalf("Generate monthly error: %v", err)
	}
	if monthly.TotalAmount != 1200 || monthly.PrevTotalAmount != 800 {
		t.Fatalf("unexpected monthly report: %+v", monthly)
	}
}

func TestReportCustomRangeFiltersAndRichInsights(t *testing.T) {
	store, err := db.Open(t.TempDir() + "/report_filters.db")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	_ = store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency:      "USD",
		Timezone:             "UTC",
		PaymentMethods:       []string{"Credit Card", "Cash"},
		BillingCycleStartDay: 1,
		MonthlyBudget:        500,
		BudgetAlertThreshold: 80,
	})

	_ = store.CreateTransaction(ctx, &domain.Transaction{
		TxType:        domain.TxTypeExpense,
		Amount:        250,
		Currency:      "USD",
		Merchant:      "Flight Ticket",
		CategoryID:    "cat_transport",
		PaymentMethod: "Credit Card",
		Tags:          []string{"travel"},
		OccurredAt:    time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		Source:        "manual",
	})
	_ = store.CreateTransaction(ctx, &domain.Transaction{
		TxType:        domain.TxTypeExpense,
		Amount:        150,
		Currency:      "USD",
		Merchant:      "Hotel Stay",
		CategoryID:    "cat_other",
		PaymentMethod: "Credit Card",
		Tags:          []string{"travel"},
		OccurredAt:    time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC),
		Source:        "manual",
	})
	_ = store.CreateTransaction(ctx, &domain.Transaction{
		TxType:        domain.TxTypeExpense,
		Amount:        40,
		Currency:      "USD",
		Merchant:      "Local Lunch",
		CategoryID:    "cat_food",
		PaymentMethod: "Cash",
		Tags:          []string{"daily"},
		OccurredAt:    time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
		Source:        "manual",
	})

	// 1. Monthly report includes budget bar, pace, top transactions, payment methods, and tags
	monthly, err := GenerateWithOptions(ctx, store, nil, GenerateOptions{
		Period: "monthly",
		Now:    time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("GenerateWithOptions monthly: %v", err)
	}
	if monthly.TotalAmount != 440 || len(monthly.TopTransactions) != 3 || len(monthly.PaymentMethods) != 2 || len(monthly.TopTags) != 2 {
		t.Fatalf("unexpected rich metrics: total=%.2f topTx=%d pm=%d tags=%d", monthly.TotalAmount, len(monthly.TopTransactions), len(monthly.PaymentMethods), len(monthly.TopTags))
	}
	if !strings.Contains(monthly.Message, "本月預算") || !strings.Contains(monthly.Message, "最大單筆消費") || !strings.Contains(monthly.Message, "💳 付款方式") || !strings.Contains(monthly.Message, "#travel") {
		t.Fatalf("expected rich blocks in report message, got:\n%s", monthly.Message)
	}

	// 2. Custom range + tag filter + exclude category
	filtered, err := GenerateWithOptions(ctx, store, nil, GenerateOptions{
		Period:            "custom",
		FromDate:          "2026-12-01",
		ToDate:            "2026-12-05",
		Tag:               "travel",
		ExcludeCategories: []string{"cat_other"},
		Now:               time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("GenerateWithOptions custom: %v", err)
	}
	if filtered.TotalAmount != 250 || filtered.TransactionCount != 1 {
		t.Fatalf("expected only Flight Ticket (250), got total=%.2f count=%d", filtered.TotalAmount, filtered.TransactionCount)
	}
}

func TestSchedulerDoesNotOverwriteConcurrentReportSettings(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()

	ch := &domain.NotificationChannel{
		Name:    "Hook",
		Type:    "webhook",
		Enabled: true,
		Config:  domain.ChannelConfig{URL: "https://hook.test/race"},
	}
	if err := store.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	_ = store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency: "USD",
		Timezone:        "UTC",
	})
	_ = store.SaveSetting(ctx, "reports", domain.ReportSettings{
		Daily: domain.ReportScheduleConfig{
			Enabled:    true,
			Time:       "20:00",
			ChannelIDs: []string{ch.ID},
		},
		Weekly: domain.ReportScheduleConfig{
			Enabled: false,
			Time:    "21:00",
		},
	})

	dispatcher := notify.NewDispatcher(store)
	dispatcher.SetHTTPClient(&http.Client{
		Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
			// Simulate a concurrent UI update to weekly report settings while daily dispatch is in flight.
			var cur domain.ReportSettings
			_ = store.GetSetting(ctx, "reports", &cur)
			cur.Weekly.Enabled = true
			cur.Weekly.Time = "19:30"
			_ = store.SaveSetting(ctx, "reports", cur)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("ok")),
				Header:     make(http.Header),
			}, nil
		}),
	})

	sched := NewScheduler(store, dispatcher)
	now := time.Date(2026, 12, 1, 20, 5, 0, 0, time.UTC)
	sched.CheckAndSend(ctx, now)

	var after domain.ReportSettings
	if err := store.GetSetting(ctx, "reports", &after); err != nil {
		t.Fatalf("GetSetting reports: %v", err)
	}
	if after.Daily.LastSentKey != "2026-12-01" {
		t.Fatalf("expected Daily.LastSentKey=2026-12-01, got %q", after.Daily.LastSentKey)
	}
	if !after.Weekly.Enabled || after.Weekly.Time != "19:30" {
		t.Fatalf("expected concurrent weekly edit preserved, got %+v", after.Weekly)
	}
}
