package api

import (
	"crypto/subtle"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"github.com/kevindiu/moneyeasy/internal/ingest/csvimport"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"github.com/kevindiu/moneyeasy/internal/notify"
	"github.com/kevindiu/moneyeasy/internal/report"
	"github.com/kevindiu/moneyeasy/internal/version"
)

type Server struct {
	store           *db.Store
	pipeline        *ingest.Pipeline
	dispatcher      *notify.Dispatcher
	imapPoller      *ingest.IMAPPoller
	reportScheduler *report.Scheduler
	appPassword     string
}

func NewServer(store *db.Store, pipeline *ingest.Pipeline, dispatcher *notify.Dispatcher, appPassword string) *Server {
	return &Server{
		store:       store,
		pipeline:    pipeline,
		dispatcher:  dispatcher,
		appPassword: strings.TrimSpace(appPassword),
	}
}

func (s *Server) SetIMAPPoller(p *ingest.IMAPPoller) {
	s.imapPoller = p
}

func (s *Server) SetReportScheduler(rs *report.Scheduler) {
	s.reportScheduler = rs
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"version":    version.Version,
		"commit":     version.Commit,
		"build_date": version.BuildDate,
		"time":       time.Now().UTC(),
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	required := s.appPassword != ""
	authenticated := !required || s.checkAppPassword(r)
	writeJSON(w, http.StatusOK, map[string]bool{
		"password_required": required,
		"authenticated":     authenticated,
	})
}

func (s *Server) handleAuthVerify(w http.ResponseWriter, r *http.Request) {
	if s.appPassword == "" {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if subtle.ConstantTimeCompare([]byte(body.Password), []byte(s.appPassword)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Dashboard ---

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	period := strings.TrimSpace(r.URL.Query().Get("period"))
	anchor := strings.TrimSpace(r.URL.Query().Get("date"))
	if anchor == "" {
		anchor = strings.TrimSpace(r.URL.Query().Get("month"))
	}
	if period == "" {
		period = "month"
	}
	summary, err := s.store.GetDashboardForPeriod(r.Context(), period, anchor)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// --- Transactions ---

type transactionReq struct {
	TxType        string   `json:"tx_type"`
	Amount        float64  `json:"amount"`
	Currency      string   `json:"currency"`
	Merchant      string   `json:"merchant"`
	CategoryID    string   `json:"category_id"`
	PaymentMethod string   `json:"payment_method"`
	OccurredAt    string   `json:"occurred_at"`
	Source        string   `json:"source"`
	IsReconciled  bool     `json:"is_reconciled"`
	Tags          []string `json:"tags"`
	Note          string   `json:"note"`
}

func (s *Server) handleListTransactions(w http.ResponseWriter, r *http.Request) {
	var general domain.GeneralSettings
	_ = s.store.GetSetting(r.Context(), "general", &general)
	var loc *time.Location
	if general.Timezone != "" {
		if l, err := time.LoadLocation(general.Timezone); err == nil {
			loc = l
		}
	}

	limit := parseIntQuery(r, "limit", 200)
	if limit > 500 {
		limit = 500
	}
	txs, err := s.store.ListTransactions(r.Context(), db.TransactionFilter{
		Month:      strings.TrimSpace(r.URL.Query().Get("month")),
		CategoryID: strings.TrimSpace(r.URL.Query().Get("category_id")),
		Source:     strings.TrimSpace(r.URL.Query().Get("source")),
		TxType:     strings.TrimSpace(r.URL.Query().Get("tx_type")),
		Tag:        strings.TrimSpace(r.URL.Query().Get("tag")),
		Query:      strings.TrimSpace(r.URL.Query().Get("q")),
		Limit:      limit,
		Offset:     parseIntQuery(r, "offset", 0),
		Location:   loc,
	})
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, txs)
}

func (s *Server) handleCreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req transactionReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Amount <= 0 {
		writeError(w, http.StatusBadRequest, "amount must be greater than 0")
		return
	}
	var general domain.GeneralSettings
	_ = s.store.GetSetting(r.Context(), "general", &general)

	currency := strings.TrimSpace(req.Currency)
	if currency == "" {
		currency = general.DefaultCurrency
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "manual"
	}

	tx := &domain.Transaction{
		TxType:        domain.NormalizeTxType(req.TxType),
		Amount:        req.Amount,
		Currency:      currency,
		Merchant:      strings.TrimSpace(req.Merchant),
		CategoryID:    strings.TrimSpace(req.CategoryID),
		PaymentMethod: strings.TrimSpace(req.PaymentMethod),
		OccurredAt:    parseDateTime(req.OccurredAt, general.Timezone, time.Now().UTC()),
		Source:        source,
		IsReconciled:  req.IsReconciled,
		Tags:          domain.NormalizeTags(req.Tags),
		Note:          strings.TrimSpace(req.Note),
	}
	if err := s.store.CreateTransaction(r.Context(), tx); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, tx)
}

