package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
)

// voucherColumns 是 fin_voucher 的查询列，顺序与 scanVoucher 保持一致。 | voucherColumns are query columns of fin_voucher, sequence consistent with scanVoucher.
const voucherColumns = "id, tenant_id, org_id, `year`, `month`, voucher_no, biz_type, COALESCE(biz_id, ''), " +
	"COALESCE(summary, ''), total_debit, total_credit, status, post_time, create_time"

// entryColumns 是 fin_voucher_entry 的查询列，顺序与 scanEntry 保持一致。 | entryColumns are the query columns of fin_voucher_entry, the order is consistent with scanEntry.
const entryColumns = "id, tenant_id, voucher_id, line_no, account_code, COALESCE(summary, ''), " +
	"debit_amount, credit_amount, aux_json"

// VoucherFilter 是凭证列表筛选条件。 | VoucherFilter is a filter condition for the list of vouchers.
type VoucherFilter struct {
	Year    int
	Month   int
	Status  string
	BizType string
	Page    dbx.PageReq
	// Scope 为当前登录人的数据权限过滤条件（凭证按 org_id 过滤）。 | Scope is the data permission filtering condition for the currently logged-in user (vouchers are filtered by org_id).
	Scope authx.OrgFilter
}

// AccountSum 是试算平衡表的科目发生额聚合结果。 | AccountSum is the aggregated result of account transaction amounts in the trial balance.
type AccountSum struct {
	AccountCode string
	Debit       decimals.Amount
	Credit      decimals.Amount
}

// CreateVoucher 新建凭证及其分录，需在事务内调用。 | CreateVoucher to create a new voucher and its entries, needs to be called within a transaction.
func (r *Repo) CreateVoucher(ctx context.Context, q dbx.Querier, v *model.Voucher) error {
	if v.ID == 0 {
		v.ID = mustID()
	}
	_, err := q.ExecContext(ctx,
		"INSERT INTO fin_voucher (id, tenant_id, org_id, `year`, `month`, voucher_no, biz_type, biz_id, summary, "+
			"total_debit, total_credit, status, post_time) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)",
		v.ID, v.TenantID, v.OrgID, v.Year, v.Month, v.VoucherNo, v.BizType, nullableString(v.BizID),
		nullableString(v.Summary), v.TotalDebit, v.TotalCredit, v.Status, v.PostTime)
	if err != nil {
		return mapRepoErr(err, "", "Voucher number already exists: "+v.VoucherNo)
	}
	for i := range v.Entries {
		v.Entries[i].VoucherID = v.ID
		v.Entries[i].TenantID = v.TenantID
	}
	return r.insertEntries(ctx, q, v.Entries)
}

// insertEntries 批量写入分录。 | insertEntries batch writes entries.
func (r *Repo) insertEntries(ctx context.Context, q dbx.Querier, entries []model.VoucherEntry) error {
	for i := range entries {
		e := &entries[i]
		if e.ID == 0 {
			e.ID = mustID()
		}
		var aux any
		if len(e.AuxJSON) > 0 {
			aux = string(e.AuxJSON)
		}
		_, err := q.ExecContext(ctx,
			"INSERT INTO fin_voucher_entry (id, tenant_id, voucher_id, line_no, account_code, summary, "+
				"debit_amount, credit_amount, aux_json) VALUES (?,?,?,?,?,?,?,?,?)",
			e.ID, e.TenantID, e.VoucherID, e.LineNo, e.AccountCode, nullableString(e.Summary),
			e.DebitAmount, e.CreditAmount, aux)
		if err != nil {
			return mapRepoErr(err, "", "")
		}
	}
	return nil
}

// CreateVoucherEntries 写入凭证分录，需在事务内调用。 | CreateVoucherEntries writes voucher entries and must be called within a transaction.
// 供「修改草稿凭证」先删后插的场景复用。 | It is reused in scenarios of "Modify Draft Voucher" where delete is followed by insert.
func (r *Repo) CreateVoucherEntries(ctx context.Context, q dbx.Querier, v *model.Voucher) error {
	return r.insertEntries(ctx, q, v.Entries)
}

