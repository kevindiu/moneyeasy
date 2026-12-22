package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"math"
	"strings"
	"time"
)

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
	Month         string // YYYY-MM
	FromDate      string // YYYY-MM-DD (inclusive)
	ToDate        string // YYYY-MM-DD (inclusive)
	CategoryID    string
	PaymentMethod string
	Reconciled    string // "true", "false", or ""
	Source        string
	TxType        string
	Tag           string
	Query         string
	Sort          string // "date_desc" (default), "date_asc", "amount_desc", "amount_asc"
	Limit         int
	Offset        int
	Location      *time.Location
}

func buildTransactionWhere(f TransactionFilter) (string, []any) {
	where := []string{"1=1"}
	args := make([]any, 0)
	loc := f.Location
	if loc == nil {
		loc = time.UTC
	}

	if f.FromDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(f.FromDate), loc); err == nil {
			where = append(where, "t.occurred_at >= ?")
			args = append(args, t.UTC())
		}
	}
	if f.ToDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(f.ToDate), loc); err == nil {
			where = append(where, "t.occurred_at < ?")
			args = append(args, t.AddDate(0, 0, 1).UTC())
		}
	}
	if f.FromDate == "" && f.ToDate == "" && f.Month != "" {
		start, end, err := monthBounds(f.Month, loc)
		if err == nil {
			where = append(where, "t.occurred_at >= ? AND t.occurred_at < ?")
			args = append(args, start.UTC(), end.UTC())
		}
	}
	if f.CategoryID != "" {
		where = append(where, "t.category_id = ?")
		args = append(args, f.CategoryID)
	}
	if f.PaymentMethod != "" {
		where = append(where, "LOWER(t.payment_method) = LOWER(?)")
		args = append(args, strings.TrimSpace(f.PaymentMethod))
	}
	switch strings.ToLower(strings.TrimSpace(f.Reconciled)) {
	case "true":
		where = append(where, "t.is_reconciled != 0")
	case "false":
		where = append(where, "t.is_reconciled = 0")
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
		where = append(where, "(LOWER(t.merchant) LIKE ? OR LOWER(COALESCE(t.branch, '')) LIKE ? OR LOWER(t.note) LIKE ? OR LOWER(t.payment_method) LIKE ? OR LOWER(COALESCE(t.tags_json, '[]')) LIKE ?)")
		args = append(args, q, q, q, q, q)
	}
	return strings.Join(where, " AND "), args
}

func (s *Store) SummarizeTransactions(ctx context.Context, f TransactionFilter) (*domain.TransactionSummary, error) {
	whereSQL, args := buildTransactionWhere(f)
	query := fmt.Sprintf(`
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE
				WHEN COALESCE(t.tx_type, 'expense') = 'expense' THEN t.amount
				WHEN COALESCE(t.tx_type, 'expense') = 'refund' THEN -t.amount
				ELSE 0
			END), 0),
			COALESCE(SUM(CASE WHEN COALESCE(t.tx_type, 'expense') = 'income' THEN t.amount ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN COALESCE(t.tx_type, 'expense') = 'refund' THEN t.amount ELSE 0 END), 0)
		FROM transactions t
		WHERE %s`, whereSQL)
	var sum domain.TransactionSummary
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&sum.Count, &sum.NetSpend, &sum.IncomeTotal, &sum.RefundTotal); err != nil {
		return nil, err
	}
	return &sum, nil
}

