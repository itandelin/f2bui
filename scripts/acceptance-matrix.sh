#!/usr/bin/env sh
set -eu

echo "== f2bui V1 acceptance: tests =="
go test ./...

echo "== f2bui V1 acceptance: typecheck =="
make typecheck

echo "== f2bui V1 acceptance: linux artifacts =="
make build-linux
test -x dist/f2bui-linux-amd64
test -x dist/f2bui-linux-arm64

echo "== f2bui V1 acceptance: installer =="
sh -n install.sh
./install.sh --dry-run --version v0.0.0-test --repo itandelin/f2bui >/dev/null

echo "== f2bui V1 acceptance matrix =="
printf '%s\n' \
  'debian/ubuntu: apt + systemd covered by internal/platform tests' \
  'rhel-family: dnf/yum + systemd covered by internal/platform tests' \
  'arch: pacman + systemd covered by internal/platform tests' \
  'opensuse: zypper + systemd covered by internal/platform tests' \
  'alpine: apk + openrc + CGO-free linux builds covered by tests/build'
