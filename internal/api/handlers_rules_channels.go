package api

import (
	"github.com/go-chi/chi/v5"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/notify"
	"net/http"
	"strings"
)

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

func maskSecret(s string) string {
	if strings.TrimSpace(s) != "" {
		return "***"
	}
	return ""
}

func maskChannel(ch domain.NotificationChannel) domain.NotificationChannel {
	ch.Config.BotToken = maskSecret(ch.Config.BotToken)
	ch.Config.SMTPPassword = maskSecret(ch.Config.SMTPPassword)
	ch.Config.Secret = maskSecret(ch.Config.Secret)
	if len(ch.Config.Params) > 0 {
		cloned := make(map[string]string, len(ch.Config.Params))
		for k, v := range ch.Config.Params {
			cloned[k] = v
		}
		if strings.TrimSpace(cloned["custom_headers"]) != "" {
			cloned["custom_headers"] = "***"
		}
		ch.Config.Params = cloned
	}
	return ch
}

func maskLLMSettings(v domain.LLMSettings) domain.LLMSettings {
	v.APIKey = maskSecret(v.APIKey)
	v.FallbackAPIKey = maskSecret(v.FallbackAPIKey)
	return v
}

func maskEmailSettings(v domain.EmailSettings) domain.EmailSettings {
	v.IMAPPassword = maskSecret(v.IMAPPassword)
	if len(v.Accounts) > 0 {
		accounts := make([]domain.IMAPAccount, len(v.Accounts))
		copy(accounts, v.Accounts)
		for i := range accounts {
			accounts[i].Password = maskSecret(accounts[i].Password)
		}
		v.Accounts = accounts
	}
	return v
}

func maskAllSettings(all domain.AllSettings) domain.AllSettings {
	all.LLM = maskLLMSettings(all.LLM)
	all.Email = maskEmailSettings(all.Email)
	return all
}

func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		return s
	}
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := s.store.ListChannels(r.Context())
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	masked := make([]domain.NotificationChannel, len(channels))
	for i, ch := range channels {
		masked[i] = maskChannel(ch)
	}
	writeJSON(w, http.StatusOK, masked)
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
	writeJSON(w, http.StatusCreated, maskChannel(ch))
}

func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	var ch domain.NotificationChannel
	if err := decodeJSON(r, &ch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	ch.ID = chi.URLParam(r, "id")
	if existing, err := s.store.GetChannel(r.Context(), ch.ID); err == nil && existing != nil {
		if ch.Config.BotToken == "***" {
			ch.Config.BotToken = existing.Config.BotToken
		}
		if ch.Config.SMTPPassword == "***" {
			ch.Config.SMTPPassword = existing.Config.SMTPPassword
		}
		if ch.Config.Secret == "***" {
			ch.Config.Secret = existing.Config.Secret
		}
		if ch.Config.Params != nil && ch.Config.Params["custom_headers"] == "***" {
			params := make(map[string]string, len(ch.Config.Params))
			for k, v := range ch.Config.Params {
				params[k] = v
			}
			if existing.Config.Params != nil {
				params["custom_headers"] = existing.Config.Params["custom_headers"]
			} else {
				delete(params, "custom_headers")
			}
			ch.Config.Params = params
		}
	}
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
	writeJSON(w, http.StatusOK, maskChannel(ch))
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
