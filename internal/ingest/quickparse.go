package ingest

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

// QuickParseResult holds structured fields parsed from a natural language expense note.
type QuickParseResult struct {
	TxType        string  `json:"tx_type"`
	Amount        float64 `json:"amount"`
	Currency      string  `json:"currency"`
	Merchant      string  `json:"merchant"`
	CategoryID    string  `json:"category_id"`
	PaymentMethod string  `json:"payment_method"`
	OccurredAt    string  `json:"occurred_at"`
	Confidence    float64 `json:"confidence"`
	Reason        string  `json:"reason"`
	UsedLLM       bool    `json:"used_llm"`
}

var (
	amountRegex = regexp.MustCompile(`(?i)(?:([¥￥$€£₩]|JPY|HKD|USD|TWD|EUR|GBP|CNY|RMB|SGD|AUD|CAD|KRW)\s*)?([0-9０-９][0-9０-９,]*(?:\.[0-9０-９]+)?)\s*(円|蚊|元|塊|圓|JPY|HKD|USD|TWD|EUR|GBP|CNY|RMB|SGD|AUD|CAD|KRW)?`)
	paymentHints = []struct {
		Keywords []string
		Method   string
	}{
		{Keywords: []string{"paypay", "ペイペイ"}, Method: "PayPay"},
		{Keywords: []string{"suica", "pasmo", "icoca"}, Method: "Suica / IC"},
		{Keywords: []string{"fps", "轉數快"}, Method: "FPS 轉數快"},
		{Keywords: []string{"octopus", "八達通"}, Method: "Octopus 八達通"},
		{Keywords: []string{"payme"}, Method: "PayMe"},
		{Keywords: []string{"alipayhk", "alipay", "支付寶"}, Method: "AlipayHK"},
		{Keywords: []string{"line pay", "linepay"}, Method: "LINE Pay"},
		{Keywords: []string{"街口支付", "街口"}, Method: "街口支付"},
		{Keywords: []string{"悠遊卡", "easycard"}, Method: "悠遊卡"},
		{Keywords: []string{"apple pay", "applepay"}, Method: "Apple Pay"},
		{Keywords: []string{"google pay", "googlepay"}, Method: "Google Pay"},
		{Keywords: []string{"debit"}, Method: "Debit Card"},
		{Keywords: []string{"credit", "card", "visa", "master", "amex", "jcb", "rakuten", "smbc", "信用卡", "卡"}, Method: "Credit Card"},
		{Keywords: []string{"bank transfer", "銀行轉帳"}, Method: "Bank Transfer"},
		{Keywords: []string{"cash", "現金", "現兜"}, Method: "Cash"},
	}
	categoryKeywordHints = []struct {
		Keywords   []string
		CategoryID string
	}{
		{Keywords: []string{"拉麵", "ラーメン", "吉野家", "午餐", "晚餐", "早餐", "食飯", "餐廳", "cafe", "咖啡", "starbucks", "麥當勞", "壽司", "居酒屋"}, CategoryID: "cat_food"},
		{Keywords: []string{"便利店", "7-11", "7-eleven", "lawson", "familymart", "セブン", "ローソン", "ファミリー"}, CategoryID: "cat_konbini"},
		{Keywords: []string{"jr", "地鐵", "電車", "巴士", "的士", "taxi", "uber", "交通", "suica", "車費"}, CategoryID: "cat_transport"},
		{Keywords: []string{"amazon", "uniqlo", "購物", "買衫", "網購"}, CategoryID: "cat_shopping"},
		{Keywords: []string{"電影", "戲飛", "game", "遊戲", "netflix", "spotify", "娛樂"}, CategoryID: "cat_entertainment"},
		{Keywords: []string{"藥妝", "日用品", "超市", "donki", "aeon", "業務スーパー"}, CategoryID: "cat_daily"},
		{Keywords: []string{"診所", "醫院", "藥房", "睇醫生", "醫療"}, CategoryID: "cat_medical"},
		{Keywords: []string{"電費", "水費", "煤氣", "租金", "上網", "電話費"}, CategoryID: "cat_utilities"},
	}
)

