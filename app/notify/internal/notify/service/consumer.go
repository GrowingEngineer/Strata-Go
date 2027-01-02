package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"strata/app/notify/internal/notify/model"
	"strata/app/notify/internal/notify/repo"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
	"strata/pkg/mqx"
)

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
	// InitiatorID 当前 workflow payload 未提供，缺失时回落到默认接收人。 | InitiatorID is not provided in the current workflow payload; if missing, it falls back to the default recipient.
	InitiatorID int64 `json:"initiatorId"`
}

// EventConsumer 消费流程终态事件并转成站内通知。 | EventConsumer consumes final state events in the process and converts them into in-site notifications.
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

// Handle 实现 mqx.Handler。 | Handle implements mqx.Handler.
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
	if evt.TenantID <= 0 {
		h.log.Warn("流程事件缺少 tenantId，已跳过", "topic", msg.Topic, "event_id", eventID)
		return nil
	}
	if _, err := h.svc.CreateProcessNotification(ctx, evt, eventID); err != nil {
		return err
	}
	h.log.Info("流程事件已转通知", "event_id", eventID, "process_instance", evt.ProcessInstanceID,
		"result", evt.Result, "tenant_id", evt.TenantID)
	return nil
}

// CreateProcessNotification 把流程终态事件写为一条站内通知，返回落库消息。 | CreateProcessNotification writes a workflow terminal event as an internal notification, returns the stored message.
func (s *Service) CreateProcessNotification(ctx context.Context, evt ProcessFinishedEvent, eventID string) (*model.Message, error) {
	receiver := evt.InitiatorID
	if receiver <= 0 {
		receiver = s.defaultReceiver
	}
	title := "流程办理结果通知"
	content := fmt.Sprintf("流程 %s（业务 %s/%s）已结束，结果为：%s，结束时间：%s。",
		instanceLabel(evt), strings.TrimSpace(evt.BizType), strings.TrimSpace(evt.BizID),
		strings.TrimSpace(evt.Result), strings.TrimSpace(evt.EndTime))

	now := s.now()
	id, err := idgen.NextID()
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to generate message primary key: %v", err)
	}
	sendTime := now
	msg := &model.Message{
		ID:           id,
		TenantID:     evt.TenantID,
		TemplateCode: "wf_process_finished",
		Channel:      model.ChannelInbox,
		ReceiverID:   receiver,
		Title:        title,
		Content:      content,
		BizType:      strings.TrimSpace(evt.BizType),
		BizID:        strings.TrimSpace(evt.BizID),
		Status:       model.StatusUnread,
		SendStatus:   model.SendStatusSuccess,
		CreateTime:   now,
		SendTime:     &sendTime,
	}
	if msg.BizType == "" {
		msg.BizType = "workflow"
	}
	if msg.BizID == "" {
		// 业务流程未带业务单号时，用事件 ID 兜底，保证可回溯。 | When the business process does not include a business order number, use the event ID as a fallback to ensure traceability.
		msg.BizID = eventID
	}
	if err := s.repo.CreateMessage(ctx, msg); err != nil {
		return nil, translate(err)
	}
	if err := s.appendSendLog(ctx, msg, now); err != nil {
		return nil, err
	}
	return msg, nil
}

// instanceLabel 返回流程实例的可读标识，缺失时回退到 bizId。 | instanceLabel returns a readable identifier for the process instance, falling back to bizId if missing.
func instanceLabel(evt ProcessFinishedEvent) string {
	if evt.ProcessInstanceID > 0 {
		return strconv.FormatInt(evt.ProcessInstanceID, 10)
	}
	return strings.TrimSpace(evt.BizID)
}

// RunEventConsumer 启动 Kafka 消费者：订阅流程终态事件，按 event_id 幂等去重。 | RunEventConsumer starts a Kafka consumer: subscribes to process end-state events, idempotently de-duplicates by event_id.
// 返回的函数用于关闭消费者。 | The returned function is used to close the consumer.
func (s *Service) RunEventConsumer(ctx context.Context, brokers []string, groupID, topic string, idem mqx.IdempotentStore, log *slog.Logger) (func(), error) {
	return s.runConsumer(ctx, brokers, groupID, topic,
		func(l *slog.Logger) mqx.Handler { return NewEventConsumer(s, l) }, idem, log)
}

// RunTaskCreatedConsumer 启动 Kafka 消费者：订阅待办创建事件，按 event_id 幂等去重。 | RunTaskCreatedConsumer starts the Kafka consumer: subscribes to task creation events and deduplicates them idempotently by event_id.
// 与终态事件使用不同消费组，避免同组多订阅导致分区被抢占。 | Use a different consumer group from terminal events to avoid partition preemption from multiple subscriptions in the same group.
func (s *Service) RunTaskCreatedConsumer(ctx context.Context, brokers []string, groupID, topic string, idem mqx.IdempotentStore, log *slog.Logger) (func(), error) {
	return s.runConsumer(ctx, brokers, groupID, topic,
		func(l *slog.Logger) mqx.Handler { return NewTaskCreatedConsumer(s, l) }, idem, log)
}

// runConsumer 是消费者启动的公共实现，handler 由各订阅方按需构造。 | runConsumer is a public implementation for starting consumers, and the handler is constructed by each subscriber as needed.
func (s *Service) runConsumer(ctx context.Context, brokers []string, groupID, topic string,
	newHandler func(*slog.Logger) mqx.Handler, idem mqx.IdempotentStore, log *slog.Logger) (func(), error) {
	if len(brokers) == 0 {
		return nil, errors.New("notify: KAFKA_BROKERS 未配置，未启用事件消费")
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
	handler := mqx.WrapIdempotent(idem, newHandler(log), 0)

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

// 保证 repo.Idempotent 满足 mqx.IdempotentStore 契约。 | It ensures that repo.Idempotent satisfies the mqx.IdempotentStore contract.
var _ mqx.IdempotentStore = (*repo.Idempotent)(nil)
