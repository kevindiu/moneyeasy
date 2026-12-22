package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

type captureRoundTripper struct {
	lastBody []byte
	respBody string
}

func (c *captureRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		c.lastBody, _ = io.ReadAll(req.Body)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewBufferString(c.respBody)),
	}, nil
}

func TestGeminiThinkingConfigAcrossGenerations(t *testing.T) {
	okResp := `{"candidates":[{"content":{"parts":[{"text":"{\"is_expense\":true,\"amount\":50,\"currency\":\"HKD\",\"merchant\":\"7-Eleven\",\"branch\":\"旺角店\"}"}]}}]}`

	// 1. gemini-3.1-flash-lite should set thinkingConfig.thinkingLevel = "minimal" (both JSON and CompleteText)
	rt3 := &captureRoundTripper{respBody: okResp}
	p3 := &GeminiProvider{
		APIKey:     "test",
		Model:      "gemini-3.1-flash-lite",
		HTTPClient: &http.Client{Transport: rt3},
	}
	if _, err := p3.CompleteText(context.Background(), "sys", "user"); err != nil {
		t.Fatalf("CompleteText gemini-3.1-flash-lite error: %v", err)
	}
	var payload3 map[string]any
	_ = json.Unmarshal(rt3.lastBody, &payload3)
	genCfg3, _ := payload3["generationConfig"].(map[string]any)
	tc3, ok := genCfg3["thinkingConfig"].(map[string]any)
	if !ok || tc3["thinkingLevel"] != "minimal" {
		t.Fatalf("expected thinkingLevel=minimal for gemini-3.1-flash-lite, got %+v", genCfg3)
	}

	// 2. gemini-3-pro should set thinkingConfig.thinkingLevel = "low"
	rt3Pro := &captureRoundTripper{respBody: okResp}
	p3Pro := &GeminiProvider{
		APIKey:     "test",
		Model:      "gemini-3-pro-preview",
		HTTPClient: &http.Client{Transport: rt3Pro},
	}
	if _, err := p3Pro.ExtractExpense(context.Background(), ExtractRequest{RawText: "7-Eleven 50"}); err != nil {
		t.Fatalf("ExtractExpense gemini-3-pro error: %v", err)
	}
	var payload3Pro map[string]any
	_ = json.Unmarshal(rt3Pro.lastBody, &payload3Pro)
	genCfg3Pro, _ := payload3Pro["generationConfig"].(map[string]any)
	tc3Pro, ok := genCfg3Pro["thinkingConfig"].(map[string]any)
	if !ok || tc3Pro["thinkingLevel"] != "low" {
		t.Fatalf("expected thinkingLevel=low for gemini-3-pro, got %+v", genCfg3Pro)
	}

	// 3. legacy gemini-2.5-flash should set thinkingConfig.thinkingBudget = 0
	rt := &captureRoundTripper{respBody: okResp}
	p := &GeminiProvider{
		APIKey:     "test",
		Model:      "gemini-2.5-flash",
		HTTPClient: &http.Client{Transport: rt},
	}
	if _, err := p.ExtractExpense(context.Background(), ExtractRequest{RawText: "7-Eleven 旺角店 50"}); err != nil {
		t.Fatalf("ExtractExpense error: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(rt.lastBody, &payload); err != nil {
		t.Fatalf("unmarshal request body: %v", err)
	}
	genCfg, _ := payload["generationConfig"].(map[string]any)
	tc, ok := genCfg["thinkingConfig"].(map[string]any)
	if !ok || tc["thinkingBudget"] != float64(0) {
		t.Fatalf("expected thinkingBudget=0 for gemini-2.5-flash, got %+v", genCfg)
	}

	// 4. legacy gemini-2.5-pro should NOT set thinkingBudget=0
	rtPro := &captureRoundTripper{respBody: okResp}
	pPro := &GeminiProvider{
		APIKey:     "test",
		Model:      "gemini-2.5-pro",
		HTTPClient: &http.Client{Transport: rtPro},
	}
	if _, err := pPro.ExtractExpense(context.Background(), ExtractRequest{RawText: "7-Eleven 旺角店 50"}); err != nil {
		t.Fatalf("ExtractExpense pro error: %v", err)
	}
	var payloadPro map[string]any
	_ = json.Unmarshal(rtPro.lastBody, &payloadPro)
	genCfgPro, _ := payloadPro["generationConfig"].(map[string]any)
	if _, exists := genCfgPro["thinkingConfig"]; exists {
		t.Fatalf("expected no thinkingConfig for gemini-2.5-pro, got %+v", genCfgPro)
	}

	// 5. pre-thinking gemini-2.0-flash should NOT set thinkingConfig, while future gemini-4-flash uses thinkingLevel=minimal
	if tc := geminiThinkingConfig("gemini-2.0-flash"); tc != nil {
		t.Fatalf("expected nil thinkingConfig for gemini-2.0-flash, got %+v", tc)
	}
	if tc := geminiThinkingConfig("gemini-4-flash"); tc == nil || tc["thinkingLevel"] != "minimal" {
		t.Fatalf("expected thinkingLevel=minimal for future gemini-4-flash, got %+v", tc)
	}
}

func TestBuildUserPromptDeduplicatesPayload(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)

	// 1. Push with Title + Body + Combined RawText should not repeat Body
	pushPrompt := BuildUserPrompt(ExtractRequest{
		Source:     "push",
		AppName:    "PayPay",
		Title:      "お支払い完了",
		Body:       "セブン-イレブン渋谷店で500円のお支払い",
		RawText:    "お支払い完了\nセブン-イレブン渋谷店で500円のお支払い",
		ReceivedAt: now,
	})
	if strings.Count(pushPrompt, "セブン-イレブン渋谷店で500円のお支払い") != 1 {
		t.Fatalf("expected push body once, got:\n%s", pushPrompt)
	}

	// 2. Email with From + Subject + Body + Combined RawText should not repeat Body
	emailPrompt := BuildUserPrompt(ExtractRequest{
		Source:     "email",
		AppName:    "alerts@bank.com",
		Title:      "Card Alert",
		Body:       "You spent HKD 85 at 7-Eleven Mong Kok.",
		RawText:    "From: alerts@bank.com\nSubject: Card Alert\nYou spent HKD 85 at 7-Eleven Mong Kok.",
		ReceivedAt: now,
	})
	if strings.Count(emailPrompt, "You spent HKD 85 at 7-Eleven Mong Kok.") != 1 {
		t.Fatalf("expected email body once, got:\n%s", emailPrompt)
	}

	// 3. QuickParse with RawText only should include Text once and omit empty Title/Body
	quickPrompt := BuildUserPrompt(ExtractRequest{
		Source:     "manual_nl",
		AppName:    "QuickAdd",
		RawText:    "7仔 旺角店 35蚊",
		ReceivedAt: now,
	})
	if strings.Contains(quickPrompt, "Title:") || strings.Contains(quickPrompt, "Body:") {
		t.Fatalf("expected no empty Title/Body lines, got:\n%s", quickPrompt)
	}
	if !strings.Contains(quickPrompt, "Text: 7仔 旺角店 35蚊") {
		t.Fatalf("expected Text line, got:\n%s", quickPrompt)
	}

	// 4. Push where RawText has extra text beyond Body should still include it once
	extraPrompt := BuildUserPrompt(ExtractRequest{
		Source:     "push",
		AppName:    "BankApp",
		Title:      "Alert",
		Body:       "HKD 100",
		RawText:    "Alert\nHKD 100\nMerchant: 7-Eleven Central",
		ReceivedAt: now,
	})
	if strings.Count(extraPrompt, "HKD 100") != 1 || !strings.Contains(extraPrompt, "Merchant: 7-Eleven Central") {
		t.Fatalf("expected extra raw text once without duplicating body, got:\n%s", extraPrompt)
	}
}

