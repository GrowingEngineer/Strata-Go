#!/usr/bin/env bash
# start-all.sh 按依赖顺序编译并后台启动平台全部 Go 服务，日志与 pid 落在 temp/ 下。 | start-all.sh compiles and starts all Go services of the strata in the background in dependency order, logs and pids under temp/.
# 用法：scripts/start-all.sh [服务名...]      # 不传服务名则启动全部 | Usage: scripts/start-all.sh [service name...]      # If no service name is passed, start all
# 环境变量：STRATA_RUN_DIR 覆盖运行目录（默认 <项目根>/temp） | Environment variable: STRATA_RUN_DIR overrides the running directory (default <project_root>/temp)
set -uo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RUN_DIR="${STRATA_RUN_DIR:-$PROJECT_DIR/temp}"
BIN_DIR="$RUN_DIR/bin"
LOG_DIR="$RUN_DIR/logs"
PID_DIR="$RUN_DIR/run"
mkdir -p "$BIN_DIR" "$LOG_DIR" "$PID_DIR"

ENV_FILE="$PROJECT_DIR/deploy/.env"
if [ -f "$ENV_FILE" ]; then
  set -a
  # shellcheck disable=SC1090
  . "$ENV_FILE"
  set +a
else
  echo "缺少 $ENV_FILE" >&2
  exit 1
fi

export PATH="/opt/homebrew/bin:/opt/homebrew/opt/go/bin:/usr/local/bin:$PATH"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"

# 启动顺序：基础能力 -> 业务域 -> 聚合层 -> 投递器 | Startup order: Basic capabilities -> Business domain -> Aggregation layer -> Dispatcher
ALL_SERVICES=(basedata iam workflow notify file oa finance operation bi etl ai gateway)

want=("$@")
if [ ${#want[@]} -eq 0 ]; then
  want=("${ALL_SERVICES[@]}")
fi

port_of() {
  case "$1" in
    gateway) echo "${GATEWAY_HTTP_PORT:-8080}" ;;
    iam) echo "${IAM_HTTP_PORT:-8081}" ;;
    workflow) echo "${WORKFLOW_HTTP_PORT:-8082}" ;;
    oa) echo "${OA_HTTP_PORT:-8083}" ;;
    finance) echo "${FINANCE_HTTP_PORT:-8084}" ;;
    file) echo "${FILE_HTTP_PORT:-8085}" ;;
    notify) echo "${NOTIFY_HTTP_PORT:-8086}" ;;
    operation) echo "${OPERATION_HTTP_PORT:-8087}" ;;
    bi) echo "${BI_HTTP_PORT:-8088}" ;;
    etl) echo "${ETL_HTTP_PORT:-8089}" ;;
    basedata) echo "${BASEDATA_HTTP_PORT:-8090}" ;;
    ai) echo "${AI_HTTP_PORT:-8091}" ;;
    *) echo "" ;;
  esac
}

port_free() {
  ! lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1
}

