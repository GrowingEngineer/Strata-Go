// Package model 定义 biz_operation 经营服务的领域模型、状态常量与纯计算口径。 | Package model defines the domain model, status constants, and pure calculation metrics for the biz_operation service.
//
// 金额与比率一律使用 pkg/decimals.Amount（JSON 以字符串传输），严禁 float64。 | Amounts and rates always use pkg/decimals.Amount (transmitted as strings in JSON), float64 is strictly prohibited.
package model

import (
	"encoding/json"
	"time"

	"platform/pkg/decimals"
)

// 项目状态。 | Project status.
const (
	ProjectStatusDraft     = "DRAFT"     // 草稿：可自由修改 | Draft: can be modified freely
	ProjectStatusRunning   = "RUNNING"   // 执行中：已登记成本或已更新进度 | In Progress: Costs registered or progress updated
	ProjectStatusCompleted = "COMPLETED" // 已完工：进度 100 | Completed: Progress 100
	ProjectStatusClosed    = "CLOSED"    // 已关闭：不再允许修改与登记成本 | Closed: No longer allow modification and recording of costs
)

// 合同状态。 | Contract status.
const (
	ContractStatusDraft     = "DRAFT"     // 草稿 | Draft
	ContractStatusRunning   = "RUNNING"   // 审批中 | Under review
	ContractStatusApproved  = "APPROVED"  // 审批通过 | Approval passed
	ContractStatusRejected  = "REJECTED"  // 审批驳回 | Approval rejection
	ContractStatusCanceled  = "CANCELED"  // 已撤回 | Withdrawn
	ContractStatusCompleted = "COMPLETED" // 已收满款 | Full payment received
)

// 流程与业务类型。 | Process and business type.
const (
	// BizTypeContract 是合同审批在 workflow 的事件业务类型。 | BizTypeContract is the business type for contract approval events in the workflow.
	BizTypeContract = "CONTRACT"
	// BizTypeProject 是项目在 workflow 的事件业务类型（本期未接入审批，仅用于事件路由）。 | BizTypeProject is the event business type of the project in workflow (not connected to approval this period, only for event routing).
	BizTypeProject = "PROJECT"
	// DefaultProcCodeContract 是合同审批默认流程编码。 | DefaultProcCodeContract is the default process code for contract approval.
	DefaultProcCodeContract = "op_contract"
)

// 经营数据来源。 | Source of business data.
const (
	SourceManual = "MANUAL"
	SourceImport = "IMPORT"
	SourceEvent  = "EVENT"
)

// CostCeilingPercent 是实际成本相对预算的上限百分比（120%）。 | CostCeilingPercent is the upper percentage of actual cost relative to budget (120%).
const CostCeilingPercent = 120

// ProgressMax 是项目进度上限（百分比）。 | ProgressMax is the upper limit of project progress (percentage).
const ProgressMax = 100

// MaxPageSize 是列表单页上限。 | MaxPageSize is the maximum number of items per page in a list.
const MaxPageSize = 200

// ceilingRatio 是成本上限系数，避免每次计算重复解析字符串。 | ceilingRatio is the cost ceiling coefficient to avoid repeated parsing of strings each time.
var ceilingRatio = decimals.MustFromString("1.2")

// hundred 是百分比换算用的常量 100。 | hundred is the constant 100 used for percentage conversion.
var hundred = decimals.FromInt(ProgressMax)

// Project 是经营项目。 | Project is a business project.
type Project struct {
	ID              int64           `json:"id"`
	TenantID        int64           `json:"-"`
	OrgID           int64           `json:"org_id"`
	OrgPath         string          `json:"org_path"`
	ProjectNo       string          `json:"project_no"`
	Name            string          `json:"name"`
	ManagerID       *int64          `json:"manager_id"`
	BudgetAmount    decimals.Amount `json:"budget_amount"`
	ActualCost      decimals.Amount `json:"actual_cost"`
	Progress        decimals.Amount `json:"progress"`
	StartDate       Date            `json:"start_date"`
	EndDate         Date            `json:"end_date"`
	Status          string          `json:"status"`
	FinanceSyncFlag int             `json:"finance_sync_flag"`
	CreateTime      time.Time       `json:"create_time"`
	UpdateTime      time.Time       `json:"update_time"`
}

// CostCeiling 返回项目实际成本上限（预算 × 120%，保留 2 位小数）。 | CostCeiling returns the actual cost ceiling of the project (budget × 120%, rounded to 2 decimal places).
func CostCeiling(budget decimals.Amount) decimals.Amount {
	return budget.Mul(ceilingRatio).Round(2)
}

// GrossProfit 返回项目毛利（预算 − 实际成本）。 | GrossProfit Returns project gross profit (budget − actual cost).
func GrossProfit(budget, actual decimals.Amount) decimals.Amount {
	return budget.Sub(actual)
}

// PercentOf 返回 numerator/denominator 的百分比（保留 2 位小数）。 | PercentOf Returns the percentage of numerator/denominator (rounded to 2 decimal places).
// 分母为 0 时返回 0，避免除零。 | Returns 0 when denominator is 0 to avoid division by zero.
func PercentOf(numerator, denominator decimals.Amount) decimals.Amount {
	if denominator.IsZero() {
		return decimals.Zero()
	}
	percent, err := numerator.Mul(hundred).Div(denominator)
	if err != nil {
		return decimals.Zero()
	}
	return percent.Round(2)
}

