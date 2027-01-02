package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"strata/app/workflow/internal/workflow/model"
	"strata/app/workflow/internal/workflow/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// AITaskContextView 是 /internal/workflow/ai-tasks/{id}/context 的响应体。 | AITaskContextView is the response body of /internal/workflow/ai-tasks/{id}/context.
type AITaskContextView struct {
	TaskID      int64          `json:"task_id"`
	InstID      int64          `json:"inst_id"`
	TenantID    int64          `json:"tenant_id"`
	NodeKey     string         `json:"node_key"`
	NodeName    string         `json:"node_name,omitempty"`
	Attempt     int            `json:"attempt"`
	AIConfig    *aiConfigView  `json:"ai_config"`
	FormData    map[string]any `json:"form_data"`
	Vars        map[string]any `json:"vars"`
	InitiatorID int64          `json:"initiator_id"`
}

// AITaskResultInput 是 /internal/workflow/ai-tasks/{id}/result 的请求体。 | AITaskResultInput is the request body of /internal/workflow/ai-tasks/{id}/result.
type AITaskResultInput struct {
	Status           string          `json:"status"`
	Result           json.RawMessage `json:"result,omitempty"`
	ErrorMsg         string          `json:"error_msg,omitempty"`
	Model            string          `json:"model,omitempty"`
	PromptTokens     int             `json:"prompt_tokens"`
	CompletionTokens int             `json:"completion_tokens"`
	DurationMs       int             `json:"duration_ms"`
}

// enterAINode 进入 AI 节点：创建 wf_ai_task 并写入 outbox 事件，更新实例当前节点；节点不自动通过。 | enterAINode enters an AI node: creates a wf_ai_task and writes the outbox event, updates the instance current node; the node is not auto-passed.
func (s *Service) enterAINode(ctx context.Context, q dbx.Querier, inst *model.ProcessInst,
	node *model.ProcessNode) (*model.AITask, error) {
	cfg, err := validateAIConfig(node.NodeKey, node.AIConfig, s.opts.AIAllowedModels)
	if err != nil {
		return nil, err
	}
	attempt, err := s.repo.NextAITaskAttempt(ctx, q, inst.ID, node.NodeKey)
	if err != nil {
		return nil, translateRepoErr(err, "failed to calculate AI task attempt number")
	}
	now := time.Now()
	task := &model.AITask{
		TenantID:       inst.TenantID,
		InstID:         inst.ID,
		NodeKey:        node.NodeKey,
		Attempt:        attempt,
		Status:         model.AITaskStatusPending,
		FailOpen:       cfg.FailOpen,
		TimeoutSeconds: cfg.TimeoutSeconds,
		Model:          optionalString(cfg.Model),
		CreateTime:     now,
		UpdateTime:     now,
	}
	if err := s.repo.CreateAITask(ctx, q, task); err != nil {
		return nil, translateRepoErr(err, "failed to create AI task")
	}
	payload, err := json.Marshal(map[string]any{
		"task_id":   task.ID,
		"inst_id":   inst.ID,
		"node_key":  node.NodeKey,
		"attempt":   attempt,
		"tenant_id": inst.TenantID,
	})
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to serialize AI task event: %v", err)
	}
	rec := repo.OutboxRecord{
		EventID:   fmt.Sprintf("wf-ai-%d", task.ID),
		Topic:     model.TopicAIWorkflowRequest,
		EventType: model.EventTypeAIWorkflowRequest,
		Payload:   payload,
	}
	if err := s.repo.InsertOutbox(ctx, q, inst.TenantID, rec); err != nil {
		return nil, translateRepoErr(err, "failed to write AI task event")
	}
	nodeKey := node.NodeKey
	inst.CurrentNodeKey = &nodeKey
	if inst.Status == "" {
		inst.Status = model.InstStatusRunning
	}
	if err := s.repo.UpdateInstProgress(ctx, q, inst); err != nil {
		return nil, translateRepoErr(err, "failed to update instance progress")
	}
	return task, nil
}

