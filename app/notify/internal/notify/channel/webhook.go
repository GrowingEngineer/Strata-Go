package channel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// WebhookOptions 是 Webhook 通道配置。 | WebhookOptions is the configuration for the Webhook channel.
// 未提供 DefaultURL 时通道视为未启用，消息保持待发。 | When DefaultURL is not provided, the channel is considered disabled, and the message remains pending.
type WebhookOptions struct {
	// Enabled 是总开关。 | Enabled is the master switch.
	Enabled bool
	// DefaultURL 是默认回调地址；当前消息未按接收人维护回调地址，配置后统一投递。 | DefaultURL is the default callback address; the current message does not maintain a callback address per recipient, and it will be delivered uniformly after configuration.
	DefaultURL string
	// Token 是可选的访问令牌，按 Bearer 方式放入 Authorization 头。 | Token is an optional access token, placed in the Authorization header using the Bearer method.
	Token string
	// Timeout 是网络超时，默认 10 秒。 | Timeout is a network timeout, default is 10 seconds.
	Timeout time.Duration
}

// WebhookAdapter 通过 HTTP POST 投递 JSON 回调。 | WebhookAdapter delivers JSON callbacks via HTTP POST.
type WebhookAdapter struct {
	opts   WebhookOptions
	now    func() time.Time
	client *http.Client
	reason string
}

// 编译期断言：WebhookAdapter 实现 Adapter。 | Compile-time assertion: WebhookAdapter implements Adapter.
var _ Adapter = (*WebhookAdapter)(nil)

// webhookPayload 是回调请求体，字段与领域模型对齐，便于接收方直接消费。 | webhookPayload is the callback request body, with fields aligned with the domain model, making it convenient for the recipient to consume directly.
type webhookPayload struct {
	Event      string `json:"event"`
	MessageID  int64  `json:"message_id"`
	TenantID   int64  `json:"tenant_id"`
	Channel    string `json:"channel"`
	ReceiverID int64  `json:"receiver_id"`
	Title      string `json:"title"`
	Content    string `json:"content"`
	BizType    string `json:"biz_type,omitempty"`
	BizID      string `json:"biz_id,omitempty"`
	RetryCount int    `json:"retry_count"`
	OccurredAt string `json:"occurred_at"`
}

// EventNotifyMessage 是 Webhook 回调的事件名。 | EventNotifyMessage is the event name for Webhook callbacks.
const EventNotifyMessage = "notify.message"

// NewWebhook 创建 Webhook 适配器。 | NewWebhook creates a Webhook adapter.
func NewWebhook(opts WebhookOptions, extra ...Option) *WebhookAdapter {
	o := applyOptions(extra)
	opts.DefaultURL = strings.TrimSpace(opts.DefaultURL)
	opts.Token = strings.TrimSpace(opts.Token)
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultHTTPTimeout
	}
	client := o.client
	if client.Timeout <= 0 || client.Timeout == DefaultHTTPTimeout {
		client.Timeout = opts.Timeout
	}
	return &WebhookAdapter{opts: opts, now: o.now, client: client, reason: webhookDisabledReason(opts)}
}

// webhookDisabledReason 计算 Webhook 通道不可用原因，返回空串表示可用。 | webhookDisabledReason calculates the reason why the Webhook channel is unavailable; returning an empty string indicates it is available.
func webhookDisabledReason(opts WebhookOptions) string {
	if !opts.Enabled {
		return "NOTIFY_WEBHOOK_ENABLED 未开启"
	}
	if opts.DefaultURL == "" {
		return "缺少 NOTIFY_WEBHOOK_DEFAULT_URL"
	}
	return ""
}

// Channel 返回渠道标识。 | Channel returns the channel identifier.
func (a *WebhookAdapter) Channel() string { return ChannelWebhook }

// Enabled 判断通道是否具备投递条件。 | Enabled checks whether the channel meets delivery conditions.
func (a *WebhookAdapter) Enabled() bool { return a != nil && a.reason == "" }

// DisabledReason 返回未启用原因。 | DisabledReason returns the reason for being disabled.
func (a *WebhookAdapter) DisabledReason() string {
	if a == nil {
		return ErrDisabled.Error()
	}
	return a.reason
}

// ResolveTarget 解析回调地址。 | ResolveTarget parses the callback address.
func (a *WebhookAdapter) ResolveTarget(env *Envelope) (string, error) {
	if a == nil {
		return "", ErrDisabled
	}
	if target := env.targetOrDefault(); target != "" {
		return target, nil
	}
	if a.opts.DefaultURL != "" {
		return a.opts.DefaultURL, nil
	}
	return "", ErrNoTarget
}

// Send 以 POST JSON 方式回调接收方，2xx 视为成功。 | Send performs a POST JSON callback to the receiver, 2xx is considered successful.
func (a *WebhookAdapter) Send(ctx context.Context, env *Envelope) (*Receipt, error) {
	if !a.Enabled() {
		return nil, fmt.Errorf("%w: %s", ErrDisabled, a.DisabledReason())
	}
	target, err := Resolve(a, env)
	if err != nil {
		return nil, err
	}
	if env == nil {
		return nil, ErrNoTarget
	}
	now := a.now()
	payload, err := json.Marshal(webhookPayload{
		Event:      EventNotifyMessage,
		MessageID:  env.MessageID,
		TenantID:   env.TenantID,
		Channel:    env.Channel,
		ReceiverID: env.ReceiverID,
		Title:      env.Title,
		Content:    env.Content,
		BizType:    strings.TrimSpace(env.BizType),
		BizID:      strings.TrimSpace(env.BizID),
		RetryCount: env.RetryCount,
		OccurredAt: now.Format(time.RFC3339),
	})
	if err != nil {
		return nil, fmt.Errorf("组装 Webhook 请求失败: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, a.opts.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("构造 Webhook 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "platform-notify/1.0")
	if a.opts.Token != "" {
		req.Header.Set("Authorization", "Bearer "+a.opts.Token)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用 Webhook 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxProviderBody))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Webhook 返回 HTTP %d：%s", resp.StatusCode, clip(string(body), 200))
	}
	return &Receipt{
		Target:   target,
		Provider: "webhook-http",
		SentAt:   now,
	}, nil
}
