> **中文** | [English](./README.md)

# 数据备份

平台业务数据快照，与源码存放在同一仓库，便于随代码一起恢复或迁移一套可用数据。

每个快照放在 `YYYYMMDD/` 目录下，自包含，并附带 `SHA256SUMS` 校验文件。

## 快照列表

| 快照 | 导出时间（UTC+8） | MySQL | ClickHouse | Redis | MinIO | 大小 |
|---|---|---|---|---|---|---|
| [`20261231`](./20261231/) | 2026-12-31 16:48 | 10 库 / 72 表 | 4 表 / 3250 行 | 1 个 key（会话） | 2 个 bucket / 9 个对象 | 约 0.7 MB |

## 快照结构（`20261231/`）

| 路径 | 内容 | 恢复方式 |
|---|---|---|
| `mysql/full_backup.sql` | 10 个业务库的 `mysqldump --databases`（`platform_iam`、`platform_wf`、`biz_oa`、`biz_finance`、`biz_operation`、`biz_bi`、`platform_common`、`platform_base`、`platform_file`、`platform_notify`），参数 `--routines --triggers --events --single-transaction --set-gtid-purged=OFF --default-character-set=utf8mb4`；含 `CREATE DATABASE` | `docker exec -i platform-mysql sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD"' < mysql/full_backup.sql` |
| `clickhouse/schema.sql` | `bi` 库 4 张表（`bi_agg`、`bi_detail`、`etl_run_log`、`etl_watermark`）的 `SHOW CREATE TABLE` | 先建 `bi` 库，再执行 `docker exec -i platform-clickhouse clickhouse-client --multiquery < clickhouse/schema.sql` |
| `clickhouse/data/*.csv` | 表数据，`CSVWithNames` 格式；导出时的行数与当时线上表一致 | `docker exec -i platform-clickhouse clickhouse-client --query="INSERT INTO bi.<table> FORMAT CSVWithNames" < clickhouse/data/<table>.csv` |
| `redis/dump.rdb` | 由 `redis-cli SAVE` 生成的 RDB 快照；`keys.txt`、`keyspace.txt` 记录其中内容（仅 1 个带 TTL 的会话 key `platform:iam:session:1:6`） | 停 Redis，将 `dump.rdb` 拷回 Redis 数据目录（`platform-data/redis/`），再启动 Redis |
| `minio/platform-file/`、`minio/platform-archive/` | MinIO bucket 原始目录（9 个对象，不含 `.minio.sys`）；`objects.sha256` 记录每个文件的 SHA-256 与大小 | 停 MinIO，将 bucket 目录拷回 `platform-data/minio/`，再启动 MinIO |

Redis 中只有登录会话缓存，会自动过期，恢复时可按需丢弃。

## 未纳入的内容

- `platform-data/` 下 etcd、Kafka、Prometheus、Grafana、Loki、Tempo 的运行态数据——属集群/监控状态，启动时会重建或不含业务价值（原始文件约 420 MB）。
- MySQL 系统库（`mysql`、`information_schema`、`performance_schema`、`sys`）——由官方镜像自动创建。
- 不包含 `.env` 文件与 TLS 密钥。MySQL 备份原样包含 IAM 用户表（含演示账号），请将快照视为内部资料。

## 生成新快照

```bash
BK=backup/$(date +%Y%m%d)
mkdir -p "$BK"/{mysql,clickhouse/data,redis,minio}
docker exec platform-mysql sh -c 'mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" --databases platform_iam platform_wf biz_oa biz_finance biz_operation biz_bi platform_common platform_base platform_file platform_notify --routines --triggers --events --single-transaction --set-gtid-purged=OFF --default-character-set=utf8mb4' > "$BK/mysql/full_backup.sql"
for t in bi_agg bi_detail etl_run_log etl_watermark; do
  docker exec platform-clickhouse clickhouse-client --query="SHOW CREATE TABLE bi.$t FORMAT TSVRaw" >> "$BK/clickhouse/schema.sql"
  docker exec platform-clickhouse clickhouse-client --query="SELECT * FROM bi.$t FORMAT CSVWithNames" > "$BK/clickhouse/data/$t.csv"
done
set -a; . deploy/.env; set +a
docker exec platform-redis redis-cli -a "$REDIS_PASSWORD" --no-auth-warning SAVE
cp platform-data/redis/dump.rdb "$BK/redis/dump.rdb"
cp -R platform-data/minio/platform-file platform-data/minio/platform-archive "$BK/minio/"
(cd "$BK" && find . -type f ! -name SHA256SUMS | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r f; do shasum -a 256 "$f"; done > SHA256SUMS)
```

## 校验

```bash
cd backup/<snapshot> && shasum -a 256 -c SHA256SUMS
```
