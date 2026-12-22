package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
)

type mockBotActions struct {
	store     *db.Store
	lastText  string
	lastEvent string
}

func (m *mockBotActions) RecordFromText(ctx context.Context, text string) (*domain.Transaction, error) {
	m.lastText = text
	tx := &domain.Transaction{
		Amount:        900,
		Currency:      "JPY",
		Merchant:      "吉野家",
		CategoryID:    "cat_food",
		PaymentMethod: "PayPay",
		Source:        "telegram",
	}
	if err := m.store.CreateTransaction(ctx, tx); err != nil {
		return nil, err
	}
	return tx, nil
}

func (m *mockBotActions) RescueEvent(_ context.Context, eventID string) (*domain.Transaction, error) {
	m.lastEvent = eventID
	return &domain.Transaction{ID: "tx_rescued", Amount: 500, Currency: "JPY", Merchant: "Rescued"}, nil
}

func (m *mockBotActions) GenerateReport(_ context.Context, period string) (string, string, error) {
	return "Report " + period, "Total 900 JPY", nil
}

type tgRTFunc func(*http.Request) (*http.Response, error)

func (f tgRTFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTelegramInteractiveBotMessagesAndCallbacks(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()

	var mu sync.Mutex
	var lastText string

	ch := &domain.NotificationChannel{
		Name:    "My TG",
		Type:    "telegram",
		Enabled: true,
		Events:  []string{EventExpenseRecorded},
		Config: domain.ChannelConfig{
			BotToken:       "123456:TESTTOKEN",
			ChatID:         "999001",
			InteractiveBot: true,
		},
	}
	if err := store.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	actions := &mockBotActions{store: store}
	bot := NewTelegramBotService(store, actions)
	bot.SetBaseURL("https://tg.test")
	bot.SetHTTPClient(&http.Client{
		Transport: tgRTFunc(func(r *http.Request) (*http.Response, error) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			if txt, ok := body["text"].(string); ok {
				lastText = txt
			}
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})

	// 1. Direct text expense message -> creates transaction and replies
	bot.HandleUpdate(ctx, "123456:TESTTOKEN", tgUpdate{
		UpdateID: 1,
		Message: &tgMessage{
			MessageID: 10,
			Chat:      tgChat{ID: 999001},
			Text:      "吉野家 900 PayPay",
		},
	})
	if actions.lastText != "吉野家 900 PayPay" {
		t.Fatalf("expected RecordFromText called, got %q", actions.lastText)
	}
	mu.Lock()
	if !strings.Contains(lastText, "已記帳") {
		mu.Unlock()
		t.Fatalf("expected telegram reply confirmation, got %q", lastText)
	}
	mu.Unlock()

	txs, _ := store.ListTransactions(ctx, db.TransactionFilter{Limit: 10})
	if len(txs) != 1 {
		t.Fatalf("expected 1 tx created, got %d", len(txs))
	}
	txID := txs[0].ID

	// 2. Callback: change category -> cat_konbini
	bot.HandleUpdate(ctx, "123456:TESTTOKEN", tgUpdate{
		UpdateID: 2,
		CallbackQuery: &tgCallbackQuery{
			ID:      "cb1",
			Message: &tgMessage{MessageID: 11, Chat: tgChat{ID: 999001}, Text: "msg"},
			Data:    "setcat:" + txID + ":cat_konbini",
		},
	})
	updated, _ := store.GetTransaction(ctx, txID)
	if updated.CategoryID != "cat_konbini" {
		t.Fatalf("expected category updated to cat_konbini, got %s", updated.CategoryID)
	}

	// 3. Callback: delete transaction
	bot.HandleUpdate(ctx, "123456:TESTTOKEN", tgUpdate{
		UpdateID: 3,
		CallbackQuery: &tgCallbackQuery{
			ID:      "cb2",
			Message: &tgMessage{MessageID: 11, Chat: tgChat{ID: 999001}, Text: "msg"},
			Data:    "deltx:" + txID,
		},
	})
	txsAfter, _ := store.ListTransactions(ctx, db.TransactionFilter{Limit: 10})
	if len(txsAfter) != 0 {
		t.Fatalf("expected 0 txs after deltx callback, got %d", len(txsAfter))
	}
}

func TestTelegramBotPersistsOffsetAcrossRestarts(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()

	const tok = "999888:PERSISTTOKEN"
	if err := store.CreateChannel(ctx, &domain.NotificationChannel{
		Name:    "Persist TG",
		Type:    "telegram",
		Enabled: true,
		Events:  []string{EventExpenseRecorded},
		Config: domain.ChannelConfig{
			BotToken:       tok,
			ChatID:         "123456",
			InteractiveBot: true,
		},
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}

	bot1 := NewTelegramBotService(store, &mockBotActions{store: store})
	bot1.SetBaseURL("https://tg.test")
	bot1.SetHTTPClient(&http.Client{
		Transport: tgRTFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":[{"update_id":42}]}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})
	if err := bot1.pollOnce(ctx, tok); err != nil {
		t.Fatalf("bot1 pollOnce error: %v", err)
	}

	var saved map[string]int64
	if err := store.GetSetting(ctx, tgOffsetsSettingKey, &saved); err != nil {
		t.Fatalf("GetSetting telegram_bot_offsets: %v", err)
	}
	if saved[tokenHashKey(tok)] != 43 {
		t.Fatalf("expected persisted offset 43, got %+v", saved)
	}

	var observedURL string
	bot2 := NewTelegramBotService(store, &mockBotActions{store: store})
	bot2.SetBaseURL("https://tg.test")
	bot2.SetHTTPClient(&http.Client{
		Transport: tgRTFunc(func(r *http.Request) (*http.Response, error) {
			observedURL = r.URL.String()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":[]}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})
	bot2.loadPersistedOffsets(ctx)
	if err := bot2.pollOnce(ctx, tok); err != nil {
		t.Fatalf("bot2 pollOnce error: %v", err)
	}
	if !strings.Contains(observedURL, "offset=43") {
		t.Fatalf("expected bot2 getUpdates URL to include offset=43, got %q", observedURL)
	}
}

func TestTelegramBotEnhancedCommandsAndSaveRule(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()

	const tok = "555666:ENHANCEDTOKEN"
	if err := store.CreateChannel(ctx, &domain.NotificationChannel{
		Name:    "Enhanced TG",
		Type:    "telegram",
		Enabled: true,
		Events:  []string{EventExpenseRecorded},
		Config: domain.ChannelConfig{
			BotToken:       tok,
			ChatID:         "777001",
			InteractiveBot: true,
		},
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}

	var mu sync.Mutex
	var lastMethod string
	var lastPayload map[string]any

	bot := NewTelegramBotService(store, &mockBotActions{store: store})
	bot.SetBaseURL("https://tg.test")
	bot.SetHTTPClient(&http.Client{
		Transport: tgRTFunc(func(r *http.Request) (*http.Response, error) {
			parts := strings.Split(r.URL.Path, "/")
			method := parts[len(parts)-1]
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastMethod = method
			lastPayload = body
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})

	getLast := func() (string, string, map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		txt, _ := lastPayload["text"].(string)
		return lastMethod, txt, lastPayload
	}

	// 1. registerBotCommands invokes setMyCommands
	bot.registerBotCommands(ctx, tok)
	if method, _, payload := getLast(); method != "setMyCommands" || payload["commands"] == nil {
		t.Fatalf("expected setMyCommands call, got method=%q payload=%+v", method, payload)
	}

	// 2. /budget when no budgets configured
	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 10,
		Message:  &tgMessage{MessageID: 1, Chat: tgChat{ID: 777001}, Text: "/budget"},
	})
	if _, txt, _ := getLast(); !strings.Contains(txt, "尚未設定預算") {
		t.Fatalf("expected no-budget hint, got %q", txt)
	}

	// Configure global + category budgets and seed transactions
	_ = store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency:      "HKD",
		Timezone:             "Asia/Hong_Kong",
		MonthlyBudget:        2000,
		BudgetAlertThreshold: 80,
	})
	cats, _ := store.ListCategories(ctx)
	if len(cats) == 0 {
		t.Fatalf("expected seeded categories")
	}
	foodCat := cats[0]
	foodCat.BudgetMonthly = 500
	_ = store.UpdateCategory(ctx, &foodCat)
	targetCat := cats[0]
	if len(cats) > 1 {
		targetCat = cats[1]
	}

	tx1 := &domain.Transaction{Amount: 450, Currency: "HKD", Merchant: "Starbucks", Branch: "Central", CategoryID: foodCat.ID, PaymentMethod: "Visa", Source: "manual"}
	tx2 := &domain.Transaction{Amount: 120, Currency: "HKD", Merchant: "7-Eleven", CategoryID: foodCat.ID, PaymentMethod: "Octopus", Source: "manual"}
	tx3 := &domain.Transaction{Amount: 30, Currency: "HKD", Merchant: "MTR", CategoryID: foodCat.ID, PaymentMethod: "Octopus", Source: "manual"}
	for _, tx := range []*domain.Transaction{tx1, tx2, tx3} {
		if err := store.CreateTransaction(ctx, tx); err != nil {
			t.Fatalf("CreateTransaction: %v", err)
		}
	}

	// 3. /budget@moneyeasy_bot (tests @BotName suffix stripping)
	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 11,
		Message:  &tgMessage{MessageID: 2, Chat: tgChat{ID: 777001}, Text: "/budget@moneyeasy_bot"},
	})
	if _, txt, _ := getLast(); !strings.Contains(txt, "全月總預算") || !strings.Contains(txt, "600.00 / 2000.00") || !strings.Contains(txt, "分類預算") {
		t.Fatalf("unexpected /budget reply: %q", txt)
	}

	// 4. /last 2
	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 12,
		Message:  &tgMessage{MessageID: 3, Chat: tgChat{ID: 777001}, Text: "/last 2"},
	})
	if _, txt, _ := getLast(); !strings.Contains(txt, "最近 2 筆交易") || !strings.Contains(txt, "MTR") || !strings.Contains(txt, "7-Eleven") {
		t.Fatalf("unexpected /last 2 reply: %q", txt)
	}

	// 5. /search missing arg, no match, and match
	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 13,
		Message:  &tgMessage{MessageID: 4, Chat: tgChat{ID: 777001}, Text: "/search"},
	})
	if _, txt, _ := getLast(); !strings.Contains(txt, "用法") {
		t.Fatalf("expected /search usage hint, got %q", txt)
	}

	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 14,
		Message:  &tgMessage{MessageID: 5, Chat: tgChat{ID: 777001}, Text: "/search NobodyHere"},
	})
	if _, txt, _ := getLast(); !strings.Contains(txt, "找不到") {
		t.Fatalf("expected /search empty reply, got %q", txt)
	}

	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 15,
		Message:  &tgMessage{MessageID: 6, Chat: tgChat{ID: 777001}, Text: "/search Starbucks"},
	})
	if _, txt, _ := getLast(); !strings.Contains(txt, "Starbucks（Central）") || !strings.Contains(txt, "450") {
		t.Fatalf("unexpected /search Starbucks reply: %q", txt)
	}

	// 6. setcat: includes saverule: button
	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 16,
		CallbackQuery: &tgCallbackQuery{
			ID:      "cb_setcat",
			Message: &tgMessage{MessageID: 7, Chat: tgChat{ID: 777001}, Text: "msg"},
			Data:    "setcat:" + tx1.ID + ":" + targetCat.ID,
		},
	})
	_, txt, payload := getLast()
	if !strings.Contains(txt, "Starbucks（Central）") {
		t.Fatalf("expected branch displayed in setcat message, got %q", txt)
	}
	rawMarkup, _ := json.Marshal(payload["reply_markup"])
	if !strings.Contains(string(rawMarkup), "saverule:"+tx1.ID) {
		t.Fatalf("expected saverule button in reply_markup, got %s", string(rawMarkup))
	}

	// 7. saverule: creates categorize rule, and second call updates it rather than duplicating
	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 17,
		CallbackQuery: &tgCallbackQuery{
			ID:      "cb_saverule_1",
			Message: &tgMessage{MessageID: 7, Chat: tgChat{ID: 777001}, Text: "msg"},
			Data:    "saverule:" + tx1.ID,
		},
	})
	rules, _ := store.ListRules(ctx)
	var found *domain.Rule
	for i := range rules {
		if rules[i].RuleType == "categorize" && strings.EqualFold(rules[i].Pattern, "Starbucks") {
			found = &rules[i]
		}
	}
	if found == nil || found.Action.CategoryID != targetCat.ID || found.Action.PaymentMethod != "Visa" {
		t.Fatalf("expected saved Starbucks rule targeting %s/Visa, got %+v", targetCat.ID, rules)
	}

	// Change category of tx1 and invoke saverule again -> updates existing rule
	tx1.CategoryID = foodCat.ID
	_ = store.UpdateTransaction(ctx, tx1)
	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 18,
		CallbackQuery: &tgCallbackQuery{
			ID:      "cb_saverule_2",
			Message: &tgMessage{MessageID: 7, Chat: tgChat{ID: 777001}, Text: "msg"},
			Data:    "saverule:" + tx1.ID,
		},
	})
	rulesAfter, _ := store.ListRules(ctx)
	matchCount := 0
	for _, r := range rulesAfter {
		if r.RuleType == "categorize" && strings.EqualFold(r.Pattern, "Starbucks") {
			matchCount++
			if r.Action.CategoryID != foodCat.ID {
				t.Fatalf("expected updated rule category %s, got %s", foodCat.ID, r.Action.CategoryID)
			}
		}
	}
	if matchCount != 1 {
		t.Fatalf("expected 1 deduplicated Starbucks rule, got %d", matchCount)
	}

	// 8. /undo deletes the latest transaction (tx3 = MTR)
	bot.HandleUpdate(ctx, tok, tgUpdate{
		UpdateID: 19,
		Message:  &tgMessage{MessageID: 8, Chat: tgChat{ID: 777001}, Text: "/undo"},
	})
	if _, txt, _ := getLast(); !strings.Contains(txt, "已撤銷") || !strings.Contains(txt, "MTR") {
		t.Fatalf("unexpected /undo reply: %q", txt)
	}
	remaining, _ := store.ListTransactions(ctx, db.TransactionFilter{Limit: 10})
	if len(remaining) != 2 {
		t.Fatalf("expected 2 remaining transactions after /undo, got %d", len(remaining))
	}
}
