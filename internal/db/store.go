package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kevindiu/moneyeasy/internal/domain"
)

var ErrNotFound = errors.New("not found")

// --- Categories ---

func (s *Store) ListCategories(ctx context.Context) ([]domain.Category, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, icon, color, budget_monthly, sort_order, created_at
		 FROM categories ORDER BY sort_order ASC, created_at ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Category, 0)
	for rows.Next() {
		var c domain.Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Icon, &c.Color, &c.BudgetMonthly, &c.SortOrder, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CreateCategory(ctx context.Context, c *domain.Category) error {
	if c.ID == "" {
		c.ID = "cat_" + uuid.NewString()[:8]
	}
	if c.Icon == "" {
		c.Icon = "🏷️"
	}
	if c.Color == "" {
		c.Color = "#64748b"
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO categories (id, name, icon, color, budget_monthly, sort_order, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.Icon, c.Color, c.BudgetMonthly, c.SortOrder, c.CreatedAt,
	)
	return err
}

func (s *Store) UpdateCategory(ctx context.Context, c *domain.Category) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE categories SET name = ?, icon = ?, color = ?, budget_monthly = ?, sort_order = ?
		 WHERE id = ?`,
		c.Name, c.Icon, c.Color, c.BudgetMonthly, c.SortOrder, c.ID,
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

func (s *Store) DeleteCategory(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM categories WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Transactions ---

type TransactionFilter struct {
	Month      string // YYYY-MM
	CategoryID string
	Source     string
	TxType     string
	Tag        string
	Query      string
	Limit      int
	Offset     int
	Location   *time.Location
}

func (s *Store) ListTransactions(ctx context.Context, f TransactionFilter) ([]domain.Transaction, error) {
	where := []string{"1=1"}
	args := make([]any, 0)

	if f.Month != "" {
		start, end, err := monthBounds(f.Month, f.Location)
		if err == nil {
			where = append(where, "t.occurred_at >= ? AND t.occurred_at < ?")
			args = append(args, start.UTC(), end.UTC())
		}
	}
	if f.CategoryID != "" {
		where = append(where, "t.category_id = ?")
		args = append(args, f.CategoryID)
	}
	if f.Source != "" {
		where = append(where, "t.source = ?")
		args = append(args, f.Source)
	}
	if f.TxType != "" {
		where = append(where, "COALESCE(t.tx_type, 'expense') = ?")
		args = append(args, domain.NormalizeTxType(f.TxType))
	}
	if f.Tag != "" {
		tagNeedle := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.Tag), "#")))
		if tagNeedle != "" {
			where = append(where, "LOWER(COALESCE(t.tags_json, '[]')) LIKE ?")
			args = append(args, "%\""+tagNeedle+"\"%")
		}
	}
	if f.Query != "" {
		q := "%" + strings.ToLower(strings.TrimSpace(f.Query)) + "%"
		where = append(where, "(LOWER(t.merchant) LIKE ? OR LOWER(t.note) LIKE ? OR LOWER(t.payment_method) LIKE ? OR LOWER(COALESCE(t.tags_json, '[]')) LIKE ?)")
		args = append(args, q, q, q, q)
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 100000 {
		limit = 100000
	}

	query := fmt.Sprintf(`
		SELECT t.id, COALESCE(t.tx_type, 'expense'), t.amount, t.currency, t.merchant, t.category_id,
		       COALESCE(c.name, ''), COALESCE(c.icon, ''), COALESCE(c.color, ''),
		       t.payment_method, t.occurred_at, t.source, t.is_reconciled, COALESCE(t.tags_json, '[]'), t.note,
		       t.created_at, t.updated_at
		FROM transactions t
		LEFT JOIN categories c ON t.category_id = c.id
		WHERE %s
		ORDER BY t.occurred_at DESC, t.created_at DESC
		LIMIT ? OFFSET ?`, strings.Join(where, " AND "))

	args = append(args, limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Transaction, 0)
	for rows.Next() {
		var t domain.Transaction
		var recInt int
		var tagsJSON string
		if err := rows.Scan(
			&t.ID, &t.TxType, &t.Amount, &t.Currency, &t.Merchant, &t.CategoryID,
			&t.CategoryName, &t.CategoryIcon, &t.CategoryColor,
			&t.PaymentMethod, &t.OccurredAt, &t.Source, &recInt, &tagsJSON, &t.Note,
			&t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, err
		}
		t.IsReconciled = recInt != 0
		t.Tags = parseTagsJSON(tagsJSON)
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListTransactionsInRange returns all transactions with occurred_at in [start, end).
func (s *Store) ListTransactionsInRange(ctx context.Context, start, end time.Time) ([]domain.Transaction, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, COALESCE(t.tx_type, 'expense'), t.amount, t.currency, t.merchant, t.category_id,
		       COALESCE(c.name, ''), COALESCE(c.icon, ''), COALESCE(c.color, ''),
		       t.payment_method, t.occurred_at, t.source, t.is_reconciled, COALESCE(t.tags_json, '[]'), t.note,
		       t.created_at, t.updated_at
		FROM transactions t
		LEFT JOIN categories c ON t.category_id = c.id
		WHERE t.occurred_at >= ? AND t.occurred_at < ?
		ORDER BY t.occurred_at DESC, t.created_at DESC`,
		start.UTC(), end.UTC(),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Transaction, 0)
	for rows.Next() {
		var t domain.Transaction
		var recInt int
		var tagsJSON string
		if err := rows.Scan(
			&t.ID, &t.TxType, &t.Amount, &t.Currency, &t.Merchant, &t.CategoryID,
			&t.CategoryName, &t.CategoryIcon, &t.CategoryColor,
			&t.PaymentMethod, &t.OccurredAt, &t.Source, &recInt, &tagsJSON, &t.Note,
			&t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, err
		}
		t.IsReconciled = recInt != 0
		t.Tags = parseTagsJSON(tagsJSON)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetTransaction(ctx context.Context, id string) (*domain.Transaction, error) {
	var t domain.Transaction
	var recInt int
	var tagsJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT t.id, COALESCE(t.tx_type, 'expense'), t.amount, t.currency, t.merchant, t.category_id,
		       COALESCE(c.name, ''), COALESCE(c.icon, ''), COALESCE(c.color, ''),
		       t.payment_method, t.occurred_at, t.source, t.is_reconciled, COALESCE(t.tags_json, '[]'), t.note,
		       t.created_at, t.updated_at
		FROM transactions t
		LEFT JOIN categories c ON t.category_id = c.id
		WHERE t.id = ?`, id,
	).Scan(
		&t.ID, &t.TxType, &t.Amount, &t.Currency, &t.Merchant, &t.CategoryID,
		&t.CategoryName, &t.CategoryIcon, &t.CategoryColor,
		&t.PaymentMethod, &t.OccurredAt, &t.Source, &recInt, &tagsJSON, &t.Note,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.IsReconciled = recInt != 0
	t.Tags = parseTagsJSON(tagsJSON)
	return &t, nil
}

func (s *Store) CreateTransaction(ctx context.Context, t *domain.Transaction) error {
	now := time.Now().UTC()
	if t.ID == "" {
		t.ID = "tx_" + uuid.NewString()[:12]
	}
	t.TxType = domain.NormalizeTxType(t.TxType)
	t.Tags = domain.NormalizeTags(t.Tags)
	if t.Currency == "" {
		t.Currency = "USD"
	}
	if t.Source == "" {
		t.Source = "manual"
	}
	if t.OccurredAt.IsZero() {
		t.OccurredAt = now
	}
	t.OccurredAt = t.OccurredAt.UTC()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	t.UpdatedAt = now

	recInt := 0
	if t.IsReconciled {
		recInt = 1
	}
	tagsBytes, _ := json.Marshal(t.Tags)

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO transactions (id, tx_type, amount, currency, merchant, category_id, payment_method, occurred_at, source, is_reconciled, tags_json, note, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.TxType, t.Amount, strings.ToUpper(t.Currency), t.Merchant, t.CategoryID, t.PaymentMethod,
		t.OccurredAt, t.Source, recInt, string(tagsBytes), t.Note, t.CreatedAt, t.UpdatedAt,
	)
	if err != nil {
		return err
	}
	// Populate joined category fields if available
	if loaded, err := s.GetTransaction(ctx, t.ID); err == nil {
		*t = *loaded
	}
	return nil
}

func (s *Store) UpdateTransaction(ctx context.Context, t *domain.Transaction) error {
	t.UpdatedAt = time.Now().UTC()
	t.TxType = domain.NormalizeTxType(t.TxType)
	t.Tags = domain.NormalizeTags(t.Tags)
	recInt := 0
	if t.IsReconciled {
		recInt = 1
	}
	tagsBytes, _ := json.Marshal(t.Tags)
	res, err := s.db.ExecContext(ctx,
		`UPDATE transactions
		 SET tx_type = ?, amount = ?, currency = ?, merchant = ?, category_id = ?, payment_method = ?,
		     occurred_at = ?, is_reconciled = ?, tags_json = ?, note = ?, updated_at = ?
		 WHERE id = ?`,
		t.TxType, t.Amount, strings.ToUpper(t.Currency), t.Merchant, t.CategoryID, t.PaymentMethod,
		t.OccurredAt.UTC(), recInt, string(tagsBytes), t.Note, t.UpdatedAt, t.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	if loaded, err := s.GetTransaction(ctx, t.ID); err == nil {
		*t = *loaded
	}
	return nil
}

func (s *Store) DeleteTransaction(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM transactions WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// FindDuplicateTransaction checks for an existing transaction with matching amount and currency within window.
func (s *Store) FindDuplicateTransaction(ctx context.Context, amount float64, currency string, occurredAt time.Time, window time.Duration) (*domain.Transaction, error) {
	matches, err := s.FindTransactionsInWindow(ctx, amount, currency, occurredAt, window)
	if err != nil {
		return nil, err
	}
	if len(matches) > 0 {
		return &matches[0], nil
	}
	return nil, nil
}

// FindTransactionsInWindow returns all transactions matching amount and currency within [centerTime-window, centerTime+window].
func (s *Store) FindTransactionsInWindow(ctx context.Context, amount float64, currency string, centerTime time.Time, window time.Duration) ([]domain.Transaction, error) {
	if window <= 0 {
		window = 15 * time.Minute
	}
	start := centerTime.UTC().Add(-window)
	end := centerTime.UTC().Add(window)

	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, COALESCE(t.tx_type, 'expense'), t.amount, t.currency, t.merchant, t.category_id,
		       COALESCE(c.name, ''), COALESCE(c.icon, ''), COALESCE(c.color, ''),
		       t.payment_method, t.occurred_at, t.source, t.is_reconciled, COALESCE(t.tags_json, '[]'), t.note, t.created_at, t.updated_at
		FROM transactions t
		LEFT JOIN categories c ON t.category_id = c.id
		WHERE UPPER(t.currency) = UPPER(?) AND t.occurred_at >= ? AND t.occurred_at <= ?
		ORDER BY t.occurred_at DESC`,
		currency, start, end,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Transaction, 0)
	for rows.Next() {
		var t domain.Transaction
		var recInt int
		var tagsJSON string
		if err := rows.Scan(
			&t.ID, &t.TxType, &t.Amount, &t.Currency, &t.Merchant, &t.CategoryID,
			&t.CategoryName, &t.CategoryIcon, &t.CategoryColor,
			&t.PaymentMethod, &t.OccurredAt, &t.Source, &recInt, &tagsJSON, &t.Note, &t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, err
		}
		t.IsReconciled = recInt != 0
		t.Tags = parseTagsJSON(tagsJSON)
		if math.Abs(t.Amount-amount) < 0.01 {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

// MarkTransactionReconciled marks an existing transaction as reconciled and optionally appends a note.
func (s *Store) MarkTransactionReconciled(ctx context.Context, id string, noteAppend string) (*domain.Transaction, error) {
	tx, err := s.GetTransaction(ctx, id)
	if err != nil {
		return nil, err
	}
	tx.IsReconciled = true
	if strings.TrimSpace(noteAppend) != "" {
		if tx.Note == "" {
			tx.Note = strings.TrimSpace(noteAppend)
		} else if !strings.Contains(tx.Note, strings.TrimSpace(noteAppend)) {
			tx.Note = tx.Note + " | " + strings.TrimSpace(noteAppend)
		}
	}
	if err := s.UpdateTransaction(ctx, tx); err != nil {
		return nil, err
	}
	return tx, nil
}

// --- Raw Events ---

type EventFilter struct {
	Status string
	Source string
	Limit  int
	Offset int
}

func (s *Store) ListRawEvents(ctx context.Context, f EventFilter) ([]domain.RawEvent, error) {
	where := []string{"1=1"}
	args := make([]any, 0)

	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, f.Status)
	}
	if f.Source != "" {
		where = append(where, "source = ?")
		args = append(args, f.Source)
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 100000 {
		limit = 100000
	}

	query := fmt.Sprintf(`
		SELECT id, source, app_name, raw_payload, dedup_hash, status, llm_provider,
		       llm_result_json, skip_reason, confidence, transaction_id, created_at, processed_at
		FROM raw_events
		WHERE %s
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?`, strings.Join(where, " AND "))

	args = append(args, limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.RawEvent, 0)
	for rows.Next() {
		ev, err := scanRawEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) GetRawEvent(ctx context.Context, id string) (*domain.RawEvent, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, source, app_name, raw_payload, dedup_hash, status, llm_provider,
		       llm_result_json, skip_reason, confidence, transaction_id, created_at, processed_at
		FROM raw_events WHERE id = ?`, id)
	ev, err := scanRawEvent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanRawEvent(sc scanner) (domain.RawEvent, error) {
	var ev domain.RawEvent
	var txID sql.NullString
	var procAt sql.NullTime
	err := sc.Scan(
		&ev.ID, &ev.Source, &ev.AppName, &ev.RawPayload, &ev.DedupHash, &ev.Status,
		&ev.LLMProvider, &ev.LLMResultJSON, &ev.SkipReason, &ev.Confidence,
		&txID, &ev.CreatedAt, &procAt,
	)
	if err != nil {
		return ev, err
	}
	if txID.Valid {
		v := txID.String
		ev.TransactionID = &v
	}
	if procAt.Valid {
		t := procAt.Time
		ev.ProcessedAt = &t
	}
	return ev, nil
}

func (s *Store) CreateRawEvent(ctx context.Context, ev *domain.RawEvent) error {
	if ev.ID == "" {
		ev.ID = "evt_" + uuid.NewString()[:12]
	}
	if ev.Status == "" {
		ev.Status = domain.EventStatusPending
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO raw_events (id, source, app_name, raw_payload, dedup_hash, status, llm_provider, llm_result_json, skip_reason, confidence, transaction_id, created_at, processed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.Source, ev.AppName, ev.RawPayload, ev.DedupHash, string(ev.Status),
		ev.LLMProvider, ev.LLMResultJSON, ev.SkipReason, ev.Confidence, ev.TransactionID,
		ev.CreatedAt, ev.ProcessedAt,
	)
	return err
}

func (s *Store) UpdateRawEvent(ctx context.Context, ev *domain.RawEvent) error {
	now := time.Now().UTC()
	if ev.ProcessedAt == nil {
		ev.ProcessedAt = &now
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE raw_events
		SET status = ?, llm_provider = ?, llm_result_json = ?, skip_reason = ?,
		    confidence = ?, transaction_id = ?, processed_at = ?
		WHERE id = ?`,
		string(ev.Status), ev.LLMProvider, ev.LLMResultJSON, ev.SkipReason,
		ev.Confidence, ev.TransactionID, ev.ProcessedAt, ev.ID,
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

func (s *Store) DeleteRawEvent(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM raw_events WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// FindRecentEventByHash finds an already processed event with the same hash within window.
func (s *Store) FindRecentEventByHash(ctx context.Context, excludeID, hash string, window time.Duration) (*domain.RawEvent, error) {
	if hash == "" {
		return nil, nil
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	cutoff := time.Now().UTC().Add(-window)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, source, app_name, raw_payload, dedup_hash, status, llm_provider,
		       llm_result_json, skip_reason, confidence, transaction_id, created_at, processed_at
		FROM raw_events
		WHERE dedup_hash = ? AND id != ? AND created_at >= ? AND status IN ('recorded', 'needs_review', 'skipped', 'reconciled')
		ORDER BY created_at DESC LIMIT 1`,
		hash, excludeID, cutoff,
	)
	ev, err := scanRawEvent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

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

// --- Settings ---

func (s *Store) GetSetting(ctx context.Context, key string, dest any) error {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), dest)
}

func (s *Store) SaveSetting(ctx context.Context, key string, val any) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO app_settings (key, value_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		key, string(b), time.Now().UTC(),
	)
	return err
}

func (s *Store) GetAllSettings(ctx context.Context) (domain.AllSettings, error) {
	var out domain.AllSettings
	if err := s.GetSetting(ctx, "general", &out.General); err != nil && !errors.Is(err, ErrNotFound) {
		return out, err
	}
	if err := s.GetSetting(ctx, "llm", &out.LLM); err != nil && !errors.Is(err, ErrNotFound) {
		return out, err
	}
	if err := s.GetSetting(ctx, "dedup", &out.Dedup); err != nil && !errors.Is(err, ErrNotFound) {
		return out, err
	}
	if err := s.GetSetting(ctx, "email", &out.Email); err != nil && !errors.Is(err, ErrNotFound) {
		return out, err
	}
	if err := s.GetSetting(ctx, "reports", &out.Reports); err != nil && !errors.Is(err, ErrNotFound) {
		return out, err
	}
	if err := s.GetSetting(ctx, "security", &out.Security); err != nil && !errors.Is(err, ErrNotFound) {
		return out, err
	}
	return out, nil
}

func (s *Store) RotateAPIKey(ctx context.Context) (string, error) {
	newKey := generateHexKey(24)
	if err := s.SaveSetting(ctx, "security", domain.SecuritySettings{APIKey: newKey}); err != nil {
		return "", err
	}
	return newKey, nil
}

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

	start, end, label, monthStr, bucketMode, err := dashboardBounds(normPeriod, strings.TrimSpace(anchor), loc, now)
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
		Period:             normPeriod,
		Label:              label,
		Month:              monthStr,
		Currency:           general.DefaultCurrency,
		CategoryBreakdown:  make([]domain.CategorySpend, 0),
		DailyTrend:         make([]domain.DailySpend, 0),
		RecentTransactions: make([]domain.Transaction, 0),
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

func dashboardBounds(period, anchor string, loc *time.Location, now time.Time) (start, end time.Time, label, monthStr, bucketMode string, err error) {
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
