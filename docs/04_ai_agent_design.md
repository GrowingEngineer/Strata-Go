# Enterprise Integrated Management Strata — AI Agent Capability Design (V1)

Version: v1.0
Date: 2027-01-02
Status: Implemented (V1; M1-M4 completed 2027-01-02)
Scope: Workflow AI nodes + MCP tool gateway (shared tool registry)

> **English** | [中文](./04_ai_agent_design.zh.md)

---

## 1. Background, Goals and Scope

### 1.1 Background

At design time the strata ran 11 services (gateway 8080, iam 8081, workflow 8082, oa 8083, finance 8084, file 8085, notify 8086, operation 8087, bi 8088, etl 8089, basedata 8090), 9 MySQL databases (66 tables including the 3 notify tables) and 174 HTTP routes; after V1 it runs 12 services (adding `ai` on 8091), 10 MySQL databases (73 tables) and 185 routes, and has a mature shared foundation: JWT + Redis session (`authx`), data scope (`datascope`), MongoDB-free MySQL persistence (`dbx`), transactional outbox (`sys_outbox`), consumer idempotency (`sys_idempotent`), Kafka (`pkg/mqx`), audit log (`sys_audit_log`), structured API call log (`sys_api_log`), and the process engine (`workflow`) as the only approval engine.

Open-ended autonomous agents cannot be introduced directly into approval and finance flows without breaking auditability, permission boundaries and approval-chain compliance. V1 therefore adds AI in two controlled forms that share one tool layer:

1. **Workflow AI nodes**: AI runs as a deterministic step inside a process definition (summary, classification, extraction, risk rating, draft generation). It produces suggestions and variables only; approval, rejection and state transitions stay with human-driven `APPROVAL` nodes and existing edges.
2. **MCP tool gateway**: strata capabilities are exposed as MCP tools for external agents (WorkBuddy, Claude, Cursor, enterprise agents) and internal AI nodes, under user-delegated identity, tool-level allowlists, write confirmation and full audit.

### 1.2 Goals

- One tool registry shared by workflow AI nodes and the MCP endpoint; no duplicated tool definitions.
- AI never bypasses authentication, authorization, data scope, approval rules or audit.
- All read calls run under a concrete user's identity; all write calls require explicit human confirmation; approval/rejection/deletion/authorization endpoints are never exposed as tools in V1.
- The model layer is an internal vLLM deployment behind an OpenAI-compatible API; model endpoints and keys are configured through environment variables and never stored in the database.
- Every AI action is traceable: `ai_tool_call`, `wf_ai_task`, `wf_process_record`, `wf_process_var`, downstream `sys_audit_log` and gateway `sys_api_log`.
- Follows the repository conventions: one service one database, `sys_outbox` + `sys_idempotent` in every database, bilingual comments (`中文 | English`), bilingual documents, synchronized schema copies.

### 1.3 Non-goals (V1)

- RAG / vector store / document question answering.
- Natural-language-to-SQL over BI or ClickHouse.
- Free-form multi-agent collaboration.
- OCR or document parsing.
- Autonomous approval, rejection, deletion, role or permission changes.
- Streaming chat UI for end users (MCP V1 responses are plain JSON; SSE is reserved for a later assistant UI).

### 1.4 Confirmed Decisions

| ID | Decision | Conclusion |
|---|---|---|
| D1 | Model deployment | Internal **vLLM**, OpenAI-compatible `/v1/chat/completions`; endpoint, model name and optional API key come from environment variables |
| D2 | Service topology | New service `app/ai`, port **8091**, prefix `/api/v1/ai`, database **`strata_ai`** (one service one database) |
| D3 | PAT ownership | Personal access tokens live in **`strata_ai.ai_pat`**; no PAT tables in `strata_iam` |
| D4 | Workflow AI execution | Asynchronous and event-driven: workflow writes a task, outbox + Kafka notifies `ai`, `ai` calls vLLM and posts the result back through an internal callback |
| D5 | Write confirmation | For R1/R2 tools, confirmation (confirm/reject) is only possible in the strata web UI by the same authenticated user; MCP clients cannot confirm |
| D6 | Authorization model | No new permission system: tool-level optional role allowlists + downstream service JWT verification and `datascope`; internal IAM endpoint returns the user's current claims |
| D7 | JSON Schema | A restricted subset validator implemented in `app/ai` with the standard library; no new third-party dependency |

---

## 2. Overall Architecture

### 2.1 Components

