// Package channel 提供通知中心的外部投递通道适配器。 | The package channel provides an external delivery channel adapter for the notification center.
//
// 设计要点： | Design points:
//  1. 每个渠道一个适配器，统一实现 Adapter 接口并通过 Registry 注册，新增渠道不改调用方； | 1. Each channel has one adapter, uniformly implements the Adapter interface, and registers through the Registry, so adding a new channel does not change the caller;
//  2. 未配置供应商凭据或总开关关闭时 Enabled() 返回 false，发送任务遇到该渠道时 | 2. Enabled() returns false when vendor credentials are not configured or the master switch is off, encountered by the sending task for this channel
//     保持消息待发（send_status 不变），绝不伪造投递成功； | Keep messages ready to be sent (send_status unchanged, never falsify successful deliveries;
//  3. 投递目标（邮箱 / 手机号 / 回调地址）由适配器解析，解析不到视为配置缺失， | 3. Delivery targets (email / phone number / callback URL) are parsed by the adapter; if parsing fails, it is considered a configuration missing.
//     同样保持待发，而不是记成投递失败消耗重试次数。 | Keep it as pending instead of recording it as a delivery failure that consumes retry attempts.
package channel

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
)

var (
	// ErrDisabled 表示通道未启用（缺供应商配置或总开关关闭），消息应保持待发。 | ErrDisabled indicates that the channel is not enabled (missing vendor configuration or main switch is off), and the message should remain pending.
	ErrDisabled = errors.New("channel: 通道未启用")
	// ErrNoTarget 表示缺少可用的投递目标，消息应保持待发。 | ErrNoTarget indicates a lack of available delivery targets, and the message should remain pending.
	ErrNoTarget = errors.New("channel: 缺少投递目标")
)

// 渠道标识，与 model 包的渠道常量保持一致。 | Channel identifier should be consistent with the channel constants in the model package.
const (
	ChannelInbox   = "INBOX"
	ChannelEmail   = "EMAIL"
	ChannelSMS     = "SMS"
	ChannelWebhook = "WEBHOOK"
)

// orderedChannels 是渠道的固定输出顺序，保证健康检查与日志顺序稳定。 | orderedChannels is the fixed output order of channels, ensuring stability in health checks and log sequence.
var orderedChannels = []string{ChannelInbox, ChannelEmail, ChannelSMS, ChannelWebhook}

// Envelope 是一次待投递通知的载荷。 | An envelope is a payload for a single pending delivery notification.
type Envelope struct {
	TenantID   int64     // 租户 ID | Tenant ID
	MessageID  int64     // 消息主键 | Message key
	Channel    string    // 渠道 | Channel
	ReceiverID int64     // 接收人用户 ID | Recipient User ID
	Target     string    // 投递目标（由 ResolveTarget 解析后填入） | Delivery target (entered after resolution by ResolveTarget)
	Title      string    // 渲染后的标题 | Rendered title
	Content    string    // 渲染后的正文 | Rendered main text
	BizType    string    // 业务类型 | Business Type
	BizID      string    // 业务主键 | Business primary key
	RetryCount int       // 已重试次数 | Retry count
	CreateTime time.Time // 消息创建时间 | Message creation time
}

// targetOrDefault 安全读取已解析的投递目标，nil 载荷返回空串。 | targetOrDefault safely reads the parsed delivery target, returning an empty string if the payload is nil.
func (e *Envelope) targetOrDefault() string {
	if e == nil {
		return ""
	}
	return strings.TrimSpace(e.Target)
}

// Receipt 是一次投递成功返回的凭据，用于写发送日志。 | A receipt is a credential returned after a successful delivery, used to write the send log.
type Receipt struct {
	Target            string    // 实际投递目标 | Actual delivery target
	Provider          string    // 供应商标识，如 smtp / sms-http / webhook-http | Supplier identifiers, such as smtp / sms-http / webhook-http
	ProviderMessageID string    // 供应商返回的消息 ID，可为空 | Message ID returned by the supplier, can be empty
	SentAt            time.Time // 投递时间 | Delivery time
}

