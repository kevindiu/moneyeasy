package db

import (
	"context"
	"database/sql"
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

func getSettingExec(ctx context.Context, q sqlExecutor, key string, dest any) error {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), dest)
}

func saveSettingExec(ctx context.Context, q sqlExecutor, key string, val any) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		INSERT INTO app_settings (key, value_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		key, string(b), time.Now().UTC(),
	)
	return err
}

func (s *Store) ImportConfig(ctx context.Context, cfg *domain.ConfigExport) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, c := range cfg.Categories {
		cat := c
		if cat.ID == "" {
			cat.ID = "cat_" + uuid.NewString()[:8]
		}
		if cat.Icon == "" {
			cat.Icon = "🏷️"
		}
		if cat.Color == "" {
			cat.Color = "#64748b"
		}
		if cat.CreatedAt.IsZero() {
			cat.CreatedAt = time.Now().UTC()
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO categories (id, name, icon, color, budget_monthly, sort_order, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				icon = excluded.icon,
				color = excluded.color,
				budget_monthly = excluded.budget_monthly,
				sort_order = excluded.sort_order`,
			cat.ID, cat.Name, cat.Icon, cat.Color, cat.BudgetMonthly, cat.SortOrder, cat.CreatedAt,
		); err != nil {
			return err
		}
	}

	for _, r := range cfg.Rules {
		rule := r
		if rule.ID == "" {
			rule.ID = "rule_" + uuid.NewString()[:8]
		}
		if rule.Scope == "" {
			rule.Scope = "all"
		}
		if rule.MatchType == "" {
			rule.MatchType = "contains"
		}
		if rule.CreatedAt.IsZero() {
			rule.CreatedAt = time.Now().UTC()
		}
		actionBytes, err := json.Marshal(rule.Action)
		if err != nil {
			return err
		}
		enabledInt := 0
		if rule.Enabled {
			enabledInt = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO rules (id, name, scope, rule_type, pattern, match_type, action_json, priority, enabled, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				scope = excluded.scope,
				rule_type = excluded.rule_type,
				pattern = excluded.pattern,
				match_type = excluded.match_type,
				action_json = excluded.action_json,
				priority = excluded.priority,
				enabled = excluded.enabled`,
			rule.ID, rule.Name, rule.Scope, rule.RuleType, rule.Pattern, rule.MatchType,
			string(actionBytes), rule.Priority, enabledInt, rule.CreatedAt,
		); err != nil {
			return err
		}
	}

	for _, ch := range cfg.Channels {
		channel := ch
		if channel.ID == "" {
			channel.ID = "ch_" + uuid.NewString()[:8]
		}
		if channel.Events == nil {
			channel.Events = []string{}
		}
		if channel.CreatedAt.IsZero() {
			channel.CreatedAt = time.Now().UTC()
		}
		// Preserve existing secrets when importing a masked config export.
		var prevCfgJSON string
		if err := tx.QueryRowContext(ctx, `SELECT config_json FROM notification_channels WHERE id = ?`, channel.ID).Scan(&prevCfgJSON); err == nil {
			var prevCfg domain.ChannelConfig
			if json.Unmarshal([]byte(prevCfgJSON), &prevCfg) == nil {
				if channel.Config.BotToken == "***" {
					channel.Config.BotToken = prevCfg.BotToken
				}
				if channel.Config.SMTPPassword == "***" {
					channel.Config.SMTPPassword = prevCfg.SMTPPassword
				}
				if channel.Config.Secret == "***" {
					channel.Config.Secret = prevCfg.Secret
				}
				if channel.Config.Params != nil && channel.Config.Params["custom_headers"] == "***" {
					params := make(map[string]string, len(channel.Config.Params))
					for k, v := range channel.Config.Params {
						params[k] = v
					}
					if prevCfg.Params != nil {
						params["custom_headers"] = prevCfg.Params["custom_headers"]
					} else {
						delete(params, "custom_headers")
					}
					channel.Config.Params = params
				}
			}
		} else if errors.Is(err, sql.ErrNoRows) {
			if channel.Config.BotToken == "***" {
				channel.Config.BotToken = ""
			}
			if channel.Config.SMTPPassword == "***" {
				channel.Config.SMTPPassword = ""
			}
			if channel.Config.Secret == "***" {
				channel.Config.Secret = ""
			}
			if channel.Config.Params != nil && channel.Config.Params["custom_headers"] == "***" {
				params := make(map[string]string, len(channel.Config.Params))
				for k, v := range channel.Config.Params {
					if k != "custom_headers" {
						params[k] = v
					}
				}
				channel.Config.Params = params
			}
		} else {
			return err
		}
		cfgBytes, err := json.Marshal(channel.Config)
		if err != nil {
			return err
		}
		evBytes, err := json.Marshal(channel.Events)
		if err != nil {
			return err
		}
		enabledInt := 0
		if channel.Enabled {
			enabledInt = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO notification_channels (id, name, type, config_json, events_json, enabled, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				type = excluded.type,
				config_json = excluded.config_json,
				events_json = excluded.events_json,
				enabled = excluded.enabled`,
			channel.ID, channel.Name, channel.Type, string(cfgBytes), string(evBytes), enabledInt, channel.CreatedAt,
		); err != nil {
			return err
		}
	}

	for _, p := range cfg.CSVProfiles {
		prof := p
		if prof.ID == "" {
			prof.ID = "csv_" + uuid.NewString()[:8]
		}
		if prof.Encoding == "" {
			prof.Encoding = "auto"
		}
		if prof.Delimiter == "" {
			prof.Delimiter = ","
		}
		if prof.Currency == "" {
			prof.Currency = "USD"
		}
		if prof.SignMode == "" {
			prof.SignMode = "positive_expense"
		}
		if prof.CreatedAt.IsZero() {
			prof.CreatedAt = time.Now().UTC()
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO csv_profiles (id, name, encoding, delimiter, skip_rows, date_column, merchant_column, amount_column, type_column, expense_type_values, currency, payment_method, sign_mode, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				encoding = excluded.encoding,
				delimiter = excluded.delimiter,
				skip_rows = excluded.skip_rows,
				date_column = excluded.date_column,
				merchant_column = excluded.merchant_column,
				amount_column = excluded.amount_column,
				type_column = excluded.type_column,
				expense_type_values = excluded.expense_type_values,
				currency = excluded.currency,
				payment_method = excluded.payment_method,
				sign_mode = excluded.sign_mode`,
			prof.ID, prof.Name, prof.Encoding, prof.Delimiter, prof.SkipRows, prof.DateColumn, prof.MerchantColumn,
			prof.AmountColumn, prof.TypeColumn, prof.ExpenseTypeValues, prof.Currency, prof.PaymentMethod, prof.SignMode, prof.CreatedAt,
		); err != nil {
			return err
		}
	}

	for _, rec := range cfg.RecurringRules {
		rule := rec
		if rule.ID == "" {
			rule.ID = "rec_" + uuid.NewString()[:10]
		}
		rule.TxType = domain.NormalizeTxType(rule.TxType)
		rule.Tags = domain.NormalizeTags(rule.Tags)
		if rule.Currency == "" {
			rule.Currency = "USD"
		}
		if rule.Frequency == "" {
			rule.Frequency = "monthly"
		}
		if rule.NextRunDate == "" {
			rule.NextRunDate = time.Now().UTC().Format("2006-01-02")
		}
		if rule.Frequency == "monthly" && rule.DayOfMonth <= 0 {
			if dt, err := time.Parse("2006-01-02", rule.NextRunDate); err == nil {
				d := dt.Day()
				if d > 28 {
					d = 28
				}
				rule.DayOfMonth = d
			}
		}
		if rule.CreatedAt.IsZero() {
			rule.CreatedAt = time.Now().UTC()
		}
		tagsBytes, err := json.Marshal(rule.Tags)
		if err != nil {
			return err
		}
		enInt := 0
		if rule.Enabled {
			enInt = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO recurring_rules (
				id, name, tx_type, amount, currency, merchant, category_id, payment_method,
				tags_json, note, frequency, day_of_week, day_of_month, next_run_date, last_run_date, enabled, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				tx_type = excluded.tx_type,
				amount = excluded.amount,
				currency = excluded.currency,
				merchant = excluded.merchant,
				category_id = excluded.category_id,
				payment_method = excluded.payment_method,
				tags_json = excluded.tags_json,
				note = excluded.note,
				frequency = excluded.frequency,
				day_of_week = excluded.day_of_week,
				day_of_month = excluded.day_of_month,
				next_run_date = excluded.next_run_date,
				last_run_date = excluded.last_run_date,
				enabled = excluded.enabled`,
			rule.ID, rule.Name, rule.TxType, rule.Amount, strings.ToUpper(rule.Currency), rule.Merchant, rule.CategoryID,
			rule.PaymentMethod, string(tagsBytes), rule.Note, rule.Frequency, rule.DayOfWeek, rule.DayOfMonth,
			rule.NextRunDate, rule.LastRunDate, enInt, rule.CreatedAt,
		); err != nil {
			return err
		}
	}

	if cfg.Settings.General.DefaultCurrency != "" {
		if err := saveSettingExec(ctx, tx, "general", cfg.Settings.General); err != nil {
			return err
		}
	}
	if cfg.Settings.LLM.Provider != "" {
		llmSet := cfg.Settings.LLM
		if llmSet.APIKey == "***" || llmSet.FallbackAPIKey == "***" {
			var prevLLM domain.LLMSettings
			prevErr := getSettingExec(ctx, tx, "llm", &prevLLM)
			if prevErr != nil && !errors.Is(prevErr, ErrNotFound) {
				return prevErr
			}
			if llmSet.APIKey == "***" {
				if prevErr == nil {
					llmSet.APIKey = prevLLM.APIKey
				} else {
					llmSet.APIKey = ""
				}
			}
			if llmSet.FallbackAPIKey == "***" {
				if prevErr == nil {
					llmSet.FallbackAPIKey = prevLLM.FallbackAPIKey
				} else {
					llmSet.FallbackAPIKey = ""
				}
			}
		}
		if err := saveSettingExec(ctx, tx, "llm", llmSet); err != nil {
			return err
		}
	}
	if cfg.Settings.Dedup.PushEmailWindowMinutes > 0 {
		if err := saveSettingExec(ctx, tx, "dedup", cfg.Settings.Dedup); err != nil {
			return err
		}
	}
	if cfg.Settings.Email.IMAPHost != "" || len(cfg.Settings.Email.Accounts) > 0 {
		emailSet := cfg.Settings.Email
		var prevEmail domain.EmailSettings
		if err := getSettingExec(ctx, tx, "email", &prevEmail); err == nil {
			prevEmail.NormalizeAccounts()
			prevByID := make(map[string]domain.IMAPAccount, len(prevEmail.Accounts))
			for _, pa := range prevEmail.Accounts {
				prevByID[pa.ID] = pa
			}
			if emailSet.IMAPPassword == "***" {
				emailSet.IMAPPassword = prevEmail.IMAPPassword
			}
			if len(emailSet.Accounts) > 0 {
				accounts := make([]domain.IMAPAccount, len(emailSet.Accounts))
				copy(accounts, emailSet.Accounts)
				for i := range accounts {
					if accounts[i].Password == "***" {
						if pa, ok := prevByID[accounts[i].ID]; ok {
							accounts[i].Password = pa.Password
						} else {
							accounts[i].Password = ""
						}
					}
				}
				emailSet.Accounts = accounts
			}
		} else if errors.Is(err, ErrNotFound) {
			if emailSet.IMAPPassword == "***" {
				emailSet.IMAPPassword = ""
			}
			if len(emailSet.Accounts) > 0 {
				accounts := make([]domain.IMAPAccount, len(emailSet.Accounts))
				copy(accounts, emailSet.Accounts)
				for i := range accounts {
					if accounts[i].Password == "***" {
						accounts[i].Password = ""
					}
				}
				emailSet.Accounts = accounts
			}
		} else {
			return err
		}
		if err := saveSettingExec(ctx, tx, "email", emailSet); err != nil {
			return err
		}
	}
	if cfg.Settings.Reports.Daily.Time != "" || cfg.Settings.Reports.Weekly.Time != "" || cfg.Settings.Reports.Monthly.Time != "" {
		if err := saveSettingExec(ctx, tx, "reports", cfg.Settings.Reports); err != nil {
			return err
		}
	}
	if cfg.Settings.Security.APIKey != "" {
		secSet := cfg.Settings.Security
		if secSet.APIKey == "***" {
			var prevSec domain.SecuritySettings
			if err := getSettingExec(ctx, tx, "security", &prevSec); err == nil {
				secSet.APIKey = prevSec.APIKey
			} else if !errors.Is(err, ErrNotFound) {
				return err
			} else {
				secSet.APIKey = ""
			}
		}
		if secSet.APIKey != "" {
			if err := saveSettingExec(ctx, tx, "security", secSet); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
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
