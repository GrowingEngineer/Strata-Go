> **中文** | [English](./file_notify_delivery_report.md)

# 第二批交付报告：platform_file 文件服务 + platform_notify 通知中心

- 项目根：`/Users/chenghong/GolandProjects/platform`
- 日期：2026-12-23
- 结论：两个服务四层代码全部落地，增量 DDL 已导入本机 MySQL，file/notify 均已启动并经 gateway(8080) 完成端到端实测，`go build ./...`、`go vet ./...`、`gofmt -l app pkg`（空）、`go test ./...` 全部通过。

---

## 一、新增文件清单与行数

### 1.1 platform_file（8085，库 platform_file）

| 文件 | 行数 |
| --- | --- |
| app/file/cmd/main.go | 198 |
| app/file/internal/file/file.go | 21 |
| app/file/internal/file/model/model.go | 31 |
| app/file/internal/file/repo/repo.go | 231 |
| app/file/internal/file/service/service.go | 91 |
| app/file/internal/file/service/file.go | 364 |
| app/file/internal/file/service/policy.go | 123 |
| app/file/internal/file/service/storage.go | 148 |
| app/file/internal/file/service/policy_test.go | 71 |
| app/file/internal/file/httpapi/httpapi.go | 172 |
| app/file/internal/file/httpapi/file.go | 237 |

### 1.2 platform_notify（8086，库 platform_notify）

| 文件 | 行数 |
| --- | --- |
| app/notify/cmd/main.go | 201 |
| app/notify/internal/notify/notify.go | 21 |
| app/notify/internal/notify/model/model.go | 92 |
| app/notify/internal/notify/repo/repo.go | 384 |
| app/notify/internal/notify/service/service.go | 74 |
| app/notify/internal/notify/service/template.go | 174 |
| app/notify/internal/notify/service/message.go | 246 |
| app/notify/internal/notify/service/render.go | 59 |
| app/notify/internal/notify/service/consumer.go | 174 |
| app/notify/internal/notify/service/render_test.go | 51 |
| app/notify/internal/notify/service/consumer_test.go | 90 |
| app/notify/internal/notify/httpapi/httpapi.go | 148 |
| app/notify/internal/notify/httpapi/notify.go | 180 |

Go 代码合计 **3581 行**。

### 1.3 公共包与 DDL / 网关

| 文件 | 行数 | 说明 |
| --- | --- | --- |
| pkg/mqx/kafka.go | 121 | 新增 Kafka Consumer 封装（segmentio/kafka-go）。原 `pkg/mqx` 只有 Producer 与幂等包装，本次补齐 `NewConsumer/Subscribe/Close` |
| schema/2026_12_23_file_increment.sql | 50 | `sys_file` 增量字段：sha256 / deleted / upload_status / update_time |
| schema/03_notify.sql | 64 | 通知业务表建表（utf8mb4、IF NOT EXISTS 幂等） |
| deploy/mysql/init/03_notify.sql | 64 | 与 schema/03_notify.sql 字节一致（4015 字节已校验） |
| app/gateway/internal/gateway/routes.go | 仅改 `defaultServicePorts` | operation=8089、bi=8088、etl=8087、notify=8086、file=8085，其余业务逻辑未动 |

SQL 合计 178 行。

---

## 二、DDL 与数据库

### 2.1 sys_file 增量字段（原表缺字段）

原 `platform_file.sys_file` 缺少 sha256/deleted/upload_status/update_time，已通过 `schema/2026_12_23_file_increment.sql` 补齐并实际导入（导入结果 `FILE_DDL_OK`）。当前字段：

`id, tenant_id, file_name, object_key, file_size, content_type, md5, sha256, biz_type, biz_id, created_by, upload_status, deleted, create_time, update_time`

### 2.2 notify 新增表

`schema/03_notify.sql` → 已导入，`platform_notify` 现有表：`notify_template`、`notify_message`、`notify_send_log`、`sys_idempotent`、`sys_outbox`（导入结果 `NOTIFY_DDL_OK`）。

