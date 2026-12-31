package channel

import (
	"context"
	"time"
)

// InboxAdapter 是站内信通道。 | InboxAdapter is the in-site messaging channel.
// 站内信落库即视为送达，因此始终启用，也不参与待发队列扫描； | Internal messages are considered delivered once stored, so they are always enabled and do not participate in pending queue scans;
// 保留适配器实现是为了让渠道集合完整、状态可查。 | The retention adapter implementation is intended to ensure the channel collection is complete and state-traceable.
type InboxAdapter struct {
	now func() time.Time
}

// 编译期断言：InboxAdapter 实现 Adapter。 | Compile-time assertion: InboxAdapter implements Adapter.
var _ Adapter = (*InboxAdapter)(nil)

// NewInbox 创建站内信适配器。 | NewInbox creates an in-site message adapter.
func NewInbox(opts ...Option) *InboxAdapter {
	o := applyOptions(opts)
	return &InboxAdapter{now: o.now}
}

// Channel 返回渠道标识。 | Channel returns the channel identifier.
func (a *InboxAdapter) Channel() string { return ChannelInbox }

// Enabled 站内信不需要外部凭据，恒为启用。 | Enabled internal messages do not require external credentials and are always enabled.
func (a *InboxAdapter) Enabled() bool { return true }

// DisabledReason 站内信始终可用。 | DisabledReason internal message is always available.
func (a *InboxAdapter) DisabledReason() string { return "" }

// ResolveTarget 站内信的投递目标就是接收人自身。 | ResolveTarget for internal messages is the recipient itself.
func (a *InboxAdapter) ResolveTarget(env *Envelope) (string, error) {
	if env == nil || env.ReceiverID <= 0 {
		return "", ErrNoTarget
	}
	return "user:" + formatInt(env.ReceiverID), nil
}

// Send 站内信在落库时已置为成功，此处只返回凭据。 | Sending an internal message has already been marked as successful when stored in the database; here, only the credential is returned.
func (a *InboxAdapter) Send(_ context.Context, env *Envelope) (*Receipt, error) {
	target, err := a.ResolveTarget(env)
	if err != nil {
		return nil, err
	}
	sentAt := time.Time{}
	if a.now != nil {
		sentAt = a.now()
	}
	return &Receipt{Target: target, Provider: "inbox", SentAt: sentAt}, nil
}
