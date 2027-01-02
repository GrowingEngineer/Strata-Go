package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"strata/app/oa/internal/oa/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// documentColumns 是 oa_document 的查询列，顺序与 scanDocument 保持一致。 | documentColumns are query columns for oa_document, with the order consistent with scanDocument.
const documentColumns = "id, tenant_id, org_id, org_path, doc_no, doc_type, title, " +
	"COALESCE(content, ''), urgency, status, COALESCE(process_inst_id, 0), created_by, create_time, update_time"

// leaveColumns 是 oa_leave 的查询列，顺序与 scanLeave 保持一致。 | leaveColumns are the query columns of oa_leave, in the same order as scanLeave.
const leaveColumns = "id, tenant_id, org_id, org_path, bill_no, applicant_id, leave_type, start_time, end_time, " +
	"days, COALESCE(reason, ''), status, COALESCE(process_inst_id, 0), approve_time, created_by, create_time, update_time"

// Repo 是 biz_oa 库的仓储实现。 | Repo is the repository implementation of the biz_oa database.
type Repo struct {
	db dbx.DB
}

// New 创建仓储。 | New create warehouse.
func New(db dbx.DB) *Repo { return &Repo{db: db} }

// DocFilter 是公文列表筛选条件。 | DocFilter is the filter condition for the document list.
type DocFilter struct {
	Title     string
	DocNo     string
	DocType   string
	Status    string
	StartTime *time.Time
	EndTime   *time.Time
	Page      dbx.PageReq
	// Scope 为当前登录人的数据权限过滤条件。 | Scope is the data permission filter condition for the current login.
	Scope authx.OrgFilter
	// UserID 用于 SELF 范围过滤。 | UserID is used for SELF scope filtering.
	UserID int64
}

// LeaveFilter 是请假单列表筛选条件。 | LeaveFilter is the filtering criteria for leave application lists.
type LeaveFilter struct {
	LeaveType string
	BillNo    string
	Status    string
	StartTime *time.Time
	EndTime   *time.Time
	Page      dbx.PageReq
	Scope     authx.OrgFilter
	UserID    int64
}

// StatusStat 是按状态聚合结果。 | StatusStat is the result aggregated by status.
type StatusStat struct {
	Status string  `json:"status"`
	Count  int64   `json:"count"`
	Days   float64 `json:"days"`
}

// MonthStat 是按月聚合结果。 | MonthStat aggregates results by month.
type MonthStat struct {
	Month string  `json:"month"`
	Count int64   `json:"count"`
	Days  float64 `json:"days"`
}

// scopeCondition 依据数据权限产出 SQL 条件片段。 | scopeCondition Produce SQL condition fragment based on data permissions.
// 第二个返回值为 false 表示当前登录人没有任何可见范围（应直接返回空结果）。 | The second return value being false indicates that the current logged-in user has no visible scope (should return an empty result directly).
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
	if f.Scope == authx.ScopeSelf && userID > 0 {
		return fmt.Sprintf(" AND %s = ?", userColumn), []any{userID}, true
	}
	return "", nil, false
}

// CreateDocument 写入公文。 | CreateDocument writes an official document.
func (r *Repo) CreateDocument(ctx context.Context, doc *model.Document) error {
	const query = "INSERT INTO oa_document (id, tenant_id, org_id, org_path, doc_no, doc_type, title, content, " +
		"urgency, status, process_inst_id, created_by, create_time, update_time, deleted) " +
		"VALUES (?,?,?,?,?,?,?,?,?,?,NULL,?,?,?,0)"
	now := time.Now()
	if doc.CreateTime.IsZero() {
		doc.CreateTime = now
	}
	doc.UpdateTime = now
	_, err := r.db.ExecContext(ctx, query, doc.ID, doc.TenantID, doc.OrgID, doc.OrgPath, doc.DocNo,
		doc.DocType, doc.Title, doc.Content, doc.Urgency, doc.Status, doc.CreatedBy, doc.CreateTime, doc.UpdateTime)
	if err != nil {
		if isDuplicate(err) {
			return errcode.Newf(errcode.CodeConflict, "document number already exists: %v", doc.DocNo)
		}
		return errcode.Newf(errcode.CodeInternal, "failed to write document: %v", err.Error())
	}
	return nil
}

