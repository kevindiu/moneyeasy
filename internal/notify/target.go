package notify

import (
	"context"
	"net/http"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

// FieldSpec describes one configuration input field for a Notification Target.
// The Web UI uses this schema to render forms dynamically for any registered Target.
type FieldSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Type        string `json:"type"` // text, password, url, number, email, textarea
	Placeholder string `json:"placeholder,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Default     string `json:"default,omitempty"`
}

// TargetMeta describes a registered notification target type for API discovery and dynamic UI forms.
type TargetMeta struct {
	Type        string      `json:"type"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Fields      []FieldSpec `json:"fields"`
}

// Target is the pluggable interface implemented by every notification destination
// (Telegram, Email/SMTP, Discord, Slack, ntfy, generic Webhook, or any custom provider).
//
// To add a new notification target:
//  1. Implement Target in internal/notify/target_<name>.go
//  2. Register it in NewDispatcher via d.RegisterTarget(...)
//
// The API and Web UI automatically discover it and render its configuration fields.
type Target interface {
	Meta() TargetMeta
	Validate(cfg domain.ChannelConfig) error
	Send(ctx context.Context, client *http.Client, cfg domain.ChannelConfig, ev NotificationEvent) error
}
