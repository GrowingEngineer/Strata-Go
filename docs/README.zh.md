---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_d99bd352002711f29b6352540072b1e8
    ReservedCode1: kuaCFD3fiX4+/zuYzWpaxIe2OOroimLUNuHL6SYygAwGNqTsNN6nYer2zxvtOFZIAJYx1SPpIvBIP8/TEnlbGK9a2ElDESon0F8NWc1c8jE8USERMPT1VmAZ/owpQfFCBsXmCytB2V/VV78HHeVAPDM3InArA1THpVpL8szNM+KaVA1BZ0LBO90vj28=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_d99bd352002711f29b6352540072b1e8
    ReservedCode2: kuaCFD3fiX4+/zuYzWpaxIe2OOroimLUNuHL6SYygAwGNqTsNN6nYer2zxvtOFZIAJYx1SPpIvBIP8/TEnlbGK9a2ElDESon0F8NWc1c8jE8USERMPT1VmAZ/owpQfFCBsXmCytB2V/VV78HHeVAPDM3InArA1THpVpL8szNM+KaVA1BZ0LBO90vj28=
---

> **中文** | [English](./README.md)

# 企业一体化平台 · 文档索引

本目录是 `strata` 项目的唯一文档入口。项目根目录：`/Users/chenghong/GolandProjects/strata`。

平台面向集团级内部管理，覆盖身份权限、流程审批、基础数据、文件、通知、协同办公、财务、经营、指标分析、数据集成等领域，共 12 个可运行服务（端口 8080–8091，网关 8080），每个服务均提供 `GET /healthz` 健康检查。服务拓扑、接口规模与数据模型的权威口径见 [00_overview_and_architecture.zh.md](./00_overview_and_architecture.zh.md)。

---

## 一、文档导航

| 分类 | 文档 | 用途 | 何时读 |
|---|---|---|---|
| 主文档 | [00_overview_and_architecture.zh.md](./00_overview_and_architecture.zh.md) | 平台定位、服务拓扑、代码结构、数据模型总览、关键链路、统一约定 | 第一次接触本项目，先读这一篇 |
| 主文档 | [01_api_inventory.zh.md](./01_api_inventory.zh.md) | 按服务分组的全量 HTTP 接口清单（方法 / 路径 / 说明） | 联调、写前端、写测试用例时查 |
| 主文档 | [02_deployment_and_startup.zh.md](./02_deployment_and_startup.zh.md) | 前置条件、`deploy/.env` 配置、中间件与服务启停、健康检查、Makefile 目标、故障排查 | 本地起环境、换机器部署、排查起不来 |
| 主文档 | [03_integration_acceptance_record.zh.md](./03_integration_acceptance_record.zh.md) | 验收环境、静态检查、全链路实测表、分域验收摘要、安全与反例验证、修复与遗留项 | 确认"到底哪些跑通了"时读 |
| 设计基线 | [system_architecture_design.zh.md](./system_architecture_design.zh.md) | 设计目标与已确认决策、总体架构、服务职责边界、多组织模型、统一登录与权限、流程中心、业务域设计、交互矩阵、数据一致性红线、技术栈、部署方案、实施计划 | 需要追溯"为什么这样设计"时读 |
| 设计方案 | [04_ai_agent_design.zh.md](./04_ai_agent_design.zh.md) | 智能体能力 V1（已实施）：流程 AI 节点 + MCP 工具网关（共用工具注册表）、PAT 与委派身份、写操作待确认、数据模型影响、里程碑与验收 | 了解 AI 能力边界与安全约束；维护 AI 节点 / MCP 工具时 |
| 计划 | [development_phase_plan.zh.md](./development_phase_plan.zh.md) | 四个里程碑、分阶段任务与验收标准、依赖与并行关系、开工前需定稿事项 | 排期、认领任务、判断某阶段是否完成 |
| 口径 | [naming_and_conventions.zh.md](./naming_and_conventions.zh.md) | 库划分（一服务一库，共 10 库）、Kafka Topic 命名、MinIO 与 ClickHouse 命名、变更同步清单、当前落地状态 | 新增表 / Topic / Bucket 前必读，避免命名漂移 |
| 批次交付 | [deliveries/](./deliveries) | 各批次真实交付与实测记录（见下文第四节） | 核对某批次的文件清单、接口、实测结果与遗留项 |
| 静态原型 | [prototype/index.html](./prototype/index.html) | 免后端即可打开的 HTML 原型总入口 | 评审交互稿、对外演示 |

