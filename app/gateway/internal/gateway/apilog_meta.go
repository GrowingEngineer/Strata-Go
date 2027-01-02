package gateway

import "strings"

// apiFunctions 是「请求方法 + 归一化路径」到接口功能名（英文基准）的映射。 | apiFunctions maps "METHOD normalized-path" to an API function name (English baseline).
// 功能名同时作为前端 i18n 的 key，中文译文见 web/src/i18n/zh.json。 | The function name is also the frontend i18n key; Chinese translations live in web/src/i18n/zh.json.
// 路径中的主键类段已归一化为 {id}，字典编码、单号业务类型等非数字占位段保留为 {code}、{biz_type}，由模板匹配兜底。 | Primary-key-like path segments are normalized to {id}; non-numeric placeholders such as {code} and {biz_type} are kept and resolved by template matching.
var apiFunctions = map[string]string{
	"DELETE /api/v1/basedata/dicts/{id}":                  "Delete dictionary",
	"DELETE /api/v1/basedata/items/{id}":                  "Delete dictionary item",
	"DELETE /api/v1/bi/dashboards/{id}":                   "Delete dashboard",
	"DELETE /api/v1/bi/metrics/{id}":                      "Delete metric",
	"DELETE /api/v1/file/files/{id}":                      "Delete file",
	"DELETE /api/v1/iam/orgs/{id}":                        "Delete organization",
	"DELETE /api/v1/iam/roles/{id}":                       "Delete role",
	"DELETE /api/v1/notify/templates/{id}":                "Delete notification template",
	"DELETE /api/v1/operation/projects/{id}":              "Delete project",
	"GET /api/v1/basedata/api-logs":                       "List API call logs",
	"GET /api/v1/basedata/api-logs/stats":                 "Get API call statistics",
	"GET /api/v1/basedata/api-logs/{id}":                  "Get API call log detail",
	"GET /api/v1/basedata/audit-logs":                     "List audit logs",
	"GET /api/v1/basedata/dicts":                          "List dictionaries",
	"GET /api/v1/basedata/dicts/batch":                    "Batch get dictionary items",
	"GET /api/v1/basedata/dicts/{code}/items":             "List dictionary items",
	"GET /api/v1/bi/dashboards":                           "List dashboards",
	"GET /api/v1/bi/dashboards/{id}":                      "Get dashboard detail",
	"GET /api/v1/bi/dashboards/{id}/render":               "Render dashboard",
	"GET /api/v1/bi/metrics":                              "List metrics",
	"GET /api/v1/bi/metrics/{id}":                         "Get metric detail",
	"GET /api/v1/bi/overview":                             "Get metrics overview",
	"GET /api/v1/bi/query":                                "Query metric data",
	"GET /api/v1/bi/query/compare":                        "Compare metric data",
	"GET /api/v1/bi/query/detail":                         "Query metric detail data",
	"GET /api/v1/bi/query/series":                         "Query metric time series",
	"GET /api/v1/etl/jobs":                                "List ETL jobs",
	"GET /api/v1/etl/jobs/runs":                           "List ETL run records",
	"GET /api/v1/etl/jobs/{id}":                           "Get ETL job detail",
	"GET /api/v1/etl/jobs/{id}/watermark":                 "Get ETL watermark",
	"GET /api/v1/etl/summary":                             "Get ETL summary",
	"GET /api/v1/file/files":                              "List files",
	"GET /api/v1/file/files/pending":                      "List pending files",
	"GET /api/v1/file/files/{id}":                         "Get file detail",
	"GET /api/v1/file/files/{id}/download":                "Download file",
	"GET /api/v1/finance/accounts/tree":                   "Get account subject tree",
	"GET /api/v1/finance/budgets":                         "List budgets",
	"GET /api/v1/finance/budgets/{id}/execs":              "List budget executions",
	"GET /api/v1/finance/expenses":                        "List expense claims",
	"GET /api/v1/finance/expenses/{id}":                   "Get expense claim detail",
	"GET /api/v1/finance/invoices":                        "List invoices",
	"GET /api/v1/finance/payments":                        "List payment requests",
	"GET /api/v1/finance/periods":                         "List accounting periods",
	"GET /api/v1/finance/reports/trial-balance":           "Get trial balance report",
	"GET /api/v1/finance/vouchers":                        "List accounting vouchers",
	"GET /api/v1/finance/vouchers/{id}":                   "Get accounting voucher detail",
	"GET /api/v1/iam/me":                                  "Get current user profile",
	"GET /api/v1/iam/orgs/tree":                           "Get organization tree",
	"GET /api/v1/iam/orgs/{id}":                           "Get organization detail",
	"GET /api/v1/iam/orgs/{id}/descendants":               "List organization descendants",
	"GET /api/v1/iam/permissions":                         "List permissions",
	"GET /api/v1/iam/roles":                               "List roles",
	"GET /api/v1/iam/roles/{id}/permissions":              "Get role permissions",
	"GET /api/v1/iam/users":                               "List users",
	"GET /api/v1/iam/users/{id}/roles":                    "Get user roles",
	"GET /api/v1/notify/messages":                         "List notification messages",
	"GET /api/v1/notify/messages/unread-count":            "Get unread message count",
	"GET /api/v1/notify/templates":                        "List notification templates",
	"GET /api/v1/oa/docs":                                 "List OA documents",
	"GET /api/v1/oa/docs/{id}":                            "Get OA document detail",
	"GET /api/v1/oa/leaves":                               "List leave requests",
	"GET /api/v1/oa/leaves/stats":                         "Get leave statistics",
	"GET /api/v1/oa/leaves/{id}":                          "Get leave request detail",
	"GET /api/v1/operation/biz-data":                      "List business data entries",
	"GET /api/v1/operation/biz-data/aggregate":            "Get business data aggregation",
	"GET /api/v1/operation/contracts":                     "List contracts",
	"GET /api/v1/operation/contracts/{id}":                "Get contract detail",
	"GET /api/v1/operation/contracts/{id}/summary":        "Get contract summary",
	"GET /api/v1/operation/overview":                      "Get operations overview",
	"GET /api/v1/operation/projects":                      "List projects",
	"GET /api/v1/operation/projects/{id}":                 "Get project detail",
	"GET /api/v1/operation/projects/{id}/profit":          "Get project profit analysis",
	"GET /api/v1/operation/summary":                       "Get operations summary",
	"GET /api/v1/operation/targets":                       "List business targets",
	"GET /api/v1/operation/targets/achievement":           "Get target achievement",
	"GET /api/v1/workflow/ccs":                            "List CC records",
	"GET /api/v1/workflow/defs":                           "List process definitions",
	"GET /api/v1/workflow/defs/{id}":                      "Get process definition detail",
	"GET /api/v1/workflow/defs/{id}/form":                 "Get process form schema",
	"GET /api/v1/workflow/forms":                          "List form templates",
	"GET /api/v1/workflow/instances":                      "List process instances",
	"GET /api/v1/workflow/instances/{id}":                 "Get process instance detail",
	"GET /api/v1/workflow/tasks/done":                     "List completed tasks",
	"GET /api/v1/workflow/tasks/todo":                     "List to-do tasks",
	"GET /gateway/routes":                                 "List gateway routes",
	"POST /api/v1/basedata/audit-logs":                    "Create audit log",
	"POST /api/v1/basedata/dicts":                         "Create dictionary",
	"POST /api/v1/basedata/dicts/{code}/items":            "Create dictionary item",
	"POST /api/v1/basedata/serials/{biz_type}/next":       "Generate next serial number",
	"POST /api/v1/basedata/serials/{biz_type}/next-batch": "Generate serial numbers in batch",
	"POST /api/v1/bi/dashboards":                          "Create dashboard",
	"POST /api/v1/bi/metrics":                             "Create metric",
	"POST /api/v1/etl/jobs":                               "Create ETL job",
	"POST /api/v1/etl/jobs/{id}/run":                      "Run ETL job now",
	"POST /api/v1/file/files":                             "Upload file",
	"POST /api/v1/file/files/presign":                     "Presign file upload",
	"POST /api/v1/file/files/{id}/complete":               "Complete file upload",
	"POST /api/v1/finance/accounts":                       "Create account subject",
	"POST /api/v1/finance/budgets":                        "Create budget",
	"POST /api/v1/finance/budgets/{id}/consume":           "Consume budget",
	"POST /api/v1/finance/budgets/{id}/release":           "Release budget",
	"POST /api/v1/finance/expenses":                       "Create expense claim",
	"POST /api/v1/finance/expenses/{id}/cancel":           "Cancel expense claim",
	"POST /api/v1/finance/expenses/{id}/submit":           "Submit expense claim for approval",
	"POST /api/v1/finance/expenses/{id}/voucher":          "Generate voucher from expense claim",
	"POST /api/v1/finance/invoices":                       "Create invoice",
	"POST /api/v1/finance/invoices/{id}/verify":           "Verify invoice",
	"POST /api/v1/finance/payments":                       "Create payment request",
	"POST /api/v1/finance/payments/{id}/pay":              "Execute payment",
	"POST /api/v1/finance/payments/{id}/submit":           "Submit payment request for approval",
	"POST /api/v1/finance/periods":                        "Create accounting period",
	"POST /api/v1/finance/periods/{id}/{id}/close":        "Close accounting period",
	"POST /api/v1/finance/periods/{id}/{id}/reopen":       "Reopen accounting period",
	"POST /api/v1/finance/vouchers":                       "Create accounting voucher",
	"POST /api/v1/finance/vouchers/{id}/post":             "Post accounting voucher",
	"POST /api/v1/finance/vouchers/{id}/void":             "Void accounting voucher",
	"POST /api/v1/iam/auth/login":                         "User sign in",
	"POST /api/v1/iam/auth/logout":                        "User sign out",
	"POST /api/v1/iam/orgs":                               "Create organization",
	"POST /api/v1/iam/orgs/{id}/move":                     "Move organization",
	"POST /api/v1/iam/roles":                              "Create role",
	"POST /api/v1/iam/users":                              "Create user",
	"POST /api/v1/notify/messages":                        "Send notification message",
	"POST /api/v1/notify/messages/read-all":               "Mark all messages as read",
	"POST /api/v1/notify/messages/{id}/read":              "Mark message as read",
	"POST /api/v1/notify/templates":                       "Create notification template",
	"POST /api/v1/oa/docs":                                "Create OA document",
	"POST /api/v1/oa/docs/{id}/archive":                   "Archive OA document",
	"POST /api/v1/oa/docs/{id}/cancel":                    "Cancel OA document",
	"POST /api/v1/oa/docs/{id}/submit":                    "Submit OA document for approval",
	"POST /api/v1/oa/leaves":                              "Create leave request",
	"POST /api/v1/oa/leaves/{id}/cancel":                  "Cancel leave request",
	"POST /api/v1/oa/leaves/{id}/submit":                  "Submit leave request for approval",
	"POST /api/v1/operation/biz-data":                     "Record business data entry",
	"POST /api/v1/operation/contracts":                    "Create contract",
	"POST /api/v1/operation/contracts/{id}/cancel":        "Cancel contract",
	"POST /api/v1/operation/contracts/{id}/received":      "Record contract receipt",
	"POST /api/v1/operation/contracts/{id}/submit":        "Submit contract for approval",
	"POST /api/v1/operation/projects":                     "Create project",
	"POST /api/v1/operation/projects/{id}/cost":           "Record project cost",
	"POST /api/v1/operation/projects/{id}/progress":       "Update project progress",
	"POST /api/v1/operation/targets":                      "Create business target",
	"POST /api/v1/workflow/ccs/{id}/read":                 "Mark CC as read",
	"POST /api/v1/workflow/defs":                          "Create process definition",
	"POST /api/v1/workflow/defs/{id}/offline":             "Take process definition offline",
	"POST /api/v1/workflow/defs/{id}/publish":             "Publish process definition",
	"POST /api/v1/workflow/forms":                         "Create form template",
	"POST /api/v1/workflow/instances":                     "Start process instance",
	"POST /api/v1/workflow/instances/{id}/cancel":         "Cancel process instance",
	"POST /api/v1/workflow/instances/{id}/resubmit":       "Resubmit process instance",
	"POST /api/v1/workflow/tasks/{id}/add-sign":           "Add sign to task",
	"POST /api/v1/workflow/tasks/{id}/approve":            "Approve task",
	"POST /api/v1/workflow/tasks/{id}/reject":             "Reject task",
	"POST /api/v1/workflow/tasks/{id}/transfer":           "Transfer task",
	"PUT /api/v1/basedata/dicts/{id}":                     "Update dictionary",
	"PUT /api/v1/basedata/items/{id}":                     "Update dictionary item",
	"PUT /api/v1/bi/dashboards/{id}":                      "Update dashboard",
	"PUT /api/v1/bi/metrics/{id}":                         "Update metric",
	"PUT /api/v1/etl/jobs/{id}":                           "Update ETL job",
	"PUT /api/v1/finance/accounts/{id}":                   "Update account subject",
	"PUT /api/v1/finance/budgets/{id}":                    "Update budget",
	"PUT /api/v1/finance/expenses/{id}":                   "Update expense claim",
	"PUT /api/v1/finance/vouchers/{id}":                   "Update accounting voucher",
	"PUT /api/v1/iam/orgs/{id}":                           "Update organization",
	"PUT /api/v1/iam/roles/{id}":                          "Update role",
	"PUT /api/v1/iam/roles/{id}/data-scope":               "Configure role data scope",
	"PUT /api/v1/iam/roles/{id}/permissions":              "Assign role permissions",
	"PUT /api/v1/iam/users/{id}/roles":                    "Assign user roles",
	"PUT /api/v1/iam/users/{id}/status":                   "Update user status",
	"PUT /api/v1/notify/templates/{id}":                   "Update notification template",
	"PUT /api/v1/oa/docs/{id}":                            "Update OA document",
	"PUT /api/v1/operation/contracts/{id}":                "Update contract",
	"PUT /api/v1/operation/projects/{id}":                 "Update project",
	"PUT /api/v1/operation/targets/{id}":                  "Update business target",
	"DELETE /api/v1/ai/pats/{id}":                         "Revoke personal access token",
	"GET /api/v1/ai/actions":                              "List AI pending actions",
	"GET /api/v1/ai/actions/{id}":                         "Get AI pending action detail",
	"GET /api/v1/ai/pats":                                 "List personal access tokens",
	"GET /api/v1/ai/tools":                                "List AI tools",
	"POST /api/v1/ai/actions/{id}/confirm":                "Confirm AI pending action",
	"POST /api/v1/ai/actions/{id}/reject":                 "Reject AI pending action",
	"POST /api/v1/ai/mcp":                                 "Call MCP tool",
	"POST /api/v1/ai/pats":                                "Create personal access token",
	"POST /api/v1/workflow/ai-tasks/{id}/retry":           "Retry AI task",
	"PUT /api/v1/ai/tools/{name}":                         "Update AI tool",
}

