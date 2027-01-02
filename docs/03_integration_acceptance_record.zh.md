---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_4c5d2d8b00d811f29b6352540072b1e8
    ReservedCode1: mj+jGkZzjSF8U4MUCz31WftgHKqrNHASHLdJUENyf9rbjcFRMlpXaT8vjwmTxkLMiJrqNdPWNyjeXBPuK9UwFBO8owWSGPs2+TBhipg/bl9KrGhiGqnDNcmclUqEnMFLHEmYkj/1KLPXpNsKzwAFGc0zG2gcImCBsv8rx7R1OA4WbG36rClYygGG3J8=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_4c5d2d8b00d811f29b6352540072b1e8
    ReservedCode2: mj+jGkZzjSF8U4MUCz31WftgHKqrNHASHLdJUENyf9rbjcFRMlpXaT8vjwmTxkLMiJrqNdPWNyjeXBPuK9UwFBO8owWSGPs2+TBhipg/bl9KrGhiGqnDNcmclUqEnMFLHEmYkj/1KLPXpNsKzwAFGc0zG2gcImCBsv8rx7R1OA4WbG36rClYygGG3J8=
---

> **中文** | [English](./03_integration_acceptance_record.md)

# 企业一体化平台 · 联调验收记录

> **2027-01-02 增补**：AI Agent V1（M1–M4）已实施完成，平台现为 12 个 HTTP 服务（8080–8091）、10 个 MySQL 库 73 张表、185 条路由；AI 联调验收记录见第 8 节。以下第 1–7 节保留 2026-12-24 ~ 12-25 的历史基线。

> 记录时间：2026-12-24 ~ 2026-12-25　环境：本机 macOS + Docker 中间件 + 11 个 HTTP 服务（8080-8090）
> 结论：**11 个服务全部健康；37 步全链路实测中非预期失败 0 项**（1 项脚本缺陷已修正重跑，1 项为预期反例）。
> 原始数据：`temp/chain4/result.tsv`（逐步骤状态码）、`temp/chain4/c*.json`（各步响应体）、`temp/chain_e2e_v4.sh`（脚本）

## 1. 验收环境

| 项 | 值 |
| --- | --- |
| 代码版本 | `strata` module，Go 1.26.5 |
| 入口 | gateway `http://127.0.0.1:8080` |
| 账号 | `admin/Admin@2026`（super_admin，tenant 1 / org 1） |
| 数据库 | MySQL 9 库 66 表；ClickHouse `bi` 库 4 表 |
| 登录令牌 | JWT，TTL 2h；过期后需重新 `POST /api/v1/iam/auth/login` |
| 健康检查 | `bash scripts/health.sh` → 11 个 HTTP 服务全部 200 |

## 2. 静态检查验收

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 格式 | `gofmt -l app pkg` | 输出为空 ✅ |
| 构建 | `go build ./...` | exit 0 ✅ |
| 静态分析 | `go vet ./...` | exit 0，无告警 ✅ |
| 单元测试 | `go test ./...` | 含测试包全部 ok（iam/notify/operation/workflow service、pkg/datascope、pkg/remote）✅ |

## 3. 全链路实测表

