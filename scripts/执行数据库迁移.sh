#!/usr/bin/env bash
set -euo pipefail

for migration in deployments/docker/mysql/migrations/*.sql; do
  echo "执行数据库迁移：${migration}"
  docker compose exec -T mysql mysql -uroot -proot <"${migration}"
done

echo "TigerClub 数据库迁移执行完成。"
