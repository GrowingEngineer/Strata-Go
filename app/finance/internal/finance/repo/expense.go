package repo

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
)

// expenseColumns 是 fin_expense 的查询列，顺序与 scanExpense 保持一致。 | expenseColumns Columns for querying fin_expense, order consistent with scanExpense.
const expenseColumns = "id, tenant_id, org_id, COALESCE(org_path, ''), bill_no, applicant_id, expense_type, " +
	"total_amount, COALESCE(currency, 'CNY'), status, process_inst_id, budget_id, voucher_id, approve_time, " +
	"created_by, create_time, update_time"

// itemColumns 是 fin_expense_item 的查询列。 | itemColumns Columns to query in fin_expense_item.
const itemColumns = "id, tenant_id, expense_id, fee_type, amount, tax_rate, tax_amount, invoice_id, occur_date, " +
	"COALESCE(remark, '')"

// ExpenseFilter 是报销单列表筛选条件。 | ExpenseFilter filters for expense report list conditions.
type ExpenseFilter struct {
	Status    string
	BillNo    string
	StartTime *time.Time
	EndTime   *time.Time
	Page      dbx.PageReq
	Scope     authx.OrgFilter
	UserID    int64
}

// CreateExpense 新建报销单及明细。 | CreateExpense creates new reimbursement orders and details.
func (r *Repo) CreateExpense(ctx context.Context, q dbx.Querier, e *model.Expense) error {
	if e.ID == 0 {
		e.ID = mustID()
	}
	_, err := q.ExecContext(ctx,
		"INSERT INTO fin_expense (id, tenant_id, org_id, org_path, bill_no, applicant_id, expense_type, "+
			"total_amount, currency, status, process_inst_id, budget_id, voucher_id, approve_time, created_by, deleted) "+
			"VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0)",
		e.ID, e.TenantID, e.OrgID, nullableString(e.OrgPath), e.BillNo, e.ApplicantID, e.ExpenseType,
		e.TotalAmount, e.Currency, e.Status, e.ProcessInstID, e.BudgetID, e.VoucherID, e.ApproveTime, e.CreatedBy)
	if err != nil {
		return mapRepoErr(err, "", "Expense claim number already exists: "+e.BillNo)
	}
	for i := range e.Items {
		e.Items[i].ExpenseID = e.ID
		e.Items[i].TenantID = e.TenantID
	}
	return r.insertItems(ctx, q, e.Items)
}

// insertItems 批量写入报销明细。 | insertItems Batch insert reimbursement details.
func (r *Repo) insertItems(ctx context.Context, q dbx.Querier, items []model.ExpenseItem) error {
	for i := range items {
		it := &items[i]
		if it.ID == 0 {
			it.ID = mustID()
		}
		_, err := q.ExecContext(ctx,
			"INSERT INTO fin_expense_item (id, tenant_id, expense_id, fee_type, amount, tax_rate, tax_amount, "+
				"invoice_id, occur_date, remark) VALUES (?,?,?,?,?,?,?,?,?,?)",
			it.ID, it.TenantID, it.ExpenseID, it.FeeType, it.Amount, it.TaxRate, it.TaxAmount,
			it.InvoiceID, it.OccurDate, nullableString(it.Remark))
		if err != nil {
			return mapRepoErr(err, "", "")
		}
	}
	return nil
}

// CreateExpenseItems 写入报销明细，需在事务内调用。 | CreateExpenseItems Write reimbursement details, must be called within a transaction.
// 供「修改草稿报销单」先删后插的场景复用。 | Reusable for scenarios of "modifying draft expense reports" that require delete-then-insert.
func (r *Repo) CreateExpenseItems(ctx context.Context, q dbx.Querier, e *model.Expense) error {
	return r.insertItems(ctx, q, e.Items)
}

// DeleteItems 删除报销单全部明细。 | DeleteItems deletes all reimbursement order details.
func (r *Repo) DeleteItems(ctx context.Context, q dbx.Querier, tenantID, expenseID int64) error {
	_, err := q.ExecContext(ctx,
		"DELETE FROM fin_expense_item WHERE tenant_id = ? AND expense_id = ?", tenantID, expenseID)
	return mapRepoErr(err, "", "")
}

