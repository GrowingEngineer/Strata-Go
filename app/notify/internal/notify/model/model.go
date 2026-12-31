// Package model 定义通知中心的领域模型，对应 platform_notify 库的 notify_* 表。 | Package model defines the domain model of the notification center, corresponding to the notify_* tables in the platform_notify library.
package model

import "time"

// 通知渠道，与 notify_template.channel 取值保持一致。 | Notification channel, consistent with the value of notify_template.channel.
const (
	ChannelInbox   = "INBOX"   // 站内信，落库即送达 | Internal message, delivered as soon as stored
	ChannelEmail   = "EMAIL"   // 邮件，需要外部通道 | Email requires an external channel.
	ChannelSMS     = "SMS"     // 短信，需要外部通道 | SMS requires an external channel.
	ChannelWebhook = "WEBHOOK" // Webhook 回调，需要外部通道 | Webhook callback requires an external channel
)

// Channels 返回全部合法渠道，供参数校验与文档输出使用。 | Channels returns all valid channels for parameter validation and documentation output.
func Channels() []string {
	return []string{ChannelInbox, ChannelEmail, ChannelSMS, ChannelWebhook}
}

// IsValidChannel 判断渠道是否合法。 | IsValidChannel determines whether the channel is valid.
func IsValidChannel(channel string) bool {
	switch channel {
	case ChannelInbox, ChannelEmail, ChannelSMS, ChannelWebhook:
		return true
	default:
		return false
	}
}

// 消息阅读状态，对应 notify_message.status。 | Message read status, corresponds to notify_message.status.
const (
	StatusUnread int8 = 0 // 未读 | Unread
	StatusRead   int8 = 1 // 已读 | Read
)

// 消息发送状态，对应 notify_message.send_status。 | Message sending status corresponds to notify_message.send_status.
const (
	SendStatusPending int8 = 0 // 待发 | Pending
	SendStatusSuccess int8 = 1 // 发送成功 | Sent successfully
	SendStatusFailed  int8 = 2 // 发送失败 | Failed to send
)

// 发送日志结果，对应 notify_send_log.result。 | Send log results correspond to notify_send_log.result.
const (
	SendLogPending int8 = 0 // 待发占位 | Pending placeholder.
	SendLogSuccess int8 = 1 // 成功 | Success
	SendLogFailed  int8 = 2 // 失败 | Failure
)

// Template 是通知模板，对应 notify_template。 | Template is the notification template, corresponding to notify_template.
type Template struct {
	ID           int64     `json:"id"`
	TenantID     int64     `json:"tenant_id"`
	TemplateCode string    `json:"template_code"`
	TemplateName string    `json:"template_name"`
	Channel      string    `json:"channel"`
	TitleTpl     string    `json:"title_tpl"`
	ContentTpl   string    `json:"content_tpl"`
	Enabled      bool      `json:"enabled"`
	CreateTime   time.Time `json:"create_time"`
	UpdateTime   time.Time `json:"update_time"`
}

// Message 是通知消息，对应 notify_message。 | Message is a notification message, corresponds to notify_message.
type Message struct {
	ID           int64      `json:"id"`
	TenantID     int64      `json:"tenant_id"`
	TemplateCode string     `json:"template_code"`
	Channel      string     `json:"channel"`
	ReceiverID   int64      `json:"receiver_id"`
	Title        string     `json:"title"`
	Content      string     `json:"content"`
	BizType      string     `json:"biz_type"`
	BizID        string     `json:"biz_id"`
	Status       int8       `json:"status"`
	SendStatus   int8       `json:"send_status"`
	RetryCount   int        `json:"retry_count"`
	CreateTime   time.Time  `json:"create_time"`
	ReadTime     *time.Time `json:"read_time,omitempty"`
	SendTime     *time.Time `json:"send_time,omitempty"`
}

// SendLog 是发送日志，对应 notify_send_log。 | SendLog is sending logs, corresponding to notify_send_log.
type SendLog struct {
	ID         int64     `json:"id"`
	TenantID   int64     `json:"tenant_id"`
	MessageID  int64     `json:"message_id"`
	Channel    string    `json:"channel"`
	Target     string    `json:"target"`
	Result     int8      `json:"result"`
	ErrorMsg   string    `json:"error_msg"`
	CreateTime time.Time `json:"create_time"`
}