// GetAITaskContext 组装 AI 任务上下文：任务信息、规范化 ai_config、表单数据、进程变量与发起人。 | GetAITaskContext assembles the AI task context: task info, normalized ai_config, form data, process variables and initiator.
func (s *Service) GetAITaskContext(ctx context.Context, taskID int64) (*AITaskContextView, error) {
	task, err := s.repo.GetAITaskByID(ctx, nil, taskID)
	if err != nil {
		return nil, translateRepoErr(err, "AI task does not exist")
	}
	if task.Status != model.AITaskStatusPending {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "AI task status is %s, not PENDING", task.Status)
	}
	inst, err := s.repo.GetInstByID(ctx, nil, task.TenantID, task.InstID)
	if err != nil {
		return nil, translateRepoErr(err, "process instance does not exist")
	}
	nodes, err := s.repo.ListNodesByDefID(ctx, nil, inst.DefID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process nodes")
	}
	var node *model.ProcessNode
	for i := range nodes {
		if nodes[i].NodeKey == task.NodeKey {
			node = &nodes[i]
			break
		}
	}
	if node == nil || node.NodeType != model.NodeTypeAI {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "node %s is not an AI node", task.NodeKey)
	}
	cfg, err := validateAIConfig(node.NodeKey, node.AIConfig, s.opts.AIAllowedModels)
	if err != nil {
		return nil, err
	}

	formData := decodeObject(inst.FormData)
	if formData == nil {
		formData = map[string]any{}
	}
	vars := map[string]any{
		"initiator_id": inst.InitiatorID,
		"org_id":       inst.OrgID,
		"tenant_id":    inst.TenantID,
		"proc_key":     inst.ProcKey,
		"biz_type":     inst.BizType,
		"business_key": inst.BusinessKey,
	}
	stored, err := s.repo.ListVarsByInst(ctx, nil, inst.ID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process variables")
	}
	for key, raw := range stored {
		vars[key] = decodeAny(raw)
	}
	return &AITaskContextView{
		TaskID:      task.ID,
		InstID:      inst.ID,
		TenantID:    inst.TenantID,
		NodeKey:     node.NodeKey,
		NodeName:    node.NodeName,
		Attempt:     task.Attempt,
		AIConfig:    cfg,
		FormData:    formData,
		Vars:        vars,
		InitiatorID: inst.InitiatorID,
	}, nil
}

// ApplyAITaskResult 处理 ai 服务回调的任务结果：仅 PENDING 任务生效（CAS）， | ApplyAITaskResult handles the task result callback from the ai service: only PENDING tasks take effect (CAS),
// DONE 写入 result_var、AI_SUGGEST 记录并推进流程；FAILED 在 fail_open=true 时记录 fallback 并推进，否则停留在该节点。 | DONE writes result_var, an AI_SUGGEST record, and advances the workflow; FAILED records a fallback and advances when fail_open=true, otherwise stays at the node.
func (s *Service) ApplyAITaskResult(ctx context.Context, taskID int64, in AITaskResultInput) (bool, error) {
	status := strings.ToUpper(strings.TrimSpace(in.Status))
	if status != "DONE" && status != "FAILED" {
		return false, errcode.New(errcode.CodeInvalidArgument, "status must be DONE or FAILED")
	}
	task, err := s.repo.GetAITaskByID(ctx, nil, taskID)
	if err != nil {
		return false, translateRepoErr(err, "AI task does not exist")
	}
	if task.Status != model.AITaskStatusPending {
		// 迟到或重复回调：幂等忽略。 | Late or duplicate callback: idempotently ignored.
		return false, nil
	}
	var resultRaw json.RawMessage
	if status == "DONE" {
		trimmed := bytes.TrimSpace(in.Result)
		if len(trimmed) == 0 || !json.Valid(trimmed) {
			return false, errcode.New(errcode.CodeInvalidArgument, "DONE result must be valid JSON")
		}
		resultRaw = append(json.RawMessage(nil), trimmed...)
	}

	now := time.Now()
	applied := false
	err = s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		if status == "DONE" {
			affected, err := s.repo.MarkAITaskDone(ctx, tx, task.ID, resultRaw, in.Model,
				in.PromptTokens, in.CompletionTokens, in.DurationMs, now)
			if err != nil {
				return err
			}
			if affected == 0 {
				return nil
			}
			applied = true
			return s.advanceAfterAI(ctx, tx, task, resultRaw, "", true)
		}
		affected, err := s.repo.MarkAITaskFailed(ctx, tx, task.ID, truncateRunes(in.ErrorMsg, 500), in.Model,
			in.PromptTokens, in.CompletionTokens, in.DurationMs, now)
		if err != nil {
			return err
		}
		if affected == 0 {
			return nil
		}
		applied = true
		if !task.FailOpen {
			// fail_open=false：保持停留在 AI 节点，等待管理员重试。 | fail_open=false: stay at the AI node awaiting administrator retry.
			return nil
		}
		return s.advanceAfterAI(ctx, tx, task, nil, truncateRunes(in.ErrorMsg, 120), false)
	})
	if err != nil {
		return false, translateRepoErr(err, "failed to process AI task result")
	}
	return applied, nil
}

