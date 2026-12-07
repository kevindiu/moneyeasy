package report

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
)

// DefaultReportTemplate is the default editable template for daily/weekly/monthly report messages.
const DefaultReportTemplate = `💰 總支出：{{total_amount}} {{currency}}（共 {{transaction_count}} 筆）
{{budget_line}}
{{pace_line}}
{{income_line}}
{{refund_line}}
{{delta_line}}

{{top_categories_block}}

{{top_transactions_block}}

{{payment_methods_block}}

{{top_tags_block}}

{{top_merchants_block}}

{{ai_summary_block}}`

type MerchantSpend struct {
	Merchant    string  `json:"merchant"`
	TotalAmount float64 `json:"total_amount"`
	Count       int     `json:"count"`
}

type PaymentMethodSpend struct {
	PaymentMethod string  `json:"payment_method"`
	TotalAmount   float64 `json:"total_amount"`
	Count         int     `json:"count"`
}

type TagSpend struct {
	Tag         string  `json:"tag"`
	TotalAmount float64 `json:"total_amount"`
	Count       int     `json:"count"`
}

// GenerateOptions configures period, custom date range, and optional filters for a report.
type GenerateOptions struct {
	Period            string   // daily, weekly, monthly, custom
	FromDate          string   // YYYY-MM-DD (optional custom range start)
	ToDate            string   // YYYY-MM-DD (optional custom range end, inclusive)
	Tag               string   // optional tag filter
	PaymentMethod     string   // optional payment method filter
	ExcludeCategories []string // optional excluded category IDs
	UseAI             bool
	Now               time.Time
}

type ReportData struct {
	Period           string                 `json:"period"`
	Label            string                 `json:"label"`
	Start            time.Time              `json:"start"`
	End              time.Time              `json:"end"`
	Currency         string                 `json:"currency"`
	TotalAmount      float64                `json:"total_amount"`
	TotalIncome      float64                `json:"total_income"`
	TotalRefund      float64                `json:"total_refund"`
	PrevTotalAmount  float64                `json:"prev_total_amount"`
	DeltaPercent     float64                `json:"delta_percent"`
	TransactionCount int                    `json:"transaction_count"`
	DailyAverage     float64                `json:"daily_average"`
	ProjectedSpend   float64                `json:"projected_spend,omitempty"`
	MonthlyBudget    float64                `json:"monthly_budget,omitempty"`
	TopCategories    []domain.CategorySpend `json:"top_categories"`
	TopMerchants     []MerchantSpend        `json:"top_merchants"`
	TopTransactions  []domain.Transaction   `json:"top_transactions,omitempty"`
	PaymentMethods   []PaymentMethodSpend   `json:"payment_methods,omitempty"`
	TopTags          []TagSpend             `json:"top_tags,omitempty"`
	AISummary        string                 `json:"ai_summary,omitempty"`
	Title            string                 `json:"title"`
	Message          string                 `json:"message"`
}

type LLMFactory func(cfg domain.LLMSettings) (llm.Provider, error)

// Generate computes spending statistics and optional AI commentary for daily, weekly, or monthly periods.
func Generate(ctx context.Context, store *db.Store, llmFactory LLMFactory, period string, useAI bool, now time.Time) (*ReportData, error) {
	return GenerateWithOptions(ctx, store, llmFactory, GenerateOptions{
		Period: period,
		UseAI:  useAI,
		Now:    now,
	})
}

