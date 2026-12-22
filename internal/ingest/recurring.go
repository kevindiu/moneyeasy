package ingest

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

// RecurringScheduler automatically creates transactions for due RecurringRules.
type RecurringScheduler struct {
	mu         sync.Mutex
	store      *db.Store
	dispatcher *notify.Dispatcher
	onCreated  func(ctx context.Context, tx *domain.Transaction)
}

func NewRecurringScheduler(store *db.Store, dispatcher *notify.Dispatcher) *RecurringScheduler {
	return &RecurringScheduler{store: store, dispatcher: dispatcher}
}

// SetOnTransactionCreated registers an optional hook (e.g. budget alert checks) invoked after each recurring tx is stored.
func (s *RecurringScheduler) SetOnTransactionCreated(fn func(ctx context.Context, tx *domain.Transaction)) {
	s.mu.Lock()
	s.onCreated = fn
	s.mu.Unlock()
}

// Start runs a background loop checking for due recurring transactions every 10 minutes.
func (s *RecurringScheduler) Start(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	// Check shortly after startup
	_, _ = s.ProcessDue(ctx, time.Now())
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := s.ProcessDue(ctx, time.Now()); err != nil {
				log.Printf("recurring: process error: %v", err)
			} else if n > 0 {
				log.Printf("recurring: created %d due transaction(s)", n)
			}
		}
	}
}

// ProcessDue executes all enabled recurring rules whose NextRunDate <= today (in user timezone).
func (s *RecurringScheduler) ProcessDue(ctx context.Context, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	settings, err := s.store.GetAllSettings(ctx)
	if err != nil {
		return 0, err
	}
	loc := loadLocation(settings.General.Timezone)
	localNow := now.In(loc)
	todayStr := localNow.Format("2006-01-02")

	rules, err := s.store.ListRecurringRules(ctx)
	if err != nil {
		return 0, err
	}

	created := 0
	for _, r := range rules {
		if !r.Enabled || r.NextRunDate == "" || r.NextRunDate > todayStr {
			continue
		}
		if r.LastRunDate == todayStr {
			continue
		}
		currency := r.Currency
		if currency == "" {
			currency = settings.General.DefaultCurrency
			if currency == "" {
				currency = "USD"
			}
		}
		merchant := r.Merchant
		if merchant == "" {
			merchant = r.Name
		}
		tx := &domain.Transaction{
			TxType:        domain.NormalizeTxType(r.TxType),
			Amount:        r.Amount,
			Currency:      currency,
			Merchant:      merchant,
			CategoryID:    r.CategoryID,
			PaymentMethod: r.PaymentMethod,
			Tags:          r.Tags,
			OccurredAt:    localNow.UTC(),
			Source:        "recurring",
			Note:          r.Note,
		}
		if err := s.store.CreateTransaction(ctx, tx); err != nil {
			log.Printf("recurring: create tx for rule %s failed: %v", r.Name, err)
			continue
		}

		r.LastRunDate = todayStr
		r.NextRunDate = computeNextRunDate(r, localNow)
		if err := s.store.UpdateRecurringRule(ctx, &r); err != nil {
			log.Printf("recurring: update rule %s failed: %v", r.Name, err)
		}

		if s.dispatcher != nil {
			freqLabel := map[string]string{"daily": "每日", "weekly": "每週", "monthly": "每月"}[r.Frequency]
			if freqLabel == "" {
				freqLabel = r.Frequency
			}
			s.dispatcher.DispatchAsync(notify.NotificationEvent{
				Type:        notify.EventExpenseRecorded,
				Title:       fmt.Sprintf("🔁 固定帳單｜%s · %s %s", tx.Merchant, domain.FormatAmount(tx.Amount, tx.Currency), tx.Currency),
				Message:     fmt.Sprintf("📋 規則：%s（%s）\n📅 下次執行：%s", r.Name, freqLabel, r.NextRunDate),
				Transaction: tx,
			})
		}
		if s.onCreated != nil {
			s.onCreated(ctx, tx)
		}
		created++
	}
	return created, nil
}

func computeNextRunDate(r domain.RecurringRule, from time.Time) string {
	loc := from.Location()
	base := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	switch r.Frequency {
	case "daily":
		return base.AddDate(0, 0, 1).Format("2006-01-02")
	case "weekly":
		return base.AddDate(0, 0, 7).Format("2006-01-02")
	default: // monthly
		// Advance to the 1st of the next month first to avoid Go AddDate overflow (e.g. Jan 31 -> Mar 3).
		nextMonthFirst := time.Date(base.Year(), base.Month()+1, 1, 0, 0, 0, 0, loc)
		day := r.DayOfMonth
		if day < 1 && r.NextRunDate != "" {
			if dt, err := time.Parse("2006-01-02", r.NextRunDate); err == nil {
				day = dt.Day()
			}
		}
		if day < 1 {
			day = base.Day()
		}
		if day > 31 {
			day = 31
		}
		lastDay := time.Date(nextMonthFirst.Year(), nextMonthFirst.Month()+1, 0, 0, 0, 0, 0, loc).Day()
		if day > lastDay {
			day = lastDay
		}
		return time.Date(nextMonthFirst.Year(), nextMonthFirst.Month(), day, 0, 0, 0, 0, loc).Format("2006-01-02")
	}
}
