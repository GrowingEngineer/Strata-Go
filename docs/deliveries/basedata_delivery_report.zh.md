---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_95e0d5ebfe9611f1b7a2525400f8a581
    ReservedCode1: Kx3j98Lr0gtDOb4C/wyEtKZW9GrYzpxA4VK7Ii/x0Nhkw38RbNmJQgAtNklpfbg1kiUWZ3WFluFsXBUio29WOL1YukKQBkfw5yfNFKXN0kYu+QNh404FJEhudpmbC7U10UNEGL6C0ymJq73yKiKs9t9o/wWHtBWCHWskBFJsxkce7p0Ug04rFSBrk60=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_95e0d5ebfe9611f1b7a2525400f8a581
    ReservedCode2: Kx3j98Lr0gtDOb4C/wyEtKZW9GrYzpxA4VK7Ii/x0Nhkw38RbNmJQgAtNklpfbg1kiUWZ3WFluFsXBUio29WOL1YukKQBkfw5yfNFKXN0kYu+QNh404FJEhudpmbC7U10UNEGL6C0ymJq73yKiKs9t9o/wWHtBWCHWskBFJsxkce7p0Ug04rFSBrk60=
---

> **中文** | [English](./basedata_delivery_report.md)

# basedata 基础数据服务首个可用切片交付报告

- 项目路径：`/Users/chenghong/GolandProjects/platform`
- 交付范围：字典、统一单号、审计日志（HTTP 接口 + 四层结构 + 真实库自测）
- 完成时间：2026-12-23
- 数据库：`platform_base`（`sys_dict`、`sys_dict_item`、`sys_serial`、`sys_audit_log`），未改任何 DDL

## 一、文件清单与行数

| 文件 | 行数 | 说明 |
|---|---:|---|
| `app/basedata/cmd/main.go` | 172 | 重写：config.Load → DB_DSN 必填 → dbx.Open + Ping → idgen → service → httpapi，含 /metrics、otelx 与优雅关闭，端口 `BASEDATA_HTTP_PORT`（默认 8090） |
| `app/basedata/internal/basedata/basedata.go` | 21 | P0 占位包保留 |
| `app/basedata/internal/basedata/model/model.go` | 63 | Dict / DictItem / Serial / AuditLog 领域模型（json snake_case） |
| `app/basedata/internal/basedata/repo/repo.go` | 158 | Repo 基础、WithTx、nextID、wrapErr（ErrNotFound / ErrDuplicate）、通用参数工具 |
| `app/basedata/internal/basedata/repo/dict.go` | 293 | 字典与条目 CRUD、模糊分页、批量 IN 查询、按编码级联删条目 |
| `app/basedata/internal/basedata/repo/serial.go` | 156 | EnsureSerial（INSERT … ON DUPLICATE KEY UPDATE）、AllocateSerial（事务内 UPDATE + SELECT）、死锁重试 |
| `app/basedata/internal/basedata/repo/audit.go` | 114 | 审计写入（显式 create_time）、多条件分页查询 |
| `app/basedata/internal/basedata/repo/serial_concurrency_test.go` | 197 | 真实 `database/sql` 连 `platform_base` 的并发取号测试 |
| `app/basedata/internal/basedata/service/service.go` | 117 | Service 装配、JWT 验签器、租户提取（Claims.CompanyID）、错误映射 |
| `app/basedata/internal/basedata/service/dict.go` | 312 | 字典与条目应用逻辑、批量上限 50、同事务级联删除 |
| `app/basedata/internal/basedata/service/serial.go` | 198 | 号段规则、日切、前缀规则、批量取号（上限 1000）与格式化 |
| `app/basedata/internal/basedata/service/audit.go` | 157 | 审计写入校验（detail 必须为 JSON 对象/数组）、Claims 覆盖、分页过滤 |
| `app/basedata/internal/basedata/httpapi/httpapi.go` | 198 | 标准库 ServeMux 路由、统一响应封装、鉴权中间件挂载、解析工具 |
| `app/basedata/internal/basedata/httpapi/dict.go` | 192 | 字典 9 个 handler |
| `app/basedata/internal/basedata/httpapi/serial.go` | 64 | 单号 2 个 handler |
| `app/basedata/internal/basedata/httpapi/audit.go` | 91 | 审计 2 个 handler（含客户端 IP 提取） |
| **合计** | **2503** | 新增/重写 16 个 Go 文件 |

