> **English** | [中文](./file_notify_delivery_report.zh.md)

# Batch 2 Delivery Report: platform_file File Service + platform_notify Notification Center

- Project root: `/Users/chenghong/GolandProjects/platform`
- Date: 2026-12-23
- Conclusion: the four-layer code of both services is in place, the incremental DDL has been imported into the local MySQL, file and notify are both started and passed end-to-end testing through gateway (8080); `go build ./...`, `go vet ./...`, `gofmt -l app pkg` (empty) and `go test ./...` all pass.

---

## 1. Added Files and Line Counts

### 1.1 platform_file (8085, database platform_file)

| File | Lines |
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

### 1.2 platform_notify (8086, database platform_notify)

| File | Lines |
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

Go code total: **3,581 lines**.

### 1.3 Shared Packages, DDL and Gateway

| File | Lines | Notes |
| --- | --- | --- |
| pkg/mqx/kafka.go | 121 | New Kafka Consumer wrapper (segmentio/kafka-go). `pkg/mqx` previously had only a producer and idempotency wrapper; this adds `NewConsumer/Subscribe/Close` |
| schema/2026_12_23_file_increment.sql | 50 | `sys_file` incremental columns: sha256 / deleted / upload_status / update_time |
| schema/03_notify.sql | 64 | Notification business tables (utf8mb4, IF NOT EXISTS, idempotent) |
| deploy/mysql/init/03_notify.sql | 64 | Byte-identical to schema/03_notify.sql (4015 bytes verified) |
| app/gateway/internal/gateway/routes.go | `defaultServicePorts` only | operation=8089, bi=8088, etl=8087, notify=8086, file=8085; no other business logic touched |

SQL total: 178 lines.

---

## 2. DDL and Databases

### 2.1 sys_file Incremental Columns (missing in the original table)

The original `platform_file.sys_file` lacked sha256/deleted/upload_status/update_time; they were added through `schema/2026_12_23_file_increment.sql` and actually imported (`FILE_DDL_OK`). Current columns:

`id, tenant_id, file_name, object_key, file_size, content_type, md5, sha256, biz_type, biz_id, created_by, upload_status, deleted, create_time, update_time`

### 2.2 New notify Tables

`schema/03_notify.sql` → imported; `platform_notify` now has `notify_template`, `notify_message`, `notify_send_log`, `sys_idempotent`, `sys_outbox` (`NOTIFY_DDL_OK`).

- `notify_template`: UNIQUE(tenant_id, template_code, channel), channel ∈ INBOX/EMAIL/SMS/WEBHOOK
- `notify_message`: status (0 unread / 1 read), send_status (0 pending / 1 success / 2 failed), retry_count; indexes `(receiver_id,status)`, `(tenant_id,create_time)`, `(biz_type,biz_id)`
- `notify_send_log`: message_id/channel/target/result/error_msg
- All use `bigint unsigned` primary keys, `tenant_id bigint unsigned` and `datetime(3)`; `CREATE TABLE IF NOT EXISTS` is idempotent

Import command: `mysql --default-character-set=utf8mb4` against container `platform-mysql`; no containers restarted.

---

## 3. API Inventory

### 3.1 file, prefix `/api/v1/file` (JWT required except /healthz; tenant from Claims.CompanyID)

| Method | Path | Notes |
| --- | --- | --- |
| GET | /healthz | Liveness probe (public) |
| POST | /files | multipart upload, single/multiple files, 100MB per file, sha256 deduplication |
| GET | /files | Paginated; fuzzy filters biz_type, biz_id, file_name |
| GET | /files/{id} | Metadata + 15-minute presigned download URL |
| GET | /files/{id}/download | Streaming download; Content-Disposition uses RFC 5987 |
| DELETE | /files/{id} | Logical delete (deleted=1, object untouched) |
| POST | /files/presign | Presigned PUT URL for front-end direct upload |
| GET | /files/pending | Direct-upload records incomplete for over 24 hours (scheduled cleanup left as TODO) |
| POST | /files/{id}/complete | Confirm completion of direct upload: StatObject backfills size/content_type and sets upload_status=1 |

### 3.2 notify, prefix `/api/v1/notify`

| Method | Path | Notes |
| --- | --- | --- |
| GET | /healthz | Liveness probe (public) |
| GET | /templates | Paginated templates (channel/enabled filters) |
| POST | /templates | Create template |
| PUT | /templates/{id} | Update template |
| DELETE | /templates/{id} | Delete template |
| POST | /messages | Render by template_code + channel + receiver_ids + vars and batch insert |
| GET | /messages?status=&page= | My messages (by Claims.UserID) |
| GET | /messages/unread-count | My unread count |
| POST | /messages/{id}/read | Mark one as read |
| POST | /messages/read-all | Mark all as read |

---

## 4. Key Implementation Notes

### 4.1 MinIO Object Keys and Buckets

