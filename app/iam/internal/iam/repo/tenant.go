package repo

import (
	"context"

	"platform/app/iam/internal/iam/model"
	"platform/pkg/dbx"
)

const tenantColumns = "id, code, name, status, create_time, update_time"

// GetTenantByCode 按租户编码查询。 | GetTenantByCode queries by tenant code.
func (r *Repo) GetTenantByCode(ctx context.Context, q dbx.Querier, code string) (*model.Tenant, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+tenantColumns+" FROM iam_tenant WHERE code = ?", code)
	return scanTenant(row)
}

// GetTenantByID 按租户 ID 查询。 | GetTenantByID queries by tenant ID.
func (r *Repo) GetTenantByID(ctx context.Context, q dbx.Querier, id int64) (*model.Tenant, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+tenantColumns+" FROM iam_tenant WHERE id = ?", id)
	return scanTenant(row)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTenant(row rowScanner) (*model.Tenant, error) {
	t := &model.Tenant{}
	if err := row.Scan(&t.ID, &t.Code, &t.Name, &t.Status, &t.CreateTime, &t.UpdateTime); err != nil {
		return nil, wrapErr(err)
	}
	return t, nil
}