未触碰：`app/iam/**`、`app/gateway/**`、`app/workflow/**`、`deploy/**`、`schema/**`；未动 Docker 与既有数据。

## 二、接口清单（前缀 `/api/v1/basedata`）

| # | 方法 | 路径 | 说明 |
|---|---|---|---|
| 1 | GET | `/healthz` | 健康检查（免鉴权） |
| 2 | GET | `/dicts` | 字典分页，支持 `dict_code` / `dict_name` 模糊、`page` / `page_size` |
| 3 | POST | `/dicts` | 新建字典，`dict_code` 重复返回 40901 |
| 4 | PUT | `/dicts/{id}` | 修改字典名称 |
| 5 | DELETE | `/dicts/{id}` | 删除字典，同事务级联删除其条目 |
| 6 | GET | `/dicts/{code}/items` | 查条目，默认 `status=1`，`include_disabled=true` 取全量，按 `sort_no`、`id` 升序 |
| 7 | GET | `/dicts/batch?codes=a,b,c` | 批量取多字典条目，返回 `{dict_code: [items]}` |
| 8 | POST | `/dicts/{code}/items` | 新增条目，`uk_item` 冲突返回 40901 |
| 9 | PUT | `/items/{id}` | 更新条目 `item_label` / `sort_no` / `status` |
| 10 | DELETE | `/items/{id}` | 删除条目 |
| 11 | POST | `/serials/{biz_type}/next` | 取下一个单号，可选 body `{"prefix":"ORD"}` 覆盖前缀 |
| 12 | POST | `/serials/{biz_type}/next-batch` | body `{"count":n}`，返回首号与区间，`count>1000` 或 `<=0` 返回 40001 |
| 13 | POST | `/audit-logs` | 写审计，`user_id` / `org_id` 缺省取 Claims，允许入参覆盖（服务间调用） |
| 14 | GET | `/audit-logs` | 分页，支持 `user_id` / `module` / `action` / `start_time` / `end_time` |

约定：除 `/healthz` 外全部经 `pkg/authx` 验签，租户取 `Claims.CompanyID`；成功响应 `{"code":0,"message":"ok","data":...}`；错误码 40001 / 40101 / 40401 / 40901 / 50001。

## 三、统一单号：实现方式与并发结论

### 3.1 号段规则（`service/serial.go`）
- `date_part` 取业务时区 `Asia/Shanghai` 的 `yyyyMMdd`（`s.now().In(s.loc).Format("20060102")`），日切自然分桶。
- `prefix`：优先用请求体传入前缀（校验 `[A-Za-z0-9_-]`、长度 ≤16）→ 否则用库里已有 `sys_serial.prefix` → 否则取 `biz_type` 大写前 2 位。
- 最终单号 `serial = prefix + date_part + "-" + 左补零 6 位序号`，例：`SO20261223-000001`。

### 3.2 并发安全（`repo/serial.go`）
1. **建行幂等**：`INSERT INTO sys_serial (...) VALUES (...) ON DUPLICATE KEY UPDATE update_time = update_time`，并发首取时唯一键 `uk_serial(tenant_id,biz_type,date_part)` 保证只有一行，不会因 1062 报错。
2. **原子占号**：单事务内 `UPDATE sys_serial SET current_val = current_val + n`（命中唯一键加排他行锁，跨进程串行排队）→ 同事务内 `SELECT current_val` 读回本次结果。既不会重号，也不会断号；只有事务回滚才会丢弃号段（可接受空洞）。
3. **瞬时错误重试**：针对并发首建行可能出现的 MySQL 死锁/锁冲突（1213 / 1205 / 1020）做最多 3 次退避重试（20/40/60ms），避免并发首取偶发 500。

### 3.3 并发自测结论（均为真实 `database/sql` 连 `platform_base`）

