package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
)

const (
	EventExpenseRecorded = "expense.recorded"
	EventSkipped         = "event.skipped"
	EventDuplicate       = "event.duplicate"
	EventReconciled      = "event.reconciled"
	EventNeedsReview     = "event.needs_review"
	EventCSVImported     = "csv.imported"
	EventReportDaily     = "report.daily"
	EventReportWeekly    = "report.weekly"
	EventReportMonthly   = "report.monthly"
)

// NotificationEvent represents an outbound event emitted by the pipeline.
type NotificationEvent struct {
	Type        string              `json:"type"`
	Title       string              `json:"title"`
	Message     string              `json:"message"`
	RuleSkip    bool                `json:"rule_skip,omitempty"`
	Transaction *domain.Transaction `json:"transaction,omitempty"`
	RawEvent    *domain.RawEvent    `json:"raw_event,omitempty"`
	Timestamp   time.Time           `json:"timestamp"`
}

// Dispatcher sends notifications to enabled channels matching the event type.
type Dispatcher struct {
	store           *db.Store
	client          *http.Client
	telegramBaseURL string
}

func NewDispatcher(store *db.Store) *Dispatcher {
	return &Dispatcher{
		store:           store,
		client:          &http.Client{Timeout: 10 * time.Second},
		telegramBaseURL: "https://api.telegram.org",
	}
}

// SetTelegramBaseURL overrides the Telegram Bot API endpoint (useful in tests).
func (d *Dispatcher) SetTelegramBaseURL(url string) {
	d.telegramBaseURL = strings.TrimRight(url, "/")
}

// SetHTTPClient overrides the HTTP client (useful in tests).
func (d *Dispatcher) SetHTTPClient(c *http.Client) {
	if c != nil {
		d.client = c
	}
}

// DispatchAsync sends notifications in the background so ingestion requests stay fast.
func (d *Dispatcher) DispatchAsync(ev NotificationEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		d.Dispatch(ctx, ev)
	}()
}

// Dispatch synchronously delivers the notification to all matching channels.
func (d *Dispatcher) Dispatch(ctx context.Context, ev NotificationEvent) {
	channels, err := d.store.ListChannels(ctx)
	if err != nil {
		log.Printf("notify: list channels error: %v", err)
		return
	}
	for _, ch := range channels {
		if !ch.Enabled {
			continue
		}
		if len(ch.Events) > 0 && !slices.Contains(ch.Events, ev.Type) {
			continue
		}
		if ev.Type == EventSkipped && ev.RuleSkip && ch.Config.IgnoreRuleSkips {
			continue
		}
		if err := d.sendToChannel(ctx, ch, ev); err != nil {
			log.Printf("notify: channel %s (%s) failed: %v", ch.Name, ch.Type, err)
		}
	}
}

// DispatchToChannels delivers an event explicitly to the user-selected channel IDs (used for reports).
func (d *Dispatcher) DispatchToChannels(ctx context.Context, channelIDs []string, ev NotificationEvent) error {
	if len(channelIDs) == 0 {
		return fmt.Errorf("未選擇任何通知 Channel")
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	channels, err := d.store.ListChannels(ctx)
	if err != nil {
		return err
	}
	byID := make(map[string]domain.NotificationChannel, len(channels))
	for _, ch := range channels {
		byID[ch.ID] = ch
	}

	sent := 0
	var lastErr error
	for _, id := range channelIDs {
		ch, ok := byID[id]
		if !ok || !ch.Enabled {
			continue
		}
		if err := d.sendToChannel(ctx, ch, ev); err != nil {
			lastErr = err
			log.Printf("notify: report channel %s failed: %v", ch.Name, err)
		} else {
			sent++
		}
	}
	if sent == 0 {
		if lastErr != nil {
			return lastErr
		}
		return fmt.Errorf("所選 Channel 均已停用或不存在")
	}
	return nil
}

// SendTest sends a test message to a specific channel.
func (d *Dispatcher) SendTest(ctx context.Context, ch domain.NotificationChannel) error {
	ev := NotificationEvent{
		Type:      "test.ping",
		Title:     "MoneyEasy 測試通知",
		Message:   fmt.Sprintf("✅ Channel「%s」連線成功！以後記帳/Skip 狀態會即時通知你。", ch.Name),
		Timestamp: time.Now().UTC(),
	}
	return d.sendToChannel(ctx, ch, ev)
}

func (d *Dispatcher) sendToChannel(ctx context.Context, ch domain.NotificationChannel, ev NotificationEvent) error {
	switch strings.ToLower(ch.Type) {
	case "telegram":
		return d.sendTelegram(ctx, ch.Config, ev)
	case "webhook":
		return d.sendWebhook(ctx, ch.Config, ev)
	default:
		return fmt.Errorf("unsupported channel type: %s", ch.Type)
	}
}

func (d *Dispatcher) sendTelegram(ctx context.Context, cfg domain.ChannelConfig, ev NotificationEvent) error {
	if cfg.BotToken == "" || cfg.ChatID == "" {
		return fmt.Errorf("telegram bot_token and chat_id are required")
	}
	base := d.telegramBaseURL
	if base == "" {
		base = "https://api.telegram.org"
	}
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", base, cfg.BotToken)
	text := ev.Title
	if ev.Message != "" {
		text = ev.Title + "\n" + ev.Message
	}
	payload := map[string]any{
		"chat_id":                  cfg.ChatID,
		"text":                     text,
		"disable_web_page_preview": true,
	}
	if cfg.InteractiveBot {
		if kb := buildInlineKeyboard(ev); len(kb) > 0 {
			payload["reply_markup"] = map[string]any{"inline_keyboard": kb}
		}
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("telegram status %d: %s", resp.StatusCode, string(respBody))
	}
	return nil
}

func (d *Dispatcher) sendWebhook(ctx context.Context, cfg domain.ChannelConfig, ev NotificationEvent) error {
	if cfg.URL == "" {
		return fmt.Errorf("webhook url is required")
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.Secret != "" {
		req.Header.Set("X-MoneyEasy-Secret", cfg.Secret)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("webhook status %d: %s", resp.StatusCode, string(respBody))
	}
	return nil
}

func buildInlineKeyboard(ev NotificationEvent) [][]map[string]string {
	switch ev.Type {
	case EventExpenseRecorded:
		if ev.Transaction != nil && ev.Transaction.ID != "" {
			return [][]map[string]string{
				{
					{"text": "🏷️ 改分類", "callback_data": "catmenu:" + ev.Transaction.ID},
					{"text": "❌ 誤判刪除", "callback_data": "deltx:" + ev.Transaction.ID},
				},
			}
		}
	case EventSkipped, EventNeedsReview:
		if ev.RawEvent != nil && ev.RawEvent.ID != "" {
			return [][]map[string]string{
				{
					{"text": "✅ 補記呢筆數", "callback_data": "rescue:" + ev.RawEvent.ID},
				},
			}
		}
	}
	return nil
}
