# 企业一体化管理平台 智能体能力设计（V1）

版本：v1.0
日期：2027-01-02
状态：已实施（V1，M1–M4 于 2027-01-02 完成）
范围：流程 AI 节点 + MCP 工具网关（共用工具注册表）

> **中文** | [English](./04_ai_agent_design.md)

---

## 1. 背景、目标与范围

### 1.1 背景

平台设计时运行 11 个服务（gateway 8080、iam 8081、workflow 8082、oa 8083、finance 8084、file 8085、notify 8086、operation 8087、bi 8088、etl 8089、basedata 8090），9 个 MySQL 库（含 notify 增量共 66 张表），174 条 HTTP 路由；V1 实施后为 12 个服务（新增 `ai` 8091）、10 个 MySQL 库（73 张表）、185 条路由，并具备成熟的共享底座：JWT + Redis 会话（`authx`）、数据权限（`datascope`）、MySQL 持久层（`dbx`）、事务消息（`sys_outbox`）、消费幂等（`sys_idempotent`）、Kafka（`pkg/mqx`）、审计日志（`sys_audit_log`）、接口调用日志（`sys_api_log`），以及作为唯一审批引擎的流程中心（`workflow`）。

开放式自主 Agent 不能直接进入审批与财务流程，否则会破坏留痕、权限边界与审批链合规要求。V1 因此采用两种受控形态引入 AI，并共用一层工具能力：

1. **流程 AI 节点**：AI 作为流程定义中的确定性步骤运行（摘要、分类、抽取、风险分级、草稿生成），只产出建议与流程变量；审批、驳回与状态流转仍由人工 `APPROVAL` 节点与既有连线决定。
2. **MCP 工具网关**：将平台能力以 MCP 工具形式开放给外部 Agent（WorkBuddy、Claude、Cursor、企业自研 Agent）与内部 AI 节点，按用户委派身份执行，受工具白名单、写操作人工确认与全量审计约束。

### 1.2 目标

- 流程 AI 节点与 MCP 端点共用一套工具注册表，避免重复定义工具。
- AI 不绕过鉴权、授权、数据权限、审批规则与审计。
- 读调用均以具体用户身份执行；写调用必须人工确认；审批、驳回、删除、授权类接口在 V1 一律不上架。
- 模型层使用内网 vLLM 部署，走 OpenAI 兼容接口；模型地址与密钥只通过环境变量配置，不入库。
- 每次 AI 行为可追溯：`ai_tool_call`、`wf_ai_task`、`wf_process_record`、`wf_process_var`、下游 `sys_audit_log` 与网关 `sys_api_log`。
- 遵循仓库既有约定：一服务一库、每库自带 `sys_outbox` + `sys_idempotent`、注释双语（`中文 | English`）、文档双语、schema 副本同步。

### 1.3 非目标（V1）

- RAG / 向量库 / 文档问答。
- BI 或 ClickHouse 的自然语言转 SQL。
- 多 Agent 自由协作。
- OCR 或文档解析。
- 自动审批、驳回、删除、角色或权限变更。
- 面向终端用户的流式对话界面（MCP V1 返回普通 JSON；SSE 预留给后续助手页面）。

### 1.4 已确认决策

| 编号 | 决策项 | 结论 |
|---|---|---|
| D1 | 模型部署 | 内网 **vLLM**，OpenAI 兼容 `/v1/chat/completions`；地址、模型名与可选密钥来自环境变量 |
| D2 | 服务拓扑 | 新增 `app/ai`，端口 **8091**，前缀 `/api/v1/ai`，独立库 **`strata_ai`**（一服务一库） |
| D3 | PAT 归属 | 个人访问令牌存放于 **`strata_ai.ai_pat`**，不在 `strata_iam` 建表 |
| D4 | 流程 AI 执行方式 | 异步事件驱动：流程写任务，经 outbox + Kafka 通知 `ai`，`ai` 调 vLLM 后通过内部回调回写结果 |
| D5 | 写操作确认 | R1/R2 工具的确认/拒绝只能在平台 Web 页面由同一登录用户完成，MCP 客户端无确认能力 |
| D6 | 授权模型 | 不新增权限体系：工具级可选角色白名单 + 下游服务 JWT 校验与 `datascope`；内部 IAM 接口返回用户当前 claims |
| D7 | JSON Schema | 在 `app/ai` 用标准库实现受限子集校验器，不新增第三方依赖 |

