---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_49989c4400d811f2b7a2525400f8a581
    ReservedCode1: nXJBShEgj+gwW2EJpNdI1u9JFz9KWy6dmPXCkh6AujpBJpgTQWJ9t5+Z9fPIBpHuI9iR6s6YjkzU+BpHZgznQCohzGnmZlesQ9UIZ3M0LqLlyumzfS6XCt7rQtG3mwI6t1/3BPaFsev9BZ4o2VMHz2+/xPO+IucwSEqICa+M0mdGcOg1APAM/MLoFeI=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_49989c4400d811f2b7a2525400f8a581
    ReservedCode2: nXJBShEgj+gwW2EJpNdI1u9JFz9KWy6dmPXCkh6AujpBJpgTQWJ9t5+Z9fPIBpHuI9iR6s6YjkzU+BpHZgznQCohzGnmZlesQ9UIZ3M0LqLlyumzfS6XCt7rQtG3mwI6t1/3BPaFsev9BZ4o2VMHz2+/xPO+IucwSEqICa+M0mdGcOg1APAM/MLoFeI=
---

> **中文** | [English](./system_architecture_design.md)

# 企业一体化管理平台 系统架构设计说明书

版本：v1.2
日期：2026-12-26（v1.1 为 2026-12-15）
适用范围：OA、流程中心、财务、经营、数据大屏 五大业务域
技术栈：Go 全栈、MySQL 8.0、Docker Compose 编排

> **v1.2 修订说明**：第 10 章技术栈按实测 `go.mod` / `web/package.json` 重写，区分「实际实现 / 已生成未启用 / 规划未落地」三态，避免文档与代码口径分离。第 11 章补充数据卷实际路径与 Kafka 双 listener 生效状态。

---

## 1. 设计目标与已确认决策

### 1.1 已确认决策清单

| 编号 | 决策项 | 结论 |
|---|---|---|
| D1 | 开发语言 | Go（不使用 Java） |
| D2 | 主库 | MySQL 8.0 |
| D3 | 用户规模 | 500 人，峰值约 2000 单据/日 |
| D4 | 组织模型 | **多组织架构**（单租户、集团内多组织，组织树 + 数据权限隔离） |
| D5 | 部署方式 | Docker（Compose 编排） |
| D6 | 移动端 | **不预留**，仅 PC 端；通知只做站内信 + 邮件 |
| D7 | 财务对接 | **不对接外部 ERP**，财务自建全流程含总账核算 |

### 1.2 核心设计诉求

1. 一套系统统一登录，用户一次登录可访问全部子系统。
2. 每个业务系统是独立服务、独立数据库，可独立发布与扩容。
3. 审批能力只有一套：OA 的审批、财务的审批，全部走同一个流程服务中心。
4. 经营业务数据流向财务，财务执行数据反哺经营，形成闭环。
5. 财务完成的数据流入大屏看板，指标口径全平台唯一。

---

## 2. 总体架构

```
┌─────────────────────────── 接入层 ────────────────────────────┐
│  Nginx/Caddy（TLS 终止） → Gateway（验签 / 路由 / 限流 / 审计）  │
└───────────────────────────────────────────────────────────────┘
        │                     │                     │
┌───────▼────────┐  ┌─────────▼─────────┐  ┌────────▼──────────┐
│  IAM 认证中心   │  │ Workflow 流程中心  │  │ 业务域服务         │
│ SSO / 组织树    │  │ 引擎 / 表单 / 待办 │  │ OA                │
│ 角色 / 权限     │  │ 审批记录 / 监控    │  │ Finance           │
│ 数据权限        │  │                   │  │ Operation         │
└────────────────┘  └───────────────────┘  └────────┬──────────┘
        │                     │                     │
┌───────▼─────────────────────▼─────────────────────▼───────────┐
│ 平台能力域：notify（消息）/ file（附件）/ basedata（字典·单号）  │
│             outbox（事务消息公共库）                            │
├───────────────────────────────────────────────────────────────┤
│ 数据域：指标中心(bi) ← etl(CDC+事件) ← ClickHouse ← 业务库     │
│         大屏/看板 API（只读，绝不回写业务系统）                  │
└───────────────────────────────────────────────────────────────┘
```

分层原则：
- 接入层不做业务判断，只做路由与安全。
- 流程中心不存业务单据，业务服务不写流程流转逻辑。
- 数据域只读，指标口径由指标中心单点定义。

---

## 3. 服务清单与职责边界

