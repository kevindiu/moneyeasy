package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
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
