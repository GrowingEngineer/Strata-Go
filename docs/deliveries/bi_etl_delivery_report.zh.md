> **中文** | [English](./bi_etl_delivery_report.md)

# 第六批交付报告：BI 服务（8088）+ ETL 服务（8089）

- 项目根目录：`/Users/chenghong/GolandProjects/platform`
- Go module：`platform`
- 交付日期：2026-12-24
- 数据仓库：ClickHouse 24.3.18（容器 `platform-clickhouse`，127.0.0.1:9000 native / 127.0.0.1:8123 HTTP，用户 `default` 无密码）
- 元数据库：MySQL 127.0.0.1:3306（`biz_bi` 库）
- 服务端口：BI 8088、ETL 8089，统一经 gateway（8080）前缀 `/api/v1/bi`、`/api/v1/etl` 暴露

---

## 一、新增 / 修改文件清单与行数

### 1. BI 服务（共 3,084 行 Go 代码）

| 文件 | 行数 | 职责 |
| --- | --- | --- |
| `app/bi/cmd/main.go` | 194 | 进程入口：配置装载、MySQL/ClickHouse 装配、路由注册、优雅退出 |
| `app/bi/internal/bi/bi.go` | 21 | 包级版本与元信息 |
| `app/bi/internal/bi/model/model.go` | 366 | 指标定义/看板/组件块模型、参数校验、layout 编解码、查询参数标准化 |
| `app/bi/internal/bi/model/model_test.go` | 132 | 单元测试：编码安全校验、指标校验、看板校验、layout 往返 |
| `app/bi/internal/bi/repo/repo.go` | 405 | MySQL 元数据仓储：`bi_metric_def`、`bi_dashboard` 的 CRUD |
| `app/bi/internal/bi/repo/clickhouse.go` | 369 | ClickHouse 查询：明细聚合、聚合表查询、序列、对比、明细分页、DSN 脱敏 |
| `app/bi/internal/bi/repo/analytics.go` | 75 | MySQL 业务口径统计：项目成本、凭证数 |
| `app/bi/internal/bi/service/service.go` | 242 | 服务装配、身份解析、指标白名单缓存、数据权限解析 |
| `app/bi/internal/bi/service/metric.go` | 158 | 指标定义业务逻辑（创建/修改/查询/删除，雪花 ID） |
| `app/bi/internal/bi/service/dashboard.go` | 242 | 看板业务逻辑与 `render` 逐块取数 |
| `app/bi/internal/bi/service/query.go` | 327 | 查询/序列/对比/明细/总览业务编排 |
| `app/bi/internal/bi/httpapi/httpapi.go` | 553 | HTTP 层：统一响应封装、JWT 中间件、16 个端点、严格参数校验 |

### 2. ETL 服务（共 2,110 行 Go 代码）

| 文件 | 行数 | 职责 |
| --- | --- | --- |
| `app/etl/cmd/main.go` | 206 | 进程入口：端口 8089、`ETL_INTERVAL_SECONDS`、内置任务 bootstrap、定时调度 |
| `app/etl/internal/etl/etl.go` | 21 | 包级版本与元信息 |
| `app/etl/internal/etl/model/model.go` | 311 | 任务定义模型、源表白名单、列名正则、内置 4 任务定义、金额归一化 |
| `app/etl/internal/etl/model/model_test.go` | 141 | 单元测试：白名单、任务校验、内置任务、金额归一化、业务日期解析 |
| `app/etl/internal/etl/repo/mysql.go` | 366 | MySQL 任务定义 CRUD + 只读抽取（白名单表、反引号列名、增量条件） |
| `app/etl/internal/etl/repo/clickhouse.go` | 263 | ClickHouse 写入：幂等去重、明细批量插入、聚合重建、运行日志、水位 |
| `app/etl/internal/etl/service/service.go` | 503 | 抽取编排：运行日志、水位、增量抽数、`src_table+src_id` 幂等、DAY/MONTH 聚合、定时调度 |
| `app/etl/internal/etl/httpapi/httpapi.go` | 299 | HTTP 层：8 个端点、统一响应、JWT 中间件 |

