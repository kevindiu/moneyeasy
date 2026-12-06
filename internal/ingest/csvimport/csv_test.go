package csvimport

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

func toShiftJIS(t *testing.T, utf8Str string) []byte {
	t.Helper()
	r := transform.NewReader(bytes.NewBufferString(utf8Str), japanese.ShiftJIS.NewEncoder())
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("encode shift-jis: %v", err)
	}
	return b
}

func newCSVTestStore(t *testing.T) *db.Store {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestShiftJISPayPayCSVPreviewAndCommit(t *testing.T) {
	store := newCSVTestStore(t)
	ctx := context.Background()

	// Seed an existing Push transaction matching row 1 (850 JPY at 7-Eleven on 2026-12-01)
	loc, _ := time.LoadLocation("Asia/Tokyo")
	existingTx := &domain.Transaction{
		Amount:        850,
		Currency:      "JPY",
		Merchant:      "セブン-イレブン",
		CategoryID:    "cat_konbini",
		PaymentMethod: "PayPay",
		OccurredAt:    time.Date(2026, 12, 1, 12, 30, 0, 0, loc).UTC(),
		Source:        "push",
		IsReconciled:  false,
	}
	if err := store.CreateTransaction(ctx, existingTx); err != nil {
		t.Fatalf("CreateTransaction: %v", err)
	}

	// Also seed a transaction 2 days earlier with same amount 1200 but different merchant -> possible_duplicate
	dupCand := &domain.Transaction{
		Amount:        1200,
		Currency:      "JPY",
		Merchant:      "Starbucks",
		CategoryID:    "cat_food",
		PaymentMethod: "PayPay",
		OccurredAt:    time.Date(2026, 11, 29, 10, 0, 0, 0, loc).UTC(),
		Source:        "manual",
	}
	if err := store.CreateTransaction(ctx, dupCand); err != nil {
		t.Fatalf("CreateTransaction dupCand: %v", err)
	}

	// Load Japan preset's PayPay CSV profile for this Shift-JIS test
	jpPreset, _ := domain.FindRegionPreset("jp")
	for _, prof := range jpPreset.CSVProfiles {
		p := prof
		_ = store.CreateCSVProfile(ctx, &p)
	}
	_ = store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency: "JPY",
		Timezone:        "Asia/Tokyo",
		PaymentMethods:  jpPreset.PaymentMethods,
	})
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
		t.Fatalf("CreateRule: %v", err)
	}

	csvUTF8 := "取引日,取引内容,出金金額（円）,取引先\n" +
		"2026/12/01 12:31:00,支払い,\"850\",セブン-イレブン\n" +
		"2026/12/01 15:00:00,チャージ,5000,銀行口座\n" +
		"2026/12/01 18:20:00,支払い,1200,ラーメン一蘭\n" +
		"2026/12/01 20:00:00,支払い,420,ローソン\n"

	sjisBytes := toShiftJIS(t, csvUTF8)

	preview, err := Preview(ctx, store, nil, sjisBytes, "csv_paypay_jp", false)
	if err != nil {
		t.Fatalf("Preview error: %v", err)
	}
	if preview.DetectedEncoding != "shift-jis" {
		t.Fatalf("expected shift-jis detected, got %s", preview.DetectedEncoding)
	}
	if preview.Summary.Total != 4 || preview.Summary.Reconciled != 1 || preview.Summary.Skipped != 1 || preview.Summary.PossibleDuplicate != 1 || preview.Summary.New != 1 {
		t.Fatalf("unexpected preview summary: %+v", preview.Summary)
	}

	// Verify Lawson row got categorized to cat_konbini via default rule
	lawsonRow := preview.Rows[3]
	if lawsonRow.Status != StatusNew || lawsonRow.CategoryID != "cat_konbini" {
		t.Fatalf("expected Lawson row new + cat_konbini, got status=%s cat=%s", lawsonRow.Status, lawsonRow.CategoryID)
	}

	// Commit preview actions (override possible_duplicate to import_new, keep others)
	commitRows := make([]CommitRow, 0, len(preview.Rows))
	for _, r := range preview.Rows {
		act := r.SuggestedAction
		if r.Status == StatusPossibleDuplicate {
			act = ActionImportNew
		}
		var matchedID string
		if r.MatchedTransaction != nil {
			matchedID = r.MatchedTransaction.ID
		}
		commitRows = append(commitRows, CommitRow{
			RowNumber:            r.RowNumber,
			Action:               act,
			OccurredAt:           r.OccurredAt,
			Merchant:             r.Merchant,
			Amount:               r.Amount,
			Currency:             r.Currency,
			PaymentMethod:        r.PaymentMethod,
			CategoryID:           r.CategoryID,
			MatchedTransactionID: matchedID,
			RawLine:              r.RawLine,
		})
	}

	commitRes, err := Commit(ctx, store, nil, CommitRequest{
		ProfileID: "csv_paypay_jp",
		Rows:      commitRows,
	})
	if err != nil {
		t.Fatalf("Commit error: %v", err)
	}
	if commitRes.ImportedCount != 2 || commitRes.ReconciledCount != 1 || commitRes.SkippedCount != 1 {
		t.Fatalf("unexpected commit result: %+v", commitRes)
	}

	// Existing Push tx should now be marked IsReconciled=true
	reloaded, err := store.GetTransaction(ctx, existingTx.ID)
	if err != nil {
		t.Fatalf("GetTransaction: %v", err)
	}
	if !reloaded.IsReconciled {
		t.Fatalf("expected existingTx.IsReconciled=true after CSV commit")
	}
}

