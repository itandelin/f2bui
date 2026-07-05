#!/usr/bin/env sh
set -eu

go test ./...
make build-linux

