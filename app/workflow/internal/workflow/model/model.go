// Package model 定义流程中心的领域模型，字段与 strata_wf 库表一一对应。 | Package model defines the domain model of the workflow center, fields correspond one-to-one with strata_wf database tables.
package model

import (
	"encoding/json"
	"time"

	"strata/pkg/mqx"
)

// 流程节点类型（wf_process_node.node_type）。 | Process node type (wf_process_node.node_type).
const (
	NodeTypeStart     = "START"
	NodeTypeApproval  = "APPROVAL"
	NodeTypeCC        = "CC"
	NodeTypeCondition = "CONDITION"
	NodeTypeParallel  = "PARALLEL"
	NodeTypeService   = "SERVICE"
	// NodeTypeAI AI 节点：由 ai 服务异步调用大模型产出结构化结果，不自动通过。 | NodeTypeAI AI node: asynchronously invokes the LLM via the ai service to produce structured output and is not auto-passed.
	NodeTypeAI  = "AI"
	NodeTypeEnd = "END"
)

// 多人审批模式（wf_process_node.multi_mode）。 | Multi-person approval mode (wf_process_node.multi_mode).
const (
	// MultiModeAny 或签：任一审批人通过即推进，其余待办自动取消。 | MultiModeAny or signature: Once any one approver passes, it moves forward, and the remaining pending tasks are automatically canceled.
	MultiModeAny = "ANY"
	// MultiModeAll 会签：全部审批人通过才推进。 | MultiModeAll Countersignature: advance only if all approvers approve.
	MultiModeAll = "ALL"
)

// 流程定义状态（wf_process_def.status）。 | Process definition status (wf_process_def.status).
const (
	DefStatusDraft     = "DRAFT"
	DefStatusPublished = "PUBLISHED"
	DefStatusOffline   = "OFFLINE"
)

// 流程实例状态（wf_process_inst.status）。 | Process instance status (wf_process_inst.status).
const (
	InstStatusRunning  = "RUNNING"
	InstStatusApproved = "APPROVED"
	InstStatusRejected = "REJECTED"
	InstStatusCanceled = "CANCELED"
)

// 流程任务状态（wf_process_task.status）。 | Process task status (wf_process_task.status).
const (
	TaskStatusPending  = "PENDING"
	TaskStatusApproved = "APPROVED"
	TaskStatusRejected = "REJECTED"
	TaskStatusCanceled = "CANCELED"
	// TaskStatusTransferred 表示任务已被转办给他人，原待办关闭。 | TaskStatusTransferred Indicates that the task has been reassigned to another, original pending task closed.
	TaskStatusTransferred = "TRANSFERRED"
)

// 审批动作（wf_process_record.action / wf_process_task.action）。 | Approval actions (wf_process_record.action / wf_process_task.action).
const (
	ActionStart    = "START"
	ActionApprove  = "APPROVE"
	ActionReject   = "REJECT"
	ActionCancel   = "CANCEL"
	ActionEnd      = "END"
	ActionAutoPass = "AUTO_PASS"
	ActionCreate   = "CREATE_TASK"
	// ActionAddSign 加签，ActionTransfer 转办，ActionResubmit 驳回后重提，ActionCC 抄送。 | ActionAddSign Add sign, ActionTransfer Transfer, ActionResubmit Resubmit after rejection, ActionCC CC.
	ActionAddSign  = "ADD_SIGN"
	ActionTransfer = "TRANSFER"
	ActionResubmit = "RESUBMIT"
	ActionCC       = "CC"
	// ActionAISuggest AI 节点建议/结果记录。 | ActionAISuggest AI node suggestion/result record.
	ActionAISuggest = "AI_SUGGEST"
)

// AI 任务状态（wf_ai_task.status）。 | AI task status (wf_ai_task.status).
const (
	AITaskStatusPending  = "PENDING"
	AITaskStatusDone     = "DONE"
	AITaskStatusFailed   = "FAILED"
	AITaskStatusCanceled = "CANCELED"
)

// 表单定义状态（wf_form_def.status）。 | Form definition status (wf_form_def.status).
const (
	FormStatusDraft     = "DRAFT"
	FormStatusPublished = "PUBLISHED"
)

// 流程事件（sys_outbox）。 | Workflow events (sys_outbox).
// 主题按命名口径 <prefix>.<域>.<事件>.v1 由 mqx.TopicFor 拼装，域与 app/ 目录同名（workflow）。 | The topic is assembled by mqx.TopicFor according to the naming convention <prefix>.<domain>.<event>.v1, where the domain is the same as the app/ directory (workflow).
var (
	// TopicProcessFinished 流程终态事件 topic。 | TopicProcessFinished Process final state event topic.
	TopicProcessFinished     = mqx.TopicFor("workflow.process.completed.v1")
	EventTypeProcessFinished = "workflow.process.completed"
	// TopicTaskCreated 待办任务创建事件 topic，每个审批人一条，用于站内消息提醒。 | TopicTaskCreated To-do task creation event topic, one for each approver, used for in-site message notifications.
	TopicTaskCreated     = mqx.TopicFor("workflow.task.created.v1")
	EventTypeTaskCreated = "workflow.task.created"
	// TopicAIWorkflowRequest 工作流 AI 任务请求事件 topic，由 ai 服务消费。 | TopicAIWorkflowRequest Workflow AI task request event topic, consumed by the ai service.
	TopicAIWorkflowRequest     = mqx.TopicFor("ai.workflow.request.v1")
	EventTypeAIWorkflowRequest = "ai.workflow.request"
)

