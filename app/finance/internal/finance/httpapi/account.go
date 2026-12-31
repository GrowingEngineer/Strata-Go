package httpapi

import (
	"net/http"

	"platform/app/finance/internal/finance/service"
	"platform/pkg/jsonx"
)

// accountReq 是新建/修改会计科目的请求体。 | accountReq is the request body for creating/modifying an accounting subject.
// 修改时 parent_id 传 0 表示移动到根，未传保持不变。 | When modifying, parent_id 0 means move to root; if not provided, keep unchanged.
type accountReq struct {
	Code      string       `json:"code"`
	Name      string       `json:"name"`
	ParentID  *jsonx.Int64 `json:"parent_id"`
	Direction string       `json:"direction"`
	IsLeaf    *bool        `json:"is_leaf"`
	Status    *int         `json:"status"`
}

// accountTree 返回科目树。 | accountTree returns the account tree.
func (h *Handler) accountTree(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	tree, err := h.svc.AccountTree(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"items": tree})
}

// createAccount 新建会计科目。 | createAccount Create a new accounting subject.
func (h *Handler) createAccount(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req accountReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	in := service.CreateAccountInput{
		Code:      req.Code,
		Name:      req.Name,
		Direction: req.Direction,
		IsLeaf:    req.IsLeaf,
		Status:    req.Status,
	}
	if req.ParentID != nil {
		in.ParentID = int64(*req.ParentID)
	}
	account, err := h.svc.CreateAccount(r.Context(), id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, account)
}

// updateAccount 修改会计科目。 | updateAccount modifies the accounting subject.
func (h *Handler) updateAccount(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	accountID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req accountReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	account, err := h.svc.UpdateAccount(r.Context(), id, accountID, service.UpdateAccountInput{
		Code:      req.Code,
		Name:      req.Name,
		ParentID:  jsonx.Value(req.ParentID),
		Direction: req.Direction,
		IsLeaf:    req.IsLeaf,
		Status:    req.Status,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, account)
}