// isIDLikeSegment 判断路径段是否形如主键（纯数字或 UUID）。 | isIDLikeSegment reports whether a path segment looks like a primary key (digits or UUID).
func isIDLikeSegment(s string) bool {
	if s == "" {
		return false
	}
	digits := true
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			digits = false
			break
		}
	}
	if digits {
		return true
	}
	// UUID 形式：8-4-4-4-12 十六进制。 | UUID form: 8-4-4-4-12 hexadecimal.
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}

// NormalizeAPIPath 归一化请求路径：去掉查询串与末尾斜杠，并把主键类段替换为 {id}。 | NormalizeAPIPath normalizes a request path: strips query/fragment and trailing slashes, and replaces primary-key-like segments with {id}.
func NormalizeAPIPath(p string) string {
	p = strings.TrimSpace(p)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if isIDLikeSegment(s) {
			segs[i] = "{id}"
		}
	}
	return strings.Join(segs, "/")
}

// moduleOfPath 返回路径所属模块（/api/v1/<module>/... 取第三段，其余取首段）。 | moduleOfPath returns the module owning the path (the 3rd segment of /api/v1/<module>/..., otherwise the 1st segment).
func moduleOfPath(p string) string {
	segs := strings.Split(strings.Trim(p, "/"), "/")
	if len(segs) >= 3 && segs[0] == "api" && segs[1] == "v1" {
		return segs[2]
	}
	if len(segs) > 0 && segs[0] != "" {
		return segs[0]
	}
	return "gateway"
}