// ProcessDef 是流程定义。 | ProcessDef is the workflow definition.
type ProcessDef struct {
	ID          int64     `json:"id"`
	TenantID    int64     `json:"tenant_id"`
	ProcKey     string    `json:"proc_key"`
	Name        string    `json:"name"`
	Version     int       `json:"version"`
	FormCode    *string   `json:"form_code"`
	OwnerSystem string    `json:"owner_system"`
	Status      string    `json:"status"`
	Remark      *string   `json:"remark"`
	CreateTime  time.Time `json:"create_time"`
	UpdateTime  time.Time `json:"update_time"`
}

// ProcessNode 是流程节点定义。 | ProcessNode is the definition of a process node.
type ProcessNode struct {
	ID            int64           `json:"id"`
	TenantID      int64           `json:"tenant_id"`
	DefID         int64           `json:"def_id"`
	NodeKey       string          `json:"node_key"`
	NodeName      string          `json:"node_name"`
	NodeType      string          `json:"node_type"`
	MultiMode     *string         `json:"multi_mode"`
	AssigneeType  *string         `json:"assignee_type"`
	AssigneeValue json.RawMessage `json:"assignee_value,omitempty"`
	TimeoutHours  *int            `json:"timeout_hours"`
	TimeoutAction *string         `json:"timeout_action"`
	ServiceTopic  *string         `json:"service_topic"`
	AllowReject   int8            `json:"allow_reject"`
	SortNo        int             `json:"sort_no"`
	// PositionX 画布横坐标，用于可视化流程设计器还原节点位置。 | PositionX Canvas X-coordinate, used to restore node position in visual process designer.
	PositionX int `json:"position_x"`
	// PositionY 画布纵坐标，用于可视化流程设计器还原节点位置。 | PositionY Canvas vertical coordinate, used to restore node positions in the visual process designer.
	PositionY int `json:"position_y"`
	// AIConfig 是 AI 节点配置（仅 node_type=AI 时非空）。 | AIConfig is the AI node configuration (non-empty only when node_type=AI).
	AIConfig json.RawMessage `json:"ai_config,omitempty"`
}

// IsApproval 判断节点是否需要人工审批。 | IsApproval Determine whether the node requires manual approval.
func (n *ProcessNode) IsApproval() bool { return n.NodeType == NodeTypeApproval }

// IsAllMode 判断节点是否为会签。 | IsAllMode determines whether the node is a countersign.
func (n *ProcessNode) IsAllMode() bool {
	return n.MultiMode != nil && *n.MultiMode == MultiModeAll
}

// AllowRejectEnabled 判断节点是否允许驳回后回退上一审批节点。 | AllowRejectEnabled Determine whether the node allows rejection and rollback to the previous approval node.
func (n *ProcessNode) AllowRejectEnabled() bool { return n.AllowReject == 1 }

// ProcessEdge 是流程连线定义。 | ProcessEdge is the definition of the process connection.
type ProcessEdge struct {
	ID            int64   `json:"id"`
	DefID         int64   `json:"def_id"`
	SourceKey     string  `json:"source_key"`
	TargetKey     string  `json:"target_key"`
	ConditionExpr *string `json:"condition_expr"`
	Priority      int     `json:"priority"`
}

// ProcessInst 是流程实例。 | ProcessInst is the workflow instance.
type ProcessInst struct {
	ID               int64           `json:"id"`
	TenantID         int64           `json:"tenant_id"`
	OrgID            int64           `json:"org_id"`
	OrgPath          string          `json:"org_path"`
	ProcKey          string          `json:"proc_key"`
	DefID            int64           `json:"def_id"`
	DefVersion       int             `json:"def_version"`
	BizType          string          `json:"biz_type"`
	BusinessKey      string          `json:"business_key"`
	BizTitle         *string         `json:"biz_title"`
	InitiatorID      int64           `json:"initiator_id"`
	InitiatorOrgPath *string         `json:"initiator_org_path"`
	Status           string          `json:"status"`
	CurrentNodeKey   *string         `json:"current_node_key"`
	FormData         json.RawMessage `json:"form_data,omitempty"`
	// OriginInstID 指向驳回后重提的来源实例，首次发起为 nil。 | OriginInstID points to the source instance that is resubmitted after being rejected, and is nil for the initial submission.
	OriginInstID *int64     `json:"origin_inst_id,omitempty"`
	StartTime    time.Time  `json:"start_time"`
	EndTime      *time.Time `json:"end_time"`
	UpdateTime   time.Time  `json:"update_time"`
}

