package repo

import (
	"context"
	"database/sql"

	"strata/app/operation/internal/operation/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
)

// ContractFilter 是合同列表筛选条件。 | ContractFilter Contract list filter conditions.
type ContractFilter struct {
	Status       string
	ContractType string
	Keyword      string
	OwnerID      int64
	Scope        authx.OrgFilter
	UserID       int64
	Page         dbx.PageReq
}

// CreateContract 插入合同，回填主键。 | CreateContract Insert a contract and fill back the primary key.
func (r *Repo) CreateContract(ctx context.Context, q dbx.Querier, c *model.Contract) error {
	id := mustID()
	const query = "INSERT INTO op_contract (id, tenant_id, org_id, org_path, contract_no, name, contract_type, " +
		"party_name, amount, sign_date, owner_id, status, process_inst_id, received_amount, finance_sync_flag, " +
		"create_time, update_time) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,NOW(3),NOW(3))"
	if _, err := q.ExecContext(ctx, query, id, c.TenantID, c.OrgID, c.OrgPath, c.ContractNo, c.Name,
		c.ContractType, c.PartyName, c.Amount, c.SignDate, nullableInt64(c.OwnerID), c.Status,
		nullableInt64(c.ProcessInstID), c.ReceivedAmount, c.FinanceSyncFlag); err != nil {
		return mapRepoErr(err, "", "contract number already exists")
	}
	c.ID = id
	return nil
}

// scanContract 按 contractColumns 顺序读取一行合同。 | scanContract Read a row of contract according to contractColumns order.
func scanContract(row interface{ Scan(dest ...any) error }) (*model.Contract, error) {
	var (
		c         model.Contract
		ownerID   sql.NullInt64
		instID    sql.NullInt64
		updatedAt sql.NullTime
	)
	if err := row.Scan(&c.ID, &c.TenantID, &c.OrgID, &c.OrgPath, &c.ContractNo, &c.Name, &c.ContractType,
		&c.PartyName, &c.Amount, &c.SignDate, &ownerID, &c.Status, &instID, &c.ReceivedAmount,
		&c.FinanceSyncFlag, &c.CreateTime, &updatedAt); err != nil {
		return nil, err
	}
	if ownerID.Valid {
		v := ownerID.Int64
		c.OwnerID = &v
	}
	if instID.Valid {
		v := instID.Int64
		c.ProcessInstID = &v
	}
	if updatedAt.Valid {
		c.UpdateTime = updatedAt.Time
	} else {
		c.UpdateTime = c.CreateTime
	}
	return &c, nil
}

// GetContract 读取单个合同（排除已删除）。 | GetContract reads a single contract (excluding deleted ones).
func (r *Repo) GetContract(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Contract, error) {
	const query = "SELECT " + contractColumns + " FROM op_contract WHERE tenant_id = ? AND id = ? AND deleted = 0"
	c, err := scanContract(q.QueryRowContext(ctx, query, tenantID, id))
	if err != nil {
		return nil, mapRepoErr(err, "contract does not exist", "")
	}
	return c, nil
}

// LockContract 以行锁读取合同，供提交审批、登记收款等并发敏感操作使用。 | LockContract Read contract with row lock for concurrency-sensitive operations such as submitting approvals or registering payments.
func (r *Repo) LockContract(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Contract, error) {
	const query = "SELECT " + contractColumns + " FROM op_contract WHERE tenant_id = ? AND id = ? AND deleted = 0 FOR UPDATE"
	c, err := scanContract(q.QueryRowContext(ctx, query, tenantID, id))
	if err != nil {
		return nil, mapRepoErr(err, "contract does not exist", "")
	}
	return c, nil
}

// GetContractByNo 按合同编号读取合同。 | GetContractByNo Read a contract by contract number.
func (r *Repo) GetContractByNo(ctx context.Context, q dbx.Querier, tenantID int64, contractNo string) (*model.Contract, error) {
	const query = "SELECT " + contractColumns + " FROM op_contract WHERE tenant_id = ? AND contract_no = ? AND deleted = 0"
	c, err := scanContract(q.QueryRowContext(ctx, query, tenantID, contractNo))
	if err != nil {
		return nil, mapRepoErr(err, "contract does not exist", "")
	}
	return c, nil
}