type mockCSVLLM struct {
	lastSys string
}

func (m *mockCSVLLM) Name() string { return "mock:csv" }
func (m *mockCSVLLM) ExtractExpense(_ context.Context, _ llm.ExtractRequest) (*llm.ExtractResult, error) {
	return &llm.ExtractResult{}, nil
}
func (m *mockCSVLLM) CompleteText(_ context.Context, sys, _ string) (string, error) {
	m.lastSys = sys
	return "```json\n{\"JR東日本\": \"交通\", \"一蘭拉麵\": \"飲食\"}\n```", nil
}

func TestCSVBatchAICategorization(t *testing.T) {
	store := newCSVTestStore(t)
	ctx := context.Background()

	// Set custom CSV prompt
	var llmCfg domain.LLMSettings
	_ = store.GetSetting(ctx, "llm", &llmCfg)
	llmCfg.CSVCategorizeSystemPrompt = "Custom CSV Prompt: [{{categories}}]"
	_ = store.SaveSetting(ctx, "llm", llmCfg)

	mock := &mockCSVLLM{}
	csvData := "Date,Merchant,Amount\n2026-12-01,JR東日本,520\n2026-12-01,一蘭拉麵,1200\n"

	preview, err := Preview(ctx, store, func(_ domain.LLMSettings) (llm.Provider, error) {
		return mock, nil
	}, []byte(csvData), "csv_generic", true)
	if err != nil {
		t.Fatalf("Preview error: %v", err)
	}
	if preview.AICategorizedCount != 2 {
		t.Fatalf("expected AICategorizedCount=2, got %d", preview.AICategorizedCount)
	}
	if preview.Rows[0].CategoryID != "cat_transport" || preview.Rows[1].CategoryID != "cat_food" {
		t.Fatalf("unexpected AI categories: row0=%s row1=%s", preview.Rows[0].CategoryID, preview.Rows[1].CategoryID)
	}
	if !bytes.Contains([]byte(mock.lastSys), []byte("Custom CSV Prompt:")) {
		t.Fatalf("expected custom CSV system prompt passed, got %q", mock.lastSys)
	}
}

type mockCSVBranchLLM struct{}

func (m *mockCSVBranchLLM) Name() string { return "mock:csv_branch" }
func (m *mockCSVBranchLLM) ExtractExpense(_ context.Context, _ llm.ExtractRequest) (*llm.ExtractResult, error) {
	return &llm.ExtractResult{}, nil
}
func (m *mockCSVBranchLLM) CompleteText(_ context.Context, _, _ string) (string, error) {
	return `{"7-Eleven 旺角店": {"category": "便利店", "merchant": "7-Eleven", "branch": "旺角店"}}`, nil
}

func TestCSVBatchAISplitsMerchantAndBranch(t *testing.T) {
	store := newCSVTestStore(t)
	ctx := context.Background()

	csvData := "Date,Merchant,Amount\n2026-12-01,7-Eleven 旺角店,35\n"
	preview, err := Preview(ctx, store, func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockCSVBranchLLM{}, nil
	}, []byte(csvData), "csv_generic", true)
	if err != nil {
		t.Fatalf("Preview error: %v", err)
	}
	if len(preview.Rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(preview.Rows))
	}
	row := preview.Rows[0]
	if row.Merchant != "7-Eleven" || row.Branch != "旺角店" || row.CategoryID != "cat_konbini" {
		t.Fatalf("expected merchant=7-Eleven branch=旺角店 cat_konbini, got %+v", row)
	}

	commitRes, err := Commit(ctx, store, nil, CommitRequest{
		ProfileID: "csv_generic",
		Rows: []CommitRow{{
			RowNumber:     row.RowNumber,
			Action:        ActionImportNew,
			OccurredAt:    row.OccurredAt,
			Merchant:      row.Merchant,
			Branch:        row.Branch,
			Amount:        row.Amount,
			Currency:      row.Currency,
			PaymentMethod: row.PaymentMethod,
			CategoryID:    row.CategoryID,
			RawLine:       row.RawLine,
		}},
	})
	if err != nil || commitRes.ImportedCount != 1 {
		t.Fatalf("Commit failed: err=%v res=%+v", err, commitRes)
	}

	txs, err := store.ListTransactions(ctx, db.TransactionFilter{Query: "旺角店"})
	if err != nil || len(txs) != 1 || txs[0].Merchant != "7-Eleven" || txs[0].Branch != "旺角店" {
		t.Fatalf("expected persisted transaction with branch=旺角店, got %+v (err=%v)", txs, err)
	}
}