- `notify_template`：UNIQUE(tenant_id, template_code, channel)，channel ∈ INBOX/EMAIL/SMS/WEBHOOK
- `notify_message`：status(0 未读/1 已读)、send_status(0 待发/1 成功/2 失败)、retry_count，索引 `(receiver_id,status)`、`(tenant_id,create_time)`、`(biz_type,biz_id)`
- `notify_send_log`：message_id/channel/target/result/error_msg
- 全部 `bigint unsigned` 主键 + `tenant_id bigint unsigned` + `datetime(3)`，`CREATE TABLE IF NOT EXISTS` 幂等

导入命令：`mysql --default-character-set=utf8mb4`，容器 `platform-mysql`，未重启任何容器。

---

## 三、接口清单

### 3.1 file，前缀 `/api/v1/file`（除 /healthz 外均需 JWT，租户取 Claims.CompanyID）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | /healthz | 探活（公开） |
| POST | /files | multipart 上传，单/多文件，单文件 100MB，sha256 去重 |
| GET | /files | 分页：biz_type、biz_id、file_name 模糊 |
| GET | /files/{id} | 元数据 + 15 分钟预签名下载地址 |
| GET | /files/{id}/download | 流式下载，Content-Disposition 走 RFC 5987 |
| DELETE | /files/{id} | 逻辑删除（deleted=1，不动对象） |
| POST | /files/presign | 前端直传预签名 PUT 地址 |
| GET | /files/pending | 查询超 24 小时未完成直传记录（清理定时任务留 TODO） |
| POST | /files/{id}/complete | 直传完成后确认，StatObject 回填 size/content_type 并置 upload_status=1 |

### 3.2 notify，前缀 `/api/v1/notify`

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | /healthz | 探活（公开） |
| GET | /templates | 模板分页（含 channel/enabled 过滤） |
| POST | /templates | 新建模板 |
| PUT | /templates/{id} | 更新模板 |
| DELETE | /templates/{id} | 删除模板 |
| POST | /messages | 按 template_code + channel + receiver_ids + vars 渲染并批量落库 |
| GET | /messages?status=&page= | 我的消息（按 Claims.UserID） |
| GET | /messages/unread-count | 我的未读数 |
| POST | /messages/{id}/read | 单条已读 |
| POST | /messages/read-all | 全部已读 |

---

## 四、关键实现说明

### 4.1 MinIO 对象 key 与桶

- 桶：`platform-file`（业务）、`platform-archive`（归档），启动 `EnsureBuckets` 校验，缺失则创建，`BucketAlreadyOwnedByYou` 视为成功。
- 对象 key 规则：`yyyy/MM/dd/<file_id>-<安全文件名>`
- 实测样例：
  - `2026/12/23/261500320851431424-sample.png`
  - `2026/12/23/261500320926928896-sample.pdf`
  - `2026/12/23/261501062505041920-测试报告-中文名.txt`（中文名原样保留）
  - `2026/12/23/261501296043888640-直传测试.png`

### 4.2 去重实现

上传时边读边算 SHA256，先查 `(tenant_id, sha256, deleted=0)`：

- 命中：不写对象、不插新记录，返回已有 `file_id` 且 `dedup=true`；
- 未命中：生成雪花 ID → 计算对象 key → PutObject → 落库。

对象 key 放在 `file_id` 生成之后，因此不会出现对象被两条记录共享。

### 4.3 安全策略

- `SanitizeFileName`：去路径分隔符、去 `..`、去绝对路径前缀，中文名保留；
- `ValidateFileType`：MIME/扩展名白名单（图片、pdf、office、txt、zip、csv），脚本/可执行文件与未知扩展名一律拒绝；
- 单文件 100MB、单请求 560MB 上限。

### 4.4 通知渲染与投递

- `Render` 支持 `{{var}}`、`{{ .var }}`、`{{.var}}` 三种写法，缺失变量保留占位并通过 `missing_vars` 返回；
- INBOX：落库即 `send_status=1`（成功）并写 send_log；EMAIL/SMS/WEBHOOK：`send_status=0` 待发，写 send_log 占位并返回 note「外部通道未接入」。

### 4.5 事件消费幂等

- 订阅 `platform.workflow.process.completed.v1`，用 `pkg/mqx.WrapIdempotent` + `repo.Idempotent`（`sys_idempotent.idem_key = <topic>:<event_id>`）；
- `event_id` 优先取消息 Header，缺失回落 Key；两者都空则报 40001 且不提交位点（避免脏数据被吞）；
- 事件转 `template_code=wf_process_finished` 的 INBOX 通知，`send_status=1`，并写 send_log；
- `KAFKA_BROKERS` 未配置时日志明确「未启用事件消费」且不影响启动。

