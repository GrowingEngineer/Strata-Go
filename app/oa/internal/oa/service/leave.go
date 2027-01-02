package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"strings"
	"time"

	"strata/app/oa/internal/oa/model"
	"strata/app/oa/internal/oa/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// 请假天数计算口径（写死在代码与文档中，便于前后端对齐）： | Leave days calculation standard (written in code and documentation for easy front-end and back-end alignment):
//
//  1. 以本地时区日历日为基准，边界时刻为 12:00（上午 / 下午分界），不扣除非工作日。 | 1. Based on local time zone calendar days, the boundary moment is 12:00 (AM/PM divider), without deducting non-working days.
//  2. 结束时间必须晚于开始时间，否则报参数错误。 | 2. End time must be later than start time, otherwise it reports a parameter error.
//  3. 同一天内：仅覆盖上午（结束 ≤ 12:00）或仅覆盖下午（开始 ≥ 12:00）计 0.5 天； | 3. On the same day: Only covering the morning (end ≤ 12:00) or only covering the afternoon (start ≥ 12:00) counts as 0.5 day;
//     跨越 12:00 覆盖整日计 1 天。 | Covering the entire day beyond 12:00 counts as 1 day.
//  4. 跨天：起始日按开始时刻是否早于 12:00 计 1 天或 0.5 天；结束日按结束时刻是否晚于 12:00 计 1 天或 0.5 天； | 4. Across days: the start day counts 1 day or 0.5 day depending on whether the start time is earlier than 12:00; the end day counts 1 day or 0.5 day depending on whether the end time is later than 12:00;
//     中间每个自然日计 1 天。 | Each intermediate natural day counts as 1 day.
//  5. 结果保留 2 位小数，与 oa_leave.days DECIMAL(6,2) 对齐。 | 5. The result is rounded to 2 decimal places, aligned with oa_leave.days DECIMAL(6,2).
const (
	// noonHour 是上午 / 下午的分界小时。 | noonHour is the dividing hour between morning and afternoon.
	noonHour = 12
	// MaxLeaveDays 是单张请假单允许的最大天数。 | MaxLeaveDays is the maximum number of days allowed for a single leave request.
	MaxLeaveDays = 366.0
)

// CalculateDays 按上述口径计算请假天数。 | CalculateDays calculates leave days according to the above standard.
func CalculateDays(start, end time.Time) (float64, error) {
	if !end.After(start) {
		return 0, errcode.New(errcode.CodeInvalidArgument, "End time must be later than start time")
	}
	s := start.In(time.Local)
	e := end.In(time.Local)
	sDay := time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, time.Local)
	eDay := time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, time.Local)

	var days float64
	if sDay.Equal(eDay) {
		if s.Hour() >= noonHour || e.Hour() < noonHour || (e.Hour() == noonHour && e.Minute() == 0) {
			days = 0.5
		} else {
			days = 1
		}
	} else {
		firstDay := 1.0
		if s.Hour() >= noonHour {
			firstDay = 0.5
		}
		lastDay := 1.0
		if e.Hour() < noonHour || (e.Hour() == noonHour && e.Minute() == 0) {
			lastDay = 0.5
		}
		middle := 0.0
		for d := sDay.AddDate(0, 0, 1); d.Before(eDay); d = d.AddDate(0, 0, 1) {
			middle++
		}
		days = firstDay + middle + lastDay
	}
	days = math.Round(days*100) / 100
	if days > MaxLeaveDays {
		return 0, errcode.New(errcode.CodeInvalidArgument, "leave days exceed the limit of 366 days")
	}
	return days, nil
}

// CreateLeaveInput 是提交请假申请入参。 | CreateLeaveInput is the input parameter for submitting a leave request.
type CreateLeaveInput struct {
	LeaveType string    `json:"leave_type"`
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
	Reason    string    `json:"reason"`
}

// LeaveDetail 是请假单详情返回结构。 | LeaveDetail is the structure for returning leave form details.
type LeaveDetail struct {
	Leave            *model.Leave     `json:"leave"`
	Timeline         []WorkflowRecord `json:"timeline"`
	CC               []WorkflowRecord `json:"cc"`
	TimelineDegraded bool             `json:"timeline_degraded"`
	TimelineWarning  string           `json:"timeline_warning,omitempty"`
	CurrentNodeKey   string           `json:"current_node_key,omitempty"`
	InstStatus       string           `json:"inst_status,omitempty"`
}

// LeaveStats 是请假统计返回结构。 | LeaveStats is the return structure for leave statistics.
type LeaveStats struct {
	TotalCount int64             `json:"total_count"`
	TotalDays  float64           `json:"total_days"`
	ByStatus   []repo.StatusStat `json:"by_status"`
	ByMonth    []repo.MonthStat  `json:"by_month"`
}

