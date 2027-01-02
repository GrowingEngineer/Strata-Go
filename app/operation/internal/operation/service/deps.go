package service

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"strata/app/operation/internal/operation/model"
	"strata/pkg/authx"
	"strata/pkg/errcode"
	"strata/pkg/remote"
)

// 默认装配参数。 | Default assembly parameters.
const (
	// DefaultGatewayBaseURL 是 gateway 默认地址（业务请求统一经 gateway 进入）。 | DefaultGatewayBaseURL is the default address of the gateway (all business requests go through the gateway uniformly).
	DefaultGatewayBaseURL = "http://127.0.0.1:8080"
	// DefaultWorkflowDirectURL 是 workflow 服务内网直连地址，仅后台轮询使用。 | DefaultWorkflowDirectURL is the intranet direct connection address of the workflow service, used only for backend polling.
	DefaultWorkflowDirectURL = "http://127.0.0.1:8082"
	// DefaultPollInterval 是兜底轮询周期。 | DefaultPollInterval is the fallback polling interval.
	DefaultPollInterval = 60 * time.Second
	// DefaultRequestTimeout 是下游调用超时。 | DefaultRequestTimeout is the downstream call timeout.
	DefaultRequestTimeout = 5 * time.Second
	// DefaultPollerUserID 是后台轮询的服务身份用户 ID。 | DefaultPollerUserID is the service identity user ID for backend polling.
	DefaultPollerUserID = 1
	// SerialBizTypeProject 是项目编号取号的业务类型。 | SerialBizTypeProject is the business type for generating project numbers.
	SerialBizTypeProject = "PRJ"
	// SerialBizTypeContract 是合同编号取号的业务类型。 | SerialBizTypeContract is the business type for obtaining contract numbers.
	SerialBizTypeContract = "CONTRACT"
)

// Options 是服务装配参数。 | Options are service assembly parameters.
type Options struct {
	GatewayBaseURL    string
	WorkflowDirectURL string
	TokenSecret       string
	TokenIssuer       string
	ProcCodeContract  string
	PollInterval      time.Duration
	RequestTimeout    time.Duration
	PollerUserID      int64
}

// Identity 是当前请求调用者身份与数据权限范围。 | Identity is the identity of the current request caller and the scope of data permissions.
type Identity struct {
	TenantID int64
	UserID   int64
	OrgID    int64
	OrgPath  string
	Scope    authx.OrgFilter
	Token    string
}

// WorkflowInstance 是 workflow 实例的本地投影，只声明经营服务需要的字段。 | WorkflowInstance is the local projection of the workflow instance, only declaring the fields required by the business service.
type WorkflowInstance struct {
	ID          int64      `json:"id"`
	TenantID    int64      `json:"tenant_id"`
	OrgID       int64      `json:"org_id"`
	OrgPath     string     `json:"org_path"`
	ProcKey     string     `json:"proc_key"`
	BizType     string     `json:"biz_type"`
	BusinessKey string     `json:"business_key"`
	BizTitle    string     `json:"biz_title"`
	InitiatorID int64      `json:"initiator_id"`
	Status      string     `json:"status"`
	StartTime   *time.Time `json:"start_time"`
	EndTime     *time.Time `json:"end_time"`
}

// WorkflowDetail 对应 workflow GET /instances/{id} 的 data。 | WorkflowDetail corresponds to the data of workflow GET /instances/{id}.
type WorkflowDetail struct {
	Inst *WorkflowInstance `json:"inst"`
}

// StartInstInput 是调用 workflow 发起实例的入参。 | StartInstInput is the argument used to call the workflow initiating instance.
type StartInstInput struct {
	ProcKey     string                     `json:"proc_key"`
	BizType     string                     `json:"biz_type"`
	BusinessKey string                     `json:"business_key"`
	BizTitle    string                     `json:"biz_title"`
	FormData    json.RawMessage            `json:"form_data,omitempty"`
	Vars        map[string]json.RawMessage `json:"vars,omitempty"`
}

// SerialNumber 是 basedata 取号返回值。 | SerialNumber is the return value from basedata numbering.
type SerialNumber struct {
	Serial   string `json:"serial"`
	BizType  string `json:"biz_type"`
	Prefix   string `json:"prefix"`
	DatePart string `json:"date_part"`
	Value    int64  `json:"value"`
}

// workflowAPI 抽象流程相关下游调用，便于单测替换。 | workflowAPI abstracts downstream calls related to the workflow, facilitating unit test substitution.
type workflowAPI interface {
	startInstance(ctx context.Context, token string, in StartInstInput) (*WorkflowDetail, error)
	getInstance(ctx context.Context, token string, instID int64) (*WorkflowDetail, error)
	cancelInstance(ctx context.Context, token string, instID int64) error
}

