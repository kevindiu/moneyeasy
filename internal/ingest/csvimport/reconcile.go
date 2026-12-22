package csvimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

type LLMFactory func(cfg domain.LLMSettings) (llm.Provider, error)

type RowStatus string

const (
	StatusNew               RowStatus = "new"
	StatusReconciled        RowStatus = "reconciled"
	StatusPossibleDuplicate RowStatus = "possible_duplicate"
	StatusSkipped           RowStatus = "skipped"
)

type ActionType string

const (
	ActionImportNew ActionType = "import_new"
	ActionReconcile ActionType = "reconcile"
	ActionSkip      ActionType = "skip"
)

// PreviewRow holds one parsed CSV row with its reconciliation match and suggested action.
type PreviewRow struct {
	RowNumber          int                 `json:"row_number"`
	DateRaw            string              `json:"date_raw"`
	OccurredAt         time.Time           `json:"occurred_at"`
	Merchant           string              `json:"merchant"`
	Branch             string              `json:"branch,omitempty"`
	TxType             string              `json:"tx_type,omitempty"`
	Amount             float64             `json:"amount"`
	Currency           string              `json:"currency"`
	PaymentMethod      string              `json:"payment_method"`
	CategoryID         string              `json:"category_id"`
	Tags               []string            `json:"tags,omitempty"`
	Status             RowStatus           `json:"status"`
	SuggestedAction    ActionType          `json:"suggested_action"`
	SkipReason         string              `json:"skip_reason,omitempty"`
	RawLine            string              `json:"raw_line"`
	MatchedTransaction *domain.Transaction `json:"matched_transaction,omitempty"`
}

// PreviewSummary counts rows per status.
type PreviewSummary struct {
	Total             int `json:"total"`
	New               int `json:"new"`
	Reconciled        int `json:"reconciled"`
	PossibleDuplicate int `json:"possible_duplicate"`
	Skipped           int `json:"skipped"`
}

// PreviewResponse is returned by POST /api/v1/csv/preview.
type PreviewResponse struct {
	ProfileID          string             `json:"profile_id"`
	ProfileName        string             `json:"profile_name"`
	DetectedEncoding   string             `json:"detected_encoding"`
	DetectedProfile    *domain.CSVProfile `json:"detected_profile,omitempty"`
	UsedLLMDetect      bool               `json:"used_llm_detect,omitempty"`
	AICategorizedCount int                `json:"ai_categorized_count"`
	AICategorizeError  string             `json:"ai_categorize_error,omitempty"`
	Summary            PreviewSummary     `json:"summary"`
	Rows               []PreviewRow       `json:"rows"`
}

// CommitRow represents the user's confirmed decision for a single row.
type CommitRow struct {
	RowNumber            int        `json:"row_number"`
	Action               ActionType `json:"action"`
	OccurredAt           time.Time  `json:"occurred_at"`
	Merchant             string     `json:"merchant"`
	Branch               string     `json:"branch,omitempty"`
	TxType               string     `json:"tx_type,omitempty"`
	Amount               float64    `json:"amount"`
	Currency             string     `json:"currency"`
	PaymentMethod        string     `json:"payment_method"`
	CategoryID           string     `json:"category_id"`
	Tags                 []string   `json:"tags,omitempty"`
	MatchedTransactionID string     `json:"matched_transaction_id,omitempty"`
	RawLine              string     `json:"raw_line"`
	Note                 string     `json:"note,omitempty"`
}

type CommitRequest struct {
	ProfileID string      `json:"profile_id"`
	Rows      []CommitRow `json:"rows"`
}

type CommitResponse struct {
	ImportedCount   int `json:"imported_count"`
	ReconciledCount int `json:"reconciled_count"`
	SkippedCount    int `json:"skipped_count"`
}

