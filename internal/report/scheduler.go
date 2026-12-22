package report

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

// Scheduler runs periodic daily/weekly/monthly report checks and delivers to user-selected channels.
type Scheduler struct {
	store      *db.Store
	dispatcher *notify.Dispatcher
	llmFactory LLMFactory
	mu         sync.Mutex
}

func NewScheduler(store *db.Store, dispatcher *notify.Dispatcher) *Scheduler {
	return &Scheduler{
		store:      store,
		dispatcher: dispatcher,
		llmFactory: llm.NewProvider,
	}
}

func (s *Scheduler) SetLLMFactory(fn LLMFactory) {
	s.llmFactory = fn
}

// Start runs a 1-minute ticker checking all scheduled reports until ctx is canceled.
func (s *Scheduler) Start(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.CheckAndSend(ctx, now)
		}
	}
}

// CheckAndSend evaluates daily, weekly, and monthly schedules at the provided timestamp.
func (s *Scheduler) CheckAndSend(ctx context.Context, now time.Time) {
	if !s.mu.TryLock() {
		return
	}
	defer s.mu.Unlock()

	settings, err := s.store.GetAllSettings(ctx)
	if err != nil {
		return
	}
	loc := time.UTC
	if settings.General.Timezone != "" {
		if l, err := time.LoadLocation(settings.General.Timezone); err == nil {
			loc = l
		}
	}
	localNow := now.In(loc)
	reports := settings.Reports
	var sentDailyKey, sentWeeklyKey, sentMonthlyKey string

	if isScheduleDue(reports.Daily, "daily", localNow) {
		key := schedulePeriodKey("daily", localNow)
		if _, err := s.sendForConfig(ctx, "daily", reports.Daily, localNow); err != nil {
			log.Printf("report: daily send error: %v", err)
		} else {
			sentDailyKey = key
		}
	}

	if isScheduleDue(reports.Weekly, "weekly", localNow) {
		key := schedulePeriodKey("weekly", localNow)
		if _, err := s.sendForConfig(ctx, "weekly", reports.Weekly, localNow); err != nil {
			log.Printf("report: weekly send error: %v", err)
		} else {
			sentWeeklyKey = key
		}
	}

	if isScheduleDue(reports.Monthly, "monthly", localNow) {
		key := schedulePeriodKey("monthly", localNow)
		if _, err := s.sendForConfig(ctx, "monthly", reports.Monthly, localNow); err != nil {
			log.Printf("report: monthly send error: %v", err)
		} else {
			sentMonthlyKey = key
		}
	}

	if sentDailyKey != "" || sentWeeklyKey != "" || sentMonthlyKey != "" {
		// Re-read latest report settings so concurrent UI edits are never clobbered.
		latest := reports
		_ = s.store.GetSetting(ctx, "reports", &latest)
		if sentDailyKey != "" {
			latest.Daily.LastSentKey = sentDailyKey
		}
		if sentWeeklyKey != "" {
			latest.Weekly.LastSentKey = sentWeeklyKey
		}
		if sentMonthlyKey != "" {
			latest.Monthly.LastSentKey = sentMonthlyKey
		}
		_ = s.store.SaveSetting(ctx, "reports", latest)
	}
}

// SendNow generates and dispatches a report immediately to channelIDs (or configured channels if empty).
func (s *Scheduler) SendNow(ctx context.Context, period string, channelIDs []string, useAI bool) (*ReportData, error) {
	return s.SendNowWithOptions(ctx, GenerateOptions{Period: period, UseAI: useAI, Now: time.Now()}, channelIDs)
}

// SendNowWithOptions generates a filtered/custom report and dispatches it immediately.
func (s *Scheduler) SendNowWithOptions(ctx context.Context, opts GenerateOptions, channelIDs []string) (*ReportData, error) {
	settings, err := s.store.GetAllSettings(ctx)
	if err != nil {
		return nil, err
	}
	if len(channelIDs) == 0 {
		switch strings.ToLower(opts.Period) {
		case "daily":
			channelIDs = settings.Reports.Daily.ChannelIDs
		case "weekly":
			channelIDs = settings.Reports.Weekly.ChannelIDs
		case "monthly":
			channelIDs = settings.Reports.Monthly.ChannelIDs
		default:
			channelIDs = settings.Reports.Monthly.ChannelIDs
		}
	}

	data, err := GenerateWithOptions(ctx, s.store, s.llmFactory, opts)
	if err != nil {
		return nil, err
	}
	if s.dispatcher == nil {
		return data, fmt.Errorf("dispatcher not configured")
	}
	err = s.dispatcher.DispatchToChannels(ctx, channelIDs, notify.NotificationEvent{
		Type:      eventTypeForPeriod(opts.Period),
		Title:     data.Title,
		Message:   data.Message,
		Timestamp: time.Now().UTC(),
	})
	if err != nil {
		return data, err
	}
	return data, nil
}

func (s *Scheduler) sendForConfig(ctx context.Context, period string, cfg domain.ReportScheduleConfig, now time.Time) (*ReportData, error) {
	if len(cfg.ChannelIDs) == 0 {
		return nil, fmt.Errorf("no target channels selected for %s report", period)
	}
	data, err := Generate(ctx, s.store, s.llmFactory, period, cfg.UseAISummary, now)
	if err != nil {
		return nil, err
	}
	if s.dispatcher != nil {
		err = s.dispatcher.DispatchToChannels(ctx, cfg.ChannelIDs, notify.NotificationEvent{
			Type:      eventTypeForPeriod(period),
			Title:     data.Title,
			Message:   data.Message,
			Timestamp: now.UTC(),
		})
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}

func isScheduleDue(cfg domain.ReportScheduleConfig, period string, localNow time.Time) bool {
	if !cfg.Enabled || len(cfg.ChannelIDs) == 0 {
		return false
	}
	hhmm := localNow.Format("15:04")
	targetTime := strings.TrimSpace(cfg.Time)
	if targetTime == "" {
		targetTime = "22:00"
	}
	if hhmm < targetTime {
		return false
	}

	switch period {
	case "weekly":
		if int(localNow.Weekday()) != cfg.DayOfWeek {
			return false
		}
	case "monthly":
		dom := cfg.DayOfMonth
		if dom < 1 || dom > 28 {
			dom = 1
		}
		if localNow.Day() != dom {
			return false
		}
	}

	return cfg.LastSentKey != schedulePeriodKey(period, localNow)
}

func schedulePeriodKey(period string, localNow time.Time) string {
	switch period {
	case "daily":
		return localNow.Format("2006-01-02")
	case "weekly":
		y, w := localNow.ISOWeek()
		return fmt.Sprintf("%d-W%02d", y, w)
	default:
		return localNow.Format("2006-01")
	}
}

func eventTypeForPeriod(period string) string {
	switch strings.ToLower(period) {
	case "daily":
		return notify.EventReportDaily
	case "weekly":
		return notify.EventReportWeekly
	default:
		return notify.EventReportMonthly
	}
}
