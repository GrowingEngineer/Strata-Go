package repo

import (
	"context"
	"time"

	"platform/pkg/dbx"
)

// CloseTaskAs 以指定状态结束一条 PENDING 待办，用于转办（TRANSFERRED）等场景。 | CloseTaskAs ends a PENDING pending task in a specified state, used for scenarios such as TRANSFERRED.
func (r *Repo) CloseTaskAs(ctx context.Context, q dbx.Querier, tenantID, taskID int64, status, action, opinion string, at time.Time) (int64, error) {
	result, err := r.pick(q).ExecContext(ctx,
		`UPDATE wf_process_task SET status = ?, action = ?, opinion = ?, finish_time = ?
		 WHERE tenant_id = ? AND id = ? AND status = ?`,
		status, action, opinion, at, tenantID, taskID, "PENDING")
	if err != nil {
		return 0, wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, wrapErr(err)
	}
	return affected, nil
}
