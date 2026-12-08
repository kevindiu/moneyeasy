package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

// PushInput represents an incoming push notification payload (JSON or plain text).
type PushInput struct {
	App        string `json:"app"`
	AppName    string `json:"app_name"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	Text       string `json:"text"`
	ReceivedAt string `json:"received_at"`
	DeviceID   string `json:"device_id"`
	RawPayload string `json:"-"`
}

// EmailInput represents an incoming email webhook or IMAP message.
type EmailInput struct {
	From            string   `json:"from"`
	Subject         string   `json:"subject"`
	Body            string   `json:"body"`
	Text            string   `json:"text"`
	HTML            string   `json:"html"`
	MessageID       string   `json:"message_id"`
	ReceivedAt      string   `json:"received_at"`
	RawPayload      string   `json:"-"`
	SenderWhitelist []string `json:"-"`
	SubjectKeywords []string `json:"-"`
}

// ForceRecordInput allows rescuing any non-recorded RawEvent into a Transaction.
type ForceRecordInput struct {
	TxType        string   `json:"tx_type"`
	Amount        float64  `json:"amount"`
	Currency      string   `json:"currency"`
	Merchant      string   `json:"merchant"`
	Branch        string   `json:"branch"`
	CategoryID    string   `json:"category_id"`
	PaymentMethod string   `json:"payment_method"`
	OccurredAt    string   `json:"occurred_at"`
	Tags          []string `json:"tags"`
	Note          string   `json:"note"`
}

// PushResult summarizes the outcome of processing an incoming push event.
type PushResult struct {
	Event       *domain.RawEvent    `json:"event"`
	Transaction *domain.Transaction `json:"transaction,omitempty"`
}

// LLMFactory creates an LLM Provider from settings (injectable for testing).
type LLMFactory func(cfg domain.LLMSettings) (llm.Provider, error)

// Pipeline orchestrates ingestion: RawEvent -> PreFilter -> LLM -> Dedup -> Categorize -> Store -> Notify.
type Pipeline struct {
	store      *db.Store
	dispatcher *notify.Dispatcher
	llmFactory LLMFactory
}

func NewPipeline(store *db.Store, dispatcher *notify.Dispatcher) *Pipeline {
	return &Pipeline{
		store:      store,
		dispatcher: dispatcher,
		llmFactory: llm.NewProvider,
	}
}

// SetLLMFactory overrides the default LLM factory (useful in tests).
func (p *Pipeline) SetLLMFactory(fn LLMFactory) {
	p.llmFactory = fn
}

type incomingEvent struct {
	Source          string
	AppOrSender     string
	TitleOrSubject  string
	Body            string
	CombinedText    string
	RawPayload      string
	DedupHash       string
	ReceivedAtRaw   string
	HardWindow      time.Duration
	EmailSubject    string
	SenderWhitelist []string
	SubjectKeywords []string
}

func (p *Pipeline) ProcessPush(ctx context.Context, in PushInput) (*PushResult, error) {
	appName := strings.TrimSpace(in.App)
	if appName == "" {
		appName = strings.TrimSpace(in.AppName)
	}
	combinedText := buildCombinedText(in)
	if combinedText == "" {
		return nil, fmt.Errorf("empty push payload")
	}
	rawPayload := in.RawPayload
	if rawPayload == "" {
		b, _ := json.Marshal(in)
		rawPayload = string(b)
	}
	return p.processEvent(ctx, incomingEvent{
		Source:         "push",
		AppOrSender:    appName,
		TitleOrSubject: in.Title,
		Body:           in.Body,
		CombinedText:   combinedText,
		RawPayload:     rawPayload,
		DedupHash:      hashPayload("push", appName, combinedText),
		ReceivedAtRaw:  in.ReceivedAt,
	})
}

func (p *Pipeline) ProcessEmail(ctx context.Context, in EmailInput) (*PushResult, error) {
	from := strings.TrimSpace(in.From)
	subject := strings.TrimSpace(in.Subject)
	body := strings.TrimSpace(in.Body)
	if body == "" {
		body = strings.TrimSpace(in.Text)
	}
	if body == "" && strings.TrimSpace(in.HTML) != "" {
		body = stripHTMLTags(in.HTML)
	}
	parts := make([]string, 0, 3)
	if from != "" {
		parts = append(parts, "From: "+from)
	}
	if subject != "" {
		parts = append(parts, "Subject: "+subject)
	}
	if body != "" {
		parts = append(parts, body)
	}
	combinedText := strings.TrimSpace(strings.Join(parts, "\n"))
	if combinedText == "" {
		return nil, fmt.Errorf("empty email payload")
	}

	rawPayload := in.RawPayload
	if rawPayload == "" {
		b, _ := json.Marshal(in)
		rawPayload = string(b)
	}

	hashSeed := combinedText
	hardWindow := time.Duration(0)
	if strings.TrimSpace(in.MessageID) != "" {
		hashSeed = strings.TrimSpace(in.MessageID)
		hardWindow = 30 * 24 * time.Hour
	}

	return p.processEvent(ctx, incomingEvent{
		Source:          "email",
		AppOrSender:     from,
		TitleOrSubject:  subject,
		Body:            body,
		CombinedText:    combinedText,
		RawPayload:      rawPayload,
		DedupHash:       hashPayload("email", from, hashSeed),
		ReceivedAtRaw:   in.ReceivedAt,
		HardWindow:      hardWindow,
		EmailSubject:    subject,
		SenderWhitelist: in.SenderWhitelist,
		SubjectKeywords: in.SubjectKeywords,
	})
}

func (p *Pipeline) processEvent(ctx context.Context, in incomingEvent) (*PushResult, error) {
	ev := &domain.RawEvent{
		Source:     in.Source,
		AppName:    in.AppOrSender,
		RawPayload: in.RawPayload,
		DedupHash:  in.DedupHash,
		Status:     domain.EventStatusPending,
	}
	if err := p.store.CreateRawEvent(ctx, ev); err != nil {
		return nil, err
	}
	return p.processExistingEvent(ctx, ev, in, false)
}

func (p *Pipeline) processExistingEvent(ctx context.Context, ev *domain.RawEvent, in incomingEvent, skipHardDedup bool) (*PushResult, error) {
	settings, err := p.store.GetAllSettings(ctx)
	if err != nil {
		return nil, err
	}
	loc := loadLocation(settings.General.Timezone)
	fallbackTime := time.Now().UTC()
	if !ev.CreatedAt.IsZero() {
		fallbackTime = ev.CreatedAt
	}
	receivedAt := parseFlexibleTime(in.ReceivedAtRaw, loc, fallbackTime)

	// 1. Hard dedup (identical payload or Message-ID within configured window)
	pushWindow := time.Duration(maxInt(settings.Dedup.PushEmailWindowMinutes, 1)) * time.Minute
	hardWindow := in.HardWindow
	if hardWindow <= 0 {
		hardWindow = pushWindow
	}
	if !skipHardDedup {
		if existing, err := p.store.FindRecentEventByHash(ctx, ev.ID, in.DedupHash, hardWindow); err == nil && existing != nil {
			ev.Status = domain.EventStatusDuplicate
			ev.SkipReason = "Duplicate raw payload of event " + existing.ID
			ev.TransactionID = existing.TransactionID
			_ = p.store.UpdateRawEvent(ctx, ev)
			p.notify(notify.NotificationEvent{
				Type:     notify.EventDuplicate,
				Title:    "🔁 重覆通知已略過",
				Message:  fmt.Sprintf("📱 來源：%s\n📝 內容：%s", appLabel(in.AppOrSender), truncate(in.CombinedText, 120)),
				RawEvent: ev,
			})
			return &PushResult{Event: ev}, nil
		}
	}

	// 2. Email-specific sender whitelist / subject keyword filter
	if in.Source == "email" {
		emailFilterCfg := settings.Email
		if len(in.SenderWhitelist) > 0 {
			emailFilterCfg.SenderWhitelist = in.SenderWhitelist
		}
		if len(in.SubjectKeywords) > 0 {
			emailFilterCfg.SubjectKeywords = in.SubjectKeywords
		}
		if skip, reason := checkEmailWhitelist(emailFilterCfg, in.AppOrSender, in.EmailSubject); skip {
			ev.Status = domain.EventStatusSkipped
			ev.SkipReason = reason
			_ = p.store.UpdateRawEvent(ctx, ev)
			p.notify(notify.NotificationEvent{
				Type:     notify.EventSkipped,
				Title:    "⏭️ 電郵已略過（篩選規則）",
				Message:  fmt.Sprintf("👤 寄件人：%s\n📌 主旨：%s\n💬 原因：%s", in.AppOrSender, truncate(in.EmailSubject, 100), reason),
				RuleSkip: true,
				RawEvent: ev,
			})
			return &PushResult{Event: ev}, nil
		}
	}

	// 3. Configurable pre-LLM filter rules (whitelist / blacklist / keyword blacklist)
	rules, err := p.store.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	if skip, reason := EvaluatePreFilters(rules, in.Source, in.AppOrSender, in.CombinedText); skip {
		ev.Status = domain.EventStatusSkipped
		ev.SkipReason = reason
		_ = p.store.UpdateRawEvent(ctx, ev)
		p.notify(notify.NotificationEvent{
			Type:     notify.EventSkipped,
			Title:    "⏭️ 通知已略過（規則攔截）",
			Message:  fmt.Sprintf("💬 原因：%s\n📝 內容：%s", reason, truncate(in.CombinedText, 120)),
			RuleSkip: true,
			RawEvent: ev,
		})
		return &PushResult{Event: ev}, nil
	}

	// 4. Load LLM config (with env var fallback if DB key is empty)
	llmCfg := applyLLMEnvFallback(settings.LLM)
	provider, err := p.llmFactory(llmCfg)
	if err != nil {
		return p.markNeedsReview(ctx, ev, "", "LLM 未設定或設定有誤: "+err.Error(), 0, nil)
	}
	ev.LLMProvider = provider.Name()

	cats, err := p.store.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	catNames := make([]string, 0, len(cats))
	for _, c := range cats {
		catNames = append(catNames, c.Name)
	}

	res, err := provider.ExtractExpense(ctx, llm.ExtractRequest{
		Source:               in.Source,
		AppName:              in.AppOrSender,
		Title:                in.TitleOrSubject,
		Body:                 in.Body,
		RawText:              in.CombinedText,
		ReceivedAt:           receivedAt,
		DefaultCurrency:      settings.General.DefaultCurrency,
		Timezone:             settings.General.Timezone,
		Categories:           catNames,
		PaymentMethods:       settings.General.PaymentMethods,
		CustomInstructions:   llmCfg.CustomInstructions,
		SystemPromptOverride: llmCfg.ExtractionSystemPrompt,
	})
	if err != nil {
		return p.markNeedsReview(ctx, ev, "", "LLM 解析失敗: "+err.Error(), 0, nil)
	}

	resBytes, _ := json.Marshal(res)
	ev.LLMResultJSON = string(resBytes)
	ev.Confidence = res.Confidence

	// 5. LLM judged as non-expense
	if !res.IsExpense || res.Amount <= 0 {
		reason := res.Reason
		if reason == "" {
			reason = "LLM 判定為非消費通知"
		}
		ev.Status = domain.EventStatusSkipped
		ev.SkipReason = reason
		_ = p.store.UpdateRawEvent(ctx, ev)
		p.notify(notify.NotificationEvent{
			Type:     notify.EventSkipped,
			Title:    "⏭️ 非消費通知已略過",
			Message:  fmt.Sprintf("📱 來源：%s\n💬 原因：%s\n📝 內容：%s", appLabel(in.AppOrSender), reason, truncate(in.CombinedText, 120)),
			RuleSkip: false,
			RawEvent: ev,
		})
		return &PushResult{Event: ev}, nil
	}

	// 6. Low confidence -> needs review
	threshold := llmCfg.ConfidenceThreshold
	if threshold <= 0 {
		threshold = 0.7
	}
	if res.Confidence < threshold {
		return p.markNeedsReview(ctx, ev, ev.LLMResultJSON, fmt.Sprintf("LLM 信心度較低 (%.2f < %.2f): %s", res.Confidence, threshold, res.Reason), res.Confidence, res)
	}

	// 7. Cross-source reconciliation & fuzzy duplicate detection
	occurredAt := parseFlexibleTime(res.OccurredAt, loc, receivedAt)
	currency := strings.ToUpper(strings.TrimSpace(res.Currency))
	if currency == "" {
		currency = settings.General.DefaultCurrency
		if currency == "" {
			currency = "USD"
		}
	}

	txType := domain.NormalizeTxType(res.TxType)
	var dupTx *domain.Transaction
	if candidates, err := p.store.FindTransactionsInWindow(ctx, txType, res.Amount, currency, occurredAt, pushWindow); err == nil && len(candidates) > 0 {
		for i := range candidates {
			c := candidates[i]
			if settings.Dedup.EnableFuzzyMerchant && strings.TrimSpace(res.Merchant) != "" && strings.TrimSpace(c.Merchant) != "" {
				if !merchantsFuzzyMatch(res.Merchant, c.Merchant) {
					continue
				}
			}
			dupTx = &c
			break
		}
	}
	if dupTx != nil {
		txID := dupTx.ID
		ev.TransactionID = &txID
		if !strings.EqualFold(dupTx.Source, in.Source) {
			updatedTx, recErr := p.store.MarkTransactionReconciled(ctx, dupTx.ID, "Reconciled via "+in.Source)
			if recErr == nil && updatedTx != nil {
				dupTx = updatedTx
			}
			ev.Status = domain.EventStatusReconciled
			ev.SkipReason = fmt.Sprintf("已與原有 %s 交易自動對數 (%s %s %s)", dupTx.Source, dupTx.Merchant, domain.FormatAmount(dupTx.Amount, dupTx.Currency), dupTx.Currency)
			_ = p.store.UpdateRawEvent(ctx, ev)
			p.notify(notify.NotificationEvent{
				Type:        notify.EventReconciled,
				Title:       fmt.Sprintf("🔗 自動對數成功｜%s · %s %s", dupTx.Merchant, domain.FormatAmount(dupTx.Amount, dupTx.Currency), dupTx.Currency),
				Message:     fmt.Sprintf("📄 %s紀錄已自動核對原有%s交易", sourceLabel(in.Source), sourceLabel(dupTx.Source)),
				Transaction: dupTx,
				RawEvent:    ev,
			})
			return &PushResult{Event: ev, Transaction: dupTx}, nil
		}

		ev.Status = domain.EventStatusDuplicate
		ev.SkipReason = fmt.Sprintf("偵測到疑似重覆交易 (%s %s %s)", dupTx.Merchant, dupTx.Currency, domain.FormatAmount(dupTx.Amount, dupTx.Currency))
		_ = p.store.UpdateRawEvent(ctx, ev)
		p.notify(notify.NotificationEvent{
			Type:        notify.EventDuplicate,
			Title:       fmt.Sprintf("🔁 重覆消費已略過｜%s · %s %s", dupTx.Merchant, domain.FormatAmount(dupTx.Amount, dupTx.Currency), dupTx.Currency),
			Message:     fmt.Sprintf("🕒 原交易時間：%s", dupTx.OccurredAt.In(loc).Format("01/02 15:04")),
			Transaction: dupTx,
			RawEvent:    ev,
		})
		return &PushResult{Event: ev, Transaction: dupTx}, nil
	}

	// 8. Categorize (rule priority > LLM suggestion > fallback "其他")
	categoryID := matchCategoryByName(cats, res.CategorySuggestion)
	paymentMethod := strings.TrimSpace(res.PaymentMethod)
	if paymentMethod == "" {
		paymentMethod = in.AppOrSender
	}
	merchant := strings.TrimSpace(res.Merchant)
	branch := strings.TrimSpace(res.Branch)
	finalTxType := domain.NormalizeTxType(res.TxType)
	var autoTags []string

	if act, ok := EvaluateCategorizeRuleAction(rules, in.Source, merchant, in.CombinedText); ok {
		if act.CategoryID != "" {
			categoryID = act.CategoryID
		}
		if act.PaymentMethod != "" {
			paymentMethod = act.PaymentMethod
		}
		if strings.TrimSpace(act.Merchant) != "" {
			merchant = strings.TrimSpace(act.Merchant)
		}
		if strings.TrimSpace(act.TxType) != "" {
			finalTxType = domain.NormalizeTxType(act.TxType)
		}
		if len(act.Tags) > 0 {
			autoTags = append(autoTags, act.Tags...)
		}
	}

	tx := &domain.Transaction{
		TxType:        finalTxType,
		Amount:        res.Amount,
		Currency:      currency,
		Merchant:      merchant,
		Branch:        branch,
		CategoryID:    categoryID,
		PaymentMethod: paymentMethod,
		OccurredAt:    occurredAt,
		Source:        in.Source,
		Tags:          autoTags,
		Note:          "",
	}
	if tx.Merchant == "" {
		tx.Merchant = appLabel(in.AppOrSender)
	}
	if err := p.store.CreateTransaction(ctx, tx); err != nil {
		return nil, err
	}

	txID := tx.ID
	ev.Status = domain.EventStatusRecorded
	ev.TransactionID = &txID
	_ = p.store.UpdateRawEvent(ctx, ev)

	p.notify(notify.NotificationEvent{
		Type:        notify.EventExpenseRecorded,
		Title:       fmt.Sprintf("%s｜%s · %s %s", txTypeTitlePrefix(tx.TxType), tx.Merchant, domain.FormatAmount(tx.Amount, tx.Currency), tx.Currency),
		Message:     formatTransactionNotifyBody(tx, loc, in.Source),
		Transaction: tx,
		RawEvent:    ev,
	})
	p.checkBudgetAlert(ctx, settings.General, tx)

	return &PushResult{Event: ev, Transaction: tx}, nil
}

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

	return &PushResult{Event: ev, Transaction: tx}, nil
}

func (p *Pipeline) markNeedsReview(ctx context.Context, ev *domain.RawEvent, resultJSON, reason string, conf float64, _ *llm.ExtractResult) (*PushResult, error) {
	ev.Status = domain.EventStatusNeedsReview
	if resultJSON != "" {
		ev.LLMResultJSON = resultJSON
	}
	ev.SkipReason = reason
	ev.Confidence = conf
	_ = p.store.UpdateRawEvent(ctx, ev)
	p.notify(notify.NotificationEvent{
		Type:     notify.EventNeedsReview,
		Title:    "⚠️ 需要人工確認",
		Message:  fmt.Sprintf("💬 原因：%s\n📝 內容：%s", reason, truncate(ev.RawPayload, 140)),
		RawEvent: ev,
	})
	return &PushResult{Event: ev}, nil
}

func (p *Pipeline) notify(ev notify.NotificationEvent) {
	if p.dispatcher != nil {
		p.dispatcher.DispatchAsync(ev)
	}
}

func buildCombinedText(in PushInput) string {
	parts := make([]string, 0, 3)
	if t := strings.TrimSpace(in.Title); t != "" {
		parts = append(parts, t)
	}
	if b := strings.TrimSpace(in.Body); b != "" {
		parts = append(parts, b)
	}
	if x := strings.TrimSpace(in.Text); x != "" && x != in.Body {
		parts = append(parts, x)
	}
	return strings.Join(parts, "\n")
}

func hashPayload(source, appName, text string) string {
	h := sha256.New()
	h.Write([]byte(strings.ToLower(source)))
	h.Write([]byte("|"))
	h.Write([]byte(strings.ToLower(strings.TrimSpace(appName))))
	h.Write([]byte("|"))
	h.Write([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(h.Sum(nil))
}

func applyLLMEnvFallback(cfg domain.LLMSettings) domain.LLMSettings {
	if cfg.APIKey != "" {
		return cfg
	}
	switch strings.ToLower(cfg.Provider) {
	case "gemini", "":
		if v := os.Getenv("GEMINI_API_KEY"); v != "" {
			cfg.APIKey = v
		}
	case "openai":
		if v := os.Getenv("OPENAI_API_KEY"); v != "" {
			cfg.APIKey = v
		}
	case "anthropic":
		if v := os.Getenv("ANTHROPIC_API_KEY"); v != "" {
			cfg.APIKey = v
		}
	}
	return cfg
}

func matchCategoryByName(cats []domain.Category, suggestion string) string {
	suggestion = strings.TrimSpace(suggestion)
	if suggestion != "" {
		for _, c := range cats {
			if strings.EqualFold(c.Name, suggestion) || strings.EqualFold(c.ID, suggestion) {
				return c.ID
			}
		}
		for _, c := range cats {
			if strings.Contains(strings.ToLower(c.Name), strings.ToLower(suggestion)) ||
				strings.Contains(strings.ToLower(suggestion), strings.ToLower(c.Name)) {
				return c.ID
			}
		}
	}
	for _, c := range cats {
		if c.ID == "cat_other" || c.Name == "其他" {
			return c.ID
		}
	}
	if len(cats) > 0 {
		return cats[len(cats)-1].ID
	}
	return ""
}

func parseFlexibleTime(raw string, loc *time.Location, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	if loc == nil {
		loc = time.UTC
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006/01/02 15:04:05",
		"2006/01/02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if layout == time.RFC3339 || layout == time.RFC3339Nano {
			if t, err := time.Parse(layout, raw); err == nil {
				return t.UTC()
			}
		} else {
			if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
				return t.UTC()
			}
		}
	}
	return fallback
}

func loadLocation(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

func appLabel(app string) string {
	if app == "" {
		return "Push"
	}
	return app
}

func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "…"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func checkEmailWhitelist(cfg domain.EmailSettings, from, subject string) (bool, string) {
	if len(cfg.SenderWhitelist) > 0 {
		fromLower := strings.ToLower(from)
		matched := false
		for _, allowed := range cfg.SenderWhitelist {
			allowed = strings.TrimSpace(strings.ToLower(allowed))
			if allowed != "" && strings.Contains(fromLower, allowed) {
				matched = true
				break
			}
		}
		if !matched {
			return true, "寄件人唔在白名單內 (" + from + ")"
		}
	}
	if len(cfg.SubjectKeywords) > 0 {
		subjLower := strings.ToLower(subject)
		matched := false
		for _, kw := range cfg.SubjectKeywords {
			kw = strings.TrimSpace(strings.ToLower(kw))
			if kw != "" && strings.Contains(subjLower, kw) {
				matched = true
				break
			}
		}
		if !matched {
			return true, "主旨未包含指定關鍵字"
		}
	}
	return false, ""
}

var htmlNoiseBlockRe = regexp.MustCompile(`(?is)<(style|script|head)[^>]*>.*?</(style|script|head)>`)

func stripHTMLTags(htmlStr string) string {
	cleaned := htmlNoiseBlockRe.ReplaceAllString(htmlStr, " ")
	var b strings.Builder
	inTag := false
	for _, r := range cleaned {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
			b.WriteRune(' ')
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	unescaped := html.UnescapeString(b.String())
	fields := strings.Fields(unescaped)
	out := strings.Join(fields, " ")
	runes := []rune(out)
	if len(runes) > 8000 {
		return string(runes[:8000])
	}
	return out
}

// IsNotFound checks for store ErrNotFound.
func IsNotFound(err error) bool {
	return errors.Is(err, db.ErrNotFound)
}

func normalizeMerchantKey(s string) string {
	r := strings.NewReplacer(" ", "", "\t", "", "-", "", "_", "", ".", "", "'", "", "・", "", "　", "")
	return strings.ToLower(r.Replace(strings.TrimSpace(s)))
}

func merchantsFuzzyMatch(a, b string) bool {
	na := normalizeMerchantKey(a)
	nb := normalizeMerchantKey(b)
	if na == "" || nb == "" {
		return true
	}
	return na == nb || strings.Contains(na, nb) || strings.Contains(nb, na)
}

type budgetAlertState struct {
	CycleKey        string `json:"cycle_key"`
	WarnedThreshold bool   `json:"warned_threshold"`
	WarnedExceeded  bool   `json:"warned_exceeded"`
}

func (p *Pipeline) checkBudgetAlert(ctx context.Context, general domain.GeneralSettings, tx *domain.Transaction) {
	if tx == nil || domain.NormalizeTxType(tx.TxType) != domain.TxTypeExpense || general.MonthlyBudget <= 0 {
		return
	}
	summary, err := p.store.GetDashboardForPeriod(ctx, "month", "")
	if err != nil || summary == nil {
		return
	}
	pct := (summary.TotalAmount / general.MonthlyBudget) * 100
	var state budgetAlertState
	_ = p.store.GetSetting(ctx, "budget_alert_state", &state)
	cycleKey := summary.PeriodStart
	if cycleKey == "" {
		cycleKey = summary.Month
	}
	if state.CycleKey != cycleKey {
		state = budgetAlertState{CycleKey: cycleKey}
	}

	currency := general.DefaultCurrency
	if currency == "" {
		currency = "USD"
	}

	if pct >= 100 && !state.WarnedExceeded {
		state.WarnedExceeded = true
		state.WarnedThreshold = true
		_ = p.store.SaveSetting(ctx, "budget_alert_state", state)
		over := summary.TotalAmount - general.MonthlyBudget
		p.notify(notify.NotificationEvent{
			Type:        notify.EventBudgetAlert,
			Title:       fmt.Sprintf("🚨 本月預算已超支（%.0f%%）", pct),
			Message:     fmt.Sprintf("💰 已用：%s / %s %s\n🔺 超支：%s %s\n📅 週期：%s", domain.FormatAmount(summary.TotalAmount, currency), domain.FormatAmount(general.MonthlyBudget, currency), currency, domain.FormatAmount(over, currency), currency, summary.Label),
			Transaction: tx,
		})
		return
	}
	if general.BudgetAlertThreshold > 0 && pct >= float64(general.BudgetAlertThreshold) && !state.WarnedThreshold {
		state.WarnedThreshold = true
		_ = p.store.SaveSetting(ctx, "budget_alert_state", state)
		p.notify(notify.NotificationEvent{
			Type:        notify.EventBudgetAlert,
			Title:       fmt.Sprintf("⚠️ 本月預算已達警戒線（%.0f%%）", pct),
			Message:     fmt.Sprintf("💰 已用：%s / %s %s\n🎯 警戒線：%d%%\n📅 週期：%s", domain.FormatAmount(summary.TotalAmount, currency), domain.FormatAmount(general.MonthlyBudget, currency), currency, general.BudgetAlertThreshold, summary.Label),
			Transaction: tx,
		})
	}
}

func sourceLabel(src string) string {
	switch strings.ToLower(strings.TrimSpace(src)) {
	case "push":
		return "推播"
	case "email":
		return "電郵"
	case "telegram":
		return "Telegram"
	case "manual":
		return "手動"
	case "csv":
		return "CSV"
	case "recurring":
		return "固定帳單"
	default:
		if src == "" {
			return "系統"
		}
		return src
	}
}

func txTypeTitlePrefix(txType string) string {
	switch domain.NormalizeTxType(txType) {
	case domain.TxTypeIncome:
		return "💰 已記收入"
	case domain.TxTypeRefund:
		return "↩️ 已記退款"
	case domain.TxTypeTransfer:
		return "🔄 已記轉帳"
	default:
		return "💸 已記帳"
	}
}

func formatTransactionNotifyBody(tx *domain.Transaction, loc *time.Location, source string) string {
	catIcon := strings.TrimSpace(tx.CategoryIcon)
	if catIcon == "" {
		catIcon = "🏷️"
	}
	catName := strings.TrimSpace(tx.CategoryName)
	if catName == "" {
		catName = "未分類"
	}
	lines := []string{fmt.Sprintf("%s 分類：%s", catIcon, catName)}
	if pm := strings.TrimSpace(tx.PaymentMethod); pm != "" {
		lines = append(lines, "💳 付款："+pm)
	}
	if branch := strings.TrimSpace(tx.Branch); branch != "" {
		lines = append(lines, "📍 分店："+branch)
	}
	if len(tx.Tags) > 0 {
		tags := make([]string, 0, len(tx.Tags))
		for _, t := range tx.Tags {
			if s := strings.TrimSpace(t); s != "" {
				tags = append(tags, "#"+s)
			}
		}
		if len(tags) > 0 {
			lines = append(lines, "🔖 標籤："+strings.Join(tags, " "))
		}
	}
	if loc != nil && !tx.OccurredAt.IsZero() {
		lines = append(lines, "🕒 時間："+tx.OccurredAt.In(loc).Format("01/02 15:04"))
	}
	if source != "" {
		lines = append(lines, "📱 來源："+sourceLabel(source))
	}
	return strings.Join(lines, "\n")
}