// UpdateDocument 更新公文可编辑字段。 | UpdateDocument updates editable fields of official documents.
func (r *Repo) UpdateDocument(ctx context.Context, doc *model.Document) error {
	const query = "UPDATE oa_document SET doc_type = ?, title = ?, content = ?, urgency = ?, update_time = ? " +
		"WHERE id = ? AND tenant_id = ? AND deleted = 0"
	res, err := r.db.ExecContext(ctx, query, doc.DocType, doc.Title, doc.Content, doc.Urgency, time.Now(),
		doc.ID, doc.TenantID)
	if err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to update document: %v", err.Error())
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to update document: %v", err.Error())
	}
	if affected == 0 {
		return errcode.New(errcode.CodeNotFound, "document does not exist or has been deleted")
	}
	doc.UpdateTime = time.Now()
	return nil
}

// GetDocument 按 ID 查询公文。 | GetDocument queries documents by ID.
func (r *Repo) GetDocument(ctx context.Context, tenantID, id int64) (*model.Document, error) {
	query := "SELECT " + documentColumns + " FROM oa_document WHERE id = ? AND tenant_id = ? AND deleted = 0"
	doc, err := scanDocument(r.db.QueryRowContext(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcode.New(errcode.CodeNotFound, "document does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query document: %v", err.Error())
	}
	return doc, nil
}

// ListDocuments 分页查询公文，并应用数据权限过滤。 | ListDocuments queries documents with pagination and applies data permission filtering.
func (r *Repo) ListDocuments(ctx context.Context, f DocFilter) ([]model.Document, int64, error) {
	conds := []string{"deleted = 0"}
	condArgs := make([]any, 0, 8)

	if f.Title != "" {
		conds = append(conds, "title LIKE ?")
		condArgs = append(condArgs, "%"+f.Title+"%")
	}
	if f.DocNo != "" {
		conds = append(conds, "doc_no LIKE ?")
		condArgs = append(condArgs, "%"+f.DocNo+"%")
	}
	if f.DocType != "" {
		conds = append(conds, "doc_type = ?")
		condArgs = append(condArgs, f.DocType)
	}
	if f.Status != "" {
		conds = append(conds, "status = ?")
		condArgs = append(condArgs, f.Status)
	}
	if f.StartTime != nil {
		conds = append(conds, "create_time >= ?")
		condArgs = append(condArgs, *f.StartTime)
	}
	if f.EndTime != nil {
		conds = append(conds, "create_time <= ?")
		condArgs = append(condArgs, *f.EndTime)
	}
	scopeSQL, scopeArgs, visible := scopeCondition(f.Scope, f.UserID, "org_id", "created_by")
	if !visible {
		return []model.Document{}, 0, nil
	}
	where := " WHERE tenant_id = ? AND " + strings.Join(conds, " AND ") + scopeSQL
	args := make([]any, 0, 1+len(condArgs)+len(scopeArgs))
	args = append(args, f.Scope.CompanyID)
	args = append(args, condArgs...)
	args = append(args, scopeArgs...)

	countQuery := "SELECT COUNT(*) FROM oa_document" + where
	var total int64
	if err := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, errcode.Newf(errcode.CodeInternal, "failed to count documents: %v", err.Error())
	}
	if total == 0 {
		return []model.Document{}, 0, nil
	}

	listQuery := "SELECT " + documentColumns + " FROM oa_document" + where + " ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?"
	listArgs := append(append([]any{}, args...), f.Page.Limit(), f.Page.Offset())
	rows, err := r.db.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, errcode.Newf(errcode.CodeInternal, "failed to query document list: %v", err.Error())
	}
	defer func() { _ = rows.Close() }()

	items := make([]model.Document, 0, f.Page.Limit())
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, 0, errcode.Newf(errcode.CodeInternal, "failed to parse document record: %v", err.Error())
		}
		items = append(items, *doc)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, errcode.Newf(errcode.CodeInternal, "failed to iterate document records: %v", err.Error())
	}
	return items, total, nil
}

