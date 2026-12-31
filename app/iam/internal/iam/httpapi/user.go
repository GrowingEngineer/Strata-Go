package httpapi

import (
	"net/http"

	"platform/app/iam/internal/iam/service"
	"platform/pkg/jsonx"
)

type createUserRequest struct {
	Username   string           `json:"username"`
	Password   string           `json:"password"`
	RealName   string           `json:"real_name"`
	EmployeeNo *string          `json:"employee_no"`
	Phone      *string          `json:"phone"`
	Email      *string          `json:"email"`
	OrgID      jsonx.Int64      `json:"org_id"`
	RoleIDs    jsonx.Int64Slice `json:"role_ids"`
	Status     *int8            `json:"status"`
}

type setStatusRequest struct {
	Status int8 `json:"status"`
}

type assignRolesRequest struct {
	RoleIDs jsonx.Int64Slice `json:"role_ids"`
	OrgID   jsonx.Int64      `json:"org_id"`
}

// listUsers 分页查询用户，支持组织子树过滤。 | listUsers paginates user queries and supports filtering by organizational subtree.
func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	page, err := queryInt(r, "page", 1)
	if err != nil {
		writeErr(w, err)
		return
	}
	pageSize, err := queryInt(r, "page_size", 20)
	if err != nil {
		writeErr(w, err)
		return
	}
	orgID, err := queryInt64(r, "org_id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var status *int8
	if raw, err := queryInt(r, "status", -1); err != nil {
		writeErr(w, err)
		return
	} else if raw >= 0 {
		v := int8(raw)
		status = &v
	}
	result, err := h.svc.ListUsers(r.Context(), service.ListUsersInput{
		TenantID:   tenantOf(c),
		Keyword:    r.URL.Query().Get("keyword"),
		OrgID:      orgID,
		IncludeSub: queryBool(r, "include_sub"),
		Status:     status,
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, result)
}

// createUser 创建用户。 | createUser creates a user.
func (h *Handler) createUser(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req createUserRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	status := int8(1)
	if req.Status != nil {
		status = *req.Status
	}
	user, err := h.svc.CreateUser(r.Context(), service.CreateUserInput{
		TenantID:   tenantOf(c),
		Username:   req.Username,
		Password:   req.Password,
		RealName:   req.RealName,
		EmployeeNo: req.EmployeeNo,
		Phone:      req.Phone,
		Email:      req.Email,
		OrgID:      int64(req.OrgID),
		RoleIDs:    req.RoleIDs.Int64s(),
		Status:     status,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, service.NewUserView(user))
}

// setUserStatus 启用或停用用户。 | setUserStatus Enable or disable a user.
func (h *Handler) setUserStatus(w http.ResponseWriter, r *http.Request) {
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
	var req setStatusRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if err := h.svc.SetUserStatus(r.Context(), tenantOf(c), id, req.Status); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "status": req.Status})
}

// userRoles 查询用户角色。 | userRoles queries user roles.
func (h *Handler) userRoles(w http.ResponseWriter, r *http.Request) {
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
	items, err := h.svc.UserRoles(r.Context(), tenantOf(c), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, items)
}

// assignRoles 覆盖式分配用户角色。 | assignRoles assigns user roles in an overriding manner.
func (h *Handler) assignRoles(w http.ResponseWriter, r *http.Request) {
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
	var req assignRolesRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if err := h.svc.AssignRoles(r.Context(), tenantOf(c), id, req.RoleIDs.Int64s(), int64(req.OrgID)); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "role_ids": req.RoleIDs.Int64s()})
}