- Buckets: `platform-file` (business), `platform-archive` (archive); `EnsureBuckets` validates at startup and creates missing ones, treating `BucketAlreadyOwnedByYou` as success.
- Object key rule: `yyyy/MM/dd/<file_id>-<safe file name>`
- Measured samples:
  - `2026/12/23/261500320851431424-sample.png`
  - `2026/12/23/261500320926928896-sample.pdf`
  - `2026/12/23/261501062505041920-测试报告-中文名.txt` (Chinese file names preserved verbatim)
  - `2026/12/23/261501296043888640-直传测试.png`

### 4.2 Deduplication

SHA256 is computed while streaming the upload; first query `(tenant_id, sha256, deleted=0)`:

- Hit: no object written, no new record inserted; returns the existing `file_id` with `dedup=true`;
- Miss: generate snowflake ID → compute object key → PutObject → insert record.

The object key is built after the `file_id` exists, so one object is never shared by two records.

### 4.3 Security Policy

- `SanitizeFileName`: strips path separators, `..` and absolute-path prefixes; Chinese names preserved;
- `ValidateFileType`: MIME/extension allow-list (images, pdf, office, txt, zip, csv); scripts, executables and unknown extensions rejected;
- Limits: 100MB per file, 560MB per request.

### 4.4 Notification Rendering and Delivery

- `Render` supports `{{var}}`, `{{ .var }}` and `{{.var}}`; missing variables keep the placeholder and are reported via `missing_vars`;
- INBOX: stored with `send_status=1` (success) and a send_log row; EMAIL/SMS/WEBHOOK: `send_status=0` pending, with a send_log placeholder and the note "external channel not connected".

### 4.5 Event Consumption Idempotency

- Subscribes to `platform.workflow.process.completed.v1`, using `pkg/mqx.WrapIdempotent` + `repo.Idempotent` (`sys_idempotent.idem_key = <topic>:<event_id>`);
- `event_id` comes from the message header first, then the key; if both are empty it returns 40001 without committing the offset (so bad data is not swallowed);
- The event becomes an INBOX notification with `template_code=wf_process_finished`, `send_status=1`, plus a send_log row;
- When `KAFKA_BROKERS` is unset the log states "event consumption disabled" without affecting startup.

---

## 5. Test Results (all through gateway 8080)

Sign-in: `POST /api/v1/iam/auth/login` (tenant_code=platform, admin/Admin@2026) → `code=0`, access_token obtained.

### 5.1 file Flow