// GenerateWithOptions computes spending statistics with custom date range and filter support.
func GenerateWithOptions(ctx context.Context, store *db.Store, llmFactory LLMFactory, opts GenerateOptions) (*ReportData, error) {
	settings, err := store.GetAllSettings(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := store.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	catMap := make(map[string]domain.Category, len(cats))
	for _, c := range cats {
		catMap[c.ID] = c
	}

	loc := time.UTC
	if settings.General.Timezone != "" {
		if l, err := time.LoadLocation(settings.General.Timezone); err == nil {
			loc = l
		}
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	localNow := now.In(loc)

	currency := settings.General.DefaultCurrency
	if currency == "" {
		currency = "USD"
	}
	billingStartDay := settings.General.BillingCycleStartDay
	if billingStartDay < 1 || billingStartDay > 28 {
		billingStartDay = 1
	}

	period := strings.ToLower(strings.TrimSpace(opts.Period))
	if period == "" {
		period = "daily"
	}

	var start, end, prevStart, prevEnd time.Time
	var label, titlePrefix string
	var totalCycleDays int

	if strings.TrimSpace(opts.FromDate) != "" && strings.TrimSpace(opts.ToDate) != "" {
		fromT, err1 := time.ParseInLocation("2006-01-02", strings.TrimSpace(opts.FromDate), loc)
		toT, err2 := time.ParseInLocation("2006-01-02", strings.TrimSpace(opts.ToDate), loc)
		if err1 != nil || err2 != nil || toT.Before(fromT) {
			return nil, fmt.Errorf("invalid custom date range: %s ~ %s", opts.FromDate, opts.ToDate)
		}
		period = "custom"
		start = fromT
		end = toT.AddDate(0, 0, 1)
		dur := end.Sub(start)
		prevStart = start.Add(-dur)
		prevEnd = start
		label = fmt.Sprintf("%s – %s", fromT.Format("2006-01-02"), toT.Format("2006-01-02"))
		titlePrefix = "📊 自訂報告"
		totalCycleDays = int(math.Round(dur.Hours() / 24))
	} else {
		start, end, prevStart, prevEnd, label, titlePrefix, totalCycleDays = periodBounds(period, localNow, billingStartDay)
	}

	rawTxs, err := store.ListTransactionsInRange(ctx, start, end)
	if err != nil {
		return nil, err
	}
	rawPrevTxs, err := store.ListTransactionsInRange(ctx, prevStart, prevEnd)
	if err != nil {
		return nil, err
	}

	txs := filterTransactions(rawTxs, opts)
	prevTxs := filterTransactions(rawPrevTxs, opts)

	var total, totalIncome, totalRefund, prevTotal float64
	for _, t := range prevTxs {
		switch domain.NormalizeTxType(t.TxType) {
		case domain.TxTypeExpense:
			prevTotal += t.Amount
		case domain.TxTypeRefund:
			prevTotal -= t.Amount
		}
	}

	catTotals := make(map[string]*domain.CategorySpend)
	merchantTotals := make(map[string]*MerchantSpend)
	pmTotals := make(map[string]*PaymentMethodSpend)
	tagTotals := make(map[string]*TagSpend)
	expenseTxs := make([]domain.Transaction, 0)
	spendTxCount := 0

	for _, t := range txs {
		txType := domain.NormalizeTxType(t.TxType)
		switch txType {
		case domain.TxTypeIncome:
			totalIncome += t.Amount
			continue
		case domain.TxTypeTransfer:
			continue
		}

		spendTxCount++
		delta := t.Amount
		if txType == domain.TxTypeRefund {
			totalRefund += t.Amount
			delta = -t.Amount
		}
		total += delta

		cid := t.CategoryID
		if cid == "" {
			cid = "cat_other"
		}
		cs, ok := catTotals[cid]
		if !ok {
			cat := catMap[cid]
			if cat.Name == "" {
				cat.Name = "未分類"
				cat.Icon = "📦"
			}
			cs = &domain.CategorySpend{
				CategoryID:    cid,
				CategoryName:  cat.Name,
				CategoryIcon:  cat.Icon,
				CategoryColor: cat.Color,
				BudgetMonthly: cat.BudgetMonthly,
			}
			catTotals[cid] = cs
		}
		cs.TotalAmount += delta
		cs.Count++

		if txType == domain.TxTypeExpense {
			expenseTxs = append(expenseTxs, t)

			mName := strings.TrimSpace(t.Merchant)
			if mName == "" {
				mName = "未命名商戶"
			}
			ms, ok := merchantTotals[mName]
			if !ok {
				ms = &MerchantSpend{Merchant: mName}
				merchantTotals[mName] = ms
			}
			ms.TotalAmount += t.Amount
			ms.Count++

			pmName := strings.TrimSpace(t.PaymentMethod)
			if pmName == "" {
				pmName = "未指定"
			}
			ps, ok := pmTotals[pmName]
			if !ok {
				ps = &PaymentMethodSpend{PaymentMethod: pmName}
				pmTotals[pmName] = ps
			}
			ps.TotalAmount += t.Amount
			ps.Count++

			for _, rawTag := range t.Tags {
				tg := strings.TrimSpace(rawTag)
				if tg == "" {
					continue
				}
				ts, ok := tagTotals[tg]
				if !ok {
					ts = &TagSpend{Tag: tg}
					tagTotals[tg] = ts
				}
				ts.TotalAmount += t.Amount
				ts.Count++
			}
		}
	}

	topCats := make([]domain.CategorySpend, 0, len(catTotals))
	for _, cs := range catTotals {
		topCats = append(topCats, *cs)
	}
	sort.Slice(topCats, func(i, j int) bool {
		return topCats[i].TotalAmount > topCats[j].TotalAmount
	})

	topMerchants := make([]MerchantSpend, 0, len(merchantTotals))
	for _, ms := range merchantTotals {
		topMerchants = append(topMerchants, *ms)
	}
	sort.Slice(topMerchants, func(i, j int) bool {
		return topMerchants[i].TotalAmount > topMerchants[j].TotalAmount
	})
	if len(topMerchants) > 5 {
		topMerchants = topMerchants[:5]
	}

	sort.Slice(expenseTxs, func(i, j int) bool {
		return expenseTxs[i].Amount > expenseTxs[j].Amount
	})
	topTxs := expenseTxs
	if len(topTxs) > 3 {
		topTxs = topTxs[:3]
	}

	paymentMethods := make([]PaymentMethodSpend, 0, len(pmTotals))
	for _, ps := range pmTotals {
		paymentMethods = append(paymentMethods, *ps)
	}
	sort.Slice(paymentMethods, func(i, j int) bool {
		return paymentMethods[i].TotalAmount > paymentMethods[j].TotalAmount
	})

	topTags := make([]TagSpend, 0, len(tagTotals))
	for _, ts := range tagTotals {
		topTags = append(topTags, *ts)
	}
	sort.Slice(topTags, func(i, j int) bool {
		return topTags[i].TotalAmount > topTags[j].TotalAmount
	})
	if len(topTags) > 5 {
		topTags = topTags[:5]
	}

	elapsedDays := int(math.Round(end.Sub(start).Hours() / 24))
	if elapsedDays < 1 {
		elapsedDays = 1
	}
	dailyAvg := total / float64(elapsedDays)
	var projected float64
	if period == "monthly" && totalCycleDays > elapsedDays && total > 0 {
		projected = dailyAvg * float64(totalCycleDays)
	}

	var deltaPct float64
	if prevTotal > 0 {
		deltaPct = ((total - prevTotal) / prevTotal) * 100
	}

	// Append active filter summary to label if any filter is applied
	var filterNotes []string
	if strings.TrimSpace(opts.Tag) != "" {
		filterNotes = append(filterNotes, "#"+strings.TrimSpace(opts.Tag))
	}
	if strings.TrimSpace(opts.PaymentMethod) != "" {
		filterNotes = append(filterNotes, strings.TrimSpace(opts.PaymentMethod))
	}
	if len(opts.ExcludeCategories) > 0 {
		filterNotes = append(filterNotes, fmt.Sprintf("排除 %d 分類", len(opts.ExcludeCategories)))
	}
	if len(filterNotes) > 0 {
		label = fmt.Sprintf("%s · %s", label, strings.Join(filterNotes, " / "))
	}

	data := &ReportData{
		Period:           period,
		Label:            label,
		Start:            start,
		End:              end,
		Currency:         currency,
		TotalAmount:      total,
		TotalIncome:      totalIncome,
		TotalRefund:      totalRefund,
		PrevTotalAmount:  prevTotal,
		DeltaPercent:     deltaPct,
		TransactionCount: spendTxCount,
		DailyAverage:     dailyAvg,
		ProjectedSpend:   projected,
		MonthlyBudget:    settings.General.MonthlyBudget,
		TopCategories:    topCats,
		TopMerchants:     topMerchants,
		TopTransactions:  topTxs,
		PaymentMethods:   paymentMethods,
		TopTags:          topTags,
	}

	if opts.UseAI && len(txs) > 0 && llmFactory != nil {
		llmCfg := llm.ApplyEnvFallback(settings.LLM)
		if provider, err := llmFactory(llmCfg); err == nil {
			if summary, err := buildAICommentary(ctx, provider, data, llmCfg.ReportSystemPrompt); err == nil {
				data.AISummary = strings.TrimSpace(summary)
			}
		}
	}

	data.Title, data.Message = formatReportText(titlePrefix, data, loc, settings.Reports.Template)
	return data, nil
}

func filterTransactions(txs []domain.Transaction, opts GenerateOptions) []domain.Transaction {
	tagFilter := strings.ToLower(strings.TrimSpace(opts.Tag))
	pmFilter := strings.ToLower(strings.TrimSpace(opts.PaymentMethod))
	if tagFilter == "" && pmFilter == "" && len(opts.ExcludeCategories) == 0 {
		return txs
	}
	excludeSet := make(map[string]struct{}, len(opts.ExcludeCategories))
	for _, cid := range opts.ExcludeCategories {
		if trimmed := strings.TrimSpace(cid); trimmed != "" {
			excludeSet[trimmed] = struct{}{}
		}
	}
	out := make([]domain.Transaction, 0, len(txs))
	for _, t := range txs {
		if len(excludeSet) > 0 {
			if _, excluded := excludeSet[t.CategoryID]; excluded {
				continue
			}
		}
		if pmFilter != "" && !strings.Contains(strings.ToLower(t.PaymentMethod), pmFilter) {
			continue
		}
		if tagFilter != "" {
			matched := false
			for _, tg := range t.Tags {
				if strings.EqualFold(strings.TrimSpace(tg), tagFilter) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

func periodBounds(period string, localNow time.Time, billingStartDay int) (start, end, prevStart, prevEnd time.Time, label, titlePrefix string, totalCycleDays int) {
	loc := localNow.Location()
	todayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)

	switch strings.ToLower(period) {
	case "daily":
		start = todayStart
		end = todayStart.AddDate(0, 0, 1)
		prevStart = todayStart.AddDate(0, 0, -1)
		prevEnd = todayStart
		label = todayStart.Format("2006-01-02")
		titlePrefix = "📅 日報"
		totalCycleDays = 1
	case "weekly":
		end = todayStart.AddDate(0, 0, 1)
		start = todayStart.AddDate(0, 0, -6)
		prevEnd = start
		prevStart = start.AddDate(0, 0, -7)
		label = fmt.Sprintf("%s – %s", start.Format("01/02"), todayStart.Format("01/02"))
		titlePrefix = "📆 週報"
		totalCycleDays = 7
	default: // monthly
		if billingStartDay > 1 {
			if localNow.Day() == billingStartDay {
				// On cycle start day, report the just-completed cycle
				end = time.Date(todayStart.Year(), todayStart.Month(), billingStartDay, 0, 0, 0, 0, loc)
				start = end.AddDate(0, -1, 0)
				prevStart = start.AddDate(0, -1, 0)
				prevEnd = start
				label = fmt.Sprintf("%s – %s", start.Format("2006/01/02"), end.AddDate(0, 0, -1).Format("01/02"))
				totalCycleDays = int(math.Round(end.Sub(start).Hours() / 24))
			} else {
				var cycleStart time.Time
				if localNow.Day() > billingStartDay {
					cycleStart = time.Date(todayStart.Year(), todayStart.Month(), billingStartDay, 0, 0, 0, 0, loc)
				} else {
					cycleStart = time.Date(todayStart.Year(), todayStart.Month()-1, billingStartDay, 0, 0, 0, 0, loc)
				}
				cycleEnd := cycleStart.AddDate(0, 1, 0)
				start = cycleStart
				end = todayStart.AddDate(0, 0, 1)
				prevStart = cycleStart.AddDate(0, -1, 0)
				prevEnd = cycleStart
				label = fmt.Sprintf("%s – %s（本週期至今）", start.Format("2006/01/02"), todayStart.Format("01/02"))
				totalCycleDays = int(math.Round(cycleEnd.Sub(cycleStart).Hours() / 24))
			}
			titlePrefix = "📊 月報"
			return start, end, prevStart, prevEnd, label, titlePrefix, totalCycleDays
		}

		if localNow.Day() == 1 {
			prevMonth := todayStart.AddDate(0, -1, 0)
			start = time.Date(prevMonth.Year(), prevMonth.Month(), 1, 0, 0, 0, 0, loc)
			end = time.Date(todayStart.Year(), todayStart.Month(), 1, 0, 0, 0, 0, loc)
			prevStart = start.AddDate(0, -1, 0)
			prevEnd = start
			label = start.Format("2006-01")
			totalCycleDays = int(math.Round(end.Sub(start).Hours() / 24))
		} else {
			start = time.Date(todayStart.Year(), todayStart.Month(), 1, 0, 0, 0, 0, loc)
			end = todayStart.AddDate(0, 0, 1)
			cycleEnd := start.AddDate(0, 1, 0)
			prevStart = start.AddDate(0, -1, 0)
			prevEnd = start
			label = start.Format("2006-01") + "（本月至今）"
			totalCycleDays = int(math.Round(cycleEnd.Sub(start).Hours() / 24))
		}
		titlePrefix = "📊 月報"
	}
	return start, end, prevStart, prevEnd, label, titlePrefix, totalCycleDays
}

func renderProgressBar(pct float64, width int) string {
	if width <= 0 {
		width = 10
	}
	clamped := pct
	if clamped < 0 {
		clamped = 0
	}
	if clamped > 100 {
		clamped = 100
	}
	filled := int(math.Round((clamped / 100.0) * float64(width)))
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func formatSignedAmount(amount float64, currency string) string {
	if amount >= 0 {
		return "+" + domain.FormatAmount(amount, currency)
	}
	return "-" + domain.FormatAmount(-amount, currency)
}

func prevPeriodLabel(period string) string {
	switch strings.ToLower(period) {
	case "daily":
		return "昨日"
	case "weekly":
		return "上週"
	case "monthly":
		return "上月"
	default:
		return "上期"
	}
}

func formatReportText(titlePrefix string, d *ReportData, loc *time.Location, templateOverride string) (string, string) {
	if loc == nil {
		loc = time.UTC
	}
	title := fmt.Sprintf("%s｜%s", titlePrefix, d.Label)

	budgetLine := ""
	if d.Period == "monthly" && d.MonthlyBudget > 0 {
		pct := (d.TotalAmount / d.MonthlyBudget) * 100
		if pct >= 100 {
			over := d.TotalAmount - d.MonthlyBudget
			budgetLine = fmt.Sprintf("🚨 本月預算：%s %.0f%%（已超支 %s %s，上限 %s %s）",
				renderProgressBar(pct, 10), pct,
				domain.FormatAmount(over, d.Currency), d.Currency,
				domain.FormatAmount(d.MonthlyBudget, d.Currency), d.Currency)
		} else {
			icon := "🎯"
			if pct >= 80 {
				icon = "⚠️"
			}
			budgetLine = fmt.Sprintf("%s 本月預算：%s %.0f%%（已用 %s / %s %s）",
				icon, renderProgressBar(pct, 10), pct,
				domain.FormatAmount(d.TotalAmount, d.Currency),
				domain.FormatAmount(d.MonthlyBudget, d.Currency), d.Currency)
		}
	}

	paceLine := ""
	if d.Period != "daily" && d.TotalAmount > 0 {
		paceLine = fmt.Sprintf("⏱️ 日均支出：%s %s", domain.FormatAmount(d.DailyAverage, d.Currency), d.Currency)
		if d.ProjectedSpend > 0 {
			projLabel := "推算全期"
			if d.Period == "monthly" {
				projLabel = "推算全月"
			}
			paceLine += fmt.Sprintf(" · %s：%s %s", projLabel, domain.FormatAmount(d.ProjectedSpend, d.Currency), d.Currency)
		}
	}

	netAmount := d.TotalIncome - d.TotalAmount
	incomeLine := ""
	if d.TotalIncome > 0 {
		incomeLine = fmt.Sprintf("💵 總收入：%s %s（淨結餘 %s %s）", domain.FormatAmount(d.TotalIncome, d.Currency), d.Currency, formatSignedAmount(netAmount, d.Currency), d.Currency)
	}
	refundLine := ""
	if d.TotalRefund > 0 {
		refundLine = fmt.Sprintf("↩️ 退款扣除：%s %s", domain.FormatAmount(d.TotalRefund, d.Currency), d.Currency)
	}
	deltaLine := ""
	if d.PrevTotalAmount > 0 {
		prevLbl := prevPeriodLabel(d.Period)
		if math.Abs(d.DeltaPercent) < 0.05 {
			deltaLine = fmt.Sprintf("➡️ 較%s持平（%s %s %s）", prevLbl, prevLbl, domain.FormatAmount(d.PrevTotalAmount, d.Currency), d.Currency)
		} else {
			arrow := "📈"
			if d.DeltaPercent < 0 {
				arrow = "📉"
			}
			deltaLine = fmt.Sprintf("%s 較%s %+.1f%%（%s %s %s）", arrow, prevLbl, d.DeltaPercent, prevLbl, domain.FormatAmount(d.PrevTotalAmount, d.Currency), d.Currency)
		}
	}

	var catBlock strings.Builder
	if len(d.TopCategories) > 0 {
		catBlock.WriteString("🏷️ 分類佔比")
		limit := len(d.TopCategories)
		if limit > 5 {
			limit = 5
		}
		for _, c := range d.TopCategories[:limit] {
			share := 0.0
			if d.TotalAmount > 0 {
				share = (c.TotalAmount / d.TotalAmount) * 100
			}
			extra := fmt.Sprintf("%d 筆", c.Count)
			if c.BudgetMonthly > 0 && d.Period == "monthly" {
				extra += fmt.Sprintf(" · 預算 %.0f%%", (c.TotalAmount/c.BudgetMonthly)*100)
			}
			line := fmt.Sprintf("\n• %s %s  %s %.0f%%｜%s %s（%s）",
				c.CategoryIcon, c.CategoryName, renderProgressBar(share, 6), share,
				domain.FormatAmount(c.TotalAmount, d.Currency), d.Currency, extra)
			catBlock.WriteString(line)
		}
	}

	var topTxBlock strings.Builder
	if len(d.TopTransactions) > 0 {
		topTxBlock.WriteString("🏆 最大單筆消費")
		timeFmt := "01/02"
		if d.Period == "daily" {
			timeFmt = "15:04"
		}
		for _, tx := range d.TopTransactions {
			topTxBlock.WriteString(fmt.Sprintf("\n• %s｜%s %s（%s）",
				tx.Merchant, domain.FormatAmount(tx.Amount, tx.Currency), tx.Currency,
				tx.OccurredAt.In(loc).Format(timeFmt)))
		}
	}

	var pmBlock strings.Builder
	if len(d.PaymentMethods) > 0 {
		pmBlock.WriteString("💳 付款方式")
		limit := len(d.PaymentMethods)
		if limit > 5 {
			limit = 5
		}
		for _, p := range d.PaymentMethods[:limit] {
			share := 0.0
			if d.TotalAmount > 0 {
				share = (p.TotalAmount / d.TotalAmount) * 100
			}
			pmBlock.WriteString(fmt.Sprintf("\n• %s｜%s %s（%.0f%%，%d 筆）",
				p.PaymentMethod, domain.FormatAmount(p.TotalAmount, d.Currency), d.Currency, share, p.Count))
		}
	}

	var tagBlock strings.Builder
	if len(d.TopTags) > 0 {
		tagBlock.WriteString("🔖 標籤統計")
		for _, tg := range d.TopTags {
			tagBlock.WriteString(fmt.Sprintf("\n• #%s｜%s %s（%d 筆）",
				tg.Tag, domain.FormatAmount(tg.TotalAmount, d.Currency), d.Currency, tg.Count))
		}
	}

	var merchBlock strings.Builder
	if len(d.TopMerchants) > 0 {
		merchBlock.WriteString("🏪 常用商戶")
		for _, m := range d.TopMerchants {
			merchBlock.WriteString(fmt.Sprintf("\n• %s｜%s %s（%d 次）", m.Merchant, domain.FormatAmount(m.TotalAmount, d.Currency), d.Currency, m.Count))
		}
	}

	aiBlock := ""
	if d.AISummary != "" {
		aiBlock = "🤖 AI 消費點評\n" + d.AISummary
	}

	tmpl := strings.TrimSpace(templateOverride)
	if tmpl == "" {
		tmpl = DefaultReportTemplate
	}

	rendered := strings.NewReplacer(
		"{{title}}", title,
		"{{label}}", d.Label,
		"{{period}}", d.Period,
		"{{total_amount}}", domain.FormatAmount(d.TotalAmount, d.Currency),
		"{{total_income}}", domain.FormatAmount(d.TotalIncome, d.Currency),
		"{{total_refund}}", domain.FormatAmount(d.TotalRefund, d.Currency),
		"{{net_amount}}", formatSignedAmount(netAmount, d.Currency),
		"{{daily_average}}", domain.FormatAmount(d.DailyAverage, d.Currency),
		"{{projected_spend}}", domain.FormatAmount(d.ProjectedSpend, d.Currency),
		"{{currency}}", d.Currency,
		"{{transaction_count}}", fmt.Sprintf("%d", d.TransactionCount),
		"{{budget_line}}", budgetLine,
		"{{pace_line}}", paceLine,
		"{{income_line}}", incomeLine,
		"{{refund_line}}", refundLine,
		"{{delta_line}}", deltaLine,
		"{{top_categories_block}}", catBlock.String(),
		"{{top_transactions_block}}", topTxBlock.String(),
		"{{payment_methods_block}}", pmBlock.String(),
		"{{top_tags_block}}", tagBlock.String(),
		"{{top_merchants_block}}", merchBlock.String(),
		"{{ai_summary_block}}", aiBlock,
	).Replace(tmpl)

	// Collapse redundant empty lines produced by empty optional blocks
	lines := strings.Split(rendered, "\n")
	cleaned := make([]string, 0, len(lines))
	prevBlank := false
	for _, line := range lines {
		isBlank := strings.TrimSpace(line) == ""
		if isBlank {
			if len(cleaned) == 0 || prevBlank {
				continue
			}
			prevBlank = true
			cleaned = append(cleaned, "")
			continue
		}
		prevBlank = false
		cleaned = append(cleaned, line)
	}
	return title, strings.TrimSpace(strings.Join(cleaned, "\n"))
}

func buildAICommentary(ctx context.Context, provider llm.Provider, d *ReportData, promptOverride string) (string, error) {
	var stats strings.Builder
	stats.WriteString(fmt.Sprintf("Period: %s (%s)\nTotal: %s %s (%d transactions, daily avg=%s)\nPrevious Period Total: %s %s (%.1f%%)\n",
		d.Period, d.Label, domain.FormatAmount(d.TotalAmount, d.Currency), d.Currency, d.TransactionCount, domain.FormatAmount(d.DailyAverage, d.Currency), domain.FormatAmount(d.PrevTotalAmount, d.Currency), d.Currency, d.DeltaPercent))
	if d.MonthlyBudget > 0 {
		stats.WriteString(fmt.Sprintf("Monthly Budget: %s %s (projected=%s)\n", domain.FormatAmount(d.MonthlyBudget, d.Currency), d.Currency, domain.FormatAmount(d.ProjectedSpend, d.Currency)))
	}
	stats.WriteString("Categories:\n")
	for _, c := range d.TopCategories {
		stats.WriteString(fmt.Sprintf("- %s: %s (%d tx, monthly budget=%s)\n", c.CategoryName, domain.FormatAmount(c.TotalAmount, d.Currency), c.Count, domain.FormatAmount(c.BudgetMonthly, d.Currency)))
	}
	stats.WriteString("Top Merchants:\n")
	for _, m := range d.TopMerchants {
		stats.WriteString(fmt.Sprintf("- %s: %s (%d times)\n", m.Merchant, domain.FormatAmount(m.TotalAmount, d.Currency), m.Count))
	}

	sys := strings.TrimSpace(promptOverride)
	if sys == "" {
		sys = llm.DefaultReportSystemPrompt
	}
	return provider.CompleteText(ctx, sys, stats.String())
}
