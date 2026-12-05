package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"time"
)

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
