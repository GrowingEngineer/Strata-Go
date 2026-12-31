package service

import (
	"context"
	"encoding/json"
	"time"

	"platform/app/workflow/internal/workflow/model"
	"platform/pkg/authx"
	"platform/pkg/dbx"
	"platform/pkg/errcode"
)

// CheckInput 是审批与驳回的入参。 | CheckInput is the input for approval and rejection.
type CheckInput struct {
	Opinion     string          `json:"opinion"`
	Attachments json.RawMessage `json:"attachments,omitempty"`
}

// timeNow 便于统一时间来源。 | timeNow facilitates a unified time source.
func timeNow() time.Time { return time.Now() }

// ListTodo 分页查询当前登录人的待办任务。 | ListTodo tabs to query the current login's to-do tasks.
func (s *Service) ListTodo(ctx context.Context, claims *authx.Claims, page dbx.PageReq) (dbx.PageResp[model.ProcessTask], error) {
	return s.listAssigneeTasks(ctx, claims, page, []string{model.TaskStatusPending})
}

// ListDone 分页查询当前登录人的已办任务。 | ListDone pagination query the tasks completed by the current login.
func (s *Service) ListDone(ctx context.Context, claims *authx.Claims, page dbx.PageReq) (dbx.PageResp[model.ProcessTask], error) {
	return s.listAssigneeTasks(ctx, claims, page, []string{
		model.TaskStatusApproved, model.TaskStatusRejected, model.TaskStatusCanceled,
	})
}

// listAssigneeTasks 按审批人与状态集合分页查询任务。 | listAssigneeTasks paginates tasks by approver and status set.
func (s *Service) listAssigneeTasks(ctx context.Context, claims *authx.Claims,
	page dbx.PageReq, statuses []string) (dbx.PageResp[model.ProcessTask], error) {
	if claims == nil {
		return dbx.PageResp[model.ProcessTask]{}, errcode.New(errcode.CodeUnauthenticated, "缺少登录信息")
	}
	normalized := page.Normalize()
	items, total, err := s.repo.ListTasksByAssignee(ctx, nil, claims.CompanyID, claims.UserID,
		statuses, normalized.Offset(), normalized.Limit())
	if err != nil {
		return dbx.PageResp[model.ProcessTask]{}, translateRepoErr(err, "查询任务失败")
	}
	return dbx.NewPageResp(items, total, normalized), nil
}

// ApproveTask 审批通过。 | ApproveTask approves a task.
func (s *Service) ApproveTask(ctx context.Context, claims *authx.Claims, taskID int64, in CheckInput) (*InstanceDetail, error) {
	return s.check(ctx, claims, taskID, true, in)
}

// RejectTask 审批驳回。 | RejectTask approval rejection.
func (s *Service) RejectTask(ctx context.Context, claims *authx.Claims, taskID int64, in CheckInput) (*InstanceDetail, error) {
	return s.check(ctx, claims, taskID, false, in)
}

// check 是审批与驳回的统一实现：校验归属、落任务与记录、按会签/或签推进实例。 | Check is a unified implementation of approval and rejection: verifying attribution, assigning tasks and records, and advancing cases by countersigning/or signing off.
func (s *Service) check(ctx context.Context, claims *authx.Claims, taskID int64, approve bool, in CheckInput) (*InstanceDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少登录信息")
	}
	tenantID := claims.CompanyID

	var instID int64
	err := s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		task, err := s.repo.GetTaskByID(ctx, tx, tenantID, taskID)
		if err != nil {
			return translateRepoErr(err, "任务不存在")
		}
		if task.AssigneeID != claims.UserID {
			return errcode.New(errcode.CodePermissionDenied, "无权处理该任务")
		}
		if task.Status != model.TaskStatusPending {
			return errcode.Newf(errcode.CodeFailedPrecondition, "任务状态为 %s，不能重复处理", task.Status)
		}
		inst, err := s.repo.GetInstByID(ctx, tx, tenantID, task.InstID)
		if err != nil {
			return translateRepoErr(err, "流程实例不存在")
		}
		if inst.Status != model.InstStatusRunning {
			return errcode.Newf(errcode.CodeFailedPrecondition, "流程实例状态为 %s，不能审批", inst.Status)
		}
		instID = inst.ID

		g, err := s.loadGraph(ctx, tx, inst.DefID)
		if err != nil {
			return err
		}
		node, ok := g.byKey[task.NodeKey]
		if !ok {
			return errcode.Newf(errcode.CodeFailedPrecondition, "节点 %s 未在流程定义中定义", task.NodeKey)
		}

		taskStatus := model.TaskStatusApproved
		action := model.ActionApprove
		if !approve {
			taskStatus = model.TaskStatusRejected
			action = model.ActionReject
		}
		affected, err := s.repo.FinishTask(ctx, tx, tenantID, task.ID, taskStatus, action,
			in.Opinion, in.Attachments, timeNow())
		if err != nil {
			return translateRepoErr(err, "处理任务失败")
		}
		if affected == 0 {
			return errcode.New(errcode.CodeConflict, "任务已被处理")
		}
		if err := s.writeRecord(ctx, tx, inst, task.NodeKey, task.NodeName, &task.ID,
			claims.UserID, action, in.Opinion, in.Attachments); err != nil {
			return translateRepoErr(err, "写入审批记录失败")
		}

		if approve {
			if node.IsAllMode() {
				pending, err := s.repo.CountPendingTasksAtNode(ctx, tx, tenantID, inst.ID, node.NodeKey)
				if err != nil {
					return translateRepoErr(err, "统计待办失败")
				}
				if pending > 0 {
					// 会签未全部通过，实例停留在当前节点。 | If countersignature is not fully approved, the instance stays at the current node.
					return s.repo.UpdateInstProgress(ctx, tx, inst)
				}
			} else {
				if err := s.repo.CancelTasksAtNode(ctx, tx, tenantID, inst.ID, node.NodeKey, task.ID); err != nil {
					return translateRepoErr(err, "关闭同节点其余待办失败")
				}
			}
			vars, err := s.repo.ListVarsByInst(ctx, tx, inst.ID)
			if err != nil {
				return translateRepoErr(err, "查询流程变量失败")
			}
			nextKey, err := s.next(ctx, g, task.NodeKey, buildEnv(inst, vars))
			if err != nil {
				return err
			}
			return s.advanceFrom(ctx, tx, inst, g, nextKey, vars)
		}

		// 驳回：关闭同节点其余待办，按节点配置决定回退上一节点或直接结束。 | Rejection: closes other pending tasks at the same node, and either reverts to the previous node or ends directly according to node configuration.
		if err := s.repo.CancelTasksAtNode(ctx, tx, tenantID, inst.ID, node.NodeKey, task.ID); err != nil {
			return translateRepoErr(err, "关闭同节点其余待办失败")
		}
		if node.AllowRejectEnabled() {
			if prevKey := g.previousApprovalKey(node.NodeKey); prevKey != "" {
				if prev := g.byKey[prevKey]; prev != nil {
					return s.enterApprovalNode(ctx, tx, inst, prev)
				}
			}
		}
		return s.finishInst(ctx, tx, inst, g, model.InstStatusRejected)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInstance(ctx, claims, instID)
}