### 3. 建表 SQL 与部署脚本

| 文件 | 行数 | 说明 |
| --- | --- | --- |
| `schema/04_bi_clickhouse.sql` | 86 | ClickHouse `bi` 库 + 4 张表 DDL |
| `deploy/clickhouse/init/01_bi.sql` | 86 | 与上者内容一致的容器初始化脚本（首次启动自动执行） |
| `schema/05_bi_mysql.sql` | 64 | MySQL `biz_bi` 库 + `bi_metric_def`、`bi_dashboard`、`etl_job` 三张元数据表 |

### 4. gateway 与依赖变更

| 文件 | 变更 |
| --- | --- |
| `app/gateway/internal/gateway/routes_config.go` | +11 行：新增 `defaultRouteConfigs()`，显式声明 `bi→8088`、`etl→8089` |
| `app/gateway/internal/gateway/gateway.go` | +9/-2 行：`buildRoutes()` 先合并默认配置再合并 `GATEWAY_ROUTES` 环境变量覆盖 |
| `go.mod` / `go.sum` / `go.work.sum` | 新增 `github.com/ClickHouse/clickhouse-go/v2 v2.53.0`（含传递依赖 19 行变更） |

---

## 二、ClickHouse 表 DDL 摘要

库 `bi`，4 张表全部通过 `docker exec platform-clickhouse clickhouse-client` 实际执行建表。

| 表 | 引擎 / 分区 / 排序键 | 关键字段 | 用途 |
| --- | --- | --- | --- |
| `bi_detail` | `MergeTree`，`PARTITION BY toYYYYMM(biz_date)`，`ORDER BY (tenant_id, metric_code, biz_date)` | `tenant_id UInt64`、`org_id UInt64`、`domain LowCardinality(String)`、`metric_code String`、`biz_date Date`、`value Decimal(18,4)`、`dim_json String`、`src_table LowCardinality(String)`、`src_id String`、`etl_time DateTime` | 明细事实表，每条源单据一行，`src_table+src_id` 幂等 |
| `bi_agg` | `ReplacingMergeTree(update_time)`，`PARTITION BY toYYYYMM(stat_date)`，`ORDER BY (tenant_id, metric_code, granularity, stat_date, org_id)` | 上述维度 + `granularity LowCardinality(String)`(DAY/MONTH)、`stat_date Date`、`agg_type LowCardinality(String)`(SUM/AVG/COUNT/MAX)、`value Decimal(18,4)`、`update_time DateTime` | 预聚合表，ETL 每次抽取后重算 |
| `etl_watermark` | `ReplacingMergeTree(update_time)`，`ORDER BY job_code` | `job_code String`、`last_value String`、`update_time DateTime` | 增量水位（存源表最大 id 字符串） |
| `etl_run_log` | `MergeTree`，`ORDER BY (job_code, start_time)` | `job_code String`、`run_id String`、`start_time DateTime`、`end_time DateTime`、`status LowCardinality(String)`、`rows_read UInt64`、`rows_written UInt64`、`err_msg String` | 运行记录 |

建表实测：`SHOW DATABASES` 含 `bi`，`SHOW TABLES FROM bi` 返回 `bi_agg`、`bi_detail`、`etl_run_log`、`etl_watermark`（4 张）。容器未重启。

MySQL 元数据表实测：`SHOW TABLES FROM biz_bi` 返回 `bi_dashboard`、`bi_metric_def`、`etl_job`（另有历史 `sys_idempotent`、`sys_outbox`）。

---

## 三、接口清单

