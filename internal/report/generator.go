package report

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
)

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
		currency = "JPY"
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

	var total, prevTotal float64
	for _, t := range prevTxs {
		prevTotal += t.Amount
	}

	catTotals := make(map[string]*domain.CategorySpend)
	merchantTotals := make(map[string]*MerchantSpend)

	for _, t := range txs {
		total += t.Amount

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
		cs.TotalAmount += t.Amount
		cs.Count++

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
		PrevTotalAmount:  prevTotal,
		DeltaPercent:     deltaPct,
		TransactionCount: len(txs),
		TopCategories:    topCats,
		TopMerchants:     topMerchants,
	}

	if useAI && len(txs) > 0 && llmFactory != nil {
		llmCfg := applyLLMEnv(settings.LLM)
		if provider, err := llmFactory(llmCfg); err == nil {
			if summary, err := buildAICommentary(ctx, provider, data); err == nil {
				data.AISummary = strings.TrimSpace(summary)
			}
		}
	}

	data.Title, data.Message = formatReportText(titlePrefix, data)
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

func formatReportText(titlePrefix string, d *ReportData) (string, string) {
	title := fmt.Sprintf("%s (%s)", titlePrefix, d.Label)
	var b strings.Builder

	b.WriteString(fmt.Sprintf("💰 總支出：%.0f %s (%d 筆)", d.TotalAmount, d.Currency, d.TransactionCount))
	if d.PrevTotalAmount > 0 {
		arrow := "📈"
		if d.DeltaPercent < 0 {
			arrow = "📉"
		}
		b.WriteString(fmt.Sprintf("\n%s 對比上期：%.0f %s (%+.1f%%)", arrow, d.PrevTotalAmount, d.Currency, d.DeltaPercent))
	}

	if len(d.TopCategories) > 0 {
		b.WriteString("\n\n🏷️ 主要分類：")
		limit := len(d.TopCategories)
		if limit > 5 {
			limit = 5
		}
		for _, c := range d.TopCategories[:limit] {
			line := fmt.Sprintf("\n• %s %s：%.0f %s (%d筆)", c.CategoryIcon, c.CategoryName, c.TotalAmount, d.Currency, c.Count)
			if c.BudgetMonthly > 0 && d.Period == "monthly" {
				line += fmt.Sprintf(" [預算 %.0f%%]", (c.TotalAmount/c.BudgetMonthly)*100)
			}
			b.WriteString(line)
		}
	}

	if len(d.TopMerchants) > 0 {
		b.WriteString("\n\n🏪 常用商戶 Top 5：")
		for _, m := range d.TopMerchants {
			b.WriteString(fmt.Sprintf("\n• %s：%.0f %s (%d次)", m.Merchant, m.TotalAmount, d.Currency, m.Count))
		}
	}

	if d.AISummary != "" {
		b.WriteString("\n\n🤖 AI 消費點評：\n")
		b.WriteString(d.AISummary)
	}

	return title, b.String()
}

func buildAICommentary(ctx context.Context, provider llm.Provider, d *ReportData) (string, error) {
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

	sys := "你係一位簡潔貼地嘅個人理財助手，用繁體中文/廣東話寫 2 至 3 點消費總結同實用建議（總字數 120 字以內，唔好用 markdown 標題）。"
	return provider.CompleteText(ctx, sys, stats.String())
}

func applyLLMEnv(cfg domain.LLMSettings) domain.LLMSettings {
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