---

## 五、实测结果（全部经 gateway 8080）

登录：`POST /api/v1/iam/auth/login`（tenant_code=platform，admin/Admin@2026）→ `code=0`，拿到 access_token。

### 5.1 file 链路

| 步骤 | 请求 | 结果 |
| --- | --- | --- |
| 上传图片 | POST /api/v1/file/files（sample.png，105832B） | HTTP 200，code=0，dedup=false，id=261500320851431424，object_key=2026/12/23/261500320851431424-sample.png，content_type=image/png，sha256=6ebbf98716eba956d7358cae565db2df9ca9c6f91aac1fd1a3a720fd2705fb4a |
| 上传 PDF | POST /api/v1/file/files（sample.pdf，605B） | HTTP 200，code=0，dedup=false，id=261500320926928896，object_key=2026/12/23/261500320926928896-sample.pdf，content_type=application/pdf，sha256=bc141333cb920a2e6fac264e2e42d2bb5d483764f3f3f03a17cb3090ce59f180 |
| 元数据+预签名 | GET /api/v1/file/files/261500320851431424 | HTTP 200，返回预签名 URL（http://127.0.0.1:9005/platform-file/...?X-Amz-Expires=900），有效期 15 分钟 |
| 去重命中 | 重复上传同一图片 | HTTP 200，`dedup=true`，`id=261500320851431424`（复用原记录） |
| 流式下载 | GET /api/v1/file/files/261500320926928896/download | HTTP 200，Content-Type: application/pdf，Content-Length: 605，Content-Disposition: attachment; filename="sample.pdf"; filename*=UTF-8''sample.pdf；下载文件与原文件 `cmp` 字节一致 |
| 中文名下载 | GET /files/261501062505041920/download | HTTP 200，`filename*=UTF-8''%E6%B5%8B%E8%AF%95%E6%8A%A5%E5%91%8A-%E4%B8%AD%E6%96%87%E5%90%8D.txt`（RFC 5987 正确） |
| 逻辑删除 | DELETE /api/v1/file/files/261501062505041920 | HTTP 200，`deleted=true`；再查元数据 HTTP 404 `40401 文件不存在或已删除` |
| 分页查询 | GET /files?page=1&page_size=10&biz_type=demo&file_name=sample | HTTP 200，`data.list` 含 sample.png、sample.pdf，不含已删记录 |
| 可执行文件拦截 | 上传 bad.sh | HTTP 400，`40001 禁止上传可执行/脚本类文件: .sh` |
| 路径穿越清洗 | filename=`../../etc/evil.txt` | 落库 file_name=evil.txt，object_key=2026/12/23/261501063008358400-evil.txt |
| 预签名直传 | POST /files/presign → PUT 该 URL | presign 返回 file_id/object_key/url/method=PUT/headers/expire_at；PUT 返回 HTTP 200 |
| 直传确认 | POST /files/{id}/complete | HTTP 200，file_size=105832、content_type=image/png 回填，upload_status=1 |
| 待完成查询 | GET /files/pending?hours=24 | HTTP 200，返回未完成记录计数，附「定时清理 TODO」说明 |

### 5.2 notify 链路

| 步骤 | 请求 | 结果 |
| --- | --- | --- |
| 建模板（INBOX） | POST /templates | HTTP 200，code=0，id=261501997918720000，template_code=task_assigned，channel=INBOX |
| 建模板（EMAIL） | POST /templates | HTTP 200 |
| 模板列表 | GET /templates | HTTP 200，total=2（task_assigned/EMAIL、task_assigned/INBOX） |
| 批量发送 3 人 | POST /messages（receiver_ids=[1,2,3]，vars={taskName,dueDate}） | HTTP 200，`count=3`，title=「您有新的待办：费用报销审批」，content=「尊敬的用户，流程【费用报销审批】已分配给您，请于 2026-12-26 前处理。」，三条均 send_status=1 |
| EMAIL 通道 | POST /messages（channel=EMAIL） | HTTP 200，send_status=0（待发），note=「外部通道未接入，消息已置为待发并写入 notify_send_log 占位」 |
| 未读数 | GET /messages/unread-count | HTTP 200，`unread=4` |
| 我的消息 | GET /messages?status=0&page=1&page_size=20 | HTTP 200，total=4 |
| 单条已读 | POST /messages/261502731577987072/read | HTTP 200，`updated=1`，未读数降为 3 |
| 全部已读 | POST /messages/read-all | HTTP 200，`updated=3`，未读数归 **0** |
| 已读列表 | GET /messages?status=1 | HTTP 200，total=4，read_time 全部非空 |
| 模板更新 | PUT /templates/{id}（enabled=false） | HTTP 200，字段已更新 |
| 停用模板发送 | POST /messages | HTTP 404，`40401 记录不存在`（停用后不再可用） |
| 模板删除 | DELETE /templates/{id} | HTTP 200，`deleted=true` |

