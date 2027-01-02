package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"strata/app/ai/internal/ai/model"
	"strata/app/ai/internal/ai/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// PendingActionOutcome 是 R1 工具调用返回给 MCP 客户端的待确认信息。 | PendingActionOutcome is the pending confirmation info returned to the MCP client for an R1 tool call.
type PendingActionOutcome struct {
	Status     string `json:"status"`
	ActionID   int64  `json:"action_id"`
	Summary    string `json:"summary"`
	ExpiresAt  string `json:"expires_at"`
	ConfirmURL string `json:"confirm_url"`
}

// CreatePendingAction 为 R1 工具创建待确认动作并写入 PENDING_CONFIRM 审计记录。 | CreatePendingAction creates a pending action for an R1 tool and writes a PENDING_CONFIRM audit row.
func (s *Service) CreatePendingAction(ctx context.Context, principal *PATPrincipal, tool *model.Tool,
	args map[string]any, cc CallSource) (*PendingActionOutcome, error) {
	if principal == nil || principal.Claims == nil || principal.PAT == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing caller information")
	}
	if tool == nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, "tool does not exist")
	}
	if len(args) == 0 {
		args = map[string]any{}
	}
	rawArgs, err := json.Marshal(args)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to serialize parameters: %v", err)
	}
	now := s.now()
	summary := truncateRunes(summarizeAction(tool, args), 500)
	cc.Source = model.SourceMCP
	action := &model.PendingAction{
		ActorUserID:   principal.Claims.UserID,
		ActorUsername: principal.Claims.Username,
		ToolName:      tool.Name,
		Args:          rawArgs,
		Summary:       summary,
		Status:        model.ActionStatusPending,
		Source:        model.SourceMCP,
		SourceRef:     cc.SourceRef,
		ExpiresAt:     now.Add(s.opts.PendingActionTTL),
		CreateTime:    now,
		UpdateTime:    now,
	}
	if err := s.repo.CreatePendingAction(ctx, nil, action); err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to create pending action: %v", err)
	}

	auditCC := cc
	auditCC.SourceRef = strconv.FormatInt(action.ID, 10)
	argsSummary := truncateRunes(stringifyArgs(redactJSONValue(args)), 2000)
	s.recordCall(ctx, tool, principal.Claims, auditCC, argsSummary,
		truncateRunes(fmt.Sprintf("PENDING_CONFIRM action_id=%d summary=%s", action.ID, summary), 2000),
		model.CallStatusPendingConfirm, 0, 0, "")

	return &PendingActionOutcome{
		Status:     "PENDING_CONFIRM",
		ActionID:   action.ID,
		Summary:    summary,
		ExpiresAt:  action.ExpiresAt.Format(time.RFC3339),
		ConfirmURL: strings.TrimRight(s.opts.WebBaseURL, "/") + "/#/strata/ai-actions",
	}, nil
}

// summarizeAction 生成待确认动作的人类可读摘要。 | summarizeAction generates a human-readable summary for a pending action.
func summarizeAction(tool *model.Tool, args map[string]any) string {
	switch tool.Name {
	case "strata_create_leave_draft":
		return fmt.Sprintf("Create leave draft %s to %s",
			stringArg(args, "start_time"), stringArg(args, "end_time"))
	case "strata_create_expense_draft":
		summary := fmt.Sprintf("Create expense draft %s", stringArg(args, "expense_type"))
		if total := stringArg(args, "total_amount"); total != "" {
			summary += " total " + total
		}
		return summary
	default:
		return fmt.Sprintf("%s with args %s", tool.Name, truncateRunes(stringifyArgs(redactJSONValue(args)), 300))
	}
}

// ListActions 分页查询当前登录用户的待确认动作，可按状态筛选。 | ListActions paginates the current user's pending actions, optionally filtered by status.
func (s *Service) ListActions(ctx context.Context, claims *authx.Claims, status string,
	page dbx.PageReq) (dbx.PageResp[model.PendingAction], error) {
	if claims == nil {
		return dbx.PageResp[model.PendingAction]{}, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	normalized := page.Normalize()
	items, total, err := s.repo.ListPendingActions(ctx, nil, claims.UserID,
		sanitizeActionStatus(status), normalized.Offset(), normalized.Limit())
	if err != nil {
		return dbx.PageResp[model.PendingAction]{}, errcode.Newf(errcode.CodeInternal, "failed to query pending actions: %v", err)
	}
	return dbx.NewPageResp(items, total, normalized), nil
}

// sanitizeActionStatus 归一化状态筛选值，未知状态返回空串（不筛选）。 | sanitizeActionStatus normalizes the status filter; unknown values return empty (no filter).
func sanitizeActionStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case model.ActionStatusPending, model.ActionStatusConfirmed, model.ActionStatusExecuted,
		model.ActionStatusFailed, model.ActionStatusRejected, model.ActionStatusExpired:
		return strings.ToUpper(strings.TrimSpace(status))
	default:
		return ""
	}
}

