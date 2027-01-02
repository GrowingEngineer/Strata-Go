package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/app/finance/internal/finance/repo"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/mqx"
)

// TopicProcessFinished 是 workflow 终态事件主题（按口径 <prefix>.workflow.<事件>.v1 拼装）。 | TopicProcessFinished is the terminal event topic of the workflow (assembled according to the format <prefix>.workflow.<event>.v1).
var TopicProcessFinished = mqx.TopicFor("workflow.process.completed.v1")

// DefaultConsumerGroup 是 finance 事件消费组。 | DefaultConsumerGroup is the finance event consumer group.
const DefaultConsumerGroup = "finance-process-finished"

// ProcessFinishedEvent 是 <prefix>.workflow.process.completed.v1 的消息体。 | ProcessFinishedEvent is the message body of <prefix>.workflow.process.completed.v1.
// 字段与 workflow 服务 emitFinishedEvent 写出的 payload 保持一致。 | The fields are consistent with the payload written by the workflow service emitFinishedEvent.
type ProcessFinishedEvent struct {
	EventID           string `json:"eventId"`
	BizID             string `json:"bizId"`
	ProcessInstanceID int64  `json:"processInstanceId"`
	Result            string `json:"result"`
	EndTime           string `json:"endTime"`
	ProcKey           string `json:"procKey"`
	BizType           string `json:"bizType"`
	TenantID          int64  `json:"tenantId"`
}

// ApplyResult 把一次流程终态结果回写到对应的报销单或付款单。 | ApplyResult writes back the final result of a process to the corresponding reimbursement or payment form.
// 返回 applied=false 表示单据不在 RUNNING 状态或不存在，无需变更（幂等安全）。 | Returning applied=false means the document is not in RUNNING status or does not exist, no changes are needed (idempotent safety).
func (s *Service) ApplyResult(ctx context.Context, evt ProcessFinishedEvent) (bool, error) {
	target := mapWorkflowStatus(evt.Result)
	if target == "" {
		return false, nil
	}
	bizID := strings.TrimSpace(evt.BizID)
	if bizID == "" || evt.TenantID <= 0 {
		return false, errcode.New(errcode.CodeInvalidArgument, "event is missing bizId or tenantId")
	}
	var approveTime *time.Time
	if target == model.StatusApproved || target == model.StatusRejected {
		ts := parseEventTime(evt.EndTime)
		approveTime = &ts
	}
	switch strings.TrimSpace(evt.BizType) {
	case model.BizTypeExpense:
		expense, err := s.repo.GetExpenseByBillNo(ctx, evt.TenantID, bizID)
		if err != nil {
			if errcode.From(err).Code() == errcode.CodeNotFound {
				return false, nil
			}
			return false, err
		}
		return s.applyExpenseResult(ctx, expense, target, approveTime)
	case model.BizTypePayment:
		payment, err := s.findPaymentByNo(ctx, evt.TenantID, bizID)
		if err != nil {
			if errcode.From(err).Code() == errcode.CodeNotFound {
				return false, nil
			}
			return false, err
		}
		return s.applyPaymentResult(ctx, payment, target)
	default:
		return false, nil
	}
}

// applyExpenseResult 推进报销单状态：通过则按配置把预算冻结转为已用，驳回/取消则释放冻结。 | applyExpenseResult advances expense report status: if approved, convert budget freeze to used according to configuration; if rejected/canceled, release freeze.
func (s *Service) applyExpenseResult(ctx context.Context, e *model.Expense, target string, approveTime *time.Time) (bool, error) {
	if e.Status != model.StatusRunning {
		return false, nil
	}
	applied := false
	err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		ok, err := s.repo.UpdateExpenseStatus(ctx, tx, e.TenantID, e.ID,
			[]string{model.StatusRunning}, target, repo.StatusUpdate{ApproveTime: approveTime})
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		applied = true
		if e.BudgetID == nil {
			return nil
		}
		switch target {
		case model.StatusApproved:
			if s.opts.AutoConsume {
				return s.consumeBudget(ctx, tx, e.TenantID, *e.BudgetID, e.TotalAmount,
					model.BizTypeExpense, e.BillNo)
			}
			return nil
		case model.StatusRejected, model.StatusCanceled:
			return s.releaseBudget(ctx, tx, e.TenantID, *e.BudgetID, e.TotalAmount,
				model.BizTypeExpense, e.BillNo)
		default:
			return nil
		}
	})
	if err != nil {
		return false, err
	}
	return applied, nil
}

