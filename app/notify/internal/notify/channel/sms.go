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

// maxProviderBody 限制读取供应商响应体的长度，避免异常响应占满内存。 | maxProviderBody limits the length of the provider response body to prevent abnormal responses from consuming all the memory.
const maxProviderBody = 8 << 10

// SMSOptions 是短信通道配置。 | SMSOptions is the configuration for the SMS channel.
// 未提供 Endpoint 或 DefaultTo 时通道视为未启用，消息保持待发。 | If Endpoint or DefaultTo is not provided, the channel is considered unenabled, and the message remains pending.
type SMSOptions struct {
	// Enabled 是总开关。 | Enabled is the master switch.
	Enabled bool
	// Endpoint 是供应商发送接口地址（HTTP POST）。 | Endpoint is the interface address (HTTP POST) sent by the supplier.
	Endpoint string
	// Token 是供应商访问令牌，按 Bearer 方式放入 Authorization 头。 | Token is a vendor access token, placed in the Authorization header using the Bearer method.
	Token string
	// Sign 是短信签名。 | Sign is a text message signature.
	Sign string
	// ProviderTemplateCode 是供应商侧的模板编码，为空则按纯文本下发。 | ProviderTemplateCode is the vendor-side template code; if empty, it will be delivered as plain text.
	ProviderTemplateCode string
	// DefaultTo 是默认手机号；当前没有用户手机号档案，配置后作为投递目标。 | DefaultTo is the default phone number; currently there is no user phone number profile, and after configuration it will be used as the delivery target.
	DefaultTo string
	// Timeout 是网络超时，默认 10 秒。 | Timeout is a network timeout, default is 10 seconds.
	Timeout time.Duration
}

// SMSAdapter 通过 HTTP 供应商接口投递短信。 | SMSAdapter delivers SMS messages through the HTTP provider interface.
type SMSAdapter struct {
	opts   SMSOptions
	now    func() time.Time
	client *http.Client
	reason string
}

// 编译期断言：SMSAdapter 实现 Adapter。 | Compile-time assertion: SMSAdapter implements the Adapter.
var _ Adapter = (*SMSAdapter)(nil)

// smsRequest 是发给供应商的请求体。 | smsRequest is the request body sent to the vendor.
type smsRequest struct {
	Phone        string `json:"phone"`
	Content      string `json:"content"`
	Sign         string `json:"sign,omitempty"`
	TemplateCode string `json:"template_code,omitempty"`
	MessageID    string `json:"message_id,omitempty"`
}

// smsResponse 是供应商响应体；code 非 0 视为投递失败。 | smsResponse is the vendor response body; a code other than 0 is considered a delivery failure.
type smsResponse struct {
	Code    *int   `json:"code"`
	Message string `json:"message"`
	Data    struct {
		MsgID string `json:"msg_id"`
	} `json:"data"`
}

// NewSMS 创建短信适配器。 | NewSMS creates a SMS adapter.
func NewSMS(opts SMSOptions, extra ...Option) *SMSAdapter {
	o := applyOptions(extra)
	opts.Endpoint = strings.TrimSpace(opts.Endpoint)
	opts.Token = strings.TrimSpace(opts.Token)
	opts.Sign = strings.TrimSpace(opts.Sign)
	opts.DefaultTo = strings.TrimSpace(opts.DefaultTo)
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultHTTPTimeout
	}
	client := o.client
	if client.Timeout <= 0 || client.Timeout == DefaultHTTPTimeout {
		client.Timeout = opts.Timeout
	}
	return &SMSAdapter{opts: opts, now: o.now, client: client, reason: smsDisabledReason(opts)}
}

// smsDisabledReason 计算短信通道不可用原因，返回空串表示可用。 | smsDisabledReason calculates the reason for SMS channel unavailability; returns an empty string indicating availability.
func smsDisabledReason(opts SMSOptions) string {
	if !opts.Enabled {
		return "NOTIFY_SMS_ENABLED 未开启"
	}
	if opts.Endpoint == "" {
		return "缺少 NOTIFY_SMS_ENDPOINT"
	}
	if opts.DefaultTo == "" {
		return "缺少 NOTIFY_SMS_DEFAULT_TO（当前无用户手机号档案）"
	}
	return ""
}

// Channel 返回渠道标识。 | Channel returns the channel identifier.
func (a *SMSAdapter) Channel() string { return ChannelSMS }

// Enabled 判断通道是否具备投递条件。 | Enabled checks whether the channel meets delivery conditions.
func (a *SMSAdapter) Enabled() bool { return a != nil && a.reason == "" }

// DisabledReason 返回未启用原因。 | DisabledReason returns the reason for being disabled.
func (a *SMSAdapter) DisabledReason() string {
	if a == nil {
		return ErrDisabled.Error()
	}
	return a.reason
}

// ResolveTarget 解析手机号。 | ResolveTarget parses the phone number.
func (a *SMSAdapter) ResolveTarget(env *Envelope) (string, error) {
	if a == nil {
		return "", ErrDisabled
	}
	if target := env.targetOrDefault(); target != "" {
		return target, nil
	}
	if a.opts.DefaultTo != "" {
		return a.opts.DefaultTo, nil
	}
	return "", ErrNoTarget
}

// Send 调用供应商接口下发一条短信。 | Send calls the supplier interface to send a text message.
func (a *SMSAdapter) Send(ctx context.Context, env *Envelope) (*Receipt, error) {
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
	content := strings.TrimSpace(env.Content)
	if content == "" {
		content = strings.TrimSpace(env.Title)
	}
	if content == "" {
		return nil, fmt.Errorf("短信内容为空（消息 %d）", env.MessageID)
	}
	payload, err := json.Marshal(smsRequest{
		Phone:        target,
		Content:      content,
		Sign:         a.opts.Sign,
		TemplateCode: a.opts.ProviderTemplateCode,
		MessageID:    formatInt(env.MessageID),
	})
	if err != nil {
		return nil, fmt.Errorf("组装短信请求失败: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, a.opts.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, a.opts.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("构造短信请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if a.opts.Token != "" {
		req.Header.Set("Authorization", "Bearer "+a.opts.Token)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用短信接口失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxProviderBody))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("短信接口返回 HTTP %d：%s", resp.StatusCode, clip(string(body), 200))
	}
	var parsed smsResponse
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Code != nil && *parsed.Code != 0 {
		return nil, fmt.Errorf("短信接口返回业务错误 code=%d：%s", *parsed.Code, clip(parsed.Message, 200))
	}
	return &Receipt{
		Target:            target,
		Provider:          "sms-http",
		ProviderMessageID: parsed.Data.MsgID,
		SentAt:            a.now(),
	}, nil
}

// clip 截断文本，用于日志与错误信息。 | clip truncates text, used for logs and error messages.
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
