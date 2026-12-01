package csvimport

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
)

// DetectResult contains the auto-inferred CSVProfile schema from sample CSV bytes.
type DetectResult struct {
	Profile          domain.CSVProfile `json:"profile"`
	DetectedEncoding string            `json:"detected_encoding"`
	Headers          []string          `json:"headers"`
	SampleRows       [][]string        `json:"sample_rows"`
	UsedLLM          bool              `json:"used_llm"`
}

// DetectProfile inspects the first rows of an unknown CSV file to infer delimiter, encoding,
// date/merchant/amount/type columns, and sign_mode. Uses deterministic heuristics first,
// falling back to LLM when configured and required columns are still ambiguous.
func DetectProfile(
	ctx context.Context,
	llmFactory LLMFactory,
	llmCfg domain.LLMSettings,
	defaultCurrency string,
	raw []byte,
) (*DetectResult, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("csv content is empty")
	}
	text, detectedEnc, err := DecodeBytes(raw, "auto")
	if err != nil {
		return nil, err
	}

	delimiter := detectDelimiter(text)
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	if len(delimiter) == 1 {
		reader.Comma = rune(delimiter[0])
	}

	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse csv: %w", err)
	}
	nonEmpty := make([][]string, 0, len(records))
	for _, r := range records {
		if !isBlankRecord(r) {
			nonEmpty = append(nonEmpty, r)
		}
		if len(nonEmpty) >= 8 {
			break
		}
	}
	if len(nonEmpty) == 0 {
		return nil, fmt.Errorf("csv has no readable rows")
	}

	if defaultCurrency == "" {
		defaultCurrency = "USD"
	}

	// Pick header row (first row with >=2 non-empty cells)
	headerIdx := 0
	for i, r := range nonEmpty {
		if countNonEmptyCells(r) >= 2 {
			headerIdx = i
			break
		}
	}
	headers := make([]string, len(nonEmpty[headerIdx]))
	for i, h := range nonEmpty[headerIdx] {
		headers[i] = strings.TrimSpace(h)
	}

	sampleRows := nonEmpty[headerIdx+1:]
	if len(sampleRows) > 5 {
		sampleRows = sampleRows[:5]
	}

	prof := domain.CSVProfile{
		Name:          "自動偵測 CSV 格式",
		Encoding:      detectedEnc,
		Delimiter:     delimiter,
		SkipRows:      headerIdx,
		Currency:      strings.ToUpper(defaultCurrency),
		PaymentMethod: "Credit Card",
		SignMode:      "positive_expense",
	}

	// Heuristic column matching across English / Chinese / Japanese headers
	for i, h := range headers {
		lh := strings.ToLower(h)
		if prof.DateColumn == "" && containsAny(lh, "date", "time", "日期", "時間", "交易日", "利用日", "取引日", "消費日", "入帳日") {
			prof.DateColumn = h
		}
		if prof.MerchantColumn == "" && containsAny(lh, "merchant", "description", "payee", "store", "memo", "title", "detail", "商戶", "商店", "摘要", "項目", "說明", "取引先", "利用店名", "店舗") {
			prof.MerchantColumn = h
		}
		if prof.AmountColumn == "" && containsAny(lh, "amount", "debit", "withdraw", "spend", "charge", "total", "金額", "支出", "消費", "出金", "利用金額", "台幣金額", "港幣金額") {
			prof.AmountColumn = h
		}
		if prof.TypeColumn == "" && containsAny(lh, "type", "category", "status", "類型", "交易類型", "取引内容", "区分") {
			prof.TypeColumn = h
		}
		_ = i
	}

	// Infer sign_mode from sample amount column values
	if prof.AmountColumn != "" {
		amtIdx := -1
		for idx, h := range headers {
			if strings.EqualFold(h, prof.AmountColumn) {
				amtIdx = idx
				break
			}
		}
		if amtIdx >= 0 {
			negCount, posCount := 0, 0
			for _, row := range sampleRows {
				if amtIdx >= len(row) {
					continue
				}
				cleaned := strings.NewReplacer(",", "", "$", "", "¥", "", "￥", "", "€", "", "£", "", " ", "").Replace(strings.TrimSpace(row[amtIdx]))
				v, err := strconv.ParseFloat(cleaned, 64)
				if err != nil {
					continue
				}
				if v < 0 {
					negCount++
				} else if v > 0 {
					posCount++
				}
			}
			if negCount > posCount {
				prof.SignMode = "negative_expense"
			}
		}
	}

	usedLLM := false
	if (prof.DateColumn == "" || prof.AmountColumn == "" || prof.MerchantColumn == "") && llmFactory != nil {
		cfg := llm.ApplyEnvFallback(llmCfg)
		if provider, err := llmFactory(cfg); err == nil {
			var sampleBuf strings.Builder
			for i, r := range nonEmpty {
				if i >= 6 {
					break
				}
				sampleBuf.WriteString(fmt.Sprintf("Row %d: %s\n", i, strings.Join(r, " | ")))
			}
			sys := `You are a CSV schema detector for a personal finance app.
Given the first few rows of a bank/card CSV, return ONLY valid JSON:
{"date_column": string, "merchant_column": string, "amount_column": string, "type_column": string, "sign_mode": "positive_expense"|"negative_expense"}
Use exact header names if a header row exists, otherwise 0-based column index strings like "0", "1", "2".`
			if rawOut, err := provider.CompleteText(ctx, sys, sampleBuf.String()); err == nil {
				cleaned := strings.TrimSpace(rawOut)
				if start := strings.Index(cleaned, "{"); start >= 0 {
					if end := strings.LastIndex(cleaned, "}"); end > start {
						cleaned = cleaned[start : end+1]
					}
				}
				var inferred struct {
					DateColumn     string `json:"date_column"`
					MerchantColumn string `json:"merchant_column"`
					AmountColumn   string `json:"amount_column"`
					TypeColumn     string `json:"type_column"`
					SignMode       string `json:"sign_mode"`
				}
				if err := json.Unmarshal([]byte(cleaned), &inferred); err == nil {
					if prof.DateColumn == "" && inferred.DateColumn != "" {
						prof.DateColumn = inferred.DateColumn
					}
					if prof.MerchantColumn == "" && inferred.MerchantColumn != "" {
						prof.MerchantColumn = inferred.MerchantColumn
					}
					if prof.AmountColumn == "" && inferred.AmountColumn != "" {
						prof.AmountColumn = inferred.AmountColumn
					}
					if prof.TypeColumn == "" && inferred.TypeColumn != "" {
						prof.TypeColumn = inferred.TypeColumn
					}
					if inferred.SignMode == "negative_expense" || inferred.SignMode == "positive_expense" {
						prof.SignMode = inferred.SignMode
					}
					usedLLM = true
				}
			}
		}
	}

	// Final positional fallback if headers were absent or unrecognized
	if prof.DateColumn == "" && len(headers) > 0 {
		prof.DateColumn = "0"
	}
	if prof.MerchantColumn == "" && len(headers) > 1 {
		prof.MerchantColumn = "1"
	}
	if prof.AmountColumn == "" && len(headers) > 2 {
		prof.AmountColumn = "2"
	}

	return &DetectResult{
		Profile:          prof,
		DetectedEncoding: detectedEnc,
		Headers:          headers,
		SampleRows:       sampleRows,
		UsedLLM:          usedLLM,
	}, nil
}

func detectDelimiter(text string) string {
	firstLine := text
	if idx := strings.IndexByte(text, '\n'); idx >= 0 {
		firstLine = text[:idx]
	}
	commaCount := strings.Count(firstLine, ",")
	semiCount := strings.Count(firstLine, ";")
	tabCount := strings.Count(firstLine, "\t")
	if tabCount > commaCount && tabCount >= semiCount {
		return "\t"
	}
	if semiCount > commaCount {
		return ";"
	}
	return ","
}

func countNonEmptyCells(row []string) int {
	n := 0
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			n++
		}
	}
	return n
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