// CreateLeave 提交请假申请：校验类型、计算天数、取号落库。 | CreateLeave submits a leave application: validates type, calculates days, generates number, and stores in database.
func (s *Service) CreateLeave(
	ctx context.Context,
	token string,
	claims *authx.Claims,
	in CreateLeaveInput,
) (*model.Leave, error) {
	if claims == nil || claims.UserID <= 0 || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	leaveType := strings.TrimSpace(in.LeaveType)
	if leaveType == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "leave type cannot be empty")
	}
	if err := s.validateLeaveType(ctx, token, leaveType); err != nil {
		return nil, err
	}
	days, err := CalculateDays(in.StartTime, in.EndTime)
	if err != nil {
		return nil, err
	}
	if len([]rune(in.Reason)) > 500 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "leave reason must not exceed 500 characters")
	}
	serial, err := s.bd.nextSerial(ctx, token, model.SerialBizLeave)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeUnavailable, "failed to allocate leave request number: %v", err.Error()).WithCause(err)
	}
	id, err := idgen.NextID()
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to generate leave request ID: %v", err.Error())
	}
	orgPath := claims.OrgPath
	if orgPath == "" {
		orgPath = s.orgPath(ctx, claims.OrgID)
	}
	leave := &model.Leave{
		ID:          id,
		TenantID:    claims.CompanyID,
		OrgID:       claims.OrgID,
		OrgPath:     orgPath,
		BillNo:      serial.Serial,
		ApplicantID: claims.UserID,
		LeaveType:   leaveType,
		StartTime:   in.StartTime,
		EndTime:     in.EndTime,
		Days:        days,
		Reason:      in.Reason,
		Status:      model.StatusDraft,
		CreatedBy:   claims.UserID,
	}
	if err := s.repo.CreateLeave(ctx, leave); err != nil {
		return nil, err
	}
	return leave, nil
}

// validateLeaveType 校验请假类型：字典可取时必须命中，取不到时允许直传。 | validateLeaveType Validate leave type: must match when a dictionary value is available, allowed to submit directly when unavailable.
func (s *Service) validateLeaveType(ctx context.Context, token, leaveType string) error {
	items, err := s.bd.dictItems(ctx, token, model.DictCodeLeaveType)
	if err != nil {
		slog.WarnContext(ctx, "oa: 获取请假类型字典失败，按直传处理",
			"dict", model.DictCodeLeaveType, "error", err)
		return nil
	}
	if len(items) == 0 {
		return nil
	}
	for _, item := range items {
		if item.ItemValue == leaveType {
			return nil
		}
	}
	return errcode.Newf(errcode.CodeInvalidArgument, "leave type is not in dictionary leave_type: %v", leaveType)
}

// SubmitLeave 提交请假审批。 | SubmitLeave submits leave approval.
func (s *Service) SubmitLeave(
	ctx context.Context,
	token string,
	claims *authx.Claims,
	id int64,
	in SubmitInput,
) (*model.Leave, error) {
	leave, err := s.loadOwnedEditableLeave(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	procCode := strings.TrimSpace(in.ProcessCode)
	if procCode == "" {
		procCode = s.opts.ProcCodeLeave
	}
	formData := in.FormData
	if len(formData) == 0 {
		formData = defaultLeaveForm(leave)
	}
	detail, err := s.wf.startInstance(ctx, token, StartInstInput{
		ProcKey:     procCode,
		BizType:     model.BizTypeLeave,
		BusinessKey: leave.BillNo,
		BizTitle:    leave.LeaveType + " " + leave.StartTime.Format("2006-01-02") + " 请假",
		FormData:    formData,
		Vars:        in.Vars,
	})
	if err != nil {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "failed to initiate leave approval: %v", err.Error()).WithCause(err)
	}
	instID := detail.Inst.ID
	ok, err := s.repo.UpdateLeaveStatus(ctx, leave.TenantID, leave.ID, model.EditableStatuses(), model.StatusRunning, &instID, nil)
	if err != nil {
		return nil, err
	}
	if !ok {
		if cerr := s.wf.cancelInstance(ctx, token, instID); cerr != nil {
			slog.WarnContext(ctx, "oa: 撤销孤儿流程实例失败", "inst_id", instID, "error", cerr)
		}
		return nil, errcode.New(errcode.CodeConflict, "leave request status has changed; cannot submit for approval")
	}
	leave.Status = model.StatusRunning
	leave.ProcessInstID = instID
	return leave, nil
}

// CancelLeave 撤销请假申请。 | CancelLeave cancels a leave application.
func (s *Service) CancelLeave(ctx context.Context, token string, claims *authx.Claims, id int64) (*model.Leave, error) {
	leave, err := s.loadLeave(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	switch leave.Status {
	case model.StatusRunning, model.StatusDraft:
	default:
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "only DRAFT/RUNNING documents can be revoked; current status: %v", leave.Status)
	}
	if leave.CreatedBy != claims.UserID && leave.ApplicantID != claims.UserID {
		return nil, errcode.New(errcode.CodePermissionDenied, "only the applicant can revoke")
	}
	if leave.ProcessInstID > 0 {
		if err := s.wf.cancelInstance(ctx, token, leave.ProcessInstID); err != nil {
			return nil, errcode.Newf(errcode.CodeFailedPrecondition, "failed to revoke process instance: %v", err.Error()).WithCause(err)
		}
	}
	from := []string{model.StatusRunning, model.StatusDraft}
	ok, err := s.repo.UpdateLeaveStatus(ctx, leave.TenantID, leave.ID, from, model.StatusCanceled, nil, nil)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errcode.New(errcode.CodeConflict, "leave request status has changed; revocation failed")
	}
	leave.Status = model.StatusCanceled
	return leave, nil
}