| 服务 | 职责 | 明确不负责 | 独立库 |
|---|---|---|---|
| `gateway` | 路由、JWT 验签、限流熔断、审计日志、接口调用日志采集、灰度 | 业务判断 | 无（接口调用日志写入 `strata_base.sys_api_log`） |
| `iam` | 认证 SSO、用户、组织树、岗位、角色、菜单权限、数据权限、单点登出 | 业务数据 | strata_iam |
| `workflow` | 流程定义、实例、任务、表单、待办、抄送、审批记录、流程监控 | 业务单据数据 | strata_wf |
| `oa` | 公文、请假、考勤、会议、用章、通知公告 | 审批流转逻辑 | biz_oa |
| `finance` | 报销、付款、发票、预算、总账、凭证、期间结账 | 不做流程流转 | biz_finance |
| `operation` | 合同、项目、经营目标、业务量、经营分析 | 不做记账 | biz_operation |
| `bi` | 指标口径定义、看板聚合、大屏数据 API | 只读，不回写 | biz_bi |
| `etl` | CDC 与事件清洗、指标预聚合写入 ClickHouse | 不参与在线业务 | 无（ClickHouse） |
| `notify` | 站内信、邮件、待办推送（PC 端） | 不管理待办状态 | strata_notify |
| `file` | 附件上传、预览、水印、MinIO 存储 | — | strata_file |
| `basedata` | 数据字典、统一单号生成、系统参数、接口调用日志查询与统计 | — | strata_base |
| `ai` | 流程 AI 节点（vLLM 调用与回调）、MCP 工具网关（PAT、工具注册表、委派身份、R1 写操作待确认）、配额与审计 | 不做审批决策 | strata_ai |

边界红线：
1. 一个服务一个独立 database，禁止跨库查询与 join。
2. 跨服务所需数据通过 gRPC 同步查询或 Kafka 事件同步只读副本。
3. 权限只有一个来源：iam + Casbin，业务服务不得自建权限表。

### 3.1 数据库清单（10 库）

已取消原 `strata_common` 共享库，按「一服务一库」拆分为 10 个库，字符集统一 `utf8mb4` / `utf8mb4_0900_ai_ci`。DDL 唯一来源为 `schema/mysql_schema.sql`，`deploy/mysql/init/01_schema.sql` 为其同步副本。

| 序号 | 库名 | 归属服务 | 业务表数 | 主要表 |
|---|---|---|---|---|
| 1 | `strata_iam` | iam | 13 | `iam_tenant`、`iam_org`、`iam_org_closure`、`iam_user`、`iam_user_org`、`iam_role`、`iam_user_role`、`iam_permission`、`iam_role_permission`、`iam_data_scope`、`iam_sso_client` + 2 张事务表 |
| 2 | `strata_wf` | workflow | 12 | `wf_form_def`、`wf_process_def`、`wf_process_node`、`wf_process_edge`、`wf_process_inst`、`wf_process_var`、`wf_process_task`、`wf_process_record`、`wf_process_cc`、`wf_ai_task` + 2 张事务表 |
| 3 | `biz_oa` | oa | 4 | `oa_leave`、`oa_document` + 2 张事务表 |
| 4 | `biz_finance` | finance | 12 | `fin_account`、`fin_period`、`fin_budget`、`fin_budget_exec`、`fin_invoice`、`fin_expense`、`fin_expense_item`、`fin_payment`、`fin_voucher`、`fin_voucher_entry` + 2 张事务表 |
| 5 | `biz_operation` | operation | 6 | `op_contract`、`op_project`、`op_target`、`op_biz_data` + 2 张事务表 |
| 6 | `biz_bi` | bi | 5 | `bi_metric_def`、`bi_dashboard`、`etl_job` + 2 张事务表 |
| 7 | `strata_base` | basedata | 7 | `sys_dict`、`sys_dict_item`、`sys_serial`、`sys_audit_log`、`sys_api_log` + 2 张事务表 |
| 8 | `strata_file` | file | 3 | `sys_file` + 2 张事务表 |
| 9 | `strata_notify` | notify | 2（+3） | `sys_outbox`、`sys_idempotent`；`notify_template`/`notify_message`/`notify_send_log` 见 `schema/03_notify.sql` |
| 10 | `strata_ai` | ai | 6 | `ai_tool`、`ai_tool_call`、`ai_pending_action`、`ai_pat` + 2 张事务表 |

