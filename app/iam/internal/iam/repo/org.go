package repo

import (
	"context"
	"database/sql"

	"platform/app/iam/internal/iam/model"
	"platform/pkg/dbx"
)

const orgColumns = `id, tenant_id, parent_id, code, name, org_type, path, level,
	leader_user_id, cost_center, sort_no, status, created_by, create_time, update_time, deleted`

// GetOrg 按主键查询组织。 | GetOrg queries the organization by primary key.
func (r *Repo) GetOrg(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Org, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+orgColumns+" FROM iam_org WHERE tenant_id = ? AND id = ? AND deleted = 0", tenantID, id)
	return scanOrg(row)
}

// GetOrgByCode 按编码查询组织。 | GetOrgByCode queries an organization by code.
func (r *Repo) GetOrgByCode(ctx context.Context, q dbx.Querier, tenantID int64, code string) (*model.Org, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+orgColumns+" FROM iam_org WHERE tenant_id = ? AND code = ? AND deleted = 0", tenantID, code)
	return scanOrg(row)
}

// ListOrgs 查询租户下全部组织，按展示顺序排序。 | ListOrgs queries all organizations under the tenant and sorts them according to the display order.
func (r *Repo) ListOrgs(ctx context.Context, q dbx.Querier, tenantID int64) ([]model.Org, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+orgColumns+" FROM iam_org WHERE tenant_id = ? AND deleted = 0 ORDER BY level, sort_no, id",
		tenantID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	orgs := make([]model.Org, 0, 16)
	for rows.Next() {
		org, err := scanOrg(rows)
		if err != nil {
			return nil, err
		}
		orgs = append(orgs, *org)
	}
	return orgs, wrapErr(rows.Err())
}

// InsertOrg 写入组织节点。 | InsertOrg writes an organization node.
func (r *Repo) InsertOrg(ctx context.Context, q dbx.Querier, org *model.Org) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	org.ID = id
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO iam_org (id, tenant_id, parent_id, code, name, org_type, path, level,
			leader_user_id, cost_center, sort_no, status, created_by)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		org.ID, org.TenantID, org.ParentID, org.Code, org.Name, org.OrgType, org.Path, org.Level,
		argOrZero(org.LeaderUserID), argOrNilStr(org.CostCenter), org.SortNo, org.Status,
		argOrZero(org.CreatedBy)); err != nil {
		return wrapErr(err)
	}
	return nil
}

// UpdateOrg 更新组织可编辑字段（含路径与层级）。 | UpdateOrg updates the editable fields of the organization (including path and hierarchy).
func (r *Repo) UpdateOrg(ctx context.Context, q dbx.Querier, org *model.Org) error {
	result, err := r.pick(q).ExecContext(ctx,
		`UPDATE iam_org SET parent_id = ?, name = ?, org_type = ?, path = ?, level = ?,
			leader_user_id = ?, cost_center = ?, sort_no = ?, status = ?
		 WHERE tenant_id = ? AND id = ? AND deleted = 0`,
		org.ParentID, org.Name, org.OrgType, org.Path, org.Level,
		argOrZero(org.LeaderUserID), argOrNilStr(org.CostCenter), org.SortNo, org.Status,
		org.TenantID, org.ID)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateOrgPath 更新单个组织的路径与层级，用于子树搬迁。 | UpdateOrgPath updates the path and hierarchy of a single organization for subtree relocation.
func (r *Repo) UpdateOrgPath(ctx context.Context, q dbx.Querier, tenantID, id int64, path string, level int) error {
	if _, err := r.pick(q).ExecContext(ctx,
		"UPDATE iam_org SET path = ?, level = ? WHERE tenant_id = ? AND id = ? AND deleted = 0",
		path, level, tenantID, id); err != nil {
		return wrapErr(err)
	}
	return nil
}

// SoftDeleteOrg 逻辑删除组织。 | SoftDeleteOrg logically deletes the organization.
func (r *Repo) SoftDeleteOrg(ctx context.Context, q dbx.Querier, tenantID, id int64) error {
	result, err := r.pick(q).ExecContext(ctx,
		"UPDATE iam_org SET deleted = 1, status = 0 WHERE tenant_id = ? AND id = ? AND deleted = 0",
		tenantID, id)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// CountChildren 统计直接子组织数量。 | CountChildren counts the number of direct sub-organizations.
func (r *Repo) CountChildren(ctx context.Context, q dbx.Querier, tenantID, parentID int64) (int64, error) {
	var total int64
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COUNT(*) FROM iam_org WHERE tenant_id = ? AND parent_id = ? AND deleted = 0",
		tenantID, parentID).Scan(&total); err != nil {
		return 0, wrapErr(err)
	}
	return total, nil
}

func scanOrg(row rowScanner) (*model.Org, error) {
	org := &model.Org{}
	var leader sql.NullInt64
	var costCenter sql.NullString
	var createdBy sql.NullInt64
	if err := row.Scan(&org.ID, &org.TenantID, &org.ParentID, &org.Code, &org.Name, &org.OrgType,
		&org.Path, &org.Level, &leader, &costCenter, &org.SortNo, &org.Status, &createdBy,
		&org.CreateTime, &org.UpdateTime, &org.Deleted); err != nil {
		return nil, wrapErr(err)
	}
	org.LeaderUserID = nullInt(leader)
	org.CostCenter = nullStr(costCenter)
	org.CreatedBy = nullInt(createdBy)
	return org, nil
}
