package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type OpenAIProvider struct {
	APIKey       string
	Model        string
	BaseURL      string
	ProviderName string
	HTTPClient   *http.Client
}

func (o *OpenAIProvider) httpClient() *http.Client {
	if o.HTTPClient != nil {
		return o.HTTPClient
	}
	return &http.Client{Timeout: 45 * time.Second}
}

func (o *OpenAIProvider) ListModels(ctx context.Context) ([]string, error) {
	endpoint := strings.TrimRight(o.BaseURL, "/") + "/models"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if o.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+o.APIKey)
	}

	resp, err := o.httpClient().Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("openai list models: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("openai list models status %d: %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode openai models: %w", err)
	}

	isOfficialOpenAI := o.ProviderName == "" || o.ProviderName == "openai"
	skipTokens := []string{"dall-e", "whisper", "tts-", "embedding", "moderation", "babbage", "davinci", "sora", "realtime", "transcribe", "image"}

	seen := make(map[string]struct{}, len(parsed.Data))
	out := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		if isOfficialOpenAI {
			lower := strings.ToLower(id)
			skip := false
			for _, tok := range skipTokens {
				if strings.Contains(lower, tok) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
		}
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, nil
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
	if strings.TrimSpace(o.Model) == "" {
		return "", fmt.Errorf("openai model is required: please fetch and select a model in Settings")
	}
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

	resp, err := o.httpClient().Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("openai request: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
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