---

## 2. 总体架构

### 2.1 组件

```
外部 MCP 客户端 ──(PAT)──┐
                         ├──► gateway :8080 ──► app/ai :8091 ──► 工具执行器 ──(actor JWT)──► gateway ──► 业务服务
Web 前端（JWT）──────────┘     (限流、调用日志)     │   MCP 端点                              │
                                                 │   PAT 鉴权 / 待确认动作                 └──► vLLM（OpenAI 兼容）
                                                 │   工具注册表 / 流程 AI 执行器
workflow :8082 ──(outbox/Kafka `strata.ai.workflow.request.v1`)──► app/ai 消费者
workflow :8082 ◄──(内部回调 `/internal/workflow/ai-tasks/{id}/result`)── app/ai
app/ai / workflow ──(内部 `/internal/iam/claims`)──► iam :8081
```

| 组件 | 职责 |
|---|---|
| `gateway` | 内置 `ai` 路由（8091）；接受 `typ=ai_actor` 短期令牌且免 Redis 会话校验；仅对 `POST /api/v1/ai/mcp` 放行 `plat_pat_*`；保持限流与接口调用日志 |
| `app/ai` | MCP 端点、工具注册表与执行器、PAT 鉴权、待确认动作状态机、流程 AI 消费执行器（Kafka 消费者）、vLLM 客户端、JSON Schema 校验器 |
| `workflow` | 新增 `AI` 节点类型；写入 `wf_ai_task`；发出请求事件；内部上下文/结果接口；超时扫描；任务详情展示 AI 输出 |
| `iam` | 新增内部接口 `/internal/iam/claims`，返回用户当前 claims（角色、数据范围、令牌版本、状态），供 PAT 与委派调用使用 |
| `strata_ai` | `ai_tool`、`ai_tool_call`、`ai_pending_action`、`ai_pat` + `sys_outbox` + `sys_idempotent` |

### 2.2 关键流程 A —— MCP 工具调用

1. 客户端携带 `Authorization: Bearer plat_pat_*` 调用 JSON-RPC `POST /api/v1/ai/mcp`。
2. 网关不做 JWT 校验直接转发给 `ai`（仍执行限流与访问日志）。
3. `ai` 对令牌做哈希，查到 `ACTIVE` 且未过期的 `ai_pat` 记录，校验 scope，更新 `last_used_at` / `last_used_ip`。
4. `tools/list` 返回已启用、满足 `required_roles` 且对当前用户可见的工具。
5. `tools/call` 按工具的 `input_schema` 校验入参：
   - `R0`：立即执行；
   - `R1`：创建 `ai_pending_action`（`PENDING`）并返回，此时不执行任何写操作；
   - `R2`：一律拒绝（V1 禁用 R2 工具）。
6. 执行：`ai` 从 IAM 获取用户当前 claims，签发 60 秒有效、`typ=ai_actor` 的 JWT，用该令牌经网关调用工具的 `METHOD /path`。网关执行限流并记录调用日志，业务服务校验 JWT 并落实 `datascope`。
7. 每次调用写入 `ai_tool_call`（操作人、工具、脱敏入参摘要、状态、HTTP 状态码、耗时、trace id）。

### 2.3 关键流程 B —— 流程 AI 节点

1. 流程引擎在既有事务内流转到 `AI` 节点：插入 `wf_ai_task`（`PENDING`，attempt 为上次 +1），设置 `current_node_key`，并写入 `strata.ai.workflow.request.v1` 的 outbox 事件（载荷只有 `{task_id}`）。
2. 事务提交后由 outbox 分发器投递到 Kafka。
3. `ai` 消费者收到事件，调用 `POST /internal/workflow/ai-tasks/{id}/context` 获取任务上下文（节点 `ai_config`、表单数据、`wf_process_var` 快照、发起人），渲染提示词，以结构化输出调用 vLLM，必要时以发起人身份执行只读工具，并按 `output_schema` 校验输出。
4. `ai` 携带 `X-Internal-Token` 回调 `POST /internal/workflow/ai-tasks/{id}/result`。
5. `workflow` 校验任务仍为 `PENDING`，把结果写入 `wf_process_var`（键为配置的 `result_var`），追加一条 `wf_process_record`（`AI_SUGGEST`），将任务置为 `DONE`，随后在新事务中从 AI 节点继续流转。
6. `CONDITION` 连线可引用 AI 结果变量（如 `ai_risk.level == "HIGH"`），实现“高风险自动加签财务总监”这类确定性路由。
7. 失败或超时按 `fail_open` 处理（默认 true）：任务置 `FAILED`，不写结果变量，实例继续流向下一节点；`fail_open=false` 时实例停留在该节点，管理员可重试（`POST /api/v1/workflow/ai-tasks/{id}/retry`）。

