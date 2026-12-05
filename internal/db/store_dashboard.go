package db

import (
	"context"
	"fmt"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"strings"
	"time"
)

// --- Dashboard ---

func (s *Store) GetDashboard(ctx context.Context, month string) (*domain.DashboardSummary, error) {
	return s.GetDashboardForPeriod(ctx, "month", month)
}

// GetDashboardForPeriod computes DashboardSummary for period in {"day", "week", "month", "year"}.
func (s *Store) GetDashboardForPeriod(ctx context.Context, period, anchor string) (*domain.DashboardSummary, error) {
	var general domain.GeneralSettings
	_ = s.GetSetting(ctx, "general", &general)
	if general.DefaultCurrency == "" {
		general.DefaultCurrency = "USD"
	}
	loc := loadLocation(general.Timezone)
	now := time.Now().In(loc)

	normPeriod := strings.ToLower(strings.TrimSpace(period))
	if normPeriod == "" {
		normPeriod = "month"
	}

	billingStartDay := general.BillingCycleStartDay
	if billingStartDay < 1 || billingStartDay > 28 {
		billingStartDay = 1
	}

	start, end, label, monthStr, bucketMode, err := dashboardBounds(normPeriod, strings.TrimSpace(anchor), loc, now, billingStartDay)
	if err != nil {
		return nil, err
	}

	txs, err := s.ListTransactionsInRange(ctx, start, end)
	if err != nil {
		return nil, err
	}
	cats, err := s.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	catMap := make(map[string]domain.Category, len(cats))
	for _, c := range cats {
		catMap[c.ID] = c
	}

	summary := &domain.DashboardSummary{
		Period:               normPeriod,
		Label:                label,
		Month:                monthStr,
		PeriodStart:          start.Format("2006-01-02"),
		PeriodEnd:            end.AddDate(0, 0, -1).Format("2006-01-02"),
		BillingCycleStartDay: billingStartDay,
		MonthlyBudget:        general.MonthlyBudget,
		BudgetAlertThreshold: general.BudgetAlertThreshold,
		Currency:             general.DefaultCurrency,
		CategoryBreakdown:    make([]domain.CategorySpend, 0),
		DailyTrend:           make([]domain.DailySpend, 0),
		RecentTransactions:   make([]domain.Transaction, 0),
	}

	catTotals := make(map[string]*domain.CategorySpend)
	dailyTotals := make(map[string]*domain.DailySpend)

	for i, t := range txs {
		summary.TransactionCount++
		if i < 8 {
			summary.RecentTransactions = append(summary.RecentTransactions, t)
		}

		txType := domain.NormalizeTxType(t.TxType)
		switch txType {
		case domain.TxTypeIncome:
			summary.TotalIncome += t.Amount
			continue
		case domain.TxTypeTransfer:
			continue
		}

		delta := t.Amount
		if txType == domain.TxTypeRefund {
			summary.TotalRefund += t.Amount
			delta = -t.Amount
		}
		summary.TotalAmount += delta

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
				cat.Color = "#64748b"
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

		localOcc := t.OccurredAt.In(loc)
		var bucketKey string
		switch bucketMode {
		case "hour":
			bucketKey = localOcc.Format("15:00")
		case "month":
			bucketKey = localOcc.Format("2006-01")
		default:
			bucketKey = localOcc.Format("2006-01-02")
		}
		ds, ok := dailyTotals[bucketKey]
		if !ok {
			ds = &domain.DailySpend{Date: bucketKey}
			dailyTotals[bucketKey] = ds
		}
		ds.TotalAmount += delta
		ds.Count++
	}
	summary.NetAmount = summary.TotalIncome - summary.TotalAmount

	for _, cs := range catTotals {
		summary.CategoryBreakdown = append(summary.CategoryBreakdown, *cs)
	}
	// Sort category breakdown descending by amount
	for i := 0; i < len(summary.CategoryBreakdown); i++ {
		for j := i + 1; j < len(summary.CategoryBreakdown); j++ {
			if summary.CategoryBreakdown[j].TotalAmount > summary.CategoryBreakdown[i].TotalAmount {
				summary.CategoryBreakdown[i], summary.CategoryBreakdown[j] = summary.CategoryBreakdown[j], summary.CategoryBreakdown[i]
			}
		}
	}

	// Build continuous trend series for the selected period
	switch bucketMode {
	case "hour":
		for h := 0; h < 24; h++ {
			key := fmt.Sprintf("%02d:00", h)
			if ds, ok := dailyTotals[key]; ok {
				summary.DailyTrend = append(summary.DailyTrend, *ds)
			} else {
				summary.DailyTrend = append(summary.DailyTrend, domain.DailySpend{Date: key})
			}
		}
	case "month":
		for m := 1; m <= 12; m++ {
			key := fmt.Sprintf("%04d-%02d", start.Year(), m)
			if ds, ok := dailyTotals[key]; ok {
				summary.DailyTrend = append(summary.DailyTrend, *ds)
			} else {
				summary.DailyTrend = append(summary.DailyTrend, domain.DailySpend{Date: key})
			}
		}
	default:
		for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
			key := d.Format("2006-01-02")
			if ds, ok := dailyTotals[key]; ok {
				summary.DailyTrend = append(summary.DailyTrend, *ds)
			} else {
				summary.DailyTrend = append(summary.DailyTrend, domain.DailySpend{Date: key})
			}
		}
	}

	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM raw_events WHERE status = 'needs_review'`).Scan(&summary.NeedsReviewCount)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM raw_events WHERE status = 'skipped'`).Scan(&summary.SkippedCount)

	return summary, nil
}