// matchAPITemplate 用占位段通配方式在映射表中查找模板 key（用于 {code}、{biz_type} 等非数字占位段），命中多个时优先占位更少的模板。 | matchAPITemplate looks up a template key in the map by wildcard-matching placeholder segments (for non-numeric placeholders such as {code} and {biz_type}); when several templates match, the one with fewer placeholders wins.
func matchAPITemplate(method, key string) (string, string, bool) {
	path := strings.TrimPrefix(key, method+" ")
	segs := strings.Split(strings.Trim(path, "/"), "/")
	bestKey, bestFn := "", ""
	bestPlaceholders := 1 << 30
	for k, fn := range apiFunctions {
		m, tmpl, ok := strings.Cut(k, " ")
		if !ok || m != method {
			continue
		}
		ts := strings.Split(strings.Trim(tmpl, "/"), "/")
		if len(ts) != len(segs) {
			continue
		}
		placeholders := 0
		matched := true
		for i := range ts {
			if strings.HasPrefix(ts[i], "{") && strings.HasSuffix(ts[i], "}") {
				if segs[i] == "" {
					matched = false
					break
				}
				placeholders++
				continue
			}
			if ts[i] != segs[i] {
				matched = false
				break
			}
		}
		if !matched || placeholders == 0 {
			continue
		}
		if placeholders < bestPlaceholders || (placeholders == bestPlaceholders && k < bestKey) {
			bestKey, bestFn, bestPlaceholders = k, fn, placeholders
		}
	}
	if bestKey == "" {
		return "", "", false
	}
	return bestKey, bestFn, true
}

// ResolveAPI 根据请求方法与路径解析接口日志的归一化标识、功能名与所属模块。 | ResolveAPI resolves the normalized identifier, function name and module of an API call from the request method and path.
// 未收录的接口回退为 "Call <METHOD> <path>"，保证日志仍可读。 | Unlisted endpoints fall back to "Call <METHOD> <path>" so the log stays readable.
func ResolveAPI(method, path string) (apiKey, funcName, module string) {
	method = strings.ToUpper(strings.TrimSpace(method))
	key := method + " " + NormalizeAPIPath(path)
	if fn, ok := apiFunctions[key]; ok {
		return key, fn, moduleOfPath(path)
	}
	if k, fn, ok := matchAPITemplate(method, key); ok {
		return k, fn, moduleOfPath(path)
	}
	return key, "Call " + key, moduleOfPath(path)
}