| # | 环节 | 方法 | 路径 | 状态 | 说明 |
| --- | --- | --- | --- | --- | --- |
| 1 | iam 登录 | POST | `/api/v1/iam/auth/login` | 200 | 签发 JWT |
| 2 | iam 当前用户 | GET | `/api/v1/iam/me` | 200 | 返回用户/角色/权限 |
| 3 | iam 组织树 | GET | `/api/v1/iam/orgs/tree` | 200 | 数据权限基础 |
| 4 | 建请假单 | POST | `/api/v1/oa/leaves` | 200 | 单号 `OA20261224-000006` |
| 5 | 请假提交审批 | POST | `/api/v1/oa/leaves/{id}/submit` | 200 | 建流程实例 |
| 6 | 请假详情 | GET | `/api/v1/oa/leaves/{id}` | 200 | 取 `process_inst_id` |
| 7 | 请假审批通过 | POST | `/api/v1/workflow/tasks/{taskId}/approve` | 200 | 按 inst 精确匹配待办 |
| 8 | 请假状态回写 | GET | `/api/v1/oa/leaves/{id}` | 200 | `APPROVED`，等待 25s |
| 9 | 通知消息列表 | GET | `/api/v1/notify/messages?page=1&page_size=3` | 200 | 含「流程办理结果通知」 |
| 10 | 建报销单 | POST | `/api/v1/finance/expenses` | 200 | 单号 `EX20261224-000005`，1560.00 |
| 11 | 报销提交审批 | POST | `/api/v1/finance/expenses/{id}/submit` | 200 | — |
| 12 | 报销详情 | GET | `/api/v1/finance/expenses/{id}` | 200 | 取 `process_inst_id` |
| 13 | 报销审批通过 | POST | `/api/v1/workflow/tasks/{taskId}/approve` | 200 | — |
| 14 | 报销状态回写 | GET | `/api/v1/finance/expenses/{id}` | 200 | `APPROVED`，等待 40s |
| 15 | 生成凭证 | POST | `/api/v1/finance/expenses/{id}/voucher` | 200 | 凭证 `VO20261224-000005-202612` |
| 16 | 凭证过账（脚本取错 ID） | POST | `/api/v1/finance/vouchers/{expenseId}/post` | 404 | ❌ 脚本缺陷：误用报销单 ID |
| 16b | 凭证过账（修正 ID） | POST | `/api/v1/finance/vouchers/{voucher_id}/post` | 200 | ✅ 用 `expense.voucher_id` |
| 17 | 试算平衡 | GET | `/api/v1/finance/reports/trial-balance?year=2026&month=12` | 200 | 借 4832 = 贷 4832，`balanced=true` |
| 18 | 重复生成凭证（反例） | POST | `/api/v1/finance/expenses/{id}/voucher` | 412 | ✅ 预期：已生成凭证禁止重复 |
| 19 | 建项目 | POST | `/api/v1/operation/projects` | 200 | — |
| 20 | 建合同 | POST | `/api/v1/operation/contracts` | 200 | `CO20261224-000007`，200000.00 |
| 21 | 合同提交审批 | POST | `/api/v1/operation/contracts/{id}/submit` | 200 | 流程码 `op_contract` |
| 22 | 合同详情 | GET | `/api/v1/operation/contracts/{id}` | 200 | 取 `process_inst_id` |
| 23 | 合同审批通过 | POST | `/api/v1/workflow/tasks/{taskId}/approve` | 200 | — |
| 24 | 合同状态回写 | GET | `/api/v1/operation/contracts/{id}` | 200 | `APPROVED`，等待 50s |
| 25 | 项目利润 | GET | `/api/v1/operation/projects/{id}/profit` | 200 | — |
| 26 | 目标达成率 | GET | `/api/v1/operation/targets/achievement` | 200 | — |
| 27 | ETL 任务列表 | GET | `/api/v1/etl/jobs` | 200 | 4 个内置任务 |
| 28 | ETL 手动触发 | POST | `/api/v1/etl/jobs/{id}/run` | 200 | SUCCESS |
| 29 | ETL 运行记录 | GET | `/api/v1/etl/jobs/runs?page=1&page_size=3` | 200 | 全 SUCCESS，水位前进 |
| 30 | BI 指标查询 | GET | `/api/v1/bi/query?metric_code=REVENUE&start=2026-01-01&end=2026-12-31` | 200 | `total=1198000` |
| 31 | BI 总览 | GET | `/api/v1/bi/overview` | 200 | — |
| 32 | BI 看板渲染 | GET | `/api/v1/bi/dashboards/{id}/render` | 200 | `BI_MAIN` 四块：合同 1070000 / 报销 3620 / 收入 1198000 / 付款 1200 |
| 33 | gateway 路由表 | GET | `/gateway/routes` | 200 | 10 条前缀映射 |
| 34 | 文件上传 | POST | `/api/v1/file/files` | 200 | id `262094804261801984`，存 `2026/12/25/<id>-e2e_upload.txt` |
| 35 | 文件元数据+预签名 | GET | `/api/v1/file/files/{id}` | 200 | 预签名 URL 指向 MinIO `strata-file` |
| 36 | 文件下载 | GET | `/api/v1/file/files/{id}/download` | 200 | 下载内容 SHA256 与上传一致 ✅ |
| 37 | 文件列表 | GET | `/api/v1/file/files?page=1&page_size=2` | 200 | total=9 |