### 1. BI 服务（前缀 `/api/v1/bi`，共 16 个端点 + healthz）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查（免鉴权），返回 `clickhouse` 库名 |
| POST | `/metrics` | 创建指标定义 |
| GET | `/metrics` | 指标列表（分页，支持 `domain`、`keyword`） |
| GET | `/metrics/{id}` | 指标详情 |
| PUT | `/metrics/{id}` | 修改指标定义 |
| DELETE | `/metrics/{id}` | 删除指标定义（软删 `status=0`） |
| POST | `/dashboards` | 创建看板 |
| GET | `/dashboards` | 看板列表 |
| GET | `/dashboards/{id}` | 看板详情（含解析后的 layout） |
| PUT | `/dashboards/{id}` | 修改看板 |
| DELETE | `/dashboards/{id}` | 删除看板 |
| GET | `/dashboards/{id}/render` | 按 `layout_json` 逐块取数，返回每块 metric/口径/数值 |
| GET | `/query` | 指标聚合查询（`metric_code`、`start`、`end`、`granularity=day\|month`、`agg=sum\|avg\|count\|max`、`org_id`） |
| GET | `/query/series` | 时间序列数组（同上面板数据） |
| GET | `/query/compare` | 环比对比（`periods=N` 等长前移区间） |
| GET | `/query/detail` | 明细分页（上限 500 行，ClickHouse 查询超时 5 秒） |
| GET | `/overview` | 首页总览：合同金额、项目成本、报销金额、付款金额、经营收入、凭证数 |

### 2. ETL 服务（前缀 `/api/v1/etl`，共 8 个端点 + healthz）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查 |
| POST | `/jobs` | 创建抽取任务（白名单表 + 列名校验） |
| GET | `/jobs` | 任务列表（分页） |
| GET | `/jobs/{id}` | 任务详情 |
| PUT | `/jobs/{id}` | 修改任务 |
| POST | `/jobs/{id}/run` | 手动触发抽取，返回 run_id / rows_read / rows_written / watermark |
| GET | `/jobs/runs` | 运行记录（分页，支持 `job_code`、`status` 过滤） |
| GET | `/jobs/{id}/watermark` | 当前水位（含 `job_code`、`last_value`、`update_time`） |
| GET | `/summary` | 运营汇总（任务数、明细行数、聚合行数、最近运行） |

---

## 四、指标口径与 ETL 任务定义

### 1. 指标口径

| metric_code | 名称 | domain | agg | 单位 | 口径 |
| --- | --- | --- | --- | --- | --- |
| `operation_contract_amount` | 合同金额 | OP | SUM | 元 | `biz_operation.op_contract` 中 `status=APPROVED` 且未删除的合同 `amount` 之和 |
| `finance_expense_amount` | 报销金额 | FIN | SUM | 元 | `biz_finance.fin_expense` 中 `status=APPROVED` 且未删除的报销单 `total_amount` 之和 |
| `finance_payment_amount` | 付款金额 | FIN | SUM | 元 | `biz_finance.fin_payment` 中 `status=PAID` 的付款单 `amount` 之和 |
| `operation_contract_received` | 合同回款金额 | OP | SUM | 元 | `op_contract` 中 `status=APPROVED` 的 `received_amount` 之和（第六批新增自定义任务验证用） |
| `REVENUE` | 经营收入 | OP | SUM | 元 | `biz_operation.op_biz_data` 中 `metric_code=REVENUE` 的 `value` 之和，业务日期取该表 `biz_date` |

查询口径说明（接口返回 `caliber` 字段同步披露）：
- `granularity=day|month` 且聚合维度的组合命中 `bi_agg`（`granularity='DAY'|'MONTH'` 且 `agg_type='SUM'`）时，直接读预聚合表，`FINAL` 去重；
- 其它 `agg`（avg/count/max）或需要跨粒度重算时，回落到 `bi_detail` 明细实时聚合；
- 所有查询强制带 `tenant_id` 过滤，org 维度按 `pkg/datascope` 展开后的 `orgSet` 限定（`ALL`/`COMPANY` 放行，其余按数据集）。