// ProcessTask 是流程任务（待办）。 | ProcessTask Is a process task (pending).
type ProcessTask struct {
	ID            int64           `json:"id"`
	TenantID      int64           `json:"tenant_id"`
	InstID        int64           `json:"inst_id"`
	NodeKey       string          `json:"node_key"`
	NodeName      string          `json:"node_name"`
	AssigneeID    int64           `json:"assignee_id"`
	AssigneeOrgID *int64          `json:"assignee_org_id"`
	Status        string          `json:"status"`
	MultiMode     *string         `json:"multi_mode"`
	Action        *string         `json:"action"`
	Opinion       *string         `json:"opinion"`
	Attachments   json.RawMessage `json:"attachments,omitempty"`
	Deadline      *time.Time      `json:"deadline"`
	CreateTime    time.Time       `json:"create_time"`
	FinishTime    *time.Time      `json:"finish_time"`
}

// ProcessRecord 是审批记录。 | ProcessRecord is an approval record.
type ProcessRecord struct {
	ID          int64           `json:"id"`
	TenantID    int64           `json:"tenant_id"`
	InstID      int64           `json:"inst_id"`
	NodeKey     string          `json:"node_key"`
	NodeName    string          `json:"node_name"`
	TaskID      *int64          `json:"task_id"`
	OperatorID  *int64          `json:"operator_id"`
	Action      string          `json:"action"`
	Opinion     *string         `json:"opinion"`
	Attachments json.RawMessage `json:"attachments,omitempty"`
	CreateTime  time.Time       `json:"create_time"`
}

// ProcessVar 是流程变量，供条件表达式求值使用。 | ProcessVar is the workflow variable, used for evaluating conditional expressions.
type ProcessVar struct {
	ID       int64           `json:"id"`
	InstID   int64           `json:"inst_id"`
	VarKey   string          `json:"var_key"`
	VarValue json.RawMessage `json:"var_value,omitempty"`
}

// FormDef 是表单定义，SchemaJSON 存 JSON Schema。 | FormDef is the form definition, and SchemaJSON stores the JSON Schema.
type FormDef struct {
	ID         int64           `json:"id"`
	TenantID   int64           `json:"tenant_id"`
	Code       string          `json:"code"`
	Name       string          `json:"name"`
	SchemaJSON json.RawMessage `json:"schema_json,omitempty"`
	Version    int             `json:"version"`
	Status     string          `json:"status"`
	CreateTime time.Time       `json:"create_time"`
	UpdateTime time.Time       `json:"update_time"`
}

// ProcessCC 是抄送记录。 | ProcessCC Is a CC record.
type ProcessCC struct {
	ID         int64     `json:"id"`
	TenantID   int64     `json:"tenant_id"`
	InstID     int64     `json:"inst_id"`
	UserID     int64     `json:"user_id"`
	ReadFlag   int8      `json:"read_flag"`
	CreateTime time.Time `json:"create_time"`
}

// CcItem 是抄送列表项，附带实例摘要便于前端展示。 | CcItem is a CC list item, accompanied by an instance summary for easier front-end display.
type CcItem struct {
	ProcessCC
	ProcKey    string  `json:"proc_key"`
	BizTitle   *string `json:"biz_title"`
	InstStatus string  `json:"inst_status"`
}

// AITask 是流程 AI 节点任务（wf_ai_task）。 | AITask is a workflow AI node task (wf_ai_task).
type AITask struct {
	ID       int64  `json:"id"`
	TenantID int64  `json:"tenant_id"`
	InstID   int64  `json:"inst_id"`
	NodeKey  string `json:"node_key"`
	NodeName string `json:"node_name,omitempty"`
	// TaskType 是节点 ai_config.task_type，仅详情回填，不落库。 | TaskType is the node ai_config.task_type, filled on detail only, not stored.
	TaskType         string          `json:"task_type,omitempty"`
	Attempt          int             `json:"attempt"`
	Status           string          `json:"status"`
	FailOpen         bool            `json:"fail_open"`
	TimeoutSeconds   int             `json:"timeout_seconds"`
	Model            *string         `json:"model"`
	PromptTokens     int             `json:"prompt_tokens"`
	CompletionTokens int             `json:"completion_tokens"`
	DurationMs       int             `json:"duration_ms"`
	Result           json.RawMessage `json:"result,omitempty"`
	ErrorMsg         string          `json:"error_msg,omitempty"`
	CreateTime       time.Time       `json:"create_time"`
	UpdateTime       time.Time       `json:"update_time"`
}

// DataScope 是跨库读取的 IAM 角色数据权限配置，供组织过滤条件解析使用。 | DataScope Configuration of IAM role data permissions for cross-database reading, used for parsing organizational filter conditions.
type DataScope struct {
	ID        int64   `json:"id"`
	TenantID  int64   `json:"tenant_id"`
	RoleID    int64   `json:"role_id"`
	ScopeType string  `json:"scope_type"`
	OrgIDs    []int64 `json:"org_ids"`
}
