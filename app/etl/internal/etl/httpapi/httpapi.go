// Package httpapi 暴露 ETL 服务的 REST 接口。 | The httpapi package exposes the REST interface for the ETL service.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"strata/app/etl/internal/etl/model"
	"strata/app/etl/internal/etl/service"
	"strata/pkg/authx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// apiPrefix 是 ETL 服务接口前缀。 | apiPrefix is the ETL service interface prefix.
const apiPrefix = "/api/v1/etl"

// maxBodyBytes 限制请求体大小。 | maxBodyBytes limits the request body size.
const maxBodyBytes = 1 << 20

// envelope 是统一响应信封。 | envelope is the unified response envelope.
type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Server 是 ETL 服务的 HTTP 入口。 | Server is the HTTP entry point of the ETL service.
type Server struct {
	svc *service.Service
	log *slog.Logger
}

// New 创建 HTTP 入口；缺少鉴权能力时直接拒绝启动，避免裸奔。 | New creates the HTTP entry; if authentication capability is missing, it directly refuses to start to avoid running unsecured.
func New(svc *service.Service) (*Server, error) {
	if svc == nil {
		return nil, errors.New("httpapi: service 不能为空")
	}
	if svc.Authenticator() == nil {
		return nil, errors.New("httpapi: 缺少 JWT_SECRET，无法启用鉴权")
	}
	return &Server{svc: svc, log: slog.Default()}, nil
}

// Handler 返回挂载全部路由的 http.Handler。 | Handler returns an http.Handler with all routes mounted.
func (h *Server) Handler() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", h.healthz)

	protected := http.NewServeMux()
	protected.HandleFunc("POST "+apiPrefix+"/jobs", h.createJob)
	protected.HandleFunc("GET "+apiPrefix+"/jobs", h.listJobs)
	protected.HandleFunc("GET "+apiPrefix+"/jobs/runs", h.listRuns)
	protected.HandleFunc("GET "+apiPrefix+"/jobs/{id}", h.getJob)
	protected.HandleFunc("PUT "+apiPrefix+"/jobs/{id}", h.updateJob)
	protected.HandleFunc("POST "+apiPrefix+"/jobs/{id}/run", h.runJob)
	protected.HandleFunc("GET "+apiPrefix+"/jobs/{id}/watermark", h.watermark)
	protected.HandleFunc("GET "+apiPrefix+"/summary", h.summary)

	public.Handle(apiPrefix+"/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(withRecover(public, h.log))
}

func (h *Server) healthz(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	if sum, err := h.svc.Summary(r.Context()); err != nil {
		status = "degraded"
		_ = sum
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]string{"status": status}})
}

func (h *Server) createJob(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in model.JobInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	job, err := h.svc.CreateJob(r.Context(), id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: job})
}

func (h *Server) updateJob(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	jobID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var in model.JobInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	job, err := h.svc.UpdateJob(r.Context(), id, jobID, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: job})
}

func (h *Server) getJob(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	jobID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	job, err := h.svc.GetJob(r.Context(), id, jobID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: job})
}

func (h *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	query := r.URL.Query()
	var enabled *bool
	if raw := query.Get("enabled"); raw != "" {
		parsed, convErr := strconv.ParseBool(raw)
		if convErr != nil {
			writeErr(w, errcode.New(errcode.CodeInvalidArgument, "enabled only supports true/false"))
			return
		}
		enabled = &parsed
	}
	resp, err := h.svc.ListJobs(r.Context(), id, query.Get("keyword"), enabled,
		queryInt(query.Get("page"), 1), queryInt(query.Get("page_size"), 20))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: resp})
}

func (h *Server) runJob(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	jobID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	result, err := h.svc.RunJob(r.Context(), id, jobID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: result})
}

func (h *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	query := r.URL.Query()
	resp, err := h.svc.ListRunLogs(r.Context(), id, query.Get("job_code"),
		queryInt(query.Get("page"), 1), queryInt(query.Get("page_size"), 20))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: resp})
}

func (h *Server) watermark(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	jobID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.svc.Watermark(r.Context(), id, jobID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: item})
}

func (h *Server) summary(w http.ResponseWriter, r *http.Request) {
	if _, err := h.identity(r); err != nil {
		writeErr(w, err)
		return
	}
	data, err := h.svc.Summary(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: data})
}

func (h *Server) identity(r *http.Request) (*service.Identity, error) {
	claims, ok := authx.ClaimsFromContext(r.Context())
	if !ok {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	return h.svc.CurrentIdentity(r.Context(), bearerToken(r), claims)
}

func bearerToken(r *http.Request) string {
	raw := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(raw) > len(prefix) && raw[:len(prefix)] == prefix {
		return raw[len(prefix):]
	}
	return ""
}

func decodeBody(r *http.Request, out any) error {
	defer func() { _, _ = io.Copy(io.Discard, r.Body) }()
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return errcode.Newf(errcode.CodeInvalidArgument, "failed to parse request body: %v", err.Error())
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeErr(w http.ResponseWriter, err error) {
	code := errcode.From(err)
	writeJSON(w, code.HTTPStatus(), envelope{Code: int(code.Code()), Message: code.MessageFor(i18n.LocaleOfWriter(w))})
}

func pathID(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "%v must be a positive integer", name)
	}
	return value, nil
}

func queryInt(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

func withRecover(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error("etl: 接口 panic", "path", r.URL.Path, "panic", rec)
				writeJSON(w, http.StatusInternalServerError,
					envelope{Code: int(errcode.CodeInternal), Message: i18n.T(i18n.LocaleOfWriter(w), "Internal service error")})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