// UpdateDocumentStatus 在状态白名单内推进公文状态。 | UpdateDocumentStatus advances document status within the status whitelist.
// fromStatuses 为空表示不限制当前状态；instID 非空时同时回写流程实例 ID。 | 'fromStatuses' being empty means no restriction on the current status; when 'instID' is not empty, the workflow instance ID is also written back.
func (r *Repo) UpdateDocumentStatus(
	ctx context.Context,
	tenantID, id int64,
	fromStatuses []string,
	toStatus string,
	instID *int64,
) (bool, error) {
	query := "UPDATE oa_document SET status = ?, update_time = ?"
	args := []any{toStatus, time.Now()}
	if instID != nil {
		query += ", process_inst_id = ?"
		args = append(args, *instID)
	}
	query += " WHERE id = ? AND tenant_id = ? AND deleted = 0"
	args = append(args, id, tenantID)
	if len(fromStatuses) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(fromStatuses)), ",")
		query += " AND status IN (" + placeholders + ")"
		for _, s := range fromStatuses {
			args = append(args, s)
		}
	}
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, errcode.Newf(errcode.CodeInternal, "failed to update document status: %v", err.Error())
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, errcode.Newf(errcode.CodeInternal, "failed to update document status: %v", err.Error())
	}
	return affected > 0, nil
}

// CreateLeave 写入请假单。 | CreateLeave writes the leave request.
func (r *Repo) CreateLeave(ctx context.Context, leave *model.Leave) error {
	const query = "INSERT INTO oa_leave (id, tenant_id, org_id, org_path, bill_no, applicant_id, leave_type, " +
		"start_time, end_time, days, reason, status, process_inst_id, approve_time, created_by, create_time, update_time, deleted) " +
		"VALUES (?,?,?,?,?,?,?,?,?,?,?,?,NULL,NULL,?,?,?,0)"
	now := time.Now()
	if leave.CreateTime.IsZero() {
		leave.CreateTime = now
	}
	leave.UpdateTime = now
	_, err := r.db.ExecContext(ctx, query, leave.ID, leave.TenantID, leave.OrgID, leave.OrgPath, leave.BillNo,
		leave.ApplicantID, leave.LeaveType, leave.StartTime, leave.EndTime, leave.Days, leave.Reason,
		leave.Status, leave.CreatedBy, leave.CreateTime, leave.UpdateTime)
	if err != nil {
		if isDuplicate(err) {
			return errcode.Newf(errcode.CodeConflict, "leave request number already exists: %v", leave.BillNo)
		}
		return errcode.Newf(errcode.CodeInternal, "failed to write leave request: %v", err.Error())
	}
	return nil
}

// UpdateLeave 更新请假单可编辑字段。 | UpdateLeave updates editable fields of a leave request.
func (r *Repo) UpdateLeave(ctx context.Context, leave *model.Leave) error {
	const query = "UPDATE oa_leave SET leave_type = ?, start_time = ?, end_time = ?, days = ?, reason = ?, " +
		"update_time = ? WHERE id = ? AND tenant_id = ? AND deleted = 0"
	res, err := r.db.ExecContext(ctx, query, leave.LeaveType, leave.StartTime, leave.EndTime, leave.Days,
		leave.Reason, time.Now(), leave.ID, leave.TenantID)
	if err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to update leave request: %v", err.Error())
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to update leave request: %v", err.Error())
	}
	if affected == 0 {
		return errcode.New(errcode.CodeNotFound, "leave request does not exist or has been deleted")
	}
	return nil
}

