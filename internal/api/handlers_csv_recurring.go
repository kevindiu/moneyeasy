package api

import (
	"encoding/csv"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"github.com/kevindiu/moneyeasy/internal/ingest/csvimport"
	"github.com/kevindiu/moneyeasy/internal/llm"
	"io"
	"net/http"
	"strings"
	"time"
)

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
	_ = cw.Write([]string{"ID", "Type", "Date", "Merchant", "Branch", "Amount", "Currency", "Category", "PaymentMethod", "Source", "Reconciled", "Tags", "Note"})
	for _, t := range txs {
		recStr := "false"
		if t.IsReconciled {
			recStr = "true"
		}
		_ = cw.Write([]string{
			t.ID,
			domain.NormalizeTxType(t.TxType),
			t.OccurredAt.In(loc).Format("2006-01-02 15:04:05"),
			sanitizeCSVCell(t.Merchant),
			sanitizeCSVCell(t.Branch),
			fmt.Sprintf("%.2f", t.Amount),
			t.Currency,
			sanitizeCSVCell(t.CategoryName),
			sanitizeCSVCell(t.PaymentMethod),
			t.Source,
			recStr,
			sanitizeCSVCell(strings.Join(t.Tags, "; ")),
			sanitizeCSVCell(t.Note),
		})
	}
	cw.Flush()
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
	if rule.LastRunDate == "" {
		if existingRules, err := s.store.ListRecurringRules(r.Context()); err == nil {
			for _, ex := range existingRules {
				if ex.ID == rule.ID {
					rule.LastRunDate = ex.LastRunDate
					break
				}
			}
		}
	}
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
	sched := s.recurringScheduler
	if sched == nil {
		sched = ingest.NewRecurringScheduler(s.store, s.dispatcher)
	}
	n, err := sched.ProcessDue(r.Context(), time.Now())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"created_count": n})
}
