package channel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fixedNow 是测试用固定时钟。 | fixedNow is a fixed clock used for testing.
func fixedNow() time.Time { return time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC) }

// TestRegistryStatuses 校验注册表的渠道登记与可用性快照。 | TestRegistryStatuses checks the registry's channel registration and availability snapshot.
func TestRegistryStatuses(t *testing.T) {
	reg := NewRegistry(
		NewInbox(),
		NewEmail(EmailOptions{Enabled: false}),
		NewSMS(SMSOptions{Enabled: false}),
		NewWebhook(WebhookOptions{Enabled: true, DefaultURL: "https://example.com/hook"}),
	)
	got := reg.Statuses()
	if len(got) != 4 {
		t.Fatalf("渠道数量 = %d, 期望 4", len(got))
	}
	wantOrder := []string{ChannelInbox, ChannelEmail, ChannelSMS, ChannelWebhook}
	for i, want := range wantOrder {
		if got[i].Channel != want {
			t.Errorf("第 %d 个渠道 = %s, 期望 %s", i, got[i].Channel, want)
		}
	}
	if !got[0].Enabled {
		t.Error("INBOX 应恒为启用")
	}
	if got[1].Enabled {
		t.Error("未配置凭据的 EMAIL 不应启用")
	}
	if !got[3].Enabled || got[3].Reason != "" {
		t.Errorf("已配置 URL 的 WEBHOOK 应启用且无原因，实际 enabled=%v reason=%q", got[3].Enabled, got[3].Reason)
	}
	if reg.Enabled(ChannelSMS) {
		t.Error("未配置的 SMS 不应启用")
	}
	if reason := reg.Reason(ChannelEmail); !strings.Contains(reason, "NOTIFY_EMAIL_ENABLED") {
		t.Errorf("EMAIL 未启用原因 = %q, 期望包含开关名", reason)
	}
	if _, ok := reg.Get("unknown"); ok {
		t.Error("未注册渠道不应命中")
	}
	if reason := reg.Reason("unknown"); reason != "通道未注册适配器" {
		t.Errorf("未注册渠道原因 = %q", reason)
	}
}

// TestEmailDisabledWithoutCredentials 校验缺少凭据时通道不启用且不投递。 | TestEmailDisabledWithoutCredentials Verifies that the channel is not enabled and nothing is delivered when credentials are missing.
func TestEmailDisabledWithoutCredentials(t *testing.T) {
	cases := []struct {
		name string
		opts EmailOptions
		want string
	}{
		{"开关关闭", EmailOptions{Enabled: false, Host: "smtp.example.com", From: "a@b.com", DefaultTo: "c@d.com"}, "NOTIFY_EMAIL_ENABLED"},
		{"缺 Host", EmailOptions{Enabled: true, From: "a@b.com", DefaultTo: "c@d.com"}, "NOTIFY_EMAIL_HOST"},
		{"缺 From", EmailOptions{Enabled: true, Host: "smtp.example.com", DefaultTo: "c@d.com"}, "NOTIFY_EMAIL_FROM"},
		{"缺密码", EmailOptions{Enabled: true, Host: "smtp.example.com", From: "a@b.com", Username: "u", DefaultTo: "c@d.com"}, "NOTIFY_EMAIL_PASSWORD"},
		{"缺收件人", EmailOptions{Enabled: true, Host: "smtp.example.com", From: "a@b.com"}, "NOTIFY_EMAIL_DEFAULT_TO"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := NewEmail(tc.opts)
			if a.Enabled() {
				t.Fatal("期望通道未启用")
			}
			if !strings.Contains(a.DisabledReason(), tc.want) {
				t.Errorf("未启用原因 = %q, 期望包含 %q", a.DisabledReason(), tc.want)
			}
			if _, err := a.Send(context.Background(), &Envelope{MessageID: 1}); !errors.Is(err, ErrDisabled) {
				t.Errorf("Send 错误 = %v, 期望 ErrDisabled", err)
			}
		})
	}
}