// Adapter 是通道适配器契约。 | Adapter is the channel adapter contract.
type Adapter interface {
	// Channel 返回渠道标识。 | Channel returns the channel identifier.
	Channel() string
	// Enabled 判断通道是否具备投递条件（凭据齐备且总开关打开）。 | Enabled determines whether the channel meets the delivery conditions (credentials are complete and the main switch is on).
	Enabled() bool
	// DisabledReason 返回未启用的具体原因，启用时返回空串。 | DisabledReason returns the specific reason why it was not enabled; when enabled, it returns an empty string.
	DisabledReason() string
	// ResolveTarget 解析本条消息的投递目标。 | ResolveTarget parses the delivery target for this message.
	// 解析不到时返回 ErrNoTarget，调用方应保持消息待发。 | If parsing fails, return ErrNoTarget, and the caller should keep the message pending.
	ResolveTarget(env *Envelope) (string, error)
	// Send 执行一次投递。未启用返回 ErrDisabled，缺目标返回 ErrNoTarget。 | Send performs a single delivery. Returns ErrDisabled if not enabled, ErrNoTarget if no target is provided.
	Send(ctx context.Context, env *Envelope) (*Receipt, error)
}

// Status 描述通道当前可用性，供健康检查与运维排查使用。 | Status describes the current availability of the channel, used for health checks and maintenance troubleshooting.
type Status struct {
	Channel string `json:"channel"`
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty"`
}

// Registry 是按渠道索引的适配器集合。 | Registry is a collection of adapters indexed by channel.
type Registry struct {
	adapters map[string]Adapter
}

// NewRegistry 创建注册表；传入 nil 适配器会被忽略，重复渠道以先注册者为准。 | NewRegistry creates a registry; passing in a nil adapter will be ignored, and for duplicate channels, the first registered one takes precedence.
func NewRegistry(adapters ...Adapter) *Registry {
	reg := &Registry{adapters: make(map[string]Adapter, len(adapters))}
	for _, a := range adapters {
		if a == nil {
			continue
		}
		name := strings.ToUpper(strings.TrimSpace(a.Channel()))
		if name == "" {
			continue
		}
		if _, exist := reg.adapters[name]; exist {
			continue
		}
		reg.adapters[name] = a
	}
	return reg
}

// Get 按渠道取适配器。 | Get adapter by channel.
func (r *Registry) Get(channel string) (Adapter, bool) {
	if r == nil {
		return nil, false
	}
	a, ok := r.adapters[strings.ToUpper(strings.TrimSpace(channel))]
	return a, ok
}

// Enabled 判断指定渠道是否已启用；未注册视为未启用。 | Enabled checks whether the specified channel is enabled; Unregistered is considered unenabled.
func (r *Registry) Enabled(channel string) bool {
	a, ok := r.Get(channel)
	return ok && a.Enabled()
}

// Reason 返回指定渠道未启用的原因。 | Reason returns the reason why the specified channel is not enabled.
func (r *Registry) Reason(channel string) string {
	a, ok := r.Get(channel)
	if !ok {
		return "通道未注册适配器"
	}
	return a.DisabledReason()
}

// Statuses 按固定顺序返回全部渠道的可用性快照。 | Statuses return snapshots of availability for all channels in a fixed order.
func (r *Registry) Statuses() []Status {
	out := make([]Status, 0, len(orderedChannels))
	seen := make(map[string]struct{}, len(orderedChannels))
	appendStatus := func(name string) {
		a, ok := r.Get(name)
		if !ok {
			return
		}
		out = append(out, Status{Channel: name, Enabled: a.Enabled(), Reason: a.DisabledReason()})
		seen[name] = struct{}{}
	}
	for _, name := range orderedChannels {
		appendStatus(name)
	}
	// 注册了但不在固定顺序里的自定义渠道，按字母序追加，避免漏报。 | Custom channels that are registered but not in a fixed order will be appended in alphabetical order to avoid missing reports.
	rest := make([]string, 0, len(r.adapters))
	for name := range r.adapters {
		if _, ok := seen[name]; !ok {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		appendStatus(name)
	}
	return out
}

// Resolve 解析投递目标并按需回填 env.Target，供 dispatcher 与日志复用。 | Resolve: Parses the delivery target and backfills env. Target as needed, allowing dispatchers to reuse with logs.
func Resolve(a Adapter, env *Envelope) (string, error) {
	if a == nil {
		return "", ErrDisabled
	}
	if !a.Enabled() {
		return "", ErrDisabled
	}
	if env == nil {
		return "", ErrNoTarget
	}
	if target := strings.TrimSpace(env.Target); target != "" {
		return target, nil
	}
	target, err := a.ResolveTarget(env)
	if err != nil {
		return "", err
	}
	env.Target = target
	return target, nil
}
