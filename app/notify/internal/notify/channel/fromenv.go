package channel

import (
	"time"

	"platform/pkg/config"
)

// 邮件通道环境变量。 | Mail channel environment variables.
const (
	EnvEmailEnabled   = "NOTIFY_EMAIL_ENABLED"
	EnvEmailHost      = "NOTIFY_EMAIL_HOST"
	EnvEmailPort      = "NOTIFY_EMAIL_PORT"
	EnvEmailUsername  = "NOTIFY_EMAIL_USERNAME"
	EnvEmailPassword  = "NOTIFY_EMAIL_PASSWORD"
	EnvEmailFrom      = "NOTIFY_EMAIL_FROM"
	EnvEmailDefaultTo = "NOTIFY_EMAIL_DEFAULT_TO"
	EnvEmailSecurity  = "NOTIFY_EMAIL_SECURITY"
	EnvEmailTimeout   = "NOTIFY_EMAIL_TIMEOUT_SECONDS"
)

// 短信通道环境变量。 | SMS channel environment variables.
const (
	EnvSMSEnabled      = "NOTIFY_SMS_ENABLED"
	EnvSMSEndpoint     = "NOTIFY_SMS_ENDPOINT"
	EnvSMSToken        = "NOTIFY_SMS_TOKEN"
	EnvSMSSign         = "NOTIFY_SMS_SIGN"
	EnvSMSTemplateCode = "NOTIFY_SMS_TEMPLATE_CODE"
	EnvSMSDefaultTo    = "NOTIFY_SMS_DEFAULT_TO"
	EnvSMSTimeout      = "NOTIFY_SMS_TIMEOUT_SECONDS"
)

// Webhook 通道环境变量。 | Webhook channel environment variables.
const (
	EnvWebhookEnabled    = "NOTIFY_WEBHOOK_ENABLED"
	EnvWebhookDefaultURL = "NOTIFY_WEBHOOK_DEFAULT_URL"
	EnvWebhookToken      = "NOTIFY_WEBHOOK_TOKEN"
	EnvWebhookTimeout    = "NOTIFY_WEBHOOK_TIMEOUT_SECONDS"
)

// FromEnv 按环境变量装配通道注册表。 | FromEnv assembles the channel registry by environment variable.
// 三个外部通道默认全部关闭：默认配置下消息保持待发，不会伪造投递成功。 | All three external channels are disabled by default: under default configuration, messages remain pending and delivery success is not simulated.
func FromEnv(opts ...Option) *Registry {
	return NewRegistry(
		NewInbox(opts...),
		NewEmail(emailFromEnv(), opts...),
		NewSMS(smsFromEnv(), opts...),
		NewWebhook(webhookFromEnv(), opts...),
	)
}

// emailFromEnv 读取邮件通道配置。 | emailFromEnv reads the email channel configuration.
func emailFromEnv() EmailOptions {
	return EmailOptions{
		Enabled:   config.BoolEnv(EnvEmailEnabled, false),
		Host:      config.StringEnv(EnvEmailHost, ""),
		Port:      config.IntEnv(EnvEmailPort, 587),
		Username:  config.StringEnv(EnvEmailUsername, ""),
		Password:  config.StringEnv(EnvEmailPassword, ""),
		From:      config.StringEnv(EnvEmailFrom, ""),
		DefaultTo: config.StringEnv(EnvEmailDefaultTo, ""),
		Security:  config.StringEnv(EnvEmailSecurity, SMTPSecurityStartTLS),
		Timeout:   secondsEnv(EnvEmailTimeout, 10),
	}
}

// smsFromEnv 读取短信通道配置。 | smsFromEnv reads the SMS channel configuration.
func smsFromEnv() SMSOptions {
	return SMSOptions{
		Enabled:              config.BoolEnv(EnvSMSEnabled, false),
		Endpoint:             config.StringEnv(EnvSMSEndpoint, ""),
		Token:                config.StringEnv(EnvSMSToken, ""),
		Sign:                 config.StringEnv(EnvSMSSign, ""),
		ProviderTemplateCode: config.StringEnv(EnvSMSTemplateCode, ""),
		DefaultTo:            config.StringEnv(EnvSMSDefaultTo, ""),
		Timeout:              secondsEnv(EnvSMSTimeout, 10),
	}
}

// secondsEnv 读取以秒为单位的环境变量并转为时长，与其它服务的 *_SECONDS 口径一致。 | secondsEnv reads environment variables in seconds and converts them to duration, consistent with the *_SECONDS caliber of other services.
func secondsEnv(key string, defSeconds int) time.Duration {
	secs := config.IntEnv(key, defSeconds)
	if secs <= 0 {
		secs = defSeconds
	}
	return time.Duration(secs) * time.Second
}

// webhookFromEnv 读取 Webhook 通道配置。 | webhookFromEnv reads the Webhook channel configuration.
func webhookFromEnv() WebhookOptions {
	return WebhookOptions{
		Enabled:    config.BoolEnv(EnvWebhookEnabled, false),
		DefaultURL: config.StringEnv(EnvWebhookDefaultURL, ""),
		Token:      config.StringEnv(EnvWebhookToken, ""),
		Timeout:    secondsEnv(EnvWebhookTimeout, 10),
	}
}
