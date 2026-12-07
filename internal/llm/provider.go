package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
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

Merchant & Branch Separation Rules (IMPORTANT):
- Always separate the chain/brand/store name ("merchant") from the branch, outlet, location, or store number ("branch") so transactions from different branches of the same brand share the exact same "merchant".
- NEVER leave the branch/location suffix inside "merchant" once separated.
- This applies whether or not there is a space between the brand and branch (e.g. Japanese/Chinese concatenated store names, bank statement codes, parentheses, or dashes).
- Examples:
  * "7-Eleven 旺角店" or "7-ELEVEN (MONG KOK)" -> "merchant": "7-Eleven", "branch": "旺角店" / "Mong Kok"
  * "7仔 銅鑼灣分店" -> "merchant": "7仔", "branch": "銅鑼灣分店"
  * "セブン-イレブン渋谷駅前店" or "セブン-イレブン 渋谷駅前店" -> "merchant": "セブン-イレブン", "branch": "渋谷駅前店"
  * "ファミリーマート新宿南口店" -> "merchant": "ファミリーマート", "branch": "新宿南口店"
  * "STARBUCKS COFFEE - CENTRAL" -> "merchant": "Starbucks", "branch": "Central"
  * "McDonald's #1234" -> "merchant": "McDonald's", "branch": "#1234"
  * "Apple.com/bill" (no branch) -> "merchant": "Apple", "branch": ""

Return ONLY a compact single-line JSON object (no markdown fences, no extra whitespace) matching this schema:
{
  "is_expense": boolean (true if this is a recordable expense, refund, income, or transfer),
  "tx_type": string ("expense", "income", "refund", or "transfer"; default "expense"),
  "confidence": number (0.0 to 1.0),
  "amount": number (positive numeric amount, 0 if not recordable),
  "currency": string (3-letter ISO code like "JPY", "HKD", "USD", "TWD"),
  "merchant": string (normalized brand, store, payer, or payee name ONLY — without branch/location suffix; empty if unknown),
  "branch": string (branch, store location, outlet, or store number if present; empty string if none),
  "occurred_at": string (ISO-8601 / RFC3339 timestamp with timezone if known, otherwise empty string),
  "payment_method": string (best match from known payment methods or app name),
  "category_suggestion": string (one of the allowed categories),
  "reason": string (empty string "" when is_expense=true and confidence>=0.7; otherwise a concise 3-8 word reason)
}`

const DefaultReportSystemPrompt = `你係一位簡潔貼地嘅個人理財助手，用繁體中文／廣東話寫 2 至 3 點消費總結同實用建議（每點用「• 」開頭，總字數 120 字以內，唔好用任何 Markdown 符號例如 **、# 或反引號）。`

const DefaultCSVCategorizeSystemPrompt = `You are a personal finance assistant. For each raw merchant string, classify it into one of the allowed categories: [{{categories}}].
Always separate the normalized brand/chain name ("merchant") from any branch/store location/store number ("branch") — even when there is no space between them (e.g. "セブン-イレブン渋谷駅前店" -> merchant "セブン-イレブン", branch "渋谷駅前店"; "7-ELEVEN (MONG KOK)" -> merchant "7-Eleven", branch "Mong Kok"; "7仔 旺角店" -> merchant "7仔", branch "旺角店").
Never repeat the branch name inside "merchant".
Return ONLY compact single-line JSON (no markdown fences) mapping each exact input string to an object with "category", plus "merchant" and "branch" ONLY when normalized/present (omit "merchant" if unchanged, omit "branch" if none), e.g.:
{"7-Eleven 旺角店":{"category":"便利店","merchant":"7-Eleven","branch":"旺角店"},"セブン-イレブン渋谷駅前店":{"category":"便利店","merchant":"セブン-イレブン","branch":"渋谷駅前店"},"City Transit":{"category":"交通"}}`

const DefaultCSVDetectSystemPrompt = `You are a CSV schema detector for a personal finance app.
Given the first few rows of a bank/card CSV, return ONLY valid JSON:
{"date_column": string, "merchant_column": string, "amount_column": string, "type_column": string, "sign_mode": "positive_expense"|"negative_expense"}
Use exact header names if a header row exists, otherwise 0-based column index strings like "0", "1", "2".`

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
	Branch             string  `json:"branch"`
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

// ModelLister is an optional interface implemented by providers that support dynamic model discovery.
type ModelLister interface {
	ListModels(ctx context.Context) ([]string, error)
}