合计 10 库、70 张表（含 `03_notify.sql` 增量 3 张为 73 张）。

`sys_outbox` 与 `sys_idempotent` 的归属约定（原 `strata_common` 中的两张公共表）：

- 这两张表承担的是**本地事务消息**（业务写入与消息落库在同一本地事务内提交）与**消费幂等**（按消息去重键判重），必须与被保护的业务数据处于同一 MySQL 实例的同一事务域内，跨库就退化为分布式事务。
- 因此按「一库一份」部署：上述 10 个库各建一份 `sys_outbox`、`sys_idempotent`，共 20 张，表名不加库前缀，结构完全一致，由各服务的 `pkg/outbox` 连接本库读写。
- 同一份 outbox 投递器只扫描本库待发表，投递失败按指数退避重试后进死信；幂等表按 `bizId + processInstanceId + result` 之类业务幂等键去重，各库独立判重互不干扰。

### 3.2 命名口径（Kafka / MinIO / ClickHouse）

| 项目 | 命名规则 | 取值与示例 |
|---|---|---|
| Kafka 主题 | `strata.<域>.<事件>.v1`，域与 `app/` 目录同名 | 域：`iam` / `workflow` / `oa` / `finance` / `operation` / `bi` / `etl` / `notify` / `file` / `basedata`；示例 `strata.workflow.process.completed.v1`，环境变量 `KAFKA_TOPIC_PREFIX=strata` |
| MinIO 桶 | 固定两个桶，不按服务分桶 | `strata-file`（业务附件）、`strata-archive`（归档与导出） |
| ClickHouse | 库名与库内表名固定 | 库 `bi`；明细表 `bi_detail`；聚合表 `bi_agg` |

完整口径、变更影响面与同步修改清单见 `docs/naming_and_conventions.zh.md`。

---

## 4. 多组织模型设计

### 4.1 标识模型

每张业务表固定携带组织相关字段：

| 字段 | 含义 |
|---|---|
| `tenant_id` | 租户标识（当前单租户，值固定为 1，为长期演进保留） |
| `org_id` | 数据归属组织（组织树节点 ID） |
| `org_path` | 组织路径快照，形如 `/1/12/135/`，用于历史追溯与子树查询 |
| `created_by` | 数据创建人 |

`org_path` 的意义：组织调整（合并、拆分、人员调岗）后，历史单据仍能按当时的组织归属统计，不受当前组织树影响。

### 4.2 组织树结构

采用 **closure table（闭包表）** 方案：

- `iam_org`：组织主表，`parent_id` 构成父子关系，`path` 冗余全路径便于展示。
- `iam_org_closure`：祖先-后代关系表，每行 `(ancestor_id, descendant_id, depth)`。

优势：
- 任意深度的子树查询一条 SQL 完成：`WHERE ancestor_id = ?`
- 查上级链：`WHERE descendant_id = ? ORDER BY depth`
- 不受层级深度限制，不需要递归 CTE（MySQL 8 虽支持但性能不如闭包表）

维护：组织增删改时在同一事务内维护 closure 表，新增节点插入「自身 + 全部祖先」组合。

### 4.3 组织类型

| 类型 | 说明 | 示例 |
|---|---|---|
| `GROUP` | 集团总部 | 集团 |
| `COMPANY` | 法人公司/分公司 | 华东分公司 |
| `DEPT` | 部门 | 财务部 |
| `TEAM` | 班组/小组 | 核算一组 |

组织节点可选配置：负责人 `leader_user_id`、是否可发起单据、是否作为核算主体、成本中心编码。

### 4.4 人员与组织的关系

- 一个用户可归属多个组织（`iam_user_org`），其中一个为**主组织**用于默认数据归属。
- 角色按组织授予（`iam_user_role` 带 `org_id`）：同一用户在不同组织可担任不同角色。
- 审批人解析时以**单据组织**为基准，而非用户主组织。

### 4.5 数据权限

Casbin 输出权限表达式，由公共库 `pkg/authx` 转换为 SQL 条件下推到业务查询。

| 范围 | 语义 | 实现 |
|---|---|---|
| `SELF` | 仅本人创建或经办 | `created_by = #{uid}` |
| `DEPT` | 本组织 | `org_id = #{orgId}` |
| `DEPT_AND_SUB` | 本组织及下级 | `org_path LIKE #{orgPath}%` 或 join closure |
| `ALL` | 全租户 | 无条件 |
| `CUSTOM` | 指定组织集合 | `org_id IN (...)`，集合存于 `iam_data_scope` |

