package service

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"

	"strata/pkg/errcode"
	"strata/pkg/remote"
)

// WorkflowInstance 是 workflow 实例的本地投影，只声明 OA 需要的字段。 | WorkflowInstance is the local projection of the workflow instance, only declaring the fields required by OA.
type WorkflowInstance struct {
	ID             int64      `json:"id"`
	TenantID       int64      `json:"tenant_id"`
	OrgID          int64      `json:"org_id"`
	OrgPath        string     `json:"org_path"`
	ProcKey        string     `json:"proc_key"`
	BizType        string     `json:"biz_type"`
	BusinessKey    string     `json:"business_key"`
	BizTitle       string     `json:"biz_title"`
	InitiatorID    int64      `json:"initiator_id"`
	Status         string     `json:"status"`
	CurrentNodeKey string     `json:"current_node_key"`
	StartTime      *time.Time `json:"start_time"`
	EndTime        *time.Time `json:"end_time"`
}

// WorkflowTask 是审批任务的本地投影。 | WorkflowTask is a local projection of the approval task.
type WorkflowTask struct {
	ID         int64      `json:"id"`
	NodeKey    string     `json:"node_key"`
	NodeName   string     `json:"node_name"`
	AssigneeID int64      `json:"assignee_id"`
	Status     string     `json:"status"`
	Action     *string    `json:"action"`
	Opinion    *string    `json:"opinion"`
	CreateTime time.Time  `json:"create_time"`
	FinishTime *time.Time `json:"finish_time"`
}

// WorkflowRecord 是审批记录的本地投影，用作审批时间线。 | WorkflowRecord is a local projection of the approval record, used for the approval timeline.
type WorkflowRecord struct {
	ID         int64     `json:"id"`
	NodeKey    string    `json:"node_key"`
	NodeName   string    `json:"node_name"`
	OperatorID *int64    `json:"operator_id"`
	Action     string    `json:"action"`
	Opinion    *string   `json:"opinion"`
	CreateTime time.Time `json:"create_time"`
}

// WorkflowDetail 对应 workflow GET /instances/{id} 的 data。 | WorkflowDetail corresponds to the data of workflow GET /instances/{id}.
type WorkflowDetail struct {
	Inst    *WorkflowInstance `json:"inst"`
	Tasks   []WorkflowTask    `json:"tasks"`
	Records []WorkflowRecord  `json:"records"`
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

// DictItem 是 basedata 字典条目返回值。 | DictItem is the return value of a basedata dictionary entry.
type DictItem struct {
	ID        int64  `json:"id"`
	DictCode  string `json:"dict_code"`
	ItemValue string `json:"item_value"`
	ItemLabel string `json:"item_label"`
	Status    int    `json:"status"`
}

// FileMeta 是 file 服务元数据的本地投影。 | FileMeta is the local projection of file service metadata.
type FileMeta struct {
	ID       int64  `json:"id"`
	FileName string `json:"file_name"`
	Size     int64  `json:"size"`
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
	if detail.Inst == nil {
		return nil, errcode.New(errcode.CodeInternal, "workflow did not return a process instance")
	}
	return &detail, nil
}

// getInstance 查询流程实例详情（含审批时间线）。 | getInstance queries the process instance details (including the approval timeline).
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

// workflowDirect 直连 workflow 服务，仅用于后台轮询：服务令牌不是 iam 会话， | workflowDirect directly connects to the workflow service and is only used for backend polling: the service token is not an IAM session.
// 无法通过 gateway 的 Redis 会话校验，因此后台任务改走服务内网直连（workflow 侧只校验 JWT 签名）。 | Cannot verify the gateway's Redis session, so the background task is switched to direct connection to the service intranet (workflow only verifies JWT signature).
type workflowDirect struct {
	c *remote.Client
}

// getInstance 直连查询流程实例详情（含审批时间线）。 | getInstance directly connects to query process instance details (including approval timeline).
func (w *workflowDirect) getInstance(ctx context.Context, token string, instID int64) (*WorkflowDetail, error) {
	var detail WorkflowDetail
	path := "/api/v1/workflow/instances/" + strconv.FormatInt(instID, 10)
	if err := w.c.Get(ctx, token, path, nil, &detail); err != nil {
		return nil, err
	}
	if detail.Inst == nil {
		return nil, errcode.New(errcode.CodeInternal, "oa: workflow did not return a process instance")
	}
	return &detail, nil
}

// basedataClient 通过 gateway 调用 basedata 服务。 | basedataClient calls basedata service via gateway.
type basedataClient struct {
	c *remote.Client
}

// nextSerial 取业务单号。 | nextSerial obtains the business order number.
func (b *basedataClient) nextSerial(ctx context.Context, token, bizType string) (*SerialNumber, error) {
	var serial SerialNumber
	path := "/api/v1/basedata/serials/" + url.PathEscape(bizType) + "/next"
	if err := b.c.Post(ctx, token, path, nil, &serial); err != nil {
		return nil, err
	}
	if serial.Serial == "" {
		return nil, errcode.New(errcode.CodeInternal, "basedata did not return a document number")
	}
	return &serial, nil
}

// dictItems 查询字典条目。 | dictItems queries dictionary entries.
func (b *basedataClient) dictItems(ctx context.Context, token, code string) ([]DictItem, error) {
	var items []DictItem
	path := "/api/v1/basedata/dicts/" + url.PathEscape(code) + "/items"
	if err := b.c.Get(ctx, token, path, nil, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// fileClient 通过 gateway 调用 file 服务，用于校验附件 file_id 是否真实存在。 | fileClient calls the file service via gateway, used to verify if an attachment file_id actually exists.
type fileClient struct {
	c *remote.Client
}

// metadata 查询文件元数据。 | metadata queries file metadata.
func (f *fileClient) metadata(ctx context.Context, token string, fileID int64) (*FileMeta, error) {
	var meta FileMeta
	path := "/api/v1/file/files/" + strconv.FormatInt(fileID, 10)
	if err := f.c.Get(ctx, token, path, nil, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// validateAttachments 校验公文的附件 file_id 均存在，最多 20 个。 | validateAttachments Check that all attachments of the official document exist, with a maximum of 20 files.
func (f *fileClient) validateAttachments(ctx context.Context, token string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > 20 {
		return errcode.New(errcode.CodeInvalidArgument, "attachments cannot exceed 20 files")
	}
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return errcode.Newf(errcode.CodeInvalidArgument, "invalid attachment file_id: %v", strconv.FormatInt(id, 10))
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if _, err := f.metadata(ctx, token, id); err != nil {
			return errcode.Newf(errcode.CodeInvalidArgument, "attachment does not exist or access is denied: %d", id).WithCause(err)
		}
	}
	return nil
}
