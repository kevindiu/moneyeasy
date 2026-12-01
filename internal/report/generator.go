package report

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
)

// DefaultReportTemplate is the default editable template for daily/weekly/monthly report messages.
const DefaultReportTemplate = `💰 總支出：{{total_amount}} {{currency}} ({{transaction_count}} 筆)
{{income_line}}
{{refund_line}}
{{delta_line}}

{{top_categories_block}}

{{top_merchants_block}}

{{ai_summary_block}}`

type MerchantSpend struct {
	Merchant    string  `json:"merchant"`
	TotalAmount float64 `json:"total_amount"`
	Count       int     `json:"count"`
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
	TopCategories    []domain.CategorySpend `json:"top_categories"`
	TopMerchants     []MerchantSpend        `json:"top_merchants"`
	AISummary        string                 `json:"ai_summary,omitempty"`
	Title            string                 `json:"title"`
	Message          string                 `json:"message"`
}

type LLMFactory func(cfg domain.LLMSettings) (llm.Provider, error)

// Generate computes spending statistics and optional AI commentary for daily, weekly, or monthly periods.
func Generate(ctx context.Context, store *db.Store, llmFactory LLMFactory, period string, useAI bool, now time.Time) (*ReportData, error) {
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
	if now.IsZero() {
		now = time.Now()
	}
	localNow := now.In(loc)

	currency := settings.General.DefaultCurrency
	if currency == "" {
		currency = "USD"
	}

	start, end, prevStart, prevEnd, label, titlePrefix := periodBounds(period, localNow)

	txs, err := store.ListTransactionsInRange(ctx, start, end)
	if err != nil {
		return nil, err
	}
	prevTxs, err := store.ListTransactionsInRange(ctx, prevStart, prevEnd)
	if err != nil {
		return nil, err
	}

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

	for _, t := range txs {
		txType := domain.NormalizeTxType(t.TxType)
		switch txType {
		case domain.TxTypeIncome:
			totalIncome += t.Amount
			continue
		case domain.TxTypeTransfer:
			continue
		}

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

	var deltaPct float64
	if prevTotal > 0 {
		deltaPct = ((total - prevTotal) / prevTotal) * 100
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
		TransactionCount: len(txs),
		TopCategories:    topCats,
		TopMerchants:     topMerchants,
	}

	if useAI && len(txs) > 0 && llmFactory != nil {
		llmCfg := llm.ApplyEnvFallback(settings.LLM)
		if provider, err := llmFactory(llmCfg); err == nil {
			if summary, err := buildAICommentary(ctx, provider, data, llmCfg.ReportSystemPrompt); err == nil {
				data.AISummary = strings.TrimSpace(summary)
			}
		}
	}

	data.Title, data.Message = formatReportText(titlePrefix, data, settings.Reports.Template)
	return data, nil
}

func periodBounds(period string, localNow time.Time) (start, end, prevStart, prevEnd time.Time, label, titlePrefix string) {
	loc := localNow.Location()
	todayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)

	switch strings.ToLower(period) {
	case "daily":
		start = todayStart
		end = todayStart.AddDate(0, 0, 1)
		prevStart = todayStart.AddDate(0, 0, -1)
		prevEnd = todayStart
		label = todayStart.Format("2006-01-02")
		titlePrefix = "📅 MoneyEasy 日報"
	case "weekly":
		end = todayStart.AddDate(0, 0, 1)
		start = todayStart.AddDate(0, 0, -6)
		prevEnd = start
		prevStart = start.AddDate(0, 0, -7)
		label = fmt.Sprintf("%s ~ %s", start.Format("01/02"), todayStart.Format("01/02"))
		titlePrefix = "📆 MoneyEasy 週報"
	default: // monthly
		if localNow.Day() == 1 {
			prevMonth := todayStart.AddDate(0, -1, 0)
			start = time.Date(prevMonth.Year(), prevMonth.Month(), 1, 0, 0, 0, 0, loc)
			end = time.Date(todayStart.Year(), todayStart.Month(), 1, 0, 0, 0, 0, loc)
			prevStart = start.AddDate(0, -1, 0)
			prevEnd = start
			label = start.Format("2006-01")
		} else {
			start = time.Date(todayStart.Year(), todayStart.Month(), 1, 0, 0, 0, 0, loc)
			end = todayStart.AddDate(0, 0, 1)
			prevStart = start.AddDate(0, -1, 0)
			prevEnd = start
			label = start.Format("2006-01") + " (本月至今)"
		}
		titlePrefix = "📊 MoneyEasy 月報"
	}
	return start, end, prevStart, prevEnd, label, titlePrefix
}

