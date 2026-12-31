package repo

import (
	"context"
	"database/sql"
	"time"

	"platform/app/workflow/internal/workflow/model"
	"platform/pkg/dbx"
)

const recordColumns = `id, tenant_id, inst_id, node_key, node_name, task_id, operator_id, action,
	opinion, attachments, create_time`

// CreateRecord 写入审批记录。 | CreateRecord writes an approval record.
func (r *Repo) CreateRecord(ctx context.Context, q dbx.Querier, record *model.ProcessRecord) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	record.ID = id
	if record.CreateTime.IsZero() {
		record.CreateTime = time.Now()
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO wf_process_record (id, tenant_id, inst_id, node_key, node_name, task_id,
			operator_id, action, opinion, attachments, create_time)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		record.ID, record.TenantID, record.InstID, record.NodeKey, record.NodeName,
		argOrZero(record.TaskID), argOrZero(record.OperatorID), record.Action,
		argOrNilStr(record.Opinion), rawArg(record.Attachments), record.CreateTime); err != nil {
		return wrapErr(err)
	}
	return nil
}

// ListRecordsByInst 按时间顺序查询实例的审批记录。 | ListRecordsByInst queries the approval records of instances in chronological order.
func (r *Repo) ListRecordsByInst(ctx context.Context, q dbx.Querier, tenantID, instID int64) ([]model.ProcessRecord, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+recordColumns+" FROM wf_process_record WHERE tenant_id = ? AND inst_id = ? ORDER BY create_time ASC, id ASC",
		tenantID, instID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.ProcessRecord, 0, 8)
	for rows.Next() {
		var record model.ProcessRecord
		var taskID, operatorID sql.NullInt64
		var opinion sql.NullString
		var attachments []byte
		if err := rows.Scan(&record.ID, &record.TenantID, &record.InstID, &record.NodeKey,
			&record.NodeName, &taskID, &operatorID, &record.Action, &opinion, &attachments,
			&record.CreateTime); err != nil {
			return nil, wrapErr(err)
		}
		record.TaskID = nullInt(taskID)
		record.OperatorID = nullInt(operatorID)
		record.Opinion = nullStr(opinion)
		record.Attachments = rawJSON(attachments)
		items = append(items, record)
	}
	return items, wrapErr(rows.Err())
}
