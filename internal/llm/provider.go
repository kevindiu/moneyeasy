package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

const DefaultExtractionSystemPrompt = `Extract financial transactions (expense/refund/income/transfer) from notifications/emails. Non-transactions (promos, coupons, OTPs, login alerts, marketing, top-ups unless specified) -> is_expense=false.

Currency: {{default_currency}} | TZ: {{timezone}}
Categories: [{{categories}}]
Payment methods: [{{payment_methods}}]
Custom: {{custom_instructions}}

Split brand ("merchant") from branch/location/store# ("branch"), even without spaces:
- "7-Eleven 旺角店" -> merchant:"7-Eleven", branch:"旺角店"
- "セブン-イレブン渋谷駅前店" -> merchant:"セブン-イレブン", branch:"渋谷駅前店"
- "STARBUCKS - CENTRAL" -> merchant:"Starbucks", branch:"Central"

Return ONLY compact single-line JSON (no markdown):
{"is_expense":bool,"tx_type":"expense"|"income"|"refund"|"transfer","confidence":0-1,"amount":number,"currency":"ISO3","merchant":"brand only","branch":"location or empty","occurred_at":"RFC3339 or empty","payment_method":"string","category_suggestion":"allowed category","reason":"empty if is_expense&&confidence>=0.7 else 3-8 words"}`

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
		EnvVar:          "GEMINI_API_KEY",
		RequiresAPIKey:  true,
		SupportsBaseURL: true,
	}, func(cfg domain.LLMSettings) (Provider, error) {
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("gemini api_key is required")
		}
		return &GeminiProvider{APIKey: cfg.APIKey, Model: strings.TrimSpace(cfg.Model), BaseURL: cfg.BaseURL}, nil
	})

	RegisterProvider(ProviderMeta{
		ID:              "openai",
		Name:            "OpenAI",
		Description:     "OpenAI Chat Completions API",
		EnvVar:          "OPENAI_API_KEY",
		RequiresAPIKey:  true,
		SupportsBaseURL: true,
	}, func(cfg domain.LLMSettings) (Provider, error) {
		if cfg.APIKey == "" && cfg.BaseURL == "" {
			return nil, fmt.Errorf("openai api_key is required")
		}
		baseURL := strings.TrimRight(cfg.BaseURL, "/")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		return &OpenAIProvider{APIKey: cfg.APIKey, Model: strings.TrimSpace(cfg.Model), BaseURL: baseURL, ProviderName: "openai"}, nil
	})

	RegisterProvider(ProviderMeta{
		ID:              "anthropic",
		Name:            "Anthropic Claude",
		Description:     "Anthropic Messages API",
		EnvVar:          "ANTHROPIC_API_KEY",
		RequiresAPIKey:  true,
		SupportsBaseURL: true,
	}, func(cfg domain.LLMSettings) (Provider, error) {
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("anthropic api_key is required")
		}
		return &AnthropicProvider{APIKey: cfg.APIKey, Model: strings.TrimSpace(cfg.Model), BaseURL: cfg.BaseURL}, nil
	})

	RegisterProvider(ProviderMeta{
		ID:              "openai_compatible",
		Name:            "OpenAI-Compatible (Ollama / OpenRouter / DeepSeek)",
		Description:     "任何相容 OpenAI Chat API 嘅本地或雲端模型服務",
		EnvVar:          "OPENAI_API_KEY",
		RequiresAPIKey:  false,
		SupportsBaseURL: true,
	}, func(cfg domain.LLMSettings) (Provider, error) {
		baseURL := strings.TrimRight(cfg.BaseURL, "/")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		return &OpenAIProvider{APIKey: cfg.APIKey, Model: strings.TrimSpace(cfg.Model), BaseURL: baseURL, ProviderName: "openai_compatible"}, nil
	})
}

func newSingleProvider(providerID, model, apiKey, baseURL string) (Provider, error) {
	id := strings.ToLower(strings.TrimSpace(providerID))
	if id == "" {
		id = "gemini"
	}
	providerRegMu.RLock()
	rp, ok := providerReg[id]
	providerRegMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unsupported llm provider: %s", providerID)
	}
	return rp.factory(domain.LLMSettings{
		Provider: id,
		Model:    model,
		APIKey:   apiKey,
		BaseURL:  baseURL,
	})
}

