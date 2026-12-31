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
