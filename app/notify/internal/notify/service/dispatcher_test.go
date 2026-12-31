package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"platform/app/notify/internal/notify/channel"
	"platform/app/notify/internal/notify/model"
	"platform/pkg/idgen"
)

// fakeStore 是发送任务的内存存储替身。 | fakeStore is the in-memory storage replacement for sending tasks.
type fakeStore struct {
	pending []*model.Message
	// updated 记录状态回写：messageID -> 最后一次回写的状态 | Updated record status write-back: messageID -> status of the last write-back
	updated map[int64]int8
	// sendTime 记录回写时是否带投递时间 | sendTime records whether the delivery time is included when writing back
	sendTime map[int64]bool
	// incRetry 记录是否累加重试次数 | incRetry records whether the retry count is accumulated.
	incRetry map[int64]bool
	logs     []*model.SendLog
	listErr  error
}

func newFakeStore(msgs ...*model.Message) *fakeStore {
	return &fakeStore{
		pending:  msgs,
		updated:  map[int64]int8{},
		sendTime: map[int64]bool{},
		incRetry: map[int64]bool{},
	}
}

func (f *fakeStore) ListPendingExternal(_ context.Context, _ int) ([]*model.Message, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.pending, nil
}

func (f *fakeStore) UpdateSendStatus(_ context.Context, _, id int64, sendStatus int8, sendTime *time.Time, incRetry bool) error {
	f.updated[id] = sendStatus
	f.sendTime[id] = sendTime != nil
	f.incRetry[id] = incRetry
	return nil
}

func (f *fakeStore) CreateSendLog(_ context.Context, l *model.SendLog) error {
	f.logs = append(f.logs, l)
	return nil
}

// fakeAdapter 是可编排结果的通道适配器。 | fakeAdapter is a channel adapter with orchestratable results.
type fakeAdapter struct {
	name     string
	enabled  bool
	reason   string
	target   string
	sendErr  error
	sendCall int
}

func (f *fakeAdapter) Channel() string        { return f.name }
func (f *fakeAdapter) Enabled() bool          { return f.enabled }
func (f *fakeAdapter) DisabledReason() string { return f.reason }
func (f *fakeAdapter) ResolveTarget(*channel.Envelope) (string, error) {
	if f.target == "" {
		return "", channel.ErrNoTarget
	}
	return f.target, nil
}

func (f *fakeAdapter) Send(_ context.Context, _ *channel.Envelope) (*channel.Receipt, error) {
	f.sendCall++
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return &channel.Receipt{Target: f.target, Provider: "fake", SentAt: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}, nil
}

// pendingMessage 构造一条待发的外部渠道消息。 | pendingMessage constructs a pending outbound channel message.
func pendingMessage(id int64, ch string, retry int) *model.Message {
	return &model.Message{
		ID:         id,
		TenantID:   1,
		Channel:    ch,
		ReceiverID: 7,
		Title:      "标题",
		Content:    "正文",
		SendStatus: model.SendStatusPending,
		RetryCount: retry,
		CreateTime: time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC),
	}
}

// newTestDispatcher 构造测试用发送任务。 | newTestDispatcher constructs test tasks for sending.
func newTestDispatcher(t *testing.T, store DispatchMessageStore, opts DispatcherOptions, adapters ...channel.Adapter) *Dispatcher {
	t.Helper()
	if _, err := idgen.Default(); err != nil {
		t.Fatalf("初始化 ID 生成器失败: %v", err)
	}
	d, err := NewDispatcher(store, channel.NewRegistry(adapters...), opts)
	if err != nil {
		t.Fatalf("创建发送任务失败: %v", err)
	}
	return d
}

// TestDispatchKeepsPendingWhenChannelDisabled 校验通道未启用时保持待发且不写成功。 | TestDispatchKeepsPendingWhenChannelDisabled verifies that when the channel is not enabled, it remains pending and does not mark as successful.
func TestDispatchKeepsPendingWhenChannelDisabled(t *testing.T) {
	store := newFakeStore(pendingMessage(101, model.ChannelEmail, 0))
	adapter := &fakeAdapter{name: model.ChannelEmail, enabled: false, reason: "NOTIFY_EMAIL_ENABLED 未开启"}
	d := newTestDispatcher(t, store, DispatcherOptions{Logger: slog.Default()}, adapter)

	report, err := d.DispatchOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Scanned != 1 || report.Retained != 1 || report.Sent != 0 || report.Failed != 0 {
		t.Fatalf("统计 = %+v", report)
	}
	if _, ok := store.updated[101]; ok {
		t.Error("通道未启用时不应回写 send_status")
	}
	if len(store.logs) != 0 {
		t.Errorf("通道未启用时不应写投递日志，实际 %d 条", len(store.logs))
	}
	if adapter.sendCall != 0 {
		t.Error("通道未启用时不应调用 Send")
	}
	if report.Details[0].Result != DispatchResultRetained {
		t.Errorf("明细结果 = %q", report.Details[0].Result)
	}
}