```
External MCP client ──(PAT)──┐
                             ├──► gateway :8080 ──► app/ai :8091 ──► tool executor ──(actor JWT)──► gateway ──► business services
Web UI (JWT) ────────────────┘     (rate limit,      │   MCP endpoint                         │
                                    access log)     │   PAT auth / pending actions           └──► vLLM (OpenAI-compatible)
                                                    │   tool registry / workflow runner
workflow :8082 ──(outbox/Kafka `strata.ai.workflow.request.v1`)──► app/ai consumer
workflow :8082 ◄──(internal callback `/internal/workflow/ai-tasks/{id}/result`)── app/ai
app/ai / workflow ──(internal `/internal/iam/claims`)──► iam :8081
```

| Component | Responsibility |
|---|---|
| `gateway` | Built-in route for `ai` (8091); accepts `typ=ai_actor` short-lived tokens without Redis session check; lets `plat_pat_*` through to `POST /api/v1/ai/mcp` only; keeps rate limiting and API call logging |
| `app/ai` | MCP endpoint, tool registry and executor, PAT authentication, pending-action state machine, workflow AI runner (Kafka consumer), vLLM client, JSON Schema validator |
| `workflow` | New node type `AI`; writes `wf_ai_task`; emits request event; internal context/result endpoints; timeout sweeper; AI output display in task detail |
| `iam` | New internal endpoint `/internal/iam/claims` returning current user claims (roles, data scope, token version, status) for PAT and delegated calls |
| `strata_ai` | `ai_tool`, `ai_tool_call`, `ai_pending_action`, `ai_pat` + `sys_outbox` + `sys_idempotent` |

### 2.2 Key Flow A — MCP Tool Call

1. Client sends JSON-RPC `POST /api/v1/ai/mcp` with `Authorization: Bearer plat_pat_*`.
2. Gateway forwards the request to `ai` without JWT verification (rate limiting and access logging still apply).
3. `ai` hashes the token, finds an `ACTIVE` non-expired `ai_pat` row, checks scopes, updates `last_used_at` / `last_used_ip`.
4. `tools/list` returns tools enabled, permitted by `required_roles` and visible to this user.
5. `tools/call` validates arguments against the tool's `input_schema`:
   - `R0`: execute immediately;
   - `R1`: create an `ai_pending_action` row (`PENDING`) and return it; nothing is executed yet;
   - `R2`: always rejected (`R2 tools are disabled in V1`).
6. Execution: `ai` fetches current claims from IAM, signs a 60-second JWT with `typ=ai_actor`, and calls the tool's `METHOD /path` through the gateway with that token. The gateway applies rate limiting and API call logging; the target service verifies the JWT and enforces `datascope`.
7. Every call is recorded in `ai_tool_call` (actor, tool, redacted argument summary, status, HTTP status, duration, trace id).

### 2.3 Key Flow B — Workflow AI Node

1. Engine advances to an `AI` node inside its existing transaction: inserts a `wf_ai_task` row (`PENDING`, attempt = previous + 1), sets `current_node_key`, and writes a `strata.ai.workflow.request.v1` outbox event containing only `{task_id}`.
2. After commit, the outbox dispatcher publishes the event to Kafka.
3. `ai` consumer receives the event, fetches task context from `POST /internal/workflow/ai-tasks/{id}/context` (node `ai_config`, form data, `wf_process_var` snapshot, initiator), renders the prompt, calls vLLM with structured output, optionally runs read-only tools as the initiator, validates the output against `output_schema`.
4. `ai` posts the result to `POST /internal/workflow/ai-tasks/{id}/result` with `X-Internal-Token`.
5. `workflow` verifies the task is still `PENDING`, writes the result to `wf_process_var` under the configured `result_var`, appends a `wf_process_record` row (`AI_SUGGEST`), marks the task `DONE`, then advances the instance from the AI node in a new transaction.
6. `CONDITION` edges may reference the AI result variable (for example `ai_risk.level == "HIGH"`), giving deterministic routing such as "high risk adds a finance director approval".
7. Failure or timeout follows `fail_open` (default true): the task is marked `FAILED`, no result variable is written, and the instance continues to the next node; with `fail_open=false` the instance remains at the node and an administrator may retry (`POST /api/v1/workflow/ai-tasks/{id}/retry`).

---

## 3. New Service `app/ai`

### 3.1 Directory Layout

```
app/ai/
├── cmd/main.go                             # config, DB, Kafka consumer, HTTP server, graceful shutdown
└── internal/ai/
    ├── httpapi/
    │   ├── mcp.go                          # POST /api/v1/ai/mcp (JSON-RPC 2.0)
    │   ├── pat.go                          # PAT create/list/revoke
    │   ├── action.go                       # pending actions list/get/confirm/reject
    │   ├── tool.go                         # admin tool list/update
    │   └── httpapi.go                      # route registration, health check
    ├── service/
    │   ├── mcp.go                          # initialize, tools/list, tools/call, error mapping
    │   ├── pat.go                          # issue, hash, verify, revoke, scope check
    │   ├── tool.go                         # registry lookup, role filtering, argument validation
    │   ├── executor.go                     # actor JWT minting, HTTP execution via gateway
    │   ├── action.go                       # pending-action state machine (CAS)
    │   ├── workflow.go                     # Kafka consumer, prompt rendering, result callback
    │   ├── vllm.go                         # OpenAI-compatible chat completions / tool calling
    │   └── quota.go                        # per-user Redis counters
    ├── repo/                               # ai_tool, ai_tool_call, ai_pending_action, ai_pat
    ├── model/                              # row structs and enums (risk level, status)
    └── schema/                             # restricted JSON Schema validator
```