// workflowDirectAPI 抽象直连 workflow 的实例查询能力。 | workflowDirectAPI abstracts the instance query capabilities of direct workflow connections.
type workflowDirectAPI interface {
	getInstance(ctx context.Context, token string, instID int64) (*WorkflowDetail, error)
}

// serialAPI 抽象 basedata 取号能力。 | serialAPI Abstract basedata number allocation capability.
type serialAPI interface {
	nextSerial(ctx context.Context, token, bizType string) (*SerialNumber, error)
}

// workflowClient 通过 gateway 调用 workflow 服务。 | workflowClient calls the workflow service through the gateway.
type workflowClient struct {
	c *remote.Client
}

// startInstance 发起流程实例。 | startInstance initiates the process instance.
func (w *workflowClient) startInstance(ctx context.Context, token string, in StartInstInput) (*WorkflowDetail, error) {
	var detail WorkflowDetail
	if err := w.c.Post(ctx, token, "/api/v1/workflow/instances", in, &detail); err != nil {
		return nil, err
	}
	if detail.Inst == nil || detail.Inst.ID <= 0 {
		return nil, errcode.New(errcode.CodeInternal, "workflow did not return a process instance")
	}
	return &detail, nil
}

// getInstance 查询流程实例详情。 | getInstance queries the process instance details.
func (w *workflowClient) getInstance(ctx context.Context, token string, instID int64) (*WorkflowDetail, error) {
	var detail WorkflowDetail
	path := "/api/v1/workflow/instances/" + strconv.FormatInt(instID, 10)
	if err := w.c.Get(ctx, token, path, nil, &detail); err != nil {
		return nil, err
	}
	if detail.Inst == nil {
		return nil, errcode.New(errcode.CodeInternal, "workflow did not return a process instance")
	}
	return &detail, nil
}

// cancelInstance 撤销流程实例。 | cancelInstance cancels a workflow instance.
func (w *workflowClient) cancelInstance(ctx context.Context, token string, instID int64) error {
	path := "/api/v1/workflow/instances/" + strconv.FormatInt(instID, 10) + "/cancel"
	return w.c.Post(ctx, token, path, nil, nil)
}

// workflowDirect 直连 workflow 服务，仅用于后台轮询：服务令牌不是 iam 登录会话， | workflowDirect directly connects to the workflow service and is only used for background polling: the service token is not an iam login session,
// 无法通过 gateway 的 Redis 会话校验，因此后台任务改走服务内网直连。 | Cannot pass gateway's Redis session verification, so backend tasks switch to intranet direct connection.
type workflowDirect struct {
	c *remote.Client
}

// getInstance 直连查询流程实例详情。 | getInstance directly queries the process instance details.
func (w *workflowDirect) getInstance(ctx context.Context, token string, instID int64) (*WorkflowDetail, error) {
	var detail WorkflowDetail
	path := "/api/v1/workflow/instances/" + strconv.FormatInt(instID, 10)
	if err := w.c.Get(ctx, token, path, nil, &detail); err != nil {
		return nil, err
	}
	if detail.Inst == nil {
		return nil, errcode.New(errcode.CodeInternal, "operation: workflow did not return a process instance")
	}
	return &detail, nil
}

// basedataClient 通过 gateway 调用 basedata 服务。 | basedataClient calls basedata service via gateway.
type basedataClient struct {
	c *remote.Client
}

// nextSerial 取业务单号。 | nextSerial obtains the business order number.
func (b *basedataClient) nextSerial(ctx context.Context, token, bizType string) (*SerialNumber, error) {
	var out struct {
		SerialNumber
		Item *SerialNumber `json:"item"`
	}
	path := "/api/v1/basedata/serials/" + bizType + "/next"
	if err := b.c.Post(ctx, token, path, map[string]any{}, &out); err != nil {
		return nil, err
	}
	serial := out.SerialNumber
	if out.Serial == "" && out.Item != nil {
		serial = *out.Item
	}
	if serial.Serial == "" {
		return nil, errcode.New(errcode.CodeInternal, "basedata did not return a document number")
	}
	return &serial, nil
}

// mapWorkflowStatus 把 workflow 实例状态映射为合同状态。 | mapWorkflowStatus maps the workflow instance status to the contract status.
// APPROVED/REJECTED/CANCELED 同名直接映射；WITHDRAWN 归并为 CANCELED； | APPROVED/REJECTED/CANCELED map directly to the same name; WITHDRAWN merges into CANCELED;
// 其余（RUNNING 等）返回空串表示无需落库。 | The rest (RUNNING, etc.) returning an empty string indicates that there is no need to write to the database.
func mapWorkflowStatus(status string) string {
	switch normalizeStatus(status) {
	case model.ContractStatusApproved:
		return model.ContractStatusApproved
	case model.ContractStatusRejected:
		return model.ContractStatusRejected
	case model.ContractStatusCanceled, "WITHDRAWN":
		return model.ContractStatusCanceled
	default:
		return ""
	}
}