// TestDispatchKeepsPendingWhenTargetMissing 校验缺投递目标时保持待发且不消耗重试。 | TestDispatchKeepsPendingWhenTargetMissing checks that missing delivery targets keep pending without consuming retries.
func TestDispatchKeepsPendingWhenTargetMissing(t *testing.T) {
	store := newFakeStore(pendingMessage(102, model.ChannelSMS, 0))
	adapter := &fakeAdapter{name: model.ChannelSMS, enabled: true, target: ""}
	d := newTestDispatcher(t, store, DispatcherOptions{}, adapter)

	report, err := d.DispatchOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Retained != 1 {
		t.Fatalf("统计 = %+v", report)
	}
	if _, ok := store.updated[102]; ok {
		t.Error("缺目标时不应回写 send_status")
	}
	if adapter.sendCall != 0 {
		t.Error("缺目标时不应调用 Send")
	}
}

// TestDispatchSuccess 校验投递成功后回写成功状态与时间并记成功日志。 | TestDispatchSuccess verifies that after dispatch is successful, the success status and time are written back and a success log is recorded.
func TestDispatchSuccess(t *testing.T) {
	store := newFakeStore(pendingMessage(103, model.ChannelWebhook, 2))
	adapter := &fakeAdapter{name: model.ChannelWebhook, enabled: true, target: "https://example.com/hook"}
	d := newTestDispatcher(t, store, DispatcherOptions{}, adapter)

	report, err := d.DispatchOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Sent != 1 {
		t.Fatalf("统计 = %+v", report)
	}
	if store.updated[103] != model.SendStatusSuccess {
		t.Errorf("回写状态 = %d, 期望 %d", store.updated[103], model.SendStatusSuccess)
	}
	if !store.sendTime[103] {
		t.Error("成功时应写入投递时间")
	}
	if store.incRetry[103] {
		t.Error("成功时不应累加重试次数")
	}
	if len(store.logs) != 1 || store.logs[0].Result != model.SendLogSuccess {
		t.Fatalf("投递日志 = %+v", store.logs)
	}
	if store.logs[0].Target != "https://example.com/hook" {
		t.Errorf("日志目标 = %q, 期望真实回调地址", store.logs[0].Target)
	}
}

// TestDispatchRetryThenFail 校验失败未达上限保持待发，达上限才置失败。 | TestDispatchRetryThenFail: If the check fails and the maximum is not reached, it remains pending dispatch; only when the maximum is reached is it marked as failed.
func TestDispatchRetryThenFail(t *testing.T) {
	t.Run("未达上限保持待发", func(t *testing.T) {
		store := newFakeStore(pendingMessage(104, model.ChannelEmail, 1))
		adapter := &fakeAdapter{name: model.ChannelEmail, enabled: true, target: "ops@example.com", sendErr: errors.New("smtp 超时")}
		d := newTestDispatcher(t, store, DispatcherOptions{MaxRetry: 3}, adapter)

		report, err := d.DispatchOnce(context.Background())
		if err != nil {
			t.Fatalf("执行失败: %v", err)
		}
		if report.Retry != 1 || report.Failed != 0 {
			t.Fatalf("统计 = %+v", report)
		}
		if store.updated[104] != model.SendStatusPending {
			t.Errorf("回写状态 = %d, 期望保持待发 %d", store.updated[104], model.SendStatusPending)
		}
		if !store.incRetry[104] {
			t.Error("失败应累加重试次数")
		}
		if len(store.logs) != 1 || store.logs[0].Result != model.SendLogFailed {
			t.Fatalf("投递日志 = %+v", store.logs)
		}
		if store.logs[0].ErrorMsg == "" {
			t.Error("失败日志应记录原因")
		}
	})

	t.Run("达上限置失败", func(t *testing.T) {
		store := newFakeStore(pendingMessage(105, model.ChannelEmail, 2))
		adapter := &fakeAdapter{name: model.ChannelEmail, enabled: true, target: "ops@example.com", sendErr: errors.New("smtp 认证失败")}
		d := newTestDispatcher(t, store, DispatcherOptions{MaxRetry: 3}, adapter)

		report, err := d.DispatchOnce(context.Background())
		if err != nil {
			t.Fatalf("执行失败: %v", err)
		}
		if report.Failed != 1 {
			t.Fatalf("统计 = %+v", report)
		}
		if store.updated[105] != model.SendStatusFailed {
			t.Errorf("回写状态 = %d, 期望失败 %d", store.updated[105], model.SendStatusFailed)
		}
		if store.sendTime[105] {
			t.Error("失败时不应写入投递时间")
		}
	})
}

