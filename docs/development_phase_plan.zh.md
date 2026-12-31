---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_6e3534faf85711f191f5525400f8a581
    ReservedCode1: Ub1FQ3pQVnpXzcVzG7Ra4qtJAEP1MWEXDNhQuIaBfNFoHmAtHqxL4BbNsATF2c+5ACgwNt1yH89mSuxaHEGv4lAfu+Am7C+9Vny2Q+aioEZa5SqxZVDT+PyXPaFwqEHmcwN7WV425X+0d+IwSOYTO8komwyFQBxp1RcpyA3Glt61teIxmaC5FSfPTxU=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_6e3534faf85711f191f5525400f8a581
    ReservedCode2: Ub1FQ3pQVnpXzcVzG7Ra4qtJAEP1MWEXDNhQuIaBfNFoHmAtHqxL4BbNsATF2c+5ACgwNt1yH89mSuxaHEGv4lAfu+Am7C+9Vny2Q+aioEZa5SqxZVDT+PyXPaFwqEHmcwN7WV425X+0d+IwSOYTO8komwyFQBxp1RcpyA3Glt61teIxmaC5FSfPTxU=
---

> **中文** | [English](./development_phase_plan.md)

# 企业一体化管理平台 开发阶段计划

> 版本 v1.0 ｜ 2026-12-15 ｜ 配套《系统架构设计说明书》第 12 章细化
> 现状基线：MySQL（7 库 45 表，已初始化）、Redis、etcd、Kafka、ClickHouse、MinIO、Prometheus/Grafana/Loki/Tempo 已在本机 Docker 可用；**应用代码零行**。

## 0. 阶段划分原则

1. **先横切、后纵切**：先把所有服务共用的能力（配置、日志、ID、金额、消息、鉴权、链路）做成 `pkg`，再逐个业务域填肉。避免每个服务重复造轮子。
2. **每阶段必须有可运行的验收动作**，不以"代码写完"为完成标准，以"能跑通一条真实链路"为完成标准。
3. **依赖严格串联**：P1 是全部业务服务的前置；P2 是 OA 与 Finance 的前置；顺序不可调换。
4. **不引入未定项**：Kafka topic、MinIO bucket、ClickHouse 表命名在对应阶段开工前一次性定稿，中途不改名。

## 1. 四个里程碑

| 里程碑 | 达成标志 | 对应阶段 |
|---|---|---|
| **M1 能登录** | 浏览器打开登录页 → 拿到 Token → 受保护接口放行 → 越权被拒 → 组织数据按权限过滤 | P0 + P1 |
| **M2 能审批** | 一张请假单从提交到三级审批通过（含驳回/转办），待办与事件全链路正确 | P2 + P3 |
| **M3 能记账** | 报销单审批通过 → 预算占用 → 自动生成总账凭证 → 期间结账后锁定 | P4 |
| **M4 能看数** | 大屏指标与业务库对得上，合同与凭证对账无差异 | P5 + P6 |

## 2. 分阶段任务与验收

### P0 工程骨架（2 周）

**目标**：11 个服务全部能起容器并通过健康检查，业务逻辑为空壳。

| 交付项 | 内容 |
|---|---|
| 仓库结构 | `go.work`、`api/ app/ pkg/ schema/ deploy/ docs/`，按说明书第 13 章落地 |
| `pkg/config` | 环境变量 + etcd 配置读取，统一结构体加载与校验 |
| `pkg/dbx` | ent 初始化、sqlx 只读通道、事务封装、分页 |
| `pkg/idgen` | 雪花 ID（BIGINT UNSIGNED，禁 UUID 主键） |
| `pkg/decimals` | `shopspring/decimal` 封装，禁止 float64 进出 |
| `pkg/errcode` | 统一错误码与 HTTP/gRPC 映射 |
| `pkg/mqx` | Kafka 生产者/消费者封装，含幂等消费骨架 |
| `pkg/outbox` | `sys_outbox` 事务消息表 + 投递器（配合 `sys_idempotent`） |
| `pkg/authx` | JWT 验签中间件骨架、Casbin 加载器、数据权限下推接口（P1 填实现） |
| `pkg/otelx` | Trace/Metrics 接入 Tempo + Prometheus |
| `api/` | buf 管理的 protobuf 骨架，`iam/workflow/oa/finance/operation/bi` 各一个 `v1` 包 |
| 服务空壳 | 11 个 `app/*/main.go`：加载配置、连中间件、`/healthz` `/readyz`、etcd 注册、优雅退出 |
| Docker | 每个服务 Dockerfile（多阶段构建，distroless/scratch 运行镜像），接入 compose |