### 建议阅读顺序

1. `00_overview_and_architecture.zh.md` → 建立全局认知（服务、端口、库、链路）。
2. `naming_and_conventions.zh.md` → 明确库 / Topic / 存储命名，避免后续开发返工。
3. `02_deployment_and_startup.zh.md` → 把环境跑起来。
4. `01_api_inventory.zh.md` + `deliveries/` → 按域查看接口与真实验收结果。
5. `03_integration_acceptance_record.zh.md` → 确认验收结论与遗留项。
6. 需要追溯设计动机时再读 `system_architecture_design.zh.md` 与 `development_phase_plan.zh.md`。

---

## 二、主文档说明

### 00_overview_and_architecture.zh.md

平台定位与技术栈、服务拓扑（端口 / 接口数 / 路由前缀）、代码目录结构、数据模型总览、关键链路（登录、审批、跨域调用）、统一约定（响应包装、错误码、鉴权头、分页、时间与金额类型）。是全仓库的索引型文档。

### 01_api_inventory.zh.md

先给出汇总，再按服务分章：网关（8080）、身份权限（8081）、流程引擎（8082）、基础数据（8090）、文件（8085）、通知（8086）、协同办公（8083）、财务（8084）、经营（8087）、指标分析（8088）、数据集成（8089）、AI 服务（8091）。接口条目均带方法与路径，可直接用于联调与用例编写。

### 02_deployment_and_startup.zh.md

从零到可用的操作手册：前置条件 → `deploy/.env` 各项变量含义 → 启动 MySQL / Redis / Kafka / ClickHouse / MinIO → 启动 12 个服务 → 健康检查与停止 → Makefile 目标（`build` / `vet` / `fmt` / `fmt-check` / `test` / `run-all` / `stop-all` / `health`）→ 常见故障排查。

### 03_integration_acceptance_record.zh.md

按"验收环境 → 静态检查 → 全链路实测表 → 分域验收摘要 → 安全与反例验证 → 本轮修复记录 → 遗留项"组织，实测均基于真实 HTTP 调用与真实库，结论可直接作为交付依据。

---

## 三、既有基线文档

| 文档 | 定位 | 核心内容 |
|---|---|---|
| [system_architecture_design.zh.md](./system_architecture_design.zh.md) | 设计基线（篇幅最长） | 设计目标与已确认决策、总体架构、12 个服务的职责边界、多组织模型、统一登录与权限、流程服务中心、各业务域设计、服务间交互矩阵、数据一致性与治理红线、技术栈选型、部署方案、实施计划、工程目录结构 |
| [development_phase_plan.zh.md](./development_phase_plan.zh.md) | 执行计划 | 阶段划分原则、四个里程碑、各阶段任务与验收标准、任务依赖与可并行项、开工前需定稿的三件事，并与说明书实施计划章节相互对应 |
| [naming_and_conventions.zh.md](./naming_and_conventions.zh.md) | 强制口径 | 一服务一库共 10 库的划分、Kafka Topic 命名规则、MinIO Bucket 与 ClickHouse 库表命名、改口径时必须同步修改的文件清单、当前落地状态 |
| [04_ai_agent_design.zh.md](./04_ai_agent_design.zh.md) | 设计方案（V1，已实施） | 流程 AI 节点（`AI` 节点类型、异步事件驱动执行、失败放行兜底）、MCP 工具网关（PAT、共用工具注册表、委派身份、R1 写操作确认）、`strata_ai` 表与 `wf_ai_task`、安全治理、里程碑与验收场景 |

> 口径类变更新增或调整时，除改代码外，必须同步更新 `naming_and_conventions.zh.md`，并按该文档的"变更同步清单"检查关联文件。

---

## 四、批次交付报告（deliveries/）

`deliveries/` 按批次留存真实交付记录，每份均含新增 / 修改文件清单与行数、接口清单、关键实现说明、真实 HTTP 实测结果、验收结论与遗留项。

