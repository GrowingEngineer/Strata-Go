package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"strata/app/notify/internal/notify/channel"
	"strata/app/notify/internal/notify/model"
	"strata/app/notify/internal/notify/repo"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// 发送任务默认参数。 | Default parameters for sending tasks.
const (
	// DefaultDispatchInterval 是扫描待发消息的默认间隔。 | DefaultDispatchInterval is the default interval for scanning messages to be sent.
	DefaultDispatchInterval = 30 * time.Second
	// DefaultDispatchBatch 是单轮扫描的默认批量。 | DefaultDispatchBatch is the default batch for a single scan.
	DefaultDispatchBatch = 100
	// DefaultDispatchMaxRetry 是单条消息的默认最大投递尝试次数。 | DefaultDispatchMaxRetry is the default maximum number of delivery attempts for a single message.
	DefaultDispatchMaxRetry = 5
	// maxSendLogError 是发送日志 error_msg 字段上限，与 DDL varchar(512) 对齐。 | maxSendLogError is the maximum limit for the error_msg field in send logs, aligned with DDL varchar(512).
	maxSendLogError = 500
)

// 单条消息的处理结论。 | Processing result of a single message.
const (
	// DispatchResultSent 表示投递成功，send_status 回写为成功。 | DispatchResultSent indicates delivery success, send_status is written back as success.
	DispatchResultSent = "sent"
	// DispatchResultFailed 表示投递失败且已达重试上限，send_status 回写为失败。 | DispatchResultFailed indicates that the delivery failed and the retry limit has been reached, and the send_status is written back as failed.
	DispatchResultFailed = "failed"
	// DispatchResultRetained 表示本次未投递（通道未启用 / 缺投递目标），保持待发。 | DispatchResultRetained indicates that this dispatch was not delivered (channel not enabled / missing dispatch target) and remains pending.
	DispatchResultRetained = "retained"
	// DispatchResultRetry 表示投递失败但未达上限，保持待发等待下次重试。 | DispatchResultRetry indicates delivery failure but has not reached the limit, keeping the message pending for the next retry.
	DispatchResultRetry = "retry"
)

// DispatchMessageStore 是发送任务依赖的存储能力，便于替换实现与测试。 | DispatchMessageStore is the storage capability that sending tasks depend on, convenient for replacing implementation and testing.
type DispatchMessageStore interface {
	// ListPendingExternal 扫描外部渠道的待发消息。 | ListPendingExternal scans pending messages from external channels.
	ListPendingExternal(ctx context.Context, limit int) ([]*model.Message, error)
	// UpdateSendStatus 回写投递状态。 | UpdateSendStatus writes back the delivery status.
	UpdateSendStatus(ctx context.Context, tenantID, id int64, sendStatus int8, sendTime *time.Time, incRetry bool) error
	// CreateSendLog 写入投递日志。 | CreateSendLog writes delivery logs.
	CreateSendLog(ctx context.Context, l *model.SendLog) error
}

// 编译期断言：仓储实现发送任务所需能力。 | Compile-time assertion: repository implements the capabilities required by sending tasks.
var _ DispatchMessageStore = (*repo.Repo)(nil)

// DispatchDetail 是单条消息的处理明细。 | DispatchDetail is the processing detail of a single message.
type DispatchDetail struct {
	MessageID int64  `json:"message_id"`
	Channel   string `json:"channel"`
	Target    string `json:"target,omitempty"`
	Result    string `json:"result"`
	Reason    string `json:"reason,omitempty"`
	Retry     int    `json:"retry"`
}

// DispatchReport 是一轮扫描的处理统计。 | DispatchReport is the processing statistics of a round of scanning.
type DispatchReport struct {
	Scanned  int              `json:"scanned"`
	Sent     int              `json:"sent"`
	Failed   int              `json:"failed"`
	Retained int              `json:"retained"`
	Retry    int              `json:"retry"`
	Details  []DispatchDetail `json:"details,omitempty"`
}

// Dispatcher 是外部通道发送任务：消费待发消息、调用通道适配器并回写 send_status。 | Dispatcher is the external channel sending task: it consumes messages to be sent, calls the channel adapter, and writes back send_status.
// 通道未启用或缺少投递目标时保持消息待发，不写失败状态、不伪造成功。 | When the channel is not enabled or lacks a delivery target, keep the message pending, do not write failure status, do not fake success.
type Dispatcher struct {
	store     DispatchMessageStore
	channels  *channel.Registry
	log       *slog.Logger
	now       func() time.Time
	batchSize int
	maxRetry  int
	interval  time.Duration
}

