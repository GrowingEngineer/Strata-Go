package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"strata/app/workflow/internal/workflow/service"
	"strata/pkg/errcode"
)

// checkInternalToken 校验 X-Internal-Token（常量时间比较），缺失或配置为空一律拒绝。 | checkInternalToken validates X-Internal-Token with constant-time comparison; missing or empty configuration is rejected.
func (h *Handler) checkInternalToken(r *http.Request) error {
	expected := h.svc.InternalToken()
	provided := strings.TrimSpace(r.Header.Get("X-Internal-Token"))
	if expected == "" || provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		return errcode.New(errcode.CodeUnauthenticated, "invalid internal API token")
	}
	return nil
}

// internalAITaskContext 返回 AI 任务上下文（任务、配置、表单、变量、发起人）。 | internalAITaskContext returns the AI task context (task, config, form, variables, initiator).
func (h *Handler) internalAITaskContext(w http.ResponseWriter, r *http.Request) {
	if err := h.checkInternalToken(r); err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	ctxView, err := h.svc.GetAITaskContext(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, ctxView)
}

// internalAITaskResult 接收 ai 服务的任务结果回调，仅 PENDING 任务生效（幂等）。 | internalAITaskResult receives the AI service task result callback; only PENDING tasks take effect (idempotent).
func (h *Handler) internalAITaskResult(w http.ResponseWriter, r *http.Request) {
	if err := h.checkInternalToken(r); err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.AITaskResultInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	applied, err := h.svc.ApplyAITaskResult(r.Context(), id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"applied": applied})
}

// retryAITask 管理员重试失败的 AI 任务。 | retryAITask lets an administrator retry a failed AI task.
func (h *Handler) retryAITask(w http.ResponseWriter, r *http.Request) {
	claims, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	task, err := h.svc.RetryAITask(r.Context(), claims, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, task)
}
