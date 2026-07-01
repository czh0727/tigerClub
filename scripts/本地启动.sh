#!/usr/bin/env bash
set -euo pipefail

GOOS=linux GOARCH="${GOARCH:-arm64}" CGO_ENABLED=0 go build -o build/tigerclub-service ./cmd/service
docker compose up -d --build

echo "TigerClub 全量本地环境启动中。常用入口："
echo "- Gateway: http://localhost:8080"
echo "- Prometheus: http://localhost:9090"
echo "- Grafana: http://localhost:3000 账号 admin / admin"
echo "- Jaeger: http://localhost:16686"
echo "- MinIO: http://localhost:9003 账号 tigerclub / tigerclub123"
