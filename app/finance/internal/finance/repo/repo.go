// Package repo 是 biz_finance 库的仓储层，直接使用 database/sql 与 dbx 事务助手。 | Package repo Repository layer of biz_finance, directly using database/sql and dbx transaction helper.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// accountColumns 是 fin_account 的查询列，顺序与 scanAccount 保持一致。 | accountColumns Columns to query in fin_account, order consistent with scanAccount.
const accountColumns = "id, tenant_id, code, name, parent_id, `level`, direction, is_leaf, status, create_time"

// periodColumns 是 fin_period 的查询列，顺序与 scanPeriod 保持一致。 | periodColumns are query columns of fin_period, sequence consistent with scanPeriod.
const periodColumns = "id, tenant_id, `year`, `month`, status, close_time, close_by"

// Repo 是 biz_finance 库的仓储实现。 | Repo is the repository implementation of the biz_finance database.
type Repo struct {
	db dbx.DB
}

// New 创建仓储。 | New create warehouse.
func New(db dbx.DB) *Repo { return &Repo{db: db} }

// DB 返回底层数据库句柄，供服务层开启事务。 | DB Returns the underlying database handle for service layer to open transactions.
func (r *Repo) DB() dbx.DB { return r.db }

// scopeCondition 依据数据权限产出 SQL 条件片段。 | scopeCondition Produce SQL condition fragment based on data permissions.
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

// ---------------- 科目 | Account ----------------

// ListAccounts 返回租户全部科目，按编码升序。 | ListAccounts returns all accounts of a tenant, sorted by code in ascending order.
func (r *Repo) ListAccounts(ctx context.Context, tenantID int64) ([]model.Account, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+accountColumns+" FROM fin_account WHERE tenant_id = ? ORDER BY code ASC", tenantID)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	accounts := make([]model.Account, 0, 64)
	for rows.Next() {
		acc, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, acc)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return accounts, nil
}

// GetAccount 按主键查询科目。 | GetAccount Query account by primary key.
func (r *Repo) GetAccount(ctx context.Context, tenantID, id int64) (*model.Account, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+accountColumns+" FROM fin_account WHERE tenant_id = ? AND id = ?", tenantID, id)
	acc, err := scanAccount(row)
	if err != nil {
		return nil, mapRepoErr(err, "subject does not exist", "")
	}
	return &acc, nil
}

// GetAccountByCode 按编码查询科目。 | GetAccountByCode Query account by code.
func (r *Repo) GetAccountByCode(ctx context.Context, tenantID int64, code string) (*model.Account, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+accountColumns+" FROM fin_account WHERE tenant_id = ? AND code = ?", tenantID, code)
	acc, err := scanAccount(row)
	if err != nil {
		return nil, mapRepoErr(err, "Subject does not exist: "+code, "")
	}
	return &acc, nil
}

// ListAccountsByCodes 批量按编码查询科目。 | ListAccountsByCodes batch query accounts by codes.
func (r *Repo) ListAccountsByCodes(ctx context.Context, tenantID int64, codes []string) (map[string]model.Account, error) {
	out := make(map[string]model.Account, len(codes))
	if len(codes) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(codes)), ",")
	args := make([]any, 0, len(codes)+1)
	args = append(args, tenantID)
	for _, code := range codes {
		args = append(args, code)
	}
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+accountColumns+" FROM fin_account WHERE tenant_id = ? AND code IN ("+placeholders+")", args...)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	for rows.Next() {
		acc, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out[acc.Code] = acc
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return out, nil
}

// CreateAccount 新增科目。 | CreateAccount adds a new account.
func (r *Repo) CreateAccount(ctx context.Context, acc *model.Account) error {
	if acc.ID == 0 {
		acc.ID = mustID()
	}
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO fin_account (id, tenant_id, code, name, parent_id, `level`, direction, is_leaf, status) "+
			"VALUES (?,?,?,?,?,?,?,?,?)",
		acc.ID, acc.TenantID, acc.Code, acc.Name, acc.ParentID, acc.Level, acc.Direction, acc.IsLeaf, acc.Status)
	return mapRepoErr(err, "", "Subject code already exists: "+acc.Code)
}

// UpdateAccount 更新科目基础信息。 | UpdateAccount Update basic account information.
func (r *Repo) UpdateAccount(ctx context.Context, acc *model.Account) error {
	res, err := r.db.ExecContext(ctx,
		"UPDATE fin_account SET name = ?, parent_id = ?, `level` = ?, direction = ?, is_leaf = ?, status = ? "+
			"WHERE tenant_id = ? AND id = ? AND code = ?",
		acc.Name, acc.ParentID, acc.Level, acc.Direction, acc.IsLeaf, acc.Status, acc.TenantID, acc.ID, acc.Code)
	if err != nil {
		return mapRepoErr(err, "", "")
	}
	if affected, err := res.RowsAffected(); err == nil && affected == 0 {
		return errcode.New(errcode.CodeNotFound, "subject does not exist or no change is required")
	}
	return nil
}

// SetAccountLeaf 仅更新叶子标记。 | SetAccountLeaf Only update the leaf flag.
func (r *Repo) SetAccountLeaf(ctx context.Context, tenantID, id int64, leaf bool) error {
	_, err := r.db.ExecContext(ctx,
		"UPDATE fin_account SET is_leaf = ? WHERE tenant_id = ? AND id = ?", leaf, tenantID, id)
	return mapRepoErr(err, "", "")
}

// CountChildren 统计某科目的直接子科目数量。 | CountChildren counts the number of direct sub-accounts of an account.
func (r *Repo) CountChildren(ctx context.Context, tenantID, parentID int64) (int64, error) {
	var n int64
	err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM fin_account WHERE tenant_id = ? AND parent_id = ?", tenantID, parentID).Scan(&n)
	if err != nil {
		return 0, mapRepoErr(err, "", "")
	}
	return n, nil
}

