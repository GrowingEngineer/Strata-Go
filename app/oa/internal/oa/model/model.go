package model

import (
	"encoding/json"
	"strings"
	"time"
)

// 单据状态口径：与 workflow 实例状态保持一致，另加公文专用归档态 ARCHIVED。 | Document status standard: consistent with workflow instance status, with an additional official document-specific archived status ARCHIVED.
const (
	StatusDraft    = "DRAFT"    // 草稿：尚未提交审批 | Draft: Not yet submitted for approval
	StatusRunning  = "RUNNING"  // 审批中 | Under review
	StatusApproved = "APPROVED" // 审批通过 | Approval passed
	StatusRejected = "REJECTED" // 审批驳回 | Approval rejection
	StatusCanceled = "CANCELED" // 已撤销 | Revoked
	StatusArchived = "ARCHIVED" // 已归档（仅公文，且必须先是 APPROVED） | Archived (official documents only, and must be APPROVED first)
)

// 业务类型与外部依赖常量。 | Business types and external dependency constants.
const (
	// BizTypeDoc 是公文发起流程时传给 workflow 的 biz_type。 | BizTypeDoc is the biz_type passed to workflow when initiating an official document process.
	BizTypeDoc = "oa_doc"
	// BizTypeLeave 是请假发起流程时传给 workflow 的 biz_type。 | BizTypeLeave is the biz_type passed to the workflow when initiating a leave request process.
	BizTypeLeave = "oa_leave"

	// SerialBizDoc 是公文取号业务类型（basedata）。 | SerialBizDoc is the document numbering service type (basedata).
	SerialBizDoc = "OA_DOC"
	// SerialBizLeave 是请假取号业务类型（basedata）。 | SerialBizLeave is the leave business type (basedata).
	SerialBizLeave = "OA_LEAVE"

	// DefaultProcCodeDoc 是公文默认流程定义编码。 | DefaultProcCodeDoc is the default process definition code for official documents.
	DefaultProcCodeDoc = "oa_doc"
	// DefaultProcCodeLeave 是请假默认流程定义编码。 | DefaultProcCodeLeave is the default process definition code for leave requests.
	DefaultProcCodeLeave = "oa_leave"

	// DictCodeLeaveType 是请假类型字典编码。 | DictCodeLeaveType is the dictionary encoding for leave requests.
	DictCodeLeaveType = "leave_type"

	// UrgencyNormal 是默认紧急程度。 | UrgencyNormal is the default urgency level.
	UrgencyNormal = "NORMAL"
)

// 公文类型合法取值：IN 收文、OUT 发文、REPORT 签报。 | Valid document types: IN (incoming), OUT (outgoing), REPORT (submitted report).
var docTypes = map[string]struct{}{
	"IN": {}, "OUT": {}, "REPORT": {},
}

// IsValidDocType 判断公文类型是否合法。 | IsValidDocType determines whether the document type is valid.
func IsValidDocType(v string) bool {
	_, ok := docTypes[strings.ToUpper(strings.TrimSpace(v))]
	return ok
}

// NormalizeDocType 归一化公文类型。 | NormalizeDocType Normalizes the type of official document.
func NormalizeDocType(v string) string { return strings.ToUpper(strings.TrimSpace(v)) }

// IsEditable 判断单据状态是否允许修改内容（草稿或被驳回）。 | IsEditable determines whether the document status allows content modification (draft or rejected).
func IsEditable(status string) bool {
	return status == StatusDraft || status == StatusRejected
}

// EditableStatuses 返回允许修改/提交审批的状态集合。 | EditableStatuses returns the set of statuses allowed for edit/approval submission.
func EditableStatuses() []string { return []string{StatusDraft, StatusRejected} }

// IsTerminal 判断状态是否为终态。 | IsTerminal determines whether the state is a terminal state.
func IsTerminal(status string) bool {
	switch status {
	case StatusApproved, StatusRejected, StatusCanceled, StatusArchived:
		return true
	default:
		return false
	}
}

