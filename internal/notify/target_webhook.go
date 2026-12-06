package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

// DiscordTarget sends notifications to a Discord Incoming Webhook URL.
type DiscordTarget struct{}

func NewDiscordTarget() *DiscordTarget { return &DiscordTarget{} }

func (d *DiscordTarget) Meta() TargetMeta {
	return TargetMeta{
		Type:        "discord",
		Name:        "Discord Webhook",
		Description: "透過 Discord 頻道 Webhook 發送通知及報告",
		Fields: []FieldSpec{
			{Key: "url", Label: "Discord Webhook URL", Type: "url", Placeholder: "https://discord.com/api/webhooks/...", Required: true},
		},
	}
}

func (d *DiscordTarget) Validate(cfg domain.ChannelConfig) error {
	if strings.TrimSpace(cfg.URL) == "" {
		return fmt.Errorf("discord webhook url is required")
	}
	return nil
}

func (d *DiscordTarget) Send(ctx context.Context, client *http.Client, cfg domain.ChannelConfig, ev NotificationEvent) error {
	if err := d.Validate(cfg); err != nil {
		return err
	}
	content := "**" + ev.Title + "**"
	if ev.Message != "" {
		content += "\n" + ev.Message
	}
	if len(content) > 1950 {
		content = content[:1950] + "..."
	}
	return postJSON(ctx, client, cfg.URL, map[string]any{"content": content}, nil)
}

// SlackTarget sends notifications to a Slack Incoming Webhook URL.
type SlackTarget struct{}

func NewSlackTarget() *SlackTarget { return &SlackTarget{} }

func (s *SlackTarget) Meta() TargetMeta {
	return TargetMeta{
		Type:        "slack",
		Name:        "Slack Webhook",
		Description: "透過 Slack Incoming Webhook 發送通知及報告",
		Fields: []FieldSpec{
			{Key: "url", Label: "Slack Webhook URL", Type: "url", Placeholder: "https://hooks.slack.com/services/...", Required: true},
		},
	}
}

func (s *SlackTarget) Validate(cfg domain.ChannelConfig) error {
	if strings.TrimSpace(cfg.URL) == "" {
		return fmt.Errorf("slack webhook url is required")
	}
	return nil
}

func (s *SlackTarget) Send(ctx context.Context, client *http.Client, cfg domain.ChannelConfig, ev NotificationEvent) error {
	if err := s.Validate(cfg); err != nil {
		return err
	}
	text := "*" + ev.Title + "*"
	if ev.Message != "" {
		text += "\n" + ev.Message
	}
	return postJSON(ctx, client, cfg.URL, map[string]any{"text": text}, nil)
}

// NtfyTarget sends push notifications to ntfy.sh or a self-hosted ntfy server.
type NtfyTarget struct{}

func NewNtfyTarget() *NtfyTarget { return &NtfyTarget{} }

func (n *NtfyTarget) Meta() TargetMeta {
	return TargetMeta{
		Type:        "ntfy",
		Name:        "ntfy Push",
		Description: "透過 ntfy.sh 或自架 ntfy 伺服器發送手機 / 桌面推播",
		Fields: []FieldSpec{
			{Key: "url", Label: "ntfy Topic URL", Type: "url", Placeholder: "https://ntfy.sh/your-topic", Required: true},
			{Key: "secret", Label: "Access Token (選填)", Type: "password", Placeholder: "tk_... (Bearer Token)"},
		},
	}
}

func (n *NtfyTarget) Validate(cfg domain.ChannelConfig) error {
	if strings.TrimSpace(cfg.URL) == "" {
		return fmt.Errorf("ntfy topic url is required")
	}
	return nil
}

