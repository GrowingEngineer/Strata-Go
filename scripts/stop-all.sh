#!/usr/bin/env bash
# stop-all.sh 停止由 start-all.sh 启动的全部 Go 进程（pid 文件优先，端口兜底）。 | stop-all.sh stops all Go processes started by start-all.sh (pid file takes priority, port as fallback).
# 只处理 Go 服务与 outboxd，不触碰 docker 容器。 | Only handles Go services and outboxd, does not touch docker containers.
set -uo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RUN_DIR="${PLATFORM_RUN_DIR:-$PROJECT_DIR/temp}"
PID_DIR="$RUN_DIR/run"

stop_pid() {
  local name="$1" pid="$2" alive=0
  for _ in $(seq 1 20); do
    if kill -0 "$pid" 2>/dev/null; then
      alive=1
      sleep 0.2
    else
      alive=0
      break
    fi
  done
  if [ "$alive" -eq 1 ]; then
    kill -9 "$pid" 2>/dev/null
    echo "[强杀] $name pid=$pid"
  else
    echo "[停止] $name pid=$pid"
  fi
}

if [ -d "$PID_DIR" ]; then
  for f in "$PID_DIR"/*.pid; do
    [ -e "$f" ] || continue
    name="$(basename "$f" .pid)"
    pid="$(cat "$f" 2>/dev/null)"
    [ -n "$pid" ] || continue
    kill "$pid" 2>/dev/null
    stop_pid "$name" "$pid"
    rm -f "$f"
  done
fi

# 兜底：仍有残留的 Go 服务进程按端口清理 | Fallback: remaining Go service processes are cleared by port.
for port in 8080 8081 8082 8083 8084 8085 8086 8087 8088 8089 8090; do
  pids="$(lsof -nP -iTCP:"$port" -sTCP:LISTEN -t 2>/dev/null)"
  [ -n "$pids" ] || continue
  for pid in $pids; do
    cmd="$(ps -o command= -p "$pid" 2>/dev/null)"
    case "$cmd" in
      *platform*|*bin-*|*outboxd*)
        kill "$pid" 2>/dev/null
        stop_pid "port$port" "$pid"
        ;;
      *)
        echo "[保留] 端口 $port 被非本项目进程占用：$cmd"
        ;;
    esac
  done
done

echo "停止流程结束"