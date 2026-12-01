package notify

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/smtp"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

// EmailTarget sends notifications and periodic reports via SMTP.
type EmailTarget struct{}

func NewEmailTarget() *EmailTarget {
	return &EmailTarget{}
}

func (e *EmailTarget) Meta() TargetMeta {
	return TargetMeta{
		Type:        "email",
		Name:        "Email (SMTP)",
		Description: "透過任何 SMTP 伺服器發送電郵通知或日報 / 週報 / 月報",
		Fields: []FieldSpec{
			{Key: "smtp_host", Label: "SMTP Host", Type: "text", Placeholder: "e.g. smtp.gmail.com", Required: true},
			{Key: "smtp_port", Label: "SMTP Port", Type: "number", Placeholder: "587 (STARTTLS) / 465 (TLS)", Default: "587"},
			{Key: "smtp_username", Label: "SMTP 帳號", Type: "text", Placeholder: "you@example.com"},
			{Key: "smtp_password", Label: "SMTP 密碼 / App Password", Type: "password", Placeholder: "App Password"},
			{Key: "from_email", Label: "寄件人電郵 (From)", Type: "email", Placeholder: "noreply@example.com"},
			{Key: "to_email", Label: "收件人電郵 (To，多個用逗號分隔)", Type: "text", Placeholder: "you@example.com", Required: true},
		},
	}
}

func (e *EmailTarget) Validate(cfg domain.ChannelConfig) error {
	if strings.TrimSpace(cfg.SMTPHost) == "" {
		return fmt.Errorf("smtp_host is required")
	}
	if strings.TrimSpace(cfg.ToEmail) == "" {
		return fmt.Errorf("to_email is required")
	}
	return nil
}

func (e *EmailTarget) Send(ctx context.Context, _ *http.Client, cfg domain.ChannelConfig, ev NotificationEvent) error {
	if err := e.Validate(cfg); err != nil {
		return err
	}
	host := strings.TrimSpace(cfg.SMTPHost)
	port := cfg.SMTPPort
	if port <= 0 {
		port = 587
	}
	from := strings.TrimSpace(cfg.FromEmail)
	if from == "" {
		from = strings.TrimSpace(cfg.SMTPUsername)
	}
	if from == "" {
		from = "moneyeasy@localhost"
	}

	rawRecipients := strings.Split(cfg.ToEmail, ",")
	recipients := make([]string, 0, len(rawRecipients))
	for _, r := range rawRecipients {
		if trimmed := strings.TrimSpace(r); trimmed != "" {
			recipients = append(recipients, trimmed)
		}
	}
	if len(recipients) == 0 {
		return fmt.Errorf("at least one valid to_email is required")
	}

	subject := strings.ReplaceAll(strings.ReplaceAll(ev.Title, "\r", ""), "\n", " ")
	msg := buildRFC822Message(from, recipients, subject, ev.Message)
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))

	var auth smtp.Auth
	if strings.TrimSpace(cfg.SMTPUsername) != "" {
		auth = smtp.PlainAuth("", strings.TrimSpace(cfg.SMTPUsername), cfg.SMTPPassword, host)
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if port == 465 {
		tlsDialer := &tls.Dialer{
			NetDialer: dialer,
			Config:    &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
		}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp dial %s: %w", addr, err)
	}
	defer conn.Close()

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	defer c.Close()

	if port != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	for _, rcpt := range recipients {
		if err := c.Rcpt(rcpt); err != nil {
			return fmt.Errorf("smtp rcpt %s: %w", rcpt, err)
		}
	}
	wc, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := wc.Write([]byte(msg)); err != nil {
		_ = wc.Close()
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	return c.Quit()
}

func buildRFC822Message(from string, to []string, subject, body string) string {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + strings.Join(to, ", ") + "\r\n")
	b.WriteString("Subject: " + subject + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	return b.String()
}
