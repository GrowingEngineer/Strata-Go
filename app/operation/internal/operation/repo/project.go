package repo

import (
	"context"
	"database/sql"

	"strata/app/operation/internal/operation/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
)

// ProjectFilter 是项目列表筛选条件。 | ProjectFilter Project list filter conditions.
type ProjectFilter struct {
	Status    string
	Keyword   string
	ManagerID int64
	Scope     authx.OrgFilter
	UserID    int64
	OrgID     int64
	Page      dbx.PageReq
}

// CreateProject 插入项目，回填主键。 | CreateProject Insert a project and fill back the primary key.
func (r *Repo) CreateProject(ctx context.Context, q dbx.Querier, p *model.Project) error {
	id := mustID()
	const query = "INSERT INTO op_project (id, tenant_id, org_id, org_path, project_no, name, manager_id, " +
		"budget_amount, actual_cost, progress, start_date, end_date, status, finance_sync_flag, " +
		"create_time, update_time) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,NOW(3),NOW(3))"
	if _, err := q.ExecContext(ctx, query, id, p.TenantID, p.OrgID, p.OrgPath, p.ProjectNo, p.Name,
		nullableInt64(p.ManagerID), p.BudgetAmount, p.ActualCost, p.Progress,
		p.StartDate, p.EndDate, p.Status, p.FinanceSyncFlag); err != nil {
		return mapRepoErr(err, "", "project number already exists")
	}
	p.ID = id
	return nil
}

// scanProject 按 projectColumns 顺序读取一行项目。 | scanProject Read a row of project according to projectColumns order.
func scanProject(row interface{ Scan(dest ...any) error }) (*model.Project, error) {
	var (
		p         model.Project
		managerID sql.NullInt64
	)
	if err := row.Scan(&p.ID, &p.TenantID, &p.OrgID, &p.OrgPath, &p.ProjectNo, &p.Name, &managerID,
		&p.BudgetAmount, &p.ActualCost, &p.Progress, &p.StartDate, &p.EndDate, &p.Status,
		&p.FinanceSyncFlag, &p.CreateTime, &p.UpdateTime); err != nil {
		return nil, err
	}
	if managerID.Valid {
		v := managerID.Int64
		p.ManagerID = &v
	}
	return &p, nil
}

// GetProject 读取单个项目（排除已删除）。 | GetProject reads a single project (excluding deleted ones).
func (r *Repo) GetProject(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Project, error) {
	const query = "SELECT " + projectColumns + " FROM op_project WHERE tenant_id = ? AND id = ? AND deleted = 0"
	p, err := scanProject(q.QueryRowContext(ctx, query, tenantID, id))
	if err != nil {
		return nil, mapRepoErr(err, "project does not exist", "")
	}
	return p, nil
}

// LockProject 以行锁读取项目，供成本登记等并发敏感操作使用。 | LockProject Read project with row lock for concurrency-sensitive operations such as cost registration.
func (r *Repo) LockProject(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Project, error) {
	const query = "SELECT " + projectColumns + " FROM op_project WHERE tenant_id = ? AND id = ? AND deleted = 0 FOR UPDATE"
	p, err := scanProject(q.QueryRowContext(ctx, query, tenantID, id))
	if err != nil {
		return nil, mapRepoErr(err, "project does not exist", "")
	}
	return p, nil
}

// GetProjectByNo 按项目编号读取项目。 | GetProjectByNo Read a project by project number.
func (r *Repo) GetProjectByNo(ctx context.Context, q dbx.Querier, tenantID int64, projectNo string) (*model.Project, error) {
	const query = "SELECT " + projectColumns + " FROM op_project WHERE tenant_id = ? AND project_no = ? AND deleted = 0"
	p, err := scanProject(q.QueryRowContext(ctx, query, tenantID, projectNo))
	if err != nil {
		return nil, mapRepoErr(err, "project does not exist", "")
	}
	return p, nil
}