// ParseNaturalText parses a short user phrase (e.g. "頭先吉野家 650 PayPay") into structured fields.
func (p *Pipeline) ParseNaturalText(ctx context.Context, text string) (*QuickParseResult, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("text is required")
	}

	settings, err := p.store.GetAllSettings(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := p.store.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := p.store.ListRules(ctx)
	if err != nil {
		return nil, err
	}

	loc := loadLocation(settings.General.Timezone)
	now := time.Now().In(loc)
	defaultCurrency := settings.General.DefaultCurrency
	if defaultCurrency == "" {
		defaultCurrency = "USD"
	}

	llmCfg := applyLLMEnvFallback(settings.LLM)
	if provider, err := p.llmFactory(llmCfg); err == nil {
		catNames := make([]string, 0, len(cats))
		for _, c := range cats {
			catNames = append(catNames, c.Name)
		}
		res, extractErr := provider.ExtractExpense(ctx, llm.ExtractRequest{
			Source:               "manual_nl",
			AppName:              "QuickAdd",
			RawText:              text,
			ReceivedAt:           now,
			DefaultCurrency:      defaultCurrency,
			Timezone:             settings.General.Timezone,
			Categories:           catNames,
			PaymentMethods:       settings.General.PaymentMethods,
			CustomInstructions:   llmCfg.CustomInstructions,
			SystemPromptOverride: llmCfg.ExtractionSystemPrompt,
		})
		if extractErr == nil && res != nil && res.Amount > 0 {
			currency := strings.ToUpper(strings.TrimSpace(res.Currency))
			if currency == "" {
				currency = defaultCurrency
			}
			merchant := strings.TrimSpace(res.Merchant)
			catID := matchCategoryByName(cats, res.CategorySuggestion)
			pm := strings.TrimSpace(res.PaymentMethod)
			if ruleCatID, rulePM, ok := EvaluateCategorizeRules(rules, "all", merchant, text); ok {
				if ruleCatID != "" {
					catID = ruleCatID
				}
				if rulePM != "" {
					pm = rulePM
				}
			}
			occ := parseFlexibleTime(res.OccurredAt, loc, now.UTC())
			return &QuickParseResult{
				TxType:        domain.NormalizeTxType(res.TxType),
				Amount:        res.Amount,
				Currency:      currency,
				Merchant:      merchant,
				CategoryID:    catID,
				PaymentMethod: pm,
				OccurredAt:    occ.Format(time.RFC3339),
				Confidence:    res.Confidence,
				Reason:        res.Reason,
				UsedLLM:       true,
			}, nil
		}
	}

	return parseNaturalTextFallback(text, settings.General, cats, rules, now), nil
}

// RecordNaturalText parses a quick expense message and stores a Transaction immediately.
func (p *Pipeline) RecordNaturalText(ctx context.Context, text, source string) (*domain.Transaction, error) {
	parsed, err := p.ParseNaturalText(ctx, text)
	if err != nil {
		return nil, err
	}
	if parsed.Amount <= 0 {
		return nil, fmt.Errorf("未偵測到有效金額，請試下例如：「午餐 85 Credit Card」")
	}
	if source == "" {
		source = "manual"
	}

	settings, _ := p.store.GetAllSettings(ctx)
	loc := loadLocation(settings.General.Timezone)
	occ := parseFlexibleTime(parsed.OccurredAt, loc, time.Now().UTC())

	tx := &domain.Transaction{
		TxType:        domain.NormalizeTxType(parsed.TxType),
		Amount:        parsed.Amount,
		Currency:      parsed.Currency,
		Merchant:      parsed.Merchant,
		CategoryID:    parsed.CategoryID,
		PaymentMethod: parsed.PaymentMethod,
		OccurredAt:    occ,
		Source:        source,
		Note:          "",
	}
	if tx.Merchant == "" {
		tx.Merchant = text
	}
	if err := p.store.CreateTransaction(ctx, tx); err != nil {
		return nil, err
	}

	if source != "telegram" {
		p.notify(notify.NotificationEvent{
			Type:        notify.EventExpenseRecorded,
			Title:       fmt.Sprintf("💸 已記帳 (%s)：%s %.0f %s", source, tx.Merchant, tx.Amount, tx.Currency),
			Message:     fmt.Sprintf("分類：%s %s\n付款：%s", tx.CategoryIcon, tx.CategoryName, tx.PaymentMethod),
			Transaction: tx,
		})
	}
	return tx, nil
}

