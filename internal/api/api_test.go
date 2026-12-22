package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"github.com/kevindiu/moneyeasy/internal/ingest/csvimport"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
)

type apiMockLLM struct{}

func (m *apiMockLLM) Name() string { return "mock:api" }
func (m *apiMockLLM) ExtractExpense(_ context.Context, _ llm.ExtractRequest) (*llm.ExtractResult, error) {
	return &llm.ExtractResult{
		IsExpense:          true,
		Confidence:         0.92,
		Amount:             1500,
		Currency:           "JPY",
		Merchant:           "Ichiran Ramen",
		PaymentMethod:      "PayPay",
		CategorySuggestion: "飲食",
	}, nil
}

func (m *apiMockLLM) CompleteText(_ context.Context, _, _ string) (string, error) {
	return "mock summary", nil
}

func newTestAPIServer(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	p := ingest.NewPipeline(store, nil)
	p.SetLLMFactory(func(_ domain.LLMSettings) (llm.Provider, error) {
		return &apiMockLLM{}, nil
	})

	srv := NewServer(store, p, nil, "")
	var sec domain.SecuritySettings
	_ = store.GetSetting(context.Background(), "security", &sec)
	return srv, srv.Router(""), sec.APIKey
}

func TestManualTransactionCRUD(t *testing.T) {
	_, handler, _ := newTestAPIServer(t)

	// Create
	createBody := `{"amount":1280,"currency":"JPY","merchant":"Sukiya","category_id":"cat_food","payment_method":"Cash","note":"lunch"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/transactions", bytes.NewBufferString(createBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var created domain.Transaction
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}
	if created.Amount != 1280 || created.Merchant != "Sukiya" || created.Source != "manual" {
		t.Fatalf("unexpected created tx: %+v", created)
	}

	// List
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?q=Sukiya", nil)
	recList := httptest.NewRecorder()
	handler.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recList.Code)
	}
	var list []domain.Transaction
	_ = json.Unmarshal(recList.Body.Bytes(), &list)
	if len(list) != 1 {
		t.Fatalf("expected 1 tx, got %d", len(list))
	}

	// Update
	updBody := `{"amount":1380,"currency":"JPY","merchant":"Sukiya Large","category_id":"cat_food","payment_method":"PayPay"}`
	reqUpd := httptest.NewRequest(http.MethodPut, "/api/v1/transactions/"+created.ID, bytes.NewBufferString(updBody))
	recUpd := httptest.NewRecorder()
	handler.ServeHTTP(recUpd, reqUpd)
	if recUpd.Code != http.StatusOK {
		t.Fatalf("expected 200 on update, got %d: %s", recUpd.Code, recUpd.Body.String())
	}

	// Delete
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/transactions/"+created.ID, nil)
	recDel := httptest.NewRecorder()
	handler.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d", recDel.Code)
	}
}

func TestIngestPushAuthAndFormats(t *testing.T) {
	_, handler, apiKey := newTestAPIServer(t)

	// 1. Missing/wrong API key -> 401
	reqUnauth := httptest.NewRequest(http.MethodPost, "/api/v1/ingest/push", bytes.NewBufferString(`{"text":"test"}`))
	recUnauth := httptest.NewRecorder()
	handler.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without key, got %d", recUnauth.Code)
	}

	// 2. Valid JSON payload with X-API-Key
	reqJSON := httptest.NewRequest(http.MethodPost, "/api/v1/ingest/push", bytes.NewBufferString(`{"app":"PayPay","title":"お支払い","body":"一蘭で1500円"}`))
	reqJSON.Header.Set("Content-Type", "application/json")
	reqJSON.Header.Set("X-API-Key", apiKey)
	recJSON := httptest.NewRecorder()
	handler.ServeHTTP(recJSON, reqJSON)
	if recJSON.Code != http.StatusOK {
		t.Fatalf("expected 200 on json push, got %d: %s", recJSON.Code, recJSON.Body.String())
	}
	var pushRes ingest.PushResult
	_ = json.Unmarshal(recJSON.Body.Bytes(), &pushRes)
	if pushRes.Event.Status != domain.EventStatusRecorded || pushRes.Transaction == nil || pushRes.Transaction.Amount != 1500 {
		t.Fatalf("unexpected push result: %+v", pushRes)
	}

	// 3. Valid text/plain payload with Bearer token (skipped by promo blacklist)
	reqPlain := httptest.NewRequest(http.MethodPost, "/api/v1/ingest/push?app=PayPay", bytes.NewBufferString("PayPay キャンペーン実施中！"))
	reqPlain.Header.Set("Content-Type", "text/plain")
	reqPlain.Header.Set("Authorization", "Bearer "+apiKey)
	recPlain := httptest.NewRecorder()
	handler.ServeHTTP(recPlain, reqPlain)
	if recPlain.Code != http.StatusOK {
		t.Fatalf("expected 200 on plain push, got %d: %s", recPlain.Code, recPlain.Body.String())
	}
	var plainRes ingest.PushResult
	_ = json.Unmarshal(recPlain.Body.Bytes(), &plainRes)
	if plainRes.Event.Status != domain.EventStatusSkipped {
		t.Fatalf("expected promo text skipped, got %s", plainRes.Event.Status)
	}
}

func TestEmailIngestCSVWorkflowAndExport(t *testing.T) {
	_, handler, apiKey := newTestAPIServer(t)

	// 1. Ingest email with valid API key -> recorded (1500 JPY Ichiran Ramen)
	reqEmail := httptest.NewRequest(http.MethodPost, "/api/v1/ingest/email", bytes.NewBufferString(`{"from":"info@paypay.ne.jp","subject":"お支払い完了","body":"一蘭で1500円","message_id":"<api-email-1>"}`))
	reqEmail.Header.Set("Content-Type", "application/json")
	reqEmail.Header.Set("X-API-Key", apiKey)
	recEmail := httptest.NewRecorder()
	handler.ServeHTTP(recEmail, reqEmail)
	if recEmail.Code != http.StatusOK {
		t.Fatalf("expected 200 on email ingest, got %d: %s", recEmail.Code, recEmail.Body.String())
	}
	var emailRes ingest.PushResult
	_ = json.Unmarshal(recEmail.Body.Bytes(), &emailRes)
	if emailRes.Event.Status != domain.EventStatusRecorded || emailRes.Transaction == nil {
		t.Fatalf("expected email recorded, got %+v", emailRes)
	}

	// 2. List CSV profiles
	reqProf := httptest.NewRequest(http.MethodGet, "/api/v1/csv/profiles", nil)
	recProf := httptest.NewRecorder()
	handler.ServeHTTP(recProf, reqProf)
	if recProf.Code != http.StatusOK {
		t.Fatalf("expected 200 on list csv profiles, got %d", recProf.Code)
	}
	var profs []domain.CSVProfile
	_ = json.Unmarshal(recProf.Body.Bytes(), &profs)
	if len(profs) < 1 {
		t.Fatalf("expected >=1 seeded csv profile, got %d", len(profs))
	}

	// 3. Preview CSV with generic profile
	csvPayload := map[string]string{
		"profile_id": "csv_generic",
		"csv_text":   "Date,Merchant,Amount\n2026-12-01,Amazon JP,3200\n",
	}
	b, _ := json.Marshal(csvPayload)
	reqPrev := httptest.NewRequest(http.MethodPost, "/api/v1/csv/preview", bytes.NewReader(b))
	reqPrev.Header.Set("Content-Type", "application/json")
	recPrev := httptest.NewRecorder()
	handler.ServeHTTP(recPrev, reqPrev)
	if recPrev.Code != http.StatusOK {
		t.Fatalf("expected 200 on csv preview, got %d: %s", recPrev.Code, recPrev.Body.String())
	}
	var prev csvimport.PreviewResponse
	_ = json.Unmarshal(recPrev.Body.Bytes(), &prev)
	if prev.Summary.New != 1 || len(prev.Rows) != 1 {
		t.Fatalf("expected 1 new row, got %+v", prev.Summary)
	}

	// 4. Commit CSV
	commitBody, _ := json.Marshal(csvimport.CommitRequest{
		ProfileID: "csv_generic",
		Rows: []csvimport.CommitRow{
			{
				RowNumber:     prev.Rows[0].RowNumber,
				Action:        csvimport.ActionImportNew,
				OccurredAt:    prev.Rows[0].OccurredAt,
				Merchant:      prev.Rows[0].Merchant,
				Amount:        prev.Rows[0].Amount,
				Currency:      prev.Rows[0].Currency,
				PaymentMethod: prev.Rows[0].PaymentMethod,
				CategoryID:    prev.Rows[0].CategoryID,
				RawLine:       prev.Rows[0].RawLine,
			},
		},
	})
	reqCommit := httptest.NewRequest(http.MethodPost, "/api/v1/csv/commit", bytes.NewReader(commitBody))
	reqCommit.Header.Set("Content-Type", "application/json")
	recCommit := httptest.NewRecorder()
	handler.ServeHTTP(recCommit, reqCommit)
	if recCommit.Code != http.StatusOK {
		t.Fatalf("expected 200 on csv commit, got %d: %s", recCommit.Code, recCommit.Body.String())
	}

	// 5. Export transactions CSV
	reqExp := httptest.NewRequest(http.MethodGet, "/api/v1/transactions/export", nil)
	recExp := httptest.NewRecorder()
	handler.ServeHTTP(recExp, reqExp)
	if recExp.Code != http.StatusOK {
		t.Fatalf("expected 200 on export, got %d", recExp.Code)
	}
	csvOut := recExp.Body.String()
	if !strings.Contains(csvOut, "Ichiran Ramen") || !strings.Contains(csvOut, "Amazon JP") {
		t.Fatalf("expected exported CSV to include both transactions, got:\n%s", csvOut)
	}
}

func TestQuickParseAndReportEndpoints(t *testing.T) {
	_, handler, _ := newTestAPIServer(t)

	// 1. Parse natural text
	reqParse := httptest.NewRequest(http.MethodPost, "/api/v1/parse/text", bytes.NewBufferString(`{"text":"頭先吉野家 650 PayPay"}`))
	reqParse.Header.Set("Content-Type", "application/json")
	recParse := httptest.NewRecorder()
	handler.ServeHTTP(recParse, reqParse)
	if recParse.Code != http.StatusOK {
		t.Fatalf("expected 200 on parse/text, got %d: %s", recParse.Code, recParse.Body.String())
	}
	var parsed ingest.QuickParseResult
	_ = json.Unmarshal(recParse.Body.Bytes(), &parsed)
	if parsed.Amount <= 0 {
		t.Fatalf("expected positive amount from parse/text, got %+v", parsed)
	}

	// 2. Save report settings
	repBody := `{"daily":{"enabled":true,"time":"22:00","use_ai_summary":false,"channel_ids":["ch_1"]},"weekly":{"enabled":false,"time":"21:00","day_of_week":0,"use_ai_summary":true,"channel_ids":[]},"monthly":{"enabled":false,"time":"09:00","day_of_month":1,"use_ai_summary":true,"channel_ids":[]}}`
	reqRepSet := httptest.NewRequest(http.MethodPut, "/api/v1/settings/reports", bytes.NewBufferString(repBody))
	reqRepSet.Header.Set("Content-Type", "application/json")
	recRepSet := httptest.NewRecorder()
	handler.ServeHTTP(recRepSet, reqRepSet)
	if recRepSet.Code != http.StatusOK {
		t.Fatalf("expected 200 on settings/reports, got %d: %s", recRepSet.Code, recRepSet.Body.String())
	}

	// 3. Preview report
	reqPrev := httptest.NewRequest(http.MethodPost, "/api/v1/reports/preview", bytes.NewBufferString(`{"period":"daily","use_ai":false}`))
	reqPrev.Header.Set("Content-Type", "application/json")
	recPrev := httptest.NewRecorder()
	handler.ServeHTTP(recPrev, reqPrev)
	if recPrev.Code != http.StatusOK {
		t.Fatalf("expected 200 on reports/preview, got %d: %s", recPrev.Code, recPrev.Body.String())
	}
	if !strings.Contains(recPrev.Body.String(), "📅 日報") {
		t.Fatalf("expected daily report preview title, got %s", recPrev.Body.String())
	}

	// 4. Health returns version
	reqHealth := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	recHealth := httptest.NewRecorder()
	handler.ServeHTTP(recHealth, reqHealth)
	if recHealth.Code != http.StatusOK || !strings.Contains(recHealth.Body.String(), `"version"`) {
		t.Fatalf("expected health to return version, got %d: %s", recHealth.Code, recHealth.Body.String())
	}

	// 5. Rule tester dry-run
	ruleCreate := `{"name":"Block OTP","scope":"push","rule_type":"keyword_blacklist","pattern":"OTP","match_type":"contains","priority":10,"enabled":true,"action":{"reason":"verification code"}}`
	reqRule := httptest.NewRequest(http.MethodPost, "/api/v1/rules", bytes.NewBufferString(ruleCreate))
	reqRule.Header.Set("Content-Type", "application/json")
	recRule := httptest.NewRecorder()
	handler.ServeHTTP(recRule, reqRule)
	if recRule.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating rule, got %d: %s", recRule.Code, recRule.Body.String())
	}

	reqRuleTest := httptest.NewRequest(http.MethodPost, "/api/v1/rules/test", bytes.NewBufferString(`{"scope":"push","app_name":"com.bank.app","text":"Your OTP code is 123456"}`))
	reqRuleTest.Header.Set("Content-Type", "application/json")
	recRuleTest := httptest.NewRecorder()
	handler.ServeHTTP(recRuleTest, reqRuleTest)
	if recRuleTest.Code != http.StatusOK || !strings.Contains(recRuleTest.Body.String(), `"prefilter_skipped":true`) {
		t.Fatalf("expected rule test dry-run to block OTP, got %d: %s", recRuleTest.Code, recRuleTest.Body.String())
	}

	// 6. LLM defaults endpoint returns all 3 editable system prompts
	reqDef := httptest.NewRequest(http.MethodGet, "/api/v1/settings/llm/defaults", nil)
	recDef := httptest.NewRecorder()
	handler.ServeHTTP(recDef, reqDef)
	if recDef.Code != http.StatusOK {
		t.Fatalf("expected 200 on settings/llm/defaults, got %d: %s", recDef.Code, recDef.Body.String())
	}
	defBody := recDef.Body.String()
	for _, key := range []string{"extraction_system_prompt", "report_system_prompt", "csv_categorize_system_prompt"} {
		if !strings.Contains(defBody, key) {
			t.Fatalf("expected %s in llm defaults response, got %s", key, defBody)
		}
	}
}

func TestTransactionTypesAndRegionPresets(t *testing.T) {
	srv, handler, _ := newTestAPIServer(t)
	ctx := context.Background()

	// Seed 4 transaction types for current month
	now := time.Now().UTC().Format(time.RFC3339)
	reqs := []string{
		`{"tx_type":"expense","amount":1000,"currency":"JPY","merchant":"Lunch","category_id":"cat_food","occurred_at":"` + now + `"}`,
		`{"tx_type":"refund","amount":250,"currency":"JPY","merchant":"Refund","category_id":"cat_food","occurred_at":"` + now + `"}`,
		`{"tx_type":"income","amount":5000,"currency":"JPY","merchant":"Salary","category_id":"cat_other","occurred_at":"` + now + `"}`,
		`{"tx_type":"transfer","amount":300,"currency":"JPY","merchant":"Card Payoff","category_id":"cat_other","occurred_at":"` + now + `"}`,
	}
	for _, body := range reqs {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/transactions", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("failed to create tx (%s): %d %s", body, rec.Code, rec.Body.String())
		}
	}

	// Verify dashboard aggregation separates expense, refund, income, and excludes transfer
	reqDash := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
	recDash := httptest.NewRecorder()
	handler.ServeHTTP(recDash, reqDash)
	if recDash.Code != http.StatusOK {
		t.Fatalf("expected 200 on dashboard, got %d", recDash.Code)
	}
	var dash domain.DashboardSummary
	if err := json.Unmarshal(recDash.Body.Bytes(), &dash); err != nil {
		t.Fatalf("unmarshal dashboard: %v", err)
	}
	if dash.TotalAmount != 750 || dash.TotalRefund != 250 || dash.TotalIncome != 5000 || dash.NetAmount != 4250 {
		t.Fatalf("unexpected dashboard tx_type math: %+v", dash)
	}

	// Verify day / week / year dashboard periods
	for _, tc := range []struct {
		period      string
		wantBuckets int
	}{
		{"day", 24},
		{"week", 7},
		{"year", 12},
	} {
		reqP := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard?period="+tc.period, nil)
		recP := httptest.NewRecorder()
		handler.ServeHTTP(recP, reqP)
		if recP.Code != http.StatusOK {
			t.Fatalf("expected 200 on dashboard period=%s, got %d %s", tc.period, recP.Code, recP.Body.String())
		}
		var d domain.DashboardSummary
		if err := json.Unmarshal(recP.Body.Bytes(), &d); err != nil {
			t.Fatalf("unmarshal dashboard period=%s: %v", tc.period, err)
		}
		if d.Period != tc.period || len(d.DailyTrend) != tc.wantBuckets {
			t.Fatalf("period=%s expected %d trend buckets, got period=%s len=%d", tc.period, tc.wantBuckets, d.Period, len(d.DailyTrend))
		}
	}

	// Verify presets list & apply HK preset
	reqPresets := httptest.NewRequest(http.MethodGet, "/api/v1/presets/regions", nil)
	recPresets := httptest.NewRecorder()
	handler.ServeHTTP(recPresets, reqPresets)
	if recPresets.Code != http.StatusOK || !strings.Contains(recPresets.Body.String(), `"hk"`) {
		t.Fatalf("expected presets list containing hk, got %d %s", recPresets.Code, recPresets.Body.String())
	}

	reqApply := httptest.NewRequest(http.MethodPost, "/api/v1/presets/regions/apply", bytes.NewBufferString(`{"preset_id":"hk","include_csv_profiles":true}`))
	reqApply.Header.Set("Content-Type", "application/json")
	recApply := httptest.NewRecorder()
	handler.ServeHTTP(recApply, reqApply)
	if recApply.Code != http.StatusOK {
		t.Fatalf("expected 200 applying hk preset, got %d %s", recApply.Code, recApply.Body.String())
	}
	settings, err := srv.store.GetAllSettings(ctx)
	if err != nil {
		t.Fatalf("GetAllSettings: %v", err)
	}
	if settings.General.DefaultCurrency != "HKD" || settings.General.Timezone != "Asia/Hong_Kong" {
		t.Fatalf("expected HKD and Asia/Hong_Kong after hk preset, got %+v", settings.General)
	}

	// Verify GET /api/v1/channels/types returns pluggable notification targets (telegram, email, discord, slack, ntfy, webhook)
	reqTypes := httptest.NewRequest(http.MethodGet, "/api/v1/channels/types", nil)
	recTypes := httptest.NewRecorder()
	handler.ServeHTTP(recTypes, reqTypes)
	if recTypes.Code != http.StatusOK {
		t.Fatalf("expected 200 on channels/types, got %d %s", recTypes.Code, recTypes.Body.String())
	}
	for _, targetType := range []string{`"telegram"`, `"email"`, `"discord"`, `"slack"`, `"ntfy"`, `"webhook"`} {
		if !strings.Contains(recTypes.Body.String(), targetType) {
			t.Fatalf("expected %s in channels/types response, got %s", targetType, recTypes.Body.String())
		}
	}

	// Verify GET /api/v1/settings/llm/providers returns registered providers
	reqProv := httptest.NewRequest(http.MethodGet, "/api/v1/settings/llm/providers", nil)
	recProv := httptest.NewRecorder()
	handler.ServeHTTP(recProv, reqProv)
	if recProv.Code != http.StatusOK || !strings.Contains(recProv.Body.String(), `"gemini"`) || !strings.Contains(recProv.Body.String(), `"openai_compatible"`) {
		t.Fatalf("expected llm providers registry response, got %d %s", recProv.Code, recProv.Body.String())
	}

	// Verify POST /api/v1/csv/detect auto-detects columns & negative sign mode
	reqDet := httptest.NewRequest(http.MethodPost, "/api/v1/csv/detect", bytes.NewBufferString(`{"csv_text":"Transaction Date,Description,Amount\n2026-12-01,Netflix,-15.99\n2026-12-02,Starbucks,-6.50\n"}`))
	reqDet.Header.Set("Content-Type", "application/json")
	recDet := httptest.NewRecorder()
	handler.ServeHTTP(recDet, reqDet)
	if recDet.Code != http.StatusOK {
		t.Fatalf("expected 200 on csv/detect, got %d %s", recDet.Code, recDet.Body.String())
	}
	var detRes csvimport.DetectResult
	if err := json.Unmarshal(recDet.Body.Bytes(), &detRes); err != nil {
		t.Fatalf("unmarshal detect result: %v", err)
	}
	if detRes.Profile.DateColumn != "Transaction Date" || detRes.Profile.MerchantColumn != "Description" || detRes.Profile.AmountColumn != "Amount" || detRes.Profile.SignMode != "negative_expense" {
		t.Fatalf("unexpected detected CSV profile: %+v", detRes.Profile)
	}

	// Verify POST /api/v1/csv/preview works zero-config with profile_id="auto" (or omitted)
	reqAutoPrev := httptest.NewRequest(http.MethodPost, "/api/v1/csv/preview", bytes.NewBufferString(`{"profile_id":"auto","csv_text":"Transaction Date,Description,Amount\n2026-12-01,Coffee Shop,-8.50\n"}`))
	reqAutoPrev.Header.Set("Content-Type", "application/json")
	recAutoPrev := httptest.NewRecorder()
	handler.ServeHTTP(recAutoPrev, reqAutoPrev)
	if recAutoPrev.Code != http.StatusOK || !strings.Contains(recAutoPrev.Body.String(), `"Coffee Shop"`) || !strings.Contains(recAutoPrev.Body.String(), `"detected_profile"`) {
		t.Fatalf("expected auto CSV preview to succeed with detected_profile, got %d %s", recAutoPrev.Code, recAutoPrev.Body.String())
	}

	// Verify custom report template rendering
	reqTmplDef := httptest.NewRequest(http.MethodGet, "/api/v1/reports/template/default", nil)
	recTmplDef := httptest.NewRecorder()
	handler.ServeHTTP(recTmplDef, reqTmplDef)
	if recTmplDef.Code != http.StatusOK || !strings.Contains(recTmplDef.Body.String(), "{{total_amount}}") {
		t.Fatalf("expected default report template, got %d %s", recTmplDef.Code, recTmplDef.Body.String())
	}

	// Verify transaction tags creation and filtering + recurring rule execution
	reqTagTx := httptest.NewRequest(http.MethodPost, "/api/v1/transactions", bytes.NewBufferString(`{"amount":99,"currency":"HKD","merchant":"Hotel","category_id":"cat_other","tags":["travel","reimbursable"]}`))
	reqTagTx.Header.Set("Content-Type", "application/json")
	recTagTx := httptest.NewRecorder()
	handler.ServeHTTP(recTagTx, reqTagTx)
	if recTagTx.Code != http.StatusCreated {
		t.Fatalf("create tagged tx failed: %d %s", recTagTx.Code, recTagTx.Body.String())
	}
	reqFilterTag := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?tag=travel", nil)
	recFilterTag := httptest.NewRecorder()
	handler.ServeHTTP(recFilterTag, reqFilterTag)
	if recFilterTag.Code != http.StatusOK || !strings.Contains(recFilterTag.Body.String(), `"Hotel"`) {
		t.Fatalf("expected tagged tx in tag filter, got %d %s", recFilterTag.Code, recFilterTag.Body.String())
	}

	// Create a due recurring rule and run it
	today := time.Now().UTC().Format("2006-01-02")
	recBody := `{"name":"Netflix","tx_type":"expense","amount":15.99,"currency":"HKD","merchant":"Netflix","category_id":"cat_entertainment","frequency":"monthly","day_of_month":1,"next_run_date":"` + today + `","tags":["subscription"],"enabled":true}`
	reqRecCreate := httptest.NewRequest(http.MethodPost, "/api/v1/recurring", bytes.NewBufferString(recBody))
	reqRecCreate.Header.Set("Content-Type", "application/json")
	recRecCreate := httptest.NewRecorder()
	handler.ServeHTTP(recRecCreate, reqRecCreate)
	if recRecCreate.Code != http.StatusCreated {
		t.Fatalf("create recurring failed: %d %s", recRecCreate.Code, recRecCreate.Body.String())
	}
	reqRecRun := httptest.NewRequest(http.MethodPost, "/api/v1/recurring/run", nil)
	recRecRun := httptest.NewRecorder()
	handler.ServeHTTP(recRecRun, reqRecRun)
	if recRecRun.Code != http.StatusOK || !strings.Contains(recRecRun.Body.String(), `"created_count":1`) {
		t.Fatalf("expected recurring run to create 1 tx, got %d %s", recRecRun.Code, recRecRun.Body.String())
	}

	// Verify full SQLite database backup download via VACUUM INTO
	reqBackup := httptest.NewRequest(http.MethodGet, "/api/v1/backup/database", nil)
	recBackup := httptest.NewRecorder()
	handler.ServeHTTP(recBackup, reqBackup)
	if recBackup.Code != http.StatusOK {
		t.Fatalf("expected 200 on backup/database, got %d: %s", recBackup.Code, recBackup.Body.String())
	}
	if !strings.HasPrefix(recBackup.Body.String(), "SQLite format 3\x00") {
		t.Fatalf("expected valid SQLite header in database backup, got %d bytes", recBackup.Body.Len())
	}
	if cd := recBackup.Header().Get("Content-Disposition"); !strings.Contains(cd, ".db") {
		t.Fatalf("expected .db Content-Disposition, got %q", cd)
	}
}

type apiRTFunc func(*http.Request) (*http.Response, error)

func (f apiRTFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCookieAuthLogoutAndRateLimiting(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := NewServer(store, ingest.NewPipeline(store, nil), nil, "super-secret")
	handler := srv.Router("")

	// 1. Repeated uncredentialed /auth/status calls must NOT trigger 429.
	for i := 0; i < 20; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
		req.RemoteAddr = "192.0.2.10:12345"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"authenticated":false`) {
			t.Fatalf("iter %d expected 200 authenticated=false, got %d %s", i, rec.Code, rec.Body.String())
		}
	}

	// 2. Verify login sets HttpOnly SameSite=Strict session cookie.
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/verify", bytes.NewBufferString(`{"password":"super-secret"}`))
	reqLogin.RemoteAddr = "192.0.2.10:12345"
	recLogin := httptest.NewRecorder()
	handler.ServeHTTP(recLogin, reqLogin)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d %s", recLogin.Code, recLogin.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range recLogin.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected HttpOnly SameSite=Strict session cookie, got %+v", sessionCookie)
	}

	// 3. Session cookie grants access to protected route.
	reqDash := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
	reqDash.RemoteAddr = "192.0.2.10:12345"
	reqDash.AddCookie(sessionCookie)
	recDash := httptest.NewRecorder()
	handler.ServeHTTP(recDash, reqDash)
	if recDash.Code != http.StatusOK {
		t.Fatalf("expected 200 on dashboard with session cookie, got %d %s", recDash.Code, recDash.Body.String())
	}

	// 4. Logout clears the cookie.
	reqLogout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	reqLogout.RemoteAddr = "192.0.2.10:12345"
	recLogout := httptest.NewRecorder()
	handler.ServeHTTP(recLogout, reqLogout)
	if recLogout.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", recLogout.Code)
	}
	var cleared *http.Cookie
	for _, c := range recLogout.Result().Cookies() {
		if c.Name == sessionCookieName {
			cleared = c
			break
		}
	}
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("expected cleared session cookie with MaxAge < 0, got %+v", cleared)
	}

	// 5. 15 failed X-App-Password attempts with spoofed X-Forwarded-For trigger 429 on 16th attempt (even with correct password).
	for i := 0; i < 15; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
		req.RemoteAddr = "192.0.2.50:22222"
		req.Header.Set("X-Forwarded-For", "198.51.100."+string(rune('1'+i%9)))
		req.Header.Set("X-App-Password", "wrong")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, rec.Code)
		}
	}

	// 16th attempt on /api/v1/dashboard with CORRECT header password -> 429.
	reqBlockedDash := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
	reqBlockedDash.RemoteAddr = "192.0.2.50:22222"
	reqBlockedDash.Header.Set("X-Forwarded-For", "203.0.113.99")
	reqBlockedDash.Header.Set("X-App-Password", "super-secret")
	recBlockedDash := httptest.NewRecorder()
	handler.ServeHTTP(recBlockedDash, reqBlockedDash)
	if recBlockedDash.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on rate-limited dashboard even with right header password, got %d", recBlockedDash.Code)
	}

	// 16th attempt on /api/v1/auth/status with CORRECT header password -> 429.
	reqBlockedStatus := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
	reqBlockedStatus.RemoteAddr = "192.0.2.50:22222"
	reqBlockedStatus.Header.Set("X-Forwarded-For", "203.0.113.100")
	reqBlockedStatus.Header.Set("X-App-Password", "super-secret")
	recBlockedStatus := httptest.NewRecorder()
	handler.ServeHTTP(recBlockedStatus, reqBlockedStatus)
	if recBlockedStatus.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on rate-limited auth/status even with right header password, got %d", recBlockedStatus.Code)
	}

	// Previously issued valid session cookie still works from the rate-limited IP.
	reqCookieStillOK := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
	reqCookieStillOK.RemoteAddr = "192.0.2.50:22222"
	reqCookieStillOK.AddCookie(sessionCookie)
	recCookieStillOK := httptest.NewRecorder()
	handler.ServeHTTP(recCookieStillOK, reqCookieStillOK)
	if recCookieStillOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid session cookie despite header rate limit, got %d", recCookieStillOK.Code)
	}
}

