package notify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
)

const tgOffsetsSettingKey = "telegram_bot_offsets"

func tokenHashKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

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
	b.loadPersistedOffsets(ctx)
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
	b.registerBotCommands(ctx, token)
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

func (b *TelegramBotService) registerBotCommands(ctx context.Context, token string) {
	commands := []map[string]string{
		{"command": "today", "description": "今日消費報告"},
		{"command": "week", "description": "本週消費報告"},
		{"command": "month", "description": "本月消費報告"},
		{"command": "budget", "description": "查看本月總預算及各分類進度"},
		{"command": "last", "description": "查看最近交易（例：/last 5）"},
		{"command": "search", "description": "搜尋交易（例：/search 7-Eleven）"},
		{"command": "undo", "description": "撤銷最近一筆交易"},
		{"command": "help", "description": "顯示使用說明"},
	}
	b.postTG(ctx, token, "setMyCommands", map[string]any{
		"commands": commands,
	})
}

func (b *TelegramBotService) loadPersistedOffsets(ctx context.Context) {
	if b.store == nil {
		return
	}
	var saved map[string]int64
	if err := b.store.GetSetting(ctx, tgOffsetsSettingKey, &saved); err != nil || len(saved) == 0 {
		return
	}
	channels, err := b.store.ListChannels(ctx)
	if err != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ch := range channels {
		if ch.Config.BotToken == "" {
			continue
		}
		if off, ok := saved[tokenHashKey(ch.Config.BotToken)]; ok && off > b.offsets[ch.Config.BotToken] {
			b.offsets[ch.Config.BotToken] = off
		}
	}
}

func (b *TelegramBotService) savePersistedOffset(ctx context.Context, token string, nextID int64) {
	if b.store == nil || token == "" || nextID <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	saved := make(map[string]int64)
	_ = b.store.GetSetting(ctx, tgOffsetsSettingKey, &saved)
	k := tokenHashKey(token)
	if nextID > saved[k] {
		saved[k] = nextID
		_ = b.store.SaveSetting(ctx, tgOffsetsSettingKey, saved)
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
		b.savePersistedOffset(ctx, token, maxID)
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

func parseBotCommand(text string) (cmd, args string) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "/") {
		return "", trimmed
	}
	first := trimmed
	if idx := strings.IndexAny(trimmed, " \t\n\r"); idx >= 0 {
		first = trimmed[:idx]
		args = strings.TrimSpace(trimmed[idx+1:])
	}
	if at := strings.IndexByte(first, '@'); at >= 0 {
		first = first[:at]
	}
	return strings.ToLower(first), args
}

func (b *TelegramBotService) userLocation(ctx context.Context) *time.Location {
	var general domain.GeneralSettings
	_ = b.store.GetSetting(ctx, "general", &general)
	if tz := strings.TrimSpace(general.Timezone); tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			return l
		}
	}
	return time.UTC
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func progressBar(pct float64, width int) string {
	if width <= 0 {
		width = 10
	}
	filled := int(pct / 100 * float64(width))
	if pct > 0 && filled == 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return strings.Repeat("▓", filled) + strings.Repeat("░", width-filled)
}