// UpdateContract 更新合同可编辑字段（编号生成后不可改）。 | UpdateContract Update editable fields of a contract (cannot change after number is generated).
func (r *Repo) UpdateContract(ctx context.Context, q dbx.Querier, c *model.Contract) error {
	const query = "UPDATE op_contract SET org_id = ?, org_path = ?, name = ?, contract_type = ?, party_name = ?, " +
		"amount = ?, sign_date = ?, owner_id = ?, update_time = NOW(3) " +
		"WHERE tenant_id = ? AND id = ? AND deleted = 0"
	_, err := q.ExecContext(ctx, query, c.OrgID, c.OrgPath, c.Name, c.ContractType, c.PartyName,
		c.Amount, c.SignDate, nullableInt64(c.OwnerID), c.TenantID, c.ID)
	return mapRepoErr(err, "", "")
}

// UpdateContractStatus 更新合同状态（不动流程实例号）。 | UpdateContractStatus Update contract status (without changing the process instance number).
func (r *Repo) UpdateContractStatus(ctx context.Context, q dbx.Querier, tenantID, id int64, status string) error {
	const query = "UPDATE op_contract SET status = ?, update_time = NOW(3) WHERE tenant_id = ? AND id = ? AND deleted = 0"
	_, err := q.ExecContext(ctx, query, status, tenantID, id)
	return mapRepoErr(err, "", "")
}

// UpdateContractSubmission 提交审批后回写状态与流程实例号。 | UpdateContractSubmission Write back status and process instance number after submitting for approval.
func (r *Repo) UpdateContractSubmission(ctx context.Context, q dbx.Querier, tenantID, id int64, status string, instID int64) error {
	const query = "UPDATE op_contract SET status = ?, process_inst_id = ?, update_time = NOW(3) " +
		"WHERE tenant_id = ? AND id = ? AND deleted = 0"
	_, err := q.ExecContext(ctx, query, status, instID, tenantID, id)
	return mapRepoErr(err, "", "")
}

// AddContractReceived 累加已收金额，并按需更新状态。 | AddContractReceived Accumulate the received amount and update status if needed.
func (r *Repo) AddContractReceived(
	ctx context.Context,
	q dbx.Querier,
	tenantID, id int64,
	delta decimals.Amount,
	status string,
) error {
	const query = "UPDATE op_contract SET received_amount = received_amount + ?, status = ?, update_time = NOW(3) " +
		"WHERE tenant_id = ? AND id = ? AND deleted = 0"
	_, err := q.ExecContext(ctx, query, delta, status, tenantID, id)
	return mapRepoErr(err, "", "")
}

// ListContracts 分页查询合同列表，按数据权限过滤。 | ListContracts Paginate and query contract list, filtered by data permissions.
func (r *Repo) ListContracts(ctx context.Context, tenantID int64, f ContractFilter) ([]model.Contract, int64, error) {
	cond, args, visible := scopeCondition(f.Scope, f.UserID, "org_id", "owner_id")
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
	if f.ContractType != "" {
		where += " AND contract_type = ?"
		params = append(params, f.ContractType)
	}
	if pattern := likePattern(f.Keyword); pattern != "" {
		where += " AND (name LIKE ? OR contract_no LIKE ? OR party_name LIKE ?)"
		params = append(params, pattern, pattern, pattern)
	}
	if f.OwnerID > 0 {
		where += " AND owner_id = ?"
		params = append(params, f.OwnerID)
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM op_contract"+where, params...).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	page := f.Page.Normalize()
	listQuery := "SELECT " + contractColumns + " FROM op_contract" + where + " ORDER BY id DESC LIMIT ? OFFSET ?"
	rows, err := r.db.QueryContext(ctx, listQuery, append(params, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Contract, 0, page.Limit())
	for rows.Next() {
		c, serr := scanContract(rows)
		if serr != nil {
			return nil, 0, mapRepoErr(serr, "", "")
		}
		list = append(list, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	return list, total, nil
}

// ListRunningContracts 返回审批中且已发起流程的合同，供兜底轮询对齐状态。 | ListRunningContracts returns contracts that are under approval and have their processes initiated, for fallback polling to align status.
func (r *Repo) ListRunningContracts(ctx context.Context, limit int) ([]model.Contract, error) {
	if limit <= 0 {
		limit = 100
	}
	const query = "SELECT " + contractColumns + " FROM op_contract " +
		"WHERE status = ? AND deleted = 0 AND process_inst_id IS NOT NULL " +
		"ORDER BY update_time ASC LIMIT ?"
	rows, err := r.db.QueryContext(ctx, query, model.ContractStatusRunning, limit)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.Contract, 0, limit)
	for rows.Next() {
		c, serr := scanContract(rows)
		if serr != nil {
			return nil, serr
		}
		list = append(list, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return list, nil
}
