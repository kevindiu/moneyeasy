package api

import (
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/report"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// --- Settings & Config Export/Import ---

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.GetAllSettings(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if strings.TrimSpace(all.LLM.ExtractionSystemPrompt) == "" {
		all.LLM.ExtractionSystemPrompt = llm.DefaultExtractionSystemPrompt
	}
	if strings.TrimSpace(all.LLM.ReportSystemPrompt) == "" {
		all.LLM.ReportSystemPrompt = llm.DefaultReportSystemPrompt
	}
	if strings.TrimSpace(all.LLM.CSVCategorizeSystemPrompt) == "" {
		all.LLM.CSVCategorizeSystemPrompt = llm.DefaultCSVCategorizeSystemPrompt
	}
	if strings.TrimSpace(all.LLM.CSVDetectSystemPrompt) == "" {
		all.LLM.CSVDetectSystemPrompt = llm.DefaultCSVDetectSystemPrompt
	}
	all.Email.NormalizeAccounts()
	writeJSON(w, http.StatusOK, maskAllSettings(all))
}

func (s *Server) handleUpdateSetting(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	switch key {
	case "general":
		var v domain.GeneralSettings
		if err := decodeJSON(r, &v); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		if err := s.store.SaveSetting(r.Context(), "general", v); err != nil {
			handleStoreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	case "llm":
		var v domain.LLMSettings
		if err := decodeJSON(r, &v); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		if v.APIKey == "***" || v.FallbackAPIKey == "***" {
			var prev domain.LLMSettings
			if err := s.store.GetSetting(r.Context(), "llm", &prev); err == nil {
				if v.APIKey == "***" {
					v.APIKey = prev.APIKey
				}
				if v.FallbackAPIKey == "***" {
					v.FallbackAPIKey = prev.FallbackAPIKey
				}
			} else {
				if v.APIKey == "***" {
					v.APIKey = ""
				}
				if v.FallbackAPIKey == "***" {
					v.FallbackAPIKey = ""
				}
			}
		}
		if err := s.store.SaveSetting(r.Context(), "llm", v); err != nil {
			handleStoreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, maskLLMSettings(v))
	case "dedup":
		var v domain.DedupSettings
		if err := decodeJSON(r, &v); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		if err := s.store.SaveSetting(r.Context(), "dedup", v); err != nil {
			handleStoreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	case "email":
		var v domain.EmailSettings
		if err := decodeJSON(r, &v); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		v.NormalizeAccounts()
		var prev domain.EmailSettings
		if err := s.store.GetSetting(r.Context(), "email", &prev); err == nil {
			prev.NormalizeAccounts()
			prevByID := make(map[string]domain.IMAPAccount, len(prev.Accounts))
			for _, pa := range prev.Accounts {
				prevByID[pa.ID] = pa
			}
			for i := range v.Accounts {
				if pa, ok := prevByID[v.Accounts[i].ID]; ok {
					if v.Accounts[i].Password == "***" || v.Accounts[i].Password == "" {
						v.Accounts[i].Password = pa.Password
					}
					sameTarget := strings.EqualFold(strings.TrimSpace(v.Accounts[i].Host), strings.TrimSpace(pa.Host)) &&
						strings.EqualFold(strings.TrimSpace(v.Accounts[i].Username), strings.TrimSpace(pa.Username)) &&
						strings.TrimSpace(v.Accounts[i].Folder) == strings.TrimSpace(pa.Folder)
					if sameTarget {
						if v.Accounts[i].LastUID == 0 {
							v.Accounts[i].LastUID = pa.LastUID
						}
						if v.Accounts[i].UIDValidity == 0 {
							v.Accounts[i].UIDValidity = pa.UIDValidity
						}
						if v.Accounts[i].LastSyncAt == nil {
							v.Accounts[i].LastSyncAt = pa.LastSyncAt
						}
						if v.Accounts[i].LastError == "" {
							v.Accounts[i].LastError = pa.LastError
						}
					} else {
						v.Accounts[i].LastUID = 0
						v.Accounts[i].UIDValidity = 0
					}
				}
			}
			// Keep legacy single-account fields in sync with first account (or cleared if empty)
			if len(v.Accounts) > 0 {
				first := v.Accounts[0]
				v.IMAPEnabled = first.Enabled
				v.IMAPHost = first.Host
				v.IMAPPort = first.Port
				v.IMAPUsername = first.Username
				v.IMAPPassword = first.Password
				v.IMAPFolder = first.Folder
				v.LastUID = first.LastUID
				v.LastSyncAt = first.LastSyncAt
				v.LastError = first.LastError
			} else {
				v.IMAPEnabled = false
				v.IMAPHost = ""
				v.IMAPUsername = ""
				v.IMAPPassword = ""
				v.LastUID = 0
				v.LastSyncAt = nil
				v.LastError = ""
			}
		}
		if err := s.store.SaveSetting(r.Context(), "email", v); err != nil {
			handleStoreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, maskEmailSettings(v))
	case "reports":
		var v domain.ReportSettings
		if err := decodeJSON(r, &v); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		var prev domain.ReportSettings
		if err := s.store.GetSetting(r.Context(), "reports", &prev); err == nil {
			if v.Daily.LastSentKey == "" {
				v.Daily.LastSentKey = prev.Daily.LastSentKey
			}
			if v.Weekly.LastSentKey == "" {
				v.Weekly.LastSentKey = prev.Weekly.LastSentKey
			}
			if v.Monthly.LastSentKey == "" {
				v.Monthly.LastSentKey = prev.Monthly.LastSentKey
			}
		}
		if err := s.store.SaveSetting(r.Context(), "reports", v); err != nil {
			handleStoreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	default:
		writeError(w, http.StatusBadRequest, "unknown setting key")
	}
}

func (s *Server) handleRotateAPIKey(w http.ResponseWriter, r *http.Request) {
	newKey, err := s.store.RotateAPIKey(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.SecuritySettings{APIKey: newKey})
}

func (s *Server) handleExportConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.ExportConfig(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	includeSecrets := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("include_secrets")), "true")
	if !includeSecrets {
		cfg.Settings = maskAllSettings(cfg.Settings)
		cfg.Settings.Security.APIKey = maskSecret(cfg.Settings.Security.APIKey)
		maskedChannels := make([]domain.NotificationChannel, len(cfg.Channels))
		for i, ch := range cfg.Channels {
			maskedChannels[i] = maskChannel(ch)
		}
		cfg.Channels = maskedChannels
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleImportConfig(w http.ResponseWriter, r *http.Request) {
	var cfg domain.ConfigExport
	if err := decodeJSON(r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid config json")
		return
	}
	if err := s.store.ImportConfig(r.Context(), &cfg); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"imported": true})
}

func (s *Server) handleBackupDatabase(w http.ResponseWriter, r *http.Request) {
	tmpDir, err := os.MkdirTemp("", "moneyeasy-backup-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create temp backup dir")
		return
	}
	defer os.RemoveAll(tmpDir)

	destPath := filepath.Join(tmpDir, "moneyeasy.db")
	if err := s.store.BackupToFile(r.Context(), destPath); err != nil {
		handleStoreErr(w, err)
		return
	}

	f, err := os.Open(destPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read backup file")
		return
	}
	defer f.Close()

	filename := fmt.Sprintf("moneyeasy-backup-%s.db", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	if info, err := f.Stat(); err == nil {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

// --- Reports Preview & Send ---

type reportReq struct {
	Period            string   `json:"period"` // daily, weekly, monthly, custom
	FromDate          string   `json:"from_date,omitempty"`
	ToDate            string   `json:"to_date,omitempty"`
	Tag               string   `json:"tag,omitempty"`
	PaymentMethod     string   `json:"payment_method,omitempty"`
	ExcludeCategories []string `json:"exclude_categories,omitempty"`
	UseAI             bool     `json:"use_ai"`
	ChannelIDs        []string `json:"channel_ids"`
}

func (s *Server) handlePreviewReport(w http.ResponseWriter, r *http.Request) {
	var req reportReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Period == "" {
		req.Period = "daily"
	}
	data, err := report.GenerateWithOptions(r.Context(), s.store, llm.NewProvider, report.GenerateOptions{
		Period:            req.Period,
		FromDate:          req.FromDate,
		ToDate:            req.ToDate,
		Tag:               req.Tag,
		PaymentMethod:     req.PaymentMethod,
		ExcludeCategories: req.ExcludeCategories,
		UseAI:             req.UseAI,
		Now:               time.Now(),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleSendReport(w http.ResponseWriter, r *http.Request) {
	var req reportReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Period == "" {
		req.Period = "daily"
	}
	rs := s.reportScheduler
	if rs == nil {
		rs = report.NewScheduler(s.store, s.dispatcher)
	}
	data, err := rs.SendNowWithOptions(r.Context(), report.GenerateOptions{
		Period:            req.Period,
		FromDate:          req.FromDate,
		ToDate:            req.ToDate,
		Tag:               req.Tag,
		PaymentMethod:     req.PaymentMethod,
		ExcludeCategories: req.ExcludeCategories,
		UseAI:             req.UseAI,
		Now:               time.Now(),
	}, req.ChannelIDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, data)
}

// --- Rule Tester & LLM Test / Defaults ---

func (s *Server) handleTestRules(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Scope    string `json:"scope"`
		AppName  string `json:"app_name"`
		Merchant string `json:"merchant"`
		Text     string `json:"text"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Scope == "" {
		req.Scope = "push"
	}
	rules, err := s.store.ListRules(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	cats, _ := s.store.ListCategories(r.Context())

	skipped, skipReason := ingest.EvaluatePreFilters(rules, req.Scope, req.AppName, req.Text)
	catID, pm, matchedCat := ingest.EvaluateCategorizeRules(rules, req.Scope, req.Merchant, req.Text)

	catName := ""
	for _, c := range cats {
		if c.ID == catID {
			catName = c.Icon + " " + c.Name
			break
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"prefilter_skipped":  skipped,
		"skip_reason":        skipReason,
		"matched_categorize": matchedCat,
		"category_id":        catID,
		"category_name":      catName,
		"payment_method":     pm,
	})
}

func (s *Server) handleTestLLM(w http.ResponseWriter, r *http.Request) {
	var req struct {
		domain.LLMSettings
		SampleText string `json:"sample_text"`
		Target     string `json:"target"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	var prev domain.LLMSettings
	_ = s.store.GetSetting(r.Context(), "llm", &prev)

	cfg := req.LLMSettings
	if strings.EqualFold(strings.TrimSpace(req.Target), "fallback") {
		fbKey := strings.TrimSpace(cfg.FallbackAPIKey)
		if fbKey == "***" || (fbKey == "" && strings.EqualFold(strings.TrimSpace(cfg.FallbackProvider), strings.TrimSpace(prev.FallbackProvider))) {
			fbKey = prev.FallbackAPIKey
		}
		cfg = domain.LLMSettings{
			Provider:               cfg.FallbackProvider,
			Model:                  cfg.FallbackModel,
			APIKey:                 fbKey,
			BaseURL:                cfg.FallbackBaseURL,
			CustomInstructions:     cfg.CustomInstructions,
			ExtractionSystemPrompt: cfg.ExtractionSystemPrompt,
		}
	} else {
		if cfg.APIKey == "***" || (cfg.APIKey == "" && strings.EqualFold(strings.TrimSpace(cfg.Provider), strings.TrimSpace(prev.Provider))) {
			cfg.APIKey = prev.APIKey
		}
		if cfg.FallbackAPIKey == "***" || (cfg.FallbackAPIKey == "" && strings.EqualFold(strings.TrimSpace(cfg.FallbackProvider), strings.TrimSpace(prev.FallbackProvider))) {
			cfg.FallbackAPIKey = prev.FallbackAPIKey
		}
	}
	cfg = llm.ApplyEnvFallback(cfg)

	provider, err := llm.NewProvider(cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	settings, _ := s.store.GetAllSettings(r.Context())
	cats, _ := s.store.ListCategories(r.Context())
	catNames := make([]string, 0, len(cats))
	for _, c := range cats {
		catNames = append(catNames, c.Name)
	}

	sample := strings.TrimSpace(req.SampleText)
	if sample == "" {
		sample = "You spent 12.50 at Coffee Shop using Credit Card."
	}

	start := time.Now()
	res, err := provider.ExtractExpense(r.Context(), llm.ExtractRequest{
		Source:               "push",
		AppName:              "BankApp",
		RawText:              sample,
		ReceivedAt:           time.Now(),
		DefaultCurrency:      settings.General.DefaultCurrency,
		Timezone:             settings.General.Timezone,
		Categories:           catNames,
		PaymentMethods:       settings.General.PaymentMethods,
		CustomInstructions:   cfg.CustomInstructions,
		SystemPromptOverride: cfg.ExtractionSystemPrompt,
	})
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"provider":   provider.Name(),
		"latency_ms": latencyMs,
		"result":     res,
	})
}

func (s *Server) handleGetLLMDefaults(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"extraction_system_prompt":     llm.DefaultExtractionSystemPrompt,
		"report_system_prompt":         llm.DefaultReportSystemPrompt,
		"csv_categorize_system_prompt": llm.DefaultCSVCategorizeSystemPrompt,
		"csv_detect_system_prompt":     llm.DefaultCSVDetectSystemPrompt,
	})
}

// --- Region Presets ---

func (s *Server) handleListRegionPresets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, domain.BuiltinRegionPresets())
}

func (s *Server) handleApplyRegionPreset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PresetID           string `json:"preset_id"`
		IncludeCSVProfiles *bool  `json:"include_csv_profiles"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	preset, ok := domain.FindRegionPreset(req.PresetID)
	if !ok {
		writeError(w, http.StatusNotFound, "region preset not found")
		return
	}

	ctx := r.Context()
	settings, err := s.store.GetAllSettings(ctx)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	settings.General.DefaultCurrency = preset.DefaultCurrency
	settings.General.Timezone = preset.Timezone
	settings.General.PaymentMethods = preset.PaymentMethods
	if err := s.store.SaveSetting(ctx, "general", settings.General); err != nil {
		handleStoreErr(w, err)
		return
	}
	settings.LLM.CustomInstructions = preset.CustomInstructions
	if err := s.store.SaveSetting(ctx, "llm", settings.LLM); err != nil {
		handleStoreErr(w, err)
		return
	}

	settings.Email.SenderWhitelist = preset.SenderWhitelist
	if err := s.store.SaveSetting(ctx, "email", settings.Email); err != nil {
		handleStoreErr(w, err)
		return
	}

	includeCSV := true
	if req.IncludeCSVProfiles != nil {
		includeCSV = *req.IncludeCSVProfiles
	}
	if includeCSV {
		for _, prof := range preset.CSVProfiles {
			p := prof
			if err := s.store.UpdateCSVProfile(ctx, &p); errors.Is(err, db.ErrNotFound) {
				if err := s.store.CreateCSVProfile(ctx, &p); err != nil {
					handleStoreErr(w, err)
					return
				}
			} else if err != nil {
				handleStoreErr(w, err)
				return
			}
		}
	}

	updated, err := s.store.GetAllSettings(ctx)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, maskAllSettings(updated))
}

// --- LLM Providers Registry ---

func (s *Server) handleListLLMProviders(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, llm.RegisteredProviders())
}

func (s *Server) handleListLLMModels(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string `json:"provider"`
		APIKey   string `json:"api_key"`
		BaseURL  string `json:"base_url"`
		Slot     string `json:"slot"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	var saved domain.LLMSettings
	_ = s.store.GetSetting(r.Context(), "llm", &saved)

	cfg := domain.LLMSettings{
		Provider: strings.TrimSpace(req.Provider),
		APIKey:   strings.TrimSpace(req.APIKey),
		BaseURL:  strings.TrimSpace(req.BaseURL),
	}
	if strings.EqualFold(strings.TrimSpace(req.Slot), "fallback") {
		if cfg.Provider == "" {
			cfg.Provider = saved.FallbackProvider
		}
		if cfg.APIKey == "***" {
			cfg.APIKey = saved.FallbackAPIKey
		}
		if cfg.APIKey == "" && strings.EqualFold(cfg.Provider, saved.FallbackProvider) {
			cfg.APIKey = saved.FallbackAPIKey
		}
	} else {
		if cfg.Provider == "" {
			cfg.Provider = saved.Provider
		}
		if cfg.APIKey == "***" {
			cfg.APIKey = saved.APIKey
		}
		if cfg.APIKey == "" && strings.EqualFold(cfg.Provider, saved.Provider) {
			cfg.APIKey = saved.APIKey
		}
	}
	cfg = llm.ApplyEnvFallback(cfg)

	models, err := llm.ListModels(r.Context(), cfg)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": cfg.Provider,
		"models":   models,
	})
}

// --- Report Template Default ---

func (s *Server) handleGetReportTemplateDefault(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"template": report.DefaultReportTemplate,
	})
}