// UpdateExpenseHead 更新报销单抬头（金额、类型、预算、申请人与组织）。 | UpdateExpenseHead Update reimbursement header (amount, type, budget, applicant and organization).
func (r *Repo) UpdateExpenseHead(ctx context.Context, q dbx.Querier, e *model.Expense) error {
	_, err := q.ExecContext(ctx,
		"UPDATE fin_expense SET org_id = ?, org_path = ?, expense_type = ?, applicant_id = ?, total_amount = ?, "+
			"currency = ?, budget_id = ?, update_time = NOW(3) WHERE tenant_id = ? AND id = ? AND deleted = 0",
		e.OrgID, nullableString(e.OrgPath), e.ExpenseType, e.ApplicantID, e.TotalAmount, e.Currency,
		e.BudgetID, e.TenantID, e.ID)
	return mapRepoErr(err, "", "")
}

// LockExpense 在事务内锁报销单行。 | LockExpense Lock reimbursement item row within transaction.
func (r *Repo) LockExpense(ctx context.Context, tx *sql.Tx, tenantID, id int64) (*model.Expense, error) {
	row := tx.QueryRowContext(ctx,
		"SELECT "+expenseColumns+" FROM fin_expense WHERE tenant_id = ? AND id = ? AND deleted = 0 FOR UPDATE",
		tenantID, id)
	e, err := scanExpense(row)
	if err != nil {
		return nil, mapRepoErr(err, "expense claim does not exist", "")
	}
	return &e, nil
}

// GetExpense 查询报销单，withItems 为真时同时取明细。 | GetExpense queries an expense report; if withItems is true, details are also retrieved.
func (r *Repo) GetExpense(ctx context.Context, tenantID, id int64, withItems bool) (*model.Expense, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+expenseColumns+" FROM fin_expense WHERE tenant_id = ? AND id = ? AND deleted = 0", tenantID, id)
	e, err := scanExpense(row)
	if err != nil {
		return nil, mapRepoErr(err, "expense claim does not exist", "")
	}
	if withItems {
		items, err := r.ListItems(ctx, tenantID, id)
		if err != nil {
			return nil, err
		}
		e.Items = items
	}
	return &e, nil
}

// GetExpenseByBillNo 按单号查询报销单。 | GetExpenseByBillNo queries reimbursement orders by bill number.
func (r *Repo) GetExpenseByBillNo(ctx context.Context, tenantID int64, billNo string) (*model.Expense, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+expenseColumns+" FROM fin_expense WHERE tenant_id = ? AND bill_no = ? AND deleted = 0",
		tenantID, billNo)
	e, err := scanExpense(row)
	if err != nil {
		return nil, mapRepoErr(err, "Expense claim does not exist: "+billNo, "")
	}
	return &e, nil
}

// ListItems 查询报销明细。 | ListItems Query reimbursement details.
func (r *Repo) ListItems(ctx context.Context, tenantID, expenseID int64) ([]model.ExpenseItem, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+itemColumns+" FROM fin_expense_item WHERE tenant_id = ? AND expense_id = ? ORDER BY id ASC",
		tenantID, expenseID)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	items := make([]model.ExpenseItem, 0, 8)
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return items, nil
}

// ListExpenses 分页查询报销单。 | ListExpenses Paginated query of reimbursement documents.
func (r *Repo) ListExpenses(ctx context.Context, tenantID int64, f ExpenseFilter) ([]model.Expense, int64, error) {
	where := " WHERE tenant_id = ? AND deleted = 0"
	args := []any{tenantID}
	if s := strings.TrimSpace(f.Status); s != "" {
		where += " AND status = ?"
		args = append(args, s)
	}
	if s := strings.TrimSpace(f.BillNo); s != "" {
		where += " AND bill_no LIKE ?"
		args = append(args, "%"+s+"%")
	}
	if f.StartTime != nil {
		where += " AND create_time >= ?"
		args = append(args, *f.StartTime)
	}
	if f.EndTime != nil {
		where += " AND create_time < ?"
		args = append(args, *f.EndTime)
	}
	cond, condArgs, visible := scopeCondition(f.Scope, f.UserID, "org_id", "created_by")
	if !visible {
		return []model.Expense{}, 0, nil
	}
	where += cond
	args = append(args, condArgs...)

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM fin_expense"+where, args...).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	req := f.Page.Normalize()
	pageArgs := append(append([]any{}, args...), req.Limit(), req.Offset())
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+expenseColumns+" FROM fin_expense"+where+" ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?",
		pageArgs...)
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Expense, 0, req.PageSize)
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	return list, total, nil
}

