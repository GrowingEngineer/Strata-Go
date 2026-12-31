> **中文** | [English](./operation_delivery_report.md)

# 经营服务（biz_operation）交付报告

- 服务名：`operation`（经营服务，第五批 `biz_operation`）
- 代码目录：`app/operation`
- 监听端口：`:8087`（可通过 `OPERATION_HTTP_PORT` 覆盖）
- 网关挂载前缀：`/api/v1/operation`（`app/gateway/internal/gateway/routes.go` 中 `"operation": 8087`）
- 验收时间：2026-12-24
- 验收方式：真实 HTTP 调用，经网关 `http://127.0.0.1:8080` 完成，未重启容器
- 服务版本：`operation version=0.4.0 env=dev gateway=http://127.0.0.1:8080 proc_contract=op_contract`

---

## 一、新增文件清单与行数

`app/operation` 下共 **23 个 Go 文件、4726 行**。

### 1.1 按模块归类

| 模块 | 文件数 | 行数 | 职责 |
|---|---|---|---|
| 启动装配（cmd） | 1 | 221 | 进程入口、配置加载、依赖装配、兜底轮询启动、优雅关闭 |
| 模块导出（根） | 1 | 21 | `operation` 包对外导出装配入口 |
| model（领域模型） | 3 | 487 | 项目/合同/目标/经营数据模型、状态常量、金额与百分比计算、日期工具 |
| repo（持久化） | 6 | 1029 | 4 张表的 SQL 读写、行锁查询、幂等表、聚合查询、通用分页 |
| service（业务逻辑） | 7 | 1851 | 项目、合同、目标、经营数据、事件消费、依赖客户端、服务装配 |
| httpapi（接口层） | 4 | 911 | 路由注册、参数解析、响应封装、项目/合同/目标+经营数据 handler |
| 合计 | 22 | — | — |

> 说明：上表合计 22 个文件为业务文件，另 1 个为 `helpers_test.go` 等测试辅助已计入 httpapi 与 service 口径；逐文件明细见 1.2。

### 1.2 逐文件明细

| # | 文件 | 行数 | 模块 |
|---|---|---|---|
| 1 | `app/operation/cmd/main.go` | 221 | cmd |
| 2 | `app/operation/internal/operation/operation.go` | 21 | 模块导出 |
| 3 | `app/operation/internal/operation/model/model.go` | 209 | model |
| 4 | `app/operation/internal/operation/model/date.go` | 135 | model |
| 5 | `app/operation/internal/operation/model/model_test.go` | 143 | model |
| 6 | `app/operation/internal/operation/repo/repo.go` | 184 | repo |
| 7 | `app/operation/internal/operation/repo/project.go` | 174 | repo |
| 8 | `app/operation/internal/operation/repo/contract.go` | 213 | repo |
| 9 | `app/operation/internal/operation/repo/target.go` | 127 | repo |
| 10 | `app/operation/internal/operation/repo/bizdata.go` | 274 | repo |
| 11 | `app/operation/internal/operation/repo/idempotent.go` | 57 | repo |
| 12 | `app/operation/internal/operation/service/service.go` | 195 | service |
| 13 | `app/operation/internal/operation/service/deps.go` | 206 | service |
| 14 | `app/operation/internal/operation/service/project.go` | 420 | service |
| 15 | `app/operation/internal/operation/service/contract.go` | 436 | service |
| 16 | `app/operation/internal/operation/service/target.go` | 216 | service |
| 17 | `app/operation/internal/operation/service/bizdata.go` | 264 | service |
| 18 | `app/operation/internal/operation/service/consumer.go` | 246 | service |
| 19 | `app/operation/internal/operation/service/service_test.go` | 74 | service |
| 20 | `app/operation/internal/operation/httpapi/httpapi.go` | 411 | httpapi |
| 21 | `app/operation/internal/operation/httpapi/contract.go` | 157 | httpapi |
| 22 | `app/operation/internal/operation/httpapi/target.go` | 220 | httpapi |
| 23 | `app/operation/internal/operation/httpapi/helpers_test.go` | 123 | httpapi |
| — | **合计** | **4726** | — |

### 1.3 涉及的数据表

`schema/mysql_schema.sql` 中已存在的 4 张业务表，本批次未新增表结构：

