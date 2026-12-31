> **中文** | [English](./finance_delivery_report.md)

# platform / app/finance 交付报告

- 交付范围：`/Users/chenghong/GolandProjects/platform` 的 `app/finance`（财务服务，端口 8084）
- 报告生成时间：2026-12-24
- 验收方式：全量静态检查 + 经 gateway（8080）真实 HTTP 端到端实测
- 结论：**构建、静态检查、单测全绿；科目/期间/凭证/试算平衡/报销/预算/发票/付款九条链路实测通过，关键异常分支返回码与业务口径一致。**

---

## 一、完成范围

finance 服务按「科目 → 期间 → 凭证 → 试算平衡 → 报销/预算/发票/付款 → 报表」的完整财务闭环落地，本轮收尾工作在已有的 model 层、repo 层、service 层之上补齐 HTTP 层与进程装配：

1. **HTTP 层补齐**：新增发票 `invoice.go`、付款 `payment.go` 两个 handler 文件，修复 `budget.go` 的类型引用与缺失 import，使 `httpapi` 包由编译失败转为通过。
2. **进程装配核对**：`cmd/main.go` 已完整装配 `FINANCE_HTTP_PORT`（默认 8084）、`DB_DSN`、`JWT_SECRET` 强校验、`GATEWAY_BASE_URL`、流程编码 `fin_expense` / `fin_payment`、可选 `KAFKA_BROKERS` 事件消费、未配置 Kafka 时的 60 秒兜底轮询、OTel 与优雅关闭（`ShutdownTimeout`）。
3. **后台同步鉴权修正**：服务令牌非 iam 会话，无法通过 gateway 的 Redis 会话校验（返回 40101），故兜底轮询改为优先走 `WORKFLOW_DIRECT_URL` 直连 workflow，未注入时回退 gateway。
4. **单测补充**：新增 `httpapi` 辅助函数测试与 `service` 轮询状态映射测试，与既有 model 层测试共同覆盖凭证平衡、预算四态、金额等值、分页与时间参数解析等口径。
5. **端到端验收**：在本机启动 8084 实例，经 8080 gateway 完成全链路实测，含 7 类异常分支。

---

## 二、文件清单与行数

### 2.1 HTTP 层（`app/finance/internal/finance/httpapi/`）

| 文件 | 行数 | 说明 |
|---|---|---|
| `httpapi.go` | 235 | 路由注册（38 个端点）、JWT 中间件、统一 envelope 与通用辅助函数 |
| `account.go` | 95 | 科目树查询、科目新增/修改 |
| `period.go` | 113 | 期间列表、初始化、关账、反关账 |
| `voucher.go` | 182 | 凭证创建/修改/过账/作废/详情/列表 |
| `report.go` | 39 | 试算平衡报表（含 `with_opening` 期初口径） |
| `expense.go` | 210 | 报销创建/修改/提交/撤回/详情/列表/生成凭证 |
| `budget.go` | 179 | 预算列表/创建/修改/执行明细/释放/消费 |
| `invoice.go` | 87 | 新增：发票登记、分页查询、验真 |
| `payment.go` | 86 | 新增：付款创建、分页查询、提交审批、支付完成 |
| `helpers_test.go` | 91 | 新增：`pageReq` / `timeRange` / `queryInt` / `bearerToken` 单测 |

### 2.2 服务与装配层

| 文件 | 行数 | 说明 |
|---|---|---|
| `cmd/main.go` | 225 | 端口/DSN/JWT/Gateway/流程编码/可选 Kafka 装配、`SetWorkflowDirect` 注入、优雅关闭 |
| `service/service.go` | 216 | 选项常量、`DefaultWorkflowDirectURL`、身份解析 |
| `service/consumer.go` | 353 | 事件消费 + 60 秒兜底轮询；`syncOne` 优先直连 workflow |
| `service/consumer_test.go` | 46 | 新增：流程状态映射、令牌缺失、无效实例跳过 |
| `service/{account,period,voucher,expense,budget,invoice,payment,report,deps}.go` | 2342 | 业务逻辑（本轮未重写，按导出签名对接） |
| `model/model.go` + `model_test.go` | 529 | 领域模型与既有单测 |
| `repo/*.go`（9 个文件） | 1715 | 数据访问层 |

finance 模块合计 6985 行。

---

## 三、接口清单

前缀 `/api/v1/finance`，除 `/healthz` 外均要求 `Authorization: Bearer <JWT>`，金额字段一律为 JSON **字符串**（`decimals.Amount`）。

