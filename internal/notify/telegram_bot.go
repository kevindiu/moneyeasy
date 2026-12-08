package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
)

// BotActions decouples the Telegram Bot from ingest & report packages to avoid import cycles.
type BotActions interface {
	RecordFromText(ctx context.Context, text string) (*domain.Transaction, error)
	RescueEvent(ctx context.Context, eventID string) (*domain.Transaction, error)
	GenerateReport(ctx context.Context, period string) (title, message string, err error)
}

// TelegramBotService polls Telegram Bot updates for channels with InteractiveBot enabled.
type TelegramBotService struct {
	store   *db.Store
	actions BotActions
	client  *http.Client
	baseURL string

	mu      sync.Mutex
	runners map[string]context.CancelFunc // botToken -> cancel
	offsets map[string]int64              // botToken -> next update_id
}

func NewTelegramBotService(store *db.Store, actions BotActions) *TelegramBotService {
	return &TelegramBotService{
		store:   store,
		actions: actions,
		client:  &http.Client{Timeout: 30 * time.Second},
		baseURL: "https://api.telegram.org",
		runners: make(map[string]context.CancelFunc),
		offsets: make(map[string]int64),
	}
}

func (b *TelegramBotService) SetBaseURL(url string) {
	b.baseURL = strings.TrimRight(url, "/")
}

func (b *TelegramBotService) SetHTTPClient(c *http.Client) {
	if c != nil {
		b.client = c
	}
}

// Start watches configured interactive Telegram channels and manages long-polling loops dynamically.
func (b *TelegramBotService) Start(ctx context.Context) {
	b.syncRunners(ctx)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			b.stopAll()
			return
		case <-ticker.C:
			b.syncRunners(ctx)
		}
	}
}

