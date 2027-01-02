# Dockerfile —— 平台全部 Go 服务的统一运行时镜像 | Dockerfile — a unified runtime image of all Go services on the strata
#
# 构建上下文：strata 根目录（context: ..），因为需要 go/bin/ 下的编译产物。 | Build context: strata root directory (context: ..), as compiled artifacts under go/bin/ are needed.
#   docker build -f go/Dockerfile -t strata-go:local ..
#
# 镜像内含 13 个二进制（12 个 HTTP 服务 + outboxd 事务消息投递器）， | The image contains 13 binaries (12 HTTP services + outboxd transactional message dispatcher),
# 由 compose 中每个服务通过 command 指定启动哪一个，共用同一镜像， | In compose, each service specifies which one to start using via command, sharing the same image,
# 只构建一次、只占一份体积。 | Build only once, occupying only one portion of volume.
#
# 前置：先在宿主机执行 bash go/build.sh 生成 linux/arm64 静态二进制。 | Prerequisite: first execute bash go/build.sh on host to generate linux/arm64 static binaries.
FROM alpine:3.20

# ca-certificates：对外 HTTPS（SMTP/Webhook/MinIO 预签名）必需 | ca-certificates: necessary for external HTTPS (SMTP/Webhook/MinIO pre-signed URLs)
# tzdata：日志与业务时间统一 Asia/Shanghai | tzdata: Logs and business time unification Asia/Shanghai
# wget：容器 healthcheck 用 | wget: container for healthcheck
RUN sed -i 's|dl-cdn.alpinelinux.org|mirrors.aliyun.com|g' /etc/apk/repositories \
 && apk add --no-cache ca-certificates tzdata wget \
 && rm -rf /var/cache/apk/*

ENV TZ=Asia/Shanghai \
    LANG=C.UTF-8

WORKDIR /app

# 13 个静态二进制，一次 COPY 完成 | 13 static binaries, COPY once
COPY go/bin/gateway  /app/bin/gateway
COPY go/bin/iam      /app/bin/iam
COPY go/bin/workflow /app/bin/workflow
COPY go/bin/oa       /app/bin/oa
COPY go/bin/finance  /app/bin/finance
COPY go/bin/operation /app/bin/operation
COPY go/bin/bi       /app/bin/bi
COPY go/bin/etl      /app/bin/etl
COPY go/bin/notify   /app/bin/notify
COPY go/bin/file     /app/bin/file
COPY go/bin/basedata /app/bin/basedata
COPY go/bin/ai       /app/bin/ai
COPY go/bin/outboxd  /app/bin/outboxd

RUN chmod +x /app/bin/* && addgroup -S app 2>/dev/null; adduser -S -G app app 2>/dev/null; \
    chown -R app:app /app

# 非 root 运行 | Non-root execution
USER app

# 默认不指定 command：由 compose 各服务显式声明 | By default, no command is specified: explicitly declared by each compose service
# 例：command: ["/app/bin/gateway"] | Example: command: ["/app/bin/gateway"]
CMD ["/app/bin/gateway"]