// advanceAfterAI 在任务状态变更后推进流程：DONE 写入结果变量；FAILED 时写 fallback 记录且不写变量。 | advanceAfterAI advances the workflow after the task state changes: DONE writes the result variable; FAILED writes a fallback record without the variable.
func (s *Service) advanceAfterAI(ctx context.Context, tx dbx.Querier, task *model.AITask,
	result json.RawMessage, errMsg string, success bool) error {
	inst, err := s.repo.GetInstByID(ctx, tx, task.TenantID, task.InstID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil
		}
		return err
	}
	if inst.Status != model.InstStatusRunning || !atNode(inst, task.NodeKey) {
		// 实例已结束或已不在该节点：只更新任务状态，不推进流程。 | Instance finished or no longer at this node: update task state only, do not advance.
		return nil
	}
	g, err := s.loadGraph(ctx, tx, inst.DefID)
	if err != nil {
		return err
	}
	node, ok := g.byKey[task.NodeKey]
	if !ok || node.NodeType != model.NodeTypeAI {
		return errcode.Newf(errcode.CodeFailedPrecondition, "node %s is not an AI node", task.NodeKey)
	}
	cfg, err := validateAIConfig(node.NodeKey, node.AIConfig, s.opts.AIAllowedModels)
	if err != nil {
		return err
	}
	opinion := ""
	if success {
		if err := s.repo.SaveVars(ctx, tx, inst.ID, map[string]json.RawMessage{cfg.ResultVar: result}); err != nil {
			return err
		}
		opinion = fmt.Sprintf("%s: %s", cfg.TaskType, summarizeAIResult(result))
	} else {
		opinion = fmt.Sprintf("%s failed (%s); fail_open fallback continues", cfg.TaskType, errMsg)
	}
	if err := s.writeRecord(ctx, tx, inst, node.NodeKey, node.NodeName, nil,
		inst.InitiatorID, model.ActionAISuggest, opinion, nil); err != nil {
		return err
	}
	vars, err := s.repo.ListVarsByInst(ctx, tx, inst.ID)
	if err != nil {
		return err
	}
	nextKey, err := s.next(ctx, g, node.NodeKey, buildEnv(inst, vars))
	if err != nil {
		return err
	}
	return s.advanceFrom(ctx, tx, inst, g, nextKey, vars)
}

// atNode 判断实例当前是否停留在指定节点。 | atNode reports whether the instance currently stays at the given node.
func atNode(inst *model.ProcessInst, nodeKey string) bool {
	return inst != nil && inst.CurrentNodeKey != nil && *inst.CurrentNodeKey == nodeKey
}

// summarizeAIResult 生成 AI 结果的简短摘要（压缩空白并截断）。 | summarizeAIResult builds a short summary of the AI result (whitespace collapsed and truncated).
func summarizeAIResult(result json.RawMessage) string {
	compact := strings.Join(strings.Fields(string(result)), " ")
	if compact == "" {
		compact = "{}"
	}
	return truncateRunes(compact, 200)
}

