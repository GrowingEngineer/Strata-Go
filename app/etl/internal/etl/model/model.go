// Package model 定义 ETL 服务的领域模型与校验规则。 | The package model defines the domain model and validation rules for the ETL service.
//
// 口径约定： | Scope conventions:
//   - 任务定义只保存结构化的源表与列名，不含任意 SQL 文本，服务端按白名单校验后拼装只读 SQL； | - Task definitions only save structured source tables and column names, without any SQL text; the server assembles read-only SQL after validating against a whitelist.
//   - 数值一律按 decimals.Amount 语义传递，源端以字符串读取，避免浮点精度丢失； | - Values are always passed according to decimals.Amount semantics, read as strings from the source to avoid floating-point precision loss;
//   - 增量水位保存在 ClickHouse bi.etl_watermark，运行日志保存在 bi.etl_run_log。 | - Incremental watermarks are stored in ClickHouse bi.etl_watermark, run logs are stored in bi.etl_run_log.
package model

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// 内置任务编码，与业务库既有表一一对应。 | Built-in task codes correspond one-to-one with existing tables in the business library.
const (
	JobFinanceExpense    = "finance.expense"
	JobFinancePayment    = "finance.payment"
	JobOperationContract = "operation.contract"
	JobOperationBizData  = "operation.bizdata"
)

// 业务域取值。 | Business domain value.
const (
	DomainOA  = "OA"
	DomainFIN = "FIN"
	DomainOP  = "OP"
)

// 运行状态取值。 | Running status values.
const (
	RunStatusSuccess = "SUCCESS"
	RunStatusFailed  = "FAILED"
	RunStatusRunning = "RUNNING"
)

// 抽取相关默认参数。 | Extract related default parameters.
const (
	DefaultBatchSize   = 1000
	MaxBatchSize       = 5000
	DefaultIntervalSec = 60
	DefaultWindowDays  = 1
	DateLayout         = "2006-01-02"
	DateTimeLayout     = "2006-01-02 15:04:05"
)

// Table 是允许作为抽取来源的白名单表（库.表）。 | Table is a whitelist table (library) allowed as the extraction source (library. table).
var allowedTables = map[string]bool{
	"biz_finance.fin_expense":   true,
	"biz_finance.fin_payment":   true,
	"biz_operation.op_contract": true,
	"biz_operation.op_biz_data": true,
}

// IsAllowedTable 判断源表是否在抽取白名单内。 | IsAllowedTable determines whether the source table is in the extraction whitelist.
func IsAllowedTable(table string) bool { return allowedTables[table] }

