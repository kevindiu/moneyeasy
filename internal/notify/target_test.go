package notify

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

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
