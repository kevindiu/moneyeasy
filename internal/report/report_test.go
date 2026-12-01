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