### 5.3 事件消费（真实 Kafka）

宿主机 `127.0.0.1:9092` 可连，但 broker 的 `KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://kafka:9092`，宿主机无法解析 `kafka` 主机名，故真实消费在容器网络内验证（`platform_platform-net`，一次性 `--rm` 容器，未重启或重建任何既有容器，验证后已删除）：

| 步骤 | 结果 |
| --- | --- |
| 启动消费者 | 日志「事件消费已启动 brokers=kafka:9092 group=platform-notify-e2e topic=platform.workflow.process.completed.v1」 |
| 投递事件（key=evt-e2e-1798037033） | 日志「流程事件已转通知 event_id=evt-e2e-1798037033 process_instance=770001 result=approved tenant_id=1」 |
| 重复投递同一 event_id | 无新增消费日志，未产生第二条消息 |
| 数据库校验 | `notify_message` 该 biz_id 仅 1 条（id=261504240826978304，receiver_id=1，send_status=1），`sys_idempotent` 幂等键 1 条，`notify_send_log` 1 条 |
| 无 event_id 消息 | 日志「消息处理失败，稍后重试 err=40001: 事件缺少 event_id，无法保证幂等」，位点不提交（符合设计，避免脏消息被吞） |

另有 DB 级集成测试 `TestEventConsumerIdempotent`（设置 `NOTIFY_TEST_DSN` 时执行）：同一 event_id 连投两次 → 通知仅 1 条、幂等键 1 条，PASS。

---

## 六、验收结果

| 项目 | 命令 | 结果 |
| --- | --- | --- |
| 编译 | `go build ./...` | BUILD_OK |
| 静态检查 | `go vet ./...` | VET_OK |
| 格式 | `gofmt -l app pkg` | 空（GOFMT_CLEAN） |
| 单测 | `go test ./...` | 全过：basedata/repo、file/service、iam/service、notify/service、workflow/service |
| DDL 导入 | file 增量 + notify 建表 | FILE_DDL_OK / NOTIFY_DDL_OK，表与字段均已核对 |
| gateway 路由 | 启动日志 | `/api/v1/file -> 127.0.0.1:8085`、`/api/v1/notify -> 127.0.0.1:8086` 已生效 |

服务运行态：file 8085、notify 8086、gateway 8080 均健康（notify 与 file 均经 `/healthz` 返回 `code=0`）。

---

## 七、遗留项

1. **Kafka 跨宿主机访问**：broker 广告地址为 `kafka:9092`，宿主机无法解析。需在 compose 中为 Kafka 增加宿主机可解析的 advertised listener（如 `PLAINTEXT_HOST://127.0.0.1:9092`），否则宿主机上的 notify 消费者只能反复重连（不影响服务本身启动与其他接口）。本次未改 compose，也未重启容器。
2. **外部通道未接入**：EMAIL/SMS/WEBHOOK 仅落待发 + send_log 占位，无真实投递与重试任务（`retry_count` 字段已预留）。
3. **直传未完成记录清理**：已提供 `GET /files/pending` 查询与 24 小时口径说明，定时回收任务留 TODO，未实现自动删除。
4. **归档桶 `platform-archive`** 已创建并纳入启动校验，但本批无归档写入业务（留给后续 OA/档案场景）。
5. notify 消息的接收人仅按 `Claims.UserID` 过滤；跨租户/跨组织的可见性策略待后续按业务细化。
