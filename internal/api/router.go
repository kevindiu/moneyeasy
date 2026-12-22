package api

import (
	"crypto/subtle"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/kevindiu/moneyeasy/internal/domain"
)

func redactedRequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		uri := r.URL.Path
		if q := r.URL.Query(); len(q) > 0 {
			if q.Has("api_key") {
				q.Set("api_key", "[REDACTED]")
			}
			uri += "?" + q.Encode()
		}
		log.Printf("%s %s %d %s", r.Method, uri, ww.Status(), time.Since(start).Round(time.Millisecond))
	})
}

func parseAllowedOrigins() []string {
	raw := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if o := strings.TrimSpace(part); o != "" {
			out = append(out, o)
		}
	}
	return out
}

func (s *Server) Router(staticDir string) http.Handler {
	r := chi.NewRouter()
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY")), "true") {
		r.Use(middleware.RealIP)
	}
	r.Use(redactedRequestLogger)
	r.Use(middleware.Recoverer)
	if origins := parseAllowedOrigins(); len(origins) > 0 {
		r.Use(cors.Handler(cors.Options{
			AllowedOrigins:   origins,
			AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-API-Key", "X-App-Password"},
			AllowCredentials: false,
			MaxAge:           300,
		}))
	}

	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/health", s.handleHealth)
		api.Get("/auth/status", s.handleAuthStatus)
		api.Post("/auth/verify", s.handleAuthVerify)
		api.Post("/auth/logout", s.handleAuthLogout)

		// Ingest endpoints authenticated by API key (for iOS Shortcuts / Email webhooks)
		api.With(s.requireIngestAPIKey).Post("/ingest/push", s.handleIngestPush)
		api.With(s.requireIngestAPIKey).Post("/ingest/email", s.handleIngestEmail)

		// UI / Admin APIs (optionally protected by APP_PASSWORD)
		api.Group(func(ui chi.Router) {
			ui.Use(s.requireAppPassword)

			ui.Get("/dashboard", s.handleDashboard)

			ui.Get("/transactions", s.handleListTransactions)
			ui.Get("/transactions/summary", s.handleSummarizeTransactions)
			ui.Get("/transactions/export", s.handleExportTransactionsCSV)
			ui.Post("/transactions", s.handleCreateTransaction)
			ui.Post("/transactions/bulk", s.handleBulkTransactions)
			ui.Put("/transactions/{id}", s.handleUpdateTransaction)
			ui.Delete("/transactions/{id}", s.handleDeleteTransaction)
			ui.Post("/parse/text", s.handleParseQuickText)

			ui.Post("/reports/preview", s.handlePreviewReport)
			ui.Post("/reports/send", s.handleSendReport)

			ui.Post("/ingest/email/sync", s.handleSyncEmail)
			ui.Post("/ingest/email/test", s.handleTestEmailIMAP)

			ui.Get("/csv/profiles", s.handleListCSVProfiles)
			ui.Post("/csv/profiles", s.handleCreateCSVProfile)
			ui.Put("/csv/profiles/{id}", s.handleUpdateCSVProfile)
			ui.Delete("/csv/profiles/{id}", s.handleDeleteCSVProfile)
			ui.Post("/csv/preview", s.handleCSVPreview)
			ui.Post("/csv/commit", s.handleCSVCommit)

			ui.Get("/events", s.handleListEvents)
			ui.Post("/events/retry-pending", s.handleRetryPendingEvents)
			ui.Post("/events/clear", s.handleClearEvents)
			ui.Get("/events/{id}", s.handleGetEvent)
			ui.Post("/events/{id}/record", s.handleForceRecordEvent)
			ui.Post("/events/{id}/retry", s.handleRetryEvent)
			ui.Post("/events/{id}/dismiss", s.handleDismissEvent)
			ui.Delete("/events/{id}", s.handleDeleteEvent)

			ui.Get("/categories", s.handleListCategories)
			ui.Post("/categories", s.handleCreateCategory)
			ui.Put("/categories/{id}", s.handleUpdateCategory)
			ui.Delete("/categories/{id}", s.handleDeleteCategory)

			ui.Get("/rules", s.handleListRules)
			ui.Post("/rules", s.handleCreateRule)
			ui.Put("/rules/{id}", s.handleUpdateRule)
			ui.Delete("/rules/{id}", s.handleDeleteRule)
			ui.Post("/rules/test", s.handleTestRules)

			ui.Get("/channels/types", s.handleListChannelTypes)
			ui.Get("/channels", s.handleListChannels)
			ui.Post("/channels", s.handleCreateChannel)
			ui.Put("/channels/{id}", s.handleUpdateChannel)
			ui.Delete("/channels/{id}", s.handleDeleteChannel)
			ui.Post("/channels/{id}/test", s.handleTestChannel)

			ui.Get("/settings", s.handleGetSettings)
			ui.Get("/settings/llm/providers", s.handleListLLMProviders)
			ui.Post("/settings/llm/models", s.handleListLLMModels)
			ui.Get("/settings/llm/defaults", s.handleGetLLMDefaults)
			ui.Post("/settings/llm/test", s.handleTestLLM)
			ui.Put("/settings/{key}", s.handleUpdateSetting)
			ui.Post("/settings/security/rotate-key", s.handleRotateAPIKey)

			ui.Get("/reports/template/default", s.handleGetReportTemplateDefault)
			ui.Post("/csv/detect", s.handleCSVDetect)

			ui.Get("/recurring", s.handleListRecurring)
			ui.Post("/recurring", s.handleCreateRecurring)
			ui.Put("/recurring/{id}", s.handleUpdateRecurring)
			ui.Delete("/recurring/{id}", s.handleDeleteRecurring)
			ui.Post("/recurring/run", s.handleRunRecurringNow)

			ui.Get("/presets/regions", s.handleListRegionPresets)
			ui.Post("/presets/regions/apply", s.handleApplyRegionPreset)

			ui.Get("/config/export", s.handleExportConfig)
			ui.Post("/config/import", s.handleImportConfig)
			ui.Get("/backup/database", s.handleBackupDatabase)
		})

		api.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "api route not found")
		})
	})

	if staticDir != "" {
		if info, err := os.Stat(staticDir); err == nil && info.IsDir() {
			r.Get("/*", spaHandler(staticDir))
		}
	}

	return r
}