// ProviderMeta describes a registered LLM provider for API discovery and dynamic UI selection.
type ProviderMeta struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	DefaultModel    string   `json:"default_model"`
	Models          []string `json:"models"`
	EnvVar          string   `json:"env_var,omitempty"`
	RequiresAPIKey  bool     `json:"requires_api_key"`
	SupportsBaseURL bool     `json:"supports_base_url"`
}

// ProviderFactory constructs a Provider instance from runtime settings.
type ProviderFactory func(cfg domain.LLMSettings) (Provider, error)

type registeredProvider struct {
	meta    ProviderMeta
	factory ProviderFactory
}

var (
	providerRegMu    sync.RWMutex
	providerReg      = map[string]registeredProvider{}
	providerRegOrder []string
)

// RegisterProvider registers a pluggable LLM provider factory.
// To add a new LLM provider, implement Provider and call RegisterProvider in init().
func RegisterProvider(meta ProviderMeta, factory ProviderFactory) {
	id := strings.ToLower(strings.TrimSpace(meta.ID))
	if id == "" || factory == nil {
		return
	}
	meta.ID = id
	providerRegMu.Lock()
	defer providerRegMu.Unlock()
	if _, exists := providerReg[id]; !exists {
		providerRegOrder = append(providerRegOrder, id)
	}
	providerReg[id] = registeredProvider{meta: meta, factory: factory}
}

// RegisteredProviders returns metadata for all registered LLM providers in registration order.
func RegisteredProviders() []ProviderMeta {
	providerRegMu.RLock()
	defer providerRegMu.RUnlock()
	out := make([]ProviderMeta, 0, len(providerRegOrder))
	for _, id := range providerRegOrder {
		if rp, ok := providerReg[id]; ok {
			out = append(out, rp.meta)
		}
	}
	return out
}

func init() {
	RegisterProvider(ProviderMeta{
		ID:              "gemini",
		Name:            "Google Gemini",
		Description:     "Google Gemini API",
		DefaultModel:    "gemini-2.5-flash",
		EnvVar:          "GEMINI_API_KEY",
		RequiresAPIKey:  true,
		SupportsBaseURL: true,
	}, func(cfg domain.LLMSettings) (Provider, error) {
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("gemini api_key is required")
		}
		model := cfg.Model
		if model == "" {
			model = "gemini-2.5-flash"
		}
		return &GeminiProvider{APIKey: cfg.APIKey, Model: model, BaseURL: cfg.BaseURL}, nil
	})

	RegisterProvider(ProviderMeta{
		ID:              "openai",
		Name:            "OpenAI",
		Description:     "OpenAI Chat Completions API",
		DefaultModel:    "gpt-4o-mini",
		EnvVar:          "OPENAI_API_KEY",
		RequiresAPIKey:  true,
		SupportsBaseURL: true,
	}, func(cfg domain.LLMSettings) (Provider, error) {
		if cfg.APIKey == "" && cfg.BaseURL == "" {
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
		return &OpenAIProvider{APIKey: cfg.APIKey, Model: model, BaseURL: baseURL, ProviderName: "openai"}, nil
	})

	RegisterProvider(ProviderMeta{
		ID:              "anthropic",
		Name:            "Anthropic Claude",
		Description:     "Anthropic Messages API",
		DefaultModel:    "claude-3-5-haiku-latest",
		EnvVar:          "ANTHROPIC_API_KEY",
		RequiresAPIKey:  true,
		SupportsBaseURL: true,
	}, func(cfg domain.LLMSettings) (Provider, error) {
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("anthropic api_key is required")
		}
		model := cfg.Model
		if model == "" {
			model = "claude-3-5-haiku-latest"
		}
		return &AnthropicProvider{APIKey: cfg.APIKey, Model: model, BaseURL: cfg.BaseURL}, nil
	})

	RegisterProvider(ProviderMeta{
		ID:              "openai_compatible",
		Name:            "OpenAI-Compatible (Ollama / OpenRouter / DeepSeek)",
		Description:     "任何相容 OpenAI Chat API 嘅本地或雲端模型服務",
		DefaultModel:    "gpt-4o-mini",
		EnvVar:          "OPENAI_API_KEY",
		RequiresAPIKey:  false,
		SupportsBaseURL: true,
	}, func(cfg domain.LLMSettings) (Provider, error) {
		model := cfg.Model
		if model == "" {
			model = "gpt-4o-mini"
		}
		baseURL := strings.TrimRight(cfg.BaseURL, "/")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		return &OpenAIProvider{APIKey: cfg.APIKey, Model: model, BaseURL: baseURL, ProviderName: "openai_compatible"}, nil
	})
}