func TestConfigExportMasksSecretsByDefaultAndChannelCustomHeaders(t *testing.T) {
	srv, handler, apiKey := newTestAPIServer(t)
	ctx := context.Background()

	ch := &domain.NotificationChannel{
		Name:    "Secure Hook",
		Type:    "webhook",
		Enabled: true,
		Events:  []string{notify.EventExpenseRecorded},
		Config: domain.ChannelConfig{
			URL:      "https://hook.test/secure",
			BotToken: "secret-bot",
			Secret:   "secret-hmac",
			Params:   map[string]string{"custom_headers": "Authorization: Bearer tok", "extra": "visible"},
		},
	}
	if err := srv.store.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	_ = srv.store.SaveSetting(ctx, "llm", domain.LLMSettings{
		Provider:         "gemini",
		Model:            "m",
		APIKey:           "secret-llm",
		FallbackEnabled:  true,
		FallbackProvider: "openai",
		FallbackModel:    "gpt-m",
		FallbackAPIKey:   "secret-fallback-llm",
	})
	_ = srv.store.SaveSetting(ctx, "email", domain.EmailSettings{IMAPHost: "imap.test", IMAPPassword: "secret-imap"})

	// 1. GET /channels masks custom_headers to "***".
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/channels", nil)
	recList := httptest.NewRecorder()
	handler.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK || strings.Contains(recList.Body.String(), "Bearer tok") || !strings.Contains(recList.Body.String(), `"custom_headers":"***"`) {
		t.Fatalf("expected custom_headers masked in GET /channels, got %d %s", recList.Code, recList.Body.String())
	}

	// 1b. GET /settings masks both APIKey and FallbackAPIKey; PUT /settings/llm preserves both when "***".
	reqSett := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	recSett := httptest.NewRecorder()
	handler.ServeHTTP(recSett, reqSett)
	if recSett.Code != http.StatusOK || strings.Contains(recSett.Body.String(), "secret-llm") || strings.Contains(recSett.Body.String(), "secret-fallback-llm") || !strings.Contains(recSett.Body.String(), `"fallback_api_key":"***"`) {
		t.Fatalf("expected fallback_api_key masked in GET /settings, got %d %s", recSett.Code, recSett.Body.String())
	}
	putLLM := `{"provider":"gemini","model":"m2","api_key":"***","fallback_enabled":true,"fallback_provider":"openai","fallback_model":"gpt-m2","fallback_api_key":"***"}`
	reqPutLLM := httptest.NewRequest(http.MethodPut, "/api/v1/settings/llm", bytes.NewBufferString(putLLM))
	reqPutLLM.Header.Set("Content-Type", "application/json")
	recPutLLM := httptest.NewRecorder()
	handler.ServeHTTP(recPutLLM, reqPutLLM)
	if recPutLLM.Code != http.StatusOK {
		t.Fatalf("expected 200 on PUT /settings/llm, got %d %s", recPutLLM.Code, recPutLLM.Body.String())
	}
	var savedLLM domain.LLMSettings
	_ = srv.store.GetSetting(ctx, "llm", &savedLLM)
	if savedLLM.APIKey != "secret-llm" || savedLLM.FallbackAPIKey != "secret-fallback-llm" || savedLLM.FallbackModel != "gpt-m2" {
		t.Fatalf("expected both LLM keys preserved on masked PUT, got %+v", savedLLM)
	}

	// 1c. ImportConfig preserves masked FallbackAPIKey.
	impPayload := domain.ConfigExport{
		Settings: domain.AllSettings{
			LLM: domain.LLMSettings{
				Provider:         "gemini",
				Model:            "m3",
				APIKey:           "***",
				FallbackEnabled:  true,
				FallbackProvider: "openai",
				FallbackModel:    "gpt-m3",
				FallbackAPIKey:   "***",
			},
		},
	}
	if err := srv.store.ImportConfig(ctx, &impPayload); err != nil {
		t.Fatalf("ImportConfig: %v", err)
	}
	var importedLLM domain.LLMSettings
	_ = srv.store.GetSetting(ctx, "llm", &importedLLM)
	if importedLLM.APIKey != "secret-llm" || importedLLM.FallbackAPIKey != "secret-fallback-llm" || importedLLM.FallbackModel != "gpt-m3" {
		t.Fatalf("expected both LLM keys preserved on ImportConfig, got %+v", importedLLM)
	}

	// 2. PUT /channels/{id} with custom_headers="***" preserves original header in DB.
	updPayload := `{"name":"Secure Hook 2","type":"webhook","enabled":true,"events":["expense.recorded"],"config":{"url":"https://hook.test/secure","bot_token":"***","secret":"***","params":{"custom_headers":"***","extra":"updated"}}}`
	reqUpd := httptest.NewRequest(http.MethodPut, "/api/v1/channels/"+ch.ID, bytes.NewBufferString(updPayload))
	reqUpd.Header.Set("Content-Type", "application/json")
	recUpd := httptest.NewRecorder()
	handler.ServeHTTP(recUpd, reqUpd)
	if recUpd.Code != http.StatusOK {
		t.Fatalf("expected 200 on PUT /channels, got %d %s", recUpd.Code, recUpd.Body.String())
	}
	reloaded, err := srv.store.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if reloaded.Config.Params["custom_headers"] != "Authorization: Bearer tok" || reloaded.Config.Params["extra"] != "updated" {
		t.Fatalf("expected custom_headers preserved on masked update, got %+v", reloaded.Config.Params)
	}

	// 3. GET /config/export masks all secrets by default.
	reqExp := httptest.NewRequest(http.MethodGet, "/api/v1/config/export", nil)
	recExp := httptest.NewRecorder()
	handler.ServeHTTP(recExp, reqExp)
	bodyMasked := recExp.Body.String()
	if recExp.Code != http.StatusOK {
		t.Fatalf("expected 200 on config/export, got %d %s", recExp.Code, bodyMasked)
	}
	for _, secret := range []string{"secret-bot", "secret-hmac", "Bearer tok", "secret-llm", "secret-fallback-llm", "secret-imap", apiKey} {
		if strings.Contains(bodyMasked, secret) {
			t.Fatalf("expected secret %q masked in default config export", secret)
		}
	}

	// 4. GET /config/export?include_secrets=true returns unmasked secrets.
	reqExpRaw := httptest.NewRequest(http.MethodGet, "/api/v1/config/export?include_secrets=true", nil)
	recExpRaw := httptest.NewRecorder()
	handler.ServeHTTP(recExpRaw, reqExpRaw)
	bodyRaw := recExpRaw.Body.String()
	if recExpRaw.Code != http.StatusOK {
		t.Fatalf("expected 200 on config/export?include_secrets=true, got %d", recExpRaw.Code)
	}
	for _, secret := range []string{"secret-bot", "secret-hmac", "Bearer tok", "secret-llm", "secret-fallback-llm", "secret-imap", apiKey} {
		if !strings.Contains(bodyRaw, secret) {
			t.Fatalf("expected secret %q present when include_secrets=true", secret)
		}
	}
}

