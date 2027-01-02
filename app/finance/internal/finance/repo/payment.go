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

// paymentColumns 是 fin_payment 的查询列，顺序与 scanPayment 保持一致。 | paymentColumns are the query columns of fin_payment, the order is consistent with scanPayment.
const paymentColumns = "id, tenant_id, org_id, pay_no, biz_type, biz_id, payee_name, COALESCE(payee_account, ''), " +
	"amount, status, pay_date, process_inst_id, voucher_id, create_time, update_time"

// PaymentFilter 是付款单列表筛选条件。 | PaymentFilter Filter criteria for payment list.
type PaymentFilter struct {
	Status string
	PayNo  string
	Page   dbx.PageReq
	Scope  authx.OrgFilter
}

// CreatePayment 新建付款单。 | CreatePayment Create a new payment order.
func (r *Repo) CreatePayment(ctx context.Context, p *model.Payment) error {
	if p.ID == 0 {
		p.ID = mustID()
	}
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO fin_payment (id, tenant_id, org_id, pay_no, biz_type, biz_id, payee_name, payee_account, "+
			"amount, status, pay_date, process_inst_id, voucher_id) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)",
		p.ID, p.TenantID, p.OrgID, p.PayNo, p.BizType, p.BizID, p.PayeeName, nullableString(p.PayeeAccount),
		p.Amount, p.Status, p.PayDate, p.ProcessInstID, p.VoucherID)
	return mapRepoErr(err, "", "Payment order number already exists: "+p.PayNo)
}

// GetPayment 查询付款单。 | GetPayment queries payment documents.
func (r *Repo) GetPayment(ctx context.Context, tenantID, id int64) (*model.Payment, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+paymentColumns+" FROM fin_payment WHERE tenant_id = ? AND id = ?", tenantID, id)
	p, err := scanPayment(row)
	if err != nil {
		return nil, mapRepoErr(err, "payment order does not exist", "")
	}
	return &p, nil
}

// LockPayment 在事务内锁付款单行。 | LockPayment locks payment order lines within a transaction.
func (r *Repo) LockPayment(ctx context.Context, tx *sql.Tx, tenantID, id int64) (*model.Payment, error) {
	row := tx.QueryRowContext(ctx,
		"SELECT "+paymentColumns+" FROM fin_payment WHERE tenant_id = ? AND id = ? FOR UPDATE", tenantID, id)
	p, err := scanPayment(row)
	if err != nil {
		return nil, mapRepoErr(err, "payment order does not exist", "")
	}
	return &p, nil
}

// ListPayments 分页查询付款单。 | ListPayments Paginate query of payments.
func (r *Repo) ListPayments(ctx context.Context, tenantID int64, f PaymentFilter) ([]model.Payment, int64, error) {
	where := " WHERE tenant_id = ?"
	args := []any{tenantID}
	if s := strings.TrimSpace(f.Status); s != "" {
		where += " AND status = ?"
		args = append(args, s)
	}
	if s := strings.TrimSpace(f.PayNo); s != "" {
		where += " AND pay_no LIKE ?"
		args = append(args, "%"+s+"%")
	}
	cond, condArgs, visible := scopeCondition(f.Scope, 0, "org_id", "")
	if !visible {
		return []model.Payment{}, 0, nil
	}
	where += cond
	args = append(args, condArgs...)

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM fin_payment"+where, args...).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	req := f.Page.Normalize()
	pageArgs := append(append([]any{}, args...), req.Limit(), req.Offset())
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+paymentColumns+" FROM fin_payment"+where+" ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?",
		pageArgs...)
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Payment, 0, req.PageSize)
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	return list, total, nil
}

// PaymentStatusUpdate 承载付款单状态变更时同时回写的字段。 | PaymentStatusUpdate Fields updated concurrently when carrying payment order status changes.
type PaymentStatusUpdate struct {
	ProcessInstID *int64
	VoucherID     *int64
	PayDate       *time.Time
}

// UpdatePaymentStatus 按前置状态变更付款单状态。 | UpdatePaymentStatus changes payment document status according to prior status.
func (r *Repo) UpdatePaymentStatus(
	ctx context.Context, q dbx.Querier, tenantID, id int64,
	from []string, to string, opts PaymentStatusUpdate,
) (bool, error) {
	query := "UPDATE fin_payment SET status = ?, update_time = NOW(3)"
	args := []any{to}
	if opts.ProcessInstID != nil {
		query += ", process_inst_id = ?"
		args = append(args, *opts.ProcessInstID)
	}
	if opts.VoucherID != nil {
		query += ", voucher_id = ?"
		args = append(args, *opts.VoucherID)
	}
	if opts.PayDate != nil {
		query += ", pay_date = ?"
		args = append(args, *opts.PayDate)
	}
	query += " WHERE tenant_id = ? AND id = ?"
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

// ListRunningPayments 跨租户扫描审批中的付款单，供兜底轮询使用。 | ListRunningPayments scans approval payments across tenants for fallback polling.
func (r *Repo) ListRunningPayments(ctx context.Context, limit int) ([]model.Payment, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+paymentColumns+" FROM fin_payment "+
			"WHERE status = ? AND process_inst_id IS NOT NULL "+
			"ORDER BY update_time ASC LIMIT ?", model.StatusRunning, limit)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Payment, 0, limit)
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return list, nil
}

func scanPayment(row interface{ Scan(...any) error }) (model.Payment, error) {
	var p model.Payment
	var payDate sql.NullTime
	var instID, voucherID sql.NullInt64
	err := row.Scan(&p.ID, &p.TenantID, &p.OrgID, &p.PayNo, &p.BizType, &p.BizID, &p.PayeeName, &p.PayeeAccount,
		&p.Amount, &p.Status, &payDate, &instID, &voucherID, &p.CreateTime, &p.UpdateTime)
	if err != nil {
		return model.Payment{}, err
	}
	if payDate.Valid {
		t := payDate.Time
		p.PayDate = &t
	}
	if instID.Valid {
		v := instID.Int64
		p.ProcessInstID = &v
	}
	if voucherID.Valid {
		v := voucherID.Int64
		p.VoucherID = &v
	}
	return p, nil
}