### 3.2 External HTTP API (through gateway, user JWT unless noted)

| Method | Path | Purpose | Auth |
|---|---|---|---|
| POST | `/api/v1/ai/mcp` | MCP Streamable HTTP endpoint (JSON-RPC 2.0) | PAT (`plat_pat_*`); JWT rejected |
| POST | `/api/v1/ai/pats` | Create PAT, plaintext returned only once | Logged-in user |
| GET | `/api/v1/ai/pats` | List caller's PATs (prefix, name, scopes, expiry, last used) | Logged-in user |
| DELETE | `/api/v1/ai/pats/{id}` | Revoke caller's PAT | Logged-in user |
| GET | `/api/v1/ai/actions` | List caller's pending actions (status filter, pagination) | Logged-in user |
| GET | `/api/v1/ai/actions/{id}` | Pending action detail (tool, argument summary, expiry) | Logged-in user, same actor |
| POST | `/api/v1/ai/actions/{id}/confirm` | Confirm and execute a pending action | Logged-in user, same actor |
| POST | `/api/v1/ai/actions/{id}/reject` | Reject a pending action | Logged-in user, same actor |
| GET | `/api/v1/ai/tools` | Tool registry list with status | Administrator |
| PUT | `/api/v1/ai/tools/{name}` | Enable/disable a tool, update role allowlist | Administrator |

### 3.3 Internal APIs (not reachable through gateway)

| Service | Method & Path | Caller | Header |
|---|---|---|---|
| iam | `POST /internal/iam/claims` | ai | `X-Internal-Token` |
| workflow | `POST /internal/workflow/ai-tasks/{id}/context` | ai | `X-Internal-Token` |
| workflow | `POST /internal/workflow/ai-tasks/{id}/result` | ai | `X-Internal-Token` |

Internal routes live outside the `/api/v1/` prefix, so the gateway never proxies them. `INTERNAL_API_TOKEN` is shared through `deploy/.env` (compose) and compared in constant time; missing or mismatched header returns 401. The requests are excluded from `sys_api_log` by the existing `shouldCaptureAPILog` rule after adding `/internal/` to the skip prefixes.

### 3.4 vLLM Integration

- Request: `POST {AI_VLLM_BASE_URL}/v1/chat/completions` with `model`, `messages`, `temperature`, `max_tokens`, and for structured tasks `response_format: {"type":"json_schema","json_schema":{"name":...,"schema":...,"strict":true}}` (vLLM guided decoding).
- Agent-style node (`task_type=agent`): sends `tools` and runs a bounded tool loop (`max_tool_steps`, default 3, hard cap 5) where every tool must be `R0` and is executed as the initiator.
- Timeouts: connect/read timeout from `AI_VLLM_TIMEOUT_MS` (default 30000); one retry on transport error only (no retry on 4xx or schema validation failure).
- Configuration (environment only, no secrets in database):

| Variable | Default | Meaning |
|---|---|---|
| `AI_VLLM_BASE_URL` | — | vLLM OpenAI-compatible base URL |
| `AI_VLLM_MODEL` | — | Model name sent in requests; may be overridden per node by `ai_config.model` from an allowed list |
| `AI_VLLM_API_KEY` | empty | Optional bearer for vLLM |
| `AI_VLLM_TIMEOUT_MS` | 30000 | Per-call timeout |
| `AI_MAX_TOKENS` | 1024 | Default completion limit |
| `AI_TOOL_RESULT_MAX_BYTES` | 32768 | Truncation limit for a single tool result passed to the model |
| `INTERNAL_API_TOKEN` | — | Shared secret for internal endpoints |
| `GATEWAY_BASE_URL` | `http://gateway:8080` | Base URL used for tool execution |
| `IAM_BASE_URL`, `WORKFLOW_BASE_URL` | compose service URLs | Direct URLs for internal endpoints |

---

## 4. Workflow AI Node

### 4.1 Node Type and Configuration

- `wf_process_node.node_type` gains `AI`; new column `ai_config JSON DEFAULT NULL`.
- `NodeInput` gains `ai_config`; definition validation requires a valid `ai_config` for `AI` nodes and forbids it on other node types.
- `ai_config` example:

```json
{
  "task_type": "risk_assess",
  "model": "qwen2.5-32b-instruct",
  "prompt_template": "Assess the expense below. Amount={{form.amount}}, Category={{form.category}}, Applicant note={{form.remark}}",
  "output_schema": {
    "type": "object",
    "properties": {
      "level": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
      "summary": {"type": "string", "maxLength": 200}
    },
    "required": ["level", "summary"]
  },
  "result_var": "ai_risk",
  "tools": [],
  "max_tool_steps": 0,
  "timeout_seconds": 30,
  "fail_open": true
}
```

| Field | Rules |
|---|---|
| `task_type` | One of `summary`, `classify`, `extract`, `risk_assess`, `draft`, `agent` |
| `model` | Optional; must be empty or in the `AI_VLLM_ALLOWED_MODELS` allowlist |
| `prompt_template` | Plain text with `{{form.<field>}}` and `{{var.<key>}}` placeholders only; no expressions, no code; max 4000 characters; rendered input max 16 KB |
| `output_schema` | Restricted JSON Schema subset: `object`, `array`, `string`, `number`, `integer`, `boolean`, `enum`, `required`, `maxLength`, `minimum`, `maximum`, nesting depth <= 4 |
| `result_var` | `[a-z][a-z0-9_]{1,47}`; written to `wf_process_var`; defaults to `ai_<node_key>` |
| `tools` | Optional list of `R0` tool names; non-empty only for `task_type=agent` |
| `max_tool_steps` | 0..5; must be 0 when `tools` is empty |
| `timeout_seconds` | 5..120 |
| `fail_open` | Boolean, default true |

### 4.2 Data and State Changes in `strata_wf`

- New table `wf_ai_task`:

```sql
CREATE TABLE IF NOT EXISTS `wf_ai_task` (
  `id`                BIGINT UNSIGNED NOT NULL,
  `tenant_id`         BIGINT UNSIGNED NOT NULL,
  `inst_id`           BIGINT UNSIGNED NOT NULL,
  `node_key`          VARCHAR(64)     NOT NULL,
  `attempt`           INT             NOT NULL DEFAULT 1,
  `status`            VARCHAR(16)     NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/DONE/FAILED/CANCELED',
  `fail_open`         TINYINT(1)      NOT NULL DEFAULT 1,
  `timeout_seconds`   INT             NOT NULL DEFAULT 30,
  `model`             VARCHAR(64)              DEFAULT NULL,
  `prompt_tokens`     INT             NOT NULL DEFAULT 0,
  `completion_tokens` INT             NOT NULL DEFAULT 0,
  `duration_ms`       INT             NOT NULL DEFAULT 0,
  `result`            JSON                     DEFAULT NULL,
  `error_msg`         VARCHAR(512)             DEFAULT NULL,
  `create_time`       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_task` (`inst_id`, `node_key`, `attempt`),
  KEY `idx_ai_task_status` (`status`, `update_time`)
) ENGINE=InnoDB COMMENT='流程 AI 节点任务';
```

- Kafka topic: `strata.ai.workflow.request.v1` via `pkg/mqx.TopicFor("ai.workflow.request")` with `KAFKA_TOPIC_PREFIX=strata`; the message body carries only `task_id`, `inst_id`, `node_key`, `attempt`, `tenant_id`.
- Engine integration points:
  - `model.NodeTypeAI = "AI"`;
  - `service/def.go`: validate `AI` nodes; `AI` node does not count as an approval node (a definition still needs at least one `APPROVAL` node);
  - `service/engine.go`: `enterAINode` creates the task and outbox event; the AI node is not auto-passed in the same transaction;
  - `service/ai_task.go`: context assembly, result callback, timeout sweeper (scan every 30 s where `PENDING` and `update_time + timeout_seconds + 10s < now`), retry;
  - `repo/ai_task.go`: CRUD with `PENDING -> DONE/FAILED/CANCELED` conditional updates (rows affected = 1 guard).
- Records and variables: completion appends `wf_process_record` with action `AI_SUGGEST` and an opinion containing the task type and a short summary; the structured output is stored in `wf_process_var` under `result_var`. Rejection/resubmit rolls back to the node and creates `attempt + 1`; late callbacks for an old task id are ignored because the task id is no longer `PENDING`.

### 4.3 Front End

- Designer (`WorkflowDesignerView.vue`): new node type option `AI`, node icon, selection panel with task type, model, prompt template, result variable, timeout, fail-open switch, read-only tool multi-select (from `GET /api/v1/ai/tools` filtered to `R0`), output schema text area with JSON validation.
- Instance/task detail (`ApprovalDetailView.vue`): show AI suggestion cards (node name, task type, structured result, summary, status badges `PENDING/DONE/FAILED/fallback`) and the AI node entry in the process timeline; failed tasks show the error message and, for administrators, a retry button.
- i18n: all new labels go into `zh.json`; comments bilingual.

---

## 5. MCP Tool Gateway

### 5.1 Protocol and Endpoint

- Endpoint: `POST /api/v1/ai/mcp`; `Content-Type: application/json`; stateless Streamable HTTP (no session id); plain JSON responses in V1.
- JSON-RPC 2.0 methods: `initialize`, `notifications/initialized`, `ping`, `tools/list`, `tools/call`. Unknown method returns `-32601`; invalid params `-32602`; parse error `-32700`; internal error `-32603`.
- Protocol version: server replies with its supported version (`2025-06-18`) if the client's requested version is unsupported.
- Tool result format: `content: [{"type":"text","text":"<JSON string>"}]` plus `structuredContent` (the same JSON object); business failures return `isError: true` with a readable message, JSON-RPC level stays `result`.
- Each tool carries annotations: `readOnlyHint` (`R0` true, `R1` false), `destructiveHint: false`, `idempotentHint`.

Example `tools/call` request:

```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "method": "tools/call",
  "params": {"name": "strata_list_my_todo", "arguments": {"page": 1, "page_size": 20}}
}
```

Example `R1` response (pending confirmation):

```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "result": {
    "isError": false,
    "content": [{"type": "text", "text": "{\"status\":\"PENDING_CONFIRM\",\"action_id\":1024,\"summary\":\"Create leave draft 2027-01-10 to 2027-01-12\",\"expires_at\":\"2027-01-02T08:15:00Z\",\"confirm_url\":\"http://<web>/strata/ai-actions\"}"}],
    "structuredContent": {"status": "PENDING_CONFIRM", "action_id": 1024}
  }
}
```

### 5.2 Personal Access Token (in `strata_ai.ai_pat`)

- Format: `plat_pat_<8-char prefix>_<43-char base64url secret>` (32 random bytes). Only the prefix and SHA-256 hash are stored; plaintext is shown once at creation.
- Scopes (JSON array): `mcp:tools` (required for MCP), `tools:read` (`R0`), `tools:write` (`R1`); V1 issues `["mcp:tools","tools:read"]` by default and allows adding `tools:write`.
- Lifecycle: created by a logged-in user with name, scopes, expiry (default 30 days, max 90); list shows prefix/last-used; revoke is immediate (`status=REVOKED`).
- Verification on every MCP request: prefix lookup + constant-time hash compare + `ACTIVE` + not expired + scope check. Failures return HTTP 401 (`MCP_REQUIRES_PAT`) before JSON-RPC handling; `last_used_at`/`last_used_ip` updated at most once per minute to reduce writes.
- Claims freshness: after PAT verification, `ai` calls `POST /internal/iam/claims` with `{user_id}`; if the user is disabled/deleted or the call fails, the request is rejected (fail closed). Returned current claims are used to filter tools and to mint delegated tokens, so role and data-scope changes take effect on the next call.

### 5.3 Tool Registry (`ai_tool`)

- Seed: SQL insert script `schema/ai_seed.sql` (documented in `deploy/mysql/init/` notes) derived from `01_api_inventory.md`; administrators can toggle tools and edit `required_roles` through `/api/v1/ai/tools`.
- Risk levels: `R0` read-only (executed immediately); `R1` write (creates a pending action, requires `tools:write`, confirmation in web UI); `R2` sensitive write / approval / deletion / authorization (must stay `enabled=0` in V1; the executor rejects any `R2` call).
- Input schema is a restricted JSON Schema (same validator as workflow nodes): object with typed properties, `required`, `enum`, `minimum`/`maximum`, `maxLength`, `format: date|date-time`; unknown properties are rejected.
- Seed catalog (V1, 17 tools):

| Tool name | Risk | Target API |
|---|---|---|
| `strata_me` | R0 | GET `/api/v1/iam/me` |
| `strata_list_my_todo` | R0 | GET `/api/v1/workflow/tasks/todo` |
| `strata_list_instances` | R0 | GET `/api/v1/workflow/instances` |
| `strata_get_instance` | R0 | GET `/api/v1/workflow/instances/{id}` |
| `strata_dict_items` | R0 | GET `/api/v1/basedata/dicts/{code}/items` |
| `strata_list_leaves` | R0 | GET `/api/v1/oa/leaves` |
| `strata_get_leave` | R0 | GET `/api/v1/oa/leaves/{id}` |
| `strata_list_expenses` | R0 | GET `/api/v1/finance/expenses` |
| `strata_get_expense` | R0 | GET `/api/v1/finance/expenses/{id}` |
| `strata_operation_overview` | R0 | GET `/api/v1/operation/overview` |
| `strata_bi_overview` | R0 | GET `/api/v1/bi/overview` |
| `strata_bi_query` | R0 | GET `/api/v1/bi/query` |
| `strata_api_logs` | R0 | GET `/api/v1/basedata/api-logs` |
| `strata_api_log_stats` | R0 | GET `/api/v1/basedata/api-logs/stats` |
| `strata_action_status` | R0 | reads caller's `ai_pending_action` by id |
| `strata_create_leave_draft` | R1 | POST `/api/v1/oa/leaves` |
| `strata_create_expense_draft` | R1 | POST `/api/v1/finance/expenses` |

### 5.4 Tool Execution Identity

- `ai` signs a short-lived JWT with the shared `JWT_SECRET` (same HS256 mechanism as `authx`): `typ=ai_actor`, TTL 60 s, claims copied from the fresh IAM claims (`uid`, `usr`, `cid`, `oid`, `opath`, `roles`, `scope`, `tv`).
- Gateway accepts `typ=ai_actor` without checking the Redis session (`if claims.TokenType != "ai_actor"` guard around session verification); the token is still rate limited and written to `sys_api_log` with the actor user id.
- Target services verify the JWT and enforce `datascope` exactly as for a normal request, so row-level permissions cannot be bypassed by the model.
- Tool result limits: response body read up to `AI_TOOL_RESULT_MAX_BYTES`; sensitive fields are masked with the same key vocabulary as `apilog.go` (`password`, `token`, `secret`, `idcard` and similar); oversized text is truncated with a marker.
- Workflow AI nodes execute tools as the **initiator** of the process instance, restricted to `R0`; `R1/R2` are rejected.

### 5.5 Pending Actions (R1 write flow)

- States: `PENDING -> CONFIRMED -> EXECUTED` or `FAILED`; `PENDING -> REJECTED`; `PENDING -> EXPIRED`.
- Confirmation: only `POST /api/v1/ai/actions/{id}/confirm` with the actor's normal web JWT; the caller's `user_id` must equal `actor_user_id`; state transition uses `UPDATE ... WHERE id=? AND status='PENDING'` (rows affected = 1) to guarantee single execution.
- `confirm` executes the tool synchronously with a 30 s timeout; on success stores the redacted result summary in `ai_pending_action` and returns it to the UI; on failure the action becomes `FAILED` with the error message and is never retried automatically.
- Expiry: default 15 minutes; a background sweep marks overdue rows `EXPIRED`.
- Audit: creation, confirmation/execution and rejection each write an `ai_tool_call` row with `status` and `source_ref = action_id`.

---

## 6. Data Model and Schema Impact

### 6.1 `strata_ai` (new database, 6 tables)

```sql
CREATE DATABASE IF NOT EXISTS `strata_ai` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `strata_ai`;

