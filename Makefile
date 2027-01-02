SHELL := /bin/bash

GO       ?= go
BUF      ?= buf
SERVICES := basedata iam workflow oa finance operation bi etl notify file ai gateway outbox

.PHONY: help build test tidy fmt fmt-check vet gen-proto clean run list run-all stop-all health

help: ## 显示可用目标 | Display available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

build: ## 编译全部模块（go build ./...） | Compile all modules (go build ./...)
	$(GO) build ./...

vet: ## 静态检查（go vet ./...） | Static analysis (go vet ./...)
	$(GO) vet ./...

fmt: ## 格式化代码（go fmt ./...） | Format code (go fmt ./...)
	$(GO) fmt ./...

fmt-check: ## 检查格式：gofmt -l app pkg 必须为空 | Check format: gofmt -l app pkg must be empty
	@out=$$(gofmt -l app pkg); if [ -n "$$out" ]; then echo "以下文件未格式化："; echo "$$out"; exit 1; fi; echo "gofmt 检查通过"

test: ## 运行全部测试（go test ./...） | Run all tests (go test ./...)
	$(GO) test ./...

tidy: ## 整理依赖 | Organize dependencies
	$(GO) mod tidy

gen-proto: ## 生成 protobuf 代码到 gen/go | Generate protobuf code to gen/go
	cd api && $(BUF) generate

run: ## 本地前台启动单个服务，用法：make run SVC=iam | Start a single service locally from the frontend, usage: make run SVC=iam
	$(GO) run ./app/$(SVC)/cmd

list: ## 列出全部服务 | List all services
	@echo $(SERVICES)

run-all: ## 后台按顺序启动全部服务（含 outbox 投递器），日志写入 temp/logs | Start all services in the background in order (including the outbox dispatcher), log to temp/logs
	@bash scripts/start-all.sh

stop-all: ## 停止由 run-all 启动的全部服务 | Stop all services started by run-all
	@bash scripts/stop-all.sh

health: ## 汇总所有服务 /healthz 与基础设施连通性 | Summarize connectivity of all services /healthz with the infrastructure
	@bash scripts/health.sh

clean: ## 清理构建产物 | Clean build artifacts
	$(GO) clean ./...
	rm -rf gen temp/bin temp/run temp/logs