---

## 3. 新增服务 `app/ai`

### 3.1 目录结构

```
app/ai/
├── cmd/main.go                             # 配置、数据库、Kafka 消费者、HTTP 服务、优雅退出
└── internal/ai/
    ├── httpapi/
    │   ├── mcp.go                          # POST /api/v1/ai/mcp（JSON-RPC 2.0）
    │   ├── pat.go                          # PAT 创建/列表/吊销
    │   ├── action.go                       # 待确认动作列表/详情/确认/拒绝
    │   ├── tool.go                         # 管理员工具列表/修改
    │   └── httpapi.go                      # 路由注册、健康检查
    ├── service/
    │   ├── mcp.go                          # initialize、tools/list、tools/call、错误映射
    │   ├── pat.go                          # 签发、哈希、校验、吊销、scope 检查
    │   ├── tool.go                         # 注册表查询、角色过滤、入参校验
    │   ├── executor.go                     # 签发 actor JWT、经网关执行 HTTP 调用
    │   ├── action.go                       # 待确认动作状态机（CAS）
    │   ├── workflow.go                     # Kafka 消费、提示词渲染、结果回调
    │   ├── vllm.go                         # OpenAI 兼容 chat completions / tool calling
    │   └── quota.go                        # 基于 Redis 的按用户配额计数
    ├── repo/                               # ai_tool、ai_tool_call、ai_pending_action、ai_pat
    ├── model/                              # 行结构与枚举（风险级别、状态）
    └── schema/                             # 受限 JSON Schema 校验器
```

### 3.2 对外 HTTP 接口（经网关，除标注外均需用户 JWT）

| 方法 | 路径 | 用途 | 鉴权 |
|---|---|---|---|
| POST | `/api/v1/ai/mcp` | MCP Streamable HTTP 端点（JSON-RPC 2.0） | PAT（`plat_pat_*`）；JWT 拒绝 |
| POST | `/api/v1/ai/pats` | 创建 PAT，明文仅返回一次 | 登录用户 |
| GET | `/api/v1/ai/pats` | 查询本人 PAT（前缀、名称、scope、有效期、最近使用） | 登录用户 |
| DELETE | `/api/v1/ai/pats/{id}` | 吊销本人 PAT | 登录用户 |
| GET | `/api/v1/ai/actions` | 查询本人待确认动作（状态筛选、分页） | 登录用户 |
| GET | `/api/v1/ai/actions/{id}` | 待确认动作详情（工具、入参摘要、过期时间） | 登录用户，且为同一操作人 |
| POST | `/api/v1/ai/actions/{id}/confirm` | 确认并执行待确认动作 | 登录用户，且为同一操作人 |
| POST | `/api/v1/ai/actions/{id}/reject` | 拒绝待确认动作 | 登录用户，且为同一操作人 |
| GET | `/api/v1/ai/tools` | 工具注册表列表（含启停状态） | 管理员 |
| PUT | `/api/v1/ai/tools/{name}` | 启停工具、调整角色白名单 | 管理员 |

### 3.3 内部接口（不经网关）

| 服务 | 方法与路径 | 调用方 | 请求头 |
|---|---|---|---|
| iam | `POST /internal/iam/claims` | ai | `X-Internal-Token` |
| workflow | `POST /internal/workflow/ai-tasks/{id}/context` | ai | `X-Internal-Token` |
| workflow | `POST /internal/workflow/ai-tasks/{id}/result` | ai | `X-Internal-Token` |

