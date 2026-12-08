package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

// TelegramTarget sends notifications via the Telegram Bot API.
type TelegramTarget struct {
	baseURLFunc func() string
}

func NewTelegramTarget(baseURLFunc func() string) *TelegramTarget {
	return &TelegramTarget{baseURLFunc: baseURLFunc}
}

func (t *TelegramTarget) Meta() TargetMeta {
	return TargetMeta{
		Type:        "telegram",
		Name:        "Telegram Bot",
		Description: "透過 Telegram Bot 發送通知，亦支援雙向互動記數按鈕",
		Fields: []FieldSpec{
			{Key: "bot_token", Label: "Bot Token", Type: "password", Placeholder: "from @BotFather", Required: true},
			{Key: "chat_id", Label: "Chat ID", Type: "text", Placeholder: "e.g. 123456789", Required: true},
		},
	}
}

func (t *TelegramTarget) Validate(cfg domain.ChannelConfig) error {
	if strings.TrimSpace(cfg.BotToken) == "" || strings.TrimSpace(cfg.ChatID) == "" {
		return fmt.Errorf("telegram bot_token and chat_id are required")
	}
	return nil
}

func (t *TelegramTarget) Send(ctx context.Context, client *http.Client, cfg domain.ChannelConfig, ev NotificationEvent) error {
	if err := t.Validate(cfg); err != nil {
		return err
	}
	base := "https://api.telegram.org"
	if t.baseURLFunc != nil {
		if b := strings.TrimRight(t.baseURLFunc(), "/"); b != "" {
			base = b
		}
	}
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", base, cfg.BotToken)
	title := strings.TrimSpace(ev.Title)
	msg := strings.TrimSpace(ev.Message)
	if runes := []rune(msg); len(runes) > 3600 {
		msg = string(runes[:3600]) + "\n…"
	}
	var text string
	switch {
	case title != "" && msg != "":
		text = "<b>" + html.EscapeString(title) + "</b>\n\n" + html.EscapeString(msg)
	case title != "":
		text = "<b>" + html.EscapeString(title) + "</b>"
	default:
		text = html.EscapeString(msg)
	}
	payload := map[string]any{
		"chat_id":                  cfg.ChatID,
		"text":                     text,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}
	if cfg.InteractiveBot {
		if kb := buildInlineKeyboard(ev); len(kb) > 0 {
			payload["reply_markup"] = map[string]any{"inline_keyboard": kb}
		}
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("telegram send: %s", strings.ReplaceAll(err.Error(), cfg.BotToken, "[REDACTED]"))
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return fmt.Errorf("telegram status %d: %s", resp.StatusCode, strings.ReplaceAll(string(respBody), cfg.BotToken, "[REDACTED]"))
	}
	return nil
}
