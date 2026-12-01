package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type OpenAIProvider struct {
	APIKey       string
	Model        string
	BaseURL      string
	ProviderName string
}

func (o *OpenAIProvider) Name() string {
	p := o.ProviderName
	if p == "" {
		p = "openai"
	}
	return p + ":" + o.Model
}

func (o *OpenAIProvider) ExtractExpense(ctx context.Context, req ExtractRequest) (*ExtractResult, error) {
	raw, err := o.generate(ctx, BuildSystemPrompt(req), BuildUserPrompt(req), true)
	if err != nil {
		return nil, err
	}
	return ParseJSONResult(raw)
}

func (o *OpenAIProvider) CompleteText(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	return o.generate(ctx, systemPrompt, userPrompt, false)
}

func (o *OpenAIProvider) generate(ctx context.Context, systemPrompt, userPrompt string, jsonMode bool) (string, error) {
	endpoint := o.BaseURL + "/chat/completions"

	payload := map[string]any{
		"model":       o.Model,
		"temperature": 0.2,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
	}
	if jsonMode {
		payload["temperature"] = 0.1
		payload["response_format"] = map[string]string{"type": "json_object"}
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
	if o.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+o.APIKey)
	}

	client := &http.Client{Timeout: 45 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("openai request: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("openai status %d: %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode openai response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("openai returned empty choices")
	}
	return parsed.Choices[0].Message.Content, nil
}