### 2. 内置 ETL 任务（启动时幂等写入 `biz_bi.etl_job` 供列表查询）

| job_code | 源表 | 值列 | 日期列 | 状态过滤 | 目标 metric_code | domain |
| --- | --- | --- | --- | --- | --- | --- |
| `finance.expense` | `biz_finance.fin_expense` | `total_amount` | `create_time` | `status=APPROVED` + `deleted=0` | `finance_expense_amount` | FIN |
| `finance.payment` | `biz_finance.fin_payment` | `amount` | `create_time` | `status=PAID` | `finance_payment_amount` | FIN |
| `operation.contract` | `biz_operation.op_contract` | `amount` | `create_time` | `status=APPROVED` + `deleted=0` | `operation_contract_amount` | OP |
| `operation.bizdata` | `biz_operation.op_biz_data` | `value` | `biz_date` | 全量按 id 增量 | 透传源表 `metric_code`（`metric_column`） | OP |

抽取规则：
- 增量条件 `id > watermark.last_value`，取回后按 id 升序写入；水位推进到本批最大 id；
- 幂等：写入前查 `bi_detail` 中已存在的 `src_table+src_id` 集合，跳过重复记录（同一源表同一单据不会因重复执行而重复入库）；
- 每次运行写一条 `etl_run_log`（`status`、`rows_read`、`rows_written`、`err_msg`），失败也记录；
- 每次抽取后按受影响的 `(tenant_id, metric_code)` 重算 `bi_agg` 的 DAY 与 MONTH、`agg_type=SUM` 聚合，`ReplacingMergeTree(update_time)` 保证最终一致；
- 定时：`ETL_INTERVAL_SECONDS` 默认 60 秒，启动即跑一轮，之后按间隔跑全部启用任务；
- 抽取 SQL 只读：仅 `SELECT`，表名走白名单 map，列名走 `^[a-z][a-z0-9_]{0,30}$` 正则并以反引号包裹，绝不写 MySQL。

---

## 五、静态检查与构建实测

| 检查项 | 命令 | 结果 |
| --- | --- | --- |
| 全项目构建 | `go build ./...` | 通过（无输出，退出码 0） |
| 静态检查 | `go vet ./...` | 通过（退出码 0，无告警） |
| 格式检查 | `gofmt -l app pkg` | 输出为空 |
| 单元测试 | `go test ./...` | 退出码 0，15 个包 `ok`，0 个 `FAIL` |

新增单元测试覆盖：
- `app/bi/internal/bi/model`：`IsSafeCode` 对注入式编码/超长编码的拒绝、`MetricInput.Validate`（非法 agg/domain/空名称）、`DashboardInput.Validate`（非法 data_scope、空 layout、非法组件块 metric、非白名单 granularity）、layout 编解码往返与空值/非法 JSON 处理；
- `app/etl/internal/etl/model`：`IsAllowedTable` 白名单正反例（含 `mysql.user`、拼接注入串）、`JobInput.Validate`（非法源表、非法列名、非法 metric_code、非法 domain、`metric_code`/`metric_column` 互斥）、`BuiltinJobs` 4 个任务定义合法性、`NormalizeAmount` 千分位与空值、`ParseBizDate`。

---

## 六、ETL 实测结果（真实状态码与数据量）

环境：`admin/Admin@2026` 经 gateway 登录，token 有效期正常；ClickHouse 初始状态 `bi_detail=0`、`bi_agg=0`、`etl_run_log=0`、`etl_watermark=0`。

### 1. 首次手动触发 4 个内置任务

