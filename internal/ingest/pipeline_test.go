package ingest

import (
	"context"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
)

type mockLLM struct {
	res   *llm.ExtractResult
	err   error
	calls int
}

func (m *mockLLM) Name() string { return "mock:test" }

func (m *mockLLM) ExtractExpense(_ context.Context, _ llm.ExtractRequest) (*llm.ExtractResult, error) {
	m.calls++
	if m.err != nil {
		return nil, m.err
	}
	return m.res, nil
}

func (m *mockLLM) CompleteText(_ context.Context, _, _ string) (string, error) {
	return "mock summary", nil
}

func newTestStore(t *testing.T) *db.Store {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestKeywordBlacklistSkipsBeforeLLM(t *testing.T) {
	store := newTestStore(t)
	mock := &mockLLM{res: &llm.ExtractResult{IsExpense: true, Amount: 500}}
	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return mock, nil
	})

	res, err := p.ProcessPush(context.Background(), PushInput{
		App:   "PayPay",
		Title: "お得情報",
		Body:  "今すぐ使えるクーポンをプレゼント！",
	})
	if err != nil {
		t.Fatalf("ProcessPush error: %v", err)
	}
	if res.Event.Status != domain.EventStatusSkipped {
		t.Fatalf("expected skipped, got %s", res.Event.Status)
	}
	if mock.calls != 0 {
		t.Fatalf("expected LLM not called, called %d times", mock.calls)
	}
}

func TestAppWhitelistAndBlacklist(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// Add an app whitelist for PayPay only
	if err := store.CreateRule(ctx, &domain.Rule{
		Name:      "Only PayPay",
		Scope:     "push",
		RuleType:  "app_whitelist",
		Pattern:   "PayPay",
		MatchType: "exact",
		Priority:  5,
		Enabled:   true,
	}); err != nil {
		t.Fatalf("create rule: %v", err)
	}

	mock := &mockLLM{res: &llm.ExtractResult{IsExpense: true, Confidence: 0.95, Amount: 1200, Merchant: "Test"}}
	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) { return mock, nil })

	// Non-whitelisted app should be skipped before LLM
	res1, err := p.ProcessPush(ctx, PushInput{App: "Instagram", Body: "Someone liked your photo"})
	if err != nil {
		t.Fatalf("ProcessPush Instagram error: %v", err)
	}
	if res1.Event.Status != domain.EventStatusSkipped || mock.calls != 0 {
		t.Fatalf("expected Instagram skipped without LLM, status=%s calls=%d", res1.Event.Status, mock.calls)
	}

	// Whitelisted app proceeds
	res2, err := p.ProcessPush(ctx, PushInput{App: "PayPay", Body: "セブン-イレブンで1200円のお支払い"})
	if err != nil {
		t.Fatalf("ProcessPush PayPay error: %v", err)
	}
	if res2.Event.Status != domain.EventStatusRecorded || res2.Transaction == nil {
		t.Fatalf("expected recorded, got status=%s", res2.Event.Status)
	}
	// Default categorize rule should assign cat_konbini
	if res2.Transaction.CategoryID != "cat_konbini" {
		t.Fatalf("expected cat_konbini from rule, got %s", res2.Transaction.CategoryID)
	}
}

func TestLLMNonExpenseAndLowConfidence(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// 1. Non-expense -> skipped
	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: &llm.ExtractResult{
			IsExpense: false,
			Confidence: 0.9,
			Reason:    "OTP verification code",
		}}, nil
	})
	res1, err := p.ProcessPush(ctx, PushInput{App: "Bank", Body: "Your OTP is 123456"})
	if err != nil {
		t.Fatalf("ProcessPush OTP error: %v", err)
	}
	if res1.Event.Status != domain.EventStatusSkipped {
		t.Fatalf("expected skipped, got %s", res1.Event.Status)
	}

	// 2. Low confidence -> needs_review
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: &llm.ExtractResult{
			IsExpense:  true,
			Confidence: 0.45,
			Amount:     980,
			Merchant:   "Unknown Shop",
			Reason:     "Unclear receipt format",
		}}, nil
	})
	res2, err := p.ProcessPush(ctx, PushInput{App: "PayPay", Body: "980 something"})
	if err != nil {
		t.Fatalf("ProcessPush low conf error: %v", err)
	}
	if res2.Event.Status != domain.EventStatusNeedsReview {
		t.Fatalf("expected needs_review, got %s", res2.Event.Status)
	}

	// 3. Rescue via ForceRecordEvent
	rescued, err := p.ForceRecordEvent(ctx, res2.Event.ID, ForceRecordInput{
		Amount:        980,
		Currency:      "JPY",
		Merchant:      "Local Ramen",
		CategoryID:    "cat_food",
		PaymentMethod: "PayPay",
	})
	if err != nil {
		t.Fatalf("ForceRecordEvent error: %v", err)
	}
	if rescued.Event.Status != domain.EventStatusRecorded || rescued.Transaction == nil || rescued.Transaction.Merchant != "Local Ramen" {
		t.Fatalf("expected rescued transaction, got %+v", rescued)
	}
}

func TestHardAndFuzzyDuplicateDetection(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: &llm.ExtractResult{
			IsExpense:          true,
			Confidence:         0.95,
			Amount:             650,
			Currency:           "JPY",
			Merchant:           "Lawson",
			OccurredAt:         now,
			PaymentMethod:      "PayPay",
			CategorySuggestion: "便利店",
		}}, nil
	})

	// First push -> recorded
	r1, err := p.ProcessPush(ctx, PushInput{App: "PayPay", Body: "ローソンで650円お支払い"})
	if err != nil {
		t.Fatalf("first push error: %v", err)
	}
	if r1.Event.Status != domain.EventStatusRecorded {
		t.Fatalf("expected first recorded, got %s", r1.Event.Status)
	}

	// Identical payload -> hard duplicate
	r2, err := p.ProcessPush(ctx, PushInput{App: "PayPay", Body: "ローソンで650円お支払い"})
	if err != nil {
		t.Fatalf("second push error: %v", err)
	}
	if r2.Event.Status != domain.EventStatusDuplicate {
		t.Fatalf("expected hard duplicate, got %s", r2.Event.Status)
	}

	// Different wording, same amount + currency within 15 min -> fuzzy duplicate
	r3, err := p.ProcessPush(ctx, PushInput{App: "Apple Pay", Body: "Charged ¥650 at LAWSON"})
	if err != nil {
		t.Fatalf("third push error: %v", err)
	}
	if r3.Event.Status != domain.EventStatusDuplicate {
		t.Fatalf("expected fuzzy duplicate, got %s", r3.Event.Status)
	}
}
