package api

import (
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"io"
	"net/http"
	"strings"
)

// --- Raw Events & Ingestion ---

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.store.ListRawEvents(r.Context(), db.EventFilter{
		Status: strings.TrimSpace(r.URL.Query().Get("status")),
		Source: strings.TrimSpace(r.URL.Query().Get("source")),
		Query:  strings.TrimSpace(r.URL.Query().Get("q")),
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

func (s *Server) handleRetryEvent(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	res, err := s.pipeline.RetryEvent(r.Context(), id)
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

func (s *Server) handleRetryPendingEvents(w http.ResponseWriter, r *http.Request) {
	res, err := s.pipeline.RetryPendingEvents(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDismissEvent(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ev, err := s.pipeline.DismissEvent(r.Context(), id)
	if err != nil {
		if ingest.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "event not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (s *Server) handleClearEvents(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Statuses []string `json:"statuses"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	allowed := map[string]domain.RawEventStatus{
		string(domain.EventStatusRecorded):    domain.EventStatusRecorded,
		string(domain.EventStatusReconciled):  domain.EventStatusReconciled,
		string(domain.EventStatusSkipped):     domain.EventStatusSkipped,
		string(domain.EventStatusDuplicate):   domain.EventStatusDuplicate,
		string(domain.EventStatusNeedsReview): domain.EventStatusNeedsReview,
	}
	valid := make([]domain.RawEventStatus, 0, len(req.Statuses))
	for _, s := range req.Statuses {
		if st, ok := allowed[strings.TrimSpace(strings.ToLower(s))]; ok {
			valid = append(valid, st)
		}
	}
	if len(valid) == 0 {
		writeError(w, http.StatusBadRequest, "at least one valid status is required")
		return
	}
	deleted, err := s.store.DeleteRawEventsByStatuses(r.Context(), valid)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted_count": deleted})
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
		SinceDays int    `json:"since_days"`
	}
	_ = decodeJSON(r, &req)

	var (
		count int
		err   error
	)
	if strings.TrimSpace(req.AccountID) != "" {
		if req.SinceDays > 0 {
			count, err = s.imapPoller.SyncAccountWithDays(r.Context(), req.AccountID, req.SinceDays)
		} else {
			count, err = s.imapPoller.SyncAccount(r.Context(), req.AccountID)
		}
	} else {
		if req.SinceDays > 0 {
			count, err = s.imapPoller.SyncNowWithDays(r.Context(), req.SinceDays)
		} else {
			count, err = s.imapPoller.SyncNow(r.Context())
		}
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

	folders, err := s.imapPoller.TestAccountConnectionWithFolders(r.Context(), acc)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "folders": folders})
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}