配置位置：角色维度配置默认范围，特殊场景支持用户级覆盖。

### 4.6 跨组织审批

审批人解析规则（workflow 调 iam）：

| 规则 | 说明 |
|---|---|
| `ORG_LEADER` | 单据所属组织负责人 |
| `UP_LEVEL(n)` | 沿组织树向上第 n 级组织负责人 |
| `ROLE_IN_ORG` | 指定组织内的某角色成员 |
| `ROLE_IN_SCOPE` | 数据权限范围内该角色全部成员（会签场景） |
| `INITIATOR_LEADER` | 发起人主组织负责人 |
| `USER` / `USER_LIST` | 指定人员 |

跨组织联合审批通过 `ROLE_IN_SCOPE` + 会签节点实现。

---

## 5. 统一登录与权限

### 5.1 认证流程

1. 用户访问任意子系统前端 → 未登录重定向到 iam 统一登录页。
2. iam 校验账号密码（bcrypt 存储），走 **OIDC 授权码 + PKCE**，回调目标系统并返回 `code`。
3. 目标系统用 `code` + `client_secret` 换 `access_token`（JWT，2 小时）+ `refresh_token`（7 天）。
4. JWT 载荷：`userId`、`tenantId`、`primaryOrgId`、`orgIds`、`roles`、`scope`（可访问系统列表）、`jti`。
5. gateway 本地验签并校验 Redis 会话（含 token_version 比对），不逐请求回源 iam；实际实现为 `pkg/authx` HS256 对称密钥（`JWT_SECRET`），业务服务信任网关透传的身份头，并在入口复用同一验签器。RS256 公钥验签（`deploy/certs`）为规划预留，当前代码未启用。

### 5.2 跨系统免登

已登录用户点击其他子系统时：
- 前端携带当前 `access_token` 请求 iam 换取一次性 `sso_ticket`（Redis 存 60 秒，单次消费）。
- 目标系统用 ticket 换本地会话，实现无感跳转。

### 5.3 登出与会话控制

- 主动登出：iam 写 Redis 黑名单 `jti`，广播 `UserLogout` 事件，各服务清理本地会话。
- 强制下线：管理员操作同一链路。
- 密码修改、角色变更：版本号机制（`token_version`），旧 token 自动失效。

### 5.4 权限模型

- **功能权限**：菜单 + 按钮 + API，三级编码 `系统:模块:操作`，存于 `iam_permission`。
- **数据权限**：见 4.5。
- 判定：Casbin RBAC with domains（domain = 系统 code），策略热加载。

---

## 6. 流程服务中心设计

### 6.1 定位

流程中心是**唯一审批引擎**，OA 与财务均以租户身份接入。核心原则：

> 流程引擎不存业务数据，业务服务不写流转逻辑。

发起时只传 `businessKey`（业务单号）+ `formData`（表单快照） + `流程定义 key`。流程引擎全程仅持有引用，永不直接读写业务表。

### 6.2 节点类型

| 类型 | 说明 |
|---|---|
| `START` | 开始节点 |
| `APPROVAL` | 审批节点，支持或签/会签/依次审批 |
| `CC` | 抄送节点（不阻塞流程） |
| `CONDITION` | 条件分支，`expr` 表达式求值 |
| `PARALLEL` / `PARALLEL_JOIN` | 并行分支与汇聚 |
| `SERVICE` | 自动服务节点：发事件给业务方执行，业务回写结果后继续 |
| `TIMEOUT` | 超时处理：提醒 / 自动通过 / 自动拒绝 |
| `END` | 结束节点 |

### 6.3 审批动作

通过、驳回（回退指定节点或发起人）、加签（前加签/后加签）、转办、代理、撤回、终止、催办、阅知抄送。

### 6.4 审批人解析

由 `assignee_type` + `assignee_value(JSON)` 描述，运行时调 iam 解析为具体人员列表。解析结果与组织快照一并写入 `process_task`，保证后续组织变动不影响在途任务。

### 6.5 条件表达式

统一使用 `expr-lang/expr`，可访问表单字段与流程变量：

```
amount > 10000 && deptType == "COMPANY"
```

同一表达式引擎复用于：流程分支条件、表单校验规则、指标计算公式，避免多套表达式体系。

### 6.6 版本管理

流程定义发布后生成新版本（`proc_key + version` 唯一）。在途实例锁定发起时的版本，修改流程定义不影响在途单据。