func (s *Store) ListTransactions(ctx context.Context, f TransactionFilter) ([]domain.Transaction, error) {
	whereSQL, args := buildTransactionWhere(f)

	orderBy := "t.occurred_at DESC, t.created_at DESC"
	switch strings.ToLower(strings.TrimSpace(f.Sort)) {
	case "date_asc":
		orderBy = "t.occurred_at ASC, t.created_at ASC"
	case "amount_desc":
		orderBy = "t.amount DESC, t.occurred_at DESC"
	case "amount_asc":
		orderBy = "t.amount ASC, t.occurred_at DESC"
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 100000 {
		limit = 100000
	}

	query := fmt.Sprintf(`
		SELECT t.id, COALESCE(t.tx_type, 'expense'), t.amount, t.currency, t.merchant, COALESCE(t.branch, ''), t.category_id,
		       COALESCE(c.name, ''), COALESCE(c.icon, ''), COALESCE(c.color, ''),
		       t.payment_method, t.occurred_at, t.source, t.is_reconciled, COALESCE(t.tags_json, '[]'), t.note,
		       t.created_at, t.updated_at
		FROM transactions t
		LEFT JOIN categories c ON t.category_id = c.id
		WHERE %s
		ORDER BY %s
		LIMIT ? OFFSET ?`, whereSQL, orderBy)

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
			&t.ID, &t.TxType, &t.Amount, &t.Currency, &t.Merchant, &t.Branch, &t.CategoryID,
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
		SELECT t.id, COALESCE(t.tx_type, 'expense'), t.amount, t.currency, t.merchant, COALESCE(t.branch, ''), t.category_id,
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
			&t.ID, &t.TxType, &t.Amount, &t.Currency, &t.Merchant, &t.Branch, &t.CategoryID,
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
		SELECT t.id, COALESCE(t.tx_type, 'expense'), t.amount, t.currency, t.merchant, COALESCE(t.branch, ''), t.category_id,
		       COALESCE(c.name, ''), COALESCE(c.icon, ''), COALESCE(c.color, ''),
		       t.payment_method, t.occurred_at, t.source, t.is_reconciled, COALESCE(t.tags_json, '[]'), t.note,
		       t.created_at, t.updated_at
		FROM transactions t
		LEFT JOIN categories c ON t.category_id = c.id
		WHERE t.id = ?`, id,
	).Scan(
		&t.ID, &t.TxType, &t.Amount, &t.Currency, &t.Merchant, &t.Branch, &t.CategoryID,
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
		`INSERT INTO transactions (id, tx_type, amount, currency, merchant, branch, category_id, payment_method, occurred_at, source, is_reconciled, tags_json, note, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.TxType, t.Amount, strings.ToUpper(t.Currency), t.Merchant, strings.TrimSpace(t.Branch), t.CategoryID, t.PaymentMethod,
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
		 SET tx_type = ?, amount = ?, currency = ?, merchant = ?, branch = ?, category_id = ?, payment_method = ?,
		     occurred_at = ?, is_reconciled = ?, tags_json = ?, note = ?, updated_at = ?
		 WHERE id = ?`,
		t.TxType, t.Amount, strings.ToUpper(t.Currency), t.Merchant, strings.TrimSpace(t.Branch), t.CategoryID, t.PaymentMethod,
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

// FindDuplicateTransaction checks for an existing transaction with matching type, amount, and currency within window.
func (s *Store) FindDuplicateTransaction(ctx context.Context, txType string, amount float64, currency string, occurredAt time.Time, window time.Duration) (*domain.Transaction, error) {
	matches, err := s.FindTransactionsInWindow(ctx, txType, amount, currency, occurredAt, window)
	if err != nil {
		return nil, err
	}
	if len(matches) > 0 {
		return &matches[0], nil
	}
	return nil, nil
}

// FindTransactionsInWindow returns all transactions matching type, amount, and currency within [centerTime-window, centerTime+window].
func (s *Store) FindTransactionsInWindow(ctx context.Context, txType string, amount float64, currency string, centerTime time.Time, window time.Duration) ([]domain.Transaction, error) {
	if window <= 0 {
		window = 15 * time.Minute
	}
	normType := domain.NormalizeTxType(txType)
	normCurrency := strings.ToUpper(strings.TrimSpace(currency))
	start := centerTime.UTC().Add(-window)
	end := centerTime.UTC().Add(window)

	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, COALESCE(t.tx_type, 'expense'), t.amount, t.currency, t.merchant, COALESCE(t.branch, ''), t.category_id,
		       COALESCE(c.name, ''), COALESCE(c.icon, ''), COALESCE(c.color, ''),
		       t.payment_method, t.occurred_at, t.source, t.is_reconciled, COALESCE(t.tags_json, '[]'), t.note, t.created_at, t.updated_at
		FROM transactions t
		LEFT JOIN categories c ON t.category_id = c.id
		WHERE t.amount BETWEEN ? AND ? AND t.currency = ? AND COALESCE(t.tx_type, 'expense') = ? AND t.occurred_at >= ? AND t.occurred_at <= ?
		ORDER BY t.occurred_at DESC`,
		amount-0.01, amount+0.01, normCurrency, normType, start, end,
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
			&t.ID, &t.TxType, &t.Amount, &t.Currency, &t.Merchant, &t.Branch, &t.CategoryID,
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

// BulkDeleteTransactions deletes the specified transactions inside a single SQLite transaction.
func (s *Store) BulkDeleteTransactions(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	affected := 0
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM transactions WHERE id = ?`, id)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			affected += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return affected, nil
}

// BulkSetTransactionCategory updates category_id for the specified transactions inside a single SQLite transaction.
func (s *Store) BulkSetTransactionCategory(ctx context.Context, ids []string, categoryID string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	catID := strings.TrimSpace(categoryID)
	now := time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	affected := 0
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		res, err := tx.ExecContext(ctx, `UPDATE transactions SET category_id = ?, updated_at = ? WHERE id = ?`, catID, now, id)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			affected += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return affected, nil
}

// BulkAddTransactionTag appends tag (deduplicated/normalized) to the specified transactions inside a single SQLite transaction.
func (s *Store) BulkAddTransactionTag(ctx context.Context, ids []string, tag string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	trimmedTag := strings.TrimSpace(tag)
	if trimmedTag == "" {
		return 0, nil
	}
	now := time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	affected := 0
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		var tagsJSON string
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(tags_json, '[]') FROM transactions WHERE id = ?`, id).Scan(&tagsJSON)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, err
		}
		merged := domain.NormalizeTags(append(parseTagsJSON(tagsJSON), trimmedTag))
		tagsBytes, err := json.Marshal(merged)
		if err != nil {
			return 0, err
		}
		res, err := tx.ExecContext(ctx, `UPDATE transactions SET tags_json = ?, updated_at = ? WHERE id = ?`, string(tagsBytes), now, id)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			affected += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return affected, nil
}

// MerchantDefault captures the most recently used normalized merchant/branch/category for a raw merchant key.
type MerchantDefault struct {
	Merchant   string
	Branch     string
	CategoryID string
}

// FindLatestMerchantDefaults loads recent transactions with meaningful categories (excluding cat_other)
// and indexes them by normalized merchant name (and merchant+branch when branch is present).
func (s *Store) FindLatestMerchantDefaults(ctx context.Context) (map[string]MerchantDefault, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT merchant, COALESCE(branch, ''), category_id
		FROM transactions
		WHERE merchant != '' AND category_id != '' AND category_id != 'cat_other'
		ORDER BY occurred_at DESC
		LIMIT 2000`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	normKey := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
	}

	out := make(map[string]MerchantDefault)
	for rows.Next() {
		var merchant, branch, catID string
		if err := rows.Scan(&merchant, &branch, &catID); err != nil {
			return nil, err
		}
		m := strings.TrimSpace(merchant)
		b := strings.TrimSpace(branch)
		c := strings.TrimSpace(catID)
		if m == "" || c == "" {
			continue
		}
		mk := normKey(m)
		if mk != "" {
			if _, exists := out[mk]; !exists {
				out[mk] = MerchantDefault{Merchant: m, CategoryID: c}
			}
		}
		if b != "" {
			mbk := normKey(m + " " + b)
			if _, exists := out[mbk]; !exists {
				out[mbk] = MerchantDefault{Merchant: m, Branch: b, CategoryID: c}
			}
		}
	}
	return out, rows.Err()
}
