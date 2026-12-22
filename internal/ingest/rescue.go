package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

// AutoRescueEvent rescues a RawEvent automatically using its stored LLM result or quick-text fallback.
func (p *Pipeline) AutoRescueEvent(ctx context.Context, eventID string) (*domain.Transaction, error) {
	ev, err := p.store.GetRawEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	var parsed llm.ExtractResult
	if ev.LLMResultJSON != "" {
		_ = json.Unmarshal([]byte(ev.LLMResultJSON), &parsed)
	}
	amount := parsed.Amount
	merchant := parsed.Merchant
	branch := parsed.Branch
	txType := parsed.TxType
	currency := parsed.Currency
	paymentMethod := parsed.PaymentMethod
	if amount <= 0 {
		if nl, err := p.ParseNaturalText(ctx, ev.RawPayload); err == nil {
			amount = nl.Amount
			if merchant == "" {
				merchant = nl.Merchant
			}
			if branch == "" {
				branch = nl.Branch
			}
			if txType == "" {
				txType = nl.TxType
			}
			if currency == "" {
				currency = nl.Currency
			}
			if paymentMethod == "" {
				paymentMethod = nl.PaymentMethod
			}
		}
	}
	if amount <= 0 {
		return nil, fmt.Errorf("未能自動抽出金額，請用 Web UI Inbox 手動補記")
	}
	cats, _ := p.store.ListCategories(ctx)
	catID := matchCategoryByName(cats, parsed.CategorySuggestion)
	res, err := p.ForceRecordEvent(ctx, eventID, ForceRecordInput{
		TxType:        domain.NormalizeTxType(txType),
		Amount:        amount,
		Currency:      currency,
		Merchant:      merchant,
		Branch:        branch,
		CategoryID:    catID,
		PaymentMethod: paymentMethod,
		OccurredAt:    parsed.OccurredAt,
	})
	if err != nil {
		return nil, err
	}
	return res.Transaction, nil
}

// RetryBatchResult summarizes a batch retry of pending/needs_review events.
type RetryBatchResult struct {
	Total       int `json:"total"`
	Recorded    int `json:"recorded"`
	Reconciled  int `json:"reconciled"`
	Skipped     int `json:"skipped"`
	Duplicate   int `json:"duplicate"`
	NeedsReview int `json:"needs_review"`
}

// RetryEvent re-runs the ingestion pipeline in-place on an existing non-recorded RawEvent
// using the latest LLM settings, prompts, and rules.
func (p *Pipeline) RetryEvent(ctx context.Context, eventID string) (*PushResult, error) {
	ev, err := p.store.GetRawEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if (ev.Status == domain.EventStatusRecorded || ev.Status == domain.EventStatusReconciled) && ev.TransactionID != nil {
		tx, err := p.store.GetTransaction(ctx, *ev.TransactionID)
		if err == nil {
			return &PushResult{Event: ev, Transaction: tx}, nil
		}
	}

	in := reconstructIncomingEvent(ev)
	ev.Status = domain.EventStatusPending
	ev.SkipReason = ""
	ev.LLMResultJSON = ""
	ev.Confidence = 0
	return p.processExistingEvent(ctx, ev, in, true)
}

// RetryPendingEvents retries up to 50 needs_review events using the latest LLM settings and rules.
func (p *Pipeline) RetryPendingEvents(ctx context.Context) (*RetryBatchResult, error) {
	events, err := p.store.ListRawEvents(ctx, db.EventFilter{
		Status: string(domain.EventStatusNeedsReview),
		Limit:  50,
	})
	if err != nil {
		return nil, err
	}
	res := &RetryBatchResult{Total: len(events)}
	for _, ev := range events {
		out, err := p.RetryEvent(ctx, ev.ID)
		if err != nil || out == nil || out.Event == nil {
			res.NeedsReview++
			continue
		}
		switch out.Event.Status {
		case domain.EventStatusRecorded:
			res.Recorded++
		case domain.EventStatusReconciled:
			res.Reconciled++
		case domain.EventStatusSkipped:
			res.Skipped++
		case domain.EventStatusDuplicate:
			res.Duplicate++
		default:
			res.NeedsReview++
		}
	}
	return res, nil
}

// DismissEvent marks a non-recorded event as skipped so it clears the needs_review queue while preserving the audit record.
func (p *Pipeline) DismissEvent(ctx context.Context, eventID string) (*domain.RawEvent, error) {
	ev, err := p.store.GetRawEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if ev.Status == domain.EventStatusRecorded || ev.Status == domain.EventStatusReconciled {
		return ev, nil
	}
	ev.Status = domain.EventStatusSkipped
	ev.SkipReason = "已手動忽略 (Dismissed)"
	if err := p.store.UpdateRawEvent(ctx, ev); err != nil {
		return nil, err
	}
	return ev, nil
}