| 任务 | 接口 | HTTP | code | rows_read | rows_written | 水位推进 |
| --- | --- | --- | --- | --- | --- | --- |
| `finance.expense` | `POST /api/v1/etl/jobs/261775058760896512/run` | 200 | 0 SUCCESS | 1 | 1 | 空 → `261737973630898176` |
| `finance.payment` | `POST /api/v1/etl/jobs/261775058773479424/run` | 200 | 0 SUCCESS | 1 | 1 | 空 → `261741353904377856` |
| `operation.contract` | `POST /api/v1/etl/jobs/261775058781868032/run` | 200 | 0 SUCCESS | 2 | 2 | 空 → `261760133904732160` |
| `operation.bizdata` | `POST /api/v1/etl/jobs/261775058794450944/run` | 200 | 0 SUCCESS | 5 | 5 | 空 → `261759807986339840` |

### 2. 落库结果核对（ClickHouse 实测 SQL）

`bi_detail` 按维度汇总：

| tenant_id | org_id | domain | metric_code | 行数 | 金额合计 |
| --- | --- | --- | --- | --- | --- |
| 1 | 1 | FIN | `finance_expense_amount` | 1 | 1200.0000 |
| 1 | 1 | FIN | `finance_payment_amount` | 1 | 1200.0000 |
| 1 | 2 | OP | `operation_contract_amount` | 2 | 950000.0000 |
| 1 | 2 | OP | `REVENUE` | 4 | 1048000.0000 |
| 1 | 3 | OP | `REVENUE` | 1 | 150000.0000 |

与 MySQL 源数据一致：`fin_expense` 1 条 APPROVED 1200.00、`fin_payment` 1 条 PAID 1200.00、`op_contract` 2 条 APPROVED（800000 + 150000）、`op_biz_data` 5 条 REVENUE（org2 合计 1048000、org3 150000）。

`bi_agg`（`granularity='MONTH'`、`agg_type='SUM'`）实测：

| metric_code | stat_date | value |
| --- | --- | --- |
| REVENUE | 2026-01-01 | 300000 |
| REVENUE | 2026-02-01 | 400000 |
| REVENUE | 2026-03-01 | 410000 |
| REVENUE | 2026-04-01 | 88000 |
| finance_expense_amount | 2026-12-01 | 1200 |
| finance_payment_amount | 2026-12-01 | 1200 |
| operation_contract_amount | 2026-12-01 | 950000 |

### 3. 幂等复跑验证

| 检查项 | 复跑前 | 复跑后 | 结论 |
| --- | --- | --- | --- |
| 4 次 `POST /run` 状态码 | — | 全部 200 SUCCESS | 通过 |
| `bi.bi_detail` 总行数 | 9 | 9 | 未重复入库 |
| `SELECT src_table, src_id, count() c FROM bi.bi_detail GROUP BY src_table, src_id HAVING c>1` | — | 0 行 | 无重复 |

### 4. 自定义任务与校验

| 场景 | 接口 | HTTP | code | 结论 |
| --- | --- | --- | --- | --- |
| 创建任务 `op.contract_received`（`received_amount`，APPROVED） | `POST /api/v1/etl/jobs` | 200 | 0 | 返回 id `261779517180219392`，`batch_size` 默认 1000 |
| 修改任务（`enabled=false`） | `PUT /api/v1/etl/jobs/261779517180219392` | 200 | 0 | 更新生效 |
| 停用任务触发 | `POST /api/v1/etl/jobs/261779517180219392/run` | 412 | 41201 | "任务已停用: op.contract_received" |
| 重新启用后触发 | `POST /api/v1/etl/jobs/261779517180219392/run` | 200 | 0 | rows_read=2、rows_written=0（同源表同单据已被 `operation.contract` 写入，幂等跳过） |
| 非白名单源表 `mysql.user` | `POST /api/v1/etl/jobs` | 400 | 40001 | "source_table 不在白名单内：mysql.user" |
| 列名注入 `amount) FROM x; DROP TABLE y; --` | `POST /api/v1/etl/jobs` | 400 | 40001 | "value_column 不是合法列名" |
| metric_code 非法编码 | `POST /api/v1/etl/jobs` | 400 | 40001 | "metric_code 只允许字母、数字、下划线、点与短横线" |
| 任务列表 | `GET /api/v1/etl/jobs?page=1&page_size=20` | 200 | 0 | 初始 total=4 内置任务 |
| 运行记录 | `GET /api/v1/etl/jobs/runs?page=1&page_size=5` | 200 | 0 | 全部 SUCCESS |
| 水位查询 | `GET /api/v1/etl/jobs/261775058760896512/watermark` | 200 | 0 | `last_value=261737973630898176` |

