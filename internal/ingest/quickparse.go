package ingest

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

// QuickParseResult holds structured fields parsed from a natural language expense note.
type QuickParseResult struct {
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
	amountRegex       = regexp.MustCompile(`(?i)(?:([¥￥$]|JPY|HKD|USD)\s*)?([0-9０-９][0-9０-９,]*(?:\.[0-9０-９]+)?)\s*(円|蚊|JPY|HKD|USD)?`)
	paymentHints      = []struct {
		Keywords []string
		Method   string
	}{
		{Keywords: []string{"paypay", "ペイペイ"}, Method: "PayPay"},
		{Keywords: []string{"suica", "pasmo", "icoca", "ic"}, Method: "Suica / IC"},
		{Keywords: []string{"apple pay", "applepay"}, Method: "Apple Pay"},
		{Keywords: []string{"credit", "card", "visa", "master", "amex", "jcb", "rakuten", "smbc", "信用卡", "卡"}, Method: "Credit Card"},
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
		defaultCurrency = "JPY"
	}

	llmCfg := applyLLMEnvFallback(settings.LLM)
	if provider, err := p.llmFactory(llmCfg); err == nil {
		catNames := make([]string, 0, len(cats))
		for _, c := range cats {
			catNames = append(catNames, c.Name)
		}
		res, extractErr := provider.ExtractExpense(ctx, llm.ExtractRequest{
			Source:             "manual_nl",
			AppName:            "QuickAdd",
			RawText:            text,
			ReceivedAt:         now,
			DefaultCurrency:    defaultCurrency,
			Timezone:           settings.General.Timezone,
			Categories:         catNames,
			PaymentMethods:     settings.General.PaymentMethods,
			CustomInstructions: llmCfg.CustomInstructions,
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
		return nil, fmt.Errorf("未偵測到有效金額，請試下例如：「拉麵 1200 PayPay」")
	}
	if source == "" {
		source = "manual"
	}

	settings, _ := p.store.GetAllSettings(ctx)
	loc := loadLocation(settings.General.Timezone)
	occ := parseFlexibleTime(parsed.OccurredAt, loc, time.Now().UTC())

	tx := &domain.Transaction{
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
		currency = "JPY"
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
		case prefix == "HKD" || suffix == "HKD" || suffix == "蚊" || prefix == "$":
			if suffix == "HKD" || prefix == "HKD" || suffix == "蚊" {
				currency = "HKD"
			}
		case prefix == "USD" || suffix == "USD":
			currency = "USD"
		case prefix == "¥" || prefix == "￥" || prefix == "JPY" || suffix == "JPY" || suffix == "円":
			currency = "JPY"
		}
		cleaned = strings.TrimSpace(normalized[:loc[0]] + " " + normalized[loc[1]:])
	}

	// Detect payment method from user-configured methods first, then built-in hints
	paymentMethod := ""
	lowerCleaned := strings.ToLower(cleaned)
	for _, pm := range general.PaymentMethods {
		pmTrim := strings.TrimSpace(pm)
		if pmTrim != "" && strings.Contains(lowerCleaned, strings.ToLower(pmTrim)) {
			paymentMethod = pmTrim
			cleaned = removeCaseInsensitive(cleaned, pmTrim)
			break
		}
	}
	if paymentMethod == "" {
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