func TestManualTransactionTriggersBudgetAlert(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()

	alertCh := make(chan notify.NotificationEvent, 1)
	dispatcher := notify.NewDispatcher(store)
	dispatcher.SetHTTPClient(&http.Client{
		Transport: apiRTFunc(func(r *http.Request) (*http.Response, error) {
			var ev notify.NotificationEvent
			_ = json.NewDecoder(r.Body).Decode(&ev)
			if ev.Type == notify.EventBudgetAlert {
				select {
				case alertCh <- ev:
				default:
				}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("ok")),
				Header:     make(http.Header),
			}, nil
		}),
	})

	if err := store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency:      "USD",
		Timezone:             "UTC",
		MonthlyBudget:        100,
		BudgetAlertThreshold: 80,
	}); err != nil {
		t.Fatalf("SaveSetting general: %v", err)
	}
	if err := store.CreateChannel(ctx, &domain.NotificationChannel{
		Name:    "Budget Webhook",
		Type:    "webhook",
		Enabled: true,
		Events:  []string{notify.EventBudgetAlert},
		Config:  domain.ChannelConfig{URL: "https://hook.test/budget"},
	}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}

	p := ingest.NewPipeline(store, dispatcher)
	srv := NewServer(store, p, dispatcher, "")
	handler := srv.Router("")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/transactions", bytes.NewBufferString(`{"tx_type":"expense","amount":90,"currency":"USD","merchant":"Groceries","category_id":"cat_food"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating manual tx, got %d %s", rec.Code, rec.Body.String())
	}

	select {
	case ev := <-alertCh:
		if ev.Type != notify.EventBudgetAlert || !strings.Contains(ev.Title, "90%") {
			t.Fatalf("unexpected budget alert event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for budget_alert notification after manual transaction")
	}
}