// TestEmailEnabledAndMessage 校验凭据齐备时启用，并正确构造 MIME 报文。 | TestEmailEnabledAndMessage is enabled when all credentials are validated and properly constructs MIME packets.
func TestEmailEnabledAndMessage(t *testing.T) {
	a := NewEmail(EmailOptions{
		Enabled:   true,
		Host:      "smtp.example.com",
		From:      "平台 <no-reply@example.com>",
		DefaultTo: "ops@example.com",
	}, WithNow(fixedNow))
	if !a.Enabled() {
		t.Fatalf("期望通道启用，原因=%q", a.DisabledReason())
	}
	target, err := Resolve(a, &Envelope{MessageID: 9, ReceiverID: 7})
	if err != nil || target != "ops@example.com" {
		t.Fatalf("解析目标 = %q, err = %v", target, err)
	}
	msg, err := a.buildMessage(&Envelope{MessageID: 9, Title: "审批提醒", Content: "请处理", BizType: "OA"}, target)
	if err != nil {
		t.Fatalf("构造报文失败: %v", err)
	}
	text := string(msg)
	if !strings.HasPrefix(text, "From: 平台 <no-reply@example.com>") {
		t.Errorf("报文缺少发件人：%s", text)
	}
	if !strings.Contains(text, "Subject: ") || !strings.Contains(text, "Content-Transfer-Encoding: base64") {
		t.Errorf("报文头不完整：%s", text)
	}
	body := text[strings.LastIndex(text, "\r\n\r\n")+4:]
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(body))
	if err != nil {
		t.Fatalf("正文不是合法 base64: %v", err)
	}
	if string(decoded) != "请处理" {
		t.Errorf("正文 = %q, 期望 请处理", string(decoded))
	}
	if extractAddress("平台 <no-reply@example.com>") != "no-reply@example.com" {
		t.Error("发件人地址提取错误")
	}
}

// TestWebhookSend 校验 Webhook 投递的成功与失败分支。 | TestWebhookSend checks the success and failure branches of Webhook delivery.
func TestWebhookSend(t *testing.T) {
	var received webhookPayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer token-1" {
			t.Errorf("Authorization = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("解析请求体失败: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	a := NewWebhook(WebhookOptions{
		Enabled:    true,
		DefaultURL: server.URL,
		Token:      "token-1",
	}, WithNow(fixedNow))
	receipt, err := a.Send(context.Background(), &Envelope{
		TenantID: 1, MessageID: 88, Channel: ChannelWebhook, ReceiverID: 5,
		Title: "标题", Content: "正文", BizType: "OA", BizID: "42",
	})
	if err != nil {
		t.Fatalf("Webhook 投递失败: %v", err)
	}
	if receipt.Provider != "webhook-http" || receipt.Target != server.URL {
		t.Errorf("凭据 = %+v", receipt)
	}
	if received.Event != EventNotifyMessage || received.MessageID != 88 || received.BizID != "42" {
		t.Errorf("接收到的载荷 = %+v", received)
	}
	if !receipt.SentAt.Equal(fixedNow()) {
		t.Errorf("投递时间 = %v", receipt.SentAt)
	}

	bad := NewWebhook(WebhookOptions{Enabled: true, DefaultURL: server.URL + "/missing"})
	_ = bad
	failServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream down"))
	}))
	defer failServer.Close()
	failAdapter := NewWebhook(WebhookOptions{Enabled: true, DefaultURL: failServer.URL})
	if _, err := failAdapter.Send(context.Background(), &Envelope{MessageID: 1}); err == nil {
		t.Fatal("期望投递失败")
	} else if !strings.Contains(err.Error(), "502") {
		t.Errorf("错误信息 = %v, 期望包含状态码", err)
	}
}

// TestWebhookDisabled 校验未启用时返回 ErrDisabled 而不是伪造成功。 | When TestWebhookDisabled verification is not enabled, it returns ErrDisabled instead of faking success.
func TestWebhookDisabled(t *testing.T) {
	a := NewWebhook(WebhookOptions{Enabled: false, DefaultURL: "https://example.com/hook"})
	if _, err := a.Send(context.Background(), &Envelope{MessageID: 1}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("Send 错误 = %v, 期望 ErrDisabled", err)
	}
	if a.Enabled() {
		t.Fatal("期望通道未启用")
	}
	// 启用但缺 URL 时同样不可投递。 | Delivery is also not possible when enabled but the URL is missing.
	b := NewWebhook(WebhookOptions{Enabled: true})
	if b.Enabled() || !strings.Contains(b.DisabledReason(), "NOTIFY_WEBHOOK_DEFAULT_URL") {
		t.Errorf("缺 URL 时 enabled=%v reason=%q", b.Enabled(), b.DisabledReason())
	}
}