CREATE TABLE IF NOT EXISTS `ai_tool` (
  `id`             BIGINT UNSIGNED NOT NULL,
  `name`           VARCHAR(64)     NOT NULL,
  `title`          VARCHAR(128)    NOT NULL,
  `description`    VARCHAR(512)    NOT NULL,
  `method`         VARCHAR(8)      NOT NULL,
  `path`           VARCHAR(255)    NOT NULL,
  `input_schema`   JSON            NOT NULL,
  `risk_level`     VARCHAR(8)      NOT NULL DEFAULT 'R0' COMMENT 'R0/R1/R2',
  `required_roles` JSON                     DEFAULT NULL,
  `scopes`         JSON                     DEFAULT NULL,
  `idempotent`     TINYINT(1)      NOT NULL DEFAULT 0,
  `enabled`        TINYINT(1)      NOT NULL DEFAULT 1,
  `sort_no`        INT             NOT NULL DEFAULT 0,
  `create_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_tool_name` (`name`)
) ENGINE=InnoDB COMMENT='AI 工具注册表';

CREATE TABLE IF NOT EXISTS `ai_tool_call` (
  `id`             BIGINT UNSIGNED NOT NULL,
  `tool_name`      VARCHAR(64)     NOT NULL,
  `actor_user_id`  BIGINT UNSIGNED NOT NULL,
  `actor_username` VARCHAR(64)              DEFAULT NULL,
  `source`         VARCHAR(16)     NOT NULL COMMENT 'MCP/WORKFLOW',
  `source_ref`     VARCHAR(64)              DEFAULT NULL,
  `args_summary`   TEXT                     DEFAULT NULL,
  `result_summary` TEXT                     DEFAULT NULL,
  `status`         VARCHAR(16)     NOT NULL COMMENT 'SUCCESS/FAILED/PENDING_CONFIRM/DENIED/REJECTED',
  `http_status`    INT             NOT NULL DEFAULT 0,
  `duration_ms`    INT             NOT NULL DEFAULT 0,
  `error_msg`      VARCHAR(512)             DEFAULT NULL,
  `trace_id`       VARCHAR(64)              DEFAULT NULL,
  `create_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_ai_call_tool_time` (`tool_name`, `create_time`),
  KEY `idx_ai_call_actor_time` (`actor_user_id`, `create_time`)
) ENGINE=InnoDB COMMENT='AI 工具调用记录';