// applyPaymentResult 推进付款单状态：通过置 APPROVED，驳回/取消置对应状态。 | applyPaymentResult advances the payment order status: set to APPROVED if approved, set to the corresponding status if rejected/canceled.
func (s *Service) applyPaymentResult(ctx context.Context, p *model.Payment, target string) (bool, error) {
	if p.Status != model.StatusRunning {
		return false, nil
	}
	ok, err := s.repo.UpdatePaymentStatus(ctx, s.repo.DB(), p.TenantID, p.ID,
		[]string{model.StatusRunning}, target, repo.PaymentStatusUpdate{})
	if err != nil {
		return false, err
	}
	return ok, nil
}

// findPaymentByNo 按付款单号查询付款单。 | findPaymentByNo Query payment slips by payment slip number.
func (s *Service) findPaymentByNo(ctx context.Context, tenantID int64, payNo string) (*model.Payment, error) {
	list, _, err := s.repo.ListPayments(ctx, tenantID, repo.PaymentFilter{
		PayNo: payNo,
		Page:  dbx.PageReq{Page: 1, PageSize: 20},
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.TrimSpace(list[i].PayNo) == payNo {
			return &list[i], nil
		}
	}
	return nil, errcode.Newf(errcode.CodeNotFound, "payment order does not exist: %s", payNo)
}

// parseEventTime 解析事件结束时间，缺失或非法时回退到当前时间。 | parseEventTime parses the event end time; if missing or invalid, it falls back to the current time.
func parseEventTime(raw string) time.Time {
	if strings.TrimSpace(raw) != "" {
		if ts, err := time.Parse(time.RFC3339, raw); err == nil {
			return ts
		}
	}
	return time.Now()
}

// EventConsumer 消费流程终态事件并回写财务单据状态。 | EventConsumer consumes process end-state events and writes back financial document status.
type EventConsumer struct {
	svc *Service
	log *slog.Logger
}

// NewEventConsumer 创建事件消费者。 | NewEventConsumer creates an event consumer.
func NewEventConsumer(svc *Service, log *slog.Logger) *EventConsumer {
	if log == nil {
		log = slog.Default()
	}
	return &EventConsumer{svc: svc, log: log}
}

// Handle 实现 mqx.Handler：按 event_id 幂等，按 bizId 回写单据状态。 | Handle implements mqx. Handler: writes document status by idepotent event_id, and writes back by bizId.
func (h *EventConsumer) Handle(ctx context.Context, msg *mqx.Message) error {
	eventID := strings.TrimSpace(msg.Headers["event_id"])
	if eventID == "" {
		eventID = strings.TrimSpace(string(msg.Key))
	}
	if eventID == "" {
		return errcode.New(errcode.CodeInvalidArgument, "event is missing event_id; idempotency cannot be guaranteed")
	}
	var evt ProcessFinishedEvent
	if err := json.Unmarshal(msg.Value, &evt); err != nil {
		// 结构不可解析的消息不阻断消费，记录后跳过，避免分区位点卡死。 | Structurally unparseable messages do not block consumption; they are logged and skipped to avoid partition offsets getting stuck.
		h.log.Error("流程事件解析失败，已跳过", "topic", msg.Topic, "event_id", eventID, "err", err)
		return nil
	}
	evt.EventID = eventID
	applied, err := h.svc.ApplyResult(ctx, evt)
	if err != nil {
		return err
	}
	h.log.Info("流程事件已处理", "event_id", eventID, "biz_type", evt.BizType, "biz_id", evt.BizID,
		"result", evt.Result, "applied", applied)
	return nil
}

// RunEventConsumer 启动 Kafka 消费者：订阅流程终态事件，按 event_id 幂等去重。 | RunEventConsumer starts a Kafka consumer: subscribes to process end-state events, idempotently de-duplicates by event_id.
// 返回的函数用于关闭消费者。 | The returned function is used to close the consumer.
func (s *Service) RunEventConsumer(
	ctx context.Context,
	brokers []string,
	groupID, topic string,
	idem mqx.IdempotentStore,
	log *slog.Logger,
) (func(), error) {
	if len(brokers) == 0 {
		return nil, errors.New("finance: KAFKA_BROKERS 未配置，未启用事件消费")
	}
	if log == nil {
		log = slog.Default()
	}
	if groupID == "" {
		groupID = DefaultConsumerGroup
	}
	if topic == "" {
		topic = TopicProcessFinished
	}
	consumer, err := mqx.NewConsumer(mqx.NewConfig(brokers, groupID))
	if err != nil {
		return nil, err
	}
	handler := mqx.WrapIdempotent(idem, NewEventConsumer(s, log), 0)

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		log.Info("事件消费已启动", "brokers", strings.Join(brokers, ","), "group", groupID, "topic", topic)
		if err := consumer.Subscribe(runCtx, []string{topic}, handler); err != nil {
			log.Error("事件消费退出", "topic", topic, "err", err)
		}
	}()

	stop := func() {
		cancel()
		if err := consumer.Close(); err != nil {
			log.Warn("关闭事件消费者失败", "err", err)
		}
		<-done
		log.Info("事件消费已停止", "topic", topic)
	}
	return stop, nil
}