// Preview parses a CSV file, compares rows against existing transactions, and optionally batch-categorizes unknown merchants via LLM.
// When profileID is empty or "auto", columns, delimiter, encoding, and sign_mode are auto-detected (heuristics + LLM).
func Preview(ctx context.Context, store *db.Store, llmFactory LLMFactory, raw []byte, profileID string, useAI bool) (*PreviewResponse, error) {
	settings, err := store.GetAllSettings(ctx)
	if err != nil {
		return nil, err
	}

	var profile *domain.CSVProfile
	var detectedProfile *domain.CSVProfile
	usedLLMDetect := false

	pid := strings.TrimSpace(profileID)
	if pid == "" || strings.EqualFold(pid, "auto") {
		det, err := DetectProfile(ctx, llmFactory, settings.LLM, settings.General.DefaultCurrency, raw)
		if err != nil {
			return nil, fmt.Errorf("auto-detect csv columns: %w", err)
		}
		p := det.Profile
		p.ID = "auto"
		p.Name = "自動偵測 (Auto-Detect)"
		profile = &p
		detectedProfile = &p
		usedLLMDetect = det.UsedLLM
	} else {
		p, err := store.GetCSVProfile(ctx, pid)
		if err != nil {
			return nil, fmt.Errorf("load csv profile: %w", err)
		}
		profile = p
	}

	rules, err := store.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := store.ListCategories(ctx)
	if err != nil {
		return nil, err
	}

	loc := time.UTC
	if settings.General.Timezone != "" {
		if l, err := time.LoadLocation(settings.General.Timezone); err == nil {
			loc = l
		}
	}

	parsed, detectedEnc, err := ParseCSV(raw, *profile, loc)
	if err != nil {
		return nil, err
	}

	windowDays := settings.Dedup.CSVWindowDays
	if windowDays < 0 {
		windowDays = 3
	}
	window := time.Duration(windowDays)*24*time.Hour + 12*time.Hour

	defaultCatID := "cat_other"
	if len(cats) > 0 {
		hasOther := false
		for _, c := range cats {
			if c.ID == "cat_other" {
				hasOther = true
				break
			}
		}
		if !hasOther {
			defaultCatID = cats[0].ID
		}
	}

	resp := &PreviewResponse{
		ProfileID:        profile.ID,
		ProfileName:      profile.Name,
		DetectedEncoding: detectedEnc,
		DetectedProfile:  detectedProfile,
		UsedLLMDetect:    usedLLMDetect,
		Rows:             make([]PreviewRow, 0, len(parsed)),
	}

	type aiRowTarget struct {
		idx              int
		preserveCategory bool
		preserveMerchant bool
	}
	aiTargets := make([]aiRowTarget, 0)
	claimedTxIDs := make(map[string]bool)

	for _, r := range parsed {
		resp.Summary.Total++
		pr := PreviewRow{
			RowNumber:     r.RowNumber,
			DateRaw:       r.DateRaw,
			OccurredAt:    r.OccurredAt,
			Merchant:      r.Merchant,
			TxType:        domain.NormalizeTxType(r.TxType),
			Amount:        r.Amount,
			Currency:      r.Currency,
			PaymentMethod: profile.PaymentMethod,
			CategoryID:    defaultCatID,
			RawLine:       r.RawLine,
		}

		if r.Skipped {
			pr.Status = StatusSkipped
			pr.SuggestedAction = ActionSkip
			pr.SkipReason = r.SkipReason
			resp.Summary.Skipped++
			resp.Rows = append(resp.Rows, pr)
			continue
		}

		matchedRuleCat := false
		matchedRuleMerchant := false
		if act, ok := ingest.EvaluateCategorizeRuleAction(rules, "all", r.Merchant, r.RawLine); ok {
			if act.CategoryID != "" {
				pr.CategoryID = act.CategoryID
				matchedRuleCat = true
			}
			if act.PaymentMethod != "" {
				pr.PaymentMethod = act.PaymentMethod
			}
			if strings.TrimSpace(act.Merchant) != "" {
				pr.Merchant = strings.TrimSpace(act.Merchant)
				matchedRuleMerchant = true
			}
			if strings.TrimSpace(act.TxType) != "" {
				pr.TxType = domain.NormalizeTxType(act.TxType)
			}
			if len(act.Tags) > 0 {
				pr.Tags = domain.NormalizeTags(act.Tags)
			}
		}

		candidates, err := store.FindTransactionsInWindow(ctx, pr.TxType, r.Amount, r.Currency, r.OccurredAt, window)
		if err == nil && len(candidates) > 0 {
			unclaimed := make([]domain.Transaction, 0, len(candidates))
			for _, c := range candidates {
				if !claimedTxIDs[c.ID] {
					unclaimed = append(unclaimed, c)
				}
			}
			if len(unclaimed) > 0 {
				best := pickBestMatch(unclaimed, r, loc)
				claimedTxIDs[best.ID] = true
				pr.MatchedTransaction = &best
				if isStrongMatch(best, r, loc) {
					pr.Status = StatusReconciled
					pr.SuggestedAction = ActionReconcile
					resp.Summary.Reconciled++
				} else {
					pr.Status = StatusPossibleDuplicate
					pr.SuggestedAction = ActionReconcile
					resp.Summary.PossibleDuplicate++
				}
				resp.Rows = append(resp.Rows, pr)
				continue
			}
		}

		pr.Status = StatusNew
		pr.SuggestedAction = ActionImportNew
		resp.Summary.New++
		if strings.TrimSpace(pr.Merchant) != "" {
			aiTargets = append(aiTargets, aiRowTarget{
				idx:              len(resp.Rows),
				preserveCategory: matchedRuleCat,
				preserveMerchant: matchedRuleMerchant,
			})
		}
		resp.Rows = append(resp.Rows, pr)
	}

	if len(aiTargets) > 0 {
		preserveCat := make(map[int]bool, len(aiTargets))
		preserveMerch := make(map[int]bool, len(aiTargets))
		aiIndices := make([]int, 0, len(aiTargets))

		histDefaults, _ := store.FindLatestMerchantDefaults(ctx)
		for _, t := range aiTargets {
			if t.preserveCategory {
				preserveCat[t.idx] = true
			}
			if t.preserveMerchant {
				preserveMerch[t.idx] = true
			}
			if len(histDefaults) > 0 {
				if def, ok := histDefaults[normalizeMerchantKey(resp.Rows[t.idx].Merchant)]; ok {
					if !preserveCat[t.idx] && def.CategoryID != "" {
						resp.Rows[t.idx].CategoryID = def.CategoryID
						preserveCat[t.idx] = true
					}
					if !preserveMerch[t.idx] && def.Merchant != "" {
						resp.Rows[t.idx].Merchant = def.Merchant
						resp.Rows[t.idx].Branch = def.Branch
						preserveMerch[t.idx] = true
					}
				}
			}
			if !preserveCat[t.idx] || !preserveMerch[t.idx] {
				aiIndices = append(aiIndices, t.idx)
			}
		}

		if useAI && llmFactory != nil && len(aiIndices) > 0 {
			updated, aiErr := batchCategorizeRows(ctx, llmFactory, settings.LLM, cats, resp.Rows, aiIndices, preserveCat, preserveMerch)
			resp.AICategorizedCount = updated
			if aiErr != nil {
				resp.AICategorizeError = aiErr.Error()
			}
		}
	}

	return resp, nil
}

