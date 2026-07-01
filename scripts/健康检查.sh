#!/usr/bin/env bash
set -euo pipefail

ports=(8080 8081 8082 8083 8084 8085 8086 8087 8088 8089 8090 8091 8092 8093 8094)

for port in "${ports[@]}"; do
  echo "== http://localhost:${port}/healthz"
  curl -fsS "http://localhost:${port}/healthz"
  echo
done