| 批次 | 报告 | 覆盖范围 | 主要内容 |
|---|---|---|---|
| 第一批 | [basedata_delivery_report.zh.md](./deliveries/basedata_delivery_report.zh.md) | 基础数据服务（8090，前缀 `/api/v1/basedata`） | 文件清单、接口清单、统一单号实现方式与并发结论、接口级实测结果、静态检查与测试、遗留项 |
| 第二批 | [file_notify_delivery_report.zh.md](./deliveries/file_notify_delivery_report.zh.md) | 文件服务（8085）+ 通知中心（8086） | 新增文件清单、DDL 与数据库、接口清单、关键实现说明、经网关 8080 的实测结果、验收结果、遗留项 |
| 第三批 | [finance_delivery_report.zh.md](./deliveries/finance_delivery_report.zh.md) | 财务服务（8084，`app/finance`） | 完成范围、文件清单与行数、接口清单、实测结果、遗留项与注意事项 |
| 第四批 | [operation_delivery_report.zh.md](./deliveries/operation_delivery_report.zh.md) | 经营服务（8087，`biz_operation`） | 文件清单、完整接口清单、取号与状态口径、目标达成率算法、实测结果表、数据权限实测对比、遗留项、验收结论 |
| 第六批 | [bi_etl_delivery_report.zh.md](./deliveries/bi_etl_delivery_report.zh.md) | 指标分析（8088）+ 数据集成（8089） | 文件清单、ClickHouse 表 DDL 摘要、接口清单、指标口径与 ETL 任务定义、构建实测、ETL 与 BI 实测结果（真实状态码与数据量）、约束遵守情况、遗留项与建议 |

说明：批次编号沿用历史交付顺序，第五批在 `deliveries/` 中未留存独立报告；批次与阶段的对应关系见 [development_phase_plan.zh.md](./development_phase_plan.zh.md)。

---

## 五、静态原型（prototype/）

纯静态 HTML + 单文件样式，无需后端与依赖安装，直接用浏览器打开 `prototype/index.html` 即可浏览全部原型页。

| 分组 | 页面 |
|---|---|
| 总入口 | [index.html](./prototype/index.html) |
| 登录与权限 | [login.html](./prototype/login.html)、[approval-detail.html](./prototype/approval-detail.html) |
| 流程 | [workflow-list.html](./prototype/workflow-list.html)、[workflow-designer.html](./prototype/workflow-designer.html)、[workflow-form-design.html](./prototype/workflow-form-design.html)、[workflow-monitor.html](./prototype/workflow-monitor.html) |
| 协同办公 | [oa-workbench.html](./prototype/oa-workbench.html)、[oa-leave-form.html](./prototype/oa-leave-form.html) |
| 财务 | [finance-expense.html](./prototype/finance-expense.html)、[finance-budget.html](./prototype/finance-budget.html)、[finance-voucher.html](./prototype/finance-voucher.html) |
| 经营 | [operation-dashboard.html](./prototype/operation-dashboard.html)、[bigscreen.html](./prototype/bigscreen.html) |
| 样式 | [style.css](./prototype/style.css)（各页面共用） |

原型仅用于交互与视觉评审，不代表后端已实现能力；实际可用接口以 [01_api_inventory.zh.md](./01_api_inventory.zh.md) 为准。

---

## 六、维护约定

- 新增服务或接口后，同步更新 `01_api_inventory.zh.md` 与 `00_overview_and_architecture.zh.md` 的服务拓扑。
- 新增库 / 表 / Topic / Bucket 前，先确认 `naming_and_conventions.zh.md`，改口径后按该文档的变更同步清单逐项检查。
- 每批次完成后，将交付报告放入 `deliveries/` 并到本文件第四节登记，保持索引与实际文件一致。
- 索引中的链接均为相对路径，迁移目录时需同步调整。
- 每篇中文文档均有同名英文版（去掉 `.zh` 后缀，如 `00_overview_and_architecture.zh.md` ↔ `00_overview_and_architecture.md`），顶部互相跳转；修改时请同步维护两个版本。
- 代码注释统一为双语：中文原文在前、英文译文在后，以 ` | ` 分隔（如 `// 中文说明 | English explanation`），覆盖 Go、SQL、配置脚本、proto 与前端源码；修改注释时请同步维护两侧。
*（内容由AI生成，仅供参考）*