// ListLeaves 分页查询请假单，按数据权限过滤。 | ListLeaves paginates and queries leave applications, filtered by data permissions.
func (s *Service) ListLeaves(ctx context.Context, claims *authx.Claims, f repo.LeaveFilter) (dbx.PageResp[model.Leave], error) {
	scope, err := s.resolveScope(ctx, claims)
	if err != nil {
		return dbx.PageResp[model.Leave]{}, err
	}
	f.Scope = scope
	f.UserID = claims.UserID
	f.Page.Normalize()
	items, total, err := s.repo.ListLeaves(ctx, f)
	if err != nil {
		return dbx.PageResp[model.Leave]{}, err
	}
	return dbx.NewPageResp(items, total, f.Page), nil
}

// GetLeave 返回请假单详情，审批时间线与抄送失败时降级。 | GetLeave returns leave request details, approval timeline, and downgrades when copy fails.
func (s *Service) GetLeave(ctx context.Context, token string, claims *authx.Claims, id int64) (*LeaveDetail, error) {
	leave, err := s.loadLeave(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	detail := &LeaveDetail{Leave: leave, Timeline: []WorkflowRecord{}, CC: []WorkflowRecord{}}
	if leave.ProcessInstID <= 0 {
		return detail, nil
	}
	wfDetail, err := s.wf.getInstance(ctx, token, leave.ProcessInstID)
	if err != nil {
		slog.WarnContext(ctx, "oa: 拉取请假审批时间线失败，降级为本地字段",
			"leave_id", leave.ID, "inst_id", leave.ProcessInstID, "error", err)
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

// Stats 返回请假统计：按状态与按月的单据数与天数。 | Stats returns leave statistics: number of documents and days by status and month.
func (s *Service) Stats(ctx context.Context, claims *authx.Claims, f repo.LeaveFilter) (*LeaveStats, error) {
	scope, err := s.resolveScope(ctx, claims)
	if err != nil {
		return nil, err
	}
	f.Scope = scope
	f.UserID = claims.UserID
	byStatus, byMonth, err := s.repo.LeaveStats(ctx, f)
	if err != nil {
		return nil, err
	}
	stats := &LeaveStats{ByStatus: byStatus, ByMonth: byMonth}
	for _, item := range byStatus {
		stats.TotalCount += item.Count
	}
	for _, item := range byMonth {
		stats.TotalDays += item.Days
	}
	stats.TotalDays = math.Round(stats.TotalDays*100) / 100
	return stats, nil
}

// loadLeave 读取请假单并校验数据权限可见性。 | loadLeave reads a leave request and checks data permission visibility.
func (s *Service) loadLeave(ctx context.Context, claims *authx.Claims, id int64) (*model.Leave, error) {
	scope, err := s.resolveScope(ctx, claims)
	if err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid leave request ID")
	}
	leave, err := s.repo.GetLeave(ctx, claims.CompanyID, id)
	if err != nil {
		return nil, err
	}
	if !VisibleFor(scope, claims.UserID, leave.OrgID, leave.CreatedBy) {
		return nil, errcode.New(errcode.CodePermissionDenied, "not authorized to access this leave request")
	}
	return leave, nil
}

// loadOwnedEditableLeave 读取本人可提交的请假单。 | loadOwnedEditableLeave reads leave applications that self can submit.
func (s *Service) loadOwnedEditableLeave(
	ctx context.Context,
	claims *authx.Claims,
	id int64,
) (*model.Leave, error) {
	leave, err := s.loadLeave(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	if leave.ApplicantID != claims.UserID {
		return nil, errcode.New(errcode.CodePermissionDenied, "only the applicant can submit this leave request")
	}
	if !model.IsEditable(leave.Status) {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "only DRAFT/REJECTED documents can be submitted; current status: %v", leave.Status)
	}
	return leave, nil
}

// defaultLeaveForm 在未传 form_data 时构造默认表单快照。 | defaultLeaveForm constructs a default form snapshot when form_data is not passed.
func defaultLeaveForm(leave *model.Leave) json.RawMessage {
	payload := map[string]any{
		"bill_no":    leave.BillNo,
		"leave_type": leave.LeaveType,
		"start_time": leave.StartTime.Format(time.RFC3339),
		"end_time":   leave.EndTime.Format(time.RFC3339),
		"days":       leave.Days,
		"reason":     leave.Reason,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}
