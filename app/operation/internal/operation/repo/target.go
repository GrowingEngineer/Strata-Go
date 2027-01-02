package repo

import (
	"context"

	"strata/app/operation/internal/operation/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
)

// CreateTarget 新建年度目标。 | CreateTarget Create a new annual target.
func (r *Repo) CreateTarget(ctx context.Context, q dbx.Querier, t *model.Target) error {
	id := mustID()
	const query = "INSERT INTO op_target (id, tenant_id, org_id, `year`, metric_code, target_value, create_time) " +
		"VALUES (?,?,?,?,?,?,NOW(3))"
	if _, err := q.ExecContext(ctx, query, id, t.TenantID, t.OrgID, t.Year, t.MetricCode, t.TargetValue); err != nil {
		return mapRepoErr(err, "", "a target for the same organization, year and metric already exists")
	}
	t.ID = id
	return nil
}

// scanTarget 按 targetColumns 顺序读取一行目标。 | scanTarget Read a row of target according to targetColumns order.
func scanTarget(row interface{ Scan(dest ...any) error }) (*model.Target, error) {
	var t model.Target
	if err := row.Scan(&t.ID, &t.TenantID, &t.OrgID, &t.Year, &t.MetricCode, &t.TargetValue, &t.CreateTime); err != nil {
		return nil, err
	}
	return &t, nil
}

// GetTarget 读取单个目标。 | GetTarget reads a single target.
func (r *Repo) GetTarget(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Target, error) {
	const query = "SELECT " + targetColumns + " FROM op_target WHERE tenant_id = ? AND id = ?"
	t, err := scanTarget(q.QueryRowContext(ctx, query, tenantID, id))
	if err != nil {
		return nil, mapRepoErr(err, "target does not exist", "")
	}
	return t, nil
}

// LockTarget 以行锁读取目标，供修改时校验数据权限。 | LockTarget Read target with row lock to verify data permissions during modification.
func (r *Repo) LockTarget(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Target, error) {
	const query = "SELECT " + targetColumns + " FROM op_target WHERE tenant_id = ? AND id = ? FOR UPDATE"
	t, err := scanTarget(q.QueryRowContext(ctx, query, tenantID, id))
	if err != nil {
		return nil, mapRepoErr(err, "target does not exist", "")
	}
	return t, nil
}

// UpdateTargetValue 更新目标值。 | UpdateTargetValue Update target value.
func (r *Repo) UpdateTargetValue(ctx context.Context, q dbx.Querier, tenantID, id int64, value decimals.Amount) error {
	const query = "UPDATE op_target SET target_value = ? WHERE tenant_id = ? AND id = ?"
	_, err := q.ExecContext(ctx, query, value, tenantID, id)
	return mapRepoErr(err, "", "")
}

// TargetFilter 是目标列表筛选条件。 | TargetFilter Filter conditions for target list.
type TargetFilter struct {
	Year       int
	MetricCode string
	Scope      authx.OrgFilter
	OrgID      int64
}

// ListTargets 按年度与数据权限查询目标列表。 | ListTargets queries the target list by year and data permissions.
func (r *Repo) ListTargets(ctx context.Context, tenantID int64, f TargetFilter) ([]model.Target, error) {
	cond, args, visible := scopeConditionOrgOnly(f.Scope, f.OrgID, "org_id")
	if !visible {
		cond = " AND 1 = 0"
		args = nil
	}
	where := " WHERE tenant_id = ?" + cond
	params := append([]any{tenantID}, args...)
	if f.Year > 0 {
		where += " AND `year` = ?"
		params = append(params, f.Year)
	}
	if f.MetricCode != "" {
		where += " AND metric_code = ?"
		params = append(params, f.MetricCode)
	}
	query := "SELECT " + targetColumns + " FROM op_target" + where + " ORDER BY `year` DESC, org_id ASC, metric_code ASC"
	rows, err := r.db.QueryContext(ctx, query, params...)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Target, 0, 32)
	for rows.Next() {
		t, serr := scanTarget(rows)
		if serr != nil {
			return nil, mapRepoErr(serr, "", "")
		}
		list = append(list, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return list, nil
}

// CountTargets 统计某年度可见目标数量。 | CountTargets Count the number of visible targets in a given year.
func (r *Repo) CountTargets(ctx context.Context, tenantID int64, f TargetFilter) (int64, error) {
	cond, args, visible := scopeConditionOrgOnly(f.Scope, f.OrgID, "org_id")
	if !visible {
		cond = " AND 1 = 0"
		args = nil
	}
	where := " WHERE tenant_id = ?" + cond
	params := append([]any{tenantID}, args...)
	if f.Year > 0 {
		where += " AND `year` = ?"
		params = append(params, f.Year)
	}
	if f.MetricCode != "" {
		where += " AND metric_code = ?"
		params = append(params, f.MetricCode)
	}
	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM op_target"+where, params...).Scan(&total); err != nil {
		return 0, mapRepoErr(err, "", "")
	}
	return total, nil
}
