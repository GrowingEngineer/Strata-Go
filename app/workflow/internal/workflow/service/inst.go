package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"strata/app/workflow/internal/workflow/model"
	"strata/app/workflow/internal/workflow/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// InstanceDetail 是流程实例详情，含当前节点、任务与审批记录。 | InstanceDetail is the process instance details, including the current node, tasks, and approval records.
type InstanceDetail struct {
	Inst        *model.ProcessInst    `json:"inst"`
	CurrentNode *model.ProcessNode    `json:"current_node,omitempty"`
	Tasks       []model.ProcessTask   `json:"tasks"`
	Records     []model.ProcessRecord `json:"records"`
	// AITasks 是该实例的 AI 节点任务（含失败/超时/重试记录）。 | AITasks are the AI node tasks of the instance (including failure/timeout/retry records).
	AITasks []model.AITask `json:"ai_tasks,omitempty"`
}

// InstListFilter 是流程实例列表筛选条件。 | InstListFilter is a filter condition for the process instance list.
type InstListFilter struct {
	Status  string
	ProcKey string
}

// ListInstances 分页查询流程实例，并按当前登录人的数据权限过滤。 | ListInstances paginates and queries process instances, filtered by data permissions of the currently logged-in user.
func (s *Service) ListInstances(ctx context.Context, claims *authx.Claims,
	in InstListFilter, page dbx.PageReq) (dbx.PageResp[model.ProcessInst], error) {
	if claims == nil {
		return dbx.PageResp[model.ProcessInst]{}, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	filter, err := s.scope.Resolve(ctx, claims)
	if err != nil {
		return dbx.PageResp[model.ProcessInst]{}, translateRepoErr(err, "failed to parse data scope")
	}
	normalized := page.Normalize()
	query := repo.InstFilter{
		TenantID: claims.CompanyID,
		Status:   in.Status,
		ProcKey:  in.ProcKey,
		Offset:   normalized.Offset(),
		Limit:    normalized.Limit(),
	}
	switch filter.Scope {
	case authx.ScopeAll, authx.ScopeCompany:
		// 全租户/本公司范围不追加组织条件。 | For all-tenant/company-wide scope, no organization condition is appended.
	default:
		if len(filter.OrgIDs) > 0 {
			query.OrgIDs = filter.OrgIDs
		} else {
			query.SelfUserID = claims.UserID
		}
	}

	items, total, err := s.repo.ListInsts(ctx, nil, query)
	if err != nil {
		return dbx.PageResp[model.ProcessInst]{}, translateRepoErr(err, "failed to query process instances")
	}
	return dbx.NewPageResp(items, total, normalized), nil
}

// GetInstance 查询流程实例详情。 | GetInstance queries the details of the process instance.
func (s *Service) GetInstance(ctx context.Context, claims *authx.Claims, id int64) (*InstanceDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	tenantID := claims.CompanyID
	inst, err := s.repo.GetInstByID(ctx, nil, tenantID, id)
	if err != nil {
		return nil, translateRepoErr(err, "process instance does not exist")
	}
	tasks, err := s.repo.ListTasksByInst(ctx, nil, tenantID, inst.ID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process tasks")
	}
	records, err := s.repo.ListRecordsByInst(ctx, nil, tenantID, inst.ID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query approval records")
	}
	if err := s.ensureVisible(ctx, claims, inst, tasks); err != nil {
		return nil, err
	}

	var currentNode *model.ProcessNode
	var nodes []model.ProcessNode
	if inst.CurrentNodeKey != nil && *inst.CurrentNodeKey != "" {
		nodes, err = s.repo.ListNodesByDefID(ctx, nil, inst.DefID)
		if err != nil {
			return nil, translateRepoErr(err, "failed to query process nodes")
		}
		for i := range nodes {
			if nodes[i].NodeKey == *inst.CurrentNodeKey {
				currentNode = &nodes[i]
				break
			}
		}
	}
	aiTasks, err := s.repo.ListAITasksByInst(ctx, nil, tenantID, inst.ID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query AI tasks")
	}
	if len(aiTasks) > 0 {
		if nodes == nil {
			if nodes, err = s.repo.ListNodesByDefID(ctx, nil, inst.DefID); err != nil {
				return nil, translateRepoErr(err, "failed to query process nodes")
			}
		}
		nodeNames := make(map[string]string, len(nodes))
		nodeTaskTypes := make(map[string]string, len(nodes))
		for i := range nodes {
			nodeNames[nodes[i].NodeKey] = nodes[i].NodeName
			if len(nodes[i].AIConfig) > 0 {
				var cfg aiConfigView
				if err := json.Unmarshal(nodes[i].AIConfig, &cfg); err == nil {
					nodeTaskTypes[nodes[i].NodeKey] = cfg.TaskType
				}
			}
		}
		for i := range aiTasks {
			aiTasks[i].NodeName = nodeNames[aiTasks[i].NodeKey]
			aiTasks[i].TaskType = nodeTaskTypes[aiTasks[i].NodeKey]
		}
	}
	return &InstanceDetail{Inst: inst, CurrentNode: currentNode, Tasks: tasks, Records: records, AITasks: aiTasks}, nil
}

// ensureVisible 校验当前登录人是否有权查看该实例详情： | ensureVisible checks whether the current login user has permission to view the instance details:
// 数据权限为全租户/本公司、本人发起、本人是任一任务审批人、或实例组织在数据权限组织范围内均可查看。 | Data permission allows viewing across the tenant/company, initiated by oneself, or when the user is any task approver, or when the instance's organization is within the data-permission organization scope.
func (s *Service) ensureVisible(ctx context.Context, claims *authx.Claims,
	inst *model.ProcessInst, tasks []model.ProcessTask) error {
	if inst.InitiatorID == claims.UserID {
		return nil
	}
	for _, task := range tasks {
		if task.AssigneeID == claims.UserID {
			return nil
		}
	}
	if s.scope == nil {
		return errcode.New(errcode.CodePermissionDenied, "not authorized to view this process")
	}
	filter, err := s.scope.Resolve(ctx, claims)
	if err != nil {
		return translateRepoErr(err, "failed to parse data scope")
	}
	if filter.IsAll() || filter.Scope == authx.ScopeCompany {
		return nil
	}
	for _, orgID := range filter.OrgIDs {
		if orgID == inst.OrgID {
			return nil
		}
	}
	return errcode.New(errcode.CodePermissionDenied, "not authorized to view this process")
}

// CancelInstance 撤销流程实例，仅发起人可操作，且仅运行中的实例可撤销。 | CancelInstance cancels a process instance; only the initiator can operate, and only running instances can be canceled.
func (s *Service) CancelInstance(ctx context.Context, claims *authx.Claims, id int64) (*InstanceDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	tenantID := claims.CompanyID
	inst, err := s.repo.GetInstByID(ctx, nil, tenantID, id)
	if err != nil {
		return nil, translateRepoErr(err, "process instance does not exist")
	}
	if inst.InitiatorID != claims.UserID {
		return nil, errcode.New(errcode.CodePermissionDenied, "only the initiator can revoke this process")
	}
	if inst.Status != model.InstStatusRunning {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "revocation is not allowed in current status %s", inst.Status)
	}

	err = s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		if err := s.repo.CancelAllPendingTasks(ctx, tx, tenantID, inst.ID); err != nil {
			return err
		}
		if _, err := s.repo.CancelPendingAITasks(ctx, tx, tenantID, inst.ID, time.Now()); err != nil {
			return err
		}
		operatorID := claims.UserID
		if err := s.writeRecord(ctx, tx, inst, "", "", nil, operatorID, model.ActionCancel, "撤销流程", nil); err != nil {
			return err
		}
		return s.finishInst(ctx, tx, inst, nil, model.InstStatusCanceled)
	})
	if err != nil {
		return nil, translateRepoErr(err, "failed to revoke process")
	}
	return s.GetInstance(ctx, claims, inst.ID)
}