| Step | Request | Result |
| --- | --- | --- |
| Upload image | POST /api/v1/file/files (sample.png, 105832B) | HTTP 200, code=0, dedup=false, id=261500320851431424, object_key=2026/12/23/261500320851431424-sample.png, content_type=image/png, sha256=6ebbf98716eba956d7358cae565db2df9ca9c6f91aac1fd1a3a720fd2705fb4a |
| Upload PDF | POST /api/v1/file/files (sample.pdf, 605B) | HTTP 200, code=0, dedup=false, id=261500320926928896, object_key=2026/12/23/261500320926928896-sample.pdf, content_type=application/pdf, sha256=bc141333cb920a2e6fac264e2e42d2bb5d483764f3f3f03a17cb3090ce59f180 |
| Metadata + presign | GET /api/v1/file/files/261500320851431424 | HTTP 200, presigned URL returned (http://127.0.0.1:9005/platform-file/...?X-Amz-Expires=900), valid 15 minutes |
| Dedup hit | Upload the same image again | HTTP 200, `dedup=true`, `id=261500320851431424` (existing record reused) |
| Streaming download | GET /api/v1/file/files/261500320926928896/download | HTTP 200, Content-Type: application/pdf, Content-Length: 605, Content-Disposition: attachment; filename="sample.pdf"; filename*=UTF-8''sample.pdf; downloaded file byte-identical (`cmp`) |
| Chinese name download | GET /files/261501062505041920/download | HTTP 200, `filename*=UTF-8''%E6%B5%8B%E8%AF%95%E6%8A%A5%E5%91%8A-%E4%B8%AD%E6%96%87%E5%90%8D.txt` (RFC 5987 correct) |
| Logical delete | DELETE /api/v1/file/files/261501062505041920 | HTTP 200, `deleted=true`; metadata afterwards HTTP 404 `40401 file not found or deleted` |
| Paginated query | GET /files?page=1&page_size=10&biz_type=demo&file_name=sample | HTTP 200, `data.list` contains sample.png and sample.pdf, deleted record excluded |
| Executable blocked | Upload bad.sh | HTTP 400, `40001 executable/script files are forbidden: .sh` |
| Path traversal sanitized | filename=`../../etc/evil.txt` | Stored file_name=evil.txt, object_key=2026/12/23/261501063008358400-evil.txt |
| Presigned direct upload | POST /files/presign → PUT to that URL | presign returns file_id/object_key/url/method=PUT/headers/expire_at; PUT returns HTTP 200 |
| Direct-upload confirm | POST /files/{id}/complete | HTTP 200, file_size=105832 and content_type=image/png backfilled, upload_status=1 |
| Pending query | GET /files/pending?hours=24 | HTTP 200, count of incomplete records, with the "scheduled cleanup TODO" note |

### 5.2 notify Flow

| Step | Request | Result |
| --- | --- | --- |
| Create template (INBOX) | POST /templates | HTTP 200, code=0, id=261501997918720000, template_code=task_assigned, channel=INBOX |
| Create template (EMAIL) | POST /templates | HTTP 200 |
| Template list | GET /templates | HTTP 200, total=2 (task_assigned/EMAIL, task_assigned/INBOX) |
| Batch send to 3 users | POST /messages (receiver_ids=[1,2,3], vars={taskName,dueDate}) | HTTP 200, `count=3`, title="You have a new todo: Expense Approval", content="Dear user, process [Expense Approval] has been assigned to you; please handle it before 2026-12-26.", all three send_status=1 |
| EMAIL channel | POST /messages (channel=EMAIL) | HTTP 200, send_status=0 (pending), note="External channel not connected; message queued as pending with a notify_send_log placeholder" |
| Unread count | GET /messages/unread-count | HTTP 200, `unread=4` |
| My messages | GET /messages?status=0&page=1&page_size=20 | HTTP 200, total=4 |
| Mark one read | POST /messages/261502731577987072/read | HTTP 200, `updated=1`, unread count drops to 3 |
| Mark all read | POST /messages/read-all | HTTP 200, `updated=3`, unread count **0** |
| Read list | GET /messages?status=1 | HTTP 200, total=4, all read_time non-empty |
| Update template | PUT /templates/{id} (enabled=false) | HTTP 200, fields updated |
| Send with disabled template | POST /messages | HTTP 404, `40401 record not found` (disabled templates are unusable) |
| Delete template | DELETE /templates/{id} | HTTP 200, `deleted=true` |

### 5.3 Event Consumption (real Kafka)

The host can connect to `127.0.0.1:9092`, but the broker's `KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://kafka:9092` means the host cannot resolve `kafka`. Real consumption was therefore verified inside the container network (`platform_platform-net`, one-off `--rm` container; no existing container restarted or rebuilt; removed after verification):

| Step | Result |
| --- | --- |
| Start consumer | Log "event consumption started brokers=kafka:9092 group=platform-notify-e2e topic=platform.workflow.process.completed.v1" |
| Deliver event (key=evt-e2e-1798037033) | Log "process event converted to notification event_id=evt-e2e-1798037033 process_instance=770001 result=approved tenant_id=1" |
| Re-deliver the same event_id | No new consumption log, no second message produced |
| Database check | `notify_message` has exactly 1 row for that biz_id (id=261504240826978304, receiver_id=1, send_status=1), `sys_idempotent` 1 idempotency key, `notify_send_log` 1 row |
| Message without event_id | Log "message processing failed, will retry err=40001: event missing event_id, idempotency cannot be guaranteed"; offset not committed (by design, so bad messages are not swallowed) |

There is also a DB-level integration test `TestEventConsumerIdempotent` (runs when `NOTIFY_TEST_DSN` is set): the same event_id delivered twice → 1 notification, 1 idempotency key, PASS.

---

## 6. Acceptance Results

| Item | Command | Result |
| --- | --- | --- |
| Build | `go build ./...` | BUILD_OK |
| Static checks | `go vet ./...` | VET_OK |
| Format | `gofmt -l app pkg` | empty (GOFMT_CLEAN) |
| Unit tests | `go test ./...` | All pass: basedata/repo, file/service, iam/service, notify/service, workflow/service |
| DDL import | file increment + notify tables | FILE_DDL_OK / NOTIFY_DDL_OK; tables and columns verified |
| Gateway routes | Startup log | `/api/v1/file -> 127.0.0.1:8085`, `/api/v1/notify -> 127.0.0.1:8086` effective |

Runtime status: file 8085, notify 8086 and gateway 8080 all healthy (notify and file both return `code=0` on `/healthz`).

---

## 7. Open Items

1. **Kafka access from the host**: the broker's advertised address is `kafka:9092`, unresolvable from the host. Add a host-resolvable advertised listener in compose (e.g. `PLAINTEXT_HOST://127.0.0.1:9092`), otherwise a notify consumer on the host keeps reconnecting (service startup and other APIs are unaffected). compose was not changed and no container restarted this round.
2. **External channels not connected**: EMAIL/SMS/WEBHOOK only create pending rows plus send_log placeholders, with no real delivery or retry job (`retry_count` column reserved).
3. **Cleanup of incomplete direct uploads**: `GET /files/pending` and the 24-hour rule are provided; the scheduled reaper is a TODO and automatic deletion is not implemented.
4. **Archive bucket `platform-archive`** is created and checked at startup, but no archive-writing business exists in this batch (left for later OA/archive scenarios).
5. notify filters recipients only by `Claims.UserID`; cross-tenant/cross-organization visibility rules will be refined with business requirements later.