func reconstructIncomingEvent(ev *domain.RawEvent) incomingEvent {
	raw := strings.TrimSpace(ev.RawPayload)
	if ev.Source == "email" {
		var em EmailInput
		if strings.HasPrefix(raw, "{") && json.Unmarshal([]byte(raw), &em) == nil && (em.Body != "" || em.Text != "" || em.HTML != "" || em.Subject != "") {
			body := strings.TrimSpace(em.Body)
			if body == "" {
				body = strings.TrimSpace(em.Text)
			}
			if body == "" && strings.TrimSpace(em.HTML) != "" {
				body = stripHTMLTags(em.HTML)
			}
			from := strings.TrimSpace(em.From)
			if from == "" {
				from = ev.AppName
			}
			subj := strings.TrimSpace(em.Subject)
			parts := make([]string, 0, 3)
			if from != "" {
				parts = append(parts, "From: "+from)
			}
			if subj != "" {
				parts = append(parts, "Subject: "+subj)
			}
			if body != "" {
				parts = append(parts, body)
			}
			return incomingEvent{
				Source:         "email",
				AppOrSender:    from,
				TitleOrSubject: subj,
				Body:           body,
				CombinedText:   strings.TrimSpace(strings.Join(parts, "\n")),
				RawPayload:     ev.RawPayload,
				DedupHash:      ev.DedupHash,
				ReceivedAtRaw:  em.ReceivedAt,
				EmailSubject:   subj,
			}
		}
		// Plain-text IMAP RawPayload format: "From: ...\nSubject: ...\nMessage-ID: ...\n\n<body>"
		var subj string
		for _, line := range strings.Split(raw, "\n") {
			if strings.HasPrefix(strings.ToLower(line), "subject:") {
				subj = strings.TrimSpace(line[len("subject:"):])
				break
			}
		}
		return incomingEvent{
			Source:         "email",
			AppOrSender:    ev.AppName,
			TitleOrSubject: subj,
			Body:           raw,
			CombinedText:   raw,
			RawPayload:     ev.RawPayload,
			DedupHash:      ev.DedupHash,
			EmailSubject:   subj,
		}
	}

	var push PushInput
	if strings.HasPrefix(raw, "{") && json.Unmarshal([]byte(raw), &push) == nil {
		combined := buildCombinedText(push)
		if combined != "" {
			app := strings.TrimSpace(push.App)
			if app == "" {
				app = strings.TrimSpace(push.AppName)
			}
			if app == "" {
				app = ev.AppName
			}
			return incomingEvent{
				Source:         ev.Source,
				AppOrSender:    app,
				TitleOrSubject: push.Title,
				Body:           push.Body,
				CombinedText:   combined,
				RawPayload:     ev.RawPayload,
				DedupHash:      ev.DedupHash,
				ReceivedAtRaw:  push.ReceivedAt,
			}
		}
	}

	return incomingEvent{
		Source:       ev.Source,
		AppOrSender:  ev.AppName,
		Body:         raw,
		CombinedText: raw,
		RawPayload:   ev.RawPayload,
		DedupHash:    ev.DedupHash,
	}
}

// ForceRecordEvent rescues a skipped, duplicate, or needs_review RawEvent into a recorded Transaction.
func (p *Pipeline) ForceRecordEvent(ctx context.Context, eventID string, in ForceRecordInput) (*PushResult, error) {
	ev, err := p.store.GetRawEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if ev.Status == domain.EventStatusRecorded && ev.TransactionID != nil {
		tx, err := p.store.GetTransaction(ctx, *ev.TransactionID)
		if err == nil {
			return &PushResult{Event: ev, Transaction: tx}, nil
		}
	}

	settings, _ := p.store.GetAllSettings(ctx)
	loc := loadLocation(settings.General.Timezone)

	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = settings.General.DefaultCurrency
		if currency == "" {
			currency = "USD"
		}
	}
	occurredAt := parseFlexibleTime(in.OccurredAt, loc, ev.CreatedAt)

	if in.Amount <= 0 {
		return nil, fmt.Errorf("amount must be greater than 0")
	}

	tx := &domain.Transaction{
		TxType:        domain.NormalizeTxType(in.TxType),
		Amount:        in.Amount,
		Currency:      currency,
		Merchant:      strings.TrimSpace(in.Merchant),
		Branch:        strings.TrimSpace(in.Branch),
		CategoryID:    in.CategoryID,
		PaymentMethod: strings.TrimSpace(in.PaymentMethod),
		OccurredAt:    occurredAt,
		Source:        ev.Source,
		Tags:          domain.NormalizeTags(in.Tags),
		Note:          strings.TrimSpace(in.Note),
	}
	if err := p.store.CreateTransaction(ctx, tx); err != nil {
		return nil, err
	}

	txID := tx.ID
	ev.Status = domain.EventStatusRecorded
	ev.SkipReason = ""
	ev.TransactionID = &txID
	if err := p.store.UpdateRawEvent(ctx, ev); err != nil {
		return nil, err
	}

	p.notify(notify.NotificationEvent{
		Type:        notify.EventExpenseRecorded,
		Title:       fmt.Sprintf("✅ 已補記帳｜%s · %s %s", tx.Merchant, domain.FormatAmount(tx.Amount, tx.Currency), tx.Currency),
		Message:     formatTransactionNotifyBody(tx, loc, ""),
		Transaction: tx,
		RawEvent:    ev,
	})
	p.checkBudgetAlert(ctx, settings.General, tx)

	return &PushResult{Event: ev, Transaction: tx}, nil
}
