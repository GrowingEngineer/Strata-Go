package repo

import (
	"context"
	"database/sql"
	"time"

	"platform/app/workflow/internal/workflow/model"
	"platform/pkg/dbx"
)

const taskColumns = `id, tenant_id, inst_id, node_key, node_name, assignee_id, assignee_org_id, status,
	multi_mode, action, opinion, attachments, deadline, create_time, finish_time`

// CreateTask 写入一条待办任务。 | CreateTask writes a to-do task.
func (r *Repo) CreateTask(ctx context.Context, q dbx.Querier, task *model.ProcessTask) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	task.ID = id
	if task.CreateTime.IsZero() {
		task.CreateTime = time.Now()
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO wf_process_task (id, tenant_id, inst_id, node_key, node_name, assignee_id,
			assignee_org_id, status, multi_mode, action, opinion, attachments, deadline, create_time, finish_time)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		task.ID, task.TenantID, task.InstID, task.NodeKey, task.NodeName, task.AssigneeID,
		argOrZero(task.AssigneeOrgID), task.Status, argOrNilStr(task.MultiMode),
		argOrNilStr(task.Action), argOrNilStr(task.Opinion), rawArg(task.Attachments),
		argOrNilTime(task.Deadline), task.CreateTime, argOrNilTime(task.FinishTime)); err != nil {
		return wrapErr(err)
	}
	return nil
}

// GetTaskByID 按主键查询任务。 | GetTaskByID queries the task by the primary key.
func (r *Repo) GetTaskByID(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.ProcessTask, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+taskColumns+" FROM wf_process_task WHERE tenant_id = ? AND id = ?", tenantID, id)
	return scanTask(row)
}

// ListTasksByInst 查询实例下的全部任务。 | ListTasksByInst queries all tasks under an instance.
func (r *Repo) ListTasksByInst(ctx context.Context, q dbx.Querier, tenantID, instID int64) ([]model.ProcessTask, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+taskColumns+" FROM wf_process_task WHERE tenant_id = ? AND inst_id = ? ORDER BY id ASC",
		tenantID, instID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.ProcessTask, 0, 4)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *task)
	}
	return items, wrapErr(rows.Err())
}

// ListTasksByAssignee 分页查询某审批人在指定状态集合下的任务。 | ListTasksByAssignee paginates tasks for a specific approver under a specified set of statuses.
func (r *Repo) ListTasksByAssignee(ctx context.Context, q dbx.Querier, tenantID, userID int64,
	statuses []string, offset, limit int) ([]model.ProcessTask, int64, error) {
	if len(statuses) == 0 {
		return nil, 0, nil
	}
	args := []any{tenantID, userID}
	args = appendStrings(args, statuses)
	condition := "tenant_id = ? AND assignee_id = ? AND status IN (" + placeholders(len(statuses)) + ")"

	var total int64
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COUNT(*) FROM wf_process_task WHERE "+condition, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}

	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+taskColumns+" FROM wf_process_task WHERE "+condition+
			" ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?", pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.ProcessTask, 0, limit)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *task)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrapErr(err)
	}
	return items, total, nil
}

// FinishTask 结束一条待办任务，仅当任务仍为 PENDING 时生效，返回受影响行数。 | FinishTask ends a to-do task only when the task is still PENDING, returning the number of affected lines.
func (r *Repo) FinishTask(ctx context.Context, q dbx.Querier, tenantID, taskID int64,
	status, action, opinion string, attachments []byte, at time.Time) (int64, error) {
	result, err := r.pick(q).ExecContext(ctx,
		`UPDATE wf_process_task SET status = ?, action = ?, opinion = ?, attachments = ?, finish_time = ?
		 WHERE tenant_id = ? AND id = ? AND status = ?`,
		status, action, argOrNilStr(&opinion), rawArg(attachments), at, tenantID, taskID,
		model.TaskStatusPending)
	if err != nil {
		return 0, wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, wrapErr(err)
	}
	return affected, nil
}

// CancelTasksAtNode 关闭同一节点上除 exceptTaskID 之外的待办（或签推进、驳回时使用）。 | CancelTasksAtNode closes all to-do tasks on the same node except exceptTaskID (or used for promoting/rejecting orders).
func (r *Repo) CancelTasksAtNode(ctx context.Context, q dbx.Querier, tenantID, instID int64,
	nodeKey string, exceptTaskID int64) error {
	if _, err := r.pick(q).ExecContext(ctx,
		`UPDATE wf_process_task SET status = ?, finish_time = ?
		 WHERE tenant_id = ? AND inst_id = ? AND node_key = ? AND status = ? AND id <> ?`,
		model.TaskStatusCanceled, time.Now(), tenantID, instID, nodeKey, model.TaskStatusPending,
		exceptTaskID); err != nil {
		return wrapErr(err)
	}
	return nil
}

// CancelAllPendingTasks 关闭实例下全部待办（撤销流程时使用）。 | CancelAllPendingTasks closes all pending tasks under an instance (used when revoking a process).
func (r *Repo) CancelAllPendingTasks(ctx context.Context, q dbx.Querier, tenantID, instID int64) error {
	if _, err := r.pick(q).ExecContext(ctx,
		`UPDATE wf_process_task SET status = ?, finish_time = ?
		 WHERE tenant_id = ? AND inst_id = ? AND status = ?`,
		model.TaskStatusCanceled, time.Now(), tenantID, instID, model.TaskStatusPending); err != nil {
		return wrapErr(err)
	}
	return nil
}

// CountPendingTasksAtNode 统计节点上仍在等待处理的待办数量（会签判定使用）。 | CountPendingTasksAtNode counts the number of pending tasks still waiting at a node (used for countersign decision-making).
func (r *Repo) CountPendingTasksAtNode(ctx context.Context, q dbx.Querier, tenantID, instID int64, nodeKey string) (int64, error) {
	var count int64
	if err := r.pick(q).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM wf_process_task
		 WHERE tenant_id = ? AND inst_id = ? AND node_key = ? AND status = ?`,
		tenantID, instID, nodeKey, model.TaskStatusPending).Scan(&count); err != nil {
		return 0, wrapErr(err)
	}
	return count, nil
}

func scanTask(row rowScanner) (*model.ProcessTask, error) {
	task := &model.ProcessTask{}
	var assigneeOrgID sql.NullInt64
	var multiMode, action, opinion sql.NullString
	var attachments []byte
	var deadline, finishTime sql.NullTime
	if err := row.Scan(&task.ID, &task.TenantID, &task.InstID, &task.NodeKey, &task.NodeName,
		&task.AssigneeID, &assigneeOrgID, &task.Status, &multiMode, &action, &opinion,
		&attachments, &deadline, &task.CreateTime, &finishTime); err != nil {
		return nil, wrapErr(err)
	}
	task.AssigneeOrgID = nullInt(assigneeOrgID)
	task.MultiMode = nullStr(multiMode)
	task.Action = nullStr(action)
	task.Opinion = nullStr(opinion)
	task.Attachments = rawJSON(attachments)
	task.Deadline = nullTime(deadline)
	task.FinishTime = nullTime(finishTime)
	return task, nil
}

// appendStrings 把字符串列表追加为查询参数。 | appendStrings appends a list of strings as query parameters.
func appendStrings(args []any, values []string) []any {
	for _, v := range values {
		args = append(args, v)
	}
	return args
}