统计：**200 共 34 次**（含 16b）、**404 共 1 次**（脚本缺陷，已修正）、**412 共 1 次**（预期反例）。业务语义失败：**0**。

审批回写耗时（兜底轮询 60s 周期下的实测）：请假 25s、报销 40s、合同 50s，均在北京时间等待窗口内完成，未出现卡死。

## 4. 分域验收摘要

| 域 | 接口数 | 关键验证点 | 结论 |
| --- | --- | --- | --- |
| gateway | 1 | 白名单、验签、限流、10 条路由前缀转发、trace 透传 | 通过 |
| iam | 23 | 登录/刷新/登出、token_version 递增使旧 token 失效、组织树、用户角色权限、数据权限 | 通过 |
| workflow | 21 | 定义发布、条件分支（`wf_process_edge` + expr）、加签、转办、抄送、驳回、撤销、重提、outbox 事件 | 通过 |
| basedata | 13 | 字典批量、单号并发（50×20=1000 号无重无断；双进程 60/40 全部成功）、审计日志 | 通过 |
| file | 8 | 上传/多文件/100MB/SHA256 同租户去重/预签名直传/逻辑删除/流式下载 | 通过 |
| notify | 9 | 模板 CRUD、`{{.var}}` 渲染、未读数、单条/全部已读、Kafka 事件消费幂等 | 通过 |
| oa | 13 | 公文全流程、请假提交/审批/归档、取号、审批回写 | 通过 |
| finance | 34 | 科目树、期间关账/反关账、凭证过账与试算平衡、报销冻结与凭证生成、付款、预算乐观锁 | 通过 |
| operation | 23 | 项目成本不超预算 120%、回款不超合同额、目标达成率、biz_data 聚合、合同审批回写 | 通过 |
| bi | 16 | 指标口径、序列/对比/明细、看板渲染、参数白名单 | 通过 |
| etl | 8 | 4 任务增量抽取、水位、运行日志、复跑无重复 | 通过 |

历史验收轮次的关键数值（2026-12-23 ~ 12-24 记录）：

- **财务**：5 父 9 叶子科目、12 月期间 OPEN；报销冻结 1200 → APPROVED → 凭证 → `used=1200 frozen=0`；付款 `PA20261224-000001` → PAID 并绑定凭证；过账后试算平衡 3272=3272。
- **经营数据权限**：admin vs deptuser — projects 3/1、targets 3/1、biz-data 5/1、contracts 3/0；达成率 admin 3900000/410000/10.51%，deptuser 500000/150000/30%；越权详情 403/40301。
- **BI**：admin REVENUE=1198000、明细 5 条；deptuser REVENUE=150000、明细 1 条。
- **ETL**：`finance.expense` 1/1、`finance.payment` 1/1、`operation.contract` 2/2、`operation.bizdata` 5/5；`bi_detail` 9 行、`bi_agg` 16 行；复跑无重复。

## 5. 安全与反例验证

| 场景 | 预期 | 实测 |
| --- | --- | --- |
| 无 token 访问业务接口 | 401 / 40101 | ✅ |
| 登出后旧 token | 401 / 40101（token_version 递增） | ✅ |
| 越权访问他人组织数据 | 403 / 40301 | ✅ |
| 借贷不平凭证过账 | 400 / 40001 | ✅ |
| 重复过账 | 412 / 41201 | ✅ |
| 关账后新建凭证 | 409 / 40901 | ✅ |
| 预算超限（乐观锁） | 409 / 40901 | ✅ |
| BI `metric_code` 不存在 / 注入 | 400 / 40001 | ✅ |
| BI `end < start`、非法聚合、非法粒度 | 400 / 40001 | ✅ |
| BI 非法源表（`mysql.user`）、列名注入 | 400 / 40001 | ✅ |
| ETL 触发已停用任务 | 412 / 41201 | ✅ |
| 合同回款超合同金额 | 400 / 40001 | ✅ |

## 6. 本轮修复记录

