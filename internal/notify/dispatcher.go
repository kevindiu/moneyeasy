package notify

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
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
	EventBudgetAlert     = "budget.alert"
	EventCSVImported     = "csv.imported"
	EventReportDaily     = "report.daily"
	EventReportWeekly    = "report.weekly"
	EventReportMonthly   = "report.monthly"
)

// NotificationEvent represents an outbound event emitted by the pipeline or report scheduler.
type NotificationEvent struct {
	Type        string              `json:"type"`
	Title       string              `json:"title"`
	Message     string              `json:"message"`
	RuleSkip    bool                `json:"rule_skip,omitempty"`
	Transaction *domain.Transaction `json:"transaction,omitempty"`
	RawEvent    *domain.RawEvent    `json:"raw_event,omitempty"`
	Timestamp   time.Time           `json:"timestamp"`
}

// Dispatcher delivers notifications to enabled targets through the pluggable Target interface registry.
type Dispatcher struct {
	store           *db.Store
	client          *http.Client
	telegramBaseURL string
	nowFunc         func() time.Time

	mu          sync.RWMutex
	targets     map[string]Target
	targetOrder []string
}

func NewDispatcher(store *db.Store) *Dispatcher {
	d := &Dispatcher{
		store:           store,
		client:          &http.Client{Timeout: 10 * time.Second},
		telegramBaseURL: "https://api.telegram.org",
		targets:         make(map[string]Target),
	}
	d.RegisterTarget(NewTelegramTarget(func() string { return d.telegramBaseURL }))
	d.RegisterTarget(NewEmailTarget())
	d.RegisterTarget(NewDiscordTarget())
	d.RegisterTarget(NewSlackTarget())
	d.RegisterTarget(NewNtfyTarget())
	d.RegisterTarget(NewWebhookTarget())
	return d
}

// RegisterTarget registers (or replaces) a pluggable Target implementation by its Meta().Type.
func (d *Dispatcher) RegisterTarget(t Target) {
	if t == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(t.Meta().Type))
	if key == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, exists := d.targets[key]; !exists {
		d.targetOrder = append(d.targetOrder, key)
	}
	d.targets[key] = t
}

// RegisteredTargets returns the metadata and field schema for every registered Target in registration order.
func (d *Dispatcher) RegisteredTargets() []TargetMeta {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]TargetMeta, 0, len(d.targetOrder))
	for _, key := range d.targetOrder {
		if t, ok := d.targets[key]; ok {
			out = append(out, t.Meta())
		}
	}
	return out
}

// DefaultTargetMetas returns metadata for the standard built-in targets.
func DefaultTargetMetas() []TargetMeta {
	return NewDispatcher(nil).RegisteredTargets()
}

// ValidateChannel validates a channel configuration against its registered Target implementation.
func (d *Dispatcher) ValidateChannel(ch domain.NotificationChannel) error {
	target, ok := d.getTarget(ch.Type)
	if !ok {
		return fmt.Errorf("unsupported notification target type: %s", ch.Type)
	}
	return target.Validate(ch.Config)
}

func (d *Dispatcher) getTarget(targetType string) (Target, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	t, ok := d.targets[strings.ToLower(strings.TrimSpace(targetType))]
	return t, ok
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

// Dispatch synchronously delivers the notification to all matching enabled targets.
func (d *Dispatcher) Dispatch(ctx context.Context, ev NotificationEvent) {
	channels, err := d.store.ListChannels(ctx)
	if err != nil {
		log.Printf("notify: list channels error: %v", err)
		return
	}
	var general domain.GeneralSettings
	_ = d.store.GetSetting(ctx, "general", &general)
	now := time.Now()
	if d.nowFunc != nil {
		now = d.nowFunc()
	}
	loc := time.UTC
	if strings.TrimSpace(general.Timezone) != "" {
		if l, err := time.LoadLocation(general.Timezone); err == nil {
			loc = l
		}
	}
	localNow := now.In(loc)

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
		if ch.Config.MinAmount > 0 && ev.Transaction != nil &&
			(ev.Type == EventExpenseRecorded || ev.Type == EventReconciled || ev.Type == EventDuplicate) &&
			ev.Transaction.Amount < ch.Config.MinAmount {
			continue
		}
		if ch.Config.QuietHoursStart != "" && ch.Config.QuietHoursEnd != "" &&
			ev.Type != EventNeedsReview && ev.Type != EventBudgetAlert && !strings.HasPrefix(ev.Type, "report.") {
			if inQuietHours(localNow, ch.Config.QuietHoursStart, ch.Config.QuietHoursEnd) {
				continue
			}
		}

		outEv := ev
		if strings.TrimSpace(ch.Config.MessageTemplate) != "" && !strings.HasPrefix(ev.Type, "report.") {
			rendered := renderNotificationTemplate(ch.Config.MessageTemplate, ev, loc)
			if idx := strings.IndexByte(rendered, '\n'); idx >= 0 {
				outEv.Title = strings.TrimSpace(rendered[:idx])
				outEv.Message = strings.TrimSpace(rendered[idx+1:])
			} else {
				outEv.Title = strings.TrimSpace(rendered)
				outEv.Message = ""
			}
		}

		if err := d.sendToChannel(ctx, ch, outEv); err != nil {
			log.Printf("notify: target %s (%s) failed: %v", ch.Name, ch.Type, err)
		}
	}
}