// DeleteEntries 删除凭证全部分录。 | DeleteEntries deletes all entries of a voucher.
func (r *Repo) DeleteEntries(ctx context.Context, q dbx.Querier, tenantID, voucherID int64) error {
	_, err := q.ExecContext(ctx,
		"DELETE FROM fin_voucher_entry WHERE tenant_id = ? AND voucher_id = ?", tenantID, voucherID)
	return mapRepoErr(err, "", "")
}

// UpdateVoucherContent 更新凭证抬头与合计（仅 DRAFT 使用，调用方需先锁行）。 | UpdateVoucherContent updates the voucher header and total (used only in DRAFT; the caller must lock the line first).
func (r *Repo) UpdateVoucherContent(ctx context.Context, q dbx.Querier, v *model.Voucher) error {
	_, err := q.ExecContext(ctx,
		"UPDATE fin_voucher SET org_id = ?, summary = ?, total_debit = ?, total_credit = ? "+
			"WHERE tenant_id = ? AND id = ?",
		v.OrgID, nullableString(v.Summary), v.TotalDebit, v.TotalCredit, v.TenantID, v.ID)
	return mapRepoErr(err, "", "")
}

// LockVoucher 在事务内按主键锁行，用于状态机变更。 | LockVoucher locks rows by primary key within a transaction, used for state machine changes.
func (r *Repo) LockVoucher(ctx context.Context, tx *sql.Tx, tenantID, id int64) (*model.Voucher, error) {
	row := tx.QueryRowContext(ctx,
		"SELECT "+voucherColumns+" FROM fin_voucher WHERE tenant_id = ? AND id = ? FOR UPDATE", tenantID, id)
	v, err := scanVoucher(row)
	if err != nil {
		return nil, mapRepoErr(err, "voucher does not exist", "")
	}
	return &v, nil
}

// UpdateVoucherStatus 按前置状态做状态变更；from 为空表示不限制前置状态。 | UpdateVoucherStatus changes the status according to the prerequisite status; from being empty means no restriction on the prerequisite status.
func (r *Repo) UpdateVoucherStatus(
	ctx context.Context, q dbx.Querier, tenantID, id int64,
	from []string, to string, postTime *time.Time,
) (bool, error) {
	query := "UPDATE fin_voucher SET status = ?"
	args := []any{to}
	if postTime != nil {
		query += ", post_time = ?"
		args = append(args, *postTime)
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

// GetVoucher 查询凭证详情（含分录）。 | GetVoucher query voucher details (including entries).
func (r *Repo) GetVoucher(ctx context.Context, tenantID, id int64) (*model.Voucher, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+voucherColumns+" FROM fin_voucher WHERE tenant_id = ? AND id = ?", tenantID, id)
	v, err := scanVoucher(row)
	if err != nil {
		return nil, mapRepoErr(err, "voucher does not exist", "")
	}
	entries, err := r.listEntries(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	v.Entries = entries
	return &v, nil
}

// GetVoucherByNo 按凭证号查询凭证。 | GetVoucherByNo Query vouchers by voucher number.
func (r *Repo) GetVoucherByNo(ctx context.Context, tenantID int64, no string) (*model.Voucher, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+voucherColumns+" FROM fin_voucher WHERE tenant_id = ? AND voucher_no = ?", tenantID, no)
	v, err := scanVoucher(row)
	if err != nil {
		return nil, mapRepoErr(err, "Voucher does not exist: "+no, "")
	}
	return &v, nil
}

// listEntries 查询凭证分录，按行号升序。 | listEntries queries voucher entries, in ascending order by line number.
func (r *Repo) listEntries(ctx context.Context, tenantID, voucherID int64) ([]model.VoucherEntry, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+entryColumns+" FROM fin_voucher_entry WHERE tenant_id = ? AND voucher_id = ? ORDER BY line_no ASC",
		tenantID, voucherID)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	entries := make([]model.VoucherEntry, 0, 8)
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return entries, nil
}

