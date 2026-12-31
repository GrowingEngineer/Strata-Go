package httpapi

import (
	"net/http"

	"platform/app/iam/internal/iam/service"
	"platform/pkg/jsonx"
)

type createRoleRequest struct {
	Code          string           `json:"code"`
	Name          string           `json:"name"`
	RoleScope     string           `json:"role_scope"`
	Remark        *string          `json:"remark"`
	PermissionIDs jsonx.Int64Slice `json:"permission_ids"`
}

type updateRoleRequest struct {
	Name      *string `json:"name"`
	RoleScope *string `json:"role_scope"`
	Remark    *string `json:"remark"`
}

type bindPermissionsRequest struct {
	PermissionIDs jsonx.Int64Slice `json:"permission_ids"`
}

type dataScopeRequest struct {
	ScopeType string           `json:"scope_type"`
	OrgIDs    jsonx.Int64Slice `json:"org_ids"`
}

// listRoles 查询角色清单。 | listRoles Query the role list.
func (h *Handler) listRoles(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	roles, err := h.svc.ListRoles(r.Context(), tenantOf(c))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, roles)
}

// createRole 创建角色。 | createRole creates a role.
func (h *Handler) createRole(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req createRoleRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	role, err := h.svc.CreateRole(r.Context(), service.CreateRoleInput{
		TenantID:      tenantOf(c),
		Code:          req.Code,
		Name:          req.Name,
		RoleScope:     req.RoleScope,
		Remark:        req.Remark,
		PermissionIDs: req.PermissionIDs.Int64s(),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, role)
}

// updateRole 更新角色。 | updateRole Update role.
func (h *Handler) updateRole(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req updateRoleRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	role, err := h.svc.UpdateRole(r.Context(), service.UpdateRoleInput{
		TenantID:  tenantOf(c),
		RoleID:    id,
		Name:      req.Name,
		RoleScope: req.RoleScope,
		Remark:    req.Remark,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, role)
}

// deleteRole 删除角色。 | deleteRole deletes a role.
func (h *Handler) deleteRole(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := h.svc.DeleteRole(r.Context(), tenantOf(c), id); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "deleted": true})
}

// rolePermissions 查询角色已绑定权限。 | rolePermissions query the permissions that have been bound to the role.
func (h *Handler) rolePermissions(w http.ResponseWriter, r *http.Request) {
	if _, err := claims(r); err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	ids, err := h.svc.RolePermissions(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, ids)
}

// bindPermissions 覆盖式绑定角色权限。 | bindPermissions binds role permissions in an override manner.
func (h *Handler) bindPermissions(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req bindPermissionsRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if err := h.svc.BindPermissions(r.Context(), tenantOf(c), id, req.PermissionIDs.Int64s()); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"role_id": id, "permission_ids": req.PermissionIDs.Int64s()})
}

// setDataScope 配置角色数据权限。 | setDataScope configures role data permissions.
func (h *Handler) setDataScope(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req dataScopeRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if err := h.svc.SetDataScope(r.Context(), tenantOf(c), id, req.ScopeType, req.OrgIDs.Int64s()); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"role_id": id, "scope_type": req.ScopeType, "org_ids": req.OrgIDs.Int64s()})
}

// listPermissions 查询权限点清单。 | listPermissions queries the list of permission points.
func (h *Handler) listPermissions(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	items, err := h.svc.ListPermissions(r.Context(), tenantOf(c))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, items)
}