| 分组 | 方法与路径 | 说明 |
|---|---|---|
| 健康 | `GET /healthz` | 公开探活 |
| 科目 | `GET /accounts/tree`、`POST /accounts`、`PUT /accounts/{id}` | 科目树、新增、修改 |
| 期间 | `GET /periods`、`POST /periods`、`POST /periods/{year}/{month}/close`、`POST /periods/{year}/{month}/reopen` | 期间查询、初始化、关账、反关账 |
| 凭证 | `POST /vouchers`、`GET /vouchers`、`GET /vouchers/{id}`、`PUT /vouchers/{id}`、`POST /vouchers/{id}/post`、`POST /vouchers/{id}/void` | 创建、列表、详情、修改、过账、作废 |
| 报表 | `GET /reports/trial-balance` | 试算平衡（`with_opening=true` 带期初） |
| 报销 | `POST /expenses`、`GET /expenses`、`GET /expenses/{id}`、`PUT /expenses/{id}`、`POST /expenses/{id}/submit`、`POST /expenses/{id}/cancel`、`POST /expenses/{id}/voucher` | 建单、列表、详情、修改、提交、撤回、生成凭证 |
| 预算 | `GET /budgets`、`POST /budgets`、`PUT /budgets/{id}`、`GET /budgets/{id}/execs`、`POST /budgets/{id}/release`、`POST /budgets/{id}/consume` | 预算 CRUD、执行明细、释放、消费 |
| 发票 | `POST /invoices`、`GET /invoices`、`POST /invoices/{id}/verify` | 登记、查询、验真 |
| 付款 | `POST /payments`、`GET /payments`、`POST /payments/{id}/submit`、`POST /payments/{id}/pay` | 创建、查询、提交审批、支付完成 |

---

## 四、实测结果

### 4.1 静态验收

| 检查项 | 命令 | 结果 |
|---|---|---|
| 全仓构建 | `go build ./...` | 通过（`BUILD_OK`） |
| 静态分析 | `go vet ./...` | 无告警 |
| 格式 | `gofmt -l app pkg` | 输出为空 |
| 单测 | `go test ./...` | 10 个含测试包全部 `ok`（finance 的 httpapi / model / service 三个包通过） |

### 4.2 基础账务链路

| 序号 | 场景 | 请求 | 结果摘要 |
|---|---|---|---|
| A1 | 建父科目 | `POST /accounts` ×5（1001/2241/2221/6602/1403） | 200 / code=0 |
| A2 | 建叶子科目 | `POST /accounts` ×9（100201、224101、222101、660201~660204、660299、140301） | 200 / code=0 |
| A3 | 科目树 | `GET /accounts/tree` | 200 / code=0，5 父 + 9 叶 |
| A4 | 初始化期间 | `POST /periods`（2026） | 200 / code=0，12 个月均 `OPEN` |
| B1 | 建凭证 V1 | `POST /vouchers` | 200 / code=0，`VO20261224-000001-202612`，借 872 / 贷 872，`DRAFT` |
| B2 | 建凭证 V2 | `POST /vouchers` | 200 / code=0，`VO20261224-000002-202612`，借 500 / 贷 500，`DRAFT` |
| B3 | 过账 V1、V2 | `POST /vouchers/{id}/post` | 200 / code=0，状态 `POSTED` |
| B4 | 试算平衡 | `GET /reports/trial-balance?year=2026&month=12` | 200 / code=0，借 872 = 贷 872，`balanced=true` |
| B5 | 作废 V2 | `POST /vouchers/{id}/void` | 200 / code=0，状态 `VOID`；复算平衡仍 872/872 |

### 4.3 异常分支

| 序号 | 场景 | 期望 | 实际 |
|---|---|---|---|
| C1 | 借贷不平（借 100 / 贷 99） | 400 / 40001 | **400 / 40001**「借贷不平衡：借方合计 100.00，贷方合计 99.00」 |
| C2 | 重复过账已 POSTED 凭证 | 412 / 41201 | **412 / 41201**「凭证已过账，禁止重复过账」 |
| C3 | 关账（2026-10）后建凭证 | 拒绝 | 关账 200 / code=0 → 建凭证 **409 / 40901**「会计期间已关账，禁止新增或修改凭证」 |
| C4 | 反关账缺 `reason` | 400 / 40001 | **400 / 40001**；补齐 reason 后反关账 200 / code=0 |
| C5 | 非叶子科目记账 | 400 / 40001 | **400 / 40001** |

### 4.4 报销 / 预算链路

