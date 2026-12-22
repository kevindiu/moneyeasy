package ingest

import (
	"context"
	"testing"

	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
)

func TestQuickParseFallbackAndRecord(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// Pipeline without LLM API key configured -> uses deterministic fallback parser
	p := NewPipeline(store, nil)

	res, err := p.ParseNaturalText(ctx, "頭先拉麵 650 Credit Card")
	if err != nil {
		t.Fatalf("ParseNaturalText error: %v", err)
	}
	if res.UsedLLM {
		t.Fatalf("expected UsedLLM=false when no API key is configured")
	}
	if res.Amount != 650 || res.Currency != "USD" || res.PaymentMethod != "Credit Card" {
		t.Fatalf("unexpected fallback parse result: %+v", res)
	}
	if res.Merchant != "拉麵" || res.CategoryID != "cat_food" {
		t.Fatalf("expected merchant=拉麵 cat_food, got merchant=%q cat=%s", res.Merchant, res.CategoryID)
	}

	// Record directly (e.g. from Telegram chat)
	tx, err := p.RecordNaturalText(ctx, "便利店 850円 現金", "telegram")
	if err != nil {
		t.Fatalf("RecordNaturalText error: %v", err)
	}
	if tx.Amount != 850 || tx.Source != "telegram" || tx.CategoryID != "cat_konbini" || tx.PaymentMethod != "Cash" {
		t.Fatalf("unexpected recorded tx: %+v", tx)
	}
}

func TestQuickParseWithLLMAndRules(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	if err := store.CreateRule(ctx, &domain.Rule{
		Name:      "Convenience Store Rule",
		Scope:     "all",
		RuleType:  "categorize",
		Pattern:   "ローソン|Lawson",
		MatchType: "regex",
		Action:    domain.RuleAction{CategoryID: "cat_konbini"},
		Priority:  20,
		Enabled:   true,
	}); err != nil {
		t.Fatalf("create categorize rule: %v", err)
	}

	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: &llm.ExtractResult{
			IsExpense:          true,
			Confidence:         0.95,
			Amount:             480,
			Currency:           "JPY",
			Merchant:           "ローソン新宿",
			PaymentMethod:      "Suica / IC",
			CategorySuggestion: "飲食",
		}}, nil
	})

	res, err := p.ParseNaturalText(ctx, "lawson coffee 480 suica")
	if err != nil {
		t.Fatalf("ParseNaturalText LLM error: %v", err)
	}
	if !res.UsedLLM || res.Amount != 480 {
		t.Fatalf("expected LLM parse result, got %+v", res)
	}
	// Categorize rule for ローソン should override LLM's "飲食" suggestion to cat_konbini
	if res.CategoryID != "cat_konbini" {
		t.Fatalf("expected cat_konbini from categorize rule, got %s", res.CategoryID)
	}
}

func TestQuickParseGeneralTxTypesAndPaymentMethods(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	err := store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency: "HKD",
		Timezone:        "Asia/Hong_Kong",
		PaymentMethods:  []string{"Octopus", "FPS", "LINE Pay"},
	})
	if err != nil {
		t.Fatalf("SaveSetting general error: %v", err)
	}

	p := NewPipeline(store, nil)

	// Custom configured payment method + refund keyword
	refundRes, err := p.ParseNaturalText(ctx, "Amazon 退款 120 HKD Octopus")
	if err != nil {
		t.Fatalf("ParseNaturalText refund error: %v", err)
	}
	if refundRes.TxType != domain.TxTypeRefund || refundRes.Currency != "HKD" || refundRes.PaymentMethod != "Octopus" || refundRes.Amount != 120 {
		t.Fatalf("unexpected refund quick-parse result: %+v", refundRes)
	}

	// Income keyword + default currency inherited
	incRes, err := p.ParseNaturalText(ctx, "出糧 25000 FPS")
	if err != nil {
		t.Fatalf("ParseNaturalText income error: %v", err)
	}
	if incRes.TxType != domain.TxTypeIncome || incRes.Currency != "HKD" || incRes.PaymentMethod != "FPS" || incRes.Amount != 25000 {
		t.Fatalf("unexpected income quick-parse result: %+v", incRes)
	}
}

func TestQuickParseAppliesFullRuleActions(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	if err := store.CreateRule(ctx, &domain.Rule{
		Name:      "Cashback Rule",
		Scope:     "all",
		RuleType:  "categorize",
		Pattern:   "AMZN",
		MatchType: "contains",
		Priority:  10,
		Enabled:   true,
		Action: domain.RuleAction{
			CategoryID: "cat_shopping",
			Merchant:   "Amazon",
			TxType:     "refund",
			Tags:       []string{"cashback", "online"},
		},
	}); err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	p := NewPipeline(store, nil)
	tx, err := p.RecordNaturalText(ctx, "AMZN 35.50 USD", "manual")
	if err != nil {
		t.Fatalf("RecordNaturalText error: %v", err)
	}
	if tx.Merchant != "Amazon" || tx.TxType != domain.TxTypeRefund || tx.CategoryID != "cat_shopping" {
		t.Fatalf("expected rule merchant/tx_type/category applied, got %+v", tx)
	}
	if len(tx.Tags) != 2 || tx.Tags[0] != "cashback" || tx.Tags[1] != "online" {
		t.Fatalf("expected rule tags applied, got %+v", tx.Tags)
	}
}
