package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"strata/app/workflow/internal/workflow/model"
	"strata/pkg/dbx"
)

const aiTaskColumns = `id, tenant_id, inst_id, node_key, attempt, status, fail_open, timeout_seconds,
	model, prompt_tokens, completion_tokens, duration_ms, result, error_msg, create_time, update_time`

// NextAITaskAttempt 返回某实例某节点下一个 AI 任务尝试序号（MAX(attempt)+1）。 | NextAITaskAttempt returns the next AI task attempt number for an instance node (MAX(attempt)+1).
func (r *Repo) NextAITaskAttempt(ctx context.Context, q dbx.Querier, instID int64, nodeKey string) (int, error) {
	var attempt int
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COALESCE(MAX(attempt), 0) + 1 FROM wf_ai_task WHERE inst_id = ? AND node_key = ?",
		instID, nodeKey).Scan(&attempt); err != nil {
		return 0, wrapErr(err)
	}
	return attempt, nil
}

// CreateAITask 写入一条 AI 节点任务。 | CreateAITask inserts an AI node task.
func (r *Repo) CreateAITask(ctx context.Context, q dbx.Querier, task *model.AITask) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	task.ID = id
	now := time.Now()
	if task.CreateTime.IsZero() {
		task.CreateTime = now
	}
	if task.UpdateTime.IsZero() {
		task.UpdateTime = task.CreateTime
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO wf_ai_task (id, tenant_id, inst_id, node_key, attempt, status, fail_open,
			timeout_seconds, model, prompt_tokens, completion_tokens, duration_ms, result, error_msg,
			create_time, update_time)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		task.ID, task.TenantID, task.InstID, task.NodeKey, task.Attempt, task.Status, task.FailOpen,
		task.TimeoutSeconds, argOrNilStr(task.Model), task.PromptTokens, task.CompletionTokens,
		task.DurationMs, rawArg(task.Result), argOrNilStr(optionalStr(task.ErrorMsg)),
		task.CreateTime, task.UpdateTime); err != nil {
		return wrapErr(err)
	}
	return nil
}

// GetAITaskByID 按主键查询 AI 节点任务。 | GetAITaskByID queries an AI node task by primary key.
func (r *Repo) GetAITaskByID(ctx context.Context, q dbx.Querier, id int64) (*model.AITask, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+aiTaskColumns+" FROM wf_ai_task WHERE id = ?", id)
	return scanAITask(row)
}

// ListAITasksByInst 查询实例下全部 AI 节点任务（按创建顺序）。 | ListAITasksByInst queries all AI node tasks under an instance (in creation order).
func (r *Repo) ListAITasksByInst(ctx context.Context, q dbx.Querier, tenantID, instID int64) ([]model.AITask, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+aiTaskColumns+" FROM wf_ai_task WHERE tenant_id = ? AND inst_id = ? ORDER BY id ASC",
		tenantID, instID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()
	items := make([]model.AITask, 0, 4)
	for rows.Next() {
		task, err := scanAITask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *task)
	}
	return items, wrapErr(rows.Err())
}

// MarkAITaskDone 以 CAS 方式把 PENDING 任务置为 DONE 并写入结果与用量，返回受影响行数。 | MarkAITaskDone CAS-transitions a PENDING task to DONE with result and usage, returning affected rows.
func (r *Repo) MarkAITaskDone(ctx context.Context, q dbx.Querier, id int64, result json.RawMessage,
	modelName string, promptTokens, completionTokens, durationMs int, now time.Time) (int64, error) {
	return r.affected(ctx, q,
		`UPDATE wf_ai_task SET status = ?, result = ?, model = ?, prompt_tokens = ?, completion_tokens = ?,
			duration_ms = ?, error_msg = NULL, update_time = ?
		 WHERE id = ? AND status = ?`,
		model.AITaskStatusDone, rawArg(result), argOrNilStr(optionalStr(modelName)), promptTokens,
		completionTokens, durationMs, now, id, model.AITaskStatusPending)
}

