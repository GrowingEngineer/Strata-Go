> **中文** | [English](./01_api_inventory.md)

# 企业一体化平台 · 接口总清单

> 自动提取自源码路由注册语句（`HandleFunc`），共 **185 个路由**（不含各服务 `/healthz` 与 `/internal/*` 内部接口）。
> 所有业务接口统一前缀 `/api/v1/<service>`，经 gateway `http://127.0.0.1:8080` 访问；直连服务端口亦可，但需自行携带 JWT。
> 除 `/api/v1/iam/auth/login` 外，其余接口均需 `Authorization: Bearer <token>`。

## 汇总

| 服务 | 端口 | 接口数 | 前缀 |
| --- | --- | --- | --- |
| 网关（gateway） | 8080 | 1 | `—` |
| 身份权限（iam） | 8081 | 23 | `/api/v1/iam` |
| 流程引擎（workflow） | 8082 | 22 | `/api/v1/workflow` |
| 基础数据（basedata） | 8090 | 16 | `/api/v1/basedata` |
| 文件（file） | 8085 | 8 | `/api/v1/file` |
| 通知（notify） | 8086 | 9 | `/api/v1/notify` |
| 协同办公（oa） | 8083 | 13 | `/api/v1/oa` |
| 财务（finance） | 8084 | 34 | `/api/v1/finance` |
| 经营（operation） | 8087 | 25 | `/api/v1/operation` |
| 指标分析（bi） | 8088 | 16 | `/api/v1/bi` |
| 数据集成（etl） | 8089 | 8 | `/api/v1/etl` |
| AI 服务（ai） | 8091 | 10 | `/api/v1/ai` |
| **合计** | — | **185** | — |

健康检查：12 个 HTTP 服务均提供 `GET /healthz`；gateway 另提供 `GET /gateway/routes`（当前路由表）与 `GET /metrics`。

---

## 网关（gateway，端口 8080）

| 方法 | 路径 |
| --- | --- |
| GET | `/gateway/routes` |

## 身份权限（iam，端口 8081）

| 方法 | 路径 |
| --- | --- |
| POST | `/api/v1/iam/auth/login` |
| POST | `/api/v1/iam/auth/logout` |
| GET | `/api/v1/iam/me` |
| POST | `/api/v1/iam/orgs` |
| GET | `/api/v1/iam/orgs/tree` |
| DELETE | `/api/v1/iam/orgs/{id}` |
| GET | `/api/v1/iam/orgs/{id}` |
| PUT | `/api/v1/iam/orgs/{id}` |
| GET | `/api/v1/iam/orgs/{id}/descendants` |
| POST | `/api/v1/iam/orgs/{id}/move` |
| GET | `/api/v1/iam/permissions` |
| GET | `/api/v1/iam/roles` |
| POST | `/api/v1/iam/roles` |
| DELETE | `/api/v1/iam/roles/{id}` |
| PUT | `/api/v1/iam/roles/{id}` |
| PUT | `/api/v1/iam/roles/{id}/data-scope` |
| GET | `/api/v1/iam/roles/{id}/permissions` |
| PUT | `/api/v1/iam/roles/{id}/permissions` |
| GET | `/api/v1/iam/users` |
| POST | `/api/v1/iam/users` |
| GET | `/api/v1/iam/users/{id}/roles` |
| PUT | `/api/v1/iam/users/{id}/roles` |
| PUT | `/api/v1/iam/users/{id}/status` |

## 流程引擎（workflow，端口 8082）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/workflow/ccs` |
| POST | `/api/v1/workflow/ccs/{id}/read` |
| POST | `/api/v1/workflow/ai-tasks/{id}/retry` |
| GET | `/api/v1/workflow/defs` |
| POST | `/api/v1/workflow/defs` |
| GET | `/api/v1/workflow/defs/{id}` |
| GET | `/api/v1/workflow/defs/{id}/form` |
| POST | `/api/v1/workflow/defs/{id}/offline` |
| POST | `/api/v1/workflow/defs/{id}/publish` |
| GET | `/api/v1/workflow/forms` |
| POST | `/api/v1/workflow/forms` |
| GET | `/api/v1/workflow/instances` |
| POST | `/api/v1/workflow/instances` |
| GET | `/api/v1/workflow/instances/{id}` |
| POST | `/api/v1/workflow/instances/{id}/cancel` |
| POST | `/api/v1/workflow/instances/{id}/resubmit` |
| GET | `/api/v1/workflow/tasks/done` |
| GET | `/api/v1/workflow/tasks/todo` |
| POST | `/api/v1/workflow/tasks/{id}/add-sign` |
| POST | `/api/v1/workflow/tasks/{id}/approve` |
| POST | `/api/v1/workflow/tasks/{id}/reject` |
| POST | `/api/v1/workflow/tasks/{id}/transfer` |

