package repo

import (
	"context"
	"database/sql"

	"platform/app/basedata/internal/basedata/model"
	"platform/pkg/dbx"
)

// auditColumns 是 sys_audit_log 的查询列。 | auditColumns are the query columns of sys_audit_log.
const auditColumns = "id, tenant_id, org_id, user_id, module, action, biz_type, biz_id, detail, ip, create_time"

// AuditFilter 是审计日志分页查询条件。 | AuditFilter is the pagination query condition for audit logs.
type AuditFilter struct {
	TenantID  int64
	UserID    *int64
	Module    string
	Action    string
	StartTime *int64 // Unix 毫秒，按 create_time >= 过滤 | Unix milliseconds, filter by create_time >=
	EndTime   *int64 // Unix 毫秒，按 create_time < 过滤 | Unix milliseconds, filter by create_time <
	Offset    int
	Limit     int
}

// CreateAudit 写入一条审计日志。create_time 显式赋值，便于分区裁剪与测试可控。 | CreateAudit writes an audit log. create_time is explicitly assigned to facilitate partition pruning and test controllability.
func (r *Repo) CreateAudit(ctx context.Context, q dbx.Querier, a *model.AuditLog) error {
	if a.ID == 0 {
		id, err := nextID()
		if err != nil {
			return err
		}
		a.ID = id
	}
	_, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO sys_audit_log
		 (id, tenant_id, org_id, user_id, module, action, biz_type, biz_id, detail, ip, create_time)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.TenantID, argOrNilInt(a.OrgID), argOrNilInt(a.UserID),
		a.Module, a.Action, argOrNilStr(a.BizType), argOrNilStr(a.BizID),
		rawJSON(a.Detail), argOrNilStr(a.IP), a.CreateTime)
	return wrapErr(err)
}

// ListAudits 分页查询审计日志，按 create_time、id 倒序。 | ListAudits paginates audit log queries, ordered by create_time and id descending.
func (r *Repo) ListAudits(ctx context.Context, q dbx.Querier, f AuditFilter) ([]model.AuditLog, int64, error) {
	where := " WHERE tenant_id = ?"
	args := []any{f.TenantID}
	if f.UserID != nil {
		where += " AND user_id = ?"
		args = append(args, *f.UserID)
	}
	if f.Module != "" {
		where += " AND module = ?"
		args = append(args, f.Module)
	}
	if f.Action != "" {
		where += " AND action = ?"
		args = append(args, f.Action)
	}
	if f.StartTime != nil {
		where += " AND create_time >= FROM_UNIXTIME(? / 1000)"
		args = append(args, *f.StartTime)
	}
	if f.EndTime != nil {
		where += " AND create_time < FROM_UNIXTIME(? / 1000)"
		args = append(args, *f.EndTime)
	}

	var total int64
	if err := r.pick(q).QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_audit_log"+where, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}
	if total == 0 {
		return nil, 0, nil
	}

	pageArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+auditColumns+" FROM sys_audit_log"+where+" ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?",
		pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]model.AuditLog, 0, f.Limit)
	for rows.Next() {
		var (
			a       model.AuditLog
			orgID   sql.NullInt64
			userID  sql.NullInt64
			bizType sql.NullString
			bizID   sql.NullString
			detail  []byte
			ip      sql.NullString
		)
		if err := rows.Scan(&a.ID, &a.TenantID, &orgID, &userID, &a.Module, &a.Action,
			&bizType, &bizID, &detail, &ip, &a.CreateTime); err != nil {
			return nil, 0, wrapErr(err)
		}
		a.OrgID = nullInt(orgID)
		a.UserID = nullInt(userID)
		a.BizType = nullStr(bizType)
		a.BizID = nullStr(bizID)
		a.Detail = rawJSON(detail)
		a.IP = nullStr(ip)
		list = append(list, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrapErr(err)
	}
	return list, total, nil
}
