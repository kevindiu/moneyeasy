package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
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

	// Add an app whitelist for PayPay only, and a custom categorize rule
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
	if err := store.CreateRule(ctx, &domain.Rule{
		Name:      "Convenience Store Rule",
		Scope:     "all",
		RuleType:  "categorize",
		Pattern:   "セブン-イレブン|7-Eleven",
		MatchType: "regex",
		Action:    domain.RuleAction{CategoryID: "cat_konbini"},
		Priority:  20,
		Enabled:   true,
	}); err != nil {
		t.Fatalf("create categorize rule: %v", err)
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

func TestDedupRespectsTxTypeAndMerchant(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	nextRes := &llm.ExtractResult{
		IsExpense:          true,
		TxType:             domain.TxTypeExpense,
		Confidence:         0.95,
		Amount:             12.50,
		Currency:           "USD",
		Merchant:           "Coffee Shop",
		OccurredAt:         now,
		PaymentMethod:      "Credit Card",
		CategorySuggestion: "飲食",
	}
	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: nextRes}, nil
	})

	// 1. Initial expense recorded
	r1, err := p.ProcessPush(ctx, PushInput{App: "BankApp", Body: "Spent 12.50 at Coffee Shop"})
	if err != nil || r1.Event.Status != domain.EventStatusRecorded {
		t.Fatalf("expected expense recorded, got err=%v status=%v", err, r1)
	}

	// 2. Same amount + merchant but tx_type=refund -> MUST NOT be dropped as duplicate
	nextRes.TxType = domain.TxTypeRefund
	r2, err := p.ProcessPush(ctx, PushInput{App: "BankApp", Body: "Refunded 12.50 from Coffee Shop"})
	if err != nil || r2.Event.Status != domain.EventStatusRecorded || r2.Transaction.TxType != domain.TxTypeRefund {
		t.Fatalf("expected refund recorded separately, got err=%v status=%s tx=%+v", err, r2.Event.Status, r2.Transaction)
	}

	// 3. Same amount + tx_type=expense but DIFFERENT merchant -> MUST NOT be dropped when EnableFuzzyMerchant=true
	nextRes.TxType = domain.TxTypeExpense
	nextRes.Merchant = "City Subway"
	r3, err := p.ProcessPush(ctx, PushInput{App: "BankApp", Body: "Spent 12.50 at City Subway"})
	if err != nil || r3.Event.Status != domain.EventStatusRecorded {
		t.Fatalf("expected different merchant recorded separately, got err=%v status=%s", err, r3.Event.Status)
	}
}

func TestBillingCycleDashboardAndBudgetConfig(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	if err := store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency:      "USD",
		Timezone:             "UTC",
		PaymentMethods:       []string{"Credit Card"},
		BillingCycleStartDay: 25,
		MonthlyBudget:        500,
		BudgetAlertThreshold: 80,
		CommonTags:           []string{"travel", "fixed"},
	}); err != nil {
		t.Fatalf("SaveSetting general: %v", err)
	}

	// Transaction on Dec 26 should belong to 2026-12 cycle (2026-12-25 ~ 2027-01-24)
	if err := store.CreateTransaction(ctx, &domain.Transaction{
		TxType:     domain.TxTypeExpense,
		Amount:     120,
		Currency:   "USD",
		Merchant:   "Coffee Shop",
		CategoryID: "cat_food",
		OccurredAt: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC),
		Source:     "manual",
	}); err != nil {
		t.Fatalf("CreateTransaction: %v", err)
	}

	summary, err := store.GetDashboardForPeriod(ctx, "month", "2026-12")
	if err != nil {
		t.Fatalf("GetDashboardForPeriod: %v", err)
	}
	if summary.PeriodStart != "2026-12-25" || summary.PeriodEnd != "2027-01-24" {
		t.Fatalf("expected billing cycle 2026-12-25..2027-01-24, got %s..%s", summary.PeriodStart, summary.PeriodEnd)
	}
	if summary.MonthlyBudget != 500 || summary.BillingCycleStartDay != 25 || summary.TotalAmount != 120 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestRecurringMonthlyDoesNotSkipFebruary(t *testing.T) {
	jan31 := time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)
	next := computeNextRunDate(domain.RecurringRule{Frequency: "monthly", DayOfMonth: 28}, jan31)
	if next != "2026-02-28" {
		t.Fatalf("expected 2026-02-28 from Jan 31, got %s", next)
	}
}