func normalizeMerchantKey(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func batchCategorizeRows(
	ctx context.Context,
	llmFactory LLMFactory,
	llmCfg domain.LLMSettings,
	cats []domain.Category,
	rows []PreviewRow,
	indices []int,
	preserveCategory map[int]bool,
	preserveMerchant map[int]bool,
) (int, error) {
	cfg := llm.ApplyEnvFallback(llmCfg)
	provider, err := llmFactory(cfg)
	if err != nil {
		log.Printf("csvimport: ai categorize init error: %v", err)
		return 0, err
	}

	seen := make(map[string]bool)
	merchants := make([]string, 0, len(indices))
	for _, idx := range indices {
		m := strings.TrimSpace(rows[idx].Merchant)
		key := normalizeMerchantKey(m)
		if key != "" && !seen[key] {
			seen[key] = true
			merchants = append(merchants, m)
		}
	}
	if len(merchants) == 0 {
		return 0, nil
	}

	catNames := make([]string, 0, len(cats))
	for _, c := range cats {
		catNames = append(catNames, c.Name)
	}
	sysPrompt := llm.BuildCSVCategorizePrompt(cfg.CSVCategorizeSystemPrompt, catNames)

	type csvAIResult struct {
		Category string `json:"category"`
		Merchant string `json:"merchant"`
		Branch   string `json:"branch"`
	}

	const chunkSize = 25
	normalizedMapping := make(map[string]csvAIResult, len(merchants))
	var firstErr error

	for start := 0; start < len(merchants); start += chunkSize {
		end := start + chunkSize
		if end > len(merchants) {
			end = len(merchants)
		}
		chunk := merchants[start:end]
		merchantsJSON, _ := json.Marshal(chunk)
		userPrompt := "Classify these merchants and split branch names when present:\n" + string(merchantsJSON)

		rawResp, err := provider.CompleteText(ctx, sysPrompt, userPrompt)
		if err != nil {
			log.Printf("csvimport: ai categorize batch [%d:%d] error: %v", start, end, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}

		cleaned := strings.TrimSpace(rawResp)
		if s, e := strings.Index(cleaned, "{"), strings.LastIndex(cleaned, "}"); s >= 0 && e > s {
			cleaned = cleaned[s : e+1]
		}

		var rawMapping map[string]json.RawMessage
		if err := json.Unmarshal([]byte(cleaned), &rawMapping); err != nil {
			log.Printf("csvimport: ai categorize batch [%d:%d] json parse error: %v", start, end, err)
			if firstErr == nil {
				firstErr = fmt.Errorf("AI 回傳格式無法解析為 JSON: %w", err)
			}
			continue
		}
		for k, rawVal := range rawMapping {
			nk := normalizeMerchantKey(k)
			if nk == "" {
				continue
			}
			var legacyCat string
			if err := json.Unmarshal(rawVal, &legacyCat); err == nil {
				if strings.TrimSpace(legacyCat) != "" {
					normalizedMapping[nk] = csvAIResult{Category: strings.TrimSpace(legacyCat)}
				}
				continue
			}
			var obj csvAIResult
			if err := json.Unmarshal(rawVal, &obj); err == nil {
				obj.Category = strings.TrimSpace(obj.Category)
				obj.Merchant = strings.TrimSpace(obj.Merchant)
				obj.Branch = strings.TrimSpace(obj.Branch)
				if obj.Category != "" || obj.Merchant != "" || obj.Branch != "" {
					normalizedMapping[nk] = obj
				}
			}
		}
	}

	updated := 0
	for _, idx := range indices {
		nk := normalizeMerchantKey(rows[idx].Merchant)
		item, ok := normalizedMapping[nk]
		if !ok {
			continue
		}
		rowChanged := false
		if !preserveCategory[idx] && item.Category != "" {
			if cid := findCategoryID(cats, item.Category); cid != "" {
				rows[idx].CategoryID = cid
				rowChanged = true
			}
		}
		if !preserveMerchant[idx] && item.Merchant != "" {
			rows[idx].Merchant = item.Merchant
			rows[idx].Branch = item.Branch
			rowChanged = true
		} else if item.Branch != "" {
			rows[idx].Branch = item.Branch
			rowChanged = true
		}
		if rowChanged {
			updated++
		}
	}
	if updated == 0 && firstErr != nil {
		return 0, firstErr
	}
	return updated, firstErr
}

func findCategoryID(cats []domain.Category, name string) string {
	name = strings.TrimSpace(name)
	for _, c := range cats {
		if strings.EqualFold(c.Name, name) || strings.EqualFold(c.ID, name) {
			return c.ID
		}
	}
	for _, c := range cats {
		if strings.Contains(strings.ToLower(c.Name), strings.ToLower(name)) ||
			strings.Contains(strings.ToLower(name), strings.ToLower(c.Name)) {
			return c.ID
		}
	}
	return ""
}

// Commit applies the user's confirmed CSV actions to the database and sends a summary notification.
func Commit(ctx context.Context, store *db.Store, dispatcher *notify.Dispatcher, req CommitRequest) (*CommitResponse, error) {
	profileName := req.ProfileID
	if prof, err := store.GetCSVProfile(ctx, req.ProfileID); err == nil {
		profileName = prof.Name
	}

	res := &CommitResponse{}
	for _, row := range req.Rows {
		hash := hashCSVRow(req.ProfileID, row.RawLine, row.RowNumber)
		switch row.Action {
		case ActionImportNew:
			if row.Amount <= 0 {
				res.SkippedCount++
				continue
			}
			if existing, err := store.FindRecentEventByHash(ctx, "", hash, 365*24*time.Hour); err == nil && existing != nil {
				res.SkippedCount++
				continue
			}
			tx := &domain.Transaction{
				TxType:        domain.NormalizeTxType(row.TxType),
				Amount:        row.Amount,
				Currency:      row.Currency,
				Merchant:      strings.TrimSpace(row.Merchant),
				Branch:        strings.TrimSpace(row.Branch),
				CategoryID:    row.CategoryID,
				PaymentMethod: strings.TrimSpace(row.PaymentMethod),
				OccurredAt:    row.OccurredAt,
				Source:        "csv",
				IsReconciled:  true,
				Tags:          domain.NormalizeTags(row.Tags),
				Note:          strings.TrimSpace(row.Note),
			}
			if err := store.CreateTransaction(ctx, tx); err != nil {
				return nil, err
			}
			txID := tx.ID
			_ = store.CreateRawEvent(ctx, &domain.RawEvent{
				Source:        "csv",
				AppName:       profileName,
				RawPayload:    row.RawLine,
				DedupHash:     hash,
				Status:        domain.EventStatusRecorded,
				Confidence:    1,
				TransactionID: &txID,
			})
			res.ImportedCount++

		case ActionReconcile:
			if row.MatchedTransactionID != "" {
				if _, err := store.MarkTransactionReconciled(ctx, row.MatchedTransactionID, "CSV對數: "+profileName); err != nil {
					return nil, err
				}
				txID := row.MatchedTransactionID
				_ = store.CreateRawEvent(ctx, &domain.RawEvent{
					Source:        "csv",
					AppName:       profileName,
					RawPayload:    row.RawLine,
					DedupHash:     hash,
					Status:        domain.EventStatusReconciled,
					SkipReason:    "CSV 已核對原有交易",
					Confidence:    1,
					TransactionID: &txID,
				})
				res.ReconciledCount++
			} else {
				res.SkippedCount++
			}

		default:
			res.SkippedCount++
		}
	}

	if dispatcher != nil && (res.ImportedCount > 0 || res.ReconciledCount > 0) {
		dispatcher.DispatchAsync(notify.NotificationEvent{
			Type:    notify.EventCSVImported,
			Title:   fmt.Sprintf("📊 CSV 匯入完成｜%s", profileName),
			Message: fmt.Sprintf("✅ 新增：%d 筆\n🔗 對數：%d 筆\n⏭️ 略過：%d 筆", res.ImportedCount, res.ReconciledCount, res.SkippedCount),
		})
	}

	return res, nil
}

func pickBestMatch(candidates []domain.Transaction, row ParsedRow, loc *time.Location) domain.Transaction {
	for _, c := range candidates {
		if isStrongMatch(c, row, loc) {
			return c
		}
	}
	return candidates[0]
}

func isStrongMatch(tx domain.Transaction, row ParsedRow, loc *time.Location) bool {
	sameDay := tx.OccurredAt.In(loc).Format("2006-01-02") == row.OccurredAt.In(loc).Format("2006-01-02")
	if sameDay {
		return true
	}
	a := normalizeMerchant(tx.Merchant)
	b := normalizeMerchant(row.Merchant)
	if a != "" && b != "" && (strings.Contains(a, b) || strings.Contains(b, a)) {
		return true
	}
	return false
}

func normalizeMerchant(s string) string {
	repl := strings.NewReplacer(" ", "", "　", "", "-", "", "－", "", "・", "", "_", "")
	return strings.ToLower(repl.Replace(strings.TrimSpace(s)))
}

func hashCSVRow(profileID, rawLine string, rowNum int) string {
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s|%d|%s", profileID, rowNum, rawLine)))
	return hex.EncodeToString(h.Sum(nil))
}
