package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"strata/app/notify/internal/notify/model"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
	"strata/pkg/mqx"
)

// TemplateTaskCreated 是待办站内消息模板编码。 | TemplateTaskCreated is the template code for pending in-site messages.
const TemplateTaskCreated = "wf_task_created"

// TaskCreatedEvent 是 <prefix>.workflow.task.created.v1 的消息体。 | TaskCreatedEvent is the message body of <prefix>.workflow.task.created.v1.
// 字段与 workflow 服务 emitTaskCreatedEvent 写出的 payload 保持一致。 | The fields are consistent with the payload emitted by the workflow service emitTaskCreatedEvent.
type TaskCreatedEvent struct {
	EventID           string `json:"eventId"`
	TenantID          int64  `json:"tenantId"`
	ProcessInstanceID int64  `json:"processInstanceId"`
	ProcKey           string `json:"procKey"`
	ProcessName       string `json:"processName"`
	TaskID            int64  `json:"taskId"`
	NodeKey           string `json:"nodeKey"`
	NodeName          string `json:"nodeName"`
	AssigneeID        int64  `json:"assigneeId"`
	BizType           string `json:"bizType"`
	BizID             string `json:"bizId"`
	BizTitle          string `json:"bizTitle"`
	InitiatorID       int64  `json:"initiatorId"`
	CreateTime        string `json:"createTime"`
}

// TaskCreatedConsumer 消费待办创建事件并给审批人转成站内通知。 | TaskCreatedConsumer consumes the to-do creation event and converts it into an internal notification for the approver.
type TaskCreatedConsumer struct {
	svc *Service
	log *slog.Logger
}

// NewTaskCreatedConsumer 创建待办事件消费者。 | NewTaskCreatedConsumer creates a consumer for to-do events.
func NewTaskCreatedConsumer(svc *Service, log *slog.Logger) *TaskCreatedConsumer {
	if log == nil {
		log = slog.Default()
	}
	return &TaskCreatedConsumer{svc: svc, log: log}
}

// Handle 实现 mqx.Handler。 | Handle implements mqx.Handler.
func (h *TaskCreatedConsumer) Handle(ctx context.Context, msg *mqx.Message) error {
	eventID := strings.TrimSpace(msg.Headers["event_id"])
	if eventID == "" {
		eventID = strings.TrimSpace(string(msg.Key))
	}
	if eventID == "" {
		return errcode.New(errcode.CodeInvalidArgument, "event is missing event_id; idempotency cannot be guaranteed")
	}
	var evt TaskCreatedEvent
	if err := json.Unmarshal(msg.Value, &evt); err != nil {
		// 结构不可解析的消息不阻断消费，记录后跳过，避免分区位点卡死。 | Structurally unparseable messages do not block consumption; they are logged and skipped to avoid partition offsets getting stuck.
		h.log.Error("待办事件解析失败，已跳过", "topic", msg.Topic, "event_id", eventID, "err", err)
		return nil
	}
	if evt.TenantID <= 0 {
		h.log.Warn("待办事件缺少 tenantId，已跳过", "topic", msg.Topic, "event_id", eventID)
		return nil
	}
	if evt.AssigneeID <= 0 {
		h.log.Warn("待办事件缺少 assigneeId，已跳过", "topic", msg.Topic, "event_id", eventID)
		return nil
	}
	if _, err := h.svc.CreateTaskCreatedNotification(ctx, evt, eventID); err != nil {
		return err
	}
	h.log.Info("待办事件已转通知", "event_id", eventID, "task_id", evt.TaskID,
		"assignee_id", evt.AssigneeID, "node", evt.NodeKey, "tenant_id", evt.TenantID)
	return nil
}

// CreateTaskCreatedNotification 把待办创建事件写为一条站内通知，返回落库消息。 | CreateTaskCreatedNotification writes a to-do creation event as an internal notification, returns the stored message.
func (s *Service) CreateTaskCreatedNotification(ctx context.Context, evt TaskCreatedEvent, eventID string) (*model.Message, error) {
	receiver := evt.AssigneeID
	if receiver <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "to-do event is missing assigneeId and cannot be delivered")
	}
	nodeName := strings.TrimSpace(evt.NodeName)
	if nodeName == "" {
		nodeName = "审批节点"
	}
	title := "您有新的待办：" + nodeName
	bizType := strings.TrimSpace(evt.BizType)
	if bizType == "" {
		bizType = "workflow"
	}
	bizID := strings.TrimSpace(evt.BizID)
	if bizID == "" {
		// 业务流程未带业务单号时，用事件 ID 兜底，保证可回溯。 | When the business process does not include a business order number, use the event ID as a fallback to ensure traceability.
		bizID = eventID
	}
	arriveTime := strings.TrimSpace(evt.CreateTime)
	if arriveTime == "" {
		arriveTime = s.now().Format(time.RFC3339)
	}
	content := fmt.Sprintf("流程「%s」的节点「%s」已到达，业务单号 %s/%s，到达时间：%s，请及时处理。",
		taskProcessLabel(evt), nodeName, bizType, bizID, arriveTime)
	if bizTitle := strings.TrimSpace(evt.BizTitle); bizTitle != "" {
		content = fmt.Sprintf("%s（%s）", content, bizTitle)
	}

	now := s.now()
	id, err := idgen.NextID()
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to generate message primary key: %v", err)
	}
	sendTime := now
	msg := &model.Message{
		ID:           id,
		TenantID:     evt.TenantID,
		TemplateCode: TemplateTaskCreated,
		Channel:      model.ChannelInbox,
		ReceiverID:   receiver,
		Title:        title,
		Content:      content,
		BizType:      bizType,
		BizID:        bizID,
		Status:       model.StatusUnread,
		SendStatus:   model.SendStatusSuccess,
		CreateTime:   now,
		SendTime:     &sendTime,
	}
	if err := s.repo.CreateMessage(ctx, msg); err != nil {
		return nil, translate(err)
	}
	if err := s.appendSendLog(ctx, msg, now); err != nil {
		return nil, err
	}
	return msg, nil
}

// taskProcessLabel 返回流程的可读标识：流程名 > procKey > 流程实例 ID。 | taskProcessLabel returns a readable identifier of the process: process name > procKey > process instance ID.
func taskProcessLabel(evt TaskCreatedEvent) string {
	if name := strings.TrimSpace(evt.ProcessName); name != "" {
		return name
	}
	if key := strings.TrimSpace(evt.ProcKey); key != "" {
		return key
	}
	if evt.ProcessInstanceID > 0 {
		return strconv.FormatInt(evt.ProcessInstanceID, 10)
	}
	return "未知流程"
}