内部路由位于 `/api/v1/` 前缀之外，网关不会代理。`INTERNAL_API_TOKEN` 通过 `deploy/.env`（compose）共享，服务端常量时间比对，缺失或不匹配返回 401。在 `shouldCaptureAPILog` 中把 `/internal/` 加入跳过前缀，内部调用不写入 `sys_api_log`。

### 3.4 vLLM 集成

- 请求：`POST {AI_VLLM_BASE_URL}/v1/chat/completions`，携带 `model`、`messages`、`temperature`、`max_tokens`；结构化任务附加 `response_format: {"type":"json_schema","json_schema":{"name":...,"schema":...,"strict":true}}`（vLLM 引导解码）。
- Agent 型节点（`task_type=agent`）：发送 `tools`，执行有界工具循环（`max_tool_steps` 默认 3，硬上限 5），循环内工具只允许 `R0`，且以发起人身份执行。
- 超时：连接/读取超时取 `AI_VLLM_TIMEOUT_MS`（默认 30000）；仅传输层错误重试一次，4xx 或 schema 校验失败不重试。
- 配置（仅环境变量，不入库）：

| 变量 | 默认值 | 含义 |
|---|---|---|
| `AI_VLLM_BASE_URL` | — | vLLM OpenAI 兼容服务地址 |
| `AI_VLLM_MODEL` | — | 请求中的模型名；节点 `ai_config.model` 可在白名单内覆盖 |
| `AI_VLLM_API_KEY` | 空 | vLLM 可选鉴权 |
| `AI_VLLM_TIMEOUT_MS` | 30000 | 单次调用超时 |
| `AI_MAX_TOKENS` | 1024 | 默认最大生成长度 |
| `AI_TOOL_RESULT_MAX_BYTES` | 32768 | 传给模型的单条工具结果截断上限 |
| `INTERNAL_API_TOKEN` | — | 内部接口共享密钥 |
| `GATEWAY_BASE_URL` | `http://gateway:8080` | 工具执行所用网关地址 |
| `IAM_BASE_URL`、`WORKFLOW_BASE_URL` | compose 服务地址 | 内部接口直连地址 |

---

## 4. 流程 AI 节点

### 4.1 节点类型与配置

- `wf_process_node.node_type` 新增 `AI`；新增列 `ai_config JSON DEFAULT NULL`。
- `NodeInput` 新增 `ai_config`；定义校验要求 `AI` 节点必须提供合法 `ai_config`，其他节点类型禁止携带。
- `ai_config` 示例：