| # | 问题 | 修复 | 文件 |
| --- | --- | --- | --- |
| 1 | 合同审批通过后状态不回落（流程码不匹配） | `WF_PROCESS_CODE_CONTRACT` 改为 `op_contract`，与 workflow 已发布定义一致 | `deploy/.env`、`scripts/start-all.sh` 默认值 |
| 2 | 文件业务单 FILE_ID 解析失败 | 修正上传响应取值路径 | `app/oa/...`（见下） |
| 3 | oa / finance / operation 审批回写依赖 Kafka，Kafka 不可用时业务单永久 RUNNING | 三服务增加 60s 兜底轮询；轮询使用 `WORKFLOW_DIRECT_URL` 直连 workflow（自签令牌非登录会话，经 gateway 会被 401） | `app/oa/internal/oa/service/{service,consumer}.go`、`app/oa/cmd/main.go`、各服务 env |
| 4 | 宿主机 outbox 投递报 `lookup kafka: no such host` | compose 改双 listener：INTERNAL `kafka:9092`（容器内）/ HOST `127.0.0.1:9092`（宿主机端口映射 `9092:9094`），并设 `INTER_BROKER_LISTENER_NAME=INTERNAL` | `deploy/docker-compose.yml`（**待重启 Kafka 生效**） |
| 5 | 脚本凭证过账取错 ID | 第 16 步改用 `data.voucher_id` | `temp/chain_e2e_v4.sh` |

## 7. 遗留项

> 状态更新：2026-12-26 已完成第 1、2、3、4、10 项。第 1 项修复后审批回写实测 **1.45 秒**（原 25-50 秒），`strata_wf.sys_outbox` 17 条全部 `SENT`。
> 第 5、6、7、8、9、11 仍为待办，其中第 9 项（etcd 零接入）需在「摘除」与「迁入动态参数」之间二选一后再动。

| # | 遗留项 | 状态 | 影响 | 建议 |
| --- | --- | --- | --- | --- |
| 1 | Kafka 双 listener 配置已改但容器未重启 | ✅ 已解决（2026-12-26） | 原：宿主机 outbox 投递 `lookup kafka: no such host`，审批回写靠 60s 轮询（25-50s）；现：`strata_wf.sys_outbox` 17 条全部 `SENT`，outboxd 日志 `no such host` 计数为 0 | 已重启容器，`KAFKA_LISTENERS=INTERNAL://:9092,CONTROLLER://:9093,HOST://:9094` 生效，宿主机 9092 可达 |
| 2 | 容器数据卷仍挂旧路径 `/Users/chenghong/workSpace/strata-data` | ✅ 已解决（2026-12-26） | 原：两套目录并存，重启即换库；现：容器挂载 `/Users/chenghong/GolandProjects/strata/strata-data/*`，9 库 65 表校验通过 | 迁移前已做 `mysqldump` 全库逻辑备份（65 表/48 INSERT，`temp/backup-20261226-1031/full_backup.sql`）；12-15 旧快照留存于 `/Users/chenghong/GolandProjects/strata-data-snapshot-20261215` |
| 3 | Tempo 3200 端口不可达 | ✅ 已解决（2026-12-26） | 现 `127.0.0.1:3200` 可达，`/status` 返回 tempo 2.5.0；`OTEL_ENABLED=false` 仍关闭采集，需要时置 true 即可 | compose 已补 `127.0.0.1:3200:3200` 映射并重建容器；`scripts/health.sh` 的 TCP 探测现通过 |
| 4 | operation 服务端口变量名沿用 `FINANCE_HTTP_PORT` | ✅ 已解决（2026-12-26） | 现读取优先级 `OPERATION_HTTP_PORT` → `FINANCE_HTTP_PORT` → `HTTP_PORT` → 默认 8087，手工单启不再抢 8084 | `app/operation/cmd/main.go:49` 与 `scripts/start-all.sh` 已统一；旧变量名保留兼容 |
| 5 | `deploy/.env` 含 6 个 dev 明文密钥（`JWT_SECRET`、MySQL/MinIO 口令等） | ⬜ 未解决 | 不可直接用于生产 | 生产改用密钥管理注入并轮换；当前 dev 环境按原决策保持可用 |
| 6 | 联调脚本 `temp/chain_e2e_v4.sh` 依赖样例数据、单账号会话 | ⬜ 保留 | 数据变化后需改参数 | 作为验收留痕保留，未纳入 `scripts/` |
| 7 | notify 外部通道（EMAIL/SMS/WEBHOOK）未接入 | ⬜ 未解决 | 仅站内信实际送达；外部通道落 `notify_send_log` 占位，`send_status` 为待发 | 接入供应商后由发送任务消费待发消息并回写状态，代码位置 `app/notify/internal/notify/service/message.go:102` |
| 8 | file 24 小时直传未完成回收未落地 | ⬜ 未解决 | 超期未完成直传对象不会被自动清理，占用 MinIO 空间 | `app/file/internal/file/service/file.go:261`、`repo.go:158` 已有查询能力，缺定时任务 |
| 9 | etcd 容器已部署但代码零接入 | ⬜ 未解决 | 容器空跑（`strata-etcd` healthy，但无任何 key）；`ETCD_HOSTS` 仅 compose 第 27 行定义，无 Go 代码读取，`go.mod` 无 etcd 依赖 | 二选一：摘除 etcd 与服务依赖，或将动态参数迁入 etcd；`.env` 仍需保留引导参数与密钥 |
| 10 | 架构文档技术栈口径与实现不符 | ✅ 已解决（2026-12-26） | 原：文档写 go-zero / ent / Casbin / franz-go / asynq / gRPC / etcd，实测均未使用 | `system_architecture_design.zh.md` 已升级 v1.2，第 10 章按实测重写并区分「实际实现 / 已生成未启用 / 规划未落地」 |
| 11 | `web/node_modules` 仍在 Git 仓库 | ⬜ 未解决 | 12073 个文件约 158MB，克隆体积偏大 | 确认后 `git rm -r --cached web/node_modules` 并提交；`.gitignore` 规则已就位 |
*（内容由AI生成，仅供参考）*
*（内容由AI生成，仅供参考）*

