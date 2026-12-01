package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type AnthropicProvider struct {
	APIKey  string
	Model   string
	BaseURL string
}

func (a *AnthropicProvider) Name() string {
	return "anthropic:" + a.Model
}

func (a *AnthropicProvider) ExtractExpense(ctx context.Context, req ExtractRequest) (*ExtractResult, error) {
	raw, err := a.generate(ctx, BuildSystemPrompt(req), BuildUserPrompt(req), 0.1)
	if err != nil {
		return nil, err
	}
	return ParseJSONResult(raw)
}

func (a *AnthropicProvider) CompleteText(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	return a.generate(ctx, systemPrompt, userPrompt, 0.3)
}

func (a *AnthropicProvider) generate(ctx context.Context, systemPrompt, userPrompt string, temp float64) (string, error) {
	base := strings.TrimRight(a.BaseURL, "/")
	if base == "" {
		base = "https://api.anthropic.com/v1"
	}
	endpoint := base + "/messages"

	payload := map[string]any{
		"model":       a.Model,
		"max_tokens":  512,
		"temperature": temp,
		"system":      systemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": userPrompt},
		},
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
	httpReq.Header.Set("x-api-key", a.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("anthropic request: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("anthropic status %d: %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode anthropic response: %w", err)
	}
	for _, block := range parsed.Content {
		if block.Text != "" {
			return block.Text, nil
		}
	}
	return "", fmt.Errorf("anthropic returned empty content")
}
