package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"strata/app/oa/internal/oa/model"
	"strata/app/oa/internal/oa/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// CreateDocInput 是新建公文入参。 | CreateDocInput creates a new document as a reference.
type CreateDocInput struct {
	DocType     string          `json:"doc_type"`
	Title       string          `json:"title"`
	Content     string          `json:"content"`
	Attachments []int64         `json:"attachments"`
	Urgency     string          `json:"urgency"`
	FormExtra   json.RawMessage `json:"form_extra,omitempty"`
}

// UpdateDocInput 是修改公文入参。 | UpdateDocInput is the input for modifying a document.
type UpdateDocInput struct {
	DocType     string  `json:"doc_type"`
	Title       string  `json:"title"`
	Content     string  `json:"content"`
	Attachments []int64 `json:"attachments"`
	Urgency     string  `json:"urgency"`
}

// SubmitInput 是提交审批入参。 | SubmitInput is the input parameter for submitting approval.
type SubmitInput struct {
	ProcessCode string                     `json:"process_code"`
	FormData    json.RawMessage            `json:"form_data"`
	Vars        map[string]json.RawMessage `json:"vars"`
}

// DocDetail 是公文详情返回结构。 | DocDetail is the return structure for official document details.
type DocDetail struct {
	Doc              *model.Document  `json:"doc"`
	Timeline         []WorkflowRecord `json:"timeline"`
	CC               []WorkflowRecord `json:"cc"`
	TimelineDegraded bool             `json:"timeline_degraded"`
	TimelineWarning  string           `json:"timeline_warning,omitempty"`
	CurrentNodeKey   string           `json:"current_node_key,omitempty"`
	InstStatus       string           `json:"inst_status,omitempty"`
}