// DispatcherOptions 是发送任务装配参数。 | DispatcherOptions are the parameters for assembling sending tasks.
type DispatcherOptions struct {
	// Interval 是扫描间隔，非正数时用默认 30 秒。 | Interval is the scan interval, and if it is non-positive, the default of 30 seconds is used.
	Interval time.Duration
	// BatchSize 是单轮扫描批量，非正数时用默认 100。 | BatchSize is the batch size for a single round of scanning; if it is not positive, the default 100 is used.
	BatchSize int
	// MaxRetry 是最大投递尝试次数，非正数时用默认 5。 | MaxRetry is the maximum number of delivery attempts, default 5 if non-positive.
	MaxRetry int
	// Now 注入时钟。 | Now injects the clock.
	Now func() time.Time
	// Logger 注入日志器。 | Logger injected logger.
	Logger *slog.Logger
}

// NewDispatcher 创建发送任务。 | NewDispatcher creates a sending task.
func NewDispatcher(store DispatchMessageStore, channels *channel.Registry, opts DispatcherOptions) (*Dispatcher, error) {
	if store == nil {
		return nil, errcode.New(errcode.CodeInternal, "notify: send task is missing storage")
	}
	if channels == nil {
		channels = channel.NewRegistry(channel.NewInbox())
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultDispatchInterval
	}
	batch := opts.BatchSize
	if batch <= 0 {
		batch = DefaultDispatchBatch
	}
	retry := opts.MaxRetry
	if retry <= 0 {
		retry = DefaultDispatchMaxRetry
	}
	return &Dispatcher{
		store:     store,
		channels:  channels,
		log:       log,
		now:       now,
		batchSize: batch,
		maxRetry:  retry,
		interval:  interval,
	}, nil
}

// Interval 返回扫描间隔，供启动日志输出。 | Interval returns the scan interval for startup log output.
func (d *Dispatcher) Interval() time.Duration { return d.interval }

// DispatchOnce 扫描一轮待发消息并逐条投递。 | DispatchOnce scans a round of pending messages and delivers them one by one.
// 单条消息失败不影响同批其它消息；只有存储层错误才会返回 error。 | Failure of a single message does not affect other messages in the same batch; only storage layer errors return an error.
func (d *Dispatcher) DispatchOnce(ctx context.Context) (*DispatchReport, error) {
	pending, err := d.store.ListPendingExternal(ctx, d.batchSize)
	if err != nil {
		return nil, err
	}
	report := &DispatchReport{Scanned: len(pending)}
	if len(pending) == 0 {
		return report, nil
	}
	for _, msg := range pending {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return report, ctxErr
		}
		detail := d.dispatchOne(ctx, msg)
		report.Details = append(report.Details, detail)
		switch detail.Result {
		case DispatchResultSent:
			report.Sent++
		case DispatchResultFailed:
			report.Failed++
		case DispatchResultRetry:
			report.Retry++
		default:
			report.Retained++
		}
	}
	return report, nil
}

// Run 周期执行发送任务，直到 ctx 取消。 | Run the periodic sending task until ctx is canceled.
func (d *Dispatcher) Run(ctx context.Context) {
	if d == nil {
		return
	}
	ticker := time.NewTicker(d.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			report, err := d.DispatchOnce(ctx)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return
				}
				d.log.Error("发送任务执行失败", "err", err)
				continue
			}
			d.logReport(report)
		}
	}
}

// logReport 输出本轮有实际投递动作时的统计，无动作时降噪。 | logReport outputs statistics when there is actual delivery activity in the current round, and reduces noise when there is none.
func (d *Dispatcher) logReport(report *DispatchReport) {
	if report == nil {
		return
	}
	if report.Sent == 0 && report.Failed == 0 && report.Retry == 0 {
		if report.Retained > 0 {
			d.log.Debug("发送任务跳过待发消息", "retained", report.Retained,
				"reason", "通道未启用或缺少投递目标")
		}
		return
	}
	d.log.Info("发送任务完成一轮", "scanned", report.Scanned, "sent", report.Sent,
		"failed", report.Failed, "retry", report.Retry, "retained", report.Retained)
}

