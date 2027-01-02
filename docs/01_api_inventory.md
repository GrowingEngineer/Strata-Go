> **English** | [中文](./01_api_inventory.zh.md)

# Enterprise Integrated Strata · API Inventory

> Automatically extracted from route registration statements (`HandleFunc`) in the source code: **185 routes** in total (excluding `/healthz` on each service and `/internal/*` internal endpoints).
> All business APIs share the prefix `/api/v1/<service>` and are reached through the gateway `http://127.0.0.1:8080`; calling service ports directly also works but requires carrying the JWT yourself.
> Except for `/api/v1/iam/auth/login`, every endpoint requires `Authorization: Bearer <token>`.

## Summary

| Service | Port | Endpoints | Prefix |
| --- | --- | --- | --- |
| Gateway (gateway) | 8080 | 1 | `—` |
| Identity & permissions (iam) | 8081 | 23 | `/api/v1/iam` |
| Process engine (workflow) | 8082 | 22 | `/api/v1/workflow` |
| Master data (basedata) | 8090 | 16 | `/api/v1/basedata` |
| Files (file) | 8085 | 8 | `/api/v1/file` |
| Notifications (notify) | 8086 | 9 | `/api/v1/notify` |
| Collaborative office (oa) | 8083 | 13 | `/api/v1/oa` |
| Finance (finance) | 8084 | 34 | `/api/v1/finance` |
| Operations (operation) | 8087 | 25 | `/api/v1/operation` |
| Metric analytics (bi) | 8088 | 16 | `/api/v1/bi` |
| Data integration (etl) | 8089 | 8 | `/api/v1/etl` |
| AI service (ai) | 8091 | 10 | `/api/v1/ai` |
| **Total** | — | **185** | — |

Health checks: all 12 HTTP services expose `GET /healthz`; the gateway additionally exposes `GET /gateway/routes` (current routing table) and `GET /metrics`.

---

## Gateway (gateway, port 8080)

| Method | Path |
| --- | --- |
| GET | `/gateway/routes` |

## Identity & Permissions (iam, port 8081)

| Method | Path |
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

## Process Engine (workflow, port 8082)

| Method | Path |
| --- | --- |
| GET | `/api/v1/workflow/ccs` |
| POST | `/api/v1/workflow/ccs/{id}/read` |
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
| POST | `/api/v1/workflow/ai-tasks/{id}/retry` |

## Master Data (basedata, port 8090)

| Method | Path |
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

## Files (file, port 8085)

| Method | Path |
| --- | --- |
| GET | `/api/v1/file/files` |
| POST | `/api/v1/file/files` |
| GET | `/api/v1/file/files/pending` |
| POST | `/api/v1/file/files/presign` |
| DELETE | `/api/v1/file/files/{id}` |
| GET | `/api/v1/file/files/{id}` |
| POST | `/api/v1/file/files/{id}/complete` |
| GET | `/api/v1/file/files/{id}/download` |

## Notifications (notify, port 8086)

| Method | Path |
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

## Collaborative Office (oa, port 8083)

| Method | Path |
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

## Finance (finance, port 8084)

| Method | Path |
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

## Operations (operation, port 8087)

| Method | Path |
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

## Metric Analytics (bi, port 8088)

| Method | Path |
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

## Data Integration (etl, port 8089)

| Method | Path |
| --- | --- |
| GET | `/api/v1/etl/jobs` |
| POST | `/api/v1/etl/jobs` |
| GET | `/api/v1/etl/jobs/runs` |
| GET | `/api/v1/etl/jobs/{id}` |
| PUT | `/api/v1/etl/jobs/{id}` |
| POST | `/api/v1/etl/jobs/{id}/run` |
| GET | `/api/v1/etl/jobs/{id}/watermark` |
| GET | `/api/v1/etl/summary` |

## AI Service (ai, port 8091)

| Method | Path |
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

> Notes: `POST /api/v1/ai/mcp` accepts PATs (`plat_pat_*`) only; a JWT returns 401 `MCP_REQUIRES_PAT`. The other endpoints use JWT sessions (tool management is limited to `admin`/`super_admin`). Internal service endpoints are not listed above: `POST /internal/iam/claims` (iam), `POST /internal/workflow/ai-tasks/{id}/context` and `/result` (workflow); all require `X-Internal-Token`.