func (b *TelegramBotService) handleMessage(ctx context.Context, token string, msg *tgMessage) {
	if !b.isAllowedChat(ctx, token, msg.Chat.ID) {
		return
	}
	chatStr := strconv.FormatInt(msg.Chat.ID, 10)
	text := strings.TrimSpace(msg.Text)
	cmd, args := parseBotCommand(text)

	switch cmd {
	case "/start", "/help":
		b.sendHTMLMessage(ctx, token, chatStr,
			"<b>👋 MoneyEasy 記帳助手已連線</b>\n\n"+
				"直接傳消費訊息即可記數：\n"+
				"• <code>午餐 85 Credit Card</code>\n"+
				"• <code>超市 120 現金</code>\n"+
				"• <code>退款 200</code>\n\n"+
				"<b>指令</b>\n"+
				"/today — 今日消費報告\n"+
				"/week — 本週消費報告\n"+
				"/month — 本月消費報告\n"+
				"/budget — 本月預算進度\n"+
				"/last [數量] — 最近交易紀錄\n"+
				"/search 關鍵字 — 搜尋交易\n"+
				"/undo — 撤銷最近一筆交易\n"+
				"/help — 顯示使用說明", nil)
	case "/today":
		b.replyReport(ctx, token, chatStr, "daily")
	case "/week":
		b.replyReport(ctx, token, chatStr, "weekly")
	case "/month":
		b.replyReport(ctx, token, chatStr, "monthly")
	case "/budget":
		b.replyBudget(ctx, token, chatStr)
	case "/last":
		b.replyLast(ctx, token, chatStr, args)
	case "/search", "/find":
		b.replySearch(ctx, token, chatStr, args)
	case "/undo":
		b.replyUndo(ctx, token, chatStr)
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

func (b *TelegramBotService) replyBudget(ctx context.Context, token, chatID string) {
	summary, err := b.store.GetDashboardForPeriod(ctx, "month", "")
	if err != nil {
		b.sendMessage(ctx, token, chatID, "❌ 讀取預算失敗："+err.Error(), nil)
		return
	}
	cats, err := b.store.ListCategories(ctx)
	if err != nil {
		b.sendMessage(ctx, token, chatID, "❌ 讀取分類失敗："+err.Error(), nil)
		return
	}
	currency := summary.Currency
	if currency == "" {
		currency = "USD"
	}

	spendByCat := make(map[string]float64, len(summary.CategoryBreakdown))
	for _, cs := range summary.CategoryBreakdown {
		spendByCat[cs.CategoryID] = cs.TotalAmount
	}

	type catBudgetRow struct {
		cat   domain.Category
		spent float64
		pct   float64
	}
	rows := make([]catBudgetRow, 0)
	for _, c := range cats {
		if c.BudgetMonthly <= 0 {
			continue
		}
		spent := spendByCat[c.ID]
		pct := (spent / c.BudgetMonthly) * 100
		rows = append(rows, catBudgetRow{cat: c, spent: spent, pct: pct})
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].pct > rows[j].pct
	})

	if summary.MonthlyBudget <= 0 && len(rows) == 0 {
		b.sendHTMLMessage(ctx, token, chatID,
			"💡 <b>尚未設定預算</b>\n\n請到 Web UI「設定 → 一般設定」填寫全月預算，或喺「分類管理」設定各分類月預算。", nil)
		return
	}

	var out strings.Builder
	fmt.Fprintf(&out, "<b>📊 本月預算進度</b>（%s）\n", html.EscapeString(summary.Label))

	if summary.MonthlyBudget > 0 {
		pct := (summary.TotalAmount / summary.MonthlyBudget) * 100
		statusIcon := "✅"
		if pct >= 100 {
			statusIcon = "🚨"
		} else if pct >= 80 || (summary.BudgetAlertThreshold > 0 && pct >= float64(summary.BudgetAlertThreshold)) {
			statusIcon = "⚠️"
		}
		diff := summary.MonthlyBudget - summary.TotalAmount
		diffText := fmt.Sprintf("剩餘 %s %s", domain.FormatAmount(diff, currency), currency)
		if diff < 0 {
			diffText = fmt.Sprintf("超支 %s %s", domain.FormatAmount(-diff, currency), currency)
		}
		fmt.Fprintf(&out, "\n%s <b>全月總預算</b>\n<code>%s</code> %.0f%%\n%s / %s %s（%s）\n",
			statusIcon,
			progressBar(pct, 10),
			pct,
			domain.FormatAmount(summary.TotalAmount, currency),
			domain.FormatAmount(summary.MonthlyBudget, currency),
			html.EscapeString(currency),
			html.EscapeString(diffText),
		)
	}

	if len(rows) > 0 {
		out.WriteString("\n<b>分類預算</b>\n")
		for _, r := range rows {
			statusIcon := "✅"
			if r.pct >= 100 {
				statusIcon = "🚨"
			} else if r.pct >= 80 {
				statusIcon = "⚠️"
			}
			icon := strings.TrimSpace(r.cat.Icon)
			if icon == "" {
				icon = "🏷️"
			}
			fmt.Fprintf(&out, "%s %s %s：%s / %s %s（%.0f%%）\n",
				statusIcon,
				html.EscapeString(icon),
				html.EscapeString(r.cat.Name),
				domain.FormatAmount(r.spent, currency),
				domain.FormatAmount(r.cat.BudgetMonthly, currency),
				html.EscapeString(currency),
				r.pct,
			)
		}
	}

	b.sendHTMLMessage(ctx, token, chatID, strings.TrimSpace(out.String()), nil)
}