// Document 对应表 oa_document。附件不入独立列，统一写入 content 列的 JSON 结构。 | Document corresponds to table oa_document. Attachments are not placed in independent columns; the JSON structure of the content column is written uniformly.
type Document struct {
	ID       int64  `json:"id"`
	TenantID int64  `json:"tenant_id"`
	OrgID    int64  `json:"org_id"`
	OrgPath  string `json:"org_path"`
	DocNo    string `json:"doc_no"`
	DocType  string `json:"doc_type"`
	Title    string `json:"title"`
	// Content 是 content 列原文（JSON），不直接对外输出。 | Content is the original text in the content column (JSON), not directly exposed externally.
	Content string `json:"-"`
	// ContentText 是解码后的正文文本，对外输出为 content 字段。 | ContentText is the decoded body text, output externally as the content field.
	ContentText string `json:"content"`
	// Attachments 是解码后的附件 file_id 数组。 | Attachments are the array of file_ids of decoded attachments.
	Attachments   []int64   `json:"attachments"`
	Urgency       string    `json:"urgency"`
	Status        string    `json:"status"`
	ProcessInstID int64     `json:"process_inst_id"`
	CreatedBy     int64     `json:"created_by"`
	CreateTime    time.Time `json:"create_time"`
	UpdateTime    time.Time `json:"update_time"`
}

// DecodeForOutput 把 content 列解码为对外的 content/attachments 字段。 | DecodeForOutput decodes the content column into an external content/attachments field.
func (d *Document) DecodeForOutput() {
	payload := DecodeContent(d.Content)
	d.ContentText = payload.Text
	d.Attachments = payload.Attachments
}

// Leave 对应表 oa_leave。 | Leave corresponds to the oa_leave table.
type Leave struct {
	ID            int64      `json:"id"`
	TenantID      int64      `json:"tenant_id"`
	OrgID         int64      `json:"org_id"`
	OrgPath       string     `json:"org_path"`
	BillNo        string     `json:"bill_no"`
	ApplicantID   int64      `json:"applicant_id"`
	LeaveType     string     `json:"leave_type"`
	StartTime     time.Time  `json:"start_time"`
	EndTime       time.Time  `json:"end_time"`
	Days          float64    `json:"days"`
	Reason        string     `json:"reason"`
	Status        string     `json:"status"`
	ProcessInstID int64      `json:"process_inst_id"`
	ApproveTime   *time.Time `json:"approve_time"`
	CreatedBy     int64      `json:"created_by"`
	CreateTime    time.Time  `json:"create_time"`
	UpdateTime    time.Time  `json:"update_time"`
}

// ContentPayload 是 content 列的 JSON 结构：正文文本 + 附件 file_id 数组。 | ContentPayload is the JSON structure of the content column: body text and attachment file_id array.
//
// oa_document 表没有独立附件列，因此公文附件以该结构内嵌在 content 列中， | The oa_document table does not have a separate column for attachments, so official document attachments are embedded within the content column in this structure.
// 由 OA 服务负责编解码，详情接口原样返回 attachments 供前端调 file 服务下载。 | The OA service handles encoding and decoding, and the detailed interface returns attachments as is for frontend file service download.
type ContentPayload struct {
	Text        string  `json:"text"`
	Attachments []int64 `json:"attachments"`
}

// EncodeContent 把正文与附件编码为 content 列存储的 JSON 字符串。 | EncodeContent encodes the body and attachments into a JSON string stored in the content column.
func EncodeContent(text string, attachments []int64) string {
	if attachments == nil {
		attachments = []int64{}
	}
	payload, err := json.Marshal(ContentPayload{Text: text, Attachments: attachments})
	if err != nil {
		// 纯字符串序列化不会失败，保底返回原文，避免丢正文。 | Pure string serialization will not fail; if needed, it returns the original text to avoid losing content.
		return text
	}
	return string(payload)
}

// DecodeContent 解析 content 列：兼容历史纯文本（非 JSON）记录。 | DecodeContent parses the content column: compatible with historical plain text (non-JSON) records.
func DecodeContent(raw string) ContentPayload {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ContentPayload{Attachments: []int64{}}
	}
	payload := ContentPayload{}
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return ContentPayload{Text: raw, Attachments: []int64{}}
	}
	if payload.Attachments == nil {
		payload.Attachments = []int64{}
	}
	return payload
}
