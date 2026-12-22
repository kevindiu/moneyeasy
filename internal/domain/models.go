package domain

import (
	"fmt"
	"strings"
	"time"
)

// FormatAmount formats a monetary value using 0 decimals for zero-decimal currencies
// (JPY, KRW, TWD, VND) and 2 decimals for all other currencies.
func FormatAmount(amount float64, currency string) string {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "JPY", "KRW", "TWD", "VND":
		return fmt.Sprintf("%.0f", amount)
	default:
		return fmt.Sprintf("%.2f", amount)
	}
}

// Transaction type values.
const (
	TxTypeExpense  = "expense"
	TxTypeIncome   = "income"
	TxTypeRefund   = "refund"
	TxTypeTransfer = "transfer"
)

// NormalizeTxType returns a canonical transaction type, defaulting to "expense".
func NormalizeTxType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case TxTypeIncome:
		return TxTypeIncome
	case TxTypeRefund:
		return TxTypeRefund
	case TxTypeTransfer:
		return TxTypeTransfer
	default:
		return TxTypeExpense
	}
}

// Category represents an expense category.
type Category struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Icon          string    `json:"icon"`
	Color         string    `json:"color"`
	BudgetMonthly float64   `json:"budget_monthly"`
	SortOrder     int       `json:"sort_order"`
	CreatedAt     time.Time `json:"created_at"`
}

// Transaction represents a recorded financial movement (expense, income, refund, or transfer).
type Transaction struct {
	ID            string    `json:"id"`
	TxType        string    `json:"tx_type"`
	Amount        float64   `json:"amount"`
	Currency      string    `json:"currency"`
	Merchant      string    `json:"merchant"`
	Branch        string    `json:"branch"`
	CategoryID    string    `json:"category_id"`
	CategoryName  string    `json:"category_name,omitempty"`
	CategoryIcon  string    `json:"category_icon,omitempty"`
	CategoryColor string    `json:"category_color,omitempty"`
	PaymentMethod string    `json:"payment_method"`
	OccurredAt    time.Time `json:"occurred_at"`
	Source        string    `json:"source"`
	IsReconciled  bool      `json:"is_reconciled"`
	Tags          []string  `json:"tags"`
	Note          string    `json:"note"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// NormalizeTags cleans, trims, strips leading '#', and deduplicates transaction tags.
func NormalizeTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	return out
}

// RecurringRule defines a scheduled recurring expense, income, or transfer.
type RecurringRule struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	TxType        string    `json:"tx_type"` // expense, income, transfer
	Amount        float64   `json:"amount"`
	Currency      string    `json:"currency"`
	Merchant      string    `json:"merchant"`
	CategoryID    string    `json:"category_id"`
	PaymentMethod string    `json:"payment_method"`
	Tags          []string  `json:"tags"`
	Note          string    `json:"note"`
	Frequency     string    `json:"frequency"` // daily, weekly, monthly
	DayOfWeek     int       `json:"day_of_week"`
	DayOfMonth    int       `json:"day_of_month"`
	NextRunDate   string    `json:"next_run_date"` // YYYY-MM-DD in user timezone
	LastRunDate   string    `json:"last_run_date,omitempty"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
}

// RawEventStatus defines the processing outcome of an ingested event.
type RawEventStatus string

const (
	EventStatusPending     RawEventStatus = "pending"
	EventStatusRecorded    RawEventStatus = "recorded"
	EventStatusSkipped     RawEventStatus = "skipped"
	EventStatusDuplicate   RawEventStatus = "duplicate"
	EventStatusReconciled  RawEventStatus = "reconciled"
	EventStatusNeedsReview RawEventStatus = "needs_review"
)

// RawEvent stores every incoming push/email/csv item before or after processing.
type RawEvent struct {
	ID            string         `json:"id"`
	Source        string         `json:"source"`
	AppName       string         `json:"app_name"`
	RawPayload    string         `json:"raw_payload"`
	DedupHash     string         `json:"dedup_hash"`
	Status        RawEventStatus `json:"status"`
	LLMProvider   string         `json:"llm_provider"`
	LLMResultJSON string         `json:"llm_result_json"`
	SkipReason    string         `json:"skip_reason"`
	Confidence    float64        `json:"confidence"`
	TransactionID *string        `json:"transaction_id"`
	CreatedAt     time.Time      `json:"created_at"`
	ProcessedAt   *time.Time     `json:"processed_at"`
}

