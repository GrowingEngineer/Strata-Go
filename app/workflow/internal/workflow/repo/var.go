package repo

import (
	"context"
	"encoding/json"

	"platform/pkg/dbx"
)

// SaveVars 批量写入流程变量，同一 inst_id + var_key 已存在时覆盖取值。 | SaveVars batch writes process variables, overriding values when the same inst_id + var_key already exists.
func (r *Repo) SaveVars(ctx context.Context, q dbx.Querier, instID int64, vars map[string]json.RawMessage) error {
	if len(vars) == 0 {
		return nil
	}
	for key, value := range vars {
		if key == "" {
			continue
		}
		if _, err := r.pick(q).ExecContext(ctx,
			`INSERT INTO wf_process_var (id, inst_id, var_key, var_value) VALUES (?,?,?,?)
			 ON DUPLICATE KEY UPDATE var_value = VALUES(var_value)`,
			mustNextID(), instID, key, rawArg(value)); err != nil {
			return wrapErr(err)
		}
	}
	return nil
}

// ListVarsByInst 查询实例下全部流程变量。 | ListVarsByInst queries all process variables under an instance.
func (r *Repo) ListVarsByInst(ctx context.Context, q dbx.Querier, instID int64) (map[string]json.RawMessage, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT var_key, var_value FROM wf_process_var WHERE inst_id = ?", instID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	out := make(map[string]json.RawMessage)
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			return nil, wrapErr(err)
		}
		out[key] = rawJSON(value)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr(err)
	}
	return out, nil
}

// mustNextID 生成主键，失败时 panic 由上层事务捕获（雪花 ID 仅在系统时钟严重回拨时失败）。 | mustNextID generates a primary key; on failure, it panics, which is caught by the upper-level transaction (Snowflake ID only fails if the system clock is severely rolled back).
func mustNextID() int64 {
	id, err := nextID()
	if err != nil {
		panic(err)
	}
	return id
}
