#!/usr/bin/env bash
set -euo pipefail

GOOS=linux GOARCH="${GOARCH:-arm64}" CGO_ENABLED=0 go build -o build/tigerclub-service ./cmd/service
docker compose up -d --build gateway auth user item audit relation feed comment counter rank search chat order notify id

echo "TigerClub 业务服务已启动。"
echo "- Gateway: http://localhost:8080"
