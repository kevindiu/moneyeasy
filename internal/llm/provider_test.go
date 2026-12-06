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

func TestGeminiDisablesThinkingOn25FlashJSONMode(t *testing.T) {
	okResp := `{"candidates":[{"content":{"parts":[{"text":"{\"is_expense\":true,\"amount\":50,\"currency\":\"HKD\",\"merchant\":\"7-Eleven\",\"branch\":\"旺角店\"}"}]}}]}`

	// 1. gemini-2.5-flash should set thinkingConfig.thinkingBudget = 0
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

	// 2. gemini-2.5-pro should NOT set thinkingBudget=0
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
