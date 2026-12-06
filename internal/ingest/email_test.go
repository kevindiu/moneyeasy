package ingest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
)

func TestEmailWhitelistAndSubjectFilters(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()

	// Configure sender whitelist + subject keyword filter
	var emailCfg domain.EmailSettings
	_ = store.GetSetting(ctx, "email", &emailCfg)
	emailCfg.SenderWhitelist = []string{"paypay.ne.jp"}
	emailCfg.SubjectKeywords = []string{"お支払い"}
	if err := store.SaveSetting(ctx, "email", emailCfg); err != nil {
		t.Fatalf("save email settings: %v", err)
	}

	mock := &mockLLM{res: &llm.ExtractResult{IsExpense: true, Confidence: 0.95, Amount: 850}}
	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) { return mock, nil })

	// 1. Non-whitelisted sender -> skipped before LLM
	r1, err := p.ProcessEmail(ctx, EmailInput{
		From:    "newsletter@spam.example.com",
		Subject: "お支払い",
		Body:    "850円",
	})
	if err != nil {
		t.Fatalf("ProcessEmail r1 error: %v", err)
	}
	if r1.Event.Status != domain.EventStatusSkipped || mock.calls != 0 {
		t.Fatalf("expected spam sender skipped without LLM, status=%s calls=%d", r1.Event.Status, mock.calls)
	}

	// 2. Whitelisted sender but missing subject keyword -> skipped before LLM
	r2, err := p.ProcessEmail(ctx, EmailInput{
		From:    "info@paypay.ne.jp",
		Subject: "お得なお知らせ",
		Body:    "キャンペーン",
	})
	if err != nil {
		t.Fatalf("ProcessEmail r2 error: %v", err)
	}
	if r2.Event.Status != domain.EventStatusSkipped || mock.calls != 0 {
		t.Fatalf("expected subject mismatch skipped without LLM, status=%s calls=%d", r2.Event.Status, mock.calls)
	}

	// 3. Matching sender & subject -> recorded
	r3, err := p.ProcessEmail(ctx, EmailInput{
		From:      "info@paypay.ne.jp",
		Subject:   "【PayPay】お支払い完了",
		Body:      "セブン-イレブンで850円のお支払い",
		MessageID: "<msg-001@paypay.ne.jp>",
	})
	if err != nil {
		t.Fatalf("ProcessEmail r3 error: %v", err)
	}
	if r3.Event.Status != domain.EventStatusRecorded || r3.Transaction == nil || r3.Transaction.Source != "email" {
		t.Fatalf("expected email recorded, got %+v", r3)
	}
}

func TestPushAndEmailCrossSourceReconciliation(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	p := NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &mockLLM{res: &llm.ExtractResult{
			IsExpense:          true,
			Confidence:         0.94,
			Amount:             850,
			Currency:           "JPY",
			Merchant:           "セブン-イレブン",
			OccurredAt:         now,
			PaymentMethod:      "PayPay",
			CategorySuggestion: "便利店",
		}}, nil
	})

	// 1. Push notification arrives first -> recorded
	pushRes, err := p.ProcessPush(ctx, PushInput{
		App:   "PayPay",
		Title: "PayPayでのお支払い",
		Body:  "セブン-イレブンで850円",
	})
	if err != nil {
		t.Fatalf("ProcessPush error: %v", err)
	}
	if pushRes.Event.Status != domain.EventStatusRecorded || pushRes.Transaction == nil {
		t.Fatalf("expected push recorded, got %+v", pushRes)
	}
	if pushRes.Transaction.IsReconciled {
		t.Fatalf("expected initial push tx not reconciled yet")
	}

	// 2. Email receipt arrives for the same ¥850 expense -> reconciles existing Push tx!
	emailRes, err := p.ProcessEmail(ctx, EmailInput{
		From:      "info@paypay.ne.jp",
		Subject:   "お支払い完了のお知らせ",
		Body:      "セブン-イレブンで850円のお支払い",
		MessageID: "<msg-rec-001@paypay.ne.jp>",
	})
	if err != nil {
		t.Fatalf("ProcessEmail error: %v", err)
	}
	if emailRes.Event.Status != domain.EventStatusReconciled {
		t.Fatalf("expected email event reconciled, got %s (%s)", emailRes.Event.Status, emailRes.Event.SkipReason)
	}
	if emailRes.Event.TransactionID == nil || *emailRes.Event.TransactionID != pushRes.Transaction.ID {
		t.Fatalf("expected email event linked to push tx %s, got %v", pushRes.Transaction.ID, emailRes.Event.TransactionID)
	}

	// Verify existing Push transaction is now marked reconciled in DB
	updatedTx, err := store.GetTransaction(ctx, pushRes.Transaction.ID)
	if err != nil {
		t.Fatalf("GetTransaction error: %v", err)
	}
	if !updatedTx.IsReconciled {
		t.Fatalf("expected existing push tx to be marked IsReconciled=true")
	}
}

func TestParseRawMIMEStubPlainFallsBackToHTML(t *testing.T) {
	raw := "From: alerts@bank.example.com\r\n" +
		"Subject: Payment Receipt\r\n" +
		"Message-ID: <html-fallback-1@bank.example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/alternative; boundary=\"bnd123\"\r\n" +
		"\r\n" +
		"--bnd123\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n\r\n" +
		"Please view this email in an HTML-compatible viewer.\r\n" +
		"--bnd123\r\n" +
		"Content-Type: text/html; charset=UTF-8\r\n\r\n" +
		"<html><body><h1>Payment Confirmed</h1><p>You spent 42.80 USD at Corner Coffee Shop using Credit Card on 2026-12-06.</p></body></html>\r\n" +
		"--bnd123--\r\n"

	parsed := parseRawMIMEMessage([]byte(raw), time.Now())
	if !strings.Contains(parsed.Body, "42.80 USD") || !strings.Contains(parsed.Body, "Corner Coffee Shop") {
		t.Fatalf("expected HTML fallback content in Body, got: %q", parsed.Body)
	}
}