// GetLeave 按 ID 查询请假单。 | GetLeave queries a leave application by ID.
func (r *Repo) GetLeave(ctx context.Context, tenantID, id int64) (*model.Leave, error) {
	query := "SELECT " + leaveColumns + " FROM oa_leave WHERE id = ? AND tenant_id = ? AND deleted = 0"
	leave, err := scanLeave(r.db.QueryRowContext(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcode.New(errcode.CodeNotFound, "leave request does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query leave request: %v", err.Error())
	}
	return leave, nil
}

// ListLeaves 分页查询请假单，并应用数据权限过滤。 | ListLeaves queries leave requests with pagination and applies data permission filtering.
func (r *Repo) ListLeaves(ctx context.Context, f LeaveFilter) ([]model.Leave, int64, error) {
	conds := []string{"deleted = 0"}
	condArgs := make([]any, 0, 8)
	if f.LeaveType != "" {
		conds = append(conds, "leave_type = ?")
		condArgs = append(condArgs, f.LeaveType)
	}
	if f.BillNo != "" {
		conds = append(conds, "bill_no LIKE ?")
		condArgs = append(condArgs, "%"+f.BillNo+"%")
	}
	if f.Status != "" {
		conds = append(conds, "status = ?")
		condArgs = append(condArgs, f.Status)
	}
	if f.StartTime != nil {
		conds = append(conds, "start_time >= ?")
		condArgs = append(condArgs, *f.StartTime)
	}
	if f.EndTime != nil {
		conds = append(conds, "end_time <= ?")
		condArgs = append(condArgs, *f.EndTime)
	}
	scopeSQL, scopeArgs, visible := scopeCondition(f.Scope, f.UserID, "org_id", "created_by")
	if !visible {
		return []model.Leave{}, 0, nil
	}
	where := " WHERE tenant_id = ? AND " + strings.Join(conds, " AND ") + scopeSQL
	args := make([]any, 0, 1+len(condArgs)+len(scopeArgs))
	args = append(args, f.Scope.CompanyID)
	args = append(args, condArgs...)
	args = append(args, scopeArgs...)

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM oa_leave"+where, args...).Scan(&total); err != nil {
		return nil, 0, errcode.Newf(errcode.CodeInternal, "failed to count leave requests: %v", err.Error())
	}
	if total == 0 {
		return []model.Leave{}, 0, nil
	}
	listQuery := "SELECT " + leaveColumns + " FROM oa_leave" + where + " ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?"
	listArgs := append(append([]any{}, args...), f.Page.Limit(), f.Page.Offset())
	rows, err := r.db.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, errcode.Newf(errcode.CodeInternal, "failed to query leave request list: %v", err.Error())
	}
	defer func() { _ = rows.Close() }()

	items := make([]model.Leave, 0, f.Page.Limit())
	for rows.Next() {
		leave, err := scanLeave(rows)
		if err != nil {
			return nil, 0, errcode.Newf(errcode.CodeInternal, "failed to parse leave request record: %v", err.Error())
		}
		items = append(items, *leave)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, errcode.Newf(errcode.CodeInternal, "failed to iterate leave request records: %v", err.Error())
	}
	return items, total, nil
}

// UpdateLeaveStatus 在状态白名单内推进请假单状态，终态时回写 approve_time。 | UpdateLeaveStatus advances the leave request status within the whitelist and writes back approve_time at final status.
func (r *Repo) UpdateLeaveStatus(
	ctx context.Context,
	tenantID, id int64,
	fromStatuses []string,
	toStatus string,
	instID *int64,
	approveTime *time.Time,
) (bool, error) {
	query := "UPDATE oa_leave SET status = ?, update_time = ?"
	args := []any{toStatus, time.Now()}
	if instID != nil {
		query += ", process_inst_id = ?"
		args = append(args, *instID)
	}
	if approveTime != nil {
		query += ", approve_time = ?"
		args = append(args, *approveTime)
	}
	query += " WHERE id = ? AND tenant_id = ? AND deleted = 0"
	args = append(args, id, tenantID)
	if len(fromStatuses) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(fromStatuses)), ",")
		query += " AND status IN (" + placeholders + ")"
		for _, s := range fromStatuses {
			args = append(args, s)
		}
	}
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, errcode.Newf(errcode.CodeInternal, "failed to update leave request status: %v", err.Error())
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, errcode.Newf(errcode.CodeInternal, "failed to update leave request status: %v", err.Error())
	}
	return affected > 0, nil
}

// ListRunningDocuments 查询审批中且已发起流程的公文，供兜底轮询使用（跨租户）。 | ListRunningDocuments queries documents under approval and with initiated workflow, used for fallback polling (cross-tenant).
func (r *Repo) ListRunningDocuments(ctx context.Context, limit int) ([]model.Document, error) {
	query := "SELECT " + documentColumns + " FROM oa_document WHERE status = ? AND process_inst_id IS NOT NULL " +
		"AND deleted = 0 ORDER BY update_time ASC LIMIT ?"
	rows, err := r.db.QueryContext(ctx, query, model.StatusRunning, limit)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query documents under approval: %v", err.Error())
	}
	defer func() { _ = rows.Close() }()
	items := make([]model.Document, 0, limit)
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "failed to parse document record: %v", err.Error())
		}
		items = append(items, *doc)
	}
	return items, rows.Err()
}

