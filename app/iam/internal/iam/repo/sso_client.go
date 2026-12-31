package repo

import (
	"context"
	"database/sql"

	"platform/app/iam/internal/iam/model"
	"platform/pkg/dbx"
)

const ssoClientColumns = "id, tenant_id, client_id, client_secret, name, redirect_uri, scope, status"

// GetSSOClientByClientID 按 client_id 查询单点登录客户端。 | GetSSOClientByClientID queries the single sign-on client by client_id.
func (r *Repo) GetSSOClientByClientID(ctx context.Context, q dbx.Querier, clientID string) (*model.SSOClient, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+ssoClientColumns+" FROM iam_sso_client WHERE client_id = ?", clientID)
	return scanSSOClient(row)
}

// ListSSOClients 查询租户下全部单点登录客户端。 | ListSSOClients queries all single sign-on clients under a tenant.
func (r *Repo) ListSSOClients(ctx context.Context, q dbx.Querier, tenantID int64) ([]model.SSOClient, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+ssoClientColumns+" FROM iam_sso_client WHERE tenant_id = ? ORDER BY id", tenantID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.SSOClient, 0, 4)
	for rows.Next() {
		client, err := scanSSOClient(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *client)
	}
	return items, wrapErr(rows.Err())
}

// CreateSSOClient 创建单点登录客户端。 | CreateSSOClient creates a single sign-on client.
func (r *Repo) CreateSSOClient(ctx context.Context, q dbx.Querier, client *model.SSOClient) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	client.ID = id
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO iam_sso_client (id, tenant_id, client_id, client_secret, name, redirect_uri, scope, status)
		 VALUES (?,?,?,?,?,?,?,?)`,
		client.ID, client.TenantID, client.ClientID, client.ClientSecret, client.Name,
		client.RedirectURI, client.Scope, client.Status); err != nil {
		return wrapErr(err)
	}
	return nil
}

func scanSSOClient(row rowScanner) (*model.SSOClient, error) {
	client := &model.SSOClient{}
	var secret, redirect, scope sql.NullString
	if err := row.Scan(&client.ID, &client.TenantID, &client.ClientID, &secret, &client.Name,
		&redirect, &scope, &client.Status); err != nil {
		return nil, wrapErr(err)
	}
	client.ClientSecret = strVal(secret)
	client.RedirectURI = strVal(redirect)
	client.Scope = strVal(scope)
	return client, nil
}