var (
	columnPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	codePattern   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.\-]{1,63}$`)
)

// Job 是抽取任务定义。 | Job is the definition of an extraction task.
type Job struct {
	ID            int64     `json:"id"`
	TenantID      int64     `json:"tenant_id"`
	JobCode       string    `json:"job_code"`
	Name          string    `json:"name"`
	SourceTable   string    `json:"source_table"`
	IDColumn      string    `json:"id_column"`
	ValueColumn   string    `json:"value_column"`
	DateColumn    string    `json:"date_column"`
	OrgColumn     string    `json:"org_column"`
	StatusColumn  string    `json:"status_column,omitempty"`
	StatusValue   string    `json:"status_value,omitempty"`
	DeletedColumn string    `json:"deleted_column,omitempty"`
	DimColumn     string    `json:"dim_column,omitempty"`
	MetricColumn  string    `json:"metric_column,omitempty"`
	MetricCode    string    `json:"metric_code,omitempty"`
	Domain        string    `json:"domain"`
	BatchSize     int       `json:"batch_size"`
	Enabled       bool      `json:"enabled"`
	CreateTime    time.Time `json:"create_time"`
	UpdateTime    time.Time `json:"update_time"`
}

// JobInput 是创建/更新任务的入参。 | JobInput is the input parameter for creating/updating tasks.
type JobInput struct {
	JobCode       string `json:"job_code"`
	Name          string `json:"name"`
	SourceTable   string `json:"source_table"`
	IDColumn      string `json:"id_column"`
	ValueColumn   string `json:"value_column"`
	DateColumn    string `json:"date_column"`
	OrgColumn     string `json:"org_column"`
	StatusColumn  string `json:"status_column"`
	StatusValue   string `json:"status_value"`
	DeletedColumn string `json:"deleted_column"`
	DimColumn     string `json:"dim_column"`
	MetricColumn  string `json:"metric_column"`
	MetricCode    string `json:"metric_code"`
	Domain        string `json:"domain"`
	BatchSize     int    `json:"batch_size"`
	Enabled       *bool  `json:"enabled"`
}

// Validate 校验任务定义并补齐默认值。 | Validate validates the task definition and completes the default values.
func (in *JobInput) Validate() error {
	in.JobCode = strings.TrimSpace(in.JobCode)
	in.Name = strings.TrimSpace(in.Name)
	in.SourceTable = strings.TrimSpace(in.SourceTable)
	in.Domain = strings.ToUpper(strings.TrimSpace(in.Domain))
	in.MetricCode = strings.TrimSpace(in.MetricCode)
	in.MetricColumn = strings.TrimSpace(in.MetricColumn)
	if in.JobCode == "" {
		return errors.New("job_code 不能为空")
	}
	if !codePattern.MatchString(in.JobCode) {
		return errors.New("job_code 只允许字母、数字、下划线、点与短横线，长度 2-64")
	}
	if in.Name == "" {
		return fmt.Errorf("任务 %s 缺少 name", in.JobCode)
	}
	if !allowedTables[in.SourceTable] {
		return fmt.Errorf("source_table 不在白名单内：%s", in.SourceTable)
	}
	if in.IDColumn == "" {
		in.IDColumn = "id"
	}
	if in.OrgColumn == "" {
		in.OrgColumn = "org_id"
	}
	for label, col := range map[string]string{
		"id_column":      in.IDColumn,
		"value_column":   in.ValueColumn,
		"date_column":    in.DateColumn,
		"org_column":     in.OrgColumn,
		"status_column":  in.StatusColumn,
		"deleted_column": in.DeletedColumn,
		"dim_column":     in.DimColumn,
		"metric_column":  in.MetricColumn,
	} {
		if col == "" {
			continue
		}
		if !columnPattern.MatchString(col) {
			return fmt.Errorf("%s 不是合法列名：%s", label, col)
		}
	}
	if in.ValueColumn == "" {
		return errors.New("value_column 不能为空")
	}
	if in.DateColumn == "" {
		return errors.New("date_column 不能为空")
	}
	if in.MetricColumn == "" && in.MetricCode == "" {
		return errors.New("metric_column 与 metric_code 至少填写一项")
	}
	if in.MetricColumn != "" && in.MetricCode != "" {
		return errors.New("metric_column（源表透传）与 metric_code（固定指标）不能同时填写")
	}
	if in.MetricCode != "" && !codePattern.MatchString(in.MetricCode) {
		return fmt.Errorf("metric_code 只允许字母、数字、下划线、点与短横线，长度 2-64：%s", in.MetricCode)
	}
	switch in.Domain {
	case "":
		in.Domain = DomainOP
	case DomainOA, DomainFIN, DomainOP:
	default:
		return fmt.Errorf("domain 只允许 OA/FIN/OP：%s", in.Domain)
	}
	if in.StatusColumn == "" {
		in.StatusColumn = ""
		in.StatusValue = ""
	} else if strings.TrimSpace(in.StatusValue) == "" {
		return errors.New("填写 status_column 时必须同时给出 status_value")
	}
	if in.BatchSize <= 0 {
		in.BatchSize = DefaultBatchSize
	}
	if in.BatchSize > MaxBatchSize {
		return fmt.Errorf("batch_size 不能超过 %d", MaxBatchSize)
	}
	return nil
}

// BuiltinJobs 返回 4 个内置抽取任务定义，启动时幂等写入 MySQL 供列表查询。 | BuiltinJobs returns 4 built-in extraction task definitions, idempotently writing them to MySQL at startup for list queries.
func BuiltinJobs() []JobInput {
	enabled := true
	return []JobInput{
		{
			JobCode:       JobFinanceExpense,
			Name:          "报销单金额抽取",
			SourceTable:   "biz_finance.fin_expense",
			ValueColumn:   "total_amount",
			DateColumn:    "create_time",
			StatusColumn:  "status",
			StatusValue:   "APPROVED",
			DeletedColumn: "deleted",
			MetricCode:    "finance_expense_amount",
			Domain:        DomainFIN,
			Enabled:       &enabled,
		},
		{
			JobCode:      JobFinancePayment,
			Name:         "付款单金额抽取",
			SourceTable:  "biz_finance.fin_payment",
			ValueColumn:  "amount",
			DateColumn:   "create_time",
			StatusColumn: "status",
			StatusValue:  "PAID",
			MetricCode:   "finance_payment_amount",
			Domain:       DomainFIN,
			Enabled:      &enabled,
		},
		{
			JobCode:       JobOperationContract,
			Name:          "合同金额抽取",
			SourceTable:   "biz_operation.op_contract",
			ValueColumn:   "amount",
			DateColumn:    "create_time",
			StatusColumn:  "status",
			StatusValue:   "APPROVED",
			DeletedColumn: "deleted",
			MetricCode:    "operation_contract_amount",
			Domain:        DomainOP,
			Enabled:       &enabled,
		},
		{
			JobCode:      JobOperationBizData,
			Name:         "经营数据抽取",
			SourceTable:  "biz_operation.op_biz_data",
			ValueColumn:  "value",
			DateColumn:   "biz_date",
			DimColumn:    "dim_json",
			MetricColumn: "metric_code",
			Domain:       DomainOP,
			Enabled:      &enabled,
		},
	}
}

// Detail 是待写入 ClickHouse bi_detail 的明细行。 | Detail is a detail row to be written into ClickHouse bi_detail.
type Detail struct {
	TenantID int64
	OrgID    int64
	Domain   string
	Metric   string
	BizDate  time.Time
	Value    string
	DimJSON  string
	SrcTable string
	SrcID    string
	ETLTime  time.Time
}

// RunResult 是一次任务运行的统计结果。 | RunResult is the statistics of a task run.
type RunResult struct {
	JobCode     string    `json:"job_code"`
	RunID       string    `json:"run_id"`
	Status      string    `json:"status"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	RowsRead    int64     `json:"rows_read"`
	RowsWritten int64     `json:"rows_written"`
	Watermark   string    `json:"watermark"`
	ErrMsg      string    `json:"err_msg,omitempty"`
}