// TestSMSSend 校验短信投递的成功、业务码失败与缺目标分支。 | TestSMSSend verifies the success of SMS delivery, business code failures, and missing target branches.
func TestSMSSend(t *testing.T) {
	var body smsRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("解析请求体失败: %v", err)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"msg_id":"m-1"}}`))
	}))
	defer server.Close()

	a := NewSMS(SMSOptions{
		Enabled:   true,
		Endpoint:  server.URL,
		Sign:      "平台",
		DefaultTo: "13800000000",
	}, WithNow(fixedNow))
	receipt, err := a.Send(context.Background(), &Envelope{MessageID: 3, Title: "提醒", Content: "内容"})
	if err != nil {
		t.Fatalf("短信投递失败: %v", err)
	}
	if body.Phone != "13800000000" || body.Content != "内容" || body.Sign != "平台" {
		t.Errorf("请求体 = %+v", body)
	}
	if receipt.ProviderMessageID != "m-1" {
		t.Errorf("供应商消息 ID = %q", receipt.ProviderMessageID)
	}

	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":1001,"message":"余额不足"}`))
	}))
	defer errServer.Close()
	bad := NewSMS(SMSOptions{Enabled: true, Endpoint: errServer.URL, DefaultTo: "13800000000"})
	if _, err := bad.Send(context.Background(), &Envelope{MessageID: 4, Content: "x"}); err == nil {
		t.Fatal("期望业务码失败")
	} else if !strings.Contains(err.Error(), "1001") {
		t.Errorf("错误信息 = %v", err)
	}

	noTarget := NewSMS(SMSOptions{Enabled: true, Endpoint: server.URL})
	if noTarget.Enabled() {
		t.Fatal("缺 DefaultTo 时不应启用")
	}
}

// TestResolveNoTarget 校验启用但无法解析目标时返回 ErrNoTarget。 | TestResolveNoTarget checks that ErrNoTarget is returned when the channel is enabled but the target cannot be resolved.
func TestResolveNoTarget(t *testing.T) {
	// 构造启用但 DefaultTo 为空的适配器，绕过构造函数的原因判定，直接验证 Resolve 行为。 | Construct an adapter that is enabled but has DefaultTo empty, bypass the constructor's cause determination, and directly verify the Resolve behavior.
	a := &SMSAdapter{opts: SMSOptions{Enabled: true, Endpoint: "https://example.com/sms"}, now: fixedNow}
	_, err := Resolve(a, &Envelope{MessageID: 1})
	if !errors.Is(err, ErrNoTarget) {
		t.Fatalf("Resolve 错误 = %v, 期望 ErrNoTarget", err)
	}
	if _, err := Resolve(nil, &Envelope{}); !errors.Is(err, ErrDisabled) {
		t.Errorf("nil 适配器错误 = %v, 期望 ErrDisabled", err)
	}
}

// TestInboxAdapter 校验站内信恒可用并按接收人解析目标。 | TestInboxAdapter verifies that internal messages are always available and parses the target according to the recipient.
func TestInboxAdapter(t *testing.T) {
	a := NewInbox(WithNow(fixedNow))
	if !a.Enabled() {
		t.Fatal("站内信应恒为启用")
	}
	target, err := a.ResolveTarget(&Envelope{ReceiverID: 12})
	if err != nil || target != "user:12" {
		t.Fatalf("目标 = %q, err = %v", target, err)
	}
	if _, err := a.ResolveTarget(&Envelope{ReceiverID: 0}); !errors.Is(err, ErrNoTarget) {
		t.Errorf("非法接收人错误 = %v", err)
	}
	receipt, err := a.Send(context.Background(), &Envelope{ReceiverID: 12})
	if err != nil || !receipt.SentAt.Equal(fixedNow()) {
		t.Fatalf("站内信凭据 = %+v, err = %v", receipt, err)
	}
}

// TestSecondsEnv 校验秒级环境变量解析。 | TestSecondsEnv verifies the resolution of the second-level environment variable.
func TestSecondsEnv(t *testing.T) {
	t.Setenv(EnvEmailTimeout, "15")
	if got := secondsEnv(EnvEmailTimeout, 10); got != 15*time.Second {
		t.Errorf("secondsEnv = %v, 期望 15s", got)
	}
	t.Setenv(EnvEmailTimeout, "bad")
	if got := secondsEnv(EnvEmailTimeout, 10); got != 10*time.Second {
		t.Errorf("非法值应回落默认，实际 %v", got)
	}
}
