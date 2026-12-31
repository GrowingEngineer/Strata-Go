package repo

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"platform/app/workflow/internal/workflow/model"
	"platform/pkg/dbx"
)

const formColumns = `id, tenant_id, code, name, schema_json, version, status, create_time`

// NextFormVersion 返回某租户下表单编码的下一版本号。 | NextFormVersion returns the next version number of the form code under a tenant.
func (r *Repo) NextFormVersion(ctx context.Context, q dbx.Querier, tenantID int64, code string) (int, error) {
	var current sql.NullInt64
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT MAX(version) FROM wf_form_def WHERE tenant_id = ? AND code = ?",
		tenantID, code).Scan(&current); err != nil {
		return 0, wrapErr(err)
	}
	if !current.Valid {
		return 1, nil
	}
	return int(current.Int64) + 1, nil
}

// CreateFormDef 写入表单定义。 | CreateFormDef writes the form definition.
func (r *Repo) CreateFormDef(ctx context.Context, q dbx.Querier, form *model.FormDef) error {
	if form.ID == 0 {
		id, err := nextID()
		if err != nil {
			return err
		}
		form.ID = id
	}
	if form.Version == 0 {
		version, err := r.NextFormVersion(ctx, q, form.TenantID, form.Code)
		if err != nil {
			return err
		}
		form.Version = version
	}
	if form.Status == "" {
		form.Status = model.FormStatusPublished
	}
	if form.CreateTime.IsZero() {
		form.CreateTime = time.Now()
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO wf_form_def (id, tenant_id, code, name, schema_json, version, status, create_time)
		 VALUES (?,?,?,?,?,?,?,?)`,
		form.ID, form.TenantID, form.Code, form.Name, rawArg(form.SchemaJSON),
		form.Version, form.Status, form.CreateTime); err != nil {
		return wrapErr(err)
	}
	return nil
}

// GetLatestFormDef 查询指定租户下表单编码的最新版本。 | GetLatestFormDef queries the latest version of a form code under a specified tenant.
func (r *Repo) GetLatestFormDef(ctx context.Context, q dbx.Querier, tenantID int64, code string) (*model.FormDef, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, ErrNotFound
	}
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+formColumns+" FROM wf_form_def WHERE tenant_id = ? AND code = ? ORDER BY version DESC LIMIT 1",
		tenantID, code)
	form := &model.FormDef{}
	var schema []byte
	if err := row.Scan(&form.ID, &form.TenantID, &form.Code, &form.Name, &schema,
		&form.Version, &form.Status, &form.CreateTime); err != nil {
		return nil, wrapErr(err)
	}
	form.SchemaJSON = rawJSON(schema)
	return form, nil
}

// ListFormDefs 分页查询表单定义，code 为空表示不过滤。 | ListFormDefs paginates the query for form definitions; if code is empty, no filtering is applied.
func (r *Repo) ListFormDefs(ctx context.Context, q dbx.Querier, tenantID int64, code string, offset, limit int) ([]model.FormDef, error) {
	args := []any{tenantID}
	condition := "tenant_id = ?"
	if code = strings.TrimSpace(code); code != "" {
		condition += " AND code = ?"
		args = append(args, code)
	}
	args = append(args, limit, offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+formColumns+" FROM wf_form_def WHERE "+condition+
			" ORDER BY code ASC, version DESC LIMIT ? OFFSET ?", args...)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.FormDef, 0, limit)
	for rows.Next() {
		form := model.FormDef{}
		var schema []byte
		if err := rows.Scan(&form.ID, &form.TenantID, &form.Code, &form.Name, &schema,
			&form.Version, &form.Status, &form.CreateTime); err != nil {
			return nil, wrapErr(err)
		}
		form.SchemaJSON = rawJSON(schema)
		items = append(items, form)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr(err)
	}
	return items, nil
}