// RunLog 是 etl_run_log 的查询结果行。 | RunLog is the query result row for etl_run_log.
type RunLog struct {
	JobCode     string    `json:"job_code"`
	RunID       string    `json:"run_id"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	Status      string    `json:"status"`
	RowsRead    int64     `json:"rows_read"`
	RowsWritten int64     `json:"rows_written"`
	ErrMsg      string    `json:"err_msg,omitempty"`
}

// Watermark 是任务当前增量水位。 | Watermark is the current incremental water level of the task.
type Watermark struct {
	JobCode    string    `json:"job_code"`
	LastValue  string    `json:"last_value"`
	UpdateTime time.Time `json:"update_time"`
}

// ParseBizDate 解析源表业务日期列文本，兼容 DATE 与 DATETIME。 | ParseBizDate parses the source table's business date column text, compatible with DATE and DATETIME.
func ParseBizDate(raw string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}, errors.New("业务日期为空")
	}
	if len(value) > len(DateLayout) {
		return time.Parse(DateTimeLayout, value)
	}
	return time.Parse(DateLayout, value)
}

// NormalizeAmount 规范化金额文本：去掉空格与千分位，空值按 0 处理。 | NormalizeAmount normalizes amount text: removes spaces and thousand separators, treats null values as 0.
func NormalizeAmount(raw string) string {
	value := strings.TrimSpace(raw)
	value = strings.ReplaceAll(value, ",", "")
	if value == "" {
		return "0"
	}
	return value
}
