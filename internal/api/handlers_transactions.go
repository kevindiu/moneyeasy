package api

import (
	"github.com/go-chi/chi/v5"
	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"net/http"
	"strings"
	"time"
)

// --- Transactions ---

type transactionReq struct {
	TxType        string   `json:"tx_type"`
	Amount        float64  `json:"amount"`
	Currency      string   `json:"currency"`
	Merchant      string   `json:"merchant"`
	Branch        string   `json:"branch"`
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
		Branch:        strings.TrimSpace(req.Branch),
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
	existing.Branch = strings.TrimSpace(req.Branch)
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

func (s *Server) handleBulkTransactions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs        []string `json:"ids"`
		Action     string   `json:"action"` // delete, set_category, add_tag
		CategoryID string   `json:"category_id"`
		Tag        string   `json:"tag"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "ids is required")
		return
	}
	affected := 0
	ctx := r.Context()
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "delete":
		for _, id := range req.IDs {
			if err := s.store.DeleteTransaction(ctx, strings.TrimSpace(id)); err == nil {
				affected++
			}
		}
	case "set_category":
		catID := strings.TrimSpace(req.CategoryID)
		if catID == "" {
			writeError(w, http.StatusBadRequest, "category_id is required")
			return
		}
		for _, id := range req.IDs {
			tx, err := s.store.GetTransaction(ctx, strings.TrimSpace(id))
			if err != nil {
				continue
			}
			tx.CategoryID = catID
			if err := s.store.UpdateTransaction(ctx, tx); err == nil {
				affected++
			}
		}
	case "add_tag":
		tag := strings.TrimSpace(req.Tag)
		if tag == "" {
			writeError(w, http.StatusBadRequest, "tag is required")
			return
		}
		for _, id := range req.IDs {
			tx, err := s.store.GetTransaction(ctx, strings.TrimSpace(id))
			if err != nil {
				continue
			}
			tx.Tags = domain.NormalizeTags(append(tx.Tags, tag))
			if err := s.store.UpdateTransaction(ctx, tx); err == nil {
				affected++
			}
		}
	default:
		writeError(w, http.StatusBadRequest, "unsupported bulk action")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"affected": affected})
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
