package repo

import (
	"context"
	"database/sql"
	"strings"

	"strata/app/finance/internal/finance/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
)

// budgetColumns 是 fin_budget 的查询列，顺序与 scanBudget 保持一致。 | budgetColumns Columns to query in fin_budget, order consistent with scanBudget.
const budgetColumns = "id, tenant_id, org_id, COALESCE(org_path, ''), `year`, subject_code, " +
	"total_amount, used_amount, frozen_amount, version, create_time, update_time"

// execColumns 是 fin_budget_exec 的查询列。 | execColumns are query columns of fin_budget_exec.
const execColumns = "id, tenant_id, budget_id, biz_type, biz_id, amount, exec_type, exec_time"

// CreateBudget 新增预算，同租户同组织同年同科目唯一。 | CreateBudget adds a new budget, unique within the same tenant, organization, year, and account.
func (r *Repo) CreateBudget(ctx context.Context, b *model.Budget) error {
	if b.ID == 0 {
		b.ID = mustID()
	}
	if b.Version == 0 {
		b.Version = 1
	}
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO fin_budget (id, tenant_id, org_id, org_path, `year`, subject_code, "+
			"total_amount, used_amount, frozen_amount, version) VALUES (?,?,?,?,?,?,?,?,?,?)",
		b.ID, b.TenantID, b.OrgID, nullableString(b.OrgPath), b.Year, b.SubjectCode,
		b.TotalAmount, b.UsedAmount, b.FrozenAmount, b.Version)
	return mapRepoErr(err, "", "A budget already exists for the same organization, year and subject: "+b.SubjectCode)
}

// GetBudget 按主键查询预算。 | GetBudget Query budget by primary key.
func (r *Repo) GetBudget(ctx context.Context, tenantID, id int64) (*model.Budget, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+budgetColumns+" FROM fin_budget WHERE tenant_id = ? AND id = ?", tenantID, id)
	b, err := scanBudget(row)
	if err != nil {
		return nil, mapRepoErr(err, "budget does not exist", "")
	}
	return &b, nil
}

// LockBudget 在事务内锁预算行。 | LockBudget Lock budget row within transaction.
func (r *Repo) LockBudget(ctx context.Context, tx *sql.Tx, tenantID, id int64) (*model.Budget, error) {
	row := tx.QueryRowContext(ctx,
		"SELECT "+budgetColumns+" FROM fin_budget WHERE tenant_id = ? AND id = ? FOR UPDATE", tenantID, id)
	b, err := scanBudget(row)
	if err != nil {
		return nil, mapRepoErr(err, "budget does not exist", "")
	}
	return &b, nil
}

// BudgetFilter 是预算列表筛选条件。 | BudgetFilter filters for budget list conditions.
type BudgetFilter struct {
	Year    int
	Subject string
	Page    dbx.PageReq
	Scope   authx.OrgFilter
}

// ListBudgets 分页查询预算。 | ListBudgets queries budgets with pagination.
func (r *Repo) ListBudgets(ctx context.Context, tenantID int64, f BudgetFilter) ([]model.Budget, int64, error) {
	where := " WHERE tenant_id = ?"
	args := []any{tenantID}
	if f.Year > 0 {
		where += " AND `year` = ?"
		args = append(args, f.Year)
	}
	if s := strings.TrimSpace(f.Subject); s != "" {
		where += " AND subject_code = ?"
		args = append(args, s)
	}
	cond, condArgs, visible := scopeCondition(f.Scope, 0, "org_id", "")
	if !visible {
		return []model.Budget{}, 0, nil
	}
	where += cond
	args = append(args, condArgs...)

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM fin_budget"+where, args...).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	req := f.Page.Normalize()
	pageArgs := append(append([]any{}, args...), req.Limit(), req.Offset())
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+budgetColumns+" FROM fin_budget"+where+" ORDER BY `year` DESC, subject_code ASC LIMIT ? OFFSET ?",
		pageArgs...)
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Budget, 0, req.PageSize)
	for rows.Next() {
		b, err := scanBudget(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, b)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	return list, total, nil
}

// UpdateBudgetTotal 调整预算总额：乐观锁 + 不得低于已用加冻结。 | UpdateBudgetTotal Adjust total budget: optimistic lock, cannot be less than used plus frozen.
func (r *Repo) UpdateBudgetTotal(ctx context.Context, tenantID, id int64, total decimals.Amount, version int) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		"UPDATE fin_budget SET total_amount = ?, version = version + 1, update_time = NOW(3) "+
			"WHERE tenant_id = ? AND id = ? AND version = ? AND ? >= used_amount + frozen_amount",
		total, tenantID, id, version, total)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return affected > 0, nil
}

// FreezeBudget 冻结预算（原子校验可用额）。 | FreezeBudget Freeze budget (atomically check available amount).
func (r *Repo) FreezeBudget(ctx context.Context, q dbx.Querier, tenantID, id int64, amount decimals.Amount) (bool, error) {
	res, err := q.ExecContext(ctx,
		"UPDATE fin_budget SET frozen_amount = frozen_amount + ?, version = version + 1, update_time = NOW(3) "+
			"WHERE tenant_id = ? AND id = ? AND total_amount - used_amount - frozen_amount >= ?",
		amount, tenantID, id, amount)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return affected > 0, nil
}

