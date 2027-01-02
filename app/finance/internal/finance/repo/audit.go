package repo

import (
	"context"
	"encoding/json"

	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// WriteAudit 写平台审计日志（strata_base.sys_audit_log）。 | WriteAudit Write strata audit log (strata_base.sys_audit_log).
//
// finance 自身没有审计表，反关账等敏感操作按平台口径写入公共审计表， | finance itself does not have an audit table; sensitive operations like reverse closing are recorded in the public audit table according to strata standards.
// 保证「谁在什么时候因为什么原因做了变更」可追溯。 | Ensures "who made a change, when, and for what reason" is traceable.
func (r *Repo) WriteAudit(ctx context.Context, tenantID, orgID, userID int64, module, action, bizType, bizID string, detail any) error {
	newID, err := idgen.NextID()
	if err != nil {
		return errcode.New(errcode.CodeInternal, "failed to generate audit log primary key").WithCause(err)
	}
	var payload any
	if detail != nil {
		raw, err := json.Marshal(detail)
		if err != nil {
			return errcode.New(errcode.CodeInternal, "failed to serialize audit details").WithCause(err)
		}
		payload = string(raw)
	}
	_, err = r.db.ExecContext(ctx,
		"INSERT INTO strata_base.sys_audit_log (id, tenant_id, org_id, user_id, module, action, biz_type, biz_id, detail) "+
			"VALUES (?,?,?,?,?,?,?,?,?)",
		newID, tenantID, nullableInt(orgID), nullableInt(userID), module, action, nullableString(bizType), nullableString(bizID), payload)
	if err != nil {
		return errcode.New(errcode.CodeInternal, "failed to write audit log").WithCause(err)
	}
	return nil
}

// nullableInt 把 0 转为 NULL。 | nullableInt Convert 0 to NULL.
func nullableInt(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}