func (s *Server) requireIngestAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sec domain.SecuritySettings
		if err := s.store.GetSetting(r.Context(), "security", &sec); err != nil || sec.APIKey == "" {
			writeError(w, http.StatusInternalServerError, "api key not configured")
			return
		}
		provided := strings.TrimSpace(r.Header.Get("X-API-Key"))
		if provided == "" {
			auth := strings.TrimSpace(r.Header.Get("Authorization"))
			if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
				provided = strings.TrimSpace(auth[7:])
			}
		}
		if provided == "" {
			provided = strings.TrimSpace(r.URL.Query().Get("api_key"))
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(sec.APIKey)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid api key")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAppPassword(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.appPassword == "" || s.validSessionCookie(r) {
			next.ServeHTTP(w, r)
			return
		}
		if s.isAuthRateLimited(r) {
			writeError(w, http.StatusTooManyRequests, "too many attempts, please wait a minute")
			return
		}
		if s.checkHeaderAppPassword(r) {
			next.ServeHTTP(w, r)
			return
		}
		s.recordFailedAuthAttempt(r)
		writeError(w, http.StatusUnauthorized, "unauthorized")
	})
}

func (s *Server) checkHeaderAppPassword(r *http.Request) bool {
	if s.appPassword == "" {
		return true
	}
	provided := strings.TrimSpace(r.Header.Get("X-App-Password"))
	if provided == "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			provided = strings.TrimSpace(auth[7:])
		}
	}
	if provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.appPassword)) == 1
}

func (s *Server) checkAppPassword(r *http.Request) bool {
	return s.appPassword == "" || s.validSessionCookie(r) || s.checkHeaderAppPassword(r)
}

func spaHandler(staticDir string) http.HandlerFunc {
	fileServer := http.FileServer(http.Dir(staticDir))
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "api route not found")
			return
		}
		cleanPath := filepath.Clean(r.URL.Path)
		target := filepath.Join(staticDir, cleanPath)
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			base := filepath.Base(cleanPath)
			if base == "index.html" || base == "sw.js" || base == "registerSW.js" || base == "manifest.webmanifest" {
				w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		http.ServeFile(w, r, filepath.Join(staticDir, "index.html"))
	}
}