### 6.7 状态机

```
DRAFT → RUNNING → APPROVED
                → REJECTED
                → TERMINATED
                → WITHDRAWN
```

业务侧状态机与流程状态解耦：业务单据只是消费 `ProcessCompleted` 事件后更新自己的状态字段。

### 6.8 流程表单

`form_def` 存 JSON Schema（字段定义、校验规则、显隐条件），前端动态渲染。表单数据以 JSON 存于 `process_var`，可按需在业务库另存结构化副本（供查询统计）。

---

## 7. 业务域设计

### 7.1 OA

模块：公文（收文/发文/签报）、请假与出差、考勤、会议管理、用章申请、通知公告、待办工作台。

审批全部委托流程中心，OA 只做：
- 单据 CRUD 与状态展示
- 发起流程（传 businessKey）
- 消费审批结果事件更新状态
- 待办聚合展示（订阅 workflow 待办事件 + 全局待办中心）

### 7.2 财务（自建全流程，含总账）

模块划分：

| 模块 | 内容 |
|---|---|
| 费用报销 | 报销单、明细、发票关联、费用类型、审批后生成应付 |
| 付款管理 | 付款申请、付款执行、银行流水登记 |
| 发票管理 | 发票登记、查验（可选对接税务平台）、发票与单据关联 |
| 预算管理 | 年度/月度预算编制、预算占用与释放、执行率 |
| 总账核算 | 会计科目、凭证生成、凭证审核、期间结账、余额表 |
| 报表 | 科目余额表、费用明细表、现金流量简表 |

关键流程：
1. 报销单提交 → 流程中心审批
2. 审批通过 → 预算占用（超预算走特批分支）
3. 生成凭证（按费用类型映射科目）
4. 付款执行 → 凭证落账
5. 期间结账 → 锁定当月凭证

核算要点：
- 会计科目树用 `fin_account`（parent_id + level），只允许叶子科目记账。
- 凭证借贷必须平衡，生成时校验，保存后不可改只可红冲。
- 期间（`fin_period`）关闭后禁止新增/修改凭证。
- 金额一律 `DECIMAL(18,2)`，Go 侧 `shopspring/decimal`。

### 7.3 经营

模块：合同管理、项目管理、经营目标与指标、业务量台账、经营分析。

对外交互：
- 合同签订 → 发 `ContractSigned` 事件给财务生成应收计划
- 项目立项 → 发 `ProjectApproved` 事件给财务建立项目成本归集
- 接收财务回款、付款、实际成本事件 → 更新合同执行率、项目成本

### 7.4 大屏与指标中心

- **指标中心**：`bi_metric_def` 定义指标编码、名称、所属域、聚合方式、计算公式（expr）、单位、口径说明、可用维度。全平台指标只能从这里取。
- **计算链路**：业务事件 + Debezium CDC → etl 清洗 → ClickHouse 明细/汇总表 → bi API 查询。
- **时效分级**：
  - 待办、审批状态：T+0 秒级（事件驱动直推 Redis）
  - 金额类指标：T+0 分钟级（Kafka 消费增量聚合）
  - 经营分析类：T+1（凌晨汇总任务）
- **大屏只读**，带看板级 + 行级数据权限。
- **缓存**：聚合结果 Redis 缓存 30 秒，避免大屏轮询打穿 ClickHouse。

---

## 8. 交互矩阵

| 调用方 → 被调方 | 方式 | 内容 | 一致性保障 |
|---|---|---|---|
| 前端 → gateway → 各服务 | HTTP/JSON | 全部业务请求 | JWT 验签 |
| 各服务 ↔ 各服务 | gRPC | 同步查询（组织、人员、单据摘要） | context 透传超时与 traceId |
| OA / Finance → Workflow | gRPC | `Start` / `Withdraw` / `Urge` / `Query` | `businessKey` 幂等 |
| Workflow → OA / Finance | **Kafka 事件 + gRPC 补偿查询** | 审批结果事件 | outbox + 消费幂等 |
| Workflow → IAM | gRPC + 本地缓存 | 组织树、人员、角色、审批人解析 | 组织变更事件刷新缓存 |
| 各服务 → Notify | Kafka | 待办生成、催办、结果通知 | 消息去重 |
| 各服务 → File / Basedata | gRPC | 附件、单号、字典 | 号段缓存 |
| Operation → Finance | Kafka | 合同签订、项目立项、成本发生 | 事件 + T+1 对账 |
| Finance → Operation | Kafka | 回款、付款、预算执行、实际成本 | 事件 + T+1 对账 |
| Finance / OA / Operation → ETL | Kafka + CDC | 事实数据、单据状态 | 幂等写入 |
| ETL → ClickHouse → BI | 批量 + 准实时 | 指标聚合 | 幂等 upsert |
| BI → 前端大屏 | HTTP | 只读聚合结果 | Redis 缓存 |

