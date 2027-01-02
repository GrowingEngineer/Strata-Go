package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// newStrictDecoder 创建拒绝未知字段的 JSON 解码器。 | newStrictDecoder creates a JSON decoder that rejects unknown fields.
func newStrictDecoder(r io.Reader, _ any) *json.Decoder {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	return dec
}

// internalClaims 是内部接口：校验 X-Internal-Token 后按 user_id 返回用户当前 claims，供 ai 服务 PAT 校验使用。 | internalClaims is the internal endpoint: validates X-Internal-Token then returns the user's current claims by user_id for ai PAT verification.
func (h *Handler) internalClaims(w http.ResponseWriter, r *http.Request) {
	expected := h.svc.InternalToken()
	provided := strings.TrimSpace(r.Header.Get("X-Internal-Token"))
	if expected == "" || provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"code":    int(errcode.CodeUnauthenticated),
			"message": i18n.T(i18n.FromRequest(r), "invalid internal API token"),
		})
		return
	}
	var in struct {
		UserID int64 `json:"user_id"`
	}
	if r.Body == nil {
		writeErr(w, errcode.New(errcode.CodeInvalidArgument, "request body cannot be empty"))
		return
	}
	dec := newStrictDecoder(io.LimitReader(r.Body, 1<<20), &in)
	if err := dec.Decode(&in); err != nil {
		writeErr(w, errcode.Newf(errcode.CodeInvalidArgument, "failed to parse request body: %v", err))
		return
	}
	result, err := h.svc.ActorClaims(r.Context(), in.UserID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, result)
}