// TestDispatchMixed 校验同批消息互不影响，且未注册渠道被跳过。 | TestDispatchMixed checks that messages in the same batch do not affect each other, and unregistered channels are skipped.
func TestDispatchMixed(t *testing.T) {
	store := newFakeStore(
		pendingMessage(201, model.ChannelEmail, 0),
		pendingMessage(202, model.ChannelSMS, 0),
		pendingMessage(203, "PIGEON", 0),
	)
	email := &fakeAdapter{name: model.ChannelEmail, enabled: true, target: "ops@example.com"}
	sms := &fakeAdapter{name: model.ChannelSMS, enabled: true, target: "13800000000", sendErr: errors.New("网关拒绝")}
	d := newTestDispatcher(t, store, DispatcherOptions{MaxRetry: 1}, email, sms)

	report, err := d.DispatchOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Scanned != 3 || report.Sent != 1 || report.Failed != 1 || report.Retained != 1 {
		t.Fatalf("统计 = %+v", report)
	}
	if store.updated[201] != model.SendStatusSuccess {
		t.Error("成功消息状态错误")
	}
	if store.updated[202] != model.SendStatusFailed {
		t.Error("达上限的失败消息状态错误")
	}
	if _, ok := store.updated[203]; ok {
		t.Error("未注册渠道不应回写状态")
	}
}

// TestDispatchListError 校验存储层错误向上返回。 | TestDispatchListError checks that storage layer errors are returned upstream.
func TestDispatchListError(t *testing.T) {
	store := newFakeStore()
	store.listErr = errors.New("db down")
	d := newTestDispatcher(t, store, DispatcherOptions{})
	if _, err := d.DispatchOnce(context.Background()); err == nil {
		t.Fatal("期望返回存储错误")
	}
}

// TestDispatchEmpty 校验无待发消息时不产生任何副作用。 | TestDispatchEmpty verifies that no side effects occur when there are no messages to dispatch.
func TestDispatchEmpty(t *testing.T) {
	store := newFakeStore()
	d := newTestDispatcher(t, store, DispatcherOptions{})
	report, err := d.DispatchOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Scanned != 0 || len(store.logs) != 0 {
		t.Fatalf("报告 = %+v, 日志数 = %d", report, len(store.logs))
	}
}

// TestNewDispatcherDefaults 校验默认参数与空存储校验。 | TestNewDispatcherDefaults Verify default parameters and empty storage check.
func TestNewDispatcherDefaults(t *testing.T) {
	store := newFakeStore()
	d, err := NewDispatcher(store, nil, DispatcherOptions{})
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	if d.Interval() != DefaultDispatchInterval {
		t.Errorf("默认间隔 = %v", d.Interval())
	}
	if d.batchSize != DefaultDispatchBatch || d.maxRetry != DefaultDispatchMaxRetry {
		t.Errorf("默认批量/重试 = %d/%d", d.batchSize, d.maxRetry)
	}
	if _, err := NewDispatcher(nil, nil, DispatcherOptions{}); err == nil {
		t.Error("空存储应报错")
	}
}

// TestClipReason 校验失败原因按 DDL 长度截断。 | TestClipReason The reason for validation failure is truncated according to DDL length.
func TestClipReason(t *testing.T) {
	long := make([]byte, maxSendLogError+50)
	for i := range long {
		long[i] = 'a'
	}
	if got := clipReason(string(long)); len(got) != maxSendLogError {
		t.Errorf("截断长度 = %d, 期望 %d", len(got), maxSendLogError)
	}
	if got := clipReason("  short  "); got != "short" {
		t.Errorf("clipReason = %q", got)
	}
}
