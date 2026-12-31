package channel

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// SMTP 安全模式。 | SMTP security mode.
const (
	// SMTPSecurityStartTLS 明文连接后通过 STARTTLS 升级（常见 587 端口）。 | SMTPSecurityStartTLS upgrades a plaintext connection via STARTTLS (commonly port 587).
	SMTPSecurityStartTLS = "starttls"
	// SMTPSecurityTLS 建立连接即 TLS（常见 465 端口）。 | SMTPSecurityTLS establishes a connection using TLS (commonly on port 465).
	SMTPSecurityTLS = "tls"
	// SMTPSecurityNone 不加密，仅用于本地调试服务器。 | SMTPSecurityNone is not encrypted and is only used for local debugging of servers.
	SMTPSecurityNone = "none"
)

// EmailOptions 是邮件通道配置。 | EmailOptions is the mail channel configuration.
// 未提供 Host / From / 凭据时通道视为未启用，消息保持待发。 | If Host / From / credentials are not provided, the channel is considered disabled and messages remain pending.
type EmailOptions struct {
	// Enabled 是总开关，关闭时即使配置齐全也不投递。 | Enabled is the master switch; when it is turned off, delivery will not occur even if the configuration is complete.
	Enabled bool
	// Host 是 SMTP 服务器地址。 | Host is the SMTP server address.
	Host string
	// Port 是 SMTP 端口，默认 587。 | Port is the SMTP port, default 587.
	Port int
	// Username 是 SMTP 登录名，为空表示匿名投递。 | Username is the SMTP login name; leaving it blank indicates anonymous delivery.
	Username string
	// Password 是 SMTP 登录密码（或授权码）。 | Password is the SMTP login password (or authorization code).
	Password string
	// From 是发件人地址（带或不带显示名）。 | From is the sender address (with or without display name).
	From string
	// DefaultTo 是默认收件人；当前没有用户邮箱档案，配置后作为投递目标。 | DefaultTo is the default recipient; if no user email profile exists, it will be used as the delivery target when configured.
	DefaultTo string
	// Security 是安全模式，取值 starttls / tls / none，默认 starttls。 | Security is the security mode, with values starttls / tls / none, default is starttls.
	Security string
	// Timeout 是网络超时，默认 10 秒。 | Timeout is a network timeout, default is 10 seconds.
	Timeout time.Duration
}

// EmailAdapter 通过 SMTP 投递邮件。 | EmailAdapter delivers mail via SMTP.
type EmailAdapter struct {
	opts   EmailOptions
	now    func() time.Time
	reason string
}

// 编译期断言：EmailAdapter 实现 Adapter。 | Compile-time assertion: EmailAdapter implements Adapter.
var _ Adapter = (*EmailAdapter)(nil)

// NewEmail 创建邮件适配器。 | NewEmail creates an email adapter.
func NewEmail(opts EmailOptions, extra ...Option) *EmailAdapter {
	o := applyOptions(extra)
	if opts.Port <= 0 {
		opts.Port = 587
	}
	opts.Host = strings.TrimSpace(opts.Host)
	opts.From = strings.TrimSpace(opts.From)
	opts.Username = strings.TrimSpace(opts.Username)
	opts.DefaultTo = strings.TrimSpace(opts.DefaultTo)
	switch strings.ToLower(strings.TrimSpace(opts.Security)) {
	case SMTPSecurityTLS:
		opts.Security = SMTPSecurityTLS
	case SMTPSecurityNone:
		opts.Security = SMTPSecurityNone
	default:
		opts.Security = SMTPSecurityStartTLS
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultHTTPTimeout
	}
	return &EmailAdapter{opts: opts, now: o.now, reason: emailDisabledReason(opts)}
}

// emailDisabledReason 计算邮件通道不可用原因，返回空串表示可用。 | emailDisabledReason calculates the reason why the email channel is unavailable; returning an empty string indicates it is available.
func emailDisabledReason(opts EmailOptions) string {
	if !opts.Enabled {
		return "NOTIFY_EMAIL_ENABLED 未开启"
	}
	if opts.Host == "" {
		return "缺少 NOTIFY_EMAIL_HOST"
	}
	if opts.From == "" {
		return "缺少 NOTIFY_EMAIL_FROM"
	}
	if opts.Username != "" && opts.Password == "" {
		return "缺少 NOTIFY_EMAIL_PASSWORD"
	}
	if opts.DefaultTo == "" {
		return "缺少 NOTIFY_EMAIL_DEFAULT_TO（当前无用户邮箱档案）"
	}
	return ""
}

// Channel 返回渠道标识。 | Channel returns the channel identifier.
func (a *EmailAdapter) Channel() string { return ChannelEmail }

// Enabled 判断通道是否具备投递条件。 | Enabled checks whether the channel meets delivery conditions.
func (a *EmailAdapter) Enabled() bool { return a != nil && a.reason == "" }

// DisabledReason 返回未启用原因。 | DisabledReason returns the reason for being disabled.
func (a *EmailAdapter) DisabledReason() string {
	if a == nil {
		return ErrDisabled.Error()
	}
	return a.reason
}

// ResolveTarget 解析收件人。 | ResolveTarget parses the recipient.
func (a *EmailAdapter) ResolveTarget(env *Envelope) (string, error) {
	if a == nil {
		return "", ErrDisabled
	}
	if target := strings.TrimSpace(env.targetOrDefault()); target != "" {
		return target, nil
	}
	if a.opts.DefaultTo != "" {
		return a.opts.DefaultTo, nil
	}
	return "", ErrNoTarget
}