func (n *NtfyTarget) Send(ctx context.Context, client *http.Client, cfg domain.ChannelConfig, ev NotificationEvent) error {
	if err := n.Validate(cfg); err != nil {
		return err
	}
	body := ev.Message
	if body == "" {
		body = ev.Title
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, strings.NewReader(body))
	if err != nil {
		return err
	}
	cleanTitle := strings.ReplaceAll(strings.ReplaceAll(ev.Title, "\r", ""), "\n", " ")
	req.Header.Set("Title", mime.BEncoding.Encode("utf-8", cleanTitle))
	if strings.TrimSpace(cfg.Secret) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.Secret))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("ntfy status %d: %s", resp.StatusCode, string(respBody))
	}
	return nil
}

// WebhookTarget sends structured JSON (or a custom payload template) to any HTTP endpoint.
type WebhookTarget struct{}

func NewWebhookTarget() *WebhookTarget { return &WebhookTarget{} }

func (w *WebhookTarget) Meta() TargetMeta {
	return TargetMeta{
		Type:        "webhook",
		Name:        "通用 Webhook (HTTP POST)",
		Description: "發送 JSON 或自訂模板到任何 Webhook（n8n / Bark / Gotify / 自架服務）",
		Fields: []FieldSpec{
			{Key: "url", Label: "Webhook URL", Type: "url", Placeholder: "https://...", Required: true},
			{Key: "secret", Label: "Secret Header (X-MoneyEasy-Secret)", Type: "password", Placeholder: "選填"},
			{Key: "custom_headers", Label: "自訂 HTTP Headers（選填，每行 Key: Value）", Type: "textarea", Placeholder: "Authorization: Bearer ...\nX-Source: MoneyEasy"},
			{Key: "payload_template", Label: "自訂 JSON 模板（選填，支援 {{title}} {{message}} {{type}}）", Type: "textarea", Placeholder: `{"title": {{title}}, "body": {{message}}}`},
		},
	}
}

func (w *WebhookTarget) Validate(cfg domain.ChannelConfig) error {
	if strings.TrimSpace(cfg.URL) == "" {
		return fmt.Errorf("webhook url is required")
	}
	return nil
}

func (w *WebhookTarget) Send(ctx context.Context, client *http.Client, cfg domain.ChannelConfig, ev NotificationEvent) error {
	if err := w.Validate(cfg); err != nil {
		return err
	}
	var rawBody []byte
	var err error
	if tmpl := strings.TrimSpace(cfg.PayloadTemplate); tmpl != "" {
		titleJSON, _ := json.Marshal(ev.Title)
		msgJSON, _ := json.Marshal(ev.Message)
		typeJSON, _ := json.Marshal(ev.Type)
		rendered := strings.NewReplacer(
			"{{title}}", string(titleJSON),
			"{{message}}", string(msgJSON),
			"{{type}}", string(typeJSON),
		).Replace(tmpl)
		rawBody = []byte(rendered)
	} else {
		rawBody, err = json.Marshal(ev)
		if err != nil {
			return err
		}
	}
	headers := map[string]string{}
	if cfg.Secret != "" {
		headers["X-MoneyEasy-Secret"] = cfg.Secret
	}
	if rawHeaders := strings.TrimSpace(cfg.Params["custom_headers"]); rawHeaders != "" {
		for _, line := range strings.Split(rawHeaders, "\n") {
			if idx := strings.IndexByte(line, ':'); idx > 0 {
				k := strings.TrimSpace(line[:idx])
				v := strings.TrimSpace(line[idx+1:])
				if k != "" && !strings.ContainsAny(k+v, "\r\n") {
					headers[k] = v
				}
			}
		}
	}
	return postRaw(ctx, client, cfg.URL, "application/json", rawBody, headers)
}

func postJSON(ctx context.Context, client *http.Client, url string, payload any, headers map[string]string) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return postRaw(ctx, client, url, "application/json", b, headers)
}

func postRaw(ctx context.Context, client *http.Client, url, contentType string, body []byte, headers map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return fmt.Errorf("webhook status %d: %s", resp.StatusCode, string(respBody))
	}
	return nil
}
