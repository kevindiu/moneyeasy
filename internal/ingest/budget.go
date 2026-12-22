package ingest

import (
	"context"
	"fmt"

	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

type budgetAlertState struct {
	CycleKey         string          `json:"cycle_key"`
	WarnedThreshold  bool            `json:"warned_threshold"`
	WarnedExceeded   bool            `json:"warned_exceeded"`
	CategoryWarned   map[string]bool `json:"category_warned,omitempty"`
	CategoryExceeded map[string]bool `json:"category_exceeded,omitempty"`
}

// CheckBudgetAlert evaluates monthly global and per-category budget thresholds after recording a transaction
// via manual entry, quick natural-language entry, recurring schedule, or Telegram bot entry.
func (p *Pipeline) CheckBudgetAlert(ctx context.Context, tx *domain.Transaction) {
	if tx == nil || p.store == nil {
		return
	}
	var general domain.GeneralSettings
	_ = p.store.GetSetting(ctx, "general", &general)
	p.checkBudgetAlert(ctx, general, tx)
}

func (p *Pipeline) checkBudgetAlert(ctx context.Context, general domain.GeneralSettings, tx *domain.Transaction) {
	if tx == nil || domain.NormalizeTxType(tx.TxType) != domain.TxTypeExpense {
		return
	}
	summary, err := p.store.GetDashboardForPeriod(ctx, "month", "")
	if err != nil || summary == nil {
		return
	}
	var state budgetAlertState
	_ = p.store.GetSetting(ctx, "budget_alert_state", &state)
	cycleKey := summary.PeriodStart
	if cycleKey == "" {
		cycleKey = summary.Month
	}
	if state.CycleKey != cycleKey {
		state = budgetAlertState{CycleKey: cycleKey}
	}
	if state.CategoryWarned == nil {
		state.CategoryWarned = make(map[string]bool)
	}
	if state.CategoryExceeded == nil {
		state.CategoryExceeded = make(map[string]bool)
	}

	currency := general.DefaultCurrency
	if currency == "" {
		currency = "USD"
	}
	stateDirty := false

	// 1. Overall monthly budget check
	if general.MonthlyBudget > 0 {
		pct := (summary.TotalAmount / general.MonthlyBudget) * 100
		if pct >= 100 && !state.WarnedExceeded {
			state.WarnedExceeded = true
			state.WarnedThreshold = true
			stateDirty = true
			over := summary.TotalAmount - general.MonthlyBudget
			p.notify(notify.NotificationEvent{
				Type:        notify.EventBudgetAlert,
				Title:       fmt.Sprintf("🚨 本月預算已超支（%.0f%%）", pct),
				Message:     fmt.Sprintf("💰 已用：%s / %s %s\n🔺 超支：%s %s\n📅 週期：%s", domain.FormatAmount(summary.TotalAmount, currency), domain.FormatAmount(general.MonthlyBudget, currency), currency, domain.FormatAmount(over, currency), currency, summary.Label),
				Transaction: tx,
			})
		} else if general.BudgetAlertThreshold > 0 && pct >= float64(general.BudgetAlertThreshold) && !state.WarnedThreshold {
			state.WarnedThreshold = true
			stateDirty = true
			p.notify(notify.NotificationEvent{
				Type:        notify.EventBudgetAlert,
				Title:       fmt.Sprintf("⚠️ 本月預算已達警戒線（%.0f%%）", pct),
				Message:     fmt.Sprintf("💰 已用：%s / %s %s\n🎯 警戒線：%d%%\n📅 週期：%s", domain.FormatAmount(summary.TotalAmount, currency), domain.FormatAmount(general.MonthlyBudget, currency), currency, general.BudgetAlertThreshold, summary.Label),
				Transaction: tx,
			})
		}
	}

	// 2. Per-category monthly budget check
	if catID := tx.CategoryID; catID != "" {
		for _, cs := range summary.CategoryBreakdown {
			if cs.CategoryID != catID || cs.BudgetMonthly <= 0 {
				continue
			}
			catPct := (cs.TotalAmount / cs.BudgetMonthly) * 100
			catLabel := cs.CategoryName
			if cs.CategoryIcon != "" {
				catLabel = cs.CategoryIcon + " " + catLabel
			}
			if catPct >= 100 && !state.CategoryExceeded[catID] {
				state.CategoryExceeded[catID] = true
				state.CategoryWarned[catID] = true
				stateDirty = true
				over := cs.TotalAmount - cs.BudgetMonthly
				p.notify(notify.NotificationEvent{
					Type:        notify.EventBudgetAlert,
					Title:       fmt.Sprintf("🚨 分類預算已超支｜%s（%.0f%%）", catLabel, catPct),
					Message:     fmt.Sprintf("💰 已用：%s / %s %s\n🔺 超支：%s %s\n📅 週期：%s", domain.FormatAmount(cs.TotalAmount, currency), domain.FormatAmount(cs.BudgetMonthly, currency), currency, domain.FormatAmount(over, currency), currency, summary.Label),
					Transaction: tx,
				})
			} else if general.BudgetAlertThreshold > 0 && catPct >= float64(general.BudgetAlertThreshold) && !state.CategoryWarned[catID] {
				state.CategoryWarned[catID] = true
				stateDirty = true
				p.notify(notify.NotificationEvent{
					Type:        notify.EventBudgetAlert,
					Title:       fmt.Sprintf("⚠️ 分類預算已達警戒線｜%s（%.0f%%）", catLabel, catPct),
					Message:     fmt.Sprintf("💰 已用：%s / %s %s\n🎯 警戒線：%d%%\n📅 週期：%s", domain.FormatAmount(cs.TotalAmount, currency), domain.FormatAmount(cs.BudgetMonthly, currency), currency, general.BudgetAlertThreshold, summary.Label),
					Transaction: tx,
				})
			}
			break
		}
	}

	if stateDirty {
		_ = p.store.SaveSetting(ctx, "budget_alert_state", state)
	}
}
