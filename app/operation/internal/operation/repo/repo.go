// Package repo 实现 biz_operation 库的 SQL 访问层。 | Package repo Implements the SQL access layer for the biz_operation database.
//
// 约定：列常量顺序与 scan 函数一致；唯一键冲突统一映射为 40901； | Convention: Column constant order is consistent with the scan function; unique key conflicts are uniformly mapped to 40901;
// 记录不存在映射为 40401；其余数据库错误映射为 50001。 | Record not found maps to 40401; other database errors map to 50001.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"strata/app/operation/internal/operation/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// projectColumns 是 op_project 的查询列，顺序与 scanProject 一致。 | projectColumns are the query columns of op_project, and their order is consistent with scanProject.
const projectColumns = "id, tenant_id, org_id, org_path, project_no, name, manager_id, " +
	"budget_amount, actual_cost, progress, start_date, end_date, status, finance_sync_flag, " +
	"create_time, update_time"

// contractColumns 是 op_contract 的查询列，顺序与 scanContract 一致。 | contractColumns Query columns of op_contract, in order consistent with scanContract.
const contractColumns = "id, tenant_id, org_id, org_path, contract_no, name, contract_type, party_name, " +
	"amount, sign_date, owner_id, status, process_inst_id, received_amount, finance_sync_flag, " +
	"create_time, update_time"

// targetColumns 是 op_target 的查询列，顺序与 scanTarget 一致。 | targetColumns are the query columns of op_target, in the same order as scanTarget.
const targetColumns = "id, tenant_id, org_id, `year`, metric_code, target_value, create_time"

// bizDataColumns 是 op_biz_data 的查询列，顺序与 scanBizData 一致。 | bizDataColumns are the query columns of op_biz_data, in the same order as scanBizData.
const bizDataColumns = "id, tenant_id, org_id, metric_code, biz_date, `value`, source, dim_json, create_time"

// Repo 是 biz_operation 库的仓储实现。 | Repo is the repository implementation of the biz_operation library.
type Repo struct {
	db dbx.DB
}

// New 创建仓储。 | New create warehouse.
func New(db dbx.DB) *Repo { return &Repo{db: db} }

// DB 返回底层数据库句柄，供服务层开启事务。 | DB Returns the underlying database handle for service layer to open transactions.
func (r *Repo) DB() dbx.DB { return r.db }

// scopeCondition 依据数据权限产出 SQL 条件片段（含归属人字段的表使用）。 | scopeCondition Produce SQL condition fragments according to data permissions (use for tables with owner fields).
// 第二个返回 false 表示当前登录人没有任何可见范围（应直接返回空结果）。 | The second return false indicates the current logged-in user has no visible scope (should return empty result directly).
func scopeCondition(f authx.OrgFilter, userID int64, orgColumn, userColumn string) (string, []any, bool) {
	switch f.Scope {
	case authx.ScopeAll, authx.ScopeCompany:
		return "", nil, true
	}
	if len(f.OrgIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(f.OrgIDs)), ",")
		args := make([]any, 0, len(f.OrgIDs))
		for _, id := range f.OrgIDs {
			args = append(args, id)
		}
		return fmt.Sprintf(" AND %s IN (%s)", orgColumn, placeholders), args, true
	}
	if f.Scope == authx.ScopeSelf && userID > 0 && userColumn != "" {
		return fmt.Sprintf(" AND %s = ?", userColumn), []any{userID}, true
	}
	return "", nil, false
}