// UpdateProject 更新项目可编辑字段（编号生成后不可改）。 | UpdateProject Update editable fields of a project (cannot change after number is generated).
func (r *Repo) UpdateProject(ctx context.Context, q dbx.Querier, p *model.Project) error {
	const query = "UPDATE op_project SET org_id = ?, org_path = ?, name = ?, manager_id = ?, budget_amount = ?, " +
		"start_date = ?, end_date = ?, status = ?, update_time = NOW(3) " +
		"WHERE tenant_id = ? AND id = ? AND deleted = 0"
	if _, err := q.ExecContext(ctx, query, p.OrgID, p.OrgPath, p.Name, nullableInt64(p.ManagerID),
		p.BudgetAmount, p.StartDate, p.EndDate, p.Status, p.TenantID, p.ID); err != nil {
		return mapRepoErr(err, "", "")
	}
	return nil
}

// AddProjectCost 累加项目实际成本。 | AddProjectCost Accumulates the actual cost of the project.
func (r *Repo) AddProjectCost(ctx context.Context, q dbx.Querier, tenantID, id int64, delta decimals.Amount) error {
	const query = "UPDATE op_project SET actual_cost = actual_cost + ?, update_time = NOW(3) " +
		"WHERE tenant_id = ? AND id = ? AND deleted = 0"
	_, err := q.ExecContext(ctx, query, delta, tenantID, id)
	return mapRepoErr(err, "", "")
}

// UpdateProjectProgress 更新项目进度与状态。 | UpdateProjectProgress Update project progress and status.
func (r *Repo) UpdateProjectProgress(ctx context.Context, q dbx.Querier, tenantID, id int64, progress decimals.Amount, status string) error {
	const query = "UPDATE op_project SET progress = ?, status = ?, update_time = NOW(3) " +
		"WHERE tenant_id = ? AND id = ? AND deleted = 0"
	_, err := q.ExecContext(ctx, query, progress, status, tenantID, id)
	return mapRepoErr(err, "", "")
}

// UpdateProjectStatus 更新项目状态。 | UpdateProjectStatus Update project status.
func (r *Repo) UpdateProjectStatus(ctx context.Context, q dbx.Querier, tenantID, id int64, status string) error {
	const query = "UPDATE op_project SET status = ?, update_time = NOW(3) WHERE tenant_id = ? AND id = ? AND deleted = 0"
	_, err := q.ExecContext(ctx, query, status, tenantID, id)
	return mapRepoErr(err, "", "")
}

// SoftDeleteProject 逻辑删除项目。 | SoftDeleteProject Logically delete project.
func (r *Repo) SoftDeleteProject(ctx context.Context, q dbx.Querier, tenantID, id int64) error {
	const query = "UPDATE op_project SET deleted = 1, update_time = NOW(3) WHERE tenant_id = ? AND id = ? AND deleted = 0"
	_, err := q.ExecContext(ctx, query, tenantID, id)
	return mapRepoErr(err, "", "")
}

// ListProjects 分页查询项目列表，按数据权限过滤。 | ListProjects paginates the project list and filters according to data permissions.
func (r *Repo) ListProjects(ctx context.Context, tenantID int64, f ProjectFilter) ([]model.Project, int64, error) {
	cond, args, visible := scopeCondition(f.Scope, f.UserID, "org_id", "manager_id")
	if !visible {
		cond = " AND 1 = 0"
		args = nil
	}
	where := " WHERE tenant_id = ? AND deleted = 0" + cond
	params := append([]any{tenantID}, args...)
	if f.Status != "" {
		where += " AND status = ?"
		params = append(params, f.Status)
	}
	if pattern := likePattern(f.Keyword); pattern != "" {
		where += " AND (name LIKE ? OR project_no LIKE ?)"
		params = append(params, pattern, pattern)
	}
	if f.ManagerID > 0 {
		where += " AND manager_id = ?"
		params = append(params, f.ManagerID)
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM op_project"+where, params...).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	page := f.Page.Normalize()
	listQuery := "SELECT " + projectColumns + " FROM op_project" + where + " ORDER BY id DESC LIMIT ? OFFSET ?"
	rows, err := r.db.QueryContext(ctx, listQuery, append(params, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Project, 0, page.Limit())
	for rows.Next() {
		p, serr := scanProject(rows)
		if serr != nil {
			return nil, 0, mapRepoErr(serr, "", "")
		}
		list = append(list, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	return list, total, nil
}
