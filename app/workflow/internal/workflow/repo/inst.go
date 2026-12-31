package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"platform/app/workflow/internal/workflow/model"
	"platform/pkg/dbx"
)

const instColumns = `id, tenant_id, org_id, org_path, proc_key, def_id, def_version, biz_type, business_key,
	biz_title, initiator_id, initiator_org_path, status, current_node_key, form_data, origin_inst_id,
	start_time, end_time, update_time`

// InstFilter 是流程实例分页查询条件。OrgIDs 非空时按发起组织过滤，SelfUserID 非零时仅看本人发起。 | InstFilter is a paginated query condition for process instances. If OrgIDs are not empty, filter by initiating organization; if SelfUserID is not zero, only the initiator is considered.
type InstFilter struct {
	TenantID   int64
	Status     string
	ProcKey    string
	OrgIDs     []int64
	SelfUserID int64
	Offset     int
	Limit      int
}

// CreateInst 写入流程实例。 | CreateInst writes the process instance.
func (r *Repo) CreateInst(ctx context.Context, q dbx.Querier, inst *model.ProcessInst) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	inst.ID = id
	if inst.StartTime.IsZero() {
		inst.StartTime = time.Now()
	}
	inst.UpdateTime = inst.StartTime
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO wf_process_inst (id, tenant_id, org_id, org_path, proc_key, def_id, def_version,
			biz_type, business_key, biz_title, initiator_id, initiator_org_path, status,
			current_node_key, form_data, origin_inst_id, start_time, end_time, update_time)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		inst.ID, inst.TenantID, inst.OrgID, inst.OrgPath, inst.ProcKey, inst.DefID, inst.DefVersion,
		inst.BizType, inst.BusinessKey, argOrNilStr(inst.BizTitle), inst.InitiatorID,
		argOrNilStr(inst.InitiatorOrgPath), inst.Status, argOrNilStr(inst.CurrentNodeKey),
		rawArg(inst.FormData), argOrZero(inst.OriginInstID), inst.StartTime,
		argOrNilTime(inst.EndTime), inst.UpdateTime); err != nil {
		return wrapErr(err)
	}
	return nil
}

// GetInstByID 按主键查询流程实例。 | GetInstByID queries a process instance by primary key.
func (r *Repo) GetInstByID(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.ProcessInst, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+instColumns+" FROM wf_process_inst WHERE tenant_id = ? AND id = ?", tenantID, id)
	return scanInst(row)
}

// ListInsts 分页查询流程实例，按数据权限过滤发起组织或发起人。 | ListInsts paginates the query for process instances, filtered by data permissions for initiating organization or initiator.
func (r *Repo) ListInsts(ctx context.Context, q dbx.Querier, filter InstFilter) ([]model.ProcessInst, int64, error) {
	where := []string{"tenant_id = ?"}
	args := []any{filter.TenantID}
	if status := strings.TrimSpace(filter.Status); status != "" {
		where = append(where, "status = ?")
		args = append(args, strings.ToUpper(status))
	}
	if procKey := strings.TrimSpace(filter.ProcKey); procKey != "" {
		where = append(where, "proc_key = ?")
		args = append(args, procKey)
	}
	if len(filter.OrgIDs) > 0 {
		where = append(where, "org_id IN ("+placeholders(len(filter.OrgIDs))+")")
		args = appendIDs(args, filter.OrgIDs)
	} else if filter.SelfUserID > 0 {
		where = append(where, "initiator_id = ?")
		args = append(args, filter.SelfUserID)
	}
	condition := strings.Join(where, " AND ")

	var total int64
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COUNT(*) FROM wf_process_inst WHERE "+condition, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}

	pageArgs := append(append([]any{}, args...), filter.Limit, filter.Offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+instColumns+" FROM wf_process_inst WHERE "+condition+
			" ORDER BY start_time DESC, id DESC LIMIT ? OFFSET ?", pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.ProcessInst, 0, filter.Limit)
	for rows.Next() {
		inst, err := scanInst(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *inst)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrapErr(err)
	}
	return items, total, nil
}

// UpdateInstProgress 更新实例状态、当前节点与结束时间。 | UpdateInstProgress: Updates instance status, current node, and end time.
func (r *Repo) UpdateInstProgress(ctx context.Context, q dbx.Querier, inst *model.ProcessInst) error {
	inst.UpdateTime = time.Now()
	result, err := r.pick(q).ExecContext(ctx,
		`UPDATE wf_process_inst SET status = ?, current_node_key = ?, end_time = ?, update_time = ?
		 WHERE tenant_id = ? AND id = ?`,
		inst.Status, argOrNilStr(inst.CurrentNodeKey), argOrNilTime(inst.EndTime), inst.UpdateTime,
		inst.TenantID, inst.ID)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		return fmt.Errorf("%w: 流程实例更新失败", ErrNotFound)
	}
	return nil
}

func scanInst(row rowScanner) (*model.ProcessInst, error) {
	inst := &model.ProcessInst{}
	var bizTitle, initiatorOrgPath, currentNodeKey sql.NullString
	var formData []byte
	var originInstID sql.NullInt64
	var endTime sql.NullTime
	if err := row.Scan(&inst.ID, &inst.TenantID, &inst.OrgID, &inst.OrgPath, &inst.ProcKey,
		&inst.DefID, &inst.DefVersion, &inst.BizType, &inst.BusinessKey, &bizTitle, &inst.InitiatorID,
		&initiatorOrgPath, &inst.Status, &currentNodeKey, &formData, &originInstID,
		&inst.StartTime, &endTime, &inst.UpdateTime); err != nil {
		return nil, wrapErr(err)
	}
	inst.OriginInstID = nullInt(originInstID)
	inst.BizTitle = nullStr(bizTitle)
	inst.InitiatorOrgPath = nullStr(initiatorOrgPath)
	inst.CurrentNodeKey = nullStr(currentNodeKey)
	inst.FormData = rawJSON(formData)
	inst.EndTime = nullTime(endTime)
	return inst, nil
}
