package repo

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"strata/app/workflow/internal/workflow/model"
	"strata/pkg/dbx"
)

const defColumns = `id, tenant_id, proc_key, name, version, form_code, owner_system, status, remark, create_time, update_time`

const nodeColumns = `id, tenant_id, def_id, node_key, node_name, node_type, multi_mode, assignee_type,
	assignee_value, timeout_hours, timeout_action, service_topic, allow_reject, sort_no, position_x, position_y, ai_config`

const edgeColumns = `id, def_id, source_key, target_key, condition_expr, priority`

// DefFilter 是流程定义分页查询条件。 | DefFilter is the paging query condition for process definitions.
type DefFilter struct {
	TenantID    int64
	ProcKey     string
	Status      string
	OwnerSystem string
	Offset      int
	Limit       int
}

// NextDefVersion 返回同一 proc_key 的下一个版本号。 | NextDefVersion Return the next version number for the same proc_key.
func (r *Repo) NextDefVersion(ctx context.Context, q dbx.Querier, tenantID int64, procKey string) (int, error) {
	var version int
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COALESCE(MAX(version), 0) + 1 FROM wf_process_def WHERE tenant_id = ? AND proc_key = ?",
		tenantID, procKey).Scan(&version); err != nil {
		return 0, wrapErr(err)
	}
	return version, nil
}

// CreateDef 写入流程定义主表。 | CreateDef writes to the main table of process definitions.
func (r *Repo) CreateDef(ctx context.Context, q dbx.Querier, def *model.ProcessDef) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	def.ID = id
	if def.CreateTime.IsZero() {
		def.CreateTime = time.Now()
	}
	def.UpdateTime = def.CreateTime
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO wf_process_def (id, tenant_id, proc_key, name, version, form_code, owner_system,
			status, remark, create_time, update_time)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		def.ID, def.TenantID, def.ProcKey, def.Name, def.Version, argOrNilStr(def.FormCode),
		def.OwnerSystem, def.Status, argOrNilStr(def.Remark), def.CreateTime, def.UpdateTime); err != nil {
		return wrapErr(err)
	}
	return nil
}

// GetDefByID 按主键查询流程定义。 | GetDefByID Query workflow definition by primary key.
func (r *Repo) GetDefByID(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.ProcessDef, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+defColumns+" FROM wf_process_def WHERE tenant_id = ? AND id = ?", tenantID, id)
	return scanDef(row)
}

// GetPublishedDef 查询某 proc_key 当前已发布的最新版本定义。 | GetPublishedDef queries the currently published latest version definition of a certain proc_key.
func (r *Repo) GetPublishedDef(ctx context.Context, q dbx.Querier, tenantID int64, procKey string) (*model.ProcessDef, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+defColumns+` FROM wf_process_def
		 WHERE tenant_id = ? AND proc_key = ? AND status = ?
		 ORDER BY version DESC LIMIT 1`, tenantID, procKey, model.DefStatusPublished)
	return scanDef(row)
}

// ListDefs 分页查询流程定义。 | ListDefs Paginate and query process definitions.
func (r *Repo) ListDefs(ctx context.Context, q dbx.Querier, filter DefFilter) ([]model.ProcessDef, int64, error) {
	where := []string{"tenant_id = ?"}
	args := []any{filter.TenantID}
	if procKey := strings.TrimSpace(filter.ProcKey); procKey != "" {
		where = append(where, "proc_key = ?")
		args = append(args, procKey)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		where = append(where, "status = ?")
		args = append(args, strings.ToUpper(status))
	}
	if owner := strings.TrimSpace(filter.OwnerSystem); owner != "" {
		where = append(where, "owner_system = ?")
		args = append(args, owner)
	}
	condition := strings.Join(where, " AND ")

	var total int64
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COUNT(*) FROM wf_process_def WHERE "+condition, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}

	pageArgs := append(append([]any{}, args...), filter.Limit, filter.Offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+defColumns+" FROM wf_process_def WHERE "+condition+
			" ORDER BY id DESC LIMIT ? OFFSET ?", pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.ProcessDef, 0, filter.Limit)
	for rows.Next() {
		def, err := scanDef(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *def)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrapErr(err)
	}
	return items, total, nil
}

// UpdateDefStatus 更新流程定义状态，返回受影响行数。 | UpdateDefStatus updates the status of a process definition and returns the number of affected rows.
func (r *Repo) UpdateDefStatus(ctx context.Context, q dbx.Querier, tenantID, id int64, status string) (int64, error) {
	result, err := r.pick(q).ExecContext(ctx,
		"UPDATE wf_process_def SET status = ?, update_time = ? WHERE tenant_id = ? AND id = ?",
		status, time.Now(), tenantID, id)
	if err != nil {
		return 0, wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, wrapErr(err)
	}
	return affected, nil
}

// OfflineOtherPublished 把同 proc_key 下除 keepID 之外的已发布版本置为停用。 | OfflineOtherPublished Disable other published versions under the same proc_key except keepID.
func (r *Repo) OfflineOtherPublished(ctx context.Context, q dbx.Querier, tenantID int64, procKey string, keepID int64) error {
	if _, err := r.pick(q).ExecContext(ctx,
		`UPDATE wf_process_def SET status = ?, update_time = ?
		 WHERE tenant_id = ? AND proc_key = ? AND status = ? AND id <> ?`,
		model.DefStatusOffline, time.Now(), tenantID, procKey, model.DefStatusPublished, keepID); err != nil {
		return wrapErr(err)
	}
	return nil
}