Kafka 主题统一格式 `strata.<域>.<事件>.v1`，域取值与 `app/` 目录同名（iam / workflow / oa / finance / operation / bi / etl / notify / file / basedata），例如 `strata.workflow.process.completed.v1`、`strata.finance.voucher.posted.v1`。新事件先定域再定事件名，禁止出现 `strata_common`、`common.*` 之类的跨域共享主题。

### 8.1 审批结果事件契约

```json
{
  "eventId": "uuid-v4",
  "eventType": "ProcessCompleted",
  "tenantId": 1,
  "bizType": "OA_LEAVE | FIN_EXPENSE | OP_CONTRACT",
  "bizId": "单据号",
  "processInstanceId": "pi_20261204_0001",
  "processDefKey": "oa_leave",
  "nodeId": "n_dept_manager",
  "result": "PASS | REJECT | TERMINATE | WITHDRAW",
  "operator": "10086",
  "occurTime": "2026-12-04T10:00:00Z",
  "formDataSnapshot": { "days": 3, "reason": "事假" },
  "approvalSnapshot": [
    { "node": "部门经理", "user": "u001", "action": "APPROVE", "opinion": "同意", "time": "2026-12-04T09:30:00Z" }
  ]
}
```

业务侧幂等键：`bizId + processInstanceId + result`，落 `sys_idempotent` 表，重复投递直接丢弃。

回写失败处理：workflow 重试 3 次（指数退避）→ 进死信 → 告警 → 业务侧定时任务按 `processInstanceId` 主动调 workflow 查询对齐。

---

## 9. 数据一致性与治理红线

1. **最终一致**：所有跨服务写操作走「本地事务 + outbox 表 + 异步投递 + 消费幂等」，不使用两阶段提交。
2. **对账兜底**：经营与财务之间每日 02:00 跑差异对账，差异进异常清单人工处理。
3. **金额**：全链路 `decimal.Decimal`，数据库 `DECIMAL(18,2)`，禁止 float64。
4. **时间**：统一 UTC 存储，接口传输 ISO8601，展示层转 Asia/Shanghai。
5. **主键**：雪花 ID，`BIGINT UNSIGNED`，禁止 UUID 做主键。
6. **删除**：业务数据逻辑删除 `deleted` 标记，财务凭证只红冲不删除。
7. **字典与枚举**：状态类枚举在 Go 常量中定义，展示文案走 `basedata` 字典。
8. **审计**：所有单据的创建、修改、审批动作写 `sys_audit_log`，按月分区。接口调用日志由网关采集写入 `strata_base.sys_api_log`（同样按月分区），记录接口、接口功能、用户、访问时间、成功/失败、耗时、脱敏截断后的调用参数与返回结果，不区分租户（运维数据）；按功能/按用户统计由 basedata 接口查询。

---

## 10. 技术栈

### 10.1 实际实现（以 `go.mod` / `web/package.json` 为准，2026-12-26 核对）