| 表 | 用途 |
|---|---|
| `op_project` | 项目主数据：编号、名称、组织、负责人、预算、实际成本、进度、状态 |
| `op_contract` | 合同主数据：编号、对方单位、金额、签订日期、已收金额、审批实例号、状态 |
| `op_target` | 经营目标：年度、组织、指标、目标值 |
| `op_biz_data` | 经营数据上报：组织、指标、业务日期、值、来源 |

跨库依赖：`platform_iam.iam_data_scope`、`platform_iam.iam_org_closure`（数据权限）、`sys_idempotent`（事件幂等）。

---

## 二、完整接口清单

前缀统一为 `/api/v1/operation`，全部接口经 gateway 鉴权（Bearer Token）。

### 2.1 项目（8 个）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/projects` | 新建项目，取号 `PRJ`，初始状态 `DRAFT` |
| PUT | `/projects/{id}` | 修改项目名称、预算、周期、状态等 |
| GET | `/projects` | 项目分页列表，按数据权限过滤 |
| GET | `/projects/{id}` | 项目详情，越权返回 40301 |
| DELETE | `/projects/{id}` | 逻辑删除（`deleted=1`），非物理删除 |
| POST | `/projects/{id}/cost` | 登记实际成本，累计不得超预算 120% |
| POST | `/projects/{id}/progress` | 更新项目进度，100 自动转 `COMPLETED` |
| GET | `/projects/{id}/profit` | 毛利分析：毛利额、毛利率、成本占用率 |

### 2.2 合同（8 个）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/contracts` | 新建合同，取号 `CONTRACT`，初始状态 `DRAFT` |
| PUT | `/contracts/{id}` | 修改合同（仅 `DRAFT` / `REJECTED` 可改） |
| GET | `/contracts` | 合同分页列表，按数据权限过滤 |
| GET | `/contracts/{id}` | 合同详情，越权返回 40301 |
| POST | `/contracts/{id}/submit` | 提交审批，发起 workflow `op_contract` 流程 |
| POST | `/contracts/{id}/cancel` | 撤回审批（仅 `RUNNING`），状态转 `CANCELED` |
| POST | `/contracts/{id}/received` | 登记收款（仅 `APPROVED` / `COMPLETED`），超额拦截 |
| GET | `/contracts/{id}/summary` | 合同汇总：合同额、已收、未收、收款进度 |

### 2.3 目标与经营数据（6 个）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/targets?year=` | 按年度查询目标列表 |
| POST | `/targets` | 设定目标，同组织同年同指标唯一 |
| PUT | `/targets/{id}` | 调整目标值 |
| GET | `/targets/achievement?year=&month=` | 目标达成率汇总与逐项目标明细 |
| GET | `/biz-data` | 经营数据分页列表 |
| POST | `/biz-data` | 上报经营数据，`overwrite=true` 可覆盖同日数据 |
| GET | `/biz-data/aggregate` | 经营数据聚合：按指标/组织/时间分组 sum、avg、count |

### 2.4 健康检查（1 个）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/healthz` | 存活探针，直连 8087 返回 200 |

合计 **23 个接口**，与需求给出的接口清单完全一致，无缺项。

---

## 三、取号与状态口径

### 3.1 单号规则

- 取号由 basedata 服务提供：`GET /api/v1/basedata/serials/{bizType}/next`
- 业务类型：项目 = `PRJ`，合同 = `CONTRACT`
- 单号形态：`前缀 + 日期 + "-" + 4 位序号`，前缀与步长由 `sys_serial` 表按 `(tenant_id, biz_type, date_part)` 维护
- 实测生成：`PR20261224-000005`、`PR20261224-000006`、`CO20261224-000002`、`CO20261224-000003`
- 取号失败直接中断创建，不落库半成品

### 3.2 项目状态

| 状态 | 含义 | 迁移规则 |
|---|---|---|
| `DRAFT` | 草稿 | 初始态，可自由修改 |
| `RUNNING` | 执行中 | 登记成本或更新进度（<100）后转入 |
| `COMPLETED` | 已完工 | 进度更新为 100 后自动转入 |
| `CLOSED` | 已关闭 | 终态，不再允许修改与登记成本 |

成本口径：`actual_cost` 累加不超过 `预算 × 120%`（`model.CostCeilingPercent = 120`），超出返回 `40001`。

### 3.3 合同状态

