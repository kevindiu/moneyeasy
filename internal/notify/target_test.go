package notify

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// customTestTarget demonstrates how easy it is to plug a brand-new Target into Dispatcher.
type customTestTarget struct {
	sentTitles []string
}

func (c *customTestTarget) Meta() TargetMeta {
	return TargetMeta{
		Type:        "custom_demo",
		Name:        "Custom Demo Target",
		Description: "Pluggable target for testing",
		Fields: []FieldSpec{
			{Key: "token", Label: "Token", Type: "password", Required: true},
		},
	}
}

func (c *customTestTarget) Validate(cfg domain.ChannelConfig) error {
	if cfg.Params["token"] == "" {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (c *customTestTarget) Send(_ context.Context, _ *http.Client, _ domain.ChannelConfig, ev NotificationEvent) error {
	c.sentTitles = append(c.sentTitles, ev.Title)
	return nil
}

func TestTargetRegistryAndPluggableDispatch(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	d := NewDispatcher(store)

	// Built-in targets should include telegram, email, discord, slack, ntfy, webhook
	metas := d.RegisteredTargets()
	gotTypes := map[string]bool{}
	for _, m := range metas {
		gotTypes[m.Type] = true
	}
	for _, want := range []string{"telegram", "email", "discord", "slack", "ntfy", "webhook"} {
		if !gotTypes[want] {
			t.Fatalf("expected built-in target %q in RegisteredTargets()", want)
		}
	}

	// Register a custom Target implementation dynamically
	custom := &customTestTarget{}
	d.RegisterTarget(custom)

	// Mock HTTP client to capture Discord, Slack, ntfy, and custom-template Webhook payloads
	var captured []string
	d.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			captured = append(captured, r.URL.String()+"|"+string(b))
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("ok")),
				Header:     make(http.Header),
			}, nil
		}),
	})

	ctx := context.Background()
	chDiscord := &domain.NotificationChannel{
		Name: "My Discord", Type: "discord", Enabled: true,
		Config: domain.ChannelConfig{URL: "https://discord.test/hook"},
	}
	chSlack := &domain.NotificationChannel{
		Name: "My Slack", Type: "slack", Enabled: true,
		Config: domain.ChannelConfig{URL: "https://slack.test/hook"},
	}
	chWebhook := &domain.NotificationChannel{
		Name: "Custom JSON", Type: "webhook", Enabled: true,
		Config: domain.ChannelConfig{
			URL:             "https://hook.test/custom",
			PayloadTemplate: `{"heading": {{title}}, "detail": {{message}}}`,
		},
	}
	chCustom := &domain.NotificationChannel{
		Name: "My Custom", Type: "custom_demo", Enabled: true,
		Config: domain.ChannelConfig{Params: map[string]string{"token": "abc"}},
	}
	for _, ch := range []*domain.NotificationChannel{chDiscord, chSlack, chWebhook, chCustom} {
		if err := d.ValidateChannel(*ch); err != nil {
			t.Fatalf("ValidateChannel(%s) failed: %v", ch.Type, err)
		}
		if err := store.CreateChannel(ctx, ch); err != nil {
			t.Fatalf("CreateChannel(%s): %v", ch.Type, err)
		}
	}

	// Dispatch report explicitly to Discord + Custom (not Slack)
	err = d.DispatchToChannels(ctx, []string{chDiscord.ID, chWebhook.ID, chCustom.ID}, NotificationEvent{
		Type:    EventReportWeekly,
		Title:   "Weekly Report",
		Message: "Total 500 USD",
	})
	if err != nil {
		t.Fatalf("DispatchToChannels error: %v", err)
	}

	if len(custom.sentTitles) != 1 || custom.sentTitles[0] != "Weekly Report" {
		t.Fatalf("expected custom target to receive Weekly Report, got %+v", custom.sentTitles)
	}
	joined := strings.Join(captured, "\n")
	if !strings.Contains(joined, "discord.test/hook") || !strings.Contains(joined, "**Weekly Report**") {
		t.Fatalf("expected Discord payload, got:\n%s", joined)
	}
	if !strings.Contains(joined, `"heading": "Weekly Report"`) {
		t.Fatalf("expected custom webhook template rendered, got:\n%s", joined)
	}
	if strings.Contains(joined, "slack.test/hook") {
		t.Fatalf("did not expect Slack to receive unselected report, got:\n%s", joined)
	}

	// Verify EmailTarget validation rejects missing fields
	if err := d.ValidateChannel(domain.NotificationChannel{Type: "email"}); err == nil {
		t.Fatalf("expected email validation error when smtp_host/to_email missing")
	}
}