// ProgressValid 判断进度是否落在 0~100。 | ProgressValid checks whether the progress falls within 0~100.
func ProgressValid(progress decimals.Amount) bool {
	return !progress.IsNegative() && progress.Cmp(hundred) <= 0
}

// Achievement 计算目标达成情况：达成率 = 实际值 / 目标值 × 100%，差额 = 实际值 − 目标值。 | Achievement Calculates target achievement: achievement rate = actual value / target value × 100%, difference = actual value − target value.
func Achievement(target, actual decimals.Amount) (rate decimals.Amount, diff decimals.Amount, achieved bool) {
	return PercentOf(actual, target), actual.Sub(target), actual.Cmp(target) >= 0
}

// Contract 是经营合同。 | Contract is an operational contract.
type Contract struct {
	ID              int64           `json:"id"`
	TenantID        int64           `json:"-"`
	OrgID           int64           `json:"org_id"`
	OrgPath         string          `json:"org_path"`
	ContractNo      string          `json:"contract_no"`
	Name            string          `json:"name"`
	ContractType    string          `json:"contract_type"`
	PartyName       string          `json:"party_name"`
	Amount          decimals.Amount `json:"amount"`
	SignDate        Date            `json:"sign_date"`
	OwnerID         *int64          `json:"owner_id"`
	Status          string          `json:"status"`
	ProcessInstID   *int64          `json:"process_inst_id"`
	ReceivedAmount  decimals.Amount `json:"received_amount"`
	FinanceSyncFlag int             `json:"finance_sync_flag"`
	CreateTime      time.Time       `json:"create_time"`
	UpdateTime      time.Time       `json:"update_time"`
}

// UnreceivedAmount 返回合同未收金额（合同金额 − 已收金额）。 | UnreceivedAmount Returns the unreceived amount of a contract (contract amount − amount received).
func UnreceivedAmount(amount, received decimals.Amount) decimals.Amount {
	diff := amount.Sub(received)
	if diff.IsNegative() {
		// 收款登记已禁止超过合同金额，此处为防御性下限保护。 | Payment registration has been prohibited from exceeding the contract amount; this is a defensive lower limit protection.
		return decimals.Amount{}
	}
	return diff
}

// EditableContractStatus 判断合同是否处于可编辑状态。 | EditableContractStatus Determines if a contract is in an editable status.
func EditableContractStatus(status string) bool {
	return status == ContractStatusDraft || status == ContractStatusRejected
}

// Target 是年度经营目标。 | Target is an annual business target.
type Target struct {
	ID          int64           `json:"id"`
	TenantID    int64           `json:"-"`
	OrgID       int64           `json:"org_id"`
	Year        int             `json:"year"`
	MetricCode  string          `json:"metric_code"`
	TargetValue decimals.Amount `json:"target_value"`
	CreateTime  time.Time       `json:"create_time"`
}

// BizData 是经营数据台账记录。 | BizData is a business data ledger record.
type BizData struct {
	ID         int64           `json:"id"`
	TenantID   int64           `json:"-"`
	OrgID      int64           `json:"org_id"`
	MetricCode string          `json:"metric_code"`
	BizDate    Date            `json:"biz_date"`
	Value      decimals.Amount `json:"value"`
	Source     string          `json:"source"`
	DimJSON    json.RawMessage `json:"dim_json,omitempty"`
	CreateTime time.Time       `json:"create_time"`
}

// MetricAggregate 是按指标聚合后的结果。 | MetricAggregate is the result aggregated by metrics.
type MetricAggregate struct {
	MetricCode string          `json:"metric_code"`
	Sum        decimals.Amount `json:"sum"`
	Avg        decimals.Amount `json:"avg"`
	Count      int64           `json:"count"`
}

// AchievementItem 是单个目标的达成情况。 | AchievementItem Achievement of a single target.
type AchievementItem struct {
	TargetID    int64           `json:"target_id"`
	OrgID       int64           `json:"org_id"`
	Year        int             `json:"year"`
	MetricCode  string          `json:"metric_code"`
	TargetValue decimals.Amount `json:"target_value"`
	ActualValue decimals.Amount `json:"actual_value"`
	Diff        decimals.Amount `json:"diff"`
	Rate        decimals.Amount `json:"rate"`
	Achieved    bool            `json:"achieved"`
}

// AchievementSummary 是目标达成汇总。 | AchievementSummary is the summary of target achievement.
type AchievementSummary struct {
	Year          int               `json:"year"`
	Month         int               `json:"month"`
	StartDate     Date              `json:"start_date"`
	EndDate       Date              `json:"end_date"`
	TargetTotal   decimals.Amount   `json:"target_total"`
	ActualTotal   decimals.Amount   `json:"actual_total"`
	Rate          decimals.Amount   `json:"rate"`
	Items         []AchievementItem `json:"items"`
	Count         int               `json:"count"`
	AchievedCount int               `json:"achieved_count"`
}