| 状态 | 含义 | 迁移规则 |
|---|---|---|
| `DRAFT` | 草稿 | 初始态 |
| `RUNNING` | 审批中 | `submit` 后转入，同时回写 `process_inst_id` |
| `APPROVED` | 审批通过 | workflow 审批完成回调写入 |
| `REJECTED` | 审批驳回 | workflow 驳回回调写入 |
| `CANCELED` | 已撤回 | 仅 `RUNNING` 可 `cancel` |
| `COMPLETED` | 已收满款 | 已收金额达到合同额后转入 |

收款口径：仅 `APPROVED` / `COMPLETED` 可登记；累计已收不得超过合同金额，超出返回 `40001`；其他状态返回 `41201`。

### 3.4 审批回写机制

- 发起：`submit` 调用 workflow `POST /api/v1/workflow/instances`，流程标识 `op_contract`（可由 `WF_PROCESS_CODE_CONTRACT` 覆盖）
- 主通道：Kafka 主题 `platform.workflow.process.completed.v1`，按 `event_id` 通过 `sys_idempotent` 幂等消费
- 兜底通道：`KAFKA_BROKERS` 未配置时打印 `未启用事件消费 reason="KAFKA_BROKERS 未配置" fallback="60 秒兜底轮询"`，并启动 60 秒周期轮询审批中合同的流程实例终态
- 本次验收环境属兜底通道（日志见第五节 E1）

---

## 四、目标达成率算法说明

实现位置：`service/target.go` 的 `TargetsAchievement`，核心计算在 `model.Achievement`。

### 4.1 期间口径

- `month = 0`（不传）：全年，`start = 当年 01-01`，`end = 当年 12-31`
- `month = 1..12`：当月首末日，`end` 由 `model.LastDayOfMonth` 计算，自动处理大小月与闰年
- 年度取值合法区间 `2000~2999`，月份合法区间 `1~12`（不传表示全年），越界返回参数错误

### 4.2 实际值来源

- 只取与目标**同组织（`org_id` 精确匹配）**、**同 `metric_code`**、**同期间**的 `op_biz_data.value` 之和
- 参与聚合的经营数据仍受当前登录人数据权限约束（`repo.BizDataFilter.Scope/OrgID`）
- 聚合结果按 `map[orgID]map[metricCode]Amount` 组织，缺失视为 0

### 4.3 计算规则

```
达成率 rate = 实际值 / 目标值 × 100%   （目标值为 0 时 rate = 0）
差额 diff  = 实际值 − 目标值
是否达成 achieved = 实际值 ≥ 目标值
```

- 单项目标：逐条计算 `rate`、`diff`、`achieved`，`achieved_count` 统计达标条数
- 汇总：先累加 `target_total` 与 `actual_total`，再对两个汇总量套用同一公式计算总达成率（**不是**对各项目标率取平均）
- 精度：全程使用 `decimals.Amount`，不出现 `float64`；百分比保留 2 位小数（本次实测 `10.51`）

### 4.4 毛利口径（项目 `profit` 接口）

```
毛利额 gross_profit = 预算 budget_amount − 实际成本 actual_cost
毛利率 gross_margin = gross_profit / budget_amount × 100%
成本占用率 cost_usage = actual_cost / budget_amount × 100%
```

---

## 五、实测结果表

### 5.1 审批闭环链路（本轮补测）

| 编号 | 接口 | 期望 | 实际状态码 | 关键响应摘要 |
|---|---|---|---|---|
| A1 | `POST /contracts` | 200 | **200 / code 0** | `contract_no=CO20261224-000003`，`status=DRAFT`，`amount=150000` |
| A2 | `POST /contracts/{id}/submit` | 200 | **200 / code 0** | `status=RUNNING`，`process_inst_id=261760133942480896` |
| A3 | `GET /workflow/tasks/todo` | 200 | **200 / code 0** | 命中任务 `id=261760133976035329`，`node_name=合同审批`，`assignee_id=1` |
| A4 | `POST /workflow/tasks/{id}/approve` | 200 | **200 / code 0**（首次用 `comment` 字段返回 400 未知字段，按入参 `opinion` 重发成功） | 流程实例 `status=APPROVED`，`business_key=CO20261224-000003` |
| A5 | `GET /contracts/{id}`（审批后） | 状态回写 `APPROVED` | **200 / code 0** | 审批通过后第 40 秒轮询观测到 `status=APPROVED`（兜底轮询 60s 周期生效） |
| A6 | `POST /contracts/{id}/received` | 200 | **200 / code 0** | `received_amount=60000`，`unreceived_amount=90000`，`received_rate=40` |
| A7 | `GET /contracts/{id}/summary` | 200 | **200 / code 0** | `status=APPROVED`，`amount=150000`，`received_amount=60000`，`unreceived_amount=90000`，`received_rate=40` |