// Send 通过 SMTP 投递一封纯文本邮件。 | Send a plain text email via SMTP.
func (a *EmailAdapter) Send(ctx context.Context, env *Envelope) (*Receipt, error) {
	if !a.Enabled() {
		return nil, fmt.Errorf("%w: %s", ErrDisabled, a.DisabledReason())
	}
	target, err := Resolve(a, env)
	if err != nil {
		return nil, err
	}
	msg, err := a.buildMessage(env, target)
	if err != nil {
		return nil, err
	}
	if err := a.deliver(ctx, target, msg); err != nil {
		return nil, fmt.Errorf("smtp 投递失败: %w", err)
	}
	return &Receipt{
		Target:   target,
		Provider: "smtp",
		SentAt:   a.now(),
	}, nil
}

// buildMessage 构造 RFC 5322 纯文本邮件（主题与正文按 UTF-8 Base64 编码）。 | buildMessage constructs RFC 5322 plain text emails (subject and body encoded in UTF-8 Base64).
func (a *EmailAdapter) buildMessage(env *Envelope, to string) ([]byte, error) {
	if env == nil {
		return nil, errors.New("邮件载荷为空")
	}
	subject := strings.TrimSpace(env.Title)
	if subject == "" {
		subject = "平台通知"
	}
	body := env.Content
	if strings.TrimSpace(body) == "" {
		body = subject
	}
	var b strings.Builder
	b.WriteString("From: " + a.opts.From + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + a.now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n")
	if env.MessageID > 0 {
		b.WriteString("X-Platform-Message-Id: " + formatInt(env.MessageID) + "\r\n")
	}
	if strings.TrimSpace(env.BizType) != "" {
		b.WriteString("X-Platform-Biz-Type: " + strings.TrimSpace(env.BizType) + "\r\n")
	}
	b.WriteString("\r\n")
	b.WriteString(base64.StdEncoding.EncodeToString([]byte(body)))
	b.WriteString("\r\n")
	return []byte(b.String()), nil
}

// deliver 建立 SMTP 会话并投递。 | deliver establishes an SMTP session and delivers messages.
func (a *EmailAdapter) deliver(ctx context.Context, to string, msg []byte) error {
	client, closeFn, err := a.dial(ctx)
	if err != nil {
		return err
	}
	defer closeFn()

	if a.opts.Username != "" && a.opts.Password != "" {
		if err := client.Auth(smtp.PlainAuth("", a.opts.Username, a.opts.Password, a.opts.Host)); err != nil {
			_ = client.Close()
			return fmt.Errorf("SMTP 认证失败: %w", err)
		}
	}
	if err := client.Mail(extractAddress(a.opts.From)); err != nil {
		_ = client.Close()
		return fmt.Errorf("设置发件人失败: %w", err)
	}
	if err := client.Rcpt(extractAddress(to)); err != nil {
		_ = client.Close()
		return fmt.Errorf("设置收件人失败: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		_ = client.Close()
		return fmt.Errorf("开始写入正文失败: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		_ = client.Close()
		return fmt.Errorf("写入正文失败: %w", err)
	}
	if err := w.Close(); err != nil {
		_ = client.Close()
		return fmt.Errorf("结束正文写入失败: %w", err)
	}
	if err := client.Quit(); err != nil && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("结束 SMTP 会话失败: %w", err)
	}
	return nil
}

// dial 按安全模式建立 SMTP 客户端。 | dial establishes an SMTP client in safe mode.
func (a *EmailAdapter) dial(ctx context.Context) (*smtp.Client, func(), error) {
	addr := net.JoinHostPort(a.opts.Host, strconv.Itoa(a.opts.Port))
	dialer := &net.Dialer{Timeout: a.opts.Timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, fmt.Errorf("连接 SMTP 服务器失败: %w", err)
	}
	// 为后续读写设置截止时间，避免无 ctx 控制的 SMTP 调用悬挂。 | Set a deadline for subsequent reads and writes to avoid hanging SMTP calls without ctx control.
	if err := conn.SetDeadline(time.Now().Add(a.opts.Timeout)); err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("设置网络超时失败: %w", err)
	}
	closeFn := func() { _ = conn.Close() }

	if a.opts.Security == SMTPSecurityTLS {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: a.opts.Host, MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			closeFn()
			return nil, nil, fmt.Errorf("TLS 握手失败: %w", err)
		}
		client, err := smtp.NewClient(tlsConn, a.opts.Host)
		if err != nil {
			closeFn()
			return nil, nil, fmt.Errorf("创建 SMTP 客户端失败: %w", err)
		}
		return client, closeFn, nil
	}

	client, err := smtp.NewClient(conn, a.opts.Host)
	if err != nil {
		closeFn()
		return nil, nil, fmt.Errorf("创建 SMTP 客户端失败: %w", err)
	}
	if a.opts.Security == SMTPSecurityStartTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: a.opts.Host, MinVersion: tls.VersionTLS12}); err != nil {
				_ = client.Close()
				return nil, nil, fmt.Errorf("STARTTLS 升级失败: %w", err)
			}
		}
	}
	return client, closeFn, nil
}

// extractAddress 从 "显示名 <mail@example.com>" 中取出纯地址。 | extractAddress extracts a pure address from the "Display Name <mail@example.com>".
func extractAddress(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.LastIndex(v, "<"); i >= 0 {
		if j := strings.Index(v[i:], ">"); j > 0 {
			return strings.TrimSpace(v[i+1 : i+j])
		}
	}
	return v
}
