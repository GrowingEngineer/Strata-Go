package dbx

import "fmt"

// 分页默认值与上限。 | Default value and upper limit for pagination.
const (
	DefaultPage     = 1
	DefaultPageSize = 20
	MaxPageSize     = 200
)

// PageReq 是统一分页入参。 | PageReq is the unified pagination input parameter.
type PageReq struct {
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	OrderBy  string `json:"order_by,omitempty"`
	Desc     bool   `json:"desc,omitempty"`
}

// Normalize 修正非法分页参数，避免越界查询。 | Normalize the illegal pagination parameters to prevent out-of-bounds queries.
func (p PageReq) Normalize() PageReq {
	if p.Page <= 0 {
		p.Page = DefaultPage
	}
	if p.PageSize <= 0 {
		p.PageSize = DefaultPageSize
	}
	if p.PageSize > MaxPageSize {
		p.PageSize = MaxPageSize
	}
	return p
}

// Limit 返回 SQL LIMIT 值。 | Limit returns the SQL LIMIT value.
func (p PageReq) Limit() int { return p.Normalize().PageSize }

// Offset 返回 SQL OFFSET 值。 | Offset returns the SQL OFFSET value.
func (p PageReq) Offset() int {
	n := p.Normalize()
	return (n.Page - 1) * n.PageSize
}

// OrderClause 生成 ORDER BY 片段。order_by 必须命中白名单， | OrderClause generates an ORDER BY fragment. order_by must hit the whitelist.
// 防止拼接 SQL 注入；未命中时返回 fallback。 | Prevent concatenated SQL injection; return fallback when not hit.
func (p PageReq) OrderClause(allowed map[string]string, fallback string) string {
	col, ok := allowed[p.OrderBy]
	if !ok || col == "" {
		if fallback == "" {
			return ""
		}
		return " ORDER BY " + fallback
	}
	dir := "ASC"
	if p.Desc {
		dir = "DESC"
	}
	return fmt.Sprintf(" ORDER BY %s %s", col, dir)
}

// PageResp 是统一分页出参。List 泛型化，避免每处重复定义。 | PageResp is the unified pagination output. List is generic to avoid repeated definitions.
type PageResp[T any] struct {
	List      []T   `json:"list"`
	Total     int64 `json:"total"`
	Page      int   `json:"page"`
	PageSize  int   `json:"page_size"`
	TotalPage int   `json:"total_page"`
}

// NewPageResp 组装分页响应，List 为空时返回空数组而非 null。 | NewPageResp assembles a paginated response, returning an empty array instead of null when the list is empty.
func NewPageResp[T any](list []T, total int64, req PageReq) PageResp[T] {
	normalized := req.Normalize()
	if list == nil {
		list = make([]T, 0)
	}
	totalPage := 0
	if total > 0 {
		totalPage = int((total + int64(normalized.PageSize) - 1) / int64(normalized.PageSize))
	}
	return PageResp[T]{
		List:      list,
		Total:     total,
		Page:      normalized.Page,
		PageSize:  normalized.PageSize,
		TotalPage: totalPage,
	}
}
