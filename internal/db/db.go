package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store wraps the SQLite database connection and provides persistence helpers.
type Store struct {
	db *sql.DB
}

// Open initializes the SQLite database at dbPath, runs migrations, and seeds defaults.
func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		dir := filepath.Dir(dbPath)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	sqlDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite handles concurrent readers well in WAL mode, while single writer pool avoids SQLITE_BUSY.
	sqlDB.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	}
	for _, p := range pragmas {
		if _, err := sqlDB.Exec(p); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("apply pragma %q: %w", p, err)
		}
	}

	s := &Store{db: sqlDB}
	if err := s.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := s.seedDefaults(context.Background()); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("seed defaults: %w", err)
	}

	return s, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	migrations := []string{
		"migrations/001_init.sql",
		"migrations/002_csv_and_email.sql",
	}
	for _, m := range migrations {
		sqlBytes, err := migrationsFS.ReadFile(m)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", m, err)
		}
		if _, err := s.db.Exec(string(sqlBytes)); err != nil {
			return fmt.Errorf("exec migration %s: %w", m, err)
		}
	}
	if err := s.ensureColumn("transactions", "tx_type", "TEXT NOT NULL DEFAULT 'expense'"); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_transactions_tx_type ON transactions(tx_type);`); err != nil {
		return fmt.Errorf("create tx_type index: %w", err)
	}
	return nil
}

func (s *Store) ensureColumn(table, column, colDef string) error {
	rows, err := s.db.Query(fmt.Sprintf(`PRAGMA table_info(%s);`, table))
	if err != nil {
		return fmt.Errorf("pragma table_info(%s): %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("scan table_info(%s): %w", table, err)
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := s.db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s;`, table, column, colDef)); err != nil {
		return fmt.Errorf("add column %s.%s: %w", table, column, err)
	}
	return nil
}