func (b *TelegramBotService) syncRunners(ctx context.Context) {
	channels, err := b.store.ListChannels(ctx)
	if err != nil {
		return
	}
	activeTokens := make(map[string]bool)
	for _, ch := range channels {
		if ch.Enabled && strings.EqualFold(ch.Type, "telegram") && ch.Config.InteractiveBot && ch.Config.BotToken != "" {
			activeTokens[ch.Config.BotToken] = true
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	for tok, cancel := range b.runners {
		if !activeTokens[tok] {
			cancel()
			delete(b.runners, tok)
		}
	}
	for tok := range activeTokens {
		if _, exists := b.runners[tok]; !exists {
			runCtx, cancel := context.WithCancel(ctx)
			b.runners[tok] = cancel
			go b.pollToken(runCtx, tok)
		}
	}
}

func (b *TelegramBotService) stopAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for tok, cancel := range b.runners {
		cancel()
		delete(b.runners, tok)
	}
}

type tgUpdate struct {
	UpdateID      int64             `json:"update_id"`
	Message       *tgMessage        `json:"message,omitempty"`
	CallbackQuery *tgCallbackQuery  `json:"callback_query,omitempty"`
}

type tgMessage struct {
	MessageID int64  `json:"message_id"`
	Chat      tgChat `json:"chat"`
	Text      string `json:"text"`
}

type tgChat struct {
	ID int64 `json:"id"`
}

type tgCallbackQuery struct {
	ID      string     `json:"id"`
	Message *tgMessage `json:"message,omitempty"`
	Data    string     `json:"data"`
}

func (b *TelegramBotService) pollToken(ctx context.Context, token string) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := b.pollOnce(ctx, token); err != nil && ctx.Err() == nil {
			log.Printf("telegram bot poll error: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}
}

func (b *TelegramBotService) pollOnce(ctx context.Context, token string) error {
	b.mu.Lock()
	offset := b.offsets[token]
	b.mu.Unlock()

	endpoint := fmt.Sprintf("%s/bot%s/getUpdates?timeout=20&offset=%d", b.baseURL, token, offset)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("telegram poll: %s", strings.ReplaceAll(err.Error(), token, "[REDACTED]"))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("telegram getUpdates status %d: %s", resp.StatusCode, strings.ReplaceAll(string(body), token, "[REDACTED]"))
	}
	var parsed struct {
		OK     bool       `json:"ok"`
		Result []tgUpdate `json:"result"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return err
	}
	if !parsed.OK {
		return fmt.Errorf("telegram getUpdates returned ok=false: %s", string(body))
	}

	var maxID int64
	for _, upd := range parsed.Result {
		if upd.UpdateID >= maxID {
			maxID = upd.UpdateID + 1
		}
		b.HandleUpdate(ctx, token, upd)
	}
	if maxID > 0 {
		b.mu.Lock()
		b.offsets[token] = maxID
		b.mu.Unlock()
	}
	return nil
}

// HandleUpdate processes a single Telegram update (exported for testing).
func (b *TelegramBotService) HandleUpdate(ctx context.Context, token string, upd tgUpdate) {
	if upd.CallbackQuery != nil {
		b.handleCallback(ctx, token, upd.CallbackQuery)
		return
	}
	if upd.Message != nil && strings.TrimSpace(upd.Message.Text) != "" {
		b.handleMessage(ctx, token, upd.Message)
	}
}

func (b *TelegramBotService) isAllowedChat(ctx context.Context, token string, chatID int64) bool {
	channels, err := b.store.ListChannels(ctx)
	if err != nil {
		return false
	}
	chatStr := strconv.FormatInt(chatID, 10)
	for _, ch := range channels {
		if ch.Enabled && strings.EqualFold(ch.Type, "telegram") && ch.Config.BotToken == token && ch.Config.InteractiveBot {
			if strings.TrimSpace(ch.Config.ChatID) == chatStr {
				return true
			}
		}
	}
	return false
}

func (b *TelegramBotService) handleMessage(ctx context.Context, token string, msg *tgMessage) {
	if !b.isAllowedChat(ctx, token, msg.Chat.ID) {
		return
	}
	chatStr := strconv.FormatInt(msg.Chat.ID, 10)
	text := strings.TrimSpace(msg.Text)

	switch {
	case text == "/start" || text == "/help":
		b.sendHTMLMessage(ctx, token, chatStr,
			"<b>👋 MoneyEasy 記帳助手已連線</b>\n\n"+
				"直接傳消費訊息即可記數：\n"+
				"• <code>午餐 85 Credit Card</code>\n"+
				"• <code>超市 120 現金</code>\n"+
				"• <code>退款 200</code>\n\n"+
				"<b>指令</b>\n"+
				"/today — 今日消費\n"+
				"/week — 本週消費\n"+
				"/month — 本月消費", nil)
	case text == "/today":
		b.replyReport(ctx, token, chatStr, "daily")
	case text == "/week":
		b.replyReport(ctx, token, chatStr, "weekly")
	case text == "/month":
		b.replyReport(ctx, token, chatStr, "monthly")
	default:
		if b.actions == nil {
			return
		}
		tx, err := b.actions.RecordFromText(ctx, text)
		if err != nil {
			b.sendMessage(ctx, token, chatStr, "❌ "+err.Error(), nil)
			return
		}
		reply := formatTGBotTxHTML("💸 已記帳", tx, "")
		kb := buildInlineKeyboard(NotificationEvent{Type: EventExpenseRecorded, Transaction: tx})
		b.sendHTMLMessage(ctx, token, chatStr, reply, kb)
	}
}

func formatTGBotTxHTML(prefix string, tx *domain.Transaction, catSuffix string) string {
	title := fmt.Sprintf("%s｜%s · %s %s", prefix, tx.Merchant, domain.FormatAmount(tx.Amount, tx.Currency), tx.Currency)
	catIcon := strings.TrimSpace(tx.CategoryIcon)
	if catIcon == "" {
		catIcon = "🏷️"
	}
	catName := strings.TrimSpace(tx.CategoryName)
	if catName == "" {
		catName = "未分類"
	}
	if catSuffix != "" {
		catName += " " + catSuffix
	}
	lines := []string{fmt.Sprintf("%s 分類：%s", catIcon, catName)}
	if pm := strings.TrimSpace(tx.PaymentMethod); pm != "" {
		lines = append(lines, "💳 付款："+pm)
	}
	return "<b>" + html.EscapeString(title) + "</b>\n\n" + html.EscapeString(strings.Join(lines, "\n"))
}

func (b *TelegramBotService) replyReport(ctx context.Context, token, chatID, period string) {
	if b.actions == nil {
		return
	}
	title, message, err := b.actions.GenerateReport(ctx, period)
	if err != nil {
		b.sendMessage(ctx, token, chatID, "❌ 生成報告失敗："+err.Error(), nil)
		return
	}
	if runes := []rune(message); len(runes) > 3600 {
		message = string(runes[:3600]) + "\n…"
	}
	body := "<b>" + html.EscapeString(title) + "</b>\n\n" + html.EscapeString(message)
	b.sendHTMLMessage(ctx, token, chatID, body, nil)
}

func (b *TelegramBotService) handleCallback(ctx context.Context, token string, cb *tgCallbackQuery) {
	if cb.Message == nil || !b.isAllowedChat(ctx, token, cb.Message.Chat.ID) {
		return
	}
	chatStr := strconv.FormatInt(cb.Message.Chat.ID, 10)
	msgID := cb.Message.MessageID
	data := cb.Data

	switch {
	case strings.HasPrefix(data, "deltx:"):
		txID := strings.TrimPrefix(data, "deltx:")
		if err := b.store.DeleteTransaction(ctx, txID); err != nil {
			b.answerCallback(ctx, token, cb.ID, "找不到此交易或已刪除")
			return
		}
		b.answerCallback(ctx, token, cb.ID, "已刪除交易")
		b.editMessage(ctx, token, chatStr, msgID, cb.Message.Text+"\n\n🗑️ 已刪除呢筆交易", nil)

	case strings.HasPrefix(data, "catmenu:"):
		txID := strings.TrimPrefix(data, "catmenu:")
		cats, err := b.store.ListCategories(ctx)
		if err != nil {
			return
		}
		rows := make([][]map[string]string, 0)
		var row []map[string]string
		for _, c := range cats {
			row = append(row, map[string]string{
				"text":          c.Icon + " " + c.Name,
				"callback_data": fmt.Sprintf("setcat:%s:%s", txID, c.ID),
			})
			if len(row) == 3 {
				rows = append(rows, row)
				row = nil
			}
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
		rows = append(rows, []map[string]string{{"text": "取消", "callback_data": "cancelcat:" + txID}})
		b.answerCallback(ctx, token, cb.ID, "請揀選新分類")
		b.editReplyMarkup(ctx, token, chatStr, msgID, rows)

	case strings.HasPrefix(data, "setcat:"):
		parts := strings.SplitN(strings.TrimPrefix(data, "setcat:"), ":", 2)
		if len(parts) != 2 {
			return
		}
		txID, catID := parts[0], parts[1]
		tx, err := b.store.GetTransaction(ctx, txID)
		if err != nil {
			b.answerCallback(ctx, token, cb.ID, "交易不存在")
			return
		}
		tx.CategoryID = catID
		if err := b.store.UpdateTransaction(ctx, tx); err != nil {
			b.answerCallback(ctx, token, cb.ID, "更新失敗")
			return
		}
		b.answerCallback(ctx, token, cb.ID, "已改為 "+tx.CategoryName)
		newText := formatTGBotTxHTML("💸 已記帳", tx, "（已更新）")
		kb := buildInlineKeyboard(NotificationEvent{Type: EventExpenseRecorded, Transaction: tx})
		b.editHTMLMessage(ctx, token, chatStr, msgID, newText, kb)

	case strings.HasPrefix(data, "cancelcat:"):
		txID := strings.TrimPrefix(data, "cancelcat:")
		b.answerCallback(ctx, token, cb.ID, "已取消")
		kb := buildInlineKeyboard(NotificationEvent{Type: EventExpenseRecorded, Transaction: &domain.Transaction{ID: txID}})
		b.editReplyMarkup(ctx, token, chatStr, msgID, kb)

	case strings.HasPrefix(data, "rescue:"):
		evtID := strings.TrimPrefix(data, "rescue:")
		if b.actions == nil {
			return
		}
		tx, err := b.actions.RescueEvent(ctx, evtID)
		if err != nil {
			b.answerCallback(ctx, token, cb.ID, "補記失敗："+err.Error())
			return
		}
		b.answerCallback(ctx, token, cb.ID, "補記成功！")
		newText := formatTGBotTxHTML("✅ 已補記帳", tx, "")
		kb := buildInlineKeyboard(NotificationEvent{Type: EventExpenseRecorded, Transaction: tx})
		b.editHTMLMessage(ctx, token, chatStr, msgID, newText, kb)
	}
}

func (b *TelegramBotService) postTG(ctx context.Context, token, method string, payload map[string]any) {
	endpoint := fmt.Sprintf("%s/bot%s/%s", b.baseURL, token, method)
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

func (b *TelegramBotService) sendMessage(ctx context.Context, token, chatID, text string, kb [][]map[string]string) {
	p := map[string]any{
		"chat_id":                  chatID,
		"text":                     text,
		"disable_web_page_preview": true,
	}
	if len(kb) > 0 {
		p["reply_markup"] = map[string]any{"inline_keyboard": kb}
	}
	b.postTG(ctx, token, "sendMessage", p)
}

func (b *TelegramBotService) sendHTMLMessage(ctx context.Context, token, chatID, htmlText string, kb [][]map[string]string) {
	p := map[string]any{
		"chat_id":                  chatID,
		"text":                     htmlText,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}
	if len(kb) > 0 {
		p["reply_markup"] = map[string]any{"inline_keyboard": kb}
	}
	b.postTG(ctx, token, "sendMessage", p)
}

func (b *TelegramBotService) editMessage(ctx context.Context, token, chatID string, msgID int64, text string, kb [][]map[string]string) {
	p := map[string]any{
		"chat_id":    chatID,
		"message_id": msgID,
		"text":       text,
	}
	if len(kb) > 0 {
		p["reply_markup"] = map[string]any{"inline_keyboard": kb}
	} else {
		p["reply_markup"] = map[string]any{"inline_keyboard": [][]map[string]string{}}
	}
	b.postTG(ctx, token, "editMessageText", p)
}

func (b *TelegramBotService) editHTMLMessage(ctx context.Context, token, chatID string, msgID int64, htmlText string, kb [][]map[string]string) {
	p := map[string]any{
		"chat_id":    chatID,
		"message_id": msgID,
		"text":       htmlText,
		"parse_mode": "HTML",
	}
	if len(kb) > 0 {
		p["reply_markup"] = map[string]any{"inline_keyboard": kb}
	} else {
		p["reply_markup"] = map[string]any{"inline_keyboard": [][]map[string]string{}}
	}
	b.postTG(ctx, token, "editMessageText", p)
}

func (b *TelegramBotService) editReplyMarkup(ctx context.Context, token, chatID string, msgID int64, kb [][]map[string]string) {
	p := map[string]any{
		"chat_id":      chatID,
		"message_id":   msgID,
		"reply_markup": map[string]any{"inline_keyboard": kb},
	}
	b.postTG(ctx, token, "editMessageReplyMarkup", p)
}

func (b *TelegramBotService) answerCallback(ctx context.Context, token, callbackID, text string) {
	b.postTG(ctx, token, "answerCallbackQuery", map[string]any{
		"callback_query_id": callbackID,
		"text":              text,
	})
}
