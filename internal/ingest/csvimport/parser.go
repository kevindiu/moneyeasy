package csvimport

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kevindiu/moneyeasy/internal/domain"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

// ParsedRow represents a single parsed CSV row ready for reconciliation or skip reporting.
type ParsedRow struct {
	RowNumber  int       `json:"row_number"`
	DateRaw    string    `json:"date_raw"`
	OccurredAt time.Time `json:"occurred_at"`
	Merchant   string    `json:"merchant"`
	TxType     string    `json:"tx_type,omitempty"`
	Amount     float64   `json:"amount"`
	Currency   string    `json:"currency"`
	RawLine    string    `json:"raw_line"`
	Skipped    bool      `json:"skipped"`
	SkipReason string    `json:"skip_reason,omitempty"`
}

// DecodeBytes decodes UTF-8 (stripping BOM) or Japanese Shift-JIS CSV bytes.
func DecodeBytes(raw []byte, encoding string) (string, string, error) {
	// Strip UTF-8 BOM if present
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})

	enc := strings.ToLower(strings.TrimSpace(encoding))
	switch enc {
	case "utf-8", "utf8":
		return string(raw), "utf-8", nil
	case "shift-jis", "shift_jis", "sjis", "cp932":
		out, err := decodeShiftJIS(raw)
		if err != nil {
			return "", "", err
		}
		return out, "shift-jis", nil
	default: // auto
		if utf8.Valid(raw) {
			return string(raw), "utf-8", nil
		}
		out, err := decodeShiftJIS(raw)
		if err == nil {
			return out, "shift-jis", nil
		}
		return string(raw), "utf-8-lossy", nil
	}
}

func decodeShiftJIS(raw []byte) (string, error) {
	r := transform.NewReader(bytes.NewReader(raw), japanese.ShiftJIS.NewDecoder())
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ParseCSV parses CSV content according to a configurable CSVProfile.
func ParseCSV(raw []byte, profile domain.CSVProfile, loc *time.Location) ([]ParsedRow, string, error) {
	if loc == nil {
		loc = time.UTC
	}
	text, detectedEnc, err := DecodeBytes(raw, profile.Encoding)
	if err != nil {
		return nil, "", fmt.Errorf("decode csv: %w", err)
	}

	reader := csv.NewReader(strings.NewReader(text))
	if profile.Delimiter != "" {
		runes := []rune(profile.Delimiter)
		if len(runes) > 0 {
			reader.Comma = runes[0]
		}
	}
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true

	records, err := reader.ReadAll()
	if err != nil {
		return nil, detectedEnc, fmt.Errorf("parse csv: %w", err)
	}
	if len(records) <= profile.SkipRows {
		return []ParsedRow{}, detectedEnc, nil
	}
	records = records[profile.SkipRows:]
	if len(records) == 0 {
		return []ParsedRow{}, detectedEnc, nil
	}

	useNumericIndex := isNumericCol(profile.DateColumn) && isNumericCol(profile.AmountColumn)
	var headerIdx map[string]int
	startRow := 0
	if !useNumericIndex {
		headerIdx = make(map[string]int, len(records[0]))
		for i, col := range records[0] {
			headerIdx[normalizeColName(col)] = i
		}
		startRow = 1
	}

	dateIdx := resolveColumnIndex(profile.DateColumn, headerIdx)
	merchantIdx := resolveColumnIndex(profile.MerchantColumn, headerIdx)
	amountIdx := resolveColumnIndex(profile.AmountColumn, headerIdx)
	typeIdx := resolveColumnIndex(profile.TypeColumn, headerIdx)

	if dateIdx < 0 || amountIdx < 0 {
		return nil, detectedEnc, fmt.Errorf("無法對應欄位 (date=%q idx=%d, amount=%q idx=%d)", profile.DateColumn, dateIdx, profile.AmountColumn, amountIdx)
	}

	allowedTypes := splitCSVValues(profile.ExpenseTypeValues)
	currency := strings.ToUpper(strings.TrimSpace(profile.Currency))
	if currency == "" {
		currency = "USD"
	}

	rows := make([]ParsedRow, 0, len(records)-startRow)
	for idx := startRow; idx < len(records); idx++ {
		rec := records[idx]
		if len(rec) == 0 || isBlankRecord(rec) {
			continue
		}
		rowNum := idx + profile.SkipRows + 1
		rawLine := strings.Join(rec, ",")

		row := ParsedRow{
			RowNumber: rowNum,
			TxType:    domain.TxTypeExpense,
			Currency:  currency,
			RawLine:   rawLine,
		}

		if typeIdx >= 0 && len(allowedTypes) > 0 {
			val := strings.TrimSpace(cellAt(rec, typeIdx))
			if !matchesAnyType(val, allowedTypes) {
				row.Skipped = true
				row.SkipReason = fmt.Sprintf("取引類型略過 (%s)", val)
				rows = append(rows, row)
				continue
			}
		}

		dateRaw := strings.TrimSpace(cellAt(rec, dateIdx))
		row.DateRaw = dateRaw
		row.Merchant = strings.TrimSpace(cellAt(rec, merchantIdx))

		amtRaw := strings.TrimSpace(cellAt(rec, amountIdx))
		parsedAmt, ok := parseAmount(amtRaw)
		if !ok {
			row.Skipped = true
			row.SkipReason = fmt.Sprintf("金額無效 (%q)", amtRaw)
			rows = append(rows, row)
			continue
		}

		if strings.EqualFold(profile.SignMode, "negative_expense") {
			if parsedAmt > 0 {
				row.Skipped = true
				row.TxType = domain.TxTypeIncome
				row.Amount = parsedAmt
				row.SkipReason = "非負數支出（入帳/增值，可手動改為匯入）"
				if dt, err := parseCSVDate(dateRaw, loc); err == nil {
					row.OccurredAt = dt.UTC()
				}
				rows = append(rows, row)
				continue
			}
			if parsedAmt == 0 {
				row.Skipped = true
				row.SkipReason = "金額為 0"
				rows = append(rows, row)
				continue
			}
			parsedAmt = -parsedAmt
		} else {
			if parsedAmt < 0 {
				row.Skipped = true
				row.TxType = domain.TxTypeRefund
				row.Amount = -parsedAmt
				row.SkipReason = "負數金額（退款/回贈，可手動改為匯入）"
				if dt, err := parseCSVDate(dateRaw, loc); err == nil {
					row.OccurredAt = dt.UTC()
				}
				rows = append(rows, row)
				continue
			}
			if parsedAmt == 0 {
				row.Skipped = true
				row.SkipReason = "金額為 0"
				rows = append(rows, row)
				continue
			}
		}
		row.Amount = parsedAmt

		dt, err := parseCSVDate(dateRaw, loc)
		if err != nil {
			row.Skipped = true
			row.SkipReason = fmt.Sprintf("日期無法解析 (%q)", dateRaw)
			rows = append(rows, row)
			continue
		}
		row.OccurredAt = dt.UTC()
		rows = append(rows, row)
	}

	return rows, detectedEnc, nil
}

func normalizeColName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "\ufeff")
	return strings.ToLower(s)
}