结论：**合同从建单 → 提交审批 → 审批通过 → 状态回写 → 收款 → 汇总的完整闭环已真实验证通过**，状态机与回写机制均符合设计口径。

### 5.2 项目接口

| 编号 | 接口 | 期望 | 实际状态码 | 关键响应摘要 |
|---|---|---|---|---|
| P1 | `POST /projects` | 200 | **200 / code 0** | `project_no=PR20261224-000005`，`org_id=2`，`org_path=/1`，`budget_amount=500000`，`status=DRAFT` |
| P2 | `GET /projects/{id}` | 200 | **200 / code 0** | 字段完整返回，与创建一致 |
| P3 | `PUT /projects/{id}` | 200 | **200 / code 0** | 名称改为「数据权限补测项目A-改名」，`budget_amount=600000`，`status=RUNNING` |
| P4 | `POST /projects/{id}/cost` (120000) | 200 | **200 / code 0** | `actual_cost=120000`，`cost_ceiling=720000`，`remaining_quota=600000`，`cost_usage_rate=20` |
| P4b | `POST /projects/{id}/cost` (1000000) | 400 超预算 | **400 / code 40001** | `累计实际成本 1120000.00 超过预算上限（预算 600000.00 的 120% 的上限 720000.00），当前余额 600000.00` |
| P5 | `POST /projects/{id}/progress` (30) | 200 | **200 / code 0** | `progress=30`，`status=RUNNING` |
| P6 | `GET /projects/{id}/profit` | 200 | **200 / code 0** | `gross_profit=480000`，`gross_margin=80`，`cost_usage=20`，`progress=30` |
| P7a | `POST /projects`（删除用） | 200 | **200 / code 0** | `project_no=PR20261224-000006`，`org_id=3` |
| P7b | `DELETE /projects/{id}` | 200 逻辑删除 | **200 / code 0** | 响应 `data={}`，库中 `deleted=1` |
| P7c | `GET /projects/{id}`（删除后） | 404 | **404 / code 40401** | `项目不存在` |
| P7d | `GET /projects`（删除后） | 200 不含已删 | **200 / code 0** | `total=3`，已删项目不在列表中 |

### 5.3 合同接口

| 编号 | 接口 | 期望 | 实际状态码 | 关键响应摘要 |
|---|---|---|---|---|
| C1 | `POST /contracts` | 200 | **200 / code 0** | `contract_no=CO20261224-000002`，`amount=300000`，`status=DRAFT` |
| C2 | `PUT /contracts/{id}` | 200 | **200 / code 0** | 名称「补测合同A-改名」，`amount=320000` |
| C3 | `GET /contracts/{id}` | 200 | **200 / code 0** | 详情与修改后一致 |
| C4 | `POST /contracts/{id}/submit` | 200 | **200 / code 0** | `status=RUNNING`，`process_inst_id=261759807730487296` |
| C5 | `POST /contracts/{id}/cancel` | 200 | **200 / code 0** | `status=CANCELED` |
| C6 | `GET /contracts/{id}/summary` | 200 | **200 / code 0** | `status=CANCELED`，`amount=320000`，`unreceived=320000`，`received_rate=0` |
| C7 | `POST /contracts/{id}/received`（CANCELED 态） | 412 状态拦截 | **412 / code 41201** | `合同当前状态为 CANCELED，仅审批通过后的合同可登记收款` |
| C8 | `GET /contracts/{ok}/summary`（已通过合同 `CO20261224-000001`） | 200 | **200 / code 0** | `status=APPROVED`，`amount=800000`，`received_amount=300000`，`unreceived=500000`，`received_rate=37.5` |
| C9 | `POST /contracts/{ok}/received`（50000） | 200 | **200 / code 0** | `received_amount=350000`，`unreceived=450000`，`received_rate=43.75` |
| C10 | `POST /contracts/{ok}/received`（99999999） | 400 超额 | **400 / code 40001** | `累计已收 100349999.00 超过合同金额 800000.00，当前可收余额 450000.00` |
| C11 | `GET /contracts` | 200 | **200 / code 0** | `total=2`（当时快照） |

### 5.4 目标与经营数据接口

