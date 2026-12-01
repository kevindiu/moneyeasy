package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

// ExtractRequest provides all context required for the LLM to classify and extract an expense.
type ExtractRequest struct {
	Source             string
	AppName            string
	Title              string
	Body               string
	RawText            string
	ReceivedAt         time.Time
	DefaultCurrency    string
	Timezone           string
	Categories         []string
	PaymentMethods     []string
	CustomInstructions string
}

// ExtractResult is the structured JSON output expected from any LLM provider.
type ExtractResult struct {
	IsExpense          bool    `json:"is_expense"`
	Confidence         float64 `json:"confidence"`
	Amount             float64 `json:"amount"`
	Currency           string  `json:"currency"`
	Merchant           string  `json:"merchant"`
	OccurredAt         string  `json:"occurred_at"`
	PaymentMethod      string  `json:"payment_method"`
	CategorySuggestion string  `json:"category_suggestion"`
	Reason             string  `json:"reason"`
}

// Provider defines a unified interface over different LLM backends.
type Provider interface {
	Name() string
	ExtractExpense(ctx context.Context, req ExtractRequest) (*ExtractResult, error)
	CompleteText(ctx context.Context, systemPrompt, userPrompt string) (string, error)
}

// NewProvider constructs an LLM provider from runtime settings.
func NewProvider(cfg domain.LLMSettings) (Provider, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	switch provider {
	case "gemini", "":
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("gemini api_key is required")
		}
		model := cfg.Model
		if model == "" {
			model = "gemini-2.5-flash"
		}
		return &GeminiProvider{APIKey: cfg.APIKey, Model: model, BaseURL: cfg.BaseURL}, nil
	case "openai", "openai_compatible":
		if provider == "openai" && cfg.APIKey == "" && cfg.BaseURL == "" {
			return nil, fmt.Errorf("openai api_key is required")
		}
		model := cfg.Model
		if model == "" {
			model = "gpt-4o-mini"
		}
		baseURL := strings.TrimRight(cfg.BaseURL, "/")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		return &OpenAIProvider{APIKey: cfg.APIKey, Model: model, BaseURL: baseURL, ProviderName: provider}, nil
	case "anthropic":
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("anthropic api_key is required")
		}
		model := cfg.Model
		if model == "" {
			model = "claude-3-5-haiku-latest"
		}
		return &AnthropicProvider{APIKey: cfg.APIKey, Model: model, BaseURL: cfg.BaseURL}, nil
	default:
		return nil, fmt.Errorf("unsupported llm provider: %s", cfg.Provider)
	}
}

// BuildSystemPrompt constructs a clear extraction instruction with user-configured categories & rules.
func BuildSystemPrompt(req ExtractRequest) string {
	cats := strings.Join(req.Categories, ", ")
	if cats == "" {
		cats = "飲食, 便利店, 交通, 購物, 娛樂, 日用品, 醫療, 居住水電, 其他"
	}
	methods := strings.Join(req.PaymentMethods, ", ")
	if methods == "" {
		methods = "PayPay, Credit Card, Suica / IC, Apple Pay, Cash"
	}
	currency := req.DefaultCurrency
	if currency == "" {
		currency = "JPY"
	}
	tz := req.Timezone
	if tz == "" {
		tz = "Asia/Tokyo"
	}

	var b strings.Builder
	b.WriteString("You are an expense extraction assistant for a personal finance app.\n")
	b.WriteString("Analyze the incoming notification/email text and determine whether it represents an actual financial expense/payment.\n")
	b.WriteString("Promotions, coupons, OTPs, login alerts, balance top-ups/recharges (unless explicitly configured otherwise), or marketing messages are NOT expenses (is_expense=false).\n\n")
	b.WriteString(fmt.Sprintf("Default currency: %s\n", currency))
	b.WriteString(fmt.Sprintf("User timezone: %s\n", tz))
	b.WriteString(fmt.Sprintf("Allowed categories (pick the best match): [%s]\n", cats))
	b.WriteString(fmt.Sprintf("Known payment methods: [%s]\n", methods))
	if strings.TrimSpace(req.CustomInstructions) != "" {
		b.WriteString("\nUser custom instructions:\n")
		b.WriteString(req.CustomInstructions)
		b.WriteString("\n")
	}
	b.WriteString(`
Return ONLY a valid JSON object matching this exact schema:
{
  "is_expense": boolean,
  "confidence": number (0.0 to 1.0),
  "amount": number (positive numeric amount, 0 if not expense),
  "currency": string (3-letter ISO code like "JPY", "HKD", "USD"),
  "merchant": string (store or payee name, empty if unknown),
  "occurred_at": string (ISO-8601 / RFC3339 timestamp with timezone if known, otherwise empty string),
  "payment_method": string (best match from known payment methods or app name),
  "category_suggestion": string (one of the allowed categories),
  "reason": string (brief explanation why it is or is not an expense)
}`)
	return b.String()
}

// BuildUserPrompt formats the incoming event payload for the LLM.
func BuildUserPrompt(req ExtractRequest) string {
	recv := req.ReceivedAt
	if recv.IsZero() {
		recv = time.Now().UTC()
	}
	return fmt.Sprintf(
		"Source: %s\nApp: %s\nReceivedAt: %s\nTitle: %s\nBody: %s\nRawText: %s",
		req.Source, req.AppName, recv.Format(time.RFC3339), req.Title, req.Body, req.RawText,
	)
}

// ParseJSONResult strips optional markdown code fences and parses ExtractResult JSON.
func ParseJSONResult(raw string) (*ExtractResult, error) {
	cleaned := strings.TrimSpace(raw)
	if strings.HasPrefix(cleaned, "```") {
		lines := strings.Split(cleaned, "\n")
		if len(lines) >= 2 {
			lines = lines[1:]
		}
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "```" {
			lines = lines[:len(lines)-1]
		}
		cleaned = strings.TrimSpace(strings.Join(lines, "\n"))
	}
	// Find outermost JSON braces in case extra text wrapped it
	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start >= 0 && end > start {
		cleaned = cleaned[start : end+1]
	}

	var res ExtractResult
	if err := json.Unmarshal([]byte(cleaned), &res); err != nil {
		return nil, fmt.Errorf("parse llm json: %w (raw=%s)", err, raw)
	}
	return &res, nil
}