func isNumericCol(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

func resolveColumnIndex(col string, headerIdx map[string]int) int {
	col = strings.TrimSpace(col)
	if col == "" {
		return -1
	}
	if n, err := strconv.Atoi(col); err == nil && n >= 0 {
		return n
	}
	if headerIdx == nil {
		return -1
	}
	if idx, ok := headerIdx[normalizeColName(col)]; ok {
		return idx
	}
	// Substring fallback if header has minor spacing/units differences
	norm := normalizeColName(col)
	for k, idx := range headerIdx {
		if strings.Contains(k, norm) || strings.Contains(norm, k) {
			return idx
		}
	}
	return -1
}

func cellAt(rec []string, idx int) string {
	if idx < 0 || idx >= len(rec) {
		return ""
	}
	return rec[idx]
}

func isBlankRecord(rec []string) bool {
	for _, c := range rec {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func splitCSVValues(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func matchesAnyType(val string, allowed []string) bool {
	for _, a := range allowed {
		if strings.EqualFold(val, a) || strings.Contains(strings.ToLower(val), strings.ToLower(a)) {
			return true
		}
	}
	return false
}

func parseAmount(raw string) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "-" {
		return 0, false
	}
	parenNegative := strings.HasPrefix(trimmed, "(") && strings.HasSuffix(trimmed, ")")
	var b strings.Builder
	for _, r := range trimmed {
		switch {
		case r >= '０' && r <= '９':
			b.WriteRune('0' + (r - '０'))
		case r == '－' || r == '−':
			b.WriteRune('-')
		case (r >= '0' && r <= '9') || r == '.' || r == '-':
			b.WriteRune(r)
		}
	}
	cleaned := b.String()
	if cleaned == "" || cleaned == "-" {
		return 0, false
	}
	v, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, false
	}
	if parenNegative && v > 0 {
		v = -v
	}
	return v, true
}

func parseCSVDate(raw string, loc *time.Location) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	// Normalize Japanese date characters
	repl := strings.NewReplacer("年", "/", "月", "/", "日", "", "時", ":", "分", ":", "秒", "")
	norm := strings.TrimSpace(repl.Replace(raw))

	layouts := []string{
		time.RFC3339,
		"2006/01/02 15:04:05",
		"2006/1/2 15:04:05",
		"2006/01/02 15:04",
		"2006/1/2 15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006/01/02",
		"2006/1/2",
		"2006-01-02",
		"2006-1-2",
		"01/02/2006",
		"1/2/2006",
	}
	for _, layout := range layouts {
		if layout == time.RFC3339 {
			if t, err := time.Parse(layout, norm); err == nil {
				return t, nil
			}
		} else {
			if t, err := time.ParseInLocation(layout, norm, loc); err == nil {
				return t, nil
			}
		}
	}
	return time.Time{}, fmt.Errorf("unsupported date format: %s", raw)
}