| 序号 | 场景 | 结果摘要 |
|---|---|---|
| D1 | 建预算（2026 / 660201 / 5000） | 200 / code=0，`total=5000 used=0 frozen=0 version=1` |
| D2 | 手工消费无冻结额 | **412 / 41201**「预算冻结额不足，无法转为已用」 |
| D3 | 手工释放无冻结额 | **412 / 41201**「预算冻结额不足，释放预算失败」 |
| D4 | 预算乐观锁 | 用旧 `version=1` 更新总额 → **409 / 40901**「预算已被其他人修改，请刷新后重试」 |
| D5 | 建报销单（明细 800+400） | 200 / code=0，`EX20261224-000001`，`total_amount=1200`，`DRAFT`，预算冻结 1200 |
| D6 | 明细合计不符（总额 1000 / 明细 900） | **400 / 40001**「报销总额与明细合计不一致：总额 1000.00，明细合计 900.00」 |
| D7 | 预算可用额不足 | **400 / 40001**「预算可用额不足：预算 … 可用 100.00，本次申请 500.00」 |
| D8 | 提交报销 | 200 / code=0，`RUNNING`，`process_inst_id=261737973723172864` |
| D9 | 审批待办 | 待办 `node_key=n1`「财务审批」，`status=PENDING`；`POST /workflow/tasks/{id}/approve` → 200 / code=0 |
| D10 | 状态回写 | 兜底轮询日志 `scanned=1 updated=1`，报销状态 `APPROVED` |
| D11 | 生成报销凭证 | 200 / code=0，生成 `VO20261224-000003-202612`，借 1200 / 贷 1200，`DRAFT` |
| D12 | 重复生成凭证 | **412 / 41201**「该报销单已生成凭证，禁止重复生成」 |
| D13 | 预算冻结转已用 | 预算 `total=8000 used=1200 frozen=0 version=4`（冻结全额转已用） |

### 4.5 发票与付款链路

| 序号 | 场景 | 结果摘要 |
|---|---|---|
| E1 | 发票登记 | 200 / code=0，`INV20261224001`，金额 800、税额 72，`UNVERIFIED` |
| E2 | 发票查询 | 200 / code=0，列表 1 条，金额字符串 `800` |
| E3 | 发票验真 | 200 / code=0，`verify_status=PASSED` |
| E4 | 同号重复登记 | **409 / 40901**「发票号已存在: INV20261224001」 |
| F1 | 付款创建 | 200 / code=0，`PA20261224-000001`，金额 1200，`DRAFT` |
| F2 | 付款提交 | 200 / code=0，`RUNNING`，`process_inst_id=261741353958903808` |
| F3 | 审批通过 | 200 / code=0（`fin_payment` 单级审批） |
| F4 | 状态回写 | 轮询回写后状态 `APPROVED` |
| F5 | 支付完成 | 200 / code=0，`status=PAID`，`voucher_id=261741647950254080` |

### 4.6 汇总复算

| 序号 | 场景 | 结果 |
|---|---|---|
| G1 | 报销凭证（1200）与付款凭证（1200）过账 | 均 200 / code=0 → `POSTED` |
| G2 | 过账后试算平衡 | 200 / code=0，借 **3272** = 贷 **3272**，`balanced=true` |
| G3 | 分科目余额 | 100201 贷 2072；222101 借 72；224101 借 1200 / 贷 1200；660201 借 1600；660202 借 400 |

科目余额满足「报销进费用与进项税、付款冲其他应付款并出银行存款」的预期分录结构，借贷双向自平衡。

---

## 五、遗留项与注意事项

1. **发票与付款缺详情接口**：当前仅提供列表与动作端点，service 层亦无 `GetInvoice` / `GetPayment`。前端如需单条详情，需后续补 `GET /invoices/{id}`、`GET /payments/{id}` 与对应 service 方法（本轮按任务清单未扩展）。
2. **报销/付款生成的凭证为 `DRAFT`**：不会自动计入试算平衡，需经 `POST /vouchers/{id}/post` 过账；本轮已用该接口验证过账后平衡成立。是否改为自动过账属产品口径决策，未擅自变更。
3. **后台同步走直连**：兜底轮询与事件消费使用服务令牌签名，非 iam 会话，无法通过 gateway 的 Redis 会话校验（实测 40101「登录状态已失效」）。已改为优先 `WORKFLOW_DIRECT_URL`（默认 `http://127.0.0.1:8082`）直连 workflow，部署时须确保该地址可达。
4. **Kafka 未启用时的降级路径**：未配置 `KAFKA_BROKERS` 时打印「未启用事件消费」并启用 60 秒轮询同步（`FINANCE_POLL_INTERVAL_SECONDS` 可调），本轮验收即运行于该模式。
5. **流程定义属验收脚手架**：`fin_expense`（id 261737671401934848）、`fin_payment`（id 261737671485820928）为本次通过 workflow API 创建并发布的单级审批定义，生产环境应按真实审批节点重建。
6. **数据环境**：验收数据写入本机 `biz_finance` 库（2026 年 12 月期间、10 张科目、3 张有效凭证、1 张报销单、1 张付款单、1 张发票、2 条预算），未清理，便于复核；未重启或重建任何容器。