package repo

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"strata/app/ai/internal/ai/model"
	"strata/pkg/dbx"
)

const actionColumns = `id, actor_user_id, actor_username, tool_name, args, summary, status, source,
	source_ref, idempotency_key, result_summary, error_msg, expires_at, confirmed_at, executed_at,
	create_time, update_time`

// CreatePendingAction 写入一条 PENDING 待确认动作。 | CreatePendingAction inserts a PENDING pending action.
func (r *Repo) CreatePendingAction(ctx context.Context, q dbx.Querier, action *model.PendingAction) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	action.ID = id
	now := time.Now()
	if action.CreateTime.IsZero() {
		action.CreateTime = now
	}
	action.UpdateTime = action.CreateTime
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO ai_pending_action (id, actor_user_id, actor_username, tool_name, args, summary,
			status, source, source_ref, idempotency_key, result_summary, error_msg, expires_at,
			confirmed_at, executed_at, create_time, update_time)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		action.ID, action.ActorUserID, argOrNilStr(nullableStr(action.ActorUsername)), action.ToolName,
		rawArg(action.Args), action.Summary, action.Status, action.Source,
		argOrNilStr(nullableStr(action.SourceRef)), argOrNilStr(nullableStr(action.IdempotencyKey)),
		argOrNilStr(nullableStr(action.ResultSummary)), argOrNilStr(nullableStr(action.ErrorMsg)),
		action.ExpiresAt, argTime(action.ConfirmedAt), argTime(action.ExecutedAt),
		action.CreateTime, action.UpdateTime); err != nil {
		return wrapErr(err)
	}
	return nil
}

// GetPendingActionByID 按主键查询待确认动作。 | GetPendingActionByID queries a pending action by primary key.
func (r *Repo) GetPendingActionByID(ctx context.Context, q dbx.Querier, id int64) (*model.PendingAction, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+actionColumns+" FROM ai_pending_action WHERE id = ?", id)
	return scanAction(row)
}

// ListPendingActions 分页查询某用户的待确认动作，可按状态筛选。 | ListPendingActions paginates a user's pending actions, optionally filtered by status.
func (r *Repo) ListPendingActions(ctx context.Context, q dbx.Querier, actorUserID int64, status string,
	offset, limit int) ([]model.PendingAction, int64, error) {
	where := []string{"actor_user_id = ?"}
	args := []any{actorUserID}
	if s := strings.TrimSpace(status); s != "" {
		where = append(where, "status = ?")
		args = append(args, strings.ToUpper(s))
	}
	condition := strings.Join(where, " AND ")

	var total int64
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COUNT(*) FROM ai_pending_action WHERE "+condition, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+actionColumns+" FROM ai_pending_action WHERE "+condition+
			" ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?", pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.PendingAction, 0, limit)
	for rows.Next() {
		action, err := scanAction(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *action)
	}
	return items, total, wrapErr(rows.Err())
}

// ClaimPendingAction 以 CAS 方式把 PENDING 动作置为 CONFIRMED，返回受影响行数（1 表示抢占成功）。 | ClaimPendingAction CAS-transitions a PENDING action to CONFIRMED, returning affected rows (1 means claimed).
func (r *Repo) ClaimPendingAction(ctx context.Context, q dbx.Querier, id int64, now time.Time) (int64, error) {
	return r.execAffected(ctx, q,
		"UPDATE ai_pending_action SET status = ?, confirmed_at = ? WHERE id = ? AND status = ?",
		model.ActionStatusConfirmed, now, id, model.ActionStatusPending)
}

// MarkActionExpired 把指定 PENDING 动作置为 EXPIRED，返回受影响行数。 | MarkActionExpired marks the given PENDING action EXPIRED, returning affected rows.
func (r *Repo) MarkActionExpired(ctx context.Context, q dbx.Querier, id int64) (int64, error) {
	return r.execAffected(ctx, q,
		"UPDATE ai_pending_action SET status = ? WHERE id = ? AND status = ?",
		model.ActionStatusExpired, id, model.ActionStatusPending)
}