// CreateDoc 新建公文草稿：先取号，再校验附件，最后落库。 | CreateDoc to create a draft official document: first get the number, then verify attachments, and finally deposit into the archive.
func (s *Service) CreateDoc(ctx context.Context, token string, claims *authx.Claims, in CreateDocInput) (*model.Document, error) {
	if claims == nil || claims.UserID <= 0 || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "document title cannot be empty")
	}
	if len([]rune(title)) > 200 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "document title must not exceed 200 characters")
	}
	docType := model.NormalizeDocType(in.DocType)
	if !model.IsValidDocType(docType) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid document type; only IN/OUT/REPORT/OTHER are supported")
	}
	urgency := strings.ToUpper(strings.TrimSpace(in.Urgency))
	if urgency == "" {
		urgency = model.UrgencyNormal
	}
	if err := s.fl.validateAttachments(ctx, token, in.Attachments); err != nil {
		return nil, err
	}
	// 取号失败直接报错，不落库。 | If number acquisition fails, it directly throws an error and does not store in the database.
	serial, err := s.bd.nextSerial(ctx, token, model.SerialBizDoc)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeUnavailable, "failed to allocate document number: %v", err.Error()).WithCause(err)
	}
	content := model.EncodeContent(in.Content, in.Attachments)
	orgPath := claims.OrgPath
	if orgPath == "" {
		orgPath = s.orgPath(ctx, claims.OrgID)
	}
	id, err := idgen.NextID()
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to generate document ID: %v", err.Error())
	}
	doc := &model.Document{
		ID:        id,
		TenantID:  claims.CompanyID,
		OrgID:     claims.OrgID,
		OrgPath:   orgPath,
		DocNo:     serial.Serial,
		DocType:   docType,
		Title:     title,
		Content:   content,
		Urgency:   urgency,
		Status:    model.StatusDraft,
		CreatedBy: claims.UserID,
	}
	if err := s.repo.CreateDocument(ctx, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// UpdateDoc 修改公文（仅 DRAFT/REJECTED 且本人可改）。 | UpdateDoc modifies an official document (only DRAFT/REJECTED and editable by self).
func (s *Service) UpdateDoc(
	ctx context.Context,
	token string,
	claims *authx.Claims,
	id int64,
	in UpdateDocInput,
) (*model.Document, error) {
	doc, err := s.loadOwnedEditableDoc(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = doc.Title
	}
	if len([]rune(title)) > 200 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "document title must not exceed 200 characters")
	}
	docType := doc.DocType
	if strings.TrimSpace(in.DocType) != "" {
		docType = model.NormalizeDocType(in.DocType)
		if !model.IsValidDocType(docType) {
			return nil, errcode.New(errcode.CodeInvalidArgument, "invalid document type; only IN/OUT/REPORT/OTHER are supported")
		}
	}
	if err := s.fl.validateAttachments(ctx, token, in.Attachments); err != nil {
		return nil, err
	}
	content := model.EncodeContent(in.Content, in.Attachments)
	urgency := strings.ToUpper(strings.TrimSpace(in.Urgency))
	if urgency == "" {
		urgency = doc.Urgency
	}
	doc.Title = title
	doc.DocType = docType
	doc.Content = content
	doc.Urgency = urgency
	if err := s.repo.UpdateDocument(ctx, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// SubmitDoc 提交公文审批：调用 workflow 发起实例，回写 process_inst_id 与 RUNNING。 | SubmitDoc submits official document for approval: calls the workflow to start an instance, and writes back process_inst_id and RUNNING.
func (s *Service) SubmitDoc(
	ctx context.Context,
	token string,
	claims *authx.Claims,
	id int64,
	in SubmitInput,
) (*model.Document, error) {
	doc, err := s.loadOwnedEditableDoc(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	procCode := strings.TrimSpace(in.ProcessCode)
	if procCode == "" {
		procCode = s.opts.ProcCodeDoc
	}
	formData := in.FormData
	if len(formData) == 0 {
		formData = defaultForm(doc.DocNo, doc.Title, doc.DocType)
	}
	detail, err := s.wf.startInstance(ctx, token, StartInstInput{
		ProcKey:     procCode,
		BizType:     model.BizTypeDoc,
		BusinessKey: doc.DocNo,
		BizTitle:    doc.Title,
		FormData:    formData,
		Vars:        in.Vars,
	})
	if err != nil {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "failed to initiate document approval: %v", err.Error()).WithCause(err)
	}
	instID := detail.Inst.ID
	ok, err := s.repo.UpdateDocumentStatus(ctx, doc.TenantID, doc.ID, model.EditableStatuses(), model.StatusRunning, &instID)
	if err != nil {
		return nil, err
	}
	if !ok {
		// 状态已被并发修改：撤销刚发起的实例，避免产生孤儿审批。 | Status modified concurrently: Revoke the newly initiated instance to avoid orphan approvals.
		if cerr := s.wf.cancelInstance(ctx, token, instID); cerr != nil {
			slog.WarnContext(ctx, "oa: 撤销孤儿流程实例失败", "inst_id", instID, "error", cerr)
		}
		return nil, errcode.New(errcode.CodeConflict, "document status has changed; cannot submit for approval")
	}
	doc.Status = model.StatusRunning
	doc.ProcessInstID = instID
	return doc, nil
}

// CancelDoc 撤回公文审批。 | CancelDoc withdraws a document approval.
func (s *Service) CancelDoc(ctx context.Context, token string, claims *authx.Claims, id int64) (*model.Document, error) {
	doc, err := s.loadDoc(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	if doc.Status != model.StatusRunning {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "only RUNNING documents can be withdrawn; current status: %v", doc.Status)
	}
	if doc.CreatedBy != claims.UserID {
		return nil, errcode.New(errcode.CodePermissionDenied, "only the initiator can withdraw")
	}
	if doc.ProcessInstID > 0 {
		if err := s.wf.cancelInstance(ctx, token, doc.ProcessInstID); err != nil {
			return nil, errcode.Newf(errcode.CodeFailedPrecondition, "failed to withdraw process instance: %v", err.Error()).WithCause(err)
		}
	}
	ok, err := s.repo.UpdateDocumentStatus(ctx, doc.TenantID, doc.ID, []string{model.StatusRunning}, model.StatusCanceled, nil)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errcode.New(errcode.CodeConflict, "document status has changed; withdrawal failed")
	}
	doc.Status = model.StatusCanceled
	return doc, nil
}

// ArchiveDoc 归档公文（仅 APPROVED 可归档）。 | ArchiveDoc archives an official document (only APPROVED can be archived).
func (s *Service) ArchiveDoc(ctx context.Context, claims *authx.Claims, id int64) (*model.Document, error) {
	doc, err := s.loadDoc(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	ok, err := s.repo.UpdateDocumentStatus(ctx, doc.TenantID, doc.ID, []string{model.StatusApproved}, model.StatusArchived, nil)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "only APPROVED documents can be archived; current status: %v", doc.Status)
	}
	doc.Status = model.StatusArchived
	return doc, nil
}

// ListDocs 分页查询公文，按数据权限过滤。 | ListDocs paginates the query of official documents and filters them according to data permissions.
func (s *Service) ListDocs(ctx context.Context, claims *authx.Claims, f repo.DocFilter) (dbx.PageResp[model.Document], error) {
	scope, err := s.resolveScope(ctx, claims)
	if err != nil {
		return dbx.PageResp[model.Document]{}, err
	}
	f.Scope = scope
	f.UserID = claims.UserID
	f.Page.Normalize()
	items, total, err := s.repo.ListDocuments(ctx, f)
	if err != nil {
		return dbx.PageResp[model.Document]{}, err
	}
	for i := range items {
		items[i].DecodeForOutput()
	}
	return dbx.NewPageResp(items, total, f.Page), nil
}