func (s *Store) seedDefaults(ctx context.Context) error {
	var catCount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM categories").Scan(&catCount); err != nil {
		return err
	}
	if catCount == 0 {
		defaults := []domain.Category{
			{ID: "cat_food", Name: "飲食", Icon: "🍜", Color: "#f97316", SortOrder: 1},
			{ID: "cat_konbini", Name: "便利店", Icon: "🏪", Color: "#0ea5e9", SortOrder: 2},
			{ID: "cat_transport", Name: "交通", Icon: "🚃", Color: "#22c55e", SortOrder: 3},
			{ID: "cat_shopping", Name: "購物", Icon: "🛍️", Color: "#ec4899", SortOrder: 4},
			{ID: "cat_entertainment", Name: "娛樂", Icon: "🎮", Color: "#a855f7", SortOrder: 5},
			{ID: "cat_daily", Name: "日用品", Icon: "🧻", Color: "#14b8a6", SortOrder: 6},
			{ID: "cat_medical", Name: "醫療", Icon: "💊", Color: "#ef4444", SortOrder: 7},
			{ID: "cat_utilities", Name: "居住水電", Icon: "🏠", Color: "#eab308", SortOrder: 8},
			{ID: "cat_other", Name: "其他", Icon: "📦", Color: "#64748b", SortOrder: 99},
		}
		for _, c := range defaults {
			c.CreatedAt = time.Now().UTC()
			if err := s.CreateCategory(ctx, &c); err != nil {
				return err
			}
		}
	}

	var ruleCount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM rules").Scan(&ruleCount); err != nil {
		return err
	}
	if ruleCount == 0 {
		defaultRules := []domain.Rule{
			{
				ID:        "rule_promo_jp",
				Name:      "日文推廣/廣告黑名單",
				Scope:     "push",
				RuleType:  "keyword_blacklist",
				Pattern:   "キャンペーン|クーポン|抽選|お得|ポイント付与|お知らせ|還元祭",
				MatchType: "regex",
				Action:    domain.RuleAction{Reason: "Promo/notification keyword blacklist"},
				Priority:  10,
				Enabled:   true,
				CreatedAt: time.Now().UTC(),
			},
			{
				ID:        "rule_konbini_cat",
				Name:      "日本便利店自動分類",
				Scope:     "all",
				RuleType:  "categorize",
				Pattern:   "セブン-イレブン|セブンイレブン|ローソン|ファミリーマート|7-Eleven|Lawson|FamilyMart|ミニストップ",
				MatchType: "regex",
				Action:    domain.RuleAction{CategoryID: "cat_konbini"},
				Priority:  20,
				Enabled:   true,
				CreatedAt: time.Now().UTC(),
			},
		}
		for _, r := range defaultRules {
			if err := s.CreateRule(ctx, &r); err != nil {
				return err
			}
		}
	}

	if err := s.seedSettingIfMissing(ctx, "general", domain.GeneralSettings{
		DefaultCurrency: "JPY",
		Timezone:        "Asia/Tokyo",
		PaymentMethods:  []string{"PayPay", "Credit Card", "Suica / IC", "Apple Pay", "Cash"},
	}); err != nil {
		return err
	}

	if err := s.seedSettingIfMissing(ctx, "llm", domain.LLMSettings{
		Provider:                  "gemini",
		Model:                     "gemini-2.5-flash",
		APIKey:                    "",
		BaseURL:                   "",
		ConfidenceThreshold:       0.7,
		CustomInstructions:        "PayPay 增值/チャージ、點數回贈(ポイント付与)、或 OTP 驗證碼通知唔算支出 (is_expense=false)。銀行扣款成功或商店消費通知先算支出。",
		ExtractionSystemPrompt:    llm.DefaultExtractionSystemPrompt,
		ReportSystemPrompt:        llm.DefaultReportSystemPrompt,
		CSVCategorizeSystemPrompt: llm.DefaultCSVCategorizeSystemPrompt,
	}); err != nil {
		return err
	}

	if err := s.seedSettingIfMissing(ctx, "dedup", domain.DedupSettings{
		PushEmailWindowMinutes: 15,
		CSVWindowDays:          3,
		EnableFuzzyMerchant:    true,
	}); err != nil {
		return err
	}

	if err := s.seedSettingIfMissing(ctx, "email", domain.EmailSettings{
		IMAPEnabled:         false,
		IMAPHost:            "imap.gmail.com",
		IMAPPort:            993,
		IMAPFolder:          "INBOX",
		PollIntervalMinutes: 5,
		SenderWhitelist:     []string{"paypay", "smbc-card", "rakuten-card", "amazon", "apple"},
		SubjectKeywords:     []string{},
	}); err != nil {
		return err
	}

	var csvCount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM csv_profiles").Scan(&csvCount); err != nil {
		return err
	}
	if csvCount == 0 {
		profiles := []domain.CSVProfile{
			{
				ID:                "csv_paypay_jp",
				Name:              "PayPay CSV (日本)",
				Encoding:          "auto",
				Delimiter:         ",",
				SkipRows:          0,
				DateColumn:        "取引日",
				MerchantColumn:    "取引先",
				AmountColumn:      "出金金額（円）",
				TypeColumn:        "取引内容",
				ExpenseTypeValues: "支払い",
				Currency:          "JPY",
				PaymentMethod:     "PayPay",
				SignMode:          "positive_expense",
				CreatedAt:         time.Now().UTC(),
			},
			{
				ID:             "csv_rakuten_jp",
				Name:           "樂天卡 Rakuten Card CSV",
				Encoding:       "auto",
				Delimiter:      ",",
				SkipRows:       0,
				DateColumn:     "利用日",
				MerchantColumn: "利用店名・商品名",
				AmountColumn:   "利用金額",
				Currency:       "JPY",
				PaymentMethod:  "Rakuten Card",
				SignMode:       "positive_expense",
				CreatedAt:      time.Now().UTC(),
			},
			{
				ID:             "csv_smbc_jp",
				Name:           "SMBC 三井住友卡 CSV",
				Encoding:       "auto",
				Delimiter:      ",",
				SkipRows:       1,
				DateColumn:     "0",
				MerchantColumn: "1",
				AmountColumn:   "2",
				Currency:       "JPY",
				PaymentMethod:  "SMBC Card",
				SignMode:       "positive_expense",
				CreatedAt:      time.Now().UTC(),
			},
			{
				ID:             "csv_generic",
				Name:           "通用信用卡 CSV (Generic)",
				Encoding:       "auto",
				Delimiter:      ",",
				SkipRows:       0,
				DateColumn:     "Date",
				MerchantColumn: "Merchant",
				AmountColumn:   "Amount",
				Currency:       "JPY",
				PaymentMethod:  "Credit Card",
				SignMode:       "positive_expense",
				CreatedAt:      time.Now().UTC(),
			},
		}
		for _, p := range profiles {
			if err := s.CreateCSVProfile(ctx, &p); err != nil {
				return err
			}
		}
	}

	if err := s.seedSettingIfMissing(ctx, "reports", domain.ReportSettings{
		Daily: domain.ReportScheduleConfig{
			Enabled:      false,
			Time:         "22:00",
			UseAISummary: false,
			ChannelIDs:   []string{},
		},
		Weekly: domain.ReportScheduleConfig{
			Enabled:      false,
			Time:         "21:00",
			DayOfWeek:    0,
			UseAISummary: true,
			ChannelIDs:   []string{},
		},
		Monthly: domain.ReportScheduleConfig{
			Enabled:      false,
			Time:         "09:00",
			DayOfMonth:   1,
			UseAISummary: true,
			ChannelIDs:   []string{},
		},
	}); err != nil {
		return err
	}

	apiKey := os.Getenv("INGEST_API_KEY")
	if apiKey == "" {
		apiKey = generateHexKey(24)
	}
	if err := s.seedSettingIfMissing(ctx, "security", domain.SecuritySettings{
		APIKey: apiKey,
	}); err != nil {
		return err
	}

	return nil
}

func (s *Store) seedSettingIfMissing(ctx context.Context, key string, val any) error {
	var existing string
	err := s.db.QueryRowContext(ctx, "SELECT value_json FROM app_settings WHERE key = ?", key).Scan(&existing)
	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO app_settings (key, value_json, updated_at) VALUES (?, ?, ?)",
		key, string(b), time.Now().UTC(),
	)
	return err
}

func generateHexKey(numBytes int) string {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("me_%d", time.Now().UnixNano())
	}
	return "me_" + hex.EncodeToString(b)
}