| 层次 | 实际选型 | 版本 | 落地位置 |
|---|---|---|---|
| 语言 | Go | go.mod 声明 1.26.5（本机工具链 1.27.5） | 单 module `strata` |
| HTTP 服务 | 标准库 `net/http` + `ServeMux` 增强路由 | — | `pkg/` + 各 `app/*/httpapi` |
| 服务框架 | **无第三方框架**（未引入 go-zero） | — | — |
| 网关 | 自研 `app/gateway`（验签、路由表、限流、审计） | — | `app/gateway` |
| 主库 | MySQL 8.0 | `go-sql-driver/mysql` v1.10.1 | `pkg/dbx`，手写 SQL |
| 数据访问 | `database/sql` + 自研 `pkg/dbx`（分页、事务、IN 子句） | — | 未使用 ent / sqlx |
| 缓存 | Redis 7 | `redis/go-redis/v9` v9.22.0 | `pkg/` |
| 事件总线 | Kafka（KRaft 单节点，双 listener） | `segmentio/kafka-go` v0.4.51 | `pkg/mqx` |
| 流程引擎 | 自研状态机 + 表达式白名单 | `expr-lang/expr` v1.18.2 | `app/workflow` |
| 认证 | JWT | `golang-jwt/jwt/v5` v5.4.0 | `pkg/authx`、`app/iam` |
| 权限 | **自研** RBAC + 数据权限下推（未用 Casbin） | — | `app/iam`、`pkg/authx/scope.go`、`pkg/datascope` |
| 金额 | `decimal.Decimal` | `shopspring/decimal` v1.6.0 | `pkg/decimals` |
| 密码哈希 | argon2 / bcrypt | `golang.org/x/crypto` v0.59.0 | `app/iam` |
| 指标库 | ClickHouse（库 `bi`，4 表） | HTTP 接口 | `app/bi`、`app/etl` |
| 对象存储 | MinIO | `minio-go/v7` v7.4.1 | `app/file` |
| 可观测 | OpenTelemetry SDK（当前 `OTEL_ENABLED=false`） | otel v1.48.0 | `pkg/otelx` |
| 部署 | Docker Compose（10 中间件 + 宿主机跑 Go 进程） | — | `deploy/` |
| 前端 | Vue3 + Vue Router + Element Plus + Vite + TS | — | `web/` |

### 10.2 已生成契约但未用于通信

`api/` 下 6 个 proto 已通过 buf 生成到 `gen/`（12 个 `.pb.go`），但**当前服务间调用全部走 HTTP**，无 gRPC server 注册。`google.golang.org/grpc` v1.86.0 仅为生成物依赖。

### 10.3 规划中但未落地

| 项 | 状态 | 说明 |
|---|---|---|
| go-zero | 未引入 | 改用标准库，降低框架耦合 |
| ent ORM | 未引入 | 改手写 SQL，便于复杂报表与执行计划控制 |
| Casbin | 未引入 | 自研 RBAC，权限表在 `strata_iam` |
| asynq 延迟任务 | 未引入 | 催办/超时/对账目前由各服务内轮询实现 |
| etcd 配置中心 | **容器已部署、代码零接入** | `go.mod` 无 etcd 依赖，无 `etcdctl put` 脚本，`ETCD_HOSTS` 仅 compose 第 27 行定义且无代码读取；当前配置唯一来源为 `deploy/.env` → 进程环境变量 → `pkg/config` |
| gRPC 内部通信 | 未启用 | 见 10.2 |
| 移动端 | 按 D6 决议不预留 | 通知仅站内信 + 邮件 |

### 10.4 配置来源口径（重要）

```
deploy/.env  →  source  →  进程环境变量  →  pkg/config 读取并校验
```

`.env` 承担两件配置中心无法替代的事，故不会因引入 etcd/Nacos 而消失：

1. **引导参数**：compose 需在容器启动前完成 `${DATA_ROOT}`、`${JWT_SECRET:?...}` 插值；
2. **密钥**：数据库口令、JWT 密钥等，放环境变量比放配置中心明文更可控。

etcd 若后续接入，仅承担动态业务参数与配置热更新，不接管上述两类。

---

## 11. 部署方案

### 11.1 拓扑

| 节点 | 规格 | 承载 |
|---|---|---|
| app-01 | 8C16G | gateway、iam、workflow、oa、finance、operation、bi、etl、notify、file、basedata |
| data-01 | 8C32G + 500G SSD | MySQL 主、Redis、Kafka、ClickHouse、MinIO、etcd |

初期可合并在单机，按需拆分。

### 11.2 MySQL 容器化要求

- 数据目录挂载宿主独立数据盘，不使用 docker volume 存业务数据。
- `innodb_buffer_pool_size` = 物理内存 50%。
- `max_connections = 500`，应用侧连接池合计不超过 300。
- `binlog_format = ROW`、`binlog_row_image = FULL`（Debezium 依赖）。
- 慢查询日志开启，`long_query_time = 1`。
- 字符集 `utf8mb4`，排序规则 `utf8mb4_0900_ai_ci`。

### 11.3 备份

- 每日 02:30 `xtrabackup` 全备 + binlog 增量，上传 MinIO。
- 保留 30 天，每周做一次恢复演练。

### 11.4 监控

- node_exporter + cAdvisor 采集主机与容器指标。
- 业务指标：接口 QPS/延迟/错误率、待办积压量、outbox 积压量、事件消费延迟。
- 告警：审批回调失败、Kafka 消费堆积、MySQL 慢查询、磁盘使用率。