// MarkActionExecuted 把 CONFIRMED 动作置为 EXECUTED 并写入脱敏后的结果摘要。 | MarkActionExecuted marks a CONFIRMED action EXECUTED and stores the redacted result summary.
func (r *Repo) MarkActionExecuted(ctx context.Context, q dbx.Querier, id int64, resultSummary string, now time.Time) (int64, error) {
	return r.execAffected(ctx, q,
		`UPDATE ai_pending_action SET status = ?, result_summary = ?, error_msg = NULL, executed_at = ?
		 WHERE id = ? AND status = ?`,
		model.ActionStatusExecuted, resultSummary, now, id, model.ActionStatusConfirmed)
}

// MarkActionFailed 把 CONFIRMED 动作置为 FAILED 并写入错误信息。 | MarkActionFailed marks a CONFIRMED action FAILED and stores the error message.
func (r *Repo) MarkActionFailed(ctx context.Context, q dbx.Querier, id int64, errMsg string, now time.Time) (int64, error) {
	return r.execAffected(ctx, q,
		`UPDATE ai_pending_action SET status = ?, error_msg = ?, executed_at = ?
		 WHERE id = ? AND status = ?`,
		model.ActionStatusFailed, errMsg, now, id, model.ActionStatusConfirmed)
}

// RejectPendingAction 把属于指定用户的 PENDING 动作置为 REJECTED，返回受影响行数。 | RejectPendingAction marks a user's own PENDING action REJECTED, returning affected rows.
func (r *Repo) RejectPendingAction(ctx context.Context, q dbx.Querier, id, actorUserID int64) (int64, error) {
	return r.execAffected(ctx, q,
		"UPDATE ai_pending_action SET status = ? WHERE id = ? AND actor_user_id = ? AND status = ?",
		model.ActionStatusRejected, id, actorUserID, model.ActionStatusPending)
}

// ExpirePendingActions 把已过期的 PENDING 动作批量置为 EXPIRED，返回受影响行数。 | ExpirePendingActions batch-marks overdue PENDING actions EXPIRED, returning affected rows.
func (r *Repo) ExpirePendingActions(ctx context.Context, q dbx.Querier, now time.Time) (int64, error) {
	return r.execAffected(ctx, q,
		"UPDATE ai_pending_action SET status = ? WHERE status = ? AND expires_at < ?",
		model.ActionStatusExpired, model.ActionStatusPending, now)
}

// execAffected 执行更新语句并返回受影响行数。 | execAffected executes an update statement and returns affected rows.
func (r *Repo) execAffected(ctx context.Context, q dbx.Querier, query string, args ...any) (int64, error) {
	result, err := r.pick(q).ExecContext(ctx, query, args...)
	if err != nil {
		return 0, wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, wrapErr(err)
	}
	return affected, nil
}

// scanAction 扫描一行 ai_pending_action。 | scanAction scans one ai_pending_action row.
func scanAction(row rowScanner) (*model.PendingAction, error) {
	action := &model.PendingAction{}
	var argsRaw, resultSummary, errorMsg sql.NullString
	var username, sourceRef, idemKey sql.NullString
	var confirmedAt, executedAt sql.NullTime
	if err := row.Scan(&action.ID, &action.ActorUserID, &username, &action.ToolName, &argsRaw,
		&action.Summary, &action.Status, &action.Source, &sourceRef, &idemKey, &resultSummary,
		&errorMsg, &action.ExpiresAt, &confirmedAt, &executedAt, &action.CreateTime,
		&action.UpdateTime); err != nil {
		return nil, wrapErr(err)
	}
	if raw := strVal(username); raw != "" {
		action.ActorUsername = raw
	}
	if argsRaw.Valid {
		action.Args = rawJSON([]byte(argsRaw.String))
	}
	if sourceRef.Valid {
		action.SourceRef = sourceRef.String
	}
	if idemKey.Valid {
		action.IdempotencyKey = idemKey.String
	}
	if resultSummary.Valid {
		action.ResultSummary = resultSummary.String
	}
	if errorMsg.Valid {
		action.ErrorMsg = errorMsg.String
	}
	action.ConfirmedAt = nullTime(confirmedAt)
	action.ExecutedAt = nullTime(executedAt)
	return action, nil
}