// ResubmitInstance 驳回后重新提交：复制原实例表单数据生成新实例，并通过 origin_inst_id 关联原实例。 | ResubmitInstance Reject and Resubmit: Copy the original instance's form data to create a new instance and associate the original instance via origin_inst_id.
func (s *Service) ResubmitInstance(ctx context.Context, claims *authx.Claims, id int64, in StartInstInput) (*InstanceDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	tenantID := claims.CompanyID
	origin, err := s.repo.GetInstByID(ctx, nil, tenantID, id)
	if err != nil {
		return nil, translateRepoErr(err, "process instance does not exist")
	}
	if origin.InitiatorID != claims.UserID {
		return nil, errcode.New(errcode.CodePermissionDenied, "only the initiator can resubmit this process")
	}
	if origin.Status != model.InstStatusRejected {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "resubmission is not allowed in current status %s; only REJECTED instances can be resubmitted", origin.Status)
	}

	formData := origin.FormData
	if len(in.FormData) > 0 {
		formData = in.FormData
	}
	// wf_process_inst 上有 (tenant_id, biz_type, business_key) 唯一索引， | wf_process_inst has (tenant_id, biz_type, business_key) unique indexes,
	// 重提必须换一个 business_key，否则会撞唯一键；调用方可显式指定。 | Re-submission must use a different business_key to avoid a unique key conflict; the caller can explicitly specify it.
	businessKey := strings.TrimSpace(in.BusinessKey)
	if businessKey == "" {
		businessKey = resubmitBusinessKey(origin.BusinessKey)
	}
	bizTitle := origin.BizTitle
	if title := strings.TrimSpace(in.BizTitle); title != "" {
		bizTitle = optionalString(title)
	}
	orgPath := claims.OrgPath
	inst := &model.ProcessInst{
		TenantID:         tenantID,
		OrgID:            origin.OrgID,
		OrgPath:          origin.OrgPath,
		ProcKey:          origin.ProcKey,
		DefID:            origin.DefID,
		DefVersion:       origin.DefVersion,
		BizType:          origin.BizType,
		BusinessKey:      businessKey,
		BizTitle:         bizTitle,
		InitiatorID:      claims.UserID,
		InitiatorOrgPath: optionalString(orgPath),
		Status:           model.InstStatusRunning,
		FormData:         formData,
		OriginInstID:     &origin.ID,
	}
	if err := s.launch(ctx, claims, inst, in.Vars); err != nil {
		return nil, err
	}
	return s.GetInstance(ctx, claims, inst.ID)
}

// resubmitBusinessKey 为驳回重提生成新的业务单号：原单号截断到 48 字符后追加 "-R"+秒级时间戳。 | resubmitBusinessKey generates a new business number for resubmission after rejection: the original number is truncated to 48 characters and appended with "-R" + second-level timestamp.
func resubmitBusinessKey(origin string) string {
	base := strings.TrimSpace(origin)
	base = strings.TrimSuffix(base, "/")
	const maxBase = 48
	if runes := []rune(base); len(runes) > maxBase {
		base = string(runes[:maxBase])
	}
	return fmt.Sprintf("%s-R%d", base, time.Now().Unix())
}
