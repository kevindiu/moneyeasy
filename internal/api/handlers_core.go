package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/ingest"
	"github.com/kevindiu/moneyeasy/internal/notify"
	"github.com/kevindiu/moneyeasy/internal/report"
	"github.com/kevindiu/moneyeasy/internal/version"
)

const (
	sessionCookieName   = "moneyeasy_session"
	sessionCookieMaxAge = 30 * 24 * 3600
	maxAuthAttemptsPerMin = 15
)

type Server struct {
	store              *db.Store
	pipeline           *ingest.Pipeline
	dispatcher         *notify.Dispatcher
	imapPoller         *ingest.IMAPPoller
	reportScheduler    *report.Scheduler
	recurringScheduler *ingest.RecurringScheduler
	appPassword        string
	authMu             sync.Mutex
	authAttempts       map[string][]time.Time
}

func NewServer(store *db.Store, pipeline *ingest.Pipeline, dispatcher *notify.Dispatcher, appPassword string) *Server {
	return &Server{
		store:        store,
		pipeline:     pipeline,
		dispatcher:   dispatcher,
		appPassword:  strings.TrimSpace(appPassword),
		authAttempts: make(map[string][]time.Time),
	}
}

func clientIP(r *http.Request) string {
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		return host
	}
	return ip
}

func (s *Server) pruneIPAttemptsLocked(ip string, cutoff time.Time) []time.Time {
	prev := s.authAttempts[ip]
	if len(prev) == 0 {
		delete(s.authAttempts, ip)
		return nil
	}
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(s.authAttempts, ip)
		return nil
	}
	s.authAttempts[ip] = kept
	return kept
}

func (s *Server) isAuthRateLimited(r *http.Request) bool {
	ip := clientIP(r)
	cutoff := time.Now().Add(-1 * time.Minute)
	s.authMu.Lock()
	defer s.authMu.Unlock()
	kept := s.pruneIPAttemptsLocked(ip, cutoff)
	return len(kept) >= maxAuthAttemptsPerMin
}

func (s *Server) recordFailedAuthAttempt(r *http.Request) {
	ip := clientIP(r)
	now := time.Now()
	cutoff := now.Add(-1 * time.Minute)
	s.authMu.Lock()
	defer s.authMu.Unlock()
	kept := s.pruneIPAttemptsLocked(ip, cutoff)
	s.authAttempts[ip] = append(kept, now)
	if len(s.authAttempts) > 256 {
		for k := range s.authAttempts {
			if k != ip {
				s.pruneIPAttemptsLocked(k, cutoff)
			}
		}
	}
}

func (s *Server) signSessionToken(expUnix int64) string {
	payload := strconv.FormatInt(expUnix, 10)
	mac := hmac.New(sha256.New, []byte(s.appPassword))
	mac.Write([]byte(payload))
	return fmt.Sprintf("%s.%s", payload, hex.EncodeToString(mac.Sum(nil)))
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request) {
	exp := time.Now().Add(time.Duration(sessionCookieMaxAge) * time.Second).Unix()
	secure := r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.signSessionToken(exp),
		Path:     "/",
		MaxAge:   sessionCookieMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secure,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	secure := r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secure,
	})
}

func (s *Server) validSessionCookie(r *http.Request) bool {
	if s.appPassword == "" {
		return false
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > expUnix {
		return false
	}
	expected := s.signSessionToken(expUnix)
	return hmac.Equal([]byte(c.Value), []byte(expected))
}

func hasSuppliedAuthCredentials(r *http.Request) bool {
	if c, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return true
	}
	if strings.TrimSpace(r.Header.Get("X-App-Password")) != "" {
		return true
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	return strings.HasPrefix(strings.ToLower(auth), "bearer ") && strings.TrimSpace(auth[7:]) != ""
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
	if !required {
		writeJSON(w, http.StatusOK, map[string]bool{
			"password_required": false,
			"authenticated":     true,
		})
		return
	}
	if s.validSessionCookie(r) {
		writeJSON(w, http.StatusOK, map[string]bool{
			"password_required": true,
			"authenticated":     true,
		})
		return
	}
	if !hasSuppliedAuthCredentials(r) {
		writeJSON(w, http.StatusOK, map[string]bool{
			"password_required": true,
			"authenticated":     false,
		})
		return
	}
	if s.isAuthRateLimited(r) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, please wait a minute")
		return
	}
	if s.checkHeaderAppPassword(r) {
		writeJSON(w, http.StatusOK, map[string]bool{
			"password_required": true,
			"authenticated":     true,
		})
		return
	}
	s.recordFailedAuthAttempt(r)
	writeJSON(w, http.StatusOK, map[string]bool{
		"password_required": true,
		"authenticated":     false,
	})
}

func (s *Server) handleAuthVerify(w http.ResponseWriter, r *http.Request) {
	if s.appPassword == "" {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if s.isAuthRateLimited(r) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, please wait a minute")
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
		s.recordFailedAuthAttempt(r)
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}
	s.setSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	s.clearSessionCookie(w, r)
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