// RuleAction defines what happens when a rule matches.
type RuleAction struct {
	CategoryID    string   `json:"category_id,omitempty"`
	PaymentMethod string   `json:"payment_method,omitempty"`
	Merchant      string   `json:"merchant,omitempty"` // optional merchant rename/normalization
	Tags          []string `json:"tags,omitempty"`     // optional auto-applied tags
	TxType        string   `json:"tx_type,omitempty"`  // optional tx_type override (expense/income/refund/transfer)
	Reason        string   `json:"reason,omitempty"`
}

// Rule represents a configurable filter or auto-categorization rule.
type Rule struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Scope     string     `json:"scope"`     // push, email, all
	RuleType  string     `json:"rule_type"` // keyword_blacklist, app_whitelist, app_blacklist, categorize
	Pattern   string     `json:"pattern"`
	MatchType string     `json:"match_type"` // contains, exact, regex
	Action    RuleAction `json:"action"`
	Priority  int        `json:"priority"`
	Enabled   bool       `json:"enabled"`
	CreatedAt time.Time  `json:"created_at"`
}

// ChannelConfig holds target-specific configuration.
// Typed fields cover common built-in targets while Params allows any custom Target
// implementation to store arbitrary key-value settings without schema changes.
type ChannelConfig struct {
	// Telegram
	BotToken string `json:"bot_token,omitempty"`
	ChatID   string `json:"chat_id,omitempty"`
	// Webhook / Discord / Slack / ntfy
	URL             string `json:"url,omitempty"`
	Secret          string `json:"secret,omitempty"`
	PayloadTemplate string `json:"payload_template,omitempty"`
	// Email (SMTP)
	SMTPHost     string `json:"smtp_host,omitempty"`
	SMTPPort     int    `json:"smtp_port,omitempty"`
	SMTPUsername string `json:"smtp_username,omitempty"`
	SMTPPassword string `json:"smtp_password,omitempty"`
	FromEmail    string `json:"from_email,omitempty"`
	ToEmail      string `json:"to_email,omitempty"`
	// Extensible key-value map for future custom Target plugins
	Params map[string]string `json:"params,omitempty"`
	// Options
	IgnoreRuleSkips bool    `json:"ignore_rule_skips,omitempty"`
	InteractiveBot  bool    `json:"interactive_bot,omitempty"`
	MinAmount       float64 `json:"min_amount,omitempty"`
	QuietHoursStart string  `json:"quiet_hours_start,omitempty"` // HH:MM in user's timezone
	QuietHoursEnd   string  `json:"quiet_hours_end,omitempty"`   // HH:MM in user's timezone
	MessageTemplate string  `json:"message_template,omitempty"`  // Custom instant notification template
}

// NotificationChannel defines an outbound notification target instance.
type NotificationChannel struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Type      string        `json:"type"` // telegram, email, discord, slack, ntfy, webhook, or any custom registered Target
	Config    ChannelConfig `json:"config"`
	Events    []string      `json:"events"` // expense.recorded, event.skipped, event.duplicate, event.needs_review
	Enabled   bool          `json:"enabled"`
	CreatedAt time.Time     `json:"created_at"`
}

// GeneralSettings holds currency, timezone, payment methods, billing cycle, budget, and common tags.
type GeneralSettings struct {
	DefaultCurrency      string   `json:"default_currency"`
	Timezone             string   `json:"timezone"`
	PaymentMethods       []string `json:"payment_methods"`
	BillingCycleStartDay int      `json:"billing_cycle_start_day"` // 1..28 (default 1)
	MonthlyBudget        float64  `json:"monthly_budget"`          // 0 = no overall limit
	BudgetAlertThreshold int      `json:"budget_alert_threshold"`  // 0..100 percent (default 80, 0 = disabled)
	CommonTags           []string `json:"common_tags"`             // 1-click quick tags
}

// LLMSettings configures the active LLM provider, optional fallback provider, and extraction/report/CSV prompts.
type LLMSettings struct {
	Provider                  string  `json:"provider"` // gemini, openai, anthropic, openai_compatible
	Model                     string  `json:"model"`
	APIKey                    string  `json:"api_key"`
	BaseURL                   string  `json:"base_url"`
	FallbackEnabled           bool    `json:"fallback_enabled,omitempty"`
	FallbackProvider          string  `json:"fallback_provider,omitempty"`
	FallbackModel             string  `json:"fallback_model,omitempty"`
	FallbackAPIKey            string  `json:"fallback_api_key,omitempty"`
	FallbackBaseURL           string  `json:"fallback_base_url,omitempty"`
	ConfidenceThreshold       float64 `json:"confidence_threshold"`
	CustomInstructions        string  `json:"custom_instructions"`
	ExtractionSystemPrompt    string  `json:"extraction_system_prompt"`
	ReportSystemPrompt        string  `json:"report_system_prompt"`
	CSVCategorizeSystemPrompt string  `json:"csv_categorize_system_prompt"`
	CSVDetectSystemPrompt     string  `json:"csv_detect_system_prompt"`
}