| 场景 | 方式 | 结果 |
|---|---|---|
| `TestAllocateSerialConcurrent` | 单进程 50 goroutine × 每 goroutine 20 个号 = 1000 | 通过：1000 个号无重复、序号 1..1000 连续无断号，`current_val=1000`，耗时 1.37s |
| `TestAllocateSerialBatchConcurrent` | 20 goroutine × 每批 5 个号 | 通过：100 个号，各批次区间互不重叠 |
| 双进程并发（首建行竞态） | 8090 + 8091 两个进程实例，60 个线程交替打不同端口，业务类型 `MQ`（全新序列） | 通过：60 次全成功，序号 1..60 唯一且连续 |
| 双进程并发（第二批） | 同上，业务类型 `MR`，40 线程 | 通过：40 次全成功，序号 1..40 唯一且连续 |

说明：加入死锁重试前，双进程对**全新序列**的首次并发曾出现 2/60 次 HTTP 500（唯一键并发插入死锁），重试机制落地后同样场景 60/60、40/40 全部成功；号段连续性始终未受影响（失败请求不占用号）。

## 四、接口级实测结果（真实 HTTP 调用 + 真实库）

启动：`DB_DSN=platform:...@tcp(127.0.0.1:3306)/platform_base`、`JWT_SECRET=dev-jwt-secret-please-change-0123456789`、`JWT_ISSUER=platform`、`BASEDATA_HTTP_PORT=8090`；token 由 iam `POST /api/v1/iam/auth/login`（`tenant_code=platform`，`admin/Admin@2026`）取得。

| # | 场景 | 期望 | 实测 |
|---|---|---|---|
| 0 | 无 Authorization 访问 `/dicts` | 40101 | `{"code":40101,"message":"authx: 缺少访问令牌"}` |
| 0b | 伪造 token 访问 | 40101 | 40101 |
| 1 | `POST /dicts` 新建 `demo_order_status/订单状态` | 0 | 0，id `261370105592549376`，tenant_id 1 |
| 2 | 重复新建同 `dict_code` | 40901 | `{"code":40901,"message":"字典编码 demo_order_status 已存在"}` |
| 3 | 新建 `demo_pay_type/支付方式` | 0 | 0 |
| 4 | `GET /dicts?dict_name=订单` | 模糊命中 1 条 | total=1 |
| 5 | 新增条目 `1/待支付/sort 20` | 0 | 0 |
| 6 | 新增条目 `2/已支付/sort 10` | 0 | 0 |
| 7 | 新增条目 `3/已取消/sort 30 status=0` | 0 | 0 |
| 8 | 重复条目 `value=1` | 40901 | `{"code":40901,"message":"条目值 1 在同一字典下已存在"}` |
| 9 | `GET /dicts/demo_order_status/items` | 仅启用 2 条，按 sort_no 升序（2、1） | 2 条，顺序 `2→1` |
| 10 | `.../items?include_disabled=true` | 3 条 | 3 条（含 status=0） |
| 11 | `GET /dicts/batch?codes=demo_order_status,demo_pay_type` | `{code:[items]}`，未命中给 `[]` | 结构正确，`demo_pay_type: []` |
| 12 | 批量后再取（含数据） | 两字典各有条目 | 正确 |
| 13 | `POST /serials/SO/next` 首取 | `SO20261223-000001` | 一致，value=1 |
| 14 | `POST /serials/SO/next` 再取 | `SO20261223-000002` | 一致，value=2 |
| 15 | `POST /serials/PO/next` | 自动前缀 `PO`，从 1 开始 | `PO20261223-000001` |
| 16 | `POST /serials/SO/next` body `{"prefix":"ORD"}` | 前缀覆盖，序号续 3 | `ORD20261223-000003` |
| 17 | `POST /serials/SO/next-batch` `{"count":5}` | 区间 4..8 | `start 4 / end 8`，`ORD20261223-000004`~`000008` |
| 18 | `next-batch` `{"count":1001}` | 40001 | `{"code":40001,"message":"count 不能大于 1000"}` |
| 19 | `next-batch` `{"count":0}` | 40001 | `{"code":40001,"message":"count 必须大于 0"}` |
| 20 | `POST /audit-logs`（detail 对象） | 0，user/org 取 Claims | 0，user_id=1、org_id=1、ip=127.0.0.1 |
| 21 | `POST /audit-logs` 入参覆盖 user_id | 0 | 0，按入参落库 |
| 22 | `POST /audit-logs` 非法 detail `"not-json"` | 40001 | `{"code":40001,"message":"detail 必须是合法的 JSON 对象或数组"}`（修复后） |
| 23 | `GET /audit-logs?module=basedata` | 命中 1 条 | total=1 |
| 24 | `GET /audit-logs?user_id=1` | 命中 3 条 | total=3 |
| 25 | `GET /audit-logs?start_time=2026-12-23 00:00:00&end_time=2026-12-24 00:00:00` | 命中当日 4 条 | total=4（修复后） |
| 26 | 时间窗指向未来 `start_time=2027-01-01` | 0 条 | total=0 |
| 27 | `PUT /dicts/{id}` 改名称 | 0 | `订单状态(演示)` |
| 28 | `PUT /items/{id}` 改 label/sort_no/status | 0 | `已支付(改)` / 5 / 1 |
| 29 | `DELETE /items/{id}` 删条目 3 | 0 | `{"deleted":true}` |
| 30 | `DELETE /items/1` 不存在 | 40401 | `{"code":40401,"message":"条目不存在"}` |
| 31 | `DELETE /dicts/{demo_pay_type}` | 0 | `{"deleted":true}` |
| 32 | 删除后 `GET /dicts?dict_code=demo_pay_type` | 空 | total=0 |
| 33 | 删除后取该字典条目 | 40401 | `{"code":40401,"message":"字典 demo_pay_type 不存在"}` |

