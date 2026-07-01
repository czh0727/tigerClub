#!/usr/bin/env bash
set -euo pipefail

mkdir -p build

GOOS=linux GOARCH="${GOARCH:-arm64}" CGO_ENABLED=0 go build -o build/tigerclub-service ./cmd/service
docker compose build gateway

echo "TigerClub 业务服务镜像已构建。"
