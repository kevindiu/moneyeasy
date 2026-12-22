package db

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

func openMemoryStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) error: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestOpenWithExistingQueryParams(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "params.db") + "?_pragma=cache_size(-2000)"
	store, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open with existing query params failed: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	tx := &domain.Transaction{
		TxType:     domain.TxTypeExpense,
		Amount:     42.5,
		Currency:   "USD",
		Merchant:   "QueryParam Cafe",
		CategoryID: "cat_food",
		OccurredAt: time.Now().UTC(),
		Source:     "manual",
	}
	if err := store.CreateTransaction(ctx, tx); err != nil {
		t.Fatalf("CreateTransaction failed: %v", err)
	}
	got, err := store.GetTransaction(ctx, tx.ID)
	if err != nil || got.Merchant != "QueryParam Cafe" {
		t.Fatalf("unexpected GetTransaction result: %+v err=%v", got, err)
	}
}

func TestImportConfigTransactionAndSecretPreservation(t *testing.T) {
	ctx := context.Background()

	// 1. Existing DB preserves real secrets when importing masked "***" config.
	store := openMemoryStore(t)
	if err := store.CreateChannel(ctx, &domain.NotificationChannel{
		ID:      "ch_secret",
		Name:    "Hook",
		Type:    "webhook",
		Enabled: true,
		Events:  []string{"expense.recorded"},
		Config: domain.ChannelConfig{
			BotToken:     "real-bot-token",
			SMTPPassword: "real-smtp-password",
			Secret:       "real-webhook-secret",
			Params:       map[string]string{"custom_headers": "Authorization: Bearer real"},
		},
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	if err := store.SaveSetting(ctx, "llm", domain.LLMSettings{
		Provider: "gemini",
		Model:    "gemini-flash",
		APIKey:   "real-llm-key",
	}); err != nil {
		t.Fatalf("SaveSetting llm: %v", err)
	}
	if err := store.SaveSetting(ctx, "email", domain.EmailSettings{
		IMAPHost:     "imap.example.com",
		IMAPPassword: "real-imap-password",
		Accounts: []domain.IMAPAccount{
			{ID: "acc_1", Name: "Primary", Host: "imap.example.com", Port: 993, Password: "real-acc-password", Folder: "INBOX"},
		},
	}); err != nil {
		t.Fatalf("SaveSetting email: %v", err)
	}
	if err := store.SaveSetting(ctx, "security", domain.SecuritySettings{APIKey: "real-sec-key"}); err != nil {
		t.Fatalf("SaveSetting security: %v", err)
	}

	maskedCfg := &domain.ConfigExport{
		Version: 1,
		Channels: []domain.NotificationChannel{{
			ID:      "ch_secret",
			Name:    "Hook Updated",
			Type:    "webhook",
			Enabled: true,
			Config: domain.ChannelConfig{
				BotToken:     "***",
				SMTPPassword: "***",
				Secret:       "***",
				Params:       map[string]string{"custom_headers": "***", "other": "keep"},
			},
		}},
		Settings: domain.AllSettings{
			LLM:      domain.LLMSettings{Provider: "gemini", Model: "gemini-flash", APIKey: "***"},
			Email:    domain.EmailSettings{IMAPHost: "imap.example.com", IMAPPassword: "***", Accounts: []domain.IMAPAccount{{ID: "acc_1", Name: "Primary", Host: "imap.example.com", Port: 993, Password: "***", Folder: "INBOX"}}},
			Security: domain.SecuritySettings{APIKey: "***"},
		},
	}
	if err := store.ImportConfig(ctx, maskedCfg); err != nil {
		t.Fatalf("ImportConfig masked into existing DB: %v", err)
	}

	ch, err := store.GetChannel(ctx, "ch_secret")
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if ch.Name != "Hook Updated" ||
		ch.Config.BotToken != "real-bot-token" ||
		ch.Config.SMTPPassword != "real-smtp-password" ||
		ch.Config.Secret != "real-webhook-secret" ||
		ch.Config.Params["custom_headers"] != "Authorization: Bearer real" ||
		ch.Config.Params["other"] != "keep" {
		t.Fatalf("expected existing channel secrets preserved, got %+v", ch)
	}

	var llmCfg domain.LLMSettings
	_ = store.GetSetting(ctx, "llm", &llmCfg)
	if llmCfg.APIKey != "real-llm-key" {
		t.Fatalf("expected llm api key preserved, got %q", llmCfg.APIKey)
	}
	var emailCfg domain.EmailSettings
	_ = store.GetSetting(ctx, "email", &emailCfg)
	if emailCfg.IMAPPassword != "real-imap-password" || len(emailCfg.Accounts) != 1 || emailCfg.Accounts[0].Password != "real-acc-password" {
		t.Fatalf("expected email passwords preserved, got %+v", emailCfg)
	}
	var secCfg domain.SecuritySettings
	_ = store.GetSetting(ctx, "security", &secCfg)
	if secCfg.APIKey != "real-sec-key" {
		t.Fatalf("expected security api key preserved, got %q", secCfg.APIKey)
	}

	// 2. Fresh DB never persists literal "***" placeholders.
	fresh := openMemoryStore(t)
	if err := fresh.ImportConfig(ctx, &domain.ConfigExport{
		Version: 1,
		Channels: []domain.NotificationChannel{{
			ID:   "ch_new",
			Name: "Fresh Hook",
			Type: "webhook",
			Config: domain.ChannelConfig{
				BotToken:     "***",
				SMTPPassword: "***",
				Secret:       "***",
				Params:       map[string]string{"custom_headers": "***", "other": "val"},
			},
		}},
		Settings: domain.AllSettings{
			LLM:      domain.LLMSettings{Provider: "gemini", APIKey: "***"},
			Email:    domain.EmailSettings{IMAPHost: "imap.new.example", IMAPPassword: "***", Accounts: []domain.IMAPAccount{{ID: "acc_new", Host: "imap.new.example", Password: "***"}}},
			Security: domain.SecuritySettings{APIKey: "***"},
		},
	}); err != nil {
		t.Fatalf("ImportConfig masked into fresh DB: %v", err)
	}

	freshCh, err := fresh.GetChannel(ctx, "ch_new")
	if err != nil {
		t.Fatalf("GetChannel fresh: %v", err)
	}
	if freshCh.Config.BotToken != "" || freshCh.Config.SMTPPassword != "" || freshCh.Config.Secret != "" {
		t.Fatalf("expected masked channel secrets cleared on fresh DB, got %+v", freshCh.Config)
	}
	if _, exists := freshCh.Config.Params["custom_headers"]; exists || freshCh.Config.Params["other"] != "val" {
		t.Fatalf("expected masked custom_headers removed while keeping other params, got %+v", freshCh.Config.Params)
	}
	var freshEmail domain.EmailSettings
	_ = fresh.GetSetting(ctx, "email", &freshEmail)
	if freshEmail.IMAPPassword != "" || len(freshEmail.Accounts) != 1 || freshEmail.Accounts[0].Password != "" {
		t.Fatalf("expected masked email secrets cleared on fresh DB, got %+v", freshEmail)
	}
	var freshLLM domain.LLMSettings
	_ = fresh.GetSetting(ctx, "llm", &freshLLM)
	if freshLLM.APIKey != "" {
		t.Fatalf("expected masked llm key cleared on fresh DB, got %q", freshLLM.APIKey)
	}

	// 3. Failure mid-import rolls back earlier inserts atomically.
	if _, err := store.db.ExecContext(ctx, `
		CREATE TRIGGER fail_rule_insert BEFORE INSERT ON rules
		BEGIN
			SELECT RAISE(ABORT, 'forced fail');
		END;`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	err = store.ImportConfig(ctx, &domain.ConfigExport{
		Version: 1,
		Categories: []domain.Category{{
			ID:   "cat_should_rollback",
			Name: "Rollback Cat",
		}},
		Rules: []domain.Rule{{
			ID:       "rule_trigger_fail",
			Name:     "Boom",
			RuleType: "keyword_blacklist",
			Pattern:  "boom",
			Enabled:  true,
		}},
	})
	if err == nil {
		t.Fatalf("expected ImportConfig to fail when rules trigger raises abort")
	}
	cats, err := store.ListCategories(ctx)
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	for _, c := range cats {
		if c.ID == "cat_should_rollback" {
			t.Fatalf("expected cat_should_rollback to be rolled back, but it exists")
		}
	}
}

func TestBulkTransactionOperations(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()

	tx1 := &domain.Transaction{TxType: domain.TxTypeExpense, Amount: 10, Currency: "USD", Merchant: "A", CategoryID: "cat_other", Tags: []string{"Old"}, OccurredAt: time.Now().UTC(), Source: "manual"}
	tx2 := &domain.Transaction{TxType: domain.TxTypeExpense, Amount: 20, Currency: "USD", Merchant: "B", CategoryID: "cat_other", Tags: []string{"travel"}, OccurredAt: time.Now().UTC(), Source: "manual"}
	tx3 := &domain.Transaction{TxType: domain.TxTypeExpense, Amount: 30, Currency: "USD", Merchant: "C", CategoryID: "cat_other", OccurredAt: time.Now().UTC(), Source: "manual"}
	for _, tx := range []*domain.Transaction{tx1, tx2, tx3} {
		if err := store.CreateTransaction(ctx, tx); err != nil {
			t.Fatalf("CreateTransaction: %v", err)
		}
	}

	n, err := store.BulkSetTransactionCategory(ctx, []string{tx1.ID, tx2.ID, "missing_id"}, "cat_food")
	if err != nil || n != 2 {
		t.Fatalf("BulkSetTransactionCategory expected 2 affected, got n=%d err=%v", n, err)
	}
	g1, _ := store.GetTransaction(ctx, tx1.ID)
	g3, _ := store.GetTransaction(ctx, tx3.ID)
	if g1.CategoryID != "cat_food" || g3.CategoryID != "cat_other" {
		t.Fatalf("unexpected categories after bulk update: g1=%s g3=%s", g1.CategoryID, g3.CategoryID)
	}

	n, err = store.BulkAddTransactionTag(ctx, []string{tx1.ID, tx2.ID, "missing_id"}, " #Travel ")
	if err != nil || n != 2 {
		t.Fatalf("BulkAddTransactionTag expected 2 affected, got n=%d err=%v", n, err)
	}
	g1, _ = store.GetTransaction(ctx, tx1.ID)
	g2, _ := store.GetTransaction(ctx, tx2.ID)
	if !slices.Contains(g1.Tags, "Travel") || len(g1.Tags) != 2 {
		t.Fatalf("expected tx1 tags [Old Travel], got %v", g1.Tags)
	}
	if len(g2.Tags) != 1 || g2.Tags[0] != "travel" {
		t.Fatalf("expected deduplicated tx2 tags [travel], got %v", g2.Tags)
	}

	n, err = store.BulkDeleteTransactions(ctx, []string{tx1.ID, tx3.ID, "missing_id"})
	if err != nil || n != 2 {
		t.Fatalf("BulkDeleteTransactions expected 2 affected, got n=%d err=%v", n, err)
	}
	rem, err := store.ListTransactions(ctx, TransactionFilter{Limit: 10})
	if err != nil || len(rem) != 1 || rem[0].ID != tx2.ID {
		t.Fatalf("expected only tx2 remaining, got %+v err=%v", rem, err)
	}
}

func TestPruneOldRawEventsKeepsNeedsReview(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()
	oldTime := time.Now().UTC().Add(-100 * 24 * time.Hour)
	newTime := time.Now().UTC().Add(-2 * 24 * time.Hour)

	events := []*domain.RawEvent{
		{ID: "evt_old_rec", Source: "push", Status: domain.EventStatusRecorded, CreatedAt: oldTime},
		{ID: "evt_old_skip", Source: "push", Status: domain.EventStatusSkipped, CreatedAt: oldTime},
		{ID: "evt_old_dup", Source: "push", Status: domain.EventStatusDuplicate, CreatedAt: oldTime},
		{ID: "evt_old_rev", Source: "push", Status: domain.EventStatusNeedsReview, CreatedAt: oldTime},
		{ID: "evt_old_pend", Source: "push", Status: domain.EventStatusPending, CreatedAt: oldTime},
		{ID: "evt_new_rec", Source: "push", Status: domain.EventStatusRecorded, CreatedAt: newTime},
	}
	for _, ev := range events {
		if err := store.CreateRawEvent(ctx, ev); err != nil {
			t.Fatalf("CreateRawEvent %s: %v", ev.ID, err)
		}
	}

	deleted, err := store.PruneOldRawEvents(ctx, time.Now().UTC().Add(-90*24*time.Hour))
	if err != nil || deleted != 3 {
		t.Fatalf("expected 3 pruned events, got deleted=%d err=%v", deleted, err)
	}

	remaining, err := store.ListRawEvents(ctx, EventFilter{Limit: 20})
	if err != nil {
		t.Fatalf("ListRawEvents: %v", err)
	}
	keptIDs := make([]string, 0, len(remaining))
	for _, ev := range remaining {
		keptIDs = append(keptIDs, ev.ID)
	}
	for _, want := range []string{"evt_old_rev", "evt_old_pend", "evt_new_rec"} {
		if !slices.Contains(keptIDs, want) {
			t.Fatalf("expected %s to be preserved, got %v", want, keptIDs)
		}
	}
}

func TestFindLatestMerchantDefaults(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	seed := []*domain.Transaction{
		{TxType: domain.TxTypeExpense, Amount: 10, Currency: "USD", Merchant: "Blue Bottle", Branch: "Central", CategoryID: "cat_shopping", OccurredAt: base, Source: "manual"},
		{TxType: domain.TxTypeExpense, Amount: 12, Currency: "USD", Merchant: "Blue Bottle", Branch: "Central", CategoryID: "cat_food", OccurredAt: base.Add(24 * time.Hour), Source: "manual"},
		{TxType: domain.TxTypeExpense, Amount: 15, Currency: "USD", Merchant: "Blue Bottle", Branch: "Central", CategoryID: "cat_other", OccurredAt: base.Add(48 * time.Hour), Source: "manual"},
	}
	for _, tx := range seed {
		if err := store.CreateTransaction(ctx, tx); err != nil {
			t.Fatalf("CreateTransaction: %v", err)
		}
	}

	defaults, err := store.FindLatestMerchantDefaults(ctx)
	if err != nil {
		t.Fatalf("FindLatestMerchantDefaults: %v", err)
	}
	bare, ok := defaults["blue bottle"]
	if !ok || bare.Merchant != "Blue Bottle" || bare.Branch != "" || bare.CategoryID != "cat_food" {
		t.Fatalf("unexpected bare merchant default: ok=%v def=%+v", ok, bare)
	}
	withBranch, ok := defaults["blue bottle central"]
	if !ok || withBranch.Merchant != "Blue Bottle" || withBranch.Branch != "Central" || withBranch.CategoryID != "cat_food" {
		t.Fatalf("unexpected merchant+branch default: ok=%v def=%+v", ok, withBranch)
	}
}