// NewProvider constructs an LLM provider from runtime settings via the provider registry.
func NewProvider(cfg domain.LLMSettings) (Provider, error) {
	id := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if id == "" {
		id = "gemini"
	}
	providerRegMu.RLock()
	rp, ok := providerReg[id]
	providerRegMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unsupported llm provider: %s", cfg.Provider)
	}
	return rp.factory(cfg)
}

// ListModels dynamically fetches the available models from the configured provider.
func ListModels(ctx context.Context, cfg domain.LLMSettings) ([]string, error) {
	p, err := NewProvider(cfg)
	if err != nil {
		return nil, err
	}
	lister, ok := p.(ModelLister)
	if !ok {
		return nil, fmt.Errorf("provider %s does not support dynamic model listing", cfg.Provider)
	}
	return lister.ListModels(ctx)
}

// ApplyEnvFallback fills empty APIKey from the registered provider's environment variable.
func ApplyEnvFallback(cfg domain.LLMSettings) domain.LLMSettings {
	if cfg.APIKey != "" {
		return cfg
	}
	id := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if id == "" {
		id = "gemini"
	}
	providerRegMu.RLock()
	rp, ok := providerReg[id]
	providerRegMu.RUnlock()
	if ok && rp.meta.EnvVar != "" {
		if v := os.Getenv(rp.meta.EnvVar); v != "" {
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
		methods = "Credit Card, Debit Card, Apple Pay, Google Pay, Bank Transfer, Cash"
	}
	currency := req.DefaultCurrency
	if currency == "" {
		currency = "USD"
	}
	tz := req.Timezone
	if tz == "" {
		tz = "UTC"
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
	// If user has a custom prompt that predates branch extraction, still instruct the model to separate merchant & branch.
	if req.SystemPromptOverride != "" && !strings.Contains(strings.ToLower(req.SystemPromptOverride), `"branch"`) {
		out += "\n\nAlso separate any store branch/location/outlet suffix from \"merchant\" into a \"branch\" JSON string field (empty string if none), so different branches of the same store share the exact same \"merchant\"."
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

// BuildUserPrompt formats the incoming event payload for the LLM without duplicating Body/RawText.
func BuildUserPrompt(req ExtractRequest) string {
	recv := req.ReceivedAt
	if recv.IsZero() {
		recv = time.Now().UTC()
	}

	var b strings.Builder
	if src := strings.TrimSpace(req.Source); src != "" {
		b.WriteString("Source: ")
		b.WriteString(src)
		b.WriteByte('\n')
	}
	if app := strings.TrimSpace(req.AppName); app != "" {
		b.WriteString("App: ")
		b.WriteString(app)
		b.WriteByte('\n')
	}
	b.WriteString("ReceivedAt: ")
	b.WriteString(recv.Format(time.RFC3339))

	title := strings.TrimSpace(req.Title)
	body := strings.TrimSpace(req.Body)
	raw := strings.TrimSpace(req.RawText)

	// Avoid sending both Body and RawText when RawText is just Title/Body combined.
	rawHasExtra := raw != "" && !isRedundantRawText(raw, req.AppName, title, body)
	if rawHasExtra && (title != "" || body != "") {
		b.WriteString("\nText: ")
		b.WriteString(raw)
		return b.String()
	}
	if title != "" {
		b.WriteString("\nTitle: ")
		b.WriteString(title)
	}
	if body != "" {
		b.WriteString("\nBody: ")
		b.WriteString(body)
	}
	if title == "" && body == "" && raw != "" {
		b.WriteString("\nText: ")
		b.WriteString(raw)
	}
	return b.String()
}

func isRedundantRawText(raw, appName, title, body string) bool {
	if raw == "" {
		return true
	}
	if raw == body || raw == title {
		return true
	}
	if title != "" && body != "" && raw == title+"\n"+body {
		return true
	}
	// Email CombinedText format: "From: <app>\nSubject: <title>\n<body>"
	parts := make([]string, 0, 3)
	if a := strings.TrimSpace(appName); a != "" {
		parts = append(parts, "From: "+a)
	}
	if title != "" {
		parts = append(parts, "Subject: "+title)
	}
	if body != "" {
		parts = append(parts, body)
	}
	return len(parts) > 0 && raw == strings.Join(parts, "\n")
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
	res.Merchant = strings.TrimSpace(res.Merchant)
	res.Branch = strings.TrimSpace(res.Branch)
	return &res, nil
}