func formatTGBotTxLine(tx domain.Transaction, loc *time.Location) string {
	dateStr := ""
	if !tx.OccurredAt.IsZero() {
		dateStr = tx.OccurredAt.In(loc).Format("01/02 15:04")
	}
	catIcon := strings.TrimSpace(tx.CategoryIcon)
	if catIcon == "" {
		catIcon = "📦"
	}
	name := strings.TrimSpace(tx.Merchant)
	if name == "" {
		name = strings.TrimSpace(tx.CategoryName)
	}
	if name == "" {
		name = "未命名"
	}
	if br := strings.TrimSpace(tx.Branch); br != "" {
		name += "（" + br + "）"
	}
	prefix := ""
	switch domain.NormalizeTxType(tx.TxType) {
	case domain.TxTypeIncome:
		prefix = "+"
	case domain.TxTypeRefund:
		prefix = "↩ "
	case domain.TxTypeTransfer:
		prefix = "⇄ "
	}
	line := fmt.Sprintf("• %s %s <b>%s</b>  %s%s %s",
		html.EscapeString(dateStr),
		html.EscapeString(catIcon),
		html.EscapeString(name),
		prefix,
		domain.FormatAmount(tx.Amount, tx.Currency),
		html.EscapeString(tx.Currency),
	)
	if pm := strings.TrimSpace(tx.PaymentMethod); pm != "" {
		line += " · " + html.EscapeString(pm)
	}
	return line
}

func (b *TelegramBotService) replyLast(ctx context.Context, token, chatID, args string) {
	n := 5
	if s := strings.TrimSpace(args); s != "" {
		if parsed, err := strconv.Atoi(s); err == nil {
			n = parsed
		}
	}
	if n < 1 {
		n = 1
	}
	if n > 15 {
		n = 15
	}
	txs, err := b.store.ListTransactions(ctx, db.TransactionFilter{Limit: n})
	if err != nil {
		b.sendMessage(ctx, token, chatID, "❌ 讀取交易失敗："+err.Error(), nil)
		return
	}
	if len(txs) == 0 {
		b.sendMessage(ctx, token, chatID, "📭 暫時未有交易紀錄", nil)
		return
	}
	loc := b.userLocation(ctx)
	var out strings.Builder
	fmt.Fprintf(&out, "<b>🧾 最近 %d 筆交易</b>\n\n", len(txs))
	for _, tx := range txs {
		out.WriteString(formatTGBotTxLine(tx, loc))
		out.WriteByte('\n')
	}
	b.sendHTMLMessage(ctx, token, chatID, strings.TrimSpace(out.String()), nil)
}