### 5. 运行统计（定时调度持续运行）

| 表 | 行数 |
| --- | --- |
| `bi.bi_detail` | 9 |
| `bi.bi_agg` | 16 |
| `bi.etl_run_log` | 82（手动 + 定时多轮，全部 SUCCESS，累计 rows_read=11 / rows_written=9） |
| `bi.etl_watermark` | 5（4 个内置 + 1 个自定义） |

`etl_run_log` 全部为 SUCCESS，无失败记录；定时任务每 60 秒一轮，因无新数据，增量 `rows_read=0`、`rows_written=0`，说明水位生效且未产生脏数据。

---

## 七、BI 实测结果（真实状态码与数据量）

指标定义与看板均通过接口创建（雪花 ID）：

| 对象 | ID | 关键属性 |
| --- | --- | --- |
| 指标 `operation_contract_amount` | 261776139523985408 | 合同金额，OP，SUM，元 |
| 指标 `finance_expense_amount` | 261776139578511360 | 报销金额，FIN，SUM，元 |
| 指标 `finance_payment_amount` | 261776139633037312 | 付款金额，FIN，SUM，元 |
| 指标 `REVENUE` | 261776139683368960 | 经营收入，OP，SUM，元 |
| 看板 `BI_MAIN` | 261776204904796160 | 经营总览看板，DASH，`data_scope=COMPANY`，4 个组件块 |

### 1. 看板 render（`GET /api/v1/bi/dashboards/261776204904796160/render`，HTTP 200 / code 0）

| 块 | 指标 | 口径 | 数值 | 数据行数 |
| --- | --- | --- | --- | --- |
| k1 | 合同金额 | month / SUM | 950000 元 | 1 |
| k2 | 报销金额 | month / SUM | 1200 元 | 1 |
| k3 | 经营收入趋势 | month / SUM | 1198000 元 | 4 |
| k4 | 付款金额 | month / SUM | 1200 元 | 1 |

### 2. 数据查询接口

| 接口 | 参数 | HTTP | code | 结果 |
| --- | --- | --- | --- | --- |
| `GET /bi/query` | `metric_code=REVENUE&start=2026-01-01&end=2026-12-31&granularity=month&agg=sum` | 200 | 0 | total=1198000，series 4 个点：2026-01=300000、2026-02=400000、2026-03=410000、2026-04=88000 |
| `GET /bi/query/series` | `metric_code=operation_contract_amount&start=2026-01-01&end=2026-12-31&granularity=day` | 200 | 0 | series_count=1（2026-12-24=950000） |
| `GET /bi/query/compare` | `metric_code=REVENUE&start=2026-04-01&end=2026-04-30&periods=3` | 200 | 0 | current=88000，previous=88000，diff=0，change_rate=0.00% |
| `GET /bi/query/detail` | `metric_code=REVENUE&start=2026-01-01&end=2026-12-31&page=1&page_size=10` | 200 | 0 | total=5，返回 5 条明细（含 org_id、biz_date、value、src_table、src_id、etl_time） |
| `GET /bi/overview` | — | 200 | 0 | 6 项关键指标（见下表） |

`/overview` 返回明细：