// GetDoc 返回公文详情，审批时间线与抄送从 workflow 拉取，失败降级为仅本地字段。 | GetDoc returns document details, approval timelines, and CCs pulled from workflow; failure downgraded to local fields only.
func (s *Service) GetDoc(ctx context.Context, token string, claims *authx.Claims, id int64) (*DocDetail, error) {
	doc, err := s.loadDoc(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	detail := &DocDetail{Doc: doc, Timeline: []WorkflowRecord{}, CC: []WorkflowRecord{}}
	doc.DecodeForOutput()
	if doc.ProcessInstID <= 0 {
		return detail, nil
	}
	wfDetail, err := s.wf.getInstance(ctx, token, doc.ProcessInstID)
	if err != nil {
		slog.WarnContext(ctx, "oa: 拉取公文审批时间线失败，降级为本地字段",
			"doc_id", doc.ID, "inst_id", doc.ProcessInstID, "error", err)
		detail.TimelineDegraded = true
		detail.TimelineWarning = "审批时间线获取失败，仅返回本地字段: " + err.Error()
		return detail, nil
	}
	if wfDetail.Inst != nil {
		detail.CurrentNodeKey = wfDetail.Inst.CurrentNodeKey
		detail.InstStatus = wfDetail.Inst.Status
	}
	for _, rec := range wfDetail.Records {
		detail.Timeline = append(detail.Timeline, rec)
		if rec.Action == "CC" {
			detail.CC = append(detail.CC, rec)
		}
	}
	return detail, nil
}

// loadDoc 读取公文并校验数据权限可见性。 | loadDoc reads a document and checks data permission visibility.
func (s *Service) loadDoc(ctx context.Context, claims *authx.Claims, id int64) (*model.Document, error) {
	scope, err := s.resolveScope(ctx, claims)
	if err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid document ID")
	}
	doc, err := s.repo.GetDocument(ctx, claims.CompanyID, id)
	if err != nil {
		return nil, err
	}
	if !VisibleFor(scope, claims.UserID, doc.OrgID, doc.CreatedBy) {
		return nil, errcode.New(errcode.CodePermissionDenied, "not authorized to access this document")
	}
	return doc, nil
}

// loadOwnedEditableDoc 读取本人可编辑的公文。 | loadOwnedEditableDoc reads official documents editable by self.
func (s *Service) loadOwnedEditableDoc(
	ctx context.Context,
	claims *authx.Claims,
	id int64,
) (*model.Document, error) {
	doc, err := s.loadDoc(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	if doc.CreatedBy != claims.UserID {
		return nil, errcode.New(errcode.CodePermissionDenied, "only the creator can modify this document")
	}
	if !model.IsEditable(doc.Status) {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "only DRAFT/REJECTED documents can be modified; current status: %v", doc.Status)
	}
	return doc, nil
}

// orgPath 在 claims 缺少组织路径时回查 IAM 组织树。 | orgPath falls back to checking the IAM organization tree when the organization path is missing in claims.
func (s *Service) orgPath(ctx context.Context, orgID int64) string {
	if orgID <= 0 {
		return ""
	}
	path, err := s.repo.QueryOrgPath(ctx, orgID)
	if err != nil {
		slog.WarnContext(ctx, "oa: 查询组织路径失败", "org_id", orgID, "error", err)
		return ""
	}
	return path
}

// VisibleFor 判断某个单据是否在数据权限范围内： | VisibleFor checks whether a document is within the data permission range:
// ALL/COMPANY 全量；OrgIDs 命中即可见；SELF 仅本人创建。 | ALL/COMPANY means full; OrgIDs hits for visibility; SELF only created by oneself.
func VisibleFor(scope authx.OrgFilter, userID, orgID, createdBy int64) bool {
	switch scope.Scope {
	case authx.ScopeAll, authx.ScopeCompany:
		return true
	}
	for _, id := range scope.OrgIDs {
		if id == orgID {
			return true
		}
	}
	if scope.Scope == authx.ScopeSelf && userID > 0 {
		return createdBy == userID
	}
	return false
}

// defaultForm 在未传 form_data 时构造默认表单快照。 | defaultForm constructs a default form snapshot when form_data is not provided.
func defaultForm(docNo, title, docType string) json.RawMessage {
	payload := map[string]any{
		"doc_no":   docNo,
		"title":    title,
		"doc_type": docType,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

// 编译期确保 time 使用（时间字段在 deps.go 中使用）。 | Ensure the use of time at compile time (the time field is used in deps.go).
var _ = time.Now