// truncateRunes 按字符数截断字符串。 | truncateRunes truncates a string by rune count.
func truncateRunes(s string, max int) string {
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// SweepOverdueAITasks 扫描超时的 PENDING AI 任务（update_time + timeout_seconds + 10s < now）， | SweepOverdueAITasks scans overdue PENDING AI tasks (update_time + timeout_seconds + 10s < now),
// 置为 FAILED 并按 fail_open 执行 fallback 推进或停留在节点。 | marks them FAILED and either applies the fail_open fallback advance or stays at the node.
func (s *Service) SweepOverdueAITasks(ctx context.Context) (int, error) {
	now := time.Now()
	tasks, err := s.repo.ListOverdueAITasks(ctx, nil, now, 100)
	if err != nil {
		return 0, translateRepoErr(err, "failed to query timed-out AI tasks")
	}
	handled := 0
	var firstErr error
	for i := range tasks {
		if err := s.timeoutAITask(ctx, &tasks[i], now); err != nil {
			slog.WarnContext(ctx, "workflow: 处理超时 AI 任务失败", "task_id", tasks[i].ID, "err", err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		handled++
	}
	return handled, firstErr
}

// timeoutAITask 把单个超时任务置为 FAILED，并在 fail_open=true 时写 fallback 记录并推进流程。 | timeoutAITask marks one overdue task FAILED and, when fail_open=true, writes a fallback record and advances the workflow.
func (s *Service) timeoutAITask(ctx context.Context, task *model.AITask, now time.Time) error {
	marked := false
	if err := s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		affected, err := s.repo.MarkAITaskFailed(ctx, tx, task.ID, "timeout", "", 0, 0, 0, now)
		if err != nil {
			return err
		}
		marked = affected == 1
		return nil
	}); err != nil {
		return err
	}
	if !marked || !task.FailOpen {
		return nil
	}
	// fallback 推进使用独立事务：即使推进失败，任务也已置为 FAILED 不会重复超时扫描。 | Fallback advancement uses a separate transaction: even if advancement fails, the task stays FAILED and will not be swept again.
	return s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		inst, err := s.repo.GetInstByID(ctx, tx, task.TenantID, task.InstID)
		if err != nil {
			if errors.Is(err, repo.ErrNotFound) {
				return nil
			}
			return err
		}
		if inst.Status != model.InstStatusRunning || !atNode(inst, task.NodeKey) {
			return nil
		}
		g, err := s.loadGraph(ctx, tx, inst.DefID)
		if err != nil {
			return err
		}
		node, ok := g.byKey[task.NodeKey]
		if !ok || node.NodeType != model.NodeTypeAI {
			return nil
		}
		cfg, err := validateAIConfig(node.NodeKey, node.AIConfig, s.opts.AIAllowedModels)
		if err != nil {
			return err
		}
		opinion := fmt.Sprintf("%s timed out after %ds; fail_open fallback continues", cfg.TaskType, task.TimeoutSeconds)
		if err := s.writeRecord(ctx, tx, inst, node.NodeKey, node.NodeName, nil,
			inst.InitiatorID, model.ActionAISuggest, opinion, nil); err != nil {
			return err
		}
		vars, err := s.repo.ListVarsByInst(ctx, tx, inst.ID)
		if err != nil {
			return err
		}
		nextKey, err := s.next(ctx, g, node.NodeKey, buildEnv(inst, vars))
		if err != nil {
			return err
		}
		return s.advanceFrom(ctx, tx, inst, g, nextKey, vars)
	})
}

// StartAISweeper 启动后台扫描：每 30 秒处理一次超时的 AI 任务。 | StartAISweeper starts the background sweep: processes overdue AI tasks every 30 seconds.
func (s *Service) StartAISweeper(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				handled, err := s.SweepOverdueAITasks(ctx)
				if err != nil {
					slog.WarnContext(ctx, "workflow: AI 任务超时扫描存在失败项", "handled", handled, "err", err)
				} else if handled > 0 {
					slog.InfoContext(ctx, "workflow: AI 任务超时扫描完成", "handled", handled)
				}
			}
		}
	}()
}

// RetryAITask 管理员重试失败的 AI 任务：实例仍停留在该 AI 节点时创建 attempt+1 的新任务并重新投递事件。 | RetryAITask lets an administrator retry a failed AI task: creates an attempt+1 task and re-emits the event when the instance still stays at that AI node.
func (s *Service) RetryAITask(ctx context.Context, claims *authx.Claims, id int64) (*model.AITask, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if !claims.HasRole("super_admin") && !claims.HasRole("admin") {
		return nil, errcode.New(errcode.CodePermissionDenied, "only administrators can retry AI tasks")
	}
	task, err := s.repo.GetAITaskByID(ctx, nil, id)
	if err != nil {
		return nil, translateRepoErr(err, "AI task does not exist")
	}
	if task.TenantID != claims.CompanyID {
		return nil, errcode.New(errcode.CodeNotFound, "AI task does not exist")
	}
	if task.Status != model.AITaskStatusFailed {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "only FAILED AI tasks can be retried (current: %s)", task.Status)
	}
	var created *model.AITask
	err = s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		inst, err := s.repo.GetInstByID(ctx, tx, task.TenantID, task.InstID)
		if err != nil {
			return translateRepoErr(err, "process instance does not exist")
		}
		if inst.Status != model.InstStatusRunning {
			return errcode.Newf(errcode.CodeFailedPrecondition, "process instance is in status %s; retry is not allowed", inst.Status)
		}
		if !atNode(inst, task.NodeKey) {
			return errcode.New(errcode.CodeFailedPrecondition, "process instance is no longer at this AI node; cannot retry")
		}
		g, err := s.loadGraph(ctx, tx, inst.DefID)
		if err != nil {
			return err
		}
		node, ok := g.byKey[task.NodeKey]
		if !ok || node.NodeType != model.NodeTypeAI {
			return errcode.Newf(errcode.CodeFailedPrecondition, "node %s is not an AI node", task.NodeKey)
		}
		created, err = s.enterAINode(ctx, tx, inst, node)
		return err
	})
	if err != nil {
		return nil, translateRepoErr(err, "failed to retry AI task")
	}
	return created, nil
}