## 基础数据（basedata，端口 8090）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/basedata/api-logs` |
| GET | `/api/v1/basedata/api-logs/stats` |
| GET | `/api/v1/basedata/api-logs/{id}` |
| GET | `/api/v1/basedata/audit-logs` |
| POST | `/api/v1/basedata/audit-logs` |
| GET | `/api/v1/basedata/dicts` |
| POST | `/api/v1/basedata/dicts` |
| GET | `/api/v1/basedata/dicts/batch` |
| GET | `/api/v1/basedata/dicts/{code}/items` |
| POST | `/api/v1/basedata/dicts/{code}/items` |
| DELETE | `/api/v1/basedata/dicts/{id}` |
| PUT | `/api/v1/basedata/dicts/{id}` |
| DELETE | `/api/v1/basedata/items/{id}` |
| PUT | `/api/v1/basedata/items/{id}` |
| POST | `/api/v1/basedata/serials/{biz_type}/next` |
| POST | `/api/v1/basedata/serials/{biz_type}/next-batch` |

## 文件（file，端口 8085）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/file/files` |
| POST | `/api/v1/file/files` |
| GET | `/api/v1/file/files/pending` |
| POST | `/api/v1/file/files/presign` |
| DELETE | `/api/v1/file/files/{id}` |
| GET | `/api/v1/file/files/{id}` |
| POST | `/api/v1/file/files/{id}/complete` |
| GET | `/api/v1/file/files/{id}/download` |

## 通知（notify，端口 8086）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/notify/messages` |
| POST | `/api/v1/notify/messages` |
| POST | `/api/v1/notify/messages/read-all` |
| GET | `/api/v1/notify/messages/unread-count` |
| POST | `/api/v1/notify/messages/{id}/read` |
| GET | `/api/v1/notify/templates` |
| POST | `/api/v1/notify/templates` |
| DELETE | `/api/v1/notify/templates/{id}` |
| PUT | `/api/v1/notify/templates/{id}` |

## 协同办公（oa，端口 8083）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/oa/docs` |
| POST | `/api/v1/oa/docs` |
| GET | `/api/v1/oa/docs/{id}` |
| PUT | `/api/v1/oa/docs/{id}` |
| POST | `/api/v1/oa/docs/{id}/archive` |
| POST | `/api/v1/oa/docs/{id}/cancel` |
| POST | `/api/v1/oa/docs/{id}/submit` |
| GET | `/api/v1/oa/leaves` |
| POST | `/api/v1/oa/leaves` |
| GET | `/api/v1/oa/leaves/stats` |
| GET | `/api/v1/oa/leaves/{id}` |
| POST | `/api/v1/oa/leaves/{id}/cancel` |
| POST | `/api/v1/oa/leaves/{id}/submit` |

## 财务（finance，端口 8084）

| 方法 | 路径 |
| --- | --- |
| POST | `/api/v1/finance/accounts` |
| GET | `/api/v1/finance/accounts/tree` |
| PUT | `/api/v1/finance/accounts/{id}` |
| GET | `/api/v1/finance/budgets` |
| POST | `/api/v1/finance/budgets` |
| PUT | `/api/v1/finance/budgets/{id}` |
| POST | `/api/v1/finance/budgets/{id}/consume` |
| GET | `/api/v1/finance/budgets/{id}/execs` |
| POST | `/api/v1/finance/budgets/{id}/release` |
| GET | `/api/v1/finance/expenses` |
| POST | `/api/v1/finance/expenses` |
| GET | `/api/v1/finance/expenses/{id}` |
| PUT | `/api/v1/finance/expenses/{id}` |
| POST | `/api/v1/finance/expenses/{id}/cancel` |
| POST | `/api/v1/finance/expenses/{id}/submit` |
| POST | `/api/v1/finance/expenses/{id}/voucher` |
| GET | `/api/v1/finance/invoices` |
| POST | `/api/v1/finance/invoices` |
| POST | `/api/v1/finance/invoices/{id}/verify` |
| GET | `/api/v1/finance/payments` |
| POST | `/api/v1/finance/payments` |
| POST | `/api/v1/finance/payments/{id}/pay` |
| POST | `/api/v1/finance/payments/{id}/submit` |
| GET | `/api/v1/finance/periods` |
| POST | `/api/v1/finance/periods` |
| POST | `/api/v1/finance/periods/{year}/{month}/close` |
| POST | `/api/v1/finance/periods/{year}/{month}/reopen` |
| GET | `/api/v1/finance/reports/trial-balance` |
| GET | `/api/v1/finance/vouchers` |
| POST | `/api/v1/finance/vouchers` |
| GET | `/api/v1/finance/vouchers/{id}` |
| PUT | `/api/v1/finance/vouchers/{id}` |
| POST | `/api/v1/finance/vouchers/{id}/post` |
| POST | `/api/v1/finance/vouchers/{id}/void` |

