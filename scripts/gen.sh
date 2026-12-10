#!/bin/sh
# Regenerates proto/ovp/v1/agent.pb.go from proto/ovp/v1/agent.proto.
#
# Needs only the Go toolchain and network access:
#   - buf (the Protobuf compiler) is run with "go run" at the pinned version
#     below, so it never enters this module's go.mod;
#   - protoc-gen-go is built at the version of google.golang.org/protobuf
#     recorded in go.mod.
set -eu
cd "$(dirname "$0")/.."

BUF_VERSION=v1.76.0

mkdir -p bin/tools
go build -o "bin/tools/protoc-gen-go$(go env GOEXE)" google.golang.org/protobuf/cmd/protoc-gen-go
PATH="$(pwd)/bin/tools:$PATH" go run "github.com/bufbuild/buf/cmd/buf@$BUF_VERSION" generate
