package api

import (
	"crypto/subtle"
	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"github.com/kevindiu/moneyeasy/internal/notify"
	"github.com/kevindiu/moneyeasy/internal/report"
	"github.com/kevindiu/moneyeasy/internal/version"
	"net/http"
	"strings"
	"time"
)

type Server struct {
	store              *db.Store
	pipeline           *ingest.Pipeline
	dispatcher         *notify.Dispatcher
	imapPoller         *ingest.IMAPPoller
	reportScheduler    *report.Scheduler
	recurringScheduler *ingest.RecurringScheduler
	appPassword        string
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

func (s *Server) SetRecurringScheduler(rs *ingest.RecurringScheduler) {
	s.recurringScheduler = rs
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