// GetAction 查询当前登录用户自己的待确认动作详情。 | GetAction queries the current user's own pending action detail.
func (s *Service) GetAction(ctx context.Context, claims *authx.Claims, id int64) (*model.PendingAction, error) {
	action, err := s.loadOwnAction(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	return action, nil
}

// loadOwnAction 读取动作并校验归属；不存在返回 404，非本人返回 403。 | loadOwnAction loads an action and checks ownership; missing returns 404, non-owner returns 403.
func (s *Service) loadOwnAction(ctx context.Context, claims *authx.Claims, id int64) (*model.PendingAction, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if id <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid action ID")
	}
	action, err := s.repo.GetPendingActionByID(ctx, nil, id)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "pending action does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query pending actions: %v", err)
	}
	if action.ActorUserID != claims.UserID {
		return nil, errcode.New(errcode.CodePermissionDenied, "not authorized to operate another user's pending action")
	}
	return action, nil
}

// ConfirmAction 由本人确认并同步执行待确认动作：CAS 抢占保证只执行一次。 | ConfirmAction confirms and synchronously executes the pending action by the owner: CAS claiming guarantees single execution.
func (s *Service) ConfirmAction(ctx context.Context, claims *authx.Claims, id int64) (*model.PendingAction, error) {
	action, err := s.loadOwnAction(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	now := s.now()
	switch action.Status {
	case model.ActionStatusExecuted:
		// 重复确认：直接返回已执行结果，不重复执行。 | Duplicate confirmation: return the executed result without executing again.
		return action, nil
	case model.ActionStatusPending:
		if !now.Before(action.ExpiresAt) {
			_, _ = s.repo.MarkActionExpired(ctx, nil, action.ID)
			return nil, errcode.New(errcode.CodeGone, "EXPIRED: pending action has expired")
		}
	case model.ActionStatusExpired:
		return nil, errcode.New(errcode.CodeGone, "EXPIRED: pending action has expired")
	default:
		return nil, errcode.Newf(errcode.CodeConflict, "pending action is in status %s and cannot be confirmed", action.Status)
	}

	affected, err := s.repo.ClaimPendingAction(ctx, nil, action.ID, now)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to update pending action: %v", err)
	}
	if affected == 0 {
		latest, getErr := s.repo.GetPendingActionByID(ctx, nil, action.ID)
		if getErr != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "failed to query pending actions: %v", getErr)
		}
		if latest.Status == model.ActionStatusExecuted {
			return latest, nil
		}
		if latest.Status == model.ActionStatusExpired {
			return nil, errcode.New(errcode.CodeGone, "EXPIRED: pending action has expired")
		}
		return nil, errcode.Newf(errcode.CodeConflict, "pending action is in status %s and cannot be confirmed", latest.Status)
	}

	cc := CallSource{Source: action.Source, SourceRef: strconv.FormatInt(action.ID, 10)}
	auditTool := &model.Tool{Name: action.ToolName}
	actor := &model.ActorClaims{UserID: action.ActorUserID, Username: action.ActorUsername}

	tool, toolErr := s.repo.GetToolByName(ctx, nil, action.ToolName)
	if toolErr != nil || tool == nil {
		return s.failAction(ctx, action, auditTool, actor, cc, "tool not found")
	}
	auditTool = tool
	if !tool.Enabled {
		return s.failAction(ctx, action, auditTool, actor, cc, "tool is disabled")
	}
	if tool.RiskLevel == model.RiskR2 {
		return s.failAction(ctx, action, auditTool, actor, cc, "R2 tools are disabled in V1")
	}
	parsed, parseErr := ParseToolArgs(tool, action.Args)
	if parseErr != nil {
		return s.failAction(ctx, action, auditTool, actor, cc, describeToolError(i18n.FromContext(ctx), parseErr))
	}
	fresh, fetchErr := s.FetchActorClaims(ctx, action.ActorUserID)
	if fetchErr != nil {
		return s.failAction(ctx, action, auditTool, actor, cc, "fetch actor claims failed: "+describeToolError(i18n.FromContext(ctx), fetchErr))
	}
	if !fresh.Enabled() {
		return s.failAction(ctx, action, auditTool, actor, cc, "user is disabled")
	}

	execCtx, cancel := context.WithTimeout(ctx, s.opts.ConfirmTimeout)
	defer cancel()
	outcome := s.ExecuteTool(execCtx, tool, parsed.Args, fresh, cc)
	if outcome.IsError() {
		// 执行失败已由 ExecuteTool 写入 FAILED 审计，这里只更新动作状态。 | Execution failure is already audited as FAILED by ExecuteTool; only update the action state here.
		return s.markActionFailed(ctx, action, outcome.ErrorMsg)
	}
	resultSummary := truncateRunes(outcome.Text, 8000)
	if _, err := s.repo.MarkActionExecuted(ctx, nil, action.ID, resultSummary, s.now()); err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to update pending action: %v", err)
	}
	return s.repo.GetPendingActionByID(ctx, nil, action.ID)
}