CREATE TABLE IF NOT EXISTS `ai_pending_action` (
  `id`             BIGINT UNSIGNED NOT NULL,
  `actor_user_id`  BIGINT UNSIGNED NOT NULL,
  `actor_username` VARCHAR(64)              DEFAULT NULL,
  `tool_name`      VARCHAR(64)     NOT NULL,
  `args`           JSON            NOT NULL,
  `summary`        VARCHAR(512)    NOT NULL,
  `status`         VARCHAR(16)     NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/CONFIRMED/EXECUTED/FAILED/REJECTED/EXPIRED',
  `source`         VARCHAR(16)     NOT NULL DEFAULT 'MCP',
  `source_ref`     VARCHAR(64)              DEFAULT NULL,
  `idempotency_key` VARCHAR(64)             DEFAULT NULL,
  `result_summary` TEXT                     DEFAULT NULL,
  `error_msg`      VARCHAR(512)             DEFAULT NULL,
  `expires_at`     DATETIME(3)     NOT NULL,
  `confirmed_at`   DATETIME(3)              DEFAULT NULL,
  `executed_at`    DATETIME(3)              DEFAULT NULL,
  `create_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_action_idem` (`idempotency_key`),
  KEY `idx_ai_action_actor` (`actor_user_id`, `status`, `create_time`)
) ENGINE=InnoDB COMMENT='AI 待确认动作';

CREATE TABLE IF NOT EXISTS `ai_pat` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `user_id`       BIGINT UNSIGNED NOT NULL,
  `company_id`    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  `name`          VARCHAR(64)     NOT NULL,
  `token_prefix`  VARCHAR(16)     NOT NULL,
  `token_hash`    CHAR(64)        NOT NULL,
  `scopes`        JSON            NOT NULL,
  `status`        VARCHAR(16)     NOT NULL DEFAULT 'ACTIVE' COMMENT 'ACTIVE/REVOKED',
  `expires_at`    DATETIME(3)     NOT NULL,
  `last_used_at`  DATETIME(3)              DEFAULT NULL,
  `last_used_ip`  VARCHAR(64)              DEFAULT NULL,
  `revoked_at`    DATETIME(3)              DEFAULT NULL,
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_pat_prefix` (`token_prefix`),
  KEY `idx_ai_pat_user` (`user_id`, `status`)
) ENGINE=InnoDB COMMENT='AI 个人访问令牌';
```

- `strata_ai` also carries the conventional `sys_outbox` and `sys_idempotent`, identical to the other 10 databases.
- No partition in V1 for these tables; `ai_tool_call` indexes support later monthly partitioning if volume requires.

### 6.2 Existing Databases

| Database | Change |
|---|---|
| `strata_wf` | `wf_process_node` adds `ai_config JSON`; new table `wf_ai_task` |
| `strata_iam` | No table change; new internal endpoint `/internal/iam/claims` |
| `strata_base` | No change (`sys_api_log` already captures tool calls through the gateway) |
| Others | No change |

### 6.3 Naming and Count Impact (must be updated when implemented)

| Item | Before | After V1 |
|---|---|---|
| Services | 11 | 12 (`ai` 8091) |
| MySQL databases | 9 | 10 (`strata_ai`) |
| `schema/mysql_schema.sql` tables | 63 | 70 (`strata_ai` 6 + `strata_wf.wf_ai_task` 1) |
| With `03_notify.sql` | 66 | 73 |
| Kafka topic domain | — | `ai` (`strata.ai.workflow.request.v1`) |
| Gateway routes | 174 | 185 (174 + 1 workflow retry + 10 ai; `/internal/*` endpoints excluded) |
| Files to update together | `schema/mysql_schema.sql` + `deploy/mysql/init/01_schema.sql` (same SHA1), `deploy/docker-compose.yml`, `docs/naming_and_conventions*.md`, `00_overview*`, `01_api_inventory*`, `02_deployment_and_startup*`, `docs/README*`, READMEs |

---

## 7. Security and Governance

