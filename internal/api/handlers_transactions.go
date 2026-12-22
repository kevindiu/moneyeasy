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

func parseTransactionFilter(r *http.Request, loc *time.Location) db.TransactionFilter {
	q := r.URL.Query()
	return db.TransactionFilter{
		Month:         strings.TrimSpace(q.Get("month")),
		FromDate:      strings.TrimSpace(q.Get("from_date")),
		ToDate:        strings.TrimSpace(q.Get("to_date")),
		CategoryID:    strings.TrimSpace(q.Get("category_id")),
		PaymentMethod: strings.TrimSpace(q.Get("payment_method")),
		Reconciled:    strings.TrimSpace(q.Get("reconciled")),
		Source:        strings.TrimSpace(q.Get("source")),
		TxType:        strings.TrimSpace(q.Get("tx_type")),
		Tag:           strings.TrimSpace(q.Get("tag")),
		Query:         strings.TrimSpace(q.Get("q")),
		Sort:          strings.TrimSpace(q.Get("sort")),
		Location:      loc,
	}
}

func (s *Server) userLocation(r *http.Request) *time.Location {
	var general domain.GeneralSettings
	_ = s.store.GetSetting(r.Context(), "general", &general)
	if general.Timezone != "" {
		if l, err := time.LoadLocation(general.Timezone); err == nil {
			return l
		}
	}
	return time.UTC
}

func (s *Server) handleListTransactions(w http.ResponseWriter, r *http.Request) {
	loc := s.userLocation(r)
	limit := parseIntQuery(r, "limit", 200)
	if limit > 500 {
		limit = 500
	}
	f := parseTransactionFilter(r, loc)
	f.Limit = limit
	f.Offset = parseIntQuery(r, "offset", 0)
	txs, err := s.store.ListTransactions(r.Context(), f)
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, txs)
}

func (s *Server) handleSummarizeTransactions(w http.ResponseWriter, r *http.Request) {
	loc := s.userLocation(r)
	sum, err := s.store.SummarizeTransactions(r.Context(), parseTransactionFilter(r, loc))
	if err != nil {
		handleStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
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
	if s.pipeline != nil {
		s.pipeline.CheckBudgetAlert(r.Context(), tx)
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
	var err error
	ctx := r.Context()
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "delete":
		affected, err = s.store.BulkDeleteTransactions(ctx, req.IDs)
	case "set_category":
		catID := strings.TrimSpace(req.CategoryID)
		if catID == "" {
			writeError(w, http.StatusBadRequest, "category_id is required")
			return
		}
		affected, err = s.store.BulkSetTransactionCategory(ctx, req.IDs, catID)
	case "add_tag":
		tag := strings.TrimSpace(req.Tag)
		if tag == "" {
			writeError(w, http.StatusBadRequest, "tag is required")
			return
		}
		affected, err = s.store.BulkAddTransactionTag(ctx, req.IDs, tag)
	default:
		writeError(w, http.StatusBadRequest, "unsupported bulk action")
		return
	}
	if err != nil {
		handleStoreErr(w, err)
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