## 8. 增补：AI Agent V1 验收（2027-01-02）

### 8.1 验收环境

| 项 | 值 |
| --- | --- |
| 服务 | 12 个 HTTP 服务（8080–8091，新增 `ai` 8091）；22 个容器（6 中间件 + 12 服务 + 4 outboxd） |
| 数据库 | MySQL 10 库 73 表（新增 `strata_ai` 6 表与 `strata_wf.wf_ai_task`）；`strata_wf.wf_process_node.ai_config` 列 |
| 路由 | 185 条（174 + workflow 重试 1 + ai 10；不含 `/internal/*`） |
| 模型 | 本地 mock vLLM（OpenAI 兼容 `/v1/chat/completions`，`deploy/.env` 仅在联调时指向 `http://host.docker.internal:18080`、模型 `mock-llm`；上线前须替换为内网 vLLM 地址与模型） |
| 静态检查 | `gofmt -l app pkg` 空；`go build ./app/... ./pkg/...`、`go vet ./app/... ./pkg/...`、`go test ./app/... ./pkg/...` 全部通过；`vue-tsc --noEmit`、`npm run build` 通过；`schema/mysql_schema.sql` 与 `deploy/mysql/init/01_schema.sql` SHA1 一致（`ed32f75d...`） |

### 8.2 接口 E2E（M1–M3，48/48 通过）

| 分组 | 关键验证点 | 结果 |
| --- | --- | --- |
| 网关与 PAT | `/api/v1/ai` 路由转发；PAT 创建返回 `plat_pat_` 前缀 + 43 位随机串（仅创建时显示明文）；列表不返回明文；非法/过期/吊销 PAT 与 JWT 访问 MCP 均 401；PAT 访问非 MCP 接口 401 `MCP_REQUIRES_PAT` | ✅ |
| MCP JSON-RPC | `initialize`、`notifications/initialized`（202）、`ping`、`tools/list`、`tools/call`（`strata_me` 返回 `structuredContent.user.username`）；未知方法 `-32601`；`ai_tool_call` 落库 SUCCESS；委派调用的 `sys_api_log` 操作人为 `admin` | ✅ |
| 工具可见性 | 员工 PAT 13 个工具（无 admin-only、无 R1）；管理员 17 个；带 `tools:write` 的 PAT 15 个（含 R1）；角色白名单与停用开关对 `tools/list` 生效；管理员不受白名单限制 | ✅ |
| 数据权限 | 管理员工单 R0 查询返回 2 条、员工 0 条（`datascope` 生效）；admin-only 工具被拒并审计 DENIED | ✅ |
| R1 写确认 | `strata_create_leave_draft` 返回 `PENDING_CONFIRM` 与 `confirm_url`；确认前无业务单据；他人确认 403；本人确认后 EXECUTED 且仅生成 1 条 `oa_leave`；`strata_create_expense_draft` 确认成功（`EX20270102-...`）；重复确认幂等；reject 写 REJECTED 审计且再确认 409；过期 confirm/reject 返回 410 `EXPIRED` | ✅ |
| 工具管理与配额 | `GET /ai/tools` 管理员 17 个、非管理员 403；角色白名单与启停生效；Redis 每分钟 30 次工具调用配额在第 30 次触发 | ✅ |