```json
{
  "task_type": "risk_assess",
  "model": "qwen2.5-32b-instruct",
  "prompt_template": "请对以下费用报销单做风险分级。金额={{form.amount}}，类别={{form.category}}，申请人说明={{form.remark}}",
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

| 字段 | 规则 |
|---|---|
| `task_type` | 取值 `summary`、`classify`、`extract`、`risk_assess`、`draft`、`agent` |
| `model` | 可选；必须为空或在 `AI_VLLM_ALLOWED_MODELS` 白名单内 |
| `prompt_template` | 纯文本，仅支持 `{{form.<字段>}}` 与 `{{var.<键>}}` 占位符；不支持表达式与代码；最长 4000 字符；渲染后输入上限 16 KB |
| `output_schema` | 受限 JSON Schema 子集：`object`、`array`、`string`、`number`、`integer`、`boolean`、`enum`、`required`、`maxLength`、`minimum`、`maximum`，嵌套深度不超过 4 |
| `result_var` | 匹配 `[a-z][a-z0-9_]{1,47}`；写入 `wf_process_var`；默认 `ai_<node_key>` |
| `tools` | 可选的 `R0` 工具名列表；仅 `task_type=agent` 时允许非空 |
| `max_tool_steps` | 0..5；`tools` 为空时必须为 0 |
| `timeout_seconds` | 5..120 |
| `fail_open` | 布尔，默认 true |

### 4.2 `strata_wf` 的数据与状态变化

- 新增表 `wf_ai_task`：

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

- Kafka Topic：`strata.ai.workflow.request.v1`，通过 `pkg/mqx.TopicFor("ai.workflow.request")` 生成（`KAFKA_TOPIC_PREFIX=strata`）；消息体只带 `task_id`、`inst_id`、`node_key`、`attempt`、`tenant_id`。
- 引擎接入点：
  - `model.NodeTypeAI = "AI"`；
  - `service/def.go`：校验 `AI` 节点；`AI` 节点不计入审批节点（流程定义仍须至少包含一个 `APPROVAL` 节点）；
  - `service/engine.go`：`enterAINode` 创建任务与 outbox 事件，AI 节点不在同一事务内自动通过；
  - `service/ai_task.go`：上下文组装、结果回调、超时扫描（每 30 秒扫描 `PENDING` 且 `update_time + timeout_seconds + 10s < now` 的任务）、重试；
  - `repo/ai_task.go`：任务增删查改，状态迁移使用 `PENDING -> DONE/FAILED/CANCELED` 条件更新（以影响行数 = 1 作为守卫）。
- 记录与变量：完成后追加 `wf_process_record`（action 为 `AI_SUGGEST`，意见含任务类型与简短摘要）；结构化输出写入 `wf_process_var` 的 `result_var`。驳回/重提回到节点时创建 `attempt + 1`；旧任务的迟到回调因任务已非 `PENDING` 被忽略。

### 4.3 前端改动

- 设计器（`WorkflowDesignerView.vue`）：新增节点类型 `AI`、节点图标，选中面板支持任务类型、模型、提示词模板、结果变量、超时、失败放行开关、只读工具多选（来自 `GET /api/v1/ai/tools` 且仅 `R0`）、输出 schema 文本域（JSON 校验）。
- 实例/任务详情（`ApprovalDetailView.vue`）：展示 AI 建议卡片（节点名、任务类型、结构化结果、摘要、状态 `PENDING/DONE/FAILED/fallback`），流程时间线增加 AI 节点记录；失败任务显示错误信息，管理员可见重试按钮。
- 国际化：新增文案全部进入 `zh.json`；注释保持双语。

---

## 5. MCP 工具网关

### 5.1 协议与端点

- 端点：`POST /api/v1/ai/mcp`；`Content-Type: application/json`；无状态 Streamable HTTP（不维护 session id）；V1 返回普通 JSON。
- JSON-RPC 2.0 方法：`initialize`、`notifications/initialized`、`ping`、`tools/list`、`tools/call`。未知方法返回 `-32601`，参数错误 `-32602`，解析错误 `-32700`，内部错误 `-32603`。
- 协议版本：客户端请求的版本不受支持时，服务端返回自身支持的版本（`2025-06-18`）。
- 工具结果格式：`content: [{"type":"text","text":"<JSON 字符串>"}]` 加 `structuredContent`（同一 JSON 对象）；业务失败返回 `isError: true` 与可读消息，JSON-RPC 层仍为 `result`。
- 每个工具带注解：`readOnlyHint`（`R0` 为 true，`R1` 为 false）、`destructiveHint: false`、`idempotentHint`。

`tools/call` 请求示例：

```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "method": "tools/call",
  "params": {"name": "strata_list_my_todo", "arguments": {"page": 1, "page_size": 20}}
}
```

`R1` 待确认返回示例：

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

### 5.2 个人访问令牌（存放于 `strata_ai.ai_pat`）

- 格式：`plat_pat_<8 位前缀>_<43 位 base64url 密钥>`（32 字节随机数）。库中只存前缀与 SHA-256 哈希，明文仅在创建时展示一次。
- Scope（JSON 数组）：`mcp:tools`（MCP 必需）、`tools:read`（`R0`）、`tools:write`（`R1`）；V1 默认签发 `["mcp:tools","tools:read"]`，可额外勾选 `tools:write`。
- 生命周期：登录用户创建，填写名称、scope、有效期（默认 30 天，最长 90 天）；列表显示前缀与最近使用；吊销立即生效（`status=REVOKED`）。
- 每次 MCP 请求校验：按前缀查表 + 常量时间哈希比对 + `ACTIVE` + 未过期 + scope 校验。失败在 JSON-RPC 处理前返回 HTTP 401（`MCP_REQUIRES_PAT`）；`last_used_at`/`last_used_ip` 每分钟最多更新一次以减少写入。
- claims 实时性：PAT 校验通过后，`ai` 携带 `{user_id}` 调用 `POST /internal/iam/claims`；用户被禁用/删除或调用失败时拒绝请求（fail closed）。返回的当前 claims 用于过滤工具与签发委派令牌，因此角色与数据范围变更在下次调用即生效。

### 5.3 工具注册表（`ai_tool`）

- 初始数据：SQL 种子脚本 `schema/ai_seed.sql`（在 `deploy/mysql/init/` 说明中登记），由 `01_api_inventory.md` 整理而来；管理员可通过 `/api/v1/ai/tools` 启停工具与调整 `required_roles`。
- 风险级别：`R0` 只读（立即执行）；`R1` 写操作（创建待确认动作，需 `tools:write`，在 Web 页面确认）；`R2` 敏感写 / 审批 / 删除 / 授权（V1 必须保持 `enabled=0`，执行器拒绝任何 `R2` 调用）。
- 入参 schema 为受限 JSON Schema（与流程节点共用同一校验器）：带类型的对象属性、`required`、`enum`、`minimum`/`maximum`、`maxLength`、`format: date|date-time`；拒绝未知属性。
- 种子清单（V1，共 17 个工具）：

| 工具名 | 风险 | 目标接口 |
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
| `strata_action_status` | R0 | 按 id 读取本人的 `ai_pending_action` |
| `strata_create_leave_draft` | R1 | POST `/api/v1/oa/leaves` |
| `strata_create_expense_draft` | R1 | POST `/api/v1/finance/expenses` |

### 5.4 工具执行身份

- `ai` 使用共享 `JWT_SECRET` 签发短期 JWT（与 `authx` 同为 HS256）：`typ=ai_actor`，有效期 60 秒，claims 取自 IAM 最新返回值（`uid`、`usr`、`cid`、`oid`、`opath`、`roles`、`scope`、`tv`）。
- 网关对 `typ=ai_actor` 跳过 Redis 会话校验（在会话校验前增加 `claims.TokenType != "ai_actor"` 判断）；令牌仍受限流约束，并以操作人身份写入 `sys_api_log`。
- 目标服务按普通请求校验 JWT 并落实 `datascope`，模型无法绕过行级权限。
- 工具结果限制：响应体最多读取 `AI_TOOL_RESULT_MAX_BYTES`；敏感字段沿用 `apilog.go` 的键名词表（`password`、`token`、`secret`、`idcard` 等）脱敏；超长文本截断并标注。
- 流程 AI 节点内工具以流程**发起人**身份执行，且只允许 `R0`；`R1/R2` 一律拒绝。

### 5.5 待确认动作（R1 写流程）

- 状态：`PENDING -> CONFIRMED -> EXECUTED` 或 `FAILED`；`PENDING -> REJECTED`；`PENDING -> EXPIRED`。
- 确认：仅允许 `POST /api/v1/ai/actions/{id}/confirm`（普通 Web JWT），调用者 `user_id` 必须等于 `actor_user_id`；状态迁移使用 `UPDATE ... WHERE id=? AND status='PENDING'`（影响行数 = 1）保证只执行一次。
- 确认后同步执行工具，超时 30 秒；成功则把脱敏结果摘要写入 `ai_pending_action` 并返回前端；失败置 `FAILED` 记录错误，不自动重试。
- 过期：默认 15 分钟；后台扫描将超时记录置 `EXPIRED`。
- 审计：创建、确认执行、拒绝各写一条 `ai_tool_call`，`source_ref = action_id`。

---

## 6. 数据模型与 schema 影响

### 6.1 `strata_ai`（新库，6 张表）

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
  `id`              BIGINT UNSIGNED NOT NULL,
  `actor_user_id`   BIGINT UNSIGNED NOT NULL,
  `actor_username`  VARCHAR(64)              DEFAULT NULL,
  `tool_name`       VARCHAR(64)     NOT NULL,
  `args`            JSON            NOT NULL,
  `summary`         VARCHAR(512)    NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/CONFIRMED/EXECUTED/FAILED/REJECTED/EXPIRED',
  `source`          VARCHAR(16)     NOT NULL DEFAULT 'MCP',
  `source_ref`      VARCHAR(64)              DEFAULT NULL,
  `idempotency_key` VARCHAR(64)              DEFAULT NULL,
  `result_summary`  TEXT                     DEFAULT NULL,
  `error_msg`       VARCHAR(512)             DEFAULT NULL,
  `expires_at`      DATETIME(3)     NOT NULL,
  `confirmed_at`    DATETIME(3)              DEFAULT NULL,
  `executed_at`     DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_action_idem` (`idempotency_key`),
  KEY `idx_ai_action_actor` (`actor_user_id`, `status`, `create_time`)
) ENGINE=InnoDB COMMENT='AI 待确认动作';

