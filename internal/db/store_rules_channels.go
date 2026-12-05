package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"time"
)

// --- Rules ---

func (s *Store) ListRules(ctx context.Context) ([]domain.Rule, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, scope, rule_type, pattern, match_type, action_json, priority, enabled, created_at
		FROM rules ORDER BY priority ASC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Rule, 0)
	for rows.Next() {
		var r domain.Rule
		var actionJSON string
		var enabledInt int
		if err := rows.Scan(
			&r.ID, &r.Name, &r.Scope, &r.RuleType, &r.Pattern, &r.MatchType,
			&actionJSON, &r.Priority, &enabledInt, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(actionJSON), &r.Action)
		r.Enabled = enabledInt != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateRule(ctx context.Context, r *domain.Rule) error {
	if r.ID == "" {
		r.ID = "rule_" + uuid.NewString()[:8]
	}
	if r.Scope == "" {
		r.Scope = "all"
	}
	if r.MatchType == "" {
		r.MatchType = "contains"
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	actionBytes, _ := json.Marshal(r.Action)
	enabledInt := 0
	if r.Enabled {
		enabledInt = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO rules (id, name, scope, rule_type, pattern, match_type, action_json, priority, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Name, r.Scope, r.RuleType, r.Pattern, r.MatchType,
		string(actionBytes), r.Priority, enabledInt, r.CreatedAt,
	)
	return err
}

func (s *Store) UpdateRule(ctx context.Context, r *domain.Rule) error {
	actionBytes, _ := json.Marshal(r.Action)
	enabledInt := 0
	if r.Enabled {
		enabledInt = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE rules
		SET name = ?, scope = ?, rule_type = ?, pattern = ?, match_type = ?,
		    action_json = ?, priority = ?, enabled = ?
		WHERE id = ?`,
		r.Name, r.Scope, r.RuleType, r.Pattern, r.MatchType,
		string(actionBytes), r.Priority, enabledInt, r.ID,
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

func (s *Store) DeleteRule(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Notification Channels ---

func (s *Store) ListChannels(ctx context.Context) ([]domain.NotificationChannel, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, type, config_json, events_json, enabled, created_at
		FROM notification_channels ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.NotificationChannel, 0)
	for rows.Next() {
		var ch domain.NotificationChannel
		var cfgJSON, evJSON string
		var enabledInt int
		if err := rows.Scan(&ch.ID, &ch.Name, &ch.Type, &cfgJSON, &evJSON, &enabledInt, &ch.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(cfgJSON), &ch.Config)
		_ = json.Unmarshal([]byte(evJSON), &ch.Events)
		if ch.Events == nil {
			ch.Events = []string{}
		}
		ch.Enabled = enabledInt != 0
		out = append(out, ch)
	}
	return out, rows.Err()
}

func (s *Store) GetChannel(ctx context.Context, id string) (*domain.NotificationChannel, error) {
	var ch domain.NotificationChannel
	var cfgJSON, evJSON string
	var enabledInt int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, type, config_json, events_json, enabled, created_at
		FROM notification_channels WHERE id = ?`, id,
	).Scan(&ch.ID, &ch.Name, &ch.Type, &cfgJSON, &evJSON, &enabledInt, &ch.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(cfgJSON), &ch.Config)
	_ = json.Unmarshal([]byte(evJSON), &ch.Events)
	ch.Enabled = enabledInt != 0
	return &ch, nil
}

func (s *Store) CreateChannel(ctx context.Context, ch *domain.NotificationChannel) error {
	if ch.ID == "" {
		ch.ID = "ch_" + uuid.NewString()[:8]
	}
	if ch.Events == nil {
		ch.Events = []string{}
	}
	if ch.CreatedAt.IsZero() {
		ch.CreatedAt = time.Now().UTC()
	}
	cfgBytes, _ := json.Marshal(ch.Config)
	evBytes, _ := json.Marshal(ch.Events)
	enabledInt := 0
	if ch.Enabled {
		enabledInt = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO notification_channels (id, name, type, config_json, events_json, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ch.ID, ch.Name, ch.Type, string(cfgBytes), string(evBytes), enabledInt, ch.CreatedAt,
	)
	return err
}

func (s *Store) UpdateChannel(ctx context.Context, ch *domain.NotificationChannel) error {
	if ch.Events == nil {
		ch.Events = []string{}
	}
	cfgBytes, _ := json.Marshal(ch.Config)
	evBytes, _ := json.Marshal(ch.Events)
	enabledInt := 0
	if ch.Enabled {
		enabledInt = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE notification_channels
		SET name = ?, type = ?, config_json = ?, events_json = ?, enabled = ?
		WHERE id = ?`,
		ch.Name, ch.Type, string(cfgBytes), string(evBytes), enabledInt, ch.ID,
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

func (s *Store) DeleteChannel(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- CSV Profiles ---

func (s *Store) ListCSVProfiles(ctx context.Context) ([]domain.CSVProfile, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, encoding, delimiter, skip_rows, date_column, merchant_column, amount_column,
		       type_column, expense_type_values, currency, payment_method, sign_mode, created_at
		FROM csv_profiles ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.CSVProfile, 0)
	for rows.Next() {
		var p domain.CSVProfile
		if err := rows.Scan(
			&p.ID, &p.Name, &p.Encoding, &p.Delimiter, &p.SkipRows,
			&p.DateColumn, &p.MerchantColumn, &p.AmountColumn,
			&p.TypeColumn, &p.ExpenseTypeValues, &p.Currency, &p.PaymentMethod, &p.SignMode, &p.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetCSVProfile(ctx context.Context, id string) (*domain.CSVProfile, error) {
	var p domain.CSVProfile
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, encoding, delimiter, skip_rows, date_column, merchant_column, amount_column,
		       type_column, expense_type_values, currency, payment_method, sign_mode, created_at
		FROM csv_profiles WHERE id = ?`, id,
	).Scan(
		&p.ID, &p.Name, &p.Encoding, &p.Delimiter, &p.SkipRows,
		&p.DateColumn, &p.MerchantColumn, &p.AmountColumn,
		&p.TypeColumn, &p.ExpenseTypeValues, &p.Currency, &p.PaymentMethod, &p.SignMode, &p.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) CreateCSVProfile(ctx context.Context, p *domain.CSVProfile) error {
	if p.ID == "" {
		p.ID = "csv_" + uuid.NewString()[:8]
	}
	if p.Encoding == "" {
		p.Encoding = "auto"
	}
	if p.Delimiter == "" {
		p.Delimiter = ","
	}
	if p.Currency == "" {
		p.Currency = "USD"
	}
	if p.SignMode == "" {
		p.SignMode = "positive_expense"
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO csv_profiles (id, name, encoding, delimiter, skip_rows, date_column, merchant_column, amount_column, type_column, expense_type_values, currency, payment_method, sign_mode, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Encoding, p.Delimiter, p.SkipRows, p.DateColumn, p.MerchantColumn,
		p.AmountColumn, p.TypeColumn, p.ExpenseTypeValues, p.Currency, p.PaymentMethod, p.SignMode, p.CreatedAt,
	)
	return err
}

func (s *Store) UpdateCSVProfile(ctx context.Context, p *domain.CSVProfile) error {
	if p.Delimiter == "" {
		p.Delimiter = ","
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE csv_profiles
		SET name = ?, encoding = ?, delimiter = ?, skip_rows = ?, date_column = ?,
		    merchant_column = ?, amount_column = ?, type_column = ?, expense_type_values = ?,
		    currency = ?, payment_method = ?, sign_mode = ?
		WHERE id = ?`,
		p.Name, p.Encoding, p.Delimiter, p.SkipRows, p.DateColumn,
		p.MerchantColumn, p.AmountColumn, p.TypeColumn, p.ExpenseTypeValues,
		p.Currency, p.PaymentMethod, p.SignMode, p.ID,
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

func (s *Store) DeleteCSVProfile(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM csv_profiles WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