// dispatchOne 处理单条消息并回写状态与日志。 | dispatchOne processes a single message and writes back the status and logs.
func (d *Dispatcher) dispatchOne(ctx context.Context, msg *model.Message) DispatchDetail {
	detail := DispatchDetail{MessageID: msg.ID, Channel: msg.Channel, Retry: msg.RetryCount}
	adapter, ok := d.channels.Get(msg.Channel)
	if !ok {
		detail.Result = DispatchResultRetained
		detail.Reason = "渠道未注册适配器"
		return detail
	}
	if !adapter.Enabled() {
		detail.Result = DispatchResultRetained
		detail.Reason = "通道未启用：" + adapter.DisabledReason()
		return detail
	}
	env := &channel.Envelope{
		TenantID:   msg.TenantID,
		MessageID:  msg.ID,
		Channel:    msg.Channel,
		ReceiverID: msg.ReceiverID,
		Title:      msg.Title,
		Content:    msg.Content,
		BizType:    msg.BizType,
		BizID:      msg.BizID,
		RetryCount: msg.RetryCount,
		CreateTime: msg.CreateTime,
	}
	target, err := channel.Resolve(adapter, env)
	if err != nil {
		// 缺投递目标属于配置缺失，保持待发且不消耗重试次数。 | Missing delivery target is a configuration omission, keep pending without consuming retry counts.
		detail.Result = DispatchResultRetained
		detail.Reason = "缺少投递目标：" + err.Error()
		return detail
	}
	detail.Target = target

	receipt, sendErr := adapter.Send(ctx, env)
	now := d.now()
	if sendErr == nil {
		if receipt == nil {
			receipt = &channel.Receipt{Target: target, SentAt: now}
		}
		sentAt := receipt.SentAt
		if sentAt.IsZero() {
			sentAt = now
		}
		if err := d.store.UpdateSendStatus(ctx, msg.TenantID, msg.ID, model.SendStatusSuccess, &sentAt, false); err != nil {
			detail.Result = DispatchResultRetry
			detail.Reason = "回写成功状态失败：" + err.Error()
			return detail
		}
		d.writeSendLog(ctx, msg, receipt.Target, model.SendLogSuccess, "")
		detail.Result = DispatchResultSent
		return detail
	}

	nextRetry := msg.RetryCount + 1
	reason := clipReason(sendErr.Error())
	if nextRetry >= d.maxRetry {
		if err := d.store.UpdateSendStatus(ctx, msg.TenantID, msg.ID, model.SendStatusFailed, nil, true); err != nil {
			detail.Result = DispatchResultRetry
			detail.Reason = "回写失败状态失败：" + err.Error()
			return detail
		}
		d.writeSendLog(ctx, msg, target, model.SendLogFailed, reason)
		detail.Result = DispatchResultFailed
		detail.Reason = reason
		detail.Retry = nextRetry
		return detail
	}
	// 未达上限：保持待发并累加重试次数，等待下一轮。 | Not yet reached the limit: keep pending and accumulate retry counts, wait for the next round.
	if err := d.store.UpdateSendStatus(ctx, msg.TenantID, msg.ID, model.SendStatusPending, nil, true); err != nil {
		detail.Result = DispatchResultRetry
		detail.Reason = "累加重试次数失败：" + err.Error()
		return detail
	}
	d.writeSendLog(ctx, msg, target, model.SendLogFailed, reason)
	detail.Result = DispatchResultRetry
	detail.Reason = reason
	detail.Retry = nextRetry
	return detail
}

// writeSendLog 写一条投递日志；日志写入失败只记录告警，不影响状态回写结果。 | writeSendLog Write a delivery log; if the log writing fails, only a warning is recorded, without affecting the status write-back result.
func (d *Dispatcher) writeSendLog(ctx context.Context, msg *model.Message, target string, result int8, errMsg string) {
	id, err := idgen.NextID()
	if err != nil {
		d.log.Warn("生成发送日志主键失败", "message_id", msg.ID, "err", err)
		return
	}
	entry := &model.SendLog{
		ID:         id,
		TenantID:   msg.TenantID,
		MessageID:  msg.ID,
		Channel:    msg.Channel,
		Target:     target,
		Result:     result,
		ErrorMsg:   clipReason(errMsg),
		CreateTime: d.now(),
	}
	if err := d.store.CreateSendLog(ctx, entry); err != nil {
		d.log.Warn("写入发送日志失败", "message_id", msg.ID, "err", err)
	}
}

// clipReason 截断失败原因，避免超出 notify_send_log.error_msg 长度。 | clipReason The reason for truncation failure, to avoid exceeding the length of notify_send_log.error_msg.
func clipReason(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxSendLogError {
		return s
	}
	return s[:maxSendLogError]
}
