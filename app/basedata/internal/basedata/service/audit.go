package service

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"strata/app/basedata/internal/basedata/model"
	"strata/app/basedata/internal/basedata/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
)

// 审计字段长度上限（与库表列宽一致）。 | Audit field length limit (consistent with the column width in the database table).
const (
	maxModuleLen       = 32
	maxActionLen       = 64
	maxAuditBizTypeLen = 32
	maxBizIDLen        = 64
	maxIPLen           = 64
)

// CreateAuditInput 是写入审计日志入参。 | CreateAuditInput is the input parameter for writing audit logs.
// UserID / OrgID 为空时取访问令牌中的用户与组织，非空时允许服务间调用显式指定。 | When UserID / OrgID is empty, take the user and organization from the access token; when not empty, explicit specification for inter-service calls is allowed.
type CreateAuditInput struct {
	Module  string          `json:"module"`
	Action  string          `json:"action"`
	BizType string          `json:"biz_type"`
	BizID   string          `json:"biz_id"`
	Detail  json.RawMessage `json:"detail"`
	IP      string          `json:"ip"`
	UserID  *int64          `json:"user_id"`
	OrgID   *int64          `json:"org_id"`
}

// AuditListFilter 是审计查询过滤条件。 | AuditListFilter is the filter condition for audit queries.
type AuditListFilter struct {
	UserID    *int64
	Module    string
	Action    string
	StartTime *time.Time
	EndTime   *time.Time
}

// WriteAudit 写入一条审计日志。 | WriteAudit writes an audit log entry.
func (s *Service) WriteAudit(ctx context.Context, c *authx.Claims, in CreateAuditInput) (*model.AuditLog, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	module := strings.TrimSpace(in.Module)
	action := strings.TrimSpace(in.Action)
	if module == "" || utf8.RuneCountInString(module) > maxModuleLen {
		return nil, invalid("module is required and must not exceed 32 characters")
	}
	if action == "" || utf8.RuneCountInString(action) > maxActionLen {
		return nil, invalid("action is required and must not exceed 64 characters")
	}
	bizType := strings.TrimSpace(in.BizType)
	if utf8.RuneCountInString(bizType) > maxAuditBizTypeLen {
		return nil, invalid("biz_type must not exceed 32 characters")
	}
	bizID := strings.TrimSpace(in.BizID)
	if utf8.RuneCountInString(bizID) > maxBizIDLen {
		return nil, invalid("biz_id must not exceed 64 characters")
	}
	ip := strings.TrimSpace(in.IP)
	if utf8.RuneCountInString(ip) > maxIPLen {
		ip = ip[:maxIPLen]
	}
	detail := in.Detail
	if len(detail) > 0 {
		trimmed := bytes.TrimSpace(detail)
		if !json.Valid(trimmed) || len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
			return nil, invalid("detail must be a valid JSON object or array")
		}
		detail = trimmed
	}

	userID := in.UserID
	if userID == nil && c.UserID > 0 {
		uid := c.UserID
		userID = &uid
	}
	orgID := in.OrgID
	if orgID == nil && c.OrgID > 0 {
		oid := c.OrgID
		orgID = &oid
	}

	entry := &model.AuditLog{
		TenantID:   tenantID,
		OrgID:      orgID,
		UserID:     userID,
		Module:     module,
		Action:     action,
		Detail:     detail,
		CreateTime: s.now(),
	}
	entry.BizType = optional(bizType)
	entry.BizID = optional(bizID)
	entry.IP = optional(ip)

	if err := s.repo.CreateAudit(ctx, nil, entry); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return entry, nil
}

// ListAudits 分页查询审计日志。 | ListAudits paginates the query of audit logs.
func (s *Service) ListAudits(ctx context.Context, c *authx.Claims, f AuditListFilter, page dbx.PageReq) (*dbx.PageResp[model.AuditLog], error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	if f.UserID != nil && *f.UserID <= 0 {
		return nil, invalid("user_id is invalid")
	}
	if f.StartTime != nil && f.EndTime != nil && f.EndTime.Before(*f.StartTime) {
		return nil, invalid("end_time cannot be earlier than start_time")
	}
	page = page.Normalize()
	filter := repo.AuditFilter{
		TenantID: tenantID,
		UserID:   f.UserID,
		Module:   strings.TrimSpace(f.Module),
		Action:   strings.TrimSpace(f.Action),
		Offset:   page.Offset(),
		Limit:    page.Limit(),
	}
	if f.StartTime != nil {
		ms := f.StartTime.UnixMilli()
		filter.StartTime = &ms
	}
	if f.EndTime != nil {
		ms := f.EndTime.UnixMilli()
		filter.EndTime = &ms
	}
	list, total, err := s.repo.ListAudits(ctx, nil, filter)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	resp := dbx.NewPageResp(list, total, page)
	return &resp, nil
}

// optional 把空字符串转为 nil，避免写入无意义的空串。 | optional converts empty strings to nil to avoid writing meaningless empty strings.
func optional(v string) *string {
	if v == "" {
		return nil
	}
	trimmed := v
	return &trimmed
}