| key | 名称 | 值 | 来源口径 |
| --- | --- | --- | --- |
| `operation_contract_amount` | 合同金额 | 950000 元 | `clickhouse.bi_detail` |
| `finance_expense_amount` | 报销金额 | 1200 元 | `clickhouse.bi_detail` |
| `finance_payment_amount` | 付款金额 | 1200 元 | `clickhouse.bi_detail` |
| `REVENUE` | 经营收入 | 1198000 元 | `clickhouse.bi_detail` |
| `project_cost` | 项目成本 | 370000 元 | `mysql.biz_operation.op_project`（有效项目 3 个，`actual_cost` 合计） |
| `voucher_count` | 凭证数 | 4 张 | `mysql.biz_finance.fin_voucher` |

### 3. 错误码与安全防护实测

| 场景 | 请求 | HTTP | code | 返回消息 |
| --- | --- | --- | --- | --- |
| 不存在 metric_code | `GET /bi/query?metric_code=not_exist_metric&...` | 400 | 40001 | metric_code 不存在或未定义 |
| end < start | `GET /bi/query?metric_code=REVENUE&start=2026-12-31&end=2026-01-01` | 400 | 40001 | end 不能早于 start |
| 无 token | `GET /bi/query?...`（无 Authorization） | 401 | 40101 | 缺少访问令牌 |
| metric_code 注入 | `metric_code=REVENUE'; DROP TABLE bi.bi_detail; --` | 400 | 40001 | metric_code 含非法字符 |
| org_id 注入 | `org_id=1 UNION SELECT 1` | 400 | 40001 | 参数必须是整数: 1 UNION SELECT 1 |
| org_id 注入（其他形式） | `org_id=1 OR 1=1` | 400 | 40001 | 参数必须是整数: 1 OR 1=1 |
| agg 非白名单 | `agg=sum,id` | 400 | 40001 | agg 必须是 sum / avg / count / max |
| granularity 注入 | `granularity=day;drop` | 400 | 40001 | granularity 必须是 day 或 month |

安全实现要点：
- `metric_code` 白名单来自 MySQL `bi_metric_def`，查询前校验存在性，绝不拼接未校验字符串；
- 数值参数（`org_id`、`page`、`page_size`）改为严格整数解析（`queryIntStrict`），非法值直接 400，不再静默回落默认值；
- ClickHouse 查询全部使用 `?` 占位参数，表名与列名为代码常量，`orgSet` 通过 `IN (?)` 绑定；
- 明细查询强制 `page_size` 上限 500、查询上下文 5 秒超时。

### 4. 数据权限隔离实测

对比账号：`admin`（tenant=1，org=1，scope=ALL）与 `deptuser`（tenant=1，org=3，scope=DEPT_AND_SUB，roles=`dept_mgr`），均经 gateway 登录成功（HTTP 200）。

| 查询 | admin（org1 / ALL） | deptuser（org3 / DEPT_AND_SUB） | 差异 |
| --- | --- | --- | --- |
| `GET /bi/query?metric_code=REVENUE&granularity=month`（200/0） | total=1198000，4 个数据点 | total=150000，1 个数据点 | 仅返回 org3 数据（150000），过滤掉 org2 的 1048000 |
| `GET /bi/query/detail?metric_code=REVENUE`（200/0） | total=5，5 条明细 | total=1，1 条明细 | 只返回 org3 的 1 条 |
| `GET /bi/query?metric_code=operation_contract_amount`（200/0） | total=950000 | total=0 | 合同数据属 org2，org3 不可见 |
| `GET /bi/query?metric_code=finance_expense_amount`（200/0） | total=1200 | total=0 | 报销数据属 org1，org3 不可见 |
| `GET /bi/overview`（200/0） | 6 项含合同 950000、报销 1200、付款 1200、收入 1198000 | 同结构，金额按 org3 口径收敛 | 结构一致、数值按权限收敛 |

结论：`tenant_id` 强制过滤 + `pkg/datascope` org 维度限制在真实两账号下产生了明确不同的查询结果，数据权限生效。

### 5. gateway 路由实测