func parseNaturalTextFallback(
	text string,
	general domain.GeneralSettings,
	cats []domain.Category,
	rules []domain.Rule,
	now time.Time,
) *QuickParseResult {
	currency := general.DefaultCurrency
	if currency == "" {
		currency = "USD"
	}

	normalized := normalizeFullWidthDigits(text)
	var amount float64
	cleaned := normalized

	if loc := amountRegex.FindStringSubmatchIndex(normalized); loc != nil {
		prefix := strings.ToUpper(strings.TrimSpace(submatch(normalized, loc, 1)))
		numStr := strings.ReplaceAll(submatch(normalized, loc, 2), ",", "")
		suffix := strings.ToUpper(strings.TrimSpace(submatch(normalized, loc, 3)))

		if v, err := strconv.ParseFloat(numStr, 64); err == nil {
			amount = v
		}
		switch {
		case suffix != "" && suffix != "円" && suffix != "蚊" && suffix != "元" && suffix != "塊" && suffix != "圓":
			if suffix == "RMB" {
				currency = "CNY"
			} else {
				currency = suffix
			}
		case prefix != "" && prefix != "$" && prefix != "¥" && prefix != "￥" && prefix != "€" && prefix != "£" && prefix != "₩":
			if prefix == "RMB" {
				currency = "CNY"
			} else {
				currency = prefix
			}
		case suffix == "蚊":
			currency = "HKD"
		case suffix == "円" || prefix == "￥":
			currency = "JPY"
		case prefix == "€":
			currency = "EUR"
		case prefix == "£":
			currency = "GBP"
		case prefix == "₩":
			currency = "KRW"
		}
		cleaned = strings.TrimSpace(normalized[:loc[0]] + " " + normalized[loc[1]:])
	}

	// Detect transaction type from keywords
	txType := detectTxType(normalized)

	// Detect payment method from user-configured methods (longest match first), then built-in hints
	paymentMethod := ""
	lowerCleaned := strings.ToLower(cleaned)
	sortedMethods := append([]string(nil), general.PaymentMethods...)
	sort.Slice(sortedMethods, func(i, j int) bool {
		return len(sortedMethods[i]) > len(sortedMethods[j])
	})
	for _, pm := range sortedMethods {
		pmTrim := strings.TrimSpace(pm)
		if pmTrim != "" && strings.Contains(lowerCleaned, strings.ToLower(pmTrim)) {
			paymentMethod = pmTrim
			cleaned = removeCaseInsensitive(cleaned, pmTrim)
			break
		}
	}
	if paymentMethod == "" {
		lowerCleaned = strings.ToLower(cleaned)
		for _, hint := range paymentHints {
			for _, kw := range hint.Keywords {
				if strings.Contains(lowerCleaned, kw) {
					paymentMethod = hint.Method
					cleaned = removeCaseInsensitive(cleaned, kw)
					break
				}
			}
			if paymentMethod != "" {
				break
			}
		}
	}

	// Remove common filler words from merchant name
	for _, filler := range []string{"頭先", "剛剛", "剛才", "尋日", "昨日", "今日", "用左", "用了", "俾左", "比左", "買左", "食左"} {
		cleaned = strings.ReplaceAll(cleaned, filler, " ")
	}
	merchant := strings.Join(strings.Fields(cleaned), " ")

	// Determine category: user rules > keyword hints > "其他"
	catID := matchCategoryByName(cats, "其他")
	if ruleCatID, rulePM, ok := EvaluateCategorizeRules(rules, "all", merchant, text); ok {
		if ruleCatID != "" {
			catID = ruleCatID
		}
		if rulePM != "" && paymentMethod == "" {
			paymentMethod = rulePM
		}
	} else {
		lowerAll := strings.ToLower(text)
		for _, h := range categoryKeywordHints {
			matched := false
			for _, kw := range h.Keywords {
				if strings.Contains(lowerAll, kw) {
					catID = h.CategoryID
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
	}

	occurred := now
	if strings.Contains(text, "尋日") || strings.Contains(text, "昨日") {
		occurred = now.AddDate(0, 0, -1)
	}

	return &QuickParseResult{
		TxType:        txType,
		Amount:        amount,
		Currency:      currency,
		Merchant:      merchant,
		CategoryID:    catID,
		PaymentMethod: paymentMethod,
		OccurredAt:    occurred.UTC().Format(time.RFC3339),
		Confidence:    0.8,
		Reason:        "本地關鍵字規則快速解析",
		UsedLLM:       false,
	}
}

func detectTxType(text string) string {
	lower := strings.ToLower(text)
	for _, kw := range []string{"退款", "退錢", "返金", "refund", "cashback"} {
		if strings.Contains(lower, kw) {
			return domain.TxTypeRefund
		}
	}
	for _, kw := range []string{"收入", "出糧", "人工", "薪水", "薪金", "給与", "收款", "入帳", "salary", "income", "bonus"} {
		if strings.Contains(lower, kw) {
			return domain.TxTypeIncome
		}
	}
	for _, kw := range []string{"轉帳", "轉數", "振込", "還卡數", "transfer"} {
		if strings.Contains(lower, kw) {
			return domain.TxTypeTransfer
		}
	}
	return domain.TxTypeExpense
}

func normalizeFullWidthDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '０' && r <= '９' {
			b.WriteRune('0' + (r - '０'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func submatch(s string, loc []int, group int) string {
	start, end := loc[group*2], loc[group*2+1]
	if start < 0 || end < 0 {
		return ""
	}
	return s[start:end]
}

func removeCaseInsensitive(s, sub string) string {
	idx := strings.Index(strings.ToLower(s), strings.ToLower(sub))
	if idx < 0 {
		return s
	}
	return s[:idx] + " " + s[idx+len(sub):]
}