// scopeConditionOrgOnly 依据数据权限产出仅按组织过滤的条件片段。 | scopeConditionOrgOnly Generate condition fragment filtered only by organization based on data permissions.
// 目标与经营数据台账没有归属人字段，因此「仅本人」权限退化为「仅本人所属组织」。 | Targets and business data ledger do not have an owner field, so "self-only" permission falls back to "organization to which the person belongs".
func scopeConditionOrgOnly(f authx.OrgFilter, orgID int64, orgColumn string) (string, []any, bool) {
	switch f.Scope {
	case authx.ScopeAll, authx.ScopeCompany:
		return "", nil, true
	}
	if len(f.OrgIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(f.OrgIDs)), ",")
		args := make([]any, 0, len(f.OrgIDs))
		for _, id := range f.OrgIDs {
			args = append(args, id)
		}
		return fmt.Sprintf(" AND %s IN (%s)", orgColumn, placeholders), args, true
	}
	if orgID > 0 {
		return fmt.Sprintf(" AND %s = ?", orgColumn), []any{orgID}, true
	}
	return "", nil, false
}

// isDuplicate 判断是否为唯一键冲突。 | isDuplicate checks whether it is a unique key conflict.
func isDuplicate(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "Duplicate entry")
}

// mapRepoErr 把仓储错误统一映射为平台错误码。 | mapRepoErr Map repository errors to strata error codes uniformly.
func mapRepoErr(err error, notFoundMsg string, conflictMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		if notFoundMsg == "" {
			notFoundMsg = "record does not exist"
		}
		return errcode.New(errcode.CodeNotFound, notFoundMsg)
	}
	if isDuplicate(err) {
		if conflictMsg == "" {
			conflictMsg = "record already exists"
		}
		return errcode.New(errcode.CodeConflict, conflictMsg).WithCause(err)
	}
	return errcode.New(errcode.CodeInternal, "database operation failed").WithCause(err)
}

// mustID 生成雪花主键；失败时 panic，由上层 recover 转为 50001。 | mustID generates a Snowflake primary key; if it fails, panic, and the upper layer recovers it into 50001.
func mustID() int64 {
	id, err := idgen.NextID()
	if err != nil {
		panic(fmt.Sprintf("operation: 生成主键失败: %v", err))
	}
	return id
}

// nullableString 把空字符串转为 NULL，避免空串污染可空列。 | nullableString Convert empty strings to NULL to avoid empty string contaminating nullable columns.
func nullableString(raw string) any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return raw
}

// nullableInt64 把 0 值指针归一化为 NULL。 | nullableInt64 Normalize 0 value pointers to NULL.
func nullableInt64(v *int64) any {
	if v == nil || *v <= 0 {
		return nil
	}
	return *v
}

// QueryOrgPath 从 iam 组织表读取组织路径，用于新单据写入 org_path。 | QueryOrgPath Read organization path from IAM organization table, used for writing org_path in new documents.
func (r *Repo) QueryOrgPath(ctx context.Context, orgID int64) (string, error) {
	if orgID <= 0 {
		return "", errcode.New(errcode.CodeInvalidArgument, "organization cannot be empty")
	}
	var path sql.NullString
	err := r.db.QueryRowContext(ctx, "SELECT path FROM strata_iam.iam_org WHERE id = ? LIMIT 1", orgID).Scan(&path)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errcode.New(errcode.CodeNotFound, "organization does not exist")
		}
		return "", errcode.New(errcode.CodeInternal, "failed to query organization").WithCause(err)
	}
	if !path.Valid {
		return "", nil
	}
	return path.String, nil
}

// likePattern 生成 LIKE 模糊匹配模式，空关键词返回空串。 | likePattern Generate LIKE fuzzy matching pattern, return empty string for empty keyword.
func likePattern(keyword string) string {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return ""
	}
	return "%" + keyword + "%"
}

// buildInClause 生成 IN 占位符与参数。 | buildInClause generates IN placeholders and parameters.
func buildInClause(values []int64) (string, []any) {
	if len(values) == 0 {
		return "", nil
	}
	args := make([]any, 0, len(values))
	for _, v := range values {
		args = append(args, v)
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(values)), ","), args
}

// ensureModelCompile 保证 model 包在纯 SQL 文件中被引用（列常量依赖模型字段顺序）。 | ensureModelCompile Ensure the model package is referenced in pure SQL files (column constants depend on model field order).
var _ = model.Project{}