// DedupSettings configures duplicate detection windows and event retention.
type DedupSettings struct {
	PushEmailWindowMinutes int  `json:"push_email_window_minutes"`
	CSVWindowDays          int  `json:"csv_window_days"`
	EnableFuzzyMerchant    bool `json:"enable_fuzzy_merchant"`
	EventRetentionDays     int  `json:"event_retention_days"`
}

// SecuritySettings holds API key configuration for ingestion endpoints.
type SecuritySettings struct {
	APIKey string `json:"api_key"`
}

// IMAPAccount represents one monitored IMAP mailbox.
type IMAPAccount struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Enabled         bool       `json:"enabled"`
	Host            string     `json:"host"`
	Port            int        `json:"port"`
	Username        string     `json:"username"`
	Password        string     `json:"password"`
	Folder          string     `json:"folder"`
	SenderWhitelist []string   `json:"sender_whitelist,omitempty"`
	SubjectKeywords []string   `json:"subject_keywords,omitempty"`
	UIDValidity     uint32     `json:"uid_validity"`
	LastUID         uint32     `json:"last_uid"`
	LastSyncAt      *time.Time `json:"last_sync_at,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
}

// EmailSettings holds IMAP polling and email ingestion filter configuration.
type EmailSettings struct {
	// Multi-account IMAP list (preferred)
	Accounts []IMAPAccount `json:"accounts,omitempty"`
	// Global polling & default filter settings
	PollIntervalMinutes int      `json:"poll_interval_minutes"`
	SenderWhitelist     []string `json:"sender_whitelist"`
	SubjectKeywords     []string `json:"subject_keywords"`
	// Legacy single-account fields (migrated automatically into Accounts when Accounts is empty)
	IMAPEnabled  bool       `json:"imap_enabled"`
	IMAPHost     string     `json:"imap_host"`
	IMAPPort     int        `json:"imap_port"`
	IMAPUsername string     `json:"imap_username"`
	IMAPPassword string     `json:"imap_password"`
	IMAPFolder   string     `json:"imap_folder"`
	LastUID      uint32     `json:"last_uid"`
	LastSyncAt   *time.Time `json:"last_sync_at,omitempty"`
	LastError    string     `json:"last_error,omitempty"`
}

// NormalizeAccounts migrates legacy single-account IMAP fields into Accounts when Accounts is empty,
// and ensures every account has sensible defaults.
func (e *EmailSettings) NormalizeAccounts() {
	if len(e.Accounts) == 0 && (strings.TrimSpace(e.IMAPHost) != "" || strings.TrimSpace(e.IMAPUsername) != "") {
		name := strings.TrimSpace(e.IMAPUsername)
		if name == "" {
			name = strings.TrimSpace(e.IMAPHost)
		}
		port := e.IMAPPort
		if port <= 0 {
			port = 993
		}
		folder := strings.TrimSpace(e.IMAPFolder)
		if folder == "" {
			folder = "INBOX"
		}
		e.Accounts = []IMAPAccount{
			{
				ID:         "imap_default",
				Name:       name,
				Enabled:    e.IMAPEnabled,
				Host:       strings.TrimSpace(e.IMAPHost),
				Port:       port,
				Username:   strings.TrimSpace(e.IMAPUsername),
				Password:   e.IMAPPassword,
				Folder:     folder,
				LastUID:    e.LastUID,
				LastSyncAt: e.LastSyncAt,
				LastError:  e.LastError,
			},
		}
	}
	for i := range e.Accounts {
		if strings.TrimSpace(e.Accounts[i].ID) == "" {
			e.Accounts[i].ID = fmt.Sprintf("imap_%d", i+1)
		}
		if e.Accounts[i].Port <= 0 {
			e.Accounts[i].Port = 993
		}
		if strings.TrimSpace(e.Accounts[i].Folder) == "" {
			e.Accounts[i].Folder = "INBOX"
		}
		if strings.TrimSpace(e.Accounts[i].Name) == "" {
			e.Accounts[i].Name = e.Accounts[i].Username
			if e.Accounts[i].Name == "" {
				e.Accounts[i].Name = e.Accounts[i].Host
			}
		}
	}
}

// CSVProfile defines column mapping and encoding for importing CSV exports.
type CSVProfile struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Encoding          string    `json:"encoding"` // auto, utf-8, shift-jis
	Delimiter         string    `json:"delimiter"`
	SkipRows          int       `json:"skip_rows"`
	DateColumn        string    `json:"date_column"`
	MerchantColumn    string    `json:"merchant_column"`
	AmountColumn      string    `json:"amount_column"`
	TypeColumn        string    `json:"type_column"`
	ExpenseTypeValues string    `json:"expense_type_values"`
	Currency          string    `json:"currency"`
	PaymentMethod     string    `json:"payment_method"`
	SignMode          string    `json:"sign_mode"` // positive_expense, negative_expense
	CreatedAt         time.Time `json:"created_at"`
}

// ReportScheduleConfig configures one periodic report (daily/weekly/monthly) and its target channels.
type ReportScheduleConfig struct {
	Enabled      bool     `json:"enabled"`
	Time         string   `json:"time"`         // "HH:MM" in user timezone
	DayOfWeek    int      `json:"day_of_week"`  // 0=Sun..6=Sat (weekly)
	DayOfMonth   int      `json:"day_of_month"` // 1..28 (monthly)
	UseAISummary bool     `json:"use_ai_summary"`
	ChannelIDs   []string `json:"channel_ids"`
	LastSentKey  string   `json:"last_sent_key,omitempty"`
}

// ReportSettings configures daily, weekly, and monthly expense reports plus an editable text template.
type ReportSettings struct {
	Daily    ReportScheduleConfig `json:"daily"`
	Weekly   ReportScheduleConfig `json:"weekly"`
	Monthly  ReportScheduleConfig `json:"monthly"`
	Template string               `json:"template,omitempty"`
}

// AllSettings aggregates all typed settings sections.
type AllSettings struct {
	General  GeneralSettings  `json:"general"`
	LLM      LLMSettings      `json:"llm"`
	Dedup    DedupSettings    `json:"dedup"`
	Email    EmailSettings    `json:"email"`
	Reports  ReportSettings   `json:"reports"`
	Security SecuritySettings `json:"security"`
}

// TransactionSummary holds server-side totals for a filtered transaction query.
type TransactionSummary struct {
	Count       int     `json:"count"`
	NetSpend    float64 `json:"net_spend"`
	IncomeTotal float64 `json:"income_total"`
	RefundTotal float64 `json:"refund_total"`
}

// CategorySpend summarizes spending per category for a month.
type CategorySpend struct {
	CategoryID    string  `json:"category_id"`
	CategoryName  string  `json:"category_name"`
	CategoryIcon  string  `json:"category_icon"`
	CategoryColor string  `json:"category_color"`
	BudgetMonthly float64 `json:"budget_monthly"`
	TotalAmount   float64 `json:"total_amount"`
	Count         int     `json:"count"`
}

// DailySpend represents spending on a single day.
type DailySpend struct {
	Date        string  `json:"date"`
	TotalAmount float64 `json:"total_amount"`
	Count       int     `json:"count"`
}

// DashboardSummary holds aggregated metrics for the Dashboard UI.
type DashboardSummary struct {
	Period               string          `json:"period"`
	Label                string          `json:"label"`
	Month                string          `json:"month"`
	PeriodStart          string          `json:"period_start,omitempty"`
	PeriodEnd            string          `json:"period_end,omitempty"`
	BillingCycleStartDay int             `json:"billing_cycle_start_day,omitempty"`
	MonthlyBudget        float64         `json:"monthly_budget,omitempty"`
	BudgetAlertThreshold int             `json:"budget_alert_threshold,omitempty"`
	Currency             string          `json:"currency"`
	TotalAmount        float64         `json:"total_amount"`
	TotalIncome        float64         `json:"total_income"`
	TotalRefund        float64         `json:"total_refund"`
	NetAmount          float64         `json:"net_amount"`
	TransactionCount   int             `json:"transaction_count"`
	NeedsReviewCount   int             `json:"needs_review_count"`
	SkippedCount       int             `json:"skipped_count"`
	CategoryBreakdown  []CategorySpend `json:"category_breakdown"`
	DailyTrend         []DailySpend    `json:"daily_trend"`
	RecentTransactions []Transaction   `json:"recent_transactions"`
}

// ConfigExport represents a full portable backup of settings, categories, rules, recurring rules, and channels.
type ConfigExport struct {
	Version        int                   `json:"version"`
	ExportedAt     time.Time             `json:"exported_at"`
	Categories     []Category            `json:"categories"`
	Rules          []Rule                `json:"rules"`
	Channels       []NotificationChannel `json:"channels"`
	CSVProfiles    []CSVProfile          `json:"csv_profiles"`
	RecurringRules []RecurringRule       `json:"recurring_rules,omitempty"`
	Settings       AllSettings           `json:"settings"`
}
