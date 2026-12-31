---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_c4e1750400dd11f29b6352540072b1e8
    ReservedCode1: 9M48lPmCrHYBhx5ZHJzocnlqR5DwrtJqKLUd05Q8L+7tbyJCfTSwZI5nrNNnGW8LbhENE6q1CkDATba8LPMphtwwzcHrafdSh4j8MHIxB0k6awpGW9aeW14abubVjJxh31Nw7WCBFl2w5NHOWjftavcGX6XBkz+MfViHRToH1nRz6ns6FkpSlAmpwFk=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_c4e1750400dd11f29b6352540072b1e8
    ReservedCode2: 9M48lPmCrHYBhx5ZHJzocnlqR5DwrtJqKLUd05Q8L+7tbyJCfTSwZI5nrNNnGW8LbhENE6q1CkDATba8LPMphtwwzcHrafdSh4j8MHIxB0k6awpGW9aeW14abubVjJxh31Nw7WCBFl2w5NHOWjftavcGX6XBkz+MfViHRToH1nRz6ns6FkpSlAmpwFk=
---

> **中文** | [English](./README.md)

# go —— 全部 Go 服务的容器化构建目录

本目录负责把 `app/` 下的 12 个 Go 程序（11 个 HTTP 服务 + `outboxd` 事务消息投递器）
打包成**同一个运行镜像** `platform-go:local`，由 `deploy/docker-compose.yml` 编排运行。

## 目录内容

| 文件 | 作用 |
|---|---|
| `build.sh` | 在宿主机交叉编译出 `linux/arm64` 静态二进制，输出到 `bin/` |
| `Dockerfile` | 以 `alpine:3.20` 为底座，只做 COPY，装入 12 个二进制 |
| `bin/` | 编译产物（约 119MB，已在 `.gitignore` 中排除，不入库） |

## 为什么不在容器内编译

| 方案 | 构建耗时 | 镜像体积 | 约束 |
|---|---|---|---|
| 容器内多阶段编译（golang 基础镜像） | 每次拉取模块，分钟级 | 大 | 需稳定访问 Go 模块代理 |
| **宿主机交叉编译 + alpine 运行时（本方案）** | **秒级（实测 3.5s）** | **小（约 135MB）** | 宿主机需装 Go |

`CGO_ENABLED=0` 保证静态链接，产物可直接跑在 alpine/musl 上。
本机 Go 位于 `/opt/homebrew/opt/go/bin/go`，`build.sh` 会自动探测。

## 使用方式

```bash
# 1. 编译（在平台根目录执行）
bash go/build.sh                 # 全部 12 个程序
bash go/build.sh iam oa          # 只编译指定的
GOARCH=amd64 bash go/build.sh   # 为 Intel 机器编译

# 2. 构建镜像
cd deploy
docker compose --env-file .env build

# 3. 启动全部服务（含中间件，共 21 个容器）
docker compose --env-file .env up -d

# 4. 只重启某个服务
docker compose --env-file .env up -d --no-deps --force-recreate oa

# 5. 看日志
docker logs -f platform-oa
```

## 容器编排要点

1. **统一镜像、多个容器**：12 个二进制装在同一镜像里，每个服务用 `command` 指定启动哪一个，只构建一次、只占一份体积。
2. **容器内禁用 127.0.0.1**：服务间调用一律走 compose 服务名（`mysql:3306`、`workflow:8082` …）。网关的下游地址由 `<SVC>_BASE_URL` 显式覆盖，否则代码默认值 `http://127.0.0.1:<port>` 在容器内会指向自身而失败。
3. **`IDGEN_NODE_ID` 逐服务唯一**（gateway=1 … basedata=11）：雪花 ID 默认节点号都是 1，多容器同时发号存在撞号风险，必须显式区分。
4. **`outboxd` 一库一容器**：`outboxd-workflow` / `-oa` / `-finance` / `-operation` 四个容器，各自用 `OUTBOX_DB_DSN` 指向自己的库。
5. **端口映射**：`gateway` 映射 `8080:8080` 对外；其余服务映射 `127.0.0.1:<port>:<port>` 仅供宿主机调试，不对外暴露。
6. **`CLICKHOUSE_DSN` 必须写完整 DSN**：`clickhouse://default:@clickhouse:9000/bi`，只写 `host:port` 会导致 `ParseDSN` 失败。
7. **`MINIO_ENDPOINT` 用容器内 9000**：宿主机映射的是 9005，两者不同。

## 与宿主机进程模式的区别

| 项目 | 宿主机进程模式（旧） | 容器模式（现在） |
|---|---|---|
| 启动 | `scripts/start-all.sh` | `docker compose up -d` |
| 停止 | `scripts/stop-all.sh` | `docker compose stop` |
| 二进制 | `temp/bin/` | 镜像内 `/app/bin/` |
| 配置 | 进程环境变量（`.env` 直接 source） | compose `environment` 段 |
| 服务地址 | `127.0.0.1:808x` | 服务名 `svc:808x` |
| outboxd | 4 个宿主机进程 | 4 个独立容器 |

`scripts/start-all.sh` / `stop-all.sh` 仍保留，用于本地不装 Docker 的纯调试场景；
日常与部署统一走 compose。
*（内容由AI生成，仅供参考）*
