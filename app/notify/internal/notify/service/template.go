package service

import (
	"context"
	"errors"
	"strings"

	"platform/app/notify/internal/notify/model"
	"platform/app/notify/internal/notify/repo"
	"platform/pkg/authx"
	"platform/pkg/dbx"
	"platform/pkg/errcode"
	"platform/pkg/idgen"
)

// TemplateInput 是模板创建/更新入参。 | TemplateInput is the input parameter for creating/updating a template.
type TemplateInput struct {
	TemplateCode string `json:"template_code"`
	TemplateName string `json:"template_name"`
	Channel      string `json:"channel"`
	TitleTpl     string `json:"title_tpl"`
	ContentTpl   string `json:"content_tpl"`
	Enabled      *bool  `json:"enabled"`
}

// CreateTemplate 创建通知模板。 | CreateTemplate creates a notification template.
func (s *Service) CreateTemplate(ctx context.Context, c *authx.Claims, in *TemplateInput) (*model.Template, error) {
	if c == nil || c.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少租户信息")
	}
	if in == nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, "请求体不能为空")
	}
	code := strings.TrimSpace(in.TemplateCode)
	if code == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "template_code 不能为空")
	}
	name := strings.TrimSpace(in.TemplateName)
	if name == "" {
		name = code
	}
	channel := normalizeChannel(in.Channel)
	if !model.IsValidChannel(channel) {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "channel 非法：%s，可选 INBOX/EMAIL/SMS/WEBHOOK", in.Channel)
	}
	if strings.TrimSpace(in.TitleTpl) == "" && strings.TrimSpace(in.ContentTpl) == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "title_tpl 与 content_tpl 至少填写一个")
	}
	id, err := idgen.NextID()
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "生成模板主键失败：%v", err)
	}
	now := s.now()
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	t := &model.Template{
		ID:           id,
		TenantID:     c.CompanyID,
		TemplateCode: code,
		TemplateName: name,
		Channel:      channel,
		TitleTpl:     in.TitleTpl,
		ContentTpl:   in.ContentTpl,
		Enabled:      enabled,
		CreateTime:   now,
		UpdateTime:   now,
	}
	if err := s.repo.CreateTemplate(ctx, t); err != nil {
		return nil, translate(err)
	}
	return t, nil
}

// UpdateTemplate 更新模板的名称、模板内容与启用状态。 | UpdateTemplate updates the template's name, content, and enabled status.
func (s *Service) UpdateTemplate(ctx context.Context, c *authx.Claims, id int64, in *TemplateInput) (*model.Template, error) {
	if c == nil || c.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少租户信息")
	}
	if id <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "模板 ID 非法")
	}
	if in == nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, "请求体不能为空")
	}
	cur, err := s.repo.GetTemplate(ctx, c.CompanyID, id)
	if err != nil {
		return nil, translate(err)
	}
	if name := strings.TrimSpace(in.TemplateName); name != "" {
		cur.TemplateName = name
	}
	if in.TitleTpl != "" {
		cur.TitleTpl = in.TitleTpl
	}
	if in.ContentTpl != "" {
		cur.ContentTpl = in.ContentTpl
	}
	if in.Enabled != nil {
		cur.Enabled = *in.Enabled
	}
	cur.UpdateTime = s.now()
	if err := s.repo.UpdateTemplate(ctx, cur); err != nil {
		return nil, translate(err)
	}
	return cur, nil
}

// DeleteTemplate 删除模板。 | DeleteTemplate Deletes the template.
func (s *Service) DeleteTemplate(ctx context.Context, c *authx.Claims, id int64) error {
	if c == nil || c.CompanyID <= 0 {
		return errcode.New(errcode.CodeUnauthenticated, "缺少租户信息")
	}
	if id <= 0 {
		return errcode.New(errcode.CodeInvalidArgument, "模板 ID 非法")
	}
	return translate(s.repo.DeleteTemplate(ctx, c.CompanyID, id))
}

// GetTemplate 读取单个模板。 | GetTemplate reads a single template.
func (s *Service) GetTemplate(ctx context.Context, c *authx.Claims, id int64) (*model.Template, error) {
	if c == nil || c.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少租户信息")
	}
	t, err := s.repo.GetTemplate(ctx, c.CompanyID, id)
	if err != nil {
		return nil, translate(err)
	}
	return t, nil
}

// ListTemplates 分页查询模板。 | ListTemplates queries templates with pagination.
func (s *Service) ListTemplates(ctx context.Context, c *authx.Claims, f repo.Filter, page dbx.PageReq) (*dbx.PageResp[*model.Template], error) {
	if c == nil || c.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少租户信息")
	}
	if f.Channel != "" && !model.IsValidChannel(f.Channel) {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "channel 非法：%s", f.Channel)
	}
	list, total, err := s.repo.ListTemplates(ctx, c.CompanyID, f, page)
	if err != nil {
		return nil, translate(err)
	}
	resp := dbx.NewPageResp(list, total, page)
	return &resp, nil
}

// normalizeChannel 归一化渠道值，空值默认站内信。 | normalizeChannel normalizes channel values, defaulting to internal message if empty.
func normalizeChannel(channel string) string {
	ch := strings.ToUpper(strings.TrimSpace(channel))
	if ch == "" {
		return model.ChannelInbox
	}
	return ch
}

// translate 把仓储错误映射为统一错误码。 | Map storage errors to a unified error code.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repo.ErrNotFound):
		return errcode.New(errcode.CodeNotFound, "记录不存在")
	case errors.Is(err, repo.ErrDuplicate):
		return errcode.New(errcode.CodeConflict, "同租户下 template_code + channel 已存在")
	default:
		var e *errcode.Error
		if errors.As(err, &e) {
			return e
		}
		return errcode.Newf(errcode.CodeInternal, "%v", err)
	}
}
