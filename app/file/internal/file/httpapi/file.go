package httpapi

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"strata/app/file/internal/file/repo"
	"strata/app/file/internal/file/service"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// upload 处理 POST /api/v1/file/files：multipart 上传，支持单文件与多文件。 | upload handles POST /api/v1/file/files: multipart upload, supporting single and multiple files.
func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, errcode.Newf(errcode.CodeInvalidArgument, "failed to parse multipart request: %v", err.Error()))
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	fileHeaders := r.MultipartForm.File["files"]
	if len(fileHeaders) == 0 {
		fileHeaders = r.MultipartForm.File["file"]
	}
	if len(fileHeaders) == 0 {
		writeErr(w, errcode.New(errcode.CodeInvalidArgument, "no file field received; use files or file"))
		return
	}
	bizType := strings.TrimSpace(r.FormValue("biz_type"))
	bizID := strings.TrimSpace(r.FormValue("biz_id"))

	inputs := make([]*service.UploadInput, 0, len(fileHeaders))
	opened := make([]io.Closer, 0, len(fileHeaders))
	defer func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}()
	for _, fh := range fileHeaders {
		f, err := fh.Open()
		if err != nil {
			writeErr(w, errcode.Newf(errcode.CodeInvalidArgument, "failed to read uploaded file: %v", fh.Filename))
			return
		}
		opened = append(opened, f)
		inputs = append(inputs, &service.UploadInput{
			FileName:    fh.Filename,
			ContentType: fh.Header.Get("Content-Type"),
			Size:        fh.Size,
			Reader:      f,
			BizType:     bizType,
			BizID:       bizID,
		})
	}

	results, err := h.svc.Upload(r.Context(), c, inputs)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"items": results, "count": len(results)})
}

// list 处理 GET /api/v1/file/files：分页查询，支持 biz_type / biz_id / 文件名模糊。 | list handles GET /api/v1/file/files: paginated query, supports biz_type / biz_id / filename fuzzy search.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	q := r.URL.Query()
	filter := repo.Filter{
		BizType:  strings.TrimSpace(q.Get("biz_type")),
		BizID:    strings.TrimSpace(q.Get("biz_id")),
		FileName: strings.TrimSpace(q.Get("file_name")),
	}
	resp, err := h.svc.List(r.Context(), c, filter, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// listPending 处理 GET /api/v1/file/files/pending：列出超 24 小时未完成的直传记录。 | listPending handles GET /api/v1/file/files/pending: lists pass-through records not completed for more than 24 hours.
// 这些记录由后台回收任务（每 24 小时）删除对象并标记为已回收，此接口用于巡检确认影响面。 | These records are deleted by the background recycling task (every 24 hours) and marked as recycled. This interface is used for inspection to confirm the impact scope.
func (h *Handler) listPending(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	list, err := h.svc.StalePendingUploads(r.Context(), c)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{
		"items": list,
		"count": len(list),
		"note":  i18n.T(i18n.FromRequest(r), "Incomplete direct-upload records exceeding the threshold are cleaned up by the background recycle task, which deletes objects and marks them recycled (upload_status=2, deleted=1)"),
	})
}

// complete 处理 POST /api/v1/file/files/{id}/complete：确认前端直传完成。 | complete handles POST /api/v1/file/files/{id}/complete: confirms front-end direct upload completion.
func (h *Handler) complete(w http.ResponseWriter, r *http.Request) {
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
	f, err := h.svc.ConfirmUpload(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, f)
}

// presign 处理 POST /api/v1/file/files/presign：申请前端直传 PUT 地址。 | presign handles POST /api/v1/file/files/presign: requests a front-end direct upload PUT URL.
func (h *Handler) presign(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.PresignRequest
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	res, err := h.svc.PresignUpload(r.Context(), c, &in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

// get 处理 GET /api/v1/file/files/{id}：元数据 + 15 分钟预签名下载地址。 | get handles GET /api/v1/file/files/{id}: metadata + 15-minute pre-signed download address.
func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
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
	detail, err := h.svc.Get(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, detail)
}

// download 处理 GET /api/v1/file/files/{id}/download：直接流式下载。 | download handling GET /api/v1/file/files/{id}/download: direct streaming download.
func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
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
	f, reader, info, err := h.svc.Download(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	defer func() { _ = reader.Close() }()

	contentType := f.ContentType
	size := f.FileSize
	if info != nil {
		if info.ContentType != "" {
			contentType = info.ContentType
		}
		if info.Size > 0 {
			size = info.Size
		}
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Content-Disposition", contentDisposition(f.FileName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	w.Header().Set("Last-Modified", f.CreateTime.UTC().Format(http.TimeFormat))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, reader); err != nil {
		// 响应头已下发，只能记录中断原因。 | Response headers have been issued, only the interruption reason can be recorded.
		return
	}
}

// delete 处理 DELETE /api/v1/file/files/{id}：逻辑删除，不动 MinIO 对象。 | delete handles DELETE /api/v1/file/files/{id}: logical deletion, does not touch the MinIO object.
func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.Delete(r.Context(), c, id); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "deleted": true, "time": time.Now().Format(time.RFC3339Nano)})
}