// ListRunningLeaves 查询审批中且已发起流程的请假单，供兜底轮询使用（跨租户）。 | ListRunningLeaves queries leave applications that are under approval and have their process initiated, for fallback polling use (cross-tenant).
func (r *Repo) ListRunningLeaves(ctx context.Context, limit int) ([]model.Leave, error) {
	query := "SELECT " + leaveColumns + " FROM oa_leave WHERE status = ? AND process_inst_id IS NOT NULL " +
		"AND deleted = 0 ORDER BY update_time ASC LIMIT ?"
	rows, err := r.db.QueryContext(ctx, query, model.StatusRunning, limit)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query leave requests under approval: %v", err.Error())
	}
	defer func() { _ = rows.Close() }()
	items := make([]model.Leave, 0, limit)
	for rows.Next() {
		leave, err := scanLeave(rows)
		if err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "failed to parse leave request record: %v", err.Error())
		}
		items = append(items, *leave)
	}
	return items, rows.Err()
}

// LeaveStats 返回按状态与按月聚合的请假天数统计。 | LeaveStats returns statistics of leave days aggregated by status and by month.
func (r *Repo) LeaveStats(
	ctx context.Context,
	f LeaveFilter,
) ([]StatusStat, []MonthStat, error) {
	conds := []string{"deleted = 0"}
	condArgs := make([]any, 0, 6)
	if f.LeaveType != "" {
		conds = append(conds, "leave_type = ?")
		condArgs = append(condArgs, f.LeaveType)
	}
	if f.StartTime != nil {
		conds = append(conds, "start_time >= ?")
		condArgs = append(condArgs, *f.StartTime)
	}
	if f.EndTime != nil {
		conds = append(conds, "end_time <= ?")
		condArgs = append(condArgs, *f.EndTime)
	}
	scopeSQL, scopeArgs, visible := scopeCondition(f.Scope, f.UserID, "org_id", "created_by")
	if !visible {
		return []StatusStat{}, []MonthStat{}, nil
	}
	where := " WHERE tenant_id = ? AND " + strings.Join(conds, " AND ") + scopeSQL
	args := make([]any, 0, 1+len(condArgs)+len(scopeArgs))
	args = append(args, f.Scope.CompanyID)
	args = append(args, condArgs...)
	args = append(args, scopeArgs...)

	byStatus := make([]StatusStat, 0, 6)
	rows, err := r.db.QueryContext(ctx,
		"SELECT status, COUNT(*), COALESCE(SUM(days),0) FROM oa_leave"+where+" GROUP BY status ORDER BY status", args...)
	if err != nil {
		return nil, nil, errcode.Newf(errcode.CodeInternal, "failed to count leave requests by status: %v", err.Error())
	}
	for rows.Next() {
		var item StatusStat
		if err := rows.Scan(&item.Status, &item.Count, &item.Days); err != nil {
			_ = rows.Close()
			return nil, nil, errcode.Newf(errcode.CodeInternal, "failed to parse status statistics: %v", err.Error())
		}
		byStatus = append(byStatus, item)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, errcode.Newf(errcode.CodeInternal, "failed to iterate status statistics: %v", err.Error())
	}

	byMonth := make([]MonthStat, 0, 12)
	monthRows, err := r.db.QueryContext(ctx,
		"SELECT DATE_FORMAT(start_time, '%Y-%m') AS m, COUNT(*), COALESCE(SUM(days),0) FROM oa_leave"+where+
			" GROUP BY m ORDER BY m", args...)
	if err != nil {
		return nil, nil, errcode.Newf(errcode.CodeInternal, "failed to count leave requests by month: %v", err.Error())
	}
	defer func() { _ = monthRows.Close() }()
	for monthRows.Next() {
		var item MonthStat
		if err := monthRows.Scan(&item.Month, &item.Count, &item.Days); err != nil {
			return nil, nil, errcode.Newf(errcode.CodeInternal, "failed to parse monthly statistics: %v", err.Error())
		}
		byMonth = append(byMonth, item)
	}
	if err := monthRows.Err(); err != nil {
		return nil, nil, errcode.Newf(errcode.CodeInternal, "failed to iterate monthly statistics: %v", err.Error())
	}
	return byStatus, byMonth, nil
}

