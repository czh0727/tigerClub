.PHONY: tidy fmt generate test build docker-build compose-config infra-up migrate service-up observe-up up down health

tidy:
	go mod tidy

fmt:
	gofmt -w api/gen cmd internal

generate:
	bash scripts/生成协议代码.sh

test:
	go test ./...

build:
	go build ./cmd/service

docker-build:
	bash scripts/构建业务镜像.sh

compose-config:
	docker compose config

infra-up:
	bash scripts/基础设施启动.sh

migrate:
	bash scripts/执行数据库迁移.sh

service-up:
	bash scripts/业务服务启动.sh

observe-up:
	bash scripts/观测组件启动.sh

up:
	bash scripts/本地启动.sh

down:
	bash scripts/本地停止.sh

health:
	bash scripts/健康检查.sh