// failAction 把已确认的动作置为 FAILED 并记录审计（内部错误时返回 500）。 | failAction marks a confirmed action FAILED and records the audit (returns 500 on internal errors).
func (s *Service) failAction(ctx context.Context, action *model.PendingAction, tool *model.Tool,
	actor *model.ActorClaims, cc CallSource, msg string) (*model.PendingAction, error) {
	// 未执行到工具即失败时补记一条 FAILED 审计，保证每次确认都可追溯。 | Record a FAILED audit when failing before tool execution so every confirmation is traceable.
	s.recordCall(ctx, tool, actor, cc, actionArgsSummary(action), "", model.CallStatusFailed, 0, 0, msg)
	return s.markActionFailed(ctx, action, msg)
}

// markActionFailed 把已确认的动作置为 FAILED 并返回最新记录。 | markActionFailed marks a confirmed action FAILED and returns the latest record.
func (s *Service) markActionFailed(ctx context.Context, action *model.PendingAction, msg string) (*model.PendingAction, error) {
	msg = truncateRunes(strings.TrimSpace(msg), 500)
	if msg == "" {
		msg = "execution failed"
	}
	if _, err := s.repo.MarkActionFailed(ctx, nil, action.ID, msg, s.now()); err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to update pending action: %v", err)
	}
	return s.repo.GetPendingActionByID(ctx, nil, action.ID)
}

// RejectAction 由本人拒绝对待确认动作。 | RejectAction rejects the pending action by the owner.
func (s *Service) RejectAction(ctx context.Context, claims *authx.Claims, id int64) (*model.PendingAction, error) {
	action, err := s.loadOwnAction(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if action.Status == model.ActionStatusPending && !now.Before(action.ExpiresAt) {
		_, _ = s.repo.MarkActionExpired(ctx, nil, action.ID)
		return nil, errcode.New(errcode.CodeGone, "EXPIRED: pending action has expired")
	}
	if action.Status == model.ActionStatusExpired {
		return nil, errcode.New(errcode.CodeGone, "EXPIRED: pending action has expired")
	}
	if action.Status != model.ActionStatusPending {
		return nil, errcode.Newf(errcode.CodeConflict, "pending action is in status %s and cannot be rejected", action.Status)
	}
	affected, err := s.repo.RejectPendingAction(ctx, nil, action.ID, claims.UserID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to update pending action: %v", err)
	}
	if affected == 0 {
		latest, getErr := s.repo.GetPendingActionByID(ctx, nil, action.ID)
		if getErr != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "failed to query pending actions: %v", getErr)
		}
		if latest.Status == model.ActionStatusExpired {
			return nil, errcode.New(errcode.CodeGone, "EXPIRED: pending action has expired")
		}
		return nil, errcode.Newf(errcode.CodeConflict, "pending action is in status %s and cannot be rejected", latest.Status)
	}
	cc := CallSource{Source: action.Source, SourceRef: strconv.FormatInt(action.ID, 10)}
	actor := &model.ActorClaims{UserID: claims.UserID, Username: claims.Username}
	s.recordCall(ctx, &model.Tool{Name: action.ToolName}, actor, cc, actionArgsSummary(action), "",
		model.CallStatusRejected, 0, 0, "")
	return s.repo.GetPendingActionByID(ctx, nil, action.ID)
}

// ExpireOverdueActions 把已过期的 PENDING 待确认动作批量置为 EXPIRED。 | ExpireOverdueActions batch-marks overdue PENDING actions EXPIRED.
func (s *Service) ExpireOverdueActions(ctx context.Context) (int64, error) {
	return s.repo.ExpirePendingActions(ctx, nil, s.now())
}

// actionArgsSummary 生成动作参数的脱敏摘要。 | actionArgsSummary builds the redacted summary of action arguments.
func actionArgsSummary(action *model.PendingAction) string {
	if action == nil || len(action.Args) == 0 {
		return "{}"
	}
	value := decodeArgsAny(action.Args)
	raw, err := json.Marshal(redactJSONValue(value))
	if err != nil {
		return "{}"
	}
	return truncateRunes(string(raw), 2000)
}

// decodeArgsAny 解析 JSON 参数为通用值（保留 json.Number）。 | decodeArgsAny parses JSON arguments into a generic value (keeping json.Number).
func decodeArgsAny(raw json.RawMessage) any {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	return value
}