// ListVouchers 分页查询凭证（不含分录）。 | ListVouchers queries vouchers with pagination (excluding entries).
func (r *Repo) ListVouchers(ctx context.Context, tenantID int64, f VoucherFilter) ([]model.Voucher, int64, error) {
	where := " WHERE tenant_id = ?"
	args := []any{tenantID}
	if f.Year > 0 {
		where += " AND `year` = ?"
		args = append(args, f.Year)
	}
	if f.Month > 0 {
		where += " AND `month` = ?"
		args = append(args, f.Month)
	}
	if s := strings.TrimSpace(f.Status); s != "" {
		where += " AND status = ?"
		args = append(args, s)
	}
	if s := strings.TrimSpace(f.BizType); s != "" {
		where += " AND biz_type = ?"
		args = append(args, s)
	}
	cond, condArgs, visible := scopeCondition(f.Scope, 0, "org_id", "")
	if !visible {
		return []model.Voucher{}, 0, nil
	}
	where += cond
	args = append(args, condArgs...)

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM fin_voucher"+where, args...).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	req := f.Page.Normalize()
	pageArgs := append(append([]any{}, args...), req.Limit(), req.Offset())
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+voucherColumns+" FROM fin_voucher"+where+" ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?",
		pageArgs...)
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Voucher, 0, req.PageSize)
	for rows.Next() {
		v, err := scanVoucher(rows)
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

// SumPostedEntries 按科目聚合某期间已过账凭证的借贷发生额。 | SumPostedEntries aggregates the debit and credit amounts of posted vouchers for a certain period by account.
func (r *Repo) SumPostedEntries(ctx context.Context, tenantID int64, year, month int) ([]AccountSum, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT e.account_code, SUM(e.debit_amount), SUM(e.credit_amount) "+
			"FROM fin_voucher_entry e JOIN fin_voucher v ON v.id = e.voucher_id AND v.tenant_id = e.tenant_id "+
			"WHERE v.tenant_id = ? AND v.`year` = ? AND v.`month` = ? AND v.status = ? "+
			"GROUP BY e.account_code ORDER BY e.account_code ASC",
		tenantID, year, month, model.VoucherPosted)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	sums := make([]AccountSum, 0, 32)
	for rows.Next() {
		var s AccountSum
		if err := rows.Scan(&s.AccountCode, &s.Debit, &s.Credit); err != nil {
			return nil, mapRepoErr(err, "", "")
		}
		sums = append(sums, s)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return sums, nil
}

func scanVoucher(row interface{ Scan(...any) error }) (model.Voucher, error) {
	var v model.Voucher
	var postTime sql.NullTime
	err := row.Scan(&v.ID, &v.TenantID, &v.OrgID, &v.Year, &v.Month, &v.VoucherNo, &v.BizType, &v.BizID,
		&v.Summary, &v.TotalDebit, &v.TotalCredit, &v.Status, &postTime, &v.CreateTime)
	if err != nil {
		return model.Voucher{}, err
	}
	if postTime.Valid {
		t := postTime.Time
		v.PostTime = &t
	}
	return v, nil
}

func scanEntry(row interface{ Scan(...any) error }) (model.VoucherEntry, error) {
	var e model.VoucherEntry
	var aux []byte
	err := row.Scan(&e.ID, &e.TenantID, &e.VoucherID, &e.LineNo, &e.AccountCode, &e.Summary,
		&e.DebitAmount, &e.CreditAmount, &aux)
	if err != nil {
		return model.VoucherEntry{}, err
	}
	if len(aux) > 0 {
		e.AuxJSON = json.RawMessage(aux)
	}
	return e, nil
}

// placeholders 返回 n 个逗号分隔的 ? 占位符。 | placeholders Returns n comma-separated ? placeholders.
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// nullableString 空串写 NULL，便于唯一键与 COALESCE 口径统一。 | nullableString writes NULL for empty strings, to unify unique key and COALESCE standards.
func nullableString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
