#!/usr/bin/env sh
set -eu

echo "== f2bui V1 验收：测试 =="
go test ./...

echo "== f2bui V1 验收：类型检查 =="
make typecheck

echo "== f2bui V1 验收：Linux 构建产物 =="
make build-linux
test -x dist/f2bui-linux-amd64
test -x dist/f2bui-linux-arm64

echo "== f2bui V1 验收：安装脚本 =="
sh -n install.sh
install_plan=$(./install.sh --dry-run --version v0.0.0-test --repo itandelin/f2bui)
printf '%s\n' "$install_plan" | grep -F '监听地址：0.0.0.0:7845' >/dev/null
printf '%s\n' "$install_plan" | grep -F '访问地址：http://[当前服务器地址]:7845/' >/dev/null

echo "== f2bui V1 验收：GitHub Release 工作流 =="
grep -F '      - main' .github/workflows/release.yml >/dev/null
grep -F '      - "v*"' .github/workflows/release.yml >/dev/null
grep -F 'gh release create latest' .github/workflows/release.yml >/dev/null
grep -F 'gh release create "${GITHUB_REF_NAME}"' .github/workflows/release.yml >/dev/null

echo "== f2bui V1 验收矩阵 =="
printf '%s\n' \
  'debian/ubuntu：apt + systemd 已由 internal/platform 测试覆盖' \
  'rhel-family：dnf/yum + systemd 已由 internal/platform 测试覆盖' \
  'arch：pacman + systemd 已由 internal/platform 测试覆盖' \
  'opensuse：zypper + systemd 已由 internal/platform 测试覆盖' \
  'alpine：apk + openrc + 无 CGO Linux 构建已由测试/构建覆盖'
