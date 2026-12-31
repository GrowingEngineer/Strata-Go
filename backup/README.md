> **English** | [中文](./README.zh.md)

# Backups

Business-data snapshots of the platform, stored alongside the source code so a working dataset can be restored or migrated together with the repository.

Each snapshot lives in a `YYYYMMDD/` directory, is self-contained, and ships with a `SHA256SUMS` file.

## Snapshots

| Snapshot | Taken (UTC+8) | MySQL | ClickHouse | Redis | MinIO | Size |
|---|---|---|---|---|---|---|
| [`20261231`](./20261231/) | 2026-12-31 16:48 | 10 databases / 72 tables | 4 tables / 3,250 rows | 1 key (session) | 2 buckets / 9 objects | ~0.7 MB |

## Snapshot layout (`20261231/`)

| Path | Content | Restore |
|---|---|---|
| `mysql/full_backup.sql` | `mysqldump --databases` of the 10 business databases (`platform_iam`, `platform_wf`, `biz_oa`, `biz_finance`, `biz_operation`, `biz_bi`, `platform_common`, `platform_base`, `platform_file`, `platform_notify`), with `--routines --triggers --events --single-transaction --set-gtid-purged=OFF --default-character-set=utf8mb4`; includes `CREATE DATABASE` | `docker exec -i platform-mysql sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD"' < mysql/full_backup.sql` |
| `clickhouse/schema.sql` | `SHOW CREATE TABLE` for the four `bi` tables (`bi_agg`, `bi_detail`, `etl_run_log`, `etl_watermark`) | `docker exec -i platform-clickhouse clickhouse-client --multiquery < clickhouse/schema.sql` (create database `bi` first) |
| `clickhouse/data/*.csv` | Table data in `CSVWithNames` format; exported row counts match the live tables | `docker exec -i platform-clickhouse clickhouse-client --query="INSERT INTO bi.<table> FORMAT CSVWithNames" < clickhouse/data/<table>.csv` |
| `redis/dump.rdb` | RDB snapshot produced by `redis-cli SAVE`; `keys.txt` and `keyspace.txt` record the contents (a single session key `platform:iam:session:1:6` with TTL) | stop Redis, copy `dump.rdb` into the Redis data directory (`platform-data/redis/`), start Redis |
| `minio/platform-file/`, `minio/platform-archive/` | Raw MinIO bucket directories (9 objects, `.minio.sys` excluded); `objects.sha256` lists the SHA-256 and size of each file | stop MinIO, copy the bucket directories back into `platform-data/minio/`, start MinIO |

Redis only holds a login-session cache; the key expires automatically and may be dropped on restore if desired.

## Not included

- Runtime data of etcd, Kafka, Prometheus, Grafana, Loki and Tempo under `platform-data/` — cluster/monitoring state that is rebuilt on startup or has no business value (about 420 MB of raw files).
- MySQL system schemas (`mysql`, `information_schema`, `performance_schema`, `sys`) — created by the official image.
- No `.env` file or TLS keys are copied. The MySQL dump contains the IAM user table as-is (including demo accounts), so treat snapshots as internal data.

## Creating a new snapshot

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

## Verifying

```bash
cd backup/<snapshot> && shasum -a 256 -c SHA256SUMS
```
