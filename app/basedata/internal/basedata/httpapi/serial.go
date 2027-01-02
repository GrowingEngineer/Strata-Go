package httpapi

import (
	"net/http"
	"strings"

	"strata/app/basedata/internal/basedata/service"
	"strata/pkg/errcode"
)

// nextSerial 处理 POST /api/v1/basedata/serials/{biz_type}/next。 | nextSerial handles POST /api/v1/basedata/serials/{biz_type}/next.
// 请求体可选，`{"prefix":"SO"}` 可临时覆盖号段前缀。 | Request body is optional; `{\"prefix\":\"SO\"}` can temporarily override the number segment prefix.
func (h *Handler) nextSerial(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	bizType := strings.TrimSpace(r.PathValue("biz_type"))
	if bizType == "" {
		writeErr(w, errcode.New(errcode.CodeInvalidArgument, "biz_type cannot be empty"))
		return
	}
	var in service.NextSerialInput
	if err := decodeOptionalBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	number, err := h.svc.NextSerial(r.Context(), c, bizType, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, number)
}

// nextSerialBatch 处理 POST /api/v1/basedata/serials/{biz_type}/next-batch。 | nextSerialBatch handles POST /api/v1/basedata/serials/{biz_type}/next-batch.
func (h *Handler) nextSerialBatch(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	bizType := strings.TrimSpace(r.PathValue("biz_type"))
	if bizType == "" {
		writeErr(w, errcode.New(errcode.CodeInvalidArgument, "biz_type cannot be empty"))
		return
	}
	var in service.NextSerialBatchInput
	if err := decodeOptionalBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if in.Count <= 0 {
		writeErr(w, errcode.New(errcode.CodeInvalidArgument, "count must be greater than 0"))
		return
	}
	batch, err := h.svc.NextSerialBatch(r.Context(), c, bizType, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, batch)
}