**验收**：`docker compose up -d` 后 11 个应用容器 + 10 个中间件全部 Up，`/readyz` 全 200，Prometheus 能抓到指标，Tempo 能看到服务启动链路。

---

### P1 认证、组织与权限（3.5 周）

**目标**：统一登录闭环，权限只有一个来源。

| 交付项 | 内容 |
|---|---|
| iam 数据模型 | `iam_tenant`、`iam_org`、`iam_org_closure`、`iam_user`、`iam_user_org`、`iam_role`、`iam_user_role`、`iam_permission`、`iam_role_permission`、`iam_data_scope`、`iam_sso_client`（11 表 CRUD） |
| 组织树 | 闭包表维护（新增/移动/停用级联）、`org_path` 物化、树查询 |
| 认证 | OIDC 授权码 + PKCE、JWT 签发/刷新/吊销、Redis 会话与黑名单、单点登出 |
| 权限 | Casbin 模型（RBAC + 数据权限）、菜单/接口权限、`org_path` 前缀匹配下推 |
| gateway | 路由表、JWT 验签、限流熔断、审计日志写 `platform_common.sys_audit_log` |
| basedata | `sys_dict`、`sys_dict_item`、`sys_serial`（统一单号生成，日切/段号） |
| 前端联调 | 静态原型 `login.html` / `oa-workbench.html` 接真实接口（可选） |

**验收**：登录拿 Token → 访问受保护接口 200 → 无权限角色访问 403 → 同接口不同组织用户只看到本组织数据 → 登出后 Token 立即失效。

---

### P2 流程引擎（4 周）

**目标**：自研审批引擎跑通全状态机，这是整个平台的技术攻坚点。

| 交付项 | 内容 |
|---|---|
| 数据模型 | `wf_form_def`、`wf_process_def`、`wf_process_node`、`wf_process_edge`、`wf_process_inst`、`wf_process_var`、`wf_process_task`、`wf_process_record`、`wf_process_cc`（9 表） |
| 定义与版本 | 流程定义 CRUD、DAG 校验（环路/孤立节点/必填审批人）、版本发布与在途实例版本隔离 |
| 表单引擎 | 表单定义 JSON Schema、字段校验、与流程变量映射 |
| 运行态 | 实例状态机（草稿/审批中/通过/驳回/撤销/终止）、节点推进、并行/会签、加签/转办/退回 |
| 审批人解析 | 组织负责人、指定角色、发起人上级（N 级）、表单字段指定人、跨组织审批 |
| 条件分支 | `expr-lang/expr` 表达式求值，白名单函数，超时熔断 |
| 待办 | 待办/已办/抄送查询，待办计数 |
| 事件 | `ProcessCompleted` 等结果事件走 outbox → Kafka，`bizId + processInstanceId + result` 作幂等键 |

**验收**：一张表单配置 3 级审批 → 提交 → 逐级通过 → 事件被下游正确消费；驳回重提、加签、转办、撤回各走一遍状态正确；表达式分支按变量走对路径。

---

### P3 OA 业务接入（3 周）

| 交付项 | 内容 |
|---|---|
| 数据模型 | `oa_leave`、`oa_document` |
| 请假 | 提交/草稿/撤回、与 workflow 对接、审批结果回写单据状态 |
| 公文 | 发文/收文基础流转 |
| 统一待办 | 聚合 workflow 待办 + OA 自身待办，一处入口 |
| notify | 站内信与待办推送（消费流程事件），`sys_file` 附件联调 |

**验收**：M2 达成——请假单全流程可走通，待办在 OA 工作台展示，结果事件驱动单据状态变更。

---

### P4 财务自建全流程（5 周）

| 交付项 | 内容 |
|---|---|
| 数据模型 | `fin_account`、`fin_period`、`fin_budget`、`fin_budget_exec`、`fin_invoice`、`fin_expense`、`fin_expense_item`、`fin_payment`、`fin_voucher`、`fin_voucher_entry`（10 表） |
| 报销 | 单据与明细、发票关联验真占位、审批对接 |
| 预算 | 预算编制、占用/释放/执行进度，超预算拦截 |
| 付款 | 付款申请、付款执行、与报销勾稽 |
| 总账 | 会计科目体系、借贷平衡校验、凭证自动生成（按业务事件规则） |
| 期间 | 期间开闭、结账后禁止过账、反结账权限控制 |

