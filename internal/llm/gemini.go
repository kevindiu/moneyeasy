package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
)

type GeminiProvider struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
}

func (g *GeminiProvider) httpClient() *http.Client {
	if g.HTTPClient != nil {
		return g.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (g *GeminiProvider) ListModels(ctx context.Context) ([]string, error) {
	base := strings.TrimRight(g.BaseURL, "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	endpoint := base + "/models?pageSize=200"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("x-goog-api-key", g.APIKey)

	resp, err := g.httpClient().Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gemini list models: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("gemini list models status %d: %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Models []struct {
			Name                       string   `json:"name"`
			SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode gemini models: %w", err)
	}

	seen := make(map[string]struct{}, len(parsed.Models))
	out := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if len(m.SupportedGenerationMethods) > 0 && !slices.Contains(m.SupportedGenerationMethods, "generateContent") {
			continue
		}
		id := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
		if id == "" {
			continue
		}
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (g *GeminiProvider) Name() string {
	return "gemini:" + g.Model
}

func (g *GeminiProvider) ExtractExpense(ctx context.Context, req ExtractRequest) (*ExtractResult, error) {
	raw, err := g.generate(ctx, BuildSystemPrompt(req), BuildUserPrompt(req), true)
	if err != nil {
		return nil, err
	}
	return ParseJSONResult(raw)
}

func (g *GeminiProvider) CompleteText(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	return g.generate(ctx, systemPrompt, userPrompt, false)
}

func (g *GeminiProvider) generate(ctx context.Context, systemPrompt, userPrompt string, jsonMode bool) (string, error) {
	if strings.TrimSpace(g.Model) == "" {
		return "", fmt.Errorf("gemini model is required: please fetch and select a model in Settings")
	}
	base := strings.TrimRight(g.BaseURL, "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	endpoint := fmt.Sprintf("%s/models/%s:generateContent", base, g.Model)

	genCfg := map[string]any{
		"temperature": 0.2,
	}
	if jsonMode {
		genCfg["temperature"] = 0.1
		genCfg["responseMimeType"] = "application/json"
	}
	if tc := geminiThinkingConfig(g.Model); tc != nil {
		genCfg["thinkingConfig"] = tc
	}

	payload := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": systemPrompt}},
		},
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": []map[string]string{{"text": userPrompt}},
			},
		},
		"generationConfig": genCfg,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", g.APIKey)

	resp, err := g.httpClient().Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("gemini request: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("gemini status %d: %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini returned empty candidates")
	}
	return parsed.Candidates[0].Content.Parts[0].Text, nil
}

// geminiThinkingConfig returns a low-cost thinking configuration appropriate for the model generation:
// - Pre-thinking models (Gemini 1.x / 2.0): nil
// - Legacy Gemini 2.5 Flash: thinkingBudget = 0 (2.5 Pro: nil)
// - Gemini 3+ (and future generations): thinkingLevel = "minimal" for Flash, "low" otherwise
func geminiThinkingConfig(model string) map[string]any {
	m := strings.ToLower(strings.TrimSpace(model))
	if !strings.Contains(m, "gemini-") {
		return nil
	}
	if strings.Contains(m, "gemini-1.") || strings.Contains(m, "gemini-2.0") {
		return nil
	}
	if strings.Contains(m, "gemini-2.5") {
		if strings.Contains(m, "flash") {
			return map[string]any{"thinkingBudget": 0}
		}
		return nil
	}
	if strings.Contains(m, "flash") {
		return map[string]any{"thinkingLevel": "minimal"}
	}
	return map[string]any{"thinkingLevel": "low"}
}
