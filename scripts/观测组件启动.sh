#!/usr/bin/env bash
set -euo pipefail

docker compose up -d jaeger prometheus grafana

echo "TigerClub 观测组件已启动。"
echo "- Prometheus: http://localhost:9090"
echo "- Grafana: http://localhost:3000 账号 admin / admin"
echo "- Jaeger: http://localhost:16686"