func TestTransactionsSummaryAndExtendedFilters(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()

	_ = store.CreateTransaction(ctx, &domain.Transaction{TxType: domain.TxTypeExpense, Amount: 100, Currency: "USD", Merchant: "A", PaymentMethod: "Visa", IsReconciled: true, OccurredAt: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)})
	_ = store.CreateTransaction(ctx, &domain.Transaction{TxType: domain.TxTypeExpense, Amount: 50, Currency: "USD", Merchant: "B", PaymentMethod: "Cash", IsReconciled: false, OccurredAt: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)})
	_ = store.CreateTransaction(ctx, &domain.Transaction{TxType: domain.TxTypeRefund, Amount: 20, Currency: "USD", Merchant: "C", PaymentMethod: "Visa", IsReconciled: true, OccurredAt: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)})
	_ = store.CreateTransaction(ctx, &domain.Transaction{TxType: domain.TxTypeIncome, Amount: 500, Currency: "USD", Merchant: "Salary", PaymentMethod: "Bank", IsReconciled: false, OccurredAt: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)})

	srv := NewServer(store, nil, nil, "")
	handler := srv.Router("")

	// 1. Custom date range summary (2026-11-25 ~ 2026-12-10): exp 100 + exp 50 - refund 20 = 130
	req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions/summary?from_date=2026-11-25&to_date=2026-12-10", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on summary, got %d %s", rec.Code, rec.Body.String())
	}
	var sum domain.TransactionSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if sum.Count != 3 || sum.NetSpend != 130 || sum.RefundTotal != 20 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	// 2. Payment method + reconciled + amount_desc sort
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?payment_method=visa&reconciled=true&sort=amount_desc", nil)
	recList := httptest.NewRecorder()
	handler.ServeHTTP(recList, reqList)
	var list []domain.Transaction
	if err := json.Unmarshal(recList.Body.Bytes(), &list); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(list) != 2 || list[0].Amount != 100 || list[1].Amount != 20 {
		t.Fatalf("unexpected filtered/sorted list: %+v", list)
	}
}