func TestDispatcherMinAmountQuietHoursAndTemplate(t *testing.T) {
	store, err := db.Open(t.TempDir() + "/notify_custom.db")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	d := NewDispatcher(store)
	custom := &customTestTarget{}
	d.RegisterTarget(custom)

	// Set clock to 02:30 UTC (inside overnight quiet hours 23:00..08:00)
	d.nowFunc = func() time.Time {
		return time.Date(2026, 12, 6, 2, 30, 0, 0, time.UTC)
	}

	if err := store.CreateChannel(ctx, &domain.NotificationChannel{
		Name:    "Custom Filtered Target",
		Type:    "custom_demo",
		Enabled: true,
		Events:  []string{EventExpenseRecorded, EventNeedsReview, EventBudgetAlert},
		Config: domain.ChannelConfig{
			Params:          map[string]string{"token": "tok"},
			MinAmount:       50,
			QuietHoursStart: "23:00",
			QuietHoursEnd:   "08:00",
			MessageTemplate: "{{merchant}} :: {{amount}} {{currency}}",
		},
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}

	// 1. Expense during quiet hours -> muted
	d.Dispatch(ctx, NotificationEvent{
		Type:        EventExpenseRecorded,
		Title:       "Original Title",
		Transaction: &domain.Transaction{Amount: 100, Currency: "USD", Merchant: "Dinner"},
	})
	if len(custom.sentTitles) != 0 {
		t.Fatalf("expected expense muted during quiet hours, got %v", custom.sentTitles)
	}

	// 2. Budget alert during quiet hours -> bypasses quiet hours and uses custom template
	d.Dispatch(ctx, NotificationEvent{
		Type:        EventBudgetAlert,
		Title:       "Budget Alert",
		Transaction: &domain.Transaction{Amount: 100, Currency: "USD", Merchant: "Dinner"},
	})
	if len(custom.sentTitles) != 1 || custom.sentTitles[0] != "Dinner :: 100.00 USD" {
		t.Fatalf("expected budget alert with custom template, got %v", custom.sentTitles)
	}

	// 3. Move clock outside quiet hours (14:00 UTC)
	d.nowFunc = func() time.Time {
		return time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC)
	}

	// 4. Below MinAmount (20 < 50) -> skipped
	d.Dispatch(ctx, NotificationEvent{
		Type:        EventExpenseRecorded,
		Title:       "Small Coffee",
		Transaction: &domain.Transaction{Amount: 20, Currency: "USD", Merchant: "Coffee Shop"},
	})
	if len(custom.sentTitles) != 1 {
		t.Fatalf("expected below MinAmount skipped, got %v", custom.sentTitles)
	}

	// 5. Above MinAmount (75.50 >= 50) outside quiet hours -> sent with custom template
	d.Dispatch(ctx, NotificationEvent{
		Type:        EventExpenseRecorded,
		Title:       "Groceries",
		Transaction: &domain.Transaction{Amount: 75.5, Currency: "USD", Merchant: "Supermarket"},
	})
	if len(custom.sentTitles) != 2 || custom.sentTitles[1] != "Supermarket :: 75.50 USD" {
		t.Fatalf("expected templated expense notification, got %v", custom.sentTitles)
	}
}

func TestBuildRFC822MultipartHTMLAndRFC2047(t *testing.T) {
	msg := buildRFC822Message("noreply@example.com", []string{"user@example.com"}, "📊 MoneyEasy 月報", "總支出：120.50 USD\n<script>alert(1)</script>")
	if !strings.Contains(msg, "multipart/alternative") {
		t.Fatalf("expected multipart/alternative header, got:\n%s", msg)
	}
	if !strings.Contains(msg, "=?utf-8?b?") {
		t.Fatalf("expected RFC 2047 encoded UTF-8 subject, got:\n%s", msg)
	}
	if !strings.Contains(msg, "text/html; charset=UTF-8") || !strings.Contains(msg, "&lt;script&gt;") {
		t.Fatalf("expected escaped HTML card body, got:\n%s", msg)
	}
}

func TestTelegramTargetHTMLFormatting(t *testing.T) {
	var body string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}
	tg := NewTelegramTarget(func() string { return "https://tg.test" })
	err := tg.Send(context.Background(), client, domain.ChannelConfig{
		BotToken: "123:abc",
		ChatID:   "999",
	}, NotificationEvent{
		Type:    EventExpenseRecorded,
		Title:   "💸 已記帳｜M&S <Food> · 500 JPY",
		Message: "🏷️ 🍜 餐飲  ·  💳 PayPay",
	})
	if err != nil {
		t.Fatalf("TelegramTarget.Send error: %v", err)
	}
	if !strings.Contains(body, `"parse_mode":"HTML"`) {
		t.Fatalf("expected HTML parse_mode in payload, got: %s", body)
	}
	if !strings.Contains(body, `M\u0026amp;S`) && !strings.Contains(body, `M&amp;S`) {
		t.Fatalf("expected HTML-escaped merchant in payload, got: %s", body)
	}
	if !strings.Contains(body, `b\u003e`) && !strings.Contains(body, `<b>`) {
		t.Fatalf("expected bold title tag in payload, got: %s", body)
	}
}