**验收**：M3 达成——报销审批通过 → 预算占用 → 凭证自动生成且借贷平衡 → 结账后该期间凭证不可改。

---

### P5 经营域（3 周）

| 交付项 | 内容 |
|---|---|
| 数据模型 | `op_contract`、`op_project`、`op_target`、`op_biz_data` |
| 业务 | 合同（含收款计划）、项目、经营目标、业务量填报 |
| 集成 | 与 finance 双向事件：合同收款 → 凭证；凭证回写合同执行 |
| 对账 | 合同金额 vs 凭证金额差异检查与告警 |

**验收**：合同收款生成凭证后，合同执行额与总账一致，对账零差异。

---

### P6 指标中心与 etl/大屏（3 周）

| 交付项 | 内容 |
|---|---|
| 数据模型 | `bi_metric_def`、`bi_dashboard`；ClickHouse 侧明细/聚合表（本阶段定稿命名） |
| etl | CDC（binlog）+ 业务事件消费 → 清洗 → 预聚合写 ClickHouse，水位与重跑机制 |
| bi | 指标口径定义、看板聚合 API、大屏数据 API（只读，不回写） |
| 大屏 | 静态原型 `bigscreen.html` 接真实数据 |

**验收**：M4 达成——大屏关键指标与业务库手工统计一致，口径可追溯到定义。

---

### P7 联调、压测与上线（2 周）

| 交付项 | 内容 |
|---|---|
| 压测 | 按 500 人规模、峰值 80–200 QPS 压测核心链路，出瓶颈清单 |
| 稳定性 | 慢查询治理（`long_query_time=1`）、连接池调优、缓存命中率 |
| 可观测 | Grafana 看板（业务+中间件）、Loki 日志、告警规则 |
| 运维 | 备份恢复演练（MySQL/MinIO）、灰度与回滚脚本、值班手册 |

**验收**：压测达标、备份可恢复、灰度可回滚。

## 3. 依赖与并行

```
P0 ──▶ P1 ──▶ P2 ──▶ P3 ──▶ P4 ──▶ P5 ──▶ P6 ──▶ P7
               │                │
               └── base(data) ──┴── file/notify 可提前并行（依赖 P0+P1）
```

- 单人节奏合计约 25.5 周；两人并行（一人 iam/gateway/财务，一人 workflow/OA）可压到 15–17 周。
- `file`、`notify`、`basedata` 在 P1 完成后即可与 P2 并行开发，不阻塞主链路。

## 4. 开工前需定稿的三件事

| # | 待定项 | 影响 | 建议 |
|---|---|---|---|
| 1 | **库划分口径不一致** | 说明书第 3 章写 `notify=platform_notify`、`file=platform_file`、`basedata=platform_base` 三个独立库，但 `mysql_schema.sql` 实际只建了 `platform_common` 一库（含 `sys_dict/sys_serial/sys_file/sys_audit_log/sys_outbox/sys_idempotent`）。这与"一服务一库、禁止跨库"红线冲突 | 二选一：① 按服务拆成三库，改 DDL（推荐，与红线一致）；② 承认 `platform_common` 为共享基础库，在文档中把 `basedata/file/notify` 的库归属改为共用并说明例外 |
| 2 | **Kafka topic 命名规范** | 事件契约、幂等消费、etl 消费订阅全部依赖 | 建议 `平台前缀.域.事件类型.版本`，如 `platform.workflow.process.completed.v1`；开工 P2 前定稿 |
| 3 | **MinIO bucket 与 ClickHouse 表命名** | file 服务、etl/bi 依赖 | 建议 bucket 按业务域分：`platform-file`、`platform-archive`；ClickHouse 用 `bi_detail` / `bi_agg` 两库 |

以上三项确定后，P0 可立即开工；不确定也能先写骨架，但 P1 前必须定第 1 项。

## 5. 与说明书第 12 章的对应关系

本计划的 P0–P7 与说明书章节一一对应，差异在于：把每阶段的**交付物细化到具体表、接口、`pkg` 模块**，并把验收标准从"周期完成"改为**可运行链路验收**。若后续调整阶段内容，以本文件为准并同步更新说明书第 12 章。

---
*（内容由AI生成，仅供参考）*
*（内容由AI生成，仅供参考）*