// ReleaseBudget 释放冻结（frozen 减少，used 不变）。 | ReleaseBudget releases freezes (frozen decreases, used remains unchanged).
func (r *Repo) ReleaseBudget(ctx context.Context, q dbx.Querier, tenantID, id int64, amount decimals.Amount) (bool, error) {
	res, err := q.ExecContext(ctx,
		"UPDATE fin_budget SET frozen_amount = frozen_amount - ?, version = version + 1, update_time = NOW(3) "+
			"WHERE tenant_id = ? AND id = ? AND frozen_amount >= ?",
		amount, tenantID, id, amount)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return affected > 0, nil
}

// ConsumeBudget 冻结转已用（frozen 减少，used 增加）。 | ConsumeBudget converts frozen to used (frozen decreases, used increases).
func (r *Repo) ConsumeBudget(ctx context.Context, q dbx.Querier, tenantID, id int64, amount decimals.Amount) (bool, error) {
	res, err := q.ExecContext(ctx,
		"UPDATE fin_budget SET frozen_amount = frozen_amount - ?, used_amount = used_amount + ?, "+
			"version = version + 1, update_time = NOW(3) "+
			"WHERE tenant_id = ? AND id = ? AND frozen_amount >= ?",
		amount, amount, tenantID, id, amount)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return affected > 0, nil
}

// UpsertExec 写入预算执行流水。uk_biz_exec(biz_type, biz_id, exec_type) 保证 | UpsertExec Write budget execution transaction. uk_biz_exec(biz_type, biz_id, exec_type) ensures uniqueness.
// 同一单据同一动作只有一条流水，重复执行时更新金额与时间（幂等）。 | For the same document and action, there is only one record; on repeated execution, update amount and time (idempotent).
func (r *Repo) UpsertExec(ctx context.Context, q dbx.Querier, e *model.BudgetExec) error {
	if e.ID == 0 {
		e.ID = mustID()
	}
	_, err := q.ExecContext(ctx,
		"INSERT INTO fin_budget_exec (id, tenant_id, budget_id, biz_type, biz_id, amount, exec_type, exec_time) "+
			"VALUES (?,?,?,?,?,?,?,NOW(3)) ON DUPLICATE KEY UPDATE amount = ?, exec_time = NOW(3)",
		e.ID, e.TenantID, e.BudgetID, e.BizType, e.BizID, e.Amount, e.ExecType, e.Amount)
	return mapRepoErr(err, "", "")
}

// GetExec 查询某单据某动作的流水金额。 | GetExec queries the transaction amount of a specific action on a document.
func (r *Repo) GetExec(ctx context.Context, q dbx.Querier, tenantID, budgetID int64, bizType, bizID, execType string) (*model.BudgetExec, error) {
	row := q.QueryRowContext(ctx,
		"SELECT "+execColumns+" FROM fin_budget_exec WHERE tenant_id = ? AND budget_id = ? "+
			"AND biz_type = ? AND biz_id = ? AND exec_type = ?",
		tenantID, budgetID, bizType, bizID, execType)
	var e model.BudgetExec
	err := row.Scan(&e.ID, &e.TenantID, &e.BudgetID, &e.BizType, &e.BizID, &e.Amount, &e.ExecType, &e.ExecTime)
	if err != nil {
		return nil, mapRepoErr(err, "budget execution transaction does not exist", "")
	}
	return &e, nil
}

// ListExecs 分页查询预算执行流水。 | ListExecs queries budget execution transactions with pagination.
func (r *Repo) ListExecs(ctx context.Context, tenantID, budgetID int64, page dbx.PageReq) ([]model.BudgetExec, int64, error) {
	var total int64
	if err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM fin_budget_exec WHERE tenant_id = ? AND budget_id = ?",
		tenantID, budgetID).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	req := page.Normalize()
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+execColumns+" FROM fin_budget_exec WHERE tenant_id = ? AND budget_id = ? "+
			"ORDER BY exec_time DESC, id DESC LIMIT ? OFFSET ?",
		tenantID, budgetID, req.Limit(), req.Offset())
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.BudgetExec, 0, req.PageSize)
	for rows.Next() {
		var e model.BudgetExec
		if err := rows.Scan(&e.ID, &e.TenantID, &e.BudgetID, &e.BizType, &e.BizID, &e.Amount, &e.ExecType, &e.ExecTime); err != nil {
			return nil, 0, mapRepoErr(err, "", "")
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	return list, total, nil
}

func scanBudget(row interface{ Scan(...any) error }) (model.Budget, error) {
	var b model.Budget
	err := row.Scan(&b.ID, &b.TenantID, &b.OrgID, &b.OrgPath, &b.Year, &b.SubjectCode,
		&b.TotalAmount, &b.UsedAmount, &b.FrozenAmount, &b.Version, &b.CreateTime, &b.UpdateTime)
	if err != nil {
		return model.Budget{}, err
	}
	return b, nil
}