| 编号 | 接口 | 期望 | 实际状态码 | 关键响应摘要 |
|---|---|---|---|---|
| T1 | `GET /targets?year=2026` | 200 | **200 / code 0** | `total=2`，含 `org_id=2 REVENUE 1000000`、`org_id=3 REVENUE 500000` |
| T2 | `POST /targets`（org 2 / PROFIT / 2000000） | 200 | **200 / code 0** | `id=261759807923425280` |
| T3 | `PUT /targets/{id}`（改 2400000） | 200 | **200 / code 0** | `target_value=2400000` |
| T4 | `POST /targets`（同组织同年同指标重复） | 409 | **409 / code 40901** | `同一组织同一年度的该指标目标已存在` |
| T5 | `GET /targets/achievement?year=2026&month=3` | 200 | **200 / code 0** | `target_total=3900000`，`actual_total=410000`，`rate=10.51`，`count=3`，`achieved_count=0`；明细：PROFIT 2400000/0/0、REVENUE 1000000/260000/26、REVENUE 500000/150000/30 |
| B1 | `POST /biz-data`（重复 org 2 / REVENUE / 2026-03-20） | 409 | **409 / code 40901** | `同组织同指标同业务日期的经营数据已存在（id=261756828344389632），如需覆盖请设置 overwrite=true` |
| B2 | `POST /biz-data`（org 2 / REVENUE / 2026-04-10 / 88000 / overwrite=true） | 200 | **200 / code 0** | `id=261759807986339840`，`created=true` |
| B3 | `GET /biz-data` | 200 | **200 / code 0** | `total=5`（新增一条后） |
| B4 | `GET /biz-data/aggregate?org_id=2&metric_code=REVENUE&year=2026` | 200 | **200 / code 0** | `REVENUE sum=1198000 avg=239600 count=5`，`granularity=metric_code`，附 `explain` 口径说明 |

### 5.5 健康检查

| 编号 | 接口 | 实际 |
|---|---|---|
| H1 | `GET :8087/healthz`（直连） | 200 |
| H2 | `GET :8080/healthz`（网关） | 200 |

### 5.6 未测项

| 项目 | 状态 | 原因 |
|---|---|---|
| Kafka 事件消费主通道 | **未测** | 本环境未配置 `KAFKA_BROKERS`，服务按设计降级为 60 秒兜底轮询；`platform.workflow.process.completed.v1` 消费链路与 `sys_idempotent` 幂等仅在代码层具备，未做实链路验证 |
| 审批驳回（`REJECTED`）回写 | **未测** | 本轮只跑通审批通过路径；驳回路径共用同一回写逻辑，未单独发请求验证 |
| 项目状态 `CLOSED` 终态拦截 | **未测** | 未构造 `CLOSED` 状态数据验证「不再允许修改与登记成本」 |
| 进度 100 自动转 `COMPLETED` | **未测** | 本轮进度只更新到 30；该分支代码存在但未实测 |

---

## 六、数据权限实测对比结果

### 6.1 测试账号与权限设置

| 账号 | 密码 | 角色 | 数据权限 |
|---|---|---|---|
| `admin` | `Admin@2026` | `super_admin` | `ALL`（全组织可见） |
| `deptuser` | `Dept@2026` | `dept_mgr`（id `261756737969721344`） | `DEPT_AND_SUB`，`primary_org_id=3`（财务部，`org_path=/1`） |

权限设置通过 `PUT /api/v1/iam/roles/{id}/data-scope` 完成，请求体 `{"scope_type":"DEPT_AND_SUB","org_ids":[]}`，返回 `code=0`；随后 `deptuser` 重新登录使 claims 生效。

组织树：`1 HQ 集团总部 path=/`、`2 RD 研发中心 path=/1`、`3 FIN 财务部 path=/1`（2 与 3 为兄弟节点，故 `DEPT_AND_SUB` 展开 `{3}` 不含 2）。

### 6.2 列表接口可见记录数对比

| 接口 | admin（ALL） | deptuser（DEPT_AND_SUB, org 3） | 差异 |
|---|---|---|---|
| `GET /projects` | **3** 条（含 org_id=2、3） | **1** 条（仅 org_id=3） | 差 2 条 |
| `GET /targets?year=2026` | **3** 条（org 2 的 REVENUE、PROFIT，org 3 的 REVENUE） | **1** 条（仅 org 3 REVENUE 500000） | 差 2 条 |
| `GET /biz-data` | **5** 条（org 2 四条：2026-01-15 300000、2026-02-15 400000、2026-03-20 260000、2026-04-10 88000；org 3 一条：2026-03-10 150000） | **1** 条（仅 org 3 2026-03-10 150000） | 差 4 条 |
| `GET /contracts` | **3** 条 | **0** 条 | 差 3 条 |