func parseHHMMMinutes(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, false
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil || h < 0 || h > 23 {
		return 0, false
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func inQuietHours(t time.Time, startStr, endStr string) bool {
	startMin, ok1 := parseHHMMMinutes(startStr)
	endMin, ok2 := parseHHMMMinutes(endStr)
	if !ok1 || !ok2 || startMin == endMin {
		return false
	}
	cur := t.Hour()*60 + t.Minute()
	if startMin < endMin {
		return cur >= startMin && cur < endMin
	}
	// Overnight range, e.g. 23:00 -> 08:00
	return cur >= startMin || cur < endMin
}

func renderNotificationTemplate(tmpl string, ev NotificationEvent, loc *time.Location) string {
	merchant, branch, amountStr, currency, catName, catIcon, pm, txType, source, occurred := "", "", "", "", "", "", "", "", "", ""
	if ev.Transaction != nil {
		tx := ev.Transaction
		merchant = tx.Merchant
		branch = tx.Branch
		currency = tx.Currency
		amountStr = domain.FormatAmount(tx.Amount, tx.Currency)
		catName = tx.CategoryName
		catIcon = tx.CategoryIcon
		pm = tx.PaymentMethod
		txType = domain.NormalizeTxType(tx.TxType)
		source = tx.Source
		if !tx.OccurredAt.IsZero() {
			occurred = tx.OccurredAt.In(loc).Format("2006-01-02 15:04")
		}
	}
	return strings.NewReplacer(
		"{{event_type}}", ev.Type,
		"{{title}}", ev.Title,
		"{{message}}", ev.Message,
		"{{merchant}}", merchant,
		"{{branch}}", branch,
		"{{amount}}", amountStr,
		"{{currency}}", currency,
		"{{category}}", catName,
		"{{category_icon}}", catIcon,
		"{{payment_method}}", pm,
		"{{tx_type}}", txType,
		"{{source}}", source,
		"{{occurred_at}}", occurred,
	).Replace(tmpl)
}

// DispatchToChannels delivers an event explicitly to the user-selected target IDs (used for daily/weekly/monthly reports).
func (d *Dispatcher) DispatchToChannels(ctx context.Context, channelIDs []string, ev NotificationEvent) error {
	if len(channelIDs) == 0 {
		return fmt.Errorf("未選擇任何通知目標 (Notification Target)")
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
			log.Printf("notify: report target %s (%s) failed: %v", ch.Name, ch.Type, err)
		} else {
			sent++
		}
	}
	if sent == 0 {
		if lastErr != nil {
			return lastErr
		}
		return fmt.Errorf("所選通知目標均已停用或不存在")
	}
	return nil
}

// SendTest sends a test message to a specific notification target.
func (d *Dispatcher) SendTest(ctx context.Context, ch domain.NotificationChannel) error {
	ev := NotificationEvent{
		Type:      "test.ping",
		Title:     "MoneyEasy 測試通知",
		Message:   fmt.Sprintf("✅ 通知目標「%s」(%s) 連線成功！之後記帳狀態同定時報告都可以發送到呢度。", ch.Name, ch.Type),
		Timestamp: time.Now().UTC(),
	}
	return d.sendToChannel(ctx, ch, ev)
}

func (d *Dispatcher) sendToChannel(ctx context.Context, ch domain.NotificationChannel, ev NotificationEvent) error {
	target, ok := d.getTarget(ch.Type)
	if !ok {
		return fmt.Errorf("unsupported notification target type: %s", ch.Type)
	}
	return target.Send(ctx, d.client, ch.Config, ev)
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