---

### 11.5 容器编排实现（2026-12-26 落地）

全部 Go 服务已容器化，与中间件统一由 `deploy/docker-compose.yml` 编排，共 **22 个容器**：
6 个中间件（mysql / redis / etcd / kafka / clickhouse / minio）+ 12 个 HTTP 服务 + 4 个 outboxd 投递器。

| 设计点 | 实现 |
|---|---|
| 镜像策略 | 单一镜像 `strata-go:local` 内含 13 个静态二进制，各服务以 `command` 指定启动哪一个，避免 13 次重复编译 |
| 构建方式 | 宿主机交叉编译（`bash go/build.sh`，`CGO_ENABLED=0` → linux/arm64）+ `alpine:3.20` 运行时，构建实测 3.5 秒；不依赖容器内拉取 Go 模块 |
| 服务发现 | compose 服务名 DNS：`mysql:3306`、`workflow:8082`、`minio:9000`、`clickhouse:9000`；容器内禁用 `127.0.0.1` |
| 网关路由 | 通过 `<SVC>_BASE_URL` 显式覆盖代码默认值（默认 `http://127.0.0.1:<port>` 在容器内指向自身），11 条路由（含 `ai`）全部指向服务名 |
| 雪花 ID | `IDGEN_NODE_ID` 逐服务唯一（gateway=1 … basedata=11、ai=12），规避多容器默认节点号 1 撞号 |
| 端口暴露 | `gateway` 为 `8080:8080` 对外；其余 `127.0.0.1:<port>:<port>` 仅宿主机调试可达 |
| 健康检查 | 各服务 `healthcheck` 用 `wget --spider /healthz`，15s 间隔、5 次重试、20s 启动宽限 |
| 运行身份 | 镜像内以非 root 用户 `app` 运行 |
| 构建上下文 | `.dockerignore` 排除 `app/ pkg/ web/ strata-data/ temp/`，避免每次构建打包近 1GB（仅保留 `go/bin/`） |

实测结论（2026-12-26 基线；2027-01-02 增补 `ai` 服务与 `strata_ai` 后为 22 个容器、12 个 HTTP 服务、11 条网关路由，全部 200）：21 个容器全部 Up，11 个 HTTP 服务全部 200，基础设施全部可达，
`strata_wf.sys_outbox` 投递状态全为 `SENT`，新建请假单审批回写耗时 **1.0 秒**。

## 12. 实施计划

| 阶段 | 内容 | 周期 |
|---|---|---|
| P0 | 仓库骨架（go.work）、CI、Docker 编排、公共库（outbox / authx / errcode / decimals） | 2 周 |
| P1 | gateway + iam + SSO + basedata + 组织树 + 数据权限 | 3.5 周 |
| P2 | workflow 引擎 + 表单 + 统一待办 | 4 周 |
| P3 | OA 业务接入 | 3 周 |
| P4 | finance 业务 + 预算 + 总账凭证 + 期间结账 | 5 周 |
| P5 | operation 业务 + 双向事件 + 对账 | 3 周 |
| P6 | 指标中心 + etl + ClickHouse + 大屏 | 3 周 |
| P7 | 联调、压测、灰度上线 | 2 周 |

合计约 25.5 周（单人节奏）。两人并行核心链路可压缩至 15-17 周。

依赖关系：P1 是全部服务的前置；P2 是 OA 与 Finance 的前置；P4 完成后 P5、P6 才能完全打通。

---

## 13. 工程目录结构

```
strata/
├── go.work
├── api/                         # protobuf 契约
│   ├── iam/v1/ workflow/v1/ oa/v1/ finance/v1/ operation/v1/ bi/v1/
├── app/
│   ├── gateway/  iam/  workflow/  oa/  finance/  operation/
│   ├── bi/  etl/  notify/  file/  basedata/
├── pkg/
│   ├── authx/        JWT 中间件 + Casbin + 数据权限下推
│   ├── outbox/       事务消息表 + 投递器
│   ├── decimals/     金额类型
│   ├── idgen/        雪花 ID
│   ├── mqx/          Kafka 生产者/消费者封装
│   ├── dbx/          ent 初始化、分页、事务
│   ├── errcode/      统一错误码
│   └── otelx/        链路与指标
├── schema/           SQL DDL 与迁移脚本
├── deploy/           docker-compose 与配置
└── docs/             本文档
```
*（内容由AI生成，仅供参考）*
*（内容由AI生成，仅供参考）*