func (s *Server) handleUpdateTransaction(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := s.store.GetTransaction(r.Context(), id)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	var req transactionReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Amount <= 0 {
		writeError(w, http.StatusBadRequest, "amount must be greater than 0")
		return
	}
	var general domain.GeneralSettings
	_ = s.store.GetSetting(r.Context(), "general", &general)

	if strings.TrimSpace(req.TxType) != "" {
		existing.TxType = domain.NormalizeTxType(req.TxType)
	}
	existing.Amount = req.Amount
	if strings.TrimSpace(req.Currency) != "" {
		existing.Currency = strings.TrimSpace(req.Currency)
	}
	existing.Merchant = strings.TrimSpace(req.Merchant)
	existing.CategoryID = strings.TrimSpace(req.CategoryID)
	existing.PaymentMethod = strings.TrimSpace(req.PaymentMethod)
	if strings.TrimSpace(req.OccurredAt) != "" {
		existing.OccurredAt = parseDateTime(req.OccurredAt, general.Timezone, existing.OccurredAt)
	}
	existing.IsReconciled = req.IsReconciled
	if req.Tags != nil {
		existing.Tags = domain.NormalizeTags(req.Tags)
	}
	existing.Note = strings.TrimSpace(req.Note)

	if err := s.store.UpdateTransaction(r.Context(), existing); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteTransaction(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.DeleteTransaction(r.Context(), id); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// --- Raw Events & Ingestion ---

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.store.ListRawEvents(r.Context(), db.EventFilter{
		Status: strings.TrimSpace(r.URL.Query().Get("status")),
		Source: strings.TrimSpace(r.URL.Query().Get("source")),
		Limit:  parseIntQuery(r, "limit", 200),
		Offset: parseIntQuery(r, "offset", 0),
	})
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *Server) handleGetEvent(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ev, err := s.store.GetRawEvent(r.Context(), id)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (s *Server) handleForceRecordEvent(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req ingest.ForceRecordInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	res, err := s.pipeline.ForceRecordEvent(r.Context(), id, req)
	if err != nil {
		if ingest.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "event not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteEvent(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.DeleteRawEvent(r.Context(), id); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleIngestPush(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	raw := strings.TrimSpace(string(bodyBytes))
	if raw == "" {
		writeError(w, http.StatusBadRequest, "empty request body")
		return
	}

	var in ingest.PushInput
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(contentType, "application/json") || strings.HasPrefix(raw, "{") {
		if err := json.Unmarshal(bodyBytes, &in); err != nil {
			// Fallback to raw text if malformed JSON came from a Shortcut template
			in = ingest.PushInput{Text: raw}
		}
	} else {
		in = ingest.PushInput{Text: raw}
	}
	if in.App == "" && in.AppName == "" {
		if qApp := strings.TrimSpace(r.URL.Query().Get("app")); qApp != "" {
			in.App = qApp
		}
	}
	in.RawPayload = raw

	res, err := s.pipeline.ProcessPush(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Categories ---

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	cats, err := s.store.ListCategories(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cats)
}

func (s *Server) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var c domain.Category
	if err := decodeJSON(r, &c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(c.Name) == "" {
		writeError(w, http.StatusBadRequest, "category name is required")
		return
	}
	if err := s.store.CreateCategory(r.Context(), &c); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleUpdateCategory(w http.ResponseWriter, r *http.Request) {
	var c domain.Category
	if err := decodeJSON(r, &c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	c.ID = chi.URLParam(r, "id")
	if strings.TrimSpace(c.Name) == "" {
		writeError(w, http.StatusBadRequest, "category name is required")
		return
	}
	if err := s.store.UpdateCategory(r.Context(), &c); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.DeleteCategory(r.Context(), id); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// --- Rules ---

func (s *Server) handleListRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListRules(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Server) handleCreateRule(w http.ResponseWriter, r *http.Request) {
	var rule domain.Rule
	if err := decodeJSON(r, &rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(rule.Name) == "" || strings.TrimSpace(rule.Pattern) == "" || strings.TrimSpace(rule.RuleType) == "" {
		writeError(w, http.StatusBadRequest, "name, rule_type, and pattern are required")
		return
	}
	if err := s.store.CreateRule(r.Context(), &rule); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

func (s *Server) handleUpdateRule(w http.ResponseWriter, r *http.Request) {
	var rule domain.Rule
	if err := decodeJSON(r, &rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rule.ID = chi.URLParam(r, "id")
	if err := s.store.UpdateRule(r.Context(), &rule); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.DeleteRule(r.Context(), id); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// --- Notification Channels / Targets ---

func (s *Server) handleListChannelTypes(w http.ResponseWriter, _ *http.Request) {
	if s.dispatcher != nil {
		writeJSON(w, http.StatusOK, s.dispatcher.RegisteredTargets())
		return
	}
	writeJSON(w, http.StatusOK, notify.DefaultTargetMetas())
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := s.store.ListChannels(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, channels)
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var ch domain.NotificationChannel
	if err := decodeJSON(r, &ch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(ch.Name) == "" || strings.TrimSpace(ch.Type) == "" {
		writeError(w, http.StatusBadRequest, "name and type are required")
		return
	}
	if s.dispatcher != nil {
		if err := s.dispatcher.ValidateChannel(ch); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := s.store.CreateChannel(r.Context(), &ch); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ch)
}

func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	var ch domain.NotificationChannel
	if err := decodeJSON(r, &ch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	ch.ID = chi.URLParam(r, "id")
	if s.dispatcher != nil {
		if err := s.dispatcher.ValidateChannel(ch); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := s.store.UpdateChannel(r.Context(), &ch); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.DeleteChannel(r.Context(), id); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ch, err := s.store.GetChannel(r.Context(), id)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	if err := s.dispatcher.SendTest(r.Context(), *ch); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"sent": true})
}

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
	writeJSON(w, http.StatusOK, all)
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
		if v.APIKey == "***" {
			var prev domain.LLMSettings
			if err := s.store.GetSetting(r.Context(), "llm", &prev); err == nil {
				v.APIKey = prev.APIKey
			}
		}
		if err := s.store.SaveSetting(r.Context(), "llm", v); err != nil {
			handleStoreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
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
		writeJSON(w, http.StatusOK, v)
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

// --- Email Ingestion & IMAP ---

func (s *Server) handleIngestEmail(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	raw := strings.TrimSpace(string(bodyBytes))
	if raw == "" {
		writeError(w, http.StatusBadRequest, "empty request body")
		return
	}

	var in ingest.EmailInput
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(contentType, "application/json") || strings.HasPrefix(raw, "{") {
		if err := json.Unmarshal(bodyBytes, &in); err != nil {
			in = ingest.EmailInput{Text: raw}
		}
	} else {
		in = ingest.EmailInput{Text: raw}
	}
	if in.From == "" {
		if qFrom := strings.TrimSpace(r.URL.Query().Get("from")); qFrom != "" {
			in.From = qFrom
		}
	}
	if in.Subject == "" {
		if qSubj := strings.TrimSpace(r.URL.Query().Get("subject")); qSubj != "" {
			in.Subject = qSubj
		}
	}
	in.RawPayload = raw

	res, err := s.pipeline.ProcessEmail(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSyncEmail(w http.ResponseWriter, r *http.Request) {
	if s.imapPoller == nil {
		writeError(w, http.StatusServiceUnavailable, "IMAP poller not initialized")
		return
	}
	var req struct {
		AccountID string `json:"account_id"`
	}
	_ = decodeJSON(r, &req)

	var (
		count int
		err   error
	)
	if strings.TrimSpace(req.AccountID) != "" {
		count, err = s.imapPoller.SyncAccount(r.Context(), req.AccountID)
	} else {
		count, err = s.imapPoller.SyncNow(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"processed": count})
}

func (s *Server) handleTestEmailIMAP(w http.ResponseWriter, r *http.Request) {
	if s.imapPoller == nil {
		writeError(w, http.StatusServiceUnavailable, "IMAP poller not initialized")
		return
	}
	rawBody, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var acc domain.IMAPAccount
	if len(bytesTrimSpace(rawBody)) > 0 {
		_ = json.Unmarshal(rawBody, &acc)
		if acc.Host == "" && acc.Username == "" {
			var legacy domain.EmailSettings
			if err := json.Unmarshal(rawBody, &legacy); err == nil {
				legacy.NormalizeAccounts()
				if len(legacy.Accounts) > 0 {
					acc = legacy.Accounts[0]
				}
			}
		}
	}

	var prev domain.EmailSettings
	if err := s.store.GetSetting(r.Context(), "email", &prev); err == nil {
		prev.NormalizeAccounts()
		if acc.Host == "" && acc.Username == "" && len(prev.Accounts) > 0 {
			acc = prev.Accounts[0]
		} else if acc.Password == "***" || acc.Password == "" {
			for _, pa := range prev.Accounts {
				if (acc.ID != "" && pa.ID == acc.ID) ||
					(acc.ID == "" && strings.EqualFold(pa.Username, acc.Username) && strings.EqualFold(pa.Host, acc.Host)) {
					acc.Password = pa.Password
					break
				}
			}
		}
	}

	if err := s.imapPoller.TestAccountConnection(r.Context(), acc); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

// --- CSV Profiles & Import/Reconciliation ---

func (s *Server) handleListCSVProfiles(w http.ResponseWriter, r *http.Request) {
	profiles, err := s.store.ListCSVProfiles(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, profiles)
}

func (s *Server) handleCreateCSVProfile(w http.ResponseWriter, r *http.Request) {
	var p domain.CSVProfile
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.DateColumn) == "" || strings.TrimSpace(p.AmountColumn) == "" {
		writeError(w, http.StatusBadRequest, "name, date_column, and amount_column are required")
		return
	}
	if err := s.store.CreateCSVProfile(r.Context(), &p); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateCSVProfile(w http.ResponseWriter, r *http.Request) {
	var p domain.CSVProfile
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	p.ID = chi.URLParam(r, "id")
	if err := s.store.UpdateCSVProfile(r.Context(), &p); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeleteCSVProfile(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.DeleteCSVProfile(r.Context(), id); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleCSVPreview(w http.ResponseWriter, r *http.Request) {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	var profileID string
	var rawCSV []byte
	var useAI bool

	if strings.Contains(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		profileID = strings.TrimSpace(r.FormValue("profile_id"))
		useAI = strings.EqualFold(strings.TrimSpace(r.FormValue("use_ai")), "true")
		file, _, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "csv file is required")
			return
		}
		defer file.Close()
		b, err := io.ReadAll(io.LimitReader(file, 10<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read file")
			return
		}
		rawCSV = b
	} else {
		var req struct {
			ProfileID string `json:"profile_id"`
			CSVText   string `json:"csv_text"`
			UseAI     bool   `json:"use_ai"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		profileID = strings.TrimSpace(req.ProfileID)
		rawCSV = []byte(req.CSVText)
		useAI = req.UseAI
	}

	if profileID == "" {
		profileID = "auto"
	}
	if len(rawCSV) == 0 {
		writeError(w, http.StatusBadRequest, "csv content is empty")
		return
	}

	res, err := csvimport.Preview(r.Context(), s.store, llm.NewProvider, rawCSV, profileID, useAI)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCSVCommit(w http.ResponseWriter, r *http.Request) {
	var req csvimport.CommitRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(req.Rows) == 0 {
		writeError(w, http.StatusBadRequest, "no rows to commit")
		return
	}
	res, err := csvimport.Commit(r.Context(), s.store, s.dispatcher, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleExportTransactionsCSV(w http.ResponseWriter, r *http.Request) {
	var general domain.GeneralSettings
	_ = s.store.GetSetting(r.Context(), "general", &general)
	loc := time.UTC
	if general.Timezone != "" {
		if l, err := time.LoadLocation(general.Timezone); err == nil {
			loc = l
		}
	}

	txs, err := s.store.ListTransactions(r.Context(), db.TransactionFilter{
		Month:      strings.TrimSpace(r.URL.Query().Get("month")),
		CategoryID: strings.TrimSpace(r.URL.Query().Get("category_id")),
		Source:     strings.TrimSpace(r.URL.Query().Get("source")),
		TxType:     strings.TrimSpace(r.URL.Query().Get("tx_type")),
		Tag:        strings.TrimSpace(r.URL.Query().Get("tag")),
		Query:      strings.TrimSpace(r.URL.Query().Get("q")),
		Limit:      100000,
		Location:   loc,
	})
	if err != nil {
		handleStoreErr(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="moneyeasy-transactions.csv"`)
	// Write UTF-8 BOM for Excel compatibility
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"ID", "Type", "Date", "Merchant", "Amount", "Currency", "Category", "PaymentMethod", "Source", "Reconciled", "Tags", "Note"})
	for _, t := range txs {
		recStr := "false"
		if t.IsReconciled {
			recStr = "true"
		}
		_ = cw.Write([]string{
			t.ID,
			domain.NormalizeTxType(t.TxType),
			t.OccurredAt.In(loc).Format("2006-01-02 15:04:05"),
			t.Merchant,
			fmt.Sprintf("%.2f", t.Amount),
			t.Currency,
			t.CategoryName,
			t.PaymentMethod,
			t.Source,
			recStr,
			strings.Join(t.Tags, "; "),
			t.Note,
		})
	}
	cw.Flush()
}

// --- Natural Language Quick Parse ---

func (s *Server) handleParseQuickText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	res, err := s.pipeline.ParseNaturalText(r.Context(), req.Text)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Reports Preview & Send ---

type reportReq struct {
	Period     string   `json:"period"` // daily, weekly, monthly
	UseAI      bool     `json:"use_ai"`
	ChannelIDs []string `json:"channel_ids"`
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
	data, err := report.Generate(r.Context(), s.store, llm.NewProvider, req.Period, req.UseAI, time.Now())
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
	data, err := rs.SendNow(r.Context(), req.Period, req.ChannelIDs, req.UseAI)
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
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	cfg := req.LLMSettings
	if cfg.APIKey == "***" || cfg.APIKey == "" {
		var prev domain.LLMSettings
		if err := s.store.GetSetting(r.Context(), "llm", &prev); err == nil && prev.APIKey != "" {
			cfg.APIKey = prev.APIKey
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
		sample = "You spent 12.50 at Starbucks using Credit Card."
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
	if err := s.store.SaveSetting(ctx, "general", domain.GeneralSettings{
		DefaultCurrency: preset.DefaultCurrency,
		Timezone:        preset.Timezone,
		PaymentMethods:  preset.PaymentMethods,
	}); err != nil {
		handleStoreErr(w, err)
		return
	}

	settings, err := s.store.GetAllSettings(ctx)
	if err != nil {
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
	writeJSON(w, http.StatusOK, updated)
}

// --- LLM Providers Registry ---

func (s *Server) handleListLLMProviders(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, llm.RegisteredProviders())
}

// --- Report Template Default ---

func (s *Server) handleGetReportTemplateDefault(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"template": report.DefaultReportTemplate,
	})
}

// --- CSV Auto-Detect Schema ---

func (s *Server) handleCSVDetect(w http.ResponseWriter, r *http.Request) {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	var rawCSV []byte
	if strings.Contains(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "csv file is required")
			return
		}
		defer file.Close()
		b, err := io.ReadAll(io.LimitReader(file, 2<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read file")
			return
		}
		rawCSV = b
	} else {
		var req struct {
			CSVText string `json:"csv_text"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		rawCSV = []byte(req.CSVText)
	}
	if len(rawCSV) == 0 {
		writeError(w, http.StatusBadRequest, "csv content is empty")
		return
	}

	settings, _ := s.store.GetAllSettings(r.Context())
	res, err := csvimport.DetectProfile(r.Context(), llm.NewProvider, settings.LLM, settings.General.DefaultCurrency, rawCSV)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Recurring Rules ---

func (s *Server) handleListRecurring(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListRecurringRules(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Server) handleCreateRecurring(w http.ResponseWriter, r *http.Request) {
	var rule domain.RecurringRule
	if err := decodeJSON(r, &rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(rule.Name) == "" || rule.Amount <= 0 {
		writeError(w, http.StatusBadRequest, "name and positive amount are required")
		return
	}
	if rule.Currency == "" {
		var general domain.GeneralSettings
		_ = s.store.GetSetting(r.Context(), "general", &general)
		rule.Currency = general.DefaultCurrency
	}
	if err := s.store.CreateRecurringRule(r.Context(), &rule); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

func (s *Server) handleUpdateRecurring(w http.ResponseWriter, r *http.Request) {
	var rule domain.RecurringRule
	if err := decodeJSON(r, &rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rule.ID = chi.URLParam(r, "id")
	if err := s.store.UpdateRecurringRule(r.Context(), &rule); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleDeleteRecurring(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.DeleteRecurringRule(r.Context(), id); err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleRunRecurringNow(w http.ResponseWriter, r *http.Request) {
	sched := ingest.NewRecurringScheduler(s.store, s.dispatcher)
	n, err := sched.ProcessDue(r.Context(), time.Now())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"created_count": n})
}
