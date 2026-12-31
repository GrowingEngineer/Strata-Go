package httpapi

import (
	"net/http"

	"platform/app/iam/internal/iam/service"
	"platform/pkg/jsonx"
)

type createOrgRequest struct {
	ParentID     jsonx.Int64  `json:"parent_id"`
	Code         string       `json:"code"`
	Name         string       `json:"name"`
	OrgType      string       `json:"org_type"`
	LeaderUserID *jsonx.Int64 `json:"leader_user_id"`
	CostCenter   *string      `json:"cost_center"`
	SortNo       int          `json:"sort_no"`
	Status       *int8        `json:"status"`
}

type updateOrgRequest struct {
	Name         *string      `json:"name"`
	OrgType      *string      `json:"org_type"`
	LeaderUserID *jsonx.Int64 `json:"leader_user_id"`
	CostCenter   *string      `json:"cost_center"`
	SortNo       *int         `json:"sort_no"`
	Status       *int8        `json:"status"`
}

type moveOrgRequest struct {
	ParentID jsonx.Int64 `json:"parent_id"`
}

// orgTree 返回完整组织树。 | orgTree returns the complete organizational tree.
func (h *Handler) orgTree(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	nodes, err := h.svc.OrgTree(r.Context(), tenantOf(c))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, nodes)
}

// createOrg 创建组织。 | createOrg Create organization.
func (h *Handler) createOrg(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req createOrgRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	status := int8(1)
	if req.Status != nil {
		status = *req.Status
	}
	operatorID := c.UserID
	org, err := h.svc.CreateOrg(r.Context(), service.CreateOrgInput{
		TenantID:     tenantOf(c),
		ParentID:     int64(req.ParentID),
		Code:         req.Code,
		Name:         req.Name,
		OrgType:      req.OrgType,
		LeaderUserID: jsonx.Value(req.LeaderUserID),
		CostCenter:   req.CostCenter,
		SortNo:       req.SortNo,
		Status:       status,
		OperatorID:   &operatorID,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, org)
}

// getOrg 查询单个组织。 | getOrg queries a single organization.
func (h *Handler) getOrg(w http.ResponseWriter, r *http.Request) {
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
	org, err := h.svc.GetOrg(r.Context(), tenantOf(c), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, org)
}

// updateOrg 更新组织基础信息。 | updateOrg updates the basic information of the organization.
func (h *Handler) updateOrg(w http.ResponseWriter, r *http.Request) {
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
	var req updateOrgRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	org, err := h.svc.UpdateOrg(r.Context(), service.UpdateOrgInput{
		TenantID:     tenantOf(c),
		OrgID:        id,
		Name:         req.Name,
		OrgType:      req.OrgType,
		LeaderUserID: jsonx.Value(req.LeaderUserID),
		CostCenter:   req.CostCenter,
		SortNo:       req.SortNo,
		Status:       req.Status,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, org)
}

// deleteOrg 删除叶子组织。 | deleteOrg deletes a leaf organization.
func (h *Handler) deleteOrg(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.DeleteOrg(r.Context(), tenantOf(c), id); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "deleted": true})
}

// moveOrg 调整组织上级。 | moveOrg Adjust the organization's superior.
func (h *Handler) moveOrg(w http.ResponseWriter, r *http.Request) {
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
	var req moveOrgRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if err := h.svc.MoveOrg(r.Context(), tenantOf(c), id, int64(req.ParentID)); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "parent_id": int64(req.ParentID), "moved": true})
}

// orgDescendants 返回组织子树。 | orgDescendants returns the organization subtree.
func (h *Handler) orgDescendants(w http.ResponseWriter, r *http.Request) {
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
	items, err := h.svc.OrgDescendants(r.Context(), tenantOf(c), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, items)
}