func TestBuildUserPromptTruncatesLongEmailAndStripsURLs(t *testing.T) {
	longURL := "https://tracking.example.com/click?token=abcdefghijklmnopqrstuvwxyz0123456789"
	body := "Charge: USD 19.99 at Cloud Service\n\n\n\n" + longURL + "\n" + strings.Repeat("詳細條款內容", 500)
	prompt := BuildUserPrompt(ExtractRequest{
		Source:     "email",
		AppName:    "billing@cloud.example",
		Title:      "Monthly Receipt",
		Body:       body,
		RawText:    body,
		ReceivedAt: time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC),
	})
	if strings.Contains(prompt, longURL) {
		t.Fatalf("expected long tracking URL to be stripped, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "[url]") {
		t.Fatalf("expected [url] placeholder in prompt, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "…") {
		t.Fatalf("expected truncated body to end with ellipsis, got len=%d", len([]rune(prompt)))
	}
	if len([]rune(prompt)) > 2100 {
		t.Fatalf("expected truncated prompt <= 2100 runes, got %d", len([]rune(prompt)))
	}
}

type stubLLMProvider struct {
	name          string
	extractCalled int
	textCalled    int
	extractErr    error
	textErr       error
	extractRes    *ExtractResult
	textRes       string
}

func (s *stubLLMProvider) Name() string { return s.name }
func (s *stubLLMProvider) ExtractExpense(_ context.Context, _ ExtractRequest) (*ExtractResult, error) {
	s.extractCalled++
	if s.extractErr != nil {
		return nil, s.extractErr
	}
	return s.extractRes, nil
}
func (s *stubLLMProvider) CompleteText(_ context.Context, _, _ string) (string, error) {
	s.textCalled++
	if s.textErr != nil {
		return "", s.textErr
	}
	return s.textRes, nil
}

func TestFallbackProviderBehavior(t *testing.T) {
	// 1. Primary succeeds -> fallback not called, Name() == primary
	p1 := &stubLLMProvider{name: "gemini", extractRes: &ExtractResult{IsExpense: true, Amount: 42}}
	f1 := &stubLLMProvider{name: "openai", extractRes: &ExtractResult{IsExpense: true, Amount: 99}}
	w1 := NewFallbackProvider(p1, f1)
	res, err := w1.ExtractExpense(context.Background(), ExtractRequest{RawText: "lunch 42"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Amount != 42 || f1.extractCalled != 0 || w1.Name() != "gemini" {
		t.Fatalf("expected primary used without fallback, got amount=%v fbCalls=%d name=%s", res.Amount, f1.extractCalled, w1.Name())
	}

	// 2. Primary fails -> fallback succeeds, Name() == fallback
	p2 := &stubLLMProvider{name: "gemini", extractErr: errors.New("429 rate limit"), textErr: errors.New("503 down")}
	f2 := &stubLLMProvider{name: "openai", extractRes: &ExtractResult{IsExpense: true, Amount: 55}, textRes: "ok from backup"}
	w2 := NewFallbackProvider(p2, f2)
	res, err = w2.ExtractExpense(context.Background(), ExtractRequest{RawText: "coffee 55"})
	if err != nil {
		t.Fatalf("expected fallback ExtractExpense success, got %v", err)
	}
	if res.Amount != 55 || p2.extractCalled != 1 || f2.extractCalled != 1 || w2.Name() != "openai" {
		t.Fatalf("unexpected fallback state: amount=%v pCalls=%d fCalls=%d name=%s", res.Amount, p2.extractCalled, f2.extractCalled, w2.Name())
	}
	txt, err := w2.CompleteText(context.Background(), "sys", "user")
	if err != nil || txt != "ok from backup" || w2.Name() != "openai" {
		t.Fatalf("expected fallback CompleteText success, got txt=%q err=%v name=%s", txt, err, w2.Name())
	}

	// 3. Both fail -> combined error
	p3 := &stubLLMProvider{name: "gemini", extractErr: errors.New("primary boom")}
	f3 := &stubLLMProvider{name: "anthropic", extractErr: errors.New("fallback boom")}
	w3 := NewFallbackProvider(p3, f3)
	if _, err := w3.ExtractExpense(context.Background(), ExtractRequest{RawText: "x"}); err == nil ||
		!strings.Contains(err.Error(), "primary boom") || !strings.Contains(err.Error(), "fallback boom") {
		t.Fatalf("expected combined error, got %v", err)
	}

	// 4. context.Canceled does not call fallback
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p4 := &stubLLMProvider{name: "gemini", extractErr: context.Canceled}
	f4 := &stubLLMProvider{name: "openai", extractRes: &ExtractResult{IsExpense: true, Amount: 10}}
	w4 := NewFallbackProvider(p4, f4)
	if _, err := w4.ExtractExpense(ctx, ExtractRequest{RawText: "x"}); err == nil {
		t.Fatalf("expected canceled error")
	}
	if f4.extractCalled != 0 {
		t.Fatalf("expected fallback NOT called when context is canceled, got %d", f4.extractCalled)
	}
}

func TestNewProviderAndApplyEnvFallbackWithBackup(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "env-gemini")
	t.Setenv("OPENAI_API_KEY", "env-openai")

	cfg := ApplyEnvFallback(domain.LLMSettings{
		Provider:         "gemini",
		FallbackEnabled:  true,
		FallbackProvider: "openai",
	})
	if cfg.APIKey != "env-gemini" || cfg.FallbackAPIKey != "env-openai" {
		t.Fatalf("expected both env keys filled, got primary=%q fallback=%q", cfg.APIKey, cfg.FallbackAPIKey)
	}
	prov, err := NewProvider(cfg)
	if err != nil {
		t.Fatalf("NewProvider failed: %v", err)
	}
	if _, ok := prov.(*fallbackProvider); !ok {
		t.Fatalf("expected *fallbackProvider when both primary and fallback are valid, got %T", prov)
	}
	if !strings.HasPrefix(prov.Name(), "gemini") {
		t.Fatalf("expected initial Name() starting with gemini, got %s", prov.Name())
	}

	// If primary lacks APIKey and fallback is valid, NewProvider returns fallback directly
	t.Setenv("GEMINI_API_KEY", "")
	fbOnly, err := NewProvider(domain.LLMSettings{
		Provider:         "gemini",
		FallbackEnabled:  true,
		FallbackProvider: "openai",
		FallbackAPIKey:   "explicit-openai",
	})
	if err != nil {
		t.Fatalf("expected fallback-only provider, got err=%v", err)
	}
	if !strings.HasPrefix(fbOnly.Name(), "openai") {
		t.Fatalf("expected Name() starting with openai, got %s", fbOnly.Name())
	}
}
