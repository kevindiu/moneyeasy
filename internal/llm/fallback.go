package llm

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
)

type fallbackProvider struct {
	primary  Provider
	fallback Provider

	mu       sync.RWMutex
	lastUsed string
}

// NewFallbackProvider wraps a primary and fallback LLM provider so transient or permanent
// errors from primary automatically fall back to fallback (unless ctx is canceled).
func NewFallbackProvider(primary, fallback Provider) Provider {
	if fallback == nil {
		return primary
	}
	if primary == nil {
		return fallback
	}
	return &fallbackProvider{
		primary:  primary,
		fallback: fallback,
		lastUsed: primary.Name(),
	}
}

func (f *fallbackProvider) Name() string {
	f.mu.RLock()
	used := f.lastUsed
	f.mu.RUnlock()
	if used != "" {
		return used
	}
	return f.primary.Name()
}

func (f *fallbackProvider) setLastUsed(name string) {
	f.mu.Lock()
	f.lastUsed = name
	f.mu.Unlock()
}

func (f *fallbackProvider) ExtractExpense(ctx context.Context, req ExtractRequest) (*ExtractResult, error) {
	res, primaryErr := f.primary.ExtractExpense(ctx, req)
	if primaryErr == nil {
		f.setLastUsed(f.primary.Name())
		return res, nil
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, primaryErr
	}
	log.Printf("llm: primary %s ExtractExpense failed (%v), falling back to %s", f.primary.Name(), primaryErr, f.fallback.Name())
	res, fallbackErr := f.fallback.ExtractExpense(ctx, req)
	if fallbackErr == nil {
		f.setLastUsed(f.fallback.Name())
		return res, nil
	}
	return nil, fmt.Errorf("primary (%s): %v; fallback (%s): %w", f.primary.Name(), primaryErr, f.fallback.Name(), fallbackErr)
}

func (f *fallbackProvider) CompleteText(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	res, primaryErr := f.primary.CompleteText(ctx, systemPrompt, userPrompt)
	if primaryErr == nil {
		f.setLastUsed(f.primary.Name())
		return res, nil
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return "", primaryErr
	}
	log.Printf("llm: primary %s CompleteText failed (%v), falling back to %s", f.primary.Name(), primaryErr, f.fallback.Name())
	res, fallbackErr := f.fallback.CompleteText(ctx, systemPrompt, userPrompt)
	if fallbackErr == nil {
		f.setLastUsed(f.fallback.Name())
		return res, nil
	}
	return "", fmt.Errorf("primary (%s): %v; fallback (%s): %w", f.primary.Name(), primaryErr, f.fallback.Name(), fallbackErr)
}