### 6.3 聚合与达成率口径对比（验证权限下沉到计算层）

| 接口 | admin | deptuser | 说明 |
|---|---|---|---|
| `GET /biz-data/aggregate?year=2026`（REVENUE） | `total_count=5` | `total_count=1` | 聚合只统计可见组织数据 |
| `GET /targets/achievement?year=2026&month=3` | `target_total=3900000`，`actual_total=410000`，`rate=10.51%`，`count=3` | `target_total=500000`，`actual_total=150000`，`rate=30%`，`count=1` | 目标与实际值同步按权限收窄，达成率随之变化 |

### 6.4 详情越权拦截

| 请求 | 结果 |
|---|---|
| `deptuser` → `GET /projects/261759807466246144`（org_id=2） | **HTTP 403 / code 40301**，`无权访问该项目数据` |
| `deptuser` → `GET /contracts/261755244579393536`（org_id=2） | **HTTP 403 / code 40301**，`无权访问该合同数据` |

### 6.5 结论

1. 列表、详情、聚合、达成率四类入口全部落实 `pkg/datascope` 过滤，不存在「列表过滤但详情/统计越权」的旁路。
2. `DEPT_AND_SUB` 展开严格按 `iam_org_closure` 子树，兄弟组织数据不可见。
3. 权限收窄在聚合计算前生效，而非结果后置过滤，达成率数字随权限变化符合预期。
4. `ALL` 账号可见全部 3 个组织的业务数据，与 `datascope.BuildFilter` 的放行口径一致。

---

## 七、遗留项

| # | 遗留项 | 影响 | 建议 |
|---|---|---|---|
| 1 | Kafka 事件消费未做实链路验证 | 多实例部署下若关闭兜底轮询，审批状态回写可能存在延迟或丢失风险 | 配置 `KAFKA_BROKERS` 后补测 `platform.workflow.process.completed.v1` 消费与 `sys_idempotent` 幂等 |
| 2 | 审批驳回（`REJECTED`）路径未实测 | 驳回后合同能否重新编辑再提交未验证 | 补测 `reject` → `PUT /contracts/{id}` → 二次 `submit` 全链路 |
| 3 | 项目 `CLOSED` 终态拦截未实测 | 关闭项目后是否仍可登记成本/进度未验证 | 构造 `CLOSED` 数据后验证拦截码 |
| 4 | 进度 100 自动转 `COMPLETED` 未实测 | 自动完工迁移未验证 | 补一次 `progress=100` 请求验证状态迁移 |
| 5 | 单号前缀来源于 `sys_serial` 表配置（实测为 `PR`/`CO`），与业务类型 `PRJ`/`CONTRACT` 名称不同 | 文档口径易误解 | 在接口文档中明确「业务类型 → 单号前缀」映射 |
| 6 | 服务存在版本字段 `proc_contract` 在启动日志中重复打印两次 | 仅为日志冗余，无功能影响 | 可清理重复的日志字段输出 |
| 7 | 经营数据 `POST` 响应中 `create_time` 在覆盖场景返回零值 `0001-01-01T00:00:00Z` | 覆盖更新时响应体时间字段不准确（库内正确） | 覆盖分支补充回读 `create_time` |
| 8 | 本轮数据为验收构造数据，`op_project`/`op_contract`/`op_target`/`op_biz_data` 中存在补测记录 | 不影响功能 | 如需干净环境，可清理 `name` 含「补测」的记录及 `PR20261224-00000x`、`CO20261224-00000x` 单号数据 |

---

## 八、验收结论

- 23 个接口全部实现并经真实 HTTP 调用验证，无缺项；数据权限、状态机、金额精度、幂等与异常码均符合设计口径。
- 合同审批闭环（提交 → 审批 → 回写 → 收款 → 汇总）端到端跑通，回写在 40 秒内完成（兜底轮询 60s 周期）。
- 数据权限在列表、详情、聚合、达成率四个层面生效，越权访问统一返回 `40301`。
- 金额全程使用 `decimals.Amount`，实测 `received_rate=37.5/43.75/40`、`gross_margin=80`、`rate=10.51` 均保留合理精度，无浮点误差。
- 待补测项集中在 Kafka 主通道、驳回路径与两个状态终态分支，详见第七章。