CREATE TABLE IF NOT EXISTS `ai_pat` (
  `id`           BIGINT UNSIGNED NOT NULL,
  `user_id`      BIGINT UNSIGNED NOT NULL,
  `company_id`   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  `name`         VARCHAR(64)     NOT NULL,
  `token_prefix` VARCHAR(16)     NOT NULL,
  `token_hash`   CHAR(64)        NOT NULL,
  `scopes`       JSON            NOT NULL,
  `status`       VARCHAR(16)     NOT NULL DEFAULT 'ACTIVE' COMMENT 'ACTIVE/REVOKED',
  `expires_at`   DATETIME(3)     NOT NULL,
  `last_used_at` DATETIME(3)              DEFAULT NULL,
  `last_used_ip` VARCHAR(64)              DEFAULT NULL,
  `revoked_at`   DATETIME(3)              DEFAULT NULL,
  `create_time`  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_pat_prefix` (`token_prefix`),
  KEY `idx_ai_pat_user` (`user_id`, `status`)
) ENGINE=InnoDB COMMENT='AI 个人访问令牌';
```

- `strata_ai` 同样自带约定的 `sys_outbox` 与 `sys_idempotent`，与其他 10 个库一致。
- V1 这些表暂不分区；`ai_tool_call` 的索引可按后续数据量再评估按月分区。

### 6.2 既有库改动

| 库 | 改动 |
|---|---|
| `strata_wf` | `wf_process_node` 增加 `ai_config JSON`；新增表 `wf_ai_task` |
| `strata_iam` | 不改表；新增内部接口 `/internal/iam/claims` |
| `strata_base` | 不改（工具经网关的调用已由 `sys_api_log` 采集） |
| 其他 | 不改 |

### 6.3 命名与数量口径影响（实施时必须同步）

| 项目 | 实施前 | V1 实施后 |
|---|---|---|
| 服务数 | 11 | 12（`ai` 8091） |
| MySQL 库数 | 9 | 10（`strata_ai`） |
| `schema/mysql_schema.sql` 表数 | 63 | 70（`strata_ai` 6 + `strata_wf.wf_ai_task` 1） |
| 含 `03_notify.sql` | 66 | 73 |
| Kafka Topic 域 | — | `ai`（`strata.ai.workflow.request.v1`） |
| 网关路由数 | 174 | 185（174 + workflow 重试 1 + ai 10；不含 `/internal/*` 接口） |
| 需同步更新的文件 | `schema/mysql_schema.sql` 与 `deploy/mysql/init/01_schema.sql`（同 SHA1）、`deploy/docker-compose.yml`、`docs/naming_and_conventions*.md`、`00_overview*`、`01_api_inventory*`、`02_deployment_and_startup*`、`docs/README*`、中英文 README |

---

## 7. 安全与治理

| 方面 | 措施 |
|---|---|
| 身份 | 用户请求走网关 JWT；MCP 走 PAT；工具执行走 60 秒 `ai_actor` JWT；内部接口要求 `X-Internal-Token` |
| 授权 | 工具角色白名单；下游 JWT + `datascope`；`tools/list` 只返回有权限的工具；V1 禁用 `R2` |
| 写安全 | `R1` 一律创建 `ai_pending_action`；Web 页面本人确认；CAS 状态迁移防止重复执行；15 分钟过期 |
| 审计 | 工具调用写 `ai_tool_call`；流程 AI 写 `wf_ai_task`、`wf_process_record`、`wf_process_var`；业务写操作写 `sys_audit_log`；委派 HTTP 调用写 `sys_api_log` |
| 提示词注入 | 模型输出只作数据不作指令；工具 schema 与白名单存库不写入提示词；工具结果作为不可信数据隔离标注；工具循环与超时有上限 |
| 敏感数据 | 工具入参/结果在落日志与传模型前复用既有敏感键词表脱敏；提示词模板与渲染输入有大小上限；V1 不额外保存原始提示词（业务变量本身已在流程变量中） |
| 配额 | Redis 按用户计数：工具调用每分钟默认 30 次；LLM Token 每日默认 200000（可配置）；超限返回明确错误 |
| 可用性 | vLLM 失败/超时按 `fail_open` 降级；`ai` 不可用时流程任务保持 `PENDING`，由超时扫描按兜底策略处理；MCP 返回 503 JSON-RPC 内部错误 |

---

## 8. 实施计划与验收

### 8.1 里程碑

| 里程碑 | 范围 | 交付物 |
|---|---|---|
| M1 底座 | `app/ai` 骨架、`strata_ai` DDL、17 个工具（15 个 R0 + 2 个 R1）的注册表、PAT 增查删、MCP `initialize`/`tools/list`/`tools/call`、网关路由 + PAT 路径 + `ai_actor` 支持、IAM 内部 claims 接口、单元测试 | 服务可编译运行，PAT 鉴权可用，只读 MCP 调用端到端通过 |
| M2 流程 AI 节点 | `AI` 节点类型与 `ai_config`、`wf_ai_task`、引擎接入 + outbox 事件、ai 消费者 + vLLM 客户端 + 回调、超时扫描、设计器面板与任务详情建议 | 报销审批接入 AI 摘要/风险节点并按高风险条件路由 |
| M3 写操作确认 | `ai_pending_action`、确认/拒绝/过期、`R1` 工具、Web 待确认页面、配额计数、审计闭环 | R1 草稿创建端到端可用并可确认、留痕 |
| M4 加固与文档 | 工具管理启停、运维手册、schema/compose/文档同步、既有 174 路由回归（Strata-Go / Strata-Web 按决策暂不同步） | 口径全部更新，补充验收记录 |

> 实施状态（2027-01-02）：M1–M4 已在 `strata` 仓库实施完成（仅改 `strata`，未同步 `Strata-Go` / `Strata-Web`）。验收结果：M1–M3 接口 E2E 48/48、流程 AI 节点 E2E 37/37；`gofmt`、`go build`、`go vet`、`go test`、`vue-tsc` 与 `npm run build` 全部通过。详见 `docs/03_integration_acceptance_record.zh.md`。

### 8.2 验收场景

1. **流程 AI 节点**：报销流程加入 `AI` 风险节点；模拟 vLLM 返回 `HIGH`，经 `CONDITION` 连线加签财务总监 `APPROVAL` 节点；重复回调不会二次流转；vLLM 超时且 `fail_open=true` 时无变量继续流转并记录 `FAILED` 与兜底；驳回重提生成 `attempt+1` 并重新计算。
2. **MCP 授权**：普通员工 PAT 的 `tools/list` 不含管理员工具与无 `tools:write` 时的 `R1` 工具；管理员 PAT 可见；吊销/过期 PAT 返回 401；非法 `plat_pat_` 令牌返回 401；`R0` 查询只返回该用户 `datascope` 范围内的数据。
3. **写操作确认**：`strata_create_leave_draft` 返回 `PENDING_CONFIRM`；确认前不产生单据；其他用户确认返回 403；重复确认只执行一次；过期动作确认返回 410/EXPIRED；拒绝写入审计。
4. **审计完整性**：每次 MCP 调用都有 `ai_tool_call`；委派工具调用在网关 `sys_api_log` 中可见且带操作人；流程 AI 产出 `wf_ai_task` + `wf_process_record` + `wf_process_var`。
5. **回归**：既有 174 条路由不变；`go build ./app/... ./pkg/...`、`go vet`、`go test ./app/...`、`gofmt -l` 全部干净；两份 schema 同 SHA1；`vue-tsc` 与 `npm run build` 通过。

### 8.3 V1 之后的方向

文件服务文档 RAG、BI 自然语言查询、流式助手界面、MCP resources/prompts、模型侧提示缓存、多 Agent 编排。

---

## 9. 待定事项

- 允许使用的模型清单与 Token 配额默认值需在上线前与运维确认。
- `strata_create_expense_draft` 在 V1 是否接受附件（倾向不接受，附件仍走 Web）。
- 待确认页面位置：独立 `#/strata/ai-actions` 页面 + 顶栏角标；M3 前端设计时最终确定。
- `ai_tool_call` 与 `wf_ai_task` 的保留策略（初拟 180 天，与 `sys_api_log` 运维口径一致）。
