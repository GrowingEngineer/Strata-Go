// Package model 定义基础数据服务的领域模型，字段与 platform_base 库表一一对应。 | Package model defines the domain model for base data service; fields correspond one-to-one with platform_base database tables.
package model

import (
	"encoding/json"
	"time"
)

// 字典项状态（sys_dict_item.status）。 | Dictionary item status (sys_dict_item.status).
const (
	// ItemStatusDisabled 表示停用，字典查询默认不返回。 | ItemStatusDisabled means disabled; dictionary queries do not return it by default.
	ItemStatusDisabled int8 = 0
	// ItemStatusEnabled 表示启用。 | ItemStatusEnabled means enabled.
	ItemStatusEnabled int8 = 1
)

// Dict 是数据字典（sys_dict）。 | Dict is the data dictionary (sys_dict).
type Dict struct {
	ID         int64     `json:"id"`
	TenantID   int64     `json:"tenant_id"`
	DictCode   string    `json:"dict_code"`
	DictName   string    `json:"dict_name"`
	CreateTime time.Time `json:"create_time"`
}

// DictItem 是字典项（sys_dict_item）。 | DictItem is a dictionary item (sys_dict_item).
type DictItem struct {
	ID        int64  `json:"id"`
	TenantID  int64  `json:"tenant_id"`
	DictCode  string `json:"dict_code"`
	ItemValue string `json:"item_value"`
	ItemLabel string `json:"item_label"`
	SortNo    int    `json:"sort_no"`
	Status    int8   `json:"status"`
}

// Serial 是单号序列（sys_serial）。 | Serial is an order number sequence (sys_serial).
type Serial struct {
	ID         int64     `json:"id"`
	TenantID   int64     `json:"tenant_id"`
	BizType    string    `json:"biz_type"`
	Prefix     string    `json:"prefix"`
	DatePart   string    `json:"date_part"`
	CurrentVal int64     `json:"current_val"`
	Step       int       `json:"step"`
	UpdateTime time.Time `json:"update_time"`
}

// AuditLog 是审计日志（sys_audit_log）。 | AuditLog is an audit log (sys_audit_log).
// 表主键为 (id, create_time) 复合主键并按 create_time 做 RANGE 分区。 | The table primary key is a composite key (id, create_time) and partitioned by create_time as RANGE.
type AuditLog struct {
	ID         int64           `json:"id"`
	TenantID   int64           `json:"tenant_id"`
	OrgID      *int64          `json:"org_id"`
	UserID     *int64          `json:"user_id"`
	Module     string          `json:"module"`
	Action     string          `json:"action"`
	BizType    *string         `json:"biz_type"`
	BizID      *string         `json:"biz_id"`
	Detail     json.RawMessage `json:"detail,omitempty"`
	IP         *string         `json:"ip"`
	CreateTime time.Time       `json:"create_time"`
}

// APILog 是接口调用日志（sys_api_log），由网关异步写入、basedata 只读查询。 | APILog is an API call log (sys_api_log), written asynchronously by the gateway and queried read-only by basedata.
// 表主键为 (id, create_time) 复合主键并按 create_time 做 RANGE 分区；运维级数据不区分租户。 | The table has a composite primary key (id, create_time) partitioned by create_time as RANGE; operational data is not partitioned by tenant.
type APILog struct {
	ID           int64     `json:"id"`
	UserID       *int64    `json:"user_id"`
	Username     *string   `json:"username"`
	ClientIP     *string   `json:"client_ip"`
	Method       string    `json:"method"`
	Path         string    `json:"path"`
	APIKey       string    `json:"api_key"`
	Module       string    `json:"module"`
	FuncName     string    `json:"func_name"`
	StatusCode   int       `json:"status_code"`
	Success      bool      `json:"success"`
	DurationMs   int       `json:"duration_ms"`
	RequestParam *string   `json:"request_param,omitempty"`
	ResponseBody *string   `json:"response_body,omitempty"`
	ErrorMsg     *string   `json:"error_msg"`
	TraceID      *string   `json:"trace_id"`
	UserAgent    *string   `json:"user_agent"`
	CreateTime   time.Time `json:"create_time"`
}

// APILogSummary 是接口调用总体统计。 | APILogSummary is the overall API call statistics.
type APILogSummary struct {
	Total       int64   `json:"total"`
	Success     int64   `json:"success"`
	Failed      int64   `json:"failed"`
	AvgDuration float64 `json:"avg_duration_ms"`
	APICount    int64   `json:"api_count"`
	UserCount   int64   `json:"user_count"`
}

// APILogFuncStat 是按功能统计的接口访问次数。 | APILogFuncStat is the API visit count grouped by function.
type APILogFuncStat struct {
	APIKey      string    `json:"api_key"`
	FuncName    string    `json:"func_name"`
	Module      string    `json:"module"`
	Method      string    `json:"method"`
	Calls       int64     `json:"calls"`
	Success     int64     `json:"success"`
	Failed      int64     `json:"failed"`
	AvgDuration float64   `json:"avg_duration_ms"`
	LastTime    time.Time `json:"last_time"`
}

// APILogUserStat 是按用户统计的接口访问次数。 | APILogUserStat is the API visit count grouped by user.
type APILogUserStat struct {
	UserID      int64     `json:"user_id"`
	Username    string    `json:"username"`
	Calls       int64     `json:"calls"`
	Success     int64     `json:"success"`
	Failed      int64     `json:"failed"`
	APICount    int64     `json:"api_count"`
	AvgDuration float64   `json:"avg_duration_ms"`
	LastTime    time.Time `json:"last_time"`
}

// APILogStats 是统计接口的完整响应：总览 + 按功能 + 按用户。 | APILogStats is the full response of the statistics endpoint: overview + by function + by user.
type APILogStats struct {
	Summary APILogSummary    `json:"summary"`
	ByFunc  []APILogFuncStat `json:"by_func"`
	ByUser  []APILogUserStat `json:"by_user"`
}