func dashboardBounds(period, anchor string, loc *time.Location, now time.Time, billingStartDay int) (start, end time.Time, label, monthStr, bucketMode string, err error) {
	if billingStartDay < 1 || billingStartDay > 28 {
		billingStartDay = 1
	}
	switch period {
	case "day":
		ref := now
		if anchor != "" {
			if t, parseErr := time.ParseInLocation("2006-01-02", anchor, loc); parseErr == nil {
				ref = t
			} else {
				return time.Time{}, time.Time{}, "", "", "", fmt.Errorf("invalid date %q", anchor)
			}
		}
		start = time.Date(ref.Year(), ref.Month(), ref.Day(), 0, 0, 0, 0, loc)
		end = start.AddDate(0, 0, 1)
		return start, end, start.Format("2006-01-02"), start.Format("2006-01"), "hour", nil

	case "week":
		ref := now
		if anchor != "" {
			if t, parseErr := time.ParseInLocation("2006-01-02", anchor, loc); parseErr == nil {
				ref = t
			} else {
				return time.Time{}, time.Time{}, "", "", "", fmt.Errorf("invalid date %q", anchor)
			}
		}
		dayStart := time.Date(ref.Year(), ref.Month(), ref.Day(), 0, 0, 0, 0, loc)
		// Align week to Monday..Sunday
		offset := (int(dayStart.Weekday()) + 6) % 7
		start = dayStart.AddDate(0, 0, -offset)
		end = start.AddDate(0, 0, 7)
		weekEnd := start.AddDate(0, 0, 6)
		label = fmt.Sprintf("%s ~ %s", start.Format("01/02"), weekEnd.Format("01/02"))
		return start, end, label, start.Format("2006-01"), "day", nil

	case "year":
		year := now.Year()
		if anchor != "" {
			if len(anchor) >= 4 {
				if t, parseErr := time.ParseInLocation("2006", anchor[:4], loc); parseErr == nil {
					year = t.Year()
				} else {
					return time.Time{}, time.Time{}, "", "", "", fmt.Errorf("invalid year %q", anchor)
				}
			}
		}
		start = time.Date(year, 1, 1, 0, 0, 0, 0, loc)
		end = start.AddDate(1, 0, 0)
		return start, end, fmt.Sprintf("%04d", year), start.Format("2006-01"), "month", nil

	default: // month
		if billingStartDay > 1 {
			if anchor == "" {
				if now.Day() >= billingStartDay {
					start = time.Date(now.Year(), now.Month(), billingStartDay, 0, 0, 0, 0, loc)
				} else {
					start = time.Date(now.Year(), now.Month()-1, billingStartDay, 0, 0, 0, 0, loc)
				}
			} else {
				m := anchor
				if len(m) >= 7 {
					m = m[:7]
				}
				parsed, parseErr := time.ParseInLocation("2006-01", m, loc)
				if parseErr != nil {
					return time.Time{}, time.Time{}, "", "", "", fmt.Errorf("invalid month %q: %w", anchor, parseErr)
				}
				start = time.Date(parsed.Year(), parsed.Month(), billingStartDay, 0, 0, 0, 0, loc)
			}
			end = start.AddDate(0, 1, 0)
			endDisp := end.AddDate(0, 0, -1)
			label = fmt.Sprintf("%s ~ %s", start.Format("2006/01/02"), endDisp.Format("01/02"))
			return start, end, label, start.Format("2006-01"), "day", nil
		}
		month := anchor
		if month == "" {
			month = now.Format("2006-01")
		} else if len(month) >= 7 {
			month = month[:7]
		}
		start, end, err = monthBounds(month, loc)
		if err != nil {
			return time.Time{}, time.Time{}, "", "", "", fmt.Errorf("invalid month %q: %w", month, err)
		}
		return start, end, month, month, "day", nil
	}
}
