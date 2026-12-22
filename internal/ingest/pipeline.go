package ingest

import (
	"context"
	"encoding/json"
	"fmt"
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

	// 3.5 Zero-digit gate: skip calling LLM when there is no numeric amount anywhere in the notification
	if !containsDigit(in.CombinedText) {
		ev.Status = domain.EventStatusSkipped
		ev.SkipReason = "通知不含金額數字，已自動略過"
		_ = p.store.UpdateRawEvent(ctx, ev)
		p.notify(notify.NotificationEvent{
			Type:     notify.EventSkipped,
			Title:    "⏭️ 通知已略過（無金額數字）",
			Message:  fmt.Sprintf("📱 來源：%s\n📝 內容：%s", appLabel(in.AppOrSender), truncate(in.CombinedText, 120)),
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
	ev.LLMProvider = provider.Name()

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

	// 7. Categorize & normalize (rule priority > LLM suggestion > historical merchant default > fallback "其他")
	// Running rules before dedup/reconcile ensures merchant renames and tx_type overrides match accurately.
	occurredAt := parseFlexibleTime(res.OccurredAt, loc, receivedAt)
	currency := strings.ToUpper(strings.TrimSpace(res.Currency))
	if currency == "" {
		currency = settings.General.DefaultCurrency
		if currency == "" {
			currency = "USD"
		}
	}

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

	// Fallback to historical merchant default category if still unclassified ("cat_other" or empty).
	if (categoryID == "" || categoryID == "cat_other") && merchant != "" {
		if histDefaults, err := p.store.FindLatestMerchantDefaults(ctx); err == nil && len(histDefaults) > 0 {
			normKey := func(s string) string {
				return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
			}
			if branch != "" {
				if def, ok := histDefaults[normKey(merchant+" "+branch)]; ok && def.CategoryID != "" {
					categoryID = def.CategoryID
				}
			}
			if categoryID == "" || categoryID == "cat_other" {
				if def, ok := histDefaults[normKey(merchant)]; ok && def.CategoryID != "" {
					categoryID = def.CategoryID
				}
			}
		}
	}

	// 8. Cross-source reconciliation & fuzzy duplicate detection
	var dupTx *domain.Transaction
	if candidates, err := p.store.FindTransactionsInWindow(ctx, finalTxType, res.Amount, currency, occurredAt, pushWindow); err == nil && len(candidates) > 0 {
		for i := range candidates {
			c := candidates[i]
			if settings.Dedup.EnableFuzzyMerchant && merchant != "" && strings.TrimSpace(c.Merchant) != "" {
				if !merchantsFuzzyMatch(merchant, c.Merchant) {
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
				Title:       fmt.Sprintf("🔗 自動對數成功｜%s · %s %s", merchantWithBranch(dupTx.Merchant, dupTx.Branch), domain.FormatAmount(dupTx.Amount, dupTx.Currency), dupTx.Currency),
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
			Title:       fmt.Sprintf("🔁 重覆消費已略過｜%s · %s %s", merchantWithBranch(dupTx.Merchant, dupTx.Branch), domain.FormatAmount(dupTx.Amount, dupTx.Currency), dupTx.Currency),
			Message:     fmt.Sprintf("🕒 原交易時間：%s", dupTx.OccurredAt.In(loc).Format("01/02 15:04")),
			Transaction: dupTx,
			RawEvent:    ev,
		})
		return &PushResult{Event: ev, Transaction: dupTx}, nil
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
		Title:       fmt.Sprintf("%s｜%s · %s %s", txTypeTitlePrefix(tx.TxType), merchantWithBranch(tx.Merchant, tx.Branch), domain.FormatAmount(tx.Amount, tx.Currency), tx.Currency),
		Message:     formatTransactionNotifyBody(tx, loc, in.Source),
		Transaction: tx,
		RawEvent:    ev,
	})
	p.checkBudgetAlert(ctx, settings.General, tx)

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