// scanner 抽象 *sql.Row 与 *sql.Rows。 | scanner abstract *sql. Row and *sql. Rows。
type scanner interface {
	Scan(dest ...any) error
}

// scanDocument 把一行扫描为公文实体。 | scanDocument scans a row into a document entity.
func scanDocument(s scanner) (*model.Document, error) {
	doc := &model.Document{}
	err := s.Scan(&doc.ID, &doc.TenantID, &doc.OrgID, &doc.OrgPath, &doc.DocNo, &doc.DocType, &doc.Title,
		&doc.Content, &doc.Urgency, &doc.Status, &doc.ProcessInstID, &doc.CreatedBy, &doc.CreateTime, &doc.UpdateTime)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// scanLeave 把一行扫描为请假单实体。 | scanLeave parses a row into a leave application entity.
func scanLeave(s scanner) (*model.Leave, error) {
	leave := &model.Leave{}
	var approveTime sql.NullTime
	err := s.Scan(&leave.ID, &leave.TenantID, &leave.OrgID, &leave.OrgPath, &leave.BillNo, &leave.ApplicantID,
		&leave.LeaveType, &leave.StartTime, &leave.EndTime, &leave.Days, &leave.Reason, &leave.Status,
		&leave.ProcessInstID, &approveTime, &leave.CreatedBy, &leave.CreateTime, &leave.UpdateTime)
	if err != nil {
		return nil, err
	}
	if approveTime.Valid {
		t := approveTime.Time
		leave.ApproveTime = &t
	}
	return leave, nil
}

// isDuplicate 判断是否为唯一键冲突。 | isDuplicate checks whether it is a unique key conflict.
func isDuplicate(err error) bool {
	return err != nil && strings.Contains(err.Error(), "Duplicate entry")
}

// QueryOrgPath 只读查询 IAM 组织树中的组织路径（用于回填 org_path）。 | QueryOrgPath read-only queries the organizational path in the IAM organization tree (used to backfill org_path).
func (r *Repo) QueryOrgPath(ctx context.Context, orgID int64) (string, error) {
	const query = "SELECT path FROM strata_iam.iam_org WHERE id = ? LIMIT 1"
	var path string
	if err := r.db.QueryRowContext(ctx, query, orgID).Scan(&path); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errcode.New(errcode.CodeNotFound, "organization does not exist")
		}
		return "", errcode.Newf(errcode.CodeInternal, "failed to query organization path: %v", err.Error())
	}
	return path, nil
}

// GetDocumentByNo 按公文编号查询（审批结果回写使用，编号在租户内唯一）。 | GetDocumentByNo Query by document number (approval result writeback used, with the number unique within the tenant).
func (r *Repo) GetDocumentByNo(ctx context.Context, tenantID int64, docNo string) (*model.Document, error) {
	query := "SELECT " + documentColumns + " FROM oa_document WHERE doc_no = ? AND tenant_id = ? AND deleted = 0 LIMIT 1"
	doc, err := scanDocument(r.db.QueryRowContext(ctx, query, docNo, tenantID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcode.Newf(errcode.CodeNotFound, "document does not exist: %v", docNo)
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query document by number: %v", err.Error())
	}
	return doc, nil
}

// GetLeaveByBillNo 按请假单号查询（审批结果回写使用，单号在租户内唯一）。 | GetLeaveByBillNo queries by leave request number (used for writing back approval result, the number is unique within the tenant).
func (r *Repo) GetLeaveByBillNo(ctx context.Context, tenantID int64, billNo string) (*model.Leave, error) {
	query := "SELECT " + leaveColumns + " FROM oa_leave WHERE bill_no = ? AND tenant_id = ? AND deleted = 0 LIMIT 1"
	leave, err := scanLeave(r.db.QueryRowContext(ctx, query, billNo, tenantID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcode.Newf(errcode.CodeNotFound, "leave request does not exist: %v", billNo)
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query leave request by number: %v", err.Error())
	}
	return leave, nil
}