func TestRuleActionMerchantRenameTagsAndTxType(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	if err := store.CreateRule(ctx, &domain.Rule{
		Name:      "Normalize Merchant",
		Scope:     "all",
		RuleType:  "categorize",
		Pattern:   "SQ \\*CAFE",
		MatchType: "regex",
		Action: domain.RuleAction{
			CategoryID: "cat_food",
			Merchant:   "Corner Cafe",
			Tags:       []string{"coffee", "daily"},
			TxType:     domain.TxTypeRefund,
		},
		Priority: 10,
		Enabled:  true,
	}); err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: &llm.ExtractResult{
			IsExpense:  true,
			TxType:     domain.TxTypeExpense,
			Confidence: 0.95,
			Amount:     5.50,
			Currency:   "USD",
			Merchant:   "SQ *CAFE #0123",
			OccurredAt: time.Now().UTC().Format(time.RFC3339),
		}}, nil
	})

	res, err := p.ProcessPush(ctx, PushInput{App: "BankApp", Body: "SQ *CAFE #0123 5.50 USD"})
	if err != nil || res.Transaction == nil {
		t.Fatalf("ProcessPush error: %v", err)
	}
	if res.Transaction.Merchant != "Corner Cafe" || res.Transaction.TxType != domain.TxTypeRefund || len(res.Transaction.Tags) != 2 {
		t.Fatalf("expected normalized merchant/tags/tx_type, got %+v", res.Transaction)
	}
}

func TestBranchExtractionAndSearch(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// Verify ParseJSONResult extracts merchant and branch cleanly
	parsed, err := llm.ParseJSONResult(`{"is_expense":true,"tx_type":"expense","confidence":0.95,"amount":32,"currency":"HKD","merchant":"7-Eleven","branch":"旺角店","payment_method":"Octopus","category_suggestion":"便利店","reason":"store purchase"}`)
	if err != nil {
		t.Fatalf("ParseJSONResult error: %v", err)
	}
	if parsed.Merchant != "7-Eleven" || parsed.Branch != "旺角店" {
		t.Fatalf("unexpected parsed merchant/branch: %+v", parsed)
	}

	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: parsed}, nil
	})

	r1, err := p.ProcessPush(ctx, PushInput{App: "Octopus", Body: "7-Eleven 旺角店 HKD 32"})
	if err != nil || r1.Transaction == nil {
		t.Fatalf("ProcessPush r1 error: %v", err)
	}
	if r1.Transaction.Merchant != "7-Eleven" || r1.Transaction.Branch != "旺角店" {
		t.Fatalf("expected merchant=7-Eleven branch=旺角店, got %+v", r1.Transaction)
	}

	// Second branch of the same store should group under the same Merchant
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: &llm.ExtractResult{
			IsExpense:          true,
			TxType:             domain.TxTypeExpense,
			Confidence:         0.95,
			Amount:             48,
			Currency:           "HKD",
			Merchant:           "7-Eleven",
			Branch:             "中環店",
			PaymentMethod:      "Octopus",
			CategorySuggestion: "便利店",
		}}, nil
	})
	r2, err := p.ProcessPush(ctx, PushInput{App: "Octopus", Body: "7-Eleven 中環店 HKD 48"})
	if err != nil || r2.Transaction == nil {
		t.Fatalf("ProcessPush r2 error: %v", err)
	}

	// Searching by normalized merchant finds both branches
	byMerchant, err := store.ListTransactions(ctx, db.TransactionFilter{Query: "7-Eleven"})
	if err != nil || len(byMerchant) != 2 {
		t.Fatalf("expected 2 transactions for 7-Eleven, got %d (err=%v)", len(byMerchant), err)
	}
	// Searching by branch name finds the specific branch transaction
	byBranch, err := store.ListTransactions(ctx, db.TransactionFilter{Query: "旺角店"})
	if err != nil || len(byBranch) != 1 || byBranch[0].Branch != "旺角店" {
		t.Fatalf("expected 1 transaction for 旺角店, got %+v (err=%v)", byBranch, err)
	}
}

type ingestRTFunc func(*http.Request) (*http.Response, error)

func (f ingestRTFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestZeroDigitNotificationSkipsLLM(t *testing.T) {
	store := newTestStore(t)
	mock := &mockLLM{res: &llm.ExtractResult{IsExpense: true, Amount: 100}}
	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) { return mock, nil })

	res, err := p.ProcessPush(context.Background(), PushInput{
		App:   "BankApp",
		Title: "Hello",
		Body:  "Welcome back to your account",
	})
	if err != nil {
		t.Fatalf("ProcessPush error: %v", err)
	}
	if res.Event.Status != domain.EventStatusSkipped {
		t.Fatalf("expected skipped for zero-digit push, got %s", res.Event.Status)
	}
	if mock.calls != 0 {
		t.Fatalf("expected LLM not called for zero-digit push, called %d times", mock.calls)
	}
}