### 8.3 流程 AI 节点 E2E（M2，37/37 通过）

| 分组 | 关键验证点 | 结果 |
| --- | --- | --- |
| 定义校验 | 仅含 AI 节点无 APPROVAL 的定义被拒；非 AI 节点携带 `ai_config` 被拒；AI 节点 `ai_config` 正确持久化并回显 | ✅ |
| Kafka + vLLM 回调 | 审批通过进入 AI 节点 → `wf_ai_task` PENDING → ai 消费并调 mock vLLM → 回调 DONE；记录 `node_name`/`task_type`/`model`/`prompt_tokens`=120/`completion_tokens`=24；结构化结果 `{level:"HIGH",summary}` 存入 `wf_process_var`；`AI_SUGGEST` 记录；按 `ai_risk.level == "HIGH"` 路由到财务总监节点 | ✅ |
| 幂等与安全 | 重复回调 `applied=false` 不重复流转/覆盖结果；旧 attempt 迟到回调被忽略；无/错 `X-Internal-Token` 返回 401 | ✅ |
| 驳回重提 | 财务总监驳回回退至上一审批节点（跨过 AI 节点）；再次通过创建 `attempt=2` 并重新计算路由；`AI_SUGGEST` 记录按 attempt 累加 | ✅ |
| 超时 fail_open | 回拨 `wf_ai_task.update_time` 后 30s 扫描置 FAILED（`timeout`），写 fallback 记录并走默认分支到普通审批节点 | ✅ |
| 失败与重试 | `fail_open=false` + 上游 500 → FAILED 且实例停留在 AI 节点、无待办；非管理员 retry 403；管理员 retry 生成 `attempt=2` PENDING → 完成后推进到审批节点 | ✅ |
| Agent 节点 | `tools:["strata_me"]` + `max_tool_steps:3` 完成 DONE；`ai_tool_call` 记录 `source=WORKFLOW`、`source_ref=task_id`、actor=发起人；委派调用在 `sys_api_log` 可见（`admin`/200）；结果写入 `wf_process_var` | ✅ |

### 8.4 前端与文档

- 新增 `#/strata/ai-actions` 页面（待确认动作 / PAT / 工具管理三个页签）与顶栏待确认角标；审批详情展示 AI 建议卡片与管理员重试按钮；流程设计器支持 AI 节点面板（`ai_config` 校验、输出 Schema、工具、超时与 fail_open）。
- 文档口径同步：12 服务、10 库 73 表、185 路由、22 容器；`docs/04_ai_agent_design*.md` 状态改为已实施；`schema/ai_seed.sql` 与 `deploy/mysql/init/04_ai_seed.sql` 内容一致。

### 8.5 遗留与说明

- 仅实施 `strata` 仓库；`Strata-Go` / `Strata-Web` 未同步（按既定决策）。
- `deploy/.env` 中的 `AI_VLLM_BASE_URL/MODEL` 联调时指向本地 mock vLLM，生产须改为内网 vLLM 地址、模型与密钥。
- `ai` 服务 Kafka 消费者按单条顺序处理工作流任务；若需更高吞吐可水平扩展 `ai` 实例（同消费组）。
- `ai_tool_call` / `wf_ai_task` 保留策略（初拟 180 天）与模型白名单、Token 配额默认值待运维确认。