`GET http://127.0.0.1:8080/api/v1/bi/metrics` → HTTP 200 / code 0，正常返回指标列表（4 条），证明 `/api/v1/bi` 已由 gateway 转发至 8088。`/api/v1/etl/*` 同样经 gateway 200 返回。健康检查：`GET :8088/healthz` → 200（`{"clickhouse":"bi","service":"bi","status":"up"}`），`GET :8089/healthz` → 200（`{"status":"ok"}`）。

---

## 八、约束遵守情况

| 约束 | 执行情况 |
| --- | --- |
| 只改 `app/bi/**`、`app/etl/**`、`pkg/**`、gateway routes、`schema/`、`deploy/clickhouse/init/` | 遵守：变更仅涉及上述范围；`pkg/**` 本批未新增改动（复用现有 `decimals`/`errcode`/`datascope`/`remote`/`idgen`/`dbx`/`authx`） |
| 不改其他业务包 | 遵守：`app/iam`、`app/finance`、`app/operation`、`app/workflow` 等零改动 |
| 不动容器 | 遵守：未重启、未重建任何容器；仅用 `docker exec` 执行 DDL 与查询 |
| 不改 docs | 遵守：`docs/` 未改动 |
| 抽取只用只读 SQL | 遵守：ETL 对 MySQL 仅 `SELECT`，所有写入落在 ClickHouse |
| 金额禁 float | 遵守：ClickHouse 列 `Decimal(18,4)`，Go 侧字符串承载，接口 JSON 返回字符串 |

---

## 九、遗留项与建议

1. **明细幂等键为 `src_table + src_id`**：不同 job 抽取同一源表同一单据时，后执行任务会跳过（实测 `op.contract_received` rows_written=0）。若后续需要同一源单据产出多个指标，需把幂等键扩展为 `src_table + src_id + metric_code`，属表结构变更，本批未做。
2. **`bi_agg` 仅预聚合 `SUM`**：`avg`/`count`/`max` 走明细实时聚合（口径已在接口 `caliber` 披露），数据量增大后建议补充多 agg_type 预聚合。
3. **环比语义为「等长前移区间」**：`/query/compare` 的 `previous` 是紧邻的等长区间（非去年同期），如需同比应显式扩展参数（当前接口未提供同比标签）。
4. **BI 元数据缓存**：指标白名单按服务启动/写入时刷新，多实例部署时需引入失效广播（当前单实例通过写入即刷新缓存，未做跨实例同步）。
5. **定时调度为进程内**：`ETL_INTERVAL_SECONDS` 定时器在进程内运行，多副本部署需引入分布式锁避免重复抽取（幂等已保证数据正确，但会浪费资源）。
6. **ClickHouse 无密码（default 用户）**：仅限本地开发环境；生产需配置独立账号与 TLS，`CLICKHOUSE_DSN` 已支持完整 DSN，日志中做了脱敏。
7. **未覆盖自动化集成测试**：本批单元测试覆盖 model 校验层，repo/service 层依赖真实 MySQL 与 ClickHouse，通过手工实测覆盖（本文档第六、七节），未落地 CI 自动化集成测试。

---

## 十、运行态说明

当前后台进程（本地开发环境，均以真实二进制运行）：

| 服务 | 端口 | 状态 |
| --- | --- | --- |
| gateway | 8080 | 运行中，已挂载 `/api/v1/bi`、`/api/v1/etl` |
| iam | 8081 | 运行中 |
| finance | 8084 | 运行中 |
| operation | 8087 | 运行中 |
| BI | 8088 | 运行中，`CLICKHOUSE_DSN=clickhouse://default:@127.0.0.1:9000/bi` |
| ETL | 8089 | 运行中，`ETL_INTERVAL_SECONDS=60`，定时调度已启动 |

日志要点：ETL 启动日志 `内置任务定义就绪 tenant_id=1`、`定时调度已启动 interval=1m0s`、`服务启动 service=etl version=0.6.0 addr=:8089`；ClickHouse DSN 在日志中已脱敏。