func TestRecordNaturalTextTriggersBudgetAlert(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	alertCh := make(chan notify.NotificationEvent, 1)
	dispatcher := notify.NewDispatcher(store)
	dispatcher.SetHTTPClient(&http.Client{
		Transport: ingestRTFunc(func(r *http.Request) (*http.Response, error) {
			var ev notify.NotificationEvent
			_ = json.NewDecoder(r.Body).Decode(&ev)
			if ev.Type == notify.EventBudgetAlert {
				select {
				case alertCh <- ev:
				default:
				}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("ok")),
				Header:     make(http.Header),
			}, nil
		}),
	})

	if err := store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency:      "USD",
		Timezone:             "UTC",
		MonthlyBudget:        100,
		BudgetAlertThreshold: 80,
	}); err != nil {
		t.Fatalf("SaveSetting general: %v", err)
	}
	if err := store.CreateChannel(ctx, &domain.NotificationChannel{
		Name:    "Budget Hook",
		Type:    "webhook",
		Enabled: true,
		Events:  []string{notify.EventBudgetAlert},
		Config:  domain.ChannelConfig{URL: "https://hook.test/budget-nl"},
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}

	p := NewPipeline(store, dispatcher)
	tx, err := p.RecordNaturalText(ctx, "Lunch 95 USD", "manual")
	if err != nil || tx == nil {
		t.Fatalf("RecordNaturalText failed: tx=%+v err=%v", tx, err)
	}

	select {
	case ev := <-alertCh:
		if ev.Type != notify.EventBudgetAlert || !strings.Contains(ev.Title, "95%") {
			t.Fatalf("unexpected budget alert event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for budget_alert notification after RecordNaturalText")
	}
}

type namedMockLLM struct {
	name string
	res  *llm.ExtractResult
	err  error
}

func (m *namedMockLLM) Name() string { return m.name }
func (m *namedMockLLM) ExtractExpense(_ context.Context, _ llm.ExtractRequest) (*llm.ExtractResult, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.res, nil
}
func (m *namedMockLLM) CompleteText(_ context.Context, _, _ string) (string, error) {
	return "", m.err
}

func TestPerCategoryBudgetAlertAndFallbackProviderNameAndHistoricalDefault(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	alertCh := make(chan notify.NotificationEvent, 2)
	dispatcher := notify.NewDispatcher(store)
	dispatcher.SetHTTPClient(&http.Client{
		Transport: ingestRTFunc(func(req *http.Request) (*http.Response, error) {
			var ev notify.NotificationEvent
			_ = json.NewDecoder(req.Body).Decode(&ev)
			if ev.Type == notify.EventBudgetAlert {
				alertCh <- ev
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})

	// Global budget = 0, but cat_food has budget = 100
	_ = store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency:      "USD",
		Timezone:             "UTC",
		MonthlyBudget:        0,
		BudgetAlertThreshold: 80,
	})
	cats, _ := store.ListCategories(ctx)
	for i := range cats {
		if cats[i].ID == "cat_food" {
			cats[i].BudgetMonthly = 100
			_ = store.UpdateCategory(ctx, &cats[i])
		}
	}
	_ = store.CreateChannel(ctx, &domain.NotificationChannel{
		Name:    "Cat Budget Hook",
		Type:    "webhook",
		Enabled: true,
		Events:  []string{notify.EventBudgetAlert},
		Config:  domain.ChannelConfig{URL: "https://hook.test/cat-budget"},
	})
	// Seed historical merchant default for "Ramen Shop" -> cat_food
	_ = store.CreateTransaction(ctx, &domain.Transaction{
		TxType:     domain.TxTypeExpense,
		Amount:     50,
		Currency:   "USD",
		Merchant:   "Ramen Shop",
		CategoryID: "cat_food",
		OccurredAt: time.Now().UTC(),
		Source:     "manual",
	})

	// Simulate fallback provider switching name from "gemini:m" to "openai:backup" during ExtractExpense
	p := NewPipeline(store, dispatcher)
	primary := &namedMockLLM{name: "gemini:m", err: errors.New("429")}
	backup := &namedMockLLM{
		name: "openai:backup",
		res: &llm.ExtractResult{
			IsExpense:          true,
			TxType:             "expense",
			Confidence:         0.95,
			Amount:             35,
			Currency:           "USD",
			Merchant:           "Ramen Shop",
			Branch:             "Shibuya",
			CategorySuggestion: "其他", // should fall back to historical cat_food!
		},
	}
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return llm.NewFallbackProvider(primary, backup), nil
	})

	res, err := p.ProcessPush(ctx, PushInput{App: "BankApp", Body: "Ramen Shop Shibuya 35 USD"})
	if err != nil {
		t.Fatalf("ProcessPush error: %v", err)
	}
	if res.Event.LLMProvider != "openai:backup" {
		t.Fatalf("expected RawEvent.LLMProvider=openai:backup after fallback, got %q", res.Event.LLMProvider)
	}
	if res.Transaction == nil || res.Transaction.CategoryID != "cat_food" {
		t.Fatalf("expected historical merchant default cat_food, got %+v", res.Transaction)
	}

	select {
	case ev := <-alertCh:
		if !strings.Contains(ev.Title, "分類預算") || !strings.Contains(ev.Title, "85%") {
			t.Fatalf("unexpected category budget alert title: %q", ev.Title)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for per-category budget alert")
	}
}

func TestPipelineAppliesRuleBeforeDedup(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// Existing manual refund for normalized merchant "Amazon"
	if err := store.CreateTransaction(ctx, &domain.Transaction{
		TxType:     domain.TxTypeRefund,
		Amount:     200,
		Currency:   "USD",
		Merchant:   "Amazon",
		CategoryID: "cat_shopping",
		OccurredAt: now,
		Source:     "manual",
	}); err != nil {
		t.Fatalf("CreateTransaction: %v", err)
	}
	// Rule renames "AMZN MKT" -> "Amazon" and overrides tx_type -> refund
	if err := store.CreateRule(ctx, &domain.Rule{
		Name:      "Amazon Refund",
		Scope:     "all",
		RuleType:  "categorize",
		Pattern:   "AMZN MKT",
		MatchType: "contains",
		Priority:  10,
		Enabled:   true,
		Action:    domain.RuleAction{Merchant: "Amazon", TxType: "refund", CategoryID: "cat_shopping"},
	}); err != nil {
		t.Fatalf("CreateRule: %v", err)
	}
	_ = store.SaveSetting(ctx, "dedup", domain.DedupSettings{PushEmailWindowMinutes: 60, EnableFuzzyMerchant: true})

	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &namedMockLLM{
			name: "mock",
			res: &llm.ExtractResult{
				IsExpense:  true,
				TxType:     "expense",
				Confidence: 0.9,
				Amount:     200,
				Currency:   "USD",
				Merchant:   "AMZN MKT",
				OccurredAt: now.Format(time.RFC3339),
			},
		}, nil
	})

	res, err := p.ProcessPush(ctx, PushInput{App: "Bank", Body: "AMZN MKT 200 USD"})
	if err != nil {
		t.Fatalf("ProcessPush error: %v", err)
	}
	if res.Event.Status != domain.EventStatusReconciled {
		t.Fatalf("expected reconciled after rule rename/tx_type override, got status=%s reason=%s", res.Event.Status, res.Event.SkipReason)
	}
}

