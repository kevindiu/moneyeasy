package llm

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestGeminiListModels(t *testing.T) {
	p := &GeminiProvider{
		APIKey: "test-gemini-key",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("x-goog-api-key") != "test-gemini-key" {
					t.Fatalf("expected x-goog-api-key header, got %q", r.Header.Get("x-goog-api-key"))
				}
				return mockHTTPResponse(http.StatusOK, `{
					"models": [
						{"name": "models/gemini-2.5-flash", "supportedGenerationMethods": ["generateContent"]},
						{"name": "models/text-embedding-004", "supportedGenerationMethods": ["embedContent"]},
						{"name": "models/gemini-2.5-pro", "supportedGenerationMethods": ["generateContent", "countTokens"]}
					]
				}`), nil
			}),
		},
	}

	models, err := p.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels error: %v", err)
	}
	want := []string{"gemini-2.5-flash", "gemini-2.5-pro"}
	if !slices.Equal(models, want) {
		t.Fatalf("got %v, want %v", models, want)
	}
}

func TestOpenAIAndCompatibleListModels(t *testing.T) {
	body := `{"data":[{"id":"gpt-4.1-mini"},{"id":"text-embedding-3-small"},{"id":"dall-e-3"},{"id":"gpt-4o"}]}`
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "Bearer sk-test" {
				t.Fatalf("expected Bearer auth header, got %q", r.Header.Get("Authorization"))
			}
			return mockHTTPResponse(http.StatusOK, body), nil
		}),
	}

	// Official OpenAI filters out embedding/image models
	o := &OpenAIProvider{APIKey: "sk-test", BaseURL: "https://api.openai.com/v1", ProviderName: "openai", HTTPClient: client}
	models, err := o.ListModels(context.Background())
	if err != nil {
		t.Fatalf("OpenAI ListModels error: %v", err)
	}
	if !slices.Equal(models, []string{"gpt-4.1-mini", "gpt-4o"}) {
		t.Fatalf("unexpected openai models: %v", models)
	}

	// OpenAI-Compatible returns all models unmodified
	compat := &OpenAIProvider{APIKey: "sk-test", BaseURL: "http://ollama:11434/v1", ProviderName: "openai_compatible", HTTPClient: client}
	allModels, err := compat.ListModels(context.Background())
	if err != nil {
		t.Fatalf("OpenAI-Compatible ListModels error: %v", err)
	}
	if len(allModels) != 4 {
		t.Fatalf("expected all 4 models for openai_compatible, got %v", allModels)
	}
}

func TestAnthropicListModels(t *testing.T) {
	a := &AnthropicProvider{
		APIKey: "sk-ant-test",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("x-api-key") != "sk-ant-test" || r.Header.Get("anthropic-version") == "" {
					t.Fatalf("missing anthropic headers: %+v", r.Header)
				}
				return mockHTTPResponse(http.StatusOK, `{"data":[{"id":"claude-sonnet-4-20250514"},{"id":"claude-3-5-haiku-latest"}]}`), nil
			}),
		},
	}

	models, err := a.ListModels(context.Background())
	if err != nil {
		t.Fatalf("Anthropic ListModels error: %v", err)
	}
	want := []string{"claude-3-5-haiku-latest", "claude-sonnet-4-20250514"}
	if !slices.Equal(models, want) {
		t.Fatalf("got %v, want %v", models, want)
	}
}