// UpdateExpenseStatus 按前置状态变更报销单状态。 | UpdateExpenseStatus changes the expense report status according to the prior status.
// opts 支持同时回写流程实例、审批时间、预算与凭证引用。 | opts supports simultaneously writing back process instance, approval time, budget, and voucher references.
type StatusUpdate struct {
	ProcessInstID *int64
	ApproveTime   *time.Time
	VoucherID     *int64
	BudgetID      *int64
	// ClearProcess 为真时把 process_inst_id 写回 NULL（例如撤回后重提）。 | ClearProcess If true, write process_inst_id back to NULL (e.g., after withdrawal and resubmission).
	ClearProcess bool
}

// UpdateExpenseStatus 更新报销单状态。 | UpdateExpenseStatus Update reimbursement document status.
func (r *Repo) UpdateExpenseStatus(
	ctx context.Context, q dbx.Querier, tenantID, id int64,
	from []string, to string, opts StatusUpdate,
) (bool, error) {
	query := "UPDATE fin_expense SET status = ?, update_time = NOW(3)"
	args := []any{to}
	if opts.ProcessInstID != nil {
		query += ", process_inst_id = ?"
		args = append(args, *opts.ProcessInstID)
	}
	if opts.ClearProcess {
		query += ", process_inst_id = NULL"
	}
	if opts.ApproveTime != nil {
		query += ", approve_time = ?"
		args = append(args, *opts.ApproveTime)
	}
	if opts.VoucherID != nil {
		query += ", voucher_id = ?"
		args = append(args, *opts.VoucherID)
	}
	if opts.BudgetID != nil {
		query += ", budget_id = ?"
		args = append(args, *opts.BudgetID)
	}
	query += " WHERE tenant_id = ? AND id = ? AND deleted = 0"
	args = append(args, tenantID, id)
	if len(from) > 0 {
		query += " AND status IN (" + placeholders(len(from)) + ")"
		for _, s := range from {
			args = append(args, s)
		}
	}
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return affected > 0, nil
}

// ListRunningExpenses 跨租户扫描审批中的报销单，供兜底轮询使用。 | ListRunningExpenses scans approval-in-progress expense reports across tenants for fallback polling use.
func (r *Repo) ListRunningExpenses(ctx context.Context, limit int) ([]model.Expense, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+expenseColumns+" FROM fin_expense "+
			"WHERE status = ? AND deleted = 0 AND process_inst_id IS NOT NULL "+
			"ORDER BY update_time ASC LIMIT ?", model.StatusRunning, limit)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Expense, 0, limit)
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return list, nil
}

func scanExpense(row interface{ Scan(...any) error }) (model.Expense, error) {
	var e model.Expense
	var instID, budgetID, voucherID sql.NullInt64
	var approveTime sql.NullTime
	err := row.Scan(&e.ID, &e.TenantID, &e.OrgID, &e.OrgPath, &e.BillNo, &e.ApplicantID, &e.ExpenseType,
		&e.TotalAmount, &e.Currency, &e.Status, &instID, &budgetID, &voucherID, &approveTime,
		&e.CreatedBy, &e.CreateTime, &e.UpdateTime)
	if err != nil {
		return model.Expense{}, err
	}
	if instID.Valid {
		v := instID.Int64
		e.ProcessInstID = &v
	}
	if budgetID.Valid {
		v := budgetID.Int64
		e.BudgetID = &v
	}
	if voucherID.Valid {
		v := voucherID.Int64
		e.VoucherID = &v
	}
	if approveTime.Valid {
		t := approveTime.Time
		e.ApproveTime = &t
	}
	return e, nil
}

func scanItem(row interface{ Scan(...any) error }) (model.ExpenseItem, error) {
	var it model.ExpenseItem
	var invoiceID sql.NullInt64
	var occurDate sql.NullTime
	err := row.Scan(&it.ID, &it.TenantID, &it.ExpenseID, &it.FeeType, &it.Amount, &it.TaxRate, &it.TaxAmount,
		&invoiceID, &occurDate, &it.Remark)
	if err != nil {
		return model.ExpenseItem{}, err
	}
	if invoiceID.Valid {
		v := invoiceID.Int64
		it.InvoiceID = &v
	}
	if occurDate.Valid {
		t := occurDate.Time
		it.OccurDate = &t
	}
	return it, nil
}