func (b *TelegramBotService) replySearch(ctx context.Context, token, chatID, args string) {
	keyword := strings.TrimSpace(args)
	if keyword == "" {
		b.sendHTMLMessage(ctx, token, chatID,
			"用法：<code>/search 關鍵字</code>（例如 <code>/search Starbucks</code>）", nil)
		return
	}
	txs, err := b.store.ListTransactions(ctx, db.TransactionFilter{Query: keyword, Limit: 10})
	if err != nil {
		b.sendMessage(ctx, token, chatID, "❌ 搜尋失敗："+err.Error(), nil)
		return
	}
	if len(txs) == 0 {
		b.sendHTMLMessage(ctx, token, chatID,
			"🔍 找不到包含「"+html.EscapeString(keyword)+"」嘅交易紀錄", nil)
		return
	}
	loc := b.userLocation(ctx)
	var netSpend float64
	currency := txs[0].Currency
	for _, tx := range txs {
		switch domain.NormalizeTxType(tx.TxType) {
		case domain.TxTypeIncome, domain.TxTypeTransfer:
		case domain.TxTypeRefund:
			netSpend -= tx.Amount
		default:
			netSpend += tx.Amount
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "<b>🔍 搜尋「%s」</b>（顯示 %d 筆｜淨支出 %s %s）\n\n",
		html.EscapeString(keyword),
		len(txs),
		domain.FormatAmount(netSpend, currency),
		html.EscapeString(currency),
	)
	for _, tx := range txs {
		out.WriteString(formatTGBotTxLine(tx, loc))
		out.WriteByte('\n')
	}
	b.sendHTMLMessage(ctx, token, chatID, strings.TrimSpace(out.String()), nil)
}

func (b *TelegramBotService) replyUndo(ctx context.Context, token, chatID string) {
	txs, err := b.store.ListTransactions(ctx, db.TransactionFilter{Limit: 1})
	if err != nil {
		b.sendMessage(ctx, token, chatID, "❌ 讀取交易失敗："+err.Error(), nil)
		return
	}
	if len(txs) == 0 {
		b.sendMessage(ctx, token, chatID, "📭 冇可撤銷嘅交易紀錄", nil)
		return
	}
	tx := txs[0]
	if err := b.store.DeleteTransaction(ctx, tx.ID); err != nil {
		b.sendMessage(ctx, token, chatID, "❌ 撤銷失敗："+err.Error(), nil)
		return
	}
	merchant := strings.TrimSpace(tx.Merchant)
	if merchant == "" {
		merchant = strings.TrimSpace(tx.CategoryName)
	}
	if merchant == "" {
		merchant = "未命名"
	}
	if br := strings.TrimSpace(tx.Branch); br != "" {
		merchant += "（" + br + "）"
	}
	dateStr := ""
	if !tx.OccurredAt.IsZero() {
		dateStr = tx.OccurredAt.In(b.userLocation(ctx)).Format("2006-01-02 15:04")
	}
	body := fmt.Sprintf("<b>🗑️ 已撤銷最近一筆交易</b>\n\n• 商戶：%s\n• 金額：%s %s\n• 時間：%s",
		html.EscapeString(merchant),
		domain.FormatAmount(tx.Amount, tx.Currency),
		html.EscapeString(tx.Currency),
		html.EscapeString(dateStr),
	)
	b.sendHTMLMessage(ctx, token, chatID, body, nil)
}

func formatTGBotTxHTML(prefix string, tx *domain.Transaction, catSuffix string) string {
	merchantLabel := strings.TrimSpace(tx.Merchant)
	if br := strings.TrimSpace(tx.Branch); br != "" {
		merchantLabel += "（" + br + "）"
	}
	title := fmt.Sprintf("%s｜%s · %s %s", prefix, merchantLabel, domain.FormatAmount(tx.Amount, tx.Currency), tx.Currency)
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
		if m := strings.TrimSpace(tx.Merchant); m != "" {
			shortMerchant := truncateRunes(m, 16)
			kb = append(kb, []map[string]string{
				{
					"text":          "💾 記住「" + shortMerchant + "」為分類規則",
					"callback_data": "saverule:" + tx.ID,
				},
			})
		}
		b.editHTMLMessage(ctx, token, chatStr, msgID, newText, kb)

	case strings.HasPrefix(data, "saverule:"):
		txID := strings.TrimPrefix(data, "saverule:")
		tx, err := b.store.GetTransaction(ctx, txID)
		if err != nil || strings.TrimSpace(tx.Merchant) == "" {
			b.answerCallback(ctx, token, cb.ID, "找不到交易或商戶名稱為空")
			return
		}
		merchant := strings.TrimSpace(tx.Merchant)
		rules, err := b.store.ListRules(ctx)
		if err != nil {
			b.answerCallback(ctx, token, cb.ID, "讀取規則失敗")
			return
		}
		var existing *domain.Rule
		for i := range rules {
			r := &rules[i]
			if r.RuleType == "categorize" && strings.EqualFold(strings.TrimSpace(r.Pattern), merchant) {
				existing = r
				break
			}
		}
		if existing != nil {
			existing.Action.CategoryID = tx.CategoryID
			if pm := strings.TrimSpace(tx.PaymentMethod); pm != "" {
				existing.Action.PaymentMethod = pm
			}
			existing.Enabled = true
			if err := b.store.UpdateRule(ctx, existing); err != nil {
				b.answerCallback(ctx, token, cb.ID, "更新規則失敗")
				return
			}
		} else {
			rule := &domain.Rule{
				Name:      "商戶規則: " + merchant,
				Scope:     "all",
				RuleType:  "categorize",
				Pattern:   merchant,
				MatchType: "contains",
				Priority:  30,
				Enabled:   true,
				Action: domain.RuleAction{
					CategoryID:    tx.CategoryID,
					PaymentMethod: strings.TrimSpace(tx.PaymentMethod),
				},
			}
			if err := b.store.CreateRule(ctx, rule); err != nil {
				b.answerCallback(ctx, token, cb.ID, "建立規則失敗")
				return
			}
		}
		catName := strings.TrimSpace(tx.CategoryName)
		if catName == "" {
			catName = tx.CategoryID
		}
		b.answerCallback(ctx, token, cb.ID, "✅ 已記住商戶規則："+merchant+" → "+catName)
		newText := formatTGBotTxHTML("💸 已記帳", tx, "（已更新並記住規則）")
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