func TestRecurringMonthEndClampAndBudgetCallback(t *testing.T) {
	jan31 := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	r := domain.RecurringRule{Frequency: "monthly", DayOfMonth: 31}
	nextFeb := computeNextRunDate(r, jan31)
	if nextFeb != "2026-02-28" {
		t.Fatalf("expected Jan 31 -> 2026-02-28, got %s", nextFeb)
	}
	feb28 := time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC)
	nextMar := computeNextRunDate(r, feb28)
	if nextMar != "2026-03-31" {
		t.Fatalf("expected Feb 28 (day_of_month=31) -> 2026-03-31, got %s", nextMar)
	}
	mar31 := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	nextApr := computeNextRunDate(r, mar31)
	if nextApr != "2026-04-30" {
		t.Fatalf("expected Mar 31 (day_of_month=31) -> 2026-04-30, got %s", nextApr)
	}

	store := newTestStore(t)
	ctx := context.Background()
	today := time.Now().UTC().Format("2006-01-02")
	_ = store.CreateRecurringRule(ctx, &domain.RecurringRule{
		Name:        "Rent",
		TxType:      domain.TxTypeExpense,
		Amount:      1000,
		Currency:    "USD",
		Merchant:    "Landlord",
		CategoryID:  "cat_utilities",
		Frequency:   "monthly",
		DayOfMonth:  31,
		NextRunDate: today,
		Enabled:     true,
	})
	var hookTx *domain.Transaction
	sched := NewRecurringScheduler(store, nil)
	sched.SetOnTransactionCreated(func(_ context.Context, tx *domain.Transaction) {
		hookTx = tx
	})
	n, err := sched.ProcessDue(ctx, time.Now().UTC())
	if err != nil || n != 1 || hookTx == nil || hookTx.Merchant != "Landlord" {
		t.Fatalf("expected recurring tx created and hook invoked, n=%d err=%v hookTx=%+v", n, err, hookTx)
	}
}
