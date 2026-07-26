#!/usr/bin/env bash
set -euo pipefail

docker compose up -d mysql redis zookeeper kafka kafka-init elasticsearch minio
bash scripts/执行数据库迁移.sh

echo "TigerClub 基础设施已启动。"
echo "- MySQL: localhost:3306"
echo "- Redis: localhost:6379"
echo "- ZooKeeper: localhost:2181"
echo "- Kafka: localhost:9092"
echo "- Elasticsearch: http://localhost:9201"
echo "- MinIO API: http://localhost:9002"
echo "- MinIO Console: http://localhost:9003"
