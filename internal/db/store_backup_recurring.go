package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"os"
	"strings"
	"time"
)

// BackupToFile writes a consistent, compacted standalone SQLite snapshot to destPath using VACUUM INTO.
func (s *Store) BackupToFile(ctx context.Context, destPath string) error {
	if strings.TrimSpace(destPath) == "" {
		return fmt.Errorf("backup destination path is required")
	}
	_ = os.Remove(destPath)
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, destPath); err != nil {
		return fmt.Errorf("vacuum into backup: %w", err)
	}
	return nil
}

// --- Config Export / Import ---

func (s *Store) ExportConfig(ctx context.Context) (*domain.ConfigExport, error) {
	cats, err := s.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := s.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	channels, err := s.ListChannels(ctx)
	if err != nil {
		return nil, err
	}
	csvProfiles, err := s.ListCSVProfiles(ctx)
	if err != nil {
		return nil, err
	}
	recurringRules, err := s.ListRecurringRules(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := s.GetAllSettings(ctx)
	if err != nil {
		return nil, err
	}
	return &domain.ConfigExport{
		Version:        1,
		ExportedAt:     time.Now().UTC(),
		Categories:     cats,
		Rules:          rules,
		Channels:       channels,
		CSVProfiles:    csvProfiles,
		RecurringRules: recurringRules,
		Settings:       settings,
	}, nil
}

func (s *Store) ImportConfig(ctx context.Context, cfg *domain.ConfigExport) error {
	for _, c := range cfg.Categories {
		cat := c
		if err := s.UpdateCategory(ctx, &cat); errors.Is(err, ErrNotFound) {
			if err := s.CreateCategory(ctx, &cat); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	for _, r := range cfg.Rules {
		rule := r
		if err := s.UpdateRule(ctx, &rule); errors.Is(err, ErrNotFound) {
			if err := s.CreateRule(ctx, &rule); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	for _, ch := range cfg.Channels {
		channel := ch
		if err := s.UpdateChannel(ctx, &channel); errors.Is(err, ErrNotFound) {
			if err := s.CreateChannel(ctx, &channel); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	for _, p := range cfg.CSVProfiles {
		prof := p
		if err := s.UpdateCSVProfile(ctx, &prof); errors.Is(err, ErrNotFound) {
			if err := s.CreateCSVProfile(ctx, &prof); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	for _, rec := range cfg.RecurringRules {
		rule := rec
		if err := s.UpdateRecurringRule(ctx, &rule); errors.Is(err, ErrNotFound) {
			if err := s.CreateRecurringRule(ctx, &rule); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	if cfg.Settings.General.DefaultCurrency != "" {
		if err := s.SaveSetting(ctx, "general", cfg.Settings.General); err != nil {
			return err
		}
	}
	if cfg.Settings.LLM.Provider != "" {
		if err := s.SaveSetting(ctx, "llm", cfg.Settings.LLM); err != nil {
			return err
		}
	}
	if cfg.Settings.Dedup.PushEmailWindowMinutes > 0 {
		if err := s.SaveSetting(ctx, "dedup", cfg.Settings.Dedup); err != nil {
			return err
		}
	}
	if cfg.Settings.Email.IMAPHost != "" || len(cfg.Settings.Email.Accounts) > 0 {
		if err := s.SaveSetting(ctx, "email", cfg.Settings.Email); err != nil {
			return err
		}
	}
	if cfg.Settings.Reports.Daily.Time != "" || cfg.Settings.Reports.Weekly.Time != "" || cfg.Settings.Reports.Monthly.Time != "" {
		if err := s.SaveSetting(ctx, "reports", cfg.Settings.Reports); err != nil {
			return err
		}
	}
	if cfg.Settings.Security.APIKey != "" {
		if err := s.SaveSetting(ctx, "security", cfg.Settings.Security); err != nil {
			return err
		}
	}
	return nil
}

func monthBounds(month string, loc *time.Location) (time.Time, time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation("2006-01", month, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return t, t.AddDate(0, 1, 0), nil
}

func loadLocation(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

func parseTagsJSON(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil || tags == nil {
		return []string{}
	}
	return domain.NormalizeTags(tags)
}

// --- Recurring Rules ---

func (s *Store) ListRecurringRules(ctx context.Context) ([]domain.RecurringRule, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, tx_type, amount, currency, merchant, category_id, payment_method,
		       COALESCE(tags_json, '[]'), note, frequency, day_of_week, day_of_month,
		       next_run_date, last_run_date, enabled, created_at
		FROM recurring_rules
		ORDER BY enabled DESC, next_run_date ASC, created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.RecurringRule, 0)
	for rows.Next() {
		var r domain.RecurringRule
		var tagsJSON string
		var enInt int
		if err := rows.Scan(
			&r.ID, &r.Name, &r.TxType, &r.Amount, &r.Currency, &r.Merchant, &r.CategoryID,
			&r.PaymentMethod, &tagsJSON, &r.Note, &r.Frequency, &r.DayOfWeek, &r.DayOfMonth,
			&r.NextRunDate, &r.LastRunDate, &enInt, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		r.Tags = parseTagsJSON(tagsJSON)
		r.Enabled = enInt != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateRecurringRule(ctx context.Context, r *domain.RecurringRule) error {
	if r.ID == "" {
		r.ID = "rec_" + uuid.NewString()[:10]
	}
	r.TxType = domain.NormalizeTxType(r.TxType)
	r.Tags = domain.NormalizeTags(r.Tags)
	if r.Currency == "" {
		r.Currency = "USD"
	}
	if r.Frequency == "" {
		r.Frequency = "monthly"
	}
	if r.NextRunDate == "" {
		r.NextRunDate = time.Now().UTC().Format("2006-01-02")
	}
	if r.Frequency == "monthly" && r.DayOfMonth <= 0 {
		if dt, err := time.Parse("2006-01-02", r.NextRunDate); err == nil {
			d := dt.Day()
			if d > 28 {
				d = 28
			}
			r.DayOfMonth = d
		}
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	tagsBytes, _ := json.Marshal(r.Tags)
	enInt := 0
	if r.Enabled {
		enInt = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO recurring_rules (
			id, name, tx_type, amount, currency, merchant, category_id, payment_method,
			tags_json, note, frequency, day_of_week, day_of_month, next_run_date, last_run_date, enabled, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Name, r.TxType, r.Amount, strings.ToUpper(r.Currency), r.Merchant, r.CategoryID,
		r.PaymentMethod, string(tagsBytes), r.Note, r.Frequency, r.DayOfWeek, r.DayOfMonth,
		r.NextRunDate, r.LastRunDate, enInt, r.CreatedAt,
	)
	return err
}

func (s *Store) UpdateRecurringRule(ctx context.Context, r *domain.RecurringRule) error {
	r.TxType = domain.NormalizeTxType(r.TxType)
	r.Tags = domain.NormalizeTags(r.Tags)
	if r.Currency == "" {
		r.Currency = "USD"
	}
	if r.Frequency == "" {
		r.Frequency = "monthly"
	}
	tagsBytes, _ := json.Marshal(r.Tags)
	enInt := 0
	if r.Enabled {
		enInt = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE recurring_rules
		SET name = ?, tx_type = ?, amount = ?, currency = ?, merchant = ?, category_id = ?,
		    payment_method = ?, tags_json = ?, note = ?, frequency = ?, day_of_week = ?,
		    day_of_month = ?, next_run_date = ?, last_run_date = ?, enabled = ?
		WHERE id = ?`,
		r.Name, r.TxType, r.Amount, strings.ToUpper(r.Currency), r.Merchant, r.CategoryID,
		r.PaymentMethod, string(tagsBytes), r.Note, r.Frequency, r.DayOfWeek,
		r.DayOfMonth, r.NextRunDate, r.LastRunDate, enInt, r.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteRecurringRule(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM recurring_rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
