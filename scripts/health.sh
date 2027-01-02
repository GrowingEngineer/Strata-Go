#!/usr/bin/env bash
# health.sh 汇总所有服务的 /healthz 状态，并顺带检查基础设施端口连通性。 | health.sh summarizes the /healthz status of all services and also checks the connectivity of infrastructure ports.
set -uo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="$PROJECT_DIR/deploy/.env"
if [ -f "$ENV_FILE" ]; then
  set -a
  # shellcheck disable=SC1090
  . "$ENV_FILE"
  set +a
fi

declare -a ROWS=(
  "gateway:${GATEWAY_HTTP_PORT:-8080}"
  "iam:${IAM_HTTP_PORT:-8081}"
  "workflow:${WORKFLOW_HTTP_PORT:-8082}"
  "oa:${OA_HTTP_PORT:-8083}"
  "finance:${FINANCE_HTTP_PORT:-8084}"
  "file:${FILE_HTTP_PORT:-8085}"
  "notify:${NOTIFY_HTTP_PORT:-8086}"
  "operation:${OPERATION_HTTP_PORT:-8087}"
  "bi:${BI_HTTP_PORT:-8088}"
  "etl:${ETL_HTTP_PORT:-8089}"
  "basedata:${BASEDATA_HTTP_PORT:-8090}"
  "ai:${AI_HTTP_PORT:-8091}"
)

printf '%-10s %-6s %-6s %s\n' SERVICE PORT HTTP BODY
printf '%-10s %-6s %-6s %s\n' -------- ---- ---- ----
down=0
for row in "${ROWS[@]}"; do
  svc="${row%%:*}"
  port="${row##*:}"
  body="$(curl -s -m 3 "http://127.0.0.1:$port/healthz" 2>/dev/null)"
  code="$(curl -s -o /dev/null -m 3 -w '%{http_code}' "http://127.0.0.1:$port/healthz" 2>/dev/null)"
  [ "$code" = "200" ] || down=$((down + 1))
  printf '%-10s %-6s %-6s %s\n' "$svc" "$port" "$code" "$(printf '%s' "$body" | cut -c1-96)"
done

echo
echo "基础设施："
check_tcp() {
  if nc -z -G 1 127.0.0.1 "$2" 2>/dev/null; then echo "  $1 ($2) 可达"; else echo "  $1 ($2) 不可达"; fi
}
check_tcp MySQL 3306
check_tcp Redis 6379
check_tcp Kafka 9092
check_tcp ClickHouse-http 8123
check_tcp MinIO-api 9005
check_tcp etcd 2379
check_tcp Tempo 3200

echo
if [ "$down" -eq 0 ]; then
  echo "结论：12 个 HTTP 服务全部健康"
else
  echo "结论：$down 个服务不健康"
  exit 1
fi