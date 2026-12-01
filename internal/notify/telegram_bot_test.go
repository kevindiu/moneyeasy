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
