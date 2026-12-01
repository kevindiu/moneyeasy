package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

const DefaultExtractionSystemPrompt = `You are an expense extraction assistant for a personal finance app.
Analyze the incoming notification/email text and determine whether it represents an actual financial transaction (expense, refund, income, or transfer).
Promotions, coupons, OTPs, login alerts, balance top-ups/recharges (unless explicitly configured otherwise), or marketing messages are NOT transactions (is_expense=false).

Default currency: {{default_currency}}
User timezone: {{timezone}}
Allowed categories (pick the best match): [{{categories}}]
Known payment methods: [{{payment_methods}}]

User custom instructions:
{{custom_instructions}}

Return ONLY a valid JSON object matching this exact schema:
{
  "is_expense": boolean (true if this is a recordable expense, refund, income, or transfer),
  "tx_type": string ("expense", "income", "refund", or "transfer"; default "expense"),
  "confidence": number (0.0 to 1.0),
  "amount": number (positive numeric amount, 0 if not recordable),
  "currency": string (3-letter ISO code like "JPY", "HKD", "USD", "TWD"),
  "merchant": string (store, payer, or payee name, empty if unknown),
  "occurred_at": string (ISO-8601 / RFC3339 timestamp with timezone if known, otherwise empty string),
  "payment_method": string (best match from known payment methods or app name),
  "category_suggestion": string (one of the allowed categories),
  "reason": string (brief explanation why it is or is not recordable)
}`

const DefaultReportSystemPrompt = `你係一位簡潔貼地嘅個人理財助手，用繁體中文/廣東話寫 2 至 3 點消費總結同實用建議（總字數 120 字以內，唔好用 markdown 標題）。`

const DefaultCSVCategorizeSystemPrompt = `You are a personal finance assistant. Classify each merchant name into one of the allowed categories: [{{categories}}].
Return ONLY a valid JSON object mapping each exact merchant string to the best category name from the allowed list, e.g.:
{"Starbucks": "飲食", "JR東日本": "交通"}`

// ExtractRequest provides all context required for the LLM to classify and extract an expense.
type ExtractRequest struct {
	Source               string
	AppName              string
	Title                string
	Body                 string
	RawText              string
	ReceivedAt           time.Time
	DefaultCurrency      string
	Timezone             string
	Categories           []string
	PaymentMethods       []string
	CustomInstructions   string
	SystemPromptOverride string
}

// ExtractResult is the structured JSON output expected from any LLM provider.
type ExtractResult struct {
	IsExpense          bool    `json:"is_expense"`
	TxType             string  `json:"tx_type"`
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

// ApplyEnvFallback fills empty APIKey from provider-specific environment variables.
func ApplyEnvFallback(cfg domain.LLMSettings) domain.LLMSettings {
	if cfg.APIKey != "" {
		return cfg
	}
	switch strings.ToLower(cfg.Provider) {
	case "gemini", "":
		if v := os.Getenv("GEMINI_API_KEY"); v != "" {
			cfg.APIKey = v
		}
	case "openai":
		if v := os.Getenv("OPENAI_API_KEY"); v != "" {
			cfg.APIKey = v
		}
	case "anthropic":
		if v := os.Getenv("ANTHROPIC_API_KEY"); v != "" {
			cfg.APIKey = v
		}
	}
	return cfg
}

// BuildSystemPrompt constructs a clear extraction instruction using user-editable prompt templates.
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
	custom := strings.TrimSpace(req.CustomInstructions)
	if custom == "" {
		custom = "None"
	}

	tmpl := strings.TrimSpace(req.SystemPromptOverride)
	if tmpl == "" {
		tmpl = DefaultExtractionSystemPrompt
	}

	repl := strings.NewReplacer(
		"{{default_currency}}", currency,
		"{{timezone}}", tz,
		"{{categories}}", cats,
		"{{payment_methods}}", methods,
		"{{custom_instructions}}", custom,
	)
	out := repl.Replace(tmpl)

	// If user wrote a fully custom prompt without placeholders, still append context & custom instructions.
	if req.SystemPromptOverride != "" && !strings.Contains(req.SystemPromptOverride, "{{categories}}") {
		out += fmt.Sprintf("\n\nDefault currency: %s\nUser timezone: %s\nAllowed categories: [%s]\nKnown payment methods: [%s]", currency, tz, cats, methods)
		if strings.TrimSpace(req.CustomInstructions) != "" && !strings.Contains(req.SystemPromptOverride, "{{custom_instructions}}") {
			out += "\nUser custom instructions:\n" + req.CustomInstructions
		}
	}
	return out
}

// BuildCSVCategorizePrompt substitutes categories into the CSV categorization system prompt.
func BuildCSVCategorizePrompt(tmpl string, categories []string) string {
	cats := strings.Join(categories, ", ")
	if strings.TrimSpace(tmpl) == "" {
		tmpl = DefaultCSVCategorizeSystemPrompt
	}
	out := strings.ReplaceAll(tmpl, "{{categories}}", cats)
	if !strings.Contains(tmpl, "{{categories}}") && cats != "" {
		out += "\nAllowed categories: [" + cats + "]"
	}
	return out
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