func formatReportText(titlePrefix string, d *ReportData, templateOverride string) (string, string) {
	title := fmt.Sprintf("%s (%s)", titlePrefix, d.Label)

	incomeLine := ""
	if d.TotalIncome > 0 {
		incomeLine = fmt.Sprintf("💵 總收入：%.0f %s（淨結餘 %+.0f %s）", d.TotalIncome, d.Currency, d.TotalIncome-d.TotalAmount, d.Currency)
	}
	refundLine := ""
	if d.TotalRefund > 0 {
		refundLine = fmt.Sprintf("↩️ 退款抵銷：%.0f %s", d.TotalRefund, d.Currency)
	}
	deltaLine := ""
	if d.PrevTotalAmount > 0 {
		arrow := "📈"
		if d.DeltaPercent < 0 {
			arrow = "📉"
		}
		deltaLine = fmt.Sprintf("%s 對比上期：%.0f %s (%+.1f%%)", arrow, d.PrevTotalAmount, d.Currency, d.DeltaPercent)
	}

	var catBlock strings.Builder
	if len(d.TopCategories) > 0 {
		catBlock.WriteString("🏷️ 主要分類：")
		limit := len(d.TopCategories)
		if limit > 5 {
			limit = 5
		}
		for _, c := range d.TopCategories[:limit] {
			line := fmt.Sprintf("\n• %s %s：%.0f %s (%d筆)", c.CategoryIcon, c.CategoryName, c.TotalAmount, d.Currency, c.Count)
			if c.BudgetMonthly > 0 && d.Period == "monthly" {
				line += fmt.Sprintf(" [預算 %.0f%%]", (c.TotalAmount/c.BudgetMonthly)*100)
			}
			catBlock.WriteString(line)
		}
	}

	var merchBlock strings.Builder
	if len(d.TopMerchants) > 0 {
		merchBlock.WriteString("🏪 常用商戶 Top 5：")
		for _, m := range d.TopMerchants {
			merchBlock.WriteString(fmt.Sprintf("\n• %s：%.0f %s (%d次)", m.Merchant, m.TotalAmount, d.Currency, m.Count))
		}
	}

	aiBlock := ""
	if d.AISummary != "" {
		aiBlock = "🤖 AI 消費點評：\n" + d.AISummary
	}

	tmpl := strings.TrimSpace(templateOverride)
	if tmpl == "" {
		tmpl = DefaultReportTemplate
	}

	rendered := strings.NewReplacer(
		"{{title}}", title,
		"{{label}}", d.Label,
		"{{period}}", d.Period,
		"{{total_amount}}", fmt.Sprintf("%.0f", d.TotalAmount),
		"{{total_income}}", fmt.Sprintf("%.0f", d.TotalIncome),
		"{{total_refund}}", fmt.Sprintf("%.0f", d.TotalRefund),
		"{{net_amount}}", fmt.Sprintf("%+.0f", d.TotalIncome-d.TotalAmount),
		"{{currency}}", d.Currency,
		"{{transaction_count}}", fmt.Sprintf("%d", d.TransactionCount),
		"{{income_line}}", incomeLine,
		"{{refund_line}}", refundLine,
		"{{delta_line}}", deltaLine,
		"{{top_categories_block}}", catBlock.String(),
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
	stats.WriteString(fmt.Sprintf("Period: %s (%s)\nTotal: %.0f %s (%d transactions)\nPrevious Period Total: %.0f %s (%.1f%%)\nCategories:\n",
		d.Period, d.Label, d.TotalAmount, d.Currency, d.TransactionCount, d.PrevTotalAmount, d.Currency, d.DeltaPercent))
	for _, c := range d.TopCategories {
		stats.WriteString(fmt.Sprintf("- %s: %.0f (%d tx, monthly budget=%.0f)\n", c.CategoryName, c.TotalAmount, c.Count, c.BudgetMonthly))
	}
	stats.WriteString("Top Merchants:\n")
	for _, m := range d.TopMerchants {
		stats.WriteString(fmt.Sprintf("- %s: %.0f (%d times)\n", m.Merchant, m.TotalAmount, m.Count))
	}

	sys := strings.TrimSpace(promptOverride)
	if sys == "" {
		sys = llm.DefaultReportSystemPrompt
	}
	return provider.CompleteText(ctx, sys, stats.String())
}
