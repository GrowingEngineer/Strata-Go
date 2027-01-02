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

// invoiceColumns 是 fin_invoice 的查询列，顺序与 scanInvoice 保持一致。 | invoiceColumns Columns to query in fin_invoice, order consistent with scanInvoice.
const invoiceColumns = "id, tenant_id, org_id, invoice_type, COALESCE(invoice_code, ''), invoice_no, " +
	"amount, tax_amount, issue_date, COALESCE(seller_name, ''), file_id, verify_status, create_time"

// InvoiceFilter 是发票列表筛选条件。 | InvoiceFilter filters for invoice list conditions.
type InvoiceFilter struct {
	VerifyStatus string
	InvoiceNo    string
	StartTime    *time.Time
	EndTime      *time.Time
	Page         dbx.PageReq
	Scope        authx.OrgFilter
}

// CreateInvoice 登记发票，同租户发票号唯一。 | CreateInvoice registers an invoice, unique invoice number within the same tenant.
func (r *Repo) CreateInvoice(ctx context.Context, v *model.Invoice) error {
	if v.ID == 0 {
		v.ID = mustID()
	}
	if v.VerifyStatus == "" {
		v.VerifyStatus = model.InvoiceUnverified
	}
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO fin_invoice (id, tenant_id, org_id, invoice_type, invoice_code, invoice_no, amount, "+
			"tax_amount, issue_date, seller_name, file_id, verify_status) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)",
		v.ID, v.TenantID, v.OrgID, v.InvoiceType, nullableString(v.InvoiceCode), v.InvoiceNo, v.Amount,
		v.TaxAmount, v.IssueDate, nullableString(v.SellerName), v.FileID, v.VerifyStatus)
	return mapRepoErr(err, "", "Invoice number already exists: "+v.InvoiceNo)
}

// GetInvoice 查询发票。 | GetInvoice Query invoice.
func (r *Repo) GetInvoice(ctx context.Context, tenantID, id int64) (*model.Invoice, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+invoiceColumns+" FROM fin_invoice WHERE tenant_id = ? AND id = ?", tenantID, id)
	v, err := scanInvoice(row)
	if err != nil {
		return nil, mapRepoErr(err, "invoice does not exist", "")
	}
	return &v, nil
}

// ListInvoices 分页查询发票。 | ListInvoices Paginated query of invoices.
func (r *Repo) ListInvoices(ctx context.Context, tenantID int64, f InvoiceFilter) ([]model.Invoice, int64, error) {
	where := " WHERE tenant_id = ?"
	args := []any{tenantID}
	if s := strings.TrimSpace(f.VerifyStatus); s != "" {
		where += " AND verify_status = ?"
		args = append(args, s)
	}
	if s := strings.TrimSpace(f.InvoiceNo); s != "" {
		where += " AND invoice_no LIKE ?"
		args = append(args, "%"+s+"%")
	}
	if f.StartTime != nil {
		where += " AND issue_date >= ?"
		args = append(args, *f.StartTime)
	}
	if f.EndTime != nil {
		where += " AND issue_date < ?"
		args = append(args, *f.EndTime)
	}
	cond, condArgs, visible := scopeCondition(f.Scope, 0, "org_id", "")
	if !visible {
		return []model.Invoice{}, 0, nil
	}
	where += cond
	args = append(args, condArgs...)

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM fin_invoice"+where, args...).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	req := f.Page.Normalize()
	pageArgs := append(append([]any{}, args...), req.Limit(), req.Offset())
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+invoiceColumns+" FROM fin_invoice"+where+" ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?",
		pageArgs...)
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Invoice, 0, req.PageSize)
	for rows.Next() {
		v, err := scanInvoice(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	return list, total, nil
}

// UpdateInvoiceVerify 更新发票查验状态。 | UpdateInvoiceVerify updates invoice verification status.
func (r *Repo) UpdateInvoiceVerify(ctx context.Context, tenantID, id int64, status string) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		"UPDATE fin_invoice SET verify_status = ? WHERE tenant_id = ? AND id = ?", status, tenantID, id)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return affected > 0, nil
}

func scanInvoice(row interface{ Scan(...any) error }) (model.Invoice, error) {
	var v model.Invoice
	var issueDate sql.NullTime
	var fileID sql.NullInt64
	err := row.Scan(&v.ID, &v.TenantID, &v.OrgID, &v.InvoiceType, &v.InvoiceCode, &v.InvoiceNo,
		&v.Amount, &v.TaxAmount, &issueDate, &v.SellerName, &fileID, &v.VerifyStatus, &v.CreateTime)
	if err != nil {
		return model.Invoice{}, err
	}
	if issueDate.Valid {
		v.IssueDate = issueDate.Time
	}
	if fileID.Valid {
		id := fileID.Int64
		v.FileID = &id
	}
	return v, nil
}