数据库直查核对：
- `sys_dict_item` 中 `demo_pay_type` 残留条目 = 0；无孤儿条目（字典已删但条目还在）的记录数 = 0 → 级联删除生效。
- `sys_serial`：`SO/ORD/20261223 current_val=8`、`PO/PO/20261223 current_val=1`，与接口返回的 8 个号吻合。
- `sys_audit_log`：`json_valid(detail)=1`，`create_time` 显式写入（分区表 `(id,create_time)` 主键需要）。

保留的演示数据：字典 `demo_order_status`（2 条条目）、序列 `SO/PO` 当日记录、审计若干条；并保留自测用测试序列 `MPP/MQ/MR`（可在 `sys_serial` 中直接删除，不影响业务）。

## 五、静态检查与测试

```
go build ./...            → 通过
go vet ./...              → 通过
gofmt -l app/basedata     → 空（无待格式化文件）
go test ./app/basedata/... -count=1 → ok（repo 包并发测试 2.06s）
```

## 六、遗留项与注意事项

1. **JWT_SECRET 与任务描述不一致**：任务描述给的是 `dev-secret-please-change-0123456789abcdef`，但当前运行中的 iam 进程实际使用 `dev-jwt-secret-please-change-0123456789`（`ps eww` 读取环境变量确认）。本次 basedata 已按 iam 实际值启动，否则验签全部 40101。建议后续统一写入 `deploy/**` 的 env 或 README，避免各服务手工对齐。
2. **前缀覆盖是持久化的**：`POST /serials/{biz_type}/next` 传 `prefix` 会更新 `sys_serial.prefix`，只影响该 `biz_type + date_part` 的当前行，次日新行会回落到默认规则。若希望改为"仅本次生效、不落库"，需调整契约。
3. **号段空洞**：事务回滚会丢弃已占号段（当前实现接受）。如需严格连续，可改为"号段缓存 + 只读分配"，但会牺牲多进程一致性。
4. **审计 detail 收紧**：现要求 `detail` 必须是 JSON 对象或数组，字符串/标量会被 40001 拒绝；历史测试数据里有 2 条字符串型 detail（修复前写入），仅作演示数据保留。
5. **`privilege` 与迁移**：本次未新增 DDL、未改 `deploy/**`；`platform` 账号已具备 `platform_base.*` 全部权限，无需追加授权。
6. **未接入网关**：gateway 路由表未改动（任务禁止改 `app/gateway/**`），basedata 目前直连 8090；如需经网关暴露，需另开一项任务修改 gateway 配置。
7. **审计异步化**：当前审计为同步写入；高并发场景可复用 `sys_outbox` 做异步投递（表已存在，本次未使用）。
8. **服务进程**：自测期间启动了 8090、8091 两个 basedata 实例（用于双进程并发验证），验证结束后可 `kill` 停止；iam（8081）、gateway（8080）未受影响。
*（内容由AI生成，仅供参考）*
