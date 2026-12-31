// Package service 实现通知中心的应用服务：模板管理、消息发送、我的消息与流程事件消费。 | Package service implements the notification center's application services: template management, message sending, my messages, and process event consumption.
package service

import (
	"errors"
	"time"

	"platform/app/notify/internal/notify/channel"
	"platform/app/notify/internal/notify/repo"
	"platform/pkg/authx"
	"platform/pkg/mqx"
)

// 默认参数。 | Default parameters.
const (
	// DefaultTokenTTL 是验签用默认令牌有效期。 | DefaultTokenTTL is the default token validity period for signature verification.
	DefaultTokenTTL = 2 * time.Hour
	// DefaultEventReceiver 是流程事件缺少接收人时的兜底接收人（默认租户管理员）。 | DefaultEventReceiver is the fallback recipient for process events when there is no receiver (the default tenant administrator).
	DefaultEventReceiver int64 = 1
	// DefaultConsumerGroup 是事件消费默认消费组。 | DefaultConsumerGroup is the default consumer group for event consumption.
	DefaultConsumerGroup = "platform-notify"
	// DefaultTaskConsumerGroup 是待办事件消费默认消费组，与终态事件分组隔离，避免分区被抢占。 | DefaultTaskConsumerGroup is the default consumer group for pending event consumption, isolated from the terminal event groups to avoid partition preemption.
	DefaultTaskConsumerGroup = "platform-notify-task"
)

// 事件主题：按命名口径 <prefix>.<域>.<事件>.v1 由 mqx.TopicFor 拼装（域与 app/ 目录同名）。 | Event Theme: According to the naming convention <prefix>.<domain>.<event>.v1, assembled by mqx.TopicFor (the domain is the same as the app/ directory).
var (
	// TopicProcessFinished 是订阅的流程终态事件。 | TopicProcessFinished is the terminal event of the subscribed process.
	TopicProcessFinished = mqx.TopicFor("workflow.process.completed.v1")
	// TopicTaskCreated 是订阅的待办创建事件（与 workflow model.TopicTaskCreated 保持一致）。 | TopicTaskCreated is a subscribed to-do creation event (consistent with workflow model. TopicTaskCreated).
	TopicTaskCreated = mqx.TopicFor("workflow.task.created.v1")
)

// Options 是服务装配参数。 | Options are service assembly parameters.
type Options struct {
	TokenIssuer          string
	TokenSecret          string
	TokenTTL             time.Duration
	Now                  func() time.Time
	EventDefaultReceiver int64
	// Channels 是外部通道注册表；为空时只注册站内信通道，外部渠道消息保持待发。 | Channels is the external channel registry; if empty, only internal message channels are registered, and messages for external channels remain pending.
	Channels *channel.Registry
}

// Service 是通知中心应用服务。 | Service is the notification center application service.
type Service struct {
	repo *repo.Repo
	auth *authx.Authenticator
	now  func() time.Time
	// defaultReceiver 用于流程事件缺少接收人时的兜底投递。 | defaultReceiver is used as a backup drop when a process event lacks a receiver.
	defaultReceiver int64
	// channels 是外部通道注册表，发送时用于判断渠道可用性与解析投递目标。 | channels is the external channel registry, used to check channel availability and parse delivery targets when sending.
	channels *channel.Registry
}

// New 创建应用服务。 | New creates an application service.
func New(opts Options, r *repo.Repo) (*Service, error) {
	if r == nil {
		return nil, errors.New("notify: 仓储不能为空")
	}
	if opts.TokenSecret == "" {
		return nil, errors.New("notify: 缺少令牌密钥")
	}
	issuer := opts.TokenIssuer
	if issuer == "" {
		issuer = "platform"
	}
	ttl := opts.TokenTTL
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	receiver := opts.EventDefaultReceiver
	if receiver <= 0 {
		receiver = DefaultEventReceiver
	}
	auth, err := authx.NewAuthenticator(opts.TokenSecret, issuer, authx.WithTokenTTL(ttl))
	if err != nil {
		return nil, err
	}
	channels := opts.Channels
	if channels == nil {
		channels = channel.NewRegistry(channel.NewInbox())
	}
	return &Service{repo: r, auth: auth, now: now, defaultReceiver: receiver, channels: channels}, nil
}

// Authenticator 返回鉴权器，供 HTTP 层挂载中间件。 | Authenticator returns an authenticator for the HTTP layer to mount middleware.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// ChannelStatuses 返回各通道的可用性快照，供健康检查与运维排查使用。 | ChannelStatuses returns a snapshot of the availability of each channel for health checks and operational troubleshooting.
func (s *Service) ChannelStatuses() []channel.Status {
	if s.channels == nil {
		return nil
	}
	return s.channels.Statuses()
}