// CreateNode 写入流程节点。 | CreateNode writes the process node.
func (r *Repo) CreateNode(ctx context.Context, q dbx.Querier, node *model.ProcessNode) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	node.ID = id
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO wf_process_node (id, tenant_id, def_id, node_key, node_name, node_type, multi_mode,
			assignee_type, assignee_value, timeout_hours, timeout_action, service_topic, allow_reject, sort_no,
			position_x, position_y, ai_config)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		node.ID, node.TenantID, node.DefID, node.NodeKey, node.NodeName, node.NodeType,
		argOrNilStr(node.MultiMode), argOrNilStr(node.AssigneeType), rawArg(node.AssigneeValue),
		argOrNilInt(node.TimeoutHours), argOrNilStr(node.TimeoutAction), argOrNilStr(node.ServiceTopic),
		node.AllowReject, node.SortNo, node.PositionX, node.PositionY, rawArg(node.AIConfig)); err != nil {
		return wrapErr(err)
	}
	return nil
}

// ListNodesByDefID 按 sort_no 升序查询流程节点，即串行审批的执行顺序。 | ListNodesByDefID Query process nodes in ascending sort_no order under a definition, representing the execution order of serial approvals.
func (r *Repo) ListNodesByDefID(ctx context.Context, q dbx.Querier, defID int64) ([]model.ProcessNode, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+nodeColumns+" FROM wf_process_node WHERE def_id = ? ORDER BY sort_no ASC, id ASC", defID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.ProcessNode, 0, 8)
	for rows.Next() {
		node, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *node)
	}
	return items, wrapErr(rows.Err())
}

// CreateEdge 写入流程连线。 | CreateEdge writes the flow line.
func (r *Repo) CreateEdge(ctx context.Context, q dbx.Querier, edge *model.ProcessEdge) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	edge.ID = id
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO wf_process_edge (id, def_id, source_key, target_key, condition_expr, priority)
		 VALUES (?,?,?,?,?,?)`,
		edge.ID, edge.DefID, edge.SourceKey, edge.TargetKey, argOrNilStr(edge.ConditionExpr),
		edge.Priority); err != nil {
		return wrapErr(err)
	}
	return nil
}

// ListEdgesByDefID 查询流程定义的全部连线。 | ListEdgesByDefID queries all connections of a process definition.
func (r *Repo) ListEdgesByDefID(ctx context.Context, q dbx.Querier, defID int64) ([]model.ProcessEdge, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+edgeColumns+" FROM wf_process_edge WHERE def_id = ? ORDER BY priority ASC, id ASC", defID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.ProcessEdge, 0, 8)
	for rows.Next() {
		var edge model.ProcessEdge
		var expr sql.NullString
		if err := rows.Scan(&edge.ID, &edge.DefID, &edge.SourceKey, &edge.TargetKey, &expr, &edge.Priority); err != nil {
			return nil, wrapErr(err)
		}
		edge.ConditionExpr = nullStr(expr)
		items = append(items, edge)
	}
	return items, wrapErr(rows.Err())
}

// rawArg 把 JSON 列值转为 SQL 参数。 | rawArg converts a JSON column value to an SQL parameter.
func rawArg(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return []byte(raw)
}

func scanDef(row rowScanner) (*model.ProcessDef, error) {
	def := &model.ProcessDef{}
	var formCode, remark sql.NullString
	if err := row.Scan(&def.ID, &def.TenantID, &def.ProcKey, &def.Name, &def.Version, &formCode,
		&def.OwnerSystem, &def.Status, &remark, &def.CreateTime, &def.UpdateTime); err != nil {
		return nil, wrapErr(err)
	}
	def.FormCode = nullStr(formCode)
	def.Remark = nullStr(remark)
	return def, nil
}

func scanNode(row rowScanner) (*model.ProcessNode, error) {
	node := &model.ProcessNode{}
	var multiMode, assigneeType, timeoutAction, serviceTopic sql.NullString
	var assigneeValue, aiConfig []byte
	var timeoutHours sql.NullInt64
	if err := row.Scan(&node.ID, &node.TenantID, &node.DefID, &node.NodeKey, &node.NodeName,
		&node.NodeType, &multiMode, &assigneeType, &assigneeValue, &timeoutHours, &timeoutAction,
		&serviceTopic, &node.AllowReject, &node.SortNo, &node.PositionX, &node.PositionY, &aiConfig); err != nil {
		return nil, wrapErr(err)
	}
	node.MultiMode = nullStr(multiMode)
	node.AssigneeType = nullStr(assigneeType)
	node.AssigneeValue = rawJSON(assigneeValue)
	node.TimeoutHours = nullInt32(timeoutHours)
	node.TimeoutAction = nullStr(timeoutAction)
	node.ServiceTopic = nullStr(serviceTopic)
	node.AIConfig = rawJSON(aiConfig)
	return node, nil
}