func applySingleEnvFallback(providerID, apiKey string) string {
	if apiKey != "" {
		return apiKey
	}
	id := strings.ToLower(strings.TrimSpace(providerID))
	if id == "" {
		id = "gemini"
	}
	providerRegMu.RLock()
	rp, ok := providerReg[id]
	providerRegMu.RUnlock()
	if ok && rp.meta.EnvVar != "" {
		if v := os.Getenv(rp.meta.EnvVar); v != "" {
			return v
		}
	}
	return apiKey
}

// NewProvider constructs an LLM provider from runtime settings via the provider registry.
// When FallbackEnabled is true and FallbackProvider is configured, returns a fallback wrapper
// (or whichever side can be initialized if only one side is valid).
func NewProvider(cfg domain.LLMSettings) (Provider, error) {
	primary, primaryErr := newSingleProvider(cfg.Provider, cfg.Model, cfg.APIKey, cfg.BaseURL)
	if !cfg.FallbackEnabled || strings.TrimSpace(cfg.FallbackProvider) == "" {
		return primary, primaryErr
	}
	fb, fbErr := newSingleProvider(cfg.FallbackProvider, cfg.FallbackModel, cfg.FallbackAPIKey, cfg.FallbackBaseURL)
	if primaryErr != nil && fbErr != nil {
		return nil, fmt.Errorf("primary (%s): %v; fallback (%s): %w", cfg.Provider, primaryErr, cfg.FallbackProvider, fbErr)
	}
	if primaryErr != nil {
		log.Printf("llm: primary provider (%s) unavailable (%v), using fallback (%s)", cfg.Provider, primaryErr, cfg.FallbackProvider)
		return fb, nil
	}
	if fbErr != nil {
		log.Printf("llm: fallback provider (%s) unavailable (%v), continuing with primary (%s)", cfg.FallbackProvider, fbErr, cfg.Provider)
		return primary, nil
	}
	return NewFallbackProvider(primary, fb), nil
}

// ListModels dynamically fetches the available models from the configured provider.
func ListModels(ctx context.Context, cfg domain.LLMSettings) ([]string, error) {
	p, err := newSingleProvider(cfg.Provider, cfg.Model, cfg.APIKey, cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	lister, ok := p.(ModelLister)
	if !ok {
		return nil, fmt.Errorf("provider %s does not support dynamic model listing", cfg.Provider)
	}
	return lister.ListModels(ctx)
}

// ApplyEnvFallback fills empty APIKey (and FallbackAPIKey when enabled) from each registered provider's environment variable.
func ApplyEnvFallback(cfg domain.LLMSettings) domain.LLMSettings {
	cfg.APIKey = applySingleEnvFallback(cfg.Provider, cfg.APIKey)
	if cfg.FallbackEnabled && strings.TrimSpace(cfg.FallbackProvider) != "" {
		cfg.FallbackAPIKey = applySingleEnvFallback(cfg.FallbackProvider, cfg.FallbackAPIKey)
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

var (
	longURLRe    = regexp.MustCompile(`https?://\S{40,}`)
	multiBlankRe = regexp.MustCompile(`\n{3,}`)
)

const maxPromptBodyRunes = 1800

func cleanAndTruncateBody(s string, maxRunes int) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = longURLRe.ReplaceAllString(s, "[url]")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	s = strings.TrimSpace(multiBlankRe.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
	runes := []rune(s)
	if maxRunes > 0 && len(runes) > maxRunes {
		return strings.TrimSpace(string(runes[:maxRunes])) + "…"
	}
	return s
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
		b.WriteString(cleanAndTruncateBody(raw, maxPromptBodyRunes))
		return b.String()
	}
	if title != "" {
		b.WriteString("\nTitle: ")
		b.WriteString(title)
	}
	if body != "" {
		b.WriteString("\nBody: ")
		b.WriteString(cleanAndTruncateBody(body, maxPromptBodyRunes))
	}
	if title == "" && body == "" && raw != "" {
		b.WriteString("\nText: ")
		b.WriteString(cleanAndTruncateBody(raw, maxPromptBodyRunes))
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