// SyncRunningOnce 执行一轮兜底同步：把 RUNNING 且已发起流程的单据状态对齐到 workflow。 | SyncRunningOnce performs a back-and-forth synchronization: aligns the document status of the RUNNING and initiated process to the workflow.
// 返回本轮同步的单据数与被更新的单据数。 | Returns the number of documents synchronized this round and the number of documents updated.
func (s *Service) SyncRunningOnce(ctx context.Context) (int, int, error) {
	scanned, updated := 0, 0
	expenses, err := s.repo.ListRunningExpenses(ctx, PollBatchSize)
	if err != nil {
		return 0, 0, err
	}
	for i := range expenses {
		e := &expenses[i]
		scanned++
		if e.ProcessInstID == nil || *e.ProcessInstID <= 0 {
			continue
		}
		changed, err := s.syncOne(ctx, e.TenantID, model.BizTypeExpense, e.BillNo, *e.ProcessInstID)
		if err != nil {
			slog.WarnContext(ctx, "finance: 同步报销单状态失败", "bill_no", e.BillNo, "inst_id", *e.ProcessInstID, "error", err)
			continue
		}
		if changed {
			updated++
		}
	}
	payments, err := s.repo.ListRunningPayments(ctx, PollBatchSize)
	if err != nil {
		return scanned, updated, err
	}
	for i := range payments {
		p := &payments[i]
		scanned++
		if p.ProcessInstID == nil || *p.ProcessInstID <= 0 {
			continue
		}
		changed, err := s.syncOne(ctx, p.TenantID, model.BizTypePayment, p.PayNo, *p.ProcessInstID)
		if err != nil {
			slog.WarnContext(ctx, "finance: 同步付款单状态失败", "pay_no", p.PayNo, "inst_id", *p.ProcessInstID, "error", err)
			continue
		}
		if changed {
			updated++
		}
	}
	return scanned, updated, nil
}

// syncOne 读取单个流程实例状态并回写；未到终态时不做变更。 | syncOne reads the state of a single workflow instance and writes it back; no change if not in end-state.
func (s *Service) syncOne(ctx context.Context, tenantID int64, bizType, bizID string, instID int64) (bool, error) {
	if instID <= 0 {
		return false, nil
	}
	token, err := s.pollerToken(tenantID)
	if err != nil {
		return false, err
	}
	// 后台轮询持有的是服务令牌（非 iam 会话），无法通过 gateway 的 Redis 会话校验， | The background polling holds a service token (not an IAM session) and cannot be verified through the gateway's Redis session.
	// 因此优先走 workflow 内网直连；未注入直连客户端时回退到 gateway 通道。 | Therefore, the workflow internal network direct connection is prioritized; If direct client connection is not injected, it falls back to the gateway channel.
	var detail *WorkflowDetail
	if s.wfDir != nil {
		detail, err = s.wfDir.getInstance(ctx, token, instID)
	} else {
		detail, err = s.wf.getInstance(ctx, token, instID)
	}
	if err != nil {
		return false, err
	}
	if detail.Inst == nil {
		return false, nil
	}
	evt := ProcessFinishedEvent{
		BizID:             bizID,
		ProcessInstanceID: instID,
		Result:            detail.Inst.Status,
		BizType:           bizType,
		TenantID:          tenantID,
	}
	if detail.Inst.EndTime != nil {
		evt.EndTime = detail.Inst.EndTime.Format(time.RFC3339)
	}
	return s.ApplyResult(ctx, evt)
}

// RunStatusPoller 启动兜底轮询：每 interval 执行一次 SyncRunningOnce，直到 ctx 取消。 | RunStatusPoller starts a fallback polling: executes SyncRunningOnce once every interval, until ctx is canceled.
// KAFKA_BROKERS 未配置时它是唯一的审批结果回写通道。 | KAFKA_BROKERS, if not configured, is the only channel for approval result feedback.
func (s *Service) RunStatusPoller(ctx context.Context, interval time.Duration, log *slog.Logger) {
	if interval <= 0 {
		interval = s.opts.PollInterval
	}
	if log == nil {
		log = slog.Default()
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	log.Info("审批结果兜底轮询已启动", "interval", interval.String())
	for {
		select {
		case <-ctx.Done():
			log.Info("审批结果兜底轮询已停止")
			return
		case <-ticker.C:
			scanned, updated, err := s.SyncRunningOnce(ctx)
			if err != nil {
				log.Warn("兜底轮询执行失败", "scanned", scanned, "updated", updated, "err", err)
				continue
			}
			if scanned > 0 {
				log.Info("兜底轮询完成", "scanned", scanned, "updated", updated)
			}
		}
	}
}