| Area | Measure |
|---|---|
| Identity | Gateway JWT for users; PAT for MCP; 60 s `ai_actor` JWT for tool execution; internal endpoints require `X-Internal-Token` |
| Authorization | Tool role allowlist; downstream JWT + `datascope`; `tools/list` only returns permitted tools; `R2` disabled in V1 |
| Write safety | `R1` always creates `ai_pending_action`; confirmation in web UI by same user; CAS state transition prevents double execution; expiry 15 min |
| Audit | `ai_tool_call` for every tool call; `wf_ai_task` + `wf_process_record` + `wf_process_var` for workflow AI; `sys_audit_log` for business writes; `sys_api_log` for all delegated HTTP calls |
| Prompt injection | Model output is data, never instructions; tool schemas and allowlists live in the database, never in prompts; tool results are delimited and labelled as untrusted data in the prompt; bounded tool loops and timeouts |
| Sensitive data | Tool arguments/results masked with the existing sensitive-key vocabulary before logging or passing to the model; prompt templates and rendered prompts limited in size; no raw prompt storage in V1 except through existing process variables where business data already lives |
| Quotas | Redis counters per user: tool calls per minute (default 30), LLM tokens per day (default 200000, configurable); exceeding returns a clear error |
| Availability | vLLM failure/timeout degrades per `fail_open`; `ai` unavailable leaves workflow tasks `PENDING` until the sweeper applies the fallback; MCP returns 503 JSON-RPC internal error |

---

## 8. Implementation Plan and Acceptance

### 8.1 Milestones

| Milestone | Scope | Deliverables |
|---|---|---|
| M1 — Foundation | `app/ai` skeleton, `strata_ai` DDL, tool registry with 17 tools (15 R0 + 2 R1), PAT CRUD, MCP `initialize`/`tools/list`/`tools/call`, gateway route + PAT path + `ai_actor` support, IAM internal claims endpoint, unit tests | Service compiles and runs, PAT auth works, read-only MCP calls succeed end to end |
| M2 — Workflow AI Node | `AI` node type + `ai_config`, `wf_ai_task`, engine integration + outbox event, ai consumer + vLLM client + callback, timeout sweeper, designer panel and task-detail suggestions | Expense approval with AI summary/risk node and high-risk conditional routing |
| M3 — Write Confirmation | `ai_pending_action`, confirm/reject/expire, `R1` tools, web actions page, quota counters, audit completion | R1 draft creation end to end with confirmation and audit |
| M4 — Hardening and docs | Tool admin toggle, runbook, docs/schema/compose sync, regression of existing 174 routes (Strata-Go / Strata-Web sync deferred by decision) | All documents and counts updated; acceptance record added |

> Implementation status (2027-01-02): M1-M4 are implemented in the `strata` repository (only `strata`; `Strata-Go` / `Strata-Web` were not synchronized). Acceptance: M1-M3 API E2E 48/48, workflow AI node E2E 37/37; `gofmt`, `go build`, `go vet`, `go test`, `vue-tsc` and `npm run build` all pass. See `docs/03_integration_acceptance_record.md` for details.

### 8.2 Acceptance Scenarios

1. **Workflow AI node**: expense process with `AI` risk node; mock vLLM returning `HIGH` routes through a `CONDITION` edge to an extra finance-director `APPROVAL` node; duplicate callback does not advance twice; vLLM timeout with `fail_open=true` continues without the variable and records `FAILED` + fallback; reject/resubmit creates `attempt+1` and recomputes.
2. **MCP authorization**: employee PAT `tools/list` excludes admin-only tools and all `R1` tools without `tools:write`; admin PAT sees them; revoked/expired PAT returns 401; invalid `plat_pat_` token returns 401; a `R0` query returns only data inside the user's `datascope`.
3. **Write confirmation**: `strata_create_leave_draft` returns `PENDING_CONFIRM`; no record is written before confirmation; another user confirming returns 403; double confirm executes once; confirming an expired action returns 410/EXPIRED; rejection writes audit.
4. **Audit completeness**: every MCP call has an `ai_tool_call` row; delegated tool calls appear in gateway `sys_api_log` with the actor user; workflow AI produces `wf_ai_task` + `wf_process_record` + `wf_process_var`.
5. **Regression**: existing 174 routes unchanged; `go build ./app/... ./pkg/...`, `go vet`, `go test ./app/...`, `gofmt -l` clean; schema copies share the same SHA1; `vue-tsc` and `npm run build` pass.

### 8.3 Out of Scope for V1 (next steps after acceptance)

RAG over file service documents, natural-language BI queries, streaming assistant UI, MCP resources/prompts, model-side prompt caching, multi-agent orchestration.

---

## 9. Open Items

- Allowed model list and token quota defaults must be confirmed with operations before enabling in production.
- Whether `strata_create_expense_draft` should accept attachments in V1 (likely no; attachments stay a web flow).
- Confirmation page placement: standalone `#/strata/ai-actions` page and a badge in the top bar; final decision during M3 UI design.
- Retention policy for `ai_tool_call` and `wf_ai_task` (initial proposal: 180 days, aligned with `sys_api_log` operations practice).
