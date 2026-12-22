package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"strings"
	"time"
)

// --- Raw Events ---

type EventFilter struct {
	Status string
	Source string
	Query  string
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
	if q := strings.TrimSpace(f.Query); q != "" {
		needle := "%" + strings.ToLower(q) + "%"
		where = append(where, "(LOWER(app_name) LIKE ? OR LOWER(raw_payload) LIKE ? OR LOWER(skip_reason) LIKE ?)")
		args = append(args, needle, needle, needle)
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

// DeleteRawEventsByStatuses bulk-deletes raw_events matching any of the provided statuses.
// Transactions are untouched (raw_events references transactions, not vice versa).
func (s *Store) DeleteRawEventsByStatuses(ctx context.Context, statuses []domain.RawEventStatus) (int64, error) {
	if len(statuses) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(statuses))
	args := make([]any, len(statuses))
	for i, st := range statuses {
		placeholders[i] = "?"
		args[i] = string(st)
	}
	query := fmt.Sprintf(`DELETE FROM raw_events WHERE status IN (%s)`, strings.Join(placeholders, ","))
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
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

// PruneOldRawEvents deletes terminal raw_events older than olderThan while preserving pending and needs_review items.
func (s *Store) PruneOldRawEvents(ctx context.Context, olderThan time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM raw_events
		WHERE created_at < ? AND status IN ('recorded', 'reconciled', 'skipped', 'duplicate')`,
		olderThan.UTC(),
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
