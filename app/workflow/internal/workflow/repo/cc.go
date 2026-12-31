package repo

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"platform/app/workflow/internal/workflow/model"
	"platform/pkg/dbx"
)

// CreateCCs 批量写入抄送记录，userIDs 去重后逐条落库。 | CreateCCs Batch insert CC records; userIDs deduplicated and inserted one by one.
func (r *Repo) CreateCCs(ctx context.Context, q dbx.Querier, tenantID, instID int64, userIDs []int64) error {
	seen := make(map[int64]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if userID <= 0 {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		if _, err := r.pick(q).ExecContext(ctx,
			`INSERT INTO wf_process_cc (id, tenant_id, inst_id, user_id, read_flag, create_time)
			 VALUES (?,?,?,?,?,?)`,
			mustNextID(), tenantID, instID, userID, 0, time.Now()); err != nil {
			return wrapErr(err)
		}
	}
	return nil
}

// ListCCByUser 分页查询某用户的抄送，readFlag 为 nil 时不过滤已读状态。 | ListCCByUser paginates the copies for a specific user; when readFlag is nil, the read status is not filtered.
func (r *Repo) ListCCByUser(ctx context.Context, q dbx.Querier, tenantID, userID int64, readFlag *int8, offset, limit int) ([]model.CcItem, int64, error) {
	where := []string{"c.tenant_id = ?", "c.user_id = ?"}
	args := []any{tenantID, userID}
	if readFlag != nil {
		where = append(where, "c.read_flag = ?")
		args = append(args, *readFlag)
	}
	condition := strings.Join(where, " AND ")

	var total int64
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COUNT(*) FROM wf_process_cc c WHERE "+condition, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}

	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT c.id, c.tenant_id, c.inst_id, c.user_id, c.read_flag, c.create_time,
		        i.proc_key, i.biz_title, i.status
		   FROM wf_process_cc c
		   LEFT JOIN wf_process_inst i ON i.id = c.inst_id
		  WHERE `+condition+` ORDER BY c.create_time DESC, c.id DESC LIMIT ? OFFSET ?`, pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.CcItem, 0, limit)
	for rows.Next() {
		item := model.CcItem{}
		var procKey, instStatus sql.NullString
		var bizTitle sql.NullString
		if err := rows.Scan(&item.ID, &item.TenantID, &item.InstID, &item.UserID, &item.ReadFlag,
			&item.CreateTime, &procKey, &bizTitle, &instStatus); err != nil {
			return nil, 0, wrapErr(err)
		}
		item.ProcKey = procKey.String
		item.BizTitle = nullStr(bizTitle)
		item.InstStatus = instStatus.String
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrapErr(err)
	}
	return items, total, nil
}

// MarkCCRead 把抄送标记为已读，非本人抄送不生效。 | MarkCCRead Mark CC as read, does not take effect if not the recipient.
func (r *Repo) MarkCCRead(ctx context.Context, q dbx.Querier, tenantID, userID, ccID int64) (int64, error) {
	result, err := r.pick(q).ExecContext(ctx,
		"UPDATE wf_process_cc SET read_flag = 1 WHERE tenant_id = ? AND user_id = ? AND id = ?",
		tenantID, userID, ccID)
	if err != nil {
		return 0, wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, wrapErr(err)
	}
	return affected, nil
}