start_one() {
  local svc="$1" port dsn
  port="$(port_of "$svc")"
  dsn_var="DB_DSN_$(echo "$svc" | tr '[:lower:]' '[:upper:]')"
  dsn="${!dsn_var:-}"

  if ! port_free "$port"; then
    echo "[跳过] $svc 端口 $port 已被占用（如需重启请先 scripts/stop-all.sh）"
    return 1
  fi

  echo -n "[编译] $svc ... "
  if ! go build -o "$BIN_DIR/$svc" "./app/$svc/cmd" 2>"$LOG_DIR/$svc.build.log"; then
    echo "失败（详见 $LOG_DIR/$svc.build.log）"
    return 1
  fi
  echo "ok"

  (
    cd "$PROJECT_DIR" || exit 1
    export STRATA_ENV="${STRATA_ENV:-dev}"
    export JWT_SECRET JWT_ISSUER JWT_ACCESS_TTL
    export DB_DRIVER DB_MAX_OPEN_CONNS DB_MAX_IDLE_CONNS DB_CONN_MAX_LIFETIME DB_DSN="$dsn"
    # 宿主机直跑必须用 127.0.0.1:9092；容器内 kafka:9092 在宿主机不可解析 | Running directly on host must use 127.0.0.1:9092; inside container kafka:9092 cannot be resolved on host.
    export KAFKA_BROKERS="${KAFKA_BROKERS:-127.0.0.1:9092}"
    export KAFKA_CLIENT_ID="${KAFKA_CLIENT_ID:-strata}"
    export KAFKA_GROUP_ID="${KAFKA_GROUP_ID:-strata-dev}"
    export GATEWAY_BASE_URL WORKFLOW_DIRECT_URL
    export IAM_BASE_URL="${IAM_BASE_URL:-http://127.0.0.1:8081}"
    export WORKFLOW_BASE_URL="${WORKFLOW_BASE_URL:-http://127.0.0.1:8082}"
    export IDGEN_NODE_ID
    export REDIS_ADDR REDIS_PASSWORD REDIS_DB
    export MINIO_ENDPOINT MINIO_ACCESS_KEY MINIO_SECRET_KEY MINIO_USE_SSL MINIO_BUCKET_FILE MINIO_BUCKET_ARCHIVE
    export CLICKHOUSE_DSN
    # 流程码默认值与 workflow.wf_process_def.proc_key 对齐，避免外部脏环境影响审批链路 | Default value for process key aligns with workflow.wf_process_def.proc_key to avoid external dirty environment affecting approval flow.
    export WF_PROCESS_CODE_DOC="${WF_PROCESS_CODE_DOC:-oa_doc}"
    export WF_PROCESS_CODE_LEAVE="${WF_PROCESS_CODE_LEAVE:-oa_leave}"
    export WF_PROCESS_CODE_EXPENSE="${WF_PROCESS_CODE_EXPENSE:-fin_expense}"
    export WF_PROCESS_CODE_PAYMENT="${WF_PROCESS_CODE_PAYMENT:-fin_payment}"
    export WF_PROCESS_CODE_CONTRACT="${WF_PROCESS_CODE_CONTRACT:-op_contract}"
    export OA_POLL_INTERVAL_SECONDS FINANCE_POLL_INTERVAL_SECONDS OPERATION_POLL_INTERVAL_SECONDS FINANCE_AUTO_CONSUME
    export ETL_INTERVAL_SECONDS ETL_BOOTSTRAP_TENANT_ID
    export NOTIFY_EVENT_DEFAULT_RECEIVER GATEWAY_RATE_QPS
    export OTEL_ENABLED OTEL_ENDPOINT OTEL_SAMPLE_RATIO
    export INTERNAL_API_TOKEN
    export AI_VLLM_BASE_URL AI_VLLM_MODEL AI_VLLM_API_KEY AI_VLLM_ALLOWED_MODELS AI_VLLM_TIMEOUT_MS AI_MAX_TOKENS AI_TOOL_RESULT_MAX_BYTES AI_WEB_BASE_URL
    case "$svc" in
      gateway) export GATEWAY_HTTP_PORT="$port" ;;
      iam) export IAM_HTTP_PORT="$port" ;;
      workflow) export WORKFLOW_HTTP_PORT="$port" ;;
      oa) export OA_HTTP_PORT="$port" ;;
      finance) export FINANCE_HTTP_PORT="$port" ;;
      operation) export OPERATION_HTTP_PORT="$port" ;;
      file) export FILE_HTTP_PORT="$port" ;;
      notify) export NOTIFY_HTTP_PORT="$port" ;;
      bi) export BI_HTTP_PORT="$port" ;;
      etl) export ETL_HTTP_PORT="$port" ;;
      basedata) export BASEDATA_HTTP_PORT="$port" ;;
      ai) export AI_HTTP_PORT="$port" ;;
    esac
    nohup "$BIN_DIR/$svc" >"$LOG_DIR/$svc.log" 2>&1 &
    echo $! >"$PID_DIR/$svc.pid"
  )

  local pid
  pid="$(cat "$PID_DIR/$svc.pid" 2>/dev/null)"
  for _ in $(seq 1 60); do
    if curl -fsS -m 1 "http://127.0.0.1:$port/healthz" >/dev/null 2>&1; then
      echo "      启动成功 $svc pid=$pid port=$port log=$LOG_DIR/$svc.log"
      return 0
    fi
    sleep 0.5
  done
  echo "      [警告] $svc pid=$pid 端口 $port 30 秒内未通过 /healthz，请查 $LOG_DIR/$svc.log"
  return 1
}

fail=0
for svc in "${want[@]}"; do
  start_one "$svc" || fail=$((fail + 1))
done

# outbox 独立投递器：每个库一个实例，负责把 sys_outbox 投递到 Kafka | Outbox independent deliverer: one instance per database, responsible for delivering sys_outbox to Kafka
if [ ${#want[@]} -eq ${#ALL_SERVICES[@]} ] || printf '%s\n' "${want[@]}" | grep -qx outbox; then
  if [ "${OUTBOX_MODE:-kafka}" = "kafka" ] && [ -n "${KAFKA_BROKERS:-}" ]; then
    echo -n "[编译] outboxd ... "
    if go build -o "$BIN_DIR/outboxd" ./app/outbox/cmd 2>"$LOG_DIR/outboxd.build.log"; then
      echo "ok"
      for db in workflow oa finance operation; do
        dsn_var="DB_DSN_$(echo "$db" | tr '[:lower:]' '[:upper:]')"
        dsn="${!dsn_var:-}"
        (
          cd "$PROJECT_DIR" || exit 1
          export OUTBOX_DB_DSN="$dsn" OUTBOX_MODE OUTBOX_INTERVAL OUTBOX_BATCH_SIZE OUTBOX_ONCE KAFKA_BROKERS KAFKA_WRITE_TIMEOUT
          nohup "$BIN_DIR/outboxd" >"$LOG_DIR/outboxd-$db.log" 2>&1 &
          echo $! >"$PID_DIR/outboxd-$db.pid"
        )
        echo "      outboxd[$db] 已启动 pid=$(cat "$PID_DIR/outboxd-$db.pid") log=$LOG_DIR/outboxd-$db.log"
      done
    else
      echo "失败（详见 $LOG_DIR/outboxd.build.log）"
      fail=$((fail + 1))
    fi
  else
    echo "[跳过] outboxd：OUTBOX_MODE 非 kafka 或未配置 KAFKA_BROKERS"
  fi
fi

if [ "$fail" -ne 0 ]; then
  echo "有 $fail 个服务未正常启动，请查看 $LOG_DIR"
  exit 1
fi
echo "全部启动完成，健康检查：make health"