package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"strata/app/oa/internal/oa/model"
	"strata/pkg/errcode"
	"strata/pkg/mqx"
)

// TopicProcessFinished 是 workflow 终态事件主题（按口径 <prefix>.workflow.<事件>.v1 拼装）。 | TopicProcessFinished is the terminal event topic of the workflow (assembled according to the format <prefix>.workflow.<event>.v1).
var TopicProcessFinished = mqx.TopicFor("workflow.process.completed.v1")

// DefaultConsumerGroup 是 OA 事件消费组。 | DefaultConsumerGroup is the OA event consumption group.
const DefaultConsumerGroup = "oa-process-finished"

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

// ApplyResult 把一次流程终态结果回写到对应业务单据。 | ApplyResult writes the final result of a process back to the corresponding business document.
// 返回 applied=false 表示该单据状态已是终态或不存在，无需变更（幂等安全）。 | Returning applied=false means the document status is terminal or does not exist, and no change is needed (idempotent security).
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
	case model.BizTypeDoc:
		doc, err := s.repo.GetDocumentByNo(ctx, evt.TenantID, bizID)
		if err != nil {
			if errcode.From(err).Code() == errcode.CodeNotFound {
				return false, nil
			}
			return false, err
		}
		ok, err := s.repo.UpdateDocumentStatus(ctx, evt.TenantID, doc.ID,
			[]string{model.StatusRunning}, target, nil)
		if err != nil {
			return false, err
		}
		return ok, nil
	case model.BizTypeLeave:
		leave, err := s.repo.GetLeaveByBillNo(ctx, evt.TenantID, bizID)
		if err != nil {
			if errcode.From(err).Code() == errcode.CodeNotFound {
				return false, nil
			}
			return false, err
		}
		ok, err := s.repo.UpdateLeaveStatus(ctx, evt.TenantID, leave.ID,
			[]string{model.StatusRunning}, target, nil, approveTime)
		if err != nil {
			return false, err
		}
		return ok, nil
	default:
		return false, nil
	}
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

// EventConsumer 消费流程终态事件并回写 OA 单据状态。 | EventConsumer consumes process terminal events and writes back OA document status.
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
		return nil, errors.New("oa: KAFKA_BROKERS 未配置，未启用事件消费")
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
	docs, err := s.repo.ListRunningDocuments(ctx, PollBatchSize)
	if err != nil {
		return 0, 0, err
	}
	for i := range docs {
		doc := &docs[i]
		scanned++
		changed, err := s.syncOne(ctx, doc.TenantID, model.BizTypeDoc, doc.DocNo, doc.ProcessInstID)
		if err != nil {
			slog.WarnContext(ctx, "oa: 同步公文状态失败", "doc_no", doc.DocNo, "inst_id", doc.ProcessInstID, "error", err)
			continue
		}
		if changed {
			updated++
		}
	}
	leaves, err := s.repo.ListRunningLeaves(ctx, PollBatchSize)
	if err != nil {
		return scanned, updated, err
	}
	for i := range leaves {
		leave := &leaves[i]
		scanned++
		changed, err := s.syncOne(ctx, leave.TenantID, model.BizTypeLeave, leave.BillNo, leave.ProcessInstID)
		if err != nil {
			slog.WarnContext(ctx, "oa: 同步请假单状态失败", "bill_no", leave.BillNo, "inst_id", leave.ProcessInstID, "error", err)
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
	// 轮询令牌是服务自签令牌、不是登录会话，必须直连 workflow，走 gateway 会被会话校验拒绝。 | Polling token is a service self-issued token, not a login session; must connect directly to workflow, going through gateway will be rejected by session verification.
	wfClient := s.wf
	if s.wfPoll != nil {
		wfClient = s.wfPoll
	}
	detail, err := wfClient.getInstance(ctx, token, instID)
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