## 经营（operation，端口 8087）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/operation/biz-data` |
| POST | `/api/v1/operation/biz-data` |
| GET | `/api/v1/operation/biz-data/aggregate` |
| GET | `/api/v1/operation/contracts` |
| POST | `/api/v1/operation/contracts` |
| GET | `/api/v1/operation/contracts/{id}` |
| PUT | `/api/v1/operation/contracts/{id}` |
| POST | `/api/v1/operation/contracts/{id}/cancel` |
| POST | `/api/v1/operation/contracts/{id}/received` |
| POST | `/api/v1/operation/contracts/{id}/submit` |
| GET | `/api/v1/operation/contracts/{id}/summary` |
| GET | `/api/v1/operation/overview` |
| GET | `/api/v1/operation/projects` |
| POST | `/api/v1/operation/projects` |
| DELETE | `/api/v1/operation/projects/{id}` |
| GET | `/api/v1/operation/projects/{id}` |
| PUT | `/api/v1/operation/projects/{id}` |
| POST | `/api/v1/operation/projects/{id}/cost` |
| GET | `/api/v1/operation/projects/{id}/profit` |
| POST | `/api/v1/operation/projects/{id}/progress` |
| GET | `/api/v1/operation/summary` |
| GET | `/api/v1/operation/targets` |
| POST | `/api/v1/operation/targets` |
| GET | `/api/v1/operation/targets/achievement` |
| PUT | `/api/v1/operation/targets/{id}` |

## 指标分析（bi，端口 8088）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/bi/dashboards` |
| POST | `/api/v1/bi/dashboards` |
| DELETE | `/api/v1/bi/dashboards/{id}` |
| GET | `/api/v1/bi/dashboards/{id}` |
| PUT | `/api/v1/bi/dashboards/{id}` |
| GET | `/api/v1/bi/dashboards/{id}/render` |
| GET | `/api/v1/bi/metrics` |
| POST | `/api/v1/bi/metrics` |
| DELETE | `/api/v1/bi/metrics/{id}` |
| GET | `/api/v1/bi/metrics/{id}` |
| PUT | `/api/v1/bi/metrics/{id}` |
| GET | `/api/v1/bi/overview` |
| GET | `/api/v1/bi/query` |
| GET | `/api/v1/bi/query/compare` |
| GET | `/api/v1/bi/query/detail` |
| GET | `/api/v1/bi/query/series` |

## 数据集成（etl，端口 8089）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/etl/jobs` |
| POST | `/api/v1/etl/jobs` |
| GET | `/api/v1/etl/jobs/runs` |
| GET | `/api/v1/etl/jobs/{id}` |
| PUT | `/api/v1/etl/jobs/{id}` |
| POST | `/api/v1/etl/jobs/{id}/run` |
| GET | `/api/v1/etl/jobs/{id}/watermark` |
| GET | `/api/v1/etl/summary` |

## AI 服务（ai，端口 8091）

| 方法 | 路径 |
| --- | --- |
| POST | `/api/v1/ai/mcp` |
| GET | `/api/v1/ai/actions` |
| GET | `/api/v1/ai/actions/{id}` |
| POST | `/api/v1/ai/actions/{id}/confirm` |
| POST | `/api/v1/ai/actions/{id}/reject` |
| GET | `/api/v1/ai/pats` |
| POST | `/api/v1/ai/pats` |
| DELETE | `/api/v1/ai/pats/{id}` |
| GET | `/api/v1/ai/tools` |
| PUT | `/api/v1/ai/tools/{name}` |

> 说明：`POST /api/v1/ai/mcp` 仅接受 PAT（`plat_pat_*`），JWT 调用返回 401 `MCP_REQUIRES_PAT`；其余接口走 JWT 会话（工具管理仅 `admin`/`super_admin`）。服务间内部接口不列入上表：`POST /internal/iam/claims`（iam）、`POST /internal/workflow/ai-tasks/{id}/context` 与 `/result`（workflow），均要求 `X-Internal-Token`。
