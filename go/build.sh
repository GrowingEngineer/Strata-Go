#!/usr/bin/env bash
# build.sh —— 交叉编译全部 Go 服务到 go/bin/，供 go/Dockerfile 打包进镜像。 | build.sh — cross-compile all Go services to go/bin/ for packaging into images via go/Dockerfile.
#
# 设计取舍：不在容器内编译（需拉 golang 镜像、每次全量下载模块）， | Design trade-off: do not compile inside container (requires pulling golang image and downloading all modules each time),
# 改为在宿主机交叉编译出 linux/arm64 静态二进制，Dockerfile 只做 COPY。 | Instead, it cross-compiles linux/arm64 static binaries on the host machine, and Dockerfile only performs COPY.
# 好处：镜像构建秒级完成、镜像体积小、模块缓存复用宿主机。 | Advantages: Mirror construction completed in seconds, small image size, module cache multiplexed host machine.
# 约束：宿主机需装 Go（本机 /opt/homebrew/opt/go/bin/go，go1.27.5）。 | Constraint: host must have Go installed (local /opt/homebrew/opt/go/bin/go, go1.27.5).
#
# 用法： | Usage:
#   bash go/build.sh              # 编译全部服务 | bash go/build.sh # compile all services
#   bash go/build.sh iam oa       # 只编译指定服务 | bash go/build.sh iam oa # Only compiles specified services
#   GOARCH=amd64 bash go/build.sh # 为 Intel 平台编译 | GOARCH=amd64 bash go/build.sh # Compiled for Intel stratas
set -uo pipefail

GO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$GO_DIR/.." && pwd)"
BIN_DIR="$GO_DIR/bin"
LOG_DIR="$GO_DIR/bin/.build-logs"

GO_BIN="${GO_BIN:-$(command -v go || echo /opt/homebrew/opt/go/bin/go)}"
TARGET_OS="${GOOS:-linux}"
TARGET_ARCH="${GOARCH:-arm64}"

# 服务名与 cmd 目录同名；outbox 编译产物叫 outboxd | Service name same as cmd directory; outbox compilation artifact called outboxd
ALL_SERVICES=(gateway iam workflow oa finance operation bi etl notify file basedata ai outbox)

if [ "${#@}" -gt 0 ]; then
  TARGETS=("$@")
else
  TARGETS=("${ALL_SERVICES[@]}")
fi

mkdir -p "$BIN_DIR" "$LOG_DIR"

echo "Go        : $("$GO_BIN" version)"
echo "目标平台  : $TARGET_OS/$TARGET_ARCH"
echo "输出目录  : $BIN_DIR"
echo "服务列表  : ${TARGETS[*]}"
echo

fail=0
for svc in "${TARGETS[@]}"; do
  name="$svc"
  [ "$svc" = "outbox" ] && name="outboxd"
  src="./app/$svc/cmd"
  if [ ! -d "$ROOT_DIR/$src" ]; then
    echo "[跳过] $svc：$src 不存在"
    continue
  fi
  printf '[编译] %-10s ... ' "$name"
  # CGO_ENABLED=0 保证静态链接，可直接跑在 alpine/musl 上 | CGO_ENABLED=0 ensures static linking, can run directly on alpine/musl
  if ( cd "$ROOT_DIR" && \
       CGO_ENABLED=0 GOOS="$TARGET_OS" GOARCH="$TARGET_ARCH" \
       "$GO_BIN" build -trimpath -ldflags "-s -w" -o "$BIN_DIR/$name" "$src" ) \
       2>"$LOG_DIR/$name.log"; then
    size=$(du -h "$BIN_DIR/$name" | cut -f1)
    echo "ok ($size)"
  else
    echo "失败（详见 $LOG_DIR/$name.log）"
    tail -5 "$LOG_DIR/$name.log"
    fail=$((fail + 1))
  fi
done

echo
echo "构建产物："
ls -lh "$BIN_DIR" | grep -v "^total" | grep -v "\.build-logs" | awk '{printf "  %-12s %s\n", $9, $5}'
echo
if [ "$fail" -gt 0 ]; then
  echo "有 $fail 个服务编译失败"
  exit 1
fi
echo "全部编译成功。下一步：cd deploy && docker compose build"