// MarkAITaskFailed 以 CAS 方式把 PENDING 任务置为 FAILED 并写入错误信息与用量，返回受影响行数。 | MarkAITaskFailed CAS-transitions a PENDING task to FAILED with error and usage, returning affected rows.
func (r *Repo) MarkAITaskFailed(ctx context.Context, q dbx.Querier, id int64, errorMsg, modelName string,
	promptTokens, completionTokens, durationMs int, now time.Time) (int64, error) {
	return r.affected(ctx, q,
		`UPDATE wf_ai_task SET status = ?, error_msg = ?, model = ?, prompt_tokens = ?, completion_tokens = ?,
			duration_ms = ?, update_time = ?
		 WHERE id = ? AND status = ?`,
		model.AITaskStatusFailed, errorMsg, argOrNilStr(optionalStr(modelName)), promptTokens,
		completionTokens, durationMs, now, id, model.AITaskStatusPending)
}

// CancelPendingAITasks 把实例下全部 PENDING 的 AI 任务置为 CANCELED，返回受影响行数。 | CancelPendingAITasks marks all PENDING AI tasks of an instance CANCELED, returning affected rows.
func (r *Repo) CancelPendingAITasks(ctx context.Context, q dbx.Querier, tenantID, instID int64, now time.Time) (int64, error) {
	return r.affected(ctx, q,
		"UPDATE wf_ai_task SET status = ?, update_time = ? WHERE tenant_id = ? AND inst_id = ? AND status = ?",
		model.AITaskStatusCanceled, now, tenantID, instID, model.AITaskStatusPending)
}

// ListOverdueAITasks 查询超时的 PENDING AI 任务：update_time + timeout_seconds + 10s < now。 | ListOverdueAITasks queries overdue PENDING AI tasks: update_time + timeout_seconds + 10s < now.
func (r *Repo) ListOverdueAITasks(ctx context.Context, q dbx.Querier, now time.Time, limit int) ([]model.AITask, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+aiTaskColumns+` FROM wf_ai_task
		 WHERE status = ? AND TIMESTAMPADD(SECOND, timeout_seconds + 10, update_time) < ?
		 ORDER BY id ASC LIMIT ?`,
		model.AITaskStatusPending, now, limit)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()
	items := make([]model.AITask, 0, limit)
	for rows.Next() {
		task, err := scanAITask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *task)
	}
	return items, wrapErr(rows.Err())
}

// affected 执行更新并返回受影响行数。 | affected executes an update and returns affected rows.
func (r *Repo) affected(ctx context.Context, q dbx.Querier, query string, args ...any) (int64, error) {
	res, err := r.pick(q).ExecContext(ctx, query, args...)
	if err != nil {
		return 0, wrapErr(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, wrapErr(err)
	}
	return affected, nil
}

// optionalStr 把空字符串转为 nil 指针。 | optionalStr converts an empty string to a nil pointer.
func optionalStr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// scanAITask 扫描一行 wf_ai_task。 | scanAITask scans one wf_ai_task row.
func scanAITask(row rowScanner) (*model.AITask, error) {
	task := &model.AITask{}
	var failOpen int8
	var modelName, errorMsg sql.NullString
	var result []byte
	if err := row.Scan(&task.ID, &task.TenantID, &task.InstID, &task.NodeKey, &task.Attempt,
		&task.Status, &failOpen, &task.TimeoutSeconds, &modelName, &task.PromptTokens,
		&task.CompletionTokens, &task.DurationMs, &result, &errorMsg,
		&task.CreateTime, &task.UpdateTime); err != nil {
		return nil, wrapErr(err)
	}
	task.FailOpen = failOpen == 1
	task.Model = nullStr(modelName)
	task.Result = rawJSON(result)
	task.ErrorMsg = strVal(errorMsg)
	return task, nil
}
