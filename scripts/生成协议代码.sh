#!/usr/bin/env bash
set -euo pipefail

tool_dir="$(mktemp -d)"
trap 'rm -rf "${tool_dir}"' EXIT

GOBIN="${tool_dir}" go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
GOBIN="${tool_dir}" go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2

PATH="${tool_dir}:${PATH}" protoc \
  --go_out=. \
  --go_opt=module=github.com/tigerclub/tigerclub \
  --go-grpc_out=. \
  --go-grpc_opt=module=github.com/tigerclub/tigerclub \
  api/proto/tigerclub.proto

echo "TigerClub Protobuf 与 gRPC 代码生成完成。"