// AccountReferenced 判断科目是否已被凭证分录引用。 | AccountReferenced checks whether the account has been referenced by voucher entries.
func (r *Repo) AccountReferenced(ctx context.Context, tenantID int64, code string) (bool, error) {
	var n int64
	err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM fin_voucher_entry WHERE tenant_id = ? AND account_code = ? LIMIT 1", tenantID, code).Scan(&n)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return n > 0, nil
}

func scanAccount(row interface{ Scan(...any) error }) (model.Account, error) {
	var acc model.Account
	var isLeaf bool
	err := row.Scan(&acc.ID, &acc.TenantID, &acc.Code, &acc.Name, &acc.ParentID,
		&acc.Level, &acc.Direction, &isLeaf, &acc.Status, &acc.CreateTime)
	if err != nil {
		return model.Account{}, err
	}
	acc.IsLeaf = isLeaf
	return acc, nil
}

// ---------------- 期间 | Period ----------------

// ListPeriods 查询某年全部期间；year 为 0 时返回全部。 | ListPeriods Query all periods of a year; return all if year is 0.
func (r *Repo) ListPeriods(ctx context.Context, tenantID int64, year int) ([]model.Period, error) {
	query := "SELECT " + periodColumns + " FROM fin_period WHERE tenant_id = ?"
	args := []any{tenantID}
	if year > 0 {
		query += " AND `year` = ?"
		args = append(args, year)
	}
	query += " ORDER BY `year` DESC, `month` ASC"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Period, 0, 12)
	for rows.Next() {
		p, err := scanPeriod(rows)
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

// GetPeriod 查询指定期间。 | GetPeriod queries a specified period.
func (r *Repo) GetPeriod(ctx context.Context, q dbx.Querier, tenantID int64, year, month int) (*model.Period, error) {
	row := q.QueryRowContext(ctx,
		"SELECT "+periodColumns+" FROM fin_period WHERE tenant_id = ? AND `year` = ? AND `month` = ?",
		tenantID, year, month)
	p, err := scanPeriod(row)
	if err != nil {
		return nil, mapRepoErr(err, fmt.Sprintf("Period %04d-%02d is not initialized", year, month), "")
	}
	return &p, nil
}

// EnsurePeriods 幂等地初始化某年 12 个期间，返回本次新增的期间数。 | EnsurePeriods idempotently initializes 12 periods of a certain year and returns the number of newly added periods.
func (r *Repo) EnsurePeriods(ctx context.Context, tenantID int64, year int) (int64, error) {
	var created int64
	for month := 1; month <= model.MonthsPerYear; month++ {
		res, err := r.db.ExecContext(ctx,
			"INSERT IGNORE INTO fin_period (id, tenant_id, `year`, `month`, status) VALUES (?,?,?,?,?)",
			mustID(), tenantID, year, month, model.PeriodOpen)
		if err != nil {
			return created, mapRepoErr(err, "", "")
		}
		if affected, err := res.RowsAffected(); err == nil {
			created += affected
		}
	}
	return created, nil
}

// ClosePeriod 关账：仅 OPEN 期间可关，返回是否发生变更。 | ClosePeriod Close period: only OPEN periods can be closed, returns if changes occurred.
func (r *Repo) ClosePeriod(ctx context.Context, tenantID int64, year, month int, closeBy int64) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		"UPDATE fin_period SET status = ?, close_time = NOW(3), close_by = ? "+
			"WHERE tenant_id = ? AND `year` = ? AND `month` = ? AND status = ?",
		model.PeriodClosed, closeBy, tenantID, year, month, model.PeriodOpen)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return affected > 0, nil
}

// ReopenPeriod 反关账：仅 CLOSED 期间可反关，返回是否发生变更。 | ReopenPeriod Reverse closing: only CLOSED periods can be reopened; returns whether a change occurred.
func (r *Repo) ReopenPeriod(ctx context.Context, tenantID int64, year, month int) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		"UPDATE fin_period SET status = ?, close_time = NULL, close_by = NULL "+
			"WHERE tenant_id = ? AND `year` = ? AND `month` = ? AND status = ?",
		model.PeriodOpen, tenantID, year, month, model.PeriodClosed)
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, mapRepoErr(err, "", "")
	}
	return affected > 0, nil
}

func scanPeriod(row interface{ Scan(...any) error }) (model.Period, error) {
	var p model.Period
	var closeTime sql.NullTime
	var closeBy sql.NullInt64
	err := row.Scan(&p.ID, &p.TenantID, &p.Year, &p.Month, &p.Status, &closeTime, &closeBy)
	if err != nil {
		return model.Period{}, err
	}
	if closeTime.Valid {
		t := closeTime.Time
		p.CloseTime = &t
	}
	if closeBy.Valid {
		v := closeBy.Int64
		p.CloseBy = &v
	}
	return p, nil
}

// nowPtr 返回当前时间指针，供状态更新使用。 | nowPtr returns the current time pointer for status updates.
func nowPtr() *time.Time {
	now := time.Now()
	return &now
}

// mustID 生成雪花主键。 | mustID generates a Snowflake primary key.
// idgen 仅在时钟回拨等极端情况下失败，这里以 panic 暴露，由上层统一恢复为 50001， | idgen Only fails in extreme cases like clock rollback; here it panics, with upper layer uniformly converting to 50001.
// 避免把「主键生成失败」伪装成业务错误码。 | Avoid disguising 'primary key generation failure' as a business error code.
func mustID() int64 {
	id, err := idgen.NextID()
	if err != nil {
		panic(fmt.Sprintf("finance: 生成主键失败: %v", err))
	}
	return id
}
